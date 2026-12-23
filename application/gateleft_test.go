package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2151: mw check told a Builder to leave the gate to the close-out, and
// the close-out then refused the story because its criterion 'the gate passes'
// was said not met (mw-r3lxnc9.8, 2026-12-23).

const aGateAcceptance = "1. The screen shows only three rows.\n" +
	"5. The rig's gate and npm run test:phone pass (paste both result lines)."

// theRefusedSentence is the AC 5 line of mw-r3lxnc9.8's closing comment, as it
// was written.
const theRefusedSentence = `AC 5 not met: npm run test:phone passed ("25 passed (5.6m)") but the rig's gate ` +
	`cannot be run in this session, because batch 1082 of lampas still holds laptop's gate lock ` +
	`(mw status at 20:03Z: running since 19:00Z), mw check reached its 40m wait limit and said not to ` +
	`run it again, and running the gate by hand would go round that lock; no gate result line exists. ` +
	`It needs no phone and no other host, only the lock: mw next runs it at the close-out on d7e5783, ` +
	`or the Mayor can rescope. Run separately, and not a substitute for the gate: npm run lint clean, ` +
	`npm run build built, npm run typecheck clean; the full npm test was not run.`

func aGateClosingComment(line string) string {
	return "Built it (commit d7e5783).\n\nTHE RIG'S GATE DID NOT RUN. mw check waited 40m and said to leave the gate to the close-out.\n\n" +
		"AC 1 met: the test failed before the change and passes now.\n" + line + "\n\n" +
		"Internal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"
}

type aGateStory struct {
	tracker *apptest.FakeTracker
	lands   *aCommittedLanding
	checks  *scriptedChecks
}

// aStoryWithEveryStepClosed is mw-gq6.9 claimed, its formula finished and line
// on it as its closing comment, written after its newest commit.
func aStoryWithEveryStepClosed(t *testing.T, line string, gatePasses bool) aGateStory {
	t.Helper()
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: application.GateStepTitle})
	now := time.Date(2026, 12, 23, 19, 0, 0, 0, time.UTC)
	committed := now.Add(30 * time.Minute)
	lands := &aCommittedLanding{aLandingLanding{fakeRetryLanding{AheadCount: 1}}, committed}
	dispatch.Now, dispatch.Landing = func() time.Time { return now }, lands
	tracker.Clock = func() time.Time { return now }
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.9", Title: "A story"})
	mustDo(t, tracker.SetAcceptance("mw-gq6.9", aGateAcceptance))
	_, err := dispatch.Run(ctx)
	mustDo(t, err)
	molecule, poured := tracker.Poured("mw-gq6.9")
	if !poured {
		t.Fatal("expected a formula poured for mw-gq6.9")
	}
	for _, step := range molecule.Steps {
		tracker.CloseStep(step.ID)
	}
	mustDo(t, tracker.CommentOnStoryAt("mw-gq6.9", aGateClosingComment(line), committed.Add(time.Hour)))
	return aGateStory{tracker: tracker, lands: lands, checks: &scriptedChecks{passes: []bool{gatePasses}}}
}

// closeOut is mw next on the story, with the records of its run.
func (s aGateStory) closeOut(t *testing.T, records map[string]string) application.NextReport {
	t.Helper()
	vault := newFakeVault()
	vault.written["mw-gq6.9/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	for name, text := range records {
		vault.written["mw-gq6.9/"+name] = text
	}
	report, _ := application.Next{
		Tracker: s.tracker, Vault: vault, GateRecords: vault, Worktrees: s.lands, Landing: s.lands,
		Checks: s.checks, Slot: aSlot{},
		Seat: "builder", Host: "vps",
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Rigs:      map[string]string{"millwright": "/rigs/millwright"},
		Out:       io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-gq6.9")
	return report
}

func aLeftGate() map[string]string {
	return map[string]string{application.CheckLimitFileName(1): aGateWaitNote}
}

func TestAGateLeftToTheCloseOutIsNotAnUnmetCriterionAndTheStoryLandsWhenItPasses(t *testing.T) {
	s := aStoryWithEveryStepClosed(t, theRefusedSentence, true)

	report := s.closeOut(t, aLeftGate())

	if !report.Landed {
		t.Fatalf("expected the story landed, got %s: %s", report.Reason, report.Why)
	}
	if s.checks.runs == 0 {
		t.Error("expected the close-out to run the gate")
	}
	said := strings.Join(s.tracker.Comments("mw-gq6.9"), "\n")
	for _, want := range []string{application.GateLeftMark, "AC 5", "the gate mw next ran passed"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the landing's note to say %q, got:\n%s", want, said)
		}
	}
}

