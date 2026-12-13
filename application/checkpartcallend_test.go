package application_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-2k3zxmt: `mw check mw-u2w5klk.230 --part 1` on lampas was cut off by the Bash
// tool's ten minutes twice, with no last line. The story changed only data files,
// so its one part was the data scope's, whose command then took the merge slot (it
// held a $( ), before mw-gq6.2002) and took about 23 minutes. A batch landing held
// the slot for most of the call; when it let go, the call ran the part itself.

// slotTakingDataCommand is a data scope's command that takes the merge slot: its
// last step is no tool known to keep to the worktree.
const slotTakingDataCommand = "npm ci --no-audit --no-fund && npm run lxx:check"

// longDataRig is a rig with a data scope whose command takes as long, by the
// test's clock, as the test says: a run stays until the clock has passed that
// much since it began, or the test lets it go.
type longDataRig struct {
	clock   *skewedClock
	takes   time.Duration
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	ran     int
}

func (d *longDataRig) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "npm run lint"}}
}

func (d *longDataRig) DataScope(string) (application.DataScope, bool) {
	return application.DataScope{Paths: []string{"data/lxx/**"}, Command: slotTakingDataCommand}, true
}

func (d *longDataRig) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	d.mu.Lock()
	d.ran++
	d.mu.Unlock()
	from := d.clock.Now()
	d.started <- struct{}{}
	for d.clock.Now().Sub(from) < d.takes {
		select {
		case <-d.release:
			return application.Checked{Command: command, Passed: true, Output: "let go by the test"}, nil
		case <-time.After(time.Millisecond):
		}
	}
	return application.Checked{Command: command, Passed: true, Output: "the data check said this"}, nil
}

func (d *longDataRig) letGo() { d.once.Do(func() { close(d.release) }) }

func (d *longDataRig) ranCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ran
}

