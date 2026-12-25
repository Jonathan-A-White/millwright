package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// ShadowSuiteJobName is the name of the follower's job that makes the shadow
	// runs: its events' actor is shadow@<host>.
	ShadowSuiteJobName = "shadow"

	// NightlyShadowKind is what a shadow run is called where a host is chosen for it.
	NightlyShadowKind = "shadow run"

	// ShadowRetryAfter is how long a shadow run that kept no record is left before
	// it is tried again, and ShadowGiveUpAfter how long after its landing a batch
	// whose run failed again is given up, recorded as not run, so that one commit
	// that cannot be tested does not keep the rest from being checked.
	ShadowRetryAfter  = time.Hour
	ShadowGiveUpAfter = 72 * time.Hour

	// ShadowRecordWait is how long the record of a run another host made may take to
	// reach this one by the vault's sync before the run is taken for lost.
	ShadowRecordWait = 24 * time.Hour
)

// ShadowSuites is the follower's job that, on the home, makes the shadow runs of
// each rig the [shadow_suite] table names (mw-svhwiaj.5): `<rig> = 10` is its
// first ten short landings, each checked once, oldest first and one at a time. It
// reads the batches' lines, so a batch any host landed is checked, and no landing
// knows of it. After the last it mails the Mayor the table; after the second real
// miss it mails that the rig is on its whole gate again, and starts no more.
type ShadowSuites struct {
	// First is the [shadow_suite] table, read on every pass: how many of each
	// rig's short landings are checked. A rig it does not name is left alone.
	First   func() (map[string]int, error)
	Batches BatchHistory
	Records ShadowRecords
	Files   VaultFiles
	Mailbox Mailbox
	Home    func(ctx context.Context) (bool, error)
	// Here makes the run on this host and There on another, each apart from the
	// follower and waited for: mw suite <rig> --shadow <batch>.
	Here  func(ctx context.Context, rig string, batch BatchMetric) error
	There func(ctx context.Context, host, rig string, batch BatchMetric) error
	// Running says which batch of a rig has a shadow run still going on this
	// host, begun by this follower or an earlier one, and Await waits for that run
	// and begins none (mw-svhwiaj.36). nil Running knows of none.
	Running func(ctx context.Context, rig string) (batch int, running bool, err error)
	Await   func(ctx context.Context, rig string, batch int) error
	// Where chooses the other host, while the home is busy and one has room.
	Where NightlyPlace
	Host  string
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu sync.Mutex
	// waits says, by commit, when a run begun by this follower that left no record
	// here may be made again.
	waits map[string]time.Time
}

// shadowWork is what a rig has to be done: a mail to be sent, or a batch checked.
type shadowWork struct {
	rig    string
	first  int
	series shadowSeries
	tell   string
	batch  *BatchMetric
	// going says batch's run is under way here already, begun by an earlier
	// follower, and is only waited for.
	going bool
}

func (j *ShadowSuites) now() time.Time {
	if j.Now != nil {
		return j.Now().UTC()
	}
	//mw:realclock the default of the injected Now, used where none is set
	return time.Now().UTC()
}

// Job is the follower's job: no event springs it, every pass asks whether a rig
// has a batch to be checked or a mail to be sent.
func (j *ShadowSuites) Job() SpringJob {
	return SpringJob{
		Name:        ShadowSuiteJobName,
		About:       "after a batch of a rig in [shadow_suite] lands on its short gate",
		TellFailure: true,
		ProbeFirst:  true,
		Probe: func(ctx context.Context) (string, bool) {
			work, _ := j.work(ctx)
			var said []string
			for _, w := range work {
				if w.batch != nil {
					said = append(said, fmt.Sprintf("batch %d of %s", w.batch.Batch, w.rig))
				} else {
					said = append(said, "the mail about "+w.rig)
				}
			}
			return "shadow run: " + strings.Join(said, ", "), len(said) > 0
		},
		Run: j.run,
	}
}

// work is what is to be done now, one thing for each rig, in name order.
func (j *ShadowSuites) work(ctx context.Context) ([]shadowWork, error) {
	first, err := j.First()
	if err != nil || len(first) == 0 {
		return nil, err
	}
	batches, err := j.Batches.Batches(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the batches' lines: %w", err)
	}
	lines, err := j.Records.Shadows(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the records of the shadow runs: %w", err)
	}
	rigs := make([]string, 0, len(first))
	for rig := range first {
		rigs = append(rigs, rig)
	}
	slices.Sort(rigs)
	var work []shadowWork
	for _, rig := range rigs {
		w, any := j.workOf(shadowWork{rig: rig, first: first[rig], series: shadowSeriesOf(lines, rig)}, batches)
		if going, is, err := j.going(ctx, w, batches); err != nil {
			return nil, err
		} else if is {
			w, any = going, true
		}
		if any {
			work = append(work, w)
		}
	}
	if len(work) == 0 {
		return nil, nil
	}
	// Home last, for it reads a file in the vault.
	if home, err := j.Home(ctx); err != nil || !home {
		return nil, err
	}
	return work, nil
}

