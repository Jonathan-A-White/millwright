package vault

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
	"github.com/Jonathan-A-White/millwright/infrastructure/netfault"
)

// Git is the command this adapter keeps the vault level with, and
// AttributesFile is where git is told how to merge a ledger.
const (
	Git            = "git"
	AttributesFile = application.LedgerAttributesFile
)

// marking is the comment written above the ledger mark when the vault has no
// .gitattributes yet, so that whoever reads it next knows why it is there.
const marking = "# Ledgers are appended to by both hosts and edited by neither,\n" +
	"# so two hosts' appends merge by keeping every line rather than conflicting.\n"

// metricsMarking is the same for the metric lines, which every host that lands
// a batch appends to (mw-gq6.1462).
const metricsMarking = "# The metric lines are appended to by every host that lands a batch:\n" +
	"# keep both sides' lines rather than conflicting.\n"

// The vault's files are kept level with the other host's by plain git: the
// other host's commits are pulled and this host's are replayed on top, then
// what this host has and the other one does not is pushed. Nothing is forced,
// nothing is committed on a seat's behalf, and a rebase that stops on a
// conflict is undone before the reason comes back.
var _ application.VaultFiles = (*Vault)(nil)

// MarkLedgers implements application.VaultFiles: it makes sure the vault's
// .gitattributes carries application.LedgerMark and application.MetricsMark, and reports whether it had to
// write it.
//
// The mark matters before a pull, not after: git reads it out of the working
// tree while it merges. This adapter only writes it; application.Sync commits it
// in the same step (commitWritten), so that the clone is not left with a tracked
// change its next sync refuses on (mw-gq6.530).
func (v *Vault) MarkLedgers(_ context.Context) (bool, error) {
	path := filepath.Join(v.dir, AttributesFile)
	attributes, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("reading %s: %w", path, err)
	}
	var missing []string
	if !marked(string(attributes), application.LedgerPattern) {
		missing = append(missing, marking+application.LedgerMark)
	}
	if !marked(string(attributes), application.MetricsFile) {
		missing = append(missing, metricsMarking+application.MetricsMark)
	}
	if len(missing) == 0 {
		return false, nil
	}

	var write strings.Builder
	if len(attributes) > 0 {
		write.Write(attributes)
		if !bytes.HasSuffix(attributes, []byte("\n")) {
			write.WriteString("\n")
		}
		write.WriteString("\n")
	}
	write.WriteString(strings.Join(missing, "\n\n") + "\n")

	if err := os.WriteFile(path, []byte(write.String()), 0o644); err != nil {
		return false, fmt.Errorf("writing %s: %w", path, err)
	}
	return true, nil
}

var _ application.VaultUnignorer = (*Vault)(nil)

// UnignoreMetrics implements application.VaultUnignorer: it takes the line that
// hides metrics/ out of the vault's .gitignore, with the comment right above it,
// and reports whether it had to. A vault made before mw-gq6.1462 carries it, and
// git then treats metrics/factory.jsonl as expendable and overwrites it with the
// tracked one a pull brings. A vault with no .gitignore, or none of the line, is
// left alone.
func (v *Vault) UnignoreMetrics(_ context.Context) (bool, error) {
	path := filepath.Join(v.dir, application.VaultIgnoreFile)
	ignore, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("reading %s: %w", path, err)
	}
	lines := strings.Split(string(ignore), "\n")
	kept := make([]string, 0, len(lines))
	dropped := false
	for _, line := range lines {
		if !hidesMetrics(line) {
			kept = append(kept, line)
			continue
		}
		dropped = true
		if n := len(kept); n > 0 && strings.HasPrefix(kept[n-1], metricsIgnoreComment) {
			kept = kept[:n-1]
		}
	}
	if !dropped {
		return false, nil
	}
	if err := os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o644); err != nil {
		return false, fmt.Errorf("writing %s: %w", path, err)
	}
	return true, nil
}

// metricsIgnoreComment starts the comment the template once put above the line.
const metricsIgnoreComment = "# The key metrics"

// hidesMetrics reports whether a .gitignore line hides the whole metrics
// directory, however it is spelled.
func hidesMetrics(line string) bool {
	switch strings.TrimSpace(line) {
	case "/metrics/", "/metrics", "metrics/", "metrics":
		return true
	}
	return false
}

