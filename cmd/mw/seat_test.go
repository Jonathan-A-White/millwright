package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// seatContext runs `mw seat context` with a config file under a fresh home
// directory, so that the transcripts it reads are the ones under that home and
// never the machine's own.
func seatContext(t *testing.T, config string, args ...string) (string, error) {
	t.Helper()
	mwConfig(t, config)
	t.Setenv("MW_HANDOFF_AT", "")
	out := &bytes.Buffer{}
	root := newRootCmd()
	root.SetOut(out)
	root.SetErr(out)
	root.SetArgs(append([]string{"seat", "context"}, args...))
	err := root.Execute()
	return strings.TrimSpace(out.String()), err
}

// aTranscript puts one assistant turn into the transcripts of dir under the
// current home directory.
func aTranscript(t *testing.T, dir, session string, tokens int) {
	t.Helper()
	root, err := claude.DefaultProjectsRoot()
	if err != nil {
		t.Fatal(err)
	}
	project := claude.ProjectDir(root, dir)
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	turn := `{"type":"assistant","message":{"usage":{"input_tokens":` + strconv.Itoa(tokens) + `}}}` + "\n"
	if err := os.WriteFile(filepath.Join(project, session+".jsonl"), []byte(turn), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSeatContextReadsTheVaultUnlessToldOtherwise(t *testing.T) {
	vault := t.TempDir()
	mwConfig(t, "vault = \""+vault+"\"\nhost = \"laptop\"\nhandoff_at = 1000\n")
	t.Setenv("MW_HANDOFF_AT", "")
	aTranscript(t, vault, "5e551011-aaaa", 1500)

	out := &bytes.Buffer{}
	root := newRootCmd()
	root.SetOut(out)
	root.SetArgs([]string{"seat", "context"})
	if err := root.Execute(); err != nil {
		t.Fatalf("mw seat context failed: %v", err)
	}
	if want := "context=1500 handoff_at=1000 handoff session=5e551011\n"; out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
}

func TestSeatContextTakesADirectoryFromTheFlag(t *testing.T) {
	// The config names no vault: with --dir it is not needed.
	dir := t.TempDir()
	mwConfig(t, "host = \"laptop\"\n")
	t.Setenv("MW_HANDOFF_AT", "")
	aTranscript(t, dir, "d1r0d1r0-aaaa", 42)

	out := &bytes.Buffer{}
	root := newRootCmd()
	root.SetOut(out)
	root.SetArgs([]string{"seat", "context", "--dir", dir})
	if err := root.Execute(); err != nil {
		t.Fatalf("mw seat context --dir failed: %v", err)
	}
	if want := "context=42 handoff_at=180000 ok session=d1r0d1r0\n"; out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
}

func TestSeatContextWithNoTranscriptNamesWhereItLooked(t *testing.T) {
	dir := t.TempDir()
	_, err := seatContext(t, "host = \"laptop\"\n", "--dir", dir)
	if err == nil {
		t.Fatal("expected an error for a directory with no transcript")
	}
	if !strings.Contains(err.Error(), filepath.Base(claude.ProjectDir("", dir))) {
		t.Fatalf("expected the error to name the project directory, got %q", err)
	}
}

func TestSeatContextNeedsAVaultOrADirectory(t *testing.T) {
	if _, err := seatContext(t, "host = \"laptop\"\n"); err == nil || !strings.Contains(err.Error(), "MW_VAULT") {
		t.Fatalf("expected the reason to say how to set the vault, got %v", err)
	}
}

// claudeSeatHome is a home whose seat starts Claude Code: a config file naming
// the vault, a vault with a Mayor charter and a handoff, and a fake claude
// first on the PATH that records its arguments, one a line, and ends.
func claudeSeatHome(t *testing.T) (seen string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux to open a window in")
	}
	home := t.TempDir()
	vault := filepath.Join(home, "vault")
	bin := filepath.Join(home, "bin")
	config := filepath.Join(home, ".config", "mw")
	seen = filepath.Join(home, "claude.seen")
	fake := "#!/bin/sh\n[ \"$1\" = --version ] && { echo '2.1.0 (Claude Code)'; exit 0; }\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> " + seen + ".tmp; done\nmv " + seen + ".tmp " + seen + "\n"
	for path, text := range map[string]string{
		filepath.Join(vault, "seats", "mayor", "charter.md"):                   "# Mayor\n",
		filepath.Join(vault, "seats", "mayor", "handoffs", "2026-10-28-00.md"): "# Handoff\n",
		filepath.Join(config, "config.toml"):                                   fmt.Sprintf("vault = %q\nhost  = \"laptop\"\ncap   = 1\n\n[rigs]\n", vault),
		filepath.Join(bin, "claude"):                                           fake,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	for _, name := range []string{"MW_VAULT", "MW_HOST", "MW_CAP"} {
		t.Setenv(name, "")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	socket := fmt.Sprintf("mw-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Setenv(TmuxSocketEnv, socket)
	t.Cleanup(func() { exec.Command("tmux", "-L", socket, "kill-server").Run() })
	return seen
}

// claudeEffortAsked runs mw seat up mayor with args and returns what the fake
// claude was given for --effort, "" when it was given none.
func claudeEffortAsked(t *testing.T, args ...string) string {
	t.Helper()
	seen := claudeSeatHome(t)
	if out, err := seatUp(t, args...); err != nil {
		t.Fatalf("mw seat up mayor %v: %v\n%s", args, err, out)
	}
	data := hangguard.Call(t, "the fake claude to be run", func() []byte {
		for {
			if data, err := os.ReadFile(seen); err == nil {
				return data
			}
			time.Sleep(50 * time.Millisecond) // a real-time wait: the fake claude runs in a tmux window
		}
	})
	words := strings.Split(string(data), "\n")
	for i, word := range words {
		if word == "--effort" && i+1 < len(words) {
			return words[i+1]
		}
	}
	return ""
}

func TestSeatUpWithNoEffortStartsAClaudeSeatAtHigh(t *testing.T) {
	if got := claudeEffortAsked(t); got != "high" {
		t.Errorf("claude was started with --effort %q, want high", got)
	}
}

func TestSeatUpStartsAClaudeSeatAtTheEffortGiven(t *testing.T) {
	if got := claudeEffortAsked(t, "--effort", "medium"); got != "medium" {
		t.Errorf("claude was started with --effort %q, want medium", got)
	}
}

func TestSeatUpHelpSaysTheDefaultEffortIsHigh(t *testing.T) {
	flag := newSeatUpCmd().Flags().Lookup("effort")
	if !strings.Contains(flag.Usage, "(default: high)") {
		t.Errorf("--effort says %q, want it to say (default: high)", flag.Usage)
	}
}
