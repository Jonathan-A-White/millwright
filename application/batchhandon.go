package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// BatchHandOn is how the follower asks the home's own landing of a rig to hand
// its batch on (mw-gq6.1917): a landing begun with the home calm may find the gate
// lock held and gates queued for it by the time it gets there, and wait behind
// them for hours while another host sits idle (lampas waited 1h37m behind
// mw-u2w5klk.713, 2026-12-10). Ask is the follower's, when a host has room;
// Asked is what mw land reads while it waits for its first turn at the gate lock,
// and ends there with nothing landed (ErrHandedOn); Drop is the follower's, once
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

// The follower's looks at the room while the home's landing runs: every
// HandOnLook, and at most HandOnLooks of them (two hours), so that a landing that
// holds the gate lock for hours does not have the other hosts asked all along.
const (
	HandOnLook  = 3 * time.Minute
	HandOnLooks = 40
)

// landAtHome runs land, the home's own landing of d's rig in scope, as the
// home's landing always ran, and while it runs looks at the room again every
// HandOnEvery (mw-gq6.1917): once the home is busy and a host has room
// (freeHost, the same look the landing began with), the landing is asked to hand
// its batch on. A landing still waiting for the gate lock then ends with nothing
// landed (ErrHandedOn) and the batch is landed on that host, once; one that had
// taken the lock lands as it was, and the ask is dropped. With no HandOn, no host
// book, or a landing adopted from a follower before this one, it is land alone;
// such a landing that ends handed on (the follower that asked stopped after mw
// land read the ask) is not a failure: it is landed again (landHandedOn).
func (b *BatchLandings) landAtHome(ctx context.Context, d batchDue, scope LandScope, land func(context.Context) error) error {
	if b.HandOn == nil || b.Elsewhere == nil || d.adopted {
		err := land(ctx)
		if errors.Is(err, ErrHandedOn) && ctx.Err() == nil {
			return b.landHandedOn(ctx, d, scope, "", land)
		}
		return err
	}
	// An ask a follower before this one left would end this landing unasked.
	_ = b.HandOn.Drop(ctx, d.rig)
	done := make(chan error, 1)
	go func() { done <- land(ctx) }()
	every := b.HandOnEvery
	if every <= 0 {
		every = HandOnLook
	}
	host := ""
	for looks := 0; ; {
		var look <-chan time.Time
		if host == "" && looks < HandOnLooks {
			look = time.After(every)
		}
		select {
		case err := <-done:
			_ = b.HandOn.Drop(ctx, d.rig)
			if !errors.Is(err, ErrHandedOn) {
				return err
			}
			return b.landHandedOn(ctx, d, scope, host, land)
		case <-look:
			looks++
			if free, ok := b.freeHost(ctx, d); ok && b.HandOn.Ask(ctx, d.rig) == nil {
				host = free
			}
		}
	}
}

// landHandedOn lands on another host the batch the home's landing handed on: on
// the freest host with room now, or on asked, the one that had room at the ask.
// A landing that ended handed on with no ask of this follower's (asked empty)
// and no host with room now is landed at home again.
func (b *BatchLandings) landHandedOn(ctx context.Context, d batchDue, scope LandScope, asked string, land func(context.Context) error) error {
	host, ok := b.freeHost(ctx, d)
	if !ok {
		host = asked
	}
	if host == "" {
		return land(ctx)
	}
	return b.Elsewhere.Land(ctx, host, d.rig, scope)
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
	poll := b.HandOnPoll
	if poll <= 0 {
		poll = HandOnPoll
	}
	rig := report.Rig
	return &handOnGateLock{lock: lock, poll: poll, asked: func() bool { return b.HandOn.Asked(ctx, rig) }}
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
	wait, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		for {
			select {
			case <-wait.Done():
				return
			case <-time.After(h.poll):
				if h.asked() {
					cancel(ErrHandedOn)
					return
				}
			}
		}
	}()
	turn, err := h.lock.Take(wait, holder, held)
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(wait), ErrHandedOn) {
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
