package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-svhwiaj.5: the first ten short landings of a rig are checked by the whole
// suite on the commit that landed, with nothing held for it.

var shadowNow = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

// aShortLanding is the line of batch number of lampas, landed on its short gate.
func aShortLanding(number int) application.BatchMetric {
	return application.BatchMetric{Kind: application.BatchKind, Rig: "lampas", Host: "laptop", Batch: number,
		At: shadowNow.Add(-24*time.Hour + time.Duration(number)*time.Minute), Outcome: application.BatchGreen,
		GateRuns: 2, GateMinutes: 8, GateKind: "related", Commit: fmt.Sprintf("commit%d", number), IDs: []string{fmt.Sprintf("mw-l.%d", number)}}
}

// aShadowedHome is the home with [shadow_suite] lampas = 10: the follower's job,
// and mw suite lampas --shadow as the job runs it.
type aShadowedHome struct {
	t       *testing.T
	metrics *apptest.FakeBatchMetrics
	tracker *apptest.FakeTracker
	mailbox *apptest.FakeMailbox
	rules   *apptest.FakeEpicRules
	records *apptest.FakeSuiteRecords
	trees   *apptest.FakeSuiteTrees
	heads   *apptest.FakeRigHeads
	runner  application.SuiteRunner
	first   map[string]int
	home    bool
	now     time.Time
	ran     []string
	hereErr error
	jobs    *application.ShadowSuites
	// answers are what each command line says; one not named passes.
	answers map[string]application.Checked
}

func newShadowedHome(t *testing.T) *aShadowedHome {
	t.Helper()
	h := &aShadowedHome{t: t, metrics: &apptest.FakeBatchMetrics{}, tracker: apptest.NewFakeTracker(), mailbox: apptest.NewFakeMailbox(),
		rules: apptest.NewFakeEpicRules(), records: &apptest.FakeSuiteRecords{}, trees: &apptest.FakeSuiteTrees{},
		heads: apptest.NewFakeRigHeads(), first: map[string]int{"lampas": 10}, home: true, now: shadowNow,
		answers: map[string]application.Checked{}}
	h.tracker.AddEpic("mw-suite", domain.Path{Rig: "lampas", Branch: "main"})
	h.rules.Require("lampas", domain.EpicRequirements{SuiteEpic: "mw-suite"})
	h.heads.SetHead("/rigs/lampas", "mainshead")
	h.runner = &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
		h.now = h.now.Add(time.Minute)
		if answer, ok := h.answers[command]; ok {
			return answer, nil
		}
		return application.Checked{Passed: true, Output: "ok\n"}, nil
	}}
	h.jobs = h.follower()
	return h
}

// follower is the job as a follower just started has it.
func (h *aShadowedHome) follower() *application.ShadowSuites {
	return &application.ShadowSuites{
		First:   func() (map[string]int, error) { return h.first, nil },
		Batches: h.metrics, Records: h.metrics, Mailbox: h.mailbox, Host: "laptop",
		Home: func(context.Context) (bool, error) { return h.home, nil },
		Here: func(ctx context.Context, rig string, batch application.BatchMetric) error {
			h.ran = append(h.ran, fmt.Sprintf("%s %d %s", rig, batch.Batch, batch.Commit))
			if h.hereErr != nil {
				return h.hereErr
			}
			_, err := h.shadow().Run(ctx, rig, batch)
			return err
		},
		Now: func() time.Time { return h.now },
	}
}

func (h *aShadowedHome) shadow() application.ShadowSuite {
	return application.ShadowSuite{
		Suite: application.Suite{
			Trees: h.trees, Heads: h.heads, Runner: h.runner, Records: h.records, Host: "laptop",
			Rigs: map[string]string{"lampas": "/rigs/lampas"}, Tests: map[string]string{"lampas": "npm ci && npm test"},
			ChangedSpecs: map[string]string{"lampas": "npx playwright test {specs}"},
			Now:          func() time.Time { return h.now },
		},
		Records: h.metrics, Tracker: h.tracker, Rules: h.rules, Mailbox: h.mailbox,
	}
}

func (h *aShadowedHome) landed(batches ...application.BatchMetric) {
	h.t.Helper()
	for _, batch := range batches {
		h.heads.AddCommit("/rigs/lampas", batch.Commit)
		mustDo(h.t, h.metrics.AppendBatch(context.Background(), batch))
	}
}

// pass is what the follower does at one look: the job's probe, and its run when it
// says there is one to make.
func (h *aShadowedHome) pass() error {
	h.t.Helper()
	job := h.jobs.Job()
	if _, due := job.Probe(context.Background()); !due {
		return nil
	}
	return job.Run(context.Background())
}

func (h *aShadowedHome) passes(n int) {
	h.t.Helper()
	for range n {
		mustDo(h.t, h.pass())
	}
}

func (h *aShadowedHome) runs() []application.ShadowRecord {
	h.t.Helper()
	all, err := h.metrics.Shadows(context.Background())
	mustDo(h.t, err)
	var runs []application.ShadowRecord
	for _, record := range all {
		if record.Kind == application.ShadowKind {
			runs = append(runs, record)
		}
	}
	return runs
}

func (h *aShadowedHome) mails() []application.Message {
	h.t.Helper()
	inbox, err := h.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(h.t, err)
	return inbox
}

func (h *aShadowedHome) mailSaying(subject string) (application.Message, bool) {
	h.t.Helper()
	for _, mail := range h.mails() {
		if strings.Contains(mail.Subject, subject) {
			return mail, true
		}
	}
	return application.Message{}, false
}

