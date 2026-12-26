package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// BatchHandOn is how the follower asks the home's own landing of a rig to hand
// its batch on (mw-gq6.1917; one it began on another host is asked through
// BatchElsewhere.AskHandOn, mw-gq6.2149): a landing begun with the home calm may
// find the gate lock held and gates queued for it by the time it gets there, and
// wait behind them for hours while another host sits idle (lampas waited 1h37m
// behind mw-u2w5klk.713, 2026-12-10). Ask is the follower's, when a host has room;
// Asked is what mw land reads while it waits for its first turn at the gate lock,
// and ends there with nothing landed (ErrHandedOn), as a nightly or shadow run
// handed to another host reads its own (Suite.HandOn, mw-gq6.2153); Drop is the follower's, once
// the landing has ended, and before it begins one. The adapter is
// infrastructure/apartproc's HandOns, a file per rig beside the landings' state;
// the fake is apptest.FakeBatchHandOn.
type BatchHandOn interface {
	Ask(ctx context.Context, rig string) error
	Asked(ctx context.Context, rig string) bool
	Drop(ctx context.Context, rig string) error
}

// ErrHandedOn is how a landing at home ended that was asked to hand its batch on
// while it still waited for the gate lock: no test ran, nothing was pushed, no
// fixer was started, and its stories stay queued for the host that has room.
var ErrHandedOn = errors.New("the batch was handed on to a host with room before it took the gate lock: nothing landed, the stories stay queued")

// BatchHandedOnExit is mw land's exit status for ErrHandedOn, which is how the
// follower, waiting on the landing apart from it, tells it from a failure.
const BatchHandedOnExit = 9

// HandOnEnv set to HandOnRead is how the follower tells the nightly or shadow
// run it begins on another host to read an ask to hand on (mw-gq6.2153). Only
// that run reads one: an ask left behind ends no suite a host runs for itself,
// and an older mw there ignores the variable.
const (
	HandOnEnv  = "MW_HAND_ON"
	HandOnRead = "read"
)

// ErrRunHandedOn is how a nightly or shadow run on another host ended that was
// asked to hand itself on while it still waited, for a calm host or for the gate
// lock, before its first test: no test ran and nothing was kept. It is ErrHandedOn to errors.Is, and so exits
// BatchHandedOnExit as a landing does (mw-gq6.2153).
var ErrRunHandedOn error = runHandedOn{}

type runHandedOn struct{}

func (runHandedOn) Error() string {
	return "the run was handed on to a host with room while it still waited to begin: no test ran and nothing was kept"
}

func (runHandedOn) Is(target error) bool { return target == ErrHandedOn }

// The follower's looks at the room while a landing runs, at home or on another
// host: every HandOnLook, and at most HandOnLooks of them (two hours), so that a
// landing that holds the gate lock for hours does not have the other hosts asked
// all along.
const (
	HandOnLook  = 3 * time.Minute
	HandOnLooks = 40
)

// theHome is the home in a batch's places: the empty name, apart from any host's.
const theHome = ""

// landAt lands d's rig in scope on host (theHome: here, with land), watching the
// landing as it runs, and each time it ends handed on (ErrHandedOn: it gave the
// batch up before its gate lock, so nothing landed) begins it again on a place
// with room (nextPlace), until it ends another way. A host that handed this
// batch on is not asked for room for it again, so it is not passed to and fro.
// The home, taken again for want of anywhere else, that ends handed on once more
// with no ask of this follower's is returned as it ended.
func (b *BatchLandings) landAt(ctx context.Context, d batchDue, scope LandScope, host string, land func(context.Context) error) error {
	from := map[string]bool{}
	for {
		var asked *string
		var err error
		if host == theHome {
			asked, err = b.landAtHome(ctx, d, from, land)
		} else {
			asked, err = b.landOnHost(ctx, d, scope, host, from)
		}
		if !errors.Is(err, ErrHandedOn) || ctx.Err() != nil || (asked == nil && from[host]) {
			return err
		}
		from[host] = true
		host = b.nextPlace(ctx, d, from, asked)
	}
}

// landAtHome runs land, the home's own landing of d's rig, as the home's landing
// always ran, and while it runs looks at the room again every HandOnEvery
// (mw-gq6.1917): once the home is busy and a host has room (freeHostBut, the
// same look the landing began with), the landing is asked to hand its batch on.
// A landing still waiting for the gate lock then ends with nothing landed
// (ErrHandedOn); one that had taken the lock lands as it was, and the ask is
// dropped. asked is the host that had room at the ask. With no HandOn, no host
// book, or a landing adopted from a follower before this one, it is land alone;
// such a landing that ends handed on (the follower that asked stopped after mw
// land read the ask) is not a failure: it is landed again (landAt).
func (b *BatchLandings) landAtHome(ctx context.Context, d batchDue, from map[string]bool, land func(context.Context) error) (asked *string, err error) {
	if b.HandOn == nil || b.Elsewhere == nil || d.adopted {
		err = land(ctx)
		if b.HandOn != nil && errors.Is(err, ErrHandedOn) {
			// The ask that ended it would end the next one too.
			_ = b.HandOn.Drop(ctx, d.rig)
		}
		return nil, err
	}
	// An ask a follower before this one left would end this landing unasked.
	_ = b.HandOn.Drop(ctx, d.rig)
	err = b.watched(ctx, land, func() bool {
		host, ok := b.freeHostBut(ctx, d, from)
		if !ok || b.HandOn.Ask(ctx, d.rig) != nil {
			return false
		}
		asked = &host
		return true
	})
	_ = b.HandOn.Drop(ctx, d.rig)
	return asked, err
}

