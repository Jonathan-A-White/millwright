package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A session cannot count its own fuel, and a Haiku Tester guessed it: mw next
// records it from the result file, so the tester formula asks for none
// (mw-2zh33g.12).
func TestTheTesterFormulaAsksTheSessionForNoFuelLine(t *testing.T) {
	raw, err := os.ReadFile("../formulas/tester.formula.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), application.TesterFuelHeading) {
		t.Errorf("expected the tester formula to ask for no %q line, got:\n%s", application.TesterFuelHeading, raw)
	}
}

func TestReadTesterFindingsCountsBugAndTasteUpToTheFuelLine(t *testing.T) {
	for _, tc := range []struct {
		name       string
		text       string
		ok         bool
		bug, taste int
	}{
		{"none", "FINDINGS: none\nTester fuel: 9 tokens", true, 0, 0},
		{"none in bold", "**FINDINGS:** none", true, 0, 0},
		{"two", "Ran it.\n\nFINDINGS\n- [bug] Red after Back.\n  Shot: /tmp/a.png\n- [Taste] Jumps on rotate.\nTester fuel: 9 tokens\n- [bug] not a finding, after the fuel line", true, 1, 1},
		{"a heading", "## FINDINGS\n1. [bug] One.\n2. [bug] Two.", true, 2, 0},
		{"no heading", "The FINDINGS are in the other comment.", false, 0, 0},
	} {
		found, ok := application.ReadTesterFindings(tc.text)
		if ok != tc.ok || found.Bug != tc.bug || found.Taste != tc.taste {
			t.Errorf("%s: got %+v, %v; want %d bug, %d taste, %v", tc.name, found, ok, tc.bug, tc.taste, tc.ok)
		}
	}
}

// The Tested mail mw-f7xsy4 said "0 findings (0 bug, 0 taste)" over a held line
// naming mw-5r3p30.566: the newest FINDINGS was a correction with no tag, and the
// count never looked at the stories held (mw-gq6.555).
func TestTesterFindingsCountTheStoriesHeldThatNoTagCounted(t *testing.T) {
	for _, tc := range []struct {
		name, text, split string
	}{
		{"a correction holding a story", "FINDINGS correction: re-run on origin/main, still on main: yes\n  held: mw-e.10", "1 finding (0 bug, 0 taste, 1 not tagged)"},
		{"the same story named twice", "FINDINGS correction: re-run.\n  held: mw-e.10\n  held: mw-e.10", "1 finding (0 bug, 0 taste, 1 not tagged)"},
		{"two held, one tagged", "FINDINGS\n- [bug] One.\n  held: mw-e.10, mw-e.11", "2 findings (1 bug, 0 taste, 1 not tagged)"},
		{"each held story tagged", "FINDINGS\n- [bug] One.\n  held: mw-e.10\n- [taste] Two.\n  held: mw-e.11", "2 findings (1 bug, 1 taste)"},
		{"a bullet dot", "FINDINGS\n\u2022 [bug] One.\n  held: mw-e.10", "1 finding (1 bug, 0 taste)"},
		{"none held", "FINDINGS: none", "0 findings (0 bug, 0 taste)"},
	} {
		found, ok := application.ReadTesterFindings(tc.text)
		if !ok {
			t.Fatalf("%s: expected the FINDINGS to be read", tc.name)
		}
		if got := found.Split(); got != tc.split {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.split)
		}
	}
}

func TestATesterTrialIsOnForItsRigsUntilItsUntil(t *testing.T) {
	until := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	trial := application.TesterTrial{Rigs: []string{"lampas"}, Until: until, Model: domain.ModelSonnet, Effort: domain.EffortHigh}
	if !trial.On("lampas", until.Add(-time.Minute)) {
		t.Error("expected a lampas landing a minute before until to be in the trial")
	}
	if trial.On("lampas", until) || trial.On("millwright", until.Add(-time.Hour)) {
		t.Error("expected a landing at until, or on a rig not listed, to be outside the trial")
	}
	if (application.TesterTrial{}).On("lampas", until) {
		t.Error("expected no trial to take any landing")
	}
}

func TestATesterStoryNamesTheLandedStoryOnItsOwnLine(t *testing.T) {
	d := application.StoryDetail{Description: "Landed story: mw-l.1 (landed on main of lampas at abc1234)\n\nDrive it."}
	if got := application.TesterLanded(d); got != "mw-l.1" {
		t.Errorf("expected mw-l.1, got %q", got)
	}
	if !application.IsTesterStory(application.StoryDetail{Labels: []string{"tester"}}) ||
		!application.IsTesterStory(application.StoryDetail{Story: domain.Story{Overrides: domain.Path{Formula: "tester"}}}) ||
		application.IsTesterStory(application.StoryDetail{}) {
		t.Error("expected a story labelled tester, or worked by the tester formula, and only those, to be a Tester story")
	}
}

