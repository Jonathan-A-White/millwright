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
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
)

// mw-gq6.2136: lampas batch 1078 went red on one test while the 1-minute load
// read 31.8 of 20 cores, and its fixer was given up at the first look: the batch
// was then landed again in halves, a whole gate more for a fault a fixer mends
// in ten minutes. A batch waits for room for its fixer instead, asking every
// minute, for at most batch_fixer_room_wait_minutes. Every clock here is
// injected: LoadWait moves it, and nothing sleeps.

func busyOfRoom() application.LoadReading { return application.LoadReading{Load: 31.8, Cores: 20} }

// aRoomWait is a batch whose fixer may be started on a host read as load says,
// with a merge slot that records what was done with it and a clock of its own.
type aRoomWait struct {
	land   application.BatchLand
	load   *apptest.FakeHostLoad
	runner *aSlotWatchingRunner
	slot   *aRecordedSlot
	report *application.BatchReport
	out    *strings.Builder
	waits  *[]time.Duration
	// onWait runs at each wait, after the clock has moved.
	onWait func(waited int)
}

// aRecordedSlot is the merge slot: whether it is shared, and every change.
type aRecordedSlot struct {
	shared    bool
	events    []string
	resumeErr error
}

func (s *aRecordedSlot) Release(context.Context) error { return nil }
func (s *aRecordedSlot) HeldBy() string                { return "mw land on laptop, landing a batch of millwright" }
func (s *aRecordedSlot) state() string {
	if s.shared {
		return "shared"
	}
	return "alone"
}
func (s *aRecordedSlot) did(what string) { s.events = append(s.events, what+" "+s.state()) }
func (s *aRecordedSlot) Yield(context.Context) error {
	s.shared = true
	s.events = append(s.events, "yield")
	return nil
}
func (s *aRecordedSlot) Resume(context.Context) error {
	s.events = append(s.events, "resume")
	if s.resumeErr != nil {
		return s.resumeErr
	}
	s.shared = false
	return nil
}

// aSlotWatchingRunner is a fixer that has ended, noting how the slot stood when
// it was started and waited for.
type aSlotWatchingRunner struct {
	*apptest.FakeRunner
	slot    *aRecordedSlot
	started int
}

func (r *aSlotWatchingRunner) Start(ctx context.Context, spec application.SessionSpec) error {
	r.started++
	r.slot.did("start")
	return r.FakeRunner.Start(ctx, spec)
}

func (r *aSlotWatchingRunner) Wait(_ context.Context, name string) (application.SessionStatus, error) {
	r.slot.did("wait for the fixer")
	return application.SessionStatus{Name: name, State: application.StateExited}, nil
}

// aSlotWatchingLanding notes how the slot stood when the fixer's work was read.
type aSlotWatchingLanding struct {
	*fakeRetryLanding
	slot *aRecordedSlot
}

func (l aSlotWatchingLanding) Uncommitted(ctx context.Context, dir string) ([]string, error) {
	l.slot.did("read the fixer's work")
	return l.fakeRetryLanding.Uncommitted(ctx, dir)
}

func aBatchWaitingForRoom(t *testing.T, limit time.Duration, readings ...application.LoadReading) *aRoomWait {
	t.Helper()
	slot := &aRecordedSlot{}
	runner := &aSlotWatchingRunner{FakeRunner: apptest.NewFakeRunner(), slot: slot}
	vault := newFakeVault()
	vault.written[application.BatchFixerName("millwright", 1078)+"/"+application.ResultFileName] = `{"subtype":"success"}`
	w := &aRoomWait{
		load: &apptest.FakeHostLoad{Readings: readings}, runner: runner, slot: slot,
		report: &application.BatchReport{Rig: "millwright", Target: "main", Number: 1078, Base: "base0123", Tested: true},
		out:    &strings.Builder{}, waits: new([]time.Duration),
	}
	clock := time.Date(2026, 12, 23, 11, 30, 0, 0, time.UTC)
	w.land = application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: vault, Runner: runner,
		Landing: aSlotWatchingLanding{fakeRetryLanding: &fakeRetryLanding{}, slot: slot},
		Boot:    application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"},
		Load:    w.load, Room: application.RoomLimits{FixerRoomWait: limit},
		Now: func() time.Time { return clock },
		LoadWait: func(_ context.Context, d time.Duration) error {
			*w.waits = append(*w.waits, d)
			clock = clock.Add(d)
			slot.did("wait for room")
			if w.onWait != nil {
				w.onWait(len(*w.waits))
			}
			return nil
		},
		Host: "laptop", Seat: "builder", Out: w.out, Err: io.Discard,
	}, Fix: true}.HoldingTheSlot(slot)
	return w
}

func (w *aRoomWait) fix() {
	w.land.FixTheBatch(context.Background(), "/rigs/millwright/.landing-1078", w.report)
}

