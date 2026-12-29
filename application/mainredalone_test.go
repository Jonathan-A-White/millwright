package application_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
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
	// output is what a failing run prints (slowUnderLoad when empty), and mainDir
	// the worktree a landing opens, "" for one that holds no spec file.
	output, mainDir string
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
	return application.Checked{Command: "make test", Output: cmp.Or(h.output, slowUnderLoad)}, nil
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
	return aMergedResultClosedOut(t, gate, named, more, io.Discard)
}

// aMergedResultThatFailsSaying is aMergedResultThatFails keeping in out what the
// close-out prints.
func aMergedResultThatFailsSaying(t *testing.T, gate *aHostLoadedByTheMergedGate, named []func() (application.NamedRun, error), out io.Writer) mergedAlone {
	t.Helper()
	return aMergedResultClosedOut(t, gate, named, nil, out)
}

func aMergedResultClosedOut(t *testing.T, gate *aHostLoadedByTheMergedGate, named []func() (application.NamedRun, error), more func(*apptest.FakeTracker), out io.Writer, set ...func(*application.Next)) mergedAlone {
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
	landing := &aLandingAt{aMainLanding: aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}, dir: gate.mainDir}
	mailbox := apptest.NewFakeMailbox()
	next := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: gate, Slot: aSlot{}, Mailbox: mailbox,
		Runner:      apptest.NewFakeRunner(),
		Boot:        application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"},
		NamedChecks: got.named, Load: gate, LoadWait: gate.wait,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  out, Err: io.Discard,
	}
	for _, change := range set {
		change(&next)
	}
	got.report, got.err = next.Run(ctx, "mw-x.1")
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

// mw-gq6.2231: the gate made in the story's own worktree was not taught the same:
// a test main alone passes was "branch only" and the story refused as tests-fail,
// though the tree that failed had never run it alone.

// aGateLoadedAsItFails is a calm host of 8 cores that is at load 12.8 after a run
// of the rig's tests that fails, and calm again after a wait. The runs answer
// passes in turn, and dirs are where they ran.
type aGateLoadedAsItFails struct {
	aHostLoadedByTheMergedGate
	passes []bool
	dirs   []string
}

func (h *aGateLoadedAsItFails) Run(_ context.Context, _, dir string) (application.Checked, error) {
	h.runs++
	h.dirs = append(h.dirs, dir)
	if h.passes[min(h.runs-1, len(h.passes)-1)] {
		return application.Checked{Command: "make test", Passed: true}, nil
	}
	h.load = 12.8
	return application.Checked{Command: "make test", Output: cmp.Or(h.output, slowUnderLoad)}, nil
}

// namedRunsIn answers the runs of the failing tests by name in turn, and keeps
// where each was made and what its merge count was then.
type namedRunsIn struct {
	answers []func() (application.NamedRun, error)
	dirs    []string
	asked   [][]string
	merges  []int
	merged  func() int
}

func (n *namedRunsIn) RunNamed(_ context.Context, _, dir string, tests []string) (application.NamedRun, error) {
	n.dirs = append(n.dirs, dir)
	n.asked = append(n.asked, tests)
	if n.merged != nil {
		n.merges = append(n.merges, n.merged())
	}
	return n.answers[min(len(n.dirs)-1, len(n.answers)-1)]()
}

// aFastForwardLanding is a landing whose merge of the branch is a fast-forward,
// so that only the rig's tests in the worktree are run.
type aFastForwardLanding struct{ aMainLanding }

func (*aFastForwardLanding) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{Commit: "0123456789abcdef", FastForward: true}, nil
}

type worktreeAlone struct {
	mergedAlone
	gate  *aGateLoadedAsItFails
	named *namedRunsIn
}

// aWorktreeThatFails closes out a story whose tests in its worktree answer passes
// in turn, on a target that has not moved; the runs of the failing tests by name
// answer named in turn, main's first.
func aWorktreeThatFails(t *testing.T, gate *aGateLoadedAsItFails, named ...func() (application.NamedRun, error)) worktreeAlone {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	gate.load = 2
	got := worktreeAlone{gate: gate, named: &namedRunsIn{answers: named}}
	got.tracker = tracker
	landing := &aFastForwardLanding{aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}}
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

func TestAWorktreeFailureThatPassesAloneThereIsNotTheStorys(t *testing.T) {
	got := aWorktreeThatFails(t, &aGateLoadedAsItFails{passes: []bool{false, true}}, namedPasses, namedPasses)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if len(got.named.dirs) != 2 || got.named.dirs[1] != got.gate.dirs[0] || strings.Join(got.named.asked[1], ",") != "TestSlow" {
		t.Errorf("expected TestSlow run alone on main and then in the worktree %v, got %q asked %q", got.gate.dirs, got.named.dirs, got.named.asked)
	}
	if got.gate.runs != 2 {
		t.Errorf("expected the worktree gate run twice, got %d runs", got.gate.runs)
	}
	for _, want := range []string{"TestSlow", "load 12.8 of 8 cores", "load 2.0 of 8 cores", "passed alone on the story's tree", "not mw-x.1's"} {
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

func TestAWorktreeFailureThatFailsAloneThereIsTheStorysAsBefore(t *testing.T) {
	got := aWorktreeThatFails(t, &aGateLoadedAsItFails{passes: []bool{false, true}}, namedPasses, namedFails)

	if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if len(got.named.dirs) != 2 || got.gate.runs != 1 {
		t.Errorf("expected a run on main, one in the worktree and no second gate, got %q and %d gate runs", got.named.dirs, got.gate.runs)
	}
	for _, want := range []string{"TestSlow: branch only", "the failure is the story's", "fails alone on the story's tree too"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}

func TestAWorktreeGateThatFailsAgainAfterTheTestPassedAloneIsRefused(t *testing.T) {
	got := aWorktreeThatFails(t, &aGateLoadedAsItFails{passes: []bool{false, false}}, namedPasses, namedPasses)

	if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if !strings.Contains(got.report.Why, "TestSlow passed alone on the story's tree") {
		t.Errorf("expected the stop to say TestSlow passed alone on the story's tree, got %q", got.report.Why)
	}
	if got.gate.runs != 2 {
		t.Errorf("expected the gate run twice, got %d runs", got.gate.runs)
	}
}

func TestARunInTheWorktreeThatCannotBeMadeLeavesTheStorysLabelAndSaysWhy(t *testing.T) {
	cut := func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}
	gate := &aGateLoadedAsItFails{passes: []bool{false, true}}
	// The drive fills once the run on main alone has been made.
	fills := func() (application.NamedRun, error) {
		gate.full = true
		return passedOnMain(), nil
	}
	for name, c := range map[string]struct {
		gate  *aGateLoadedAsItFails
		named []func() (application.NamedRun, error)
		want  string
		runs  int
	}{
		"cut at its bound": {&aGateLoadedAsItFails{passes: []bool{false, true}}, []func() (application.NamedRun, error){namedPasses, cut}, "the run did not end in 10m0s", 2},
		"no room":          {gate, []func() (application.NamedRun, error){fills, namedPasses}, "has no room", 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := aWorktreeThatFails(t, c.gate, c.named...)

			if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
				t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
			}
			if len(got.named.dirs) != c.runs || got.gate.runs != 1 {
				t.Errorf("expected %d runs by name and one gate, got %q and %d", c.runs, got.named.dirs, got.gate.runs)
			}
			for _, want := range []string{"TestSlow: branch only", "the failure is the story's", "not run alone on the story's tree", c.want} {
				if !strings.Contains(got.notes(), want) {
					t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
				}
			}
		})
	}
}