// landOnHost runs mw land <rig> in scope on host, another's, and while it runs
// looks at the room again as landAtHome does (mw-gq6.2149): once host's gate
// lock is held or queued for, so that the landing there may be waiting for it,
// and the home or another host has room (roomBeside), the landing is asked, on
// host, to hand its batch on. Whether it had the lock is its own to say: an ask
// that comes too late is not read. The ask is removed on host before the landing
// begins and once it has ended; one the follower leaves running keeps it. An ask
// that cannot reach host is said and the wait goes on. With no HandOn or a
// landing adopted it looks once, as the landing begins.
func (b *BatchLandings) landOnHost(ctx context.Context, d batchDue, scope LandScope, host string, from map[string]bool) (asked *string, err error) {
	land := func(ctx context.Context) error { return b.Elsewhere.Land(ctx, host, d.rig, scope) }
	if b.HandOn == nil || d.adopted {
		return nil, land(ctx)
	}
	// An ask left there before would end this landing unasked. A host that cannot
	// be reached to remove it cannot begin the landing either, which says so.
	_ = b.Elsewhere.DropHandOn(ctx, host, d.rig)
	err = b.watched(ctx, land, func() bool {
		place, ok := b.roomBeside(ctx, d, host, from)
		if !ok {
			return false
		}
		if err := b.Elsewhere.AskHandOn(ctx, host, d.rig); err != nil {
			b.say("%s: %s could not be asked to hand its batch on, so it waits there: %v", d.rig, host, err)
			return false
		}
		asked = &place
		b.say("%s: the landing on %s may be waiting for its gate lock and %s has room: asked to hand the batch on", d.rig, host, b.placeName(place))
		return true
	})
	if ctx.Err() == nil {
		if dropErr := b.Elsewhere.DropHandOn(ctx, host, d.rig); dropErr != nil && asked != nil {
			b.say("%s: the ask to hand on could not be removed on %s (the next landing there removes it first): %v", d.rig, host, dropErr)
		}
	}
	return asked, err
}

// watched runs land and returns how it ended, and while it runs calls look every
// HandOnEvery, at most HandOnLooks times and no more once look says it has asked.
func (b *BatchLandings) watched(ctx context.Context, land func(context.Context) error, look func() bool) error {
	return watchedEvery(ctx, b.HandOnEvery, land, look)
}

// watchedEvery is watched at every (zero: HandOnLook), which a nightly run on
// another host is watched by too (NightlyPlace.watchedOn).
func watchedEvery(ctx context.Context, every time.Duration, run func(context.Context) error, look func() bool) error {
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	if every <= 0 {
		every = HandOnLook
	}
	for looks, asked := 0, false; ; {
		var tick <-chan time.Time
		if !asked && looks < HandOnLooks {
			tick = time.After(every)
		}
		select {
		case err := <-done:
			return err
		case <-tick:
			looks++
			asked = look()
		}
	}
}

// roomBeside is where a batch whose landing runs on at could be landed instead,
// when that landing may be waiting for at's gate lock (it is held or queued for):
// the home, when it has not handed this batch on and is not busy, else the
// freest host of the book with room, but at and those in from. A host that could
// not be asked is not asked to hand on either, which is said.
func (b *BatchLandings) roomBeside(ctx context.Context, d batchDue, at string, from map[string]bool) (string, bool) {
	rooms, err := b.Elsewhere.Rooms(ctx, d.rig)
	if err != nil {
		b.say("%s: the other hosts could not be asked for room, so the batch waits on %s: %v", d.rig, at, err)
		return "", false
	}
	i := slices.IndexFunc(rooms, func(r BatchRoom) bool { return r.Host == at })
	switch {
	case i < 0:
		return "", false
	case rooms[i].Trouble != "":
		b.say("%s: %s could not be reached, so its landing is not asked to hand on and the wait goes on: %s", d.rig, at, rooms[i].Trouble)
		return "", false
	case rooms[i].GateHeldBy == "" && rooms[i].GateQueue == 0:
		return "", false
	}
	if !from[theHome] && b.homeBusy(ctx) == "" {
		return theHome, true
	}
	return b.freestBut(ctx, d, rooms, from, at)
}

