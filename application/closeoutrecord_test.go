package application_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2157: a close-out whose process ends after it closed the story and
// before its Landed mail lost the story's 'Found, not fixed' findings, and
// nothing said so: the bead is closed, so 'Close-out died' never looks at it,
// and mw next run again refuses a closed story.

// diesOnClose is a tracker under a close-out whose process ends as soon as the
// story's close is written: the close lands and nothing after it runs.
type diesOnClose struct {
	*apptest.FakeTracker
	story string
}

func (d diesOnClose) CloseStory(ctx context.Context, id, reason string) error {
	err := d.FakeTracker.CloseStory(ctx, id, reason)
	if err == nil && id == d.story {
		panic(processGone)
	}
	return err
}

const processGone = "the close-out's process is gone"

// aLandedStory is a story whose session finished with a finding in its closing
// comment, and the close-out and the dispatch of one host over the same tracker,
// vault, mailbox and marks.
type aLandedStory struct {
	tracker *apptest.FakeTracker
	vault   *fakeVault
	mailbox *apptest.FakeMailbox
	marks   *apptest.FakeCloseOutMarks
	next    application.Next
	tick    application.Dispatch
}

func newALandedStory(t *testing.T) *aLandedStory {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	mustDo(t, tracker.ClaimStory(ctx, "mw-x.1"))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-x.1", "Done.\nFound, not fixed:\nA is wrong (a.go:1). AC: go test ./a passes. Size: S. By design? no\nFor the rig memory: nothing"))
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	s := &aLandedStory{tracker: tracker, vault: vault, mailbox: apptest.NewFakeMailbox(), marks: apptest.NewFakeCloseOutMarks()}
	rigs := map[string]string{"millwright": "/rigs/millwright"}
	s.next = application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: s.mailbox,
		CloseOuts: s.marks, Seat: "builder", Host: "laptop", Rigs: rigs,
		Out: io.Discard, Err: io.Discard,
	}
	s.tick = application.Dispatch{
		Tracker: tracker, Worktrees: &fakeWorktrees{}, Runner: apptest.NewFakeRunner(),
		Boot:    application.SeatBoot{Vault: vault, Seat: "builder", Host: "laptop"},
		Mailbox: s.mailbox, CloseOuts: s.marks, Host: "laptop", Rigs: rigs,
	}
	return s
}

// closeOutEndingOnClose runs the close-out up to the story's close, where its
// process ends. Its mark is still there, as a killed process leaves it.
func (s *aLandedStory) closeOutEndingOnClose(t *testing.T) {
	t.Helper()
	next := s.next
	next.Tracker = diesOnClose{FakeTracker: s.tracker, story: "mw-x.1"}
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		report, err := next.Run(context.Background(), "mw-x.1")
		t.Fatalf("expected the close-out to end at the close, got %v and %+v", err, report)
	}()
	detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, err)
	if !detail.Closed() {
		t.Fatalf("expected the story closed, got %+v", detail)
	}
	if got := s.landedMails(t); len(got) != 0 {
		t.Fatalf("expected no Landed mail yet, got %+v", got)
	}
}

// processGoneNow takes the dead close-out's mark away, as this host's marks do
// for a mark whose process has gone.
func (s *aLandedStory) processGoneNow(t *testing.T) {
	t.Helper()
	mustDo(t, s.marks.Clear(context.Background(), "mw-x.1"))
}

func (s *aLandedStory) dispatch(t *testing.T) application.DispatchReport {
	t.Helper()
	report, err := s.tick.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	return report
}

func (s *aLandedStory) landedMails(t *testing.T) []application.Message {
	t.Helper()
	inbox, err := s.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	return slices.DeleteFunc(inbox, func(m application.Message) bool {
		return !strings.HasPrefix(m.Subject, application.MailLanded+":")
	})
}

func (s *aLandedStory) findingBugs(t *testing.T) []application.StoryDetail {
	t.Helper()
	var bugs []application.StoryDetail
	for _, id := range s.tracker.Stories() {
		detail, err := s.tracker.ShowStory(context.Background(), id)
		mustDo(t, err)
		if slices.Contains(detail.Labels, application.LabelFoundAtClose) {
			bugs = append(bugs, detail)
		}
	}
	return bugs
}

func TestACloseOutThatEndsAfterTheCloseHasItsFindingsFiledAndItsMailSentByTheNextTick(t *testing.T) {
	s := newALandedStory(t)
	s.closeOutEndingOnClose(t)
	s.processGoneNow(t)

	s.dispatch(t)

	bugs := s.findingBugs(t)
	if len(bugs) != 1 || !strings.Contains(bugs[0].Description, "A is wrong (a.go:1)") || !strings.Contains(bugs[0].Description, "Seen by: mw-x.1") {
		t.Fatalf("expected the finding filed once, got %+v", bugs)
	}
	mails := s.landedMails(t)
	if len(mails) != 1 || mails[0].Subject != application.MailLanded+": A story" {
		t.Fatalf("expected one Landed mail to the Mayor, got %+v", mails)
	}
	if !strings.Contains(mails[0].Body, "Filed: "+bugs[0].Story.ID+", held.") {
		t.Errorf("expected the mail to name the bug filed, got:\n%s", mails[0].Body)
	}
}

func TestATickLeavesACloseOutStillRunningAloneAndASecondTickDoesNothingAgain(t *testing.T) {
	s := newALandedStory(t)
	s.closeOutEndingOnClose(t)

	// The mark is there: as far as this host knows the close-out still runs.
	s.dispatch(t)
	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 0 || len(mails) != 0 {
		t.Fatalf("expected a running close-out left alone, got bugs %+v and mails %+v", bugs, mails)
	}

	s.processGoneNow(t)
	s.dispatch(t)
	s.dispatch(t)

	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
		t.Fatalf("expected one bug and one mail after a second tick, got bugs %+v and mails %+v", bugs, mails)
	}
}

func TestACloseOutThatReachesItsMailOwesNothingToALaterTick(t *testing.T) {
	s := newALandedStory(t)
	if _, err := s.next.Run(context.Background(), "mw-x.1"); err != nil {
		t.Fatalf("closing out: %v", err)
	}

	s.dispatch(t)

	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
		t.Fatalf("expected one bug and one mail, got bugs %+v and mails %+v", bugs, mails)
	}
}

func TestAStoryClosedWithNoRecordOfAnOwedMailIsLeftAlone(t *testing.T) {
	s := newALandedStory(t)
	mustDo(t, s.tracker.SetStoryState(context.Background(), "mw-x.1", application.RunState, application.RunLanded, "landed"))
	mustDo(t, s.tracker.CloseStory(context.Background(), "mw-x.1", "landed"))

	s.dispatch(t)

	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 0 || len(mails) != 0 {
		t.Fatalf("expected the story left alone, got bugs %+v and mails %+v", bugs, mails)
	}
}

