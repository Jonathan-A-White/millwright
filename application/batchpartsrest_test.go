package application_test

import (
	"context"
	"errors"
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

// mw-gq6.2159: a landing in parts that failed rested the whole rig for
// batch_every, not only the stories of the held batch.

// aFailedPart is a follower on lampas with lp-1 and lp-2 of batch 1078, held red,
// queued with lp-5 and lp-6. Every part of the held batch fails, and leaves in
// the history what line makes of its stories; a nil line leaves none. A landing
// of the rest of the queue leaves its own green line, as mw land does. Its first
// pass has been run.
type aFailedPart struct {
	j       *aLandingJob
	history *apptest.FakeBatchMetrics
	job     application.SpringJob
}

func newAFailedPart(t *testing.T, line func(at time.Time, ids []string) application.BatchMetric) aFailedPart {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		if len(scope.Only) == 0 {
			j.landScopedOf(ctx, scope)
			mustDo(t, history.AppendBatch(ctx, application.BatchMetric{Kind: application.BatchKind, At: j.now, Rig: "lampas",
				Batch: 1080, Stories: 2, IDs: []string{"lp-5", "lp-6"}, Outcome: application.BatchGreen}))
			return nil
		}
		j.asked = append(j.asked, "only="+strings.Join(scope.Only, ",")+" without=")
		if line != nil {
			mustDo(t, history.AppendBatch(ctx, line(j.now, scope.Only)))
		}
		return errors.New("held: the rig's tests on the batch failed")
	}
	f := aFailedPart{j: j, history: history, job: landings.Job()}
	if err := f.job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail with the held part")
	}
	return f
}

func redLine(at time.Time, ids []string) application.BatchMetric { return heldBatch(at, 1079, ids...) }

// heldLine is a part held with no red of its own, which leaves batch 1078 the
// rig's last batch held red together.
func heldLine(at time.Time, ids []string) application.BatchMetric {
	line := heldBatch(at, 1079, ids...)
	line.Red = false
	return line
}

func TestAFailedPartDoesNotRestTheRestOfTheQueue(t *testing.T) {
	for name, line := range map[string]func(time.Time, []string) application.BatchMetric{
		"its line in the history":           redLine,
		"a line that leaves the batch held": heldLine,
		"its line not yet in the history":   nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newAFailedPart(t, line)
			mustDo(t, f.job.Run(context.Background())) // the next pass, at once
			if left := f.j.stillQueued("lp-5", "lp-6"); len(left) != 0 {
				t.Fatalf("expected the other stories landed by the next pass, still queued: %v (asked %v)", left, f.j.asked)
			}
			if want := "only= without=lp-1,lp-2"; f.j.asked[len(f.j.asked)-1] != want {
				t.Fatalf("expected the rest landed without the held stories, got %v", f.j.asked)
			}
		})
	}
}

func TestTheHeldStoriesOfAFailedPartAreNotBegunBeforeTheirRestEnds(t *testing.T) {
	for name, line := range map[string]func(time.Time, []string) application.BatchMetric{
		"a line that leaves the batch held": heldLine,
		"its line not yet in the history":   nil,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newAFailedPart(t, line)
			mustDo(t, f.job.Run(ctx)) // lands the rest
			asked := len(f.j.asked)
			mustDo(t, f.job.Run(ctx))
			f.j.now = f.j.now.Add(domain.DefaultBatchEvery - time.Minute)
			mustDo(t, f.job.Run(ctx))
			if len(f.j.asked) != asked {
				t.Fatalf("expected the held stories left be before batch_every, got %v", f.j.asked)
			}
			f.j.now = f.j.now.Add(2 * time.Minute)
			mustDo(t, f.job.Run(ctx))
			if left := f.j.stillQueued("lp-1", "lp-2"); len(left) != 0 {
				t.Fatalf("expected the held stories begun again after batch_every, still queued: %v (asked %v)", left, f.j.asked)
			}
		})
	}
}

