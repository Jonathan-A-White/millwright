package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultTmpLeftoversBudgetBytes is how many bytes of this factory's own dead
// temp leftovers — a killed bd's dolt spool files, /tmp/bd, a stale
// /tmp/claude-0/<session> dir — mw doctor's tmp-leftovers check holds a host
// to before it clears them, when nothing says otherwise. It is the same
// 200_000_000 infrastructure/config.DefaultDoctorTmpLeftoversBudgetBytes reads
// as.
const DefaultTmpLeftoversBudgetBytes = 200_000_000

// DefaultGoBuildBudgetBytes is how many bytes the tmp-leftovers check lets
// ~/.cache/go-build grow to before `go clean -cache`, when nothing says
// otherwise: 3-5 Builders' go test keep it at several hundred MB in normal
// work, which is not a fault (mw-gq6.478). It is the same 2_000_000_000
// infrastructure/config.DefaultDoctorGoBuildBudgetBytes reads as.
const DefaultGoBuildBudgetBytes = 2_000_000_000

// DoctorFaultExit is the status mw doctor leaves with when this run ends with
// a check faulty and uncured — damped, or its cure failed. It is
// WatchWakeExit's neighbour: the same "somebody should look" signal a timer's
// journal already reads from mw watch.
const DoctorFaultExit = WatchWakeExit

// Verdict is what a DoctorCheck's Probe found: OK, faulty (with a reason a person
// or the log can read), or, when the probe itself could not tell, CannotTell.
type Verdict int

// The three things a Probe may find.
const (
	DoctorOK Verdict = iota
	DoctorFaulty
	DoctorCannotTell
)

// String is the word Verdict is logged and printed as.
func (v Verdict) String() string {
	switch v {
	case DoctorOK:
		return "ok"
	case DoctorFaulty:
		return "faulty"
	case DoctorCannotTell:
		return "cannot-tell"
	default:
		return "unknown"
	}
}

// DoctorCheck is one thing mw doctor knows how to find wrong and put right,
// the same shape for every check: a name, a read-only probe, a cure the
// probe's finding and the damper allow, a damper (how long between cures and
// how many in one fault episode), and a way back a person reads if the cure
// is ever in doubt.
type DoctorCheck interface {
	// Name identifies the check: in the log, on the command line
	// (`mw doctor <name>`) and as the key its episode state is kept under.
	Name() string
	// Probe reports the check's verdict and, for anything but ok, why. It never
	// changes anything: mw doctor's dry run relies on that to be true.
	Probe(ctx context.Context) (Verdict, string)
	// Cure is run only when Probe says faulty and the damper allows it.
	Cure(ctx context.Context) error
	// Damper is the minimum wait between two cures and the most cures one fault
	// episode may spend before mw doctor stops trying and calls it damped. An
	// episode ends when Probe next says ok, or, for a DoctorCureEndsEpisode, with
	// a cure that put the fault right.
	Damper() (wait time.Duration, capPerEpisode int)
	// WayBack is printed by --dry-run and written to the log beside every cure:
	// what a person does if the cure turns out to be wrong.
	WayBack() string
}

// DoctorCoolingQuiet is an optional addition to a DoctorCheck, for a check
// whose cure really does the work and is cheap to repeat: the fault coming
// back inside the damper's minimum wait, after a cure that succeeded, is the
// cure working against a cause that keeps refilling (a cache five Builders
// keep growing), not news. Such a damped tick is logged as damped but leaves
// the run's status alone and writes no note, so it wakes nobody. The cap
// ending an episode, and a cure that failed, are still left faulty.
type DoctorCoolingQuiet interface {
	QuietWhileCooling() bool
}

// DoctorStandsAfterCure is an optional addition to a DoctorCheck whose cure
// only tells somebody (a note to the Mayor) and changes nothing on the host: the
// fault it found stands after the cure, so the verdict the run leaves for the
// other hosts still says it faulty, as it does on every other tick, and does not
// flicker to ok on the tick that wrote the note (mw-gq6.1429). The result's
// verdict is "faulty", never "cured": nothing was put right (mw-6ww.185.21). Its
// Faulty is not set, as for any cure that ran, so the run's exit status is as it was.
type DoctorStandsAfterCure interface {
	CureLeavesFault() bool
}

// DoctorCureEndsEpisode is an optional addition to a DoctorCheck, for a check
// whose fault's cause regrows under normal load (a cache several Builders
// keep growing): a cure that returned no error and, by the check's own
// account, put the fault right ends the episode, so the next growth starts a
// new one with its whole cap rather than spending this one's. The damper's
// wait still holds between two cures. A cure that fails, or one the check
// says put nothing right, is counted against the cap as for any check, so a
// real fault is still damped (mw-gq6.478).
type DoctorCureEndsEpisode interface {
	// CureEndedEpisode is read only after Cure returned no error: whether
	// that cure put the fault right.
	CureEndedEpisode() bool
}

// DoctorLongProbe is an optional addition to a DoctorCheck whose probe takes
// longer than CheckBudget by its nature (a sample of the clock over 90 s): the
// probe is held to ProbeBudget instead, still cut at what is left of RunBudget,
// so the check is not cannot-tell on every run (mw-6ww.185.12).
type DoctorLongProbe interface {
	ProbeBudget() time.Duration
}

// DoctorChecks is the table mw doctor works down, in order.
type DoctorChecks []DoctorCheck

// DoctorEpisode is what mw doctor remembers of one check between runs, for as
// long as it keeps finding that check faulty: when the fault was first seen,
// how many cures it has spent on it, and when the last one ran. The zero
// value is a check with no fault episode open.
type DoctorEpisode struct {
	FirstFaulty time.Time
	Cures       int
	LastCure    time.Time

	// LastCureFailed is whether the cure that set LastCure returned an error.
	// A check that is quiet while cooling stays loud inside the wait after a
	// failed cure.
	LastCureFailed bool

	// LastOKReason is the reason an ok verdict was last logged with. A check
	// that answers ok with a reason — "n/a: none of these units is installed
	// here", say — is said once, in the log and in a kv write; a later run
	// that answers ok with the same reason costs neither, while nothing has
	// changed. Empty for a check whose last logged ok carried no reason, or
	// whose episode has never been saved.
	LastOKReason string

	// LastCannotTellReason is the same said-once treatment LastOKReason gives
	// an ok with a reason, for cannot-tell: a check that cannot tell for the
	// same reason on every run — a host with no powershell.exe, say — is
	// logged and noted only the first time, or again once the reason
	// changes; a note already written for it is left in place, unrewritten,
	// while the reason repeats. Empty for a check whose last logged
	// cannot-tell carried no reason, or whose episode has never been saved.
	LastCannotTellReason string

	// DampedNoted is whether this episode's note for reaching its cap has been
	// written. The cap ending an episode is noted once, when it is first
	// reached, not on every run after it: a reason that carries a number
	// which moves between runs — a size in bytes, say — would otherwise
	// rewrite the note each time and wake the Millhand again for the same
	// fault. The log line is still appended every run. The episode ending,
	// when the probe next says ok, forgets it, so the next episode notes
	// again.
	DampedNoted bool

	// SeenPaths is a check's own memory of paths it saw last run and is
	// waiting to see again before it says anything: vault-dirty keeps the
	// tracked files outside runs/ it found modified, so a seat's commit
	// landing a few seconds after one run does not wake the Millhand. Empty
	// when the last run saw none.
	SeenPaths []string
}

// DoctorState is where mw doctor keeps each check's episode between runs.
type DoctorState interface {
	// Load reads a check's episode, the zero value if none is kept.
	Load(ctx context.Context, check string) (DoctorEpisode, error)
	// Save replaces what is kept of a check's episode.
	Save(ctx context.Context, check string, episode DoctorEpisode) error
	// Reset forgets a check's episode: its probe found it ok.
	Reset(ctx context.Context, check string) error
}

// DoctorLog is the one place mw doctor writes what it found, one line at a
// time, dated by the caller.
type DoctorLog interface {
	Append(ctx context.Context, line string) error

	// Read is every line the log holds, oldest first; none, and no error, for
	// a log nothing has been written to yet. Notes read a check's own recent
	// lines out of it.
	Read(ctx context.Context) ([]string, error)
}

// DoctorNotePrefix is the prefix every check's own note is kept under.
const DoctorNotePrefix = "doctor."

// DoctorNoteKey is the note kept for one check on one host:
// DoctorNoteKey("laptop", "wifi") == "doctor.laptop.wifi". Two hosts run the
// doctor against the one shared config table, so the host is part of the
// key: without it, one host's check turning ok clears another host's still-
// faulty note of the same check.
func DoctorNoteKey(host, check string) string { return DoctorNotePrefix + host + "." + check }

// ParseDoctorNoteKey is DoctorNoteKey's inverse: the host and check a note's
// key names, and whether it parses at all. A key with no host — the shape
// written before this host-qualified form — does not parse: ok is false, so
// a caller does not mistake a leftover host-less row for any particular
// host's.
func ParseDoctorNoteKey(key string) (host, check string, ok bool) {
	rest := strings.TrimPrefix(key, DoctorNotePrefix)
	if rest == key {
		return "", "", false
	}
	host, check, found := strings.Cut(rest, ".")
	if !found || host == "" || check == "" {
		return "", "", false
	}
	return host, check, true
}

// DoctorNoteLogLines is how many of a check's own most recent log lines its
// note carries, so a person or the Millhand reading the note has the recent
// history without opening the log itself.
const DoctorNoteLogLines = 3

// DoctorNotes is where the doctor writes and clears the note that says a
// check needs a person's attention, and where mw millhand tick later finds
// every note under DoctorNotePrefix and remembers which it has already woken
// the Millhand for. It is TrackerSync's own Note, SetNote and ClearNote,
// narrowed, plus a way to list every note under one prefix without knowing
// the checks' names ahead of time — the same shape SweepNotes is, with that
// one addition. The doctor may be offline: a write or clear that fails is
// logged as note-failed and the run goes on; the next run retries.
type DoctorNotes interface {
	Note(ctx context.Context, key string) (string, error)
	SetNote(ctx context.Context, key, value string) error
	ClearNote(ctx context.Context, key string) error

	// NotesWithPrefix reports every note whose key has the given prefix, key
	// to value. A nil map, no error, is no notes under that prefix.
	NotesWithPrefix(ctx context.Context, prefix string) (map[string]string, error)
}

