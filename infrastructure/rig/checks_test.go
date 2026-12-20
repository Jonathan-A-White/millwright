package rig_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

func TestARigsTestsAreWhateverTheHostWasToldTheyAre(t *testing.T) {
	checks := rig.NewChecks(rig.WithCommands(map[string]string{"millwright": "echo green"}))

	if got := checks.Command("millwright"); got != "echo green" {
		t.Errorf("expected the rig's own command, got %q", got)
	}
	if got := checks.Command("fellowship"); got != rig.DefaultCommand {
		t.Errorf("expected a rig nobody configured to be tested with %q, got %q", rig.DefaultCommand, got)
	}

	checked, err := checks.Run(context.Background(), "millwright", t.TempDir())
	if err != nil {
		t.Fatalf("running the rig's tests: %v", err)
	}
	if !checked.Passed || !strings.Contains(checked.Output, "green") {
		t.Errorf("expected a passing run with its output, got %+v", checked)
	}
}

func TestTestsThatFailAreAnAnswerAndNotAFailure(t *testing.T) {
	checks := rig.NewChecks(rig.WithCommand("echo '--- FAIL: TestSomething'; exit 1"))

	checked, err := checks.Run(context.Background(), "millwright", t.TempDir())
	if err != nil {
		t.Fatalf("expected a failing test run to be reported, not to fail the run: %v", err)
	}
	switch {
	case checked.Passed:
		t.Error("expected the run not to have passed")
	case !strings.Contains(checked.Tail(5), "--- FAIL"):
		t.Errorf("expected the output to be kept, got %q", checked.Output)
	case checked.Command != "echo '--- FAIL: TestSomething'; exit 1":
		t.Errorf("expected the command to be reported so a person can run it, got %q", checked.Command)
	}
}

func TestTestsThatCannotBeRunAtAllAreAFailure(t *testing.T) {
	if _, err := rig.NewChecks().Run(context.Background(), "millwright", "/no/such/worktree"); err == nil {
		t.Error("expected a worktree that is not there to fail the run rather than count as red")
	}
	if _, err := rig.NewChecks().Run(context.Background(), "millwright", ""); err == nil {
		t.Error("expected running the tests nowhere to be refused")
	}
}

func TestACommandTheShellCouldNotFindIsNotARedTest(t *testing.T) {
	for _, code := range []string{"126", "127"} {
		checks := rig.NewChecks(rig.WithCommand("echo 'make: go: No such file or directory'; exit " + code))

		checked, err := checks.Run(context.Background(), "millwright", t.TempDir())
		if err != nil {
			t.Fatalf("exit %s: expected the run to be reported, not to fail: %v", code, err)
		}
		switch {
		case checked.Passed:
			t.Errorf("exit %s: expected the run not to have passed", code)
		case !checked.NotRun:
			t.Errorf("exit %s: expected the run to be reported as one that could not be made, got %+v", code, checked)
		case !strings.Contains(checked.Tail(5), "No such file or directory"):
			t.Errorf("exit %s: expected the command's own output to be kept, got %q", code, checked.Output)
		}
	}
}

func TestATestThatExitsWithAnyOtherCodeHasRun(t *testing.T) {
	checked, err := rig.NewChecks(rig.WithCommand("exit 2")).Run(context.Background(), "millwright", t.TempDir())
	if err != nil {
		t.Fatalf("running the rig's tests: %v", err)
	}
	if checked.Passed || checked.NotRun {
		t.Errorf("expected a red run that did run, got %+v", checked)
	}
}

// A rig's own tests are not a sync: the low-speed limit that ends a stalled
// vault fetch belongs to the vault's git runner alone, and giving it to a
// rig's build or test command as well would fail a slow but healthy build
// that happens to write output slowly to git (a large checkout, say).
func TestARigsTestsDoNotCarryTheVaultsLowSpeedLimit(t *testing.T) {
	checks := rig.NewChecks(rig.WithCommand(`echo "limit=$GIT_HTTP_LOW_SPEED_LIMIT time=$GIT_HTTP_LOW_SPEED_TIME"`))

	checked, err := checks.Run(context.Background(), "millwright", t.TempDir())
	if err != nil {
		t.Fatalf("running the rig's tests: %v", err)
	}
	if want := "limit= time=\n"; checked.Output != want {
		t.Fatalf("expected a rig's own command to see no low-speed limit, got %q", checked.Output)
	}
}

