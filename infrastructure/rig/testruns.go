package rig

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/ticketq"
)

// TestRunsPoll is how often a start that waits for a test-runner slot looks
// again, and TestRunsNoticeEvery how often a wait that goes on says again who it
// waits for.
const (
	TestRunsPoll        = 2 * time.Second
	TestRunsNoticeEvery = time.Minute
)

// TestRunsPrefix names a slot's lock file inside the slots' directory.
const TestRunsPrefix = "test-run-"

// TestRunsQueueDir is the directory inside the slots' directory where each start
// that waits keeps its ticket (mw-gq6.1312), and TestRunsCap the most a wait
// counts in the queue: a ticket whose wait began longer ago was given up on.
const (
	TestRunsQueueDir = "test-run.queue"
	TestRunsCap      = 3 * time.Hour
)

// TestRuns is this host's limit on how many test runners mw has going at once
// (builder_test_runs, mw-gq6.1303): a gate's part, an after-landing command and a
// Builder's own test run through mw each take one of its slots before they start
// the runner, and give it back when it ends. builder_jobs caps the workers inside
// one run; this caps the runs, which the gate lock does not (it holds only the
// gate).
//
// A slot is an advisory flock on a file in Dir, as the merge slot and the gate
// lock are, so the kernel gives it back for a mw that dies holding it. The file
// says, as a courtesy, who holds it and since when, so a start that has to wait
// can name what it waits for.
//
// A nil *TestRuns, or one whose limit is 0 or less, is no limit: Take returns at
// once. That is every host that has not set builder_test_runs.
type TestRuns struct {
	dir   string
	limit int
	poll  time.Duration
	every time.Duration
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	// notice, when set, is told each line a wait says, besides the progress writer
	// of the context the start was asked with.
	notice func(said string)
	// between, when set, is called each time a wait has asked its queue whether its
	// ticket is first and not yet looked at the slots (mw-gq6.2074).
	between func(head bool)
}

// TestRunsOption is a setting of a TestRuns, given to NewTestRuns.
type TestRunsOption func(*TestRuns)

// WithTestRunsClock sets the clock a wait is kept by: what time it is, and how a
// wait of one poll is passed (it returns early with the context's error when the
// context gives up). It is for a test that cannot wait for a real run to end.
func WithTestRunsClock(now func() time.Time, sleep func(ctx context.Context, d time.Duration) error) TestRunsOption {
	return func(t *TestRuns) { t.now, t.sleep = now, sleep }
}

// WithTestRunsNotice has each line a wait says given to say as well, so that a
// start nobody gave a progress writer is not a silent one.
func WithTestRunsNotice(say func(string)) TestRunsOption {
	return func(t *TestRuns) { t.notice = say }
}

// WithTestRunsBetweenHeadAndFlock sets what a wait calls each time it has asked its
// queue whether its ticket is first (head says what the queue answered) and not yet
// looked at the slots, for a test that must place a start joining first between the
// two without load (mw-gq6.2074).
func WithTestRunsBetweenHeadAndFlock(between func(head bool)) TestRunsOption {
	return func(t *TestRuns) { t.between = between }
}

// NewTestRuns is the limit of limit test runners at once, its slots kept in dir.
func NewTestRuns(dir string, limit int, opts ...TestRunsOption) *TestRuns {
	t := &TestRuns{dir: dir, limit: limit, poll: TestRunsPoll, every: TestRunsNoticeEvery, now: time.Now, sleep: sleepFor}
	for _, opt := range opts {
		opt(t)
	}
	return t
}

func (t *TestRuns) path(n int) string {
	return filepath.Join(t.dir, fmt.Sprintf("%s%d.lock", TestRunsPrefix, n))
}

// Take waits until one of the host's slots is free and takes it for holder, and
// returns what gives it back. A wait names the holders of the slots in the words
// the gate lock's wait does: who, since when and how long ago. It ends with the
// context's error when the context does, taking nothing.
//
// A slot flock has no turn-taking of its own, so starts that wait queue by
// ticket, as the gate lock's waiters do (infrastructure/ticketq): only the
// oldest live ticket looks at the slots, so a start is not passed by later ones,
// but for a start asked under application.WithQueuePrecedence, a batch's gate part,
// which goes ahead of every other (mw-gq6.1450).
//
// The wait is not counted against any time of the run's own: a caller takes the
// slot before it starts its limit.
func (t *TestRuns) Take(ctx context.Context, holder string) (func(), error) {
	return t.take(ctx, holder, func(line string) { t.say(ctx, line) })
}

