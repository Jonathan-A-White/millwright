package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// specsRefusal runs the rig's changed-specs command in dir, on the specs the
// story's branch added or changed since its merge-base with base, and says why
// the landing must stop when it did not pass (mw-gq6.366). It is false when
// the rig names no command, the story changed no spec, or the run passed. It
// is asked after the rig's gate has passed, on the worktree and again on a merged
// result; fail is the reason a failed run is refused as.
//
// With labelMain, a failed run that names failing tests also checks them on the
// target branch alone, as the gate's own failure does (mw-gq6.943): the notes
// say of each whether it fails on main too, on the branch only, or was not run.
// The check only labels; the stop is the same whatever it finds.
//
// A run that fails with the host far over its cores is the host's more than the
// story's (mw-gq6.1076): it waits for the host to calm, as a gate does
// (Next.waitToRunAgain), and runs the specs once more; the second run's result
// stands. A host that does not calm by the bound is a stop as tests-not-run. A
// second run that fails and ends with the host far over its cores again is the
// host's too, as a gate's is (failedFarOver): handed back host-busy (mw-gq6.2360).
//
// A run that fails with the host not far over may still be the host's load: the
// failing specs are run alone on the tree that failed, and passing there the
// changed specs are run again whole (specsRunAgainIfAlonePasses, mw-gq6.2244).
// The changed specs are run whole twice at most.
//
// Where that run alone failed one spec and passed another, the refusal names as
// failing only what is left to answer for (redShown, mw-gq6.2364), in its words
// too, in place of the list of the specs run.
func (n Next) specsRefusal(ctx context.Context, c *closeOut, report *NextReport, dir, base, where string, fail Reason, labelMain bool) (Refusal, bool) {
	if n.SpecChecks == nil {
		return Refusal{}, false
	}
	tree := &failedTree{worktree: dir, merged: dir != c.worktree}
	before, _ := n.readLoad(ctx)
	began := n.now()
	run, err := n.SpecChecks.RunSpecs(ctx, c.path.Rig, dir, base)
	took := n.now().Sub(began)
	var shown redShown // what a run alone showed of the run that stands
	if len(run.LeftOut) > 0 {
		report.Notes = appendNew(report.Notes, LeftOutTimingSpecs(run.LeftOut))
	}
	if specsFailedRun(run, err) && !run.RanAgain {
		var (
			waitErr error
			busy    LoadReading
			farOver bool
		)
		first := run
		run, busy, farOver, err, waitErr = n.specsRunAgain(ctx, c, report, dir, base, before, run)
		if waitErr == nil && !farOver && specsFailedRun(run, err) {
			run, shown, err, waitErr = n.specsRunAgainIfAlonePasses(ctx, c, report, tree, dir, base, busy, took, run)
		}
		// A run again that was made and did not start is one that was not made.
		if waitErr == nil && run.RanAgain {
			if waitErr = err; waitErr == nil && run.NotRun {
				waitErr = fmt.Errorf("`%s` did not start", run.Command)
			}
		}
		if waitErr != nil {
			stopped := secondStopped(gated{Err: waitErr}, changedSpecsWhole, first.Checked).Err
			if endedFarOver(waitErr) {
				return n.specsNotCounted(ctx, c, report, stopped, dir, where), true
			}
			failing := ""
			if names := FailingTestsShort(first.Output); names != "" {
				failing = " [" + names + "]"
			}
			return Refusal{notRunReason(waitErr), fmt.Sprintf("the rig's changed specs failed %s%s and were not run again: %s", where, failing, firstLine(waitErr.Error())),
				n.runsSaid(ctx, c, report, stopped, dir)}, true
		}
	}
	named := strings.Join(run.Specs, ", ")
	switch {
	// A process of its own says its run again ended far over (mw-gq6.2360).
	case endedFarOver(err):
		return n.specsNotCounted(ctx, c, report, err, dir, where), true
	case err != nil:
		// A process of its own may say its run again did not start (mw-gq6.2285).
		said, gave := n.runsSaid(ctx, c, report, err, dir), "could not be run"
		if said != "" {
			gave = "gave no verdict"
		}
		return Refusal{notRunReason(err), fmt.Sprintf("the rig's changed specs %s %s in %s: %v", gave, where, dir, err), said}, true
	case len(run.Specs) == 0, run.Passed:
		return Refusal{}, false
	case run.NotRun:
		return Refusal{ReasonTestsNotRun, fmt.Sprintf("the rig's changed specs could not be run %s: `%s` did not start, so this host is missing something the command needs (a toolchain not on its PATH?) [%s]", where, run.Command, named),
			"The last lines of `" + run.Command + "` in " + dir + ":\n\n" + fenced(run.Tail(CheckLines))}, true
	}
	if len(shown.leftOut()) > 0 {
		named = shown.short(run.Output)
	}
	why := fmt.Sprintf("the rig's changed specs fail %s: `%s` did not pass [%s]", where, run.Command, named)
	detail := n.failedTestsDetailShown(ctx, c, report, run.Checked, dir, shown)
	alone := ""
	if len(run.PassedAlone) > 0 {
		alone = strings.Join(run.PassedAlone, ", ")
		why = failedThoughPassedAlone(alone, tree.name(), changedSpecsWhole) + "; " + why
		c.specsAlone = aloneOnTheTree{tree: tree, passed: run.PassedAlone, failedAgain: true}
	}
	if labelMain && n.NamedChecks != nil {
		// Its answer, main's red, is not acted on: a changed spec that fails on
		// main too is still a stop, with the labels to say so.
		n.mainAloneNamed(ctx, c, report, TestNamesOf(run.Output), PlaywrightTitles(run.Output), goTestPackages(run.Output), base, func() string {
			if alone != "" {
				return alone + " passed alone on " + tree.name()
			}
			return n.whoseFailure(ctx, c, report, run.Checked, base)
		})
	}
	return Refusal{fail, why, detail}, true
}

