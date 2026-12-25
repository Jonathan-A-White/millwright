package application_test

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2170: a nightly or shadow run the home began itself (free when it
// began, or handed back to it) then waited at the home's gate lock, and was never
// handed to a host with room.

// theHolder is the home's gate lock as the run's own goroutine changes it while
// the follower reads it.
type theHolder struct{ by atomic.Value }

func (h *theHolder) take(by string) { h.by.Store(by) }

func (h *theHolder) holder() string {
	by, _ := h.by.Load().(string)
	return by
}

// waitAtHome is the home's own run waiting at its gate lock: it ends handed on
// once asks is asked, and runs through when it never is.
func waitAtHome(ctx context.Context, asks *apptest.FakeBatchHandOn) error {
	until := time.After(hangGuard)
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	for !asks.Asked(ctx, "lampas") {
		select {
		case <-until:
			return nil
		case <-look.C:
		}
	}
	return application.ErrRunHandedOn
}

func TestANightlyRunWaitingOnTheHomeMovesWhenAHostHasRoom(t *testing.T) {
	t.Run("suite begun on a free home", func(t *testing.T) {
		a := newNightlySuite(t)
		lock := a.lock()
		asks := &apptest.FakeBatchHandOn{}
		a.homeHandOns(application.NightlySuiteKind, asks)
		a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 2)}
		a.runAtHome = func(ctx context.Context, _ string) error {
			lock.take("mw-gq6.894 check")
			return waitAtHome(ctx, asks)
		}
		a.run()
		if got, want := a.elsewhere.Ran(), []string{"cloud9 suite lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the suite handed to cloud9, got %v", got)
		}
		if got, want := asks.Asks(), []string{"lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the home asked once, got %v", got)
		}
		if asks.Asked(context.Background(), "lampas") {
			t.Fatal("expected the ask removed once the home's run had ended")
		}
	})
	t.Run("suite moved back to the home", func(t *testing.T) {
		a := newNightlySuite(t)
		lock := a.lock()
		asks := &apptest.FakeBatchHandOn{}
		a.homeHandOns(application.NightlySuiteKind, asks)
		lock.take("mw-gq6.894 check")
		rooms := takenAfterwards("cloud9", "cloud14")
		a.elsewhere.RoomsAt = func(call int) []application.BatchRoom {
			if call == 2 {
				lock.take("")
			}
			return rooms(call)
		}
		a.elsewhere.Goes = waitsThere(a.elsewhere, "cloud9")
		a.runAtHome = func(ctx context.Context, _ string) error {
			lock.take("mw-gq6.895 check")
			return waitAtHome(ctx, asks)
		}
		a.run()
		if got, want := a.elsewhere.Ran(), []string{"cloud9 suite lampas", "cloud14 suite lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the suite moved on from the home to cloud14, got %v", got)
		}
		if !reflect.DeepEqual(a.local, []string{"lampas"}) {
			t.Fatalf("expected the one run on the home, got %v", a.local)
		}
	})
	t.Run("timing", func(t *testing.T) {
		f := newTimingNight(t)
		w := newSuiteBesideTheGateLock(t, nil)
		gate, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
		mustDo(t, err)
		defer func() { _ = gate.Holding.Release(context.Background()) }()
		asks := &apptest.FakeBatchHandOn{}
		elsewhere := &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{free("cloud9", 1)}}
		var looks int
		f.place(elsewhere, func() string {
			// free when the run is begun, held from then on
			if looks++; looks == 1 {
				return ""
			}
			return "mw-gq6.894 check"
		})
		f.night.Where.HomeHandOns = map[string]application.BatchHandOn{application.NightlyTimingKind: asks}
		f.night.GateLock, f.night.HandOn, f.night.HandOnPoll = w.gate, asks, time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
		defer cancel()
		mustDo(t, f.night.Job().Run(ctx))
		if got, want := elsewhere.Ran(), []string{"cloud9 timing lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the timing run handed to cloud9, got %v", got)
		}
		if ran := f.runner.Ran(); len(ran) != 0 {
			t.Fatalf("expected no tests run on the home, got %+v", ran)
		}
	})
	t.Run("shadow", func(t *testing.T) {
		h := newShadowedHome(t)
		h.landed(aShortLanding(1))
		asks := &apptest.FakeBatchHandOn{}
		lock := &theHolder{}
		var there []string
		h.jobs.Where = application.NightlyPlace{Host: "laptop", Load: &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 1, Cores: 20}},
			GateHolder: lock.holder, HandOnEvery: time.Millisecond,
			Elsewhere:   &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{free("cloud9", 2)}},
			HomeHandOns: map[string]application.BatchHandOn{application.NightlyShadowKind: asks}}
		h.jobs.Here = func(ctx context.Context, _ string, _ application.BatchMetric) error {
			lock.take("mw-gq6.894 check")
			return waitAtHome(ctx, asks)
		}
		h.jobs.There = func(_ context.Context, host, _ string, _ application.BatchMetric) error {
			there = append(there, host)
			return nil
		}
		mustDo(t, h.pass())
		if want := []string{"cloud9"}; !reflect.DeepEqual(there, want) {
			t.Fatalf("expected the shadow run handed to cloud9, got %v", there)
		}
	})
}

// homeHandOns gives the nightly suite's place the home's asks for kind.
func (a *aNightlySuite) homeHandOns(kind string, asks *apptest.FakeBatchHandOn) {
	a.suite.Where.HomeHandOns = map[string]application.BatchHandOn{kind: asks}
}

// lock puts a holder that is safe to change under the home's own run in the
// place of the suite's.
func (a *aNightlySuite) lock() *theHolder {
	h := &theHolder{}
	a.suite.Where.GateHolder = h.holder
	return h
}

// A run that has begun a test line is never moved: it does not read the ask, so it
// ends as it ran and nothing is run elsewhere.
func TestANightlyRunOnTheHomeThatDoesNotTakeTheAskIsNotRunAgain(t *testing.T) {
	a := newNightlySuite(t)
	lock := a.lock()
	asks := &apptest.FakeBatchHandOn{}
	a.homeHandOns(application.NightlySuiteKind, asks)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 2)}
	a.runAtHome = func(ctx context.Context, _ string) error {
		lock.take("mw-gq6.894 check")
		_ = waitAtHome(ctx, asks)
		return nil // the ask came too late: it had the lock
	}
	a.run()
	if got := a.elsewhere.Ran(); len(got) != 0 {
		t.Fatalf("expected nothing run elsewhere, got %v", got)
	}
}

// The home that handed a run on is not handed it back, nor is a host that handed
// it on asked again: with no other host the run waits where it is.
func TestANightlyRunHandedOnByTheHomeIsNotMovedInACircle(t *testing.T) {
	a := newNightlySuite(t)
	lock := a.lock()
	asks := &apptest.FakeBatchHandOn{}
	a.homeHandOns(application.NightlySuiteKind, asks)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 2)}
	a.runAtHome = func(ctx context.Context, _ string) error {
		lock.take("mw-gq6.894 check")
		return waitAtHome(ctx, asks)
	}
	a.elsewhere.Goes = func(context.Context, string, string, string) error {
		lock.take("")
		a.elsewhere.RoomsAt = func(int) []application.BatchRoom {
			room := free("cloud9", 2)
			room.GateHeldBy = "mw-x check"
			return []application.BatchRoom{room}
		}
		return nil
	}
	a.run()
	if got, want := a.elsewhere.Ran(), []string{"cloud9 suite lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the one run on cloud9, got %v", got)
	}
	if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
		t.Fatalf("expected cloud9 never asked to hand back, got %v", got)
	}
}
