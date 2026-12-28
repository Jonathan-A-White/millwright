package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// AfterLandingLimit is how long a rig's after-landing command may run before it
// is stopped and reported as a failure. A build is minutes on the smaller host,
// and a close-out is a session nobody is watching: a command that hangs is one
// that would hold the baton for good.
const AfterLandingLimit = 5 * time.Minute

// AfterLandingStretch is how many times its limit a rig's after-landing command
// is waited for before it is stopped. The limit is where a command is called
// slow, not where it is cut off: a deploy that took 7 minutes against a limit of
// 5 finished by itself, and mw had mailed that the site was half-deployed
// (mw-gq6.1268). A command still running at the limit times this is one that
// hangs.
const AfterLandingStretch = 2

// AfterLandingStoppedLine is the first line of the mail to the Mayor when the
// rig's after-landing command outlived its limit and was stopped. A command that
// ships a site was cut off between its first file and its last: the report's
// quiet note is not enough for what a person has to go and look at.
const AfterLandingStoppedLine = "after landing STOPPED at the limit: the site may be half-deployed"

// AfterLandingRetryWait is how long a rig's after-landing command is left before
// it is run once more, when it failed on a fault of the network that passes
// (DNS that did not answer, an ssh that could not connect). A resolver that
// failed a deploy at 05:54 answered again three minutes later: half a minute is
// long enough for most of such faults and short enough that the landing, which
// holds the baton while it waits, is not held up.
const AfterLandingRetryWait = 30 * time.Second

// AfterLandingNotRunLine opens the first line of the mail to the Mayor when the
// rig's after-landing command was named but not run: a Landed mail that says
// nothing of it reads as a deploy that happened (mw-gq6.484).
const AfterLandingNotRunLine = "after landing NOT RUN"

// UnitRestartFailedLine is the first line of the mail to the Mayor when a
// long-running mw user unit could not be restarted on the new build: the
// follower keeps publishing the Governor's view with the old binary until
// somebody restarts it by hand.
const UnitRestartFailedLine = "a user unit could not be restarted on the new build: the old mw is still running there"

// FactoryUnits are the long-running user units that run the factory's own mw,
// which a build of the factory rig leaves on the old binary until they are
// restarted. mw-postern-mirror.service is a oneshot a timer starts, so it picks
// up the new binary by itself.
var FactoryUnits = []string{FollowerUnit}

// UnitRestarter is the port a host's user manager is asked to restart a running
// unit through.
type UnitRestarter interface {
	// TryRestart restarts unit if it is running, as `systemctl --user
	// try-restart` does, and says whether it did: a unit that is stopped or not
	// installed here is left as it is, with no error. An error is a unit that was
	// running and could not be restarted.
	TryRestart(ctx context.Context, unit string) (restarted bool, err error)

	// ReloadStale runs `systemctl --user daemon-reload` when any mw-* user unit's
	// file has changed since the user manager read it, and returns the units that
	// had; it runs nothing, and returns none, when no unit has. An error is a
	// reload that was needed and failed, with the units still returned
	// (mw-gq6.565).
	ReloadStale(ctx context.Context) (units []string, err error)

	// ReloadStaleSystem is ReloadStale for the system manager, `systemctl
	// daemon-reload` with no --user, and only when mw runs as root, as on a
	// root-seat host whose mw-seat-tmux.service and mw-doctor.* are system units;
	// a non-root process runs nothing and returns none (mw-gq6.1035).
	ReloadStaleSystem(ctx context.Context) (units []string, err error)
}

// reloadNotRunWords are what a note of a daemon-reload that failed holds.
const reloadNotRunWords = "daemon-reload could not be run"

// RestartFactoryUnits restarts the long-running mw units of this host once a
// build of rig has succeeded, so that they run the binary just built, and says
// what it did, as notes: one for each unit restarted, and one for each that could
// not be, which are also returned in failed. Nothing is done for a rig that is
// not the factory rig, whose build changes no binary these units run, nor for a
// nil units.
//
// The user manager is told to reload first when a unit file changed on disk, so
// that a landing which edits one under contrib/systemd is live: the installed
// units are links into the checkout, and systemd keeps the old reading of them
// until a daemon-reload (mw-gq6.565). A reload that fails is said and is not a
// failed restart; mw doctor's daemon-reload check says it again. On a root host
// the system manager is told the same, without --user, when a mw-* system unit
// changed (mw-gq6.1035); it is not asked about, and nothing is said, when it
// could not be listed.
func RestartFactoryUnits(ctx context.Context, units UnitRestarter, rig string) (notes, failed []string) {
	if units == nil || rig != FactoryRig {
		return nil, nil
	}
	return restartFactoryUnits(ctx, units, "", units.TryRestart)
}

