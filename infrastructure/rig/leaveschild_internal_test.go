package rig

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// gitOnPath is a case whose program is the git call finds on the PATH, so its
// test is not parallel.
func gitOnPath(call func(ctx context.Context, dir string) (string, error)) boundcmdtest.Case {
	return boundcmdtest.Case{
		Name: "git",
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			t.Setenv("PATH", filepath.Dir(program)+string(os.PathListSeparator)+os.Getenv("PATH"))
			dir := t.TempDir()
			return func(ctx context.Context) error {
				out, err := call(ctx, dir)
				if err == nil && out != "well" && out != "well\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	}
}

func TestBranchOnOriginGitReturnsWhenItsGitLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, gitOnPath(func(ctx context.Context, dir string) (string, error) {
		return originGit(ctx, dir, "ls-remote", "--heads", "origin")
	}))
}

func TestListTestFilesReturnsWhenItsGitLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, gitOnPath(func(ctx context.Context, dir string) (string, error) {
		out, err := listTestFiles(ctx, dir)
		return string(out), err
	}))
}