// failing is vitest's word on files that failed.
func failing(files ...string) application.Checked {
	var b strings.Builder
	for _, file := range files {
		fmt.Fprintf(&b, " FAIL  %s > adds up\nAssertionError: expected 1 to be 2\n\n", file)
	}
	return application.Checked{Output: b.String()}
}

const wholeLine = "npm ci && npm test"

// failsInTheWholeRun makes files fail in the whole run, and alone too when alone.
func (h *aShadowedHome) failsInTheWholeRun(alone bool, files ...string) {
	h.answers = map[string]application.Checked{wholeLine: failing(files...)}
	if alone {
		for _, file := range files {
			h.answers["npm test -- "+file] = failing(file)
		}
	}
}

func TestALandedShortBatchIsCheckedOnceByTheWholeSuiteOnItsCommit(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	h.passes(3)

	if want := []string{"lampas 556 commit556"}; !reflect.DeepEqual(h.ran, want) {
		t.Fatalf("expected one shadow run of the batch, got %v", h.ran)
	}
	trees := h.trees.Added()
	if len(trees) != 1 || trees[0].Commit != "commit556" || h.trees.Live() != 0 {
		t.Errorf("expected one worktree, at the landed commit and taken away after, got %+v (%d left)", trees, h.trees.Live())
	}
	runs := h.runs()
	if len(runs) != 1 {
		t.Fatalf("expected one record, got %+v", runs)
	}
	got := runs[0]
	if got.Batch != 556 || got.Commit != "commit556" || got.ShortMinutes != 4 || got.WholeMinutes != 1 || len(got.Misses)+len(got.FalseAlarms)+len(got.NotTold) != 0 {
		t.Errorf("expected batch 556 at its commit, 4 minutes a short run and 1 whole, nothing failed, got %+v", got)
	}
	if n := len(h.mails()); n != 0 {
		t.Errorf("expected no mail for a run that found nothing, got %d", n)
	}
	// The day's result and mw status's SUITE line are of main, not of this commit.
	if _, kept, _ := h.records.LatestSuite(context.Background(), "lampas"); kept {
		t.Error("the shadow run kept a day's result, which the nightly suite takes for main's")
	}
	// The changed specs ran in the landing itself.
	if ran := h.runner.(*apptest.FakeSuiteRunner).Ran(); len(ran) != 1 || ran[0].Command != wholeLine {
		t.Errorf("expected the whole [tests] line and nothing else, got %+v", ran)
	}
}

func TestABatchOnItsWholeGateAndOneHeldStartNoShadowRun(t *testing.T) {
	h := newShadowedHome(t)
	whole, held, old := aShortLanding(1), aShortLanding(2), aShortLanding(3)
	whole.GateKind = "whole"
	held.Outcome = application.BatchHeld
	old.Commit = "" // a line kept before the batch's line named its commit
	h.landed(whole, held)
	mustDo(t, h.metrics.AppendBatch(context.Background(), old))
	h.passes(2)
	if len(h.ran) != 0 {
		t.Fatalf("expected no shadow run, got %v", h.ran)
	}
}

func TestTheEleventhShortLandingStartsNoShadowRunAndTheMailAfterTheTenthHasTheTable(t *testing.T) {
	h := newShadowedHome(t)
	for n := 1; n <= 9; n++ {
		h.landed(aShortLanding(n))
	}
	h.passes(3)
	h.failsInTheWholeRun(false, "tests/unit/clock.test.ts")
	h.passes(1)
	h.answers = nil
	h.failsInTheWholeRun(true, "tests/unit/missed.test.ts")
	h.passes(1)
	h.answers = nil
	h.passes(6)
	if len(h.ran) != 9 || len(h.runs()) != 9 {
		t.Fatalf("expected nine runs, got %v", h.ran)
	}
	if _, told := h.mailSaying("done"); told {
		t.Fatal("the table was mailed before the tenth")
	}
	h.landed(aShortLanding(10), aShortLanding(11))
	h.jobs = h.follower() // a follower started since reads it all off the records
	h.passes(4)

	if len(h.ran) != 10 || h.ran[9] != "lampas 10 commit10" {
		t.Fatalf("expected ten runs, the last of batch 10, got %v", h.ran)
	}
	mail, told := h.mailSaying("Shadow runs of lampas done: 10 short landings")
	if !told {
		t.Fatalf("expected the mail after the tenth, got %+v", h.mails())
	}
	said := strings.Join(strings.Fields(mail.Body), " ")
	for _, want := range []string{
		"batch commit short min whole min real misses false alarms",
		"4 commit4 4.0 1.0 0 1",
		"5 commit5 4.0 1.0 1 0",
		"10 commit10 4.0 1.0 0 0",
		"Mean short 4.0 min, mean whole 1.0 min over 10 runs; 1 real miss, 1 false alarm.",
		"batch 4 false alarm tests/unit/clock.test.ts",
		"batch 5 real miss tests/unit/missed.test.ts mw-suite.1",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the mail does not say %q:\n%s", want, mail.Body)
		}
	}
	mailed := len(h.mails())
	h.jobs = h.follower()
	h.passes(2)
	if len(h.mails()) != mailed {
		t.Error("the table was mailed twice")
	}
}

