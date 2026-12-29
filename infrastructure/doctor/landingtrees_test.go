package doctor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := gittest.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// aRigWithALanding makes a rig on main with a commit, and a landing worktree
// of it detached at main, beside it.
func aRigWithALanding(t *testing.T) (rig, landing string) {
	t.Helper()
	parent := t.TempDir()
	rig = filepath.Join(parent, "rig")
	if err := os.MkdirAll(rig, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, rig, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(rig, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, rig, "add", ".")
	gitIn(t, rig, "commit", "-q", "-m", "first")
	landing = filepath.Join(parent, ".mw-landing-123")
	gitIn(t, rig, "worktree", "add", "-q", "--detach", landing, "main")
	return rig, landing
}

func TestLandingTreesRemovesACleanLandingOnMainAndPrunesIt(t *testing.T) {
	rig, landing := aRigWithALanding(t)
	trees := LandingTrees{}

	if spare, why := trees.Spare(context.Background(), landing); !spare {
		t.Fatalf("expected a clean landing on main to be spare, got %q", why)
	}
	if _, err := trees.Remove(context.Background(), landing); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(landing); !os.IsNotExist(err) {
		t.Errorf("expected %s gone, got %v", landing, err)
	}
	if listed := gitIn(t, rig, "worktree", "list"); strings.Contains(listed, "mw-landing") {
		t.Errorf("expected git's record pruned, got %q", listed)
	}
}

func TestLandingTreesKeepsALandingThatMayHoldSomeonesWork(t *testing.T) {
	t.Run("uncommitted changes", func(t *testing.T) {
		_, landing := aRigWithALanding(t)
		if err := os.WriteFile(filepath.Join(landing, "new.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		spare, why := LandingTrees{}.Spare(context.Background(), landing)
		if spare || !strings.Contains(why, "uncommitted") {
			t.Errorf("expected it kept for uncommitted changes, got %v %q", spare, why)
		}
	})
	t.Run("a commit not on main", func(t *testing.T) {
		_, landing := aRigWithALanding(t)
		if err := os.WriteFile(filepath.Join(landing, "a.txt"), []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, landing, "commit", "-q", "-am", "mine")
		spare, why := LandingTrees{}.Spare(context.Background(), landing)
		if spare || !strings.Contains(why, "not on main") {
			t.Errorf("expected it kept for a commit not on main, got %v %q", spare, why)
		}
	})
	t.Run("a process running in it", func(t *testing.T) {
		_, landing := aRigWithALanding(t)
		sleeper := exec.Command("sleep", "60")
		sleeper.Dir = landing
		if err := sleeper.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() }()
		spare, why := LandingTrees{}.Spare(context.Background(), landing)
		if spare || !strings.Contains(why, "process is running") {
			t.Errorf("expected it kept for a running process, got %v %q", spare, why)
		}
	})
}

// commitFile writes content to name in dir and commits it.
func commitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", name)
	gitIn(t, dir, "commit", "-q", "-m", name)
}

// aRigWithATriedMerge makes the landing's HEAD the throwaway merge of a story's
// branch into main; the rig's main does not yet hold the story.
func aRigWithATriedMerge(t *testing.T) (rig, landing string) {
	t.Helper()
	rig, landing = aRigWithALanding(t)
	gitIn(t, rig, "checkout", "-q", "-b", "story")
	commitFile(t, rig, "story.txt", "story")
	gitIn(t, rig, "checkout", "-q", "main")
	commitFile(t, rig, "main.txt", "main")
	gitIn(t, landing, "checkout", "-q", "--detach", "main")
	gitIn(t, landing, "merge", "-q", "--no-ff", "-m", "tried", "story")
	return rig, landing
}

func landTheStory(t *testing.T, rig string) {
	t.Helper()
	gitIn(t, rig, "merge", "-q", "--no-ff", "-m", "landed", "story")
}

func expectKept(t *testing.T, trees LandingTrees, landing, want string) {
	t.Helper()
	spare, why := trees.Spare(context.Background(), landing)
	if spare || !strings.Contains(why, want) {
		t.Errorf("expected it kept with %q, got %v %q", want, spare, why)
	}
	if _, err := trees.Remove(context.Background(), landing); err == nil {
		t.Errorf("expected Remove to leave it in place too")
	}
	if _, err := os.Stat(landing); err != nil {
		t.Errorf("expected %s still there: %v", landing, err)
	}
}

func TestLandingTreesRemovesAMergeThatAddsNothingAndSaysItsParents(t *testing.T) {
	rig, landing := aRigWithATriedMerge(t)
	landTheStory(t, rig)
	trees := LandingTrees{}
	main, story := gitIn(t, landing, "rev-parse", "HEAD^1"), gitIn(t, landing, "rev-parse", "HEAD^2")

	if spare, why := trees.Spare(context.Background(), landing); !spare {
		t.Fatalf("expected it spare, got %q", why)
	}
	merges, err := trees.Remove(context.Background(), landing)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !strings.Contains(merges, main+" and "+story) {
		t.Errorf("expected both parents named, got %q", merges)
	}
	if _, err := os.Stat(landing); !os.IsNotExist(err) {
		t.Errorf("expected %s gone, got %v", landing, err)
	}
}

func TestLandingTreesKeepsAMergeThatIsNotWhollyOnMain(t *testing.T) {
	t.Run("a parent not on main", func(t *testing.T) {
		_, landing := aRigWithATriedMerge(t)
		expectKept(t, LandingTrees{}, landing, "not on main")
	})
	t.Run("a hand edit in the merge", func(t *testing.T) {
		rig, landing := aRigWithATriedMerge(t)
		landTheStory(t, rig)
		if err := os.WriteFile(filepath.Join(landing, "a.txt"), []byte("by hand"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, landing, "commit", "-q", "-a", "--amend", "--no-edit")
		expectKept(t, LandingTrees{}, landing, "holds changes of its own")
	})
	t.Run("a plain commit on top of the merge", func(t *testing.T) {
		rig, landing := aRigWithATriedMerge(t)
		landTheStory(t, rig)
		commitFile(t, landing, "mine.txt", "mine")
		expectKept(t, LandingTrees{}, landing, "not on main")
	})
	t.Run("an octopus, whose remerge-diff git does not show", func(t *testing.T) {
		rig, landing := aRigWithALanding(t)
		for _, branch := range []string{"one", "two"} {
			gitIn(t, rig, "checkout", "-q", "-b", branch, "main")
			commitFile(t, rig, branch+".txt", branch)
		}
		gitIn(t, rig, "checkout", "-q", "main")
		commitFile(t, rig, "main.txt", "main")
		gitIn(t, landing, "checkout", "-q", "--detach", "main")
		gitIn(t, landing, "merge", "-q", "--no-ff", "-m", "tried", "one", "two")
		gitIn(t, rig, "merge", "-q", "--no-ff", "-m", "landed one", "one")
		gitIn(t, rig, "merge", "-q", "--no-ff", "-m", "landed two", "two")
		expectKept(t, LandingTrees{}, landing, "not on main")
	})
	for _, failing := range []string{"rev-list", "show"} {
		t.Run("a git that cannot answer "+failing, func(t *testing.T) {
			rig, landing := aRigWithATriedMerge(t)
			landTheStory(t, rig)
			git := filepath.Join(t.TempDir(), "git")
			script := "#!/bin/sh\nif [ \"$1\" = " + failing + " ]; then echo 'fatal: no answer' >&2; exit 128; fi\nexec git \"$@\"\n"
			if err := os.WriteFile(git, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			expectKept(t, LandingTrees{Program: git}, landing, "fatal: no answer")
		})
	}
}

// aRigWithLentLinks makes a clean landing on main holding the two links a
// generator's run is lent, to directories of the rig's checkout that its
// ignore patterns, ending in a slash, do not match as links.
func aRigWithLentLinks(t *testing.T) (rig, landing string) {
	t.Helper()
	rig, landing = aRigWithALanding(t)
	commitFile(t, rig, ".gitignore", "/shots/\n/test-results/\n")
	gitIn(t, landing, "checkout", "-q", "--detach", "main")
	for _, name := range []string{"shots", "test-results"} {
		if err := os.MkdirAll(filepath.Join(rig, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rig, name, "kept.txt"), []byte("kept"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(rig, name), filepath.Join(landing, name)); err != nil {
			t.Fatal(err)
		}
	}
	return rig, landing
}

func TestLandingTreesKeepsAndUnlinksNothingWhenMoreThanLentLinksChanged(t *testing.T) {
	link := func(t *testing.T, target, at string) {
		t.Helper()
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(t *testing.T, rig, landing string){
		"an untracked file beside them": func(t *testing.T, _, landing string) {
			if err := os.WriteFile(filepath.Join(landing, "mine.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a link to a path outside the checkout": func(t *testing.T, _, landing string) {
			link(t, t.TempDir(), filepath.Join(landing, "elsewhere"))
		},
		"a link into the checkout at another relative path": func(t *testing.T, rig, landing string) {
			link(t, filepath.Join(rig, "shots"), filepath.Join(landing, "other"))
		},
		"a tracked file replaced by a link": func(t *testing.T, rig, landing string) {
			if err := os.Remove(filepath.Join(landing, "a.txt")); err != nil {
				t.Fatal(err)
			}
			link(t, filepath.Join(rig, "a.txt"), filepath.Join(landing, "a.txt"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig, landing := aRigWithLentLinks(t)
			change(t, rig, landing)
			expectKept(t, LandingTrees{}, landing, "uncommitted changes")
			for _, kept := range []string{"shots", "test-results"} {
				if _, err := os.Lstat(filepath.Join(landing, kept)); err != nil {
					t.Errorf("expected the link %s left: %v", kept, err)
				}
			}
		})
	}
}

func TestLandingTreesTakesLentLinksAwayAndNotWhatTheyPointAt(t *testing.T) {
	rig, landing := aRigWithLentLinks(t)
	if _, err := (LandingTrees{}).Remove(context.Background(), landing); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(landing); !os.IsNotExist(err) {
		t.Errorf("expected %s gone, got %v", landing, err)
	}
	for _, name := range []string{"shots", "test-results"} {
		if _, err := os.Stat(filepath.Join(rig, name, "kept.txt")); err != nil {
			t.Errorf("expected the checkout's %s kept: %v", name, err)
		}
	}
}
