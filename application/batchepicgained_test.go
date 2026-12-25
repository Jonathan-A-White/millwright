package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-svhwiaj.35: a step pushed to origin's epic branch after the batch's fetch,
// while its gate or its fixer ran, was still left out of main: the batch did not
// fetch and count again before it pushed.

// aStepInTheGate is a step pushed to origin's epic branch while the batch's
// onRun'th gate runs, and seen by the rig only once it has fetched again. It is
// the batch's checks, its worktrees and, around another landing, its landing.
type aStepInTheGate struct {
	application.Landing
	application.Worktrees
	application.Checks
	lacking       string
	onRun, runs   int
	pushed, known bool
}

func (s *aStepInTheGate) Run(ctx context.Context, dir, rig string) (application.Checked, error) {
	s.runs++
	s.pushed = s.pushed || s.runs == s.onRun
	return s.Checks.Run(ctx, dir, rig)
}

func (s *aStepInTheGate) Fetch(context.Context, string) error {
	s.known = s.pushed
	return nil
}

func (s *aStepInTheGate) Ahead(ctx context.Context, rigDir, branch, base string) (int, error) {
	if branch == "origin/epic/mw-e" {
		if s.known && base == "origin/mw/"+s.lacking {
			return 1, nil
		}
		return 0, nil
	}
	return s.Landing.Ahead(ctx, rigDir, branch, base)
}

// pushedWhileGating wires a into the step, pushed during the onRun'th gate.
func pushedWhileGating(a *aSetAsideBatch, landing application.Landing, onRun int) *aStepInTheGate {
	s := &aStepInTheGate{Landing: landing, Checks: a.checks, lacking: "mw-e.2", onRun: onRun}
	a.land.Next.Landing, a.land.Next.Worktrees, a.land.Next.Checks = s, s, s
	return s
}

const gainedWhy = "origin/epic/mw-e has 1 commit that origin/mw/mw-e.2 lacks"

func TestABatchDoesNotPushAnEpicLandingThatGainedAStepDuringTheGate(t *testing.T) {
	a := anEpicBatch(t, 3, false, []string{domain.EpicLandingLabel})
	pushedWhileGating(&a, a.land.Next.Landing, 1)
	a.run(t)

	r := a.report
	if r.Landed || a.landing.pushed != 0 {
		t.Fatalf("expected nothing pushed, got landed %v and %d pushes", r.Landed, a.landing.pushed)
	}
	if !strings.Contains(r.Held, gainedWhy) {
		t.Errorf("expected the batch held saying why, got %q", r.Held)
	}
	if len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" || !r.SetAside[0].LacksEpic ||
		!strings.Contains(r.SetAside[0].Why, gainedWhy) || r.SetAside[0].ConflictSetAsides != 1 {
		t.Errorf("expected mw-e.2 set aside once with the refusal's words, got %+v", r.SetAside)
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.3" {
		t.Errorf("expected mw-e.2 no longer counted as merged, got %s", got)
	}
	if comments := a.tracker.Comments("mw-e.2"); len(comments) != 1 || !strings.Contains(comments[0], gainedWhy) {
		t.Errorf("expected a note on mw-e.2 saying why, got %q", comments)
	}
}

// The second push, of what the batch's fixer merged, asks again too: the green
// part that landed stands.
func TestABatchDoesNotPushAFixersEpicLandingThatGainedAStepDuringTheGate(t *testing.T) {
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	mustDo(t, a.tracker.SetLabels("mw-e.2", domain.EpicLandingLabel))
	mustDo(t, a.tracker.SetStoryMetadata(context.Background(), "mw-e.2", map[string]string{application.BatchConflictsField: "1"}))
	aQueuedInTheTracker(t, a)
	for i, s := range a.report.Queue {
		detail, err := a.tracker.ShowStory(context.Background(), s.ID)
		mustDo(t, err)
		path, err := detail.Path()
		mustDo(t, err)
		a.report.Queue[i] = application.MergedStory(s.ID, "", detail, path)
	}
	a.checks.passes = []bool{true, true}
	pushedWhileGating(&a, aLandingWhoseFixerMerges{a.landing, "mw-e.2"}, 2)
	a.run(t)

	r := a.report
	if r.Fixer == nil || !r.Fixer.Started {
		t.Fatalf("expected the fixer given mw-e.2, got %+v (held %q)", r.Fixer, r.Held)
	}
	if !r.Landed || r.Held != "" || a.landing.pushed != 1 {
		t.Fatalf("expected the green part alone pushed, got landed %v, held %q, %d pushes", r.Landed, r.Held, a.landing.pushed)
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.3" {
		t.Errorf("expected mw-e.1 and mw-e.3 landed, got %s", got)
	}
	if len(r.SetAside) != 1 || !strings.Contains(r.SetAside[0].Why, gainedWhy) {
		t.Errorf("expected mw-e.2 set aside saying why, got %+v", r.SetAside)
	}
	if joined := strings.Join(r.Notes, "\n"); !strings.Contains(joined, gainedWhy) {
		t.Errorf("expected a note saying why, got %q", r.Notes)
	}
}
