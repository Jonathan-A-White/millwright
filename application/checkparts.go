package application

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// CheckPartSlotWait is the most mw check --part N waits for the rig's merge
// slot before it ends with a line saying who holds it: under the 600 seconds (the default cap) a
// Builder's foreground tool call is given, so that the call ends in words rather
// than in the tool's own silent timeout (mw-6zgnz5y). It is nine minutes, since
// a batch landing holds the slot 10 to 40 minutes and a shorter wait handed the
// Builder back to a landing it had not caused (mw-gq6.814). Worktree checks
// share the slot, so only a landing in progress makes a part wait.
//
// A whole check with no --part on a rig whose gate is not split waits the same
// time for the same slot, for the same reason, and ends in the same kind of line
// (mw-gq6.817). Its wait for a calm host before the tests is bounded by the same
// time, in a line of its own (mw-gq6.819).
const CheckPartSlotWait = 9 * time.Minute

// CheckKeepPlace is how long a foreground check's place in the queue for the merge
// slot or the host's gate lock is kept after the call that waited for it ended
// (mw-gq6.939): long enough for the Builder to read the line and run the same
// command again in a fresh tool call, and short enough that a Builder that never
// comes back does not hold up the queue for long.
const CheckKeepPlace = 10 * time.Minute

// CheckCallBudget is how much of the 600 seconds a Builder's foreground tool call
// is given by default a whole mw check may spend before it must not start the rig's gate: the
// call is cut off at 600 s with no words and the gate lock held, so the gate is
// started only when it is expected to end inside this (mw-gq6.940).
const CheckCallBudget = 540 * time.Second

// A rig's whole gate can outrun the 600 seconds (the default cap) a Builder's foreground tool call
// is given, and waiting on one run in the background is a wait the auto-mode
// classifier refuses (mw-gq6.567). A host can therefore name a rig's gate as
// parts (the `[test_parts.<rig>]` tables of its config file). The Builder runs
// `mw check <story> --part N` once for each part, each call short enough to
// finish in the foreground, and then `mw check <story>` once more: that last
// call runs none of the gate, it reads what each part said at the branch's tip
// and reports the whole gate green, or which part is not.

// GatePart is one part of a rig's gate: a name for the summary, and the command
// line that runs it, read by a shell in the story's worktree.
type GatePart struct {
	Name    string
	Command string
	// SlotLine, when it is set, is the line PartNeedsSlot judges in place of Command:
	// that of a part whose Command has file names put in it.
	SlotLine string
}

// GateParts is the port a split gate is read and run through: the parts a rig's
// gate is named as on this host (none when it is not split), and the running of
// one part's command line, judged as the rig's tests are.
type GateParts interface {
	Parts(rig string) []GatePart
	SuiteRunner
}

// CheckRecords is the part of the vault that keeps what each part of a gate said:
// one file of a story's run for each part.
type CheckRecords interface {
	PutRunFile(ctx context.Context, storyID, name, contents string) (string, error)
	ReadRunFile(ctx context.Context, storyID, name string) (string, error)
}

// PartStarter runs part n of a story's gate as a process of its own, in a session
// of its own so that it outlives the tool call that asked, with everything it
// prints appended to the file at logPath, and says whether such a process is
// still running. Start returns once the part has started, not when it is done.
// takesSlot says the process takes the rig's merge slot itself, around the part,
// as a part that needs it does (PartNeedsSlot); otherwise it takes none.
type PartStarter interface {
	Start(ctx context.Context, storyID string, part int, logPath string, takesSlot bool) (pid int, err error)
	Alive(pid int) bool
	// Kill stops the process Start returned and everything it started, its whole
	// process group, and returns once it is gone (mw-82lb97i.12).
	Kill(pid int) error
}

// PartStartLocker is what a PartStarter may also be: it keeps two calls of mw check
// for the same part from starting a worker each. LockStart waits until no other
// call, in this process or another, holds the lock at path (a file the caller names
// in the story's run), and returns the way to give it up; it fails when ctx ends
// first. A starter that is not one starts a part with no such guard (mw-bstskmd).
type PartStartLocker interface {
	LockStart(ctx context.Context, path string) (release func(), err error)
}

// PartWorkerFinder is what a PartStarter may also be: LiveWorkers lists the
// processes the host is running as workers of part n of the story, oldest first,
// by the host's own list of processes and whatever the part's .run says. A call
// that reads no outstanding process in the .run asks it before it starts one, and
// a call whose process ended asks it before it tells the run as ended: a .run told
// by a call that read an earlier process, or a process read as ended though it
// runs, otherwise starts a second worker beside a live one (mw-gq6.2019). The gate's
// and the changed specs' starters are one too, asked with part 0, which they
// ignore: their workers are the story's alone (mw-gq6.2023).
type PartWorkerFinder interface {
	LiveWorkers(storyID string, part int) []int
}

// CheckPartPoll is how often a call that waits for a detached part looks at it.
const CheckPartPoll = 2 * time.Second

// CheckPartFileName is the name of the record of part n of a story's attempt, in
// the story's run directory. Like the check's log it begins with check- and ends
// .log, and mw next's trust of a check reads the log alone, never this.
func CheckPartFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.log", attempt, n)
}

// The words of a part's record: its first line names the commit the part ran at
// (partNoTip when the worktree held uncommitted work or the tip moved), its
// second what it came to.
const (
	partTipWord = "tip"
	partNoTip   = "-"
	partPassed  = "passed"
	partFailed  = "failed"
	// partHandedBack is the second line of the record of a part run by a process of
	// its own that ended in an error without a result; the lines after it say the
	// error, which the next call tells.
	partHandedBack = "handed-back"
	// partHung is the second line of the record of a part whose process wrote
	// nothing past its ceiling and was killed; the line after it says so
	// (mw-82lb97i.12).
	partHung = "hung"
)

// CheckPartLateFileName is the name of the record that a call refused part n of a
// story's attempt as late for the call, and kept its place: the next call of the
// attempt starts the part rather than refuse it as late again, because a part
// whose time is just under the call's budget, less what a call's start takes, is
// late in every fresh call (mw-gq6.1324).
func CheckPartLateFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.late", attempt, n)
}