// On a rig that lands in batches the run that failed last is the one with the
// target merged in, so the tests are run alone there, not on the bare worktree.
func TestABatchRigFailureIsRunAloneOnTheTargetMergedIn(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aMergeCountingLanding{aMovedTargetLanding: aMovedTargetLanding{fakeRetryLanding{AheadCount: 1, BehindCount: 3}}}
	gate := &aGateLoadedAsItFails{passes: []bool{false, false, true}}
	gate.load = 2
	named := &namedRunsIn{answers: []func() (application.NamedRun, error){namedPasses, namedPasses}, merged: func() int { return lands.merged }}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: aBatchRigsRules{},
		Checks: gate, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: named, Load: gate, LoadWait: gate.wait,
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"lampas": "/rigs/lampas"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")

	if err != nil || !report.Queued {
		t.Fatalf("expected the story queued, got err %v, reason %q, why %q, notes %q", err, report.Reason, report.Why, report.Notes)
	}
	if len(named.dirs) != 2 || named.dirs[1] != "/rigs/millwright/.landing-1" || named.merges[1] != 2 {
		t.Errorf("expected the second run by name on the target merged in again, got %q after %v merges", named.dirs, named.merges)
	}
	if gate.runs != 3 || gate.dirs[2] != "/rigs/millwright/.landing-1" || lands.merged != 3 || lands.opened != lands.closed {
		t.Errorf("expected the gate run again on the target merged in, got %d runs in %q, %d merges, %d opened, %d closed", gate.runs, gate.dirs, lands.merged, lands.opened, lands.closed)
	}
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, "passed alone on the merged tree") {
		t.Errorf("expected a note that says TestSlow passed alone on the merged tree, got:\n%s", said)
	}
}

// mw check makes the same runs and says the same words.
func TestCheckRunsAWorktreeFailureAloneThereToo(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	gate := &aGateLoadedAsItFails{passes: []bool{false, true}}
	gate.load = 2
	named := &namedRunsIn{answers: []func() (application.NamedRun, error){namedPasses, namedPasses}}
	landing := &aFastForwardLanding{aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}}
	report, err := application.Check{
		Tracker: tracker, Landing: landing, Checks: gate,
		NamedChecks: named, Load: gate, LoadWait: gate.wait,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if err != nil || !report.Passed() {
		t.Fatalf("expected the check passed, got err %v, refusals %v, notes %q", err, report.Refusals, report.Notes)
	}
	if len(named.dirs) != 2 || gate.runs != 2 {
		t.Errorf("expected a run by name on main and in the worktree, and the gate twice, got %q and %d", named.dirs, gate.runs)
	}
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, "passed alone on the story's tree") {
		t.Errorf("expected a note that says TestSlow passed alone on the story's tree, got:\n%s", said)
	}
}

// mw-gq6.2233: a failing test the branch added is not on main, so nothing was
// run for it at all: when every failing test was new, the run alone on the tree
// that failed was never made and the send-back was spent on the host's load.

// saysMainPassed fails when a note says main passed the failing tests.
func saysMainPassed(t *testing.T, notes string) {
	t.Helper()
	for _, unwanted := range []string{"main alone passes", "passed alone on main", "passes alone on main", "run alone on origin", "branch only", "the failure is the story's"} {
		if strings.Contains(notes, unwanted) {
			t.Errorf("expected no note that says %q, got:\n%s", unwanted, notes)
		}
	}
}

func TestASlowTestTheBranchAddedIsRunAloneOnTheMergedTree(t *testing.T) {
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: placeFailure}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses}, nil)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Errorf("expected no send-back, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if len(got.named.asked) != 1 || strings.Join(got.named.asked[0], ",") != placeSpec+":299" {
		t.Errorf("expected the new test run alone once, on the merged tree, got %q", got.named.asked)
	}
	if got.gate.runs != 3 {
		t.Errorf("expected the worktree gate and the merged gate twice, got %d runs", got.gate.runs)
	}
	for _, want := range []string{placeSpec + ":299: not on main: the branch added it, passes alone on the merged tree", "new on the branch", "passed alone on the merged tree", "load 12.8 of 8 cores"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
	saysMainPassed(t, got.notes())
	saysMainPassed(t, got.mail)
}

func TestASlowTestTheBranchAddedThatFailsAloneOnTheMergedTreeIsSentBack(t *testing.T) {
	alone := func() (application.NamedRun, error) { return failedOnMain(placeFailure), nil }
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: placeFailure}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){alone}, nil)

	if got.report.SentBack == "" || got.report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected the story sent back, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if len(got.named.asked) != 1 || got.gate.runs != 2 {
		t.Errorf("expected one run alone and the merged gate once, got %q and %d gate runs", got.named.asked, got.gate.runs)
	}
	for _, want := range []string{placeSpec + ":299: not on main: the branch added it", "fails alone on the merged tree too"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}

func TestATestMainPassesBesideOneItFailsIsRunAloneOnTheMergedTree(t *testing.T) {
	both := "--- FAIL: TestRed (0.01s)\n" + slowUnderLoad
	onMain := func() (application.NamedRun, error) {
		return failedOnMain("--- FAIL: TestRed (0.01s)\nFAIL\n"), nil
	}
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: both}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){onMain, namedPasses}, nil)

	if len(got.named.asked) != 2 || strings.Join(got.named.asked[1], ",") != "TestSlow" {
		t.Fatalf("expected both asked of main and TestSlow alone on the merged tree, got %q", got.named.asked)
	}
	if got.report.Landed || got.gate.runs != 2 {
		t.Errorf("expected the failure to stand with no second gate, got landed %v and %d gate runs", got.report.Landed, got.gate.runs)
	}
	for _, want := range []string{"TestRed: fails on main too", "TestSlow: passes alone on the merged tree"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
	for _, unwanted := range []string{"branch only", "the failure is the story's"} {
		if strings.Contains(got.notes(), unwanted) {
			t.Errorf("expected no note that says %q, got:\n%s", unwanted, got.notes())
		}
	}
}

