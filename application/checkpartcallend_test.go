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

// mw-gq6.2271: `mw check mw-ev7oyy.114 --part 8` was cut off by the Bash tool's
// ten minutes seven times with nothing said, while other rigs' tests held every
// test-runner slot of the host: the wait for a slot had no bound.

// otherRun is who holds the host's one test-runner slot in these tests.
const otherRun = "tests of millwright for mw-other"

// slottedPartRig is a host of one test-runner slot and a story whose part is a
// real shell line run by rig.Checks, which takes that slot around it. ran counts
// the runs by the lines the command wrote.
type slottedPartRig struct {
	clock   *listingClock
	runs    *rig.TestRuns
	records *mapRecords
	out     *strings.Builder
	rigDir  string
	check   application.Check
}

// aSlottedPart is that host, with the part's command command followed by nothing:
// each run adds a line to the file ran in the worktree first. The clock stops at
// the call's own wait: a wait with no end of its own is cut off there, as the
// Bash tool cuts the call off, and a bounded one ends.
func aSlottedPart(t *testing.T, command string) *slottedPartRig {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(application.WorktreeDir(rigDir, "mw-x.1"), 0o755); err != nil {
		t.Fatal(err)
	}
	clock := newListingClock(application.CheckPartSlotWait)
	runs := rig.NewTestRuns(t.TempDir(), 1, rig.WithTestRunsClock(clock.now, clock.sleep))
	checks := rig.NewChecks(rig.WithTestRuns(runs), rig.WithParts(map[string][]application.GatePart{
		"millwright": {{Name: "lint", Command: "echo ran >> ran; " + command}},
	}))
	s := &slottedPartRig{clock: clock, runs: runs, records: &mapRecords{}, out: &strings.Builder{}, rigDir: rigDir}
	s.check = application.Check{
		Tracker: tracker, Landing: &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: "abc1234abc1234abc1234abc1234abc1234abc12"},
		Checks: &scriptedChecks{passes: []bool{true}},
		Parts:  checks, Records: s.records, Part: 1,
		CallNow: clock.now, CallBegan: clock.start,
		CallBudget: application.CheckCallBudget, PartSlotWait: application.CheckPartSlotWait, KeepPlace: application.CheckKeepPlace,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir},
		Out:  s.out,
	}
	return s
}

// takeTheSlot is another story's run taking the host's one slot.
func (s *slottedPartRig) takeTheSlot(t *testing.T) (free func()) {
	t.Helper()
	release, err := s.runs.Take(context.Background(), otherRun)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

func (s *slottedPartRig) run() error {
	_, err := s.check.Run(context.Background(), "mw-x.1")
	return err
}

func (s *slottedPartRig) ranCount() int {
	text, _ := os.ReadFile(filepath.Join(application.WorktreeDir(s.rigDir, "mw-x.1"), "ran"))
	return strings.Count(string(text), "ran\n")
}

// expectHandedBack is what every hand-back on the slots must say and leave.
func (s *slottedPartRig) expectHandedBack(t *testing.T, err error, more ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected the part to be handed back\n%s", s.out.String())
	}
	line := err.Error()
	for _, want := range append([]string{"part 1 of 1 (lint)", otherRun, "nothing", "`mw check mw-x.1 --part 1`"}, more...) {
		if !strings.Contains(line, want) {
			t.Errorf("expected the last line to say %q, got %q", want, line)
		}
	}
	if strings.Contains(line, "\n") {
		t.Errorf("expected one last line, got %q", line)
	}
	if passed := s.clock.passed(); passed > application.CheckPartSlotWait {
		t.Errorf("expected the call's wait to end after %s, it ended %s after it began", application.CheckPartSlotWait, passed)
	}
	if record, rerr := s.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1)); rerr == nil {
		t.Errorf("expected no record of the part, neither running nor a result, got %q", record)
	}
}

