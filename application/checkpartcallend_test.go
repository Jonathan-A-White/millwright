package application_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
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

// mw-gq6.2303: a red part of a split gate was judged from one run unless the host
// was at twice its cores or more, so a test that is only slow at a load between
// the cores and twice them failed the part.

// aloneNamed is the rig's named-tests line: it answers each run of tests by name
// with passes, and keeps what it was asked.
type aloneNamed struct {
	passes bool
	ran    [][]string
	dirs   []string
}

func (a *aloneNamed) RunNamed(_ context.Context, _, dir string, tests []string) (application.NamedRun, error) {
	a.ran, a.dirs = append(a.ran, tests), append(a.dirs, dir)
	run := application.NamedRun{Ran: true, Checked: application.Checked{Command: "go test -run", Passed: a.passes, Output: "ok"}}
	if !a.passes {
		run.Output = "--- FAIL: " + tests[0] + " (0.00s)\n"
	}
	return run, nil
}

// scriptedPart is a rig of one part whose runs come to passes in turn, the last
// again after. A failed one prints failure; each takes takes by the call's clock.
type scriptedPart struct {
	passes  []bool
	failure string
	takes   time.Duration
	clock   *time.Time
	ran     int
}

func (p *scriptedPart) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "npm run lint"}}
}

func (p *scriptedPart) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	passed := p.passes[min(p.ran, len(p.passes)-1)]
	p.ran++
	*p.clock = p.clock.Add(p.takes)
	run := application.Checked{Command: command, Passed: passed, Output: "ok"}
	if !passed {
		run.Output = p.failure
	}
	return run, nil
}

// failureOfT is the output of a part in which the one test T failed.
const failureOfT = "--- FAIL: T (30.00s)\nFAIL\n"

// redPartRig is mw check --part 1 on a host whose load reads calm before the
// part, between its cores and twice them when the part has failed, and calm
// after, with a clock that the waits and the part's runs move.
type redPartRig struct {
	part    *scriptedPart
	named   *aloneNamed
	records *mapRecords
	said    *strings.Builder
	check   func() error
	// worker says the check is the part's own process, which no call cuts off.
	worker bool
}

func aRedPart(t *testing.T, passes []bool, namedPasses bool, readings []application.LoadReading) *redPartRig {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(application.WorktreeDir(rigDir, "mw-x.1"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r := &redPartRig{
		part:    &scriptedPart{passes: passes, failure: failureOfT, clock: &now},
		named:   &aloneNamed{passes: namedPasses},
		records: &mapRecords{},
		said:    &strings.Builder{},
	}
	load := &apptest.FakeHostLoad{Readings: readings}
	r.check = func() error {
		_, err := application.Check{
			Tracker: tracker, Landing: &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: "abc1234abc1234abc1234abc1234abc1234abc12"},
			Checks: &scriptedChecks{passes: []bool{true}}, NamedChecks: r.named,
			Parts: r.part, Records: r.records, Part: 1,
			Load: load, LoadPoll: 30 * time.Second,
			LoadWait:     func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil },
			CallNow:      func() time.Time { return now },
			PartSlotWait: application.CheckPartSlotWait, KeepPlace: application.CheckKeepPlace,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": rigDir},
			Out:  r.said, PartWorker: r.worker,
		}.Run(context.Background(), "mw-x.1")
		return err
	}
	return r
}

// underLoad is calm before the part, between the cores and twice them after it,
// then calm.
func underLoad() []application.LoadReading {
	return []application.LoadReading{calm(), {Load: 31, Cores: 20}, calm()}
}

func (r *redPartRig) record(t *testing.T) string {
	t.Helper()
	text, err := r.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1))
	if err != nil {
		return ""
	}
	return text
}

func expectInSaid(t *testing.T, said string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(said, want) {
			t.Errorf("expected the check to say %q, got:\n%s", want, said)
		}
	}
}

