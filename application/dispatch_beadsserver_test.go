package application_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// theHomesServerTimedOut is what bd says, through the gateway, when a Boost's
// write to the home's Dolt server finds it too loaded to answer (mw-mb0ir79).
func theHomesServerTimedOut() error {
	return &application.TransientFault{
		Why: "dolt server unreachable",
		Err: errors.New("bd kv set host.vps.last_sync 2026-12-15T05:10:00Z: exit status 1: " +
			"Error: failed to open database: Dolt server unreachable at 10.88.0.2:3307: dial tcp 10.88.0.2:3307: i/o timeout"),
	}
}

// aBoostWhoseHomeServerTimedOut is a dispatch with a tick log and a mailbox, on
// a host whose bd reaches the home's Dolt server, which does not answer: every
// write of the sync's note fails.
func aBoostWhoseHomeServerTimedOut(t *testing.T) (application.Dispatch, *apptest.FakeMailbox, *bytes.Buffer) {
	t.Helper()
	dispatch, _, _, _, _ := aFactory(t)
	sync, _, tracker := sharing(t)
	tracker.Err = theHomesServerTimedOut()
	mailbox := apptest.NewFakeMailbox()
	out := &bytes.Buffer{}
	dispatch.Sync = sync
	dispatch.Log = &apptest.FakeTickLog{}
	dispatch.Mailbox = mailbox
	dispatch.Out = out
	return dispatch, mailbox, out
}

// mw-mb0ir79: a Boost that cannot reach the home's beads server skips the tick,
// with one line naming the server, and leaves with 0.
func TestABoostThatCannotReachTheHomesBeadsServerSkipsTheTickAndNamesTheServer(t *testing.T) {
	dispatch, _, out := aBoostWhoseHomeServerTimedOut(t)

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("expected a skipped tick that leaves with 0, got %v", err)
	}
	if len(report.Started) != 0 {
		t.Fatalf("expected nothing started, got %d", len(report.Started))
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one line, got %d:\n%s", len(lines), out.String())
	}
	if !strings.HasPrefix(lines[0], application.DispatchLogSkipped) || !strings.Contains(lines[0], "10.88.0.2:3307") {
		t.Fatalf("expected a line that says skipped and names the server, got %q", lines[0])
	}
	if !strings.Contains(lines[0], "i/o timeout") {
		t.Fatalf("expected the reason in the line, got %q", lines[0])
	}
}

// mw-mb0ir79: two ticks in a row whose home server does not answer, a quarter of
// an hour, leave with 0 and mail nobody, so the unit never fails and mw doctor
// unit-failed is never asked; the third fails once and tells the Mayor once.
func TestTwoTicksThatCannotReachTheHomesBeadsServerFailNoUnitAndMailNobody(t *testing.T) {
	ctx := context.Background()
	dispatch, mailbox, _ := aBoostWhoseHomeServerTimedOut(t)

	for tick := 1; tick < application.SkippedTicksAlarm; tick++ {
		if _, err := dispatch.Run(ctx); err != nil {
			t.Fatalf("tick %d of an unreachable home server failed the unit: %v", tick, err)
		}
		if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
			t.Fatalf("tick %d sent %d mails to the Mayor, want none", tick, len(inbox))
		}
	}

	_, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), "10.88.0.2:3307") {
		t.Fatalf("expected the tick that makes %d to fail, naming the server, got %v", application.SkippedTicksAlarm, err)
	}
	if inbox := mayorMail(t, mailbox); len(inbox) != 1 {
		t.Fatalf("expected the Mayor told once, got %d mails", len(inbox))
	}
}

// mw-mb0ir79: only the shared database is another host's to be out of reach; on
// the host that holds it a note that cannot be written is a failure as ever.
func TestAHostThatHoldsTheBeadsDatabaseStillFailsWhenItsNoteCannotBeWritten(t *testing.T) {
	sync, _, tracker := keeping(t)
	tracker.Err = theHomesServerTimedOut()

	_, err := sync.Run(context.Background())
	if err == nil {
		t.Fatal("expected the note's failure")
	}
	if _, gone := application.Unreachable(err); gone {
		t.Fatalf("expected a plain failure on the host that holds the database, got an unreachable remote: %v", err)
	}
}

// mw-mb0ir79: a failure that is not a passing fault of the server is no blip.
func TestABoostWhoseNoteIsRefusedForAnotherReasonStillFails(t *testing.T) {
	sync, _, tracker := sharing(t)
	tracker.Err = errors.New("bd kv set host.vps.last_sync: exit status 1: Error: permission denied")

	_, err := sync.Run(context.Background())
	if err == nil {
		t.Fatal("expected the note's failure")
	}
	if _, gone := application.Unreachable(err); gone {
		t.Fatalf("expected a plain failure, got an unreachable remote: %v", err)
	}
}
