package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// UnrecordedFileName is the file in a story's run that a close-out leaves when
// it stopped a story and could not write all of it down: the comment on the
// story, the run=blocked state, the mail to the Mayor. It holds the outcome the
// close-out meant to record, so that mw dispatch, finding the pane dead, writes
// it down instead of taking the story for a session that died and refunding its
// attempt (mw-gq6.375).
const UnrecordedFileName = "close-out-unrecorded.json"

// JobCloseOutUnrecorded is the actor of the job event a close-out writes when
// what it meant to record could not be, kept apart from the other jobs.
const JobCloseOutUnrecorded = "close-out"

// The parts of a stopped close-out's record that can be left unwritten.
const (
	UnrecordedComment  = "comment"
	UnrecordedRunState = "run-state"
	UnrecordedMail     = "mail"
)

// UnrecordedOutcome is what a close-out meant to record of a stopped story and
// could not, with the parts still to write in Pending.
type UnrecordedOutcome struct {
	Story   string    `json:"story"`
	Host    string    `json:"host"`
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Reason  Reason    `json:"reason"`
	Why     string    `json:"why"`
	// Attempt is the attempt the close-out was closing, so that a file left by
	// an earlier attempt is never replayed over a later one.
	Attempt     int      `json:"attempt"`
	Comment     string   `json:"comment"`
	StateDetail string   `json:"state_detail"`
	MailFrom    string   `json:"mail_from"`
	MailTo      string   `json:"mail_to"`
	MailSubject string   `json:"mail_subject"`
	MailBody    string   `json:"mail_body"`
	Pending     []string `json:"pending"`
}

func (u UnrecordedOutcome) pending(part string) bool {
	for _, p := range u.Pending {
		if p == part {
			return true
		}
	}
	return false
}

// keepUnrecorded writes what a stopped close-out could not record to the run,
// says so in the events log, and returns the notes for what could not be kept
// either. A failure that is nowhere but a pane's stderr is lost when the pane
// exits.
func (n Next) keepUnrecorded(ctx context.Context, c *closeOut, report *NextReport, out UnrecordedOutcome) []string {
	var trouble []string
	text, err := json.MarshalIndent(out, "", "  ")
	if err == nil {
		_, err = n.Vault.PutRunFile(ctx, c.id, UnrecordedFileName, string(text)+"\n")
	}
	if err != nil {
		trouble = append(trouble, fmt.Sprintf("what the close-out could not record of %s could not be kept in its run: %v", c.id, err))
	} else {
		c.unrecorded = true
		report.Notes = append(report.Notes, fmt.Sprintf("%s could not be written to %s (%s): the outcome is kept at %s for mw dispatch to replay",
			c.id, strings.Join(out.Pending, ", "), out.Reason, n.Vault.RunFile(c.id, UnrecordedFileName)))
	}
	n.saidInEvents(ctx, report, c, fmt.Sprintf("%s stopped (%s) but %s could not be recorded: %s", c.id, out.Reason, strings.Join(out.Pending, ", "), firstLine(out.Why)))
	return trouble
}

// UnrecordedDoneKey is the key in the tracker's key-value store under which
// mw dispatch remembers which parts of a story's unrecorded outcome it has
// written, comma between: the file itself is evidence and is never rewritten.
func UnrecordedDoneKey(id string) string { return "unrecorded." + id }