// DoctorFault is what Run returns when this pass ends with a check faulty and
// uncured. Not a plain failure: the line naming it has already been printed
// and logged, and ExitStatus reads it into DoctorFaultExit.
type DoctorFault struct {
	// Line names the check(s) left faulty and uncured this run.
	Line string
}

// Error is the finding, so a caller that prints an error prints it.
func (d *DoctorFault) Error() string { return "left faulty and uncured: " + d.Line }

// DoctorFaults reports whether err is a doctor run that ended with something
// faulty and uncured.
func DoctorFaults(err error) (*DoctorFault, bool) {
	var fault *DoctorFault
	return fault, errors.As(err, &fault)
}

// DoctorResult is what one check's run found.
type DoctorResult struct {
	Check string
	// Verdict is one of: ok, cannot-tell, cured, damped, cure-failed, would-cure.
	Verdict string
	Reason  string
	WayBack string
	// Faulty is whether this check is left faulty and uncured — damped or its
	// cure failed, except a damped tick of a DoctorCoolingQuiet check held
	// only by the wait after a good cure — so this run's exit status should say so.
	Faulty bool
	// Found is what the probe said was wrong, set only on a Faulty result: the
	// Reason of a failed cure is the cure's own error, which says why it could
	// not put the fault right and not what the fault is.
	Found string
	// Standing is a cure that ran and left the fault standing (a
	// DoctorStandsAfterCure check's): the verdict says it faulty, and Found is
	// what the probe said.
	Standing bool
}

// line is how one result is logged, dated by the caller: "<check> <verdict>
// [<reason>][ <wayback>]", the way back only ever beside a cure.
func (r DoctorResult) line() string {
	body := r.Check + " " + r.Verdict
	if r.Reason != "" {
		body += " " + r.Reason
	}
	if r.Verdict == "cured" && r.WayBack != "" {
		body += " " + r.WayBack
	}
	return body
}

// String is how one result reads in the report Run prints.
func (r DoctorResult) String() string {
	switch r.Verdict {
	case "ok":
		if r.Reason != "" {
			return r.Check + ": ok (" + r.Reason + ")"
		}
		return r.Check + ": ok"
	case "cannot-tell":
		return r.Check + ": cannot-tell (" + r.Reason + ")"
	case "cured":
		return r.Check + ": cured (" + r.Reason + ") — way back: " + r.WayBack
	case "damped":
		return r.Check + ": damped (" + r.Reason + ") — way back: " + r.WayBack
	case "faulty":
		return r.Check + ": faulty (" + r.Reason + ") — its cure only told the Mayor and the fault stands; way back: " + r.WayBack
	case "cure-failed":
		return r.Check + ": cure-failed (" + r.Reason + ")"
	case "would-cure":
		return r.Check + ": faulty (" + r.Reason + ") — would run its cure; way back: " + r.WayBack
	default:
		return r.Check + ": " + r.Verdict
	}
}

// DoctorReport is what one run of mw doctor found, one result per check.
type DoctorReport struct {
	Results []DoctorResult
}

// Faulty reports whether any check in this report was left faulty and
// uncured.
func (r DoctorReport) Faulty() bool {
	for _, result := range r.Results {
		if result.Faulty {
			return true
		}
	}
	return false
}

// FaultyNames is the checks left faulty and uncured, in the order they ran.
func (r DoctorReport) FaultyNames() []string {
	var names []string
	for _, result := range r.Results {
		if result.Faulty {
			names = append(names, result.Check)
		}
	}
	return names
}

// String is the report as a person reads it, one line per check.
func (r DoctorReport) String() string {
	var b strings.Builder
	for _, result := range r.Results {
		b.WriteString(result.String())
		b.WriteString("\n")
	}
	return b.String()
}

// DamperCounter reads the DAMPERS alarms' counts, for mw doctor to repeat.
// DamperSurvey is the one reader; it reads and writes nothing.
type DamperCounter interface {
	DamperCounts(ctx context.Context) (DampersReport, error)
}

// Doctor runs a table of checks, each its own probe, cure, damper and way
// back, and logs what it found on this host. Nothing in it needs the network
// except a check's own probe or cure; it writes nothing to the tracker and
// sends no mail of its own (a check's cure may: starved-rig mails the Mayor).
type Doctor struct {
	Checks DoctorChecks
	State  DoctorState
	Log    DoctorLog

	// Notes is where a check needing a person's attention is written as a
	// note, and cleared once it is ok again. A nil Notes writes and clears
	// nothing, so a caller with nowhere to keep one still runs.
	Notes DoctorNotes

	// Verdicts is where a whole run leaves its verdict for the other hosts to
	// read, as DoctorVerdictKey: ok, or each check it left faulty with what the
	// probe found. The note rides the tracker every host already shares, so the
	// home reads a Boost's doctor without a tunnel to it (mw-gq6.705). Nil
	// leaves none. A run of one named check, or a dry run, leaves none either.
	Verdicts DoctorVerdictNotes

	// Dampers, when set, is read after the checks for the one line that repeats
	// the DAMPERS counts mw status judges its alarms by. A reading that fails
	// is said on that line and changes nothing else. Nil leaves the line out.
	Dampers DamperCounter

	// CheckBudget is how long one check's probe, and the dampers read, may take.
	// A probe past it is said cannot-tell ("took over 60s at load 41.2"), is
	// neither logged nor noted, and the run goes on: a loaded host that makes one
	// bd read slow must not run the whole run into its unit's start limit and
	// mail 'unit failed twice' for a fault nobody found (mw-gq6.1199). Zero sets
	// no budget.
	CheckBudget time.Duration

	// RunBudget is how long the checks and the dampers read may take all
	// together, read off Now. A check begun after it is spent is not probed: it is
	// said cannot-tell ("took over 180s: the run's budget is spent"), neither
	// logged nor noted, as a probe past CheckBudget is, and a probe running when it
	// is spent is left behind the same way. Many slow checks, each within
	// CheckBudget, then end the run by what the checks that did run found, not by
	// the unit's start limit (mw-gq6.1287). Zero sets no budget.
	RunBudget time.Duration

	// StepBudget is how long after RunBudget the run's own steps (a check's cure,
	// the notes written and cleared and listed, the verdict left) may still go on:
	// the run ends at RunBudget plus StepBudget, counted from when it began. Each
	// of those is a bd call, or a cure that may make one, and one that is still
	// running at the end is cut and said (a cure as cure-failed, a note or the
	// verdict as note-failed in the log) instead of leaving the run to systemd's
	// timeout; one that would begin after it does not begin (mw-gq6.1330). The
	// doctor's own state and log calls are held too: one still running at the end is
	// cut and the run ends with an error that says so, a call that records what a cut
	// step did being given StepBudget (mw-gq6.1364). Zero sets no end for them, and
	// a zero RunBudget sets none either.
	StepBudget time.Duration

	// Load says the host's load for a reason that names it, as "41.2"; nil, or
	// an empty answer, leaves the load out.
	Load func() string

	// Host is this host, part of the key a check's own note is written and
	// cleared under: two hosts share one config table, so without it one
	// host's doctor would clear another's still-faulty note of the same
	// check.
	Host string

	// RetryWait is how long a probe that ended cannot-tell on a passing fault
	// (passingWords: a timeout, or a dropped call to systemd's user bus) waits
	// before it is made once more in the same run; only a second cannot-tell is
	// logged and noted. A loaded host makes a probe slow or drops its call, and
	// the next look finds it ok, so a passing fault is not worth a note and the
	// Millhand's wake (mw-gq6.2025, mw-gq6.2323). Zero retries nothing. No retry
	// is made when RunBudget has not RetryWait left.
	RetryWait time.Duration

	// Sleep is how RetryWait is waited: it returns when wait is over or ctx
	// ends. Nil sleeps for real.
	Sleep func(ctx context.Context, wait time.Duration)

	// Now is the clock episodes and log lines are read and dated by. The zero
	// value reads the real one.
	Now func() time.Time

	// Out is where the report is printed. A nil Out prints nothing.
	Out io.Writer

	// began is when Run started, which RunBudget counts from.
	began time.Time

	// early is the probes begun at the start of the run, by check name
	// (DoctorEarlyProbe).
	early map[string]*earlyProbe

	// noted is the keys of this host's notes as Run found them: a check that
	// is ok clears its note only when it is there (nil, when the listing
	// failed or there is no Notes, clears every one).
	noted *notedKeys

	// logCut is whether the log has been left behind at the run's end: a call
	// of it that is cut once is not waited on again (mw-gq6.1364).
	logCut *bool
}

// notedKeys is the set of this host's doctor notes held at the start of a run.
// Each clear is a bd of its own, several connections to the beads server, so a
// run that cleared the note of every ok check was one bd for each of the
// table's checks every five minutes on every host (mw-gq6.608).
type notedKeys struct{ held map[string]bool }

type doctorDryRunKey struct{}

// DoctorDryRun says whether ctx is that of a dry run. Probe runs in a dry run
// too, so a probe that tells the Governor something has ended (a check's way
// back) asks this first and sends nothing.
func DoctorDryRun(ctx context.Context) bool {
	dry, _ := ctx.Value(doctorDryRunKey{}).(bool)
	return dry
}

// Run works every check in the table, or, with name set, only the one it
// names. With dryRun it prints what each faulty check would do — its reason
// and its way back — and changes nothing: no cure runs, no state is written,
// no log line is appended. It leaves with a *DoctorFault, read by ExitStatus
// into DoctorFaultExit, when any check ends the run faulty and uncured.
func (d Doctor) Run(ctx context.Context, name string, dryRun bool) (DoctorReport, error) {
	switch {
	case len(d.Checks) == 0:
		return DoctorReport{}, fmt.Errorf("doctoring: there is nothing to check")
	case d.State == nil:
		return DoctorReport{}, fmt.Errorf("doctoring: there is nowhere to keep what each check remembers")
	case d.Log == nil:
		return DoctorReport{}, fmt.Errorf("doctoring: there is nowhere to log what was found")
	}

	checks, err := d.selected(name)
	if err != nil {
		return DoctorReport{}, err
	}

	d.began = d.now()
	d.logCut = new(bool)
	if dryRun {
		ctx = context.WithValue(ctx, doctorDryRunKey{}, true)
	}
	// The probes that wait begin first, so what they wait for is not spent
	// behind the notes' listing or the checks before them.
	d.early = d.beginEarly(ctx, checks)
	if !dryRun {
		d.noted = d.readNoted(ctx)
	}
	var report DoctorReport
	for _, check := range checks {
		// A check begun with the run has its answer, or its own cut, already.
		if d.runSpent() && d.early[check.Name()] == nil {
			report.Results = append(report.Results, DoctorResult{Check: check.Name(), Verdict: "cannot-tell", Reason: d.overRunBudget()})
			continue
		}
		result, err := d.one(ctx, check, dryRun)
		if err != nil {
			return report, err
		}
		report.Results = append(report.Results, result)
	}

	if !dryRun && name == "" {
		d.leaveVerdict(ctx, report)
	}

	if d.Out != nil {
		fmt.Fprint(d.Out, report.String())
		if d.Dampers != nil && name == "" {
			if dampers, err := d.dampers(ctx); err != nil {
				fmt.Fprintf(d.Out, "dampers: could not be read (%v)\n", err)
			} else {
				fmt.Fprintln(d.Out, dampers.CountsLine())
				// The cloud make alarm is the one alarm that is a fault of a box and
				// not a plan of the Mayor's, so it is said beside the counts
				// (mw-gq6.1128).
				for _, line := range cloudMakeLines(dampers.Alarms) {
					fmt.Fprintln(d.Out, line)
				}
			}
		}
	}
	if report.Faulty() {
		return report, &DoctorFault{Line: strings.Join(report.FaultyNames(), ", ")}
	}
	return report, nil
}

