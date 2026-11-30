package application

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// refusedStories is the TesterStories and the comments of a status read, for
// the stories it holds.
type refusedStories struct {
	WorkTracker
	stories  []StoryDetail
	comments map[string][]Comment
}

func (r refusedStories) StoriesSince(context.Context, time.Time) ([]StoryDetail, error) {
	return r.stories, nil
}

func (r refusedStories) StoriesComments(_ context.Context, ids []string) (map[string][]Comment, error) {
	return r.comments, nil
}

// TestCausesMissingForAnAttemptWithNoneNamed is mw-gq6.1787: attempt 1 was
// refused for open steps and named process from the kind (mw-gq6.1785); attempt
// 2 started, and was refused for failing tests, a kind left for a hand mw cause.
// The process cause named attempt 1 and is not attempt 2's, so the story is
// listed under CAUSES MISSING.
func TestCausesMissingForAnAttemptWithNoneNamed(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	story := StoryDetail{
		Attempts: 1, Cause: CauseProcess, CommentCount: 2,
		CauseWhy: InferredCausePrefix + string(ReasonOpenSteps),
	}
	story.Story.ID = "mw-x.1"
	refusal := func(reason Reason, ago time.Duration) Comment {
		return Comment{Created: now.Add(-ago), Text: fmt.Sprintf("mw next on vps %s%s): refused", RefusedPhrase, reason)}
	}

	// Attempt 2 starts: what the dispatch writes is read back on the story.
	for field, value := range attemptFields(story, 2, now) {
		switch field {
		case CauseField:
			story.Cause = value
		case CauseWhyField:
			story.CauseWhy = value
		}
	}
	story.Attempts = 2

	source := refusedStories{
		stories: []StoryDetail{story},
		comments: map[string][]Comment{story.Story.ID: {
			refusal(ReasonOpenSteps, 3*time.Hour), refusal(ReasonTestsFail, time.Hour),
		}},
	}
	missing, err := causesMissing(context.Background(), source, source, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0].Story.ID != story.Story.ID {
		t.Errorf("expected %s under CAUSES MISSING for attempt 2, refused for tests-fail with no cause named for it, got %v", story.Story.ID, missing)
	}
}

// A cause a hand named (mw cause) is kept when the next attempt starts, as
// before: only the one the close-out inferred from the kind is the attempt's own.
func TestANewAttemptKeepsACauseAHandNamed(t *testing.T) {
	d := StoryDetail{Attempts: 1, Cause: "test", CauseWhy: "the fake was dishonest"}
	if fields := attemptFields(d, 2, time.Time{}); len(fields) != 1 {
		t.Errorf("expected only the attempt count written, got %v", fields)
	}
}