func TestAFailureThatPassesAloneIsAFalseAlarmAndNothingIsFiled(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	h.failsInTheWholeRun(false, "tests/unit/clock.test.ts")
	h.passes(1)

	runs := h.runs()
	if len(runs) != 1 || len(runs[0].Misses) != 0 || len(runs[0].FalseAlarms) != 1 || runs[0].FalseAlarms[0].File != "tests/unit/clock.test.ts" {
		t.Fatalf("expected one false alarm and no real miss, got %+v", runs)
	}
	epic, err := h.tracker.ShowEpic(context.Background(), "mw-suite")
	mustDo(t, err)
	if len(epic.Stories) != 0 || len(h.mails()) != 0 {
		t.Errorf("expected no bug and no mail, got %+v and %+v", epic.Stories, h.mails())
	}
}

func TestAFailureThatFailsAgainAloneIsARealMissWithAHeldBugAndAMail(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	h.failsInTheWholeRun(true, "tests/unit/missed.test.ts")
	h.passes(1)

	runs := h.runs()
	if len(runs) != 1 || len(runs[0].Misses) != 1 || len(runs[0].FalseAlarms) != 0 || runs[0].Misses[0].Bug != "mw-suite.1" {
		t.Fatalf("expected one real miss on its bug, got %+v", runs)
	}
	if runs[0].WholeMinutes != 1 {
		t.Errorf("expected the whole run's minutes without the run alone, got %v", runs[0].WholeMinutes)
	}
	bug, err := h.tracker.ShowStory(context.Background(), "mw-suite.1")
	mustDo(t, err)
	if bug.Status != apptest.StatusDeferred || !strings.HasPrefix(bug.Story.Title, "[bug] ") ||
		!strings.Contains(bug.Story.Title, "tests/unit/missed.test.ts") || !strings.Contains(bug.Story.Title, "batch 556") {
		t.Errorf("expected a held [bug] naming the test and the batch, got %q, %s", bug.Story.Title, bug.Status)
	}
	mail, told := h.mailSaying("Short gate of lampas missed 1: batch 556")
	if !told || !strings.Contains(mail.Body, "mw-suite.1  tests/unit/missed.test.ts") || !strings.Contains(mail.Body, "smoke list, which every short gate runs: tests/unit/missed.test.ts") {
		t.Errorf("expected a mail with the bug and the file for the smoke list, got %+v", h.mails())
	}
}

func TestARunAloneThatSaysNothingIsNeitherAMissNorAFalseAlarm(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	h.failsInTheWholeRun(false, "tests/unit/data.test.ts")
	h.answers["npm test -- tests/unit/data.test.ts"] = application.Checked{Passed: true, Output: "Tests  3 passed | 2 skipped (5)\n"}
	h.passes(1)
	runs := h.runs()
	if len(runs) != 1 || len(runs[0].Misses)+len(runs[0].FalseAlarms) != 0 || len(runs[0].NotTold) != 1 || runs[0].NotTold[0].Why == "" {
		t.Fatalf("expected the file not told either way, with why, got %+v", runs)
	}
}

func TestOneFaultLeftOnMainIsOneMissHoweverManyBatchesLandOnIt(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556), aShortLanding(557))
	h.failsInTheWholeRun(true, "tests/unit/missed.test.ts")
	h.passes(3)
	runs := h.runs()
	if len(runs) != 2 || len(runs[0].Misses) != 1 || len(runs[1].Misses) != 0 || len(runs[1].Known) != 1 {
		t.Fatalf("expected the second batch's failure known already, got %+v", runs)
	}
	if off := application.ShortGatesOff(runs); len(off) != 0 {
		t.Errorf("one fault put the rig back on its whole gate: %+v", off)
	}
}

func TestAFaultWithABugOlderThanTheBatchIsNotItsMiss(t *testing.T) {
	h := newShadowedHome(t)
	batch := aShortLanding(556)
	h.landed(batch)
	h.tracker.AddStory("mw-suite", domain.Story{ID: "mw-suite.7", Title: "[bug] lampas main: tests/unit/old.test.ts fails on main"})
	mustDo(t, h.tracker.SetLabels("mw-suite.7", application.LabelBug, application.LabelSuite))
	mustDo(t, h.tracker.SetCreated("mw-suite.7", batch.At.Add(-time.Hour)))
	h.failsInTheWholeRun(true, "tests/unit/old.test.ts")
	h.passes(1)
	runs := h.runs()
	if len(runs) != 1 || len(runs[0].Misses) != 0 || len(runs[0].Known) != 1 || runs[0].Known[0].Bug != "mw-suite.7" {
		t.Fatalf("expected the failure known on mw-suite.7, got %+v", runs)
	}
}

