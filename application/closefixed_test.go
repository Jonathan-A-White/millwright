package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

const fixedCommit = "e9dab3b73"

// aStoryFixedOnMain is a story of the rig millwright, refused as no-commits on
// the host holder (mw@<holder>), whose fix is the commit fixedCommit on origin's
// main (mw-gq6.1829). The fake's own actor is not the holder, so a close that
// does not first give the claim back is refused as bd refuses it.
func aStoryFixedOnMain(t *testing.T, holder string) (application.CloseFixed, *apptest.FakeTracker, *fakeRetryLanding, *sweepGit, *strings.Builder) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	aRetryStory(t, tracker, "mw-gq6.1")
	if err := tracker.ClaimAs("mw-gq6.1", "mw@"+holder, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	landing := &fakeRetryLanding{}
	git := &sweepGit{
		in: map[string]bool{sweepMain + " " + fixedCommit: true}, missing: map[string]bool{}, revert: map[string]string{},
		refs: []application.SweepRef{{Name: "origin/main", Sha: sweepMain}},
	}
	var out strings.Builder
	return application.CloseFixed{
		Tracker: tracker, Worktrees: landing, Git: git, Host: "vps",
		Rigs: map[string]string{"millwright": "/rigs/millwright"}, Out: &out,
	}, tracker, landing, git, &out
}

func TestCloseFixedClosesTheStoryNamingTheCommitAndGivesTheClaimBack(t *testing.T) {
	closer, tracker, landing, _, out := aStoryFixedOnMain(t, "vps")

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err != nil {
		t.Fatalf("expected the story closed, got %v\n%s", err, out)
	}
	if !report.Closed || !report.ClaimGivenBack {
		t.Errorf("expected a closed story and its claim given back, got %+v", report)
	}
	detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.1")
	if detail.Status != apptest.StatusClosed || detail.Assignee != "" {
		t.Errorf("expected the story closed and unassigned, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	if reason := tracker.CloseReason("mw-gq6.1"); !strings.Contains(reason, fixedCommit) || !strings.Contains(reason, "main") {
		t.Errorf("expected the close reason to name the commit and main, got %q", reason)
	}
	if said := strings.Join(tracker.Comments("mw-gq6.1"), "\n"); !strings.Contains(said, fixedCommit) || !strings.Contains(said, "origin/main") {
		t.Errorf("expected a comment naming the commit and where it was seen, got:\n%s", said)
	}
	if !landing.removed || !landing.branchDeleted || !report.WorktreeRemoved {
		t.Errorf("expected the worktree and branch taken away on the claiming host, removed=%v branch=%v", landing.removed, landing.branchDeleted)
	}
}

func TestCloseFixedRefusesACommitThatIsNotOnMain(t *testing.T) {
	closer, tracker, landing, git, _ := aStoryFixedOnMain(t, "vps")
	git.in = map[string]bool{}

	_, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err == nil || !strings.Contains(err.Error(), "is not on") || !strings.Contains(err.Error(), "main") {
		t.Fatalf("expected a refusal saying the commit is not on main, got %v", err)
	}
	detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.1")
	if detail.Status == apptest.StatusClosed || detail.Assignee != "mw@vps" {
		t.Errorf("expected the story and its claim untouched, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	if landing.removed || landing.branchDeleted {
		t.Errorf("expected nothing taken away")
	}
}

func TestCloseFixedRefusesACommitThePlaceDoesNotHold(t *testing.T) {
	closer, tracker, _, git, _ := aStoryFixedOnMain(t, "vps")
	git.missing[fixedCommit] = true

	_, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err == nil || !strings.Contains(err.Error(), "is not on") {
		t.Fatalf("expected a refusal saying the commit is not on main, got %v", err)
	}
	if tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("expected the story not closed")
	}
}

func TestCloseFixedRefusesWhatIsNotACommitName(t *testing.T) {
	closer, _, _, _, _ := aStoryFixedOnMain(t, "vps")
	for _, bad := range []string{"", "main", "--force", "xyz1234", "abc"} {
		if _, err := closer.Run(context.Background(), "mw-gq6.1", bad); err == nil {
			t.Errorf("expected %q refused as no commit", bad)
		}
	}
}

func TestCloseFixedFromAnotherHostGivesTheClaimBackAndSaysTheCommandThere(t *testing.T) {
	closer, tracker, landing, _, out := aStoryFixedOnMain(t, "desktop")

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err != nil {
		t.Fatalf("expected the story closed, got %v", err)
	}
	if !report.Closed || !report.ClaimGivenBack {
		t.Errorf("expected a closed story and its claim given back, got %+v", report)
	}
	if landing.removed || landing.branchDeleted {
		t.Errorf("expected this host's checkout not touched for a story worked on desktop")
	}
	want := "on desktop run: mw close-fixed mw-gq6.1 " + fixedCommit
	if !strings.Contains(out.String(), want) || report.RunThere != "mw close-fixed mw-gq6.1 "+fixedCommit {
		t.Errorf("expected the one line to run on desktop (%q), got:\n%s", want, out)
	}
	if tracker.CloseReason("mw-gq6.1") == "" {
		t.Errorf("expected the story closed")
	}
}

func TestCloseFixedOnAClosedStoryOnlyTidiesThisHostsWorktree(t *testing.T) {
	closer, tracker, landing, _, _ := aStoryFixedOnMain(t, "desktop")
	if _, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit); err != nil {
		t.Fatal(err)
	}
	closer.Host = "desktop"
	closer.Worktrees = landing
	before := len(tracker.Comments("mw-gq6.1"))

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err != nil {
		t.Fatalf("expected the tidy to go through, got %v", err)
	}
	if report.Closed || !report.WorktreeRemoved || !landing.removed || !landing.branchDeleted {
		t.Errorf("expected only the worktree and branch taken away, got %+v removed=%v", report, landing.removed)
	}
	if len(tracker.Comments("mw-gq6.1")) != before {
		t.Errorf("expected no second comment on a closed story")
	}
}

