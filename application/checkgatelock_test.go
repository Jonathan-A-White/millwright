package application_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// aWholeCheckBesideTheHostsGateLock is mw check with no --part on a rig whose
// gate is not split, with this host's gate lock a close-out's gate may hold
// (mw-gq6.906).
type aWholeCheckBesideTheHostsGateLock struct {
	gate    *hostlock.Gate
	slots   *rig.Slots
	rigDir  string
	checks  application.Checks
	records *mapRecords
	told    *lockedBuffer
	// handBackAtOnce is Check.HandBackAtOnce.
	handBackAtOnce bool
	// keep is Check.KeepPlace: how long a wait that runs out keeps the check's
	// place in the queue (mw-gq6.939).
	keep time.Duration
	// clock is what Check.CallNow reads: the fit of the gate to the Builder's call
	// is judged by it, moved by hand, never by how long the host took (mw-gq6.983).
	clock *callClock
}

// callClock is the clock the fit of a gate or a part to a Builder's call is read
// by in these tests. It stands still until a test moves it, so that a test says
// "the wait took 1.5 s of the call" without sleeping 1.5 s and without a loaded
// host being able to eat the margin the test leaves (mw-gq6.983). Each read can
// also step it, to stand for a host that is slow to start.
type callClock struct {
	mu    sync.Mutex
	at    time.Time
	step  time.Duration
	reads int
}

func newCallClock() *callClock {
	return &callClock{at: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)}
}

// Now is Check.CallNow.
func (c *callClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.at
	c.at = c.at.Add(c.step)
	c.reads++
	return now
}

// PassOnceQueued moves the clock on by d once the call is queued (queued, the
// count of tickets in the queue it waits in, is at least one), which is to say once
// the call has read the clock for the start of its call and is waiting in line: a
// wait that the clock is moved by must not be over before the call is waiting, and
// a call read after the move would count the move as time before it began. The
// reads of the clock alone do not say so (the first is the start of the check's
// deadline, ahead of the start of its call), nor does a sleep; the ticket does
// (mw-gq6.1184).
func (c *callClock) PassOnceQueued(d time.Duration, queued func() int) {
	// No real-time bound: a host loaded enough to make the call slow to queue is
	// waited for, and a call that never queues ends in the test's own timeout
	// (mw-gq6.1302).
	for queued() < 1 {
		time.Sleep(time.Millisecond)
	}
	c.Pass(d)
}

// Pass moves the clock on by d.
func (c *callClock) Pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// The clock is not moved by the queued-wait helper until a ticket is in place, so
// a call cannot be handed a move it counts as time before it began (mw-gq6.1184).
func TestTheCallClockIsMovedOnlyOnceATicketIsQueued(t *testing.T) {
	clock := newCallClock()
	var tickets atomic.Int32
	moved := make(chan struct{})
	go func() {
		clock.PassOnceQueued(time.Hour, func() int { return int(tickets.Load()) })
		close(moved)
	}()
	select {
	case <-moved:
		t.Fatal("expected the clock to stand still while nothing was queued")
	case <-quietFor(50 * time.Millisecond):
	}
	if got := clock.Now(); !got.Equal(newCallClock().at) {
		t.Fatalf("expected the clock not to have moved, it reads %s", got)
	}
	tickets.Store(1)
	select {
	case <-moved:
	case <-time.After(hangGuard):
		t.Fatal("expected the clock to be moved once a ticket was queued")
	}
	if got := clock.Now(); got.Sub(newCallClock().at) != time.Hour {
		t.Errorf("expected the clock an hour on, it reads %s", got)
	}
}

func newWholeCheckBesideTheGateLock(t *testing.T, checks application.Checks) *aWholeCheckBesideTheHostsGateLock {
	t.Helper()
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return &aWholeCheckBesideTheHostsGateLock{
		gate:    hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond)),
		slots:   rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond)),
		rigDir:  rigDir,
		checks:  checks,
		records: &mapRecords{},
		told:    &lockedBuffer{},
		clock:   newCallClock(),
	}
}

func (w *aWholeCheckBesideTheHostsGateLock) check(wait time.Duration) (application.CheckReport, error) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	return application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: w.checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: wait,
		GateNoticeEvery: 40 * time.Millisecond, HandBackAtOnce: w.handBackAtOnce, KeepPlace: w.keep,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
}

type writerOf2 struct{ b *lockedBuffer }

func (w writerOf2) Write(p []byte) (int, error) { w.b.WriteString(string(p)); return len(p), nil }

func writerOf(b *lockedBuffer) io.Writer { return writerOf2{b} }

// holdingChecks is the rig's tests, which stay running until released.
type holdingChecks struct {
	started chan struct{}
	release chan struct{}
}

func (h *holdingChecks) Run(context.Context, string, string) (application.Checked, error) {
	close(h.started)
	<-h.release
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

func TestACloseOutsGateHoldingTheHostsGateLockMakesAWholeCheckWaitAndEndInOneLineNamingTheHolder(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	closeOut, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOut.Holding.Release(context.Background())

	started := time.Now()
	report, err := w.check(1500 * time.Millisecond)
	if err == nil {
		t.Fatalf("expected the check not to pass while a close-out's gate held the host's gate lock\n%s", report)
	}
	// The wait is 1.5 s of real time; a host that takes longer is not a failure, one
	// that never gives up is: the bound is a hang guard (mw-gq6.1376).
	if time.Since(started) > hangGuard {
		t.Errorf("expected the check to give up at its wait, it took %s", time.Since(started))
	}
	refusal := slotRefusalOf(report)
	if refusal == nil {
		t.Fatalf("expected a refusal that the tests were not run, got %+v", report.Refusals)
	}
	for _, want := range []string{"did not start", "gate lock", "mw-gq6.894", "since ", "nothing was run", "`mw check mw-x.1`"} {
		if !strings.Contains(refusal.Why, want) {
			t.Errorf("expected the line to say %q, got %q", want, refusal.Why)
		}
	}
	if strings.Contains(refusal.Why, "\n") {
		t.Errorf("expected one line, got %q", refusal.Why)
	}
	if checks.runs != 0 {
		t.Errorf("expected the tests not to have run, they ran %d time(s)", checks.runs)
	}
	// The wait said, while it went on, who held the lock.
	if !strings.Contains(w.told.String(), "mw-gq6.894") || !strings.Contains(w.told.String(), "still waiting") {
		t.Errorf("expected the wait to say again who held the gate lock, got %q", w.told.String())
	}
	// The merge slot was given back with the wait.
	if again, err := w.slots.Take(context.Background(), w.rigDir, "a landing"); err != nil {
		t.Errorf("expected the merge slot to be free after the check gave up: %v", err)
	} else {
		again.Release(context.Background())
	}
}

// releaseOnceTold gives the held gate lock back once the check has said in its
// output that it is waiting (the text want), and not after a stretch of real time:
// a host so loaded that the check starts after such a stretch finds the lock free,
// never waits and never says so, and the test fails though nothing is wrong
// (mw-gq6.1257). The bound is long and only a check that never waits meets it; the
// lock is then given back so that the check ends, and the test fails on the notice.
func (w *aWholeCheckBesideTheHostsGateLock) releaseOnceTold(holding application.Holding, want string) {
	go func() {
		for deadline := time.Now().Add(hangGuard); !strings.Contains(w.told.String(), want) && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		holding.Release(context.Background())
	}()
}

func TestACheckWaitingForTheHostsGateLockRunsOnceItIsGivenBack(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	closeOut, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.releaseOnceTold(closeOut.Holding, "gate lock is held by mw-gq6.894")
	report, err := w.check(hangGuard)
	if err != nil {
		t.Fatalf("expected the check to pass once the gate lock was free, got %v\n%s", err, report)
	}
	if checks.runs != 1 {
		t.Errorf("expected the tests to run once, they ran %d time(s)", checks.runs)
	}
	if !strings.Contains(w.told.String(), "gate lock is held by mw-gq6.894") {
		t.Errorf("expected the check to say it waited for the gate lock, got %q", w.told.String())
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be given back when the check ended, %q still holds it", holder)
	}
}

func TestAWholeCheckHoldingTheHostsGateLockMakesACloseOutsGateWait(t *testing.T) {
	checks := &holdingChecks{started: make(chan struct{}), release: make(chan struct{})}
	w := newWholeCheckBesideTheGateLock(t, checks)
	done := make(chan error, 1)
	go func() {
		_, err := w.check(hangGuard)
		done <- err
	}()
	select {
	case <-checks.started:
	case <-time.After(hangGuard):
		t.Fatal("expected the check to start the rig's tests")
	}

	var heldBy string
	waitCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := w.gate.Take(waitCtx, "mw-gq6.894", func(by string) { heldBy = by }); err == nil {
		t.Fatal("expected a close-out's gate to wait while a check held the host's gate lock")
	}
	if !strings.Contains(heldBy, "mw-x.1") || !strings.Contains(heldBy, "check") {
		t.Errorf("expected the close-out to be told a check of mw-x.1 holds the lock, got %q", heldBy)
	}

	close(checks.release)
	if err := <-done; err != nil {
		t.Fatalf("expected the check to pass, got %v", err)
	}
	turn, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatalf("expected the gate lock to be free once the check ended: %v", err)
	}
	turn.Holding.Release(context.Background())
}

func TestAWholeCheckThatFailsGivesTheHostsGateLockBack(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &scriptedChecks{passes: []bool{false}})
	if _, err := w.check(hangGuard); err == nil {
		t.Fatal("expected the check to fail")
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be free after a failed check, %q holds it", holder)
	}
}

func TestACheckHandedBackOnTheHostsGateLockTwiceInOneAttemptCountsTheSecondOnceAndSaysSo(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &scriptedChecks{passes: []bool{true}})
	closeOut, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOut.Holding.Release(context.Background())

	first, _ := w.check(80 * time.Millisecond)
	one := slotRefusalOf(first)
	if one == nil || strings.Contains(one.Why, "counted once") {
		t.Fatalf("expected the first hand-back to be a plain wait, got %+v", first.Refusals)
	}
	second, _ := w.check(80 * time.Millisecond)
	two := slotRefusalOf(second)
	if two == nil {
		t.Fatalf("expected a refusal on the second hand-back, got %+v", second.Refusals)
	}
	for _, want := range []string{"counted once for this attempt", "not a failure", "`mw check mw-x.1`", "comment on the story"} {
		if !strings.Contains(two.Why, want) {
			t.Errorf("expected the repeat to say %q, got %q", want, two.Why)
		}
	}
}

func TestAWholeCheckWithNoHostGateLockRunsAsBefore(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, Records: w.records, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil || checks.runs != 1 {
		t.Fatalf("expected a check with no gate lock to pass and run the tests once, got %v, %d runs\n%s", err, checks.runs, report)
	}
}

// specsSeeingTheLock is the rig's changed-specs command, which notes whether
// the host's gate lock was held while it ran.
type specsSeeingTheLock struct {
	gate *hostlock.Gate
	held string
}

func (s *specsSeeingTheLock) RunSpecs(context.Context, string, string, string) (application.SpecsChecked, error) {
	s.held = s.gate.Holder()
	return application.SpecsChecked{Checked: application.Checked{Command: "make specs", Passed: true}, Specs: []string{"a.feature"}}, nil
}

func TestAWholeChecksChangedSpecsRunHoldingTheHostsGateLockToo(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &scriptedChecks{passes: []bool{true}})
	specs := &specsSeeingTheLock{gate: w.gate}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: w.checks, SpecChecks: specs,
		Slot: w.slots, GateLock: w.gate, Records: w.records, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatalf("expected the check to pass, got %v\n%s", err, report)
	}
	if !strings.Contains(specs.held, "mw-x.1") {
		t.Errorf("expected the changed specs to run holding the gate lock, it was held by %q", specs.held)
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the lock to be given back, %q holds it", holder)
	}
}

