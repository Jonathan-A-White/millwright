package hostlock_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/ticketq"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

func TestAFreeGateLockIsTakenAtOnceWithNoWait(t *testing.T) {
	gate := hostlock.NewGate(t.TempDir())
	turn, err := gate.Take(context.Background(), "mw-a", func(string) { t.Error("told of a holder when nobody held it") })
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Holding.Release(context.Background())
	if turn.For != "" || turn.Waited > time.Second {
		t.Errorf("expected no wait, got %+v", turn)
	}
	if turn.Holding.HeldBy() != "mw-a" {
		t.Errorf("expected the holding to name its holder, got %q", turn.Holding.HeldBy())
	}
}

func TestASecondGateWaitsForTheFirstAndNamesIt(t *testing.T) {
	dir := t.TempDir()
	first, err := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	var told []string
	seen := make(chan struct{})
	go func() {
		<-seen // released once the second has seen it held
		first.Holding.Release(context.Background())
	}()
	second, err := hostlock.NewGate(dir, hostlock.WithGatePoll(5*time.Millisecond)).
		Take(context.Background(), "mw-b", func(by string) { told = append(told, by); close(seen) })
	if err != nil {
		t.Fatal(err)
	}
	defer second.Holding.Release(context.Background())
	if second.For != "mw-a" || len(told) != 1 || told[0] != "mw-a" {
		t.Errorf("expected the second to wait for mw-a and be told once, got %+v and %v", second, told)
	}
	if second.Waited <= 0 {
		t.Errorf("expected a wait, got %+v", second)
	}
}

func TestAGateLockGivesUpAfterItsCap(t *testing.T) {
	dir := t.TempDir()
	first, err := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Holding.Release(context.Background())
	_, err = hostlock.NewGate(dir, hostlock.WithGatePoll(5*time.Millisecond), hostlock.WithGateCap(30*time.Millisecond)).
		Take(context.Background(), "mw-b", nil)
	if err == nil || !strings.Contains(err.Error(), "mw-a") {
		t.Fatalf("expected a refusal naming the holder, got %v", err)
	}
}

func TestAReleasedGateLockCanBeTakenAgainAndReleasingTwiceIsHarmless(t *testing.T) {
	dir := t.TempDir()
	first, _ := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err := first.Holding.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := first.Holding.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	again, err := hostlock.NewGate(dir, hostlock.WithGateCap(50*time.Millisecond)).Take(context.Background(), "mw-b", nil)
	if err != nil || again.For != "" {
		t.Fatalf("expected the lock free, got %+v, %v", again, err)
	}
	again.Holding.Release(context.Background())
}

// A close-out holding its rig's merge slot across hosts asks for the gate lock
// without waiting, by giving up in held (mw-gq6.422): the lock must say it is
// held before it waits, and give up then and there.
func TestAGateLockAskedForWithoutWaitingIsRefusedAtOnceWhenHeld(t *testing.T) {
	dir := t.TempDir()
	first, err := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Holding.Release(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var heldBy string
	// The poll is a minute, so only the held callback's cancel ends the ask: that
	// it came back is the proof it was refused at once, with no bound of real
	// seconds for a loaded host to outrun (mw-gq6.2018).
	_, err = hostlock.NewGate(dir, hostlock.WithGatePoll(time.Minute)).Take(ctx, "mw-b", func(by string) { heldBy = by; cancel() })
	if err == nil || heldBy != "mw-a" {
		t.Fatalf("expected the ask refused, told mw-a held it, got %v and %q", err, heldBy)
	}
}

// takeInTheBackground starts a Take for holder and returns once it has found the
// lock held, so that waiters started one after another begin waiting in that
// order (mw-gq6.585). The result arrives on the channel; each winner is noted in
// order, and gives the lock back at once.
func takeInTheBackground(t *testing.T, dir, holder string, order *[]string, mu *sync.Mutex, done chan<- error) {
	t.Helper()
	waiting := make(chan struct{})
	var once sync.Once
	go func() {
		turn, err := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond)).
			Take(context.Background(), holder, func(string) { once.Do(func() { close(waiting) }) })
		if err == nil {
			mu.Lock()
			*order = append(*order, holder)
			mu.Unlock()
			err = turn.Holding.Release(context.Background())
		}
		done <- err
	}()
	select {
	case <-waiting:
	case <-hangguard.After():
		t.Fatalf("%s never found the gate lock held", holder)
	}
}

