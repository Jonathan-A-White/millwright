package application_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

type watchKey struct{}

// saidBuffer is what a watch says, written by its own goroutines while the
// test reads it.
type saidBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *saidBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *saidBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// waitFor waits, ten seconds at most, until the watch has said text: what its
// goroutines say comes when the host lets them run, so a test never sleeps a
// fixed time for it (mw-gq6.440).
func (s *saidBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(hangguard.Bound); !strings.Contains(s.String(), text); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the watch had not said %q in %s; it said %q", text, hangguard.Bound, s.String())
		}
	}
}

func (watchKey) PublicKey() (string, string, error) { return "02aa", "", nil }

func TestGristWatchReportsAGristAlreadyWaitingOnItsFirstReadThenOnlyNewOnes(t *testing.T) {
	postern := apptest.NewFakePostern()
	postern.AddRecord(application.PosternRecord{Txid: "direct:old", Class: application.GristClass, To: "02aa"})
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: 5 * time.Second, Now: func() time.Time { return now }}
	reason, ok := watch.Waiting(context.Background())
	if !ok || !strings.Contains(reason, "direct:old") {
		t.Fatalf("a grist waiting before the watch began gave %q, %v; the first read reports it", reason, ok)
	}
	postern.AddRecord(application.PosternRecord{Txid: "direct:new", Class: application.GristClass, To: "02aa"})
	if _, ok := watch.Waiting(context.Background()); ok {
		t.Fatal("the backend was read again within Every")
	}
	now = now.Add(5 * time.Second)
	reason, ok = watch.Waiting(context.Background())
	if !ok || !strings.Contains(reason, "direct:new") || strings.Contains(reason, "direct:old") {
		t.Fatalf("a new grist gave %q, %v", reason, ok)
	}
	postern.AddRecord(application.PosternRecord{Txid: "direct:x", Class: application.GristClass, To: "02bb"})
	postern.AddRecord(application.PosternRecord{Txid: "direct:y", Class: "message", To: "02aa"})
	now = now.Add(5 * time.Second)
	if reason, ok := watch.Waiting(context.Background()); ok {
		t.Fatalf("a record for another key or class gave %q", reason)
	}
}

func TestGristWatchReadsFourTimesASecondUnlessToldOtherwise(t *testing.T) {
	if application.DefaultGristWatchEvery != 250*time.Millisecond {
		t.Fatalf("DefaultGristWatchEvery is %v, want 250ms", application.DefaultGristWatchEvery)
	}
}

// arrivalNoticed polls the watch every step of the fake clock and reports how
// long after the grist arrived it was noticed.
func arrivalNoticed(t *testing.T, watch *application.GristWatch, postern *apptest.FakePostern, now *time.Time, arriveAfter, step time.Duration) time.Duration {
	t.Helper()
	watch.Waiting(context.Background()) // the first read
	start := *now
	var arrived time.Time
	for *now = start; now.Sub(start) < time.Minute; *now = now.Add(step) {
		if arrived.IsZero() && now.Sub(start) >= arriveAfter {
			postern.AddRecord(application.PosternRecord{Txid: "direct:late", Class: application.GristClass, To: "02aa"})
			arrived = *now
		}
		if _, ok := watch.Waiting(context.Background()); ok {
			return now.Sub(arrived)
		}
	}
	t.Fatal("the grist was never noticed")
	return 0
}

func TestGristWatchNoticesAGristThatArrivesJustAfterAPollWithinAThirdOfASecond(t *testing.T) {
	postern := apptest.NewFakePostern()
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Now: func() time.Time { return now }}
	// The grist lands 0.1 s after a poll.
	got := arrivalNoticed(t, watch, postern, &now, 100*time.Millisecond, 50*time.Millisecond)
	if got > 300*time.Millisecond {
		t.Fatalf("a grist 0.1 s after a poll was noticed %v after it arrived, want within 0.3 s", got)
	}
}

