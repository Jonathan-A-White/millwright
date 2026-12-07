package application

import "context"

// greenRecord is how a batch records the stories it landed before its fixer
// runs: the stories of the green part are on the target once the first push has
// been made, and the fixer that follows for a branch set aside a second time may
// take as long as a session does, so their records (the run state, the benchmark,
// the ledger line, its commit, the close) are not left to wait for it (mw-qqxlwm3.10).
// Run makes one before landIn; a batch with no fixer after its push never uses it.
type greenRecord struct {
	land   BatchLand
	rigDir string
	nr     *NextReport
	// tail is the walk of the landed tail begun for the green part, which
	// recordLanded goes on with for what the fixer merged and for the steps taken
	// once for the batch; nil until the green part has been recorded.
	tail *tail
}

// greenRecorder is what Run gives the report before it makes the batch.
func (b BatchLand) greenRecorder(rigDir string, nr *NextReport) *greenRecord {
	return &greenRecord{land: b, rigDir: rigDir, nr: nr}
}

// recordGreen takes the first group of the batch's landed tail (batchOrder) for
// each story merged so far, which is the green part when a fixer is about to be
// given the branches set aside. Nothing in that group undoes the landing or stops
// the rest; the groups taken once for the batch, which hold the merge slot through
// the rig's checkout and let it go before the smoke, are recordLanded's.
func (g *greenRecord) record(ctx context.Context, report *BatchReport) {
	if g == nil || g.tail != nil || !report.Landed {
		return
	}
	g.land.say("landed %s on %s at %s, %d stories; recording them before its fixer is given the rest", report.Label(), report.Target, shortCommit(report.Commit), len(report.Merged))
	t := &tail{n: g.land.Next, ctx: ctx, batch: &batchTail{land: g.land, report: report, nr: g.nr, rigDir: g.rigDir, together: mergedIDs(report.Merged)}}
	t.walkRecords()
	g.tail = t
}

// mergedIDs are the ids of stories, in order.
func mergedIDs(stories []BatchStory) []string {
	ids := make([]string, len(stories))
	for i, s := range stories {
		ids[i] = s.ID
	}
	return ids
}

// walkRecords takes the first group of batchOrder for each story the batch
// merged that it has not yet been taken for.
func (t *tail) walkRecords() {
	b := t.batch
	for ; b.recorded < len(b.report.Merged); b.recorded++ {
		s := b.story(b.recorded)
		for _, name := range batchOrder[0] {
			t.take(landedTailStep(name), s)
		}
	}
}
