package application

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// OverDamperMarker opens the comment Release writes on a story it releases past
// its rig's fix-queue limit (--over-damper).
const OverDamperMarker = "RELEASED OVER DAMPER:"

// checkFixQueue refuses the release of held stories that would take a rig's
// ready fix-lane stories past the limit the DAMPERS alarm rings at
// (LaneAlarms: more than FixLimit ready, zero reads
// DefaultDamperReadyFixesPerRig). The alarm is silent at N of N, which reads as
// room, so the release counts the stories it is about to un-hold with those
// already ready, a rig at a time, and says '<rig>: N of limit L' with N the
// stories ready now. A story that is not fix-lane (the DAMPERS lanes: below P1,
// not a parent, not for the Governor, not parked behind an event, and not a
// feature or a story a feature waits on) is not counted, and a story with
// unfinished waits is counted all the same, since it will be ready. Nothing has
// been released when it refuses. With OverDamper it writes the why on each
// story it lets through that was counted. A tracker whose work in hand cannot be
// read is a check missing, said, and the release goes on (mw-gq6.1868).
func (r Release) checkFixQueue(ctx context.Context, held []StoryDetail) error {
	if len(held) == 0 {
		return nil
	}
	work, err := r.Tracker.WorkInHand(ctx)
	if err != nil {
		r.print(fmt.Sprintf("WARN: the fix queue was not checked: reading what is in hand: %v\n", err))
		return nil
	}
	var graph []domain.GraphBead
	if r.Graph != nil {
		graph, _ = r.Graph.BeadGraph(ctx)
	}
	waited := laneWaits(graph)
	limit := DamperLimits{ReadyFixesPerRig: r.FixLimit}.orDefaults().ReadyFixesPerRig

	ready := map[string]int{}
	for _, d := range work.Ready {
		if shareEligible(d) && !inFeatureLane(d, waited) {
			ready[d.Merged().Rig]++
		}
	}
	adding := map[string][]string{}
	for _, d := range held {
		if rig := d.Merged().Rig; rig != "" && shareEligible(d) && !inFeatureLane(d, waited) {
			adding[rig] = append(adding[rig], d.Story.ID)
		}
	}
	var rigs []string
	for rig, ids := range adding {
		if ready[rig]+len(ids) > limit {
			rigs = append(rigs, rig)
		}
	}
	if len(rigs) == 0 {
		return nil
	}
	sort.Strings(rigs)
	var lines, flagged []string
	for _, rig := range rigs {
		lines = append(lines, fmt.Sprintf("%s · %s: %d of limit %d: release refused (%s would go to %d)",
			DamperFixQueue, rig, ready[rig], limit, strings.Join(adding[rig], ", "), ready[rig]+len(adding[rig])))
		flagged = append(flagged, adding[rig]...)
	}
	if strings.TrimSpace(r.OverDamper) == "" {
		return fmt.Errorf("releasing refused, nothing released: %s\nRelease anyway with --over-damper \"<why>\"",
			strings.Join(lines, "\n"))
	}
	for _, id := range flagged {
		note := fmt.Sprintf("%s %s", OverDamperMarker, strings.TrimSpace(r.OverDamper))
		if err := r.Tracker.CommentOnStory(ctx, id, note); err != nil {
			return fmt.Errorf("writing the reason for releasing %s over the fix queue: %w", id, err)
		}
	}
	return nil
}
