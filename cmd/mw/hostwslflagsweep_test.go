package main

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	millwright "github.com/Jonathan-A-White/millwright"
)

// The watcher sweeps what WSL leaves in the owner's %TEMP% and removes the old
// tasks it replaces (mw-6ww.185.41): on 2026-12-13 the desktop's C: filled with
// swap.vhdx files of 8 GB, one per unclean WSL start, and WSL froze.

func TestWSLFlagWatchScriptNamesWhatItSweepsAndTheOldTasks(t *testing.T) {
	s := millwright.WSLFlagWatch
	for _, want := range []string{"swap.vhdx", "wsl-crashes", "*.dmp", "-TempRoot", "temp swept",
		"millwright-restart-wsl", "Start WSL (millwright)", "millwright-wsl-keeper", "millwright-wsl-watchdog"} {
		if !strings.Contains(s, want) {
			t.Errorf("the watcher script lacks %q", want)
		}
	}
}

// sweepFixture runs the watcher's tick dry run over a fake %TEMP% that the
// Windows PowerShell itself builds and removes, and prints the dry run's lines,
// then 'LEFT <path>' for each file or folder still there. The tree:
//
//	AAAAAAAA-...\swap.vhdx   1 MiB, closed: removed with its folder
//	BBBBBBBB-...\swap.vhdx   2 MiB, held open (no sharing): kept
//	CCCCCCCC-...\swap.vhdx   4 MiB, closed, and beside note.txt: file removed, folder kept
//	not-a-guid\swap.vhdx     8 MiB: not WSL's folder, kept
//	wsl-crashes\old.dmp      16 KiB, 8 days old: removed
//	wsl-crashes\new.dmp      16 KiB, 6 days old: kept
//	wsl-crashes\old.txt      8 days old, not a dump: kept
func sweepFixture(t *testing.T, extra string) (lines []string, left map[string]bool) {
	t.Helper()
	if _, err := os.Stat(windowsPowerShell); err != nil {
		t.Skip("no Windows PowerShell on this host")
	}
	const setup = `
$root = Join-Path $env:TEMP ('mw-sweep-test-' + [guid]::NewGuid().ToString('N'))
function Put($rel, $bytes, $daysOld) {
    $p = Join-Path $root $rel
    New-Item -ItemType Directory -Force (Split-Path $p) | Out-Null
    [IO.File]::WriteAllBytes($p, (New-Object byte[] $bytes))
    if ($daysOld) { (Get-Item $p).LastWriteTime = (Get-Date).AddDays(-$daysOld) }
}
Put 'AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA\swap.vhdx' 1048576 0
Put 'BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB\swap.vhdx' 2097152 0
Put 'CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC\swap.vhdx' 4194304 0
Put 'CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC\note.txt' 10 0
Put 'not-a-guid\swap.vhdx' 8388608 0
Put 'wsl-crashes\old.dmp' 16384 8
Put 'wsl-crashes\new.dmp' 16384 6
Put 'wsl-crashes\old.txt' 100 8
$held = [IO.File]::Open((Join-Path $root 'BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB\swap.vhdx'), 'Open', 'ReadWrite', 'None')
try {
`
	const teardown = `
} finally {
    $held.Close()
    foreach ($f in Get-ChildItem -Recurse -Force $root) { "LEFT " + $f.FullName.Substring($root.Length + 1) }
    Remove-Item -Recurse -Force $root
}
`
	run := `$t=[Console]::In.ReadToEnd();` + setup +
		`& ([scriptblock]::Create($t)) -DryRun -LxssRoot ` + noLxssRoot + ` -TempRoot $root ` + extra + teardown
	cmd := exec.Command(windowsPowerShell, "-NoProfile", "-NonInteractive", "-Command", run)
	cmd.Stdin = strings.NewReader(millwright.WSLFlagWatch)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("the dry run failed: %v\n%s\n%s", err, out.String(), errOut.String())
	}
	if errOut.Len() > 0 {
		t.Errorf("the dry run wrote to stderr:\n%s", errOut.String())
	}
	left = map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(out.String(), "\r", ""), "\n") {
		if rel, ok := strings.CutPrefix(l, "LEFT "); ok {
			left[rel] = true
		} else if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, left
}

