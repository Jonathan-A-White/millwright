package application_test

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A later comment that says it adds nothing beyond the closing comment does not
// withdraw the closing comment's findings or memory lines, and is not itself a
// finding or a malformed line (mw-gq6.1897).
func TestALaterCommentThatAddsNothingBeyondTheClosingCommentHidesNothingOfIt(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nInternal: nothing for the Governor to look at\nFound, not fixed:\n"+
		"A is wrong (a.go:1)\nB is wrong (b.go:2)\n\nFor the rig memory:\n"+
		"mw memory add millwright --kind gotcha --subject a.go --source mw-x.1 \"First fact.\"\n"+
		"mw memory add millwright --kind decision --subject b.go --source mw-x.1 \"Second fact.\""))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Gate update.\nInternal: nothing for the Governor to look at\n"+
		"Found, not fixed: nothing beyond the two lines in my closing comment.\n"+
		"For the rig memory: nothing beyond the two lines in my closing comment"))
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	before := tracker.Stories()

	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: mailbox,
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")

	if err != nil || report.Refused || !report.Landed {
		t.Fatalf("expected the story landed, got err %v and %+v", err, report)
	}
	filed := theTestersFiled(t, tracker, before)
	var titles []string
	for _, d := range filed {
		titles = append(titles, d.Story.Title)
	}
	if want := []string{"[bug] A is wrong (a.go:1)", "[bug] B is wrong (b.go:2)"}; !slices.Equal(titles, want) {
		t.Errorf("expected the two findings of the closing comment filed and no other, got %q", titles)
	}
	mail, _ := mailbox.Inbox(ctx, application.MayorMailbox)
	var landed string
	for _, m := range mail {
		if strings.HasPrefix(m.Subject, application.MailLanded) {
			landed = m.Body
		}
	}
	for _, want := range []string{"First fact.", "Second fact."} {
		if !strings.Contains(landed, want) {
			t.Errorf("expected the Landed mail to print the memory line %q, got:\n%s", want, landed)
		}
	}
	if strings.Contains(landed, "MALFORMED") || strings.Contains(landed, "nothing beyond") {
		t.Errorf("expected no malformed line in the Landed mail, got:\n%s", landed)
	}
}

func TestASectionThatPointsBackToAnEarlierCommentSaysNothing(t *testing.T) {
	for _, line := range []string{
		"nothing beyond the two lines in my closing comment.",
		"Nothing new.", "none beyond the above", "nothing more (see the closing comment)",
		"as in my closing comment", "Same as above.",
	} {
		if got := application.ParseFoundNotFixed("Found, not fixed: " + line); !got.Found || len(got.Lines) != 0 {
			t.Errorf("expected %q to be no finding, got %+v", line, got)
		}
		if got := application.ParseFactProposals("For the rig memory: " + line); !got.Found || len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Errorf("expected %q to be the word nothing for the rig memory, got %+v", line, got)
		}
	}
	for _, line := range []string{"Nothing stops the clock when the slot is held (a.go:1)", "Nothing newer than main is read (a.go:2)"} {
		if got := application.ParseFoundNotFixed("Found, not fixed: " + line); len(got.Lines) != 1 {
			t.Errorf("expected %q to be a finding, got %+v", line, got)
		}
	}
}

func TestAWhatsNewLineThatPointsBackIsNotTheNote(t *testing.T) {
	got, ok := domain.NewestWhatsNew([]string{"What's new: Fixed: A thing works.", "What's new: nothing beyond my closing comment."})
	if !ok || got.Text != "A thing works." {
		t.Errorf("expected the earlier note, got %+v %v", got, ok)
	}
}

func TestADocsLineThatPointsBackIsNotTheReading(t *testing.T) {
	if got := application.ParseDocsReading("Docs: as in my closing comment"); got.Found {
		t.Errorf("expected no reading, got %+v", got)
	}
}