// endedFarOver says err is of a run again that was made, failed, and ended with
// the host far over its cores (failedFarOver).
func endedFarOver(err error) bool {
	var far HostBusyError
	return errors.As(err, &far) && far.After
}

// specsNotCounted is the refusal for changed specs whose run again ended far over
// (err): the host's, handed back as a gate's is, with both runs said
// (mw-gq6.2317).
func (n Next) specsNotCounted(ctx context.Context, c *closeOut, report *NextReport, err error, dir, where string) Refusal {
	return Refusal{ReasonHostBusy, fmt.Sprintf("the rig's changed specs were not counted %s: %s", where, firstLine(err.Error())),
		n.runsSaid(ctx, c, report, err, dir)}
}

// changedSpecsWhole names a whole run of the changed specs in the notes and the
// words of a run again after the failing specs passed alone.
const changedSpecsWhole = "the rig's changed specs"

// notRunReason is why a command that could not be run stops a close-out: the
// host's, handed back, for an install hung past its bound twice (mw-gq6.2322),
// else tests-not-run.
func notRunReason(err error) Reason {
	if isInstallHung(err) {
		return ReasonHostBusy
	}
	return ReasonTestsNotRun
}

// specsFailedRun says run is a run of the changed specs that was made and failed.
func specsFailedRun(run SpecsChecked, err error) bool {
	return err == nil && len(run.Specs) > 0 && !run.NotRun && !run.Passed
}

// specsPassedAloneKey carries, on the context of the run of the changed specs
// that is made after their failing specs passed alone, those specs' names, so that
// a run made by a process of its own (detachedSpecs) keeps them with its result
// and a later call runs them no more.
type specsPassedAloneKey struct{}

func specsPassedAloneFrom(ctx context.Context) []string {
	names, _ := ctx.Value(specsPassedAloneKey{}).([]string)
	return names
}

