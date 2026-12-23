package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

func missAt(batch int, at time.Time) application.ShadowRecord {
	return application.ShadowRecord{Kind: application.ShadowKind, At: at, Rig: "lampas", Batch: batch, Commit: "c" + string(rune('0'+batch)),
		Misses: []application.ShadowFinding{{File: "a.test.ts"}}}
}

// mw-svhwiaj.5: from the second real miss on, the landing gate of the rig names no
// related-tests line, read when the gate runs, until the rig is cleared.
func TestTheSecondRealMissTakesTheRelatedLineFromEveryLandingGateUntilTheClear(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeGateConfig(t, home, "[tests]\nlampas = \"true\"\nmillwright = \"true\"\n[related_tests]\nlampas = \"echo {files}\"\nmillwright = \"echo {files}\"\n")
	files := vault.New(t.TempDir())
	ctx, at := context.Background(), time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	// mw land's checks are made as the batch begins and read again as its gate runs.
	began, err := landingChecks(filepath.Dir(filepath.Dir(files.SnapshotsPath())), gateCommands{related: true, parts: true, reread: true})
	if err != nil {
		t.Fatal(err)
	}
	named := func(want bool, when string) {
		t.Helper()
		single, err := landingChecks(filepath.Dir(filepath.Dir(files.SnapshotsPath())), gateCommands{related: true, parts: true})
		if err != nil {
			t.Fatal(err)
		}
		if began.NamesRelated("lampas") != want || single.NamesRelated("lampas") != want {
			t.Errorf("%s: mw land names the line: %v, mw next: %v, want %v", when, began.NamesRelated("lampas"), single.NamesRelated("lampas"), want)
		}
		if !began.NamesRelated("millwright") {
			t.Errorf("%s: a rig with no miss lost its line", when)
		}
	}
	keep := func(r application.ShadowRecord) {
		t.Helper()
		if err := files.AppendShadow(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	keep(missAt(1, at))
	named(true, "after one real miss")
	keep(missAt(2, at.Add(time.Hour)))
	named(false, "after two")
	keep(application.ShadowRecord{Kind: application.ShadowClearKind, At: at.Add(2 * time.Hour), Rig: "lampas"})
	named(true, "after the clear")
}

func TestMwConfigSetTakesTheShadowSuiteKeyAndMwReadsItBack(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeGateConfig(t, home, "host = \"laptop\"\n")
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"config", "set", "shadow_suite.lampas", "10"})
	if err := root.Execute(); err != nil {
		t.Fatalf("mw config set shadow_suite.lampas 10: %v\n%s", err, out.String())
	}
	if first, err := config.ShadowSuite(); err != nil || !reflect.DeepEqual(first, map[string]int{"lampas": 10}) {
		t.Errorf("read back %v, %v", first, err)
	}
	writeGateConfig(t, home, "[shadow_suite]\nlampas = \"ten\"\n")
	if _, err := config.ShadowSuite(); err == nil || !strings.Contains(err.Error(), "lampas = 10") {
		t.Errorf("expected a value that is no number refused with what to write, got %v", err)
	}
}

func TestTheBatchOfAShadowRunIsReadFromTheVaultOrFromTheLineGiven(t *testing.T) {
	files, ctx := vault.New(t.TempDir()), context.Background()
	if _, err := (shadowFlags{batch: 7}).theBatch(ctx, files, "lampas"); err == nil {
		t.Error("expected a batch the vault has no line of refused")
	}
	if err := files.AppendBatch(ctx, application.BatchMetric{Rig: "lampas", Batch: 7, Outcome: application.BatchGreen, Commit: "abc"}); err != nil {
		t.Fatal(err)
	}
	if got, err := (shadowFlags{batch: 7}).theBatch(ctx, files, "lampas"); err != nil || got.Commit != "abc" {
		t.Errorf("read %+v, %v", got, err)
	}
	line := `{"kind":"batch","rig":"lampas","batch":8,"commit":"def","outcome":"green"}`
	if got, err := (shadowFlags{batch: 8, line: line}).theBatch(ctx, files, "lampas"); err != nil || got.Commit != "def" {
		t.Errorf("read %+v, %v", got, err)
	}
	if _, err := (shadowFlags{batch: 9, line: line}).theBatch(ctx, files, "lampas"); err == nil {
		t.Error("expected the line of another batch refused")
	}
}

func TestShadowClearKeepsTheClearCommittedInTheVault(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "--allow-empty", "-m", "base"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.test"}} {
		if out, err := gittest.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("MW_VAULT", dir)
	t.Setenv("MW_HOST", "laptop")
	clear := func() error {
		root := newRootCmd()
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		root.SetArgs([]string{"suite", "lampas", "--shadow-clear"})
		return root.Execute()
	}
	if clear() == nil {
		t.Error("expected a rig with no shadow run refused")
	}
	files := vault.New(dir)
	for batch := 1; batch <= 2; batch++ {
		if err := files.AppendShadow(context.Background(), missAt(batch, time.Now().Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	if err := clear(); err != nil {
		t.Fatal(err)
	}
	lines, err := files.Shadows(context.Background())
	if err != nil || len(application.ShortGatesOff(lines)) != 0 {
		t.Errorf("expected the rig cleared, got %+v, %v", lines, err)
	}
	out, err := gittest.Command("git", "-C", dir, "log", "-1", "--format=%s", "--", application.MetricsFile).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "mw suite lampas --shadow-clear" {
		t.Errorf("expected the clear committed, got %q, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "suite")); err == nil {
		t.Error("the clear ran the suite")
	}
}
