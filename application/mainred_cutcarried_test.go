package application_test

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2029: a check of main cut at its bound is no verdict on the story.
// When every failing test file is named in the files key of an open or running
// bug of the rig, the story is held on those bugs, as main's red holds it,
// with no attempt counted.

// twoFailingFiles are the rig's tests failing in two vitest files.
type twoFailingFiles struct{}

func (twoFailingFiles) Run(context.Context, string, string) (application.Checked, error) {
	return application.Checked{Command: "npm test", Output: "FAIL  tests/unit/memorize-screen.test.tsx > shows\nFAIL  features/steps/cross-references-back.steps.tsx > goes back\n"}, nil
}

type aCutCloseOut struct {
	report  application.NextReport
	err     error
	tracker *apptest.FakeTracker
	mail    string
	named   *namedTestsThat
}

// aCutRunWithBugs closes out mw-x.1, whose two failing files are given, with a
// run on main alone that is cut by its bound, and the bugs as the tracker has
// them.
func aCutRunWithBugs(t *testing.T, bugs ...domain.Story) aCutCloseOut {
	t.Helper()
	return aCutRunWith(t, nil, bugs...)
}

// aCutRunWith is aCutRunWithBugs with the tracker set up further by setup.
func aCutRunWith(t *testing.T, setup func(*apptest.FakeTracker), bugs ...domain.Story) aCutCloseOut {
	t.Helper()
	return aCutRunThrough(t, func(tracker *apptest.FakeTracker) application.WorkTracker { return tracker }, setup, bugs...)
}

// aCutRunThrough is aCutRunWith with the close-out reading the tracker through
// what through makes of it.
func aCutRunThrough(t *testing.T, through func(*apptest.FakeTracker) application.WorkTracker, setup func(*apptest.FakeTracker), bugs ...domain.Story) aCutCloseOut {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	for _, bug := range bugs {
		tracker.AddStory("mw-x", bug)
		if strings.HasPrefix(bug.Title, "[bug]") {
			if err := tracker.SetLabels(bug.ID, "bug"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if setup != nil {
		setup(tracker)
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	got := aCutCloseOut{tracker: tracker}
	got.named = &namedTestsThat{run: func(context.Context, []string) (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}}
	got.report, got.err = application.Next{
		Tracker: through(tracker), Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingFiles{}, Slot: aSlot{}, Mailbox: mailbox,
		NamedChecks: got.named,
		LoadWait:    func(context.Context, time.Duration) error { return nil },
		Seat:        "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range inbox {
		got.mail += m.Body + "\n"
	}
	return got
}

func aBugWithFiles(id, files string) domain.Story {
	return domain.Story{ID: id, Title: "[bug] " + id, Overrides: domain.Path{Files: files}}
}

func TestACutMainRunWithEveryFailureCarriedHoldsTheStory(t *testing.T) {
	got := aCutRunWithBugs(t,
		aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx"),
		aBugWithFiles("mw-b.2", "features/steps/cross-references-back.steps.tsx, src/other.ts"),
	)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.report.Reason != application.ReasonMainRed || got.report.MainRed == nil {
		t.Fatalf("expected the story held on its carriers as main's red holds it, got reason %q why %q", got.report.Reason, got.report.Why)
	}
	if got.report.Refused || got.report.SentBack != "" {
		t.Errorf("expected the story neither sent back nor refused, got %+v", got.report)
	}
	if got, want := got.tracker.State("mw-x.1", application.MainRedState), "mw-b.1+mw-b.2"; got != want {
		t.Errorf("expected the story to wait on %q (%s), got %q", want, application.MainRedState, got)
	}
	if got, want := got.tracker.State("mw-x.1", application.RunState), application.RunCloseOutAgain; got != want {
		t.Errorf("expected the run state %q, got %q", want, got)
	}
	detail, err := got.tracker.ShowStory(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Attempts != 0 {
		t.Errorf("expected no attempt counted, got %d", detail.Attempts)
	}
	stories, err := got.tracker.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range stories {
		if d.Story.ID == "mw-x.1" && strings.Join(d.Needs, ",") != "mw-b.1,mw-b.2" {
			t.Errorf("expected mw-x.1 to wait on both bugs, got %v", d.Needs)
		}
	}
	said := got.report.Why + "\n" + got.mail
	for _, want := range []string{"main not checked", "the run did not end in 10m0s", "mw-b.1", "mw-b.2", "main was not seen red"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the report and the mail to say %q, got why %q mail %s", want, got.report.Why, got.mail)
		}
	}
}

func TestACutMainRunWithOneFailureUncarriedIsRefusedAsToday(t *testing.T) {
	cases := map[string]struct {
		bugs   []domain.Story
		status map[string]string
	}{
		"one file in no bead": {bugs: []domain.Story{
			aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx"),
			aBugWithFiles("mw-b.2", "src/other.ts"),
		}},
		"one file only in a held bead": {bugs: []domain.Story{
			aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx"),
			aBugWithFiles("mw-b.2", "features/steps/cross-references-back.steps.tsx"),
		}, status: map[string]string{"mw-b.2": application.StatusHeld}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := aCutRunWithBugsStatus(t, c.status, c.bugs...)
			if got.report.Reason != application.ReasonTestsFail {
				t.Fatalf("expected tests-fail as today, got %q (%s)", got.report.Reason, got.report.Why)
			}
			if got.report.MainRed != nil || got.tracker.State("mw-x.1", application.MainRedState) != "" {
				t.Errorf("expected no hold on carriers")
			}
			if !strings.HasPrefix(got.report.Why, application.MainNotCheckedWords) {
				t.Errorf("expected the refusal to open with %q, got %q", application.MainNotCheckedWords, got.report.Why)
			}
		})
	}
}

// A story that merely names the file, and is no bug, carries no red.
func TestACutMainRunIsNotCarriedByAStoryThatIsNoBug(t *testing.T) {
	got := aCutRunWithBugs(t,
		aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx"),
		domain.Story{ID: "mw-b.2", Title: "A feature", Overrides: domain.Path{Files: "features/steps/cross-references-back.steps.tsx"}},
	)
	if got.report.Reason != application.ReasonTestsFail || got.report.MainRed != nil {
		t.Errorf("expected tests-fail as today, got %q (%s)", got.report.Reason, got.report.Why)
	}
}

// A story held on several carriers (mainred=a+b) has its close-out run again
// when the last of them closes, by the wait dispatch.closeOutAgain reads.
func TestMainRedWaitIsOverOnlyWhenEveryCarrierIsClosed(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "held"})
	tracker.AddStory("mw-x", aBugWithFiles("mw-b.1", "a.ts"))
	tracker.AddStory("mw-x", aBugWithFiles("mw-b.2", "b.ts"))
	ctx := context.Background()
	if err := tracker.SetStoryState(ctx, "mw-x.1", application.MainRedState, "mw-b.1+mw-b.2", ""); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStatus("mw-b.1", apptest.StatusClosed); err != nil {
		t.Fatal(err)
	}
	if _, over, err := application.MainRedWaitOver(ctx, tracker, "mw-x.1"); err != nil || over {
		t.Fatalf("expected the wait not over with mw-b.2 open, got over=%v err=%v", over, err)
	}
	if err := tracker.SetStatus("mw-b.2", apptest.StatusClosed); err != nil {
		t.Fatal(err)
	}
	if _, over, err := application.MainRedWaitOver(ctx, tracker, "mw-x.1"); err != nil || !over {
		t.Fatalf("expected the wait over with both closed, got over=%v err=%v", over, err)
	}
}

// aCutRunWithBugsStatus is aCutRunWithBugs with the status of some bugs set.
func aCutRunWithBugsStatus(t *testing.T, status map[string]string, bugs ...domain.Story) aCutCloseOut {
	t.Helper()
	return aCutRunWith(t, func(tr *apptest.FakeTracker) {
		for id, s := range status {
			if err := tr.SetStatus(id, s); err != nil {
				t.Fatal(err)
			}
		}
	}, bugs...)
}

// aHostThatFills is a host at load 2 of 8 cores until the run on main alone has
// been made, and at load 40 after: far over its cores when that run has failed.
type aHostThatFills struct {
	mu     sync.Mutex
	filled bool
}

func (h *aHostThatFills) fill() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.filled = true
}

