package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// QueuedClock is how mw status writes the time a story was queued, and the
// time a batch began: the date and the minute, in UTC.
const QueuedClock = "2006-01-02 15:04Z"

// QueuedTooLongFactor is how many times its rig's batch_every a story may wait
// in the queue, with no batch running, before mw status raises QUEUED TOO LONG.
const QueuedTooLongFactor = 2

// BatchWait is what mw status says of a claimed story queued for batch landing
// (run=queued), whose lease has run out by design: it has no session while it
// waits for its batch, so a lapsed lease is no sign of a stuck claim
// (mw-gq6.604).
type BatchWait struct {
	// Since is when mw next queued the story, zero when it recorded none.
	Since time.Time
	// InBatchSince is when the batch-land job for the story's rig began
	// running, zero when none is running.
	InBatchSince time.Time
	// Batch is the number of the running batch the story's closing_out mark names,
	// 0 when the story carries none or it is an earlier batch's: the running batch
	// took the story only when the mark names one (mw-gq6.2114).
	Batch int
	// Landing says an `mw land` of the story's rig is alive on this host, though
	// no batch-land job event names the rig: the job names the rigs it was
	// scheduled for, and a pass lands a rig that fell due after (mw-gq6.858).
	// One begun by hand is known by this host's batch claim (mw-gq6.2294).
	Landing bool
	// GateHeldBy is whose gate holds the host's gate lock while the rig's lander
	// waits for it, empty when it does not wait.
	GateHeldBy string
	// LandingOn is the host another host's batch claim says the rig's batch is
	// landing on, when that is not this host: the home handed it there while it
	// was busy (mw-gq6.1616). It says where, in place of the gate the home's own
	// lander would wait for.
	LandingOn string
	// HeldOn is what the follower leaves the rig waiting on, when its last batch
	// was held on purpose: a host gap's bug to close, or main's head to move off
	// main's red. Empty when the rig waits for nothing (mw-gq6.1959).
	HeldOn string
	// TooLong says the story has waited past QueuedTooLongFactor times its
	// rig's batch_every with no batch running or landing, nor held on purpose.
	TooLong bool
	// Every is the rig's batch_every, the clock TooLong is judged by.
	Every time.Duration
}

// QueuedWait is what mw status and mw retry say of the queued story detail while
// the batch-land job for its rig has run since began (zero when none runs). The
// story is in the running batch only when its closing_out mark names a batch
// that took it after the job began: the mark's lease is not asked, since a long
// gate may outlast it while the same batch still runs, and a mark from before the
// job began is an earlier batch's, left behind (mw-gq6.2114).
func QueuedWait(detail StoryDetail, began time.Time) BatchWait {
	w := BatchWait{Since: detail.QueuedAt, InBatchSince: began}
	if mark := detail.ClosingOut; !began.IsZero() && mark.Batch > 0 && !mark.Since.Before(began) {
		w.Batch = mark.Batch
	}
	return w
}

// Lines are the lines printed under the story.
func (w BatchWait) Lines() []string {
	since := "queued for batch landing"
	if !w.Since.IsZero() {
		since += " since " + w.Since.UTC().Format(QueuedClock)
	}
	switch {
	case w.LandingOn != "":
		return []string{since + ", its batch landing on " + w.LandingOn}
	case w.GateHeldBy != "":
		return []string{since + ", its batch waiting for the gate held by " + w.GateHeldBy}
	case !w.InBatchSince.IsZero() && w.Batch > 0:
		return []string{fmt.Sprintf("%s, in batch %d, running since %s", since, w.Batch, w.InBatchSince.UTC().Format(QueuedClock))}
	case !w.InBatchSince.IsZero():
		return []string{since + ", waits for the next batch (one is running since " + w.InBatchSince.UTC().Format(QueuedClock) + ")"}
	case w.Landing:
		return []string{since + ", its batch is landing now"}
	case w.HeldOn != "":
		return []string{since + ", " + w.HeldOn}
	case w.TooLong:
		return []string{
			fmt.Sprintf("QUEUED TOO LONG: waiting past twice batch_every (%s) with no batch running", Clock(w.Every)),
			since,
		}
	}
	return []string{since + ": no session until its batch"}
}

