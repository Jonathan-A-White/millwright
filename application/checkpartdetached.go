package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// A part that outruns the Builder's foreground call (mw-gq6.1029). A loaded host
// can take more than the 600 seconds a tool call is given by default over one part of a split
// gate, and a part cut off with its call keeps nothing. A --part that takes no
// merge slot is therefore run by a process of its own (PartStarter), in a session
// of its own, and the call waits for that process for what is left of the call. A
// part still running when the call ends is said to be, in one line naming the one
// command that waits for it, and that command, run again, finds the process and
// waits for it, not starting the part twice.

const (
	// partRunning is the second line of a part's record while a process is running
	// it: not a result, so the last call counts the part as not run.
	partRunning = "running"
	// partRunPid and partRunStarted name the lines of the record of a part's
	// process (CheckPartRunFileName).
	partRunPid     = "pid"
	partRunStarted = "started"
)

// CheckPartHungCeiling is how long a detached part may write nothing before it is
// killed as hung when mw has no usual time for the part on this host; with one the
// ceiling is hungTimes its usual (PartHungCeilingFor, mw-82lb97i.12).
const CheckPartHungCeiling = 20 * time.Minute

// hungTimes is how many times its usual run a part may go without writing.
const hungTimes = 10

// PartHungCeilingFor is how long a part that writes nothing is let run: ten times
// its usual (the median of its last passing runs on this host) when mw has one,
// else fixed, or CheckPartHungCeiling when that is not given.
func PartHungCeilingFor(usual, fixed time.Duration) time.Duration {
	if usual > 0 {
		return hungTimes * usual
	}
	if fixed > 0 {
		return fixed
	}
	return CheckPartHungCeiling
}

// CheckPartRunFileName is the name of the record of the process that runs part n
// of a story's attempt: its pid and when it began, until a call has told the
// Builder how it ended; CheckPartOutFileName the file the process writes to. Their
// endings keep both apart from the part's own record and the check's log, which
// mw next's trust of a check reads.
func CheckPartRunFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.run", attempt, n)
}

func CheckPartOutFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.out", attempt, n)
}

// CheckPartProgressFileName is the name of the file a part worker's command line
// streams what it prints to as it prints it, so that a part that is slow but at
// work is told from one that is hung by the file growing. It is apart from the
// part's out file, which the call waiting for the part prints whole when it ends.
func CheckPartProgressFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.prog", attempt, n)
}

type runProgressKey struct{}

// WithRunProgress is ctx with a writer that a runner of a command line copies what
// the command prints to as it prints it (mw-82lb97i.12). A write that fails is not
// the command's failure.
func WithRunProgress(ctx context.Context, w io.Writer) context.Context {
	return context.WithValue(ctx, runProgressKey{}, w)
}

// RunProgressOf is the writer WithRunProgress put in ctx, nil when there is none.
func RunProgressOf(ctx context.Context) io.Writer {
	w, _ := ctx.Value(runProgressKey{}).(io.Writer)
	return w
}

func (k Check) partPoll() time.Duration {
	if k.PartPoll > 0 {
		return k.PartPoll
	}
	return CheckPartPoll
}

// detachesPart says the part is run by a process of its own: there is a way to
// start one and a place for what it writes, and either the part takes no merge
// slot, or it takes one and it outruns a call (fit.outrunsACall). A call
// cannot go on holding the slot after it ends, so a part that fits a call and
// takes the slot is run in the call; one that outruns every call is run by a
// process that takes the slot itself and holds it until the part is done
// (mw-gq6.1289). A part that takes the slot and has no figure on this host
// (unknown, as partFitOf says) may outrun a call as well, and nothing says it does
// not, so it is run by such a process too (mw-gq6.1331).
func (k Check) detachesPart(part GatePart, fit *callFit, unknown bool) bool {
	if k.PartStarter == nil || k.Logs == nil || k.Records == nil {
		return false
	}
	return k.Slot == nil || !PartNeedsSlot(part) || fit.outrunsACall() || unknown
}

