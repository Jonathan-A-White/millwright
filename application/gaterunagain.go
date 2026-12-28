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
// run gives no verdict — the gate lock is another gate's, the host stays busy, it
// gives way, the command does not start (mw-gq6.2285), or it is made, fails and
// ends with the host far over its cores (mw-gq6.2317) — what there is to report
// is what did run: the line names the failed tests, and the output is kept.

// runAgainStopped is why the run of tests made again gave no verdict, carried
// with the run that did start and failed, and with the run again when it was made.
// It unwraps to why, so that a busy host, a lock handed back and a host that gave
// way are told apart as they are alone.
type runAgainStopped struct {
	what  string
	first Checked
	// again is the run made again, nil when it did not start.
	again *Checked
	why   error
}

// Error implements error, in one line.
func (e *runAgainStopped) Error() string {
	why := e.why.Error()
	if e.again != nil {
		return why + e.ranNames()
	}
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

// ranNames is the failed tests of the two runs that were made, as the end of a
// line says them: once when both failed the same, else each run's.
func (e *runAgainStopped) ranNames() string {
	first, again := FailingTestsShort(e.first.Output), FailingTestsShort(e.again.Output)
	switch {
	case first == again || first == "":
		if again == "" {
			return ""
		}
		return " [" + again + "]"
	case again == "":
		return " [the first run was " + first + "]"
	}
	return " [the run again was " + again + "; the first run was " + first + "]"
}

// Unwrap is why.
func (e *runAgainStopped) Unwrap() error { return e.why }

// secondStopped is again, a run made again after first failed, as it is told: one
// that did not start says so beside first, and any other is returned as it was,
// one that already carries its runs (runAgainStopped) among them.
func secondStopped(again gated, what string, first Checked) gated {
	why := again.Err
	if why == nil && again.Checked.NotRun {
		why = fmt.Errorf("`%s` did not start", again.Checked.Command)
	}
	var already *runAgainStopped
	if why == nil || errors.As(why, &already) {
		return again
	}
	again.Err = &runAgainStopped{what: what, first: first, why: why}
	return again
}

// runsOf is the runs that were made, the one that failed first, when err says the
// run again after it gave no verdict; none for any other err.
func runsOf(err error) []Checked {
	var stopped *runAgainStopped
	if !errors.As(err, &stopped) {
		return nil
	}
	if stopped.again == nil {
		return []Checked{stopped.first}
	}
	return []Checked{stopped.first, *stopped.again}
}

// gateLogOfRuns is runs as a gate log holds them.
func gateLogOfRuns(runs []Checked) string {
	var log strings.Builder
	for _, run := range runs {
		if log.Len() > 0 && !strings.HasSuffix(log.String(), "\n") {
			log.WriteString("\n")
		}
		log.WriteString(gateLogOf(run))
	}
	return log.String()
}

// firstRunHeading opens the detail of a refusal for a run again that did not
// start: it is how mw check tells that the tests ran, and failed, from a wait
// that ran nothing.
const firstRunHeading = "The run that failed, before the run again that did not start:"

// The headings of the detail of a refusal for a run again that was made and ended
// with the host far over its cores, one over each run.
const (
	ranFirstHeading = "The run that failed first:"
	ranAgainHeading = "The run again, which failed with the host far over its cores when it ended:"
)

// runsSaid is what a refusal says beside its reason when err says the run again
// gave no verdict: what each run that was made printed, kept as any failed run's
// output is, the two of them in one file. It is empty for any other err.
func (n Next) runsSaid(ctx context.Context, c *closeOut, report *NextReport, err error, where string) string {
	runs := runsOf(err)
	switch len(runs) {
	case 0:
		return ""
	case 1:
		return firstRunHeading + "\n\n" + n.failedTestsDetail(ctx, c, report, runs[0], where)
	}
	said := []string{ranFirstHeading}
	said = append(said, ranDetail(runs[0], where)...)
	said = append(said, ranAgainHeading)
	said = append(said, ranDetail(runs[1], where)...)
	if kept := n.keepGateLog(ctx, c, report, Checked{Output: gateLogOfRuns(runs)}); kept != "" {
		said = append(said, kept)
	}
	return strings.Join(said, "\n\n")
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
	n.noteFailedInWorktree(ctx, c, report, failed, behind, "they are run once more with "+target+" merged in")
	c.alone.tree = n.trialMergedAgain(c, cmp.Or(landed.Before, base))
	return n.gateOnACalmHost(ctx, c, report, dir, what, RelatedSpan{Base: base}), dir, true
}

// noteFailedInWorktree notes that the rig's tests failed in the worktree, that
// the target has behind commits the branch was cut before, and, as then says,
// where they are run again. It keeps what the failed run printed in the next
// free CheckFailedLogFileName of the story's run, mw check's in Next.FirstRuns,
// and names the file: a run again that passes would otherwise leave nothing of
// why this one failed (mw-gq6.2352).
func (n Next) noteFailedInWorktree(ctx context.Context, c *closeOut, report *NextReport, failed Checked, behind int, then string) {
	note := fmt.Sprintf("the rig's tests failed in the worktree (`%s`", failed.Command)
	if failing := FailingTestsShort(failed.Output); failing != "" {
		note += ": " + failing
	}
	note += fmt.Sprintf("), but %s has %d commits this branch was cut before, so %s", c.target, behind, then)
	records := n.FirstRuns
	if n.Vault != nil {
		records = n.Vault
	}
	var unkept error
	if records != nil && strings.TrimSpace(failed.Output) != "" {
		keeping := context.WithoutCancel(ctx)
		name := nextFailedLogName(keeping, records, c.id, c.attempt())
		if _, unkept = records.PutRunFile(keeping, c.id, name, capRunLog(name, failed.Output)); unkept == nil {
			note += "; what that run printed is kept at " + runFilePath(c.id, name)
		}
	}
	report.Notes = append(report.Notes, note)
	n.print("  note    " + note + "\n")
	if unkept != nil {
		lost := fmt.Sprintf("what the run that failed in the worktree printed could not be kept in the run of %s: %v", c.id, unkept)
		report.Notes = append(report.Notes, lost)
		n.print("  note    " + lost + "\n")
	}
}