// diesBeforeClose is a close-out whose process ends as it goes to close the
// story: the record of what it owes is written, and the story is still open.
type diesBeforeClose struct{ *apptest.FakeTracker }

func (diesBeforeClose) CloseStory(context.Context, string, string) error { panic(processGone) }

// The record is written before the close, so a close-out that ends between the
// two still owes its mail: a tick leaves a story not closed yet, and the run of
// mw next that closes it sends the mail an earlier run never did, once.
func TestACloseOutRunAgainSendsTheMailOneThatEndedBeforeTheCloseStillOwes(t *testing.T) {
	s := newALandedStory(t)
	next := s.next
	next.Tracker = diesBeforeClose{s.tracker}
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		_, _ = next.Run(context.Background(), "mw-x.1")
		t.Fatal("expected the close-out to end at the close")
	}()
	s.processGoneNow(t)
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if _, kept := owed["mw-x.1"]; !kept {
		t.Fatalf("expected the mail recorded as owed before the close, got %v", owed)
	}

	if _, err := s.next.Run(context.Background(), "mw-x.1"); err != nil {
		t.Fatalf("closing out again: %v", err)
	}
	s.dispatch(t)

	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
		t.Fatalf("expected one bug and one mail, got bugs %+v and mails %+v", bugs, mails)
	}
}

// diesAfterPush is a close-out whose process ends once it has recorded
// run=landed, as one killed during the rig's after-landing command does: the
// push is done, the story is still open and no mail is recorded as owed.
type diesAfterPush struct{ *apptest.FakeTracker }

func (d diesAfterPush) SetStoryState(ctx context.Context, id, dimension, value, reason string) error {
	err := d.FakeTracker.SetStoryState(ctx, id, dimension, value, reason)
	if err == nil && value == application.RunLanded {
		panic(processGone)
	}
	return err
}

func (s *aLandedStory) closeOutEndingAfterThePush(t *testing.T) {
	t.Helper()
	next := s.next
	next.Tracker = diesAfterPush{s.tracker}
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		report, err := next.Run(context.Background(), "mw-x.1")
		t.Fatalf("expected the close-out to end after the push, got %v and %+v", err, report)
	}()
	detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, err)
	if detail.Closed() {
		t.Fatalf("expected the story still open, got %+v", detail)
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 0 {
		t.Fatalf("expected no mail recorded as owed, got %v", owed)
	}
	s.processGoneNow(t)
}

// leaseLapsed makes the next tick find the claim's session gone and its lease
// run out.
func (s *aLandedStory) leaseLapsed(t *testing.T) {
	t.Helper()
	now := time.Now().Add(time.Hour) // past the close-out mark on the tracker
	s.tick.Now = func() time.Time { return now }
	mustDo(t, s.tracker.SetLeaseExpires("mw-x.1", now.Add(-30*time.Minute)))
}

func (s *aLandedStory) expectFiledAndMailedOnce(t *testing.T) {
	t.Helper()
	bugs := s.findingBugs(t)
	if len(bugs) != 1 || !strings.Contains(bugs[0].Description, "A is wrong (a.go:1)") {
		t.Fatalf("expected the finding filed once, got %+v", bugs)
	}
	mails := s.landedMails(t)
	if len(mails) != 1 || mails[0].Subject != application.MailLanded+": A story" {
		t.Fatalf("expected one Landed mail to the Mayor, got %+v", mails)
	}
	if !strings.Contains(mails[0].Body, "sent late by mw dispatch on laptop") || !strings.Contains(mails[0].Body, bugs[0].Story.ID) {
		t.Errorf("expected the mail to say it was sent late and to name the bug filed, got:\n%s", mails[0].Body)
	}
}

// mw-gq6.2162: a close-out that ends after its push and before its close is
// closed by mw dispatch, which filed no findings and sent no Landed mail. The
// story is found landed in three ways, and each does both.
func TestAStoryFoundLandedAlreadyHasItsFindingsFiledAndItsMailSent(t *testing.T) {
	ways := map[string]func(*testing.T, *aLandedStory){
		"recorded run=landed": func(t *testing.T, s *aLandedStory) {},
		"its branch on the target": func(t *testing.T, s *aLandedStory) {
			s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
		},
		"the ledger says landed": func(t *testing.T, s *aLandedStory) {
			mustDo(t, s.tracker.SetStoryState(context.Background(), "mw-x.1", application.RunState, "running", "the run state was swept over"))
			mustDo(t, s.vault.AppendToLedger(context.Background(), "builder", "| 2026-12-24 | mw-x.1 | landed on main | |"))
		},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			s := newALandedStory(t)
			s.closeOutEndingAfterThePush(t)
			s.leaseLapsed(t)
			way(t, s)

			report := s.dispatch(t)
			if len(report.LandedAlready) != 1 {
				t.Fatalf("expected the story found landed already, got %+v", report)
			}
			s.expectFiledAndMailedOnce(t)

			s.dispatch(t)
			s.expectFiledAndMailedOnce(t)
		})
	}
}

func TestTheMailOfAStoryFoundLandedAlreadyIsTriedAgainOnTheNextTick(t *testing.T) {
	s := newALandedStory(t)
	s.closeOutEndingAfterThePush(t)
	s.leaseLapsed(t)
	s.mailbox.Err = errors.New("the mailbox is out of reach")

	s.dispatch(t)
	if detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1"); err != nil || !detail.Closed() {
		t.Fatalf("expected the story closed all the same, got %+v (%v)", detail, err)
	}

	s.mailbox.Err = nil
	s.dispatch(t)
	s.dispatch(t)

	s.expectFiledAndMailedOnce(t)
}

// refusesClose is a close-out whose close of the story fails, the rest of it
// running on: it mails the Mayor and leaves the story open.
type refusesClose struct{ *apptest.FakeTracker }

func (refusesClose) CloseStory(context.Context, string, string) error {
	return errors.New("the close is refused")
}

