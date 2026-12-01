package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// owedWatch is the watcher over the fixture's index, on a clock the test sets.
func (f *owedFixture) owedWatch(log *apptest.FakeEventLog, now *time.Time) *application.OwedWatch {
	return &application.OwedWatch{
		Owed: application.PosternOwed{
			Postern: f.backend, Cipher: f.cipher, Keys: stubPosternKeys{pubKey: sendMayorKey}, Notes: f.tracker,
			GovernorKey: releaseTapGovernorKey,
		},
		Notes: f.tracker, Log: log, Now: func() time.Time { return *now },
	}
}

func owedEvents(t *testing.T, log *apptest.FakeEventLog) []events.Event {
	t.Helper()
	all, err := log.Since(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var owed []events.Event
	for _, ev := range all {
		if ev.Kind == events.KindOwed {
			owed = append(owed, ev)
		}
	}
	return owed
}

// A post of his that has passed OwedGrace with no answer is one owed event, for
// the Mayor, once: the watch finds it however far back it stands, and the seat
// that waits on owed wakes on it (mw-gq6.1806).
func TestTheFollowerRaisesOneOwedEventForAPostThatGoesUnanswered(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 20*time.Hour)
	log := &apptest.FakeEventLog{}
	now := owedNow
	watch := f.owedWatch(log, &now)

	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	raised := owedEvents(t, log)
	if len(raised) != 1 {
		t.Fatalf("expected one owed event, got %+v", raised)
	}
	owed, ok := events.OwedOf(raised[0])
	if !ok || owed.Seat != "mayor" || owed.Txid != owedHis1 || !strings.Contains(owed.Text, "hold button") {
		t.Fatalf("expected the owed event to name the Mayor and his post, got %+v (%v)", raised[0], ok)
	}
	if !(application.Subscription{Seat: "mayor", Kinds: []string{events.KindOwed}}).Matches(raised[0]) {
		t.Error("the Mayor's wait for owed does not end on the owed event")
	}
	if (application.Subscription{Seat: "deputy", Kinds: []string{events.KindOwed}}).Matches(raised[0]) {
		t.Error("the Deputy's wait for owed ended on the Mayor's owed event")
	}

	// Looked at again, later: the same post is not told twice.
	now = now.Add(time.Hour)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := owedEvents(t, log); len(again) != 1 {
		t.Fatalf("expected the post to be told once, got %d owed events: %+v", len(again), again)
	}
}

// A post inside OwedGrace is not owed yet, and a look less than Every after the
// last reads nothing.
func TestTheOwedWatchWaitsOutTheGraceAndRateLimitsItsReads(t *testing.T) {
	f := newOwedFixture()
	f.his(t, owedHis1, "a fresh post", "", 5*time.Minute)
	log := &apptest.FakeEventLog{}
	now := owedNow
	watch := f.owedWatch(log, &now)

	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := owedEvents(t, log); len(got) != 0 {
		t.Fatalf("a post of 5 minutes is not owed yet, got %+v", got)
	}
	reads := f.backend.Reads()
	now = now.Add(time.Minute)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.backend.Reads() != reads {
		t.Errorf("a look a minute after the last read the postern again")
	}
	now = now.Add(10 * time.Minute)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := owedEvents(t, log); len(got) != 1 {
		t.Fatalf("expected the post owed after the grace, got %+v", got)
	}
}

// A post that is answered is forgotten, and an owed one that comes again, its
// answer not being what clears it, is told once more.
func TestTheOwedWatchForgetsAnAnsweredPost(t *testing.T) {
	f := newOwedFixture()
	f.his(t, owedHis1, "first", "", time.Hour)
	log := &apptest.FakeEventLog{}
	now := owedNow
	watch := f.owedWatch(log, &now)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	marks, _ := f.tracker.NotesWithPrefix(context.Background(), application.OwedRaisedPrefix)
	if len(marks) != 1 {
		t.Fatalf("expected one post marked told, got %v", marks)
	}
	f.ours(t, "direct:answer", 0)
	now = now.Add(time.Hour)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if marks, _ := f.tracker.NotesWithPrefix(context.Background(), application.OwedRaisedPrefix); len(marks) != 0 {
		t.Fatalf("expected the mark of an answered post to go, got %v", marks)
	}
	if got := owedEvents(t, log); len(got) != 1 {
		t.Fatalf("expected the one owed event, got %+v", got)
	}
}

// The follower calls the watch each pass, and the owed event is in the log
// the seats' waits read.
func TestEventFollowCallsTheOwedWatchEachPass(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 20*time.Hour)
	log := &apptest.FakeEventLog{}
	now := owedNow
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	follow := application.EventFollow{
		Head:    &apptest.FakeHead{Heads: []string{"a"}},
		Log:     log,
		Feed:    apptest.NewFakeTracker(),
		Cursors: &apptest.FakeFollowCursors{},
		Publish: func(context.Context) error { return nil },
		Owing:   f.owedWatch(log, &now),
		Every:   time.Second,
		Sleep:   func(context.Context, time.Duration) error { stop(); return ctx.Err() },
	}
	if err := follow.Run(ctx); err != nil {
		t.Fatalf("the follower ended with %v, want a clean stop", err)
	}
	if got := owedEvents(t, log); len(got) != 1 {
		t.Fatalf("expected the follower to write the one owed event, got %+v", got)
	}
}

// OwedWatch reads cheaply every Every: a second look, when nothing new has
// arrived in the index, asks a handful of requests, not the whole walk back
// again; a record that has arrived is read and no more (mw-gq6.1808).
func TestTheOwedWatchesSecondReadAsksAHandfulOfRequests(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 20*time.Hour)
	log := &apptest.FakeEventLog{}
	now := owedNow
	watch := f.owedWatch(log, &now)

	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := f.backend.Pages()
	if first < 20 {
		t.Fatalf("expected the first read to walk back (more than 20 requests), made %d", first)
	}

	now = now.Add(4 * time.Minute)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if second := f.backend.Pages() - first; second > 5 {
		t.Errorf("a second read with nothing new made %d requests, want a handful (at most 5)", second)
	}

	f.backFiller(now)
	f.backFiller(now)
	before := f.backend.Pages()
	now = now.Add(4 * time.Minute)
	if err := watch.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if third := f.backend.Pages() - before; third > 5 {
		t.Errorf("a read with two new records made %d requests, want a handful (at most 5)", third)
	}
	if raised := owedEvents(t, log); len(raised) != 1 {
		t.Fatalf("expected his post still told once, got %+v", raised)
	}
}
