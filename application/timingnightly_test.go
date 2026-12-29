package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// timingNight is the nightly timing run of the rig lampas over fakes: a clock
// at 09:00 UTC on 2026-10-21, origin's main at "bbb", the tests the gate leaves
// out in tests/timing/**, and a bug epic to file under.
type timingNight struct {
	night   *application.NightlyTiming
	rig     *apptest.FakeTimingRig
	records *apptest.FakeTimingRecords
	runner  *apptest.FakeTimingRunner
	load    *apptest.FakeHostLoad
	tracker *apptest.FakeTracker
	rules   *apptest.FakeEpicRules
	trees   *apptest.FakeSuiteTrees
	out     *strings.Builder
	home    bool
}

func newTimingNight(t *testing.T) *timingNight {
	t.Helper()
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/lampas", "bbb")
	f := &timingNight{
		rig:     &apptest.FakeTimingRig{Tests: map[string][]application.TaggedTest{"/rigs/lampas": {{File: "tests/timing/sw.test.ts", Covers: []string{"src/sw/**"}}}}, Changes: map[string][]string{}},
		records: &apptest.FakeTimingRecords{},
		runner:  &apptest.FakeTimingRunner{},
		load:    &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 0.2, Cores: 4}},
		tracker: apptest.NewFakeTracker(),
		rules:   apptest.NewFakeEpicRules(),
		trees:   &apptest.FakeSuiteTrees{},
		out:     &strings.Builder{},
		home:    true,
	}
	f.tracker.AddEpic("mw-suite", domain.Path{Rig: "lampas", Branch: "main"})
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite"})
	f.night = &application.NightlyTiming{
		Hour: 8, Rigs: map[string]string{"lampas": "/rigs/lampas"}, Tests: map[string]string{"lampas": "npm test"},
		Rules: f.rules, Suites: &apptest.FakeSuiteRecords{}, History: f.records, Records: f.records,
		Source: f.rig, Trees: f.trees, Heads: heads, Runner: f.runner, Uptime: &apptest.FakeUptime{},
		Filer: application.TimingFiler{Tracker: f.tracker, Rules: f.rules},
		Load:  f.load, LoadPoll: time.Second, LoadBound: 3 * time.Second,
		LoadWait: func(context.Context, time.Duration) error { return nil },
		Home:     func(context.Context) (bool, error) { return f.home, nil },
		Host:     "desktop",
		Now:      func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) },
		Out:      f.out,
	}
	return f
}

// passedAt keeps a passing night of an earlier day at sha.
func (f *timingNight) passedAt(t *testing.T, day, sha string) {
	t.Helper()
	kept, _ := json.Marshal(application.TimingResult{Rig: "lampas", Sha: sha, Passed: true})
	if _, err := f.records.PutTimingFile(context.Background(), "lampas", day+".json", string(kept)); err != nil {
		t.Fatal(err)
	}
}

func (f *timingNight) due(t *testing.T) []string {
	t.Helper()
	due, err := f.night.Due(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var rigs []string
	for _, one := range due {
		rigs = append(rigs, one.Rig)
	}
	return rigs
}

func TestARigWithoutTimingTestsIsNeverDue(t *testing.T) {
	f := newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{SuiteEpic: "mw-suite"})
	if got := f.due(t); len(got) != 0 {
		t.Errorf("a rig with no timing_tests was due: %v", got)
	}
}

func TestARigWithNoPassingNightIsDue(t *testing.T) {
	f := newTimingNight(t)
	if got := f.due(t); !reflect.DeepEqual(got, []string{"lampas"}) {
		t.Errorf("due = %v, want lampas", got)
	}
}

func TestOnlyANonCoveredFileChangedSinceThePassingNightIsNotDue(t *testing.T) {
	f := newTimingNight(t)
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"README.md", "docs/x.md"}
	if got := f.due(t); len(got) != 0 {
		t.Errorf("due = %v after only README.md changed, want none", got)
	}
	if !strings.Contains(f.out.String(), "nothing its timing tests cover changed since aaa") {
		t.Errorf("the log did not say why, got %q", f.out.String())
	}
	// It was looked at: not again that day.
	f.rig.Changes["aaa..bbb"] = []string{"src/sw/a.ts"}
	if got := f.due(t); len(got) != 0 {
		t.Errorf("a rig found unchanged was looked at again the same day: %v", got)
	}
}

