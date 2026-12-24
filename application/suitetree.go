package application

import (
	"context"
	"fmt"
)

// SuiteTreeHolds is what SuiteTrees may also do: keep a run's tree that run's
// own for as long as the run lives (mw-svhwiaj.36). Every run of a rig and a
// kind cuts its tree at the one same place, so without it a second run takes the
// first's tree for one a killed run left.
type SuiteTreeHolds interface {
	// HoldTree takes the lock of the tree at dir without waiting, writing run as
	// who holds it. free is false, and holder names the run that has it, while
	// another does; a run that ended, or was killed, holds nothing.
	HoldTree(dir, run string) (release func(), holder string, free bool, err error)
}

// holdTree takes the tree at dir for the run of rig that prefix names, without
// waiting. Trees that hold none leave it free.
func (s Suite) holdTree(rig, dir, prefix string) (release func(), holder string, free bool, err error) {
	holds, ok := s.Trees.(SuiteTreeHolds)
	if !ok {
		return func() {}, "", true, nil
	}
	return holds.HoldTree(dir, s.runName(rig, prefix))
}

// runName is what a run is called to one that finds its tree held.
func (s Suite) runName(rig, prefix string) string {
	switch prefix {
	case ShadowTreePrefix:
		if s.Shadow != nil {
			return fmt.Sprintf("the shadow run of batch %d of %s", s.Shadow.Batch, rig)
		}
		return "the shadow run of " + rig
	case RecheckTreePrefix:
		return "a re-run on " + rig
	case TimingTreePrefix:
		return "the timing run of " + rig
	}
	return "the suite of " + rig
}

// ownTree waits until no other run of rig and of this kind, a suite or a shadow
// run, holds its tree, says whom it waits for, and holds the tree until release.
// The Suite it returns asks for it no second time.
func (s Suite) ownTree(ctx context.Context, rig string) (Suite, func(), error) {
	rigDir, known := s.Rigs[rig]
	if s.treeHeld || !known {
		return s, func() {}, nil
	}
	poll, notice := s.GateYieldPoll, s.GateNoticeEvery
	if poll <= 0 {
		poll = SuiteYieldPoll
	}
	if notice <= 0 {
		notice = CheckGateNoticeEvery
	}
	prefix, _ := s.tree()
	dir := WorktreeDir(rigDir, prefix+rig)
	saidAt, told := s.now(), false
	for {
		release, holder, free, err := s.holdTree(rig, dir, prefix)
		if err != nil {
			return s, nil, err
		}
		if free {
			s.treeHeld = true
			return s, release, nil
		}
		if !told || s.now().Sub(saidAt) >= notice {
			s.say("  wait    %s holds %s: waiting for it to end\n", holder, dir)
			saidAt, told = s.now(), true
		}
		if err := waitFor(ctx, poll); err != nil {
			return s, nil, fmt.Errorf("waiting for %s, which %s holds: %w", dir, holder, err)
		}
	}
}
