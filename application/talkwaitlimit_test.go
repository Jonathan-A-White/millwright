package application_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// heldLimitTimer is a TalkWait.LimitTimer that keeps the limit until let go.
type heldLimitTimer struct {
	mu      sync.Mutex
	pending []func()
	given   time.Duration
}

func (h *heldLimitTimer) start(limit time.Duration, fire func()) func() {
	var stopped atomic.Bool
	h.mu.Lock()
	defer h.mu.Unlock()
	h.given = limit
	h.pending = append(h.pending, func() {
		if !stopped.Load() {
			fire()
		}
	})
	return func() { stopped.Store(true) }
}

func (h *heldLimitTimer) letGo() {
	h.mu.Lock()
	pending := h.pending
	h.pending = nil
	h.mu.Unlock()
	for _, fire := range pending {
		fire()
	}
}

// limitStream says hello, notes whether the wait was still on, lets the limit
// go and holds the stream open until the wait ends.
type limitStream struct {
	timer   *heldLimitTimer
	onAtHi  *bool
	letting func()
}

func (s limitStream) Events(ctx context.Context, onEvent func(application.PosternEvent) error) error {
	if err := onEvent(application.PosternEvent{Kind: application.PosternEventHello}); err != nil {
		return err
	}
	*s.onAtHi = ctx.Err() == nil
	s.timer.letGo()
	<-ctx.Done()
	return ctx.Err()
}

// A wait with a LimitTimer comes to its limit when the timer goes off, not by
// the host's clock: a limit of one nanosecond is still running when the stream
// is open, and ends on its limit, saying so, when the timer is let go.
func TestTalkWaitWithALimitTimerEndsOnItsLimitWhenTheTimerGoesOff(t *testing.T) {
	f := newTalkPosternFixture(t)
	timer := &heldLimitTimer{}
	var onAtHello bool
	var out strings.Builder
	report, err := application.TalkWait{
		Stream:      limitStream{timer: timer, onAtHi: &onAtHello},
		LimitTimer:  timer.start,
		Postern:     f.postern,
		Cipher:      apptest.NewFakeCipher(),
		Keys:        stubPosternKeys{pubKey: talkWaitMayorKey},
		Memory:      f.tracker,
		GovernorKey: talkWaitGovernorKey,
		Limit:       time.Nanosecond,
		MinBackoff:  5 * time.Millisecond,
		MaxBackoff:  5 * time.Millisecond,
		Out:         &out,
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("the wait: %v", err)
	}
	if !onAtHello {
		t.Errorf("expected the wait still on when the stream opened, its limit being held")
	}
	if timer.given != time.Nanosecond {
		t.Errorf("expected the timer given the wait's limit, got %s", timer.given)
	}
	if report.Turn != nil || !strings.Contains(out.String(), "the wait ended on its time limit") {
		t.Errorf("expected the wait to end on its time limit, got %+v and:\n%s", report, out.String())
	}
}
