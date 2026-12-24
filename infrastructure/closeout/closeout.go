// Package closeout is the mark a running close-out leaves on its host: one file
// per story in a directory of this host's state, naming the process that wrote
// it. A mark whose process has gone — a close-out killed before it could clear
// its own — reads as no mark, so that a dead close-out never keeps a story from
// the quiet alarm.
package closeout

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/atomicfile"
)

// Dir is the directory of marks inside the state directory.
const Dir = "closing-out"

// Marks are the close-out marks kept in Dir, made when first written.
type Marks struct {
	Dir string
	// Proc is the process table a mark's process is looked for in; empty is /proc.
	Proc string
	// Pid is the process that writes marks; zero is this one.
	Pid int
}

// Marks satisfies the port.
var _ application.CloseOutMarks = (*Marks)(nil)

// New is the marks kept in dir.
func New(dir string) *Marks { return &Marks{Dir: dir} }

func (m *Marks) path(story string) string { return filepath.Join(m.Dir, story) }

func (m *Marks) pid() int {
	if m.Pid != 0 {
		return m.Pid
	}
	return os.Getpid()
}

func (m *Marks) proc() string {
	if m.Proc != "" {
		return m.Proc
	}
	return "/proc"
}

// Write implements application.CloseOutMarks. The file is replaced whole, by
// atomicfile.Write. It holds the writer's pid, when the close-out
// began (RFC 3339) and whether it waits for calm, one per line.
func (m *Marks) Write(_ context.Context, mark application.CloseOutMark) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return fmt.Errorf("making %s: %w", m.Dir, err)
	}
	body := fmt.Sprintf("%d\n%s\n%t\n", m.pid(), mark.Since.UTC().Format(time.RFC3339), mark.Calming)
	path := m.path(mark.Story)
	return atomicfile.Write(path, []byte(body), 0o644)
}

// Read implements application.CloseOutMarks. A mark that cannot be parsed, or
// whose process is gone, reads as none; the latter is removed.
func (m *Marks) Read(_ context.Context) ([]application.CloseOutMark, error) {
	entries, err := os.ReadDir(m.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("reading %s: %w", m.Dir, err)
	}
	var marks []application.CloseOutMark
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".new") {
			continue
		}
		held, err := os.ReadFile(m.path(e.Name()))
		if err != nil {
			continue
		}
		lines := strings.Split(strings.TrimSpace(string(held)), "\n")
		if len(lines) != 3 {
			continue
		}
		pid, perr := strconv.Atoi(lines[0])
		since, terr := time.Parse(time.RFC3339, lines[1])
		if perr != nil || terr != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(m.proc(), strconv.Itoa(pid))); err != nil {
			_ = os.Remove(m.path(e.Name()))
			continue
		}
		marks = append(marks, application.CloseOutMark{Story: e.Name(), Since: since, Calming: lines[2] == "true"})
	}
	return marks, nil
}

// owedDir is the directory inside Dir of the records of mail still owed, one
// file per story; Read passes over it, as over any directory.
const owedDir = "owed"

// Owe implements application.CloseOutMarks. Unlike a mark, the record names no
// process and stays until it is settled.
func (m *Marks) Owe(_ context.Context, story, record string) error {
	dir := filepath.Join(m.Dir, owedDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("making %s: %w", dir, err)
	}
	return atomicfile.Write(filepath.Join(dir, story), []byte(record), 0o644)
}

// Owed implements application.CloseOutMarks.
func (m *Marks) Owed(_ context.Context) (map[string]string, error) {
	dir := filepath.Join(m.Dir, owedDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	owed := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".new") {
			continue
		}
		record, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("reading %s: %w", filepath.Join(dir, e.Name()), err)
		}
		owed[e.Name()] = string(record)
	}
	return owed, nil
}

// Settle implements application.CloseOutMarks.
func (m *Marks) Settle(_ context.Context, story string) error {
	path := filepath.Join(m.Dir, owedDir, story)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	return nil
}

// Clear implements application.CloseOutMarks.
func (m *Marks) Clear(_ context.Context, story string) error {
	if err := os.Remove(m.path(story)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", m.path(story), err)
	}
	return nil
}
