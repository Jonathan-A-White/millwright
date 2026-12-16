package application

import (
	"context"
	"fmt"
	"time"
)

// The .run of a worker a call starts for a whole check's gate or changed specs, as
// of a part's (mw-gq6.2019): read and written under the worker's start lock, so that
// two calls that read none outstanding do not start a worker each, and told as ended
// only while it still names the process that ended (mw-gq6.2020).

// CheckGateStartLockFileName and CheckSpecsStartLockFileName are the names of the
// files in a story's run that a call holds a lock on while it reads whether the
// gate's or the specs' worker has a process and starts one.
func CheckGateStartLockFileName(attempt int) string {
	return fmt.Sprintf("check-%d-gate.start.lock", max(attempt, 1))
}

func CheckSpecsStartLockFileName(attempt int) string {
	return fmt.Sprintf("check-%d-specs.start.lock", max(attempt, 1))
}

// workerRun is one worker's .run of a story's attempt: the process a call started
// and told no one has yet said ended.
type workerRun struct {
	k       Check
	c       *closeOut
	name    string
	lock    string
	starter any
	alive   func(pid int) bool
}

// gateRun is the .run of the story's whole-check gate worker.
func (k Check) gateRun(c *closeOut, attempt int) workerRun {
	return workerRun{k: k, c: c, name: CheckGateRunFileName(attempt), lock: CheckGateStartLockFileName(attempt), starter: k.GateStarter, alive: k.GateStarter.Alive}
}

// specsRun is the .run of the story's changed-specs worker.
func (k Check) specsRun(c *closeOut, attempt int) workerRun {
	return workerRun{k: k, c: c, name: CheckSpecsRunFileName(attempt), lock: CheckSpecsStartLockFileName(attempt), starter: k.SpecsStarter, alive: k.SpecsStarter.Alive}
}

// partWorkerRun is the .run of the part's worker.
func (k Check) partWorkerRun(c *closeOut, attempt int) workerRun {
	w := workerRun{k: k, c: c, name: CheckPartRunFileName(attempt, k.Part), lock: CheckPartStartLockFileName(attempt, k.Part)}
	if k.PartStarter != nil {
		w.starter, w.alive = k.PartStarter, k.PartStarter.Alive
	}
	return w
}

// locked runs fn holding the worker's start lock, when its starter has one, waiting
// for it up to wait. It returns the error of a lock that could not be had, and fn is
// not run then. A starter with no lock runs fn without one.
func (w workerRun) locked(ctx context.Context, wait time.Duration, fn func()) (err error) {
	if locker, ok := w.starter.(PartStartLocker); ok && w.k.Logs != nil {
		lockCtx, cancel := context.WithTimeout(ctx, wait)
		release, lerr := locker.LockStart(lockCtx, w.k.Logs.RunFile(w.c.id, w.lock))
		cancel()
		if lerr != nil {
			return lerr
		}
		defer release()
	}
	fn()
	return nil
}

// startOrJoin is the start of the worker, one at a time: it takes the start lock,
// reads the .run again, which another call may have written while this one read it
// or waited, and joins that run when it is outstanding (joined), else calls start,
// which keeps its process in the .run before the lock is given up, so that no second
// worker starts beside it.
func (w workerRun) startOrJoin(ctx context.Context, wait time.Duration, start func() (partRun, error)) (run partRun, joined bool, err error) {
	var startErr error
	lockErr := w.locked(ctx, wait, func() {
		if again, outstanding := w.k.partRunOf(ctx, w.c.id, w.name); outstanding {
			run, joined = again, true
			return
		}
		// A worker the host runs is joined though the .run names none (told by a call
		// that read an earlier process, or lost), never a second started beside it
		// (mw-gq6.2023).
		if live, ok := w.adoptLive(ctx, 0); ok {
			run, joined = live, true
			return
		}
		run, startErr = start()
	})
	if lockErr != nil {
		return partRun{}, false, fmt.Errorf("another call of the same check holds the start of its process and did not give it up: %w; run the same check again", lockErr)
	}
	return run, joined, startErr
}

// later is the worker to wait for once run's process is gone: the one the .run now
// names, when another call started it and it lives. ok is false when there is none,
// and run's end is the worker's.
func (w workerRun) later(ctx context.Context, run partRun) (partRun, bool) {
	next, outstanding := w.k.partRunOf(ctx, w.c.id, w.name)
	if outstanding && next.pid != run.pid && w.alive(next.pid) {
		return next, true
	}
	// A worker the host runs that the .run does not name (it was told, or lost) is
	// the worker to wait for too, not an end (mw-gq6.2023).
	var live partRun
	var found bool
	if err := w.locked(ctx, time.Minute, func() { live, found = w.adoptLive(ctx, run.pid) }); err != nil {
		live, found = w.adoptLive(ctx, run.pid)
	}
	return live, found
}

// liveWorkers is the pids of the worker's process the host runs, by its own list of
// processes, each still alive as the starter reads it, except the one with pid except; none when the
// starter cannot list them.
func (w workerRun) liveWorkers(except int) []int {
	finder, ok := w.starter.(PartWorkerFinder)
	if !ok || w.alive == nil {
		return nil
	}
	var live []int
	for _, pid := range finder.LiveWorkers(w.c.id, 0) {
		if pid > 0 && pid != except && w.alive(pid) {
			live = append(live, pid)
		}
	}
	return live
}

// adoptLive is the oldest worker the host runs, other than the one with pid except,
// named in the .run again, unless the .run already names a live process (that one is
// the answer). ok is false when the host runs none. The caller holds the start lock.
func (w workerRun) adoptLive(ctx context.Context, except int) (partRun, bool) {
	if named, outstanding := w.k.partRunOf(ctx, w.c.id, w.name); outstanding && named.pid != except && w.alive(named.pid) {
		return named, true
	}
	live := w.liveWorkers(except)
	if len(live) == 0 {
		return partRun{}, false
	}
	run := partRun{pid: live[0], started: w.k.callNow()}
	if _, err := w.k.Records.PutRunFile(ctx, w.c.id, w.name, runRecordOf(run)); err != nil && w.k.Out != nil {
		fmt.Fprintf(w.k.Out, "  note    the worker (pid %d) could not be named in the run again: %v\n", run.pid, err)
	}
	return run, true
}

// tell marks the .run told, so that the next call starts the worker afresh, only
// while it still names run's process: a call that waited for an earlier process
// must not tell the .run a later start wrote for a live worker, or the next call
// starts a second worker beside it. A lock that could not be had in a minute
// still tells, by the same test.
func (w workerRun) tell(ctx context.Context, run partRun) {
	ctx = context.WithoutCancel(ctx)
	if err := w.locked(ctx, time.Minute, func() { w.tellNow(ctx, run) }); err != nil {
		w.tellNow(ctx, run)
	}
}

func (w workerRun) tellNow(ctx context.Context, run partRun) {
	if now, outstanding := w.k.partRunOf(ctx, w.c.id, w.name); outstanding && now.pid != run.pid {
		return
	}
	_, _ = w.k.Records.PutRunFile(ctx, w.c.id, w.name, "told\n")
}
