package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A rig held on main's red has one landing no wait on that red may keep back: the
// open bug that carries it, once its fix is queued on the rig. Its landing is
// what moves main's head, so waiting for the head (mw-gq6.1704) or running the
// hold's tests on main alone before it (mw-gq6.1706) left lampas's carrier
// mw-y1k16cd queued, with 17 stories behind it, from 16:25Z on 24 November
// 2026; and a batch of the oldest six (batch_max) never held it, queued last
// (mw-gq6.1708). It lands first and alone, and its own gate runs the rig's tests,
// which prove its fix.

// redCarrierIn is the carrier of the hold line m records when it is among ids,
// the stories queued, and its landing is worth trying: a hold whose own batch
// was the carrier alone says its fix did not mend main's red, so it waits for
// main's head as before. A batch that held the carrier with other stories says
// nothing of it: any of them may have made the red, and the carrier was never
// tried alone, so it is landed alone and not left for the Mayor (batch 694 of
// lampas held mw-fnvjof.17.290 with five others, and the follower did not ask
// again for an hour, mw-gq6.1749).
func (m BatchMetric) redCarrierIn(ids []string) (string, bool) {
	if m.MainBug == "" || !slices.Contains(ids, m.MainBug) || slices.Equal(m.IDs, []string{m.MainBug}) {
		return "", false
	}
	return m.MainBug, true
}

// redCarrierDue says what a rig whose last batch was held on main's red does at
// a pass: waits is true when the rig is left be (main's head is where the batch
// held and the carrier is not queued), and carrier is the open carrier queued
// on it, to be landed alone, with main's head unchanged. A head that has moved
// is the old rule: the whole queue lands, the carrier first (leaveCarrierFirst).
//
// A rig whose last batch was not held on that red has a carrier too when a story
// of it is held on main's red by its own close-out and names a queued story as
// its fix (heldCarrier): that story is due at once, with no wait for batch_every.
func (b *BatchLandings) redCarrierDue(ctx context.Context, rig string, lines []BatchMetric, q batchQueue, settings domain.LandingSettings, holds *heldReads) (carrier string, waits bool) {
	if !b.waitsOnMain(ctx, rig, lines) {
		if settings.Mode == domain.LandingBatch {
			return heldCarrier(holds.read(ctx, b.Tracker), rig, q.ids), false
		}
		return "", false
	}
	held, _ := HeldOnMainRed(lines)
	if carrier, ok := held.redCarrierIn(q.ids); ok {
		return carrier, false
	}
	if settings.Mode == domain.LandingBatch {
		if carrier := heldCarrier(holds.read(ctx, b.Tracker), rig, q.ids); carrier != "" {
			return carrier, false
		}
	}
	return "", true
}

// MainRedHold is a story held on main's red by its own close-out (MainRedState):
// the rig its Path names and what it waits on, the bead that carries the fix, or
// several joined by MainRedCarrierSep.
type MainRedHold struct {
	ID   string
	Rig  string
	Wait string
}

// MainRedHoldReader is a tracker that reads, in one read, the stories not closed
// that wait on a bead by their mainred state (a value other than MainRedFixed):
// the follower asks it when a rig has a queue, to find the fix such stories wait
// on among the stories queued (heldCarrier). A tracker that is not one, or whose
// read fails, names no such fix, and the rig is due as it was.
type MainRedHoldReader interface {
	MainRedHolds(ctx context.Context) ([]MainRedHold, error)
}

// heldCarrier is the first of ids, the stories queued on rig, that a story of
// the rig held on main's red names as its fix, or "" when none does. Such a
// story is a carrier of main's red though no batch was held on it: the stories'
// own close-outs met the red (lampas, 18 December 2026: mw-fnvjof.17.480 queued
// at 05:59Z, with three stories held on it, waited batch_every to 06:29Z,
// mw-gq6.2031).
func heldCarrier(holds []MainRedHold, rig string, ids []string) string {
	named := map[string]bool{}
	for _, hold := range holds {
		if hold.Rig != rig || hold.Wait == MainRedFixed {
			continue
		}
		for _, bead := range strings.Split(hold.Wait, MainRedCarrierSep) {
			if bead = strings.TrimSpace(bead); bead != "" {
				named[bead] = true
			}
		}
	}
	for _, id := range ids {
		if named[id] {
			return id
		}
	}
	return ""
}

// heldReads is the stories held on main's red, read once in a pass and only when
// a rig that lands in batches asks: with no queue, or no such rig, none is read.
type heldReads struct {
	done  bool
	holds []MainRedHold
}

// read is the holds the tracker names, one read of it for the pass; none when the
// tracker reads none or its read fails.
func (h *heldReads) read(ctx context.Context, tracker BatchQueues) []MainRedHold {
	if !h.done {
		h.done = true
		if reader, ok := tracker.(MainRedHoldReader); ok {
			if holds, err := reader.MainRedHolds(ctx); err == nil {
				h.holds = holds
			}
		}
	}
	return h.holds
}

// landCarrier lands the carrier of main's red alone, on a host with room when
// the home is busy: mw land <rig> --only <carrier>. A follower with no scoped
// landing lands the queue, which takes the carrier first and alone.
func (b *BatchLandings) landCarrier(ctx context.Context, d batchDue) error {
	if b.LandScoped == nil {
		return b.landWhole(ctx, d)
	}
	return b.landScoped(ctx, d, LandScope{Only: []string{d.carrier}})
}

// leaveCarrierFirst puts the carrier of main's red, when it is queued for the
// rig's branch of the hold, ahead of the stories queued before it, and with no
// --only leaves nothing in the queue but it: a batch of the oldest stories would
// leave it out under batch_max, and one that held it with the rest would be one
// more gate on a red the carrier's own landing ends. The carrier is the one the
// rig's last batch was held on, or else the one a story of the rig held on main's
// red names as its fix (heldCarrier), as the follower lands it (mw-gq6.2035).
func (b BatchLand) leaveCarrierFirst(ctx context.Context, rig string, queue []BatchStory, report *BatchReport) []BatchStory {
	if len(queue) < 1 {
		return queue
	}
	carrier, said := "", ""
	if b.Metrics != nil {
		if held, ok := HeldOnMainRed(rigBatches(readBatches(ctx, b.Metrics), rig)); ok {
			if id, ok := held.redCarrierIn(storyIDs(queue)); ok {
				at := slices.IndexFunc(queue, func(s BatchStory) bool { return s.ID == id })
				if held.MainBranch == "" || queue[at].path.Branch == held.MainBranch {
					carrier, said = id, "as "+BatchLabel(rig, held.Batch)+" held it"
				}
			}
		}
	}
	if carrier == "" {
		var holds heldReads
		if carrier = heldCarrier(holds.read(ctx, b.Next.Tracker), rig, storyIDs(queue)); carrier == "" {
			return queue
		}
		said = "as the stories held on it by their own close-outs name it"
	}
	at := slices.IndexFunc(queue, func(s BatchStory) bool { return s.ID == carrier })
	first := queue[at]
	rest := slices.Concat(queue[:at:at], queue[at+1:])
	if len(b.Only) == 0 {
		if len(rest) > 0 {
			report.Notes = append(report.Notes, fmt.Sprintf("%s carries main's red %s, so it lands first and alone: the %d queued with it wait for the next batch", carrier, said, len(rest)))
		}
		return []BatchStory{first}
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s carries main's red %s, so it is put first in the batch", carrier, said))
	return slices.Concat([]BatchStory{first}, rest)
}
