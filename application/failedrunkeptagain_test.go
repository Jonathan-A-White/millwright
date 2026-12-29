package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2373: changed specs, the nightly timing run and the failing tests run
// alone, run again on a calmed host, kept nothing of what the first run printed,
// so a flake that passed had no name and no text (mw-gq6.2335 mended the gate).

const (
	specsPrinted = "--- FAIL: TestA (0.01s)\nFAIL\n" // failedSpecs("TestA")
	specsRecord1 = "mw-x.1/check-1-gate.flaked.out"
)

// noteEndingWith says some note says what flaked and ends with where.
func noteEndingWith(notes []string, where string) bool {
	return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "Flaked: ") && strings.HasSuffix(n, where) })
}

func TestChangedSpecsRunAgainOnACalmedHostKeepWhatTheFirstRunPrinted(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	got := aSpecsRun(t, host)

	if kept := got.vault.written[specsRecord1]; kept != specsPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q of %v", specsRecord1, kept, got.vault.written)
	}
	if !noteEndingWith(got.report.Notes, "check-1-gate.flaked.out") {
		t.Errorf("expected the Flaked note to end with the file's name, got %q", got.report.Notes)
	}
}

func TestChangedSpecsRunAgainAfterPassingAloneKeepWhatTheFirstRunPrinted(t *testing.T) {
	specs := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: busyAfterRun(1)}
	got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)

	if kept := got.vault.written[specsRecord1]; kept != specsPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q of %v", specsRecord1, kept, got.vault.written)
	}
	if !noteEndingWith(got.report.Notes, "check-1-gate.flaked.out") {
		t.Errorf("expected the Flaked note to end with the file's name, got %q", got.report.Notes)
	}
}

func TestABatchsChangedSpecsRunAgainKeepWhatTheFirstRunPrinted(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	records := &batchFilesKept{put: map[string]string{}}
	land := application.BatchLand{Records: records, Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: gatePasses{}, SpecChecks: host,
		Load: host, LoadWait: host.wait, Host: "laptop",
		Out: writerOf(&lockedBuffer{}), Err: writerOf(&lockedBuffer{}),
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 410, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}}}
	checked, err, notes := land.GateTheBatchRun(context.Background(), t.TempDir(), report)
	if err != nil || !checked.Passed || host.runs != 2 {
		t.Fatalf("expected the specs to pass on their second run, got %+v, %v after %d runs", checked, err, host.runs)
	}

	where := application.BatchDir + "/lampas/410/check-1-gate.flaked.out"
	if kept := records.put[where]; kept != specsPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q of %v", where, kept, records.put)
	}
	if !noteEndingWith(notes, where) {
		t.Errorf("expected a Flaked note ending with %s, got %q", where, notes)
	}
}

// mw check's own specs run in a process of their own, with no vault.
func TestTheDetachedSpecsRunAgainKeepWhatTheFirstRunPrinted(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	w := newWholeCheckBesideTheGateLock(t, &slowChecks{pass: true})
	records := &logRecords{dir: t.TempDir()}
	if _, err := (application.Check{
		Tracker: aStoryOnTheLaptop(), Landing: aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"},
		Checks: &slowChecks{pass: true}, SpecChecks: host, Records: records, Logs: records, KeepFirstRuns: true,
		Load: host, LoadWait: host.wait, SpecsWorker: true, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(&lockedBuffer{}),
	}).Run(context.Background(), "mw-x.1"); err != nil {
		t.Logf("the worker ended: %v", err)
	}

	kept, err := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckGateFlakedFileName(1, 1))
	if err != nil || kept != specsPrinted {
		t.Errorf("expected the run to hold the first run's output, got %q (%v)", kept, err)
	}
	record, err := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckSpecsResultFileName(1))
	if err != nil || !strings.Contains(record, "check-1-gate.flaked.out") {
		t.Errorf("expected the specs' note to name the file, got %q (%v)", record, err)
	}
}

const timingFirstPrinted = " FAIL  tests/timing/sw.test.ts > first run\nAssertionError: expected 3 to be 2\n"

func TestATimingRunRunAgainKeepsWhatTheFirstRunPrinted(t *testing.T) {
	f := newTimingNight(t)
	f.failFirstThenPass(
		application.LoadReading{Load: 0.2, Cores: 4},
		application.LoadReading{Load: 9.0, Cores: 4},
		application.LoadReading{Load: 1.0, Cores: 4},
	)
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	const where = "runs/timing/lampas/2026-10-21.flaked-090000.log"
	if kept, _ := f.records.File(where); kept != timingFirstPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q of %v", where, kept, f.records.Paths())
	}
	result, _ := f.records.File("runs/timing/lampas/2026-10-21.json")
	record, err := application.ParseTimingRecord("2026-10-21", result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(record.Result.RanTwice, where) {
		t.Errorf("expected the result's note to end with %s, got %q", where, record.Result.RanTwice)
	}
}