// write prints the wait, indented.
func (w BatchWait) write(b *strings.Builder, pad string) {
	for _, line := range w.Lines() {
		wrapInto(b, pad, line)
	}
}

// batchWaits reads, for each claimed story in hand that is queued for batch
// landing on any host, what it waits for: since when, whether its rig's batch
// is running, whether it has waited too long. A rig whose file cannot be read
// is judged on its default batch_every; nothing here fails the report.
func (s Status) batchWaits(ctx context.Context, work WorkInHand) map[string]BatchWait {
	queued := work.Queued()
	if len(queued) == 0 {
		return nil
	}
	jobs := s.batchJobsRunning(ctx)
	landing := s.landingRigs(ctx)
	every := map[string]time.Duration{}
	now := s.now()
	lands := map[string]string{} // rig -> the other host its batch lands on
	waits := make(map[string]BatchWait, len(queued))
	queuedIn := map[string][]string{} // rig -> the ids of its queued stories
	for _, d := range queued {
		queuedIn[d.Merged().Rig] = append(queuedIn[d.Merged().Rig], d.Story.ID)
	}
	held := s.heldWaits(ctx, queuedIn)
	for rig := range queuedIn {
		if host := s.batchClaimedOn(ctx, rig, now); host != "" && host == s.Host {
			landing[rig] = true
		} else {
			lands[rig] = host
		}
	}
	holder := ""
	if s.GateHolder != nil && len(landing) > 0 {
		holder = s.GateHolder()
	}
	for _, d := range queued {
		rig := d.Merged().Rig
		if _, read := every[rig]; !read {
			every[rig] = domain.DefaultBatchEvery
			if s.Rules != nil {
				if rules, err := s.Rules.EpicRequirements(ctx, rig); err == nil {
					every[rig] = rules.LandingSettings().BatchEvery
				}
			}
		}
		w := QueuedWait(d, jobs[rig])
		w.Landing, w.Every = landing[rig], every[rig]
		w.LandingOn = lands[rig]
		if w.Landing && holder != "" && !ownBatch(holder, rig) {
			w.GateHeldBy = holder
		}
		w.HeldOn = held[rig]
		w.TooLong = w.InBatchSince.IsZero() && !w.Landing && w.LandingOn == "" && w.HeldOn == "" && !w.Since.IsZero() && now.Sub(w.Since) > QueuedTooLongFactor*w.Every
		waits[d.Story.ID] = w
	}
	return waits
}

// batchClaimedOn is the host whose live batch claim says rig's batch is landing
// on it, "" when none does or the claim cannot be read. This host's own counts
// as a landing of the rig here: every `mw land` takes it, one begun by hand too,
// which no Landings names (mw-gq6.2294).
func (s Status) batchClaimedOn(ctx context.Context, rig string, now time.Time) string {
	if s.Notes == nil {
		return ""
	}
	host, _ := BatchLandsOn(ctx, s.Notes, rig, now)
	return host
}

// landingRigs are the rigs with an `mw land` the follower began alive on this
// host: the landing itself is the sign the rig's queue is being landed, whatever
// the job's events name. A Landings that is absent or cannot be read names none.
func (s Status) landingRigs(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if s.Landings == nil {
		return out
	}
	names, err := s.Landings.Pending(ctx)
	if err != nil {
		return out
	}
	for _, name := range names {
		out[name] = true
	}
	return out
}

// ownBatch says the gate lock's holder is a batch of rig itself, the gate its
// own lander is running in (BatchLabel), not another gate it waits behind.
func ownBatch(holder, rig string) bool {
	return strings.HasPrefix(holder, "batch ") && strings.HasSuffix(holder, " of "+rig)
}