func TestGristWatchCostsNoMoreThanItsPollRateInAnIdleHour(t *testing.T) {
	postern := apptest.NewFakePostern()
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Now: func() time.Time { return now }}
	start := now
	for ; now.Sub(start) <= time.Hour; now = now.Add(100 * time.Millisecond) {
		if _, ok := watch.Waiting(context.Background()); ok {
			t.Fatal("a grist was noticed in an hour with none")
		}
	}
	if got, most := postern.Reads(), 14401; got > most {
		t.Fatalf("an idle hour cost %d reads, want at most %d (four a second)", got, most)
	}
}

// openStream runs a watch over a fake backend that offers its event stream and
// waits until the watch has taken in the stream's hello, so the read the hello
// asks for is the caller's next one.
func openStream(t *testing.T, postern *apptest.FakePostern, now *time.Time) *application.GristWatch {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	watch := &application.GristWatch{
		Postern: postern, Stream: postern, Keys: watchKey{}, Now: func() time.Time { return *now },
		Backstop: 30 * time.Second, Retry: time.Millisecond,
	}
	watch.Waiting(ctx) // the first read opens the stream
	waitForHello(t, postern)
	return watch
}

// waitForHello waits until the watch has taken in the stream's hello, which
// comes some time after the stream counts in FakePostern.Streams.
func waitForHello(t *testing.T, postern *apptest.FakePostern) {
	t.Helper()
	for deadline := time.Now().Add(hangguard.Bound); postern.Hellos() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the event stream's hello was not taken in within %s", hangguard.Bound)
		}
	}
}

// waitForCount waits until count is at least want: what the watch's goroutines
// do comes when the host lets them run, so no fixed sleep stands for it.
func waitForCount(t *testing.T, what string, count func() int, want int) {
	t.Helper()
	for deadline := time.Now().Add(hangguard.Bound); count() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("there were %d %s in %s, want %d", count(), what, hangguard.Bound, want)
		}
	}
}

func TestGristWatchReadsAtOnceWhenTheStreamSaysARecordCameAndNotOtherwise(t *testing.T) {
	readsAtOnceOnlyWhenSaid(t, apptest.NewFakePostern())
}

// mw-gq6.2155: on a loaded host the hello came after the read the test counted
// from, so the read it asks for fell where none was expected.
func TestGristWatchReadsAtOnceOnlyWhenSaidThoughTheStreamsHelloComesLate(t *testing.T) {
	postern := apptest.NewFakePostern()
	postern.BeforeHello = func() { time.Sleep(50 * time.Millisecond) }
	readsAtOnceOnlyWhenSaid(t, postern)
}

func readsAtOnceOnlyWhenSaid(t *testing.T, postern *apptest.FakePostern) {
	t.Helper()
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := openStream(t, postern, &now)
	watch.Waiting(context.Background()) // the read the hello asks for
	before := postern.Reads()
	// openStream has waited for this: without that wait, a hello still on its
	// way comes here, and the read it asks for breaks the count below.
	waitForHello(t, postern)

	now = now.Add(200 * time.Millisecond)
	if _, ok := watch.Waiting(context.Background()); ok || postern.Reads() != before {
		t.Fatalf("with the stream open and nothing said, the backend was read (%d reads, was %d)", postern.Reads(), before)
	}
	postern.AddRecord(application.PosternRecord{Txid: "direct:pushed", Class: application.GristClass, To: "02aa"})
	now = now.Add(100 * time.Millisecond)
	reason, ok := watch.Waiting(context.Background())
	if !ok || !strings.Contains(reason, "direct:pushed") {
		t.Fatalf("a grist the stream announced gave %q, %v", reason, ok)
	}
}

func TestGristWatchWithTheStreamOpenReadsOnlyAsABackstopInAnIdleHour(t *testing.T) {
	postern := apptest.NewFakePostern()
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := openStream(t, postern, &now)
	watch.Waiting(context.Background()) // the read the hello asks for
	before := postern.Reads()
	start := now
	for ; now.Sub(start) <= time.Hour; now = now.Add(time.Second) {
		watch.Waiting(context.Background())
	}
	if got, most := postern.Reads()-before, 121; got > most {
		t.Fatalf("an idle hour with the stream open cost %d reads, want at most %d (one in 30 s)", got, most)
	}
}

