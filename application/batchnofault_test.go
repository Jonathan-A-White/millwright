package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// aBatchNumbering is a BatchRecords that notes the files kept and the numbers
// given back, as the vault keeps a batch's directory.
type aBatchNumbering struct {
	put       []string
	givenBack []int
}

func (r *aBatchNumbering) NewBatch(context.Context, string) (int, error) { return 595, nil }

func (r *aBatchNumbering) PutBatchFile(_ context.Context, _ string, _ int, name, _ string) (string, error) {
	r.put = append(r.put, name)
	return "runs/batch/millwright/595/" + name, nil
}

func (r *aBatchNumbering) BatchFilePath(string, int, string) string { return "" }

func (r *aBatchNumbering) GiveBackBatch(_ context.Context, _ string, number int) error {
	r.givenBack = append(r.givenBack, number)
	return nil
}

// mw-gq6.1925: a batch handed on is no fault of the stories and ran nothing: it
// writes no outcome file ("held: ...") into its batch directory and gives its
// number back, so it leaves neither a held batch directory nor a gap in the numbers.
func TestABatchHandedOnLeavesNoBatchDirectory(t *testing.T) {
	a := aBatchAskedToHandOn(t, &aGateLockOfAnother{})
	records := &aBatchNumbering{}
	a.land.Records = records
	a.run(t)
	a.land.KeepTheBatchRecords(context.Background(), a.report)

	if got := a.report.HeldErr(); got == nil || !strings.Contains(got.Error(), "handed on") {
		t.Fatalf("expected the batch handed on, got held %q", a.report.Held)
	}
	if len(records.put) != 0 || len(a.report.Records) != 0 {
		t.Errorf("expected no file of the batch kept, got %v (records %v)", records.put, a.report.Records)
	}
	if len(records.givenBack) != 1 || records.givenBack[0] != 595 {
		t.Errorf("expected the batch's number 595 given back once, got %v", records.givenBack)
	}
}

// A batch held for a fault of its stories keeps its records and its number.
func TestABatchHeldForItsGateKeepsItsBatchDirectory(t *testing.T) {
	a := aBatchOf(t, 2)
	a.land.Fix = false
	a.checks.passes = []bool{false}
	records := &aBatchNumbering{}
	a.land.Records = records
	a.run(t)
	a.land.KeepTheBatchRecords(context.Background(), a.report)

	if a.report.Landed || a.report.Held == "" {
		t.Fatalf("expected the batch held for its red gate, got landed %v, held %q", a.report.Landed, a.report.Held)
	}
	if len(records.put) == 0 || len(records.givenBack) != 0 {
		t.Errorf("expected the batch's records kept and its number not given back, got files %v, given back %v", records.put, records.givenBack)
	}
}

// mw-gq6.1926: a batch held on main's red or a host gap, where no fixer ran and the
// stories stay queued, and a carrier bug already tells the Mayor, mails no Held.
func TestABatchHeldOnMainRedMailsNoHeld(t *testing.T) {
	a := newAMainRedRecheck(t, failingOnMain("--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n"))
	mailbox := apptest.NewFakeMailbox()
	a.land.Next.Mailbox = mailbox
	a.run(t)

	if !a.report.HeldOnMainRed || !strings.Contains(a.report.Held, mainRedCarrier) {
		t.Fatalf("expected the batch held on main's red, carried by %s, got held %q", mainRedCarrier, a.report.Held)
	}
	a.land.MailTheBatch(context.Background(), a.report)
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 0 || len(a.report.Mailed) != 0 {
		t.Fatalf("expected no mail to the Mayor for a batch held on main's red, got %d in the inbox, mailed %v", len(inbox), a.report.Mailed)
	}
}
