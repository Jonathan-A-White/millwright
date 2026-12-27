package application_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A scriptedChecks is the rig's tests as a host under load runs them: each run
// says what the next of its results is, and the last is said again.
type scriptedChecks struct {
	passes []bool
	// outputs, when set, is what each run prints, in place of "run N".
	outputs []string
	runs    int
}

func (s *scriptedChecks) Run(context.Context, string, string) (application.Checked, error) {
	pass := s.passes[min(s.runs, len(s.passes)-1)]
	out := fmt.Sprintf("run %d\n", s.runs+1)
	if len(s.outputs) > 0 {
		out = s.outputs[min(s.runs, len(s.outputs)-1)]
	}
	s.runs++
	return application.Checked{Command: "make test", Passed: pass, Output: out}, nil
}

// aSlot is a merge slot that is always free.
type aSlot struct{}

func (aSlot) Take(context.Context, string, string) (application.Holding, error) {
	return aHolding{}, nil
}

type aHolding struct{}

func (aHolding) Release(context.Context) error { return nil }
func (aHolding) HeldBy() string                { return "" }

// aLandingLanding is a landing that fast-forwards, so that only the rig's tests
// in the worktree are asked.
type aLandingLanding struct{ fakeRetryLanding }

func (*aLandingLanding) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{Commit: "0123456789abcdef", FastForward: true}, nil
}

func busy() application.LoadReading { return application.LoadReading{Load: 39, Cores: 20} }

// farOver is a host at more than twice its cores (mw-gq6.903): a failure here is
// the host's and is run again, and a wait that ends here runs nothing.
func farOver() application.LoadReading { return application.LoadReading{Load: 45, Cores: 20} }
func calm() application.LoadReading    { return application.LoadReading{Load: 3, Cores: 20} }

type gateRun struct {
	report  application.NextReport
	err     error
	vault   *fakeVault
	waits   int
	out     *strings.Builder
	mailbox *apptest.FakeMailbox
	tracker *apptest.FakeTracker
}

// aCloseOutWhoseTestsGo closes out a finished story whose tests give passes, on
// a host whose load reads as readings.
func aCloseOutWhoseTestsGo(t *testing.T, passes []bool, readings []application.LoadReading, bound time.Duration) (*gateRun, *scriptedChecks) {
	t.Helper()
	return aCloseOutWhoseTestsPrint(t, &scriptedChecks{passes: passes}, readings, bound)
}

// aCloseOutWhoseTestsPrint is aCloseOutWhoseTestsGo for tests that print what
// they are scripted to.
func aCloseOutWhoseTestsPrint(t *testing.T, checks *scriptedChecks, readings []application.LoadReading, bound time.Duration, seed ...func(*fakeVault)) (*gateRun, *scriptedChecks) {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	for _, put := range seed {
		put(vault)
	}
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	run := &gateRun{vault: vault, out: &strings.Builder{}, mailbox: apptest.NewFakeMailbox(), tracker: tracker}
	run.report, run.err = application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: checks, Slot: aSlot{}, Mailbox: run.mailbox,
		Load:      &apptest.FakeHostLoad{Readings: readings},
		LoadPoll:  30 * time.Second,
		LoadBound: bound,
		LoadWait:  func(context.Context, time.Duration) error { run.waits++; return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  run.out, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	return run, checks
}

func TestAGateThatFailsOnABusyHostRunsOnceMoreWhenItCalmsAndLandsWhenThatPasses(t *testing.T) {
	// Read before the gate: calm. The gate fails. Read after it: busy. Read
	// before the second run: calm.
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false, true}, []application.LoadReading{calm(), farOver(), calm()}, 15*time.Minute)

	if run.err != nil || !run.report.Landed {
		t.Fatalf("expected the story landed on the second run, got err %v and %+v", run.err, run.report)
	}
	if checks.runs != 2 {
		t.Fatalf("expected the gate run twice, got %d", checks.runs)
	}
	if len(run.vault.ledger) != 1 {
		t.Fatalf("expected one ledger line, got %q", run.vault.ledger)
	}
	for _, want := range []string{"ran twice", "first run failed", "load 45.0 of 20 cores", "second run passed"} {
		if !strings.Contains(run.vault.ledger[0], want) {
			t.Errorf("expected the ledger line to say %q, got %q", want, run.vault.ledger[0])
		}
	}
	if mail, _ := run.mailbox.Inbox(context.Background(), application.MayorMailbox); len(mail) != 1 || !strings.Contains(mail[0].Body, "second run passed") {
		t.Errorf("expected the mail to the Mayor to name both runs, got %+v", mail)
	}
}