// slotHeldKey marks a context whose run already holds a slot of runs (TryTake).
type slotHeldKey struct{ runs *TestRuns }

// free says Take and TryTake have nothing to take under ctx: there is no limit,
// or ctx is one whose run already holds a slot.
func (t *TestRuns) free(ctx context.Context) bool {
	if t == nil || t.limit <= 0 {
		return true
	}
	held, _ := ctx.Value(slotHeldKey{t}).(bool)
	return held
}

// tickets is the queue of the starts that wait for a slot, made with the slots'
// directory.
func (t *TestRuns) tickets() (*ticketq.Queue, error) {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return nil, fmt.Errorf("making the directory this host's test-runner slots belong in: %w", err)
	}
	return &ticketq.Queue{Dir: filepath.Join(t.dir, TestRunsQueueDir), Cap: TestRunsCap, Now: t.now}, nil
}

// TryTake is Take without the wait, for a start that must not wait while it
// holds something else (mw suite with the gate lock, mw-gq6.2138): it takes a
// slot for holder when one is free and no start stands in the queue for one.
// taken is false, and nothing is held, when not. A run made with held takes no
// second slot of its own, and release gives the one slot back.
func (t *TestRuns) TryTake(ctx context.Context, holder string) (held context.Context, release func(), taken bool, err error) {
	if t.free(ctx) {
		return ctx, func() {}, true, nil
	}
	tickets, err := t.tickets()
	if err != nil {
		return nil, nil, false, err
	}
	ticket, err := tickets.Join(holder, t.now())
	if err != nil {
		return nil, nil, false, err
	}
	defer ticket.Drop()
	if head, _ := tickets.Head(ticket.Name()); !head {
		return ctx, func() {}, false, nil
	}
	release, err = t.tryEach(holder)
	if err != nil {
		return nil, nil, false, err
	}
	if release == nil {
		return ctx, func() {}, false, nil
	}
	// As in take: a start that joined first may have come between (mw-gq6.2074).
	if first, _ := tickets.Head(ticket.Name()); !first {
		release()
		return ctx, func() {}, false, nil
	}
	return context.WithValue(ctx, slotHeldKey{t}, true), release, true, nil
}

// Hold is Take for a caller that bounds its own wait: it waits under wait, and
// held is ctx, not wait, for the run made with the slot, which takes no second one
// (mw-gq6.2245). said is told what the wait says, as Await's is.
func (t *TestRuns) Hold(ctx, wait context.Context, holder string, said func(line string)) (held context.Context, release func(), err error) {
	if t.free(ctx) {
		return ctx, func() {}, nil
	}
	release, err = t.take(wait, holder, said)
	if err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, slotHeldKey{t}, true), release, nil
}

// Await waits in the queue as Take does until holder could have a slot, and
// gives it straight back: the wait of a start that will try for the slot again
// once it has what else it needs (mw-gq6.2138). said is told what the wait says,
// in place of the progress writer and the notice.
func (t *TestRuns) Await(ctx context.Context, holder string, said func(line string)) error {
	release, err := t.take(ctx, holder, said)
	if err != nil {
		return err
	}
	release()
	return nil
}

// take is Take, what its wait says given to said.
func (t *TestRuns) take(ctx context.Context, holder string, said func(line string)) (func(), error) {
	if t.free(ctx) {
		return func() {}, nil
	}
	tickets, err := t.tickets()
	if err != nil {
		return nil, err
	}
	var began, lastSaid time.Time
	join := tickets.Join
	if application.HasQueuePrecedence(ctx) {
		// A batch's part takes the next free slot ahead of Builders' own runs
		// (mw-gq6.1450).
		join = tickets.JoinFirst
	}
	ticket, err := join(holder, t.now())
	if err != nil {
		return nil, err
	}
	// Whatever way the wait ends, the ticket goes: a slot is taken, or the wait is over.
	defer ticket.Drop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("waiting for one of this host's %d test-runner slots: %w", t.limit, err)
		}
		// Only the oldest live ticket looks at the slots.
		head, _ := tickets.Head(ticket.Name())
		if t.between != nil {
			t.between(head)
		}
		if head {
			release, err := t.tryEach(holder)
			if err != nil {
				return nil, err
			}
			if release != nil {
				// The queue was asked before a slot was won, and a start that joined
				// first may have come between the two: ask once more, and if another
				// live start stands first, give the slot back and wait on
				// (mw-gq6.2074).
				if first, _ := tickets.Head(ticket.Name()); first {
					return release, nil
				}
				release()
			}
		}
		now := t.now()
		if began.IsZero() {
			began = now
		}
		if lastSaid.IsZero() || now.Sub(lastSaid) >= t.every {
			lastSaid = now
			said(t.heldLine(now, began, holder))
		}
		if err := t.sleep(ctx, t.poll); err != nil {
			return nil, fmt.Errorf("waiting for one of this host's %d test-runner slots: %w", t.limit, err)
		}
	}
}

