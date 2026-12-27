// Package rig cuts a story its own working copy of a rig by shelling out to
// git. It is the adapter behind application.Worktrees.
//
// A story is worked in a git worktree of the rig rather than in the rig's own
// checkout: two stories may be in flight at once on one host, and neither may
// see the other's half-finished work. The worktree sits beside the rig, on a
// branch of the story's own, cut from the target branch as the rig's origin has
// it — never from a local branch, which on a two-host factory may be behind
// whatever the other host pushed an hour ago.
package rig

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
)

// Program is the command this adapter shells out to, and DefaultRemote is the
// remote a rig's target branch is read from.
const (
	Program       = "git"
	DefaultRemote = "origin"
	// Npm is the command a node rig's fresh worktree is installed with.
	Npm = "npm"
)

// Worktrees makes and removes the worktrees of the rigs this host has checked
// out. It holds no state: every call names the rig it works in.
type Worktrees struct {
	program  string
	remote   string
	raceWait time.Duration
	// refreshLimit is the longest a grind refresh's fetch may run (mw-gq6.647).
	refreshLimit time.Duration
	// buildLimits is the limit of a backend build by the rig's checkout, and
	// buildStretch how many times it a build is waited for (mw-gq6.1291).
	buildLimits  map[string]time.Duration
	buildStretch int
	mergeScript  string
	// regenerator runs a rig's regenerated_files commands (mw-gq6.1666); nil is
	// the host's shell.
	regenerator Regenerator
	// endProcess ends one process found holding a worktree (mw-gq6.876).
	endProcess func(pid int) error
	// writersWait is how long endWriters tries (mw-gq6.876).
	writersWait time.Duration
	// npm is the command that installs a node rig's packages in a fresh
	// worktree (mw-gq6.1126), and setupNotes what Add did there, by worktree
	// directory, for SetupNote to hand on.
	npm string
	// npmBound is the most one run of an npm ci of this adapter's own may take.
	npmBound time.Duration
	// regenerateLimit is the most one generator of a landing may run.
	regenerateLimit time.Duration
	setupMu         sync.Mutex
	setupNotes      map[string]string
}

// Worktrees satisfies the port.
var _ application.Worktrees = (*Worktrees)(nil)
var _ application.SuiteTrees = (*Worktrees)(nil)
var _ application.CommitNotes = (*Worktrees)(nil)
var _ application.RigHeads = (*Worktrees)(nil)
var _ application.WorktreeSetup = (*Worktrees)(nil)
var _ application.FactoryCommits = (*Worktrees)(nil)

// Option is a setting of a Worktrees, given to New.
type Option func(*Worktrees)

// WithProgram names the git command to run, for a host that keeps it somewhere
// unusual — and for a test that needs a stand-in.
func WithProgram(program string) Option {
	return func(w *Worktrees) { w.program = program }
}

// WithRaceWait sets how long a grind refresh waits before its first try again
// of a fetch that lost a ref's lock, the wait growing by as much each time; a
// test gives zero so as never to sleep.
func WithRaceWait(d time.Duration) Option {
	return func(w *Worktrees) { w.raceWait = d }
}

// WithRefreshLimit sets how long a grind refresh may run before its fetch is
// killed and counted as failed; a test gives a short one so as never to wait
// GrindRefreshLimit.
func WithRefreshLimit(d time.Duration) Option {
	return func(w *Worktrees) { w.refreshLimit = d }
}

// WithNpm names the npm command a node rig's fresh worktree is installed with,
// for a host that keeps it somewhere unusual and for a test that needs a
// stand-in.
func WithNpm(program string) Option {
	return func(w *Worktrees) { w.npm = program }
}

// WithNpmBound names the most one run of the npm ci a new worktree or a
// landing's generator is installed with may take, instead of InstallBound.
func WithNpmBound(d time.Duration) Option {
	return func(w *Worktrees) {
		if d > 0 {
			w.npmBound = d
		}
	}
}

// WithRegenerateLimit names the most one generator of a rig's
// regenerated_files may run in a landing, instead of RegenerateLimit.
func WithRegenerateLimit(d time.Duration) Option {
	return func(w *Worktrees) {
		if d > 0 {
			w.regenerateLimit = d
		}
	}
}