// replayUnrecorded writes down what a close-out left in the run as unrecorded,
// when the story's session is dead: the comment, the run=blocked state and the
// mail to the Mayor, each once. It returns whether the story has such a record
// for its current attempt; if so the story is a refusal like any other and is
// never refunded, whether or not every part could be written this time. A part
// that cannot be written is a note and is tried again on the next tick.
func (d Dispatch) replayUnrecorded(ctx context.Context, detail StoryDetail, report *DispatchReport) bool {
	id := detail.Story.ID
	if d.Boot.Vault == nil {
		return false
	}
	text, err := d.Boot.Vault.ReadRunFile(ctx, id, UnrecordedFileName)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: its run's record of an unrecorded close-out could not be read, so its claim was kept: %v", id, err))
			return true
		}
		return false
	}
	var out UnrecordedOutcome
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: its run's record of an unrecorded close-out could not be understood, so its claim was kept: %v", id, err))
		return true
	}
	if out.Attempt != max(1, detail.Attempts) {
		return false
	}
	if d.Memory == nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: it has an unrecorded close-out to replay, but there is nowhere to remember what was replayed, so its claim was kept", id))
		return true
	}
	done, err := d.Memory.Note(ctx, UnrecordedDoneKey(id))
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: what was replayed of its unrecorded close-out could not be read, so its claim was kept: %v", id, err))
		return true
	}
	have := map[string]bool{}
	for _, part := range strings.Split(done, ",") {
		have[part] = true
	}
	mark := func(part string) {
		have[part] = true
		var all []string
		for _, p := range []string{UnrecordedComment, UnrecordedRunState, UnrecordedMail} {
			if have[p] {
				all = append(all, p)
			}
		}
		if err := d.Memory.SetNote(ctx, UnrecordedDoneKey(id), strings.Join(all, ",")); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: that its %s was replayed could not be remembered: %v", id, part, err))
		}
	}

	replayed := fmt.Sprintf("mw dispatch on %s found %s with a dead pane and the record its close-out left of %s (%s), and wrote it down late: ", d.Host, id, out.Outcome, out.Reason)
	for _, part := range []string{UnrecordedComment, UnrecordedRunState, UnrecordedMail} {
		if !out.pending(part) || have[part] {
			continue
		}
		var err error
		switch part {
		case UnrecordedComment:
			err = d.Tracker.CommentOnStory(ctx, id, replayed+"\n\n"+out.Comment)
		case UnrecordedRunState:
			err = d.Tracker.SetStoryState(ctx, id, RunState, RunBlocked, out.StateDetail)
		case UnrecordedMail:
			if d.Mailbox == nil {
				err = errors.New("this mw dispatch has no mailbox")
				break
			}
			_, err = d.Mailbox.Send(ctx, NewMessage{From: out.MailFrom, To: out.MailTo, Subject: out.MailSubject, Body: out.MailBody})
		}
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: the %s of its unrecorded close-out could not be replayed, tried again next tick: %v", id, part, err))
			continue
		}
		mark(part)
		report.Notes = append(report.Notes, fmt.Sprintf("%s: the %s of its unrecorded close-out (%s) was replayed", id, part, out.Reason))
	}
	return true
}

// LandedMailedField is the metadata key on a story holding the attempt whose
// closing mail has gone, where another host may yet close that story and would
// mail it again: owedMail.Sent is known to one host, this to all of them
// (mw-gq6.2179).
const LandedMailedField = "landed_mailed"

// markMailed writes on the story that the closing mail of c's attempt has gone.
// One that cannot be written is a note: that mail may then be sent twice.
func (n Next) markMailed(ctx context.Context, c *closeOut, report *NextReport) {
	n.writeOrSay(ctx, c, report, "that the mail has gone",
		fmt.Sprintf("that the mail of %s has gone could not be written on it, so another host may send it again", c.id),
		func() error {
			return n.Tracker.SetStoryMetadata(ctx, c.id, map[string]string{LandedMailedField: strconv.Itoa(c.attempt())})
		})
}

