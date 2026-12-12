package application

import "context"

// waitsOnHostGap says the rig's last batch was held on a host's gap and the bug
// that carries it is still open. A gap is mended on the host, which never moves
// main's head, so the head is not what is waited for (mw-gq6.1958). A bug that
// cannot be read, or is gone, waits for nothing: the rig is landed as before.
func (b *BatchLandings) waitsOnHostGap(ctx context.Context, lines []BatchMetric) bool {
	_, waits := openHostGapBug(ctx, b.Tracker, lines)
	return waits
}

// openHostGapBug is the bug that carries the host gap the rig's last batch was
// held on, when it is still open: the rig waits for it. tracker is read for the
// bug through CardBeads; one that offers none, a bug that cannot be read and a
// bug that is gone wait for nothing.
func openHostGapBug(ctx context.Context, tracker any, lines []BatchMetric) (string, bool) {
	held, ok := HeldOnHostGap(lines)
	if !ok {
		return "", false
	}
	beads, ok := tracker.(CardBeads)
	if !ok {
		return "", false
	}
	found, err := beads.ShowBeads(ctx, []string{held.GapBug})
	if err != nil {
		return "", false
	}
	for _, d := range found {
		if d.Story.ID == held.GapBug {
			return held.GapBug, !d.Closed()
		}
	}
	return "", false
}
