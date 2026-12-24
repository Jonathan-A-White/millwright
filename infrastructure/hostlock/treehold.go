package hostlock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// TreeHolds keeps a run's throwaway worktree its own for as long as the run
// lives (application.SuiteTreeHolds, mw-svhwiaj.36): an exclusive flock on a
// file beside the worktree, which the kernel lets go when the process holding it
// ends, so a killed run holds nothing. The file is never removed: a lock on a
// file that is gone keeps nobody out.
type TreeHolds struct{}

// HoldTree takes the lock of the tree at dir without waiting, and writes run as
// who holds it. free is false, and nothing is held, when another run holds it:
// holder names that run.
func (TreeHolds) HoldTree(dir, run string) (release func(), holder string, free bool, err error) {
	path := filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+".lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, "", false, fmt.Errorf("making the directory the lock %s belongs in: %w", path, err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, "", false, fmt.Errorf("opening the lock %s: %w", path, err)
	}
	for {
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		defer file.Close()
		mark, _ := os.ReadFile(path)
		if holder = strings.TrimSpace(string(mark)); holder == "" {
			holder = "another run"
		}
		return nil, holder, false, nil
	}
	if err != nil {
		file.Close()
		return nil, "", false, fmt.Errorf("taking the lock %s: %w", path, err)
	}
	// A mark that cannot be written leaves the holder unnamed, and held all the same.
	_ = file.Truncate(0)
	_, _ = file.WriteAt([]byte(fmt.Sprintf("%s (pid %d)", run, os.Getpid())), 0)
	return func() {
		_ = file.Truncate(0)
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, "", true, nil
}
