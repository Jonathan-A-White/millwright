package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// The key is set as any other is, and mw check then has the rig's related-tests line
// as a story's one part, with the rig's always-run tests, and mw next too; without it
// neither does (mw-svhwiaj.3).
func TestTheBuilderGateKeyGivesMwCheckTheRigsRelatedTestsLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const rest = "[tests]\nlampas = \"true\"\n[related_tests]\nlampas = \"echo {files}\"\n[always_run]\nlampas = [\"tests/e2e/a.spec.ts\"]\n"
	writeGateConfig(t, home, rest)
	dir := aRepoWithASpecAndASource(t)
	for name, which := range map[string]gateCommands{"mw check": {parts: true}, "mw next": {related: true, parts: true}} {
		writeGateConfig(t, home, rest)
		without, err := landingChecks(t.TempDir(), which)
		if err != nil {
			t.Fatal(err)
		}
		if without.BuilderGateReached("lampas") {
			t.Errorf("%s: a rig with no key is gated by the tests a change reaches", name)
		}

		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"config", "set", "builder_gate.lampas", "related"})
		if err := root.Execute(); err != nil {
			t.Fatalf("mw config set builder_gate.lampas related: %v\n%s", err, out.String())
		}
		if gated, err := config.BuilderGate(); err != nil || !gated["lampas"] {
			t.Fatalf("read back %v, %v", gated, err)
		}
		with, err := landingChecks(t.TempDir(), which)
		if err != nil {
			t.Fatal(err)
		}
		line, err := with.ReachedLine(context.Background(), "lampas", dir, "HEAD~1")
		if err != nil || !with.BuilderGateReached("lampas") {
			t.Fatalf("%s: gated %v, %v", name, with.BuilderGateReached("lampas"), err)
		}
		if want := (application.ReachedLine{Line: "echo {files}", Command: "echo src/a.ts tests/e2e/a.spec.ts", Files: 2}); line != want {
			t.Errorf("%s: the line is %+v, want %+v", name, line, want)
		}
	}
}

// The boot tells a Builder of such a rig that its check is one part, not the rig's
// parts; a key with no related-tests line changes nothing.
func TestTheBootReadsWhichRigsAreCheckedByOnePart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vaultDir := filepath.Join(home, "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	parts := "vault = \"" + vaultDir + "\"\n[test_parts.lampas]\nlint = \"true\"\n[builder_gate]\nlampas = \"related\"\n"
	onePart := func() bool {
		one, ok := splitGateOfHost().(application.OnePartGates)
		return ok && one.OnePart("lampas")
	}
	writeGateConfig(t, home, parts)
	if onePart() {
		t.Error("a rig with the key and no related-tests line is told of one part")
	}
	writeGateConfig(t, home, parts+"[related_tests]\nlampas = \"echo {files}\"\n")
	if !onePart() {
		t.Error("a rig with the key and a line is not told of one part")
	}
}

// --whole goes with every process a check starts, and to the host it is run on.
func TestWholeGoesWithTheProcessesACheckStarts(t *testing.T) {
	for name, args := range map[string][]string{
		"part":  partProcess{whole: true}.args("mw-x.1", 2, false),
		"specs": specsProcess{whole: true}.args("mw-x.1"),
		"gate":  gateProcess{whole: true}.args("mw-x.1"),
	} {
		if !slices.Contains(args, "--whole") {
			t.Errorf("the %s process is not given --whole: %v", name, args)
		}
	}
	if args := (partProcess{}).args("mw-x.1", 2, false); slices.Contains(args, "--whole") {
		t.Errorf("a part's process is given --whole unasked: %v", args)
	}
	cmd := newCheckCmd()
	if err := cmd.ParseFlags([]string{"--whole", "--part", "3"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(checkThereFlags(cmd, 3, false), " "); got != "--part 3 --whole" {
		t.Errorf("the flags that go to another host are %q", got)
	}
}
