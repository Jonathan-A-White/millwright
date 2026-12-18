package application

import (
	"context"
	"fmt"
	"strings"
)

// holdEpicOnTap is the Governor's Hold on an epic: its open, unclaimed stories
// are held, one HELD comment on the epic naming them and the Mayor mailed. A
// story a running batch holds is left as it is and named in the comment, or in
// the reason when no other story was held (mw-gq6.2039). notApplied mails why
// nothing was done.
func (i PosternInbox) holdEpicOnTap(ctx context.Context, m PosternInboxMessage, bead string, notApplied func(string) error) error {
	epic, err := i.Tracker.ShowEpic(ctx, bead)
	if err != nil {
		return notApplied(err.Error())
	}
	var held, inBatch []string
	for _, story := range epic.Stories {
		if story.IsEpic || !strings.EqualFold(strings.TrimSpace(story.Status), StatusOpen) || isClaimed(story) {
			continue
		}
		// A story a running batch holds is left as it is, and named (mw-gq6.2039).
		if mark, taken := batchHolding(story, i.now()); taken {
			inBatch = append(inBatch, fmt.Sprintf("%s left as it is, it is in %s (its lease holds until %s)",
				story.Story.ID, mark.inBatchWords(story.Merged().Rig), mark.Until.UTC().Format("15:04Z")))
			continue
		}
		if err := i.Tracker.HoldStory(ctx, story.Story.ID); err != nil {
			return notApplied(fmt.Sprintf("holding %s failed: %v", story.Story.ID, err))
		}
		held = append(held, story.Story.ID)
	}
	if len(held) == 0 && len(inBatch) > 0 {
		return notApplied("its open stories are all in a running batch, so none was held: " + strings.Join(inBatch, "; "))
	}
	if len(held) == 0 {
		return notApplied("it has no open, unclaimed stories")
	}
	comment := fmt.Sprintf("HELD: by the Governor via postern, txid %s: %d open stories held: %s", m.Txid, len(held), strings.Join(held, ", "))
	if len(inBatch) > 0 {
		comment += "; " + strings.Join(inBatch, "; ")
	}
	if err := i.Tracker.CommentOnStory(ctx, bead, comment); err != nil {
		return err
	}
	return i.mail(ctx, fmt.Sprintf("Held: %s", bead), comment)
}
