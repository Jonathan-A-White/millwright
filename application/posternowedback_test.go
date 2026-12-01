package application_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

const (
	// backIndex is how many records the index holds in the back-read tests, and
	// backPostAt the place his post is at: 4,500 records from the head.
	backIndex  = 5000
	backPostAt = 500
)

// backFiller adds one record that is nobody's post to the mill: it fills the
// index the way the talk, call and other people's records do.
func (f *owedFixture) backFiller(ts time.Time) {
	f.backend.AddRecord(application.PosternRecord{Txid: "direct:filler", Class: "message", From: "someone", To: "someone-else", Ts: ts})
}

// backIndexWith fills the index with backIndex records: an hour apart up to his
// post, which is postAge old, then evenly to owedNow. When his post is the one
// to be found, it is at backPostAt.
func (f *owedFixture) backIndexWith(t *testing.T, postAge time.Duration) {
	t.Helper()
	postAt := owedNow.Add(-postAge)
	for i := 1; i < backPostAt; i++ {
		f.backFiller(postAt.Add(-time.Duration(backPostAt-i) * time.Hour))
	}
	f.his(t, owedHis1, "can you make the hold button bigger", "", postAge)
	after := backIndex - backPostAt
	for i := 1; i <= after; i++ {
		f.backFiller(postAt.Add(postAge * time.Duration(i) / time.Duration(after+1)))
	}
}

// His post of 20 h ago, 4,500 records back from the head, with no answer, is
// owed: mw postern owed reads back from the head to the post, not only the
// newest 300 (mw-gq6.1806).
func TestOwedFindsHisPostFarBackInTheIndex(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 20*time.Hour)

	out, report := f.owed(t)
	if len(report.Owed) != 1 || report.Owed[0].Txid != owedHis1 || report.Owed[0].OnlyReceipt {
		t.Fatalf("expected his 20 h old post, 4,500 records back, to be owed, got %+v\n%s", report.Owed, out)
	}
	for _, since := range f.backend.Sinces() {
		if since == 0 {
			t.Fatalf("mw postern owed read the index from the start: Messages(0), cursors %v", f.backend.Sinces())
		}
	}
}

// A post older than owedLookback (48 h) is not listed, however far back the
// read goes to look for it.
func TestOwedLeavesOutHisPostOlderThanTheLookback(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 49*time.Hour)

	out, report := f.owed(t)
	if len(report.Owed) != 0 {
		t.Fatalf("expected his 49 h old post not to be owed, got %+v\n%s", report.Owed, out)
	}
}

// The read is bounded: from his post's place to the head, 4,500 records, a
// window at a time, with the head and two pages for each window, and nothing
// is read from before the post's window (mw-gq6.1806).
func TestOwedReadsAFiveThousandRecordIndexInBoundedPages(t *testing.T) {
	f := newOwedFixture()
	f.backIndexWith(t, 20*time.Hour)
	f.owed(t)

	// 4,500 records is 12 windows of 400 to the post and one more past it, two
	// pages each, and the head.
	if pages := f.backend.Pages(); pages > 1+2*13 {
		t.Errorf("mw postern owed made %d requests over a %d record index, want at most %d", pages, backIndex, 1+2*13)
	}
	if served := f.backend.Served(); served > backIndex-backPostAt+2*400 {
		t.Errorf("mw postern owed was handed %d records, want about the %d from his post to the head", served, backIndex-backPostAt)
	}
	if got := f.backend.Sinces()[0]; got != backIndex-400 {
		t.Errorf("the first read began at %d, want the newest window at %d", got, backIndex-400)
	}
}

// The walk back stops at owedMaxWindows however young the records stay: a
// short read says so, and the report with it.
func TestOwedSaysSoWhenTheWalkBackStopsShortOfTheLookback(t *testing.T) {
	f := newOwedFixture()
	for range 12000 {
		f.backFiller(owedNow.Add(-time.Minute))
	}
	out, report := f.owed(t)
	if !report.Short || !strings.Contains(out, "short of the 48h0m0s lookback") {
		t.Fatalf("expected a short read to be said, got %+v\n%s", report, out)
	}
	if pages := f.backend.Pages(); pages > 1+2*25 {
		t.Errorf("a read of 12,000 recent records made %d requests, want at most %d", pages, 1+2*25)
	}
}
