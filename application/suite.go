package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The whole-suite run (mw suite): the rig's [tests] command and then its
// [changed_specs] command with every spec, on a fresh worktree of the rig's
// origin, after the host is calm.
const (
	// SpecsPlaceholder is where a rig's changed-specs command takes the spec
	// files a story changed (mw-gq6.366); a whole-suite run puts nothing there.
	SpecsPlaceholder = "{specs}"

	// SuiteDir is where the results are kept in the vault, one directory a rig.
	SuiteDir = "runs/suite"

	// SuiteTreePrefix names the throwaway worktree a suite is run in, after the rig.
	SuiteTreePrefix = "suite-"

	// RecheckTreePrefix names the one a suite bug's spec is re-run in before the
	// bug is dispatched: not the suite's own, which a nightly run may be using.
	RecheckTreePrefix = "recheck-"

	// SuiteCalmBound is how long a suite waits for a busy host to calm, when no
	// flag says otherwise.
	SuiteCalmBound = 2 * time.Hour
)

// SuiteTrees is the port a suite's throwaway worktree is made and taken away
// through: a detached worktree of the rig at a commit, never the rig's own
// checkout, which after_landing uses.
type SuiteTrees interface {
	// AddDetached makes a worktree of the rig at dir, detached at commit.
	AddDetached(ctx context.Context, rigDir, dir, commit string) error
	// Exists and Remove are Worktrees' own.
	Exists(ctx context.Context, rigDir, dir, branch string) (bool, error)
	Remove(ctx context.Context, rigDir, dir, branch string) error
}

// SuiteRunner is the port a suite's command lines are run through, in a
// directory, by the shell. A command that ran and failed is a Checked that did
// not pass; an error is a command that could not be run at all.
type SuiteRunner interface {
	RunLine(ctx context.Context, rig, dir, command string) (Checked, error)
}

// RunSlots is what a SuiteRunner may also say of the host's test-runner slots
// (builder_test_runs), so that a suite that holds the gate lock never waits for
// one with it (mw-gq6.2138).
type RunSlots interface {
	// TryRunSlot takes a slot for a run of rig's tests when one is free now,
	// without waiting; free is false, and nothing is held, when none is. held is
	// the context the run is made with, which takes no second slot, and release
	// gives the slot back.
	TryRunSlot(ctx context.Context, rig string) (held context.Context, release func(), free bool, err error)
	// AwaitRunSlot waits its turn until a slot can be had for rig and holds none
	// when it returns. said is told whom it waits for, once and then once a
	// minute.
	AwaitRunSlot(ctx context.Context, rig string, said func(line string)) error
}

// RunSlotHolder is what a SuiteRunner may also say of the host's test-runner
// slots to a caller that bounds its own wait for one (mw-gq6.2245).
type RunSlotHolder interface {
	RunSlots
	// HoldRunSlot waits its turn for a slot until wait ends, and keeps it. held is
	// ctx for a run made with the slot, which takes no second one and is not ended
	// when wait is, and release gives the slot back. said is told whom it waits
	// for. A wait that ended with no slot is wait's own error.
	HoldRunSlot(ctx, wait context.Context, rig string, said func(line string)) (held context.Context, release func(), err error)
}

// SuiteParts is how a rig's gate is named as parts on the host (GateParts is it
// and the runner).
type SuiteParts interface {
	Parts(rig string) []GatePart
}

// SuiteRecords is the port a suite's result files are written to the vault
// through. It reports the path of the file from the vault's root, as
// VaultFiles.Commit wants it.
type SuiteRecords interface {
	PutSuiteFile(ctx context.Context, rig, name, contents string) (string, error)
}

// Suite runs one rig's whole test suite on its origin's main.
type Suite struct {
	Trees   SuiteTrees
	Heads   RigHeads
	Runner  SuiteRunner
	Records SuiteRecords
	Files   VaultFiles
	Load    HostLoad

	// GateLock, when it is set, is the host's gate lock, the one a close-out's
	// gate and a whole mw check take: the suite takes it for each command line it
	// runs, after the wait for a calm host and not during it, and gives it back
	// between them, so it never runs beside a gate (mw-gq6.914) and a gate waits
	// behind one command line of it, not the whole suite (mw-gq6.917). nil takes
	// none. Only Run takes it: Recheck is run by callers that hold it already
	// (rerunUnderGate), which lend it to RecheckBetween for the wait for a calm
	// host. It gives way to the close-outs queued for it: it takes the lock for a
	// line only when none is (a lock that can say who is queued, gateLockQueue), and
	// never takes it from one that holds it for a line (mw-gq6.1510). With a Runner
	// that has RunSlots it never waits for a test-runner slot with the lock held
	// either (mw-gq6.2138).
	GateLock GateLock
	// HandOn, when it is set, is the follower's ask that this run, handed to this
	// host, be handed on (mw-gq6.2153): read every HandOnPoll (zero: the const)
	// while the run waits for a calm host before its first command line
	// (mw-gq6.2171) or for its first turn at the gate lock, it ends the run with
	// ErrRunHandedOn, nothing run and nothing kept.
	HandOn     BatchHandOn
	HandOnPoll time.Duration
	// GateNoticeEvery is how often a suite that waits for the gate lock says
	// again that it is waiting; zero reads CheckGateNoticeEvery.
	GateNoticeEvery time.Duration
	// GateYieldPoll is how often the suite looks again at the close-outs queued for
	// the gate lock, which it waits for before it takes the lock (mw-gq6.1510); zero
	// reads SuiteYieldPoll.
	GateYieldPoll time.Duration
	// Parts, when it is set, says how a rig's gate is named as parts on this host
	// ([test_parts.<rig>]): the suite of a rig of more than one part runs the parts
	// one by one in place of its [tests] line, taking the gate lock for each and
	// giving it back after it, so a gate waits behind one part and not behind the
	// whole suite (mw-gq6.1300). nil, or a rig of one part or none, runs the line.
	Parts SuiteParts

	// LoadPoll, LoadBound and LoadWait are Next's own: how often a busy host is
	// looked at again, how long it is waited for, and how the wait is made. Zero
	// reads GateLoadPoll and SuiteCalmBound.
	LoadPoll  time.Duration
	LoadBound time.Duration
	LoadWait  func(ctx context.Context, d time.Duration) error

	// Now is the clock; nil is time.Now.
	Now func() time.Time

	// Filer, when it is set, files what the run found under the rig's
	// suite_epic and mails the Mayor (mw suite --file); nil does neither.
	Filer *SuiteFiler

	// Shadow, when it is set, makes the run the shadow run of a landed batch
	// (suiteshadow.go); nil is the suite on main's head.
	Shadow *SuiteShadow

	// treeHeld says this value's run holds its tree already (ownTree), so that no
	// second hold of it is asked for, which would be refused.
	treeHeld bool

	// Clock, when it is set, is how the host's wall clock is watched against its
	// monotonic clock all through each command line the run runs, so that the result
	// can say the clock went back while the tests ran (mw-gq6.2050). nil watches
	// nothing.
	Clock HostClock

	Host string
	// Rigs, Tests and ChangedSpecs are the config file's tables, by rig name.
	Rigs         map[string]string
	Tests        map[string]string
	ChangedSpecs map[string]string
	Out          io.Writer
}

// SuiteLoad is the load a suite started at.
type SuiteLoad struct {
	Load  float64 `json:"load"`
	Cores int     `json:"cores"`
}

// SuiteFile is one test file that failed in the whole run: the first failing
// test of it and the first lines of its error, and how it went when it was run
// again alone. Flaky is a file that failed in the whole run and passed alone.
// Void is a file whose run alone said nothing of it: it could not be run, or it
// failed without running the file's test (a port in use, a build that failed),
// which is the tooling's fault and no bug of the file (mw-gq6.625).
// AloneSkipped is the number of tests a run alone that passed said it skipped:
// such a file is neither flaky nor shown to fail twice (mw-gq6.2099).
type SuiteFile struct {
	File  string `json:"file"`
	Phase string `json:"phase"`
	Test  string `json:"first_failing_test,omitempty"`
	Error string `json:"first_error,omitempty"`
	Flaky bool   `json:"flaky"`
	Void  bool   `json:"void,omitempty"`
	Alone string `json:"alone"`

	AloneSkipped int `json:"alone_skipped,omitempty"`
}