func (j *ShadowSuites) workOf(w shadowWork, batches []BatchMetric) (shadowWork, bool) {
	if w.series.held() {
		w.tell = shadowToldHeld
		return w, !w.series.told[shadowToldHeld]
	}
	short := w.series.firstShort(batches, w.rig, w.first)
	left := false
	for _, batch := range short {
		if w.series.recorded(batch.Commit) {
			continue
		}
		left = true
		if j.mayRun(batch.Commit) {
			w.batch = &batch
			return w, true
		}
	}
	w.tell = shadowToldTable
	return w, !left && w.first > 0 && len(short) >= w.first && !w.series.told[shadowToldTable]
}

// going is w as the wait for the shadow run of its rig still under way here,
// whatever batch it is of: no other of the rig is begun beside it, for the two
// would share one worktree. A rig whose runs are held has its mail to be sent
// first (mw-svhwiaj.36).
func (j *ShadowSuites) going(ctx context.Context, w shadowWork, batches []BatchMetric) (shadowWork, bool, error) {
	if j.Running == nil || j.Await == nil || (w.series.held() && !w.series.told[shadowToldHeld]) {
		return w, false, nil
	}
	number, running, err := j.Running(ctx, w.rig)
	if err != nil {
		return w, false, fmt.Errorf("looking for a shadow run of %s still going: %w", w.rig, err)
	}
	if !running {
		return w, false, nil
	}
	found := BatchMetric{Rig: w.rig, Batch: number}
	for _, batch := range batches {
		if batch.Rig == w.rig && batch.Batch == number && batch.Outcome != BatchHeld && !batch.At.Before(found.At) {
			found = batch
		}
	}
	w.batch, w.going, w.tell = &found, true, ""
	return w, true, nil
}

func (j *ShadowSuites) mayRun(commit string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return !j.now().Before(j.waits[commit])
}

func (j *ShadowSuites) waitFor(commit string, d time.Duration) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.waits == nil {
		j.waits = map[string]time.Time{}
	}
	j.waits[commit] = j.now().Add(d)
}

// run does one thing for each rig that has one, and then sends the mail its
// record makes due. What is left is found by the next pass.
func (j *ShadowSuites) run(ctx context.Context) error {
	work, err := j.work(ctx)
	if len(work) == 0 {
		if err != nil {
			return err
		}
		return SkippedPass("no shadow run: no short landing of a rig in [shadow_suite] waits for one, or this host is not the home")
	}
	var problems []error
	ran := false
	for _, w := range work {
		if ctx.Err() != nil {
			return errors.Join(append(problems, ctx.Err())...)
		}
		if w.batch == nil {
			problems = append(problems, j.tell(ctx, w))
			continue
		}
		ran = true
		made := j.check
		if w.going {
			made = j.await
		}
		if err := made(ctx, w.rig, *w.batch); err != nil {
			problems = append(problems, fmt.Errorf("the shadow run of batch %d of %s: %w", w.batch.Batch, w.rig, err))
		}
	}
	if ran && ctx.Err() == nil {
		after, err := j.work(ctx)
		problems = append(problems, err)
		for _, w := range after {
			if w.batch == nil {
				problems = append(problems, j.tell(ctx, w))
			}
		}
	}
	return errors.Join(problems...)
}

// check makes the run of one batch: on another host while the home is busy and one
// has room, else here, and here too when the other host could not make it. A run
// that waits at its host's gate lock, the home's too, is moved on as a nightly run
// is (NightlyPlace.handedRound, mw-gq6.2153, mw-gq6.2170).
func (j *ShadowSuites) check(ctx context.Context, rig string, batch BatchMetric) error {
	var err error
	here := func(ctx context.Context) error { return j.Here(ctx, rig, batch) }
	if j.There == nil {
		if ctx.Err() == nil {
			err = here(ctx)
		}
	} else {
		place := theHome
		if host, elsewhere := j.Where.Choose(ctx, NightlyShadowKind, rig); elsewhere {
			place = host
		}
		from := map[string]bool{}
		there := func(ctx context.Context, on string) error { return j.There(ctx, on, rig, batch) }
		var at string
		at, err = j.Where.handedRound(ctx, place, NightlyShadowKind, rig, from, here, there)
		if at != theHome && err != nil && ctx.Err() == nil {
			j.Where.say("  shadow run of batch %d of %s: %s did not make it, so it runs here: %v\n", batch.Batch, rig, at, err)
			from[at] = true
			at, err = j.Where.handedRound(ctx, theHome, NightlyShadowKind, rig, from, here, there)
		}
		if at != theHome && err == nil {
			j.waitFor(batch.Commit, ShadowRecordWait)
			return nil
		}
	}
	if err == nil || ctx.Err() != nil {
		// A follower that stops leaves the run going; the next one finds it.
		return err
	}
	return j.kept(ctx, rig, batch, err)
}