// refusedLate says an earlier call of this attempt refused part n as late.
func (k Check) refusedLate(ctx context.Context, c *closeOut, attempt int) bool {
	if k.Records == nil {
		return false
	}
	_, err := k.Records.ReadRunFile(ctx, c.id, CheckPartLateFileName(attempt, k.Part))
	return err == nil
}

// keepRefusedLate keeps that this call refused the part as late (refusedLate).
func (k Check) keepRefusedLate(ctx context.Context, c *closeOut, attempt int) {
	if k.Records != nil {
		_, _ = k.Records.PutRunFile(context.WithoutCancel(ctx), c.id, CheckPartLateFileName(attempt, k.Part), "refused as late\n")
	}
}

// CheckPartHeldFileName is the name of the record of the waits of part n of a
// story's attempt on the merge slot, in the story's run directory: one file for
// the part and the attempt, written again by each wait, so that a part handed
// back on the slot twice in one attempt is one wait on record (mw-gq6.814).
func CheckPartHeldFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d.slot", attempt, n)
}

// slotFreeRunners are the commands a gate part may begin each of its steps with
// and still run without the merge slot: tools that read and write the story's
// worktree alone, at the branch's tip.
var slotFreeRunners = []string{
	"npm ci", "npm install", "npm test", "npm run test", "npm run test:reached", "npm run typecheck", "npm run lint", "npm run build",
	"npx vitest", "npx tsc", "npx eslint", "go build", "go vet", "go test", "cd",
}

// PartNeedsSlot says whether a part of a split gate takes the rig's merge slot
// (mw-gq6.814). The slot is there so that a close-out's gate and a check's never
// run on the merge target at once; a part runs in the story's own worktree, and
// one that only installs, type-checks, lints, builds or tests there does not touch
// the target, so it takes none and a landing holding the slot does not stop it.
// Any part whose command this does not know to be so (a step that is not one of
// slotFreeRunners, or a pipe, redirect, substitution or ';') keeps the slot. A
// substitution that only lists files, one grep or one git ls-files in a $( ), is
// taken out first (withoutReadOnlyListings, mw-gq6.2002), so the data scope's
// part, which lists the tests that read the data, is slot-free when the rest of
// its command is. Of the lampas gate, so, only a part running the screenshot
// gate needs it. PartSlotReason says which piece of a command decided it.
func PartNeedsSlot(part GatePart) bool {
	return PartSlotReason(part) != ""
}

func slotFreeStep(step string) bool {
	for _, runner := range slotFreeRunners {
		if step == runner || strings.HasPrefix(step, runner+" ") {
			return true
		}
	}
	return false
}

func (k Check) partsOf(rig string) []GatePart {
	if k.Parts == nil {
		return nil
	}
	return k.Parts.Parts(rig)
}

// partsFor is the parts of the gate of this story: the one part of its data scope
// when every file it changes is inside the rig's data paths (datascope.go), or of the
// tests its change reaches when the host gates the rig so or the story is a step of an
// epic branch (reachedgate.go), else the rig's own, which --whole always takes.
func (k Check) partsFor(c *closeOut) []GatePart {
	if k.Records != nil {
		if data := k.dataGate(context.Background(), c); data != nil {
			return data.parts()
		}
	}
	return k.partsOf(c.path.Rig)
}

// dataGate reads whether the story is gated by one part: its data scope, or the tests
// its change reaches. A --whole check puts that part aside, once read.
func (k Check) dataGate(ctx context.Context, c *closeOut) *dataGate {
	remote := k.Remote
	if remote == "" {
		remote = DefaultRemote
	}
	gate := dataGateOf(ctx, k.Parts, k.Changes, StartPoint(remote, c.target), c)
	if k.Whole && gate != nil {
		c.dataState = c.ofTheRigsParts()
		return nil
	}
	return gate
}

// splitGate says the check is of a story whose gate is named as parts and keeps
// their records.
func (k Check) splitGate(c *closeOut) bool {
	return k.Records != nil && len(k.partsFor(c)) > 0
}

// partLabel is how a part is named in what the check prints.
func partLabel(n, of int, part GatePart) string {
	return fmt.Sprintf("part %d of %d (%s)", n, of, part.Name)
}