// restartFactoryUnits is RestartFactoryUnits for a units that is not nil and a
// rig that is the factory rig: it leaves the unit named skip alone (the self-update
// leaves the follower to a later tick while a model run is under way,
// mw-gq6.1388) and restarts each other through try.
func restartFactoryUnits(ctx context.Context, units UnitRestarter, skip string, try func(ctx context.Context, unit string) (bool, error)) (notes, failed []string) {
	stale, err := units.ReloadStale(ctx)
	switch {
	case err != nil:
		notes = append(notes, fmt.Sprintf("systemctl --user "+reloadNotRunWords+", so %s still run the old unit files: %s; run it by hand",
			strings.Join(stale, ", "), firstLine(err.Error())))
	case len(stale) > 0:
		notes = append(notes, fmt.Sprintf("ran systemctl --user daemon-reload: %s had changed on disk and are loaded now", strings.Join(stale, ", ")))
	}
	sysStale, err := units.ReloadStaleSystem(ctx)
	switch {
	case err != nil && len(sysStale) > 0:
		notes = append(notes, fmt.Sprintf("systemctl "+reloadNotRunWords+", so %s still run the old unit files: %s; run it by hand",
			strings.Join(sysStale, ", "), firstLine(err.Error())))
	case err == nil && len(sysStale) > 0:
		notes = append(notes, fmt.Sprintf("ran systemctl daemon-reload: %s had changed on disk and are loaded now", strings.Join(sysStale, ", ")))
	}
	for _, unit := range FactoryUnits {
		if unit == skip {
			continue
		}
		restarted, err := try(ctx, unit)
		switch {
		case err != nil:
			note := fmt.Sprintf("%s could not be restarted on the new build and still runs the old mw: %s", unit, firstLine(err.Error()))
			notes, failed = append(notes, note), append(failed, note)
		case restarted:
			notes = append(notes, "restarted "+unit+" on the new build")
		}
		// A restart that waited for a model run of the follower, or went ahead
		// of one at the limit and cut it, says so (mw-gq6.1339).
		if said, ok := units.(interface{ RestartNotes(unit string) []string }); ok {
			notes = append(notes, said.RestartNotes(unit)...)
		}
	}
	return notes, failed
}

// afterTail is how much of a failed command's output the one line about it
// quotes: the last lines, which are where a build says what broke, and no more
// than afterTailRunes of them, because the line goes into a ledger, a comment and
// a mail.
const (
	afterTailLines = 3
	afterTailRunes = 240
)

// AfterLanding is the port a rig's own command is run through once a landing has
// moved this host's checkout of it. What the command is belongs to the rig and
// to the host: `make build` is what a host that runs its own mw from the rig's
// bin/ says, and a host that runs nothing from a rig says nothing.
type AfterLanding interface {
	// Command is the command line the host names for a rig, empty when it names
	// none — and then nothing is run.
	Command(rig string) string

	// Run runs the rig's command in dir, the rig's checkout, under a time limit.
	// A command that exits non-zero, cannot be found or outlives the limit is a
	// Ran that says so, not an error: an error is a command that could not be
	// started at all.
	Run(ctx context.Context, rig, dir string) (Ran, error)
}

// Ran is one run of a rig's after-landing command: the command line, the status
// it exited with, and what it printed. TimedOut is the limit it outlived and
// was stopped at, zero when it did not; Status is then -1, because it never
// exited of itself.
//
// Steps is the command read as the steps its &&s join, and Step the one of them,
// counted from 1, that was running when it ended: on a failure, the step that
// failed. A command that is not a plain chain of &&s is one step. Before each
// step of a longer chain the output holds its AfterLandingStepMark line. Both
// are empty for a run whose steps were not read.
//
// Earlier is what the run before this one printed, when the command was run
// once more after a passing network fault, and empty when it ran once.
type Ran struct {
	Command  string
	Status   int
	Output   string
	TimedOut time.Duration
	Steps    []string
	Step     int
	Earlier  string

	// StepTook is how long each step of Steps took, in order, for the steps that
	// began: the last is the step the run ended in, up to where it ended. The limit
	// is for the whole line, and a line stopped at it is said with these, not as if
	// the step it was in then had used the time (mw-gq6.2076). Empty for a run whose
	// port did not time its steps.
	StepTook []time.Duration

	// Limit is the limit the rig's command was given, and Took how long it ran: a
	// Took past Limit is a command that outlived its limit and was waited for, to
	// its own end (Late), or stopped at TimedOut, which is Limit stretched
	// (mw-gq6.1268). Both are zero for a run whose port did not time it.
	Limit time.Duration
	Took  time.Duration

	// DeployStep and DeployedAt say that the host's knob names the step after
	// which the rig is deployed, that this run passed it and failed a later step,
	// and that the deployed mark was set at DeployedAt for it: Line then says the
	// deploy stood (mw-gq6.866). Both are zero for every other run.
	DeployStep int
	DeployedAt string

	// ReadAt is when the command line was read from the host's config, which is
	// when the step ran and not when the batch began (mw-gq6.1001); zero when the
	// port does not read it again. Changed says the line differs from the one the
	// batch began with, and ReadFailed that the config could not be read again, so
	// that the line the batch began with was the one run.
	ReadAt     time.Time
	Changed    bool
	ReadFailed string
}

// AfterLandingChangedLine is said when the command a step runs is not the one
// its batch began with: a line written to the config during the batch is run.
const AfterLandingChangedLine = "after_landing changed during the batch: running the new line"