func TestACoveredFileChangedMakesTheRigDue(t *testing.T) {
	f := newTimingNight(t)
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"README.md", "src/sw/backoff.ts"}
	due, err := f.night.Due(context.Background())
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %+v, %v; want lampas", due, err)
	}
	if want := []string{"src/sw/backoff.ts"}; !reflect.DeepEqual(due[0].Covered, want) {
		t.Errorf("covered = %v, want %v", due[0].Covered, want)
	}
	if due[0].Since != "aaa" || due[0].Head != "bbb" {
		t.Errorf("since %q head %q, want aaa and bbb", due[0].Since, due[0].Head)
	}
}

func TestATestFileChangedIsCoveredWhateverItsCoversLineSays(t *testing.T) {
	f := newTimingNight(t)
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"tests/timing/sw.test.ts"}
	if got := f.due(t); len(got) != 1 {
		t.Errorf("due = %v after the test file itself changed, want lampas", got)
	}
}

func TestATestWithNoCoversLineCoversTheWholeRig(t *testing.T) {
	f := newTimingNight(t)
	f.rig.Tests["/rigs/lampas"] = []application.TaggedTest{{File: "tests/timing/sw.test.ts"}}
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"README.md"}
	if got := f.due(t); len(got) != 1 {
		t.Errorf("due = %v after any change, want lampas", got)
	}
}

func TestARigThatWasRunTodayIsNotDue(t *testing.T) {
	f := newTimingNight(t)
	f.passedAt(t, "2026-10-21", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"src/sw/a.ts"}
	if got := f.due(t); len(got) != 0 {
		t.Errorf("a rig with today's result was due: %v", got)
	}
}

func TestARigIsNotDueBeforeTheHourOrBeforeItsSuiteHasRun(t *testing.T) {
	f := newTimingNight(t)
	f.night.Now = func() time.Time { return time.Date(2026, 10, 21, 7, 59, 0, 0, time.UTC) }
	if got := f.due(t); len(got) != 0 {
		t.Errorf("due before the hour: %v", got)
	}

	f = newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite", NightlySuite: true})
	if got := f.due(t); len(got) != 0 {
		t.Errorf("due before the rig's suite of today was kept: %v", got)
	}
	suites := &apptest.FakeSuiteRecords{}
	f.night.Suites = suites
	if _, err := suites.PutSuiteFile(context.Background(), "lampas", "2026-10-21.json", `{"rig":"lampas","passed":true}`); err != nil {
		t.Fatal(err)
	}
	if got := f.due(t); len(got) != 1 {
		t.Errorf("not due after the suite of today was kept: %v", got)
	}
}

func TestARigWhoseSuiteRunsOnItsSuiteHostDoesNotWaitForASuiteOfToday(t *testing.T) {
	f := newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite", NightlySuite: true,
		SuiteEvery: 6 * time.Hour, SuiteHost: "desktop"})
	suites := &apptest.FakeSuiteRecords{}
	f.night.Suites = suites
	// The newest result is yesterday's, kept by the suite host; main has not moved since.
	if _, err := suites.PutSuiteFile(context.Background(), "lampas", "2026-10-20.json", `{"rig":"lampas","passed":true}`); err != nil {
		t.Fatal(err)
	}
	if got := f.due(t); len(got) != 1 {
		t.Errorf("the timing run waited for a suite of today that the suite host will not make while main stands: %v", got)
	}
}

// The home's nightly makes no suite of a main that has not moved since its newest
// result (mw-svhwiaj.50), so the timing run judges the rig without one; a suite
// the home will make goes first as ever.
func TestTheTimingRunWaitsForASuiteOfTodayOnlyWhenOneIsToCome(t *testing.T) {
	for name, c := range map[string]struct {
		result string
		noHead bool
		want   int
	}{
		"main unmoved":               {`{"rig":"lampas","sha":"bbb","passed":true}`, false, 1},
		"main unmoved, suite failed": {`{"rig":"lampas","sha":"bbb","failing_files":[{"file":"a.test.ts"}]}`, false, 1},
		"main moved":                 {`{"rig":"lampas","sha":"aaa","passed":true}`, false, 0},
		"files skipped for load":     {`{"rig":"lampas","sha":"bbb","skipped_for_load":[{"command":"npm test"}]}`, false, 0},
		"a head that cannot be read": {`{"rig":"lampas","sha":"bbb","passed":true}`, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTimingNight(t)
			f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite", NightlySuite: true})
			suites := &apptest.FakeSuiteRecords{}
			f.night.Suites = suites
			if _, err := suites.PutSuiteFile(context.Background(), "lampas", "2026-10-20.json", c.result); err != nil {
				t.Fatal(err)
			}
			if c.noHead {
				f.night.Heads = apptest.NewFakeRigHeads()
			}
			if got := f.due(t); len(got) != c.want {
				t.Errorf("due = %v, want %d", got, c.want)
			}
		})
	}
}

