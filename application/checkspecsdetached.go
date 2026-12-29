package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// The changed specs of a whole check that outrun the Builder's foreground call
// (mw-gq6.988). A rig's changed specs can take 25 minutes on a loaded host, and the
// call a Builder runs mw check in is cut off at 600 seconds (the default cap), with the specs and
// their verdict. A foreground whole check therefore hands the specs to a process of
// its own (SpecsStarter), as a --part that takes no merge slot is (mw-gq6.1029),
// and waits for it for what is left of the call. The process takes the rig's merge
// slot and the host's gate lock itself, as the check would have, and keeps what the
// specs said as a record for the commit it ran at. A call that ends before the
// specs do ends in one line: where the verdict will be, and that the same
// `mw check <story>` reads it without running the tests or the specs again.
// A check that is not kept to a call (--wait, --background) runs the specs itself.

const (
	specsPassed  = "passed"
	specsFailed  = "failed"
	specsNotRun  = "notrun"
	specsError   = "error"
	specsRunning = "running"
)

// CheckSpecsPoll is how often a call that waits for the specs' process looks at it.
const CheckSpecsPoll = 500 * time.Millisecond

// SpecsStarter runs a story's changed specs as a process of its own, in a session
// of its own so that it outlives the tool call that asked, with everything it prints
// appended to the file at logPath, and says whether such a process is still running.
// Start returns once the process has started, not when the specs are done.
type SpecsStarter interface {
	Start(ctx context.Context, storyID, logPath string) (pid int, err error)
	Alive(pid int) bool
}

// CheckSpecsRunFileName is the name of the record of the process that runs a story's
// changed specs in the attempt: its pid, when it began and at which commit, until a
// call has told how it ended; CheckSpecsResultFileName the record of what the specs
// said, and CheckSpecsOutFileName what the process printed. Their endings keep all
// three apart from the check's log, which mw next's trust of a check reads.
func CheckSpecsRunFileName(attempt int) string {
	return fmt.Sprintf("check-%d-specs.run", max(attempt, 1))
}

func CheckSpecsResultFileName(attempt int) string {
	return fmt.Sprintf("check-%d-specs.result", max(attempt, 1))
}

func CheckSpecsOutFileName(attempt int) string {
	return fmt.Sprintf("check-%d-specs.out", max(attempt, 1))
}

// SpecsRunning says whether the story's attempt has a changed-specs process that
// is alive by its .run record in the story's run directory and began less than
// SpecsRunHides before now: the quiet alarm's reading of a session waiting inside
// mw check for the specs. Only a file read and alive; a record that names no
// process, or a dead one, or whose start cannot be read, says no (mw-gq6.2130).
func SpecsRunning(ctx context.Context, runs FuelRuns, alive func(pid int) bool, storyID string, attempt int, now time.Time) bool {
	return workerRunning(ctx, runs, alive, storyID, CheckSpecsRunFileName(attempt), now)
}

// workerRunning says whether the .run record named, of a worker of a whole check,
// names a live process begun less than SpecsRunHides before now.
func workerRunning(ctx context.Context, runs FuelRuns, alive func(pid int) bool, storyID, name string, now time.Time) bool {
	if runs == nil || alive == nil {
		return false
	}
	text, err := runs.ReadRunFile(ctx, storyID, name)
	if err != nil {
		return false
	}
	run, outstanding := parsePartRun(text)
	return outstanding && !run.started.IsZero() && now.Sub(run.started) < SpecsRunHides && alive(run.pid)
}

// specsKeptLines is how much of what the specs printed their record keeps.
const specsKeptLines = 1000

