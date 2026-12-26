package application

import (
	"context"
	"fmt"
	"strings"
)

// claimSentBack is what a send-back does once its session has started: report
// takes the name the old session was moved aside to, and a story that is not in
// progress is put in progress under this host's claim, as a dispatch leaves it.
// A held story landed by hand stayed held otherwise, so mw note --to-builder
// took it for one nobody works (mw-gq6.2222).
//
// The status is read afresh: the close-out took its time. A story closed since
// is not reopened, and one held over its claim since is left as the hold asked
// (HeldOverClaim). The session is running whatever happens here, so what cannot
// be read or written is a note.
func (n Next) claimSentBack(ctx context.Context, c *closeOut, report *NextReport, aside string) {
	report.Aside = aside
	failure := fmt.Sprintf("%s could not be put in progress under the claim of %s", c.id, n.Host)
	story, err := readRetrying(ctx, n, report, "the story's status", func() (StoryDetail, error) { return n.Tracker.ShowStory(ctx, c.id) })
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %v", failure, err))
		n.saidInEvents(ctx, report, c, fmt.Sprintf("%s: %v", failure, err))
		return
	}
	if strings.EqualFold(strings.TrimSpace(story.Status), StatusInProgress) || story.Closed() || HeldOverClaim(story) {
		return
	}
	n.writeOrSay(ctx, c, report, "the claim", failure, func() error {
		if err := n.Tracker.ResumeClaim(ctx, c.id); err != nil {
			return err
		}
		return n.Tracker.HeartbeatClaim(ctx, c.id)
	})
}