// TestTheGateRunsUnderTheNiceItIsGiven: mw next's gate is a Builder's tests in
// all but name, and runs behind the mill's work just as the session did
// (mw-gq6.312). The command reads its own niceness back.
func TestTheGateRunsUnderTheNiceItIsGiven(t *testing.T) {
	base := niceOf(t, rig.NewChecks(rig.WithCommand("nice")))
	niced := niceOf(t, rig.NewChecks(rig.WithCommand("nice"), rig.WithNice(7)))
	if niced != base+7 && niced != 19 {
		t.Errorf("expected the gate to run %d nicer than %d, got %d", 7, base, niced)
	}
	if off := niceOf(t, rig.NewChecks(rig.WithCommand("nice"), rig.WithNice(0))); off != base {
		t.Errorf("expected a nice of 0 to leave the gate at %d, got %d", base, off)
	}
}

func niceOf(t *testing.T, checks *rig.Checks) int {
	t.Helper()
	checked, err := checks.Run(context.Background(), "millwright", t.TempDir())
	if err != nil || !checked.Passed {
		t.Fatalf("running nice: %v %+v", err, checked)
	}
	n, err := strconv.Atoi(strings.TrimSpace(checked.Output))
	if err != nil {
		t.Fatalf("expected the command to print its niceness, got %q", checked.Output)
	}
	return n
}

// TestTheGateRunsWithTheWorkerLimitItIsGiven: the gate's tests start no more
// workers than the host's builder_jobs allows (mw-gq6.399); with none given the
// command sees the environment it was started in.
func TestTheGateRunsWithTheWorkerLimitItIsGiven(t *testing.T) {
	t.Setenv("JOBS", "")
	t.Setenv("GOMAXPROCS", "")
	t.Setenv("VITEST_MAX_WORKERS", "")
	command := `echo "$JOBS $GOMAXPROCS $VITEST_MAX_WORKERS"`
	for jobs, want := range map[int]string{3: "3 3 3", 0: "  "} {
		checked, err := rig.NewChecks(rig.WithCommand(command), rig.WithJobs(jobs)).Run(context.Background(), "millwright", t.TempDir())
		if err != nil || !checked.Passed {
			t.Fatalf("running the command: %v %+v", err, checked)
		}
		if got := strings.TrimSuffix(checked.Output, "\n"); got != want {
			t.Errorf("with %d jobs the command saw %q, want %q", jobs, got, want)
		}
	}
}

// pidFrom waits for the command to write the pid of the child it started in a
// process group of its own, and reads it.
func pidFrom(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(hangguard.Bound)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the command never wrote %s", path)
	return 0
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// TestACancelledCheckLetsItsCommandStopWhatItStarted: a check that is cancelled
// is told to stop (SIGTERM to its group) before it is killed, so a command like
// Playwright can stop the webServer it started in a process group of its own
// (mw-gq6.410). The command here is that Playwright: a child in its own group,
// which the command stops on TERM. Killed outright, the child would be left running.
func TestACancelledCheckLetsItsCommandStopWhatItStarted(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "server.pid")
	command := `setsid sh -c 'echo $$ > "$1"; exec sleep 300' sh "` + pidfile + `" &
child=$!
trap 'kill $child; wait $child; exit 0' TERM
while :; do sleep 0.1; done`

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := rig.NewChecks(rig.WithCommand(command)).Run(ctx, "millwright", t.TempDir())
		done <- err
	}()

	pid := pidFrom(t, pidfile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the cancelled check never returned")
	}
	if alive(pid) {
		t.Errorf("expected the child in its own process group to have been stopped by the time the check returned, pid %d is still running", pid)
	}
}

