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
