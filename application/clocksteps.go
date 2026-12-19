package application

import (
	"context"
	"fmt"
	"time"
)

// The wall clock is read against the monotonic clock every ClockStepsInterval,
// and a step back of over ClockStepsLine in one interval is a step. The doctor's
// clock-steps check samples with them for 90 s of the hour, and a suite watches
// with them all through each command line it runs (mw-gq6.2050): the interval,
// the line and the arithmetic are written here and nowhere else. The desktop's
// WSL2 wall clock stepped back about 1.3 s roughly twice a minute (mw-3evcnk.7),
// which ordered tests read as a gap of -2815 ms (mw-xhtcup.20, mw-5r3p30.280).
const (
	ClockStepsInterval = 100 * time.Millisecond
	ClockStepsLine     = 100 * time.Millisecond
)

// ClockReading is the wall clock and the monotonic clock read together. Mono
// counts from any fixed start; only differences of it are read.
type ClockReading struct {
	Wall time.Time
	Mono time.Duration
}

// HostClock is the port both clocks are read and waited on through: Read reads
// them together, Sleep waits d and ends early with ctx.
type HostClock interface {
	Read() ClockReading
	Sleep(ctx context.Context, d time.Duration)
}

// ClockStep is one step back of the wall clock: the wall time it was read at, after
// the step, and how far back it went.
type ClockStep struct {
	At   time.Time
	Back time.Duration
}

// ClockStepBack compares two readings: the wall clock's advance less the monotonic
// clock's, negative past ClockStepsLine is a step back, and how far back it went is
// returned. A forward jump, or a step back of the line or less, is none.
func ClockStepBack(prev, next ClockReading) (time.Duration, bool) {
	if drift := next.Wall.Sub(prev.Wall) - (next.Mono - prev.Mono); drift < -ClockStepsLine {
		return -drift, true
	}
	return 0, false
}

// SampleClockSteps reads clock every ClockStepsInterval, from the reading it takes
// at once, until over says the sample is long enough (given the first reading and
// the latest) or ctx ends, and returns each step back it saw. It is not ok when ctx
// ended before over said so, with the steps seen so far.
func SampleClockSteps(ctx context.Context, clock HostClock, over func(began, now ClockReading) bool) (steps []ClockStep, ok bool) {
	prev := clock.Read()
	began := prev
	for !over(began, prev) {
		clock.Sleep(ctx, ClockStepsInterval)
		if ctx.Err() != nil {
			return steps, false
		}
		next := clock.Read()
		if back, step := ClockStepBack(prev, next); step {
			steps = append(steps, ClockStep{At: next.Wall, Back: back})
		}
		prev = next
	}
	return steps, true
}

// WatchClockSteps starts watching clock for steps back and returns what ends it:
// stop ends the watch, waits for it to have ended (nothing reads the clock after
// stop returns, and no goroutine is left behind) and returns the steps seen. The
// watch ends too when ctx does. A nil clock watches nothing.
func WatchClockSteps(ctx context.Context, clock HostClock) (stop func() []ClockStep) {
	if clock == nil {
		return func() []ClockStep { return nil }
	}
	ctx, cancel := context.WithCancel(ctx)
	var steps []ClockStep
	done := make(chan struct{})
	go func() {
		defer close(done)
		steps, _ = SampleClockSteps(ctx, clock, func(_, _ ClockReading) bool { return false })
	}()
	return func() []ClockStep {
		cancel()
		<-done
		return steps
	}
}

// SuiteClockStepsListed is how many of a run's steps back its result lists: the
// first of them. The count is of them all.
const SuiteClockStepsListed = 200

// SuiteClockStep is one step back of the host's wall clock while a suite ran: the
// wall time it was read at (UTC) and how far back it went, in milliseconds.
type SuiteClockStep struct {
	At string `json:"at"`
	Ms int64  `json:"ms"`
}

// SuiteClockSteps is what a suite's result says of the host's wall clock going
// back while its command lines ran: how many times, the largest in milliseconds,
// and the first SuiteClockStepsListed of them. A run with none keeps no such key.
type SuiteClockSteps struct {
	Count     int              `json:"count"`
	LargestMs int64            `json:"largest_ms"`
	Steps     []SuiteClockStep `json:"steps"`
}

// suiteClockSteps is steps as the result keeps them, nil when there are none.
func suiteClockSteps(steps []ClockStep) *SuiteClockSteps {
	if len(steps) == 0 {
		return nil
	}
	kept := &SuiteClockSteps{Count: len(steps)}
	for i, step := range steps {
		ms := step.Back.Round(time.Millisecond).Milliseconds()
		kept.LargestMs = max(kept.LargestMs, ms)
		if i < SuiteClockStepsListed {
			kept.Steps = append(kept.Steps, SuiteClockStep{At: step.At.UTC().Format("2006-01-02T15:04:05.000Z07:00"), Ms: ms})
		}
	}
	return kept
}

// Said is the one line a bug, a comment and the mail carry when the clock stepped
// back while the suite ran, or "" when it did not. The clock is said, never used
// to excuse a failure.
func (c *SuiteClockSteps) Said() string {
	if c == nil || c.Count == 0 {
		return ""
	}
	return fmt.Sprintf("The host's wall clock stepped back %d %s while the suite ran, the largest %.1f s: a failure of order, or of what is due now, may be the clock's and not the app's.",
		c.Count, plural(c.Count, "time", "times"), float64(c.LargestMs)/1000)
}