// countedStream counts the times its event stream was asked for.
type countedStream struct {
	application.PosternStream
	attempts atomic.Int64
}

func (c *countedStream) Events(ctx context.Context, onEvent func(application.PosternEvent) error) error {
	c.attempts.Add(1)
	return c.PosternStream.Events(ctx, onEvent)
}

func TestGristWatchPollsEverySecondWhileTheStreamIsRefusedAndSaysSoOnce(t *testing.T) {
	postern := apptest.NewFakePostern()
	postern.StreamErr = errors.New("403 forbidden")
	var said saidBuffer
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &countedStream{PosternStream: postern}
	watch := &application.GristWatch{Postern: postern, Stream: stream, Keys: watchKey{}, Now: func() time.Time { return now }, Retry: time.Millisecond, Err: &said}
	watch.Waiting(ctx)
	said.waitFor(t, "403 forbidden")
	// Several more refused attempts, to be said no more.
	waitForCount(t, "attempts at the stream", func() int { return int(stream.attempts.Load()) }, 4)
	for range 3 {
		now = now.Add(time.Second)
		watch.Waiting(ctx)
	}
	postern.AddRecord(application.PosternRecord{Txid: "direct:polled", Class: application.GristClass, To: "02aa"})
	now = now.Add(time.Second)
	if _, ok := watch.Waiting(ctx); !ok {
		t.Fatal("with the stream refused, a grist was not found by the poll")
	}
	if n := strings.Count(said.String(), "403 forbidden"); n != 1 {
		t.Fatalf("said %q, want the refusal once", said.String())
	}
}

func TestGristWatchSaysAFailedReadOnceAndTriesAgain(t *testing.T) {
	postern := apptest.NewFakePostern()
	postern.Err = errors.New("backend down")
	var said bytes.Buffer
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Second, Now: func() time.Time { return now }, Err: &said}
	for range 3 {
		now = now.Add(time.Second)
		if _, ok := watch.Waiting(context.Background()); ok {
			t.Fatal("a failed read is a grist")
		}
	}
	if strings.Count(said.String(), "backend down") != 1 {
		t.Fatalf("said %q, want the failure once", said.String())
	}
	postern.Err = nil
	now = now.Add(time.Second)
	watch.Waiting(context.Background()) // bearings
	postern.AddRecord(application.PosternRecord{Txid: "direct:1", Class: application.GristClass, To: "02aa"})
	now = now.Add(time.Second)
	if _, ok := watch.Waiting(context.Background()); !ok {
		t.Fatal("a grist after the backend came back did not spring")
	}
}

// A cold read of a long index is cut part-way (a timeout after some pages): the
// pages read are not thrown away, the next read carries on from them rather than
// from the start, and every grist is reported once across the cut.
func TestGristWatchCarriesOnFromTheRecordsAColdReadGotBeforeItWasCut(t *testing.T) {
	postern := apptest.NewFakePostern()
	for i, txid := range []string{"direct:a", "direct:b", "direct:c", "direct:d"} {
		to := "02bb"
		if i == 1 || i == 3 {
			to = "02aa"
		}
		postern.AddRecord(application.PosternRecord{Txid: txid, Class: application.GristClass, To: to})
	}
	postern.CutNextRead(3, errors.New("timed out"))
	var said bytes.Buffer
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Second, Now: func() time.Time { return now }, Err: &said}

	var reports []string
	if reason, ok := watch.Waiting(context.Background()); ok {
		reports = append(reports, reason)
	}
	now = now.Add(time.Second)
	if reason, ok := watch.Waiting(context.Background()); ok {
		reports = append(reports, reason)
	}
	now = now.Add(time.Second)
	if reason, ok := watch.Waiting(context.Background()); ok {
		reports = append(reports, reason)
	}

	if got, want := postern.Sinces(), []int64{0, 3, 4}; !equalInts(got, want) {
		t.Fatalf("the reads asked from %v, want %v: the read after the cut carries on, and does not start again from 0", got, want)
	}
	if len(reports) != 2 || !strings.Contains(reports[0], "direct:b") || !strings.Contains(reports[1], "direct:d") {
		t.Fatalf("the grists reported were %q, want direct:b once (from the cut read) and direct:d once", reports)
	}
	if strings.Count(said.String(), "timed out") != 1 {
		t.Fatalf("said %q, want the cut said once", said.String())
	}
}

func equalInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGristWatchNotesWhenItNoticedEachNewGristAndNotTheOnesAlreadyWaiting(t *testing.T) {
	postern := apptest.NewFakePostern()
	postern.AddRecord(application.PosternRecord{Txid: "direct:old", Class: application.GristClass, To: "02aa"})
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	notices := application.NewGristNotices()
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Second, Notices: notices, Now: func() time.Time { return now }}
	watch.Waiting(context.Background())
	now = now.Add(7 * time.Second)
	postern.AddRecord(application.PosternRecord{Txid: "direct:new", Class: application.GristClass, To: "02aa"})
	postern.AddRecord(application.PosternRecord{Txid: "direct:other", Class: application.GristClass, To: "02bb"})
	watch.Waiting(context.Background())

	if at, ok := notices.Take("direct:new"); !ok || !at.Equal(now) {
		t.Errorf("the new grist was noticed at %v (%v), want %v", at, ok, now)
	}
	if _, ok := notices.Take("direct:new"); ok {
		t.Error("a notice taken stays")
	}
	for _, txid := range []string{"direct:old", "direct:other"} {
		if _, ok := notices.Take(txid); ok {
			t.Errorf("%s was noticed, but is the dispatch tick's or another key's", txid)
		}
	}
}

func TestGristNoticesKeepTheFirstNoticeAndDropTheOnesLeftAnHour(t *testing.T) {
	var none *application.GristNotices
	none.Note("direct:a", time.Now())
	if _, ok := none.Take("direct:a"); ok {
		t.Fatal("a nil set of notices holds one")
	}
	notices := application.NewGristNotices()
	first := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	notices.Note("direct:a", first)
	notices.Note("direct:a", first.Add(time.Minute))
	notices.Note("direct:b", first.Add(2*time.Hour))
	if _, ok := notices.Take("direct:a"); ok {
		t.Error("a notice left more than an hour stays")
	}
	if at, ok := notices.Take("direct:b"); !ok || !at.Equal(first.Add(2*time.Hour)) {
		t.Errorf("direct:b noticed at %v (%v)", at, ok)
	}
	notices.Note("direct:c", first)
	notices.Note("direct:c", first.Add(time.Minute))
	if at, _ := notices.Take("direct:c"); !at.Equal(first) {
		t.Errorf("the first notice stands, got %v", at)
	}
}

// gristSpringRig is a follower's springer over one grist job whose watch reads
// a fake backend, with the passes the job runs counted. Its cycles are the
// test's to run: the follower's own pace is not in it.
type gristSpringRig struct {
	postern *apptest.FakePostern
	watch   *application.GristWatch
	spring  *application.EventSpring
	job     application.SpringJob
	ran     chan struct{}
}

func newGristSpringRig(t *testing.T) *gristSpringRig {
	t.Helper()
	r := &gristSpringRig{postern: apptest.NewFakePostern(), ran: make(chan struct{}, 16)}
	r.watch = &application.GristWatch{Postern: r.postern, Keys: watchKey{}, Every: 10 * time.Millisecond}
	r.job = application.GristJob(r.watch, func(context.Context) error {
		r.ran <- struct{}{}
		return nil
	})
	return r
}

// start runs the first cycle, which only takes the backend's bearings, with
// the job as r.job is now.
func (r *gristSpringRig) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		r.spring.Wait()
	})
	r.spring = &application.EventSpring{Log: &apptest.FakeEventLog{}, Host: "laptop", Jobs: []application.SpringJob{r.job}}
	if err := r.spring.Spring(ctx); err != nil {
		t.Fatal(err)
	}
}

