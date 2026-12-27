package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-gq6.1616: a batch is due and the home is busy or holds its gate lock for
// another rig's check: another host that has the rig, whose gate is free and
// whose load is under its cores, lands it over ssh instead of the home waiting.

// aBatchWithRoomElsewhere is the batch-land job on the home (desktop) with a due
// batch of lampas, a host book, and the home's own load and gate lock.
type aBatchWithRoomElsewhere struct {
	t         *testing.T
	job       application.SpringJob
	elsewhere *apptest.FakeBatchElsewhere
	rules     *apptest.FakeEpicRules
	load      *apptest.FakeHostLoad
	holder    string
	queue     []string
	local     []string
	tracker   *apptest.FakeTracker
	landings  *application.BatchLandings
	now       time.Time
}

func newBatchWithRoomElsewhere(t *testing.T) *aBatchWithRoomElsewhere {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	rules := apptest.NewFakeEpicRules()
	now := time.Date(2026, 11, 21, 21, 0, 0, 0, time.UTC)
	tracker.AddEpic("e-lampas", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Host: "desktop"})
	rules.Require("lampas", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingBatch}})
	ctx := context.Background()
	for _, id := range []string{"lp-1", "lp-2"} {
		tracker.AddStory("e-lampas", domain.Story{ID: id, Title: "The story " + id})
		mustDo(t, tracker.ClaimStory(ctx, id))
		queue(t, tracker, id)
		mustDo(t, tracker.SetStoryMetadata(ctx, id, map[string]string{
			application.QueuedAtField: now.Add(-2 * time.Hour).Format(time.RFC3339),
		}))
	}
	a := &aBatchWithRoomElsewhere{
		t:         t,
		elsewhere: &apptest.FakeBatchElsewhere{},
		rules:     rules,
		load:      &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 3, Cores: 20}},
		tracker:   tracker,
		now:       now,
	}
	landings := &application.BatchLandings{
		Rigs:    map[string]string{"lampas": "/rigs/lampas"},
		Rules:   rules,
		Tracker: tracker,
		Home:    func(context.Context) (bool, error) { return true, nil },
		Land: func(_ context.Context, rig string, one bool) error {
			a.local = append(a.local, rig)
			return nil
		},
		Notes:      tracker,
		Host:       "desktop",
		Now:        func() time.Time { return now },
		Elsewhere:  a.elsewhere,
		Load:       a.load,
		GateHolder: func() string { return a.holder },
		GateQueue:  func() []string { return a.queue },
	}
	a.landings = landings
	a.job = landings.Job()
	return a
}

func (a *aBatchWithRoomElsewhere) run() {
	a.t.Helper()
	mustDo(a.t, a.job.Run(context.Background()))
}

func free(host string, load float64) application.BatchRoom {
	return application.BatchRoom{Host: host, HasRig: true, HasTiming: true, Load: application.LoadReading{Load: load, Cores: 8}}
}

func TestADueBatchOfABusyHomeLandsOnAFreeHost(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20} // the Laptop at 21-31 of 20
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud2", 6), free("cloud14", 0.5)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud14 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on the freest host, got %v", got)
	}
	if len(a.local) != 0 {
		t.Fatalf("expected the home not to land what cloud14 does, got %v", a.local)
	}
}

func TestADueBatchOfAHomeHoldingItsGateLockForAnotherRigLandsOnAFreeHost(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.holder = "mw-gq6.1612 check" // a millwright single-story check, a calm host
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 2)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, got %v", got)
	}
	if len(a.local) != 0 {
		t.Fatalf("expected the home to wait for nothing, got %v", a.local)
	}
}

// mw-gq6.1915: the home's load read under its cores (the part workers' share
// taken out) and its gate lock free at the look, with other gates queued for the
// lock: the batch would wait behind them for hours, so a queue is as busy as a
// holder, and an idle host has the batch.
func TestADueBatchOfAHomeWithAQueueOnItsGateLockLandsOnAFreeHost(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 22.8, Cores: 20, PartWorkers: 4} // read as 18.8, under its cores
	a.queue = []string{"mw-fnvjof.17.413 check", "mw-fnvjof.17.414 check"}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud9", 1)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, got %v", got)
	}
	if len(a.local) != 0 {
		t.Fatalf("expected the home to wait for nothing, got %v", a.local)
	}
}

func TestADueBatchOfAHomeWithAQueueOnItsGateLockAndNoFreeHostStaysOnTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.queue = []string{"mw-fnvjof.17.413 check"}
	a.elsewhere.Hosts = []application.BatchRoom{{Host: "cloud9", HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 1, Cores: 8}}}
	a.run()
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it as before, got %v", a.local)
	}
}

