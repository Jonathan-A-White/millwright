package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// landingsAlive is an application.LandingsInFlight that names the rigs it was
// given, or fails.
type landingsAlive struct {
	rigs []string
	err  error
}

func (l landingsAlive) Pending(context.Context) ([]string, error) { return l.rigs, l.err }

func statusWithBatchDirs(t *testing.T, dirs *apptest.FakeBatchRefs, landings application.LandingsInFlight) application.StatusReport {
	t.Helper()
	return statusOfBatchDirs(t, apptest.NewFakeTracker(), dirs, landings)
}

func statusOfBatchDirs(t *testing.T, tracker *apptest.FakeTracker, dirs *apptest.FakeBatchRefs, landings application.LandingsInFlight) application.StatusReport {
	t.Helper()
	tracker.AddEpic("ep", domain.Path{Rig: "lampas", Branch: "main", Host: "desktop"})
	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "desktop", Seat: "builder",
		Now: func() time.Time { return statusNow }, BatchDirs: dirs, Landings: landings,
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	return report
}

// A batch whose mw land died leaves runs/batch/<rig>/<n>/ with no outcome.txt,
// and mw status names it (mw-gq6.1264).
func TestStatusNamesABatchDirectoryWithNoOutcomeWhoseLandIsNotRunning(t *testing.T) {
	dirs := &apptest.FakeBatchRefs{}
	dirs.Leave("lampas", 7)
	report := statusWithBatchDirs(t, dirs, landingsAlive{})
	if len(report.BatchesNoOutcome) != 1 || report.BatchesNoOutcome[0].Rig != "lampas" || report.BatchesNoOutcome[0].Number != 7 {
		t.Fatalf("expected batch 7 of lampas to be named, got %+v", report.BatchesNoOutcome)
	}
	text := report.String()
	for _, want := range []string{application.BatchNoOutcomeHeading, "runs/batch/lampas/7/", "outcome.txt"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in:\n%s", want, text)
		}
	}
}

// A batch whose mw land is running has no outcome yet, and is no fault.
func TestStatusDoesNotNameABatchWhoseLandIsRunning(t *testing.T) {
	dirs := &apptest.FakeBatchRefs{}
	dirs.Leave("lampas", 7)
	dirs.Leave("millwright", 3)
	report := statusWithBatchDirs(t, dirs, landingsAlive{rigs: []string{"lampas"}})
	if len(report.BatchesNoOutcome) != 1 || report.BatchesNoOutcome[0].Rig != "millwright" {
		t.Fatalf("expected only millwright's batch named, got %+v", report.BatchesNoOutcome)
	}
}

// Whether a land runs could not be read: nothing is said rather than a batch
// that may be landing now.
func TestStatusNamesNoBatchWhenTheLandsCannotBeRead(t *testing.T) {
	dirs := &apptest.FakeBatchRefs{}
	dirs.Leave("lampas", 7)
	report := statusWithBatchDirs(t, dirs, landingsAlive{err: errors.New("no state dir")})
	if len(report.BatchesNoOutcome) != 0 {
		t.Fatalf("expected none, got %+v", report.BatchesNoOutcome)
	}
}

// With no batch directory bare of an outcome the section is not printed.
func TestStatusLeavesTheBatchSectionOutWhenAllHaveAnOutcome(t *testing.T) {
	report := statusWithBatchDirs(t, &apptest.FakeBatchRefs{}, landingsAlive{})
	if strings.Contains(report.String(), application.BatchNoOutcomeHeading) {
		t.Fatalf("expected no section, got:\n%s", report.String())
	}
}

// mw-gq6.2294: a land begun by hand has no landing in the follower's state
// directory, yet mw status said it had died. A live batch claim says it runs, on
// this host or another (mw-gq6.2331); a claim run out leaves the batch named.
func TestStatusDoesNotNameABatchUnderALiveBatchClaim(t *testing.T) {
	for name, c := range map[string]struct {
		host    string
		expires time.Duration
		named   int
	}{
		"this host's, live":       {"desktop", 3 * time.Minute, 0},
		"this host's, run out":    {"desktop", -time.Minute, 1},
		"another host's, live":    {"laptop", 3 * time.Minute, 0},
		"another host's, run out": {"laptop", -time.Minute, 1},
	} {
		t.Run(name, func(t *testing.T) {
			dirs := &apptest.FakeBatchRefs{}
			dirs.Leave("lampas", 7)
			tracker := apptest.NewFakeTracker()
			aBatchClaimOn(t, tracker, "lampas", c.host, statusNow.Add(c.expires))
			report := statusOfBatchDirs(t, tracker, dirs, landingsAlive{})
			if len(report.BatchesNoOutcome) != c.named {
				t.Fatalf("expected %d batches named, got %+v", c.named, report.BatchesNoOutcome)
			}
		})
	}
}

// A claim that cannot be read says of no landing, so the batch is named.
func TestStatusNamesABatchUnderAClaimThatCannotBeRead(t *testing.T) {
	dirs := &apptest.FakeBatchRefs{}
	dirs.Leave("lampas", 7)
	tracker := apptest.NewFakeTracker()
	mustDo(t, tracker.SetNote(context.Background(), application.BatchClaimKey("lampas"), "no claim at all"))
	report := statusOfBatchDirs(t, tracker, dirs, landingsAlive{})
	if len(report.BatchesNoOutcome) != 1 {
		t.Fatalf("expected the batch named, got %+v", report.BatchesNoOutcome)
	}
}
