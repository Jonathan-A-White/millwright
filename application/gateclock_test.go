package application_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-gq6.2383: the whole gate read no clock, so on a host whose clock steps a
// red made by the clock alone sent the story back, the run of the failing tests
// alone being not counted too (mw-gq6.2343).

// burstClock is a host's clocks that step back only when told to (burst), and
// then exactly as many times as told, all under the watch that is on them.
type burstClock struct {
	mu         sync.Mutex
	pending    int
	mono, skew time.Duration
	arm        chan int
	done       chan struct{}
}

func newBurstClock() *burstClock {
	return &burstClock{arm: make(chan int), done: make(chan struct{}, 1)}
}

func (c *burstClock) Read() application.ClockReading {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mono += application.ClockStepsInterval
	if c.pending > 0 {
		c.skew -= 200 * time.Millisecond
		if c.pending--; c.pending == 0 {
			c.done <- struct{}{}
		}
	}
	return application.ClockReading{Wall: time.Date(2026, 12, 29, 2, 0, 0, 0, time.UTC).Add(c.mono + c.skew), Mono: c.mono}
}

// Sleep is where a watch waits between readings: with no steps left to give, it
// waits here to be told of more, or for the watch to end.
func (c *burstClock) Sleep(ctx context.Context, _ time.Duration) {
	c.mu.Lock()
	pending := c.pending
	c.mu.Unlock()
	if pending > 0 {
		return
	}
	select {
	case n := <-c.arm:
		c.mu.Lock()
		c.pending = n
		c.mu.Unlock()
	case <-ctx.Done():
	}
}

// burst steps the wall clock back n times under the watch now on it, and fails
// the test when there is none.
func (c *burstClock) burst(t *testing.T, n int) {
	t.Helper()
	select {
	case c.arm <- n:
	case <-hangguard.After():
		t.Error("nothing was watching the host's clock while this ran")
		return
	}
	select {
	case <-c.done:
	case <-hangguard.After():
		t.Error("the watch on the host's clock did not read its steps")
	}
}

// stepsIn is a rig's tests during whose first run the clock steps back 25 times.
type stepsIn struct {
	application.Checks
	t     *testing.T
	clock *burstClock
	// at is which run of the tests the clock steps in, counted from 1.
	at, runs int
	// ran is called after each run, when it is given.
	ran func()
}

func (s *stepsIn) Run(ctx context.Context, rig, dir string) (application.Checked, error) {
	if s.runs++; s.runs == s.at {
		s.clock.burst(s.t, 25)
	}
	checked, err := s.Checks.Run(ctx, rig, dir)
	if s.ran != nil {
		s.ran()
	}
	return checked, err
}

// onASteppingHost watches clock and has it step while run at of the tests is
// made.
func onASteppingHost(t *testing.T, clock *burstClock, at int) func(*application.Next) {
	return func(n *application.Next) {
		n.Clock = clock
		n.Checks = &stepsIn{Checks: n.Checks, t: t, clock: clock, at: at}
	}
}

// underSteps is a run by name during which the clock steps back 25 times.
func underSteps(t *testing.T, clock *burstClock, run func() (application.NamedRun, error)) func() (application.NamedRun, error) {
	return func() (application.NamedRun, error) {
		clock.burst(t, 25)
		return run()
	}
}

// clockWords are what a note or a refusal says of a clock that was stepping.
var clockWords = []string{"laptop's wall clock stepped back 25 times", "over 20 an hour", "may be the clock's"}

func saysTheClock(t *testing.T, where, said string) {
	t.Helper()
	for _, want := range clockWords {
		if !strings.Contains(said, want) {
			t.Errorf("expected the %s to say %q, got:\n%s", where, want, said)
		}
	}
}

