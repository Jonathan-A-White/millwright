package application_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1917, mw land's side: the follower asks the home's landing to hand its
// batch on; mw land reads the ask while it waits for its first turn at the gate
// lock, and ends there held with nothing run, pushed or given to a fixer, exiting
// BatchHandedOnExit. A landing that finds the lock free has it and runs as before.

// aGateLockOfAnother is the host's gate lock as a batch finds it: held by another
// gate until the wait is given up, or free.
type aGateLockOfAnother struct {
	free bool

	mu    sync.Mutex
	takes int
}

type aTurn struct{}

func (aTurn) Release(context.Context) error { return nil }
func (aTurn) HeldBy() string                { return "batch 595 of millwright" }

func (g *aGateLockOfAnother) Take(ctx context.Context, _ string, held func(by string)) (application.GateTurn, error) {
	g.mu.Lock()
	g.takes++
	g.mu.Unlock()
	if g.free {
		return application.GateTurn{Holding: aTurn{}}, nil
	}
	if held != nil {
		held("mw-u2w5klk.713 check")
	}
	select {
	case <-ctx.Done():
		return application.GateTurn{}, ctx.Err()
	case <-time.After(time.Minute): // a hang guard: the test fails, not hangs
		return application.GateTurn{Holding: aTurn{}, Waited: time.Minute, For: "mw-u2w5klk.713 check"}, nil
	}
}

// aBatchAskedToHandOn is a batch of two stories whose follower has asked it to
// hand on, at a gate lock as given.
func aBatchAskedToHandOn(t *testing.T, lock *aGateLockOfAnother) aSetAsideBatch {
	t.Helper()
	a := aBatchOf(t, 2)
	handOn := &apptest.FakeBatchHandOn{}
	if err := handOn.Ask(context.Background(), "millwright"); err != nil {
		t.Fatal(err)
	}
	a.land.Next.GateLock = lock
	a.land.HandOn, a.land.HandOnPoll = handOn, time.Millisecond
	return a
}

func TestABatchAskedToHandOnWhileItWaitsForTheGateLockRunsNothingAndExitsHandedOn(t *testing.T) {
	a := aBatchAskedToHandOn(t, &aGateLockOfAnother{})
	a.run(t)

	r := a.report
	if r.Landed || !strings.Contains(r.Held, "nothing landed, the stories stay queued") {
		t.Fatalf("expected the batch held as handed on, got landed %v, held %q", r.Landed, r.Held)
	}
	if a.checks.runs != 0 || a.landing.pushed != 0 {
		t.Fatalf("expected no test run and no push, got %d runs and %d pushes", a.checks.runs, a.landing.pushed)
	}
	if got := a.runner.Started(); len(got) != 0 || r.Fixer != nil {
		t.Fatalf("expected no fixer started, got %v and %+v", got, r.Fixer)
	}
	err := r.HeldErr()
	if !errors.Is(err, application.ErrHandedOn) || application.ExitStatus(err) != application.BatchHandedOnExit {
		t.Fatalf("expected mw land to exit %d for the follower, got %d from %v", application.BatchHandedOnExit, application.ExitStatus(err), err)
	}
}

func TestABatchAskedToHandOnThatFindsTheGateLockFreeLandsAsBefore(t *testing.T) {
	a := aBatchAskedToHandOn(t, &aGateLockOfAnother{free: true})
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" || a.checks.runs != 1 || a.landing.pushed != 1 {
		t.Fatalf("expected the batch tested once and landed, got landed %v, held %q, %d runs, %d pushes", r.Landed, r.Held, a.checks.runs, a.landing.pushed)
	}
	if err := r.HeldErr(); err != nil {
		t.Fatalf("expected mw land to end clean, got %v", err)
	}
}

// A held batch that is not handed on exits 1, as before.
func TestABatchHeldForItsTestsIsNotHandedOn(t *testing.T) {
	r := application.BatchReport{Rig: "millwright", Number: 9, Held: "the rig's tests on the batch failed: `make test`"}
	if err := r.HeldErr(); errors.Is(err, application.ErrHandedOn) || application.ExitStatus(err) != 1 {
		t.Fatalf("expected exit status 1, got %d from %v", application.ExitStatus(err), err)
	}
}

