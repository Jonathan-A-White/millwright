package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// BoostOrigin reads hosts/boost-config.toml as the vault's origin main has it,
// which is what a Boost's lines are to be judged and cured against: the vault
// clone's working file is only as new as the clone's last pull (mw-gq6.2072).
// exists is false when origin's main has no such file; an error says why the
// file could not be read (a fetch that failed or outran its bound).
type BoostOrigin interface {
	Read(ctx context.Context) (text []byte, exists bool, err error)
}

// GitBoostOriginBound is how long GitBoostOrigin waits for the fetch and the
// read together, when its Bound is zero.
const GitBoostOriginBound = 8 * time.Second

// GitBoostOrigin reads a file of the vault clone as origin's main has it: a
// `git fetch origin main` of the clone (which moves origin/main only, and
// merges and writes nothing in the work tree), then `git show
// origin/main:<Path>`.
type GitBoostOrigin struct {
	// Dir is the vault clone, and Path the file in it, as BoostConfigFile.
	Dir, Path string
	// Program is git; empty is "git".
	Program string
	// Bound is how long the fetch and the read may take together; zero is
	// GitBoostOriginBound.
	Bound time.Duration
}

// Read implements BoostOrigin.
func (g GitBoostOrigin) Read(ctx context.Context) ([]byte, bool, error) {
	bound := g.Bound
	if bound <= 0 {
		bound = GitBoostOriginBound
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	if _, err := g.git(ctx, "fetch", "--quiet", "origin", "main"); err != nil {
		return nil, false, fmt.Errorf("fetching origin of the vault clone: %w", g.said(ctx, bound, err))
	}
	// A file origin's main lacks is told from a read that failed by ls-tree.
	listed, err := g.git(ctx, "ls-tree", "--name-only", "origin/main", "--", g.Path)
	if err != nil {
		return nil, false, fmt.Errorf("listing %s on origin/main: %w", g.Path, g.said(ctx, bound, err))
	}
	if strings.TrimSpace(string(listed)) == "" {
		return nil, false, nil
	}
	shown, err := g.git(ctx, "show", "origin/main:"+g.Path)
	if err != nil {
		return nil, false, fmt.Errorf("reading %s on origin/main: %w", g.Path, g.said(ctx, bound, err))
	}
	return shown, true, nil
}

func (g GitBoostOrigin) said(ctx context.Context, bound time.Duration, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("it took more than %s", bound)
	}
	return err
}

func (g GitBoostOrigin) git(ctx context.Context, args ...string) ([]byte, error) {
	program := g.Program
	if program == "" {
		program = "git"
	}
	cmd := exec.CommandContext(ctx, program, append([]string{"-C", g.Dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// A fetch that hangs holds the pipes of its children; end them with it.
	cmd.WaitDelay = 10 * time.Second
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		if text := strings.TrimSpace(errs.String()); text != "" {
			return nil, fmt.Errorf("%w: %s", err, text)
		}
		return nil, err
	}
	return out.Bytes(), nil
}
