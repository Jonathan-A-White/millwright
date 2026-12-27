package contrib_test

// Every test here that runs a script or a program does it under a deadline, so
// a child that never exits fails its test in seconds, with what it printed,
// instead of holding the package until go test's own timeout (mw-gq6.700: a
// mail-wait child ran the real `mw events wait` and three gates were refused
// at 10 and 20 minutes).

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

const (
	// scriptDeadline is how long a script a contrib test runs may take. The
	// slowest (the scorer's and the bootstrap's own tests) end well inside it.
	scriptDeadline = 60 * time.Second
	// pipeGrace is how long, after the deadline kills the child, a grandchild
	// that still holds its output pipe is waited for before the pipe is cut.
	pipeGrace = 2 * time.Second
	// settleBudget is how long a test waits for a process to start, end or
	// show something. A wait that succeeds ends at once, so the budget costs
	// nothing on a calm host; it is long because on a host at load 60 of 20
	// cores (mw-gq6.715) a freshly forked process can take seconds to run its
	// first instruction, and a wait of a fixed few seconds then judges the
	// host, not the script.
	settleBudget = 30 * time.Second
)

// command is exec.Command for a test: killed at scriptDeadline, and its output
// pipes cut pipeGrace later, so CombinedOutput and Run return with what was
// printed rather than waiting on a grandchild.
func command(t testing.TB, name string, args ...string) *exec.Cmd {
	t.Helper()
	return commandWithin(t, scriptDeadline, name, args...)
}

// commandWithin is command with a deadline of the caller's choosing.
func commandWithin(t testing.TB, deadline time.Duration, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = pipeGrace
	return cmd
}

// watchedOutput is a command's output that says when "partial" has been
// printed to it. exec writes it from one goroutine (give it as both Stdout and
// Stderr), and got is read only after Wait has returned.
type watchedOutput struct {
	got  strings.Builder
	seen chan struct{} // closed once got holds "partial"
	done bool
}

func (w *watchedOutput) Write(p []byte) (int, error) {
	w.got.Write(p)
	if !w.done && strings.Contains(w.got.String(), "partial") {
		w.done = true
		close(w.seen)
	}
	return len(p), nil
}

func TestACommandWhoseChildHangsFailsAtItsDeadlineWithItsOutput(t *testing.T) {
	// The child leaves a grandchild holding the output pipe, prints and sleeps:
	// the two ways a Wait can last forever. The grandchild is first, so that it
	// holds the pipe by the time the print is seen. The sleeps outlast the hang
	// guard: a command that waited for them would be ended by it.
	const hung = "sleep 300 & echo partial; sleep 300"

	// The deadline ends the child. Nothing is asked of what it printed: on a
	// loaded host sh may not have started by then.
	// a real-time wait: the 1 s deadline is the subject
	atDeadline := commandWithin(t, time.Second, "sh", "-c", hung)
	err := hangguard.Call(t, "the run ended at its deadline", func() error {
		_, err := atDeadline.CombinedOutput()
		return err
	})
	if err == nil {
		t.Fatal("a child killed at its deadline reported success")
	}

	// What it had printed is kept. The child is ended as its deadline ends it,
	// by cmd.Cancel, once it has been seen to print: no deadline guesses how
	// soon that is.
	cmd := command(t, "sh", "-c", hung)
	out := &watchedOutput{seen: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-out.seen:
	case <-time.After(settleBudget):
		t.Fatalf("the child was not seen to print in %s", settleBudget)
	}
	if err := cmd.Cancel(); err != nil {
		t.Fatalf("ending the child: %v", err)
	}
	if err := hangguard.Call(t, "the wait for the ended child", cmd.Wait); err == nil {
		t.Fatal("a killed child reported success")
	}
	if got := out.got.String(); !strings.Contains(got, "partial") {
		t.Fatalf("the hung child's output was lost: %q", got)
	}
}
