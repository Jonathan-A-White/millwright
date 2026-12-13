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
)

// saysUnmetForAllowedReason reports whether sentence gives an allowed reason
// (allowedUnmetReason) that it does not deny: 'AC 2 not run: needs his phone'.
// The sentence is given masked, so a reason inside a quote is named, not given.
func saysUnmetForAllowedReason(sentence unmetSentence) bool {
	for _, at := range allowedUnmetReason.FindAllStringIndex(sentence.masked, -1) {
		if !negatedReason.MatchString(sentence.masked[:at[0]]) {
			return true
		}
	}
	return false
}