// ReadLines are the lines that say which line of the config ran: when it was
// read, and that it is not the one the batch began with. None when the run's
// port did not read the config again.
func (r Ran) ReadLines() []string {
	var lines []string
	if r.ReadFailed != "" {
		lines = append(lines, afterLandingLine(r.Command, "could not be read again from the config, so the line the batch began with ran: "+r.ReadFailed))
	}
	if !r.ReadAt.IsZero() {
		lines = append(lines, afterLandingLine(r.Command, "read at "+r.ReadAt.UTC().Format(time.RFC3339)))
	}
	if r.Changed {
		lines = append(lines, AfterLandingChangedLine)
	}
	return lines
}

// afterLandingStepWords open the line an after-landing command of several steps
// prints before each of them, so that what it printed says where each step
// began and the step it ended in can be read off it.
const afterLandingStepWords = "mw after landing, step "

// AfterLandingStepMark is the line printed before the step-th of a command's
// steps.
func AfterLandingStepMark(step, steps int, text string) string {
	return fmt.Sprintf("%s%d of %d: %s", afterLandingStepWords, step, steps, text)
}

// Late says the command ran past its limit and ended of itself, passing or
// failing, before it was stopped.
func (r Ran) Late() bool { return r.Limit > 0 && r.Took > r.Limit && r.TimedOut == 0 }

// lateWords say, after how a late command ended, that it outlived its limit and
// was waited for.
func (r Ran) lateWords() string {
	return fmt.Sprintf("it ran %s, past its limit of %s, and finished by itself", r.Took.Round(time.Second), r.Limit)
}

// StoppedWords say, for a command that was stopped, that the stop is at twice the
// rig's limit (the limit it was given, when the port timed it) and the table of
// the host's config that gives the rig longer; empty for a command that was not
// stopped (mw-gq6.1292).
func (r Ran) StoppedWords(rig string) string {
	if r.TimedOut == 0 {
		return ""
	}
	at := "stopped at twice the rig's limit"
	if r.Limit > 0 {
		at += " of " + r.Limit.String()
	}
	return fmt.Sprintf(`%s: set [after_landing_limit] %s = "<time>" in the config file to give this rig longer`, at, rig)
}

// Succeeded says the command ran to the end and exited with status zero.
func (r Ran) Succeeded() bool { return r.Status == 0 && r.TimedOut == 0 }

// DeployStepper is the part of an AfterLanding port that names, for a rig, the
// step of its command after which the rig is deployed, counted from 1; zero when
// the host names none. A port without it names none.
type DeployStepper interface {
	DeployStep(rig string) int
}

func deployStepOf(port AfterLanding, rig string) int {
	if stepper, ok := port.(DeployStepper); ok {
		return stepper.DeployStep(rig)
	}
	return 0
}

// PassedStep says step n of the command, counted from 1, ran to its end and
// passed: the run succeeded, or it ended in a step after n.
func (r Ran) PassedStep(n int) bool {
	if n < 1 || len(r.Steps) < n {
		return false
	}
	return r.Succeeded() || r.Step > n
}

// FailedAfterDeploy is where the command failed when it passed step n, the one
// the host names as the deploy, and a later step failed: "failed after the
// deploy, at step N: <the step's line>". It is empty for a run that succeeded,
// that failed at or before step n, or whose failing step is not known.
func (r Ran) FailedAfterDeploy(n int) string {
	if r.Succeeded() || !r.PassedStep(n) || r.Step <= n || r.Step > len(r.Steps) {
		return ""
	}
	return fmt.Sprintf("failed after the deploy, at step %d: %s", r.Step, r.Steps[r.Step-1])
}

// Deployed says a step that ships the rig — one that names rsync or scp, or a
// deploy — ran to its end before the step the run ended in, or in a run that
// succeeded at all: what the host serves is the landed commit, whatever came
// after.
func (r Ran) Deployed() bool {
	done := r.Step - 1
	if r.Succeeded() {
		done = len(r.Steps)
	}
	for i := 0; i < done && i < len(r.Steps); i++ {
		if shipsTheRig(r.Steps[i]) {
			return true
		}
	}
	return false
}

// ShotsNotPublished says the step that failed, after the deploy went out, is the
// one that takes or publishes the rig's shots.
func (r Ran) ShotsNotPublished() bool {
	return !r.Succeeded() && r.Deployed() && r.Step > 0 && r.Step <= len(r.Steps) &&
		strings.Contains(strings.ToLower(r.Steps[r.Step-1]), "shots")
}

// shipsTheRig says a step copies the rig to where it is served.
func shipsTheRig(step string) bool {
	for _, word := range strings.Fields(strings.ToLower(step)) {
		word = strings.Trim(word, `'"()`)
		if word == "rsync" || word == "scp" || strings.Contains(word, "deploy") {
			return true
		}
	}
	return false
}

