package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd"
)

var (
	_ application.DoctorCheck           = (*BoostFit)(nil)
	_ application.DoctorStandsAfterCure = (*BoostFit)(nil)
)

// BoostFitName is what the check is called: in the log, and on the command line
// as `mw doctor boost-fit`.
const BoostFitName = "boost-fit"

// BoostFitEvery is how seldom the home asks a Boost: at most once an hour. A run
// inside the hour says again what the last one found.
const BoostFitEvery = time.Hour

// BoostFitSeenStateName is where the check keeps, between runs, when it last
// asked (FirstFaulty) and, in SeenPaths, one line a host that was not fit and
// one boostFitBehind entry a host whose mw was behind. It is a key of its own,
// apart from the episode key Doctor keeps this check's cure state under.
const BoostFitSeenStateName = "boost-fit-asked"

// The boost-fit check's damper: the cure is a note, so one a day is plenty, and
// it is never given up on.
const (
	BoostFitDamperWait = 24 * time.Hour
	BoostFitDamperCap  = 0
)

// boostFitCommand is what the Boost is asked, in one ssh call.
const boostFitCommand = "mw host fit --json"

// boostFitShellNotFound is the exit status a shell ends with when it cannot find
// the command it was told to run: here, mw not on the PATH of the ssh shell.
const boostFitShellNotFound = 127

// boostFitNotOnPathCure is the cure for mw not being found over ssh: not an
// update of mw, which is there, but its directory on the login shell's PATH.
const boostFitNotOnPathCure = "put the directory mw is installed in (~/.local/bin) on PATH in that host's login shell (~/.profile)"

// boostFitSSHTimeout bounds one whole ask: a margin over ssh's own
// ConnectTimeout and a git read or two on the far end.
const boostFitSSHTimeout = 40 * time.Second

// boostFitSSHFailed is the exit status ssh itself ends with when it could not
// reach the host: that is boost-reach's to say.
const boostFitSSHFailed = 255

// errBoostFitCut is an ask that was ended before the host answered it.
var errBoostFitCut = errors.New("the ssh was cut off")

// boostFitMwCommit is the item of a host's report that says mw is behind main.
const boostFitMwCommit = "mw-commit"

// boostFitBehind begins a kept entry "behind=<host>=<commit>": the commit of the
// host's mw when the last reading it answered found an mw-commit gap. No host's
// line begins so: a line begins with the host's name.
const boostFitBehind = "behind="

// boostFitKept is what is kept of one host from the last reading it answered.
type boostFitKept struct {
	// line says why the host was not fit, "" when it was.
	line string
	// behind is the mw commit of an mw-commit gap, "" when there was none.
	behind string
	// unasked says that this run's ask of the host was cut off; it is not kept
	// between runs.
	unasked string
}

// BoostFit is the check, run by the home, that each Boost is fit: it asks every
// host of [hands_hosts] that is not retired, not a cloud box and not this one
// for `mw host fit --json` over ssh, at most once an hour, and is faulty naming
// each host's gaps, each with its cure (mw-6ww.185.9). It adds no fix of its
// own: it is the list, checked every hour. An mw-commit gap is named only when
// the reading an hour before found one at the same mw commit, as every landing
// leaves a Boost behind until it has installed the new mw (mw-gq6.2206). A host
// that does not answer ssh is boost-reach's to say: it keeps what the last
// reading it answered found, and has nothing if it never answered. A host whose
// mw has no `host fit` is itself a gap: mw there is behind main. The command runs in a login shell
// (bash -lc), as a plain ssh command has no ~/.local/bin on its PATH; an exit
// 127 says mw was not found there, not that it is behind. On a Boost the check is ok, asked by
// the home, and so it is where there is no Boost to ask.
type BoostFit struct {
	// Home and Host are the vault's home file and this host's name.
	Home application.HomeFile
	Host string
	// Reach is [hands_hosts]: how this host reaches each other host by ssh.
	Reach map[string]string
	// Retired are the hosts the Governor retired (retired_hosts).
	Retired []string
	// Cloud names the cloud boxes, which are asked nothing: the cloud check owns
	// them. Nil says there are none.
	Cloud func(ctx context.Context) ([]string, error)
	// State keeps when the check last asked and what it found.
	State application.DoctorState
	// Ask runs one ssh command line and returns what it printed and its exit
	// status; a non-nil error is a failure to run it at all. Nil runs the real ssh.
	Ask func(ctx context.Context, argv []string) (out []byte, exit int, err error)
	// Now is the clock. The zero value reads the real one.
	Now func() time.Time
	// Note puts text in the Mayor's way. Nil writes nothing.
	Note func(ctx context.Context, text string) error

	last string
}

// NewBoostFit is the check over the vault's home file, run on host, asking the
// hosts reach names, remembering what it asked in state.
func NewBoostFit(home application.HomeFile, host string, reach map[string]string, state application.DoctorState) *BoostFit {
	return &BoostFit{Home: home, Host: host, Reach: reach, State: state}
}