// checkPart is mw check <story> --part N: part N of the rig's gate, run alone
// in the story's worktree and its result kept for the last call. It makes none
// of the other checks, which that last call makes, and it runs nothing twice.
// It waits for a calm host before it starts, as a whole check does
// (calmForPart, mw-gq6.987). It takes the rig's merge slot around the part, shared with the other stories' checks, as a
// whole check does, unless the part only runs tools in the worktree
// (PartNeedsSlot); a landing holds it alone, and a part that waits on one for
// CheckPartSlotWait ends with a line naming the holder and the command to run
// again.
func (k Check) checkPart(ctx context.Context, report CheckReport, c *closeOut) (CheckReport, error) {
	parts := k.partsFor(c)
	switch {
	case len(parts) == 0 || k.Records == nil:
		return report, fmt.Errorf("checking %s: the gate of the rig %s is not split into parts on %s: run mw check %s without --part, or name the parts under [test_parts.%s] in the config file",
			c.id, c.path.Rig, k.Host, c.id, c.path.Rig)
	case (k.Part < 1 || k.Part > len(parts)) && c.data != nil && c.data.reached != nil:
		return report, fmt.Errorf("checking %s: the gate of this story is one part (%s), so there is no part %d: run `mw check %s --part 1`, or `mw check %s --part %d --whole` for that part of the rig's whole gate", c.id, ReachedName, k.Part, c.id, c.id, k.Part)
	case k.Part < 1 || k.Part > len(parts):
		return report, fmt.Errorf("checking %s: the gate of the rig %s has %d parts, so there is no part %d", c.id, c.path.Rig, len(parts), k.Part)
	}
	part := parts[k.Part-1]
	label := partLabel(k.Part, len(parts), part)
	tip := k.cleanTip(ctx, c)
	if k.PartWorker {
		return k.runPartWorker(ctx, report, c, label, part, tip)
	}
	if c.data != nil && c.data.reached != nil && k.Out != nil {
		fmt.Fprintf(k.Out, "%s\n", c.data.line())
	}
	// Said before the part starts: a part counts at its commit alone (mw-gq6.2110).
	k.warnUnfinishedMarks(ctx, c)
	k.warnRefusalsOfTheCommits(ctx, c)
	fit, unknown := k.partFitOf(ctx, c.path.Rig, k.Part, k.began)
	if c.data != nil {
		// The figures kept for the rig's part N are not this part's, and none is
		// kept for a data scope's part: in a check kept to a call its length is not
		// known, so one that takes the merge slot is run by a process of its own, as
		// any part with no figure is, and not in the call, which the tool cut off at
		// ten minutes with nothing said (mw-2k3zxmt).
		fit, unknown = nil, k.keptToCall()
	}
	if fit != nil && k.refusedLate(ctx, c, report.Attempt) {
		fit.refusedBefore = true
	}
	if why := PartSlotReason(part); why != "" && k.Slot != nil && k.Out != nil {
		// Said before any wait, so that a Builder held up on the slot reads the cause
		// as its own command's and not as a landing's (mw-gq6.2003).
		fmt.Fprintf(k.Out, "  note    %s\n", k.takesSlotLine(c.slotName(), label, why))
	}
	if k.detachesPart(part, fit, unknown) {
		return k.checkPartDetached(ctx, report, c, label, part, tip)
	}
	if k.cannotHoldSlotPastCall(part, fit) {
		return report, k.earlierPass(ctx, c, report.Attempt, tip).told(label, errors.New(k.cannotDetachLine(c, label, fit, PartSlotReason(part))))
	}

	if unknown && k.Slot != nil && PartNeedsSlot(part) && k.Out != nil {
		// It cannot start a process: the part is run in the call as it was, and the
		// call says before it starts that it may be cut off (mw-gq6.1331).
		fmt.Fprintf(k.Out, "  note    %s\n", k.noFigurePartLine(c, label))
	}

	// The part waits for a calm host, as a whole check does, before anything else
	// of it, and what the wait leaves is what the merge slot is waited for in
	// (mw-gq6.987).
	// It is read by the check's clock (CallNow), as a whole check's is (mw-gq6.1135).
	// Both start with the call, as a whole check's do (mw-gq6.1251).
	began := k.began
	left := func() time.Duration {
		return max((k.partSlotWait() - k.callNow().Sub(began)).Round(time.Millisecond), 0)
	}
	earlier := k.earlierPass(ctx, c, report.Attempt, tip)
	before, err := k.calmForPart(ctx, c, report.Attempt, k.Part, label, left)
	if err != nil {
		return report, earlier.told(label, fmt.Errorf("checking %s: %w", c.id, err))
	}

	if k.Slot != nil && PartNeedsSlot(part) {
		holding, err := k.takeSlotFit(ctx, c, fit, left(), slotTry{
			label:  label,
			noun:   "part",
			record: CheckPartHeldFileName(report.Attempt, k.Part),
			late:   CheckPartLateFileName(report.Attempt, k.Part),
			again:  fmt.Sprintf("run the same part again with `mw check %s --part %d%s`", c.id, k.Part, c.wholeFlag()),
			why:    PartSlotReason(part),
		})
		if err != nil {
			return report, earlier.told(label, fmt.Errorf("checking %s: %w", c.id, err))
		}
		defer holding.Release(ctx)
	}
	if fit != nil && fit.late() {
		// A wait for a calm host of minutes can have eaten the call (a part that
		// took the slot was asked this when it won it).
		k.keepRefusedLate(ctx, c, report.Attempt)
		return report, earlier.told(label, fmt.Errorf("checking %s: %s did not start: the part needs about %s and only %s is left in this call%s, after waiting for %s to calm; nothing was run: run the same part again with `mw check %s --part %d%s`",
			c.id, label, gateWaited(fit.expected), gateWaited(fit.left()), fit.marginSaid(), k.Host, c.id, k.Part, c.wholeFlag()))
	}
	return k.runPart(ctx, report, c, label, part, tip, fit, before)
}

// earlierPass is the commit a part's record says it passed at when that is not
// the commit at the tip the call checks (empty when it says no such thing): a pass
// of an earlier commit is not a pass of this one, and a call that did not run the
// part at the tip must not say or print that it passed (mw-gq6.1304).
type earlierPass string

// earlierPass reads the record of this check's part for a pass at a commit other
// than tip. A record with no commit (the worktree held uncommitted work), or one
// of a failure, a hung part or a hand-back, is not one.
func (k Check) earlierPass(ctx context.Context, c *closeOut, attempt int, tip string) earlierPass {
	if k.Records == nil {
		return ""
	}
	text, err := k.Records.ReadRunFile(ctx, c.id, CheckPartFileName(attempt, k.Part))
	if err != nil {
		return ""
	}
	return earlierPassOf(text, tip, c.dataState)
}

func earlierPassOf(record, tip string, gate dataState) earlierPass {
	lines := strings.Split(record, "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[1]) != partPassed {
		return ""
	}
	at, word, ok := partHead(lines[0])
	if !ok || !gate.readsRecord(word) || at == partNoTip || at == tip {
		return ""
	}
	return earlierPass(at)
}

// said is the words a call that did not run the part at this commit ends with.
func (e earlierPass) said(label string) string {
	return fmt.Sprintf("%s has not run at this commit (last passed at %s)", label, shortCommit(string(e)))
}

// told is err, a part's not having started, with that said after it when the
// part's record is of a pass at an earlier commit.
func (e earlierPass) told(label string, err error) error {
	if e == "" {
		return err
	}
	return fmt.Errorf("%w; %s", err, e.said(label))
}

// runPartWorker is the process a call started for the part. It waits for no calm
// host, which the call that started it did. A part that takes no merge slot runs at
// once; one that takes it (PartNeedsSlot, and a slot to take: the process was not
// told --no-slot) waits for it itself, for what its own wait allows, and holds it
// for the part alone, so the call that started it never held or waited for the
// slot (mw-gq6.1289). A wait for the slot that ends without it is closed as handed
// back, as a part that could not run is.
func (k Check) runPartWorker(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string) (CheckReport, error) {
	if k.Slot != nil && PartNeedsSlot(part) {
		holding, err := k.takeSlotFit(ctx, c, nil, k.partSlotWait(), slotTry{
			label:  label,
			noun:   "part",
			record: CheckPartHeldFileName(report.Attempt, k.Part),
			again:  fmt.Sprintf("run the same part again with `mw check %s --part %d%s`", c.id, k.Part, c.wholeFlag()),
			why:    PartSlotReason(part),
		})
		if err != nil {
			err = fmt.Errorf("checking %s: %w", c.id, err)
			k.closeRunningRecord(ctx, c, report.Attempt, err)
			return report, err
		}
		defer holding.Release(ctx)
	}
	return k.runPart(ctx, report, c, label, part, tip, nil, LoadReading{})
}