// Line is what the report, the story's comment and the mail to the Mayor say
// about the run, in one line: the command, and either that it went well or how it
// did not, with the tail of its output. A run of several steps says which step
// failed and quotes that step's own output; a failure after the deploy went out
// says first that it did, and shots that failed after it say why they were not
// published.
func (r Ran) Line() string {
	if r.Succeeded() {
		if r.Late() {
			return afterLandingLine(r.Command, "ok, but "+r.lateWords())
		}
		return afterLandingLine(r.Command, "ok")
	}
	if line, ok := r.stoppedLine(); ok {
		return line
	}
	var how string
	switch {
	case r.TimedOut > 0:
		how = fmt.Sprintf("stopped after %s, still running", r.TimedOut)
	case r.Status == 127:
		how = "exit status 127, the shell found no such program"
	case r.Status == 126:
		how = "exit status 126, the shell could not run it"
	default:
		how = fmt.Sprintf("exit status %d", r.Status)
	}
	if r.Late() {
		how += " (" + r.lateWords() + ")"
	}
	output := r.stepOutput()
	withTail := how
	if tail := tailLine(output); tail != "" {
		withTail += ": " + tail
	}
	switch {
	case r.DeployStep > 0 && r.DeployedAt != "" && r.Step > r.DeployStep && r.Step <= len(r.Steps):
		return afterLandingLine(r.Command, fmt.Sprintf("deployed at %s (step %d of %d); step %d of %d failed: %s: %s",
			updatedRevision(r.DeployedAt), r.DeployStep, len(r.Steps), r.Step, len(r.Steps), r.Steps[r.Step-1], withTail))
	case r.ShotsNotPublished():
		return afterLandingLine(r.Command, "deployed; shots not published: "+shotsReason(how, withTail, output))
	case len(r.Steps) > 1 && r.Step > 0 && r.Step <= len(r.Steps):
		said := fmt.Sprintf("step %d of %d, %s: %s", r.Step, len(r.Steps), r.Steps[r.Step-1], withTail)
		if r.Deployed() {
			said = "deployed; then " + said
		}
		return afterLandingLine(r.Command, said)
	}
	return afterLandingLine(r.Command, withTail)
}

// stoppedLine is Line for a line of several steps stopped at its limit whose
// steps were timed: the limit is for the whole line, so it says the whole was
// stopped, then what each step took, and the last of them still running, and does
// not name the step it was in then as the one that used the time (mw-gq6.2076).
// ok is false for any other run, which Line says as it always did.
func (r Ran) stoppedLine() (line string, ok bool) {
	if r.TimedOut <= 0 || len(r.Steps) < 2 || len(r.StepTook) == 0 || len(r.StepTook) > len(r.Steps) {
		return "", false
	}
	whole := fmt.Sprintf("the whole line was stopped after %s", r.TimedOut)
	if r.Limit > 0 {
		whole += fmt.Sprintf(" (limit %s, twice)", r.Limit)
	}
	times := make([]string, len(r.StepTook))
	for i, took := range r.StepTook {
		times[i] = fmt.Sprintf("step %d %s", i+1, took.Round(time.Second))
	}
	said := whole + ": " + strings.Join(times, ", ") + ", still running"
	if r.Step > 0 && r.Step <= len(r.Steps) {
		if tail := tailLine(r.stepOutput()); tail != "" {
			said += fmt.Sprintf("; the last it printed, in step %d (%s): %s", r.Step, r.Steps[r.Step-1], tail)
		}
	}
	if r.Deployed() {
		said = "deployed; then " + said
	}
	return afterLandingLine(r.Command, said), true
}

// portUsed is what Playwright says when its webServer's port is taken.
var portUsed = regexp.MustCompile(`\S+ is already used`)

// shotsReason is why shots were not published, as plainly as their output
// says it: the port their server wanted was taken, or the shots that failed by
// name, else how the step ended with its last lines.
func shotsReason(how, withTail, output string) string {
	if used := portUsed.FindString(domain.StripANSI(output)); used != "" {
		return how + ", the shots' server found its port already used: " + used
	}
	if failing := FailingTestsShort(output); failing != "" {
		if runes := []rune(failing); len(runes) > afterTailRunes {
			failing = string(runes[:afterTailRunes]) + "…"
		}
		return how + ", " + failing
	}
	return withTail
}

// stepOutput is what the step the run ended in printed: the output after the
// last step mark, or all of it for a run of one step.
func (r Ran) stepOutput() string {
	// Only a mark that opens a line counts: the output is read with a newline
	// before it, so that an index in it is the mark's index in the output.
	at := strings.LastIndex("\n"+r.Output, "\n"+afterLandingStepWords)
	if at < 0 {
		return r.Output
	}
	rest := r.Output[at:]
	if end := strings.IndexByte(rest, '\n'); end >= 0 {
		return rest[end+1:]
	}
	return ""
}

// networkFaultMarks are what a command's output says when the network, not the
// command, failed — in the words of ssh, git, curl and the resolver, lower-cased.
var networkFaultMarks = []string{
	"could not resolve host",
	"temporary failure in name resolution",
	"name or service not known",
	"connection refused",
	"connection timed out",
	"connection reset",
	"network is unreachable",
	"no route to host",
}

// networkFaultLines is how many of the last lines of a failed command's output
// are read for those words: where a deploy says what broke, and not the whole of
// a build's chatter.
const networkFaultLines = 20

