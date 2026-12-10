package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// SetAsidePrefix starts the comment a story taken out of the batch queue by
// hand carries, with the why the Mayor gave.
const SetAsidePrefix = "SET-ASIDE:"

// The comment opens HELD: as every hold's reason does, so that mw stuck leaves
// the story alone (HeldCommentPrefix).

// SetAside is mw land <rig> --set-aside <story> --why "...": it takes one story
// out of the rig's batch queue by hand, so that the next mw land takes the
// rest as one batch (mw-gq6.1541). The story's branch is kept, its claim is
// given back held, and a comment carries the why. Its run state stays queued,
// so that mw release puts it back in the queue.
type SetAside struct {
	Tracker WorkTracker
	Host    string
	Out     io.Writer
	// Now is the clock a running batch's mark is read against; time.Now when nil.
	Now func() time.Time
}

// Run sets story id of rig aside for why. A story of another rig, one not queued
// for batch landing, one a running batch has taken (mw-gq6.1761), or one with no why is refused and left as it was.
func (s SetAside) Run(ctx context.Context, rig, id, why string) error {
	why = strings.TrimSpace(why)
	if why == "" {
		return fmt.Errorf("setting %s aside: say why, with --why \"...\": the comment on the story carries it", id)
	}
	detail, err := s.Tracker.ShowStory(ctx, id)
	if err != nil {
		return fmt.Errorf("setting %s aside: %w", id, err)
	}
	switch path, perr := detail.Path(); {
	case perr != nil:
		return fmt.Errorf("setting %s aside: its path cannot be read: %w", id, perr)
	case path.Rig != rig:
		return fmt.Errorf("setting %s aside: it is a story of %s, not of %s", id, path.Rig, rig)
	}
	if !QueuedForBatch(detail) {
		return fmt.Errorf("setting %s aside: it is not queued for batch landing (status %s)", id, detail.Status)
	}
	if mark, taken := batchHolding(detail, s.now()); taken {
		return fmt.Errorf("setting %s aside: %s", id, mark.refusedForBatch(rig, id))
	}
	if strings.EqualFold(strings.TrimSpace(detail.Status), StatusHeld) {
		return fmt.Errorf("setting %s aside: it is held already: mw release %s puts it back in the queue", id, id)
	}
	if err := givenBackAs(ctx, s.Tracker, id, StatusHeld, holdQueued(ctx, s.Tracker, id, detail.Assignee, detail.ClaimedAt)); err != nil {
		return fmt.Errorf("setting %s aside: its claim could not be given back held: %w", id, err)
	}
	comment := fmt.Sprintf(HeldCommentPrefix+" %s %s\nmw land %s --set-aside on %s took it out of the batch queue. Its branch %s is kept at the origin, its claim was given back and the story is held: the next batch is made of the rest. mw release %s puts it back in the queue.",
		SetAsidePrefix, why, rig, s.Host, StoryBranch(id), id)
	if err := s.Tracker.CommentOnStory(ctx, id, comment); err != nil {
		return fmt.Errorf("setting %s aside: it is held, but the comment saying why could not be written: %w", id, err)
	}
	if s.Out != nil {
		fmt.Fprintf(s.Out, "%s is set aside: held, its branch %s kept; the next mw land %s makes its batch of the rest. mw release %s puts it back.\n", id, StoryBranch(id), rig, id)
	}
	return nil
}

func (s SetAside) now() time.Time {
	if s.Now == nil {
		return time.Now() //mw:realclock the default of the injected Now, used where none is set
	}
	return s.Now()
}

// holdQueued holds story id whoever holds its claim: a claim held by holder is
// given back held, guarded on holder, as another host's claim is. A story nobody
// holds has no claim to give back, and an empty holder would be read as this
// host's actor, so bd would refuse a guard naming one that is not there
// (mw-gq6.1661): it is held with HoldStory, which asks for the story to be
// unassigned.
func holdQueued(ctx context.Context, tracker WorkTracker, id, holder string, claimedAt time.Time) error {
	if holder == "" {
		return tracker.HoldStory(ctx, id)
	}
	return tracker.HoldClaimHeldBy(ctx, id, holder, claimedAt)
}

