package doctor_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// stalenessOfAClone is a vault clone one commit behind its origin, whose
// working file holds the old text while origin's main holds the new.
func stalenessOfAClone(t *testing.T, oldText, newText string) (clone string) {
	t.Helper()
	root := t.TempDir()
	origin, clone := filepath.Join(root, "origin"), filepath.Join(root, "clone")
	if err := os.MkdirAll(filepath.Join(origin, "hosts"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, origin, "init", "-q", "-b", "main")
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(origin, application.BoostConfigFile), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, origin, "add", "-A")
		runGit(t, origin, "commit", "-q", "-m", "boost-config")
	}
	write(oldText)
	if out, err := exec.Command("git", "clone", "-q", origin, clone).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	write(newText)
	return clone
}

func TestGitBoostOriginReadsOriginsFileAndLeavesTheCloneAlone(t *testing.T) {
	clone := stalenessOfAClone(t, oldGateLine, newGateLine)
	text, exists, err := doctor.GitBoostOrigin{Dir: clone, Path: application.BoostConfigFile}.Read(context.Background())
	if err != nil || !exists || string(text) != newGateLine {
		t.Fatalf("expected origin's new file, got %q exists=%v err=%v", text, exists, err)
	}
	if data, _ := os.ReadFile(filepath.Join(clone, application.BoostConfigFile)); string(data) != oldGateLine {
		t.Fatalf("expected the clone's work tree untouched, got %q", data)
	}
}

func TestGitBoostOriginSaysWhenOriginHasNoSuchFile(t *testing.T) {
	clone := stalenessOfAClone(t, oldGateLine, newGateLine)
	_, exists, err := doctor.GitBoostOrigin{Dir: clone, Path: "hosts/nothing.toml"}.Read(context.Background())
	if err != nil || exists {
		t.Fatalf("expected no file and no error, got exists=%v err=%v", exists, err)
	}
}

func TestGitBoostOriginSaysWhyAFetchFailed(t *testing.T) {
	clone := stalenessOfAClone(t, oldGateLine, newGateLine)
	runGit(t, clone, "remote", "set-url", "origin", filepath.Join(clone, "gone"))
	_, _, err := doctor.GitBoostOrigin{Dir: clone, Path: application.BoostConfigFile}.Read(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fetching origin") {
		t.Fatalf("expected a fetch error, got %v", err)
	}
}

// A git that never answers is ended at the bound, and the read says so.
func TestGitBoostOriginOutrunningItsBoundIsAnError(t *testing.T) {
	hang := filepath.Join(t.TempDir(), "git")
	// The stand-in git never answers; the bound ends it.
	if err := os.WriteFile(hang, []byte("#!/bin/sh\nexec sleep 3600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	g := doctor.GitBoostOrigin{Dir: t.TempDir(), Path: application.BoostConfigFile, Program: hang, Bound: 200 * time.Millisecond}
	err := endsBeforeTheHangGuard(t, "the read", func() error {
		_, _, err := g.Read(context.Background())
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "took more than") {
		t.Fatalf("expected the bound said, got %v", err)
	}
}