// The gate lock is first come, first served: waiters take it in the order they
// began waiting, however their polls fall (mw-gq6.585).
func TestWaitersTakeTheGateLockInTheOrderTheyBeganWaiting(t *testing.T) {
	for round := 0; round < 5; round++ {
		dir := t.TempDir()
		first, err := hostlock.NewGate(dir).Take(context.Background(), "mw-0", nil)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		var mu sync.Mutex
		done := make(chan error, 3)
		for _, holder := range []string{"mw-a", "mw-b", "mw-c"} {
			takeInTheBackground(t, dir, holder, &order, &mu, done)
		}
		if err := first.Holding.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-hangguard.After():
				t.Fatal("a waiter never took the gate lock")
			}
		}
		if got := strings.Join(order, ","); got != "mw-a,mw-b,mw-c" {
			t.Fatalf("round %d: expected the waiters to take the lock in the order a, b, c, got %s", round, got)
		}
	}
}

func queueTicket(t *testing.T, dir, name, holder string) string {
	t.Helper()
	queue := filepath.Join(dir, hostlock.GateQueueDir)
	if err := os.MkdirAll(queue, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(queue, name)
	if err := os.WriteFile(path, []byte(holder+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A waiter whose process is gone leaves a ticket nobody holds; it is skipped and
// cleared, so that it never blocks the queue.
func TestADeadWaitersTicketIsSkipped(t *testing.T) {
	dir := t.TempDir()
	ticket := queueTicket(t, dir, fmt.Sprintf("%020d-%010d-0", time.Now().Add(-time.Minute).UnixNano(), 1), "mw-dead")
	turn, err := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond), hostlock.WithGateCap(5*time.Second)).
		Take(context.Background(), "mw-b", nil)
	if err != nil {
		t.Fatalf("expected a dead waiter not to block the queue, got %v", err)
	}
	defer turn.Holding.Release(context.Background())
	if _, err := os.Stat(ticket); !os.IsNotExist(err) {
		t.Errorf("expected the dead waiter's ticket cleared, stat gave %v", err)
	}
}

// A ticket older than the cap is skipped even while its owner is alive: its
// owner has given up by then.
func TestATicketOlderThanTheCapIsSkipped(t *testing.T) {
	dir := t.TempDir()
	ticket := queueTicket(t, dir, fmt.Sprintf("%020d-%010d-0", time.Now().Add(-time.Hour).UnixNano(), 1), "mw-old")
	file, err := os.Open(ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	turn, err := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond), hostlock.WithGateCap(time.Minute)).
		Take(context.Background(), "mw-b", nil)
	if err != nil {
		t.Fatalf("expected an over-age ticket not to block the queue, got %v", err)
	}
	turn.Holding.Release(context.Background())
}

// A waiter behind another waiter is told who it waits for, though the lock itself
// is free for a moment: the head of the queue has not taken it yet.
func TestAWaiterBehindALiveWaiterNamesTheHeadOfTheQueue(t *testing.T) {
	dir := t.TempDir()
	ticket := queueTicket(t, dir, fmt.Sprintf("%020d-%010d-0", time.Now().UnixNano(), 1), "mw-head")
	file, err := os.Open(ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var heldBy string
	_, err = hostlock.NewGate(dir, hostlock.WithGatePoll(time.Minute)).Take(ctx, "mw-b", func(by string) { heldBy = by; cancel() })
	if err == nil || heldBy != "mw-head" {
		t.Fatalf("expected the ask refused behind mw-head, got %v and %q", err, heldBy)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, hostlock.GateQueueDir)); len(entries) != 1 {
		t.Errorf("expected only the head's ticket left, got %d entries", len(entries))
	}
}

func TestAGateLocksHolderIsNamedWhileItIsHeldAndNotAfter(t *testing.T) {
	gate := hostlock.NewGate(t.TempDir())
	if got := gate.Holder(); got != "" {
		t.Fatalf("holder of a lock nobody took = %q, want none", got)
	}
	turn, err := gate.Take(context.Background(), "batch 307 of lampas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := gate.Holder(); got != "batch 307 of lampas" {
		t.Errorf("holder of a held lock = %q, want batch 307 of lampas", got)
	}
	turn.Holding.Release(context.Background())
	if got := gate.Holder(); got != "" {
		t.Errorf("holder of a released lock = %q, want none", got)
	}
}

func TestAGateLockWhoseHolderDiedLeavingItsNameHasNoHolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, hostlock.GateFile), []byte("mw-dead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := hostlock.NewGate(dir).Holder(); got != "" {
		t.Errorf("holder of a lock only a name is left in = %q, want none", got)
	}
}

