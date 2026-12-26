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

func (a aBatchSlowUnderLoad) landing() *aRebuildingLanding {
	return a.land.Next.Landing.(*aRebuildingLanding)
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

// mw-gq6.2258: the gate of a batch made again without a story, and the gate after
// a batch's fixer, were judged by one red run: the failing tests were never run
// alone on the tree that failed.

const fixerEndedWell = `{"subtype":"success","is_error":false,"result":"done"}`

// theFixerEndsWell makes the batch's fixer end in success.
func (a aBatchSlowUnderLoad) theFixerEndsWell() {
	a.land.Next.Vault.(*fakeVault).written["batch-millwright-595/"+application.ResultFileName] = fixerEndedWell
	a.landing().theFixerKeptTheBranches = true
}

// aRemadeBatch is a batch whose first gate leaves mw-e.2 out, TestSlow failing
// alone on the batch, and whose batch made again then answers passes, the runs
// alone on main and on it answering onMain and alone.
func aRemadeBatch(t *testing.T, passes []bool, alone func() (application.NamedRun, error)) aBatchSlowUnderLoad {
	t.Helper()
	return aBatchThatFailsUnderLoad(t, passes, true, namedPasses, namedFails, namedPasses, alone)
}

// aFixedBatch is a batch whose first gate starts a fixer that ends well, TestSlow
// failing alone on the batch, and whose batch it left then answers passes.
func aFixedBatch(t *testing.T, passes []bool, alone func() (application.NamedRun, error)) aBatchSlowUnderLoad {
	t.Helper()
	a := aBatchThatFailsUnderLoad(t, passes, false, namedPasses, namedFails, namedPasses, alone)
	a.theFixerEndsWell()
	return a
}

func (a aBatchSlowUnderLoad) notesNameTheRunAgain(t *testing.T) {
	t.Helper()
	for _, want := range []string{slowTest, "at load 12.8 of 8 cores", "at load 2.0 of 8 cores", "passed alone on the batch", "the failure was the host's load"} {
		if !strings.Contains(a.notes(), want) {
			t.Errorf("expected a note naming %q, got:\n%s", want, a.notes())
		}
	}
}

func TestARemadeBatchRedUnderLoadIsRunAloneBeforeTheFixer(t *testing.T) {
	a := aRemadeBatch(t, []bool{false, false, true}, namedPasses)
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the batch landed, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.3" || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Errorf("expected mw-e.2 alone left out, got %s, set aside %+v", got, r.SetAside)
	}
	if got := a.runner.Started(); len(got) != 0 {
		t.Errorf("expected no fixer started, got %v", got)
	}
	if a.gate.runs != 3 {
		t.Errorf("expected the gate run three times, got %d", a.gate.runs)
	}
	a.notesNameTheRunAgain(t)
	// The run alone is made in the worktree the batch was made again in.
	remade := a.landing().pushIn[0]
	if len(a.named.dirs) != 4 || remade == batchDir || a.named.dirs[3] != remade {
		t.Errorf("expected the last run alone in %s, the worktree of the batch made again, got %v", remade, a.named.dirs)
	}
}

func TestABatchGateAfterTheFixerRedUnderLoadIsRunAlone(t *testing.T) {
	a := aFixedBatch(t, []bool{false, false, true}, namedPasses)
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the fixed batch landed, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	if len(a.runner.Started()) != 1 || a.gate.runs != 3 {
		t.Errorf("expected one fixer and three gate runs, got %v and %d", a.runner.Started(), a.gate.runs)
	}
	if m := r.Metric(time.Now()); m.Suspect != "" {
		t.Errorf("expected no suspect left, got %+v", m)
	}
	a.notesNameTheRunAgain(t)
	if len(a.named.dirs) != 4 || a.named.dirs[3] != batchDir {
		t.Errorf("expected the last run alone on the batch, got %v", a.named.dirs)
	}
	if !strings.Contains(r.String(), "the last after the fixer") {
		t.Errorf("expected the last run said to be after the fixer, got:\n%s", r.String())
	}
}

func TestARemadeBatchTestThatFailsAloneStartsTheFixerAsBefore(t *testing.T) {
	a := aRemadeBatch(t, []bool{false}, namedFails)
	a.run(t)

	if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 2 {
		t.Fatalf("expected one fixer started after two gate runs, got %v, held %q", *a.atFixerIn, a.report.Held)
	}
	if a.report.Landed || a.gate.runs != 2 {
		t.Errorf("expected the batch held with no run again, got landed %v, %d runs", a.report.Landed, a.gate.runs)
	}
}

