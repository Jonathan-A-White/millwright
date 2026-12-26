package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A close-out tries the merge before it pays for the rig's gate (mw-gq6.2249): a
// branch that conflicts with its target is sent back to rebase whatever its tests
// say, and on a host with no room it was handed back and its gate run again on
// every dispatch tick, the gate's own load part of what left no room. The landing's
// own merge still decides what is pushed.

// TrialMerger is a Landing that can open a worktree to try a merge in before
// anything is paid for: nothing is pushed from it, and CloseLanding takes it
// away. A Landing that is not one is not tried.
type TrialMerger interface {
	OpenTrialMerge(ctx context.Context, rigDir, base string) (string, error)
}

// conflictsBeforeTheGate says the story's branch does not merge into its target,
// keeping the failure in c.conflict. A trial that could not be made is a note, and
// says no: the close-out goes on as it did before there was one. A rig that lands
// in batches is not tried: mw land has its own rule for a conflict (mw-gq6.1833).
func (n Next) conflictsBeforeTheGate(ctx context.Context, c *closeOut, report *NextReport) bool {
	if c.batch {
		return false
	}
	if err := n.tryTheMerge(ctx, c, report); err != nil && ctx.Err() == nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s could not be tried against %s before the rig's tests, so the close-out goes on and the landing's own merge decides: %v",
			c.branch, c.target, err))
	}
	return c.conflict != nil
}

// tryTheMerge merges the story's branch into the target as the close-out's own
// fetch, moments ago, left it, by the rig's rules as the landing does (mergeBy),
// in a worktree of its own that is taken away again: nothing is committed to the
// branch or pushed. A merge that conflicts is kept in c.conflict; any other
// trouble is returned. A branch that holds all of its target has nothing to
// conflict with and is not tried.
func (n Next) tryTheMerge(ctx context.Context, c *closeOut, report *NextReport) error {
	trial, can := n.Landing.(TrialMerger)
	if !can {
		return nil
	}
	base := StartPoint(n.remote(), c.target)
	behind, err := n.Landing.Ahead(ctx, c.rigDir, base, c.branch)
	if err != nil {
		return fmt.Errorf("the commits %s has that the branch lacks could not be counted: %w", base, err)
	}
	if behind == 0 {
		return nil
	}
	var rules domain.MergeRules
	if n.Rules != nil {
		read, _, err := n.landingRequirements(ctx, c.path.Rig)
		if err != nil {
			// A plain merge would call a conflict one the rig's rules settle.
			return fmt.Errorf("%s/%s.toml could not be read for the rig's merge rules: %w", RigsDir, c.path.Rig, err)
		}
		if landsInBatches(read, c.target) {
			return nil // it lands in batches now, and is queued
		}
		rules = read.MergeRules()
	}
	dir, err := trial.OpenTrialMerge(ctx, c.rigDir, base)
	if err != nil {
		return fmt.Errorf("a landing of %s at %s could not be opened: %w", c.path.Rig, base, err)
	}
	defer func() {
		if closeErr := n.Landing.CloseLanding(ctx, c.rigDir, dir); closeErr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, closeErr))
		}
	}()
	_, err = n.mergeBy(ctx, dir, c.branch, rules)
	// The landing calls any merge git would not make a conflict, so only one that
	// names a conflicted file is taken for one here: a git that failed or was
	// stopped for another reason is no cause to send a story back with no gate.
	if err != nil && Conflicted(err) && len(ConflictFiles(err)) > 0 && ctx.Err() == nil {
		c.conflict = conflictFailure(c, err)
		return nil
	}
	return err
}

// conflictFailure is a merge of the story's branch into its target that
// conflicted, as the landing and the trial before the gate both file it.
func conflictFailure(c *closeOut, err error) error {
	return failedFor(ReasonMergeConflict, fmt.Errorf("%s does not merge into %s without conflicts, which mw will not resolve for anybody: %w",
		c.branch, c.target, err))
}

// conflictedBeforeTheGate is what a close-out does with a branch the trial merge
// found to conflict: what it does with one the landing found to, with no gate run.
func (n Next) conflictedBeforeTheGate(ctx context.Context, c *closeOut, report *NextReport) (NextReport, error) {
	if ctx.Err() != nil {
		return n.interrupted(ctx, c, report)
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s does not merge into %s, so the rig's tests were not run", c.branch, c.target))
	return n.answerConflict(ctx, c, report, c.conflict, n.keepLandingError(ctx, c, report, c.conflict))
}

// answerConflict sends a branch that conflicts with its target back to rebase,
// hands the story back for its close-out alone on a host that starts no session,
// or stops it. kept is the landing error as the story's comment quotes it.
func (n Next) answerConflict(ctx context.Context, c *closeOut, report *NextReport, landErr error, kept string) (NextReport, error) {
	// Named in the send-back and in the refusal alike, and kept on the story for
	// mw report (mw-gq6.559).
	if line := n.recordConflictFiles(ctx, c, report, ConflictFiles(landErr)); line != "" {
		kept = line + "\n\n" + kept
	}
	whyNot := n.sendBack(ctx, c, report, landErr, kept)
	if c.gaveWay != nil || c.noRoom != "" {
		return n.handBackForGivingWay(ctx, c, report, "rebase it")
	}
	if whyNot == "" {
		return *report, nil
	}
	return n.stop(ctx, c, report, reasonOf(landErr), firstLine(landErr.Error()), "It was not sent back to rebase: "+whyNot+"\n\n"+kept)
}
