package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BuilderGateTable is the table of the rigs whose Builders' own checks run less than
// the rig's whole gate, and BuilderGateRelated the one value a rig may have there.
const (
	BuilderGateTable   = "builder_gate"
	BuilderGateRelated = "related"
)

// BuilderGate reports the rigs whose mw check runs the rig's [related_tests] line, on
// the files the story's branch changed, in place of the rig's parts, by rig name, read
// from the `[builder_gate]` table of ~/.config/mw/config.toml (mw-svhwiaj.3):
// `lampas = "related"`. A rig that says nothing is checked whole, and a machine with
// no such table is not an error.
func BuilderGate() (map[string]bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	table, err := tableIn(filepath.Join(home, File), BuilderGateTable)
	if err != nil {
		return nil, err
	}
	related := map[string]bool{}
	for rig, value := range table {
		if strings.TrimSpace(value) != BuilderGateRelated {
			return nil, fmt.Errorf("[%s] %s is %q, which is no gate mw knows: set `%s = %q` there in %s, or delete the key for the whole gate", BuilderGateTable, rig, value, rig, BuilderGateRelated, File)
		}
		related[rig] = true
	}
	return related, nil
}
