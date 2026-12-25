package application

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A test that is only slow under load fails in the whole suite of a busy host
// and passes when it is run alone on a calm one (mw-gq6.2209): main alone
// passing it says nothing of the story until it has been run alone on the merged
// tree too. When it passes there as well, the failure is no verdict on the story,
// and the gate on the merged result is run again whole, once.

// PassesAloneToo is the label of a failing test that passes alone on main and on
// the merged tree.
const PassesAloneToo = "passes alone on main and on the merged tree"

// mergedAloneRun names the run of the failing tests on the merged tree alone in
// the waits for a calm host and the notes that come of them.
const mergedAloneRun = "the run of the failing tests on the merged tree alone"

// mergedTree is how the merged result whose gate failed is made again: the
// commit of the target the merge started from, and the rules it was merged by.
type mergedTree struct {
	base  string
	union domain.MergeRules
}

// aloneOnTheTree is what a close-out knows of its failing tests run alone on the
// merged tree. tree is nil but for a story's own gate on a merged result, so that
// a batch's gate, and a check, make no such run.
type aloneOnTheTree struct {
	tree *mergedTree
	// passed are the tests that passed alone on main and on the merged tree.
	passed []string
	// failedAgain says the gate run again whole failed too.
	failedAgain bool
}

// keepsTheSendBack is why a story whose failing tests passed alone, and whose
// gate then failed again, is not sent back for them; empty otherwise.
func (a aloneOnTheTree) keepsTheSendBack() string {
	if !a.failedAgain {
		return ""
	}
	return fmt.Sprintf("%s passed alone on the merged tree, so the failure is not told to be this story's and its send-back is kept", strings.Join(a.passed, ", "))
}

// mergeInSlot takes the rig's merge slot, on this host and across hosts, makes
// the landing and gives both back, with the gate lock the gate on the merged
// result kept. A slot that could not be taken is an error of ReasonMergeSlot.
//
// Only one close-out at a time may touch a rig's target branch: this host's own
// slot keeps this host's out, and inside it the rig's slot across hosts keeps the
// other host's (mw-gq6.359). The slot across hosts is the wider, so it is taken
// last and given back first: a close-out waiting in line on this host never keeps
// the other host waiting too (mw-gq6.421), nor does one whose gate on the merged
// result waits for this host's gate lock or calm, which gives it back while it
// waits (mw-gq6.422). Whatever race gets past both is settled by the remote
// itself (merge).
func (n Next) mergeInSlot(ctx context.Context, c *closeOut, report *NextReport) (Landed, error) {
	holding, err := slotOn(n.Slot, c.target).Take(byPriority(ctx, c), c.rigDir, Holders(n.Seat, n.Host, c.id))
	if err != nil {
		return Landed{}, failedFor(ReasonMergeSlot, fmt.Errorf("the merge slot of %s could not be taken: %w", c.slotName(), err))
	}
	n.takeCrossSlot(ctx, c, report)
	landed, landErr := n.mergeYielding(ctx, c, report, holding)
	report.Notes = append(report.Notes, c.cross.Release(ctx)...)
	c.cross = nil
	if c.merged.lock != nil {
		n.giveTheGateLockBack(report, c.merged.lock)
		c.merged.asked, c.merged.lock = false, nil
	}
	if err := holding.Release(ctx); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the merge slot of %s could not be given back: %v", c.slotName(), err))
	}
	return landed, landErr
}

// landJudged is mergeInSlot, with a failed gate on the merged result looked at
// before anything is said of whose it is: the failing tests are run alone on main
// (mainAlone), whose red is returned, and where main passes them and the merged
// tree passes them alone too, the landing is made once more, its gate run again
// whole after the wait for a calm host, as a failure read far over the cores is.
func (n Next) landJudged(ctx context.Context, c *closeOut, report *NextReport) (Landed, *MainRed, error) {
	before := c.gate.seconds
	landed, err := n.mergeInSlot(ctx, c, report)
	if err == nil || reasonOf(err) != ReasonMergedTestsFail || ctx.Err() != nil {
		return landed, nil, err
	}
	took := time.Duration((c.gate.seconds - before) * float64(time.Second))
	red := n.mainAlone(ctx, c, report, c.mergedFailed, StartPoint(n.remote(), c.target))
	if red != nil || len(c.alone.passed) == 0 {
		return landed, red, err
	}
	// The next run is the second of this gate: only its failure counts.
	busy, first := c.gate.at, c.mergedFailed
	c.merged = mergedGate{failed: busy.Cores > 0, busy: busy, first: first}
	c.mergedFailed = Checked{}
	before = c.gate.seconds
	landed, err = n.mergeInSlot(ctx, c, report)
	again := time.Duration((c.gate.seconds - before) * float64(time.Second))
	tests := strings.Join(c.alone.passed, ", ")
	switch {
	case err == nil:
		report.Notes = append(report.Notes, fmt.Sprintf("%s failed %s %s after %s, passed alone on main and passed alone on the merged tree, and %s passed when run again whole %s in %s: the failure was the host's load, not %s's",
			tests, onMerged, atLoad(busy), gateWaited(took), onMerged, atLoad(c.merged.before), gateWaited(again), c.id))
	case reasonOf(err) == ReasonMergedTestsFail && c.mergedFailed.Command != "":
		c.alone.failedAgain = true
		err = failedFor(ReasonMergedTestsFail, fmt.Errorf("%s passed alone on the merged tree, and %s failed again when run again whole: %w", tests, onMerged, err))
	}
	return landed, nil, err
}

