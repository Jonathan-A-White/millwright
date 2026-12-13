package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// parentPlan is twoStoryPlan with an epic block that gives only the default path,
// as a plan filed under an epic that exists already has it (mw-gq6.1831).
func parentPlan() domain.Plan {
	plan := twoStoryPlan()
	plan.Epic = domain.PlanEpic{Defaults: plan.Epic.Defaults}
	return plan
}

// aParentEpic is a tracker that holds one epic, mw-parent, whose own defaults are
// not the plan's: each story must carry its path itself.
func aParentEpic() *apptest.FakeTracker {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	tracker.AddEpic("mw-parent", domain.Path{})
	tracker.DescribeEpic("mw-parent", "An epic filed by hand", apptest.StatusOpen, 2)
	return tracker
}

func TestAPlanFiledUnderAParentCreatesNoEpicAndCarriesItsPathOnEachStory(t *testing.T) {
	tracker := aParentEpic()
	out := &strings.Builder{}

	filed, err := application.File{Tracker: tracker, Parent: "mw-parent", Out: out}.Run(context.Background(), parentPlan())
	if err != nil {
		t.Fatalf("filing under the parent: %v\n%s", err, out)
	}
	if got := tracker.Epics(); len(got) != 1 || got[0] != "mw-parent" {
		t.Errorf("expected no epic created beside mw-parent, got %v", got)
	}
	if filed.EpicID != "mw-parent" || len(filed.Stories) != 2 {
		t.Fatalf("expected two stories filed under mw-parent, got %+v", filed)
	}
	want := map[string]string{"rig": "millwright", "branch": "main", "harness": "claude", "model": "opus", "effort": "high", "formula": "tdd-feature", "host": "vps"}
	for _, story := range filed.Stories {
		if !strings.HasPrefix(story.ID, "mw-parent.") {
			t.Errorf("expected %s to be a child of mw-parent", story.ID)
		}
		detail, err := tracker.ShowStory(context.Background(), story.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.EpicID != "mw-parent" || detail.Status != apptest.StatusDeferred {
			t.Errorf("expected %s held under mw-parent, got epic %q status %q", story.ID, detail.EpicID, detail.Status)
		}
		meta := tracker.Metadata(story.ID)
		for key, value := range want {
			if meta[key] != value {
				t.Errorf("%s: expected metadata %s=%s, got %q (all: %v)", story.ID, key, value, meta[key], meta)
			}
		}
	}
	if !strings.Contains(out.String(), "mw release mw-parent.1") {
		t.Errorf("expected the report to name each story to release, not the whole epic, got:\n%s", out)
	}
}

func TestAStoryMayWaitOnABeadOutsideThePlanWhenFiledUnderAParent(t *testing.T) {
	tracker := aParentEpic()
	tracker.AddStory("mw-parent", domain.Story{ID: "mw-design", Title: "The design"})
	plan := parentPlan()
	plan.Stories[0].Needs = []string{"mw-design"}

	filed, err := application.File{Tracker: tracker, Parent: "mw-parent"}.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("filing under the parent: %v", err)
	}
	module, gateway := filed.Stories[0].ID, filed.Stories[1].ID
	got, err := tracker.ShowStory(context.Background(), module)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Needs) != 1 || got.Needs[0] != "mw-design" {
		t.Errorf("expected %s to wait on mw-design, got %v", module, got.Needs)
	}
	got, _ = tracker.ShowStory(context.Background(), gateway)
	if len(got.Needs) != 1 || got.Needs[0] != module {
		t.Errorf("expected %s to wait on %s, got %v", gateway, module, got.Needs)
	}
}

func TestAWaitOnABeadThatDoesNotExistIsRefusedAndNothingIsWritten(t *testing.T) {
	tracker := aParentEpic()
	before := tracker.Writes()
	plan := parentPlan()
	plan.Stories[0].Needs = []string{"mw-nowhere"}

	_, err := application.File{Tracker: tracker, Parent: "mw-parent"}.Run(context.Background(), plan)

	var refused *domain.PlanRefused
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "mw-nowhere") {
		t.Fatalf("expected a refusal naming mw-nowhere, got %v", err)
	}
	if tracker.Writes() != before || len(tracker.Stories()) != 0 {
		t.Errorf("expected nothing written, got %d writes, stories %v", tracker.Writes()-before, tracker.Stories())
	}
}

func TestWithoutAParentAWaitOnABeadOutsideThePlanIsStillRefused(t *testing.T) {
	tracker := aParentEpic()
	tracker.AddStory("mw-parent", domain.Story{ID: "mw-design", Title: "The design"})
	plan := twoStoryPlan()
	plan.Stories[0].Needs = []string{"mw-design"}

	err := application.File{Tracker: tracker}.Check(context.Background(), plan)

	if err == nil || !strings.Contains(err.Error(), "which no story in this plan is") {
		t.Fatalf("expected the old refusal, got %v", err)
	}
}