// slowGateLock is the host's gate lock after a real wait of at least held, which
// it records: when it was asked, how long it really waited, and the deadline of
// the context it was given. The test decides by those, not by how long the host
// took to do anything else, so a loaded host cannot fail it.
type slowGateLock struct {
	inner    *hostlock.Gate
	held     time.Duration
	asked    time.Time
	waited   time.Duration
	deadline time.Time
	bounded  bool
}

func (s *slowGateLock) Take(ctx context.Context, holder string, held func(by string)) (application.GateTurn, error) {
	s.asked = time.Now()
	s.deadline, s.bounded = ctx.Deadline()
	select {
	case <-time.After(s.held):
	case <-ctx.Done():
	}
	s.waited = time.Since(s.asked)
	return s.inner.Take(ctx, holder, held)
}

// The wait for the gate lock and the wait for a calm host that follows it are one
// deadline, the check's wait, so that together they stay under the 590 seconds a
// Builder's foreground call is given (mw-gq6.915). The deadline is an hour, far
// over anything a loaded host could spend, and every claim is a bound that the
// time the lock really waited or the check really took can only make true
// (mw-gq6.921).
func TestAWholeChecksWaitForTheGateLockAndForACalmHostAreOneDeadlineAndTheSecondGetsWhatTheFirstLeft(t *testing.T) {
	const deadline = time.Hour
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	lock := &slowGateLock{inner: w.gate, held: 250 * time.Millisecond}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	// The calm host wait is counted, not slept.
	var calmWaited time.Duration
	started := time.Now()
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, GateLock: lock, Records: w.records, PartSlotWait: deadline,
		GateNoticeEvery: 40 * time.Millisecond,
		Load:            &apptest.FakeHostLoad{Readings: []application.LoadReading{busy()}},
		LoadPoll:        30 * time.Second,
		LoadWait:        func(_ context.Context, d time.Duration) error { calmWaited += d; return nil },
		Host:            "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	ran := time.Since(started)
	if err == nil {
		t.Fatalf("expected the check not to pass while the host stayed busy\n%s", report)
	}
	if lock.asked.IsZero() {
		t.Fatalf("expected the gate lock to be asked for\n%s", report)
	}
	// The lock wait ends at the check's one deadline: the context it is given has
	// a deadline, no more than the whole deadline from when it was asked, and no
	// less than what was left of it after the time before it was asked.
	if !lock.bounded {
		t.Fatalf("expected the lock wait to have the check's deadline, its context had none")
	}
	// The budget the check hands the wait is rounded to the millisecond, so it may
	// be up to half a millisecond under: a millisecond is allowed for it, as the
	// calm wait's is (mw-gq6.1184).
	if left := lock.deadline.Sub(lock.asked); left > deadline || left < deadline-lock.asked.Sub(started)-time.Millisecond {
		t.Errorf("expected the lock wait to end at the check's one deadline %s, it was given %s (asked %s into the check)",
			deadline, left, lock.asked.Sub(started))
	}
	// The calm wait gets what the lock wait left: the deadline less the time the
	// lock really waited (a millisecond over for the rounding of the budget), and
	// no less than the deadline less all the check took.
	if left := deadline - lock.waited; calmWaited > left+time.Millisecond {
		t.Errorf("expected the calm wait to get only what the lock wait left, at most %s, it waited %s (lock waited %s)",
			left, calmWaited, lock.waited)
	}
	if calmWaited < deadline-ran-time.Millisecond {
		t.Errorf("expected the calm wait to get what the lock wait left, at least %s, it waited %s", deadline-ran, calmWaited)
	}
	refusal := slotRefusalOf(report)
	if refusal == nil {
		t.Fatalf("expected a refusal that the tests were not run, got %+v", report.Refusals)
	}
	for _, want := range []string{"did not start", "load 39.0 of 20 cores", "since ", "nothing was run", "`mw check mw-x.1`"} {
		if !strings.Contains(refusal.Why, want) {
			t.Errorf("expected the line to say %q, got %q", want, refusal.Why)
		}
	}
	if strings.Contains(refusal.Why, "\n") {
		t.Errorf("expected one line, got %q", refusal.Why)
	}
	if checks.runs != 0 {
		t.Errorf("expected the tests not to have run, they ran %d time(s)", checks.runs)
	}
}

// A check queued behind a long gate waits on, as long as its limit allows, and
// says how long it waited and for whom (mw-gq6.938).
func TestAWholeCheckQueuedBehindALongGateRunsOnceItFreesAndSaysHowLongItWaitedAndForWhom(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.releaseOnceTold(closeOut.Holding, "gate lock is held by mw-5r3p30.1028")
	report, err := w.check(hangGuard)
	if err != nil {
		t.Fatalf("expected the check to wait for the gate lock and pass, got %v\n%s", err, report)
	}
	if checks.runs != 1 {
		t.Errorf("expected the tests to run once, they ran %d time(s)", checks.runs)
	}
	noted := strings.Join(report.Notes, "\n")
	for _, want := range []string{"waited", "mw-5r3p30.1028"} {
		if !strings.Contains(noted, want) {
			t.Errorf("expected the report to say it waited for the holder (%q), got notes %q", want, noted)
		}
	}
}

// When its limit is reached a check with HandBackAtOnce says so in one line
// naming the holder, and tells the Builder to hand back, not to run it again.
func TestAWholeCheckThatReachesItsWaitLimitSaysSoAndTellsTheBuilderToHandBackAtOnce(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.handBackAtOnce = true
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOut.Holding.Release(context.Background())

	for attempt := 1; attempt <= 2; attempt++ {
		report, err := w.check(100 * time.Millisecond)
		if err == nil {
			t.Fatalf("expected the check not to pass, got\n%s", report)
		}
		refusal := slotRefusalOf(report)
		if refusal == nil {
			t.Fatalf("expected a refusal that the tests were not run, got %+v", report.Refusals)
		}
		for _, want := range []string{"wait limit", "mw-5r3p30.1028", "nothing was run", "hand back", "do not run"} {
			if !strings.Contains(refusal.Why, want) {
				t.Errorf("attempt %d: expected the line to say %q, got %q", attempt, want, refusal.Why)
			}
		}
		if strings.Contains(refusal.Why, "\n") {
			t.Errorf("attempt %d: expected one line, got %q", attempt, refusal.Why)
		}
		if strings.Contains(refusal.Why, "run the same check again") {
			t.Errorf("attempt %d: expected no advice to run the check again, got %q", attempt, refusal.Why)
		}
	}
}

// queuedGate counts the tickets in the gate lock's queue directory.
func (w *aWholeCheckBesideTheHostsGateLock) queuedGate() int {
	return ticketsInPlace(filepath.Join(w.gate.Dir, hostlock.GateQueueDir))
}

// checkSaidItWaits is 1 once the check has said, in its output, that the gate lock
// is held and that it waits for its turn, and 0 before. A gate that gives the lock
// back as soon as the check's ticket is queued can do so before the check has read
// who holds the lock: the file is emptied a moment before the lock is given back,
// and the check then says "somebody" (mw-gq6.1302). The check says it only after
// its ticket is in place, so the call is queued when this is 1.
func (w *aWholeCheckBesideTheHostsGateLock) checkSaidItWaits() int {
	if strings.Contains(w.told.String(), "gate lock is held by") {
		return 1
	}
	return 0
}

// ticketsInPlace counts the tickets in place in a queue directory: not one still
// being made, which is under a dot name until it is locked and renamed.
func ticketsInPlace(queue string) int {
	entries, _ := os.ReadDir(queue)
	n := 0
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			n++
		}
	}
	return n
}

