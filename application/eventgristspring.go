package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// GristJobName is the name of the follower's grist job in the log: its events'
// actor is grist-grind@host.
const GristJobName = "grist-grind"

// DefaultGristWatchEvery is how often a GristWatch reads the postern backend
// when it has no event stream. A read asks for the records after the newest
// seen, which is an empty page when nothing has come. A record's sent time is
// the app's whole seconds, rounded down, so the wake mw grist timing shows
// already holds half a second of that on average (mw-46z0my.8): a poll of a second on top
// of it, started once in each cycle of the follower, left the wake at 1.1-1.7
// s. A quarter of a second, kept by the watch's own loop, is two requests (a
// challenge and the read) four times a second.
const DefaultGristWatchEvery = 250 * time.Millisecond

// gristWatchAfterFailure is the least wait before a watch whose read failed
// reads again, so a backend that is down is not asked four times a second.
const gristWatchAfterFailure = time.Second

// gristWatchSlowRead is how long a read may take before the watch says so,
// whether or not it found a grist.
const gristWatchSlowRead = time.Second

// DefaultGristWatchBackstop is how often a GristWatch with its event stream
// open reads the backend anyway, in case the stream missed a record.
const DefaultGristWatchBackstop = 30 * time.Second

// gristWatchRetryMax is the longest a GristWatch waits before it opens its
// event stream again.
const gristWatchRetryMax = 30 * time.Second

// gristWatchTimeout is how long one read of the backend may take, so a backend
// that hangs holds the follower's cycle for no longer.
const gristWatchTimeout = 10 * time.Second

// GristWatchCursor keeps where a GristWatch has read to, between runs of the
// follower, so the first read of a new process asks from where the last ended
// and not from the start of the index.
type GristWatchCursor interface {
	// Load is the seq last saved, and false when none ever was.
	Load(ctx context.Context) (int64, bool, error)
	Save(ctx context.Context, seq int64) error
}

// GristWatch notices a new grist record for the mill key at the postern
// backend (postern's docs/protocol.md section 18), for the follower's grist
// job. It reads no grist: whether to answer it is the pass of the mill's.
type GristWatch struct {
	Postern Postern
	// Keys is the mill key file; its public key is the key a grist is for.
	Keys interface {
		PublicKey() (pubKeyHex string, address string, err error)
	}
	// Every is the least time between two reads of the backend while the
	// event stream is not open; zero is DefaultGristWatchEvery.
	Every time.Duration
	// Gate, when set, is asked before each read, which is made only when it
	// says true: the mill's home alone holds the mill key.
	Gate func(ctx context.Context) bool
	// Stream, when set, is the backend's event stream (postern's
	// docs/protocol.md section 10), which the watch holds open for as long as
	// it runs: a record the stream announces is read at once by Watch (at the
	// next Waiting when Watch is not running), and while the stream is open the
	// backend is read only every Backstop. A
	// stream the backend refuses or drops is opened again after Retry (zero is
	// a second, doubling to 30 s), and the watch reads every Every meanwhile.
	// Nil is no stream.
	Stream PosternStream
	// Backstop is the least time between two reads while the stream is open;
	// zero is DefaultGristWatchBackstop.
	Backstop time.Duration
	Retry    time.Duration
	// Cursor, when set, keeps the watch's place across restarts: loaded once,
	// before the first read, and saved when the place moves (never on a read
	// that moves nothing). Nil keeps the place in memory only.
	Cursor GristWatchCursor
	// Notices, when set, is told when each new grist was noticed, for the
	// pass the follower springs to record how long the wake took.
	Notices *GristNotices
	// Now is the clock; nil is time.Now. Err is where a failed read is said,
	// once for each distinct failure, and where a read that found a grist, or
	// took a second or more, is timed: when it began, how long it took, and
	// how long after the read before it. Nil says nothing.
	Now func() time.Time
	Err io.Writer

	mu      sync.Mutex
	taken   bool
	newest  int64
	last    time.Time
	said    string
	millKey string
	// loaded is whether the kept place was asked for; pending is the place it
	// gave, to be checked against the backend's head before it is trusted;
	// saved is the place last kept (or loaded), saveSaid the last failure to
	// keep it that was said.
	loaded   bool
	pending  int64
	saved    int64
	saveSaid string

	// nudge wakes Watch's loop when the stream announces a record.
	nudge     chan struct{}
	nudgeOnce sync.Once

	streaming atomic.Bool // the goroutine is started
	live      atomic.Bool // the stream is open
	heard     atomic.Bool // the stream announced a record not yet read
	head      atomic.Int64
	streamSay sync.Mutex
	streamErr string
}

// Waiting says whether a grist record for the mill key has reached the backend
// since the last time it was asked, or is waiting there the first time: the
// pass of the mill answers each grist once, so a grist the dispatch tick has
// already answered springs a pass that finds nothing to do. A read that fails
// is not a grist; it is tried again after Every.
func (w *GristWatch) Waiting(ctx context.Context) (string, bool) {
	reason, ok, _ := w.poll(ctx, false)
	return reason, ok
}

