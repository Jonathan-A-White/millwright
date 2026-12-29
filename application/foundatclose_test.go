package application_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestParseFoundNotFixed(t *testing.T) {
	cases := []struct {
		name, comment string
		found         bool
		lines         []string
	}{
		{"two lines", "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nFor the rig memory: nothing", true, []string{"A is wrong (a.go:1)", "B is wrong (b.go:2)"}},
		{"bullets and numbers", "Found, not fixed:\n- A (a.go:1)\n* B (b.go:2)\n3. C (c.go:3)", true, []string{"A (a.go:1)", "B (b.go:2)", "C (c.go:3)"}},
		{"the first on the heading's line", "Found, not fixed: A (a.go:1)\nB (b.go:2)", true, []string{"A (a.go:1)", "B (b.go:2)"}},
		{"nothing", "Found, not fixed: nothing\nFor the rig memory: nothing", true, nil},
		{"nothing on its own line", "Found, not fixed:\nNothing.\n", true, nil},
		{"no section", "Done.\nFor the rig memory: nothing", false, nil},
		{"in a sentence", "The step asks for a section headed Found, not fixed: and I wrote one.\nA is wrong", false, nil},
		{"in single quotes", "'Found, not fixed:' is the heading.\nA is wrong", false, nil},
		{"in double quotes", "\"Found, not fixed:\" is the heading.\nA is wrong", false, nil},
		{"in backticks", "`Found, not fixed:` is the heading.\nA is wrong", false, nil},
		{"quoted behind a >", "> Found, not fixed:\n> A is wrong", false, nil},
		{"bold heading", "**Found, not fixed:**\nA (a.go:1)", true, []string{"A (a.go:1)"}},
		{"ends at a blank line after a finding", "Found, not fixed:\nA (a.go:1)\n\nSome prose after.", true, []string{"A (a.go:1)"}},
		{"a blank line before the first finding", "Found, not fixed:\n\nA (a.go:1)", true, []string{"A (a.go:1)"}},
		{"nothing then a blank line ends the section", "Found, not fixed: nothing\n\nNot used: no subagents.", true, nil},
		{"nothing on its own line then a blank line ends the section", "Found, not fixed:\nNothing.\n\nNot used: no subagents, no Fable advice.", true, nil},
		{"an empty heading, a blank line, then a finding", "Found, not fixed:\n\n- a finding (a.go:1)", true, []string{"a finding (a.go:1)"}},
		{"nothing directly followed by a sentence reads the sentence", "Found, not fixed: nothing\nNot used: no subagents.", true, []string{"Not used: no subagents."}},
		{"ends at the next heading", "Found, not fixed:\nA (a.go:1)\nFor common errors:\nx: y", true, []string{"A (a.go:1)"}},
		{"ends at what's new", "Found, not fixed:\nA (a.go:1)\nWhat's new: none", true, []string{"A (a.go:1)"}},
		{"a line twice counts once", "Found, not fixed:\nA (a.go:1)\nA (a.go:1)", true, []string{"A (a.go:1)"}},
		{"the last heading is the section", "Found, not fixed:\nOld\n\nFound, not fixed:\nNew", true, []string{"New"}},
		{"a trailing note in parentheses is no finding (mw-6ww.175.45)",
			"Found, not fixed:\nFiled: A is wrong (a.go:1). AC: go test ./a passes.\nFiled: B is wrong (b.go:2). AC: go test ./b passes.\nFiled: C is wrong (c.go:3). AC: go test ./c passes.\n(I did not run the tests named in these AC lines; the files named are my guess at where each belongs.)\n\nFor the rig memory: nothing",
			true, []string{"Filed: A is wrong (a.go:1). AC: go test ./a passes.", "Filed: B is wrong (b.go:2). AC: go test ./b passes.", "Filed: C is wrong (c.go:3). AC: go test ./c passes."}},
		{"a bulleted note in parentheses is no finding", "Found, not fixed:\n- A (a.go:1)\n- (note: B is by design.)", true, []string{"A (a.go:1)"}},
		{"a note with a parenthesis inside is no finding", "Found, not fixed:\nA (a.go:1)\n(I guessed (a.go) for each.)", true, []string{"A (a.go:1)"}},
		{"a note alone is no finding and says nothing", "Found, not fixed:\n(none seen)\nA (a.go:1)", true, []string{"A (a.go:1)"}},
		{"a note after nothing", "Found, not fixed: nothing\n(I ran no tests.)", true, nil},
		{"a finding that contains a parenthesis is a finding", "Found, not fixed:\nA is wrong (a.go:1) and B too", true, []string{"A is wrong (a.go:1) and B too"}},
		{"a finding that starts with a parenthesis and goes on is a finding", "Found, not fixed:\n(a.go:1) is wrong. AC: go test passes (here)", true, []string{"(a.go:1) is wrong. AC: go test passes (here)"}},
		{"a finding that starts with a parenthesis and ends with one after more text", "Found, not fixed:\n(a.go) is wrong (see b.go)", true, []string{"(a.go) is wrong (see b.go)"}},
		// mw-gq6.1799: 'nothing' or 'none' with its reason after it is no finding.
		{"nothing with its reason in brackets", "Found, not fixed:\nnothing (deliberately left: Mayor's call).", true, nil},
		{"nothing with its reason after a colon", "Found, not fixed:\nNothing: by design.", true, nil},
		{"none with its reason after a comma", "Found, not fixed:\nnone, the sweep found no other", true, nil},
		{"nothing with its reason after an em dash", "Found, not fixed:\nnothing — all covered", true, nil},
		{"nothing with its reason after a semicolon", "Found, not fixed: nothing; all covered", true, nil},
		{"none with its reason after a hyphen", "Found, not fixed:\n- none - all covered", true, nil},
		{"bold nothing with its reason", "Found, not fixed: **nothing** (all covered)", true, nil},
		{"nothing with a reason then a blank line ends the section", "Found, not fixed: nothing (all covered)\n\nNot used: no subagents.", true, nil},
		{"nothing that starts a sentence is a finding", "Found, not fixed:\nNothing stops the clock when the tab sleeps (src/x.ts:12)", true, []string{"Nothing stops the clock when the tab sleeps (src/x.ts:12)"}},
		{"none that starts a sentence is a finding", "Found, not fixed:\nNone of the callers check the error (a.go:3)", true, []string{"None of the callers check the error (a.go:3)"}},
		{"a word that only starts with nothing is a finding", "Found, not fixed:\nNothingness is not handled (a.go:3)", true, []string{"Nothingness is not handled (a.go:3)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := application.ParseFoundNotFixed(c.comment)
			if got.Found != c.found || !slices.Equal(got.Lines, c.lines) {
				t.Errorf("expected found=%v lines %q, got found=%v lines %q", c.found, c.lines, got.Found, got.Lines)
			}
		})
	}
}

// The section changes nothing the other two sections read, written before them
// or, wrongly, after (mw-t5shinh.24).
func TestTheFoundNotFixedSectionChangesWhatTheFactAndCommonErrorReadersRead(t *testing.T) {
	rig := "For the rig memory:\nmw memory add millwright --kind gotcha --subject s --source mw-x.1 \"A sentence.\""
	errs := "For common errors:\nthe-class: the symptom"
	found := "Found, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)"
	plain := application.ParseFactProposals("Done.\n" + errs + "\n" + rig)
	plainErrs := application.ParseCommonErrors("Done.\n" + errs + "\n" + rig)
	if !plain.Found || len(plain.Lines) != 1 || !plainErrs.Found || len(plainErrs.Lines) != 1 {
		t.Fatalf("the fixture is wrong: %+v %+v", plain, plainErrs)
	}
	for name, comment := range map[string]string{
		"before common errors": "Done.\n" + found + "\n" + errs + "\n" + rig,
		"after the rig memory": "Done.\n" + errs + "\n" + rig + "\n" + found,
		"between the two":      "Done.\n" + errs + "\n" + found + "\n" + rig,
	} {
		if got := application.ParseFactProposals(comment); !equalProposals(got, plain) {
			t.Errorf("%s: ParseFactProposals read %+v, expected %+v", name, got, plain)
		}
		if got := application.ParseCommonErrors(comment); !equalErrors(got, plainErrs) {
			t.Errorf("%s: ParseCommonErrors read %+v, expected %+v", name, got, plainErrs)
		}
	}
}

func equalProposals(a, b application.FactProposals) bool {
	return a.Found == b.Found && slices.Equal(a.Lines, b.Lines)
}

func equalErrors(a, b application.CommonErrorProposals) bool {
	return a.Found == b.Found && slices.Equal(a.Lines, b.Lines)
}

// A story landed by a batch files its lines once, as a single landing does.
func TestAStoryLandedByABatchFilesTheLinesOfItsFoundNotFixedSectionOnce(t *testing.T) {
	tracker, rules := aBatchEpicToTest(t)
	ctx := context.Background()
	mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nFor the rig memory: nothing"))
	before := tracker.Stories()

	aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1", "mw-e.2")

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 2 {
		t.Fatalf("expected the 2 lines filed as 2 bugs, got %d: %+v", len(filed), filed)
	}
	for i, line := range []string{"A is wrong (a.go:1)", "B is wrong (b.go:2)"} {
		d := filed[i]
		if d.Story.Title != "[bug] "+line || d.Status != apptest.StatusDeferred || d.EpicID != "mw-e" ||
			!slices.Contains(d.Labels, "bug") || !slices.Contains(d.Labels, "found-at-close") ||
			!strings.Contains(d.Description, "> "+line) || !strings.Contains(d.Description, "Seen by: mw-e.1") {
			t.Errorf("expected a held bug under mw-e quoting %q, got %+v", line, d)
		}
	}
}

// failingToFileBugs is a tracker that cannot file a story.
type failingToFileBugs struct{ *apptest.FakeTracker }

func (failingToFileBugs) CreateStory(context.Context, application.NewStory) (string, error) {
	return "", errors.New("the tracker is away")
}