// marked reports whether a .gitattributes already merges the files of pattern
// by keeping every line. Comments and the order of the attributes after the
// pattern are none of this adapter's business: what matters is that the
// pattern carries merge=union.
func marked(attributes, pattern string) bool {
	for _, line := range strings.Split(attributes, "\n") {
		if comment := strings.Index(line, "#"); comment >= 0 {
			line = line[:comment]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != pattern {
			continue
		}
		for _, attribute := range fields[1:] {
			if attribute == application.MergeUnion {
				return true
			}
		}
	}
	return false
}

// Uncommitted implements application.VaultFiles. Only tracked files are
// listed: a run directory or a draft nobody has added is in nobody's way, but a
// changed ledger stops a rebase dead.
func (v *Vault) Uncommitted(ctx context.Context) ([]string, error) {
	out, err := v.git(ctx, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return nil, err
	}

	return changedPaths(out), nil
}

var _ application.VaultDamageReader = (*Vault)(nil)
var _ application.VaultQuickDamageReader = (*Vault)(nil)

// Damage implements application.VaultDamageReader: it tells a repository that is
// broken from one that merely holds edits (mw-gq6.1167). It asks three things,
// since it is asked of a vault that is already refusing: whether
// HEAD's tree can be read (a corrupt pack leaves it unreadable, and then every
// tracked file reads as a staged addition), whether the rest of the object
// store is whole (git fsck, for a pack corrupt elsewhere than HEAD's tree,
// mw-gq6.1182), and whether a rebase stopped and was never ended (rebase-merge
// or rebase-apply in the git dir).
//
// The fsck takes minutes on a big vault, and a commit made while it runs leaves
// it naming an object written after it looked: a fault it names is believed
// only when it stands (fsckFault), and a sync asks it only of a refusal that
// stands (mw-gq6.2081).
func (v *Vault) Damage(ctx context.Context) (application.VaultDamage, error) {
	var damage application.VaultDamage
	if _, err := v.git(ctx, "cat-file", "-p", "HEAD^{tree}"); err != nil {
		if ctx.Err() != nil {
			return damage, err
		}
		damage.Corrupt = oneLineOf(err.Error())
	} else if _, err := v.git(ctx, "fsck", "--no-dangling", "--no-progress"); err != nil {
		if ctx.Err() != nil {
			return damage, err
		}
		fault, err := v.fsckFault(ctx, err)
		if err != nil {
			return damage, err
		}
		damage.Corrupt = fault
	}
	return v.withTheRebase(ctx, damage)
}

// QuickDamage implements application.VaultQuickDamageReader: whether HEAD's
// tree can be read and whether a rebase stopped, which is all a refusal asks on
// its first sight. It never runs git fsck.
func (v *Vault) QuickDamage(ctx context.Context) (application.VaultDamage, error) {
	var damage application.VaultDamage
	if _, err := v.git(ctx, "cat-file", "-p", "HEAD^{tree}"); err != nil {
		if ctx.Err() != nil {
			return damage, err
		}
		damage.Corrupt = oneLineOf(err.Error())
	}
	return v.withTheRebase(ctx, damage)
}

// withTheRebase adds to damage whether a rebase stopped. A git dir that cannot
// be read is a fault of its own when nothing else was found.
func (v *Vault) withTheRebase(ctx context.Context, damage application.VaultDamage) (application.VaultDamage, error) {
	rebasing, err := v.StoppedRebase(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return damage, err
		}
		if damage.Corrupt == "" {
			damage.Corrupt = oneLineOf(err.Error())
		}
		return damage, nil
	}
	damage.Rebasing = rebasing
	return damage, nil
}

var (
	fsckMissing    = regexp.MustCompile(`missing (?:blob|tree|commit|tag) ([0-9a-f]{40,64})`)
	fsckBrokenLink = regexp.MustCompile(`broken link from|^\s+to\s+(?:blob|tree|commit|tag) ([0-9a-f]{40,64})`)
)

// fsckFault is the fault a failed git fsck stands for: the last line of what it
// said, as before, unless every line it said names an object it could not find,
// and each of those is there when asked again. A commit made while the check
// ran writes its trees and blobs after the check looked, so the check names
// them missing in a vault that is sound; one that is still missing is a fault
// (mw-gq6.2081). Anything else the check said stands as it is.
func (v *Vault) fsckFault(ctx context.Context, failed error) (string, error) {
	said := failed.Error()
	var named []string
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			continue
		}
		if m := fsckMissing.FindStringSubmatch(line); m != nil {
			named = append(named, m[1])
			continue
		}
		if m := fsckBrokenLink.FindStringSubmatch(line); m != nil {
			if m[1] != "" {
				named = append(named, m[1])
			}
			continue
		}
		return oneLineOf(said), nil
	}
	if len(named) == 0 {
		return oneLineOf(said), nil
	}
	for _, sha := range named {
		if _, err := v.git(ctx, "cat-file", "-e", sha); err != nil {
			if ctx.Err() != nil {
				return "", err
			}
			return oneLineOf(said), nil
		}
	}
	return "", nil
}

var _ application.VaultRebaseReader = (*Vault)(nil)

