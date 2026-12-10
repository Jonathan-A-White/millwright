package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1928: batch 948 of lampas merged its two queued stories, was refused the
// gate because the host gave way (windows-tick), and mailed Held, though
// mw-gq6.1923 had made a batch the host gave way under mail none. The test of
// mw-gq6.1923 ran LandTheBatchIn and the mail apart; these run the whole landing
// as mw land does (BatchLand.Run), with the stories merged into the batch before
// the gate, one for each way the host can refuse it.

// aRunBatchRefusedAtTheGate is a two-story batch run whole whose gate is refused
// as given. It returns the report Run made, the Mayor's inbox and the tracker.
func aRunBatchRefusedAtTheGate(t *testing.T, refuse func(*aSetAsideBatch)) (application.BatchReport, []application.Message, aSetAsideBatch) {
	t.Helper()
	a := aBatchOf(t, 2)
	aQueuedInTheTracker(t, a)
	mailbox := apptest.NewFakeMailbox()
	a.land.Fix = false
	a.land.Next.Mailbox = mailbox
	a.land.Next.Worktrees = &fetchOnly{}
	a.land.Next.Slot = aSlot{}
	a.land.Next.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	a.land.Next.Out, a.land.Next.Err = io.Discard, io.Discard
	a.land.Records = &batchFilesKept{put: map[string]string{}}
	a.land.Metrics = &apptest.FakeBatchMetrics{}
	refuse(&a)

	report, _ := a.land.Run(context.Background(), "millwright")
	if len(report.Merged) != 2 {
		t.Fatalf("expected both stories merged into the batch before the gate, got %d; held %q", len(report.Merged), report.Held)
	}
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	return report, inbox, a
}

func expectNoHeldMail(t *testing.T, report application.BatchReport, inbox []application.Message, a aSetAsideBatch, held string) {
	t.Helper()
	if report.Landed || !strings.Contains(report.Held, held) {
		t.Fatalf("expected the batch held with %q, got landed %v, held %q", held, report.Landed, report.Held)
	}
	if len(inbox) != 0 || len(report.Mailed) != 0 {
		t.Errorf("expected no mail to the Mayor, got %d in the inbox, mailed %v, notes %q", len(inbox), report.Mailed, report.Notes)
	}
	if a.landing.pushed != 0 {
		t.Errorf("expected nothing pushed, got %d", a.landing.pushed)
	}
	for _, id := range []string{"mw-e.1", "mw-e.2"} {
		if got := a.tracker.State(id, application.RunState); got != application.RunQueued {
			t.Errorf("expected %s still queued, got run=%q", id, got)
		}
	}
}

// The gate was refused for the host giving way, before any test ran.
func TestARunBatchGivenWayBeforeItsGateMailsNoHeldAndLeavesTheStoriesQueued(t *testing.T) {
	report, inbox, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		a.land.Next.GiveWay = &givingWayGate{since: time.Date(2026, 12, 10, 20, 24, 12, 0, time.UTC)}
	})
	expectNoHeldMail(t, report, inbox, a, "so no part of the gate is started")
	if a.checks.runs != 0 {
		t.Errorf("expected no test run, got %d", a.checks.runs)
	}
}

// The gate was refused for the host still over its cores after the wait.
func TestARunBatchFoundTheHostStillBusyMailsNoHeldAndLeavesTheStoriesQueued(t *testing.T) {
	report, inbox, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		aHostAtLoad(a, halfOver())
	})
	expectNoHeldMail(t, report, inbox, a, "the batch waits for the next landing")
	if a.checks.runs != 0 {
		t.Errorf("expected no test run, got %d", a.checks.runs)
	}
}

// The gate was refused for the host far over its cores after the wait.
func TestARunBatchFoundTheHostFarOverItsCoresMailsNoHeldAndLeavesTheStoriesQueued(t *testing.T) {
	report, inbox, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		aHostAtLoad(a, farOver())
	})
	expectNoHeldMail(t, report, inbox, a, "was not run")
	if a.checks.runs != 0 {
		t.Errorf("expected no test run, got %d", a.checks.runs)
	}
}

