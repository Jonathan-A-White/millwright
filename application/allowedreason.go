package application

import "regexp"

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
