package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
)

// An ssh that was cut off came back as exit -1 with no error (mw-gq6.2378).
func TestBoostFitAskCancelledIsAnError(t *testing.T) {
	t.Parallel()
	var out []byte
	err := boundcmdtest.CancelledWhileRunning(t, "echo partial", func(program string) func(context.Context) error {
		return func(ctx context.Context) (err error) {
			out, _, err = (&BoostFit{}).ask(ctx, []string{program, "host"})
			return err
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled ask: err = %v, want the cancel", err)
	}
	if string(out) != "partial\n" {
		t.Errorf("the output kept was %q", out)
	}
}

func TestBoostFitSaysItCouldNotAskWhenItsSSHIsCutOff(t *testing.T) {
	t.Parallel()
	var verdict application.Verdict
	var reason string
	_ = boundcmdtest.CancelledWhileRunning(t, "", func(program string) func(context.Context) error {
		home := &apptest.FakeHomeFile{Text: "laptop 2026-09-29T00:10:00Z mw@laptop"}
		check := NewBoostFit(home, "laptop", map[string]string{"desktop": program + " desktop"}, New(t.TempDir()))
		return func(ctx context.Context) error {
			verdict, reason = check.Probe(ctx)
			return nil
		}
	})
	if verdict != application.DoctorOK || !strings.HasPrefix(reason, "could not ask desktop: the ssh was cut off") {
		t.Fatalf("a cut ask: %v %q, want ok saying desktop could not be asked", verdict, reason)
	}
}