func TestTheHeldStoriesOfAPartWithNoLineAreBegunAgainOnceItArrives(t *testing.T) {
	ctx := context.Background()
	f := newAFailedPart(t, nil)
	mustDo(t, f.job.Run(ctx)) // lands the rest
	asked := len(f.j.asked)
	mustDo(t, f.job.Run(ctx))
	if len(f.j.asked) != asked {
		t.Fatalf("expected the held stories left be while the line is not here, got %v", f.j.asked)
	}
	mustDo(t, f.history.AppendBatch(ctx, redLine(f.j.now, []string{"lp-1"})))
	mustDo(t, f.job.Run(ctx))
	if left := f.j.stillQueued("lp-1", "lp-2"); len(left) != 0 {
		t.Fatalf("expected the held stories begun again once the line arrived, still queued: %v (asked %v)", left, f.j.asked)
	}
}

func TestAFailedPartUnderAHarnessHoldRestsTheWholeRig(t *testing.T) {
	ctx := context.Background()
	f := newAFailedPart(t, redLine)
	reset := f.j.now.Add(2 * time.Hour)
	mustDo(t, f.j.tracker.SetNote(ctx, application.HarnessHoldKey("desktop"),
		reset.Format(time.RFC3339)+" usage-limit You've hit your weekly limit"))
	asked := len(f.j.asked)
	f.j.now = f.j.now.Add(domain.DefaultBatchEvery)
	mustDo(t, f.job.Run(ctx))
	if len(f.j.asked) != asked {
		t.Fatalf("expected the rig left be until the reset at %s, got %v", reset, f.j.asked)
	}
}

func TestAFailedLandingNotInPartsStillRestsTheWholeRig(t *testing.T) {
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	j.queued("lampas", "lp-1", 600)
	j.queued("lampas", "lp-2", 600)
	j.failing["lampas"] = errors.New("batch 1 of lampas was held")
	landings := j.landingsOn(j.tracker)
	landings.History = &apptest.FakeBatchMetrics{}
	landings.LandScoped = j.landScoped
	job := landings.Job()
	if err := job.Run(ctx); err == nil {
		t.Fatal("expected the failure named")
	}
	j.queued("lampas", "lp-5", 600)
	j.now = j.now.Add(domain.DefaultBatchEvery - time.Minute)
	mustDo(t, job.Run(ctx))
	if len(j.asked) != 1 {
		t.Fatalf("expected the whole rig left be before batch_every, got %v", j.asked)
	}
}

// mw-gq6.2165: a clean landing that left no line was waited for by the count of
// the rig's lines, so the line of the landing of the rest ended the wait, and the
// held story went back into the queue with the history still lacking its line.

func TestALandingOfTheRestDoesNotEndTheWaitForAnotherLandingsLine(t *testing.T) {
	for name, restLeavesALine := range map[string]bool{
		"the line of the rest in the history":     true,
		"the line of the rest not yet in it, too": false,
	} {
		t.Run(name, func(t *testing.T) { aWaitOutlivesTheRestsLanding(t, restLeavesALine) })
	}
}