// selected is the checks Run works: every one in the table, or, named, the
// one whose Name matches.
func (d Doctor) selected(name string) (DoctorChecks, error) {
	if name == "" {
		return d.Checks, nil
	}
	for _, check := range d.Checks {
		if check.Name() == name {
			return DoctorChecks{check}, nil
		}
	}
	return nil, fmt.Errorf("doctoring: no such check: %s (have: %s)", name, strings.Join(d.names(), ", "))
}

// names is every check's name, in table order.
func (d Doctor) names() []string {
	names := make([]string, len(d.Checks))
	for i, check := range d.Checks {
		names[i] = check.Name()
	}
	return names
}

// one runs a single check: its probe and, when it is due, its cure, and logs
// and reports what happened.
func (d Doctor) one(ctx context.Context, check DoctorCheck, dryRun bool) (DoctorResult, error) {
	name := check.Name()
	verdict, reason, late, early := d.firstProbe(ctx, check)
	if verdict == DoctorCannotTell && !early && d.retriable(reason) {
		if v, r, l, again := d.probeAgain(ctx, check); again {
			verdict, reason, late = v, r, l
		}
	}
	if late {
		return DoctorResult{Check: name, Verdict: "cannot-tell", Reason: reason}, nil
	}

	switch verdict {
	case DoctorOK:
		return d.ok(ctx, name, reason, dryRun)

	case DoctorCannotTell:
		return d.cannotTell(ctx, name, reason, dryRun)
	}

	result, err := d.faulty(ctx, check, reason, dryRun)
	if result.Faulty {
		result.Found = reason
	}
	return result, err
}

// passingWords are what a cannot-tell reason holds when what stopped the probe
// may be gone at the next try, and was not anything it found: a clock that cut
// it (the beads server's read, a killed command, a context's deadline, the
// over-budget reasons of probe), and a call whose connection to systemd's user
// bus was dropped (mw-gq6.2323). "Failed to connect to bus" is not one: it says
// there is no user manager to ask.
var passingWords = []string{
	"i/o timeout", "signal: killed", "context deadline exceeded", "took over ",
	"Transport endpoint is not connected",
}

// retriable is whether a cannot-tell with this reason is a passing fault the
// probe is made again for, and there is the time for it: RetryWait is set, and
// the run's budget has more than that left. A reason that says the run's own
// budget is spent is never made again.
func (d Doctor) retriable(reason string) bool {
	if d.RetryWait <= 0 || d.runSpent() {
		return false
	}
	if d.RunBudget > 0 && d.RunBudget-d.now().Sub(d.began) <= d.RetryWait {
		return false
	}
	if reason == d.overRunBudget() {
		return false
	}
	for _, word := range passingWords {
		if strings.Contains(reason, word) {
			return true
		}
	}
	return false
}

// probeAgain waits RetryWait and probes check once more; again is false when
// ctx ended in the wait, or the run's budget was spent by it, and the first
// answer stands.
func (d Doctor) probeAgain(ctx context.Context, check DoctorCheck) (verdict Verdict, reason string, late, again bool) {
	if d.Sleep != nil {
		d.Sleep(ctx, d.RetryWait)
	} else {
		timer := time.NewTimer(d.RetryWait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
		}
	}
	if ctx.Err() != nil || d.runSpent() {
		return verdict, reason, late, false
	}
	verdict, reason, late = d.probe(ctx, check)
	return verdict, reason, late, true
}

// runSpent is whether RunBudget, counted from when Run began, is used up.
func (d Doctor) runSpent() bool {
	return d.RunBudget > 0 && d.now().Sub(d.began) >= d.RunBudget
}

// limit is how long one read may take from now: CheckBudget, or what is left of
// RunBudget when that is less (byRun then says so). Zero is no limit.
func (d Doctor) limit() (limit time.Duration, byRun bool) {
	limit = d.CheckBudget
	if d.RunBudget > 0 {
		if left := d.RunBudget - d.now().Sub(d.began); limit <= 0 || left < limit {
			return left, true
		}
	}
	return limit, false
}

// probe runs check's Probe within CheckBudget (or the longer one a
// DoctorLongProbe asks for) and what is left of RunBudget. A probe still
// running at the limit is left behind (late), with the reason to say; it is a
// read, and the run is a process that ends, so what it holds is let go with it.
func (d Doctor) probe(ctx context.Context, check DoctorCheck) (verdict Verdict, reason string, late bool) {
	limit, byRun := d.limit()
	if long, ok := check.(DoctorLongProbe); ok && d.CheckBudget > 0 && long.ProbeBudget() > limit && !byRun {
		limit = long.ProbeBudget()
		if d.RunBudget > 0 {
			if left := d.RunBudget - d.now().Sub(d.began); left < limit {
				limit, byRun = left, true
			}
		}
	}
	if limit <= 0 {
		verdict, reason = check.Probe(ctx)
		return verdict, reason, false
	}
	budget, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	type answer struct {
		verdict Verdict
		reason  string
	}
	done := make(chan answer, 1)
	go func() {
		v, r := check.Probe(budget)
		done <- answer{v, r}
	}()
	select {
	case a := <-done:
		return a.verdict, a.reason, false
	case <-budget.Done():
		if ctx.Err() != nil {
			a := <-done
			return a.verdict, a.reason, false
		}
		return DoctorCannotTell, d.overLimit(byRun), true
	}
}

// overLimit is the reason of a read that took longer than its limit.
func (d Doctor) overLimit(byRun bool) string {
	if byRun {
		return d.overRunBudget()
	}
	return d.overBudget()
}

// overRunBudget is the reason of a read that RunBudget has no time left for.
func (d Doctor) overRunBudget() string {
	return "took over " + strconv.FormatFloat(d.RunBudget.Seconds(), 'f', -1, 64) + "s: the run's budget is spent"
}

// stepLeft is how long a step may still take: what is left of RunBudget plus
// StepBudget, counted from when Run began. It says no when there is no end.
func (d Doctor) stepLeft() (left time.Duration, bounded bool) {
	if d.RunBudget <= 0 || d.StepBudget <= 0 {
		return 0, false
	}
	return d.RunBudget + d.StepBudget - d.now().Sub(d.began), true
}

// overRunEnd is the reason of a step the end of the run has no time left for.
func (d Doctor) overRunEnd() string {
	return "took over " + strconv.FormatFloat((d.RunBudget+d.StepBudget).Seconds(), 'f', -1, 64) + "s: the run's budget is spent"
}

// step runs fn, one of the run's own steps (a cure, a note, the verdict), within
// what is left of the run's end. A step not begun because the end has passed, or
// still running at it, is left behind (cut), with the reason to say; like a
// probe it is a call, and the run is a process that ends, so what it holds is
// let go with it (mw-gq6.1330).
func (d Doctor) step(ctx context.Context, fn func(context.Context) error) (err error, cut bool) {
	left, bounded := d.stepLeft()
	if !bounded {
		return fn(ctx), false
	}
	if left <= 0 {
		return errors.New(d.overRunEnd()), true
	}
	return d.within(ctx, left, fn, d.overRunEnd())
}

// within runs fn within limit, saying over and cut when it is still running at
// the limit; a ctx that ends first is fn's own to answer.
func (d Doctor) within(ctx context.Context, limit time.Duration, fn func(context.Context) error, over string) (err error, cut bool) {
	budget, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(budget) }()
	select {
	case err := <-done:
		return err, false
	case <-budget.Done():
		if ctx.Err() != nil {
			return <-done, false
		}
		return errors.New(over), true
	}
}

// overBudget is the reason of a read that took longer than CheckBudget.
func (d Doctor) overBudget() string {
	reason := "took over " + strconv.FormatFloat(d.CheckBudget.Seconds(), 'f', -1, 64) + "s"
	if d.Load != nil {
		if load := d.Load(); load != "" {
			reason += " at load " + load
		}
	}
	return reason
}

// dampers reads the DAMPERS counts within the same limit probe holds a check to.
func (d Doctor) dampers(ctx context.Context) (DampersReport, error) {
	limit, byRun := d.limit()
	if byRun && limit <= 0 {
		return DampersReport{}, errors.New(d.overRunBudget())
	}
	if limit <= 0 {
		return d.Dampers.DamperCounts(ctx)
	}
	budget, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	type answer struct {
		report DampersReport
		err    error
	}
	done := make(chan answer, 1)
	go func() {
		r, err := d.Dampers.DamperCounts(budget)
		done <- answer{r, err}
	}()
	select {
	case a := <-done:
		return a.report, a.err
	case <-budget.Done():
		if ctx.Err() != nil {
			a := <-done
			return a.report, a.err
		}
		return DampersReport{}, errors.New(d.overLimit(byRun))
	}
}