func TestAGateLockSaysSinceWhenItsHolderTookIt(t *testing.T) {
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	if got := gate.HeldSince(); !got.IsZero() {
		t.Errorf("expected a free lock to be held since no time, got %s", got)
	}
	before := time.Now().Add(-time.Second)
	turn, err := gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}
	since := gate.HeldSince()
	// a real-time wait: a time stamp compared against the clock, no wait
	if since.Before(before) || since.After(time.Now().Add(time.Second)) {
		t.Errorf("expected the lock to be held since about now, got %s", since)
	}
	turn.Holding.Release(context.Background())
	if got := gate.HeldSince(); !got.IsZero() {
		t.Errorf("expected a lock given back to be held since no time, got %s", got)
	}
}

// A wait for the gate lock that asks for its place to be kept leaves its ticket
// when its deadline passes, and a close-out's own wait (no ask), which is what mw
// next makes, treats that ticket as a live waiter's until its keep time has passed
// (mw-gq6.939).
func TestACloseOutsWaitStandsBehindAPlaceAnotherWaitKeptUntilItsKeepTimePasses(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	clock := &now
	gate := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond), hostlock.WithGateCap(time.Hour), hostlock.WithGateClock(func() time.Time { return *clock }))
	holder, err := gate.Take(context.Background(), "mw-holder", nil)
	if err != nil {
		t.Fatal(err)
	}

	ask := &application.QueuePlace{Key: "check mw-x", For: 10 * time.Minute}
	expired, cancel := context.WithTimeout(application.WithQueuePlace(context.Background(), ask), 50*time.Millisecond)
	defer cancel()
	if _, err := gate.Take(expired, "laptop checking mw-x", nil); err == nil {
		t.Fatal("expected the wait to end at its deadline")
	}
	if kept, place, of := ask.Result(); !kept || place != 1 || of != 1 {
		t.Fatalf("expected place 1 of 1 to be kept, got %v %d %d", kept, place, of)
	}
	holder.Holding.Release(context.Background())

	closeOut := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		turn, err := gate.Take(ctx, "mw-close-out", nil)
		if err == nil {
			turn.Holding.Release(context.Background())
		}
		return err
	}
	if err := closeOut(); err == nil {
		t.Fatal("expected the close-out to wait behind the place that was kept")
	}
	later := now.Add(11 * time.Minute)
	clock = &later
	if err := closeOut(); err != nil {
		t.Fatalf("expected the close-out to take the lock once the keep time had passed, got %v", err)
	}
}

