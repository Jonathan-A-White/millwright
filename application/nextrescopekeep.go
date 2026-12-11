package application

import (
	"context"
	"fmt"
	"strings"
)

// keptForTheMayor is what a no-closing-comment stop says when it keeps the
// claim for the Mayor rather than give it back, or "" when it gives it back as
// before (mw-gq6.1933). A story whose bead carries the Mayor's RESCOPED-BY-MAYOR
// comment is one he has taken up: its work is done and he answers it, so a new
// attempt would build finished work again, as the stub stop's hold says. A read
// of the comments that fails is not a no: the claim is kept, as every stop
// keeps it that cannot tell.
func (n Next) keptForTheMayor(ctx context.Context, c *closeOut, report *NextReport, reason Reason) string {
	if reason != ReasonNoClosingComment || n.Tracker == nil {
		return ""
	}
	comments, err := readRetrying(ctx, n, report, "the comments of "+c.id, func() ([]Comment, error) {
		return n.Tracker.StoryComments(ctx, c.id)
	})
	if err != nil {
		return fmt.Sprintf("The comments of %s could not be read to tell whether the Mayor re-scoped it (%v), so the claim is kept for the Mayor rather than given back for a new attempt.", c.id, err)
	}
	for _, comment := range comments {
		if strings.HasPrefix(strings.TrimSpace(comment.Text), RescopedMark) {
			return fmt.Sprintf("The bead carries the Mayor's %s comment, so the claim is kept for the Mayor rather than given back for a new attempt at finished work: "+
				"write the closing comment on the story after the branch's newest commit and run %s again.", RescopedMark, RescopeRecipe(c.id))
		}
	}
	return ""
}
