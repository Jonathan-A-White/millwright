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

// The walk back stops at the safety cap however young the records stay: 50,000
// records, 125 windows. A short read says so, and the report with it.
func TestOwedSaysSoWhenTheWalkBackStopsShortOfTheLookback(t *testing.T) {
	f := newOwedFixture()
	for range 52000 {
		f.backFiller(owedNow.Add(-time.Minute))
	}
	out, report := f.owed(t)
	if !report.Short || !strings.Contains(out, "short of the 48h0m0s lookback") {
		t.Fatalf("expected a short read to be said, got %+v\n%s", report, out)
	}
	if pages := f.backend.Pages(); pages > 1+2*125 {
		t.Errorf("a read of 52,000 recent records made %d requests, want at most %d", pages, 1+2*125)
	}
	if served := f.backend.Served(); served > 50000+2*400 {
		t.Errorf("the capped read was handed %d records, want about 50,000", served)
	}
}

// His post 40 h old, 16,000 records back in an index of 20,000 spread over 50 h
// (about 400 an hour, a little busier than today), is owed and the read is not
// short: the walk stops at the lookback, not at a count of records chosen by
// hand (mw-gq6.1808).
func TestOwedFindsHisPostFortyHoursOldInABusyIndex(t *testing.T) {
	f := newOwedFixture()
	const total, postAgo = 20000, 40 * time.Hour
	postAt := owedNow.Add(-postAgo)
	before := total - 16000
	for i := 1; i < before; i++ {
		f.backFiller(postAt.Add(-time.Duration(before-i) * 9 * time.Second))
	}
	f.his(t, owedHis1, "can you make the hold button bigger", "", postAgo)
	after := total - before
	for i := 1; i <= after; i++ {
		f.backFiller(postAt.Add(postAgo * time.Duration(i) / time.Duration(after+1)))
	}

	out, report := f.owed(t)
	if len(report.Owed) != 1 || report.Owed[0].Txid != owedHis1 {
		t.Fatalf("expected his 40 h old post, 16,000 records back, to be owed, got %+v\n%s", report.Owed, out)
	}
	if report.Short || strings.Contains(out, "short of") {
		t.Fatalf("expected a read that reaches the lookback, got a short one\n%s", out)
	}
}
