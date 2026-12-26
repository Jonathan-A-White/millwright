package application

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
)

// A gate's tests that ran and failed are made again for some failures (a host far
// over its cores, tests that pass alone, the target merged in). When that second
// run does not start — the gate lock is another gate's, the host stays busy, it
// gives way, the command does not start — what there is to report is the first
// run's (mw-gq6.2285): the line says both, and the kept output is the first's.

// runAgainNotStarted is why the run of tests made again did not start, carried
// with the run that did start and failed. It unwraps to why, so that a busy host,
// a lock handed back and a host that gave way are told apart as they are alone.
type runAgainNotStarted struct {
	what  string
	first Checked
	why   error
}

// Error implements error, in one line.
func (e *runAgainNotStarted) Error() string {
	why := e.why.Error()
	names := FailingTestsShort(e.first.Output)
	// A line that says both already (calmRerunRefusal's) only gains the names.
	if strings.Contains(why, "run again") {
		if names != "" {
			why += " [the run that failed was " + names + "]"
		}
		return why
	}
	failed := e.what + " failed"
	if names != "" {
		failed += " [" + names + "]"
	}
	// The hand-backs are worded for a first run, of which these would not be true.
	why = strings.TrimPrefix(why, "the rig's tests did not start: ")
	why = strings.ReplaceAll(why, "nothing was run", "nothing was run again")
	return failed + ", and the run again did not start: " + why
}

// Unwrap is why.
func (e *runAgainNotStarted) Unwrap() error { return e.why }

// secondStopped is again, a run made again after first failed, as it is told: one
// that did not start says so beside first, and any other is returned as it was,
// one that was made and ended with the host far over (HostBusyError.After) among
// them.
func secondStopped(again gated, what string, first Checked) gated {
	why := again.Err
	if why == nil && again.Checked.NotRun {
		why = fmt.Errorf("`%s` did not start", again.Checked.Command)
	}
	var already *runAgainNotStarted
	var busy HostBusyError
	if why == nil || errors.As(why, &already) || errors.As(why, &busy) && busy.After {
		return again
	}
	again.Err = &runAgainNotStarted{what: what, first: first, why: why}
	return again
}

// firstRunOf is the run that failed, when err says the run again after it did not
// start.
func firstRunOf(err error) (Checked, bool) {
	var stopped *runAgainNotStarted
	if !errors.As(err, &stopped) {
		return Checked{}, false
	}
	return stopped.first, true
}

// firstRunHeading opens the detail of a refusal for a run again that did not
// start: it is how mw check tells that the tests ran, and failed, from a wait
// that ran nothing.
const firstRunHeading = "The run that failed, before the run again that did not start:"

// firstRunSaid is what a refusal says beside its reason when err says the run
// again did not start: what the run that failed printed, kept as any failed run's
// output is. It is empty for any other err.
func (n Next) firstRunSaid(ctx context.Context, c *closeOut, report *NextReport, err error, where string) string {
	first, ok := firstRunOf(err)
	if !ok {
		return ""
	}
	return firstRunHeading + "\n\n" + n.failedTestsDetail(ctx, c, report, first, where)
}

// batchRunOnTheMerge is failureGoesOnToTheMerge for a rig that lands in
// batches (mw-gq6.553): its queue merges nothing, so when the rig's tests failed
// in the worktree and the target has commits the branch was cut before, one of
// which may fix the failing test, the target is merged into a throwaway landing
// worktree, which is taken away again, and the tests are run there once. It
// reports that run and where it was made, and keeps how to make that tree again
// (c.alone.tree); ok is false, and the worktree's own
// failure stands, when the target has not moved or the merge could not be made.
// A story that really breaks a test fails there too, so it never reaches a
// batch untested on the merged code.
func (n Next) batchRunOnTheMerge(ctx context.Context, c *closeOut, report *NextReport, failed Checked, base string) (merged gated, dir string, ok bool) {
	n.freshTarget(ctx, c, report)
	if n.commitsBehind(ctx, c, base) == 0 {
		return gated{}, "", false
	}
	// The gate lock is waited for before the target is merged: the wait can be
	// an hour long and the target moves meanwhile (mw-gq6.872).
	const what = onMergedIn
	lock, handBack := n.takeTheGateLock(ctx, c, report, what)
	if handBack != nil {
		return gated{Err: handBack}, "", true
	}
	defer n.holdingWhole(c, report, lock)() // given back for a wait for a calm host (mw-gq6.1420)
	target := n.freshTarget(ctx, c, report)
	behind := n.commitsBehind(ctx, c, base)
	dir, err := n.Landing.OpenLanding(ctx, c.rigDir, base)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("a landing of %s at %s could not be opened to test the merged code: %v", c.path.Rig, base, err))
		return gated{}, "", false
	}
	defer func() {
		if closeErr := n.Landing.CloseLanding(ctx, c.rigDir, dir); closeErr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, closeErr))
		}
	}()
	landed, err := n.mergeForTheTrial(ctx, c, report, dir)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s could not be merged into %s to test the merged code: %v%s", c.branch, c.target, err, conflictedSuffix(err)))
		return gated{}, "", false
	}
	note := fmt.Sprintf("the rig's tests failed in the worktree (`%s`", failed.Command)
	if failing := FailingTestsShort(failed.Output); failing != "" {
		note += ": " + failing
	}
	note += fmt.Sprintf("), but %s has %d commits this branch was cut before, so they are run once more with %s merged in", c.target, behind, target)
	report.Notes = append(report.Notes, note)
	n.print("  note    " + note + "\n")
	c.alone.tree = n.trialMergedAgain(c, cmp.Or(landed.Before, base))
	return n.gateOnACalmHost(ctx, c, report, dir, what, RelatedSpan{Base: base}), dir, true
}
