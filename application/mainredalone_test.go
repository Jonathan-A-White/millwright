package application_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
)

// mw-gq6.2209: a test that is only slow under load passes alone on main, so it
// was always read as "branch only", the failure as the story's, and the one
// send-back was spent on a Builder with nothing to fix (mw-ev7oyy.104). It is run
// alone on the merged tree too before anything is said of whose it is.

const slowUnderLoad = "--- FAIL: TestSlow (280.00s)\n    slow_test.go:9: Hook timed out in 280000ms\nFAIL\n"

// aHostLoadedByTheMergedGate is a calm host of 8 cores that is at load 12.8 (over
// its cores, under twice them) once the gate on the merged result has run, and
// calm again after a wait. The rig's tests pass in the worktree, then answer the
// merged result's runs by merged.
type aHostLoadedByTheMergedGate struct {
	load   float64
	merged []bool
	runs   int
	// full is a host whose Windows drive has run short: no load to wait out, and
	// no room.
	full bool
}

func (h *aHostLoadedByTheMergedGate) Load(context.Context) (application.LoadReading, error) {
	if h.full {
		return aDriveWith(10 << 30), nil
	}
	return application.LoadReading{Load: h.load, Cores: 8}, nil
}

func (h *aHostLoadedByTheMergedGate) wait(context.Context, time.Duration) error {
	h.load = 2
	return nil
}

func (h *aHostLoadedByTheMergedGate) Run(context.Context, string, string) (application.Checked, error) {
	h.runs++
	if h.runs == 1 {
		return application.Checked{Command: "make test", Passed: true}, nil
	}
	passed := h.merged[min(h.runs-2, len(h.merged)-1)]
	if passed {
		return application.Checked{Command: "make test", Passed: true}, nil
	}
	h.load = 12.8
	return application.Checked{Command: "make test", Output: slowUnderLoad}, nil
}

type mergedAlone struct {
	report  application.NextReport
	err     error
	mail    string
	tracker *apptest.FakeTracker
	named   *namedTestsThat
	gate    *aHostLoadedByTheMergedGate
}

// aMergedResultThatFails closes out a story whose tests pass in its worktree and
// whose merged result answers merged; the runs of the failing tests by name
// answer named in turn, main's first.
func aMergedResultThatFails(t *testing.T, gate *aHostLoadedByTheMergedGate, named []func() (application.NamedRun, error), more func(*apptest.FakeTracker)) mergedAlone {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	if more != nil {
		more(tracker)
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	gate.load = 2
	got := mergedAlone{tracker: tracker, gate: gate}
	got.named = &namedTestsThat{}
	got.named.run = func(context.Context, []string) (application.NamedRun, error) {
		return named[min(len(got.named.asked)-1, len(named)-1)]()
	}
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	got.report, got.err = application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: gate, Slot: aSlot{}, Mailbox: mailbox,
		Runner:      apptest.NewFakeRunner(),
		Boot:        application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"},
		NamedChecks: got.named, Load: gate, LoadWait: gate.wait,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	inbox, err := mailbox.Inbox(ctx, application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range inbox {
		got.mail += m.Body + "\n"
	}
	return got
}

func namedPasses() (application.NamedRun, error) { return passedOnMain(), nil }

func namedFails() (application.NamedRun, error) { return failedOnMain(slowUnderLoad), nil }

func (m mergedAlone) notes() string { return strings.Join(m.report.Notes, "\n") }

func (m mergedAlone) sentBackState(t *testing.T) string {
	t.Helper()
	state, err := m.tracker.StoryState(context.Background(), "mw-x.1", application.MergedTestsState)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestATestThatPassesAloneOnMainAndOnTheMergedTreeIsNoVerdictAndTheStoryLandsWhenTheGatePasses(t *testing.T) {
	got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false, true}}, []func() (application.NamedRun, error){namedPasses, namedPasses}, func(tracker *apptest.FakeTracker) {
		tracker.AddStory("mw-x", domain.Story{ID: "mw-x.7", Title: "[bug] TestSlow times out under load"})
		if err := tracker.SetStatus("mw-x.7", apptest.StatusDeferred); err != nil {
			t.Fatal(err)
		}
	})

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Errorf("expected no send-back, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if len(got.named.asked) != 2 || strings.Join(got.named.asked[1], ",") != "TestSlow" {
		t.Errorf("expected TestSlow run alone on main and then on the merged tree, got %q", got.named.asked)
	}
	if got.gate.runs != 3 {
		t.Errorf("expected the worktree gate and the merged gate twice, got %d runs", got.gate.runs)
	}
	for _, want := range []string{"TestSlow", "load 12.8 of 8 cores", "load 2.0 of 8 cores", "passed alone on the merged tree", "mw-x.7"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
		if !strings.Contains(got.mail, want) {
			t.Errorf("expected the mail to say %q, got:\n%s", want, got.mail)
		}
	}
	if strings.Contains(got.notes(), "the failure is the story's") {
		t.Errorf("expected no word that the failure is the story's, got:\n%s", got.notes())
	}
}