// The follower makes a pass every second and each read of a head is a fetch: a
// timing run that waits for the night's suite reads it once.
func TestATimingRunWaitingForTheNightsSuiteReadsMainOnce(t *testing.T) {
	f := newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite", NightlySuite: true})
	suites := &apptest.FakeSuiteRecords{}
	f.night.Suites = suites
	if _, err := suites.PutSuiteFile(context.Background(), "lampas", "2026-10-20.json", `{"rig":"lampas","sha":"aaa","passed":true}`); err != nil {
		t.Fatal(err)
	}
	heads := &countedHeads{FakeRigHeads: apptest.NewFakeRigHeads()}
	heads.SetHead("/rigs/lampas", "bbb")
	f.night.Heads = heads
	for range 5 {
		if got := f.due(t); len(got) != 0 {
			t.Fatalf("due = %v with the night's suite still to come", got)
		}
	}
	if heads.reads != 1 {
		t.Errorf("main's head was read %d times in five passes, want once", heads.reads)
	}
	if _, err := suites.PutSuiteFile(context.Background(), "lampas", "2026-10-21.json", `{"rig":"lampas","sha":"bbb","passed":true}`); err != nil {
		t.Fatal(err)
	}
	if got := f.due(t); len(got) != 1 {
		t.Errorf("not due once the night's suite was kept: %v", got)
	}
}

func TestARigWithTimingTestsAndNoSuiteEpicIsSaidAndNotRun(t *testing.T) {
	f := newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}})
	if got := f.due(t); len(got) != 0 {
		t.Errorf("a rig with no suite_epic was due: %v", got)
	}
	if !strings.Contains(f.out.String(), "no suite_epic") {
		t.Errorf("the log did not say the rig has no suite_epic, got %q", f.out.String())
	}
}

func TestAHostThatIsNotTheHomeNeverRunsIt(t *testing.T) {
	f := newTimingNight(t)
	f.home = false
	err := f.night.Job().Run(context.Background())
	var skipped *application.SkippedPassError
	if !errors.As(err, &skipped) {
		t.Fatalf("run = %v, want a skipped pass", err)
	}
	if got := f.runner.Ran(); len(got) != 0 {
		t.Errorf("the tests were run on a host that is not the home: %+v", got)
	}
	if got := len(f.trees.Added()); got != 0 {
		t.Errorf("a worktree was cut on a host that is not the home")
	}
	if _, probed := f.night.Job().Probe(context.Background()); probed {
		t.Errorf("the job sprang on a host that is not the home")
	}
}

func TestAHostThatNeverCalmsSkipsTheNightKeepsNothingAndNamesTheLoad(t *testing.T) {
	f := newTimingNight(t)
	f.load.Reading = application.LoadReading{Load: 6.5, Cores: 4}
	err := f.night.Job().Run(context.Background())
	var skipped *application.SkippedPassError
	if !errors.As(err, &skipped) {
		t.Fatalf("run = %v, want a skipped pass", err)
	}
	if !strings.Contains(skipped.Why, "6.5 of 4 cores") {
		t.Errorf("the event does not name the load: %q", skipped.Why)
	}
	if !strings.Contains(f.out.String(), "6.5 of 4 cores") {
		t.Errorf("the log does not name the load: %q", f.out.String())
	}
	if got := f.runner.Ran(); len(got) != 0 {
		t.Errorf("the tests were run on a loaded host: %+v", got)
	}
	if got := f.records.Paths(); len(got) != 0 {
		t.Errorf("a skipped night kept %v", got)
	}
	if epic, _ := f.tracker.ShowEpic(context.Background(), "mw-suite"); len(epic.Stories) != 0 {
		t.Errorf("a skipped night filed %d bugs", len(epic.Stories))
	}
	// The night is not tried again that day.
	if got := f.due(t); len(got) != 0 {
		t.Errorf("a skipped night was due again the same day: %v", got)
	}
}

func TestTheRunHandsTheRigsCommandTimingOnlyAndItsGlobs(t *testing.T) {
	f := newTimingNight(t)
	f.rules.Require("lampas", domain.EpicRequirements{TimingTests: []string{"tests/timing/**", "**/*.timing.test.ts"}, SuiteEpic: "mw-suite"})
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	ran := f.runner.Ran()
	if len(ran) != 1 {
		t.Fatalf("ran %d commands, want one: %+v", len(ran), ran)
	}
	if ran[0].Command != "npm test" || ran[0].Rig != "lampas" {
		t.Errorf("ran %q for %q, want npm test for lampas", ran[0].Command, ran[0].Rig)
	}
	want := map[string]string{"MW_TIMING": "only", "MW_TIMING_TESTS": "tests/timing/**,**/*.timing.test.ts"}
	if !reflect.DeepEqual(ran[0].Env, want) {
		t.Errorf("env = %v, want %v", ran[0].Env, want)
	}
	if added := f.trees.Added(); len(added) != 1 || added[0].Commit != "bbb" || !strings.Contains(added[0].Dir, application.TimingTreePrefix) {
		t.Errorf("worktrees = %+v, want one at bbb named timing-", added)
	}
	if f.trees.Live() != 0 {
		t.Errorf("the throwaway worktree was left")
	}
}