// WithMergeScript replaces the trim-safe merge driver mw carries
// (millwright.TrimMergeScript) on every merge and rebase: for a test that needs
// a driver that fails.
func WithMergeScript(script string) Option {
	return func(w *Worktrees) { w.mergeScript = script }
}

// WithBuildLimits names the limit of each rig's backend build, by the path of the
// rig's checkout, from the [after_landing_limit] table of the config file as the
// after-landing step reads it (WithAfterLimits): a rig the table does not name, or
// names with no time, keeps application.AfterLandingLimit.
func WithBuildLimits(limits map[string]time.Duration) Option {
	return func(w *Worktrees) {
		for dir, limit := range limits {
			if limit > 0 {
				if w.buildLimits == nil {
					w.buildLimits = map[string]time.Duration{}
				}
				w.buildLimits[filepath.Clean(dir)] = limit
			}
		}
	}
}

// WithBuildStretch is how many times its limit a backend build is waited for
// before it is stopped, instead of application.AfterLandingStretch. Less than one
// changes nothing.
func WithBuildStretch(times int) Option {
	return func(w *Worktrees) {
		if times >= 1 {
			w.buildStretch = times
		}
	}
}

// New returns a Worktrees that runs git as this host has it.
func New(opts ...Option) *Worktrees {
	w := &Worktrees{program: Program, remote: DefaultRemote, npm: Npm, npmBound: InstallBound, regenerateLimit: RegenerateLimit, raceWait: DefaultRaceWait, refreshLimit: GrindRefreshLimit,
		writersWait: writersWait,
		endProcess:  func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }}
	for _, opt := range opts {
		opt(w)
	}
	return w
}

// Remote reports the remote this adapter cuts branches from.
func (w *Worktrees) Remote() string { return w.remote }

// Available reports whether git is on PATH. Tests that need a real repository
// skip themselves when it is not.
func Available() bool {
	_, err := exec.LookPath(Program)
	return err == nil
}

// Fetch implements application.Worktrees. A fetch that failed on a passing
// fault, the network's or a lost race for a ref's lock, comes back as an
// application.TransientFault, for the caller to try again.
func (w *Worktrees) Fetch(ctx context.Context, rigDir string) error {
	_, err := w.git(ctx, rigDir, "fetch", w.remote)
	if err == nil {
		return nil
	}
	if why, passing := fetchFaultWhy(err); passing {
		return &application.TransientFault{Why: why, Err: err}
	}
	return err
}

// followRemoteMain moves the rig checkout's local main (or master) up to the
// remote's, when that is a fast-forward, as a story's worktree is cut. Only a
// fetch moves origin/main; a box never lands a story into its checkout, so its
// local main stayed where the clone left it and an acceptance line worded
// "against main" read a base weeks old (cloud3, lampas: 9217b3e7 of 2026-10-15
// against origin/main 42551197, mw-gq6.1183). It is done here and not in Fetch
// because the self-update and the grist level fetch, then advance the checkout
// themselves and build after it: a fetch that moved main would leave them
// nothing to advance. A local main that is ahead of the remote (a merge not yet
// pushed) or has diverged is left as it is, and so is a checkout with
// uncommitted files. The move is a convenience to whoever reads main by its
// short name, so a fault in it never fails the Add. A checkout the rig's
// after-landing run holds is not moved (mw-gq6.2168): a later Add, or a landing's
// own run, moves it.
func (w *Worktrees) followRemoteMain(ctx context.Context, rigDir string) {
	for _, branch := range []string{"main", "master"} {
		remote := "refs/remotes/" + w.remote + "/" + branch
		local := "refs/heads/" + branch
		theirs, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", remote+"^{commit}")
		if err != nil {
			continue
		}
		ours, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", local+"^{commit}")
		if err != nil || strings.TrimSpace(ours) == strings.TrimSpace(theirs) {
			continue
		}
		if _, err := w.git(ctx, rigDir, "merge-base", "--is-ancestor", local, remote); err != nil {
			continue
		}
		// A branch checked out in a worktree is moved there, with its files, if
		// that worktree is clean; any other is moved by its ref alone.
		where, _ := w.git(ctx, rigDir, "for-each-ref", "--format=%(worktreepath)", local)
		if dir := strings.TrimSpace(where); dir != "" {
			if dirty, err := w.git(ctx, dir, "status", "--porcelain"); err != nil || strings.TrimSpace(dirty) != "" {
				continue
			}
			w.mergeIdle(ctx, rigDir, dir, remote)
			continue
		}
		_, _ = w.git(ctx, rigDir, "update-ref", local, strings.TrimSpace(theirs), strings.TrimSpace(ours))
	}
}

