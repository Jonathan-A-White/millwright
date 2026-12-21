package application

import (
	"context"
	"fmt"
	"strings"
)

// leaveHeldOut takes out of the batch each story that has been held over its
// claim since the batch's queue was read, and is left as it is: held, claimed,
// queued, its branch at the origin. A finished run does not land a held story
// (mw-gq6.2104), and a batch that has taken one does not either; the story
// stays out of the queue, so the batch's records and its close do not touch it.
// mw release puts it back. A story that cannot be read is kept in the batch.
func (b BatchLand) leaveHeldOut(ctx context.Context, report *BatchReport) {
	n := b.Next
	if n.Tracker == nil {
		return
	}
	kept := report.Queue[:0:0]
	for _, s := range report.Queue {
		detail, err := n.Tracker.ShowStory(ctx, s.ID)
		if err != nil || !HeldOverClaim(detail) {
			kept = append(kept, s)
			continue
		}
		report.LeftHeld = append(report.LeftHeld, s)
		report.Notes = append(report.Notes, fmt.Sprintf("%s is held over its claim (held by %s), so this batch did not land it: its branch %s, its claim and its queue mark are as they were; mw release %s lets the next batch take it",
			s.ID, strings.TrimSpace(detail.Assignee), s.Branch, s.ID))
	}
	report.Queue = kept
}

// heldOverClaimLine is what a batch that merged nothing adds to its held line
// when stories held over their claims were left out of it.
func (r *BatchReport) heldOverClaimLine() string {
	if len(r.LeftHeld) == 0 {
		return ""
	}
	return fmt.Sprintf(": %s is held over its claim, so it was left out", strings.Join(storyIDs(r.LeftHeld), ", "))
}

// heldTakenNote is the note of a story held after a running batch took it: the
// batch lands it, unless the hold is over its claim, which the batch leaves held.
func heldTakenNote(detail StoryDetail, mark ClosingOut, rig string) string {
	said := "it was held after that batch took it, and the batch lands it, so it is not in this one"
	if HeldOverClaim(detail) {
		said = "it was held over its claim after that batch took it, and the batch leaves it held and does not land it, so it is not in this one either"
	}
	return fmt.Sprintf("%s is in %s, landing on %s since %s: %s", detail.Story.ID, mark.inBatchWords(rig), mark.By, mark.Since.UTC().Format(QueuedClock), said)
}