func TestAPassingNightKeepsItsCommitAndUptimeAndFilesNothing(t *testing.T) {
	f := newTimingNight(t)
	f.night.Uptime = &apptest.FakeUptime{Lines: []string{"up 3 days, load average: 0.20", "up 3 days, load average: 0.90"}}
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	kept, ok := f.records.File("runs/timing/lampas/2026-10-21.json")
	if !ok {
		t.Fatalf("no result kept, got %v", f.records.Paths())
	}
	record, err := application.ParseTimingRecord("2026-10-21", kept)
	if err != nil {
		t.Fatal(err)
	}
	r := record.Result
	if !r.Passed || r.Sha != "bbb" || r.UptimeBefore != "up 3 days, load average: 0.20" || r.UptimeAfter != "up 3 days, load average: 0.90" {
		t.Errorf("kept %+v", r)
	}
	if _, ok := f.records.File("runs/timing/lampas/2026-10-21.log"); !ok {
		t.Errorf("no log kept")
	}
	if epic, _ := f.tracker.ShowEpic(context.Background(), "mw-suite"); len(epic.Stories) != 0 {
		t.Errorf("a passing night filed %d bugs", len(epic.Stories))
	}
}

func TestAFailingFileIsFiledOnceAndAnotherNightsFailureIsAComment(t *testing.T) {
	f := newTimingNight(t)
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"src/sw/backoff.ts"}
	f.night.Uptime = &apptest.FakeUptime{Lines: []string{"up 3 days, load average: 0.20"}}
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		return application.Checked{Output: " FAIL  tests/timing/sw.test.ts > backs off\nAssertionError: expected 3 to be 2\n"}, nil
	}
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	epic, err := f.tracker.ShowEpic(context.Background(), "mw-suite")
	if err != nil || len(epic.Stories) != 1 {
		t.Fatalf("stories = %+v, %v; want one bug", epic.Stories, err)
	}
	bug := epic.Stories[0]
	if !strings.Contains(bug.Story.Title, "[bug]") || !strings.Contains(bug.Story.Title, "tests/timing/sw.test.ts") {
		t.Errorf("title %q", bug.Story.Title)
	}
	for _, want := range []string{"bbb", "aaa", "src/sw/backoff.ts", "load average: 0.20"} {
		if !strings.Contains(bug.Description, want) {
			t.Errorf("the bug does not say %q: %s", want, bug.Description)
		}
	}
	if !slicesHas(bug.Labels, application.LabelTiming) || !slicesHas(bug.Labels, application.LabelBug) {
		t.Errorf("labels = %v, want bug and timing", bug.Labels)
	}

	// The next night, with main moved on again, the same file fails again.
	f.night.Now = func() time.Time { return time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC) }
	f.passedAt(t, "2026-10-19", "aaa")
	f.rig.Changes["aaa..bbb"] = []string{"src/sw/backoff.ts"}
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	epic, _ = f.tracker.ShowEpic(context.Background(), "mw-suite")
	if len(epic.Stories) != 1 {
		t.Errorf("a second failing night filed %d bugs, want still one", len(epic.Stories))
	}
	if got := f.tracker.Comments(bug.Story.ID); len(got) != 1 {
		t.Errorf("comments on the open bug = %v, want one", got)
	}
}

func TestAFailedRunThatNamesNoFileFilesNothingAndFailsThePass(t *testing.T) {
	f := newTimingNight(t)
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		return application.Checked{Output: "--- FAIL: TestBackoffTiming (0.31s)\nFAIL\n"}, nil
	}
	if err := f.night.Job().Run(context.Background()); err == nil {
		t.Errorf("a failed run that named no file passed")
	}
	if epic, _ := f.tracker.ShowEpic(context.Background(), "mw-suite"); len(epic.Stories) != 0 {
		t.Errorf("filed %d bugs for a run that named no file", len(epic.Stories))
	}
	kept, ok := f.records.File("runs/timing/lampas/2026-10-21.json")
	if !ok || !strings.Contains(kept, `"passed": false`) {
		t.Errorf("the failed run was not kept as failed: %q", kept)
	}
}

