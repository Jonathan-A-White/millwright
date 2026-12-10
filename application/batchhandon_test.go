package application_test

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1917: the follower looked at the room once, as the landing began. The
// home was calm, so the batch of lampas landed there; while it merged, other
// gates took the gate lock and queued for it, and the batch waited behind them
// for 1h37m with the desktop idle. Now the follower looks again while the home's
// landing runs and, when a host frees, asks it to hand the batch on: a landing
// still waiting for the gate lock ends with nothing landed, and the batch lands
// on the free host, once.

// aHomeLandingAtTheGate is the home's mw land as the fake of the follower sees
// it: begun with the gate lock free, it finds gates queued for the lock once it
// gets there, and waits. Asked to hand on before its turn, it ends with nothing
// landed (ErrHandedOn, as DetachedLand says exit status 9); with lockTaken it
// already had the lock when asked and lands as before. It lands as well once the
// host book has been asked of the room three times with no ask made (looked), or
// after a minute's hang guard, so a follower that never asks fails the test
// rather than hangs it.
type aHomeLandingAtTheGate struct {
	handOn    *apptest.FakeBatchHandOn
	lockTaken bool
	// looked says how many looks at the room the follower has made.
	looked func() int
	// onLanded, when set, does what mw land does at home: lands the stories.
	onLanded func(how string)

	mu     sync.Mutex
	queue  []string
	landed []string
	begun  []string
}

func (h *aHomeLandingAtTheGate) gateQueue() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.queue...)
}

func (h *aHomeLandingAtTheGate) land(ctx context.Context, rig, how string) error {
	h.mu.Lock()
	h.begun = append(h.begun, rig+how)
	h.queue = []string{"mw-fnvjof.17.413 check", "mw-u2w5klk.713 check"}
	h.mu.Unlock()
	deadline := time.After(time.Minute)
	for !h.handOn.Asked(ctx, rig) {
		if h.looked() >= 3 {
			return h.landHere(rig, how)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return h.landHere(rig, how)
		case <-time.After(time.Millisecond):
		}
	}
	if h.lockTaken {
		return h.landHere(rig, how)
	}
	return fmt.Errorf("mw land %s failed (exit status %d): %w", rig, application.BatchHandedOnExit, application.ErrHandedOn)
}

func (h *aHomeLandingAtTheGate) landHere(rig, how string) error {
	h.mu.Lock()
	h.landed = append(h.landed, rig+how)
	h.mu.Unlock()
	if h.onLanded != nil {
		h.onLanded(how)
	}
	return nil
}

func (h *aHomeLandingAtTheGate) landedHere() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.landed...)
}

// aBatchBegunAtHome is the follower of lampas on a calm home (load 3 of 20, the
// gate lock free, no queue) with cloud9 idle, whose landing finds the queue.
func aBatchBegunAtHome(t *testing.T) (*aBatchWithRoomElsewhere, *aHomeLandingAtTheGate) {
	a := newBatchWithRoomElsewhere(t)
	h := &aHomeLandingAtTheGate{handOn: &apptest.FakeBatchHandOn{}}
	h.looked = func() int { return len(a.elsewhere.Asked()) }
	a.landings.HandOn, a.landings.HandOnEvery = h.handOn, time.Millisecond
	a.landings.GateQueue = h.gateQueue
	a.landings.Land = func(ctx context.Context, rig string, one bool) error {
		how := ""
		if one {
			how = " --one"
		}
		return h.land(ctx, rig, how)
	}
	a.landings.LandScoped = func(ctx context.Context, rig string, scope application.LandScope) error {
		return h.land(ctx, rig, fmt.Sprintf(" --only %v", scope.Only))
	}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 1)}
	return a, h
}

func TestABatchWaitingAtHomeMovesWhenAHostFrees(t *testing.T) {
	a, h := aBatchBegunAtHome(t)
	a.run()
	if got, want := h.begun, []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch begun at home once, the home calm at the first look, got %v", got)
	}
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9 once the home's landing waited behind the queue, got %v", got)
	}
	if got := h.landedHere(); len(got) != 0 {
		t.Fatalf("expected nothing landed at home besides (landed twice), got %v", got)
	}
	if got, want := h.handOn.Asks(), []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the home's landing asked to hand on once, got %v", got)
	}
	if h.handOn.Asked(context.Background(), "lampas") {
		t.Fatal("expected the ask dropped once the landing ended, so the next landing is not handed on by it")
	}
}

// The home's landing that had taken the gate lock before the ask lands as
// before: the ask comes too late, and no other host lands the batch again.
func TestABatchAtHomeThatHasTheGateLockIsNotHandedOn(t *testing.T) {
	a, h := aBatchBegunAtHome(t)
	h.lockTaken = true
	a.run()
	if got, want := h.landedHere(), []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed at home, got %v", got)
	}
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected no second landing of the batch on another host, got %v", got)
	}
	if h.handOn.Asked(context.Background(), "lampas") {
		t.Fatal("expected the ask dropped once the landing ended")
	}
}

// With no host free while the home's landing waits, nothing is asked: the
// landing waits at home as before.
func TestABatchWaitingAtHomeWithNoFreeHostStaysThere(t *testing.T) {
	a, h := aBatchBegunAtHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 9)} // over its cores
	a.run()
	if got, want := h.landedHere(), []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed at home, got %v", got)
	}
	if got := a.elsewhere.Landed(); len(got) != 0 || len(h.handOn.Asks()) != 0 {
		t.Fatalf("expected no ask and no landing elsewhere, got %v and asks %v", got, h.handOn.Asks())
	}
}

// Each landing of a drain (--one) moves on as the whole queue's does.
func TestABatchWaitingAtHomeMovesWhenAHostFreesInADrainToo(t *testing.T) {
	a, h := aBatchBegunAtHome(t)
	drain := aDrainOnABusyHome(t)
	a.landings.Rules = drain.landings.Rules
	a.elsewhere.OnLand = func(_, _ string, scope application.LandScope) { a.landsThe(scope) }
	h.onLanded = func(string) { a.landsThe(application.LandScope{One: true}) }
	a.run()
	if got := h.landedHere(); len(got) != 0 {
		t.Fatalf("expected nothing landed at home, got %v", got)
	}
	landed := a.elsewhere.Landed()
	if len(landed) == 0 || landed[0] != "cloud9 lampas --one" {
		t.Fatalf("expected the drain's landing handed on to cloud9 as --one, got %v", landed)
	}
}

// A landing a follower before this one asked to hand on, and that ended so
// while no follower waited, is landed again rather than failed.
func TestAnAdoptedLandingThatEndedHandedOnIsLandedAgain(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	handOn := &apptest.FakeBatchHandOn{}
	a.landings.HandOn = handOn
	pending := []string{"lampas"}
	a.landings.Pending = func(context.Context) ([]string, error) { p := pending; pending = nil; return p, nil }
	var mu sync.Mutex
	var calls int
	a.landings.Land = func(context.Context, string, bool) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return fmt.Errorf("mw land lampas failed (exit status 9): %w", application.ErrHandedOn)
		}
		a.local = append(a.local, "lampas")
		return nil
	}
	if err := a.job.Run(context.Background()); err != nil {
		t.Fatalf("expected no failure, got %v", err)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the batch landed again at home, got %v", a.local)
	}
}
