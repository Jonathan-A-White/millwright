package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A whole check on a rig whose gate is not split waits for a calm host before the
// rig's tests, as a close-out does (Next.calmed), but no longer than it waits for
// the merge slot and the gate lock together (CheckPartSlotWait, one deadline from
// the start of the check, mw-gq6.915): the 600 seconds (the default cap) a Builder's foreground call
// is given are not to be spent in a wait that ends in the tool's own silence. A
// host still busy at the end of it hands the check back in one line naming the
// load and the command to run again, and a hand-back repeated in one attempt is
// counted once (mw-gq6.819).

// CheckWholeCalmFileName is the name of the record of the waits of a whole check
// (no --part) on a busy host, in the story's run directory, one for the attempt.
func CheckWholeCalmFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-calm.slot", attempt)
}

// calmRefusal is the one line a check ends with when the host was still busy at
// the end of its wait: the load, since when, and the command to run next, which
// is the same check again. The load is the host's, not the check's failure, and a
// check handed back on it again in the same attempt is counted as the one wait it
// is.
func (k Check) calmRefusal(ctx context.Context, c *closeOut, attempt int, reading LoadReading, since time.Time, waited time.Duration, rerun bool) error {
	load := fmt.Sprintf("load %.1f of %d cores", reading.Load, reading.Cores)
	again := fmt.Sprintf("run the same check again with `mw check %s%s`", c.id, c.wholeFlag())
	if rerun {
		return k.calmRerunRefusal(ctx, c, attempt, load, again, since, waited)
	}
	if line := k.calmKept(fmt.Sprintf("%s is still at %s, since %s", k.Host, load, since.UTC().Format("15:04:05Z"))); line != "" {
		return errors.New(line)
	}
	if k.HandBackAtOnce {
		return errors.New(k.limitReachedNoted(ctx, c, "the rig's tests", waited, fmt.Sprintf("%s is still at %s, since %s", k.Host, load, since.UTC().Format("15:04:05Z")), "the load"))
	}
	earlier := k.noteWait(ctx, c.id, CheckWholeCalmFileName(attempt), k.Host+" at "+load, since)
	if earlier != "" {
		k.noteLimit(ctx, c, fmt.Sprintf("%s is still at %s, since %s", k.Host, load, since.UTC().Format("15:04:05Z")), "the load")
		return fmt.Errorf("the rig's tests did not start: after %s %s is still at %s, since %s, and nothing was run; it was busy when this check was tried at %s as well, which is counted once for this attempt and is not a failure of the check%s",
			gateWaited(waited), k.Host, load, since.UTC().Format("15:04:05Z"), earlier,
			k.repeatedWaitEnd(ctx, c, "the rig's tests", again, ", and if the host is busy again, comment on the story naming the load and hand back"))
	}
	return fmt.Errorf("the rig's tests did not start: after %s %s is still at %s, since %s, and nothing was run; that is the host's load and not a failure of the check: %s",
		gateWaited(waited), k.Host, load, since.UTC().Format("15:04:05Z"), again)
}

// CheckWholeCalmAgainFileName is the name of the record of the waits of a whole
// check for a calm host before the run again of tests that failed on a busy host,
// in the story's run directory, one for the attempt (mw-gq6.918).
func CheckWholeCalmAgainFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-calm-again.slot", attempt)
}