func TestADueBatchWithNoFreeHostKeepsTodaysWaitOnTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.holder = "mw-gq6.1612 check"
	a.elsewhere.Hosts = []application.BatchRoom{
		{Host: "cloud2", HasRig: true, Load: application.LoadReading{Load: 9, Cores: 8}},                              // over its cores
		{Host: "cloud9", HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 1, Cores: 8}},  // its gate lock held
		{Host: "cloud14", HasRig: false, Load: application.LoadReading{Load: 0.2, Cores: 8}},                          // no checkout of lampas
		{Host: "boost1", HasRig: true, Trouble: "ssh: connection timed out", Load: application.LoadReading{Cores: 8}}, // could not be asked
		{Host: "cloud3", HasRig: true, Load: application.LoadReading{Cores: 0}},                                       // load not read
	}
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected no landing on a host with no room, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it as before (its wait is in mw land's gate), got %v", a.local)
	}
}

func TestADueBatchOnACalmHomeLandsThereAndAsksNoOtherHost(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0)}
	a.run()
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it, got %v", a.local)
	}
	if len(a.elsewhere.Asked()) != 0 || len(a.elsewhere.Landed()) != 0 {
		t.Fatalf("expected no other host asked of while the home is calm, got %v", a.elsewhere.Asked())
	}
}

func TestADueBatchWhoseHostBookCannotBeReadKeepsTodaysWaitOnTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Err = errors.New("no [cloud] table")
	a.run()
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it, got %v", a.local)
	}
}

// The batch's own landing on the other host failing is a failed landing like any
// other: the pass says so, and the rig waits batch_every before another try.
func TestABatchThatFailsOnAnotherHostIsAFailedLanding(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.LandErr = errors.New("mw land lampas failed (exit status 1)")
	err := a.job.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "landing lampas") {
		t.Fatalf("expected the failure said, got %v", err)
	}
	if len(a.local) != 0 {
		t.Fatalf("expected no second landing at home after a failure on cloud14, got %v", a.local)
	}
}

// mw-d3n4ym0: a landing whose ssh failed (the host went silent, exit 255) is a lost
// host, not a red batch: the rig is not held for batch_every, and the next pass
// lands it at home or on another free host. A landing that exits 1 still waits.
func TestABatchWhoseHostIsLostIsLandedAtHomeOnTheNextPass(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.LandErr = fmt.Errorf("mw land lampas on cloud14 failed (exit status 255): %w", application.ErrHostLost)
	if err := a.job.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "landing lampas") {
		t.Fatalf("expected the lost host said, got %v", err)
	}
	// The next pass: the host is gone and the home is calm again.
	a.load.Reading = application.LoadReading{Load: 3, Cores: 20}
	a.elsewhere.Hosts = nil
	a.run()
	if got, want := a.local, []string{"lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the rig landed at home on the next pass, got %v", got)
	}
}

func TestABatchThatExitsOneOnAnotherHostIsNotLandedAtHomeOnTheNextPass(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.LandErr = errors.New("mw land lampas on cloud14 failed (exit status 1)")
	if err := a.job.Run(context.Background()); err == nil {
		t.Fatal("expected the failure said")
	}
	a.load.Reading = application.LoadReading{Load: 3, Cores: 20}
	a.elsewhere.Hosts = nil
	a.run()
	if len(a.local) != 0 {
		t.Fatalf("expected the rig to wait batch_every after a red landing, got %v", a.local)
	}
}

func TestABatchRoomIsFreeOnlyWithTheRigAGateAndLoadUnderItsCores(t *testing.T) {
	cases := []struct {
		name string
		room application.BatchRoom
		want bool
	}{
		{"free", free("cloud14", 7.9), true},
		{"at its cores", free("cloud14", 8), false},
		{"no rig", application.BatchRoom{Host: "x", Load: application.LoadReading{Load: 1, Cores: 8}}, false},
		{"gate held", application.BatchRoom{Host: "x", HasRig: true, GateHeldBy: "y", Load: application.LoadReading{Load: 1, Cores: 8}}, false},
		{"not asked", application.BatchRoom{Host: "x", HasRig: true, Trouble: "ssh failed", Load: application.LoadReading{Load: 1, Cores: 8}}, false},
		{"no cores read", application.BatchRoom{Host: "x", HasRig: true}, false},
	}
	for _, c := range cases {
		if got := c.room.Free(); got != c.want {
			t.Errorf("%s: Free() = %v, want %v", c.name, got, c.want)
		}
	}
}

