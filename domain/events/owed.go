package events

import (
	"strings"
	"time"
)

// Owed is what an owed event says in its detail: the seat a post of the
// Governor's is owed an answer by, the post's txid, how long it has stood and
// his first words.
type Owed struct {
	Seat string
	Txid string
	Age  time.Duration
	Text string
}

// Detail is the text an owed event carries:
// "mayor direct:58f9d3fc 12h0m0s: can you make the hold button bigger".
func (o Owed) Detail() string {
	return o.Seat + " " + o.Txid + " " + o.Age.Round(time.Minute).String() + ": " + o.Text
}

// ParseOwed reads an owed event's detail, false when it is not one.
func ParseOwed(detail string) (Owed, bool) {
	head, text, _ := strings.Cut(detail, ": ")
	f := strings.Fields(head)
	if len(f) != 3 {
		return Owed{}, false
	}
	age, err := time.ParseDuration(f[2])
	if err != nil {
		return Owed{}, false
	}
	return Owed{Seat: f[0], Txid: f[1], Age: age, Text: text}, true
}

// OwedOf is the post ev carries, false when ev is no owed event or its detail
// is unreadable.
func OwedOf(ev Event) (Owed, bool) {
	if ev.Kind != KindOwed {
		return Owed{}, false
	}
	return ParseOwed(ev.Detail)
}
