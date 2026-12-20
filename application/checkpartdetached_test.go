package application_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// workerParts is a rig's gate of one part whose command the test holds: a run
// says it has started and stays until the test lets it go, passing or failing as
// the test says.
type workerParts struct {
	mu      sync.Mutex
	ran     int
	started chan struct{}
	release chan struct{}
	passed  bool
	// command is what the part is, a vitest shard when it is empty.
	command string
	// script, when it is not empty, is what each run says in turn (a run says
	// the part's one fixed line when it is).
	script []application.Checked
	// streamed, when it is not empty, is what each run prints to the progress
	// writer its context carries, as it runs, ahead of what it says; %d is the
	// run's number.
	streamed string
}

func newWorkerParts(passed bool) *workerParts {
	return &workerParts{started: make(chan struct{}, 8), release: make(chan struct{}), passed: passed}
}

func (w *workerParts) Parts(string) []application.GatePart {
	if w.command != "" {
		return []application.GatePart{{Name: "vitest 5/6", Command: w.command}}
	}
	return []application.GatePart{{Name: "vitest 5/6", Command: "npx vitest run --shard=5/6"}}
}

func (w *workerParts) RunLine(ctx context.Context, _, _, command string) (application.Checked, error) {
	w.mu.Lock()
	w.ran++
	run := w.ran
	w.mu.Unlock()
	if progress := application.RunProgressOf(ctx); progress != nil && w.streamed != "" {
		fmt.Fprintf(progress, w.streamed, run)
	}
	w.started <- struct{}{}
	<-w.release
	w.mu.Lock()
	if len(w.script) > 0 {
		next := w.script[0]
		w.script = w.script[1:]
		w.mu.Unlock()
		next.Command = command
		return next, nil
	}
	w.mu.Unlock()
	return application.Checked{Command: command, Passed: w.passed, Output: "the part said this"}, nil
}

func (w *workerParts) ranCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ran
}

// logRecords is the vault's run files with the path a log is kept at.
type logRecords struct {
	mapRecords
	dir string
}

func (l *logRecords) RunFile(story, name string) string { return filepath.Join(l.dir, story, name) }

// A part's progress file (.prog) is a file on disk, which the part's command line
// appends to as it prints and mw empties and reads: here too, as it is in the run
// (mw-gq6.2006). Every other run file is in the map.
func (l *logRecords) PutRunFile(ctx context.Context, story, name, contents string) (string, error) {
	if !strings.HasSuffix(name, ".prog") {
		return l.mapRecords.PutRunFile(ctx, story, name, contents)
	}
	path := l.RunFile(story, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(contents), 0o644)
}

func (l *logRecords) ReadRunFile(ctx context.Context, story, name string) (string, error) {
	if !strings.HasSuffix(name, ".prog") {
		return l.mapRecords.ReadRunFile(ctx, story, name)
	}
	text, err := os.ReadFile(l.RunFile(story, name))
	return string(text), err
}

// workerStarter stands in for the process mw starts the part in: it runs the same
// Check as a part worker in a goroutine, which outlives the call that asked, and
// says whether it is still running.
type workerStarter struct {
	mu      sync.Mutex
	started int
	done    chan struct{}
	run     func()
	// stop is closed by Kill: a process that sleeps waits for it.
	stop    chan struct{}
	killed  int
	pids    []int
	logPath string
	// tookSlot is what the last Start was told of the slot.
	tookSlot bool
	locks    map[string]chan struct{}
	// workers is each process Start began, by pid: Alive and Kill read the one
	// they are given, as the host's do (mw-gq6.2019).
	workers map[int]*fakeWorker
	// slowAlive, when it is set, is called on each Alive before it answers: a
	// loaded host's read of a process that takes seconds.
	slowAlive func(pid int)
}

// fakeWorker is one process Start began: done when it ends, stop closed by Kill.
type fakeWorker struct {
	done chan struct{}
	stop chan struct{}
}

func (w *fakeWorker) alive() bool {
	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

func (s *workerStarter) lastTookSlot() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tookSlot
}