// What mw land --room prints on the far end, and what the home reads of it.
func TestABatchRoomIsReadBackFromWhatTheFarEndPrints(t *testing.T) {
	said := application.BatchRoom{HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 3.25, Cores: 8, PartWorkers: 1}}.String()
	got, err := application.ParseBatchRoom("cloud14", said)
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "cloud14" || !got.HasRig || got.GateHeldBy != "mw-x.1 check" || got.Load.Load != 3.25 || got.Load.Cores != 8 || got.Load.PartWorkers != 1 {
		t.Fatalf("expected the room read back, got %+v from %q", got, said)
	}
	if _, err := application.ParseBatchRoom("cloud14", "Welcome to Ubuntu\n"); err == nil {
		t.Fatal("expected a banner that says nothing of a room to be an error, not a free host")
	}
}

// mw-gq6.1618: a drain (landing = each, mw land <rig> --one) and a held batch
// landed again in parts (mw land <rig> --only <ids>) are handed to a host with
// room as a whole-queue batch is, each landing of them on its own.

// landsThe is what mw land does on the far end: the stories its scope takes are
// landed, the oldest alone for --one.
func (a *aBatchWithRoomElsewhere) landsThe(scope application.LandScope) {
	ctx := context.Background()
	work, err := a.tracker.WorkInHand(ctx)
	mustDo(a.t, err)
	for _, d := range work.Running {
		if !application.QueuedForBatch(d) {
			continue
		}
		if len(scope.Only) > 0 && !containsString(scope.Only, d.Story.ID) {
			continue
		}
		mustDo(a.t, a.tracker.SetStoryState(ctx, d.Story.ID, application.RunState, application.RunLanded, "landed"))
		if scope.One {
			return
		}
	}
}

// aDrainOnABusyHome is a follower of lampas, which lands each story by itself,
// with lp-1 and lp-2 queued: the home is the Laptop at load 26 of 20.
func aDrainOnABusyHome(t *testing.T) *aBatchWithRoomElsewhere {
	a := newBatchWithRoomElsewhere(t)
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingEach}})
	a.landings.Rules = rules
	a.landings.Land = func(ctx context.Context, rig string, one bool) error {
		a.local = append(a.local, fmt.Sprintf("%s one=%v", rig, one))
		a.landsThe(application.LandScope{One: one})
		return nil
	}
	a.job = a.landings.Job()
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.OnLand = func(_, _ string, scope application.LandScope) { a.landsThe(scope) }
	return a
}

func TestBatchRoomADrainOfABusyHomeLandsEachStoryOnAFreeHost(t *testing.T) {
	a := aDrainOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud14 lampas --one", "cloud14 lampas --one"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected each story of the drain landed by itself on cloud14, got %v", got)
	}
	if len(a.local) != 0 {
		t.Fatalf("expected the home to land none of them, got %v", a.local)
	}
}

// The home may calm down between two landings of a drain: the next is its own.
func TestBatchRoomADrainWhoseHomeCalmsDownLandsTheRestAtHome(t *testing.T) {
	a := aDrainOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.elsewhere.OnLand = func(_, _ string, scope application.LandScope) {
		a.landsThe(scope)
		a.load.Reading = application.LoadReading{Load: 3, Cores: 20}
	}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud14 lampas --one"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the first story landed on cloud14, got %v", got)
	}
	if want := []string{"lampas one=true"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the second landed at home, got %v", a.local)
	}
}

func TestBatchRoomADrainOfABusyHomeWithNoFreeHostKeepsTodaysWaitOnTheHome(t *testing.T) {
	a := aDrainOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 9)} // over its cores
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected no landing on a host with no room, got %v", got)
	}
	if want := []string{"lampas one=true", "lampas one=true"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land each story itself, got %v", a.local)
	}
}

