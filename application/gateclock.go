package application

import (
	"fmt"
	"time"
)

// A whole run of the rig's tests made while the host's wall clock was stepping
// may be red for the clock alone, and its failing tests run alone are then not
// counted either (mw-gq6.2343), so nothing would speak for the story. Such a
// gate is run again whole, once, as one whose failing tests passed alone is
// (mw-gq6.2383): a story's (judgedBeforeTheLanding, landJudged) and a batch's
// (gateAgainOnTheBatch). Only that run counts, and a second red says the clock.

// sawSteps keeps what the watch on the clock saw of a run of the rig's tests
// that lasted watched: nothing unless it failed with the clock stepping.
func (g *gateRecord) sawSteps(steps int, watched time.Duration, checked Checked, err error) {
	g.stepped = 0
	if err == nil && !checked.NotRun && !checked.Passed && clockStepping(steps, watched) {
		g.stepped = steps
	}
}

// redByClock says the gate's last red may be the clock's and is to be run again
// for it: the clock was stepping, the gate has not already run its tests twice
// (reran), and no run alone that was counted failed one of them, on main or on
// the tree (alone).
func (g gateRecord) redByClock(alone aloneOnTheTree) bool {
	return g.stepped > 0 && !g.reran && len(alone.failed) == 0 && len(alone.mainFails) == 0
}

// steppedBack says the clock stepped back steps times while a run of what failed.
func (n Next) steppedBack(what string, steps int) string {
	return fmt.Sprintf("%s's wall clock stepped back %d %s while %s ran and failed, over %d an hour",
		n.Host, steps, plural(steps, "time", "times"), what, SuiteClockStepsAnHour)
}

// passedAfterSteps is the note of a gate run again for the clock that passed.
func (n Next) passedAfterSteps(id, what string, steps int, took time.Duration) string {
	return fmt.Sprintf("%s, so that red may be the clock's: run again whole, they passed in %s, and it is no verdict on %s",
		n.steppedBack(what, steps), gateWaited(took), id)
}

// failedAfterSteps says of a gate that failed again that it first failed with
// the clock stepping.
func (n Next) failedAfterSteps(what string, steps int) string {
	return n.steppedBack(what, steps) + ", and they failed again when run again whole: this red may be the clock's"
}
