package vpsnginx

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestSSHReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo read",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				out, err := (&SSH{}).run(ctx, []string{program})
				if err == nil && string(out) != "read\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}
