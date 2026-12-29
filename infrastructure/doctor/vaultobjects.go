package doctor

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
)

var _ application.DoctorCheck = (*VaultObjects)(nil)

// VaultObjectsName is what the check is called: in the log, and on the command
// line as `mw doctor vault-objects`.
const VaultObjectsName = "vault-objects"

// The vault-objects check's damper: a cure that mends leaves nothing to find,
// so another soon after is one that refused or failed. The cap gives a network
// that is not up yet after a power cut half an hour.
const (
	VaultObjectsDamperWait = 5 * time.Minute
	VaultObjectsDamperCap  = 6
)

// vaultFsync is what core.fsync is set to where the vault has none of its own:
// objects and packs reach the disk before git goes on. git's own default leaves
// loose objects out, so a power cut soon after a pull can leave them empty
// (mw-gq6.2192).
const vaultFsync = "committed"

// vaultHavesTried is how many of the commits the reflogs name are looked at for
// one that is whole, newest first, before origin is asked for everything.
const vaultHavesTried = 6

// VaultObjects is the check over the vault clone's own git objects
// (mw-gq6.2192). It is faulty when an object file is empty, which stops every
// git call that reads it and so every sync and dispatch on the host, or when
// core.fsync is not set in the clone.
//
// Its cure sets core.fsync, and mends empty objects only when that loses
// nothing. It judges that first, changing nothing: origin's commits are fetched
// into a scratch repository beside the vault, and the vault is left alone when
// it holds a commit origin does not have, when that cannot be told, when a
// change is staged that origin never had, or when a file on disk differs from
// both its staged copy and origin's and is not empty. Otherwise the empty
// objects and files are moved into <vault>.empty-objects-<time>, never
// deleted, the good objects are linked in from the scratch repository, and the
// branch is brought to origin's.
type VaultObjects struct {
	// Dir is the vault's directory.
	Dir string
	// Program is the program run for git. Empty reads "git".
	Program string
	// Now is the clock the aside directory is named by; nil is time.Now.
	Now func() time.Time

	// backs is the way back of what the last Cure did, read by WayBack.
	backs []string
}

// NewVaultObjects is the check over the vault at dir.
func NewVaultObjects(dir string) *VaultObjects { return &VaultObjects{Dir: dir} }

// Name implements application.DoctorCheck.
func (v *VaultObjects) Name() string { return VaultObjectsName }

// Probe implements application.DoctorCheck. It reads the clone only.
func (v *VaultObjects) Probe(ctx context.Context) (application.Verdict, string) {
	if !v.isClone() {
		return application.DoctorOK, "n/a: the vault is not a git clone here"
	}
	empty, err := v.emptyObjects()
	if err != nil {
		return application.DoctorCannotTell, "reading the vault's git objects: " + err.Error()
	}
	set, err := v.fsyncSet(ctx)
	if err != nil {
		return application.DoctorCannotTell, "reading the vault's git config: " + err.Error()
	}
	var faults []string
	if len(empty) > 0 {
		faults = append(faults, fmt.Sprintf("%d empty git object file(s) in %s, so git there fails and no sync or dispatch runs: %s",
			len(empty), v.Dir, shortList(empty)))
	}
	if !set {
		faults = append(faults, "core.fsync is not set in the vault clone, so a power cut can empty what it last pulled")
	}
	if len(faults) == 0 {
		return application.DoctorOK, ""
	}
	return application.DoctorFaulty, strings.Join(faults, "; ")
}

// Cure implements application.DoctorCheck.
func (v *VaultObjects) Cure(ctx context.Context) error {
	v.backs = nil
	empty, err := v.emptyObjects()
	if err != nil {
		return fmt.Errorf("reading the vault's git objects: %w", err)
	}
	if len(empty) > 0 {
		if err := v.mend(ctx, empty); err != nil {
			return err
		}
	}
	set, err := v.fsyncSet(ctx)
	if err != nil {
		return fmt.Errorf("reading the vault's git config: %w", err)
	}
	if set {
		return nil
	}
	if _, err := v.git(ctx, "config", "core.fsync", vaultFsync); err != nil {
		return fmt.Errorf("setting core.fsync in the vault clone: %w", err)
	}
	v.backs = append(v.backs, fmt.Sprintf("git -C %s config --unset core.fsync", v.Dir))
	return nil
}

// Damper implements application.DoctorCheck.
func (v *VaultObjects) Damper() (time.Duration, int) {
	return VaultObjectsDamperWait, VaultObjectsDamperCap
}