// cannotHoldSlotPastCall says a part would be run in the call though it takes the
// merge slot and outruns a call (outrunsACall), because the check has no way
// to start a process of its own to hold the slot until the part is done (no
// PartStarter, no Logs, as with --log-is-stdout). A call cannot go on holding the
// slot after it ends, and it would be cut off with the part half run, so the call
// ends before it takes the slot or runs anything (mw-gq6.1322).
func (k Check) cannotHoldSlotPastCall(part GatePart, fit *callFit) bool {
	return k.Slot != nil && PartNeedsSlot(part) && fit.outrunsACall() && !k.detachesPart(part, fit, false)
}

// noFigurePartLine is the one line a foreground part that takes the merge slot says
// before it starts when its length on this host is not known and it cannot hand
// itself to a process of its own: a part that outlasts the call is cut off by the
// tool with nothing said, with the slot held until the call's process is gone
// (mw-gq6.1331).
func (k Check) noFigurePartLine(c *closeOut, label string) string {
	return fmt.Sprintf("there is no figure for %s on %s, so how long it takes is not known here: it is started in this call, which is cut off with nothing said if the part outlasts its %s; to run it so that it outlives the call, run it without --log-is-stdout, as a foreground call from a Builder's session, with `mw check %s --part %d%s`",
		label, k.Host, gateWaited(k.CallBudget), c.id, k.Part, c.wholeFlag())
}

// cannotDetachLine is the one line such a call ends with.
func (k Check) cannotDetachLine(c *closeOut, label string, fit *callFit, why string) string {
	return slotTry{noun: "part", why: why}.because2(fmt.Sprintf("checking %s: %s did not start: it takes the merge slot of %s and usually takes about %s, which with a quarter more for a slow run is as long as a whole call or longer, and this check cannot start a process of its own to hold the slot until the part is done; nothing was run: run it without --log-is-stdout, as a foreground call from a Builder's session, with `mw check %s --part %d%s`",
		c.id, label, c.slotName(), gateWaited(fit.expected), c.id, k.Part, c.wholeFlag()))
}

// takesSlotLine is the note a part that takes the rig's merge slot prints before
// any wait: which piece of its command makes it take it, and what that costs
// while a landing holds the slot (mw-gq6.2003).
func (k Check) takesSlotLine(rig, label, why string) string {
	return fmt.Sprintf("%s takes the merge slot of %s: %s; a landing holds that slot alone through its tests", label, rig, why)
}

// partRun is the process a call started for a part.
type partRun struct {
	pid     int
	started time.Time
}

// partRunOf reads the record of a part's process: the outstanding one, or false
// when none was started or a call has already told how it ended.
func (k Check) partRunOf(ctx context.Context, storyID, name string) (partRun, bool) {
	text, err := k.Records.ReadRunFile(ctx, storyID, name)
	if err != nil {
		return partRun{}, false
	}
	return parsePartRun(text)
}

// parsePartRun reads a part's .run record: the process it names, false when it
// names none (it is told, or empty).
func parsePartRun(text string) (partRun, bool) {
	var run partRun
	for _, line := range strings.Split(text, "\n") {
		word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch word {
		case partRunPid:
			run.pid, _ = strconv.Atoi(rest)
		case partRunStarted:
			run.started, _ = time.Parse(time.RFC3339, rest)
		}
	}
	return run, run.pid > 0
}

// PartRunning says whether the story's attempt has a check part whose process is
// alive by the part's .run records in the story's run directory: the quiet alarm's
// reading of a session waiting inside mw check --part N, which writes nothing to
// the transcript while the part runs. Only file reads and alive; a record that
// names no process, or a dead one, or one of another attempt, says no
// (mw-gq6.2115).
func PartRunning(ctx context.Context, runs FuelRuns, alive func(pid int) bool, storyID string, attempt int) bool {
	if runs == nil || alive == nil {
		return false
	}
	names, err := runs.RunFiles(ctx, storyID)
	if err != nil {
		return false
	}
	prefix := strings.TrimSuffix(CheckPartRunFileName(attempt, 0), "0.run")
	for _, name := range names {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		if _, isPart := strings.CutSuffix(rest, ".run"); !isPart {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(rest, ".run")); err != nil || n < 1 {
			continue
		}
		text, err := runs.ReadRunFile(ctx, storyID, name)
		if err != nil {
			continue
		}
		if run, outstanding := parsePartRun(text); outstanding && alive(run.pid) {
			return true
		}
	}
	return false
}

