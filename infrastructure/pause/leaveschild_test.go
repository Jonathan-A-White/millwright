package pause

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestExecuteReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo paused",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				out, err := execute(ctx, []string{program, "host"})
				if err == nil && out != "paused\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}