func aWaitOutlivesTheRestsLanding(t *testing.T, restLeavesALine bool) {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-3", "lp-4", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2", "lp-3", "lp-4")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	var late []application.BatchMetric // the lines of the rest not yet here
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		if len(scope.Only) > 0 {
			// Both halves run clean on another host, the second taking nothing,
			// and neither line is here yet.
			j.landScopedOf(ctx, scope, "lp-3", "lp-4")
			return nil
		}
		taken := j.stillQueued("lp-5", "lp-6", "lp-7", "lp-8", "lp-9")
		j.landScopedOf(ctx, scope)
		line := application.BatchMetric{Kind: application.BatchKind, At: j.now, Rig: "lampas",
			Batch: 1080, Stories: len(taken), IDs: taken, Outcome: application.BatchGreen}
		if restLeavesALine {
			mustDo(t, history.AppendBatch(ctx, line))
		} else {
			late = append(late, line)
		}
		return nil
	}
	job := landings.Job()

	mustDo(t, job.Run(ctx)) // lands the held batch in parts
	mustDo(t, job.Run(ctx)) // lands the rest, which leaves its own line
	for _, id := range []string{"lp-7", "lp-8", "lp-9"} {
		j.queued("lampas", id, 600)
	}
	mustDo(t, job.Run(ctx))
	if left := j.stillQueued("lp-3", "lp-4"); len(left) != 2 {
		t.Fatalf("expected lp-3 and lp-4 left queued while its landing's line is not here, asked %v", j.asked)
	}
	if left := j.stillQueued("lp-7", "lp-8", "lp-9"); len(left) != 0 {
		t.Fatalf("expected the rest landed meanwhile, still queued: %v (asked %v)", left, j.asked)
	}

	// The line of the first half's landing arrives: the wait is over, once the
	// lines of the rest are here too (mw-gq6.2263).
	mustDo(t, history.AppendBatch(ctx, application.BatchMetric{Kind: application.BatchKind, At: j.now, Rig: "lampas",
		Host: "laptop", Batch: 1079, Stories: 2, IDs: []string{"lp-1", "lp-2"}, Outcome: application.BatchGreen}))
	if !restLeavesALine {
		mustDo(t, job.Run(ctx))
		if left := j.stillQueued("lp-3", "lp-4"); len(left) != 2 {
			t.Fatalf("expected lp-3 and lp-4 left queued while the lines of the rest are not here, asked %v", j.asked)
		}
		for _, line := range late {
			mustDo(t, history.AppendBatch(ctx, line))
		}
	}
	j.queued("lampas", "lp-10", 600)
	mustDo(t, job.Run(ctx))
	if left := j.stillQueued("lp-3", "lp-4", "lp-10"); len(left) != 0 {
		t.Fatalf("expected lp-3 and lp-4 landed with the queue once the line arrived, still queued: %v (asked %v)", left, j.asked)
	}
}

// mw-gq6.2180: a clean part that left no line was not waited for when a sibling
// part of the same landing left one, since a line naming any held story ended
// the wait.

// aQuietPart is a follower on lampas with lp-1 to lp-4 of batch 1078, held red,
// queued with lp-5 and lp-6. The first half runs clean on another host, takes
// lp-1 and not lp-2, and leaves no line here; the second ends as sibling says.
// A landing of the rest of the queue leaves its own green line. Its first two
// passes have been run.
type aQuietPart struct {
	j       *aLandingJob
	history *apptest.FakeBatchMetrics
	job     application.SpringJob
}

// aSibling is how the other half ends: with what line its landing leaves in the
// history, if any, and with what error.
type aSibling struct {
	line func(at time.Time, ids []string) application.BatchMetric
	err  error
}

var aCleanSibling = aSibling{line: greenLine}

func greenLine(at time.Time, ids []string) application.BatchMetric {
	line := heldBatch(at, 1080, ids...)
	line.Outcome, line.Red = application.BatchGreen, false
	return line
}

func newAQuietPart(t *testing.T, sibling aSibling) aQuietPart {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-3", "lp-4", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2", "lp-3", "lp-4")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		switch {
		case len(scope.Only) == 0:
			taken := j.stillQueued("lp-5", "lp-6")
			j.landScopedOf(ctx, scope)
			if len(taken) > 0 {
				mustDo(t, history.AppendBatch(ctx, greenLine(j.now, taken)))
			}
			return nil
		case containsString(scope.Only, "lp-1"):
			j.landScopedOf(ctx, scope, "lp-2")
			return nil
		}
		j.landScopedOf(ctx, scope, stillHeld(sibling.err, scope.Only)...)
		if sibling.line != nil {
			mustDo(t, history.AppendBatch(ctx, sibling.line(j.now, scope.Only)))
		}
		return sibling.err
	}
	q := aQuietPart{j: j, history: history, job: landings.Job()}
	if err := q.job.Run(ctx); (err == nil) != (sibling.err == nil) {
		t.Fatalf("expected the pass to end as the second half did (%v), got %v", sibling.err, err)
	}
	mustDo(t, q.job.Run(ctx)) // the next pass, at once
	return q
}

