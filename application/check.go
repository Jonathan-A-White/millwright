package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Check is what a Builder runs on its own branch before its session ends: the
// checks mw next makes before it lands a story — the branch has commits, none
// is signed as a machine's work, every step of the formula is closed and the
// rig's own tests pass in the worktree — run now, while a refusal is still
// cheap to fix, and worded as mw next would word it.
//
// It is read-only, and that is the point of it. It writes nothing to the
// tracker, the ledger, the vault or git: no comment, no run state, no fetch. (When
// the tests fail in the worktree and the target has commits the branch was cut
// before, it merges the target in a throwaway landing worktree, taken away
// again, and runs them there once more, as mw next would: mw-gq6.553.) The
// two things it takes are the rig's merge slot and then the host's gate lock,
// around the rig's tests only, so that a close-out's gate and a check's gate on
// one rig, or on any rig of a host, never run at once and starve each other; it
// waits for both within one nine-minute budget, and gives both back when the
// tests are done (mw-gq6.906). It does not fetch, so the commits are counted against the target
// branch as the rig last saw the remote's; it does not read the session's
// result, which does not exist until the session ends; and it does not try the
// merge, so a branch it passes can still be stopped by a conflict.
//
// Unlike mw next, which stops at the first refusal, Check reports every check
// that fails, because a session that fixes one and runs it again pays for the
// tests each time.
type Check struct {
	// BdLocks names the steps whose close a mw bd gave up on for the bd lock, so that the
	// check says so and not that they are open (mw-gq6.1505).
	BdLocks BdLockNotes

	// waiting is the one line a foreground check ended with, set when a wait ran
	// out and its place was kept; shared by every copy of the Check one check()
	// makes.
	waiting *waitingLine

	// kept is the log of the check, written as the check goes (mw-gq6.1251); shared
	// by every copy of the Check one Run makes.
	kept *keptLog

	// began is when the call began (CallBegan, or when Run was called), the one
	// start every bound of the check is measured from (mw-gq6.1251).
	began time.Time

	Tracker WorkTracker
	Landing Landing
	Checks  Checks

	// Rules reads the rig's file for its changelog_check, which a check runs on
	// the story's What's new line written into the rig's changelog files, as mw
	// next does (changelogcheck.go, mw-gq6.1610). Nil runs none.
	Rules EpicRules

	// SpecChecks runs the rig's changed-specs command after its tests, on the
	// specs the branch added or changed (mw-gq6.366). Nil runs none.
	SpecChecks SpecChecks

	// NamedChecks runs just the tests that failed, by name, on the target
	// branch alone, so that a check says when main is red itself (mw-gq6.645).
	// Nil never asks.
	NamedChecks NamedChecks

	// Changes reads the files the story's branch changes, so that mw check
	// refuses what mw next would while the session can still mend it: a
	// git+ssh:// line in a lockfile, build output, a grind example not proved
	// live (mw-gq6.800). Nil looks at none, as Next's own.
	Changes BranchChanges

	// AddedLines reads the lines the story's branch adds, so that a check
	// refuses a branch whose own diff says it is unfinished, as mw next does
	// (mw-gq6.1713). Nil looks at none.
	AddedLines BranchAddedLines

	// Slot is the merge slot of the rig, taken around the rig's tests: shared
	// with the other stories' checks when it can be (SharedMergeSlot), so that
	// they run side by side, and apart from a landing, which holds it alone.
	// Nil takes no slot.
	Slot MergeSlot

	// GateLock is the host's gate lock, the one a close-out's gate takes
	// (mw-gq6.388). A whole check takes it after the slot, around the rig's tests
	// and the changed specs, so that one gate-weight run goes at a time on the
	// host (mw-gq6.906); it shares PartSlotWait with the slot and the wait for a
	// calm host. A --part does not
	// take it. Nil takes none, as does a check with no Slot (--no-slot).
	GateLock GateLock

	// GateNoticeEvery is how often a check waiting for the gate lock says so
	// again; CheckGateNoticeEvery when zero.
	GateNoticeEvery time.Duration

	// PartSlotWait is the most a check waits for the slot, a --part or the whole
	// of one (mw-gq6.817); CheckPartSlotWait when zero. A whole check spends it
	// once across the slot, the gate lock and the calm host (mw-gq6.915), and,
	// with HandBackAtOnce, once more for what follows tests that passed
	// (mw-gq6.2382).
	PartSlotWait time.Duration

	// HandBackAtOnce is set for a whole check whose wait limit (PartSlotWait) is
	// the Builder's to set and long enough to outwait a gate (mw-gq6.938): a wait
	// that runs out then says that the limit was reached and tells the Builder to
	// hand back at once, not to run the check again, which would only queue again.
	HandBackAtOnce bool

	// KeepPlace, when it is set, is how long a foreground check's place in the
	// queue for the merge slot or the host's gate lock outlives the call that
	// waited for it (mw-gq6.939).
	KeepPlace time.Duration

	// CallBudget is how much of one foreground tool call a Builder's whole check
	// may spend (CheckCallBudget), and GateExpected is how long the rig's gate
	// usually takes on this host, 0 when no figure is known. A check that gets the
	// host's gate lock when the gate would not end inside what is left of the call
	// does not start it (mw-gq6.940). Zero CallBudget, or no figure, starts the gate
	// whenever the lock is had.
	CallBudget   time.Duration
	GateExpected func(ctx context.Context, rig string) time.Duration
	// CallNow, when it is set, is the clock the fit of the gate to the call is
	// read by (when the call began, what is left of it), and the clock a whole
	// check's one deadline for its waits is read by: the real clock when it
	// is nil. A test of the fit or of the waits moves it by hand instead of sleeping
	// and hoping the host does not take longer than its margin (mw-gq6.983,
	// mw-gq6.991).
	CallNow func() time.Time

	// CallBegan, when it is set, is when the Builder's call began: the command's own
	// start, before it read its configuration, the story or the host's load. Every
	// wait of the check and the fit of the gate to the call are measured from it,
	// so a slow start (each tracker call of a host at load 43 waits for the host to
	// be quiet) is spent out of the call and not out of a nine minutes that began
	// after it (mw-gq6.1251). Zero is the moment Run is called.
	CallBegan time.Time

	// PartExpected is the same for part n of a split gate: how long it usually
	// takes on this host, 0 when no figure is known. A foreground --part that wins
	// the merge slot when the part would not end inside what is left of the call
	// does not start it (mw-gq6.944).
	PartExpected func(ctx context.Context, rig string, part int) time.Duration

	// Load is how busy this host is, read around the rig's tests as a
	// close-out reads it (mw-gq6.379): the check waits, up to LoadBound, for a
	// busy host to calm before the tests, and runs them once more when they fail
	// while it was busy. A nil Load, or a load that cannot be read, does
	// neither. LoadPoll, LoadBound and LoadWait are Next's own, with the same
	// defaults.
	Load      HostLoad
	LoadPoll  time.Duration
	LoadBound time.Duration
	LoadWait  func(ctx context.Context, d time.Duration) error

	// Host is which host this is, and Rigs is where each rig is checked out.
	Host string
	Rigs map[string]string

	// There runs the check on the host that worked the story, when this one did
	// not and holds neither its worktree nor its branch (checkthere.go). Nil
	// refuses, naming the command to run there. ThereFlags are the flags of this
	// call that go with it (--part, --wait, --no-slot).
	There      CheckElsewhere
	ThereFlags []string

	// Remote is the remote the target branch is read from. Empty is
	// DefaultRemote.
	Remote string

	// Logs is where the check's whole output is also kept, as runs/<story>/
	// check-<attempt>.log, so that a check run in the background has a log named
	// for its story that no other story's check can overwrite (mw-gq6.380). Nil
	// keeps none.
	Logs CheckLogs
	// KeepFirstRuns keeps what a whole check's gate printed on a first run that
	// was run again, as a file of the story's run in Records (mw-gq6.2335,
	// mw-gq6.2352). The command line sets it; a Check without it writes no such
	// file.
	KeepFirstRuns bool

	// Vault is the directory of the vault the story's beads are in: the -C of the
	// bd command a check's wait-limit line gives for the gate's formula step
	// (mw-gq6.1557). Empty names it <vault>.
	Vault string

	// Parts is how the rig's gate is named as parts on this host, and Records
	// where what each part said is kept (mw-gq6.567). When the rig's gate has
	// parts, Part N alone runs part N and nothing else of the check, and Part 0
	// runs none of the gate: it reads the parts' records at the branch's tip. Nil
	// Parts, or nil Records, is a rig whose tests run whole, as before.
	Parts   GateParts
	Records CheckRecords
	Part    int
	// Whole is --whole: every part of the rig's gate, for a story that would be gated
	// by one part alone, its data scope or the tests its change reaches (mw-svhwiaj.3).
	Whole bool

	// PartStarter, when it is set, runs a --part that takes no merge slot, or one
	// that takes it and usually takes a whole call or more (mw-gq6.1289), as a
	// process of its own that outlives the call (mw-gq6.1029): the call waits for it
	// for what is left of the Builder's foreground call, and a part still running
	// then is waited for again by the same command. PartWorker is that process: the
	// part run and kept, with no wait for a calm host; it waits for the merge slot
	// itself when it takes one. PartPoll is how
	// often a call looks at the process; CheckPartPoll when zero.
	PartStarter PartStarter
	PartWorker  bool
	PartPoll    time.Duration
	// PartHungAfter is how long a detached part may write nothing before it is
	// killed as hung when mw has no usual time for it; CheckPartHungCeiling when zero
	// (mw-82lb97i.12).
	PartHungAfter time.Duration

	// SpecsStarter, when it is set, runs the changed specs of a whole check that is
	// kept to a Builder's call (CallBudget) as a process of its own that outlives the
	// call (mw-gq6.988): the call waits for it for what is left of the call, and
	// specs still running then are read by the same command run again. SpecsWorker
	// is that process: the specs run and kept, with the slot and gate lock taken as
	// the check would take them. SpecsPoll is how often a call looks at the process;
	// CheckSpecsPoll when zero.
	SpecsStarter SpecsStarter
	SpecsWorker  bool
	SpecsPoll    time.Duration

	// GateStarter, when it is set, runs a whole check kept to a Builder's call
	// (CallBudget) whose rig's gate usually takes at least the whole call
	// (GateExpected) as a process of its own that outlives the call
	// (mw-gq6.1273): the call waits for it for what is left of the call, and a
	// check still running then is read by the same command run again. GateWorker is
	// that process: the whole check, not kept to a call, which keeps its verdict
	// for the call to read and writes no check-<attempt>.log of its own. The call
	// looks at the process every SpecsPoll.
	GateStarter GateStarter
	GateWorker  bool

	// GaveWay is how long this host gave way between two times, read from its
	// give-way record: the span a whole check's one deadline for its waits, and each
	// wait it bounds, does not count, for the host's give-way stopped the check and
	// it waited for nobody then (mw-gq6.1458). A check kept to a Builder's call
	// (CallBudget) counts it all the same: the harness's own clock, which cuts the
	// call off, went on through the give-way. A worker a call started (PartWorker,
	// SpecsWorker, GateWorker) outlives the call and is not kept to it, budget or
	// none (keptToCall, mw-gq6.1479). Nil counts every span.
	GaveWay GiveWaySpans

	// Modes is the harness's record of the permission mode the story's session
	// ran in (mw-gq6.545); Next's own. Nil reads none.
	Modes TranscriptModes

	// Out is where the report is printed. A nil Out prints nothing.
	Out io.Writer
}

