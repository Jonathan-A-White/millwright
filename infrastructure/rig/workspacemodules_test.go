package rig_test

// With npm workspaces, a package npm cannot hoist is installed under the
// workspace's own node_modules (packages/w/node_modules): a new worktree got the
// root node_modules only, and so lacked it (mw-gq6.2333).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// aWorkspaceLock is a package-lock.json, or the node_modules/.package-lock.json
// of an install, of a rig whose one workspace, packages/w, keeps left-pad at the
// given version in its own node_modules.
func aWorkspaceLock(leftPad string) string {
	return `{"lockfileVersion": 3, "packages": {` +
		`"node_modules/w": {"resolved": "packages/w", "link": true},` +
		`"packages/w": {"version": "1.0.0"},` +
		`"packages/w/node_modules/left-pad": {"version": "` + leftPad + `"}}}` + "\n"
}

// addOverAWorkspaceCheckout cuts a worktree of a node rig with one workspace,
// packages/w, whose lock names left-pad 1.3.0 under it. checkout then makes the
// rig checkout's installed packages/w/node_modules what the test needs, and npm,
// when the worktree is installed, makes both node_modules.
func addOverAWorkspaceCheckout(t *testing.T, checkout func(t *testing.T, here string)) (worktrees *rig.Worktrees, here, dir, log string) {
	t.Helper()
	here, npm, log := aNodeRig(t, false)
	script, err := os.ReadFile(npm)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(npm, append(script, "mkdir -p packages/w/node_modules/made-by-npm\ntouch packages/w/node_modules/made-by-npm/index.js\n"...), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	worktrees = rig.New(rig.WithNpm(npm))
	run(t, here, "git", "pull", "-q", "--ff-only", "origin", "main")
	identify(t, here)
	write(t, here, "package-lock.json", aWorkspaceLock("1.3.0"))
	write(t, here, "packages/w/package.json", "{\"name\":\"w\",\"version\":\"1.0.0\"}\n")
	run(t, here, "git", "add", "package-lock.json", "packages/w/package.json")
	run(t, here, "git", "commit", "-qm", "A workspace")
	run(t, here, "git", "push", "-q", "origin", "main")
	aCheckoutWithBinaries(t, here)
	write(t, here, "node_modules/.package-lock.json", aWorkspaceLock("1.3.0"))
	write(t, here, "packages/w/node_modules/left-pad/index.js", "module.exports = 1\n")
	checkout(t, here)

	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir = application.WorktreeDir(here, "mw-a.1")
	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}
	return worktrees, here, dir, log
}

func TestAFreshWorktreeOfARigWithWorkspacesHasTheWorkspacesOwnNodeModules(t *testing.T) {
	_, here, dir, log := addOverAWorkspaceCheckout(t, func(*testing.T, string) {})

	const name = "packages/w/node_modules/left-pad/index.js"
	theirs, err := os.Stat(filepath.Join(here, name))
	if err != nil {
		t.Fatal(err)
	}
	own, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("the worktree has no %s: %v", name, err)
	}
	if !os.SameFile(theirs, own) {
		t.Errorf("%s of the worktree is not a hard link to the checkout's", name)
	}
	if ran, err := os.ReadFile(log); err == nil {
		t.Errorf("npm ran although the checkout's node_modules are what the lock names: %s", ran)
	}
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("the worktree is not clean with its node_modules: %q", status)
	}
}

func TestAWorkspacesNodeModulesUnlikeTheLockIsInstalledNotCopied(t *testing.T) {
	cases := map[string]struct {
		checkout func(t *testing.T, here string)
		why      string
	}{
		"a version differs": {
			checkout: func(t *testing.T, here string) {
				write(t, here, "node_modules/.package-lock.json", aWorkspaceLock("1.2.0"))
			},
			why: "packages/w/node_modules/left-pad is version 1.2.0, not 1.3.0",
		},
		"it is not there": {
			checkout: func(t *testing.T, here string) {
				if err := os.RemoveAll(filepath.Join(here, "packages", "w", "node_modules")); err != nil {
					t.Fatal(err)
				}
			},
			why: "packages/w/node_modules/left-pad is not installed",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			worktrees, _, dir, log := addOverAWorkspaceCheckout(t, tc.checkout)

			ran, _ := os.ReadFile(log)
			if want := dir + ": ci --no-audit --no-fund\n"; string(ran) != want {
				t.Errorf("npm was run as %q, want %q", ran, want)
			}
			if _, err := os.Stat(filepath.Join(dir, "packages", "w", "node_modules", "left-pad")); err == nil {
				t.Error("the checkout's left-pad was copied into the worktree")
			}
			if note := worktrees.SetupNote(dir); !strings.Contains(note, tc.why) {
				t.Errorf("the setup note is %q, want it to say %q", note, tc.why)
			}
			// The rig's .gitignore says nothing of the node_modules npm ci made.
			if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
				t.Errorf("the worktree is not clean after npm ci: %q", status)
			}
		})
	}
}

func TestAGeneratorFindsAWorkspacesOwnNodeModulesInTheLandingAndItIsTakenAway(t *testing.T) {
	here := aNodeRigRegenerating(t)
	run(t, here, "git", "pull", "-q", "--ff-only", "origin", "main")
	write(t, here, "package-lock.json", aWorkspaceLock("1.3.0"))
	write(t, here, "packages/w/package.json", "{\"name\":\"w\",\"version\":\"1.0.0\"}\n")
	run(t, here, "git", "add", "package-lock.json", "packages/w/package.json")
	run(t, here, "git", "commit", "-qm", "A workspace")
	run(t, here, "git", "push", "-q", "origin", "main")
	write(t, here, "node_modules/.package-lock.json", aWorkspaceLock("1.3.0"))
	write(t, here, "packages/w/node_modules/left-pad/index.js", "module.exports = 1\n")
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"},
		Run: "test -f packages/w/node_modules/left-pad/index.js && node_modules/.bin/gen docs/gen.txt"}}}
	ctx := context.Background()
	worktrees := rig.New()
	run(t, here, "git", "fetch", "-q", "origin")
	dir, err := worktrees.OpenLanding(ctx, here, "origin/main")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worktrees.CloseLanding(ctx, here, dir) }()

	if _, err := worktrees.MergeRuled(ctx, dir, "mw/two", rules); err != nil {
		t.Fatalf("expected the merge settled by a generator that finds the workspace's node_modules, got %v", err)
	}

	if _, err := os.Lstat(filepath.Join(dir, "packages", "w", "node_modules")); err == nil {
		t.Error("expected packages/w/node_modules taken away from the landing again")
	}
	if _, err := os.Stat(filepath.Join(here, "packages", "w", "node_modules", "left-pad", "index.js")); err != nil {
		t.Errorf("expected the checkout's own node_modules left as it was: %v", err)
	}
}
