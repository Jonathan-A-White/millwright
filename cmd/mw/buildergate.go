package main

import (
	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// reachedLinesInForce is what a Builder's own check of the tests its change reaches is
// built from (mw-svhwiaj.3): the rigs the config file's [builder_gate] table gates by
// them, and the [related_tests] lines in force, without the rigs whose shadow runs put
// them back on their whole gate. The lines are read with no table too: a step of an
// epic branch is checked by its rig's line with no key (mw-svhwiaj.10).
func reachedLinesInForce(vaultDir string) (lines map[string]string, gated map[string]bool, err error) {
	gated, err = config.BuilderGate()
	if err != nil {
		return nil, gated, err
	}
	lines, err = relatedTestsInForce(vaultDir)
	return lines, gated, err
}

// reachedParts is the gate table the boot reads of a host that gates rigs by the tests
// a change reaches: the rigs' parts, which rigs' stories have the one part instead,
// and which name a line, as a step of an epic branch needs.
type reachedParts struct {
	partTable
	gated map[string]bool
	lines map[string]string
}

// OnePart implements application.OnePartGates.
func (t reachedParts) OnePart(rig string) bool { return t.gated[rig] }

// NamesReachedLine implements application.StepGates.
func (t reachedParts) NamesReachedLine(rig string) bool { return t.lines[rig] != "" }

var (
	_ application.OnePartGates = reachedParts{}
	_ application.StepGates    = reachedParts{}
)

// withReached is parts with the rigs whose related-tests line is in force on this
// host, and those of them the [builder_gate] key names; parts as they are when there
// is none, or the keys cannot be read, which mw check then says.
func withReached(parts partTable) application.GatePartNamer {
	dir, err := config.Vault()
	if err != nil {
		return parts
	}
	lines, gated, err := reachedLinesInForce(dir)
	if err != nil {
		return parts
	}
	inForce := map[string]bool{}
	for rigName := range gated {
		if lines[rigName] != "" {
			inForce[rigName] = true
		}
	}
	if len(lines) == 0 {
		return parts
	}
	return reachedParts{partTable: parts, gated: inForce, lines: lines}
}
