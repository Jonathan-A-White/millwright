package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestSSHKeepaliveIsTheTwoOptionsAndIsFreshEachTime(t *testing.T) {
	got := strings.Join(application.SSHKeepalive(), " ")
	if want := "-o ServerAliveInterval=15 -o ServerAliveCountMax=3"; got != want {
		t.Fatalf("SSHKeepalive() = %q, want %q", got, want)
	}
	first := application.SSHKeepalive()
	first[1] = "changed"
	if again := application.SSHKeepalive(); again[1] != "ServerAliveInterval=15" {
		t.Fatalf("SSHKeepalive() shares its slice: %v", again)
	}
}