// A close-out that lost only the close has mailed the Mayor already, so the
// dispatch that closes the story sends no second mail.
func TestAStoryWhoseCloseOutSentItsMailButCouldNotCloseItIsMailedOnce(t *testing.T) {
	s := newALandedStory(t)
	next := s.next
	next.Tracker = refusesClose{s.tracker}
	if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
		t.Fatal("expected the close-out to say the story could not be closed")
	}
	s.processGoneNow(t)
	if got := s.landedMails(t); len(got) != 1 {
		t.Fatalf("expected the close-out to have mailed once, got %+v", got)
	}
	s.leaseLapsed(t)

	report := s.dispatch(t)
	s.dispatch(t)

	if len(report.LandedAlready) != 1 {
		t.Fatalf("expected the story found landed already, got %+v", report)
	}
	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
		t.Fatalf("expected one bug and one mail, got bugs %+v and mails %+v", bugs, mails)
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 0 {
		t.Fatalf("expected nothing left owed, got %v", owed)
	}
}

// A close-out whose close and mail both failed leaves the mail owed to the
// dispatch that closes the story.
func TestAStoryWhoseCloseOutCouldNeitherCloseNorMailIsMailedByDispatch(t *testing.T) {
	s := newALandedStory(t)
	next := s.next
	next.Tracker = refusesClose{s.tracker}
	s.mailbox.Err = errors.New("the mailbox is out of reach")
	if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
		t.Fatal("expected the close-out to say the story could not be closed")
	}
	s.processGoneNow(t)
	s.mailbox.Err = nil
	s.leaseLapsed(t)

	s.dispatch(t)
	s.dispatch(t)

	s.expectFiledAndMailedOnce(t)
}

// A batch writes no close-out marks, but a story it mailed and could not close is
// kept as mailed, so that whoever closes it sends no second mail.
func TestABatchStoryThatWasMailedButNotClosedIsKeptAsMailed(t *testing.T) {
	a := aBatchOf(t, 1)
	aQueuedInTheTracker(t, a)
	mailbox, marks := apptest.NewFakeMailbox(), apptest.NewFakeCloseOutMarks()
	a.land.Next.Worktrees = &fakeWorktrees{}
	a.land.Next.Mailbox, a.land.Next.CloseOuts = mailbox, marks
	a.land.Next.Tracker = refusesClose{a.tracker}

	a.run(t)
	var nr application.NextReport
	a.land.RecordLanded(context.Background(), "/rigs/millwright", a.report, &nr, func() {})

	mails, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if !slices.ContainsFunc(mails, func(m application.Message) bool { return strings.HasPrefix(m.Subject, application.MailLanded+":") }) {
		t.Fatalf("expected the batch to mail the story as landed, got %+v", mails)
	}
	owed, err := marks.Owed(context.Background())
	mustDo(t, err)
	if !strings.Contains(owed["mw-e.1"], `"sent":true`) {
		t.Fatalf("expected the story kept as mailed, got %v", owed)
	}
	// The host that closes it may not be the batch's, so the story says it too.
	detail, err := a.tracker.ShowStory(context.Background(), "mw-e.1")
	mustDo(t, err)
	if detail.LandedMailed != 1 {
		t.Errorf("expected the story to say attempt 1 was mailed, got %d", detail.LandedMailed)
	}
}

// pacedAsked is a PacedReleaser that keeps what it was asked. dies has the
// close-out's process end as it goes to run the lists, after its mail.
type pacedAsked struct {
	pacedRecorder
	dies bool
}

func (p *pacedAsked) ReleaseAfter(ctx context.Context, landed []string) []string {
	if p.dies {
		p.dies = false
		panic(processGone)
	}
	if len(landed) == 0 {
		return nil
	}
	return p.pacedRecorder.ReleaseAfter(ctx, landed)
}

func (p *pacedAsked) expectAskedOnceFor(t *testing.T, id string, report application.DispatchReport) {
	t.Helper()
	if len(p.asked) != 1 || strings.Join(p.asked[0], ",") != id {
		t.Fatalf("expected the paced lists run once for %s, got %v", id, p.asked)
	}
	if !strings.Contains(strings.Join(report.Notes, "\n"), "released 1: p-2") {
		t.Errorf("expected the dispatch's report to say what the list did, got %v", report.Notes)
	}
}

// mw-gq6.2164: a close-out that ends after its close never ran the paced lists
// naming the story, and neither did the late finish.
func TestALateFinishReleasesThePacedLists(t *testing.T) {
	setUp := func(t *testing.T) (*aLandedStory, *pacedAsked) {
		s, paced := newALandedStory(t), &pacedAsked{}
		s.next.Paced, s.tick.Paced = paced, paced
		return s, paced
	}

	t.Run("a close-out that ended at the close", func(t *testing.T) {
		s, paced := setUp(t)
		s.closeOutEndingOnClose(t)
		s.processGoneNow(t)

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
	})

	t.Run("a tick that ended at the lists sends no second mail", func(t *testing.T) {
		s, paced := setUp(t)
		s.closeOutEndingOnClose(t)
		s.processGoneNow(t)
		paced.dies = true
		func() {
			defer func() {
				if got := recover(); got != processGone {
					panic(got)
				}
			}()
			_, _ = s.tick.Run(context.Background())
			t.Fatal("expected the tick to end at the paced lists")
		}()

		report := s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
		s.expectOneBugAndOneMail(t)
	})

	t.Run("a close-out that ended after its mail, before the lists", func(t *testing.T) {
		s, paced := setUp(t)
		paced.dies = true
		func() {
			defer func() {
				if got := recover(); got != processGone {
					panic(got)
				}
			}()
			report, err := s.next.Run(context.Background(), "mw-x.1")
			t.Fatalf("expected the close-out to end at the paced lists, got %v and %+v", err, report)
		}()
		s.processGoneNow(t)

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
		s.expectOneBugAndOneMail(t)
	})

	t.Run("a close-out that mailed and could not close", func(t *testing.T) {
		s, paced := setUp(t)
		next := s.next
		next.Tracker = refusesClose{s.tracker}
		if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
			t.Fatal("expected the close-out to say the story could not be closed")
		}
		s.processGoneNow(t)
		s.leaseLapsed(t)

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.1", report)
		s.expectOneBugAndOneMail(t)
	})

	t.Run("a close-out that reached its lists owes nothing more", func(t *testing.T) {
		s, paced := setUp(t)
		if _, err := s.next.Run(context.Background(), "mw-x.1"); err != nil {
			t.Fatalf("closing out: %v", err)
		}

		s.dispatch(t)

		if len(paced.asked) != 1 {
			t.Errorf("expected the close-out alone to run the lists, got %v", paced.asked)
		}
		owed, err := s.marks.Owed(context.Background())
		mustDo(t, err)
		if len(owed) != 0 {
			t.Errorf("expected nothing left owed, got %v", owed)
		}
	})

	t.Run("not for a demo left waiting", func(t *testing.T) {
		s, paced := setUp(t)
		mustDo(t, s.tracker.SetLabels("mw-x.1", application.LabelDemo))
		next := s.next
		next.Tracker = diesAsDemoHeld{s.tracker}
		func() {
			defer func() {
				if got := recover(); got != processGone {
					panic(got)
				}
			}()
			report, err := next.Run(context.Background(), "mw-x.1")
			t.Fatalf("expected the close-out to end as the demo is held, got %v and %+v", err, report)
		}()
		s.processGoneNow(t)

		s.dispatch(t)

		if len(paced.asked) != 0 {
			t.Errorf("expected no list run for a demo left open, got %v", paced.asked)
		}
		if mails := s.landedMails(t); len(mails) != 1 {
			t.Errorf("expected the demo's owed mail sent, got %+v", mails)
		}
	})
}

