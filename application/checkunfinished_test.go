package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A check whose process of its own ended with the record it was started with
// (running, tip '-', no commits) has no verdict: the call prints no 'passed' line,
// which would say "mw next would land it" for 0 commits, and it ends in an error
// (mw-oycjczl, seen by mw-g2cslw4.32).
func TestAGateRecordStillRunningIsNotPrintedAsAPass(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	// The process ends having kept nothing but the record it was started with.
	f.starter.run = func() {}
	_, err := f.check()
	if err == nil {
		t.Fatalf("expected an error for a check that kept no verdict, got none\n%s", f.w.told.String())
	}
	if !strings.Contains(err.Error(), "without keeping a verdict") {
		t.Errorf("expected the error to say no verdict was kept, got %v", err)
	}
	if said := f.w.told.String(); strings.Contains(said, "passed") || strings.Contains(said, "mw next would land it") {
		t.Errorf("expected no passed line for a record still running, got:\n%s", said)
	}
	if log, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1)); strings.Contains(log, "mw next would land it") {
		t.Errorf("expected the kept log not to hold a pass, got %q", log)
	}
}