func TestAParentThatIsNotAnEpicOrDoesNotExistIsRefused(t *testing.T) {
	tracker := aParentEpic()
	tracker.AddStory("mw-parent", domain.Story{ID: "mw-story", Title: "A story"})
	for _, parent := range []string{"mw-story", "mw-nowhere"} {
		_, err := application.File{Tracker: tracker, Parent: parent}.Run(context.Background(), parentPlan())
		var refused *domain.PlanRefused
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), parent) {
			t.Errorf("parent %s: expected a refusal naming it, got %v", parent, err)
		}
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected nothing filed, got %v", tracker.Stories())
	}
}

func TestCheckUnderAParentSaysEveryRefusalFilesNothingAndSkipsTheEpicRules(t *testing.T) {
	tracker := aParentEpic()
	plan := parentPlan()
	plan.Stories[0].Acceptance = "make test passes"
	plan.Stories[1].Needs = []string{"mw-nowhere"}
	rules := parentRules{domain.EpicRequirements{Sections: []string{"## Success Criteria"}, LastStoryLabels: []string{"final"}}}
	out := &strings.Builder{}

	err := application.File{Tracker: tracker, Parent: "mw-parent", Rules: rules, Out: out}.Check(context.Background(), plan)

	var refused *domain.PlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("expected a refusal, got %v", err)
	}
	text := err.Error()
	if !strings.Contains(text, "story module") || !strings.Contains(text, "mw-nowhere") {
		t.Errorf("expected every refusal across the plan, got:\n%s", text)
	}
	if strings.Contains(text, "requires") {
		t.Errorf("expected the rig's epic checks not to apply to an epic that exists, got:\n%s", text)
	}
	if tracker.Writes() != 0 || len(tracker.Stories()) != 0 {
		t.Errorf("expected nothing filed, got %d writes, stories %v", tracker.Writes(), tracker.Stories())
	}

	// Mended, the same plan passes the check although its epic lacks what the rig asks.
	plan = parentPlan()
	if err := (application.File{Tracker: tracker, Parent: "mw-parent", Rules: rules, Out: out}).Check(context.Background(), plan); err != nil {
		t.Errorf("expected the mended plan to pass, got %v", err)
	}
	if tracker.Writes() != 0 {
		t.Errorf("expected --check to write nothing, got %d writes", tracker.Writes())
	}
}

// parentRules is a rig that asks of every epic a section and a last story.
type parentRules struct{ required domain.EpicRequirements }

func (r parentRules) EpicRequirements(context.Context, string) (domain.EpicRequirements, error) {
	return r.required, nil
}

// mw-gq6.1724: a plan filed under an epic that is closed goes where its close
// reason says its open work moved, as every other filer of a story does
// (OpenParent), and says so.
func TestFileUnderAClosedEpicUsesItsOpenSuccessor(t *testing.T) {
	tracker := aParentEpic()
	tracker.AddEpic("mw-live", domain.Path{})
	tracker.DescribeEpic("mw-live", "The epic the work moved to", apptest.StatusOpen, 2)
	tracker.ShutEpic("mw-parent", "first demo accepted, open work moved to mw-live")
	var out, said strings.Builder

	filed, err := application.File{Tracker: tracker, Parent: "mw-parent", Out: &out, Err: &said}.Run(context.Background(), parentPlan())
	if err != nil {
		t.Fatalf("filing under the closed epic: %v\n%s", err, &out)
	}
	if filed.EpicID != "mw-live" || len(filed.Stories) != 2 {
		t.Fatalf("expected two stories filed under mw-live, got %+v", filed)
	}
	for _, story := range filed.Stories {
		if !strings.HasPrefix(story.ID, "mw-live.") {
			t.Errorf("expected %s to be a child of mw-live", story.ID)
		}
	}
	all := out.String() + said.String()
	if !strings.Contains(all, "under mw-live, not under mw-parent") {
		t.Errorf("expected the filing to say it went under mw-live and not mw-parent, got %q", all)
	}

	// mw file --check says the same, and files nothing.
	out.Reset()
	said.Reset()
	if err := (application.File{Tracker: tracker, Parent: "mw-parent", Out: &out, Err: &said}).Check(context.Background(), parentPlan()); err != nil {
		t.Fatalf("checking under the closed epic: %v", err)
	}
	if all := out.String() + said.String(); !strings.Contains(all, "under mw-live, not under mw-parent") {
		t.Errorf("expected the check to say where the stories would go, got %q", all)
	}
}