// stillHeld is what a part that ended with err leaves queued: all of it, when it
// failed, and nothing of a clean one.
func stillHeld(err error, ids []string) []string {
	if err != nil {
		return ids
	}
	return nil
}

func (q aQuietPart) rests(t *testing.T) {
	t.Helper()
	if left := q.j.stillQueued("lp-2"); len(left) != 1 {
		t.Fatalf("expected lp-2 left queued while its part's line is not here, asked %v", q.j.asked)
	}
}

func TestACleanPartWithNoLineIsWaitedForThoughItsSiblingLeftOne(t *testing.T) {
	for name, sibling := range map[string]aSibling{
		"the sibling clean":                    aCleanSibling,
		"the sibling held, its line here":      {line: redLine, err: errors.New("held: the rig's tests on the batch failed")},
		"the sibling held, its line not here":  {err: errors.New("held: the rig's tests on the batch failed")},
		"the sibling's host lost as it landed": {err: application.ErrHostLost},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			q := newAQuietPart(t, sibling)
			q.rests(t)
			if left := q.j.stillQueued("lp-5", "lp-6"); len(left) != 0 {
				t.Fatalf("expected the rest landed meanwhile, still queued: %v (asked %v)", left, q.j.asked)
			}
			// The sibling failed with no line: its own, arriving, is not the
			// quiet part's.
			if sibling.err != nil && sibling.line == nil {
				mustDo(t, q.history.AppendBatch(ctx, heldLine(q.j.now, []string{"lp-3", "lp-4"})))
				mustDo(t, q.job.Run(ctx))
				q.rests(t)
			}
			mustDo(t, q.history.AppendBatch(ctx, greenLine(q.j.now, []string{"lp-1"})))
			q.j.queued("lampas", "lp-7", 600) // two queued are a batch due
			mustDo(t, q.job.Run(ctx))
			// A landing that failed rests its held stories for batch_every,
			// line or no line (mw-gq6.2159).
			if sibling.err != nil && sibling.line != nil {
				q.rests(t)
				return
			}
			if left := q.j.stillQueued("lp-2"); len(left) != 0 {
				t.Fatalf("expected lp-2 begun again once its part's line arrived, asked %v", q.j.asked)
			}
		})
	}
}

func TestTheWaitForACleanPartsLineEndsAtBatchEvery(t *testing.T) {
	ctx := context.Background()
	q := newAQuietPart(t, aCleanSibling)
	q.j.now = q.j.now.Add(domain.DefaultBatchEvery - time.Minute)
	mustDo(t, q.job.Run(ctx))
	q.rests(t)
	q.j.now = q.j.now.Add(2 * time.Minute)
	q.j.queued("lampas", "lp-7", 600) // two queued are a batch due
	mustDo(t, q.job.Run(ctx))
	if left := q.j.stillQueued("lp-2"); len(left) != 0 {
		t.Fatalf("expected lp-2 begun again after batch_every, asked %v", q.j.asked)
	}
}

// mw-gq6.2263: a landing of the rest that left no line was not waited for while
// the wait for another landing's was kept, there being one wait per rig.

// newARestWithNoLine is a follower on lampas with lp-1 to lp-4 of batch 1078, held
// red, queued with lp-5 and lp-6. Both halves run clean on another host, taking
// lp-1, lp-3 and lp-4; the rest then lands, taking all of its own but those of
// kept. Neither leaves a line here. A later landing of the rest leaves its own.
// Its first two passes have been run.
func newARestWithNoLine(t *testing.T, kept ...string) aQuietPart {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-3", "lp-4", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2", "lp-3", "lp-4")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	rests := 0
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		if len(scope.Only) > 0 {
			j.landScopedOf(ctx, scope, "lp-2")
			return nil
		}
		if rests++; rests == 1 {
			j.landScopedOf(ctx, scope, kept...)
			return nil
		}
		taken := j.stillQueued("lp-7", "lp-8")
		j.landScopedOf(ctx, scope)
		if len(taken) > 0 {
			mustDo(t, history.AppendBatch(ctx, greenLine(j.now, taken)))
		}
		return nil
	}
	q := aQuietPart{j: j, history: history, job: landings.Job()}
	mustDo(t, q.job.Run(ctx)) // lands the held batch in parts
	mustDo(t, q.job.Run(ctx)) // lands the rest
	return q
}

