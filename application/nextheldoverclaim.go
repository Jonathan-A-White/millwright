package application

import (
	"context"
	"fmt"
	"strings"
)

// ReasonHeldOverClaim is a close-out that found its story held while a Builder
// still held its claim (mw bd update --status deferred --over-claim): it lands
// nothing and leaves the story as it is (mw-gq6.2104).
const ReasonHeldOverClaim Reason = "held-over-claim"

// HeldOverClaim reports whether a story is held while someone still holds its
// claim. mw's own holds give the claim back with them (HoldStory unassigns,
// HoldClaimHeldBy gives it back held), so a held story that still has an
// assignee was held by hand over its claim, as mw bd --over-claim does.
func HeldOverClaim(detail StoryDetail) bool {
	return detail.Held() && strings.TrimSpace(detail.Assignee) != ""
}

// MailLeftHeld is the verdict of the mail of a close-out that left its story
// held (mw-gq6.2104).
const MailLeftHeld = "Left held"

// HeldOverClaimWhy is why a story held over its claim is not landed, said to
// whoever reads the refusal, the mail, and the Builder's own note.
func HeldOverClaimWhy(id, holder string) string {
	return fmt.Sprintf("%s is held while %s still holds its claim (it was held over the claim, mw bd --over-claim), "+
		"so it was not landed: its branch, its worktree and its claim are as the session left them. "+
		"A finished run does not land a held story; mw release %s lets it through, and mw next %s lands it then",
		id, holder, id, id)
}

// leaveHeldOrRecordRescope is the step of a close-out before it records anything
// of the Mayor's or lands: a story held over its claim while its session ran is
// left as it is (leaveHeld), and any other goes on to have its re-scope recorded.
func (n Next) leaveHeldOrRecordRescope(ctx context.Context, c *closeOut, report *NextReport) error {
	if HeldOverClaim(c.detail) {
		return n.leaveHeld(ctx, c, report)
	}
	return n.recordRescope(ctx, c, report)
}

// leaveHeld is the close-out of a story that is held over its claim: nothing is
// merged, tested, pushed, ledgered or closed, the story, its branch and its
// worktree stay as they are, and one mail to the Mayor says so. Its error is the
// reason the story did not land.
func (n Next) leaveHeld(ctx context.Context, c *closeOut, report *NextReport) error {
	why := HeldOverClaimWhy(c.id, strings.TrimSpace(c.detail.Assignee))
	report.Reason, report.Why = ReasonHeldOverClaim, why
	if n.Mailbox != nil {
		title := strings.Join(strings.Fields(c.detail.Story.Title), " ")
		if title == "" {
			title = c.id
		}
		mail := NewMessage{
			From:    SeatIdentity(MwSeat, n.Host),
			To:      MayorMailbox,
			Subject: MailLeftHeld + ": " + title,
			Body:    fmt.Sprintf("mw next on %s did not land %s: %s.\n", n.Host, c.id, why),
		}
		if err := n.sendMayorMail(ctx, c, report, mail, MailLeftHeld); err != nil {
			n.saidInEvents(ctx, report, c, fmt.Sprintf("the mail to %s about %s (left held) could not be sent: %v", MayorMailbox, c.id, err))
		}
	}
	return fmt.Errorf("closing out %s: %s (%s)", c.id, why, ReasonHeldOverClaim)
}

// WontLandSaid is what a Builder of a held story is told, in the note typed to
// its session and in the comment a hold over its claim writes: its work is
// kept, but finishing its run lands nothing while the story is held.
func WontLandSaid(id string) string {
	return fmt.Sprintf("The story is held, so a finished run will not land: mw next leaves a held story held, with its branch, its worktree and its claim as they are, and mw release %s lets it land. Stop, and do not close the story.", id)
}

// keptHeldOverSaid is the sentence a retry of a story held over its claim adds to
// its comment: the story was left held, as the hold asked.
func (r RetryReport) keptHeldOverSaid() string {
	if !r.keptHeldOver {
		return ""
	}
	return fmt.Sprintf(" The story was held over its claim, so the retry left it held rather than open: mw release %s lets the next dispatch tick take it.", r.StoryID)
}