// firstRuns is where the check's gate keeps its first runs, nil for nowhere.
func (k Check) firstRuns() CheckRecords {
	if !k.KeepFirstRuns {
		return nil
	}
	return k.Records
}

// CheckLogs is the part of the vault that keeps a check's log: one file of a
// story's run, and where it belongs.
type CheckLogs interface {
	PutRunFile(ctx context.Context, storyID, name, contents string) (string, error)
	ReadRunFile(ctx context.Context, storyID, name string) (string, error)
	RunFile(storyID, name string) string
}

// CheckLogFileName is the name of the log a check of a story's attempt is kept
// under, in the story's run directory.
func CheckLogFileName(attempt int) string {
	if attempt < 1 {
		attempt = 1
	}
	return fmt.Sprintf("check-%d.log", attempt)
}

// CheckFailedLogFileName is the name of the file that keeps the which-th log of a
// whole check of a story's attempt that failed: check-<attempt>.failed.log for the
// first, .failed-2.log for the second, and so on, each its own file, never written
// over. The check's own log, check-<attempt>.log, is the last run's, which a run
// again of the same attempt writes over (mw-gq6.1993).
func CheckFailedLogFileName(attempt, which int) string {
	if attempt < 1 {
		attempt = 1
	}
	if which <= 1 {
		return fmt.Sprintf("check-%d.failed.log", attempt)
	}
	return fmt.Sprintf("check-%d.failed-%d.log", attempt, which)
}