var sweptRe = regexp.MustCompile(`^act \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ temp swept: freed (\d+) bytes`)

func TestWSLFlagWatchSweepsClosedSwapFilesAndOldDumpsAndKeepsAnOpenSwapFile(t *testing.T) {
	lines, left := sweepFixture(t, "-Assume running -Ticks 1")
	text := strings.Join(lines, "\n")
	for _, gone := range []string{
		`AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA\swap.vhdx`,
		`AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA`, // its folder is empty, so it goes
		`CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC\swap.vhdx`,
		`wsl-crashes\old.dmp`,
	} {
		if left[gone] {
			t.Errorf("%s should have been removed:\n%s", gone, text)
		}
	}
	for _, kept := range []string{
		`BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB\swap.vhdx`, // held open by a running WSL
		`CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC\note.txt`,
		`CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC`, // not empty
		`not-a-guid\swap.vhdx`,
		`wsl-crashes\new.dmp`,
		`wsl-crashes\old.txt`,
	} {
		if !left[kept] {
			t.Errorf("%s should have been kept:\n%s", kept, text)
		}
	}
	var acts []string
	for _, l := range lines {
		if strings.Contains(l, "temp swept") {
			acts = append(acts, l)
		}
	}
	if len(acts) != 1 {
		t.Fatalf("expected one windows-acts line for the sweep, got %d:\n%s", len(acts), text)
	}
	m := sweptRe.FindStringSubmatch(acts[0])
	if m == nil {
		t.Fatalf("expected 'temp swept: freed <N> bytes ...', got %q", acts[0])
	}
	// 1 MiB + 4 MiB of swap and one 16 KiB dump
	if n, _ := strconv.Atoi(m[1]); n != 1048576+4194304+16384 {
		t.Errorf("expected %d bytes freed, got %s: %q", 1048576+4194304+16384, m[1], acts[0])
	}
}

func TestWSLFlagWatchSweepSaysNothingOnTheTickAfterItFreedWhatItCould(t *testing.T) {
	lines, _ := sweepFixture(t, "-Assume running -Ticks 2")
	var n int
	for _, l := range lines {
		if strings.Contains(l, "temp swept") {
			n++
		}
	}
	// the held file stays on the second tick too, and is not an act: nothing was freed
	if n != 1 {
		t.Errorf("expected the sweep's act once in two ticks, got %d:\n%s", n, strings.Join(lines, "\n"))
	}
}

func TestWSLFlagWatchSweepsEvenWhenWSLWillNotStart(t *testing.T) {
	// a full C: is what keeps WSL from starting, so the sweep comes before the tick asks anything of WSL
	lines, left := sweepFixture(t, "-Assume hung -Ticks 1")
	if left[`AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA\swap.vhdx`] {
		t.Errorf("a closed swap file should be removed although WSL does not answer:\n%s", strings.Join(lines, "\n"))
	}
}

func TestWSLFlagWatchDryRunRemovesTheOldTasksAfterAGoodTickOnly(t *testing.T) {
	old := []string{"millwright-restart-wsl", "Start WSL (millwright)", "millwright-wsl-keeper", "millwright-wsl-watchdog"}
	good := strings.Join(runWatchDryRun(t, "-Assume running -Ticks 1"), "\n")
	for _, name := range old {
		if !strings.Contains(good, "DRYRUN unregister task "+name) {
			t.Errorf("after a good tick, expected the old task %q unregistered:\n%s", name, good)
		}
	}
	if strings.Contains(good, "millwright-wsl-flag-watch") {
		t.Errorf("the watcher must never unregister itself:\n%s", good)
	}
	// a tick that did not reach WSL is not a good tick
	bad := strings.Join(runWatchDryRun(t, "-Assume hung -Ticks 1"), "\n")
	if strings.Contains(bad, "DRYRUN unregister") {
		t.Errorf("no old task may be removed before a good tick:\n%s", bad)
	}
}