// WayBack implements application.DoctorCheck.
func (v *VaultObjects) WayBack() string {
	if len(v.backs) == 0 {
		return fmt.Sprintf("nothing changed yet: an empty object is moved to %s.empty-objects-<time>, and core.fsync is undone with git -C %s config --unset core.fsync", v.Dir, v.Dir)
	}
	return strings.Join(v.backs, "; ")
}

// vaultMend is what the judging of a broken vault found out and the mending
// uses.
type vaultMend struct {
	// scratch is the scratch repository holding origin's commits.
	scratch string
	// branch is the vault's branch, and tip origin's commit for it.
	branch, tip string
	// was is the commit the vault's branch named before the cure.
	was string
	// emptyFiles are the files empty on disk that are not empty at origin.
	emptyFiles []string
}

// mend judges whether the vault can be mended with nothing lost and, only then,
// mends it. The scratch repository is taken away either way.
func (v *VaultObjects) mend(ctx context.Context, empty []string) error {
	m := vaultMend{scratch: v.Dir + ".objects-scratch"}
	if err := os.RemoveAll(m.scratch); err != nil {
		return v.refuse("it cannot be told whether anything would be lost: %v", err)
	}
	defer os.RemoveAll(m.scratch)
	if err := v.judge(ctx, &m); err != nil {
		return err
	}
	return v.apply(ctx, m, empty)
}

// refuse is the error of a cure that changes nothing: why, and the step.
func (v *VaultObjects) refuse(why string, args ...any) error {
	return fmt.Errorf("nothing was changed: "+why+"; step: mend %s by hand, as docs/boost-bootstrap.md says under \"A vault with empty git objects\"",
		append(args, v.Dir)...)
}

// judge fills m, and returns a refusal when mending would lose something or
// that cannot be told. It writes only in m.scratch.
func (v *VaultObjects) judge(ctx context.Context, m *vaultMend) error {
	cannot := func(what string, err error) error {
		return v.refuse("it cannot be told whether anything would be lost: %s: %s", what, oneLineOf(err.Error()))
	}
	gitDir := filepath.Join(v.Dir, ".git")
	for _, mark := range []string{"index.lock", "rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD"} {
		if _, err := os.Lstat(filepath.Join(gitDir, mark)); err == nil {
			return v.refuse("it cannot be told whether anything would be lost: .git/%s is there, a git command stopped part way or still running", mark)
		}
	}
	ref, err := v.git(ctx, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return cannot("the vault is on no branch", err)
	}
	var onBranch bool
	m.branch, onBranch = strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/")
	if !onBranch {
		return v.refuse("it cannot be told whether anything would be lost: HEAD names %s, no branch", strings.TrimSpace(ref))
	}
	tips, err := localTips(gitDir)
	if err != nil {
		return cannot("reading the vault's refs", err)
	}
	m.was = tips["refs/heads/"+m.branch]
	if m.was == "" {
		return v.refuse("it cannot be told whether anything would be lost: the branch %s names no commit", m.branch)
	}

	if err := v.fetchScratch(ctx, *m); err != nil {
		return cannot("origin's commits could not be read", err)
	}
	tip, err := v.in(ctx, m.scratch, "rev-parse", "--verify", "-q", "refs/remotes/origin/"+m.branch)
	if err != nil {
		return cannot("origin has no branch "+m.branch, err)
	}
	m.tip = strings.TrimSpace(tip)

	names := make([]string, 0, len(tips))
	for name := range tips {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		holders, err := v.in(ctx, m.scratch, "for-each-ref", "--contains", tips[name], "refs/remotes/origin")
		if err != nil || strings.TrimSpace(holders) == "" {
			return v.refuse("%s holds commit %s, which origin does not have", name, short(tips[name]))
		}
	}
	return v.judgeFiles(ctx, m)
}