// A batch that has had its fixer is not handed on: the fixer's merges are in
// this landing alone. Nor is a second run of the gate: the batch has had the lock.
func TestABatchThatHadItsFixerOrItsGateIsNotHandedOn(t *testing.T) {
	lock := &aGateLockOfAnother{}
	a := aBatchAskedToHandOn(t, lock)
	ctx := context.Background()
	fixed := &application.BatchReport{Rig: "millwright", Fixer: &application.BatchFixing{Name: "batch-millwright-595", Started: true}}
	if got := a.land.HandOnLockOf(ctx, fixed, lock); got != application.GateLock(lock) {
		t.Fatalf("expected the gate lock of a batch that had its fixer taken as it is, got %T", got)
	}
	again := &application.BatchReport{Rig: "millwright", GateRuns: 1}
	if got := a.land.HandOnLockOf(ctx, again, lock); got != application.GateLock(lock) {
		t.Fatalf("expected the gate lock of a second run taken as it is, got %T", got)
	}
	if got := a.land.HandOnLockOf(ctx, &application.BatchReport{Rig: "millwright"}, lock); got == application.GateLock(lock) {
		t.Fatal("expected the first run's gate lock to read the ask")
	}
}

// mw-gq6.1920: the set-aside a handed-on batch counted before its gate is
// discarded with the batch, so the far host's batch, which merges the stories
// again, is the one count of it, not the second.
func TestASetAsideInAHandedOnBatchIsNotCounted(t *testing.T) {
	for _, before := range []string{"", "1"} {
		t.Run("before "+before, func(t *testing.T) {
			a := aBatchOf(t, 3, "mw-e.2")
			a.landing.onlyBesideMates("mw-e.2")
			a = aQueuedClaim(t, a)
			if before != "" {
				if err := a.tracker.SetStoryMetadata(context.Background(), "mw-e.2", map[string]string{application.BatchConflictsField: before}); err != nil {
					t.Fatal(err)
				}
			}
			handOn := &apptest.FakeBatchHandOn{}
			if err := handOn.Ask(context.Background(), "millwright"); err != nil {
				t.Fatal(err)
			}
			a.land.Next.GateLock = &aGateLockOfAnother{}
			a.land.HandOn, a.land.HandOnPoll = handOn, time.Millisecond
			a.run(t)

			if !errors.Is(a.report.HeldErr(), application.ErrHandedOn) {
				t.Fatalf("expected the batch handed on, got held %q", a.report.Held)
			}
			if got := a.tracker.Metadata("mw-e.2")[application.BatchConflictsField]; got != before {
				t.Errorf("expected mw-e.2's count of set-asides left as it was (%q) by a batch handed on, got %q", before, got)
			}
			if got := a.tracker.State("mw-e.2", application.RunState); got != application.RunQueued {
				t.Errorf("expected mw-e.2 still queued, got run=%q", got)
			}
		})
	}
}

// mw-gq6.1919: a batch handed on is no fault of the stories and lands nothing; the
// far host's batch is the one that tells the Mayor, so no Held mail is sent for it.
func TestABatchHandedOnMailsNoHeld(t *testing.T) {
	a := aBatchAskedToHandOn(t, &aGateLockOfAnother{})
	mailbox := apptest.NewFakeMailbox()
	a.land.Next.Mailbox = mailbox
	a.run(t)

	if !errors.Is(a.report.HeldErr(), application.ErrHandedOn) {
		t.Fatalf("expected the batch handed on, got held %q", a.report.Held)
	}
	a.land.MailTheBatch(context.Background(), a.report)
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 0 || len(a.report.Mailed) != 0 {
		t.Fatalf("expected no mail to the Mayor for a batch handed on, got %d in the inbox, mailed %v", len(inbox), a.report.Mailed)
	}
}

// mw-gq6.1922: a batch handed on is no fault of the stories and lands nothing, so
// it leaves no batch line in the metrics: its line would read as a held batch to
// the rules that read BatchLandings.History, and the far host's batch tells of
// the same stories.
func TestABatchHandedOnKeepsNoMetricsLine(t *testing.T) {
	a := aBatchAskedToHandOn(t, &aGateLockOfAnother{})
	history := &apptest.FakeBatchMetrics{}
	a.land.Metrics = history
	a.run(t)
	a.land.KeepTheBatchMetric(context.Background(), a.report)

	if !errors.Is(a.report.HeldErr(), application.ErrHandedOn) {
		t.Fatalf("expected the batch handed on, got held %q", a.report.Held)
	}
	if got := history.All(); len(got) != 0 {
		t.Fatalf("expected no metrics line for a batch handed on, got %+v", got)
	}
	for _, rec := range a.report.Records {
		if rec == application.MetricsFile {
			t.Fatalf("expected the metrics file left out of the records to commit, got %v", a.report.Records)
		}
	}
}
