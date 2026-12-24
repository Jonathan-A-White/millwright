package domain

import (
	"slices"
	"strings"
)

// EpicBranchPrefix begins the name of an epic branch: epic/<epic id>.
const EpicBranchPrefix = "epic/"

// IsEpicBranch says whether branch is an epic branch, one named epic/<epic id>
// (docs/epic-branch.md): the branch an epic's stories build on each other on,
// each landing there by itself, before the epic's last story lands the whole of
// it on main. A name that holds no bead id after the prefix (epic/redesign) is a
// person's own branch, and is no epic branch.
func IsEpicBranch(branch string) bool {
	id, ok := strings.CutPrefix(branch, EpicBranchPrefix)
	return ok && cardBeadPattern.MatchString(id)
}

// EpicLandingLabel marks the epic's last story, the one that puts its epic branch
// on main (mw-svhwiaj.11).
const EpicLandingLabel = "epic-landing"

// EpicBranchOf is the epic branch of the epic epicID.
func EpicBranchOf(epicID string) string { return EpicBranchPrefix + epicID }

// IsEpicLanding says whether a story with these labels, bound for target, puts its
// epic's branch on main: it is labelled EpicLandingLabel, and it is not itself a
// step, one bound for an epic branch.
func IsEpicLanding(labels []string, target string) bool {
	if IsEpicBranch(target) {
		return false
	}
	return slices.ContainsFunc(labels, func(label string) bool { return strings.EqualFold(strings.TrimSpace(label), EpicLandingLabel) })
}
