package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// AttemptsField is the metadata a story carries to say how many times a session
// was started for it: every dispatch that got as far as a running session, and
// the rebase session mw next sends a conflicted story back to. A dispatch that
// fails before its session starts is not an attempt.
//
// AttemptsExhaustedField is the marker mw dispatch leaves once it has said a
// story used up its attempts, holding the count it said it at. It is what keeps
// that to once: a tick that finds it on a story says nothing again. It is
// cleared, on the story's next attempt, so that a story reset by hand and used
// up again is said again.
const (
	AttemptsField          = "attempts"
	AttemptsExhaustedField = "attempts_exhausted"
)

// AttemptsRefundedField counts the attempts a dead-pane reclaim has given back
// for a story, and MaxAttemptsRefunds is how many it gives: past that the
// reclaim leaves the count as it is, so a story whose session dies every time
// still reaches max_attempts and stops (mw-gq6.344). mw retry sets it back to
// 0, so a story the Mayor retried has its refunds again.
const (
	AttemptsRefundedField = "attempts_refunded"
	MaxAttemptsRefunds    = 2
)

// ClaimedAtField is the metadata a story carries to say when the claim it is
// held under was made, as UTC RFC 3339. bd keeps started_at from the first
// claim ever made, so a story given back and claimed again by another host
// still reads as started long ago; this is the time of the latest claim a
// dispatch made, written with the attempt it counts.
const ClaimedAtField = "claimed_at"

// SentBackAtField is the metadata a story carries to say when mw next last
// sent its branch back to a fresh session (to rebase, or to fix the merged
// tests), as UTC RFC 3339. The quiet alarm counts a sent-back story's silence
// from it, not from the claim, since the Sent back mail and the new session
// are the story being worked (mw-gq6.347).
const SentBackAtField = "sent_back_at"

// QueuedAtField is the metadata a story carries to say when mw next queued it
// for batch landing, as UTC RFC 3339: mw land merges the queue oldest first by
// it (plans/0117).
const QueuedAtField = "queued_at"

// FilesChangedField is the metadata a story carries to say which files its
// branch has changed from the target branch so far, comma separated, as mw next
// records them beside the Builder's session. A dispatch on any host reads it
// with the files key, so a file the key missed still keeps the stories that name
// it from starting beside this one (mw-gq6.406).
const FilesChangedField = "files_changed"

// ConflictFilesField is the metadata a story carries to say which files its
// branch last conflicted in when a landing merged it, comma-separated, as the
// landing read them before undoing the merge (mw-gq6.559). mw report names the
// commonest of them under a rig's merge-conflict refusals.
const ConflictFilesField = "conflict_files"

// BatchConflictsField is the metadata a story carries to count the batches that
// set it aside because it conflicts with them, as mw land writes it (mw-gq6.1631).
// A story that conflicts again after one batch set it aside is handed back to be
// rebased (MaxBatchConflicts), and not queued for the next batch to set aside.
const BatchConflictsField = "batch_conflicts"

// MaxBatchConflicts is how many batches may set a story aside for a conflict
// before the batch that sets it aside the last time hands it back to a Builder
// to rebase on its target branch.
const MaxBatchConflicts = 2

// DefaultMaxAttempts is how many times a story is tried when the config file
// says nothing: infrastructure/config.DefaultMaxAttempts is the same number.
const DefaultMaxAttempts = 3

// ReasonAttemptsExhausted is the code a story mw dispatch will not start again
// is marked blocked under: it has been tried as many times as a story may be.
const ReasonAttemptsExhausted Reason = "attempts-exhausted"

// RefusedPhrase is what a close-out's comment on a story says between "mw next
// on <host>" and the reason code it was refused for, so that the refusals
// recorded on a story can be read back out of its comments.
const RefusedPhrase = "did not close this story out ("

// maxAttempts is how many times a story may be started.
func (d Dispatch) maxAttempts() int {
	if d.MaxAttempts < 1 {
		return DefaultMaxAttempts
	}
	return d.MaxAttempts
}

// attemptFields is what a story is given when its attempt-th session has
// started: the count, when a dispatch made the claim it runs under (at, the
// zero time for a session that is not a new claim), and, when a tick had said
// the story used up its attempts, that mark cleared, because it is being tried
// again. A cause mw cause named for this attempt or a later one belongs to an
// earlier session numbered the same, before the count was lowered or reset by
// hand, so it is cleared too: a new attempt has no cause yet (mw-gq6.450). The
// story's own cause, when the close-out inferred it from the kind of the last
// refusal (InferredCausePrefix), is the earlier attempt's alone and is cleared
// as well, or a later refusal of a kind left for a hand mw cause would read as
// named (mw-gq6.1787); one a hand named stays. RefusalCausesField, the class the
// close-out recorded for each refused attempt, is not cleared (mw-gq6.2059).
func attemptFields(detail StoryDetail, attempt int, at time.Time) map[string]string {
	fields := map[string]string{AttemptsField: strconv.Itoa(attempt)}
	if !at.IsZero() {
		fields[ClaimedAtField] = at.UTC().Format(time.RFC3339)
	}
	if detail.Exhausted {
		fields[AttemptsExhaustedField] = ""
	}
	if detail.Cause != "" && strings.HasPrefix(detail.CauseWhy, InferredCausePrefix) {
		fields[CauseField], fields[CauseWhyField] = "", ""
	}
	kept, stale := map[int]string{}, false
	for named, class := range detail.AttemptCauses {
		if named >= attempt {
			stale = true
			continue
		}
		kept[named] = class
	}
	if stale {
		fields[AttemptCausesField] = attemptCausesText(kept)
	}
	return fields
}