// ok is the DoctorOK half of one. A plain ok, with no reason, is logged and
// its note cleared every run, as it always has been: cheap, and a reader of
// the log can trust that a check's silence since its last "ok" line means
// nothing has run since. An ok with a reason — a check explaining why there
// is nothing to do — is said once: it is logged and its note cleared only the
// first time, or again if the reason changes (a number that moves on its own
// is no change, sameReasonOnce), and the reason said is
// remembered in the check's own episode so a later run with nothing new to
// say costs neither a log line nor a kv write.
func (d Doctor) ok(ctx context.Context, name, reason string, dryRun bool) (DoctorResult, error) {
	result := DoctorResult{Check: name, Verdict: "ok", Reason: reason}
	if dryRun {
		return result, nil
	}

	if reason == "" {
		if err := d.held(ctx, func(ctx context.Context) error { return d.State.Reset(ctx, name) }); err != nil {
			return DoctorResult{}, fmt.Errorf("resetting %s's doctor state: %w", name, err)
		}
		if err := d.append(ctx, result); err != nil {
			return DoctorResult{}, err
		}
		d.clearNote(ctx, name)
		return result, nil
	}

	episode, err := d.load(ctx, name)
	if err != nil {
		return DoctorResult{}, fmt.Errorf("reading %s's doctor state: %w", name, err)
	}
	if sameReasonOnce(episode.LastOKReason, reason) {
		return result, nil
	}

	if err := d.append(ctx, result); err != nil {
		return DoctorResult{}, err
	}
	d.clearNote(ctx, name)
	if err := d.save(ctx, name, DoctorEpisode{LastOKReason: reason}); err != nil {
		return DoctorResult{}, fmt.Errorf("saving %s's doctor state: %w", name, err)
	}
	return result, nil
}

// cannotTell is the DoctorCannotTell half of one, said once the same way an
// ok-with-reason is: logged and noted only the first time, or again once the
// reason changes. A repeat of the same reason costs neither a log line nor a
// kv write, and leaves a note already written for it in place, unrewritten; a
// reason that differs only by a number standing on its own is a repeat
// (sameReasonOnce).
func (d Doctor) cannotTell(ctx context.Context, name, reason string, dryRun bool) (DoctorResult, error) {
	result := DoctorResult{Check: name, Verdict: "cannot-tell", Reason: reason}
	if dryRun {
		return result, nil
	}

	episode, err := d.load(ctx, name)
	if err != nil {
		return DoctorResult{}, fmt.Errorf("reading %s's doctor state: %w", name, err)
	}
	if sameReasonOnce(episode.LastCannotTellReason, reason) {
		return result, nil
	}

	if err := d.append(ctx, result); err != nil {
		return DoctorResult{}, err
	}
	d.writeNote(ctx, name, result)
	episode.LastCannotTellReason = reason
	if err := d.save(ctx, name, episode); err != nil {
		return DoctorResult{}, fmt.Errorf("saving %s's doctor state: %w", name, err)
	}
	return result, nil
}

// sameReasonOnce is whether two reasons of a check, cannot-tell or ok, are one
// to say once: equal, or equal but for a number that stands on its own ("over
// 10 minutes", "3 behind", "4096 bytes") or a duration as Clock writes it ("5m",
// "1h05m", "8s"), which a check's reason may carry and which moves with the
// clock or a count while nothing else does (mw-gq6.1231, mw-gq6.1239). A number
// that is part of a word, an id or a time (cloud1, mw-gq6.50, 00:10:34) is
// kept, so a reason naming another story or host is still said.
func sameReasonOnce(last, now string) bool {
	return last == now || (last != "" && withoutMovingNumbers(last) == withoutMovingNumbers(now))
}

// withoutMovingNumbers is s with each run of digits that touches no letter,
// '.', '-', '_', ':' or '/' either side, and each duration of digits and h, m
// or s units ("1h05m") that touches none either side, replaced by '#'.
func withoutMovingNumbers(s string) string {
	joins := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
			strings.IndexByte(".-_:/@", b) >= 0
	}
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] < '0' || s[i] > '9' {
			out.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		// A duration: digits then a unit, once or more ("12m", "1h05m").
		if k := durationEnd(s, i); k > j {
			j = k
		}
		if (i > 0 && joins(s[i-1])) || (j < len(s) && joins(s[j])) {
			out.WriteString(s[i:j])
		} else {
			out.WriteByte('#')
		}
		i = j
	}
	return out.String()
}

// durationEnd is where a duration as Clock writes it ("12m", "1h05m", "8s")
// starting at s[i] ends, or i when there is none there.
func durationEnd(s string, i int) int {
	end := i
	for j := i; j < len(s); {
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k == j || k >= len(s) || (s[k] != 'h' && s[k] != 'm' && s[k] != 's') {
			break
		}
		j = k + 1
		end = j
	}
	return end
}

// faulty is the DoctorFaulty half of one: decide, from the check's damper and
// what its episode remembers, whether this fault is cured, damped, or, in a
// dry run, would be either.
//
// WayBack is read fresh for each outcome rather than once up front: a damped
// or dry-run report never runs Cure, so it reads whatever WayBack can say
// before any cure; a cured report reads it only after Cure has run, so a
// check whose way back names what the cure actually did — a vault-dirty
// commit's own hash, say — can report that rather than a guess.
func (d Doctor) faulty(ctx context.Context, check DoctorCheck, reason string, dryRun bool) (DoctorResult, error) {
	name := check.Name()

	episode, err := d.load(ctx, name)
	if err != nil {
		return DoctorResult{}, fmt.Errorf("reading %s's doctor state: %w", name, err)
	}
	wait, capPerEpisode := check.Damper()
	capped := capPerEpisode > 0 && episode.Cures >= capPerEpisode
	cooling := !episode.LastCure.IsZero() && d.now().Sub(episode.LastCure) < wait
	damped := capped || cooling

	if damped {
		result := DoctorResult{Check: name, Verdict: "damped", Reason: reason, WayBack: check.WayBack(), Faulty: true}
		// Held only by the minimum wait after a cure that worked: logged, but
		// no one's to look at.
		if quiet, ok := check.(DoctorCoolingQuiet); ok && quiet.QuietWhileCooling() && !capped && !episode.LastCureFailed {
			result.Faulty = false
		}
		if !dryRun {
			if err := d.append(ctx, result); err != nil {
				return DoctorResult{}, err
			}
			// Only the cap ending an episode is a person's to look at: the
			// ordinary cooldown between two cures is expected, and passes on
			// its own.
			if capped && !episode.DampedNoted {
				if d.writeNote(ctx, name, result) {
					episode.DampedNoted = true
					if err := d.save(ctx, name, episode); err != nil {
						return DoctorResult{}, fmt.Errorf("saving %s's doctor state: %w", name, err)
					}
				}
			}
		}
		return result, nil
	}

	if dryRun {
		return DoctorResult{Check: name, Verdict: "would-cure", Reason: reason, WayBack: check.WayBack()}, nil
	}

	d.beforeCure(name)
	cureErr, cut := d.step(ctx, check.Cure)
	if cut {
		cureErr = fmt.Errorf("the cure %w", cureErr)
	}
	episode.Cures++
	episode.LastCure = d.now()
	episode.LastCureFailed = cureErr != nil
	if episode.FirstFaulty.IsZero() {
		episode.FirstFaulty = d.now()
	}
	if ends, ok := check.(DoctorCureEndsEpisode); ok && cureErr == nil && ends.CureEndedEpisode() {
		// The fault is put right: its episode ends here, keeping only when
		// this cure ran, for the wait before the next.
		episode.Cures, episode.FirstFaulty, episode.DampedNoted = 0, time.Time{}, false
	}
	if err := d.save(ctx, name, episode); err != nil {
		return DoctorResult{}, fmt.Errorf("saving %s's doctor state: %w", name, err)
	}

	if cureErr != nil {
		result := DoctorResult{Check: name, Verdict: "cure-failed", Reason: cureErr.Error(), Faulty: true}
		if err := d.append(ctx, result); err != nil {
			return DoctorResult{}, err
		}
		// The first failed cure of an episode is not yet a person's to look
		// at: the damper gives it another try first. The second is.
		if episode.Cures >= 2 {
			d.writeNote(ctx, name, result)
		}
		return result, nil
	}

	result := DoctorResult{Check: name, Verdict: "cured", Reason: reason, WayBack: check.WayBack()}
	if stands, ok := check.(DoctorStandsAfterCure); ok && stands.CureLeavesFault() {
		// The cure told somebody and changed nothing, so the fault is still
		// there: the result says faulty, never cured (mw-6ww.185.21).
		result.Verdict, result.Standing, result.Found = "faulty", true, reason
	}
	if err := d.append(ctx, result); err != nil {
		return DoctorResult{}, err
	}
	return result, nil
}

// append writes one result to the log, dated.
func (d Doctor) append(ctx context.Context, result DoctorResult) error {
	dated := d.now().UTC().Format(time.RFC3339) + " " + result.line()
	if d.logCut != nil && *d.logCut {
		return fmt.Errorf("appending to the doctor log: %s", d.overRunEnd())
	}
	err, cut := d.heldCut(ctx, func(ctx context.Context) error { return d.Log.Append(ctx, dated) })
	if cut && d.logCut != nil {
		*d.logCut = true
	}
	if err != nil {
		return fmt.Errorf("appending to the doctor log: %w", err)
	}
	return nil
}

// load reads a check's episode, held to the run's end (mw-gq6.1364).
func (d Doctor) load(ctx context.Context, name string) (episode DoctorEpisode, err error) {
	err = d.held(ctx, func(ctx context.Context) (err error) {
		episode, err = d.State.Load(ctx, name)
		return err
	})
	return episode, err
}

// save keeps a check's episode, held to the run's end (mw-gq6.1364).
func (d Doctor) save(ctx context.Context, name string, episode DoctorEpisode) error {
	return d.held(ctx, func(ctx context.Context) error { return d.State.Save(ctx, name, episode) })
}

// held runs fn, a call of the doctor's own state or log, within the run's end.
func (d Doctor) held(ctx context.Context, fn func(context.Context) error) error {
	err, _ := d.heldCut(ctx, fn)
	return err
}

// heldCut is held that says too whether fn was left behind. What these calls
// record is about what the steps did, so one made after a cut step has the end
// to itself: it is given StepBudget when less of it is left, and the run ends
// by that, not by systemd's timeout.
func (d Doctor) heldCut(ctx context.Context, fn func(context.Context) error) (err error, cut bool) {
	left, bounded := d.stepLeft()
	if !bounded {
		return fn(ctx), false
	}
	if left < d.StepBudget {
		left = d.StepBudget
	}
	return d.within(ctx, left, fn, d.overRunEnd())
}