// StoppedRebase implements application.VaultRebaseReader: whether a rebase (or
// an am) stopped in the vault and was never ended, read from the git directory
// alone, so that a sync can ask it on every run (mw-gq6.1206).
func (v *Vault) StoppedRebase(ctx context.Context) (bool, error) {
	gitDir, err := v.git(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	for _, stopped := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(strings.TrimSpace(gitDir), stopped)); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// oneLineOf is the last non-empty line of what git said, which is where it puts
// the reason; the lines before it are the command and the directory.
func oneLineOf(said string) string {
	lines := strings.Split(strings.TrimSpace(said), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// changedPaths reads the paths out of git status --porcelain.
func changedPaths(out string) []string {
	var changed []string
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		// Porcelain v1: two status characters, a space, then the path, and for
		// a rename "old -> new". The new name is the one to commit.
		path := strings.TrimSpace(line[3:])
		if _, to, renamed := strings.Cut(path, " -> "); renamed {
			path = to
		}
		changed = append(changed, strings.Trim(path, `"`))
	}
	return changed
}

// Commit implements application.VaultFiles: it records exactly the paths it is
// given, and nothing else the vault holds.
//
// A git that meets another git's index.lock (a batch landing at the same
// moment) waits for it to go, up to a minute, before it fails (mw-gq6.554).
//
// Three git commands, in this order: `status --porcelain --untracked-files=all
// -- <paths>` to see which of them there is anything to commit in, `add --
// <those>` so that a file git has never seen is committable, and `commit -m
// <message> -- <those>`. The pathspec on the commit is what makes this safe in
// a vault two hosts and several seats write to: a commit with a pathspec takes
// the working tree's version of those paths and nothing else, whatever else is
// changed or even staged. Nothing is added with -A, nothing is committed with
// -a, and a path nobody touched is not committed at all. When the Vault has an
// author (WithAuthor) the commit alone carries it, as -c user.name and -c
// user.email.
//
// Nothing is committed onto a detached HEAD: a rebase that stopped with
// nothing left to do is finished first, so that the commit lands on the
// branch, and any other detached HEAD is refused by name (onABranch,
// mw-gq6.1447).
func (v *Vault) Commit(ctx context.Context, message string, paths []string) ([]string, error) {
	if strings.TrimSpace(message) == "" {
		return nil, fmt.Errorf("committing in %s: a commit needs a message", v.dir)
	}
	for _, path := range paths {
		if err := insideTheVault(path); err != nil {
			return nil, fmt.Errorf("committing in %s: %w", v.dir, err)
		}
	}
	if len(paths) == 0 {
		return nil, nil
	}

	out, err := v.git(ctx, append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	changed := changedPaths(out)
	if len(changed) == 0 {
		return nil, nil
	}

	// A pull's rebase holds the checkout while HEAD is on no branch: the commit
	// waits for it to end, and is not made onto a HEAD that a rebase which
	// stopped left detached (mw-gq6.1447).
	release, err := v.holdCheckout(ctx)
	if err != nil {
		return nil, fmt.Errorf("committing in %s: %w", v.dir, err)
	}
	defer release()
	if err := v.onABranch(ctx); err != nil {
		return nil, fmt.Errorf("committing in %s: %w", v.dir, err)
	}

	if _, err := v.gitWaitingForLock(ctx, append([]string{"add", "--"}, changed...)...); err != nil {
		return nil, err
	}
	commit := append([]string{"commit", "-m", message, "--"}, changed...)
	if v.author != "" {
		commit = append([]string{"-c", "user.name=" + v.author, "-c", "user.email=" + v.author}, commit...)
	}
	if _, err := v.gitWaitingForLock(ctx, commit...); err != nil {
		return nil, err
	}
	return changed, nil
}

// insideTheVault refuses a path that names something the vault does not hold.
// Every path a commit is given comes from a seat name and a rig name, and both
// come from a bead or a config file rather than from this package.
func insideTheVault(path string) error {
	switch {
	case strings.TrimSpace(path) == "":
		return fmt.Errorf("a path to commit cannot be empty")
	case filepath.IsAbs(path), strings.HasPrefix(path, "/"):
		return fmt.Errorf("%q is not a path in the vault: it is absolute", path)
	case strings.HasPrefix(path, "-"):
		return fmt.Errorf("%q is not a path in the vault: it reads as an option", path)
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return fmt.Errorf("%q is not a path in the vault: it reaches outside it", path)
		}
	}
	return nil
}

// Pull implements application.VaultFiles: a fetch and a rebase onto what it
// fetched (what git pull --rebase does, without its race with a commit that
// lands while it fetches), and the count of the other host's commits that came
// in. A vault holding a merge commit ahead of upstream is merged with upstream
// instead of rebased, for a rebase would drop the merge's own content
// (mw-gq6.1444). A rebase or merge that stops on a conflict is aborted, so that the vault is left
// exactly as it was found and a person can look at it without first undoing a
// half-finished merge.
//
// The rebase is not cut off when ctx ends, and a rebase found stopped (an
// earlier pull's, killed with its mw) is ended before this one begins: see
// settleStopped (mw-gq6.1447).
//
// Every pull defines mw's trim-safe merge driver, for the files the vault's
// .gitattributes names merge=trimsafe (its rig memories): a prune synced while
// the other host appended keeps the prune and the appended line (mw-gq6.499).
func (v *Vault) Pull(ctx context.Context) (int, error) {
	// A rebase an earlier pull left stopped is ended first: with HEAD on no
	// branch there is no upstream to read, let alone to rebase onto.
	if err := v.endStoppedRebase(ctx); err != nil {
		return 0, err
	}
	before, err := v.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return 0, err
	}
	if _, err := v.upstream(ctx); err != nil {
		return 0, err
	}
	driver, err := gitcmd.WriteMergeDriver(v.mergeScript)
	if err != nil {
		return 0, err
	}
	defer driver.Remove()

	// The ledger mark is committed before the pull (mw-gq6.530), so a commit this
	// host made earlier is replayed onto a tree that may not carry it yet: the
	// mark is also given to git as its global attributes, which a mark in the
	// tree's own .gitattributes overrides.
	attributes, err := os.CreateTemp("", "mw-ledger-attributes-*")
	if err != nil {
		return 0, fmt.Errorf("writing the ledger mark for the pull: %w", err)
	}
	defer os.Remove(attributes.Name())
	_, err = attributes.WriteString(application.LedgerMark + "\n")
	if closed := attributes.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return 0, fmt.Errorf("writing the ledger mark for the pull: %w", err)
	}
	config := append(driver.Config(), "-c", "core.attributesFile="+attributes.Name())
	// undone is what the last try's rebase or merge was left as when it failed.
	undone := nothingStopped
	pull := func() error {
		// A fetch, then a rebase onto what it fetched, rather than `git pull
		// --rebase`: a pull that finds HEAD moved while it fetched (a Clerk's
		// `mw memory` committing in the same moment) takes the fetch to have updated
		// the current branch, fast-forwards, and dies with "Not possible to
		// fast-forward" when the local commit diverges (mw-gq6.713). The rebase
		// reads HEAD when it starts, so a commit that landed meanwhile is replayed.
		//
		// A plain rebase drops every merge commit ahead of upstream, and the
		// conflict resolution the merge held with it, and --rebase-merges
		// re-makes the merge from its parents, losing that resolution too
		// (mw-gq6.1444). A vault holding such a merge takes upstream in by a
		// merge, which keeps every commit and the merge's own content.
		//
		// Only the fetch ends with ctx. The rebase or merge, and the undoing of
		// one that failed, run to their end under a bound of their own: git
		// killed after the rebase's checkout leaves its state in the git
		// directory and HEAD on no branch, and an undo on the ended ctx never
		// ran (mw-gq6.1447). They hold the checkout, so that a sibling's commit
		// waits for HEAD to be back on its branch.
		if _, err := v.git(ctx, "fetch"); err != nil {
			return err
		}
		release, err := v.holdCheckout(ctx)
		if err != nil {
			return err
		}
		defer release()
		if ctx.Err() != nil {
			// mw was told to stop while it fetched or waited: nothing is begun.
			return fmt.Errorf("pulling in %s: stopped before the rebase: %w", v.dir, ctx.Err())
		}
		whole, cancel := context.WithTimeout(context.WithoutCancel(ctx), rebaseBound)
		defer cancel()
		// What a try before this one could not undo (the index was locked).
		undone = nothingStopped
		if _, err = v.settleStopped(whole, true); err != nil {
			return err
		}
		merges, err := v.git(whole, "log", "--merges", "--format=%h", "@{upstream}..HEAD")
		if err != nil {
			return err
		}
		verb := "rebase"
		if strings.TrimSpace(merges) != "" {
			verb = "merge"
			_, err = v.git(whole, append(append([]string(nil), config...), "merge", "--no-edit", "@{upstream}")...)
		} else {
			_, err = v.git(whole, append(append([]string(nil), config...), "rebase", "@{upstream}")...)
		}
		if err == nil {
			return nil
		}
		// The undoing has a bound of its own: the rebase may have spent its.
		undoing, cancelUndoing := context.WithTimeout(context.WithoutCancel(ctx), rebaseBound)
		defer cancelUndoing()
		err = v.namingTheDriver(undoing, err)
		if verb == "merge" {
			if _, aborted := v.gitWaitingForLock(undoing, "merge", "--abort"); aborted == nil {
				undone = mergeUndone
			}
			return err
		}
		var settling error
		if undone, settling = v.settleStopped(undoing, true); settling != nil {
			return fmt.Errorf("%w (and %v)", err, settling)
		}
		if undone == rebaseFinished {
			// The rebase had nothing of this host's to replay and stopped after
			// its checkout, on a file a sibling mw command had just written or
			// committed. Ending it leaves the vault pulled and the sibling's
			// work where it was; undoing it would have reset that away.
			return nil
		}
		return err
	}

	err = pull()
	if err != nil && closeOutIsWriting(err) {
		// mw next's close-out writes a run's files into this checkout and
		// commits them a moment later; a pull that lands between the two finds
		// them untracked, in the way of the same files from the other host.
		// Nothing was changed, and the commit is moments behind: wait, and try
		// once more.
		if waited := v.waitForCloseOut(ctx); waited != nil {
			return 0, waited
		}
		err = pull()
	} else if err != nil && lockHeld(err) {
		// Another git in this clone holds the index for a moment (a commit in the
		// same instant): wait, and try once more before the unit fails.
		if waited := v.pause(ctx, busyWait, "the other git in the vault to let go"); waited != nil {
			return 0, waited
		}
		err = pull() // which first undoes what the try before could not
	}
	if err != nil {
		if siblingIsWriting(err) {
			// A sibling mw command on this host wrote tracked vault files and has
			// not committed them yet. Nothing was changed: the sync, which holds
			// the wait and the retry, is told which refusal this is.
			err = fmt.Errorf("%w: %w", application.ErrVaultBeingWritten, err)
		}
		switch undone {
		case rebaseUndone:
			return 0, fmt.Errorf("%w (the rebase was undone: the vault is as it was)", err)
		case mergeUndone:
			return 0, fmt.Errorf("%w (the merge was undone: the vault is as it was)", err)
		}
		return 0, err
	}
	return v.commitsBetween(ctx, strings.TrimSpace(before), "@{upstream}")
}