// countConflictSetAside is how many batches have set story id aside for a
// conflict, the one that is setting it aside now included (BatchConflictsField).
// It is read off the story itself, not the listing the batch began with, which
// an earlier batch of another host may have outdated; when it cannot be read the
// listing's is used, and the report says so.
func (b BatchLand) countConflictSetAside(ctx context.Context, id string, report *BatchReport) int {
	before := 0
	for _, s := range report.Queue {
		if s.ID == id {
			before = s.detail.BatchConflicts
		}
	}
	if detail, err := b.Next.Tracker.ShowStory(ctx, id); err == nil {
		before = detail.BatchConflicts
	} else {
		report.Notes = append(report.Notes, fmt.Sprintf("how many batches set %s aside before could not be read, so the listing's count of %d is used: %v", id, before, err))
	}
	return before + 1
}

// countSetAside counts this batch's setting story s aside, for whatever reason,
// on the story itself (BatchConflictsField), with the other metadata fields the
// reason has to record. A story the batches set aside again and again is handed
// back by handBackRepeaters, not queued for ever (mw-gq6.1631, mw-gq6.1632).
func (b BatchLand) countSetAside(ctx context.Context, s *BatchStory, report *BatchReport, fields map[string]string) {
	n := b.Next
	s.ConflictSetAsides = b.countConflictSetAside(ctx, s.ID, report)
	if fields == nil {
		fields = map[string]string{}
	}
	fields[BatchConflictsField] = strconv.Itoa(s.ConflictSetAsides)
	// A story mw retry gave a new attempt since the batch took it is not this
	// batch's to write on (mw-gq6.1735, mw-gq6.1739).
	if b.noLongerQueued(ctx, s.ID) {
		return
	}
	if werr := writeRetrying(ctx, n, nil, "the count of set-asides", func() error { return n.Tracker.SetStoryMetadata(ctx, s.ID, fields) }); werr != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("how many batches set %s aside, and the files it conflicted in, could not be recorded on it: %v", s.ID, werr))
	}
}

// uncountSetAsides takes back the counts mergeAll wrote for a batch that was
// handed on (mw-gq6.1920): the batch lands nothing, and the far host's batch
// merges the same stories again and counts any it sets aside itself, so this
// one's count is the second of the same set-aside and would hand the story back
// a batch early. Each story is given the count it had before, in the report too,
// where handBackRepeaters reads it.
func (b BatchLand) uncountSetAsides(ctx context.Context, report *BatchReport) {
	n := b.Next
	for i := range report.SetAside {
		s := &report.SetAside[i]
		if s.ConflictSetAsides == 0 {
			continue
		}
		before := s.ConflictSetAsides - 1
		s.ConflictSetAsides = before
		if b.noLongerQueued(ctx, s.ID) {
			continue
		}
		value := ""
		if before > 0 {
			value = strconv.Itoa(before)
		}
		fields := map[string]string{BatchConflictsField: value}
		if werr := writeRetrying(ctx, n, nil, "the count of set-asides, taken back", func() error { return n.Tracker.SetStoryMetadata(ctx, s.ID, fields) }); werr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the set-aside of %s by the batch that was handed on could not be taken back, so the far host's batch counts it again: %v", s.ID, werr))
		}
	}
}

// countConflict records that story s was set aside because merging it into the
// batch conflicted (said): why, the files, the count (countSetAside), and
// whether the conflict is with the target branch itself (conflictsWithTarget),
// which no later batch can clear (mw-gq6.1609).
func (b BatchLand) countConflict(ctx context.Context, s *BatchStory, said error, rigDir string, rules domain.MergeRules, report *BatchReport) {
	s.Conflicts = ConflictLines(said.Error())
	s.ConflictFiles = ConflictFiles(said)
	s.ConflictsWithTarget = b.conflictsWithTarget(ctx, rigDir, *s, rules, report)
	with := "the batch"
	if s.ConflictsWithTarget {
		with = report.Target + ", not the batch"
	}
	s.Why = "it conflicts with " + with + ": " + strings.Join(s.Conflicts, "; ")
	fields := map[string]string{}
	if len(s.ConflictFiles) > 0 {
		s.Why += ". " + ConflictedFilesLine(s.ConflictFiles)
		fields[ConflictFilesField] = strings.Join(s.ConflictFiles, ",")
	}
	b.countSetAside(ctx, s, report, fields)
}