func TestACoversLineIsReadFromTheFirstTenLines(t *testing.T) {
	cases := []struct {
		head string
		want []string
	}{
		{"// covers: src/sw/**, src/retry.ts\nimport x", []string{"src/sw/**", "src/retry.ts"}},
		{"/**\n * covers: src/a.ts src/b/** */\n", []string{"src/a.ts", "src/b/**"}},
		{"# Covers: \"src/x.go\"\n", []string{"src/x.go"}},
		{"// just a timing test\n", nil},
		{strings.Repeat("//\n", 10) + "// covers: src/late.ts\n", nil},
	}
	for _, c := range cases {
		if got := application.ParseCovers(c.head); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseCovers(%q) = %v, want %v", c.head, got, c.want)
		}
	}
}

func slicesHas(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func TestARigAddedToTheConfigAfterTheNightWasMadeIsDue(t *testing.T) {
	f := newTimingNight(t)
	f.night.Rigs, f.night.Tests = map[string]string{}, map[string]string{} // as the follower started
	if got := f.due(t); len(got) != 0 {
		t.Fatalf("a rig the follower does not have was due: %v", got)
	}
	f.night.ReadConfig = func() (map[string]string, map[string]string, error) {
		return map[string]string{"lampas": "/rigs/lampas"}, map[string]string{"lampas": "npm test"}, nil
	}
	if got := f.due(t); !reflect.DeepEqual(got, []string{"lampas"}) {
		t.Errorf("due = %v, want lampas", got)
	}
}

// failFirstThenPass is a timing run whose tests fail on the first run and pass on the
// second, with the host's load read in the order of reads: before the run, after
// the failed run, then while it waits to run again.
func (f *timingNight) failFirstThenPass(reads ...application.LoadReading) {
	f.load.Readings = reads
	runs := 0
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		runs++
		if runs == 1 {
			return application.Checked{Output: " FAIL  tests/timing/sw.test.ts > first run\nAssertionError: expected 3 to be 2\n"}, nil
		}
		return application.Checked{Passed: true}, nil
	}
}

func (f *timingNight) bugs(t *testing.T) []application.StoryDetail {
	t.Helper()
	epic, err := f.tracker.ShowEpic(context.Background(), "mw-suite")
	if err != nil {
		t.Fatal(err)
	}
	return epic.Stories
}

func TestATimingRunThatFailsFarOverItsCoresIsRunAgainAndKeepsThePass(t *testing.T) {
	f := newTimingNight(t)
	f.failFirstThenPass(
		application.LoadReading{Load: 0.2, Cores: 4},
		application.LoadReading{Load: 9.0, Cores: 4}, // far over, after the failed run
		application.LoadReading{Load: 1.0, Cores: 4}, // calm on the wait
	)
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.Ran(); len(got) != 2 {
		t.Fatalf("ran %d times, want 2: %+v", len(got), got)
	}
	if got := f.bugs(t); len(got) != 0 {
		t.Errorf("a run that passed on the calm host filed %d bugs", len(got))
	}
	kept, ok := f.records.File("runs/timing/lampas/2026-10-21.json")
	if !ok {
		t.Fatalf("no result kept, got %v", f.records.Paths())
	}
	record, err := application.ParseTimingRecord("2026-10-21", kept)
	if err != nil {
		t.Fatal(err)
	}
	if !record.Result.Passed {
		t.Errorf("the result kept is not a pass: %+v", record.Result)
	}
	if !strings.Contains(record.Result.RanTwice, "ran twice") || !strings.Contains(record.Result.RanTwice, "first run") {
		t.Errorf("the result does not say it ran twice and what flaked: %q", record.Result.RanTwice)
	}
	if !strings.Contains(f.out.String(), "ran twice") {
		t.Errorf("the output does not say it ran twice: %q", f.out.String())
	}
}

func TestATimingRunThatFailsFarOverAndFailsAgainFilesTheSecondFailure(t *testing.T) {
	f := newTimingNight(t)
	f.load.Readings = []application.LoadReading{
		{Load: 0.2, Cores: 4}, {Load: 9.0, Cores: 4}, {Load: 1.0, Cores: 4},
	}
	runs := 0
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		runs++
		if runs == 1 {
			return application.Checked{Output: " FAIL  tests/timing/sw.test.ts > only the first\nAssertionError: a\n"}, nil
		}
		return application.Checked{Output: " FAIL  tests/timing/sw.test.ts > the second\nAssertionError: b\n"}, nil
	}
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.Ran(); len(got) != 2 {
		t.Fatalf("ran %d times, want 2", len(got))
	}
	bugs := f.bugs(t)
	if len(bugs) != 1 {
		t.Fatalf("filed %d bugs, want one", len(bugs))
	}
	if !strings.Contains(bugs[0].Description, "the second") || strings.Contains(bugs[0].Description, "only the first") {
		t.Errorf("the bug is not the second run's failure: %s", bugs[0].Description)
	}
	if !strings.Contains(f.out.String(), "ran twice") {
		t.Errorf("the output does not say it ran twice: %q", f.out.String())
	}
}

