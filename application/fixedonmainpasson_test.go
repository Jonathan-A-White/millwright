package application_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2250: a bug closed as fixed on main sent no closing mail, so what its
// Builder found, his memory lines and his error lines were lost, and the late
// finish of its close-out wrote 'landed' on its formula.

const fixedWithSomethingToPassOn = "Already fixed on main; I made no change and committed nothing, so the Mayor should close this as fixed.\n\n" +
	"Found, not fixed:\nThe parser drops a trailing line (application/parse.go:12). AC: go test ./application -run TestParseKeepsTheLastLine passes. Size: S. By design? no\n\n" +
	"For common errors:\na-line-dropped-at-the-end: the last line of a file with no newline is lost\n\n" +
	"For the rig memory:\nmw memory add millwright --kind gotcha --subject parse --source mw-x.2 \"A trailing line is dropped.\"\n"

// aFixedBugWith is aBugFixedOnMain with a closing comment newer than the
// fixture's, and a formula on the bug with its steps closed.
func aFixedBugWith(t *testing.T, comment string) (*aLandedStory, string) {
	t.Helper()
	ctx := context.Background()
	s, _ := aBugFixedOnMain(t)
	mustDo(t, s.tracker.CommentOnStoryAt("mw-x.2", comment, time.Date(2026, 10, 21, 11, 30, 0, 0, time.UTC)))
	s.tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "Understand {{story}}"})
	poured, err := s.tracker.PourFormula(ctx, "tdd-feature", "mw-x.2", "A bug", true)
	mustDo(t, err)
	mustDo(t, s.tracker.SetStoryMetadata(ctx, "mw-x.2", map[string]string{application.MoleculeField: poured.RootID}))
	for _, step := range poured.Steps {
		s.tracker.CloseStep(step.ID)
	}
	return s, poured.RootID
}

func (s *aLandedStory) mayorsMails(t *testing.T) []application.Message {
	t.Helper()
	inbox, err := s.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	return inbox
}

// closeMails is what the Mayor was sent of the close, the alarm of a write the
// tracker refused left out.
func (s *aLandedStory) closeMails(t *testing.T) []application.Message {
	t.Helper()
	return slices.DeleteFunc(s.mayorsMails(t), func(m application.Message) bool {
		return strings.HasPrefix(m.Subject, "lost write:")
	})
}

// expectOneMailOfAll is that the finding is filed once, held, and that one
// 'Closed as fixed on' mail holds it and both kinds of line.
func (s *aLandedStory) expectOneMailOfAll(t *testing.T) {
	t.Helper()
	bugs := s.findingBugs(t)
	if len(bugs) != 1 || !bugs[0].Held() {
		t.Fatalf("expected the finding filed once and held, got %+v", bugs)
	}
	if said := bugs[0].Description; !strings.Contains(said, "Seen by: mw-") || !strings.Contains(said, "was closed as fixed on main") || strings.Contains(said, ") landed") {
		t.Errorf("expected the bug to say its finder was closed as fixed, not that it landed:\n%s", said)
	}
	mails := s.closeMails(t)
	if len(mails) != 1 || !strings.HasPrefix(mails[0].Subject, "Closed as fixed on main: ") {
		t.Fatalf("expected one mail titled 'Closed as fixed on main: …', got %+v", mails)
	}
	for _, want := range []string{
		"Filed: " + bugs[0].Story.ID + ", held.",
		"A trailing line is dropped.",
		"a-line-dropped-at-the-end",
	} {
		if !strings.Contains(mails[0].Body, want) {
			t.Errorf("expected the mail to hold %q, got:\n%s", want, mails[0].Body)
		}
	}
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	if len(owed) != 0 {
		t.Errorf("expected no record left, got %v", owed)
	}
}

func TestAFixedOnMainCloseFilesItsFindings(t *testing.T) {
	s, _ := aFixedBugWith(t, fixedWithSomethingToPassOn)

	if _, err := s.next.Run(context.Background(), "mw-x.2"); err != nil {
		t.Fatalf("closing out: %v", err)
	}
	s.dispatch(t)

	s.expectOneMailOfAll(t)
}

func TestAFixedOnMainCloseWithNothingToPassOnMailsNobody(t *testing.T) {
	s, _ := aFixedBugWith(t, "Already fixed on main; I committed nothing.\n\nFound, not fixed:\nnothing\n\n"+
		"For common errors:\nnothing\n\nFor the rig memory:\nnothing\n")

	if _, err := s.next.Run(context.Background(), "mw-x.2"); err != nil {
		t.Fatalf("closing out: %v", err)
	}
	s.dispatch(t)

	s.expectNoMailAndNoRecord(t)
	if bugs := s.findingBugs(t); len(bugs) != 0 {
		t.Errorf("expected no bug filed, got %+v", bugs)
	}
}