// diesAsDemoHeld is a close-out whose process ends once it has given a demo's
// claim back, the last write of leaving it waiting for the Governor.
type diesAsDemoHeld struct{ *apptest.FakeTracker }

func (d diesAsDemoHeld) ReleaseClaimHeldBy(ctx context.Context, id, holder string, claimedAt time.Time) error {
	if err := d.FakeTracker.ReleaseClaimHeldBy(ctx, id, holder, claimedAt); err != nil {
		return err
	}
	panic(processGone)
}

// expectOneBugAndOneMail is for a mail the close-out sent itself: the late
// finish sends no second one.
func (s *aLandedStory) expectOneBugAndOneMail(t *testing.T) {
	t.Helper()
	if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
		t.Errorf("expected one bug and one mail, got bugs %+v and mails %+v", bugs, mails)
	}
}

// mw-gq6.2176: a batch landing kept no owed record before it closed its stories,
// so one that ended between the close and a story's mail lost that story's
// findings and Landed mail.

// aBatchThatLands is mw land of two queued stories, each with a finding in its
// closing comment, and the dispatch of the same host.
type aBatchThatLands struct {
	batch   aSetAsideBatch
	mailbox *apptest.FakeMailbox
	marks   *apptest.FakeCloseOutMarks
	tick    application.Dispatch
	report  application.BatchReport
}

// numberedBatch is records whose next batch is number 7.
type numberedBatch struct{ *batchFilesKept }

func (numberedBatch) NewBatch(context.Context, string) (int, error) { return 7, nil }

var batchFindings = map[string]string{"mw-e.1": "A is wrong (a.go:1)", "mw-e.2": "B is wrong (b.go:2)"}

func newABatchThatLands(t *testing.T) *aBatchThatLands {
	t.Helper()
	a := aBatchOf(t, 2)
	aQueuedInTheTracker(t, a)
	for id, finding := range batchFindings {
		mustDo(t, a.tracker.CommentOnStory(context.Background(), id, "Done.\nFound, not fixed:\n"+finding+". AC: go test ./a passes. Size: S. By design? no\nFor the rig memory: nothing"))
	}
	s := &aBatchThatLands{batch: a, mailbox: apptest.NewFakeMailbox(), marks: apptest.NewFakeCloseOutMarks()}
	rigs := map[string]string{"millwright": "/rigs/millwright"}
	n := &s.batch.land.Next
	n.Mailbox, n.CloseOuts, n.Rigs = s.mailbox, s.marks, rigs
	n.Worktrees, n.Slot = &fakeWorktrees{}, aSlot{}
	s.batch.land.Fix = false
	s.batch.land.Records = numberedBatch{&batchFilesKept{put: map[string]string{}}}
	s.tick = application.Dispatch{
		Tracker: a.tracker, Worktrees: &fakeWorktrees{}, Runner: apptest.NewFakeRunner(),
		Boot:    application.SeatBoot{Vault: n.Vault, Seat: "builder", Host: "laptop"},
		Mailbox: s.mailbox, CloseOuts: s.marks, Host: "laptop", Rigs: rigs,
	}
	return s
}

func (s *aBatchThatLands) land(t *testing.T) {
	t.Helper()
	report, err := s.batch.land.Run(context.Background(), "millwright")
	if err != nil {
		t.Fatalf("landing the batch: %v", err)
	}
	s.report = report
}

// endingBeforeTheMails lands the batch up to its first Landed mail, where mw
// land's process ends: every story is closed and none is mailed.
func (s *aBatchThatLands) endingBeforeTheMails(t *testing.T) {
	t.Helper()
	s.endingAt(t, "mail the Mayor")
}

// endingAt lands the batch up to the first step of the landed tail whose name
// begins with at, one after its closes and no later than its first mail, where
// mw land's process ends.
func (s *aBatchThatLands) endingAt(t *testing.T, at string) {
	t.Helper()
	s.batch.land.Next = s.batch.land.Next.WithTailTrace(func(step string) {
		if strings.HasPrefix(step, at) {
			panic(processGone)
		}
	})
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		s.land(t)
		t.Fatal("expected mw land to end before its mails")
	}()
	for id := range batchFindings {
		detail, err := s.batch.tracker.ShowStory(context.Background(), id)
		mustDo(t, err)
		if !detail.Closed() {
			t.Fatalf("expected %s closed, got %+v", id, detail)
		}
	}
	if got := s.landedMails(t); len(got) != 0 {
		t.Fatalf("expected no Landed mail yet, got %+v", got)
	}
}

// processGoneNow takes the dead mw land's marks away, as this host's marks do
// for a mark whose process has gone.
func (s *aBatchThatLands) processGoneNow(t *testing.T) {
	t.Helper()
	marks, err := s.marks.Read(context.Background())
	mustDo(t, err)
	for _, mark := range marks {
		mustDo(t, s.marks.Clear(context.Background(), mark.Story))
	}
}

func (s *aBatchThatLands) dispatch(t *testing.T) {
	t.Helper()
	if _, err := s.tick.Run(context.Background()); err != nil {
		t.Fatalf("dispatching: %v", err)
	}
}

func (s *aBatchThatLands) landedMails(t *testing.T) []application.Message {
	t.Helper()
	return (&aLandedStory{mailbox: s.mailbox}).landedMails(t)
}

