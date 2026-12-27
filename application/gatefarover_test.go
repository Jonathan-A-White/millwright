package application_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// farOverRunOf is what a failed run of the tests prints: the test it failed and
// a line of its own, so that the two runs of a gate are told apart in what is kept.
func farOverRunOf(test, said string) string {
	return "--- FAIL: " + test + " (0.01s)\n    " + said + "\nFAIL\n"
}

const (
	firstSaid = "the first run says this"
	againSaid = "the run again says this"
)

// failingTwice are the rig's tests failing first in the first run and again in
// the run again.
func failingTwice(first, again string) *scriptedChecks {
	return &scriptedChecks{passes: []bool{false}, outputs: []string{farOverRunOf(first, firstSaid), farOverRunOf(again, againSaid)}}
}

// farOverAtBothEnds is calm before the first run, far over after it, calm before
// the run again and far over when that ends.
func farOverAtBothEnds() []application.LoadReading {
	return []application.LoadReading{calm(), farOver(), calm(), farOver()}
}

// assertSaysOfBoth checks said, a hand-back's line, names every test of want and
// does not say a run that was made did not start.
func assertSaysOfBoth(t *testing.T, said string, want ...string) {
	t.Helper()
	for _, w := range append(want, "when it ended") {
		if !strings.Contains(said, w) {
			t.Errorf("expected the line to say %q, got %q", w, said)
		}
	}
	if strings.Contains(said, "did not start") {
		t.Errorf("expected nothing of a run not started, the run again was made: %q", said)
	}
}

func assertKeeps(t *testing.T, what, kept string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(kept, w) {
			t.Errorf("expected %s to hold %q, got:\n%s", what, w, kept)
		}
	}
}