// owedMail is the record a close-out keeps (CloseOutMarks.Owe) before it closes
// a landed story and settles once it has mailed the Mayor and run the paced
// lists: what the mail and the findings filed with it need that the closed story
// no longer says. A record still there when its close-out's mark is gone is a
// close-out that ended before it was done, and mw dispatch finishes it
// (mw-gq6.2157, mw-gq6.2164); one that ended before its record was written is
// given one by the dispatch that closes the story (oweFoundLanded,
// mw-gq6.2162). It is this host's alone, as the mark is, since only here can it
// be told that the process is gone; that its mail has gone from another host is
// read from the story (LandedMailedField). A batch landing keeps one for each story
// before it closes it (mw-gq6.2176, batchowed.go). The close-out that ended
// before its record may have ended before its ledger line too, which the late
// finish then writes (ledgerFound, mw-gq6.2178).
type owedMail struct {
	Attempt int `json:"attempt"`
	// Tested is the Tester story's verdict, empty for any other story.
	Tested string `json:"tested,omitempty"`
	// Report is the close-out's report as it stood before the close.
	Report NextReport `json:"report"`
	// Sent is that no mail is left to send: it has gone, the story is closed, or
	// none was ever owed (a bug closed as fixed on the target branch whose
	// closing comment has nothing to pass on, or a Tester story found landed).
	// Whoever finds the record closes the story's formula and runs its paced
	// lists, and sends no second mail.
	Sent bool `json:"sent,omitempty"`
	// Batch names the mark of the batch landing that wrote the record, empty
	// for a single close-out, which is told by the story's own mark.
	Batch string `json:"batch,omitempty"`
	// Found is that mw dispatch made the record, the close-out having left none.
	Found bool `json:"found,omitempty"`
	// Unledgered is that the seat's ledger held no line saying the story landed
	// when mw dispatch came to finish it: its close-out ended before the line.
	Unledgered bool `json:"unledgered,omitempty"`
	// After is which of a batch's steps after the close are done (batchafter.go).
	After *batchAfter `json:"after,omitempty"`
	// NotRunSaid is that a late finish has told the Mayor of the batch's steps
	// not run, in a mail of this story's or one for its whole batch.
	NotRunSaid bool `json:"not_run_said,omitempty"`
}

// oweMail keeps the record of the mail c still owes. One that cannot be kept is
// a note: the close-out goes on as it did before there were records.
func (n Next) oweMail(ctx context.Context, c *closeOut, report *NextReport) {
	n.keepMailRecord(ctx, c, report, false)
}

func (n Next) keepMailRecord(ctx context.Context, c *closeOut, report *NextReport, sent bool) {
	if n.CloseOuts == nil || n.Mailbox == nil {
		return
	}
	record := owedMail{Attempt: c.attempt(), Tested: c.tested, Report: *report, Sent: sent}
	if of, ok := n.CloseOuts.(batchMarks); ok {
		record.Batch, record.After = of.mark, of.after
		// A record written again keeps the steps it says are done, and adds
		// of.after's, those of a write that did not go through among them. One
		// that cannot be read is written with of.after's alone (mw-gq6.2359).
		if owed, err := of.Owed(ctx); err == nil {
			var had owedMail
			if json.Unmarshal([]byte(owed[c.id]), &had) == nil && had.After != nil {
				if of.after != nil {
					for _, step := range of.after.Done {
						had.After.take(step)
					}
				}
				record.After = had.After
			}
		}
	}
	n.keepOwed(ctx, c.id, record, report)
}

// keepOwed writes the record of what id's close-out still owes. One that cannot
// be written is a note and the error.
func (n Next) keepOwed(ctx context.Context, id string, record owedMail, report *NextReport) error {
	text, err := json.Marshal(record)
	if err == nil {
		err = n.CloseOuts.Owe(ctx, id, string(text))
	}
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("that the mail of %s is still to be sent, or has gone, could not be kept: %v", id, err))
	}
	return err
}

// mailTried is what becomes of the record once the closing mail has been tried
// (unsent is why it did not go). A mail that went, or that of a story closed, is
// marked sent: the record is kept for the paced lists (releasePaced settles it)
// or for whoever closes a story a failed close left open. A story left open
// whose mail did not go still owes it. One left open whose mail went says so on
// itself too, since the host that closes it may be another.
func (n Next) mailTried(ctx context.Context, c *closeOut, report *NextReport, unsent error, open bool) {
	if open && unsent == nil && n.Mailbox != nil {
		n.markMailed(ctx, c, report)
	}
	if !open || unsent == nil {
		n.keepMailRecord(ctx, c, report, true)
	}
}

