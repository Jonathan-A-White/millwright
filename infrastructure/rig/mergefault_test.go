package rig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2293: a git merge that fails and leaves no file unmerged is the host's
// fault or the repository's, not the story's: it is no merge conflict.

// aLandingOfOne is a rig with branch mw/one, one commit beyond main, and main
// moved on beside it, with a landing open at origin/main.
func aLandingOfOne(t *testing.T, worktrees *rig.Worktrees) (here, dir string) {
	t.Helper()
	here, _ = aRig(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "one.md", "one\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "One")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "two.md", "two\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Two")
	run(t, here, "git", "push", "-q", "origin", "main")
	return here, openALanding(t, worktrees, here)
}

func openALanding(t *testing.T, worktrees *rig.Worktrees, here string) string {
	t.Helper()
	ctx := context.Background()
	dir, err := worktrees.OpenLanding(ctx, here, "origin/main")
	if err != nil {
		t.Fatalf("opening the landing: %v", err)
	}
	t.Cleanup(func() {
		if err := worktrees.CloseLanding(ctx, here, dir); err != nil {
			t.Errorf("closing the landing: %v", err)
		}
	})
	return dir
}

// expectNoVerdict says err is an ordinary error holding git's words, and that
// the landing tree is as it was: clean, at head, with no merge in progress.
func expectNoVerdict(t *testing.T, dir, head string, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected the merge to fail")
	}
	if application.Conflicted(err) {
		t.Errorf("expected an ordinary error, not a merge conflict: %v", err)
	}
	if strings.Contains(err.Error(), "CONFLICT") || strings.Contains(err.Error(), "the merge has conflicts") {
		t.Errorf("expected no word of a conflict, got %v", err)
	}
	for _, want := range words {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %v", want, err)
		}
	}
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("expected the landing tree clean, git status says:\n%s", status)
	}
	if got := run(t, dir, "git", "rev-parse", "HEAD"); got != head {
		t.Errorf("expected the landing left at %s, it is at %s", head, got)
	}
	merging := gittest.Command("git", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	merging.Dir = dir
	if merging.Run() == nil {
		t.Error("expected no merge left in progress")
	}
}

func TestAMergeOfAnUnrelatedHistoryIsNoConflict(t *testing.T) {
	here, _ := aRig(t)
	run(t, here, "git", "checkout", "-q", "--orphan", "mw/alien")
	run(t, here, "git", "rm", "-rqf", ".")
	write(t, here, "alien.md", "from elsewhere\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A history of its own")
	run(t, here, "git", "checkout", "-q", "main")
	worktrees := rig.New()
	dir := openALanding(t, worktrees, here)
	head := run(t, dir, "git", "rev-parse", "HEAD")

	_, err := worktrees.Merge(context.Background(), dir, "mw/alien")
	expectNoVerdict(t, dir, head, err, "refusing to merge unrelated histories")
	if err != nil && strings.Contains(err.Error(), "could not be undone") {
		t.Errorf("expected no word of an undo for a merge that never began, got %v", err)
	}
}

func TestAMergeStoppedByAnIndexLockIsNoConflict(t *testing.T) {
	worktrees := rig.New()
	_, dir := aLandingOfOne(t, worktrees)
	head := run(t, dir, "git", "rev-parse", "HEAD")
	lock := run(t, dir, "git", "rev-parse", "--git-path", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatalf("leaving an index.lock: %v", err)
	}

	_, err := worktrees.Merge(context.Background(), dir, "mw/one")
	expectNoVerdict(t, dir, head, err, "index.lock")
	if err != nil && strings.Contains(err.Error(), "could not be undone") {
		t.Errorf("expected no word of an undo for a merge that never began, got %v", err)
	}
}

// A merge that stops with every file settled, as a hook that refuses the commit
// leaves it, is in progress and is undone.
func TestAMergeStoppedWithNoFileUnmergedIsUndoneAndIsNoConflict(t *testing.T) {
	worktrees := rig.New()
	here, dir := aLandingOfOne(t, worktrees)
	head := run(t, dir, "git", "rev-parse", "HEAD")
	hook := filepath.Join(here, ".git", "hooks", "pre-merge-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho the hook said no >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("writing the hook: %v", err)
	}

	_, err := worktrees.Merge(context.Background(), dir, "mw/one")
	expectNoVerdict(t, dir, head, err, "the hook said no")
}

// When git cannot say which files a merge left unmerged, that is said, and it is
// not a conflict.
func TestAMergeWhoseUnmergedFilesCannotBeReadSaysSoAndIsNoConflict(t *testing.T) {
	blind := filepath.Join(t.TempDir(), "git")
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = --diff-filter=U ]; then echo cannot diff >&2; exit 1; fi\ndone\nexec git \"$@\"\n"
	if err := os.WriteFile(blind, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the git that cannot diff: %v", err)
	}
	worktrees := rig.New(rig.WithProgram(blind))
	here, _ := aRig(t)
	for _, b := range []struct{ branch, text string }{{"mw/one", "one's README\n"}, {"main", "main's README\n"}} {
		if b.branch != "main" {
			run(t, here, "git", "checkout", "-q", "-b", b.branch, "main")
		}
		write(t, here, "README.md", b.text)
		run(t, here, "git", "commit", "-qam", "README "+b.branch)
		run(t, here, "git", "checkout", "-q", "main")
	}
	run(t, here, "git", "push", "-q", "origin", "main")
	dir := openALanding(t, worktrees, here)
	head := run(t, dir, "git", "rev-parse", "HEAD")

	_, err := worktrees.Merge(context.Background(), dir, "mw/one")
	if err == nil || application.Conflicted(err) {
		t.Fatalf("expected an ordinary error, got %v", err)
	}
	for _, want := range []string{"could not be read", "cannot diff", "Merge conflict in README.md"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %v", want, err)
		}
	}
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("expected the landing tree clean, git status says:\n%s", status)
	}
	if got := run(t, dir, "git", "rev-parse", "HEAD"); got != head {
		t.Errorf("expected the landing left at %s, it is at %s", head, got)
	}
}

