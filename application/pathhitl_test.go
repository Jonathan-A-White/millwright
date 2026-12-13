package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1975: a Builder story filed from a hitl bead carried the hitl label,
// and dispatch held it for the Governor with nothing at release saying why.

const hitlRemoval = "bd update mw-gq6.2 --remove-label hitl"

// aHitlBuilderStory is the releasing rig's held story mw-gq6.2 (rig and branch
// from its epic) carrying the labels given.
func aHitlBuilderStory(t *testing.T, labels ...string) (*apptest.FakeTracker, *apptest.FakeEpicRules) {
	t.Helper()
	tracker, rules := aReleasingRig(t)
	if len(labels) > 0 {
		if err := tracker.SetLabels("mw-gq6.2", labels...); err != nil {
			t.Fatal(err)
		}
	}
	return tracker, rules
}

func TestPathSetReleaseHitlBuilder(t *testing.T) {
	// mw release of the one story: released all the same, and said.
	tracker, _ := aHitlBuilderStory(t, "hitl")
	var out strings.Builder
	if _, err := (application.Release{Tracker: tracker, Out: &out}).Run(context.Background(), "mw-gq6.2"); err != nil {
		t.Fatalf("a warning only, got %v", err)
	}
	for _, want := range []string{"mw-gq6.2", "hitl", "Governor", hitlRemoval} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the release lacks %q:\n%s", want, out.String())
		}
	}
	if detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.2"); detail.Held() {
		t.Error("mw release kept the story held: it only warns")
	}

	// mw release of the epic says it for each released story that carries it.
	tracker, _ = aHitlBuilderStory(t, "hitl")
	out.Reset()
	if _, err := (application.Release{Tracker: tracker, Out: &out}).Run(context.Background(), "mw-gq6"); err != nil {
		t.Fatalf("releasing the epic: %v", err)
	}
	if !strings.Contains(out.String(), hitlRemoval) {
		t.Errorf("the epic's release lacks %q:\n%s", hitlRemoval, out.String())
	}
}

func TestPathSetReleaseHitlKeptHeld(t *testing.T) {
	tracker, rules := aHitlBuilderStory(t, "hitl")
	printed := setPathAfter(t, tracker, rules)

	if got := statusOf(t, tracker, "mw-gq6.2"); got != application.StatusHeld {
		t.Errorf("expected the story kept held on a release_on_path rig, got %s", got)
	}
	for _, want := range []string{"held: mw-gq6.2", "hitl", "Governor", hitlRemoval} {
		if !strings.Contains(printed, want) {
			t.Errorf("the held: line lacks %q:\n%s", want, printed)
		}
	}
	if strings.Contains(printed, application.ReleasedOnPathSet) {
		t.Errorf("the story was said released:\n%s", printed)
	}

	// With the label off, the next path set releases it.
	if err := tracker.RemoveLabel(context.Background(), "mw-gq6.2", "hitl"); err != nil {
		t.Fatal(err)
	}
	printed = setPathAfter(t, tracker, rules)
	if got := statusOf(t, tracker, "mw-gq6.2"); got == application.StatusHeld {
		t.Errorf("expected the story released once the label is off:\n%s", printed)
	}
}

func TestPathSetReleaseNoHitlLabelSaysNothingNew(t *testing.T) {
	tracker, _ := aHitlBuilderStory(t)
	var out strings.Builder
	if _, err := (application.Release{Tracker: tracker, Out: &out}).Run(context.Background(), "mw-gq6.2"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "hitl") {
		t.Errorf("a story with no hitl label was told of it:\n%s", out.String())
	}
	tracker, rules := aHitlBuilderStory(t)
	if printed := setPathAfter(t, tracker, rules); strings.Contains(printed, "hitl") {
		t.Errorf("a story with no hitl label was told of it:\n%s", printed)
	}
}

func TestPathSetReleaseHitlTodoIsNoBuilderStory(t *testing.T) {
	tracker, _ := aHitlBuilderStory(t, application.LabelHitlTodo)
	var out strings.Builder
	if _, err := (application.Release{Tracker: tracker, Out: &out}).Run(context.Background(), "mw-gq6.2"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "remove-label") {
		t.Errorf("a To do card was told to drop its label:\n%s", out.String())
	}
}