// wholeFailuresKept is the most failed logs of one attempt's whole checks and
// runs that are kept apart; a log past it is kept over the last.
const wholeFailuresKept = 50

// keepFailedLog keeps the log of a whole check that failed in the next free
// CheckFailedLogFileName of its attempt, so that a run again of the check, which
// writes check-<attempt>.log over, does not lose the first failure and the tests
// it failed. A write that fails is noted, not a reason to say less.
func (k Check) keepFailedLog(ctx context.Context, storyID string, attempt int, text string, shown io.Writer) {
	ctx = context.WithoutCancel(ctx)
	name := nextFailedLogName(ctx, k.Logs, storyID, attempt)
	if _, err := k.Logs.PutRunFile(ctx, storyID, name, text); err != nil && shown != nil {
		fmt.Fprintf(shown, "  note    the failed log of this check could not be kept in the run of %s: %v\n", storyID, err)
	}
}

// nextFailedLogName is the next CheckFailedLogFileName of a story's attempt that
// its run does not hold yet.
func nextFailedLogName(ctx context.Context, run interface {
	ReadRunFile(ctx context.Context, storyID, name string) (string, error)
}, storyID string, attempt int) string {
	which := 1
	for which < wholeFailuresKept {
		if _, err := run.ReadRunFile(ctx, storyID, CheckFailedLogFileName(attempt, which)); err != nil {
			break
		}
		which++
	}
	return CheckFailedLogFileName(attempt, which)
}

// CheckStarter starts mw check on a story as a process of its own that outlives
// the one that asked, with everything it prints appended to the file at logPath.
// It returns once the check has started, not when it is done.
type CheckStarter interface {
	Start(ctx context.Context, storyID, logPath string) error
}

// CheckBackground is `mw check --background`: it starts the check of a story
// detached, names the log it writes to for the story and its attempt, and returns
// at once with that log's path, so that a session whose tool call is cut off
// after ten minutes can still read the verdict, and no two stories share a log.
type CheckBackground struct {
	Tracker WorkTracker
	Logs    CheckLogs
	Starter CheckStarter
	Out     io.Writer
}