// Watch reads the backend on its own pace until ctx ends, and says
// wake(reason) for each grist it finds: SpringJob.Watch, so that a grist waits
// for no cycle of the follower. It reads every Every, or, while the event
// stream is open, when the stream announces a record and else every Backstop;
// the read before it is never waited on, so the pace holds when a read is slow.
func (w *GristWatch) Watch(ctx context.Context, wake func(reason string)) {
	w.openStream(ctx)
	for ctx.Err() == nil {
		now := w.clock()
		began := now()
		pace, failed := w.every(), false
		var reason string
		var ok bool
		if reason, ok, failed = w.poll(ctx, true); ok {
			wake(reason)
		}
		if w.live.Load() {
			pace = w.backstop()
		}
		if failed {
			pace = max(pace, gristWatchAfterFailure)
		}
		timer := time.NewTimer(max(pace-now().Sub(began), 0))
		select {
		case <-ctx.Done():
		case <-w.nudged():
		case <-timer.C:
		}
		timer.Stop()
	}
}

// clock is the watch's Now, or the host's clock when none is injected.
func (w *GristWatch) clock() func() time.Time {
	if w.Now != nil {
		return w.Now
	}
	//mw:realclock the watch's default clock, when no Now is injected
	return time.Now
}

func (w *GristWatch) every() time.Duration {
	if w.Every > 0 {
		return w.Every
	}
	return DefaultGristWatchEvery
}

func (w *GristWatch) backstop() time.Duration {
	if w.Backstop > 0 {
		return w.Backstop
	}
	return DefaultGristWatchBackstop
}

// nudged is the channel the stream announces a record on.
func (w *GristWatch) nudged() chan struct{} {
	w.nudgeOnce.Do(func() { w.nudge = make(chan struct{}, 1) })
	return w.nudge
}