// mergeIdle fast-forwards the worktree at dir onto remote while holding the
// rig's after-landing slot, and leaves it where it is when a run holds that slot
// or it cannot be taken. It is the infrastructure side of the one check before a
// rig's checkout is moved (application's holdCheckout).
func (w *Worktrees) mergeIdle(ctx context.Context, rigDir, dir, remote string) {
	holding, err := NewSlots(WithSlotSuffix(AfterLandingSlotSuffix)).TryTake(ctx, rigDir,
		"mw moving local main as a story's worktree is cut")
	if err != nil {
		return
	}
	defer func() { _ = holding.Release(ctx) }()
	_, _ = w.git(ctx, dir, "merge", "--ff-only", "--quiet", remote)
}

// RaceRetries is how many times a grind refresh tries again a fetch that lost
// a ref's lock, and DefaultRaceWait how long it waits before the first of them
// (mw-gq6.439).
const (
	RaceRetries     = 3
	DefaultRaceWait = time.Second
)

// lostRefLock are the words git says a fetch with when another git process in
// the same checkout, most often another fetch, moved or held a ref it was
// moving: "cannot lock ref 'refs/remotes/origin/main': is at X but expected
// Y", and on the line of the ref itself, "(unable to update local ref)". Two
// fetches in one rig checkout race so (mw-ev7oyy.14), and the one that lost
// passes when tried again a moment later.
var lostRefLock = []string{
	"cannot lock ref",
	"unable to update local ref",
}

// raceWhy reports whether git failed because it lost a ref's lock to another
// git process, and names it in a few words for a note.
func raceWhy(err error) (string, bool) {
	said := strings.ToLower(err.Error())
	for _, phrase := range lostRefLock {
		if strings.Contains(said, phrase) {
			return phrase, true
		}
	}
	return "", false
}

// fetchFaultWhy reports whether a fetch failed on a passing fault worth trying
// again: a lost race for a ref's lock, or a fault of the network or the remote.
func fetchFaultWhy(err error) (string, bool) {
	if why, raced := raceWhy(err); raced {
		return why, true
	}
	return transientWhy(err)
}

// Add implements application.Worktrees.
func (w *Worktrees) Add(ctx context.Context, rigDir, dir, branch, start string) error {
	switch {
	case dir == "":
		return fmt.Errorf("a worktree of %s needs a directory", rigDir)
	case branch == "":
		return fmt.Errorf("a worktree of %s needs a branch", rigDir)
	case start == "":
		return fmt.Errorf("the branch %s has nothing to be cut from", branch)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return fmt.Errorf("making the directory the worktree %s belongs in: %w", dir, err)
	}
	w.followRemoteMain(ctx, rigDir)
	if _, err := w.git(ctx, rigDir, "worktree", "add", "-b", branch, dir, start); err != nil {
		return err
	}
	return w.setUp(ctx, rigDir, dir, branch)
}

// SetupNote implements application.WorktreeSetup: what the last Add of dir did
// beyond cutting it, or nothing.
func (w *Worktrees) SetupNote(dir string) string {
	w.setupMu.Lock()
	defer w.setupMu.Unlock()
	return w.setupNotes[dir]
}

func (w *Worktrees) noteSetup(dir, note string) {
	w.setupMu.Lock()
	defer w.setupMu.Unlock()
	if w.setupNotes == nil {
		w.setupNotes = map[string]string{}
	}
	if note == "" {
		delete(w.setupNotes, dir)
		return
	}
	w.setupNotes[dir] = note
}

