package userunits_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/userunits"
)

func TestStaleUnitsSaysWhatSystemctlSaid(t *testing.T) {
	const fails = "echo 'Failed to connect to bus: No medium found' >&2; echo 'a second line' >&2; exit 1"
	for _, c := range []struct{ name, script, want string }{
		{"list-units", fails, "listing the mw user units: exit status 1: Failed to connect to bus: No medium found"},
		{"show", "case \"$*\" in *list-units*) echo 'mw-dispatch.service loaded'; exit 0;; esac\n" + fails,
			"asking whether the mw user units need a reload: exit status 1: Failed to connect to bus: No medium found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "systemctl")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := userunits.Systemctl{Bin: bin}.StaleUnits(context.Background())
			if err == nil || err.Error() != c.want {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Errorf("%v should unwrap to the exit error", err)
			}
		})
	}
}
