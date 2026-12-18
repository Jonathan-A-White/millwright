package application

import (
	"context"
	"fmt"
)

// heldWaits reads, for each rig with a story queued for batch landing, what the
// follower leaves it waiting on when its last batch was held on purpose: the
// bug that carries a host's gap, or main's head to move off main's red. A rig
// the follower would land at its next pass has no entry, so a story queued long
// there is still called so (mw-gq6.1959). It reads the same lines the follower
// reads (HeldOnHostGap, HeldOnMainRed) and judges them as it does.
func (s Status) heldWaits(ctx context.Context, rigs map[string][]string) map[string]string {
	if s.Batches == nil || len(rigs) == 0 {
		return nil
	}
	all, err := s.Batches.Batches(ctx)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for rig, queued := range rigs {
		lines := rigBatches(all, rig)
		if bug, waits := openHostGapBug(ctx, s.Tracker, lines); waits {
			out[rig] = fmt.Sprintf("its batch held on a host's gap: waiting for %s to close", bug)
			continue
		}
		if say, waits := s.waitsOnMainsRed(ctx, rig, lines, queued); waits {
			out[rig] = say
		}
	}
	return out
}

// waitsOnMainsRed says the rig's last batch was held on main's own red and main's
// head is still the one it was held at, as BatchLandings.waitsOnMain judges it,
// unless the carrier of that red is queued, named by that batch's line or by a
// story held on main's red (heldCarrier): it is landed alone and does not wait
// (mw-gq6.1708, mw-gq6.2035). A head that cannot be read waits for nothing.
func (s Status) waitsOnMainsRed(ctx context.Context, rig string, lines []BatchMetric, queued []string) (string, bool) {
	held, ok := HeldOnMainRed(lines)
	if !ok || s.MainHead == nil || held.MainBranch == "" {
		return "", false
	}
	head, err := s.MainHead(ctx, rig, held.MainBranch)
	if err != nil || head == "" || head != held.MainHead {
		return "", false
	}
	if _, carried := held.redCarrierIn(queued); carried {
		return "", false
	}
	var holds heldReads
	if heldCarrier(holds.read(ctx, s.Tracker), rig, queued) != "" {
		return "", false
	}
	say := fmt.Sprintf("its batch held on main's red at %s: waiting for main's head to move", shortHead(held.MainHead))
	if held.MainBug != "" {
		say += ", carried by " + held.MainBug
	}
	return say, true
}

// shortHead is a commit's first seven characters.
func shortHead(head string) string {
	return head[:min(len(head), 7)]
}