// checkPartDetached is checkPart for a part run by a process of its own: it joins
// the outstanding process of the part if there is one, else waits for a calm host
// and starts one, and then waits for it for what is left of the call.
func (k Check) checkPartDetached(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string) (CheckReport, error) {
	began := k.began
	runName := CheckPartRunFileName(report.Attempt, k.Part)
	run, outstanding := k.partRunOf(ctx, c.id, runName)
	earlier := k.earlierPass(ctx, c, report.Attempt, tip)
	if outstanding && k.PartStarter.Alive(run.pid) {
		k.sayJoined(label, run)
	} else if !outstanding {
		if live, ok := k.joinLiveWorker(ctx, report, c, label); ok {
			// The host runs a worker of the part though its .run names none: it is
			// waited for, not waited on a calm host to start a second (mw-gq6.2019).
			run, outstanding = live, true
		}
	}
	if !outstanding {
		wait := began
		left := func() time.Duration {
			return max((k.partSlotWait() - k.callNow().Sub(wait)).Round(time.Millisecond), 0)
		}
		if _, err := k.calmForPart(ctx, c, report.Attempt, k.Part, label, left); err != nil {
			return report, earlier.told(label, fmt.Errorf("checking %s: %w", c.id, err))
		}
		var err error
		if run, err = k.startOrJoinPart(ctx, report, c, label, part, tip); err != nil {
			return report, earlier.told(label, fmt.Errorf("checking %s: %w", c.id, err))
		}
	}
	return report, k.waitForPart(ctx, report, c, label, run, began, tip)
}

// CheckPartStartLockFileName is the name of the file in a story's run that a call
// holds a lock on while it reads whether the part has a worker and starts one: two
// calls that read none before either started one (both were waiting for a calm
// host) start one each otherwise, and the later start writes over the earlier
// worker's record and files while it still runs (mw-bstskmd).
func CheckPartStartLockFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.start.lock", attempt, n)
}

// startOrJoinPart is the start of a part's worker, one at a time for the part: it
// takes the part's start lock, reads the part's run again, which another call may
// have started while this one waited for a calm host, and joins that run when it is
// outstanding, else starts the worker and keeps its process in the run before the
// lock is given up. At most one worker of a part of an attempt is therefore alive.
func (k Check) startOrJoinPart(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string) (partRun, error) {
	if locker, ok := k.PartStarter.(PartStartLocker); ok {
		lockCtx, cancel := context.WithTimeout(ctx, max(k.partSlotWait(), time.Minute))
		release, err := locker.LockStart(lockCtx, k.Logs.RunFile(c.id, CheckPartStartLockFileName(report.Attempt, k.Part)))
		cancel()
		if err != nil {
			return partRun{}, fmt.Errorf("%s did not start: another call of the same part holds the start of its process and did not give it up: %w; run the same part again with `mw check %s --part %d%s`", label, err, c.id, k.Part, c.wholeFlag())
		}
		defer release()
		if run, outstanding := k.partRunOf(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part)); outstanding {
			k.sayJoined(label, run)
			return run, nil
		}
	}
	// A worker the host runs is joined even when the .run names none: it is never
	// filed as failed by the start below, nor a second started beside it
	// (mw-gq6.2019).
	if run, ok := k.adoptLiveWorker(ctx, report, c, label); ok {
		return run, nil
	}
	return k.startPart(ctx, report, c, label, part, tip)
}

