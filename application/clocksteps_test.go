package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// scriptedClock is an injected pair of clocks for a suite: the monotonic one
// advances by ClockStepsInterval at each Read, and the wall one by the same plus
// the step the script gives for that read (negative is a step back). Once the
// script has been read the clocks go on with no step, and drained is closed.
type scriptedClock struct {
	mu      sync.Mutex
	start   time.Time
	steps   []time.Duration
	reads   int
	mono    time.Duration
	skew    time.Duration
	drained chan struct{}
	closed  bool
	// sleeping is how many Sleep calls are inside Sleep now; late counts the Reads
	// made after stopped was set.
	sleeping atomic.Int32
	stopped  atomic.Bool
	late     atomic.Int32
}

func newScriptedClock(steps ...time.Duration) *scriptedClock {
	c := &scriptedClock{start: time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC), steps: steps, drained: make(chan struct{})}
	if len(steps) == 0 {
		c.closed = true
		close(c.drained)
	}
	return c
}

func (c *scriptedClock) Read() application.ClockReading {
	if c.stopped.Load() {
		c.late.Add(1)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reads > 0 {
		c.mono += application.ClockStepsInterval
		if c.reads <= len(c.steps) {
			c.skew += c.steps[c.reads-1]
		}
	}
	c.reads++
	if c.reads > len(c.steps) && !c.closed {
		c.closed = true
		close(c.drained)
	}
	return application.ClockReading{Wall: c.start.Add(c.mono + c.skew), Mono: c.mono}
}

func (c *scriptedClock) Sleep(ctx context.Context, _ time.Duration) {
	c.sleeping.Add(1)
	defer c.sleeping.Add(-1)
	select {
	case <-c.drained:
		<-ctx.Done()
	default:
		time.Sleep(50 * time.Microsecond)
	}
}

// waitedFor is a runner that, before it answers a command line, waits for clock's
// script to have been read, so that the readings a test scripted were all taken
// while the line ran.
type waitedFor struct {
	inner application.SuiteRunner
	clock *scriptedClock
	t     *testing.T
	// during, when it is set, runs once the script has been read.
	during func()
}

func (w waitedFor) RunLine(ctx context.Context, rig, dir, command string) (application.Checked, error) {
	select {
	case <-w.clock.drained:
	case <-hangguard.After():
		w.t.Error("the suite's watcher never read the clocks while a command line ran")
	}
	if w.during != nil {
		w.during()
	}
	return w.inner.RunLine(ctx, rig, dir, command)
}

const (
	clockWhole = " FAIL  src/dates.test.ts > parses dates\nAssertionError: expected 1 to be 2\n Test Files  1 failed | 8 passed (9)\n"
	clockAlone = " FAIL  src/dates.test.ts > parses dates\nAssertionError: expected 1 to be 2\n Test Files  1 failed (1)\n"
)

// clockSuite is lampasSuite over a failing src/dates.test.ts, whose lines wait for
// clock's script to be read; it watches through clock, or through none when clock
// is nil.
func clockSuite(t *testing.T, clock *scriptedClock) (application.Suite, *apptest.FakeSuiteRecords, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	return clockSuiteAlone(t, clock, application.Checked{Output: clockAlone})
}

// clockSuiteAlone is clockSuite with alone as the run of the failing file alone.
func clockSuiteAlone(t *testing.T, clock *scriptedClock, alone application.Checked) (application.Suite, *apptest.FakeSuiteRecords, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	suite, records, tracker, mailbox := lampasSuite(t, map[string]application.Checked{
		"npm test":                      {Output: clockWhole},
		"npm test -- src/dates.test.ts": alone,
		"npx playwright test ":          {Passed: true, Output: "ok\n"},
	})
	if clock != nil {
		suite.Runner = waitedFor{inner: suite.Runner, clock: clock, t: t}
		suite.Clock = clock
	}
	return suite, records, tracker, mailbox
}

func keptJSON(t *testing.T, records *apptest.FakeSuiteRecords) map[string]any {
	t.Helper()
	raw, ok := records.File("runs/suite/lampas/2026-10-19.json")
	if !ok {
		t.Fatalf("no result file was kept: %v", records.Paths())
	}
	var kept map[string]any
	if err := json.Unmarshal([]byte(raw), &kept); err != nil {
		t.Fatalf("the result is not JSON: %v\n%s", err, raw)
	}
	return kept
}

const clockKey = "clock_steps_back"

// A clock that goes back twice while a command line runs is in the result: how
// many, the largest in milliseconds, and each step with its time.
func TestTheResultCarriesTheClockStepsBackWhileALineRan(t *testing.T) {
	clock := newScriptedClock(0, -2700*time.Millisecond, 0, -300*time.Millisecond, 0)
	suite, records, _, _ := clockSuite(t, clock)
	suite.Filer = nil
	if _, err := suite.Run(context.Background(), "lampas"); err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	steps, ok := keptJSON(t, records)[clockKey].(map[string]any)
	if !ok {
		t.Fatalf("expected the key %s in the result", clockKey)
	}
	if steps["count"] != float64(2) || steps["largest_ms"] != float64(2700) {
		t.Errorf("expected a count of 2 and a largest of 2700 ms, got %v", steps)
	}
	listed, _ := steps["steps"].([]any)
	if len(listed) != 2 {
		t.Fatalf("expected both steps, got %v", steps["steps"])
	}
	// The wall time is the reading's after the step: 200 ms of the monotonic clock
	// in, the wall clock 2.7 s behind it, and 400 ms in and 3 s behind.
	for i, want := range []struct {
		ms float64
		at string
	}{{2700, "2026-12-19T01:59:57.500Z"}, {300, "2026-12-19T01:59:57.400Z"}} {
		one, _ := listed[i].(map[string]any)
		if one["ms"] != want.ms || one["at"] != want.at {
			t.Errorf("step %d: expected %v ms at %s, got %v", i, want.ms, want.at, one)
		}
	}
}

// Readings that go only forward, jump forward, or go back by 100 ms or less leave
// no such key.
func TestNoKeyWhenTheClockWentOnlyForwardOrBackByNoMoreThanTheLine(t *testing.T) {
	for name, steps := range map[string][]time.Duration{
		"forward":        {0, 0, 0},
		"a jump forward": {0, 5 * time.Second, 0},
		"back by 100 ms": {0, -100 * time.Millisecond, 0},
		"back by 99 ms":  {-99 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			suite, records, _, _ := clockSuite(t, newScriptedClock(steps...))
			suite.Filer = nil
			if _, err := suite.Run(context.Background(), "lampas"); err != nil {
				t.Fatalf("running the suite: %v", err)
			}
			if _, there := keptJSON(t, records)[clockKey]; there {
				t.Errorf("expected no %s key", clockKey)
			}
		})
	}
	t.Run("no watcher", func(t *testing.T) {
		suite, records, _, _ := clockSuite(t, nil)
		suite.Filer = nil
		if _, err := suite.Run(context.Background(), "lampas"); err != nil {
			t.Fatalf("running the suite: %v", err)
		}
		if _, there := keptJSON(t, records)[clockKey]; there {
			t.Errorf("expected no %s key", clockKey)
		}
	})
}

