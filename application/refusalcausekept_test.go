package application

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// mw-gq6.2059: the class the close-out names from a refusal's kind is kept in
// refusal_causes, which the next attempt does not clear.

// storyAfter is a story read back after fields were written to it.
func storyAfter(story StoryDetail, fields map[string]string) StoryDetail {
	for field, value := range fields {
		switch field {
		case CauseField:
			story.Cause = value
		case CauseWhyField:
			story.CauseWhy = value
		case RefusalCausesField:
			story.RefusalCauses = ParseAttemptCauses(value)
		}
	}
	return story
}

func TestRefusalCauseSurvivesTheNextAttempt(t *testing.T) {
	story := StoryDetail{Attempts: 1}
	story.Story.ID = "mw-x.1"

	// The close-out names attempt 1 from the kind of its refusal.
	story = storyAfter(story, RefusalCauseFields(story, 1, ReasonTurnCap, CauseProcess))
	if story.RefusalCauses[1] != CauseProcess || story.Cause != CauseProcess {
		t.Fatalf("expected refusal_causes 1:process and the cause process, got %+v", story)
	}

	// Attempt 2 starts: the cause is cleared and refusal_causes is not.
	fields := attemptFields(story, 2, time.Time{})
	if _, cleared := fields[RefusalCausesField]; cleared {
		t.Errorf("expected attemptFields to leave %s alone, it writes %q", RefusalCausesField, fields[RefusalCausesField])
	}
	if value, written := fields[CauseField]; !written || value != "" {
		t.Errorf("expected the inferred cause cleared, got %v", fields)
	}
	story = storyAfter(story, fields)
	story.Attempts = 2
	if story.Cause != "" || story.RefusalCauses[1] != CauseProcess {
		t.Errorf("expected no cause and refusal_causes 1:process after attempt 2 started, got %+v", story)
	}

	// Attempt 2 is refused too: both attempts are in the key, oldest first.
	fields = RefusalCauseFields(story, 2, ReasonTestsFail, OwnCause)
	if fields[RefusalCausesField] != "1:process,2:code" {
		t.Errorf("expected refusal_causes 1:process,2:code, got %q", fields[RefusalCausesField])
	}
}

// A hand mw cause on the attempt replaces the class the close-out named.
func TestRefusalCauseSurvivesTheNextAttemptYetAHandCauseReplacesIt(t *testing.T) {
	tracker := &keptCauseTracker{}
	tracker.story.Story.ID = "mw-x.1"
	tracker.story.Attempts = 2
	tracker.story.RefusalCauses = map[int]string{1: CauseProcess, 2: OwnCause}

	if _, err := (Cause{Tracker: tracker}).Run(context.Background(), "mw-x.1", CauseTest, "the test was flaky", ""); err != nil {
		t.Fatal(err)
	}
	if got := tracker.written[RefusalCausesField]; got != "1:process,2:test" {
		t.Errorf("expected refusal_causes 1:process,2:test after a hand cause on attempt 2, got %q", got)
	}
}

// refusal_causes is read by the report alone: the attempt still counts toward
// max_attempts (OwnAttempts), and a story with none named is still listed under
// CAUSES MISSING.
func TestRefusalCausesAreNotReadByTheAttemptCountOrCausesMissing(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	story := StoryDetail{Attempts: 2, CommentCount: 2, RefusalCauses: map[int]string{1: CauseProcess, 2: OwnCause}}
	story.Story.ID = "mw-x.1"

	if own, uncounted := OwnAttempts(story); own != 2 || len(uncounted) != 0 {
		t.Errorf("expected both attempts counted, got %d counted and %v not", own, uncounted)
	}
	source := refusedStories{
		stories: []StoryDetail{story},
		comments: map[string][]Comment{story.Story.ID: {
			{Created: now.Add(-time.Hour), Text: fmt.Sprintf("mw next on vps %s%s): refused", RefusedPhrase, ReasonTestsFail)},
		}},
	}
	missing, err := causesMissing(context.Background(), source, source, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 {
		t.Errorf("expected the story still under CAUSES MISSING, got %v", missing)
	}
}

// A refusal with neither cause nor refusal_causes takes its class from the kind.
func TestReportRefusalClassTakesTheKindOfARefusalFiledBeforeTheKey(t *testing.T) {
	for reason, want := range map[Reason]string{
		ReasonMergedTestsFail:  OwnCause,
		ReasonUnmetCriterion:   CauseProcess,
		ReasonTestsFail:        OwnCause,
		ReasonTurnCap:          CauseProcess,
		ReasonGateWait:         CauseTooling,
		Reason("no-such-kind"): "",
	} {
		if got := ReportRefusalClass(StoryDetail{}, string(reason)); got != want {
			t.Errorf("%s: expected %q, got %q", reason, want, got)
		}
	}
	// A kind named by its rerun takes the class the close-out recorded.
	recorded := StoryDetail{RefusalCauses: map[int]string{1: CauseTest}}
	if got := ReportRefusalClass(recorded, string(ReasonTestsFail)); got != CauseTest {
		t.Errorf("expected the recorded test class for tests-fail, got %q", got)
	}
}

// keptCauseTracker holds one story and keeps what is written to it.
type keptCauseTracker struct {
	WorkTracker
	story   StoryDetail
	written map[string]string
}

func (k *keptCauseTracker) ShowStory(context.Context, string) (StoryDetail, error) {
	return k.story, nil
}

func (k *keptCauseTracker) SetStoryMetadata(_ context.Context, _ string, fields map[string]string) error {
	k.written = fields
	return nil
}

func (k *keptCauseTracker) CommentOnStory(context.Context, string, string) error { return nil }