func (s *workerStarter) Start(_ context.Context, _ string, _ int, logPath string, takesSlot bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tookSlot = takesSlot
	s.started++
	s.done = make(chan struct{})
	s.stop = make(chan struct{})
	s.logPath = logPath
	done := s.done
	go func() {
		defer close(done)
		s.run()
	}()
	pid := 4242 + s.started
	s.pids = append(s.pids, pid)
	if s.workers == nil {
		s.workers = map[int]*fakeWorker{}
	}
	s.workers[pid] = &fakeWorker{done: done, stop: s.stop}
	return pid, nil
}

// Kill ends the process as a kill of its group would: a process that waits for
// stopped() goes.
func (s *workerStarter) Kill(pid int) error {
	s.mu.Lock()
	s.killed++
	stop, done := s.stop, s.done
	if w, ok := s.workers[pid]; ok {
		stop, done = w.stop, w.done
	}
	s.mu.Unlock()
	if stop != nil {
		select {
		case <-stop:
		default:
			close(stop)
		}
	}
	if done != nil {
		<-done
	}
	return nil
}

// LockStart is the start lock of a part in one process: a lock apiece for each
// path, which a call waits for until ctx ends.
func (s *workerStarter) LockStart(ctx context.Context, path string) (func(), error) {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[string]chan struct{}{}
	}
	lock, ok := s.locks[path]
	if !ok {
		lock = make(chan struct{}, 1)
		s.locks[path] = lock
	}
	s.mu.Unlock()
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *workerStarter) stopped() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stop
}

func (s *workerStarter) killedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.killed
}

// Alive says whether the process of pid is running; 0 asks after the last one
// started. A pid no Start returned (a process of an earlier boot of the host) is
// not running.
func (s *workerStarter) Alive(pid int) bool {
	s.mu.Lock()
	done, slow := s.done, s.slowAlive
	if pid != 0 {
		done = nil
		if w, ok := s.workers[pid]; ok {
			done = w.done
		}
	}
	s.mu.Unlock()
	if slow != nil {
		slow(pid)
	}
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// LiveWorkers is the processes Start began that are still running, as the host's
// list of processes shows them, whatever any record says (mw-gq6.2019).
func (s *workerStarter) LiveWorkers(string, int) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var live []int
	for _, pid := range s.pids {
		if s.workers[pid].alive() {
			live = append(live, pid)
		}
	}
	return live
}

func (s *workerStarter) startedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

type detachedPartRig struct {
	parts   *workerParts
	records *logRecords
	starter *workerStarter
	told    *lockedBuffer
	rigDir  string
	load    *flippingLoad
	check   func(budget time.Duration) error
	// tune, when it is set, changes the Check a call is built as.
	tune func(*application.Check)
}

// flippingLoad is a host that reads calm until the test sets it far over its cores.
type flippingLoad struct {
	mu   sync.Mutex
	over bool
}

func (f *flippingLoad) set(over bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.over = over
}

func (f *flippingLoad) Load(context.Context) (application.LoadReading, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.over {
		return application.LoadReading{Load: 45, Cores: 20}, nil
	}
	return application.LoadReading{Load: 3, Cores: 20}, nil
}

// aDetachedPartRig is mw check --part 1 of a gate whose part outruns the
// Builder's call: the front is run with a budget, and the worker it starts is the
// same Check with PartWorker set (mw-gq6.1029).
func aDetachedPartRig(t *testing.T, passed bool) *detachedPartRig {
	t.Helper()
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	d := &detachedPartRig{
		parts:   newWorkerParts(passed),
		records: &logRecords{dir: t.TempDir()},
		starter: &workerStarter{},
		told:    &lockedBuffer{},
		rigDir:  rigDir,
		load:    &flippingLoad{},
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	build := func(worker bool, budget time.Duration, out *lockedBuffer) application.Check {
		k := application.Check{
			Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
			Parts: d.parts, Records: d.records, Logs: d.records, Part: 1,
			KeepPlace: 10 * time.Minute, CallBudget: budget,
			GateNoticeEvery: 10 * time.Millisecond, PartPoll: 5 * time.Millisecond,
			Host: "laptop", Remote: "origin",
			Load: d.load, LoadPoll: 5 * time.Millisecond, PartSlotWait: 40 * time.Millisecond,
			Rigs: map[string]string{"millwright": rigDir},
			Out:  writerOf(out),
		}
		if d.tune != nil {
			d.tune(&k)
		}
		if worker {
			k.PartWorker = true
		} else {
			k.PartStarter = d.starter
		}
		return k
	}
	d.starter.run = func() {
		said := &lockedBuffer{}
		_, _ = build(true, 0, said).Run(context.Background(), "mw-x.1")
		// The process's output is the file its starter was given.
		_, _ = d.records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartOutFileName(1, 1), said.String())
	}
	d.check = func(budget time.Duration) error {
		_, err := build(false, budget, d.told).Run(context.Background(), "mw-x.1")
		return err
	}
	return d
}

