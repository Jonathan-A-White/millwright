package application_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestFailingTestsReadsEveryRunnersWords(t *testing.T) {
	output := strings.Join([]string{
		" FAIL  src/review.test.tsx > Review > shows the due count",
		" × Review > shows the due count 31ms",
		" ✓ Review > shows the title 4ms",
		"--- FAIL: TestLedger (0.00s)",
		"    --- FAIL: TestLedger/second (0.00s)",
		"FAIL\tgithub.com/Jonathan-A-White/millwright/application\t0.012s",
		"FAIL",
		"  ✘  1 [chromium] › home.spec.ts:3:1 › opens (1.2s)",
		" FAIL  src/review.test.tsx > Review > shows the due count",
		"\x1b[31m × \x1b[39mcoloured 2ms",
	}, "\n")
	names, more := application.FailingTests(output, 20)
	want := []string{
		"FAIL src/review.test.tsx > Review > shows the due count",
		"× Review > shows the due count",
		"--- FAIL: TestLedger",
		"--- FAIL: TestLedger/second",
		"✘ 1 [chromium] › home.spec.ts:3:1 › opens",
		"× coloured",
	}
	if more != 0 || strings.Join(names, "\n") != strings.Join(want, "\n") {
		t.Errorf("FailingTests = %q (+%d more), want %q", names, more, want)
	}
}

func TestFailingTestsListsAtMostTheLimitAndCountsTheRest(t *testing.T) {
	var out strings.Builder
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&out, "--- FAIL: TestN%d (0.00s)\n", i)
	}
	names, more := application.FailingTests(out.String(), application.FailingTestsListed)
	if len(names) != 20 || more != 5 {
		t.Errorf("got %d names and %d more, want 20 and 5", len(names), more)
	}
	block := application.FailingTestsBlock(out.String())
	if !strings.HasPrefix(block, "Failing tests (25):\n- --- FAIL: TestN0\n") || !strings.HasSuffix(block, "\n- and 5 more") {
		t.Errorf("block = %q", block)
	}
	if short := application.FailingTestsShort(out.String()); short != "failing: --- FAIL: TestN0; --- FAIL: TestN1; --- FAIL: TestN2 (and 22 more)" {
		t.Errorf("short = %q", short)
	}
}

func TestOutputThatNamesNoTestGivesNoFailingTests(t *testing.T) {
	if got := application.FailingTestsBlock("undefined: Ledger\n"); got != "" {
		t.Errorf("block = %q, want none", got)
	}
	if got := application.FailingTestsShort("undefined: Ledger\n"); got != "" {
		t.Errorf("short = %q, want none", got)
	}
}

func TestAGateLogOverTheCapKeepsItsHeadAndItsTail(t *testing.T) {
	small := "short output\n"
	if got := application.CapGateLog(small); got != small {
		t.Errorf("a small output was changed: %q", got)
	}
	big := "HEAD" + strings.Repeat("x", application.GateLogCap*2) + "TAIL"
	got := application.CapGateLog(big)
	if len(got) > application.GateLogCap+200 {
		t.Errorf("the log is %d bytes, over its cap", len(got))
	}
	if !strings.HasPrefix(got, "HEAD") || !strings.HasSuffix(got, "TAIL") || !strings.Contains(got, "bytes left out by mw") {
		t.Errorf("the head, the tail and the note were not all kept")
	}
}