// conflictsWithTarget says story s, whose merge into the batch conflicted, does
// not merge into the target branch as the batch found it either, without its
// batch mates. While nothing merged has moved the batch off its base the
// conflict was with the base itself; otherwise it is tried in a landing of its
// own, cut at the base and taken away again. A trial that cannot be made says
// no, with a note: the story stays queued, to be counted as before.
func (b BatchLand) conflictsWithTarget(ctx context.Context, rigDir string, s BatchStory, rules domain.MergeRules, report *BatchReport) bool {
	if report.allOnTarget() {
		return true
	}
	n := b.Next
	untried := func(err error) {
		report.Notes = append(report.Notes, fmt.Sprintf("whether %s conflicts with %s alone could not be tried, so it is taken to conflict with the batch: %s", s.ID, report.Target, firstLine(err.Error())))
	}
	dir, err := n.Landing.OpenLanding(ctx, rigDir, report.Base)
	if err != nil {
		untried(err)
		return false
	}
	defer func() {
		if err := n.Landing.CloseLanding(ctx, rigDir, dir); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, err))
		}
	}()
	_, err = n.mergeBy(ctx, dir, s.Branch, rules)
	if err != nil && !Conflicted(err) {
		untried(err)
	}
	return err != nil && Conflicted(err)
}

// setAsideSplit divides what the batch set aside into the stories that stay
// queued for the next batch and the ones handed back to a Builder to rebase.
func (r BatchReport) setAsideSplit() (queued, back []BatchStory) {
	for _, s := range r.SetAside {
		if s.HandedBack {
			back = append(back, s)
		} else {
			queued = append(queued, s)
		}
	}
	return queued, back
}

// handBackRepeaters answers a story that conflicts with the target branch itself
// (ConflictsWithTarget) at once (mw-gq6.1609), unless it is the batch's fixer's to
// merge (waitsOnItsFixer); and one set aside, for a conflict with the batch or any other reason, for the
// MaxBatchConflicts'th time. Only a batch of which every branch conflicts is given
// its fixer (landIn), so a story that conflicts beside branches that merge is
// never given it: it stayed run=queued, the next batch took it, it conflicted
// again and was set aside again, for as long as other stories kept the batch from
// being all conflicts (mw-5r3p30.1231 and .1221, batches 622 and 623 of lampas,
// mw-gq6.1631). What resolves that is a rebase, which is a Builder's: the run state
// is cleared and the claim given back, so that the next dispatch tick takes the
// story as a new attempt on its kept branch, and a comment names the files.
//
// A story that cannot be handed back is left queued, and the report says why.
func (b BatchLand) handBackRepeaters(ctx context.Context, report *BatchReport) {
	n := b.Next
	for i := range report.SetAside {
		s := &report.SetAside[i]
		atOnce := (s.ConflictsWithTarget || s.ConflictsWithLanded) && !report.waitsOnItsFixer()
		if (s.ConflictSetAsides < MaxBatchConflicts && !atOnce) || n.Tracker == nil {
			continue
		}
		cause := fmt.Sprintf("set aside for a conflict for the %s time", ordinal(s.ConflictSetAsides))
		if atOnce {
			cause = fmt.Sprintf("in conflict with %s, not the batch", report.Target)
			if s.ConflictsWithLanded {
				cause = fmt.Sprintf("in conflict with %s as the batch landed it at %s", report.Target, shortCommit(report.Commit))
			}
		}
		why, left := b.handBack(ctx, *s, report)
		if left {
			continue
		}
		if why != "" {
			report.Notes = append(report.Notes, fmt.Sprintf("%s was %s, but it could not be handed back to a Builder to rebase, so it stays queued: %s", s.ID, cause, why))
			continue
		}
		s.HandedBack = true
		if atOnce {
			s.Why += fmt.Sprintf("; no later batch could merge it, so it was handed back at once to a Builder to rebase on %s", report.Target)
		} else {
			s.Why += fmt.Sprintf("; %s, so it was handed back to a Builder to rebase on %s", cause, report.Target)
		}
		report.Notes = append(report.Notes, fmt.Sprintf("%s was handed back to a Builder to rebase on %s: %s", s.ID, report.Target, conflictedFilesOrNone(*s)))
	}
}

// leftToANewAttempt says story id is no longer queued for batch landing when
// the batch comes to act on it: mw retry gave it a new attempt, or a Builder or
// the Mayor took it, since the batch took it, and its run state and claim are
// that attempt's now (mw-gq6.1735). It is read fresh off the story, as
// landedNow is; a story that cannot be read is taken to be queued still, as it
// was before, so that a tracker that cannot answer is not a reason to leave it.
// A note in the report says the story was left alone.
func (b BatchLand) leftToANewAttempt(ctx context.Context, id string, report *BatchReport) bool {
	if !b.noLongerQueued(ctx, id) {
		return false
	}
	report.Notes = append(report.Notes, b.leftAloneNote(id))
	return true
}

