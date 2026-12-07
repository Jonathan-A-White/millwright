package application

import (
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// newestClosingComment is the position of the newest comment that eligible
// accepts and isClosingComment reads as a closing comment, -1 when there is
// none. A later comment that repeats the headings only to say it adds nothing
// beyond the closing comment (a gate update's 'For the rig memory: nothing
// beyond the above') is passed over for the comment it points to; when no other
// comment is one, it stands (mw-gq6.1898).
func newestClosingComment(comments []Comment, eligible func(Comment) bool) int {
	for _, skipPointingBack := range []bool{true, false} {
		at := -1
		for i, comment := range comments {
			if !eligible(comment) || !isClosingComment(comment.Text) || skipPointingBack && memoryPointsBack(comment.Text) {
				continue
			}
			if at < 0 || comment.Created.After(comments[at].Created) {
				at = i
			}
		}
		if at >= 0 {
			return at
		}
	}
	return -1
}

// memoryPointsBack says whether the first line of the comment's 'For the rig
// memory:' section says it adds nothing to an earlier comment
// (domain.PointsBack).
func memoryPointsBack(text string) bool {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		at := strings.Index(strings.ToLower(lines[i]), strings.ToLower(RigMemoryMarker))
		if at < 0 {
			continue
		}
		rest := append([]string{lines[i][at+len(RigMemoryMarker):]}, lines[i+1:]...)
		for _, raw := range rest {
			if line := unfenced(strings.TrimSpace(domain.TrimListMarker(raw))); line != "" {
				return domain.PointsBack(line)
			}
		}
		return false
	}
	return false
}