// setUp installs the packages of a node rig in a worktree just cut, so that a
// session finds node_modules where it starts (mw-gq6.1126). A rig with no
// package-lock.json is left alone. A rig whose own checkout holds a node_modules
// with binaries in its .bin (hasBinaries), installed as the worktree's
// package-lock.json names (unlikeCheckout, mw-f2wn7fq), has a copy of it, and of
// each workspace's own node_modules (mw-gq6.2333), made in the
// worktree (mw-gq6.1674) by copyRigModules, whose files are hard links to the
// checkout's, so that an npm ci in the worktree does not empty the checkout's
// one copy (mw-gq6.1914); the copy is kept out of git, whatever the rig's
// .gitignore says of node_modules; one whose checkout has none, none usable, or
// one unlike the lock is installed, and the note says why. A failed install
// takes the worktree and its branch away again and fails the Add with npm's own
// words, so the story is not started on a tree that lacks its packages.
func (w *Worktrees) setUp(ctx context.Context, rigDir, dir, branch string) error {
	w.noteSetup(dir, "")
	if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err == nil {
		return nil
	}
	why := "this host has no checkout of the rig with node_modules to link from"
	if hasBinaries(filepath.Join(rigDir, "node_modules")) {
		unlike := unlikeCheckout(filepath.Join(dir, "package-lock.json"), rigDir)
		if unlike == "" {
			made, err := copyRigModules(rigDir, dir)
			if err != nil {
				return w.setUpFailed(ctx, rigDir, dir, branch, fmt.Errorf("node_modules of %s could not be copied into the new worktree %s, so the story is not started: %w", rigDir, dir, err))
			}
			for _, name := range made {
				w.keepOutOfGit(ctx, dir, "/"+name)
			}
			return nil
		}
		why = "the checkout's node_modules is not what package-lock.json names: " + unlike
	}
	started := time.Now()
	out, err := w.npmCi(ctx, dir)
	if err != nil {
		said := strings.TrimSpace(out)
		if len(said) > 2000 {
			said = "..." + said[len(said)-2000:]
		}
		failure := fmt.Errorf("npm ci in the new worktree %s failed, so the story is not started: %w", dir, err)
		if said != "" {
			failure = fmt.Errorf("npm ci in the new worktree %s failed, so the story is not started: %w: %s", dir, err, said)
		}
		return w.setUpFailed(ctx, rigDir, dir, branch, failure)
	}
	w.keepInstalledOutOfGit(ctx, dir)
	w.noteSetup(dir, fmt.Sprintf("ran npm ci in the new worktree (%d s), as %s",
		int(time.Since(started).Round(time.Second)/time.Second), why))
	return nil
}

// keepInstalledOutOfGit keeps what npm ci made in dir out of git: the root's
// node_modules and each workspace's own.
func (w *Worktrees) keepInstalledOutOfGit(ctx context.Context, dir string) {
	for _, name := range append([]string{"node_modules"}, workspaceModules(filepath.Join(dir, "package-lock.json"))...) {
		w.keepOutOfGit(ctx, dir, "/"+name)
	}
}

// setUpFailed takes the worktree and its branch away and returns failure, with
// a note of it when they could not be taken away.
func (w *Worktrees) setUpFailed(ctx context.Context, rigDir, dir, branch string, failure error) error {
	if gone := w.Remove(ctx, rigDir, dir, branch); gone != nil {
		return fmt.Errorf("%w (and the worktree could not be taken away: %v)", failure, gone)
	}
	return failure
}

// keepOutOfGit adds pattern to the rig's info/exclude, so that git does not
// offer a link made in a worktree to a commit. A line that cannot be written
// leaves the link as it was.
func (w *Worktrees) keepOutOfGit(ctx context.Context, dir, pattern string) {
	said, err := w.git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return
	}
	path := strings.TrimSpace(said)
	if have, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(have), "\n") {
			if strings.TrimSpace(line) == pattern {
				return
			}
		}
		if len(have) > 0 && !strings.HasSuffix(string(have), "\n") {
			pattern = "\n" + pattern
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(pattern + "\n")
}