// thePartsLinesArrive brings the lines of both halves. The second's, of two
// stories, leaves no batch held red together: only the wait rests lp-2.
func (q aQuietPart) thePartsLinesArrive(t *testing.T) {
	t.Helper()
	for _, ids := range [][]string{{"lp-1"}, {"lp-3", "lp-4"}} {
		mustDo(t, q.history.AppendBatch(context.Background(), greenLine(q.j.now, ids)))
	}
}

func TestTheRestsMissingLineIsWaitedForBesideAnEarlierWait(t *testing.T) {
	for name, ends := range map[string]func(t *testing.T, q aQuietPart){
		"until its line arrives": func(t *testing.T, q aQuietPart) {
			mustDo(t, q.history.AppendBatch(context.Background(), greenLine(q.j.now, []string{"lp-5", "lp-6"})))
		},
		"or batch_every": func(_ *testing.T, q aQuietPart) {
			q.j.now = q.j.now.Add(domain.DefaultBatchEvery + time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			q := newARestWithNoLine(t)
			q.thePartsLinesArrive(t)
			q.j.queued("lampas", "lp-7", 600) // two queued are a batch due
			q.j.queued("lampas", "lp-8", 600)
			mustDo(t, q.job.Run(ctx))
			q.rests(t)
			if left := q.j.stillQueued("lp-7", "lp-8"); len(left) != 0 {
				t.Fatalf("expected the rest landed meanwhile, still queued: %v (asked %v)", left, q.j.asked)
			}
			ends(t, q)
			q.j.queued("lampas", "lp-9", 600)
			mustDo(t, q.job.Run(ctx))
			if left := q.j.stillQueued("lp-2"); len(left) != 0 {
				t.Fatalf("expected lp-2 begun again once the wait was over, asked %v", q.j.asked)
			}
		})
	}
}

// A landing of the rest that took nothing has no line to come.
func TestARestThatTookNothingIsNotWaitedForBesideAnEarlierWait(t *testing.T) {
	q := newARestWithNoLine(t, "lp-5", "lp-6")
	q.thePartsLinesArrive(t)
	q.j.queued("lampas", "lp-7", 600)
	q.j.queued("lampas", "lp-8", 600)
	mustDo(t, q.job.Run(context.Background()))
	if left := q.j.stillQueued("lp-2"); len(left) != 0 {
		t.Fatalf("expected lp-2 begun again once its parts' lines arrived, asked %v", q.j.asked)
	}
}

// mw-gq6.2290: the one record of which held stories rest lost a failed part's
// stories while a wait was kept, waited for a clean landing that took nothing,
// and replaced a rig's first parts rest with its second.

// anAwaitedRest is a follower on lampas with lp-1 to lp-4 of batch 1078, held red,
// queued with lp-5 and lp-6. Both halves fail and leave a line that leaves no batch
// held red together; ten minutes on, the rest lands and leaves none. asked is the
// landings asked for by then.
func anAwaitedRest(t *testing.T) (aQuietPart, int) {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-3", "lp-4", "lp-5", "lp-6"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2", "lp-3", "lp-4")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		if len(scope.Only) == 0 {
			j.landScopedOf(ctx, scope)
			return nil
		}
		j.asked = append(j.asked, "only="+strings.Join(scope.Only, ",")+" without=")
		mustDo(t, history.AppendBatch(ctx, heldLine(j.now, scope.Only)))
		return errors.New("held: the rig's tests on the batch failed")
	}
	q := aQuietPart{j: j, history: history, job: landings.Job()}
	if err := q.job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail with the held parts")
	}
	j.now = j.now.Add(10 * time.Minute)
	mustDo(t, q.job.Run(ctx)) // lands the rest
	if left := j.stillQueued("lp-5", "lp-6"); len(left) != 0 {
		t.Fatalf("expected the rest landed, still queued: %v (asked %v)", left, j.asked)
	}
	return q, len(j.asked)
}

