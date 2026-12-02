package rig

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitTocWritesTheTableAndCommitsOnlyThatDoc(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q")
	doc := "# Title\n\n<!-- toc -->\n\n- [Old](#old)\n\n<!-- /toc -->\n\n## New\n\ntext\n"
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "first")
	// A second, unrelated change that is staged must stay out of the commit.
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := New()
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	if err := w.CommitToc(context.Background(), dir, []string{"a.md"}, "a.md: table of contents (mw toc fix, mw-t.1)"); err != nil {
		t.Fatal(err)
	}
	if shown := run("show", "--stat", "--format=%s", "HEAD"); !strings.Contains(shown, "a.md: table of contents (mw toc fix, mw-t.1)") || strings.Contains(shown, "other.txt") {
		t.Errorf("expected a commit of a.md alone, got:\n%s", shown)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "a.md"))
	if !strings.Contains(string(got), "- [New](#new)") || strings.Contains(string(got), "[Old]") {
		t.Errorf("expected the table rewritten, got:\n%s", got)
	}
	// Nothing left to write is an error, and so is a path outside the worktree.
	if err := w.CommitToc(context.Background(), dir, []string{"a.md"}, "m"); err == nil {
		t.Errorf("expected an error when the table is already current")
	}
	if err := w.CommitToc(context.Background(), dir, []string{"../a.md"}, "m"); err == nil {
		t.Errorf("expected an error for a path outside the worktree")
	}
}
