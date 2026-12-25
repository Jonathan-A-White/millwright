package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// parseErrorsOfPaste hands text to Windows PowerShell's own parser (powershell.exe,
// 5.1) and returns what it refuses, one error per line, "" when the text is whole.
// The text goes in a file with a byte-order mark, so the parser reads it as
// UTF-8 whatever the console's code page; nothing is run and nothing is
// written beside the temporary file. An error returned is a parse that did not
// happen, never a parse fault: a start that did not answer (it exited non-zero,
// or printed no PARSED) is tried once more, as a Windows program can fail to
// start on a loaded host (mw-gq6.2191), and the error holds what both printed.
func parseErrorsOfPaste(ps, text string) (string, error) {
	dir, err := os.MkdirTemp("", "mwpaste")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "paste.ps1")
	if err := os.WriteFile(file, append([]byte{0xEF, 0xBB, 0xBF}, text...), 0o600); err != nil {
		return "", err
	}
	got, first := parseOnce(ps, file)
	if first == nil {
		return got, nil
	}
	got, second := parseOnce(ps, file)
	if second == nil {
		return got, nil
	}
	return "", fmt.Errorf("two starts did not answer\nfirst: %w\nsecond: %w", first, second)
}

// parseOnce is one start of the parser on file. A refused paste is an answer:
// the parser prints its errors after PARSED and exits 0.
func parseOnce(ps, file string) (string, error) {
	const parse = `$e=$null;$t=$null;[void][System.Management.Automation.Language.Parser]::ParseFile($env:MW_PS1,[ref]$t,[ref]$e);` +
		`'PARSED';foreach($x in $e){ '{0}:{1}: {2}' -f $x.Extent.StartLineNumber,$x.Extent.StartColumnNumber,$x.Message }`
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", parse)
	// WSLENV's /p turns the Linux path into the Windows one on its way in.
	cmd.Env = append(os.Environ(), "MW_PS1="+file, "WSLENV=MW_PS1/p:"+os.Getenv("WSLENV"))
	out, err := cmd.CombinedOutput()
	got := strings.TrimSpace(strings.ReplaceAll(string(out), "\r", ""))
	if err != nil {
		return "", fmt.Errorf("%w, having printed: %s", err, got)
	}
	if got != "PARSED" && !strings.HasPrefix(got, "PARSED\n") {
		return "", fmt.Errorf("the parser did not answer, having printed: %s", got)
	}
	return strings.TrimSpace(strings.TrimPrefix(got, "PARSED")), nil
}

// TestPrintedPastesParse runs every paste mw prints for a Windows PowerShell
// through that PowerShell's own parser. The pastes were checked by matching
// strings, so a parse fault in one (mw-6ww.185.18: "$want: begin" is a drive
// reference to 5.1) went unseen until the Governor pasted it. Skipped where
// there is no powershell.exe, as on a cloud host: it runs on the Laptop.
func TestPrintedPastesParse(t *testing.T) {
	ps := powerShellExe()
	if ps == "" {
		t.Skip("powershell.exe is not on this host (not on the PATH, not under /mnt/c): the parse of the printed pastes is not run here")
	}
	// The parser must refuse what it should, or an empty answer proves nothing.
	if got, err := parseErrorsOfPaste(ps, `Write-Host "$want: begin"`); err != nil {
		t.Skipf("powershell.exe is not usable here: %v", err)
	} else if got == "" {
		t.Fatal(`the parser accepted "$want: begin", which Windows PowerShell 5.1 refuses: this test reads nothing`)
	}

	hostTrimStates(t, "laptop", map[string]string{"laptop": "lacks-dropin"})
	giveWayPinned(t)
	pastes := map[string]string{"the WSL trim line (doctor.WSLTrimPowerShellLine)": doctor.WSLTrimPowerShellLine()}
	for _, args := range hostPasteCommands {
		name := "mw " + strings.Join(args, " ")
		out, err := runMw(t, args...)
		if err != nil {
			t.Errorf("%s failed: %v\n%.300s", name, err, out)
			continue
		}
		for i, block := range hostPasteBlocks(out) {
			pastes[name+" (paste "+string(rune('1'+i))+")"] = block
		}
	}
	for name, text := range pastes {
		got, err := parseErrorsOfPaste(ps, text)
		if err != nil {
			t.Errorf("%s: the parse did not run: %v", name, err)
			continue
		}
		if got != "" {
			t.Errorf("Windows PowerShell refuses %s (line:column: message):\n%s\n%.300s", name, got, text)
		}
	}
}

// standInPowerShell is a program in powershell.exe's place: its first start runs
// the shell lines first, every later one the lines then. starts says how often
// it was started. Holding ForkLock over the write keeps a parallel test's fork
// from leaving the script "text file busy".
func standInPowerShell(t *testing.T, first, then string) (ps string, starts func() int) {
	t.Helper()
	dir := t.TempDir()
	ps, log := filepath.Join(dir, "powershell"), filepath.Join(dir, "starts")
	script := "#!/bin/sh\necho start >>'" + log + "'\nif [ $(($(wc -l <'" + log + "'))) -eq 1 ]; then\n" +
		first + "\nelse\n" + then + "\nfi\n"
	syscall.ForkLock.RLock()
	err := os.WriteFile(ps, []byte(script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return ps, func() int {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "start")
	}
}

// mw-gq6.2191: one start of powershell.exe that exited 1 on a loaded host turned
// the suite red, and what it had printed was dropped.
func TestOneFailedStartOfPowerShellIsTriedAgain(t *testing.T) {
	const parsed = `printf 'PARSED\r\n'`
	for name, first := range map[string]string{
		"exit 1":              "echo busy; exit 1",
		"exit 1 after PARSED": parsed + "; exit 1",
		"exit 0 and no PARSED in what it printed": "echo busy",
	} {
		t.Run(name, func(t *testing.T) {
			ps, starts := standInPowerShell(t, first, parsed)
			got, err := parseErrorsOfPaste(ps, "Get-Date")
			if err != nil || got != "" {
				t.Errorf("got %q, %v; want a pass", got, err)
			}
			if n := starts(); n != 2 {
				t.Errorf("started %d times, want 2", n)
			}
		})
	}
}

func TestTwoFailedStartsOfPowerShellGiveBothOutputs(t *testing.T) {
	ps, starts := standInPowerShell(t, "echo first-out; exit 1", "echo second-out >&2; exit 1")
	got, err := parseErrorsOfPaste(ps, "Get-Date")
	if err == nil {
		t.Fatalf("got %q and no error", got)
	}
	for _, want := range []string{"first-out", "second-out", "exit status 1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not hold %q: %v", want, err)
		}
	}
	if n := starts(); n != 2 {
		t.Errorf("started %d times, want 2", n)
	}
}

func TestARefusedPasteIsGivenBackAtTheFirstAnswer(t *testing.T) {
	ps, starts := standInPowerShell(t, `printf 'PARSED\r\n1:13: bad variable\r\n'`, `printf 'PARSED\r\n'`)
	got, err := parseErrorsOfPaste(ps, "Get-Date")
	if err != nil || got != "1:13: bad variable" {
		t.Errorf("got %q, %v; want the parse error", got, err)
	}
	if n := starts(); n != 1 {
		t.Errorf("started %d times, want 1", n)
	}
}