// expectEachFiledAndMailedOnce wants one bug and one Landed mail for each story.
func (s *aBatchThatLands) expectEachFiledAndMailedOnce(t *testing.T) []application.Message {
	t.Helper()
	bugs := (&aLandedStory{tracker: s.batch.tracker}).findingBugs(t)
	if len(bugs) != 2 {
		t.Fatalf("expected a bug for each story's finding, got %+v", bugs)
	}
	for id, finding := range batchFindings {
		seen := 0
		for _, bug := range bugs {
			if strings.Contains(bug.Description, finding) && strings.Contains(bug.Description, "Seen by: "+id) {
				seen++
			}
		}
		if seen != 1 {
			t.Errorf("expected the finding of %s filed once, got %d in %+v", id, seen, bugs)
		}
	}
	mails := s.landedMails(t)
	if len(mails) != 2 {
		t.Fatalf("expected one Landed mail for each story, got %+v", mails)
	}
	for id := range batchFindings {
		if n := len(slices.DeleteFunc(slices.Clone(mails), func(m application.Message) bool {
			return m.Subject != application.MailLanded+": The story "+id
		})); n != 1 {
			t.Errorf("expected one Landed mail for %s, got %d in %+v", id, n, mails)
		}
	}
	return mails
}

func (s *aBatchThatLands) expectNothingLeftOwed(t *testing.T) {
	t.Helper()
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	marks, err := s.marks.Read(context.Background())
	mustDo(t, err)
	if len(owed) != 0 || len(marks) != 0 {
		t.Errorf("expected no record and no mark left, got records %v and marks %+v", owed, marks)
	}
}

func TestABatchThatEndsAfterTheCloseHasItsFindingsFiledAndItsMailSent(t *testing.T) {
	s := newABatchThatLands(t)
	s.endingBeforeTheMails(t)
	s.processGoneNow(t)

	s.dispatch(t)
	s.dispatch(t)

	mails := s.expectEachFiledAndMailedOnce(t)
	for _, mail := range mails {
		for _, want := range []string{"landed by mw land in batch 7 of millwright (mw-e.1, mw-e.2), whose commit batchcommit1 is on main",
			"sent late by mw dispatch on laptop", "Filed: "} {
			if !strings.Contains(mail.Body, want) {
				t.Errorf("expected the late mail to say %q, got:\n%s", want, mail.Body)
			}
		}
	}
	s.expectNothingLeftOwed(t)
}

func TestABatchThatEndsAsItShouldLeavesNoRecordAndATickSendsNothing(t *testing.T) {
	s := newABatchThatLands(t)
	s.land(t)

	s.expectEachFiledAndMailedOnce(t)
	s.expectNothingLeftOwed(t)

	s.dispatch(t)
	s.dispatch(t)

	s.expectEachFiledAndMailedOnce(t)
}

func TestATickLeavesABatchStillRunningAlone(t *testing.T) {
	s := newABatchThatLands(t)
	// The mark is there: as far as this host knows mw land still runs.
	s.endingBeforeTheMails(t)

	s.dispatch(t)

	bugs := (&aLandedStory{tracker: s.batch.tracker}).findingBugs(t)
	if mails := s.landedMails(t); len(bugs) != 0 || len(mails) != 0 {
		t.Fatalf("expected a running batch left alone, got bugs %+v and mails %+v", bugs, mails)
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 2 {
		t.Errorf("expected both records kept, got %v", owed)
	}
}

// mw-gq6.2163: a batch closes its stories well before it mails them, so mw land
// ending in between, at its after-landing command say, must lose no mail.
func TestABatchThatEndsAfterItsClosesHasItsMailSentByTheNextTick(t *testing.T) {
	s := newABatchThatLands(t)
	s.endingAt(t, "advance the rig's checkout")
	s.processGoneNow(t)

	s.dispatch(t)

	s.expectEachFiledAndMailedOnce(t)
	s.expectNothingLeftOwed(t)
}

// mw-gq6.2163: the late finish of a dead batch ran the paced lists once for
// each of its stories, so a list naming two of them was run twice, where the
// batch itself runs it once, naming all it closed.
func TestADeadBatchLandingHasItsPacedListsRun(t *testing.T) {
	setUp := func(t *testing.T) (*aBatchThatLands, *pacedAsked) {
		s, paced := newABatchThatLands(t), &pacedAsked{}
		s.batch.land.Next.Paced, s.tick.Paced = paced, paced
		return s, paced
	}
	// endingAtTheLists is mw land, or a tick, ending as it goes to run the lists.
	endingAtTheLists := func(t *testing.T, paced *pacedAsked, run func()) {
		t.Helper()
		paced.dies = true
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		run()
		t.Fatal("expected to end at the paced lists")
	}
	expectRunOnce := func(t *testing.T, s *aBatchThatLands, paced *pacedAsked) {
		t.Helper()
		if len(paced.asked) != 1 || strings.Join(paced.asked[0], ",") != "mw-e.1,mw-e.2" {
			t.Errorf("expected the paced lists run once for mw-e.1 and mw-e.2, got %v", paced.asked)
		}
		s.expectEachFiledAndMailedOnce(t)
		s.expectNothingLeftOwed(t)
	}

	t.Run("a batch that ended after its closes", func(t *testing.T) {
		s, paced := setUp(t)
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)

		s.dispatch(t)
		s.dispatch(t)

		expectRunOnce(t, s, paced)
	})

	t.Run("a batch that ended after its mails", func(t *testing.T) {
		s, paced := setUp(t)
		endingAtTheLists(t, paced, func() { s.land(t) })
		s.processGoneNow(t)

		s.dispatch(t)
		s.dispatch(t)

		expectRunOnce(t, s, paced)
	})

	t.Run("a tick that ended at the lists runs them on the next", func(t *testing.T) {
		s, paced := setUp(t)
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)
		endingAtTheLists(t, paced, func() { s.dispatch(t) })

		s.dispatch(t)
		s.dispatch(t)

		expectRunOnce(t, s, paced)
	})
}

// mw-gq6.2177: a demo dispatch finds landed already was held with no findings
// filed and no Landed mail when its close-out ended after the push.

// demoTitle makes the story a demo a Builder builds: titled "Demo", and so not
// one the Governor's own hands alone work.
const demoTitle = "Demo: a story"

// labelRefused is a tracker that refuses, while refused, to label anything.
type labelRefused struct {
	*apptest.FakeTracker
	refused *bool
}

func (l labelRefused) AddLabel(ctx context.Context, id, label string) error {
	if *l.refused {
		return errors.New("the label is refused")
	}
	return l.FakeTracker.AddLabel(ctx, id, label)
}

// aDemoLandedAlready is a demo whose close-out ended after its push and before
// its hold, with the claim's session gone and its lease run out.
func aDemoLandedAlready(t *testing.T) *aLandedStory {
	t.Helper()
	s := newALandedStory(t)
	mustDo(t, s.tracker.SetTitle("mw-x.1", demoTitle))
	s.closeOutEndingAfterThePush(t)
	s.leaseLapsed(t)
	return s
}