func (h *aHostThatFills) Load(context.Context) (application.LoadReading, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.filled {
		return application.LoadReading{Load: 40, Cores: 8}, nil
	}
	return application.LoadReading{Load: 2, Cores: 8}, nil
}

// A host that stays far over its cores after the run on main failed leaves main
// unchecked as a cut run does, and holds the story on the bugs that carry every
// failing file.
func TestAMainRunThatCannotBeRepeatedOnABusyHostHoldsTheStoryOnItsCarriers(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	tracker.AddStory("mw-x", aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx, features/steps/cross-references-back.steps.tsx"))
	if err := tracker.SetLabels("mw-b.1", "bug"); err != nil {
		t.Fatal(err)
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	host := &aHostThatFills{}
	failing := failingOnMain("FAIL  tests/unit/memorize-screen.test.tsx > shows\nFAIL  features/steps/cross-references-back.steps.tsx > goes back\n")
	named := &namedTestsThat{run: func(ctx context.Context, tests []string) (application.NamedRun, error) {
		host.fill()
		return failing(ctx, tests)
	}}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingFiles{}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: named, Load: host,
		LoadWait: func(context.Context, time.Duration) error { return nil },
		Seat:     "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatal(err)
	}
	if report.Reason != application.ReasonMainRed || report.MainRed == nil || report.MainRed.Unchecked == "" {
		t.Fatalf("expected the story held on its carrier, main not seen red, got %q (%s)", report.Reason, report.Why)
	}
	if got := tracker.State("mw-x.1", application.MainRedState); got != "mw-b.1" {
		t.Errorf("expected the story to wait on mw-b.1, got %q", got)
	}
}