// judgeFiles holds every path the index or origin's branch names to what
// mending would do to it: a file or a staged copy that is nowhere in origin's
// history, and is not merely empty, is a refusal.
func (v *VaultObjects) judgeFiles(ctx context.Context, m *vaultMend) error {
	cannot := func(what string, err error) error {
		return v.refuse("it cannot be told whether anything would be lost: %s: %s", what, oneLineOf(err.Error()))
	}
	listed, err := v.git(ctx, "ls-files", "-z", "--stage")
	if err != nil {
		return cannot("reading the vault's index", err)
	}
	staged := map[string]string{}
	for _, entry := range strings.Split(listed, "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			continue
		}
		if fields[2] != "0" {
			return v.refuse("%s is unmerged in the index", path)
		}
		if fields[0] != "160000" {
			staged[path] = fields[1]
		}
	}
	atOrigin, err := v.tree(ctx, m.scratch, m.tip)
	if err != nil {
		return cannot("reading origin's tree", err)
	}
	atWas, err := v.tree(ctx, m.scratch, m.was)
	if err != nil {
		return cannot("reading the tree of "+short(m.was), err)
	}

	paths := map[string]bool{}
	for path := range staged {
		paths[path] = true
	}
	for path := range atOrigin {
		paths[path] = true
	}
	sorted := make([]string, 0, len(paths))
	for path := range paths {
		sorted = append(sorted, path)
	}
	sort.Strings(sorted)

	for _, path := range sorted {
		index, origin := staged[path], atOrigin[path]
		if index != "" && index != atWas[path] && index != origin {
			found, err := v.in(ctx, m.scratch, "log", "-1", "--format=%H", "--remotes=origin", "--find-object="+index)
			if err != nil || strings.TrimSpace(found) == "" {
				return v.refuse("%s has a change staged and not committed, which origin never had", path)
			}
		}
		full := filepath.Join(v.Dir, filepath.FromSlash(path))
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return cannot("reading "+path, err)
		}
		if info.IsDir() {
			return v.refuse("%s is a directory where a file is tracked", path)
		}
		size := len(index)
		if size == 0 {
			size = len(origin)
		}
		onDisk, empty, err := blobOf(full, info, size)
		if err != nil {
			return cannot("reading "+path, err)
		}
		switch {
		case onDisk == origin:
		case empty:
			m.emptyFiles = append(m.emptyFiles, path)
		case onDisk != index:
			return v.refuse("%s differs from both its staged copy and origin's, and is not empty", path)
		}
	}
	return nil
}

// fetchScratch makes the scratch repository and brings origin's commits into
// it. It holds hard links to the vault's whole objects and asks origin only for
// what follows a commit that is whole, or for everything when none is.
func (v *VaultObjects) fetchScratch(ctx context.Context, m vaultMend) error {
	if _, err := v.run(ctx, "", "init", "--bare", "-q", m.scratch); err != nil {
		return err
	}
	// The vault's own config goes with it: its origin, and whatever that origin
	// is reached through.
	config, err := os.ReadFile(filepath.Join(v.Dir, ".git", "config"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(m.scratch, "config"), config, 0o600); err != nil {
		return err
	}
	for _, set := range [][]string{{"core.bare", "true"}, {"core.fsync", "all"}, {"core.logallrefupdates", "false"}} {
		if _, err := v.in(ctx, m.scratch, "config", set[0], set[1]); err != nil {
			return err
		}
	}
	url, err := v.git(ctx, "config", "--get", "remote.origin.url")
	if err != nil {
		return fmt.Errorf("the vault has no origin: %w", err)
	}
	// A path relative to the vault is one the scratch repository reads from
	// somewhere else.
	if path := strings.TrimSpace(url); !strings.Contains(path, ":") && !filepath.IsAbs(path) {
		if _, err := v.in(ctx, m.scratch, "config", "remote.origin.url", filepath.Join(v.Dir, path)); err != nil {
			return err
		}
	}
	if err := linkObjects(filepath.Join(v.Dir, ".git", "objects"), filepath.Join(m.scratch, "objects")); err != nil {
		return err
	}
	for _, have := range reflogCommits(filepath.Join(v.Dir, ".git"), m.branch) {
		if !v.whole(ctx, m.scratch, have) {
			continue
		}
		if _, err := v.in(ctx, m.scratch, "update-ref", "refs/heads/mw-have", have); err != nil {
			return err
		}
		break
	}
	// With no commit of its own to start from, git asks for everything.
	if _, err := v.in(ctx, m.scratch, "fetch", "-q", "--no-tags", "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		return err
	}
	if !v.whole(ctx, m.scratch, "refs/remotes/origin/"+m.branch) {
		return fmt.Errorf("origin's %s was fetched and is not whole", m.branch)
	}
	return nil
}

// whole says every object the commit reaches is there.
func (v *VaultObjects) whole(ctx context.Context, dir, commit string) bool {
	out, err := v.in(ctx, dir, "rev-list", "--objects", "--missing=print", commit)
	return err == nil && !strings.HasPrefix(out, "?") && !strings.Contains(out, "\n?")
}

// apply mends the vault: the empty objects and files moved aside, the scratch
// repository's objects linked in, the branch brought to origin's.
func (v *VaultObjects) apply(ctx context.Context, m vaultMend, empty []string) (err error) {
	now := time.Now //mw:realclock the default of the injected Now, used where none is set
	if v.Now != nil {
		now = v.Now
	}
	aside := v.Dir + ".empty-objects-" + now().UTC().Format("20060102T150405.000000000Z")
	objects := filepath.Join(v.Dir, ".git", "objects")
	v.backs = append(v.backs, fmt.Sprintf("nothing was deleted: the empty objects and files are in %s, and %s was at %s, a commit origin has",
		aside, m.branch, m.was))

	// A cure that stops part way puts back each empty object that got no good
	// copy, so the next run still finds the vault faulty.
	defer func() {
		if err == nil {
			return
		}
		for _, rel := range empty {
			target := filepath.Join(objects, rel)
			if _, statErr := os.Lstat(target); errors.Is(statErr, fs.ErrNotExist) {
				_ = os.Rename(filepath.Join(aside, "objects", rel), target)
			}
		}
		err = fmt.Errorf("the vault is part mended, and what was moved is in %s: %w", aside, err)
	}()
	for _, rel := range empty {
		if err := moveAside(filepath.Join(objects, rel), filepath.Join(aside, "objects", rel)); err != nil {
			return fmt.Errorf("moving an empty object aside: %w", err)
		}
	}
	for _, path := range m.emptyFiles {
		rel := filepath.FromSlash(path)
		if err := moveAside(filepath.Join(v.Dir, rel), filepath.Join(aside, "files", rel)); err != nil {
			return fmt.Errorf("moving an empty file aside: %w", err)
		}
	}
	if err := linkObjects(filepath.Join(m.scratch, "objects"), objects); err != nil {
		return fmt.Errorf("bringing origin's objects into the vault: %w", err)
	}

	refs, err := v.in(ctx, m.scratch, "for-each-ref", "--format=%(objectname) %(refname)", "refs/remotes/origin")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(refs), "\n") {
		id, name, ok := strings.Cut(line, " ")
		if !ok || name == "refs/remotes/origin/HEAD" {
			continue
		}
		if _, err := v.git(ctx, "update-ref", name, id); err != nil {
			return fmt.Errorf("setting %s: %w", name, err)
		}
	}
	if _, err := v.git(ctx, "reset", "-q", "--hard", m.tip); err != nil {
		return fmt.Errorf("bringing %s to origin's: %w", m.branch, err)
	}
	if _, err := v.git(ctx, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return fmt.Errorf("the vault is still broken after the cure: %w", err)
	}
	if !v.whole(ctx, filepath.Join(v.Dir, ".git"), "HEAD") {
		return fmt.Errorf("the vault is still broken after the cure: HEAD is not whole")
	}
	return nil
}

