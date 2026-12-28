package rig_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

func TestLevelRsyncReturnsWhenItsProgramLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo sent",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				out, err := rig.LevelRsync{}.Run(ctx, []string{program})
				if err == nil && out != "sent\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}

func TestBackendShipReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Setup: func(t *testing.T, program string) func(context.Context) error {
			src := filepath.Join(t.TempDir(), "binary")
			if err := os.WriteFile(src, []byte("binary"), 0o600); err != nil {
				t.Fatal(err)
			}
			ship := rig.BackendShip{Reach: map[string]string{"box": program}}
			return func(ctx context.Context) error {
				return ship.Ship(ctx, "box", src, "/nowhere/binary")
			}
		},
	})
}

func TestBuiltSmokerReturnsWhenTheBuiltMwLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: `echo '{"app":"postern","examples":1}'`,
		Setup: func(t *testing.T, program string) func(context.Context) error {
			checkout := t.TempDir()
			if err := os.Mkdir(filepath.Join(checkout, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(program, filepath.Join(checkout, rig.BuiltBinary)); err != nil {
				t.Fatal(err)
			}
			return func(ctx context.Context) error {
				report, err := rig.NewBuiltSmoker(checkout, nil).Run(ctx, "postern", "")
				if err == nil && report.Examples != 1 {
					return fmt.Errorf("the report read was %+v", report)
				}
				return err
			}
		},
	})
}