func TestAGateRedOnAHostWhoseClockStepsIsRunAgainOnce(t *testing.T) {
	// The worktree's gate: it is run again in the worktree (gateAgainOnTheTree).
	worktree := func(t *testing.T, passes []bool, named func(*burstClock) []func() (application.NamedRun, error)) worktreeAlone {
		t.Helper()
		clock := newBurstClock()
		gate := &aGateLoadedAsItFails{passes: passes, set: onASteppingHost(t, clock, 1)}
		return aWorktreeThatFails(t, gate, named(clock)...)
	}
	mainUncounted := func(clock *burstClock) []func() (application.NamedRun, error) {
		return []func() (application.NamedRun, error){underSteps(t, clock, namedFails)}
	}

	t.Run("a green second run of the worktree's gate lands the story", func(t *testing.T) {
		got := worktree(t, []bool{false, true}, mainUncounted)

		if got.err != nil || !got.report.Landed {
			t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
		}
		if got.gate.runs != 2 || len(got.named.asked) != 1 {
			t.Errorf("expected the gate run twice and one run by name, got %d and %q", got.gate.runs, got.named.asked)
		}
		saysTheClock(t, "notes", got.notes())
		for _, want := range []string{"its red is not counted", "the second run passed"} {
			if !strings.Contains(got.notes(), want) {
				t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
			}
		}
	})

	t.Run("a second red of the worktree's gate is refused, saying the clock", func(t *testing.T) {
		got := worktree(t, []bool{false}, mainUncounted)

		if got.report.Reason != application.ReasonTestsFail || got.report.MainRed != nil {
			t.Fatalf("expected the story refused as tests-fail, got reason %q, main red %+v, err %v", got.report.Reason, got.report.MainRed, got.err)
		}
		if got.gate.runs != 2 {
			t.Errorf("expected the gate run twice and no third time, got %d", got.gate.runs)
		}
		saysTheClock(t, "refusal", got.report.Why)
	})

	t.Run("a red the run alone on the tree counted is not run again", func(t *testing.T) {
		got := worktree(t, []bool{false, true}, func(*burstClock) []func() (application.NamedRun, error) {
			return []func() (application.NamedRun, error){namedPasses, namedFails}
		})

		if got.report.Reason != application.ReasonTestsFail || got.gate.runs != 1 {
			t.Errorf("expected the story refused after one run, got reason %q after %d, notes %q", got.report.Reason, got.gate.runs, got.report.Notes)
		}
	})

	t.Run("a steady clock adds no run and no word", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false, true}, set: func(n *application.Next) { n.Clock = newBurstClock() }}
		got := aWorktreeThatFails(t, gate, namedPasses, namedFails)

		if got.report.Reason != application.ReasonTestsFail || gate.runs != 1 {
			t.Errorf("expected the story refused after one run, got reason %q after %d", got.report.Reason, gate.runs)
		}
		if said := got.report.Why + got.notes(); strings.Contains(said, "clock") {
			t.Errorf("expected no word of the clock, got:\n%s", said)
		}
	})

	// The gate on the merged result: the landing is made once more.
	merged := func(t *testing.T, answers []bool) mergedAlone {
		t.Helper()
		clock := newBurstClock()
		// The worktree's run is the first and passes; the clock steps in the next.
		gate := &aHostLoadedByTheMergedGate{merged: answers}
		return aMergedResultClosedOut(t, gate,
			[]func() (application.NamedRun, error){underSteps(t, clock, namedFails)}, nil, testWriter{t},
			onASteppingHost(t, clock, 2),
			// The fake host would stay loaded after the second red, and a send-back
			// finds no room on a loaded host.
			func(n *application.Next) {
				n.Checks.(*stepsIn).ran = func() {
					if gate.runs == 3 {
						gate.load = 2
					}
				}
			})
	}

	t.Run("a green second run of the merged gate lands the story", func(t *testing.T) {
		got := merged(t, []bool{false, true})

		if got.err != nil || !got.report.Landed {
			t.Fatalf("expected the story landed, got err %v, reason %q, why %q, notes %q", got.err, got.report.Reason, got.report.Why, got.report.Notes)
		}
		if got.gate.runs != 3 || len(got.named.asked) != 1 {
			t.Errorf("expected the merged gate run twice and one run by name, got %d runs in all and %q", got.gate.runs, got.named.asked)
		}
		saysTheClock(t, "notes", got.notes())
	})

	t.Run("a second red of the merged gate sends the story back, saying the clock", func(t *testing.T) {
		got := merged(t, []bool{false})

		if got.report.Reason != application.ReasonMergedTestsFail || got.report.SentBack == "" || got.report.MainRed != nil {
			t.Fatalf("expected the story sent back, got reason %q, sent back %q, err %v", got.report.Reason, got.report.SentBack, got.err)
		}
		if got.gate.runs != 3 {
			t.Errorf("expected the merged gate run twice and no third time, got %d runs in all", got.gate.runs)
		}
		saysTheClock(t, "refusal", got.report.Why)
	})

	// A batch's gate, which sends no story back but starts a fixer for its red.
	batch := func(t *testing.T, passes []bool) aBatchSlowUnderLoad {
		t.Helper()
		clock := newBurstClock()
		a := aBatchThatFailsUnderLoad(t, passes, false, underSteps(t, clock, namedFails))
		onASteppingHost(t, clock, 1)(&a.land.Next)
		a.run(t)
		return a
	}

	t.Run("a green second run of a batch's gate lands the batch", func(t *testing.T) {
		a := batch(t, []bool{false, true})

		if !a.report.Landed || a.report.Held != "" {
			t.Fatalf("expected the batch landed, got held %q, notes %s", a.report.Held, a.notes())
		}
		if a.gate.runs != 2 || len(a.runner.Started()) != 0 {
			t.Errorf("expected the gate run twice and no fixer, got %d runs, started %v", a.gate.runs, a.runner.Started())
		}
		saysTheClock(t, "notes", a.notes())
	})

	t.Run("a second red of a batch's gate says the clock", func(t *testing.T) {
		a := batch(t, []bool{false})

		saysTheClock(t, "notes", a.notes())
		if strings.Count(a.notes(), "may be the clock's") != 1 {
			t.Errorf("expected the batch's gate run again for the clock once, got:\n%s", a.notes())
		}
	})
}

// testWriter prints what a close-out says to the test's log.
type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