// nextPlace is where a batch that was just handed on is begun again: the home,
// when it has not handed it on and is not busy; else the freest host with room
// now; else asked, the one that had room at the ask, unless it is drained or says
// a disk is short now. A landing that ended handed
// on with no ask of this follower's (asked nil) and no host with room now is
// landed at home again.
func (b *BatchLandings) nextPlace(ctx context.Context, d batchDue, from map[string]bool, asked *string) string {
	if !from[theHome] && b.homeBusy(ctx) == "" {
		return theHome
	}
	var short bool
	if b.Elsewhere != nil && !d.adopted {
		if rooms, err := b.Elsewhere.Rooms(ctx, d.rig); err == nil {
			if host, ok := b.freestBut(ctx, d, rooms, from, theHome); ok {
				return host
			}
			short = asked != nil && diskShortAmong(rooms, *asked)
		}
	}
	if asked != nil && !from[*asked] && !short {
		// The cloud may have been drained since the ask.
		if _, drained := ReadDrainedHold(ctx, b.Notes, *asked); !drained {
			return *asked
		}
	}
	return theHome
}

// placeName is what a place of a batch is called in what is said of it.
func (b *BatchLandings) placeName(place string) string {
	if place == theHome {
		return "the home"
	}
	return place
}

func (b *BatchLandings) say(format string, args ...any) {
	if b.Out != nil {
		fmt.Fprintf(b.Out, "  batch of "+format+"\n", args...)
	}
}

// HandOnPoll is how often mw land, waiting for its first turn at the gate lock,
// reads whether the follower has asked it to hand its batch on.
const HandOnPoll = 10 * time.Second

// handOnFirstTurn is lock for the batch's gate run (runGate), which, on its first
// run and with a HandOn, is a handOnGateLock: its first wait for the lock ends
// when the follower asks the batch handed on (mw-gq6.1917). A batch that has had
// its fixer (every branch set aside for conflicts) is never handed on: the
// fixer's merges are in this landing alone, and a session's work is not thrown
// away for a shorter wait.
func (b BatchLand) handOnFirstTurn(ctx context.Context, report *BatchReport, lock GateLock) GateLock {
	if b.HandOn == nil || lock == nil || report.GateRuns > 0 || report.Fixer != nil {
		return lock
	}
	rig := report.Rig
	return &handOnGateLock{lock: lock, poll: b.HandOnPoll, asked: func() bool { return b.HandOn.Asked(ctx, rig) }}
}

// untilAsked is ctx that ends, with the cause ErrHandedOn, once asked says the
// follower asked for a hand-on, read every poll (zero: HandOnPoll). stop ends the
// reading.
func untilAsked(ctx context.Context, poll time.Duration, asked func() bool) (wait context.Context, stop func()) {
	if poll <= 0 {
		poll = HandOnPoll
	}
	wait, cancel := context.WithCancelCause(ctx)
	go func() {
		for {
			select {
			case <-wait.Done():
				return
			case <-time.After(poll):
				if asked() {
					cancel(ErrHandedOn)
					return
				}
			}
		}
	}()
	return wait, func() { cancel(nil) }
}

// handedOnBy says whether wait, made of ctx by untilAsked, ended for the ask and
// not for anything that ended ctx.
func handedOnBy(ctx, wait context.Context) bool {
	return ctx.Err() == nil && errors.Is(context.Cause(wait), ErrHandedOn)
}

// handOnGateLock is a gate lock whose first Take, while it waits, reads every
// poll whether the follower has asked the batch handed on, and gives up the wait
// when it has, with an error that is ErrHandedOn: the gate then runs nothing
// (gateWithSpecs). An ask read before the wait, or after the lock was had, is no
// matter: a Take that finds the lock free has it, and every later Take (the gate's
// turns, its waits for a calm host, a give-back before the slot) is the lock's own,
// so a batch that has had the lock is never handed on.
type handOnGateLock struct {
	lock  GateLock
	poll  time.Duration
	asked func() bool

	mu    sync.Mutex
	tried bool
}

// Take implements GateLock.
func (h *handOnGateLock) Take(ctx context.Context, holder string, held func(by string)) (GateTurn, error) {
	h.mu.Lock()
	first := !h.tried
	h.tried = true
	h.mu.Unlock()
	if !first {
		return h.lock.Take(ctx, holder, held)
	}
	wait, stop := untilAsked(ctx, h.poll, h.asked)
	defer stop()
	turn, err := h.lock.Take(wait, holder, held)
	if err != nil && handedOnBy(ctx, wait) {
		return GateTurn{}, fmt.Errorf("%s asked while it waited for the gate lock: %w", holder, ErrHandedOn)
	}
	return turn, err
}

// heldErr is what mw land returns for the report: nil when it was not held, and
// for a batch handed on an error that is ErrHandedOn, which exits
// BatchHandedOnExit for the follower to land it elsewhere (mw-gq6.1917).
func (r BatchReport) heldErr() error {
	switch {
	case r.Held == "":
		return nil
	case r.handedOn:
		return fmt.Errorf("%s was held: %w", r.Label(), ErrHandedOn)
	}
	return fmt.Errorf("%s was held: %s", r.Label(), firstLine(r.heldWhy()))
}
