package application_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// listingParts is a rig's command runner that answers a `go test -list` with
// the names of the tests it was given that hold the pattern, and records each
// command run.
type listingParts struct {
	tests []string
	ran   []string
	// linesFail fails each command line that is not a listing.
	linesFail bool
}

func (l *listingParts) Parts(string) []application.GatePart { return nil }

func (l *listingParts) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	l.ran = append(l.ran, command)
	words := strings.Fields(command)
	if !slices.Contains(words, "-list") {
		return application.Checked{Command: command, Passed: !l.linesFail}, nil
	}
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

// slottedListing is a rig's command runner whose listing takes one of the host's
// test-runner slots as rig.Checks' own run does, the listing itself answered by
// listingParts. What it says of the slots is rig.Checks' own.
type slottedListing struct {
	*rig.Checks
	list *listingParts
	runs *rig.TestRuns
}

func (s slottedListing) Parts(string) []application.GatePart { return nil }

func (s slottedListing) RunLine(ctx context.Context, name, dir, command string) (application.Checked, error) {
	release, err := s.runs.Take(ctx, "tests of "+name)
	if err != nil {
		return application.Checked{}, err
	}
	defer release()
	return s.list.RunLine(ctx, name, dir, command)
}

// listingClock is the clock of a check and of the waits for its host's slots: each
// poll of a wait passes on it and on no other. wall is how long the check is to
// wait before it gives up: a wait that gets there with nothing to end it is the
// Builder's call cut off.
type listingClock struct {
	mu    sync.Mutex
	at    time.Time
	start time.Time
	wall  time.Duration
	polls func(passed time.Duration)
}

func newListingClock(wall time.Duration) *listingClock {
	at := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
	return &listingClock{at: at, start: at, wall: wall}
}

func (c *listingClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *listingClock) passed() time.Duration { return c.now().Sub(c.start) }

func (c *listingClock) sleep(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
	if c.polls != nil {
		c.polls(c.passed())
		return ctx.Err()
	}
	if c.passed() >= c.wall {
		if ctx.Done() == nil {
			return errors.New("signal: terminated")
		}
		<-ctx.Done()
	}
	return ctx.Err()
}

// aSlottedListing is a host of one test-runner slot, and a rig whose package has
// the tests named. held is whether another story's run holds the slot, which
// free gives back.
func aSlottedListing(t *testing.T, clock *listingClock, held bool, tests ...string) (parts slottedListing, free func()) {
	t.Helper()
	runs := rig.NewTestRuns(t.TempDir(), 1, rig.WithTestRunsClock(clock.now, clock.sleep))
	free = func() {}
	if held {
		release, err := runs.Take(context.Background(), "tests of millwright for mw-other")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		free = release
	}
	return slottedListing{Checks: rig.NewChecks(rig.WithTestRuns(runs)), list: &listingParts{tests: tests}, runs: runs}, free
}

// tippedLanding is a landing whose story branch is at a known commit.
type tippedLanding struct{ *fakeRetryLanding }

func (tippedLanding) RefHead(context.Context, string, string) (string, error) {
	return "abc1234567890", nil
}

// aCheckWithItsGateKept is mw check of a story whose tests an earlier call
// passed at the tip, begun at the clock's start and kept to a call of budget.
func aCheckWithItsGateKept(t *testing.T, clock *listingClock, began time.Time, budget time.Duration, parts slottedListing, acceptance string, with ...func(*application.Check)) (application.CheckReport, string) {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	if err := tracker.SetAcceptance("mw-x.1", acceptance); err != nil {
		t.Fatal(err)
	}
	records := &mapRecords{}
	if _, err := records.PutRunFile(ctx, "mw-x.1", application.CheckTestsKeptFileName(1), "tip abc1234567890\nmake test\n"); err != nil {
		t.Fatal(err)
	}
	checks := &scriptedChecks{passes: []bool{true}}
	var out strings.Builder
	check := application.Check{
		Tracker: tracker, Landing: tippedLanding{&fakeRetryLanding{AheadCount: 1}}, Checks: checks,
		Parts: parts, Records: records, Host: "laptop", Remote: "origin",
		CallNow: clock.now, CallBegan: began, CallBudget: budget,
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  &out,
	}
	for _, set := range with {
		set(&check)
	}
	report, _ := check.Run(ctx, "mw-x.1")
	if checks.runs != 0 {
		t.Fatalf("expected the kept result of the tests, they ran %d time(s)", checks.runs)
	}
	return report, out.String()
}

