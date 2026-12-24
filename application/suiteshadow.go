package application

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
)

// ShadowTreePrefix names the worktree a shadow run is made in, after the rig: not
// the suite's own, which a nightly run may be using.
const ShadowTreePrefix = "shadow-"

// ShadowYields is how often one command line of a shadow run is ended for a gate:
// the next run of it is let finish while a gate waits, since an ended line loses
// all it had run and a busy host's run would have no verdict (mw-svhwiaj.38).
const ShadowYields = 3

// aloneFailed is what SuiteFile.Alone says of a file that failed again alone.
const aloneFailed = "failed"

// SuiteShadow makes Suite.Run the shadow run of a landed batch (mw-svhwiaj.5):
// the whole tests on the commit it landed at, not on main's head, and no changed
// specs, which the landing ran. It differs from a suite in what it may cost and
// what it must find out:
//   - a gate queued for the lock ends the command line in hand, takes the lock,
//     and the line is run again after it; a line ended ShadowYields times runs to
//     its end, and the gate waits for it;
//   - an install line runs without the lock, so that no gate ends it: started
//     again from the beginning after every gate, it may never end;
//   - a part that fails does not end the run, so that what the later parts would
//     have failed is found too;
//   - a failing file is run alone only once the host is calm;
//   - it keeps its log as shadow-batch-<n>.log and no result for the day, which
//     the nightly suite and mw status would take for main's.
type SuiteShadow struct {
	Batch  int
	Commit string
}

// tree is the worktree's prefix and the commit it is cut at: main's head for a
// suite that is no shadow run.
func (s Suite) tree() (prefix, rev string) {
	if s.Shadow != nil {
		return ShadowTreePrefix, s.Shadow.Commit
	}
	return SuiteTreePrefix, ""
}

// unlocked says command runs without the gate lock: a line of a shadow run that
// installs the rig's dependencies and does nothing else (mw-svhwiaj.34). No gate
// waits for it, so none ends it. A suite that is no shadow run installs under
// the lock.
func (s Suite) unlocked(command string) bool {
	command = strings.TrimSpace(command)
	return s.Shadow != nil && command != "" && installStep(command) == command
}

// endedForAGate runs one command line, and for a shadow run ends it as soon as a
// gate is queued for the lock; ended says it was, with no result to read.
func (s Suite) endedForAGate(ctx context.Context, command string, run func(ctx context.Context) (Checked, error)) (checked Checked, ended bool, err error) {
	if _, ok := s.GateLock.(gateLockQueue); s.Shadow == nil || !ok || s.unlocked(command) {
		checked, err = run(ctx)
		return checked, false, err
	}
	poll := s.GateYieldPoll
	if poll <= 0 {
		poll = SuiteYieldPoll
	}
	lineCtx, stop := context.WithCancel(ctx)
	defer stop()
	var queued atomic.Bool
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for waitFor(lineCtx, poll) == nil {
			if s.closeOutsQueued() > 0 {
				queued.Store(true)
				stop()
				return
			}
		}
	}()
	checked, err = run(lineCtx)
	stop()
	<-watched
	// A line that had passed by then has its result all the same.
	return checked, queued.Load() && (err != nil || !checked.Passed), err
}

// untilNotEnded runs a command line of the suite, once, or for a shadow run until
// no gate ends it, taking the turn again after each gate that did. once is told
// to let the line finish when gates have ended it ShadowYields times.
func (s Suite) untilNotEnded(command string, once func(letFinish bool) (Checked, bool, error), turn func(before string) error) (Checked, error) {
	for ends := 0; ; {
		checked, ended, err := once(ends >= ShadowYields)
		if !ended {
			return checked, err
		}
		ends++
		s.say("  turn    a gate is queued on %s: `%s` was ended for it, and is run again after it\n", s.Host, command)
		if err := turn("`" + command + "` again"); err != nil {
			return Checked{}, err
		}
		if ends == ShadowYields {
			s.say("  turn    `%s` is let finish after it was ended %d times: a gate queued on %s waits for it\n", command, ends, s.Host)
		}
	}
}

// notCalmForAlone waits, for a shadow run, for the host to calm before file is run
// alone, and says why it is not to be run when the host never does.
func (s Suite) notCalmForAlone(ctx context.Context, file string) (string, error) {
	if s.Shadow == nil {
		return "", nil
	}
	reading, _, waited, gaveUp, err := s.calmed(ctx, "the re-run of "+file)
	if err != nil {
		return "", fmt.Errorf("waiting for %s to calm: %w", s.Host, err)
	}
	if gaveUp {
		return fmt.Sprintf("recheck void: %s was still at load %.1f of %d cores after %s", s.Host, reading.Load, reading.Cores, waited), nil
	}
	return "", nil
}
