package application

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The acceptance line of an unmet criterion (mw-gq6.2058). A refusal that
// printed only the closing comment's sentence left the Mayor to guess which
// criterion it had matched, and mw-gq6.1973 was refused for prose about
// acceptance criteria in general. The refusal and the guard of the session's
// end now print, beside each sentence, the story's acceptance line of every
// criterion the sentence names: its number and its words.

// UnmetSaid is a sentence of a closing comment that says an acceptance
// criterion unmet (UnmetCriteriaRead), and the criteria it names.
type UnmetSaid struct {
	Sentence string
	Criteria []AcceptanceLine
}

// AcceptanceLine is criterion N of a story's acceptance and its words; Found is
// false when the acceptance has no criterion N.
type AcceptanceLine struct {
	N     int
	Text  string
	Found bool
}

// String is the line as a refusal prints it: 'AC 3: <its words>'.
func (l AcceptanceLine) String() string {
	if !l.Found {
		return fmt.Sprintf("AC %d: (not in the story's acceptance)", l.N)
	}
	return fmt.Sprintf("AC %d: %s", l.N, l.Text)
}

// criteriaList is a run of criteria numbers named together: 'AC 3', 'AC1 and
// AC3', 'ACs 1, 2 and 4', 'acceptance criterion 3'.
var criteriaList = regexp.MustCompile(`(?i)\b(?:ACs?|acceptance criteri(?:on|a)) ?#?(\d+(?:\s*(?:,\s*and|,|and|&)\s*(?:ACs? ?)?\d+)*)\b`)

// criteriaNamed is the criteria numbers masked (a sentence, its quoted spans
// blanked) names, ascending, each once.
func criteriaNamed(masked string) []int {
	seen := map[int]bool{}
	var numbers []int
	for _, m := range criteriaList.FindAllStringSubmatch(masked, -1) {
		for _, digits := range acNumber.FindAllString(m[1], -1) {
			if n, err := strconv.Atoi(digits); err == nil && !seen[n] {
				seen[n] = true
				numbers = append(numbers, n)
			}
		}
	}
	sortInts(numbers)
	return numbers
}

// criteriaLinesOf is the acceptance line of each of numbers.
func criteriaLinesOf(numbers []int, acceptance string) []AcceptanceLine {
	var lines []AcceptanceLine
	for _, n := range numbers {
		text, found := acceptanceCriterion(acceptance, n)
		lines = append(lines, AcceptanceLine{N: n, Text: text, Found: found})
	}
	return lines
}

// unmetSaidList is the sentences, one to a bullet, each followed by the
// acceptance line of every criterion it names.
func unmetSaidList(unmet []UnmetSaid) string {
	var b strings.Builder
	for i, said := range unmet {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("- " + said.Sentence)
		for _, line := range said.Criteria {
			b.WriteString("\n  the story's " + line.String())
		}
	}
	return b.String()
}

// unmetCriterionRefusal is the refusal ReasonUnmetCriterion of a story whose
// closing comment says criteria unmet: the first sentence and the criteria it
// names on the first line, and every sentence with its acceptance lines below.
func unmetCriterionRefusal(id string, unmet []UnmetSaid) Refusal {
	why := fmt.Sprintf("the closing comment of %s says an acceptance criterion is not met: %s", id, unmet[0].Sentence)
	if named := unmet[0].Criteria; len(named) > 0 {
		var lines []string
		for _, line := range named {
			lines = append(lines, firstCharacters(line.String(), 120))
		}
		why += " (the story's " + strings.Join(lines, "; ") + ")"
	}
	return Refusal{ReasonUnmetCriterion, why,
		"The closing comment says, of acceptance criteria:\n" + unmetSaidList(unmet) + "\n" +
			"A story is landed when every acceptance criterion holds when run. One that holds only in part, is not met or was not run is not a landing: " +
			"the story is handed back, and the Mayor re-scopes it or closes what is done.\n" +
			"If the Mayor ran the criterion himself and it passed, " + MetRecipe(id) + " answers the comment without changing the acceptance."}
}
