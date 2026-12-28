package homemove

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestMoveHomeReturnsWhenItsMwLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo moved",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				outcome, err := Command{Mw: program}.MoveHome(ctx, []string{"here"})
				if err == nil && (outcome.Exit != 0 || outcome.Output != "moved\n") {
					return fmt.Errorf("the outcome read was %+v", outcome)
				}
				return err
			}
		},
	})
}
