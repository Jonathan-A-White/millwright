package beads

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// Not parallel: runGit finds git on the PATH.
func TestRunGitReturnsWhenItsGitLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Name: "git",
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			t.Setenv("PATH", filepath.Dir(program)+string(os.PathListSeparator)+os.Getenv("PATH"))
			dir := t.TempDir()
			return func(ctx context.Context) error {
				out, err := runGit(ctx, dir, "status")
				if err == nil && string(out) != "well\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}