// passedWithSkips says, of a file that failed in the whole run, that its run
// alone passed and skipped n tests (mw-gq6.2297).
func passedWithSkips(n int) string {
	return fmt.Sprintf("failed, then passed alone with %d %s skipped", n, plural(n, "test", "tests"))
}

// SuiteLine is one command line a suite ran and the seconds it ran, not
// counting the wait for the gate lock before it (mw-gq6.920): what the rule that
// a close-out waits behind one command line (mw-gq6.917) is read from.
type SuiteLine struct {
	Command string  `json:"command"`
	Seconds float64 `json:"seconds"`
}

// SuiteResult is the summary a suite writes beside its log.
type SuiteResult struct {
	Rig             string      `json:"rig"`
	Host            string      `json:"host"`
	Sha             string      `json:"sha"`
	Branch          string      `json:"branch"`
	Started         string      `json:"started"`
	DurationSeconds float64     `json:"duration_seconds"`
	LoadAtStart     *SuiteLoad  `json:"load_at_start,omitempty"`
	WaitedSeconds   float64     `json:"waited_seconds"`
	GaveUpWaiting   bool        `json:"gave_up_waiting"`
	Note            string      `json:"note,omitempty"`
	Commands        []string    `json:"commands"`
	Passed          bool        `json:"passed"`
	Failing         []SuiteFile `json:"failing_files"`
	Unnamed         []string    `json:"failed_without_a_file,omitempty"`
	// GateWaitedSeconds is the part of the duration spent waiting to take the gate
	// lock again between command lines (mw-gq6.917), not running them.
	GateWaitedSeconds float64 `json:"gate_waited_seconds,omitempty"`
	// Lines are the command lines run, in order, each with its seconds. A result
	// kept before mw-gq6.920 has none, and one with none writes no key.
	Lines []SuiteLine `json:"lines,omitempty"`
	// WholeSeconds are the seconds the whole tests ran, with no wait and no file's
	// run alone; only a shadow run keeps them (mw-svhwiaj.5).
	WholeSeconds float64 `json:"whole_seconds,omitempty"`
	// Notes say what was read of the host's load when a command line failed
	// (mw-gq6.1069): that it ran again after the host was far over its cores, or
	// that it was busy and the failure counted at once.
	Notes []string `json:"notes,omitempty"`
	// SkippedForLoad are the failures read with the host far over its cores that
	// the host did not calm for, so they were not run again and are filed as
	// nothing (mw-gq6.1069). A result with any is not passed.
	SkippedForLoad []SuiteSkipped `json:"skipped_for_load,omitempty"`
	// ClockSteps says the host's wall clock went back while the command lines ran
	// (mw-gq6.2050); a run with none writes no key. A failure is said with it; the
	// only one it excuses is a flaky file's, over SuiteClockStepsAnHour.
	ClockSteps *SuiteClockSteps `json:"clock_steps_back,omitempty"`
	// SetAsideForClock are the files that failed in the whole run and passed alone
	// on a host whose clock was stepping over SuiteClockStepsAnHour: not in
	// Failing, and filed and commented on as nothing (mw-gq6.2296). A result with
	// any is not passed.
	SetAsideForClock []SuiteFile `json:"set_aside_for_clock,omitempty"`
}

// SuiteSkipped is one failure a suite did not stand behind because the host was
// far over its cores while it ran and never calmed: the command line that failed
// and the file of it, when its output names one (a file's re-run is the file's),
// and the load it was read at.
type SuiteSkipped struct {
	Command string  `json:"command"`
	File    string  `json:"file,omitempty"`
	Load    float64 `json:"load"`
	Cores   int     `json:"cores"`
}

// String says what was skipped, as the summary and the mail list it.
func (k SuiteSkipped) String() string {
	what := k.File
	if what == "" {
		what = "`" + k.Command + "`"
	}
	return fmt.Sprintf("skipped for load  %s  failed at load %.1f of %d cores and the host did not calm: not run again, not filed", what, k.Load, k.Cores)
}

// SuiteReport is what a suite did: its result, where the two files are kept
// (from the vault's root), and whether any file failed.
type SuiteReport struct {
	Result     SuiteResult
	LogPath    string
	ResultPath string
	Failed     bool
	// Filed is what --file did with each failing file; nil without --file.
	Filed []SuiteFiled
}

// Fails says whether mw suite exits 1: the run did not pass, unless every one of
// its failures is a file that failed in the whole run and passed alone (flaky)
// and that --file found already named on an open bead (filed, not new), and
// nothing else failed (mw-gq6.1824). That run is said in its Suite mail and
// summary as ever; it is no failure of the unit, which a second 'job failed'
// mail would only repeat. A run with no --file knows of no bead and fails.
func (r SuiteReport) Fails() bool {
	if !r.Failed {
		return false
	}
	result := r.Result
	if len(result.Failing) == 0 || len(result.Unnamed) > 0 || len(result.SkippedForLoad) > 0 {
		return true
	}
	for _, file := range result.Failing {
		if !file.Flaky || file.Void || !r.namedOnOpenBead(file.File) {
			return true
		}
	}
	return false
}

// namedOnOpenBead says whether --file wrote file's failure on a bead that was
// already open (a comment), and not on a bug it filed now or as nothing.
func (r SuiteReport) namedOnOpenBead(file string) bool {
	for _, one := range r.Filed {
		if one.File == file && !one.New && one.Mended == "" && one.ID != "" {
			return true
		}
	}
	return false
}

// String is the short summary a suite prints.
func (r SuiteReport) String() string {
	var b strings.Builder
	switch {
	case r.Result.Passed:
		fmt.Fprintf(&b, "suite   %s at %s: all passed", r.Result.Rig, short(r.Result.Sha))
	case len(r.Result.Failing) == 0 && len(r.Result.SetAsideForClock) > 0:
		fmt.Fprintf(&b, "suite   %s at %s: not passed", r.Result.Rig, short(r.Result.Sha))
	case len(r.Result.Failing) > 0:
		flaky := 0
		for _, file := range r.Result.Failing {
			if file.Flaky {
				flaky++
			}
		}
		fmt.Fprintf(&b, "suite   %s at %s: %d %s failed", r.Result.Rig, short(r.Result.Sha), len(r.Result.Failing), plural(len(r.Result.Failing), "file", "files"))
		if flaky > 0 {
			fmt.Fprintf(&b, " (%d flaky)", flaky)
		}
	default:
		fmt.Fprintf(&b, "suite   %s at %s: failed", r.Result.Rig, short(r.Result.Sha))
	}
	fmt.Fprintf(&b, ", %s\n", time.Duration(r.Result.DurationSeconds*float64(time.Second)).Round(time.Second))
	for _, file := range r.Result.Failing {
		how := "failed twice"
		switch {
		case file.Flaky:
			how = "flaky: passed alone"
		case file.Void:
			how = file.Alone + " (tooling: not filed)"
		case file.AloneSkipped > 0:
			how = passedWithSkips(file.AloneSkipped)
		}
		fmt.Fprintf(&b, "  %s  %s", file.File, how)
		if file.Test != "" {
			fmt.Fprintf(&b, "  %s", file.Test)
		}
		b.WriteString("\n")
	}
	for _, said := range r.Result.Unnamed {
		fmt.Fprintf(&b, "  %s\n", said)
	}
	for _, skipped := range r.Result.SkippedForLoad {
		fmt.Fprintf(&b, "  %s\n", skipped)
	}
	if said := r.Result.SetAsideSaid(); said != "" {
		fmt.Fprintf(&b, "  %s\n", said)
	}
	for _, note := range r.Result.Notes {
		fmt.Fprintf(&b, "  note    %s\n", note)
	}
	for _, one := range r.Filed {
		if one.Mended != "" {
			fmt.Fprintf(&b, "  not filed: %s %s\n", one.File, one.Mended)
			continue
		}
		how := "commented on"
		if one.New {
			how = "filed, held:"
		}
		fmt.Fprintf(&b, "  %s %s for %s\n", how, one.ID, one.File)
	}
	if r.Result.GaveUpWaiting {
		fmt.Fprintf(&b, "  %s\n", r.Result.Note)
	}
	if r.LogPath != "" {
		fmt.Fprintf(&b, "  kept    %s and %s\n", r.LogPath, path.Base(r.ResultPath))
	}
	return b.String()
}

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (s Suite) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