// writeNote sets a check's own note to this result, dated, with its last
// DoctorNoteLogLines lines from the log beside it. The doctor may be
// offline: a write that fails is logged as note-failed, and the run goes on
// unchanged — the exit status is decided already, by the result's own
// Faulty, not by whether the note got written. The next run retries. It says
// whether the note is written, or there is nowhere to write one.
func (d Doctor) writeNote(ctx context.Context, check string, result DoctorResult) bool {
	if d.Notes == nil {
		return true
	}
	value := d.now().UTC().Format(time.RFC3339) + " " + result.Verdict
	if result.Reason != "" {
		value += " " + result.Reason
	}
	value += " | last log lines: " + strings.Join(d.checkLogLines(ctx, check), " | ")
	if err, _ := d.step(ctx, func(ctx context.Context) error {
		return d.Notes.SetNote(ctx, DoctorNoteKey(d.Host, check), value)
	}); err != nil {
		_ = d.append(ctx, DoctorResult{Check: check, Verdict: "note-failed", Reason: oneLine(err.Error())})
		return false
	}
	if d.noted != nil {
		d.noted.held[DoctorNoteKey(d.Host, check)] = true
	}
	return true
}

// clearNote takes back a check's own note, now that its probe says ok. A
// clear that fails is logged as note-failed the same way a write is.
func (d Doctor) clearNote(ctx context.Context, check string) {
	if d.Notes == nil {
		return
	}
	key := DoctorNoteKey(d.Host, check)
	if d.noted != nil && !d.noted.held[key] {
		return
	}
	if err, _ := d.step(ctx, func(ctx context.Context) error { return d.Notes.ClearNote(ctx, key) }); err != nil {
		_ = d.append(ctx, DoctorResult{Check: check, Verdict: "note-failed", Reason: oneLine(err.Error())})
		return
	}
	if d.noted != nil {
		delete(d.noted.held, key)
	}
}

// readNoted lists this host's doctor notes in one read, or says nil when there
// is none to list or the listing fails, and every ok check then clears its note
// as it always did.
func (d Doctor) readNoted(ctx context.Context) *notedKeys {
	if d.Notes == nil {
		return nil
	}
	// The listing is read before the checks, so it is held to a check's budget,
	// and not to the run's end, which the checks may need.
	var found map[string]string
	read := func(ctx context.Context) (err error) {
		found, err = d.Notes.NotesWithPrefix(ctx, DoctorNoteKey(d.Host, ""))
		return err
	}
	if limit, byRun := d.limit(); limit > 0 {
		if err, cut := d.within(ctx, limit, read, d.overLimit(byRun)); err != nil || cut {
			return nil
		}
	} else if byRun || read(ctx) != nil {
		return nil
	}
	noted := &notedKeys{held: make(map[string]bool, len(found))}
	for key := range found {
		noted.held[key] = true
	}
	return noted
}

// checkLogLines is this check's own last DoctorNoteLogLines lines out of the
// log, oldest first; none of them, on a log Read cannot answer, is not a
// failure — the note is written with what there is.
func (d Doctor) checkLogLines(ctx context.Context, check string) []string {
	if d.logCut != nil && *d.logCut {
		return nil
	}
	var lines []string
	err, cut := d.heldCut(ctx, func(ctx context.Context) (err error) {
		lines, err = d.Log.Read(ctx)
		return err
	})
	if cut && d.logCut != nil {
		*d.logCut = true
	}
	if err != nil {
		return nil
	}
	var matched []string
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == check {
			matched = append(matched, line)
		}
	}
	if len(matched) > DoctorNoteLogLines {
		matched = matched[len(matched)-DoctorNoteLogLines:]
	}
	return matched
}

// DoctorVerdictKey is where a host leaves what its last whole doctor run found,
// for the other hosts to read: DoctorVerdictKey("laptop") == "host.laptop.doctor".
func DoctorVerdictKey(host string) string { return "host." + host + ".doctor" }

// DoctorVerdictRefresh is how often a run says again a verdict it has already
// left, so the note's time shows the doctor is still running; a verdict that
// changes is left at once. DoctorVerdictStale is how old a verdict may be
// before the home calls it stale rather than believes it.
const (
	DoctorVerdictRefresh = 6 * time.Hour
	DoctorVerdictStale   = 24 * time.Hour
)

// DoctorVerdictNotes is the part of the tracker's notes a run leaves its
// verdict through.
type DoctorVerdictNotes interface {
	Note(ctx context.Context, key string) (string, error)
	SetNote(ctx context.Context, key, value string) error
}

// DoctorFinding is one check a run left faulty and what its probe found.
type DoctorFinding struct{ Check, Reason string }

// DoctorVerdict is what a whole doctor run found, as it is left in the note:
// "<time> ok", or "<time> faulty <check>: <reason> || <check>: <reason>".
type DoctorVerdict struct {
	At     time.Time
	Faulty []DoctorFinding
}

const doctorFindingSep = " || "

// Note is the verdict as it is left in DoctorVerdictKey's note.
func (v DoctorVerdict) Note() string {
	at := v.At.UTC().Format(time.RFC3339)
	if len(v.Faulty) == 0 {
		return at + " ok"
	}
	parts := make([]string, len(v.Faulty))
	for i, f := range v.Faulty {
		parts[i] = f.Check + ": " + oneLine(f.Reason)
	}
	return at + " faulty " + strings.Join(parts, doctorFindingSep)
}

// ParseDoctorVerdict reads a note back, and says whether it could be read.
func ParseDoctorVerdict(note string) (DoctorVerdict, bool) {
	stamp, rest, _ := strings.Cut(strings.TrimSpace(note), " ")
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return DoctorVerdict{}, false
	}
	verdict := DoctorVerdict{At: at}
	if rest == "ok" {
		return verdict, true
	}
	body, found := strings.CutPrefix(rest, "faulty ")
	if !found {
		return DoctorVerdict{}, false
	}
	for _, part := range strings.Split(body, doctorFindingSep) {
		check, reason, found := strings.Cut(part, ": ")
		if !found || check == "" {
			return DoctorVerdict{}, false
		}
		verdict.Faulty = append(verdict.Faulty, DoctorFinding{Check: check, Reason: reason})
	}
	return verdict, true
}

// same says another verdict found the same, whatever time it was left at.
func (v DoctorVerdict) same(o DoctorVerdict) bool {
	return slices.Equal(v.Faulty, o.Faulty)
}

// leaveVerdict leaves what this whole run found for the other hosts. A verdict
// the note already holds is left alone until DoctorVerdictRefresh has passed.
// Best effort, like a check's own note: one that cannot be read or written is
// logged as note-failed and the run goes on.
func (d Doctor) leaveVerdict(ctx context.Context, report DoctorReport) {
	if d.Verdicts == nil {
		return
	}
	verdict := DoctorVerdict{At: d.now()}
	for _, result := range report.Results {
		if result.Faulty || result.Standing {
			verdict.Faulty = append(verdict.Faulty, DoctorFinding{Check: result.Check, Reason: oneLine(result.Found)})
		}
	}
	key := DoctorVerdictKey(d.Host)
	var kept string
	if err, _ := d.step(ctx, func(ctx context.Context) (err error) {
		kept, err = d.Verdicts.Note(ctx, key)
		return err
	}); err == nil {
		if held, ok := ParseDoctorVerdict(kept); ok && held.same(DoctorVerdict{Faulty: verdict.Faulty}) {
			if age := verdict.At.Sub(held.At); age >= 0 && age < DoctorVerdictRefresh {
				return
			}
		}
	}
	if err, _ := d.step(ctx, func(ctx context.Context) error {
		return d.Verdicts.SetNote(ctx, key, verdict.Note())
	}); err != nil {
		_ = d.append(ctx, DoctorResult{Check: "doctor", Verdict: "note-failed", Reason: oneLine(err.Error())})
	}
}

// now is the clock episodes and log lines are read and dated by.
func (d Doctor) now() time.Time {
	if d.Now == nil {
		//mw:realclock the default clock, when no Now is injected: the host's time
		return time.Now()
	}
	return d.Now()
}

// LicenceEntry is one collection of the licence map the postern backend
// prints for `postern rights --json`: whether a licence in it is the cockpit's
// or an app's (App names it; a comma joins more than one) and the routes a key
// holding it opens. Postern decides all of it; mw only reads it.
type LicenceEntry struct {
	Collection string   `json:"collection"`
	Kind       string   `json:"kind"`
	App        string   `json:"app"`
	Routes     []string `json:"routes"`
}

