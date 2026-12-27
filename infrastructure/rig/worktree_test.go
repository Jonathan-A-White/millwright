package rig_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// These tests drive real git against throwaway repositories in a temp
// directory: a bare repository standing in for the rig's origin, a clone
// standing in for the other host, and the checkout this host would dispatch
// from. Nothing reaches the network and nothing touches the factory's rigs.

// aRig makes the bare origin, the other host's clone and this host's checkout,
// and returns the last two.
func aRig(t *testing.T) (here, other string) {
	t.Helper()
	if !rig.Available() {
		t.Skipf("%s is not on PATH", rig.Program)
	}

	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	run(t, root, "git", "init", "--bare", "-q", "-b", "main", origin)

	other = filepath.Join(root, "other")
	run(t, root, "git", "clone", "-q", origin, other)
	identify(t, other)
	write(t, other, "README.md", "# the rig\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "The rig opens")
	run(t, other, "git", "push", "-q", "-u", "origin", "main")

	here = filepath.Join(root, "rigs", "millwright")
	run(t, root, "git", "clone", "-q", origin, here)
	identify(t, here)
	return here, other
}

func run(t *testing.T, dir, program string, args ...string) string {
	t.Helper()
	cmd := gittest.Command(program, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s in %s: %v: %s", program, strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func identify(t *testing.T, dir string) {
	t.Helper()
	run(t, dir, "git", "config", "user.name", "millwright test")
	run(t, dir, "git", "config", "user.email", "test@millwright.invalid")
}

func write(t *testing.T, dir, name, contents string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("making %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func TestAWorktreeIsCutFromWhatTheOtherHostHasPushed(t *testing.T) {
	here, other := aRig(t)
	ctx := context.Background()
	worktrees := rig.New()

	// The other host pushes while this host is not looking.
	write(t, other, "later.md", "the other host pushed this\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")

	dir := application.WorktreeDir(here, "mw-gq6.7")
	branch := application.StoryBranch("mw-gq6.7")
	start := application.StartPoint(worktrees.Remote(), "main")

	// Without a fetch, this host's origin/main is the older commit.
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetching: %v", err)
	}
	if err := worktrees.Add(ctx, here, dir, branch, start); err != nil {
		t.Fatalf("cutting the worktree: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "later.md")); err != nil {
		t.Fatalf("expected the worktree to hold what the other host pushed: %v", err)
	}
	if on := run(t, dir, "git", "rev-parse", "--abbrev-ref", "HEAD"); on != branch {
		t.Fatalf("expected the worktree to be on %q, got %q", branch, on)
	}
	if dir != filepath.Join(filepath.Dir(here), application.WorktreesDir, "mw-gq6.7") {
		t.Fatalf("expected the worktree beside the rig, got %q", dir)
	}

	// A second worktree of the same story is refused: a story's worktree is its
	// own, and reusing one would hide work nobody looked at.
	if err := worktrees.Add(ctx, here, dir, branch, start); err == nil {
		t.Fatal("expected cutting the same worktree twice to fail")
	}

	// Removing takes both the worktree and its branch away.
	if err := worktrees.Remove(ctx, here, dir, branch); err != nil {
		t.Fatalf("removing the worktree: %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatalf("expected %s to be gone", dir)
	}
	if branches := run(t, here, "git", "branch", "--list", branch); branches != "" {
		t.Fatalf("expected the branch %s to be gone, got %q", branch, branches)
	}

	// And removing what is not there is how a failed dispatch tidies up.
	if err := worktrees.Remove(ctx, here, dir, branch); err != nil {
		t.Fatalf("expected removing nothing to be harmless, got %v", err)
	}
}

func TestAWorktreeNeedsSomewhereToBeCutFrom(t *testing.T) {
	here, _ := aRig(t)
	ctx := context.Background()
	worktrees := rig.New()

	if err := worktrees.Add(ctx, here, filepath.Join(here, "..", "nowhere"), "mw/x", ""); err == nil {
		t.Fatal("expected a worktree with no start point to be refused")
	}
	if err := worktrees.Add(ctx, here, "", "mw/x", "origin/main"); err == nil {
		t.Fatal("expected a worktree with no directory to be refused")
	}
	if err := worktrees.Add(ctx, here, filepath.Join(here, "..", "nowhere"), "mw/x", "origin/no-such-branch"); err == nil {
		t.Fatal("expected a worktree cut from a branch that is not there to be refused")
	}
}

func TestAddNoteWritesTheTxidAsANoteOnTheCommitUnderRefsNotesChain(t *testing.T) {
	here, _ := aRig(t)
	commit := run(t, here, "git", "rev-parse", "HEAD")
	w := rig.New()

	if err := w.AddNote(context.Background(), here, "chain", commit, "txid-one"); err != nil {
		t.Fatalf("AddNote: %v", err)
	}
	if got := run(t, here, "git", "notes", "--ref=chain", "show", commit); got != "txid-one" {
		t.Fatalf("note = %q, want txid-one", got)
	}
	if got := run(t, here, "git", "rev-parse", "--verify", "refs/notes/chain"); got == "" {
		t.Fatal("refs/notes/chain is not there")
	}

	// A second note replaces the first: -f.
	if err := w.AddNote(context.Background(), here, "chain", commit, "txid-two"); err != nil {
		t.Fatalf("AddNote again: %v", err)
	}
	if got := run(t, here, "git", "notes", "--ref=chain", "show", commit); got != "txid-two" {
		t.Fatalf("note = %q, want txid-two", got)
	}
}

func TestAddNoteOnARevisionThatIsNotThereFails(t *testing.T) {
	here, _ := aRig(t)
	if err := rig.New().AddNote(context.Background(), here, "chain", "no-such-commit", "txid"); err == nil {
		t.Fatal("a note on a missing commit was written")
	}
}

func TestResolveReadsTheHeadOfTheRemotesDefaultBranchAfterAFetch(t *testing.T) {
	here, other := aRig(t)
	ctx := context.Background()

	// The other host pushes while this host is not looking: Resolve fetches.
	write(t, other, "later.md", "pushed later\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")
	want := run(t, other, "git", "rev-parse", "HEAD")

	got, err := rig.New().Resolve(ctx, here, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Commit != want || got.Branch != "main" || got.Subject != "A later commit" {
		t.Fatalf("Resolve = %+v, want commit %s on main, subject %q", got, want, "A later commit")
	}
}

func TestResolveFallsBackToTheRemotesWordWhenTheCloneHasNoOriginHead(t *testing.T) {
	here, _ := aRig(t)
	run(t, here, "git", "remote", "set-head", "origin", "-d")
	want := run(t, here, "git", "rev-parse", "origin/main")

	got, err := rig.New().Resolve(context.Background(), here, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Commit != want || got.Branch != "main" {
		t.Fatalf("Resolve = %+v, want commit %s on main", got, want)
	}
}

func TestResolveExpandsACommitNamedByItsFirstCharacters(t *testing.T) {
	here, _ := aRig(t)
	full := run(t, here, "git", "rev-parse", "origin/main")

	got, err := rig.New().Resolve(context.Background(), here, full[:8])
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Commit != full || got.Subject != "The rig opens" {
		t.Fatalf("Resolve = %+v, want commit %s, subject %q", got, full, "The rig opens")
	}
	if _, err := rig.New().Resolve(context.Background(), here, "deadbeef"); err == nil {
		t.Fatal("Resolve of a commit that is not there succeeded")
	}
}

func TestCommitOfReadsACommitAsTheCheckoutHasItWithWhenItWasCommitted(t *testing.T) {
	here, _ := aRig(t)
	write(t, here, "NOTES.md", "a note\n")
	run(t, here, "git", "add", "-A")
	cmd := gittest.Command("git", "commit", "-qm", "Merge branch 'mw/mw-x.1' into HEAD")
	cmd.Dir = here
	cmd.Env = append(gittest.Env(), "GIT_COMMITTER_DATE=2026-09-20T15:04:00Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("committing: %v: %s", err, out)
	}
	full := run(t, here, "git", "rev-parse", "HEAD")

	got, err := rig.New().CommitOf(context.Background(), here, full[:7])
	if err != nil {
		t.Fatalf("CommitOf: %v", err)
	}
	if got.Commit != full || got.Subject != "Merge branch 'mw/mw-x.1' into HEAD" || !got.At.Equal(time.Date(2026, 9, 20, 15, 4, 0, 0, time.UTC)) {
		t.Fatalf("CommitOf = %+v, want commit %s, the merge subject, at 2026-09-20T15:04:00Z", got, full)
	}
	if _, err := rig.New().CommitOf(context.Background(), here, "deadbeef"); err == nil {
		t.Fatal("CommitOf of a commit that is not there succeeded")
	}
}

func TestChangedFilesAreWhatTheStoryBranchChangedSinceItsMergeBase(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()

	run(t, here, "git", "checkout", "-q", "-b", "mw/story")
	write(t, here, "src/app.txt", "a newer app\n")
	write(t, here, "src/Reader.tsx", "a reader\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The story's change")

	// What the target gained meanwhile is not the story's change.
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "server/other.txt", "another story's route\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Another story landed")

	got, err := worktrees.ChangedFiles(ctx, here, "main", "mw/story")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"src/Reader.tsx", "src/app.txt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// A file moved is both files changed: a story that moves code into a data folder
// has changed the code's old path too (mw-gq6.1589).
func TestAMovedFileIsBothItsOldPathAndItsNewOneChanged(t *testing.T) {
	here := aRigWithAServer(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/story")
	if err := os.MkdirAll(filepath.Join(here, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, here, "git", "mv", "src/app.txt", "data/app.txt")
	run(t, here, "git", "commit", "-qm", "Moved")

	got, err := rig.New().ChangedFiles(context.Background(), here, "main", "mw/story")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"data/app.txt", "src/app.txt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q, got %q", want, got)
	}
}

func TestABranchThatIsNotThereHasChangedNothing(t *testing.T) {
	here := aRigWithAServer(t)
	got, err := rig.New().ChangedFiles(context.Background(), here, "main", "mw/worked-elsewhere")
	if err != nil || len(got) != 0 {
		t.Errorf("expected nothing changed and no error, got %q, %v", got, err)
	}
}

func TestABranchWithNoCommitsYetHasChangedNothing(t *testing.T) {
	here := aRigWithAServer(t)
	run(t, here, "git", "branch", "mw/just-cut", "main")
	got, err := rig.New().ChangedFiles(context.Background(), here, "main", "mw/just-cut")
	if err != nil || len(got) != 0 {
		t.Errorf("expected nothing changed and no error, got %q, %v", got, err)
	}
}

func TestAddedFilesAreTheNewFilesOfTheBranchWithTheirSizeAndWhetherTheyAreExecutables(t *testing.T) {
	here := aRigWithAServer(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/story")
	write(t, here, "src/app.txt", "a newer app, which is not added\n")
	write(t, here, "notes/new.md", "new notes\n")
	write(t, here, "mw", "\x7fELF"+strings.Repeat("\x00", 60))
	write(t, here, "tools/mw", "\x7fELF"+strings.Repeat("\x00", 60))
	write(t, here, "build.sh", "#!/bin/sh\necho hello\n")
	write(t, here, "dump.bin", strings.Repeat("\x00", 3000))
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The story's change")

	got, err := rig.New().AddedFiles(context.Background(), here, "main", "mw/story")
	if err != nil {
		t.Fatal(err)
	}
	want := []application.AddedFile{
		{Path: "build.sh", Size: 21},
		{Path: "dump.bin", Size: 3000},
		{Path: "mw", Size: 64, Executable: true},
		{Path: "notes/new.md", Size: 10},
		{Path: "tools/mw", Size: 64},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %+v, got %+v", want, got)
	}
}

func TestABranchThatIsNotThereHasAddedNothing(t *testing.T) {
	here := aRigWithAServer(t)
	got, err := rig.New().AddedFiles(context.Background(), here, "main", "mw/worked-elsewhere")
	if err != nil || len(got) != 0 {
		t.Errorf("expected nothing added and no error, got %+v, %v", got, err)
	}
}

func TestAFileOfTheBranchIsReadAsTheBranchHasIt(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	run(t, here, "git", "checkout", "-q", "-b", "mw/story")
	write(t, here, "grinds/maker-request.json", `{"forward":"mayor"}`)
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A grind")
	run(t, here, "git", "checkout", "-q", "main")

	got, found, err := rig.New().ReadBranchFile(ctx, here, "mw/story", "grinds/maker-request.json")
	if err != nil || !found || string(got) != `{"forward":"mayor"}` {
		t.Errorf("expected the branch's file, got %q, %v, %v", got, found, err)
	}
	if _, found, err := rig.New().ReadBranchFile(ctx, here, "mw/story", "grinds/none.json"); found || err != nil {
		t.Errorf("expected a missing file not found without error, got %v, %v", found, err)
	}
	if _, found, err := rig.New().ReadBranchFile(ctx, here, "mw/worked-elsewhere", "grinds/maker-request.json"); found || err != nil {
		t.Errorf("expected a missing branch not found without error, got %v, %v", found, err)
	}
}

func TestACommitIsReadForItsFilesAndTheFilesAsItAndItsParentHeldThem(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	write(t, here, "docs/a.md", "one\n")
	write(t, here, "docs/b.md", "keep\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Two docs")
	write(t, here, "docs/a.md", "two\n")
	write(t, here, "docs/c.md", "new\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "One changed, one added")
	hash := strings.TrimSpace(run(t, here, "git", "rev-parse", "HEAD"))

	files, err := rig.New().CommitFiles(ctx, here, hash)
	if err != nil || !reflect.DeepEqual(files, []string{"docs/a.md", "docs/c.md"}) {
		t.Errorf("expected the two files the commit changed, got %v, %v", files, err)
	}
	if got, found, err := rig.New().ReadFileAt(ctx, here, hash, "docs/a.md"); err != nil || !found || string(got) != "two\n" {
		t.Errorf("expected the file as the commit holds it, got %q, %v, %v", got, found, err)
	}
	if got, found, err := rig.New().ReadFileAt(ctx, here, hash+"^", "docs/a.md"); err != nil || !found || string(got) != "one\n" {
		t.Errorf("expected the file as the parent held it, got %q, %v, %v", got, found, err)
	}
	if _, found, err := rig.New().ReadFileAt(ctx, here, hash+"^", "docs/c.md"); found || err != nil {
		t.Errorf("expected a file the parent lacks not found without error, got %v, %v", found, err)
	}
}

// aNodeRig is aRig with a package-lock.json pushed, and a stand-in npm that
// records where it ran and what it was asked, and makes node_modules the way
// npm ci would. fails makes it exit non-zero with a message instead.
func aNodeRig(t *testing.T, fails bool) (here, npm, log string) {
	t.Helper()
	here, other := aRig(t)
	write(t, other, "package-lock.json", "{}\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "The rig is a node rig")
	run(t, other, "git", "push", "-q", "origin", "main")

	bin := t.TempDir()
	log = filepath.Join(bin, "npm.log")
	npm = filepath.Join(bin, "npm")
	body := "#!/bin/sh\necho \"$PWD: $*\" >> " + log + "\n"
	if fails {
		body += "echo 'npm error code E401: no token for the registry' >&2\nexit 1\n"
	} else {
		body += "mkdir node_modules\n"
	}
	if err := os.WriteFile(npm, []byte(body), 0o755); err != nil {
		t.Fatalf("writing the stand-in npm: %v", err)
	}
	return here, npm, log
}

func TestAFreshWorktreeOfANodeRigWithNothingToLinkFromIsInstalledWithNpmCi(t *testing.T) {
	here, npm, log := aNodeRig(t, false)
	ctx := context.Background()
	worktrees := rig.New(rig.WithNpm(npm))
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")

	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil {
		t.Errorf("the worktree has no node_modules after Add: %v", err)
	}
	ran, _ := os.ReadFile(log)
	if want := dir + ": ci --no-audit --no-fund\n"; string(ran) != want {
		t.Errorf("npm was run as %q, want %q", ran, want)
	}
	note := worktrees.SetupNote(dir)
	if !strings.Contains(note, "npm ci") || !strings.Contains(note, "link") {
		t.Errorf("the setup note is %q, want it to say npm ci was run because there was nothing to link from", note)
	}
}

// aCheckoutWithBinaries gives the rig's checkout a node_modules that holds a
// command in its .bin, as one npm ci has finished does.
func aCheckoutWithBinaries(t *testing.T, here string) {
	t.Helper()
	write(t, here, "node_modules/.bin/tsx", "#!/bin/sh\n")
	// What npm writes of an install, which agrees with aNodeRig's "{}" lock.
	write(t, here, "node_modules/.package-lock.json", "{}\n")
}

func TestSetUpLinksTheCheckoutsNodeModulesIntoAFreshWorktree(t *testing.T) {
	here, npm, log := aNodeRig(t, false)
	ctx := context.Background()
	worktrees := rig.New(rig.WithNpm(npm))
	aCheckoutWithBinaries(t, here)
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")

	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "node_modules", ".bin", "tsx")); err != nil {
		t.Errorf("the worktree finds no node_modules/.bin/tsx after Add: %v", err)
	}
	if ran, err := os.ReadFile(log); err == nil {
		t.Errorf("npm ran although the rig's checkout has node_modules: %s", ran)
	}
	if note := worktrees.SetupNote(dir); note != "" {
		t.Errorf("the setup note is %q, want none", note)
	}
	// The link is a symlink, which a .gitignore line for node_modules/ does not
	// match: git must not offer it to a commit.
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("the worktree is not clean after the link: %q", status)
	}
}

// snapshotTree reads every file, directory and link under root into a map of
// relative path to a description of it and its bytes.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			got[rel] = "link to " + target
		case info.IsDir():
			got[rel] = "dir"
		default:
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			got[rel] = fmt.Sprintf("file %v %q", info.Mode().Perm(), body)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reading %s: %v", root, err)
	}
	return got
}

// An npm ci in a worktree empties node_modules and writes it again: when the
// worktree's node_modules was a link to the rig checkout's, that emptied the
// copy every running Builder uses (mw-gq6.1914).
func TestAnNpmCiInAFreshWorktreeLeavesTheCheckoutsNodeModulesAlone(t *testing.T) {
	here, npm, _ := aNodeRig(t, false)
	ctx := context.Background()
	worktrees := rig.New(rig.WithNpm(npm))
	aCheckoutWithBinaries(t, here)
	if err := os.Chmod(filepath.Join(here, "node_modules", ".bin", "tsx"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, here, "node_modules/left-pad/index.js", "module.exports = 1\n")
	write(t, here, "node_modules/left-pad/package.json", "{\"name\":\"left-pad\"}\n")
	if err := os.Symlink("../left-pad/index.js", filepath.Join(here, "node_modules", ".bin", "left-pad")); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, filepath.Join(here, "node_modules"))
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")
	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}

	own := filepath.Join(dir, "node_modules")
	info, err := os.Lstat(own)
	if err != nil {
		t.Fatalf("the worktree has no node_modules: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Errorf("the worktree's node_modules is %v, want a directory of its own, not a link", info.Mode())
	}
	if out, err := exec.Command(filepath.Join(own, ".bin", "tsx")).CombinedOutput(); err != nil {
		t.Errorf("the worktree's .bin/tsx does not run: %v: %s", err, out)
	}
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("the worktree is not clean with its node_modules: %q", status)
	}

	// What npm ci does: take node_modules away and write it again.
	// npm empties the directory it is given by path, entry by entry, which goes
	// through a link as well as it does through a directory.
	entries, err := os.ReadDir(own)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(own, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(own); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "node_modules/other/index.js", "x\n")

	after := snapshotTree(t, filepath.Join(here, "node_modules"))
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the checkout's node_modules changed with the worktree's npm ci:\nbefore %v\nafter  %v", before, after)
	}
}

// theLock is a package-lock.json, or the node_modules/.package-lock.json of an
// install, that holds bsv-kit at the given commit, fetched by the given scheme.
func theLock(scheme, commit string) string {
	return `{"lockfileVersion": 3, "packages": {"node_modules/bsv-kit": {"version": "0.1.0", "resolved": "` +
		scheme + `://git@github.com/example/bsv-kit.git#` + commit + `"}}}` + "\n"
}

func TestANodeModulesIsComparedWithThePackageLockThatNamesIt(t *testing.T) {
	const (
		leftPad  = `"node_modules/left-pad": {"version": "1.3.0"}`
		onSSH    = `"node_modules/kit": {"version": "0.1.0", "resolved": "git+ssh://git@github.com/example/kit.git#1111111"}`
		onHTTPS  = `"node_modules/kit": {"version": "0.1.0", "resolved": "git+https://github.com/example/kit.git#1111111"}`
		another  = `"node_modules/kit": {"version": "0.1.0", "resolved": "git+ssh://git@github.com/example/kit.git#fec787f"}`
		rootOnly = `"": {"name": "app", "version": "1.0.0"}`
	)
	for name, tc := range map[string]struct {
		lock, installed string
		want            string // "" is alike
	}{
		"alike":                        {lock: rootOnly + "," + leftPad + "," + onSSH, installed: leftPad + "," + onSSH},
		"a version differs":            {lock: leftPad, installed: `"node_modules/left-pad": {"version": "1.2.0"}`, want: "node_modules/left-pad is version 1.2.0, not 1.3.0"},
		"a commit differs":             {lock: onSSH, installed: another, want: "node_modules/kit is at commit fec787f, not 1111111"},
		"an entry the lock has not":    {lock: leftPad, installed: leftPad + "," + onSSH, want: "node_modules/kit is installed, and package-lock.json does not have it"},
		"a needed entry not installed": {lock: leftPad + "," + onSSH, installed: leftPad, want: "node_modules/kit is not installed"},
		"optional ones not installed": {lock: leftPad + `,"node_modules/a": {"version": "1.0.0", "optional": true},` +
			`"node_modules/b": {"version": "1.0.0", "devOptional": true},"node_modules/c": {"version": "1.0.0", "peer": true}`, installed: leftPad},
		"ssh against https of one commit": {lock: onSSH, installed: onHTTPS},
		"workspace entries": {lock: `"packages/app": {"version": "1.0.0"},"packages/app/node_modules/left-pad": {"version": "1.0.0"},` +
			`"node_modules/app": {"resolved": "packages/app", "link": true}`, installed: ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "package-lock.json", `{"packages": {`+tc.lock+`}}`)
			write(t, dir, "node_modules/.package-lock.json", `{"packages": {`+tc.installed+`}}`)

			got := rig.UnlikeLockForTest(filepath.Join(dir, "package-lock.json"), filepath.Join(dir, "node_modules"))
			if got != tc.want {
				t.Errorf("unlike = %q, want %q", got, tc.want)
			}
		})
	}
	for name, record := range map[string]string{"no .package-lock.json": "", "an unreadable .package-lock.json": "half a fi"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "package-lock.json", "{}\n")
			if record != "" {
				write(t, dir, "node_modules/.package-lock.json", record)
			}
			got := rig.UnlikeLockForTest(filepath.Join(dir, "package-lock.json"), filepath.Join(dir, "node_modules"))
			if !strings.Contains(got, "node_modules/.package-lock.json is missing or cannot be read") {
				t.Errorf("unlike = %q, want the record named as missing or unreadable", got)
			}
		})
	}
}

