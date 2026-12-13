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

// aKeptVitestFailure is the output of a vitest part that failed one test, with
// afterwards lines enough that the failure line is above the last CheckLines lines
// the part's record keeps (mw-fnvjof.17.396).
func aKeptVitestFailure(afterwards int) application.Checked {
	var b strings.Builder
	b.WriteString(" FAIL  src/page.test.ts > the page > sets itself up\n")
	b.WriteString(" FAIL  src/page.test.ts > the page > watches\n")
	for i := 0; i < afterwards; i++ {
		fmt.Fprintf(&b, "stack line %d\n", i)
	}
	return application.Checked{Passed: false, Output: b.String()}
}

func aKeptPass() application.Checked {
	return application.Checked{Passed: true, Output: "all passed\n"}
}

func keptRunFile(t *testing.T, d *detachedPartRig, name string) string {
	t.Helper()
	text, err := d.records.ReadRunFile(context.Background(), "mw-x.1", name)
	if err != nil {
		t.Fatalf("expected the run to hold %s: %v", name, err)
	}
	return text
}

// A part that fails and is run again in the same attempt: the second run's record
// is the part's record, and the first run's, with the tests it failed read from
// the whole of its output (the failure line is 60 lines above the end), is kept
// in a file that no later run touches (mw-mkjtsuj, mw-fnvjof.17.396).
func TestCheckPartKeepsTheFailedRunWhenTheSamePartIsRunAgain(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.parts.script = []application.Checked{aKeptVitestFailure(60), aKeptPass()}
	close(d.parts.release)

	if err := d.check(30 * time.Second); err == nil {
		t.Fatal("expected the first run to fail")
	}
	record := keptRunFile(t, d, application.CheckPartFileName(1, 1))
	for _, want := range []string{"failed", "Failing tests (2):", "- FAIL src/page.test.ts > the page > sets itself up", "- FAIL src/page.test.ts > the page > watches"} {
		if !strings.Contains(record, want) {
			t.Errorf("expected the part's record to hold %q, got:\n%s", want, record)
		}
	}
	kept := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1))
	for _, want := range []string{"failed", "Failing tests (2):", "- FAIL src/page.test.ts > the page > sets itself up", "stack line 59"} {
		if !strings.Contains(kept, want) {
			t.Errorf("expected the kept failure to hold %q, got:\n%s", want, kept)
		}
	}

	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the part to pass on its second run, got %v", err)
	}
	if record := keptRunFile(t, d, application.CheckPartFileName(1, 1)); !strings.Contains(record, "passed") || strings.Contains(record, "Failing tests") {
		t.Errorf("expected the part's record to be the second run's, got:\n%s", record)
	}
	if again := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1)); again != kept {
		t.Errorf("expected the kept failure to survive the second run, got:\n%s", again)
	}
	if _, err := d.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFailedFileName(1, 1, 2)); err == nil {
		t.Error("expected no second kept failure for a second run that passed")
	}
}

// A second failure in the same attempt is kept beside the first, not over it.
func TestCheckPartKeepsASecondFailureOfTheAttemptBesideTheFirst(t *testing.T) {
	d := aDetachedPartRig(t, true)
	second := aKeptVitestFailure(3)
	second.Output = strings.ReplaceAll(second.Output, "sets itself up", "tears down")
	d.parts.script = []application.Checked{aKeptVitestFailure(3), second}
	close(d.parts.release)

	_ = d.check(30 * time.Second)
	_ = d.check(30 * time.Second)

	first := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1))
	both := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 2))
	if !strings.Contains(first, "sets itself up") || strings.Contains(first, "tears down") {
		t.Errorf("expected the first kept failure to be the first run's, got:\n%s", first)
	}
	if !strings.Contains(both, "tears down") {
		t.Errorf("expected the second kept failure to be the second run's, got:\n%s", both)
	}
}

// A part that fails while the host is far over its cores and passes on its run
// again: the first failure is kept with its failing tests beside the record of the
// second run, and the check says that the part failed before and where that is.
func TestCheckPartKeepsTheFirstFailureOfAPartRunAgainOnACalmHost(t *testing.T) {
	d := aDetachedPartRig(t, true)
	calm := application.LoadReading{Load: 3, Cores: 20}
	far := application.LoadReading{Load: 45, Cores: 20}
	// One host for the call and the process it starts.
	host := &apptest.FakeHostLoad{Readings: []application.LoadReading{calm, far, calm}}
	d.tune = func(k *application.Check) { k.Load = host }
	d.parts.script = []application.Checked{aKeptVitestFailure(60), aKeptPass()}
	close(d.parts.release)

	if err := d.check(30 * time.Second); err != nil {
		t.Fatalf("expected the part to pass on its run again, got %v\n%s", err, d.told.String())
	}
	kept := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1))
	for _, want := range []string{"failed", "- FAIL src/page.test.ts > the page > watches"} {
		if !strings.Contains(kept, want) {
			t.Errorf("expected the kept first failure to hold %q, got:\n%s", want, kept)
		}
	}
	if record := keptRunFile(t, d, application.CheckPartFileName(1, 1)); !strings.Contains(record, "passed") {
		t.Errorf("expected the part's record to be the second run's, got:\n%s", record)
	}
	told := d.told.String()
	for _, want := range []string{"ran twice", "failed before", application.CheckPartFailedFileName(1, 1, 1)} {
		if !strings.Contains(told, want) {
			t.Errorf("expected the check to say %q, got:\n%s", want, told)
		}
	}
}

