package application

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A check of main alone that was cut by its bound has no answer (mw-gq6.2029):
// the host was loaded, and main was neither seen red nor seen green. When every
// failing test file is named in the files key of an open or running bug of the
// rig, the story is held on those bugs as main's red holds it, with no attempt
// counted; with any file not so carried the story is refused as it was.

// MainRedCarrierSep joins the beads a story is held on in its mainred state, as
// a label value (no comma, which bd reads as a list).
const MainRedCarrierSep = "+"

// MailMainNotChecked is the verdict a close-out's mail goes under for a story
// held on the bugs that carry its failing files, main not having been seen red.
const MailMainNotChecked = "Main not checked"

// testFile matches the file a test name carries, with its line when it has one:
// a vitest file, or a Playwright spec at a line. A Go test name carries none.
var testFile = regexp.MustCompile(`^(\S+\.[A-Za-z0-9]+?)(?::\d+)?$`)

// FileOfTest is the repo file a test's name (TestNamesOf) names, and whether it
// names one: `tests/unit/a.test.tsx` and `tests/e2e/x.spec.ts:106` do, `TestA`
// does not.
func FileOfTest(test string) (string, bool) {
	// A run's `FAIL file > title` line is a name too, when the file is no
	// .test or .spec one: the file is what comes before the title.
	file := strings.TrimSpace(test)
	for _, sep := range []string{" > ", " › "} {
		file, _, _ = strings.Cut(file, sep)
	}
	m := testFile.FindStringSubmatch(strings.TrimSpace(file))
	if m == nil || !strings.Contains(path.Base(m[1]), ".") {
		return "", false
	}
	return m[1], true
}

// isBug says a story is a bug: labelled so, or titled "[bug]".
func isBug(d StoryDetail) bool {
	return hasLabel(d.Labels, LabelBug) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(d.Story.Title)), "[bug]")
}

// carriersOfEveryFile finds, for each failing test file of tests, an open or
// running bug of the rig whose files key names it (a held, deferred bug is no
// carrier: no one releases it, mw-gq6.1906; a bug that waits on a story the hold
// is for is passed over, mw-gq6.1908). It returns the beads in order, each once,
// or nil when any test names no file or any file is carried by none.
func (n Next) carriersOfEveryFile(ctx context.Context, c *closeOut, report *NextReport, tests []string) (carriers []string, passedOver []PassedOverCarrier) {
	lister, ok := n.Tracker.(TesterStories)
	if !ok || n.Tracker == nil || len(tests) == 0 {
		return nil, nil
	}
	files := make([]string, len(tests))
	for i, test := range tests {
		file, named := FileOfTest(test)
		if !named {
			return nil, nil
		}
		files[i] = file
	}
	stories, err := readRetrying(ctx, n, report, "the open stories", func() ([]StoryDetail, error) { return lister.StoriesSince(ctx, time.Time{}) })
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the bugs that carry the failing files could not be looked for, the open stories being unreadable: %v", err))
		return nil, nil
	}
	held := heldStoryIDs(c)
	waits := waitsOf(stories)
	var candidates []StoryDetail
	for _, d := range stories {
		if d.IsEpic || d.Closed() || d.Story.ID == c.id || (d.Merged().Rig != c.path.Rig && d.Merged().Rig != "") || !isBug(d) {
			continue
		}
		if status := strings.ToLower(strings.TrimSpace(d.Status)); status != StatusOpen && status != StatusInProgress {
			continue
		}
		if on := waitsOnAny(waits, d.Story.ID, held); on != "" {
			passedOver = append(passedOver, PassedOverCarrier{ID: d.Story.ID, Title: d.Story.Title, Waits: on})
			continue
		}
		candidates = append(candidates, d)
	}
	seen := map[string]bool{}
	for _, file := range files {
		carried := false
		for _, d := range candidates {
			for _, named := range domain.FileList(d.Story.Overrides.Files) {
				if domain.Covers(named, file) {
					if !seen[d.Story.ID] {
						seen[d.Story.ID] = true
						carriers = append(carriers, d.Story.ID)
					}
					carried = true
					break
				}
			}
			if carried {
				break
			}
		}
		if !carried {
			return nil, passedOver
		}
	}
	return carriers, passedOver
}

// heldOnCarriersOfACutRun is what a close-out makes of a check of main that was
// cut at its bound (why): main red if every failing file is carried by an open
// bug, nil (the story is blamed as it was) when any is not. Only a story's own
// close-out holds so: a batch's hold keeps one bug for the rig's next batch to
// recheck main by.
func (n Next) heldOnCarriersOfACutRun(ctx context.Context, c *closeOut, report *NextReport, tests []string, why string, began time.Time) *MainRed {
	if len(c.own) > 0 {
		return nil
	}
	carriers, passedOver := n.carriersOfEveryFile(ctx, c, report, tests)
	if len(carriers) == 0 {
		return nil
	}
	report.Notes = append(report.Notes, fmt.Sprintf("main alone was not checked, so main was not seen red: %s; every failing file (%s) is in the files key of an open bug, %s, so the story is held on them", why, strings.Join(tests, ", "), strings.Join(carriers, ", ")))
	return &MainRed{
		Tests: tests, Took: n.now().Sub(began), Unchecked: why, Carriers: carriers,
		Bug: strings.Join(carriers, MainRedCarrierSep), PassedOver: passedOver,
	}
}

// carriedBySaid is the beads that carry a held story's failing files, as a
// sentence says them.
func (m MainRed) carriedBySaid() string { return strings.Join(m.Carriers, ", ") }

// uncheckedWhy is the why of a hold on carriers when main was not seen red.
func (m MainRed) uncheckedWhy() string {
	return fmt.Sprintf("%s (%s): main was not seen red; %s fail and are carried by %s", MainNotCheckedWords, m.Unchecked, m.tests(), m.carriedBySaid())
}