func (s Suite) say(format string, args ...any) {
	if s.Out != nil {
		fmt.Fprintf(s.Out, format, args...)
	}
}

// calmed waits, up to the bound, for the host to stop being busy by the rule
// the close-out's gate uses (LoadReading.Busy), saying what it is waiting to run
// before, and reports the last reading it
// took, how long it waited, and whether the bound ran out with the host still
// busy. A host whose load is not asked for, or cannot be read, is not busy.
func (s Suite) calmed(ctx context.Context, before string) (reading LoadReading, read bool, waited time.Duration, gaveUp bool, err error) {
	poll, bound := s.LoadPoll, s.LoadBound
	if poll <= 0 {
		poll = GateLoadPoll
	}
	if bound <= 0 {
		bound = SuiteCalmBound
	}
	wait := s.LoadWait
	if wait == nil {
		wait = waitFor
	}
	look := func() (LoadReading, bool) {
		if s.Load == nil {
			return LoadReading{}, false
		}
		reading, err := s.Load.Load(ctx)
		return reading, err == nil
	}

	reading, read = look()
	if read && reading.overOnlyByPartWorkers() {
		s.say("  wait    %s\n", reading.notWaitedOut(s.Host, before))
	}
	if read && reading.Busy() {
		s.say("  wait    %s is at %s: waiting up to %s for it to calm before %s\n", s.Host, reading.loadSaid(), bound, before)
	}
	for read && reading.Busy() {
		if waited >= bound {
			return reading, true, waited, true, nil
		}
		if err := wait(ctx, poll); err != nil {
			return reading, true, waited, false, err
		}
		waited += poll
		reading, read = look()
	}
	return reading, read, waited, false, nil
}

// calmedUnlessAsked is calmed for the wait a run makes before its first command
// line, which before names: with a HandOn the wait ends, with ErrRunHandedOn,
// when the follower asks the run of rig handed on (mw-gq6.2171). No later wait of
// a run is made with it: a run that has begun a test line is never moved. A host
// that was not waited for, or calmed as the ask was read, runs.
func (s Suite) calmedUnlessAsked(ctx context.Context, rig, before string) (reading LoadReading, read bool, waited time.Duration, gaveUp bool, err error) {
	wait := ctx
	if s.HandOn != nil {
		var stopAsking func()
		wait, stopAsking = untilAsked(ctx, s.HandOnPoll, func() bool { return s.HandOn.Asked(ctx, rig) })
		defer stopAsking()
	}
	reading, read, waited, gaveUp, err = s.calmed(wait, before)
	// A read of the load the ask cut short is a load not read, which ends the
	// wait with no error.
	if handedOnBy(ctx, wait) && (err != nil || (waited > 0 && (!read || reading.Busy()))) {
		return reading, read, waited, gaveUp, fmt.Errorf("%s of %s did not start: asked while it waited for %s to calm: %w", before, rig, s.Host, ErrRunHandedOn)
	}
	if err != nil {
		return reading, read, waited, gaveUp, fmt.Errorf("waiting for %s to calm: %w", s.Host, err)
	}
	return reading, read, waited, gaveUp, nil
}

// closeOutsQueued says how many tickets in the gate queue are a close-out's or a
// check's, not another suite's: the waiters the suite gives way to (mw-gq6.1510).
// A lock that cannot say who is queued has none.
func (s Suite) closeOutsQueued() int {
	queue, ok := s.GateLock.(gateLockQueue)
	if !ok {
		return 0
	}
	n := 0
	for _, holder := range queue.Queued() {
		if !strings.HasPrefix(holder, "suite ") {
			n++
		}
	}
	return n
}

// SuiteYieldPoll is how often a suite that gives way to the close-outs queued for
// the gate lock looks at the queue again.
const SuiteYieldPoll = time.Second

// givenWayTo waits, with the gate lock not held, for the close-outs queued for it
// to have taken it and given it back, before the suite takes it for the command
// line before names. The suite is the one user of the gate that no Builder waits
// on, so it runs late and does not queue as an equal of them (mw-gq6.1510). It says
// so once, and again every GateNoticeEvery. A wait that ctx ends is not an error
// here: the suite goes on to take the lock, which fails as it does without a queue.
func (s Suite) givenWayTo(ctx context.Context, before string) {
	if s.closeOutsQueued() == 0 {
		return
	}
	every := s.GateNoticeEvery
	if every <= 0 {
		every = CheckGateNoticeEvery
	}
	poll := s.GateYieldPoll
	if poll <= 0 {
		poll = SuiteYieldPoll
	}
	began := s.now()
	s.say("  wait    waiting: close-outs queued for the gate on %s: the suite gives way to them before %s\n", s.Host, before)
	noticed := began
	for s.closeOutsQueued() > 0 {
		if err := waitFor(ctx, poll); err != nil {
			return
		}
		if now := s.now(); now.Sub(noticed) >= every {
			noticed = now
			s.say("  wait    still waiting: close-outs queued for the gate on %s (waited %s so far)\n", s.Host, gateWaited(now.Sub(began)))
		}
	}
}

// takeGateLock takes the host's gate lock for the suite of rig before the command
// line it names, waiting for the gate that holds it and saying so every
// GateNoticeEvery, and returns what gives it back (safe to call twice). A lock
// that cannot be taken ends the suite: before anything ran when ran is empty,
// else after the command lines it names.
//
// first says the suite has not had the lock yet: with a HandOn that wait, the
// give way to close-outs too, ends when the follower asks the run handed on
// (ErrRunHandedOn).
func (s Suite) takeGateLock(ctx context.Context, rig, before string, ran []string, first bool) (func(), error) {
	if s.GateLock == nil {
		return func() {}, nil
	}
	wait := ctx
	if first && s.HandOn != nil {
		var stopAsking func()
		wait, stopAsking = untilAsked(ctx, s.HandOnPoll, func() bool { return s.HandOn.Asked(ctx, rig) })
		defer stopAsking()
	}
	s.givenWayTo(wait, before)
	if handedOnBy(ctx, wait) {
		return nil, fmt.Errorf("the suite of %s did not start: asked while it gave way to close-outs on %s: %w", rig, s.Host, ErrRunHandedOn)
	}
	every := s.GateNoticeEvery
	if every <= 0 {
		every = CheckGateNoticeEvery
	}
	began := s.now()
	var by string
	quit, done := make(chan struct{}), make(chan struct{})
	noticing := false
	stop := func() {
		if noticing {
			noticing = false
			close(quit)
			<-done
		}
	}
	defer stop()
	turn, err := s.GateLock.Take(wait, "suite "+rig, func(who string) {
		by = who
		s.say("  wait    %s's gate lock is held by %s: waiting for it before %s\n", s.Host, who, before)
		noticing = true
		go func() {
			defer close(done)
			tick := time.NewTicker(every)
			defer tick.Stop()
			for {
				select {
				case <-quit:
					return
				case <-ctx.Done():
					return
				case <-tick.C:
					holder := by
					if reader, ok := s.GateLock.(gateLockReader); ok {
						if now := reader.Holder(); now != "" {
							holder = now
						}
					}
					s.say("  wait    still waiting for %s's gate lock, held by %s (waited %s so far)\n", s.Host, holder, gateWaited(s.now().Sub(began)))
				}
			}
		}()
	})
	stop()
	if err != nil && handedOnBy(ctx, wait) {
		return nil, fmt.Errorf("the suite of %s did not start: asked while it waited for %s's gate lock: %w", rig, s.Host, ErrRunHandedOn)
	}
	if err != nil {
		var why, ended string
		if len(ran) == 0 {
			why = fmt.Sprintf("the suite of %s did not start: %s's gate lock could not be taken after %s", rig, s.Host, gateWaited(s.now().Sub(began)))
			ended = ", and nothing was run"
		} else {
			why = fmt.Sprintf("the suite of %s stopped before %s: %s's gate lock, given back after each command line so that a gate need not wait for the whole suite, could not be taken again after %s", rig, before, s.Host, gateWaited(s.now().Sub(began)))
			ended = fmt.Sprintf(", and only `%s` had been run, so no result was kept", strings.Join(ran, "`, `"))
		}
		if by != "" {
			why += ", it is held by " + by
		}
		if ctx.Err() == nil {
			// The lock's own wait ran out, not the suite cut short: no test ran
			// to a result, and it is told apart from a red run (mw-gq6.2028).
			return nil, SuiteNotRunError(fmt.Sprintf("%s%s: %v", why, ended, err), err)
		}
		return nil, fmt.Errorf("%s%s: %w", why, ended, err)
	}
	if turn.For != "" {
		s.say("  wait    waited %s for %s's gate lock, held by %s\n", gateWaited(turn.Waited), s.Host, turn.For)
	}
	holding := turn.Holding
	return func() {
		if holding != nil {
			holding.Release(context.WithoutCancel(ctx))
			holding = nil
		}
	}, nil
}