// A gate's run again that was made, failed, and ended with the host far over its
// cores is still the host's, and keeps what both runs said: the names in the
// hand-back's line and the output with the run (mw-gq6.2317).
func TestAFarOverSecondRunKeepsItsOutput(t *testing.T) {
	gateLogName := "mw-x.1/" + application.GateLogFileNameForAttempt(1)

	t.Run("the story's gate", func(t *testing.T) {
		run, checks := aCloseOutWhoseTestsPrint(t, failingTwice("TestT", "TestT"), farOverAtBothEnds(), 15*time.Minute)

		if checks.runs != 2 {
			t.Fatalf("expected the gate run twice, got %d", checks.runs)
		}
		assertHandedBackForTheHost(t, run)
		assertSaysOfBoth(t, fmt.Sprint(run.err), "[failing: --- FAIL: TestT]")
		assertKeeps(t, "the gate log", run.vault.written[gateLogName], firstSaid, againSaid)
	})

	t.Run("two runs that failed different tests", func(t *testing.T) {
		run, _ := aCloseOutWhoseTestsPrint(t, failingTwice("TestFirst", "TestSecond"), farOverAtBothEnds(), 15*time.Minute)

		assertHandedBackForTheHost(t, run)
		assertSaysOfBoth(t, fmt.Sprint(run.err), "TestFirst", "TestSecond")
		assertKeeps(t, "the gate log", run.vault.written[gateLogName], firstSaid, againSaid)
	})

	t.Run("the merged result", func(t *testing.T) {
		// The worktree's run passes; the merged tree's fails, and fails again.
		checks := &scriptedChecks{passes: []bool{true, false}, outputs: []string{"ok\n", farOverRunOf("TestT", firstSaid), farOverRunOf("TestT", againSaid)}}
		waited := false
		load := loadAfterRuns(func() application.LoadReading {
			if checks.runs == 3 || checks.runs == 2 && !waited {
				return farOver()
			}
			return calm()
		})
		tracker := aStoryOnTheLaptop()
		vault := newFakeVault()
		vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
		landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}

		report, err := application.Next{
			Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
			Checks: checks, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
			Load: load, LoadPoll: time.Second,
			LoadWait: func(context.Context, time.Duration) error { waited = checks.runs == 2; return nil },
			Seat:     "builder", Host: "laptop",
			Rigs: map[string]string{"millwright": "/rigs/millwright"},
			Out:  io.Discard, Err: io.Discard,
		}.Run(context.Background(), "mw-x.1")

		if checks.runs != 3 {
			t.Fatalf("expected the worktree's run and two of the merged tree, got %d (%v)", checks.runs, err)
		}
		assertHandedBackForTheHost(t, &gateRun{report: report, err: err, vault: vault, tracker: tracker})
		assertSaysOfBoth(t, fmt.Sprint(err), "on the merged result", "[failing: --- FAIL: TestT]")
		assertKeeps(t, "the gate log", vault.written[gateLogName], firstSaid, againSaid)
	})

	for _, specs := range []struct {
		name, again string
		named       []string
	}{
		{name: "the changed specs", again: "TestA", named: []string{"[failing: --- FAIL: TestA]"}},
		{name: "the changed specs, failing another test", again: "TestB", named: []string{"TestA", "TestB"}},
	} {
		t.Run(specs.name, func(t *testing.T) {
			again := failedSpecs(specs.again)
			again.Output = farOverRunOf(specs.again, againSaid)
			first := failedSpecs("TestA")
			first.Output = farOverRunOf("TestA", firstSaid)
			// Calm until the run again, which ends far over.
			host := &aSpecsHost{results: []application.SpecsChecked{first, again}, loads: func(runs, _ int) application.LoadReading {
				if runs >= 2 {
					return specsFarOver
				}
				return specsCalm
			}}
			run := aSpecsRunAgain(t, host)

			if host.runs != 2 {
				t.Fatalf("expected the changed specs run twice, got %d (%v)", host.runs, run.err)
			}
			assertHandedBackForTheHost(t, run)
			assertSaysOfBoth(t, fmt.Sprint(run.err), append(specs.named, "changed specs")...)
			assertKeeps(t, "the gate log", run.vault.written[gateLogName], firstSaid, againSaid)
		})
	}

	t.Run("the changed specs on the merged result", func(t *testing.T) {
		first, again := failedSpecs("TestA"), failedSpecs("TestA")
		first.Output, again.Output = farOverRunOf("TestA", firstSaid), farOverRunOf("TestA", againSaid)
		// The worktree's specs pass; the merged result's fail, pass alone, and
		// fail again in a run that ends far over.
		host := &aSpecsHost{results: []application.SpecsChecked{passedSpecs(), first, again}, loads: func(runs, _ int) application.LoadReading {
			if runs >= 3 {
				return specsFarOver
			}
			return specsCalm
		}}
		run := aSpecsRunAgain(t, host)

		assertHandedBackForTheHost(t, run)
		assertSaysOfBoth(t, fmt.Sprint(run.err), "[failing: --- FAIL: TestA]", "changed specs", "were not judged together")
		assertKeeps(t, "the gate log", run.vault.written[gateLogName], firstSaid, againSaid)
	})

	t.Run("a batch's gate", func(t *testing.T) {
		checks := failingTwice("TestT", "TestT")
		land := application.BatchLand{Next: application.Next{
			Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: checks,
			Load: &apptest.FakeHostLoad{Readings: farOverAtBothEnds()}, LoadPoll: time.Second,
			LoadWait: func(context.Context, time.Duration) error { return nil },
			Host:     "laptop", Seat: "builder", Out: io.Discard, Err: io.Discard,
		}}
		report := &application.BatchReport{Rig: "millwright", Number: 1, Target: "main", Base: "origin/main",
			Merged: []application.BatchStory{{ID: "mw-x.1"}}}

		_, err, _ := land.GateTheBatchRun(context.Background(), t.TempDir(), report)

		var busy application.HostBusyError
		if !errors.As(err, &busy) || !busy.After {
			t.Fatalf("expected a HostBusyError after a run, got %v", err)
		}
		assertSaysOfBoth(t, err.Error(), "[failing: --- FAIL: TestT]")
		assertKeeps(t, "the batch's gate log", report.GateLog, firstSaid, againSaid)
	})

	t.Run("a check", func(t *testing.T) {
		checks := failingTwice("TestT", "TestT")
		logs := loggedRecords{&mapRecords{}}
		tracker := apptest.NewFakeTracker()
		tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
		tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})

		report, _ := application.Check{
			Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
			Slot: aSlot{}, Records: &mapRecords{}, Logs: logs, PartSlotWait: time.Hour,
			Load: &apptest.FakeHostLoad{Readings: farOverAtBothEnds()}, LoadPoll: time.Second,
			LoadWait: func(context.Context, time.Duration) error { return nil },
			Host:     "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": t.TempDir()},
		}.Run(context.Background(), "mw-x.1")

		assertSaysOfBoth(t, report.String(), "[failing: --- FAIL: TestT]")
		kept, _ := logs.ReadRunFile(context.Background(), "mw-x.1", application.CheckFailedLogFileName(1, 1))
		assertKeeps(t, "the check's failed log", kept, firstSaid, againSaid)
	})
}

// aSpecsRunAgain closes out a story on host, where the rig's own tests pass and a
// changed spec that fails passes alone, so that the changed specs are run again.
func aSpecsRunAgain(t *testing.T, host *aSpecsHost) *gateRun {
	t.Helper()
	named := &namedTestsThat{run: func(context.Context, []string) (application.NamedRun, error) {
		return application.NamedRun{Checked: application.Checked{Command: "go test -run", Passed: true}, Ran: true}, nil
	}}
	run := &gateRun{tracker: aStoryOnTheLaptop(), vault: newFakeVault()}
	run.vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	run.report, run.err = application.Next{
		Tracker: run.tracker, Vault: run.vault, Worktrees: landing, Landing: landing,
		Checks: gatePasses{}, SpecChecks: host, NamedChecks: named, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Load: host, LoadWait: host.wait,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	return run
}