func (w *aRoomWait) expectNoFixer(t *testing.T, held ...string) {
	t.Helper()
	if w.runner.started != 0 || w.report.Fixer.Started {
		t.Errorf("expected no fixer started, got %d", w.runner.started)
	}
	for _, want := range held {
		if !strings.Contains(w.report.Held, want) {
			t.Errorf("expected the Held line to say %q, got %q", want, w.report.Held)
		}
	}
	if w.slot.shared {
		t.Errorf("expected the merge slot held alone again, events %v", w.slot.events)
	}
}

func TestBatchFixerWaitsForRoom(t *testing.T) {
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom(), busyOfRoom(), calm())
	w.fix()

	if w.runner.started != 1 || !w.report.Fixer.Started {
		t.Fatalf("expected the fixer started once, got %d (held %q)", w.runner.started, w.report.Held)
	}
	if w.report.Held != "" || w.report.Fixer.Trouble != "" {
		t.Errorf("expected the batch not held, got held %q, trouble %q", w.report.Held, w.report.Fixer.Trouble)
	}
	if w.load.Reads != 3 {
		t.Errorf("expected three looks at the room, got %d", w.load.Reads)
	}
	if got := *w.waits; len(got) != 2 || got[0] != time.Minute || got[1] != time.Minute {
		t.Errorf("expected two waits of a minute, got %v", got)
	}
	said := w.out.String()
	for _, want := range []string{"load 31.8 of 20 cores", "waiting up to 20 minutes", "room for the fixer after 2 minutes"} {
		if got := strings.Count(said, want); got != 1 {
			t.Errorf("expected one line saying %q, got %d in:\n%s", want, got, said)
		}
	}
}

// The merge slot is shared for the wait as for the fixer's run, and held alone
// again before the fixer's work is read.
func TestBatchFixerRoomWaitSharesTheMergeSlot(t *testing.T) {
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom(), calm())
	w.fix()

	want := []string{"yield", "wait for room shared", "start shared", "wait for the fixer shared", "resume", "read the fixer's work alone"}
	if got := strings.Join(w.slot.events, " | "); got != strings.Join(want, " | ") {
		t.Errorf("expected %v, got %v (held %q)", want, w.slot.events, w.report.Held)
	}
}

func TestBatchFixerRoomWaitWithALostSlotHoldsTheBatch(t *testing.T) {
	lost := "the merge slot could not be taken alone again after a wait: the slot is gone"
	t.Run("after the fixer", func(t *testing.T) {
		w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom(), calm())
		w.slot.resumeErr = errors.New("the slot is gone")
		w.fix()
		if !strings.Contains(w.report.Held, "ended, but "+lost) {
			t.Errorf("expected the batch held for its lost slot, got %q", w.report.Held)
		}
		for _, e := range w.slot.events {
			if strings.HasPrefix(e, "read the fixer's work") {
				t.Errorf("expected the fixer's work not read, events %v", w.slot.events)
			}
		}
	})
	t.Run("after no room", func(t *testing.T) {
		w := aBatchWaitingForRoom(t, 2*time.Minute, busyOfRoom())
		w.slot.resumeErr = errors.New("the slot is gone")
		w.fix()
		if !strings.Contains(w.report.Held, "after waiting 2 minutes") || !strings.Contains(w.report.Held, lost) {
			t.Errorf("expected the hold to say both the wait and the lost slot, got %q", w.report.Held)
		}
	})
}

func TestBatchFixerRoomWaitEndsAtItsLimit(t *testing.T) {
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom())
	w.fix()

	w.expectNoFixer(t, "the host has no room (load 31.8 of 20 cores)", "after waiting 20 minutes", "was not started; the stories stay queued")
	if w.load.Reads != 21 || len(*w.waits) != 20 {
		t.Errorf("expected a look every minute for 20, got %d looks and %d waits", w.load.Reads, len(*w.waits))
	}
	if !strings.Contains(w.out.String(), "no room after 20 minutes") {
		t.Errorf("expected a line when the wait ends, got:\n%s", w.out.String())
	}
}

// A fixer that could not be started after a wait leaves the slot held alone.
func TestBatchFixerRoomWaitThenAStartThatFailsTakesTheSlotBack(t *testing.T) {
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom(), calm())
	w.runner.StartErr = errors.New("no tmux here")
	w.fix()
	if w.slot.shared || !strings.Contains(w.report.Held, "could not be started: no tmux here") {
		t.Errorf("expected the batch held with the slot alone, got held %q, events %v", w.report.Held, w.slot.events)
	}
}

// The whole landing: a red batch with no room for its fixer for the whole limit
// is held with its stories queued.
func TestARunBatchThatWaitedInVainForRoomKeepsItsStoriesQueued(t *testing.T) {
	runner := apptest.NewFakeRunner()
	report, _, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
		a.land.Fix = true
		a.checks.passes = []bool{false}
		a.land.Next.Runner = runner
		clock := time.Date(2026, 12, 23, 11, 30, 0, 0, time.UTC)
		a.land.Next.Now = func() time.Time { return clock }
		a.land.Next.LoadWait = func(_ context.Context, d time.Duration) error { clock = clock.Add(d); return nil }
		a.land.Next.Load = busyOnceTested{a.checks}
		a.land.Next.Room = application.RoomLimits{FixerRoomWait: 20 * time.Minute}
	})
	for _, id := range []string{"mw-e.1", "mw-e.2"} {
		if got := a.tracker.State(id, application.RunState); got != application.RunQueued {
			t.Errorf("expected %s still queued, got run=%q", id, got)
		}
	}
	if names := runner.Names(); len(names) != 0 {
		t.Errorf("expected no fixer started, got %v", names)
	}
	for _, want := range []string{"load 31.8 of 20 cores", "after waiting 20 minutes"} {
		if !strings.Contains(report.Held, want) {
			t.Errorf("expected the Held line to say %q, got %q", want, report.Held)
		}
	}
}

