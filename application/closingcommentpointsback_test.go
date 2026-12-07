package application

import (
	"context"
	"testing"
	"time"
)

const aClosingCommentWithAnUnmetCriterion = "Built it.\n\nAC 2 not met: the test does not pass yet.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"

const aGateUpdateThatRepeatsTheHeadings = "Gate update: the gate is green now.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing beyond the above"

func TestAGateUpdateThatPointsBackIsNotReadAsTheClosingCommentSoAnUnmetCriterionStillRefuses(t *testing.T) {
	at := time.Now()
	landing := &readFailLanding{committed: at}
	tracker := &readFailTracker{comments: []Comment{
		{Text: aClosingCommentWithAnUnmetCriterion, Created: at.Add(time.Minute)},
		{Text: aGateUpdateThatRepeatsTheHeadings, Created: at.Add(2 * time.Minute)},
	}}
	n, c := closingReadNext(landing, tracker)
	refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
	if !refused || refusal.Reason != ReasonUnmetCriterion {
		t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonUnmetCriterion, refusal, refused)
	}
}

func TestACommentThatPointsBackIsTheClosingCommentWhenNoOtherIs(t *testing.T) {
	at := time.Now()
	landing := &readFailLanding{committed: at}
	tracker := &readFailTracker{comments: []Comment{{Text: aGateUpdateThatRepeatsTheHeadings, Created: at.Add(time.Minute)}}}
	n, c := closingReadNext(landing, tracker)
	text, written, err := n.closingCommentTextOnStory(context.Background(), c, &NextReport{}, "main")
	if err != nil || !written || text != aGateUpdateThatRepeatsTheHeadings {
		t.Fatalf("expected the only comment with the headings to stand, got %q, %v, %v", text, written, err)
	}
}

func TestAGateUpdateThatPointsBackIsNotTheCommentTheGiveBackNamesOrTheRescopeAnswers(t *testing.T) {
	comments := []Comment{
		{Text: aClosingCommentWithAnUnmetCriterion, Created: time.Now()},
		{Text: aGateUpdateThatRepeatsTheHeadings, Created: time.Now().Add(time.Minute)},
	}
	if at := newestClosingComment(comments, func(Comment) bool { return true }); at != 0 {
		t.Errorf("expected the closing comment at 0, got %d", at)
	}
}

func TestAGateUpdateThatPointsBackIsNotTheCommentMetByMayorAnswers(t *testing.T) {
	at := time.Now()
	closing := "Built it.\n\nAC 2 NOT met: the test does not pass yet.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"
	comments := []Comment{
		{Text: closing, Created: at},
		{Text: aGateUpdateThatRepeatsTheHeadings, Created: at.Add(time.Minute)},
		{Author: "mayor", Text: MetByMayorMark + " ran AC 2: it passes", Created: at.Add(2 * time.Minute)},
	}
	if got := closingCommentAt(comments); got != 0 {
		t.Errorf("expected the closing comment at 0, got %d", got)
	}
	if answer := metByMayorAnswer(comments, closingCommentAt(comments)); answer == "" {
		t.Errorf("expected the Mayor's word to answer the closing comment")
	}
	if found := closingACNotMet(comments); !found.Found() || len(found.ACs) != 1 || found.ACs[0] != 2 {
		t.Errorf("expected AC 2 read as unmet from the closing comment, got %+v", found)
	}
}

func TestACommentThatPointsBackIsTheClosingCommentAtWhenNoOtherIs(t *testing.T) {
	comments := []Comment{{Text: "plain"}, {Text: aGateUpdateThatRepeatsTheHeadings}}
	if got := closingCommentAt(comments); got != 1 {
		t.Errorf("expected the only comment with the section at 1, got %d", got)
	}
}

func TestARescopeAnswerIgnoresACommentThatPointsBack(t *testing.T) {
	n, c, _ := rescopedStory(func(committed time.Time) []Comment {
		return []Comment{
			rescopeComment("why", "1. One.\n2. Two, reworded.", committed.Add(10*time.Minute)),
			{Author: "Mayor", Created: committed.Add(20 * time.Minute), Text: aGateUpdateThatRepeatsTheHeadings},
		}
	})
	answer, err := n.rescopeAnswer(context.Background(), c, &NextReport{}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if answer.answered {
		t.Errorf("expected a comment that only points back not to answer the re-scope")
	}
	if len(answer.nearMisses) != 1 {
		t.Errorf("expected the comment named among those that do not count, got %q", answer.nearMisses)
	}
}
