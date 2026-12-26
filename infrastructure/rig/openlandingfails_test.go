package rig_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2249: the trial merge before a close-out's gate opens a landing, so one
// that cannot be opened, its git stopped after it made the worktree and before it
// could say so, leaves nothing behind.
func TestALandingThatCannotBeOpenedLeavesNothing(t *testing.T) {
	root := t.TempDir()
	rigDir := filepath.Join(root, "rig")
	said := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	said("init", "-b", "main", rigDir)
	said("-C", rigDir, "commit", "--allow-empty", "-m", "first")

	// Git as it is, but its "worktree add" is stopped once it has made the
	// worktree, leaving it locked as git does while it makes one.
	stopped := filepath.Join(root, "git-stopped")
	script := "#!/bin/sh\ncase \"$*\" in\n*'worktree add'*)\n" +
		"  git \"$@\" || exit 1\n  eval dir=\\${$(($# - 1))}\n  git -C \"$dir\" worktree lock \"$dir\"\n  exit 1;;\nesac\nexec git \"$@\"\n"
	if err := os.WriteFile(stopped, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := rig.New(rig.WithProgram(stopped)).OpenLanding(context.Background(), rigDir, "main"); err == nil {
		t.Fatal("expected the landing not to be opened")
	}
	left, err := filepath.Glob(filepath.Join(root, application.LandingPrefix+"*"))
	if err != nil || len(left) != 0 {
		t.Errorf("expected no landing directory left, got %q (%v)", left, err)
	}
	if list := said("-C", rigDir, "worktree", "list"); strings.Count(list, "\n") != 0 {
		t.Errorf("expected only the rig's own checkout listed, got:\n%s", list)
	}
}