func TestATrackerThatRefusesTheCreateStillLandsTheStoryAndMailsALostWrite(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nFor the rig memory: nothing"))
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()

	report, err := application.Next{
		Tracker: failingToFileBugs{tracker}, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: mailbox,
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")

	if err != nil || report.Refused || !report.Landed {
		t.Fatalf("expected the story landed in spite of the bugs, got err %v and %+v", err, report)
	}
	mail, _ := mailbox.Inbox(ctx, application.MayorMailbox)
	var lost, landed []application.Message
	for _, m := range mail {
		switch {
		case strings.HasPrefix(m.Subject, "lost write"):
			lost = append(lost, m)
		case strings.HasPrefix(m.Subject, application.MailLanded):
			landed = append(landed, m)
		}
	}
	if len(lost) != 1 || len(landed) != 1 {
		t.Fatalf("expected one lost write mail and one Landed mail, got %+v", mail)
	}
	for _, want := range []string{"mw-x.1", "A is wrong (a.go:1)", "B is wrong (b.go:2)", "the tracker is away", "found-at-close"} {
		if !strings.Contains(lost[0].Subject+lost[0].Body, want) {
			t.Errorf("expected the lost write mail to name %q, got %+v", want, lost[0])
		}
	}
	if strings.Contains(landed[0].Body, "Filed: ") {
		t.Errorf("expected the Landed mail not to claim a bug filed, got %s", landed[0].Body)
	}
	if d, _ := tracker.ShowStory(ctx, "mw-x.1"); d.Status != apptest.StatusClosed {
		t.Errorf("expected mw-x.1 closed, got %q", d.Status)
	}
}

// A finding is the bead already filed when a bead not closed, labelled
// found-at-close, names the same file:line; and the files key is the finding's own
// (mw-gq6.1068).
func TestAFindingNamingTheFileOfAnOpenFoundAtCloseBeadIsNotFiledAgain(t *testing.T) {
	cases := []struct {
		name, title, description, status string
		labels                           []string
		filed                            bool
	}{
		{"the file and line in the title, held", "[bug] gofmt lists cmd/mw/member.go:1", "", apptest.StatusDeferred, []string{"bug", "found-at-close"}, false},
		{"the file with a line, in the description", "[bug] unformatted", "Reworded: cmd/mw/member.go:1 is not gofmt-clean.", apptest.StatusOpen, []string{"bug", "found-at-close"}, false},
		{"closed", "[bug] gofmt lists cmd/mw/member.go:1", "", apptest.StatusClosed, []string{"bug", "found-at-close"}, true},
		{"not found at close", "[bug] gofmt lists cmd/mw/member.go:1", "", apptest.StatusOpen, []string{"bug"}, true},
		{"another file", "[bug] gofmt lists cmd/mw/other.go", "", apptest.StatusOpen, []string{"bug", "found-at-close"}, true},
		{"the finder's own title does not count", "[bug] x", "mw-z.9 (fix cmd/mw/member.go) landed, and its closing comment lists this finding under 'Found, not fixed:':\n\n> unrelated\n", apptest.StatusOpen, []string{"bug", "found-at-close"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tracker, rules := aBatchEpicToTest(t)
			ctx := context.Background()
			tracker.AddStory("mw-e", domain.Story{ID: "mw-e.9", Title: c.title})
			mustDo(t, tracker.SetDescription("mw-e.9", c.description))
			mustDo(t, tracker.SetLabels("mw-e.9", c.labels...))
			mustDo(t, tracker.SetStatus("mw-e.9", c.status))
			mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\nA formatting fault in cmd/mw/member.go:1\nFor the rig memory: nothing"))
			before := tracker.Stories()

			aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1", "mw-e.2")

			filed := theTestersFiled(t, tracker, before)
			if c.filed != (len(filed) == 1) {
				t.Fatalf("expected filed=%v, got %d filed: %+v", c.filed, len(filed), filed)
			}
			if c.filed && filed[0].Merged().Files != "cmd/mw/member.go" {
				t.Errorf("expected the files key of the file the finding names, got %q", filed[0].Merged().Files)
			}
		})
	}
}

// A finding is the bead already filed only when that bead names the same fault:
// the same file:line, or the same symbol and the same fault words; a shared file
// or function alone is a near match, which is filed and named in the mail
// (mw-gq6.1103).
func TestAFindingIsTheBeadAlreadyFiledOnlyWhenItNamesTheSameFault(t *testing.T) {
	cases := []struct {
		name, title, description, finding string
		filed                             bool
	}{
		{
			"the import finding against the docs budget bug",
			"[bug] docs/module-map.md and docs/overview.md are within 22 and 20 bytes of their budgets", "",
			"src/bulk/cut.ts:5 imports ../capture/captureStill from inside the capture module, which docs/module-map.md says never to do",
			true,
		},
		{
			"the same file and another line",
			"[bug] the parser drops a trailing line (application/parse.go:12)", "",
			"The loader reads the file twice (application/parse.go:40)",
			true,
		},
		{
			"the same symbol and other fault words",
			"[bug] `Job` is never reset between runs, so a second run reads the first run's output", "",
			"`Job` is not exported to the dispatcher package",
			true,
		},
		{
			"the same file:line, worded differently",
			"[bug] gofmt lists cmd/mw/member.go (cmd/mw/member.go:1)", "",
			"A formatting fault: cmd/mw/member.go:1 is not gofmt-clean",
			false,
		},
		{
			"the same symbol and the same fault words",
			"[bug] `Job` is never reset between runs, so a second run reads the first run's output", "",
			"A second run reads the first run's output because `Job` is never reset between runs",
			false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tracker, rules := aBatchEpicToTest(t)
			ctx := context.Background()
			tracker.AddStory("mw-e", domain.Story{ID: "mw-e.9", Title: c.title})
			mustDo(t, tracker.SetDescription("mw-e.9", c.description))
			mustDo(t, tracker.SetLabels("mw-e.9", "bug", "found-at-close"))
			mustDo(t, tracker.SetStatus("mw-e.9", apptest.StatusDeferred))
			mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\n"+c.finding+"\nFor the rig memory: nothing"))
			before := tracker.Stories()

			aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1", "mw-e.2")

			filed := theTestersFiled(t, tracker, before)
			if c.filed != (len(filed) == 1) {
				t.Fatalf("expected filed=%v, got %d filed: %+v", c.filed, len(filed), filed)
			}
			if c.filed && (!strings.HasPrefix(filed[0].Story.Title, "[bug] "+c.finding[:min(len(c.finding), 50)]) || !strings.Contains(filed[0].Description, "> "+c.finding) || filed[0].Status != apptest.StatusDeferred ||
				!slices.Contains(filed[0].Labels, "found-at-close")) {
				t.Errorf("expected a held found-at-close bug of the finding, got %+v", filed[0])
			}
		})
	}
}

// A finding that carries its own AC, Sweep and size is filed with them: the AC and
// Sweep in the acceptance, the size in the path, the title the finding alone
// (mw-gq6.1124).
func TestAFindingWithAnACAndASweepIsFiledWithThemInItsAcceptanceAndItsSizeInItsPath(t *testing.T) {
	tracker, rules := aBatchEpicToTest(t)
	ctx := context.Background()
	mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\n"+
		"The parser drops a trailing line (application/parse.go:12). AC: go test ./application -run TestParseKeepsTheLastLine passes. "+
		"Sweep: every other reader of the lines in application/ is checked for the same drop. Size: S. By design? no\n"+
		"For the rig memory: nothing"))
	before := tracker.Stories()

	aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1", "mw-e.2")

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d: %+v", len(filed), filed)
	}
	d := filed[0]
	if d.Story.Title != "[bug] The parser drops a trailing line (application/parse.go:12)" {
		t.Errorf("expected the title to be the finding alone, got %q", d.Story.Title)
	}
	for _, want := range []string{"go test ./application -run TestParseKeepsTheLastLine passes", "Sweep: every other reader of the lines in application/ is checked for the same drop"} {
		if !strings.Contains(d.Acceptance, want) {
			t.Errorf("expected the acceptance to hold %q, got %q", want, d.Acceptance)
		}
	}
	if d.Merged().Size != domain.SizeS {
		t.Errorf("expected the size S from the finding, got %q", d.Merged().Size)
	}
	if d.Merged().Files != "application/parse.go" {
		t.Errorf("expected the files key of the file the finding names, got %q", d.Merged().Files)
	}
	if strings.Contains(d.Description, "AC:") {
		t.Errorf("expected the description to quote the finding, not its AC: %q", d.Description)
	}
	comments, err := tracker.StoryComments(ctx, d.Story.ID)
	mustDo(t, err)
	for _, c := range comments {
		if application.IsHoldComment(c.Text) {
			t.Errorf("expected no hold reason on a bug with an AC, got %q", c.Text)
		}
	}
}

// A story filed from a finding is a different story from the finder: the
// finder's callers_ok is a reason about the finder's files, and its size and
// bump are its own, so none is copied, as mw path set --from copies none
// (mw-gq6.1195).
func TestAFoundStoryFiledAtCloseOutCarriesNoCallersOK(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{
		CallersOK: "adds one new branch; the 44 callers are unchanged",
		Size:      domain.SizeM,
		Bump:      "minor",
		Files:     "application/next.go",
	}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+
		"The parser drops a trailing line (application/parse.go:12). AC: go test ./application -run TestParseKeepsTheLastLine passes. Sweep: the other readers. By design? no\n"+
		"For the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d: %+v", len(filed), filed)
	}
	path := filed[0].Merged()
	if path.CallersOK != "" {
		t.Errorf("expected no callers_ok on the filed story, got %q", path.CallersOK)
	}
	if path.Size != "" {
		t.Errorf("expected no size copied from the finder, got %q", path.Size)
	}
	if path.Bump != "" {
		t.Errorf("expected no bump copied from the finder, got %q", path.Bump)
	}
	if path.Files != "application/parse.go" {
		t.Errorf("expected the files key of the file the finding names, got %q", path.Files)
	}
}

// A bug filed from a finding keeps whole a file name with several dots, and is
// not pinned to the finder's host: the host is about the finder's work
// (mw-gq6.1255, seen on mw-6ww.175.35 and mw-gq6.1248).
func TestAFoundStoryKeepsADottedFileNameWholeAndIsNotPinnedToTheFindersHost(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{
		Host:  "desktop",
		Files: "application/next.go",
	}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+
		"The viewer spec misses a case (tests/e2e/attachment-viewer.spec.ts:12) and the helper test (src/a.test.tsx). AC: go test ./application passes. By design? no\n"+
		"For the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d: %+v", len(filed), filed)
	}
	path := filed[0].Merged()
	if path.Files != "tests/e2e/attachment-viewer.spec.ts,src/a.test.tsx" {
		t.Errorf("expected both dotted file names whole in the files key, got %q", path.Files)
	}
	if path.Host != domain.HostAuto {
		t.Errorf("expected the host auto, not the finder's, got %q", path.Host)
	}
}