// owesMail is whether an earlier close-out of c's story left its mail owed, and
// no host has sent it since. Records that cannot be read are the error: no mail
// is sent on a guess, and the record is not to be taken away.
func (n Next) owesMail(ctx context.Context, c *closeOut) (bool, error) {
	if n.CloseOuts == nil || c.detail.LandedMailed == c.attempt() {
		return false, nil
	}
	owed, err := n.CloseOuts.Owed(ctx)
	if err != nil {
		return false, err
	}
	record, ok := owed[c.id]
	var kept owedMail
	return ok && (json.Unmarshal([]byte(record), &kept) != nil || !kept.Sent), nil
}

// settleMail takes the record of id's mail away, once nothing is left to do.
func (n Next) settleMail(ctx context.Context, id string, report *NextReport) {
	if n.CloseOuts == nil {
		return
	}
	if err := n.CloseOuts.Settle(ctx, id); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the record that the mail of %s was still to be sent could not be removed: %v", id, err))
	}
}

// sendsOwedMail is whether this dispatch has what a late finish needs.
func (d Dispatch) sendsOwedMail() bool {
	return !d.DryRun && d.CloseOuts != nil && d.Mailbox != nil && d.Boot.Vault != nil
}

// oweFoundLanded keeps, before mw dispatch closes a story it found landed
// already, the record of the findings and mail its close-out never got to
// (mw-gq6.2162), for sendFoundLanded and, failing that, a later tick. A record
// the close-out left says more, and is kept. A Tester story lands nothing and
// its verdict is its own to mail, so its record owes no mail (Sent): it is kept
// for the paced lists naming the story (mw-gq6.2284). It returns false when the
// records cannot be read or this one cannot be written: the story must then not
// be closed or held, since no later tick would know what it owes (mw-gq6.2321).
func (d Dispatch) oweFoundLanded(ctx context.Context, detail StoryDetail, found LandedAlready, report *DispatchReport) (mayClose bool) {
	if !d.sendsOwedMail() {
		return true
	}
	id := detail.Story.ID
	owed, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: whether its close-out left its mail owed could not be read, so it is not closed or held, tried again next tick: %v", id, err))
		return false
	}
	if _, kept := owed[id]; kept {
		return true
	}
	said := NextReport{StoryID: id, Host: d.Host, Title: detail.Story.Title, Target: found.Target, LandedEarlier: true}
	attempt := (&closeOut{id: id, detail: detail}).attempt()
	err = d.owedCloser().keepOwed(ctx, id, owedMail{Attempt: attempt, Report: said, Found: true, Sent: IsTesterStory(detail)}, &said)
	report.Notes = append(report.Notes, said.Notes...)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: with no record of what its close-out owes, it is not closed or held, tried again next tick", id))
	}
	return err == nil
}

// sendFoundLanded finishes, in the same tick, the story mw dispatch has just
// closed as landed already. What it cannot do, finishOwedMail tries again.
func (d Dispatch) sendFoundLanded(ctx context.Context, id string, report *DispatchReport) {
	if !d.sendsOwedMail() {
		return
	}
	owed, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: the mail its close-out owes could not be read, tried again next tick: %v", id, err))
		return
	}
	if record, kept := owed[id]; kept {
		if _, running := d.batchOwing(ctx, record); !running && d.sendOwedMail(ctx, id, record, report) {
			d.releaseOwedPaced(ctx, []string{id}, report)
		}
	}
}