// A part that failed on a far over host and was handed back on the wait for its run
// again keeps its first failure too.
func TestCheckPartKeepsTheFirstFailureOfAPartHandedBackOnTheRunAgainWait(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.parts.script = []application.Checked{aKeptVitestFailure(60)}
	host := &lateFarLoad{}
	d.tune = func(k *application.Check) { k.Load = host }
	close(d.parts.release)

	if err := d.check(30 * time.Second); err == nil {
		t.Fatal("expected the hand-back to be told")
	}
	kept := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1))
	if !strings.Contains(kept, "- FAIL src/page.test.ts > the page > watches") {
		t.Errorf("expected the kept first failure to name its tests, got:\n%s", kept)
	}
}

// lateFarLoad reads calm once, for the wait before the part, and far over its
// cores after.
type lateFarLoad struct{ reads int }

func (l *lateFarLoad) Load(context.Context) (application.LoadReading, error) {
	l.reads++
	if l.reads == 1 {
		return application.LoadReading{Load: 3, Cores: 20}, nil
	}
	return application.LoadReading{Load: 45, Cores: 20}, nil
}

// mw next's trust of a check reads the part's record alone: a kept failure beside a
// passed record does not turn it, and a kept failure alone is no result.
func TestCheckPartKeptFailureIsNeverReadAsAResult(t *testing.T) {
	d := aDetachedPartRig(t, true)
	ctx := context.Background()
	parts := []application.GatePart{{Name: "vitest 5/6", Command: "npx vitest run --shard=5/6"}}
	kept := "tip " + theTipNow + "\nfailed\n FAIL  src/a.test.ts > a\n"
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartFailedFileName(1, 1, 1), kept); err != nil {
		t.Fatal(err)
	}
	gate := application.RecordedGateForTest(d.records, "mw-x.1", 1, parts, theTipNow)
	got, err := gate.Run(ctx, "millwright", "")
	if err != nil || got.Passed || !strings.Contains(got.Output, "has not been run at this commit") {
		t.Fatalf("expected a kept failure alone to be no result, got %+v, %v", got, err)
	}
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartFileName(1, 1), "tip "+theTipNow+"\npassed\nok\n"); err != nil {
		t.Fatal(err)
	}
	got, err = gate.Run(ctx, "millwright", "")
	if err != nil || !got.Passed {
		t.Fatalf("expected a passed record to be trusted with a kept failure beside it, got %+v, %v", got, err)
	}
}

// A part killed as hung keeps that run too.
func TestCheckPartKeepsAHungRun(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	d.tune = func(k *application.Check) { k.PartHungAfter = 100 * time.Millisecond }
	if err := d.check(30 * time.Second); err == nil || !strings.Contains(err.Error(), "hung") {
		t.Fatalf("expected the part to be killed as hung, got %v", err)
	}
	if kept := keptRunFile(t, d, application.CheckPartFailedFileName(1, 1, 1)); !strings.Contains(kept, "hung") {
		t.Errorf("expected the kept run to say it hung, got:\n%s", kept)
	}
}

// mw-gq6.2006: the part's progress file was emptied when the part started again, so
// what a failed run's progress said was lost with it. A failing part run twice in one
// attempt keeps the first run's progress in a .failed file, and a run that passed
// keeps none.
func TestPartProgressKeptWhenRunAgain(t *testing.T) {
	progress := func(t *testing.T, d *detachedPartRig, name string) (string, bool) {
		t.Helper()
		text, err := d.records.ReadRunFile(context.Background(), "mw-x.1", name)
		return text, err == nil
	}

	t.Run("a failed run's progress is kept", func(t *testing.T) {
		d := aDetachedPartRig(t, false)
		d.parts.streamed = "progress of run %d: the shard got as far as page 7\n"
		close(d.parts.release)

		if err := d.check(30 * time.Second); err == nil {
			t.Fatal("expected the first run to fail")
		}
		if err := d.check(30 * time.Second); err == nil {
			t.Fatal("expected the second run to fail")
		}
		first, ok := progress(t, d, application.CheckPartProgressFailedFileName(1, 1, 1))
		if !ok || !strings.Contains(first, "progress of run 1: the shard got as far as page 7") {
			t.Errorf("expected the first run's progress in %s, got %q", application.CheckPartProgressFailedFileName(1, 1, 1), first)
		}
		if strings.Contains(first, "run 2") {
			t.Errorf("expected only the first run's progress in the first file, got %q", first)
		}
		if _, ok := progress(t, d, application.CheckPartProgressFailedFileName(1, 1, 2)); ok {
			t.Error("expected the second run's progress to be kept only when a third run starts")
		}
		live, _ := progress(t, d, application.CheckPartProgressFileName(1, 1))
		if !strings.Contains(live, "run 2") || strings.Contains(live, "run 1") {
			t.Errorf("expected the progress file to be the second run's, got %q", live)
		}
		if err := d.check(30 * time.Second); err == nil {
			t.Fatal("expected the third run to fail")
		}
		if second, ok := progress(t, d, application.CheckPartProgressFailedFileName(1, 1, 2)); !ok || !strings.Contains(second, "run 2") {
			t.Errorf("expected the second run's progress beside the first, got %q", second)
		}
		if again, _ := progress(t, d, application.CheckPartProgressFailedFileName(1, 1, 1)); again != first {
			t.Errorf("expected the first file to stay as it was, got %q", again)
		}
	})

	t.Run("a run that passed keeps none", func(t *testing.T) {
		d := aDetachedPartRig(t, true)
		d.parts.streamed = "progress of run %d\n"
		close(d.parts.release)

		for i := 0; i < 2; i++ {
			if err := d.check(30 * time.Second); err != nil {
				t.Fatalf("expected the part to pass, got %v", err)
			}
		}
		if text, ok := progress(t, d, application.CheckPartProgressFailedFileName(1, 1, 1)); ok {
			t.Errorf("expected no progress kept for a run that passed, got %q", text)
		}
	})
}