// HoldTree implements application.SuiteTreeHolds (hostlock.TreeHolds).
func (w *Worktrees) HoldTree(dir, run string) (func(), string, bool, error) {
	return hostlock.TreeHolds{}.HoldTree(dir, run)
}

var _ application.SuiteTreeHolds = (*Worktrees)(nil)

// AddDetached implements application.SuiteTrees: a worktree of the rig at dir,
// detached at commit, so that it has no branch of its own to leave behind.
func (w *Worktrees) AddDetached(ctx context.Context, rigDir, dir, commit string) error {
	switch {
	case dir == "":
		return fmt.Errorf("a worktree of %s needs a directory", rigDir)
	case commit == "":
		return fmt.Errorf("the worktree %s has no commit to be cut at", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return fmt.Errorf("making the directory the worktree %s belongs in: %w", dir, err)
	}
	_, err := w.git(ctx, rigDir, "worktree", "add", "--detach", dir, commit)
	return err
}

// Exists implements application.Worktrees.
func (w *Worktrees) Exists(ctx context.Context, rigDir, dir, branch string) (bool, error) {
	if dir != "" {
		if _, err := os.Stat(dir); err == nil {
			return true, nil
		} else if !os.IsNotExist(err) {
			return false, fmt.Errorf("checking whether %s is already there: %w", dir, err)
		}
	}
	if branch != "" {
		if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// Remove implements application.Worktrees: the worktree and its branch go, and
// what was never there is not complained about.
func (w *Worktrees) Remove(ctx context.Context, rigDir, dir, branch string) error {
	if dir != "" {
		if _, err := os.Stat(dir); err == nil {
			// Force, because a dispatch that failed may have left a file in it,
			// and a worktree nobody could start work in holds nothing worth
			// keeping.
			if err := w.takeAway(ctx, rigDir, dir, true); err != nil {
				return err
			}
		}
	}
	if _, err := w.git(ctx, rigDir, "worktree", "prune"); err != nil {
		return err
	}
	if branch == "" {
		return nil
	}
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil // no such branch: nothing to delete
	}
	_, err := w.git(ctx, rigDir, "branch", "-D", branch)
	return err
}

// RemoveWithoutForce implements application.Worktrees: the same as Remove,
// except that a worktree still holding uncommitted work is refused rather
// than thrown away, and so is its branch.
func (w *Worktrees) RemoveWithoutForce(ctx context.Context, rigDir, dir string) error {
	if dir != "" {
		if _, err := os.Stat(dir); err == nil {
			if err := w.takeAway(ctx, rigDir, dir, false); err != nil {
				return err
			}
		}
	}
	_, err := w.git(ctx, rigDir, "worktree", "prune")
	return err
}

// DeleteBranch implements application.Worktrees: a safe delete first, forcing
// only when that refuses it.
func (w *Worktrees) DeleteBranch(ctx context.Context, rigDir, branch string) error {
	if branch == "" {
		return nil
	}
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil // no such branch: nothing to delete
	}
	if _, err := w.git(ctx, rigDir, "branch", "-d", branch); err == nil {
		return nil
	}
	_, err := w.git(ctx, rigDir, "branch", "-D", branch)
	return err
}

// RenameBranch implements application.Worktrees: `git branch -m`, which
// refuses a name already taken and never overwrites it.
func (w *Worktrees) RenameBranch(ctx context.Context, rigDir, from, to string) error {
	_, err := w.git(ctx, rigDir, "branch", "-m", from, to)
	return err
}

// Worktrees satisfies the port an attempt continuing an earlier attempt's
// branch is rebased through (mw-1ljpo9.7).
var _ application.Rebases = (*Worktrees)(nil)

// Rebase implements application.Rebases: `git rebase onto` in dir. A rebase
// that stops on a conflict is aborted, leaving dir on the commit it was on, and
// reported as false, with a MergeConflict naming the files; one that fails with
// no file unmerged, one that never began (mw-gq6.2328), or one that cannot even
// be undone, is an ordinary error.
//
// A plain rebase drops every merge commit of the branch, and with it the
// conflict resolution the merge held (mw-gq6.1404). A branch holding a merge
// not yet in onto is therefore not rebased: the error names the merges, and dir
// is left as it was.
func (w *Worktrees) Rebase(ctx context.Context, dir, onto string) (bool, error) {
	if onto == "" {
		return false, fmt.Errorf("rebasing %s: onto what?", dir)
	}
	merges, err := w.git(ctx, dir, "log", "--merges", "--format=%h %s", onto+"..HEAD")
	if err != nil {
		return false, err
	}
	if merges = strings.TrimSpace(merges); merges != "" {
		return false, fmt.Errorf("the branch holds a merge commit a rebase onto %s would drop with its conflict resolution: %s", onto, strings.Join(strings.Split(merges, "\n"), "; "))
	}
	driver, err := gitcmd.WriteMergeDriver(w.mergeScript)
	if err != nil {
		return false, err
	}
	defer driver.Remove()
	if _, err := w.git(ctx, dir, append(driver.Config(), "rebase", onto)...); err != nil {
		conflicted, unread := w.unmergedPaths(ctx, dir)
		if _, abort := w.git(ctx, dir, "rebase", "--abort"); abort != nil {
			if w.rebasing(ctx, dir) {
				return false, fmt.Errorf("%w (and the half-made rebase in %s could not be undone: %v)", err, dir, abort)
			}
			// It never began: a file unmerged now was unmerged before it.
			conflicted = nil
		}
		if len(conflicted) > 0 {
			return false, &application.MergeConflict{Files: conflicted, Said: fmt.Sprintf("%v: %v", application.ErrMergeConflict, err)}
		}
		if unread != nil {
			return false, fmt.Errorf("the rebase could not be made, and the files left unmerged could not be read (%s): %w", oneLine(unread.Error()), err)
		}
		return false, fmt.Errorf("the rebase could not be made, with no file in conflict: %w", err)
	}
	return true, nil
}

// rebasing reports whether a rebase is in progress in dir: whether git's
// rebase-merge or rebase-apply folder is there. It asks even when ctx is done,
// as a rebase cut off part way is still half made.
func (w *Worktrees) rebasing(ctx context.Context, dir string) bool {
	for _, folder := range []string{"rebase-merge", "rebase-apply"} {
		said, err := w.git(context.WithoutCancel(ctx), dir, "rev-parse", "--path-format=absolute", "--git-path", folder)
		if err != nil {
			continue
		}
		if _, err := os.Stat(strings.TrimSpace(said)); err == nil {
			return true
		}
	}
	return false
}

// AddNote implements application.CommitNotes: `git notes --ref=<ref> add -f -m
// <note> <commit>` in the rig's checkout.
func (w *Worktrees) AddNote(ctx context.Context, rigDir, ref, commit, note string) error {
	_, err := w.git(ctx, rigDir, "notes", "--ref="+ref, "add", "-f", "-m", note, commit)
	return err
}

// Resolve implements application.RigHeads: the remote is fetched, then rev (an
// empty one is the head of the remote's default branch) is read as a commit.
func (w *Worktrees) Resolve(ctx context.Context, rigDir, rev string) (application.RigCommit, error) {
	if err := w.Fetch(ctx, rigDir); err != nil {
		return application.RigCommit{}, err
	}
	branch, err := w.defaultBranch(ctx, rigDir)
	if err != nil {
		return application.RigCommit{}, err
	}
	if rev == "" {
		rev = w.remote + "/" + branch
	}
	commit, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return application.RigCommit{}, err
	}
	commit = strings.TrimSpace(commit)
	subject, err := w.git(ctx, rigDir, "log", "-1", "--format=%s", commit)
	if err != nil {
		return application.RigCommit{}, err
	}
	return application.RigCommit{Branch: branch, Commit: commit, Subject: strings.TrimSpace(subject)}, nil
}