// ledgerFound writes and commits, for a story whose record mw dispatch made,
// the ledger line its close-out never wrote, queues the chain stamp it never
// queued, and adds to the mail what that close-out did not run. A line that is
// there already stands, and is committed in case the close-out ended before
// committing it. Dispatch runs none of the rest that was missed: the home's own
// tick runs a missed deploy and stages a backend change it finds on main, and a
// smoke pages the Governor.
func (d Dispatch) ledgerFound(ctx context.Context, c *closeOut, owed *owedMail, said *NextReport) error {
	n := d.owedCloser()
	lines, err := n.Vault.ReadLedger(ctx, n.Seat)
	if err != nil {
		return fmt.Errorf("the %s seat's ledger could not be read: %w", n.Seat, err)
	}
	if !LedgerLandsStory(newestLedgerLine(lines, c.id), c.id) {
		// Recorded before the line is, so that a later tick, finding the line,
		// still says what was not run.
		owed.Unledgered = true
		n.keepOwed(ctx, c.id, *owed, said)
		if printed, err := n.Vault.ReadRunFile(ctx, c.id, ResultFileNameForAttempt(c.attempt())); err == nil {
			c.result, _ = ReadSessionResult(printed)
		}
		c.docsNote = closingDocs(c.comments).LedgerNote()
		late := NextReport{Notes: []string{"line written late by mw dispatch: the close-out ended before it"}}
		if err := n.ledger(ctx, c, &late, fmt.Sprintf("landed on %s already, found by mw dispatch", landedOn(c.target))); err != nil {
			return err
		}
		said.Ledger = late.Ledger
	}
	n.commit(ctx, c, said)
	n.sayFilesOfALandedStory(ctx, c, said)
	if owed.Unledgered {
		d.queueLateStamp(ctx, c, said)
		said.Notes = append(said.Notes, d.notRunSaid(ctx, c))
	}
	return nil
}

// queueLateStamp queues the chain stamp of a story whose close-out ended before
// its ledger line, unless one of its own is queued or sent already: the
// close-out queues it early in its tail, so it may well have. The commit stamped
// is the story branch's tip, which the target holds. One that cannot be queued
// is a note on the mail.
func (d Dispatch) queueLateStamp(ctx context.Context, c *closeOut, said *NextReport) {
	if d.Stamps == nil {
		return
	}
	has, err := d.Stamps.HasStamp(ctx, c.path.Rig, c.id, c.detail.ClaimedAt)
	if err != nil {
		said.Notes = append(said.Notes, fmt.Sprintf("chain stamp: not queued: whether one was queued already could not be read: %s", firstLine(err.Error())))
		return
	}
	if has {
		return
	}
	tip, _, landed := d.landedBranch(ctx, c.detail)
	if !landed {
		said.Notes = append(said.Notes, fmt.Sprintf("chain stamp: not queued: what %s landed could not be read on this host", c.branch))
		return
	}
	n := d.owedCloser()
	n.Stamps = d.Stamps
	n.queueStamp(ctx, c, said, Landed{Commit: tip})
}

// notRunSaid is the line of a late mail for what the close-out ended before.
// The after-landing command is left out of it when the story's commits are
// deployed, whoever ran it. A landing on an epic branch runs no command, smoke,
// stage or live check (epicAfterPush), so its line names the Tester alone.
func (d Dispatch) notRunSaid(ctx context.Context, c *closeOut) string {
	const ended = "its close-out ended before its ledger line: "
	if domain.IsEpicBranch(c.target) {
		return ended + "the Tester story was not run by its close-out"
	}
	also := d.stageAndCheckSaid(ctx, c)
	if by := d.deployedBy(ctx, c); by != "" {
		return ended + "the smoke and the Tester story were not run by its close-out (" + by + ", so they are deployed)" + also
	}
	return ended + "the after-landing command, the smoke and the Tester story were not run by its close-out" + also
}