// rebaseBound is how long a pull's rebase or merge, and the undoing of one,
// may take: they are this clone's own work on files it holds, and are not cut
// off when mw is told to stop.
const rebaseBound = 2 * time.Minute

// What became of a rebase or merge that stopped in the vault.
type stoppedEnd int

const (
	nothingStopped     stoppedEnd = iota // no rebase's state was there
	rebaseFinished                       // it had nothing left to do: its branch was moved to HEAD, and HEAD put back on it
	rebaseStateRemoved                   // HEAD was on its branch already: only the state was left, and was removed
	rebaseUndone                         // git rebase --abort: the branch is where it was before the rebase
	rebaseLeft                           // it is still stopped: only a person can say which way it goes
	mergeUndone                          // git merge --abort
)

// stoppedRebase is a rebase whose state is in the git directory and which no
// mw on this host is running (the caller holds the checkout).
type stoppedRebase struct {
	// state is rebase-merge, or rebase-apply for a rebase or an am mw never starts.
	state string
	// attached says HEAD is on a branch: the rebase stopped before it left the
	// branch or after it came back to it.
	attached bool
	// headName is the branch it rebases (refs/heads/main), origHead where that
	// branch was when it began, onto the commit it rebases onto.
	headName, origHead, onto string
	// nothingToReplay says every command it had was a noop (the branch was
	// only behind) and no file is in conflict: all that is left of it is to
	// move the branch to HEAD.
	nothingToReplay bool
	// left is how many commands it has not run.
	left int
}

