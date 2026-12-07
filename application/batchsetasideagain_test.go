package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-qqxlwm3.4: a story set aside beside branches that merge stayed queued, was
// set aside again by the next batch that had a green story to land, and was handed
// back at the second without a fixer having seen it: only a batch of which every
// branch conflicts was given one. The second batch to set a story aside for a
// conflict with its batch mates gives it the fixer once the green part has pushed.

const fixerCommit = "batchcommit1"

// aLandingWhoseFixerMerges answers, for a batch the fixer has left at fixerCommit,
// that it holds each green story's branch, and the set-aside one's too when
// fixerMerges is set.
type aLandingWhoseFixerMerges struct {
	*aBranchConflictLanding
	fixerMerges string
}

func (l aLandingWhoseFixerMerges) Ahead(ctx context.Context, dir, branch, base string) (int, error) {
	if base == fixerCommit && (branch != "origin/mw/mw-e.2" || l.fixerMerges == "mw-e.2") {
		return 0, nil
	}
	return l.aBranchConflictLanding.Ahead(ctx, dir, branch, base)
}

// aRunnerNotingPushes remembers how many pushes had been made when a fixer was started.
type aRunnerNotingPushes struct {
	endedRunner
	landing       *aBranchConflictLanding
	pushedAtStart []int
}

func (r *aRunnerNotingPushes) Start(ctx context.Context, spec application.SessionSpec) error {
	r.landing.mu3.Lock()
	r.pushedAtStart = append(r.pushedAtStart, r.landing.pushed)
	r.landing.mu3.Unlock()
	return r.endedRunner.Start(ctx, spec)
}

// aSecondMixedBatch runs two batches in a row over three stories of which mw-e.2
// conflicts with its mates, and returns the second.
func aSecondMixedBatch(t *testing.T, fixerMerges string) (aSetAsideBatch, *aRunnerNotingPushes) {
	t.Helper()
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	a = aQueuedClaim(t, a)
	a.land.Next.Landing = aLandingWhoseFixerMerges{a.landing, fixerMerges}
	a.checks.passes = []bool{true, true}
	runner := &aRunnerNotingPushes{endedRunner: a.runner, landing: a.landing}
	a.land.Next.Runner = runner

	a.run(t)
	if !a.report.Landed || a.report.Fixer != nil || len(runner.pushedAtStart) != 0 {
		t.Fatalf("expected the first batch to land its green part with no fixer, got landed %v, fixer %+v, held %q", a.report.Landed, a.report.Fixer, a.report.Held)
	}
	second := aLaterBatch(a, 596)
	second.run(t)
	return second, runner
}

func TestASetAsideStoryOfTheSecondMixedBatchIsGivenTheFixerAfterTheGreenPartPushed(t *testing.T) {
	second, runner := aSecondMixedBatch(t, "")
	r := second.report

	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the green part landed and nothing held, got landed %v, held %q", r.Landed, r.Held)
	}
	if r.Fixer == nil || !r.Fixer.Started {
		t.Fatalf("expected the second batch to give mw-e.2 its fixer, got %+v", r.Fixer)
	}
	if got := runner.pushedAtStart; len(got) != 1 || got[0] != 2 {
		t.Errorf("expected the fixer started once, after the first push of the two batches (the second batch's), got pushes at start %v", got)
	}
	if second.landing.pushed != 2 {
		t.Errorf("expected the fixer that merged nothing to cause no push, got %d pushes in all", second.landing.pushed)
	}
	if len(r.Merged) != 2 || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Errorf("expected the two green stories landed and mw-e.2 still set aside, got merged %d, set aside %+v", len(r.Merged), r.SetAside)
	}
	if got := second.tracker.State("mw-e.2", application.RunState); got == application.RunQueued {
		t.Errorf("expected mw-e.2, which the fixer did not merge, handed back at its second set-aside, got run=%q", got)
	}
}

func TestASetAsideStoryTheFixerMergesAfterTheGreenPartPushedLandsInASecondPush(t *testing.T) {
	second, runner := aSecondMixedBatch(t, "mw-e.2")
	r := second.report

	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the batch landed, got landed %v, held %q", r.Landed, r.Held)
	}
	if got := runner.pushedAtStart; len(got) != 1 || got[0] != 2 {
		t.Errorf("expected the fixer started after the green part's push, got pushes at start %v", got)
	}
	if second.landing.pushed != 3 {
		t.Errorf("expected the green part and then what the fixer merged pushed in the second batch after the first batch's own, got %d pushes in all", second.landing.pushed)
	}
	if len(r.Merged) != 3 || len(r.SetAside) != 0 {
		t.Fatalf("expected all three landed, got merged %d, set aside %+v", len(r.Merged), r.SetAside)
	}
	var byFixer bool
	for _, s := range r.Merged {
		if s.ID == "mw-e.2" {
			byFixer = s.ByFixer
		}
	}
	if !byFixer || second.checks.runs != 3 {
		t.Errorf("expected mw-e.2 merged by the fixer and the tests run on the green part and again on what the fixer merged, got by fixer %v, %d runs", byFixer, second.checks.runs)
	}
	if got := second.tracker.State("mw-e.2", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.2 not handed back, the batch having landed it, got run=%q", got)
	}
}

func TestASetAsideStoryOfTheFirstMixedBatchIsGivenNoFixer(t *testing.T) {
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	a = aQueuedClaim(t, a)
	a.run(t)
	if a.report.Fixer != nil || len(a.runner.Started()) != 0 {
		t.Errorf("expected no fixer for a story set aside once, got %+v, started %v", a.report.Fixer, a.runner.Started())
	}
}

func TestASetAsideStoryWhoseFixerCannotStartDoesNotHoldTheGreenPartThatLanded(t *testing.T) {
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	a = aQueuedClaim(t, a)
	a.run(t)
	a.runner.StartErr = context.DeadlineExceeded
	second := aLaterBatch(a, 596)
	second.run(t)

	if !second.report.Landed || second.report.Held != "" {
		t.Fatalf("expected the green part landed though no fixer could start, got landed %v, held %q", second.report.Landed, second.report.Held)
	}
	if joined := strings.Join(second.report.Notes, "\n"); !strings.Contains(joined, "fixer") {
		t.Errorf("expected a note naming the fixer's trouble, got %q", second.report.Notes)
	}
}
