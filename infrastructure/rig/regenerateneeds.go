package rig

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// regenerateLinkCap is the most of the rig checkout's ignored paths a
// generator's run is given: a checkout that holds more than this of them is
// holding build output and caches, not the inputs of a generator.
const regenerateLinkCap = 200

// provide gives a generator's run what a landing worktree, cut bare from the
// target, lacks (mw-gq6.1672): the rig's node_modules, for a node rig (one with
// a package-lock.json), with each workspace's own (mw-gq6.2333), copied from the
// rig checkout (copyRigModules) when it holds binaries in its
// node_modules/.bin (mw-gq6.1905) and is what the landing's package-lock.json
// names (unlikeCheckout, mw-f2wn7fq), or installed with npm ci when the checkout has
// none, none usable or an unlike one; and a link to each of the
// checkout's ignored paths the landing lacks (a lampas generator reads
// data/lxx/morpheus, which no commit holds). The links are made only for the run
// and returned undone by the func it gives back: CommitLeftovers and
// KeepLeftovers run `git add -A` in a landing, which would take a link that was
// left there into the rig's history. An npm ci is kept, as node_modules is
// ignored and goes with the landing. A refusal says what could not be done, in
// words for a CONFLICT line.
func (w *Worktrees) provide(ctx context.Context, dir string) (undo func(), err error) {
	undo = func() {}
	rigDir := w.rigOf(ctx, dir)
	var made []string
	undo = func() {
		for _, link := range made {
			_ = os.RemoveAll(link)
		}
	}
	link := func(name string) error {
		if rigDir == "" {
			return nil
		}
		from, to := filepath.Join(rigDir, filepath.FromSlash(name)), filepath.Join(dir, filepath.FromSlash(name))
		if _, err := os.Lstat(to); err == nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(from, to); err != nil {
			return err
		}
		made = append(made, to)
		return nil
	}

	if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); err == nil {
		if _, err := os.Lstat(filepath.Join(dir, "node_modules")); err != nil {
			// A checkout's node_modules with no binaries in it (an npm ci of the
			// checkout running, or broken off) is a link to nothing: `tsx: not
			// found` (mw-gq6.1905). It is installed over, in the landing, as a
			// checkout with none is, and so are one that is not what the lock names
			// (mw-f2wn7fq) and a landing whose checkout cannot be found.
			if rigDir != "" && hasBinaries(filepath.Join(rigDir, "node_modules")) && unlikeCheckout(filepath.Join(dir, "package-lock.json"), rigDir) == "" {
				// A copy of hard links, not a link to the checkout's directory: a
				// generator that runs npm ci would empty the checkout's one copy
				// (mw-gq6.1914).
				copied, err := copyRigModules(rigDir, dir)
				if err != nil {
					undo()
					return func() {}, fmt.Errorf("node_modules of %s could not be copied into the landing: %v", rigDir, err)
				}
				for _, name := range copied {
					made = append(made, filepath.Join(dir, filepath.FromSlash(name)))
				}
			} else if said, err := w.npmCi(ctx, dir); err != nil {
				return undo, fmt.Errorf("npm ci in the landing failed, so the generator has no node_modules: %w; its last lines: %s", err, lastLines(said))
			} else {
				// What npm ci installed stays for the run of git add -A, whatever
				// the rig's .gitignore says of node_modules.
				w.keepInstalledOutOfGit(ctx, dir)
			}
		}
	}

	if rigDir == "" {
		return undo, nil
	}
	kept, err := w.git(ctx, rigDir, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return undo, nil // the checkout cannot say; the generator is run as it was
	}
	n := 0
	for _, name := range strings.Split(kept, "\x00") {
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "node_modules" || strings.HasSuffix(name, "/node_modules") || strings.HasPrefix(name, ".git/") {
			continue
		}
		if n++; n > regenerateLinkCap {
			break
		}
		// A path whose parent the landing lacks is not an input of a tracked tree.
		if _, err := os.Stat(filepath.Dir(filepath.Join(dir, filepath.FromSlash(name)))); err != nil {
			continue
		}
		if err := link(name); err != nil {
			undo()
			return func() {}, fmt.Errorf("%s of %s could not be linked into the landing: %v", name, rigDir, err)
		}
	}
	return undo, nil
}

// hasBinaries reports whether the node_modules at path holds at least one
// command in its .bin, which is what an npm script finds its tools by.
func hasBinaries(path string) bool {
	entries, err := os.ReadDir(filepath.Join(path, ".bin"))
	return err == nil && len(entries) > 0
}

// rigOf is the directory of the rig checkout a landing worktree belongs to, from
// git's own record, or "" when it cannot be said.
func (w *Worktrees) rigOf(ctx context.Context, dir string) string {
	said, err := w.git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	common := filepath.Clean(strings.TrimSpace(said))
	if filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}

// npmCi installs the packages of the rig in dir, each try given at most
// npmBound: one over it is ended with everything it started and run once more
// (mw-gq6.2322).
func (w *Worktrees) npmCi(ctx context.Context, dir string) (string, error) {
	const step = "npm ci --no-audit --no-fund"
	return boundedInstalls(ctx, w.npmBound, os.Stderr, func(ctx context.Context) (string, string, error) {
		limited, cancel := context.WithTimeout(ctx, w.npmBound)
		defer cancel()
		output, err := runLine(limited, Shell, shellWords([]string{w.npm})+" ci --no-audit --no-fund", dir, 0, nil)
		if err != nil && ctx.Err() == nil && limited.Err() != nil {
			return output, step, err
		}
		return output, "", err
	})
}