// await waits for the run of batch that an earlier follower began.
func (j *ShadowSuites) await(ctx context.Context, rig string, batch BatchMetric) error {
	err := j.Await(ctx, rig, batch.Batch)
	switch {
	case errors.Is(err, ErrRunHandedOn):
		return nil // nothing was run: a later pass begins it where there is room
	case ctx.Err() != nil:
		return err
	case err == nil:
		// It may have been made on another host, its record not yet here.
		j.waitFor(batch.Commit, ShadowRecordWait)
		return nil
	case batch.Commit == "":
		return err // no line of the batch is here to record it by
	}
	return j.kept(ctx, rig, batch, err)
}

// kept is what follows a run that failed with err and kept no record: it is
// left for a while, and a batch long enough landed is given up, recorded as not
// run.
func (j *ShadowSuites) kept(ctx context.Context, rig string, batch BatchMetric, err error) error {
	j.waitFor(batch.Commit, ShadowRetryAfter)
	if j.now().Sub(batch.At) < ShadowGiveUpAfter {
		return err
	}
	gaveUp := ShadowRecord{Kind: ShadowKind, At: j.now(), Rig: rig, Host: j.Host, Batch: batch.Batch, Commit: batch.Commit,
		ShortMinutes: batch.GateMinutes / float64(max(batch.GateRuns, 1)), NotRun: firstLine(err.Error())}
	if lines, readErr := j.Records.Shadows(ctx); readErr == nil && shadowSeriesOf(lines, rig).recorded(batch.Commit) {
		return err // it was recorded, and what failed came after
	}
	return errors.Join(err, j.keep(ctx, gaveUp, fmt.Sprintf("batch %d of %s could not be checked", batch.Batch, rig)))
}

func (j *ShadowSuites) keep(ctx context.Context, record ShadowRecord, said string) error {
	if err := j.Records.AppendShadow(ctx, record); err != nil {
		return fmt.Errorf("keeping that %s: %w", said, err)
	}
	if j.Files == nil {
		return nil
	}
	if _, err := commitWritten(ctx, j.Files, "Shadow runs: "+said, []string{MetricsFile}); err != nil {
		return fmt.Errorf("committing that %s: %w", said, err)
	}
	return nil
}

// tell sends the one mail w names and keeps that it was sent, so that it is sent
// once whatever follower asks, and again after a send that failed.
func (j *ShadowSuites) tell(ctx context.Context, w shadowWork) error {
	mail := NewMessage{From: SeatIdentity(MwSeat, j.Host), To: MayorMailbox}
	if w.tell == shadowToldHeld {
		batches, count := w.series.misses()
		mail.Subject = fmt.Sprintf("Short gate off: %s lands on its whole gate again", w.rig)
		mail.Body = fmt.Sprintf("The shadow runs of %s found %d real misses its short gate let land (%s %s), so mw no longer runs its [related_tests] line: every landing runs the rig's whole gate, on every host, and no more shadow runs start.\n\nTo put it back on the short gate, its next %d short landings checked afresh: %s\n\n%s",
			w.rig, count, plural(len(batches), "batch", "batches"), strings.Join(batches, ", "), w.first, ShadowClearCommand(w.rig), w.series.table())
	} else {
		mail.Subject = fmt.Sprintf("Shadow runs of %s done: %d short landings against the whole suite", w.rig, len(w.series.records))
		mail.Body = fmt.Sprintf("The first %d short landings of %s were each checked by its whole suite on the same commit. No more shadow runs start; the short gate stays.\n\n%s",
			w.first, w.rig, w.series.table())
	}
	if _, err := j.Mailbox.Send(ctx, mail); err != nil {
		return fmt.Errorf("mailing the Mayor about the shadow runs of %s: %w", w.rig, err)
	}
	return j.keep(ctx, ShadowRecord{Kind: ShadowToldKind, At: j.now(), Rig: w.rig, Host: j.Host, Told: w.tell}, "the Mayor was mailed about "+w.rig)
}
