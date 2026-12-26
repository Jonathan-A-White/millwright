package application_test

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

const changelogLine = "check the changelog"

// changelogRules are the rules of a rig that raises a version, keeps a
// changelog and checks it with changelogLine.
func changelogRules() *apptest.FakeEpicRules {
	rules := apptest.NewFakeEpicRules()
	rules.Require("millwright", domain.EpicRequirements{
		VersionFiles: []string{"package.json"}, ChangelogFiles: []string{"CHANGELOG.md"}, ChangelogCheck: changelogLine,
	})
	return rules
}

func withChangelogRules(k *application.Check) { k.Rules = changelogRules() }

func expectChangelogCheckNotRun(t *testing.T, report application.CheckReport, out string) {
	t.Helper()
	if len(report.Refusals) != 0 {
		t.Fatalf("expected no refusal, got %+v\n%s", report.Refusals, out)
	}
	notes := strings.Join(report.Notes, "\n")
	for _, want := range []string{"`" + changelogLine + "`", "not run because the host's test-runner slots were taken", "the close-out runs it"} {
		if !strings.Contains(notes, want) {
			t.Errorf("expected a note to say %q, got %q", want, notes)
		}
	}
}

// A check with its gate's result kept and every slot taken gives the changelog
// check up after one minute, inside its call (mw-gq6.2270).
func TestCheckGivesUpTheChangelogCheckInsideItsCall(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, true)

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. The page shows the total", withChangelogRules)

	expectChangelogCheckNotRun(t, report, out)
	if got := clock.passed(); got != time.Minute {
		t.Errorf("expected the wait to end after one minute, it ended after %s", got)
	}
	if ran := parts.list.ran; len(ran) != 0 {
		t.Errorf("expected nothing to be run without a slot, got %v", ran)
	}
	if !strings.Contains(out, "before the changelog check") {
		t.Errorf("expected the check to say what it waits before, got %s", out)
	}
}

func TestCheckRunsTheChangelogCheckWhenASlotIsFree(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, false)
	parts.list.linesFail = true

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. The page shows the total", withChangelogRules)

	if len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonTestsFail {
		t.Fatalf("expected one %s refusal, got %+v\n%s", application.ReasonTestsFail, report.Refusals, out)
	}
	if !slices.Contains(parts.list.ran, changelogLine) {
		t.Errorf("expected the changelog check to be run, got %v", parts.list.ran)
	}
}

func TestCheckWaitsOneBoundForTheChangelogCheckAndTheListing(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, true)

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. go test ./application -run TestOne passes", withChangelogRules)

	expectChangelogCheckNotRun(t, report, out)
	expectNotListed(t, report, out, "go test ./application -run TestOne")
	if got := clock.passed(); got != application.ListingSlotWait {
		t.Errorf("expected %s for both together, waited %s", application.ListingSlotWait, got)
	}
}

func TestCheckChangelogWaitEndsWithTheCall(t *testing.T) {
	clock := newListingClock(20 * time.Second)
	parts, _ := aSlottedListing(t, clock, true)

	report, out := aCheckWithItsGateKept(t, clock, clock.start.Add(20*time.Second-application.CheckCallBudget), application.CheckCallBudget, parts,
		"1. The page shows the total", withChangelogRules)

	expectChangelogCheckNotRun(t, report, out)
	if got := clock.passed(); got != 20*time.Second {
		t.Errorf("expected the wait to end with the 20s the call had left, waited %s", got)
	}
}

func TestCloseOutStillWaitsForASlotForTheChangelogCheckAndRefusesOnItsFailure(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, free := aSlottedListing(t, clock, true)
	parts.list.linesFail = true
	clock.polls = func(passed time.Duration) {
		if passed >= 5*time.Minute {
			free()
		}
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}

	report, _ := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		GateParts: parts, Rules: changelogRules(), Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if !report.Refused || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a %s refusal, got %+v", application.ReasonTestsFail, report)
	}
	if got := clock.passed(); got < 5*time.Minute {
		t.Errorf("expected the close-out to wait for the slot, waited %s", got)
	}
}
