package application

import (
	"context"
	"testing"
	"time"
)

// lateRunSlot is a host whose one test-runner slot comes after waited, by the
// clock at.
type lateRunSlot struct {
	at     *time.Time
	waited time.Duration
}

func (lateRunSlot) Parts(string) []GatePart { return nil }

func (lateRunSlot) RunLine(context.Context, string, string, string) (Checked, error) {
	return Checked{}, nil
}

func (lateRunSlot) TryRunSlot(ctx context.Context, _ string) (context.Context, func(), bool, error) {
	return ctx, func() {}, false, nil
}

func (lateRunSlot) AwaitRunSlot(context.Context, string, func(string)) error { return nil }

func (s lateRunSlot) HoldRunSlot(ctx, _ context.Context, _ string, _ func(string)) (context.Context, func(), error) {
	*s.at = s.at.Add(s.waited)
	return ctx, func() {}, nil
}

// minuteChecks is the rig's tests, which take a minute by the clock at.
type minuteChecks struct{ at *time.Time }

func (c minuteChecks) Run(context.Context, string, string) (Checked, error) {
	*c.at = c.at.Add(time.Minute)
	return Checked{Passed: true}, nil
}

// mw-gq6.2305: the wait for a test-runner slot is none of the time kept for the
// rig's gate.
func TestTheTimeKeptForAWholeChecksGateIsWithoutItsWaitForATestRunnerSlot(t *testing.T) {
	at := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	k := Check{Parts: lateRunSlot{at: &at, waited: 3 * time.Minute}, CallNow: now, began: at}
	c := &closeOut{id: "mw-x.1"}
	n := Next{Checks: &runSlotChecks{k: k, c: c, inner: minuteChecks{at: &at}}, Now: now}

	if _, err := n.timedChecks(context.Background(), c, &NextReport{}, "", RelatedSpan{}); err != nil {
		t.Fatal(err)
	}

	if c.gate.seconds != 60 {
		t.Errorf("expected the gate's minute kept and not the 3m wait, kept %v seconds", c.gate.seconds)
	}
}