// atLoad is the load a run was made at, as a note says it.
func atLoad(reading LoadReading) string {
	if reading.Cores == 0 {
		return "at a load that could not be read"
	}
	return fmt.Sprintf("at load %.1f of %d cores", reading.Load, reading.Cores)
}

// passesOnTheMergedTree runs tests, which main alone passed, by name on the
// merged tree alone, by run (main's own run, with its bound), in the gate turn of
// the run on main. It says whether they passed there, which is no verdict on the
// story. A run that cannot be made (no room, cut at its bound) is false with the
// reason in a note, and today's label and words stand.
func (n Next) passesOnTheMergedTree(ctx context.Context, c *closeOut, report *NextReport, tests []string, onMain time.Duration,
	run func(dir string, names []string) (NamedRun, error, string)) bool {
	if c.alone.tree == nil {
		return false
	}
	names := strings.Join(tests, ", ")
	notRun := func(why string) bool {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was not run alone on the merged tree: %s", names, why))
		return false
	}
	if why := n.waitForRoomFor(ctx, c, report, mergedAloneRun); why != "" {
		return notRun(n.Host + " has no room: " + why)
	}
	began := n.now()
	dir, err := n.Landing.OpenLanding(ctx, c.rigDir, c.alone.tree.base)
	if err != nil {
		return notRun("a worktree for it could not be opened: " + firstLine(err.Error()))
	}
	defer func() {
		if closeErr := n.Landing.CloseLanding(ctx, c.rigDir, dir); closeErr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, closeErr))
		}
	}()
	if _, err := n.mergeBy(ctx, dir, c.branch, c.alone.tree.union); err != nil {
		return notRun("the branch could not be merged again: " + firstLine(err.Error()))
	}
	before, _ := n.readLoad(ctx)
	got, err, cut := run(dir, tests)
	if cut == "" && err == nil && got.Ran && !got.NotRun && !got.Passed {
		// As on main: a failure read with the host far over its cores is run
		// once more when it has calmed.
		busy, again, waitErr := n.waitToRunAgain(ctx, c, report, mergedAloneRun, "them", before, false)
		if waitErr != nil {
			return notRun(firstLine(waitErr.Error()))
		}
		if again {
			first := got.Checked
			got, err, cut = run(dir, tests)
			if cut == "" {
				report.Notes = append(report.Notes, ranTwice(mergedAloneRun, n.Host, busy, first, got.Checked, err))
			}
		}
	}
	var skipped []string
	if err == nil && got.Passed {
		skipped = SkippedTests(got.Output, tests)
	}
	switch {
	case cut != "":
		return notRun(cut)
	case err != nil:
		return notRun(firstLine(err.Error()))
	case !got.Ran:
		return notRun("the rig names no command to run tests by name")
	case got.NotRun:
		return notRun("the command to run them by name did not start: " + LastMeaningfulLines(got.Output, notRunLines, notRunLineLong))
	case len(skipped) > 0:
		return notRun(strings.Join(skipped, ", ") + " skipped itself on the merged tree")
	case !got.Passed:
		if !slices.ContainsFunc(TestNamesOf(got.Output), func(name string) bool { return slices.Contains(tests, name) }) {
			return notRun("the run failed without naming a test, it ended: " + LastMeaningfulLines(got.Output, notRunLines, notRunLineLong))
		}
		report.Notes = append(report.Notes, fmt.Sprintf("%s fails alone on the merged tree too (checked in %s)", names, n.now().Sub(began).Round(time.Second)))
		return false
	}
	c.alone.passed = tests
	report.Notes = append(report.Notes, fmt.Sprintf("main alone passes %s (checked in %s), and so does the merged tree alone (checked in %s): no verdict on %s, so the rig's tests are run again whole",
		names, onMain.Round(time.Second), n.now().Sub(began).Round(time.Second), c.id))
	n.nameBugsThatWait(ctx, c, report, tests)
	return true
}

// nameBugsThatWait says, in a note the mail carries, which held or closed bugs of
// the rig name one of tests, so that the Mayor can release the one that fixes it.
func (n Next) nameBugsThatWait(ctx context.Context, c *closeOut, report *NextReport, tests []string) {
	lister, ok := n.Tracker.(TesterStories)
	if !ok {
		return
	}
	stories, err := readRetrying(ctx, n, report, "the bugs that name the failing tests", func() ([]StoryDetail, error) { return lister.StoriesSince(ctx, time.Time{}) })
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the held or closed bugs that name %s could not be looked for: %v", strings.Join(tests, ", "), err))
		return
	}
	var named []string
	for _, d := range stories {
		held := strings.EqualFold(strings.TrimSpace(d.Status), StatusHeld)
		if d.IsEpic || d.Story.ID == c.id || (!held && !d.Closed()) || (d.Merged().Rig != c.path.Rig && d.Merged().Rig != "") ||
			(!domain.IsBugStory(d.Type, d.Story.Title) && !slices.Contains(d.Labels, LabelBug)) {
			continue
		}
		if !slices.ContainsFunc(tests, func(test string) bool {
			return strings.Contains(d.Story.Title, test) || strings.Contains(d.Description, test)
		}) {
			continue
		}
		state := "held"
		if d.Closed() {
			state = "closed"
		}
		named = append(named, fmt.Sprintf("%s (%s) %s", d.Story.ID, state, d.Story.Title))
	}
	if len(named) > 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("held or closed bugs name the failing tests, for the Mayor to release: %s", strings.Join(named, "; ")))
	}
}
