package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
)

// LandingTrees is the real application.LandingTrees: it asks git whether a
// landing worktree is clean and holds no commit that is not on the rig's main,
// and /proc whether a process is running in it (mw-gq6.882).
type LandingTrees struct {
	// Program is the git command; empty reads "git".
	Program string
	// ProcDir is the directory the processes are read from; empty reads "/proc".
	ProcDir string
}

var _ application.LandingTrees = LandingTrees{}

// mainRefs are the branches whose commits are on the rig's main, the remote's
// copy first.
var mainRefs = []string{"refs/remotes/origin/main", "refs/heads/main", "refs/remotes/origin/master", "refs/heads/master"}

func (l LandingTrees) program() string {
	if l.Program != "" {
		return l.Program
	}
	return "git"
}

func (l LandingTrees) git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitcmd.Command(ctx, l.program(), dir, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Spare implements application.LandingTrees. A landing is spare when no process
// runs in it, it is clean, and every commit on its HEAD that is not on main is
// a merge that adds nothing of its own: the throwaway merge a close-out tests
// (mw-gq6.2150), whose parents have both landed, never gets to main itself.
// Clean leaves out an untracked link into the same path of the rig's own
// checkout, which a generator's run is lent and Remove takes away again.
func (l LandingTrees) Spare(ctx context.Context, dir string) (bool, string) {
	if pids := l.runningIn(dir); len(pids) > 0 {
		return false, "a process is running in it (pid " + strings.Join(pids, ", ") + ")"
	}
	if _, why := l.lentLinks(ctx, dir); why != "" {
		return false, why
	}
	if _, why := l.mergesOffMain(ctx, dir); why != "" {
		return false, why
	}
	return true, ""
}

// lentLinks judges what git status finds in the landing dir. The links it
// returns are the untracked symbolic links whose own target is the same
// relative path in the rig's own checkout, which hold nothing of anyone's; why
// is not empty when there is anything else.
func (l LandingTrees) lentLinks(ctx context.Context, dir string) (links []string, why string) {
	status, err := l.git(ctx, dir, "status", "--porcelain", "-z")
	if err != nil {
		return nil, "git cannot read it as a worktree: " + oneLineOf(status)
	}
	if status == "" {
		return nil, ""
	}
	const changed = "it has uncommitted changes"
	checkout, err := l.checkoutOf(ctx, dir)
	if err != nil {
		return nil, changed
	}
	for _, entry := range strings.Split(status, "\x00") {
		if entry == "" {
			continue
		}
		name, untracked := strings.CutPrefix(entry, "?? ")
		if !untracked {
			return nil, changed
		}
		link := filepath.Join(dir, filepath.FromSlash(name))
		// Readlink fails for anything that is not a link.
		target, err := os.Readlink(link)
		if err != nil || target != filepath.Join(checkout, filepath.FromSlash(name)) {
			return nil, changed
		}
		links = append(links, link)
	}
	return links, ""
}

// checkoutOf is the rig's own checkout: the worktree that holds the git common
// directory of the landing dir.
func (l LandingTrees) checkoutOf(ctx context.Context, dir string) (string, error) {
	common, err := l.git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("finding the rig of %s: %s", dir, oneLineOf(common))
	}
	return filepath.Dir(filepath.Clean(common)), nil
}

// mergesOffMain judges the commits on the landing's HEAD that are not on main.
// why is not empty unless each is a merge of two parents that adds nothing of
// its own; merges then says each, oldest first, with its parents, so that it
// can be made again. Both are empty when HEAD is on main.
func (l LandingTrees) mergesOffMain(ctx context.Context, dir string) (merges, why string) {
	const offMain = "its HEAD has commits not on main"
	head, err := l.git(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", "its HEAD cannot be read"
	}
	args := []string{"rev-list", "--parents", "--reverse", "--topo-order", head, "--not"}
	none := len(args)
	for _, ref := range mainRefs {
		if _, err := l.git(ctx, dir, "rev-parse", "--verify", "--quiet", ref); err == nil {
			args = append(args, ref)
		}
	}
	if len(args) == none {
		return "", offMain
	}
	off, err := l.git(ctx, dir, args...)
	if err != nil {
		return "", "git cannot say which of its commits are on main: " + oneLineOf(off)
	}
	var made []string
	for _, line := range strings.Split(off, "\n") {
		commit := strings.Fields(line)
		if len(commit) == 0 {
			continue
		}
		// A commit and two parents: git shows no remerge-diff of an octopus.
		if len(commit) != 3 {
			return "", offMain
		}
		added, err := l.git(ctx, dir, "show", "--remerge-diff", "--no-ext-diff", "--no-textconv", "--format=", commit[0])
		if err != nil {
			return "", "git cannot say what its merge " + commit[0] + " adds: " + oneLineOf(added)
		}
		if added != "" {
			return "", offMain + ": its merge " + commit[0] + " holds changes of its own"
		}
		made = append(made, fmt.Sprintf("merge %s of %s and %s", commit[0], commit[1], commit[2]))
	}
	return strings.Join(made, ", then "), ""
}

// Remove implements application.LandingTrees: it judges the landing again,
// takes away the links into the rig's own checkout, each by itself and never
// through it, and has git remove the worktree (no force, so git refuses one
// with changes) and then forget any stale record.
func (l LandingTrees) Remove(ctx context.Context, dir string) (string, error) {
	rig, err := l.checkoutOf(ctx, dir)
	if err != nil {
		return "", err
	}
	links, why := l.lentLinks(ctx, dir)
	merges := ""
	if why == "" {
		merges, why = l.mergesOffMain(ctx, dir)
	}
	if why != "" {
		return "", fmt.Errorf("%s is left in place: %s", dir, why)
	}
	for _, link := range links {
		if err := os.Remove(link); err != nil {
			return "", fmt.Errorf("taking the link %s away: %w", link, err)
		}
	}
	if out, err := l.git(ctx, rig, "worktree", "remove", dir); err != nil {
		return "", fmt.Errorf("git worktree remove %s: %s", dir, oneLineOf(out))
	}
	_, _ = l.git(ctx, rig, "worktree", "prune")
	return merges, nil
}

// runningIn lists the processes whose working directory is dir or under it: a
// landing's git, build or test runs there. A process that only has a file open
// there (a scan reading the tree) is not running in it.
func (l LandingTrees) runningIn(dir string) []string {
	root := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		root = resolved
	}
	proc := l.ProcDir
	if proc == "" {
		proc = "/proc"
	}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return nil
	}
	var pids []string
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		cwd, err := os.Readlink(filepath.Join(proc, e.Name(), "cwd"))
		if err != nil {
			continue
		}
		cwd = strings.TrimSuffix(cwd, " (deleted)")
		if cwd == root || strings.HasPrefix(cwd, strings.TrimSuffix(root, "/")+"/") {
			pids = append(pids, e.Name())
		}
	}
	return pids
}

func oneLineOf(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// RunningIn lists the processes whose working directory is dir or under it, as
// the pids /proc names them: the sweep of a host keeps a worktree one runs in.
func (l LandingTrees) RunningIn(dir string) []string { return l.runningIn(dir) }
