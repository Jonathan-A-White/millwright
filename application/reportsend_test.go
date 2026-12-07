package application_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

// A report of 300 lines (300 boxes slow in their make, a wrapped cloud make
// alarm each) is sent as one message that fits one record, ending with how many
// lines were left out (mw-gq6.1895).
func TestReportSendSummaryFitsOneRecord(t *testing.T) {
	up := time.Now().Add(-56 * time.Minute)
	var boxes []application.CloudBox
	for i := 0; i < 300; i++ {
		boxes = append(boxes, application.CloudBox{Name: fmt.Sprintf("cloud%d", i), Up: up, Making: true, Vultr: "active locked"})
	}
	tracker := apptest.NewFakeTracker()
	survey := application.DamperSurvey{Tracker: tracker, Notes: tracker,
		Cloud: &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: boxes}}}
	sender := &apptest.FakePosternSender{RecordMax: application.PosternPlaintextMax}
	sent := &apptest.FakeReportSentLog{}
	var out bytes.Buffer
	now := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	_, err := application.FactoryReportSend{
		Report: application.FactoryReport{Tracker: apptest.NewFakeTracker(), Files: vault.New(t.TempDir()), Seat: "builder",
			Benchmarks: &apptest.FakeBenchmarks{}, Review: survey},
		Home: &apptest.FakeHomeFile{Text: "desktop 2026-11-01T00:00:00Z test\n"}, Host: "desktop",
		Sent: sent, Post: sender, Now: func() time.Time { return now }, Out: &out,
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("the report was not sent: %v", err)
	}
	got := sender.Sent()
	if len(got) != 1 {
		t.Fatalf("sent %d messages, want 1", len(got))
	}
	text := got[0].Text
	if len(text) > application.PosternPlaintextMax {
		t.Errorf("the message is %d bytes, want at most %d", len(text), application.PosternPlaintextMax)
	}
	for _, want := range []string{"QUALITY", "SPEED", "FUEL"} {
		if !strings.Contains(text, want) {
			t.Errorf("the message lacks %q", want)
		}
	}
	if !strings.Contains(text, "more line") {
		t.Errorf("the message does not say that lines were left out:\n%s", text[max(0, len(text)-300):])
	}
	if len(sent.All()) != 1 {
		t.Errorf("the day was remembered %d times, want 1", len(sent.All()))
	}
}
