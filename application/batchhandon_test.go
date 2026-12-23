package application_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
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

// mw-gq6.2149: only the home's own landing was handed on. A batch the follower
// began on another host, because the home was busy, waited there for the gate
// lock while a third host was free (spell-forge's batch on the desktop behind
// lampas's run of 1h45m, with cloud1 free, 2026-12-23). Now the follower watches
// that landing too and asks it to hand on where it runs.

// theRoomsWhileItWaits is the host book of a batch begun on cloud1: cloud1 has
// room at the first look, and at every look after it cloud1's gate lock is held
// by another rig's batch and then are has what it says.
func theRoomsWhileItWaits(then ...application.BatchRoom) func(int) []application.BatchRoom {
	return func(call int) []application.BatchRoom {
		if call == 1 {
			return []application.BatchRoom{free("cloud1", 1)}
		}
		held := free("cloud1", 1)
		held.GateHeldBy = "batch 1081 of lampas"
		return append([]application.BatchRoom{held}, then...)
	}
}

// farLandings are the landings on the other hosts, as the fake of the follower
// sees them: the one on a host in waits waits for that host's gate lock until it
// is asked to hand on, and then ends with nothing landed (ErrHandedOn). With no
// ask by the fifth look at the rooms made while it waits, or once the hang
// guard gives up, it lands.
// Every other one lands at once. The stories are landed where it says.
type farLandings struct {
	a     *aBatchWithRoomElsewhere
	waits map[string]bool
	// lockTaken says a waiting landing has had the gate lock: an ask is too late.
	lockTaken bool

	mu     sync.Mutex
	landed []string
}

func aFarLanding(t *testing.T, rooms func(int) []application.BatchRoom, waits ...string) (*aBatchWithRoomElsewhere, *farLandings) {
	a := newBatchWithRoomElsewhere(t)
	f := &farLandings{a: a, waits: map[string]bool{}}
	for _, host := range waits {
		f.waits[host] = true
	}
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20} // the home busy
	a.landings.HandOn, a.landings.HandOnEvery = &apptest.FakeBatchHandOn{}, 5*time.Millisecond
	a.elsewhere.RoomsAt, a.elsewhere.Run = rooms, f.run
	return a, f
}

func (f *farLandings) run(ctx context.Context, host, rig string, _ application.LandScope) error {
	if f.waits[host] {
		began := len(f.a.elsewhere.Asked())
		f.a.waitsForLooks(ctx, func() bool {
			return f.a.elsewhere.HandOnAsked(host, rig) || len(f.a.elsewhere.Asked()) >= began+5
		})
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.a.elsewhere.HandOnAsked(host, rig) && !f.lockTaken {
			return fmt.Errorf("mw land %s on %s failed (exit status %d): %w", rig, host, application.BatchHandedOnExit, application.ErrHandedOn)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.landed = append(f.landed, host+" "+rig)
	return nil
}

// waitsForLooks returns once done is true, looking again each time the follower
// asks for the rooms or asks a landing to hand on. The bound is a hang guard: a
// follower that never looks fails the test rather than hangs it.
func (a *aBatchWithRoomElsewhere) waitsForLooks(ctx context.Context, done func() bool) {
	guard, cancel := hangguard.Context(ctx)
	defer cancel()
	for {
		changed := a.elsewhere.Changed()
		if done() {
			return
		}
		select {
		case <-changed:
		case <-guard.Done():
			return
		}
	}
}

func (f *farLandings) landedOn() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.landed...)
}

func TestABatchWaitingOnAnotherHostMovesWhenAThirdHasRoom(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(free("cloud9", 2)), "cloud1")
	a.run()
	if got, want := f.landedOn(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, once, while cloud1 waited at its gate, got %v", got)
	}
	if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas", "cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch begun on cloud1 and then on cloud9, got %v", got)
	}
	if got, want := a.elsewhere.HandOnAsks(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected cloud1 asked to hand on once, got %v", got)
	}
	if a.elsewhere.HandOnAsked("cloud1", "lampas") {
		t.Fatal("expected the ask on cloud1 removed once its landing ended")
	}
	if len(a.local) != 0 {
		t.Fatalf("expected the busy home to land nothing, got %v", a.local)
	}
}

