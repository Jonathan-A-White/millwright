package application_test

import (
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2194: a check whose gate parts have all passed waited 40 minutes for the
// rig's merge slot to run its changed specs, behind a batch landing that held it
// for hours, and then ran nothing.

const theBatch = "mw land on laptop, landing a batch of millwright"

// slotsTakenByChecks is the rig's real merge slot that counts how often a check
// queued for it: a check that ends without waiting never does.
type slotsTakenByChecks struct {
	*rig.Slots
	takes atomic.Int32
	// queued is closed when a check first queues for the slot.
	queued chan struct{}
	once   sync.Once
}

func (s *slotsTakenByChecks) TakeShared(ctx context.Context, rigDir, holder string) (application.Holding, error) {
	s.takes.Add(1)
	s.once.Do(func() { close(s.queued) })
	return s.Slots.TakeShared(ctx, rigDir, holder)
}

// aGateOfOnePart is a rig whose gate is named as parts, one here.
type aGateOfOnePart struct{}

func (aGateOfOnePart) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "all", Command: "make test"}}
}

func (aGateOfOnePart) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	return application.Checked{Command: command, Passed: true}, nil
}

// aCheckBehindTheSlot is mw check of a story whose every part passed at its tip,
// which starts its changed specs' process, as a Builder's call does, while the
// rig's merge slot is held.
type aCheckBehindTheSlot struct {
	w       *aWholeCheckBesideTheHostsGateLock
	slots   *slotsTakenByChecks
	specs   *heldSpecs
	records *logRecords
	starter *specsStarter
	held    application.Holding
	// usual is what mw status says the rig's gate usually takes here; wait is the
	// specs' process's limit (40 minutes on a host); ahead is how long after its
	// taking the slot is looked at.
	usual, wait, ahead time.Duration
}

func aCheckWhoseSpecsMeetAHeldSlot(t *testing.T, holder string) *aCheckBehindTheSlot {
	t.Helper()
	w := newWholeCheckBesideTheGateLock(t, nil)
	f := &aCheckBehindTheSlot{
		w:       w,
		slots:   &slotsTakenByChecks{Slots: w.slots, queued: make(chan struct{})},
		specs:   newHeldSpecs(true),
		records: &logRecords{dir: t.TempDir()},
		starter: &specsStarter{},
	}
	close(f.specs.release)
	held, err := w.slots.Take(context.Background(), w.rigDir, holder)
	if err != nil {
		t.Fatal(err)
	}
	f.held = held
	t.Cleanup(func() { _ = held.Release(context.Background()) })
	_, _ = f.records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1), "tip abc1234\npassed\n")
	return f
}

func (f *aCheckBehindTheSlot) check() (application.CheckReport, error) {
	landing := &movableTip{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, tip: "abc1234"}
	build := func(worker bool) application.Check {
		k := application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: landing, Checks: gatePasses{}, SpecChecks: f.specs,
			Parts: aGateOfOnePart{}, Records: f.records, Logs: f.records, Slot: f.slots, GateLock: f.w.gate,
			SpecsPoll: 5 * time.Millisecond, GateNoticeEvery: 10 * time.Millisecond,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": f.w.rigDir}, Out: io.Discard,
			GateExpected: func(context.Context, string) time.Duration { return f.usual },
		}
		if f.ahead > 0 {
			k.CallNow = func() time.Time { return time.Now().Add(f.ahead) }
		}
		if worker {
			// mw check <story> --specs-worker --wait 40m.
			k.SpecsWorker, k.PartSlotWait, k.HandBackAtOnce = true, f.wait, true
		} else {
			k.SpecsStarter = f.starter
			k.CallBudget, k.PartSlotWait, k.KeepPlace = application.CheckCallBudget, application.CheckPartSlotWait, application.CheckKeepPlace
		}
		return k
	}
	f.starter.run = func() { _, _ = build(true).Run(context.Background(), "mw-x.1") }
	return build(false).Run(context.Background(), "mw-x.1")
}

