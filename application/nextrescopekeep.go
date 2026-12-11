package application

import (
	"context"
	"fmt"
	"strings"
)

// keptForTheMayor is what a no-closing-comment, acceptance-changed, grist-example-unproved or open-steps stop says
// when it keeps the claim for the Mayor rather than give it back, or "" when it
// gives it back as before (mw-gq6.1933, mw-gq6.1936). A story whose bead
// carries the Mayor's RESCOPED-BY-MAYOR comment is one he has taken up: its work is done and he answers it, so a new
// attempt would build finished work again, as the stub stop's hold says. A read
// of the comments that fails is not a no: the claim is kept, as every stop
// keeps it that cannot tell. An acceptance-changed stop on such a story is the
// Mayor's own run of the re-scope recipe before his closing comment stands
// (mw-gq6.1936): it tells him to write one and run the recipe again, so the claim
// waits for him rather than go to the next dispatch tick. So does a
// grist-example-unproved stop (mw-gq6.1945): the eval line it asks for goes in
// the closing comment, which the Mayor writes. So does an open-steps stop
// (mw-gq6.1946): the Mayor's run of the recipe without --rescoped-by-mayor or
// --met-by-mayor, or before his closing comment, leaves the formula's steps open
// on work that is done, and a new attempt would build it again. The other
// reasons givesBackOpen names leave work for a new attempt, so they give the
// claim back.
func (n Next) keptForTheMayor(ctx context.Context, c *closeOut, report *NextReport, reason Reason) string {
	if (reason != ReasonNoClosingComment && reason != ReasonAcceptanceChanged && reason != ReasonGristExampleUnproved && reason != ReasonOpenSteps) || n.Tracker == nil {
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

// handOnUnlessKept decides, before the continue note is written, whether the
// stop keeps the claim for the Mayor (keptForTheMayor), and writes the note that
// the next attempt continues the branch only when it does not: no next attempt
// follows a kept claim, so neither the note nor the line of the stop's comment
// that tells of it is made (mw-gq6.1947). A stop that is handed back or held as
// a stub never keeps the claim this way, as the close-out's chain reads it.
func (n Next) handOnUnlessKept(ctx context.Context, c *closeOut, report *NextReport, reason Reason, handedBack bool) (continues bool, keep string) {
	if handedBack {
		return false, ""
	}
	if reason != ReasonStubClosingComment {
		if keep = n.keptForTheMayor(ctx, c, report, reason); keep != "" {
			return false, keep
		}
	}
	return n.handOn(ctx, c, report, reason), ""
}