// addOverACheckoutHolding cuts a worktree of a node rig whose package-lock.json
// names bsv-kit at commit 1111111, from a checkout whose node_modules was
// installed with the given .package-lock.json.
func addOverACheckoutHolding(t *testing.T, installed string) (worktrees *rig.Worktrees, here, dir, log string) {
	t.Helper()
	here, npm, log := aNodeRig(t, false)
	ctx := context.Background()
	worktrees = rig.New(rig.WithNpm(npm))
	run(t, here, "git", "pull", "-q", "--ff-only", "origin", "main")
	identify(t, here)
	write(t, here, "package-lock.json", theLock("git+ssh", "1111111"))
	run(t, here, "git", "commit", "-qam", "Lock bsv-kit")
	run(t, here, "git", "push", "-q", "origin", "main")
	aCheckoutWithBinaries(t, here)
	write(t, here, "node_modules/bsv-kit/index.js", "module.exports = 1\n")
	write(t, here, "node_modules/.package-lock.json", installed)
	before := snapshotTree(t, filepath.Join(here, "node_modules"))

	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir = application.WorktreeDir(here, "mw-a.1")
	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if after := snapshotTree(t, filepath.Join(here, "node_modules")); !reflect.DeepEqual(before, after) {
		t.Errorf("the checkout's node_modules changed with Add:\nbefore %v\nafter  %v", before, after)
	}
	return worktrees, here, dir, log
}