// batchRigNamed picks the rigs out of the reason a batch-land job was
// scheduled for: "landing of lampas (3 queued), millwright (1 queued, one at a
// time)".
var batchRigNamed = regexp.MustCompile(`([^\s,]+) \(\d+ queued`)

// batchJobsRunning is, for each rig, when a batch-land job that names it began
// running, read off the newest events the log keeps of each job (NewestOf): a
// job whose newest event says running is running now. The log is not scanned for
// them and no window is read: a batch runs for as long as its gate takes, and
// the factory writes events faster than that, so its running event falls out of
// any fixed window (mw-gq6.652, mw-gq6.655). A log that is absent or cannot be
// read names none. A batch runs since the first running event of its unbroken
// work: a follower that stopped while the work ran on apart from it
// (SpringLeftRunningDetail) writes running again when it is back, which is not
// a new batch (mw-gq6.2113). The rigs are read from the newest scheduled event that says
// what the pass is for: a pass the restarted follower runs again is scheduled
// with a reason that names no rig (mw-gq6.727).
func (s Status) batchJobsRunning(ctx context.Context) map[string]time.Time {
	return batchJobsRunning(ctx, s.Log)
}

// batchJobsRunning is Status.batchJobsRunning for any log, which mw retry reads
// too (mw-gq6.862).
func batchJobsRunning(ctx context.Context, log EventLog) map[string]time.Time {
	if log == nil {
		return nil
	}
	newest, err := NewestOf(ctx, log)
	if err != nil {
		return nil
	}
	out := map[string]time.Time{}
	for actor, j := range newest.Jobs {
		if !strings.HasPrefix(actor, BatchLandJobName+"@") || j.Last.To != events.JobRunning {
			continue
		}
		began := j.Began.Ts
		if j.Began.Seq == 0 {
			began = j.Running.Ts
		}
		for _, m := range batchRigNamed.FindAllStringSubmatch(j.Reasoned.Detail, -1) {
			if at, had := out[m[1]]; !had || began.Before(at) {
				out[m[1]] = began
			}
		}
	}
	return out
}

// BatchNoOutcomeHeading heads the section naming a batch's records directory
// that holds no outcome.txt while no mw land of its rig is running: the land
// died, and nothing else said so (mw-gq6.1264).
const BatchNoOutcomeHeading = "BATCH WITH NO OUTCOME"

// BatchRef names one batch of a rig: runs/batch/<rig>/<n>/.
type BatchRef struct {
	Rig    string
	Number int
}

// Path is the batch's directory from the vault's root.
func (b BatchRef) Path() string {
	return fmt.Sprintf("%s/%s/%d/", BatchDir, b.Rig, b.Number)
}

// Line is what mw status says of a batch with no outcome.
func (b BatchRef) Line() string {
	return fmt.Sprintf("%s holds no %s and no mw land of %s is running: the land died before it wrote one; its stories stay queued",
		b.Path(), BatchOutcomeFile, b.Rig)
}

// batchesWithoutOutcome are the batches BatchDirs finds with no outcome.txt whose
// rig has no mw land running or waiting to be collected (Landings), and no live
// batch claim of any host: one still running has no outcome yet, here or on
// another host, whose folder is read from origin (mw-gq6.2331). A claim run out
// or unreadable leaves the batch named. A Landings that cannot be read, or a
// vault that cannot be read, names none.
func (s Status) batchesWithoutOutcome(ctx context.Context) []BatchRef {
	if s.BatchDirs == nil {
		return nil
	}
	var alive map[string]bool
	if s.Landings != nil {
		names, err := s.Landings.Pending(ctx)
		if err != nil {
			return nil
		}
		alive = make(map[string]bool, len(names))
		for _, name := range names {
			alive[name] = true
		}
	}
	bare, err := s.BatchDirs.WithoutOutcome(ctx)
	if err != nil {
		return nil
	}
	var out []BatchRef
	for _, b := range bare {
		if !alive[b.Rig] && s.batchClaimedOn(ctx, b.Rig, s.now()) == "" {
			out = append(out, b)
		}
	}
	return out
}
