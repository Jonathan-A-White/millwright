package application_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2322: an npm ci that never ends is ended at its bound and run once more;
// a second time over is a fault of the host, not of the story.

func aHungInstall() error {
	// As the adapter says it: wrapped with the line it ran.
	return fmt.Errorf("running `npm ci && npm test` in /w: %w", &application.InstallHungError{
		Step: "npm ci --no-audit --no-fund", Bound: 10 * time.Minute, At: "idealTree",
	})
}

// aChecksWhoseInstallHangs is a rig whose install step is over its bound twice.
type aChecksWhoseInstallHangs struct{}

func (aChecksWhoseInstallHangs) Run(context.Context, string, string) (application.Checked, error) {
	return application.Checked{}, aHungInstall()
}

func TestAnInstallOverItsBoundTwiceHandsTheStoryBackAndFreesTheGateLock(t *testing.T) {
	lock := &aGateLock{}
	run, _ := aCloseOutUnderGateLock(t, lock, aChecksWhoseInstallHangs{})

	if run.report.Landed || run.report.Refused || !run.report.HandedBack || run.report.Reason != application.ReasonHostBusy {
		t.Fatalf("expected a hand-back for the host, got err %v and %+v", run.err, run.report)
	}
	for _, want := range []string{"npm ci --no-audit --no-fund", "10m", "host and not of the story"} {
		if !strings.Contains(run.err.Error(), want) {
			t.Errorf("expected the hand-back to say %q, got %q", want, run.err)
		}
	}
	if lock.taken != 1 || lock.freed != 1 {
		t.Errorf("expected the gate lock taken and given back, got %+v", lock)
	}
}

// aLandingWhoseGeneratorHangs is a merge whose generator's npm ci is over its
// bound twice.
type aLandingWhoseGeneratorHangs struct{ aLandingLanding }

func (*aLandingWhoseGeneratorHangs) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{}, aHungInstall()
}

func TestALandingsGeneratorWhoseInstallHangsHandsTheStoryBack(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingWhoseGeneratorHangs{aLandingLanding{fakeRetryLanding{AheadCount: 1}}}
	lock := &aGateLock{}

	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(), GateLock: lock,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if report.Landed || report.Refused || !report.HandedBack || report.Reason != application.ReasonHostBusy {
		t.Fatalf("expected a hand-back for the host, got err %v and %+v", err, report)
	}
	if lock.taken != lock.freed {
		t.Errorf("expected the gate lock given back, got %+v", lock)
	}
}

// aChecksOfABatchWhoseInstallHangs counts the runs of a batch's gate.
func TestABatchWhoseInstallHangsIsNoFaultOfItsStories(t *testing.T) {
	var out strings.Builder
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: aChecksWhoseInstallHangs{},
		Host: "laptop", Seat: "builder", Out: &out, Err: &out,
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 410, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}}}

	_, err, _ := land.GateTheBatchRun(context.Background(), t.TempDir(), report)

	var hung *application.InstallHungError
	if !errors.As(err, &hung) {
		t.Fatalf("expected an InstallHungError, got %v", err)
	}
	if !application.GateRanNothingForTest(*report, err) {
		t.Errorf("expected the batch to take it for no fault of its stories, got %+v", report)
	}
}