// aHeldBatchOnABusyHome is a follower of lampas with lp-1 to lp-4 queued whose
// batch 600 was held red with lp-3 as its suspect; the home is busy.
func aHeldBatchOnABusyHome(t *testing.T) (*aBatchWithRoomElsewhere, *[]string) {
	a := newBatchWithRoomElsewhere(t)
	ids := []string{"lp-1", "lp-2", "lp-3", "lp-4"}
	for _, id := range ids[2:] {
		a.tracker.AddStory("e-lampas", domain.Story{ID: id, Title: "The story " + id})
		mustDo(t, a.tracker.ClaimStory(context.Background(), id))
		queue(t, a.tracker, id)
		mustDo(t, a.tracker.SetStoryMetadata(context.Background(), id, map[string]string{
			application.QueuedAtField: a.now.Add(-2 * time.Hour).Format(time.RFC3339),
		}))
	}
	history := &apptest.FakeBatchMetrics{}
	line := heldBatch(a.now.Add(-10*time.Minute), 600, ids...)
	line.Suspect = "lp-3"
	mustDo(t, history.AppendBatch(context.Background(), line))
	a.landings.History = history
	var home []string
	a.landings.LandScoped = func(_ context.Context, rig string, scope application.LandScope) error {
		home = append(home, fmt.Sprintf("%s only=%s", rig, strings.Join(scope.Only, ",")))
		a.landsThe(scope)
		return nil
	}
	a.job = a.landings.Job()
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.OnLand = func(_, _ string, scope application.LandScope) { a.landsThe(scope) }
	return a, &home
}

func TestBatchRoomAHeldBatchInPartsOfABusyHomeLandsEachPartOnAFreeHost(t *testing.T) {
	a, home := aHeldBatchOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud14", 0.5)}
	a.run()
	want := []string{"cloud14 lampas --only lp-1,lp-2,lp-4", "cloud14 lampas --only lp-3"}
	if got := a.elsewhere.Landed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch of three and then the suspect landed on cloud14, got %v", got)
	}
	if len(*home) != 0 {
		t.Fatalf("expected the home to land none of them, got %v", *home)
	}
}

func TestBatchRoomAHeldBatchInPartsOfABusyHomeWithNoFreeHostKeepsTodaysWaitOnTheHome(t *testing.T) {
	a, home := aHeldBatchOnABusyHome(t)
	a.elsewhere.Hosts = []application.BatchRoom{{Host: "cloud14", HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 1, Cores: 8}}}
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected no landing on a host with no room, got %v", got)
	}
	if want := []string{"lampas only=lp-1,lp-2,lp-4", "lampas only=lp-3"}; !reflect.DeepEqual(*home, want) {
		t.Fatalf("expected the home to land the parts, got %v", *home)
	}
}

// mw-gq6.1909: a rig that names data_hosts has its batch landed only on one of
// them: cloud1 holds no data/raw, so the tests fail there and the batch is held.

func lampasWithDataHosts(a *aBatchWithRoomElsewhere) {
	a.rules.Require("lampas", domain.EpicRequirements{
		Landing:   domain.LandingSettings{Mode: domain.LandingBatch},
		DataHosts: []string{"laptop", "desktop"},
		DataFiles: []string{"docs/lxx-report.md"},
	})
}

func TestADueBatchOfARigWithDataHostsLandsOnADataHostNotOnTheFreestBox(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	lampasWithDataHosts(a)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("laptop", 5)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"laptop lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on the data host with room, got %v", got)
	}
}

func TestADueBatchOfARigWithDataHostsAndRoomOnlyOnABoxWithoutDataStaysOnTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	lampasWithDataHosts(a)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("cloud2", 1)}
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected no landing on a host outside data_hosts, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it itself, got %v", a.local)
	}
}

func TestADueBatchOfARigWithNoDataHostsLandsOnTheFreestBoxAsBefore(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("laptop", 5)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the freest host, got %v", got)
	}
}

// mw-gq6.2009: batch_hosts, the hosts a batch may be landed on, defaulting to
// data_hosts: a lampas batch may be landed on a cloud host once level_data
// brings the data there, while a data story is still kept to data_hosts.

func lampasWithBatchHosts(a *aBatchWithRoomElsewhere, batchHosts ...string) {
	a.rules.Require("lampas", domain.EpicRequirements{
		Landing:    domain.LandingSettings{Mode: domain.LandingBatch},
		DataHosts:  []string{"laptop", "desktop"},
		DataFiles:  []string{"docs/lxx-report.md"},
		BatchHosts: batchHosts,
	})
}