// runSlot is the test-runner slot of the command line before names, for a suite
// that holds the gate lock: it returns the context the line is run with and what
// gives the slot back. The suite never waits for a slot with the lock held, or a
// gate would stand behind a suite that runs nothing (mw-gq6.2138): when none is
// free it frees the lock, waits for a slot without it and gives that slot
// straight back, so that it holds no slot while it waits for the lock either
// (which would deadlock with a gate that holds the lock and wants the slot),
// takes the lock again with retake, which gives way to the close-outs queued,
// and tries again. A Runner with no RunSlots takes its own slot.
func (s Suite) runSlot(ctx context.Context, rig, before string, free func(), retake func() error) (context.Context, func(), error) {
	slots, ok := s.Runner.(RunSlots)
	if !ok || s.GateLock == nil {
		return ctx, func() {}, nil
	}
	for {
		held, release, got, err := slots.TryRunSlot(ctx, rig)
		if err != nil {
			return nil, nil, fmt.Errorf("taking a test-runner slot before %s: %w", before, err)
		}
		if got {
			return held, release, nil
		}
		free()
		err = slots.AwaitRunSlot(ctx, rig, func(line string) {
			s.say("  wait    waiting for a test-runner slot, the gate lock given back, before %s: %s\n", before, line)
		})
		if err != nil {
			return nil, nil, fmt.Errorf("waiting for a test-runner slot before %s: %w", before, err)
		}
		if err := retake(); err != nil {
			return nil, nil, err
		}
	}
}

// suiteLog is the whole output of a suite, section by section.
type suiteLog struct{ b strings.Builder }

func (l *suiteLog) section(title, output string) {
	fmt.Fprintf(&l.b, "=== %s ===\n%s", title, CapGateLog(output))
	if !strings.HasSuffix(output, "\n") {
		l.b.WriteString("\n")
	}
	l.b.WriteString("\n")
}

// suitePart is a part that passed in a run of the whole command, kept for its
// run again: what it said and the seconds it ran.
type suitePart struct {
	Checked
	seconds float64
}

// suiteAttempt is one command line as Suite.Run ran it: what the run that stands
// said and its error, and whether the host was far over its cores and never
// calmed, so that the line was not run again and its failure is skipped for the
// load Busy (mw-gq6.1069).
type suiteAttempt struct {
	Checked
	Err     error
	Skipped bool
	Busy    LoadReading
}

// suitePhase is one command line of the whole run: the rig's tests, then its
// changed-specs command with every spec. alone is the command that runs one
// failing file by itself, or why there is none: a re-run that is not alone is
// no re-run (mw-gq6.924).
type suitePhase struct {
	name, command string
	alone         func(dir, file string) (command, void string)
}

// cutTree cuts the throwaway worktree a run is made in: detached at the head of
// the rig's origin, named for prefix and the rig. release takes it away again.
func (s Suite) cutTree(ctx context.Context, rig, rigDir, prefix string) (dir string, head RigCommit, release func(), err error) {
	return s.cutTreeAt(ctx, rig, rigDir, prefix, "")
}

// cutTreeAt is cutTree at the commit rev names in the rig's checkout; an empty
// rev is the head of the rig's origin. It is refused while another run of the
// rig and prefix lives: the tree is that run's until it ends (mw-svhwiaj.36).
func (s Suite) cutTreeAt(ctx context.Context, rig, rigDir, prefix, rev string) (dir string, head RigCommit, release func(), err error) {
	dir = WorktreeDir(rigDir, prefix+rig)
	free, holder, got, err := s.holdTree(rig, dir, prefix)
	if err != nil {
		return "", RigCommit{}, nil, err
	}
	if !got {
		return "", RigCommit{}, nil, fmt.Errorf("%s is held by %s: no tree is cut there beside it", dir, holder)
	}
	dir, head, remove, err := s.cutHeldTree(ctx, rig, rigDir, prefix, rev)
	if err != nil {
		free()
		return "", RigCommit{}, nil, err
	}
	return dir, head, func() { remove(); free() }, nil
}

// cutHeldTree is cutTreeAt for a run that holds its tree already.
func (s Suite) cutHeldTree(ctx context.Context, rig, rigDir, prefix, rev string) (dir string, head RigCommit, release func(), err error) {
	head, err = s.Heads.Resolve(ctx, rigDir, rev)
	if err != nil {
		return "", RigCommit{}, nil, fmt.Errorf("reading %s's origin: %w", rig, err)
	}
	dir = WorktreeDir(rigDir, prefix+rig)
	if there, err := s.Trees.Exists(ctx, rigDir, dir, ""); err != nil {
		return "", RigCommit{}, nil, err
	} else if there {
		// Left by a run that was killed: it is named for this rig and this kind of
		// run, and this run holds it, so no run that lives uses it.
		if err := s.Trees.Remove(ctx, rigDir, dir, ""); err != nil {
			return "", RigCommit{}, nil, fmt.Errorf("clearing the worktree an earlier run left at %s: %w", dir, err)
		}
	}
	if err := s.Trees.AddDetached(ctx, rigDir, dir, head.Commit); err != nil {
		return "", RigCommit{}, nil, fmt.Errorf("cutting a worktree of %s at %s: %w", rig, head.Commit, err)
	}
	return dir, head, func() { s.Trees.Remove(context.WithoutCancel(ctx), rigDir, dir, "") }, nil
}

