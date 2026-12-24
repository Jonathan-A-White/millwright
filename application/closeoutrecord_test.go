package application_test

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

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
	s := &aLandedStory{tracker: tracker, mailbox: apptest.NewFakeMailbox(), marks: apptest.NewFakeCloseOutMarks()}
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
