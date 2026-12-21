package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2104: a retry of a story held over its claim gives the claim back held,
// as --hold does, so that no dispatch tick starts the attempt the hold stopped.
func TestARetryOfAStoryHeldOverItsClaimLeavesItHeldAndSaysSo(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	aRetryStory(t, tracker, "mw-gq6.1")
	mustDo(t, tracker.SetStatus("mw-gq6.1", application.StatusHeld))
	var out strings.Builder

	retry := aRetry(tracker, &fakeRetryLanding{NoWorktree: true}, &apptest.FakeVaultFiles{}, &out)
	report, err := retry.Run(context.Background(), "mw-gq6.1")
	if err != nil {
		t.Fatalf("expected the retry to succeed, got: %v\n%s", err, out.String())
	}

	detail, derr := tracker.ShowStory(context.Background(), "mw-gq6.1")
	mustDo(t, derr)
	if !report.Held || !detail.Held() || detail.Assignee != "" {
		t.Errorf("expected the claim given back and the story left held, got report.Held %v, status %q held by %q", report.Held, detail.Status, detail.Assignee)
	}
	said := strings.Join(tracker.Comments("mw-gq6.1"), "\n")
	if !strings.Contains(said, "held over its claim") || !strings.Contains(said, "mw release mw-gq6.1") || strings.Contains(said, "next dispatch tick takes it as") {
		t.Errorf("expected a comment that it stays held, with mw release, and none that a dispatch takes it, got %q", said)
	}
}

// A story held with no claim is opened by a retry as before.
func TestARetryOfAHeldStoryWithNoClaimStillOpensIt(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	aHeldUnclaimedRetryStory(t, tracker, "mw-gq6.1")
	retry := aRetry(tracker, &fakeRetryLanding{NoWorktree: true}, &apptest.FakeVaultFiles{}, &strings.Builder{})
	if _, err := retry.Run(context.Background(), "mw-gq6.1"); err != nil {
		t.Fatalf("expected the retry to succeed, got: %v", err)
	}
	detail, err := tracker.ShowStory(context.Background(), "mw-gq6.1")
	mustDo(t, err)
	if detail.Status != application.StatusOpen {
		t.Errorf("expected the story opened, got %q", detail.Status)
	}
}