// deployedBy is what says the story's commits are live: this host's deployed
// mark, or the record another host's deploy wrote (DeployClaim.Record). Empty
// when neither holds them, or neither can be read.
func (d Dispatch) deployedBy(ctx context.Context, c *closeOut) string {
	if d.Landing == nil {
		return ""
	}
	rig := c.path.Rig
	if d.Deployed != nil {
		if mark, err := d.Deployed.Built(ctx, deployedMark(rig)); err == nil && d.commitHolds(ctx, c, mark) {
			return "this host's deployed mark of " + rig + " holds its commits"
		}
	}
	if commit, host := d.DeployClaim.Deployed(ctx, rig); d.commitHolds(ctx, c, commit) {
		return fmt.Sprintf("%s put %s live at %s, which holds its commits", host, rig, shortCommit(commit))
	}
	return ""
}

// commitHolds says whether commit holds the story branch's work. Another host's
// deploy may be of a commit this checkout has not fetched: it is fetched for,
// once.
func (d Dispatch) commitHolds(ctx context.Context, c *closeOut, commit string) bool {
	if commit == "" {
		return false
	}
	_, holds, err := d.Landing.MergedInto(ctx, c.rigDir, c.branch, commit)
	if err != nil && d.Worktrees != nil && d.Worktrees.Fetch(ctx, c.rigDir) == nil {
		_, holds, err = d.Landing.MergedInto(ctx, c.rigDir, c.branch, commit)
	}
	return err == nil && holds
}

// stageAndCheckSaid ends the late mail's line with what else did not run: the
// live check, and the backend stage, which a close-out makes and dispatch does
// not. The stage is named as not made for a story that changed the backend and
// left out for one that did not. A host that names no backend for the rig, or
// cannot read what the story changed, cannot tell, and says the stage may not
// have run.
func (d Dispatch) stageAndCheckSaid(ctx context.Context, c *closeOut) string {
	const (
		check   = "; the live check may not have run either"
		unknown = "; the backend stage and the live check may not have run either"
	)
	rig := c.path.Rig
	if !d.LandedBackend.Wants(rig) {
		return unknown
	}
	changed, err := d.LandedBackend.TouchedByLanded(ctx, rig, c.branch)
	switch {
	case err != nil:
		return fmt.Sprintf("%s (whether its commits changed the backend of %s could not be read: %s)", unknown, rig, firstLine(err.Error()))
	case changed:
		return fmt.Sprintf("; nor did it stage the backend of %s, which its commits change%s", rig, check)
	}
	return check
}

// finishOwedMail does, for each story whose close-out on this host ended after
// it closed the story and before its mail, or before the close of a story mw
// dispatch then made, what was left: the formula closed,
// the findings of the closing comment filed and the mail sent to the Mayor. A
// close-out still running is left alone. What cannot be done now is a note and
// is tried again on the next tick. The paced lists are run once, after the last
// mail, naming all the stories finished, as a batch names all it closed
// (mw-gq6.2163).
func (d Dispatch) finishOwedMail(ctx context.Context, report *DispatchReport) {
	if !d.sendsOwedMail() {
		return
	}
	d.beginOwedSmokes(ctx, report)
	owed, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the mails close-outs still owe could not be read: %v", err))
		return
	}
	var finished []string
	for _, id := range slices.Sorted(maps.Keys(owed)) {
		marks, err := d.CloseOuts.Read(ctx)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("which close-outs still run could not be read, so no more mail one owes was sent: %v", err))
			break
		}
		if slices.ContainsFunc(marks, func(m CloseOutMark) bool { return m.Story == id }) {
			continue
		}
		// Read again: a close-out that ended since the first read has settled it.
		now, err := d.CloseOuts.Owed(ctx)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: the mail its close-out owes could not be read: %v", id, err))
			continue
		}
		record, still := now[id]
		if !still {
			continue
		}
		batch, running := d.batchOwing(ctx, record)
		if running {
			continue
		}
		if batch {
			// Read again: a batch that ended as its mark was read has settled it.
			if now, err = d.CloseOuts.Owed(ctx); err != nil {
				report.Notes = append(report.Notes, fmt.Sprintf("%s: the mail its batch owes could not be read: %v", id, err))
				continue
			}
			if record, still = now[id]; !still {
				continue
			}
		}
		if d.sendOwedMail(ctx, id, record, report) {
			finished = append(finished, id)
		}
	}
	d.releaseOwedPaced(ctx, finished, report)
}

