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

// mw-gq6.1945: a grist-example-unproved stop asks for an eval line in the closing
// comment, which the Mayor writes on a story he re-scoped; the stop gave the claim
// back all the same, and a new attempt redid finished work. Sweep: of every reason
// givesBackOpen gives the claim back for, only those whose answer is the Mayor's
// closing comment keep it on a re-scoped story; the others (a session or harness cut short, a gate that waited) are work left
// to a new attempt. An open-steps stop keeps it too (mw-gq6.1946).
func TestAGristExampleUnprovedStopOnAStoryTheMayorRescopedKeepsTheClaim(t *testing.T) {
	cases := map[application.Reason]bool{
		application.ReasonNoClosingComment:     true,
		application.ReasonAcceptanceChanged:    true,
		application.ReasonGristExampleUnproved: true,
		application.ReasonOpenSteps:            true,
		application.ReasonTurnCap:              false,
		application.ReasonHarnessCrash:         false,
		application.ReasonHarnessMissing:       false,
		application.ReasonGateWait:             false,
	}
	for reason, kept := range cases {
		dispatch, tracker, _, _, _ := aFactory(t)
		claimedStory(t, tracker, "mw-gq6.9", 1)
		rescope := application.RescopedMark + " AC 3 reworded\n" + application.RescopedAcceptanceLine + "abc123"
		if err := tracker.CommentOnStory(context.Background(), "mw-gq6.9", rescope); err != nil {
			t.Fatalf("writing the re-scope: %v", err)
		}
		n := application.Next{
			Tracker: tracker, Vault: dispatch.Boot.Vault, Memory: tracker, Mailbox: apptest.NewFakeMailbox(), Files: &apptest.FakeVaultFiles{},
			Seat: "builder", Host: "laptop", Now: func() time.Time { return time.Date(2026, 12, 11, 12, 12, 0, 0, time.UTC) },
			Out: io.Discard, Err: io.Discard,
		}
		if _, err := n.StopForTest(context.Background(), "mw-gq6.9", 1, reason, "stopped"); err != nil {
			t.Logf("%s: the stop said: %v", reason, err)
		}
		comments := tracker.Comments("mw-gq6.9")
		note := comments[len(comments)-1]
		detail, err := tracker.ShowStory(context.Background(), "mw-gq6.9")
		if err != nil {
			t.Fatalf("reading the story: %v", err)
		}
		stillClaimed := detail.Assignee != "" && detail.Status != application.StatusOpen
		if stillClaimed != kept {
			t.Errorf("%s: expected the claim kept for the Mayor: %v, got status %q held by %q; note:\n%s", reason, kept, detail.Status, detail.Assignee, note)
		}
		if kept && !strings.Contains(note, "kept for the Mayor") {
			t.Errorf("%s: expected the note to say the claim is kept for the Mayor, got:\n%s", reason, note)
		}
	}
}