// calmRerunRefusal is calmRefusal for the second wait: the rig's tests were run,
// failed while the host was far over its cores, and the run again that such a
// failure gets would have started on a busy host or past the check's deadline.
// The first failure is the host's and is not counted; nothing of it is kept,
// because the run again is what the next call makes first.
func (k Check) calmRerunRefusal(ctx context.Context, c *closeOut, attempt int, load, again string, since time.Time, waited time.Duration) error {
	if line := k.calmKept(fmt.Sprintf("%s is still at %s, since %s, and the run again of the rig's tests, which failed once while it was busy, did not start", k.Host, load, since.UTC().Format("15:04:05Z"))); line != "" {
		return errors.New(line)
	}
	if k.HandBackAtOnce {
		return errors.New(k.limitReachedNoted(ctx, c, "the run again of the rig's tests, which failed once while "+k.Host+" was busy,", waited, fmt.Sprintf("%s is still at %s, since %s", k.Host, load, since.UTC().Format("15:04:05Z")), "the load"))
	}
	earlier := k.noteWait(ctx, c.id, CheckWholeCalmAgainFileName(attempt), k.Host+" at "+load, since)
	if earlier != "" {
		k.noteLimit(ctx, c, fmt.Sprintf("%s is still at %s, since %s", k.Host, load, since.UTC().Format("15:04:05Z")), "the load")
		return fmt.Errorf("the rig's tests failed once while %s was busy, and the run again that a failure on a busy host gets did not start: after %s %s is still at %s, since %s; it was busy when this check was tried at %s as well, which is counted once for this attempt and is not a failure of the check%s",
			k.Host, gateWaited(waited), k.Host, load, since.UTC().Format("15:04:05Z"), earlier,
			k.repeatedWaitEnd(ctx, c, "the run again of the rig's tests", again, ", and if the host is busy again, comment on the story naming the load and hand back"))
	}
	return fmt.Errorf("the rig's tests failed once while %s was busy, and the run again that a failure on a busy host gets did not start: after %s %s is still at %s, since %s; the first failure is not counted and nothing has been run since, and that is the host's load and not a failure of the check: %s",
		k.Host, gateWaited(waited), k.Host, load, since.UTC().Format("15:04:05Z"), again)
}

// calmKept is the line a foreground check (Check.KeepPlace) ends with when the
// host was still busy at the end of its wait: no queue stands behind a busy host,
// so no place is kept, and the same command run again waits for it once more
// (mw-gq6.939). Empty when places are not kept, and then the check ends as it
// always has.
func (k Check) calmKept(still string) string {
	if k.KeepPlace <= 0 {
		return ""
	}
	line := still + "; no place is kept for a busy host: run the same command again to go on waiting"
	k.waiting.set(line)
	return line
}

// CheckPartCalmFileName is the name of the record of the waits of part n of a
// story's attempt for a calm host, in the story's run directory, one file for the
// part and the attempt (mw-gq6.987).
func CheckPartCalmFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d-calm.slot", attempt, n)
}

// calmForPart is the wait mw check --part N makes for a calm host before the part
// starts, as a whole check's is (mw-gq6.987): Next.calmed with its hand-back set,
// no longer than what is left of the check's one deadline (left), saying every
// minute that it is waiting. A host busy at the end of it hands the part back in
// one line naming the load and the command to run again, and the part is not
// started. A part that finds the host calm, or whose load cannot be read, waits
// for nothing.
func (k Check) calmForPart(ctx context.Context, c *closeOut, attempt, n int, label string, left func() time.Duration) (LoadReading, error) {
	if k.Load == nil {
		return LoadReading{}, nil
	}
	reading, _, err := k.partCalm(c, attempt, n, label, left).calmed(ctx, &NextReport{}, c, label, true, false)
	return reading, err
}

// partCalm is the Next that waits for a calm host on a part's behalf: its bound is
// what is left of the check's one deadline, and a bound that runs out hands the
// part back (calmPartRefusal).
func (k Check) partCalm(c *closeOut, attempt, n int, label string, left func() time.Duration) Next {
	return Next{
		Load:          k.Load,
		LoadPoll:      k.LoadPoll,
		LoadBound:     k.partSlotWait(),
		LoadBoundLeft: left,
		LoadWait:      k.LoadWait,
		CalmHandBack: func(ctx context.Context, reading LoadReading, since time.Time, waited time.Duration, again bool) error {
			if again {
				return k.calmPartRerunRefusal(c, n, label, reading, since, waited)
			}
			return k.calmPartRefusal(ctx, c, attempt, n, label, reading, since, waited)
		},
		Host: k.Host,
		Out:  k.Out,
	}
}

// partAgain is the second run of a part that failed on a busy host (runPartAgain).
// With no second run it holds Busy alone, the load the failed run was judged by.
type partAgain struct {
	Again Checked
	Said  string
	From  time.Time
	Busy  LoadReading
}

