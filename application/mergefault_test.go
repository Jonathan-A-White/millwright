package application_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2293: a merge that failed with no file in conflict (an index.lock, a
// full disk, an unrelated history) is no verdict on the story.

// aLandingThatCannotMerge is a landing whose merge fails as the rig's does for
// a git that left no file unmerged: with an ordinary error.
type aLandingThatCannotMerge struct{ fakeRetryLanding }

func (*aLandingThatCannotMerge) Merge(context.Context, string, string) (application.Landed, error) {
	return aBranchThatWillNotMerge{broken: map[string]bool{"mw/x": true}}.Merge(context.Background(), "", "mw/x")
}

func TestAStoryWhoseMergeCouldNotBeMadeIsNotSentBackToRebase(t *testing.T) {
	const id = "mw-x.7"
	next := aCloseOutOn("laptop", id, aSlot{}, aCrossSlotOn(apptest.NewFakeTracker(), "laptop", new(atomic.Int32)),
		&aLandingThatCannotMerge{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}})
	report, _ := next.Run(context.Background(), id)
	if report.SentBack != "" || report.Landed || report.Reason != application.ReasonLandingFailed {
		t.Fatalf("expected the landing to fail with nothing sent back, got %+v", report)
	}
	if !strings.Contains(report.Why, "refusing to merge unrelated histories") {
		t.Errorf("expected the Why to hold git's words, got %q", report.Why)
	}
	tracker := next.Tracker.(*apptest.FakeTracker)
	if got := tracker.Metadata(id)[application.ConflictFilesField]; got != "" {
		t.Errorf("expected no conflicted files on the story, got %q", got)
	}
	if comments := strings.Join(tracker.Comments(id), "\n"); strings.Contains(comments, "rebase onto") {
		t.Errorf("expected no word of a rebase, got:\n%s", comments)
	}
}
