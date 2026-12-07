package application_test

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-qqxlwm3.10: the stories of a batch's green part were pushed, but their
// ledger lines were written, and they closed, only after the fixer the batch gave
// a story set aside beside them had ended (Run's recordLanded runs after landIn),
// so a slow fixer delayed the close-out of work that was already on the target.

// aLedgerKept is a vault that counts the ledger lines appended to it.
type aLedgerKept struct {
	*fakeVault
	mu    sync.Mutex
	lines []string
}

func (v *aLedgerKept) AppendToLedger(ctx context.Context, seat, line string) error {
	v.mu.Lock()
	v.lines = append(v.lines, line)
	v.mu.Unlock()
	return v.fakeVault.AppendToLedger(ctx, seat, line)
}

func (v *aLedgerKept) count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.lines)
}

// aRunnerNotingTheLedger remembers how many ledger lines had been written when a fixer was started.
type aRunnerNotingTheLedger struct {
	endedRunner
	vault         *aLedgerKept
	ledgerAtStart []int
}

func (r *aRunnerNotingTheLedger) Start(ctx context.Context, spec application.SessionSpec) error {
	r.ledgerAtStart = append(r.ledgerAtStart, r.vault.count())
	return r.endedRunner.Start(ctx, spec)
}

func TestLedgerBeforeFixerTheGreenPartIsRecordedBeforeTheFixerOfASetAsideStoryRuns(t *testing.T) {
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	a = aQueuedClaim(t, a)
	a.checks.passes = []bool{true, true}
	vault := &aLedgerKept{fakeVault: a.land.Next.Vault.(*fakeVault)}
	runner := &aRunnerNotingTheLedger{endedRunner: a.runner, vault: vault}
	a.land.Next.Vault, a.land.Next.Runner = vault, runner
	a.land.Next.Worktrees = a.landing
	a.land.Next.Mailbox = apptest.NewFakeMailbox()
	a.land.Next.Stamps = apptest.NewFakeStampQueue()
	a.land.Next.Now = func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }
	a.land.Next.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	a.land.Next.Out, a.land.Next.Err = io.Discard, io.Discard

	a.land.LandTheBatchRecording(context.Background(), "/rigs/millwright/.landing-595", "/rigs/millwright", a.report)
	before := vault.count()
	second := aLaterBatch(a, 596)
	second.land.LandTheBatchRecording(context.Background(), "/rigs/millwright/.landing-596", "/rigs/millwright", second.report)
	r := second.report

	if !r.Landed || r.Held != "" || r.Fixer == nil || !r.Fixer.Started {
		t.Fatalf("expected the green part landed and mw-e.2 given the fixer, got landed %v, held %q, fixer %+v", r.Landed, r.Held, r.Fixer)
	}
	if got := runner.ledgerAtStart; len(got) != 1 || got[0]-before < 2 {
		t.Errorf("expected the ledger lines of the two green stories written before the fixer started, got %v lines when it started", got)
	}
	// What follows the push goes on from there and writes no line a second time.
	second.land.RecordLanded(context.Background(), "/rigs/millwright", r, &application.NextReport{}, func() {})
	if got := vault.count() - before; got != len(r.Merged) {
		t.Errorf("expected one ledger line for each of the %d stories the batch landed, got %d", len(r.Merged), got)
	}
}
