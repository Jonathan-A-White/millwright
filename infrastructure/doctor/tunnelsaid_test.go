package doctor_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

func TestTheTunnelProbeSaysWhatSSHSaid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for ssh is a shell script")
	}
	program := filepath.Join(t.TempDir(), "ssh-stand-in")
	script := "#!/bin/sh\necho 'mw@vps: Permission denied (publickey).' >&2\necho 'a second line' >&2\nexit 255\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	check := &doctor.Tunnel{Reach: []string{localListener(t)}, Host: "vps", SSH: program}

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell, got %s (%s)", verdict, reason)
	}
	want := "ssh vps: exit status 255: mw@vps: Permission denied (publickey)."
	if reason != want {
		t.Errorf("reason = %q, want %q", reason, want)
	}
}
