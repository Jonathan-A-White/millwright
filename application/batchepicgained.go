package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A batch asks whether an epic's landing story holds every step of its epic
// branch as it takes the story (lacksOfTheEpicWhy, in mergeAll), and a step may
// be pushed while the gate or the fixer runs. So it fetches and asks again
// before each push that would put such a story on the target (mw-svhwiaj.35).

// gainedSteps are those of stories that land an epic and now lack a commit of its
// branch at the origin, each with why in Why and LacksEpic set. It asks of the
// commit the batch merged, not of a story branch moved since, and fetches only
// when one of stories lands an epic.
func (b BatchLand) gainedSteps(ctx context.Context, rigDir string, stories []BatchStory, nr *NextReport) ([]BatchStory, error) {
	var epics, gained []BatchStory
	for _, s := range stories {
		if !s.OnTarget && epicLanding(b.storyCloseOut(s, rigDir)) {
			epics = append(epics, s)
		}
	}
	if len(epics) == 0 {
		return nil, nil
	}
	n := b.Next
	if err := n.fetchRetrying(ctx, nr, rigDir); err != nil {
		return nil, fmt.Errorf("the rig could not be brought up to date with %s to ask whether an epic gained a step: %w", n.remote(), err)
	}
	for _, s := range epics {
		asked := s
		if now, err := n.Landing.RefHead(ctx, rigDir, s.Branch); s.tip != "" && (err != nil || now != s.tip) {
			asked.Branch = s.tip
		}
		if why := b.lacksOfTheEpicWhy(ctx, rigDir, asked, nr); why != "" {
			s.Why, s.LacksEpic = why, true
			gained = append(gained, s)
		}
	}
	return gained, nil
}

// heldForAGainedStep is asked before the batch's first push. A batch that holds
// an epic's landing story lacking a step is not pushed: the story is set aside
// and counted, as one mergeAll set aside is, and the rest stay queued for a
// batch that is made and tested without it.
func (b BatchLand) heldForAGainedStep(ctx context.Context, rigDir string, report *BatchReport, nr *NextReport) bool {
	gained, err := b.gainedSteps(ctx, rigDir, report.Merged, nr)
	if err != nil {
		report.Held = fmt.Sprintf("nothing was pushed: %v", err)
		return true
	}
	if len(gained) == 0 {
		return false
	}
	var whys []string
	for _, s := range gained {
		b.countSetAside(ctx, &s, report, nil)
		report.SetAside = append(report.SetAside, s)
		report.Merged = slices.DeleteFunc(report.Merged, func(m BatchStory) bool { return m.ID == s.ID })
		b.noteGainedStep(ctx, report, s)
		whys = append(whys, s.ID+": "+s.Why)
	}
	report.Held = "an epic gained a step while the batch was made and tested, so nothing was pushed: " + strings.Join(whys, "; ")
	return true
}

// noteGainedStep says on story s why the batch that held it was not pushed. One
// set aside for the last time is told by handBackRepeaters instead, and one no
// longer queued is left alone.
func (b BatchLand) noteGainedStep(ctx context.Context, report *BatchReport, s BatchStory) {
	if s.ConflictSetAsides >= MaxBatchConflicts {
		return
	}
	n := b.Next
	comment := fmt.Sprintf("Set aside by %s: %s\nNothing of the batch was pushed. This story stays queued; if the next batch sets it aside too, it is handed back to a Builder.", report.Label(), s.Why)
	err := writeRetrying(ctx, n, nil, "the note on a story set aside", func() error {
		if err := n.Tracker.CommentOnStoryIfQueued(ctx, s.ID, comment); err != nil && !errors.Is(err, ErrStoryMovedOn) {
			return err
		}
		return nil
	})
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the note saying why %s was set aside could not be written on it: %v", s.ID, err))
	}
}
