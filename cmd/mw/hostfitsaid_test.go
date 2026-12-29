package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHostFitSaysWhatSystemctlSaid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for systemctl is a shell script")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'Failed to connect to bus: No medium found' >&2\necho 'a second line' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, unitErr := hostFitProbes{}.Unit(context.Background(), "mw-dispatch")
	_, fstrimErr := hostFitProbes{}.FstrimLastRun(context.Background())
	for _, c := range []struct {
		probe string
		err   error
		want  string
	}{
		{"Unit", unitErr, "systemctl --user is-enabled mw-dispatch.timer: exit status 1: Failed to connect to bus: No medium found"},
		{"FstrimLastRun", fstrimErr, "systemctl show fstrim.timer: exit status 1: Failed to connect to bus: No medium found"},
	} {
		if c.err == nil || c.err.Error() != c.want {
			t.Errorf("%s: err = %v, want %q", c.probe, c.err, c.want)
			continue
		}
		var exitErr *exec.ExitError
		if !errors.As(c.err, &exitErr) || strings.Contains(c.err.Error(), "second line") {
			t.Errorf("%s: %v should unwrap to the exit error and hold the first line alone", c.probe, c.err)
		}
	}
}
