package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func aWholeCheckOnItsOwn(t *testing.T, checks application.Checks) (func() (application.CheckReport, error), *logRecords) {
	t.Helper()
	w := newWholeCheckBesideTheGateLock(t, checks)
	records := &logRecords{dir: t.TempDir()}
	landing := aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"}
	return func() (application.CheckReport, error) {
		return application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: landing, Checks: checks,
			Slot: w.slots, GateLock: w.gate, Records: records, Logs: records,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
		}.Run(context.Background(), "mw-x.1")
	}, records
}

// A whole check (no --part) of an attempt that fails and is run again in the same
// attempt wrote its log over the first's, so the first failure and the tests it
// failed were lost: the first run's log is kept, with its failing tests, in a
// file of its own that the second run does not touch (mw-gq6.1993, seen by
// mw-gq6.1970).
func TestWholeCheckKeepsFailedLog(t *testing.T) {
	checks := &scriptedChecks{
		passes: []bool{false, true},
		outputs: []string{
			"--- FAIL: TestFlaky (0.01s)\n    flaky_test.go:9: boom\nFAIL\n",
			"ok  \tall passed\n",
		},
	}
	check, records := aWholeCheckOnItsOwn(t, checks)

	if _, err := check(); err == nil {
		t.Fatal("expected the first run to fail")
	}
	if _, err := check(); err != nil {
		t.Fatalf("expected the second run to pass, got %v", err)
	}

	read := func(name string) string {
		t.Helper()
		text, err := records.ReadRunFile(context.Background(), "mw-x.1", name)
		if err != nil {
			t.Fatalf("expected the run to hold %s: %v", name, err)
		}
		return text
	}
	failed := read(application.CheckFailedLogFileName(1, 1))
	for _, want := range []string{"TestFlaky", "boom"} {
		if !strings.Contains(failed, want) {
			t.Errorf("expected the kept failed log to hold %q, got:\n%s", want, failed)
		}
	}
	log := read(application.CheckLogFileName(1))
	if strings.Contains(log, "TestFlaky") || !strings.Contains(log, "mw next would land it") {
		t.Errorf("expected the check's log to be the second run's, got:\n%s", log)
	}
	if _, err := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckFailedLogFileName(1, 2)); err == nil {
		t.Error("expected no second kept log for a second run that passed")
	}
}

// A second failure of the attempt is kept beside the first, not over it.
func TestWholeCheckKeepsASecondFailedLogBesideTheFirst(t *testing.T) {
	checks := &scriptedChecks{
		passes:  []bool{false, false},
		outputs: []string{"--- FAIL: TestOne (0.01s)\nFAIL\n", "--- FAIL: TestTwo (0.01s)\nFAIL\n"},
	}
	check, records := aWholeCheckOnItsOwn(t, checks)
	_, _ = check()
	_, _ = check()
	one, _ := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckFailedLogFileName(1, 1))
	two, _ := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckFailedLogFileName(1, 2))
	if !strings.Contains(one, "TestOne") || strings.Contains(one, "TestTwo") || !strings.Contains(two, "TestTwo") {
		t.Errorf("expected each failure kept in its own file, got:\n%s\n---\n%s", one, two)
	}
}
