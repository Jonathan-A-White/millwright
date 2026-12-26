package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// fixerDueAfterPush says story s, set aside by this batch, is one the batch gives
// its fixer once the green part has landed: it conflicts with the batch and not
// with the target branch (which no fixer can clear), and it was set aside before,
// so that this is the MaxBatchConflicts'th time and the next thing that would
// happen to it is its hand-back (mw-qqxlwm3.4).
func (s BatchStory) fixerDueAfterPush() bool {
	return len(s.Conflicts) > 0 && !s.ConflictsWithTarget && s.ConflictSetAsides >= MaxBatchConflicts
}

// fixAfterPush gives a batch that landed with some branches set aside its one
// fixer for the ones that conflicted for the MaxBatchConflicts'th time, once the
// green part has pushed. A story set aside beside branches that merge was never
// given the fixer before, and a steady arrival of green stories kept every batch
// mixed, so it was set aside again and handed back without the fixer having seen
// it (mw-qqxlwm3.4). The green part is already on the target: nothing the fixer
// does holds it. What the fixer merges is given its What's new line, tested as
// the batch now stands, and pushed after the first push; a fixer that fails, or
// merges nothing, or leaves a red batch, changes nothing that landed, and the
// stories stay set aside, to be handed back by handBackRepeaters. That gate's
// red is judged as the batch's other gates are (judgedGateOnTheBatch,
// mw-gq6.2273).
func (b BatchLand) fixAfterPush(ctx context.Context, dir, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) {
	if !b.mayFix() || !report.Landed || report.Fixer != nil {
		return
	}
	var due []string
	for _, s := range report.SetAside {
		if s.fixerDueAfterPush() {
			due = append(due, s.ID)
		}
	}
	if len(due) == 0 {
		return
	}
	n := b.Next
	// The green part is on the target: it is recorded before the fixer, which
	// may take a session's time, is waited for (mw-qqxlwm3.10).
	report.green.record(ctx, report)
	merged, aside := slices.Clone(report.Merged), slices.Clone(report.SetAside)
	tested, gate, gateLog, redAt, commit := report.Tested, report.Gate, report.GateLog, report.RedAt, report.Commit
	restore := func(why string) {
		report.Merged, report.SetAside = merged, aside
		report.Tested, report.Gate, report.GateLog, report.RedAt = tested, gate, gateLog, redAt
		report.Commit, report.Landed, report.Held = commit, true, ""
		if f := report.Fixer; f != nil {
			f.Merged = nil
		}
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %s; what the batch landed at %s stands, and %s stay set aside", report.Label(), why, shortCommit(commit), strings.Join(due, ", ")))
	}

	// The fixer is given the set-aside branches to merge, not a red batch: the
	// tests that passed on the green part are not what it is told of.
	report.Tested, report.Gate, report.GateLog = false, Checked{}, ""
	why := fmt.Sprintf("%s set aside for conflicts a second time, the rest of the batch having landed at %s", strings.Join(due, ", "), shortCommit(commit))
	ok := b.fix(ctx, dir, rigDir, rules, report, why, nr)
	report.Tested, report.Gate, report.GateLog = tested, gate, gateLog
	f := report.Fixer
	if !ok {
		held := report.Held
		restore("its fixer did not end well: " + firstLine(held))
		b.bundleFixer(ctx, dir, report)
		return
	}
	if f == nil || !f.Started || len(f.Merged) == 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: its fixer merged none of %s, which stay set aside", report.Label(), strings.Join(due, ", ")))
		return
	}
	if !b.noteFixerMerged(ctx, dir, rigDir, rules, report, nr) {
		held := report.Held
		restore("the What's new lines of what its fixer merged could not be written: " + firstLine(held))
		b.bundleFixer(ctx, dir, report)
		return
	}
	mainLabels, mainNotChecked := report.MainLabels, report.MainNotChecked
	// The batch has landed, so main's red holds nothing here (holdsOnMain).
	gated, _ := b.judgedGateOnTheBatch(ctx, dir, rigDir, report, nr, false)
	// What that gate found red is of what the fixer merged, never of the green
	// part the report's landing tells.
	report.RedAt, report.MainLabels, report.MainNotChecked = redAt, mainLabels, mainNotChecked
	switch {
	case gated.Err != nil:
		restore(fmt.Sprintf("the tests on what its fixer merged could not be run: %v", gated.Err))
		b.bundleFixer(ctx, dir, report)
		return
	case gated.Checked.NotRun || !gated.Checked.Passed:
		restore(fmt.Sprintf("the tests on what its fixer merged failed: `%s`", gated.Checked.Command))
		b.bundleFixer(ctx, dir, report)
		return
	}
	var byFixer []BatchStory
	for _, s := range report.Merged {
		if s.ByFixer {
			byFixer = append(byFixer, s)
		}
	}
	gained, err := b.gainedSteps(ctx, rigDir, byFixer, nr)
	if err != nil {
		restore(fmt.Sprintf("what its fixer merged could not be pushed to %s: %v", report.Target, firstLine(err.Error())))
		b.bundleFixer(ctx, dir, report)
		return
	}
	if len(gained) > 0 {
		var whys []string
		for _, s := range gained {
			whys = append(whys, s.ID+": "+s.Why)
		}
		restore("an epic gained a step while its fixer's work was tested, so that was not pushed: " + strings.Join(whys, "; "))
		for _, s := range gained {
			if i := slices.IndexFunc(report.SetAside, func(a BatchStory) bool { return a.ID == s.ID }); i >= 0 {
				report.SetAside[i].Why, report.SetAside[i].LacksEpic = s.Why, true
			}
		}
		b.bundleFixer(ctx, dir, report)
		return
	}
	head, err := n.Landing.RefHead(ctx, dir, "HEAD")
	if err == nil {
		err = n.pushRetrying(ctx, nr, dir, report.Target)
	}
	if err != nil {
		restore(fmt.Sprintf("what its fixer merged could not be pushed to %s: %v", report.Target, firstLine(err.Error())))
		b.bundleFixer(ctx, dir, report)
		return
	}
	// The tags the fixer's stories name are published as the first push's were,
	// and added to what that one published (mw-qqxlwm3.9).
	report.tags = report.tags.With(n.publishTags(ctx, nr, dir, report.Base, versionTagsOf(byFixer)))
	report.Commit = head
	report.Notes = append(report.Notes, fmt.Sprintf("%s: its fixer %s merged %s after the rest of the batch had landed, and %s now stands at %s",
		report.Label(), f.Name, strings.Join(f.Merged, ", "), report.Target, shortCommit(head)))
}

// versionTagsOf are the version tags the acceptance criteria of stories name,
// each once, in the order they are named.
func versionTagsOf(stories []BatchStory) []string {
	var named []string
	for _, s := range stories {
		for _, tag := range ACVersionTags(s.detail.Acceptance) {
			if !containsString(named, tag) {
				named = append(named, tag)
			}
		}
	}
	return named
}

// fixerWord is the sentence of a hand-back comment, after "did not merge into the
// batch", about whether the batch's fixer was given the story.
func (r BatchReport) fixerWord() string {
	switch {
	case r.Fixer != nil && r.Fixer.Started && len(r.Merged) > 0:
		return "the fixer the batch gave it once the rest had landed did not merge it either. "
	case r.Fixer != nil && r.Fixer.Started:
		return "the fixer the batch was given did not merge it either. "
	}
	return "a batch's fixer is given a batch before the push only when every branch in it conflicts, and it is given a story set aside beside branches that merge, for the second time, once those have landed. "
}
