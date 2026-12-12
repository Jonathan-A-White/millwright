package application

import "context"

// waitsOnHostGap says the rig's last batch was held on a host's gap and the bug
// that carries it is still open. A gap is mended on the host, which never moves
// main's head, so the head is not what is waited for (mw-gq6.1958). A bug that
// cannot be read, or is gone, waits for nothing: the rig is landed as before.
func (b *BatchLandings) waitsOnHostGap(ctx context.Context, lines []BatchMetric) bool {
	held, ok := HeldOnHostGap(lines)
	if !ok {
		return false
	}
	beads, ok := b.Tracker.(CardBeads)
	if !ok {
		return false
	}
	found, err := beads.ShowBeads(ctx, []string{held.GapBug})
	if err != nil {
		return false
	}
	for _, d := range found {
		if d.Story.ID == held.GapBug {
			return !d.Closed()
		}
	}
	return false
}
