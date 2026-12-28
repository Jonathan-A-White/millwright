package diskguard

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

func TestFreeUpReturnsWhenItsMwLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: "echo freed",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				lines := Freer{Mw: program}.FreeUp(ctx)
				if len(lines) == 0 || lines[0] != "mw host sweep: freed" {
					return fmt.Errorf("the first step was not read as done: %s", strings.Join(lines, "; "))
				}
				return nil
			}
		},
	})
}
