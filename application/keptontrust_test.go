package application_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-svhwiaj.61: where no whole pass of mw check stands and the target has moved,
// a kept record of the tests passed at the branch's tip saves the worktree's run;
// the changed specs, which did not pass in that check, run on the merged result.

// Command is the line the rig's tests are run by, as infrastructure/rig names it.
func (*checksByDir) Command(string) string { return "make test" }

const failedCheckLog = "  tip     " + onceTip + "\n  failed  1 check(s): mw next would not land it\n"

// keptPassRecord is the record mw check keeps of the tests passed at tip.
func keptPassRecord(tip, command string) string { return "tip " + tip + "\n" + command + "\n" }

func keptTrustSaid() string {
	return "the rig's tests passed in mw check at " + onceTip[:12] + "; its changed specs did not finish there and ran on the merged result"
}

// newKeptOnly is a close-out with no whole pass of mw check and record kept.
func newKeptOnly(behind int, log, record string) *aTestedOnce {
	o := newTestedOnce(behind, log)
	o.run[application.CheckTestsKeptFileName(1)] = record
	return o
}

func TestAKeptPassOfTheTestsAtTheTipOfAMovedTargetIsTestedOnceOnTheMergedResult(t *testing.T) {
	for name, branch := range map[string]string{"main": "main", "epic branch": "epic/mw-x"} {
		t.Run(name, func(t *testing.T) {
			o := newKeptOnly(3, failedCheckLog, keptPassRecord(onceTip, "make test"))
			o.branch = branch
			report, err := o.closeOut(t)

			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got err %v and %+v", err, report)
			}
			o.wantRuns(t, onceLanding)
			if !slices.Equal(o.specs.dirs, []string{onceLanding}) {
				t.Errorf("expected the changed specs run on the merged result alone, got %q", o.specs.dirs)
			}
			o.wantLedger(t, keptTrustSaid()+"; the merged result was tested by mw next", "mw next re-ran the rig's tests")
			if !strings.Contains(report.TestedParts, keptTrustSaid()) {
				t.Errorf("expected the report to say %q, got %q", keptTrustSaid(), report.TestedParts)
			}
		})
	}
}

func TestRedChangedSpecsOnTheMergedResultAfterAKeptPassRefuseTheLanding(t *testing.T) {
	o := newKeptOnly(3, failedCheckLog, keptPassRecord(onceTip, "make test"))
	o.specs.results = []application.SpecsChecked{failedSpecs("TestSpec")}
	report, err := o.closeOut(t)

	if err == nil || report.Landed || report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected a merged-tests-fail refusal, got err %v and %+v", err, report)
	}
	o.wantRuns(t, onceLanding)
	if !slices.Equal(o.specs.dirs, []string{onceLanding}) {
		t.Errorf("expected the changed specs run on the merged result alone, got %q", o.specs.dirs)
	}
	if o.landing.pushes != 0 {
		t.Errorf("expected nothing pushed, got %d push(es)", o.landing.pushes)
	}
}

func TestAKeptPassThatIsNotOfThisTipCommandOrGateRunsTheTestsAsBefore(t *testing.T) {
	good := keptPassRecord(onceTip, "make test")
	both := []string{onceWorktree(), onceLanding}
	for name, c := range map[string]struct {
		behind int
		log    string
		record string
		want   []string
	}{
		"another commit":              {3, failedCheckLog, keptPassRecord(onceEarlier, "make test"), both},
		"another command":             {3, failedCheckLog, keptPassRecord(onceTip, "make quick"), both},
		"no command":                  {3, failedCheckLog, keptPassRecord(onceTip, ""), both},
		"a check of the data scope":   {3, "  data scope  1 changed file(s)\n" + failedCheckLog, good, both},
		"a check of the reached part": {3, "  reached  1 changed file(s)\n" + failedCheckLog, good, both},
		"unreadable":                  {3, failedCheckLog, "garbage", both},
		"main has not moved":          {0, failedCheckLog, good, []string{onceWorktree()}},
	} {
		t.Run(name, func(t *testing.T) {
			o := newKeptOnly(c.behind, c.log, c.record)
			report, err := o.closeOut(t)

			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got err %v and %+v", err, report)
			}
			o.wantRuns(t, c.want...)
			o.wantLedger(t, "mw next re-ran the rig's tests: pass", "passed in mw check")
		})
	}
}

// A story gated by one part now would not be run the rig's whole command, so the
// record of it is not what the close-out would run.
func TestAKeptPassIsNotTrustedForAStoryGatedByOnePart(t *testing.T) {
	for name, reached := range map[string]bool{"data scope": false, "reached": true} {
		t.Run(name, func(t *testing.T) {
			o := newKeptOnly(3, failedCheckLog, keptPassRecord(onceTip, "make test"))
			o.gate = aOnePartRig{reached}
			report, err := o.closeOut(t)

			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got err %v and %+v", err, report)
			}
			o.wantLedger(t, "mw next re-ran the rig's tests: pass", "passed in mw check")
		})
	}
}
