package application

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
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

// refusalComment is the comment a close-out writes on a story it refused for
// reason, ago before now.
func refusalComment(now time.Time, reason Reason, ago time.Duration) Comment {
	return Comment{Created: now.Add(-ago), Text: fmt.Sprintf("mw next on vps %s%s): refused", RefusedPhrase, reason)}
}

// causesMissingFor is causesMissing's answer for one story with no cause whose
// comments are refusals of the kinds given.
func causesMissingFor(t *testing.T, reasons ...Reason) []StoryDetail {
	t.Helper()
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	story := StoryDetail{Attempts: 1, CommentCount: len(reasons)}
	story.Story.ID = "mw-x.1"
	source := refusedStories{stories: []StoryDetail{story}, comments: map[string][]Comment{}}
	for i, reason := range reasons {
		source.comments[story.Story.ID] = append(source.comments[story.Story.ID],
			refusalComment(now, reason, time.Duration(len(reasons)-i)*time.Hour))
	}
	missing, err := causesMissing(context.Background(), source, source, now)
	if err != nil {
		t.Fatal(err)
	}
	return missing
}

// TestCausesMissingPassesOverAUsageLimit is mw-gq6.2160: a story the usage
// limit stopped has its attempt given back uncounted and no cause to name, so it
// is not listed; a refusal of the work's own beside it still lists it.
func TestCausesMissingPassesOverAUsageLimit(t *testing.T) {
	if missing := causesMissingFor(t, ReasonUsageLimit); len(missing) != 0 {
		t.Errorf("expected a story only the usage limit stopped left off CAUSES MISSING, got %v", missing)
	}
	if missing := causesMissingFor(t, ReasonUsageLimit, ReasonTestsFail); len(missing) != 1 {
		t.Errorf("expected a story also refused for tests-fail under CAUSES MISSING, got %v", missing)
	}
}

// harnessStopConstants is every constant of type Reason that harnessstop.go
// declares, so that a kind added there is held to the same without naming it
// here.
func harnessStopConstants(t *testing.T) []Reason {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), "harnessstop.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []Reason
	ast.Inspect(parsed, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if ident, ok := spec.Type.(*ast.Ident); !ok || ident.Name != "Reason" {
			return true
		}
		for _, value := range spec.Values {
			text, err := strconv.Unquote(value.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, Reason(text))
		}
		return true
	})
	if len(found) < 7 {
		t.Fatalf("expected to find the harness stop constants, found %v", found)
	}
	return found
}

func TestCausesMissingPassesOverEveryHarnessStop(t *testing.T) {
	for _, reason := range harnessStopConstants(t) {
		t.Run(string(reason), func(t *testing.T) {
			if missing := causesMissingFor(t, reason); len(missing) != 0 {
				t.Errorf("expected a story only %s stopped left off CAUSES MISSING, got %v", reason, missing)
			}
		})
	}
	for _, reason := range []Reason{ReasonTurnCap, ReasonTestsFail} {
		t.Run(string(reason), func(t *testing.T) {
			if missing := causesMissingFor(t, reason); len(missing) != 1 {
				t.Errorf("expected a story refused for %s under CAUSES MISSING, got %v", reason, missing)
			}
		})
	}
}
