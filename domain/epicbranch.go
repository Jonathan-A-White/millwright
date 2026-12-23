package domain

import "strings"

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
