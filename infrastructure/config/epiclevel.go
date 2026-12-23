package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// EpicLevel reports `epic_level` of the `[events]` table of ~/.config/mw/config.toml:
// whether the home's follower merges main into each open epic branch once a UTC day
// (mw-svhwiaj.12). It is true when the table says nothing. mw epic level works either
// way.
func EpicLevel() (bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return false, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	table, err := tableIn(filepath.Join(home, File), EventsTable)
	if err != nil {
		return false, err
	}
	said := strings.TrimSpace(table["epic_level"])
	if said == "" {
		return true, nil
	}
	on, err := strconv.ParseBool(said)
	if err != nil {
		return false, fmt.Errorf("the [%s] table of %s says epic_level = %q: it must be true or false", EventsTable, File, said)
	}
	return on, nil
}