func TestEveryFailingTestNewIsRunInTheWorktreeAndNothingOnMain(t *testing.T) {
	gate := &aGateLoadedAsItFails{passes: []bool{false, true}}
	gate.output = placeFailure
	got := aWorktreeThatFails(t, gate, namedPasses)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if len(got.named.dirs) != 1 || got.named.dirs[0] != got.gate.dirs[0] {
		t.Errorf("expected one run by name, in the worktree %v and none on main, got %q in %q", got.gate.dirs, got.named.asked, got.named.dirs)
	}
	if got.gate.runs != 2 {
		t.Errorf("expected the worktree gate run twice, got %d runs", got.gate.runs)
	}
	saysMainPassed(t, got.notes())
}

func TestANewTestBesideOneMainPassesIsNotSaidToHavePassedOnMain(t *testing.T) {
	added := "tests/e2e/immersive-place.spec.ts:120"
	both := placeFailure + "\n  2) [shots] › " + added + ":7 › " + otherTitle + " ─────\n"
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: both, mainDir: aSpecOnMain(t, placeTitle, mainLine)}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses, namedPasses}, nil)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	for _, want := range []string{
		placeSpec + ":299: passes alone on main and on the merged tree",
		added + ": not on main: the branch added it, passes alone on the merged tree",
		"main alone passes " + placeSpec + ":299 (",
		"the branch added " + added + ",",
		"main passes " + placeSpec + ":299 alone, and the branch added " + added,
	} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}

// mw-gq6.2256: main failing TestRed and the merged tree passing TestSlow alone
// was noted and then treated as nothing known: the story was refused and its one
// send-back spent on failures that are not its own.

const redBesideSlow = "--- FAIL: TestRed (0.01s)\n" + slowUnderLoad

func namedFailsRed() (application.NamedRun, error) {
	return failedOnMain("--- FAIL: TestRed (0.01s)\nFAIL\n"), nil
}

// aGateRedBesideSlow is a merged result that fails TestRed and TestSlow, main
// alone failing TestRed only and the merged tree alone answering alone.
func aGateRedBesideSlow(t *testing.T, alone func() (application.NamedRun, error), more func(*apptest.FakeTracker), set ...func(*application.Next)) mergedAlone {
	t.Helper()
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: redBesideSlow}
	return aMergedResultClosedOut(t, gate, []func() (application.NamedRun, error){namedFailsRed, alone}, more, io.Discard, set...)
}

// namesOnlyTestRed fails when text does not name TestRed, or names TestSlow.
func namesOnlyTestRed(t *testing.T, what, text string) {
	t.Helper()
	if !strings.Contains(text, "TestRed") || strings.Contains(text, "TestSlow") {
		t.Errorf("expected %s to name TestRed and not TestSlow, got:\n%s", what, text)
	}
}

func theCarrierOfTestRed(t *testing.T, tracker *apptest.FakeTracker, before []string) {
	t.Helper()
	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 bug filed, got %d: %+v", len(filed), filed)
	}
	namesOnlyTestRed(t, "the title", filed[0].Story.Title)
	namesOnlyTestRed(t, "the description", filed[0].Description)
	namesOnlyTestRed(t, "the acceptance", filed[0].Acceptance)
}

func TestMainRedBesideASlowTestHoldsTheStory(t *testing.T) {
	var before []string
	got := aGateRedBesideSlow(t, namedPasses, func(tracker *apptest.FakeTracker) { before = tracker.Stories() })

	if got.report.Reason != application.ReasonMainRed {
		t.Fatalf("expected the story held on main's red, got %q (%v), notes %q", got.report.Reason, got.err, got.report.Notes)
	}
	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Errorf("expected no send-back, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if got.report.Refused || got.report.Landed || got.gate.runs != 2 {
		t.Errorf("expected a hold with no second gate, got refused %v, landed %v, %d gate runs", got.report.Refused, got.report.Landed, got.gate.runs)
	}
	if detail, err := got.tracker.ShowStory(context.Background(), "mw-x.1"); err != nil || detail.Attempts != 0 {
		t.Errorf("expected no attempt counted, got %d (%v)", detail.Attempts, err)
	}
	theCarrierOfTestRed(t, got.tracker, before)
	if got.report.MainRed == nil || strings.Join(got.report.MainRed.Tests, ",") != "TestRed" {
		t.Errorf("expected main's red to be TestRed alone, got %+v", got.report.MainRed)
	}
	if state, err := got.tracker.StoryState(context.Background(), "mw-x.1", application.MainRedState); err != nil || state != got.report.MainRed.Bug {
		t.Errorf("expected the story held on the carrier %q, got %q (%v)", got.report.MainRed.Bug, state, err)
	}
	for _, want := range []string{"TestRed: fails on main too", "TestSlow: passes alone on the merged tree", "TestSlow passes alone on the merged tree, so the failing tests are not shown to be the story's"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	}
}

// aTrackerThatFilesNothing refuses every bead.
type aTrackerThatFilesNothing struct{ *apptest.FakeTracker }

func (aTrackerThatFilesNothing) CreateStory(context.Context, application.NewStory) (string, error) {
	return "", errors.New("the database is read only")
}

func TestMainRedBesideASlowTestKeepsTheSendBack(t *testing.T) {
	got := aGateRedBesideSlow(t, namedPasses, nil, func(n *application.Next) {
		n.Tracker = aTrackerThatFilesNothing{n.Tracker.(*apptest.FakeTracker)}
	})

	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Fatalf("expected the send-back kept, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if got.report.Reason != application.ReasonMergedTestsFail || got.report.Landed {
		t.Errorf("expected the story refused as today, got reason %q, landed %v", got.report.Reason, got.report.Landed)
	}
	want := "TestRed fails on main alone too and TestSlow passed alone on the merged tree"
	if !strings.Contains(got.mail, want) {
		t.Errorf("expected the mail to say %q, got:\n%s", want, got.mail)
	}
}