// busyOnceTested is a host calm until the rig's tests have run, and busy after.
type busyOnceTested struct{ checks *scriptedChecks }

func (b busyOnceTested) Load(context.Context) (application.LoadReading, error) {
	if b.checks.runs == 0 {
		return calm(), nil
	}
	return busyOfRoom(), nil
}

func TestBatchFixerRoomWaitOfZeroLooksOnce(t *testing.T) {
	w := aBatchWaitingForRoom(t, 0, busyOfRoom(), calm())
	w.fix()

	w.expectNoFixer(t)
	if want := "the host has no room (load 31.8 of 20 cores), so its fixer " + w.report.Fixer.Name + " was not started; the stories stay queued"; w.report.Held != want {
		t.Errorf("expected today's words %q, got %q", want, w.report.Held)
	}
	if w.load.Reads != 1 || len(*w.waits) != 0 || len(w.slot.events) != 0 {
		t.Errorf("expected one look and no wait, got %d looks, waits %v, slot %v", w.load.Reads, *w.waits, w.slot.events)
	}
}

// A disk under its floor does not ease by waiting.
func TestBatchFixerRoomWaitRefusesADiskUnderItsFloorAtOnce(t *testing.T) {
	drive := application.LoadReading{Load: 1, Cores: 20, DriveKnown: true, DriveName: "D:", DriveFreeBytes: 1 << 30}
	root := application.LoadReading{Load: 1, Cores: 20, RootKnown: true, RootFreeBytes: 1 << 30}
	blind := application.LoadReading{Load: 1, Cores: 20, WSL: true}
	for name, tc := range map[string]struct {
		reading application.LoadReading
		want    string
	}{
		"the Windows drive": {drive, "D: has 1.0 GB free"},
		"the root":          {root, "1.0 GB free"},
		"a blind drive":     {blind, "cannot see its Windows drive"},
	} {
		t.Run(name, func(t *testing.T) {
			w := aBatchWaitingForRoom(t, 20*time.Minute, tc.reading)
			w.fix()
			w.expectNoFixer(t, "the host has no room", tc.want)
			if w.load.Reads != 1 || len(*w.waits) != 0 {
				t.Errorf("expected one look and no wait, got %d looks, waits %v", w.load.Reads, *w.waits)
			}
		})
	}
	t.Run("during the wait", func(t *testing.T) {
		w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom(), drive)
		w.fix()
		w.expectNoFixer(t, "D: has 1.0 GB free", "after waiting 1 minute")
		if w.load.Reads != 2 {
			t.Errorf("expected the wait to end at the second look, got %d looks", w.load.Reads)
		}
	})
}

func TestBatchFixerRoomWaitEndsWhenTheHostGivesWay(t *testing.T) {
	since := time.Date(2026, 12, 23, 11, 31, 0, 0, time.UTC)
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom())
	w.land.Next.GiveWay = &givesWayAfter{n: 1, since: since}
	w.fix()

	standing := application.GiveWayStanding{Since: since, By: "mw@laptop"}
	name := w.report.Fixer.Name
	w.expectNoFixer(t)
	if want := "the host " + standing.String() + ", so its fixer " + name + " was not started; the stories stay queued"; w.report.Held != want {
		t.Errorf("expected today's give-way words %q, got %q", want, w.report.Held)
	}
	if len(*w.waits) != 1 || w.load.Reads != 1 {
		t.Errorf("expected the wait ended at its first turn, got waits %v, %d looks", *w.waits, w.load.Reads)
	}
}

func TestBatchFixerRoomWaitEndsWhenTheHarnessHoldsTheHost(t *testing.T) {
	w := aBatchWaitingForRoom(t, 20*time.Minute, busyOfRoom())
	tracker := apptest.NewFakeTracker()
	w.land.Next.Memory = tracker
	w.onWait = func(int) {
		if err := tracker.SetNote(context.Background(), application.HarnessHoldKey("laptop"), "2026-12-23T15:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	w.fix()

	w.expectNoFixer(t, "was not started: the harness holds laptop for a limit of the factory's")
	if w.report.Fixer.Stopped == nil {
		t.Errorf("expected the fixer to carry the harness's stop, got %+v", w.report.Fixer)
	}
	if len(*w.waits) != 1 {
		t.Errorf("expected the wait ended at its first turn, got waits %v", *w.waits)
	}
}
