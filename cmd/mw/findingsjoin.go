package main

import (
	"fmt"
	"io"

	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// findingsJoinFolds says whether a close-out joins a finding to its fold
// (mw-gq6.2060): on unless the host's findings.join_folds is false. A config that
// cannot be read leaves it on, and says so on w: a close-out is not refused for it.
func findingsJoinFolds(w io.Writer) bool {
	on, err := config.JoinFolds()
	if err != nil {
		fmt.Fprintf(w, "mw: %v; findings join their fold\n", err)
		return true
	}
	return on
}