// NetworkFault says the run failed on a fault of the network that may pass, and
// so is worth one more try: ssh's own exit status 255 (it could not connect, or
// was cut off), or a resolver or connection error in the tail of what it printed.
// A command that succeeded or was stopped at its limit is not one: the second
// would be run with nothing to say it would go any differently.
func (r Ran) NetworkFault() bool {
	if r.Succeeded() || r.TimedOut > 0 {
		return false
	}
	if r.Status == 255 {
		return true
	}
	tail := strings.ToLower(RecentLines(r.Output, networkFaultLines))
	for _, mark := range networkFaultMarks {
		if strings.Contains(tail, mark) {
			return true
		}
	}
	return false
}

// runAfterLanding runs the rig's after-landing command in dir and, when it
// failed on a fault of the network that may pass, once more after pause (zero is
// AfterLandingRetryWait), using wait to pause. It says in retried, as a line,
// that it ran the command again, and why; retried is empty when it did not. The
// Ran is the last run's, with what the first printed as its Earlier. An error is
// a command that could not be started, or a pause cut short by ctx.
func runAfterLanding(ctx context.Context, port AfterLanding, rig, dir string, pause time.Duration, wait func(context.Context, time.Duration) error) (ran Ran, retried string, err error) {
	ran, err = port.Run(ctx, rig, dir)
	if err != nil || !ran.NetworkFault() {
		return ran, "", err
	}
	if pause <= 0 {
		pause = AfterLandingRetryWait
	}
	first := fmt.Sprintf("exit status %d", ran.Status)
	retried = afterLandingLine(ran.Command, fmt.Sprintf("retried once after %s, because the first run failed on a network fault that may pass (%s)", pause, first))
	if err := wait(ctx, pause); err != nil {
		return ran, retried, err
	}
	earlier := ran.Output
	ran, err = port.Run(ctx, rig, dir)
	ran.Earlier = earlier
	return ran, retried, err
}

// takeAfterLandingSlot takes the rig's after-landing lock, which is what keeps
// two runs of the rig's command — a landing's own and one a person asks for —
// from deploying at once. A nil slot takes nothing, and the release it returns
// does nothing. The release is safe to call twice.
func takeAfterLandingSlot(ctx context.Context, slot MergeSlot, rigDir, holder string) (release func(context.Context) error, err error) {
	if slot == nil {
		return func(context.Context) error { return nil }, nil
	}
	holding, err := slot.Take(ctx, rigDir, holder)
	if err != nil {
		return nil, fmt.Errorf("the after-landing lock of %s could not be taken: %w", rigDir, err)
	}
	return holding.Release, nil
}

// afterLandingLine is the shape every line about the command has, so that the
// three places it is said read alike and a person can search for it.
func afterLandingLine(command, said string) string {
	return "after landing: " + command + ": " + said
}

// tailLine is the last lines of a command's output as a single line, the earlier
// of them cut off when there is more than fits.
func tailLine(output string) string {
	said := strings.Join(strings.Fields(strings.Join(strings.Split(RecentLines(output, afterTailLines), "\n"), " / ")), " ")
	if runes := []rune(said); len(runes) > afterTailRunes {
		said = "…" + string(runes[len(runes)-afterTailRunes:])
	}
	return said
}