// aSingleLandingSaying lands mw-x.1 with the closing comment given and returns
// what it filed and the Landed mail's body.
func aSingleLandingSaying(t *testing.T, comment string) ([]application.StoryDetail, string) {
	t.Helper()
	return aSingleLandingSayingAll(t, comment)
}

// aSingleLandingSayingAll is aSingleLandingSaying for a story with several
// comments, the first written first.
func aSingleLandingSayingAll(t *testing.T, comments ...string) ([]application.StoryDetail, string) {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	for _, comment := range comments {
		mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", comment))
	}
	before := tracker.Stories()
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: mailbox,
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if err != nil || report.Refused || !report.Landed {
		t.Fatalf("expected the story landed, got err %v and %+v", err, report)
	}
	mail, _ := mailbox.Inbox(ctx, application.MayorMailbox)
	body := ""
	for _, m := range mail {
		if strings.HasPrefix(m.Subject, application.MailLanded) {
			body = m.Body
		}
	}
	return theTestersFiled(t, tracker, before), body
}

// A finding is filed at P3: the Mayor raises what he wants worked first.
func TestFoundNotFixedFilesAFindingAtP3(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1). AC: go test ./x passes. By design? no\nFor the rig memory: nothing")
	if len(filed) != 1 || filed[0].Priority != 3 {
		t.Fatalf("expected 1 bug at P3, got %+v", filed)
	}
}

// A Mayor's comment after the Builder's closing comment, with a 'For the rig
// memory:' line and no 'Found, not fixed:' heading, does not withdraw the
// Builder's findings (mw-gq6.1547).
func TestFoundNotFixedOfTheBuildersCommentIsFiledAfterAMayorsCommentWithoutTheSection(t *testing.T) {
	filed, _ := aSingleLandingSayingAll(t,
		"Done.\nFound, not fixed:\nA is wrong (a.go:1). AC: go test ./x passes. By design? no\nB is wrong (b.go:2). AC: go test ./y passes. By design? no\nFor the rig memory: nothing",
		"Re-scoped: the acceptance is met.\nFor the rig memory: as the Builder's comment proposes")
	if len(filed) != 2 {
		t.Fatalf("expected the Builder's 2 findings filed as 2 bugs, got %d: %+v", len(filed), filed)
	}
}

// Four findings file two bugs and one that lists the other two.
func TestFoundAtCloseFilesTwoBugsAndOneListingTheRest(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nC is wrong (c.go:3)\nD is wrong (d.go:4)\nFor the rig memory: nothing")
	if len(filed) != 3 {
		t.Fatalf("expected 2 bugs and 1 listing the rest, got %d: %+v", len(filed), filed)
	}
	var titles []string
	for _, d := range filed {
		titles = append(titles, d.Story.Title)
	}
	slices.Sort(titles)
	want := "[bug] mw-x.1: 2 more findings not fixed, past the first 2"
	if !slices.Contains(titles, want) {
		t.Errorf("expected a bead titled %q, got %q", want, titles)
	}
	last := filed[2]
	if !strings.Contains(last.Description, "C is wrong") || !strings.Contains(last.Description, "D is wrong") {
		t.Errorf("expected the third bug to quote C and D, got %q", last.Description)
	}
}

// A finding the Builder says is by design files nothing, and the Landed mail
// says so.
func TestFoundNotFixedByDesignFilesNothingAndTheMailSaysSo(t *testing.T) {
	filed, mail := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nThe loader reads the file twice (application/load.go:40). AC: go test ./application -run TestLoadReadsOnce passes. By design? yes\nFor the rig memory: nothing")
	if len(filed) != 0 {
		t.Fatalf("expected no bug filed for a by-design finding, got %+v", filed)
	}
	if !strings.Contains(mail, "By design, not filed:") || !strings.Contains(mail, "The loader reads the file twice") {
		t.Errorf("expected the mail to name the by-design finding as not filed, got %q", mail)
	}
}

// A by-design finding does not use up a place of the cap.
func TestFoundNotFixedByDesignFindingsDoNotCountPastTheCap(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1). By design? yes\nB is wrong (b.go:2)\nC is wrong (c.go:3)\nFor the rig memory: nothing")
	if len(filed) != 2 {
		t.Fatalf("expected the 2 other findings filed as 2 bugs, got %+v", filed)
	}
}

// A finding with no AC is still filed, held, with the reason 'no AC from the
// Builder' written as a HELD comment, so nothing is lost.
func TestAFindingWithNoACIsFiledHeldWithTheReasonNoACFromTheBuilder(t *testing.T) {
	tracker, rules := aBatchEpicToTest(t)
	ctx := context.Background()
	mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\nThe parser drops a trailing line (application/parse.go:12)\nFor the rig memory: nothing"))
	before := tracker.Stories()

	aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1", "mw-e.2")

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 || filed[0].Status != apptest.StatusDeferred || filed[0].Acceptance != "" {
		t.Fatalf("expected 1 held bug with no acceptance, got %+v", filed)
	}
	comments, err := tracker.StoryComments(ctx, filed[0].Story.ID)
	mustDo(t, err)
	if len(comments) != 1 || comments[0].Text != application.HeldCommentPrefix+" no AC from the Builder" {
		t.Errorf("expected the hold reason 'HELD: no AC from the Builder', got %+v", comments)
	}
}

func TestParseFoundItem(t *testing.T) {
	cases := []struct {
		name, line, what, ac, sweep string
		size                        domain.Size
		byDesign                    string
	}{
		{"bare", "A is wrong (a.go:1)", "A is wrong (a.go:1)", "", "", "", ""},
		{"all four", "A is wrong (a.go:1). AC: go test ./x passes. Sweep: grep the rest. Size: m. By design? yes", "A is wrong (a.go:1)", "go test ./x passes", "grep the rest", domain.SizeM, "yes"},
		{"by design with a colon", "A (a.go:1) AC: go vet ./... exits 0; By design?: no", "A (a.go:1)", "go vet ./... exits 0", "", "", "no"},
		{"an unknown size is none", "A (a.go:1) AC: x. Size: huge", "A (a.go:1)", "x", "", "", ""},
		{"a word ending in ac is no marker", "The mac: address is wrong (a.go:1)", "The mac: address is wrong (a.go:1)", "", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := application.ParseFoundItem(c.line)
			if got.What != c.what || got.AC != c.ac || got.Sweep != c.sweep || got.Size != c.size || got.ByDesign != c.byDesign {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// aStoryLandedWithAFinding lands mw-x.1 with a closing comment holding finding
// under 'Found, not fixed:' while mw-x.9, a held found-at-close bead, is open,
// and gives the vault the close-out wrote into.
func aStoryLandedWithAFinding(t *testing.T, finding, otherTitle, otherDescription string) *fakeVault {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "application/next.go"}})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.9", Title: otherTitle})
	mustDo(t, tracker.SetDescription("mw-x.9", otherDescription))
	mustDo(t, tracker.SetLabels("mw-x.9", "bug", "found-at-close"))
	mustDo(t, tracker.SetStatus("mw-x.9", apptest.StatusDeferred))
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+finding+"\nFor the rig memory: nothing"))
	vault := newFakeVault()
	vault.written["mw-x.1/next-1.log"] = "close-out started 2026-11-13T10:00:00Z\n"
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)
	return vault
}

// A finding joined to an open bead, or filed as a near match of one, is said in
// the close-out's log, runs/<story>/next-<n>.log: the finding, the bead and the
// rule that matched, so that a wrong join can be found afterwards (mw-gq6.1107).
func TestAJoinOfAFindingToAnOpenBeadIsWrittenInTheCloseOutsLog(t *testing.T) {
	cases := []struct {
		name, finding, title, description string
		wants                             []string
	}{
		{
			"the same file and line",
			"A formatting fault: cmd/mw/member.go:1 is not gofmt-clean",
			"[bug] gofmt lists cmd/mw/member.go (cmd/mw/member.go:1)", "",
			[]string{"A formatting fault: cmd/mw/member.go:1 is not gofmt-clean", "mw-x.9", "cmd/mw/member.go:1"},
		},
		{
			"the same symbol and fault words",
			"A second run reads the first run's output because `Job` is never reset between runs",
			"[bug] `Job` is never reset between runs, so a second run reads the first run's output", "",
			[]string{"`Job` is never reset between runs", "mw-x.9", "Job", "second", "output"},
		},
		{
			"a near match",
			"The loader reads the file twice (application/parse.go:40)",
			"[bug] the parser drops a trailing line (application/parse.go:12)", "",
			[]string{"The loader reads the file twice", "mw-x.9", "near", "application/parse.go"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			vault := aStoryLandedWithAFinding(t, c.finding, c.title, c.description)
			log := vault.written["mw-x.1/next-1.log"]
			if !strings.HasPrefix(log, "close-out started 2026-11-13T10:00:00Z\n") {
				t.Errorf("expected what the log held kept, got %q", log)
			}
			var line string
			for _, l := range strings.Split(log, "\n") {
				if strings.Contains(l, "mw-x.9") {
					line = l
				}
			}
			if line == "" {
				t.Fatalf("expected one line of the log to name mw-x.9, got %q", log)
			}
			for _, want := range c.wants {
				if !strings.Contains(line, want) {
					t.Errorf("expected the line to say %q, got %q", want, line)
				}
			}
			if strings.Count(log, "mw-x.9") != 1 {
				t.Errorf("expected exactly one line naming mw-x.9, got %q", log)
			}
		})
	}
}

// mw-gq6.1288: a bug filed from a finding under an epic that says why its host
// stays is worked on that host, not on any host.
func TestAFoundStoryOfAnEpicWithAHostWhyKeepsTheEpicsHost(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature",
		Host: "laptop", HostWhy: "the Morpheus cache is made on the Laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "application/next.go"}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+
		"The parser drops a line (application/next.go:12). AC: go test ./application passes. By design? no\n"+
		"For the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "cloud2",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)
	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0].Merged(); got.Host != "laptop" || got.HostWhy == "" {
		t.Errorf("expected the epic's host=laptop and its why, got host=%q host_why=%q", got.Host, got.HostWhy)
	}
}

