package application

import (
	"context"
	"fmt"
	"strings"
)

// BoxRunner is the port mw cloud run asks to run a command on a cloud box: the far
// end of an ssh, as mw retry and mw next reach the host a story was worked on. The
// command runs in the box's worktree directory (~/.mw-worktrees, where each story's
// worktree is a directory named by it). The adapter is infrastructure/peekremote,
// over the reach cmd/mw sshBoxRunner reads; the fake is apptest.FakeBoxRunner.
type BoxRunner interface {
	// RunOn runs argv on box and returns what it printed and the status it exited
	// with. An error is a command that could not be run there (no way to reach the
	// box), not one that exited non-zero.
	RunOn(ctx context.Context, box string, argv []string) (output string, status int, err error)
}

// CloudRunResult is what a command run on a box printed and how it ended.
type CloudRunResult struct {
	Output string
	Status int
}

// CloudRun is mw cloud run <box> -- <cmd>: a command run on a cloud box, in its
// worktree directory, so that the Mayor can check a story whose branch lives on
// the box alone (mw-gq6.1987).
type CloudRun struct {
	Book   CloudBook
	Runner BoxRunner
}

// Run runs argv on the box the book holds under that name. A box the book does
// not hold, or one still being made or restored, is refused and nothing is run.
func (c CloudRun) Run(ctx context.Context, box string, argv []string) (CloudRunResult, error) {
	if len(argv) == 0 {
		return CloudRunResult{}, fmt.Errorf("no command to run on %s: give it after --, as mw cloud run %s -- <cmd>", box, box)
	}
	state, err := c.Book.Read(ctx)
	if err != nil {
		return CloudRunResult{}, fmt.Errorf("reading the cloud book: %w", err)
	}
	var names []string
	for _, b := range state.Boxes {
		names = append(names, b.Name)
		if b.Name != box {
			continue
		}
		if b.Making || b.Restoring {
			return CloudRunResult{}, fmt.Errorf("%s is not up yet (it is still being made or restored): nothing was run", box)
		}
		out, status, err := c.Runner.RunOn(ctx, box, argv)
		if err != nil {
			return CloudRunResult{Output: out, Status: status}, fmt.Errorf("running on %s: %w", box, err)
		}
		return CloudRunResult{Output: out, Status: status}, nil
	}
	if len(names) == 0 {
		return CloudRunResult{}, fmt.Errorf("no box %q: the cloud book holds no box; nothing was run", box)
	}
	return CloudRunResult{}, fmt.Errorf("no box %q: the cloud book holds %s; nothing was run", box, strings.Join(names, ", "))
}