// sendOwedMail is finishOwedMail for one story, the ledger line written first
// where it is mw dispatch's to write. A story not closed yet (nor a
// demo left waiting for the Governor) keeps its record: whatever closes it, a
// later tick finds it closed. A record of an earlier attempt is dropped. It
// returns whether the story is closed and mailed, so that all that is left is
// releaseOwedPaced, which its record waits for.
func (d Dispatch) sendOwedMail(ctx context.Context, id, record string, report *DispatchReport) (listsLeft bool) {
	left := func(what string, err error) {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: its close-out ended before its mail, and %s, tried again next tick: %v", id, what, err))
	}
	var owed owedMail
	if err := json.Unmarshal([]byte(record), &owed); err != nil {
		left("its record could not be understood", err)
		return false
	}
	detail, err := d.Tracker.ShowStory(ctx, id)
	if err != nil {
		left("the story could not be read", err)
		return false
	}
	n := d.owedCloser()
	said := owed.Report
	if owed.Attempt != max(1, detail.Attempts) {
		n.settleMail(ctx, id, &said)
		report.Notes = append(report.Notes, fmt.Sprintf("%s: the mail owed by the close-out of attempt %d was dropped, since the story has been taken again", id, owed.Attempt))
		return false
	}
	demo := isDemo(detail) && demoWaits(detail)
	if !detail.Closed() && !demo {
		return false
	}
	comments, err := d.Tracker.StoryComments(ctx, id)
	if err != nil {
		left("its comments could not be read", err)
		return false
	}
	path, err := detail.Path()
	if err != nil {
		left("its path could not be read", err)
		return false
	}
	rigDir := d.Rigs[path.Rig]
	c := &closeOut{
		id: id, detail: detail, path: path, comments: comments,
		rigDir: rigDir, worktree: WorktreeDir(rigDir, id), branch: StoryBranch(id),
		target: said.Target, tested: owed.Tested, findings: said.Findings,
		fixedOnMain: said.FixedOnMain != nil,
	}
	said.Closed, said.DemoHeld = !demo, demo
	// Sent by another host's close-out or dispatch, which this record cannot say.
	// That mail knew nothing of this host's batch (mw-gq6.2262).
	sentElsewhere := !owed.Sent && detail.LandedMailed == owed.Attempt
	noted := len(said.Notes)
	said.Notes = append(said.Notes, fmt.Sprintf("sent late by mw dispatch on %s: the close-out ended before this mail", d.Host))
	what := "landed"
	switch {
	case c.fixedOnMain:
		what = "fixed on " + c.target
	case c.tested != "":
		what = "was tested"
	}
	n.closeFormula(ctx, c, &said, what)
	failed := failuresSaid(said)
	lateFailed := d.springLateTester(ctx, c, &owed, &said)
	// Only now: a record springLateTester keeps is not yet one whose mail the
	// next tick may leave out (mw-gq6.2277).
	owed.Sent = owed.Sent || sentElsewhere
	// A demo left waiting is not closed, so it names no paced list and is done.
	done := func(from int) (listsLeft bool) {
		if demo {
			n.settleMail(ctx, id, &said)
		}
		report.Notes = append(report.Notes, said.Notes[from:]...)
		return !demo
	}
	notRun := stepsNotRunSaid(owed)
	if owed.Sent {
		// No second Landed mail: the tick's report says what was not run, and one
		// short mail says what the Landed mail that went could not.
		if err := d.mailWhatTheMailCouldNotSay(ctx, c, &owed, sentElsewhere, &said, failed, lateFailed, said.Notes[noted+1:]); err != nil {
			left("the mail of the steps not run could not be sent", err)
			return false
		}
		if notRun != "" {
			report.Notes = append(report.Notes, id+": "+notRun)
		}
		return done(noted + 1)
	}
	if notRun != "" {
		said.Notes = append(said.Notes, notRun)
	}
	if owed.Found {
		if err := d.ledgerFound(ctx, c, &owed, &said); err != nil {
			left("its ledger line could not be written", err)
			return false
		}
	}
	// As a close-out run again: what cannot be checked against the beads there are is not filed twice.
	verdict, block := n.closingMail(ctx, c, &said, true)
	if err := n.sendMayorMail(ctx, c, &said, n.mayorMail(c, &said, verdict, block), verdict); err != nil {
		left("the mail could not be sent", err)
		return false
	}
	// Another host may hold a record of this mail too.
	n.markMailed(ctx, c, &said)
	// Kept as sent until the lists are run, should this tick end before then.
	owed.Report, owed.Sent, owed.NotRunSaid = said, true, notRun != ""
	n.keepOwed(ctx, id, owed, &said)
	listsLeft = done(noted)
	report.Notes = append(report.Notes, fmt.Sprintf("%s: its close-out ended before its mail, so its findings were filed and its %s mail sent now", id, verdict))
	return listsLeft
}

