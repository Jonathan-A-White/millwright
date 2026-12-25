// Package tmux runs the factory's sessions by shelling out to tmux: one tmux
// session per story, named after it, so that a person can attach to any story
// the factory is working. It is the adapter behind application.Runner.
//
// A tmux server is shared with whoever else is using it, so this package is
// careful with it: it changes no global option, it names one session exactly
// rather than letting tmux match a pattern, and it touches no session it was
// not asked about. Which server it works on is WithSocket — tmux's -L. The
// default, the empty socket, is tmux's own default server, which is where the
// factory's sessions belong; tests must name a server of their own instead, so
// that they never reach into the sessions a person is working in.
package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// Program is the command this package shells out to.
const Program = "tmux"

// How often Wait asks tmux whether a session's command is still running: often
// at first, so that a short command is noticed at once, then more slowly, so
// that a session running for an hour costs almost nothing to watch.
const (
	defaultPollInterval = 50 * time.Millisecond
	maxPollInterval     = 2 * time.Second
)

// How long a pane that is dead with no exit status is given to be reaped before
// Status stops waiting for the status and reports it unknown. The gap is
// ordinarily a few milliseconds; a box loaded enough to stretch it past this is
// rarer than the case this exists for, a pane tmux reaped without ever noting
// how it ended, whose status never comes.
const defaultReapGrace = 5 * time.Second

// CallDeadline is how long one tmux command (or the ps beside it) is given
// before it is killed and its call returns an error. tmux answers in
// milliseconds; a client that has not by now is waiting on a server that is
// stopped or stuck, and the follower, which makes these calls in-line, would
// wait with it: on 2026-11-02 one `send-keys` sat in poll for 32 minutes
// (mw-gq6.884). WithCallDeadline sets another.
const CallDeadline = 5 * time.Second

// UnansweredLimit is how long Wait goes on with no look at its session
// answered before it gives up. A look stopped at its CallDeadline says only that
// tmux was not heard from: a host can stall for many minutes and tmux answer
// again after it, with the session still at its work (mw-gq6.2211).
// WithUnansweredLimit sets another.
const UnansweredLimit = 10 * time.Minute

// The longest Status sleeps between looks at a pane that is dead with no status.
const maxReapPoll = 100 * time.Millisecond

// server is one tmux server, and how this package talks to it: which tmux
// command to run and which server it is. A Runner and a Windows are both one
// of these, so the two are always looking at the same tmux.
type server struct {
	program string
	socket  string
	// deadline is how long one tmux command is given; zero is CallDeadline.
	deadline time.Duration
}

// Runner starts and watches sessions on one tmux server.
type Runner struct {
	server
	poll  time.Duration
	grace time.Duration
	// unanswered is how long Wait goes on with no look answered.
	unanswered time.Duration
}

// Runner satisfies the port.
var _ application.Runner = (*Runner)(nil)

// settings are what a Runner or a Windows is built from. One Option sets any
// of them, so that both are pointed at a server, and at a tmux, the same way.
type settings struct {
	program  string
	socket   string
	poll     time.Duration
	grace    time.Duration
	session  string
	deadline time.Duration
	// unanswered is a Runner's UnansweredLimit.
	unanswered time.Duration
}

// Option is a setting of a Runner or a Windows, given to New or NewWindows.
type Option func(*settings)

// WithSocket names the tmux server to work on: tmux's -L. Empty, the default,
// is tmux's default server — the one holding whatever a person has open on this
// machine. Tests must set it to a name of their own and kill that server when
// they are done.
func WithSocket(name string) Option {
	return func(s *settings) { s.socket = name }
}

// WithPollInterval sets how long Wait first sleeps between looks at a session.
// It backs off from there up to a couple of seconds.
func WithPollInterval(d time.Duration) Option {
	return func(s *settings) { s.poll = d }
}

