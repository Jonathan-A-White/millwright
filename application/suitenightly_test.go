package application_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestTheNightlySuiteRunsARigAddedToTheRigsAfterItWasMade(t *testing.T) {
	rules := apptest.NewFakeEpicRules()
	rules.Require("leaderboard", domain.EpicRequirements{NightlySuite: true})
	rigs := map[string]string{}
	var ran []string
	suite := &application.NightlySuite{
		Hour: 3, Rigs: map[string]string{"lampas": "/rigs/lampas"}, // as the follower started
		ReadRigs: func() (map[string]string, error) {
			now := map[string]string{"lampas": "/rigs/lampas"}
			for name, dir := range rigs {
				now[name] = dir
			}
			return now, nil
		},
		Rules: rules, History: &apptest.FakeSuiteRecords{},
		Home: func(context.Context) (bool, error) { return true, nil },
		Run:  func(_ context.Context, rig string) error { ran = append(ran, rig); return nil },
		Now:  func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) },
	}
	job := suite.Job()
	if reason, ok := job.Probe(context.Background()); ok {
		t.Fatalf("leaderboard is not among the rigs yet, but the job was sprung: %q", reason)
	}
	rigs["leaderboard"] = "/rigs/leaderboard"
	if _, ok := job.Probe(context.Background()); !ok {
		t.Fatal("a rig added while the follower runs was not due on the next pass")
	}
	mustDo(t, job.Run(context.Background()))
	if !reflect.DeepEqual(ran, []string{"leaderboard"}) {
		t.Fatalf("expected the added rig's suite run, got %v", ran)
	}
}

func TestTheSuiteHostDoesNotBeginAgainBeforeSuiteEveryWhenARunKeptNoResult(t *testing.T) {
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEvery: 4 * time.Hour, SuiteHost: "desktop"})
	clock := time.Date(2026, 10, 21, 3, 0, 0, 0, time.UTC)
	var ran int
	suite := &application.NightlySuite{
		Hour: 8, Rigs: map[string]string{"lampas": "/rigs/lampas"}, Host: "desktop",
		Rules: rules, History: &apptest.FakeSuiteRecords{}, Heads: apptest.NewFakeRigHeads(),
		Home: func(context.Context) (bool, error) { return false, nil },
		Run:  func(context.Context, string) error { ran++; return nil },
		Now:  func() time.Time { return clock },
	}
	job := suite.Job()
	mustDo(t, job.Run(context.Background()))
	clock = clock.Add(3 * time.Hour)
	if _, ok := job.Probe(context.Background()); ok {
		t.Fatal("a run that kept no result was tried again before suite_every had passed")
	}
	clock = clock.Add(90 * time.Minute)
	if _, ok := job.Probe(context.Background()); !ok {
		t.Fatal("the suite host did not try again once suite_every had passed")
	}
	if ran != 1 {
		t.Fatalf("expected one run, got %d", ran)
	}
}

