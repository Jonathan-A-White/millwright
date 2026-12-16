package application_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2020: the whole check's gate worker was started after one read of its
// .run with no start lock, and a call that ended its wait wrote "told" over the
// .run whatever process it then named, as the part worker's did before mw-gq6.2019.
// A call that read the .run of a process lost with the host, and whose read of that
// process was slow, told the .run another call had since written for a live gate
// worker; the next call started a second worker over the first and filed the live
// worker's output as failed.
func TestTwoWholeChecksLeaveOneGateWorker(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	ctx := context.Background()
	// A gate worker was lost with the host, its .run never told.
	lost := "pid 4100\nstarted " + f.w.clock.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + "\n"
	if _, err := f.records.PutRunFile(ctx, "mw-x.1", application.CheckGateRunFileName(1), lost); err != nil {
		t.Fatal(err)
	}
	// The first read of the lost process is slow, as a loaded host's is: the call
	// that makes it is held in it until the test lets it go.
	inSlowRead := make(chan struct{})
	letGo := make(chan struct{})
	var once sync.Once
	f.starter.slowAlive = func(pid int) {
		if pid != 4100 {
			return
		}
		first := false
		once.Do(func() { first = true })
		if first {
			close(inSlowRead)
			<-letGo
		}
	}

	// The slow call read the lost process's .run and is held reading whether it lives.
	slow := make(chan error, 1)
	go func() {
		_, err := f.check()
		slow <- err
	}()
	waitFor(t, inSlowRead, "the slow call to be reading the lost process")

	// Another call finds the lost process gone and tells its .run.
	if _, err := f.check(); err == nil || !strings.Contains(err.Error(), "ended without keeping a verdict") {
		t.Fatalf("expected the lost run to be told as ended without a verdict, got %v", err)
	}

	// The next call starts the gate worker, which runs on after the call ends.
	go func() {
		<-f.gate.started
		f.w.clock.Pass(application.CheckCallBudget)
	}()
	if report, err := f.check(); err != nil || report.Waiting == "" {
		t.Fatalf("expected the call to leave its worker running, got %v\n%s", err, report)
	}
	if got := f.starter.startedCount(); got != 1 {
		t.Fatalf("expected one gate worker, %d were started", got)
	}

	// The slow call's read ends: the lost process is gone.
	close(letGo)
	select {
	case <-slow:
	case <-time.After(hangGuard):
		t.Fatal("expected the slow call to end")
	}

	// A later call arrives while the worker is alive.
	later := make(chan error, 1)
	go func() {
		_, err := f.check()
		later <- err
	}()
	// Time for the call to have gone past the start, whatever it does there.
	time.Sleep(300 * time.Millisecond)

	if live := f.starter.LiveWorkers("mw-x.1", 0); len(live) != 1 {
		t.Errorf("expected exactly one live gate worker, got pids %v (started %v)", live, f.starter.pids)
	}
	if got := f.starter.startedCount(); got != 1 {
		t.Errorf("expected one gate worker started, %d were (pids %v)", got, f.starter.pids)
	}
	if out, err := f.records.ReadRunFile(ctx, "mw-x.1", application.CheckGateFailedFileName(1, 1)); err == nil {
		t.Errorf("expected the live worker's output not to be filed as failed, got %q", out)
	}

	// The later call ends with the live worker still running, then the worker is let go.
	f.w.clock.Pass(application.CheckCallBudget)
	select {
	case err := <-later:
		if err != nil {
			t.Errorf("expected the later call to leave the live worker running, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatal("expected the later call to end")
	}
	close(f.gate.release)
	f.starter.wait()
	if f.gate.ranCount() != 1 {
		t.Errorf("expected the gate to run once, it ran %d time(s)", f.gate.ranCount())
	}
}

// mw-gq6.2023: the part's call finds a live worker by the host's list of processes
// whatever the .run says (mw-gq6.2019); the gate's did not, so a gate worker alive
// whose .run was told (by a call that read an earlier process) was started over.
func TestAGateWorkerWhoseRunWasToldIsJoinedNotStartedAgain(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	ctx := context.Background()

	// The first call starts the gate worker, which runs on after the call ends.
	go func() {
		<-f.gate.started
		f.w.clock.Pass(application.CheckCallBudget)
	}()
	if report, err := f.check(); err != nil || report.Waiting == "" {
		t.Fatalf("expected the call to leave its worker running, got %v\n%s", err, report)
	}
	if got := f.starter.startedCount(); got != 1 {
		t.Fatalf("expected one gate worker started, %d were", got)
	}
	// A call that read an earlier process told the .run while this worker lives.
	if _, err := f.records.PutRunFile(ctx, "mw-x.1", application.CheckGateRunFileName(1), "told\n"); err != nil {
		t.Fatal(err)
	}

	second := make(chan error, 1)
	go func() {
		_, err := f.check()
		second <- err
	}()
	// Time for the call to have gone past the start, whatever it does there.
	time.Sleep(300 * time.Millisecond)

	if got := f.starter.startedCount(); got != 1 {
		t.Errorf("expected the live gate worker to be joined, %d workers were started (pids %v)", got, f.starter.pids)
	}
	if live := f.starter.LiveWorkers("mw-x.1", 0); len(live) != 1 {
		t.Errorf("expected exactly one live gate worker, got pids %v", live)
	}
	if out, err := f.records.ReadRunFile(ctx, "mw-x.1", application.CheckGateFailedFileName(1, 1)); err == nil {
		t.Errorf("expected the live worker's output not to be filed as failed, got %q", out)
	}

	f.w.clock.Pass(application.CheckCallBudget)
	select {
	case err := <-second:
		if err != nil {
			t.Errorf("expected the second call to leave the live worker running, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatal("expected the second call to end")
	}
	close(f.gate.release)
	f.starter.wait()
	if f.gate.ranCount() != 1 {
		t.Errorf("expected the gate to run once, it ran %d time(s)", f.gate.ranCount())
	}
}