// A part that outruns the Builder's call does not fail and is not cut off with
// the call: it is run by a process of its own, and the call says so in one line
// naming the one command that waits for it. That command, run again, takes up the
// same run and does not start the part twice; when the part is done it says what
// the part said (mw-gq6.1029).
func TestAPartThatOutrunsTheCallRunsOnAndTheSameCommandWaitsForIt(t *testing.T) {
	d := aDetachedPartRig(t, true)

	err := d.check(150 * time.Millisecond)
	if err == nil {
		t.Fatal("expected a call that ended before the part did to say so, not to pass")
	}
	for _, want := range []string{"part 1 of 1 (vitest 5/6) is still running", "mw check mw-x.1 --part 1", "wait"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "did not start") {
		t.Errorf("expected a part that is running not to be said to have failed to start, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err.Error())
	}
	select {
	case <-d.parts.started:
	case <-time.After(hangGuard):
		t.Fatal("expected the part to be running on its own")
	}

	// The second call finds the run and waits for it: the part is let go while it
	// waits, and it is not started again.
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(d.parts.release)
	}()
	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the second call to see the part pass, got %v", err)
	}
	if d.parts.ranCount() != 1 || d.starter.startedCount() != 1 {
		t.Errorf("expected the part to be run once by one process, ran %d time(s) in %d process(es)", d.parts.ranCount(), d.starter.startedCount())
	}
	if !strings.Contains(d.told.String(), "part 1 of 1 (vitest 5/6) passed") {
		t.Errorf("expected the part's own words once it was done, got %q", d.told.String())
	}
	text, err := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1))
	if err != nil || !strings.Contains(text, "passed") {
		t.Errorf("expected the part's record to say it passed, got %q, %v", text, err)
	}
}

// A detached part that fails is told as a foreground one is: it did not pass, with
// what it said.
func TestADetachedPartThatFailsIsToldToTheCallThatWaitedForIt(t *testing.T) {
	d := aDetachedPartRig(t, false)
	close(d.parts.release)

	err := d.check(30 * time.Second)
	if err == nil || !strings.Contains(err.Error(), "part 1 of 1 (vitest 5/6) did not pass") {
		t.Fatalf("expected the part to be said not to pass, got %v", err)
	}
	if !strings.Contains(d.told.String(), "the part said this") {
		t.Errorf("expected what the part said to be shown, got %q", d.told.String())
	}
}

// A run whose process died before it kept a result is not waited for again and
// again: the next call says so and starts the part afresh.
func TestADetachedPartWhoseProcessDiedWithoutAResultIsStartedAgain(t *testing.T) {
	d := aDetachedPartRig(t, true)
	worker := d.starter.run
	// The process "dies" at once, writing nothing.
	d.starter.run = func() {}
	err := d.check(30 * time.Second)
	if err == nil || !strings.Contains(err.Error(), "ended without") {
		t.Fatalf("expected the call to say the run ended without a result, got %v", err)
	}
	d.starter.run = worker
	close(d.parts.release)
	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the part to be started afresh and pass, got %v", err)
	}
	if d.starter.startedCount() != 2 {
		t.Errorf("expected the part to be started again, it was started %d time(s)", d.starter.startedCount())
	}
}

// A part run by its own process that failed while the host was far over its cores,
// and is handed back on the wait for the run again, keeps a record of the hand-back
// in place of "running": the next call says so, and the first failure is not
// counted as the part's result (mw-gq6.1065).
func TestADetachedPartHandedBackOnTheRunAgainWaitIsToldAsHandedBackNotAsStopped(t *testing.T) {
	d := aDetachedPartRig(t, false)

	if err := d.check(100 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("expected the first call to leave the part running, got %v", err)
	}
	<-d.parts.started
	// The host is far over its cores when the part fails, and stays so.
	d.load.set(true)
	close(d.parts.release)

	err := d.check(30 * time.Second)
	if err == nil {
		t.Fatal("expected the hand-back to be told, not a pass")
	}
	for _, want := range []string{"failed once while laptop was busy", "mw check mw-x.1 --part 1", "not counted"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "was stopped") || strings.Contains(err.Error(), "did not pass") {
		t.Errorf("expected a hand-back, not a stopped process or a failure, got %q", err.Error())
	}
	text, _ := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1))
	if lines := strings.Split(text, "\n"); len(lines) < 2 || lines[1] == "running" || lines[1] == "failed" || lines[1] == "passed" {
		t.Errorf("expected the record to say it was handed back, neither running nor a result, got %q", text)
	}
}