// A rig checkout is moved forward by git, but nothing installs there, so its
// node_modules falls behind the lock and the Builder started on old packages
// (mw-f2wn7fq).
func TestSetUpRunsNpmCiWhenTheCheckoutsNodeModulesIsNotWhatThePackageLockNames(t *testing.T) {
	worktrees, _, dir, log := addOverACheckoutHolding(t, theLock("git+ssh", "fec787f"))

	ran, _ := os.ReadFile(log)
	if want := dir + ": ci --no-audit --no-fund\n"; string(ran) != want {
		t.Errorf("npm was run as %q, want %q", ran, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "bsv-kit")); err == nil {
		t.Error("the checkout's old bsv-kit was copied into the worktree")
	}
	note := worktrees.SetupNote(dir)
	if !strings.Contains(note, "the checkout's node_modules is not what package-lock.json names: node_modules/bsv-kit") {
		t.Errorf("the setup note is %q, want it to name the entry that is unlike", note)
	}
	// The rig's .gitignore says nothing of node_modules, and the copy it used to
	// get was kept out of git.
	if status := run(t, dir, "git", "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Errorf("the worktree is not clean after npm ci: %q", status)
	}
}

func TestSetUpCopiesACheckoutsNodeModulesThatIsWhatThePackageLockNames(t *testing.T) {
	worktrees, here, dir, log := addOverACheckoutHolding(t, theLock("git+https", "1111111"))

	if ran, err := os.ReadFile(log); err == nil {
		t.Errorf("npm ran although the checkout's node_modules is what the lock names: %s", ran)
	}
	if note := worktrees.SetupNote(dir); note != "" {
		t.Errorf("the setup note is %q, want none", note)
	}
	for _, name := range []string{"node_modules/bsv-kit/index.js", "node_modules/.bin/tsx"} {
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
	}
}