// Run runs rig's whole suite and writes it down. A file that failed is not an
// error: it is a report with Failed set, which the command turns into exit 1.
// An error is a suite that could not be run or kept at all.
func (s Suite) Run(ctx context.Context, rig string) (SuiteReport, error) {
	rigDir, known := s.Rigs[rig]
	if !known {
		return SuiteReport{}, fmt.Errorf("%s is no rig of this host: the config file's [rigs] table does not name it", rig)
	}
	tests := strings.TrimSpace(s.Tests[rig])
	if tests == "" {
		return SuiteReport{}, fmt.Errorf("the rig %s has no [tests] entry in the config file: a whole-suite run needs to be told what the suite is", rig)
	}
	var epic string
	if s.Filer != nil {
		// Refused before anything runs: a run that could not file what it finds
		// is a night's work thrown away.
		var err error
		if epic, err = s.Filer.Epic(ctx, rig); err != nil {
			return SuiteReport{}, err
		}
	}
	// A file of the [tests] line is run alone by that line's unit runner step and
	// by no other step: the file added to the whole line lands on its last step and
	// runs every file again (Lampas, 2026-11-03: 828 files, four times). The tree
	// is the one the whole run installed in, so the install step is not run again.
	// A Go test file gets Recheck's go test form (goTestCommand), whatever the line
	// is: FailingFilesIn reads go test's output, so its re-run reads as the file
	// failing again (voidRecheck).
	phases := []suitePhase{{name: "tests", command: tests, alone: func(dir, file string) (string, string) {
		if strings.HasSuffix(file, "_test.go") {
			return goTestCommand(dir, file), ""
		}
		step := unitStepFor(tests, file)
		if step == "" {
			return "", "the rig's [tests] command has no unit runner step (npm test, vitest, jest) to run " + file + " alone with, so it was not run again"
		}
		return step, ""
	}}}
	if specs := strings.TrimSpace(s.ChangedSpecs[rig]); specs != "" && s.Shadow == nil {
		phases = append(phases, suitePhase{
			name:    "changed_specs",
			command: strings.ReplaceAll(specs, SpecsPlaceholder, ""),
			alone: func(dir, file string) (string, string) {
				return strings.ReplaceAll(specs, SpecsPlaceholder, shellWord(file)), ""
			},
		})
	}

	// The tree is this run's own before it waits for anything else: a run that
	// waited for the tree of another with the gate lock held would keep that
	// other from the lock it needs to end.
	s, ownRelease, err := s.ownTree(ctx, rig)
	if err != nil {
		return SuiteReport{}, err
	}
	defer ownRelease()

	// The wait for a calm host first and the gate lock after it, so that the wait,
	// which may take up to the bound, keeps no close-out's gate and no Builder's
	// check waiting behind the suite. The load waited on may then be another
	// gate's, which is the lesser cost: a gate is 3 to 25 minutes, and the lock
	// that follows is not ours before it has ended (mw-gq6.917).
	reading, read, waited, gaveUp, err := s.calmedUnlessAsked(ctx, rig, "the suite")
	if err != nil {
		return SuiteReport{}, err
	}

	// The gate lock is held for one command line at a time and given back between
	// them, so that a gate that comes while the suite runs waits for the line in
	// hand and not for the whole suite; it is the next to take the lock, for the
	// suite asks again behind it. A suite that cannot take it again ends with the
	// result unkept, saying what it had run.
	var ran []string
	var gateWaited time.Duration
	giveBack, held, had := func() {}, false, false
	defer func() { giveBack() }()
	take := func(before string) error {
		asked := s.now()
		given, err := s.takeGateLock(ctx, rig, before, ran, !had)
		gateWaited += s.now().Sub(asked)
		if err != nil {
			return err
		}
		giveBack, held, had = given, true, true
		return nil
	}
	// turn is the lock for the command line that follows, unless the one taken
	// for the worktree is still held, and then its test-runner slot, which is
	// never waited for under the lock; runLine runs it and gives both back. A
	// line that runs unlocked has no turn: the lock is given back for it, and
	// the runner takes its slot by itself.
	runCtx, slotDone := ctx, func() {}
	turn := func(before, command string) error {
		if s.unlocked(command) {
			giveBack()
			held = false
			runCtx, slotDone = ctx, func() {}
			return nil
		}
		if !held {
			if err := take(before); err != nil {
				return err
			}
		}
		slotCtx, done, err := s.runSlot(ctx, rig, before, func() { giveBack() }, func() error { return take(before) })
		if err != nil {
			return err
		}
		runCtx, slotDone = slotCtx, done
		return nil
	}
	var lines []SuiteLine
	var clockSteps []ClockStep
	var watched time.Duration // the command lines the clock was watched through
	runLine := func(dir, command string) (Checked, error) {
		return s.untilNotEnded(command, func(letFinish bool) (Checked, bool, error) {
			held = false
			defer giveBack()
			defer slotDone() // before the lock, so a gate that takes it finds the slot free
			ran = append(ran, command)
			began := s.now()
			// The watch ends with the line, and is over before runLine returns.
			stopWatch := WatchClockSteps(ctx, s.Clock)
			run := func(ctx context.Context) (Checked, error) {
				return runTestsLine(ctx, s.Runner, rig, dir, command)
			}
			var checked Checked
			var ended bool
			var err error
			if letFinish {
				checked, err = run(runCtx)
			} else {
				checked, ended, err = s.endedForAGate(runCtx, command, run)
			}
			clockSteps = append(clockSteps, stopWatch()...)
			watched += s.now().Sub(began)
			if !ended {
				lines = append(lines, SuiteLine{Command: command, Seconds: math.Round(s.now().Sub(began).Seconds()*1000) / 1000})
			}
			return checked, ended, err
		}, func(before string) error { return turn(before, command) })
	}

	// runTests runs the line of the tests phase: the rig's parts one after another,
	// each under the gate lock and the lock given back after it, when the host names
	// its gate as more than one part, else the [tests] line as it is. The first part
	// that fails, or does not start, ends the run as a step of a line does; the
	// Checked is the run as a whole, its command the parts that ran joined as a
	// line joins its steps and its output theirs in turn (mw-gq6.1300). what names
	// the line for the waits. A part keptParts holds is not run: it passed in the run
	// before, and its line and output are carried over; a part that passes is
	// added to keptParts (mw-svhwiaj.32).
	var parts []GatePart
	if s.Parts != nil {
		if named := s.Parts.Parts(rig); len(named) > 1 {
			parts = named
		}
	}
	// wholeSeconds is what the run of the whole command that stands took, the parts
	// carried over among it.
	var wholeSeconds float64
	runTests := func(dir, command, what string, keptParts map[int]suitePart) (Checked, error) {
		wholeSeconds = 0
		if parts == nil || command != tests {
			run, err := runLine(dir, command)
			if err == nil {
				wholeSeconds = lines[len(lines)-1].Seconds
			}
			return run, err
		}
		var commands []string
		var output strings.Builder
		passed, begun := true, false
		for i, part := range parts {
			kept, done := keptParts[i]
			run := kept.Checked
			if done {
				wholeSeconds += kept.seconds
			} else {
				// The turn of the first part run is the caller's.
				if begun {
					if err := turn(fmt.Sprintf("%s, part %d of %d (%s)", what, i+1, len(parts), part.Name), part.Command); err != nil {
						return Checked{}, err
					}
				}
				begun = true
				var err error
				if run, err = runLine(dir, part.Command); err != nil {
					return Checked{}, fmt.Errorf("part %d of %d of the rig's gate (%s): %w", i+1, len(parts), part.Name, err)
				}
				seconds := lines[len(lines)-1].Seconds
				wholeSeconds += seconds
				if run.Passed && !run.NotRun {
					keptParts[i] = suitePart{Checked: run, seconds: seconds}
				}
			}
			commands = append(commands, part.Command)
			output.WriteString(run.Output)
			if run.Output != "" && !strings.HasSuffix(run.Output, "\n") {
				output.WriteString("\n")
			}
			passed = passed && run.Passed
			if run.NotRun || (!run.Passed && s.Shadow == nil) {
				return Checked{Command: strings.Join(commands, " && "), NotRun: run.NotRun, Output: output.String()}, nil
			}
		}
		return Checked{Command: strings.Join(commands, " && "), Passed: passed, Output: output.String()}, nil
	}

	// lastLoad is the last reading of the host's load taken, the load a line is
	// taken to have started at (mw-gq6.1069).
	var lastLoad LoadReading
	if read {
		lastLoad = reading
	}
	if err := take("the suite"); err != nil {
		return SuiteReport{}, err
	}
	prefix, rev := s.tree()
	dir, head, release, err := s.cutHeldTree(ctx, rig, rigDir, prefix, rev)
	if err != nil {
		return SuiteReport{}, err
	}
	defer release()

	started := s.now().UTC()
	gateWaited = 0 // what is waited from here on is inside the duration
	result := SuiteResult{
		Rig: rig, Host: s.Host, Sha: head.Commit, Branch: head.Branch,
		Started: started.Format(time.RFC3339), WaitedSeconds: waited.Seconds(), GaveUpWaiting: gaveUp,
		Failing: []SuiteFile{},
	}
	if read {
		result.LoadAtStart = &SuiteLoad{Load: reading.Load, Cores: reading.Cores}
	}
	switch {
	case gaveUp:
		result.Note = fmt.Sprintf("%s was still at load %.1f of %d cores after waiting %s, so the suite ran anyway", s.Host, reading.Load, reading.Cores, waited)
		s.say("  wait    %s\n", result.Note)
	case waited > 0:
		result.Note = fmt.Sprintf("%s was busy: waited %s for it to calm before the suite", s.Host, waited)
	}

	log := &suiteLog{}
	// attempt runs one command line, and runs it once more when it failed with the
	// host far over its cores (mw-gq6.1069): the load read at once after the
	// failure, or the one before the line, whichever is the busier, is the load it
	// failed at. Far over, it waits for the host to calm by the suite's own rule
	// and runs it again, and the second result stands; a host that never calms
	// ends it skipped, filed as nothing. Busy but not far over, the failure counts
	// at once and the note says the load. what names the line for the waits. A line
	// run as parts is run again from the parts that had not passed (mw-svhwiaj.32).
	attempt := func(dir, command, what string) (run suiteAttempt, err error) {
		// The turn is for the first line runTests runs: when the command is run as
		// parts, the first part that has not passed.
		passed := map[int]suitePart{}
		first := func() string {
			if parts != nil && command == tests {
				for i, part := range parts {
					if _, done := passed[i]; !done {
						return part.Command
					}
				}
			}
			return command
		}
		if err := turn(what, first()); err != nil {
			return suiteAttempt{}, err
		}
		run.Checked, run.Err = runTests(dir, command, what, passed)
		if run.Err != nil || run.NotRun || run.Passed || s.Load == nil {
			return run, nil
		}
		busy := lastLoad
		if after, err := s.Load.Load(ctx); err == nil {
			lastLoad = after
			if after.OverCores() {
				busy = after
			}
		}
		if !busy.FarOver() {
			if busy.OverCores() {
				result.Notes = append(result.Notes, fmt.Sprintf("`%s` failed at load %.1f of %d cores, under %.0f times them, so the failure counts and it was not run again", command, busy.Load, busy.Cores, GateFarOver))
			}
			return run, nil
		}
		s.say("  retry   `%s` failed while %s was at load %.1f of %d cores: running it once more when it calms\n", command, s.Host, busy.Load, busy.Cores)
		log.section(command+" (first run, failed at load "+fmt.Sprintf("%.1f of %d", busy.Load, busy.Cores)+")", run.Output)
		calm, _, _, gaveUp, err := s.calmed(ctx, what+" again")
		if err != nil {
			return suiteAttempt{}, fmt.Errorf("waiting for %s to calm: %w", s.Host, err)
		}
		lastLoad = calm
		if gaveUp {
			run.Skipped, run.Busy = true, busy
			return run, nil
		}
		if err := turn(what+" again", first()); err != nil {
			return suiteAttempt{}, err
		}
		note := fmt.Sprintf("`%s` ran again after load %.1f of %d (%s was far over its cores when it failed): the second run stands", command, busy.Load, busy.Cores, s.Host)
		if len(passed) > 0 {
			var rerun []string
			for i, part := range parts {
				if _, done := passed[i]; !done {
					rerun = append(rerun, fmt.Sprintf("part %d of %d (%s)", i+1, len(parts), part.Name))
				}
			}
			note += "; the parts that had passed are kept from the first run, run again: " + strings.Join(rerun, ", ")
		}
		run.Checked, run.Err = runTests(dir, command, what, passed)
		result.Notes = append(result.Notes, note)
		return run, nil
	}
	fmt.Fprintf(&log.b, "mw suite %s on %s at %s (%s), started %s\n\n", rig, s.Host, head.Commit, head.Branch, result.Started)
	s.say("  run     %s at %s on %s\n", rig, short(head.Commit), head.Branch)
	for _, phase := range phases {
		result.Commands = append(result.Commands, phase.command)
		whole, err := attempt(dir, phase.command, "the "+strings.ReplaceAll(phase.name, "_", " "))
		if err != nil {
			return SuiteReport{}, err
		}
		checked := whole.Checked
		if whole.Err != nil {
			return SuiteReport{}, fmt.Errorf("running `%s` in %s: %w", phase.command, dir, whole.Err)
		}
		if s.Shadow != nil {
			result.WholeSeconds += wholeSeconds
		}
		log.section(phase.command, checked.Output)
		if checked.NotRun {
			return SuiteReport{}, fmt.Errorf("`%s` could not be run in %s, so there is no result to keep: %s", phase.command, dir, checked.Tail(5))
		}
		if checked.Passed {
			continue
		}
		files := FailingFilesIn(dir, checked.Output)
		if whole.Skipped {
			// The host never calmed: the failure is the host's as far as is known, so
			// no file of it is run alone and none is filed.
			if len(files) == 0 {
				result.SkippedForLoad = append(result.SkippedForLoad, SuiteSkipped{Command: phase.command, Load: whole.Busy.Load, Cores: whole.Busy.Cores})
			}
			for _, failed := range files {
				result.SkippedForLoad = append(result.SkippedForLoad, SuiteSkipped{Command: phase.command, File: failed.File, Load: whole.Busy.Load, Cores: whole.Busy.Cores})
			}
			continue
		}
		if len(files) == 0 {
			said := fmt.Sprintf("`%s` failed and its output names no test file", phase.command)
			if short := FailingTestsShort(checked.Output); short != "" {
				said += " (" + short + ")"
			}
			result.Unnamed = append(result.Unnamed, said)
		}
		for _, failed := range files {
			file := SuiteFile{File: failed.File, Phase: phase.name, Test: failed.Test, Error: failed.Error}
			again, noWay := phase.alone(dir, failed.File)
			if noWay != "" {
				file.Alone, file.Void = "recheck void: "+noWay, true
				result.Failing = append(result.Failing, file)
				continue
			}
			if busy, err := s.notCalmForAlone(ctx, failed.File); err != nil {
				return SuiteReport{}, err
			} else if busy != "" {
				file.Alone, file.Void = busy, true
				result.Failing = append(result.Failing, file)
				continue
			}
			attempted, err := attempt(dir, again, "the re-run of "+failed.File)
			if err != nil {
				return SuiteReport{}, err
			}
			alone := attempted.Checked
			switch {
			case attempted.Skipped:
				log.section(again, alone.Output)
				result.SkippedForLoad = append(result.SkippedForLoad, SuiteSkipped{Command: again, File: failed.File, Load: attempted.Busy.Load, Cores: attempted.Busy.Cores})
				continue
			case attempted.Err != nil:
				file.Alone, file.Void = "recheck void: could not be run: "+attempted.Err.Error(), true
			case alone.NotRun:
				file.Alone, file.Void = "recheck void: could not be run: "+alone.Tail(3), true
			default:
				log.section(again, alone.Output)
				file.Alone, file.Flaky = aloneFailed, false
				if why := voidRecheck(dir, failed.File, alone); why != "" {
					file.Alone, file.Void = "recheck void: "+why, true
				} else if alone.Passed {
					// A pass that skipped tests may have skipped the failing ones: it is
					// no proof the file is flaky, so it stays a failing file (mw-gq6.2099).
					if skipped := skippedIn(alone.Output); skipped > 0 {
						file.Alone = fmt.Sprintf("passed alone but skipped %d tests: no proof it is flaky", skipped)
						file.AloneSkipped = skipped
					} else {
						file.Alone, file.Flaky = "passed", true
					}
				}
			}
			result.Failing = append(result.Failing, file)
		}
	}
	result.DurationSeconds = math.Round(s.now().UTC().Sub(started).Seconds()*1000) / 1000
	result.GateWaitedSeconds = math.Round(gateWaited.Seconds()*1000) / 1000
	result.Lines = lines
	result.ClockSteps = suiteClockSteps(clockSteps)
	if clockStepping(len(clockSteps), watched) {
		result.setAsideFlaky()
	}
	result.Passed = len(result.Failing) == 0 && len(result.Unnamed) == 0 && len(result.SkippedForLoad) == 0 && len(result.SetAsideForClock) == 0

	day := started.Format("2006-01-02")
	report := SuiteReport{Result: result, Failed: !result.Passed}
	if s.Shadow != nil {
		// Its caller keeps what it found, and commits it.
		if report.LogPath, err = s.Records.PutSuiteFile(ctx, rig, fmt.Sprintf("shadow-batch-%d.log", s.Shadow.Batch), log.b.String()); err != nil {
			return report, fmt.Errorf("keeping the log of the shadow run: %w", err)
		}
		return report, nil
	}
	written, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return report, fmt.Errorf("writing the result of the suite: %w", err)
	}
	if report.LogPath, err = s.Records.PutSuiteFile(ctx, rig, day+".log", log.b.String()); err != nil {
		return report, fmt.Errorf("keeping the log of the suite: %w", err)
	}
	if report.ResultPath, err = s.Records.PutSuiteFile(ctx, rig, day+".json", string(written)+"\n"); err != nil {
		return report, fmt.Errorf("keeping the result of the suite: %w", err)
	}
	if s.Files != nil {
		said := "all passed"
		if report.Failed {
			said = "failed"
			if n := len(result.Failing); n > 0 {
				said = fmt.Sprintf("%d %s failed", n, plural(n, "file", "files"))
			} else if n := len(result.SetAsideForClock); n > 0 {
				said = fmt.Sprintf("%d %s set aside for the clock", n, plural(n, "file", "files"))
			}
		}
		if _, err := commitWritten(ctx, s.Files, fmt.Sprintf("mw suite %s %s: %s", rig, day, said), []string{report.LogPath, report.ResultPath}); err != nil {
			return report, fmt.Errorf("committing the result of the suite in the vault: %w", err)
		}
	}
	if s.Filer != nil {
		filer := *s.Filer
		if filer.Again == nil {
			filer.Again = s
		}
		filed, err := filer.File(ctx, epic, report)
		report.Filed = filed
		if err != nil {
			s.say("%s", report.String())
			return report, err
		}
	}
	s.say("%s", report.String())
	return report, nil
}