// A ticket still being made is under a dot name until it is locked and renamed,
// and the queue lists no dot names, so a wait for tickets to be queued must not
// count it (mw-gq6.951).
func TestAWaitForQueuedTicketsDoesNotCountATicketStillBeingMade(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &scriptedChecks{passes: []bool{true}})
	gateQueue := filepath.Join(w.gate.Dir, hostlock.GateQueueDir)
	if err := os.MkdirAll(gateQueue, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateQueue, ".being-made"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := w.queuedGate(); got != 0 {
		t.Errorf("expected a gate ticket still being made not to be counted, got %d", got)
	}
	if err := os.WriteFile(filepath.Join(gateQueue, "in-place"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := w.queuedGate(); got != 1 {
		t.Errorf("expected only the ticket in place to be counted, got %d", got)
	}

	p := newPartBesideTheMergeSlot(t)
	slotQueue := rig.SlotPath(p.rigDir) + rig.SlotQueueSuffix
	if err := os.MkdirAll(slotQueue, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slotQueue, ".being-made"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := p.queued(); got != 0 {
		t.Errorf("expected a slot ticket still being made not to be counted, got %d", got)
	}
}

// A Builder's foreground call is cut off at 590 seconds with no words, so a
// foreground check ends before that, in one line, with exit 0 and nothing run,
// and keeps its place in the queue for the next call (mw-gq6.939).
func TestAForegroundWholeCheckThatCannotGetTheGateLockInItsWaitEndsInOneLineKeepingItsPlaceAndSaysToRunItAgain(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOut.Holding.Release(context.Background())

	report, err := w.check(150 * time.Millisecond)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if len(report.Refusals) != 0 {
		t.Errorf("expected no refusal, a kept place is not a failure, got %+v", report.Refusals)
	}
	for _, want := range []string{"gate lock is still held by mw-5r3p30.1028, since ", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again to go on waiting"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if strings.Contains(report.Waiting, "\n") {
		t.Errorf("expected one line, got %q", report.Waiting)
	}
	if !strings.Contains(w.told.String(), report.Waiting) {
		t.Errorf("expected the line to be printed, got %q", w.told.String())
	}
	if strings.Contains(w.told.String(), "REFUSED") || strings.Contains(w.told.String(), "failed") {
		t.Errorf("expected no refusal or failure to be printed, got %q", w.told.String())
	}
	if checks.runs != 0 {
		t.Errorf("expected nothing to be run, the tests ran %d time(s)", checks.runs)
	}
	if got := w.queuedGate(); got != 1 {
		t.Errorf("expected the check's ticket to outlive the call, the queue holds %d", got)
	}
}

// ranAt is the rig's tests, noting when they were run.
type ranAt struct {
	at chan time.Time
}

func (r *ranAt) Run(context.Context, string, string) (application.Checked, error) {
	r.at <- time.Now()
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

// A check that returned and is run again within its keep time goes on with the
// place it had: ahead of a ticket taken in between, though the lock is free when
// that waiter arrives (mw-gq6.939).
func TestACheckRunAgainWithinItsKeepTimeHasItsPlaceAheadOfATicketTakenInBetween(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	if report, err := w.check(100 * time.Millisecond); err != nil || report.Waiting == "" {
		t.Fatalf("expected the first call to keep its place, got %v and %q", err, report.Waiting)
	}

	// Somebody joins the queue after the check went, and the holder lets go.
	gotAt := make(chan time.Time, 1)
	go func() {
		turn, err := w.gate.Take(context.Background(), "a close-out", nil)
		if err == nil {
			gotAt <- time.Now()
			time.Sleep(50 * time.Millisecond)
			turn.Holding.Release(context.Background())
		}
	}()
	for deadline := time.Now().Add(hangGuard); w.queuedGate() < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := w.queuedGate(); got != 2 {
		t.Fatalf("expected the kept ticket and the new one in the queue, got %d", got)
	}
	closeOut.Holding.Release(context.Background())
	// The lock is free, and the ticket in between does not take it: the check's
	// is the head though nobody is at it.
	select {
	case <-gotAt:
		t.Fatal("expected the ticket taken in between to wait behind the kept place")
	case <-quietFor(300 * time.Millisecond):
	}

	report, err := w.check(hangGuard)
	if err != nil {
		t.Fatalf("expected the second call to take its place and run, got %v\n%s", err, report)
	}
	ran := <-checks.at
	select {
	case got := <-gotAt:
		if got.Before(ran) {
			t.Errorf("expected the check to run before the ticket taken in between had the lock")
		}
	case <-time.After(hangGuard):
		t.Error("expected the ticket taken in between to have the lock once the check was done")
	}
	if got := w.queuedGate(); got != 0 {
		t.Errorf("expected no ticket left once both are done, got %d", got)
	}
}

// A check that keeps no place of its own (a background one, which waits as long
// as it is allowed) still takes up the place an earlier foreground check of the
// same story kept, and does not queue behind it, so that it does not wait for
// itself (mw-gq6.1196).
func TestACheckThatKeepsNoPlaceTakesUpThePlaceAForegroundCheckOfTheSameStoryKept(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	if report, err := w.check(100 * time.Millisecond); err != nil || report.Waiting == "" {
		t.Fatalf("expected the first call to keep its place, got %v and %q", err, report.Waiting)
	}
	closeOut.Holding.Release(context.Background())
	if got := w.queuedGate(); got != 1 {
		t.Fatalf("expected the kept place to be in the queue, got %d", got)
	}

	// The same story's check, asked to keep no place, with the lock free: it takes
	// the kept place, which is at the head, and runs.
	w.keep = 0
	report, err := w.check(hangGuard)
	if err != nil {
		t.Fatalf("expected the check to take the story's own kept place and run, got %v\n%s", err, report)
	}
	if checks.runs != 1 {
		t.Errorf("expected the tests to run once, they ran %d time(s)", checks.runs)
	}
	if got := w.queuedGate(); got != 0 {
		t.Errorf("expected no ticket left, got %d", got)
	}
}

// A place that is not run again is given up when its keep time has passed.
func TestAKeptPlaceIsGivenUpWhenItsKeepTimeHasPassed(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 150 * time.Millisecond
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.check(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	closeOut.Holding.Release(context.Background())
	time.Sleep(300 * time.Millisecond)
	// Nobody comes back for it: a close-out's gate takes the lock at once.
	ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
	defer cancel()
	turn, err := w.gate.Take(ctx, "a close-out", nil)
	if err != nil {
		t.Fatalf("expected a kept place past its time not to hold the queue, got %v", err)
	}
	turn.Holding.Release(context.Background())
}

// The merge slot a landing holds ends a foreground check the same way: one line,
// the place kept, exit 0 (mw-gq6.939).
func TestAForegroundWholeCheckThatCannotGetTheMergeSlotKeepsItsPlaceAndSaysToRunItAgain(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	landing, err := w.slots.Take(context.Background(), w.rigDir, "mw land on laptop, landing mw-y")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())

	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: 150 * time.Millisecond,
		KeepPlace: 10 * time.Minute, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	if err != nil || len(report.Refusals) != 0 {
		t.Fatalf("expected the check to end without a refusal or an error, got %v and %+v", err, report.Refusals)
	}
	for _, want := range []string{"the merge slot of millwright is still held by mw land on laptop, landing mw-y, since ", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again to go on waiting"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if checks.runs != 0 {
		t.Errorf("expected nothing to be run, the tests ran %d time(s)", checks.runs)
	}
}

// A host that stays busy ends the check the same way, with no place to keep: no
// queue stands behind a busy host (mw-gq6.939).
func TestAForegroundWholeCheckOnAHostThatStaysBusyEndsInOneLineToRunItAgain(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: 3 * time.Minute,
		KeepPlace: 10 * time.Minute,
		Load:      &apptest.FakeHostLoad{Readings: []application.LoadReading{busy()}},
		LoadPoll:  30 * time.Second,
		LoadWait:  func(context.Context, time.Duration) error { return nil },
		Host:      "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	if err != nil || len(report.Refusals) != 0 {
		t.Fatalf("expected the check to end without a refusal or an error, got %v and %+v", err, report.Refusals)
	}
	for _, want := range []string{"laptop is still at load 39.0 of 20 cores, since ", "run the same command again to go on waiting"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if checks.runs != 0 {
		t.Errorf("expected nothing to be run, the tests ran %d time(s)", checks.runs)
	}
}

// check is w.check with the call's budget and the rig's expected gate given
// (mw-gq6.940).
func (w *aWholeCheckBesideTheHostsGateLock) checkInACall(wait, budget, expected time.Duration) (application.CheckReport, error) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	return application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: w.checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: wait,
		GateNoticeEvery: 40 * time.Millisecond, KeepPlace: w.keep,
		CallBudget: budget, CallNow: w.clock.Now,
		GateExpected: func(_ context.Context, rig string) time.Duration { return expected },
		Host:         "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
}

// A foreground check that waited for the gate lock and got it too late for the
// rig's gate to end inside the Builder's call does not start the gate, which the
// call would cut off silently with the lock held: it keeps its place, says what
// the gate needs and what is left, and ends exit 0 (mw-gq6.940). Run again at
// once, the same command takes the place up and starts the gate.
//
// The call's clock is moved by hand (callClock): the lock is held for 1.5 s of
// it, the gate expected is 9 s of a 12 s call (11.25 s with its quarter more), so
// the check is late and the
// second call, which starts with all its budget, fits, whatever the host took
// time over (mw-gq6.983).
func TestAForegroundWholeCheckThatGetsTheLockTooLateForTheGateKeepsItsPlaceAndSaysToRunItAgain(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	closeOut, err := w.gate.Take(context.Background(), "mw-5r3p30.1028", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		w.clock.PassOnceQueued(1500*time.Millisecond, w.queuedGate)
		closeOut.Holding.Release(context.Background())
	}()

	report, err := w.checkInACall(time.Minute, 12*time.Second, 9*time.Second)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if len(report.Refusals) != 0 {
		t.Errorf("expected no refusal, got %+v", report.Refusals)
	}
	for _, want := range []string{"the gate needs about 9s and only ", " left in this call", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again", "`mw check mw-x.1 --background`"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if strings.Contains(report.Waiting, "\n") {
		t.Errorf("expected one line, got %q", report.Waiting)
	}
	if !strings.Contains(w.told.String(), report.Waiting) {
		t.Errorf("expected the line to be printed, got %q", w.told.String())
	}
	select {
	case <-checks.at:
		t.Fatal("expected the gate not to be started")
	default:
	}
	if got := w.queuedGate(); got != 1 {
		t.Errorf("expected the check's ticket to outlive the call, the queue holds %d", got)
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be given back, %q holds it", holder)
	}

	// A close-out's gate joins behind the kept place; the check run again at once
	// takes its place up and runs ahead of it, without queuing again.
	gotAt := make(chan time.Time, 1)
	go func() {
		turn, err := w.gate.Take(context.Background(), "a close-out", nil)
		if err == nil {
			gotAt <- time.Now()
			turn.Holding.Release(context.Background())
		}
	}()
	for deadline := time.Now().Add(hangGuard); w.queuedGate() < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := w.queuedGate(); got != 2 {
		t.Fatalf("expected the kept ticket and the close-out's in the queue, got %d", got)
	}
	select {
	case <-gotAt:
		t.Fatal("expected the close-out to wait behind the kept place")
	case <-quietFor(200 * time.Millisecond):
	}

	report, err = w.checkInACall(time.Minute, 12*time.Second, 9*time.Second)
	if err != nil || report.Waiting != "" {
		t.Fatalf("expected the second call to start the gate, got %v and %q\n%s", err, report.Waiting, report)
	}
	ran := <-checks.at
	if !strings.Contains(w.told.String(), "expected about 9s, ") || !strings.Contains(w.told.String(), " left in this call") {
		t.Errorf("expected the figures to be said when the gate starts, got %q", w.told.String())
	}
	select {
	case got := <-gotAt:
		if got.Before(ran) {
			t.Errorf("expected the check to run before the close-out had the lock")
		}
	case <-time.After(hangGuard):
		t.Error("expected the close-out to have the lock once the check was done")
	}
}

// checkInACallAfterACalmWait is checkInACall on a host that is busy at the first
// reading and calm at the next, the wait between them taking calmFor of real time
// (mw-gq6.945).
func (w *aWholeCheckBesideTheHostsGateLock) checkInACallAfterACalmWait(wait, budget, expected, calmFor time.Duration) (application.CheckReport, error) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	return application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: w.checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: wait,
		GateNoticeEvery: 40 * time.Millisecond, KeepPlace: w.keep,
		CallBudget: budget, CallNow: w.clock.Now,
		GateExpected: func(_ context.Context, rig string) time.Duration { return expected },
		Load:         &apptest.FakeHostLoad{Readings: []application.LoadReading{busy(), calm()}},
		LoadPoll:     time.Second,
		LoadWait:     func(_ context.Context, d time.Duration) error { w.clock.Pass(calmFor); return nil },
		Host:         "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
}

// The fit is decided when the gate truly starts: a check that won the gate lock
// with time to spare, and then waited for a calm host so long that the gate no
// longer ends inside the call, does not start the gate either. It gives the lock
// back, keeps its place and says to run the same command again (mw-gq6.945).
// Run again on a calm host, it takes its place up and starts the gate.
//
// The call's clock is moved by hand (callClock): the gate is expected to take
// 9 s of a 12 s call (11.25 s with its quarter more) and the calm wait takes
// 1.5 s of it, so the lock is won in
// time and the gate is late after the wait, and the second call fits, whatever
// the host took time over. Before mw-gq6.983 the times were real, and a host
// that took a second to start the second call made it late.
func TestAForegroundWholeCheckWhoseCalmWaitEatsTheFitKeepsItsPlaceAndSaysToRunItAgain(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute

	report, err := w.checkInACallAfterACalmWait(time.Minute, 12*time.Second, 9*time.Second, 1500*time.Millisecond)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if len(report.Refusals) != 0 {
		t.Errorf("expected no refusal, got %+v", report.Refusals)
	}
	for _, want := range []string{"the gate needs about 9s and only ", " left in this call", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again", "`mw check mw-x.1 --background`"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if strings.Contains(report.Waiting, "\n") {
		t.Errorf("expected one line, got %q", report.Waiting)
	}
	if !strings.Contains(w.told.String(), report.Waiting) {
		t.Errorf("expected the line to be printed, got %q", w.told.String())
	}
	select {
	case <-checks.at:
		t.Fatal("expected the gate not to be started")
	default:
	}
	if got := w.queuedGate(); got != 1 {
		t.Errorf("expected the check's ticket to outlive the call, the queue holds %d", got)
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be given back, %q holds it", holder)
	}

	// A close-out's gate joins behind the kept place; the check run again on a calm
	// host takes its place up and runs ahead of it.
	gotAt := make(chan time.Time, 1)
	go func() {
		turn, err := w.gate.Take(context.Background(), "a close-out", nil)
		if err == nil {
			gotAt <- time.Now()
			turn.Holding.Release(context.Background())
		}
	}()
	for deadline := time.Now().Add(hangGuard); w.queuedGate() < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-gotAt:
		t.Fatal("expected the close-out to wait behind the kept place")
	case <-quietFor(200 * time.Millisecond):
	}
	report, err = w.checkInACall(time.Minute, 12*time.Second, 9*time.Second)
	if err != nil || report.Waiting != "" {
		t.Fatalf("expected the second call to start the gate, got %v and %q\n%s", err, report.Waiting, report)
	}
	ran := <-checks.at
	select {
	case got := <-gotAt:
		if got.Before(ran) {
			t.Errorf("expected the check to run before the close-out had the lock")
		}
	case <-time.After(hangGuard):
		t.Error("expected the close-out to have the lock once the check was done")
	}
}

// The fit is judged by the call's clock (Check.CallNow) and by nothing else: a
// call whose clock runs 2 s on at each reading is late for a 9 s gate in a 12 s
// call, with the gate lock free and no wait at all, and a call whose clock does
// not move is never late however long the host takes (mw-gq6.983). This is how
// the tests above stand for a wait without sleeping through it: a loaded host
// that took a second over the second call of one of them made it late, and the
// test failed (seen once, on mw-gq6.692's landing).
func TestAForegroundWholeCheckIsLateByTheCallsClockAndNotByTheTimeTheHostTook(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	w.clock.step = 2 * time.Second

	report, err := w.checkInACall(time.Minute, 12*time.Second, 9*time.Second)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if !strings.Contains(report.Waiting, "the gate needs about 9s and only ") || !strings.Contains(report.Waiting, "your place 1 of 1 in the queue is kept for 10 minutes") {
		t.Errorf("expected the line to say the gate is late and the place is kept, got %q", report.Waiting)
	}
	select {
	case <-checks.at:
		t.Fatal("expected the gate not to be started")
	default:
	}

	// The same call on a clock that stands still, with the host taking a real
	// second over the gate lock first, is on time.
	w2 := newWholeCheckBesideTheGateLock(t, checks)
	holder, err := w2.gate.Take(context.Background(), "a close-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(1100 * time.Millisecond)
		holder.Holding.Release(context.Background())
	}()
	report, err = w2.checkInACall(time.Minute, 12*time.Second, 9*time.Second)
	if err != nil || report.Waiting != "" {
		t.Fatalf("expected a call whose clock stood still to start the gate, got %v and %q\n%s", err, report.Waiting, report)
	}
	<-checks.at
}

// A calm wait that leaves the gate room inside the call changes nothing: the gate
// is started, with the figures said (mw-gq6.945).
func TestAForegroundWholeCheckWhoseCalmWaitLeavesTheFitStartsTheGate(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	report, err := w.checkInACallAfterACalmWait(time.Minute, 10*time.Second, 3*time.Second, 1500*time.Millisecond)
	if err != nil || report.Waiting != "" {
		t.Fatalf("expected the gate to be started, got %v and %q\n%s", err, report.Waiting, report)
	}
	if checks.runs != 1 {
		t.Errorf("expected the tests to run once, ran %d", checks.runs)
	}
	if !strings.Contains(w.told.String(), "expected about 3s, ") {
		t.Errorf("expected the figures to be said when the gate starts, got %q", w.told.String())
	}
}

// A foreground whole check that cannot start a process of its own (no
// GateStarter) and whose rig has no figure for its gate here starts the gate in
// the call, as before, saying first that the call may cut it off (mw-gq6.1290):
// nothing says it will not fit. One whose gate usually takes a whole call or
// longer is not started: the call would surely cut it off, with nothing said and
// the gate lock held. It ends in one line, having run nothing, naming
// `mw check <story> --background`, which has no call to fit (mw-gq6.1354). One that
// can start a process runs the gate there (mw-gq6.1273,
// TestAForegroundCheckOnAGateLongerThanTheCall).
func TestAForegroundWholeCheckWhoseGateIsLongerThanAWholeCallStartsItAsBefore(t *testing.T) {
	t.Run("no figure: started in the call, as before", func(t *testing.T) {
		checks := &scriptedChecks{passes: []bool{true}}
		w := newWholeCheckBesideTheGateLock(t, checks)
		w.keep = 10 * time.Minute
		report, err := w.checkInACall(time.Minute, 10*time.Second, 0)
		if err != nil || report.Waiting != "" {
			t.Fatalf("expected the gate to be started, got %v and %q", err, report.Waiting)
		}
		if checks.runs != 1 {
			t.Errorf("expected the tests to run once, ran %d", checks.runs)
		}
		if !strings.Contains(w.told.String(), "--background") {
			t.Errorf("expected the call to say first that it may be cut off, and how to run it past the call, got %q", w.told.String())
		}
	})
	t.Run("figure past the call: refused in one line naming --background", func(t *testing.T) {
		checks := &scriptedChecks{passes: []bool{true}}
		w := newWholeCheckBesideTheGateLock(t, checks)
		w.keep = 10 * time.Minute
		_, err := w.checkInACall(time.Minute, 10*time.Second, time.Hour)
		if err == nil {
			t.Fatal("expected the check not to start a gate no call can fit")
		}
		for _, want := range []string{"did not start", "1h", "cannot start a process of its own", "nothing was run", "`mw check mw-x.1 --background`"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("expected the line to say %q, got %q", want, err.Error())
			}
		}
		if strings.Contains(err.Error(), "\n") {
			t.Errorf("expected one line, got %q", err.Error())
		}
		if checks.runs != 0 {
			t.Errorf("expected the tests not to run, ran %d", checks.runs)
		}
		if holder := w.gate.Holder(); holder != "" {
			t.Errorf("expected the gate lock to be free, %q holds it", holder)
		}
	})
}

