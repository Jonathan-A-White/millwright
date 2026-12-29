// Package apartproc runs the follower's long passes, a rig's nightly suite and
// a rig's landing, each in a process apart from the follower that began it, so
// that the follower stopping (every self-update restarts it, and systemd takes
// the unit's whole control group with it) does not end the pass, and a follower
// that comes back finds it and waits for it (mw-gq6.395, mw-gq6.470).
package apartproc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// Processes implements application.SuiteProcesses: the nightly suites, each
// `Program suite <rig> --file`, their state in Dir/<rig>.
type Processes struct {
	// Dir is where the state of the suites is kept.
	Dir string
	// Program is the mw binary the suite is run with.
	Program string
	// Scope is the systemd-run that puts the suite in a scope of its own, outside
	// the follower's control group, which the unit's stop takes whole. Empty looks
	// for systemd-run on the PATH; without one (or a user manager) the suite is
	// only a session of its own, which a stop by control group would still take.
	Scope string
	// Poll is how often a suite is looked at while waited for; zero is a second.
	Poll time.Duration
	// BeginWait is how long Begin waits to see the suite's pid; zero is 10 s.
	BeginWait time.Duration
	// Label is what the run is called in what is said of it, before the rig's
	// name: "the suite of " when empty. The nightly timing run's state is kept by
	// a Processes of its own, labelled "the timing run of ".
	Label string
	// ReadsHandOn says a run begun here (not one on another host) is told to read
	// the follower's ask to hand itself on (application.HandOnEnv, mw-gq6.2170).
	ReadsHandOn bool
}

// command is args, run so that the run reads the ask to hand on, when it is to.
func (p *Processes) command(args ...string) []string {
	if !p.ReadsHandOn {
		return args
	}
	return append([]string{"env", application.HandOnEnv + "=" + application.HandOnRead}, args...)
}

var _ application.SuiteProcesses = (*Processes)(nil)

func (p *Processes) label(rig string) string {
	if p.Label != "" {
		return p.Label + rig
	}
	return "the suite of " + rig
}

func (p *Processes) apart() apart {
	return apart{Dir: p.Dir, Scope: p.Scope, Poll: p.Poll, BeginWait: p.BeginWait}
}

// Begin implements application.SuiteProcesses.
func (p *Processes) Begin(ctx context.Context, rig string) error {
	return p.apart().begin(ctx, rig, "the suite of "+rig, p.command(p.Program, "suite", rig, "--file")...)
}

// BeginOn is Begin for a run on another host: remote is the ssh command that runs
// it there (peekremote.Remote.NightlyArgv), run apart from the follower in the
// state of the rig's run here, so that a run begun on another host is found,
// waited for and told as one begun here (mw-gq6.1617). As Begin, a run of rig
// still running or owed is the run.
func (p *Processes) BeginOn(ctx context.Context, rig, host string, remote []string) error {
	return p.apart().begin(ctx, rig, p.label(rig)+" on "+host, remote...)
}

// UnderWay says whether Begin, under ctx, would take up a run of rig rather than
// start one: it is still running, or ended with no follower told how and is not
// stale by ctx's application.RunNotBefore (mw-gq6.2416).
func (p *Processes) UnderWay(ctx context.Context, rig string) bool {
	a := p.apart()
	dir := a.dir(rig)
	return a.owed(dir) && !a.stale(ctx, dir)
}

// Wait implements application.SuiteProcesses. A run that exited
// application.BatchHandedOnExit is application.ErrRunHandedOn: it gave up its
// wait for the gate lock at the follower's ask, and the follower makes it
// elsewhere (mw-gq6.2153).
func (p *Processes) Wait(ctx context.Context, rig string) error {
	failed := "failed on its main"
	if p.Label != "" {
		failed = "failed"
	}
	a := p.apart()
	err := a.wait(ctx, rig, p.label(rig), failed)
	if err != nil && ctx.Err() == nil && a.exited(rig) == strconv.Itoa(application.SuiteNotRunExit) {
		return a.notRun(rig, p.label(rig), err)
	}
	return a.handedOn(ctx, rig, err)
}