// TestACancelledCheckThatIgnoresTermIsKilledAfterTheGrace: the TERM is a request;
// a group that ignores it is killed once the grace is up, and the check returns.
func TestACancelledCheckThatIgnoresTermIsKilledAfterTheGrace(t *testing.T) {
	rig.SetTermGraceForTest(t, time.Second)
	pidfile := filepath.Join(t.TempDir(), "stubborn.pid")
	command := `trap '' TERM
echo $$ > "` + pidfile + `"
while :; do sleep 0.1; done`

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		err     error
		elapsed time.Duration
	}
	done := make(chan result, 1)
	go func() {
		start := time.Now()
		_, err := rig.NewChecks(rig.WithCommand(command)).Run(ctx, "millwright", t.TempDir())
		done <- result{err, time.Since(start)}
	}()

	pid := pidFrom(t, pidfile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	cancelled := time.Now()
	cancel()
	select {
	case <-done:
	case <-hangguard.After():
		t.Fatal("the cancelled check never returned")
	}
	// The check returns at the hang guard if it is never killed (it ignores TERM
	// and loops): no ceiling of the host's clock tells a kill from one that never
	// came (mw-gq6.423, mw-gq6.2079). The lower bound is the grace itself.
	if took := time.Since(cancelled); took < time.Second {
		t.Errorf("expected the check to return after the 1s grace, took %s", took)
	}
	if alive(pid) {
		t.Errorf("expected the group that ignored TERM to be killed, pid %d is still running", pid)
	}
}

