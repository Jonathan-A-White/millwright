package events_test

import (
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/domain/events"
)

func TestAnOwedDetailIsReadBack(t *testing.T) {
	owed := events.Owed{Seat: "mayor", Txid: "direct:58f9d3fc", Age: 12 * time.Hour, Text: "can you make: the button bigger"}
	got, ok := events.OwedOf(events.Event{Kind: events.KindOwed, Detail: owed.Detail()})
	if !ok || got != owed {
		t.Fatalf("expected %+v back, got %+v, %v", owed, got, ok)
	}
	if _, ok := events.OwedOf(events.Event{Kind: events.KindMail, Detail: owed.Detail()}); ok {
		t.Error("a mail event was read as an owed one")
	}
	if _, ok := events.ParseOwed("mayor only two"); ok {
		t.Error("a detail with no age was read as an owed one")
	}
}