func expectNotListed(t *testing.T, report application.CheckReport, out string, commands ...string) {
	t.Helper()
	if len(report.Refusals) != 0 {
		t.Fatalf("expected no refusal, got %+v\n%s", report.Refusals, out)
	}
	notes := strings.Join(report.Notes, "\n")
	for _, command := range commands {
		for _, want := range []string{"`" + command + "`", "not listed because the host's test-runner slots were taken", "the close-out lists them"} {
			if !strings.Contains(notes, want) {
				t.Errorf("expected a note to say %q, got %q", want, notes)
			}
		}
	}
}

// A check with its gate's result kept has nothing to run: a listing waits one
// minute for a slot and gives up inside the call (mw-gq6.2245).
func TestCheckGivesUpListingCriterionTestsInsideItsCall(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, true, "TestOther")

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. go test ./application -run TestNoSuchThing passes")

	expectNotListed(t, report, out, "go test ./application -run TestNoSuchThing")
	if got := clock.passed(); got != time.Minute {
		t.Errorf("expected the wait to end after one minute, it ended after %s", got)
	}
}

func TestCheckListsCriterionTestsWhenASlotIsFree(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, false, "TestOther")

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. go test ./application -run TestNoSuchThing passes")

	if len(report.Refusals) != 1 || report.Refusals[0].Reason != application.ReasonNoTestsToRun {
		t.Fatalf("expected one %s refusal, got %+v\n%s", application.ReasonNoTestsToRun, report.Refusals, out)
	}
	if len(parts.list.ran) != 1 || parts.list.ran[0] != "go test ./application -list TestNoSuchThing" {
		t.Errorf("expected the tests to be listed, got %v", parts.list.ran)
	}
}

func TestCheckWaitsOneBoundForAllTheCriteriaItLists(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, _ := aSlottedListing(t, clock, true)

	report, out := aCheckWithItsGateKept(t, clock, clock.start, application.CheckCallBudget, parts,
		"1. go test ./application -run TestOne passes\n2. go test ./domain -run TestTwo passes")

	expectNotListed(t, report, out, "go test ./application -run TestOne", "go test ./domain -run TestTwo")
	if got := clock.passed(); got != time.Minute {
		t.Errorf("expected one minute for both criteria, waited %s", got)
	}
}

func TestCheckListingWaitEndsWithTheCall(t *testing.T) {
	clock := newListingClock(20 * time.Second)
	parts, _ := aSlottedListing(t, clock, true)

	report, out := aCheckWithItsGateKept(t, clock, clock.start.Add(20*time.Second-application.CheckCallBudget), application.CheckCallBudget, parts,
		"1. go test ./application -run TestOne passes")

	expectNotListed(t, report, out, "go test ./application -run TestOne")
	if got := clock.passed(); got != 20*time.Second {
		t.Errorf("expected the wait to end with the 20s the call had left, waited %s", got)
	}
}

func TestCloseOutStillWaitsForASlotToListCriterionTests(t *testing.T) {
	clock := newListingClock(time.Minute)
	parts, free := aSlottedListing(t, clock, true, "TestOther")
	clock.polls = func(passed time.Duration) {
		if passed >= 5*time.Minute {
			free()
		}
	}
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	if err := tracker.SetAcceptance("mw-x.1", "1. go test ./application -run TestNoSuchThing passes"); err != nil {
		t.Fatal(err)
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	report, _ := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		GateParts: parts, Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")

	if !report.Refused || report.Reason != application.ReasonNoTestsToRun {
		t.Fatalf("expected a %s refusal, got %+v", application.ReasonNoTestsToRun, report)
	}
	if got := clock.passed(); got < 5*time.Minute {
		t.Errorf("expected the close-out to wait for the slot, waited %s", got)
	}
}
