package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// Of two calls for one part, in two processes or one, the second waits for the
// first to give up the start of the part's worker and goes on when it has, and a
// wait that its context ends is refused (mw-bstskmd).
func TestAPartStartLockHoldsOffAnotherCallUntilItIsGivenUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs", "mw-x.1", "check-1-part-1.start.lock")
	first, err := partProcess{}.LockStart(context.Background(), path)
	if err != nil {
		t.Fatalf("expected the first call to take the lock, got %v", err)
	}

	short, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if release, err := (partProcess{}).LockStart(short, path); err == nil {
		release()
		t.Fatal("expected a second call to be held off while the first holds the lock")
	}

	got := make(chan error, 1)
	go func() {
		release, err := partProcess{}.LockStart(context.Background(), path)
		if err == nil {
			release()
		}
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	first()
	select {
	case err := <-got:
		if err != nil {
			t.Errorf("expected the second call to take the lock once it was given up, got %v", err)
		}
	case <-hangguard.After():
		t.Fatal("expected the second call to take the lock once it was given up")
	}
}

// The gate's and the specs' processes take the same lock a part's does, so a
// start of any of the three is held off by a call that holds it (mw-gq6.2020).
func TestTheGateAndSpecsStartLocksHoldOffAnotherCall(t *testing.T) {
	for name, lock := range map[string]func(context.Context, string) (func(), error){
		"gate":  gateProcess{}.LockStart,
		"specs": specsProcess{}.LockStart,
	} {
		path := filepath.Join(t.TempDir(), "runs", "mw-x.1", "check-1-"+name+".start.lock")
		first, err := lock(context.Background(), path)
		if err != nil {
			t.Fatalf("%s: expected the first call to take the lock, got %v", name, err)
		}
		short, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		if release, err := lock(short, path); err == nil {
			release()
			t.Errorf("%s: expected a second call to be held off while the first holds the lock", name)
		}
		cancel()
		first()
	}
}
