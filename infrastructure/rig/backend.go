package rig

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd"
)

// BackendWorktreePrefix names the throwaway worktree a backend is built in,
// beside the rig's checkout, as application.LandingPrefix names a landing's.
const BackendWorktreePrefix = "mw-backend-"

// Worktrees satisfies the port a rig's backend is read and built through. That
// port offers git and a build command and nothing else: no install, no restart,
// no live path (application.BackendBuilds).
var _ application.BackendBuilds = (*Worktrees)(nil)

// Changed implements application.BackendBuilds: whether what branch has beyond
// base — the merge base to branch, three dots — touches anything under subdir,
// which may be followed, each on a line of its own, by git exclusions of what
// it matches (application.LandingTouches).
func (w *Worktrees) Changed(ctx context.Context, rigDir, base, branch, subdir string) (bool, error) {
	pathspecs, err := backendPathspecs(subdir)
	if err != nil {
		return false, err
	}
	out, err := w.git(ctx, rigDir, append([]string{"diff", "--name-only", base + "..." + branch, "--"}, pathspecs...)...)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// LandedChanged implements application.BackendBuilds. The branch's reflog says
// where its own commits begin: where it was last rebased onto, else where it was
// cut. Of the commits since, only those made on the branch itself are read
// (--first-parent --no-merges), so a target merged into it is not taken for the
// story's work. A branch cut from another story branch, a kept attempt's, does
// not say where that work began, and is an error.
func (w *Worktrees) LandedChanged(ctx context.Context, rigDir, branch, subdir string) (bool, error) {
	pathspecs, err := backendPathspecs(subdir)
	if err != nil {
		return false, err
	}
	// Newest first: the commit each entry left the branch at, and what did.
	said, err := w.git(ctx, rigDir, "reflog", "show", "--format=%H %gs", "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	entries := strings.Split(strings.TrimSpace(said), "\n")
	base := ""
	for _, entry := range entries {
		_, what, _ := strings.Cut(entry, " ")
		if _, onto, rebased := strings.Cut(what, " onto "); rebased && strings.HasPrefix(what, "rebase") {
			base = strings.TrimSpace(onto)
			break
		}
	}
	if base == "" {
		cut, what, _ := strings.Cut(entries[len(entries)-1], " ")
		from, created := strings.CutPrefix(what, "branch: Created from ")
		if !created || strings.Contains(from, application.StoryBranch("")) {
			return false, fmt.Errorf("where the commits of %s begin in %s is not known", branch, rigDir)
		}
		base = cut
	}
	out, err := w.git(ctx, rigDir, append([]string{"log", "--first-parent", "--no-merges", "--name-only", "--format=", base + "..refs/heads/" + branch, "--"}, pathspecs...)...)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// backendPathspecs splits subdir into the directory and the git exclusions that
// follow it, each on a line of its own, and refuses a directory outside the rig.
func backendPathspecs(subdir string) ([]string, error) {
	pathspecs := strings.Split(subdir, "\n")
	if !filepath.IsLocal(pathspecs[0]) {
		return nil, fmt.Errorf("the backend directory %q is not a directory inside the rig", subdir)
	}
	return pathspecs, nil
}

// Build implements application.BackendBuilds. The commit is fetched when this
// checkout does not have it yet (a landing made on the other host), cut into a
// detached worktree beside the rig, built there, and the worktree taken away
// again whatever the build did. The binary is written beside out and moved into
// place only once the command succeeded, so out is never half a binary.
func (w *Worktrees) Build(ctx context.Context, rigDir, commit, subdir, command, out string) error {
	switch {
	case commit == "" || out == "" || strings.TrimSpace(command) == "":
		return fmt.Errorf("building a backend needs a commit, a command and a place to leave it")
	case !filepath.IsLocal(subdir) && subdir != "":
		return fmt.Errorf("the backend directory %q is not a directory inside the rig", subdir)
	}
	if _, err := os.Stat(out); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return fmt.Errorf("making the directory %s is staged in: %w", filepath.Dir(out), err)
	}
	if _, err := w.git(ctx, rigDir, "cat-file", "-e", commit+"^{commit}"); err != nil {
		if err := w.Fetch(ctx, rigDir); err != nil {
			return fmt.Errorf("the commit %s is not in this checkout and fetching did not bring it: %w", commit, err)
		}
	}

	dir, err := os.MkdirTemp(filepath.Dir(filepath.Clean(rigDir)), BackendWorktreePrefix)
	if err != nil {
		return fmt.Errorf("making the directory the backend is built in: %w", err)
	}
	if err := os.Remove(dir); err != nil {
		return fmt.Errorf("making room for the build of %s: %w", rigDir, err)
	}
	if _, err := w.git(ctx, rigDir, "worktree", "add", "--detach", dir, commit); err != nil {
		return err
	}
	// Taken away even when the build outlived the context that asked for it.
	defer func() {
		// takeAway ends what the build left running in the directory first
		// (mw-gq6.876); the RemoveAll is for what git no longer knows.
		_ = w.takeAway(context.WithoutCancel(ctx), rigDir, dir, true)
		_ = os.RemoveAll(dir)
	}()

	partial := out + ".building"
	_ = os.Remove(partial)
	// The limit is where a build is called slow; it is stopped only at the limit
	// stretched, as an after-landing command is (mw-gq6.1268, mw-gq6.1291).
	limit, stopAt := w.buildStop(rigDir)
	limited, cancel := context.WithTimeout(ctx, stopAt)
	defer cancel()
	built := strings.ReplaceAll(command, application.BackendOutPlaceholder, shellWord(partial))
	output, err := runLine(limited, Shell, built, filepath.Join(dir, subdir), 0, nil)
	if err != nil {
		_ = os.Remove(partial)
		if limited.Err() != nil && ctx.Err() == nil {
			return fmt.Errorf("`%s` stopped after %s, still running: past its limit of %s: %s", command, stopAt, limit, application.RecentLines(output, 10))
		}
		return fmt.Errorf("`%s` failed: %w: %s", command, err, application.RecentLines(output, 10))
	}
	if err := os.Rename(partial, out); err != nil {
		_ = os.Remove(partial)
		return fmt.Errorf("`%s` left no binary to stage at %s: %w", command, out, err)
	}
	return nil
}

// buildStop is the limit of the backend build of the rig checked out at rigDir
// and where it is stopped: that limit times the stretch.
func (w *Worktrees) buildStop(rigDir string) (limit, stopAt time.Duration) {
	limit = application.AfterLandingLimit
	if named, ok := w.buildLimits[filepath.Clean(rigDir)]; ok {
		limit = named
	}
	stretch := application.AfterLandingStretch
	if w.buildStretch >= 1 {
		stretch = w.buildStretch
	}
	return limit, limit * time.Duration(stretch)
}

// shellWord is s as one word of a shell command line.
func shellWord(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ShipLimit bounds one copy of a staged binary to another host.
const ShipLimit = 5 * time.Minute

// BackendShip satisfies the port a staged binary is copied to another host
// through (application.BackendShip, mw-gq6.189). Reach is [hands_hosts]: how this
// host reaches each other host, an ssh prefix.
type BackendShip struct {
	Reach map[string]string
}

var _ application.BackendShip = BackendShip{}

// Ship implements application.BackendShip: src is streamed over the host's ssh
// prefix into a partial file beside dest, made executable and moved into place, so
// that dest is never half a binary. Nothing live is touched.
func (s BackendShip) Ship(ctx context.Context, host, src, dest string) error {
	prefix := strings.Fields(s.Reach[host])
	if len(prefix) == 0 {
		return fmt.Errorf("no [hands_hosts] entry for %s to copy the binary over", host)
	}
	file, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening the binary to copy: %w", err)
	}
	defer file.Close()

	partial := dest + ".partial"
	remote := fmt.Sprintf("mkdir -p %s && cat > %s && chmod 755 %s && mv -f %s %s",
		shellWord(filepath.Dir(dest)), shellWord(partial), shellWord(partial), shellWord(partial), shellWord(dest))
	ctx, cancel := context.WithTimeout(ctx, ShipLimit)
	defer cancel()
	cmd := boundcmd.Group(exec.CommandContext(ctx, prefix[0], append(prefix[1:], remote)...))
	cmd.Stdin = file
	out, err := cmd.CombinedOutput()
	if err = boundcmd.Ended(err); err != nil {
		return fmt.Errorf("%w: %s", err, application.RecentLines(string(out), 5))
	}
	return nil
}

// NewestChange implements application.BackendBuilds: after a fetch (a fetch that
// fails leaves the last one's view), the newest first-parent commit of the
// remote's default branch that touched subdir, which may be followed by git
// exclusions as Changed reads them.
func (w *Worktrees) NewestChange(ctx context.Context, rigDir, subdir string) (application.BackendCommit, error) {
	pathspecs, err := backendPathspecs(subdir)
	if err != nil {
		return application.BackendCommit{}, err
	}
	_ = w.Fetch(ctx, rigDir)
	branch, err := w.defaultBranch(ctx, rigDir)
	if err != nil {
		return application.BackendCommit{}, err
	}
	out, err := w.git(ctx, rigDir, append([]string{"log", "-1", "--first-parent", "--format=%H%x00%s", application.StartPoint(w.remote, branch), "--"}, pathspecs...)...)
	if err != nil {
		return application.BackendCommit{}, err
	}
	commit, subject, _ := strings.Cut(strings.TrimSpace(out), "\x00")
	return application.BackendCommit{Commit: commit, Subject: subject}, nil
}

// Staged implements application.BackendBuilds: a file <name>-<short> in stageDir
// whose short is the start of commit or of a commit of the remote's default
// branch that has commit among its ancestors.
func (w *Worktrees) Staged(ctx context.Context, rigDir, stageDir, name, commit string) (bool, error) {
	files, err := filepath.Glob(filepath.Join(stageDir, name+"-*"))
	if err != nil || len(files) == 0 {
		return false, err
	}
	covering := []string{commit}
	if branch, err := w.defaultBranch(ctx, rigDir); err == nil {
		out, err := w.git(ctx, rigDir, "rev-list", "--ancestry-path", commit+".."+application.StartPoint(w.remote, branch))
		if err != nil {
			return false, err
		}
		covering = append(covering, strings.Fields(out)...)
	}
	for _, file := range files {
		short := strings.TrimPrefix(filepath.Base(file), name+"-")
		if short == "" || strings.Contains(short, ".") {
			continue
		}
		for _, full := range covering {
			if strings.HasPrefix(full, short) {
				return true, nil
			}
		}
	}
	return false, nil
}