// portInUse is what a run says when the server its tests need cannot start,
// because something already listens where it would: Playwright's webServer, or
// a server's own EADDRINUSE.
var portInUse = regexp.MustCompile(`(?i)is already used|address already in use|EADDRINUSE`)

// testFilesCount is how many test files a run says it ran: vitest's `Test Files
// 1 failed | 827 passed (828)` and jest's `Test Suites: 1 failed, 828 total`.
var testFilesCount = regexp.MustCompile(`Test Files\s.*\((\d+)\)|Test Suites:.*?(\d+) total`)

// testFilesRun is the number of test files output says the run ran, or 0 when it
// does not say. A re-run that says more than one was not run alone.
func testFilesRun(output string) int {
	found := testFilesCount.FindAllStringSubmatch(domain.StripANSI(output), -1)
	if len(found) == 0 {
		return 0
	}
	last := found[len(found)-1]
	n, _ := strconv.Atoi(last[1] + last[2])
	return n
}

// skippedIn is the number of tests output says it skipped, or 0 when it does not say.
func skippedIn(output string) int {
	all := skippedCount.FindAllStringSubmatch(domain.StripANSI(output), -1)
	if len(all) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(all[len(all)-1][1])
	return n
}

// packageNotRun is go test's line for a package it could not build or set up,
// none of whose tests ran.
var packageNotRun = regexp.MustCompile(`^FAIL\s+\S+ \[(?:build|setup) failed\]\s*$`)

