package application

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// landingEnd is what a landing in a pass says as its goroutine ends: the rig it
// was of, and whether the landing may still be running apart from the follower
// (ErrLeftRunning, ErrHostLost), in which case the rig is not begun again in
// this pass (mw-gq6.2048).
type landingEnd struct {
	rig       string
	runsApart bool
}

// landInPass is one rig's landing in a pass, from its start to its end: it lands
// the rig, notes a clean landing that took nothing, marks a failed one, and
// returns how it ended. A failed landing sets b.failed and a clean one that took
// nothing sets b.nothing, both before the pass is told the landing has ended, so
// that due keeps the rig back for BatchEvery and the pass cannot begin it again
// in a hot loop. ErrLeftRunning and ErrHostLost set neither: the first goes on
// apart and the follower that comes back tells it, the second ran no batch here
// (mw-d3n4ym0); the pass keeps its mark on the rig (landingEnd.runsApart).
func (b *BatchLandings) landInPass(ctx context.Context, d batchDue) (landingEnd, error) {
	end := landingEnd{rig: d.rig}
	err := b.landRig(ctx, d)
	if err == nil {
		b.noteNothingLanded(ctx, d)
		return end, nil
	}
	if errors.Is(err, ErrLeftRunning) || errors.Is(err, ErrHostLost) {
		end.runsApart = true
		return end, fmt.Errorf("landing %s: %w", d.rig, err)
	}
	b.mu.Lock()
	if b.failed == nil {
		b.failed = map[string]time.Time{}
	}
	b.failed[d.rig] = b.now()
	b.mu.Unlock()
	return end, fmt.Errorf("landing %s: %w", d.rig, err)
}
