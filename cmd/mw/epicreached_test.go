package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-svhwiaj.10: a step of an epic branch is checked by its rig's related-tests
// line with no [builder_gate] table at all, so mw check, mw next and the boot are
// each given the line.
func TestARelatedTestsLineIsGivenWithNoBuilderGateTable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vaultDir := filepath.Join(home, "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeGateConfig(t, home, "vault = \""+vaultDir+"\"\n[tests]\nlampas = \"true\"\n[test_parts.lampas]\nlint = \"true\"\n[related_tests]\nlampas = \"echo {files}\"\n")
	dir := aRepoWithASpecAndASource(t)
	for name, which := range map[string]gateCommands{"mw check": {parts: true}, "mw next": {related: true, parts: true}} {
		checks, err := landingChecks(t.TempDir(), which)
		if err != nil {
			t.Fatal(err)
		}
		line, err := checks.ReachedLine(context.Background(), "lampas", dir, "HEAD~1")
		if err != nil || line.Command == "" || checks.BuilderGateReached("lampas") {
			t.Errorf("%s: the line is %+v, keyed %v, %v", name, line, checks.BuilderGateReached("lampas"), err)
		}
	}
	steps, ok := splitGateOfHost().(application.StepGates)
	if !ok || !steps.NamesReachedLine("lampas") || steps.NamesReachedLine("millwright") {
		t.Errorf("the boot is not told which rigs name a line: %v", ok)
	}
}
