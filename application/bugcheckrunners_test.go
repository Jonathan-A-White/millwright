package application

import "testing"

// A numbered criterion that begins with a shell text tool is another check, as one
// that begins with npx or go is: the title's spec is then the symptom's and not the
// bug's check (mw-gq6.1828).
func TestBugCheckTakesNoCheckFromTheTitleWhenTheAcceptanceRunsAShellTextTool(t *testing.T) {
	const spec = "tests/unit/x.test.tsx"
	title := "[bug] spell-forge: " + spec + " passes while the answer is wrong"
	for name, acceptance := range map[string]string{
		"sed":                 "1. sed -n 1,5p " + spec + " | grep -c foo prints 0",
		"grep":                "1. grep -c foo " + spec + " prints 0",
		"awk":                 "1. awk '/foo/' " + spec + " | wc -l prints 0",
		"sh":                  "1. sh -c 'grep -c foo " + spec + "' prints 0",
		"bash":                "1. bash -c 'grep -c foo " + spec + "' prints 0",
		"test":                "1. test -s " + spec + " exits 1",
		"find":                "1. find tests -name x.test.tsx prints nothing",
		"wc":                  "1. wc -l " + spec + " prints 0",
		"in backticks":        "1. `grep -c foo " + spec + "` prints 0",
		"under an assignment": "1. `FOO=1 grep -c foo " + spec + "` prints 0",
	} {
		t.Run(name, func(t *testing.T) {
			detail := StoryDetail{Acceptance: acceptance}
			detail.Story.Title = title
			check, found, asked := bugCheck(detail, "src/a.ts")
			if found || !asked {
				t.Errorf("bugCheck = %+v, found %v, asked %v: want no check from the title", check, found, asked)
			}
		})
	}
}

// The title's spec is still the check when the acceptance runs no other command.
func TestBugCheckKeepsTheTitleSpecWhenNoShellTextToolRunsAnother(t *testing.T) {
	const spec = "tests/unit/x.test.tsx"
	detail := StoryDetail{Acceptance: "1. The spec " + spec + " passes.\n2. The word grep appears in prose."}
	detail.Story.Title = "[bug] spell-forge: " + spec + " fails"
	check, found, _ := bugCheck(detail, "src/a.ts")
	if !found || check.Source != CheckFromTitle || check.Spec != spec {
		t.Errorf("bugCheck = %+v, found %v: want the title spec", check, found)
	}
}