func TestACheckPartRedUnderLoadIsRunAlone(t *testing.T) {
	r := aRedPart(t, []bool{false, true}, true, underLoad())

	if err := r.check(); err != nil {
		t.Fatalf("expected the part to pass when run again, got %v\n%s", err, r.said.String())
	}

	if r.part.ran != 2 || len(r.named.ran) != 1 || strings.Join(r.named.ran[0], ",") != "T" {
		t.Errorf("expected the part run twice and T once alone, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	if len(r.named.dirs) == 1 && !strings.HasSuffix(r.named.dirs[0], "mw-x.1") {
		t.Errorf("expected T run alone in the story's worktree, ran in %q", r.named.dirs[0])
	}
	if record := r.record(t); !strings.Contains(record, "passed") {
		t.Errorf("expected the part recorded passed, got:\n%s", record)
	}
	expectInSaid(t, r.said.String(), "T failed", "passed alone on the story's tree", "load 31.0 of 20 cores", "load 3.0 of 20 cores", "part 1 of 1 (lint) passed")
}

// Most parts run in a process of their own, which reads no load before the part.
func TestACheckPartRedUnderLoadIsRunAloneInItsOwnProcessToo(t *testing.T) {
	r := aRedPart(t, []bool{false, true}, true, []application.LoadReading{{Load: 31, Cores: 20}, calm()})
	r.worker = true

	if err := r.check(); err != nil {
		t.Fatalf("expected the part to pass when run again, got %v\n%s", err, r.said.String())
	}

	if r.part.ran != 2 || len(r.named.ran) != 1 {
		t.Errorf("expected the part run twice and T once alone, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	expectInSaid(t, r.said.String(), "T failed", "passed alone on the story's tree", "load 31.0 of 20 cores", "load 3.0 of 20 cores")
}

func TestACheckPartWhoseTestFailsAloneTooStandsFailed(t *testing.T) {
	r := aRedPart(t, []bool{false, true}, false, underLoad())

	if err := r.check(); err == nil {
		t.Fatalf("expected the part to stay failed\n%s", r.said.String())
	}

	if r.part.ran != 1 || len(r.named.ran) != 1 {
		t.Errorf("expected the part run once and T once alone, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	if record := r.record(t); !strings.Contains(record, "failed") {
		t.Errorf("expected the part recorded failed, got:\n%s", record)
	}
	expectInSaid(t, r.said.String(), "T fails alone on the story's tree too")
}

func TestACheckPartRedAgainWhenRunAgainStandsFailed(t *testing.T) {
	r := aRedPart(t, []bool{false}, true, underLoad())

	if err := r.check(); err == nil {
		t.Fatalf("expected the part to fail\n%s", r.said.String())
	}

	if r.part.ran != 2 || len(r.named.ran) != 1 {
		t.Errorf("expected the part run twice and T once alone, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	if record := r.record(t); !strings.Contains(record, "failed") {
		t.Errorf("expected the part recorded failed, got:\n%s", record)
	}
	expectInSaid(t, r.said.String(), "T passed alone on the story's tree", "failed again when run again whole")
}

func TestACheckPartThatNamesNoFailingTestStandsFailed(t *testing.T) {
	r := aRedPart(t, []bool{false, true}, true, underLoad())
	r.part.failure = "exit status 1\n"

	if err := r.check(); err == nil {
		t.Fatalf("expected the part to fail\n%s", r.said.String())
	}

	if r.part.ran != 1 || len(r.named.ran) != 0 {
		t.Errorf("expected the part run once and nothing by name, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	expectInSaid(t, r.said.String(), "named no failing test, so none was run alone")
}

// The part takes 6 minutes of its 9, so it cannot be run again in the call: it is
// handed back and the failure is not counted. Its second red in the attempt
// counts at once.
func TestACheckPartWhoseRunAgainDoesNotFitTheCallIsHandedBackOnce(t *testing.T) {
	r := aRedPart(t, []bool{false}, true, underLoad())
	r.part.takes = 6 * time.Minute

	err := r.check()

	if err == nil {
		t.Fatalf("expected the part to be handed back\n%s", r.said.String())
	}
	expectInSaid(t, err.Error(), "did not start", "the first failure is not counted", "`mw check mw-x.1 --part 1`", "T passed alone")
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err)
	}
	if r.part.ran != 1 || r.record(t) != "" {
		t.Errorf("expected the part run once and no result kept, ran %d time(s), record %q", r.part.ran, r.record(t))
	}

	r.said.Reset()
	if err := r.check(); err == nil {
		t.Fatalf("expected the second red to count\n%s", r.said.String())
	}
	if r.part.ran != 2 || len(r.named.ran) != 1 {
		t.Errorf("expected the part run once more and nothing by name again, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	if record := r.record(t); !strings.Contains(record, "failed") {
		t.Errorf("expected the second failure recorded, got:\n%s", record)
	}
	expectInSaid(t, r.said.String(), "run alone once already in this attempt")
}

func TestACheckPartsSecondRedInAnAttemptCountsAtOnce(t *testing.T) {
	r := aRedPart(t, []bool{false}, false, underLoad())
	_ = r.check()
	r.said.Reset()

	if err := r.check(); err == nil {
		t.Fatalf("expected the second red to count\n%s", r.said.String())
	}

	if r.part.ran != 2 || len(r.named.ran) != 1 {
		t.Errorf("expected T run alone once in the attempt, ran the part %d time(s) and by name %v", r.part.ran, r.named.ran)
	}
	expectInSaid(t, r.said.String(), "run alone once already in this attempt")
}

// A host that stays busy for all that is left of the call leaves no room for the
// run alone: the part is handed back and the failure is not counted.
func TestACheckPartWhoseRunAloneDoesNotFitTheCallIsHandedBack(t *testing.T) {
	r := aRedPart(t, []bool{false}, true, []application.LoadReading{calm(), {Load: 31, Cores: 20}})

	err := r.check()

	if err == nil {
		t.Fatalf("expected the part to be handed back\n%s", r.said.String())
	}
	expectInSaid(t, err.Error(), "the run of T alone could not be made inside this call", "the first failure is not counted", "`mw check mw-x.1 --part 1`")
	if len(r.named.ran) != 0 || r.record(t) != "" {
		t.Errorf("expected nothing run by name and no result kept, ran %v, record %q", r.named.ran, r.record(t))
	}
}

// The run alone takes one of the host's test-runner slots, as every run of the
// part does (mw-gq6.2271): with none free inside the call the part is handed back.
func TestACheckPartsRunAloneWaitsForATestRunnerSlot(t *testing.T) {
	s := aSlottedPart(t, "echo '--- FAIL: T (1.00s)'; exit 1")
	named := &aloneNamed{passes: true}
	reads := 0
	s.check.NamedChecks = named
	s.check.Load = loadFunc(func() application.LoadReading {
		reads++
		if reads == 2 {
			s.takeTheSlot(t)
			return application.LoadReading{Load: 31, Cores: 20}
		}
		return calm()
	})
	s.check.LoadWait = s.clock.sleep

	err := s.run()

	s.expectHandedBack(t, err, "the run of T alone could not be made", "the first failure is not counted")
	if len(named.ran) != 0 || s.ranCount() != 1 {
		t.Errorf("expected nothing run by name and the part run once, ran %v and %d time(s)", named.ran, s.ranCount())
	}
}

// loadFunc is a host whose load is what the function says.
type loadFunc func() application.LoadReading

func (f loadFunc) Load(context.Context) (application.LoadReading, error) { return f(), nil }

// mw-gq6.2305: a whole mw check whose gate runs in the call took the merge slot
// and the gate lock, then waited for a test-runner slot with no bound: the call
// was cut off with nothing said while every other gate of the host waited on it.

// slottedWholeRig is slottedPartRig's host for a whole check: the rig's tests are
// a real shell line run by rig.Checks, which takes the host's one test-runner slot
// around it, and the check holds the rig's merge slot and the host's gate lock.
type slottedWholeRig struct {
	*slottedPartRig
	slots *rig.Slots
	gate  *hostlock.Gate
}

func aSlottedWhole(t *testing.T) *slottedWholeRig {
	t.Helper()
	s := &slottedWholeRig{
		slottedPartRig: aSlottedPart(t, "true"),
		slots:          rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond)),
		gate:           hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond)),
	}
	checks := rig.NewChecks(rig.WithTestRuns(s.runs), rig.WithCommands(map[string]string{"millwright": "echo ran >> ran"}))
	s.check.Part = 0
	s.check.Checks, s.check.Parts = checks, checks
	s.check.Slot, s.check.GateLock = s.slots, s.gate
	return s
}

func (s *slottedWholeRig) runWhole() (application.CheckReport, error) {
	return s.check.Run(context.Background(), "mw-x.1")
}

// expectLocksFree takes the merge slot alone and the gate lock, which a check that
// still held either would keep from being had.
func (s *slottedWholeRig) expectLocksFree(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
	defer cancel()
	slot, err := s.slots.Take(ctx, s.rigDir, "the next close-out")
	if err != nil {
		t.Fatalf("expected the merge slot free: %v", err)
	}
	slot.Release(ctx)
	turn, err := s.gate.Take(ctx, "the next gate", nil)
	if err != nil {
		t.Fatalf("expected the gate lock free: %v", err)
	}
	turn.Holding.Release(ctx)
}

// lastLine is the last line the check printed.
func (s *slottedPartRig) lastLine() string {
	lines := strings.Split(strings.TrimRight(s.out.String(), "\n"), "\n")
	return lines[len(lines)-1]
}

func TestCheckWholeHandsBackWhenNoTestRunnerSlotComesInsideItsCall(t *testing.T) {
	s := aSlottedWhole(t)
	s.takeTheSlot(t)

	report, err := s.runWhole()

	if err != nil {
		t.Fatalf("expected a hand-back, which counts nothing, got %v\n%s", err, s.out.String())
	}
	if passed := s.clock.passed(); passed > application.CheckPartSlotWait {
		t.Errorf("expected the call's wait to end after %s, it ended %s after it began", application.CheckPartSlotWait, passed)
	}
	for _, want := range []string{"  wait    the rig's gate did not start", otherRun, "nothing was run", "`mw check mw-x.1`"} {
		if !strings.Contains(s.lastLine(), want) {
			t.Errorf("expected the last line to say %q, got %q", want, s.lastLine())
		}
	}
	if len(report.Refusals) != 0 || report.Passed() || application.CheckedTip(s.out.String()) != "" {
		t.Errorf("expected nothing counted and no pass to trust, got passed %t, refusals %+v\n%s", report.Passed(), report.Refusals, s.out.String())
	}
	if got := s.ranCount(); got != 0 {
		t.Errorf("expected the tests not to run, ran %d time(s)", got)
	}
	s.expectLocksFree(t)

	// Handed back again in the same attempt, it is the one wait it is.
	s.check.CallBegan = s.clock.now()
	s.clock.start = s.clock.now()
	if _, err := s.runWhole(); err != nil {
		t.Fatalf("expected the second hand-back to count nothing either, got %v\n%s", err, s.out.String())
	}
	for _, want := range []string{"counted once for this attempt", "not a failure of the check", otherRun} {
		if !strings.Contains(s.lastLine(), want) {
			t.Errorf("expected the last line to say %q, got %q", want, s.lastLine())
		}
	}
}

func TestAWholeCheckRunsItsGateWhenATestRunnerSlotComesInTime(t *testing.T) {
	s := aSlottedWhole(t)
	free := s.takeTheSlot(t)
	s.clock.polls = func(passed time.Duration) {
		if passed >= 3*time.Minute {
			free()
		}
	}
	// 4 minutes and the quarter kept for a slow run: it ends inside the 6 that
	// are left of the call.
	s.check.GateExpected = func(context.Context, string) time.Duration { return 4 * time.Minute }

	report, err := s.runWhole()

	if err != nil || !report.Passed() {
		t.Fatalf("expected the check to pass once the slot was free, got %v\n%s", err, s.out.String())
	}
	if s.clock.passed() < 3*time.Minute || s.ranCount() != 1 {
		t.Errorf("expected the tests run once after 3m of waiting, ran %d time(s) after %s", s.ranCount(), s.clock.passed())
	}
	if !strings.Contains(s.out.String(), otherRun) {
		t.Errorf("expected the wait to say whom it waited for, got %q", s.out.String())
	}
	s.expectLocksFree(t)
}

// The wait is none of the time the gate is given: a gate that the wait left no
// room for in its call is not started.
func TestAWholeCheckWhoseSlotWaitLeftNoRoomForItsGateDoesNotStartIt(t *testing.T) {
	s := aSlottedWhole(t)
	free := s.takeTheSlot(t)
	s.clock.polls = func(passed time.Duration) {
		if passed >= 6*time.Minute {
			free()
		}
	}
	s.check.GateExpected = func(context.Context, string) time.Duration { return 4 * time.Minute }

	report, err := s.runWhole()

	if err != nil || report.Passed() {
		t.Fatalf("expected a hand-back, got %v\n%s", err, s.out.String())
	}
	for _, want := range []string{"needs about 4m", "test-runner slot", "nothing was run", "`mw check mw-x.1`"} {
		if !strings.Contains(s.lastLine(), want) {
			t.Errorf("expected the last line to say %q, got %q", want, s.lastLine())
		}
	}
	if got := s.ranCount(); got != 0 {
		t.Errorf("expected nothing to run, ran %d time(s)", got)
	}
	s.expectLocksFree(t)
}

// A check started with --background, and the process a check starts for a long
// gate, are kept to no call: they wait for the slot as long as it takes.
func TestAWholeCheckKeptToNoCallWaitsForATestRunnerSlot(t *testing.T) {
	for _, name := range []string{"--background", "gate worker"} {
		t.Run(name, func(t *testing.T) {
			s := aSlottedWhole(t)
			free := s.takeTheSlot(t)
			s.clock.polls = func(passed time.Duration) {
				if passed >= 20*time.Minute {
					free()
				}
			}
			s.check.CallBudget, s.check.KeepPlace = 0, 0
			s.check.GateWorker = name == "gate worker"

			report, err := s.runWhole()

			if err != nil || !report.Passed() {
				t.Fatalf("expected the check to wait and pass, got %v\n%s", err, s.out.String())
			}
			if s.clock.passed() < 20*time.Minute || s.ranCount() != 1 {
				t.Errorf("expected the tests run once after 20m of waiting, ran %d time(s) after %s", s.ranCount(), s.clock.passed())
			}
		})
	}
}

// mw-gq6.2363: a whole mw check whose gate ran in the call and failed ran the
// failing tests by name on main and on the story's tree with the close-out's
// bounds (a 30 minute wait for a test-runner slot, then a 10 minute run), so the
// call was cut off with no last line and the Builder never learnt what failed.

// failingGate is a rig's gate line that fails one go test.
const failingGate = "echo '--- FAIL: TestRed (0.01s)'; exit 1"

// jump moves the clock on by d.
func (c *listingClock) jump(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// namedRuns is the rig's named-tests line of a test: every run is kept and
// answered by answer.
type namedRuns struct {
	mu     sync.Mutex
	asked  [][]string
	bounds []time.Duration
	answer func(ctx context.Context, run int, tests []string) (application.NamedRun, error)
}

func (n *namedRuns) RunNamed(ctx context.Context, _, _ string, tests []string) (application.NamedRun, error) {
	n.mu.Lock()
	run := len(n.asked)
	n.asked, n.bounds = append(n.asked, tests), append(n.bounds, application.RunBoundOf(ctx))
	n.mu.Unlock()
	return n.answer(ctx, run, tests)
}

func (n *namedRuns) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.asked)
}

func namedPass() (application.NamedRun, error) {
	return application.NamedRun{Ran: true, Checked: application.Checked{Command: "go test -run", Passed: true, Output: "ok"}}, nil
}

func namedFail(test string) (application.NamedRun, error) {
	return application.NamedRun{Ran: true, Checked: application.Checked{Command: "go test -run", Output: "--- FAIL: " + test + " (0.01s)\n"}}, nil
}

// openingLanding is a landing that says when a worktree of the target is opened,
// which mw does for the run of the failing tests on main alone, after the gate.
type openingLanding struct {
	*headedLanding
	dir    string
	onOpen func()
}

func (l openingLanding) OpenLanding(ctx context.Context, rigDir, base string) (string, error) {
	if l.onOpen != nil {
		l.onOpen()
	}
	return l.dir, nil
}

// aRedWhole is aSlottedWhole with a gate that fails TestRed and named as the
// rig's named-tests line.
func aRedWhole(t *testing.T, named *namedRuns) *slottedWholeRig {
	t.Helper()
	s := aSlottedWhole(t)
	checks := rig.NewChecks(rig.WithTestRuns(s.runs), rig.WithCommands(map[string]string{"millwright": "echo ran >> ran; " + failingGate}))
	s.check.Checks, s.check.Parts = checks, checks
	s.check.NamedChecks = named
	return s
}

// expectRunNotMade is what a whole check that could not run its failing tests
// alone inside its call says and leaves.
func (s *slottedWholeRig) expectRunNotMade(t *testing.T, report application.CheckReport, err error, why string) {
	t.Helper()
	if err != nil {
		t.Fatalf("expected a hand-back, which counts nothing, got %v\n%s", err, s.out.String())
	}
	if len(report.Refusals) != 0 || report.Passed() || application.CheckedTip(s.out.String()) != "" {
		t.Errorf("expected nothing counted and no pass to trust, got passed %t, refusals %+v\n%s", report.Passed(), report.Refusals, s.out.String())
	}
	if passed := s.clock.passed(); passed > application.CheckPartSlotWait+time.Minute {
		t.Errorf("expected the check to end inside its call of %s, it ended %s after it began", application.CheckPartSlotWait, passed)
	}
	for _, want := range []string{"the rig's tests fail", "TestRed", "was not", why} {
		if !strings.Contains(s.out.String(), want) {
			t.Errorf("expected the report to say %q, got:\n%s", want, s.out.String())
		}
	}
	for _, want := range []string{"  wait    ", "alone was not made", why, "not counted", "`mw check mw-x.1`", "`mw check mw-x.1 --background`"} {
		if !strings.Contains(s.lastLine(), want) {
			t.Errorf("expected the last line to say %q, got %q", want, s.lastLine())
		}
	}
	s.expectLocksFree(t)
}

func TestCheckWholeNamedRunsEndInsideItsCall(t *testing.T) {
	// The first failure is said, and the run alone cannot have a test-runner slot:
	// another run takes it as the gate ends and gives it back long after the call.
	t.Run("every slot taken", func(t *testing.T) {
		s := aRedWhole(t, nil)
		s.check.NamedChecks = rig.NewChecks(rig.WithTestRuns(s.runs), rig.WithNamedCommands(map[string]string{"millwright": "echo " + rig.TestsPlaceholder + " >> named"}))
		var once sync.Once
		var free func()
		s.check.Landing = openingLanding{
			headedLanding: s.check.Landing.(*headedLanding),
			dir:           t.TempDir(),
			onOpen:        func() { once.Do(func() { free = s.takeTheSlot(t) }) },
		}
		s.clock.polls = func(passed time.Duration) {
			switch {
			case passed >= 20*time.Minute && free != nil:
				free()
			case passed >= application.CheckPartSlotWait:
				// The check's bound reads this clock by polling: it is given real
				// time to see the deadline pass before the clock runs on.
				<-quietFor(50 * time.Millisecond)
			}
		}

		report, err := s.runWhole()

		s.expectRunNotMade(t, report, err, otherRun)
		if asked, _ := os.ReadFile(filepath.Join(application.WorktreeDir(s.rigDir, "mw-x.1"), "named")); len(asked) != 0 || s.ranCount() != 1 {
			t.Errorf("expected the gate run once and nothing by name, ran %d time(s) and by name %q", s.ranCount(), asked)
		}
	})

	// The slot comes in time and the run by name outlasts what is left.
	t.Run("the run outlasts the call", func(t *testing.T) {
		named := &namedRuns{}
		s := aRedWhole(t, named)
		named.answer = func(ctx context.Context, _ int, _ []string) (application.NamedRun, error) {
			s.clock.jump(2 * application.CheckPartSlotWait)
			select {
			case <-ctx.Done():
				return application.NamedRun{}, ctx.Err()
			case <-time.After(hangGuard):
				return application.NamedRun{}, errors.New("the run was never cut")
			}
		}
		// The clock jumps inside the run, so the call ends late by it: what is
		// read is that the run was cut, not when.
		began := s.clock.now()

		report, err := s.runWhole()

		s.clock.start = began.Add(2 * application.CheckPartSlotWait)
		s.expectRunNotMade(t, report, err, "did not end in the")
		if named.count() != 1 {
			t.Errorf("expected one run by name, cut at what was left of the call, got %v", named.asked)
		}
		if len(named.bounds) == 1 && (named.bounds[0] <= 0 || named.bounds[0] > application.CheckPartSlotWait) {
			t.Errorf("expected the run's own bound cut to what was left of the call, got %s", named.bounds[0])
		}
	})

	// The host stays busy from the gate on: the wait for room before the run on
	// main ends with the call, not nine minutes after the gate did.
	t.Run("the host stays busy", func(t *testing.T) {
		named := &namedRuns{answer: func(context.Context, int, []string) (application.NamedRun, error) { return namedPass() }}
		s := aRedWhole(t, named)
		var once sync.Once
		s.check.Load = loadFunc(func() application.LoadReading {
			if s.ranCount() == 0 {
				return calm()
			}
			// The gate took six minutes of the call.
			once.Do(func() { s.clock.jump(6 * time.Minute) })
			return application.LoadReading{Load: 31, Cores: 20}
		})
		s.check.LoadPoll = 30 * time.Second
		s.check.LoadWait = func(_ context.Context, d time.Duration) error { s.clock.jump(d); return nil }

		report, err := s.runWhole()

		s.expectRunNotMade(t, report, err, "laptop has no room")
		if named.count() != 0 {
			t.Errorf("expected nothing run by name, got %v", named.asked)
		}
	})

	// A run that fits gives the verdicts it gave before.
	for _, verdict := range []struct {
		name   string
		answer func(run int) (application.NamedRun, error)
		passes bool
		want   []string
		runs   int
	}{
		{
			name:   "red on main",
			answer: func(int) (application.NamedRun, error) { return namedFail("TestRed") },
			want:   []string{"main is red", "fails on main too"},
			runs:   1,
		},
		{
			name: "red on the branch only",
			answer: func(run int) (application.NamedRun, error) {
				if run == 0 {
					return namedPass()
				}
				return namedFail("TestRed")
			},
			want: []string{"the rig's tests fail in the worktree", "branch only", "TestRed fails alone on the story's tree too"},
			runs: 2,
		},
		{
			name:   "passes alone",
			answer: func(int) (application.NamedRun, error) { return namedPass() },
			want:   []string{"passed alone on the story's tree"},
			runs:   2,
		},
	} {
		t.Run(verdict.name, func(t *testing.T) {
			named := &namedRuns{answer: func(_ context.Context, run int, _ []string) (application.NamedRun, error) { return verdict.answer(run) }}
			s := aRedWhole(t, named)

			report, err := s.runWhole()

			if err == nil || len(report.Refusals) != 1 {
				t.Fatalf("expected the failure to stand, got %v, refusals %+v\n%s", err, report.Refusals, s.out.String())
			}
			for _, want := range verdict.want {
				if !strings.Contains(s.out.String(), want) {
					t.Errorf("expected the report to say %q, got:\n%s", want, s.out.String())
				}
			}
			if strings.Contains(s.out.String(), "alone was not made") {
				t.Errorf("expected the run alone made, got:\n%s", s.out.String())
			}
			if named.count() != verdict.runs {
				t.Errorf("expected %d run(s) by name, got %v", verdict.runs, named.asked)
			}
			s.expectLocksFree(t)
		})
	}
}

// A check started with --background, and the process a check starts for a long
// gate, are kept to no call: the run alone waits for its slot as long as it did,
// and is given the close-out's own bound (mw-gq6.2363).
func TestCheckKeptToNoCallRunsItsNamedTestsWithTheCloseOutsBounds(t *testing.T) {
	for _, name := range []string{"--background", "gate worker"} {
		t.Run(name, func(t *testing.T) {
			named := &namedRuns{answer: func(context.Context, int, []string) (application.NamedRun, error) { return namedFail("TestRed") }}
			s := aRedWhole(t, named)
			s.check.CallBudget, s.check.KeepPlace = 0, 0
			s.check.GateWorker = name == "gate worker"
			// The clock is past what a call would have left when the run starts.
			s.check.Landing = openingLanding{
				headedLanding: s.check.Landing.(*headedLanding),
				dir:           s.rigDir,
				onOpen:        func() { s.clock.jump(application.CheckPartSlotWait) },
			}

			report, err := s.runWhole()

			if err == nil || len(report.Refusals) != 1 {
				t.Fatalf("expected the failure to stand, got %v, refusals %+v\n%s", err, report.Refusals, s.out.String())
			}
			if len(named.bounds) != 1 || named.bounds[0] != application.DefaultMainAloneBound {
				t.Errorf("expected one run by name bound %s, got %v", application.DefaultMainAloneBound, named.bounds)
			}
		})
	}
}