// Only the first 200 steps are listed; the count and the largest are of them all.
func TestTheResultListsAtMost200StepsAndCountsThemAll(t *testing.T) {
	steps := make([]time.Duration, 0, 301)
	for i := 0; i < 300; i++ {
		steps = append(steps, -200*time.Millisecond)
	}
	steps = append(steps, -3*time.Second)
	suite, records, _, _ := clockSuite(t, newScriptedClock(steps...))
	suite.Filer = nil
	if _, err := suite.Run(context.Background(), "lampas"); err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	got, _ := keptJSON(t, records)[clockKey].(map[string]any)
	if got["count"] != float64(301) || got["largest_ms"] != float64(3000) {
		t.Errorf("expected a count of 301 and a largest of 3000 ms, got count %v largest %v", got["count"], got["largest_ms"])
	}
	if listed, _ := got["steps"].([]any); len(listed) != 200 {
		t.Errorf("expected 200 steps listed, got %d", len(listed))
	}
}

const clockLine = "The host's wall clock stepped back 2 times while the suite ran, the largest 2.7 s: a failure of order, or of what is due now, may be the clock's and not the app's."

func clockSteppedBack() *scriptedClock {
	return newScriptedClock(0, -2700*time.Millisecond, 0, -300*time.Millisecond, 0)
}

