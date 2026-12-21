package application

import "testing"

// mw-gq6.2098: a finding's command that passed but skipped tests may have skipped
// the finding's own, so its pass is no proof the finding is fixed on main (as the
// re-run of a spec reads it, mw-gq6.2093 and mw-gq6.2095).
func TestFoundFixedOnMainIsNotFixedWhenTheRunSkippedTests(t *testing.T) {
	skipped := FindingAnswer{Sha: "9f3c2ab41d0e", Ran: true, Passed: true, Tail: "  3 passed, 46 skipped (4.1s)\n"}
	if fixed, how := foundFixedOnMain("npx vitest run src/a.test.ts", nil, skipped); fixed {
		t.Errorf("expected a pass that skipped 46 tests to leave the finding not fixed, got fixed: %s", how)
	}

	clean := FindingAnswer{Sha: "9f3c2ab41d0e", Ran: true, Passed: true, Tail: "  3 passed (4.1s)\n"}
	if fixed, _ := foundFixedOnMain("npx vitest run src/a.test.ts", nil, clean); !fixed {
		t.Errorf("expected a pass that skipped nothing to be fixed")
	}

	zero := FindingAnswer{Sha: "9f3c2ab41d0e", Ran: true, Passed: true, Tail: "  3 passed, 0 skipped (4.1s)\n"}
	if fixed, _ := foundFixedOnMain("npx vitest run src/a.test.ts", nil, zero); !fixed {
		t.Errorf("expected a pass with 0 skipped to be fixed")
	}
}

func TestFindingAnswerSkippedReadsTheSummaryOfTheTail(t *testing.T) {
	for tail, want := range map[string]int{
		"  3 passed, 46 skipped (4.1s)\n":                    46,
		"\x1b[32m3 passed\x1b[0m | \x1b[33m2 skipped\x1b[0m": 2,
		"ok  \tgithub.com/x/y\t0.3s\n":                       0,
	} {
		if got := (FindingAnswer{Tail: tail}).Skipped(); got != want {
			t.Errorf("Skipped of %q = %d, want %d", tail, got, want)
		}
	}
}