// A wait that wins the lock but whose waiter says it is late for it gives the lock
// back at once and keeps the waiter's place, which the same waiter's next wait
// takes up and uses (mw-gq6.940).
func TestAWaitThatWinsTheLockButIsLateGivesItBackAndKeepsThePlaceForTheNextCall(t *testing.T) {
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(2*time.Millisecond))
	late := true
	ask := &application.QueuePlace{Key: "check mw-x", For: 10 * time.Minute, Late: func() bool { return late }}
	_, err := gate.Take(application.WithQueuePlace(context.Background(), ask), "laptop checking mw-x", nil)
	if err != application.ErrPlaceKeptLate {
		t.Fatalf("expected the place to be kept late, got %v", err)
	}
	if kept, place, of := ask.Result(); !kept || place != 1 || of != 1 {
		t.Errorf("expected place 1 of 1 to be kept, got %v %d %d", kept, place, of)
	}
	if holder := gate.Holder(); holder != "" {
		t.Errorf("expected the lock to be given back, %q holds it", holder)
	}
	entries, _ := os.ReadDir(filepath.Join(gate.Dir, hostlock.GateQueueDir))
	if len(entries) != 1 {
		t.Fatalf("expected the kept ticket to stay, the queue holds %d", len(entries))
	}

	late = false
	again := &application.QueuePlace{Key: "check mw-x", For: 10 * time.Minute, Late: func() bool { return late }}
	turn, err := gate.Take(application.WithQueuePlace(context.Background(), again), "laptop checking mw-x", nil)
	if err != nil {
		t.Fatalf("expected the same waiter to take its place up and the lock, got %v", err)
	}
	turn.Holding.Release(context.Background())
	entries, _ = os.ReadDir(filepath.Join(gate.Dir, hostlock.GateQueueDir))
	if len(entries) != 0 {
		t.Errorf("expected no ticket once the lock was taken, the queue holds %d", len(entries))
	}
}

// A holder that asked for its place to be kept can put it back after it won the
// lock, when it finds it cannot use the turn (mw-gq6.945): the lock is given back
// and the place stands for the next call; a holder that asked for nothing keeps
// none.
func TestAHoldingThatWasAskedToKeepAPlaceKeepsItAfterTheLockWasWon(t *testing.T) {
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(2*time.Millisecond))
	ask := &application.QueuePlace{Key: "check mw-x", For: 10 * time.Minute}
	turn, err := gate.Take(application.WithQueuePlace(context.Background(), ask), "laptop checking mw-x", nil)
	if err != nil {
		t.Fatal(err)
	}
	keeper, ok := turn.Holding.(application.PlaceKeeper)
	if !ok {
		t.Fatalf("expected the holding to keep a place, it is %T", turn.Holding)
	}
	place, of, kept := keeper.KeepPlace(10 * time.Minute)
	if !kept || place != 1 || of != 1 {
		t.Errorf("expected place 1 of 1 kept, got %v %d %d", kept, place, of)
	}
	turn.Holding.Release(context.Background())
	if holder := gate.Holder(); holder != "" {
		t.Errorf("expected the lock to be given back, %q holds it", holder)
	}
	entries, _ := os.ReadDir(filepath.Join(gate.Dir, hostlock.GateQueueDir))
	if len(entries) != 1 {
		t.Fatalf("expected the kept ticket to stay, the queue holds %d", len(entries))
	}

	plain, err := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(2*time.Millisecond)).Take(context.Background(), "a close-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, kept := plain.Holding.(application.PlaceKeeper).KeepPlace(time.Minute); kept {
		t.Error("expected a holding that asked for no place to keep none")
	}
	plain.Holding.Release(context.Background())
}

// A gate lock's holding says how many are queued behind it, so that a landing
// that took the lock at the end of a wait gives it back only for a waiter
// (mw-gq6.1319).
func TestAGateLockHoldingSaysHowManyAreQueuedBehindIt(t *testing.T) {
	dir := t.TempDir()
	first, err := hostlock.NewGate(dir, hostlock.WithGatePoll(5*time.Millisecond)).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Holding.Release(context.Background())
	waiters, ok := first.Holding.(application.LockWaiters)
	if !ok {
		t.Fatal("expected the gate lock's holding to say how many wait behind it")
	}
	if got := waiters.Waiting(); got != 0 {
		t.Errorf("expected nobody queued behind a lock nobody waits for, got %d", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		hostlock.NewGate(dir, hostlock.WithGatePoll(5*time.Millisecond)).Take(ctx, "mw-b", nil)
	}()
	for deadline := time.Now().Add(hangguard.Bound); waiters.Waiting() != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("expected one queued behind the lock, got %d", waiters.Waiting())
		}
	}
	cancel()
	<-ended
}

