package gitcmd_test

import (
	"context"
	"os"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
)

func TestMergeDriverReturnsWhenItsScriptLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Setup: func(t *testing.T, program string) func(context.Context) error {
			script, err := os.ReadFile(program)
			if err != nil {
				t.Fatal(err)
			}
			driver, err := gitcmd.WriteMergeDriver(string(script))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Remove)
			dir := t.TempDir()
			return func(ctx context.Context) error {
				return driver.Merge(ctx, dir, "base", "ours", "theirs")
			}
		},
	})
}