func TestATimingRunThatFailsOnACalmHostIsFiledAtOnce(t *testing.T) {
	f := newTimingNight(t)
	f.failFirstThenPass(application.LoadReading{Load: 0.2, Cores: 4})
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.Ran(); len(got) != 1 {
		t.Errorf("ran %d times, want once", len(got))
	}
	if got := f.bugs(t); len(got) != 1 {
		t.Errorf("filed %d bugs, want one", len(got))
	}
}

func TestATimingRunThatFailsOnABusyHostUnderTwiceItsCoresIsFiledAtOnce(t *testing.T) {
	f := newTimingNight(t)
	f.failFirstThenPass(
		application.LoadReading{Load: 0.2, Cores: 4},
		application.LoadReading{Load: 5.0, Cores: 4}, // busy, not twice the cores
	)
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.Ran(); len(got) != 1 {
		t.Errorf("ran %d times, want once", len(got))
	}
	if got := f.bugs(t); len(got) != 1 {
		t.Errorf("filed %d bugs, want one", len(got))
	}
	if !strings.Contains(f.out.String(), "the load alone is no reason to run them again") {
		t.Errorf("the output does not say the load alone is no reason to run it again: %q", f.out.String())
	}
}

func TestATimingRunThatFailsFarOverAndTheHostNeverCalmsIsSkippedAndFilesNothing(t *testing.T) {
	f := newTimingNight(t)
	f.failFirstThenPass(
		application.LoadReading{Load: 0.2, Cores: 4},
		application.LoadReading{Load: 9.0, Cores: 4}, // far over, and the last is said again
	)
	err := f.night.Job().Run(context.Background())
	var skipped *application.SkippedPassError
	if !errors.As(err, &skipped) {
		t.Fatalf("run = %v, want a skipped pass", err)
	}
	if !strings.Contains(skipped.Why, "9.0 of 4 cores") || !strings.Contains(skipped.Why, "failed") {
		t.Errorf("the skip does not name the load and the failure: %q", skipped.Why)
	}
	if got := f.runner.Ran(); len(got) != 1 {
		t.Errorf("ran %d times, want once: the host never calmed", len(got))
	}
	if got := f.bugs(t); len(got) != 0 {
		t.Errorf("a load-skipped run filed %d bugs", len(got))
	}
	if got := f.records.Paths(); len(got) != 0 {
		t.Errorf("a load-skipped run kept %v", got)
	}
}

// TestNightlyTimingNamesAGoTestFailure: a rig whose timing tests are go test files
// got no failing file from FailingFiles, which read no go test output, so its
// failed run was kept as Unnamed and nothing was filed (mw-gq6.1875). The file go
// names in the failure's own line and the package of the `FAIL <import path>`
// line, less the module of the cut tree's go.mod, are the file that failed.
func TestNightlyTimingNamesAGoTestFailure(t *testing.T) {
	f := newTimingNight(t)
	rigDir := t.TempDir()
	dir := application.WorktreeDir(rigDir, application.TimingTreePrefix+"lampas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/mill\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	heads := apptest.NewFakeRigHeads()
	heads.SetHead(rigDir, "bbb")
	f.night.Heads = heads
	f.night.Rigs = map[string]string{"lampas": rigDir}
	f.night.Tests = map[string]string{"lampas": "go test ./..."}
	f.rig.Tests = map[string][]application.TaggedTest{rigDir: {{File: "application/x_test.go"}}}
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		return application.Checked{Output: "--- FAIL: TestX (0.00s)\n    x_test.go:12: boom\nFAIL\nFAIL\texample.com/mill/application\t0.012s\nFAIL\n"}, nil
	}
	if err := f.night.Job().Run(context.Background()); err != nil {
		t.Fatalf("running the night: %v", err)
	}
	kept, ok := f.records.File("runs/timing/lampas/2026-10-21.json")
	if !ok {
		t.Fatal("the run was not kept")
	}
	var result application.TimingResult
	if err := json.Unmarshal([]byte(kept), &result); err != nil {
		t.Fatal(err)
	}
	if result.Unnamed != "" {
		t.Errorf("the go test failure was kept as unnamed: %s", result.Unnamed)
	}
	if len(result.Failing) != 1 || result.Failing[0].File != "application/x_test.go" || result.Failing[0].Test != "TestX" {
		t.Errorf("Failing = %+v, want application/x_test.go's TestX", result.Failing)
	}
	if epic, _ := f.tracker.ShowEpic(context.Background(), "mw-suite"); len(epic.Stories) != 1 {
		t.Errorf("filed %d bugs, want one", len(epic.Stories))
	}
}

