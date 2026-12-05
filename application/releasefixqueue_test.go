package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// fixQueueRig is a rig whose epic holds `ready` open fix-lane stories (a
// [friction] title), one held fix, and one held feature, all below P1.
func fixQueueRig(t *testing.T, ready int) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("lp-1", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Host: "laptop"})
	for i := 0; i < ready; i++ {
		tracker.AddStory("lp-1", domain.Story{ID: "lp-1.r" + string(rune('a'+i)), Title: "[friction] ready fix"})
	}
	tracker.AddStory("lp-1", domain.Story{ID: "lp-1.fix", Title: "[friction] one more fix"})
	tracker.AddStory("lp-1", domain.Story{ID: "lp-1.feat", Title: "A feature"})
	for _, id := range []string{"lp-1.fix", "lp-1.feat"} {
		if err := tracker.SetStatus(id, application.StatusHeld); err != nil {
			t.Fatal(err)
		}
	}
	return tracker
}

func heldNow(t *testing.T, tracker *apptest.FakeTracker, id string) bool {
	t.Helper()
	detail, err := tracker.ShowStory(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return detail.Held()
}

func TestReleaseRefusesPastFixQueueLimit(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 2)
	out := &strings.Builder{}
	release := application.Release{Tracker: tracker, Graph: tracker, FixLimit: 2, Out: out}

	_, err := release.Run(ctx, "lp-1.fix")
	if err == nil {
		t.Fatal("expected a release past the fix queue limit to be refused")
	}
	if !strings.Contains(err.Error(), "fix queue · lampas: 2 of limit 2: release refused") {
		t.Errorf("expected the refusal to say the queue, got %q", err)
	}
	if !strings.Contains(err.Error(), "--over-damper") {
		t.Errorf("expected the refusal to name --over-damper, got %q", err)
	}
	if !heldNow(t, tracker, "lp-1.fix") {
		t.Error("expected the story to stay held")
	}

	// A feature is no fix: it goes through at the limit.
	if _, err := release.Run(ctx, "lp-1.feat"); err != nil {
		t.Fatalf("releasing a feature at the fix limit: %v", err)
	}
	if heldNow(t, tracker, "lp-1.feat") {
		t.Error("expected the feature to be released")
	}

	release.OverDamper = "the Mayor wants it now"
	if _, err := release.Run(ctx, "lp-1.fix"); err != nil {
		t.Fatalf("releasing over the damper: %v", err)
	}
	if heldNow(t, tracker, "lp-1.fix") {
		t.Error("expected the story to be released over the damper")
	}
	var written bool
	for _, c := range tracker.Comments("lp-1.fix") {
		if strings.HasPrefix(c, application.OverDamperMarker) && strings.Contains(c, "the Mayor wants it now") {
			written = true
		}
	}
	if !written {
		t.Errorf("expected the why on the story, got %v", tracker.Comments("lp-1.fix"))
	}
}

func TestReleaseOfAnEpicCountsItsHeldFixesAgainstTheLimit(t *testing.T) {
	tracker := fixQueueRig(t, 1)
	_, err := application.Release{Tracker: tracker, Graph: tracker, FixLimit: 1, Out: &strings.Builder{}}.Run(context.Background(), "lp-1")
	if err == nil || !strings.Contains(err.Error(), "fix queue · lampas: 1 of limit 1: release refused") {
		t.Fatalf("expected the epic's release refused, got %v", err)
	}
	if !heldNow(t, tracker, "lp-1.fix") || !heldNow(t, tracker, "lp-1.feat") {
		t.Error("expected nothing released")
	}
}

func TestReleaseUnderFixQueueLimit(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 1)
	_, err := application.Release{Tracker: tracker, Graph: tracker, FixLimit: 2, Out: &strings.Builder{}}.Run(ctx, "lp-1.fix")
	if err != nil {
		t.Fatalf("releasing under the limit: %v", err)
	}
	if heldNow(t, tracker, "lp-1.fix") {
		t.Error("expected the story to be released")
	}
	for _, c := range tracker.Comments("lp-1.fix") {
		if strings.HasPrefix(c, application.OverDamperMarker) {
			t.Errorf("expected no over-damper note under the limit, got %q", c)
		}
	}
}