// releaseOwedPaced is the landed tail's step stepPacedLists for a late finish:
// it runs, once, the paced lists the stories just found closed are on, and then
// settles their records, not before, so that a tick ending in the lists leaves
// them to the next. A batch's record that says its lists are run names none, and
// one whose grist smoke is still to be begun is kept for it.
func (d Dispatch) releaseOwedPaced(ctx context.Context, closed []string, report *DispatchReport) {
	if len(closed) == 0 {
		return
	}
	owed, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the records of the stories finished late could not be read, so their paced lists are run next tick: %v", err))
		return
	}
	records := map[string]owedMail{}
	var listed []string
	for _, id := range closed {
		var record owedMail
		if json.Unmarshal([]byte(owed[id]), &record) == nil {
			records[id] = record
		}
		if !records[id].pacedListsRun() {
			listed = append(listed, id)
		}
	}
	if d.Paced != nil && len(listed) > 0 {
		report.Notes = append(report.Notes, d.Paced.ReleaseAfter(ctx, listed)...)
	}
	n := d.owedCloser()
	for _, id := range closed {
		var said NextReport
		if record := records[id]; record.smokeStillOwed() {
			if !record.pacedListsRun() {
				record.After.Done = append(record.After.Done, stepPacedLists)
				n.keepOwed(ctx, id, record, &said)
			}
		} else {
			n.settleMail(ctx, id, &said)
		}
		report.Notes = append(report.Notes, said.Notes...)
	}
}

// owedCloser is what of a close-out sendOwedMail needs, made from the dispatch.
// The vault's adapter is also the seat's facts, errors register and check
// records, where it is asked for them. It reads no finding against main
// (Next.FindingChecks): that waits on the gate lock, which a tick does not.
func (d Dispatch) owedCloser() Next {
	n := Next{
		Tracker: d.Tracker, Vault: d.Boot.Vault, Mailbox: d.Mailbox, Events: d.Events, CloseOuts: d.CloseOuts,
		Host: d.Host, Seat: d.Boot.Seat, Rigs: d.Rigs, Now: d.Now, PushWait: d.PushWait, JoinFolds: d.JoinFolds,
		Tester: d.Tester, Rules: d.Rules,
	}
	if n.Rules == nil {
		n.Rules, _ = d.Boot.Vault.(EpicRules)
	}
	n.Files, _ = d.Boot.Vault.(VaultFiles)
	n.RigFacts, _ = d.Boot.Vault.(RigFactFiles)
	n.Errors, _ = d.Boot.Vault.(ErrorFiles)
	n.GateRecords, _ = d.Boot.Vault.(CheckRecords)
	return n
}