// WithProgram names the tmux command to run, for a host that keeps it somewhere
// unusual — and for a test that needs a stand-in for tmux rather than the real
// thing.
func WithProgram(program string) Option {
	return func(s *settings) { s.program = program }
}

// WithReapGrace sets how long Status gives a pane that is dead with no exit
// status to be reaped before it reports the status unknown.
func WithReapGrace(d time.Duration) Option {
	return func(s *settings) { s.grace = d }
}

// WithSession names the tmux session a Windows opens a seat's window in,
// instead of the one mw is itself running in. See NewWindows.
func WithSession(name string) Option {
	return func(s *settings) { s.session = name }
}

// WithCallDeadline sets how long one tmux command is given before it is
// stopped and its call returns an error. The default is CallDeadline.
func WithCallDeadline(d time.Duration) Option {
	return func(s *settings) { s.deadline = d }
}

// WithUnansweredLimit sets how long Wait goes on with no look at its session
// answered before it gives up. The default is UnansweredLimit.
func WithUnansweredLimit(d time.Duration) Option {
	return func(s *settings) { s.unanswered = d }
}

// chosen is the settings the options add up to, over this package's defaults.
func chosen(opts []Option) settings {
	s := settings{program: Program, poll: defaultPollInterval, grace: defaultReapGrace, unanswered: UnansweredLimit}
	for _, opt := range opts {
		opt(&s)
	}
	if s.poll <= 0 {
		s.poll = defaultPollInterval
	}
	if s.grace < 0 {
		s.grace = defaultReapGrace
	}
	if s.unanswered <= 0 {
		s.unanswered = UnansweredLimit
	}
	return s
}

// New returns a Runner on tmux's default server, unless an option says
// otherwise.
func New(opts ...Option) *Runner {
	s := chosen(opts)
	return &Runner{server: server{program: s.program, socket: s.socket, deadline: s.deadline}, poll: s.poll, grace: s.grace, unanswered: s.unanswered}
}

// Socket reports the tmux server this Runner works on, empty for the default.
func (r *Runner) Socket() string { return r.socket }

// Available reports whether tmux is on PATH. Tests that need a real tmux skip
// themselves when it is not.
func Available() bool {
	_, err := exec.LookPath(Program)
	return err == nil
}

// Start implements application.Runner.
func (r *Runner) Start(ctx context.Context, spec application.SessionSpec) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	// tmux splits its own arguments on ";", so a command holding one would be
	// cut in half and half of it run as a tmux command.
	for _, arg := range spec.Command {
		if arg == ";" {
			return fmt.Errorf("session %q: tmux reads a bare \";\" as the end of a command, so %v cannot be run as it is", spec.Name, spec.Command)
		}
	}
	_, err := r.call(ctx, startArgs(spec)...)
	return err
}