func (f *aCheckBehindTheSlot) limitRecord() string {
	text, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLimitFileName(1))
	return text
}

// endsAtOnce asserts that the check ran nothing and never queued for the slot, and
// left what one that reached its wait limit leaves.
func (f *aCheckBehindTheSlot) endsAtOnce(t *testing.T) {
	t.Helper()
	report, err := f.check()
	if err == nil || len(report.Refusals) != 1 {
		t.Fatalf("expected the check to refuse the specs it did not run, got %v\n%s", err, report)
	}
	if took := f.slots.takes.Load(); took != 0 {
		t.Errorf("expected the check not to wait for the slot, it queued for it %d time(s): %s", took, report.Refusals[0].Why)
	}
	why := report.Refusals[0].Why
	for _, want := range []string{
		"the rig's changed specs did not start", "the merge slot of millwright is still held by " + theBatch,
		"nothing was run", "do not run it again", "comment on the story naming " + theBatch + " and hand back at once",
	} {
		if !strings.Contains(why, want) {
			t.Errorf("expected the line to say %q, got %q", want, why)
		}
	}
	if strings.Contains(why, "was reached after") || strings.Contains(why, "\n") {
		t.Errorf("expected one line that does not say a wait was made, got %q", why)
	}
	record := f.limitRecord()
	for _, want := range []string{"gave-up ", "holder " + theBatch, "why the merge slot of millwright is still held by " + theBatch} {
		if !strings.Contains(record, want) {
			t.Errorf("expected the limit record to say %q, got %q", want, record)
		}
	}
	if ran := f.specs.ranCount(); ran != 0 {
		t.Errorf("expected no spec run, got %d", ran)
	}
}

// waitsToTheLimit asserts that the check queued for the slot and gave up at its
// limit, as before.
func (f *aCheckBehindTheSlot) waitsToTheLimit(t *testing.T) {
	t.Helper()
	report, err := f.check()
	if err == nil || len(report.Refusals) != 1 {
		t.Fatalf("expected the check to refuse the specs it did not run, got %v\n%s", err, report)
	}
	if took := f.slots.takes.Load(); took != 1 {
		t.Errorf("expected the check to wait for the slot once, it queued %d time(s)", took)
	}
	if why := report.Refusals[0].Why; !strings.Contains(why, "was reached after") {
		t.Errorf("expected the wait limit to be said reached, got %q", why)
	}
}