// isClone says the vault holds a git directory of its own.
func (v *VaultObjects) isClone() bool {
	info, err := os.Stat(filepath.Join(v.Dir, ".git", "objects"))
	return err == nil && info.IsDir()
}

// fsyncSet says the clone's own config sets core.fsync, to anything: a value a
// host chose is left as it is.
func (v *VaultObjects) fsyncSet(ctx context.Context) (bool, error) {
	_, err := v.git(ctx, "config", "--local", "--get", "core.fsync")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

var (
	looseObject = regexp.MustCompile(`^[0-9a-f]{2}/(?:[0-9a-f]{38}|[0-9a-f]{62})$`)
	packFile    = regexp.MustCompile(`^pack/pack-[0-9a-f]+\.(?:pack|idx)$`)
)

// emptyObjects is the object files that are empty, as paths within the object
// store, and with an empty pack or index the other files of the same pack,
// which git cannot read without it. A file git is still writing has a name of
// neither shape.
func (v *VaultObjects) emptyObjects() ([]string, error) {
	objects := filepath.Join(v.Dir, ".git", "objects")
	var empty []string
	err := filepath.WalkDir(objects, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(objects, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !looseObject.MatchString(name) && !packFile.MatchString(name) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Size() > 0 {
			return nil
		}
		if !packFile.MatchString(name) {
			empty = append(empty, rel)
			return nil
		}
		same, err := filepath.Glob(strings.TrimSuffix(path, filepath.Ext(path)) + ".*")
		if err != nil {
			return err
		}
		for _, file := range same {
			other, err := filepath.Rel(objects, file)
			if err != nil {
				return err
			}
			if !slices.Contains(empty, other) {
				empty = append(empty, other)
			}
		}
		return nil
	})
	return empty, err
}

// tree is the files of a commit, path to blob.
func (v *VaultObjects) tree(ctx context.Context, dir, commit string) (map[string]string, error) {
	out, err := v.in(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		if fields := strings.Fields(meta); ok && len(fields) == 3 && fields[1] == "blob" {
			files[path] = fields[2]
		}
	}
	return files, nil
}

// git runs one git command against the vault and returns its standard output.
func (v *VaultObjects) git(ctx context.Context, args ...string) (string, error) {
	return v.run(ctx, v.Dir, args...)
}

// in runs one git command against the git directory dir.
func (v *VaultObjects) in(ctx context.Context, dir string, args ...string) (string, error) {
	return v.run(ctx, "", append([]string{"--git-dir=" + dir}, args...)...)
}

// run runs git, in dir when one is given. It never prompts.
func (v *VaultObjects) run(ctx context.Context, dir string, args ...string) (string, error) {
	program := v.Program
	if program == "" {
		program = "git"
	}
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := gitcmd.Command(ctx, program, "", args...)
	var out, errs bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errs
	if err := boundcmd.Ended(cmd.Run()); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", program, strings.Join(args, " "), err, strings.TrimSpace(errs.String()))
	}
	return out.String(), nil
}

