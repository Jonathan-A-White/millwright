package rig_test

import (
	"context"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.1933: a rebase keeps a commit's author date and moves its committer
// date, so the close-out measures a comment against the author date, which
// Commits must read back.
func TestCommitsReadsTheAuthorDateBesideTheCommitterDate(t *testing.T) {
	here, _ := aRig(t)
	worktrees := rig.New()
	run(t, here, "git", "checkout", "-q", "-b", "mw/story")
	write(t, here, "work.md", "the work\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The work", "--date=2026-12-11T11:50:00Z")

	commits, err := worktrees.Commits(context.Background(), here, "mw/story", "main")
	if err != nil || len(commits) != 1 {
		t.Fatalf("expected one commit, got %+v, %v", commits, err)
	}
	if want := time.Date(2026, 12, 11, 11, 50, 0, 0, time.UTC); !commits[0].Authored.Equal(want) {
		t.Errorf("expected the author date %s, got %s", want, commits[0].Authored)
	}
	if !commits[0].Committed.After(commits[0].Authored) {
		t.Errorf("expected the committer date (now) after the author date, got %s", commits[0].Committed)
	}
}

// mw-gq6.1933: a count made while another git process renames the branch finds
// no ref ('unknown revision'); it is a passing fault, for the close-out to count
// again, not a verdict.
func TestACountOrReadOfABranchThatIsNotThereIsAPassingFault(t *testing.T) {
	here, _ := aRig(t)
	worktrees := rig.New()
	ctx := context.Background()
	if _, err := worktrees.Ahead(ctx, here, "mw/gone", "main"); err == nil {
		t.Fatal("expected counting a branch that is not there to fail")
	} else if _, passing := application.Faulted(err); !passing {
		t.Errorf("expected a passing fault, got %v", err)
	}
	if _, err := worktrees.Commits(ctx, here, "mw/gone", "main"); err == nil {
		t.Fatal("expected reading a branch that is not there to fail")
	} else if _, passing := application.Faulted(err); !passing {
		t.Errorf("expected a passing fault, got %v", err)
	}
}
