package application_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// tenMinuteChecks is the rig's tests, which take ten minutes by the clock at and
// pass, or, with notRun, do not start, or, with err, come to that error.
type tenMinuteChecks struct {
	at     *time.Time
	notRun bool
	err    error
}

func (c tenMinuteChecks) Run(context.Context, string, string) (application.Checked, error) {
	*c.at = c.at.Add(10 * time.Minute)
	if c.err != nil {
		return application.Checked{}, c.err
	}
	return application.Checked{Command: "make test", Passed: !c.notRun, NotRun: c.notRun, Output: "ran\n"}, nil
}

// aGateOfTwoParts is a rig whose gate is two parts, each ten minutes by the clock
// at, the second of which does not start.
type aGateOfTwoParts struct{ at *time.Time }

func (aGateOfTwoParts) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "one", Command: "make one"}, {Name: "two", Command: "make two"}}
}

func (g aGateOfTwoParts) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	*g.at = g.at.Add(10 * time.Minute)
	missing := command == "make two"
	return application.Checked{Command: command, Passed: !missing, NotRun: missing, Output: "ran\n"}, nil
}

// resultOfACloseOut closes out a story whose target has moved by behind commits,
// with checks as the rig's tests, and returns the result file it left. A moved
// target is tested in the worktree and again on the merged result. parts, when
// true, makes the rig's gate aGateOfTwoParts in place of checks.
func resultOfACloseOut(t *testing.T, behind int, checks tenMinuteChecks, parts bool) string {
	t.Helper()
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	name := "mw-x.1/" + application.ResultFileNameForAttempt(1)
	vault.written[name] = `{"subtype":"success"}`
	lands := &aTestedOnceLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1, BehindCount: behind}}
	checks.at = &at
	n := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: apptest.NewFakeEpicRules(),
		Checks: checks, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Now:  func() time.Time { return at },
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}
	if parts {
		// Parts are run by turns under the gate lock, so one is given.
		n.GateParts, n.GateRecords, n.GateLock = aGateOfTwoParts{at: &at}, vault, &aGateLock{}
	}
	_, _ = n.Run(context.Background(), "mw-x.1")
	return vault.written[name]
}

// mw-svhwiaj.59: a landing that tests twice records two runs beside the sum of
// their seconds, so that one run can be told from the total.
func TestACloseOutThatTestsTwiceRecordsTwoRuns(t *testing.T) {
	for _, c := range []struct {
		name   string
		behind int
		checks tenMinuteChecks
		parts  bool
		want   []string
	}{
		{name: "tested before the merge and on the merged result", behind: 3, want: []string{`"gate_seconds":1200,`, `"gate_runs":2,`}},
		{name: "tested once", want: []string{`"gate_seconds":600,`, `"gate_runs":1,`}},
		{name: "tests that did not start", checks: tenMinuteChecks{notRun: true}, want: []string{`"gate_seconds":600,`, `"gate_runs":0,`}},
		{name: "a wait that ended", checks: tenMinuteChecks{err: errors.New("the slot is held")}, want: []string{`"gate_seconds":600,`, `"gate_runs":0,`}},
		{name: "a run cut off at its bound", checks: tenMinuteChecks{err: &application.RunCutError{Bound: time.Hour}}, want: []string{`"gate_runs":1,`}},
		{name: "a second part that did not start", parts: true, want: []string{`"gate_seconds":1200,`, `"gate_runs":1,`}},
	} {
		result := resultOfACloseOut(t, c.behind, c.checks, c.parts)
		for _, want := range c.want {
			if !strings.Contains(result, want) {
				t.Errorf("%s: expected the result to carry %s, got %s", c.name, want, result)
			}
		}
	}
}