// specsRunAgainIfAlonePasses is the rule of mainredmerged.go for the changed specs
// (mw-gq6.2244): a run that failed (first) with the host not far over its cores
// has its failing specs run by name once on tree, the tree it failed on; main is
// not asked first, as a spec the story changed may not be there as it is here.
// Passing there it is no verdict on the story, and the changed specs are run again
// whole, once, after the wait for a calm host; that run is returned, with
// PassedAlone set. Otherwise first is returned as it was, a note saying why the run
// alone could not be made, and shown is what that run showed of it, for its
// words; shown is empty for a run again, which is worded whole. busy is the load
// first failed at and took how long it was. waitErr is the wait's, or a run again that failed with the host far over its
// cores, which is no verdict either; then first is returned.
func (n Next) specsRunAgainIfAlonePasses(ctx context.Context, c *closeOut, report *NextReport, tree *failedTree,
	dir, base string, busy LoadReading, took time.Duration, first SpecsChecked) (run SpecsChecked, shown redShown, err, waitErr error) {
	if n.NamedChecks == nil {
		return first, shown, nil, nil
	}
	tests := TestNamesOf(first.Output)
	if len(tests) == 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("the changed specs named no failing test, so none was run alone on %s", tree.name()))
		return first, shown, nil, nil
	}
	if passed, alone := n.changedSpecsPassAlone(ctx, c, report, tree, tests); !passed {
		return first, alone, nil, nil
	}
	names := strings.Join(tests, ", ")
	report.Notes = append(report.Notes, fmt.Sprintf("%s passes alone on %s: no verdict on %s, so the changed specs are run again whole", names, tree.name(), c.id))
	n.nameBugsThatWait(ctx, c, report, tests)
	what := changedSpecsWhole + " (" + strings.Join(first.Specs, ", ") + ")"
	before, _, err := n.calmed(ctx, report, c, changedSpecsWhole+" again", true, true)
	if err != nil {
		return first, shown, nil, err
	}
	if err := n.gateGivesWay(ctx, c); err != nil {
		return first, shown, nil, err
	}
	began := n.now()
	run, err = n.SpecChecks.RunSpecs(context.WithValue(ctx, specsPassedAloneKey{}, tests), c.path.Rig, dir, base)
	again := n.now().Sub(began)
	if len(run.LeftOut) > 0 {
		report.Notes = appendNew(report.Notes, LeftOutTimingSpecs(run.LeftOut))
	}
	kept := n.keepFirstRun(ctx, c, report, first.Checked, err)
	if over := n.failedFarOver(ctx, changedSpecsWhole, first.Checked, run.Checked, err); over != nil {
		return first, shown, nil, over
	}
	report.Notes = append(report.Notes, firstRunKeptAt(ranTwice("the changed specs", n.Host, busy, first.Checked, run.Checked, err), kept))
	if err == nil && !run.NotRun && run.Passed {
		report.Notes = append(report.Notes, passedThenNoVerdict(c.id, names, what, "passed alone on "+tree.name(), busy, before, took, again))
	}
	run.PassedAlone, run.RanAgain = tests, true
	return run, shown, err, nil
}

// changedSpecsPassAlone runs tests, the changed specs' failing ones, alone on
// tree, under the host's gate lock, which a gate on a merged result holds already
// (mergedSpecsRefusal). The lock is given back before the run again: a process of
// its own that makes it takes the lock itself (detachedSpecs). shown is what the
// run showed, for the words of the failure when it stands (redShown).
func (n Next) changedSpecsPassAlone(ctx context.Context, c *closeOut, report *NextReport, tree *failedTree, tests []string) (passed bool, shown redShown) {
	if c.turns == nil {
		defer n.holdingWhole(c, report, n.waitForTheGateLock(ctx, c, report, tree.aloneRun()))()
	}
	// What it shows is of the changed specs, not of the gate: what was known of
	// the gate's tests is kept, so no later red is worded by it (mw-gq6.2324).
	was := c.alone
	defer func() { c.alone = was }()
	c.alone = aloneOnTheTree{tree: tree}
	passed, _ = n.passesOnTheFailedTree(ctx, c, report, tree, tests, n.runNamedBounded(ctx, c.path.Rig))
	return passed, c.alone.redShown()
}