func TestAFixedBatchTestThatFailsAloneHoldsTheBatchAsBefore(t *testing.T) {
	a := aFixedBatch(t, []bool{false}, namedFails)
	a.run(t)

	if a.report.Landed || !strings.Contains(a.report.Held, "failed, after its fixer") {
		t.Fatalf("expected the fixed batch held, got landed %v, held %q", a.report.Landed, a.report.Held)
	}
	if a.gate.runs != 2 || len(a.named.dirs) != 4 {
		t.Errorf("expected two gate runs and no run again, got %d and %v", a.gate.runs, a.named.dirs)
	}
}

func TestARemadeBatchGateThatFailsAgainGoesOnFromTheSecondRunsTests(t *testing.T) {
	a := aRemadeBatch(t, []bool{false}, namedPasses)
	a.gate.outputs = []string{slowUnderLoad, slowUnderLoad, otherFails}
	a.run(t)

	if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 3 {
		t.Fatalf("expected one fixer started after three gate runs, got %v, held %q", *a.atFixerIn, a.report.Held)
	}
	if a.gate.runs != 3 || len(a.named.dirs) != 4 {
		t.Errorf("expected no third run on the remade batch, got %d runs, %v", a.gate.runs, a.named.dirs)
	}
	if f := a.report.Fixer; f == nil || !strings.Contains(f.Gate.Output, "TestOther") {
		t.Errorf("expected the fixer given the second run's tests, got %+v", a.report.Fixer)
	}
}

func TestAFixedBatchGateThatFailsAgainIsHeldOnTheSecondRunsTests(t *testing.T) {
	a := aFixedBatch(t, []bool{false}, namedPasses)
	a.gate.outputs = []string{slowUnderLoad, slowUnderLoad, otherFails}
	a.run(t)

	r := a.report
	if r.Landed || !strings.Contains(r.Held, slowTest+" passed alone on the batch") {
		t.Fatalf("expected the fixed batch held, saying TestSlow passed alone, got landed %v, held %q", r.Landed, r.Held)
	}
	if a.gate.runs != 3 || len(a.named.dirs) != 4 {
		t.Errorf("expected no third run on the fixed batch, got %d runs, %v", a.gate.runs, a.named.dirs)
	}
	if !strings.Contains(r.Gate.Output, "TestOther") {
		t.Errorf("expected the second run's tests kept, got %q", r.Gate.Output)
	}
}

// A later gate run again that reaches no verdict leaves the batch red for the
// gates that were: only the run it could not judge is the host's.
func TestARemadeBatchGateThatCannotBeRunAgainKeepsTheFirstRed(t *testing.T) {
	var a aBatchSlowUnderLoad
	alone := func() (application.NamedRun, error) {
		a.gate.load, a.gate.stuck = 12.8, true
		return namedPasses()
	}
	a = aRemadeBatch(t, []bool{false}, alone)
	a.run(t)

	r := a.report
	if r.Landed || a.gate.runs != 2 || len(a.runner.Started()) != 0 {
		t.Fatalf("expected the batch held, no run again and no fixer, got landed %v, %d runs", r.Landed, a.gate.runs)
	}
	if m := r.Metric(time.Now()); !m.Red {
		t.Errorf("expected the line red for the first batch's gate, got %+v", m)
	}
}

// A batch every branch of which conflicted is made by its fixer: its one gate is
// the gate after the fixer too.
func TestAGateOfABatchTheFixerMadeRedUnderLoadIsRunAlone(t *testing.T) {
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, false, namedPasses, namedPasses)
	for _, s := range a.report.Queue {
		a.landing().conflicts[s.Branch] = true
	}
	a.theFixerEndsWell()
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the fixed batch landed, got landed %v, held %q, notes %s", r.Landed, r.Held, a.notes())
	}
	if len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 0 || a.gate.runs != 2 {
		t.Errorf("expected a fixer before any run and two gate runs, got %v and %d", *a.atFixerIn, a.gate.runs)
	}
	a.notesNameTheRunAgain(t)
}

// mw-gq6.2260: the failing tests that passed alone on the batch were still read
// for the batch's suspect, so a story could be left out for a test just shown to
// pass, or two stories' test files could leave no suspect at all.

const (
	// twoStoriesRed fails a test of mw-e.1's test file and one of mw-e.2's.
	twoStoriesRed = "--- FAIL: TestOne (280.00s)\n    one_test.go:9: Hook timed out in 280000ms\n" +
		"--- FAIL: TestTwo (1.00s)\n    two_test.go:9: expected 3, got 4\nFAIL\n"
	twoAlone = "--- FAIL: TestTwo (1.00s)\n    two_test.go:9: expected 3, got 4\nFAIL\n"
	// oneOwnedRed fails mw-e.1's test and one whose lines name no test file.
	oneOwnedRed = "--- FAIL: TestOne (280.00s)\n    one_test.go:9: Hook timed out in 280000ms\n" +
		"--- FAIL: TestTwo (1.00s)\n    helper.go:3: no\nFAIL\n"
)