// takeInTheBackgroundUnder is takeInTheBackground for a Take asked under ctx.
func takeInTheBackgroundUnder(t *testing.T, ctx context.Context, dir, holder string, order *[]string, mu *sync.Mutex, done chan<- error) {
	t.Helper()
	waiting := make(chan struct{})
	var once sync.Once
	go func() {
		turn, err := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond)).
			Take(ctx, holder, func(string) { once.Do(func() { close(waiting) }) })
		if err == nil {
			mu.Lock()
			*order = append(*order, holder)
			mu.Unlock()
			err = turn.Holding.Release(context.Background())
		}
		done <- err
	}()
	select {
	case <-waiting:
	case <-hangguard.After():
		t.Fatalf("%s never found the gate lock held", holder)
	}
}

// A batch takes precedence over single stories' checks and close-outs for the gate
// lock (mw-gq6.1450): asked under application.WithQueuePrecedence, its wait goes to
// the head of gate.queue, ahead of a story that began waiting before it, and behind
// another batch that did.
func TestABatchsWaitForTheGateLockGoesAheadOfStoriesThatQueuedBeforeIt(t *testing.T) {
	for round := 0; round < 3; round++ {
		dir := t.TempDir()
		first, err := hostlock.NewGate(dir).Take(context.Background(), "mw-0", nil)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		var mu sync.Mutex
		done := make(chan error, 4)
		batch := application.WithQueuePrecedence(context.Background())
		takeInTheBackground(t, dir, "mw-a", &order, &mu, done)
		takeInTheBackgroundUnder(t, batch, dir, "batch 555 of lampas", &order, &mu, done)
		takeInTheBackground(t, dir, "mw-b", &order, &mu, done)
		takeInTheBackgroundUnder(t, batch, dir, "batch 31 of millwright", &order, &mu, done)
		if err := first.Holding.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 4; i++ {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-hangguard.After():
				t.Fatal("a waiter never took the gate lock")
			}
		}
		if got, want := strings.Join(order, ","), "batch 555 of lampas,batch 31 of millwright,mw-a,mw-b"; got != want {
			t.Fatalf("round %d: expected the lock taken in the order %s, got %s", round, want, got)
		}
	}
}

func TestAGateLockSaysWhoIsQueuedForItWithoutTakingAPlace(t *testing.T) {
	dir := t.TempDir()
	gate := hostlock.NewGate(dir, hostlock.WithGatePoll(5*time.Millisecond))
	if got := gate.Queued(); len(got) != 0 {
		t.Fatalf("expected nobody queued for a free lock, got %v", got)
	}
	first, err := gate.Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		gate.Take(ctx, "mw-b", nil)
	}()
	deadline := time.Now().Add(hangguard.Bound)
	for len(gate.Queued()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := gate.Queued(); len(got) != 1 || got[0] != "mw-b" {
		t.Errorf("expected only the waiter mw-b queued, got %v", got)
	}
	cancel()
	<-done
	first.Holding.Release(context.Background())
}

// gaveWayFrom is a host's give-way record that says it gave way once, from one
// time to another.
type gaveWayFrom struct{ from, to time.Time }

func (g gaveWayFrom) GaveWayBetween(_ context.Context, from, to time.Time) time.Duration {
	start, end := from, to
	if g.from.After(start) {
		start = g.from
	}
	if g.to.Before(end) {
		end = g.to
	}
	if !end.After(start) {
		return 0
	}
	return end.Sub(start)
}