func testerEpic(t *testing.T) (*apptest.FakeTracker, *apptest.FakeEpicRules) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{Rig: "lampas"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Build it"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.2", Title: "Show it"})
	if err := tracker.SetLabels("mw-e.2", application.LabelDemo); err != nil {
		t.Fatal(err)
	}
	tracker.Needs("mw-e.2", "mw-e.1")
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.3", Title: "Test: Build it"})
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{LastStoryLabels: []string{"demo"}})
	return tracker, rules
}

func needsOf(t *testing.T, tracker *apptest.FakeTracker, id string) []string {
	t.Helper()
	epic, err := tracker.ShowEpic(context.Background(), "mw-e")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range epic.Stories {
		if s.Story.ID == id {
			return s.Needs
		}
	}
	t.Fatalf("no story %s in the epic", id)
	return nil
}

func TestATesterStoryFiledUnderAnEpicIsANeedOfItsOpenDemo(t *testing.T) {
	tracker, rules := testerEpic(t)
	notes := application.HoldDemosForTester(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3")
	if len(notes) != 0 {
		t.Errorf("expected no notes, got %q", notes)
	}
	needs := needsOf(t, tracker, "mw-e.2")
	if !slices.Contains(needs, "mw-e.3") || !slices.Contains(needs, "mw-e.1") {
		t.Errorf("expected the demo to wait on mw-e.1 and the Tester mw-e.3, got %q", needs)
	}
}

func TestADemoAlreadyInProgressOrClosedGetsNoNewNeedAndANote(t *testing.T) {
	for _, status := range []string{apptest.StatusInProgress, apptest.StatusClosed} {
		tracker, rules := testerEpic(t)
		if err := tracker.SetStatus("mw-e.2", status); err != nil {
			t.Fatal(err)
		}
		notes := application.HoldDemosForTester(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3")
		if needs := needsOf(t, tracker, "mw-e.2"); slices.Contains(needs, "mw-e.3") {
			t.Errorf("%s: the demo should not wait on the Tester, got %q", status, needs)
		}
		if len(notes) != 1 || !strings.Contains(notes[0], "mw-e.2") || !strings.Contains(notes[0], status) {
			t.Errorf("%s: expected one note naming the demo and its status, got %q", status, notes)
		}
	}
}

func TestAnEpicWithNoDemoStoryTakesTheTesterWithoutANote(t *testing.T) {
	tracker, rules := testerEpic(t)
	if err := tracker.SetLabels("mw-e.2"); err != nil {
		t.Fatal(err)
	}
	if notes := application.HoldDemosForTester(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3"); len(notes) != 0 {
		t.Errorf("expected no notes, got %q", notes)
	}
	if notes := application.HoldDemosForTester(context.Background(), tracker, nil, "lampas", "mw-e", "mw-e.3"); len(notes) != 0 {
		t.Errorf("expected no notes without rules, got %q", notes)
	}
}

func TestADemoThatCannotBeHeldLeavesANote(t *testing.T) {
	tracker, rules := testerEpic(t)
	rules.Err = errors.New("no vault")
	notes := application.HoldDemosForTester(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3")
	if len(notes) != 1 || !strings.Contains(notes[0], "no vault") {
		t.Errorf("expected one note carrying the failure, got %q", notes)
	}
}

func testerFormulaSteps(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("../formulas/tester.formula.json")
	if err != nil {
		t.Fatal(err)
	}
	var formula struct {
		Steps []struct {
			ID          string `json:"id"`
			Description string `json:"description"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &formula); err != nil {
		t.Fatal(err)
	}
	steps := map[string]string{}
	for _, s := range formula.Steps {
		steps[s.ID] = s.Description
	}
	return steps
}

func TestTheTesterFormulaChecksEachFindingOnMainsHeadAndMarksIt(t *testing.T) {
	steps := testerFormulaSteps(t)
	main, ok := steps["main"]
	if !ok {
		t.Fatal("expected the tester formula to have a 'main' step")
	}
	for _, want := range []string{
		"git worktree add --detach",
		"/tmp/tester-{{story}}/main",
		"target branch",
		"re-run",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("expected the 'main' step to say %q, got %q", want, main)
		}
	}
	findings := steps["findings"]
	for _, want := range []string{"still on main: yes", "still on main: no (<version>)"} {
		if !strings.Contains(findings, want) {
			t.Errorf("expected the 'findings' step to carry the mark %q, got %q", want, findings)
		}
	}
}

func TestTheTesterFormulaStillCommitsNothingAndRemovesBothScratchWorktrees(t *testing.T) {
	steps := testerFormulaSteps(t)
	if !strings.Contains(steps["serve"], "git worktree remove") {
		t.Errorf("expected the 'serve' step to remove its scratch worktree, got %q", steps["serve"])
	}
	main := steps["main"]
	for _, want := range []string{"git worktree remove", "commits nothing"} {
		if !strings.Contains(main, want) {
			t.Errorf("expected the 'main' step to say %q, got %q", want, main)
		}
	}
	if !strings.Contains(steps["findings"], "commits nothing") {
		t.Errorf("expected the 'findings' step to say the Tester commits nothing, got %q", steps["findings"])
	}
}

func TestTheTesterFormulaFilesEachFindingStillOnMainAsAHeldStoryAndListsTheIds(t *testing.T) {
	steps := testerFormulaSteps(t)
	file, ok := steps["file"]
	if !ok {
		t.Fatal("expected the tester formula to have a 'file' step")
	}
	for _, want := range []string{
		"mw tester file {{story}}",
		"still on main: yes",
		"HELD",
		"PROVISIONAL (Tester's suggestion; Mayor to confirm)",
		"duplicate",
		"VISION.md",
		"stays the Mayor's",
		"commits nothing",
		"--class <slug>",
		"mw errors list",
		"leave --class off",
	} {
		if !strings.Contains(file, want) {
			t.Errorf("expected the 'file' step to say %q, got %q", want, file)
		}
	}
	findings := steps["findings"]
	for _, want := range []string{"held: <id>", "duplicate of: <id>", "joined: <id>", "not filed: <reason>"} {
		if !strings.Contains(findings, want) {
			t.Errorf("expected the 'findings' step to carry %q, got %q", want, findings)
		}
	}
}

func TestTheTesterFormulaFilesBetweenMainAndFindings(t *testing.T) {
	raw, err := os.ReadFile("../formulas/tester.formula.json")
	if err != nil {
		t.Fatal(err)
	}
	var formula struct {
		Steps []struct {
			ID        string   `json:"id"`
			DependsOn []string `json:"depends_on"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &formula); err != nil {
		t.Fatal(err)
	}
	after := map[string][]string{}
	for _, s := range formula.Steps {
		after[s.ID] = s.DependsOn
	}
	if !slices.Equal(after["file"], []string{"main"}) || !slices.Equal(after["findings"], []string{"file"}) {
		t.Errorf("expected file to follow main and findings to follow file, got %v", after)
	}
}

// mw-gq6.409: a server a Tester starts is stopped before its scratch worktree
// is taken away, so that it does not outlive the session and hold its port.
func TestTheTesterFormulaStopsTheServerBeforeRemovingTheWorktree(t *testing.T) {
	steps := testerFormulaSteps(t)
	for _, id := range []string{"serve", "main"} {
		step := steps[id]
		stop, remove := strings.Index(step, "Stop the server"), strings.Index(step, "git worktree remove")
		if stop < 0 || remove < 0 || stop > remove {
			t.Errorf("expected the %q step to say to stop the server before 'git worktree remove', got %q", id, step)
		}
	}
}

// timedOutLastStoryTracker is a tracker whose AddBlocker fails its first tries
// with a passing fault, as bd's does when the cycle check's read times out
// (mw-gq6.1865), and then works.
type timedOutLastStoryTracker struct {
	*apptest.FakeTracker
	failures int
	tries    int
}

func (s *timedOutLastStoryTracker) AddBlocker(ctx context.Context, blocked, blocker string) error {
	s.tries++
	if s.tries <= s.failures {
		return errors.New("invalid dependency: failed to check for dependency cycle: read tcp 10.0.0.2:3307: i/o timeout")
	}
	return s.FakeTracker.AddBlocker(ctx, blocked, blocker)
}

func TestTesterLastStoryWaitRetriesPassingFault(t *testing.T) {
	base, rules := testerEpic(t)
	tracker := &timedOutLastStoryTracker{FakeTracker: base, failures: 1}
	var pauses int

	line, notes := application.KeepDemoLastPausing(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3",
		func(context.Context, time.Duration) error { pauses++; return nil })
	if len(notes) != 0 {
		t.Errorf("expected no notes after the retry, got %q", notes)
	}
	if !strings.Contains(line, "mw-e.2") || !strings.Contains(line, "mw-e.3") {
		t.Errorf("expected the line to say the demo now waits on the Tester, got %q", line)
	}
	if pauses != 1 || tracker.tries != 2 {
		t.Errorf("expected one pause and 2 tries, got %d pauses and %d tries", pauses, tracker.tries)
	}
	if needs := needsOf(t, base, "mw-e.2"); !slices.Contains(needs, "mw-e.3") {
		t.Errorf("expected the demo waiting on mw-e.3, got %q", needs)
	}
}

func TestTesterLastStoryWaitStillNotesAPassingFaultThatNeverClears(t *testing.T) {
	base, rules := testerEpic(t)
	tracker := &timedOutLastStoryTracker{FakeTracker: base, failures: 1 << 30}

	_, notes := application.KeepDemoLastPausing(context.Background(), tracker, rules, "lampas", "mw-e", "mw-e.3",
		func(context.Context, time.Duration) error { return nil })
	if len(notes) != 1 || !strings.Contains(notes[0], "mw-e.2") || !strings.Contains(notes[0], "i/o timeout") {
		t.Errorf("expected one note naming the demo and the timeout, got %q", notes)
	}
	if tracker.tries != application.WaitTries {
		t.Errorf("expected %d tries, got %d", application.WaitTries, tracker.tries)
	}
}