// afterLanding runs the rig's own after-landing command once the landing has
// moved this host's checkout of the rig, and says what became of it. It changes
// nothing about the landing: the work is on the target branch and the story is
// recorded as landed before this runs, and every way it can go wrong — a command
// that fails, a program that is not there, one that outlives its limit — is a
// note, and on the story a comment, so that the Mayor knows the host's binary may
// be old.
//
// Nothing runs for a rig the host names no command for, or for a checkout that
// does not hold the landed commit (or is no place to build from): what a command
// built there would be the old commit. A skipped command is said in a note with
// its real reason, and in the report's AfterLandingSkipped for the mail's head.
// A rig the host names no command for still gets a line in the report, so
// that a Mayor reading it can tell "this host names no command for this rig"
// from "the command was not configured when mw next started".
func (n Next) afterLanding(ctx context.Context, c *closeOut, report *NextReport) {
	if n.AfterLanding == nil {
		return
	}
	command := n.AfterLanding.Command(c.path.Rig)
	if command == "" {
		report.Notes = append(report.Notes, n.noCommandLine(ctx, c.path.Rig))
		return
	}
	// A checkout left to a running after-landing run is brought up by this
	// landing's own run, once it has the lock (mw-gq6.2168).
	if !report.Rig.Current() && report.Rig.Busy == "" {
		why := report.Rig.NotCurrent(c.target)
		report.AfterLandingSkipped = afterLandingLine(command, "not run, "+why)
		report.Notes = append(report.Notes, report.AfterLandingSkipped)
		return
	}

	ran, retried, already, err := n.deploy(ctx, c, report)
	if already != "" {
		// The level tick, or a landing before this one, deployed this commit while
		// the command waited for its lock: the live check that follows still runs
		// (mw-gq6.2118).
		report.Notes = append(report.Notes, afterLandingLine(command, AlreadyDeployedWords(c.path.Rig, already)))
		report.AfterLandingPassed = true
		return
	}
	if !report.Rig.Current() {
		// The checkout stopped being one to build from while the command waited
		// for its lock: nothing was run (mw-6ww.175.51).
		report.AfterLandingSkipped = afterLandingLine(command, "not run, "+report.Rig.NotCurrent(c.target))
		report.Notes = append(report.Notes, report.AfterLandingSkipped)
		return
	}
	read := ran.ReadLines()
	if ran.ReadFailed != "" {
		report.stepFailed(read[0])
		read = read[1:]
	}
	report.Notes = append(report.Notes, read...)
	line := ran.Line()
	if err != nil {
		line = afterLandingLine(command, "could not be run: "+firstLine(err.Error()))
	}
	if err == nil && !ran.Succeeded() {
		// The step the host names as the deploy passed and a later one failed: the
		// rig is deployed, whatever the later step says (mw-gq6.866).
		if step := deployStepOf(n.AfterLanding, c.path.Rig); ran.PassedStep(step) && report.How.Commit != "" {
			if note := markDeployedAt(ctx, n.Deployed, c.path.Rig, report.How.Commit); note != "" {
				report.stepFailed(note)
			} else if n.Deployed != nil {
				ran.DeployStep, ran.DeployedAt = step, report.How.Commit
				line = ran.Line()
				report.AfterLandingFailure = ran.FailedAfterDeploy(step)
			}
		}
	}
	kept := n.keepAfterLandingLog(ctx, c, report, command, ran, retried, line)
	if retried != "" {
		report.Notes = append(report.Notes, retried)
	}
	if err == nil && ran.Succeeded() {
		report.Notes = append(report.Notes, line)
		report.AfterLandingPassed = true
		if note := markDeployedAt(ctx, n.Deployed, c.path.Rig, report.How.Commit); note != "" {
			report.stepFailed(note)
		}
		n.restartUnits(ctx, c, report)
		return
	}
	if kept != "" {
		line += "; the whole output is in " + kept
	}
	if err == nil {
		if words := ran.StoppedWords(c.path.Rig); words != "" {
			line += "; " + words
		}
	}
	report.Notes = append(report.Notes, line)
	report.AfterLandingFailed = line
	if err == nil && ran.TimedOut > 0 {
		report.AfterLandingStopped = ran.TimedOut
		line = AfterLandingStoppedLine + "\n" + line
	}

	what := "so the binary built there may be old"
	switch {
	case err == nil && ran.ShotsNotPublished():
		what = "after it: the deploy went out, but the shots were not published"
	case err == nil && ran.Deployed():
		what = "after it: the deploy went out, but a step after it failed"
	}
	comment := fmt.Sprintf("mw next on %s landed this story, and the command this host runs in the rig's checkout %s after a landing did not go well, "+
		"%s. The landing is not undone.\n\n%s", n.Host, c.rigDir, what, line)
	if err := n.Tracker.CommentOnStory(ctx, c.id, comment); err != nil {
		report.stepFailed(fmt.Sprintf("the after-landing command's failure could not be written on the story: %v", err))
	}
}

// noCommandLine is the line for a rig this host names no command for: when
// another host is home it says the home deploys the rig (its millhand tick
// fast-forwards the rig's checkout and runs the home's command; SelfUpdate),
// else it says none (mw-gq6.562).
func (n Next) noCommandLine(ctx context.Context, rig string) string {
	said := "this host names no command for " + rig
	if n.Home != nil {
		if record, err := WhereIsHome(ctx, n.Home); err == nil && record.Host != n.Host {
			return afterLandingLine("handed to the home ("+record.Host+")", said)
		}
	}
	return afterLandingLine("none", said)
}

// AfterLandingLogFileName is the file in a story's run that keeps the whole
// output of the after-landing command its landing ran, committed with the run:
// the line in the report, the ledger and the mail holds only its last words.
const AfterLandingLogFileName = "after-landing.log"

// keepAfterLandingLog writes the whole of what the after-landing command
// printed, both runs of it when it was run again, beside the story's run, and
// returns the file's path from the vault's root, empty when there is no vault
// or it could not be written (which is a note). The close-out commits it.
func (n Next) keepAfterLandingLog(ctx context.Context, c *closeOut, report *NextReport, command string, ran Ran, retried, line string) string {
	if n.Vault == nil {
		return ""
	}
	var log strings.Builder
	fmt.Fprintf(&log, "$ %s\n", command)
	for _, said := range ran.ReadLines() {
		fmt.Fprintf(&log, "# %s\n", said)
	}
	if retried != "" {
		fmt.Fprintf(&log, "%s\n# %s\n$ %s\n", strings.TrimRight(ran.Earlier, "\n"), retried, command)
	}
	if ran.Output != "" {
		log.WriteString(strings.TrimRight(ran.Output, "\n") + "\n")
	}
	log.WriteString(line + "\n")
	name := attemptRunFileName(AfterLandingLogFileName, c.attempt())
	record := runFilePath(c.id, name)
	if record == "" {
		return ""
	}
	if _, err := n.Vault.PutRunFile(ctx, c.id, name, capRunLog(name, log.String())); err != nil {
		report.stepFailed(fmt.Sprintf("the whole output of the after-landing command could not be kept in the run of %s: %v", c.id, err))
		return ""
	}
	c.afterLog = name
	return record
}