// runPart runs part n of the gate in the story's worktree and keeps what it said:
// checkPart's last step, and the whole of a part worker's. A part worker's record
// was made to say "running" by the call that started it, so a worker that ends in
// an error without keeping a result (could not run, handed back on the wait for the
// run again, record not kept) closes it as handed back, and the call waiting for it
// tells that rather than a process stopped (mw-gq6.1065).
func (k Check) runPart(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string, fit *callFit, before LoadReading) (CheckReport, error) {
	report, err := k.runPartKeeping(ctx, report, c, label, part, tip, fit, before)
	if err != nil && k.PartWorker {
		k.closeRunningRecord(ctx, c, report.Attempt, err)
	}
	return report, err
}

// closeRunningRecord puts the hand-back in place of "running" in the record of the
// part, unless the record already holds a result (a part that failed is an error
// too, and keeps its failure). The write does not end with a cancelled context: a
// worker that was cancelled is the case it is for.
func (k Check) closeRunningRecord(ctx context.Context, c *closeOut, attempt int, handed error) {
	ctx = context.WithoutCancel(ctx)
	name := CheckPartFileName(attempt, k.Part)
	if text, err := k.Records.ReadRunFile(ctx, c.id, name); err == nil {
		if lines := strings.Split(text, "\n"); len(lines) >= 2 {
			switch strings.TrimSpace(lines[1]) {
			case partPassed, partFailed:
				return
			}
		}
	}
	record := fmt.Sprintf("%s\n%s\n%s\n", c.recordHead(""), partHandedBack, handed.Error())
	_, _ = k.Records.PutRunFile(ctx, c.id, name, record)
}

func (k Check) runPartKeeping(ctx context.Context, report CheckReport, c *closeOut, label string, part GatePart, tip string, fit *callFit, before LoadReading) (CheckReport, error) {
	if fit != nil && k.Out != nil {
		fmt.Fprintf(k.Out, "  part    expected about %s, %s left in this call\n", gateWaited(fit.expected), gateWaited(fit.left()))
	}
	if k.PartWorker && k.Logs != nil {
		// What the part prints is copied to a file as it prints it, which is how a
		// call waiting for this process tells work from a hang.
		if progress, err := os.OpenFile(k.Logs.RunFile(c.id, CheckPartProgressFileName(report.Attempt, k.Part)), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
			defer progress.Close()
			ctx = WithRunProgress(ctx, progress)
		}
	}
	// The test-runner slot is taken before the part's clock starts, so that a wait
	// for it is bounded by the call and is no part of how long the part took
	// (mw-gq6.2271).
	slot, err := k.takeRunSlot(WithTestRunFor(ctx, c.id), c, label)
	if err != nil {
		return report, fmt.Errorf("checking %s: %s could not be run: %w", c.id, label, err)
	}
	if slot.held != "" {
		earlier := k.earlierPass(ctx, c, report.Attempt, tip)
		return report, earlier.told(label, fmt.Errorf("checking %s: %w", c.id, k.runSlotRefusal(ctx, c, report.Attempt, k.Part, label, slot)))
	}
	if slot.waited > 0 && fit != nil && fit.late() {
		slot.release()
		k.keepRefusedLate(ctx, c, report.Attempt)
		earlier := k.earlierPass(ctx, c, report.Attempt, tip)
		return report, earlier.told(label, fmt.Errorf("checking %s: %s did not start: the part needs about %s and only %s is left in this call%s, after waiting for a test-runner slot; nothing was run: run the same part again with `mw check %s --part %d%s`",
			c.id, label, gateWaited(fit.expected), gateWaited(fit.left()), fit.marginSaid(), c.id, k.Part, c.wholeFlag()))
	}
	ranFrom := k.callNow()
	checked, err := runTestsLine(slot.ctx, k.Parts, c.path.Rig, c.worktree, part.Command)
	slot.release()
	if err != nil {
		return report, fmt.Errorf("checking %s: %s could not be run: %w", c.id, label, err)
	}
	// A run that failed is kept before anything can write over it: the run again
	// below, a later call that starts the part afresh (mw-gq6.1970).
	var reword func(redShown)
	if !checked.Passed && !checked.NotRun {
		reword = k.keepFailedRun(ctx, c, report.Attempt, tip, checked)
	}
	// A part that failed while the host was far over its cores is run once more
	// when it calms, as a whole check's tests are, and only that run counts
	// (mw-gq6.1060). before is the reading the part began at. Any other failure
	// has its failing tests run alone, and where they pass the part is run again
	// (mw-gq6.2303).
	var runSaid []string
	var shown redShown // what a run alone showed of the failure that stands
	if !checked.Passed && !checked.NotRun {
		again, err := k.runPartAgain(ctx, c, report.Attempt, k.Part, label, part, checked, before, fit)
		if err != nil {
			return report, fmt.Errorf("checking %s: %w", c.id, err)
		}
		rerun := again.Said != ""
		if rerun {
			checked, runSaid, ranFrom = again.Again, []string{again.Said}, again.From
		} else {
			alone, err := k.runPartAlone(ctx, c, report.Attempt, k.Part, label, part, checked, again.Busy, fit, k.callNow().Sub(ranFrom))
			if err != nil {
				return report, fmt.Errorf("checking %s: %w", c.id, err)
			}
			runSaid, shown = alone.Said, alone.Shown
			reword(shown)
			if alone.Again != nil {
				checked, ranFrom, rerun = *alone.Again, alone.From, true
			}
		}
		if rerun && !checked.Passed && !checked.NotRun {
			k.keepFailedRun(ctx, c, report.Attempt, tip, checked)
		}
	}
	// The record says which commit the part ran at only when nothing else was in
	// the worktree and the tip did not move while it ran.
	tip = k.tipAfterRun(ctx, c, tip)

	result := partPassed
	if !checked.Passed {
		result = partFailed
	}
	record := partRecordOf(c.recordHead(tip), result, checked, shown)
	if _, err := k.Records.PutRunFile(ctx, c.id, CheckPartFileName(report.Attempt, k.Part), record); err != nil {
		return report, fmt.Errorf("checking %s: what %s said could not be kept in the run: %w", c.id, label, err)
	}

	// How long a part that passed took is kept, by part number and host, for the
	// fit test of the next foreground call (mw-gq6.944).
	if checked.Passed && !checked.NotRun && c.data == nil {
		//mw:realclock At is the date the part's time was kept at, written to the part-time note; the seconds it took read callNow
		taken := PartTime{Story: c.id, Rig: c.path.Rig, Host: k.Host, Part: k.Part, At: time.Now(), Seconds: k.callNow().Sub(ranFrom).Seconds()}
		_, _ = k.Records.PutRunFile(ctx, c.id, CheckPartTimeFileName(report.Attempt, k.Part), taken.String())
	}

	var said strings.Builder
	fmt.Fprintf(&said, "check on %s: %s\n", k.Host, c.id)
	if c.data != nil && c.data.reached == nil {
		fmt.Fprintf(&said, "%s\n", c.data.line())
	}
	for _, line := range runSaid {
		fmt.Fprintf(&said, "  %s\n", line)
	}
	if kept := k.keptFailuresSaid(ctx, c, report.Attempt, checked.Passed); kept != "" {
		fmt.Fprintf(&said, "  %s\n", kept)
	}
	switch {
	case checked.NotRun:
		fmt.Fprintf(&said, "  %s could not be run: `%s` did not start, so this host is missing something the command needs (a toolchain not on its PATH?)\n", label, checked.Command)
	case checked.Passed:
		fmt.Fprintf(&said, "  %s passed", label)
		if tip != "" {
			fmt.Fprintf(&said, " at %s", shortCommit(tip))
		} else {
			said.WriteString(", but the worktree held uncommitted work, so the last call will not count it")
		}
		said.WriteString("\n")
	default:
		fmt.Fprintf(&said, "  %s failed: `%s`\n", label, checked.Command)
	}
	if !checked.Passed {
		if block := shown.block(checked.Output); block != "" {
			said.WriteString(indented(block))
		}
		said.WriteString(indented(checked.Tail(CheckLines)))
	}
	if k.Out != nil {
		fmt.Fprint(k.Out, said.String())
	}
	if !checked.Passed {
		return report, fmt.Errorf("checking %s: %s did not pass, so mw next would not land it", c.id, label)
	}
	return report, nil
}