// Run starts the check of one story and returns the path of its log.
func (b CheckBackground) Run(ctx context.Context, storyID string) (string, error) {
	switch {
	case b.Tracker == nil || b.Logs == nil || b.Starter == nil:
		return "", fmt.Errorf("checking a story in the background: it needs a work tracker, a place for the log and a way to start the check")
	case strings.TrimSpace(storyID) == "":
		return "", fmt.Errorf("checking a story in the background: which story?")
	}
	detail, err := b.Tracker.ShowStory(ctx, storyID)
	if err != nil {
		return "", fmt.Errorf("checking %s: %w", storyID, err)
	}
	name := CheckLogFileName(detail.Attempts)
	if _, err := b.Logs.PutRunFile(ctx, storyID, name, "check of "+storyID+" started in the background: its verdict is the last lines of this log\n"); err != nil {
		return "", fmt.Errorf("checking %s: the log could not be made: %w", storyID, err)
	}
	logPath := b.Logs.RunFile(storyID, name)
	if err := b.Starter.Start(ctx, storyID, logPath); err != nil {
		return "", fmt.Errorf("checking %s: %w", storyID, err)
	}
	if b.Out != nil {
		fmt.Fprintf(b.Out, "check of %s started in the background; its log is %s\n", storyID, logPath)
	}
	return logPath, nil
}

// CheckReport is what one check found.
type CheckReport struct {
	StoryID string
	Title   string
	// Attempt is which attempt of the story was checked, 0 when the story could
	// not be read.
	Attempt int
	Host    string
	Branch  string
	Target  string
	// DelegatedTo is the host that worked the story, where mw check was run in
	// place of here, and Delegated what it printed (checkthere.go, mw-gq6.1623).
	DelegatedTo, Delegated string
	// Commits is how many commits the branch holds that the target branch does
	// not.
	Commits int
	// Refusals is every reason mw next would not land the branch, in the order
	// mw next asks. Empty means every check passed.
	Refusals []Refusal
	// Notes are the things that went sideways without changing the outcome.
	Notes []string
	// Waiting is the one line a foreground check ends with when a wait ran out
	// and its place in the queue was kept (mw-gq6.939).
	Waiting string
	// FailedOnce says the rig's tests ran and failed in a check that ends
	// waiting for their run again, so that its log is kept as a failed one's.
	FailedOnce bool
	// Tip is the commit the checks were run at: the branch's tip, read before
	// and after them, with a clean worktree before. Empty when the worktree held
	// uncommitted work, the tip moved while the checks ran, or it could not be
	// read: then nothing says which commit passed. A batch landing trusts a
	// passed check at Tip in place of running the rig's tests again (plans/0117).
	Tip string
}

// Passed reports whether every check passed.
func (r CheckReport) Passed() bool { return len(r.Refusals) == 0 && r.Waiting == "" }

// Run checks one story's branch and reports what it found. The error it
// returns is what makes mw check exit non-zero: any check that failed, and
// anything that stopped the checking at all.
func (k Check) Run(ctx context.Context, storyID string) (CheckReport, error) {
	// The call began before anything else the check does; every wait is read from
	// here (mw-gq6.1251).
	k.began = k.CallBegan
	if k.began.IsZero() {
		k.began = k.callNow()
	}
	// Everything printed is also kept, to be written to the story's log when the
	// check is done, and, once the attempt is known, as it is printed: a check cut
	// off by the tool's own timeout leaves what it did (mw-gq6.1251).
	kept := &keptLog{}
	shown := k.Out
	if k.Logs != nil {
		k.Out = teeTo(shown, kept)
		if k.Part == 0 && !k.SpecsWorker && !k.GateWorker {
			logs, story := k.Logs, storyID
			kept.put = func(attempt int, text string) error {
				_, err := logs.PutRunFile(ctx, story, CheckLogFileName(attempt), text)
				return err
			}
		}
	}
	k.kept = kept
	report, err := k.check(ctx, storyID)
	// A check that could not be made has nothing to report, and the error says
	// why; only a branch that was actually read has a verdict to print.
	// A report with no refusal and no wait reads as a pass, so one the checking
	// stopped on (a process of its own that kept no verdict, mw-oycjczl) is not
	// printed: it would say 'mw next would land it' of what was never checked.
	if k.Out != nil && report.Branch != "" && (err == nil || !report.Passed()) {
		fmt.Fprint(k.Out, report.String())
	} else if err != nil {
		// Nothing was printed, so the log would end with no verdict at all.
		kept.addQuietly(fmt.Sprintf("mw check: %v\n", err))
	}
	// A part has its own record; the log is the whole check's verdict, which the
	// call that started a gate worker writes, not the worker.
	if k.Logs != nil && report.Attempt > 0 && k.Part == 0 && !k.SpecsWorker && !k.GateWorker {
		name := CheckLogFileName(report.Attempt)
		if _, werr := k.Logs.PutRunFile(ctx, storyID, name, kept.String()); werr != nil && shown != nil {
			fmt.Fprintf(shown, "  note    the log of this check could not be kept in the run of %s: %v\n", storyID, werr)
		}
		if len(report.Refusals) > 0 || report.FailedOnce {
			k.keepFailedLog(ctx, storyID, report.Attempt, kept.String(), shown)
		}
	}
	return report, err
}

// keptLog is what a check printed, kept to be written to the story's log. Once
// begin has said which attempt it is, every write is also put in the log at once,
// so that a check the tool kills still leaves what it said (mw-gq6.1251). Writes
// come from the check and from the goroutines that say it is still waiting.
type keptLog struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	attempt int
	// put writes the whole text kept so far to the attempt's log; nil writes none
	// as the check goes.
	put func(attempt int, text string) error
}

