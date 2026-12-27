package rig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// lockedPackage is one entry of the "packages" map of a package-lock.json, or of
// the node_modules/.package-lock.json npm writes of what it installed.
type lockedPackage struct {
	Version     string `json:"version"`
	Resolved    string `json:"resolved"`
	Link        bool   `json:"link"`
	Optional    bool   `json:"optional"`
	DevOptional bool   `json:"devOptional"`
	Peer        bool   `json:"peer"`
}

// commit is the commit a git dependency is resolved to: what follows '#' in
// resolved, whatever scheme it was fetched by; "" for a package from a registry.
func (p lockedPackage) commit() string {
	_, commit, _ := strings.Cut(p.Resolved, "#")
	return commit
}

func lockedPackages(path string) (map[string]lockedPackage, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]lockedPackage `json:"packages"`
	}
	if err := json.Unmarshal(body, &lock); err != nil {
		return nil, err
	}
	return lock.Packages, nil
}

// unlikeLock says how what is installed in the node_modules at modules is not
// what the package-lock.json at lock names, in words that name one entry (the
// first by name), or "" when it is (mw-f2wn7fq). It reads npm's own record,
// node_modules/.package-lock.json, and counts a missing or unreadable one as
// unlike. Unlike are: an installed entry the lock lacks, or whose version or git
// commit differs from the lock's; and an entry of the lock that is not
// installed and is not optional, devOptional or peer. Workspace entries (a key
// not under node_modules/, or a link) are not compared.
func unlikeLock(lock, modules string) string {
	named, err := lockedPackages(lock)
	if err != nil {
		return "package-lock.json cannot be read"
	}
	installed, err := lockedPackages(filepath.Join(modules, ".package-lock.json"))
	if err != nil {
		return "node_modules/.package-lock.json is missing or cannot be read"
	}
	keys := make([]string, 0, len(named)+len(installed))
	for key := range named {
		keys = append(keys, key)
	}
	for key := range installed {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		want, inLock := named[key]
		have, isInstalled := installed[key]
		switch {
		case !strings.HasPrefix(key, "node_modules/") || want.Link || have.Link:
		case !inLock:
			return key + " is installed, and package-lock.json does not have it"
		case !isInstalled:
			if !want.Optional && !want.DevOptional && !want.Peer {
				return key + " is not installed"
			}
		case have.Version != want.Version:
			return fmt.Sprintf("%s is version %s, not %s", key, have.Version, want.Version)
		case have.commit() != want.commit():
			return fmt.Sprintf("%s is at commit %s, not %s", key, have.commit(), want.commit())
		}
	}
	return ""
}

// copyNodeModules gives dst a node_modules of its own made from the rig
// checkout's at src, without an install (mw-gq6.1914): directories are made
// anew, every regular file is a hard link to the checkout's file (a copy where
// the filesystem refuses a link), and every symbolic link (the .bin commands)
// is made again with the same target. An npm ci in dst, which empties
// node_modules and writes it again, then unlinks only dst's entries and leaves
// the checkout's files as they were; a link from dst to src's directory would
// have emptied the one copy every running Builder uses. A tool that writes
// into an installed file in place still writes through to the checkout's file,
// as the two share its bytes. A failure takes what was made of dst away again.
func copyNodeModules(src, dst string) (err error) {
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dst)
		}
	}()
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		case info.Mode().IsRegular():
			if err := os.Link(path, to); err == nil {
				return nil
			}
			return copyFile(path, to, info.Mode().Perm())
		default:
			return fmt.Errorf("%s is neither a file, a directory nor a link, and is not copied", path)
		}
	})
}

// copyFile writes a copy of from at to, with the given permissions.
func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(err, out.Close())
	}
	return out.Close()
}