func TestTheSecondRealMissPutsTheRigOnItsWholeGateUntilItIsCleared(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556), aShortLanding(557), aShortLanding(558))
	h.failsInTheWholeRun(true, "tests/unit/one.test.ts")
	h.passes(1)
	lines, _ := h.metrics.Shadows(context.Background())
	if off := application.ShortGatesOff(lines); len(off) != 0 {
		t.Fatalf("one real miss put the rig on its whole gate: %+v", off)
	}
	h.failsInTheWholeRun(true, "tests/unit/two.test.ts")
	h.passes(4)

	lines, _ = h.metrics.Shadows(context.Background())
	off := application.ShortGatesOff(lines)
	if len(off) != 1 || off[0].Rig != "lampas" || !reflect.DeepEqual(off[0].Batches, []string{"556", "557"}) {
		t.Fatalf("expected lampas off its short gate for batches 556 and 557, got %+v", off)
	}
	if len(h.ran) != 2 {
		t.Errorf("expected no more shadow runs once it is off, got %v", h.ran)
	}
	mail, told := h.mailSaying("Short gate off: lampas lands on its whole gate again")
	if !told || !strings.Contains(mail.Body, "mw suite lampas --shadow-clear") {
		t.Fatalf("expected the mail that says so, with the command, got %+v", h.mails())
	}
	mailed := len(h.mails())
	h.jobs = h.follower()
	h.passes(2)
	if len(h.mails()) != mailed {
		t.Error("the Mayor was mailed of it twice")
	}

	printed := h.status(t)
	if strings.Count(printed, "SHORT GATE OFF") != 1 || !strings.Contains(printed, "lampas: whole gate until cleared: 2 real misses (batches 556, 557); clear: mw suite lampas --shadow-clear\n") {
		t.Errorf("expected mw status to say so in one line with the command, got:\n%s", printed)
	}

	h.now = h.now.Add(time.Minute)
	mustDo(t, application.ClearShadows(context.Background(), h.metrics, nil, "laptop", "lampas", h.now))
	lines, _ = h.metrics.Shadows(context.Background())
	if off := application.ShortGatesOff(lines); len(off) != 0 {
		t.Errorf("expected the clear to put it back on its short gate, got %+v", off)
	}
	if printed := h.status(t); strings.Contains(printed, "SHORT GATE OFF") {
		t.Errorf("mw status still says it after the clear:\n%s", printed)
	}
	// What landed before the clear is done with; the next short landing is the first again.
	h.answers = nil
	h.passes(1)
	next := aShortLanding(559)
	next.At = h.now.Add(time.Minute)
	h.landed(next)
	h.passes(2)
	if len(h.ran) != 3 || h.ran[2] != "lampas 559 commit559" {
		t.Errorf("expected only the short landing after the clear checked, got %v", h.ran)
	}
}

func (h *aShadowedHome) status(t *testing.T) string {
	t.Helper()
	report, err := application.Status{Tracker: h.tracker, Notes: h.tracker, Batches: h.metrics, Host: "laptop", Seat: "builder",
		Now: func() time.Time { return h.now }}.Run(context.Background())
	mustDo(t, err)
	return report.String()
}

func TestWithTheKeyDeletedOrOffTheHomeNothingRuns(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	h.first = nil
	h.passes(2)
	h.first, h.home = map[string]int{"lampas": 10}, false
	h.passes(2)
	if len(h.ran) != 0 {
		t.Fatalf("expected no run, got %v", h.ran)
	}
}

func TestAShadowRunThatCouldNotBeMadeIsTriedAgainAndGivenUpAfterThreeDays(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(1), aShortLanding(2))
	h.hereErr = errors.New("npm ci could not be run")
	if h.pass() == nil {
		t.Fatal("expected the job to say the run failed")
	}
	if h.pass() == nil || len(h.ran) != 2 || h.ran[1] != "lampas 2 commit2" {
		t.Fatalf("expected the next batch tried and the first left for an hour, got %v", h.ran)
	}
	h.passes(1)
	if len(h.ran) != 2 || len(h.runs()) != 0 {
		t.Fatalf("expected nothing tried again within the hour, got %v", h.ran)
	}
	h.now = h.now.Add(application.ShadowGiveUpAfter)
	if h.pass() == nil {
		t.Fatal("expected the job to say the run failed")
	}
	if runs := h.runs(); len(runs) != 1 || runs[0].Batch != 1 || runs[0].NotRun != "npm ci could not be run" {
		t.Fatalf("expected batch 1 given up with why, got %+v", runs)
	}
}

func TestABusyHomesShadowRunGoesToAHostWithRoomAndComesBackWhenThatHostCannot(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(1))
	var there []string
	var thereErr error
	elsewhere := func() {
		h.jobs.Where = application.NightlyPlace{Host: "laptop", Load: &apptest.FakeHostLoad{Reading: busyHome()},
			Elsewhere: &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{free("cloud9", 1)}}}
		h.jobs.There = func(_ context.Context, host, rig string, batch application.BatchMetric) error {
			there = append(there, fmt.Sprintf("%s %s %d", host, rig, batch.Batch))
			return thereErr
		}
	}
	elsewhere()
	h.passes(2)
	if !reflect.DeepEqual(there, []string{"cloud9 lampas 1"}) || len(h.ran) != 0 {
		t.Fatalf("expected one run, on the box, got %v there and %v here", there, h.ran)
	}
	thereErr = errors.New("unknown flag: --shadow")
	h.landed(aShortLanding(2))
	h.passes(1)
	if len(there) != 2 || !reflect.DeepEqual(h.ran, []string{"lampas 2 commit2"}) {
		t.Fatalf("expected the run made here when the box could not, got %v there and %v here", there, h.ran)
	}
}

func TestAShadowRunWaitingOnAnotherHostMovesWhenAThirdHasRoom(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(1))
	elsewhere := &apptest.FakeNightlyElsewhere{RoomsAt: takenAfterwards("cloud9", "cloud14")}
	waits := waitsThere(elsewhere, "cloud9")
	var there []string
	h.jobs.Where = application.NightlyPlace{Host: "laptop", Load: &apptest.FakeHostLoad{Reading: busyHome()},
		Elsewhere: elsewhere, HandOnEvery: time.Millisecond}
	h.jobs.There = func(ctx context.Context, host, rig string, batch application.BatchMetric) error {
		there = append(there, fmt.Sprintf("%s %s %d", host, rig, batch.Batch))
		return waits(ctx, host, application.NightlyShadowKind, rig)
	}
	h.passes(1)
	if want := []string{"cloud9 lampas 1", "cloud14 lampas 1"}; !reflect.DeepEqual(there, want) || len(h.ran) != 0 {
		t.Fatalf("expected the run moved from cloud9 to cloud14, got %v there and %v here", there, h.ran)
	}
}

