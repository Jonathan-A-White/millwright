package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestParseBoxPanesKeepsTheRecentPanesWithTheirText(t *testing.T) {
	now := time.Date(2026, 11, 12, 20, 0, 0, 0, time.UTC)
	out := "@@PANE\tmw-a\t" + strconv.FormatInt(now.Add(-time.Hour).Unix(), 10) + "\nBun v1.4.4\nSegmentation fault\n" +
		"@@PANE\tmw-old\t" + strconv.FormatInt(now.Add(-48*time.Hour).Unix(), 10) + "\nold\n" +
		"@@PANE\tmw-b\t" + strconv.FormatInt(now.Add(-time.Minute).Unix(), 10) + "\nfine\n"
	panes := parseBoxPanes(out, now.Add(-24*time.Hour))
	if len(panes) != 2 || panes[0].Window != "mw-a" || panes[1].Window != "mw-b" {
		t.Fatalf("expected the two recent panes, got %+v", panes)
	}
	if !strings.Contains(panes[0].Text, "Segmentation fault") || strings.Contains(panes[0].Text, "old") {
		t.Errorf("expected each pane to hold its own text, got %q", panes[0].Text)
	}
}

// mw-2htewb6: both ssh calls to a box carry the keepalive, so a box that dies
// after the connection is made fails them within about a minute.
func TestBoxSSHCallsCarryTheKeepalive(t *testing.T) {
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >>" + argsFile + "; done\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	boxes := sshBoxPanes{address: func(context.Context, string) (application.CloudAddress, error) {
		return application.CloudAddress{User: "mw", Host: "10.88.0.8"}, nil
	}}
	calls := map[string]func() error{
		"IntegrityMark": func() error { _, err := boxes.IntegrityMark(context.Background(), "cloud4"); return err },
		"Panes":         func() error { _, err := boxes.Panes(context.Background(), "cloud4", time.Now()); return err },
	}
	for name, call := range calls {
		os.Remove(argsFile)
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		args, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"-o\nServerAliveInterval=15\n", "-o\nServerAliveCountMax=3\n", "-o\nConnectTimeout=10\n"} {
			if !strings.Contains(string(args), want) {
				t.Errorf("%s: ssh argv lacks %q:\n%s", name, want, args)
			}
		}
	}
}
