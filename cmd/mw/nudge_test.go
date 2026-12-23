package main

import (
	"bufio"
	"os/exec"
	"testing"
)

// The quiet alarm reads a part's, the changed specs' and the whole check's gate's
// run records through one liveness reading: a specs worker's command line names
// --specs-worker and the gate's --gate-worker, not --part-worker (mw-gq6.2130,
// mw-gq6.2140).
func TestQuietAlarmCountsEveryCheckWorkerAsAlive(t *testing.T) {
	t.Parallel()
	for flag, alive := range map[string]bool{
		"--part-worker":  true,
		"--specs-worker": true,
		"--gate-worker":  true,
		"--status":       false,
	} {
		// A shell that waits on its stdin, with the flag in its command line.
		// It says it is up once it is: /proc may show no command line for an
		// instant after Start returns.
		cmd := exec.Command("sh", "-c", "echo up; read line; :", "mw", "check", "mw-x", flag)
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

		if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
			t.Fatalf("waiting for the process: %v", err)
		}

		if got := quietAlarmAlive(cmd.Process.Pid); got != alive {
			t.Errorf("a live process given %s: alive %v, want %v", flag, got, alive)
		}
	}
}