// aSilentProcess is a part whose process sleeps and writes nothing until it is
// killed.
func aSilentProcess(d *detachedPartRig) {
	d.starter.run = func() { <-d.starter.stopped() }
}

// A detached part that has written nothing past the ceiling is hung, not running:
// it is killed, the call says so in one line (not "still running"), and the part
// is kept as failed-hung (mw-82lb97i.12).
func TestADetachedPartThatWritesNothingPastTheCeilingIsKilledAndToldAsHung(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	d.tune = func(k *application.Check) { k.PartHungAfter = 100 * time.Millisecond }

	err := d.check(30 * time.Second)
	if err == nil {
		t.Fatal("expected a hung part to be told, not to pass")
	}
	for _, want := range []string{"part 1 of 1 (vitest 5/6) hung", "no output", "mw check mw-x.1 --part 1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "still running") || strings.Contains(err.Error(), "does not start it again") {
		t.Errorf("expected a hung part not to be said to be running, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err.Error())
	}
	if d.starter.killedCount() != 1 {
		t.Errorf("expected the process to be killed once, it was killed %d time(s)", d.starter.killedCount())
	}
	text, _ := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1))
	if lines := strings.Split(text, "\n"); len(lines) < 2 || lines[1] != "hung" {
		t.Errorf("expected the record to say the part hung, got %q", text)
	}
}

// skewedClock is the real time plus an offset the test moves by hand: a bound
// that reads it is passed by a jump of the offset, whatever the host took.
type skewedClock struct {
	mu     sync.Mutex
	offset time.Duration
}

func (c *skewedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.offset)
}

func (c *skewedClock) jump(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

// jumpOnceTheStartIsKept moves the clock by by once the part's .run record is
// written: it holds the part's start, read off that clock, so no jump can fall
// between the process's start and the read of it, which would make the part start
// after the jump with no silence at all (mw-6ww.185.47). The call's budget is read
// before the start, so a jump any earlier would also spend it.
func jumpOnceTheStartIsKept(d *detachedPartRig, clock *skewedClock, by time.Duration) {
	go func() {
		for waited := time.Now(); time.Since(waited) < hangGuard; time.Sleep(time.Millisecond) {
			if text, _ := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartRunFileName(1, 1)); text != "" {
				clock.jump(by)
				return
			}
		}
	}()
}

// The silence of a detached part, and the call it waits in, are read off the
// check's clock (CallNow), not the host's (mw-gq6.1217): a part with a long ceiling
// that has written nothing is hung when the clock passes the ceiling, with no wait.
func TestADetachedPartIsHungWhenTheCallsClockPassesItsCeilingWithoutAWait(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	clock := &skewedClock{}
	d.tune = func(k *application.Check) {
		k.PartHungAfter = time.Hour
		k.CallNow = clock.Now
	}
	jumpOnceTheStartIsKept(d, clock, 2*time.Hour)
	// A watchdog for a check that does not see the jump: it ends the call, by the
	// clock's second jump past the budget, rather than leave the test waiting for
	// a budget of hours that no host's time passes.
	watchdog := time.AfterFunc(hangGuard, func() { clock.jump(10 * time.Hour) })
	defer watchdog.Stop()

	// The call's budget is longer than the jump, so the jump cannot spend it
	// before the silence is read: only the silence can end the call here.
	err := d.check(5 * time.Hour)
	if err == nil || !strings.Contains(err.Error(), "hung") || !strings.Contains(err.Error(), "no output for 2h") {
		t.Fatalf("expected the part to be hung by the clock's jump of two hours, got %v", err)
	}
	if d.starter.killedCount() != 1 {
		t.Errorf("expected the process to be killed once, it was killed %d time(s)", d.starter.killedCount())
	}
}

