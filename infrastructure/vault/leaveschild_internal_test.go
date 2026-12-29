package vault

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// gitFirstOnPath puts program, a stand-in named git, ahead of the PATH's own.
func gitFirstOnPath(t *testing.T, program string) {
	t.Helper()
	t.Setenv("PATH", filepath.Dir(program)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Not parallel: Birth finds git on the PATH. A clone's ssh may ask its
// questions at the terminal, so it stays in mw's own process group and a cancel
// ends git alone.
func TestBirthCloneReturnsWhenItsGitLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Name:       "git",
		ChildLives: true,
		Setup: func(t *testing.T, program string) func(context.Context) error {
			gitFirstOnPath(t, program)
			birth, dir := NewBirth("mw"), filepath.Join(t.TempDir(), "vault")
			return func(ctx context.Context) error {
				return birth.Clone(ctx, "url", dir)
			}
		},
	})
}

func TestBirthGitReturnsWhenItsGitLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Name: "git",
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			gitFirstOnPath(t, program)
			birth, dir := NewBirth("mw"), t.TempDir()
			return func(ctx context.Context) error {
				out, err := birth.git(ctx, dir, nil, "status")
				if err == nil && out != "well\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}
