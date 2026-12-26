package rig_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-gq6.1421: the bound of the run of the failing tests on main starts after
// the wait for a test-runner slot, not before it.

func TestARunOfNamedTestsIsCutAtItsBoundOnceItHasStarted(t *testing.T) {
	checks := rig.NewChecks(rig.WithNamedCommands(map[string]string{"lampas": "sleep 600"}))
	// The sleep outlasts the hang guard: a run that waited for it is ended by the
	// guard, not by its 200 ms bound.
	err := hangguard.Call(t, "the run", func() error {
		_, err := checks.RunNamed(application.WithRunBound(context.Background(), 200*time.Millisecond), "lampas", t.TempDir(), []string{"a.test.ts"})
		return err
	})
	var cut *application.RunCutError
	if !errors.As(err, &cut) {
		t.Fatalf("expected the run to be cut at its bound with a RunCutError, got %v", err)
	}
	if cut.Bound != 200*time.Millisecond {
		t.Errorf("expected the cut to name its bound, got %s", cut.Bound)
	}
}

// The clock of this test is its own, for the slot's wait and for the bound
// alike, so how long a loaded host takes to start the command is no part of
// either (mw-gq6.2272).
func TestAWaitForATestRunnerSlotIsNotCountedInTheBoundOfARun(t *testing.T) {
	dir := t.TempDir()
	holder, err := rig.NewTestRuns(dir, 1).Take(context.Background(), "a run going")
	if err != nil {
		t.Fatalf("taking the one slot: %v", err)
	}
	defer holder()

	began := time.Now()
	at := began
	var boundEnds time.Time
	var cut context.CancelFunc
	var bounds []time.Duration
	// Each poll of the wait moves the clock, past a bound that had started, and
	// the slot is given back after longer than the bound.
	sleep := func(ctx context.Context, d time.Duration) error {
		at = at.Add(d)
		if cut != nil && !at.Before(boundEnds) {
			cut()
		}
		if at.Sub(began) >= 1500*time.Millisecond {
			holder()
		}
		return ctx.Err()
	}

	checks := rig.NewChecks(
		rig.WithTestRuns(rig.NewTestRuns(dir, 1, rig.WithTestRunsClock(func() time.Time { return at }, sleep))),
		rig.WithNamedCommands(map[string]string{"lampas": "true"}))
	rig.SetRunBoundForTest(checks, func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		bounds = append(bounds, d)
		runCtx, cancel := context.WithCancel(ctx)
		boundEnds, cut = at.Add(d), cancel
		return runCtx, cancel
	})
	run, err := checks.RunNamed(application.WithRunBound(context.Background(), time.Second), "lampas", t.TempDir(), []string{"a.test.ts"})
	if err != nil {
		t.Fatalf("expected a run that waited for its slot longer than its bound of 1s to run inside it, got %v", err)
	}
	if !run.Ran || !run.Passed {
		t.Errorf("expected the run to have been made and passed, got %+v", run)
	}
	if waited := at.Sub(began); waited < time.Second {
		t.Errorf("expected the run to have waited past its bound for the slot, it waited %s", waited)
	}
	if len(bounds) != 1 || bounds[0] != time.Second {
		t.Errorf("expected the run to have been bounded once, at 1s, got %v", bounds)
	}
}
