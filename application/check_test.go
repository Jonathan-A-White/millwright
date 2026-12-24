package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A check run as a process of its own passes the tests and is then refused for
// something else (here, an open formula step): the call that waited for it, and
// the next one, read its pass without running the tests again, and neither says
// a slot or gate lock handed an earlier call back, which did not happen
// (mw-svhwiaj.25).
func TestACheckWhoseTestsItsOwnProcessPassedNamesNoHandBack(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	f.tracker = aStoryOnTheLaptop()
	f.tracker.AddFormula("tdd-feature", application.FormulaStep{ID: "s-1", Title: "Commit"})
	poured, err := f.tracker.PourFormula(context.Background(), "tdd-feature", "mw-x.1", "One", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.tracker.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{application.MoleculeField: poured.RootID}); err != nil {
		t.Fatal(err)
	}
	// The gate ends at once, while the call that started it still waits.
	go func() {
		<-f.gate.started
		close(f.gate.release)
	}()

	for _, call := range []string{"the call that waited for the process", "the next call"} {
		report, err := f.check()
		if err == nil || len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonOpenSteps {
			t.Fatalf("%s: expected a refusal for the open step alone, got %v %+v\n%s", call, err, report.Refusals, report)
		}
		notes := strings.Join(report.Notes, "\n")
		if strings.Contains(notes, "handed back") || strings.Contains(notes, "slot or gate lock") {
			t.Errorf("%s: expected no hand-back to be named, got %q", call, notes)
		}
		for _, want := range []string{"passed at abc1234", "the check run as a process of its own", "not run again"} {
			if !strings.Contains(notes, want) {
				t.Errorf("%s: expected the note to say %q, got %q", call, want, notes)
			}
		}
	}
	f.starter.wait()
	if f.inCall.ranCount() != 0 || f.gate.ranCount() != 1 || f.starter.startedCount() != 1 {
		t.Errorf("expected the tests run once, by the one process, got %d in the call, %d by %d process(es)", f.inCall.ranCount(), f.gate.ranCount(), f.starter.startedCount())
	}
}
