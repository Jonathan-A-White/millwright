package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// aGateLockNeverGivenUp is a gate lock held by batch 1013 of lampas whose wait
// is over (the most a close-out waits) before it is free: Take tells its holder
// and gives up with the lock not taken (mw-gq6.2028).
type aGateLockNeverGivenUp struct{}

func (aGateLockNeverGivenUp) Take(_ context.Context, _ string, held func(by string)) (application.GateTurn, error) {
	if held != nil {
		held("batch 1013 of lampas")
	}
	return application.GateTurn{}, errors.New("still held after 3h")
}

func theSuiteBesideAGateLockThatIsNeverGivenUp(runner *apptest.FakeSuiteRunner) application.Suite {
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/lampas", "11541bc0d")
	return application.Suite{
		Trees: &apptest.FakeSuiteTrees{}, Heads: heads, Runner: runner, Records: &apptest.FakeSuiteRecords{},
		GateLock: aGateLockNeverGivenUp{},
		Now:      func() time.Time { return time.Date(2026, 12, 16, 8, 0, 1, 0, time.UTC) },
		Host:     "laptop",
		Rigs:     map[string]string{"lampas": "/rigs/lampas"},
		Tests:    map[string]string{"lampas": "npm test"},
		Out:      writerOf(&lockedBuffer{}),
	}
}

func TestASuiteThatGivesUpWaitingForTheGateLockExitsWithItsOwnStatusAndSaysNoTestRan(t *testing.T) {
	runner := &apptest.FakeSuiteRunner{}
	_, err := theSuiteBesideAGateLockThatIsNeverGivenUp(runner).Run(context.Background(), "lampas")
	if err == nil {
		t.Fatal("expected the suite to end with an error when its gate lock could not be taken")
	}
	if !errors.Is(err, application.ErrSuiteNotRun) {
		t.Errorf("expected the error to be ErrSuiteNotRun, got %v", err)
	}
	if got := application.ExitStatus(err); got != application.SuiteNotRunExit || got == 1 {
		t.Errorf("expected exit status %d (not 1), got %d", application.SuiteNotRunExit, got)
	}
	if !strings.Contains(err.Error(), "batch 1013 of lampas") {
		t.Errorf("expected the error to name the holder, got %v", err)
	}
	if ran := runner.Ran(); len(ran) != 0 {
		t.Errorf("expected nothing to run, ran %+v", ran)
	}
}

func TestASuiteThatStopsBetweenPartsForTheGateLockExitsWithItsOwnStatus(t *testing.T) {
	// The gate lock is given back after each part, so a later part may find it
	// held for good: that too ran no test to a result.
	err := application.SuiteNotRunError("part 10 of 11 stopped", errors.New("still held after 3h"))
	if !errors.Is(err, application.ErrSuiteNotRun) || application.ExitStatus(err) != application.SuiteNotRunExit {
		t.Errorf("expected ErrSuiteNotRun and its exit status, got %v (%d)", err, application.ExitStatus(err))
	}
	wrapped := errors.Join(errors.New("running `npm ci` in /w"), err)
	if application.ExitStatus(wrapped) != application.SuiteNotRunExit {
		t.Errorf("expected a wrapped error to keep the exit status")
	}
}

func TestASuiteRunThatIsRedStillExitsWithStatusOneAndDoesNotReadAsNotRun(t *testing.T) {
	runner := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		return application.Checked{Passed: false, Output: "  1 failed\n"}, nil
	}}
	suite := theSuiteBesideAGateLockThatIsNeverGivenUp(runner)
	suite.GateLock = nil
	report, err := suite.Run(context.Background(), "lampas")
	if errors.Is(err, application.ErrSuiteNotRun) {
		t.Fatalf("a red run is no gate-lock stop: %v", err)
	}
	if err == nil && !report.Fails() {
		t.Errorf("expected a red run to fail, got %+v", report)
	}
	if got := application.ExitStatus(errors.New("the suite of lampas failed on its main")); got != 1 {
		t.Errorf("expected 1 for a red run, got %d", got)
	}
}
