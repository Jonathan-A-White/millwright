package application

import (
	"context"
	"fmt"
	"sort"

	"github.com/Jonathan-A-White/millwright/domain"
)

// CalmWaitGate is the name of the gate (DispatchGates) at which a host passes
// over a story of lower priority than an urgent close-out of its own that waits
// for the host to calm (mw-gq6.1939).
const CalmWaitGate = "calm-wait"

// CalmWaitHoldsAt is the least urgent priority a close-out waiting for calm
// holds lower-priority stories back at: P1. mw-2y20jqq, a P1 close-out, waited
// over 100 minutes for the Laptop to calm while dispatch there went on starting
// P2 and P3 sessions that kept it loaded; a P2 close-out waiting holds nothing.
const CalmWaitHoldsAt = 1

// calmWait is the most urgent close-out of this host waiting for calm, read
// once a pass from the host's close-out marks: none when held is false.
type calmWait struct {
	id       string
	priority int
	held     bool
}

// calmWaiting reads this host's close-out marks and keeps the most urgent one
// waiting for calm at CalmWaitHoldsAt or above, its priority read from the
// claims the pass has already read (claims), or from the tracker for a story
// not among them. A nil CloseOuts, marks that cannot be read, or a story whose
// priority cannot be read hold nothing back: dispatch is then as it was.
func (d Dispatch) calmWaiting(ctx context.Context, claims ...[]StoryDetail) calmWait {
	var wait calmWait
	for _, mark := range sortedCloseOuts(ctx, d.CloseOuts) {
		if !mark.Calming {
			continue
		}
		detail, ok := detailOf(mark.Story, claims...)
		if !ok {
			shown, err := d.Tracker.ShowStory(ctx, mark.Story)
			if err != nil {
				continue
			}
			detail = shown
		}
		if detail.Priority > CalmWaitHoldsAt || (wait.held && detail.Priority >= wait.priority) {
			continue
		}
		wait = calmWait{id: mark.Story, priority: detail.Priority, held: true}
	}
	return wait
}

// sortedCloseOuts is this host's close-out marks in story order, so that of
// two close-outs of one priority the same is named on every pass.
func sortedCloseOuts(ctx context.Context, marks CloseOutMarks) []CloseOutMark {
	if marks == nil {
		return nil
	}
	list, err := marks.Read(ctx)
	if err != nil {
		return nil
	}
	sorted := append([]CloseOutMark(nil), list...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Story < sorted[j].Story })
	return sorted
}

// detailOf finds story id among lists.
func detailOf(id string, lists ...[]StoryDetail) (StoryDetail, bool) {
	for _, list := range lists {
		for _, detail := range list {
			if detail.Story.ID == id {
				return detail, true
			}
		}
	}
	return StoryDetail{}, false
}

// passes passes detail over at the calm-wait gate when it is of lower priority
// than the close-out waiting for calm, and says so in report; a story of the
// close-out's own priority or higher is not held.
func (w calmWait) passes(detail StoryDetail, report *DispatchReport) bool {
	if !w.held || detail.Priority <= w.priority {
		return false
	}
	report.Passed = append(report.Passed, Passed{StoryID: detail.Story.ID, Gate: CalmWaitGate, Why: fmt.Sprintf(
		"a %s close-out waits for calm: %s, so a %s story is not started on this host to load it further",
		domain.PriorityLabel(w.priority), w.id, domain.PriorityLabel(detail.Priority))})
	return true
}
