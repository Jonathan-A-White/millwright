package application

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	// allowedUnmetReason is a reason that makes a criterion not run a thing the
	// Builder cannot mend, not a failure to do the work: it needs the Governor's
	// phone, another host, or a human in the loop (hitl). A sentence that says a
	// criterion is not run for one of these is left out of the refusal
	// (mw-gq6.1997).
	allowedUnmetReason = regexp.MustCompile(`(?i)\b(?:needs?|needed|requires?|required|runs? on|run on)\s+(?:(?:his|her|their|the governor['\x{2019}]?s|the|a|an)\s+)?(?:phone|physical device|real device)\b` +
		`|\b(?:needs?|needed|requires?|required|runs? on|run on|on)\s+(?:another|a different|an other|the other)\s+host\b` +
		`|\bhitl\b|\bhuman[- ]in[- ]the[- ]loop\b`)
	// negatedReason ends a clause that denies the reason that follows it.
	negatedReason = regexp.MustCompile(`(?i)(?:\bnot|\bno|n't|\bnever|\bwithout)\s+$`)
	// nextCriterionClause is a comma that starts a clause naming another
	// criterion, ', AC 2', ', ACs 2 and 3' or ', and AC 2': the end of what a reason before it
	// explains (mw-gq6.2008).
	nextCriterionClause = regexp.MustCompile(`(?i),\s+(?:and\s+)?(?:ACs? ?\d|acceptance criteri)`)
)

// saysUnmetForAllowedReason reports whether sentence gives an allowed reason
// (allowedUnmetReason) that it does not deny, for every criterion it says
// unmet: 'AC 2 not run: needs his phone'. The sentence is given masked, so a
// reason inside a quote is named, not given. A comma before another criterion
// ends a reason's reach, so 'AC 1 not met, AC 2 not run: needs his phone' still
// says AC 1 unmet (mw-gq6.2008).
func saysUnmetForAllowedReason(sentence unmetSentence) bool {
	given := false
	for _, clause := range criterionClauses(sentence.masked) {
		if saysReasonIn(clause) {
			given = true
		} else if saysUnmetMasked(clause) {
			return false
		}
	}
	return given
}

// saysReasonIn reports whether masked gives an allowed reason it does not deny.
func saysReasonIn(masked string) bool {
	for _, at := range allowedUnmetReason.FindAllStringIndex(masked, -1) {
		if !negatedReason.MatchString(masked[:at[0]]) {
			return true
		}
	}
	return false
}

// criterionClauses is masked cut at each comma that starts a clause naming
// another criterion (nextCriterionClause); a text with none is one clause.
func criterionClauses(masked string) []string {
	var clauses []string
	for _, b := range criterionClauseBounds(masked) {
		clauses = append(clauses, masked[b[0]:b[1]])
	}
	return clauses
}

// criterionClauseBounds is the [start, end) of each clause of masked.
func criterionClauseBounds(masked string) [][2]int {
	var bounds [][2]int
	start := 0
	for _, at := range nextCriterionClause.FindAllStringIndex(masked, -1) {
		bounds = append(bounds, [2]int{start, at[0]})
		start = at[0] + 1
	}
	return append(bounds, [2]int{start, len(masked)})
}

// clauseAround is the clause of masked, its sentence cut at sentenceEnd and the
// sentence cut at nextCriterionClause, that holds the byte offset at.
func clauseAround(masked string, at int) string {
	start, end := sentenceSpan(masked, at)
	sentence := masked[start:end]
	for _, b := range criterionClauseBounds(sentence) {
		if at-start >= b[0] && at-start < b[1] {
			return sentence[b[0]:b[1]]
		}
	}
	return sentence
}

// A gate left to the close-out (mw-gq6.2151). mw check tells a Builder whose
// wait limit was reached to leave the rig's gate to the close-out, so a
// criterion of 'the gate passes' is then said not met, truthfully. The close-out
// runs that gate before anything lands, so a sentence whose only reason is that
// the gate has not run is not a refusal, given that the check left the record of
// its wait (gateLeftToCloseOut). It errs to refusing: every clause of the
// sentence must be the criterion itself, something that passed, or the gate and
// what it waited for.

// GateLeftMark opens the comment a landing writes for a criterion said not met
// only because the gate was left to the close-out.
const GateLeftMark = "GATE LEFT TO THE CLOSE-OUT:"