// noLongerQueued is leftToANewAttempt's read without the note, for a step that
// only has to write nothing: the note is said once, by the step that acts on the
// story at the end of the run.
func (b BatchLand) noLongerQueued(ctx context.Context, id string) bool {
	n := b.Next
	if n.Tracker == nil {
		return false
	}
	detail, err := n.Tracker.ShowStory(ctx, id)
	return err == nil && !QueuedForBatch(detail)
}

// waitsOnItsFixer says nothing of the batch merged and it was given its fixer,
// started or not: that fixer is what answers its conflicts, and the batch, held,
// is tried again (mw-gq6.503, mw-gq6.472, mw-2891blf.19). What conflicts is then
// handed back only on its MaxBatchConflicts'th set-aside.
func (r BatchReport) waitsOnItsFixer() bool {
	return len(r.Merged) == 0 && r.Fixer != nil
}

// handBack takes story s off the batch queue, gives its claim back and says on
// it why; what it returns is why it could not, empty when it did, and whether
// the batch left it alone, as giveBack does.
func (b BatchLand) handBack(ctx context.Context, s BatchStory, report *BatchReport) (why string, left bool) {
	n := b.Next
	if why, left := b.giveBack(ctx, s, report); why != "" || left {
		return why, left
	}
	var comment string
	switch {
	case s.ConflictsWithLanded:
		comment = handedBackOnLandedMainComment(s, report, n.remote())
	case s.ConflictsWithTarget:
		comment = fmt.Sprintf("Handed back by %s to a Builder to rebase on its target branch: this story conflicts with %s, not the batch (%s)\n%s\n"+
			"Its branch %s does not merge into %s even without the batch's other stories, so no later batch can merge it. "+
			"Rebase %s onto %s, resolve the conflicts above, run the suite and commit. Its run state %s is cleared and its claim given back, so the next dispatch tick takes it as a new attempt, and once its work is committed `mw next` queues it for the next batch again.",
			report.Label(), report.Target, firstLine(s.Why), conflictedFilesOrNone(s), StoryBranch(s.ID), report.Target, StoryBranch(s.ID), StartPoint(n.remote(), report.Target), RunState+":"+RunQueued)
	case len(s.Conflicts) == 0:
		comment = fmt.Sprintf("Handed back by %s to a Builder: this story was set aside by %d batches, for a reason other than a merge conflict (%s)\n"+
			"A batch takes a story's branch %s from the rig's origin and merges it as it stands, and could not. Mend what is said above (a branch not at the origin is pushed again, a commit signed as a machine's work is reworded without its Co-Authored-By trailer or Generated-with line), run the suite and commit. "+
			"Its run state %s is cleared and its claim given back, so the next dispatch tick takes it as a new attempt, and once its work is committed `mw next` queues it for the next batch again.",
			report.Label(), s.ConflictSetAsides, firstLine(s.Why), StartPoint(n.remote(), StoryBranch(s.ID)), RunState+":"+RunQueued)
	default:
		comment = fmt.Sprintf("Handed back by %s to a Builder to rebase on its target branch: this story was set aside for a merge conflict by %d batches (%s)\n%s\n"+
			"Its branch %s did not merge into the batch made on %s, and %s"+
			"Rebase %s onto %s, resolve the conflicts above, run the suite and commit. Its run state %s is cleared and its claim given back, so the next dispatch tick takes it as a new attempt, and once its work is committed `mw next` queues it for the next batch again.",
			report.Label(), s.ConflictSetAsides, firstLine(s.Why), conflictedFilesOrNone(s), StoryBranch(s.ID), report.Target, report.fixerWord(), StoryBranch(s.ID), StartPoint(n.remote(), report.Target), RunState+":"+RunQueued)
	}
	if err := writeRetrying(ctx, n, nil, "the hand-back note", func() error { return n.Tracker.CommentOnStory(ctx, s.ID, comment) }); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was handed back, but the comment naming the conflicted files could not be written on it: %v", s.ID, err))
	}
	return "", false
}

// conflictedFilesOrNone is the line of a hand-back comment naming the files s
// conflicted in.
func conflictedFilesOrNone(s BatchStory) string {
	if line := ConflictedFilesLine(s.ConflictFiles); line != "" {
		return line
	}
	return "the files were not named by the merge"
}