// ranNoTest says why the output of a failed run shows that it ran no test, or ""
// when it does not show that: its server could not start, or go test says a
// package was not built or set up and no failing test is named. voidRecheck and
// a finding's command (FindingAnswer.Void) both decide it here (mw-gq6.2368).
func ranNoTest(output string) string {
	output = domain.StripANSI(output)
	notRun := ""
	for _, line := range strings.Split(output, "\n") {
		if portInUse.MatchString(line) {
			return "its server could not start: " + strings.TrimSpace(line)
		}
		if notRun == "" && packageNotRun.MatchString(line) {
			notRun = strings.TrimSpace(line)
		}
	}
	if notRun == "" {
		return ""
	}
	// go test's own FAIL line of such a package is no test's name.
	names, _ := FailingTests(output, math.MaxInt)
	for _, name := range names {
		if !strings.HasSuffix(name, " failed]") {
			return ""
		}
	}
	return "it failed without running a test: " + notRun
}

// voidRecheck says why a run of file alone says nothing of the file, or "" when
// it does: a run of more than one test file was not run alone, whether it passed
// or not, and a failed run that ran no test (ranNoTest), or whose output names no
// failing test of the file, ran none of it. file may be a shorter spelling of the
// path the runner prints, as a bug's Check line may be.
func voidRecheck(dir, file string, alone Checked) string {
	if n := testFilesRun(alone.Output); n > 1 {
		return fmt.Sprintf("the runner ran %d test files, not %s alone", n, file)
	}
	if alone.Passed {
		return ""
	}
	if why := ranNoTest(alone.Output); why != "" {
		return why
	}
	output := domain.StripANSI(alone.Output)
	for _, failed := range FailingFilesIn(dir, output) {
		if failed.File == file || strings.HasSuffix(failed.File, "/"+file) {
			return ""
		}
	}
	return "it failed without running a test of the file: " + strings.TrimSpace(domain.StripANSI(alone.Tail(1)))
}

// SpecRecheck is one spec run alone on a rig's main: whether it passed, at which
// commit, how many tests the run said passed (zero when it did not say), and the
// end of its output.
type SpecRecheck struct {
	Spec   string
	Sha    string
	Passed bool
	Tests  int
	// Skipped is how many tests the run said it skipped (zero when it did not say).
	Skipped int
	Tail    string
	// Void is why a run that did not pass says nothing of the spec (voidRecheck),
	// or "" when the spec failed.
	Void string
}

// Total is how many tests the run counted: those that passed and those it skipped.
func (r SpecRecheck) Total() int { return r.Tests + r.Skipped }

// SpecRecheckTail is how many lines of the run a closing comment keeps.
const SpecRecheckTail = 8

// installers are the commands that fetch a rig's dependencies into a fresh tree.
var installers = regexp.MustCompile(`^(npm (ci|install)|yarn install|pnpm install)( |$)`)

// installStep is the first step of a rig's tests command when that step installs
// the rig's dependencies (`npm ci ... && npm test`), and empty when it does not.
func installStep(tests string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(tests), " && ")
	if installers.MatchString(first) {
		return first
	}
	return ""
}

// unitRunners are the steps of a tests command that run a rig's unit tests with
// a runner that takes a file to run alone: npm test (the file goes after --),
// pnpm or yarn test, and vitest or jest called directly. `npm run test:coverage`
// and a make target or a wrapper script are none of them.
var unitRunners = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_]*=\S* +)*(?:(npm (?:run )?test)|pnpm test|yarn test|npx (?:vitest|jest)|vitest|jest)(?: |$)`)

// unitStepFor is the step of a rig's tests command that runs the rig's unit
// tests, with file added so that it runs that one file alone, or "" when the
// command has no such step (mw-gq6.639). The rest of the line, the install
// aside, is the rest of the gate and is no part of a re-run of one file.
func unitStepFor(tests, file string) string {
	for _, step := range strings.Split(tests, " && ") {
		step = strings.TrimSpace(step)
		found := unitRunners.FindStringSubmatch(step)
		if found == nil {
			continue
		}
		if found[1] != "" && !strings.Contains(step, " -- ") {
			step += " --"
		}
		return step + " " + shellWord(file)
	}
	return ""
}

// goTestFunc is a Test function of a Go test file, at the start of a line.
var goTestFunc = regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\(`)

// goTestCommand is the command that runs the Go test file spec alone in the tree
// at dir: go test of the file's package, limited to the Test functions the file
// holds, or the whole package when the file cannot be read there or holds none.
// -count=1 keeps a cached pass from answering for main (mw-gq6.1869).
func goTestCommand(dir, spec string) string {
	pkg := "."
	if d := path.Dir(spec); d != "." {
		pkg = "./" + d
	}
	command := "go test " + shellWord(pkg)
	if body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(spec))); err == nil {
		var names []string
		for _, found := range goTestFunc.FindAllSubmatch(body, -1) {
			names = append(names, string(found[1]))
		}
		if len(names) > 0 {
			command += " -run '^(" + strings.Join(names, "|") + ")$'"
		}
	}
	return command + " -count=1"
}

// Head is the commit at the head of rig's origin's default branch now, read
// after a fetch: what a filer compares the run's sha with to see whether main
// has moved on (mw-gq6.1654).
func (s Suite) Head(ctx context.Context, rig string) (string, error) {
	rigDir, known := s.Rigs[rig]
	if !known {
		return "", fmt.Errorf("%s is no rig of this host: the config file's [rigs] table does not name it", rig)
	}
	head, err := s.Heads.Resolve(ctx, rigDir, "")
	if err != nil {
		return "", fmt.Errorf("reading %s's origin: %w", rig, err)
	}
	return head.Commit, nil
}

