package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2027: a story a Builder handed back is held by mw's own HELD: comment.
// mw next --no-dispatch with --met-by-mayor or --rescoped-by-mayor queued it for
// batch landing and left it held, so every batch left it out; and mw release
// called mw's hand-back hold the Governor's word.

// aHandedBackStoryOnABatchRig hands mw-gq6.9 back (held, by mw's comment) and
// returns the tracker and a way to run mw next on it as the Mayor on a rig that
// lands in batches.
func aHandedBackStoryOnABatchRig(t *testing.T) (*apptest.FakeTracker, func(func(*application.Next)) (application.NextReport, error)) {
	t.Helper()
	dispatch, tracker, _, runner, _ := aFactory(t)
	tracker.AddFormula("tdd-feature",
		application.FormulaStep{Title: "Understand {{story}}: {{title}}"},
		application.FormulaStep{Title: "Implement until green"},
		application.FormulaStep{Title: "Write the closing comment"},
	)
	now := time.Date(2026, 12, 16, 8, 44, 0, 0, time.UTC)
	committed := now.Add(-30 * time.Hour)
	lands := &aCommittedLanding{aLandingLanding{fakeRetryLanding{AheadCount: 1}}, committed}
	dispatch.Now, dispatch.Landing = func() time.Time { return now }, lands
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	mustDo(t, tracker.SetLeaseExpires("mw-gq6.9", now.Add(-33*time.Hour)))
	mustDo(t, tracker.CommentOnStoryAt("mw-gq6.9", aHandedBackComment, committed.Add(time.Hour)))
	runner.Exit(startOldSession(t, runner, "mw-gq6.9"), 1)
	if _, err := dispatch.Run(context.Background()); err != nil {
		t.Fatalf("expected the stale claim to be given back, got %v", err)
	}
	vault := newFakeVault()
	vault.written["mw-gq6.9/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	run := func(flags func(*application.Next)) (application.NextReport, error) {
		next := application.Next{
			Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: aBatchRigsRules{},
			Checks: &scriptedChecks{passes: []bool{true, true}}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
			Seat: "builder", Host: "vps", Remote: "origin",
			Rigs: map[string]string{"millwright": "/rigs/millwright"},
			Out:  io.Discard, Err: io.Discard,
		}
		flags(&next)
		return next.Run(context.Background(), "mw-gq6.9")
	}
	if report, _ := run(func(*application.Next) {}); report.Reason != application.ReasonOpenSteps {
		t.Fatalf("expected the hand-back held for %s, got %+v", application.ReasonOpenSteps, report)
	}
	if got := statusOf(t, tracker, "mw-gq6.9"); got != application.StatusHeld {
		t.Fatalf("expected the handed-back story held, got %q", got)
	}
	return tracker, run
}

func TestAHandedBackStoryQueuedOnTheMayorsWordIsNoLongerHeld(t *testing.T) {
	for name, flags := range map[string]func(*application.Next){
		"rescoped": func(n *application.Next) { n.RescopedByMayor = "reworded" },
		"met":      func(n *application.Next) { n.MetByMayor, n.MetByMayorGiven = "read it and ran the tests", true },
	} {
		tracker, run := aHandedBackStoryOnABatchRig(t)
		report, err := run(flags)
		if err != nil || !report.Queued {
			t.Fatalf("%s: expected the story queued, got err %v and %+v", name, err, report)
		}
		if got := statusOf(t, tracker, "mw-gq6.9"); got == application.StatusHeld {
			t.Errorf("%s: expected the queued story not held, so a batch takes it, got %q", name, got)
		}
		held, err := tracker.HeldStories(context.Background())
		mustDo(t, err)
		for _, story := range (application.WorkInHand{Held: held}).QueuedHeld() {
			if story.Story.ID == "mw-gq6.9" {
				t.Errorf("%s: expected the batch's left-out list not to name the story", name)
			}
		}
	}
}

func TestMwReleaseDoesNotCallAHandBackHoldTheGovernorsWord(t *testing.T) {
	tracker, _ := aHandedBackStoryOnABatchRig(t)
	_, err := application.Release{Tracker: tracker, Out: io.Discard}.Run(context.Background(), "mw-gq6.9")
	if err == nil {
		t.Fatalf("expected the release of the hand-back hold refused, as before")
	}
	if strings.Contains(err.Error(), "Governor's word") {
		t.Errorf("expected the refusal not to call mw's hand-back hold the Governor's word, got:\n%v", err)
	}
	if !strings.Contains(err.Error(), "hand") || !strings.Contains(err.Error(), "--over-hold") {
		t.Errorf("expected the refusal to name the hand-back and the way over it, got:\n%v", err)
	}
}

func TestAHandedBackStoryAlsoHeldOnTheGovernorsWordStaysHeldWhenQueued(t *testing.T) {
	tracker, run := aHandedBackStoryOnABatchRig(t)
	mustDo(t, tracker.CommentOnStory(context.Background(), "mw-gq6.9", "HELD: the Governor wants to read this one first"))
	report, err := run(func(n *application.Next) { n.RescopedByMayor = "reworded" })
	if err != nil || !report.Queued {
		t.Fatalf("expected the story queued, got err %v and %+v", err, report)
	}
	if got := statusOf(t, tracker, "mw-gq6.9"); got != application.StatusHeld {
		t.Errorf("expected a hold on the Governor's word kept, got %q", got)
	}
}