// CommitOf implements application.FactoryCommits: rev is read as a commit of
// the checkout at rigDir as it stands, with no fetch, and given in full with its
// subject and when it was committed.
func (w *Worktrees) CommitOf(ctx context.Context, rigDir, rev string) (application.RigCommit, error) {
	commit, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return application.RigCommit{}, fmt.Errorf("%s is not a commit in %s", rev, rigDir)
	}
	commit = strings.TrimSpace(commit)
	out, err := w.git(ctx, rigDir, "log", "-1", "--format=%cI%x00%s", commit)
	if err != nil {
		return application.RigCommit{}, err
	}
	when, subject, _ := strings.Cut(strings.TrimSpace(out), "\x00")
	at, err := time.Parse(time.RFC3339, when)
	if err != nil {
		return application.RigCommit{}, fmt.Errorf("reading when %s was committed: %w", commit, err)
	}
	return application.RigCommit{Commit: commit, Subject: subject, At: at}, nil
}

// defaultBranch is the branch the remote's HEAD names: the clone's own record
// of it, or, for a clone made before there was one, what the remote says.
func (w *Worktrees) defaultBranch(ctx context.Context, rigDir string) (string, error) {
	if out, err := w.git(ctx, rigDir, "symbolic-ref", "--short", "refs/remotes/"+w.remote+"/HEAD"); err == nil {
		if branch := strings.TrimPrefix(strings.TrimSpace(out), w.remote+"/"); branch != "" {
			return branch, nil
		}
	}
	out, err := w.git(ctx, rigDir, "ls-remote", "--symref", w.remote, "HEAD")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if ref, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			if branch, _, _ := strings.Cut(ref, "\t"); branch != "" {
				return branch, nil
			}
		}
	}
	return "", fmt.Errorf("%s has no default branch %s names", rigDir, w.remote)
}

