package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ShadowSuiteTable is the table of the rigs whose first short landings are each
// checked by the whole suite.
const ShadowSuiteTable = "shadow_suite"

// ShadowPartsTablePrefix begins the name of the tables of the config file that
// split a rig's shadow run into parts of its own: `[shadow_parts.lampas]`.
const ShadowPartsTablePrefix = "shadow_parts."

// ShadowParts reports the parts each rig's shadow runs are split into on this
// machine, by rig name, read from the `[shadow_parts.<rig>]` tables of
// ~/.config/mw/config.toml (mw-svhwiaj.26), written as [test_parts.<rig>] is (see
// TestParts). Only a shadow run reads them, in place of the rig's [test_parts]:
// a shadow run gives way to every close-out and loses the part it was in, so its
// parts may need to be finer than the gate's. A rig with no such table has its
// shadow runs split as its gate is, and a machine with none is not an error.
func ShadowParts() (map[string][]TestPart, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	return partsIn(filepath.Join(home, File), ShadowPartsTablePrefix)
}

// ShadowSuite reports how many of each rig's first landings on its related-tests
// line are checked by its whole suite on the commit that landed, by rig name, read
// from the `[shadow_suite]` table of ~/.config/mw/config.toml (mw-svhwiaj.5):
// `lampas = 10`. The home's follower reads it. A rig that says nothing, or 0, has
// none checked, and a machine with no such table is not an error.
func ShadowSuite() (map[string]int, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	table, err := tableIn(filepath.Join(home, File), ShadowSuiteTable)
	if err != nil {
		return nil, err
	}
	first := map[string]int{}
	for rig, value := range table {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("[%s] %s is %q, which is not a whole number of landings: set `%s = 10` there in %s", ShadowSuiteTable, rig, value, rig, File)
		}
		if n > 0 {
			first[rig] = n
		}
	}
	return first, nil
}
