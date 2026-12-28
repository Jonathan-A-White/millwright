package rig

import (
	"context"
	"fmt"
	"os/exec"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd"
)

// LevelRsync is the adapter behind application.LevelRunner: it runs the argv it
// is given (rsync, for a rig's level_data) and answers its standard output and
// error together, so that the last line of a failure is rsync's own.
type LevelRsync struct{}

var _ application.LevelRunner = LevelRsync{}

// Run implements application.LevelRunner. The context ends the command.
func (LevelRsync) Run(ctx context.Context, argv []string) (string, error) {
	if len(argv) == 0 {
		return "", fmt.Errorf("no command to run")
	}
	out, err := boundcmd.Group(exec.CommandContext(ctx, argv[0], argv[1:]...)).CombinedOutput() //nolint:gosec // argv is built by mw from the rig's level_data
	if err = boundcmd.Ended(err); err != nil {
		return string(out), fmt.Errorf("%s: %w", argv[0], err)
	}
	return string(out), nil
}
