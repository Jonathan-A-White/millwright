package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
)

// mw-gq6.2232: a batch's failing tests were run alone on main and never on the
// batch, so a test that is only slow under load cost a story its place in the
// batch, or a fixer session with nothing to fix. Main passing them, they are now
// run alone on the batch's own worktree, and the gate is run again whole, once,
// when they pass there too.

const (
	batchDir = "/rigs/millwright/.landing-595"
	slowTest = "TestSlow"
	// otherFails is a second run's failure, in another story's test file.
	otherFails = "--- FAIL: TestOther (1.00s)\n    other_test.go:9: expected 3, got 4\nFAIL\n"
)

// aBatchGate is the rig's tests on a batch of a host of 8 cores, calm until they
// fail: a failing run leaves it at load 12.8, and a wait calms it again.
type aBatchGate struct {
	load    float64
	passes  []bool
	outputs []string
	runs    int
	// full is a host with no room, stuck one that no wait calms.
	full, stuck bool
}

func (g *aBatchGate) Load(context.Context) (application.LoadReading, error) {
	if g.full {
		return aDriveWith(10 << 30), nil
	}
	return application.LoadReading{Load: g.load, Cores: 8}, nil
}

func (g *aBatchGate) wait(context.Context, time.Duration) error {
	if g.stuck {
		return nil
	}
	g.load = 2
	return nil
}

func (g *aBatchGate) Run(context.Context, string, string) (application.Checked, error) {
	pass := g.passes[min(g.runs, len(g.passes)-1)]
	out := "ok\n"
	if !pass {
		out, g.load = slowUnderLoad, 12.8
		if len(g.outputs) > 0 {
			out = g.outputs[min(g.runs, len(g.outputs)-1)]
		}
	}
	g.runs++
	return application.Checked{Command: "make test", Passed: pass, Output: out}, nil
}

// aRunnerThatCounts keeps how many runs of the gate were made when each fixer
// started.
type aRunnerThatCounts struct {
	endedRunner
	gate    *aBatchGate
	atStart *[]int
}

func (r aRunnerThatCounts) Start(ctx context.Context, spec application.SessionSpec) error {
	*r.atStart = append(*r.atStart, r.gate.runs)
	return r.endedRunner.Start(ctx, spec)
}

type aBatchSlowUnderLoad struct {
	aSetAsideBatch
	gate      *aBatchGate
	named     *namedRunsIn
	atFixerIn *[]int
}

// aBatchThatFailsUnderLoad is a batch of three whose gate answers passes; the
// runs of the failing tests by name answer named in turn, main's first. ownerNamed
// says which story changed each test file, so that the batch can leave it out.
func aBatchThatFailsUnderLoad(t *testing.T, passes []bool, ownerNamed bool, named ...func() (application.NamedRun, error)) aBatchSlowUnderLoad {
	t.Helper()
	a := aBatchOf(t, 3)
	aQueuedInTheTracker(t, a)
	rebuilding := &aRebuildingLanding{aBranchConflictLanding: aBranchConflictLanding{conflicts: map[string]bool{}}}
	rebuilding.AheadCount = 1
	gate := &aBatchGate{load: 2, passes: passes}
	names := &namedRunsIn{answers: named}
	a.land.Next.Landing = rebuilding
	a.land.Next.Worktrees = &fetchOnly{}
	a.land.Next.Checks = gate
	a.land.Next.NamedChecks = names
	a.land.Next.Load, a.land.Next.LoadWait = gate, gate.wait
	a.land.Next.Slot = aSlot{}
	a.land.Next.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	a.land.Records = &batchFilesKept{put: map[string]string{}}
	if ownerNamed {
		a.land.Next.Changes = redBranchFiles{
			"origin/mw/mw-e.1": {"pkg/a.go"},
			"origin/mw/mw-e.2": {"pkg/slow_test.go"},
			"origin/mw/mw-e.3": {"pkg/other_test.go"},
		}
	}
	vault := newFakeVault()
	vault.written["batch-millwright-595/"+application.ResultFileName] = `{"subtype":"error_max_turns","is_error":true,"result":"I ran out."}`
	a.land.Next.Vault = vault
	a.land.Next.Boot = application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"}
	atStart := &[]int{}
	a.runner = endedRunner{apptest.NewFakeRunner(), application.SessionStatus{State: application.StateExited}}
	a.land.Next.Runner = aRunnerThatCounts{a.runner, gate, atStart}
	a.land.Next.Out, a.land.Next.Err = io.Discard, io.Discard
	a.land.Next.Room.FixerRoomWait = time.Hour // the gate leaves the host busy
	return aBatchSlowUnderLoad{aSetAsideBatch: a, gate: gate, named: names, atFixerIn: atStart}
}

func (a aBatchSlowUnderLoad) notes() string { return strings.Join(a.report.Notes, "\n") }

