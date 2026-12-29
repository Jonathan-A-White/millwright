package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// noFault says the batch was held and it is no fault of its stories: it was
// handed on before its gate, the host gave way or was still busy before any fixer
// started, or main's own red (or a host gap) failed it with no fixer run. Nothing
// of theirs failed, every story stays queued, and the next batch, or the carrier
// bug of main's red, is the word the Mayor has (mw-gq6.1925). It is the one
// reading of keepRecords, keepMetric and mailTheMayor.
func (r BatchReport) noFault() bool {
	return r.Held != "" && !r.Landed && (r.handedOn || r.leftQueued || r.HeldOnMainRed)
}

// asksNothing says the batch's mail would ask the Mayor for nothing, all it
// tells being in mw's hands (mw-gq6.2371):
//   - held by no fault of its stories (noFault): it is told by the one that takes
//     them or by the carrier bug of main's red, the far host's batch for one
//     handed on (mw-gq6.1919), the next batch for one the host gave way under
//     (mw-gq6.1923), the carrier bug for one held on main's red (mw-gq6.1925);
//   - landed, with every story set aside handed back to a Builder to rebase;
//   - held while its fixer waits out a stop of the harness's until a set time,
//     after which it is tried again. An expired login is no such stop: only a
//     person logging in again ends it, and this mail is what says so.
func (r BatchReport) asksNothing() bool {
	switch {
	case r.noFault():
		return true
	case r.Landed:
		queued, _ := r.setAsideSplit()
		return len(queued) == 0
	}
	f := r.Fixer
	return r.Held != "" && f != nil && f.Stopped != nil && f.Stopped.Reason != ReasonLoginExpired
}

// isHostFarOverBeforeTheRun says err is a HostBusyError of a wait that ran out
// with the host far over its cores, so that no run of the rig's tests was made.
// One of a run that was made and failed with the host far over when it ended
// (After) is a red batch whose gate log is kept and mailed (mw-gq6.1928).
func isHostFarOverBeforeTheRun(err error) bool {
	var busy HostBusyError
	return errors.As(err, &busy) && !busy.After
}

// ranNothing says a no-fault held batch ran no gate and so left nothing to keep:
// no records, no metrics line and no batch number. One held on main's red ran its
// gate, and its line is what the rule that waits on main's head reads (mw-gq6.1704),
// so it keeps both.
func (r BatchReport) ranNothing() bool { return r.noFault() && !r.HeldOnMainRed }

// BatchGivenBack is the part of a batch's records that takes a batch back: a
// batch that ran nothing and is no fault of its stories (BatchReport.noFault)
// gives its directory and its number back, as if it had not begun
// (mw-gq6.1925). A BatchRecords that is also BatchGivenBack is asked after such a
// batch has been held.
type BatchGivenBack interface {
	// GiveBackBatch removes the batch's directory when it holds nothing of the
	// batch's own, and gives its number back to those that number batches, when
	// no other batch has taken a higher one. A directory that holds a file is
	// kept, and the error says so.
	GiveBackBatch(ctx context.Context, rig string, number int) error
}

// giveBackNumber gives back the number of a batch that kept nothing, when the
// records can take it back (BatchGivenBack). A number that cannot be given back is
// a note: the batch is held as it is, with a gap in the numbers.
func (b BatchLand) giveBackNumber(ctx context.Context, report *BatchReport) {
	giving, ok := b.Records.(BatchGivenBack)
	if !ok || report.Number < 1 {
		return
	}
	if err := giving.GiveBackBatch(ctx, report.Rig, report.Number); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the number of %s could not be given back: %v", report.Label(), err))
		return
	}
	report.forgetNumber()
}

// forgetNumber takes the number of a batch that gave it back out of the batch and
// of what it has said of itself so far (its Held line and its notes): the next
// batch takes that number, and two batches must not read as one (mw-gq6.1929).
func (r *BatchReport) forgetNumber() {
	was := r.Label()
	r.Number = 0
	now := r.Label()
	r.Held = strings.ReplaceAll(r.Held, was, now)
	for i, note := range r.Notes {
		r.Notes[i] = strings.ReplaceAll(note, was, now)
	}
}

// gateRanNothing says the gate g was refused before it ran, in a way that leaves
// the batch no fault of its stories and with nothing to keep (handed on, the host
// giving way or still busy, or far over its cores with no run made), as landIn
// reads it, so that the line that tells how the gate ended need not name a number
// the batch will give back.
func (r BatchReport) gateRanNothing(g gated) bool {
	if g.Err == nil || r.leftOutRed || r.ranAgain || r.Fixer != nil {
		return false
	}
	return errors.Is(g.Err, ErrHandedOn) || isGivesWay(g.Err) || isHostStillBusy(g.Err) || isHostFarOverBeforeTheRun(g.Err) || isInstallHung(g.Err)
}

// keepMetric appends the batch's line to metrics/factory.jsonl and names the
// file among the batch's records to commit. One that cannot be written is a note: the batch is landed, or held, as it is.
func (b BatchLand) keepMetric(ctx context.Context, report *BatchReport) {
	if b.Metrics == nil {
		return
	}
	// A batch handed on, or left queued for the host's sake, landed nothing and is
	// no fault of its stories: its line would read as a held batch to
	// BatchLandings.History, and the batch that takes the stories is the one line
	// for them (mw-gq6.1922, mw-gq6.1925).
	if report.ranNothing() {
		return
	}
	if err := b.Metrics.AppendBatch(ctx, report.Metric(b.Next.now())); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the metrics line of %s could not be kept: %v", report.Label(), err))
		return
	}
	// Committed with the batch's records, so that the sync carries it to the
	// other hosts (mw-gq6.1462).
	report.Records = append(report.Records, MetricsFile)
}