// quickParts is a rig's gate in two parts that each pass at once, noting which
// ran. Neither is a slot-free runner, so both take the rig's merge slot.
type quickParts struct {
	mu  sync.Mutex
	ran []string
}

func (q *quickParts) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "lint"}, {Name: "unit", Command: "unit"}}
}

func (q *quickParts) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ran = append(q.ran, command)
	return application.Checked{Command: command, Passed: true}, nil
}

func (q *quickParts) ranCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.ran)
}

// aPartBesideTheMergeSlot is mw check --part N in a foreground call of budget,
// on a rig whose merge slot a landing may hold (mw-gq6.944).
type aPartBesideTheMergeSlot struct {
	slots   *rig.Slots
	rigDir  string
	parts   *quickParts
	records *mapRecords
	told    *lockedBuffer
	// clock is what Check.CallNow reads (mw-gq6.983).
	clock *callClock
}

func newPartBesideTheMergeSlot(t *testing.T) *aPartBesideTheMergeSlot {
	t.Helper()
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return &aPartBesideTheMergeSlot{
		slots:   rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond)),
		rigDir:  rigDir,
		parts:   &quickParts{},
		records: &mapRecords{},
		told:    &lockedBuffer{},
		clock:   newCallClock(),
	}
}

func (p *aPartBesideTheMergeSlot) checkPart(n int, wait, budget time.Duration, expected func(part int) time.Duration) (application.CheckReport, error) {
	return p.checkPartAfterAStart(n, wait, budget, 0, expected)
}

// checkPartAfterAStart is checkPart in a call whose command began startup before
// the check did (CallBegan), as a real call's start (reading the configuration, the
// story, the host's load) does.
func (p *aPartBesideTheMergeSlot) checkPartAfterAStart(n int, wait, budget, startup time.Duration, expected func(part int) time.Duration) (application.CheckReport, error) {
	var began time.Time
	if startup > 0 {
		began = p.clock.Now().Add(-startup)
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	return application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
		Slot: p.slots, Parts: p.parts, Records: p.records, Part: n, PartSlotWait: wait,
		KeepPlace:  10 * time.Minute,
		CallBudget: budget, CallNow: p.clock.Now, CallBegan: began,
		PartExpected: func(_ context.Context, _ string, part int) time.Duration {
			if expected == nil {
				return 0
			}
			return expected(part)
		},
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": p.rigDir},
		Out:  writerOf(p.told),
	}.Run(context.Background(), "mw-x.1")
}

func (p *aPartBesideTheMergeSlot) queued() int {
	return ticketsInPlace(rig.SlotPath(p.rigDir) + rig.SlotQueueSuffix)
}

// A part that waited for the merge slot and won it too late to end inside the
// Builder's call does not start: the call would cut it off silently with the slot
// held. It gives the slot back, keeps its place and says what is left (mw-gq6.944).
// Run again at once, it takes the place up and runs.
//
// The call's clock is moved by hand (callClock): the landing holds the slot for
// 3 s of it, the part is expected to take 10 s of a 12 s call, so it is late, and
// the second call, which starts with all its budget, fits, whatever the host took
// time over (mw-gq6.983).
func TestAForegroundPartThatGetsTheMergeSlotTooLateForItKeepsItsPlaceAndSaysToRunItAgain(t *testing.T) {
	p := newPartBesideTheMergeSlot(t)
	landing, err := p.slots.Take(context.Background(), p.rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		p.clock.PassOnceQueued(3*time.Second, p.queued)
		landing.Release(context.Background())
	}()

	expected := func(part int) time.Duration {
		if part == 2 {
			return 10 * time.Second
		}
		return 0
	}
	_, err = p.checkPart(2, time.Minute, 13*time.Second, expected)
	if err == nil {
		t.Fatal("expected a part that did not start to say so")
	}
	for _, want := range []string{"part 2 of 2 (unit) did not start", "needs about 10s and only ", " left in this call", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same part again with `mw check mw-x.1 --part 2` to start it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err.Error())
	}
	if p.parts.ranCount() != 0 {
		t.Errorf("expected the part not to be started, it ran %d time(s)", p.parts.ranCount())
	}
	if got := p.queued(); got != 1 {
		t.Errorf("expected the part's ticket to outlive the call, the queue holds %d", got)
	}
	if _, err := p.checkPart(2, time.Minute, 13*time.Second, expected); err != nil {
		t.Fatalf("expected the second call to run the part, got %v", err)
	}
	if p.parts.ranCount() != 1 {
		t.Errorf("expected the part to run once, it ran %d time(s)", p.parts.ranCount())
	}
	if got := p.queued(); got != 0 {
		t.Errorf("expected the place to be used up by the run, the queue holds %d", got)
	}
}

// A part whose usual time and quarter more are just under the call's budget, but
// not under what the call's start leaves of it, fits no call: every fresh call is late for it by the start. It is
// refused once, with its place kept and the way to run it again said, and the
// call that runs it again starts it instead of refusing it for ever, since no
// fresh call would leave it more time (mw-gq6.1324).
func TestAPartJustUnderTheCallStarts(t *testing.T) {
	p := newPartBesideTheMergeSlot(t)
	expected := func(part int) time.Duration {
		if part == 2 {
			return 11 * time.Second
		}
		return 0
	}
	// 14 s of call, 2 s taken by its start: 12 s are left to a part of 11 s, which
	// needs 13.75 s with its quarter more.
	if _, err := p.checkPartAfterAStart(2, time.Minute, 14*time.Second, 2*time.Second, expected); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("expected the first call to refuse the part as late, got %v", err)
	}
	if p.parts.ranCount() != 0 {
		t.Fatalf("expected the part not to run in the first call, it ran %d time(s)", p.parts.ranCount())
	}
	if _, err := p.checkPartAfterAStart(2, time.Minute, 14*time.Second, 2*time.Second, expected); err != nil {
		t.Fatalf("expected the second call, as late as the first, to start the part, got %v", err)
	}
	if p.parts.ranCount() != 1 {
		t.Errorf("expected the part to run once, it ran %d time(s)", p.parts.ranCount())
	}
	if got := p.queued(); got != 0 {
		t.Errorf("expected the place to be used up by the run, the queue holds %d", got)
	}
}

// A part that fits what is left of the call, or has no figure, is started as it
// always was. One whose time is a whole call or more is run by a process of its
// own, or ends in one line when the check has none to start
// (TestAForegroundPartThatTakesTheSlotAndNoWayToDetachEndsInOneLine).
func TestAForegroundPartThatFitsOrHasNoFigureIsStarted(t *testing.T) {
	for name, expected := range map[string]time.Duration{
		"fits":      2 * time.Second,
		"no figure": 0,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPartBesideTheMergeSlot(t)
			_, err := p.checkPart(1, time.Minute, 10*time.Second, func(int) time.Duration { return expected })
			if err != nil {
				t.Fatalf("expected the part to be started, got %v", err)
			}
			if p.parts.ranCount() != 1 {
				t.Errorf("expected the part to run once, it ran %d time(s)", p.parts.ranCount())
			}
			if expected > 0 && expected < 10*time.Second && !strings.Contains(p.told.String(), "expected about 2s, ") {
				t.Errorf("expected the figures to be said when the part starts, got %q", p.told.String())
			}
		})
	}
}