// aFindingOfAnotherRigRun files the findings text said by a story of lampas
// (rig lampas, branch main, formula tdd-feature, files package.json) and
// returns the bugs filed. A story of cairn sits in the tracker with its own
// branch, formula and model, as the only place the rig's defaults are read from.
func aFindingOfAnotherRigRun(t *testing.T, finding string) []domain.Path {
	t.Helper()
	var paths []domain.Path
	for _, d := range aFindingOfAnotherRigFiled(t, finding) {
		paths = append(paths, d.Merged())
	}
	return paths
}

// aFindingOfAnotherRigFiled is aFindingOfAnotherRigRun's bugs as filed, with the
// epic each sits under.
func aFindingOfAnotherRigFiled(t *testing.T, finding string) []application.StoryDetail {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-c", domain.Path{Rig: "cairn", Branch: "trunk", Harness: domain.HarnessClaude, Model: "opus", Effort: "medium", Formula: "plain", Host: "laptop"})
	tracker.AddStory("mw-c", domain.Story{ID: "mw-c.1", Title: "A cairn story", Overrides: domain.Path{Files: "src/a.ts"}})
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "package.json"}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+finding+"\nFor the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"lampas": "/rigs/lampas", "cairn": "/rigs/Cairn", "legend": "/rigs/legend", "millwright": "/home/jwhite/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)
	return theTestersFiled(t, tracker, before)
}

// A finding that names a file of another rig by that rig's directory is filed
// in that rig, with that rig's defaults and the file without the prefix, not
// with the reporting story's rig (mw-6ww.175.72, mw-gq6.1317).
func TestFoundAtCloseFindingNamingAnotherRigsFileIsFiledInThatRig(t *testing.T) {
	filed := aFindingOfAnotherRigRun(t, "Cairn carries the same fault (Cairn/vite.config.ts:19). AC: go test ./application passes. By design? no")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	got := filed[0]
	if got.Rig != "cairn" || got.Files != "vite.config.ts" {
		t.Errorf("expected rig=cairn files=vite.config.ts, got rig=%q files=%q", got.Rig, got.Files)
	}
	if got.Branch != "trunk" || got.Formula != "plain" || got.Model != "opus" || got.Effort != "medium" {
		t.Errorf("expected the defaults of cairn's own story (branch trunk, formula plain, opus, medium), got %s", got.Summary())
	}
	if got.Host != domain.HostAuto {
		t.Errorf("expected host auto, got %q", got.Host)
	}
}

// A finding of another rig named in its words, its files bare, is that rig's.
func TestFoundAtCloseFindingNamingAnotherRigInItsWordsIsFiledInThatRig(t *testing.T) {
	filed := aFindingOfAnotherRigRun(t, "In legend the build config drops the base (vite.config.ts:31). AC: go test ./application passes. By design? no")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0]; got.Rig != "legend" || got.Files != "vite.config.ts" {
		t.Errorf("expected rig=legend files=vite.config.ts, got rig=%q files=%q", got.Rig, got.Files)
	}
}

// A rig named like a common word (legend) in the prose of a finding about the
// finder's own rig, with no file of another rig, does not move the bug to that
// rig (mw-gq6.1350).
func TestFoundAtCloseFindingUsingARigNameAsACommonWordKeepsItsRig(t *testing.T) {
	for name, finding := range map[string]string{
		"the":  "The parser drops the legend of the table (package.json:3). AC: go test ./application passes. By design? no",
		"a":    "The config is a legend for the build (package.json:3). AC: go test ./application passes. By design? no",
		"this": "This legend is dropped by the config (package.json:3). AC: go test ./application passes. By design? no",
	} {
		t.Run(name, func(t *testing.T) {
			filed := aFindingOfAnotherRigRun(t, finding)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			if got := filed[0]; got.Rig != "lampas" || got.Files != "package.json" {
				t.Errorf("expected rig=lampas files=package.json, got %s", got.Summary())
			}
		})
	}
}

// A finding of a story on rig R is filed on rig R when the only trace of another
// rig is a rig's name inside a file it names (a folder or a file name that is
// not led by that rig's directory): the file's own words are not the finding's
// words about a rig (mw-gq6.1754, seen on mw-2ky9evf: infrastructure/postern/
// transcriber.go of a millwright story was filed with rig=postern).
func TestFoundAtCloseRigNameInsideAFilesPathDoesNotMoveTheBug(t *testing.T) {
	for name, c := range map[string]struct{ finding, files string }{
		"a folder of the path": {
			"The reader drops a row (infrastructure/legend/transcriber.go:12). AC: go test ./application passes. By design? no",
			"infrastructure/legend/transcriber.go",
		},
		"a bare file name": {
			"The reader drops a row (legend.go:12). AC: go test ./application passes. By design? no",
			"legend.go",
		},
		"a folder and another file": {
			"The reader drops a row (infrastructure/Cairn/reader.go:12 and package.json:3). AC: go test ./application passes. By design? no",
			"infrastructure/Cairn/reader.go,package.json",
		},
	} {
		t.Run(name, func(t *testing.T) {
			filed := aFindingOfAnotherRigRun(t, c.finding)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			if got := filed[0]; got.Rig != "lampas" || got.Files != c.files || got.Branch != "main" {
				t.Errorf("expected rig=lampas files=%s branch=main, got %s", c.files, got.Summary())
			}
		})
	}
}

// A path with a '/' and no extension in a finding's words (the command
// /home/jwhite/millwright/contrib/mw-under-load) is a path and not a word about
// the rig named inside it, so a finding of a lampas story naming a lampas file is
// filed in lampas under the finder's epic (mw-gq6.2011, seen on mw-dlec0x0, whose
// rig came out millwright and its parent none).
func TestFoundAtCloseRigNameInsideAnExtensionlessPathDoesNotMoveTheBug(t *testing.T) {
	for name, said := range map[string]string{
		"an absolute path": "The flake fails under /home/jwhite/millwright/contrib/mw-under-load npx vitest run (tests/unit/late-traversal.test.ts:30).",
		"a home path":      "The flake fails under ~/millwright/contrib/mw-under-load npx vitest run (tests/unit/late-traversal.test.ts:30).",
		"a relative path":  "The flake fails under millwright/contrib/mw-under-load npx vitest run (tests/unit/late-traversal.test.ts:30).",
		"a dotted path":    "The flake fails under ./millwright/contrib/mw-under-load npx vitest run (tests/unit/late-traversal.test.ts:30).",
		"in the AC too":    "The flake fails (tests/unit/late-traversal.test.ts:30). AC: /home/jwhite/millwright/contrib/mw-under-load npx vitest run tests/unit/late-traversal.test.ts passes.",
	} {
		t.Run(name, func(t *testing.T) {
			filed := aFindingOfAnotherRigFiled(t, said+" By design? no")
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			got := filed[0]
			if m := got.Merged(); m.Rig != "lampas" || m.Files != "tests/unit/late-traversal.test.ts" {
				t.Errorf("expected rig=lampas files=tests/unit/late-traversal.test.ts, got %s (files %q)", m.Summary(), m.Files)
			}
			if got.EpicID != "mw-x" {
				t.Errorf("expected the bug under the finder's epic mw-x, got epic %q", got.EpicID)
			}
		})
	}
}

// A rig named in a finding's words, not inside a path, still moves the bug there
// when the finding also names a path with no extension.
func TestFoundAtCloseRigNamedBesideAnExtensionlessPathStillMovesTheBug(t *testing.T) {
	filed := aFindingOfAnotherRigRun(t, "In legend the run under /home/jwhite/millwright/contrib/mw-under-load drops the base (vite.config.ts:31). AC: go test ./application passes. By design? no")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0]; got.Rig != "legend" || got.Files != "vite.config.ts" {
		t.Errorf("expected rig=legend files=vite.config.ts, got %s", got.Summary())
	}
}

// A finding whose rig cannot be told is filed with no rig, never the reporting
// story's: its files name two other rigs, or one of them and one of its own.
func TestFoundAtCloseFindingWhoseRigCannotBeToldIsFiledWithNoRig(t *testing.T) {
	for name, finding := range map[string]string{
		"two other rigs":          "Both carry it (Cairn/vite.config.ts:19 and legend/vite.config.ts:31). AC: go test ./application passes. By design? no",
		"another rig and its own": "The fault is in Cairn/vite.config.ts:19 and in package.json:3. AC: go test ./application passes. By design? no",
	} {
		t.Run(name, func(t *testing.T) {
			filed := aFindingOfAnotherRigRun(t, finding)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			if got := filed[0]; got.Rig != "" {
				t.Errorf("expected no rig, got rig=%q (%s)", got.Rig, got.Summary())
			}
		})
	}
}

// A finding that names only the reporting rig's own files is filed as before.
func TestFoundAtCloseFindingNamingOnlyTheReportingRigsFilesKeepsItsRig(t *testing.T) {
	filed := aFindingOfAnotherRigRun(t, "The config drops the base (package.json:3). AC: go test ./application passes. By design? no")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0]; got.Rig != "lampas" || got.Files != "package.json" || got.Branch != "main" {
		t.Errorf("expected rig=lampas files=package.json branch=main, got %s", got.Summary())
	}
}

// A bare file name that a path with a folder in the same finding ends with is
// that path's own second mention, so the files key keeps the path alone; a bare
// name named alone stays (mw-gq6.1415, seen on mw-indx1x6.92).
func TestFoundAtCloseFilesDropsABareNameItsFullPathNames(t *testing.T) {
	cases := []struct {
		name, finding, want string
	}{
		{
			"the path then its bare name",
			"The step reads the wrong table (features/steps/sermons.steps.tsx:87) and again in sermons.steps.tsx:246. AC: go test ./application passes. By design? no",
			"features/steps/sermons.steps.tsx",
		},
		{
			"the bare name first",
			"The step in sermons.steps.tsx:246 matches twice, as in features/steps/sermons.steps.tsx:87. AC: go test ./application passes. By design? no",
			"features/steps/sermons.steps.tsx",
		},
		{
			"a bare name alone",
			"The reader drops a row (Reader.tsx:12). AC: go test ./application passes. By design? no",
			"Reader.tsx",
		},
		{
			"a bare name of another file stays",
			"The step reads the wrong table (features/steps/sermons.steps.tsx:87) and Reader.tsx:12 too. AC: go test ./application passes. By design? no",
			"features/steps/sermons.steps.tsx,Reader.tsx",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			filed := aFindingOfAnotherRigRun(t, c.finding)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			if got := filed[0].Files; got != c.want {
				t.Errorf("expected the files key %q, got %q", c.want, got)
			}
		})
	}
}

