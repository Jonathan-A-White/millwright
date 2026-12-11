package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1946: an open-steps stop on a story whose bead carries the Mayor's
// RESCOPED-BY-MAYOR: comment (the Mayor's run without --rescoped-by-mayor or
// --met-by-mayor, or with no closing comment yet) gave the claim back, so the
// dispatch tick could take finished work while the Mayor answered it. The claim
// is kept for him, as the no-closing-comment stop keeps it; without that comment
// the stop still gives the claim back for a new attempt.
func TestAnOpenStepsStopOnAStoryTheMayorRescopedKeepsTheClaim(t *testing.T) {
	for _, rescoped := range []bool{true, false} {
		dispatch, tracker, _, _, _ := aFactory(t)
		claimedStory(t, tracker, "mw-gq6.9", 1)
		if rescoped {
			rescope := application.RescopedMark + " AC 3 reworded\n" + application.RescopedAcceptanceLine + "abc123"
			if err := tracker.CommentOnStory(context.Background(), "mw-gq6.9", rescope); err != nil {
				t.Fatalf("writing the re-scope: %v", err)
			}
		}
		n := application.Next{
			Tracker: tracker, Vault: dispatch.Boot.Vault, Memory: tracker, Mailbox: apptest.NewFakeMailbox(), Files: &apptest.FakeVaultFiles{},
			Seat: "builder", Host: "laptop", Now: func() time.Time { return time.Date(2026, 12, 11, 12, 12, 0, 0, time.UTC) },
			Out: io.Discard, Err: io.Discard,
		}
		if _, err := n.StopForTest(context.Background(), "mw-gq6.9", 1, application.ReasonOpenSteps, "stopped"); err != nil {
			t.Logf("the stop said: %v", err)
		}
		comments := tracker.Comments("mw-gq6.9")
		note := comments[len(comments)-1]
		detail, err := tracker.ShowStory(context.Background(), "mw-gq6.9")
		if err != nil {
			t.Fatalf("reading the story: %v", err)
		}
		stillClaimed := detail.Assignee != "" && detail.Status != application.StatusOpen
		if stillClaimed != rescoped {
			t.Errorf("re-scoped %v: expected the claim kept: %v, got status %q held by %q; note:\n%s", rescoped, rescoped, detail.Status, detail.Assignee, note)
		}
		if rescoped && !strings.Contains(note, "kept for the Mayor") {
			t.Errorf("expected the note to say the claim is kept for the Mayor, got:\n%s", note)
		}
	}
}
