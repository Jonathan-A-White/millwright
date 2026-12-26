package application

import (
	"context"
	"errors"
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
	// unseen is, of each rig, the landings waited for that left no line in the
	// history yet, one beside another (mw-gq6.2263).
	unseen map[string][]unseenLanding
	// quiet is, for a rig whose landing in parts is running, the parts that
	// ended clean with no line yet (noteQuiet), until noteUnseen takes them.
	quiet map[string][]quietPart
}

// quietPart is a part of ids that ran clean, took a story and left no line:
// the history had had lines of those stories alone as it began.
type quietPart struct {
	ids []string
	had int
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
// arrives (noteUnseen keeps the wait). Of any other landing due rests the whole
// rig, as it does of either while the harness holds this host.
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
		delete(b.rest.parts, d.rig)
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

// unseenLanding is a landing which ended at at with no line in the history. The
// line waited for is one of its stories beyond the had there were: the line of a
// landing of the rest of the queue, which goes on meanwhile, is not it. Of a part
// that failed it is a line of part's stories alone, of any other landing a line
// naming any of took (a whole queue's line may name a story queued since). With
// neither known, of an adopted landing, begun by a follower before this one, it
// is any line beyond the lines the rig had, another landing's too. ids are the
// held stories of the landing, which rest meanwhile, of a failed part those of
// the parts it did not begin too. quiet are the parts that ran clean and left no
// line, each of whose lines is waited for too: a sibling's is not it
// (mw-gq6.2180).
type unseenLanding struct {
	lines int
	at    time.Time
	ids   []string
	part  []string
	took  []string
	had   int
	quiet []quietPart
}

// arrived says every line u waits for is among lines, the rig's.
func (u unseenLanding) arrived(lines []BatchMetric) bool {
	for _, q := range u.quiet {
		if countWithin(lines, q.ids) <= q.had {
			return false
		}
	}
	switch {
	case len(u.part) > 0:
		return countWithin(lines, u.part) > u.had
	case len(u.took) > 0:
		return countNaming(lines, u.took) > u.had
	}
	return len(lines) > u.lines
}

// countNaming is how many of lines name a story of ids.
func countNaming(lines []BatchMetric, ids []string) int {
	count := 0
	for _, line := range lines {
		if slices.ContainsFunc(line.IDs, func(id string) bool { return slices.Contains(ids, id) }) {
			count++
		}
	}
	return count
}

// took is the stories the landing d takes; nil of an adopted one, not known.
func (d batchDue) took() []string {
	switch {
	case d.adopted:
		return nil
	case d.carrier != "":
		return []string{d.carrier}
	case d.heldRed > 0:
		return d.held
	}
	return slices.DeleteFunc(slices.Clone(d.queue.ids), func(id string) bool { return slices.Contains(d.without, id) })
}

// rigLines is the batch lines the history has of rig. A landing's line is told
// by counting them, not by the newest time: a line's time is the clock of the
// host that wrote it.
func (b *BatchLandings) rigLines(ctx context.Context, rig string) []BatchMetric {
	return rigBatches(readBatches(ctx, b.History), rig)
}

// noteUnseen remembers the landing d, as whose beginning the history had the
// lines before of its rig, when it, or a clean part of it, has ended with no
// line of its own; err is how it ended. Of a part that failed with no line
// (*partUnseen) it is that part's line that is waited for. A wait for another
// landing's line, not yet here, is kept beside this one's (partsRested); beside
// one, a clean landing that took nothing is not waited for, having no line to
// come.
func (b *BatchLandings) noteUnseen(ctx context.Context, d batchDue, before []BatchMetric, err error) {
	after := b.rigLines(ctx, d.rig)
	var part *partUnseen
	errors.As(err, &part)
	nothing := err == nil && b.waitKept(d.rig) && b.tookNothing(ctx, d)
	b.mu.Lock()
	defer b.mu.Unlock()
	quiet := b.rest.quiet[d.rig]
	delete(b.rest.quiet, d.rig)
	waits := b.rest.unseen[d.rig]
	if !slices.ContainsFunc(waits, func(w unseenLanding) bool { return !w.arrived(after) }) {
		waits = nil
	}
	u := unseenLanding{lines: len(before), at: b.now(), took: d.took(), quiet: quiet}
	u.had = countNaming(before, u.took)
	// The held stories rest though a later line leaves the history with no batch
	// held red together.
	if d.heldRed > 0 && !d.adopted {
		u.ids = d.held
	}
	if part != nil {
		u.part, u.had = part.part, part.had
	}
	if part != nil || (!u.arrived(after) && !(nothing && len(waits) > 0)) {
		waits = append(waits, u)
	}
	if len(waits) == 0 {
		delete(b.rest.unseen, d.rig)
		return
	}
	if b.rest.unseen == nil {
		b.rest.unseen = map[string][]unseenLanding{}
	}
	b.rest.unseen[d.rig] = waits
}

// waitKept says a wait for a line is kept of rig.
func (b *BatchLandings) waitKept(rig string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.rest.unseen[rig]) > 0
}

// tookNothing says every story the landing d takes is still queued; false when
// that is not known.
func (b *BatchLandings) tookNothing(ctx context.Context, d batchDue) bool {
	took := d.took()
	left, read := b.queuedOf(ctx, d.rig, took)
	return read && len(took) > 0 && left == len(took)
}

// noteUnseenQuiet is noteUnseen of a landing that may still run apart, or whose
// host was lost: nothing is noted of it, but the clean parts before it that left
// no line are still waited for.
func (b *BatchLandings) noteUnseenQuiet(ctx context.Context, d batchDue, before []BatchMetric, err error) {
	b.mu.Lock()
	quiet := len(b.rest.quiet[d.rig])
	b.mu.Unlock()
	if quiet > 0 {
		b.noteUnseen(ctx, d, before, err)
	}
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
// for, all of held and of every landing waited for, and else those a part left
// queued. A landing is waited for, and a part's rest lasts, no longer than
// every, the rig's batch_every, and a part's ends too when another batch is held
// red together. together is 0 when none is. lines are the history's of the rig.
// b.mu is held.
func (b *BatchLandings) partsRested(rig string, together int, held, queued []string, lines []BatchMetric, every time.Duration, now time.Time) (parts, rested []string) {
	if waits, was := b.rest.unseen[rig]; was {
		waits = slices.DeleteFunc(waits, func(u unseenLanding) bool { return now.Sub(u.at) >= every })
		if slices.ContainsFunc(waits, func(u unseenLanding) bool { return !u.arrived(lines) }) {
			b.rest.unseen[rig] = waits
			for _, id := range queued {
				if slices.Contains(held, id) ||
					slices.ContainsFunc(waits, func(u unseenLanding) bool { return slices.Contains(u.ids, id) }) {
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
