// Package boundcmdtest is how a test shows that a call of an outside program
// returns although a child that program left still holds its output
// (mw-gq6.2339).
package boundcmdtest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// within is how long a call may take once its program has left a child.
const within = 15 * time.Second

// Case is one call of an outside program.
type Case struct {
	// Name is the program's file name; empty is "program".
	Name string
	// Says is a shell line the program runs before it leaves its child, for a
	// call that reads what the program printed.
	Says string
	// Setup puts program in the outside program's place and returns the call.
	// The call's error is nil when it read the program as having succeeded.
	Setup func(t *testing.T, program string) func(context.Context) error
	// ChildLives says that a cancel leaves the program's child alive.
	ChildLives bool
}

// LeavesAChild makes the call twice, as two subtests: with a program that exits
// with status 0 and leaves a child holding its output, and with one that waits
// on that child until the call is cancelled. Either way the call must return
// within 15 seconds. A program that ended by itself succeeded and its child is
// left alone; a cancel ends the child too, unless the case says it lives.
func LeavesAChild(t *testing.T, c Case) {
	t.Helper()
	t.Run("exits", func(t *testing.T) {
		err, child := c.run(t, "exit 0", false)
		if err != nil {
			t.Errorf("the program exited 0, and the call failed: %v", err)
		}
		if !alive(child) {
			t.Errorf("the child %d of a program that ended by itself was ended", child)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		_, child := c.run(t, "wait", true)
		switch {
		case c.ChildLives && !alive(child):
			t.Errorf("the cancel ended the child %d, which must outlive the program", child)
		case !c.ChildLives && !gone(child):
			t.Errorf("the child %d is still alive after the cancel", child)
		}
	})
}

// run makes the call with a program whose last line is end, cancels it once the
// child is there when cancel says so, and returns the call's error and the
// child. The program leaves a child at its first start only, for a call that
// starts it more than once.
func (c Case) run(t *testing.T, end string, cancel bool) (error, int) {
	t.Helper()
	dir := t.TempDir()
	name := c.Name
	if name == "" {
		name = "program"
	}
	program, pidFile := filepath.Join(dir, name), filepath.Join(dir, "child.pid")
	script := fmt.Sprintf("#!/bin/sh\n[ -e '%[1]s' ] && exit 0\n%[2]s\nsleep 60 &\necho $! >'%[1]s.new' && mv '%[1]s.new' '%[1]s'\n%[3]s\n",
		pidFile, c.Says, end)
	// Holding ForkLock over the write keeps a parallel test's fork from
	// leaving the script "text file busy".
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte(script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child := readPID(pidFile); child > 0 {
			_ = syscall.Kill(child, syscall.SIGKILL)
		}
	})

	call := c.Setup(t, program)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- call(ctx) }()

	ticks := time.NewTicker(10 * time.Millisecond)
	defer ticks.Stop()
	var child int
	for child == 0 {
		select {
		case err := <-done:
			if child = readPID(pidFile); child == 0 {
				t.Fatalf("the call returned before the program left a child: %v", err)
			}
			return err, child
		case <-ticks.C:
			child = readPID(pidFile)
		}
	}
	if cancel {
		stop()
	}
	select {
	case err := <-done:
		return err, child
	case <-time.After(within):
		t.Fatalf("the call had not returned %s after its program left a child holding its output", within)
		return nil, child
	}
}

func readPID(file string) int {
	text, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
	return pid
}

// alive says whether pid is a process that has not ended.
func alive(pid int) bool {
	text, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, after, _ := strings.Cut(string(text), ") ")
	return after != "" && after[0] != 'Z' && after[0] != 'X'
}

// gone waits for a killed process to end.
func gone(pid int) bool {
	ticks := time.NewTicker(10 * time.Millisecond)
	defer ticks.Stop()
	for tries := 0; tries < 500; tries++ {
		if !alive(pid) {
			return true
		}
		<-ticks.C
	}
	return false
}

// CancelledWhileRunning makes the call with a program that runs says, a shell
// line, then waits to be killed, cancels it once the program is waiting, and
// returns the call's error. setup puts program in the outside program's place.
func CancelledWhileRunning(t *testing.T, says string, setup func(program string) func(context.Context) error) error {
	t.Helper()
	dir := t.TempDir()
	program, mark := filepath.Join(dir, "program"), filepath.Join(dir, "running")
	script := fmt.Sprintf("#!/bin/sh\n%s\n: >'%s'\nexec sleep 60\n", says, mark)
	// As in Case.run: no fork may hold the script open for writing.
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte(script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	call := setup(program)
	done := make(chan error, 1)
	go func() { done <- call(ctx) }()

	ticks := time.NewTicker(10 * time.Millisecond)
	defer ticks.Stop()
	for {
		select {
		case err := <-done:
			if ctx.Err() == nil {
				t.Fatalf("the call returned before it was cancelled: %v", err)
			}
			return err
		case <-ticks.C:
			if _, err := os.Stat(mark); err == nil {
				stop()
			}
		}
	}
}