func (s *aLandedStory) expectDemoHeld(t *testing.T) {
	t.Helper()
	detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, err)
	if detail.Closed() || detail.Assignee != "" || !slices.Contains(detail.Labels, application.LabelHitl) {
		t.Fatalf("expected the demo open, hitl and unclaimed, got %+v", detail)
	}
}

func (s *aLandedStory) expectDemoFiledAndMailedOnce(t *testing.T) {
	t.Helper()
	bugs := s.findingBugs(t)
	if len(bugs) != 1 || !strings.Contains(bugs[0].Description, "A is wrong (a.go:1)") {
		t.Fatalf("expected the finding filed as one bug, got %+v", bugs)
	}
	mails := s.landedMails(t)
	if len(mails) != 1 || mails[0].Subject != application.MailLanded+": "+demoTitle {
		t.Fatalf("expected one Landed mail to the Mayor, got %+v", mails)
	}
	if !strings.Contains(mails[0].Body, application.DemoLeftOpen) || !strings.Contains(mails[0].Body, bugs[0].Story.ID) {
		t.Errorf("expected the mail to say the demo waits and to name the bug, got:\n%s", mails[0].Body)
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 0 {
		t.Errorf("expected nothing left owed, got %v", owed)
	}
}

func TestADemoFoundLandedAlreadyHasItsFindingsFiled(t *testing.T) {
	t.Run("held, filed and mailed once", func(t *testing.T) {
		s := aDemoLandedAlready(t)

		report := s.dispatch(t)

		if len(report.LandedAlready) != 1 {
			t.Fatalf("expected the demo found landed already, got %+v", report)
		}
		s.expectDemoHeld(t)
		s.expectDemoFiledAndMailedOnce(t)

		s.dispatch(t)
		s.expectDemoHeld(t)
		s.expectDemoFiledAndMailedOnce(t)
	})

	t.Run("the record its close-out left is the one used", func(t *testing.T) {
		s := newALandedStory(t)
		mustDo(t, s.tracker.SetTitle("mw-x.1", demoTitle))
		next := s.next
		refused := true
		next.Tracker = labelRefused{FakeTracker: s.tracker, refused: &refused}
		s.mailbox.Err = errors.New("the mailbox is out of reach")
		if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
			t.Fatal("expected the close-out to say the demo could not be held")
		}
		s.processGoneNow(t)
		s.mailbox.Err = nil
		owed, err := s.marks.Owed(context.Background())
		mustDo(t, err)
		if _, kept := owed["mw-x.1"]; !kept {
			t.Fatalf("expected the close-out's record of the owed mail, got %v", owed)
		}
		// The target the close-out wrote is what tells its record from one dispatch made.
		mustDo(t, s.marks.Owe(context.Background(), "mw-x.1",
			strings.Replace(owed["mw-x.1"], `"Target":"main"`, `"Target":"the close-out's main"`, 1)))
		s.leaseLapsed(t)

		s.dispatch(t)
		s.expectDemoHeld(t)
		s.expectDemoFiledAndMailedOnce(t)

		s.dispatch(t)
		s.expectDemoFiledAndMailedOnce(t)
		if body := s.landedMails(t)[0].Body; !strings.Contains(body, "the close-out's main") {
			t.Errorf("expected the mail made from the close-out's own record, got:\n%s", body)
		}
	})

	t.Run("no paced list is run for the demo", func(t *testing.T) {
		s := aDemoLandedAlready(t)
		paced := &pacedAsked{}
		s.tick.Paced = paced

		s.dispatch(t)
		s.dispatch(t)

		s.expectDemoFiledAndMailedOnce(t)
		if len(paced.asked) != 0 {
			t.Errorf("expected no list run for a demo left open, got %v", paced.asked)
		}
	})

	fails := map[string]func(*aLandedStory) (mend func()){
		"the label is refused": func(s *aLandedStory) func() {
			refused := true
			s.tick.Tracker = labelRefused{FakeTracker: s.tracker, refused: &refused}
			return func() { refused = false }
		},
		"the claim cannot be given back": func(s *aLandedStory) func() {
			s.tracker.FailReleases(apptest.ReleaseFault{Err: errors.New("the release is refused")})
			return func() {}
		},
	}
	for name, fail := range fails {
		t.Run(name, func(t *testing.T) {
			s := aDemoLandedAlready(t)
			mend := fail(s)

			report := s.dispatch(t)

			if len(report.LandedAlready) != 0 {
				t.Fatalf("expected the demo not reported landed yet, got %+v", report)
			}
			detail, err := s.tracker.ShowStory(context.Background(), "mw-x.1")
			mustDo(t, err)
			if detail.Assignee == "" {
				t.Fatalf("expected the claim kept, got %+v", detail)
			}
			if mails := s.landedMails(t); len(mails) != 0 {
				t.Fatalf("expected no mail yet, got %+v", mails)
			}

			mend()
			s.dispatch(t)
			s.dispatch(t)

			s.expectDemoHeld(t)
			s.expectDemoFiledAndMailedOnce(t)
		})
	}
}

// committingVault is the fake vault as the real one is too: the vault's files,
// so that what is written in it can be committed.
type committingVault struct {
	*fakeVault
	*apptest.FakeVaultFiles
}

// ledgerLines is the seat's ledger lines naming the story.
func (s *aLandedStory) ledgerLines() []string {
	var lines []string
	for _, line := range s.vault.ledger {
		if strings.Contains(line, "mw-x.1") {
			lines = append(lines, line)
		}
	}
	return lines
}

const notRunByItsCloseOut = "the after-landing command, the smoke and the Tester story were not run by its close-out"

// mw-gq6.2178: a close-out that ends after its push and before its ledger line
// left a story mw dispatch closed with no line, and a mail that did not say
// what had not been run.
func TestAStoryFoundLandedAlreadyHasItsLedgerLineAndSaysWhatDidNotRun(t *testing.T) {
	ways := map[string]func(*testing.T, *aLandedStory){
		"recorded run=landed": func(t *testing.T, s *aLandedStory) {},
		"its branch on the target": func(t *testing.T, s *aLandedStory) {
			s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
		},
		"a demo": func(t *testing.T, s *aLandedStory) {
			mustDo(t, s.tracker.SetTitle("mw-x.1", demoTitle))
		},
		"its mail tried again": func(t *testing.T, s *aLandedStory) {
			s.mailbox.Err = errors.New("the mailbox is out of reach")
			s.dispatch(t)
			s.mailbox.Err = nil
		},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			s := newALandedStory(t)
			files := &apptest.FakeVaultFiles{}
			s.tick.Boot.Vault = committingVault{s.vault, files}
			s.closeOutEndingAfterThePush(t)
			s.leaseLapsed(t)
			way(t, s)

			s.dispatch(t)
			s.dispatch(t)

			lines := s.ledgerLines()
			if len(lines) != 1 || !application.LedgerLandsStory(strings.TrimPrefix(lines[0], "builder: "), "mw-x.1") {
				t.Fatalf("expected one ledger line saying it landed, got %q", lines)
			}
			commits := files.Commits()
			if len(commits) == 0 || !slices.Contains(commits[0].Paths, application.SeatWork("builder", "millwright")[0]) {
				t.Errorf("expected the ledger line committed, got %+v", commits)
			}
			mails := s.landedMails(t)
			if len(mails) != 1 || !strings.Contains(mails[0].Body, notRunByItsCloseOut) {
				t.Fatalf("expected one mail saying %q, got %+v", notRunByItsCloseOut, mails)
			}
		})
	}
}