// aRunnerThatHangsOnce hangs on the first run of the line hangs until its context
// ends, as an endless test run would, and passes everything after.
type aRunnerThatHangsOnce struct {
	hangs   string
	started chan struct{}
	hung    bool
	ran     []string
}

func (r *aRunnerThatHangsOnce) RunLine(ctx context.Context, _, _, command string) (application.Checked, error) {
	r.ran = append(r.ran, command)
	if command == r.hangs && !r.hung {
		r.hung = true
		close(r.started)
		<-ctx.Done()
		return application.Checked{Command: command, Output: "signal: terminated\n"}, nil
	}
	return application.Checked{Command: command, Passed: true, Output: "ok\n"}, nil
}

// mw-gq6.2154: a test reads the fake's lines while the shadow run it started is
// still writing them; only -race sees a method that takes no lock.
func TestTheFakeBatchMetricsIsReadWhileItIsWritten(t *testing.T) {
	ctx := context.Background()
	metrics := &apptest.FakeBatchMetrics{}
	done := make(chan error, 1)
	go func() {
		done <- errors.Join(metrics.AppendBatch(ctx, aShortLanding(1)), metrics.AppendShadow(ctx, application.ShadowRecord{}))
	}()
	metrics.All()
	_, batchesErr := metrics.Batches(ctx)
	_, shadowsErr := metrics.Shadows(ctx)
	mustDo(t, errors.Join(batchesErr, shadowsErr, hangguard.Wait(t, "the writes to end", done)))
}

func TestTheNextBatchsGateDoesNotWaitForAShadowRun(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(556))
	runner := &aRunnerThatHangsOnce{hangs: "part two", started: make(chan struct{})}
	h.runner = runner
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	shadow := h.shadow()
	shadow.Suite.GateLock, shadow.Suite.GateYieldPoll = gate, 5*time.Millisecond
	shadow.Suite.Parts = partsOfTheRig{"lampas": {{Name: "one", Command: "part one"}, {Name: "two", Command: "part two"}}}
	type ended struct {
		record application.ShadowRecord
		err    error
	}
	done := make(chan ended, 1)
	go func() {
		record, err := shadow.Run(context.Background(), "lampas", aShortLanding(556))
		done <- ended{record, err}
	}()
	hangguard.Wait(t, "the shadow run to begin its second part", runner.started)

	turn := hangguard.Call(t, "the next batch's gate to take the lock from a shadow run whose tests never end", func() application.GateTurn {
		turn, err := gate.Take(application.WithQueuePrecedence(context.Background()), "batch 557 of lampas", nil)
		if err != nil {
			t.Error(err)
		}
		return turn
	})
	if got := len(h.runs()); got != 0 {
		t.Errorf("the shadow run kept a record of a run it had not ended: %d", got)
	}
	turn.Holding.Release(context.Background())

	end := hangguard.Wait(t, "the shadow run to end after the gate", done)
	if end.err != nil || len(end.record.NotTold)+len(end.record.Misses)+len(end.record.FalseAlarms) != 0 {
		t.Fatalf("expected the ended part run again and the whole passed, got %+v, %v", end.record, end.err)
	}
	if want := []string{"part one", "part two", "part two"}; !reflect.DeepEqual(runner.ran, want) {
		t.Errorf("expected only the ended part run again, ran %v", runner.ran)
	}
}

func TestAShadowRunRunsThePartsAfterOneThatFailed(t *testing.T) {
	h := newShadowedHome(t)
	batch := aShortLanding(556)
	h.landed(batch)
	h.answers = map[string]application.Checked{
		"part one":                              failing("tests/unit/clock.test.ts"),
		"part two":                              failing("tests/unit/missed.test.ts"),
		"npm test -- tests/unit/missed.test.ts": failing("tests/unit/missed.test.ts"),
	}
	shadow := h.shadow()
	shadow.Suite.Parts = partsOfTheRig{"lampas": {{Name: "one", Command: "part one"}, {Name: "two", Command: "part two"}}}
	record, err := shadow.Run(context.Background(), "lampas", batch)
	mustDo(t, err)
	if len(record.FalseAlarms) != 1 || len(record.Misses) != 1 || record.Misses[0].File != "tests/unit/missed.test.ts" || record.WholeMinutes != 2 {
		t.Fatalf("expected what each part failed, over the 2 minutes of both, got %+v", record)
	}
}

func TestALandedBatchsLineNamesItsCommitAndAHeldOnesNone(t *testing.T) {
	report := application.BatchReport{Rig: "lampas", Number: 3, Commit: "abc", Landed: true}
	if got := report.Metric(shadowNow).Commit; got != "abc" {
		t.Errorf("a landed batch's line names the commit %q", got)
	}
	report.Landed = false
	if got := report.Metric(shadowNow).Commit; got != "" {
		t.Errorf("a held batch's line names the commit %q", got)
	}
}

