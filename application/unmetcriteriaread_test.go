package application

import (
	"context"
	"testing"
	"time"
)

// mw-gq6.2064: a sentence naming criteria as 'ACs 1 and 3' is read as an unmet
// criterion, as ReadACNotMet's acNotMetLine already reads it.
func TestUnmetCriteriaReadsACsPlural(t *testing.T) {
	got := UnmetCriteria("Built it. ACs 1 and 3 NOT met. Then the rest.")
	if len(got) != 1 || got[0] != "ACs 1 and 3 NOT met" {
		t.Errorf("expected 'ACs 1 and 3 NOT met' read as one unmet sentence, got %q", got)
	}
	read, _ := UnmetCriteriaRead("ACs 1 and 3 NOT met: the host was down.", "1. One.\n2. Two.\n3. Three.")
	if len(read) != 1 {
		t.Fatalf("expected one unmet sentence from UnmetCriteriaRead, got %+v", read)
	}
	if len(read[0].Criteria) != 2 || read[0].Criteria[0].N != 1 || read[0].Criteria[1].N != 3 {
		t.Errorf("expected criteria 1 and 3 named, got %+v", read[0].Criteria)
	}
}

type metByMayorTracker struct {
	readFailTracker
	commented []string
}

func (t *metByMayorTracker) CommentOnStory(_ context.Context, _ string, text string) error {
	t.commented = append(t.commented, text)
	return nil
}

// mw-gq6.2065: recordMetByMayor reads the closing comment as the refusal does,
// with the story's acceptance, so a criterion not run for a reason the Builder
// cannot mend is no unmet criterion to the one and none to the other.
func TestMetByMayorReadsTheSameUnmetSentencesAsTheRefusal(t *testing.T) {
	const acceptance = "1. One.\n2. Two.\n3. Three."
	for name, tc := range map[string]struct {
		sentence string
		unmet    bool
	}{
		"needs his phone": {"AC 2 not run: needs his phone.", false},
		"a plain reason":  {"AC 2 not met: the test is red.", true},
	} {
		t.Run(name, func(t *testing.T) {
			at := time.Now()
			comment := "Built it.\n\n" + tc.sentence + "\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"
			tracker := &metByMayorTracker{readFailTracker: readFailTracker{comments: []Comment{{Text: comment, Created: at.Add(time.Minute)}}}}
			n, c := closingReadNext(&readFailLanding{committed: at}, &tracker.readFailTracker)
			n.Tracker = tracker
			n.MetByMayor, n.MetByMayorGiven = "ran AC 2 on the phone: it passed", true
			c.detail.Acceptance = acceptance

			refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
			refusedForUnmet := refused && refusal.Reason == ReasonUnmetCriterion
			if refusedForUnmet != tc.unmet {
				t.Errorf("the refusal read unmet=%v, want %v", refusedForUnmet, tc.unmet)
			}
			if err := n.recordMetByMayor(context.Background(), c, &NextReport{}); err != nil {
				t.Fatal(err)
			}
			if recorded := len(tracker.commented) == 1; recorded != tc.unmet {
				t.Errorf("recordMetByMayor read unmet=%v, want %v (comments %q)", recorded, tc.unmet, tracker.commented)
			}
		})
	}
}

// mw-gq6.2066: a single-quoted span closed by a semicolon is masked, so a comment
// that quotes the form of an unmet line is not read as saying the criterion unmet.
func TestASingleQuoteClosedByASemicolonIsMasked(t *testing.T) {
	for _, comment := range []string{
		"The refusal reads 'AC 3 NOT met'; it did not fire here.",
		"The refusal reads 'AC 3 NOT met'; AC 3 passes.",
	} {
		if got := UnmetCriteria(comment); len(got) != 0 {
			t.Errorf("%q: expected no unmet criterion, got %q", comment, got)
		}
	}
	if got := UnmetCriteria("AC 3 NOT met; the rest passes."); len(got) != 1 {
		t.Errorf("expected a plain 'AC 3 NOT met;' still read, got %q", got)
	}
}

// mw-gq6.2064: the readers that look at the numbers of a sentence read 'ACs 1 and
// 3' as they read 'AC 1 and AC 3': 'not done' of named criteria is not outside work,
// and a criterion not optional among them keeps the sentence unmet.
func TestTheNumbersOfACsPluralAreReadByTheOtherReaders(t *testing.T) {
	const acceptance = "1. One, optional.\n2. Two.\n3. Three."
	if got, _ := UnmetCriteriaAfterHandoff("ACs 1 and 3 NOT done.", acceptance); len(got) != 1 {
		t.Errorf("expected 'ACs 1 and 3 NOT done' read as unmet (3 is not optional), got %q", got)
	}
	if got, _ := UnmetCriteriaAfterHandoff("ACs 1 and 2 NOT done.", acceptance); len(got) != 1 {
		t.Errorf("expected 'ACs 1 and 2 NOT done' read as unmet, got %q", got)
	}
	const mayors = "1. The Mayor runs one.\n2. Two.\n3. The Mayor runs three."
	got, handed := UnmetCriteriaAfterHandoff("ACs 1 and 3 NOT run: handed to the Mayor.", mayors)
	if len(got) != 0 || len(handed.ACs) != 2 {
		t.Errorf("expected ACs 1 and 3 handed to the Mayor, got unmet %q, handed %+v", got, handed.ACs)
	}
}