func aHostAtLoad(a *aSetAsideBatch, reading application.LoadReading) {
	a.land.Next.Load = &apptest.FakeHostLoad{Readings: []application.LoadReading{reading}}
	a.land.Next.LoadWait = func(context.Context, time.Duration) error { return nil }
	a.land.Next.LoadBound, a.land.Next.LoadPoll = time.Minute, time.Minute
}

// givesWayAfter finds the host free for its first n looks and giving way after.
type givesWayAfter struct {
	n     int
	looks int
	since time.Time
}

func (g *givesWayAfter) Standing(context.Context, bool) (application.GiveWayStanding, bool, error) {
	g.looks++
	if g.looks <= g.n {
		return application.GiveWayStanding{}, false, nil
	}
	return application.GiveWayStanding{Since: g.since, By: "mw@laptop"}, true, nil
}

// A batch whose gate ran and was red, and whose fixer was not started because
// the host gave way then, is held for its red tests, which the Mayor is told of:
// its gate log is the batch's record, its line is kept, and the stories' fault is
// not ruled out. Only a batch that ran nothing is left unmailed (mw-gq6.1928).
func TestARunBatchWhoseRedGateFoundTheHostGivingWayBeforeItsFixerStillMailsHeld(t *testing.T) {
	report, inbox, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		a.land.Fix = true
		a.checks.passes = []bool{false}
		a.land.Next.GiveWay = &givesWayAfter{n: 1, since: time.Date(2026, 12, 10, 20, 24, 12, 0, time.UTC)}
	})
	if report.Landed || !strings.Contains(report.Held, "so its fixer") || !strings.Contains(report.Held, "was not started") {
		t.Fatalf("expected the batch held with its fixer not started, got landed %v, held %q", report.Landed, report.Held)
	}
	if a.checks.runs != 1 {
		t.Errorf("expected the gate run once, got %d", a.checks.runs)
	}
	if len(inbox) != 1 || !strings.HasPrefix(inbox[0].Subject, application.MailHeld+":") {
		t.Errorf("expected one Held mail for a batch whose gate was red, got %d: %+v", len(inbox), inbox)
	}
}

// A batch whose first gate part ran and passed, and whose next part was refused
// because the host gave way, ran its tests but judged no story: it is left queued
// and mails no Held, as one refused before the first part.
func TestARunBatchGivenWayBetweenItsTestsAndItsSpecsMailsNoHeld(t *testing.T) {
	report, inbox, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		a.land.Next.SpecChecks = aPassingSpecs{}
		a.land.Next.GiveWay = &givesWayAfter{n: 1, since: time.Date(2026, 12, 10, 20, 24, 12, 0, time.UTC)}
	})
	expectNoHeldMail(t, report, inbox, a, "so no part of the gate is started")
	if a.checks.runs != 1 {
		t.Errorf("expected the tests run once before the host gave way, got %d", a.checks.runs)
	}
}

type aPassingSpecs struct{}

func (aPassingSpecs) RunSpecs(context.Context, string, string, string) (application.SpecsChecked, error) {
	return application.SpecsChecked{Specs: []string{"a.spec.ts"}, Checked: application.Checked{Command: "specs", Passed: true}}, nil
}

// mw-gq6.1930: a batch whose first gate ran red, with one story left out for its
// failing tests, and whose made-again batch was then refused its gate by the host,
// ran its tests and judged a story: it is a held batch whose red the Mayor is told
// of, not one left queued in silence. These run the whole landing (BatchLand.Run)
// with two stories merged, the first gate red on mw-e.2's test, and the redo
// gate refused as given.

