package domain

import "strings"

// pointsBackPhrases open a line of a closing-comment section that says the
// section adds nothing to an earlier comment of the story ('nothing beyond the
// two lines in my closing comment', 'as above'), written in a later comment
// that repeats the headings (mw-gq6.1897). Each is matched as whole words at the
// start of the line, after emphasis marks, in any case.
var pointsBackPhrases = []string{
	"nothing beyond", "nothing new", "nothing more", "nothing further", "nothing additional", "nothing to add",
	"none beyond", "none new", "none further", "none additional",
	"as in my closing comment", "as in the closing comment", "same as my closing comment", "same as the closing comment",
	"same as above", "as above", "see my closing comment", "see the closing comment", "see above",
	// A Mayor's comment that agrees with the Builder's section (mw-gq6.1574).
	"as the builder's comment proposes",
}

// PointsBack says whether text, the words of a section line, says the section
// adds nothing to an earlier comment. A line where such a phrase merely starts a
// longer sentence ('Nothing newer than main is read') is not one.
func PointsBack(text string) bool {
	rest := strings.ToLower(strings.TrimLeft(text, " *_`"))
	for _, phrase := range pointsBackPhrases {
		if !strings.HasPrefix(rest, phrase) {
			continue
		}
		after := rest[len(phrase):]
		if after == "" || !isWordRune(rune(after[0])) {
			return true
		}
	}
	return false
}

func isWordRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}
