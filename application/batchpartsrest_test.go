package application_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2141: a red batch landed again in parts on another host left the home's
// follower asking for a part that was over (lampas, 13:16 to 13:46Z, 12-23): it
// landed nothing and rested the whole rig for batch_every with five stories
// queued.

// landScopedOf is what mw land does for a scope on the fake tracker: it lands
// the queued stories the scope takes, but none of skipped.
func (j *aLandingJob) landScopedOf(ctx context.Context, scope application.LandScope, skipped ...string) {
	j.t.Helper()
	j.asked = append(j.asked, "only="+strings.Join(scope.Only, ",")+" without="+strings.Join(scope.Without, ","))
	work, err := j.tracker.WorkInHand(ctx)
	mustDo(j.t, err)
	for _, d := range work.Running {
		id := d.Story.ID
		if !application.QueuedForBatch(d) || containsString(skipped, id) || containsString(scope.Without, id) ||
			(len(scope.Only) > 0 && !containsString(scope.Only, id)) {
			continue
		}
		mustDo(j.t, j.tracker.SetStoryState(ctx, id, application.RunState, application.RunLanded, "landed"))
	}
}

// stillQueued is the ids of ids still queued.
func (j *aLandingJob) stillQueued(ids ...string) []string {
	j.t.Helper()
	work, err := j.tracker.WorkInHand(context.Background())
	mustDo(j.t, err)
	var left []string
	for _, d := range work.Queued() {
		if containsString(ids, d.Story.ID) {
			left = append(left, d.Story.ID)
		}
	}
	return left
}

func TestAnEmptyPartOfAHeldBatchDoesNotRestTheRestOfTheQueue(t *testing.T) {
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-9")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	// mw land takes nothing of lp-1, however it is asked.
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		j.landScopedOf(ctx, scope, "lp-1")
		return nil
	}
	landings.Land = func(ctx context.Context, _ string, _ bool) error {
		j.landScopedOf(ctx, application.LandScope{}, "lp-1")
		return nil
	}
	job := landings.Job()

	mustDo(t, job.Run(ctx))
	if want := []string{"only=lp-1 without="}; !reflect.DeepEqual(j.asked, want) {
		t.Fatalf("expected the held batch's part asked for, got %v", j.asked)
	}
	mustDo(t, job.Run(ctx)) // the next pass, at once
	if left := j.stillQueued("lp-5", "lp-6"); len(left) != 0 {
		t.Fatalf("expected the other stories landed by the next pass, still queued: %v (asked %v)", left, j.asked)
	}
	if want := "only= without=lp-1"; j.asked[len(j.asked)-1] != want {
		t.Fatalf("expected the rest landed without the part that took nothing, got %v", j.asked)
	}
	// The part that took nothing rests: it is not asked for again before batch_every.
	asked := len(j.asked)
	mustDo(t, job.Run(ctx))
	j.now = j.now.Add(domain.DefaultBatchEvery - time.Minute)
	mustDo(t, job.Run(ctx))
	if len(j.asked) != asked {
		t.Fatalf("expected the empty part left be before batch_every, got %v", j.asked)
	}
	j.now = j.now.Add(2 * time.Minute)
	mustDo(t, job.Run(ctx))
	if len(j.asked) != asked+1 || j.asked[asked] != "only=lp-1 without=" {
		t.Fatalf("expected the part tried again after batch_every, got %v", j.asked)
	}
}

// partsElsewhere is the follower's landings run apart from it: a landing begun
// now lands its scope at once, and one owed from before is waited for.
type partsElsewhere struct {
	apptest.FakeLandProcesses
	land func(ctx context.Context, scope application.LandScope)
}

func (p *partsElsewhere) Begin(ctx context.Context, rig string, one bool) error {
	return p.BeginScoped(ctx, rig, application.LandScope{One: one})
}

func (p *partsElsewhere) BeginScoped(ctx context.Context, rig string, scope application.LandScope) error {
	before := p.Begun(rig)
	if err := p.FakeLandProcesses.BeginScoped(ctx, rig, scope); err != nil || p.Begun(rig) == before {
		return err
	}
	p.land(ctx, scope)
	return p.End(rig, nil)
}

func TestABatchLandedElsewhereIsKnownBeforeItsPartsAreAskedAgain(t *testing.T) {
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	// lp-1 and lp-2 of batch 1078 have landed on the desktop as batch 1079; lp-3
	// of it, and two others, are queued.
	for _, id := range []string{"lp-3", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-2*time.Hour), 1078, "lp-1", "lp-2", "lp-3")))
	procs := &partsElsewhere{}
	procs.land = func(ctx context.Context, scope application.LandScope) { j.landScopedOf(ctx, scope) }
	// The landing of batch 1079, begun by a follower before this one, has ended
	// with nobody told; its line has not arrived.
	mustDo(t, procs.FakeLandProcesses.Begin(ctx, "lampas", false))
	mustDo(t, procs.End("lampas", nil))
	detached := application.DetachedLand{Processes: procs}
	landings := j.landingsOn(j.tracker)
	landings.History = history
	landings.Land, landings.LandScoped, landings.Pending = detached.Land, detached.LandScoped, detached.Pending
	job := landings.Job()

	mustDo(t, job.Run(ctx)) // waits for batch 1079
	mustDo(t, job.Run(ctx)) // the next pass, its line still not here
	for _, asked := range j.asked {
		if strings.Contains(asked, "lp-3 ") {
			t.Fatalf("landed in parts from a history that lacks batch 1079: %v", j.asked)
		}
	}
	if left := j.stillQueued("lp-5", "lp-6"); len(left) != 0 {
		t.Fatalf("expected the other stories landed meanwhile, still queued: %v (asked %v)", left, j.asked)
	}
	if left := j.stillQueued("lp-3"); len(left) != 1 {
		t.Fatalf("expected lp-3 left queued until the line arrives, asked %v", j.asked)
	}

	// The line arrives: batch 1078 is no longer the rig's last, and lp-3 lands
	// with the queue.
	mustDo(t, history.AppendBatch(ctx, application.BatchMetric{Kind: application.BatchKind, At: j.now, Rig: "lampas",
		Host: "desktop", Batch: 1079, Stories: 2, IDs: []string{"lp-1", "lp-2"}, Outcome: application.BatchGreen}))
	j.queued("lampas", "lp-7", 600)
	mustDo(t, job.Run(ctx))
	if left := j.stillQueued("lp-3", "lp-7"); len(left) != 0 {
		t.Fatalf("expected lp-3 landed with the queue once the line arrived, still queued: %v (asked %v)", left, j.asked)
	}
}