// poll reads the backend unless it was read less than the pace ago, and
// reports a grist found, and whether the read failed. force reads anyway, for
// the loop that keeps the pace itself.
func (w *GristWatch) poll(ctx context.Context, force bool) (found string, ok, failed bool) {
	if w.Gate != nil && !w.Gate(ctx) {
		return "", false, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.openStream(ctx)
	now := w.clock()
	every := w.every()
	if w.live.Load() {
		every = w.backstop()
	}
	heard := w.heard.Swap(false)
	if !force && w.taken && !heard && now().Sub(w.last) < every {
		return "", false, false
	}
	previous := w.last
	began := now()
	w.last = began
	if w.millKey == "" {
		millKey, _, err := w.Keys.PublicKey()
		if err != nil {
			w.say(fmt.Errorf("reading the mill key: %w", err))
			return "", false, true
		}
		w.millKey = millKey
	}
	ctx, cancel := context.WithTimeout(ctx, gristWatchTimeout)
	defer cancel()
	if !w.loadPlace(ctx) {
		return "", false, true
	}
	records, err := w.Postern.Messages(ctx, w.newest)
	// A read cut after some pages keeps them: the records are looked at as any
	// are, and the next read asks from the cursor they reached, not from where
	// this one began, so a cold read of a long index gets further each time.
	var cut *PosternReadCut
	if errors.As(err, &cut) {
		records = cut.Records
		w.newest = max(w.newest, cut.Next)
	}
	if err != nil {
		if heard {
			w.heard.Store(true)
		}
		w.say(fmt.Errorf("reading the postern backend for grist: %w", err))
	} else {
		w.said = ""
	}
	// first stays true until a read gets to the end: what a cut read found is
	// still what was waiting before the watch began.
	first := !w.taken
	if err == nil {
		w.taken = true
	}
	seen := now()
	for _, r := range records {
		w.newest = max(w.newest, r.Seq)
		mine := r.Class == GristClass && r.To == w.millKey && r.Txid != ""
		if mine && !first {
			w.Notices.Note(r.Txid, seen)
		}
		if mine && found == "" {
			found = "grist " + r.Txid + " arrived"
		}
	}
	w.keepPlace(ctx)
	if found != "" || err == nil && seen.Sub(began) >= gristWatchSlowRead {
		w.timed(began, seen, previous, found)
	}
	return found, found != "", err != nil
}

// loadPlace takes the kept place, once, before the first read, so a new
// process asks from where the last one ended. No place, or one that cannot be
// read, is a read from 0 (the second said once). A place is trusted only when
// the backend's head has not fallen below it, which an index rebuilt does: the
// watch would then wait for records numbered past it that never come, so it
// says so and reads from 0. When the head cannot be read the read is not made
// and false is returned, and the next read tries again. w.mu is held.
func (w *GristWatch) loadPlace(ctx context.Context) bool {
	if w.Cursor == nil {
		return true
	}
	if !w.loaded {
		w.loaded = true
		seq, kept, err := w.Cursor.Load(ctx)
		if err != nil {
			w.say(fmt.Errorf("reading the grist watch's kept place, reading the postern backend from 0: %w", err))
			return true
		}
		if kept && seq > 0 {
			w.pending, w.saved = seq, seq
		}
	}
	if w.pending == 0 {
		return true
	}
	head, err := w.Postern.Head(ctx)
	if err != nil {
		w.say(fmt.Errorf("checking the grist watch's kept place against the postern backend: %w", err))
		return false
	}
	if head < w.pending {
		w.say(fmt.Errorf("the grist watch's kept place %d is past the postern backend's newest record %d (index rebuilt?): reading from 0", w.pending, head))
	} else {
		w.newest = w.pending
	}
	w.pending = 0
	return true
}

// keepPlace writes the place when it has moved since it was last kept, and
// not otherwise. A failure to write is said once for each distinct failure
// and does not stop the watch. w.mu is held.
func (w *GristWatch) keepPlace(ctx context.Context) {
	if w.Cursor == nil || w.pending != 0 || w.newest == w.saved {
		return
	}
	if err := w.Cursor.Save(ctx, w.newest); err != nil {
		if msg := err.Error(); w.Err != nil && w.saveSaid != msg {
			fmt.Fprintf(w.Err, "mw events follow: keeping the grist watch's place: %v\n", err)
			w.saveSaid = msg
		}
		return
	}
	w.saved, w.saveSaid = w.newest, ""
}

// timed says one read: when it began, how long it took, and how long after the
// read before it began, for the gap between a grist's sent time and the watch
// noticing it. w.mu is held.
func (w *GristWatch) timed(began, ended, previous time.Time, found string) {
	if w.Err == nil {
		return
	}
	what := "nothing"
	if found != "" {
		what = found
	}
	gap := "no read before"
	if !previous.IsZero() {
		gap = fmt.Sprintf("%.3fs after the read before", began.Sub(previous).Seconds())
	}
	fmt.Fprintf(w.Err, "mw events follow: grist watch: read began %s, took %.3fs, %s; %s\n",
		began.UTC().Format("15:04:05.000"), ended.Sub(began).Seconds(), what, gap)
}

// openStream starts, once, the goroutine that holds the event stream open for
// as long as ctx lives.
func (w *GristWatch) openStream(ctx context.Context) {
	if w.Stream == nil || w.streaming.Swap(true) {
		return
	}
	go func() {
		retry := w.Retry
		if retry <= 0 {
			retry = time.Second
		}
		wait := retry
		for ctx.Err() == nil {
			err := w.Stream.Events(ctx, func(e PosternEvent) error {
				switch e.Kind {
				case PosternEventHello:
					w.live.Store(true)
					wait = retry
					w.streamSaid("")
					// What came while the stream was down is read at once.
					w.heard.Store(true)
					w.nudgeWatch()
				case PosternEventMessage:
					w.heard.Store(true)
					w.nudgeWatch()
				}
				return nil
			})
			w.live.Store(false)
			if ctx.Err() != nil {
				return
			}
			w.streamSaid(fmt.Sprintf("the postern backend's event stream: %v", err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, gristWatchRetryMax)
		}
	}()
}

// nudgeWatch wakes Watch's loop, if it is running, to read at once.
func (w *GristWatch) nudgeWatch() {
	select {
	case w.nudged() <- struct{}{}:
	default:
	}
}

// streamSaid says the stream's failure once for each distinct failure; "" is
// the stream being well again.
func (w *GristWatch) streamSaid(msg string) {
	w.streamSay.Lock()
	defer w.streamSay.Unlock()
	if msg != "" && w.Err != nil && w.streamErr != msg {
		fmt.Fprintf(w.Err, "mw events follow: %s; reading for grist every %v instead\n", msg, w.every())
	}
	w.streamErr = msg
}

func (w *GristWatch) say(err error) {
	if w.Err != nil && w.said != err.Error() {
		fmt.Fprintf(w.Err, "mw events follow: %v\n", err)
	}
	w.said = err.Error()
}

// GristJob is one pass of the mill (mw grist grind): sprung by a new grist
// record for the mill key, with no clock of its own, for the dispatch tick
// still answers a grist left waiting. The first look springs a pass when the
// backend holds a grist for the mill key, for the pass answers each grist once,
// under its pass lock, so one already answered costs a pass that finds nothing
// to do. A host with no [grist] table has no such job. The pass is in flight at
// most once: a grist that arrives while it runs is one more pass when it ends.
func GristJob(watch *GristWatch, run func(context.Context) error) SpringJob {
	return SpringJob{Name: GristJobName, Probe: watch.Waiting, ProbeFirst: true, RunsAgent: true, Run: run}
}