// A part's time is kept, by part number and host, for the next fit test to read
// (mw-gq6.944): not for a part that failed, whose time says nothing of a good run.
func TestAPartThatPassedKeepsItsTimeByPartNumberAndHost(t *testing.T) {
	p := newPartBesideTheMergeSlot(t)
	// Every read of the call's clock moves it a second, so the part's seconds are
	// the clock's and not the host's (mw-gq6.1217).
	p.clock.step = time.Second
	if _, err := p.checkPart(2, time.Minute, 0, nil); err != nil {
		t.Fatal(err)
	}
	text, err := p.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartTimeFileName(1, 2))
	if err != nil {
		t.Fatalf("expected the part's time to be kept: %v", err)
	}
	got, ok := application.ReadPartTime("mw-x.1", text)
	if !ok {
		t.Fatalf("expected the record to be read back, got %q", text)
	}
	if got.Part != 2 || got.Host != "laptop" || got.Rig != "millwright" || got.Story != "mw-x.1" || got.At.IsZero() {
		t.Errorf("expected part 2 of millwright on laptop with a time, got %+v", got)
	}
	if got.Seconds < 1 || got.Seconds != float64(int(got.Seconds)) {
		t.Errorf("expected the seconds the part took to be read off the call's clock, whole seconds from its steps, got %v", got.Seconds)
	}
}

func TestAPartsExpectedTimeIsTheMedianOfItsLastRunsOnTheHostAlone(t *testing.T) {
	at := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	run := func(host string, part int, secs float64, mins int) application.PartTime {
		return application.PartTime{Story: "mw-x", Rig: "millwright", Host: host, Part: part, At: at.Add(time.Duration(mins) * time.Minute), Seconds: secs}
	}
	history := []application.PartTime{
		run("desktop", 2, 100, 1), run("desktop", 2, 300, 2), run("desktop", 2, 200, 3),
		run("desktop", 1, 10, 4), run("laptop", 2, 999, 5),
	}
	s := application.BenchmarkSettings{}
	if got := application.GatePartExpectedFor(history, "millwright", "desktop", 2, s); got != 200*time.Second {
		t.Errorf("expected the median of part 2's three runs on the desktop, 200s, got %s", got)
	}
	if got := application.GatePartExpectedFor(history, "millwright", "desktop", 1, s); got != 10*time.Second {
		t.Errorf("expected part 1's own time, got %s", got)
	}
	if got := application.GatePartExpectedFor(history, "millwright", "desktop", 3, s); got != 0 {
		t.Errorf("expected no figure for a part never run, got %s", got)
	}
	if got := application.GatePartExpectedFor(history, "other", "desktop", 2, s); got != 0 {
		t.Errorf("expected no figure for another rig, got %s", got)
	}
	// Only the last UsualGates runs count.
	if got := application.GatePartExpectedFor(history, "millwright", "desktop", 2, application.BenchmarkSettings{UsualGates: 2}); got != 250*time.Second {
		t.Errorf("expected the median of the last two runs, 250s, got %s", got)
	}
}

// The wait for the host's gate lock is bounded by the check's clock (Check.CallNow)
// and not by the real time: with an hour of wait and the lock held, a clock moved
// past the hour ends the wait at once, with no sleep (mw-gq6.1142).
func TestAWholeChecksWaitForTheGateLockEndsWhenTheChecksClockPassesItsBound(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	holder, err := w.gate.Take(context.Background(), "mw-gq6.1142-holder", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Holding.Release(context.Background())
	go func() {
		for deadline := time.Now().Add(hangGuard); w.queuedGate() < 1 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		w.clock.Pass(2 * time.Hour)
	}()

	started := time.Now()
	report, err := w.checkInACall(time.Hour, time.Hour, 0)
	if err == nil {
		t.Fatalf("expected the check not to pass while the gate lock was held\n%s", report)
	}
	// An hour of wait, ended by a clock moved two hours on: it ended on the clock
	// and not on the real hour if it took far less than the hour, however long a
	// loaded host took over it (mw-gq6.1376).
	if took := time.Since(started); took > 30*time.Minute {
		t.Errorf("expected the wait to end when the check's clock passed its bound, it took %s of real time", took)
	}
	refusal := slotRefusalOf(report)
	if refusal == nil {
		t.Fatalf("expected a refusal that the tests were not run, got %+v", report.Refusals)
	}
	for _, want := range []string{"did not start", "gate lock", "mw-gq6.1142-holder", "nothing was run"} {
		if !strings.Contains(refusal.Why, want) {
			t.Errorf("expected the line to say %q, got %q", want, refusal.Why)
		}
	}
	if checks.runs != 0 {
		t.Errorf("expected the tests not to have run, they ran %d time(s)", checks.runs)
	}
}

// The same for the rig's merge slot, the other wait takeForTests makes.
func TestAWholeChecksWaitForTheMergeSlotEndsWhenTheChecksClockPassesItsBound(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	told := &lockedBuffer{}
	w.slots = rig.NewSlots(rig.WithSlotPoll(5*time.Millisecond), rig.WithSlotNoticeEvery(10*time.Millisecond),
		rig.WithSlotNotice(func(said string) { told.WriteString(said) }))
	landing, err := w.slots.Take(context.Background(), w.rigDir, "mw land, landing a batch")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())
	go func() {
		for deadline := time.Now().Add(hangGuard); told.String() == "" && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		w.clock.Pass(2 * time.Hour)
	}()

	started := time.Now()
	report, err := w.checkInACall(time.Hour, time.Hour, 0)
	if err == nil {
		t.Fatalf("expected the check not to pass while the merge slot was held\n%s", report)
	}
	// An hour of wait, ended by a clock moved two hours on: it ended on the clock
	// and not on the real hour if it took far less than the hour, however long a
	// loaded host took over it (mw-gq6.1376).
	if took := time.Since(started); took > 30*time.Minute {
		t.Errorf("expected the wait to end when the check's clock passed its bound, it took %s of real time", took)
	}
	refusal := slotRefusalOf(report)
	if refusal == nil {
		t.Fatalf("expected a refusal that the tests were not run, got %+v", report.Refusals)
	}
	if !strings.Contains(refusal.Why, "merge slot") || !strings.Contains(refusal.Why, "nothing was run") {
		t.Errorf("expected the line to name the merge slot and that nothing was run, got %q", refusal.Why)
	}
	if checks.runs != 0 {
		t.Errorf("expected the tests not to have run, they ran %d time(s)", checks.runs)
	}
}

// slowStartTracker is the work tracker of a host at load 43: reading the story is
// the first thing a check does and each tracker call waits for the host to be
// quiet (mw-gq6.1251), so the call's clock has moved by the time the check knows
// which story it is checking.
type slowStartTracker struct {
	*apptest.FakeTracker
	clock *callClock
	took  time.Duration
}

func (s slowStartTracker) ShowStory(ctx context.Context, id string) (application.StoryDetail, error) {
	s.clock.Pass(s.took)
	return s.FakeTracker.ShowStory(ctx, id)
}

// checkAfterASlowStart is a foreground whole check whose first read of the story
// takes slow of the call's clock, with the call's budget and the wait limit both
// the default 540 seconds, as mw check gives a Builder's call.
func (w *aWholeCheckBesideTheHostsGateLock) checkAfterASlowStart(slow, expected time.Duration) (application.CheckReport, error) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	var gateExpected func(context.Context, string) time.Duration
	if expected > 0 {
		gateExpected = func(context.Context, string) time.Duration { return expected }
	}
	return application.Check{
		Tracker: slowStartTracker{FakeTracker: tracker, clock: w.clock, took: slow}, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: w.checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: application.CheckPartSlotWait,
		GateNoticeEvery: 40 * time.Millisecond, KeepPlace: application.CheckKeepPlace,
		CallBudget: application.CheckCallBudget, CallNow: w.clock.Now, GateExpected: gateExpected,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
}

// A foreground check on a host so loaded that reading the story took two minutes
// of the call spends its wait out of what the call has left, not out of a nine
// minutes that began when the story was read: the wait is one deadline from the
// start of the call, so it ends in the place-kept line inside the tool's 600
// seconds and not in the tool's silence (mw-gq6.1251, which mw-gq6.939's fix did
// not hold for).
func TestAForegroundCheckEndsItsWaitInsideTheCallsBudgetOnASlowStart(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	closeOut, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	released := make(chan struct{})
	go func() {
		defer close(released)
		// The clock is 120 s on when the check has read the story: 430 s more is
		// 550 s into a call whose budget is 540 s.
		w.clock.PassOnceQueued(430*time.Second, w.queuedGate)
		// A wait that is not bounded by the call's start goes on; the lock is
		// given back only so that such a check ends and the test can say so.
		select {
		case <-done:
		case <-time.After(hangGuard):
		}
		closeOut.Holding.Release(context.Background())
	}()

	report, err := w.checkAfterASlowStart(120*time.Second, 0)
	close(done)
	<-released
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if checks.runs != 0 {
		t.Fatalf("expected the wait to end at the call's budget with nothing run, the tests ran %d time(s)\n%s", checks.runs, report)
	}
	for _, want := range []string{"gate lock is still held by", "mw-gq6.894", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again to go on waiting"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
}

// The gate's fit to the call is judged from the start of the call too: a gate
// expected to take 420 s does not fit what is left of a 540 s call after a start
// that took 150 s, and is not started (mw-gq6.1251).
func TestAForegroundCheckDoesNotStartAGateThatDoesNotFitWhatASlowStartLeftOfTheCall(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	report, err := w.checkAfterASlowStart(150*time.Second, 420*time.Second)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if checks.runs != 0 {
		t.Fatalf("expected the gate not to start with 6m30s of the call left for a gate of 7m, the tests ran %d time(s)\n%s", checks.runs, report)
	}
	for _, want := range []string{"the gate needs about 7m and only ", " left in this call", "run the same command again"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
}

// loggedRecords is a place for the check's log: the records, with a path for the
// log file.
type loggedRecords struct{ *mapRecords }

func (l loggedRecords) RunFile(story, name string) string { return story + "/" + name }

// A check the tool kills while it waits leaves its log: the line that says it
// began and each line the wait said are in runs/<story>/check-<attempt>.log as
// they are printed, not only when the check ends (mw-gq6.1251).
func TestAForegroundCheckWritesItsLogWhileItWaitsAndNotOnlyWhenItEnds(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	closeOut, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	logs := loggedRecords{&mapRecords{}}
	var midWait string
	go func() {
		for deadline := time.Now().Add(hangGuard); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if text, err := logs.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1)); err == nil && strings.Contains(text, "still waiting for laptop's gate lock") {
				midWait = text
				break
			}
		}
		w.clock.Pass(time.Hour)
	}()

	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, Logs: logs, PartSlotWait: application.CheckPartSlotWait,
		GateNoticeEvery: 40 * time.Millisecond, KeepPlace: application.CheckKeepPlace,
		CallBudget: application.CheckCallBudget, CallNow: w.clock.Now,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	closeOut.Holding.Release(context.Background())
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	if midWait == "" {
		t.Fatal("expected the log to say, while the check still waited, that it was waiting")
	}
	for _, want := range []string{"check of mw-x.1 (attempt 1) began on laptop at ", "held by mw-gq6.894"} {
		if !strings.Contains(midWait, want) {
			t.Errorf("expected the log, read while the check waited, to say %q, got %q", want, midWait)
		}
	}
	final, _ := logs.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1))
	if !strings.HasPrefix(final, "check of mw-x.1 (attempt 1) began on laptop") || !strings.Contains(final, report.Waiting) {
		t.Errorf("expected the log at the end to hold the whole check, got %q", final)
	}
}