// specsRecord is what the changed specs said, at the commit they ran at.
type specsRecord struct {
	Tip     string   `json:"tip"`
	Result  string   `json:"result"`
	Command string   `json:"command,omitempty"`
	Specs   []string `json:"specs,omitempty"`
	LeftOut []string `json:"left_out,omitempty"`
	Output  string   `json:"output,omitempty"`
	Error   string   `json:"error,omitempty"`
	// Notes are what the run has to say besides its result: that it was run twice.
	Notes []string `json:"notes,omitempty"`
	// RanAgain and PassedAlone are SpecsChecked's (mw-gq6.2244).
	RanAgain    bool     `json:"ran_again,omitempty"`
	PassedAlone []string `json:"passed_alone,omitempty"`
	// RunAgain is the run made again that failed and ended with the host far over
	// its cores (mw-gq6.2360): Output is then the first run's, and Result is
	// notrun, as neither is a verdict.
	RunAgain *specsFarOverRun `json:"run_again,omitempty"`
}

// specsFarOverRun is what a run again that ended far over printed, and the load
// read then.
type specsFarOverRun struct {
	Output string  `json:"output,omitempty"`
	Load   float64 `json:"load"`
	Cores  int     `json:"cores"`
}

// farOver is the error of the run again r keeps, on host, with both runs, as
// specsRunAgain returned it to the process that made them.
func (r specsRecord) farOver(host string) error {
	first := r.checked().Checked
	first.NotRun = false
	again := Checked{Command: r.Command, Output: r.RunAgain.Output}
	busy := HostBusyError{Host: host, Reading: LoadReading{Load: r.RunAgain.Load, Cores: r.RunAgain.Cores}, What: changedSpecsWhole, After: true}
	return &runAgainStopped{what: changedSpecsWhole, first: first, again: &again, why: busy}
}

func (r specsRecord) checked() SpecsChecked {
	return SpecsChecked{
		Checked: Checked{Command: r.Command, Passed: r.Result == specsPassed, NotRun: r.Result == specsNotRun, Output: r.Output},
		Specs:   r.Specs,
		LeftOut: r.LeftOut,

		RanAgain:    r.RanAgain,
		PassedAlone: r.PassedAlone,
	}
}

// specsCalm is the part of a Next that reads the host's load and waits for it to
// calm, as a part of a check does, for the detached specs' run again.
func (k Check) specsCalm() Next {
	return Next{
		Load: k.Load, LoadPoll: k.LoadPoll, LoadBound: k.partSlotWait(), LoadWait: k.LoadWait,
		SpecChecks: k.SpecChecks, Host: k.Host, Out: k.Out, FirstRuns: k.firstRuns(),
	}
}

func (k Check) specsPoll() time.Duration {
	if k.SpecsPoll > 0 {
		return k.SpecsPoll
	}
	return CheckSpecsPoll
}

// detachesSpecs says a whole check hands its changed specs to a process of its own:
// there is a way to start one and a place for what it keeps, and the check is kept
// to a Builder's call, which only a foreground one is.
func (k Check) detachesSpecs() bool {
	return k.SpecsStarter != nil && !k.SpecsWorker && k.CallBudget > 0 && k.Logs != nil && k.Records != nil && k.SpecChecks != nil
}

func (k Check) putSpecsRecord(ctx context.Context, storyID string, attempt int, rec specsRecord) error {
	text, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = k.Records.PutRunFile(ctx, storyID, CheckSpecsResultFileName(attempt), string(text)+"\n")
	return err
}

// specsRecordOf reads what the specs last said, false when nothing was kept.
func (k Check) specsRecordOf(ctx context.Context, storyID string, attempt int) (specsRecord, bool) {
	return specsRecordIn(ctx, k.Records, storyID, attempt)
}

// tipWord is a commit as a record keeps it: "-" when the worktree held more.
func tipWord(tip string) string {
	if tip == "" {
		return partNoTip
	}
	return tip
}