func TestChangedSpecsLongHolder(t *testing.T) {
	t.Run("a batch expected to hold the slot past the limit is not waited for", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		f.usual, f.wait = 2*time.Hour, 2*time.Second
		f.endsAtOnce(t)
	})
	t.Run("a batch that has run past its usual gate and a quarter is not waited for", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		f.usual, f.wait, f.ahead = 49*time.Minute, 2*time.Second, 3*time.Hour
		f.endsAtOnce(t)
	})
	t.Run("a batch expected to be done within the limit is waited for and the specs run", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		f.usual, f.wait = 10*time.Minute, 40*time.Minute
		go func() {
			<-f.slots.queued
			_ = f.held.Release(context.Background())
		}()
		report, err := f.check()
		if err != nil || !report.Passed() {
			t.Fatalf("expected the check to pass once the batch ended, got %v\n%s", err, report)
		}
		if ran := f.specs.ranCount(); ran != 1 {
			t.Errorf("expected the specs run once, got %d", ran)
		}
		if record := f.limitRecord(); record != "" {
			t.Errorf("expected no limit record, got %q", record)
		}
	})
	t.Run("a batch a little past its usual gate is waited for", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		f.usual, f.wait, f.ahead = 49*time.Minute, 100*time.Millisecond, 55*time.Minute
		f.waitsToTheLimit(t)
	})
	t.Run("a batch of a rig with no usual gate time is waited for up to the limit", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		f.usual, f.wait = 0, 100*time.Millisecond
		f.waitsToTheLimit(t)
	})
	t.Run("a holder that is no batch landing is waited for up to the limit", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, "mw next on laptop, closing out mw-x.9")
		f.usual, f.wait = 2*time.Hour, 100*time.Millisecond
		f.waitsToTheLimit(t)
	})

	t.Run("the rig's tests of a whole check are not waited for either", func(t *testing.T) {
		f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
		report, err := application.Check{
			Tracker: aStoryOnTheLaptop(), Landing: &fakeRetryLanding{AheadCount: 1}, Checks: gatePasses{},
			Records: f.records, Slot: f.slots, GateLock: f.w.gate, PartSlotWait: 2 * time.Second, HandBackAtOnce: true,
			Host: "laptop", Remote: "origin", Rigs: map[string]string{"millwright": f.w.rigDir},
			GateExpected: func(context.Context, string) time.Duration { return 2 * time.Hour },
		}.Run(context.Background(), "mw-x.1")
		if err == nil || len(report.Refusals) != 1 {
			t.Fatalf("expected the check to refuse the tests it did not run, got %v\n%s", err, report)
		}
		why := report.Refusals[0].Why
		if f.slots.takes.Load() != 0 || !strings.Contains(why, "the rig's tests did not start") || !strings.Contains(why, theBatch) {
			t.Errorf("expected the tests not waited for, queued %d time(s): %q", f.slots.takes.Load(), why)
		}
		if f.limitRecord() == "" {
			t.Errorf("expected the limit record")
		}
	})

	// The story a check ended this way does not land without its changed specs
	// having run: the close-out runs them, and a failing run stops it.
	for name, passed := range map[string]bool{"the close-out runs the specs and lands": true, "the close-out runs the specs and does not land when they fail": false} {
		t.Run(name, func(t *testing.T) {
			f := aCheckWhoseSpecsMeetAHeldSlot(t, theBatch)
			f.usual, f.wait = 2*time.Hour, 2*time.Second
			f.endsAtOnce(t)
			if log, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1)); application.CheckedTip(log) != "" {
				t.Fatalf("expected the check's log not to be trusted as a pass, got %q", log)
			}
			if err := f.held.Release(context.Background()); err != nil {
				t.Fatal(err)
			}

			result := passedSpecs()
			if !passed {
				result = failedSpecs("TestA")
			}
			host := &aSpecsHost{results: []application.SpecsChecked{result}, loads: func(int, int) application.LoadReading { return specsCalm }}
			vault := newFakeVault()
			vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
			landing := &pushesCounted{aMainLanding: &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}}
			report, err := application.Next{
				Tracker: aStoryOnTheLaptop(), Vault: vault, Worktrees: landing, Landing: landing,
				Checks: gatePasses{}, SpecChecks: host, Slot: f.slots, Mailbox: apptest.NewFakeMailbox(),
				GateParts: aGateOfOnePart{}, GateRecords: f.records,
				Seat: "builder", Host: "laptop",
				Rigs: map[string]string{"millwright": f.w.rigDir},
				Out:  io.Discard, Err: io.Discard,
			}.Run(context.Background(), "mw-x.1")
			if host.runs == 0 {
				t.Fatalf("expected the close-out to run the changed specs, it did not (%q, %v)", report.Reason, err)
			}
			if passed {
				if landing.pushes.Load() == 0 {
					t.Errorf("expected the story to land, got %q (%v)", report.Reason, err)
				}
				return
			}
			if report.Reason != application.ReasonTestsFail {
				t.Errorf("expected the close-out to refuse the failing specs, got %q (%v)", report.Reason, err)
			}
			if pushed := landing.pushes.Load(); pushed != 0 {
				t.Errorf("expected nothing pushed, got %d push(es)", pushed)
			}
		})
	}
}

// pushesCounted is a landing that counts what it pushes.
type pushesCounted struct {
	*aMainLanding
	pushes atomic.Int32
}

func (p *pushesCounted) Push(context.Context, string, string, string) error {
	p.pushes.Add(1)
	return nil
}
