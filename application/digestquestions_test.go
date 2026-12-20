package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func cardComment(n int) string {
	return fmt.Sprintf("QUESTION 2026-12-%02dT11:00:00Z asked by postern, txid t%d: Which way? (recommended A; options A | B)", n, n)
}

// mw-gq6.2061: the cards sent since the newest ANSWER are the ones unanswered.
func TestAnswerStartsTheCountOfUnansweredCardsOver(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Asked, answered, asked again"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.2", Title: "Asked twice, then a new question held"})
	for _, c := range []string{cardComment(1), cardComment(2), "ANSWER 2026-12-03T09:00:00Z: A", cardComment(4)} {
		mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", c))
	}
	for _, c := range []string{cardComment(1), cardComment(2), application.QuestionForMondayPrefix + " A new question?"} {
		mustDo(t, tracker.CommentOnStory(ctx, "mw-e.2", c))
	}

	reading, err := application.QuestionReader{Tracker: tracker, ProvisionalAfter: 2}.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reading.Twice) != 0 {
		t.Errorf("twice unanswered = %+v, want none: mw-e.1 was answered between its cards, and mw-e.2's newest question is a new one", reading.Twice)
	}
	if len(reading.Held) != 1 || reading.Held[0].Bead != "mw-e.2" {
		t.Errorf("held = %+v, want mw-e.2's new question", reading.Held)
	}
}

func TestTwiceUnansweredNamesTheNewestCardsQuestionAndHowManyCards(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "Asked three times"})
	for n := 1; n <= 3; n++ {
		mustDo(t, tracker.CommentOnStory(ctx, "mw-e.1", cardComment(n)))
	}
	text, err := application.QuestionListing{Reader: application.QuestionReader{Tracker: tracker, ProvisionalAfter: 2}}.Text(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := application.DigestTwiceHeading + "\n- mw-e.1: Which way? (3 cards, no answer)\n"
	if text != want {
		t.Errorf("listing = %q, want %q", text, want)
	}
	if off, _ := (application.QuestionListing{Reader: application.QuestionReader{Tracker: tracker}}).Text(ctx); strings.Contains(off, "twice") {
		t.Errorf("with provisional_after 0 the listing has a heading: %q", off)
	}
}
