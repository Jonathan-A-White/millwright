package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.1080: the process the detached mw check --specs starts runs the changed
// specs as the foreground close-out does (specsRefusal, mw-gq6.1076): a failure
// read with the host far over its cores waits for the host to calm and is run once
// more, the second run standing; a host that never calms is not-run, not failed.

type keptSpecs struct {
	Result string   `json:"result"`
	Output string   `json:"output"`
	Notes  []string `json:"notes"`
	Error  string   `json:"error"`
	// RunAgain is the run made again that ended with the host far over its cores.
	RunAgain *struct {
		Output string `json:"output"`
	} `json:"run_again"`
}

// theDetachedSpecsWorker runs the specs worker of a whole check against host, and
// returns what it kept as the specs' record.
func theDetachedSpecsWorker(t *testing.T, host *aSpecsHost) keptSpecs {
	t.Helper()
	w := newWholeCheckBesideTheGateLock(t, &slowChecks{pass: true})
	records := &logRecords{dir: t.TempDir()}
	k := application.Check{
		Tracker: aStoryOnTheLaptop(), Landing: aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"},
		Checks: &slowChecks{pass: true}, SpecChecks: host, Records: records, Logs: records,
		Load: host, LoadWait: host.wait, SpecsWorker: true, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(&lockedBuffer{}),
	}
	if _, err := k.Run(context.Background(), "mw-x.1"); err != nil {
		t.Logf("the worker ended: %v", err)
	}
	var kept keptSpecs
	text, rerr := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckSpecsResultFileName(1))
	if rerr != nil {
		t.Fatalf("expected the specs' record to be kept: %v", rerr)
	}
	if err := json.Unmarshal([]byte(text), &kept); err != nil {
		t.Fatalf("expected the specs' record to be kept, got %q (%v)", text, err)
	}
	return kept
}

func TestDetachedSpecsThatFailFarOverPassOnTheCalmRunAndAreRecordedPassed(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	kept := theDetachedSpecsWorker(t, host)
	if kept.Result != "passed" || host.runs != 2 {
		t.Fatalf("expected passed after two runs, got %q after %d", kept.Result, host.runs)
	}
	notes := strings.Join(kept.Notes, "\n")
	for _, want := range []string{"the changed specs ran twice", "load 24.0 of 8 cores", "Flaked: TestA"} {
		if !strings.Contains(notes, want) {
			t.Errorf("expected a note saying %q, got:\n%s", want, notes)
		}
	}
}

func TestDetachedSpecsThatFailFarOverAndAgainAreRecordedFailedFromTheSecondRun(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestC")}, loads: farOverAfterTheFirstRun(2, false)}
	kept := theDetachedSpecsWorker(t, host)
	if kept.Result != "failed" || host.runs != 2 {
		t.Fatalf("expected failed after two runs, got %q after %d", kept.Result, host.runs)
	}
	if !strings.Contains(kept.Output, "TestC") || strings.Contains(kept.Output, "TestA") {
		t.Errorf("expected the second run's output, got %q", kept.Output)
	}
}

// mw-gq6.2360: a second run that fails and ends far over is the host's: the
// record is no verdict and keeps both runs' output.
func TestDetachedSpecsThatFailFarOverAndAgainFarOverAreRecordedNotRun(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestC")}, loads: farOverAfterTheFirstRun(2, true)}
	kept := theDetachedSpecsWorker(t, host)
	if kept.Result != "notrun" || host.runs != 2 {
		t.Fatalf("expected notrun after two runs, got %q after %d", kept.Result, host.runs)
	}
	for _, want := range []string{"TestA", "TestC", "24.0 of 8 cores"} {
		if !strings.Contains(kept.Error, want) {
			t.Errorf("expected the record to say %q, got %q", want, kept.Error)
		}
	}
	if !strings.Contains(kept.Output, "TestA") || kept.RunAgain == nil || !strings.Contains(kept.RunAgain.Output, "TestC") {
		t.Errorf("expected both runs' output kept, got %q and %+v", kept.Output, kept.RunAgain)
	}
}

