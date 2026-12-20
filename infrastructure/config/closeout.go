package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CloseoutTable is the config table of the close-out's own knobs:
// OpenStepsGuardKey (mw-gq6.1676) and CriteriaGuardKey (mw-gq6.2058).
const (
	CloseoutTable      = "closeout"
	OpenStepsGuardKey  = "open_steps_guard"
	openStepsGuardName = CloseoutTable + "." + OpenStepsGuardKey
	CriteriaGuardKey   = "criteria_guard"
	criteriaGuardName  = CloseoutTable + "." + CriteriaGuardKey
)

// OpenStepsGuard says whether a Builder's session is launched with the Stop hook
// that keeps it from ending with a formula step open: the `[closeout]` table's
// `open_steps_guard`, true when the file, the table or the key is missing. A
// value that is not true or false is an error naming the key; a Builder is not
// launched on a guess at it. Claude sessions only: Codex has no such hook.
func OpenStepsGuard() (bool, error) {
	return closeoutSwitch(OpenStepsGuardKey, openStepsGuardName)
}

// CriteriaGuard says whether the Stop hook's guard also holds a session back,
// once, when its closing comment gives an acceptance criterion no 'AC n met:' or
// 'AC n not met:' line, or says one unmet: the `[closeout]` table's
// `criteria_guard`, true when the file, the table or the key is missing, and an
// error naming the key for a value that is not true or false. False turns that
// check off only; the open-steps guard and the close-out's refusal stand.
func CriteriaGuard() (bool, error) {
	return closeoutSwitch(CriteriaGuardKey, criteriaGuardName)
}

// closeoutSwitch is a true-or-false key of the `[closeout]` table, true when
// missing.
func closeoutSwitch(key, name string) (bool, error) {
	return tableSwitch(CloseoutTable, key, name)
}

// tableSwitch is a true-or-false key of a config table, true when the file, the
// table or the key is missing; a value that is not true or false is an error
// naming the key as name.
func tableSwitch(tableName, key, name string) (bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return false, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	path := filepath.Join(home, File)
	table, err := tableIn(path, tableName)
	if err != nil {
		return false, err
	}
	said, ok := table[key]
	if !ok || strings.TrimSpace(said) == "" {
		return true, nil
	}
	on, err := strconv.ParseBool(strings.TrimSpace(said))
	if err != nil {
		return false, fmt.Errorf("%s = %q in %s: it must be true or false", name, said, path)
	}
	return on, nil
}