// How long a detached part has been running, told when the call's time runs out,
// is the check's clock's: a jump past the call's budget ends the call with the
// jump as the part's age (mw-gq6.1217).
func TestAStillRunningPartIsToldHowOldByTheCallsClock(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	t.Cleanup(func() { _ = d.starter.Kill(0) })
	clock := &skewedClock{}
	d.tune = func(k *application.Check) {
		k.PartHungAfter = 100 * time.Hour
		k.CallNow = clock.Now
	}
	jumpOnceTheStartIsKept(d, clock, 5*time.Minute)

	err := d.check(30 * time.Second)
	if err == nil || !strings.Contains(err.Error(), "is still running") || !strings.Contains(err.Error(), "started 5m") {
		t.Fatalf("expected the part to be said to be still running, started about five minutes ago by the clock, got %v", err)
	}
}

// After a part was killed as hung the next call starts it again, with a new
// process, and does not say it will not start it.
func TestAfterAHungPartTheNextCallStartsItAgain(t *testing.T) {
	d := aDetachedPartRig(t, true)
	worker := d.starter.run
	aSilentProcess(d)
	d.tune = func(k *application.Check) { k.PartHungAfter = 100 * time.Millisecond }
	if err := d.check(30 * time.Second); err == nil || !strings.Contains(err.Error(), "hung") {
		t.Fatalf("expected the first call to tell a hung part, got %v", err)
	}

	d.starter.run = worker
	// The part started again runs at once; the 100 ms ceiling is for the silent
	// process of the first call, and a loaded host could pass it before the
	// part wrote its result (mw-gq6.1464).
	d.tune = func(k *application.Check) { k.PartHungAfter = time.Hour }
	close(d.parts.release)
	err := d.check(30 * time.Second)
	if err != nil {
		t.Fatalf("expected the part started again to pass, got %v", err)
	}
	if strings.Contains(d.told.String(), "does not start it again") {
		t.Errorf("expected no word of a run that is not started again, got %q", d.told.String())
	}
	if d.starter.startedCount() != 2 || d.parts.ranCount() != 1 {
		t.Errorf("expected a second process to run the part, started %d process(es), ran %d time(s)", d.starter.startedCount(), d.parts.ranCount())
	}
	if len(d.starter.pids) != 2 || d.starter.pids[0] == d.starter.pids[1] {
		t.Errorf("expected a new pid for the second process, got %v", d.starter.pids)
	}
}

// A slow part that still writes is not killed: the ceiling counts from its last
// write, not from its start. The check's clock is moved by hand and the part's
// writes are stamped by it, so no wall-clock margin decides the test: the clock
// passes the ceiling since the part's start (two hours against one) and the
// call's whole budget, while no write is more than forty minutes old when the
// check looks (mw-gq6.1464).
func TestADetachedPartThatKeepsWritingIsNotKilled(t *testing.T) {
	d := aDetachedPartRig(t, true)
	clock := &skewedClock{}
	// looks counts the times the check has looked at the part's silence: it asks
	// for the part's usual run each time, and has none to give.
	var looks atomic.Int64
	d.tune = func(k *application.Check) {
		k.PartHungAfter = time.Hour
		k.CallNow = clock.Now
		k.PartExpected = func(context.Context, string, int) time.Duration {
			looks.Add(1)
			return 0
		}
	}
	const step = 40 * time.Minute
	d.starter.run = func() {
		stop := d.starter.stopped()
		d.starter.mu.Lock()
		path := d.starter.logPath
		d.starter.mu.Unlock()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Error(err)
			return
		}
		// Wait for the call to have kept the run, so that its start is on the
		// clock before the clock moves.
		for {
			if _, err := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartRunFileName(1, 1)); err == nil {
				break
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
		for i := 0; i < 3; i++ {
			clock.jump(step)
			// The write is stamped by the check's clock, as a process on it would
			// be, and put in place whole, so that no look sees it with the
			// host's time on it.
			tmp := path + ".tmp"
			if err := os.WriteFile(tmp, []byte(strings.Repeat("still going\n", i+1)), 0o644); err != nil {
				t.Error(err)
				return
			}
			now := clock.Now()
			if err := os.Chtimes(tmp, now, now); err != nil {
				t.Error(err)
				return
			}
			if err := os.Rename(tmp, path); err != nil {
				t.Error(err)
				return
			}
			// The clock moves on only when the check has looked at the write: a
			// look that began before it may have read an older one, so wait for
			// a second, which began after it.
			for seen := looks.Load(); looks.Load() < seen+2; {
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
				}
			}
		}
		<-stop
	}
	t.Cleanup(func() { _ = d.starter.Kill(0) })

	// The call's budget is passed by the clock at the third jump, 120 minutes in.
	err := d.check(100 * time.Minute)
	if err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("expected the part to be said to be still running, got %v", err)
	}
	if strings.Contains(err.Error(), "hung") {
		t.Errorf("expected a part that writes not to be said to be hung, got %q", err.Error())
	}
	if d.starter.killedCount() != 0 {
		t.Errorf("expected a part that keeps writing not to be killed, it was killed %d time(s)", d.starter.killedCount())
	}
}