// sayJoined is the note of a call that waits for a worker of the part another
// call started.
func (k Check) sayJoined(label string, run partRun) {
	if k.Out != nil {
		fmt.Fprintf(k.Out, "  note    %s is already running on %s, started by another call (pid %d), so it is waited for and not started again\n", label, k.Host, run.pid)
	}
}

// withStartLock runs fn holding the part's start lock, when the starter has one,
// so that what fn reads of the part's .run and writes to it is not crossed by a
// start of the part in another call. A lock that could not be had in a minute
// runs fn without it: fn only tells or names a run, which a start reads again.
func (k Check) withStartLock(ctx context.Context, c *closeOut, attempt int, fn func()) {
	if locker, ok := k.PartStarter.(PartStartLocker); ok && k.Logs != nil {
		lockCtx, cancel := context.WithTimeout(ctx, time.Minute)
		release, err := locker.LockStart(lockCtx, k.Logs.RunFile(c.id, CheckPartStartLockFileName(attempt, k.Part)))
		cancel()
		if err == nil {
			defer release()
		}
	}
	fn()
}

// liveWorkers is the workers of the part the host runs, by its own list of
// processes, each still alive as the starter reads it; none when the starter
// cannot list them.
func (k Check) liveWorkers(c *closeOut) []int {
	finder, ok := k.PartStarter.(PartWorkerFinder)
	if !ok {
		return nil
	}
	var live []int
	for _, pid := range finder.LiveWorkers(c.id, k.Part) {
		if pid > 0 && k.PartStarter.Alive(pid) {
			live = append(live, pid)
		}
	}
	return live
}

// joinLiveWorker is adoptLiveWorker under the part's start lock.
func (k Check) joinLiveWorker(ctx context.Context, report CheckReport, c *closeOut, label string) (run partRun, ok bool) {
	k.withStartLock(ctx, c, report.Attempt, func() {
		if again, outstanding := k.partRunOf(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part)); outstanding {
			// Another call named its worker while this one waited for the lock.
			run, ok = again, true
			k.sayJoined(label, run)
			return
		}
		run, ok = k.adoptLiveWorker(ctx, report, c, label)
	})
	return run, ok
}

// adoptLiveWorker is the worker of the part the host runs when the part's .run
// names no outstanding process: the oldest, which has gone furthest, is named in
// the .run again and waited for, and any other worker of the part, a second that
// should never have started, is stopped first and said to be. The caller holds the
// part's start lock. ok is false when the host runs no worker of the part
// (mw-gq6.2019).
func (k Check) adoptLiveWorker(ctx context.Context, report CheckReport, c *closeOut, label string) (partRun, bool) {
	live := k.liveWorkers(c)
	if len(live) == 0 {
		return partRun{}, false
	}
	run := partRun{pid: live[0], started: k.callNow()}
	for _, extra := range live[1:] {
		err := k.PartStarter.Kill(extra)
		if k.Out != nil {
			if err != nil {
				fmt.Fprintf(k.Out, "  note    a second worker of %s (pid %d) runs beside the one waited for (pid %d) and could not be stopped: %v\n", label, extra, run.pid, err)
			} else {
				fmt.Fprintf(k.Out, "  note    a second worker of %s (pid %d) ran beside the one waited for (pid %d), so it was stopped\n", label, extra, run.pid)
			}
		}
	}
	if _, err := k.Records.PutRunFile(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part), runRecordOf(run)); err != nil && k.Out != nil {
		fmt.Fprintf(k.Out, "  note    the worker of %s (pid %d) could not be named in the run again: %v\n", label, run.pid, err)
	}
	if k.Out != nil {
		fmt.Fprintf(k.Out, "  note    %s is already running on %s (pid %d), though its run named no process, so it is waited for and not started again\n", label, k.Host, run.pid)
	}
	return run, true
}

// runRecordOf is the .run of a part's process.
func runRecordOf(run partRun) string {
	return fmt.Sprintf("%s %d\n%s %s\n", partRunPid, run.pid, partRunStarted, run.started.UTC().Format(time.RFC3339))
}