func TestOnDataHostsReadsBatchHosts(t *testing.T) {
	t.Run("a rig that names batch_hosts has its busy home's batch offered to those hosts", func(t *testing.T) {
		a := newBatchWithRoomElsewhere(t)
		lampasWithBatchHosts(a, "cloud1", "cloud2")
		a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
		a.elsewhere.Hosts = []application.BatchRoom{free("laptop", 0.1), free("cloud2", 3), free("cloud1", 4), free("cloud3", 0.2)}
		a.run()
		if got, want := a.elsewhere.Landed(), []string{"cloud2 lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the batch landed on the freest batch host, got %v", got)
		}
	})
	t.Run("a rig that names batch_hosts does not offer its data hosts", func(t *testing.T) {
		a := newBatchWithRoomElsewhere(t)
		lampasWithBatchHosts(a, "cloud1")
		a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
		a.elsewhere.Hosts = []application.BatchRoom{free("laptop", 0.1)}
		a.run()
		if got := a.elsewhere.Landed(); len(got) != 0 {
			t.Fatalf("expected no landing outside batch_hosts, got %v", got)
		}
		if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
			t.Fatalf("expected the home to land it itself, got %v", a.local)
		}
	})
	t.Run("a rig that names only data_hosts behaves as before", func(t *testing.T) {
		a := newBatchWithRoomElsewhere(t)
		lampasWithDataHosts(a)
		a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
		a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("laptop", 5)}
		a.run()
		if got, want := a.elsewhere.Landed(), []string{"laptop lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the data host, got %v", got)
		}
	})
	t.Run("a rig that names neither offers every room", func(t *testing.T) {
		a := newBatchWithRoomElsewhere(t)
		a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
		a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("desktop", 5)}
		a.run()
		if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected the freest host, got %v", got)
		}
	})
}

// mw-gq6.1918: a host whose gate lock is free at the look but has gates queued
// for it is not free: a batch handed there waits behind them as it would at home.
func TestABatchRoomWithAQueueOnItsGateLockIsNotFree(t *testing.T) {
	room := free("cloud14", 1)
	room.GateQueue = 2
	room.GateQueueFirst = "mw-x.1 check"
	if room.Free() {
		t.Fatal("expected a host with gates queued for its gate lock not to be free")
	}
	said := room.String()
	if !strings.Contains(said, "queue: 2 mw-x.1 check\n") {
		t.Fatalf("expected a queue line in %q", said)
	}
	got, err := application.ParseBatchRoom("cloud14", said)
	if err != nil {
		t.Fatal(err)
	}
	if got.GateQueue != 2 || got.GateQueueFirst != "mw-x.1 check" || got.Free() {
		t.Fatalf("expected the queue read back, got %+v from %q", got, said)
	}
	// An older mw prints no queue line: its room reads as no queue.
	older, err := application.ParseBatchRoom("cloud14", "rig: yes\ngate: free\nload: 1 8 0\n")
	if err != nil || older.GateQueue != 0 || !older.Free() {
		t.Fatalf("expected an older mw's room to read as free, got %+v, %v", older, err)
	}
	// The batch is handed to the host with no queue, not the one with the lowest load.
	queued := free("cloud2", 0.1)
	queued.GateQueue = 1
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{queued, free("cloud9", 5)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on the host with no queue, got %v", got)
	}
}

// mw-gq6.2167: mw cloud drain ran at 20:52Z, and eight hours later cloud1 was
// still up and billed: the home went on beginning spell-forge batches on it, and
// each landing counted it busy. His words: "Let the cloud machines finish, but
// don't add to them."

// drainOfCloud1 is mw cloud drain and undrain on the home desktop, with cloud1 up,
// writing the drained hold in the tracker the batch job reads.
func drainOfCloud1(tracker *apptest.FakeTracker, book *apptest.FakeCloudBook) application.CloudDrain {
	return application.CloudDrain{
		Files: &apptest.FakeCloudDrainFiles{MaxBoxes: 1},
		Book:  book,
		Notes: tracker,
		Home:  &apptest.FakeHomeFile{Text: "desktop 2026-10-15T17:03:00Z mw@desktop"},
		Host:  "desktop",
	}
}

func cloud1Up() *apptest.FakeCloudBook {
	return &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{{Name: "cloud1"}}}}
}

const cloud1TakesNoBatch = "cloud1 takes no batch: the cloud is drained by the Governor"

func TestADueBatchIsNotBegunOnADrainedBoxButOnAnotherHostWithRoom(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	_, err := drainOfCloud1(a.tracker, cloud1Up()).Drain(context.Background())
	mustDo(t, err)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("cloud9", 4)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, not on the drained cloud1, got %v", got)
	}
	if !strings.Contains(out.String(), cloud1TakesNoBatch) {
		t.Errorf("expected the drain named, got %q", out.String())
	}
}

func TestADueBatchWithOnlyADrainedBoxWithRoomWaitsOnTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	_, err := drainOfCloud1(a.tracker, cloud1Up()).Drain(context.Background())
	mustDo(t, err)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1)}
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected nothing begun on the drained cloud1, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the batch to wait on the home, got %v", a.local)
	}
	if !strings.Contains(out.String(), cloud1TakesNoBatch) {
		t.Errorf("expected the drain named, got %q", out.String())
	}
}

