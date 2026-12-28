package beads_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2336: a bd create on the Yoga met another host's commit on the one
// Dolt server, and the write was lost, since nothing ran it again. Dolt rolls
// the whole transaction back on 1213, so the same command is safe to run again.
const conflictWords = "Error: commit write tx: Error 1213 (40001): serialization failure: " +
	"this transaction conflicts with a committed transaction from another client, try restarting transaction."

func TestABdWriteAnotherClientBeatToTheCommitIsRunAgainAfterAShortWait(t *testing.T) {
	gateway, waits, runs := breakingBd(t, conflictWords, 1)

	err := gateway.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{"k": "v"})

	if err != nil {
		t.Fatalf("expected the second try to succeed, got %v", err)
	}
	if runs() != 2 || len(*waits) != 1 {
		t.Fatalf("expected two runs and one wait, got %d runs and waits %v", runs(), *waits)
	}
	if wait := (*waits)[0]; wait <= 0 || wait >= 5*time.Second {
		t.Errorf("expected a short wait under 5s, got %v", wait)
	}
}

func TestABdWriteThatIsAlwaysBeatenToTheCommitGivesUpAsATransientFault(t *testing.T) {
	gateway, waits, runs := breakingBd(t, conflictWords, 100)

	err := gateway.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{"k": "v"})

	if err == nil {
		t.Fatalf("expected the gateway to give up")
	}
	fault, ok := application.Faulted(err)
	if !ok {
		t.Fatalf("expected a TransientFault, got %v", err)
	}
	if !strings.Contains(fault.Why, "1213") || !strings.Contains(err.Error(), "serialization failure") {
		t.Errorf("expected the fault to name the conflict, got why %q and %v", fault.Why, err)
	}
	if runs() < 2 || runs() > 5 || len(*waits) != runs()-1 {
		t.Fatalf("expected a few runs with a wait between each, got %d runs and waits %v", runs(), *waits)
	}
	for _, wait := range *waits {
		if wait >= 5*time.Second {
			t.Errorf("expected each wait under 5s, got %v", wait)
		}
	}
}

func TestABdWriteThatTimedOutIsRunOnce(t *testing.T) {
	gateway, waits, runs := breakingBd(t, "read tcp 10.88.0.2:3307: i/o timeout", 1)

	err := gateway.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{"k": "v"})

	if err == nil {
		t.Fatalf("expected the timeout to come back")
	}
	if runs() != 1 || len(*waits) != 0 {
		t.Errorf("a write that may have been done must run once, got %d runs and waits %v", runs(), *waits)
	}
}