// checkSpecsWorker is the process a call started for the changed specs: it takes
// the rig's merge slot and the host's gate lock as the whole check would, runs the
// specs in the story's worktree and keeps what they said. It is mw check <story>
// --specs-worker, and prints nothing of the check's own verdict.
func (k Check) checkSpecsWorker(ctx context.Context, report CheckReport, c *closeOut) (CheckReport, error) {
	if k.SpecChecks == nil || k.Records == nil {
		return report, fmt.Errorf("checking %s: the changed specs need a command to run and a place to keep what they said", c.id)
	}
	k.waiting = &waitingLine{}
	tip := k.cleanTip(ctx, c)
	rec := specsRecord{Tip: tipWord(tip)}
	// The call that started a run again told so in the record of its start.
	if was, ok := k.specsRecordOf(ctx, c.id, report.Attempt); ok && was.Result == specsRunning && len(was.PassedAlone) > 0 {
		rec.RanAgain, rec.PassedAlone = true, was.PassedAlone
	}
	keep := func(rec specsRecord) error {
		if err := k.putSpecsRecord(ctx, c.id, report.Attempt, rec); err != nil {
			return fmt.Errorf("checking %s: what the changed specs said could not be kept in the run: %w", c.id, err)
		}
		return nil
	}
	if k.Slot != nil {
		turn, err := k.takeForTests(ctx, c, wholeTry(c, "the rig's changed specs", CheckSpecsHeldFileName(report.Attempt)), k.partSlotWait(), nil, nil)
		if err != nil {
			rec.Result, rec.Error = specsError, err.Error()
			if kerr := keep(rec); kerr != nil {
				return report, kerr
			}
			return report, err
		}
		defer turn.Holding.Release(ctx)
	}
	remote := k.Remote
	if remote == "" {
		remote = DefaultRemote
	}
	base := StartPoint(remote, c.target)
	n := k.specsCalm()
	before, _ := n.readLoad(ctx)
	run, err := k.SpecChecks.RunSpecs(ctx, c.path.Rig, c.worktree, base)
	// A failure read with the host far over its cores is the host's more than the
	// story's: it is run once more when the host calms, the second run standing, and
	// a host that does not calm is not-run (mw-gq6.1080).
	var notRun error
	if specsFailedRun(run, err) && !rec.RanAgain {
		var said NextReport
		var farOver bool
		first := run
		run, _, farOver, err, notRun = n.specsRunAgain(ctx, c, &said, c.worktree, base, before, run)
		// A run again that did not start keeps the first run's output (mw-gq6.2285).
		if farOver && notRun == nil && (err != nil || run.NotRun) {
			if notRun, err = err, nil; notRun == nil {
				notRun = fmt.Errorf("`%s` did not start", run.Command)
			}
			run = first
		}
		rec.Notes = said.Notes
		rec.RanAgain = rec.RanAgain || farOver
	}
	if after, herr := k.Landing.RefHead(ctx, c.rigDir, c.branch); tip != "" && (herr != nil || after != tip) {
		rec.Tip = partNoTip
	}
	rec.Command, rec.Specs, rec.LeftOut = run.Command, run.Specs, run.LeftOut
	rec.Output = RecentLines(run.Output, specsKeptLines)
	var stopped *runAgainStopped
	var busy HostBusyError
	switch {
	case err != nil:
		rec.Result, rec.Error = specsError, err.Error()
	case errors.As(notRun, &stopped) && stopped.again != nil && errors.As(notRun, &busy):
		rec.Result, rec.Error = specsNotRun, firstLine(notRun.Error())
		rec.RunAgain = &specsFarOverRun{Output: RecentLines(stopped.again.Output, specsKeptLines), Load: busy.Reading.Load, Cores: busy.Reading.Cores}
	case notRun != nil:
		rec.Result, rec.Error = specsNotRun, "the changed specs failed and were not run again: "+firstLine(notRun.Error())
	case run.NotRun:
		rec.Result = specsNotRun
	case run.Passed, len(run.Specs) == 0:
		rec.Result = specsPassed
	default:
		rec.Result = specsFailed
	}
	if kerr := keep(rec); kerr != nil {
		return report, kerr
	}
	return report, err
}

// detachedSpecs is the changed-specs command of a foreground whole check: it runs
// nothing itself but starts the process that does, or takes up the one that is
// running, and waits for it for what is left of the call.
type detachedSpecs struct {
	k       Check
	c       *closeOut
	attempt int
	// tip is the commit the check runs at, empty when its worktree holds more.
	tip string
	// began is when the call began, and handedBack is told when the call ends on
	// specs that are still running.
	began      time.Time
	handedBack func()
}