// The landing on cloud1 that had taken the gate lock before the ask lands there:
// whether it had the lock is its own to say, and the ask comes too late.
func TestABatchOnAnotherHostThatHasTheGateLockLandsThere(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(free("cloud9", 2)), "cloud1")
	f.lockTaken = true
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud1, got %v", got)
	}
	if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected no second landing of the batch, got %v", got)
	}
}

func TestABatchWaitingOnAnotherHostWithNoOtherRoomStaysThere(t *testing.T) {
	busy := free("cloud9", 9) // over its cores
	a, f := aFarLanding(t, theRoomsWhileItWaits(busy), "cloud1")
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud1, got %v", got)
	}
	if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
		t.Fatalf("expected nothing asked, got %v", got)
	}
}

// A landing whose host's gate lock is free and unqueued is not waiting for it.
func TestABatchOnAHostWhoseGateLockIsFreeIsNotAskedToHandOn(t *testing.T) {
	rooms := func(int) []application.BatchRoom {
		return []application.BatchRoom{free("cloud1", 1), free("cloud9", 2)}
	}
	a, f := aFarLanding(t, rooms, "cloud1")
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud1, got %v", got)
	}
	if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
		t.Fatalf("expected nothing asked, got %v", got)
	}
}

func TestAnAskThatCannotReachTheHostIsSaidAndTheWaitGoesOn(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(free("cloud9", 2)), "cloud1")
	a.elsewhere.AskErr = map[string]error{"cloud1": errors.New("ssh: Connection timed out")}
	var said strings.Builder
	a.landings.Out = &said
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud1 as it waited, got %v", got)
	}
	if !strings.Contains(said.String(), "cloud1 could not be asked to hand its batch on") || !strings.Contains(said.String(), "Connection timed out") {
		t.Fatalf("expected the failed ask said, got %q", said.String())
	}
}

func TestAHostThatCannotBeReachedIsNotAskedToHandOn(t *testing.T) {
	lost := application.BatchRoom{Host: "cloud1", Trouble: "ssh: Connection timed out"}
	rooms := func(call int) []application.BatchRoom {
		if call == 1 {
			return []application.BatchRoom{free("cloud1", 1)}
		}
		return []application.BatchRoom{lost, free("cloud9", 2)}
	}
	a, f := aFarLanding(t, rooms, "cloud1")
	var said strings.Builder
	a.landings.Out = &said
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch left on cloud1, got %v", got)
	}
	if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
		t.Fatalf("expected nothing asked, got %v", got)
	}
	if !strings.Contains(said.String(), "cloud1 could not be reached") {
		t.Fatalf("expected it said, got %q", said.String())
	}
}

func TestTheHomeOnceNotBusyTakesABatchWaitingElsewhere(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(), "cloud1")
	a.load.Reading = application.LoadReading{Load: 3, Cores: 20}
	var held atomic.Bool
	held.Store(true) // busy as the batch begins, free once cloud1 has it
	a.landings.GateHolder = func() string {
		if held.Load() {
			return "mw-gq6.1612 check"
		}
		return ""
	}
	a.elsewhere.Run = func(ctx context.Context, host, rig string, scope application.LandScope) error {
		held.Store(false)
		return f.run(ctx, host, rig, scope)
	}
	a.run()
	if got, want := a.local, []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed at home once it was not busy, got %v", got)
	}
	if got := f.landedOn(); len(got) != 0 {
		t.Fatalf("expected nothing landed on cloud1 (landed twice), got %v", got)
	}
	if got, want := a.elsewhere.HandOnAsks(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected cloud1 asked once, got %v", got)
	}
}

