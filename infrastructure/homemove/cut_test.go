package homemove

import (
	"context"
	"errors"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// A move that was cut off came back as exit -1 with no error (mw-gq6.2378).
func TestMoveHomeCancelledIsAnErrorThatKeepsWhatWasPrinted(t *testing.T) {
	t.Parallel()
	var outcome application.HomeMoveOutcome
	err := boundcmdtest.CancelledWhileRunning(t, "echo partial", func(program string) func(context.Context) error {
		return func(ctx context.Context) (err error) {
			outcome, err = Command{Mw: program}.MoveHome(ctx, []string{"here"})
			return err
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled move: %+v, err = %v, want the cancel", outcome, err)
	}
	if outcome.Exit != -1 || outcome.Output != "partial\n" {
		t.Errorf("the outcome kept was %+v", outcome)
	}
}