// 'AC 5 NOT met' is what files a bug of an unmet criterion: the gate the
// close-out ran passed, so there is none to file.
func TestALandingFilesNoBugForACriterionLeftToTheCloseOut(t *testing.T) {
	s := aStoryWithEveryStepClosed(t, "AC 5 NOT met: the gate did not run, mw check reached its wait limit; it is left to the close-out.", true)

	report := s.closeOut(t, aLeftGate())

	if !report.Landed {
		t.Fatalf("expected the story landed, got %s: %s", report.Reason, report.Why)
	}
	for _, note := range report.Notes {
		if strings.Contains(note, "without its AC") {
			t.Errorf("expected no bug filed for AC 5, got note %q", note)
		}
	}
}

func TestAGateLeftToTheCloseOutThatThenFailsIsRefusedForTheGate(t *testing.T) {
	s := aStoryWithEveryStepClosed(t, theRefusedSentence, false)

	report := s.closeOut(t, aLeftGate())

	if report.Landed || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a refusal for %s, got %s: %s", application.ReasonTestsFail, report.Reason, report.Why)
	}
}

func TestAGateSaidLeftWithNoRecordOfItIsRefusedAsBefore(t *testing.T) {
	for name, records := range map[string]map[string]string{
		"no record":               nil,
		"a cleared record":        {application.CheckLimitFileName(1): ""},
		"another attempt's limit": {application.CheckLimitFileName(2): aGateWaitNote},
	} {
		s := aStoryWithEveryStepClosed(t, theRefusedSentence, true)

		report := s.closeOut(t, records)

		if report.Landed || report.Reason != application.ReasonUnmetCriterion {
			t.Errorf("%s: expected a refusal for %s, got %s: %s", name, application.ReasonUnmetCriterion, report.Reason, report.Why)
		}
	}
}

// theStillRefused are lines the close-out refuses even with the gate left.
var theStillRefused = map[string]string{
	"the other half failed":         "AC 5 not met: the gate was not run and test:phone failed.",
	"the other half failed after ;": "AC 5 not met: the gate was not run; test:phone failed.",
	"the other half not run":        "AC 5 not met: the gate was not run and test:phone was not run.",
	"both not run":                  "AC 5 not met: neither the gate nor test:phone ran.",
	"another reason too":            "AC 5 not met: the gate was not run and the screenshot is still to be taken.",
	"the reason wraps a line":       "AC 5 not met: the gate did not run\nand the screenshot was not taken.",
	"the gate failed":               "AC 5 not met: the gate did not pass.",
	"a criterion not of the gate":   "AC 1 and AC 5 not met: the gate did not run.",
	"only another criterion":        "AC 1 not met: the gate did not run.",
	"no gate at all":                "AC 5 not met: batch 1082 was busy.",
}

func TestASentenceWithMoreThanTheGateNotRunIsStillRefused(t *testing.T) {
	for name, line := range theStillRefused {
		s := aStoryWithEveryStepClosed(t, line, true)

		report := s.closeOut(t, aLeftGate())

		if report.Landed || report.Reason != application.ReasonUnmetCriterion {
			t.Errorf("%s: expected a refusal for %s, got %s: %s", name, application.ReasonUnmetCriterion, report.Reason, report.Why)
		}
	}
}

// The other ways a Builder words a gate that was left to the close-out.
func TestOtherWordingsOfAGateLeftAreNotRefused(t *testing.T) {
	for _, line := range []string{
		"AC 5 not met: the gate did not run (above), so there is no gate result line; it is left to the close-out. npm run test:phone result line: \"25 passed (5.6m)\".",
		"AC 5 NOT RUN: gate left to the close-out.",
		"AC 5 not run: `mw check` reached its wait limit, which is not a failure of the check; mw next runs the gate.",
		"AC 5 not met yet: the gate was not run because the gate lock is held by another batch.",
	} {
		s := aStoryWithEveryStepClosed(t, line, true)

		report := s.closeOut(t, aLeftGate())

		if !report.Landed {
			t.Errorf("%q: expected the story landed, got %s: %s", line, report.Reason, report.Why)
		}
	}
}
