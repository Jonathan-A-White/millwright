package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// blockersNow is what the fake tracker says a bead waits on, closed beads
// included.
func blockersNow(t *testing.T, tracker *apptest.FakeTracker, id string) []string {
	t.Helper()
	graph, err := tracker.BeadGraph(context.Background())
	mustDo(t, err)
	var waits []string
	for _, b := range graph {
		if b.ID != id {
			continue
		}
		for _, e := range b.Edges {
			if e.Kind == "blocks" {
				waits = append(waits, e.To)
			}
		}
	}
	slices.Sort(waits)
	return waits
}

func iceRewiring(tracker *apptest.FakeTracker) application.Ice {
	return application.Ice{Tracker: tracker, Notes: tracker, Graph: tracker, Wires: tracker, Now: func() time.Time { return iceNow }}
}

// chainFixture: mw-c.1 waits on the open mw-c.0, mw-c.2 and mw-c.3 wait on
// mw-c.1, mw-c.4 is closed and waits on mw-c.1, and mw-c.5 waits on mw-c.1 and
// also on the closed mw-c.6, which itself waited on mw-c.1.
func chainFixture() *apptest.FakeTracker {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-c", domain.Path{})
	for _, id := range []string{"mw-c.0", "mw-c.1", "mw-c.2", "mw-c.3", "mw-c.4", "mw-c.5", "mw-c.6"} {
		tracker.AddStory("mw-c", domain.Story{ID: id, Title: "Story " + id})
	}
	tracker.Needs("mw-c.1", "mw-c.0")
	tracker.Needs("mw-c.2", "mw-c.1")
	tracker.Needs("mw-c.3", "mw-c.1")
	tracker.Needs("mw-c.4", "mw-c.1")
	tracker.Needs("mw-c.5", "mw-c.1", "mw-c.6")
	tracker.Needs("mw-c.6", "mw-c.1")
	_ = tracker.SetStatus("mw-c.4", apptest.StatusClosed)
	_ = tracker.SetStatus("mw-c.6", apptest.StatusClosed)
	return tracker
}

func TestIcingABeadMovesItBehindTheLiveBeadsThatWaitedOnIt(t *testing.T) {
	tracker := chainFixture()
	report, err := iceRewiring(tracker).Do(context.Background(), "mw-c.1", "not yet")
	if err != nil {
		t.Fatalf("icing: %v", err)
	}

	// A live dependent drops the iced bead, takes its open blocker, and the
	// iced bead waits on it.
	for _, x := range []string{"mw-c.2", "mw-c.3"} {
		if got := blockersNow(t, tracker, x); !slices.Equal(got, []string{"mw-c.0"}) {
			t.Errorf("%s waits on %v, want only mw-c.0 (it dropped the iced bead and took its open blocker)", x, got)
		}
	}
	// The iced bead keeps no open blocker of its own but waits on the live ones.
	if got := blockersNow(t, tracker, "mw-c.1"); !slices.Contains(got, "mw-c.2") || !slices.Contains(got, "mw-c.3") {
		t.Errorf("mw-c.1 waits on %v, want it behind mw-c.2 and mw-c.3", got)
	}
	// A closed dependent is left alone.
	if got := blockersNow(t, tracker, "mw-c.4"); !slices.Equal(got, []string{"mw-c.1"}) {
		t.Errorf("closed mw-c.4 waits on %v, want it untouched", got)
	}
	// mw-c.5 reaches the iced bead through a closed bead, so the iced bead
	// cannot wait on it: it is freed and the report says so.
	if got := blockersNow(t, tracker, "mw-c.5"); !slices.Equal(got, []string{"mw-c.0", "mw-c.6"}) {
		t.Errorf("mw-c.5 waits on %v, want mw-c.0 and mw-c.6", got)
	}
	if slices.Contains(blockersNow(t, tracker, "mw-c.1"), "mw-c.5") {
		t.Error("the iced bead waits on mw-c.5, which would be a cycle through the closed mw-c.6")
	}

	said := report.String()
	for _, want := range []string{"mw-c.2", "mw-c.3", "mw-c.5", "closed", "mw-c.0"} {
		if !strings.Contains(said, want) {
			t.Errorf("the report %q does not say %q", said, want)
		}
	}
	// The icing itself is as before.
	d, err := tracker.ShowStory(context.Background(), "mw-c.1")
	mustDo(t, err)
	if !slices.Contains(d.Labels, application.LabelIcebox) {
		t.Errorf("mw-c.1 labels = %v, want icebox", d.Labels)
	}
}

func TestIcingABeadNothingWaitsOnRewiresNothing(t *testing.T) {
	tracker := chainFixture()
	report, err := iceRewiring(tracker).Do(context.Background(), "mw-c.2", "later")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Moves) != 0 || report.String() != "" {
		t.Errorf("report = %+v %q, want nothing moved", report.Moves, report.String())
	}
}

func TestIcingWithoutAGraphOnlyIcesAsBefore(t *testing.T) {
	tracker := chainFixture()
	if err := ice(t, tracker, "mw-c.1", "later"); err != nil {
		t.Fatal(err)
	}
	if got := blockersNow(t, tracker, "mw-c.2"); !slices.Equal(got, []string{"mw-c.1"}) {
		t.Errorf("mw-c.2 waits on %v, want it untouched", got)
	}
}