func (k Check) partSlotWait() time.Duration {
	if k.PartSlotWait > 0 {
		return k.PartSlotWait
	}
	return CheckPartSlotWait
}

// CheckPartRunSlotFileName is the name of the record of the waits of part n of a
// story's attempt for one of the host's test-runner slots, in the story's run
// directory, one file for the part and the attempt (mw-gq6.2271).
func CheckPartRunSlotFileName(attempt, n int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-part-%d-run.slot", attempt, n)
}

// runSlotNaming is the least a part in a call waits for a test-runner slot, with
// nothing left of its wait too: long enough to be told who holds the slots.
const runSlotNaming = time.Second

// runSlot is what a part's wait for a test-runner slot came to.
type runSlot struct {
	// ctx is what the run is made with, so that it takes no second slot, and
	// release gives the slot back.
	ctx     context.Context
	release func()
	// waited is how long the slot was waited for, zero when one was free.
	waited time.Duration
	// held, when it is not empty, says who holds the slots: none came inside the
	// call's wait, and nothing is held. since is when that wait began.
	held  string
	since time.Time
}

// takeRunSlot takes one of the host's test-runner slots for a run of a part's
// command line, or of a whole check's tests (runSlotChecks). In a call the wait
// is what is left of the check's one deadline, which the merge slot and the calm
// host are waited for in too. A part worker is a process of its own, which no
// call cuts off, as are a whole check's gate worker and a whole check started
// with --background or --wait: they wait as long as it takes. A runner that says
// nothing of its slots takes its own, inside the run.
func (k Check) takeRunSlot(ctx context.Context, c *closeOut, label string) (runSlot, error) {
	slot := runSlot{ctx: ctx, release: func() {}}
	slots, ok := k.Parts.(RunSlotHolder)
	if !ok {
		return slot, nil
	}
	held, release, free, err := slots.TryRunSlot(ctx, c.path.Rig)
	if err != nil {
		return slot, err
	}
	if free {
		slot.ctx, slot.release = held, release
		return slot, nil
	}
	wait, cancel := ctx, context.CancelFunc(func() {})
	if k.keptToCall() || (k.Part != 0 && !k.PartWorker) {
		wait, cancel = k.boundByClock(ctx, max(k.partSlotWait()-k.spentSince(ctx, k.began), runSlotNaming))
	}
	defer cancel()
	slot.since = k.callNow()
	holders := "this host's test-runner slots are all taken"
	held, release, err = slots.HoldRunSlot(ctx, wait, c.path.Rig, func(line string) {
		holders = slotHoldersOf(line)
		if k.Out != nil {
			fmt.Fprintf(k.Out, "  wait    before %s starts: %s\n", label, line)
		}
	})
	slot.waited = k.callNow().Sub(slot.since)
	switch {
	case err == nil:
		slot.ctx, slot.release = held, release
	case ctx.Err() == nil && errors.Is(wait.Err(), context.DeadlineExceeded):
		slot.held = holders
	default:
		return slot, err
	}
	return slot, nil
}

// slotHoldersOf is the line a wait for a test-runner slot says, less its last
// clause, which says that the waiting run starts when a slot ends: a hand-back
// starts nothing.
func slotHoldersOf(line string) string {
	if i := strings.LastIndex(line, "; "); i >= 0 && strings.HasSuffix(line, " and starts when one ends") {
		return line[:i]
	}
	return line
}

