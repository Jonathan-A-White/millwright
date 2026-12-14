package application_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1977: mw status says, for each paced list, how many of its stories are
// held, ready and running, from the one read of the tracker it already makes.

type pacedListsOf []application.PacedList

func (p pacedListsOf) PacedLists(context.Context) ([]application.PacedList, error) { return p, nil }

// aPacedTracker has two stories held, one ready and one running, and a closed
// one that no count names; every one is on the list below.
func aPacedTracker(t *testing.T) (*apptest.FakeTracker, application.PacedList) {
	t.Helper()
	tracker := aTrackerPathedToVPS(t)
	ctx := context.Background()
	for _, id := range []string{"mw-p.1", "mw-p.2", "mw-p.3", "mw-p.4", "mw-p.5"} {
		storyOn(t, tracker, id, "paced "+id, "laptop")
	}
	mustDo(t, tracker.HoldStory(ctx, "mw-p.1"))
	mustDo(t, tracker.HoldStory(ctx, "mw-p.2"))
	mustDo(t, tracker.ClaimAs("mw-p.4", "mw@laptop", statusNow.Add(time.Hour)))
	mustDo(t, tracker.CloseStory(ctx, "mw-p.5", "done"))
	return tracker, application.PacedList{Name: "plans/pace/release-order.txt",
		IDs: []string{"mw-p.1", "mw-p.2", "mw-p.3", "mw-p.4", "mw-p.5", "mw-p.gone"}}
}

func paceStatus(t *testing.T, tracker *apptest.FakeTracker, lists ...application.PacedList) application.StatusReport {
	t.Helper()
	report, err := application.Status{Tracker: tracker, Notes: tracker, Paced: pacedListsOf(lists),
		Host: "laptop", Seat: "builder", HostSilence: 2 * time.Hour,
		Now: func() time.Time { return statusNow }}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	return report
}

func TestStatusPaceLine(t *testing.T) {
	tracker, list := aPacedTracker(t)
	other := application.PacedList{Name: "plans/other/release-order.txt", IDs: []string{"mw-p.3"}}
	printed := paceStatus(t, tracker, list, other).String()
	for _, want := range []string{
		"plans/pace/release-order.txt: 2 held, 1 ready, 1 running",
		"plans/other/release-order.txt: 0 held, 1 ready, 0 running",
	} {
		if !strings.Contains(printed, want) {
			t.Fatalf("expected the pace line %q, got:\n%s", want, printed)
		}
	}
}

func TestStatusPaceLineNone(t *testing.T) {
	tracker, _ := aPacedTracker(t)
	if printed := paceStatus(t, tracker).String(); strings.Contains(printed, "PACE") {
		t.Fatalf("expected no pace line with no paced list, got:\n%s", printed)
	}
	// A list with none of its stories alive is no line either: mw groom names it.
	done := application.PacedList{Name: "plans/done/release-order.txt", IDs: []string{"mw-p.5"}}
	if printed := paceStatus(t, tracker, done).String(); strings.Contains(printed, "PACE") {
		t.Fatalf("expected no pace line for a list with nothing alive, got:\n%s", printed)
	}
}

// The counts come from the read status makes anyway: a paced list asks the
// tracker for nothing more. Status makes its reads concurrently, so their order
// follows goroutine timing: the reads are compared as sorted copies (a multiset),
// failing on a read added or dropped and never on order alone.
func TestStatusPaceLineNoListRead(t *testing.T) {
	without, list := aPacedTracker(t)
	paceStatus(t, without)
	with, _ := aPacedTracker(t)
	paceStatus(t, with, list)
	sorted := func(reads []string) []string {
		reads = append([]string(nil), reads...)
		slices.Sort(reads)
		return reads
	}
	if a, b := sorted(without.Asked()), sorted(with.Asked()); !reflect.DeepEqual(a, b) {
		t.Fatalf("expected a paced list to add no read of the tracker, without: %v\nwith: %v", a, b)
	}
}
