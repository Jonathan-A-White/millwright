package steps

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// heldPartsTimer stands in for the parts timer of mw talk wait (PartsTimer): it
// never goes off by the host's clock, only when a step lets it go, and a step
// lets it go once the wait has read every part the scenario indexed. A scenario
// about a part that never comes is about that part being said, not about how
// fast the host delivered the others, so a host that stalls between two parts
// cannot end the wait early.
type heldPartsTimer struct {
	// indexed is how many parts of a turn the scenario has indexed.
	indexed atomic.Int64

	mu   sync.Mutex
	held []func()
	read map[string]bool
}

// start is application.TalkWait's PartsTimer: it keeps what the timer would do
// until letGo.
func (h *heldPartsTimer) start(_ time.Duration, fire func()) func() {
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

// watching is cipher, noting each part of a turn the wait reads.
func (h *heldPartsTimer) watching(cipher application.Cipher) application.Cipher {
	return &partsReadCipher{Cipher: cipher, timer: h}
}

// partsReadCipher notes the parts the wait has decrypted, by their ciphertext.
type partsReadCipher struct {
	application.Cipher
	timer *heldPartsTimer
}

func (p *partsReadCipher) Decrypt(privKey, ciphertext string) (string, string, error) {
	text, from, err := p.Cipher.Decrypt(privKey, ciphertext)
	if err == nil && strings.Contains(text, `"parts":`) {
		p.timer.mu.Lock()
		if p.timer.read == nil {
			p.timer.read = map[string]bool{}
		}
		p.timer.read[ciphertext] = true
		p.timer.mu.Unlock()
	}
	return text, from, err
}

// holdsEveryPart reports whether the wait has read as many parts as were indexed.
func (h *heldPartsTimer) holdsEveryPart() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return int64(len(h.read)) >= h.indexed.Load() && len(h.held) > 0
}

// letGo sets off every timer the wait started and did not stop.
func (h *heldPartsTimer) letGo() {
	h.mu.Lock()
	held := h.held
	h.held = nil
	h.mu.Unlock()
	for _, fire := range held {
		fire()
	}
}

// letTheTimerGo waits until the wait holds every part indexed, then sets the
// parts timer off.
func (c *talkWaitContext) letTheTimerGo() error {
	if c.partsTimer == nil {
		return fmt.Errorf("no parts timer is held: the scenario did not say mw talk wait waits until its timer is let go")
	}
	if err := c.waitFor("the wait to hold every part indexed", c.partsTimer.holdsEveryPart); err != nil {
		return err
	}
	c.partsTimer.letGo()
	return nil
}
