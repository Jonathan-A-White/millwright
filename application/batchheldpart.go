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
// by the history (mw-gq6.2144). A part that ran clean with no line is waited for
// too, though a sibling left one (mw-gq6.2180).

// partUnseen is how a landing in parts ends when it failed and the history has
// no line of it: nothing says what held it, so it is neither split nor followed
// by the next part. had is how many lines the history had of part's stories
// alone (ids) as the landing began: every held story of the rig then rests until
// a line more of them arrives, or batch_every.
type partUnseen struct {
	had  int
	part []string
	err  error
}

func (e *partUnseen) Error() string { return e.err.Error() }

func (e *partUnseen) Unwrap() error { return e.err }

// landIDs lands ids as one batch, and returns how it ended: a *partUnseen when
// it failed with no line of those stories in the history since it began. A
// landing that ran nothing (ErrHostLost, ErrHandedOn) has no line to wait for,
// and one left running is told by the follower that comes back.
func (b *BatchLandings) landIDs(ctx context.Context, d batchDue, ids []string) error {
	had := b.linesWithin(ctx, d.rig, ids)
	queued, read := b.queuedOf(ctx, d.rig, ids)
	err := b.landScoped(ctx, d, LandScope{Only: ids})
	if err == nil {
		// A part that took nothing has no line to come.
		if left, again := b.queuedOf(ctx, d.rig, ids); !read || !again || left < queued {
			b.noteQuiet(ctx, d.rig, quietPart{ids: ids, had: had})
		}
		return nil
	}
	if errors.Is(err, ErrLeftRunning) || errors.Is(err, ErrHostLost) || errors.Is(err, ErrHandedOn) ||
		ctx.Err() != nil || b.linesWithin(ctx, d.rig, ids) > had {
		return err
	}
	b.say("%s: the history has no line of the landing of %s yet, so nothing is judged by it: no other part is begun until it arrives (or batch_every)", d.rig, strings.Join(ids, ", "))
	return &partUnseen{had: had, part: ids, err: err}
}

// queuedOf is how many of ids are in the rig's queue; false when it cannot be
// read.
func (b *BatchLandings) queuedOf(ctx context.Context, rig string, ids []string) (int, bool) {
	queues, err := b.queues(ctx)
	if err != nil {
		return 0, false
	}
	q := queues[rig]
	return len(q.among(ids)), true
}

// noteQuiet remembers a part that ran clean when the history has no line of it
// yet.
func (b *BatchLandings) noteQuiet(ctx context.Context, rig string, part quietPart) {
	if b.linesWithin(ctx, rig, part.ids) > part.had {
		return
	}
	b.say("%s: the history has no line of the clean landing of %s yet: the held stories rest until it arrives (or batch_every)", rig, strings.Join(part.ids, ", "))
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rest.quiet == nil {
		b.rest.quiet = map[string][]quietPart{}
	}
	b.rest.quiet[rig] = append(b.rest.quiet[rig], part)
}

// linesWithin is how many of the rig's batch lines are of stories of ids alone,
// as the line of a landing of ids is. A count of all the rig's lines would take
// another landing's line, arriving late, for this one's.
func (b *BatchLandings) linesWithin(ctx context.Context, rig string, ids []string) int {
	return countWithin(b.rigLines(ctx, rig), ids)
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