// The rig a finding is about is read from the same list of files, so a bare name
// beside the full path of another rig's file does not make the finding's files
// mixed (mw-gq6.1415).
func TestFoundAtCloseRigReadingDropsABareNameItsFullPathNames(t *testing.T) {
	filed := aFindingOfAnotherRigRun(t, "Cairn drops a row (Cairn/src/sermons.steps.tsx:87) and again in sermons.steps.tsx:246. AC: go test ./application passes. By design? no")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0]; got.Rig != "cairn" || got.Files != "src/sermons.steps.tsx" {
		t.Errorf("expected rig=cairn files=src/sermons.steps.tsx, got rig=%q files=%q", got.Rig, got.Files)
	}
}

// aFindingMeetingAStoryRun files the finding said by a landed story of lampas
// and returns what was filed and the tracker, with one other story in the
// tracker: in the epic of rig, with status and title and description as given.
func aFindingMeetingAStoryRun(t *testing.T, finding, rig, status, title, description string) ([]application.StoryDetail, *apptest.FakeTracker) {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-c", domain.Path{Rig: "cairn", Branch: "trunk", Harness: domain.HarnessClaude, Model: "opus", Effort: "medium", Formula: "plain", Host: "laptop"})
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "package.json"}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+finding+"\nFor the rig memory: nothing"))
	epic := map[string]string{"lampas": "mw-x", "cairn": "mw-c"}[rig]
	tracker.AddStory(epic, domain.Story{ID: epic + ".9", Title: title})
	mustDo(t, tracker.SetDescription(epic+".9", description))
	mustDo(t, tracker.SetStatus(epic+".9", status))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"lampas": "/rigs/lampas", "cairn": "/rigs/Cairn"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)
	return theTestersFiled(t, tracker, before), tracker
}

const aFindingOfTheSectionsLeftOut = "Several sections are left out of data/sections.json although their title prints a text. AC: go test ./application passes. By design? no"

// A bug filed for a finding that a story of the same rig, being worked now,
// names the same file and fault words of, waits on that story and says it may
// duplicate it; it is not released (mw-gq6.1440).
func TestFoundNotFixedNamingAnInProgressStoryWaitsOnIt(t *testing.T) {
	filed, tracker := aFindingMeetingAStoryRun(t, aFindingOfTheSectionsLeftOut, "lampas", apptest.StatusInProgress,
		"Add the sections left out of data/sections.json", "The sections whose title prints a text are left out of data/sections.json; add them.")
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	bug := filed[0]
	if bug.Status != apptest.StatusDeferred {
		t.Errorf("expected the bug held, got status %q", bug.Status)
	}
	if !slices.Contains(bug.Needs, "mw-x.9") {
		t.Errorf("expected the bug to wait on mw-x.9, got needs %v", bug.Needs)
	}
	if !slices.ContainsFunc(tracker.Comments(bug.Story.ID), func(c string) bool { return strings.Contains(c, "may duplicate mw-x.9") }) {
		t.Errorf("expected a 'may duplicate mw-x.9' note, got %v", tracker.Comments(bug.Story.ID))
	}
}

// A story of another rig, a closed one, one not being worked, or one that
// shares only a word or only the file is not named a possible duplicate and is
// not waited on.
func TestFoundNotFixedMeetingNoStoryInFlightOfItsRigWaitsOnNothing(t *testing.T) {
	cases := []struct{ name, rig, status, title, description string }{
		{"another rig", "cairn", apptest.StatusInProgress, "Add the sections left out of data/sections.json", "The sections whose title prints a text are left out of data/sections.json."},
		{"closed", "lampas", apptest.StatusClosed, "Add the sections left out of data/sections.json", "The sections whose title prints a text are left out of data/sections.json."},
		{"not claimed", "lampas", apptest.StatusOpen, "Add the sections left out of data/sections.json", "The sections whose title prints a text are left out of data/sections.json."},
		{"one shared word", "lampas", apptest.StatusInProgress, "Pair the sections in the Lampas LXX list", "The pairing drops a verse."},
		{"only the file", "lampas", apptest.StatusInProgress, "Sort data/sections.json by date", "The file is sorted by the year."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			filed, tracker := aFindingMeetingAStoryRun(t, aFindingOfTheSectionsLeftOut, c.rig, c.status, c.title, c.description)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d", len(filed))
			}
			if len(filed[0].Needs) != 0 {
				t.Errorf("expected no wait, got needs %v", filed[0].Needs)
			}
			for _, note := range tracker.Comments(filed[0].Story.ID) {
				if strings.Contains(note, "may duplicate") {
					t.Errorf("expected no duplicate note, got %q", note)
				}
			}
		})
	}
}

// A bug filed from a finding runs on the rig's default route, sonnet at high
// effort, and not on the finder's model and effort: the finder's are about its
// own work, and a dearer model needs its reason written. The rig, branch,
// harness, formula and host are copied as before, and the description names the
// finder's model and effort so the Mayor may raise the bug with a reason
// (mw-gq6.1426).
func TestAFoundStoryRunsOnSonnetHighNotOnTheFindersFableXHighAndSaysWhatTheFinderRanOn(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "fable", Effort: "xhigh", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "application/next.go"}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+
		"The parser drops a trailing line (application/parse.go:12). AC: go test ./application -run TestParseKeepsTheLastLine passes. By design? no\n"+
		"For the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)

	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d: %+v", len(filed), filed)
	}
	got := filed[0].Merged()
	if got.Model != domain.ModelSonnet || got.Effort != domain.EffortHigh {
		t.Errorf("expected sonnet/high, got %s/%s", got.Model, got.Effort)
	}
	if got.Rig != "millwright" || got.Branch != "main" || got.Harness != domain.HarnessClaude || got.Formula != "tdd-feature" || got.Host != domain.HostAuto {
		t.Errorf("expected rig, branch, harness, formula copied and host auto, got %s", got.Summary())
	}
	line := ""
	for _, l := range strings.Split(filed[0].Description, "\n") {
		if strings.HasPrefix(l, "Finder mw-x.1 ran on ") {
			line = l
		}
	}
	if !strings.Contains(line, "fable/xhigh") || !strings.Contains(line, "sonnet/high") {
		t.Errorf("expected a line naming the finder's fable/xhigh and the bug's sonnet/high, got %q in:\n%s", line, filed[0].Description)
	}
}

// A bug of another rig whose newest story is not known gets the default route
// too, not the finder's model and effort (mw-gq6.1426).
func TestAFoundStoryOfAnotherRigWithNoKnownStoryRunsOnSonnetHigh(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "fable", Effort: "xhigh", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "package.json"}})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+
		"Both carry it (Cairn/vite.config.ts:19 and legend/vite.config.ts:31). AC: go test ./application passes. By design? no\nFor the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	_, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"lampas": "/rigs/lampas", "cairn": "/rigs/Cairn", "legend": "/rigs/legend"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	mustDo(t, err)
	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d", len(filed))
	}
	if got := filed[0].Merged(); got.Model != domain.ModelSonnet || got.Effort != domain.EffortHigh {
		t.Errorf("expected sonnet/high, got %s/%s", got.Model, got.Effort)
	}
	if !strings.Contains(filed[0].Description, "Finder mw-x.1 ran on fable/xhigh") {
		t.Errorf("expected the finder's route named, got:\n%s", filed[0].Description)
	}
}

// The bead that lists the findings past the cap carries the Builder's AC and
// Sweep of the one past it, the Sweep on a line of its own, so dispatch does not
// refuse it for want of a sweep (mw-gq6.1627).
func TestFoundAtCloseOverflowBeadHoldsTheACAndSweepOfTheThirdFinding(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nC is wrong (c.go:3). AC: go test ./x -run TestC passes. Sweep: grep the other readers. Size: S. By design? no\nFor the rig memory: nothing")
	if len(filed) != 3 {
		t.Fatalf("expected 3 bugs, got %d: %+v", len(filed), filed)
	}
	over := filed[2]
	if !strings.Contains(over.Story.Title, "1 more findings not fixed") {
		t.Fatalf("expected the overflow bead last, got %q", over.Story.Title)
	}
	if !strings.Contains(over.Acceptance, "go test ./x -run TestC passes") {
		t.Errorf("expected the AC of the third finding in the acceptance, got %q", over.Acceptance)
	}
	if !slices.Contains(strings.Split(over.Acceptance, "\n"), "Sweep: grep the other readers") {
		t.Errorf("expected the Sweep on a line of its own, got %q", over.Acceptance)
	}
	if domain.SweepOf(over.Acceptance) != domain.SweepGiven {
		t.Errorf("expected the acceptance to pass the sweep rule, got %q", over.Acceptance)
	}
}

// With two findings past the cap, each one's AC is in the acceptance, labelled
// with its finding; one with no AC leaves nothing of its own.
func TestFoundAtCloseOverflowBeadHoldsEachFindingsACLabelled(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nC is wrong (c.go:3). AC: go test ./c passes. Sweep: look at c\nD is wrong (d.go:4). AC: go test ./d passes. Sweep: look at d\nFor the rig memory: nothing")
	if len(filed) != 3 {
		t.Fatalf("expected 3 bugs, got %d: %+v", len(filed), filed)
	}
	acc := filed[2].Acceptance
	for _, want := range []string{"C is wrong (c.go:3)", "go test ./c passes", "Sweep: look at c", "D is wrong (d.go:4)", "go test ./d passes", "Sweep: look at d"} {
		if !strings.Contains(acc, want) {
			t.Errorf("expected the acceptance to hold %q, got %q", want, acc)
		}
	}
	cIdx, dIdx := strings.Index(acc, "go test ./c"), strings.Index(acc, "go test ./d")
	if strings.Index(acc, "D is wrong") < cIdx || dIdx < strings.Index(acc, "Sweep: look at c") {
		t.Errorf("expected each AC beside its own finding, got %q", acc)
	}
}

// Findings past the cap that give no AC leave the overflow bead held, as before.
func TestFoundAtCloseOverflowBeadWithNoACIsHeldForIt(t *testing.T) {
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nB is wrong (b.go:2)\nC is wrong (c.go:3)\nFor the rig memory: nothing")
	if len(filed) != 3 || filed[2].Acceptance != "" || filed[2].Status != apptest.StatusDeferred {
		t.Fatalf("expected a held overflow bead with no acceptance, got %+v", filed)
	}
}

