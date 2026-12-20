package application

import (
	"context"
	"strings"
	"testing"
	"time"
)

// mw-gq6.2058: the unmet-criterion refusal names, beside the comment's own
// sentence, the acceptance line of each criterion the sentence named, its number
// and its words, so the Mayor reads what was matched.
func TestUnmetCriterionRefusalNamesTheAcceptanceLine(t *testing.T) {
	const acceptance = "1. The first thing works.\n" +
		"2. The second thing passes when run end to end\n   against the real rig.\n" +
		"3. The third thing works."
	for name, tc := range map[string]struct {
		sentence string
		want     []string
		not      []string
	}{
		"one criterion":       {"AC 2 not met: the test does not pass yet.", []string{"AC 2: The second thing passes when run end to end against the real rig."}, []string{"AC 1:", "AC 3:"}},
		"two in one sentence": {"AC 1 and AC 3 not run: the host was down.", []string{"AC 1: The first thing works.", "AC 3: The third thing works."}, []string{"AC 2:"}},
		"a list of numbers":   {"AC 1 and 3 NOT met: the host was down.", []string{"AC 1: The first thing works.", "AC 3: The third thing works."}, []string{"AC 2:"}},
		"one the story lacks": {"AC 9 not met: it was too big.", []string{"AC 9: (not in the story's acceptance)"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			at := time.Now()
			comment := "Built it.\n\n" + tc.sentence + "\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"
			n, c := closingReadNext(&readFailLanding{committed: at}, &readFailTracker{comments: []Comment{{Text: comment, Created: at.Add(time.Minute)}}})
			c.detail.Acceptance = acceptance
			refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
			if !refused || refusal.Reason != ReasonUnmetCriterion {
				t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonUnmetCriterion, refusal, refused)
			}
			if said := strings.TrimSuffix(tc.sentence, "."); !strings.Contains(refusal.Said, said) || !strings.Contains(refusal.Why, said) {
				t.Errorf("expected the refusal to keep the comment's sentence %q, got why %q, said:\n%s", said, refusal.Why, refusal.Said)
			}
			for _, want := range tc.want {
				if !strings.Contains(refusal.Said, want) {
					t.Errorf("expected the refusal to print the acceptance line %q, said:\n%s", want, refusal.Said)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(refusal.Said, not) {
					t.Errorf("expected the refusal not to print %q, a criterion the sentence did not name, said:\n%s", not, refusal.Said)
				}
			}
			if first := strings.SplitN(tc.want[0], ":", 2)[0]; !strings.Contains(refusal.Why, first) {
				t.Errorf("expected the refusal's first line to name %s, got %q", first, refusal.Why)
			}
		})
	}
}

// mw-gq6.2058: the bare words 'acceptance criteria' in prose name no criterion
// (the sentence mw-gq6.1973 was refused for on 2026-12-13); 'AC n' still does.
func TestProseAboutAcceptanceCriteriaIsNotAnUnmetCriterion(t *testing.T) {
	prose := "Not done: the fold's acceptance criteria must still name each id (a Mayor's text), and mw file does not check that the member ids exist."
	if got := UnmetCriteria(prose); len(got) != 0 {
		t.Errorf("expected the prose read as no unmet criterion, got %q", got)
	}
	for _, acceptance := range []string{"", "1. One.\n2. Two."} {
		if got, _ := UnmetCriteriaAfterHandoff("AC 1 and AC 2 met.\n"+prose, acceptance); len(got) != 0 {
			t.Errorf("acceptance %q: expected the prose read as no unmet criterion, got %q", acceptance, got)
		}
	}
	for _, said := range []string{"AC 3 NOT met", "NOT verified: a real phone in a real car (AC5)"} {
		if got := UnmetCriteria("Built it. " + said + ". Then the rest."); len(got) != 1 || got[0] != said {
			t.Errorf("expected %q still read as an unmet criterion, got %q", said, got)
		}
	}
	if got, _ := UnmetCriteriaAfterHandoff("AC 3 NOT met: the test is red.", "1. One.\n2. Two.\n3. Three."); len(got) != 1 {
		t.Errorf("expected a genuine 'AC 3 NOT met' still refused, got %q", got)
	}
}