// ParseRightsJSON reads the output of `postern rights --json`:
// {"collections":[{"collection","kind","app","routes"}]}. Text that is not
// that map, or names no collection, or a kind other than cockpit and app, is
// refused: it is an older postern, or not postern, and nothing is guessed.
func ParseRightsJSON(data []byte) ([]LicenceEntry, error) {
	var doc struct {
		Collections []LicenceEntry `json:"collections"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("its output is not a licence map: %w", err)
	}
	if len(doc.Collections) == 0 {
		return nil, fmt.Errorf("its output names no collection")
	}
	for _, entry := range doc.Collections {
		if entry.Collection == "" || (entry.Kind != "cockpit" && entry.Kind != "app") {
			return nil, fmt.Errorf("its output has the collection %q of kind %q, which is neither cockpit nor app", entry.Collection, entry.Kind)
		}
	}
	return doc.Collections, nil
}

// LicenceReport is what mw doctor licences prints: a line per collection,
// then a warning for each thing not as it should be.
type LicenceReport struct {
	Lines    []string
	Warnings []string
}

// Faulty reports whether anything is warned of.
func (r LicenceReport) Faulty() bool { return len(r.Warnings) > 0 }

// String is the report as printed.
func (r LicenceReport) String() string {
	var b strings.Builder
	for _, line := range r.Lines {
		b.WriteString(line + "\n")
	}
	for _, warning := range r.Warnings {
		b.WriteString("WARNING: " + warning + "\n")
	}
	if !r.Faulty() {
		b.WriteString("ok: every licence collection opens what it should\n")
	}
	return b.String()
}

// ReportLicences judges the backend's licence map and changes nothing. It
// warns of what the map can show: a collection listed more than once (the
// backend lists its cockpit collections, then its app collections, so one in
// both is listed twice, as an app's) and a collection with more than one app.
func ReportLicences(entries []LicenceEntry) LicenceReport {
	var report LicenceReport
	var order []string
	first := map[string]LicenceEntry{}
	count := map[string]int{}
	for _, entry := range entries {
		if count[entry.Collection] == 0 {
			order = append(order, entry.Collection)
			first[entry.Collection] = entry
		}
		count[entry.Collection]++
	}
	for _, collection := range order {
		entry := first[collection]
		where := "cockpit"
		if entry.Kind == "app" {
			where = "app " + entry.App
		}
		report.Lines = append(report.Lines, fmt.Sprintf("%s -> %s: a key holding it opens %s", collection, where, strings.Join(entry.Routes, ", ")))
	}
	for _, collection := range order {
		entry := first[collection]
		apps := licenceList(entry.App)
		if count[collection] > 1 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"%s is a cockpit collection (POSTERN_COLLECTIONS) and is mapped to app %s (POSTERN_APPS): a key holding a licence in it, the Governor's cockpit key if he holds one there, is an app key only and loses the cockpit; drop the mapping or the collection",
				collection, strings.Join(apps, ", ")))
		}
		if len(apps) > 1 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"%s is mapped to two apps (%s) in POSTERN_APPS; one collection is one app's",
				collection, strings.Join(apps, " and ")))
		}
	}
	return report
}

func licenceList(value string) []string {
	var out []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// StaleLandingsAge is how old a landing directory is let grow before mw doctor
// names it: a landing is made and taken away inside one close-out, minutes
// long, so one a day old was left behind (mw-gq6.698).
const StaleLandingsAge = 24 * time.Hour

// LandingTrees is what StaleLandingsCheck asks of git and of the host to tell
// a landing worktree nothing is lost by removing from one that may hold
// someone's work.
type LandingTrees interface {
	// Spare says whether dir is a landing worktree whose removal loses nothing:
	// clean but for links into the rig's own checkout, every commit on its HEAD
	// that is not on the rig's main a merge that adds nothing of its own, and no
	// process running in it. When it is not, why says which.
	Spare(ctx context.Context, dir string) (spare bool, why string)
	// Remove takes the worktree dir away and tidies git's record of it. merges
	// says the merges its HEAD held that are not on main, each with its parents,
	// so that they can be made again; empty when its HEAD was on main.
	Remove(ctx context.Context, dir string) (merges string, err error)
}

// StaleLandingsCheck is the mw doctor check for the throwaway landing
// directories (LandingPrefix) older than StaleLandingsAge. A landing closes its
// own directory; one still here is one a close-out could not take away.
//
// A directory that Trees finds spare (clean but for links into the rig's own
// checkout, nothing on HEAD that is not on main but merges that add nothing,
// and no process in it) makes the probe faulty and the cure removes it, saying
// each path in the way back (mw-gq6.882, mw-gq6.2150). Any other is left alone and the probe is cannot-tell,
// naming each with its id and path and why it was left: git may still hold a
// record of it, so a person runs `git worktree remove --force <dir>` in the
// rig. With no Trees nothing is judged spare and nothing is removed.
type StaleLandingsCheck struct {
	// Dirs are the directories landings are made in: the home directory and the
	// directory each rig lives in. A directory that is not there, or named
	// twice, is read once or not at all.
	Dirs []string
	// Trees judges and removes a landing; nil removes nothing.
	Trees LandingTrees
	// Now is the clock; nil reads time.Now.
	Now func() time.Time

	removed []string
}

var _ DoctorCheck = (*StaleLandingsCheck)(nil)
var _ DoctorCoolingQuiet = (*StaleLandingsCheck)(nil)
var _ DoctorCureEndsEpisode = (*StaleLandingsCheck)(nil)

// Name implements DoctorCheck.
func (c *StaleLandingsCheck) Name() string { return "stale-landings" }

// staleLanding is one landing directory older than a day.
type staleLanding struct {
	id, path string
	spare    bool
	why      string
}

// find lists the landing directories older than a day, each judged by Trees.
func (c *StaleLandingsCheck) find(ctx context.Context) []staleLanding {
	now := c.now()
	var found []staleLanding
	seen := map[string]bool{}
	for _, dir := range c.Dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), LandingPrefix) {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			info, err := entry.Info()
			if err != nil || seen[path] || now.Sub(info.ModTime()) <= StaleLandingsAge {
				continue
			}
			seen[path] = true
			landing := staleLanding{id: strings.TrimPrefix(entry.Name(), LandingPrefix), path: path}
			if c.Trees != nil {
				landing.spare, landing.why = c.Trees.Spare(ctx, path)
			}
			found = append(found, landing)
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].path < found[j].path })
	return found
}

// Probe implements DoctorCheck: faulty, naming the directories the cure
// removes, when Trees finds any spare; cannot-tell, naming the rest, when
// there are any; ok otherwise. The reason holds no age, so that the same
// directories said again read the same and are said once.
func (c *StaleLandingsCheck) Probe(ctx context.Context) (Verdict, string) {
	var spare, kept []string
	for _, landing := range c.find(ctx) {
		if landing.spare {
			spare = append(spare, fmt.Sprintf("%s (%s)", landing.id, landing.path))
			continue
		}
		left := fmt.Sprintf("%s (%s)", landing.id, landing.path)
		if landing.why != "" {
			left = fmt.Sprintf("%s (%s, left in place: %s)", landing.id, landing.path, landing.why)
		}
		kept = append(kept, left)
	}
	if len(spare) > 0 {
		reason := fmt.Sprintf("%d landing directories older than a day, clean, holding nothing that is not on main and with no process in them, left by a close-out that could not take them away (id, path): %s",
			len(spare), strings.Join(spare, ", "))
		if len(kept) > 0 {
			reason += fmt.Sprintf("; %d more are left for a person: %s", len(kept), strings.Join(kept, ", "))
		}
		return DoctorFaulty, reason
	}
	if len(kept) == 0 {
		return DoctorOK, ""
	}
	return DoctorCannotTell, fmt.Sprintf("%d landing directories older than a day, left by a close-out that could not take them away (id, path): %s; remove one with `git worktree remove --force <path>` in its rig, then `git worktree prune`",
		len(kept), strings.Join(kept, ", "))
}

// Cure implements DoctorCheck: it takes away each landing directory Trees finds
// spare, and remembers each path for WayBack. A directory it cannot remove is
// named in the error; the rest are still removed.
func (c *StaleLandingsCheck) Cure(ctx context.Context) error {
	c.removed = nil
	var failed []string
	for _, landing := range c.find(ctx) {
		if !landing.spare {
			continue
		}
		merges, err := c.Trees.Remove(ctx, landing.path)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", landing.path, err))
			continue
		}
		removed := landing.path
		if merges != "" {
			removed += " (its HEAD was " + merges + ")"
		}
		c.removed = append(c.removed, removed)
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not remove %s", strings.Join(failed, "; "))
	}
	return nil
}

// Damper implements DoctorCheck.
func (c *StaleLandingsCheck) Damper() (time.Duration, int) { return 10 * time.Minute, 5 }

// QuietWhileCooling implements DoctorCoolingQuiet: a landing found stale again
// soon after a good cure is the next close-out's, not news.
func (c *StaleLandingsCheck) QuietWhileCooling() bool { return true }

// CureEndedEpisode implements DoctorCureEndsEpisode.
func (c *StaleLandingsCheck) CureEndedEpisode() bool { return true }

// WayBack implements DoctorCheck: what the last cure removed, by path. A
// landing is a detached copy of main's own commits, or of merges of them that
// add nothing, so nothing is lost; a person can make another with `git worktree
// add --detach <path> <commit>`, and a merge by merging its second parent there.
func (c *StaleLandingsCheck) WayBack() string {
	if len(c.removed) == 0 {
		return "nothing was changed"
	}
	return fmt.Sprintf("removed %s (clean, with nothing not on main but merges that add nothing: nothing in them was not already in the rig)", strings.Join(c.removed, ", "))
}

// NoSessionClaimsCheck is the mw doctor check that names the in-progress
// stories NoSessionClaim finds, each as STUCK with its id, who holds it and
// when its lease ran out (mw-gq6.877). Every host's dispatch gives such a claim
// back on its next tick unless its run state is a refusal or another that
// dispatch keeps (mw-gq6.941), so one still here says dispatch is not running,
// could not reach the beads, or is a kept claim.
//
// A claim this host holds itself, with no session of its name running here and
// its lease run out, is faulty and Cure gives it back at once, saying so on the
// story (mw-gq6.998): it was made outside a dispatch tick and never launched, so
// no later tick of this host is sure to look at it soon. A claim another host
// holds is only named, with the one command that frees the story at once. A
// claim whose run state says the work is done or refused (run=landed,
// run=blocked), or whose session could not be asked about, is left as it is.
type NoSessionClaimsCheck struct {
	// Claims lists the claims whose lease had run out by the time given: the
	// tracker's StaleClaims.
	Claims func(ctx context.Context, now time.Time) ([]StoryDetail, error)
	// Now is the clock; nil reads time.Now.
	Now func() time.Time
	// Host is this host; Sessions asks whether a session of a story's name runs
	// here, and Tracker is what a claim is read and given back with. Without
	// them nothing is ever cured and every stuck claim is only named.
	Host     string
	Sessions SessionStatuser
	Tracker  StuckClaimTracker
	// GiveWay reads the hosts' give-way notes: a claim held on a host whose note
	// stands is frozen, not stuck, and is passed over (mw-2891blf.3).
	GiveWay GiveWayReader

	given []string
}

// StuckClaimTracker is the part of the tracker NoSessionClaimsCheck gives a
// claim back with.
type StuckClaimTracker interface {
	ReclaimStory(ctx context.Context, id string) (bool, error)
	StoryState(ctx context.Context, id, dimension string) (string, error)
	CommentOnStory(ctx context.Context, id, text string) error
}

var _ DoctorCheck = (*NoSessionClaimsCheck)(nil)
var _ DoctorCureEndsEpisode = (*NoSessionClaimsCheck)(nil)

// Name implements DoctorCheck.
func (c *NoSessionClaimsCheck) Name() string { return "stuck-claims" }

// stuckClaim is a claim NoSessionClaimOf names, and whether this host gives it
// back itself.
type stuckClaim struct {
	detail StoryDetail
	own    bool
}

func (c *NoSessionClaimsCheck) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	//mw:realclock the default clock, when no Now is injected: the host's time
	return time.Now()
}

// find reads the stuck claims, each marked own when this host holds it with no
// session of its name here and no run state that keeps it.
func (c *NoSessionClaimsCheck) find(ctx context.Context) ([]stuckClaim, error) {
	now := c.now()
	stale, err := c.Claims(ctx, now)
	if err != nil {
		return nil, err
	}
	var found []stuckClaim
	for _, detail := range stale {
		if !NoSessionClaimOf(detail, now, c.Host) || c.GiveWay.Stands(ctx, claimedOn(detail), now) {
			continue
		}
		found = append(found, stuckClaim{detail: detail, own: c.givesBack(ctx, detail)})
	}
	return found, nil
}

// givesBack says whether the claim is this host's own and nothing keeps it:
// no session of its name running here (one that cannot be asked about is not
// known to be gone), and a run state that is empty or running.
func (c *NoSessionClaimsCheck) givesBack(ctx context.Context, detail StoryDetail) bool {
	if c.Sessions == nil || c.Tracker == nil || !OwnNoSessionClaim(detail, c.Host) {
		return false
	}
	id := detail.Story.ID
	if status, err := c.Sessions.Status(ctx, SessionName(id)); err != nil || status.Running() {
		return false
	}
	run, err := c.Tracker.StoryState(ctx, id, RunState)
	return err == nil && (run == "" || run == RunRunning)
}

// Probe implements DoctorCheck: faulty, naming each, for a claim this host
// holds itself with no session; otherwise cannot-tell, naming each stuck claim,
// when there are any; ok otherwise. A claim that cannot be read is cannot-tell
// too. The reason holds no age, so that the same claims said again read the
// same.
func (c *NoSessionClaimsCheck) Probe(ctx context.Context) (Verdict, string) {
	found, err := c.find(ctx)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the claims with no session could not be read: %v", err)
	}
	var own, others []string
	for _, claim := range found {
		detail := claim.detail
		if claim.own {
			own = append(own, fmt.Sprintf("%s (held by %s, lease ran out %s)",
				detail.Story.ID, detail.Assignee, detail.LeaseExpires.UTC().Format(LastSyncFormat)))
			continue
		}
		others = append(others, fmt.Sprintf("%s (held by %s, lease ran out %s; mw retry %s)",
			detail.Story.ID, detail.Assignee, detail.LeaseExpires.UTC().Format(LastSyncFormat), detail.Story.ID))
	}
	sort.Strings(own)
	sort.Strings(others)
	if len(own) > 0 {
		reason := fmt.Sprintf("%d in progress under this host's own claim with its lease run out and no session of its name here: %s",
			len(own), strings.Join(own, ", "))
		if len(others) > 0 {
			reason += fmt.Sprintf("; %d more are another host's or kept: %s", len(others), strings.Join(others, ", "))
		}
		return DoctorFaulty, reason
	}
	if len(others) == 0 {
		return DoctorOK, ""
	}
	return DoctorCannotTell, fmt.Sprintf("STUCK: %d in progress with an expired lease and no host or session named: %s",
		len(others), strings.Join(others, ", "))
}

