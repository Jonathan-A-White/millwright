package application_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2153: a nightly or shadow run handed to another host reads the
// follower's ask to hand itself on while it waits for its first turn at that
// host's gate lock.

// askedOnceQueued is a suite beside a gate lock a close-out holds, its ask made
// once the suite waits for that lock.
func askedOnceQueued(t *testing.T) (*aSuiteBesideTheHostsGateLock, application.Suite, *apptest.FakeBatchHandOn) {
	t.Helper()
	w := newSuiteBesideTheGateLock(t, nil)
	gate, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	mustDo(t, err)
	t.Cleanup(func() { _ = gate.Holding.Release(context.Background()) })
	asks := &apptest.FakeBatchHandOn{}
	suite := w.suite()
	suite.HandOn, suite.HandOnPoll = asks, time.Millisecond
	return w, suite, asks
}

func TestARunAskedToHandOnWhileItWaitsForTheGateLockRunsNothing(t *testing.T) {
	w, suite, asks := askedOnceQueued(t)
	ended := make(chan error, 1)
	go func() {
		_, err := suite.Run(context.Background(), "lampas")
		ended <- err
	}()
	w.queued(t)
	mustDo(t, asks.Ask(context.Background(), "lampas"))
	select {
	case err := <-ended:
		if !errors.Is(err, application.ErrRunHandedOn) || !errors.Is(err, application.ErrHandedOn) {
			t.Fatalf("expected the run handed on, got %v", err)
		}
		if got := application.ExitStatus(err); got != application.BatchHandedOnExit {
			t.Fatalf("expected exit %d, got %d", application.BatchHandedOnExit, got)
		}
	case <-time.After(hangGuard):
		t.Fatal("expected the suite to give up its wait for the gate lock")
	}
	if ran := w.runner.Ran(); len(ran) != 0 {
		t.Fatalf("expected nothing run, got %+v", ran)
	}
}

func TestARunThatFindsTheGateLockFreeRunsWhateverIsAsked(t *testing.T) {
	w := newSuiteBesideTheGateLock(t, nil)
	asks := &apptest.FakeBatchHandOn{}
	mustDo(t, asks.Ask(context.Background(), "lampas"))
	suite := w.suite()
	suite.HandOn, suite.HandOnPoll = asks, time.Hour
	_, err := suite.Run(context.Background(), "lampas")
	mustDo(t, err)
	if ran := w.runner.Ran(); len(ran) != 1 {
		t.Fatalf("expected the suite run, got %+v", ran)
	}
}

func TestATimingRunAskedToHandOnWhileItWaitsForTheGateLockRunsNothing(t *testing.T) {
	f := newTimingNight(t)
	w := newSuiteBesideTheGateLock(t, nil)
	gate, err := w.gate.Take(context.Background(), "mw-gq6.894", nil)
	mustDo(t, err)
	defer func() { _ = gate.Holding.Release(context.Background()) }()
	asks := &apptest.FakeBatchHandOn{}
	mustDo(t, asks.Ask(context.Background(), "lampas"))
	f.night.GateLock, f.night.HandOn, f.night.HandOnPoll = w.gate, asks, time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
	defer cancel()
	if _, err := f.night.RunNow(ctx, "lampas"); !errors.Is(err, application.ErrRunHandedOn) {
		t.Fatalf("expected the timing run handed on, got %v", err)
	}
	if ran := f.runner.Ran(); len(ran) != 0 {
		t.Fatalf("expected no tests run, got %+v", ran)
	}
}

func TestANightlyRunWaitingOnAnotherHostComesHomeWhenTheHomeHasCalmed(t *testing.T) {
	a := newNightlySuite(t)
	a.holder = "mw-gq6.894 check"
	rooms := takenAfterwards("cloud9", "cloud14")
	a.elsewhere.RoomsAt = func(call int) []application.BatchRoom {
		if call > 1 {
			a.holder = ""
		}
		return rooms(call)
	}
	a.elsewhere.Goes = waitsThere(a.elsewhere, "cloud9")
	a.run()
	if got, want := a.elsewhere.Ran(), []string{"cloud9 suite lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected no other host's run, got %v", got)
	}
	if !reflect.DeepEqual(a.local, []string{"lampas"}) {
		t.Fatalf("expected the calm home to run the suite, got %v", a.local)
	}
}

// A gate lock the run holds itself, or nobody's, is no wait: nothing is asked.
func TestANightlyRunThatIsNotWaitingOnAnotherHostIsNotAskedToHandOn(t *testing.T) {
	for _, holder := range []string{"", "suite lampas"} {
		a := newNightlySuite(t)
		a.load.Reading = busyHome()
		looked := make(chan struct{})
		a.elsewhere.RoomsAt = func(call int) []application.BatchRoom {
			room := free("cloud9", 0.5)
			if call > 1 {
				room.GateHeldBy = holder
			}
			if call == 4 {
				close(looked)
			}
			return []application.BatchRoom{room, free("cloud14", 2)}
		}
		a.elsewhere.Goes = func(context.Context, string, string, string) error {
			select {
			case <-looked:
			case <-time.After(hangGuard):
				t.Error("expected the follower to keep looking")
			}
			return nil
		}
		a.run()
		if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
			t.Fatalf("gate held by %q: expected no ask, got %v", holder, got)
		}
		if got, want := a.elsewhere.Ran(), []string{"cloud9 suite lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("gate held by %q: expected the one run, got %v", holder, got)
		}
	}
}
