package application

import (
	"context"
	"reflect"
	"testing"
)

// mw-q5j0ooe: a part of a rig's gate is a line of its tests, run in a tree cut
// bare, so the rig's named_tests_link line is run before it as it is before the
// whole tests line.

// linkedParts is a split gate whose runner is honest about the link: RunLine
// runs a line as it is, RunTestsLine runs the rig's link line first, and each
// remembers what ran.
type linkedParts struct {
	parts []GatePart
	link  string
	ran   []string
}

func (p *linkedParts) Parts(string) []GatePart { return p.parts }

func (p *linkedParts) RunLine(_ context.Context, _, _, command string) (Checked, error) {
	p.ran = append(p.ran, command)
	return Checked{Command: command, Passed: true}, nil
}

func (p *linkedParts) RunTestsLine(ctx context.Context, rig, dir, command string) (Checked, error) {
	if p.link != "" {
		p.ran = append(p.ran, p.link)
	}
	return p.RunLine(ctx, rig, dir, command)
}

func TestAGatePartRunsTheRigsLinkLineFirst(t *testing.T) {
	gate := &linkedParts{link: "npm run lxx:link", parts: []GatePart{{Name: "unit", Command: "run-1"}, {Name: "data", Command: "run-2"}}}
	n := Next{GateParts: gate}
	c := aStoryOf(1)

	checked, err := n.partsTakingTurns(WithQueuePrecedence(context.Background()), c, &NextReport{}, "/wt", gate.parts)
	if err != nil || !checked.Passed {
		t.Fatalf("expected the gate to pass, got %+v, %v", checked, err)
	}
	want := []string{"npm run lxx:link", "run-1", "npm run lxx:link", "run-2"}
	if !reflect.DeepEqual(gate.ran, want) {
		t.Errorf("expected the link run before each part, got %v want %v", gate.ran, want)
	}
}