func TestMainRedBesideASlowTestKeepsTheSendBackWhenTheWaitIsNotWritten(t *testing.T) {
	got := aGateRedBesideSlow(t, namedPasses, func(tracker *apptest.FakeTracker) {
		tracker.FailOn("AddBlocker", errors.New("refused"))
	})

	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Fatalf("expected the send-back kept, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
}

// mw-gq6.2295: main alone failing only tests the gate did not, and the merged tree
// passing all the gate's alone, was noted as not the story's and then treated as
// nothing known: the story was refused and its one send-back spent.

// aMergedResultThatFailsSlowBesideMainsOther is a merged result that fails
// TestSlow, main alone failing TestRed only and the merged tree alone answering
// alone.
func aMergedResultThatFailsSlowBesideMainsOther(t *testing.T, gate *aHostLoadedByTheMergedGate, alone func() (application.NamedRun, error), more func(*apptest.FakeTracker)) mergedAlone {
	t.Helper()
	gate.merged = []bool{false, true}
	return aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedFailsRed, alone}, more)
}

func TestMainFailingOtherTestsThanTheStorysKeepsTheSendBack(t *testing.T) {
	var before []string
	got := aMergedResultThatFailsSlowBesideMainsOther(t, &aHostLoadedByTheMergedGate{}, namedPasses,
		func(tracker *apptest.FakeTracker) { before = tracker.Stories() })

	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Fatalf("expected the send-back kept, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if got.report.Reason != application.ReasonMergedTestsFail || got.report.Landed || got.gate.runs != 2 {
		t.Errorf("expected the story refused as today, got reason %q, landed %v, %d gate runs", got.report.Reason, got.report.Landed, got.gate.runs)
	}
	want := "TestSlow passed alone on the merged tree and main alone fails none of them"
	if !strings.Contains(got.mail, want) {
		t.Errorf("expected the mail to say %q, got:\n%s", want, got.mail)
	}
	if got.report.MainRed != nil {
		t.Errorf("expected no hold on main's red, got %+v", got.report.MainRed)
	}
	if state, err := got.tracker.StoryState(context.Background(), "mw-x.1", application.MainRedState); err != nil || state != "" {
		t.Errorf("expected the story held on nothing, got %q (%v)", state, err)
	}
	if filed := theTestersFiled(t, got.tracker, before); len(filed) != 0 {
		t.Errorf("expected no bug filed, got %+v", filed)
	}
}

func TestMainFailingOtherTestsAndTheStorysFailingAloneIsSentBack(t *testing.T) {
	got := aMergedResultThatFailsSlowBesideMainsOther(t, &aHostLoadedByTheMergedGate{}, namedFails, nil)

	if got.report.SentBack == "" || got.report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected the story sent back, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
}

func TestMainFailingOtherTestsWithNoRunAloneIsSentBack(t *testing.T) {
	for name, alone := range map[string]func() (application.NamedRun, error){
		"cut at its bound": func() (application.NamedRun, error) {
			return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
		},
		"could not be run": func() (application.NamedRun, error) { return application.NamedRun{}, errors.New("no room on the disk") },
	} {
		t.Run(name, func(t *testing.T) {
			got := aMergedResultThatFailsSlowBesideMainsOther(t, &aHostLoadedByTheMergedGate{}, alone, nil)

			if got.report.SentBack == "" {
				t.Fatalf("expected the story sent back, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
			}
		})
	}
	t.Run("no room to make it", func(t *testing.T) {
		// The drive fills once the run on main alone has been made.
		gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}}
		mainFailsAsTheHostFills := func() (application.NamedRun, error) {
			gate.full = true
			return namedFailsRed()
		}
		got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){mainFailsAsTheHostFills, namedPasses}, nil)

		if len(got.named.asked) != 1 {
			t.Errorf("expected no run on the merged tree, got %q", got.named.asked)
		}
		if got.report.Landed || strings.Contains(got.mail, "send-back is kept") {
			t.Errorf("expected the failure to stand as today, got landed %v and mail:\n%s", got.report.Landed, got.mail)
		}
	})
}

func TestMainRedBesideATestThatFailsAloneIsTheStorysAsBefore(t *testing.T) {
	got := aGateRedBesideSlow(t, namedFails, nil)

	if got.report.SentBack == "" || got.report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected the story sent back, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if got.report.MainRed != nil {
		t.Errorf("expected no hold on main's red, got %+v", got.report.MainRed)
	}
}

func TestMainRedBesideASlowTestHoldsTheBatch(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedFailsRed, namedPasses)
	a.gate.outputs = []string{redBesideSlow}
	a.run(t)

	r := a.report
	if !r.HeldOnMainRed {
		t.Fatalf("expected the batch held on main's red, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	namesOnlyTestRed(t, "why the batch is held", r.Held)
	if len(r.SetAside) != 0 || len(a.runner.Started()) != 0 || a.gate.runs != 1 {
		t.Errorf("expected none left out, no fixer and one gate, got %+v, %v, %d runs", r.SetAside, a.runner.Started(), a.gate.runs)
	}
}

func TestMainRedBesideASlowTestIsAHostGapOfWhatMainFailsAlone(t *testing.T) {
	home := apptest.NewFakeNamedElsewhere()
	home.Runs("desktop", passedOnMain())
	var before []string
	got := aGateRedBesideSlow(t, namedPasses, func(tracker *apptest.FakeTracker) { before = tracker.Stories() }, func(n *application.Next) {
		n.NamedElsewhere = home
		n.Home = &apptest.FakeHomeFile{Text: "desktop 2026-09-29T00:10:00Z mw@desktop"}
	})

	if got.report.Reason != application.ReasonHostGap {
		t.Fatalf("expected the story held on the host's gap, got %q (%v), notes %q", got.report.Reason, got.err, got.report.Notes)
	}
	asked := home.Asked()
	if len(asked) != 1 || strings.Join(asked[0].Tests, ",") != "TestRed" {
		t.Errorf("expected the home asked for TestRed alone, got %+v", asked)
	}
	theCarrierOfTestRed(t, got.tracker, before)
}

// mw-gq6.2269: the note on a failure read with the host busy, but not far over
// its cores, said the tests "were not run again", and a story that landed after
// they passed alone and were run again carried it.

// saysOnlyWhatTheLoadShowed wants the note on a busy failure of what, read at
// load 12, and no word in it or the mail about what was done after.
func saysOnlyWhatTheLoadShowed(t *testing.T, got mergedAlone, what, load string) {
	t.Helper()
	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	want := what + " failed while laptop was at load " + load + " of 8 cores, under 2 times them, so the load alone is no reason to run them again"
	for name, text := range map[string]string{"notes": got.notes(), "mail": got.mail} {
		if !strings.Contains(text, want) {
			t.Errorf("expected the %s to say %q, got:\n%s", name, want, text)
		}
		if strings.Contains(text, "were not run again") {
			t.Errorf("expected no word in the %s that they were not run again, got:\n%s", name, text)
		}
	}
}

func TestABusyFailureThatIsRunAgainIsNotNotedAsNotRunAgain(t *testing.T) {
	t.Run("the gate on the merged result", func(t *testing.T) {
		got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false, true}}, []func() (application.NamedRun, error){namedPasses, namedPasses}, nil)
		saysOnlyWhatTheLoadShowed(t, got, "the rig's tests on the merged result", "12.8")
	})
	t.Run("the gate in the worktree", func(t *testing.T) {
		got := aWorktreeThatFails(t, &aGateLoadedAsItFails{passes: []bool{false, true}}, namedPasses, namedPasses)
		saysOnlyWhatTheLoadShowed(t, got.mergedAlone, "the rig's tests", "12.8")
	})
}

