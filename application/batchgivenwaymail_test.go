package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1923: a batch held because the host gave way after it began ran nothing
// and left every story queued: it is no fault of the stories, so the Mayor is
// mailed no Held for it.
func TestABatchGivenWayMailsNoHeld(t *testing.T) {
	a := aBatchOf(t, 2)
	mailbox := apptest.NewFakeMailbox()
	a.land.Next.Mailbox = mailbox
	a.land.Next.GiveWay = &givingWayGate{since: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	a.run(t)

	r := a.report
	if r.Landed || !strings.Contains(r.Held, "so no part of the gate is started") || !strings.HasSuffix(r.Held, "the stories stay queued") {
		t.Fatalf("expected the batch held as given way, got landed %v, held %q", r.Landed, r.Held)
	}
	if a.checks.runs != 0 {
		t.Fatalf("expected no test run, got %d", a.checks.runs)
	}
	a.land.MailTheBatch(context.Background(), r)
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 0 || len(r.Mailed) != 0 {
		t.Fatalf("expected no mail to the Mayor for a batch given way, got %d in the inbox, mailed %v", len(inbox), r.Mailed)
	}
}
