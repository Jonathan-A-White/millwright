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