// runSlotRefusal is the one line a part ends with when no test-runner slot came
// inside its call: who holds them and the same part to run again. A part handed
// back on them again in the same attempt is counted as the one wait it is.
func (k Check) runSlotRefusal(ctx context.Context, c *closeOut, attempt, n int, label string, slot runSlot) error {
	again := fmt.Sprintf("run the same part again with `mw check %s --part %d%s`", c.id, n, c.wholeFlag())
	earlier := k.noteWait(ctx, c.id, CheckPartRunSlotFileName(attempt, n), slot.held, slot.since)
	if earlier != "" {
		k.noteLimit(ctx, c, slot.held, "the test-runner slots")
		return fmt.Errorf("%s did not start: after %s %s, and nothing was run; they were taken when this part was tried at %s as well, which is counted once for this attempt and is not a failure of the part: %s, and if the slots are taken again, comment on the story naming the part and who holds them, and hand back",
			label, gateWaited(slot.waited), slot.held, earlier, again)
	}
	return fmt.Errorf("%s did not start: after %s %s, and nothing was run; that is the holders' wait and not a failure of the part: %s",
		label, gateWaited(slot.waited), slot.held, again)
}

// CheckWholeRunSlotFileName is the name of the record of the waits of a whole
// check of a story's attempt for one of the host's test-runner slots, in the
// story's run directory (mw-gq6.2305).
func CheckWholeRunSlotFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-run.slot", attempt)
}

// wholeGateLabel names a whole check's run of the rig's tests in the lines of its
// wait for a test-runner slot.
const wholeGateLabel = "the rig's gate"

// runSlotChecks runs the rig's tests of a whole check with one of the host's
// test-runner slots taken first (Check.takeRunSlot), so that in a call the wait
// for it ends with the check's one deadline and not with the call cut off while
// the merge slot and the gate lock are held (mw-gq6.2305). The wait is counted on
// c's gate record as none of the gate's time. A wait that ends with no slot, or
// one that left the gate no room in its call (fit), runs nothing: the line that
// says so ends the check, and what holds the merge slot and the gate lock gives
// them back as for any run that could not be made.
type runSlotChecks struct {
	k       Check
	c       *closeOut
	attempt int
	fit     *callFit
	inner   Checks
}

// Run implements Checks.
func (r *runSlotChecks) Run(ctx context.Context, rig, dir string) (Checked, error) {
	slot, err := r.k.takeRunSlot(ctx, r.c, wholeGateLabel)
	if err != nil {
		return Checked{}, err
	}
	if slot.held != "" {
		return Checked{}, r.k.wholeRunSlotRefusal(ctx, r.c, r.attempt, slot)
	}
	defer slot.release()
	r.c.gate.slotWaited += slot.waited
	if slot.waited > 0 && r.fit != nil && r.fit.late() {
		line := fmt.Sprintf("%s did not start: it needs about %s and only %s is left in this call%s, after waiting for a test-runner slot; nothing was run: %s; %s",
			wholeGateLabel, gateWaited(r.fit.expected), gateWaited(r.fit.left()), r.fit.marginSaid(), wholeTry(r.c, wholeGateLabel, "").again, backgroundWay(r.c.id))
		r.k.waiting.set(line)
		return Checked{}, errors.New(line)
	}
	return r.inner.Run(slot.ctx, rig, dir)
}

// wholeRunSlotRefusal is runSlotRefusal for a whole check: who holds the slots
// and the same check to run again, as the line the check ends with, so that
// nothing is counted. A check handed back on them again in the same attempt is
// counted as the one wait it is.
func (k Check) wholeRunSlotRefusal(ctx context.Context, c *closeOut, attempt int, slot runSlot) error {
	try := wholeTry(c, wholeGateLabel, CheckWholeRunSlotFileName(attempt))
	line := fmt.Sprintf("%s did not start: after %s %s, and nothing was run; that is the holders' wait and not a failure of the %s: %s",
		try.label, gateWaited(slot.waited), slot.held, try.noun, try.again)
	if earlier := k.noteWait(ctx, c.id, try.record, slot.held, slot.since); earlier != "" {
		k.noteLimit(ctx, c, slot.held, "the test-runner slots")
		line = fmt.Sprintf("%s did not start: after %s %s, and nothing was run; they were taken when this check was tried at %s as well, which is counted once for this attempt and is not a failure of the %s%s",
			try.label, gateWaited(slot.waited), slot.held, earlier, try.noun,
			k.repeatedWaitEnd(ctx, c, try.label, try.again, ", and if the slots are taken again, comment on the story naming who holds them, and hand back"))
	}
	k.waiting.set(line)
	return errors.New(line)
}

// slotTry is what a check that waits for the merge slot is called in the line it
// ends with: label names it, noun is what a repeat is not a failure of, record is
// the run file that keeps its waits in the attempt (one per kind of try), and
// again is the command to run next.
type slotTry struct {
	label  string
	noun   string
	record string
	// late, when it is set, is the run file a refusal as late is kept in
	// (CheckPartLateFileName).
	late  string
	again string
	// why, when it is set, is why the part takes the slot (PartSlotReason): the
	// lines a wait for it ends with say so (mw-gq6.2003).
	why string
}

// because is what a line a slot wait ends with adds to say why the part took
// the slot, empty when the try has no reason to give.
func (t slotTry) because() string {
	return t.because2("")
}

// because2 is line with that said at its end.
func (t slotTry) because2(line string) string {
	if t.why == "" {
		return line
	}
	return line + "; the " + t.noun + " takes the slot because " + t.why
}

// takeSlotFor is takeSlotWithin for a wait of within.
func (k Check) takeSlotFor(ctx context.Context, c *closeOut, try slotTry, within time.Duration) (Holding, error) {
	return k.takeSlotFit(ctx, c, nil, within, try)
}