func TestABatchAlreadyLandingOnABoxFinishesThereWhenTheDrainIsSet(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	ctx := context.Background()
	drain := drainOfCloud1(a.tracker, cloud1Up())
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1), free("cloud9", 4)}
	finished := false
	a.elsewhere.Run = func(ctx context.Context, _, _ string, _ application.LandScope) error {
		if _, err := drain.Drain(ctx); err != nil {
			return err
		}
		for _, id := range []string{"lp-1", "lp-2"} {
			mustDo(t, a.tracker.CloseStory(ctx, id, "landed"))
		}
		finished = ctx.Err() == nil
		return nil
	}
	a.run()
	mustDo(t, a.job.Run(ctx))
	if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the one landing on cloud1 and no other, got %v", got)
	}
	if !finished || len(a.local) != 0 {
		t.Fatalf("expected it finished on cloud1 and begun nowhere again, finished %v, home %v", finished, a.local)
	}
}

func TestADueBatchIsBegunOnTheBoxAgainAfterUndrain(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	ctx := context.Background()
	drain := drainOfCloud1(a.tracker, cloud1Up())
	_, err := drain.Drain(ctx)
	mustDo(t, err)
	_, err = drain.Undrain(ctx)
	mustDo(t, err)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud1 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected cloud1 offered the batch again, got %v", got)
	}
}

// A landing handed on by another host does not go to the box that had room at the
// ask and was drained before the hand-on.
func TestABatchHandedOnDoesNotGoToABoxDrainedSinceTheAsk(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	drain := drainOfCloud1(a.tracker, cloud1Up())
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	held := application.BatchRoom{Host: "cloud9", HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 1, Cores: 8}}
	a.elsewhere.RoomsAt = func(call int) []application.BatchRoom {
		if call == 1 {
			return []application.BatchRoom{free("cloud9", 1)}
		}
		return []application.BatchRoom{held, free("cloud1", 0.1)}
	}
	a.landings.HandOn = &apptest.FakeBatchHandOn{}
	a.landings.HandOnEvery = time.Millisecond
	a.elsewhere.Run = func(ctx context.Context, host, rig string, _ application.LandScope) error {
		if host != "cloud9" {
			return nil
		}
		for !a.elsewhere.HandOnAsked(host, rig) {
			select {
			case <-a.elsewhere.Changed():
			case <-hangguard.After():
				return errors.New("never asked to hand on")
			}
		}
		if _, err := drain.Drain(ctx); err != nil {
			return err
		}
		return application.ErrHandedOn
	}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected nothing begun on the drained cloud1, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the batch taken back to the home, got %v", a.local)
	}
}

// Nor to the host that had room at the ask and says a disk is short by the time
// the batch is handed on (mw-gq6.2299).
func TestABatchHandedOnDoesNotGoToAHostDiskShortSinceTheAsk(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	held := application.BatchRoom{Host: "cloud9", HasRig: true, GateHeldBy: "mw-x.1 check", Load: application.LoadReading{Load: 1, Cores: 8}}
	short := roomFromText(t, "cloud1", 0.1, desktopIsBlind)
	a.elsewhere.RoomsAt = func(call int) []application.BatchRoom {
		switch call {
		case 1:
			return []application.BatchRoom{free("cloud9", 1)}
		case 2:
			return []application.BatchRoom{held, free("cloud1", 0.1)}
		}
		return []application.BatchRoom{held, short}
	}
	a.landings.HandOn = &apptest.FakeBatchHandOn{}
	a.landings.HandOnEvery = time.Millisecond
	a.elsewhere.Run = func(ctx context.Context, host, rig string, _ application.LandScope) error {
		if host != "cloud9" {
			return nil
		}
		for !a.elsewhere.HandOnAsked(host, rig) {
			select {
			case <-a.elsewhere.Changed():
			case <-hangguard.After():
				return errors.New("never asked to hand on")
			}
		}
		return application.ErrHandedOn
	}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected nothing begun on the disk-short cloud1, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the batch taken back to the home, got %v", a.local)
	}
}

