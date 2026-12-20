package hostlock_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
)

// A lock taken without waiting: a second caller is told it is held, at once,
// and Held says so without taking it; once let go it is free again.
func TestTryTakesWithoutWaitingAndHeldLooksWithoutTaking(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "grist")
	grind := hostlock.NewTry(dir, hostlock.GrindFile(0))

	if held, err := grind.Held(ctx); err != nil || held {
		t.Fatalf("expected a lock never taken not held, got %v %v", held, err)
	}
	release, taken, err := grind.TryTake(ctx)
	if err != nil || !taken {
		t.Fatalf("expected a free lock taken, got %v %v", taken, err)
	}
	if info, err := os.Stat(filepath.Join(dir, hostlock.GrindFile(0))); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected the lock file 0600, got %v %v", info, err)
	}
	if held, err := hostlock.NewTry(dir, hostlock.GrindFile(0)).Held(ctx); err != nil || !held {
		t.Fatalf("expected the lock held, got %v %v", held, err)
	}

	// A try that waited on a held lock would never come back: the holder is this
	// test, and lets go only below.
	type tried struct {
		again bool
		taken bool
		err   error
	}
	got := endsBeforeTheHangGuard(t, "a try of a held lock", func() tried {
		again, taken, err := hostlock.NewTry(dir, hostlock.GrindFile(0)).TryTake(ctx)
		return tried{again != nil, taken, err}
	})
	if got.err != nil || got.taken || got.again {
		t.Fatalf("expected a held lock not taken, got %v %v", got.taken, got.err)
	}
	if _, taken, _ := hostlock.NewTry(dir, hostlock.PassFile).TryTake(ctx); !taken {
		t.Fatal("expected the pass lock apart from the grind lock")
	}

	release()
	if held, _ := grind.Held(ctx); held {
		t.Fatal("expected the lock free once let go")
	}
	if release, taken, _ := grind.TryTake(ctx); !taken {
		t.Fatal("expected the lock taken again once let go")
	} else {
		release()
	}
}

// A host's grind slots are locks of their own: holding one leaves the others
// free, and each is a file named for its number.
func TestGrindSlotsAreLocksOfTheirOwn(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "grist")
	slots := hostlock.GrindSlots(dir, 2)
	if len(slots) != 2 {
		t.Fatalf("expected 2 slots, got %d", len(slots))
	}
	release, taken, err := slots[0].TryTake(ctx)
	if err != nil || !taken {
		t.Fatalf("expected the first slot taken, got %v %v", taken, err)
	}
	defer release()
	if held, _ := slots[1].Held(ctx); held {
		t.Fatal("expected the second slot free while the first is held")
	}
	if _, err := os.Stat(filepath.Join(dir, "grind-0.lock")); err != nil {
		t.Fatalf("expected grind-0.lock: %v", err)
	}
	if got := len(hostlock.GrindSlots(dir, 0)); got != 1 {
		t.Fatalf("expected a concurrency below 1 to leave one slot, got %d", got)
	}
}

// mw-9rp4hu.1: the dispatch lock's file differs for two vault paths and is
// stable for one, so that a user serving two vaults can dispatch for both.
func TestDispatchFileForIsStablePerVaultAndDiffersBetweenVaults(t *testing.T) {
	a, b := "/home/luke/vault-a", "/home/luke/vault-b"
	if hostlock.DispatchFileFor(a) != hostlock.DispatchFileFor(a) || hostlock.DispatchFileFor(a) != hostlock.DispatchFileFor(a+"/") {
		t.Errorf("expected one vault to name one dispatch lock, got %q and %q", hostlock.DispatchFileFor(a), hostlock.DispatchFileFor(a+"/"))
	}
	if hostlock.DispatchFileFor(a) == hostlock.DispatchFileFor(b) {
		t.Errorf("expected two vaults to name two dispatch locks, both are %q", hostlock.DispatchFileFor(a))
	}
	if hostlock.DispatchFileFor(a) == hostlock.SyncFileFor(a) {
		t.Errorf("expected the dispatch and sync locks of one vault to be two files")
	}

	ctx, dir := context.Background(), t.TempDir()
	first, taken, err := hostlock.NewTry(dir, hostlock.DispatchFileFor(a)).TryTake(ctx)
	if err != nil || !taken {
		t.Fatalf("expected vault a's dispatch lock taken, got %v %v", taken, err)
	}
	defer first()
	if other, taken, _ := hostlock.NewTry(dir, hostlock.DispatchFileFor(b)).TryTake(ctx); !taken {
		t.Error("expected vault b's dispatch lock free while a's is held")
	} else {
		other()
	}
	if _, taken, _ := hostlock.NewTry(dir, hostlock.DispatchFileFor(a)).TryTake(ctx); taken {
		t.Error("expected vault a's dispatch lock held")
	}
}

// mw-gq6.1051: a grind slot says whose grind holds it, for as long as it is held.
func TestTryMarkedLockSaysWhoseGrindHoldsItAndForgetsWhenLetGo(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "grist")
	lock := hostlock.NewTry(dir, hostlock.GrindFile(0))
	release, taken, err := lock.TryTakeMarked(ctx, application.GristMarkFactory)
	if err != nil || !taken {
		t.Fatalf("expected a free lock taken, got %v %v", taken, err)
	}
	if mark, err := hostlock.NewTry(dir, hostlock.GrindFile(0)).Mark(ctx); err != nil || mark != application.GristMarkFactory {
		t.Fatalf("expected another reader to read the mark, got %q %v", mark, err)
	}
	release()
	if mark, _ := lock.Mark(ctx); mark != "" {
		t.Fatalf("expected the mark gone with the lock, got %q", mark)
	}

	// A mark a dead holder left behind is not the next holder's.
	if err := os.WriteFile(filepath.Join(dir, hostlock.GrindFile(0)), []byte(application.GristMarkFactory), 0o600); err != nil {
		t.Fatal(err)
	}
	release, taken, err = lock.TryTakeMarked(ctx, application.GristMarkTutor)
	if err != nil || !taken {
		t.Fatalf("expected the lock taken, got %v %v", taken, err)
	}
	defer release()
	if mark, _ := lock.Mark(ctx); mark != application.GristMarkTutor {
		t.Fatalf("expected the new holder's mark over the dead one's, got %q", mark)
	}
	// A plain take on a held, marked lock is refused and leaves the mark be.
	if _, taken, _ := hostlock.NewTry(dir, hostlock.GrindFile(0)).TryTakeMarked(ctx, application.GristMarkFactory); taken {
		t.Fatal("expected a held lock not taken")
	}
	if mark, _ := lock.Mark(ctx); mark != application.GristMarkTutor {
		t.Fatalf("expected a refused take to leave the holder's mark, got %q", mark)
	}
}
