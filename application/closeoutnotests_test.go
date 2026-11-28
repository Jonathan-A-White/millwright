package application_test

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// listingParts is a rig's command runner that answers a `go test -list` with
// the names of the tests it was given that hold the pattern, and records each
// command run.
type listingParts struct {
	tests []string
	ran   []string
}

func (l *listingParts) Parts(string) []application.GatePart { return nil }

func (l *listingParts) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	l.ran = append(l.ran, command)
	words := strings.Fields(command)
	pattern := words[slices.Index(words, "-list")+1]
	var out string
	for _, name := range l.tests {
		if strings.Contains(name, pattern) {
			out += name + "\n"
		}
	}
	return application.Checked{Command: command, Passed: true, Output: out + "ok  \tgithub.com/x/y/application\t0.004s\n"}, nil
}

// aCheckOfAcceptance is mw check of a story whose acceptance reads as given, on
// a branch whose package has the tests named.
func aCheckOfAcceptance(t *testing.T, acceptance string, tests ...string) (application.CheckReport, string, *listingParts) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	if err := tracker.SetAcceptance("mw-x.1", acceptance); err != nil {
		t.Fatal(err)
	}
	parts := &listingParts{tests: tests}
	var out strings.Builder
	report, _ := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
		Parts: parts, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.MultiWriter(io.Discard, &out),
	}.Run(context.Background(), "mw-x.1")
	return report, out.String(), parts
}

func TestCheckRefusesAcceptanceWhoseGoTestPatternMatchesNoTestAtCloseOutNoTestsToRun(t *testing.T) {
	report, out, parts := aCheckOfAcceptance(t, "1. go test ./application -run TestNoSuchThing passes\n2. go test ./application passes whole",
		"TestSomethingElse", "TestAnother")

	if len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonNoTestsToRun {
		t.Fatalf("expected one %s refusal, got %+v\n%s", application.ReasonNoTestsToRun, report.Refusals, out)
	}
	for _, want := range []string{"go test ./application -run TestNoSuchThing", "TestNoSuchThing", "matches no test"} {
		if !strings.Contains(report.Refusals[0].Why+report.Refusals[0].Said, want) {
			t.Errorf("expected the refusal to say %q, got %+v", want, report.Refusals[0])
		}
	}
	if len(parts.ran) != 1 || parts.ran[0] != "go test ./application -list TestNoSuchThing" {
		t.Errorf("expected the tests to be listed, not run, got %v", parts.ran)
	}
}

func TestCheckDoesNotRefuseAcceptanceWhoseGoTestPatternMatchesATestAtCloseOutNoTestsToRun(t *testing.T) {
	report, out, _ := aCheckOfAcceptance(t, "1. go test ./application -run TestIdleHost passes", "TestIdleHostMailIsNotRepeated")

	if len(report.Refusals) != 0 {
		t.Fatalf("expected no refusal, got %+v\n%s", report.Refusals, out)
	}
}

func TestCheckDoesNotRefuseAcceptanceWithNoGoTestCommandAtCloseOutNoTestsToRun(t *testing.T) {
	report, out, parts := aCheckOfAcceptance(t, "1. The page shows the total\n2. make lint passes\n3. go test ./application passes whole")

	if len(report.Refusals) != 0 {
		t.Fatalf("expected no refusal, got %+v\n%s", report.Refusals, out)
	}
	if len(parts.ran) != 0 {
		t.Errorf("expected nothing to be listed, got %v", parts.ran)
	}
}

func TestCheckReadsAGoTestCommandInDoubleQuotesAtCloseOutNoTestsToRun(t *testing.T) {
	report, out, _ := aCheckOfAcceptance(t, `1. "go test ./application -run TestIdleHost" passes`, "TestOther")

	if len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonNoTestsToRun {
		t.Fatalf("expected one %s refusal, got %+v\n%s", application.ReasonNoTestsToRun, report.Refusals, out)
	}
}

func TestCheckNamesEachAcceptanceWhoseGoTestPatternMatchesNoTestAtCloseOutNoTestsToRun(t *testing.T) {
	report, _, _ := aCheckOfAcceptance(t, "1. go test ./application -run TestOne passes\n2. go test ./domain -run TestTwo passes")

	if len(report.Refusals) != 1 {
		t.Fatalf("expected one refusal, got %+v", report.Refusals)
	}
	for _, want := range []string{"TestOne", "TestTwo"} {
		if !strings.Contains(report.Refusals[0].Why, want) {
			t.Errorf("expected the refusal to name %q, got %q", want, report.Refusals[0].Why)
		}
	}
}

func TestCheckListsATestByTheFirstPartOfAPatternWithASlashAtCloseOutNoTestsToRun(t *testing.T) {
	report, out, parts := aCheckOfAcceptance(t, "1. go test ./features -run TestFeatures/idle_host passes", "TestFeatures")

	if len(report.Refusals) != 0 {
		t.Fatalf("expected no refusal, got %+v\n%s", report.Refusals, out)
	}
	if len(parts.ran) != 1 || parts.ran[0] != "go test ./features -list TestFeatures" {
		t.Errorf("expected the test listed by its own name, got %v", parts.ran)
	}
}
