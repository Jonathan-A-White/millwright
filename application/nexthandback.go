package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// CloseOutAgain reports whether a story was handed back by its close-out for
// its close-out alone (RunCloseOutAgain), as the run label on the story says:
// its merge slot was still held at the overall most a close-out waits, its
// claim, worktree and branch are kept, and it has no session until the next
// dispatch tick runs its close-out again. Read off the listing, as
// QueuedForBatch is, so that whatever walks the claimed stories can pass it
// over without asking the tracker again.
func CloseOutAgain(detail StoryDetail) bool {
	return hasLabel(detail.Labels, RunState+":"+RunCloseOutAgain)
}

// handBack is what a close-out does when its rig's merge slot was still held at
// the overall most it waits (ErrSlotCap, mw-gq6.467, reason ReasonMergeSlot), or
// when its host was far over its cores (HostBusyError, mw-gq6.903, reason
// ReasonHostBusy), in place of stopping: the
// session finished and its work is committed, so nothing about the story is at
// fault and nothing waits on the Mayor. The claim, the worktree and the branch
// are kept; run=close-out-again is recorded, with a comment and a ledger line
// saying why; and the next dispatch tick runs the close-out alone again, from
// the committed branch, never a fresh Builder session. Nothing is merged,
// pushed, mailed or dispatched.
func (n Next) handBack(ctx context.Context, c *closeOut, report *NextReport, reason Reason, why string) (NextReport, error) {
	if ctx.Err() != nil {
		return n.interrupted(ctx, c, report)
	}
	report.Why, report.Reason, report.HandedBack = why, reason, true

	note := fmt.Sprintf("%s %s\n\n"+
		"Nothing was merged and nothing was pushed, and nothing is wrong with the work: the claim, the worktree %s and the branch %s are kept, "+
		"and the next dispatch tick runs its close-out alone again from %s, not a new Builder session.",
		handedBackLead(n.Host, c.id, reason), why, c.worktree, c.branch, c.branch)
	// The run state first: it is what tells the dispatch, the sweep and another
	// close-out that the story waits for its close-out, not for a person.
	n.writeOrSay(ctx, c, report, "the run state", fmt.Sprintf("%s could not be recorded as %s=%s", c.id, RunState, RunCloseOutAgain),
		func() error {
			return n.Tracker.SetStoryState(ctx, c.id, RunState, RunCloseOutAgain, "("+string(reason)+") "+why)
		})
	n.writeOrSay(ctx, c, report, "the hand-back on the story", fmt.Sprintf("the hand-back could not be written on %s", c.id),
		func() error { return n.Tracker.CommentOnStory(ctx, c.id, note) })
	if err := n.ledger(ctx, c, report, NotLanded(reason, firstLine(why)+"; handed back for its close-out alone")); err != nil {
		report.Notes = append(report.Notes, err.Error())
	}
	n.commit(ctx, c, report)
	return *report, fmt.Errorf("closing out %s: %s; handed back, and the next dispatch tick runs its close-out alone again", c.id, why)
}

// handedBackLead begins the comment a hand-back writes on its story, which is
// where dispatch reads the reason back from (handedBackSaid).
func handedBackLead(host, id string, reason Reason) string {
	return fmt.Sprintf("mw next on %s handed %s back (%s):", host, id, reason)
}

// handedBackSaid is how dispatch says why a story's last close-out handed it
// back, when it runs that close-out again: the reason in the newest comment a
// hand-back (handedBackLead) or a hold on main's red left. A story whose comments
// cannot be read, or hold neither, is said only to have been handed back
// (mw-gq6.2249).
func handedBackSaid(ctx context.Context, tracker WorkTracker, id string) string {
	const said = "its last close-out handed it back"
	comments, err := tracker.StoryComments(ctx, id)
	if err != nil {
		return said
	}
	for i := len(comments) - 1; i >= 0; i-- {
		lead, _, _ := strings.Cut(comments[i].Text, "\n")
		if !strings.HasPrefix(lead, "mw next on ") {
			continue
		}
		_, rest, found := strings.Cut(lead, " handed "+id+" back")
		if !found {
			_, rest, found = strings.Cut(lead, " did not blame "+id)
		}
		if !found {
			continue
		}
		reason, ok := strings.CutPrefix(rest, " (")
		if !ok {
			return said
		}
		switch reason, _, _ = strings.Cut(reason, ")"); Reason(reason) {
		case ReasonMergeSlot:
			return said + " at the merge slot's overall most"
		default:
			return said + " (" + reason + ")"
		}
	}
	return said
}

// alreadyFixedOnMain is what a Builder writes in its closing comment when it found
// the bug fixed on the target branch before it began.
var alreadyFixedOnMain = regexp.MustCompile(`(?i)\balready\s+fixed\s+on\s+(?:the\s+)?(?:main|master|target)\b`)