// Send implements application.Runner. The text is typed literally and each
// newline is the Enter key, so that a command reading a line gets one.
func (r *Runner) Send(ctx context.Context, name, input string) error {
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		if line != "" {
			if _, err := r.call(ctx, "send-keys", "-t", target(name), "-l", "--", line); err != nil {
				return err
			}
		}
		if i < len(lines)-1 {
			if _, err := r.call(ctx, "send-keys", "-t", target(name), "Enter"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Output implements application.Runner. It reads the pane's history as well as
// its screen: a command that has exited leaves its output in the history, and
// the screen it leaves behind is blank.
func (r *Runner) Output(ctx context.Context, name string, lines int) (string, error) {
	if lines < 1 {
		return "", fmt.Errorf("reading a session needs at least 1 line, got %d", lines)
	}
	out, err := r.call(ctx, "capture-pane", "-p", "-S", "-"+strconv.Itoa(lines), "-E", "-", "-t", target(name))
	if err != nil {
		return "", err
	}
	return application.RecentLines(string(out), lines), nil
}

// Status implements application.Runner. remain-on-exit, which Start sets on the
// session's window, is what leaves a finished command's exit status to be read:
// tmux keeps the dead pane and reports what it exited with.
//
// A pane is marked dead as soon as its terminal closes, which can be a moment
// before tmux has reaped the command and knows how it ended. Status looks again
// through that gap rather than call the command a clean exit. The gap is not
// always a passing one: with one CPU to run on tmux is often seen to reap a
// command without noting how it ended, and then no status ever arrives. So the
// gap is given a grace, and a pane still dead with no status when it is up is
// reported as StateExitUnknown, which is not a finished command and not a clean
// exit either.
func (r *Runner) Status(ctx context.Context, name string) (application.SessionStatus, error) {
	var gapSince time.Time
	sleep := time.Millisecond
	for {
		status, err := r.look(ctx, name)
		if err != nil || status.State != stateUnreaped {
			return status, err
		}

		if gapSince.IsZero() {
			gapSince = time.Now()
		}
		left := r.grace - time.Since(gapSince)
		if left <= 0 {
			return application.SessionStatus{Name: name, State: application.StateExitUnknown}, nil
		}
		timer := time.NewTimer(min(sleep, left, maxReapPoll))
		select {
		case <-ctx.Done():
			timer.Stop()
			return application.SessionStatus{}, ctx.Err()
		case <-timer.C:
		}
		sleep *= 2
	}
}

// look asks tmux once about a session's panes.
func (r *Runner) look(ctx context.Context, name string) (application.SessionStatus, error) {
	out, err := r.call(ctx, "list-panes", "-t", target(name), "-F", "#{pane_dead}|#{pane_dead_status}|#{pane_dead_signal}")
	if err != nil {
		there, checked := r.exists(ctx, name)
		if checked == nil && !there {
			return application.SessionStatus{Name: name, State: application.StateGone}, nil
		}
		// A refusal whose session tmux then did not say is there or not may be
		// of a session that is gone: the look as a whole was not answered.
		if notAnswered(checked) {
			return application.SessionStatus{}, fmt.Errorf("%w; and whether the session is there: %w", err, checked)
		}
		return application.SessionStatus{}, err
	}
	return parseStatus(name, out)
}

// Wait implements application.Runner. A look that was stopped at its call
// deadline leaves the session not known yet rather than ending the wait: only
// when no look has been answered for the Runner's unanswered limit does Wait
// give up. A refusal by tmux ends it at once.
func (r *Runner) Wait(ctx context.Context, name string) (application.SessionStatus, error) {
	sleep := r.poll
	var last application.SessionStatus
	answered := time.Now()
	for {
		status, err := r.Status(ctx, name)
		switch {
		case err == nil:
			if !status.Running() {
				return status, nil
			}
			last, answered = status, time.Now()
		// A context that ran out while tmux was being asked is the caller
		// giving up, not tmux failing.
		case ctx.Err() != nil:
			return last, ctx.Err()
		case !notAnswered(err):
			return application.SessionStatus{}, err
		case time.Since(answered) >= r.unanswered:
			return application.SessionStatus{}, fmt.Errorf("waiting on session %q: tmux has not answered for %s: %w",
				name, time.Since(answered).Round(time.Second), err)
		}

		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			return last, ctx.Err()
		case <-timer.C:
		}
		sleep *= 2
		if sleep > maxPollInterval {
			sleep = maxPollInterval
		}
	}
}

// Rename implements application.Runner.
func (r *Runner) Rename(ctx context.Context, name, to string) error {
	if to != application.SessionName(to) {
		return fmt.Errorf("a session cannot be renamed %q: use SessionName, which makes it %q", to, application.SessionName(to))
	}
	_, err := r.call(ctx, "rename-session", "-t", sessionTarget(name), to)
	return err
}

// Close implements application.Runner. Killing a session that is already gone
// is not a failure: the session is gone either way.
func (r *Runner) Close(ctx context.Context, name string) error {
	if _, err := r.call(ctx, "kill-session", "-t", sessionTarget(name)); err != nil {
		if there, checked := r.exists(ctx, name); checked == nil && !there {
			return nil
		}
		return err
	}
	return nil
}

// shells are the foreground commands that mean a pane is only a prompt.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "fish": true, "dash": true, "ksh": true}

// Sessions implements application.SweepSessions: every session on the server,
// idle when each of its panes is dead (the command ended; remain-on-exit keeps
// the pane) or has only a shell in the foreground. A session whose pane runs
// anything else is at work. No server, or no tmux program, holds no sessions.
func (r *Runner) Sessions(ctx context.Context) ([]application.HostSession, error) {
	if !Available() {
		return nil, nil
	}
	out, err := r.call(ctx, "list-panes", "-a", "-F", "#{session_name}|#{pane_dead}|#{pane_current_command}")
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseSessions(out), nil
}

// parseSessions reads list-panes output, one pane a line, into sessions in the
// order they first appear.
func parseSessions(printed []byte) []application.HostSession {
	var (
		sessions []application.HostSession
		at       = map[string]int{}
	)
	for _, line := range strings.Split(string(printed), "\n") {
		fields := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(fields) != 3 || fields[0] == "" {
			continue
		}
		idle := fields[1] == "1" || shells[strings.TrimPrefix(fields[2], "-")]
		i, seen := at[fields[0]]
		if !seen {
			at[fields[0]] = len(sessions)
			sessions = append(sessions, application.HostSession{Name: fields[0], Idle: idle})
			continue
		}
		sessions[i].Idle = sessions[i].Idle && idle
	}
	return sessions
}

// exists reports whether the server has a session of that name. The second
// return is the reason it could not be asked — tmux missing, say — which is not
// the same as an answer of no.
func (r *Runner) exists(ctx context.Context, name string) (bool, error) {
	err := r.run(ctx, "has-session", "-t", sessionTarget(name))
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// tmux says no with a non-zero status: no such session, or no server
		// running at all, which amounts to the same thing.
		return false, nil
	}
	return false, err
}

// startArgs is the tmux command line that starts one session: a detached
// session running the command, and remain-on-exit set on that session's window
// so that the command's exit status and last output survive it.
//
// Both go in one tmux invocation, because a command that exits at once would
// otherwise be reaped before a second invocation could set the option. The
// option is set on this window only: never globally, because the server is
// shared with whoever else is using this machine.
func startArgs(spec application.SessionSpec) []string {
	args := []string{"new-session", "-d", "-s", spec.Name}
	if spec.Dir != "" {
		args = append(args, "-c", spec.Dir)
	}
	for _, key := range sortedKeys(spec.Env) {
		args = append(args, "-e", key+"="+spec.Env[key])
	}
	args = append(args, spec.Command...)
	return append(args, ";", "set-option", "-t", target(spec.Name), "remain-on-exit", "on")
}

// commandArgs is what tmux is run with: the server to talk to, then the
// command.
func (s server) commandArgs(args ...string) []string {
	if s.socket == "" {
		return args
	}
	return append([]string{"-L", s.socket}, args...)
}

// target names a session's current window, exactly. The leading "=" is tmux's
// "this name and no other": without it tmux would also take the name as a
// pattern and could act on a session the factory did not mean.
func target(name string) string { return "=" + name + ":" }

// sessionTarget names a session itself, exactly.
func sessionTarget(name string) string { return "=" + name }

// stateUnreaped is what parseStatus says of a session whose command looks to
// have ended but whose exit status tmux has not given yet. It is not one of the
// states a Runner reports: Status looks again, and after its grace reports the
// exit unknown.
const stateUnreaped application.SessionState = "unreaped"

// parseStatus reads what tmux printed for a session's panes. A window can hold
// more than one pane; the session is running while any of them is, and the exit
// status is the first one that finished left behind.
//
// A dead pane with neither an exit status nor a signal is one tmux has not
// finished reaping: it drops the pane's terminal, and so marks it dead, before
// it has collected the command's status. It is neither running nor exited 0 —
// a command that exited 3 must not be read as having exited 0 — but stateUnreaped,
// to be looked at again. A live pane in the window still makes the session
// running.
func parseStatus(name string, printed []byte) (application.SessionStatus, error) {
	var (
		panes    int
		running  bool
		unreaped bool
		exitCode int
		known    bool
	)
	for _, line := range strings.Split(string(printed), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		panes++
		fields := strings.Split(line, "|")
		if len(fields) != 3 {
			return application.SessionStatus{}, fmt.Errorf("reading the state of session %q: tmux printed %q", name, line)
		}
		dead, status, signal := fields[0], fields[1], fields[2]
		switch dead {
		case "0":
			running = true
		case "1":
			if status == "" && signal == "" {
				unreaped = true
				continue
			}
			if known {
				continue
			}
			// A dead pane tmux has a signal but no status for was killed rather
			// than exited. It reports as a shell does, 128 and the signal, so that
			// it is never taken for a clean exit.
			code, err := strconv.Atoi(status)
			if status == "" {
				var sig int
				if sig, err = strconv.Atoi(signal); err == nil {
					code = 128 + sig
				}
			}
			if err != nil {
				return application.SessionStatus{}, fmt.Errorf("reading the exit status of session %q: tmux printed %q", name, line)
			}
			exitCode, known = code, true
		default:
			return application.SessionStatus{}, fmt.Errorf("reading the state of session %q: tmux printed %q", name, line)
		}
	}
	switch {
	case panes == 0:
		return application.SessionStatus{}, fmt.Errorf("reading the state of session %q: tmux printed nothing", name)
	case running:
		return application.SessionStatus{Name: name, State: application.StateRunning}, nil
	case unreaped:
		return application.SessionStatus{Name: name, State: stateUnreaped}, nil
	}
	return application.SessionStatus{Name: name, State: application.StateExited, ExitCode: exitCode}, nil
}

// call runs one tmux command and returns its standard output.
func (s server) call(ctx context.Context, args ...string) ([]byte, error) {
	var out, errs bytes.Buffer
	if err := s.runTo(ctx, &out, &errs, args...); err != nil {
		if said := strings.TrimSpace(errs.String()); said != "" {
			return nil, fmt.Errorf("%s %s: %w: %s", s.program, strings.Join(args, " "), err, said)
		}
		return nil, fmt.Errorf("%s %s: %w", s.program, strings.Join(args, " "), err)
	}
	return out.Bytes(), nil
}

// run runs one tmux command for its exit status alone.
func (s server) run(ctx context.Context, args ...string) error {
	return s.runTo(ctx, nil, nil, args...)
}

// runTo runs one tmux command under the call deadline and ends it there. The
// deadline is the one place a tmux command is started, so that none of them can
// outlast it; TestEveryTmuxCommandIsStartedUnderTheDeadline holds it to that.
func (s server) runTo(ctx context.Context, out, errs io.Writer, args ...string) error {
	return runBounded(ctx, s.deadline, out, errs, s.program, s.commandArgs(args...)...)
}

// runBounded runs program for at most deadline (CallDeadline when zero). A
// command that has not ended by then is killed, and Run is given a second more
// to let go of its pipes should a process of its own be holding them; the error
// says the deadline was what ended it, and is not the *exec.ExitError of the
// kill, which callers read as tmux saying no. A ctx that ends first is the caller
// stopping, and is reported as it is.
func runBounded(ctx context.Context, deadline time.Duration, out, errs io.Writer, program string, args ...string) error {
	if deadline <= 0 {
		deadline = CallDeadline
	}
	bounded, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	cmd := exec.CommandContext(bounded, program, args...)
	cmd.Stdout, cmd.Stderr = out, errs
	// A tmux that has ended is given ten seconds to close its output: on a busy
	// host a successful one can take more than one, and a shorter wait reports it
	// as failed (mw-gq6.1746).
	cmd.WaitDelay = 10 * time.Second
	err := cmd.Run()
	if err != nil && ctx.Err() == nil && errors.Is(bounded.Err(), context.DeadlineExceeded) {
		return unansweredError{deadline}
	}
	return err
}

// unansweredError says a command was stopped at its call deadline, so nothing
// was heard from it: neither a yes nor a no. It unwraps to
// context.DeadlineExceeded.
type unansweredError struct{ deadline time.Duration }

func (e unansweredError) Error() string {
	return fmt.Sprintf("did not finish in %s and was stopped (a tmux server that is stopped or stuck does not answer): %v", e.deadline, e.Unwrap())
}

func (e unansweredError) Unwrap() error { return context.DeadlineExceeded }

// notAnswered reports whether err is of a command stopped at its call deadline.
func notAnswered(err error) bool {
	var unanswered unansweredError
	return errors.As(err, &unanswered)
}

// sortedKeys is a map's keys in order, so that a tmux command line is the same
// every time it is built from the same session.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Terminal is a throwaway terminal on one tmux server, typed into and read as
// a person would: the adapter behind application.UsageTerminal. It starts a
// session of the name it is given and touches no other.
type Terminal struct{ server }

// Terminal satisfies the port.
var _ application.UsageTerminal = (*Terminal)(nil)

// NewTerminal returns a Terminal on tmux's default server, unless an option
// says otherwise.
func NewTerminal(opts ...Option) *Terminal {
	s := chosen(opts)
	return &Terminal{server{program: s.program, socket: s.socket, deadline: s.deadline}}
}

// Open implements application.UsageTerminal: a detached session of the given
// size running a login shell in dir.
func (t *Terminal) Open(ctx context.Context, name, dir string, cols, rows int) error {
	args := []string{"new-session", "-d", "-s", name, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows)}
	if dir != "" {
		args = append(args, "-c", dir)
	}
	_, err := t.call(ctx, append(args, "bash -l")...)
	return err
}

