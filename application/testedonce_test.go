package application_test

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-svhwiaj.53: on a rig that lands each story, a whole pass of mw check at the
// branch's tip is trusted where the target has moved, since the merged result is
// then tested whole before the push.

const (
	onceTip     = "abc1234abc1234abc1234abc1234abc1234abc12"
	onceEarlier = "def5678def5678def5678def5678def5678def56"
	onceLanding = "/rigs/millwright/.landing-1"
)

// aTestedOnceLanding is a landing of a branch at onceTip: a merge commit where the
// target has moved, a fast-forward where it has not. It counts its pushes.
type aTestedOnceLanding struct {
	*fakeRetryLanding
	pushes int
}

func (l *aTestedOnceLanding) RefHead(ctx context.Context, dir, ref string) (string, error) {
	if ref == application.StoryBranch("mw-x.1") || ref == "HEAD" {
		return onceTip, nil
	}
	return l.fakeRetryLanding.RefHead(ctx, dir, ref)
}

func (*aTestedOnceLanding) OpenLanding(context.Context, string, string) (string, error) {
	return onceLanding, nil
}

func (l *aTestedOnceLanding) merged() (application.Landed, error) {
	return application.Landed{Commit: "0123456789abcdef", Before: "fedcba9876543210", FastForward: l.BehindCount == 0}, nil
}

func (l *aTestedOnceLanding) Merge(context.Context, string, string) (application.Landed, error) {
	return l.merged()
}

func (l *aTestedOnceLanding) MergeRuled(context.Context, string, string, domain.MergeRules) (application.Landed, error) {
	return l.merged()
}

func (l *aTestedOnceLanding) Push(context.Context, string, string, string) error {
	l.pushes++
	return nil
}

// checksByDir is the rig's tests, which remember where they ran and fail in the
// landing worktree when told to.
type checksByDir struct {
	dirs        []string
	mergedFails bool
}

func (c *checksByDir) Run(_ context.Context, _, dir string) (application.Checked, error) {
	c.dirs = append(c.dirs, dir)
	return application.Checked{Command: "make test", Passed: dir != onceLanding || !c.mergedFails, Output: "ran\n"}, nil
}

// aOnePartRig names no parts of the rig's own gate, and gates the story by one part
// in its place: its data scope, or the tests its change reaches.
type aOnePartRig struct{ reached bool }

func (aOnePartRig) Parts(string) []application.GatePart { return nil }
func (aOnePartRig) RunLine(context.Context, string, string, string) (application.Checked, error) {
	return application.Checked{Passed: true}, nil
}
func (r aOnePartRig) DataScope(string) (application.DataScope, bool) {
	return application.DataScope{Paths: []string{"data/**"}, Command: "check-data"}, !r.reached
}
func (r aOnePartRig) BuilderGateReached(string) bool { return r.reached }
func (aOnePartRig) ReachedLine(context.Context, string, string, string) (application.ReachedLine, error) {
	return application.ReachedLine{Line: "reached {files}", Command: "reached data/a.tsv", Files: 1}, nil
}

// aTestedOnce is one close-out of a story whose attempt left the given files in
// its run.
type aTestedOnce struct {
	behind int
	batch  bool
	branch string // the story's target, main when empty
	gate   application.GateParts
	run    map[string]string

	checks  *checksByDir
	specs   *aSpecsHost
	landing *aTestedOnceLanding
	vault   *fakeVault
}

func newTestedOnce(behind int, checkLog string) *aTestedOnce {
	return &aTestedOnce{
		behind: behind, run: map[string]string{application.CheckLogFileName(1): checkLog},
		checks: &checksByDir{},
		specs: &aSpecsHost{results: []application.SpecsChecked{passedSpecs()},
			loads: func(int, int) application.LoadReading { return specsCalm }},
	}
}

func (o *aTestedOnce) closeOut(t *testing.T) (application.NextReport, error) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: cmp.Or(o.branch, "main"), Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	o.vault = newFakeVault()
	o.vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	for name, text := range o.run {
		o.vault.written["mw-x.1/"+name] = text
	}
	rules := apptest.NewFakeEpicRules()
	if o.batch {
		rules.Require("millwright", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingBatch}})
	}
	o.landing = &aTestedOnceLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1, BehindCount: o.behind}}
	n := application.Next{
		Tracker: tracker, Vault: o.vault, Worktrees: o.landing, Landing: o.landing, Rules: rules,
		Checks: o.checks, SpecChecks: o.specs, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}
	if o.gate != nil {
		n.GateParts, n.GateRecords, n.Changes = o.gate, o.vault, dataFilesChanged{"data/a.tsv"}
	}
	return n.Run(context.Background(), "mw-x.1")
}

// wantRuns is where the rig's tests ran, in order.
func (o *aTestedOnce) wantRuns(t *testing.T, dirs ...string) {
	t.Helper()
	if !slices.Equal(o.checks.dirs, dirs) {
		t.Errorf("expected the rig's tests run in %q, got %q", dirs, o.checks.dirs)
	}
}

func (o *aTestedOnce) wantLedger(t *testing.T, has string, hasNot ...string) {
	t.Helper()
	line := strings.Join(o.vault.ledger, "\n")
	if !strings.Contains(line, has) {
		t.Errorf("expected the ledger to say %q, got:\n%s", has, line)
	}
	for _, not := range hasNot {
		if strings.Contains(line, not) {
			t.Errorf("expected the ledger not to say %q, got:\n%s", not, line)
		}
	}
}

