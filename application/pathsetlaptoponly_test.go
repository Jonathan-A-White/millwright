package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// aLaptopOnlyStory is a lampas story whose acceptance and description are given, in
// an epic that pins no host, and the rig's file naming the terms of a story only
// the Laptop can run (mw-gq6.1877).
func aLaptopOnlyStory(t *testing.T, acceptance, description string) (*apptest.FakeTracker, *apptest.FakeEpicRules) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	tracker.AddEpic("mw-u2w", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh})
	tracker.AddStory("mw-u2w", domain.Story{ID: "mw-u2w.1", Title: "sibling", Overrides: domain.Path{Formula: "tdd-feature", Host: "laptop"}})
	tracker.AddStory("mw-u2w", domain.Story{ID: "mw-u2w.2", Title: "target"})
	if err := tracker.SetAcceptance("mw-u2w.2", acceptance); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetDescription("mw-u2w.2", description); err != nil {
		t.Fatal(err)
	}
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{LaptopOnlyTerms: []string{"lxx:rechoose", "lxx:ship", "lxx:twins", "data/raw"}})
	return tracker, rules
}

func TestPathSetRefusesHostAutoForAStoryWhoseAcceptanceNamesALaptopOnlyTerm(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. npm run lxx:rechoose -- --book gen prints the table", "")
	writes := tracker.Writes()
	_, err := application.PathSet{Tracker: tracker, Rules: rules}.Run(context.Background(), "mw-u2w.2", "", []string{"model=sonnet"})
	if err == nil {
		t.Fatal("a story naming lxx:rechoose with no host was released to host=auto")
	}
	for _, want := range []string{"lxx:rechoose", "host=laptop host_why=", "nothing was written"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	if tracker.Writes() != writes {
		t.Error("a refused path set wrote something")
	}
}

func TestPathSetRefusesAnAutoHostCopiedFromASiblingWithNoWhyForALaptopOnlyTerm(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. it builds", "Runs lxx:ship on the book.")
	_, err := application.PathSet{Tracker: tracker, Rules: rules}.Run(context.Background(), "mw-u2w.2", "mw-u2w.1", nil)
	if err == nil || !strings.Contains(err.Error(), "lxx:ship") {
		t.Fatalf("want a refusal naming lxx:ship from the description, got %v", err)
	}
}

func TestPathSetRefusesAnExplicitHostAutoForALaptopOnlyTerm(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. lxx:twins passes", "")
	_, err := application.PathSet{Tracker: tracker, Rules: rules}.Run(context.Background(), "mw-u2w.2", "", []string{"host=auto"})
	if err == nil || !strings.Contains(err.Error(), "lxx:twins") {
		t.Fatalf("want a refusal naming lxx:twins, got %v", err)
	}
}

func TestPathSetRefusesALaptopPinWithNoWhyForALaptopOnlyTerm(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. lxx:twins passes", "")
	_, err := application.PathSet{Tracker: tracker, Rules: rules}.Run(context.Background(), "mw-u2w.2", "", []string{"host=laptop"})
	if err == nil || !strings.Contains(err.Error(), "host_why") {
		t.Fatalf("a pin with no host_why is moved to auto by dispatch; want a refusal naming host_why, got %v", err)
	}
}

func TestPathSetReleasesALaptopOnlyStoryPinnedWithItsWhy(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. npm run lxx:rechoose prints the table", "")
	if _, err := (application.PathSet{Tracker: tracker, Rules: rules}).Run(context.Background(), "mw-u2w.2", "",
		[]string{"host=laptop", "host_why=x"}); err != nil {
		t.Fatalf("a story pinned with its why was refused: %v", err)
	}
	detail, _ := tracker.ShowStory(context.Background(), "mw-u2w.2")
	if got := detail.Merged(); got.Host != "laptop" || got.HostWhy != "x" {
		t.Errorf("want host=laptop host_why=x, got host=%q host_why=%q", got.Host, got.HostWhy)
	}
}

func TestPathSetLetsAStoryAlreadyPinnedWithItsWhyHaveAnotherKeySet(t *testing.T) {
	tracker, rules := aLaptopOnlyStory(t, "1. npm run lxx:ship", "")
	if _, err := (application.PathSet{Tracker: tracker, Rules: rules}).Run(context.Background(), "mw-u2w.2", "",
		[]string{"host=laptop", "host_why=cache"}); err != nil {
		t.Fatal(err)
	}
	if _, err := (application.PathSet{Tracker: tracker, Rules: rules}).Run(context.Background(), "mw-u2w.2", "", []string{"model=sonnet"}); err != nil {
		t.Fatalf("a pinned story with its why was refused a model: %v", err)
	}
}

func TestPathSetSaysNothingOfALaptopOnlyTermWhereNoneIsNamed(t *testing.T) {
	for name, c := range map[string]struct {
		acceptance string
		rig        string
	}{
		"no term in the story":           {"1. go test ./... passes", "lampas"},
		"a rig that names no such terms": {"1. npm run lxx:rechoose", "millwright"},
	} {
		tracker, rules := aLaptopOnlyStory(t, c.acceptance, "")
		if c.rig != "lampas" {
			rules.Require("lampas", domain.EpicRequirements{})
		}
		if _, err := (application.PathSet{Tracker: tracker, Rules: rules}).Run(context.Background(), "mw-u2w.2", "", []string{"model=sonnet"}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// aLaptopOnlyPlan is a plan of one lampas story whose acceptance and host are
// given, in an epic that pins no host (mw-gq6.1879).
func aLaptopOnlyPlan(acceptance, host, hostWhy string) domain.Plan {
	return domain.Plan{
		Epic: domain.PlanEpic{
			Key: "e", Title: "Lampas", Success: "It runs.",
			Defaults: domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude,
				Model: domain.ModelSonnet, Effort: domain.EffortHigh, Formula: "tdd-feature"},
		},
		Stories: []domain.PlanStory{{Key: "s", Title: "the rechoose", Acceptance: acceptance, Estimate: 30,
			Overrides: domain.Path{Host: host, HostWhy: hostWhy}}},
	}
}

func TestFileRefusesHostAutoForALaptopOnlyTerm(t *testing.T) {
	for name, host := range map[string]string{"no host": "", "host=auto": "auto"} {
		tracker := apptest.NewFakeTracker()
		tracker.AddFormula("tdd-feature")
		_, rules := aLaptopOnlyStory(t, "", "")
		plan := aLaptopOnlyPlan("1. npm run lxx:rechoose -- --book gen prints the table\nExpect: none, because a test plan", host, "")
		_, err := application.File{Tracker: tracker, Rules: rules}.Run(context.Background(), plan)
		if err == nil {
			t.Fatalf("%s: a story naming lxx:rechoose was filed host=auto", name)
		}
		for _, want := range []string{"lxx:rechoose", "host=laptop host_why=", "story s"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal lacks %q: %v", name, want, err)
			}
		}
		if tracker.Writes() != 0 {
			t.Errorf("%s: a refused plan wrote %d things", name, tracker.Writes())
		}
	}
}

func TestFileRefusesALaptopPinWithNoWhyForALaptopOnlyTerm(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, rules := aLaptopOnlyStory(t, "", "")
	plan := aLaptopOnlyPlan("1. lxx:ship passes\nExpect: none, because a test plan", "laptop", "")
	_, err := application.File{Tracker: tracker, Rules: rules}.Run(context.Background(), plan)
	if err == nil || !strings.Contains(err.Error(), "host_why") {
		t.Fatalf("want a refusal naming host_why, got %v", err)
	}
}

func TestFileFilesALaptopOnlyStoryPinnedWithItsWhy(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, rules := aLaptopOnlyStory(t, "", "")
	plan := aLaptopOnlyPlan("1. lxx:ship passes\nExpect: none, because a test plan", "laptop", "the Morpheus cache")
	if _, err := (application.File{Tracker: tracker, Rules: rules}).Run(context.Background(), plan); err != nil {
		t.Fatalf("a story pinned with its why was refused: %v", err)
	}
}

func TestFileSaysNothingOfALaptopOnlyTermWhereNoneIsNamed(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, rules := aLaptopOnlyStory(t, "", "")
	plan := aLaptopOnlyPlan("1. go test ./... passes\nExpect: none, because a test plan", "", "")
	if _, err := (application.File{Tracker: tracker, Rules: rules}).Run(context.Background(), plan); err != nil {
		t.Fatalf("a story naming no term was refused: %v", err)
	}
}

// A Tester's finding is filed held and is not lost to a refusal, so one that
// names a laptop-only term and is filed host=auto is said to need its pin on the
// note lines (mw-gq6.1879).
func TestATesterFindingNamingALaptopOnlyTermIsFiledWithANoteToPinIt(t *testing.T) {
	tracker, rules := testerFileEpic(t)
	rules.Require("lampas", domain.EpicRequirements{LastStoryLabels: []string{"demo"}, LaptopOnlyTerms: []string{"lxx:rechoose"}})
	finding := testerFinding()
	finding.Acceptance = "npm run lxx:rechoose -- --book gen prints the table\nSweep: the other lxx scripts"
	filed, err := application.TesterFiler{Tracker: tracker, Rules: rules}.File(context.Background(), "mw-e.2", finding)
	if err != nil || filed.ID == "" {
		t.Fatalf("the finding was not filed: %+v, %v", filed, err)
	}
	var said string
	for _, note := range filed.Notes {
		if strings.Contains(note, "lxx:rechoose") && strings.Contains(note, "host=laptop host_why=") && strings.Contains(note, filed.ID) {
			said = note
		}
	}
	if said == "" {
		t.Errorf("want a note naming lxx:rechoose and host=laptop host_why= for %s, got %q", filed.ID, filed.Notes)
	}
}

// mw-gq6.1883: an approved plan releases each story it filed except one that is
// host=auto (or pinned with no host_why) and names a laptop-only term of its rig,
// which stays held and is named, as mw release and mw release-paced leave it. The
// rig's file gains the term while the plan waits for its approval, so the filing
// check passed and only the release can say it.
func TestFileKeepsALaptopOnlyStoryOnHostAutoHeld(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, rules := aLaptopOnlyStory(t, "", "")
	rules.Require("lampas", domain.EpicRequirements{})
	plan := aLaptopOnlyPlan("1. npm run lxx:rechoose -- --book gen prints the table\nExpect: none, because a test plan", "auto", "")
	var out strings.Builder

	filed, err := application.File{
		Tracker: tracker, Rules: rules, Out: &out,
		Approve: func(context.Context, application.FiledPlan) (bool, error) {
			rules.Require("lampas", domain.EpicRequirements{LaptopOnlyTerms: []string{"lxx:rechoose"}})
			return true, nil
		},
	}.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}

	id := filed.Stories[0].ID
	if got := statusOf(t, tracker, id); got != application.StatusHeld {
		t.Errorf("expected %s left held, it is %s", id, got)
	}
	if len(filed.Kept) != 1 || filed.Kept[0] != id {
		t.Errorf("expected %s among the stories kept, got %v", id, filed.Kept)
	}
	for _, said := range []string{id, "lxx:rechoose", "host=laptop host_why=", "skipped"} {
		if !strings.Contains(out.String(), said) {
			t.Errorf("expected the output to say %q, got:\n%s", said, out.String())
		}
	}
}

// mw-ziz1ngu: a plan's story carries its host_why as its own key, the key mw file
// --check tells it to add, and the plan reader takes it.
func TestFileCheckTakesAHostWhyFromAPlan(t *testing.T) {
	written := func(storyKeys string) []byte {
		return []byte(`{"epic":{"key":"e","title":"Lampas","success_criteria":"It runs.",` +
			`"defaults":{"rig":"lampas","branch":"main","harness":"claude","model":"sonnet","effort":"high","formula":"tdd-feature"}},` +
			`"stories":[{"key":"s","title":"the rechoose","estimate":30,` +
			`"acceptance":"1. npm run lxx:rechoose prints the table\nExpect: none, because a test plan",` +
			`"path":{"host":"laptop"}` + storyKeys + `}]}`)
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, rules := aLaptopOnlyStory(t, "", "")

	plan, err := domain.ParsePlan(written(`,"host_why":"the Morpheus cache"`))
	if err != nil {
		t.Fatalf("the plan reader refused a story's host_why: %v", err)
	}
	if err := (application.File{Tracker: tracker, Rules: rules, Out: &strings.Builder{}}).Check(context.Background(), plan); err != nil {
		t.Fatalf("mw file --check refused a laptop-only story pinned with its host_why: %v", err)
	}
	filed, err := application.File{Tracker: tracker, Rules: rules, Out: &strings.Builder{}}.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	if got := tracker.Metadata(filed.Stories[0].ID)["host_why"]; got != "the Morpheus cache" {
		t.Errorf("expected the story filed with host_why %q, got %q", "the Morpheus cache", got)
	}

	// Without it the check still refuses, naming the key to add.
	bare, err := domain.ParsePlan(written(``))
	if err != nil {
		t.Fatal(err)
	}
	err = application.File{Tracker: tracker, Rules: rules, Out: &strings.Builder{}}.Check(context.Background(), bare)
	if err == nil || !strings.Contains(err.Error(), "host_why") {
		t.Errorf("expected a refusal naming host_why for a pin with none, got %v", err)
	}
}
