package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// tryOnLandedMain tries each story a landed batch set aside for a conflict on the
// main that batch landed, as a merge in a landing worktree cut at the batch's
// commit and taken away again (mw-gq6.1833). What conflicted with the batch's
// other stories may be a conflict with main itself now that they are on it, which
// no later batch can clear: such a story is marked ConflictsWithLanded, for
// handBackRepeaters to hand to a Builder at once, with the files this merge
// conflicted in. A story that merges stays queued, as before; a trial that cannot
// be made leaves it queued, with a note. A batch that landed nothing, a story set
// aside for no conflict (a red gate), one handed back already, and one the
// batch's fixer merged are not tried.
func (b BatchLand) tryOnLandedMain(ctx context.Context, rigDir string, rules domain.MergeRules, report *BatchReport) {
	n := b.Next
	if !report.Landed || report.Commit == "" || n.Tracker == nil {
		return
	}
	for i := range report.SetAside {
		s := &report.SetAside[i]
		if len(s.Conflicts) == 0 || s.ConflictsWithTarget || s.HandedBack || s.ByFixer {
			continue
		}
		if b.noLongerQueued(ctx, s.ID) {
			continue // a new attempt is not this batch's to try; noteSetAside says so
		}
		files, conflicts := b.conflictsOnLandedMain(ctx, rigDir, *s, rules, report)
		if !conflicts {
			continue
		}
		s.ConflictsWithLanded = true
		if len(files) > 0 {
			s.ConflictFiles = files
		}
		s.Why += fmt.Sprintf("; it also conflicts with %s as this batch landed it at %s: %s", report.Target, shortCommit(report.Commit), conflictedFilesOrNone(*s))
	}
}

// conflictsOnLandedMain says story s does not merge onto the commit the batch
// landed, and in which files. A trial that cannot be made says no, with a note.
func (b BatchLand) conflictsOnLandedMain(ctx context.Context, rigDir string, s BatchStory, rules domain.MergeRules, report *BatchReport) ([]string, bool) {
	n := b.Next
	untried := func(err error) {
		report.Notes = append(report.Notes, fmt.Sprintf("whether %s conflicts with %s as the batch landed it at %s could not be tried, so it stays queued: %s", s.ID, report.Target, shortCommit(report.Commit), firstLine(err.Error())))
	}
	dir, err := n.Landing.OpenLanding(ctx, rigDir, report.Commit)
	if err != nil {
		untried(err)
		return nil, false
	}
	defer func() {
		if err := n.Landing.CloseLanding(ctx, rigDir, dir); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, err))
		}
	}()
	_, err = n.mergeBy(ctx, dir, s.Branch, rules)
	if err == nil {
		return nil, false
	}
	if !Conflicted(err) {
		untried(err)
		return nil, false
	}
	return ConflictFiles(err), true
}

// handedBackOnLandedMainComment is the hand-back comment of a story that
// conflicts with the main its batch landed.
func handedBackOnLandedMainComment(s BatchStory, report *BatchReport, remote string) string {
	return fmt.Sprintf("Handed back by %s to a Builder to rebase on its target branch: this story conflicts with %s as this batch landed it at %s (%s)\n%s\n"+
		"Its branch %s did not merge into the batch, and does not merge into %s now that the batch is on it, so no later batch can merge it. "+
		"Rebase %s onto %s, resolve the conflicts above, run the suite and commit. Its run state %s is cleared and its claim given back, so the next dispatch tick takes it as a new attempt, and once its work is committed `mw next` queues it for the next batch again.",
		report.Label(), report.Target, shortCommit(report.Commit), strings.TrimSpace(firstLine(s.Why)), conflictedFilesOrNone(s),
		StoryBranch(s.ID), report.Target, StoryBranch(s.ID), StartPoint(remote, report.Target), RunState+":"+RunQueued)
}