// The wait for a calm host counts the steps it slept, and the reads and the late
// wakes of a host at load 43 are not among them: a call whose deadline has passed
// by its clock ends the wait after the step that passed it, not after the steps
// the count still owes (mw-gq6.1251).
func TestAForegroundCheckEndsItsCalmWaitWhenTheCallsClockSaysTheDeadlinePassed(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{true}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	var slept int
	report, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: w.slots, GateLock: w.gate, Records: w.records, PartSlotWait: 3 * time.Minute,
		KeepPlace: application.CheckKeepPlace, CallBudget: 3 * time.Minute, CallNow: w.clock.Now,
		Load:     &apptest.FakeHostLoad{Readings: []application.LoadReading{busy()}},
		LoadPoll: 30 * time.Second,
		// Each sleep takes the whole call, though the count says 30 seconds.
		LoadWait: func(context.Context, time.Duration) error { slept++; w.clock.Pass(5 * time.Minute); return nil },
		Host:     "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	if err != nil || len(report.Refusals) != 0 {
		t.Fatalf("expected the check to end without a refusal or an error, got %v and %+v", err, report.Refusals)
	}
	if slept != 1 {
		t.Errorf("expected one sleep, which passed the call's deadline, got %d", slept)
	}
	if !strings.Contains(report.Waiting, "run the same command again to go on waiting") || checks.runs != 0 {
		t.Errorf("expected the check to end in the run-again line with nothing run, got %q and %d run(s)", report.Waiting, checks.runs)
	}
}

// gateTakingTheCall is the rig's gate on a host where it usually takes longer
// than a whole call (cloud8's 12m47s against the call's 540 s, mw-gq6.1273): a run
// moves the call's clock on by took, as the tool's own clock would move. It is the
// gate as the call would run it; the process the call starts runs heldGate.
type gateTakingTheCall struct {
	clock *callClock
	took  time.Duration
	mu    sync.Mutex
	runs  int
}

func (g *gateTakingTheCall) Run(context.Context, string, string) (application.Checked, error) {
	g.mu.Lock()
	g.runs++
	g.mu.Unlock()
	g.clock.Pass(g.took)
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

func (g *gateTakingTheCall) ranCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs
}

// heldGate is the rig's gate as the process of a whole check runs it, which the
// test holds: a run says it has started and stays until the test lets it go,
// passing or failing as the test says.
type heldGate struct {
	mu      sync.Mutex
	runs    int
	passed  bool
	started chan struct{}
	release chan struct{}
}

func newHeldGate(passed bool) *heldGate {
	return &heldGate{passed: passed, started: make(chan struct{}, 8), release: make(chan struct{})}
}

func (h *heldGate) Run(context.Context, string, string) (application.Checked, error) {
	h.mu.Lock()
	h.runs++
	h.mu.Unlock()
	h.started <- struct{}{}
	<-h.release
	out := "ok\n"
	if !h.passed {
		out = "--- FAIL: TestSomething\n"
	}
	return application.Checked{Command: "make test", Passed: h.passed, Output: out}, nil
}

func (h *heldGate) ranCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runs
}

// gateStarter stands in for the process mw starts a whole check in: it runs the
// same Check as a gate worker in a goroutine, which outlives the call that asked.
type gateStarter struct{ workerStarter }

func (s *gateStarter) Start(ctx context.Context, story, logPath string) (int, error) {
	return s.workerStarter.Start(ctx, story, 0, logPath, false)
}

func (s *gateStarter) wait() {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

// aForegroundCheckOnAGateLongerThanTheCall is mw check with no --part, in a
// Builder's call of the default 540 s, of a rig whose gate usually takes 12m47s on
// this host: the call is the front, the process it starts is the same Check with
// GateWorker set, and the call's clock is moved by hand (mw-gq6.1273).
type aForegroundCheckOnAGateLongerThanTheCall struct {
	w       *aWholeCheckBesideTheHostsGateLock
	inCall  *gateTakingTheCall
	gate    *heldGate
	starter *gateStarter
	records *logRecords
	landing *movableTip
	check   func() (application.CheckReport, error)
	// expected is the figure GateExpected gives, cloud8's usual gate unless a test
	// says another (0 is a host with no figure for the rig's gate).
	expected time.Duration
	// noStarter takes the process away: the check cannot start one of its own.
	noStarter bool
	// tracker is the one tracker of every call and of the process, when a test
	// says one; else each has its own aStoryOnTheLaptop.
	tracker *apptest.FakeTracker
}

const cloud8sUsualGate = 12*time.Minute + 47*time.Second

func newForegroundCheckOnAGateLongerThanTheCall(t *testing.T, passed bool) *aForegroundCheckOnAGateLongerThanTheCall {
	t.Helper()
	w := newWholeCheckBesideTheGateLock(t, nil)
	f := &aForegroundCheckOnAGateLongerThanTheCall{
		w:        w,
		inCall:   &gateTakingTheCall{clock: w.clock, took: cloud8sUsualGate},
		gate:     newHeldGate(passed),
		starter:  &gateStarter{},
		records:  &logRecords{dir: t.TempDir()},
		expected: cloud8sUsualGate,
		landing:  &movableTip{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, tip: "abc1234"},
	}
	landing := f.landing
	build := func(worker bool, out io.Writer) application.Check {
		k := application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: landing,
			Slot: w.slots, GateLock: w.gate, Records: f.records, Logs: f.records,
			SpecsPoll: 5 * time.Millisecond, GateNoticeEvery: 10 * time.Millisecond,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": w.rigDir}, Out: out,
		}
		if f.tracker != nil {
			k.Tracker = f.tracker
		}
		if worker {
			// mw check <story> --gate-worker --wait 40m: not kept to a call.
			k.Checks, k.GateWorker = f.gate, true
			k.PartSlotWait, k.HandBackAtOnce = 40*time.Minute, true
		} else {
			k.Checks = f.inCall
			if !f.noStarter {
				k.GateStarter = f.starter
			}
			k.PartSlotWait, k.KeepPlace = application.CheckPartSlotWait, application.CheckKeepPlace
			k.CallBudget, k.CallNow = application.CheckCallBudget, w.clock.Now
			k.GateExpected = func(context.Context, string) time.Duration { return f.expected }
		}
		return k
	}
	f.starter.run = func() {
		said := &lockedBuffer{}
		_, _ = build(true, writerOf(said)).Run(context.Background(), "mw-x.1")
		_, _ = f.records.PutRunFile(context.Background(), "mw-x.1", application.CheckGateOutFileName(1), said.String())
	}
	f.check = func() (application.CheckReport, error) {
		return build(false, writerOf(w.told)).Run(context.Background(), "mw-x.1")
	}
	return f
}

// A foreground whole check on a host whose usual gate is longer than the call's
// whole budget does not run the gate inside the call, which the tool cuts off at
// 600 s with no words, no log and the gate lock held (mw-gq6.1273, seen by
// mw-gq6.1251 on cloud8: "gate expected about 12m47s, 8m50s left in this call"). It
// runs the check as a process of its own that outlives the call, ends the call
// inside its budget in one line naming where the verdict and the output will be,
// and the same command, run again, reads the verdict without running the gate
// again; the log it keeps then is the passed check mw next trusts.
func TestAForegroundCheckOnAGateLongerThanTheCall(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	began := f.w.clock.Now()
	// The whole of the call's budget passes while the gate runs.
	go func() {
		<-f.gate.started
		f.w.clock.Pass(application.CheckCallBudget)
	}()
	report, err := f.check()
	if spent := f.w.clock.Now().Sub(began); spent >= 590*time.Second {
		t.Fatalf("expected the call to end before 590 s, it ran %s with the gate run in it %d time(s) (%v)\n%s", spent, f.inCall.ranCount(), err, report)
	}
	if err != nil || len(report.Refusals) != 0 {
		t.Fatalf("expected a call that ended on a running gate to end without an error or a refusal, got %v %+v\n%s", err, report.Refusals, report)
	}
	if f.inCall.ranCount() != 0 || f.starter.startedCount() != 1 {
		t.Fatalf("expected the gate run by one process of its own and not in the call, ran %d in the call, %d process(es)", f.inCall.ranCount(), f.starter.startedCount())
	}
	for _, want := range []string{
		"still running on laptop as a process of its own", "usually about 12m47s",
		f.records.RunFile("mw-x.1", application.CheckGateResultFileName(1)),
		f.records.RunFile("mw-x.1", application.CheckGateOutFileName(1)),
		"`mw check mw-x.1`, run again, waits for it and reads the verdict without running the rig's gate again",
	} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if strings.Contains(report.Waiting, "\n") {
		t.Errorf("expected one line, got %q", report.Waiting)
	}
	if log, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1)); !strings.Contains(log, report.Waiting) {
		t.Errorf("expected the check's log to hold the line, got %q", log)
	}

	// The gate ends after the call; the same command, run again, reads it.
	close(f.gate.release)
	f.starter.wait()
	report, err = f.check()
	if err != nil || !report.Passed() || report.Tip != "abc1234" {
		t.Fatalf("expected the check run again to pass at abc1234 on what the process kept, got %v (tip %q)\n%s", err, report.Tip, report)
	}
	if f.inCall.ranCount() != 0 || f.gate.ranCount() != 1 || f.starter.startedCount() != 1 {
		t.Errorf("expected the gate run once, by the one process, got %d in the call, %d by %d process(es)", f.inCall.ranCount(), f.gate.ranCount(), f.starter.startedCount())
	}
	log, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1))
	if got := application.CheckedTip(log); got != "abc1234" {
		t.Errorf("expected the check's log to be the passed check at abc1234 that mw next trusts, got tip %q of %q", got, log)
	}
}

// A foreground whole check on a host with no figure for its rig's gate (a new host,
// or one with no bench rows) is never cut off silently either (mw-gq6.1290). It
// can start a process of its own, and then the gate runs there and outlives the
// call, as a gate known to be long does; it cannot, and then it says in one line,
// before the gate starts, that how long the gate takes is not known here and how
// to run it so that it outlives the call.
func TestAForegroundWholeCheckWithNoFigureForItsGateIsNotCutOffWithTheCall(t *testing.T) {
	t.Run("it can start a process of its own", func(t *testing.T) {
		f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
		f.expected = 0
		go func() {
			<-f.gate.started
			f.w.clock.Pass(application.CheckCallBudget)
		}()
		report, err := f.check()
		if err != nil || len(report.Refusals) != 0 {
			t.Fatalf("expected a call that ended on a running gate to end without an error or a refusal, got %v %+v\n%s", err, report.Refusals, report)
		}
		if f.inCall.ranCount() != 0 || f.starter.startedCount() != 1 {
			t.Fatalf("expected the gate run by one process of its own and not in the call, ran %d in the call, %d process(es)", f.inCall.ranCount(), f.starter.startedCount())
		}
		if !strings.Contains(report.Waiting, "still running on laptop as a process of its own") || strings.Contains(report.Waiting, "usually about") {
			t.Errorf("expected the line to say the process goes on and name no usual time, got %q", report.Waiting)
		}
		if !strings.Contains(f.w.told.String(), "no figure for the rig's gate on laptop") {
			t.Errorf("expected the call to say that the gate's length is not known, got %q", f.w.told.String())
		}
		close(f.gate.release)
		f.starter.wait()
		report, err = f.check()
		if err != nil || !report.Passed() || report.Tip != "abc1234" {
			t.Fatalf("expected the check run again to pass at abc1234 on what the process kept, got %v (tip %q)\n%s", err, report.Tip, report)
		}
		if f.inCall.ranCount() != 0 || f.gate.ranCount() != 1 {
			t.Errorf("expected the gate run once, by the process, got %d in the call, %d by it", f.inCall.ranCount(), f.gate.ranCount())
		}
	})
	t.Run("it cannot", func(t *testing.T) {
		f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
		f.expected, f.noStarter = 0, true
		report, err := f.check()
		if err != nil || report.Waiting != "" {
			t.Fatalf("expected the gate to be started as it always was, got %v and %q", err, report.Waiting)
		}
		if f.inCall.ranCount() != 1 {
			t.Fatalf("expected the gate run once in the call, ran %d", f.inCall.ranCount())
		}
		told := f.w.told.String()
		line := ""
		for _, l := range strings.Split(told, "\n") {
			if strings.Contains(l, "no figure for the rig's gate on laptop") {
				line = l
			}
		}
		if line == "" {
			t.Fatalf("expected one line saying the gate's length is not known here, got %q", told)
		}
		for _, want := range []string{"not known", "mw check mw-x.1 --background", "outlive"} {
			if !strings.Contains(line, want) {
				t.Errorf("expected the line to say %q, got %q", want, line)
			}
		}
	})
}