// runPartAgain is how a part that failed is dealt with, as a whole check deals with
// the rig's tests (gateOnACalmHostHolding, mw-gq6.228, mw-gq6.1060): a failure
// read while the host was far over its cores (before the part began, which is
// before, or after it ended) is the host's more than the part's, so the part waits
// for the host to calm, the same wait as before the part, and runs once more. The
// failure of that second run stands and is the part's record. partAgain.Again is the second
// run and Said how the two went; both are empty for a failure the load alone is no
// reason to run again: one read with the host calm, or between its cores and twice
// them, or by a check that does not read the load. Its failing tests are then run
// alone (runPartAlone). The error is the hand-back of a wait that ended
// with the host still busy, or past what is left of the call: the part is neither
// failed nor counted, and the first failure is not kept.
func (k Check) runPartAgain(ctx context.Context, c *closeOut, attempt, n int, label string, part GatePart, first Checked, before LoadReading, fit *callFit) (partAgain, error) {
	if k.Load == nil {
		return partAgain{}, nil
	}
	var left func() time.Duration
	if fit != nil {
		// The run again must end inside the call as the first run was to.
		left = func() time.Duration { return max(fit.left()-fit.needs(), 0) }
	}
	busy, again, err := k.partCalm(c, attempt, n, label, left).waitToRunAgain(ctx, c, &NextReport{}, label, "it", before, true)
	if err != nil {
		return partAgain{}, err
	}
	if !again {
		return partAgain{Busy: busy}, nil
	}
	if fit != nil && fit.late() {
		return partAgain{}, k.lateRerun(c, n, label, fit)
	}
	// The first run gave its test-runner slot back, so as to hold none while the
	// host calmed: the run again waits for one as the first did (mw-gq6.2271).
	slot, err := k.takeRunSlot(ctx, c, label)
	if err != nil {
		return partAgain{}, fmt.Errorf("checking %s: %s could not be run again: %w", c.id, label, err)
	}
	if slot.held != "" {
		return partAgain{}, fmt.Errorf("%s failed once while %s was busy, and the run again that a failure on a busy host gets did not start: after %s %s; the first failure is not counted and nothing has been run since, and that is the holders' wait and not a failure of the part: run the same part again with `mw check %s --part %d%s`",
			label, k.Host, gateWaited(slot.waited), slot.held, c.id, n, c.wholeFlag())
	}
	defer slot.release()
	if slot.waited > 0 && fit != nil && fit.late() {
		return partAgain{}, k.lateRerun(c, n, label, fit)
	}
	from := k.callNow()
	second, err := runTestsLine(slot.ctx, k.Parts, c.path.Rig, c.worktree, part.Command)
	if err != nil {
		return partAgain{}, fmt.Errorf("checking %s: %s could not be run again: %w", c.id, label, err)
	}
	return partAgain{Again: second, Said: ranTwice(label, k.Host, busy, first, second, nil), From: from}, nil
}

// CheckPartAloneFileName is the name of the record that the failing tests of part
// n of a story's attempt were run alone, in the story's run directory: it is done
// once at most for a part in an attempt, so that a part handed back cannot go
// round for ever (mw-gq6.2303).
func CheckPartAloneFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.alone", attempt, n)
}

// partAlone is what the run of a red part's failing tests alone came to
// (runPartAlone). Again is the part's run again, nil when the first failure
// stands; Said is the lines that say which; From is when the run again began.
// Shown is what the run alone showed of a first failure that stands, for its
// words (mw-gq6.2364).
type partAlone struct {
	Again *Checked
	Said  []string
	From  time.Time
	Shown redShown
}

// partNamed is the rig's named-tests line as mw check runs it, a part and a whole
// check kept to a call alike: with one of the host's test-runner slots taken for
// the run (Check.takeRunSlot), and, where the call has a time left (left), cut
// when that is spent. held says why a run was not made or not ended inside the
// call: who held the slots when none came, or that the time ran out.
type partNamed struct {
	k     Check
	c     *closeOut
	label string
	left  func() time.Duration
	held  *string
}

