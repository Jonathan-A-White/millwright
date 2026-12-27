package application

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
)

// A rig whose tests take longer than ShortRunOver a landing is to move to the
// short run, as the Governor was promised, and mw status names one that has not
// (mw-svhwiaj.52, docs/short-run-for-every-app.md): a rig whose landings of the
// last ShortRunDays days, ShortRunLandings of them or more, took a median of
// over ShortRunOver of tests (a close-out's gate_seconds), with no related-tests
// line in force and no no_short_run in its rig's file.
const (
	ShortRunOver     = 10 * time.Minute
	ShortRunDays     = 14
	ShortRunLandings = 5
)

// ShortRunWantedHeading begins the line of mw status for each such rig.
const ShortRunWantedHeading = "SHORT RUN WANTED"

// ShortRunWanted is one rig that wants a short run.
type ShortRunWanted struct {
	Rig string `json:"rig"`
	// MedianSeconds is the median of the tests' time of its Landings landings
	// of the last ShortRunDays days.
	MedianSeconds float64 `json:"median_seconds"`
	Landings      int     `json:"landings"`
}

// Line is what mw status prints of it after the heading.
func (w ShortRunWanted) Line() string {
	return fmt.Sprintf("%s: %d min of tests a landing (median of %d in %d days), and it has no short run (docs/short-run-for-every-app.md)",
		w.Rig, int(math.Round(w.MedianSeconds/60)), w.Landings, ShortRunDays)
}

// shortRunsWanted are the rigs of past that want a short run, by name. A rig
// has a line in force when this host's [related_tests] table names one, or when
// a batch of its landed on one within ShortRunDays, on whichever host lands it,
// since that table is each host's own. A rig among off, put back on its whole
// gate, is left to SHORT GATE OFF. A rig file that cannot be read says nothing:
// the line only tells.
func (s Status) shortRunsWanted(ctx context.Context, past []Benchmark, off []ShortGateOff) []ShortRunWanted {
	since := s.now().Add(-ShortRunDays * 24 * time.Hour)
	took := map[string][]float64{}
	for _, b := range past {
		if b.Landed && b.Rig != "" && !b.At.Before(since) {
			took[b.Rig] = append(took[b.Rig], b.GateSeconds)
		}
	}
	short := map[string]bool{}
	for rig := range s.RelatedTests {
		short[rig] = true
	}
	for _, line := range readBatches(ctx, s.Batches) {
		if line.GateKind == gateRelated && !line.At.Before(since) {
			short[line.Rig] = true
		}
	}
	for _, o := range off {
		short[o.Rig] = true
	}
	var wanted []ShortRunWanted
	for _, rig := range slices.Sorted(maps.Keys(took)) {
		times := took[rig]
		if short[rig] || len(times) < ShortRunLandings {
			continue
		}
		slices.Sort(times)
		median := (times[(len(times)-1)/2] + times[len(times)/2]) / 2
		if median <= ShortRunOver.Seconds() {
			continue
		}
		if s.Rules != nil {
			if required, _, err := landingRequirementsFrom(ctx, s.Rules, rig); err == nil && required.NoShortRun != "" {
				continue
			}
		}
		wanted = append(wanted, ShortRunWanted{Rig: rig, MedianSeconds: median, Landings: len(times)})
	}
	return wanted
}