// A process that ran the gate and failed it gives the call run again its verdict:
// the tests' refusal, with nothing started or run again.
func TestAForegroundCheckOnAGateLongerThanTheCallReadsAFailedVerdict(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, false)
	go func() {
		<-f.gate.started
		f.w.clock.Pass(application.CheckCallBudget)
	}()
	if report, err := f.check(); err != nil || report.Waiting == "" {
		t.Fatalf("expected the call to end on the running gate, got %v\n%s", err, report)
	}
	close(f.gate.release)
	f.starter.wait()
	report, err := f.check()
	if err == nil || len(report.Refusals) == 0 {
		t.Fatalf("expected the failed gate to be the call's refusal, got %v\n%s", err, report)
	}
	if !strings.Contains(report.String(), "--- FAIL: TestSomething") {
		t.Errorf("expected the refusal to say what the tests printed, got %s", report)
	}
	if f.inCall.ranCount() != 0 || f.gate.ranCount() != 1 || f.starter.startedCount() != 1 {
		t.Errorf("expected nothing run or started again, got %d in the call, %d by %d process(es)", f.inCall.ranCount(), f.gate.ranCount(), f.starter.startedCount())
	}
}

// A foreground whole check waited behind another gate and then started a gate of
// about 8m17s with 8m37s left in the call: the host was loaded, the gate ran
// longer than usual, and the 600 s tool call was cut off with no last line
// (mw-gq6.2134, seen by mw-gq6.2128 on the Yoga). A gate whose usual time and a
// quarter more does not fit a whole call runs as a process of its own.
func TestCheckDoesNotStartAGateWithoutAMarginInTheCall(t *testing.T) {
	const usual = 8*time.Minute + 17*time.Second
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	f.expected, f.inCall.took = usual, application.CheckCallBudget
	other, err := f.w.gate.Take(context.Background(), "a close-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		// The wait for the other gate leaves 8m37s of the call.
		f.w.clock.PassOnceQueued(application.CheckCallBudget-usual-20*time.Second, f.w.queuedGate)
		other.Holding.Release(context.Background())
		<-f.gate.started
		f.w.clock.Pass(application.CheckCallBudget)
	}()

	report, err := f.check()
	if err != nil || len(report.Refusals) != 0 {
		t.Fatalf("expected the call to end without an error or a refusal, got %v %+v\n%s", err, report.Refusals, report)
	}
	if f.inCall.ranCount() != 0 || f.starter.startedCount() != 1 {
		t.Fatalf("expected the gate not to be started in the call and one process of its own, ran %d in the call, %d process(es)\n%s", f.inCall.ranCount(), f.starter.startedCount(), f.w.told.String())
	}
	if !strings.Contains(report.Waiting, "still running on laptop as a process of its own") {
		t.Errorf("expected the line to say the process goes on, got %q", report.Waiting)
	}
	close(f.gate.release)
	f.starter.wait()
	if report, err = f.check(); err != nil || !report.Passed() {
		t.Fatalf("expected the check run again to pass on what the process kept, got %v\n%s", err, report)
	}
}

// heldForSoLongOfTheCall holds the gate lock while a check in a call of the
// default budget waits for it, and gives it back once spent of the call has
// passed.
func heldForSoLongOfTheCall(t *testing.T, w *aWholeCheckBesideTheHostsGateLock, spent time.Duration) {
	t.Helper()
	other, err := w.gate.Take(context.Background(), "a close-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		w.clock.PassOnceQueued(spent, w.queuedGate)
		other.Holding.Release(context.Background())
	}()
}

// A gate that would end inside a fresh call with a quarter over, but not inside
// what is left of this one, is late: the place is kept, and the same check run
// again starts it (mw-gq6.2134).
func TestAGateWithoutAMarginLeftInTheCallIsLateAndStartsInAFreshCall(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	// 4m30s of the call are left for a gate of 4m.
	heldForSoLongOfTheCall(t, w, application.CheckCallBudget-4*time.Minute-30*time.Second)

	report, err := w.checkInACall(application.CheckPartSlotWait, application.CheckCallBudget, 4*time.Minute)
	if err != nil {
		t.Fatalf("expected a check that kept its place to end without an error, got %v\n%s", err, report)
	}
	for _, want := range []string{"the gate needs about 4m and only 4m30s is left in this call", "a quarter more", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again"} {
		if !strings.Contains(report.Waiting, want) {
			t.Errorf("expected the line to say %q, got %q", want, report.Waiting)
		}
	}
	if len(checks.at) != 0 {
		t.Fatal("expected the gate not to be started")
	}

	report, err = w.checkInACall(application.CheckPartSlotWait, application.CheckCallBudget, 4*time.Minute)
	if err != nil || report.Waiting != "" || len(checks.at) != 1 {
		t.Fatalf("expected the second call to start the gate, got %v and %q\n%s", err, report.Waiting, report)
	}
}

// A gate with more than a quarter of its usual time over starts in the call, as
// it did (mw-gq6.2134).
func TestAGateWithAMarginLeftInTheCallStartsInIt(t *testing.T) {
	checks := &ranAt{at: make(chan time.Time, 4)}
	w := newWholeCheckBesideTheGateLock(t, checks)
	w.keep = 10 * time.Minute
	heldForSoLongOfTheCall(t, w, application.CheckCallBudget-8*time.Minute)

	report, err := w.checkInACall(application.CheckPartSlotWait, application.CheckCallBudget, 4*time.Minute)
	if err != nil || report.Waiting != "" || len(checks.at) != 1 {
		t.Fatalf("expected the gate to be started in the call, got %v and %q\n%s", err, report.Waiting, report)
	}
}

// mw-gq6.1275: a lampas batch gate held the laptop's gate lock for as long as its
// vitest ran (39 to 46 minutes), and every other rig's check waited behind it for
// 40 minutes to 1h27m, past any call of a Builder's. A gate on a rig whose gate is
// named as parts on the host took the lock part by part, so that a check of another
// rig waiting for the lock had its turn between two parts. Since mw-gq6.1450 only a
// single story's close-out gate does (mw-gq6.1301): a batch takes precedence and
// keeps the lock across its parts.

// aTurnWithin is N: the most a check of another rig waits for the gate lock behind
// a story's close-out gate that holds it far longer, here six 7-minute shards, 42
// minutes.
const aTurnWithin = 10 * time.Minute

// shardedGate is lampas's gate on the check's clock: as one line, the whole gate
// in one run of 42 minutes; as parts, six shards of 7 minutes. The first run of
// either ends only once a check of another rig is queued for the gate lock.
type shardedGate struct {
	clock  *callClock
	queued func() int
	shard  time.Duration
	shards int

	// failAt, when it is not 0, is the part that fails.
	failAt int

	// began is closed when the gate's first run starts: the gate then holds the
	// lock, and a test waits for it on this and not by a real deadline.
	began chan struct{}

	mu        sync.Mutex
	ran       []string
	wholeRuns int
}

func newShardedGate(clock *callClock, queued func() int, shard time.Duration, shards int) *shardedGate {
	return &shardedGate{clock: clock, queued: queued, shard: shard, shards: shards, began: make(chan struct{})}
}

func (s *shardedGate) pass(d time.Duration) {
	s.mu.Lock()
	first := len(s.ran) == 0 && s.wholeRuns == 0
	if first && s.began != nil {
		select {
		case <-s.began:
		default:
			close(s.began)
		}
	}
	s.mu.Unlock()
	if first {
		s.clock.PassOnceQueued(d, s.queued)
		return
	}
	s.clock.Pass(d)
}

// Run is the rig's gate as one line.
func (s *shardedGate) Run(context.Context, string, string) (application.Checked, error) {
	s.pass(time.Duration(s.shards) * s.shard)
	s.mu.Lock()
	s.wholeRuns++
	s.mu.Unlock()
	return application.Checked{Command: "npm test", Passed: true, Output: "all shards passed\n"}, nil
}

// Parts is the rig's gate as parts: lampas's alone.
func (s *shardedGate) Parts(rig string) []application.GatePart {
	if rig != "lampas" {
		return nil
	}
	var parts []application.GatePart
	for i := 1; i <= s.shards; i++ {
		parts = append(parts, application.GatePart{Name: fmt.Sprintf("vitest %d/%d", i, s.shards), Command: fmt.Sprintf("npx vitest run --shard %d/%d", i, s.shards)})
	}
	return parts
}

// RunLine is one part.
func (s *shardedGate) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	s.pass(s.shard)
	s.mu.Lock()
	s.ran = append(s.ran, command)
	failed := len(s.ran) == s.failAt
	s.mu.Unlock()
	if failed {
		return application.Checked{Command: command, Output: command + ": FAIL tests/unit/a.test.ts > a\n"}, nil
	}
	return application.Checked{Command: command, Passed: true, Output: command + ": passed\n"}, nil
}

// clockedChecks is the check's own tests, noting the check's clock when they ran.
type clockedChecks struct {
	clock *callClock
	at    chan time.Time
}