// readStopped reads the rebase stopped in the vault, nil when there is none.
func (v *Vault) readStopped(ctx context.Context) (*stoppedRebase, error) {
	gitDir, err := v.gitDir(ctx)
	if err != nil {
		return nil, err
	}
	stopped := &stoppedRebase{}
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gitDir, state)); err == nil {
			stopped.state = state
			break
		}
	}
	if stopped.state == "" {
		return nil, nil
	}
	_, detached := v.git(ctx, "symbolic-ref", "-q", "HEAD")
	if detached != nil && ctx.Err() != nil {
		return nil, detached
	}
	stopped.attached = detached == nil
	if stopped.state != "rebase-merge" {
		return stopped, nil
	}
	line := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(gitDir, stopped.state, name))
		return strings.TrimSpace(string(data))
	}
	stopped.headName, stopped.origHead, stopped.onto = line("head-name"), line("orig-head"), line("onto")
	todo, done := rebaseCommands(line("git-rebase-todo")), rebaseCommands(line("done"))
	stopped.left = len(todo)
	onlyNoops := len(todo)+len(done) > 0
	for _, command := range append(todo, done...) {
		if command != "noop" {
			onlyNoops = false
		}
	}
	if !onlyNoops || !strings.HasPrefix(stopped.headName, "refs/heads/") || stopped.origHead == "" {
		return stopped, nil
	}
	unmerged, err := v.git(ctx, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, err
	}
	stopped.nothingToReplay = strings.TrimSpace(unmerged) == ""
	return stopped, nil
}

// rebaseCommands is the commands of a rebase's todo or done file, each by its
// first word: pick, noop and the rest. Comments and blank lines are not commands.
func rebaseCommands(file string) []string {
	var commands []string
	for _, line := range strings.Split(file, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		commands = append(commands, fields[0])
	}
	return commands
}

// settleStopped ends a rebase that stopped in the vault and was never ended,
// by the way that loses nothing; the caller holds the checkout, so no pull of
// mw's is in the middle of it.
//
//   - HEAD is on its branch: only the state is left, and git rebase --quit
//     removes it. No commit and no file is touched.
//   - HEAD is detached and the rebase had nothing to replay (its commands were
//     noop, as when the branch was only behind): it is finished by the three
//     steps git's own sequencer ends with (the branch moved from where it was
//     to HEAD, HEAD put back on the branch, the state removed), so a commit a
//     sibling made on the detached HEAD comes with it. Not by git rebase
//     --continue: that refuses when a tracked file is changed, which is how
//     the vault is when a commit is about to be made.
//   - Anything else (it stopped among this host's commits, or on a conflict):
//     git rebase --abort when mayAbort, which puts the branch back where it
//     was with every commit this host made, and resets the working tree. A
//     commit, whose files are written and not yet committed, does not abort:
//     the rebase is left, and rebaseLeft says so.
func (v *Vault) settleStopped(ctx context.Context, mayAbort bool) (stoppedEnd, error) {
	stopped, err := v.readStopped(ctx)
	if err != nil || stopped == nil {
		return nothingStopped, err
	}
	switch {
	case stopped.attached:
		if _, err := v.git(ctx, "rebase", "--quit"); err != nil {
			return rebaseLeft, err
		}
		return rebaseStateRemoved, nil
	case stopped.nothingToReplay:
		if _, err := v.git(ctx, "update-ref", "-m", "rebase (finish): "+stopped.headName+" onto "+stopped.onto,
			stopped.headName, "HEAD", stopped.origHead); err != nil {
			return rebaseLeft, err
		}
		if _, err := v.git(ctx, "symbolic-ref", "-m", "rebase (finish): returning to "+stopped.headName,
			"HEAD", stopped.headName); err != nil {
			return rebaseLeft, err
		}
		if _, err := v.git(ctx, "rebase", "--quit"); err != nil {
			return rebaseLeft, err
		}
		return rebaseFinished, nil
	case mayAbort:
		// Another git in the clone may hold the index for a moment (a commit
		// made by hand, a status): the abort waits for it rather than leave
		// the rebase stopped.
		if _, err := v.gitWaitingForLock(ctx, "rebase", "--abort"); err != nil {
			return rebaseLeft, nil
		}
		return rebaseUndone, nil
	}
	return rebaseLeft, nil
}