func TestBusyChangedSpecsThatAreRunAgainAreNotNotedAsNotRunAgain(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)
	saysOnlyWhatTheLoadShowed(t, got.mergedAlone, "the changed specs", "12.0")
}

// mw-gq6.2244: a changed spec that failed in a busy gate and passed alone was
// still the story's: it was run again only when the host was at twice its cores,
// and was never run alone on the tree that failed.

type specsAlone struct {
	mergedAlone
	specs *aSpecsHost
	named *namedRunsIn
	vault *fakeVault
}

// busyAfterRun is a host that is calm but from the changed specs' run number
// failed until it has been waited on, between its cores and twice them.
func busyAfterRun(failed int) func(runs, waits int) application.LoadReading {
	return func(runs, waits int) application.LoadReading {
		if runs == failed && waits == 0 {
			return specsBusy
		}
		return specsCalm
	}
}

// aStoryWhoseChangedSpecsFail closes out a story whose rig's tests pass and whose
// changed specs answer specs' results in turn; the runs of the failing specs by
// name answer named in turn. fastForward says the merge makes nothing new, so
// that the specs run only in the story's worktree.
func aStoryWhoseChangedSpecsFail(t *testing.T, specs *aSpecsHost, fastForward bool, named ...func() (application.NamedRun, error)) specsAlone {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	main := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	var landing interface {
		application.Landing
		application.Worktrees
	} = main
	if fastForward {
		landing = &aFastForwardLanding{aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}}
	}
	got := specsAlone{specs: specs, named: &namedRunsIn{answers: named}, vault: vault}
	got.tracker = tracker
	mailbox := apptest.NewFakeMailbox()
	got.report, got.err = application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: gatePasses{}, SpecChecks: specs, Slot: aSlot{}, Mailbox: mailbox,
		Runner:      apptest.NewFakeRunner(),
		Boot:        application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"},
		NamedChecks: got.named, Load: specs, LoadWait: specs.wait,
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

func TestAChangedSpecThatFailsUnderLoadAndPassesAloneThereIsNotTheStorys(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if len(got.named.dirs) != 1 || got.named.dirs[0] != specs.dirs[0] || strings.Join(got.named.asked[0], ",") != "TestA" {
		t.Errorf("expected TestA run alone once, in the worktree %v and not on main, got %q in %q", specs.dirs, got.named.asked, got.named.dirs)
	}
	if specs.runs != 2 {
		t.Errorf("expected the changed specs run whole twice, got %d runs", specs.runs)
	}
	for _, want := range []string{"TestA", "tests/e2e/a.spec.ts", "load 12.0 of 8 cores", "load 2.0 of 8 cores", "passed alone on the story's tree", "not mw-x.1's"} {
		if !strings.Contains(got.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
		if !strings.Contains(got.mail, want) {
			t.Errorf("expected the mail to say %q, got:\n%s", want, got.mail)
		}
	}
}

func TestAChangedSpecThatFailsAloneThereIsRefusedAsBefore(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	failsToo := func() (application.NamedRun, error) { return failedOnMain("--- FAIL: TestA (0.01s)\nFAIL\n"), nil }
	got := aStoryWhoseChangedSpecsFail(t, specs, true, failsToo)

	if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if specs.runs != 1 {
		t.Errorf("expected the changed specs not run whole again, got %d runs", specs.runs)
	}
	if len(got.named.dirs) == 0 || got.named.dirs[0] != specs.dirs[0] {
		t.Errorf("expected the failing spec run alone in the worktree %v first, got %q", specs.dirs, got.named.dirs)
	}
	if !strings.Contains(got.report.Why, "the rig's changed specs fail in the worktree") || strings.Contains(got.report.Why, "passed alone") {
		t.Errorf("expected today's words, got %q", got.report.Why)
	}
	if !strings.Contains(got.notes(), "TestA fails alone on the story's tree too") {
		t.Errorf("expected a note that TestA fails alone there too, got:\n%s", got.notes())
	}
}

func TestChangedSpecsThatFailAgainWholeAfterTheSpecPassedAloneAreRefused(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)

	if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	for _, want := range []string{"TestA passed alone on the story's tree", "the rig's changed specs fail in the worktree"} {
		if !strings.Contains(got.report.Why, want) {
			t.Errorf("expected the stop to say %q, got %q", want, got.report.Why)
		}
	}
	if specs.runs != 2 {
		t.Errorf("expected the changed specs run whole twice and no more, got %d runs", specs.runs)
	}
	if strings.Contains(got.notes(), "the failure is the story's") {
		t.Errorf("expected no word that the failure is the story's, got:\n%s", got.notes())
	}
}

func TestAChangedSpecThatFailsOnTheMergedResultIsRunAloneInTheLandingWorktree(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{passedSpecs(), failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(2)}
	got := aStoryWhoseChangedSpecsFail(t, specs, false, namedPasses)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if specs.runs != 3 || specs.dirs[1] != "/landing" {
		t.Fatalf("expected the specs run in the worktree and twice on the merged result, got %d runs in %v", specs.runs, specs.dirs)
	}
	if len(got.named.dirs) != 1 || got.named.dirs[0] != "/landing" {
		t.Errorf("expected the spec run alone in the landing worktree, got %q", got.named.dirs)
	}
	if !strings.Contains(got.notes(), "passed alone on the merged tree") {
		t.Errorf("expected a note that says TestA passed alone on the merged tree, got:\n%s", got.notes())
	}
}

func TestChangedSpecsThatFailAgainOnTheMergedResultKeepTheSendBack(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{passedSpecs(), failedSpecs("TestA"), failedSpecs("TestA")}, loads: busyAfterRun(2)}
	got := aStoryWhoseChangedSpecsFail(t, specs, false, namedPasses)

	if got.report.Landed || got.report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected a merged-tests-fail stop, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Errorf("expected no send-back, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if !strings.Contains(got.report.Why, "TestA passed alone on the merged tree") {
		t.Errorf("expected the stop to say TestA passed alone on the merged tree, got %q", got.report.Why)
	}
	if specs.runs != 3 {
		t.Errorf("expected the specs run whole twice on the merged result, got %d runs", specs.runs)
	}
}