// tryEach takes the first free slot, nil when all of them are held.
func (t *TestRuns) tryEach(holder string) (func(), error) {
	for n := 0; n < t.limit; n++ {
		path := t.path(n)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return nil, fmt.Errorf("opening this host's test-runner slot %s: %w", path, err)
		}
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			file.Close()
			if err == syscall.EWOULDBLOCK {
				continue
			}
			return nil, fmt.Errorf("taking this host's test-runner slot %s: %w", path, err)
		}
		if err := writeSlot(file, fmt.Sprintf("%s\n%s\n", holder, t.now().UTC().Format(time.RFC3339))); err != nil {
			syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
			file.Close()
			return nil, fmt.Errorf("writing whose run holds this host's test-runner slot %s: %w", path, err)
		}
		var done bool
		return func() {
			if done {
				return
			}
			done = true
			// Emptied first, so that a slot nobody has does not name its last holder.
			_ = writeSlot(file, "")
			syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
			file.Close()
		}, nil
	}
	return nil, nil
}

func writeSlot(file *os.File, text string) error {
	if err := file.Truncate(0); err != nil {
		return err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return err
	}
	if text == "" {
		return nil
	}
	_, err := file.WriteString(text)
	return err
}

// slotHolder is who holds slot n and since when, read without taking it:
// "somebody" and the zero time when its file says nobody (a holder that has only
// just taken it has not written yet).
func (t *TestRuns) slotHolder(n int) (holder string, since time.Time) {
	said, err := os.ReadFile(t.path(n))
	if err != nil {
		return "somebody", time.Time{}
	}
	lines := strings.Split(string(said), "\n")
	if first := strings.TrimSpace(lines[0]); first != "" {
		holder = first
	} else {
		holder = "somebody"
	}
	if len(lines) > 1 {
		since, _ = time.Parse(time.RFC3339, strings.TrimSpace(lines[1]))
	}
	return holder, since
}

// heldLine is the line a wait says: who holds each slot, since when and for how
// long, and what this run does next. The words are the gate lock's own.
func (t *TestRuns) heldLine(now, began time.Time, holder string) string {
	var held []string
	for n := 0; n < t.limit; n++ {
		by, since := t.slotHolder(n)
		if since.IsZero() {
			held = append(held, "held by "+by)
			continue
		}
		held = append(held, fmt.Sprintf("held by %s, since %s (%s ago)", by, since.UTC().Format("15:04:05Z"), now.Sub(since).Round(time.Second)))
	}
	return fmt.Sprintf("this host's %d test-runner slots (builder_test_runs) are all taken: %s; %s has waited %s and starts when one ends",
		t.limit, strings.Join(held, "; "), holder, now.Sub(began).Round(time.Second))
}

// say gives a line to the progress writer of ctx and to the notice, if there are any.
func (t *TestRuns) say(ctx context.Context, line string) {
	if progress := application.RunProgressOf(ctx); progress != nil {
		_, _ = io.WriteString(progress, "  wait    "+line+"\n")
	}
	if t.notice != nil {
		t.notice(line)
	}
}

// Checks says of the host's slots what a suite that holds the gate lock asks.
var _ application.RunSlotHolder = (*Checks)(nil)

// TryRunSlot implements application.RunSlots: TestRuns.TryTake under the name a
// run of rig's tests takes its slot by.
func (c *Checks) TryRunSlot(ctx context.Context, rig string) (context.Context, func(), bool, error) {
	return c.runs.TryTake(ctx, application.TestRunHolder(ctx, "tests of "+rig))
}

// AwaitRunSlot implements application.RunSlots: TestRuns.Await under that name.
func (c *Checks) AwaitRunSlot(ctx context.Context, rig string, said func(line string)) error {
	return c.runs.Await(ctx, application.TestRunHolder(ctx, "tests of "+rig), said)
}

// HoldRunSlot implements application.RunSlotHolder: TestRuns.Hold under that name.
func (c *Checks) HoldRunSlot(ctx, wait context.Context, rig string, said func(line string)) (context.Context, func(), error) {
	return c.runs.Hold(ctx, wait, application.TestRunHolder(ctx, "tests of "+rig), said)
}