// A batch is not passed to and fro: cloud1 handed it on, so when cloud9 has it
// waiting and cloud1 has room again, cloud9 is not asked.
func TestABatchIsNotHandedBackToAHostThatHandedItOn(t *testing.T) {
	var onCloud9 atomic.Bool
	rooms := func(call int) []application.BatchRoom {
		held := func(host string) application.BatchRoom {
			r := free(host, 1)
			r.GateHeldBy = "batch 1081 of lampas"
			return r
		}
		switch {
		case call == 1:
			return []application.BatchRoom{free("cloud1", 1)}
		case onCloud9.Load():
			return []application.BatchRoom{free("cloud1", 1), held("cloud9")}
		}
		return []application.BatchRoom{held("cloud1"), free("cloud9", 2)}
	}
	a, f := aFarLanding(t, rooms, "cloud1", "cloud9")
	a.elsewhere.Run = func(ctx context.Context, host, rig string, scope application.LandScope) error {
		if host == "cloud9" {
			onCloud9.Store(true)
		}
		return f.run(ctx, host, rig, scope)
	}
	a.run()
	if got, want := f.landedOn(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch to stay and land on cloud9, got %v", got)
	}
	if got, want := a.elsewhere.HandOnAsks(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected only cloud1 asked, got %v", got)
	}
}

// Nor back to the home that handed it on, calm as it is again.
func TestABatchIsNotHandedBackToAHomeThatHandedItOn(t *testing.T) {
	a, h := aBatchBegunAtHome(t)
	var onCloud9 atomic.Bool
	a.elsewhere.RoomsAt = func(int) []application.BatchRoom {
		r := free("cloud9", 1)
		if onCloud9.Load() {
			r.GateHeldBy = "batch 1081 of lampas"
		}
		return []application.BatchRoom{r}
	}
	a.elsewhere.Run = func(context.Context, string, string, application.LandScope) error {
		onCloud9.Store(true)
		h.mu.Lock()
		h.queue = nil // the home is calm again
		h.mu.Unlock()
		began := len(a.elsewhere.Asked())
		a.waitsForLooks(context.Background(), func() bool { return len(a.elsewhere.Asked()) >= began+5 })
		return nil
	}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, got %v", got)
	}
	if got := a.elsewhere.HandOnAsks(); len(got) != 0 {
		t.Fatalf("expected cloud9 not asked to hand it back, got %v", got)
	}
}

// An ask left on cloud1 by a follower before this one does not end the landing
// begun there now: it is removed first.
func TestAStaleAskOnAnotherHostDoesNotEndTheNextLandingThere(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(), "cloud1")
	mustDo(t, a.elsewhere.AskHandOn(context.Background(), "cloud1", "lampas"))
	a.run()
	if got, want := f.landedOn(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud1, got %v", got)
	}
	if a.elsewhere.HandOnAsked("cloud1", "lampas") {
		t.Fatal("expected no ask left on cloud1")
	}
}

// Each landing of a drain (--one) on another host moves on as the whole queue's
// does.
func TestADrainsLandingWaitingOnAnotherHostMovesToo(t *testing.T) {
	a, f := aFarLanding(t, theRoomsWhileItWaits(free("cloud9", 2)), "cloud1")
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingEach}})
	a.landings.Rules = rules
	a.elsewhere.Run = func(ctx context.Context, host, rig string, scope application.LandScope) error {
		err := f.run(ctx, host, rig, scope)
		if err == nil {
			a.landsThe(scope)
		}
		return err
	}
	a.run()
	got := a.elsewhere.Landed()
	if len(got) < 2 || got[0] != "cloud1 lampas --one" || got[1] != "cloud9 lampas --one" {
		t.Fatalf("expected the drain's first landing handed on from cloud1 to cloud9 as --one, got %v", got)
	}
}

// A landing adopted from a follower before this one that ends handed on, and
// does so again, is begun again once only, and the ask it read is removed.
func TestAnAdoptedLandingThatIsHandedOnAgainIsNotBegunForEver(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	handOn := &apptest.FakeBatchHandOn{}
	mustDo(t, handOn.Ask(context.Background(), "lampas"))
	a.landings.HandOn = handOn
	pending := []string{"lampas"}
	a.landings.Pending = func(context.Context) ([]string, error) { p := pending; pending = nil; return p, nil }
	var calls atomic.Int32
	a.landings.Land = func(context.Context, string, bool) error {
		calls.Add(1)
		return fmt.Errorf("mw land lampas failed (exit status 9): %w", application.ErrHandedOn)
	}
	if err := a.job.Run(context.Background()); !errors.Is(err, application.ErrHandedOn) {
		t.Fatalf("expected the second hand-on told, got %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected the landing waited for and begun again once, got %d calls", got)
	}
	if handOn.Asked(context.Background(), "lampas") {
		t.Fatal("expected the stale ask removed")
	}
}