// RunSpecs implements SpecChecks.
func (d detachedSpecs) RunSpecs(ctx context.Context, _, _, _ string) (SpecsChecked, error) {
	k, c := d.k, d.c
	// A pass kept for this very commit stands: the specs are not run twice for it.
	if rec, ok := k.specsRecordOf(ctx, c.id, d.attempt); ok && d.tip != "" && rec.Tip == d.tip && rec.Result == specsPassed {
		return rec.checked(), nil
	}
	for try := 0; try < 2; try++ {
		run, outstanding := k.partRunOf(ctx, c.id, CheckSpecsRunFileName(d.attempt))
		if !outstanding {
			var err error
			if run, err = d.startOrJoin(ctx); err != nil {
				return SpecsChecked{}, err
			}
		}
		for {
			if line := d.wait(ctx, run); line != "" {
				k.waiting.set(line)
				if d.handedBack != nil {
					d.handedBack()
				}
				return SpecsChecked{}, errors.New(line)
			}
			// A later worker, another call's, is waited for in its place, not told as
			// ended (mw-gq6.2020).
			later, ok := k.specsRun(c, d.attempt).later(ctx, run)
			if !ok {
				break
			}
			d.sayJoined(later)
			run = later
		}
		k.specsRun(c, d.attempt).tell(ctx, run)
		rec, ok := k.specsRecordOf(ctx, c.id, d.attempt)
		if !ok || rec.Result == specsRunning {
			return SpecsChecked{}, fmt.Errorf("the changed specs ended without keeping a result (their process was stopped?): run the same check again with `mw check %s%s` to start them again", c.id, c.wholeFlag())
		}
		if rec.Tip != tipWord(d.tip) {
			// They ran at another commit than this one: they say nothing of it.
			if k.Out != nil {
				fmt.Fprintf(k.Out, "  note    the changed specs that were running were of another commit than %s, so they are run again\n", shortCommit(tipWord(d.tip)))
			}
			continue
		}
		if rec.Result == specsError {
			return SpecsChecked{}, errors.New(rec.Error)
		}
		if rec.Result == specsNotRun && rec.RunAgain != nil {
			// Failed twice, the second time far over: the host's (mw-gq6.2360).
			return SpecsChecked{}, rec.farOver(k.Host)
		}
		if rec.Result == specsNotRun && rec.Error != "" {
			// Failed on a host that never calmed: not run again, so not a verdict.
			return SpecsChecked{}, &runAgainStopped{what: changedSpecsWhole, first: rec.checked().Checked, why: errors.New(rec.Error)}
		}
		if k.Out != nil {
			for _, note := range rec.Notes {
				fmt.Fprintf(k.Out, "  note    %s\n", note)
			}
		}
		return rec.checked(), nil
	}
	return SpecsChecked{}, fmt.Errorf("the changed specs were run again for a commit that moved under them twice: run the same check again with `mw check %s%s`", c.id, c.wholeFlag())
}

// startOrJoin is the start of the specs' process, one at a time: under the specs'
// start lock it reads the .run again, which another call may have written while
// this one read it, and joins that run when it is outstanding, else starts the
// process and keeps it in the .run before the lock is given up (mw-gq6.2020).
func (d detachedSpecs) startOrJoin(ctx context.Context) (partRun, error) {
	k := d.k
	run, joined, err := k.specsRun(d.c, d.attempt).startOrJoin(ctx, max(k.partSlotWait(), time.Minute), func() (partRun, error) {
		return d.start(ctx)
	})
	if err != nil {
		return partRun{}, err
	}
	if joined {
		d.sayJoined(run)
	}
	return run, nil
}