// Type implements application.UsageTerminal.
func (t *Terminal) Type(ctx context.Context, name, text string) error {
	_, err := t.call(ctx, "send-keys", "-t", target(name), "-l", "--", text)
	return err
}

// Press implements application.UsageTerminal.
func (t *Terminal) Press(ctx context.Context, name, key string) error {
	_, err := t.call(ctx, "send-keys", "-t", target(name), key)
	return err
}

// Capture implements application.UsageTerminal: the screen as printed, with no
// history.
func (t *Terminal) Capture(ctx context.Context, name string) (string, error) {
	out, err := t.call(ctx, "capture-pane", "-p", "-t", target(name))
	return string(out), err
}

// Close implements application.UsageTerminal. A session already gone is not a
// failure.
func (t *Terminal) Close(ctx context.Context, name string) error {
	_, err := t.call(ctx, "kill-session", "-t", sessionTarget(name))
	if err != nil {
		if there, checked := (&Runner{server: t.server}).exists(ctx, name); checked == nil && !there {
			return nil
		}
	}
	return err
}

// Probes implements application.UsageTerminal: the sessions whose names start
// with application.UsageProbePrefix. A server that is not running has none.
func (t *Terminal) Probes(ctx context.Context) ([]application.UsageProbe, error) {
	out, err := t.call(ctx, "list-sessions", "-F", "#{session_created} #{session_name}")
	if err != nil {
		// tmux says so in words when there is no server to ask.
		if said := err.Error(); strings.Contains(said, "no server running") || strings.Contains(said, "error connecting to") {
			return nil, nil
		}
		return nil, err
	}
	var probes []application.UsageProbe
	for _, line := range strings.Split(string(out), "\n") {
		stamp, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !strings.HasPrefix(name, application.UsageProbePrefix) {
			continue
		}
		secs, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			continue
		}
		probes = append(probes, application.UsageProbe{Name: name, Created: time.Unix(secs, 0)})
	}
	return probes, nil
}
