package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2237: mw verify confirm, mw close-fixed and mw dispatch's close of a
// bug found fixed on main closed a story and ran no paced list, so a list naming
// it waited for the next landing or for a hand.

// unreadableLists is a PacedLists that cannot be read, so that every run of the
// lists fails.
type unreadableLists struct{}

func (unreadableLists) PacedLists(context.Context) ([]application.PacedList, error) {
	return nil, errors.New("the vault is not there")
}

var failingPaced = application.PacedAfterLanding{Lists: unreadableLists{}}

func expectPacedFor(t *testing.T, rec *pacedRecorder, id string) {
	t.Helper()
	if len(rec.asked) != 1 || !slices.Equal(rec.asked[0], []string{id}) {
		t.Fatalf("expected the paced lists run once for %s, got %v", id, rec.asked)
	}
}

func TestVerifyConfirmReleasesThePacedLists(t *testing.T) {
	ctx := context.Background()
	t.Run("the demo it closed", func(t *testing.T) {
		r := newConfirmRig(t)
		rec := &pacedRecorder{}
		confirm := r.confirm()
		confirm.Paced = rec
		if err := confirm.Run(ctx, application.VerifyConfirmRequest{Bead: "d-1", Txid: "direct:aaa"}); err != nil {
			t.Fatal(err)
		}
		expectPacedFor(t, rec, "d-1")
		if said := r.out.String(); !strings.Contains(said, "released 1: p-2") {
			t.Errorf("expected what the list did to be said, got:\n%s", said)
		}
	})
	t.Run("a bead it only commented on", func(t *testing.T) {
		r := newConfirmRig(t)
		rec := &pacedRecorder{}
		r.beads.Details = map[string]application.StoryDetail{
			"s-1": {Story: domain.Story{ID: "s-1", Title: "Story s-1"}, Status: application.StatusClosed},
		}
		confirm := r.confirm()
		confirm.Paced = rec
		if err := confirm.Run(ctx, application.VerifyConfirmRequest{Bead: "s-1", Txid: "direct:bbb", Shows: "the lamp lit"}); err != nil {
			t.Fatal(err)
		}
		if len(rec.asked) != 0 {
			t.Errorf("nothing was closed, so no list is run, got %v", rec.asked)
		}
	})
	t.Run("a list that fails", func(t *testing.T) {
		r := newConfirmRig(t)
		confirm := r.confirm()
		confirm.Paced = failingPaced
		if err := confirm.Run(ctx, application.VerifyConfirmRequest{Bead: "d-1", Txid: "direct:aaa"}); err != nil {
			t.Fatalf("a list that fails must not fail the confirm: %v", err)
		}
		if len(r.beads.Shut) != 1 || r.beads.Shut[0].ID != "d-1" {
			t.Errorf("expected d-1 closed, got %+v", r.beads.Shut)
		}
		if note, _ := r.notes.Note(ctx, application.PosternQuestionKey("d-1")); note != "" {
			t.Errorf("the card should still be cleared, got %q", note)
		}
		if said := r.out.String(); !strings.Contains(said, "the paced lists could not be read") {
			t.Errorf("expected the failure to be said, got:\n%s", said)
		}
	})
}

