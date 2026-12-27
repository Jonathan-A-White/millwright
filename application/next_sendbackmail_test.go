package application_test

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2334: a send-back is mw handling it already, so it mails the Mayor
// nothing; the comment, the run state and the ledger line say it. A conflict
// with no send-back left stops the close-out and is still mailed.

func TestASendBackMailsTheMayorNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		lands           application.Landing
		comment, ledger string
	}{
		"to rebase": {
			lands:   &aConflictingLanding{fakeRetryLanding{AheadCount: 1}},
			comment: "It was sent back (send-back 1 of 3",
			ledger:  "not landed (merge-conflict): sent back to rebase onto origin/main in session ",
		},
		"to fix the merged tests": {
			lands:   &mergingLanding{fakeRetryLanding{AheadCount: 1}},
			comment: "It was sent back once, as attempt 1",
			ledger:  "not landed (merged-tests-fail): sent back as attempt 1 to fix the merged tests",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			const id = "mw-x.9"
			next := aCloseOutOn("laptop", id, aSlot{}, aCrossSlotOn(apptest.NewFakeTracker(), "laptop", new(atomic.Int32)),
				tc.lands, &scriptedChecks{passes: []bool{true, false}})

			report, err := next.Run(ctx, id)
			if err != nil || report.SentBack == "" {
				t.Fatalf("expected the story sent back, got %v and %+v", err, report)
			}

			if inbox, _ := next.Mailbox.Inbox(ctx, application.MayorMailbox); len(inbox) != 0 {
				t.Errorf("expected no mail to the Mayor, got %+v", inbox)
			}
			tracker := next.Tracker.(*apptest.FakeTracker)
			if got := tracker.Comments(id); len(got) != 1 || !strings.Contains(got[0], tc.comment) {
				t.Errorf("expected one comment holding %q, got %q", tc.comment, got)
			}
			if state, _ := tracker.StoryState(ctx, id, application.RunState); state != application.RunRunning {
				t.Errorf("expected %s=%s, got %q", application.RunState, application.RunRunning, state)
			}
			if ledger := strings.Join(next.Vault.(*fakeVault).ledger, "\n"); !strings.Contains(ledger, tc.ledger) {
				t.Errorf("expected a ledger line holding %q, got %q", tc.ledger, ledger)
			}
		})
	}
}

func TestAConflictWithNoSendBackLeftIsStillMailedToTheMayor(t *testing.T) {
	ctx := context.Background()
	const id = "mw-x.9"
	next := aCloseOutOn("laptop", id, aSlot{}, aCrossSlotOn(apptest.NewFakeTracker(), "laptop", new(atomic.Int32)),
		&aConflictingLanding{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}})
	if err := next.Tracker.SetStoryMetadata(ctx, id, map[string]string{
		application.RebaseSendsField: strconv.Itoa(application.MaxRebaseSends),
	}); err != nil {
		t.Fatal(err)
	}

	report, _ := next.Run(ctx, id)

	if report.SentBack != "" || report.Reason != application.ReasonMergeConflict {
		t.Fatalf("expected a merge conflict stop, got %+v", report)
	}
	inbox, _ := next.Mailbox.Inbox(ctx, application.MayorMailbox)
	if len(inbox) != 1 || !strings.HasPrefix(inbox[0].Subject, application.MailBlocked+": ") {
		t.Fatalf("expected one %q mail, got %+v", application.MailBlocked, inbox)
	}
}