// deployedBranch is a story's branch that is on main, and in the commit the
// rig was deployed at.
type deployedBranch struct{ *fakeRetryLanding }

const deployedAt = "fedcba9876543210"

func (deployedBranch) MergedInto(_ context.Context, _, _, base string) (string, bool, error) {
	return landedTip, base == "main" || base == "origin/main" || base == deployedAt, nil
}

// The after-landing command may have been run by the home, or before the
// close-out ended: a deployed mark that holds the story says so.
func TestAStoryFoundLandedAlreadyAndDeployedIsNotSaidToBeUndeployed(t *testing.T) {
	marks := map[string]struct {
		mark     string
		deployed bool
	}{
		"the mark holds the landed commit": {deployedAt, true},
		"the mark is of an older commit":   {"0000000000000000", false},
		"no mark":                          {"", false},
	}
	for name, way := range marks {
		t.Run(name, func(t *testing.T) {
			s := newALandedStory(t)
			s.tick.Landing = deployedBranch{&fakeRetryLanding{}}
			s.tick.Deployed = marksInMemory{"millwright.deployed": way.mark}
			s.closeOutEndingAfterThePush(t)
			s.leaseLapsed(t)

			s.dispatch(t)

			mails := s.landedMails(t)
			if len(mails) != 1 || !strings.Contains(mails[0].Body, "the smoke and the Tester story were not run by its close-out") {
				t.Fatalf("expected one mail saying what was not run, got %+v", mails)
			}
			if got := strings.Contains(mails[0].Body, "the after-landing command"); got == way.deployed {
				t.Errorf("expected the mail to name the after-landing command: %v, got:\n%s", !way.deployed, mails[0].Body)
			}
		})
	}
}

// A close-out that got as far as its ledger line has run all that comes before
// it: the story gets no second line, and the mail claims nothing was missed.
func TestAStoryFoundLandedAlreadyWithItsLedgerLineGetsNoSecondOne(t *testing.T) {
	s := newALandedStory(t)
	s.closeOutEndingAfterThePush(t)
	s.leaseLapsed(t)
	const written = "| 2026-12-24 | A story (mw-x.1) | landed on main | |"
	mustDo(t, s.vault.AppendToLedger(context.Background(), "builder", written))

	s.dispatch(t)
	s.dispatch(t)

	if lines := s.ledgerLines(); len(lines) != 1 || lines[0] != "builder: "+written {
		t.Fatalf("expected the one line left alone, got %q", lines)
	}
	mails := s.landedMails(t)
	if len(mails) != 1 || strings.Contains(mails[0].Body, "were not run by its close-out") {
		t.Fatalf("expected one mail saying nothing was missed, got %+v", mails)
	}
}

// mw-gq6.2183: a bug closed as fixed on main kept the record a landing keeps
// before its close and never settled it, so the host's next tick mailed 'Landed'
// for a story that landed nothing, and no paced list naming the bug went on.

// aBugFixedOnMain is the close-out of mw-x.2, a bug whose Builder found it fixed
// on main already, and the dispatch of the same host, both with paced lists.
func aBugFixedOnMain(t *testing.T) (*aLandedStory, *pacedAsked) {
	t.Helper()
	next, tracker, _, _ := aBuilderThatFoundTheBugFixed(t, alreadyFixedComment)
	s := &aLandedStory{tracker: tracker, mailbox: apptest.NewFakeMailbox(), marks: apptest.NewFakeCloseOutMarks()}
	paced := &pacedAsked{}
	next.Mailbox, next.CloseOuts, next.Paced = s.mailbox, s.marks, paced
	s.next = next
	s.tick = application.Dispatch{
		Tracker: tracker, Worktrees: &fakeWorktrees{}, Runner: apptest.NewFakeRunner(),
		Boot:    application.SeatBoot{Vault: next.Vault.(*fakeVault), Seat: "builder", Host: "laptop"},
		Mailbox: s.mailbox, CloseOuts: s.marks, Paced: paced, Host: "laptop", Rigs: next.Rigs,
	}
	return s, paced
}

// fixedOnMainEndingAfterItsClose runs the close-out up to the story's close,
// where its process ends, and takes its mark away.
func (s *aLandedStory) fixedOnMainEndingAfterItsClose(t *testing.T) {
	t.Helper()
	next := s.next
	next.Tracker = diesOnClose{FakeTracker: s.tracker, story: "mw-x.2"}
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		report, err := next.Run(context.Background(), "mw-x.2")
		t.Fatalf("expected the close-out to end at the close, got %v and %+v", err, report)
	}()
	if s.tracker.CloseReason("mw-x.2") == "" {
		t.Fatal("expected the story closed")
	}
	mustDo(t, s.marks.Clear(context.Background(), "mw-x.2"))
}

