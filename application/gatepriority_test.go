package application_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1937: mw-2y20jqq, a P1 fix, waited some fifty minutes for the host's gate
// lock behind P3 work that queued before it. A story's check and close-out ask the
// gate lock by the story's priority, so that the lock's queue puts it ahead of
// less urgent waiters; a batch still asks ahead of them all.

func aP1Story(t *testing.T) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A P1 fix"})
	if err := tracker.SetPriority("mw-x.1", 1); err != nil {
		t.Fatal(err)
	}
	return tracker
}

func everyTakeAskedWith(t *testing.T, lock *aWatchedGateLock, want int, what string) {
	t.Helper()
	if len(lock.priorities) == 0 {
		t.Fatalf("expected %s to take the gate lock", what)
	}
	for i, got := range lock.priorities {
		if got != want {
			t.Errorf("expected take %d of %s's gate lock asked with priority %d, got %d (-1 is none)", i+1, what, want, got)
		}
	}
}

func TestAP1StorysCloseOutAsksForTheGateLockAsAP1(t *testing.T) {
	lock := &aWatchedGateLock{}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}

	report, err := application.Next{
		Tracker: aP1Story(t), Vault: vault, Worktrees: landing, Landing: landing,
		Checks: &checksUnderTheLock{lock: lock}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(), GateLock: lock,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if err != nil || !report.Landed {
		t.Fatalf("expected the story to land, got %v and %+v", err, report)
	}
	everyTakeAskedWith(t, lock, 1, "a P1 story's close-out")
}

func TestAP1StorysCheckAsksForTheGateLockAsAP1(t *testing.T) {
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lock := &aWatchedGateLock{}
	now := time.Date(2026, 12, 11, 14, 50, 0, 0, time.UTC)

	report, err := application.Check{
		Tracker: aP1Story(t), Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &checksUnderTheLock{lock: lock},
		Slot: aSlot{}, GateLock: lock, Records: &mapRecords{}, PartSlotWait: 9 * time.Minute,
		CallNow: func() time.Time { return now },
		Host:    "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if err != nil || !report.Passed() {
		t.Fatalf("expected the check to pass, got %v and %+v", err, report.Refusals)
	}
	everyTakeAskedWith(t, lock, 1, "a P1 story's check")
}

func TestABatchsGateAsksForTheGateLockAheadOfStoriesAndByNoPriority(t *testing.T) {
	lock := &aWatchedGateLock{}
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: &checksUnderTheLock{lock: lock}, GateLock: lock,
		Host: "laptop", Seat: "builder", Out: io.Discard, Err: io.Discard,
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 956, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}}}

	if checked, err, _ := land.GateTheBatchRun(context.Background(), t.TempDir(), report); err != nil || !checked.Passed {
		t.Fatalf("expected the batch's gate to pass, got %+v and %v", checked, err)
	}
	if lock.ahead != lock.taken {
		t.Errorf("expected every take of the batch's gate lock asked ahead of single stories: %d of %d were", lock.ahead, lock.taken)
	}
	everyTakeAskedWith(t, lock, -1, "a batch's gate")
}
