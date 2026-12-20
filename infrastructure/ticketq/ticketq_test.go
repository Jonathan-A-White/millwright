package ticketq_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/ticketq"
)

func aQueue(t *testing.T) *ticketq.Queue {
	return &ticketq.Queue{Dir: filepath.Join(t.TempDir(), "q"), Cap: time.Hour, Now: time.Now}
}

func TestTheOldestLiveTicketIsTheHead(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	first, err := q.Join("mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.Join("mw-b", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if head, _ := q.Head(first.Name()); !head {
		t.Error("expected the first to be the head")
	}
	if head, by := q.Head(second.Name()); head || by != "mw-a" {
		t.Errorf("expected the second to wait behind mw-a, got %v and %q", head, by)
	}
	first.Drop()
	if head, _ := q.Head(second.Name()); !head {
		t.Error("expected the second to be the head once the first dropped its ticket")
	}
	second.Drop()
	if entries, _ := os.ReadDir(q.Dir); len(entries) != 0 {
		t.Errorf("expected no tickets left, got %d", len(entries))
	}
}

func TestATicketNobodyHoldsIsSkippedAndCleared(t *testing.T) {
	q := aQueue(t)
	// A waiter that died leaves its ticket file with nobody holding its flock.
	if err := os.MkdirAll(q.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	deadName := fmt.Sprintf("%020d-%010d-0", time.Now().Add(-time.Minute).UnixNano(), 1)
	if err := os.WriteFile(filepath.Join(q.Dir, deadName), []byte("mw-dead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mine, err := q.Join("mw-b", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Drop()
	if head, _ := q.Head(mine.Name()); !head {
		t.Error("expected a dead waiter not to stand before me")
	}
	if _, err := os.Stat(filepath.Join(q.Dir, deadName)); !os.IsNotExist(err) {
		t.Errorf("expected the dead ticket cleared, stat gave %v", err)
	}
}

func TestATicketOlderThanTheCapIsSkippedWhileItsOwnerLives(t *testing.T) {
	q := aQueue(t)
	old, err := q.Join("mw-old", time.Now().Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Drop()
	mine, err := q.Join("mw-b", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Drop()
	if head, _ := q.Head(mine.Name()); !head {
		t.Error("expected an over-age ticket not to stand before me")
	}
}

// A ticket its owner kept (Keep) outlives the owner: nobody holds its flock, and
// it still stands in its place until its keep time has passed (mw-gq6.939).
func TestAKeptTicketWhoseOwnerIsGoneStillStandsInItsPlaceUntilItsKeepTimePasses(t *testing.T) {
	now := time.Now()
	clock := &now
	q := aQueue(t)
	q.Now = func() time.Time { return *clock }
	kept, err := q.JoinAs("check mw-a", "laptop checking mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := q.Join("mw-b", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Drop()

	kept.Keep(now.Add(10 * time.Minute))
	if head, by := q.Head(mine.Name()); head || by != "laptop checking mw-a" {
		t.Errorf("expected the kept ticket to stand before mine, got %v and %q", head, by)
	}
	if place, of := q.Place(mine.Name()); place != 2 || of != 2 {
		t.Errorf("expected mine to be 2 of 2 behind the kept ticket, got %d of %d", place, of)
	}
	later := now.Add(11 * time.Minute)
	clock = &later
	if head, _ := q.Head(mine.Name()); !head {
		t.Error("expected a kept ticket past its keep time not to stand before mine")
	}
	if entries, _ := os.ReadDir(q.Dir); len(entries) != 1 {
		t.Errorf("expected the lapsed ticket cleared, %d tickets left", len(entries))
	}
}

// The same key takes the kept ticket up again: the same name, so the same place,
// not the back of the queue; another key does not take it.
func TestTheSameKeyTakesAKeptTicketUpAgainAndAnotherKeyDoesNot(t *testing.T) {
	now := time.Now()
	q := aQueue(t)
	q.Now = func() time.Time { return now }
	kept, err := q.JoinAs("check mw-a", "laptop checking mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	name := kept.Name()
	kept.Keep(now.Add(10 * time.Minute))
	between, err := q.Join("mw-b", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer between.Drop()

	other, err := q.JoinAs("check mw-c", "laptop checking mw-c", now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Drop()
	if other.Name() == name {
		t.Fatal("expected another key to take a ticket of its own")
	}

	again, err := q.JoinAs("check mw-a", "laptop checking mw-a", now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if again.Name() != name {
		t.Errorf("expected the kept ticket %s to be taken up again, got %s", name, again.Name())
	}
	if head, _ := q.Head(again.Name()); !head {
		t.Error("expected the ticket taken up again to be the head, ahead of the one taken in between")
	}
	// Taken up, it is held again and no longer kept: a lapse of its old keep time
	// changes nothing while its owner lives.
	now = now.Add(30 * time.Minute)
	if head, _ := q.Head(between.Name()); head {
		t.Error("expected the ticket taken up to stand before mine while its owner lives")
	}
	again.Drop()
	if head, _ := q.Head(between.Name()); !head {
		t.Error("expected the ticket dropped to stand before none")
	}
}

// A waiter polling the queue, or a loaded host, can hold the flock of a kept
// ticket for longer than a few tries: the take-up waits for it, and the ticket
// keeps its place, in place of the asker joining behind later ones with the old
// ticket left in the queue (mw-gq6.2017).
func TestJoinAsTakesUpAKeptTicketThatIsLockedForALongMoment(t *testing.T) {
	now := time.Now()
	q := aQueue(t)
	q.Now = func() time.Time { return now }
	kept, err := q.JoinAs("check mw-a", "laptop checking mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	name := kept.Name()
	kept.Keep(now.Add(10 * time.Minute))

	file, err := os.OpenFile(filepath.Join(q.Dir, name), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("expected the kept ticket unlocked: %v", err)
	}
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(600 * time.Millisecond)
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	}()

	again, err := q.JoinAs("check mw-a", "laptop checking mw-a", now.Add(time.Second))
	<-released
	if err != nil {
		t.Fatal(err)
	}
	defer again.Drop()
	if again.Name() != name {
		t.Errorf("expected the kept ticket %s taken up again after the lock was let go, got %s", name, again.Name())
	}
	if entries, _ := os.ReadDir(q.Dir); len(entries) != 1 {
		t.Errorf("expected the one ticket in the queue, found %d", len(entries))
	}
}

// A kept ticket past its keep time is not taken up: the place was given up.
func TestAKeptTicketPastItsKeepTimeIsNotTakenUpAgain(t *testing.T) {
	now := time.Now()
	q := aQueue(t)
	q.Now = func() time.Time { return now }
	kept, err := q.JoinAs("check mw-a", "x", now)
	if err != nil {
		t.Fatal(err)
	}
	name := kept.Name()
	kept.Keep(now.Add(time.Minute))
	now = now.Add(2 * time.Minute)
	again, err := q.JoinAs("check mw-a", "x", now)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Drop()
	if again.Name() == name {
		t.Error("expected a lapsed place not to be taken up again")
	}
}

// A waiter that won its turn and dropped its ticket can put the place back under
// the ticket's own name, so that it stands where it stood and the same key takes
// it up again (mw-gq6.945).
func TestALeftTicketStandsInThePlaceOfTheOneItReplacesAndIsTakenUpByItsKey(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	mine, err := q.JoinAs("check x", "mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	behind, err := q.Join("mw-b", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	name := mine.Name()
	mine.Drop()

	place, of, err := q.Leave(name, "check x", "mw-a", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if place != 1 || of != 2 {
		t.Errorf("expected place 1 of 2, got %d of %d", place, of)
	}
	if head, by := q.Head(behind.Name()); head || by != "mw-a" {
		t.Errorf("expected the waiter behind to stand behind mw-a, got %v and %q", head, by)
	}
	again, err := q.JoinAs("check x", "mw-a", now.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if again.Name() != name {
		t.Errorf("expected the key to take the left ticket %s up, got %s", name, again.Name())
	}
}

// A clock that stepped back between two joins must not put the later waiter
// ahead of the earlier one (mw-gq6.976).
func TestAWaiterThatJoinsLaterIsBehindEvenWhenTheClockSteppedBack(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	first, err := q.Join("mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Drop()
	second, err := q.Join("mw-b", now.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Drop()
	if head, by := q.Head(second.Name()); head || by != "mw-a" {
		t.Errorf("expected the later waiter to wait behind mw-a, got %v and %q", head, by)
	}
	if head, _ := q.Head(first.Name()); !head {
		t.Error("expected the earlier waiter to be the head")
	}
	if place, of := q.Place(second.Name()); place != 2 || of != 2 {
		t.Errorf("expected place 2 of 2, got %d of %d", place, of)
	}
}

// Tickets named by two clocks a long way apart (two hosts, or one host before and
// after a step) still order by when they joined as the queue saw it.
func TestTicketsNamedByTwoClocksApartOrderByWhenTheyJoined(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	var tickets []*ticketq.Ticket
	for i, offset := range []time.Duration{0, -10 * time.Minute, 5 * time.Minute, -time.Hour + time.Second} {
		ticket, err := q.Join(fmt.Sprintf("mw-%d", i), now.Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		defer ticket.Drop()
		tickets = append(tickets, ticket)
	}
	for i, ticket := range tickets {
		head, by := q.Head(ticket.Name())
		if i == 0 && !head {
			t.Errorf("expected the first to be the head, behind %q", by)
		}
		if i > 0 && (head || by != "mw-0") {
			t.Errorf("expected ticket %d to wait behind mw-0, got %v and %q", i, head, by)
		}
		if place, _ := q.Place(ticket.Name()); place != i+1 {
			t.Errorf("expected ticket %d in place %d, got %d", i, i+1, place)
		}
	}
	// Dropping from the front passes the head along in join order.
	for i := 0; i < len(tickets)-1; i++ {
		tickets[i].Drop()
		if head, _ := q.Head(tickets[i+1].Name()); !head {
			t.Errorf("expected ticket %d the head once %d dropped", i+1, i)
		}
	}
}

// A queue directory with tickets named by an earlier version (the plain wall-clock
// stamp) is read as before: ordered, aged and cleared.
func TestTicketsNamedInTheOldFormAreStillReadAgedAndCleared(t *testing.T) {
	q := aQueue(t)
	if err := os.MkdirAll(q.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Held by this process, so alive: one recent, one past the cap.
	hold := func(name string) *os.File {
		f, err := os.OpenFile(filepath.Join(q.Dir, name), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		f.WriteString("mw-old\n")
		return f
	}
	oldName := fmt.Sprintf("%020d-%010d-1", time.Now().Add(-2*time.Hour).UnixNano(), 1)
	recentName := fmt.Sprintf("%020d-%010d-1", time.Now().Add(-time.Minute).UnixNano(), 2)
	defer hold(oldName).Close()
	defer hold(recentName).Close()
	mine, err := q.Join("mw-b", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Drop()
	if head, by := q.Head(mine.Name()); head || by != "mw-old" {
		t.Errorf("expected to wait behind the recent old-form ticket, got %v and %q", head, by)
	}
	if _, err := os.Stat(filepath.Join(q.Dir, oldName)); !os.IsNotExist(err) {
		t.Errorf("expected the ticket past the cap cleared, stat gave %v", err)
	}
	if mine.Name() <= recentName {
		t.Errorf("expected my ticket %s to sort after %s", mine.Name(), recentName)
	}
}

// A batch's waits go ahead of every waiter that is a single story's (mw-gq6.1450):
// a ticket joined first stands before every ordinary ticket, however much older,
// and behind a first ticket that joined before it.
func TestAFirstTicketStandsAheadOfOrdinaryOnesAndBehindEarlierFirstOnes(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	story, err := q.Join("mw-story", now.Add(-10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer story.Drop()
	batch, err := q.JoinFirst("batch 555 of lampas", now)
	if err != nil {
		t.Fatal(err)
	}
	later, err := q.JoinFirst("batch 31 of millwright", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer later.Drop()
	if head, _ := q.Head(batch.Name()); !head {
		t.Error("expected the batch's first ticket to be the head ahead of the older story's")
	}
	if head, by := q.Head(story.Name()); head || by != "batch 555 of lampas" {
		t.Errorf("expected the story to wait behind the batch, got %v and %q", head, by)
	}
	if head, by := q.Head(later.Name()); head || by != "batch 555 of lampas" {
		t.Errorf("expected the later first ticket to wait behind the earlier one, got %v and %q", head, by)
	}
	if place, of := q.Place(story.Name()); place != 3 || of != 3 {
		t.Errorf("expected the story third of 3, got %d of %d", place, of)
	}
	batch.Drop()
	if head, _ := q.Head(later.Name()); !head {
		t.Error("expected the later first ticket to be the head once the earlier one dropped")
	}
}

// A first ticket is aged by when its wait began, as any ticket is.
func TestAFirstTicketOlderThanTheCapIsSkippedWhileItsOwnerLives(t *testing.T) {
	q := aQueue(t)
	old, err := q.JoinFirst("batch 1 of lampas", time.Now().Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Drop()
	mine, err := q.Join("mw-b", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Drop()
	if head, _ := q.Head(mine.Name()); !head {
		t.Error("expected a first ticket past the cap to be skipped")
	}
}

func TestHoldersAreTheLiveTicketsOldestFirstAndADroppedOneIsNotListed(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	first, err := q.Join("mw-a", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.Join("mw-b", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(q.Holders()); got != "[mw-a mw-b]" {
		t.Errorf("expected [mw-a mw-b], got %s", got)
	}
	first.Drop()
	if got := fmt.Sprint(q.Holders()); got != "[mw-b]" {
		t.Errorf("expected [mw-b] once the first dropped its ticket, got %s", got)
	}
	second.Drop()
	if got := q.Holders(); len(got) != 0 {
		t.Errorf("expected no holders, got %v", got)
	}
}

// A ticket joined with a priority stands ahead of every less urgent ticket, behind
// tickets joined first and behind those of its own priority that joined before it
// (mw-gq6.1937). A ticket made by Join stands as a P2. An older mw's ticket, which
// names no priority, does not stand as one: while it waits the queue is served in
// join order (mw-gq6.1940).
func TestATicketStandsByItsPriorityThenByWhenItJoined(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	join := func(holder string, priority int, at time.Duration) *ticketq.Ticket {
		t.Helper()
		var ticket *ticketq.Ticket
		var err error
		if priority < 0 {
			ticket, err = q.Join(holder, now.Add(at))
		} else {
			ticket, err = q.JoinWithPriority(holder, priority, now.Add(at))
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(ticket.Drop)
		return ticket
	}
	p3a := join("p3a", 3, 0)
	none := join("none", -1, time.Second)
	p3b := join("p3b", 3, 2*time.Second)
	p1 := join("p1", 1, 3*time.Second)
	keyed, err := q.JoinAsWithPriority("check p0", "p0", 0, now.Add(4*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(keyed.Drop)
	first, err := q.JoinFirst("batch", now.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Drop)

	if got, want := fmt.Sprint(q.Holders()), "[batch p0 p1 none p3a p3b]"; got != want {
		t.Errorf("expected the queue in the order %s, got %s", want, got)
	}
	if head, by := q.Head(p1.Name()); head || by != "batch" {
		t.Errorf("expected the P1 behind the batch, got %v and %q", head, by)
	}
	first.Drop()
	if head, by := q.Head(p1.Name()); head || by != "p0" {
		t.Errorf("expected the P1 behind the P0, got %v and %q", head, by)
	}
	if place, of := q.Place(p3a.Name()); place != 4 || of != 5 {
		t.Errorf("expected the first P3 4th of 5, got %d of %d", place, of)
	}
	keyed.Drop()
	if head, _ := q.Head(p1.Name()); !head {
		t.Error("expected the P1 at the head once the P0 and the batch were gone")
	}
	for _, behind := range []*ticketq.Ticket{none, p3a, p3b} {
		if head, by := q.Head(behind.Name()); head || by != "p1" {
			t.Errorf("expected %s behind the P1, got %v and %q", behind.Name(), head, by)
		}
	}
	p1.Drop()
	none.Drop()
	if head, _ := q.Head(p3a.Name()); !head {
		t.Error("expected the P3 that joined first at the head")
	}
	if head, by := q.Head(p3b.Name()); head || by != "p3a" {
		t.Errorf("expected the later P3 behind the earlier, got %v and %q", head, by)
	}
}

// A kept ticket of a waiter of a priority is taken up again in its place, so a
// check of a P1 run again keeps standing ahead of the P3s (mw-gq6.1937).
func TestAKeptTicketWithAPriorityIsTakenUpAgainInItsPlace(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	p3, err := q.JoinWithPriority("p3", 3, now)
	if err != nil {
		t.Fatal(err)
	}
	defer p3.Drop()
	p1, err := q.JoinAsWithPriority("check p1", "p1", 1, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	p1.Keep(now.Add(10 * time.Minute))
	again, err := q.JoinAsWithPriority("check p1", "p1", 1, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Drop()
	if again.Name() != p1.Name() {
		t.Fatalf("expected the kept ticket %s taken up again, got %s", p1.Name(), again.Name())
	}
	if head, _ := q.Head(again.Name()); !head {
		t.Error("expected the P1 taken up again at the head, ahead of the P3")
	}
}

// holdOldForm puts a ticket in the queue as an mw from before priorities names
// it, its pid alone at the end, held by this process so it is alive.
func holdOldForm(t *testing.T, q *ticketq.Queue, holder string, at time.Time) string {
	t.Helper()
	if err := os.MkdirAll(q.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%020d-%010d-%d", at.UnixNano(), 1, 2676894)
	f, err := os.OpenFile(filepath.Join(q.Dir, name), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	f.WriteString(holder + "\n")
	t.Cleanup(func() { f.Close() })
	return name
}

// mw-gq6.1940: on the Laptop an mw from before priorities waited for the oldest
// ticket, a P3 of the new mw, while the new mw ranked the old waiter's unmarked
// ticket as a P2 ahead of its own P3 and waited for it: the lock was free and
// nobody took it. While a live unmarked ticket is queued, the queue is served as
// the older mw serves it, in join order, so both waiters agree on the head.
func TestAQueueWithAnOlderMwsTicketIsServedInJoinOrderSoBothWaitersAgree(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	p3, err := q.JoinWithPriority("mw next mw-gq6.1935", 3, now.Add(-30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer p3.Drop()
	old := holdOldForm(t, q, "mw next mw-2y20jqq", now.Add(-20*time.Minute))

	if head, by := q.Head(p3.Name()); !head {
		t.Errorf("expected the oldest ticket, the P3, at the head as the older mw waits for it, got it behind %q", by)
	}
	if head, by := q.Head(old); head || by != "mw next mw-gq6.1935" {
		t.Errorf("expected the older mw's ticket behind the P3, got %v and %q", head, by)
	}
	if got, want := fmt.Sprint(q.Holders()), "[mw next mw-gq6.1935 mw next mw-2y20jqq]"; got != want {
		t.Errorf("expected the queue in join order %s, got %s", want, got)
	}
	if place, of := q.Place(p3.Name()); place != 1 || of != 2 {
		t.Errorf("expected the P3 1st of 2, got %d of %d", place, of)
	}
}

// A dead older mw's ticket does not turn the queue to join order: only a waiter
// of an older mw still waiting does (mw-gq6.1940).
func TestADeadOlderMwsTicketLeavesTheQueueByPriority(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	if err := os.MkdirAll(q.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dead := fmt.Sprintf("%020d-%010d-%d", now.Add(-40*time.Minute).UnixNano(), 1, 2676894)
	if err := os.WriteFile(filepath.Join(q.Dir, dead), []byte("mw-dead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p3, err := q.JoinWithPriority("p3", 3, now.Add(-30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer p3.Drop()
	p1, err := q.JoinWithPriority("p1", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	defer p1.Drop()
	if head, _ := q.Head(p1.Name()); !head {
		t.Error("expected the P1 at the head with no older mw waiting")
	}
}

// Every ticket this mw makes says its priority, so its own tickets never read as
// an older mw's (mw-gq6.1940): a plain Join stands as a P2, a first one is marked
// too, and a queue of them stays by priority.
func TestEveryTicketThisMwMakesIsMarked(t *testing.T) {
	q := aQueue(t)
	now := time.Now()
	plain, err := q.Join("plain", now)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Drop()
	keyed, err := q.JoinAs("key", "keyed", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer keyed.Drop()
	first, err := q.JoinFirst("batch", now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Drop()
	for _, ticket := range []*ticketq.Ticket{plain, keyed, first} {
		if !strings.Contains(ticket.Name(), "-p") {
			t.Errorf("expected ticket %s to say its priority", ticket.Name())
		}
	}
	p1, err := q.JoinWithPriority("p1", 1, now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer p1.Drop()
	if got, want := fmt.Sprint(q.Holders()), "[batch p1 plain keyed]"; got != want {
		t.Errorf("expected the queue in the order %s, got %s", want, got)
	}
}