// expectNoMailAndNoRecord is that the Mayor was sent nothing, and nothing is
// left owed for a later tick.
func (s *aLandedStory) expectNoMailAndNoRecord(t *testing.T) {
	t.Helper()
	inbox, err := s.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if len(inbox) != 0 {
		t.Errorf("expected no mail to the Mayor, got %+v", inbox)
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 0 {
		t.Errorf("expected no record left, got %v", owed)
	}
}

func TestAFixedOnMainCloseOwesNoMail(t *testing.T) {
	t.Run("a close-out that reached its end", func(t *testing.T) {
		s, _ := aBugFixedOnMain(t)
		if _, err := s.next.Run(context.Background(), "mw-x.2"); err != nil {
			t.Fatalf("closing out: %v", err)
		}

		s.dispatch(t)

		s.expectNoMailAndNoRecord(t)
	})

	t.Run("a close-out that ended just after its close", func(t *testing.T) {
		s, _ := aBugFixedOnMain(t)
		s.fixedOnMainEndingAfterItsClose(t)

		s.dispatch(t)
		s.dispatch(t)

		s.expectNoMailAndNoRecord(t)
	})
}

func TestAFixedOnMainCloseReleasesThePacedLists(t *testing.T) {
	t.Run("a close-out that reached its end", func(t *testing.T) {
		s, paced := aBugFixedOnMain(t)
		report, err := s.next.Run(context.Background(), "mw-x.2")
		if err != nil {
			t.Fatalf("closing out: %v", err)
		}

		s.dispatch(t)

		if len(paced.asked) != 1 || strings.Join(paced.asked[0], ",") != "mw-x.2" {
			t.Fatalf("expected the paced lists run once for mw-x.2, got %v", paced.asked)
		}
		if !strings.Contains(strings.Join(report.Notes, "\n"), "released 1: p-2") {
			t.Errorf("expected the report to say what the list did, got %v", report.Notes)
		}
	})

	t.Run("a close-out that ended just after its close", func(t *testing.T) {
		s, paced := aBugFixedOnMain(t)
		s.fixedOnMainEndingAfterItsClose(t)

		report := s.dispatch(t)
		s.dispatch(t)

		paced.expectAskedOnceFor(t, "mw-x.2", report)
	})
}

// onTheDesktop is the close-out of the story run on a host other than the one
// that claims it, as a batch on the home host or a forwarded mw next is: it
// keeps its records in that host's own marks. The tick it returns is that
// host's mw dispatch.
func (s *aLandedStory) onTheDesktop() (application.Next, application.Dispatch) {
	marks := apptest.NewFakeCloseOutMarks()
	next, tick := s.next, s.tick
	next.Host, next.CloseOuts = "desktop", marks
	tick.Host, tick.Boot.Host, tick.CloseOuts = "desktop", "desktop", marks
	return next, tick
}

// mw-gq6.2179: the record that a mail has gone is the host's that ran the
// close-out, so the mw dispatch of another host, closing the story, mailed the
// Mayor a second time.
func TestAStoryMailedFromAnotherHostIsNotMailedAgain(t *testing.T) {
	ctx := context.Background()
	// desktopRefused runs the close-out on the desktop with its close refused,
	// its process gone after.
	desktopRefused := func(t *testing.T, s *aLandedStory) application.Dispatch {
		t.Helper()
		next, tick := s.onTheDesktop()
		next.Tracker = refusesClose{s.tracker}
		if _, err := next.Run(ctx, "mw-x.1"); err == nil {
			t.Fatal("expected the close-out to say the story could not be closed")
		}
		mustDo(t, next.CloseOuts.Clear(ctx, "mw-x.1"))
		return tick
	}
	expectOnce := func(t *testing.T, s *aLandedStory) {
		t.Helper()
		if bugs, mails := s.findingBugs(t), s.landedMails(t); len(bugs) != 1 || len(mails) != 1 {
			t.Fatalf("expected one bug and one mail, got bugs %+v and mails %+v", bugs, mails)
		}
	}
	tickBoth := func(t *testing.T, s *aLandedStory, desktop application.Dispatch) {
		t.Helper()
		s.leaseLapsed(t)
		desktop.Now = s.tick.Now
		report := s.dispatch(t)
		if len(report.LandedAlready) != 1 {
			t.Fatalf("expected the story found landed already, got %+v", report)
		}
		if _, err := desktop.Run(ctx); err != nil {
			t.Fatalf("dispatching on the desktop: %v", err)
		}
		s.dispatch(t)
	}

	t.Run("its mail had gone from there", func(t *testing.T) {
		s := newALandedStory(t)
		desktop := desktopRefused(t, s)
		expectOnce(t, s)

		tickBoth(t, s, desktop)

		expectOnce(t, s)
		for name, marks := range map[string]application.CloseOutMarks{"laptop": s.marks, "desktop": desktop.CloseOuts} {
			owed, err := marks.Owed(ctx)
			mustDo(t, err)
			if len(owed) != 0 {
				t.Errorf("expected nothing left owed on the %s, got %v", name, owed)
			}
		}
	})

	t.Run("this host sends what the other could not, and the other does not", func(t *testing.T) {
		s := newALandedStory(t)
		s.mailbox.Err = errors.New("the mailbox is out of reach")
		desktop := desktopRefused(t, s)
		s.mailbox.Err = nil

		tickBoth(t, s, desktop)

		expectOnce(t, s)
	})

	// A demo stays open, so mw next can be run again on the host that owes it.
	t.Run("nor by a close-out run again there on a demo held open", func(t *testing.T) {
		s := newALandedStory(t)
		mustDo(t, s.tracker.SetTitle("mw-x.1", demoTitle))
		next, _ := s.onTheDesktop()
		refused := true
		next.Tracker = labelRefused{FakeTracker: s.tracker, refused: &refused}
		s.mailbox.Err = errors.New("the mailbox is out of reach")
		if _, err := next.Run(ctx, "mw-x.1"); err == nil {
			t.Fatal("expected the close-out to say the demo could not be held")
		}
		mustDo(t, next.CloseOuts.Clear(ctx, "mw-x.1"))
		s.mailbox.Err = nil
		s.leaseLapsed(t)
		s.dispatch(t)
		s.expectDemoFiledAndMailedOnce(t)

		next.Tracker = s.tracker
		if _, err := next.Run(ctx, "mw-x.1"); err != nil {
			t.Fatalf("closing out again: %v", err)
		}

		s.expectDemoFiledAndMailedOnce(t)
	})
}

// mw-gq6.2321: a close-out run again that could not read the owed records sent
// no mail, closed the story and took the record of the mail away.
func TestACloseOutRunAgainThatCannotReadTheRecordsKeepsTheMailOwed(t *testing.T) {
	s := newALandedStory(t)
	next := s.next
	next.Tracker = diesBeforeClose{s.tracker}
	func() {
		defer func() {
			if got := recover(); got != processGone {
				t.Errorf("expected the close-out to end before the close, got %v", got)
			}
		}()
		_, _ = next.Run(context.Background(), "mw-x.1")
	}()
	s.processGoneNow(t)
	again := s.next
	again.CloseOuts = unreadableOwed{s.marks}

	report, err := again.Run(context.Background(), "mw-x.1")
	mustDo(t, err)

	if !strings.Contains(strings.Join(report.Notes, "\n"), "the records are out of reach") {
		t.Errorf("expected the close-out to say the records could not be read, got %v", report.Notes)
	}
	s.dispatch(t)
	s.expectFiledAndMailedOnce(t)
}
