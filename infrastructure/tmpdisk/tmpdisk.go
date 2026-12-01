// Package tmpdisk reads and tidies what tools leave in the system temp.
package tmpdisk

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

var _ application.TmpDisk = Disk{}

// The names of what the tidy may delete, directly under the temp directory.
const (
	nodeCache       = "node-compile-cache"
	playwrightCache = "playwright-transform-cache-"
	testDirPrefix   = "Test"
)

// The factory's own test leftovers, directly under the temp directory: a dir or
// a loose file whose name starts with one of these (mw-gq6.1781).
var leftoverPrefixes = []string{"go-build", "mw-", "tester-mw-", "sermon-index-pg-"}

func isLeftover(name string) bool {
	for _, p := range leftoverPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// covered says whether the tidy lists something of this name at the top level.
func covered(name string) bool {
	return name == nodeCache || strings.HasPrefix(name, playwrightCache) ||
		strings.HasPrefix(name, testDirPrefix) || isLeftover(name)
}

// Disk is the real disk. Uid is the user whose files it reads and deletes; zero
// reads the user running it (root's own, 0, is therefore never a default).
type Disk struct {
	Uid int
}

func (d Disk) uid() int {
	if d.Uid != 0 {
		return d.Uid
	}
	return os.Getuid()
}

func owned(info fs.FileInfo, uid int) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// Entries implements application.TmpDisk. Only the temp directory's own top
// level is listed, then the one cache, test or leftover entry under it that
// matches; a symbolic link is never followed.
func (d Disk) Entries(ctx context.Context, dir string) ([]application.TmpEntry, error) {
	top, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	uid := d.uid()
	var out []application.TmpEntry
	for _, e := range top {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		name := e.Name()
		cache := name == nodeCache || strings.HasPrefix(name, playwrightCache)
		test := strings.HasPrefix(name, testDirPrefix) || isLeftover(name)
		if !(cache || test) {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !owned(info, uid) {
			continue
		}
		if isLeftover(name) && info.Mode().IsRegular() {
			out = append(out, application.TmpEntry{Path: path, Size: info.Size(), Used: info.ModTime()})
			continue
		}
		if !info.IsDir() {
			continue
		}
		if test {
			size, newest, err := tree(ctx, path, uid)
			if err != nil {
				return out, err
			}
			out = append(out, application.TmpEntry{Path: path, Size: size, Used: newest})
			continue
		}
		err = filepath.WalkDir(path, func(p string, de fs.DirEntry, err error) error {
			if err != nil {
				return nil // a file gone, or one that is not ours to open
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !de.Type().IsRegular() {
				return nil
			}
			fi, err := de.Info()
			if err != nil || !owned(fi, uid) {
				return nil
			}
			out = append(out, application.TmpEntry{Path: p, Size: fi.Size(), Used: fi.ModTime()})
			return nil
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// tree totals the user's files under path and reports the newest modification
// time of anything in it (the directories included): a test dir with one
// thing touched an hour ago is not abandoned.
func tree(ctx context.Context, path string, uid int) (int64, time.Time, error) {
	var size int64
	var newest time.Time
	err := filepath.WalkDir(path, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		fi, err := de.Info()
		if err != nil {
			return nil
		}
		if fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
		if fi.Mode().IsRegular() && owned(fi, uid) {
			size += fi.Size()
		}
		return nil
	})
	return size, newest, err
}

// Uncovered implements application.TmpDisk: the top-level directories and files
// of dir the user owns that the tidy never lists, with their sizes.
func (d Disk) Uncovered(ctx context.Context, dir string) ([]application.TmpEntry, error) {
	top, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	uid := d.uid()
	var out []application.TmpEntry
	for _, e := range top {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if covered(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := os.Lstat(path)
		if err != nil || !owned(info, uid) {
			continue
		}
		switch {
		case info.Mode().IsRegular():
			out = append(out, application.TmpEntry{Path: path, Size: info.Size(), Used: info.ModTime()})
		case info.IsDir():
			size, newest, err := tree(ctx, path, uid)
			if err != nil {
				return out, err
			}
			out = append(out, application.TmpEntry{Path: path, Size: size, Used: newest})
		}
	}
	return out, nil
}

// Used implements application.TmpDisk: the bytes of regular files under dir
// that the user owns, links not followed, what cannot be read skipped.
func (d Disk) Used(ctx context.Context, dir string) (int64, error) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return 0, nil
	}
	uid := d.uid()
	var total int64
	err := filepath.WalkDir(dir, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !de.Type().IsRegular() {
			return nil
		}
		if fi, err := de.Info(); err == nil && owned(fi, uid) {
			total += fi.Size()
		}
		return nil
	})
	return total, err
}

// Survey implements application.TmpDisk: what Used, Entries and Uncovered say
// of dir, from one walk of it instead of three (mw-gq6.1796). Each top-level
// entry is walked once; what is the user's counts toward Total, and the entry
// goes to Entries or Uncovered by its name as in those two.
func (d Disk) Survey(ctx context.Context, dir string) (application.TmpSurvey, error) {
	var out application.TmpSurvey
	top, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	uid := d.uid()
	for _, e := range top {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		name := e.Name()
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			continue
		}
		mine := owned(info, uid)
		switch {
		case info.Mode().IsRegular():
			if !mine {
				continue
			}
			out.Total += info.Size()
			entry := application.TmpEntry{Path: path, Size: info.Size(), Used: info.ModTime()}
			if isLeftover(name) {
				out.Entries = append(out.Entries, entry)
			} else if !covered(name) {
				out.Uncovered = append(out.Uncovered, entry)
			}
		case info.IsDir():
			cache := mine && (name == nodeCache || strings.HasPrefix(name, playwrightCache))
			whole := mine && (strings.HasPrefix(name, testDirPrefix) || isLeftover(name))
			rest := mine && !covered(name)
			size, newest, files, err := surveyTree(ctx, path, uid, whole || rest, cache)
			out.Total += size
			if err != nil {
				return out, err
			}
			switch {
			case whole:
				out.Entries = append(out.Entries, application.TmpEntry{Path: path, Size: size, Used: newest})
			case rest:
				out.Uncovered = append(out.Uncovered, application.TmpEntry{Path: path, Size: size, Used: newest})
			case cache:
				out.Entries = append(out.Entries, files...)
			}
		}
	}
	return out, nil
}

// surveyTree walks path once: the bytes of the user's regular files in it, the
// newest modification time of anything in it when wantNewest (the directories
// included), and each of those files when wantFiles.
func surveyTree(ctx context.Context, path string, uid int, wantNewest, wantFiles bool) (int64, time.Time, []application.TmpEntry, error) {
	var size int64
	var newest time.Time
	var files []application.TmpEntry
	err := filepath.WalkDir(path, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil // a file gone, or one that is not ours to open
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		regular := de.Type().IsRegular()
		if !regular && !wantNewest {
			return nil
		}
		fi, err := de.Info()
		if err != nil {
			return nil
		}
		if wantNewest && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
		if regular && owned(fi, uid) {
			size += fi.Size()
			if wantFiles {
				files = append(files, application.TmpEntry{Path: p, Size: fi.Size(), Used: fi.ModTime()})
			}
		}
		return nil
	})
	return size, newest, files, err
}

// Remove implements application.TmpDisk; what is already gone is removed. A
// directory goes with what is in it, but only one named Test* or a factory
// leftover's: the tidy never lists another, and this is the belt for the braces.
func (Disk) Remove(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		base := filepath.Base(path)
		if !strings.HasPrefix(base, testDirPrefix) && !isLeftover(base) {
			return fmt.Errorf("%s is a directory that is not a Go test's", path)
		}
		return os.RemoveAll(path)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