// aBatchOfTwoRedStories is a batch whose first gate prints red, main passing the
// failing tests and the run on the batch answering alone.
func aBatchOfTwoRedStories(t *testing.T, red string, alone func() (application.NamedRun, error)) aBatchSlowUnderLoad {
	t.Helper()
	a := aBatchThatFailsUnderLoad(t, []bool{false, true}, true, namedPasses, alone)
	a.gate.outputs = []string{red}
	a.land.Next.Changes = redBranchFiles{
		"origin/mw/mw-e.1": {"pkg/one_test.go"},
		"origin/mw/mw-e.2": {"pkg/two_test.go"},
		"origin/mw/mw-e.3": {"pkg/other.go"},
	}
	return a
}

func namedFailsWith(output string) func() (application.NamedRun, error) {
	return func() (application.NamedRun, error) {
		return application.NamedRun{Ran: true, Checked: application.Checked{Command: "make test", Output: output}}, nil
	}
}

func TestABatchOwnerIsNotTakenFromATestThatPassesAlone(t *testing.T) {
	a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(twoAlone))
	a.run(t)

	r := a.report
	if !r.Landed || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Fatalf("expected mw-e.2 left out and the rest landed, got landed %v, set aside %+v, held %q, notes %s", r.Landed, r.SetAside, r.Held, a.notes())
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.3" {
		t.Errorf("expected mw-e.1 and mw-e.3 landed, got %s", got)
	}
	if got := a.runner.Started(); len(got) != 0 {
		t.Errorf("expected no fixer started, got %v", got)
	}
	if got := strings.Count(a.notes(), "TestOne passed alone on the batch"); got != 1 {
		t.Errorf("expected the notes to say once that TestOne passed alone on the batch, got %d times:\n%s", got, a.notes())
	}
}

// Every failing test with an owner passed alone, and the rest name no file: there
// is no suspect, and the batch goes to its fixer as one with no owner does.
func TestABatchWhoseOwnedTestsAllPassedAloneHasNoSuspect(t *testing.T) {
	a := aBatchOfTwoRedStories(t, oneOwnedRed, namedFailsWith("--- FAIL: TestTwo (1.00s)\n    helper.go:3: no\nFAIL\n"))
	a.run(t)

	r := a.report
	if len(r.SetAside) != 0 || len(*a.atFixerIn) != 1 || (*a.atFixerIn)[0] != 1 {
		t.Fatalf("expected none left out and one fixer after one gate run, got %+v and %v, held %q", r.SetAside, *a.atFixerIn, r.Held)
	}
	if m := r.Metric(time.Now()); m.Suspect != "" {
		t.Errorf("expected no suspect, got %+v", m)
	}
}

// With no run alone made, every failing test is read: two stories' test files are
// no one story's.
func TestABatchWithNoRunAloneReadsEveryFailingTest(t *testing.T) {
	cut := func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}
	a := aBatchOfTwoRedStories(t, twoStoriesRed, cut)
	a.run(t)

	if len(a.report.SetAside) != 0 || len(*a.atFixerIn) != 1 {
		t.Fatalf("expected none left out and the fixer started, got %+v and %v", a.report.SetAside, *a.atFixerIn)
	}
	if strings.Contains(a.notes(), "passed alone on the batch") {
		t.Errorf("expected nothing said to have passed alone, got:\n%s", a.notes())
	}
}

// A run on the batch cut short says nothing of the tests it does not name, nor
// does one that names a test's file in another way.
func TestABatchRunAloneCutShortShowsNoTestToPass(t *testing.T) {
	for name, alone := range map[string]string{
		"build failed": twoAlone + "FAIL\texample.com/app/one [build failed]\n",
		"panic":        twoAlone + "panic: test timed out after 10m0s\n",
		"did not run":  twoAlone + "  1 did not run\n",
	} {
		t.Run(name, func(t *testing.T) {
			a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(alone))
			a.run(t)

			if len(a.report.SetAside) != 0 || len(*a.atFixerIn) != 1 {
				t.Fatalf("expected none left out and the fixer started, got %+v and %v", a.report.SetAside, *a.atFixerIn)
			}
		})
	}
}

// mw-gq6.2273: the gate on what a fixer merged after the batch's push was judged
// from one red run, so a test only slow under load threw the fixer's merges away.