// waitForAPass waits on the hang guard's bound: the rig runs no cycle of the
// follower, so only the watch can spring the job, and how soon it does is not
// measured here.
func (r *gristSpringRig) waitForAPass(t *testing.T) {
	t.Helper()
	select {
	case <-r.ran:
	case <-hangguard.After():
		t.Fatalf("no pass of the mill began within %v of a grist arriving, with the follower running no cycle", hangguard.Bound)
	}
}

// The wake was 1.1-1.7 s live with a 1 s poll (mw-46z0my.8): the watch was
// asked once in each cycle of the follower, which is a second of sleep plus
// the cycle's own work, so a grist waited for the next cycle on top of the
// time the backend's whole-second sent time costs. The watch reads on its own
// pace, and a grist it finds springs the job at once.
func TestAGristSpringsTheMillWithoutWaitingForTheFollowersNextCycle(t *testing.T) {
	r := newGristSpringRig(t)
	r.job.Watch = r.watch.Watch
	r.start(t)
	r.postern.AddRecord(application.PosternRecord{Txid: "direct:fast", Class: application.GristClass, To: "02aa"})
	r.waitForAPass(t)
}

func TestGristWatchLoopReadsOnlyWhileItsGateIsOpen(t *testing.T) {
	r := newGristSpringRig(t)
	var open atomic.Bool
	var asked atomic.Int64
	r.watch.Gate = func(context.Context) bool {
		asked.Add(1)
		return open.Load()
	}
	r.job.Watch = r.watch.Watch
	r.postern.AddRecord(application.PosternRecord{Txid: "direct:waiting", Class: application.GristClass, To: "02aa"})
	r.start(t)
	// The first look asks the gate once; the third ask is the loop's second, so
	// its first turn is over.
	waitForCount(t, "asks of the gate", func() int { return int(asked.Load()) }, 3)
	if reads := r.postern.Reads(); reads != 0 {
		t.Fatalf("the backend was read %d times with the gate shut", reads)
	}
	open.Store(true)
	r.waitForAPass(t)
}

// lateReads is a backend whose reads after the first two, the first look's and
// the loop's own, take late: a loaded host slow with the read the hello asks for.
type lateReads struct {
	*apptest.FakePostern
	late  time.Duration
	asked atomic.Int64
}

func (l *lateReads) Messages(ctx context.Context, since int64) ([]application.PosternRecord, error) {
	if l.asked.Add(1) > 2 {
		time.Sleep(l.late)
	}
	return l.FakePostern.Messages(ctx, since)
}

// mw-gq6.2169: a sleep stood for the hello's read, so a read later than it took
// the record itself, and the test passed with the message event waking nothing.
func TestGristWatchLoopReadsAtOnceWhenSaidThoughTheHellosReadComesLate(t *testing.T) {
	r := newGristSpringRig(t)
	r.watch.Postern = &lateReads{FakePostern: r.postern, late: 200 * time.Millisecond}
	loopReadsAtOnceWhenSaid(t, r)
}

func TestGristWatchLoopReadsAtOnceWhenTheStreamSaysARecordCameWithTheBackstopAnHour(t *testing.T) {
	loopReadsAtOnceWhenSaid(t, newGristSpringRig(t))
}

func loopReadsAtOnceWhenSaid(t *testing.T, r *gristSpringRig) {
	t.Helper()
	hello := make(chan struct{})
	sayHello := sync.OnceFunc(func() { close(hello) })
	t.Cleanup(sayHello)
	r.postern.BeforeHello = func() { <-hello }
	// The pace before the hello and the backstop after it are each far past the
	// hang guard, so only what the stream says can wake the loop in time.
	r.watch.Stream, r.watch.Retry = r.postern, time.Millisecond
	r.watch.Every, r.watch.Backstop = time.Hour, time.Hour
	r.job.Watch = r.watch.Watch
	r.start(t)
	waitForCount(t, "reads of the backend", r.postern.Reads, 2) // the first look's and the loop's own
	sayHello()
	waitForCount(t, "reads of the backend", r.postern.Reads, 3) // the read the hello asks for
	r.postern.AddRecord(application.PosternRecord{Txid: "direct:pushed", Class: application.GristClass, To: "02aa"})
	r.waitForAPass(t)
}