// laterRun is the worker of the part to wait for once run's process is gone: the
// one the part's .run now names, when another call started it and it lives, or one
// the host runs that the .run does not name. ok is false when there is none, and
// run's end is the part's.
func (k Check) laterRun(ctx context.Context, report CheckReport, c *closeOut, label string, run partRun) (later partRun, ok bool) {
	if next, outstanding := k.partRunOf(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part)); outstanding && next.pid != run.pid && k.PartStarter.Alive(next.pid) {
		k.sayJoined(label, next)
		return next, true
	}
	if len(k.liveWorkers(c)) == 0 {
		return partRun{}, false
	}
	k.withStartLock(ctx, c, report.Attempt, func() {
		if next, outstanding := k.partRunOf(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part)); outstanding && next.pid != run.pid && k.PartStarter.Alive(next.pid) {
			later, ok = next, true
			k.sayJoined(label, later)
			return
		}
		later, ok = k.adoptLiveWorker(ctx, report, c, label)
	})
	return later, ok && later.pid != run.pid
}

// tellRun marks the part's .run told, so that the next call starts the part
// afresh, only while it still names run's process: a call that waited for an
// earlier process must not tell the .run a later start wrote for a live worker,
// or the next call starts a second worker beside it (mw-gq6.2019).
func (k Check) tellRun(ctx context.Context, c *closeOut, attempt int, run partRun) {
	k.partWorkerRun(c, attempt).tell(ctx, run)
}

// startPart starts the process of the part. Its record is made to say that the
// part is running, so that an old result at this commit is not read as the new
// run's, and its output file is emptied; so is its progress file, whose last
// contents are kept in a .failed.prog file first when that run did not pass.
func (k Check) startPart(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string) (partRun, error) {
	if tip == "" {
		tip = partNoTip
	}
	k.keepLastProgress(ctx, c, report.Attempt)
	marker := fmt.Sprintf("%s\n%s\n", c.recordHead(""), partRunning)
	if _, err := k.Records.PutRunFile(ctx, c.id, CheckPartFileName(report.Attempt, k.Part), marker); err != nil {
		return partRun{}, fmt.Errorf("%s could not be started: %w", label, err)
	}
	outName := CheckPartOutFileName(report.Attempt, k.Part)
	if _, err := k.Logs.PutRunFile(ctx, c.id, outName, ""); err != nil {
		return partRun{}, fmt.Errorf("%s could not be started: the file it writes to could not be made: %w", label, err)
	}
	if _, err := k.Logs.PutRunFile(ctx, c.id, CheckPartProgressFileName(report.Attempt, k.Part), ""); err != nil {
		return partRun{}, fmt.Errorf("%s could not be started: the file it writes to could not be made: %w", label, err)
	}
	pid, err := k.PartStarter.Start(ctx, c.id, k.Part, k.Logs.RunFile(c.id, outName), k.Slot != nil && PartNeedsSlot(part))
	if err != nil {
		return partRun{}, fmt.Errorf("%s could not be started: %w", label, err)
	}
	run := partRun{pid: pid, started: k.callNow()}
	if _, err := k.Records.PutRunFile(ctx, c.id, CheckPartRunFileName(report.Attempt, k.Part), runRecordOf(run)); err != nil {
		return partRun{}, fmt.Errorf("%s was started, but its process could not be kept in the run, so no later call can wait for it: %w", label, err)
	}
	if k.Out != nil {
		fmt.Fprintf(k.Out, "  note    %s started on %s as a process of its own, which goes on if this call ends\n", label, k.Host)
	}
	return run, nil
}