// NextAttemptFields is what a story is given when its attempt-th session starts
// (attemptFields), for a caller outside the package that stands in for a dispatch.
func NextAttemptFields(detail StoryDetail, attempt int) map[string]string {
	return attemptFields(detail, attempt, time.Time{})
}

// recordAttempt counts a session started for a story that was not started by a
// dispatch — the rebase session mw next sends a conflicted story back to. It
// reports what could not be written.
func recordAttempt(ctx context.Context, tracker WorkTracker, detail StoryDetail) error {
	next := detail.Attempts + 1
	if err := tracker.SetStoryMetadata(ctx, detail.Story.ID, attemptFields(detail, next, time.Time{})); err != nil {
		return fmt.Errorf("the attempt could not be recorded as %s=%d: %w", AttemptsField, next, err)
	}
	return nil
}

// exhausted tells the Mayor a story has been started as many times as a story
// may be, once. The story is left unclaimed, exactly as it was found, and marked
// run=blocked under the code ReasonAttemptsExhausted, with one comment and one
// mail. A story already marked (AttemptsExhaustedField) has been told already, so
// a tick that finds it says nothing.
//
// The mark is written first and is what makes it once: a mark that cannot be
// written means nothing is said, and the next tick tries again; what is said
// after it and cannot be is a note on the report, and is not tried again.
func (d Dispatch) exhausted(ctx context.Context, detail StoryDetail, report *DispatchReport) {
	if detail.Exhausted {
		return
	}
	id, tried, most := detail.Story.ID, detail.Attempts, d.maxAttempts()
	own, uncounted := OwnAttempts(detail)
	unsaid := func(what string, err error) {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %s: %v", id, what, err))
	}

	if err := d.Tracker.SetStoryMetadata(ctx, id, map[string]string{AttemptsExhaustedField: strconv.Itoa(tried)}); err != nil {
		unsaid("it used up its attempts, and that could not be recorded, so nobody was told", err)
		return
	}

	var refusals []string
	comments, err := d.Tracker.StoryComments(ctx, id)
	if err != nil {
		unsaid("the refusals recorded on it could not be read, so the mail leaves them out", err)
	}
	for _, comment := range comments {
		if refusal, ok := refusalIn(comment.Text); ok {
			refusals = append(refusals, refusal)
		}
	}

	why := exhaustedWhy(tried, own, most, uncounted)
	comment := fmt.Sprintf("mw dispatch on %s did not start this story (%s): %s. It is left unclaimed and blocked, "+
		"and the Mayor has been told. It is started again only once its counter is reset by hand: "+
		"bd update %s --set-metadata %s=0", d.Host, ReasonAttemptsExhausted, why, id, AttemptsField)
	if err := d.Tracker.CommentOnStory(ctx, id, comment); err != nil {
		unsaid("the comment could not be written on it", err)
	}
	if err := d.Tracker.SetStoryState(ctx, id, RunState, RunBlocked, "("+string(ReasonAttemptsExhausted)+") "+why); err != nil {
		unsaid(fmt.Sprintf("it could not be recorded as %s=%s", RunState, RunBlocked), err)
	}
	if d.Mailbox == nil {
		return
	}

	title := strings.Join(strings.Fields(detail.Story.Title), " ")
	if title == "" {
		title = id
	}
	body := fmt.Sprintf("%s (%s): %s. "+
		"mw dispatch on %s did not start it again: it is unclaimed and marked %s=%s (%s).\n\n",
		id, title, why, d.Host, RunState, RunBlocked, ReasonAttemptsExhausted)
	if len(refusals) == 0 {
		body += "No refusal is recorded on the story.\n"
	} else {
		body += "The refusals recorded on the story, oldest first:\n"
		for _, refusal := range refusals {
			body += "  - " + refusal + "\n"
		}
	}
	body += fmt.Sprintf("\nTo have it tried again, once the cause is dealt with: bd update %s --set-metadata %s=0\n", id, AttemptsField)
	if _, err := d.Mailbox.Send(ctx, NewMessage{
		From:    SeatIdentity(MwSeat, d.Host),
		To:      MayorMailbox,
		Subject: MailBlocked + ": " + title,
		Body:    body,
	}); err != nil {
		unsaid("the mail to "+MayorMailbox+" could not be sent", err)
	}
}

// refusalIn reads the refusal a comment records — the reason code and the first
// line of why, as mw next wrote them — or reports that the comment is not one.
func refusalIn(comment string) (string, bool) {
	line, _, _ := strings.Cut(comment, "\n")
	at := strings.Index(line, RefusedPhrase)
	if at < 0 {
		return "", false
	}
	return clippedTo(line[at+len(RefusedPhrase)-1:], DispatchLogReasonLimit), true
}