// A finding whose fault a bead closed since the finder's branch forked holds
// (landed, or closed as superseded naming the bead that carries it) is not filed
// again: the finder's branch saw the fault unfixed, and it is not now. A bead
// closed before the branch forked is no such bead, and the finding is filed
// (mw-gq6.1638).
func TestAFindingWhoseFaultAClosedBeadHoldsIsNotFiledAgain(t *testing.T) {
	forked := time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)
	const finding = "`CureLeavesFault` leaves the claude login fault standing after the cure (infrastructure/doctor/claudelogin.go:40)"
	const fixed = "Make the claude login cure change what it names: `CureLeavesFault` left the claude login fault standing after the cure."
	cases := []struct {
		name      string
		closedAt  time.Time
		reason    string
		carrier   bool
		wantFiled bool
		wantID    string
	}{
		{"landed since the branch forked", forked.Add(48 * time.Minute), "landed", false, false, "mw-x.18"},
		{"superseded since the branch forked, by a bead that carries it", forked.Add(50 * time.Minute), "Superseded by mw-x.17", true, false, "mw-x.17"},
		{"closed before the branch forked", forked.Add(-time.Hour), "landed", false, true, ""},
		{"closed with no time known", time.Time{}, "landed", false, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tracker := apptest.NewFakeTracker()
			tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
			tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A landed story", Overrides: domain.Path{Files: "application/next.go"}})
			tracker.AddStory("mw-x", domain.Story{ID: "mw-x.18", Title: "Make the claude login cure change what it names"})
			mustDo(t, tracker.SetDescription("mw-x.18", fixed))
			if c.carrier {
				tracker.AddStory("mw-x", domain.Story{ID: "mw-x.17", Title: "Fold the claude login and battery cures"})
				mustDo(t, tracker.SetDescription("mw-x.17", fixed))
				mustDo(t, tracker.SetStatus("mw-x.17", apptest.StatusClosed))
				mustDo(t, tracker.SetClosedAt("mw-x.17", c.closedAt))
			}
			mustDo(t, tracker.CloseStory(ctx, "mw-x.18", c.reason))
			mustDo(t, tracker.SetClosedAt("mw-x.18", c.closedAt))
			mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
			mustDo(t, tracker.SetStarted("mw-x.1", forked))
			mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
			mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+finding+"\nFor the rig memory: nothing"))
			before := tracker.Stories()
			vault := newFakeVault()
			vault.written["mw-x.1/next-1.log"] = "close-out started 2026-11-22T04:57:00Z\n"
			lands := &fakeRetryLanding{}

			report, err := application.Next{
				Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
				Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
				Seat: "builder", Host: "laptop",
				Rigs: map[string]string{"millwright": "/rigs/millwright"},
				Out:  io.Discard, Err: io.Discard,
			}.Run(ctx, "mw-x.1")
			mustDo(t, err)

			filed := theTestersFiled(t, tracker, before)
			if c.wantFiled != (len(filed) == 1) {
				t.Fatalf("expected filed=%v, got %d filed: %+v", c.wantFiled, len(filed), filed)
			}
			if c.wantFiled {
				return
			}
			want := "already filed as " + c.wantID
			if !slices.ContainsFunc(report.Notes, func(n string) bool { return strings.Contains(n, want) }) {
				t.Errorf("expected a note %q, got %v", want, report.Notes)
			}
			if log := vault.written["mw-x.1/next-1.log"]; !strings.Contains(log, c.wantID) || !strings.Contains(log, "closed since its branch forked") {
				t.Errorf("expected the close-out's log to say the join to %s, got %q", c.wantID, log)
			}
		})
	}
}

// aFindingOfStoryUnder lands mw-e.1 with one finding, in an epic the test
// has already shaped, and reports the bugs filed and the notes.
func aFindingOfStoryUnder(t *testing.T, tracker *apptest.FakeTracker) ([]application.StoryDetail, []string) {
	t.Helper()
	ctx := context.Background()
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{LastStoryLabels: []string{"demo"}})
	mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "Done.\nFound, not fixed:\nA is wrong (a.go:1)\nFor the rig memory: nothing"))
	before := tracker.Stories()
	report := aBatchLandedWithTesters(t, application.TesterTrial{}, tracker, rules, "mw-e.1")
	filed := theTestersFiled(t, tracker, before)
	// The filing note is on the bug itself, and in the landing's notes.
	notes := append([]string(nil), report.Notes...)
	for _, d := range filed {
		comments, err := tracker.StoryComments(ctx, d.Story.ID)
		mustDo(t, err)
		for _, c := range comments {
			notes = append(notes, c.Text)
		}
	}
	return filed, notes
}

// A finder's bug goes under the open epic the closed parent's reason says its
// work moved to, else under the nearest open ancestor, and the note says which
// and why (mw-gq6.1720).
func TestAFinderBugUnderAClosedEpicGoesToItsOpenSuccessor(t *testing.T) {
	lampas := domain.Path{Rig: "lampas", Branch: "main"}
	t.Run("the epic its close reason says the work moved to", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		tracker.AddEpic("mw-e", lampas)
		tracker.AddEpic("mw-new", lampas)
		tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Build the page"})
		tracker.ShutEpic("mw-e", "first demo accepted, open work moved to mw-new")

		filed, notes := aFindingOfStoryUnder(t, tracker)

		if len(filed) != 1 || filed[0].EpicID != "mw-new" {
			t.Fatalf("expected one bug under mw-new, got %+v", filed)
		}
		if !slices.ContainsFunc(notes, func(n string) bool {
			return strings.Contains(n, "under mw-new, not under mw-e") && strings.Contains(n, "moved")
		}) {
			t.Errorf("expected a note naming mw-new as chosen over the closed mw-e and why, got %q", notes)
		}
	})
	t.Run("the nearest open ancestor when the reason names none", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		tracker.AddEpic("mw-top", lampas)
		tracker.AddChildEpic("mw-top", "mw-e", "A wave")
		tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Build the page"})
		tracker.ShutEpic("mw-e", "wave done")

		filed, notes := aFindingOfStoryUnder(t, tracker)

		if len(filed) != 1 || filed[0].EpicID != "mw-top" {
			t.Fatalf("expected one bug under mw-top, got %+v", filed)
		}
		if !slices.ContainsFunc(notes, func(n string) bool {
			return strings.Contains(n, "under mw-top, not under mw-e") && strings.Contains(n, "nearest open ancestor")
		}) {
			t.Errorf("expected a note naming mw-top as the nearest open ancestor, got %q", notes)
		}
	})
	t.Run("an epic that is open keeps its bug", func(t *testing.T) {
		tracker, _ := aBatchEpicToTest(t)
		filed, notes := aFindingOfStoryUnder(t, tracker)
		if len(filed) != 1 || filed[0].EpicID != "mw-e" {
			t.Fatalf("expected one bug under mw-e, got %+v", filed)
		}
		for _, n := range notes {
			if strings.Contains(n, "not under") {
				t.Errorf("expected no parent note for an open epic, got %q", n)
			}
		}
	})
	t.Run("no parent when every epic above is closed", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		tracker.AddEpic("mw-e", lampas)
		tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Build the page"})
		tracker.ShutEpic("mw-e", "done")

		filed, notes := aFindingOfStoryUnder(t, tracker)

		if len(filed) != 1 || filed[0].EpicID != "" || filed[0].Story.Overrides.Rig != "lampas" {
			t.Fatalf("expected one bug under no epic, still pathed to lampas, got %+v", filed)
		}
		if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "under no parent, not under mw-e") }) {
			t.Errorf("expected a note naming that no open parent was found, got %q", notes)
		}
	})
}

// A sent-back attempt that says 'Found, not fixed: nothing' does not hide the
// first attempt's findings (mw-gq6.1581), as its 'For the rig memory: nothing'
// does not hide the first attempt's lines (mw-gq6.1258).
func TestASentBackAttemptsNothingDoesNotHideTheFirstAttemptsFoundLines(t *testing.T) {
	filed, _ := aSingleLandingSayingAll(t,
		"Done.\nFound, not fixed:\nA is wrong (a.go:1). AC: go test ./x passes. By design? no\nFor the rig memory: nothing",
		"Changed no code.\nFound, not fixed: nothing\nFor the rig memory: nothing")
	if len(filed) != 1 || !strings.Contains(filed[0].Story.Title, "A is wrong (a.go:1)") {
		t.Fatalf("expected the first attempt's finding filed, got %d: %+v", len(filed), filed)
	}
}

// aBeadBesideALegendFinding is the one other bead in the tracker when a legend
// story lands with a finding: its rig ("" for none), and whether it is closed
// (since the finder's branch forked) or carries the finding's very title.
type aBeadBesideALegendFinding struct {
	rig       string
	closed    bool
	sameTitle bool
}

const aLegendFinding = "The precache guard lets a stale shell through (src/precacheGuard.ts:64). AC: npm test passes. By design? no"