// A wait for the gate lock that the host's give-way froze does not count the span
// it gave way against its cap: it waited for nobody then, so it wakes with what it
// had left at the freeze, not past the cap and refused (mw-gq6.1478).
func TestAGateLockCapDoesNotCountAGiveWay(t *testing.T) {
	dir := t.TempDir()
	start := time.Now()
	var mu sync.Mutex
	now := start
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	holder, err := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Holding.Release(context.Background())

	// The host gives way from a minute into the wait to an hour into it; the wait
	// wakes at 61 minutes, 2 of them spent, under its cap of an hour.
	record := gaveWayFrom{from: start.Add(time.Minute), to: start.Add(60 * time.Minute)}
	gate := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond), hostlock.WithGateCap(time.Hour),
		hostlock.WithGateClock(clock), hostlock.WithGateGaveWay(record))
	seen := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		turn, err := gate.Take(context.Background(), "mw-b", func(string) { close(seen) })
		if err == nil {
			turn.Holding.Release(context.Background())
		}
		done <- err
	}()
	<-seen
	mu.Lock()
	now = start.Add(61 * time.Minute)
	mu.Unlock()
	select {
	case err := <-done:
		t.Fatalf("expected the wait to go on past the give-way, it ended: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	holder.Holding.Release(context.Background())
	if err := <-done; err != nil {
		t.Fatalf("expected the wait to take the lock once it was let go, got %v", err)
	}

	// The cap still holds once the time spent outside the give-way passes it.
	again, err := hostlock.NewGate(dir).Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Holding.Release(context.Background())
	mu.Lock()
	now = start
	mu.Unlock()
	seen = make(chan struct{})
	go func() {
		turn, err := gate.Take(context.Background(), "mw-c", func(string) { close(seen) })
		if err == nil {
			turn.Holding.Release(context.Background())
		}
		done <- err
	}()
	<-seen
	mu.Lock()
	now = start.Add(121 * time.Minute) // 62 minutes spent outside the give-way
	mu.Unlock()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "mw-a") {
			t.Fatalf("expected a refusal naming the holder, got %v", err)
		}
	case <-hangguard.After():
		t.Fatal("expected the wait to give up once its cap was spent outside the give-way")
	}
}

// A P1 story's wait for the gate lock goes ahead of P3 stories' that began
// waiting before it, and the P3s keep their join order behind it (mw-gq6.1937):
// mw-2y20jqq, a P1 fix, waited some fifty minutes behind a P3 batch's checks.
// The holder is never pre-empted: the P1 waits for it like everybody else. The
// first P3 and the P1 wait as checks do, under a key their place is kept by.
func TestAP1StorysWaitForTheGateLockGoesAheadOfP3sThatQueuedBeforeIt(t *testing.T) {
	for round := 0; round < 3; round++ {
		dir := t.TempDir()
		holder, err := hostlock.NewGate(dir).Take(context.Background(), "mw-0", nil)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		var mu sync.Mutex
		done := make(chan error, 3)
		asCheck := func(id string, priority int) context.Context {
			ctx := application.WithQueuePlace(context.Background(), &application.QueuePlace{Key: "check " + id})
			return application.WithQueuePriority(ctx, priority)
		}
		takeInTheBackgroundUnder(t, asCheck("mw-p3a", 3), dir, "mw-p3a", &order, &mu, done)
		takeInTheBackgroundUnder(t, application.WithQueuePriority(context.Background(), 3), dir, "mw-p3b", &order, &mu, done)
		takeInTheBackgroundUnder(t, asCheck("mw-p1", 1), dir, "mw-p1", &order, &mu, done)
		time.Sleep(20 * time.Millisecond)
		if by := hostlock.NewGate(dir).Holder(); by != "mw-0" {
			t.Fatalf("round %d: expected the holder kept the lock while a P1 waited, it is held by %q", round, by)
		}
		if err := holder.Holding.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-hangguard.After():
				t.Fatal("a waiter never took the gate lock")
			}
		}
		if got, want := strings.Join(order, ","), "mw-p1,mw-p3a,mw-p3b"; got != want {
			t.Fatalf("round %d: expected the lock taken in the order %s, got %s", round, want, got)
		}
	}
}