func TestTheSuiteHostLeavesARigOutWhenMainsHeadCannotBeRead(t *testing.T) {
	rules := apptest.NewFakeEpicRules()
	rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEvery: 4 * time.Hour, SuiteHost: "desktop"})
	records := &apptest.FakeSuiteRecords{}
	if _, err := records.PutSuiteFile(context.Background(), "lampas", "2026-10-21.json", `{"sha":"abc","started":"2026-10-21T01:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	suite := &application.NightlySuite{
		Hour: 8, Rigs: map[string]string{"lampas": "/rigs/lampas"}, Host: "desktop",
		Rules: rules, History: records, Heads: apptest.NewFakeRigHeads(), // knows no head
		Home: func(context.Context) (bool, error) { return false, nil },
		Run:  func(context.Context, string) error { t.Fatal("ran without a head"); return nil },
		Now:  func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) },
	}
	if _, ok := suite.Job().Probe(context.Background()); ok {
		t.Fatal("the job was sprung with no head to compare")
	}
}

// aHomesNight is the home's follower with the rig lampas, which names no suite
// host, at the nightly hour of 2026-10-21, and the suites it ran.
type aHomesNight struct {
	t       *testing.T
	clock   time.Time
	home    bool
	records *apptest.FakeSuiteRecords
	heads   *countedHeads
	rules   *apptest.FakeEpicRules
	job     application.SpringJob
	ran     int
}

// countedHeads counts how often a rig's head is read, each of which is a fetch.
type countedHeads struct {
	*apptest.FakeRigHeads
	reads int
}

func (h *countedHeads) Resolve(ctx context.Context, dir, rev string) (application.RigCommit, error) {
	h.reads++
	return h.FakeRigHeads.Resolve(ctx, dir, rev)
}

func newHomesNight(t *testing.T) *aHomesNight {
	t.Helper()
	n := &aHomesNight{
		t: t, clock: time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC), home: true,
		records: &apptest.FakeSuiteRecords{}, heads: &countedHeads{FakeRigHeads: apptest.NewFakeRigHeads()}, rules: apptest.NewFakeEpicRules(),
	}
	n.rules.Require("lampas", domain.EpicRequirements{NightlySuite: true})
	n.job = (&application.NightlySuite{
		Hour: 8, Rigs: map[string]string{"lampas": "/rigs/lampas"}, Host: "laptop",
		Rules: n.rules, History: n.records, Heads: n.heads,
		Home: func(context.Context) (bool, error) { return n.home, nil },
		Run:  func(context.Context, string) error { n.ran++; return nil },
		Now:  func() time.Time { return n.clock },
	}).Job()
	return n
}

// kept keeps a result of the day before.
func (n *aHomesNight) kept(result string) {
	n.t.Helper()
	if _, err := n.records.PutSuiteFile(context.Background(), "lampas", "2026-10-20.json", result); err != nil {
		n.t.Fatal(err)
	}
}

// pass is one pass of the follower: the job is run when its probe says so.
func (n *aHomesNight) pass() {
	n.t.Helper()
	if _, ok := n.job.Probe(context.Background()); ok {
		mustDo(n.t, n.job.Run(context.Background()))
	}
}

func TestTheHomesNightlyIsNotDueWhileMainIsWhereItsNewestResultRan(t *testing.T) {
	for name, result := range map[string]string{
		"passed": `{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":true}`,
		"failed": `{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":false,"failing_files":[{"file":"src/a.test.ts"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			n := newHomesNight(t)
			n.kept(result)
			n.heads.SetHead("/rigs/lampas", "abc")
			n.pass()
			n.clock = n.clock.Add(24 * time.Hour)
			n.pass()
			if n.ran != 0 {
				t.Fatalf("the suite ran %d times with main where its newest result ran", n.ran)
			}
			n.heads.SetHead("/rigs/lampas", "def")
			n.clock = n.clock.Add(24 * time.Hour)
			n.pass()
			if n.ran != 1 {
				t.Fatalf("expected one run once main had one commit more, got %d", n.ran)
			}
		})
	}
}

func TestTheHomesNightlyRunsWhenItsNewestResultIsNoWholeAnswer(t *testing.T) {
	skipped := `{"sha":"abc","started":"2026-10-20T08:00:00Z","skipped_for_load":[{"command":"npm test","file":"src/a.test.ts","load":60,"cores":20}]}`
	passed := `{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":true}`
	for name, c := range map[string]struct{ result, head string }{
		"no result kept":             {"", "abc"},
		"files skipped for load":     {skipped, "abc"},
		"a head that cannot be read": {passed, ""},
	} {
		t.Run(name, func(t *testing.T) {
			n := newHomesNight(t)
			if c.result != "" {
				n.kept(c.result)
			}
			if c.head != "" {
				n.heads.SetHead("/rigs/lampas", c.head)
			}
			n.pass()
			if n.ran != 1 {
				t.Fatalf("expected the suite run once, got %d", n.ran)
			}
		})
	}
}

// The follower makes a pass every second and each read of a head is a fetch: an
// unmoved main is read once a night, and a commit that lands later in the day
// waits for the next night's hour.
func TestTheHomesNightlyAsksOnceANightWhetherMainMoved(t *testing.T) {
	n := newHomesNight(t)
	n.kept(`{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":true}`)
	n.heads.SetHead("/rigs/lampas", "abc")
	for range 5 {
		n.pass()
		n.clock = n.clock.Add(time.Second)
	}
	if n.heads.reads != 1 {
		t.Errorf("main's head was read %d times in five passes of one night, want once", n.heads.reads)
	}
	n.heads.SetHead("/rigs/lampas", "def")
	n.clock = n.clock.Add(7 * time.Hour)
	n.pass()
	if n.ran != 0 {
		t.Errorf("a commit of the afternoon started the night's suite the same day")
	}
}

func TestAHostThatIsNotTheHomeReadsNoHeadForTheNightly(t *testing.T) {
	n := newHomesNight(t)
	n.home = false
	n.kept(`{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":true}`)
	n.heads.SetHead("/rigs/lampas", "abc")
	n.pass()
	if n.heads.reads != 0 || n.ran != 0 {
		t.Errorf("a host that is not the home read the head %d times and ran %d suites", n.heads.reads, n.ran)
	}
}

func TestTheHomeDoesNotStepInForASuiteHostWhileMainIsUnmoved(t *testing.T) {
	n := newHomesNight(t)
	n.rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEvery: 4 * time.Hour, SuiteHost: "desktop"})
	n.kept(`{"sha":"abc","started":"2026-10-20T02:00:00Z","passed":true}`)
	n.heads.SetHead("/rigs/lampas", "abc")
	n.pass()
	if n.ran != 0 {
		t.Error("the home ran the suite of a rig whose suite host is only quiet because main has not moved")
	}
}

