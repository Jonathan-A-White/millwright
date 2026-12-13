package application

import (
	"sort"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// closingComments is the shared reader of a story's closing comments (mw-gq6.1966):
// the positions of the comments that eligible accepts and isClosingComment
// reads as a closing comment, newest first, those that only point back last (a
// gate update's 'For the rig memory: nothing beyond the above', mw-gq6.1898).
// One that points back stands when no other comment is one. Every reader of the
// closing comment goes through it, or through sectionComments.
func closingComments(comments []Comment, eligible func(Comment) bool) []int {
	return sectionComments(comments, eligible,
		func(text string) bool { return isClosingComment(text) },
		func(text string) bool { return !memoryPointsBack(text) })
}

// sectionComments is the positions of the comments that eligible accepts and
// that hold a section (has), newest first (a tie goes to the later position),
// those whose section says something (says) before those that do not: a newer
// comment that says nothing, or only that it adds nothing to an earlier one,
// does not hide an older comment's lines (mw-gq6.1258, mw-gq6.1574,
// mw-gq6.1581). A comment that says nothing stands when no other says
// something, newest first.
func sectionComments(comments []Comment, eligible func(Comment) bool, has, says func(text string) bool) []int {
	var said, silent []int
	for i := len(comments) - 1; i >= 0; i-- {
		if !eligible(comments[i]) || !has(comments[i].Text) {
			continue
		}
		if says(comments[i].Text) {
			said = append(said, i)
		} else {
			silent = append(silent, i)
		}
	}
	newestFirst := func(at []int) {
		sort.SliceStable(at, func(a, b int) bool { return comments[at[a]].Created.After(comments[at[b]].Created) })
	}
	newestFirst(said)
	newestFirst(silent)
	return append(said, silent...)
}

// newestClosingComment is the position of the newest comment that eligible
// accepts and isClosingComment reads as a closing comment, -1 when there is
// none: the first of closingComments.
func newestClosingComment(comments []Comment, eligible func(Comment) bool) int {
	if at := closingComments(comments, eligible); len(at) > 0 {
		return at[0]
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
