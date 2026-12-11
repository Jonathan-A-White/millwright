package application

import (
	"context"
	"errors"
	"testing"
	"time"
)

// mw-gq6.1933: mw's own rebase of a story's branch onto main (a retry cut from
// the attempt's kept branch, at 12:12:13Z) gave every commit a new committer
// date and kept its author date and patch. The close-out compared the closing
// comment with the committer date, so the Mayor's comment of 12:11Z read as
// older than the newest commit, the story was refused no-closing-comment, and
// finished work was dispatched again.

// rebasedLanding says the branch holds one commit, made (authored) at authored
// and moved by a rebase at committed.
type rebasedLanding struct {
	Landing
	authored, committed time.Time
}

func (l rebasedLanding) Commits(context.Context, string, string, string) ([]Commit, error) {
	return []Commit{{Hash: "a18e0ae88", Message: "the story's work", Authored: l.authored, Committed: l.committed}}, nil
}

func TestAClosingCommentWrittenBeforeMwRebasedTheBranchStillStands(t *testing.T) {
	authored := time.Date(2026, 12, 11, 11, 50, 0, 0, time.UTC)
	written := time.Date(2026, 12, 11, 12, 11, 0, 0, time.UTC)
	rebased := time.Date(2026, 12, 11, 12, 12, 13, 0, time.UTC)
	n := Next{
		Landing: rebasedLanding{authored: authored, committed: rebased},
		Tracker: commentsTracker{comments: []Comment{{Author: "Mayor", Text: aRealClosingComment, Created: written}}},
	}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	c.detail.Molecule.RootID = "mw-mol-1"
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); refused {
		t.Fatalf("expected the closing comment written before the rebase to stand, got %+v", refusal)
	}
}

func TestAClosingCommentWrittenBeforeTheWorkWasMadeIsStillMissing(t *testing.T) {
	written := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	authored := time.Date(2026, 12, 11, 11, 50, 0, 0, time.UTC)
	n := Next{
		Landing: rebasedLanding{authored: authored, committed: authored},
		Tracker: commentsTracker{comments: []Comment{{Text: aRealClosingComment, Created: written}}},
	}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	c.detail.Molecule.RootID = "mw-mol-1"
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); !refused || refusal.Reason != ReasonNoClosingComment {
		t.Fatalf("expected %s for a comment older than the work, got %+v, %v", ReasonNoClosingComment, refusal, refused)
	}
}

// countLanding counts the branch's commits, failing the first fails counts with
// err, as a branch ref that a rename and a rebase are moving is missing for a
// moment ('unknown revision').
type countLanding struct {
	Landing
	err    error
	fails  int
	counts int
}

func (l *countLanding) Ahead(context.Context, string, string, string) (int, error) {
	l.counts++
	if l.counts <= l.fails {
		return 0, l.err
	}
	return 0, nil
}

func (l *countLanding) Uncommitted(context.Context, string) ([]string, error) { return nil, nil }

func refMissing() error {
	return &TransientFault{Why: "a ref that was not there", Err: errors.New("git rev-list --count origin/main..mw/mw-t.1 in /rig: exit status 128: fatal: ambiguous argument 'origin/main..mw/mw-t.1': unknown revision or path not in the working tree.")}
}

func TestACountOfTheBranchsCommitsThatMissesTheRefForAMomentIsTriedAgain(t *testing.T) {
	landing := &countLanding{err: refMissing(), fails: 1}
	n := Next{Landing: landing, RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", worktree: "/wt", branch: "mw/mw-t.1", target: "main"}
	report := &NextReport{}
	found := n.refusalsRead(context.Background(), c, report, false)
	if len(found) != 1 || found[0].Reason != ReasonNoCommits {
		t.Fatalf("expected the count to be tried again and read (no commits), got %+v", found)
	}
	if landing.counts != 2 {
		t.Errorf("expected the count made twice, got %d", landing.counts)
	}
	if len(report.Notes) != 1 {
		t.Errorf("expected one note of the retry, got %v", report.Notes)
	}
}

func TestACountOfTheBranchsCommitsThatFailsEveryTryStopsGitFailed(t *testing.T) {
	landing := &countLanding{err: refMissing(), fails: 100}
	n := Next{Landing: landing, RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", worktree: "/wt", branch: "mw/mw-t.1", target: "main"}
	found := n.refusalsRead(context.Background(), c, &NextReport{}, false)
	if len(found) != 1 || found[0].Reason != ReasonGitFailed {
		t.Fatalf("expected %s once every try failed, got %+v", ReasonGitFailed, found)
	}
	if landing.counts != ReadRetries+1 {
		t.Errorf("expected %d counts, got %d", ReadRetries+1, landing.counts)
	}
}