func (p partNamed) RunNamed(ctx context.Context, rig, dir string, tests []string) (NamedRun, error) {
	slot, err := p.k.takeRunSlot(WithTestRunFor(ctx, p.c.id), p.c, p.label)
	if err != nil {
		return NamedRun{}, err
	}
	if slot.held != "" {
		*p.held = fmt.Sprintf("after %s %s", gateWaited(slot.waited), slot.held)
		return NamedRun{}, errors.New(*p.held)
	}
	defer slot.release()
	if p.left == nil {
		return p.k.NamedChecks.RunNamed(slot.ctx, rig, dir, tests)
	}
	left := p.left()
	if left <= 0 {
		*p.held = "no time is left in this call"
		return NamedRun{}, errors.New(*p.held)
	}
	run, shortened := slot.ctx, false
	if bound := RunBoundOf(run); bound == 0 || left < bound {
		run, shortened = WithRunBound(run, left), true
	}
	run, cancel := p.k.boundByClock(run, left)
	defer cancel()
	got, err := p.k.NamedChecks.RunNamed(run, rig, dir, tests)
	// A run the call's end cut is no run cut at its own bound (RunCutError), which
	// says something of the tests: this one says only that the call was too short.
	var atBound *RunCutError
	if err != nil && ctx.Err() == nil && (run.Err() != nil || (shortened && errors.As(err, &atBound))) {
		*p.held = fmt.Sprintf("the run did not end in the %s that were left of this call", gateWaited(left))
		return NamedRun{}, errors.New(*p.held)
	}
	return got, err
}

// leftOfCall is what is left of the Builder's call for what is run after the
// gate: of the check's one deadline, and of the call's budget where the gate has
// a figure (fit).
func (k Check) leftOfCall(ctx context.Context, fit *callFit) time.Duration {
	remains := k.partSlotWait() - k.spentSince(ctx, k.began)
	if fit != nil {
		remains = min(remains, fit.left())
	}
	return max(remains, 0)
}

// aloneCall is the Builder's call a whole mw check runs its failing tests alone
// inside (Next.inCall): every wait and run of them ends with what is left of it
// (mw-gq6.2363).
type aloneCall struct {
	left func() time.Duration
	// notMade says why a run alone was not made, or not ended, inside the call;
	// empty when every one asked for was.
	notMade string
}

// spent says whether no time is left of the call, and keeps why as the reason a
// run alone was not made when none is. A nil call is never spent.
func (a *aloneCall) spent(why string) bool {
	if a == nil || a.left() > 0 {
		return false
	}
	a.notMade = why
	return true
}

// aloneWaits is n for a wait for the host before a run of failing tests alone: in
// a Builder's call (inCall) it ends with what is left of it, not at loadBound.
func (n Next) aloneWaits() Next {
	if n.inCall != nil {
		n.LoadBound = max(n.inCall.left(), time.Nanosecond)
		n.LoadPoll = min(n.loadPoll(), n.LoadBound)
	}
	return n
}

// aloneNotMade is the hand-back of a whole check whose tests failed and whose run
// of them alone could not be made inside its call: the failure is said above, is
// not counted, and the same check is to be run again (mw-gq6.2363).
func aloneNotMade(c *closeOut, why string) string {
	id := c.id + c.wholeFlag()
	return fmt.Sprintf("the run of the failing tests alone was not made inside this call: %s; the failure above is not counted, and that is not a failure of the check: run the same check again with `mw check %s`; %s",
		why, id, backgroundWay(id))
}

