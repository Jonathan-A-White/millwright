package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A re-run behind 'fixed on main already' that ran no test says it could not
// say, never that the check still fails; the story stays refused (mw-gq6.2368).
func TestCloseAsFixedOnMainVoidRunCouldNotSay(t *testing.T) {
	const why = "its server could not start: Error: http://localhost:5142 is already used"
	next, tracker, lands, recheck := aBuilderThatFoundTheBugFixed(t, alreadyFixedComment)
	recheck.answer = application.SpecRecheck{Spec: greekSpec, Sha: "9f3c2ab41d0e", Void: why}

	report, err := next.Run(context.Background(), "mw-x.2")
	if err == nil || report.Reason != application.ReasonNoCommits {
		t.Fatalf("expected the refusal for no-commits, got %v and reason %q", err, report.Reason)
	}
	notes := strings.Join(report.Notes, "\n")
	if strings.Contains(notes, "still fails") {
		t.Errorf("expected nothing saying it still fails, got %q", notes)
	}
	if want := "at 9f3c2ab41 could not say: " + why; !strings.Contains(notes, want) {
		t.Errorf("expected a note saying %q, got %q", want, notes)
	}
	if tracker.CloseReason("mw-x.2") != "" || report.Closed || len(lands.removed) != 0 {
		t.Errorf("expected the story left open with its worktree, closed with %q, removed %q", tracker.CloseReason("mw-x.2"), lands.removed)
	}
}
