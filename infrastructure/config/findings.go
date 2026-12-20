package config

// FindingsTable is the config table of what the close-out does with a Builder's
// 'Found, not fixed:' lines (mw-gq6.2060).
const (
	FindingsTable    = "findings"
	JoinFoldsKey     = "join_folds"
	joinFoldsKeyName = FindingsTable + "." + JoinFoldsKey
)

// JoinFolds says whether mw next adds a finding that matches an open fold (same
// rig, folder and error class) to that fold's acceptance list instead of filing
// it as a bug, opens a fold where three open bugs of a class stand in one
// folder, and files no 'N more findings not fixed' bead: the `[findings]`
// table's `join_folds`, true when the file, the table or the key is missing. A
// value that is not true or false is an error naming the key. False restores the
// filing as it was, placeholder included.
func JoinFolds() (bool, error) {
	return tableSwitch(FindingsTable, JoinFoldsKey, joinFoldsKeyName)
}