// aRunBatchRedThenRefused is a two-story batch run whole whose first gate is red on
// the failing test of mw-e.2's file, and whose redo gate is refused as given.
func aRunBatchRedThenRefused(t *testing.T, refuse func(*aSetAsideBatch)) (application.BatchReport, []application.Message, aSetAsideBatch, *apptest.FakeBatchMetrics) {
	t.Helper()
	a := aBatchOf(t, 2)
	aQueuedInTheTracker(t, a)
	rebuilding := &aRebuildingLanding{aBranchConflictLanding: aBranchConflictLanding{conflicts: map[string]bool{}}}
	rebuilding.AheadCount = 1
	mailbox := apptest.NewFakeMailbox()
	metrics := &apptest.FakeBatchMetrics{}
	a.checks.passes = []bool{false}
	a.checks.outputs = []string{redStoryGateOutput}
	a.land.Fix = false
	a.land.Next.Landing = rebuilding
	a.land.Next.Changes = redBranchFiles{
		"origin/mw/mw-e.1": {"pkg/a.go"},
		"origin/mw/mw-e.2": {"pkg/broken.go", "pkg/broken_test.go"},
	}
	a.land.Next.Mailbox = mailbox
	a.land.Next.Worktrees = &fetchOnly{}
	a.land.Next.Slot = aSlot{}
	a.land.Next.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	a.land.Next.Out, a.land.Next.Err = io.Discard, io.Discard
	a.land.Records = &batchFilesKept{put: map[string]string{}}
	a.land.Metrics = metrics
	refuse(&a)

	report, _ := a.land.Run(context.Background(), "millwright")
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	return report, inbox, a, metrics
}

func expectOneHeldMailOfTheLeftOutStory(t *testing.T, report application.BatchReport, inbox []application.Message, a aSetAsideBatch, metrics *apptest.FakeBatchMetrics, refused string) {
	t.Helper()
	if report.Landed || !strings.Contains(report.Held, refused) {
		t.Fatalf("expected the batch held with %q, got landed %v, held %q", refused, report.Landed, report.Held)
	}
	if a.checks.runs != 1 {
		t.Errorf("expected the first gate run once and the redo refused, got %d runs", a.checks.runs)
	}
	if len(inbox) != 1 || !strings.HasPrefix(inbox[0].Subject, application.MailHeld+":") {
		t.Fatalf("expected exactly one Held mail, got %d: %+v (notes %q)", len(inbox), inbox, report.Notes)
	}
	body := inbox[0].Body
	for _, want := range []string{"mw-e.2", "TestBroken", refused} {
		if !strings.Contains(body, want) {
			t.Errorf("expected the Held mail to name %q, got:\n%s", want, body)
		}
	}
	if got := a.tracker.State("mw-e.1", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.1 still queued, got run=%q", got)
	}
	if got := a.tracker.State("mw-e.2", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.2 still queued, got run=%q", got)
	}
	if len(metrics.All()) != 1 || !metrics.All()[0].Red {
		t.Errorf("expected one metrics line for the red gate, got %+v", metrics.All())
	}
}

func TestARunBatchWhoseRedGateLeftAStoryOutAndWhoseRedoFoundTheHostGivingWayMailsHeld(t *testing.T) {
	report, inbox, a, metrics := aRunBatchRedThenRefused(t, func(a *aSetAsideBatch) {
		a.land.Next.GiveWay = &givesWayAfter{n: 1, since: time.Date(2026, 12, 10, 20, 24, 12, 0, time.UTC)}
	})
	expectOneHeldMailOfTheLeftOutStory(t, report, inbox, a, metrics, "so no part of the gate is started")
}

func TestARunBatchWhoseRedGateLeftAStoryOutAndWhoseRedoFoundTheHostStillBusyMailsHeld(t *testing.T) {
	report, inbox, a, metrics := aRunBatchRedThenRefused(t, func(a *aSetAsideBatch) {
		a.land.Next.Load = &apptest.FakeHostLoad{Readings: []application.LoadReading{calm(), calm(), halfOver()}}
		a.land.Next.LoadWait = func(context.Context, time.Duration) error { return nil }
		a.land.Next.LoadBound, a.land.Next.LoadPoll = time.Minute, time.Minute
	})
	expectOneHeldMailOfTheLeftOutStory(t, report, inbox, a, metrics, "the batch waits for the next landing")
}
