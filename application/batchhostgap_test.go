package application_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1958: lampas batch 961 was held on a HOST GAP (the desktop lacked
// something the home has), recorded as main's own red, so the follower waited for
// main's head to move. A host gap is mended on the host, which never moves main:
// six stories sat queued for over two hours after the bug that carried the gap
// was closed. A gap hold waits on its carrying bug instead.

const gapCarrier = "lp-gap"

// hostGapBatch is the line batch 961 left: held at head, on a host gap, carried
// by the bug gapCarrier.
func hostGapBatch(at time.Time, number int, head string, ids ...string) application.BatchMetric {
	line := mainRedBatch(at, number, head, ids...)
	line.HostGap, line.GapBug = true, gapCarrier
	return line
}

// aHostGapRig is a rig whose last batch was held on a host gap at main's head,
// which does not move.
type aHostGapRig struct {
	j        *aLandingJob
	landings *application.BatchLandings
}

func newAHostGapRig(t *testing.T) *aHostGapRig {
	t.Helper()
	r := &aHostGapRig{j: newLandingJob(t)}
	r.j.rule("lampas", domain.LandingBatch)
	ids := []string{"lp-1", "lp-2", "lp-3", "lp-4", "lp-5", "lp-6"}
	for i, id := range ids {
		r.j.queued("lampas", id, 300-i*10)
	}
	r.j.tracker.AddStory("e-lampas", domain.Story{ID: gapCarrier, Title: "[bug] host gap: desktop: TestX fails"})
	history := &apptest.FakeBatchMetrics{}
	mustDo(t, history.AppendBatch(context.Background(), hostGapBatch(r.j.now.Add(-10*time.Minute), 961, "abc123", ids...)))
	r.landings = r.j.landingsOn(r.j.tracker)
	r.landings.History, r.landings.LandScoped = history, r.j.landScoped
	r.landings.MainHead = func(context.Context, string, string) (string, error) { return "abc123", nil }
	return r
}

func TestARigHeldOnAHostGapWaitsWhileItsCarryingBugIsOpen(t *testing.T) {
	r := newAHostGapRig(t)
	if reason, due := r.landings.Job().Probe(context.Background()); due {
		t.Fatalf("expected no landing while the bug that carries the host gap is open, got %q", reason)
	}
}

func TestARigHeldOnAHostGapIsDueOnceItsCarryingBugClosesWithMainsHeadUnchanged(t *testing.T) {
	r := newAHostGapRig(t)
	mustDo(t, r.j.tracker.CloseStory(context.Background(), gapCarrier, "the desktop's cache was levelled"))
	if _, due := r.landings.Job().Probe(context.Background()); !due {
		t.Fatal("expected the rig to be due once the host gap's bug is closed, though main's head did not move")
	}
	mustDo(t, r.landings.Job().Run(context.Background()))
	if want := []string{"lampas one=false"}; !reflect.DeepEqual(r.j.asked, want) {
		t.Fatalf("expected one whole batch, got %v", r.j.asked)
	}
}

// A bug that cannot be read is no reason to leave the rig unlanded.
func TestARigHeldOnAHostGapIsLandedWhenItsBugCannotBeRead(t *testing.T) {
	r := newAHostGapRig(t)
	history := &apptest.FakeBatchMetrics{}
	line := hostGapBatch(r.j.now.Add(-10*time.Minute), 962, "abc123", "lp-1", "lp-2")
	line.GapBug = "lp-nowhere"
	mustDo(t, history.AppendBatch(context.Background(), line))
	r.landings.History = history
	if _, due := r.landings.Job().Probe(context.Background()); !due {
		t.Fatal("expected the rig to be due when the bug that carries the gap is not found")
	}
}

// A hold on main's own red (no gap) still waits for main's head (mw-gq6.1704).
func TestARigHeldOnMainsOwnRedStillWaitsForMainsHeadWithItsBugClosed(t *testing.T) {
	r := newAMainRedRig(t, "abc123")
	r.j.tracker.AddStory("e-lampas", domain.Story{ID: gapCarrier, Title: "[bug] main is red"})
	mustDo(t, r.j.tracker.CloseStory(context.Background(), gapCarrier, "done"))
	if reason, due := r.landings.Job().Probe(context.Background()); due {
		t.Fatalf("expected no landing while main's head is where the batch was held, got %q", reason)
	}
}

func TestABatchLineRecordsAHostGapAndItsBug(t *testing.T) {
	at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	report := application.BatchReport{Rig: "lampas", Number: 961, Base: "abc123", Target: "main", Tested: true, RedAt: at.Add(-time.Hour),
		Queue: []application.BatchStory{{ID: "lp-1"}, {ID: "lp-2"}}, HeldOnMainRed: true, HostGapBug: gapCarrier}
	m := report.Metric(at)
	if !m.HostGap || m.GapBug != gapCarrier || !m.MainRed || m.MainHead != "abc123" {
		t.Fatalf("expected the line to say a host gap carried by %s at abc123, got %+v", gapCarrier, m)
	}
	if _, ok := application.HeldOnMainRed([]application.BatchMetric{m}); ok {
		t.Fatal("expected a host gap not to be read as main's own red")
	}
	if got, ok := application.HeldRedTogether([]application.BatchMetric{m}); ok {
		t.Fatalf("expected a host gap hold not to be split, got %+v", got)
	}
}
