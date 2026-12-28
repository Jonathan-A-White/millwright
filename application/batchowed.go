package application

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// A batch landing closes every story before it runs the after-landing command
// and mails after it, so the gap is minutes long, and a closed story is looked
// at by nothing again. So a batch keeps the owed record of each story before it
// closes it, as a single close-out does (closeoutrecord.go), and mw dispatch
// finishes what a dead mw land left (mw-gq6.2176). A batch writes no story
// marks, so its record names a mark of the batch's own, which lasts as long as
// its process: while it stands the record is left alone.

// batchMarkName is the name a batch's mark is written under, which is no
// story's id.
func batchMarkName(rig string, number int) string {
	return "batch-" + rig + "-" + strconv.Itoa(number)
}

// owedMarks is where the batch keeps the records of the mails it owes. Run
// takes the marks from Next, so that no close-out mark is written for the batch.
func (b BatchLand) owedMarks() CloseOutMarks {
	if b.owing != nil {
		return b.owing
	}
	return b.Next.CloseOuts
}

// batchMarks are the marks a batch keeps its owed records through: they name
// the batch's own mark, which each record carries (keepMailRecord).
type batchMarks struct {
	CloseOutMarks
	mark  string
	after *batchAfter // what this process keeps of one story's steps (batchafter.go)
}

// keeper is the tail's Next with the batch's marks, which keeps and settles the
// records of the mails the batch owes; its CloseOuts is nil when the batch has
// no marks.
func (t *tail) keeper() Next {
	n := t.n
	n.CloseOuts = nil
	if marks := t.batch.land.owedMarks(); marks != nil {
		n.CloseOuts = batchMarks{CloseOutMarks: marks, mark: batchMarkName(t.batch.report.Rig, t.batch.report.Number)}
	}
	return n
}

// keeperOf is keeper for the record of s: written with the steps this process
// has kept of s, which a rewrite that cannot read the old record still holds.
func (t *tail) keeperOf(s *tailStory) Next {
	n := t.keeper()
	if marks, ok := n.CloseOuts.(batchMarks); ok {
		marks.after = s.after
		n.CloseOuts = marks
	}
	return n
}

// batchMail is the report the batch's Landed mail of s is made from.
func (t *tail) batchMail(s *tailStory) NextReport {
	b, report := t.batch, t.batch.report
	mailed := NextReport{
		StoryID: s.story.ID, Host: t.n.Host, Title: s.story.Title, Target: report.Target, Commits: s.story.Commits, Pushes: 1,
		Tags:   report.tags.ForStory(s.story.detail.Acceptance),
		Landed: true, How: Landed{Commit: s.story.Merge, FastForward: s.story.FastForward, Version: report.Version, Unioned: s.story.Unioned, Regenerated: s.story.Regenerated},
		TesterFiled: s.testerFiled,
		Ledger:      s.line, Closed: s.closed, DemoHeld: s.heldDemo, NotClosed: "see the batch's report",
		Notes: append([]string{fmt.Sprintf("landed by mw land in %s (%s), whose commit %s is on %s", report.Label(), strings.Join(b.together, ", "),
			shortCommit(report.Commit), report.Target)}, report.fixerNotes(s.story.ID)...),
		RunFolder: path.Join(BatchDir, report.Rig, strconv.Itoa(report.Number)) + "/",
	}
	mailed.Notes = append(mailed.Notes, s.notes...)
	if t.once != nil {
		carryAfterLanding(&mailed, t.once)
	}
	for _, step := range keptSteps {
		mailed.stepFailed(s.failed[step]...)
	}
	mailed.Notes = slices.Clip(mailed.Notes)
	return mailed
}

// carryAfterLanding puts on a batch's mail what the after-landing step, taken
// once for the batch, left for it: what mayorMail heads the mail by, and the
// notes of a command or a unit restart that did not go well, which mw next's own
// mail holds with the rest of its notes (mw-gq6.2252), and of everything else
// that did not go well in the checkout's and the command's steps (mw-gq6.2351).
func carryAfterLanding(mailed, once *NextReport) {
	mailed.AfterLandingSkipped = once.AfterLandingSkipped
	mailed.AfterLandingStopped = once.AfterLandingStopped
	mailed.UnitRestartFailed = once.UnitRestartFailed
	mailed.AfterLandingFailed = once.AfterLandingFailed
	if once.AfterLandingFailed != "" {
		mailed.Notes = append(mailed.Notes, once.AfterLandingFailed)
	}
	mailed.Notes = append(mailed.Notes, once.UnitRestartFailed...)
	mailed.stepFailed(once.StepFailures...)
}

// oweBatchMail keeps, before the batch closes s, the record of the findings and
// mail that come after the close, and writes the batch's mark first, so that no
// record is found with its batch not yet known to run.
func (t *tail) oweBatchMail(s *tailStory) {
	keeper := t.keeper()
	if keeper.CloseOuts == nil || keeper.Mailbox == nil {
		return
	}
	mark := CloseOutMark{Story: batchMarkName(t.batch.report.Rig, t.batch.report.Number), Since: keeper.now()}
	if err := keeper.CloseOuts.Write(t.ctx, mark); err != nil {
		s.report.Notes = append(s.report.Notes, fmt.Sprintf("the mark of %s could not be written, so no record is kept of the mail of %s: %v", t.batch.report.Label(), s.c.id, err))
		return
	}
	mailed := t.batchMail(s)
	noted := len(mailed.Notes)
	s.after = t.batchAfterOf(s)
	t.keeperOf(s).oweMail(t.ctx, s.c, &mailed)
	s.owed = true
	s.report.Notes = append(s.report.Notes, mailed.Notes[noted:]...)
}

// settleBatchMail takes away the records of the stories the batch closed, or
// left waiting for the Governor, once their mails are tried, the paced lists run
// and the grist smoke is made or begun (mw-gq6.2190). A story left open keeps
// its record for whoever closes it.
func (t *tail) settleBatchMail() {
	keeper := t.keeper()
	for _, s := range t.batch.stories {
		if s != nil && s.closeErr == nil {
			keeper.settleMail(t.ctx, s.c.id, t.batch.nr)
		}
	}
}

// batchOwing reports whether record was written by a batch landing, and whether
// that mw land still runs. Marks that cannot be read say it runs, so that a
// mail is never sent beside the batch's own on a guess. A record that cannot be
// understood is no batch's: sendOwedMail says it cannot be read.
func (d Dispatch) batchOwing(ctx context.Context, record string) (batch, running bool) {
	var owed owedMail
	if json.Unmarshal([]byte(record), &owed) != nil || owed.Batch == "" {
		return false, false
	}
	marks, err := d.CloseOuts.Read(ctx)
	if err != nil {
		return true, true
	}
	return true, slices.ContainsFunc(marks, func(m CloseOutMark) bool { return m.Story == owed.Batch })
}
