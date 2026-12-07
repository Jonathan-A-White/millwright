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

// mw-qqxlwm3.5: the comments of one merged story could not be read for its
// What's new line, and the whole batch was held for it, the other stories with
// it. That story is set aside, as one whose What's new line the changelog check
// refuses is, and the rest lands.

// aTrackerThatCannotReadCommentsOf fails StoryComments for one story.
type aTrackerThatCannotReadCommentsOf struct {
	*apptest.FakeTracker
	id string
}

func (t aTrackerThatCannotReadCommentsOf) StoryComments(ctx context.Context, id string) ([]application.Comment, error) {
	if id == t.id {
		return nil, errors.New("bd: database is locked")
	}
	return t.FakeTracker.StoryComments(ctx, id)
}

// aBumpRecordingLanding keeps the version raise the batch asked for.
type aBumpRecordingLanding struct {
	*aBranchConflictLanding
	bumps *[]application.VersionBump
}

func (l aBumpRecordingLanding) BumpVersion(_ context.Context, _ string, bump application.VersionBump) (application.Bumped, error) {
	*l.bumps = append(*l.bumps, bump)
	return application.Bumped{Version: "1.2.3", Commit: "versioncommit"}, nil
}

func TestChangelogUnreadableForOneStoryLandsTheOthersAndQueuesThatOne(t *testing.T) {
	a := aQueuedClaim(t, aBatchOf(t, 3))
	for _, id := range []string{"mw-e.1", "mw-e.2", "mw-e.3"} {
		mustDo(t, a.tracker.CommentOnStory(context.Background(), id, "What's new: New: "+id+" does a thing"))
	}
	a.land.Next.Tracker = aTrackerThatCannotReadCommentsOf{a.tracker, "mw-e.2"}
	var bumps []application.VersionBump
	a.land.Next.Landing = aBumpRecordingLanding{a.landing, &bumps}
	rules := domain.EpicRequirements{VersionFiles: []string{"package.json"}, ChangelogFiles: []string{"CHANGELOG.md"}}

	a.land.LandTheBatchUnderAndHandBack(context.Background(), "/rigs/millwright/.landing-595", rules, a.report)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the other two landed, got landed %v, held %q", r.Landed, r.Held)
	}
	if got := batchStoryIDs(r.Merged); strings.Join(got, ",") != "mw-e.1,mw-e.3" {
		t.Errorf("expected mw-e.1 and mw-e.3 merged, got %v", got)
	}
	if got := batchStoryIDs(r.SetAside); strings.Join(got, ",") != "mw-e.2" {
		t.Errorf("expected mw-e.2 set aside, got %v", got)
	}
	if a.landing.pushed != 1 {
		t.Errorf("expected the two pushed once, got %d pushes", a.landing.pushed)
	}
	if len(bumps) != 1 || len(bumps[0].Entries) != 2 {
		t.Errorf("expected one version raise with the two stories' entries, got %+v", bumps)
	}
	if got := a.tracker.State("mw-e.2", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.2 left queued for the next batch, got run=%q", got)
	}
	comments := strings.Join(a.tracker.Comments("mw-e.2"), "\n")
	if !strings.Contains(comments, "comments") || !strings.Contains(comments, "could not be read") || !strings.Contains(comments, "stays queued") {
		t.Errorf("expected a note on mw-e.2 saying its comments could not be read and that it stays queued, got %q", comments)
	}
}

func batchStoryIDs(stories []application.BatchStory) []string {
	var ids []string
	for _, s := range stories {
		ids = append(ids, s.ID)
	}
	return ids
}