func TestGristWatchLoopWaitsASecondAfterAFailedReadAndSaysItOnce(t *testing.T) {
	r := newGristSpringRig(t)
	var said saidBuffer
	r.watch.Err = &said
	r.postern.Err = errors.New("backend down")
	r.job.Watch = r.watch.Watch
	started := time.Now()
	r.start(t)
	said.waitFor(t, "backend down")
	time.Sleep(300 * time.Millisecond)
	// Two reads, and one more for each whole second a loaded host made of it.
	elapsed := time.Since(started)
	if reads, most := r.postern.Reads(), 2+int(elapsed/time.Second); reads > most {
		t.Fatalf("a backend that is down was read %d times in %.1f s, want a second between reads", reads, elapsed.Seconds())
	}
	if strings.Count(said.String(), "backend down") != 1 {
		t.Fatalf("said %q, want the failure once", said.String())
	}
}

func TestGristWatchTimesTheReadThatFoundAGristAndNoOther(t *testing.T) {
	postern := apptest.NewFakePostern()
	var said bytes.Buffer
	now := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Second, Now: func() time.Time { return now }, Err: &said}
	watch.Waiting(context.Background()) // bearings, nothing found
	if said.Len() != 0 {
		t.Fatalf("a read that found nothing was timed: %q", said.String())
	}
	postern.AddRecord(application.PosternRecord{Txid: "direct:timed", Class: application.GristClass, To: "02aa"})
	now = now.Add(1250 * time.Millisecond)
	watch.Waiting(context.Background())
	for _, want := range []string{"grist watch", "read began 09:00:01.250", "took 0.000s", "grist direct:timed arrived", "1.250s after the read before"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("said %q, want it to hold %q", said.String(), want)
		}
	}
}

// The loop's pace is the time since the read began, taken from the watch's own
// clock (mw-gq6.1219): a clock that runs two hours in each read leaves nothing
// of an hour's pace to wait, so the loop reads again at once, with no sleep.
func TestGristWatchLoopKeepsItsPaceByTheInjectedClock(t *testing.T) {
	postern := apptest.NewFakePostern()
	var ticks atomic.Int64
	base := time.Date(2026, 11, 12, 16, 0, 0, 0, time.UTC)
	watch := &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Hour,
		Now: func() time.Time { return base.Add(time.Duration(ticks.Add(1)) * 2 * time.Hour) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watch.Watch(ctx, func(string) {})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	deadline := time.Now().Add(hangguard.Bound)
	for postern.Reads() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the loop read %d times: its pace waited on the host's clock, not the injected one", postern.Reads())
		}
		time.Sleep(time.Millisecond)
	}
}

// newCursorWatch is a watch over postern that keeps its place in cursor.
func newCursorWatch(postern *apptest.FakePostern, cursor application.GristWatchCursor, said *bytes.Buffer, now *time.Time) *application.GristWatch {
	return &application.GristWatch{Postern: postern, Keys: watchKey{}, Every: time.Second, Cursor: cursor, Err: said, Now: func() time.Time { return *now }}
}

func addCursorGrist(postern *apptest.FakePostern, txid string) {
	postern.AddRecord(application.PosternRecord{Txid: txid, Class: application.GristClass, To: "02aa"})
}

// mw-gq6.2033: a restarted follower asks from where the last one ended, finds
// the grist that came while it was down, and does not say an old one again.
func TestGristWatchKeepsItsPlaceAcrossARestartAndFindsOnlyWhatCameAfter(t *testing.T) {
	postern := apptest.NewFakePostern()
	for _, txid := range []string{"direct:a", "direct:b", "direct:c"} {
		addCursorGrist(postern, txid)
	}
	cursor := &apptest.FakeGristWatchCursor{}
	var said bytes.Buffer
	now := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
	old := newCursorWatch(postern, cursor, &said, &now)
	if _, ok := old.Waiting(context.Background()); !ok {
		t.Fatal("the first watch did not find the grists waiting")
	}
	addCursorGrist(postern, "direct:d") // arrives while the follower is down

	restarted := newCursorWatch(postern, cursor, &said, &now)
	reason, ok := restarted.Waiting(context.Background())
	sinces := postern.Sinces()
	if got := sinces[len(sinces)-1]; got != 3 {
		t.Fatalf("the new watch's first read asked from %d, want 3 (the kept place); all reads %v", got, sinces)
	}
	if !ok || !strings.Contains(reason, "direct:d") {
		t.Fatalf("the grist that came while the follower was down gave %q, %v", reason, ok)
	}
	for _, old := range []string{"direct:a", "direct:b", "direct:c"} {
		if strings.Contains(reason, old) {
			t.Fatalf("a grist the old watch had read was said again: %q", reason)
		}
	}
}