// The ceiling is ten times the part's usual run when mw has one, else the fixed one.
func TestThePartCeilingIsTenTimesItsUsualRunElseTheFixedOne(t *testing.T) {
	if got := application.PartHungCeilingFor(3*time.Minute, 5*time.Minute); got != 30*time.Minute {
		t.Errorf("expected ten times the usual run, got %s", got)
	}
	if got := application.PartHungCeilingFor(0, 5*time.Minute); got != 5*time.Minute {
		t.Errorf("expected the fixed ceiling when no usual run is known, got %s", got)
	}
	if got := application.PartHungCeilingFor(0, 0); got != 20*time.Minute || application.CheckPartHungCeiling != 20*time.Minute {
		t.Errorf("expected the named fixed ceiling of 20 minutes, got %s", got)
	}
}

// The Check reads the usual run of the part it waits for: a part with a usual run
// of 40ms is hung at 400ms though the fixed ceiling is far longer, and one whose
// usual run is long is not killed at a short fixed ceiling.
func TestACallUsesTheUsualRunOfThePartForItsCeilingAndTheFixedOneWithout(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	d.tune = func(k *application.Check) {
		k.PartHungAfter = time.Hour
		k.PartExpected = func(context.Context, string, int) time.Duration { return 40 * time.Millisecond }
	}
	if err := d.check(30 * time.Second); err == nil || !strings.Contains(err.Error(), "hung") {
		t.Fatalf("expected the part to be hung at ten times its usual run, got %v", err)
	}

	d = aDetachedPartRig(t, true)
	aSilentProcess(d)
	t.Cleanup(func() { _ = d.starter.Kill(0) })
	d.tune = func(k *application.Check) {
		k.PartHungAfter = 20 * time.Millisecond
		k.PartExpected = func(context.Context, string, int) time.Duration { return time.Hour }
	}
	if err := d.check(300 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("expected a part with a long usual run to be left running, got %v", err)
	}
	if d.starter.killedCount() != 0 {
		t.Errorf("expected no kill, got %d", d.starter.killedCount())
	}
}

// A foreground --part that takes the merge slot and whose usual time is at least
// the call's whole budget is not started inside the call, where the tool would cut
// it off at 600 s with the slot held: it is run by a process of its own that takes
// the slot itself and outlives the call, and the call run again reads its result
// (mw-gq6.1289). Here a landing holds the slot while the call ends: the call does
// not wait for the slot, the part is not run, and when the landing lets go the
// process takes the slot, runs the part and gives the slot back.
func TestAForegroundPartThatTakesTheSlotAndOutrunsTheCallIsNotStartedInTheCall(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.parts.command = "npm run gate:shots"
	slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
	d.tune = func(k *application.Check) {
		k.Slot = slots
		k.PartSlotWait = time.Minute
		k.PartExpected = func(context.Context, string, int) time.Duration { return time.Hour }
	}
	landing, err := slots.Take(context.Background(), d.rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}

	err = d.check(150 * time.Millisecond)
	if err == nil {
		t.Fatal("expected a call that ended before the part did to say so, not to pass")
	}
	for _, want := range []string{"part 1 of 1 (vitest 5/6) is still running", "mw check mw-x.1 --part 1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err.Error())
	}
	if d.starter.startedCount() != 1 {
		t.Fatalf("expected the part to be handed to a process of its own, %d were started", d.starter.startedCount())
	}
	if !d.starter.lastTookSlot() {
		t.Errorf("expected the process to be told it takes the slot itself")
	}
	if d.parts.ranCount() != 0 {
		t.Errorf("expected the part not to run while a landing holds the slot, it ran %d time(s)", d.parts.ranCount())
	}

	// The landing is done: the process takes the slot and runs the part, which holds it.
	landing.Release(context.Background())
	select {
	case <-d.parts.started:
	case <-time.After(hangGuard):
		t.Fatal("expected the process to run the part once the slot was free")
	}
	if extra, err := slots.Take(withShortWait(), d.rigDir, "mw land on laptop, landing a batch of millwright"); err == nil {
		extra.Release(context.Background())
		t.Error("expected the process to hold the merge slot while the part runs")
	}
	close(d.parts.release)
	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the call run again to read the part's pass, got %v", err)
	}
	if d.parts.ranCount() != 1 || d.starter.startedCount() != 1 {
		t.Errorf("expected one run by one process, ran %d time(s) in %d process(es)", d.parts.ranCount(), d.starter.startedCount())
	}
	again, err := slots.Take(context.Background(), d.rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatalf("expected the slot to be given back when the part was done, got %v", err)
	}
	again.Release(context.Background())
}