// runPartAlone is how a part that failed is dealt with when the load alone is no
// reason to run it again (runPartAgain), as the landing gates, a batch and mw epic
// level deal with a red run: the tests it named are run alone in the story's
// worktree (passesOnTheFailedTree; main is not asked), and where they pass there
// the part is run again whole, once, after the wait for a calm host, and that run
// is the part's record. Where they fail there too, none is named, or the run alone
// cannot be made, the first failure stands and Said says which. It is done once at
// most for a part in an attempt (CheckPartAloneFileName). busy is the load the
// failed run was judged by and took how long it ran.
//
// All of it ends inside the call: the error is the hand-back of a run alone or a
// run again that no longer fits what is left of it, where the run alone did not
// fail. The part is then neither failed nor counted. A part's own process
// (PartWorker) is cut off by no call.
func (k Check) runPartAlone(ctx context.Context, c *closeOut, attempt, n int, label string, part GatePart, first Checked, busy LoadReading, fit *callFit, took time.Duration) (partAlone, error) {
	if k.NamedChecks == nil || k.Records == nil {
		return partAlone{}, nil
	}
	tree := &failedTree{worktree: c.worktree}
	stands := func(said ...string) (partAlone, error) { return partAlone{Said: said}, nil }
	tests := TestNamesOf(first.Output)
	if len(tests) == 0 {
		return stands(fmt.Sprintf("%s named no failing test, so none was run alone on %s: the failure stands", label, tree.name()))
	}
	record := CheckPartAloneFileName(attempt, n)
	if _, err := k.Records.ReadRunFile(ctx, c.id, record); err == nil {
		return stands(fmt.Sprintf("the failing tests of %s were run alone once already in this attempt, so this failure counts at once", label))
	}
	names := strings.Join(tests, ", ")
	if _, err := k.Records.PutRunFile(ctx, c.id, record, names+"\n"); err != nil {
		return stands(fmt.Sprintf("%s was not run alone on %s: that it was could not be kept in the run, so the failure stands: %s", names, tree.name(), firstLine(err.Error())))
	}

	var left func() time.Duration
	if !k.PartWorker {
		left = func() time.Duration { return k.leftOfCall(ctx, fit) }
	}
	if busy.Cores == 0 && k.Load != nil {
		busy, _ = Next{Load: k.Load}.readLoad(ctx)
	}
	handBack := func(why string) (partAlone, error) {
		return partAlone{}, fmt.Errorf("%s failed once %s, and %s; the first failure is not counted and nothing more was run, and that is not a failure of the part: run the same part again with `mw check %s --part %d%s`",
			label, atLoad(busy), why, c.id, n, c.wholeFlag())
	}
	if left != nil && left() <= 0 {
		return handBack(fmt.Sprintf("the run of %s alone did not start: no time is left in this call", names))
	}

	held := ""
	nx := k.partCalm(c, attempt, n, label, left)
	nx.Now = k.CallNow
	nx.NamedChecks = partNamed{k: k, c: c, label: label, left: left, held: &held}
	if left != nil {
		// The waits for room of the run alone end inside the call too.
		nx.LoadBound = max(left(), time.Nanosecond)
	}
	var notes NextReport
	c.alone = aloneOnTheTree{tree: tree}
	passed, _ := nx.passesOnTheFailedTree(ctx, c, &notes, tree, tests, nx.runNamedBounded(ctx, c.path.Rig))
	if !passed {
		if len(c.alone.failed) == 0 && left != nil && (held != "" || left() <= 0) {
			why := held
			if why == "" {
				why = "no time is left in this call"
			}
			return handBack(fmt.Sprintf("the run of %s alone could not be made inside this call: %s", names, why))
		}
		return partAlone{Said: append(notes.Notes, "the failure stands"), Shown: c.alone.redShown()}, nil
	}

	alone := "passed alone on " + tree.name()
	need := took
	if fit != nil {
		need = fit.needs()
	}
	late := func() (partAlone, error) {
		return handBack(fmt.Sprintf("%s %s, and the run again did not start: it needs about %s and only %s is left in this call", names, alone, gateWaited(need), gateWaited(left())))
	}
	if left != nil && left() < need {
		return late()
	}
	nx.print(fmt.Sprintf("  retry   %s %s: running %s once more\n", names, alone, label))
	var again func() time.Duration
	if left != nil {
		again = func() time.Duration { return max(left()-need, 0) }
	}
	wait := k.partCalm(c, attempt, n, label, again)
	wait.Now = k.CallNow
	before, _, err := wait.calmed(ctx, &NextReport{}, c, label+" again", true, true)
	if err != nil {
		return partAlone{}, fmt.Errorf("%s %s: %w", names, alone, err)
	}
	if left != nil && left() < need {
		return late()
	}
	slot, err := k.takeRunSlot(WithTestRunFor(ctx, c.id), c, label)
	if err != nil {
		return partAlone{}, fmt.Errorf("%s could not be run again: %w", label, err)
	}
	if slot.held != "" {
		return handBack(fmt.Sprintf("%s %s, and the run again did not start: after %s %s", names, alone, gateWaited(slot.waited), slot.held))
	}
	defer slot.release()
	if slot.waited > 0 && left != nil && left() < need {
		return late()
	}
	from := k.callNow()
	second, err := runTestsLine(slot.ctx, k.Parts, c.path.Rig, c.worktree, part.Command)
	if err != nil {
		return partAlone{}, fmt.Errorf("%s could not be run again: %w", label, err)
	}
	said := failedThoughPassedAlone(names, tree.name(), label) + fmt.Sprintf(": the first run %s, the second %s", atLoad(busy), atLoad(before))
	if second.Passed && !second.NotRun {
		said = passedThenNoVerdict(c.id, names, label, alone, busy, before, took, k.callNow().Sub(from))
	}
	return partAlone{Again: &second, Said: append(notes.Notes, said), From: from}, nil
}