// aLegendFindingBeside lands a legend story with aLegendFinding while other is in
// the tracker, and gives the bugs filed and the report's notes.
func aLegendFindingBeside(t *testing.T, other aBeadBesideALegendFinding) ([]application.StoryDetail, []string) {
	t.Helper()
	ctx := context.Background()
	forked := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	path := domain.Path{Rig: "legend", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-l", path)
	path.Rig = other.rig
	tracker.AddEpic("mw-o", path)
	tracker.AddStory("mw-l", domain.Story{ID: "mw-l.1", Title: "A landed story", Overrides: domain.Path{Files: "src/app.ts"}})

	title := "[bug] The service worker keeps an old shell"
	if other.sameTitle {
		title = "[bug] " + application.ParseFoundItem(aLegendFinding).What
	}
	tracker.AddStory("mw-o", domain.Story{ID: "mw-o.9", Title: title})
	if !other.sameTitle {
		mustDo(t, tracker.SetDescription("mw-o.9", "The precache guard lets a stale shell through (src/precacheGuard.ts:64)."))
	}
	mustDo(t, tracker.SetLabels("mw-o.9", "bug", "found-at-close"))
	mustDo(t, tracker.SetStatus("mw-o.9", apptest.StatusDeferred))
	if other.closed {
		mustDo(t, tracker.CloseStory(ctx, "mw-o.9", "landed"))
		mustDo(t, tracker.SetClosedAt("mw-o.9", forked.Add(time.Hour)))
	}

	mustDo(t, tracker.ClaimStory(ctx, "mw-l.1"))
	mustDo(t, tracker.SetStarted("mw-l.1", forked))
	mustDo(t, tracker.SetStoryState(ctx, "mw-l.1", application.RunState, application.RunLanded, "landed on main"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-l.1", "Done.\nFound, not fixed:\n"+aLegendFinding+"\nFor the rig memory: nothing"))
	before := tracker.Stories()
	lands := &fakeRetryLanding{}
	report, err := application.Next{
		Tracker: tracker, Vault: newFakeVault(), Worktrees: lands, Landing: lands,
		Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"legend": "/rigs/legend", "postern": "/rigs/postern"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-l.1")
	mustDo(t, err)
	return theTestersFiled(t, tracker, before), report.Notes
}

// Two apps that carry the same code have the same path and line for the same
// fault: a finding is joined only to a bead of its own rig, and one of another
// rig that would have matched is named in the new bug's text (mw-gq6.2152).
func TestAFindingIsNotJoinedToAnotherRigsBug(t *testing.T) {
	cases := []struct {
		name  string
		other aBeadBesideALegendFinding
	}{
		{"open at the same line", aBeadBesideALegendFinding{rig: "postern"}},
		{"closed since the branch forked", aBeadBesideALegendFinding{rig: "postern", closed: true}},
		{"the very same title", aBeadBesideALegendFinding{rig: "postern", sameTitle: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			filed, notes := aLegendFindingBeside(t, c.other)
			if len(filed) != 1 {
				t.Fatalf("expected 1 bug filed, got %d; notes %v", len(filed), notes)
			}
			if got := filed[0].Merged().Rig; got != "legend" {
				t.Errorf("expected the bug in rig legend, got %q", got)
			}
			want := "Same fault in another rig: mw-o.9 (rig postern)."
			if !strings.Contains(filed[0].Description, want) {
				t.Errorf("expected %q in the bug's text, got:\n%s", want, filed[0].Description)
			}
		})
	}
}

// A bead of the finder's own rig, or of no rig, is the one already filed.
func TestAFindingIsJoinedToABugOfItsOwnRigOrOfNoRig(t *testing.T) {
	for _, rig := range []string{"legend", ""} {
		for _, other := range []aBeadBesideALegendFinding{{rig: rig}, {rig: rig, closed: true}, {rig: rig, sameTitle: true}} {
			t.Run(fmt.Sprintf("%+v", other), func(t *testing.T) {
				filed, notes := aLegendFindingBeside(t, other)
				if len(filed) != 0 {
					t.Fatalf("expected the finding joined to mw-o.9, got %d filed; notes %v", len(filed), notes)
				}
				if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "mw-o.9") }) {
					t.Errorf("expected a note naming mw-o.9, got %v", notes)
				}
			})
		}
	}
}

// finderTree is a Changes that reads a file as the finder's commit held it, by
// "<rev>:<path>"; it has changed nothing. err is what every read answers.
type finderTree struct {
	data  map[string]string
	err   error
	asked []string
}

func (*finderTree) ChangedFiles(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}

func (*finderTree) AddedFiles(context.Context, string, string, string) ([]application.AddedFile, error) {
	return nil, nil
}

func (*finderTree) DiffLines(context.Context, string, string, string, string) ([]application.DiffLine, error) {
	return nil, nil
}

func (*finderTree) CommitFiles(context.Context, string, string) ([]string, error) { return nil, nil }

func (f *finderTree) ReadFileAt(_ context.Context, _, rev, path string) ([]byte, bool, error) {
	f.asked = append(f.asked, rev+":"+path)
	if f.err != nil {
		return nil, false, f.err
	}
	text, found := f.data[rev+":"+path]
	return []byte(text), found, nil
}

// linesOfFile is a file of n lines, as git shows it.
func linesOfFile(n int) string { return strings.Repeat("a line\n", n) }

// sweepDoc and staleFinding are mw-gq6.2175's report: line 52 of a file of 51.
const (
	sweepDoc     = "docs/split-pairing-sweep.md"
	staleFinding = sweepDoc + " is stale: it still says 139 and 231 where a fresh run gives 85 and 108 (" + sweepDoc + ":52)"
	staleComment = "Done.\nFound, not fixed:\n" + staleFinding + "\nFor the rig memory: nothing"
)

// mainOf51 is main showing the named file with 51 lines.
func mainOf51() *stubFindingChecks {
	return &stubFindingChecks{answer: application.FindingAnswer{Sha: "3f67b069b", Lines: map[string]int{sweepDoc: 51}}}
}

// A line that was past the file's end at the finder's own commit too shows
// nothing fixed: the bug is filed, and a note says which (mw-gq6.2175).
func TestFoundLinePastTheEndAtTheFindersCommitTooIsFiled(t *testing.T) {
	main := mainOf51()
	tree := &finderTree{data: map[string]string{"0123456789abcdef:" + sweepDoc: linesOfFile(51)}}

	filed, body, report := landedWithFindingsAt(t, staleComment, main, tree)

	if len(filed) != 1 || !strings.Contains(body, "Filed: "+filed[0].Story.ID+", held.") || strings.Contains(body, "already fixed on main") {
		t.Fatalf("expected one held bug filed and no already-fixed line, got %+v and:\n%s", filed, body)
	}
	notes := strings.Join(report.Notes, "\n")
	for _, want := range []string{"line 52 of " + sweepDoc, "012345678", "51 lines", "its bug is filed"} {
		if !strings.Contains(notes, want) {
			t.Errorf("expected a note saying %q, got %q", want, report.Notes)
		}
	}
	if main.atAsked != 0 {
		t.Errorf("expected no command run at the finder's commit, got %d", main.atAsked)
	}
}

// A line the finder's commit had and main has not is fixed, as before.
func TestFoundLineTheFindersCommitHadAndMainHasNotIsFixed(t *testing.T) {
	tree := &finderTree{data: map[string]string{"0123456789abcdef:" + sweepDoc: linesOfFile(60)}}

	filed, body, _ := landedWithFindingsAt(t, staleComment, mainOf51(), tree)

	if len(filed) != 0 || !strings.Contains(body, "already fixed on main: "+staleFinding) {
		t.Fatalf("expected nothing filed and the finding named as fixed on main, got %+v and:\n%s", filed, body)
	}
	if !slices.Contains(tree.asked, "0123456789abcdef:"+sweepDoc) {
		t.Errorf("expected the file read at the finder's commit, asked %q", tree.asked)
	}
}

// A finder's commit that cannot be read shows nothing fixed: the bug is filed,
// and the note says why.
func TestFoundLineWhoseFindersCommitCannotBeReadIsFiled(t *testing.T) {
	for name, c := range map[string]struct {
		changes application.BranchChanges
		why     string
	}{
		"the read fails":            {&finderTree{err: errors.New("bad object 0123456789abcdef")}, "bad object"},
		"the file is not there":     {&finderTree{}, "is not there"},
		"nothing reads the commits": {nil, "nothing here reads"},
	} {
		t.Run(name, func(t *testing.T) {
			filed, body, report := landedWithFindingsAt(t, staleComment, mainOf51(), c.changes)

			if len(filed) != 1 || strings.Contains(body, "already fixed on main") {
				t.Fatalf("expected the finding filed, got %+v and:\n%s", filed, body)
			}
			notes := strings.Join(report.Notes, "\n")
			if !strings.Contains(notes, "finder's commit") || !strings.Contains(notes, c.why) {
				t.Errorf("expected a note about the finder's commit saying %q, got %q", c.why, report.Notes)
			}
		})
	}
}

// The steps of a molecule close after the branch forks and their titles repeat
// the story's own words, so a finding met one and was dropped as 'Already filed'
// (mw-gq6.2220). A step is no story, so the finding is filed, whether the step is
// of the finder's own story or of another.
func TestAFindingIsNotJoinedToAFormulaStepClosedSinceItsBranchForked(t *testing.T) {
	forked := time.Date(2026, 12, 25, 4, 0, 0, 0, time.UTC)
	const title = "Make `CureLeavesFault` stop: it left the claude login fault standing after the cure"
	const finding = "`CureLeavesFault` leaves the claude login fault standing after the cure (infrastructure/doctor/claudelogin.go:40)"
	for _, c := range []struct{ name, of string }{
		{"a step of its own story", "mw-x.1"},
		{"a step of another story", "mw-x.2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tracker := apptest.NewFakeTracker()
			tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
			tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: title, Overrides: domain.Path{Files: "application/next.go"}})
			const step = "mw-mol-wkkopdf"
			tracker.AddStory("mw-mol-yyzc61z", domain.Story{ID: step, Title: "Understand " + c.of + ": " + title})
			mustDo(t, tracker.CloseStory(ctx, step, "done"))
			mustDo(t, tracker.SetClosedAt(step, forked.Add(10*time.Minute)))
			mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
			mustDo(t, tracker.SetStarted("mw-x.1", forked))
			mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed on main"))
			mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\n"+finding+"\nFor the rig memory: nothing"))
			before := tracker.Stories()
			vault := newFakeVault()
			vault.written["mw-x.1/next-1.log"] = "close-out started 2026-12-25T04:57:00Z\n"
			lands := &fakeRetryLanding{}

			report, err := application.Next{
				Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
				Checks: checkStub{}, Slot: slotStub{}, Mailbox: apptest.NewFakeMailbox(),
				Seat: "builder", Host: "laptop",
				Rigs: map[string]string{"millwright": "/rigs/millwright"},
				Out:  io.Discard, Err: io.Discard,
			}.Run(ctx, "mw-x.1")
			mustDo(t, err)

			filed := theTestersFiled(t, tracker, before)
			if len(filed) != 1 || !filed[0].Held() || !slices.Contains(filed[0].Labels, application.LabelFoundAtClose) {
				t.Fatalf("expected the finding filed as its own held bug, got %+v with notes %v", filed, report.Notes)
			}
		})
	}
}

