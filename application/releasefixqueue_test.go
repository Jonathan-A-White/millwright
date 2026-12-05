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

// aFixPlan is a plan of the rig lampas with one fix-lane story, a [friction].
func aFixPlan() domain.Plan {
	plan := twoStoryPlan()
	plan.Epic.Defaults.Rig = "lampas"
	plan.Epic.Defaults.Host = "laptop"
	plan.Epic.Priority = nil
	plan.Stories = plan.Stories[:1]
	plan.Stories[0].Title = "[friction] a fix"
	return plan
}

func TestFileReleaseStaysHeldPastFixQueueLimit(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 2)
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}
	approve := func(context.Context, application.FiledPlan) (bool, error) { return true, nil }

	filed, err := application.File{Tracker: tracker, Graph: tracker, FixLimit: 2, Out: out, Approve: approve}.
		Run(ctx, aFixPlan())
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}
	id := filed.Stories[0].ID
	if !heldNow(t, tracker, id) {
		t.Errorf("expected the fix to stay held with 2 ready fixes and the limit 2")
	}
	if filed.Released {
		t.Error("expected nothing released")
	}
	if !strings.Contains(out.String(), "fix queue · lampas: 2 of limit 2") || !strings.Contains(out.String(), "--over-damper") {
		t.Errorf("expected a line naming the fix queue and the way out, got:\n%s", out.String())
	}
}

func TestFileReleasesAFixUnderTheFixQueueLimit(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 1)
	tracker.AddFormula("tdd-feature")
	approve := func(context.Context, application.FiledPlan) (bool, error) { return true, nil }

	filed, err := application.File{Tracker: tracker, Graph: tracker, FixLimit: 2, Out: &strings.Builder{}, Approve: approve}.
		Run(ctx, aFixPlan())
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}
	if heldNow(t, tracker, filed.Stories[0].ID) || !filed.Released {
		t.Error("expected the fix released with room in the queue")
	}
}

// mw release-paced counts the fix queue as mw release does (mw-gq6.1874): a rig
// at its limit keeps a fix-lane story held, names the fix queue, and a feature
// of the same list goes through.
func TestReleasePacedStaysWithinFixQueueLimit(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 2)
	reading := application.UsageReading{Percent: 10, At: pacedNow.Add(-10 * time.Minute), Resets: pacedNow.Add(72 * time.Hour)}
	if err := (application.UsageReadings{Notes: tracker}).Add(ctx, reading); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	paced := application.ReleasePaced{
		Tracker:  tracker,
		Graph:    tracker,
		FixLimit: 2,
		Readings: application.UsageReadings{Notes: tracker},
		Now:      func() time.Time { return pacedNow },
		Out:      &out,
	}
	released, err := paced.Run(ctx, []string{"lp-1.fix", "lp-1.feat"})
	if err != nil {
		t.Fatalf("releasing the list: %v\n%s", err, out.String())
	}
	if len(released) != 1 || released[0] != "lp-1.feat" {
		t.Errorf("expected only the feature released at the fix limit, got %v:\n%s", released, out.String())
	}
	if !heldNow(t, tracker, "lp-1.fix") {
		t.Error("expected the fix to stay held")
	}
	if !strings.Contains(out.String(), "fix queue · lampas: 2 of limit 2") {
		t.Errorf("expected the output to name the fix queue, got:\n%s", out.String())
	}
}

// Two fixes of one list at one slot under the limit: the first counts against the
// second within the same run.
func TestReleasePacedCountsWhatItReleasedAgainstTheFixQueue(t *testing.T) {
	ctx := context.Background()
	tracker := fixQueueRig(t, 1)
	tracker.AddStory("lp-1", domain.Story{ID: "lp-1.fix2", Title: "[friction] a second fix"})
	if err := tracker.SetStatus("lp-1.fix2", application.StatusHeld); err != nil {
		t.Fatal(err)
	}
	reading := application.UsageReading{Percent: 10, At: pacedNow.Add(-10 * time.Minute), Resets: pacedNow.Add(72 * time.Hour)}
	if err := (application.UsageReadings{Notes: tracker}).Add(ctx, reading); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	released, err := application.ReleasePaced{
		Tracker: tracker, Graph: tracker, FixLimit: 2,
		Readings: application.UsageReadings{Notes: tracker},
		Now:      func() time.Time { return pacedNow }, Out: &out,
	}.Run(ctx, []string{"lp-1.fix", "lp-1.fix2"})
	if err != nil {
		t.Fatalf("releasing the list: %v\n%s", err, out.String())
	}
	if len(released) != 1 || released[0] != "lp-1.fix" {
		t.Errorf("expected only the first fix released, got %v:\n%s", released, out.String())
	}
	if !heldNow(t, tracker, "lp-1.fix2") {
		t.Error("expected the second fix to stay held")
	}
}
