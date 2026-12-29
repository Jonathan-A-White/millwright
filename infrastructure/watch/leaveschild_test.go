package watch

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestReadHealthReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo well",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			probes := &Probes{SSH: program}
			return func(ctx context.Context) error {
				out, err := probes.ReadHealth(ctx, "host")
				if err == nil && out != "well\n" {
					return fmt.Errorf("the health read was %q", out)
				}
				return err
			}
		},
	})
}