func TestChangedSpecsReadFarOverAreRunAgainAsBeforeAndNotAlone(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)

	if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
	}
	if specs.runs != 2 {
		t.Errorf("expected the changed specs run again once, got %d runs", specs.runs)
	}
	for _, dir := range got.named.dirs {
		if dir == specs.dirs[0] {
			t.Errorf("expected no run alone in the worktree, got %q", got.named.dirs)
		}
	}
}

func TestAChangedSpecsRunAloneThatCannotBeMadeLeavesTodaysWordsAndSaysWhy(t *testing.T) {
	cut := func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}
	noLine := func() (application.NamedRun, error) { return application.NamedRun{}, nil }
	driveFills := func(runs, waits int) application.LoadReading {
		if runs >= 1 {
			return aDriveWith(10 << 30)
		}
		return specsCalm
	}
	for name, c := range map[string]struct {
		loads func(runs, waits int) application.LoadReading
		named func() (application.NamedRun, error)
		want  string
	}{
		"cut at its bound":   {busyAfterRun(1), cut, "the run did not end in 10m0s"},
		"no command by name": {busyAfterRun(1), noLine, "the rig names no command to run tests by name"},
		"no room":            {driveFills, namedPasses, "has no room"},
	} {
		t.Run(name, func(t *testing.T) {
			specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: c.loads}
			got := aStoryWhoseChangedSpecsFail(t, specs, true, c.named)

			if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
				t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
			}
			if !strings.Contains(got.report.Why, "the rig's changed specs fail in the worktree") || specs.runs != 1 {
				t.Errorf("expected today's words and one run, got %q after %d runs", got.report.Why, specs.runs)
			}
			for _, want := range []string{"TestA was not run alone on the story's tree", c.want} {
				if !strings.Contains(got.notes(), want) {
					t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
				}
			}
		})
	}
}

// mw check hands its changed specs to a process of its own, which keeps with its
// result that it was the run again after the spec passed alone: a call that ended
// while that run was still going leaves the next one no third run to make.
func TestCheckReadingADetachedRunAgainOfTheChangedSpecsMakesNoThirdRun(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &slowChecks{pass: true})
	records := &logRecords{dir: t.TempDir()}
	clock := newCallClock()
	release := make(chan struct{})
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	specs.during = func(run int) {
		if run == 2 {
			// The run again outlasts the call that started it.
			clock.Pass(application.CheckCallBudget + time.Minute)
			<-release
		}
	}
	named := &namedRunsIn{answers: []func() (application.NamedRun, error){namedPasses}}
	starter := &specsStarter{}
	landing := aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"}
	build := func(worker bool) application.Check {
		k := application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: landing, Checks: &slowChecks{pass: true},
			SpecChecks: specs, Records: records, Logs: records,
			NamedChecks: named, Load: specs, LoadWait: specs.wait,
			SpecsPoll: 5 * time.Millisecond, Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(&lockedBuffer{}),
		}
		if worker {
			k.SpecsWorker = true
		} else {
			k.SpecsStarter = starter
			k.CallBudget, k.CallNow, k.KeepPlace = application.CheckCallBudget, clock.Now, application.CheckKeepPlace
		}
		return k
	}
	starter.run = func() { _, _ = build(true).Run(context.Background(), "mw-x.1") }

	_, _ = build(false).Run(context.Background(), "mw-x.1")
	close(release)
	starter.wait()
	report, _ := build(false).Run(context.Background(), "mw-x.1")

	if specs.runs != 2 {
		t.Errorf("expected the changed specs run whole twice and no more, got %d runs", specs.runs)
	}
	if len(report.Refusals) != 1 || !strings.Contains(report.Refusals[0].Why, "TestA passed alone on the story's tree") {
		t.Errorf("expected one refusal saying TestA passed alone on the story's tree, got %+v\n%s", report.Refusals, strings.Join(report.Notes, "\n"))
	}
}

// mw-gq6.2255: only a Playwright test was ever known as new, by its title: a new
// vitest file was asked of main, named nothing and was "not run", never run on
// the tree, and a new Go test "passed" on main with nothing to run.

const (
	newVitest   = "src/place.test.ts"
	vitestFails = " ❯ src/place.test.ts (1 test | 1 failed)\n" +
		" FAIL  src/place.test.ts > places the verse\nError: Test timed out in 5000ms.\n"
	goFails = "--- FAIL: TestSlow (280.00s)\n    slow_test.go:9: Hook timed out in 280000ms\nFAIL\n" +
		"FAIL\texample.com/rig/slow\t280.01s\nFAIL\n"
)

// aWorktreeOfMain is a worktree of main holding files, by their paths.
func aWorktreeOfMain(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// aGoMain is a worktree of a Go rig's main: the module example.com/rig, with
// files besides.
func aGoMain(t *testing.T, files map[string]string) string {
	t.Helper()
	all := map[string]string{"go.mod": "module example.com/rig\n\ngo 1.24\n"}
	for name, text := range files {
		all[name] = text
	}
	return aWorktreeOfMain(t, all)
}

// landsWithNothingAskedOfMain expects the story landed after one run by name,
// on the merged tree, of just want.
func landsWithNothingAskedOfMain(t *testing.T, got mergedAlone, want string) {
	t.Helper()
	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	if got.report.SentBack != "" || got.sentBackState(t) != "" {
		t.Errorf("expected no send-back, got %q and state %q", got.report.SentBack, got.sentBackState(t))
	}
	if len(got.named.asked) != 1 || strings.Join(got.named.asked[0], ",") != want {
		t.Errorf("expected %s run alone once and nothing on main, got %q", want, got.named.asked)
	}
	if got.gate.runs != 3 {
		t.Errorf("expected the worktree gate and the merged gate twice, got %d runs", got.gate.runs)
	}
	if line := want + ": not on main: the branch added it, passes alone on the merged tree"; !strings.Contains(got.notes(), line) {
		t.Errorf("expected a note that says %q, got:\n%s", line, got.notes())
	}
	saysMainPassed(t, got.notes())
	saysMainPassed(t, got.mail)
}

func TestANewVitestFileIsRunAloneOnTheMergedTree(t *testing.T) {
	main := aWorktreeOfMain(t, map[string]string{"src/other.test.ts": "it('x', () => {})\n"})
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: vitestFails, mainDir: main}
	got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses}, nil)

	landsWithNothingAskedOfMain(t, got, newVitest)
}

