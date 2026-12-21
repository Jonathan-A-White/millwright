package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestSaidWhyTakesTheFirstFiveLinesThatNameAFailureEachCutAt200(t *testing.T) {
	var lines []string
	lines = append(lines, "Error: "+strings.Repeat("x", 300))
	for i := 2; i <= 8; i++ {
		lines = append(lines, fmt.Sprintf("worker %d: FATAL, went wrong", i))
	}
	said := application.SaidWhy(strings.Join(lines, "\n"), "mw-x.service")
	if len(said) != 5 {
		t.Fatalf("%d lines: %q", len(said), said)
	}
	if n := len([]rune(said[0])); n != 200 {
		t.Errorf("the first is %d characters", n)
	}
	if said[1] != "worker 2: FATAL, went wrong" {
		t.Errorf("the second is %q", said[1])
	}
}

func TestSaidWhyKnowsEachWordInAnyCaseAndLeavesSystemdsLinesOut(t *testing.T) {
	for _, word := range []string{"error", "REFUSED", "Failed", "fatal", "Panic", "CANNOT open"} {
		if said := application.SaidWhy("ok\nthe "+word+" here", "mw-x.service"); len(said) != 1 {
			t.Errorf("%q not found: %q", word, said)
		}
	}
	journal := "mw-x.service: Failed with result 'exit-code'.\nFailed to start mw-x.service - X.\nall quiet"
	if said := application.SaidWhy(journal, "mw-x.service"); len(said) != 0 {
		t.Errorf("systemd's lines were taken: %q", said)
	}
}

func TestSaidWhyPartSaysWhatItFoundOrCouldNotRead(t *testing.T) {
	if got := application.SaidWhyPart(application.UnitRun{Journal: "all quiet"}, "mw-x.service", nil); got != "Said why: no line of that run names a failure" {
		t.Error(got)
	}
	got := application.SaidWhyPart(application.UnitRun{}, "mw-x.service", errors.New("no id"))
	if !strings.Contains(got, "could not be read (no id)") {
		t.Error(got)
	}
	if got := application.FailedRunCommand(application.UnitRun{}, "mw-x.service", errors.New("no id")); got != application.JournalCommand("mw-x.service") {
		t.Error(got)
	}
}