// mw-gq6.970: a Playwright test is one test by its file and title, whatever its
// ✘ index, its line or its retry mark.
func TestAPlaywrightTestWithARetryAndAMovedLineIsOneFailingTest(t *testing.T) {
	output := strings.Join([]string{
		"  ✘  1 [shots] › tests/e2e/home.spec.ts:296:5 › opens the home (1.2s)",
		"  ✘  2 [shots] › tests/e2e/home.spec.ts:296:5 › opens the home (retry #1) (1.3s)",
		"  ✘  3 [shots] › tests/e2e/home.spec.ts:299:5 › opens the home (retry #2) (1.1s)",
		"  ✘  4 [shots] › tests/e2e/home.spec.ts:310:5 › shows the count (0.9s)",
		"  ✘  5 [shots] › tests/e2e/other.spec.ts:10:5 › opens the home (0.9s)",
	}, "\n")
	names, more := application.FailingTests(output, 20)
	want := []string{
		"✘ 1 [shots] › tests/e2e/home.spec.ts:296:5 › opens the home",
		"✘ 4 [shots] › tests/e2e/home.spec.ts:310:5 › shows the count",
		"✘ 5 [shots] › tests/e2e/other.spec.ts:10:5 › opens the home",
	}
	if more != 0 || strings.Join(names, "\n") != strings.Join(want, "\n") {
		t.Errorf("FailingTests = %q (+%d more), want %q", names, more, want)
	}
	if block := application.FailingTestsBlock(output); !strings.HasPrefix(block, "Failing tests (3):\n") {
		t.Errorf("block = %q, want a count of 3", block)
	}
	if short := application.FailingTestsShort(output); short != "failing: "+strings.Join(want, "; ") {
		t.Errorf("short = %q", short)
	}
	// The sentence a flake is folded by keeps the first line's words, as old
	// ledger lines (which named each ✘ line whole) did.
	flaked := application.FlakedTests(output)
	if flaked != strings.Join(want, "; ") {
		t.Errorf("FlakedTests = %q, want %q", flaked, strings.Join(want, "; "))
	}
	if one := application.FlakedTests(want[0]); one != want[0] {
		t.Errorf("a single ✘ line is named %q, want it as it was", one)
	}
}

// The marks a vitest or jest reporter puts before a failed test other than the
// multiplication sign: ✗ and ✕ (mw-gq6.1970).
func TestFailingTestsReadsTheCrossMarksOfAJavaScriptReporter(t *testing.T) {
	output := "  ✓ passes 3ms\n  ✗ the page sets itself up 12ms\n  ✕ the page watches 5ms\n  × the page tears down 4ms\n"
	names, more := application.FailingTests(output, 20)
	want := []string{"✗ the page sets itself up", "✕ the page watches", "× the page tears down"}
	if more != 0 || strings.Join(names, "|") != strings.Join(want, "|") {
		t.Errorf("expected %q, got %q (and %d more)", want, names, more)
	}
}

// A vitest verbose reporter on a terminal with no unicode draws a failed test
// with a plain `x` where it draws `×` elsewhere (mw-gq6.1994). The mark counts
// only when the line is indented, as a reporter's tests are, and the word after
// it is not an operator, so a line that merely starts with x is not a test.
func TestFailingTestsReadsXAsAFailedMarkOfAVerboseReporter(t *testing.T) {
	output := strings.Join([]string{
		"x is not defined",
		" ✓ Review > shows the title 4ms",
		"   x Review > shows the due count 31ms",
		"    x = compute(a, b)",
		"      x > 3 is false",
		"x flush left is not a test",
		"\x1b[31m  x \x1b[39mcoloured 2ms",
		"  xylophone is not a mark",
	}, "\n")
	names, more := application.FailingTests(output, 20)
	want := []string{"x Review > shows the due count", "x coloured"}
	if more != 0 || strings.Join(names, "|") != strings.Join(want, "|") {
		t.Errorf("expected %q, got %q (and %d more)", want, names, more)
	}
}

// mw-gq6.2279: a flake is named by its file and title whichever shape vitest's
// FAIL line has, without a project's label or a suite's brackets.
func TestFlakedTestsReadsEveryVitestFailureLine(t *testing.T) {
	for _, c := range []struct{ name, output, want string }{
		{"a title", " FAIL  src/a.test.ts > suite > title\n", "src/a.test.ts:suite > title"},
		{"a project's title", " FAIL  |web| src/a.test.ts > title\n", "src/a.test.ts:title"},
		{"a suite", " FAIL  src/a.test.ts [ src/a.test.ts ]\n", "src/a.test.ts"},
		{"a project's suite", " FAIL  |web| src/a.test.ts [ src/a.test.ts ]\n", "src/a.test.ts"},
		{"one test in two projects is named once", " FAIL  |web| src/a.test.ts > title\n FAIL  |node| src/a.test.ts > title\n", "src/a.test.ts:title"},
		{"a file that is no test file is read as before", " FAIL  src/a.ts > title\n", "src/a.ts:title"},
	} {
		if got := application.FlakedTests(c.output); got != c.want {
			t.Errorf("%s: FlakedTests = %q, want %q", c.name, got, c.want)
		}
	}
}