// waitForPart waits for the part's process to end, no longer than what is left of
// the call, and then says how it ended, or that it is still running and the one
// command that waits for it.
func (k Check) waitForPart(ctx context.Context, report CheckReport, c *closeOut, label string, run partRun, began time.Time, tip string) error {
	budget := k.CallBudget
	if budget <= 0 {
		budget = CheckCallBudget
	}
	fit := &callFit{began: began, budget: budget, now: k.CallNow}
	tick := time.NewTicker(k.gateNoticeEvery())
	defer tick.Stop()
	for {
		if !k.PartStarter.Alive(run.pid) {
			// A later worker of the part, another call's or one the .run does not
			// name, is waited for in its place, not told as ended (mw-gq6.2019).
			if later, ok := k.laterRun(ctx, report, c, label, run); ok {
				run = later
				continue
			}
			return k.partEnded(ctx, report, c, label, tip, run)
		}
		if idle, ceiling := k.partSilence(ctx, report, c, run); idle > ceiling {
			return k.killHungPart(ctx, report, c, label, run, idle, ceiling)
		}
		if fit.left() <= 0 {
			return errors.New(k.partStillRunningLine(ctx, c, label, run))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if k.Out != nil {
				fmt.Fprintf(k.Out, "  note    %s is running on %s, since %s (%s ago); %s left in this call\n",
					label, k.Host, run.started.UTC().Format("15:04:05Z"), k.callNow().Sub(run.started).Round(time.Second), gateWaited(fit.left()))
			}
		case <-time.After(k.partPoll()):
		}
	}
}

// partUsual is how long the part usually takes on this host, 0 when mw has no
// figure for it. None is kept for a data scope's part, and the figure of the rig's
// own part of that number is not its: a data part read by it was said to take what
// the rig's part takes, and let go silent only ten times that (mw-2k3zxmt).
func (k Check) partUsual(ctx context.Context, c *closeOut) time.Duration {
	if k.PartExpected == nil || c.data != nil {
		return 0
	}
	return k.PartExpected(ctx, c.path.Rig, k.Part)
}