// endStoppedRebase is settleStopped for a pull about to begin: it takes the
// checkout, ends what an earlier pull left stopped, and gives the checkout back.
func (v *Vault) endStoppedRebase(ctx context.Context) error {
	if stopped, err := v.StoppedRebase(ctx); err != nil || !stopped {
		return err
	}
	release, err := v.holdCheckout(ctx)
	if err != nil {
		return err
	}
	defer release()
	whole, cancel := context.WithTimeout(context.WithoutCancel(ctx), rebaseBound)
	defer cancel()
	_, err = v.settleStopped(whole, true)
	return err
}

// onABranch refuses a commit when HEAD is on no branch: the commit would be
// reachable from nothing and its push would fail ("HEAD does not point to a
// branch"). A stopped rebase that can be ended without touching a file is
// ended first; one that cannot is named. The caller holds the checkout.
func (v *Vault) onABranch(ctx context.Context) error {
	end, err := v.settleStopped(ctx, false)
	if err != nil {
		return fmt.Errorf("a rebase stopped in the vault and could not be finished (%w): nothing was committed", err)
	}
	if _, detached := v.git(ctx, "symbolic-ref", "-q", "HEAD"); detached == nil {
		return nil
	} else if ctx.Err() != nil {
		return detached
	}
	if end != rebaseLeft {
		return fmt.Errorf("HEAD is detached, on no branch, and no rebase is stopped there: nothing was committed " +
			"(check the vault's branch out again, then commit the files)")
	}
	stopped, err := v.readStopped(ctx)
	if err != nil || stopped == nil {
		return fmt.Errorf("HEAD is detached, on no branch, by a rebase that stopped: nothing was committed")
	}
	return fmt.Errorf("HEAD is detached, on no branch, by a rebase that stopped (.git/%s, onto %.9s, %d of its commands left): "+
		"nothing was committed (finish it with git rebase --continue or undo it with git rebase --abort, then commit the files)",
		stopped.state, stopped.onto, stopped.left)
}

// checkoutLock is the file in the git directory whose lock (flock) says an mw
// on this host is moving the checkout's HEAD: a pull in its rebase or merge, or
// a commit. The kernel drops the lock when its holder ends, however it ends,
// so a rebase's state found while nobody holds it is a rebase that stopped.
const checkoutLock = "mw-checkout.flock"

// checkoutWait is how long a pull or a commit waits for the checkout: as long
// as the rebase that may hold it is given.
const checkoutWait = rebaseBound

// gitDir is the clone's git directory.
func (v *Vault) gitDir(ctx context.Context) (string, error) {
	out, err := v.git(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// holdCheckout takes the checkout's lock, waiting for the mw that holds it,
// and returns what gives it back.
func (v *Vault) holdCheckout(ctx context.Context) (func(), error) {
	gitDir, err := v.gitDir(ctx)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(gitDir, checkoutLock)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	poll := v.lockPoll
	if poll <= 0 {
		poll = lockPoll
	}
	deadline := time.Now().Add(checkoutWait)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
				_ = file.Close()
			}, nil
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			_ = file.Close()
			return nil, fmt.Errorf("locking %s: %w", path, err)
		}
		if !time.Now().Add(poll).Before(deadline) {
			_ = file.Close()
			return nil, fmt.Errorf("waited %s for another mw's pull or commit in %s to end (%s is held)", checkoutWait, v.dir, path)
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = file.Close()
			return nil, fmt.Errorf("waiting for another mw's pull or commit in %s to end: %w", v.dir, ctx.Err())
		case <-timer.C:
		}
	}
}

// namingTheDriver is a stopped pull's err, saying so when a file it stopped in
// is one mw's trim-safe driver merges: the driver could not settle it, and
// nothing settles it by union instead.
func (v *Vault) namingTheDriver(ctx context.Context, err error) error {
	said, listed := v.git(ctx, "diff", "--name-only", "--diff-filter=U", "-z")
	if listed != nil {
		return err
	}
	var driven []string
	value := ""
	for _, file := range strings.Split(said, "\x00") {
		if file == "" {
			continue
		}
		attr, checked := v.git(ctx, "check-attr", "merge", "--", file)
		if checked != nil {
			continue
		}
		if _, merge, _ := strings.Cut(strings.TrimSpace(attr), ": merge: "); gitcmd.IsTrimMerge(merge) {
			driven, value = append(driven, file), merge
		}
	}
	if len(driven) == 0 {
		return err
	}
	return fmt.Errorf("%w (%s merged by mw's trim-safe driver, merge=%s, which could not settle it; union would bring back every line a trim took out)",
		err, strings.Join(driven, ", "), value)
}

// busyWait is how long a pull waits for another git's index.lock to go before
// its one retry.
const busyWait = 3 * time.Second

// closeOutWait is how long a pull waits for a close-out's commit before its one
// retry.
const closeOutWait = 3 * time.Second

// untrackedInTheWay is the words git refuses a pull in when files in the working
// tree that it does not track are the same paths as files coming in.
const untrackedInTheWay = "untracked working tree files would be overwritten"

// closeOutIsWriting reports whether git refused a pull for no more than files
// in the way that a close-out is about to commit. Every other refusal is not it.
func closeOutIsWriting(err error) bool {
	return strings.Contains(err.Error(), untrackedInTheWay)
}