// The box is idle all along, though a batch falls due: it is destroyed.
func TestADrainedIdleBoxIsDestroyedThoughABatchFallsDue(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	ctx := context.Background()
	book := cloud1Up()
	box := &book.State.Boxes[0]
	box.Up, box.Dispatched, box.IdleSince, box.Cap = a.now.Add(-3*time.Hour), a.now.Add(-2*time.Hour), a.now, cloudPlan.BoxCap
	_, err := drainOfCloud1(a.tracker, book).Drain(ctx)
	mustDo(t, err)
	at := a.now
	check := func() {
		t.Helper()
		plan := cloudPlan
		plan.MaxBoxes = 0
		_, err := application.CloudCheck{
			Work: a.tracker, Stories: a.tracker, Notes: a.tracker, Provider: &apptest.FakeCloud{}, Book: book,
			Host: "desktop", Plan: plan, Now: func() time.Time { return at },
		}.Run(ctx)
		mustDo(t, err)
	}
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{free("cloud1", 0.1)}
	// mw land on a box takes the rig's batch claim, which counts the box as busy.
	a.elsewhere.OnLand = func(host, rig string, _ application.LandScope) {
		lease := application.CrossSlotLease{Holder: "batch-land@" + host, Host: host, Token: "tok", Taken: at, Expires: at.Add(application.BatchClaimTTL)}
		mustDo(t, a.tracker.SetNote(ctx, application.BatchClaimKey(rig), lease.Note()))
	}
	at = a.now.Add(cloudPlan.Idle - time.Minute)
	a.run() // the batch falls due
	check()
	at = a.now.Add(cloudPlan.Idle)
	check()
	if len(book.State.Boxes) != 0 {
		t.Fatalf("expected the drained idle cloud1 destroyed after %s, got %+v", cloudPlan.Idle, book.State.Boxes)
	}
}

// mw-gq6.2299: a host whose disk guard would refuse a new Builder takes no batch
// from another host: its lone runs and its fixer are refused by that guard, so a
// flake there holds the batch.

const desktopIsBlind = "this WSL host cannot see its Windows drive"

// roomFromText is a room as the far end says it, with a disk line when why is
// not empty.
func roomFromText(t *testing.T, host string, load float64, why string) application.BatchRoom {
	t.Helper()
	text := free(host, load).String()
	if why != "" {
		text += "disk: " + why + "\n"
	}
	room, err := application.ParseBatchRoom(host, text)
	mustDo(t, err)
	return room
}

func TestABatchRoomWithADiskLineIsNotFree(t *testing.T) {
	if room := roomFromText(t, "desktop", 0.5, desktopIsBlind); room.Free() {
		t.Fatalf("expected a disk-short host to have no room, got %+v", room)
	}
	if room := roomFromText(t, "desktop", 0.5, ""); !room.Free() {
		t.Fatalf("expected the same room without the disk line to be free, got %+v", room)
	}
}

func TestABatchRoomWithADiskLineSaysItAgainAsItIsRead(t *testing.T) {
	room := roomFromText(t, "desktop", 0.5, desktopIsBlind)
	again, err := application.ParseBatchRoom("desktop", room.String())
	mustDo(t, err)
	if !reflect.DeepEqual(again, room) {
		t.Fatalf("expected %+v read back, got %+v", room, again)
	}
}

func TestADueBatchPassesOverTheDiskShortHostForTheNextOneAndSaysWhyOnce(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{roomFromText(t, "cloud1", 0.1, desktopIsBlind), free("cloud9", 4)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, not on the freer disk-short cloud1, got %v", got)
	}
	if want, n := "lampas: cloud1 takes no batch: "+desktopIsBlind, strings.Count(out.String(), "cloud1 takes no batch"); n != 1 || !strings.Contains(out.String(), want) {
		t.Errorf("expected %q said once, got %q", want, out.String())
	}
}

func TestADueBatchWithOnlyADiskShortHostIsLandedByTheHome(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{roomFromText(t, "cloud1", 0.1, desktopIsBlind)}
	a.run()
	if got := a.elsewhere.Landed(); len(got) != 0 {
		t.Fatalf("expected nothing begun on the disk-short cloud1, got %v", got)
	}
	if want := []string{"lampas"}; !reflect.DeepEqual(a.local, want) {
		t.Fatalf("expected the home to land it itself, got %v", a.local)
	}
	if n := strings.Count(out.String(), "lampas: cloud1 takes no batch: "+desktopIsBlind); n != 1 {
		t.Errorf("expected the reason said once, got %q", out.String())
	}
}

// The nightly runs read the same rooms, so they pass over a disk-short host too.
func TestANightlyRunPassesOverADiskShortHostAndSaysWhy(t *testing.T) {
	var out bytes.Buffer
	place := application.NightlyPlace{
		Elsewhere: &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{roomFromText(t, "cloud1", 0.1, desktopIsBlind), free("cloud9", 4)}},
		Load:      &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 26, Cores: 20}},
		Host:      "laptop",
		Out:       &out,
	}
	host, ok := place.Choose(context.Background(), application.NightlySuiteKind, "lampas")
	if !ok || host != "cloud9" {
		t.Fatalf("expected the nightly suite on cloud9, got %q %v", host, ok)
	}
	if want := "cloud1 takes no nightly suite of lampas: " + desktopIsBlind; !strings.Contains(out.String(), want) {
		t.Errorf("expected %q said, got %q", want, out.String())
	}
}