func TestANewGoTestIsRunAloneOnTheMergedTree(t *testing.T) {
	for name, files := range map[string]map[string]string{
		// TestSlower and a TestSlow of another package are not this TestSlow.
		"in a package main has": {
			"slow/other_test.go": "package slow\n\nfunc TestSlower(t *testing.T) {}\n",
			"other/slow_test.go": "package other\n\nfunc TestSlow(t *testing.T) {}\n",
			"slow/helper.go":     "package slow\n\nfunc TestSlow() {}\n",
			"slow/sub/a_test.go": "package sub\n\nfunc TestSlow(t *testing.T) {}\n",
		},
		"in a package the branch added": {"other/a.go": "package other\n"},
	} {
		t.Run(name, func(t *testing.T) {
			gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: goFails, mainDir: aGoMain(t, files)}
			got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses}, nil)

			landsWithNothingAskedOfMain(t, got, "TestSlow")
		})
	}
}

func TestATestMainHasIsAskedOfMain(t *testing.T) {
	goTest := "package slow\n\nimport \"testing\"\n\nfunc TestSlow(t *testing.T) {}\n"
	for name, c := range map[string]struct {
		output, test string
		files        map[string]string
	}{
		"a vitest file":                  {vitestFails, newVitest, map[string]string{newVitest: "it('places the verse', () => {})\n"}},
		"a new title in a vitest file":   {vitestFails, newVitest, map[string]string{newVitest: "it('another title', () => {})\n"}},
		"a vitest file below the root":   {vitestFails, newVitest, map[string]string{"web/" + newVitest: "it('x', () => {})\n"}},
		"a go test":                      {goFails, "TestSlow", map[string]string{"go.mod": "module example.com/rig\n", "slow/slow_test.go": goTest}},
		"a go test of a nested module":   {goFails, "TestSlow", map[string]string{"go.mod": "module example.com/top\n", "nested/go.mod": "module example.com/rig\n", "nested/slow/slow_test.go": goTest}},
		"a go package that is not found": {goFails, "TestSlow", map[string]string{"go.mod": "module example.org/elsewhere\n"}},
		"no package named":               {slowUnderLoad, "TestSlow", map[string]string{"go.mod": "module example.com/rig\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: c.output, mainDir: aWorktreeOfMain(t, c.files)}
			got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses, namedPasses}, nil)

			if len(got.named.asked) != 2 || strings.Join(got.named.asked[0], ",") != c.test {
				t.Fatalf("expected %s asked of main and then of the merged tree, got %q\n%s", c.test, got.named.asked, got.notes())
			}
			if want := c.test + ": passes alone on main and on the merged tree"; !strings.Contains(got.notes(), want) {
				t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
			}
		})
	}
}

// mw-gq6.2257: when every failing test is new nothing is run on main, so no wait
// for a calm host is before a run on main.
func TestNoWaitNamesARunOnMainThatIsNotMade(t *testing.T) {
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: vitestFails, mainDir: aWorktreeOfMain(t, map[string]string{"package.json": "{}\n"})}
	// The host is busy after the failing gate, so the run alone has to wait.
	var said bytes.Buffer
	got := aMergedResultThatFailsSaying(t, gate, []func() (application.NamedRun, error){namedPasses}, &said)

	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
	}
	all := said.String() + got.notes() + got.mail
	if want := "calm before the run of the failing tests on the merged tree alone"; !strings.Contains(all, want) {
		t.Errorf("expected a wait said to be %q, got:\n%s", want, all)
	}
	if unwanted := "the run of the failing tests on main alone"; strings.Contains(all, unwanted) {
		t.Errorf("expected no word of %q, got:\n%s", unwanted, all)
	}
}

// Where main has some of the failing tests the wait before its run stands, and
// the landing is opened again after it, as the target moves meanwhile.
func TestAWaitBeforeARunOnMainThatIsMadeStillNamesIt(t *testing.T) {
	main := aWorktreeOfMain(t, map[string]string{newVitest: "it('places the verse', () => {})\n"})
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: vitestFails, mainDir: main}
	var said bytes.Buffer
	got := aMergedResultThatFailsSaying(t, gate, []func() (application.NamedRun, error){namedPasses, namedPasses}, &said)

	if want := "calm before the run of the failing tests on main alone"; !strings.Contains(said.String(), want) {
		t.Errorf("expected a wait said to be %q, got:\n%s", want, said.String())
	}
	if !got.report.Landed || len(got.named.asked) != 2 {
		t.Errorf("expected the story landed after a run on main and one on the merged tree, got %q, why %q", got.named.asked, got.report.Why)
	}
}

// mw check says of a mixed failure what main fails and what passed alone, and
// claims nothing of main for the latter.
func TestCheckSaysWhichTestPassedAloneBesideMainsRed(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	gate := &aGateLoadedAsItFails{passes: []bool{false}}
	gate.load, gate.output = 2, redBesideSlow
	named := &namedRunsIn{answers: []func() (application.NamedRun, error){namedFailsRed, namedPasses}}
	landing := &aFastForwardLanding{aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}}
	report, err := application.Check{
		Tracker: tracker, Landing: landing, Checks: gate,
		NamedChecks: named, Load: gate, LoadWait: gate.wait,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if len(report.Refusals) != 1 {
		t.Fatalf("expected one refusal, got err %v, refusals %v", err, report.Refusals)
	}
	got := report.Refusals[0]
	for _, want := range []string{"main is red: TestRed fail on", "TestSlow passed alone on the story's tree"} {
		if got.Reason != application.ReasonMainRed || !strings.Contains(got.Why, want) {
			t.Errorf("expected a main-red refusal that says %q, got %q: %s", want, got.Reason, got.Why)
		}
	}
}

// mw-gq6.2343: the run of the failing tests alone on main read no clock, so a
// host whose wall clock was stepping could file a main-red bug, and hold the
// story on it, for the clock alone.

// stepsBack is a clock that steps back n times, 200 ms each.
func stepsBack(n int) *scriptedClock {
	steps := make([]time.Duration, n)
	for i := range steps {
		steps[i] = -200 * time.Millisecond
	}
	return newScriptedClock(steps...)
}

// afterTheSteps answers run once clock's script has been read, so that its steps
// all fell while the run was watched.
func afterTheSteps(clock *scriptedClock, run func() (application.NamedRun, error)) func() (application.NamedRun, error) {
	return func() (application.NamedRun, error) {
		<-clock.drained
		return run()
	}
}

