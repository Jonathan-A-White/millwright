package application_test

import (
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

const aPlainAcceptance = "1. The build passes.\n2. The screen shows the new label."

func TestCloseOutLetsAnAllowedReasonLand(t *testing.T) {
	cases := []struct {
		name    string
		comment string
		unmet   int
	}{
		{"needs his phone", "AC 2 not run: needs his phone", 0},
		{"needs the Governor's phone", "AC 2 NOT RUN: needs the Governor's phone.", 0},
		{"another host", "AC 2 not run: needs another host", 0},
		{"run on another host", "AC 2 was not run here because it runs on another host.", 0},
		{"hitl", "AC 2 not run: it is hitl", 0},
		{"human in the loop", "AC 2 not run: a human-in-the-loop check", 0},
		{"a reason beside a plain one", "AC 1 not met; AC 2 not run: needs his phone", 1},
		{"no reason", "AC 2 not run", 1},
		{"another reason", "AC 2 not run: the host was busy", 1},
		{"a negated reason", "AC 2 not run: it does not need his phone", 1},
		{"a reason in a quote", "AC 2 not run; the line 'needs his phone' is in the old comment", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			unmet, _ := application.UnmetCriteriaAfterHandoff(c.comment, aPlainAcceptance)
			if len(unmet) != c.unmet {
				t.Errorf("expected %d unmet, got %q", c.unmet, unmet)
			}
		})
	}
}

// An allowed reason for one criterion does not hide another criterion said
// unmet in the same sentence, joined by a comma (mw-gq6.2008).
func TestAnAllowedReasonOfOneCriterionDoesNotHideAnother(t *testing.T) {
	cases := []struct {
		name    string
		comment string
		unmet   int
	}{
		{"unmet then a reason, joined by a comma", "AC 1 not met, AC 2 not run: needs his phone", 1},
		{"unmet then a reason, joined by a comma and and", "AC 1 not met, and AC 2 not run: needs his phone", 1},
		{"a reason then an unmet", "AC 2 not run: needs his phone, AC 1 not met", 1},
		{"a reason for the one criterion", "AC 1 met, AC 2 not run: needs his phone", 0},
		{"a reason for each", "AC 1 not run: needs another host, AC 2 not run: needs his phone", 0},
		{"a reason that names two criteria", "AC 1 and AC 2 not run: needs his phone", 0},
		{"a reason after a comma in one clause", "AC 2 not run, needs his phone", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			unmet, _ := application.UnmetCriteriaAfterHandoff(c.comment, aPlainAcceptance)
			if len(unmet) != c.unmet {
				t.Errorf("expected %d unmet, got %q", c.unmet, unmet)
			}
		})
	}
}

// A comma before 'ACs 2 and 3' starts a next criterion's clause as 'AC 2'
// does, so a reason given for them does not hide an unmet before it.
func TestAllowedReasonStopsAtACsPlural(t *testing.T) {
	acceptance := "1. The build passes.\n2. The screen shows the new label.\n3. The phone shows it too."
	cases := []struct {
		name    string
		comment string
		unmet   int
	}{
		{"unmet then plural, joined by a comma", "AC 1 not met, ACs 2 and 3 not run: needs his phone", 1},
		{"unmet then plural, joined by a comma and and", "AC 1 not met, and ACs 2 and 3 not run: needs his phone", 1},
		{"a reason for the plural alone", "AC 1 met, ACs 2 and 3 not run: needs his phone", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			unmet, _ := application.UnmetCriteriaAfterHandoff(c.comment, acceptance)
			if len(unmet) != c.unmet {
				t.Errorf("expected %d unmet, got %q", c.unmet, unmet)
			}
		})
	}
}