func TestVerifyConfirmClosesADemoByItsTitle(t *testing.T) {
	ctx := context.Background()
	r := newConfirmRig(t)
	r.beads.Details = map[string]application.StoryDetail{
		"d-9": {Story: domain.Story{ID: "d-9", Title: "Demo: the new button"}, Status: application.StatusHeld},
	}
	rec := &pacedRecorder{}
	confirm := r.confirm()
	confirm.Paced = rec
	err := confirm.Run(ctx, application.VerifyConfirmRequest{Bead: "d-9", Txid: "direct:aaa", Shows: "the button works"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.beads.Shut) != 1 || r.beads.Shut[0].ID != "d-9" {
		t.Fatalf("expected the demo held by its title closed, got %+v\n%s", r.beads.Shut, r.out.String())
	}
	expectPacedFor(t, rec, "d-9")
}

func TestCloseFixedReleasesThePacedLists(t *testing.T) {
	ctx := context.Background()
	t.Run("the story it closed", func(t *testing.T) {
		closer, _, _, _, out := aStoryFixedOnMain(t, "vps")
		rec := &pacedRecorder{}
		closer.Paced = rec
		if _, err := closer.Run(ctx, "mw-gq6.1", fixedCommit); err != nil {
			t.Fatal(err)
		}
		expectPacedFor(t, rec, "mw-gq6.1")
		if !strings.Contains(out.String(), "released 1: p-2") {
			t.Errorf("expected what the list did in the report, got:\n%s", out)
		}
	})
	t.Run("a story closed already", func(t *testing.T) {
		closer, _, _, _, _ := aStoryFixedOnMain(t, "vps")
		if _, err := closer.Run(ctx, "mw-gq6.1", fixedCommit); err != nil {
			t.Fatal(err)
		}
		rec := &pacedRecorder{}
		closer.Paced = rec
		if _, err := closer.Run(ctx, "mw-gq6.1", fixedCommit); err != nil {
			t.Fatal(err)
		}
		if len(rec.asked) != 0 {
			t.Errorf("this run closed nothing, so no list is run, got %v", rec.asked)
		}
	})
	t.Run("a commit that is not on main", func(t *testing.T) {
		closer, _, _, _, _ := aStoryFixedOnMain(t, "vps")
		rec := &pacedRecorder{}
		closer.Paced = rec
		if _, err := closer.Run(ctx, "mw-gq6.1", "0123456789"); err == nil {
			t.Fatal("expected a refusal")
		}
		if len(rec.asked) != 0 {
			t.Errorf("nothing was closed, so no list is run, got %v", rec.asked)
		}
	})
	t.Run("a list that fails", func(t *testing.T) {
		closer, tracker, _, _, out := aStoryFixedOnMain(t, "vps")
		closer.Paced = failingPaced
		report, err := closer.Run(ctx, "mw-gq6.1", fixedCommit)
		if err != nil {
			t.Fatalf("a list that fails must not fail the command: %v", err)
		}
		if detail, _ := tracker.ShowStory(ctx, "mw-gq6.1"); detail.Status != apptest.StatusClosed || !report.Closed || !report.WorktreeRemoved {
			t.Errorf("expected the story closed and tidied, got %s and %+v", detail.Status, report)
		}
		if !strings.Contains(out.String(), "the paced lists could not be read") {
			t.Errorf("expected the failure to be noted, got:\n%s", out)
		}
	})
}

func TestRecheckCloseReleasesThePacedLists(t *testing.T) {
	ctx := context.Background()
	setUp := func(t *testing.T, passed bool) (application.Dispatch, *apptest.FakeTracker) {
		dispatch, tracker, _, _, _ := aFactory(t)
		aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
		dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{
			Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: passed, Tests: 3, Tail: "  3 passed\n",
		}}
		return dispatch, tracker
	}
	t.Run("the bug it closed", func(t *testing.T) {
		dispatch, _ := setUp(t, true)
		rec := &pacedRecorder{}
		dispatch.Paced = rec
		report, err := dispatch.Run(ctx)
		if err != nil {
			t.Fatal(err)
		}
		expectPacedFor(t, rec, "mw-gq6.1")
		if !strings.Contains(strings.Join(report.Notes, "\n"), "released 1: p-2") {
			t.Errorf("expected the report to say what the list did, got %v", report.Notes)
		}
	})
	t.Run("a bug it did not close", func(t *testing.T) {
		dispatch, _ := setUp(t, false)
		rec := &pacedRecorder{}
		dispatch.Paced = rec
		if _, err := dispatch.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if len(rec.asked) != 0 {
			t.Errorf("nothing was closed, so no list is run, got %v", rec.asked)
		}
	})
	t.Run("a list that fails", func(t *testing.T) {
		dispatch, tracker := setUp(t, true)
		dispatch.Paced = failingPaced
		report, err := dispatch.Run(ctx)
		if err != nil {
			t.Fatalf("a list that fails must not fail the dispatch: %v", err)
		}
		if tracker.CloseReason("mw-gq6.1") == "" || len(report.FixedOnMain) != 1 || len(report.Failed) != 0 {
			t.Errorf("expected the bug closed as fixed on main, got %+v", report)
		}
		if !strings.Contains(strings.Join(report.Notes, "\n"), "the paced lists could not be read") {
			t.Errorf("expected the failure to be noted, got %v", report.Notes)
		}
	})
}

// A demo the landing holds by its title alone (hitl added, no demo label) is in
// his review queue as a labelled one is; an ordinary story whose title only
// begins with the letters is not.
func TestQueuedDemosHoldsADemoWaitingUnderItsTitle(t *testing.T) {
	work := application.WorkInHand{Ready: []application.StoryDetail{
		{Story: domain.Story{ID: "held", Title: "Demo: the new button"}, Status: application.StatusOpen, Labels: []string{application.LabelHitl}},
		{Story: domain.Story{ID: "unbuilt", Title: "Demote the log level"}, Status: application.StatusOpen},
	}}
	got := application.QueuedDemos(work)
	if len(got) != 1 || got[0].Story.ID != "held" {
		t.Errorf("expected the held title demo alone, got %+v", got)
	}
}