func TestAFailedPartsStoriesRestWhileTheRestsLineIsAwaited(t *testing.T) {
	ctx := context.Background()
	t.Run("until batch_every is over", func(t *testing.T) {
		q, asked := anAwaitedRest(t)
		mustDo(t, q.job.Run(ctx))
		q.j.now = q.j.now.Add(domain.DefaultBatchEvery - 11*time.Minute)
		mustDo(t, q.job.Run(ctx))
		if len(q.j.asked) != asked {
			t.Fatalf("expected the failed stories left be before batch_every, got %v", q.j.asked)
		}
		q.j.now = q.j.now.Add(2 * time.Minute) // the rest's wait has 9 minutes to go
		mustDo(t, q.job.Run(ctx))
		if left := q.j.stillQueued("lp-1", "lp-2", "lp-3", "lp-4"); len(left) != 0 {
			t.Fatalf("expected the failed stories begun again after batch_every, still queued: %v (asked %v)", left, q.j.asked)
		}
	})
	t.Run("or another batch is held red together", func(t *testing.T) {
		q, _ := anAwaitedRest(t)
		mustDo(t, q.history.AppendBatch(ctx, heldBatch(q.j.now, 1090, "lp-1", "lp-2")))
		mustDo(t, q.job.Run(ctx))
		if left := q.j.stillQueued("lp-1", "lp-2"); len(left) != 2 {
			t.Fatalf("expected the new batch's stories left be while the line is not here, asked %v", q.j.asked)
		}
		if left := q.j.stillQueued("lp-3", "lp-4"); len(left) != 0 {
			t.Fatalf("expected the old rest ended by the new batch, still queued: %v (asked %v)", left, q.j.asked)
		}
	})
}

func TestARestThatTookNothingIsNotWaitedForAlone(t *testing.T) {
	ctx := context.Background()
	t.Run("a landing of the rest", func(t *testing.T) {
		j := newLandingJob(t)
		j.rule("lampas", domain.LandingBatch)
		j.queued("lampas", "lp-5", 600)
		j.queued("lampas", "lp-6", 600)
		history := &apptest.FakeBatchMetrics{}
		landings := j.landingsOn(j.tracker)
		landings.History = history
		landings.Land = func(ctx context.Context, _ string, _ bool) error {
			j.landScopedOf(ctx, application.LandScope{}, "lp-5", "lp-6")
			return nil
		}
		landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
			j.landScopedOf(ctx, scope, "lp-5", "lp-6")
			return nil
		}
		job := landings.Job()
		mustDo(t, job.Run(ctx))

		// Another host's batch of two stories queued since is held red.
		j.queued("lampas", "lp-1", 600)
		j.queued("lampas", "lp-2", 600)
		mustDo(t, history.AppendBatch(ctx, heldBatch(j.now, 1078, "lp-1", "lp-2")))
		mustDo(t, job.Run(ctx))
		if left := j.stillQueued("lp-1", "lp-2"); len(left) != 0 {
			t.Fatalf("expected the held batch landed in parts at once, still queued: %v (asked %v)", left, j.asked)
		}
	})
	t.Run("a landing in parts", func(t *testing.T) {
		j := newLandingJob(t)
		j.rule("lampas", domain.LandingBatch)
		for _, id := range []string{"lp-1", "lp-2", "lp-5", "lp-6"} {
			j.queued("lampas", id, 600)
		}
		history := &apptest.FakeBatchMetrics{}
		mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2")))
		landings := j.landingsOn(j.tracker)
		landings.History = history
		landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
			if len(scope.Only) > 0 {
				j.landScopedOf(ctx, scope, "lp-1", "lp-2")
				return nil
			}
			j.landScopedOf(ctx, scope)
			mustDo(t, history.AppendBatch(ctx, greenLine(j.now, []string{"lp-5", "lp-6"})))
			return nil
		}
		job := landings.Job()
		mustDo(t, job.Run(ctx)) // the parts take nothing
		mustDo(t, job.Run(ctx)) // lands the rest, and no batch is held red together
		asked := len(j.asked)
		mustDo(t, job.Run(ctx))
		if len(j.asked) == asked {
			t.Fatalf("expected lp-1 and lp-2 begun again, no line being to come, got %v", j.asked)
		}
	})
}