// mw-svhwiaj.26: a shadow run gives way to every close-out and loses the part it
// was in, so a rig may split it finer than its gate ([shadow_parts.<rig>]).
func TestAShadowRunUsesItsOwnParts(t *testing.T) {
	gate := partsOfTheRig{"lampas": {{Name: "one", Command: "gate one"}, {Name: "two", Command: "gate two"}}}
	own := []application.GatePart{{Name: "one", Command: "shadow one"}, {Name: "two", Command: "shadow two"}, {Name: "three", Command: "shadow three"}}
	for name, test := range map[string]struct {
		split application.SuiteParts
		want  []string
	}{
		"a shadow split":               {partsOfTheRig{"lampas": own}, []string{"shadow one", "shadow two", "shadow three"}},
		"no shadow split":              {nil, []string{"gate one", "gate two"}},
		"a split of another rig alone": {partsOfTheRig{"postern": own}, []string{"gate one", "gate two"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newShadowedHome(t)
			batch := aShortLanding(556)
			h.landed(batch)
			var ran []string
			h.runner = &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
				ran = append(ran, command)
				return application.Checked{Passed: true, Output: "ok\n"}, nil
			}}
			shadow := h.shadow()
			shadow.Suite.Parts, shadow.Parts = gate, test.split
			_, err := shadow.Run(context.Background(), "lampas", batch)
			mustDo(t, err)
			if !reflect.DeepEqual(ran, test.want) {
				t.Errorf("the shadow run ran %v, want %v", ran, test.want)
			}
		})
	}
}

func TestAShadowPartThatPassedIsNotRunAgainAfterACut(t *testing.T) {
	h := newShadowedHome(t)
	batch := aShortLanding(556)
	h.landed(batch)
	runner := &aRunnerThatHangsOnce{hangs: "shadow two", started: make(chan struct{})}
	h.runner = runner
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	shadow := h.shadow()
	shadow.Suite.GateLock, shadow.Suite.GateYieldPoll = gate, 5*time.Millisecond
	shadow.Suite.Parts = partsOfTheRig{"lampas": {{Name: "one", Command: "gate one"}, {Name: "two", Command: "gate two"}}}
	shadow.Parts = partsOfTheRig{"lampas": {{Name: "one", Command: "shadow one"}, {Name: "two", Command: "shadow two"}, {Name: "three", Command: "shadow three"}}}
	done := make(chan error, 1)
	go func() {
		_, err := shadow.Run(context.Background(), "lampas", batch)
		done <- err
	}()
	hangguard.Wait(t, "the shadow run to begin its second part", runner.started)

	// A close-out queues: the part in hand is cut for it, at once.
	turn := hangguard.Call(t, "a close-out to take the lock from the shadow run", func() application.GateTurn {
		turn, err := gate.Take(application.WithQueuePrecedence(context.Background()), "batch 557 of lampas", nil)
		if err != nil {
			t.Error(err)
		}
		return turn
	})
	turn.Holding.Release(context.Background())

	mustDo(t, hangguard.Wait(t, "the shadow run to end after the close-out", done))
	if want := []string{"shadow one", "shadow two", "shadow two", "shadow three"}; !reflect.DeepEqual(runner.ran, want) {
		t.Errorf("expected only the cut part run again, ran %v, want %v", runner.ran, want)
	}
}

// mw-svhwiaj.34: a shadow run's `npm ci` was ended for every gate that came and
// run again from the start, so a busy host's run gave up before a test had run.

const installPart = "npm ci --no-audit --no-fund"

// installAndTests is a rig split into its install and its tests.
var installAndTests = partsOfTheRig{"lampas": {{Name: "install", Command: installPart}, {Name: "tests", Command: "part two"}}}

// aRunnerWithGates queues a gate for gate's lock while the install runs: one that
// takes it, and a second that waits behind the first. A test part hangs once, until
// it is ended.
type aRunnerWithGates struct {
	t     *testing.T
	gate  *hostlock.Gate
	tests aRunnerThatHangsOnce
	ran   []string
	// heldFromInstall says the gate could not take the lock while the install ran.
	heldFromInstall bool
}

func (r *aRunnerWithGates) RunLine(ctx context.Context, rig, dir, command string) (application.Checked, error) {
	r.ran = append(r.ran, command)
	if command != installPart {
		return r.tests.RunLine(ctx, rig, dir, command)
	}
	passed := application.Checked{Command: command, Passed: true, Output: "ok\n"}
	if len(r.ran) > 1 {
		return passed, nil
	}
	ended := application.Checked{Command: command, Output: "signal: terminated\n"}
	take := func(who string) chan application.GateTurn {
		took := make(chan application.GateTurn, 1)
		go func() {
			turn, err := r.gate.Take(application.WithQueuePrecedence(context.Background()), who, nil)
			if err != nil {
				r.t.Error(err)
			}
			took <- turn
		}()
		return took
	}
	release := func(took chan application.GateTurn) {
		turn := hangguard.Wait(r.t, "a gate to take the lock", took)
		turn.Holding.Release(context.Background())
	}
	first := take("batch 557 of lampas")
	var turn application.GateTurn
	select {
	case turn = <-first:
	case <-ctx.Done():
		r.heldFromInstall = true
		go release(first)
		return ended, nil
	}
	second := take("batch 558 of lampas")
	hung := hangguard.After()
	for queued := false; !queued; queued = len(r.gate.Queued()) > 0 {
		select {
		case <-hung:
			r.t.Error("the second gate never queued")
			return ended, nil
		case <-time.After(time.Millisecond): // a real-time wait: a poll of the queue's files
		}
	}
	// A watch on the line would have seen the queued gate by now.
	select {
	case <-ctx.Done():
		passed = ended
	case <-time.After(100 * time.Millisecond): // a real-time wait: nothing must happen, over many polls of a watch that must not be there
	}
	turn.Holding.Release(context.Background())
	release(second)
	return passed, nil
}