// git runs one git command in a rig and returns its standard output. It never
// prompts: a dispatch may run from a hook with nobody at the keyboard, and a
// command waiting for a password would hang there unnoticed. See gitcmd for
// the process group and the low-speed limit it also gets.
func (w *Worktrees) git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitcmd.Command(ctx, w.program, dir, args...)

	var out, errs bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errs

	if err := cmd.Run(); err != nil {
		if said := strings.TrimSpace(errs.String() + "\n" + out.String()); said != "" {
			return "", fmt.Errorf("%s %s in %s: %w: %s", w.program, strings.Join(args, " "), dir, err, said)
		}
		return "", fmt.Errorf("%s %s in %s: %w", w.program, strings.Join(args, " "), dir, err)
	}
	return out.String(), nil
}

// Worktrees satisfies the port a running story's changed files are read
// through (mw-gq6.349).
var _ application.BranchChanges = (*Worktrees)(nil)

// ChangedFiles implements application.BranchChanges: `git diff --name-only`
// from the merge base of base and branch to branch, three dots. A branch the
// rig does not have, as for a story another host works, has changed nothing.
func (w *Worktrees) ChangedFiles(ctx context.Context, rigDir, base, branch string) ([]string, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil, nil
	}
	out, err := w.git(ctx, rigDir, "diff", "--name-only", "--no-renames", "-z", base+"..."+branch, "--")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, file := range strings.Split(out, "\x00") {
		if file != "" {
			files = append(files, file)
		}
	}
	return files, nil
}

var _ application.BranchFiles = (*Worktrees)(nil)

// ReadBranchFile implements application.BranchFiles: `git show
// <branch>:<path>`. A branch the rig does not have, or a file it lacks, is not
// found.
func (w *Worktrees) ReadBranchFile(ctx context.Context, rigDir, branch, file string) ([]byte, bool, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+":"+file); err != nil {
		return nil, false, nil
	}
	out, err := w.git(ctx, rigDir, "show", "refs/heads/"+branch+":"+file)
	if err != nil {
		return nil, false, err
	}
	return []byte(out), true, nil
}