// Write implements io.Writer.
func (l *keptLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(p)
	l.flush()
	return len(p), nil
}

// addQuietly keeps text without writing it to the log: the check's end writes it.
func (l *keptLog) addQuietly(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.WriteString(text)
}

// begin names the attempt the check is of and writes the log, so that what was
// printed before it is not lost and what follows is written as it is printed.
func (l *keptLog) begin(attempt int) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempt = attempt
	l.flush()
}

func (l *keptLog) flush() {
	if l.put != nil && l.attempt > 0 {
		_ = l.put(l.attempt, l.buf.String())
	}
}

func (l *keptLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// teeTo writes to both, or to one when the other is nil.
func teeTo(out io.Writer, kept io.Writer) io.Writer {
	if out == nil {
		return kept
	}
	return io.MultiWriter(out, kept)
}

func (k Check) check(ctx context.Context, storyID string) (CheckReport, error) {
	report := CheckReport{StoryID: storyID, Host: k.Host}
	switch {
	case k.Tracker == nil || k.Landing == nil || k.Checks == nil:
		return report, fmt.Errorf("checking a story: it needs a work tracker, a landing and the rig's checks")
	case strings.TrimSpace(storyID) == "":
		return report, fmt.Errorf("checking a story: which story?")
	}

	detail, err := k.Tracker.ShowStory(ctx, storyID)
	if err != nil {
		return report, fmt.Errorf("checking %s: %w", storyID, err)
	}
	report.Title = detail.Story.Title
	// A story another host worked is checked there, before any log is begun here.
	if host := k.thereHost(ctx, storyID, detail); host != "" {
		return k.checkThere(ctx, report, host)
	}
	report.Attempt = max(detail.Attempts, 1)
	// Said to the Builder too, so that the log holds what the check printed.
	if k.Out != nil {
		fmt.Fprintf(k.Out, "check of %s (attempt %d) began on %s at %s; its log is written as the check goes\n",
			storyID, report.Attempt, k.Host, k.began.UTC().Format("15:04:05Z"))
	}
	k.kept.begin(report.Attempt)
	k.forgetLimit(ctx, storyID, report.Attempt)
	if detail.Closed() {
		return report, fmt.Errorf("checking %s: it is closed already, so there is nothing left to land", storyID)
	}
	path, err := detail.Path()
	if err != nil {
		return report, fmt.Errorf("checking %s: %w", storyID, err)
	}
	if why := OffHostWhy("check", storyID, detail.Assignee, k.Host); why != "" {
		return report, fmt.Errorf("checking %s: %s", storyID, why)
	}
	rigDir, checkedOut := k.Rigs[path.Rig]
	if !checkedOut {
		return report, fmt.Errorf("checking %s: the rig %s is not checked out on %s: add it under [rigs] in the config file",
			storyID, path.Rig, k.Host)
	}
	if why := branchNotHereWhy(ctx, k.Landing, "check", storyID, rigDir, k.Host, ClaimHost(detail.Assignee), path); why != "" {
		return report, fmt.Errorf("checking %s: %s", storyID, why)
	}

	c := &closeOut{
		id:       storyID,
		detail:   detail,
		path:     path,
		rigDir:   rigDir,
		worktree: WorktreeDir(rigDir, storyID),
		branch:   StoryBranch(storyID),
		target:   path.Branch,
	}
	// Every test-runner ticket the check takes names the story (mw-gq6.1491).
	ctx = WithTestRunFor(ctx, storyID)
	c.whole = k.Whole
	// A story that changes only the rig's data files is gated by the data's own
	// check, in one part, in place of the rig's gate (datascope.go), and one of a rig
	// the host gates so, or a step of an epic branch, by the tests its change reaches
	// (reachedgate.go); the check says so at once, and its log keeps the line. An
	// epic's landing story is gated by neither, and the check says why instead
	// (epiclanding.go).
	if epicLanding(c) && k.Out != nil && !k.SpecsWorker {
		fmt.Fprintf(k.Out, "%s\n", epicLandingSaid(c))
	}
	if k.Records != nil && k.Part == 0 && !k.SpecsWorker {
		if data := k.dataGate(ctx, c); data != nil && k.Out != nil {
			fmt.Fprintf(k.Out, "%s\n", data.line())
		} else if c.reachedNot != "" && !k.Whole && k.Out != nil {
			fmt.Fprintf(k.Out, "  note    %s\n", c.reachedNot)
		}
	}
	// A part prints its own report: none of the whole check's verdict.
	if k.Part != 0 {
		// A part of an epic's landing story that lacks a step is hours thrown away:
		// every part runs again after the merge. The worker was asked by its call.
		if epicLanding(c) && !k.PartWorker {
			if refusal, refused := (Next{Landing: k.Landing, Remote: k.Remote}).lacksOfTheEpic(ctx, c, &NextReport{}); refused {
				return report, fmt.Errorf("checking %s: %s", storyID, refusal.Why)
			}
		}
		return k.checkPart(ctx, report, c)
	}
	// The process a call started for the changed specs runs them and nothing else.
	if k.SpecsWorker {
		return k.checkSpecsWorker(ctx, report, c)
	}
	report.Branch, report.Target = c.branch, c.target
	k.waiting = &waitingLine{}
	callBegan := k.began

	// The rig's tests are run holding the rig's merge slot, shared with the
	// other checks of the rig and apart from a landing's. Every wait of the check
	// is one deadline from here (mw-gq6.915): the slot, the gate lock and a calm
	// host before the tests, and after them the slot and gate lock of the changed
	// specs and the wait for a calm host before a run again (mw-gq6.918); a check
	// with HandBackAtOnce begins the deadline afresh when the tests pass
	// (mw-gq6.2382).
	// It is read by the check's clock (CallNow), so that a test that moves the clock
	// by hand is not at the mercy of the real time the host takes (mw-gq6.991).
	// It starts with the call, not here: the story was read, and each tracker call
	// of a loaded host waited for it to be quiet (mw-gq6.1251).
	began := k.began
	// What the host gave way since is not spent (mw-gq6.1458).
	left := func() time.Duration {
		return max((k.partSlotWait() - k.spentSince(ctx, began)).Round(time.Millisecond), 0)
	}
	// The commit the checks are run at, when the worktree holds nothing else.
	tip := k.cleanTip(ctx, c)
	// Each run takes a test-runner slot of the host first (runSlotChecks); the fit
	// of the gate to the call is filled in below.
	slotted := &runSlotChecks{k: k, c: c, attempt: report.Attempt, inner: k.Checks}
	tests := &lastChecks{inner: slotted}
	// A check given a long wait, which no call cuts off, gives what follows the
	// rig's tests, the changed specs above all, a wait of its own from when they
	// pass, as long again: the waits before them and their run may have spent it
	// all, and a lock the specs need would then not be waited for (mw-gq6.2382).
	if k.HandBackAtOnce {
		tests.passed = func() { began = k.callNow() }
	}
	checks := Checks(tests)
	load := k.Load
	loadBound, handBack := k.LoadBound, func(ctx context.Context, reading LoadReading, since time.Time, waited time.Duration, again bool) error {
		return k.calmRefusal(ctx, c, report.Attempt, reading, since, waited, again)
	}
	split := k.splitGate(c)
	var kept, keptNote string
	var keptByProcess bool
	if split {
		// A split gate runs nothing here: the parts were run, each in a call of
		// its own, and this reads what they said at the tip. It takes no slot and
		// waits for no calm host, so it finishes at once.
		checks = recordedGate{records: k.Records, storyID: storyID, attempt: report.Attempt, parts: k.partsFor(c), tip: tip, gate: c.dataState}
		load, handBack = nil, nil
	} else {
		// A whole check waits for a calm host no longer than for the slot, and is
		// handed back in one line when it is still busy (mw-gq6.819).
		loadBound = k.partSlotWait()
		kept, keptByProcess = k.keptTests(ctx, storyID, report.Attempt, tip)
	}
	var fit *callFit
	if !split && kept == "" {
		var noFigure bool
		fit, noFigure = k.callFitOf(ctx, path.Rig, began)
		if k.detachesGate() {
			// A gate no call can fit is run by a process of its own (mw-gq6.1273),
			// and so is one whose length here is not known (mw-gq6.1290).
			detached, done, err := k.detachedGate(ctx, report, c, tip, fit, noFigure)
			if done || err != nil {
				return wholeCheckVerdict(detached, err)
			}
			// The process passed the tests at this commit: they are not run again.
			kept, keptByProcess = k.keptTests(ctx, storyID, report.Attempt, tip)
		} else if k.keptToCall() && fit.outrunsACall() {
			// It cannot start a process, and the call would surely cut the gate off
			// with the gate lock held: nothing is started (mw-gq6.1354). A worker
			// process is kept to no call, and runs its gate.
			return report, errors.New(k.cannotDetachGateLine(c, fit))
		} else if noFigure && k.Out != nil {
			// It cannot start a process: the gate is run in the call as it was, and
			// the call says before it starts that it may be cut off (mw-gq6.1290).
			fmt.Fprintf(k.Out, "  note    %s\n", k.noFigureLine(c.id))
		}
	}
	slotted.fit = fit
	var gateLock GateLock
	var afterCalm func(held Holding) error
	switch {
	case kept != "":
		// The tests passed at this very commit, in the check's process or in an
		// earlier call of this check that was handed back on the changed specs' slot
		// or gate lock: they are not run again, and so need no slot, gate lock or calm
		// host (mw-gq6.918).
		checks = keptChecks{command: kept}
		load, handBack = nil, nil
		passedIn := "an earlier call of this check, which the changed specs' slot or gate lock handed back,"
		if keptByProcess {
			passedIn = "the check run as a process of its own,"
		}
		keptNote = fmt.Sprintf("the rig's tests passed at %s in %s and were not run again", shortCommit(tip), passedIn)
	case !split && k.Slot != nil && k.GateLock != nil:
		// Slot, then gate lock; the lock is given back for a wait for a calm host
		// and taken again after it, as a close-out's is (gatecalm.go, mw-gq6.1420).
		held := checkGateLock{k: k, c: c, attempt: report.Attempt, left: left, fit: fit}
		gateLock, afterCalm = held, held.afterCalm
	case !split && k.Slot != nil:
		checks = slottedChecks{
			checks: tests,
			take: func(ctx context.Context) (Holding, error) {
				return k.takeSlotFor(ctx, c, wholeTry(c, "the rig's tests", CheckWholeHeldFileName(report.Attempt)), left())
			},
		}
	}

	var specs SpecChecks
	var specsRan *lastSpecs
	if k.SpecChecks != nil {
		specs = k.SpecChecks
		if k.GateWorker {
			specsRan = &lastSpecs{inner: specs}
			specs = specsRan
		}
		if k.detachesSpecs() {
			// The specs may outrun the call: a process of its own runs them, taking
			// the slot and gate lock itself, and the call reads what it kept
			// (mw-gq6.988).
			specs = detachedSpecs{k: k, c: c, attempt: report.Attempt, tip: tip, began: callBegan, handedBack: func() {
				if !split {
					k.keepTests(ctx, c, report.Attempt, tip, tests.last())
				}
			}}
		} else if k.Slot != nil {
			specs = slottedSpecs{
				specs: specs,
				take: func(ctx context.Context) (Holding, error) {
					try := wholeTry(c, "the rig's changed specs", CheckSpecsHeldFileName(report.Attempt))
					var holding Holding
					var err error
					if k.GateLock == nil {
						holding, err = k.takeSlotFor(ctx, c, try, left())
					} else {
						var turn GateTurn
						turn, err = k.takeForTests(ctx, c, try, left(), nil, nil)
						holding = turn.Holding
					}
					if err != nil && !split {
						k.keepTests(ctx, c, report.Attempt, tip, tests.last())
					}
					return holding, err
				},
			}
		}
	}

	// In a call, a run of failing tests alone takes its test-runner slot and its
	// bound out of what is left of it, as a part's does (mw-gq6.2363).
	named, inCall := k.NamedChecks, (*aloneCall)(nil)
	if named != nil && k.keptToCall() {
		inCall = &aloneCall{left: func() time.Duration { return k.leftOfCall(ctx, fit) }}
		named = partNamed{k: k, c: c, label: "the run of the failing tests alone", left: inCall.left, held: &inCall.notMade}
	}

	// The checks are mw next's own, run by the part of it that reads and never
	// writes, so that what a session is told here and what it is told at
	// close-out cannot come apart.
	var read NextReport
	report.Refusals = Next{
		Tracker:       k.Tracker,
		BdLocks:       k.BdLocks,
		Landing:       k.Landing,
		Checks:        checks,
		GateLock:      gateLock,
		AfterCalm:     afterCalm,
		SpecChecks:    specs,
		NamedChecks:   named,
		inCall:        inCall,
		GateParts:     k.Parts,
		GateRecords:   k.Records,
		FirstRuns:     k.firstRuns(),
		Changes:       k.Changes,
		AddedLines:    k.AddedLines,
		Rules:         k.Rules,
		Remote:        k.Remote,
		Load:          load,
		Modes:         k.Modes,
		LoadPoll:      k.LoadPoll,
		LoadBound:     loadBound,
		CalmHandBack:  handBack,
		LoadBoundLeft: left,
		LoadWait:      k.LoadWait,
		Host:          k.Host,
		Now:           k.CallNow,
		Out:           k.Out,
		listing:       &listingWait{check: k},
	}.refusals(ctx, c, &read, true)
	report.Commits, report.Notes = read.Commits, read.Notes
	// A wait that ran out with the check's place kept is no refusal: nothing was
	// run, and the line says to run the check again (mw-gq6.939).
	if line := k.waiting.get(); line != "" {
		report.Waiting = line
		kept := report.Refusals[:0]
		for _, refusal := range report.Refusals {
			switch {
			case strings.HasPrefix(refusal.Said, firstRunHeading):
				// The tests ran and failed, and only the run again waits: the
				// wait stands, and what the failed run said is kept (mw-gq6.2285).
				report.Notes = append(report.Notes, refusal.Why+"\n            "+strings.ReplaceAll(refusal.Said, "\n", "\n            "))
				report.FailedOnce = true
			case !strings.Contains(refusal.Why, line):
				kept = append(kept, refusal)
			}
		}
		report.Refusals = kept
	}
	if inCall != nil && inCall.notMade != "" {
		// Whose the failure is was not told: it is said, and not counted.
		kept := report.Refusals[:0]
		for _, refusal := range report.Refusals {
			if refusal.Reason != ReasonTestsFail && refusal.Reason != ReasonMergedTestsFail {
				kept = append(kept, refusal)
				continue
			}
			report.Notes = append(report.Notes, refusal.Why+"\n            "+strings.ReplaceAll(refusal.Said, "\n", "\n            "))
			report.FailedOnce, report.Waiting = true, aloneNotMade(c, inCall.notMade)
		}
		report.Refusals = kept
	}
	if keptNote != "" {
		report.Notes = append(report.Notes, keptNote)
	}
	if split && report.Passed() {
		if c.data != nil {
			report.Notes = append(report.Notes, c.data.passedSaid())
		} else {
			report.Notes = append(report.Notes, fmt.Sprintf("the gate ran as %d parts and every part passed at the tip", len(k.partsOf(path.Rig))))
		}
	}
	if tip != "" {
		if after, err := k.Landing.RefHead(ctx, c.rigDir, c.branch); err == nil && after == tip {
			report.Tip = tip
		}
	}

	if k.GateWorker {
		if err := k.keepGateVerdict(ctx, c, report, tests.last(), specsRan); err != nil {
			return report, err
		}
	}
	return wholeCheckVerdict(report, nil)
}

// wholeCheckVerdict is the error a whole check ends with: err when the checking itself
// stopped, none when nothing was run and the one line says to run it again, and
// the count of the checks that failed when any did.
func wholeCheckVerdict(report CheckReport, err error) (CheckReport, error) {
	switch {
	case err != nil:
		return report, err
	case report.Waiting != "" && len(report.Refusals) == 0:
		return report, nil
	case !report.Passed():
		return report, fmt.Errorf("checking %s: %d check(s) failed, so mw next would not land it", report.StoryID, len(report.Refusals))
	}
	return report, nil
}

// cleanTip is the commit at the story's branch's tip when its worktree holds
// no uncommitted work, so that what the checks run on is that commit and
// nothing else; empty when it holds some, or either cannot be read.
func (k Check) cleanTip(ctx context.Context, c *closeOut) string {
	return cleanTipOf(ctx, k.Landing, c)
}

func cleanTipOf(ctx context.Context, landing Landing, c *closeOut) string {
	if left, err := landing.Uncommitted(ctx, c.worktree); err != nil || len(left) > 0 {
		return ""
	}
	tip, err := landing.RefHead(ctx, c.rigDir, c.branch)
	if err != nil {
		return ""
	}
	return tip
}

// The first words of the lines that end the report of a check that passed at
// a known commit: the tip line naming the commit, then the passed verdict and
// the line under it, which stay the last two lines of the log.
const (
	checkedTipWord = "tip"
	passedWord     = "passed"
)

// CheckedTip is the commit a check passed at, read from the log it kept: the
// tip line of a report whose last two lines are the passed verdict, and empty
// for any other log — one that failed, one whose tip was not known, one cut
// off before its verdict or with anything printed after it. It is how mw next
// tells that mw check passed on the very commit it is closing out (plans/0117,
// Land Rush 2).
func CheckedTip(log string) string {
	lines := strings.Split(strings.TrimRight(log, "\n"), "\n")
	if len(lines) < 3 {
		return ""
	}
	tip, verdict := strings.Fields(lines[len(lines)-3]), strings.Fields(lines[len(lines)-2])
	if len(tip) != 2 || tip[0] != checkedTipWord || len(verdict) == 0 || verdict[0] != passedWord {
		return ""
	}
	return tip[1]
}

// slottedChecks runs the rig's tests while holding the rig's merge slot, shared
// with the other worktree checks of the rig. take waits for the slot no longer
// than a Builder's foreground call allows (mw-gq6.817).
type slottedChecks struct {
	checks Checks
	take   func(ctx context.Context) (Holding, error)
}

func (s slottedChecks) Run(ctx context.Context, rig, dir string) (Checked, error) {
	holding, err := s.take(ctx)
	if err != nil {
		return Checked{}, err
	}
	defer holding.Release(ctx)
	return s.checks.Run(ctx, rig, dir)
}

// String is the check as a person reads it.
func (r CheckReport) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "check on %s: %s\n", r.Host, r.StoryID)
	for _, refusal := range r.Refusals {
		fmt.Fprintf(&b, "  REFUSED %s\n", refusal.Why)
		if refusal.Said != "" {
			for _, line := range strings.Split(refusal.Said, "\n") {
				fmt.Fprintf(&b, "            %s\n", line)
			}
		}
	}
	for _, note := range r.Notes {
		fmt.Fprintf(&b, "  note    %s\n", note)
	}
	if r.Waiting != "" {
		fmt.Fprintf(&b, "  wait    %s\n", r.Waiting)
	}
	switch {
	case r.Waiting != "" && len(r.Refusals) == 0:
		// Nothing was run: the line above is all there is to say.
	case len(r.Refusals) == 0 && r.Branch == "" && r.Commits == 0 && r.Tip == "":
		// No refusal and no wait reads as a pass, but nothing was read of any
		// branch: a report nothing filled in has no verdict to print, and 'mw next
		// would land it' of a branch never checked is false (mw-n3tli6o).
		fmt.Fprintf(&b, "  nothing was checked: no branch was read, so there is no verdict\n")
	case r.Passed():
		// Just before the verdict, which stays the last two lines; CheckedTip
		// reads all three.
		if r.Tip != "" {
			fmt.Fprintf(&b, "  %s     %s\n", checkedTipWord, r.Tip)
		}
		fmt.Fprintf(&b, "  %s  %d commit(s) on %s, none signed, every formula step closed, the rig's tests pass: mw next would land it\n",
			passedWord, r.Commits, r.Branch)
		fmt.Fprintf(&b, "          (mw next also needs the session to finish, and %s to merge into %s without conflicts)\n", r.Branch, r.Target)
	default:
		fmt.Fprintf(&b, "  failed  %d check(s): mw next would not land %s as it stands\n", len(r.Refusals), r.Branch)
	}
	return b.String()
}
