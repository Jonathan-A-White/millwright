package application_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2173: the Blocked mail of a harness stop asked the Mayor to name a
// cause with mw cause, though the attempt is not counted and there is none to
// name. A stop that is the story's own still asks.
func TestAHarnessStopMailAsksForNoCause(t *testing.T) {
	for name, tc := range map[string]struct {
		result string
		reason application.Reason
		asks   bool
	}{
		"usage limit": {"Claude AI usage limit reached|1792155600\n", application.ReasonUsageLimit, false},
		"turn cap":    {`{"subtype":"error_max_turns","is_error":true,"num_turns":60}`, application.ReasonTurnCap, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dispatch, tracker, _, runner, vaultDir := aFactory(t)
			now := time.Date(2026, 10, 15, 10, 0, 0, 0, time.UTC)
			tracker.Clock = func() time.Time { return now }
			claimedStory(t, tracker, "mw-gq6.9", 1)
			startOldSession(t, runner, "mw-gq6.9")
			dir := filepath.Join(vaultDir, application.RunsDir, "mw-gq6.9")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("making the run directory: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, application.ResultFileName), []byte(tc.result), 0o644); err != nil {
				t.Fatalf("writing the result: %v", err)
			}

			mailbox, lands := apptest.NewFakeMailbox(), &fakeRetryLanding{}
			next := application.Next{
				Tracker: tracker, Vault: dispatch.Boot.Vault, Worktrees: lands, Landing: lands,
				Checks: checkStub{}, Slot: slotStub{}, Runner: runner, Mailbox: mailbox,
				Seat: "builder", Host: "vps",
				Rigs: dispatch.Rigs,
				Now:  func() time.Time { return now },
				Out:  io.Discard, Err: io.Discard,
			}
			closed, _ := next.Run(ctx, "mw-gq6.9")
			if closed.Reason != tc.reason {
				t.Fatalf("expected mw next to stop for %s, got %q: %s", tc.reason, closed.Reason, closed.Why)
			}

			inbox := mayorMail(t, mailbox)
			if len(inbox) != 1 || !strings.HasPrefix(inbox[0].Subject, application.MailBlocked+": ") {
				t.Fatalf("expected one %s mail, got %+v", application.MailBlocked, inbox)
			}
			body := inbox[0].Body
			if tc.asks && !strings.HasSuffix(body, "\n"+application.CauseLine("mw-gq6.9")+"\n") {
				t.Errorf("expected the mail to end by asking for a cause, got:\n%s", body)
			}
			if !tc.asks && strings.Contains(body, "mw cause") {
				t.Errorf("expected the mail not to speak of mw cause, got:\n%s", body)
			}
		})
	}
}