// siblingIsWriting reports whether git refused a pull's rebase because tracked
// files in the working tree hold changes nobody has committed ("cannot pull
// with rebase" or "cannot rebase: You have unstaged changes", "Your index
// contains uncommitted changes", each ending "Please commit or stash them"). The vault is read clean
// before a sync pulls, so these are a sibling mw command's write whose commit is
// moments behind (mw-gq6.706).
func siblingIsWriting(err error) bool {
	said := err.Error()
	return (strings.Contains(said, "cannot pull with rebase") || strings.Contains(said, "cannot rebase")) &&
		strings.Contains(said, "Please commit or stash them")
}

func (v *Vault) waitForCloseOut(ctx context.Context) error {
	return v.pause(ctx, closeOutWait, "the close-out to commit")
}

// pause waits d for what, with the injected wait when there is one.
func (v *Vault) pause(ctx context.Context, d time.Duration, what string) error {
	if v.wait != nil {
		return v.wait(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("waiting %s for %s: %w", d, what, ctx.Err())
	case <-timer.C:
		return nil
	}
}

// Push implements application.VaultFiles. A clone with nothing to push does not
// reach the remote at all, so a sync with nothing to do costs one fetch and no
// network write.
//
// A push the remote refuses because it holds commits this clone lacks (the other
// host, or a landing, committed the ledger since the last pull) is not left at
// git's hint: the clone is rebased onto the remote, as Pull does, and the push is
// tried again, up to pushRebases times. A rebase that cannot finish is undone,
// and the error says both the refusal and why the rebase did not help
// (mw-gq6.583). A clone whose branch tracks nothing gets
// application.ErrVaultNoUpstream.
func (v *Vault) Push(ctx context.Context) (int, error) {
	outgoing, err := v.commitsBetween(ctx, "@{upstream}", "HEAD")
	if err != nil {
		if tracksNothing(err) {
			return 0, fmt.Errorf("%w, so there is nothing to push to: %w", application.ErrVaultNoUpstream, err)
		}
		return 0, err
	}
	if outgoing == 0 {
		return 0, nil
	}
	var first error
	rebased, locked := 0, 0
	for attempts := 1; ; attempts++ {
		_, err := v.git(ctx, "push")
		if err == nil {
			return outgoing, nil
		}
		if attempts == 1 {
			first = err
		}
		lock := pushLockRefused(err)
		spent := rebased >= pushRebases
		if lock {
			spent = locked >= len(pushLockBackoffs)
		}
		if spent || !pushRefused(err) {
			if attempts > 1 {
				err = fmt.Errorf("%w (the first push was refused too, and tried again after a pull: %v)", err, first)
			}
			if lock {
				err = &application.VaultPushRaced{Attempts: attempts, Err: err}
			}
			return 0, err
		}
		if lock {
			// Another pusher landed in the same moment: it is gone in a few
			// seconds, so the pull and the next push wait for it.
			if waitErr := v.pause(ctx, pushLockBackoffs[locked], "the remote's lock on the ref to clear"); waitErr != nil {
				return 0, fmt.Errorf("%w (and %v)", err, waitErr)
			}
			locked++
		} else {
			rebased++
		}
		if _, pulled := v.Pull(ctx); pulled != nil {
			return 0, fmt.Errorf("%w (and rebasing onto what the remote holds did not work: %w)", err, pulled)
		}
		if outgoing, err = v.commitsBetween(ctx, "@{upstream}", "HEAD"); err != nil {
			return 0, err
		}
		if outgoing == 0 {
			return 0, nil
		}
	}
}

// pushLockBackoffs are the waits before each retry of a push the remote could
// not lock the ref for, so up to len retries: a lock is held for as long as the
// other push takes to land, which a pull alone does not outwait (mw-gq6.689).
var pushLockBackoffs = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}

// pushRebases is how many times a push refused as a non-fast-forward is rebased
// and tried again: the remote may move once more while the rebase runs.
const pushRebases = 3

// tracksNothing reports whether git failed to count the commits ahead of the
// upstream because the branch has none: it says "unknown revision" or "no
// upstream configured" of @{upstream}, by its version.
func tracksNothing(err error) bool {
	said := err.Error()
	return strings.Contains(said, "@{upstream}") &&
		(strings.Contains(said, "unknown revision") || strings.Contains(said, "no upstream"))
}

// pushRefused reports whether git refused a push because the remote has moved
// on (rejected as a non-fast-forward, or "fetch first", or the remote could not
// lock the ref because another push landed in the same moment): the refusals a
// rebase cures. A refused key, a name that does not resolve and the rest are not it.
func pushRefused(err error) bool {
	said := err.Error()
	return pushLockRefused(err) || strings.Contains(said, "[rejected]") &&
		(strings.Contains(said, "fetch first") || strings.Contains(said, "non-fast-forward"))
}

// pushLockRefused reports whether the remote refused a push because another push
// to the same ref landed in the same moment: GitHub's "[remote rejected] ...
// cannot lock ref 'refs/heads/main': is at X but expected Y". A pull and a push
// again after a short wait cure it (mw-gq6.636, mw-gq6.689).
func pushLockRefused(err error) bool {
	said := err.Error()
	return strings.Contains(said, "[remote rejected]") && strings.Contains(said, "cannot lock ref")
}

