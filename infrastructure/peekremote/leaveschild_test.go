package peekremote

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestPeekReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo peeked",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			remote := Remote{Reach: map[string]string{"box": program + " box"}}
			return func(ctx context.Context) error {
				out, err := remote.Peek(ctx, "box", "mw-x")
				if err == nil && out != "peeked\n" {
					return fmt.Errorf("the output read was %q", out)
				}
				return err
			}
		},
	})
}

func TestRunOnReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo ran",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			remote := Remote{Reach: map[string]string{"box": program + " box"}}
			return func(ctx context.Context) error {
				out, status, err := remote.RunOn(ctx, "box", []string{"true"})
				if err == nil && (out != "ran\n" || status != 0) {
					return fmt.Errorf("the output read was %q with status %d", out, status)
				}
				return err
			}
		},
	})
}
