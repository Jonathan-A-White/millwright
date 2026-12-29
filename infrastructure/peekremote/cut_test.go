package peekremote

import (
	"context"
	"errors"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// A command that was cut off came back as status -1 with no error
// (mw-gq6.2378).
func TestRunOnCancelledIsAnErrorThatKeepsWhatWasPrinted(t *testing.T) {
	t.Parallel()
	var out string
	err := boundcmdtest.CancelledWhileRunning(t, "echo partial", func(program string) func(context.Context) error {
		remote := Remote{Reach: map[string]string{"box": program + " box"}}
		return func(ctx context.Context) (err error) {
			out, _, err = remote.RunOn(ctx, "box", []string{"true"})
			return err
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled command: err = %v, want the cancel", err)
	}
	if out != "partial\n" {
		t.Errorf("the output kept was %q", out)
	}
}