// steppingTimingNight is a timing night whose host's wall clock steps back steps
// times while the tests run, which take no time by the night's clock: a watch of
// under an hour, counted as an hour (mw-gq6.2306). The run passes or fails as
// passed says.
func steppingTimingNight(t *testing.T, steps int, passed bool) *timingNight {
	t.Helper()
	f := newTimingNight(t)
	back := make([]time.Duration, steps)
	for i := range back {
		back[i] = -1300 * time.Millisecond
	}
	clock := newScriptedClock(back...)
	f.night.Clock = clock
	f.runner.Respond = func(string, string, map[string]string) (application.Checked, error) {
		select {
		case <-clock.drained:
		case <-hangguard.After():
			t.Error("the timing run's watcher never read the clocks while the tests ran")
		}
		if passed {
			return application.Checked{Passed: true}, nil
		}
		return application.Checked{Output: " FAIL  tests/timing/sw.test.ts > backs off\nAssertionError: expected 3 to be 2\n"}, nil
	}
	return f
}

// mw-gq6.2306: on a host whose clock keeps stepping back a timing test fails for
// the clock alone, so the run is skipped, as one on a host still busy is.
func TestATimingRunOnAHostWhoseClockStepsFilesNothing(t *testing.T) {
	f := steppingTimingNight(t, 40, false)
	// An open timing bug for the file: not commented on either.
	open, err := f.tracker.CreateStory(context.Background(), application.NewStory{
		EpicID: "mw-suite", Title: "[bug] lampas main: tests/timing/sw.test.ts fails its timing run",
		Labels: []string{application.LabelBug, application.LabelTiming},
	})
	mustDo(t, err)
	err = f.night.Job().Run(context.Background())
	var skipped *application.SkippedPassError
	if !errors.As(err, &skipped) {
		t.Fatalf("run = %v, want a skipped pass", err)
	}
	const line = "desktop's wall clock stepped back 40 times"
	if !strings.Contains(skipped.Why, line) || !strings.Contains(f.out.String(), "timing  the timing run of lampas was skipped") || !strings.Contains(f.out.String(), line) {
		t.Errorf("the skip does not name the host and the count: %q, log %q", skipped.Why, f.out.String())
	}
	if got := f.bugs(t); len(got) != 1 {
		t.Errorf("a run on a stepping clock filed a bug: %+v", got)
	}
	if got := f.tracker.Comments(open); len(got) != 0 {
		t.Errorf("a run on a stepping clock commented: %v", got)
	}
	if got := f.records.Paths(); len(got) != 0 {
		t.Errorf("a skipped run kept %v", got)
	}
	// The next night tries again.
	f.night.Now = func() time.Time { return time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC) }
	if got := f.due(t); !reflect.DeepEqual(got, []string{"lampas"}) {
		t.Errorf("due the next night = %v, want lampas", got)
	}
}

func TestATimingRunOnAHostWhoseClockSteppedSeldomFilesItsBug(t *testing.T) {
	f := steppingTimingNight(t, 3, false)
	mustDo(t, f.night.Job().Run(context.Background()))
	if got := f.bugs(t); len(got) != 1 {
		t.Errorf("filed %d bugs, want one", len(got))
	}
}

func TestAGreenTimingRunOnAHostWhoseClockStepsIsKeptAsPassed(t *testing.T) {
	f := steppingTimingNight(t, 40, true)
	mustDo(t, f.night.Job().Run(context.Background()))
	kept, ok := f.records.File("runs/timing/lampas/2026-10-21.json")
	if !ok || !strings.Contains(kept, `"passed": true`) {
		t.Errorf("the green run was not kept as passed: %q (%v)", kept, f.records.Paths())
	}
}

// doctorNames leaves host's doctor verdict naming check faulty an hour before the
// timing night's time.
func (f *timingNight) doctorNames(t *testing.T, host, check string) {
	t.Helper()
	verdict := application.DoctorVerdict{At: f.night.Now().Add(-time.Hour), Faulty: []application.DoctorFinding{{Check: check, Reason: "said by the doctor"}}}
	mustDo(t, f.tracker.SetNote(context.Background(), application.DoctorVerdictKey(host), verdict.Note()))
}

