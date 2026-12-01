package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// fakeOwed is mw postern owed's report, as the handover asks for it.
type fakeOwed struct {
	report application.PosternOwedReport
	err    error
}

func (o fakeOwed) Run(context.Context) (application.PosternOwedReport, error) { return o.report, o.err }

func oneOwed() fakeOwed {
	return fakeOwed{report: application.PosternOwedReport{Owed: []application.PosternOwedPost{{
		Txid: "direct:58f9d3fc", Age: 12 * time.Hour, Text: "can you make the hold button bigger", Answer: `mw postern send --re direct:58f9d3fc --factory "..."`,
	}}}}
}

// mw seat handover is refused, with nothing written, while mw postern owed
// lists a post of his, and prints the owed lines (mw-gq6.1806).
func TestAHandoverIsRefusedWhileAPostOfHisIsOwed(t *testing.T) {
	f := aHandover(t)
	h := f.handover()
	h.Owed = oneOwed()

	_, err := h.Run(context.Background(), application.SeatHandoverRequest{})
	if err == nil {
		t.Fatal("expected the handover refused while a post of his is owed")
	}
	for _, want := range []string{"direct:58f9d3fc", "12h", "can you make the hold button bigger", "mw postern send --re", "--despite-owed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not say %q", err, want)
		}
	}
	if len(f.log.All()) != 3 || f.acting.Text("mayor") != "" {
		t.Errorf("a refused handover wrote something: %d events, acting %q", len(f.log.All()), f.acting.Text("mayor"))
	}
}

// --despite-owed "<why>" hands over anyway, and says what it handed over
// despite and why.
func TestAHandoverDespiteOwedGoesThroughAndSaysWhy(t *testing.T) {
	f := aHandover(t)
	h := f.handover()
	h.Owed = oneOwed()

	if _, err := h.Run(context.Background(), application.SeatHandoverRequest{DespiteOwed: "his post is answered in the handoff"}); err != nil {
		t.Fatal(err)
	}
	if len(f.log.All()) != 4 {
		t.Errorf("expected the handover written, the log holds %d events", len(f.log.All()))
	}
	out := f.out.String()
	for _, want := range []string{"despite", "direct:58f9d3fc", "his post is answered in the handoff"} {
		if !strings.Contains(out, want) {
			t.Errorf("printed %q, want it to say %q", out, want)
		}
	}
}

// With nothing owed the handover goes as before, and a postern that cannot be
// read is a refusal too, which --despite-owed goes through.
func TestAHandoverWithNothingOwedGoesAndAnUnreadablePosternRefuses(t *testing.T) {
	f := aHandover(t)
	h := f.handover()
	h.Owed = fakeOwed{}
	if _, err := h.Run(context.Background(), application.SeatHandoverRequest{}); err != nil {
		t.Fatalf("nothing owed, yet: %v", err)
	}

	g := aHandover(t)
	h = g.handover()
	h.Owed = fakeOwed{err: errors.New("the backend said 502")}
	_, err := h.Run(context.Background(), application.SeatHandoverRequest{})
	if err == nil || !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "--despite-owed") {
		t.Fatalf("expected a refusal naming the failed read and the way through, got %v", err)
	}
	if _, err := h.Run(context.Background(), application.SeatHandoverRequest{DespiteOwed: "the postern is down"}); err != nil {
		t.Fatalf("--despite-owed should go through an unreadable postern: %v", err)
	}
}