// Cure implements DoctorCheck: it gives back each claim Probe calls this
// host's own, as the tracker's ReclaimStory does (which reads the lease itself,
// so a claim renewed since is kept), and comments on the story that it did and
// why. A claim that cannot be given back is named in the error; the rest are
// still given back.
func (c *NoSessionClaimsCheck) Cure(ctx context.Context) error {
	c.given = nil
	found, err := c.find(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, claim := range found {
		if !claim.own {
			continue
		}
		id := claim.detail.Story.ID
		reclaimed, err := c.Tracker.ReclaimStory(ctx, id)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if !reclaimed {
			continue
		}
		c.given = append(c.given, id)
		why := fmt.Sprintf("mw doctor on %s found %s claimed by %s, this host itself, with no session of its name here and its lease run out at %s with no heartbeat since "+
			"(a claim made outside a dispatch tick that never launched): the claim was given back so it is dispatched again.",
			c.Host, id, claim.detail.Assignee, claim.detail.LeaseExpires.UTC().Format(time.RFC3339))
		if err := c.Tracker.CommentOnStory(ctx, id, why); err != nil {
			failed = append(failed, fmt.Sprintf("%s: given back, but not commented on: %v", id, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not give back %s", strings.Join(failed, "; "))
	}
	return nil
}

// Damper implements DoctorCheck.
func (c *NoSessionClaimsCheck) Damper() (time.Duration, int) { return time.Hour, 1 }

// CureEndedEpisode implements DoctorCureEndsEpisode: a claim given back is put
// right, and the next stuck claim is a new episode, not this one's second cure.
func (c *NoSessionClaimsCheck) CureEndedEpisode() bool { return len(c.given) > 0 }

// WayBack implements DoctorCheck: what the last cure gave back. A story given
// back is open and ready, and the next dispatch starts it as a fresh attempt.
func (c *NoSessionClaimsCheck) WayBack() string {
	if len(c.given) == 0 {
		return "nothing was changed"
	}
	return fmt.Sprintf("gave back the claim on %s (its lease had run out and no session was working it; it is open and the next dispatch takes it)", strings.Join(c.given, ", "))
}

// PreviewServer is one preview server (`vite preview`, `npm run preview`) a
// host is running, as StrayPreviewsCheck is told of it.
type PreviewServer struct {
	Pid int
	// Port is the port it was told to serve on (--port); 0 when its command
	// line names none.
	Port int
	// Cwd is its working directory; CwdDeleted says the directory no longer
	// exists, so Cwd is where it was.
	Cwd        string
	CwdDeleted bool
	// Cmd is its command line, for the way back.
	Cmd string
}

// PreviewServers is what StrayPreviewsCheck asks of the host: which preview
// servers run, and to stop one.
type PreviewServers interface {
	// List says every preview server running on the host, whoever started it.
	List(ctx context.Context) ([]PreviewServer, error)
	// Stop ends the one process. A process already gone, or whose pid now
	// belongs to something that is not that preview server, is no error and is
	// left alone.
	Stop(ctx context.Context, server PreviewServer) error
}

// StrayPreviewsCheck is the mw doctor check for a preview server left running
// by a story that is over: one under a worktree directory (WorktreesDir) whose
// own directory is deleted, or whose story is closed. It holds its port until
// a later run, which hashes to the same port, cannot start (mw-i80dx.12).
//
// Two such servers were found on 2026-11-03, up since 11-01, and the run
// folders say how: each Builder's gate or spec run (Playwright's web server)
// started one from the worktree, its own command to stop it was refused, and
// the session ended (one at its turn cap) with it running, the process left to
// init. The landing then removed the worktree, or the story closed, and nothing
// ever stopped it.
//
// Only a server whose working directory is inside a worktree directory is
// ever named, and of those only one whose directory is deleted or whose story
// the tracker reads as closed: a preview of an open story, or of anything
// outside the worktree directories (the Governor's own, postern's), is not
// named and is never stopped. A story that cannot be read is left alone and
// said so. The cure stops each named pid, and no other; it reads the host
// afresh, so a second cure has nothing left to do.
type StrayPreviewsCheck struct {
	// WorktreeDirs are the directories story worktrees are made in, one per rig
	// (the WorktreesDir beside each). A directory named twice is read once.
	WorktreeDirs []string
	// Servers lists and stops the host's preview servers.
	Servers PreviewServers
	// StoryClosed says whether the story is closed in the tracker.
	StoryClosed func(ctx context.Context, id string) (bool, error)

	stopped []string
}

var _ DoctorCheck = (*StrayPreviewsCheck)(nil)
var _ DoctorCureEndsEpisode = (*StrayPreviewsCheck)(nil)

// Name implements DoctorCheck.
func (c *StrayPreviewsCheck) Name() string { return "stray-previews" }

// strayPreview is a preview server StrayPreviewsCheck names, with its story.
type strayPreview struct {
	server PreviewServer
	story  string
	why    string
}

// storyOf says which story's worktree the directory dir is, or is inside:
// the first element beneath a worktree directory. ok is false for a directory
// outside them all, or the worktree directory itself.
func (c *StrayPreviewsCheck) storyOf(dir string) (string, bool) {
	dir = filepath.Clean(dir)
	for _, root := range c.WorktreeDirs {
		rel, err := filepath.Rel(filepath.Clean(root), dir)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return strings.SplitN(rel, string(filepath.Separator), 2)[0], true
	}
	return "", false
}

// isRunTree says whether name, the first element beneath a worktree directory,
// is the throwaway worktree of a suite, a spec recheck or a timing run (named
// for the kind of run and the rig, SuiteTreePrefix and the like) and so no
// story's. The merge slot and its queue sit there too but are files, which no
// server runs in; a landing is made beside the rig, not here.
func isRunTree(name string) bool {
	for _, prefix := range []string{SuiteTreePrefix, ShadowTreePrefix, RecheckTreePrefix, TimingTreePrefix} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// find reads the host's preview servers and judges each: the strays, and the
// stories that had to be left because the tracker could not be read.
func (c *StrayPreviewsCheck) find(ctx context.Context) (strays []strayPreview, unread []string, err error) {
	servers, err := c.Servers.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	closed := map[string]bool{}
	failed := map[string]bool{}
	for _, server := range servers {
		story, ok := c.storyOf(server.Cwd)
		if !ok {
			continue
		}
		if server.CwdDeleted {
			strays = append(strays, strayPreview{server: server, story: story, why: "worktree deleted"})
			continue
		}
		if isRunTree(story) {
			// A suite's, a recheck's or a timing run's own worktree: no story, so
			// nothing for the tracker to say; its preview is the run's.
			continue
		}
		if failed[story] {
			continue
		}
		isClosed, seen := closed[story]
		if !seen {
			var readErr error
			if c.StoryClosed != nil {
				isClosed, readErr = c.StoryClosed(ctx, story)
			} else {
				readErr = errors.New("no way to read the story")
			}
			if readErr != nil {
				failed[story] = true
				unread = append(unread, fmt.Sprintf("%s (%v)", story, readErr))
				continue
			}
			closed[story] = isClosed
		}
		if isClosed {
			strays = append(strays, strayPreview{server: server, story: story, why: "story closed"})
		}
	}
	sort.Slice(strays, func(i, j int) bool { return strays[i].server.Pid < strays[j].server.Pid })
	sort.Strings(unread)
	return strays, unread, nil
}

// label says one stray as pid, port, story and why.
func (s strayPreview) label() string {
	port := "no port named"
	if s.server.Port > 0 {
		port = fmt.Sprintf("port %d", s.server.Port)
	}
	return fmt.Sprintf("pid %d (%s, story %s, %s)", s.server.Pid, port, s.story, s.why)
}

// Probe implements DoctorCheck: faulty, naming each stray with its pid, port
// and story, when there are any; cannot-tell when the servers or a story could
// not be read and nothing else is stray; ok otherwise. The reason holds no age,
// so that the same servers said again read the same.
func (c *StrayPreviewsCheck) Probe(ctx context.Context) (Verdict, string) {
	strays, unread, err := c.find(ctx)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the host's preview servers could not be read: %v", err)
	}
	if len(strays) > 0 {
		labels := make([]string, len(strays))
		for i, stray := range strays {
			labels[i] = stray.label()
		}
		reason := fmt.Sprintf("%d preview servers left running by a closed story or a deleted worktree, each holding its port: %s",
			len(strays), strings.Join(labels, ", "))
		if len(unread) > 0 {
			reason += fmt.Sprintf("; left alone, story not read: %s", strings.Join(unread, ", "))
		}
		return DoctorFaulty, reason
	}
	if len(unread) > 0 {
		return DoctorCannotTell, fmt.Sprintf("preview servers run under worktrees of stories that could not be read, so none is judged: %s", strings.Join(unread, ", "))
	}
	return DoctorOK, ""
}

// Cure implements DoctorCheck: it stops each stray preview server found now,
// by pid, and remembers each for WayBack. One it cannot stop is named in the
// error; the rest are still stopped.
func (c *StrayPreviewsCheck) Cure(ctx context.Context) error {
	c.stopped = nil
	strays, _, err := c.find(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, stray := range strays {
		if err := c.Servers.Stop(ctx, stray.server); err != nil {
			failed = append(failed, fmt.Sprintf("pid %d: %v", stray.server.Pid, err))
			continue
		}
		c.stopped = append(c.stopped, fmt.Sprintf("%s: %s", stray.label(), stray.server.Cmd))
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not stop %s", strings.Join(failed, "; "))
	}
	return nil
}

// Damper implements DoctorCheck.
func (c *StrayPreviewsCheck) Damper() (time.Duration, int) { return 10 * time.Minute, 5 }

// CureEndedEpisode implements DoctorCureEndsEpisode: a stop that returned no
// error put the fault right, and the next Builder's leftover is a new one.
func (c *StrayPreviewsCheck) CureEndedEpisode() bool { return true }

// WayBack implements DoctorCheck: what the last cure stopped, with each
// command line. A preview server holds nothing but a port and is made again
// by its command, run in the story's worktree when there is one.
func (c *StrayPreviewsCheck) WayBack() string {
	if len(c.stopped) == 0 {
		return "nothing was changed"
	}
	return fmt.Sprintf("stopped %s (a preview server keeps no state; run the command again in the worktree if one is wanted)", strings.Join(c.stopped, "; "))
}

// RigKindsName is what the check is called: in the log, and on the command line
// as `mw doctor rig-kinds`.
const RigKindsName = "rig-kinds"

// RigKindsCheck is the mw doctor check that every rig of the vault's rigs list
// has kinds in the common-errors register's kinds file (mw-gq6.751). A rig with
// none is checked against no class, and `mw errors add` for a find in it needs
// --kinds by hand. It only warns (cannot-tell): it has nothing to cure, since
// what a rig is is a person's to say with `mw errors kinds <rig> <kind>...`.
type RigKindsCheck struct {
	// Register is the common-errors register, read as Errors reads it, of Seat.
	Register ErrorFiles
	Seat     string
	// Rigs lists the rigs of the vault, by name.
	Rigs func(ctx context.Context) ([]string, error)
}

var _ DoctorCheck = (*RigKindsCheck)(nil)

// Name implements DoctorCheck.
func (c *RigKindsCheck) Name() string { return RigKindsName }

// Probe implements DoctorCheck: ok when every rig has at least one kind;
// cannot-tell naming each rig that has none, or when the rigs or the kinds
// file cannot be read.
func (c *RigKindsCheck) Probe(ctx context.Context) (Verdict, string) {
	rigs, err := c.Rigs(ctx)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the vault's rigs could not be listed: %v", err)
	}
	_, text, err := c.Register.ReadErrorRegister(ctx, c.Seat)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the common-errors register could not be read: %v", err)
	}
	kinds, err := ParseRigKinds(text)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the register's %s could not be read: %v", ErrorKindsFile, err)
	}
	var lacking []string
	for _, rig := range rigs {
		if len(kinds[rig]) == 0 {
			lacking = append(lacking, rig)
		}
	}
	if len(lacking) == 0 {
		return DoctorOK, ""
	}
	sort.Strings(lacking)
	return DoctorCannotTell, fmt.Sprintf("%d rigs have no kinds in the common-errors register's %s, so no class is checked in them and mw errors add needs --kinds by hand: %s; give one its kinds with `mw errors kinds <rig> <kind>...`",
		len(lacking), ErrorKindsFile, strings.Join(lacking, ", "))
}

// Cure implements DoctorCheck: there is none, since Probe never says faulty.
func (c *RigKindsCheck) Cure(context.Context) error { return nil }

// CureLeavesFault implements DoctorStandsAfterCure: the cure does nothing, so a
// rig with no kinds stands after it, reported faulty, never cured
// (mw-6ww.185.36).
func (c *RigKindsCheck) CureLeavesFault() bool { return true }

// Damper implements DoctorCheck.
func (c *RigKindsCheck) Damper() (time.Duration, int) { return time.Hour, 1 }

// WayBack implements DoctorCheck.
func (c *RigKindsCheck) WayBack() string { return "nothing was changed" }

// RigOriginsName is what the check is called: in the log, and on the command
// line as `mw doctor rig-origins`.
const RigOriginsName = "rig-origins"

// RigOriginsCheck is the mw doctor check that every rig checkout on this host
// reaches its origin the same way (mw-gq6.746): a rig seeded with a git@github.com
// origin on a host whose rigs all use https has no access there, and its landings
// and fetches fail. It is faulty naming each rig whose origin's scheme is not the
// one most of the host's rigs use, or every scheme when none holds a majority.
// It has no cure: the origin is what a person says it is, so Cure only says
// what to run.
type RigOriginsCheck struct {
	// Origins lists the origin url of each rig checkout on this host, by rig
	// name; a rig with no origin is left out.
	Origins func(ctx context.Context) (map[string]string, error)
	// Rewritten, when set, lists the url a checkout stores for each rig whose
	// host rewrites it to another (url.<base>.insteadOf); Origins holds the
	// effective url, which is the one judged. A report line names the stored
	// url only for such a rig. Nil reads none.
	Rewritten func(ctx context.Context) (map[string]string, error)
}

var _ DoctorCheck = (*RigOriginsCheck)(nil)

// Name implements DoctorCheck.
func (c *RigOriginsCheck) Name() string { return RigOriginsName }

// OriginScheme is how a git origin url is reached: "https", "http", "git",
// "file" (a path or file:// url), "ssh" (git@host:path or ssh://), or the
// url's own scheme.
func OriginScheme(url string) string {
	url = strings.TrimSpace(url)
	if i := strings.Index(url, "://"); i > 0 {
		return strings.ToLower(url[:i])
	}
	if strings.HasPrefix(url, "/") || strings.HasPrefix(url, ".") {
		return "file"
	}
	if strings.Contains(url, "@") && strings.Contains(url, ":") {
		return "ssh"
	}
	return "file"
}

// HTTPSOrigin is the https url of the same github.com repository as an ssh
// one (git@github.com:o/r.git or ssh://git@github.com/o/r.git), and false for
// any other url.
func HTTPSOrigin(url string) (string, bool) {
	url = strings.TrimSpace(url)
	for _, prefix := range []string{"git@github.com:", "ssh://git@github.com/", "ssh://github.com/"} {
		if path, ok := strings.CutPrefix(url, prefix); ok && strings.Count(path, "/") == 1 {
			if !strings.HasSuffix(path, ".git") {
				path += ".git"
			}
			return "https://github.com/" + path, true
		}
	}
	return "", false
}

// Probe implements DoctorCheck: ok when every rig's origin has one scheme (or
// there is at most one rig); faulty naming the rigs off the host's scheme;
// cannot-tell when the origins cannot be read.
func (c *RigOriginsCheck) Probe(ctx context.Context) (Verdict, string) {
	origins, err := c.Origins(ctx)
	if err != nil {
		return DoctorCannotTell, fmt.Sprintf("the rigs' origins could not be read: %v", err)
	}
	bySchemes := map[string][]string{}
	for rig, url := range origins {
		scheme := OriginScheme(url)
		bySchemes[scheme] = append(bySchemes[scheme], rig)
	}
	if len(bySchemes) <= 1 {
		return DoctorOK, ""
	}
	schemes := make([]string, 0, len(bySchemes))
	for scheme, rigs := range bySchemes {
		sort.Strings(rigs)
		schemes = append(schemes, scheme)
	}
	sort.Strings(schemes)
	host := ""
	for _, scheme := range schemes {
		if len(bySchemes[scheme])*2 > len(origins) {
			host = scheme
		}
	}
	if host == "" {
		var parts []string
		for _, scheme := range schemes {
			parts = append(parts, fmt.Sprintf("%s: %s", scheme, strings.Join(bySchemes[scheme], ", ")))
		}
		return DoctorFaulty, fmt.Sprintf("the rigs reach their origins in different ways and none is the host's: %s; set each one's origin to the one way this host can reach github.com with `git -C <rig's checkout> remote set-url origin <url>`",
			strings.Join(parts, "; "))
	}
	rewritten := map[string]string{}
	if c.Rewritten != nil {
		if got, err := c.Rewritten(ctx); err == nil {
			rewritten = got
		}
	}
	var odd []string
	for _, scheme := range schemes {
		if scheme == host {
			continue
		}
		for _, rig := range bySchemes[scheme] {
			line := fmt.Sprintf("%s (%s, origin %s)", rig, scheme, origins[rig])
			if stored, ok := rewritten[rig]; ok && stored != origins[rig] {
				line = fmt.Sprintf("%s (%s, origin %s, stored as %s)", rig, scheme, origins[rig], stored)
			}
			if https, ok := HTTPSOrigin(origins[rig]); ok && host == "https" {
				line += fmt.Sprintf(": run `git -C <%s's checkout> remote set-url origin %s`", rig, https)
			}
			odd = append(odd, line)
		}
	}
	sort.Strings(odd)
	return DoctorFaulty, fmt.Sprintf("%d of this host's rigs do not reach their origin over %s as the rest do, and may have no access to it: %s",
		len(odd), host, strings.Join(odd, "; "))
}

// Cure implements DoctorCheck: there is none; a rig's origin is a person's to
// set, so the cure fails, and its reason is the Probe's.
func (c *RigOriginsCheck) Cure(context.Context) error {
	return fmt.Errorf("a rig's origin is not changed by doctor: set it with git remote set-url origin, as the finding says")
}

// Damper implements DoctorCheck.
func (c *RigOriginsCheck) Damper() (time.Duration, int) { return time.Hour, 1 }

// WayBack implements DoctorCheck.
func (c *RigOriginsCheck) WayBack() string { return "nothing was changed" }

// now is the injected clock, or the host's when none is set.
func (c *StaleLandingsCheck) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}