func TestSetUpInstallsWhenTheCheckoutsNodeModulesHoldsNoBinaries(t *testing.T) {
	here, npm, log := aNodeRig(t, false)
	ctx := context.Background()
	worktrees := rig.New(rig.WithNpm(npm))
	if err := os.Mkdir(filepath.Join(here, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")

	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}

	ran, _ := os.ReadFile(log)
	if want := dir + ": ci --no-audit --no-fund\n"; string(ran) != want {
		t.Errorf("npm was run as %q, want %q", ran, want)
	}
}

func TestAFreshWorktreeOfARigWithoutAPackageLockIsNotInstalled(t *testing.T) {
	here, _ := aRig(t)
	ctx := context.Background()
	log := filepath.Join(t.TempDir(), "npm.log")
	npm := filepath.Join(filepath.Dir(log), "npm")
	if err := os.WriteFile(npm, []byte("#!/bin/sh\necho ran >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	worktrees := rig.New(rig.WithNpm(npm))
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")

	if err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main")); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("npm ran for a rig with no package-lock.json")
	}
}

func TestAFailedNpmCiFailsAddWithItsErrorAndLeavesNothingBehind(t *testing.T) {
	here, npm, _ := aNodeRig(t, true)
	ctx := context.Background()
	worktrees := rig.New(rig.WithNpm(npm))
	if err := worktrees.Fetch(ctx, here); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	dir := application.WorktreeDir(here, "mw-a.1")
	branch := application.StoryBranch("mw-a.1")

	err := worktrees.Add(ctx, here, dir, branch, application.StartPoint(rig.DefaultRemote, "main"))
	if err == nil {
		t.Fatal("Add succeeded although npm ci failed")
	}
	for _, want := range []string{"npm ci", "E401: no token for the registry"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q does not say %q", err, want)
		}
	}
	if there, _ := worktrees.Exists(ctx, here, dir, branch); there {
		t.Error("the worktree or its branch is still there after the failed install")
	}
	if note := worktrees.SetupNote(dir); note != "" {
		t.Errorf("the setup note is %q after a failure, want none", note)
	}
}

// cutAStoryWorktree fetches the rig's origin and cuts a story's worktree from
// origin/main the way a dispatch does.
func cutAStoryWorktree(t *testing.T, here string) {
	t.Helper()
	w := rig.New()
	ctx := context.Background()
	if err := w.Fetch(ctx, here); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	dir := filepath.Join(filepath.Dir(here), "worktrees", "story")
	if err := w.Add(ctx, here, dir, "mw/story", "origin/main"); err != nil {
		t.Fatalf("Add: %v", err)
	}
}

// A box never lands a story into its rig checkout, so the checkout's local main
// stays where the clone left it while origin/main moves on: a Builder's
// acceptance line worded "against main" then reads a base months old
// (mw-gq6.1183).
func TestACutWorktreeFollowsAFetchWithTheCheckoutsLocalMainAtOriginMain(t *testing.T) {
	here, other := aRig(t)

	write(t, other, "later.md", "pushed later\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")
	want := run(t, other, "git", "rev-parse", "HEAD")

	cutAStoryWorktree(t, here)
	if got := run(t, here, "git", "rev-parse", "origin/main"); got != want {
		t.Fatalf("origin/main = %s, want %s", got, want)
	}
	if got := run(t, here, "git", "rev-parse", "main"); got != want {
		t.Fatalf("local main = %s after a fetch, want origin/main %s", got, want)
	}
	if _, err := os.Stat(filepath.Join(here, "later.md")); err != nil {
		t.Fatalf("the checkout's files did not follow main: %v", err)
	}
}

func TestACutWorktreeMovesALocalMainThatIsNotCheckedOutToOriginMain(t *testing.T) {
	here, other := aRig(t)
	run(t, here, "git", "checkout", "-q", "-b", "elsewhere")

	write(t, other, "later.md", "pushed later\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")
	want := run(t, other, "git", "rev-parse", "HEAD")

	cutAStoryWorktree(t, here)
	if got := run(t, here, "git", "rev-parse", "main"); got != want {
		t.Fatalf("local main = %s after a fetch, want origin/main %s", got, want)
	}
	if got := run(t, here, "git", "rev-parse", "--abbrev-ref", "HEAD"); got != "elsewhere" {
		t.Fatalf("the checkout moved to %s", got)
	}
}

func TestACutWorktreeLeavesALocalMainThatIsAheadOfOriginMainAlone(t *testing.T) {
	here, other := aRig(t)
	write(t, here, "merged.md", "merged here, not pushed yet\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A merge not pushed yet")
	ahead := run(t, here, "git", "rev-parse", "HEAD")

	write(t, other, "later.md", "pushed later\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")

	cutAStoryWorktree(t, here)
	if got := run(t, here, "git", "rev-parse", "main"); got != ahead {
		t.Fatalf("local main = %s, want it left at %s", got, ahead)
	}
}

func TestACutWorktreeLeavesADirtyCheckoutsMainAndItsFilesAlone(t *testing.T) {
	here, other := aRig(t)
	write(t, other, "README.md", "# the rig, changed\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "README changed")
	run(t, other, "git", "push", "-q", "origin", "main")
	write(t, here, "README.md", "# the rig, edited here\n")

	cutAStoryWorktree(t, here)
	b, err := os.ReadFile(filepath.Join(here, "README.md"))
	if err != nil || string(b) != "# the rig, edited here\n" {
		t.Fatalf("README.md = %q, %v; want the edit kept", b, err)
	}
}

// TestRebaseRefusesABranchHoldingAMergeCommitAndNamesIt drives real git: an
// earlier attempt merged main into its branch and resolved a conflict there.
// A plain rebase would drop that merge and its resolution without a word, so
// the rebase is not begun, the branch is left as it was, and the error names
// the merge.
func TestRebaseRefusesABranchHoldingAMergeCommitAndNamesIt(t *testing.T) {
	here, _ := aRig(t)
	ctx := context.Background()
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "notes.md", "one's notes\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Notes one")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "notes.md", "main's notes\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Notes main")
	run(t, here, "git", "checkout", "-q", "mw/one")
	cmd := gittest.Command("git", "merge", "main", "-m", "Merge main into the attempt")
	cmd.Dir = here
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected the merge to conflict, got: %s", out)
	}
	write(t, here, "notes.md", "the resolution\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Merge main into the attempt")
	merge := run(t, here, "git", "rev-parse", "--short", "HEAD")
	head := run(t, here, "git", "rev-parse", "HEAD")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "other.md", "main moves on\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Main moves on")
	run(t, here, "git", "checkout", "-q", "mw/one")

	rebased, err := rig.New().Rebase(ctx, here, "main")
	if rebased || err == nil {
		t.Fatalf("expected the rebase refused, got %v, %v", rebased, err)
	}
	if application.Conflicted(err) {
		t.Errorf("expected the merge named, not a conflict, got %v", err)
	}
	for _, want := range []string{merge, "Merge main into the attempt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to name %q, got %v", want, err)
		}
	}
	if got := run(t, here, "git", "rev-parse", "HEAD"); got != head {
		t.Errorf("expected the branch left on %s, it is on %s", head, got)
	}
	if got := run(t, here, "git", "show", "HEAD:notes.md"); got != "the resolution" {
		t.Errorf("expected the resolution kept, got %q", got)
	}
}