func TestAShadowRunsInstallHoldsNoGateLockAndATestPartStillGivesWay(t *testing.T) {
	h := newShadowedHome(t)
	batch := aShortLanding(556)
	h.landed(batch)
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	runner := &aRunnerWithGates{t: t, gate: gate, tests: aRunnerThatHangsOnce{hangs: "part two", started: make(chan struct{})}}
	h.runner = runner
	var out strings.Builder
	shadow := h.shadow()
	shadow.Suite.GateLock, shadow.Suite.GateYieldPoll, shadow.Suite.Out = gate, 5*time.Millisecond, &out
	shadow.Suite.Parts = installAndTests
	done := make(chan error, 1)
	go func() {
		_, err := shadow.Run(context.Background(), "lampas", batch)
		done <- err
	}()

	// A gate that queues during the test part ends it, as before.
	hangguard.Wait(t, "the shadow run to begin its tests", runner.tests.started)
	turn := hangguard.Call(t, "a gate to take the lock from the shadow run's tests", func() application.GateTurn {
		turn, err := gate.Take(application.WithQueuePrecedence(context.Background()), "batch 559 of lampas", nil)
		if err != nil {
			t.Error(err)
		}
		return turn
	})
	turn.Holding.Release(context.Background())
	mustDo(t, hangguard.Wait(t, "the shadow run to end after the gate", done))

	if runner.heldFromInstall {
		t.Error("the shadow run held the gate lock for its install")
	}
	if want := []string{installPart, "part two", "part two"}; !reflect.DeepEqual(runner.ran, want) {
		t.Errorf("expected the install run once and the ended tests again, ran %v, want %v", runner.ran, want)
	}
	if said := out.String(); strings.Contains(said, "`"+installPart+"` was ended for it") || !strings.Contains(said, "`part two` was ended for it") {
		t.Errorf("expected only the test part said ended, got:\n%s", said)
	}
}

func TestASuiteThatIsNoShadowRunHoldsTheGateLockForItsInstall(t *testing.T) {
	h := newShadowedHome(t)
	gate := hostlock.NewGate(t.TempDir())
	holders := map[string]string{}
	h.runner = &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
		holders[command] = gate.Holder()
		return application.Checked{Passed: true, Output: "ok\n"}, nil
	}}
	suite := h.shadow().Suite
	suite.GateLock, suite.Parts, suite.ChangedSpecs = gate, installAndTests, nil
	_, err := suite.Run(context.Background(), "lampas")
	mustDo(t, err)
	if !strings.Contains(holders[installPart], "suite lampas") {
		t.Errorf("expected the suite to hold the gate lock for its install, held by %q", holders[installPart])
	}
}

// mw-svhwiaj.36: a follower begun after the run of batch 2 was begun, with batch 1
// set aside by the follower before it, waits for that run and begins no run of
// batch 1 beside it: the two would share one worktree.
func TestANewFollowerWaitsForTheShadowRunStillGoingAndBeginsNoOtherOfTheRig(t *testing.T) {
	h := newShadowedHome(t)
	h.landed(aShortLanding(1), aShortLanding(2))
	alive, awaited := true, []string{}
	h.jobs.Running = func(_ context.Context, rig string) (int, bool, error) {
		return 2, alive && rig == "lampas", nil
	}
	h.jobs.Await = func(_ context.Context, rig string, batch int) error {
		awaited = append(awaited, fmt.Sprintf("%s %d", rig, batch))
		alive = false
		return nil
	}
	h.passes(1)

	if len(h.ran) != 0 {
		t.Errorf("expected no run begun while batch 2's is alive, got %v", h.ran)
	}
	if want := []string{"lampas 2"}; !reflect.DeepEqual(awaited, want) {
		t.Errorf("expected the run of batch 2 waited for, got %v", awaited)
	}

	// Once it has ended, batch 1 is begun: batch 2's record may still be on its way.
	h.passes(1)
	if want := []string{"lampas 1 commit1"}; !reflect.DeepEqual(h.ran, want) {
		t.Errorf("expected batch 1 run after batch 2's had ended, got %v", h.ran)
	}
}

// mw-svhwiaj.36: a run typed by hand beside the follower's, of the same batch,
// waits for it and then takes its record: the batch is checked once.
func TestASecondShadowRunOfTheSameBatchWaitsAndTakesTheFirstsRecord(t *testing.T) {
	h := newShadowedHome(t)
	rigDir := filepath.Join(t.TempDir(), "lampas")
	h.heads.SetHead(rigDir, "mainshead")
	h.heads.AddCommit(rigDir, "commit556")
	runner := newRunnerHeldOpen()
	h.runner = runner
	aRun := func() application.ShadowSuite {
		run := h.shadow()
		run.Suite.Rigs = map[string]string{"lampas": rigDir}
		run.Suite.Trees = heldTrees{FakeSuiteTrees: h.trees}
		run.Suite.GateYieldPoll = 5 * time.Millisecond
		return run
	}
	first, second := aRun(), aRun()
	first.Suite.Now, second.Suite.Now = nil, nil
	said := &saidWaiting{seen: make(chan struct{})}
	second.Suite.Out = said
	done := make(chan error, 2)
	run := func(s application.ShadowSuite) {
		_, err := s.Run(context.Background(), "lampas", aShortLanding(556))
		done <- err
	}
	go run(first)
	hangguard.Wait(t, "the first run to begin its tests", runner.began)
	go run(second)
	hangguard.Wait(t, "the second run to say it waits", said.seen)
	close(runner.release)
	mustDo(t, hangguard.Wait(t, "one run to end", done))
	mustDo(t, hangguard.Wait(t, "the other to end", done))

	if runs, trees := h.runs(), h.trees.Added(); len(runs) != 1 || len(trees) != 1 {
		t.Errorf("expected one record and one tree, got %+v and %+v", runs, trees)
	}
}

