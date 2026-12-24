package application

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// The landing of one part of a batch held red (landHeld), and what the history
// says of it. A part landed on another host writes its batch line there, and
// the home has it only once the vault brings it: until then nothing is judged
// by the history (mw-gq6.2144).

// partUnseen is how a landing in parts ends when it failed and the history has
// no line of it: nothing says what held it, so it is neither split nor followed
// by the next part. lines is how many lines the history had of the rig as the
// landing began, which noteUnseen counts from, and had how many of part's
// stories alone (ids): every held story of the rig then rests until a line more
// of them arrives, or batch_every.
type partUnseen struct {
	lines, had int
	part       []string
	err        error
}

func (e *partUnseen) Error() string { return e.err.Error() }

func (e *partUnseen) Unwrap() error { return e.err }

// landIDs lands ids as one batch, and returns how it ended: a *partUnseen when
// it failed with no line of those stories in the history since it began. A
// landing that ran nothing (ErrHostLost, ErrHandedOn) has no line to wait for,
// and one left running is told by the follower that comes back.
func (b *BatchLandings) landIDs(ctx context.Context, d batchDue, ids []string) error {
	lines, had := b.rigLineCount(ctx, d.rig), b.linesWithin(ctx, d.rig, ids)
	err := b.landScoped(ctx, d, LandScope{Only: ids})
	if err == nil || errors.Is(err, ErrLeftRunning) || errors.Is(err, ErrHostLost) || errors.Is(err, ErrHandedOn) ||
		ctx.Err() != nil || b.linesWithin(ctx, d.rig, ids) > had {
		return err
	}
	b.say("%s: the history has no line of the landing of %s yet, so nothing is judged by it: no other part is begun until it arrives (or batch_every)", d.rig, strings.Join(ids, ", "))
	return &partUnseen{lines: lines, had: had, part: ids, err: err}
}

// linesWithin is how many of the rig's batch lines are of stories of ids alone,
// as the line of a landing of ids is. A count of all the rig's lines would take
// another landing's line, arriving late, for this one's.
func (b *BatchLandings) linesWithin(ctx context.Context, rig string, ids []string) int {
	return countWithin(rigBatches(readBatches(ctx, b.History), rig), ids)
}

// countWithin is how many of lines are of stories of ids alone.
func countWithin(lines []BatchMetric, ids []string) int {
	count := 0
	for _, line := range lines {
		if len(line.IDs) > 0 && !slices.ContainsFunc(line.IDs, func(id string) bool { return !slices.Contains(ids, id) }) {
			count++
		}
	}
	return count
}

// landPart lands ids as one batch. A batch of several that ends held red, as
// the rig's last batch line says, is landed again one story at a time.
func (b *BatchLandings) landPart(ctx context.Context, d batchDue, ids []string) error {
	err := b.landIDs(ctx, d, ids)
	var unseen *partUnseen
	if err == nil || len(ids) < 2 || errors.Is(err, ErrLeftRunning) || errors.As(err, &unseen) || !b.heldRedAgain(ctx, d.rig, ids) {
		return err
	}
	for _, id := range ids {
		if err := b.landIDs(ctx, d, []string{id}); err != nil {
			return err
		}
	}
	return nil
}

// heldRedAgain says the rig's last batch line is a batch held red of exactly
// ids.
func (b *BatchLandings) heldRedAgain(ctx context.Context, rig string, ids []string) bool {
	lines := rigBatches(readBatches(ctx, b.History), rig)
	if len(lines) == 0 {
		return false
	}
	last := lines[len(lines)-1]
	if !last.heldRed() || len(last.IDs) != len(ids) {
		return false
	}
	for _, id := range last.IDs {
		if !slices.Contains(ids, id) {
			return false
		}
	}
	return true
}