// WaitOn is Wait for a run begun on another host over ssh (BeginOn): one that
// exited application.SSHFailedExit is application.ErrHostLost, the ssh itself
// failing because the host went silent or could not be reached, so that no run
// was made there and the home runs it instead (mw-2c5x09g).
func (p *Processes) WaitOn(ctx context.Context, rig string) error {
	a := p.apart()
	err := p.Wait(ctx, rig)
	if err != nil && ctx.Err() == nil && a.exited(rig) == strconv.Itoa(application.SSHFailedExit) {
		return fmt.Errorf("%w: %w", err, application.ErrHostLost)
	}
	return err
}

// Landings implements application.LandProcesses: the follower's landings, each
// `Program land <rig>` (with --one, one story by itself), their state in
// Dir/<rig>. Its fields are those of Processes.
type Landings struct {
	Dir       string
	Program   string
	Scope     string
	Poll      time.Duration
	BeginWait time.Duration
}

var _ application.LandProcesses = (*Landings)(nil)

func (l *Landings) apart() apart {
	return apart{Dir: l.Dir, Scope: l.Scope, Poll: l.Poll, BeginWait: l.BeginWait}
}

// Begin implements application.LandProcesses.
func (l *Landings) Begin(ctx context.Context, rig string, one bool) error {
	args := []string{l.Program, "land", rig}
	if one {
		args = append(args, "--one")
	}
	return l.apart().begin(ctx, rig, "mw land "+rig, args...)
}

// BeginScoped implements application.LandProcesses: `Program land <rig>` with
// --only and --without as the scope names them.
func (l *Landings) BeginScoped(ctx context.Context, rig string, scope application.LandScope) error {
	args := []string{l.Program, "land", rig}
	if scope.One {
		args = append(args, "--one")
	}
	if len(scope.Only) > 0 {
		args = append(args, "--only", strings.Join(scope.Only, ","))
	}
	if len(scope.Without) > 0 {
		args = append(args, "--without", strings.Join(scope.Without, ","))
	}
	return l.apart().begin(ctx, rig, "mw land "+rig, args...)
}

// BeginOn is Begin for a landing on another host: remote is the ssh command that
// runs `mw land <rig>` there (peekremote.Remote.Argv), run apart from the
// follower in the state of the rig's landing here, so that a landing begun on
// another host is found, waited for and told as one begun here (mw-gq6.1616).
// As Begin, a landing of rig still running or owed is the landing.
func (l *Landings) BeginOn(ctx context.Context, rig, host string, remote []string) error {
	return l.apart().begin(ctx, rig, "mw land "+rig+" on "+host, remote...)
}

// Wait implements application.LandProcesses. A landing that exited
// application.BatchHandedOnExit is application.ErrHandedOn: it handed its batch
// on at the follower's ask, and the follower lands it elsewhere (mw-gq6.1917).
func (l *Landings) Wait(ctx context.Context, rig string) error {
	a := l.apart()
	err := a.wait(ctx, rig, "mw land "+rig, "failed")
	if err != nil && ctx.Err() == nil && a.exited(rig) == strconv.Itoa(application.BatchHandedOnExit) {
		return fmt.Errorf("%w: %w", err, application.ErrHandedOn)
	}
	return err
}

// WaitOn is Wait for a landing begun on another host over ssh (BeginOn): one that
// exited application.SSHFailedExit is application.ErrHostLost, the ssh itself
// failing because the host went silent or could not be reached, so that no batch
// was run there and the rig is not taken for a red one (mw-d3n4ym0).
func (l *Landings) WaitOn(ctx context.Context, rig string) error {
	a := l.apart()
	err := l.Wait(ctx, rig)
	if err != nil && ctx.Err() == nil && a.exited(rig) == strconv.Itoa(application.SSHFailedExit) {
		return fmt.Errorf("%w: %w", err, application.ErrHostLost)
	}
	return err
}

