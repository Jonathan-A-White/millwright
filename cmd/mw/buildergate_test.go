package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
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

// The Checks mw check builds (parts only) knows the rig names a [related_tests]
// line, which a batch runs in place of the rig's parts, and still has no line of its
// own to run (mw-svhwiaj.23).
func TestLandingChecksOfMwCheckNamesTheRigsRelatedLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeGateConfig(t, home, "[tests]\nlampas = \"true\"\n[related_tests]\nlampas = \"echo {files}\"\n")
	checks, err := landingChecks(t.TempDir(), gateCommands{parts: true})
	if err != nil {
		t.Fatal(err)
	}
	if !checks.NamesRelated("lampas") || checks.NamesRelated("millwright") {
		t.Errorf("lampas, which has a line, is named: %v; millwright, which has none: %v", checks.NamesRelated("lampas"), checks.NamesRelated("millwright"))
	}
	run, err := checks.RunRelated(context.Background(), "lampas", aRepoWithASpecAndASource(t), application.RelatedSpan{Base: "HEAD~1"})
	if err != nil || run.Ran {
		t.Errorf("mw check was given the line to run: %+v, %v", run, err)
	}
}

// A check that waits behind a batch says the batch keeps the lock across the rig's
// parts only where the batch runs them: not where the rig names a related-tests line
// in force (mw-svhwiaj.23).
func TestLandingChecksOfMwCheckSayTheBatchKeepsTheLockOnlyWhereItRunsTheParts(t *testing.T) {
	const parts = "[tests]\nlampas = \"true\"\n[test_parts.lampas]\nlint = \"true\"\nunit = \"true\"\n"
	const line = "[related_tests]\nlampas = \"echo {files}\"\n"
	miss := func(batch int) application.ShadowRecord {
		return missAt(batch, time.Date(2026, 12, 24, 9, batch, 0, 0, time.UTC))
	}
	for _, c := range []struct {
		name    string
		config  string
		shadows []application.ShadowRecord
		keeps   bool
	}{
		{name: "a line in force", config: parts + line},
		{name: "no line", config: parts, keeps: true},
		{name: "a line two real misses put out of force", config: parts + line, shadows: []application.ShadowRecord{miss(1), miss(2)}, keeps: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			writeGateConfig(t, home, c.config)
			files := vault.New(t.TempDir())
			for _, record := range c.shadows {
				if err := files.AppendShadow(context.Background(), record); err != nil {
					t.Fatal(err)
				}
			}
			checks, err := landingChecks(filepath.Dir(filepath.Dir(files.SnapshotsPath())), gateCommands{parts: true})
			if err != nil {
				t.Fatal(err)
			}
			said := saidBehindAGateLockOf(t, "batch 552 of lampas", checks)
			if !strings.Contains(said, "a batch goes ahead of single stories") {
				t.Fatalf("no line said a batch holds the gate lock:\n%s", said)
			}
			if got := strings.Contains(said, "keeps the lock across its 2 parts"); got != c.keeps {
				t.Errorf("says the batch keeps the lock across its parts: %v, want %v\n%s", got, c.keeps, said)
			}
		})
	}
}

// saidBehindAGateLockOf is what mw check says on a story of millwright while holder
// has the host's gate lock, with checks as its Checks and its Parts.
func saidBehindAGateLockOf(t *testing.T, holder string, checks *rig.Checks) string {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	held, err := gate.Take(context.Background(), holder, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Holding.Release(context.Background()) })
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	records := &aRunRecord{}
	var said strings.Builder
	// The wait runs out, so the check ends in an error having run nothing.
	_, err = application.Check{
		Tracker: tracker, Landing: aBranchOneAhead{}, Checks: &testsThatMustNotRun{}, Parts: checks,
		GateLock: gate, Slot: rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond)), Records: records, Logs: records,
		PartSlotWait: 50 * time.Millisecond, Vault: "/home/mw/vault", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir},
		Out:  &said,
	}.Run(context.Background(), "mw-x.1")
	if err == nil {
		t.Fatalf("expected the check to run nothing behind a held gate lock:\n%s", said.String())
	}
	return said.String()
}
