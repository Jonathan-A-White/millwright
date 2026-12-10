package application

import (
	"context"
	"fmt"
)

// LandProcesses is the port the follower's landings are begun and waited for
// through. Each runs in a process apart from the follower: a follower that
// stops, as it does after every landing of the factory rig, leaves it running,
// and the one that comes back waits for it (mw-gq6.470). The real adapter is
// infrastructure/apartproc; the fake is apptest.FakeLandProcesses.
type LandProcesses interface {
	// Begin starts mw land <rig>, or with one mw land <rig> --one, unless a
	// landing of rig begun earlier, by this follower or another, is still
	// running or ended with no follower told how: that one is the landing.
	Begin(ctx context.Context, rig string, one bool) error
	// BeginScoped is Begin for a landing of some of the queue: mw land <rig>
	// with --only and --without as the scope names them.
	BeginScoped(ctx context.Context, rig string, scope LandScope) error
	// Wait returns when the landing of rig ends: nil if it landed, an error if
	// it failed or ended without saying. Once told, it is no longer pending. A
	// ctx that ends stops the wait, not the landing.
	Wait(ctx context.Context, rig string) error
	// Pending names the rigs whose landing is running or ended with no
	// follower told how, in name order.
	Pending(ctx context.Context) ([]string, error)
}

// DetachedLand is BatchLandings' Land and Pending for landings run apart from
// the follower: a landing a follower before this one began is found and
// waited for, not begun again beside it.
type DetachedLand struct {
	Processes LandProcesses
}

// Land begins the landing of rig, or finds the one running, and waits for it.
// A wait the follower stopping ends is ErrLeftRunning: the landing goes on.
func (d DetachedLand) Land(ctx context.Context, rig string, one bool) error {
	if err := d.Processes.Begin(ctx, rig, one); err != nil {
		return LeftRunning(ctx, fmt.Errorf("beginning mw land %s: %w", rig, err))
	}
	return LeftRunning(ctx, d.Processes.Wait(ctx, rig))
}

// LandScoped is Land for a landing of some of the queue (LandScope).
func (d DetachedLand) LandScoped(ctx context.Context, rig string, scope LandScope) error {
	if err := d.Processes.BeginScoped(ctx, rig, scope); err != nil {
		return LeftRunning(ctx, fmt.Errorf("beginning mw land %s: %w", rig, err))
	}
	return LeftRunning(ctx, d.Processes.Wait(ctx, rig))
}

// Pending is the Processes' Pending.
func (d DetachedLand) Pending(ctx context.Context) ([]string, error) {
	return d.Processes.Pending(ctx)
}
