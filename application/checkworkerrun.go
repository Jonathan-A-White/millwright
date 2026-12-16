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
	return partRun{}, false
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