// mw-gq6.1940: a gate queue whose lock lies free while its head has waited longer
// than GateStalledAfter is stalled, and says whose ticket heads it; a free lock with
// a head that only now joined, or a held lock, is not.
func TestAGateQueueWhoseLockLiesFreeWhileItsHeadWaitsLongIsStalled(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	clock := func() time.Time { return now }
	gate := hostlock.NewGate(dir, hostlock.WithGateClock(clock))
	if got := gate.Stalled(); got != "" {
		t.Fatalf("expected an empty queue not stalled, got %q", got)
	}
	path := queueTicket(t, dir, fmt.Sprintf("%020d-%010d-0-p3", now.Add(-2*time.Minute).UnixNano(), 1), "mw next mw-gq6.1935")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if got := gate.Stalled(); got != "" {
		t.Errorf("expected a head that joined 2m ago not stalled, got %q", got)
	}
	now = now.Add(hostlock.GateStalledAfter)
	if got := gate.Stalled(); got != "mw next mw-gq6.1935" {
		t.Errorf("expected the queue stalled with its head named, got %q", got)
	}
	held, err := os.OpenFile(filepath.Join(dir, hostlock.GateFile), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if got := gate.Stalled(); got != "" {
		t.Errorf("expected a queue behind a held lock not stalled, got %q", got)
	}
}

// A waiter that is first when it asks the queue, and is paused before it takes the
// flock while a batch joins first and the holder lets go, does not win the lock
// ahead of the batch (mw-gq6.2074): it asks the queue again once the flock is won,
// gives the lock back when another live waiter stands first, and waits on. The pause
// is placed by the gate's own seam, so there is no load and no sleep.
func TestAWaiterPausedBetweenItsHeadCheckAndItsFlockDoesNotWinAheadOfABatchThatJoinedFirst(t *testing.T) {
	dir := t.TempDir()
	holder, err := hostlock.NewGate(dir).Take(context.Background(), "mw-0", nil)
	if err != nil {
		t.Fatal(err)
	}
	queue := &ticketq.Queue{Dir: filepath.Join(dir, hostlock.GateQueueDir), Cap: hostlock.GateCap, Now: time.Now}
	var batch *ticketq.Ticket
	asked := make(chan bool, 16)
	between := func(head bool) {
		if batch == nil && head {
			// The batch joins first, and the holder lets go, while mw-a is paused.
			var err error
			if batch, err = queue.JoinFirst("batch 555 of lampas", time.Now()); err != nil {
				t.Error(err)
			}
			if err := holder.Holding.Release(context.Background()); err != nil {
				t.Error(err)
			}
		}
		asked <- head
	}
	type result struct {
		turn application.GateTurn
		err  error
	}
	taken := make(chan result, 1)
	go func() {
		turn, err := hostlock.NewGate(dir, hostlock.WithGatePoll(2*time.Millisecond),
			hostlock.WithGateBetweenHeadAndFlock(between)).Take(context.Background(), "mw-a", nil)
		taken <- result{turn, err}
	}()
	if head := <-asked; !head {
		t.Fatal("expected mw-a to be first when it first asked the queue")
	}
	// mw-a must ask the queue again, now behind the batch, and not have the lock.
	select {
	case got := <-taken:
		if got.err == nil {
			got.turn.Holding.Release(context.Background())
		}
		t.Fatalf("mw-a took the gate lock (err %v) ahead of the batch that joined first", got.err)
	case head := <-asked:
		if head {
			t.Fatal("expected mw-a to find the batch first when it asked again")
		}
	case <-hangguard.After():
		t.Fatal("mw-a neither took the lock nor asked the queue again")
	}
	// The batch's turn passes: mw-a takes the lock then.
	batch.Drop()
	select {
	case got := <-taken:
		if got.err != nil {
			t.Fatal(got.err)
		}
		got.turn.Holding.Release(context.Background())
	case <-hangguard.After():
		t.Fatal("mw-a never took the gate lock once the batch's ticket was gone")
	}
}