// specsRunAgain deals with a changed-specs run that failed (first), as every run of
// tests that failed is dealt with first (waitToRunAgain): a failure read with the host
// far over its cores waits for the host to calm and runs the specs once more, and
// that run is the one returned; any other failure is returned as it was. before is
// the load read before the first run. The run's own error is err, and waitErr is the
// wait's, a host that did not calm by the bound, with first returned and the specs
// not run again, or a run again that failed and ended with the host far over its
// cores, which is no verdict either (failedFarOver, mw-gq6.2360), with first
// returned too. busy is the load first failed at, and farOver says it was read far
// over the cores. It is the one rule of the foreground close-out (specsRefusal) and of
// the detached part of mw check (Check.checkSpecsWorker, mw-gq6.1080).
func (n Next) specsRunAgain(ctx context.Context, c *closeOut, report *NextReport, dir, base string, before LoadReading, first SpecsChecked) (run SpecsChecked, busy LoadReading, farOver bool, err, waitErr error) {
	busy, farOver, waitErr = n.waitToRunAgain(ctx, c, report, "the changed specs", "them", before, false)
	if waitErr != nil || !farOver {
		return first, busy, farOver, nil, waitErr
	}
	run, err = n.SpecChecks.RunSpecs(ctx, c.path.Rig, dir, base)
	if len(run.LeftOut) > 0 {
		report.Notes = appendNew(report.Notes, LeftOutTimingSpecs(run.LeftOut))
	}
	kept := n.keepFirstRun(ctx, c, report, first.Checked, err)
	if over := n.failedFarOver(ctx, changedSpecsWhole, first.Checked, run.Checked, err); over != nil {
		return first, busy, true, nil, over
	}
	report.Notes = append(report.Notes, firstRunKeptAt(ranTwice("the changed specs", n.Host, busy, first.Checked, run.Checked, err), kept))
	run.RanAgain = true
	return run, busy, true, err, nil
}

// mergedSpecsRefusal is specsRefusal on the merged result in dir, merged from
// base. The gate lock the gate on the merged result took (closeOut.merged) is
// held as a whole gate's turns while the specs run, so that their wait for a
// calm host before they run again is made with it given back, as the merge
// slot across hosts is (calmedWithoutTheLock, mw-gq6.1423); the lock held at
// the end, taken again or not, is the merged gate's once more, which the
// landing gives back.
func (n Next) mergedSpecsRefusal(ctx context.Context, c *closeOut, report *NextReport, dir, base string) (Refusal, bool) {
	if c.turns == nil && c.merged.lock != nil {
		c.turns = &gateTurns{lock: c.merged.lock, whole: true}
		defer func() { c.merged.lock, c.turns = c.turns.lock, nil }()
	}
	return n.specsRefusal(ctx, c, report, dir, base, "on the merged result", ReasonMergedTestsFail, false)
}

// LeftOutTimingSpecs says which changed specs the changed-specs command was not
// given, and why: the rig's timing_tests name them (mw-gq6.682).
func LeftOutTimingSpecs(specs []string) string {
	return "left out: timing test, runs nightly: " + strings.Join(specs, ", ")
}

// specsFailReason is what a failing changed-specs run in the story's worktree
// is refused as: tests-fail, or the second merged-tests-fail for a worktree that
// already carries the target merged in, as the gate's own failure is.
func (n Next) specsFailReason(ctx context.Context, c *closeOut) Reason {
	if sentBack, _ := n.Tracker.StoryState(ctx, c.id, MergedTestsState); sentBack == MergedTestsSentBack {
		return ReasonMergedTestsFail
	}
	return ReasonTestsFail
}

// slottedSpecs runs the rig's changed-specs command while holding the rig's
// merge slot, as slottedChecks does the rig's tests.
type slottedSpecs struct {
	specs SpecChecks
	take  func(ctx context.Context) (Holding, error)
}

func (s slottedSpecs) RunSpecs(ctx context.Context, rig, dir, base string) (SpecsChecked, error) {
	holding, err := s.take(ctx)
	if err != nil {
		return SpecsChecked{}, err
	}
	defer holding.Release(ctx)
	return s.specs.RunSpecs(ctx, rig, dir, base)
}