// The follower makes a pass every second and each read of a head is a fetch: a
// suite host whose main has not moved asks again after a minute, not on the next
// pass, and a commit that lands is still run within that minute (mw-svhwiaj.62).
func TestTheSuiteHostReadsAnUnmovedMainAtMostOnceAMinute(t *testing.T) {
	for name, head := range map[string]string{"an unmoved main": "abc", "a head that cannot be read": ""} {
		t.Run(name, func(t *testing.T) {
			n := newHomesNight(t)
			n.rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEvery: 4 * time.Hour, SuiteHost: "laptop"})
			n.kept(`{"sha":"abc","started":"2026-10-20T08:00:00Z","passed":true}`)
			if head != "" {
				n.heads.SetHead("/rigs/lampas", head)
			}
			for range 180 {
				n.pass()
				n.clock = n.clock.Add(time.Second)
			}
			if n.heads.reads != 3 || n.ran != 0 {
				t.Fatalf("in three minutes of passes main's head was read %d times and the suite ran %d times, want 3 reads and no run", n.heads.reads, n.ran)
			}
			n.heads.SetHead("/rigs/lampas", "def")
			n.pass()
			if n.ran != 1 {
				t.Fatalf("a commit that landed was not run a minute after the last read: %d runs", n.ran)
			}
		})
	}
}

// aRound is the home's nightly round of 2026-12-28 at 09:00 UTC over several
// rigs, each with nightly_suite and no suite host, and the suites it ran.
type aRound struct {
	t       *testing.T
	records *apptest.FakeSuiteRecords
	rules   *apptest.FakeEpicRules
	rigs    map[string]string
	ran     []string
	// during, when set, is called as each suite runs, after its rig is noted.
	during func(rig string)
}

func newRound(t *testing.T, rigs ...string) *aRound {
	t.Helper()
	r := &aRound{t: t, records: &apptest.FakeSuiteRecords{}, rules: apptest.NewFakeEpicRules(), rigs: map[string]string{}}
	for _, name := range rigs {
		r.rigs[name] = "/rigs/" + name
		r.rules.Require(name, domain.EpicRequirements{NightlySuite: true})
	}
	return r
}

// ranOn keeps a passing result of rig that began at 08:00 UTC of day.
func (r *aRound) ranOn(rig, day string) {
	r.t.Helper()
	result := `{"sha":"abc","started":"` + day + `T08:00:00Z","passed":true}`
	if _, err := r.records.PutSuiteFile(context.Background(), rig, day+".json", result); err != nil {
		r.t.Fatal(err)
	}
}

