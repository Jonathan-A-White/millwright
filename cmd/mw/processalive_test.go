package main

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

// startedShell starts a shell running script with args, its stdin a pipe that is
// closed and the shell waited for when the test ends.
func startedShell(t *testing.T, env []string, script string, args ...string) (*exec.Cmd, io.ReadCloser) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", script}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("making the pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("making the pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting the process: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	return cmd, stdout
}

// mw-gq6.2140: between fork and exec, and for an instant after, a just-started
// worker's command line does not show its flag, and it was called dead.
func TestProcessAliveOfAProcessJustStarted(t *testing.T) {
	t.Parallel()
	t.Run("asked right after Start", func(t *testing.T) {
		cmd, _ := startedShell(t, nil, "read line; :", "mw", "check", "mw-x", "--part-worker")
		if !processAlive(cmd.Process.Pid, "--part-worker") {
			t.Fatalf("expected a worker just started to be alive")
		}
	})
	// The same instant made long enough to be seen on any host: the process has
	// not yet exec'd the command line that carries the flag.
	t.Run("asked before it shows its flag", func(t *testing.T) {
		cmd, _ := startedShell(t, []string{"LAST=worker"}, `sleep 0.02; exec sh -c "read line; :" mw check mw-x --part-"$LAST"`)
		if !processAlive(cmd.Process.Pid, "--part-worker") {
			t.Fatalf("expected a worker that shows its flag a moment later to be alive")
		}
	})
}

// Looking again does not make a dead worker alive: a zombie, whose command line
// is empty for good, and a pid another program has are dead (mw-gq6.2140).
func TestProcessAliveCallsAZombieAndAnotherProgramDead(t *testing.T) {
	t.Parallel()
	t.Run("a zombie", func(t *testing.T) {
		cmd, _ := startedShell(t, nil, "read line; :", "mw", "check", "mw-x", "--part-worker")
		if err := cmd.Process.Kill(); err != nil {
			t.Fatalf("killing the process: %v", err)
		}
		// Wait until it has ended and leave it unreaped (WNOWAIT), so it stays a
		// zombie until the test ends.
		if err := unix.Waitid(unix.P_PID, cmd.Process.Pid, nil, unix.WEXITED|unix.WNOWAIT, nil); err != nil {
			t.Fatalf("waiting for the process to end: %v", err)
		}
		if processAlive(cmd.Process.Pid, "--part-worker") {
			t.Fatalf("expected a zombie to be dead")
		}
	})
	t.Run("another program", func(t *testing.T) {
		cmd, stdout := startedShell(t, nil, "echo up; read line; :", "mw", "nudge")
		if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
			t.Fatalf("waiting for the process: %v", err)
		}
		if processAlive(cmd.Process.Pid, "--part-worker") {
			t.Fatalf("expected a pid another program has to be dead")
		}
	})
}