func TestMainRedOnAHostWhoseClockStepsFilesNothing(t *testing.T) {
	closedOut := func(t *testing.T, clock *scriptedClock, merged []bool, named ...func() (application.NamedRun, error)) (mergedAlone, []application.StoryDetail) {
		t.Helper()
		var before []string
		got := aMergedResultClosedOut(t, &aHostLoadedByTheMergedGate{merged: merged}, named,
			func(tracker *apptest.FakeTracker) { before = tracker.Stories() }, io.Discard,
			func(n *application.Next) { n.Clock = clock })
		return got, theTestersFiled(t, got.tracker, before)
	}
	// blamedAsToday is the story whose run alone could not be made: sent back for
	// the gate's failure, with nothing filed and nothing to wait on.
	blamedAsToday := func(t *testing.T, got mergedAlone, filed []application.StoryDetail) {
		t.Helper()
		if len(filed) != 0 {
			t.Errorf("expected no bug filed, got %+v", filed)
		}
		detail, err := got.tracker.ShowStory(context.Background(), "mw-x.1")
		if err != nil || len(detail.Needs) != 0 {
			t.Errorf("expected no blocker on the story, got %q (%v)", detail.Needs, err)
		}
		if got.report.MainRed != nil || got.report.Reason != application.ReasonMergedTestsFail || got.report.SentBack == "" {
			t.Errorf("expected the story sent back as today, got main red %+v, reason %q, sent back %q, notes %q",
				got.report.MainRed, got.report.Reason, got.report.SentBack, got.report.Notes)
		}
	}

	t.Run("a red run on a stepping clock files nothing", func(t *testing.T) {
		clock := stepsBack(25)
		got, filed := closedOut(t, clock, []bool{false}, afterTheSteps(clock, namedFails))

		blamedAsToday(t, got, filed)
		for _, want := range []string{"laptop's wall clock stepped back 25 times", "over 20 an hour"} {
			if !strings.Contains(got.notes(), want) || !strings.Contains(got.report.MainNotChecked, want) {
				t.Errorf("expected the report to say %q, got main not checked %q, notes:\n%s", want, got.report.MainNotChecked, got.notes())
			}
		}
		if strings.Contains(got.notes(), "main is red") {
			t.Errorf("expected main not called red, got:\n%s", got.notes())
		}
	})

	t.Run("the same red run on a steady clock files the bug", func(t *testing.T) {
		got, filed := closedOut(t, stepsBack(0), []bool{false}, namedFails)

		if got.report.Reason != application.ReasonMainRed || len(filed) != 1 {
			t.Fatalf("expected the story held on main's red and 1 bug, got reason %q (%v), %+v", got.report.Reason, got.err, filed)
		}
	})

	t.Run("a green run on a stepping clock is read as today", func(t *testing.T) {
		clock := stepsBack(25)
		got, filed := closedOut(t, clock, []bool{false, true}, afterTheSteps(clock, namedPasses), namedPasses)

		if got.err != nil || !got.report.Landed || len(filed) != 0 {
			t.Fatalf("expected the story landed, got err %v, reason %q, filed %+v, notes %q", got.err, got.report.Reason, filed, got.report.Notes)
		}
		if strings.Contains(got.notes(), "wall clock") {
			t.Errorf("expected nothing said of the clock, got:\n%s", got.notes())
		}
	})

	t.Run("a red run on the merged tree on a stepping clock is not counted", func(t *testing.T) {
		// Enough steps that what main's run reads of them leaves the tree's over.
		clock := stepsBack(1000)
		got, filed := closedOut(t, clock, []bool{false}, namedPasses, afterTheSteps(clock, namedFails))

		blamedAsToday(t, got, filed)
		if !strings.Contains(got.notes(), "TestSlow was not run alone on the merged tree: laptop's wall clock stepped back") {
			t.Errorf("expected the run on the tree not counted, got:\n%s", got.notes())
		}
		if strings.Contains(got.notes(), "fails alone on the merged tree too") {
			t.Errorf("expected no word that it fails on the tree too, got:\n%s", got.notes())
		}
	})
}

// mw-gq6.2344: a batch whose failing tests all pass alone on the batch, main
// alone failing other tests only, had no second gate and went to a fixer with
// nothing to fix.

// mainFailsNone are the words a batch's gate run again says of tests main alone
// does not fail.
const mainFailsNone = "passed alone on the batch (main alone fails none of them)"

func TestABatchWhoseTestsPassAloneBesideMainsOtherFailureStartsNoFixer(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedFailsRed, namedPasses)
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" || r.HeldOnMainRed {
		t.Fatalf("expected the batch landed, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.2,mw-e.3" || len(r.SetAside) != 0 {
		t.Errorf("expected every story landed and none left out, got %s, set aside %+v", got, r.SetAside)
	}
	if got := a.runner.Started(); len(got) != 0 {
		t.Errorf("expected no fixer started, got %v", got)
	}
	if a.gate.runs != 2 || len(a.named.dirs) != 2 {
		t.Errorf("expected the gate run twice and two runs by name, got %d and %v", a.gate.runs, a.named.dirs)
	}
	for _, want := range []string{slowTest, mainFailsNone, "at load 12.8 of 8 cores", "at load 2.0 of 8 cores", "the failure was the host's load"} {
		if !strings.Contains(a.notes(), want) {
			t.Errorf("expected a note saying %q, got:\n%s", want, a.notes())
		}
		if !strings.Contains(r.String(), want) {
			t.Errorf("expected the mail to say %q, got:\n%s", want, r.String())
		}
	}
	for _, never := range []string{"passed alone on main", "main alone passes"} {
		if strings.Contains(r.String(), never) {
			t.Errorf("expected main not said to pass them (%q), got:\n%s", never, r.String())
		}
	}
}

func TestABatchGateThatFailsAgainBesideMainsOtherFailureGoesOnAsARedBatch(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false}, false, namedFailsRed, namedPasses)
	a.run(t)

	if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 2 {
		t.Fatalf("expected one fixer started after two gate runs, got %v, held %q", *a.atFixerIn, a.report.Held)
	}
	if a.report.Landed || a.gate.runs != 2 || len(a.named.dirs) != 2 {
		t.Errorf("expected the batch held with no third run, got landed %v, %d runs, %v", a.report.Landed, a.gate.runs, a.named.dirs)
	}
	if want := slowTest + " " + mainFailsNone; !strings.Contains(a.report.String(), want) {
		t.Errorf("expected the words to say %q, got:\n%s", want, a.report.String())
	}
}

func TestABatchTestNotShownToPassAloneBesideMainsOtherFailureIsNotRunAgain(t *testing.T) {
	for name, alone := range map[string]func() (application.NamedRun, error){
		"fails alone on the batch": namedFails,
		"cut at its bound": func() (application.NamedRun, error) {
			return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := aBatchThatFailsUnderLoad(t, []bool{false, true}, false, namedFailsRed, alone)
			a.run(t)

			if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 1 || a.gate.runs != 1 {
				t.Fatalf("expected one fixer after one gate run, got %v, %d runs, held %q", *a.atFixerIn, a.gate.runs, a.report.Held)
			}
		})
	}
}
