package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1959: mw status read a rig left queued on purpose (its last batch held
// on a host gap, or on main's red) as QUEUED TOO LONG "with no batch running",
// naming nothing it waits on. It says what the rig waits on instead.

const heldWaitBug = "mw-gq6.9001"

// aQueuedStoryOnMillwright is a story of the rig millwright queued for batch
// landing a day ago, and the status of the host that holds it.
type aQueuedStoryOnMillwright struct {
	tracker *apptest.FakeTracker
	history *apptest.FakeBatchMetrics
	head    string
}

func newAQueuedStoryOnMillwright(t *testing.T) *aQueuedStoryOnMillwright {
	t.Helper()
	q := &aQueuedStoryOnMillwright{tracker: aTrackerPathedToVPS(t), history: &apptest.FakeBatchMetrics{}, head: "abc123def456"}
	storyOn(t, q.tracker, "mw-gq6.60", "A queued story", "vps")
	claim(t, q.tracker, "mw-gq6.60", 24*time.Hour)
	ctx := context.Background()
	mustDo(t, q.tracker.SetStoryState(ctx, "mw-gq6.60", application.RunState, application.RunQueued, "queued by the test"))
	mustDo(t, q.tracker.SetStoryMetadata(ctx, "mw-gq6.60", map[string]string{
		application.QueuedAtField: statusNow.Add(-24 * time.Hour).UTC().Format(time.RFC3339)}))
	q.tracker.AddStory("mw-gq6", domain.Story{ID: heldWaitBug, Title: "[bug] main is red"})
	return q
}

// hold is the line the rig's last batch left, held at head.
func (q *aQueuedStoryOnMillwright) hold(gap bool, ids ...string) {
	line := application.BatchMetric{Kind: application.BatchKind, At: statusNow.Add(-3 * time.Hour), Rig: "millwright", Host: "laptop",
		Batch: 7, Stories: len(ids), IDs: ids, Outcome: application.BatchHeld, Red: true,
		MainRed: true, MainHead: "abc123def456", MainBranch: "main", MainBug: heldWaitBug}
	line.HostGap = gap
	if gap {
		line.GapBug = heldWaitBug
	}
	_ = q.history.AppendBatch(context.Background(), line)
}

func (q *aQueuedStoryOnMillwright) printed(t *testing.T) string {
	t.Helper()
	report, err := application.Status{
		Tracker:     q.tracker,
		Notes:       q.tracker,
		Batches:     q.history,
		MainHead:    func(context.Context, string, string) (string, error) { return q.head, nil },
		Host:        "vps",
		Seat:        "builder",
		HostSilence: 2 * time.Hour,
		Now:         func() time.Time { return statusNow },
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	return strings.Join(strings.Fields(report.String()), " ")
}

func TestStatusSaysWhatAHeldRigWaitsOn(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(true, "mw-gq6.60", "mw-gq6.61")
	printed := q.printed(t)
	if strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected a rig held on a host gap not to be called queued too long, got:\n%s", printed)
	}
	if !strings.Contains(printed, "host's gap") || !strings.Contains(printed, heldWaitBug) {
		t.Fatalf("expected the wait to name the host gap and %s, got:\n%s", heldWaitBug, printed)
	}
}

// With the bug closed the rig is landed at the next pass: a day queued is long.
func TestStatusCallsAHostGapRigQueuedTooLongOnceItsBugIsClosed(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(true, "mw-gq6.60", "mw-gq6.61")
	mustDo(t, q.tracker.CloseStory(context.Background(), heldWaitBug, "levelled"))
	if printed := q.printed(t); !strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected QUEUED TOO LONG once the gap's bug is closed, got:\n%s", printed)
	}
}

func TestStatusSaysAMainRedRigWaitsForMainsHeadToMove(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(false, "mw-gq6.60", "mw-gq6.61")
	printed := q.printed(t)
	if strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected a rig held on main's red not to be called queued too long, got:\n%s", printed)
	}
	if !strings.Contains(printed, "main's red") || !strings.Contains(printed, "abc123d") {
		t.Fatalf("expected the wait to name main's red and the head it waits to leave, got:\n%s", printed)
	}
}

// Once main's head has moved the rig is landed at the next pass: it is late.
func TestStatusCallsAMainRedRigQueuedTooLongOnceMainsHeadMoved(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(false, "mw-gq6.60", "mw-gq6.61")
	q.head = "fedcba654321"
	if printed := q.printed(t); !strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected QUEUED TOO LONG once main's head moved, got:\n%s", printed)
	}
}

// The carrier of main's red, queued, is landed alone at once: it does not wait.
func TestStatusCallsTheCarrierOfMainsRedQueuedTooLongNotWaiting(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(false, "mw-gq6.60", heldWaitBug)
	storyOn(t, q.tracker, heldWaitBug, "[bug] main is red", "vps")
	claim(t, q.tracker, heldWaitBug, 24*time.Hour)
	ctx := context.Background()
	mustDo(t, q.tracker.SetStoryState(ctx, heldWaitBug, application.RunState, application.RunQueued, "queued by the test"))
	mustDo(t, q.tracker.SetStoryMetadata(ctx, heldWaitBug, map[string]string{
		application.QueuedAtField: statusNow.Add(-24 * time.Hour).UTC().Format(time.RFC3339)}))
	if printed := q.printed(t); !strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected the queued carrier of main's red not to be excused, got:\n%s", printed)
	}
}

// mw-gq6.2035: a queued story that a story of the rig is held on by its mainred
// state is landed at once, so the rig does not wait for main's head to move.
func TestStatusCallsAQueuedStoryAHeldStoryWaitsOnQueuedTooLongNotWaiting(t *testing.T) {
	q := newAQueuedStoryOnMillwright(t)
	q.hold(false, "mw-gq6.61", "mw-gq6.62")
	storyOn(t, q.tracker, "mw-gq6.63", "A story held on main's red", "vps")
	mustDo(t, q.tracker.SetStoryState(context.Background(), "mw-gq6.63", application.MainRedState, "mw-gq6.60", "main is red"))
	if printed := q.printed(t); !strings.Contains(printed, "QUEUED TOO LONG") {
		t.Fatalf("expected the carrier named by mainred not to be excused, got:\n%s", printed)
	}
}