// lateRerun is the hand-back of a run again that no longer ends inside its call.
func (k Check) lateRerun(c *closeOut, n int, label string, fit *callFit) error {
	return fmt.Errorf("%s failed once while %s was busy, and the run again that a failure on a busy host gets did not start: it needs about %s and only %s is left in this call%s; the first failure is not counted and nothing has been run since, and that is the host's load and not a failure of the part: run the same part again with `mw check %s --part %d%s`",
		label, k.Host, gateWaited(fit.expected), gateWaited(fit.left()), fit.marginSaid(), c.id, n, c.wholeFlag())
}

// calmPartRerunRefusal is calmPartRefusal for the wait before the run again of a
// part that failed while the host was far over its cores: the first failure is the
// host's and is not counted, and nothing of it is kept.
func (k Check) calmPartRerunRefusal(c *closeOut, n int, label string, reading LoadReading, since time.Time, waited time.Duration) error {
	return fmt.Errorf("%s failed once while %s was busy, and the run again that a failure on a busy host gets did not start: after %s %s is still at load %.1f of %d cores, since %s; the first failure is not counted and nothing has been run since, and that is the host's load and not a failure of the part: run the same part again with `mw check %s --part %d%s`",
		label, k.Host, gateWaited(waited), k.Host, reading.Load, reading.Cores, since.UTC().Format("15:04:05Z"), c.id, n, c.wholeFlag())
}

// calmPartRefusal is calmRefusal for a part: the load, since when, and the part
// to run again. A part handed back on the load again in the same attempt is
// counted as the one wait it is.
func (k Check) calmPartRefusal(ctx context.Context, c *closeOut, attempt, n int, label string, reading LoadReading, since time.Time, waited time.Duration) error {
	load := fmt.Sprintf("load %.1f of %d cores", reading.Load, reading.Cores)
	again := fmt.Sprintf("run the same part again with `mw check %s --part %d%s`", c.id, n, c.wholeFlag())
	at := since.UTC().Format("15:04:05Z")
	earlier := k.noteWait(ctx, c.id, CheckPartCalmFileName(attempt, n), k.Host+" at "+load, since)
	if earlier != "" {
		k.noteLimit(ctx, c, fmt.Sprintf("%s is still at %s, since %s", k.Host, load, at), "the load")
		return fmt.Errorf("%s did not start: after %s %s is still at %s, since %s, and nothing was run; it was busy when this part was tried at %s as well, which is counted once for this attempt and is not a failure of the part: %s, and if the host is busy again, comment on the story naming the load and hand back",
			label, gateWaited(waited), k.Host, load, at, earlier, again)
	}
	return fmt.Errorf("%s did not start: after %s %s is still at %s, since %s, and nothing was run; that is the host's load and not a failure of the part: %s",
		label, gateWaited(waited), k.Host, load, at, again)
}