// takeSlotFit is takeSlotFor for a part that must fit the rest of its call: fit,
// when it is not nil, is asked once the slot is won, and a part that would not
// end inside what is left of the call is not started, the slot is given back and
// the place kept (mw-gq6.944).
func (k Check) takeSlotFit(ctx context.Context, c *closeOut, fit *callFit, within time.Duration, try slotTry) (Holding, error) {
	// A batch that will outlast the wait is not waited for (mw-gq6.2194).
	if holder, since, why, ok := k.batchOutlasts(ctx, c, within); ok {
		still := fmt.Sprintf("the merge slot of %s is still held by %s, since %s", c.slotName(), holder, k.sinceAgo(since))
		return nil, errors.New(k.limitForeseenNoted(ctx, c, try.label, why, still, holder) + try.because())
	}
	waitCtx, cancel := k.boundByClock(ctx, within)
	defer cancel()
	waitCtx, ask := k.askToKeep(waitCtx, c)
	if ask != nil && fit != nil {
		ask.Late = fit.late
	}
	holding, err := takeForCheck(waitCtx, slotOn(k.Slot, c.target), c.rigDir, fmt.Sprintf("%s checking %s", SeatIdentity("", k.Host), c.id))
	if err != nil {
		if errors.Is(err, ErrPlaceKeptLate) {
			if try.late != "" {
				_, _ = k.Records.PutRunFile(context.WithoutCancel(ctx), c.id, try.late, "refused as late\n")
			}
			return nil, errors.New(k.tooLatePartLine(try, c.slotName(), fit, ask))
		}
		return nil, k.slotRefusal(ctx, c, try, err, ask)
	}
	return holding, nil
}

// partFitOf is the fit of part n of the rig's gate to the call this check began,
// nil when the check is not asked to keep to a call (no CallBudget) or no figure
// for the part is known (mw-gq6.944). unknown says it is the second: the check is
// kept to a call and the host has no figure for the part, so that nothing says
// whether the part ends inside the call (mw-gq6.1331).
func (k Check) partFitOf(ctx context.Context, rig string, n int, began time.Time) (fit *callFit, unknown bool) {
	if k.CallBudget <= 0 || k.PartExpected == nil {
		return nil, false
	}
	expected := k.PartExpected(ctx, rig, n)
	if expected <= 0 {
		return nil, true
	}
	return &callFit{began: began, budget: k.CallBudget, expected: expected, now: k.CallNow}, false
}

// slotRefusal is the one line a check ends with when the merge slot could not be
// taken. A wait that ran out of its budget names who holds the slot, since
// when, and the command to run next, which is the same check again: the wait is
// the landing's, not the check's failure, and a check handed back on the slot
// again in the same attempt is counted as the one wait it is (mw-gq6.814,
// mw-gq6.817). Any other trouble is told as it was.
func (k Check) slotRefusal(ctx context.Context, c *closeOut, try slotTry, err error, ask *QueuePlace) error {
	var waited *SlotWaitError
	if ctx.Err() != nil || !errors.As(err, &waited) || !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the merge slot of %s could not be taken: %w", c.slotName(), err)
	}
	since := "a moment ago"
	if !waited.Since.IsZero() {
		since = k.sinceAgo(waited.Since)
	}
	if line, ok := k.placeKept(try, fmt.Sprintf("the merge slot of %s", c.slotName()), waited.Holder, since, ask); ok {
		return errors.New(line)
	}
	if k.HandBackAtOnce {
		return errors.New(k.limitReachedNoted(ctx, c, try.label, waited.Waited, fmt.Sprintf("the merge slot of %s is still held by %s, since %s", c.slotName(), waited.Holder, since), waited.Holder) + try.because())
	}
	earlier := k.noteSlotWait(ctx, c.id, try.record, waited)
	if earlier != "" {
		// The line tells the Builder to hand back if the slot is held again: keep
		// what the close-out reads that hand-back by (mw-gq6.1516).
		k.noteLimit(ctx, c, fmt.Sprintf("the merge slot of %s is still held by %s, since %s", c.slotName(), waited.Holder, since), waited.Holder)
		return fmt.Errorf("%s did not start: after %s the merge slot of %s is still held by %s, since %s, and nothing was run; it was held when this %s was tried at %s as well, which is counted once for this attempt and is not a failure of the %s%s%s",
			try.label, waited.Waited.Round(time.Second), c.slotName(), waited.Holder, since, try.noun, earlier, try.noun,
			k.repeatedWaitEnd(ctx, c, try.label, try.again, fmt.Sprintf(", and if the slot is held again, comment on the story naming this %s and who holds the slot, and hand back", try.noun)), try.because())
	}
	return fmt.Errorf("%s did not start: after %s the merge slot of %s is still held by %s, since %s, and nothing was run; that is the landing's wait and not a failure of the %s: %s%s",
		try.label, waited.Waited.Round(time.Second), c.slotName(), waited.Holder, since, try.noun, try.again, try.because())
}

// sinceAgo is how a line says since when a slot has been held.
func (k Check) sinceAgo(since time.Time) string {
	return fmt.Sprintf("%s (%s ago)", since.UTC().Format("15:04:05Z"), k.callNow().Sub(since).Round(time.Second))
}

// noteSlotWait keeps what a check waited on in the attempt, once for the record
// named: the first time it was handed back on the slot, who held it and since
// when. It returns when the part was first handed back if it had been
// before, and "" otherwise, or when the record cannot be kept.
func (k Check) noteSlotWait(ctx context.Context, storyID, name string, waited *SlotWaitError) string {
	return k.noteWait(ctx, storyID, name, waited.Holder, waited.Since)
}

// noteWait is noteSlotWait for any wait a check is handed back on: holder says
// what it waited on (who has the slot, the host's load), since when that began.
func (k Check) noteWait(ctx context.Context, storyID, name, holder string, since time.Time) string {
	if k.Records == nil {
		return ""
	}
	if text, err := k.Records.ReadRunFile(ctx, storyID, name); err == nil {
		if first, _, _, ok := slotWaitOf(text); ok {
			return first
		}
	}
	sinceAt := ""
	if !since.IsZero() {
		sinceAt = since.UTC().Format("15:04:05Z")
	}
	//mw:realclock the time of day a wait began, written to the wait note for the line a later call tells
	record := fmt.Sprintf("%s %s\nholder %s\nsince %s\n", slotWaitWord, time.Now().UTC().Format("15:04:05Z"), holder, sinceAt)
	_, _ = k.Records.PutRunFile(ctx, storyID, name, record)
	return ""
}

// slotWaitWord begins the first line of a record of a part's wait on the slot,
// followed by when the part was first handed back.
const slotWaitWord = "held"