// Name implements application.DoctorCheck.
func (b *BoostFit) Name() string { return BoostFitName }

func (b *BoostFit) now() time.Time {
	if b.Now == nil {
		return time.Now()
	}
	return b.Now()
}

// Probe implements application.DoctorCheck.
func (b *BoostFit) Probe(ctx context.Context) (application.Verdict, string) {
	b.last = ""
	if b.Home == nil {
		return application.DoctorOK, "n/a: no home file to say whether this host is home"
	}
	home, err := application.IsHome(ctx, b.Home, b.Host)
	if err != nil {
		return application.DoctorCannotTell, err.Error()
	}
	if !home {
		return application.DoctorOK, "asked by the home"
	}
	hosts, err := b.targets(ctx)
	if err != nil {
		return application.DoctorCannotTell, err.Error()
	}
	if len(hosts) == 0 {
		// A host no longer asked loses its line.
		if !application.DoctorDryRun(ctx) {
			if err := b.State.Reset(ctx, BoostFitSeenStateName); err != nil {
				return application.DoctorCannotTell, fmt.Sprintf("forgetting this check's own state: %v", err)
			}
		}
		return application.DoctorOK, "n/a: there is no Boost to ask"
	}

	kept, err := b.State.Load(ctx, BoostFitSeenStateName)
	if err != nil {
		return application.DoctorCannotTell, fmt.Sprintf("reading this check's own state: %v", err)
	}
	held := boostFitRead(kept.SeenPaths)
	if !kept.FirstFaulty.IsZero() && b.now().Sub(kept.FirstFaulty) >= 0 && b.now().Sub(kept.FirstFaulty) < BoostFitEvery {
		return b.verdict(boostFitLines(hosts, held))
	}
	held = b.askAll(ctx, hosts, held)
	lines := boostFitLines(hosts, held)
	// A dry run changes nothing, the hour's clock included: the next real run
	// asks again.
	if !application.DoctorDryRun(ctx) {
		entries := append([]string{}, lines...)
		for _, host := range hosts {
			if commit := held[host].behind; commit != "" {
				entries = append(entries, boostFitBehind+host+"="+commit)
			}
		}
		if err := b.State.Save(ctx, BoostFitSeenStateName, application.DoctorEpisode{FirstFaulty: b.now(), SeenPaths: entries}); err != nil {
			return application.DoctorCannotTell, fmt.Sprintf("saving this check's own state: %v", err)
		}
	}
	verdict, reason := b.verdict(lines)
	if verdict == application.DoctorOK {
		var unasked []string
		for _, host := range hosts {
			if said := held[host].unasked; said != "" {
				unasked = append(unasked, said)
			}
		}
		reason = strings.Join(unasked, " | ")
	}
	return verdict, reason
}

// boostFitRead is what the kept entries say of each host.
func boostFitRead(entries []string) map[string]boostFitKept {
	held := map[string]boostFitKept{}
	for _, entry := range entries {
		if rest, ok := strings.CutPrefix(entry, boostFitBehind); ok {
			host, commit, _ := strings.Cut(rest, "=")
			kept := held[host]
			kept.behind = commit
			held[host] = kept
			continue
		}
		name, _, _ := strings.Cut(entry, " ")
		host := strings.TrimSuffix(name, ":")
		kept := held[host]
		kept.line = entry
		held[host] = kept
	}
	return held
}

