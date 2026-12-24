package application

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// What rests of a batch held red whose stories land again in parts, and only
// that (mw-gq6.2141): a part that took nothing, the stories of a landing in
// parts that failed (mw-gq6.2159), and every part while the history lacks the
// line of a landing just waited for, which another host may write minutes later.
// The rest of the queue lands meanwhile, without them.

// partsRest is what the follower holds back of each rig's held batches.
type partsRest struct {
	// parts is the stories a landing in parts left queued: one that ran clean
	// over them, or one that failed.
	parts map[string]restedParts
	// unseen is a landing waited for that left no line in the history yet.
	unseen map[string]unseenLanding
}

// restedParts is the stories of batch, a batch held red together, that a part
// left queued, and when. Of a failed one they rest though the history no longer
// has a batch held red together: nothing else holds them back.
type restedParts struct {
	batch  int
	ids    []string
	at     time.Time
	failed bool
}

// failedLanding is when a rig's landing last failed, and whether it was one in
// parts.
type failedLanding struct {
	at      time.Time
	inParts bool
}

// noteFailed marks a rig whose landing failed. Of a landing in parts its held
// stories rest for batch_every, and nothing else of the rig's queue
// (mw-gq6.2159); of a part with no line in the history (unseen), until that
// arrives. Of any other landing due rests the whole rig, as it does of either
// while the harness holds this host.
func (b *BatchLandings) noteFailed(d batchDue, unseen *partUnseen) {
	b.mu.Lock()
	defer b.mu.Unlock()
	inParts := d.heldRed > 0 && b.LandScoped != nil
	if b.failed == nil {
		b.failed = map[string]failedLanding{}
	}
	b.failed[d.rig] = failedLanding{at: b.now(), inParts: inParts}
	if !inParts {
		return
	}
	if unseen != nil {
		if b.rest.unseen == nil {
			b.rest.unseen = map[string]unseenLanding{}
		}
		delete(b.rest.parts, d.rig)
		b.rest.unseen[d.rig] = unseenLanding{lines: unseen.lines, at: b.now(), ids: d.held, part: unseen.part, had: unseen.had}
		return
	}
	b.restParts(d.rig, restedParts{batch: d.heldRed, ids: d.held, at: b.now(), failed: true})
}

// restParts rests the stories e names of rig. b.mu is held.
func (b *BatchLandings) restParts(rig string, e restedParts) {
	if b.rest.parts == nil {
		b.rest.parts = map[string]restedParts{}
	}
	b.rest.parts[rig] = e
}

// unseenLanding is how many lines the rig had before a landing, which ended at
// at with no line more. Of a part that failed, ids are the held stories of its
// landing, those of the parts it did not begin too, and the line waited for is
// one of part's stories beyond the had there were: the line of a landing of the
// rest of the queue, which goes on meanwhile, is not it.
type unseenLanding struct {
	lines int
	at    time.Time
	ids   []string
	part  []string
	had   int
}

// arrived says the line u waits for is among lines, the rig's.
func (u unseenLanding) arrived(lines []BatchMetric) bool {
	if len(u.part) > 0 {
		return countWithin(lines, u.part) > u.had
	}
	return len(lines) > u.lines
}

// rigLineCount is how many batch lines the history has of rig. A count, not the
// newest time: a line's time is the clock of the host that wrote it.
func (b *BatchLandings) rigLineCount(ctx context.Context, rig string) int {
	return len(rigBatches(readBatches(ctx, b.History), rig))
}

// noteUnseen remembers a rig whose landing, which the history had before lines
// of as it began, has ended with no line more.
func (b *BatchLandings) noteUnseen(ctx context.Context, rig string, before int) {
	after := b.rigLineCount(ctx, rig)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.rest.unseen[rig].part) > 0 {
		return // a failed part's line is still waited for (partsRested)
	}
	if after > before {
		delete(b.rest.unseen, rig)
		return
	}
	if b.rest.unseen == nil {
		b.rest.unseen = map[string]unseenLanding{}
	}
	b.rest.unseen[rig] = unseenLanding{lines: before, at: b.now()}
}