// follower is a NightlySuite as a follower just started holds it: nothing tried.
// Each suite it runs keeps its result of the day.
func (r *aRound) follower() *application.NightlySuite {
	return &application.NightlySuite{
		Hour: 8, Rigs: r.rigs, Host: "laptop", Rules: r.rules, History: r.records,
		Home: func(context.Context) (bool, error) { return true, nil },
		Run: func(_ context.Context, rig string) error {
			r.ran = append(r.ran, rig)
			r.ranOn(rig, "2026-12-28")
			if r.during != nil {
				r.during(rig)
			}
			return nil
		},
		Now: func() time.Time { return time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC) },
	}
}

// The round ran in name order, so the rigs at the end of the alphabet never had
// a turn: the rig that has waited longest goes first (mw-gq6.2416).
func TestTheNightlyRoundRunsTheRigThatHasWaitedLongestFirst(t *testing.T) {
	r := newRound(t, "a", "b", "c")
	r.ranOn("a", "2026-12-27")
	r.ranOn("b", "2026-12-25")
	mustDo(t, r.follower().Job().Run(context.Background()))
	if want := []string{"c", "b", "a"}; !reflect.DeepEqual(r.ran, want) {
		t.Fatalf("the round ran %v, want %v", r.ran, want)
	}
}

func TestTheNightlyRoundRunsRigsThatHaveNeverRunInNameOrder(t *testing.T) {
	r := newRound(t, "a", "whisper-hid", "learn-kit")
	r.ranOn("a", "2026-12-27")
	mustDo(t, r.follower().Job().Run(context.Background()))
	if want := []string{"learn-kit", "whisper-hid", "a"}; !reflect.DeepEqual(r.ran, want) {
		t.Fatalf("the round ran %v, want %v", r.ran, want)
	}
}

// A restart ends the pass; the next one goes on with whoever has waited longest
// (mw-gq6.2416).
func TestARestartedFollowerGoesOnWithTheRigsNotYetRun(t *testing.T) {
	r := newRound(t, "bsv-kit", "cairn", "learn-kit", "voice-kit")
	r.ranOn("bsv-kit", "2026-12-26")
	r.ranOn("cairn", "2026-12-27")
	r.ranOn("learn-kit", "2026-12-25")
	ctx, restart := context.WithCancel(context.Background())
	r.during = func(string) { restart() }
	_ = r.follower().Job().Run(ctx) // the pass is ended after its first rig
	if want := []string{"voice-kit"}; !reflect.DeepEqual(r.ran, want) {
		t.Fatalf("the first pass ran %v, want %v", r.ran, want)
	}
	r.ran, r.during = nil, nil
	mustDo(t, r.follower().Job().Run(context.Background()))
	if want := []string{"learn-kit", "bsv-kit", "cairn"}; !reflect.DeepEqual(r.ran, want) {
		t.Fatalf("the pass after the restart ran %v, want %v", r.ran, want)
	}
}

// A run lives apart from the follower: the pass after a restart takes it up
// before it begins another rig's, however long that one has waited, else two
// suites run side by side (mw-gq6.2416).
func TestARestartedFollowerTakesUpTheRunUnderWayBeforeItBeginsAnother(t *testing.T) {
	r := newRound(t, "bsv-kit", "lampas")
	r.ranOn("lampas", "2026-12-27")
	processes := &apptest.FakeSuiteProcesses{}
	mustDo(t, processes.Begin(context.Background(), "lampas")) // by the follower before
	suite := r.follower()
	suite.UnderWay = processes.UnderWay
	suite.Run = func(ctx context.Context, rig string) error {
		if rig != "lampas" && processes.UnderWay(ctx, "lampas") {
			t.Errorf("the suite of %s was begun while lampas's was under way", rig)
		}
		r.ran = append(r.ran, rig)
		mustDo(t, processes.Begin(ctx, rig)) // takes up the one running
		mustDo(t, processes.End(rig, nil))
		return processes.Wait(ctx, rig)
	}
	mustDo(t, suite.Job().Run(context.Background()))
	if want := []string{"lampas", "bsv-kit"}; !reflect.DeepEqual(r.ran, want) {
		t.Fatalf("the pass after the restart ran %v, want %v", r.ran, want)
	}
	if n := processes.Begun("lampas"); n != 1 {
		t.Errorf("the suite of lampas was begun %d times, want once", n)
	}
}
