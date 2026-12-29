package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestHostUpkeepReturnsWhenItsMwLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo swept",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			upkeep := &HostUpkeep{Mw: program}
			return func(ctx context.Context) error {
				out, err := upkeep.run(ctx, "host", "sweep")
				if err == nil && out != "swept\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}

// bin/mayor-up starts a window that must outlive it, so a cancel ends mayor-up
// and not what it started.
func TestMayorGoneCureReturnsWhenMayorUpLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says:       "echo @7",
		ChildLives: true,
		Setup: func(t *testing.T, program string) func(context.Context) error {
			vault := t.TempDir()
			if err := os.Mkdir(filepath.Join(vault, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(program, filepath.Join(vault, "bin", "mayor-up")); err != nil {
				t.Fatal(err)
			}
			check := NewMayorGone(vault)
			return func(ctx context.Context) error {
				err := check.Cure(ctx)
				if err == nil && check.window != "@7" {
					return fmt.Errorf("the window read was %q", check.window)
				}
				return err
			}
		},
	})
}

// saidWell is nil when a call that succeeded read what the program printed.
func saidWell(out string, err error) error {
	if err == nil && strings.TrimSpace(out) != "well" {
		return fmt.Errorf("the output read was %q", out)
	}
	return err
}

func TestBoostFitAskReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			fit := &BoostFit{}
			return func(ctx context.Context) error {
				out, exit, err := fit.ask(ctx, []string{program, "host"})
				if err == nil && exit != 0 {
					return fmt.Errorf("the exit read was %d", exit)
				}
				return saidWell(string(out), err)
			}
		},
	})
}

func TestTunnelSSHReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			tunnel := &Tunnel{SSH: program}
			return func(ctx context.Context) error {
				return saidWell(tunnel.runSSH(ctx, "host", "true"))
			}
		},
	})
}

func TestFormulasHeadReturnsWhenItsGitLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			formulas := &Formulas{Program: program, FactoryDir: t.TempDir()}
			return func(ctx context.Context) error {
				return saidWell(formulas.head(ctx))
			}
		},
	})
}

func TestVaultDirtyGitReturnsWhenItsGitLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			check := &VaultDirty{Program: program, Dir: t.TempDir()}
			return func(ctx context.Context) error {
				return saidWell(check.git(ctx, "status"))
			}
		},
	})
}

func TestVaultGitignoreGitReturnsWhenItsGitLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			check := &VaultGitignore{Program: program, Dir: t.TempDir()}
			return func(ctx context.Context) error {
				return saidWell(check.git(ctx, "status"))
			}
		},
	})
}

func TestVaultObjectsRunReturnsWhenItsGitLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			check := &VaultObjects{Program: program}
			dir := t.TempDir()
			return func(ctx context.Context) error {
				return saidWell(check.run(ctx, dir, "status"))
			}
		},
	})
}