// noFlakedTiming is timing records that will not take a first run's output.
type noFlakedTiming struct{ application.TimingRecords }

func (r noFlakedTiming) PutTimingFile(ctx context.Context, rig, name, contents string) (string, error) {
	if strings.Contains(name, ".flaked") {
		return "", errors.New("the disk is full")
	}
	return r.TimingRecords.PutTimingFile(ctx, rig, name, contents)
}

func TestATimingRunsFirstRunThatCannotBeKeptIsANoteAndNotARefusal(t *testing.T) {
	f := newTimingNight(t)
	f.night.Records = noFlakedTiming{f.records}
	f.failFirstThenPass(
		application.LoadReading{Load: 0.2, Cores: 4},
		application.LoadReading{Load: 9.0, Cores: 4},
		application.LoadReading{Load: 1.0, Cores: 4},
	)
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	if got := f.runner.Ran(); len(got) != 2 {
		t.Fatalf("ran %d times, want 2", len(got))
	}
	if !strings.Contains(f.out.String(), "could not be kept") || !strings.Contains(f.out.String(), "the disk is full") {
		t.Errorf("expected a note that the first run's output could not be kept, got %q", f.out.String())
	}
}

// bothKept says mainLog holds first under the header of the first run of where
// and second under that of the second, in that order.
func bothKept(t *testing.T, mainLog, where, first, second string) {
	t.Helper()
	one := strings.Index(mainLog, "=== mw: "+where+", first run")
	two := strings.Index(mainLog, "=== mw: "+where+", second run")
	if one < 0 || two < one {
		t.Fatalf("expected both runs of %s under their own lines, got:\n%s", where, mainLog)
	}
	if !strings.Contains(mainLog[one:two], first) || !strings.Contains(mainLog[two:], second) {
		t.Errorf("expected %q then %q, got:\n%s", first, second, mainLog)
	}
}

const (
	aloneFirst  = "--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nfirst run\nFAIL\n"
	aloneSecond = "--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nsecond run\nFAIL\n"
)

func TestARunOnMainRunAgainKeepsBothRunsInMainAloneLog(t *testing.T) {
	h := &aHostBusyDuringTheRunOnMain{fills: []float64{20}, results: []application.NamedRun{failedOnMain(aloneFirst), failedOnMain(aloneSecond)}}
	got := aStopWithMainRunOn(t, h)

	bothKept(t, got.vault.written["mw-x.1/"+application.MainAloneLogFileName], "main alone", aloneFirst, aloneSecond)
}

func TestARunOnMainThatPassesOnItsSecondRunNamesMainAloneLog(t *testing.T) {
	h := &aHostBusyDuringTheRunOnMain{
		fills:   []float64{20},
		results: []application.NamedRun{failedOnMain(aloneFirst), passedOnMain(), failedOnMain(bothFailOnMain)},
	}
	got := aStopWithMainRunOn(t, h)

	if kept := got.vault.written["mw-x.1/"+application.MainAloneLogFileName]; !strings.Contains(kept, aloneFirst) {
		t.Errorf("expected the first run kept, got %q", kept)
	}
	if !noteEndingWith(got.report.Notes, application.MainAloneLogFileName) {
		t.Errorf("expected the Flaked note to end with the file's name, got %q", got.report.Notes)
	}
}

func TestARunAloneOnTheTreeRunAgainKeepsBothRunsInMainAloneLog(t *testing.T) {
	h := &aHostBusyDuringTheRunOnMain{
		fills:   []float64{0, 20},
		results: []application.NamedRun{passedOnMain(), failedOnMain(aloneFirst), failedOnMain(aloneSecond)},
	}
	got := aStopWithMainRunOn(t, h)

	bothKept(t, got.vault.written["mw-x.1/"+application.MainAloneLogFileName], "the story's tree alone", aloneFirst, aloneSecond)
}

// A second run that names no test is kept once, not again for its label.
func TestARunOnMainRunAgainThatNamesNoTestIsKeptOnce(t *testing.T) {
	h := &aHostBusyDuringTheRunOnMain{fills: []float64{20}, results: []application.NamedRun{failedOnMain(aloneFirst), failedOnMain("EADDRINUSE\n")}}
	got := aStopWithMainRunOn(t, h)

	kept := got.vault.written["mw-x.1/"+application.MainAloneLogFileName]
	if n := strings.Count(kept, "EADDRINUSE"); n != 1 {
		t.Errorf("expected the second run's output once, got %d times in:\n%s", n, kept)
	}
}