// smoke runs the grist smoke of the apps the landing changed the grist of, and
// says what it found in the report. A failure is written on the story too, and
// is already an alarm event, a line of mw status and a hold on the rig's open
// stories (GristSmokeBook); the landing is not undone. It returns the lines of
// the apps that failed, none when the smoke passed or was not made.
func (n Next) smoke(ctx context.Context, c *closeOut, report *NextReport) (failed []string) {
	if !n.smokeWanted(ctx, c, report) {
		return nil
	}
	return n.smokeMade(ctx, c, report)
}

// smokeWanted says whether a grist smoke is to be made for the landing, and
// puts in the report the notes of one that is not (the apps are smoked by the
// home, or the checkout is not the landed commit's), as Next.smoke has always
// said them.
func (n Next) smokeWanted(ctx context.Context, c *closeOut, report *NextReport) bool {
	if c.smokeUnhosted {
		report.Notes = append(report.Notes, n.noSmokeLine(ctx, c.path.Rig))
	}
	if len(c.smokeApps) == 0 {
		return false
	}
	if !report.Rig.Current() {
		report.Notes = append(report.Notes, fmt.Sprintf("grist smoke: not run for %s, %s", strings.Join(c.smokeApps, ", "), report.Rig.NotCurrent(c.target)))
		return false
	}
	return true
}

// smokeMade makes the grist smoke Next.smokeWanted said is to be made, and
// records a failure of it as Next.smoke does.
func (n Next) smokeMade(ctx context.Context, c *closeOut, report *NextReport) (failed []string) {
	lines, failed := n.Smoke.Run(ctx, c.path.Rig, c.smokeApps)
	report.Notes = append(report.Notes, lines...)
	if len(failed) == 0 {
		return nil
	}
	comment := fmt.Sprintf("mw next on %s landed this story, and the grist smoke it makes after a landing that touches grist failed. "+
		"The landing is not undone; the open stories of %s are held until a smoke passes.\n\n%s", n.Host, c.path.Rig, strings.Join(failed, "\n"))
	if err := n.Tracker.CommentOnStory(ctx, c.id, comment); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the grist smoke's failure could not be written on the story: %v", err))
	}
	return failed
}

// readSmokeElsewhere looks, before the story is merged, at whether its own
// commits (branch, from base) changed grist that this host cannot smoke for it
// (mw-gq6.728). It only ever raises c.smokeUnhosted, so that a batch's one
// close-out holds what any of its stories changed (mw-gq6.734).
func (n Next) readSmokeElsewhere(ctx context.Context, c *closeOut, base, branch string) {
	c.smokeUnhosted = c.smokeUnhosted || n.Smoke.Unsmoked(ctx, c.path.Rig, c.rigDir, base, branch)
}

// noSmokeLine is the line for a landing of grist on a host that names no
// [grist-apps]: when another host is home it says the home smokes it (its
// GristLevel tick fast-forwards the app's checkout and smokes what moved), else
// that it was not smoked. The factory's own rig is never the home's to smoke
// that way.
func (n Next) noSmokeLine(ctx context.Context, rig string) string {
	if rig != FactoryRig && n.Home != nil {
		if record, err := WhereIsHome(ctx, n.Home); err == nil && record.Host != n.Host {
			return "grist smoke: handed to the home (" + record.Host + ")"
		}
	}
	return "grist smoke: not run, this host names no [grist-apps]"
}

// deploy runs the rig's command under the rig's after-landing lock, so that it
// never runs beside another run of it, and again once if it failed on a passing
// network fault. retried is the line saying so, empty when it did not. already
// is the commit when the rig's deployed mark held it once the lock was won, and
// nothing was run.
func (n Next) deploy(ctx context.Context, c *closeOut, report *NextReport) (ran Ran, retried, already string, err error) {
	release, err := takeAfterLandingSlot(ctx, n.DeploySlot, c.rigDir, Holders(n.Seat, n.Host, c.id))
	if err != nil {
		return Ran{}, "", "", err
	}
	// Another host's deploy of the rig is waited for here, and the checkout looked at
	// after, as near the command's start as can be (mw-gq6.2015).
	claim := n.DeployClaim.WaitFor(ctx, c.path.Rig, Holders(n.Seat, n.Host, c.id))
	// Said of a claim not held is that this run went without it; of one held, only
	// how it was come by.
	if claim.Holding == nil {
		report.stepFailed(claim.Said...)
	} else {
		report.Notes = append(report.Notes, claim.Said...)
	}
	defer func() { report.stepFailed(claim.release(ctx)...) }()
	left := report.Rig.Busy != ""
	n.lookAgainAtCheckout(ctx, c, report)
	if report.Rig.Current() && left {
		n.sayRanAt(ctx, c, report, n.AfterLanding.Command(c.path.Rig))
	}
	if report.Rig.Current() && n.deployedAlready(ctx, c.path.Rig, report.How.Commit) {
		already = report.How.Commit
	} else if report.Rig.Current() {
		ran, retried, err = runAfterLanding(ctx, n.AfterLanding, c.path.Rig, c.rigDir, n.AfterRetryWait, n.wait)
		if err == nil && (ran.Succeeded() || ran.PassedStep(deployStepOf(n.AfterLanding, c.path.Rig))) {
			if note := n.DeployClaim.Record(ctx, c.path.Rig, report.How.Commit); note != "" {
				report.stepFailed(note)
			}
		}
	}
	if relErr := release(ctx); relErr != nil {
		report.stepFailed(fmt.Sprintf("the after-landing lock of %s could not be given back: %v", c.path.Rig, relErr))
	}
	return ran, retried, already, err
}

