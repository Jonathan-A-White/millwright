package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A story queued on one host and landed by a batch on another is held under the
// factory's own name for that host (mw@<host>), and the gateway closes it in the
// one write (mw-gq6.1954): the fake does the same, so a batch's close of such a
// story is not shown taking the claim over first (mw-gq6.1955).
func TestABatchClosesAStoryAnotherHostClaimed(t *testing.T) {
	ctx := context.Background()
	_, tracker, _ := aBatchLandedStoryHeldBy(t, "A story", "mw@cloud1", "mw@laptop")

	detail, err := tracker.ShowStory(ctx, "mw-x.1")
	mustDo(t, err)
	if !detail.Closed() {
		t.Fatalf("expected the story mw@cloud1 held to be closed by the batch landing it, got %q", detail.Status)
	}
	for _, said := range tracker.Comments("mw-x.1") {
		if strings.Contains(said, "took the claim over") {
			t.Fatalf("expected a close of another host's claim to take nothing over, got the comment %q", said)
		}
	}
}

// A claim held by any other name, a person or a Builder seat, is still refused
// to a close by another actor, as the gateway refuses it.
func TestAFakeCloseOfAStoryABuilderSeatHoldsIsRefused(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.ActAs("mw@laptop")
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	mustDo(t, tracker.ClaimAs("mw-x.1", "builder@cloud1", time.Now().Add(time.Hour)))
	var held *application.CloseHeldError
	if err := tracker.CloseStory(ctx, "mw-x.1", "done"); !errors.As(err, &held) {
		t.Fatalf("expected the close of a story a Builder seat holds to be refused as held, got %v", err)
	}
}
