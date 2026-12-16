package application_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2019: after mw-bstskmd's start lock, three workers of one part still ran
// at once on the desktop, the first two filed as .failed and never stopped. The
// lock keeps two starts apart, but each start read the part's .run as told, and
// the one writer of "told" a live worker survives is a call that ends its wait:
// it wrote "told" over the .run whatever process the .run then named. A call that
// read the .run of a process lost with the host, and whose read of that process
// was slow on a loaded host, told the .run another call had since written for a
// live worker, and the next call started a second worker over the first.
func TestThreeCallsOfOnePartOnASlowHostLeaveOneLiveWorker(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.parts.streamed = "vitest run --shard 5/6, run %d, at work\n"
	ctx := context.Background()
	// A worker of the part was lost with the host (WSL went down), its .run never
	// told and its record still running.
	lost := "pid 4100\nstarted " + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + "\n"
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartRunFileName(1, 1), lost); err != nil {
		t.Fatal(err)
	}
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartFileName(1, 1), "tip none\nrunning\n"); err != nil {
		t.Fatal(err)
	}
	// The first read of the lost process is slow, as a loaded host's is: the call
	// that makes it is held in it until the test lets it go.
	inSlowRead := make(chan struct{})
	letGo := make(chan struct{})
	var once sync.Once
	d.starter.slowAlive = func(pid int) {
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

	// The slow call: it read the lost process's .run and is held reading whether
	// that process lives.
	slow := make(chan error, 1)
	go func() { slow <- d.check(30 * time.Second) }()
	waitFor(t, inSlowRead, "the slow call to be reading the lost process")

	// Another call finds the lost process gone and tells its .run.
	if err := d.check(30 * time.Second); err == nil || !strings.Contains(err.Error(), "ended without keeping a result") {
		t.Fatalf("expected the lost run to be told as ended without a result, got %v", err)
	}

	// The first call of the three starts the part's worker, which runs on after the
	// call ends.
	if err := d.check(150 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("expected the first call to leave its worker running, got %v", err)
	}
	waitFor(t, d.parts.started, "the first worker to be running its part")

	// The second: the slow call's read ends; the lost process is gone.
	close(letGo)
	time.Sleep(100 * time.Millisecond)

	// The third arrives while the first's worker is alive.
	third := make(chan error, 1)
	go func() { third <- d.check(30 * time.Second) }()
	// Time for the call to have gone past the start, whatever it does there.
	time.Sleep(300 * time.Millisecond)
	select {
	case <-d.parts.started:
		t.Error("expected no second worker to run the part while the first lives")
	default:
	}

	if live := d.starter.LiveWorkers("mw-x.1", 1); len(live) != 1 {
		t.Errorf("expected exactly one live worker of the part, got pids %v (started %v)", live, d.starter.pids)
	}
	if got := d.starter.startedCount(); got != 1 {
		t.Errorf("expected one worker started for the part, %d were (pids %v)", got, d.starter.pids)
	}
	if prog, err := d.records.ReadRunFile(ctx, "mw-x.1", application.CheckPartProgressFailedFileName(1, 1, 1)); err == nil {
		t.Errorf("expected the live worker's progress not to be filed as failed, got %q", prog)
	}
	if said := d.told.String(); !strings.Contains(said, "already running") || !strings.Contains(said, "not started again") {
		t.Errorf("expected a later call to say the part is already running and not started again, got %q", said)
	}

	close(d.parts.release)
	for name, ch := range map[string]chan error{"slow": slow, "third": third} {
		select {
		case err := <-ch:
			if err != nil {
				t.Errorf("expected the %s call to see the live worker's part pass, got %v", name, err)
			}
		case <-time.After(hangGuard):
			t.Fatalf("expected the %s call to end when the part did", name)
		}
	}
	if d.parts.ranCount() != 1 {
		t.Errorf("expected the part to be run once, it ran %d time(s)", d.parts.ranCount())
	}
}

// A start that finds a worker of the part alive, though the part's .run says no
// process is outstanding (told by a call that should not have told it), joins that
// worker: it does not file the worker's progress as failed and starts no second
// (mw-gq6.2019).
func TestAStartThatFindsTheEarlierWorkerAliveJoinsItAndFilesNothingAsFailed(t *testing.T) {
	d := aDetachedPartRig(t, true)
	d.parts.streamed = "vitest run --shard 5/6, run %d, at work\n"
	ctx := context.Background()
	if err := d.check(150 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("expected the first call to leave its worker running, got %v", err)
	}
	waitFor(t, d.parts.started, "the worker to be running its part")
	if _, err := d.records.PutRunFile(ctx, "mw-x.1", application.CheckPartRunFileName(1, 1), "told\n"); err != nil {
		t.Fatal(err)
	}

	second := make(chan error, 1)
	go func() { second <- d.check(30 * time.Second) }()
	// Time for the call to have gone past the start, whatever it does there.
	time.Sleep(300 * time.Millisecond)
	select {
	case <-d.parts.started:
		t.Error("expected no second worker to run the part while the first lives")
	default:
	}
	if got := d.starter.startedCount(); got != 1 {
		t.Errorf("expected the live worker to be joined, %d workers were started (pids %v)", got, d.starter.pids)
	}
	if prog, err := d.records.ReadRunFile(ctx, "mw-x.1", application.CheckPartProgressFailedFileName(1, 1, 1)); err == nil {
		t.Errorf("expected the live worker's progress not to be filed as failed, got %q", prog)
	}
	if said := d.told.String(); !strings.Contains(said, "already running") || !strings.Contains(said, "not started again") {
		t.Errorf("expected the call to say the part is already running and not started again, got %q", said)
	}
	close(d.parts.release)
	select {
	case err := <-second:
		if err != nil {
			t.Errorf("expected the call to see the live worker's part pass, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatal("expected the call to end when the part did")
	}
	if d.starter.killedCount() != 0 {
		t.Errorf("expected the live worker not to be stopped, it was stopped %d time(s)", d.starter.killedCount())
	}
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(hangGuard):
		t.Fatalf("expected %s", what)
	}
}