func TestAGateThatFlakedAndPassedOnRetryNamesTheTestInTheMailAndTheLedger(t *testing.T) {
	first := "--- FAIL: TestSlowThing (0.31s)\n    slow_test.go:42: timed out\nFAIL\nFAIL\tgithub.com/x/y\t0.4s\n"
	checks := &scriptedChecks{passes: []bool{false, true}, outputs: []string{first, "ok\n"}}
	run, _ := aCloseOutWhoseTestsPrint(t, checks, []application.LoadReading{calm(), farOver(), calm()}, 15*time.Minute)

	if run.err != nil || !run.report.Landed {
		t.Fatalf("expected the story landed on the second run, got err %v and %+v", run.err, run.report)
	}
	const want = "Flaked: slow_test.go:TestSlowThing"
	mail, _ := run.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, want) {
		t.Errorf("expected the mail to the Mayor to say %q, got %+v", want, mail)
	}
	if len(run.vault.ledger) != 1 || !strings.Contains(run.vault.ledger[0], want) {
		t.Errorf("expected the ledger line to say %q, got %q", want, run.vault.ledger)
	}
}

func TestFlakedTestsAreNamedAsFileAndCaseForGoAndVitestOutput(t *testing.T) {
	goOut := "--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/sub (0.00s)\n        a_test.go:9: bad\n--- FAIL: TestB (0.10s)\nFAIL\n"
	vitest := " FAIL  src/x.test.ts > suite > case one\n FAIL  src/x.test.ts > case two 31ms\n"
	for _, c := range []struct{ name, output, want string }{
		{"go subtest, parent left out", goOut, "a_test.go:TestA/sub; TestB"},
		{"vitest", vitest, "src/x.test.ts:suite > case one; src/x.test.ts:case two"},
		{"nothing named", "boom\n", ""},
	} {
		if got := application.FlakedTests(c.output); got != c.want {
			t.Errorf("%s: expected %q, got %q", c.name, c.want, got)
		}
	}
}

func TestAGateThatFailsTwiceOnABusyHostRefuses(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false}, []application.LoadReading{calm(), farOver(), calm()}, 15*time.Minute)

	if run.err == nil || run.report.Landed || !run.report.Refused || run.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v and %+v", run.err, run.report)
	}
	if checks.runs != 2 {
		t.Fatalf("expected the gate run twice, got %d", checks.runs)
	}
	if !strings.Contains(run.report.Why, "the second run failed") {
		t.Errorf("expected the refusal to name both runs, got %q", run.report.Why)
	}
}

func TestAGateThatFailsOnACalmHostRefusesAtOnceAfterOneRun(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false, true}, []application.LoadReading{calm()}, 15*time.Minute)

	if run.err == nil || run.report.Landed || run.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v and %+v", run.err, run.report)
	}
	if checks.runs != 1 {
		t.Fatalf("expected one run of the gate on a calm host, got %d", checks.runs)
	}
	if strings.Contains(run.report.Why, "twice") {
		t.Errorf("expected no second run to be named, got %q", run.report.Why)
	}
}

func TestTheWaitBeforeTheGateGivesUpAfterItsBoundAndRunsTheGateAnyway(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{true}, []application.LoadReading{busy()}, 2*time.Minute)

	if run.err != nil || !run.report.Landed {
		t.Fatalf("expected the story landed, got err %v and %+v", run.err, run.report)
	}
	if run.waits != 4 {
		t.Errorf("expected four waits of 30s to make the 2m bound, got %d", run.waits)
	}
	if checks.runs != 1 {
		t.Errorf("expected the gate run once, anyway, got %d", checks.runs)
	}
	for _, said := range []string{run.out.String(), run.vault.ledger[0]} {
		if !strings.Contains(said, "ran anyway") {
			t.Errorf("expected the give-up to be said, got %q", said)
		}
	}
}

func TestTheWaitBeforeTheGateEndsAsSoonAsTheHostCalms(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{true}, []application.LoadReading{busy(), busy(), calm()}, 15*time.Minute)

	if run.err != nil || !run.report.Landed || run.waits != 2 || checks.runs != 1 {
		t.Fatalf("expected two waits and one run, landed; got %d waits, %d runs, err %v", run.waits, checks.runs, run.err)
	}
}

// colouredChecks is a rig whose tests print ANSI colour, as vitest does on a
// terminal, and fail.
type colouredChecks struct{}

func (colouredChecks) Run(context.Context, string, string) (application.Checked, error) {
	return application.Checked{Command: "npm test", Output: "\x1b[32m✓\x1b[39m one \x1b[2m(4)\x1b[22m\n\x1b[31m✗\x1b[39m two\x1b[33m 998\x1b[2mms\x1b[22m\x1b[39m\n"}, nil
}

func TestARefusedLandingReportsTheTestTailAsPlainText(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: colouredChecks{}, Slot: aSlot{}, Mailbox: mailbox,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err == nil || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v and %+v", err, report)
	}

	comments := tracker.Comments("mw-x.1")
	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	texts := append([]string{}, comments...)
	for _, m := range mail {
		texts = append(texts, m.Body)
	}
	if len(comments) == 0 || len(mail) == 0 {
		t.Fatalf("expected a comment and a mail, got %q and %+v", comments, mail)
	}
	for _, text := range texts {
		if strings.Contains(text, "\x1b") || strings.Contains(text, "[32m") || strings.Contains(text, "[2m") {
			t.Errorf("expected no colour codes in %q", text)
		}
		if !strings.Contains(text, "✓ one (4)") || !strings.Contains(text, "✗ two 998ms") {
			t.Errorf("expected the plain tail in %q", text)
		}
	}
}
