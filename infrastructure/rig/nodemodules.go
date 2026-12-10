package rig

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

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
