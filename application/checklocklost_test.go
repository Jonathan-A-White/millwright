package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// A whole check whose tests failed on a host far over its cores, and which then
// lost the host's gate lock to another gate while it waited for the host to calm,
// says the tests failed and the run again did not start, and keeps what the run
// that failed printed (mw-gq6.2285).
func TestCheckNamesTheFailedTestsWhenTheLockIsLost(t *testing.T) {
	const failed = "TestTheBatchLands"
	for _, variant := range []struct {
		name string
		keep time.Duration
	}{
		{name: "handed back"},
		{name: "its place kept", keep: 10 * time.Minute},
	} {
		t.Run(variant.name, func(t *testing.T) {
			checks := &scriptedChecks{passes: []bool{false}, outputs: []string{"--- FAIL: " + failed + " (0.01s)\nFAIL\n"}}
			w := newWholeCheckBesideTheGateLock(t, checks)
			logs := loggedRecords{&mapRecords{}}
			var other application.Holding
			defer func() {
				if other != nil {
					_ = other.Release(context.Background())
				}
			}()

			report, err := application.Check{
				Tracker: aStoryOnTheLaptop(), Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
				Slot: w.slots, GateLock: w.gate, Records: w.records, Logs: logs,
				PartSlotWait: 1500 * time.Millisecond, KeepPlace: variant.keep,
				Load:     &apptest.FakeHostLoad{Readings: []application.LoadReading{calm(), farOver(), farOver(), calm()}},
				LoadPoll: time.Millisecond,
				// The check gave its lock back for this wait: a batch takes it.
				LoadWait: func(ctx context.Context, _ time.Duration) error {
					if other != nil {
						return nil
					}
					turn, err := w.gate.Take(application.WithQueuePrecedence(ctx), "mw land on laptop", nil)
					other = turn.Holding
					return err
				},
				Host: "laptop", Remote: "origin",
				Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
			}.Run(context.Background(), "mw-x.1")

			if checks.runs != 1 {
				t.Fatalf("expected the tests to run once, they ran %d times\n%s", checks.runs, report)
			}
			said := report.String()
			for _, want := range []string{failed, "the run again did not start", "gate lock", "mw land on laptop"} {
				if !strings.Contains(said, want) {
					t.Errorf("expected the report to say %q, got\n%s", want, said)
				}
			}
			for _, not := range []string{"the rig's tests did not start", "could not be run", "nothing was run;"} {
				if strings.Contains(said, not) {
					t.Errorf("expected the report not to say %q of tests that ran and failed, got\n%s", not, said)
				}
			}
			// What the run that failed printed is kept, past this check's own log.
			kept, _ := logs.ReadRunFile(context.Background(), "mw-x.1", application.CheckFailedLogFileName(1, 1))
			if !strings.Contains(kept, "--- FAIL: "+failed) {
				t.Errorf("expected the failed log to keep what the run printed, got\n%s", kept)
			}
			if variant.keep == 0 {
				if err == nil {
					t.Errorf("expected the check not to pass\n%s", said)
				}
				return
			}
			// The place is kept, so the check still ends saying to run it again.
			lines := strings.Split(strings.TrimRight(said, "\n"), "\n")
			if last := lines[len(lines)-1]; report.Waiting == "" || !strings.HasPrefix(last, "  wait    ") || !strings.Contains(last, "run the same command again") {
				t.Errorf("expected the last line to say the place is kept and to run it again, got %q (%v)", last, err)
			}
		})
	}
}

// A close-out whose changed specs failed on a host far over its cores, which
// then never calmed for their run again, is refused as not run and says what the
// run that failed said (mw-gq6.2285).
func TestChangedSpecsNotRunAgainKeepWhatTheFirstRunSaid(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA")}, loads: farOverAfterTheFirstRun(1<<30, false)}
	got := aSpecsRun(t, host)

	if got.report.Reason != application.ReasonTestsNotRun {
		t.Fatalf("expected tests-not-run, got %q (%v)", got.report.Reason, got.err)
	}
	for _, want := range []string{"were not run again", "[failing: --- FAIL: TestA", "npx playwright test"} {
		if !strings.Contains(got.mail, want) {
			t.Errorf("expected the refusal to say %q, got:\n%s", want, got.mail)
		}
	}
}

// A close-out whose tests failed on a host far over its cores, which then never
// calmed for their run again, is still the host's and names the failed test.
func TestACloseOutsRunAgainNotStartedNamesTheFailedTests(t *testing.T) {
	lock := &aWatchedGateLock{}
	watch := &aCalmWatch{lock: lock}
	checks := &scriptedChecks{passes: []bool{false}, outputs: []string{"--- FAIL: TestA (0.01s)\nFAIL\n"}}
	load := &apptest.FakeHostLoad{Readings: []application.LoadReading{calm(), farOver()}}

	report, err := aCloseOutWatched(t, lock, watch, checks, load, nil)

	if report.Reason != application.ReasonHostBusy || checks.runs != 1 {
		t.Fatalf("expected a host-busy hand-back after one run, got %q and %d runs (%v)", report.Reason, checks.runs, err)
	}
	said := fmt.Sprint(err)
	for _, want := range []string{"the rig's tests failed [failing: --- FAIL: TestA", "the run again did not start"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the hand-back to say %q, got %q", want, said)
		}
	}
}

// loadAfterRuns is a host whose load is read from how many runs have been made.
type loadAfterRuns func() application.LoadReading

func (l loadAfterRuns) Load(context.Context) (application.LoadReading, error) { return l(), nil }

// A run that was made, and ended with the host far over its cores, is not said
// not to have started: here the run with the target merged in runs twice.
func TestARunAgainThatWasMadeIsNotSaidNotToHaveStarted(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{false}, outputs: []string{"--- FAIL: TestA (0.01s)\nFAIL\n"}}
	waited := false
	load := loadAfterRuns(func() application.LoadReading {
		// Calm for the worktree's run; far over once the merged tree's first run has
		// failed, until waited on, and after its second.
		if checks.runs == 3 || checks.runs == 2 && !waited {
			return farOver()
		}
		return calm()
	})

	report, err := application.Check{
		Tracker: aStoryOnTheLaptop(), Landing: &fakeRetryLanding{AheadCount: 1, BehindCount: 1}, Checks: checks,
		Slot: aSlot{}, Records: &mapRecords{}, PartSlotWait: time.Hour, Load: load, LoadPoll: time.Second,
		LoadWait: func(context.Context, time.Duration) error { waited = checks.runs == 2; return nil },
		Host:     "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": t.TempDir()},
	}.Run(context.Background(), "mw-x.1")

	if checks.runs != 3 {
		t.Fatalf("expected the worktree's run and two of the merged tree, got %d (%v)\n%s", checks.runs, err, report)
	}
	if said := report.String(); strings.Contains(said, "did not start") || !strings.Contains(said, "when it ended") {
		t.Errorf("expected the report to say the run ended on a busy host and nothing of one not started, got\n%s", said)
	}
}