// mw-gq6.2306: the night's timing run passes over a host whose last doctor run
// names its clock or its Windows side faulty, as the night's suite does.
func TestTheNightlyTimingRunIsPassedOverAHostTheDoctorNamesFaultyWhenAnotherCanTakeIt(t *testing.T) {
	for _, check := range []string{"clock-steps", "windows-state"} {
		f := newTimingNight(t)
		f.doctorNames(t, "desktop", check) // a calm home: only its doctor passes it over
		elsewhere := &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{free("cloud9", 2)}}
		f.place(elsewhere, func() string { return "" })
		mustDo(t, f.night.Job().Run(context.Background()))
		if got, want := elsewhere.Ran(), []string{"cloud9 timing lampas"}; !reflect.DeepEqual(got, want) || len(f.runner.Ran()) != 0 {
			t.Errorf("%s: expected the timing run on cloud9 and not at home, got %v and %+v", check, got, f.runner.Ran())
		}
		if want := "desktop's doctor names " + check + " faulty, so it runs on cloud9"; !strings.Contains(f.out.String(), want) {
			t.Errorf("%s: expected the log to say %q, got:\n%s", check, want, f.out.String())
		}
	}
}

func TestTheNightlyTimingRunRunsOnAHostTheDoctorNamesFaultyWhenNoOtherCanTakeIt(t *testing.T) {
	f := newTimingNight(t)
	f.doctorNames(t, "desktop", "clock-steps")
	f.doctorNames(t, "cloud9", "clock-steps")
	elsewhere := &apptest.FakeNightlyElsewhere{Hosts: []application.BatchRoom{free("cloud9", 2)}}
	f.place(elsewhere, func() string { return "" })
	mustDo(t, f.night.Job().Run(context.Background()))
	if got := elsewhere.Ran(); len(got) != 0 || len(f.runner.Ran()) != 1 {
		t.Fatalf("expected the timing run at home, got %v and %+v", got, f.runner.Ran())
	}
	for _, want := range []string{
		"cloud9 takes no nightly timing of lampas: its doctor names clock-steps faulty",
		"desktop's doctor names clock-steps faulty and no other host can take it, so it runs on desktop",
	} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("expected the log to say %q, got:\n%s", want, f.out.String())
		}
	}
}

// aTimingRound is timingNight over the rigs a, b and c, each due: a's newest
// timing run is of yesterday, b's of three days before, and c has none.
func aTimingRound(t *testing.T) *timingNight {
	t.Helper()
	f := newTimingNight(t)
	heads := apptest.NewFakeRigHeads()
	f.night.Heads = heads
	f.night.Rigs, f.night.Tests = map[string]string{}, map[string]string{}
	for _, rig := range []string{"a", "b", "c"} {
		dir := "/rigs/" + rig
		f.night.Rigs[rig], f.night.Tests[rig] = dir, "npm test"
		heads.SetHead(dir, "bbb")
		f.rig.Tests[dir] = []application.TaggedTest{{File: "tests/timing/sw.test.ts"}}
		f.rules.Require(rig, domain.EpicRequirements{TimingTests: []string{"tests/timing/**"}, SuiteEpic: "mw-suite"})
	}
	for rig, day := range map[string]string{"a": "2026-10-20", "b": "2026-10-18"} {
		kept, _ := json.Marshal(application.TimingResult{Rig: rig, Sha: "aaa", Started: day + "T09:00:00Z"})
		if _, err := f.records.PutTimingFile(context.Background(), rig, day+".json", string(kept)); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// The timing round ran in name order too, and a restart ends its pass as it ends
// the suite's: the rig that has waited longest goes first (mw-gq6.2416).
func TestTheNightlyTimingRoundRunsTheRigThatHasWaitedLongestFirst(t *testing.T) {
	f := aTimingRound(t)
	if got, want := f.due(t), []string{"c", "b", "a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("due = %v, want %v", got, want)
	}
}

func TestARestartedFollowerTakesUpTheTimingRunUnderWayFirst(t *testing.T) {
	f := aTimingRound(t)
	f.night.UnderWay = func(_ context.Context, rig string) bool { return rig == "a" }
	mustDo(t, f.night.Job().Run(context.Background()))
	var ran []string
	for _, one := range f.runner.Ran() {
		ran = append(ran, one.Rig)
	}
	if want := []string{"a", "c", "b"}; !reflect.DeepEqual(ran, want) {
		t.Errorf("the pass ran %v, want %v", ran, want)
	}
}
