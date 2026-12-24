package application

import (
	"context"
	"strings"
	"testing"
)

// mw-svhwiaj.10: a step of an epic branch is gated by the tests its change reaches
// with or without the rig's [builder_gate] key (features/epic_reached.feature has
// the whole of it). reachedKeyed gates lampas alone by the key.

func TestAStepOfAnEpicBranchIsGatedByWhatItReachesWithNoKey(t *testing.T) {
	gate := reachedKeyed{line: lampasLine}
	gate.dataKeyed = dataKeyed{partsThatRan: elevenParts()}
	for name, tc := range map[string]struct {
		rig, target string
		gated       bool
		said        string
	}{
		"a step, no key":   {rig: "millwright", target: "epic/mw-x", gated: true, said: "(a step of epic/mw-x; "},
		"main, no key":     {rig: "millwright", target: "main"},
		"main, the key":    {rig: "lampas", target: "main", gated: true, said: "([builder_gate] lampas; "},
		"a step, the key":  {rig: "lampas", target: "epic/mw-x", gated: true, said: "([builder_gate] lampas; "},
		"a branch of main": {rig: "millwright", target: "epic"},
	} {
		c := aStoryOf(1)
		c.path.Rig, c.target = tc.rig, tc.target
		got := dataGateOf(context.Background(), gate, nil, "origin/"+tc.target, c)
		if (got != nil) != tc.gated {
			t.Errorf("%s: gated %v, want %v (%q)", name, got != nil, tc.gated, c.reachedNot)
			continue
		}
		if got != nil && !strings.Contains(got.line(), tc.said) {
			t.Errorf("%s: the check says %q, want it to say %q", name, got.line(), tc.said)
		}
		if got == nil && c.reachedNot != "" {
			t.Errorf("%s: a story that was never to be gated so has a note: %q", name, c.reachedNot)
		}
	}
}

// A rig with no line runs the whole gate and says nothing of it, as it did before.
func TestAStepOfARigWithNoLineIsGatedWholeAndSaysNothing(t *testing.T) {
	gate := reachedKeyed{}
	gate.dataKeyed = dataKeyed{partsThatRan: elevenParts()}
	c := aStoryOf(1)
	c.path.Rig, c.target = "millwright", "epic/mw-x"
	if got := dataGateOf(context.Background(), gate, nil, "origin/epic/mw-x", c); got != nil || c.reachedNot != "" {
		t.Errorf("expected no gate and no note, got %+v, %q", got, c.reachedNot)
	}
}

type bootGates struct {
	GatePartNamer
	keyed, lined bool
}

func (b bootGates) OnePart(string) bool          { return b.keyed }
func (b bootGates) NamesReachedLine(string) bool { return b.lined }

// The boot tells a Builder of a step that its check is one part by the same answer.
func TestTheBootTellsAStepOfOnePart(t *testing.T) {
	for name, tc := range map[string]struct {
		gates  bootGates
		target string
		one    bool
	}{
		"a step of a rig with a line": {gates: bootGates{lined: true}, target: "epic/mw-x", one: true},
		"a step of a rig with none":   {target: "epic/mw-x"},
		"main, a line and no key":     {gates: bootGates{lined: true}, target: "main"},
		"main, the key":               {gates: bootGates{keyed: true, lined: true}, target: "main", one: true},
	} {
		if got := oneReachedPart(tc.gates, "lampas", tc.target); got != tc.one {
			t.Errorf("%s: told of one part %v, want %v", name, got, tc.one)
		}
	}
}