// Pending implements application.LandProcesses.
func (l *Landings) Pending(context.Context) ([]string, error) {
	return l.apart().pending()
}

// apart is one kind of pass run apart from the follower. A pass's state is
// five files in Dir/<name>: pid (the shell that runs it, moved into place once whole), status (its exit
// status, written when it ends), owed (there while no follower has been told how
// it ended), log (what it printed) and log.1 (what the pass before it printed).
type apart struct {
	Dir       string
	Scope     string
	Poll      time.Duration
	BeginWait time.Duration
}

func (a apart) dir(name string) string { return filepath.Join(a.Dir, name) }

func (a apart) poll() time.Duration {
	if a.Poll > 0 {
		return a.Poll
	}
	return time.Second
}

// script is what the process runs: it notes its pid, runs the rest of its
// arguments, and notes how they ended. The pid and status files are written
// whole and then moved into place, so neither is ever read empty or half written
// (a pid read empty was a pass that "ended without saying how", mw-gq6.516).
const script = `d=$1; shift; echo $$ > "$d/pid.tmp"; mv "$d/pid.tmp" "$d/pid"; "$@" >> "$d/log" 2>&1; echo $? > "$d/status.tmp"; mv "$d/status.tmp" "$d/status"`

// begin starts args as the pass name, unless one begun earlier, by this
// follower or another, is still running or has ended with no follower told
// how: that one is the pass, and wait tells it. Except a result owed from a pass
// that began before the time ctx names (stale): that is cleared, its log kept as
// log.1, and a pass of its own is begun.
func (a apart) begin(ctx context.Context, name, what string, args ...string) error {
	dir := a.dir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// One begin of the name at a time, across followers and goroutines, held until
	// the pass has said its pid: a second begin then finds it running, not a pass
	// not yet made (mw-gq6.2022).
	unlock, err := lockBegin(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()
	if a.owed(dir) && !a.stale(ctx, dir) {
		return nil
	}
	for _, f := range []string{"pid", "pid.tmp", "status", "status.tmp", "owed"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.Rename(filepath.Join(dir, "log"), filepath.Join(dir, "log.1")); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "owed"), nil, 0o644); err != nil {
		return err
	}
	args = append([]string{"sh", "-c", script, "mw-apart", dir}, args...)
	if scope := a.scope(); scope != "" {
		args = append([]string{scope, "--user", "--scope", "--collect", "--quiet"}, args...)
	}
	// Not CommandContext: the follower's context ending must leave it be.
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		os.Remove(filepath.Join(dir, "owed"))
		return fmt.Errorf("starting %s: %w", what, err)
	}
	go cmd.Wait() // reaps it if this follower outlives it

	wait := a.BeginWait
	if wait <= 0 {
		wait = 10 * time.Second
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		// A pid file read empty is one whose number is still being written
		// (a pass begun by an older mw makes it before it fills it): not yet said.
		if raw, err := os.ReadFile(filepath.Join(dir, "pid")); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return fmt.Errorf("%s did not say it had started (%s)", what, filepath.Join(dir, "log"))
}