func TestABatchTestThatPassesAloneOnTheBatchIsRunAgain(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedPasses, namedPasses)
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the batch landed, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.2,mw-e.3" || len(r.SetAside) != 0 {
		t.Errorf("expected every story landed and none left out, got %s, set aside %+v", got, r.SetAside)
	}
	if got := a.runner.Started(); len(got) != 0 {
		t.Errorf("expected no fixer started, got %v", got)
	}
	if a.gate.runs != 2 {
		t.Errorf("expected the gate run twice, got %d", a.gate.runs)
	}
	if len(a.named.dirs) != 2 || a.named.dirs[0] == batchDir || a.named.dirs[1] != batchDir {
		t.Errorf("expected the failing test run on main and then on the batch, got %v", a.named.dirs)
	}
	for _, want := range []string{slowTest, "at load 12.8 of 8 cores", "at load 2.0 of 8 cores", "passed alone on the batch", "the failure was the host's load"} {
		if !strings.Contains(a.notes(), want) {
			t.Errorf("expected a note naming %q, got:\n%s", want, a.notes())
		}
	}
	if strings.Contains(r.String(), "after the fixer") {
		t.Errorf("expected no fixer spoken of, got:\n%s", r.String())
	}
}

func TestABatchTestThatFailsAloneOnTheBatchLeavesTheOwnerOutAsBefore(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedPasses, namedFails)
	a.run(t)

	r := a.report
	if !r.Landed || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Fatalf("expected mw-e.2 left out and the rest landed, got landed %v, set aside %+v, held %q", r.Landed, r.SetAside, r.Held)
	}
	if a.gate.runs != 2 || len(a.named.dirs) != 2 {
		t.Errorf("expected two gate runs and two runs by name, got %d and %v", a.gate.runs, a.named.dirs)
	}
}

func TestABatchGateThatFailsAgainGoesOnFromTheSecondRunsTests(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, false, true}, true, namedPasses, namedPasses)
	a.gate.outputs = []string{slowUnderLoad, otherFails}
	a.run(t)

	r := a.report
	if !r.Landed || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.3" {
		t.Fatalf("expected mw-e.3, whose test the second run failed, left out, got landed %v, set aside %+v, held %q", r.Landed, r.SetAside, r.Held)
	}
	if !strings.Contains(r.SetAside[0].Why, "TestOther") {
		t.Errorf("expected it left out for the second run's test, got %q", r.SetAside[0].Why)
	}
	if len(a.named.dirs) != 2 {
		t.Errorf("expected nothing run alone a second time, got %v", a.named.dirs)
	}
}

func TestABatchGateThatFailsAgainStartsTheFixerAfterTwoRuns(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false}, false, namedPasses, namedPasses)
	a.run(t)

	if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 2 {
		t.Fatalf("expected one fixer started after two gate runs, got %v, held %q", *a.atFixerIn, a.report.Held)
	}
	if a.report.Landed || len(a.named.dirs) != 2 {
		t.Errorf("expected the batch held and nothing run alone a second time, got landed %v, %v", a.report.Landed, a.named.dirs)
	}
	if strings.Contains(a.report.String(), "after the fixer") {
		t.Errorf("expected no run said to be after the fixer, which failed, got:\n%s", a.report.String())
	}
}

func TestABatchRunAloneThatCannotBeMadeLeavesTodaysRoadAndSaysWhy(t *testing.T) {
	cut := func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}
	for name, c := range map[string]struct {
		full  bool
		alone func() (application.NamedRun, error)
		why   string
	}{
		"cut":     {alone: cut, why: "did not end in 10m"},
		"no room": {full: true, alone: namedPasses, why: "has no room"},
	} {
		t.Run(name, func(t *testing.T) {
			var a aBatchSlowUnderLoad
			onMain := func() (application.NamedRun, error) {
				a.gate.full = c.full
				return namedPasses()
			}
			a = aBatchThatFailsUnderLoad(t, []bool{false, true}, true, onMain, c.alone)
			a.run(t)

			r := a.report
			if len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
				t.Fatalf("expected mw-e.2 left out as before, got %+v, held %q", r.SetAside, r.Held)
			}
			want := slowTest + " was not run alone on the batch"
			if !strings.Contains(a.notes(), want) || !strings.Contains(a.notes(), c.why) {
				t.Errorf("expected a note saying %q and %q, got:\n%s", want, c.why, a.notes())
			}
		})
	}
}

// A gate run again that reaches no verdict is the host's: the batch is held for
// it, and is not kept as red for the drain to split.
func TestABatchGateThatCannotBeRunAgainHoldsTheBatchAndIsNotKeptAsRed(t *testing.T) {
	var a aBatchSlowUnderLoad
	alone := func() (application.NamedRun, error) {
		a.gate.load, a.gate.stuck = 12.8, true
		return namedPasses()
	}
	a = aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedPasses, alone)
	a.run(t)

	r := a.report
	if r.Landed || a.gate.runs != 1 || len(r.SetAside) != 0 || len(a.runner.Started()) != 0 {
		t.Fatalf("expected the batch held, no run again, none left out and no fixer, got landed %v, %d runs, %+v", r.Landed, a.gate.runs, r.SetAside)
	}
	if !strings.Contains(r.Held, "load") {
		t.Errorf("expected it held for the host's load, got %q", r.Held)
	}
	if m := r.Metric(time.Now()); m.Red || m.Suspect != "" {
		t.Errorf("expected a held line that is not red, got %+v", m)
	}
}