var (
	// gateSpoken is a text that speaks of the rig's gate or of mw check.
	gateSpoken = regexp.MustCompile(`(?i)\bgate\b|\bmw check\b`)
	// gateDidNotRun is a sentence saying why the gate has no result.
	gateDidNotRun = regexp.MustCompile(`(?i)\b(?:not (?:been )?run|did not (?:run|start)|can ?not be run|could not (?:be )?run|` +
		`left (?:it )?to (?:the )?close-?out|wait limit|(?:gate|merge) (?:lock|slot)|no gate result)\b`)
	// gateClause is a clause about the gate, its check or what the check waited for.
	gateClause = regexp.MustCompile(`(?i)\b(?:gate|mw (?:check|next|status)|close-?out|wait limit|(?:merge|that|the) (?:lock|slot)|batch \d+|run it again|holder)\b`)
	// otherCheck is another check than the gate, which a clause of the gate may not
	// speak of unless it says it passed.
	otherCheck = regexp.MustCompile(`(?i)\bnpm\b|\btest:|\be2e\b|\bscreenshots?\b|\bspecs?\b`)
	// passedClause says something passed, and shortfall that it did not, or only
	// in part.
	passedClause = regexp.MustCompile(`(?i)\b(?:passed|passes|green|clean)\b`)
	shortfall    = regexp.MustCompile(`(?i)\b(?:not|no|never|cannot|without|only|part|partly|partially|half|skipped|pending|untested|unverified)\b|n['\x{2019}]t\b`)
	// failureSaid is a failure said, once harmlessFailure is taken out.
	failureSaid     = regexp.MustCompile(`(?i)\b(?:fail(?:s|ed|ing|ures?)?|red|broke|broken|errors?|crash(?:ed|es)?|wrong|timed out|timeout|(?:did|does) not pass|not pass(?:ing|ed)?)\b`)
	harmlessFailure = regexp.MustCompile(`(?i)(?:\bwhich is )?\bnot a fail(?:ure)? of the (?:check|story)\b|\b(?:0|zero|no) fail(?:ed|ures?)?\b`)
	// clauseCut parts a sentence into its clauses.
	clauseCut = regexp.MustCompile(`(?i)[,;]|:\s| - |\x{2014}|\s[\x{2013}&]\s|\b(?:and|but|because|nor|or|plus|while|although|though)\b`)
	aside     = regexp.MustCompile(`\([^()]*\)`)
	// headFiller is what may stand beside 'AC 5 not met' in its own clause.
	headFiller = regexp.MustCompile(`(?i)\b(?:is|was|were|are|here|yet|so|therefore|thus|in this session)\b`)
	// sentenceStop ends the sentence of a gate left: a full stop, or a ';' before
	// another criterion, which is judged by itself.
	sentenceStop = regexp.MustCompile(`(?i)[.!?](?:\s|$)|;\s+(?:and\s+)?ACs? ?\d`)
)

// criterionBlock is the lines of a comment that go on with line i: up to a blank
// line or a line that begins with another criterion, each given masked and
// joined, so that a reason wrapped across lines is read whole.
func criterionBlock(lines, masked []string, i int) string {
	block := []string{masked[i]}
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "" || criterionLineStart.MatchString(masked[j]) {
			break
		}
		block = append(block, masked[j])
	}
	return strings.Join(strings.Fields(strings.Join(block, " ")), " ")
}

// saysOnlyGateLeft reports whether sentence, of the criterion's lines block
// (criterionBlock), says criteria unmet for no other reason than that the rig's
// gate has not run, every one of them a criterion of acceptance that speaks of
// the gate; it gives their numbers.
func saysOnlyGateLeft(sentence unmetSentence, block, acceptance string) ([]int, bool) {
	// A failure anywhere in the criterion's lines, 'test:phone failed' in the next
	// sentence too, is the Mayor's to read.
	if failureSaid.MatchString(harmlessFailure.ReplaceAllString(block, " ")) {
		return nil, false
	}
	at := strings.Index(block, sentence.masked)
	if at < 0 {
		return nil, false
	}
	said := block[at:]
	if stop := sentenceStop.FindStringIndex(said); stop != nil {
		said = said[:stop[0]]
	}
	numbers := criteriaNamed(said)
	if len(numbers) == 0 {
		return nil, false
	}
	for _, n := range numbers {
		if text, found := acceptanceCriterion(acceptance, n); !found || !gateSpoken.MatchString(text) {
			return nil, false
		}
	}
	if !(gateSpoken.MatchString(said) || strings.Contains(sentence.text, "`mw check")) || !gateDidNotRun.MatchString(said) {
		return nil, false
	}
	said = harmlessFailure.ReplaceAllString(said, " ")
	// An aside that says nothing went short, '(mw status at 20:03Z)', is left out.
	said = aside.ReplaceAllStringFunc(said, func(in string) string {
		if shortfall.MatchString(in) {
			return ", " + strings.Trim(in, "()") + ", "
		}
		return " "
	})
	for _, clause := range clauseCut.Split(said, -1) {
		if !gateLeftClause(clause) {
			return nil, false
		}
	}
	return numbers, true
}

// gateLeftClause reports whether clause, of a sentence saying a gate left, says
// no reason of its own: it is empty, the criterion said unmet, something that
// passed, or about the gate and its wait.
func gateLeftClause(clause string) bool {
	rest := criteriaList.ReplaceAllString(clause, " ")
	rest = headFiller.ReplaceAllString(unmetPhraseExpr.ReplaceAllString(rest, " "), " ")
	switch {
	case !strings.ContainsFunc(rest, unicode.IsLetter):
		return true
	case passedClause.MatchString(clause) && !shortfall.MatchString(clause):
		return true
	default:
		return gateClause.MatchString(clause) && !otherCheck.MatchString(clause)
	}
}