// aSecondRest is how the landing of lp-2's part ends, after lp-1's has failed: with
// what line, if any, and with what error. lp-2 is queued ten minutes later, so
// its rest begins that much later than lp-1's.
type aSecondRest struct {
	line func(at time.Time, ids []string) application.BatchMetric
	err  error
}

func newASecondRest(t *testing.T, second aSecondRest) aQuietPart {
	t.Helper()
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	j.queued("lampas", "lp-1", 600)
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2")))
	landings := j.landingsOn(j.tracker)
	landings.History = history
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		j.asked = append(j.asked, "only="+strings.Join(scope.Only, ",")+" without=")
		line, err := heldLine, errors.New("held: the rig's tests on the batch failed")
		if containsString(scope.Only, "lp-2") {
			line, err = second.line, second.err
		}
		if line != nil {
			mustDo(t, history.AppendBatch(ctx, line(j.now, scope.Only)))
		}
		return err
	}
	q := aQuietPart{j: j, history: history, job: landings.Job()}
	if err := q.job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail with lp-1's part")
	}
	j.now = j.now.Add(10 * time.Minute)
	j.queued("lampas", "lp-2", 600)
	if err := q.job.Run(ctx); (err == nil) != (second.err == nil) {
		t.Fatalf("expected the pass to end as lp-2's part did (%v), got %v", second.err, err)
	}
	if want := []string{"only=lp-1 without=", "only=lp-2 without="}; !reflect.DeepEqual(j.asked, want) {
		t.Fatalf("expected lp-1 then lp-2 asked for, got %v", j.asked)
	}
	return q
}

// runAsks runs a pass and fails unless it asks for just want, or for nothing.
func (q aQuietPart) runAsks(t *testing.T, want ...string) {
	t.Helper()
	asked := len(q.j.asked)
	// A part that fails again fails the pass: what was asked for says enough.
	_ = q.job.Run(context.Background())
	if got := q.j.asked[asked:]; strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("expected the pass to ask for %v, got %v (in all %v)", want, got, q.j.asked)
	}
}

func TestASecondPartsRestKeepsTheFirsts(t *testing.T) {
	for name, second := range map[string]aSecondRest{
		"the second failed":       {line: heldLine, err: errors.New("held: the rig's tests on the batch failed")},
		"the second took nothing": {line: heldLine},
	} {
		t.Run(name, func(t *testing.T) {
			q := newASecondRest(t, second)
			q.runAsks(t)
			// lp-1's rest began ten minutes before lp-2's.
			q.j.now = q.j.now.Add(domain.DefaultBatchEvery - 11*time.Minute)
			q.runAsks(t)
			q.j.now = q.j.now.Add(2 * time.Minute)
			q.runAsks(t, "only=lp-1 without=")
			q.j.now = q.j.now.Add(8 * time.Minute)
			q.runAsks(t)
			q.j.now = q.j.now.Add(2 * time.Minute)
			q.runAsks(t, "only=lp-2 without=")
		})
	}
	t.Run("the second failed with no line", func(t *testing.T) {
		q := newASecondRest(t, aSecondRest{err: errors.New("held: the rig's tests on the batch failed")})
		q.runAsks(t)
		mustDo(t, q.history.AppendBatch(context.Background(), heldLine(q.j.now, []string{"lp-2"})))
		q.runAsks(t, "only=lp-2 without=")
	})
}