// AddedFiles implements application.BranchChanges: the files `git diff
// --diff-filter=A` finds from the merge base of base and branch to branch, with
// the size of each blob, and for those at the repository root whether the blob
// begins as an ELF or Mach-O executable. A branch the rig does not have has
// added nothing.
func (w *Worktrees) AddedFiles(ctx context.Context, rigDir, base, branch string) ([]application.AddedFile, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil, nil
	}
	out, err := w.git(ctx, rigDir, "diff", "--raw", "--no-abbrev", "--diff-filter=A", "-z", base+"..."+branch, "--")
	if err != nil {
		return nil, err
	}
	// Each file is two NUL-ended fields: ":<mode> <mode> <sha> <sha> A", then the path.
	fields := strings.Split(out, "\x00")
	var added []application.AddedFile
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(fields[i])
		if len(meta) < 5 {
			return nil, fmt.Errorf("git diff --raw in %s: cannot read %q", rigDir, fields[i])
		}
		sha, path := meta[3], fields[i+1]
		sizeText, err := w.git(ctx, rigDir, "cat-file", "-s", sha)
		if err != nil {
			return nil, err
		}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeText), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("git cat-file -s %s in %s: %w", sha, rigDir, err)
		}
		file := application.AddedFile{Path: path, Size: size}
		if !strings.Contains(path, "/") {
			blob, err := w.git(ctx, rigDir, "cat-file", "blob", sha)
			if err != nil {
				return nil, err
			}
			file.Executable = isExecutableImage(blob)
		}
		added = append(added, file)
	}
	return added, nil
}

// DiffLines implements application.BranchChanges: the lines `git diff -U0` finds
// added or removed, from the merge base of base and branch to branch, in the
// files called name. A branch the rig does not have has changed no line.
func (w *Worktrees) DiffLines(ctx context.Context, rigDir, base, branch, name string) ([]application.DiffLine, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil, nil
	}
	out, err := w.git(ctx, rigDir, "diff", "-U0", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/",
		base+"..."+branch, "--", ":(glob)**/"+name)
	if err != nil {
		return nil, err
	}
	var lines []application.DiffLine
	var path string
	inHunk := false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHunk = false
		case !inHunk && strings.HasPrefix(line, "--- "):
			if old, ok := diffHeaderPath(line, "--- ", "a/"); ok {
				path = old
			}
		case !inHunk && strings.HasPrefix(line, "+++ "):
			if added, ok := diffHeaderPath(line, "+++ ", "b/"); ok {
				path = added
			}
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case inHunk && strings.HasPrefix(line, "+"):
			lines = append(lines, application.DiffLine{Path: path, Text: line[1:], Added: true})
		case inHunk && strings.HasPrefix(line, "-"):
			lines = append(lines, application.DiffLine{Path: path, Text: line[1:]})
		}
	}
	return lines, nil
}

// isExecutableImage reports whether content begins as an ELF or a Mach-O
// executable does.
func isExecutableImage(content string) bool {
	if len(content) < 4 {
		return false
	}
	switch content[:4] {
	case "\x7fELF", "\xfe\xed\xfa\xce", "\xfe\xed\xfa\xcf", "\xce\xfa\xed\xfe", "\xcf\xfa\xed\xfe":
		return true
	}
	return false
}

var _ application.CommitDiffs = (*Worktrees)(nil)

// CommitFiles implements application.CommitDiffs: `git diff-tree` of the commit
// against its parent, or against nothing for a root commit.
func (w *Worktrees) CommitFiles(ctx context.Context, rigDir, hash string) ([]string, error) {
	out, err := w.git(ctx, rigDir, "diff-tree", "--root", "-r", "--no-commit-id", "--name-only", "--no-renames", "-z", hash)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, file := range strings.Split(out, "\x00") {
		if file != "" {
			files = append(files, file)
		}
	}
	return files, nil
}

// ReadFileAt implements application.CommitDiffs: `git show <rev>:<path>`. A
// revision or a file the rig lacks is not found.
func (w *Worktrees) ReadFileAt(ctx context.Context, rigDir, rev, file string) ([]byte, bool, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", rev+":"+file); err != nil {
		return nil, false, nil
	}
	out, err := w.git(ctx, rigDir, "show", rev+":"+file)
	if err != nil {
		return nil, false, err
	}
	return []byte(out), true, nil
}