func TestCheckPartHandsBackWhenNoTestRunnerSlotComesInsideItsCall(t *testing.T) {
	s := aSlottedPart(t, "true")
	s.takeTheSlot(t)

	err := s.run()

	s.expectHandedBack(t, err, "did not start")
	if got := s.ranCount(); got != 0 {
		t.Errorf("expected the part not to run, it ran %d time(s)", got)
	}

	// Handed back again in the same attempt, it is the one wait it is.
	s.check.CallBegan = s.clock.now()
	s.clock.start = s.clock.now()
	s.expectHandedBack(t, s.run(), "counted once for this attempt", "not a failure of the part")
}

// slotTakingLoad is a host far over its cores when a part has just failed, which
// calms afterwards; another story's run takes the slot as that failure is read.
type slotTakingLoad struct {
	reads int
	take  func()
}

func (l *slotTakingLoad) Load(context.Context) (application.LoadReading, error) {
	l.reads++
	switch l.reads {
	case 1:
		return calm(), nil
	case 2:
		l.take()
		return farOver(), nil
	}
	return calm(), nil
}

func TestAPartRunAgainAfterABusyFailureHandsBackWhenNoTestRunnerSlotComesInsideItsCall(t *testing.T) {
	s := aSlottedPart(t, "exit 1")
	load := &slotTakingLoad{take: func() { s.takeTheSlot(t) }}
	s.check.Load = load
	s.check.LoadPoll = 30 * time.Second
	s.check.LoadWait = s.clock.sleep

	err := s.run()

	s.expectHandedBack(t, err, "failed once while laptop was busy", "the first failure is not counted")
	if got := s.ranCount(); got != 1 {
		t.Errorf("expected the part run once and not again, it ran %d time(s)", got)
	}
}

// A wait for a test-runner slot is no part of how long the part took, in the call
// or in the process a call started for the part.
func TestAPartThatWaitedForATestRunnerSlotKeepsADurationWithoutTheWait(t *testing.T) {
	for _, worker := range []bool{false, true} {
		name := map[bool]string{false: "in the call", true: "in a worker"}[worker]
		t.Run(name, func(t *testing.T) {
			s := aSlottedPart(t, "true")
			free := s.takeTheSlot(t)
			s.clock.polls = func(passed time.Duration) {
				if passed >= 3*time.Minute {
					free()
				}
			}
			if worker {
				s.check.PartWorker, s.check.CallBudget, s.check.KeepPlace = true, 0, 0
			}

			if err := s.run(); err != nil {
				t.Fatalf("expected the part to pass once the slot was free, got %v\n%s", err, s.out.String())
			}

			if s.clock.passed() < 3*time.Minute || s.ranCount() != 1 {
				t.Fatalf("expected the part run once after 3m of waiting, ran %d time(s) after %s", s.ranCount(), s.clock.passed())
			}
			text, err := s.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartTimeFileName(1, 1))
			if err != nil {
				t.Fatalf("expected the part's time kept: %v", err)
			}
			if !strings.Contains(text, "seconds 0\n") {
				t.Errorf("expected a time without the 3m wait, got %q", text)
			}
			if !strings.Contains(s.out.String(), otherRun) {
				t.Errorf("expected the wait to say whom it waited for, got %q", s.out.String())
			}
		})
	}
}

// A part the wait for a slot left no room for in its call is not started.
func TestAPartThatTheTestRunnerSlotWaitLeftNoRoomForInItsCallIsNotStartedAndSaysSo(t *testing.T) {
	s := aSlottedPart(t, "true")
	free := s.takeTheSlot(t)
	s.clock.polls = func(passed time.Duration) {
		if passed >= 6*time.Minute {
			free()
		}
	}
	s.check.PartExpected = func(context.Context, string, int) time.Duration { return 4 * time.Minute }

	err := s.run()

	if err == nil {
		t.Fatalf("expected the part not to start with 3m left of its call and 4m needed\n%s", s.out.String())
	}
	for _, want := range []string{"did not start", "needs about 4m", "test-runner slot", "`mw check mw-x.1 --part 1`"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err)
		}
	}
	if got := s.ranCount(); got != 0 {
		t.Errorf("expected nothing to run, ran %d time(s)", got)
	}
}