// boostFitLines are the lines of hosts, in their order.
func boostFitLines(hosts []string, held map[string]boostFitKept) []string {
	var lines []string
	for _, host := range hosts {
		if line := held[host].line; line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func (b *BoostFit) verdict(lines []string) (application.Verdict, string) {
	if len(lines) == 0 {
		return application.DoctorOK, ""
	}
	b.last = strings.Join(lines, " | ")
	return application.DoctorFaulty, b.last
}

// targets are the hosts to ask, in name order: those of [hands_hosts] that are
// not this host, retired or a cloud box and have an ssh prefix.
func (b *BoostFit) targets(ctx context.Context) ([]string, error) {
	var cloud []string
	if b.Cloud != nil {
		var err error
		if cloud, err = b.Cloud(ctx); err != nil {
			return nil, fmt.Errorf("reading the cloud boxes: %w", err)
		}
	}
	var hosts []string
	for name, prefix := range b.Reach {
		switch {
		case name == b.Host, application.IsRetired(b.Retired, name), application.IsRetired(cloud, name), len(strings.Fields(prefix)) < 2:
			continue
		}
		hosts = append(hosts, name)
	}
	sort.Strings(hosts)
	return hosts, nil
}

// askAll asks every host together and returns what is now to be kept of each:
// what it answered, or what was kept before when it did not.
func (b *BoostFit) askAll(ctx context.Context, hosts []string, before map[string]boostFitKept) map[string]boostFitKept {
	said := make([]boostFitKept, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			said[i] = b.askOne(ctx, host, before[host])
		}()
	}
	wg.Wait()
	held := map[string]boostFitKept{}
	for i, host := range hosts {
		held[host] = said[i]
	}
	return held
}

// askOne is what to keep of a host. Its line is "" when it is fit, else
// "<host> is not fit, N gaps: <gap> (cure: <cure>); <gap> (cure: ...)" or one
// saying why it could not be asked. A host that does not answer keeps before:
// ssh could not be run, could not connect, or the ask was cut off (an error, or
// an exit below 0); of one cut off it also says that it could not be asked.
func (b *BoostFit) askOne(ctx context.Context, host string, before boostFitKept) boostFitKept {
	argv := append(append([]string{}, strings.Fields(b.Reach[host])...), "-o", "BatchMode=yes", "-o", "ConnectTimeout=10")
	argv = append(append(argv, application.SSHKeepalive()...), "bash -lc "+fitQuote(boostFitCommand))
	out, exit, err := b.ask(ctx, argv)
	if errors.Is(err, errBoostFitCut) {
		before.unasked = fmt.Sprintf("could not ask %s: %s", host, fitOneLine(err.Error()))
	}
	if err != nil || exit < 0 || exit == boostFitSSHFailed {
		return before
	}
	if exit == boostFitShellNotFound {
		return boostFitKept{line: fmt.Sprintf("%s: mw not found on PATH over ssh (`%s` ended with exit 127) (cure: %s)", host, boostFitCommand, boostFitNotOnPathCure)}
	}
	if exit != 0 {
		first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0])
		return boostFitKept{line: fmt.Sprintf("%s: `%s` did not run there (exit %d: %s) (cure: %s)", host, boostFitCommand, exit, fitOneLine(first), application.HostFitCureUpdate)}
	}
	var report application.HostFitReport
	if err := json.Unmarshal(out, &report); err != nil {
		return boostFitKept{line: fmt.Sprintf("%s: `%s` printed what could not be read (%v) (cure: %s)", host, boostFitCommand, err, application.HostFitCureUpdate)}
	}
	var kept boostFitKept
	var parts []string
	for _, gap := range report.Gaps() {
		if commit := fitOneLine(report.Commit); gap.Name == boostFitMwCommit && commit != "" {
			kept.behind = commit
			// The commit moved, or this is the first reading of it: the host
			// may be updating itself.
			if commit != before.behind {
				continue
			}
		}
		parts = append(parts, fitOneLine(gap.Name+": "+gap.Detail)+" (cure: "+fitOneLine(gap.Cure)+")")
	}
	if len(parts) > 0 {
		kept.line = fmt.Sprintf("%s is not fit, %d gaps: %s", host, len(parts), strings.Join(parts, "; "))
	}
	return kept
}

// fitQuote is s as one word of a POSIX shell.
func fitQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func fitOneLine(s string) string {
	return strings.NewReplacer("\t", " ", "|", "/").Replace(strings.Join(strings.Fields(s), " "))
}

func (b *BoostFit) ask(ctx context.Context, argv []string) ([]byte, int, error) {
	if b.Ask != nil {
		return b.Ask(ctx, argv)
	}
	ctx, cancel := context.WithTimeout(ctx, boostFitSSHTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := boundcmd.Group(exec.CommandContext(ctx, argv[0], argv[1:]...))
	cmd.Stdout = &out
	err := boundcmd.Ended(cmd.Run())
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ctx.Err() == nil && exit.ExitCode() >= 0 {
			return out.Bytes(), exit.ExitCode(), nil
		}
		why := ctx.Err()
		if why == nil {
			why = err
		}
		return out.Bytes(), 0, fmt.Errorf("%w: %w", errBoostFitCut, why)
	}
	return out.Bytes(), 0, err
}

// Cure implements application.DoctorCheck: the check adds no fix, so its cure is
// one note to the Mayor naming each host's gaps with their cures.
func (b *BoostFit) Cure(ctx context.Context) error {
	if b.Note == nil || b.last == "" {
		return nil
	}
	return b.Note(ctx, "boost-fit: "+b.last)
}

// CureLeavesFault implements application.DoctorStandsAfterCure: the note
// changes nothing on the Boost.
func (b *BoostFit) CureLeavesFault() bool { return true }

// Damper implements application.DoctorCheck.
func (b *BoostFit) Damper() (time.Duration, int) { return BoostFitDamperWait, BoostFitDamperCap }

// WayBack implements application.DoctorCheck.
func (b *BoostFit) WayBack() string {
	return "none needed: the check changes nothing on a Boost; it names each gap with the command that closes it"
}

// SystemdTime is the time of a systemd timestamp property ('@1730000000', or
// 'Tue 2026-11-17 14:12:19 UTC' as systemd 255 prints it in UTC), and whether
// there is one: empty, n/a and @0 are a unit that never ran.
func SystemdTime(value string) (time.Time, bool) { return lastTrigger(value) }