// Alone runs file alone at the head of rig's origin, as Recheck does, under the
// host's gate lock when the suite has one: the run of a suite's end comes after
// every command line of it, when the lock is no longer held. The lock is given
// back for a wait for a calm host and taken again after it, as a re-run does.
func (s Suite) Alone(ctx context.Context, rig, file string) (SpecRecheck, error) {
	if s.GateLock == nil {
		return s.Recheck(ctx, rig, file)
	}
	what := "the re-run of " + file + " at main"
	give, err := s.takeGateLock(ctx, rig, what, []string{"the suite"}, false)
	if err != nil {
		return SpecRecheck{}, err
	}
	gate := &suiteRecheckGate{s: s, rig: rig, what: what, give: give}
	defer func() { gate.give() }()
	return s.RecheckBetween(ctx, rig, file, gate)
}

// slottedRecheckGate is a RecheckGate that takes each run's test-runner slot
// itself, so that none is waited for under the lock it lends (mw-gq6.2138).
type slottedRecheckGate interface {
	slot(ctx context.Context) (context.Context, func(), error)
}

// suiteRecheckGate lends the gate lock a suite holds for one re-run to
// RecheckBetween: Free gives it back and Retake takes it again.
type suiteRecheckGate struct {
	s    Suite
	rig  string
	what string
	give func()
}

func (g *suiteRecheckGate) Free() { g.give() }

// slot is runSlot under the lock this gate holds.
func (g *suiteRecheckGate) slot(ctx context.Context) (context.Context, func(), error) {
	return g.s.runSlot(ctx, g.rig, g.what, g.Free, func() error {
		give, err := g.s.takeGateLock(ctx, g.rig, g.what, []string{"the suite"}, false)
		if err != nil {
			return err
		}
		g.give = give
		return nil
	})
}

func (g *suiteRecheckGate) Retake(ctx context.Context) error {
	give, err := g.s.takeGateLock(ctx, g.rig, g.what+" again", []string{"the suite"}, false)
	if err != nil {
		return err
	}
	g.give = give
	return nil
}

var passedCount = regexp.MustCompile(`(\d+) passed`)

// skippedCount reads the 'N skipped' of a vitest or Playwright summary.
var skippedCount = regexp.MustCompile(`(\d+) skipped`)

// Recheck runs one spec alone on the head of rig's origin, in a worktree of its
// own, with the command the suite runs a file alone with: a *.spec.* file with
// the rig's [changed_specs] command when it has one, any other file with the
// [tests] command and the file added, and a Go test file with go test of its
// package whatever the [tests] command is. A spec that fails is an answer; an error
// is a run that could not be made.
func (s Suite) Recheck(ctx context.Context, rig, spec string) (SpecRecheck, error) {
	return s.RecheckBetween(ctx, rig, spec, nil)
}

// RecheckGate is the gate lock as a caller that holds it lends it to a re-run:
// the re-run gives it back with Free for its wait for a calm host, so that
// another gate is not kept waiting behind it, and takes it again with Retake
// before it runs the spec once more (mw-gq6.1082). A Retake that fails ends the
// re-run, and the caller's own release of the lock is for whatever it holds then.
type RecheckGate interface {
	Free()
	Retake(ctx context.Context) error
}

// RecheckBetween is Recheck for a caller that holds the host's gate lock for the
// runs of the spec: gate, when it is not nil, is freed for the wait for a calm
// host and retaken before the second run. A host that never calms ends the
// re-run with the lock free, not retaken.
func (s Suite) RecheckBetween(ctx context.Context, rig, spec string, gate RecheckGate) (SpecRecheck, error) {
	rigDir, known := s.Rigs[rig]
	if !known {
		return SpecRecheck{}, fmt.Errorf("%s is no rig of this host: the config file's [rigs] table does not name it", rig)
	}
	var command string
	goFile := strings.HasSuffix(spec, "_test.go")
	if goFile {
		// A Go test file needs no rig step to run it alone: go test of its package
		// does, whatever the [tests] line is. The command is made once the tree is
		// cut, for it names the Test functions the file holds there (mw-gq6.1869).
	} else if specs := strings.TrimSpace(s.ChangedSpecs[rig]); specs != "" && strings.Contains(path.Base(spec), ".spec.") {
		command = strings.ReplaceAll(specs, SpecsPlaceholder, shellWord(spec))
		// The tree is cut from main and has no dependencies; the whole gate installs
		// them before it runs the specs, and this re-run has to as well (mw-gq6.638).
		if install := installStep(s.Tests[rig]); install != "" {
			command = install + " && " + command
		}
	} else if tests := strings.TrimSpace(s.Tests[rig]); tests != "" {
		step := unitStepFor(tests, spec)
		if step == "" {
			return SpecRecheck{}, fmt.Errorf("the rig %s has no way to run one unit-test file alone: its [tests] command has no unit runner step (npm test, vitest, jest) to give %s to", rig, spec)
		}
		command = step
		if install := installStep(tests); install != "" {
			command = install + " && " + step
		}
	} else {
		return SpecRecheck{}, fmt.Errorf("the rig %s has no [tests] entry in the config file: there is no command to run %s with", rig, spec)
	}
	dir, head, release, err := s.cutTree(ctx, rig, rigDir, RecheckTreePrefix)
	if err != nil {
		return SpecRecheck{}, err
	}
	defer release()
	if goFile {
		command = goTestCommand(dir, spec)
	}

	run := func() (Checked, error) {
		runCtx, done := ctx, func() {}
		if slotted, ok := gate.(slottedRecheckGate); ok {
			var err error
			if runCtx, done, err = slotted.slot(ctx); err != nil {
				return Checked{}, err
			}
		}
		defer done()
		return runTestsLine(runCtx, s.Runner, rig, dir, command)
	}
	checked, err := run()
	if err != nil {
		return SpecRecheck{}, fmt.Errorf("running `%s` in %s: %w", command, dir, err)
	}
	if checked.NotRun {
		return SpecRecheck{}, fmt.Errorf("`%s` could not be run in %s: %s", command, dir, checked.Tail(3))
	}
	if !checked.Passed && s.Load != nil {
		// A failure read while the host was far over its cores may be the host's
		// (mw-gq6.1070): wait for it to calm by the suite's rule and run the spec
		// once more, and the second result stands. A host that never calms gives no
		// answer, so the caller notes a skip and claims nothing.
		if busy, err := s.Load.Load(ctx); err == nil && busy.FarOver() {
			s.say("  retry   `%s` failed while %s was at load %.1f of %d cores: running it once more when it calms\n", command, s.Host, busy.Load, busy.Cores)
			if gate != nil {
				gate.Free()
			}
			calm, _, _, gaveUp, err := s.calmed(ctx, "the re-run of "+spec)
			if err != nil {
				return SpecRecheck{}, fmt.Errorf("waiting for %s to calm: %w", s.Host, err)
			}
			if gaveUp {
				return SpecRecheck{}, gateBusy{fmt.Sprintf("not re-checked: %s stayed at load %.1f of %d", s.Host, calm.Load, calm.Cores)}
			}
			if gate != nil {
				if err := gate.Retake(ctx); err != nil {
					return SpecRecheck{}, err
				}
			}
			if checked, err = run(); err != nil {
				return SpecRecheck{}, fmt.Errorf("running `%s` in %s: %w", command, dir, err)
			}
			if checked.NotRun {
				return SpecRecheck{}, fmt.Errorf("`%s` could not be run in %s: %s", command, dir, checked.Tail(3))
			}
		}
	}
	found := SpecRecheck{Spec: spec, Sha: head.Commit, Passed: checked.Passed, Tail: checked.Tail(SpecRecheckTail)}
	output := domain.StripANSI(checked.Output)
	if all := passedCount.FindAllStringSubmatch(output, -1); len(all) > 0 {
		found.Tests, _ = strconv.Atoi(all[len(all)-1][1])
	}
	if all := skippedCount.FindAllStringSubmatch(output, -1); len(all) > 0 {
		found.Skipped, _ = strconv.Atoi(all[len(all)-1][1])
	}
	if !checked.Passed {
		found.Void = voidRecheck(dir, spec, checked)
	}
	return found, nil
}
