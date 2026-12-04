package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.1603: before its gate a landing gave its merge slot up for every wait of
// its own (for the gate lock, and again for a calm host) and took it back alone
// after each, so a check that came in a later wait was let in and waited for too,
// and checks arriving one wait after another went ahead of the landing's tests.
// The slot is given up for the gate's first wait only: once taken back alone, it
// is kept until the tests have run.

// startAnotherCheck is startCheck with checks and an output of its own, so that
// what it ran and said is told apart from the first check's.
func (l *aLandingAndACheckOfOneRig) startAnotherCheck(checks application.Checks, told *lockedBuffer) <-chan checkEnded {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.2", Title: "Two"})
	ended := make(chan checkEnded, 1)
	go func() {
		report, err := application.Check{
			Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
			Slot: l.slots, GateLock: l.gate, Records: &mapRecords{}, PartSlotWait: hangGuard, CallNow: newCallClock().Now,
			GateNoticeEvery: time.Hour, Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": l.rigDir},
			Out:  writerOf(told),
		}.Run(context.Background(), "mw-x.2")
		ended <- checkEnded{report: report, err: err}
	}()
	return ended
}

// queuedSlot counts the tickets in the rig's merge slot's queue.
func (l *aLandingAndACheckOfOneRig) queuedSlot() int {
	return ticketsInPlace(rig.SlotPath(l.rigDir) + rig.SlotQueueSuffix)
}

func TestACloseOutResumesTheSlotAheadOfNewChecks(t *testing.T) {
	l := newALandingAndACheckOfOneRig(t)
	defer l.holding.Release(context.Background())
	other, err := l.gate.Take(context.Background(), "mw-gq6.894", nil)
	if err != nil {
		t.Fatal(err)
	}

	yields := 0
	land := l.land()
	land.Next.SlotYield = func(ctx context.Context) func() {
		if !l.yielded {
			yields++
		}
		return l.yield(ctx)
	}
	land.Next.SlotShared = l.sharedByOthers
	land.Next.Load = &apptest.FakeHostLoad{Readings: []application.LoadReading{busy(), calm()}}
	laterChecks := &scriptedChecks{passes: []bool{true}}
	laterTold := &lockedBuffer{}
	var later <-chan checkEnded
	land.Next.LoadWait = func(context.Context, time.Duration) error {
		// A check of the rig comes while the landing waits for the host to calm,
		// after its first wait: it queues for the slot the landing holds alone, or,
		// the slot given up again, takes it shared and runs. The wait ends on
		// either, with a bound only a hang meets.
		later = l.startAnotherCheck(laterChecks, laterTold)
		for deadline := time.Now().Add(hangGuard); l.queuedSlot() < 1 && !strings.Contains(laterTold.String(), "passed") && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		return nil
	}

	gated := make(chan application.Checked, 1)
	go func() { gated <- land.GateTheBatch(context.Background(), l.rigDir, l.report()) }()
	// The landing waits for the gate lock another gate holds, its slot shared; a
	// check of the rig takes the slot shared and queues for the lock behind it.
	l.waitQueued(1)
	first := l.startCheck()
	l.waitQueued(2)
	if err := other.Holding.Release(context.Background()); err != nil {
		t.Fatal(err)
	}

	var gate application.Checked
	select {
	case gate = <-gated:
	case <-time.After(hangGuard):
		t.Fatalf("expected the landing's gate to end\nlanding said:\n%s\nfirst check said:\n%s\nlater check said:\n%s", l.said.String(), l.told.String(), laterTold.String())
	}
	if later == nil {
		t.Fatalf("expected the landing to wait for the host to calm\n%s", l.said.String())
	}
	if !gate.Passed {
		t.Errorf("expected the landing's gate to pass, got %+v\n%s", gate, l.said.String())
	}
	// The check let in during the first wait was waited for, and ran first.
	if !strings.Contains(l.told.String(), "passed") {
		t.Errorf("expected the check let in during the landing's first wait to have run before the landing's tests, it said:\n%s", l.told.String())
	}
	// The check that came in the later wait did not go ahead of the tests.
	if said := laterTold.String(); strings.Contains(said, "passed") {
		t.Errorf("expected the check that came during the wait for a calm host to wait for the landing's tests, it ran first:\n%s\nlanding said:\n%s", said, l.said.String())
	}
	if yields != 1 {
		t.Errorf("expected the slot to be given up for the landing's first wait only, it was given up %d times\n%s", yields, l.said.String())
	}

	// The landing is done with the slot: both checks end, and pass.
	if err := l.holding.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, ended := range map[string]<-chan checkEnded{"first": first, "later": later} {
		select {
		case got := <-ended:
			if got.err != nil {
				t.Errorf("expected the %s check to pass, got %v\n%s", name, got.err, got.report)
			}
		case <-time.After(hangGuard):
			t.Fatalf("expected the %s check to end", name)
		}
	}
}