func TestGristWatchReadsFromZeroWithNoKeptPlaceOrOneItCannotReadAndSaysSoOnce(t *testing.T) {
	for name, cursor := range map[string]*apptest.FakeGristWatchCursor{
		"none":       {},
		"unreadable": {LoadErr: errors.New("garbled cursor file")},
	} {
		t.Run(name, func(t *testing.T) {
			postern := apptest.NewFakePostern()
			addCursorGrist(postern, "direct:a")
			var said bytes.Buffer
			now := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
			watch := newCursorWatch(postern, cursor, &said, &now)
			reason, ok := watch.Waiting(context.Background())
			if got := postern.Sinces(); len(got) != 1 || got[0] != 0 {
				t.Fatalf("the first read asked from %v, want 0", got)
			}
			if !ok || !strings.Contains(reason, "direct:a") {
				t.Fatalf("the cold read gave %q, %v", reason, ok)
			}
			for range 3 {
				now = now.Add(time.Second)
				addCursorGrist(postern, "direct:x")
				watch.Waiting(context.Background())
			}
			if name == "unreadable" && strings.Count(said.String(), "garbled cursor file") != 1 {
				t.Fatalf("said %q, want the unreadable place once", said.String())
			}
			if name == "none" && strings.Contains(said.String(), "cursor") {
				t.Fatalf("a missing place was said as a fault: %q", said.String())
			}
		})
	}
}

// A kept place past the backend's newest record (an index rebuilt) is seen at
// the first read, by the backend's head being below it: the watch says so and
// reads from 0, so a later grist is noticed.
func TestGristWatchWithAKeptPlacePastTheIndexReadsFromZeroAndStaysAwake(t *testing.T) {
	postern := apptest.NewFakePostern()
	addCursorGrist(postern, "direct:a")
	cursor := apptest.NewFakeGristWatchCursor(900)
	var said bytes.Buffer
	now := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
	watch := newCursorWatch(postern, cursor, &said, &now)
	watch.Waiting(context.Background())
	if !strings.Contains(said.String(), "past") {
		t.Fatalf("said %q, want the place past the index said", said.String())
	}
	now = now.Add(time.Second)
	addCursorGrist(postern, "direct:b")
	reason, ok := watch.Waiting(context.Background())
	if !ok || !strings.Contains(reason, "direct:b") {
		t.Fatalf("a grist after the rebuilt index gave %q, %v", reason, ok)
	}
	if saves := cursor.Saves(); len(saves) == 0 || saves[len(saves)-1] != 2 {
		t.Fatalf("the place saved was %v, want it to end at 2", saves)
	}
}

func TestGristWatchWritesItsPlaceOnlyWhenItMoves(t *testing.T) {
	postern := apptest.NewFakePostern()
	addCursorGrist(postern, "direct:a")
	cursor := &apptest.FakeGristWatchCursor{}
	var said bytes.Buffer
	now := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
	watch := newCursorWatch(postern, cursor, &said, &now)
	for range 5 {
		now = now.Add(time.Second)
		watch.Waiting(context.Background())
	}
	if got := cursor.Saves(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("five reads, one record: the place was written %v, want [1]", got)
	}
	addCursorGrist(postern, "direct:b")
	now = now.Add(time.Second)
	watch.Waiting(context.Background())
	if got := cursor.Saves(); len(got) != 2 || got[1] != 2 {
		t.Fatalf("after a new record the place was written %v, want [1 2]", got)
	}
}