// deployedAlready says the rig's deployed mark on this host holds commit, read
// with the after-landing lock held: the commit is live and its command need not
// run again (mw-gq6.2118). A landing with no commit or no marks reads none.
func (n Next) deployedAlready(ctx context.Context, rig, commit string) bool {
	if n.Deployed == nil || commit == "" {
		return false
	}
	mark, _ := n.Deployed.Built(ctx, deployedMark(rig))
	return mark == commit
}

// lookAgainAtCheckout reads the rig's checkout once more, with the after-landing
// lock held and so as near the command's start as can be: the landing's own
// fast-forward was read before the command waited for its lock, and the checkout
// can have changed since (a person's checkout of another branch or an edit, a
// fast-forward of another process half done). It is the landing's own Advance,
// which waits for any other on the checkout and leaves it alone unless it is on
// the target branch and clean, so a build is never made of files that are not
// the landed commit's. What it finds replaces report.Rig, so the grist smoke
// that follows reads the same checkout. Nothing is read for a landing with no
// commit or no Landing to ask (mw-6ww.175.51).
func (n Next) lookAgainAtCheckout(ctx context.Context, c *closeOut, report *NextReport) {
	if n.Landing == nil || report.How.Commit == "" {
		return
	}
	advanced, err := n.Landing.Advance(ctx, c.rigDir, c.target, report.How.Commit)
	if err != nil {
		advanced = Advanced{Held: "git said: " + firstLine(err.Error())}
	}
	report.Rig = advanced
}

// restartUnits restarts this host's long-running mw units on the build that just
// succeeded and says so in the report. A restart that fails is said again on the
// story and, first, in the mail to the Mayor: the landing is not undone by it.
func (n Next) restartUnits(ctx context.Context, c *closeOut, report *NextReport) {
	notes, failed := RestartFactoryUnits(ctx, n.Units, c.path.Rig)
	for _, note := range notes {
		// A restart that failed is kept as UnitRestartFailed; a reload that
		// failed is a step's failure and no more.
		if strings.Contains(note, reloadNotRunWords) && !slices.Contains(failed, note) {
			report.stepFailed(note)
		} else {
			report.Notes = append(report.Notes, note)
		}
	}
	if len(failed) == 0 {
		return
	}
	report.UnitRestartFailed = failed
	comment := fmt.Sprintf("mw next on %s landed this story and built it, but %s The landing is not undone.\n\n%s",
		n.Host, UnitRestartFailedLine+".", strings.Join(failed, "\n"))
	if err := n.Tracker.CommentOnStory(ctx, c.id, comment); err != nil {
		report.stepFailed(fmt.Sprintf("the unit restart's failure could not be written on the story: %v", err))
	}
}

// readBackend looks, before the story is merged, at whether its own commits
// changed what the rig's backend is built from: afterwards the commits are on the
// target branch and no longer the story's alone. A look that fails counts as a
// change, because a backend half wrongly staged costs one card, and one left
// undeployed is what this exists to prevent. The commits are those branch has
// beyond base: a single landing reads them before it merges, against the target
// branch, and a batch against the base it merged on, after.
func (n Next) readBackend(ctx context.Context, c *closeOut, report *NextReport, base, branch string) {
	if !n.Backend.Wants(c.path.Rig) {
		return
	}
	changed, err := n.Backend.Touches(ctx, c.path.Rig, base, branch)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("backend: whether %s changed the backend of %s could not be read, so it is staged to be safe: %s", c.id, c.path.Rig, firstLine(err.Error())))
		changed = true
	}
	c.backendChanged = changed
}

// stageBackend, once the story is landed, builds the backend the landing changed
// on the home and writes its swap as a hands step, or leaves a note for the
// home's next tick when this host is not home. It restarts nothing: the swap
// runs when the Governor approves the step. commit is the one the landing put on
// the target branch.
func (n Next) stageBackend(ctx context.Context, c *closeOut, report *NextReport, commit string) {
	if !c.backendChanged {
		return
	}
	lines, failed := n.Backend.landed(ctx, BackendLanding{
		Rig:    c.path.Rig,
		Story:  c.id,
		Title:  c.detail.Story.Title,
		Epic:   c.detail.EpicID,
		Commit: commit,
	})
	report.Notes = append(report.Notes, lines...)
	report.StepFailures = append(report.StepFailures, failed...)
}

// stepFailed notes lines, and keeps them as a step's that did not go well.
func (r *NextReport) stepFailed(lines ...string) {
	r.Notes = append(r.Notes, lines...)
	r.StepFailures = append(r.StepFailures, lines...)
}