// partSilence is how long the part's process has written nothing, and the longest
// it may: ten times the part's usual run on this host when mw has one, else the
// fixed ceiling. It writes when it has written to its out file, its streamed
// progress or, if it never has, when it began. What the host gave way since then
// is no part of the silence: the part's process was stopped and could not write,
// whether or not this call is kept to a Builder's budget (mw-gq6.2338).
func (k Check) partSilence(ctx context.Context, report CheckReport, c *closeOut, run partRun) (idle, ceiling time.Duration) {
	ceiling = PartHungCeilingFor(k.partUsual(ctx, c), k.PartHungAfter)
	last := run.started
	for _, name := range []string{CheckPartOutFileName(report.Attempt, k.Part), CheckPartProgressFileName(report.Attempt, k.Part)} {
		if info, err := os.Stat(k.Logs.RunFile(c.id, name)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	idle = k.callNow().Sub(last)
	if idle > ceiling && k.GaveWay != nil {
		idle -= min(k.GaveWay.GaveWayBetween(ctx, last, last.Add(idle)), idle)
	}
	return idle, ceiling
}

// killHungPart stops the process of a part that has written nothing past its
// ceiling, with everything it started, keeps the part as hung and tells the call
// so, in one line. The process is then told of, so that the next call starts the
// part afresh (mw-82lb97i.12).
func (k Check) killHungPart(ctx context.Context, report CheckReport, c *closeOut, label string, run partRun, idle, ceiling time.Duration) error {
	if err := k.PartStarter.Kill(run.pid); err != nil {
		return fmt.Errorf("checking %s: %s wrote nothing for %s and could not be stopped: %w", c.id, label, gateWaited(idle), err)
	}
	said := fmt.Sprintf("checking %s: %s hung on %s: no output for %s (more than the %s a part like it is let go), so it was stopped; run the same part again with `mw check %s --part %d%s` to start it again",
		c.id, label, k.Host, gateWaited(idle), gateWaited(ceiling), c.id, k.Part, c.wholeFlag())
	ctx = context.WithoutCancel(ctx)
	record := fmt.Sprintf("%s\n%s\n%s\n", c.recordHead(""), partHung, said)
	_, _ = k.Records.PutRunFile(ctx, c.id, CheckPartFileName(report.Attempt, k.Part), record)
	k.tellRun(ctx, c, report.Attempt, run)
	// What it printed before it went silent is kept with the run, as the next start
	// of the part empties both files (mw-gq6.1970).
	printed, _ := k.Records.ReadRunFile(ctx, c.id, CheckPartProgressFileName(report.Attempt, k.Part))
	if strings.TrimSpace(printed) == "" {
		printed, _ = k.Records.ReadRunFile(ctx, c.id, CheckPartOutFileName(report.Attempt, k.Part))
	}
	k.keepRun(ctx, c, report.Attempt, record, printed)
	return errors.New(said)
}

// partStillRunningLine is the one line a call ends with when its time ran out
// before the part did: the part is not failed and not stopped, and the command
// that waits for it is the one that was run.
func (k Check) partStillRunningLine(ctx context.Context, c *closeOut, label string, run partRun) string {
	usually := ""
	if expected := k.partUsual(ctx, c); expected > 0 {
		usually = fmt.Sprintf(", usually about %s", gateWaited(expected))
	}
	return fmt.Sprintf("%s is still running on %s (started %s ago%s) and goes on without this call: wait for it with `mw check %s --part %d%s`, which does not start it again",
		label, k.Host, k.callNow().Sub(run.started).Round(time.Second), usually, c.id, k.Part, c.wholeFlag())
}

// partEnded tells how the part's process ended, from what it kept: what it said,
// and an error when it did not pass. The process is then told of, so that the next
// call starts the part afresh rather than reading this result again. A process that
// passed at a commit other than tip, the commit this call checks (one a call at an
// earlier commit started and none told of), is not a pass of this call: nothing it
// said is shown, and the call says the part has not run at this commit and names
// the commit it passed at (mw-gq6.1304).
func (k Check) partEnded(ctx context.Context, report CheckReport, c *closeOut, label, tip string, run partRun) error {
	defer k.tellRun(ctx, c, report.Attempt, run)
	record, err := k.Records.ReadRunFile(ctx, c.id, CheckPartFileName(report.Attempt, k.Part))
	if head, _, _ := strings.Cut(record, "\n"); err == nil {
		if _, word, ok := partHead(head); ok && !c.readsRecord(word) {
			// The process waited for ran the part of that number of the story's other
			// gate, which mw check with or without --whole is of (mw-svhwiaj.3).
			return fmt.Errorf("checking %s: %s has not run: the process that was running ran the part of that number of the story's other gate, with or without --whole: run `mw check %s --part %d%s` again to start it", c.id, label, c.id, k.Part, c.wholeFlag())
		}
	}
	if earlier := earlierPassOf(record, tip, c.dataState); err == nil && earlier != "" {
		return fmt.Errorf("checking %s: %s: run the same part again with `mw check %s --part %d%s` to run it at this commit", c.id, earlier.said(label), c.id, k.Part, c.wholeFlag())
	}
	if said, err := k.Records.ReadRunFile(ctx, c.id, CheckPartOutFileName(report.Attempt, k.Part)); err == nil && k.Out != nil {
		fmt.Fprint(k.Out, said)
	}
	lines := strings.Split(record, "\n")
	if err != nil || len(lines) < 2 {
		return fmt.Errorf("checking %s: %s ended without keeping a result (its process was stopped?): run the same part again with `mw check %s --part %d%s` to start it again", c.id, label, c.id, k.Part, c.wholeFlag())
	}
	switch strings.TrimSpace(lines[1]) {
	case partHandedBack:
		// The worker ended in an error without a result: tell that error, which says
		// what to run, and not that the process was stopped.
		if said := strings.TrimSpace(strings.Join(lines[2:], "\n")); said != "" {
			return errors.New(said)
		}
	case partPassed:
		return nil
	case partFailed:
		return fmt.Errorf("checking %s: %s did not pass, so mw next would not land it", c.id, label)
	}
	return fmt.Errorf("checking %s: %s ended without keeping a result (its process was stopped?): run the same part again with `mw check %s --part %d%s` to start it again", c.id, label, c.id, k.Part, c.wholeFlag())
}