func onceWorktree() string { return application.WorktreeDir("/rigs/millwright", "mw-x.1") }

func passedCheckAt(tip string) string {
	return "  tip     " + tip + "\n  passed  1 commit(s) on mw/mw-x.1, none signed, every formula step closed, the rig's tests pass: mw next would land it\n          (mw next also needs the session to finish)\n"
}

func TestAWholePassAtTheTipOfAMovedTargetIsTestedOnceOnTheMergedResult(t *testing.T) {
	o := newTestedOnce(3, passedCheckAt(onceTip))
	report, err := o.closeOut(t)

	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed, got err %v and %+v", err, report)
	}
	o.wantRuns(t, onceLanding)
	if !slices.Equal(o.specs.dirs, []string{onceLanding}) {
		t.Errorf("expected the changed specs run on the merged result alone, got %q", o.specs.dirs)
	}
	o.wantLedger(t, "tested by mw check at "+onceTip[:12]+": pass; the merged result was tested by mw next", "mw next re-ran the rig's tests")
}

func TestARedMergedResultAfterATrustedPassIsRefusedAndNothingIsPushed(t *testing.T) {
	o := newTestedOnce(3, passedCheckAt(onceTip))
	o.checks.mergedFails = true
	report, err := o.closeOut(t)

	if err == nil || report.Landed || report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected a merged-tests-fail refusal, got err %v and %+v", err, report)
	}
	o.wantRuns(t, onceLanding)
	if o.landing.pushes != 0 {
		t.Errorf("expected nothing pushed, got %d push(es)", o.landing.pushes)
	}
}

func TestAWholePassIsNotTrustedWhereNoOtherRunWouldFollowOrAtAnEarlierCommit(t *testing.T) {
	for name, c := range map[string]struct {
		behind int
		log    string
		want   []string
	}{
		"main has not moved":           {0, passedCheckAt(onceTip), []string{onceWorktree()}},
		"the pass is of an old commit": {3, passedCheckAt(onceEarlier), []string{onceWorktree(), onceLanding}},
		"the check failed":             {3, "  tip     " + onceTip + "\n  failed  1 check(s): mw next would not land it\n", []string{onceWorktree(), onceLanding}},
	} {
		t.Run(name, func(t *testing.T) {
			o := newTestedOnce(c.behind, c.log)
			report, err := o.closeOut(t)
			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got err %v and %+v", err, report)
			}
			o.wantRuns(t, c.want...)
			o.wantLedger(t, "mw next re-ran the rig's tests: pass", "tested by mw check")
		})
	}
}

// The one part is trusted by its own record at the tip, as before: a log that says
// the check was of that part is not a whole pass, moved target or not.
func TestAPassOfTheDataScopeOrTheReachedPartAloneIsTrustedAsBefore(t *testing.T) {
	for name, c := range map[string]struct {
		reached      bool
		line, record string
		said         string
	}{
		"data scope": {false, "  data scope  1 changed file(s), every one inside the paths\n", "tip " + onceTip + "\npassed\n", "tested by mw check, data scope at "},
		"reached":    {true, "  reached  1 changed file(s)\n", "tip " + onceTip + " reached\npassed\n", "tested by mw check, reached at "},
	} {
		for _, behind := range []int{0, 3} {
			var merged []string
			if behind > 0 {
				merged = []string{onceLanding}
			}
			t.Run(name, func(t *testing.T) {
				o := newTestedOnce(behind, c.line+passedCheckAt(onceTip))
				o.gate = aOnePartRig{c.reached}
				o.run[application.CheckPartFileName(1, 1)] = c.record
				report, err := o.closeOut(t)
				if err != nil || !report.Landed {
					t.Fatalf("expected the story landed, got err %v and %+v", err, report)
				}
				o.wantRuns(t, merged...)
				if want := append([]string{onceWorktree()}, merged...); !slices.Equal(o.specs.dirs, want) {
					t.Errorf("expected the changed specs run in %q, got %q", want, o.specs.dirs)
				}
				o.wantLedger(t, c.said+onceTip[:12]+": pass (1 changed file(s))", "tested by mw check at ")
			})
			t.Run(name+" with no record at the tip", func(t *testing.T) {
				o := newTestedOnce(behind, c.line+passedCheckAt(onceTip))
				o.gate = aOnePartRig{c.reached}
				report, err := o.closeOut(t)
				if err != nil || !report.Landed {
					t.Fatalf("expected the story landed, got err %v and %+v", err, report)
				}
				o.wantRuns(t, append([]string{onceWorktree()}, merged...)...)
				o.wantLedger(t, "mw next re-ran the rig's tests: pass", "tested by mw check")
			})
		}
	}
}

func TestABatchRigTrustsAWholePassAtTheTipWhetherOrNotTheTargetMoved(t *testing.T) {
	for _, behind := range []int{0, 3} {
		o := newTestedOnce(behind, passedCheckAt(onceTip))
		o.batch = true
		report, err := o.closeOut(t)
		if err != nil || !report.Queued || report.Trusted != onceTip {
			t.Fatalf("behind %d: expected the story queued on the check at its tip, got err %v and %+v", behind, err, report)
		}
		o.wantRuns(t)
		if o.landing.pushes != 1 {
			t.Errorf("behind %d: expected the branch alone pushed, got %d push(es)", behind, o.landing.pushes)
		}
		o.wantLedger(t, "queued for batch landing")
	}
}
