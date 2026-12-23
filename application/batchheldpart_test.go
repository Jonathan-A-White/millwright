package application_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2144: a part of a held batch landed on another host writes its batch
// line there, so the drain that waited for it judged it by the home's history
// without that line: a part held red was not split, and the next part was begun
// though the one before it may have been held on main's red or a host's gap.

func TestAPartHeldRedElsewhereIsNotJudgedByAHistoryWithoutItsLine(t *testing.T) {
	ctx := context.Background()
	a, home := aHeldBatchOnABusyHome(t) // batch 600: lp-1..lp-4, suspect lp-3
	history := a.landings.History.(*apptest.FakeBatchMetrics)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.OnLand = nil
	a.elsewhere.LandErr = errors.New("held: the rig's tests on the batch failed")

	if err := a.job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail with the held part")
	}
	want := []string{"cloud14 lampas --only lp-1,lp-2,lp-4"}
	if got := a.elsewhere.Landed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected no other part begun while the history lacks the held part's line, got %v", got)
	}
	mustDo(t, a.job.Run(ctx)) // the next pass, the line still not here
	if got := a.elsewhere.Landed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the held batch left be while the history lacks the line, got %v", got)
	}

	// The line arrives: the part held red is split, at once.
	mustDo(t, history.AppendBatch(ctx, heldBatch(a.now, 601, "lp-1", "lp-2", "lp-4")))
	a.elsewhere.LandErr = nil
	a.elsewhere.OnLand = func(_, _ string, scope application.LandScope) { a.landsThe(scope) }
	mustDo(t, a.job.Run(ctx))
	want = append(want, "cloud14 lampas --only lp-1", "cloud14 lampas --only lp-2,lp-4")
	if got := a.elsewhere.Landed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the part held red landed in parts once its line arrived, got %v", got)
	}
	if len(*home) != 0 {
		t.Fatalf("expected the busy home to land none of them, got %v", *home)
	}
}

// The same of a story landed by itself after its part was held red: the newest
// line the history has is the part's, which is not judged again for it.
func TestAStoryOfARedPartHeldElsewhereStopsTheDrainUntilItsLineArrives(t *testing.T) {
	ctx := context.Background()
	h := newAHeldBatchOfSix(t, "")
	h.red["lp-1,lp-2,lp-3"] = true
	h.landings.LandScoped = func(ctx context.Context, rig string, scope application.LandScope) error {
		if len(scope.Only) == 1 && scope.Only[0] == "lp-1" {
			h.j.asked = append(h.j.asked, rig+" only=lp-1")
			return errors.New("held on another host")
		}
		return h.land(ctx, rig, scope)
	}
	job := h.landings.Job()

	if err := job.Run(ctx); err == nil {
		t.Fatal("expected the pass to fail")
	}
	want := []string{"lampas only=lp-1,lp-2,lp-3", "lampas only=lp-1"}
	if !reflect.DeepEqual(h.j.asked, want) {
		t.Fatalf("expected the drain stopped at the story with no line, got %v", h.j.asked)
	}
	mustDo(t, job.Run(ctx)) // the next pass, the line still not here
	if !reflect.DeepEqual(h.j.asked, want) {
		t.Fatalf("expected the part not judged again before the story's line arrives, got %v", h.j.asked)
	}
}

// A host lost ran nothing, so there is no line to wait for: the next part is
// begun as it was.
func TestAPartWhoseHostWasLostDoesNotStopTheNextPart(t *testing.T) {
	a, _ := aHeldBatchOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.OnLand = nil
	a.elsewhere.LandErr = application.ErrHostLost

	if err := a.job.Run(context.Background()); !errors.Is(err, application.ErrHostLost) {
		t.Fatalf("expected the host lost told, got %v", err)
	}
	want := []string{"cloud14 lampas --only lp-1,lp-2,lp-4", "cloud14 lampas --only lp-3"}
	if got := a.elsewhere.Landed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected both parts tried, got %v", got)
	}
}