func TestALateFinishOfAFixedOnMainCloseSaysSoOnTheFormula(t *testing.T) {
	expectFixedOnFormula := func(t *testing.T, s *aLandedStory, root string) {
		t.Helper()
		if why := s.tracker.CloseReason(root); !strings.Contains(why, "fixed on main") || strings.Contains(why, "landed") {
			t.Errorf("expected the formula closed as fixed on main, got %q", why)
		}
	}

	t.Run("nothing to pass on", func(t *testing.T) {
		s, root := aFixedBugWith(t, alreadyFixedComment)
		s.fixedOnMainEndingAfterItsClose(t)

		s.dispatch(t)
		s.dispatch(t)

		expectFixedOnFormula(t, s, root)
		s.expectNoMailAndNoRecord(t)
	})

	t.Run("a mail owed", func(t *testing.T) {
		s, root := aFixedBugWith(t, fixedWithSomethingToPassOn)
		s.fixedOnMainEndingAfterItsClose(t)

		s.dispatch(t)
		s.dispatch(t)

		expectFixedOnFormula(t, s, root)
		s.expectOneMailOfAll(t)
	})

	t.Run("a close refused, then made by another", func(t *testing.T) {
		s, root := aFixedBugWith(t, fixedWithSomethingToPassOn)
		next := s.next
		next.Tracker = refusesClose{s.tracker}
		if _, err := next.Run(context.Background(), "mw-x.2"); err == nil {
			t.Fatal("expected the close-out to say the story could not be closed")
		}
		mustDo(t, s.marks.Clear(context.Background(), "mw-x.2"))
		if mails := s.closeMails(t); len(mails) != 0 {
			t.Fatalf("expected no mail of a close not made, got %+v", mails)
		}
		mustDo(t, s.tracker.CloseStory(context.Background(), "mw-x.2", "closed by hand"))

		s.dispatch(t)
		s.dispatch(t)

		expectFixedOnFormula(t, s, root)
		s.expectOneMailOfAll(t)
	})
}

// expectPassedOn is that the finding of an earlier session's closing comment is
// filed once, held, and the Mayor told of it and of the lines in one mail.
func expectPassedOn(t *testing.T, tracker *apptest.FakeTracker, mailbox *apptest.FakeMailbox) {
	t.Helper()
	s := &aLandedStory{tracker: tracker, mailbox: mailbox, marks: apptest.NewFakeCloseOutMarks()}
	s.expectOneMailOfAll(t)
}

// mw-gq6.2250: the two closes of a bug as fixed that no close-out makes send no
// landing's mail either.
func TestADispatchThatClosesABugAsFixedPassesOnItsEarlierClosingComment(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-x.2", application.LabelBug, application.LabelSuite)
	mustDo(t, tracker.CommentOnStory(context.Background(), "mw-x.2", fixedWithSomethingToPassOn))
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: true, Tests: 3}}
	mailbox := apptest.NewFakeMailbox()
	dispatch.Mailbox = mailbox

	for range 2 {
		if _, err := dispatch.Run(context.Background()); err != nil {
			t.Fatalf("dispatching: %v", err)
		}
	}

	expectPassedOn(t, tracker, mailbox)
}

func TestCloseFixedPassesOnTheSessionsClosingComment(t *testing.T) {
	closer, tracker, _, _, out := aStoryFixedOnMain(t, "vps")
	mustDo(t, tracker.CommentOnStory(context.Background(), "mw-gq6.1", strings.ReplaceAll(fixedWithSomethingToPassOn, "mw-x.2", "mw-gq6.1")))
	mailbox := apptest.NewFakeMailbox()
	closer.Mailbox, closer.Vault, closer.Seat = mailbox, newFakeVault(), "builder"

	for range 2 {
		if _, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit); err != nil {
			t.Fatalf("closing: %v\n%s", err, out)
		}
	}

	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if len(inbox) != 1 || !strings.HasPrefix(inbox[0].Subject, "Closed as fixed on main: ") || !strings.Contains(inbox[0].Body, "A trailing line is dropped.") {
		t.Fatalf("expected one mail of what the session found, got %+v", inbox)
	}
}