// aBatchFixedAfterPush is the second batch of a queue whose mw-e.2 conflicts
// beside its mates, so that the batch lands the others and then gives mw-e.2 to
// its fixer, which merges it. The first batch's gate passes, as does the green
// part's here; after then answers the gates on what the fixer merged.
func aBatchFixedAfterPush(t *testing.T, after []bool, alone func() (application.NamedRun, error)) aBatchSlowUnderLoad {
	t.Helper()
	a := aBatchThatFailsUnderLoad(t, append([]bool{true, true}, after...), false, namedPasses, alone)
	landing := a.aSetAsideBatch.landing
	landing.conflicts["origin/mw/mw-e.2"] = true
	landing.onlyBesideMates("mw-e.2")
	a.land.Next.Landing = aLandingWhoseFixerMerges{landing, "mw-e.2"}
	a.run(t)
	a.aSetAsideBatch = aLaterBatch(a.aSetAsideBatch, 596)
	a.land.Next.Vault.(*fakeVault).written["batch-millwright-596/"+application.ResultFileName] = fixerEndedWell
	return a
}

func TestAFixAfterPushGateRedUnderLoadIsRunAlone(t *testing.T) {
	a := aBatchFixedAfterPush(t, []bool{false, true}, namedPasses)
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" || len(r.SetAside) != 0 {
		t.Fatalf("expected the fixer's story landed, got landed %v, held %q, set aside %+v, notes %s", r.Landed, r.Held, r.SetAside, a.notes())
	}
	// One push by the first batch, then the green part's and the fixer's.
	if got := a.aSetAsideBatch.landing.pushed; got != 3 {
		t.Errorf("expected the fixer's story pushed (3 pushes), got %d, notes %s", got, a.notes())
	}
	if a.gate.runs != 4 {
		t.Errorf("expected the gate after the push run twice, got %d runs in all", a.gate.runs)
	}
	if !r.Gate.Passed || !r.RedAt.IsZero() || r.MainLabels != "" || r.MainNotChecked != "" {
		t.Errorf("expected nothing red said of the landed batch, got gate %+v, red at %v, main labels %q, unchecked %q", r.Gate, r.RedAt, r.MainLabels, r.MainNotChecked)
	}
	a.notesNameTheRunAgain(t)
}

func TestAFixAfterPushGateRedStillSetsTheStoriesAside(t *testing.T) {
	for name, c := range map[string]struct {
		after []bool
		alone func() (application.NamedRun, error)
		runs  int
	}{
		"fails alone on the tree": {after: []bool{false}, alone: namedFails, runs: 3},
		"red when run again":      {after: []bool{false}, alone: namedPasses, runs: 4},
	} {
		t.Run(name, func(t *testing.T) {
			a := aBatchFixedAfterPush(t, c.after, c.alone)
			a.run(t)

			r := a.report
			if !r.Landed || r.Held != "" || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
				t.Fatalf("expected the green part to stand and mw-e.2 set aside, got landed %v, held %q, set aside %+v", r.Landed, r.Held, r.SetAside)
			}
			if got := a.aSetAsideBatch.landing.pushed; got != 2 || a.gate.runs != c.runs {
				t.Errorf("expected no push of the fixer's work and %d gate runs, got %d pushes, %d runs", c.runs, got, a.gate.runs)
			}
			if !r.Tested || !r.Gate.Passed || !r.RedAt.IsZero() || r.GateLog == "" || strings.Contains(r.GateLog, slowTest) {
				t.Errorf("expected the green part's gate, got tested %v, gate %+v, log %q, red at %v", r.Tested, r.Gate, r.GateLog, r.RedAt)
			}
			if r.MainLabels != "" || r.MainNotChecked != "" {
				t.Errorf("expected nothing said of main on the green part, got %q, %q", r.MainLabels, r.MainNotChecked)
			}
			want := "the tests on what its fixer merged failed: `make test`; what the batch landed at"
			if !strings.Contains(a.notes(), want) {
				t.Errorf("expected a note saying %q, got:\n%s", want, a.notes())
			}
		})
	}
}

// mw-gq6.2273: a second run on main alone wrote over the first's log.
func TestASecondMainAloneLogOfABatchKeepsTheFirst(t *testing.T) {
	const first, second = "the first build broke\n", "the second build broke\n"
	a := aBatchThatFailsUnderLoad(t, []bool{false}, true, namedFailsWith(first), namedFailsWith(second))
	records := &batchFilesKept{put: map[string]string{}}
	a.land.Records = records
	a.run(t)

	if a.gate.runs != 2 || len(a.named.dirs) != 2 {
		t.Fatalf("expected two gates each with a run on main alone, got %d runs, %v, notes %s", a.gate.runs, a.named.dirs, a.notes())
	}
	var file string
	for _, path := range a.report.Records {
		if strings.HasSuffix(path, "/"+application.MainAloneLogFileName) {
			file = path
		}
	}
	kept := records.put[file]
	for _, want := range []string{first, second, "run 2 of the gate on the batch"} {
		if !strings.Contains(kept, want) {
			t.Errorf("expected %q in %s, the file the records name, got %q", want, file, kept)
		}
	}
}