// TestRebaseStillRebasesABranchOfPlainCommits keeps the refusal to merges: a
// branch of plain commits goes onto a moved target as before.
func TestRebaseStillRebasesABranchOfPlainCommits(t *testing.T) {
	here, _ := aRig(t)
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "one.md", "one\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "One")
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "two.md", "two\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Two")
	run(t, here, "git", "checkout", "-q", "mw/one")

	rebased, err := rig.New().Rebase(context.Background(), here, "main")
	if err != nil || !rebased {
		t.Fatalf("expected a clean rebase, got %v, %v", rebased, err)
	}
	if got := run(t, here, "git", "show", "HEAD:two.md"); got != "two" {
		t.Errorf("expected main's file under the rebased branch, got %q", got)
	}
}

// A story's worktree cut while the rig's after-landing run holds its slot leaves
// the checkout's files where they are (mw-gq6.2168).
func TestACutWorktreeLeavesACheckoutItsAfterLandingRunHolds(t *testing.T) {
	here, other := aRig(t)
	was := run(t, here, "git", "rev-parse", "main")

	write(t, other, "later.md", "pushed later\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "A later commit")
	run(t, other, "git", "push", "-q", "origin", "main")

	ctx := context.Background()
	holding, err := rig.NewSlots(rig.WithSlotSuffix(rig.AfterLandingSlotSuffix)).Take(ctx, here, "an after-landing run")
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	defer func() { _ = holding.Release(ctx) }()

	cutAStoryWorktree(t, here)
	if got := run(t, here, "git", "rev-parse", "main"); got != was {
		t.Fatalf("local main = %s under a running after-landing run, want it left at %s", got, was)
	}
}