// Rebase answered false with no error for a rebase that failed with no file
// unmerged, which its caller read as a conflict (mw-gq6.2293).
func TestARebaseThatFailsWithNoFileUnmergedIsAnErrorAndNoConflict(t *testing.T) {
	here, _ := aRig(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "one.md", "one\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "One")
	run(t, here, "git", "rm", "-q", "one.md")
	run(t, here, "git", "commit", "-qm", "One goes again")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "two.md", "two\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Two")
	run(t, here, "git", "checkout", "-q", "mw/one")
	// Untracked, where the first commit of the branch writes a file: the rebase
	// stops part way, with nothing in conflict.
	write(t, here, "one.md", "a note to self\n")
	head := run(t, here, "git", "rev-parse", "HEAD")

	rebased, err := rig.New().Rebase(context.Background(), here, "main")
	if rebased || err == nil || application.Conflicted(err) {
		t.Fatalf("expected an ordinary error, got %v, %v", rebased, err)
	}
	if !strings.Contains(err.Error(), "untracked working tree files would be overwritten") {
		t.Errorf("expected git's own words, got %v", err)
	}
	if got := run(t, here, "git", "rev-parse", "HEAD"); got != head {
		t.Errorf("expected the branch left on %s, it is on %s", head, got)
	}
}

// aBranchToRebase is a rig on branch mw/one, one commit beyond main, with main
// moved on beside it.
func aBranchToRebase(t *testing.T) string {
	t.Helper()
	here, _ := aRig(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "README.md", "one's README\n")
	run(t, here, "git", "commit", "-qam", "README one")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "two.md", "two\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Two")
	run(t, here, "git", "checkout", "-q", "mw/one")
	return here
}

// git refuses a rebase on a dirty tree before it begins, so there is nothing to
// undo and nothing to say of an undo (mw-gq6.2328).
func TestARebaseThatNeverBeganSaysNothingOfAnUndo(t *testing.T) {
	here := aBranchToRebase(t)
	run(t, here, "git", "config", "rebase.autoStash", "false")
	write(t, here, "README.md", "not yet committed\n")
	head := run(t, here, "git", "rev-parse", "HEAD")

	rebased, err := rig.New().Rebase(context.Background(), here, "main")
	if rebased || err == nil || application.Conflicted(err) {
		t.Fatalf("expected an ordinary error, got %v, %v", rebased, err)
	}
	for _, want := range []string{"the rebase could not be made, with no file in conflict", "You have unstaged changes"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "could not be undone") {
		t.Errorf("expected no word of an undo for a rebase that never began, got %v", err)
	}
	if got := run(t, here, "git", "rev-parse", "HEAD"); got != head {
		t.Errorf("expected the branch left on %s, it is on %s", head, got)
	}
}

// Files a merge left unmerged before the rebase was asked for are no conflict of
// the rebase's: git refuses it before it begins (mw-gq6.2328).
func TestARebaseRefusedOverFilesAlreadyUnmergedIsNoConflict(t *testing.T) {
	here := aBranchToRebase(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/other", "main")
	write(t, here, "README.md", "the other's README\n")
	run(t, here, "git", "commit", "-qam", "README other")
	run(t, here, "git", "checkout", "-q", "mw/one")
	merge := gittest.Command("git", "merge", "-q", "mw/other")
	merge.Dir = here
	if merge.Run() == nil {
		t.Fatal("expected the merge to stop on a conflict")
	}

	rebased, err := rig.New().Rebase(context.Background(), here, "main")
	if rebased || err == nil || application.Conflicted(err) {
		t.Fatalf("expected an ordinary error, got %v, %v", rebased, err)
	}
	if strings.Contains(err.Error(), "could not be undone") {
		t.Errorf("expected no word of an undo for a rebase that never began, got %v", err)
	}
}

// A rebase in progress whose abort is refused is half made, and that is said.
func TestARebaseInProgressThatCannotBeAbortedSaysItCouldNotBeUndone(t *testing.T) {
	stuck := filepath.Join(t.TempDir(), "git")
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = --abort ]; then echo cannot abort >&2; exit 1; fi\ndone\nexec git \"$@\"\n"
	if err := os.WriteFile(stuck, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the git that cannot abort: %v", err)
	}
	here := aBranchToRebase(t)
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "README.md", "main's README\n")
	run(t, here, "git", "commit", "-qam", "README main")
	run(t, here, "git", "checkout", "-q", "mw/one")

	rebased, err := rig.New(rig.WithProgram(stuck)).Rebase(context.Background(), here, "main")
	if rebased || err == nil || application.Conflicted(err) {
		t.Fatalf("expected an ordinary error, got %v, %v", rebased, err)
	}
	for _, want := range []string{"the half-made rebase in " + here + " could not be undone", "cannot abort"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %v", want, err)
		}
	}
}
