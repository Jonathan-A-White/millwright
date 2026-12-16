package application

import (
	"context"
	"fmt"
	"strings"
)

// isHandedBackHeld says a comment is the HELD: comment mw writes on a story a
// Builder handed back (handedBackHeld): mw's own hold, which no one on the
// Governor's word wrote, though the closing-comment line it quotes names him.
func isHandedBackHeld(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, HeldCommentPrefix+" the closing comment of ") &&
		strings.Contains(text, "hands it back ('"+MailHandedBack+"')")
}

// heldOnWhat is what a hold comment holds a story on, in a refusal's words: the
// Governor's word, or, for mw's own hand-back hold, the hand-back.
func heldOnWhat(text string) string {
	if isHandedBackHeld(text) {
		return "by mw for a hand-back, not on the Governor's say"
	}
	return "on the Governor's word"
}

// liftHandBackHold releases a story held for a hand-back once the Mayor has said
// it is to land (--met-by-mayor or --rescoped-by-mayor) and it is queued for
// batch landing: held, a batch would leave it out. A story held by anything else
// (a label, a hold on the Governor's word, a HELD: comment of a person) stays as
// it is.
func (n Next) liftHandBackHold(ctx context.Context, c *closeOut, report *NextReport) {
	if !n.mayorsWordGiven() || !c.detail.Held() {
		return
	}
	comments, err := n.Tracker.StoryComments(ctx, c.id)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the comments of %s could not be read to lift its hand-back hold: %v", c.id, err))
		return
	}
	handedBack := false
	var others []Comment
	for _, comment := range comments {
		if isHandedBackHeld(comment.Text) {
			handedBack = true
		} else {
			others = append(others, comment)
		}
	}
	// Judged without mw's own comment, which names the Governor in a line it quotes.
	if _, _, word := wordHold(c.id, others, nil, ""); !handedBack || word || hasHoldLabel(c.detail.Labels) {
		return
	}
	n.writeOrSay(ctx, c, report, "the lift of the hand-back hold", fmt.Sprintf("%s could not be released from its hand-back hold", c.id),
		func() error { return n.Tracker.ReleaseStory(ctx, c.id) })
	report.Notes = append(report.Notes, fmt.Sprintf("%s was held for a hand-back and is queued on the Mayor's word, so it is released and a batch takes it", c.id))
}