// closeAsFixedOnMain is what a close-out does with a bug whose Builder committed
// nothing and wrote a closing comment saying it is fixed on main already
// (mw-gq6.869): it runs the story's spec on the rig's main, as dispatch does before
// a claim, and when it passes the story is closed as fixed, its clean worktree and
// its branch with no commits of its own are taken away, and nobody is asked. closed
// is false for anything else, and the refusal stands as it was; a re-run that
// fails or could not be made is a note. A grist example or any other check is not
// run here, nor is a story that is not a bug.
func (n Next) closeAsFixedOnMain(ctx context.Context, c *closeOut, report *NextReport, refusal Refusal) (NextReport, bool, error) {
	if refusal.Reason != ReasonNoCommits || n.Rechecks == nil || ctx.Err() != nil {
		return NextReport{}, false, nil
	}
	check, named, asked := bugCheck(c.detail, c.path.Files)
	if !asked || !named || check.IsExample() {
		return NextReport{}, false, nil
	}
	text, written, readErr := n.closingCommentTextOnStory(ctx, c, report, StartPoint(n.remote(), c.target))
	if readErr != nil {
		// The refusal stands as it was; the comment that might say the bug is fixed could not be read.
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %v, so whether it says the bug is fixed on %s was not known", c.id, readErr, c.target))
		return NextReport{}, false, nil
	}
	if !written || !alreadyFixedOnMain.MatchString(text) {
		return NextReport{}, false, nil
	}
	found, err := rerunUnderGate(ctx, n.Rechecks, n.GateLock, DispatchGateWait, n.Host, c.id, c.path.Rig, check.Spec, func(note string) {
		report.Notes = append(report.Notes, note)
	})
	switch {
	case err != nil:
		report.Notes = append(report.Notes, fmt.Sprintf("%s says the bug is fixed on %s, but its check was not re-run there: %s", c.id, c.target, firstLine(err.Error())))
		return NextReport{}, false, nil
	case !found.Passed && found.Void != "":
		report.Notes = append(report.Notes, fmt.Sprintf("%s says the bug is fixed on %s, but %s at %s could not say: %s", c.id, c.target, check, short(found.Sha), found.Void))
		return NextReport{}, false, nil
	case !found.Passed:
		report.Notes = append(report.Notes, fmt.Sprintf("%s says the bug is fixed on %s, but %s still fails there at %s", c.id, c.target, check, short(found.Sha)))
		return NextReport{}, false, nil
	case found.Skipped > 0:
		// A run that skipped tests may have skipped the bug's own: its pass is no
		// proof, so the story stays refused as it was (mw-gq6.2095, as mw-gq6.2093).
		report.Notes = append(report.Notes, fmt.Sprintf("%s says the bug is fixed on %s, but %s passes there at %s having skipped %d of %d %s: not proof",
			c.id, c.target, check, short(found.Sha), found.Skipped, found.Total(), plural(found.Total(), "test", "tests")))
		return NextReport{}, false, nil
	}

	one := FixedOnMain{StoryID: c.id, Spec: check.String(), Sha: found.Sha, Tests: found.Tests}
	report.FixedOnMain = &one
	outcome := one.reason()
	comment := fmt.Sprintf("mw next on %s ran %s (%s) on %s's %s after the Builder committed nothing and said the bug is fixed there already, "+
		"and it passes at %s, so the story is closed as fixed with nothing to land. Its worktree %s and its branch %s had no work of their own and are taken away.\n\nThe end of the run:\n%s",
		n.Host, check, check.Source, c.path.Rig, c.target, found.Sha, c.worktree, c.branch, strings.TrimSpace(found.Tail))
	n.writeOrSay(ctx, c, report, "the fixed-on-main comment", fmt.Sprintf("the comment could not be written on %s", c.id),
		func() error { return n.Tracker.CommentOnStory(ctx, c.id, comment) })
	// The steps after the comment are the landed tail's (landedtail.go).
	c.fixedOnMain = true
	t, s := n.singleTail(ctx, c, report)
	s.outcome, s.formulaWhat, s.nothingLanded = outcome, "fixed on "+c.target, true
	order := fixedOnMainFinish
	if s.passesOn = n.passesOn(ctx, c, report); s.passesOn {
		order = fixedOnMainPassingOn
	}
	t.walk(order, s)
	if s.closeErr != nil {
		return *report, true, fmt.Errorf("closing out %s: %s passes on %s, but the story could not be closed, so it is still open: %w", c.id, check, c.target, s.closeErr)
	}
	return *report, true, s.err
}

// giveBackOpen is the give-back of a stop whose story is worked again by the next
// dispatch tick (open steps, turn cap, harness crash and the rest): it reports
// whether the claim was given back, and whether the story is then left with no
// run state (mw-gq6.1409). The run state is cleared first, as the harness-stop
// give-back does (mw-gq6.1382), so that no open story is ever seen carrying
// run:blocked for the refused-open alarm to name; a state that cannot be cleared
// keeps the claim, and the stop records run:blocked on the claimed story as it
// does for every other.
func (n Next) giveBackOpen(ctx context.Context, c *closeOut, report *NextReport) (given, cleared bool, trouble []string) {
	if err := writeRetrying(ctx, n, report, "the clearing of the run state", func() error { return n.Tracker.ClearRunState(ctx, c.id) }); err != nil {
		return false, false, []string{fmt.Sprintf("the run state of %s could not be cleared, so its claim was kept: %v", c.id, err)}
	}
	if err := n.releaseOnStop(ctx, c.id, report); err != nil {
		// Cleared, claim kept: the blocked state is written below all the same.
		return false, false, []string{fmt.Sprintf("the claim on %s could not be given back: %v", c.id, err)}
	}
	return true, true, nil
}