func withShortWait() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	// a real-time wait: a backstop that frees the context, the 60 ms deadline above is what the test waits on
	time.AfterFunc(time.Second, cancel)
	return ctx
}

// A part run by a process of its own that a call at an earlier commit started and
// no call told of: the call at the tip finds the process ended with a pass at the
// earlier commit, and does not say it passed (mw-gq6.1304).
func TestAPartPassedAtAnEarlierCommitIsNotReportedAsPassedAtTheTipInAProcessOfItsOwn(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.tune = func(k *application.Check) {
		k.Landing = &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: theTipNow}
	}
	ctx := context.Background()
	record := "tip " + aTipThePartPassedAt + "\npassed\nok\n"
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartFileName(1, 1), record); err != nil {
		t.Fatal(err)
	}
	said := "  part 1 of 1 (vitest 5/6) passed at 1598c69170f9\n"
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartOutFileName(1, 1), said); err != nil {
		t.Fatal(err)
	}
	run := "pid 4242\nstarted " + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + "\n"
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartRunFileName(1, 1), run); err != nil {
		t.Fatal(err)
	}
	d.load.set(true)

	err := d.check(30 * time.Second)
	if err == nil {
		t.Fatal("expected a part that did not run at the tip not to pass")
	}
	for _, want := range []string{"part 1 of 1 (vitest 5/6) has not run at this commit", "last passed at 1598c69170f9", "mw check mw-x.1 --part 1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(d.told.String(), "passed") {
		t.Errorf("expected no 'passed' line for a part that did not run at the tip, got %q", d.told.String())
	}
	// The process is told of, so the next call starts the part afresh at the tip.
	close(d.parts.release)
	d.load.set(false)
	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the next call to run the part at the tip and pass it, got %v", err)
	}
	if d.parts.ranCount() != 1 {
		t.Errorf("expected the part to run once, at the tip, it ran %d time(s)", d.parts.ranCount())
	}
}