// ranNoTestRuns are failed runs of a finding's go test that ran no test, and why
// mw says each could not say (mw-gq6.2368). The port's line is well above the end
// of the run, so it is read from the whole output.
var ranNoTestRuns = map[string]struct {
	output string
	why    string
}{
	"port in use": {
		"listen tcp 127.0.0.1:5142: bind: address already in use\n" + strings.Repeat("shutting down\n", 20),
		"its server could not start: listen tcp 127.0.0.1:5142: bind: address already in use",
	},
	"build failed": {
		"# example.com/app/application\napplication/a_test.go:3:2: undefined: Bar\nFAIL\texample.com/app/application [build failed]\nFAIL\n",
		"it failed without running a test: FAIL\texample.com/app/application [build failed]",
	},
	"setup failed": {
		"# example.com/app/application\napplication/a_test.go:3:2: no required module provides package x\nFAIL\texample.com/app/application [setup failed]\nFAIL\n",
		"it failed without running a test: FAIL\texample.com/app/application [setup failed]",
	},
}

// ranTestRuns are failed runs of a finding's go test that ran a test.
var ranTestRuns = map[string]string{
	"a test failed": "--- FAIL: TestDiagramsRedrawn (0.00s)\n    a_test.go:9: wrong\nFAIL\nFAIL\texample.com/app/application\t0.1s\n",
	"a test failed beside a package not built": "--- FAIL: TestDiagramsRedrawn (0.00s)\n    a_test.go:9: wrong\nFAIL\texample.com/app/application\t0.1s\n" +
		"FAIL\texample.com/app/other [build failed]\nFAIL\n",
}

// findingRuns is a Suite that reads a finding with runs that print what
// outputs says, the first on main and the next where the fault was seen; an
// empty output is a pass.
func findingRuns(rig, main, finder string, outputs ...string) application.Suite {
	runs := 0
	suite, _ := recheckSuite(&apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
		if !strings.HasPrefix(command, "go test") {
			return application.Checked{}, nil // the count of a named file's lines
		}
		out := outputs[min(runs, len(outputs)-1)]
		runs++
		if out == "" {
			return application.Checked{Passed: true, Output: "ok  \texample.com/app/application\t0.1s\n"}, nil
		}
		return application.Checked{Output: out}, nil
	}})
	suite.Rigs = map[string]string{rig: "/rigs/" + rig}
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/"+rig, main)
	heads.AddCommit("/rigs/"+rig, finder)
	suite.Heads = heads
	return suite
}

// A run of a finding's command that ran no test says nothing of the finding
// (mw-gq6.2368): on main no sha is kept as where it failed and the bug is filed;
// where the fault was seen it is no reproduction, so a pass on main drops nothing.
func TestFindingRunThatRanNoTestIsNotAFailure(t *testing.T) {
	const mainSha, finderSha = "21bc605c1d9e", "0123456789abcdef"
	comment := "Done.\nFound, not fixed:\n" + reproFinding + "\nFor the rig memory: nothing"
	landed := func(t *testing.T, outputs ...string) (filed []application.StoryDetail, body, notes string) {
		t.Helper()
		filed, body, report := landedWithFindings(t, comment, findingRuns("millwright", mainSha, finderSha, outputs...))
		return filed, body, strings.Join(report.Notes, "\n")
	}
	tested := func(t *testing.T, outputs ...string) (filed application.TesterFiled, description, said string) {
		t.Helper()
		finding := testerFinding()
		finding.Acceptance = "go test ./application -run TestReaderKeepsItsPage passes\nSweep: every viewport effect in src/ is grepped for state it drops"
		tracker, rules := testerFileEpic(t)
		var out strings.Builder
		filed, err := application.TesterFiler{Tracker: tracker, Rules: rules, Out: &out,
			Main: findingRuns("lampas", mainSha, "abc1234", outputs...)}.File(context.Background(), "mw-e.2", finding)
		mustDo(t, err)
		if filed.ID != "" {
			d, err := tracker.ShowStory(context.Background(), filed.ID)
			mustDo(t, err)
			description = d.Description
		}
		return filed, description, out.String()
	}

	for name, c := range ranNoTestRuns {
		t.Run(name+" on main", func(t *testing.T) {
			filed, _, notes := landed(t, c.output)
			if len(filed) != 1 || strings.Contains(filed[0].Description, "Main's sha") {
				t.Fatalf("expected one bug filed naming no commit, got %+v", filed)
			}
			if !strings.Contains(notes, "could not say") || !strings.Contains(notes, c.why) {
				t.Errorf("expected a note that the run could not say, and why (%q), got %q", c.why, notes)
			}
		})
		t.Run(name+" on main, from a Tester", func(t *testing.T) {
			filed, description, said := tested(t, c.output)
			if filed.ID == "" || strings.Contains(description, "Main's sha") {
				t.Fatalf("expected the finding filed naming no commit, got %+v:\n%s", filed, description)
			}
			if !strings.Contains(said, "could not say") || !strings.Contains(said, c.why) {
				t.Errorf("expected it said that the run could not say, and why (%q), got %q", c.why, said)
			}
		})
		t.Run(name+" at the finder's commit", func(t *testing.T) {
			filed, body, notes := landed(t, "", c.output)
			if len(filed) != 1 || strings.Contains(body, "already fixed on main") {
				t.Fatalf("expected the finding filed, not taken as fixed, got %+v and:\n%s", filed, body)
			}
			if !strings.Contains(notes, "could not say at the finder's commit "+finderSha[:9]) || !strings.Contains(notes, c.why) {
				t.Errorf("expected a note that the run at the finder's commit could not say, and why (%q), got %q", c.why, notes)
			}
		})
		t.Run(name+" where the Tester saw it", func(t *testing.T) {
			filed, description, said := tested(t, "", c.output)
			if filed.ID == "" || filed.FixedOnMain != "" || strings.Contains(description, "Main's sha") {
				t.Fatalf("expected the finding filed, not taken as fixed, got %+v:\n%s", filed, description)
			}
			if !strings.Contains(said, "could not say at abc1234") || !strings.Contains(said, c.why) {
				t.Errorf("expected it said that the run there could not say, and why (%q), got %q", c.why, said)
			}
		})
	}

	for name, output := range ranTestRuns {
		t.Run(name+" on main", func(t *testing.T) {
			filed, _, notes := landed(t, output)
			if len(filed) != 1 || !strings.Contains(filed[0].Description, "\nMain's sha: "+mainSha+"\n") || strings.Contains(notes, "could not say") {
				t.Errorf("expected the bug filed naming the commit it failed at, got %+v with notes %q", filed, notes)
			}
			tester, description, said := tested(t, output)
			if tester.ID == "" || !strings.Contains(description, "\nMain's sha: "+mainSha+"\n") || strings.Contains(said, "could not say") {
				t.Errorf("expected the Tester's finding filed naming the commit it failed at, got %+v:\n%s\n%s", tester, description, said)
			}
		})
		t.Run(name+" at the finder's commit", func(t *testing.T) {
			if filed, body, _ := landed(t, "", output); len(filed) != 0 || !strings.Contains(body, "already fixed on main") {
				t.Errorf("expected the finding dropped as fixed, got %+v and:\n%s", filed, body)
			}
			if tester, _, _ := tested(t, "", output); tester.ID != "" || tester.FixedOnMain == "" {
				t.Errorf("expected the Tester's finding dropped as fixed, got %+v", tester)
			}
		})
	}
}

// Each finding says its origin and its reach (mw-gq6.2420): a marker only when
// one of its own words follows.
func TestParseFoundItemReadsOriginAndReach(t *testing.T) {
	cases := []struct {
		name, line, what, ac, origin, reach string
	}{
		{"made and seen", "A (a.go:1). Origin: made. Reach: seen.", "A (a.go:1)", "", "made", "seen"},
		{"missed and likely, any case", "A (a.go:1) ORIGIN: Missed; reach: LIKELY", "A (a.go:1)", "", "missed", "likely"},
		{"old and edge", "A (a.go:1). Origin: old, Reach: edge", "A (a.go:1)", "", "old", "edge"},
		{"none", "A (a.go:1). Reach: None.", "A (a.go:1)", "", "", "none"},
		{"after the others", "A (a.go:1). AC: go test ./x passes. Size: S. By design? no. Origin: old. Reach: edge", "A (a.go:1)", "go test ./x passes", "old", "edge"},
		{"before the AC", "A (a.go:1). Origin: made Reach: seen AC: go test ./x passes", "A (a.go:1)", "go test ./x passes", "made", "seen"},
		{"origin: main in prose", "The push to origin: main is refused (a.go:1)", "The push to origin: main is refused (a.go:1)", "", "", ""},
		{"origin: main before an AC", "The push to origin: main is refused (a.go:1). AC: go test ./x passes", "The push to origin: main is refused (a.go:1)", "go test ./x passes", "", ""},
		{"a longer word is not one of the words", "The reach: edges of origin: older maps (a.go:1)", "The reach: edges of origin: older maps (a.go:1)", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := application.ParseFoundItem(c.line)
			if got.What != c.what || got.AC != c.ac || got.Origin != c.origin || got.Reach != c.reach {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// A line that says its origin and reach files a bug that carries both as labels;
// one that says neither is filed with neither, and the bug that lists the lines
// past the cap has neither (mw-gq6.2420).
func TestAFiledFindingCarriesItsOriginAndReachLabels(t *testing.T) {
	labelled := func(labels []string) (found []string) {
		for _, label := range labels {
			if strings.HasPrefix(label, application.LabelOriginPrefix) || strings.HasPrefix(label, application.LabelReachPrefix) {
				found = append(found, label)
			}
		}
		return found
	}
	filed, _ := aSingleLandingSaying(t, "Done.\nFound, not fixed:\n"+
		"A is wrong (a.go:1). AC: go test ./x passes. Origin: missed Reach: edge\n"+
		"B is wrong (b.go:2). AC: go test ./y passes\n"+
		"C is wrong (c.go:3). Origin: old. Reach: seen\n"+
		"For the rig memory: nothing")
	if len(filed) != 3 {
		t.Fatalf("expected 2 bugs and the one that lists the rest, got %d: %+v", len(filed), filed)
	}
	for _, bug := range filed {
		var want []string
		if strings.Contains(bug.Story.Title, "A is wrong") {
			want = []string{"origin:missed", "reach:edge"}
		}
		if got := labelled(bug.Labels); !slices.Equal(got, want) {
			t.Errorf("%q: expected the labels %v, got %v of %v", bug.Story.Title, want, got, bug.Labels)
		}
		if !slices.Contains(bug.Labels, application.LabelBug) || !slices.Contains(bug.Labels, application.LabelFoundAtClose) {
			t.Errorf("%q: expected %s and %s, got %v", bug.Story.Title, application.LabelBug, application.LabelFoundAtClose, bug.Labels)
		}
	}
}