// mw-gq6.2318: a half of a failed landing in parts, held red itself, has a batch
// number of its own, which ended the rest of the whole landing: the stories
// outside the half were begun again at once, on the red they just had.

func TestAFailedHalfsOwnLineDoesNotEndTheRest(t *testing.T) {
	ctx := context.Background()
	j := newLandingJob(t)
	j.rule("lampas", domain.LandingBatch)
	for _, id := range []string{"lp-1", "lp-2", "lp-3", "lp-4"} {
		j.queued("lampas", id, 600)
	}
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(ctx, heldBatch(j.now.Add(-time.Hour), 1078, "lp-1", "lp-2", "lp-3", "lp-4")))
	failing := true
	landings := j.landingsOn(j.tracker)
	landings.History = history
	// The first half is held with no red of its own, the second held red as batch
	// 1079, and lp-3 of it fails alone. After that every part lands.
	landings.LandScoped = func(ctx context.Context, _ string, scope application.LandScope) error {
		if !failing {
			j.landScopedOf(ctx, scope)
			mustDo(t, history.AppendBatch(ctx, application.BatchMetric{Kind: application.BatchKind, At: j.now, Rig: "lampas",
				Batch: 1080, Stories: len(scope.Only), IDs: scope.Only, Outcome: application.BatchGreen}))
			return nil
		}
		j.asked = append(j.asked, "only="+strings.Join(scope.Only, ",")+" without=")
		line := heldLine
		if reflect.DeepEqual(scope.Only, []string{"lp-3", "lp-4"}) {
			line = redLine
		}
		mustDo(t, history.AppendBatch(ctx, line(j.now, scope.Only)))
		return errors.New("held: the rig's tests on the batch failed")
	}
	q := aQuietPart{j: j, history: history, job: landings.Job()}
	if err := q.job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail with the held parts")
	}
	if want := []string{"only=lp-1,lp-2 without=", "only=lp-3,lp-4 without=", "only=lp-3 without="}; !reflect.DeepEqual(j.asked, want) {
		t.Fatalf("expected both halves, then lp-3 alone, got %v", j.asked)
	}
	failing = false

	// The half held red is landed in parts at once.
	q.runAsks(t, "only=lp-3 without=", "only=lp-4 without=")
	// The stories outside it rest.
	q.runAsks(t)
	j.now = j.now.Add(domain.DefaultBatchEvery - time.Minute)
	q.runAsks(t)
	if left := j.stillQueued("lp-1", "lp-2"); len(left) != 2 {
		t.Fatalf("expected lp-1 and lp-2 left queued before batch_every, still queued: %v (asked %v)", left, j.asked)
	}
	j.now = j.now.Add(2 * time.Minute)
	mustDo(t, q.job.Run(ctx))
	if left := j.stillQueued("lp-1", "lp-2"); len(left) != 0 {
		t.Fatalf("expected lp-1 and lp-2 begun again after batch_every, still queued: %v (asked %v)", left, j.asked)
	}
}

func TestABatchNamingAStoryTheRestDoesNotStillEndsTheRest(t *testing.T) {
	ctx := context.Background()
	f := newAFailedPart(t, heldLine) // lp-1 and lp-2 of batch 1078 rest
	// A new batch of the queue, with lp-2 and a story the rest does not name.
	mustDo(t, f.history.AppendBatch(ctx, heldBatch(f.j.now, 1081, "lp-2", "lp-9")))
	_ = f.job.Run(ctx) // lp-2 in parts, which fails again
	mustDo(t, f.job.Run(ctx))
	if left := f.j.stillQueued("lp-1", "lp-5", "lp-6"); len(left) != 0 {
		t.Fatalf("expected lp-1 begun again at once with the rest of the queue, still queued: %v (asked %v)", left, f.j.asked)
	}
}