// An iced bead that still heads a chain (iced by hand, or before the rewire
// existed) is moved behind its live dependents by icing it again.
func TestIcingAnAlreadyIcedBeadMovesItBehindTheLiveBeadsThatWaitOnIt(t *testing.T) {
	tracker := chainFixture()
	// Iced the old way: no rewire.
	if err := ice(t, tracker, "mw-c.1", "not yet"); err != nil {
		t.Fatal(err)
	}
	if got := blockersNow(t, tracker, "mw-c.2"); !slices.Equal(got, []string{"mw-c.1"}) {
		t.Fatalf("setup: mw-c.2 waits on %v, want the iced mw-c.1", got)
	}

	report, err := iceRewiring(tracker).Do(context.Background(), "mw-c.1", "")
	if err != nil {
		t.Fatalf("icing an iced bead: %v", err)
	}
	for _, x := range []string{"mw-c.2", "mw-c.3"} {
		if got := blockersNow(t, tracker, x); !slices.Equal(got, []string{"mw-c.0"}) {
			t.Errorf("%s waits on %v, want only mw-c.0", x, got)
		}
	}
	if got := blockersNow(t, tracker, "mw-c.1"); !slices.Contains(got, "mw-c.2") || !slices.Contains(got, "mw-c.3") {
		t.Errorf("mw-c.1 waits on %v, want it behind mw-c.2 and mw-c.3", got)
	}
	if !report.Already || report.Iced != "mw-c.1" || len(report.Moves) != 3 {
		t.Errorf("report = %+v, want Already, Iced mw-c.1 and three moves", report)
	}
	// The rerun writes no second label, priority or comment.
	if got := tracker.Comments("mw-c.1"); len(got) != 1 {
		t.Errorf("comments = %q, want only the first icing's", got)
	}
}

func TestIcingAnIcedBeadASecondTimeChangesNothingAndSaysSo(t *testing.T) {
	tracker := chainFixture()
	mustDo2 := func() application.IceRewire {
		report, err := iceRewiring(tracker).Do(context.Background(), "mw-c.1", "not yet")
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	mustDo2() // iced and rewired
	before := map[string][]string{}
	for _, id := range []string{"mw-c.0", "mw-c.1", "mw-c.2", "mw-c.3", "mw-c.5"} {
		before[id] = blockersNow(t, tracker, id)
	}
	comments := len(tracker.Comments("mw-c.1"))

	report := mustDo2()
	if len(report.Moves) != 0 || !report.Already {
		t.Errorf("report = %+v, want Already and no moves", report)
	}
	said := report.String()
	if !strings.Contains(said, "already iced") || !strings.Contains(strings.ToLower(said), "nothing") {
		t.Errorf("the report %q does not say it was already iced and nothing moved", said)
	}
	for id, was := range before {
		if got := blockersNow(t, tracker, id); !slices.Equal(got, was) {
			t.Errorf("%s waited on %v and now waits on %v", id, was, got)
		}
	}
	if got := len(tracker.Comments("mw-c.1")); got != comments {
		t.Errorf("the second run wrote %d comments", got-comments)
	}
}

func TestIcingABeadNotYetIcedStillNeedsAReason(t *testing.T) {
	tracker := chainFixture()
	if _, err := iceRewiring(tracker).Do(context.Background(), "mw-c.2", " "); err == nil {
		t.Error("expected a bead not yet iced to need a reason")
	}
}

// onceTimedOutWires is a tracker whose AddBlocker fails its first tries with a
// passing fault, as bd's does when the cycle check's read times out, and then
// works (mw-gq6.1862).
type onceTimedOutWires struct {
	*apptest.FakeTracker
	failures int
	tries    int
}

func (s *onceTimedOutWires) AddBlocker(ctx context.Context, blocked, blocker string) error {
	s.tries++
	if s.tries <= s.failures {
		return errors.New("invalid dependency: failed to check for dependency cycle: read tcp 10.0.0.2:3307: i/o timeout")
	}
	return s.FakeTracker.AddBlocker(ctx, blocked, blocker)
}

func TestIceRewireRetriesPassingFault(t *testing.T) {
	tracker := &onceTimedOutWires{FakeTracker: chainFixture(), failures: 1}
	var pauses int
	ice := application.Ice{Tracker: tracker, Notes: tracker, Graph: tracker, Wires: tracker, Now: func() time.Time { return iceNow },
		Pause: func(context.Context, time.Duration) error { pauses++; return nil }}

	if _, err := ice.Do(context.Background(), "mw-c.1", "not yet"); err != nil {
		t.Fatalf("expected the rewiring to complete after a retry, got %v", err)
	}
	if pauses != 1 {
		t.Errorf("expected one pause before the retry, got %d", pauses)
	}
	for _, x := range []string{"mw-c.2", "mw-c.3"} {
		if got := blockersNow(t, tracker.FakeTracker, x); !slices.Equal(got, []string{"mw-c.0"}) {
			t.Errorf("%s waits on %v, want only mw-c.0", x, got)
		}
	}
	if got := blockersNow(t, tracker.FakeTracker, "mw-c.1"); !slices.Contains(got, "mw-c.2") || !slices.Contains(got, "mw-c.3") {
		t.Errorf("mw-c.1 waits on %v, want it behind mw-c.2 and mw-c.3", got)
	}
}

func TestIceRewireStillStopsOnAPassingFaultThatNeverClears(t *testing.T) {
	tracker := &onceTimedOutWires{FakeTracker: chainFixture(), failures: 1 << 30}
	ice := application.Ice{Tracker: tracker, Notes: tracker, Graph: tracker, Wires: tracker, Now: func() time.Time { return iceNow },
		Pause: func(context.Context, time.Duration) error { return nil }}

	_, err := ice.Do(context.Background(), "mw-c.1", "not yet")
	if err == nil || !strings.Contains(err.Error(), "making mw-c.2 wait on mw-c.0") || !strings.Contains(err.Error(), "i/o timeout") {
		t.Fatalf("expected the rewiring to stop naming the timeout, got %v", err)
	}
	if tracker.tries != application.WaitTries {
		t.Errorf("expected %d tries, got %d", application.WaitTries, tracker.tries)
	}
}
