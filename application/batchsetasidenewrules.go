package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// retryOnNewRules is what a batch does before it hands a story back at once for
// a conflict with the target branch (ConflictsWithTarget, ConflictsWithLanded):
// it reads the rig's file again, and when the rules for merging say otherwise
// than they did as the batch began (mergeRules), it tries each such story again
// by them. A batch runs for as long as its gate does, and the rig's file is
// changed by the Mayor on another host meanwhile: batch 892 of lampas began
// before the entry for docs/lxx-align/eze.txt reached the host, and handed
// mw-u2w5klk.227 back to be rebased on a file the rig lists as regenerated when
// the batch ended (mw-gq6.1889). A story that merges by the rules now is no
// conflict with the target any more: it stays queued, and the next batch,
// reading the file as it is, merges it. A file that cannot be read, or a trial
// that cannot be made, leaves the story as the batch found it.
func (b BatchLand) retryOnNewRules(ctx context.Context, rigDir string, report *BatchReport) {
	n := b.Next
	if n.Rules == nil || n.Tracker == nil {
		return
	}
	var now *domain.MergeRules
	for i := range report.SetAside {
		s := &report.SetAside[i]
		if !(s.ConflictsWithTarget || s.ConflictsWithLanded) || s.HandedBack || s.ByFixer {
			continue
		}
		if now == nil {
			read, _, err := landingRequirementsFrom(ctx, n.Rules, report.Rig)
			if err != nil {
				report.Notes = append(report.Notes, fmt.Sprintf("the rig's file could not be read again before the stories that conflict with %s were handed back, so they are tried by the rules the batch began with: %v", report.Target, firstLine(err.Error())))
				return
			}
			rules := read.MergeRules()
			if fmt.Sprintf("%+v", rules) == fmt.Sprintf("%+v", report.mergeRules) {
				return
			}
			now = &rules
		}
		at := report.Base
		if s.ConflictsWithLanded && !s.ConflictsWithTarget {
			at = report.Commit
		}
		if !b.mergesBy(ctx, rigDir, at, *s, *now, report) {
			continue
		}
		s.ConflictsWithTarget, s.ConflictsWithLanded = false, false
		s.Why += "; the rig's file lists, since the batch read it, files that settle this conflict, and the story merges by them now, so it stays queued for the next batch"
		report.Notes = append(report.Notes, fmt.Sprintf("%s was not handed back to be rebased: the rig's file lists, since this batch read it, the files it conflicted in as regenerated or merged by union, and it merges by them onto %s now", s.ID, shortCommit(at)))
	}
}

// mergesBy says story s merges at commit at of the target branch by rules, in a
// landing worktree of its own, taken away again. A trial that cannot be made, or
// that fails other than for a conflict, says no, with a note.
func (b BatchLand) mergesBy(ctx context.Context, rigDir, at string, s BatchStory, rules domain.MergeRules, report *BatchReport) bool {
	n := b.Next
	dir, err := n.Landing.OpenLanding(ctx, rigDir, at)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("whether %s merges by the rig's file as it is now could not be tried: %s", s.ID, firstLine(err.Error())))
		return false
	}
	defer func() {
		if err := n.Landing.CloseLanding(ctx, rigDir, dir); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, err))
		}
	}()
	_, err = n.mergeBy(ctx, dir, s.Branch, rules)
	if err != nil && !Conflicted(err) {
		report.Notes = append(report.Notes, fmt.Sprintf("whether %s merges by the rig's file as it is now could not be tried: %s", s.ID, firstLine(err.Error())))
	}
	return err == nil
}
