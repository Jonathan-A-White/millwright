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

// mw-gq6.2284: a Tester story that mw dispatch closed as landed already was
// given no owed record, so no paced list naming it was run.
func TestATesterStoryFoundLandedReleasesThePacedLists(t *testing.T) {
	ctx := context.Background()
	setUp := func(t *testing.T) (*aLandedStory, *pacedAsked) {
		s, paced := newALandedStory(t), &pacedAsked{}
		s.tick.Paced = paced
		mustDo(t, s.tracker.SetLabels("mw-x.1", application.LabelTester))
		mustDo(t, s.vault.AppendToLedger(ctx, "builder", "| 2026-12-24 | mw-x.1 | landed on main | |"))
		s.leaseLapsed(t)
		return s, paced
	}
	// expectNoMailAndNoRecord: the Tester's verdict is its own to mail.
	expectNoMailAndNoRecord := func(t *testing.T, s *aLandedStory) {
		t.Helper()
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail for a Tester story, got %+v", mails)
		}
		if bugs := s.findingBugs(t); len(bugs) != 0 {
			t.Errorf("expected nothing filed for a Tester story, got %+v", bugs)
		}
		owed, err := s.marks.Owed(ctx)
		mustDo(t, err)
		if len(owed) != 0 {
			t.Errorf("expected nothing left owed, got %v", owed)
		}
	}

	t.Run("closed by the tick", func(t *testing.T) {
		s, paced := setUp(t)

		report := s.dispatch(t)
		s.dispatch(t)

		if len(report.LandedAlready) != 1 {
			t.Fatalf("expected the story found landed already, got %+v", report)
		}
		paced.expectAskedOnceFor(t, "mw-x.1", report)
		expectNoMailAndNoRecord(t, s)
	})

	t.Run("a tick that ended at the lists", func(t *testing.T) {
		s, paced := setUp(t)
		paced.dies = true
		func() {
			defer func() {
				if got := recover(); got != processGone {
					t.Errorf("expected the tick to end at the paced lists, got %v", got)
				}
			}()
			_, _ = s.tick.Run(ctx)
		}()

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
		expectNoMailAndNoRecord(t, s)
	})

	t.Run("a close refused until the next tick", func(t *testing.T) {
		s, paced := setUp(t)
		refused := s.tick
		refused.Tracker = refusesClose{s.tracker}
		_, err := refused.Run(ctx)
		mustDo(t, err)
		if len(paced.asked) != 0 {
			t.Fatalf("expected no list run for a story left open, got %v", paced.asked)
		}

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
		expectNoMailAndNoRecord(t, s)
	})
}

// mw-gq6.2321: mw dispatch closed a story it found landed though the owed
// records could not be read or written, so its mail, its findings and the paced
// lists naming it were lost.

// unreadableOwed is close-out marks whose owed records cannot be read.
type unreadableOwed struct{ *apptest.FakeCloseOutMarks }

func (unreadableOwed) Owed(context.Context) (map[string]string, error) {
	return nil, errors.New("the records are out of reach")
}

// unwritableOwed is close-out marks that can keep no owed record.
type unwritableOwed struct{ *apptest.FakeCloseOutMarks }

func (unwritableOwed) Owe(context.Context, string, string) error {
	return errors.New("the disk is full")
}

// aStoryLandedWithoutItsClose is a story whose close-out ended after its push,
// with no record left and the claim's lease run out.
func aStoryLandedWithoutItsClose(t *testing.T) (*aLandedStory, *pacedAsked) {
	t.Helper()
	s, paced := newALandedStory(t), &pacedAsked{}
	s.closeOutEndingAfterThePush(t)
	s.leaseLapsed(t)
	s.tick.Paced = paced
	return s, paced
}

// expectStillClaimed: the story is open, claimed and unheld, nothing is mailed
// or run, and the report says why.
func expectStillClaimed(t *testing.T, s *aLandedStory, paced *pacedAsked, report application.DispatchReport, why string) {
	t.Helper()
	detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, err)
	if detail.Closed() || detail.Assignee == "" || slices.Contains(detail.Labels, application.LabelHitl) {
		t.Fatalf("expected the story still open, claimed and not held, got %+v\n%v", detail, report.Notes)
	}
	if mails := s.landedMails(t); len(mails) != 0 || len(paced.asked) != 0 || len(report.LandedAlready) != 0 {
		t.Errorf("expected no mail, no list and nothing closed, got %+v, %v and %+v", mails, paced.asked, report.LandedAlready)
	}
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, "mw-x.1: ") || !strings.Contains(said, why) {
		t.Errorf("expected the report to say %q of the story, got:\n%s", why, said)
	}
}

func TestAStoryFoundLandedWithUnreadableRecordsStillRunsThePacedLists(t *testing.T) {
	s, paced := aStoryLandedWithoutItsClose(t)
	s.tick.CloseOuts = unreadableOwed{s.marks}

	expectStillClaimed(t, s, paced, s.dispatch(t), "the records are out of reach")

	s.tick.CloseOuts = s.marks
	report := s.dispatch(t)
	s.dispatch(t)

	if detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1"); err != nil || !detail.Closed() {
		t.Fatalf("expected the story closed, got %+v and %v", detail, err)
	}
	s.expectFiledAndMailedOnce(t)
	paced.expectAskedOnceFor(t, "mw-x.1", report)
}

func TestADemoFoundLandedWithUnreadableRecordsIsNotHeld(t *testing.T) {
	s, paced := aDemoLandedAlready(t), &pacedAsked{}
	s.tick.Paced = paced
	s.tick.CloseOuts = unreadableOwed{s.marks}

	expectStillClaimed(t, s, paced, s.dispatch(t), "the records are out of reach")

	s.tick.CloseOuts = s.marks
	s.dispatch(t)

	s.expectDemoHeld(t)
	s.expectDemoFiledAndMailedOnce(t)
}

func TestAStoryFoundLandedWhoseRecordCannotBeWrittenIsNotClosed(t *testing.T) {
	s, paced := aStoryLandedWithoutItsClose(t)
	s.tick.CloseOuts = unwritableOwed{s.marks}

	expectStillClaimed(t, s, paced, s.dispatch(t), "the disk is full")

	s.tick.CloseOuts = s.marks
	report := s.dispatch(t)

	s.expectFiledAndMailedOnce(t)
	paced.expectAskedOnceFor(t, "mw-x.1", report)
}