// The call that reads that record is handed back for the host, not refused for
// the story, and says both runs.
func TestACheckWhoseDetachedSpecsFailFarOverTwiceIsHandedBackForTheHost(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &slowChecks{pass: true})
	records := &logRecords{dir: t.TempDir()}
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), failedSpecs("TestC")}, loads: farOverAfterTheFirstRun(2, true)}
	starter := &specsStarter{}
	clock := newCallClock()
	build := func(worker bool) application.Check {
		k := application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"},
			Checks: &slowChecks{pass: true}, SpecChecks: host, Records: records, Logs: records,
			Load: host, LoadWait: host.wait, SpecsPoll: 5 * time.Millisecond, Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(&lockedBuffer{}),
		}
		if worker {
			k.SpecsWorker = true
		} else {
			k.SpecsStarter = starter
			k.CallBudget, k.CallNow, k.KeepPlace = application.CheckCallBudget, clock.Now, application.CheckKeepPlace
		}
		return k
	}
	starter.run = func() { _, _ = build(true).Run(context.Background(), "mw-x.1") }
	report, err := build(false).Run(context.Background(), "mw-x.1")
	starter.wait()

	if err == nil || len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonHostBusy {
		t.Fatalf("expected one %s refusal, got err %v and %+v", application.ReasonHostBusy, err, report.Refusals)
	}
	refusal := report.Refusals[0]
	for _, want := range []string{"TestA", "TestC"} {
		if !strings.Contains(refusal.Why, want) || !strings.Contains(refusal.Said, "--- FAIL: "+want) {
			t.Errorf("expected %s named and its output said, got %q and %q", want, refusal.Why, refusal.Said)
		}
	}
}

func TestDetachedSpecsThatFailOnACalmHostAreRunOnceAndRecordedFailed(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: func(int, int) application.LoadReading { return specsCalm }}
	kept := theDetachedSpecsWorker(t, host)
	if kept.Result != "failed" || host.runs != 1 {
		t.Fatalf("expected failed after one run, got %q after %d", kept.Result, host.runs)
	}
}

func TestDetachedSpecsThatFailFarOverOnAHostThatNeverCalmsAreRecordedNotRun(t *testing.T) {
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(1<<30, false)}
	kept := theDetachedSpecsWorker(t, host)
	if kept.Result != "notrun" || host.runs != 1 {
		t.Fatalf("expected notrun after one run, got %q after %d", kept.Result, host.runs)
	}
}

// The run again after the failing spec passed alone is the second whole run, so
// the process that makes it makes no third (mw-gq6.2244).
func TestDetachedSpecsRunAgainAfterTheSpecPassedAloneAreNotRunAThirdTime(t *testing.T) {
	w := newWholeCheckBesideTheGateLock(t, &slowChecks{pass: true})
	records := &logRecords{dir: t.TempDir()}
	host := &aSpecsHost{results: []application.SpecsChecked{failedSpecs("TestA"), passedSpecs()}, loads: farOverAfterTheFirstRun(3, false)}
	if _, err := records.PutRunFile(context.Background(), "mw-x.1", application.CheckSpecsResultFileName(1), `{"tip":"-","result":"running","passed_alone":["TestA"]}`); err != nil {
		t.Fatal(err)
	}
	k := application.Check{
		Tracker: aStoryOnTheLaptop(), Landing: aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"},
		Checks: &slowChecks{pass: true}, SpecChecks: host, Records: records, Logs: records,
		Load: host, LoadWait: host.wait, SpecsWorker: true, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(&lockedBuffer{}),
	}
	_, _ = k.Run(context.Background(), "mw-x.1")

	if host.runs != 1 {
		t.Errorf("expected the run again made once, got %d runs", host.runs)
	}
}
