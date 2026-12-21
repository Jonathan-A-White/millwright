package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// aLandedStoryWithComments is mw-gq6.40 with the comments given, oldest first.
func aLandedStoryWithComments(t *testing.T, comments ...string) *apptest.FakeTracker {
	t.Helper()
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.40", "A landed story", "vps")
	for _, text := range comments {
		if err := tracker.CommentOnStory(context.Background(), "mw-gq6.40", text); err != nil {
			t.Fatalf("commenting: %v", err)
		}
	}
	return tracker
}

const closingWithHowTo = "Done.\n\nHOW TO CHECK IT, for the Governor:\n1. Open the page.\n\nFor the rig memory: nothing"

func plainNoteOn(tracker *apptest.FakeTracker) application.Note {
	return application.Note{Tracker: tracker, Now: func() time.Time { return statusNow }}
}

func TestAVerifiedNoteOnABeadWaitingForTheGovernorsUseIsRefused(t *testing.T) {
	tracker := aLandedStoryWithComments(t, closingWithHowTo)
	before := len(tracker.Comments("mw-gq6.40"))

	_, err := plainNoteOn(tracker).Run(context.Background(), "mw-gq6.40", "VERIFIED by full run, 3 of 3 pass")

	if err == nil {
		t.Fatalf("expected the note refused, it was written")
	}
	for _, want := range []string{"mw-gq6.40", "HOW TO CHECK IT", "his use", "CHECKED by full run"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to hold %q, got %q", want, err.Error())
		}
	}
	if got := len(tracker.Comments("mw-gq6.40")); got != before {
		t.Errorf("expected nothing written, comments went from %d to %d", before, got)
	}
}

func TestAVerifiedNoteIsWrittenWhereTheRefusalDoesNotApply(t *testing.T) {
	for name, tc := range map[string]struct {
		comments []string
		text     string
	}{
		"no HOW TO CHECK IT":       {[]string{"Done.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"}, "VERIFIED by full run, 3 of 3 pass"},
		"his use said":             {[]string{closingWithHowTo}, "VERIFIED by the Governor's use, it works"},
		"his use said, lower case": {[]string{closingWithHowTo}, "VERIFIED by his use on the phone"},
		"already verified":         {[]string{closingWithHowTo, "VERIFIED by his use"}, "VERIFIED again by full run"},
		"CHECKED is not the word":  {[]string{closingWithHowTo}, "CHECKED by full run, 3 of 3 pass"},
		"VERIFIED not the first":   {[]string{closingWithHowTo}, "Note: VERIFIED by full run"},
	} {
		t.Run(name, func(t *testing.T) {
			tracker := aLandedStoryWithComments(t, tc.comments...)
			before := len(tracker.Comments("mw-gq6.40"))
			if _, err := plainNoteOn(tracker).Run(context.Background(), "mw-gq6.40", tc.text); err != nil {
				t.Fatalf("expected the note written, got %v", err)
			}
			if got := len(tracker.Comments("mw-gq6.40")); got != before+1 {
				t.Errorf("expected one comment written, comments went from %d to %d", before, got)
			}
		})
	}
}

func TestAVerifiedNoteOnABeadWhoseVerifiedWasWithdrawnIsRefused(t *testing.T) {
	tracker := aLandedStoryWithComments(t, closingWithHowTo, "VERIFIED by full run", "UNVERIFIED: written in error")
	if _, err := plainNoteOn(tracker).Run(context.Background(), "mw-gq6.40", "VERIFIED by full run"); err == nil {
		t.Fatalf("expected the note refused after the withdrawal")
	}
}