// noteTookNothing is what a clean landing left queued: of a landing in parts,
// those of its stories still queued rest, and the rest of the queue does not;
// of any other, the whole rig (noteNothingLanded).
func (b *BatchLandings) noteTookNothing(ctx context.Context, d batchDue) {
	if d.heldRed == 0 || b.LandScoped == nil {
		b.noteNothingLanded(ctx, d)
		return
	}
	queues, err := b.queues(ctx)
	if err != nil {
		return
	}
	q := queues[d.rig]
	left := q.among(d.held)
	if len(left) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.restParts(d.rig, restedParts{batch: d.heldRed, ids: left, at: b.now()})
}

// partsRested divides held, the queued stories of the rig's batch together held
// red, into those to land in parts now, and gives the stories of queued, the
// rig's whole queue, that rest: while the history lacks a landing just waited
// for, all of held and of that landing's, and else those a part left queued.
// Either rest ends after
// every, the rig's batch_every, and a part's when another batch is held red
// together. together is 0 when none is. lines are the history's of the rig. b.mu
// is held.
func (b *BatchLandings) partsRested(rig string, together int, held, queued []string, lines []BatchMetric, every time.Duration, now time.Time) (parts, rested []string) {
	if u, was := b.rest.unseen[rig]; was {
		if !u.arrived(lines) && now.Sub(u.at) < every {
			for _, id := range queued {
				if slices.Contains(held, id) || slices.Contains(u.ids, id) {
					rested = append(rested, id)
				}
			}
			return nil, rested
		}
		delete(b.rest.unseen, rig)
	}
	e, was := b.rest.parts[rig]
	if !was {
		return held, nil
	}
	if (together != 0 && e.batch != together) || now.Sub(e.at) >= every {
		delete(b.rest.parts, rig)
		return held, nil
	}
	if together == 0 && !e.failed {
		return held, nil
	}
	for _, id := range held {
		if !slices.Contains(e.ids, id) {
			parts = append(parts, id)
		}
	}
	for _, id := range queued {
		if slices.Contains(e.ids, id) {
			rested = append(rested, id)
		}
	}
	return parts, rested
}

// dueWithout is the landing of the queue of a rig but the stories rested, when
// what is left of it is due by the rig's own keys.
func dueWithout(rig string, q batchQueue, rested []string, settings domain.LandingSettings, now time.Time) (batchDue, bool) {
	var queued int
	var oldest time.Time
	for _, id := range q.ids {
		if slices.Contains(rested, id) {
			continue
		}
		if at := q.times[id]; queued == 0 || at.Before(oldest) {
			oldest = at
		}
		queued++
	}
	if queued == 0 || !BatchDue(settings, queued, oldest, now) {
		return batchDue{}, false
	}
	return batchDue{rig: rig, queued: queued, queue: q, without: rested}, true
}

// pending gives each rig of this host whose landing is pending (Pending) that
// landing and no other, first in due, on the home only: a landing begun by a
// follower before this one is waited for whether or not its queue is due now, and
// is never taken for the landing of a part asked for after it (mw-gq6.2141).
func (b *BatchLandings) pending(ctx context.Context, due []batchDue) ([]batchDue, error) {
	if b.Pending == nil {
		return due, nil
	}
	names, err := b.Pending(ctx)
	if err != nil {
		return due, fmt.Errorf("reading the landings in flight: %w", err)
	}
	var adopt []batchDue
	rigs := b.rigs()
	for _, name := range names {
		if _, here := rigs[name]; here {
			adopt = append(adopt, batchDue{rig: name, adopted: true})
		}
	}
	if len(adopt) == 0 {
		return due, nil
	}
	if at, err := b.Home(ctx); err != nil || !at {
		return due, err
	}
	for _, d := range due {
		if !slices.ContainsFunc(adopt, func(a batchDue) bool { return a.rig == d.rig }) {
			adopt = append(adopt, d)
		}
	}
	return adopt, nil
}
