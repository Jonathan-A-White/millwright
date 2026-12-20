package steps

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// heldLimitTimer stands in for the time limit of mw talk wait (LimitTimer): it
// never goes off by the host's clock, only when a step lets it go, and a step
// lets it go once the wait has handled every event the backend sent. A scenario
// that ends on the limit is about what the wait did with what it was sent, not
// about how fast the host delivered it, so a host that stalls between the
// arming and the indexing cannot end the wait before the record.
type heldLimitTimer struct {
	// backend counts the message and Ideas only events queued for the wait;
	// handled is how many the wait has finished with.
	backend *talkBackend
	handled atomic.Int64

	mu   sync.Mutex
	held []func()
}

// start is application.TalkWait's LimitTimer: it keeps what the limit would do
// until letGo.
func (h *heldLimitTimer) start(_ time.Duration, fire func()) func() {
	var stopped atomic.Bool
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = append(h.held, func() {
		if !stopped.Load() {
			fire()
		}
	})
	return func() { stopped.Store(true) }
}

// letGo sets off every limit the wait started and did not stop.
func (h *heldLimitTimer) letGo() {
	h.mu.Lock()
	held := h.held
	h.held = nil
	h.mu.Unlock()
	for _, fire := range held {
		fire()
	}
}

// holdsEverythingSent reports whether the wait has handled every event sent and
// has its limit to be let go.
func (h *heldLimitTimer) holdsEverythingSent() bool {
	h.mu.Lock()
	started := len(h.held) > 0
	h.mu.Unlock()
	return started && h.handled.Load() >= h.backend.queued.Load()
}

// watching is stream, counting the events the wait has finished with.
func (h *heldLimitTimer) watching(stream application.PosternStream) application.PosternStream {
	return &handledStream{PosternStream: stream, timer: h}
}

type handledStream struct {
	application.PosternStream
	timer *heldLimitTimer
}

func (s *handledStream) Events(ctx context.Context, onEvent func(application.PosternEvent) error) error {
	return s.PosternStream.Events(ctx, func(e application.PosternEvent) error {
		err := onEvent(e)
		if e.Kind == application.PosternEventMessage || e.Kind == application.PosternEventIdeasOnly {
			s.timer.handled.Add(1)
		}
		return err
	})
}

// comeToItsLimit waits until the wait has handled every event sent, lets its
// limit go, and waits for the wait to end on it.
func (c *talkWaitContext) comeToItsLimit() error {
	if c.limitTimer != nil {
		if err := c.waitFor("the wait to handle every event sent", c.limitTimer.holdsEverythingSent); err != nil {
			return err
		}
		c.limitTimer.letGo()
	}
	select {
	case <-c.run.done:
		return c.run.err
	case <-time.After(talkWaitBudget):
		return fmt.Errorf("mw talk wait had not come to its time limit; so far it printed:\n%s", c.run.out.String())
	}
}