// slotWaitOf reads a record of a part's wait: when it was first handed back, who
// held the slot and since when.
func slotWaitOf(text string) (first, holder, since string, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch word {
		case slotWaitWord:
			first, ok = rest, rest != ""
		case "holder":
			holder = rest
		case "since":
			since = rest
		}
	}
	return first, holder, since, ok
}

// CheckWholeHeldFileName is the name of the record of the waits of a whole check's
// tests (no --part) on the merge slot, in the story's run directory, one for the
// attempt; CheckSpecsHeldFileName the same for its changed specs (mw-gq6.817).
func CheckWholeHeldFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-whole.slot", attempt)
}

func CheckSpecsHeldFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d-specs.slot", attempt)
}

// wholeTry is how a whole check's tests, or its changed specs, are named when they
// are handed back on the merge slot.
func wholeTry(c *closeOut, label, record string) slotTry {
	return slotTry{
		label:  label,
		noun:   "check",
		record: record,
		again:  fmt.Sprintf("run the same check again with `mw check %s%s`", c.id, c.wholeFlag()),
	}
}

// indented is text with four spaces before each line, ending in a newline.
func indented(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		b.WriteString("    " + line + "\n")
	}
	return b.String()
}

// recordedGate is the rig's gate as the last call of a split gate reads it:
// nothing is run, each part's record is read, and the gate passed when every
// part passed at the commit at the branch's tip. What it says of the parts that
// did not is the refusal's detail, with the command that would fix each.
type recordedGate struct {
	records CheckRecords
	storyID string
	attempt int
	parts   []GatePart
	// tip is the branch's tip when the worktree holds nothing else, empty when
	// it does or the tip could not be read: then no part's run covers it.
	tip string
	// gate says which records are of this gate's parts, and not of another gate's of
	// the same number.
	gate dataState
}

// Run implements Checks.
func (g recordedGate) Run(ctx context.Context, _, _ string) (Checked, error) {
	var found []string
	if g.tip == "" {
		found = append(found, "the worktree holds uncommitted work or its tip could not be read, so no part's run covers it: commit, then run the parts")
	}
	for i, part := range g.parts {
		fix := fmt.Sprintf(": mw check %s --part %d%s", g.storyID, i+1, g.gate.wholeFlag())
		switch g.stateOf(ctx, i+1) {
		case partPassed:
		case partFailed:
			found = append(found, fmt.Sprintf("part %d (%s) failed at this commit%s", i+1, part.Name, fix))
		case partHung:
			found = append(found, fmt.Sprintf("part %d (%s) was killed as hung (%s)%s", i+1, part.Name, g.saidOf(ctx, i+1), fix))
		case partHandedBack:
			found = append(found, fmt.Sprintf("part %d (%s) was handed back without a result (%s)%s", i+1, part.Name, g.saidOf(ctx, i+1), fix))
		default:
			found = append(found, fmt.Sprintf("part %d (%s) has not been run at this commit%s%s%s", i+1, part.Name, fix, g.heldNote(ctx, i+1), g.staleNote(ctx, i+1)))
		}
	}
	return Checked{
		Command: fmt.Sprintf("the rig's gate in %d parts", len(g.parts)),
		Passed:  len(found) == 0,
		Output:  strings.Join(found, "\n"),
	}, nil
}

// heldNote is what an unrun part's line adds when the part was handed back on the
// merge slot in this attempt: who held it, so that whoever reads the refusal
// knows the part never ran, rather than failed (mw-gq6.814).
func (g recordedGate) heldNote(ctx context.Context, n int) string {
	text, err := g.records.ReadRunFile(ctx, g.storyID, CheckPartHeldFileName(g.attempt, n))
	if err != nil {
		return ""
	}
	first, holder, since, ok := slotWaitOf(text)
	if !ok {
		return ""
	}
	said := fmt.Sprintf(" (it waited on the merge slot held by %s", holder)
	if since != "" {
		said += ", since " + since
	}
	return said + fmt.Sprintf(" when it was tried at %s: that is a wait, not a failure of the part)", first)
}

// staleNote is what an unrun part's line adds when the part's record is of a pass
// at an earlier commit: that commit, and that a commit since, a doc or a wording
// too, makes the part run again (mw-gq6.1052). Without it the part reads as never
// run, and a Builder that edited after the parts passed does not see why.
func (g recordedGate) staleNote(ctx context.Context, n int) string {
	if g.tip == "" {
		return ""
	}
	text, err := g.records.ReadRunFile(ctx, g.storyID, CheckPartFileName(g.attempt, n))
	if err != nil {
		return ""
	}
	earlier := earlierPassOf(text, g.tip, g.gate)
	if earlier == "" {
		return ""
	}
	return fmt.Sprintf(" (it passed at %s, an earlier commit; any commit since, a doc too, makes it run again)", shortCommit(string(earlier)))
}

// saidOf is what part n's record says after its second line, as one line: the
// words of the kill of a hung part or of the error a part was handed back with.
func (g recordedGate) saidOf(ctx context.Context, n int) string {
	text, err := g.records.ReadRunFile(ctx, g.storyID, CheckPartFileName(g.attempt, n))
	if err != nil {
		return ""
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 3 {
		return ""
	}
	return strings.Join(strings.Fields(strings.Join(lines[2:], " ")), " ")
}

// stateOf is what part n's record says of the commit at the tip: partPassed,
// partFailed, or empty when there is no record of a run at the tip, or it is of
// another gate's part of that number (dataState.readsRecord). A part killed
// as hung or handed back is kept with no tip (its run came to no result at any
// commit), and reads as partHung or partHandedBack (mw-82lb97i.14).
func (g recordedGate) stateOf(ctx context.Context, n int) string {
	if g.tip == "" {
		return ""
	}
	text, err := g.records.ReadRunFile(ctx, g.storyID, CheckPartFileName(g.attempt, n))
	if err != nil {
		return ""
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return ""
	}
	tip, word, ok := partHead(lines[0])
	if !ok || !g.gate.readsRecord(word) {
		return ""
	}
	if tip == partNoTip {
		switch result := strings.TrimSpace(lines[1]); result {
		case partHung, partHandedBack:
			return result
		}
		return ""
	}
	if tip != g.tip {
		return ""
	}
	switch result := strings.TrimSpace(lines[1]); result {
	case partPassed, partFailed:
		return result
	}
	return ""
}