func (c *clockedChecks) Run(context.Context, string, string) (application.Checked, error) {
	c.at <- c.clock.Now()
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

// mw-gq6.1450 reverses mw-gq6.1275 for a batch: a batch gate gave the lock back
// after each of its parts and took it again behind whoever queued meanwhile, and
// lampas's batch 555 of 12 stories, one the Governor waited on, queued behind
// single stories' close-outs after part 7 of 11 and took hours. A batch takes
// precedence over single stories' checks and close-outs for the gate lock: it
// keeps the lock across its parts, and a check that queued after it began has the
// lock only once the batch's gate has ended.

// checksAfterTheBatch is the check's own tests, noting how many of the batch's
// parts had run when they ran.
type checksAfterTheBatch struct {
	batch    *shardedGate
	ranAfter chan int
}

func (c *checksAfterTheBatch) Run(context.Context, string, string) (application.Checked, error) {
	c.batch.mu.Lock()
	ran := len(c.batch.ran)
	c.batch.mu.Unlock()
	c.ranAfter <- ran
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

func TestABatchGateKeepsTheGateLockAcrossItsPartsAheadOfACheckThatQueuedAfterItBegan(t *testing.T) {
	own := &checksAfterTheBatch{ranAfter: make(chan int, 1)}
	w := newWholeCheckBesideTheGateLock(t, own)
	lampas := newShardedGate(w.clock, w.checkSaidItWaits, 7*time.Minute, 6)
	own.batch = lampas
	var batchSaid lockedBuffer
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: lampas, GateParts: lampas,
		GateLock: w.gate, Host: "laptop", Seat: "builder", Out: writerOf(&batchSaid), Err: writerOf(&batchSaid),
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 526, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "lp-1.1"}}}

	gated := make(chan application.Checked, 1)
	go func() { gated <- land.GateTheBatch(context.Background(), t.TempDir(), report) }()
	// The batch's first part runs once it holds the gate lock: the gate says so.
	<-lampas.began
	if holder := w.gate.Holder(); holder != "batch 526 of lampas" {
		t.Fatalf("expected the batch to take the gate lock, it is held by %q", holder)
	}

	// A check of another rig queues for the lock after the batch began; its first
	// part ends only once the check is queued. The check waits, by its clock, longer
	// than the batch's whole gate.
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	checked, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: own,
		Slot: w.slots, GateLock: w.gate, Records: w.records, Parts: lampas,
		PartSlotWait: 2 * time.Hour, CallNow: w.clock.Now, GateNoticeEvery: time.Hour,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatalf("expected the check of millwright to have its turn once the batch's gate ended, got %v\n%s\nthe check said:\n%s\nthe batch said:\n%s",
			err, checked, w.told.String(), batchSaid.String())
	}
	// No real deadline: the batch ends on its own, and one that does not ends in
	// the test's own timeout.
	batch := <-gated
	if !batch.Passed || lampas.wholeRuns != 0 || len(lampas.ran) != lampas.shards {
		t.Errorf("expected the batch gate to pass by its %d parts and not by the whole line, got %d parts, %d whole runs, %+v",
			lampas.shards, len(lampas.ran), lampas.wholeRuns, batch)
	}
	select {
	case ran := <-own.ranAfter:
		if ran != lampas.shards {
			t.Errorf("expected the check that queued after the batch began to have the gate lock only after all %d of the batch's parts, it had it after part %d of %d\nthe batch said:\n%s",
				lampas.shards, ran, lampas.shards, batchSaid.String())
		}
	default:
		t.Fatal("expected the check's tests to have run")
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be free after both, %q holds it", holder)
	}

	// The batch said it keeps the lock across its parts, and never gave it back.
	if said := batchSaid.String(); strings.Contains(said, "gives laptop's gate lock back") || !strings.Contains(said, "keeps laptop's gate lock across its 6 parts") {
		t.Errorf("expected the batch to say it keeps the lock across its 6 parts and never to give it back between them, got:\n%s", said)
	}
	// The check's wait line names the batch, and that it goes ahead.
	said := lineWith(w.told.String(), "gate lock is held by batch 526 of lampas")
	if said == "" {
		t.Fatalf("expected the check to say who held the gate lock, got:\n%s", w.told.String())
	}
	t.Logf("the check said: %s", said)
	for _, want := range []string{"since ", "ago", "keeps the lock across its 6 parts", "ahead of single stories", "waits for its turn"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the wait line to say %q, got %q", want, said)
		}
	}
}

// A part of a batch gate taking turns that fails ends the gate there, as a step of
// the rig's one line does: the parts after it are not run, the gate has not passed,
// and its log holds what the failing part said (mw-gq6.1275).
func TestABatchGateTakingTurnsEndsAtItsFirstFailingPart(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &scriptedChecks{passes: []bool{true}})
	lampas := &shardedGate{clock: w.clock, queued: func() int { return 1 }, shard: time.Minute, shards: 6, failAt: 2}
	var said lockedBuffer
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: lampas, GateParts: lampas,
		GateLock: w.gate, Host: "laptop", Seat: "builder", Out: writerOf(&said), Err: writerOf(&said),
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 527, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "lp-1.1"}}}

	gate := land.GateTheBatch(context.Background(), t.TempDir(), report)

	if gate.Passed || gate.NotRun || len(lampas.ran) != 2 || lampas.wholeRuns != 0 {
		t.Errorf("expected a failed gate after two parts and no run of the whole line, got %d parts, %d whole runs, %+v", len(lampas.ran), lampas.wholeRuns, gate)
	}
	if !strings.Contains(gate.Output, "FAIL tests/unit/a.test.ts") || strings.Contains(gate.Command, "3/6") {
		t.Errorf("expected the gate to hold the failing part and nothing after it, got %+v", gate)
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be given back, %q holds it", holder)
	}
}

// A close-out's gate of a single story on a rig whose gate is named as parts takes
// the host's gate lock by turns, as a batch's does: a check of another rig queued
// behind it has its turn within one part, not after the whole gate (mw-gq6.1301).
func TestACloseOutGateOfARigWithPartsTakesTheGateLockByTurns(t *testing.T) {
	own := &clockedChecks{at: make(chan time.Time, 1)}
	w := newWholeCheckBesideTheGateLock(t, own)
	own.clock = w.clock
	lampas := newShardedGate(w.clock, w.checkSaidItWaits, 7*time.Minute, 6)
	if total := time.Duration(lampas.shards) * lampas.shard; total <= aTurnWithin {
		t.Fatalf("the gate must hold the lock longer than N: %s against %s", total, aTurnWithin)
	}
	var closeSaid lockedBuffer
	closeTracker := apptest.NewFakeTracker()
	closeTracker.AddEpic("lp-1", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	closeTracker.AddStory("lp-1", domain.Story{ID: "lp-1.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["lp-1.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}

	closed := make(chan error, 1)
	go func() {
		_, err := application.Next{
			Tracker: closeTracker, Vault: vault, Worktrees: lands, Landing: lands,
			Checks: lampas, GateParts: lampas, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(), GateLock: w.gate,
			Seat: "builder", Host: "laptop",
			Rigs: map[string]string{"lampas": t.TempDir()},
			Out:  writerOf(&closeSaid), Err: writerOf(&closeSaid),
		}.Run(context.Background(), "lp-1.1")
		closed <- err
	}()
	<-lampas.began
	if holder := w.gate.Holder(); holder != "lp-1.1" {
		t.Fatalf("expected the close-out to take the gate lock, it is held by %q\n%s", holder, closeSaid.String())
	}

	began := w.clock.Now()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	checked, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: own,
		Slot: w.slots, GateLock: w.gate, Records: w.records, Parts: lampas,
		PartSlotWait: aTurnWithin, CallNow: w.clock.Now, GateNoticeEvery: time.Hour,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir},
		Out:  writerOf(w.told),
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatalf("expected the check of millwright to have its turn within %s of a close-out gate of %s, got %v\n%s\nthe check said:\n%s",
			aTurnWithin, time.Duration(lampas.shards)*lampas.shard, err, checked, w.told.String())
	}
	select {
	case at := <-own.at:
		if waited := at.Sub(began); waited > aTurnWithin {
			t.Errorf("expected the check to have the gate lock within %s, it waited %s", aTurnWithin, waited)
		}
	default:
		t.Fatal("expected the check's tests to have run")
	}

	if err := <-closed; err != nil {
		t.Errorf("expected the close-out to land, got %v\n%s", err, closeSaid.String())
	}
	if lampas.wholeRuns != 0 || len(lampas.ran) != lampas.shards {
		t.Errorf("expected the gate to run its %d parts and not the whole line, got %d parts, %d whole runs", lampas.shards, len(lampas.ran), lampas.wholeRuns)
	}
	if holder := w.gate.Holder(); holder != "" {
		t.Errorf("expected the gate lock to be free after both, %q holds it", holder)
	}
}

// A bound a test reads off the host's clock is a bound a loaded host can make a
// test fail on: the wait for the thing the test waits on is eaten by the host's
// slowness, and the test fails though nothing is wrong (mw-gq6.1302, mw-gq6.1335).
// What a test waits for in this file is waited for with a hang guard of a minute
// or more, which only a test that never returns meets, and the passing of a wait
// the check is bounded by is the injected callClock moved by hand.
const realClockBoundFloor = 60 * time.Second

// hangGuard is the real-time bound of a wait for what the test is waiting on (a
// ticket in the queue, a line said, a channel closed): twice the floor, met only
// by a test that never returns, and not by a loaded host being slow.
const hangGuard = 2 * realClockBoundFloor

// quietFor is a channel that fires after d of real time, for a test that says
// something did not happen in that time. A loaded host only makes the stretch
// shorter in what it lets happen, so it cannot fail a test that is right, and
// no clock moved by hand can stand for it: nothing moves it while it is waited
// for. It is not a bound on a wait for something to come.
func quietFor(d time.Duration) <-chan time.Time {
	return time.NewTimer(d).C
}

// realClockBoundsUnderTheFloor reads a test file for the bounds it sets on real
// time with a number written out: a wait made with time.Now().Add or time.After,
// and an elapsed time compared with time.Since or took (a bound on how long a
// wait took, which a host that takes its time fails though the wait ended on the
// clock). It names each under realClockBoundFloor (mw-gq6.1375, mw-gq6.1376).
func realClockBoundsUnderTheFloor(t *testing.T, file string) []string {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	wait := regexp.MustCompile(`time\.(?:Now\(\)\.Add|After)\(\s*(\d+)\s*\*\s*time\.(Second|Millisecond|Minute)\s*\)`)
	took := regexp.MustCompile(`(?:time\.Since\(|\btook\b).*>=?\s*(\d+)\s*\*\s*time\.(Second|Millisecond|Minute)`)
	unit := map[string]time.Duration{"Millisecond": time.Millisecond, "Second": time.Second, "Minute": time.Minute}
	var under []string
	for number, line := range strings.Split(string(source), "\n") {
		for _, re := range []*regexp.Regexp{wait, took} {
			for _, found := range re.FindAllStringSubmatch(line, -1) {
				count, err := strconv.Atoi(found[1])
				if err != nil {
					t.Fatal(err)
				}
				if d := time.Duration(count) * unit[found[2]]; d < realClockBoundFloor {
					under = append(under, fmt.Sprintf("%s:%d reads a real-clock bound of %s, under the %s of a hang guard: %s", file, number+1, d, realClockBoundFloor, strings.TrimSpace(line)))
				}
			}
		}
	}
	return under
}

// timeBoundTestFiles names the test files in dir whose name holds slot, land,
// gate or part: the tests of the merge slot, a landing, the gate and its parts,
// which wait on the same lock and slot. They are chosen by name, so a file made
// later with such a name is read without being added to a list (mw-gq6.1851).
func timeBoundTestFiles(t *testing.T, dir string) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, file := range all {
		base := filepath.Base(file)
		for _, word := range []string{"slot", "land", "gate", "part"} {
			if strings.Contains(base, word) {
				named = append(named, file)
				break
			}
		}
	}
	return named
}

// TestNoTestOfTheGateLockReadsARealClockBoundUnderAMinute reads the tests of the
// gate lock for the bounds they set on real time, and names each under
// realClockBoundFloor. The landing-and-check tests wait on the same lock and
// slot, and are read with them (mw-gq6.1375). The files are every test file of
// the package whose name holds slot, land, gate or part (mw-gq6.1851).
func TestNoTestOfTheGateLockReadsARealClockBoundUnderAMinute(t *testing.T) {
	files := timeBoundTestFiles(t, ".")
	if len(files) == 0 {
		t.Fatal("expected the lint to find test files by name, it found none")
	}
	for _, file := range files {
		for _, line := range realClockBoundsUnderTheFloor(t, file) {
			t.Error(line)
		}
	}
}

// A test file made later, with slot, land, gate or part in its name and a wait
// of 5 s in it, is read by the lint without anyone adding it to a list.
func TestTheRealClockBoundLintReadsAFileMadeLaterByItsName(t *testing.T) {
	dir := t.TempDir()
	body := "package application\n\nfunc TestLater(t *testing.T) {\n\tselect {\n\tcase <-time.After(5 * " + "time.Second):\n\t}\n}\n"
	for _, name := range []string{"newslot_test.go", "newland_test.go", "newgate_test.go", "newpart_test.go", "unrelated_test.go", "newgate.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := timeBoundTestFiles(t, dir)
	if len(files) != 4 {
		t.Fatalf("expected the four test files named slot, land, gate and part, got %v", files)
	}
	for _, file := range files {
		if found := realClockBoundsUnderTheFloor(t, file); len(found) != 1 {
			t.Errorf("expected the 5 s wait in %s to be caught once, got %v", file, found)
		}
	}
}