// mw-svhwiaj.38: a test part was ended for every gate that came, so a busy host's
// shadow run gave up after 8 with no verdict.

// aRunnerWithAGateAtEveryRun queues a gate for gate's lock during every run of a
// line. The first three runs of a line last until they are ended; a later one
// ends by itself, with the gate still queued. log has the runs and the gates'
// turns in the order they came.
type aRunnerWithAGateAtEveryRun struct {
	t    *testing.T
	gate *hostlock.Gate
	// fails are the lines whose run to the end says tests/unit/missed.test.ts
	// failed.
	fails map[string]bool
	runs  map[string]int
	gates sync.WaitGroup
	mu    sync.Mutex
	log   []string
}

func (r *aRunnerWithAGateAtEveryRun) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log = append(r.log, line)
}

func (r *aRunnerWithAGateAtEveryRun) RunLine(ctx context.Context, _, _, command string) (application.Checked, error) {
	r.runs[command]++
	run := r.runs[command]
	r.add(command)
	who := fmt.Sprintf("batch of lampas at run %d of %s", run, command)
	r.gates.Add(1)
	go func() {
		defer r.gates.Done()
		turn, err := r.gate.Take(application.WithQueuePrecedence(context.Background()), who, nil)
		if err != nil {
			r.t.Error(err)
			return
		}
		r.add("gate")
		turn.Holding.Release(context.Background())
	}()
	ended := application.Checked{Command: command, Output: "signal: terminated\n"}
	hung := hangguard.After()
	for queued := false; !queued; queued = slices.ContainsFunc(r.gate.Queued(), func(one string) bool { return strings.Contains(one, who) }) {
		select {
		case <-hung:
			r.t.Errorf("%s never queued", who)
			return ended, nil
		case <-time.After(time.Millisecond): // a real-time wait: a poll of the queue's files
		}
	}
	if run <= 3 {
		select {
		case <-ctx.Done():
		case <-hung:
			r.t.Errorf("run %d of %s was not ended for the gate", run, command)
		}
		return ended, nil
	}
	select {
	case <-ctx.Done():
		return ended, nil
	case <-time.After(100 * time.Millisecond): // a real-time wait: nothing must happen, over many polls of a watch that must not be there
	}
	if r.fails[command] {
		return failing("tests/unit/missed.test.ts"), nil
	}
	return application.Checked{Command: command, Passed: true, Output: "ok\n"}, nil
}

func TestAShadowLineThatGaveWayThreeTimesIsLetFinish(t *testing.T) {
	const alone = "npm test -- tests/unit/missed.test.ts"
	h := newShadowedHome(t)
	batch := aShortLanding(556)
	h.landed(batch)
	gate := hostlock.NewGate(t.TempDir(), hostlock.WithGatePoll(5*time.Millisecond))
	runner := &aRunnerWithAGateAtEveryRun{t: t, gate: gate, runs: map[string]int{}, fails: map[string]bool{"part two": true, alone: true}}
	h.runner = runner
	var out strings.Builder
	shadow := h.shadow()
	shadow.Suite.GateLock, shadow.Suite.GateYieldPoll, shadow.Suite.Out = gate, 5*time.Millisecond, &out
	shadow.Suite.Parts = partsOfTheRig{"lampas": {{Name: "one", Command: "part one"}, {Name: "two", Command: "part two"}}}
	type ended struct {
		record application.ShadowRecord
		err    error
	}
	done := make(chan ended, 1)
	go func() {
		record, err := shadow.Run(context.Background(), "lampas", batch)
		done <- ended{record, err}
	}()
	end := hangguard.Wait(t, "the shadow run to end with a gate at every run", done)
	runner.gates.Wait()
	mustDo(t, end.err)
	if len(end.record.Misses) != 1 {
		t.Errorf("expected the verdict of the runs let finish, one miss, got %+v", end.record)
	}
	// Each line, the run of the failing file alone among them, gives way three
	// times of its own; the gate queued during its fourth run takes the lock
	// before the next line begins.
	var want []string
	for _, line := range []string{"part one", "part two", alone} {
		for range 4 {
			want = append(want, line, "gate")
		}
	}
	if !reflect.DeepEqual(runner.log, want) {
		t.Errorf("ran %q, want %q", runner.log, want)
	}
	said := out.String()
	for _, line := range []string{"part one", "part two", alone} {
		if got := strings.Count(said, "`"+line+"` was ended for it"); got != 3 {
			t.Errorf("expected %q said ended 3 times, got %d:\n%s", line, got, said)
		}
		if got := strings.Count(said, "`"+line+"` is let finish after it was ended 3 times"); got != 1 {
			t.Errorf("expected one line saying %q was let finish, got %d:\n%s", line, got, said)
		}
	}
}
