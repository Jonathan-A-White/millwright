// Package boundcmd bounds the wait for an outside command whose output is
// collected: without a bound a child the command left, still holding the pipe,
// is waited for as long as it lives (mw-gq6.2339). An adapter keeps its own
// argv, Dir, Env and Stdin and hands the *exec.Cmd over before it starts it.
package boundcmd

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// Delay is how long a command that has ended, or been cancelled, is given to
// close its output: on a busy host a successful one can take more than a second
// (mw-gq6.1746).
const Delay = 10 * time.Second

// Group bounds cmd, made by exec.CommandContext: it runs in a process group of
// its own, the whole group is killed when the context ends, so that what it
// started underneath goes with it, and Delay bounds the wait for its output. A
// command that ends by itself leaves what it started alone.
func Group(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return Wait(cmd)
}

// Wait bounds only the wait for cmd's output, for a command that starts what
// must outlive it: a cancel ends the command alone.
func Wait(cmd *exec.Cmd) *exec.Cmd {
	cmd.WaitDelay = Delay
	return cmd
}

// Ended is the error of a bounded command's Run, Output or CombinedOutput as
// what the command itself did. exec.ErrWaitDelay is given only for a command
// that exited with status 0 while something else still held its output, so it
// is no failure: what the command printed has been read.
func Ended(err error) error {
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}