// A --part call of a data-scope story whose part takes the merge slot ends with one
// last line inside the ten minutes a Bash call is given, whatever the part takes:
// here a landing holds the slot for eight minutes of the call and the part then
// takes 23. mw keeps no figure for a data scope's part, so nothing says it ends
// inside a call, and it is run by a process of its own that takes the slot itself;
// the call ends 'still running', and the same command run again reads the pass.
// The figure of the rig's own part 1 (30 seconds here) is not the data part's: it
// is neither said as its usual time nor what its silence is judged by.
func TestADataScopePartThatTakesTheSlotEndsItsCallInsideTenMinutes(t *testing.T) {
	if !application.PartNeedsSlot(application.GatePart{Command: slotTakingDataCommand}) {
		t.Fatalf("expected %q to take the merge slot", slotTakingDataCommand)
	}
	clock := &skewedClock{}
	gate := &longDataRig{clock: clock, takes: 23 * time.Minute, started: make(chan struct{}, 8), release: make(chan struct{})}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	records := &logRecords{dir: t.TempDir()}
	starter := &workerStarter{}
	told := &lockedBuffer{}
	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	// build is the Check as cmd/mw makes it: a foreground --part call kept to the
	// call's 540 seconds, or the process such a call starts, kept to none.
	build := func(worker bool, began time.Time, out *lockedBuffer) application.Check {
		k := application.Check{
			Tracker: tracker, Landing: &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip},
			Checks: &scriptedChecks{passes: []bool{true}}, Changes: dataFilesChanged{"data/lxx/choices/eze-10.tsv"},
			Slot: slots, Parts: gate, Records: records, Logs: records, Part: 1,
			PartExpected: func(context.Context, string, int) time.Duration { return 30 * time.Second },
			CallNow:      clock.Now, PartPoll: 5 * time.Millisecond,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": rigDir},
			Out:  writerOf(out),
		}
		if worker {
			k.PartWorker, k.PartSlotWait = true, 40*time.Minute
			return k
		}
		k.PartStarter, k.CallBegan = starter, began
		k.CallBudget, k.PartSlotWait, k.KeepPlace = application.CheckCallBudget, application.CheckPartSlotWait, application.CheckKeepPlace
		return k
	}
	starter.run = func() {
		said := &lockedBuffer{}
		_, _ = build(true, time.Time{}, said).Run(context.Background(), "mw-x.1")
		_, _ = records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartOutFileName(1, 1), said.String())
	}
	t.Cleanup(func() {
		gate.letGo()
		_ = starter.Kill(0)
	})

	began := clock.Now()
	type ending struct {
		err   error
		after time.Duration
	}
	done := make(chan ending, 1)
	go func() {
		_, err := build(false, began, told).Run(context.Background(), "mw-x.1")
		done <- ending{err: err, after: clock.Now().Sub(began)}
	}()

	// The landing holds the slot for eight minutes of the call, then lets go.
	for waited := time.Now(); !strings.Contains(told.String(), "takes the merge slot of millwright"); {
		if time.Since(waited) > hangGuard {
			t.Fatalf("expected the call to say its part takes the slot before any wait, got %q", told.String())
		}
		time.Sleep(time.Millisecond)
	}
	clock.jump(8 * time.Minute)
	landing.Release(context.Background())
	select {
	case <-gate.started:
	case <-time.After(hangGuard):
		t.Fatal("expected the part to start once the slot was free")
	}
	if starter.startedCount() == 0 {
		// The call runs the part itself: it ends when the part does.
		clock.jump(30 * time.Minute)
		select {
		case end := <-done:
			t.Fatalf("expected the call to end with one last line inside 10 minutes; it ran the part itself and ended %s after it began, which the Bash tool cuts off at 10m with nothing said (err %v)\n%s",
				end.after.Round(time.Second), end.err, told.String())
		case <-time.After(hangGuard):
			t.Fatal("expected the call to end; it ran the part itself and never did")
		}
	}

	// Nine and a half minutes into the call: past its 540 seconds, inside the ten minutes.
	clock.jump(90 * time.Second)
	var end ending
	select {
	case end = <-done:
	case <-time.After(hangGuard):
		t.Fatal("expected the call to end once its 540 seconds were spent")
	}
	if end.after >= 10*time.Minute {
		t.Errorf("expected the call to end inside 10 minutes, it ended %s after it began", end.after.Round(time.Second))
	}
	if end.err == nil {
		t.Fatalf("expected a call that ended before the part did to say so, not to pass\n%s", told.String())
	}
	for _, want := range []string{"part 1 of 1 (data scope) is still running", "`mw check mw-x.1 --part 1`"} {
		if !strings.Contains(end.err.Error(), want) {
			t.Errorf("expected the last line to say %q, got %q", want, end.err.Error())
		}
	}
	if strings.Contains(end.err.Error(), "\n") {
		t.Errorf("expected one last line, got %q", end.err.Error())
	}
	if strings.Contains(end.err.Error(), "usually") {
		t.Errorf("expected no usual time said of a data scope's part, which mw keeps none for, got %q", end.err.Error())
	}
	if starter.startedCount() != 1 || !starter.lastTookSlot() {
		t.Errorf("expected the part handed to one process of its own that takes the slot itself, %d started", starter.startedCount())
	}
	if starter.killedCount() != 0 {
		t.Errorf("expected the part not to be killed as hung by the rig's own part's figure, it was killed %d time(s)", starter.killedCount())
	}

	// The part ends, and the same command run again reads its pass and runs nothing.
	clock.jump(23 * time.Minute)
	for waited := time.Now(); starter.Alive(0); {
		if time.Since(waited) > hangGuard {
			t.Fatal("expected the part's process to end once the part's 23 minutes had passed")
		}
		time.Sleep(time.Millisecond)
	}
	again := &lockedBuffer{}
	if _, err := build(false, clock.Now(), again).Run(context.Background(), "mw-x.1"); err != nil {
		t.Fatalf("expected the same command run again to read the part's pass, got %v\n%s", err, again.String())
	}
	if !strings.Contains(again.String(), "part 1 of 1 (data scope) passed") {
		t.Errorf("expected the part's own words once it was done, got %q", again.String())
	}
	if gate.ranCount() != 1 || starter.startedCount() != 1 {
		t.Errorf("expected the part run once by one process, ran %d time(s) in %d process(es)", gate.ranCount(), starter.startedCount())
	}
}
