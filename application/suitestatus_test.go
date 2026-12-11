package application_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestSuiteStatusLineSaysWhereEachFailingFilesBugStands(t *testing.T) {
	landed := time.Date(2026, 10, 18, 11, 20, 0, 0, time.UTC)
	status := func(bugs ...application.SuiteBug) application.SuiteStatus {
		return application.SuiteStatus{Rig: "lampas", Kept: true, Day: "2026-10-18", Sha: "3387eb6f8aaaa", Failing: len(bugs), Bugs: bugs}
	}
	cases := []struct {
		name string
		got  application.SuiteStatus
		want string
	}{
		{"open", status(application.SuiteBug{ID: "mw-a"}), "lampas 2026-10-18 3387eb6f8: 1 failing: mw-a"},
		{"fixed", status(application.SuiteBug{ID: "mw-5r3p30.613", Closed: landed}),
			"lampas 2026-10-18 3387eb6f8: 1 failing: fixed by mw-5r3p30.613 (landed 11:20Z), until the next run"},
		{"fixed on a later day", status(application.SuiteBug{ID: "mw-c", Closed: landed.Add(24 * time.Hour)}),
			"lampas 2026-10-18 3387eb6f8: 1 failing: fixed by mw-c (landed 2026-10-19 11:20Z), until the next run"},
		{"unfiled", status(application.SuiteBug{}), "lampas 2026-10-18 3387eb6f8: 1 failing: unfiled"},
		{"one of each", status(application.SuiteBug{ID: "mw-a"}, application.SuiteBug{ID: "mw-c", Closed: landed}, application.SuiteBug{}),
			"lampas 2026-10-18 3387eb6f8: 3 failing: mw-a, fixed by mw-c (landed 11:20Z), unfiled, until the next run"},
		{"epic not read", application.SuiteStatus{Rig: "lampas", Kept: true, Day: "2026-10-18", Sha: "3387eb6f8", Failing: 1},
			"lampas 2026-10-18 3387eb6f8: 1 failing"},
	}
	for _, c := range cases {
		if got := c.got.Line(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSuiteStatusLineSaysAnOldResultOfAnUnmovedMainIsNotLate(t *testing.T) {
	old := application.SuiteStatus{Rig: "lampas", Kept: true, Day: "2026-10-18", Sha: "3387eb6f8aaaa", DaysAgo: 3}
	unchanged, notDue := old, old
	unchanged.MainUnchanged = true
	notDue.NotDue = true
	cases := []struct {
		name string
		got  application.SuiteStatus
		want string
	}{
		{"main moved", old, "lampas 2026-10-18 3387eb6f8: all pass · not run for 3 days"},
		{"main unchanged", unchanged, "lampas 2026-10-18 3387eb6f8: all pass · main unchanged since the last run (3 days)"},
		{"suite_every not passed", notDue, "lampas 2026-10-18 3387eb6f8: all pass"},
	}
	for _, c := range cases {
		if got := c.got.Line(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestSuiteBugsUnderAnEpicTooBigToList: lampas's suite epic mw-fnvjof.17 held
// over 500 children, the tracker refused to list them all, and mw status's
// SUITE line dropped the error and named no bug beside any failing file
// (mw-9igxnek). The line reads the epic's open stories and the suite bugs closed
// since the run began, each a bounded read, and names the open bug, the fixed
// one and the unfiled file, with the tracker read straight or through the
// snapshot mw status takes of it.
func TestSuiteBugsUnderAnEpicTooBigToList(t *testing.T) {
	began := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-suite", domain.Path{Rig: "lampas"})
	bigSuiteEpic(t, tracker, "mw-suite")
	suiteBug := func(id, file, status string, closed time.Time) {
		t.Helper()
		tracker.AddStory("mw-suite", domain.Story{ID: id, Title: fmt.Sprintf("[bug] lampas main: %s fails on main", file)})
		if err := tracker.SetLabels(id, application.LabelBug, application.LabelSuite); err != nil {
			t.Fatal(err)
		}
		if err := tracker.SetStatus(id, status); err != nil {
			t.Fatal(err)
		}
		if !closed.IsZero() {
			if err := tracker.SetClosedAt(id, closed); err != nil {
				t.Fatal(err)
			}
		}
	}
	suiteBug("mw-suite.a", "src/a.test.ts", application.StatusOpen, time.Time{})
	suiteBug("mw-suite.c", "src/c.test.ts", application.StatusClosed, began.Add(9*time.Hour))
	suiteBug("mw-suite.old", "src/d.test.ts", application.StatusClosed, began.Add(-24*time.Hour))
	// A suite bug of the same file under another epic is not this epic's.
	tracker.AddEpic("mw-other", domain.Path{Rig: "lampas"})
	tracker.AddStory("mw-other", domain.Story{ID: "mw-other.1", Title: "[bug] lampas main: src/d.test.ts fails on main"})
	if err := tracker.SetLabels("mw-other.1", application.LabelBug, application.LabelSuite); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStatus("mw-other.1", application.StatusClosed); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetClosedAt("mw-other.1", began.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	result := application.SuiteResult{Rig: "lampas", Sha: "9f3c2ab1d", Started: began.Format(time.RFC3339),
		Failing: []application.SuiteFile{{File: "src/a.test.ts"}, {File: "src/c.test.ts"}, {File: "src/d.test.ts"}}}
	want := []application.SuiteBug{{ID: "mw-suite.a"}, {ID: "mw-suite.c", Closed: began.Add(9 * time.Hour)}, {}}

	for name, read := range map[string]application.WorkTracker{"straight": tracker, "through a snapshot": application.SnapshotRead(tracker)} {
		got := application.Status{Tracker: read}.SuiteBugs(context.Background(), "mw-suite", "2026-12-11", result)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}