// lockBegin takes the lock that makes begins of one pass one at a time: an
// exclusive flock on the file begin.lock in dir, which the kernel lets go when the
// process holding it ends. It waits while another holds it, until ctx ends.
func lockBegin(ctx context.Context, dir string) (unlock func(), err error) {
	file, err := os.OpenFile(filepath.Join(dir, "begin.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { syscall.Flock(int(file.Fd()), syscall.LOCK_UN); file.Close() }, nil
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			file.Close()
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// stale says whether the pass whose state is in dir has ended, and its result is
// owed from a run that began before ctx's application.RunNotBefore: the night's
// run it was begun for is over, and a result no follower was told is not the run
// begun now (mw-gq6.1639). The owed file is made when a pass begins, so its time
// is when the pass began. A pass still running is the pass, whenever it began, and
// so is any owed result when ctx names no time.
func (a apart) stale(ctx context.Context, dir string) bool {
	notBefore, ok := application.RunNotBefore(ctx)
	if !ok {
		return false
	}
	if running, _ := a.running(dir); running {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "status")); err != nil {
		return false
	}
	owed, err := os.Stat(filepath.Join(dir, "owed"))
	return err == nil && owed.ModTime().Before(notBefore)
}

// owed says whether the pass whose state is in dir is still running, or has
// ended with no follower told how.
func (a apart) owed(dir string) bool {
	if running, _ := a.running(dir); running {
		return true
	}
	_, statusErr := os.Stat(filepath.Join(dir, "status"))
	_, owedErr := os.Stat(filepath.Join(dir, "owed"))
	return statusErr == nil && owedErr == nil
}

// pending names the passes that are owed, in name order.
func (a apart) pending() ([]string, error) {
	entries, err := os.ReadDir(a.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && a.owed(a.dir(e.Name())) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// handedOn is err, how the run name ended, told as application.ErrRunHandedOn
// too when it exited application.BatchHandedOnExit.
func (a apart) handedOn(ctx context.Context, name string, err error) error {
	if err != nil && ctx.Err() == nil && a.exited(name) == strconv.Itoa(application.BatchHandedOnExit) {
		return fmt.Errorf("%w: %w", err, application.ErrRunHandedOn)
	}
	return err
}

// notRun is the error of a suite that exited application.SuiteNotRunExit: it gave
// up waiting for the host's gate lock and ran no test, so nothing failed on its
// main. It says so, with what the suite's own last Error line in its log says (who
// held the lock, and for how long), and is application.ErrSuiteNotRun (mw-gq6.2028).
func (a apart) notRun(name, what string, ended error) error {
	log := filepath.Join(a.dir(name), "log")
	why := "see " + log
	if raw, err := os.ReadFile(log); err == nil {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if line, ok := strings.CutPrefix(lines[i], "Error: "); ok {
				why = strings.TrimSpace(line) + "; see " + log
				break
			}
		}
	}
	return fmt.Errorf("%s did not run: its host's gate lock could not be taken, and no test failed (exit status %d: %s): %w",
		what, application.SuiteNotRunExit, why, application.ErrSuiteNotRun)
}

// scope is the systemd-run to put the pass in a scope with, or "".
func (a apart) scope() string {
	if a.Scope != "" {
		return a.Scope
	}
	path, err := exec.LookPath("systemd-run")
	if err != nil {
		return ""
	}
	// A host without a user manager has systemd-run and nothing for it to ask.
	if out, err := exec.Command("systemctl", "--user", "is-system-running").Output(); err != nil && len(out) == 0 {
		return ""
	}
	return path
}

// running says whether the pass whose state is in dir is still running: its
// pid is the shell that was begun for it, not another process that has the
// number now.
func (a apart) running(dir string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		return false, nil
	}
	if _, err := os.Stat(filepath.Join(dir, "status")); err == nil {
		return false, nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false, nil
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false, nil
	}
	return strings.Contains(string(cmdline), dir), nil
}

// exited is the exit status the pass name wrote when it ended, "" with none.
func (a apart) exited(name string) string {
	raw, err := os.ReadFile(filepath.Join(a.dir(name), "status"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// wait returns when the pass name ends: nil if it exited 0, an error saying it
// failed (in the words of failed) or ended without saying how. Once told, the
// pass is no longer owed. A ctx that ends stops the wait, not the pass.
func (a apart) wait(ctx context.Context, name, what, failed string) error {
	dir := a.dir(name)
	for {
		running, _ := a.running(dir)
		if !running {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.poll()):
		}
	}
	defer os.Remove(filepath.Join(dir, "owed"))
	raw, err := os.ReadFile(filepath.Join(dir, "status"))
	if err != nil {
		return fmt.Errorf("%s ended without saying how (see %s)", what, filepath.Join(dir, "log"))
	}
	if code := strings.TrimSpace(string(raw)); code != "0" {
		return fmt.Errorf("%s %s (exit status %s; see %s)", what, failed, code, filepath.Join(dir, "log"))
	}
	return nil
}