// localTips is the commit each ref of the clone's own names, and HEAD's when it
// names one itself: every ref but the remote-tracking ones. It reads the files,
// since git lists no ref whose commit is empty, and a ref file that holds no
// commit's name is an error: what it held cannot be told.
func localTips(gitDir string) (map[string]string, error) {
	tips := map[string]string{}
	packed, err := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, line := range strings.Split(string(packed), "\n") {
		id, name, ok := strings.Cut(line, " ")
		if ok && strings.HasPrefix(name, "refs/") && !strings.HasPrefix(name, "refs/remotes/") {
			tips[name] = id
		}
	}
	// A loose ref stands over the packed one of the same name.
	err = filepath.WalkDir(filepath.Join(gitDir, "refs"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(gitDir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if d.IsDir() {
			if name == "refs/remotes" {
				return fs.SkipDir
			}
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		id := strings.TrimSpace(string(content))
		if !objectName.MatchString(id) {
			return fmt.Errorf("%s holds no commit's name", name)
		}
		tips[name] = id
		return nil
	})
	return tips, err
}

var objectName = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// reflogCommits is the commits the reflogs of the branch and of origin's name,
// newest first, at most vaultHavesTried. A line that cannot be read is passed
// over: a reflog is only where to start looking.
func reflogCommits(gitDir, branch string) []string {
	type entry struct {
		id string
		at int64
	}
	var entries []entry
	for _, ref := range []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch} {
		log, err := os.ReadFile(filepath.Join(gitDir, "logs", filepath.FromSlash(ref)))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(log), "\n") {
			head, _, _ := strings.Cut(line, "\t")
			fields := strings.Fields(head)
			if len(fields) < 4 {
				continue
			}
			at, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
			if err != nil {
				continue
			}
			for i, id := range fields[:2] {
				// The old commit of a line is older than its new one.
				if objectName.MatchString(id) && strings.Trim(id, "0") != "" {
					entries = append(entries, entry{id: id, at: at*2 + int64(i)})
				}
			}
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].at > entries[j].at })
	var ids []string
	for _, e := range entries {
		if len(ids) == vaultHavesTried {
			break
		}
		if !slices.Contains(ids, e.id) {
			ids = append(ids, e.id)
		}
	}
	return ids
}

// linkObjects hard links into the object store to every object file of from
// that it lacks and is not empty. A pack's index is linked after its pack: git
// reads a pack by its index.
func linkObjects(from, to string) error {
	var files, indexes []string
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !looseObject.MatchString(name) && !strings.HasPrefix(name, "pack/pack-") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Size() == 0 && !strings.HasSuffix(name, ".keep") && !strings.HasSuffix(name, ".promisor"):
		case strings.HasSuffix(name, ".idx"):
			indexes = append(indexes, rel)
		default:
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, rel := range append(files, indexes...) {
		target := filepath.Join(to, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.Link(filepath.Join(from, rel), target); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// moveAside renames from to to, making to's directory.
func moveAside(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// blobOf is the name git would give the file as a blob, in the hash whose names
// are size long, and whether the file is empty.
func blobOf(path string, info fs.FileInfo, size int) (id string, empty bool, err error) {
	var content []byte
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", false, err
		}
		content = []byte(target)
	} else if content, err = os.ReadFile(path); err != nil {
		return "", false, err
	}
	var h hash.Hash = sha1.New()
	if size == sha256.Size*2 {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil)), len(content) == 0, nil
}

// shortList names the first few of paths.
func shortList(paths []string) string {
	if len(paths) <= 3 {
		return strings.Join(paths, ", ")
	}
	return strings.Join(paths[:3], ", ") + fmt.Sprintf(" and %d more", len(paths)-3)
}
