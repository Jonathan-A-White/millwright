package application_test

// scripts/check-test-sleeps.sh, which make lint and make test run, refuses a
// new real-time wait in a *_test.go file (mw-t5shinh.52, the sweep of
// mw-t5shinh.6; mw-gq6.897, mw-gq6.921 and mw-gq6.1030 were flakes of this
// class): a time.Sleep, or a time.After, time.NewTimer or context.WithTimeout
// with a literal duration. The ones already there are counted per file in
// scripts/test-sleeps-baseline.txt; a new one needs a fix (wait on the
// condition, an injected clock) or a mark, '// a real-time wait: <reason>', on
// its line or the line above. These tests run the script on throwaway trees,
// and on this repository.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The calls are built from pieces so that this file's own lines are not the
// ones the script counts.
const (
	aSleepCall   = "time" + ".Sleep(100 * time.Millisecond)"
	anAfterCall  = "<-time" + ".After(5 * time.Second)"
	aNoWaitCall  = "time" + ".Now()"
	aMark        = "// a real-time wait: nothing must happen in this window"
	sleepsBase   = "scripts/test-sleeps-baseline.txt"
	sleepsHeader = "# counts\n"
)

func checkTestSleeps(t *testing.T, root string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("../scripts/check-test-sleeps.sh")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", script, root)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func aSleepsTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func aTestBody(lines ...string) string {
	return "package x\n\nfunc TestX() {\n\t" + strings.Join(lines, "\n\t") + "\n}\n"
}

func TestTestSleepsRefusesABareSleepNamingTheFixes(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody(aSleepCall),
		sleepsBase:    sleepsHeader,
	})
	out, err := checkTestSleeps(t, root)
	if err == nil {
		t.Fatalf("a bare sleep in a test was passed:\n%s", out)
	}
	for _, want := range []string{"a/x_test.go:4", "wait on the condition", "fake clock", "a real-time wait:"} {
		if !strings.Contains(out, want) {
			t.Errorf("the refusal lacks %q:\n%s", want, out)
		}
	}
}

func TestTestSleepsRefusesALiteralTimeoutWait(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody("select {", "case "+anAfterCall+":", "}"),
		sleepsBase:    sleepsHeader,
	})
	if out, err := checkTestSleeps(t, root); err == nil {
		t.Fatalf("a literal time.After wait was passed:\n%s", out)
	}
}

func TestTestSleepsPassesAMarkOnTheLineOrTheLineAbove(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody(aMark, aSleepCall, aSleepCall+" "+aMark),
		sleepsBase:    sleepsHeader,
	})
	if out, err := checkTestSleeps(t, root); err != nil {
		t.Fatalf("a marked sleep was refused: %v\n%s", err, out)
	}
}

func TestTestSleepsRefusesAMarkWithNoReason(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody("// a real-time wait:", aSleepCall),
		sleepsBase:    sleepsHeader,
	})
	if out, err := checkTestSleeps(t, root); err == nil {
		t.Fatalf("a mark with no reason was passed:\n%s", out)
	}
}

func TestTestSleepsPassesABaselinedFileAndRefusesOneThatGained(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody(aSleepCall),
		sleepsBase:    sleepsHeader + "a/x_test.go 1\n",
	})
	if out, err := checkTestSleeps(t, root); err != nil {
		t.Fatalf("a baselined sleep was refused: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "a/x_test.go"), []byte(aTestBody(aSleepCall, aSleepCall)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := checkTestSleeps(t, root)
	if err == nil {
		t.Fatalf("a file that gained a sleep was passed:\n%s", out)
	}
	if !strings.Contains(out, "a/x_test.go") {
		t.Errorf("the refusal does not name the file:\n%s", out)
	}
}

func TestTestSleepsIgnoresCommentsNonTestFilesAndOtherCalls(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody("// "+aSleepCall, "_ = "+aNoWaitCall),
		"a/x.go":      aTestBody(aSleepCall),
		sleepsBase:    sleepsHeader,
	})
	if out, err := checkTestSleeps(t, root); err != nil {
		t.Fatalf("a comment, a non-test file or another call was refused: %v\n%s", err, out)
	}
}

func TestTestSleepsNotesAFileUnderItsBaseline(t *testing.T) {
	root := aSleepsTree(t, map[string]string{
		"a/x_test.go": aTestBody(aSleepCall),
		sleepsBase:    sleepsHeader + "a/x_test.go 3\n",
	})
	out, err := checkTestSleeps(t, root)
	if err != nil {
		t.Fatalf("a file under its baseline was refused: %v\n%s", err, out)
	}
	if !strings.Contains(out, "lower it") {
		t.Errorf("no note to lower the baseline:\n%s", out)
	}
}

func TestTestSleepsPassesThisRepository(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := checkTestSleeps(t, root); err != nil {
		t.Fatalf("this repository was refused: %v\n%s", err, out)
	}
}