// Head implements application.VaultFiles: the commit this clone has checked
// out right now.
func (v *Vault) Head(ctx context.Context) (string, error) {
	out, err := v.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Branch implements application.VaultFiles: the name of the branch this clone
// has checked out.
func (v *Vault) Branch(ctx context.Context) (string, error) {
	out, err := v.git(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// HeadSubject implements application.VaultFiles: the first line of the message
// of the commit this clone has checked out.
func (v *Vault) HeadSubject(ctx context.Context) (string, error) {
	out, err := v.git(ctx, "log", "-1", "--format=%s", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// SignOfLifeCommit is what a host's newest commit in the vault is called in the
// quiet alarm's line.
const SignOfLifeCommit = "vault commit"

// LastSign implements application.HostSigns: the newest commit in this clone
// authored as mw@<host>, which is what a host's close-out, send-back and mail
// leave behind in the vault. A host with none is the zero sign.
func (v *Vault) LastSign(ctx context.Context, host string) (application.HostSign, error) {
	if strings.TrimSpace(host) == "" {
		return application.HostSign{}, nil
	}
	// The author line reads "mw@<host> <mw@<host>>": the angle brackets make
	// the match whole, so that mw@cloud does not answer for mw@cloud2.
	out, err := v.git(ctx, "log", "-1", "--fixed-strings", "--author=<mw@"+host+">", "--format=%cI")
	if err != nil {
		return application.HostSign{}, err
	}
	said := strings.TrimSpace(out)
	if said == "" {
		return application.HostSign{}, nil
	}
	at, err := time.Parse(time.RFC3339, said)
	if err != nil {
		return application.HostSign{}, fmt.Errorf("reading when mw@%s last committed in %s: %w", host, v.dir, err)
	}
	return application.HostSign{At: at, What: SignOfLifeCommit}, nil
}

// upstream is the branch this clone tracks, and the reason there is none: a
// vault whose branch tracks nothing has no other host to be level with.
func (v *Vault) upstream(ctx context.Context) (string, error) {
	out, err := v.git(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return "", fmt.Errorf("the vault's branch tracks no remote branch, so there is nothing to sync with: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// commitsBetween counts the commits reachable from to and not from from.
func (v *Vault) commitsBetween(ctx context.Context, from, to string) (int, error) {
	out, err := v.git(ctx, "rev-list", "--count", from+".."+to)
	if err != nil {
		return 0, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("counting the commits in %s..%s: %w", from, to, err)
	}
	return count, nil
}

// Defaults for how long a commit waits for another git's index.lock to go, and
// how often it looks.
const (
	lockBound = time.Minute
	lockPoll  = 250 * time.Millisecond
)

// lockHeld reports whether git refused for another git process holding the
// index: a lock that will be gone in moments, not a fault.
func lockHeld(err error) bool {
	said := err.Error()
	return strings.Contains(said, ".lock': File exists") || strings.Contains(said, "Another git process seems to be running")
}

// gitWaitingForLock is git, run again while it is refused for an index.lock,
// until the lock goes, the bound passes or ctx ends. The last refusal is the
// error. Any other failure comes back at once.
func (v *Vault) gitWaitingForLock(ctx context.Context, args ...string) (string, error) {
	bound, poll := v.lockBound, v.lockPoll
	if bound <= 0 {
		bound = lockBound
	}
	if poll <= 0 {
		poll = lockPoll
	}
	deadline := time.Now().Add(bound)
	for {
		out, err := v.git(ctx, args...)
		if err == nil || !lockHeld(err) || !time.Now().Add(poll).Before(deadline) {
			return out, err
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", err
		case <-timer.C:
		}
	}
}

// git runs one git command in the vault and returns its standard output. It
// never prompts: a sync may run on a timer with nobody at the keyboard, and a
// command waiting for a password would hang there until someone noticed. Nor
// does it hang on a stalled connection: a fetch or push transferring under
// lowSpeedLimit bytes/sec for lowSpeedTime seconds is git's own failure to
// report, not a wait for mw to hold.
//
// It runs in a process group of its own, so that a context that ends — mw
// told to stop by a signal, or a dispatch tick giving up — takes the whole
// group with it, rather than leaving a fetch running behind mw's back for the
// next sync to trip over.
func (v *Vault) git(ctx context.Context, args ...string) (string, error) {
	cmd := gitcmd.Command(ctx, Git, v.dir, args...)

	var out, errs bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errs

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			// The context ended, not git: this is mw stopping, not git failing.
			return "", fmt.Errorf("%s %s in %s: stopped: %w", Git, strings.Join(args, " "), v.dir, ctx.Err())
		}
		said := strings.TrimSpace(errs.String() + "\n" + out.String())
		if said == "" {
			return "", fmt.Errorf("%s %s in %s: %w", Git, strings.Join(args, " "), v.dir, err)
		}
		failed := fmt.Errorf("%s %s in %s: %w: %s", Git, strings.Join(args, " "), v.dir, err, said)
		if line, unresolved := netfault.NameNotResolved(said); unresolved {
			return "", &application.NameNotResolved{Said: line, Err: failed}
		}
		if line, remote, gone := netfault.Unreachable(said); gone {
			return "", &application.RemoteUnreachable{Remote: remote, Said: line, Err: failed}
		}
		return "", failed
	}
	return out.String(), nil
}
