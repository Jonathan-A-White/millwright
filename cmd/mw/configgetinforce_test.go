package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// wholeDayWindowsCap2 is a config whose windows between them hold every minute
// of the day (12:00 to 11:00 wraps midnight, 11:00 to 12:00 is the hour left), each
// carrying cap = 2 ahead of the root key's 0. A single 00:00 to 23:59 window
// would not hold in 23:59 to 00:00, and the CLI reads the real clock.
const wholeDayWindowsCap2 = "cap = 0\n\n" +
	"[[dispatch.windows]]\nfrom = \"12:00\"\nto = \"11:00\"\ntz = \"UTC\"\ncap = 2\n\n" +
	"[[dispatch.windows]]\nfrom = \"11:00\"\nto = \"12:00\"\ntz = \"UTC\"\ncap = 2\n"

// The windows hold the minutes a single 00:00 to 23:59 window leaves out.
func TestWholeDayWindowsHoldAtTheEdgesOfMidnight(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MW_CAP", "")
	writeConfig(t, home, wholeDayWindowsCap2)
	for _, at := range []time.Time{
		time.Date(2026, 9, 18, 23, 59, 30, 0, time.UTC),
		time.Date(2026, 9, 19, 0, 0, 30, 0, time.UTC),
		time.Date(2026, 9, 18, 11, 0, 0, 0, time.UTC),
		time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC),
	} {
		got, err := config.CapAt(at)
		if err != nil || got != 2 {
			t.Errorf("at %s the window's cap 2 stands: got %d, %v", at.Format("15:04:05"), got, err)
		}
	}
}

// `mw config get cap --in-force` is what the shrink asks a host: the cap now in
// force, a window's ahead of the root key, not the root-table key alone.
func TestConfigGetCapInForceReadsAWindowAheadOfTheRootKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MW_CAP", "")
	writeConfig(t, home, wholeDayWindowsCap2)
	plain, err := runMw(t, "config", "get", "cap")
	if err != nil || strings.TrimSpace(plain) != "0" {
		t.Fatalf("the plain get is the root key, 0: got %q, %v", plain, err)
	}
	out, err := runMw(t, "config", "get", "cap", "--in-force")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out); got != "2" {
		t.Errorf("expected the window's cap 2, got %q", got)
	}
}

func TestConfigGetInForceTakesOnlyCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeConfig(t, home, "host = \"x\"\n")
	if out, err := runMw(t, "config", "get", "host", "--in-force"); err == nil {
		t.Errorf("--in-force reads the cap only, got %q", out)
	}
}