// The one line is in the description of a bug filed now, in the comment on an open
// bead and in the mail; without steps those texts are what they were.
func TestTheClockLineIsInTheNewBugTheCommentAndTheMailOnlyWithSteps(t *testing.T) {
	type texts struct{ bug, comment, mail string }
	run := func(t *testing.T, clock *scriptedClock) texts {
		t.Helper()
		var out texts
		// A new bug.
		suite, _, tracker, mailbox := clockSuite(t, clock)
		if _, err := suite.Run(context.Background(), "lampas"); err != nil {
			t.Fatalf("running the suite: %v", err)
		}
		ids := tracker.Stories()
		if len(ids) != 1 {
			t.Fatalf("expected one bug, got %v", ids)
		}
		story, _ := tracker.ShowStory(context.Background(), ids[0])
		out.bug = story.Description
		out.mail = mailBody(t, mailbox)
		// An open bead.
		if clock != nil {
			clock = clockSteppedBack()
		}
		suite, _, tracker, _ = clockSuite(t, clock)
		tracker.AddStory("mw-suite", domain.Story{ID: "mw-suite.1", Title: "[bug] lampas main: src/dates.test.ts fails on main"})
		if err := tracker.SetLabels("mw-suite.1", application.LabelBug, application.LabelSuite); err != nil {
			t.Fatal(err)
		}
		if _, err := suite.Run(context.Background(), "lampas"); err != nil {
			t.Fatalf("running the suite: %v", err)
		}
		comments := tracker.Comments("mw-suite.1")
		if len(comments) != 1 {
			t.Fatalf("expected one comment, got %v", comments)
		}
		out.comment = comments[0]
		return out
	}
	without := run(t, nil)
	with := run(t, clockSteppedBack())
	for name, pair := range map[string][2]string{
		"description": {with.bug, without.bug},
		"comment":     {with.comment, without.comment},
		"mail":        {with.mail, without.mail},
	} {
		if strings.Contains(pair[1], "wall clock") {
			t.Errorf("%s without steps says the clock:\n%s", name, pair[1])
		}
		if got := strings.Count(pair[0], clockLine); got != 1 {
			t.Errorf("%s with steps: expected the line once, got %d:\n%s", name, got, pair[0])
		}
		if stripped := strings.Replace(pair[0], clockLine+"\n\n", "", 1); name == "description" && stripped != pair[1] {
			t.Errorf("the description is more than the line:\nwith:\n%s\nwithout:\n%s", pair[0], pair[1])
		}
		if without.bug == "" || without.comment == "" || without.mail == "" {
			t.Errorf("the run without steps wrote an empty text: %+v", without)
		}
	}
	if stripped := strings.Replace(with.comment, "\n"+clockLine, "", 1); stripped != without.comment {
		t.Errorf("the comment is more than the line:\nwith:\n%s\nwithout:\n%s", with.comment, without.comment)
	}
	if stripped := strings.Replace(with.mail, clockLine+"\n", "", 1); stripped != without.mail {
		t.Errorf("the mail is more than the line:\nwith:\n%s\nwithout:\n%s", with.mail, without.mail)
	}
}