// sayJoined is the note of a call that waits for a specs process another call
// started.
func (d detachedSpecs) sayJoined(run partRun) {
	if d.k.Out != nil {
		fmt.Fprintf(d.k.Out, "  note    the rig's changed specs are already running on %s, started by another call (pid %d), so they are waited for and not started again\n", d.k.Host, run.pid)
	}
}

// start starts the process of the changed specs. Their record is made to say that
// they are running, so that an old result is not read as the new run's, and the file
// the process writes to is emptied, its last output kept in a .failed file first
// when that run did not pass.
func (d detachedSpecs) start(ctx context.Context) (partRun, error) {
	k, c := d.k, d.c
	// What the run before printed is kept, unless it passed, before it is emptied.
	before, had := k.specsRecordOf(ctx, c.id, d.attempt)
	k.keepLastOut(ctx, c.id, CheckSpecsOutFileName(d.attempt), had && before.Result == specsPassed,
		func(which int) string { return CheckSpecsFailedFileName(d.attempt, which) })
	if err := k.putSpecsRecord(ctx, c.id, d.attempt, specsRecord{Tip: partNoTip, Result: specsRunning, PassedAlone: specsPassedAloneFrom(ctx)}); err != nil {
		return partRun{}, fmt.Errorf("the changed specs could not be started: %w", err)
	}
	outName := CheckSpecsOutFileName(d.attempt)
	if _, err := k.Logs.PutRunFile(ctx, c.id, outName, ""); err != nil {
		return partRun{}, fmt.Errorf("the changed specs could not be started: the file they write to could not be made: %w", err)
	}
	pid, err := k.SpecsStarter.Start(ctx, c.id, k.Logs.RunFile(c.id, outName))
	if err != nil {
		return partRun{}, fmt.Errorf("the changed specs could not be started: %w", err)
	}
	run := partRun{pid: pid, started: k.callNow()}
	record := fmt.Sprintf("%s %d\n%s %s\n", partRunPid, run.pid, partRunStarted, run.started.UTC().Format(time.RFC3339))
	if _, err := k.Records.PutRunFile(ctx, c.id, CheckSpecsRunFileName(d.attempt), record); err != nil {
		return partRun{}, fmt.Errorf("the changed specs were started, but their process could not be kept in the run, so no later call can wait for it: %w", err)
	}
	if k.Out != nil {
		fmt.Fprintf(k.Out, "  note    the rig's changed specs started on %s as a process of its own, which goes on if this call ends\n", k.Host)
	}
	return run, nil
}

// wait waits for the process to end, no longer than what is left of the call. It
// returns "" when the process has ended, else the one line the call ends in: the
// specs are not failed and not stopped, the verdict will be in the record, and the
// same check reads it.
func (d detachedSpecs) wait(ctx context.Context, run partRun) string {
	k, c := d.k, d.c
	fit := &callFit{began: d.began, budget: k.CallBudget, now: k.CallNow}
	tick := time.NewTicker(k.gateNoticeEvery())
	defer tick.Stop()
	for {
		if !k.SpecsStarter.Alive(run.pid) {
			return ""
		}
		if fit.left() <= 0 {
			return fmt.Sprintf("the rig's changed specs are still running on %s (started %s ago) and go on without this call: their verdict will be kept in %s (what they print is in %s), and `mw check %s%s`, run again, reads it without running the rig's tests or the specs again",
				k.Host, k.callNow().Sub(run.started).Round(time.Second), k.Logs.RunFile(c.id, CheckSpecsResultFileName(d.attempt)), k.Logs.RunFile(c.id, CheckSpecsOutFileName(d.attempt)), c.id, c.wholeFlag())
		}
		select {
		case <-ctx.Done():
			return ctx.Err().Error()
		case <-tick.C:
			if k.Out != nil {
				fmt.Fprintf(k.Out, "  note    the rig's changed specs are running on %s, since %s (%s ago); %s left in this call\n",
					k.Host, run.started.UTC().Format("15:04:05Z"), k.callNow().Sub(run.started).Round(time.Second), gateWaited(fit.left()))
			}
		case <-time.After(k.specsPoll()):
		}
	}
}