func TestCloseFixedSaysWhyAWorktreeStaysWhenItHoldsWork(t *testing.T) {
	closer, tracker, landing, _, _ := aStoryFixedOnMain(t, "vps")
	landing.RemoveErr = errors.New("worktree has uncommitted changes")

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("expected the error to say why the worktree stays, got %v", err)
	}
	if !report.Closed || tracker.CloseReason("mw-gq6.1") == "" {
		t.Errorf("expected the story closed all the same, got %+v", report)
	}
	if landing.branchDeleted {
		t.Errorf("expected the branch kept while its worktree stays")
	}
}

func TestCloseFixedNeedsTheRigCheckedOut(t *testing.T) {
	closer, tracker, _, _, _ := aStoryFixedOnMain(t, "vps")
	closer.Rigs = map[string]string{}

	if _, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit); err == nil || !strings.Contains(err.Error(), "not checked out") {
		t.Fatalf("expected a refusal naming the rig not checked out, got %v", err)
	}
	if tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("expected the story not closed")
	}
}

// A story closed by bd close --force has no claim, so the host that worked it is
// read from the run record, the seat's ledger line for it (mw-gq6.1830).
func aClosedStoryWorkedOn(t *testing.T, ledgerHost string) (application.CloseFixed, *fakeRetryLanding, *strings.Builder) {
	t.Helper()
	closer, tracker, landing, _, out := aStoryFixedOnMain(t, "desktop")
	if _, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit); err != nil {
		t.Fatal(err)
	}
	if detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.1"); detail.Status != apptest.StatusClosed || detail.Assignee != "" {
		t.Fatalf("expected a closed story with no claim, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	out.Reset()
	*landing = fakeRetryLanding{}
	closer.Seat = "builder"
	closer.Vault = ledgerSays{lines: []string{
		"| 2026-12-03 | Some other story (mw-gq6.10) | not landed (no-commits): none | sonnet/high | 1 tokens | dispatched by mw on laptop; session x |",
		"| 2026-12-03 | [bug] a title (mw-gq6.1) | not landed (no-commits): nothing was committed | sonnet/high | 1 tokens | dispatched by mw on " + ledgerHost + "; session y |",
	}}
	return closer, landing, out
}

func TestCloseFixedOnAClosedStoryWithNoClaimSaysTheCommandOnTheHostItsRunRecordNames(t *testing.T) {
	closer, landing, out := aClosedStoryWorkedOn(t, "desktop")

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := "on desktop run: mw close-fixed mw-gq6.1 " + fixedCommit
	if report.Elsewhere != "desktop" || !strings.Contains(out.String(), want) {
		t.Errorf("expected the line to run on desktop (%q), got %+v\n%s", want, report, out)
	}
	if landing.removed || landing.branchDeleted {
		t.Errorf("expected this host's checkout not touched for a story worked on desktop")
	}
}

func TestCloseFixedOnAClosedStoryItsRunRecordSaysWasWorkedHereTidiesHere(t *testing.T) {
	closer, landing, out := aClosedStoryWorkedOn(t, "vps")

	report, err := closer.Run(context.Background(), "mw-gq6.1", fixedCommit)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if report.Elsewhere != "" || !report.WorktreeRemoved || !landing.removed || strings.Contains(out.String(), "run:") {
		t.Errorf("expected this host's worktree taken away and no line for another host, got %+v\n%s", report, out)
	}
}
