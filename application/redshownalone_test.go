package application_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2364: the red words of the changed specs, and of a part of mw check,
// named as failing a test that a run alone had shown to pass.

// bothFail is the output of a run in which TestA and TestB failed.
const bothFail = "--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n"

// onlyAFailsAlone is the run by name in which TestA fails and TestB passes.
func onlyAFailsAlone() (application.NamedRun, error) {
	return failedOnMain("--- FAIL: TestA (0.01s)\nFAIL\n"), nil
}

func twoFailedSpecs() application.SpecsChecked {
	return application.SpecsChecked{
		Checked: application.Checked{Command: "npx playwright test", Output: bothFail},
		Specs:   []string{"tests/e2e/a.spec.ts", "tests/e2e/b.spec.ts"},
	}
}

// failingBlockOf is the "Failing tests" list of text: its heading and the lines
// that begin "- " under it; empty when text holds none.
func failingBlockOf(text string) string {
	_, after, found := strings.Cut(text, "Failing tests (")
	if !found {
		return ""
	}
	lines := strings.Split("Failing tests ("+after, "\n")
	end := 1
	for end < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end]), "- ") {
		end++
	}
	return strings.Join(lines[:end], "\n")
}

// expectOnlyANamed expects text to name TestA as failing and not TestB, and to
// say on a line of its own that TestB passed alone on the story's tree.
func expectOnlyANamed(t *testing.T, what, text string) {
	t.Helper()
	block := failingBlockOf(text)
	if !strings.Contains(block, "TestA") || strings.Contains(block, "TestB") {
		t.Errorf("%s: expected a failing-tests block naming TestA and not TestB, got %q in:\n%s", what, block, text)
	}
	said := func(line string) bool { return strings.TrimSpace(line) == "passed alone on the story's tree: TestB" }
	if !slices.ContainsFunc(strings.Split(text, "\n"), said) {
		t.Errorf("%s: expected a line saying TestB passed alone on the story's tree, got:\n%s", what, text)
	}
}

func TestAChangedSpecsRedNamesNoSpecThatPassedAlone(t *testing.T) {
	t.Run("one fails alone and one passes alone", func(t *testing.T) {
		specs := &aSpecsHost{results: []application.SpecsChecked{twoFailedSpecs()}, loads: busyAfterRun(1)}
		got := aStoryWhoseChangedSpecsFail(t, specs, true, onlyAFailsAlone)

		if got.report.Landed || got.report.Reason != application.ReasonTestsFail {
			t.Fatalf("expected a tests-fail refusal, got err %v, reason %q, why %q", got.err, got.report.Reason, got.report.Why)
		}
		if !strings.Contains(got.report.Why, "[failing: --- FAIL: TestA]") || strings.Contains(got.report.Why, "TestB") || strings.Contains(got.report.Why, "b.spec.ts") {
			t.Errorf("expected the refusal to name TestA as failing and nothing of TestB, got %q", got.report.Why)
		}
		expectOnlyANamed(t, "the mail", got.mail)
	})

	t.Run("every one passes alone and the second run fails", func(t *testing.T) {
		specs := &aSpecsHost{results: []application.SpecsChecked{twoFailedSpecs()}, loads: busyAfterRun(1)}
		got := aStoryWhoseChangedSpecsFail(t, specs, true, namedPasses)

		if got.report.Landed || got.report.Reason != application.ReasonTestsFail || specs.runs != 2 {
			t.Fatalf("expected a tests-fail refusal after two runs, got err %v, reason %q, why %q after %d runs", got.err, got.report.Reason, got.report.Why, specs.runs)
		}
		block := failingBlockOf(got.mail)
		for _, name := range []string{"TestA", "TestB"} {
			if !strings.Contains(block, name) {
				t.Errorf("expected the second red to name %s as failing, got %q in:\n%s", name, block, got.mail)
			}
		}
	})
}

func TestAPartsRedNamesNoTestThatPassedAlone(t *testing.T) {
	// aPartOfTwo is a red part whose TestA and TestB failed, whose run by name
	// answers namedPasses or fails the first it is asked for.
	aPartOfTwo := func(t *testing.T, namedPasses bool) *redPartRig {
		r := aRedPart(t, []bool{false}, namedPasses, underLoad())
		r.part.failure = bothFail
		return r
	}
	records := func(t *testing.T, r *redPartRig) map[string]string {
		t.Helper()
		kept, err := r.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckPartFailedFileName(1, 1, 1))
		if err != nil {
			t.Fatalf("expected the failed run kept: %v", err)
		}
		return map[string]string{"the part's record": r.record(t), "the kept failed run": kept}
	}

	t.Run("one fails alone and one passes alone", func(t *testing.T) {
		r := aPartOfTwo(t, false) // aloneNamed fails the first test it is asked for

		if err := r.check(); err == nil {
			t.Fatalf("expected the part to stay failed\n%s", r.said.String())
		}
		expectOnlyANamed(t, "what is printed", r.said.String())
		for what, text := range records(t, r) {
			expectOnlyANamed(t, what, text)
		}
		kept := records(t, r)["the kept failed run"]
		if !strings.Contains(kept, "--- FAIL: TestB (0.01s)") {
			t.Errorf("expected the whole output of the failed run not to be cut, got:\n%s", kept)
		}
	})

	t.Run("every one passes alone and the second run fails", func(t *testing.T) {
		r := aPartOfTwo(t, true)

		if err := r.check(); err == nil || r.part.ran != 2 {
			t.Fatalf("expected the part to fail when run again, got %v after %d run(s)\n%s", err, r.part.ran, r.said.String())
		}
		for what, text := range map[string]string{"what is printed": r.said.String(), "the part's record": r.record(t)} {
			block := failingBlockOf(text)
			for _, name := range []string{"TestA", "TestB"} {
				if !strings.Contains(block, name) {
					t.Errorf("%s: expected the second red to name %s as failing, got %q in:\n%s", what, name, block, text)
				}
			}
		}
	})
}