// gone waits, up to a bound, for pid to end: no process, or one that has died
// and waits only to be reaped.
func gone(pid int) bool {
	deadline := time.Now().Add(hangguard.Bound)
	for time.Now().Before(deadline) {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil || !alive(pid) {
			return true
		}
		if _, after, ok := strings.Cut(string(stat), ") "); ok && strings.HasPrefix(after, "Z") {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// leavesBehind is a command that starts what Playwright's webServer is (a server
// in a session of its own, which ignores TERM) and a plain background child,
// writes both pids, and goes on as rest says.
func leavesBehind(dir, rest string) string {
	return `setsid sh -c 'trap "" TERM; echo $$ > "$1"; exec sleep 600' sh "` + filepath.Join(dir, "server.pid") + `" >/dev/null 2>&1 &
sh -c 'echo $$ > "$1"; exec sleep 600' sh "` + filepath.Join(dir, "child.pid") + `" >/dev/null 2>&1 &
while [ ! -s "` + filepath.Join(dir, "server.pid") + `" ] || [ ! -s "` + filepath.Join(dir, "child.pid") + `" ]; do sleep 0.05; done
` + rest
}

// TestARunLineLeavesNothingRunningWhenItsCommandReturns: what a suite or gate
// command started is gone when the command returns, even a server in a session
// of its own that outlived its parent, as the Lampas preview server on port
// 5142 outlived the nightly suite's e2e run (mw-gq6.625).
func TestARunLineLeavesNothingRunningWhenItsCommandReturns(t *testing.T) {
	dir := t.TempDir()
	checked, err := rig.NewChecks().RunLine(context.Background(), "", dir, leavesBehind(dir, "exit 1"))
	if err != nil {
		t.Fatalf("running the command: %v", err)
	}
	if checked.Passed {
		t.Fatalf("expected the command to fail as it said, got %+v", checked)
	}
	for _, name := range []string{"server.pid", "child.pid"} {
		pid := pidFrom(t, filepath.Join(dir, name))
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		if !gone(pid) {
			t.Errorf("expected nothing the command started to be running once it returned, %s %d still is", name, pid)
		}
	}
}

// TestARunLineStoppedAtItsTimeoutLeavesNothingRunning: the same when the command
// is stopped because its context ended, and the server ignores the TERM.
func TestARunLineStoppedAtItsTimeoutLeavesNothingRunning(t *testing.T) {
	rig.SetTermGraceForTest(t, time.Second)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := rig.NewChecks().RunLine(ctx, "", dir, leavesBehind(dir, "while :; do sleep 0.1; done"))
		done <- err
	}()
	var pids []int
	for _, name := range []string{"server.pid", "child.pid"} {
		pid := pidFrom(t, filepath.Join(dir, name))
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		pids = append(pids, pid)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the stopped command never returned")
	}
	for _, pid := range pids {
		if !gone(pid) {
			t.Errorf("expected nothing the command started to be running once it was stopped, pid %d still is", pid)
		}
	}
}

// TestARunLineWhoseChildHoldsItsOutputReturnsPassedAndLeavesNothing: a child
// left running with the command's output still open, `sleep 600 &`, neither
// holds the run up nor turns a pass into an error, and is gone after it.
func TestARunLineWhoseChildHoldsItsOutputReturnsPassedAndLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "child.pid")
	checked, err := rig.NewChecks().RunLine(context.Background(), "", dir, `sleep 600 &
echo $! > "`+pidfile+`"
echo green`)
	pid := pidFrom(t, pidfile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err != nil || !checked.Passed || !strings.Contains(checked.Output, "green") {
		t.Fatalf("expected a pass that printed green, got %+v, %v", checked, err)
	}
	if !gone(pid) {
		t.Errorf("expected the child to be gone once the command returned, pid %d still runs", pid)
	}
}

// TestARigWithTimingTestsRunsItsCommandsWithTheTimingEnvironment: the command
// of a rig that names timing tests is handed MW_TIMING=skip and the globs, in
// the gate, in a part of it and in a suite; a rig without the key is handed none.
func TestARigWithTimingTestsRunsItsCommandsWithTheTimingEnvironment(t *testing.T) {
	const printEnv = `env | grep '^MW_TIMING' | sort`
	checks := rig.NewChecks(
		rig.WithCommand(printEnv),
		rig.WithTimingTests(map[string][]string{"lampas": {"tests/timing/**", "**/*.timing.test.ts"}}))

	checked, err := checks.Run(context.Background(), "lampas", t.TempDir())
	if err != nil {
		t.Fatalf("running the rig's tests: %v", err)
	}
	want := "MW_TIMING=skip\nMW_TIMING_TESTS=tests/timing/**,**/*.timing.test.ts\n"
	if checked.Output != want {
		t.Errorf("a rig with timing tests printed %q, want %q", checked.Output, want)
	}

	// A part of the gate and a suite phase run through RunLine with their rig.
	if line, err := checks.RunLine(context.Background(), "lampas", t.TempDir(), printEnv); err != nil || line.Output != want {
		t.Errorf("RunLine for the rig printed %q, %v; want %q", line.Output, err, want)
	}

	checked, err = checks.Run(context.Background(), "spell-forge", t.TempDir())
	if err != nil {
		t.Fatalf("running the other rig's tests: %v", err)
	}
	if checked.Output != "" {
		t.Errorf("a rig without timing tests printed %q, want nothing", checked.Output)
	}
}

func TestDataScopeIsKnownForTheRigsThatHaveOneAndNoOther(t *testing.T) {
	checks := rig.NewChecks(rig.WithDataScope(map[string]application.DataScope{
		"lampas":    {Paths: []string{"data/**"}, Command: "npm run check:data"},
		"nopaths":   {Command: "true"},
		"nocommand": {Paths: []string{"data/**"}},
	}))
	if scope, ok := checks.DataScope("lampas"); !ok || scope.Command != "npm run check:data" || len(scope.Paths) != 1 {
		t.Errorf("expected lampas to have its data scope, got %+v, %v", scope, ok)
	}
	for _, name := range []string{"nopaths", "nocommand", "postern"} {
		if _, ok := checks.DataScope(name); ok {
			t.Errorf("expected no data scope for %s", name)
		}
	}
}