// giveBack takes story s off the batch queue: its run state is cleared and its
// claim given back, so that the next dispatch tick takes it as a new attempt;
// what it returns is why it could not, empty when it did, and whether the batch
// left it alone because it is no longer the attempt the batch took.
//
// The story is read once, and what is read (that it is still queued, and who
// holds it) is what the one write is conditional on: mw retry landing between
// the read and the write leaves the story as the retry made it, and the batch
// says so (mw-gq6.1738, mw-gq6.1735). The run state goes with the claim, in that
// write, as it went first before (mw-gq6.1382): no open story is ever seen
// carrying run:queued.
func (b BatchLand) giveBack(ctx context.Context, s BatchStory, report *BatchReport) (why string, left bool) {
	n := b.Next
	holder, claimedAt := s.detail.Assignee, s.detail.ClaimedAt
	if detail, err := n.Tracker.ShowStory(ctx, s.ID); err == nil {
		if !QueuedForBatch(detail) {
			report.Notes = append(report.Notes, b.leftAloneNote(s.ID))
			return "", true
		}
		if strings.EqualFold(strings.TrimSpace(detail.Status), StatusHeld) {
			b.leaveHeld(ctx, s, report)
			return "", true
		}
		holder, claimedAt = detail.Assignee, detail.ClaimedAt
	}
	err := writeRetrying(ctx, n, nil, "the give-back of the claim on "+s.ID, func() error {
		err := n.Tracker.ReleaseQueuedHeldBy(ctx, s.ID, holder, claimedAt)
		if errors.Is(err, ErrStoryMovedOn) {
			left = true
			return nil
		}
		return givenBackAs(ctx, n.Tracker, s.ID, StatusOpen, err)
	})
	if left {
		report.Notes = append(report.Notes, b.leftAloneNote(s.ID))
		return "", true
	}
	if err != nil {
		// Queued again, so that it is not left claimed with no run state for the sweep to find.
		if serr := n.Tracker.SetStoryState(ctx, s.ID, RunState, RunQueued, "handing it back failed: "+firstLine(err.Error())); serr != nil {
			return fmt.Sprintf("its claim could not be given back: %v (and run=%s could not be written again: %v)", err, RunQueued, serr), false
		}
		return fmt.Sprintf("its claim could not be given back: %v", err), false
	}
	return "", false
}

// leaveHeld leaves story s as it is: it was held, by mw land --set-aside or any
// written reason, after the batch took it, and handing it back would open it
// for the next dispatch tick against the hold (mw-gq6.1818). Its run state stays
// queued, as a set-aside leaves it, so that mw release puts it back in the queue
// and a later batch answers what this one meant to. A comment on the story names
// the hold, and the report says the story was left held.
func (b BatchLand) leaveHeld(ctx context.Context, s BatchStory, report *BatchReport) {
	n := b.Next
	hold := "no reason was written"
	if comments, err := n.Tracker.StoryComments(ctx, s.ID); err == nil {
		for i := len(comments) - 1; i >= 0; i-- {
			if IsHoldComment(comments[i].Text) {
				hold = "its hold reads: " + firstLine(strings.TrimSpace(comments[i].Text))
				break
			}
		}
	}
	comment := fmt.Sprintf("%s left this story held: it was to be taken off the batch queue and handed back to a Builder, but the story was held after the batch took it (%s), so the batch changed nothing. "+
		"Its run state %s is kept: mw release %s puts it back in the queue, and the next batch answers it again.",
		report.Label(), hold, RunState+":"+RunQueued, s.ID)
	if err := writeRetrying(ctx, n, nil, "the note that it was left held", func() error { return n.Tracker.CommentOnStory(ctx, s.ID, comment) }); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was left held, but the comment saying why could not be written on it: %v", s.ID, err))
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s was held after this batch took it (%s), so the batch left it held and did not hand it back", s.ID, hold))
}

// leftAloneNote is the note that the batch left story id alone: it was taken by
// this batch, but a new attempt was given it since.
func (b BatchLand) leftAloneNote(id string) string {
	return fmt.Sprintf("%s was taken by this batch, but it is no longer queued for batch landing (a new attempt was given it since), so the batch left it alone", id)
}

// ordinal says a count as a word: "second", "third", "4th".
func ordinal(n int) string {
	switch n {
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return fmt.Sprintf("%dth", n)
}
