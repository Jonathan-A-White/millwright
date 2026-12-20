package application

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The criteria check of the close-out guard (mw-gq6.2058). unmet-criterion was
// the top refusal of Sonnet sessions, and each cost a second session. Before a
// Builder's session ends, the closing comment written on the story gives each
// acceptance criterion a line of its own, beginning with its number: 'AC 3 met:
// <proof>' or 'AC 3 not met: <why>'. A criterion with no such line, or a line
// that says it unmet (UnmetCriteriaRead, the one reader), holds the session back
// at most CriteriaGuardMaxBlocks times, inside the guard's own
// OpenStepsGuardMaxBlocks. A host turns it off with closeout.criteria_guard =
// false (OpenStepsGuard.Criteria).

// CriteriaGuardMaxBlocks is the most times the criteria check holds one session
// back.
const CriteriaGuardMaxBlocks = 1

var (
	// criterionLineStart is a line that begins with criteria numbers, after any
	// bullet, quote mark or bold: 'AC 3', '- AC1 and AC2', '**AC 1-4**'.
	criterionLineStart = regexp.MustCompile(`(?i)^[\s\-*•>#]*(?:\*\*|__)?\s*ACs? ?(\d+(?:\s*(?:,\s*and|,|and|&|-|–|to)\s*(?:ACs? ?)?\d+)*)\b`)
	// criterionVerdict is a line's word that it holds: met, holds, passes.
	criterionVerdict = regexp.MustCompile(`(?i)\b(met|holds?|held|pass(?:es|ed)?)\b`)
	// criteriaRange is 'a-b' or 'a to b' in a run of criteria numbers.
	criteriaRange = regexp.MustCompile(`(\d+)\s*(?:-|–|to)\s*(?:ACs? ?)?(\d+)`)
)

// criteriaNumbers is the number of every criterion of an acceptance written as
// a numbered list, ascending, each once.
func criteriaNumbers(acceptance string) []int {
	seen := map[int]bool{}
	var numbers []int
	for _, line := range strings.Split(acceptance, "\n") {
		if m := acNumbered.FindStringSubmatch(line); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && !seen[n] {
				seen[n] = true
				numbers = append(numbers, n)
			}
		}
	}
	sortInts(numbers)
	return numbers
}

// criteriaWithALine is the criteria a closing comment gives a line of their
// own: a line, its quoted spans blanked, that begins with their numbers and
// says a verdict, met or one of UnmetCriterionPhrases.
func criteriaWithALine(comment string) map[int]bool {
	lined := map[int]bool{}
	for _, line := range strings.Split(maskQuoted(comment), "\n") {
		m := criterionLineStart.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		rest := line[m[1]:]
		if !criterionVerdict.MatchString(rest) && !unmetPhraseExpr.MatchString(rest) {
			continue
		}
		run := line[m[2]:m[3]]
		for _, r := range criteriaRange.FindAllStringSubmatch(run, -1) {
			from, _ := strconv.Atoi(r[1])
			to, _ := strconv.Atoi(r[2])
			for n := from; n <= to && to-from < 100; n++ {
				lined[n] = true
			}
		}
		for _, digits := range acNumber.FindAllString(run, -1) {
			if n, err := strconv.Atoi(digits); err == nil {
				lined[n] = true
			}
		}
	}
	return lined
}

// criteriaWithNoLine is the acceptance line of each criterion of acceptance the
// closing comment gives no line of its own; none when the acceptance is not a
// numbered list.
func criteriaWithNoLine(comment, acceptance string) []AcceptanceLine {
	lined := criteriaWithALine(comment)
	var missing []int
	for _, n := range criteriaNumbers(acceptance) {
		if !lined[n] {
			missing = append(missing, n)
		}
	}
	return criteriaLinesOf(missing, acceptance)
}

// criteriaMessage is what a session the criteria check holds back is told: each
// criterion with no line, each sentence that says one unmet, and the two ways
// on: finish it, or ask the Mayor for a rescope in this session.
func (g OpenStepsGuard) criteriaMessage(story string, missing []AcceptanceLine, unmet []UnmetSaid, block int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Do not end yet: the closing comment of %s does not say of every acceptance criterion that it is met "+
		"(block %d of %d; this check holds a session back %d time(s), and after that the close-out reads the comment as it is).\n",
		story, block, OpenStepsGuardMaxBlocks, CriteriaGuardMaxBlocks)
	if len(missing) > 0 {
		b.WriteString("No line for:\n")
		for _, line := range missing {
			b.WriteString("- " + line.String() + "\n")
		}
	}
	if len(unmet) > 0 {
		b.WriteString("Said not met:\n" + unmetSaidList(unmet) + "\n")
	}
	bd := "bd"
	if g.Vault != "" {
		bd = "bd -C " + g.Vault
	}
	b.WriteString("\nGive each criterion a line of its own in the closing comment, beginning with its number: " +
		"'AC 3 met: <what you ran and what it printed>' or 'AC 3 not met: <why>'. ")
	b.WriteString("For a criterion not met, finish it now: do the work, run it, commit, and write the closing comment again, after the last commit. ")
	b.WriteString("If it cannot be done in this story, ask the Mayor for a rescope in this session: say on the story which criterion and why (`" +
		bd + " comments add " + story + " -f <file>`), and say it in the criterion's line. ")
	b.WriteString("If it cannot be run here, say why in its line: it needs his phone, it needs another host, or it is hitl.\n")
	return b.String()
}