// The clock is said, never used to excuse a failure: one report, run with the
// clock's steps and without, files, comments on and damps the same files and
// fails the same.
func TestTheClockStepsChangeNothingOfWhatIsFiledDampedOrFailed(t *testing.T) {
	type outcome struct {
		stories []string
		filed   []application.SuiteFiled
		fails   bool
		failing []application.SuiteFile
	}
	for _, alone := range []application.Checked{{Output: clockAlone}, {Passed: true, Output: "ok\n"}} {
		got := map[bool]outcome{}
		for _, steps := range []bool{false, true} {
			var clock *scriptedClock
			if steps {
				clock = clockSteppedBack()
			}
			suite, _, tracker, _ := clockSuiteAlone(t, clock, alone)
			rules := apptest.NewFakeEpicRules()
			rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEpic: "mw-suite", SuiteEvery: 6, SuiteHost: "laptop"})
			suite.Filer.Rules = rules
			report, err := suite.Run(context.Background(), "lampas")
			if err != nil {
				t.Fatalf("running the suite: %v", err)
			}
			got[steps] = outcome{stories: tracker.Stories(), filed: report.Filed, fails: report.Fails(), failing: report.Result.Failing}
		}
		a, b := got[false], got[true]
		if len(a.stories) != len(b.stories) || len(a.filed) != len(b.filed) || a.fails != b.fails || len(a.failing) != len(b.failing) {
			t.Errorf("the steps changed what was done:\nwithout %+v\nwith    %+v", a, b)
		}
		for i := range a.filed {
			if a.filed[i].New != b.filed[i].New || a.filed[i].File != b.filed[i].File || a.filed[i].Mended != b.filed[i].Mended {
				t.Errorf("filed %d differs: %+v and %+v", i, a.filed[i], b.filed[i])
			}
		}
	}
}

// The watcher has ended when Run returns, whether the lines ended or the context
// was cancelled in the middle of one: nothing reads the clocks after it.
func TestTheWatcherHasEndedWhenRunReturns(t *testing.T) {
	check := func(t *testing.T, clock *scriptedClock) {
		t.Helper()
		clock.stopped.Store(true)
		time.Sleep(20 * time.Millisecond)
		if n := clock.sleeping.Load(); n != 0 {
			t.Errorf("a watcher is still in Sleep after Run returned: %d", n)
		}
		before := clock.late.Load()
		time.Sleep(50 * time.Millisecond)
		if after := clock.late.Load(); after != before || after != 0 {
			t.Errorf("the clocks were read after Run returned: %d then %d", before, after)
		}
	}
	t.Run("lines ended", func(t *testing.T) {
		clock := clockSteppedBack()
		suite, _, _, _ := clockSuite(t, clock)
		suite.Filer = nil
		if _, err := suite.Run(context.Background(), "lampas"); err != nil {
			t.Fatalf("running the suite: %v", err)
		}
		check(t, clock)
	})
	t.Run("cancelled in the middle of a line", func(t *testing.T) {
		clock := clockSteppedBack()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		suite, _, _, _ := clockSuite(t, clock)
		suite.Filer = nil
		suite.Runner = waitedFor{inner: suite.Runner, clock: clock, t: t, during: cancel}
		suite.Run(ctx, "lampas") //nolint: the run's own error is not the test's
		check(t, clock)
	})
}

// The comparison is written once: two readings in, a step back or none out.
func TestClockStepBackIsTwoReadingsInAStepOrNoneOut(t *testing.T) {
	at := time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC)
	reading := func(wall, mono time.Duration) application.ClockReading {
		return application.ClockReading{Wall: at.Add(wall), Mono: mono}
	}
	for name, c := range map[string]struct {
		next time.Duration // the wall clock's advance over a monotonic advance of 100 ms
		back time.Duration
		step bool
	}{
		"steady":           {100 * time.Millisecond, 0, false},
		"back 2.7 s":       {100*time.Millisecond - 2700*time.Millisecond, 2700 * time.Millisecond, true},
		"back by the line": {0, 0, false},
		"forward 5 s":      {5 * time.Second, 0, false},
	} {
		back, step := application.ClockStepBack(reading(0, 0), reading(c.next, 100*time.Millisecond))
		if step != c.step || back != c.back {
			t.Errorf("%s: got %v %v, want %v %v", name, back, step, c.back, c.step)
		}
	}
}