func TestATestThatFailsAloneOnTheMergedTreeIsTheStorysAsBefore(t *testing.T) {
	got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false, true}}, []func() (application.NamedRun, error){namedPasses, namedFails}, nil)

	if got.report.SentBack == "" || got.report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected the story sent back, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if len(got.named.asked) != 2 {
		t.Errorf("expected a run on main and one on the merged tree, got %q", got.named.asked)
	}
	if got.gate.runs != 2 {
		t.Errorf("expected the merged gate run once, got %d runs", got.gate.runs)
	}
	for _, want := range []string{"TestSlow: branch only", "the failure is the story's", "fails alone on the merged tree too"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}

func TestAGateThatFailsAgainAfterTheTestPassedAloneStopsAndKeepsTheSendBack(t *testing.T) {
	got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false, false}}, []func() (application.NamedRun, error){namedPasses, namedPasses}, nil)

	if got.report.Landed || got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Fatalf("expected a stop with no send-back, got landed %v, sent back %q, state %q", got.report.Landed, got.report.SentBack, got.sentBackState(t))
	}
	if got.report.Reason != application.ReasonMergedTestsFail {
		t.Errorf("expected merged-tests-fail, got %q", got.report.Reason)
	}
	if !strings.Contains(got.report.Why, "TestSlow passed alone on the merged tree") {
		t.Errorf("expected the stop to say TestSlow passed alone on the merged tree, got %q", got.report.Why)
	}
	if got.gate.runs != 3 {
		t.Errorf("expected the merged gate run twice, got %d runs", got.gate.runs)
	}
}

func TestARunOnTheMergedTreeThatCannotBeMadeLeavesTheStorysLabelAndSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		run  func() (application.NamedRun, error)
		want string
	}{
		"cut at its bound": {
			func() (application.NamedRun, error) {
				return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
			},
			"the run did not end in 10m0s",
		},
		"could not be run": {
			func() (application.NamedRun, error) { return application.NamedRun{}, errors.New("no room on the disk") },
			"no room on the disk",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false, true}}, []func() (application.NamedRun, error){namedPasses, c.run}, nil)

			if got.report.SentBack == "" {
				t.Fatalf("expected the story sent back as before, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
			}
			for _, want := range []string{"TestSlow: branch only", "the failure is the story's", "not run alone on the merged tree", c.want} {
				if !strings.Contains(got.notes(), want) {
					t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
				}
			}
		})
	}
}

func TestARunOnTheMergedTreeWithNoRoomLeavesTheStorysLabelAndSaysWhy(t *testing.T) {
	// The drive fills once the run on main alone has been made.
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}}
	mainPassesAsTheHostFills := func() (application.NamedRun, error) {
		gate.full = true
		return passedOnMain(), nil
	}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){mainPassesAsTheHostFills, namedPasses}, nil)

	if got.report.Landed {
		t.Fatalf("expected the failure to stand, got %+v", got.report)
	}
	if len(got.named.asked) != 1 {
		t.Errorf("expected no run on the merged tree, got %q", got.named.asked)
	}
	for _, want := range []string{"TestSlow: branch only", "not run alone on the merged tree", "has no room"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}