// A foreground --part that takes the merge slot on a host with no figure for the
// part (a new host, or one with no bench rows) is never cut off silently with the
// call either (mw-gq6.1331). With a way to start a process of its own the part is
// run there, which takes the slot itself and outlives the call; without one, the
// call says in one line before it starts that how long the part takes is not
// known here and how to run it so that it outlives the call.
func TestAForegroundPartWithNoFigureIsNotCutOffWithTheCall(t *testing.T) {
	t.Run("it can start a process of its own", func(t *testing.T) {
		d := aDetachedPartRig(t, true)
		d.parts.command = "npm run gate:shots"
		slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
		d.tune = func(k *application.Check) {
			k.Slot = slots
			k.PartSlotWait = time.Minute
			k.PartExpected = func(context.Context, string, int) time.Duration { return 0 }
		}
		landing, err := slots.Take(context.Background(), d.rigDir, "mw land on laptop, landing a batch of millwright")
		if err != nil {
			t.Fatal(err)
		}
		err = d.check(150 * time.Millisecond)
		if err == nil {
			t.Fatal("expected a call that ended before the part did to say so, not to pass")
		}
		if !strings.Contains(err.Error(), "part 1 of 1 (vitest 5/6) is still running") {
			t.Errorf("expected the line to say the part is still running, got %q", err.Error())
		}
		if d.starter.startedCount() != 1 || !d.starter.lastTookSlot() {
			t.Fatalf("expected the part handed to a process of its own that takes the slot, %d started", d.starter.startedCount())
		}
		if d.parts.ranCount() != 0 {
			t.Errorf("expected the part not to run in the call, it ran %d time(s)", d.parts.ranCount())
		}
		landing.Release(context.Background())
		select {
		case <-d.parts.started:
		case <-time.After(hangGuard):
			t.Fatal("expected the process to run the part once the slot was free")
		}
		close(d.parts.release)
		if err := d.check(30 * time.Second); err != nil {
			t.Fatalf("expected the call run again to read the part's pass, got %v", err)
		}
		if d.parts.ranCount() != 1 || d.starter.startedCount() != 1 {
			t.Errorf("expected one run by one process, ran %d time(s) in %d process(es)", d.parts.ranCount(), d.starter.startedCount())
		}
	})
	t.Run("it cannot", func(t *testing.T) {
		p := newPartBesideTheMergeSlot(t)
		_, err := p.checkPart(1, time.Minute, 10*time.Second, func(int) time.Duration { return 0 })
		if err != nil {
			t.Fatalf("expected the part to be started as it always was, got %v", err)
		}
		if p.parts.ranCount() != 1 {
			t.Fatalf("expected the part run once in the call, it ran %d time(s)", p.parts.ranCount())
		}
		line := ""
		for _, l := range strings.Split(p.told.String(), "\n") {
			if strings.Contains(l, "no figure for part 1 of 2 (lint) on laptop") {
				line = l
			}
		}
		if line == "" {
			t.Fatalf("expected one line saying the part's length is not known here, got %q", p.told.String())
		}
		for _, want := range []string{"not known", "--log-is-stdout", "`mw check mw-x.1 --part 1`", "outlive"} {
			if !strings.Contains(line, want) {
				t.Errorf("expected the line to say %q, got %q", want, line)
			}
		}
	})
}

// Two calls for the same part of the same attempt that were both waiting for a
// calm host (a Builder that ran its call again when the first was cut off, or ran
// two at once) started a worker each when the host calmed, the second writing over
// the first's record and files while the first still ran: three workers of one
// part ran on one host, and the first two were filed as failed and never stopped.
// One live worker per part per attempt: the call that finds one, on the host's
// calm, waits for it and does not start another (mw-bstskmd).
func TestTwoCallsForOnePartThatWaitedForACalmHostStartOneWorker(t *testing.T) {
	d := aDetachedPartRig(t, true)
	waiting := make(chan struct{}, 8)
	calm := make(chan struct{})
	d.tune = func(k *application.Check) {
		k.PartSlotWait = 30 * time.Second
		k.LoadWait = func(ctx context.Context, _ time.Duration) error {
			select {
			case waiting <- struct{}{}:
			default:
			}
			select {
			case <-calm:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	d.load.set(true)

	results := make(chan error, 2)
	for range 2 {
		go func() { results <- d.check(60 * time.Second) }()
	}
	for range 2 {
		select {
		case <-waiting:
		case <-time.After(hangGuard):
			t.Fatal("expected both calls to be waiting for a calm host")
		}
	}

	// The host calms: both calls go on, and one worker starts.
	d.load.set(false)
	close(calm)
	select {
	case <-d.parts.started:
	case <-time.After(hangGuard):
		t.Fatal("expected the part to be running on its own")
	}
	// Time for the other call to have gone past the start, whatever it does there.
	time.Sleep(300 * time.Millisecond)
	if got := d.starter.startedCount(); got != 1 {
		t.Errorf("expected one worker for the part, %d were started (pids %v)", got, d.starter.pids)
	}

	close(d.parts.release)
	for range 2 {
		select {
		case err := <-results:
			if err != nil {
				t.Errorf("expected each call to see the live worker's part pass, got %v", err)
			}
		case <-time.After(hangGuard):
			t.Fatal("expected both calls to end when the part did")
		}
	}
	if d.parts.ranCount() != 1 {
		t.Errorf("expected the part to be run once, it ran %d time(s)", d.parts.ranCount())
	}
}
