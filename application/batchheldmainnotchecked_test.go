package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.1606: a batch held after the failing tests were not run alone on main
// (the run was cut) opened its mail with "main not checked" (mw-gq6.1454), but the
// error Run returns, the HELD line of its report and the outcome kept with its
// records said only that it was held.

func TestABatchHeldErrorSaysMainNotChecked(t *testing.T) {
	named := &namedTestsThat{run: func(context.Context, []string) (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}}
	a := aBatchOf(t, 2)
	aQueuedInTheTracker(t, a)
	a.land.Fix = false
	a.land.Next.Worktrees = &fetchOnly{}
	a.land.Next.NamedChecks = named
	a.land.Next.Checks = twoFailingTests{}
	a.land.Next.Slot = aSlot{}
	a.land.Next.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	a.land.Next.MainAloneBound = 10 * time.Minute
	a.land.Next.LoadWait = func(context.Context, time.Duration) error { return nil }
	records := &batchFilesKept{put: map[string]string{}}
	a.land.Records = records

	report, err := a.land.Run(context.Background(), "millwright")
	if report.Landed || report.Held == "" {
		t.Fatalf("expected the batch held for its red gate, got landed %v, held %q, err %v", report.Landed, report.Held, err)
	}
	if report.MainNotChecked == "" {
		t.Fatalf("expected the report to say why main was not checked, got held %q", report.Held)
	}
	if err == nil || !strings.Contains(err.Error(), application.MainNotCheckedWords) {
		t.Errorf("expected the error Run returns to say %q, got %v", application.MainNotCheckedWords, err)
	}
	if !strings.Contains(report.String(), application.MainNotCheckedWords) {
		t.Errorf("expected the report's text to say %q, got:\n%s", application.MainNotCheckedWords, report.String())
	}
	var outcome string
	for file, text := range records.put {
		if strings.HasSuffix(file, "outcome.txt") {
			outcome = text
		}
	}
	if !strings.Contains(outcome, application.MainNotCheckedWords) {
		t.Errorf("expected the outcome kept with the records to say %q, got %v", application.MainNotCheckedWords, records.put)
	}
}