// mw-gq6.2302: a host under its memory floor takes no batch from another host
// either: the same floor refuses its lone runs and its fixer.

const desktopIsShortOfMemory = "512 MB free, under 2048 MB"

// roomShortOfMemory is a room as the far end says it, with a memory line.
func roomShortOfMemory(t *testing.T, host string, load float64) application.BatchRoom {
	t.Helper()
	room, err := application.ParseBatchRoom(host, free(host, load).String()+"memory: "+desktopIsShortOfMemory+"\n")
	mustDo(t, err)
	return room
}

func TestABatchRoomWithAMemoryLineIsNotFreeAndSaysItAgainAsItIsRead(t *testing.T) {
	room := roomShortOfMemory(t, "desktop", 0.5)
	if room.Free() {
		t.Fatalf("expected a host short of memory to have no room, got %+v", room)
	}
	again, err := application.ParseBatchRoom("desktop", room.String())
	mustDo(t, err)
	if !reflect.DeepEqual(again, room) {
		t.Fatalf("expected %+v read back, got %+v", room, again)
	}
}

// An mw from before prints no memory line, and its room reads as it did.
func TestABatchRoomWithNoMemoryLineIsReadAsBefore(t *testing.T) {
	room, err := application.ParseBatchRoom("desktop", "rig: yes\ngate: free\nload: 0.5 8 0\ntiming: yes\n")
	mustDo(t, err)
	want := application.BatchRoom{Host: "desktop", HasRig: true, HasTiming: true, Load: application.LoadReading{Load: 0.5, Cores: 8}}
	if !reflect.DeepEqual(room, want) || !room.Free() {
		t.Fatalf("expected the free room %+v, got %+v", want, room)
	}
}

func TestADueBatchPassesOverTheHostShortOfMemoryAndSaysWhyOnce(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	a.elsewhere.Hosts = []application.BatchRoom{roomShortOfMemory(t, "cloud1", 0.1), free("cloud9", 4)}
	a.run()
	if got, want := a.elsewhere.Landed(), []string{"cloud9 lampas"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the batch landed on cloud9, not on the freer cloud1 short of memory, got %v", got)
	}
	if want, n := "lampas: cloud1 takes no batch: "+desktopIsShortOfMemory, strings.Count(out.String(), "cloud1 takes no batch"); n != 1 || !strings.Contains(out.String(), want) {
		t.Errorf("expected %q said once, got %q", want, out.String())
	}
}

// A host short of its disk and of memory is told of once, with both.
func TestAHostShortOfDiskAndMemoryIsSaidOnceWithBoth(t *testing.T) {
	a := newBatchWithRoomElsewhere(t)
	var out bytes.Buffer
	a.landings.Out = &out
	a.load.Reading = application.LoadReading{Load: 26, Cores: 20}
	both := roomShortOfMemory(t, "cloud1", 0.1)
	both.DiskShort = desktopIsBlind
	a.elsewhere.Hosts = []application.BatchRoom{both}
	a.run()
	want := "lampas: cloud1 takes no batch: " + desktopIsShortOfMemory + "; " + desktopIsBlind
	if n := strings.Count(out.String(), "cloud1 takes no batch"); n != 1 || !strings.Contains(out.String(), want) {
		t.Errorf("expected %q said once, got %q", want, out.String())
	}
}

func TestANightlyRunPassesOverAHostShortOfMemoryAndSaysWhyOnce(t *testing.T) {
	var out bytes.Buffer
	place := application.NightlyPlace{
		Elsewhere: &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{roomShortOfMemory(t, "cloud1", 0.1), free("cloud9", 4)}},
		Load:      &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 26, Cores: 20}},
		Host:      "laptop",
		Out:       &out,
	}
	host, ok := place.Choose(context.Background(), application.NightlySuiteKind, "lampas")
	if !ok || host != "cloud9" {
		t.Fatalf("expected the nightly suite on cloud9, got %q %v", host, ok)
	}
	want := "cloud1 takes no nightly suite of lampas: " + desktopIsShortOfMemory
	if n := strings.Count(out.String(), "cloud1 takes no nightly"); n != 1 || !strings.Contains(out.String(), want) {
		t.Errorf("expected %q said once, got %q", want, out.String())
	}
}
