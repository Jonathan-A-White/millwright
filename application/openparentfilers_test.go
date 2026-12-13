package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// closedEpicTracker is a tracker whose epic mw-old is closed with its open work
// moved to the open epic mw-live (mw-gq6.1982, after mw-gq6.1720).
func closedEpicTracker(old ...string) *apptest.FakeTracker {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-live", domain.Path{Rig: "lampas", Branch: "main"})
	tracker.DescribeEpic("mw-live", "The epic the work moved to", apptest.StatusOpen, 2)
	for _, id := range append([]string{"mw-old"}, old...) {
		tracker.AddEpic(id, domain.Path{Rig: "lampas", Branch: "main"})
		tracker.ShutEpic(id, "first demo accepted, open work moved to mw-live")
	}
	return tracker
}

// underLive fails the test unless every story the tracker holds that is not an
// epic hangs from mw-live, and at least one was filed.
func underLive(t *testing.T, tracker *apptest.FakeTracker) {
	t.Helper()
	filed := 0
	for _, id := range tracker.Stories() {
		detail, err := tracker.ShowStory(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if detail.IsEpic {
			continue
		}
		filed++
		if detail.EpicID != "mw-live" {
			t.Errorf("expected %s filed under the open successor mw-live, got parent %q", id, detail.EpicID)
		}
	}
	if filed == 0 {
		t.Fatal("expected a story filed, got none")
	}
}

// mw-gq6.1982: a filer that creates a story under a given epic puts it under the
// epic's open successor when that epic is closed, as mw file does, so the bead
// does not drop out of mw brief and the weighing by vision.
func TestEveryFilerUsesTheOpenSuccessorOfAClosedEpic(t *testing.T) {
	ctx := context.Background()

	t.Run("backend swap", func(t *testing.T) {
		r := aBackendRig(t, "laptop", "laptop")
		r.tracker.AddEpic("mw-live", domain.Path{})
		r.tracker.DescribeEpic("mw-live", "The epic the work moved to", apptest.StatusOpen, 2)
		r.tracker.ShutEpic("mw-j0f2d", "open work moved to mw-live")
		r.stage.Landed(ctx, presenceLanding())
		swaps := 0
		for _, id := range r.tracker.Stories() {
			detail, _ := r.tracker.ShowStory(ctx, id)
			if id == "mw-j0f2d.28" || detail.IsEpic {
				continue
			}
			swaps++
			if detail.EpicID != "mw-live" {
				t.Errorf("expected the swap %s under mw-live, got %q", id, detail.EpicID)
			}
		}
		if swaps == 0 {
			t.Fatal("expected a swap bead filed")
		}
	})

	t.Run("contribute-back review", func(t *testing.T) {
		tracker := closedEpicTracker()
		now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		review := &application.ContributeBack{
			Day: 1, Epic: "mw-old", Tracker: tracker, Notes: tracker,
			Home: func(context.Context) (bool, error) { return true, nil },
			Now:  func() time.Time { return now },
		}
		if err := review.Job().Run(ctx); err != nil {
			t.Fatal(err)
		}
		underLive(t, tracker)
	})

	t.Run("weekly digest", func(t *testing.T) {
		tracker := closedEpicTracker()
		tracker.AddEpic("mw-e", domain.Path{})
		tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Demo: x"})
		mustDo(t, tracker.SetLabels("mw-e.1", application.LabelDemo, application.LabelDigest))
		mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", "VERIFIED by the Mayor: it works"))
		_, err := application.Digest{
			Tracker: tracker, Sender: &apptest.FakePosternSender{}, Parent: "mw-old",
			Now: func() time.Time { return time.Date(2026, 10, 19, 11, 0, 0, 0, time.UTC) },
			Out: &strings.Builder{},
		}.Run(ctx)
		if err != nil {
			t.Fatal(err)
		}
		digest := false
		for _, id := range tracker.Stories() {
			detail, _ := tracker.ShowStory(ctx, id)
			if id == "mw-e.1" || detail.IsEpic {
				continue
			}
			digest = true
			if detail.EpicID != "mw-live" {
				t.Errorf("expected the digest %s under mw-live, got %q", id, detail.EpicID)
			}
		}
		if !digest {
			t.Fatal("expected a digest bead filed")
		}
	})

	t.Run("suite bug", func(t *testing.T) {
		tracker := closedEpicTracker()
		rules := apptest.NewFakeEpicRules()
		rules.Require("lampas", domain.EpicRequirements{SuiteEpic: "mw-old"})
		report := application.SuiteReport{Result: application.SuiteResult{Rig: "lampas", Sha: "abc1234",
			Failing: []application.SuiteFile{{File: "src/a.test.ts"}}}}
		filer := application.SuiteFiler{Tracker: tracker, Rules: rules, Mailbox: apptest.NewFakeMailbox(), Host: "desktop"}
		if _, err := filer.File(ctx, "mw-old", report); err != nil {
			t.Fatal(err)
		}
		underLive(t, tracker)
	})

	t.Run("timing bug", func(t *testing.T) {
		tracker := closedEpicTracker()
		rules := apptest.NewFakeEpicRules()
		rules.Require("lampas", domain.EpicRequirements{SuiteEpic: "mw-old"})
		result := application.TimingResult{Rig: "lampas", Sha: "abc1234", Failing: []application.TimingFailure{{File: "tests/timing/a.test.ts"}}}
		if _, err := (application.TimingFiler{Tracker: tracker, Rules: rules}).File(ctx, "mw-old", result, "/tmp/log"); err != nil {
			t.Fatal(err)
		}
		underLive(t, tracker)
	})
}

// mw-gq6.1982: mw file --check names a plan's story by its plan key, which is no
// id mw path set takes, so its host_why warning says to add the key to the plan.
func TestFileCheckSaysToAddHostWhyToThePlan(t *testing.T) {
	plan := twoStoryPlan()
	plan.Epic.Defaults.Host = ""
	plan.Stories[0].Overrides.Host = "desktop"
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	var warned strings.Builder
	if err := (application.File{Tracker: tracker, Err: &warned, Out: &strings.Builder{}}).Check(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	got := warned.String()
	if !strings.Contains(got, "no host_why") {
		t.Fatalf("expected the pin warning, got %q", got)
	}
	if strings.Contains(got, "mw path set") {
		t.Errorf("a plan key is no id for mw path set, but the check says so: %q", got)
	}
	if !strings.Contains(got, `"host_why"`) || !strings.Contains(got, "plan") {
		t.Errorf("expected the check to name the plan's host_why key, got %q", got)
	}

	// mw file names the story by the id it was filed under, which mw path set takes.
	warned.Reset()
	if _, err := (application.File{Tracker: tracker, Err: &warned, Out: &strings.Builder{}}).Run(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warned.String(), "mw path set f-1.1 host_why=") {
		t.Errorf("expected the filed story's warning to say mw path set <id>, got %q", warned.String())
	}
}
