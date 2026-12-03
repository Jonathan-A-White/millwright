package application

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// ReapLogFileName is the file a seat's reaper writes what it decides to:
// `.<seat>-reaper.log` in the vault, host-local and untracked, beside the
// acting file.
func ReapLogFileName(seat string) string {
	return "." + seat + "-reaper.log"
}

// ReapActingFile is the acting file a seat's reaper watches: the one it was
// given, else the Millhand's per-host `.millhand-<host>-acting` (the Millhand
// works one host at a time, and each host keeps its own), else the seat's
// `.<seat>-acting`. Empty when it is the last, which is what the seat's files
// read without being told.
func ReapActingFile(seat, host, given string) string {
	switch {
	case given != "":
		return given
	case seat == MillhandSeat && host != "":
		return "." + seat + "-" + host + "-acting"
	}
	return ""
}

// The pace a reaper works at. It looks every half minute, because a session's
// window is not in a hurry to close and a look costs a process, and it gives
// up after three hours, because a window nothing has closed by then is one a
// person is using or one that will need closing by hand, and a watcher that
// waits for ever is a leak.
const (
	DefaultReapInterval = 30 * time.Second
	DefaultReapLimit    = 3 * time.Hour
)

// DefaultReapAgentWait is how long a reaper holds off closing a window whose
// pane shows a background agent still running, before it closes it all the
// same: the agent's work is lost with the window, but one that has run longer
// than this is stuck, and a window is not kept for it for ever (mw-gq6.833).
const DefaultReapAgentWait = 30 * time.Minute

// DefaultReapNextWait is how long a reaper holds off closing a window with a
// running `mw next` in it, before it closes it all the same: a close-out killed
// in the middle of the rig's tests costs a whole run, but a run that has gone
// on longer than this is stuck, and a window is not kept for it for ever.
const DefaultReapNextWait = 90 * time.Minute

// ReapWindow is one window of the terminal as a reaper sees it: named by the
// id the terminal gives it, which — unlike its name — is never reused for
// another window while the terminal runs.
type ReapWindow struct {
	// ID is what the terminal calls the window, like @3 in tmux.
	ID string
	// Name is the window's name, which a seat's acting file names it by.
	Name string
	// Opened is when the window was opened, zero when the terminal could not
	// say.
	Opened time.Time
}

// PaneState is what a window's pane is doing, as far as closing it goes.
type PaneState string

const (
	// PaneIdle is a session waiting at an empty input line with nothing running:
	// the one state a window may be closed in.
	PaneIdle PaneState = "idle"
	// PaneWorking is a session that is running something.
	PaneWorking PaneState = "working"
	// PaneInput is a pane that is not at an empty input line and is not a
	// draft either: it is not at a prompt at all — a question being asked, a
	// menu, a session that has not started. A window is never closed over it.
	PaneInput PaneState = "input"
	// PaneDraft is a pane at a prompt with text on its input line and no turn
	// running (PaneHoldsOnlyDraft). Someone may be in the middle of a
	// sentence, so nothing is typed over it, and a session still at work is
	// never closed over it; but one that has handed off is done, and the text
	// is only what it left unsent, so a reaper closes that window and `mw
	// deputy` replaces it (mw-gq6.709).
	PaneDraft PaneState = "draft"
	// PaneFirstRun is a pane at one of Claude Code's own first-run screens — a
	// theme choice, the login menu — before it has a prompt of its own at all.
	// It is never idle and never restarted: a fresh session would show the very
	// same screen, so only a person can get it past it.
	PaneFirstRun PaneState = "first-run"
	// PaneLimited is a pane stopped at the harness's usage limit: its menu
	// ("Stop and wait for limit to reset") is up, or its notice ("You've hit
	// your weekly limit · resets …") stands just above the input line. It is
	// never idle: nothing typed into it is worked before the limit resets, and a
	// fresh session would meet the same limit (mw-gq6.473).
	PaneLimited PaneState = "limited"
)

// ReapTerminal is the port a reaper looks at windows through, and closes one
// through. It is the terminal every seat's window is in, all of it: the window
// a seat is being handed over from is in whichever session the person started
// it in, not only the one mw opens seats in.
//
// It is the only place a pane is read: what an idle session looks like is the
// terminal adapter's to know, and the use case only asks.
type ReapTerminal interface {
	// OpenWindows reports every window open on the terminal, in every session.
	// A terminal that is not running holds none, which is not an error.
	OpenWindows(ctx context.Context) ([]ReapWindow, error)

	// ThisWindow reports the window the calling process is running in, false
	// when it is running in none.
	ThisWindow(ctx context.Context) (ReapWindow, bool, error)

	// PaneState reports what the window's pane is doing.
	PaneState(ctx context.Context, window string) (PaneState, error)

	// UsageLimit reports what PaneUsageLimit reads on the window's pane: the
	// harness's usage-limit notice and its menu, "" when it shows none.
	UsageLimit(ctx context.Context, window string) (string, error)

	// BackgroundAgents reports what PaneBackgroundAgents reads on the window's
	// pane: the line that says a background agent still runs, "" when it shows
	// none.
	BackgroundAgents(ctx context.Context, window string) (string, error)

	// Type sends text into the window's pane, literally, followed by the Enter
	// key — the same way a person's line would reach it. It is how a tick tells
	// an idle Millhand of mail waiting for it without opening a fresh session.
	Type(ctx context.Context, window, text string) error

	// Enter presses the Enter key in the window's pane, nothing typed first.
	Enter(ctx context.Context, window string) error

	// InputLine reports the text on the window's input line, "" when it is
	// empty. Dim text, which is a suggestion and not a draft, is not read.
	InputLine(ctx context.Context, window string) (string, error)

	// NextRunning reports whether a process in the window's pane tree is a
	// running `mw next`, and the story it was given, "" when it names none. A
	// look that cannot be made is an error.
	NextRunning(ctx context.Context, window string) (story string, running bool, err error)

	// RunningCommands reports the command line of every process below the pids
	// of the window's panes, one string each, the processes' own arguments
	// joined by spaces: the shell commands a session has started, the session's
	// helpers and the session itself among them. A look that cannot be made is
	// an error. What counts as a command that holds the window is the use
	// case's to say (RunningCommand).
	RunningCommands(ctx context.Context, window string) ([]string, error)

	// Close closes the window and what runs in it. Closing a window that is
	// already gone is not a failure.
	Close(ctx context.Context, window string) error
}

// SubagentTerminal is the optional port of a terminal that can say whether the
// Claude session in a window has a background subagent at work, which no pane or
// process shows while the subagent is thinking. A terminal that does not
// implement it reports none.
type SubagentTerminal interface {
	// SubagentWrite reports the newest transcript of a subagent of the window's
	// session (subagents/agent-*.jsonl beside the session's own file): the
	// subagent's name and when the transcript was last written. found is false
	// when the session has none. A look that cannot be made is an error.
	SubagentWrite(ctx context.Context, window string) (agent string, written time.Time, found bool, err error)
}

// ReapLog is the port a reaper says what it did through: one line, appended to
// the seat's reaper log. The line arrives whole and dated; the log is only
// where it goes.
type ReapLog interface {
	// Note appends one line to the seat's reaper log.
	Note(ctx context.Context, seat, line string) error
}

// ReapMode says what a reaper waits for before it closes its window.
type ReapMode string

const (
	// ReapSuccessor waits for the seat's acting file to name someone else, in a
	// window that is open: a seat handed over.
	ReapSuccessor ReapMode = "successor"
	// ReapWhenIdle waits for a handoff written after the window was opened: a
	// session that is done with nobody to hand the seat to.
	ReapWhenIdle ReapMode = "when-idle"
)

// ReapArming is one reaper to start: which seat's, on which window, in which
// mode.
type ReapArming struct {
	Seat   string
	Window string
	Mode   ReapMode
}

// ReapArmer is the port a reaper is started through. The reaper it starts
// outlives whatever started it — it is the watch that closes a window after
// the session in it is gone — so it is a process of its own, detached.
type ReapArmer interface {
	// Arm starts the reaper and returns once it is running.
	Arm(ctx context.Context, arming ReapArming) error
}

// ReapOutcome is how a reaper's watch ended.
type ReapOutcome string

const (
	// ReapClosed: the window was closed.
	ReapClosed ReapOutcome = "closed"
	// ReapGone: the window was closed by someone else before the reaper got to
	// it.
	ReapGone ReapOutcome = "gone"
	// ReapGaveUp: the limit ran out and nothing was closed.
	ReapGaveUp ReapOutcome = "gave-up"
	// ReapFailed: the terminal would not close the window.
	ReapFailed ReapOutcome = "failed"
)

// A SeatReap writes no run state: it reads a seat's windows and handoffs, closes
// a window and appends to its own log, so it cannot race a batch's close of a
// story (mw-5r3p30.1206).
//
// SeatReap is a watcher that closes a finished session's window: zero tokens,
// started detached, and a window closes itself only in the sense that a
// session ends its own window — no session ever closes another's.
//
// In successor mode it closes the window once the seat's acting file names
// someone else than it did when the watch was armed, that someone's window is
// open, and the window's pane is idle. In idle mode, for a session with nobody
// to hand over to, it closes the window once a handoff has been written after
// the window was opened and the pane is idle. Idle is asked on two looks in a
// row. A pane with text on its input line counts as idle too when no turn is
// running in it (PaneDraft): in either mode the session has handed off by then,
// it is done, and the text is only what it left unsent (mw-gq6.709). Nothing
// is ever typed over such text. A pane stopped at the harness's usage limit
// counts as idle here, and is closed saying so: it holds no draft and is idle
// again only after the reset (mw-gq6.473).
//
// A seat with a mailbox (Mail) is not closed over unread mail in idle mode: the
// reaper types the mail nudge into the idle pane and goes on waiting, and closes
// only for a handoff written after the nudge, with the box empty. Into a pane
// at the usage limit it types nothing: the window is closed over the mail.
//
// A window with a running `mw next` in its pane tree is not closed, in either
// mode: a close-out killed mid-test is a run lost. The reaper says so once,
// looks again on its usual interval, and closes the window when the run has
// ended, or after NextWait if it has not, saying that it gave up waiting.
//
// A `mw next` that waits for the host's gate lock (GateWaiters names its story)
// is waiting its turn, not stuck: it is not given up on however long it waits,
// and NextWait runs from when it stopped waiting there (mw-gq6.1509).
//
// Nor is a window whose pane shows a background agent still running ("Waiting
// for 1 background agent to finish", or the agent count of the status line):
// the pane reads idle, but closing it kills the agent's work half done
// (mw-gq6.833). The same rule holds: said once, looked at again, and the window
// closed after AgentWait with the line that was cut in the log.
//
// Nor is one with a shell command of the session still running below its pane
// (RunningCommand: an `mw land`, `mw sync`, `mw grist ...`, a build): the pane
// reads idle once the session has ended its turn on a command it ran in the
// background, and closing the window kills the command half done
// (mw-gq6.1822). The same rule holds: said once with the command, looked at
// again, and the window closed after AgentWait with the command that was cut in
// the log. A session's own waits (`mw events wait`, `mw talk wait`) are not such
// a command.
//
// Nor is one whose session has a background subagent at work with no command and
// no pane line to show it (a Clerk thinking between two tool calls): the
// terminal's SubagentTerminal says the newest transcript of a subagent of the
// session and when it was written, and one written within DefaultSubagentQuiet
// holds the window. The reaper says so once with the subagent's name, looks
// again, and closes the window when no transcript has been written for that
// long, or after AgentWait with the subagent that was cut in the log
// (mw-gq6.1825).
//
// An `mw land`, `mw retry` or `mw sync` is never closed over (neverClosedOver):
// a lampas land takes over half an hour, and the reaper waits while it runs and
// gives up only at Limit, closing nothing and naming the command in the log
// (mw-gq6.1823). Only a build or a test run is closed over after AgentWait.
//
// It gives up after Limit, closing nothing. Arming, closing and giving up each
// append one dated line to the seat's reaper log.
type SeatReap struct {
	Seats    SeatFiles
	Terminal ReapTerminal
	Log      ReapLog

	// Events, when set, is the event log a pane found stopped at the usage limit
	// is told in, once for the limit (TellSeatLimited).
	Events EventLog

	// Seat is the seat whose window is being watched, Host the host whose
	// handoffs count, and Window the window to close, by the id the terminal
	// gives it.
	Seat   string
	Host   string
	Window string

	// WhenIdle is idle mode; the default is successor mode.
	WhenIdle bool

	// Mail, when set, is the box of a seat that has one (the Deputy's): in idle
	// mode, before closing, the reaper counts Mailbox's unread mail in it. Mail
	// waiting is typed to the idle pane as MailNudgeLine (naming its ids) and
	// the window is left open, until the session hands
	// off again; a count that fails is not a reason to close either. Nil, as for
	// every seat without a box, closes as it always did.
	Mail    Mailbox
	Mailbox string

	// Line, when set, is the context size at which the seat's session must
	// hand off. A session found past it with mail unread is not nudged: it
	// was told to stop, and a nudge only asks a seat that has refused to work.
	// The window is left to the follower's context watch, which closes it and
	// springs a successor (mw-gq6.975).
	Line SeatLine

	// Settle is how long after the mail nudge is typed the input line is read,
	// to see that Enter took it (TypeConfirmed). Zero reads it at once.
	Settle time.Duration

	// Interval is how long between looks and Limit how long to keep looking;
	// zero is DefaultReapInterval and DefaultReapLimit.
	Interval time.Duration
	Limit    time.Duration

	// NextWait is how long a window with a running `mw next` in it is kept
	// before it is closed over the run; zero is DefaultReapNextWait.
	NextWait time.Duration

	// GateWaiters, when set, is the holder line of each live ticket in the host's
	// gate queue and test-runner queue, as Status reads them. A running `mw next`
	// whose story a ticket names is waiting its turn for the gate, not stuck, and
	// is not given up on while it does (mw-gq6.1509). Nil reads none.
	GateWaiters func() []string

	// AgentWait is how long a window showing a running background agent is
	// kept before it is closed over the agent; zero is DefaultReapAgentWait.
	AgentWait time.Duration

	// Now is the clock; nil is time.Now. Sleep waits out an interval, or until
	// ctx ends; nil sleeps for real.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error

	// Out is where each line is printed as it is logged. A nil Out prints
	// nothing.
	Out io.Writer
}

// ReapReport is how a watch ended.
type ReapReport struct {
	Seat    string
	Window  string
	Outcome ReapOutcome
	// Said is the line the watch ended with, as it was logged.
	Said string
}

// String is the report as `mw seat reap` prints it: the line the watch ended
// with.
func (r ReapReport) String() string { return r.Said }

// Run watches until the window is closed, is found gone, or the limit runs
// out, and reports which. A watch that gave up returns its report and an error
// saying so, so that the command exits non-zero.
//
// A look that cannot be made — the terminal or the vault failing to answer for
// a moment — counts as a look at a window that is not ready to close: closing
// is the one thing here that cannot be undone, so a doubt never closes it.
func (s SeatReap) Run(ctx context.Context) (ReapReport, error) {
	switch {
	case s.Seats == nil || s.Terminal == nil || s.Log == nil:
		return ReapReport{}, fmt.Errorf("a reaper needs the seat's files, a terminal to watch and a log to write")
	case s.Seat == "":
		return ReapReport{}, fmt.Errorf("which seat's window is to be reaped?")
	case !plainSeatName(s.Seat):
		return ReapReport{}, fmt.Errorf("%q is not a seat: a seat is named in letters, digits, dashes and underscores", s.Seat)
	case strings.TrimSpace(s.Window) == "":
		return ReapReport{}, fmt.Errorf("which window is to be reaped? name it by the id the terminal gives it")
	}
	interval, limit := s.Interval, s.Limit
	if interval <= 0 {
		interval = DefaultReapInterval
	}
	if limit <= 0 {
		limit = DefaultReapLimit
	}

	start, err := s.Seats.SeatStart(ctx, s.Seat, s.Host)
	if err != nil {
		return ReapReport{}, err
	}
	armed := s.now()
	deadline := armed.Add(limit)
	if _, err := s.say(ctx, s.armedLine()); err != nil {
		return ReapReport{}, err
	}

	// The acting file as it was when the watch was armed: the seat is handed
	// over when it says anything else.
	was := strings.TrimSpace(start.Acting)
	idle := 0
	// When the last nudge was typed: the handoff that lets the window close is
	// one written after it. unknown is whether the last count already said so.
	var nudged time.Time
	unknown := false
	// When the wait on a running `mw next` began, zero when none is waited on,
	// and whether the wait has run out.
	var waitingSince time.Time
	waitedOut := false
	toldGate := false
	toldLimit := false
	toldPast := false
	nextWait := s.NextWait
	if nextWait <= 0 {
		nextWait = DefaultReapNextWait
	}
	agentWait := s.AgentWait
	if agentWait <= 0 {
		agentWait = DefaultReapAgentWait
	}
	var agentsSince time.Time
	agentsWaitedOut := false
	var commandSince time.Time
	commandWaitedOut := false
	lastCommand := ""
	var subagentSince time.Time
	subagentWaitedOut := false
	for s.now().Before(deadline) {
		if err := s.wait(ctx, interval); err != nil {
			return ReapReport{}, err
		}

		window, there, err := s.find(ctx)
		switch {
		case err != nil:
			idle = 0
			continue
		case !there:
			return s.end(ctx, ReapGone, "the window is already gone; nothing to do")
		}

		held, err := s.held(ctx, window, was, armed, nudged)
		if err != nil || !held {
			idle = 0
			continue
		}
		limit, draft, closable := s.paneClosable(ctx, window, armed)
		if !closable {
			idle = 0
			continue
		}
		if limit != nil && !toldLimit {
			toldLimit = true
			if err := TellSeatLimited(ctx, s.Events, s.now, s.Seat, s.Host, window, *limit); err != nil {
				s.say(ctx, "could not write the seat_limited event: "+oneLine(err.Error()))
			}
		}
		if idle++; idle < 2 {
			continue
		}

		if !agentsWaitedOut {
			agents, err := s.Terminal.BackgroundAgents(ctx, s.Window)
			switch {
			case err != nil:
				// A pane that cannot be read for agents may have one: not closing.
				continue
			case agents == "":
				agentsSince = time.Time{}
			case agentsSince.IsZero():
				agentsSince = s.now()
				if _, err := s.say(ctx, fmt.Sprintf("waiting: a background agent runs in this window (%s)", agents)); err != nil {
					return ReapReport{}, err
				}
				continue
			case s.now().Sub(agentsSince) < agentWait:
				continue
			default:
				agentsWaitedOut = true
				if _, err := s.say(ctx, fmt.Sprintf("gave up waiting for the background agent after %s; closing over it (%s)", agentWait, agents)); err != nil {
					return ReapReport{}, err
				}
			}
		}

		if !commandWaitedOut {
			commands, err := s.Terminal.RunningCommands(ctx, s.Window)
			if err != nil {
				// Processes that cannot be listed may hold a command: not closing.
				continue
			}
			command, running := RunningCommand(commands, false)
			lastCommand = ""
			if running {
				lastCommand = command
			}
			switch {
			case !running:
				commandSince = time.Time{}
			case commandSince.IsZero():
				commandSince = s.now()
				if _, err := s.say(ctx, fmt.Sprintf("waiting: %s runs in this window", command)); err != nil {
					return ReapReport{}, err
				}
				continue
			case neverClosedOver(command) || s.now().Sub(commandSince) < agentWait:
				// A land, a retry or a sync is waited on until the watch's own
				// limit, which logs the command it gave up on (mw-gq6.1823).
				continue
			default:
				commandWaitedOut = true
				if _, err := s.say(ctx, fmt.Sprintf("gave up waiting for the running command after %s; closing over it (%s)", agentWait, command)); err != nil {
					return ReapReport{}, err
				}
			}
		}

		if !subagentWaitedOut {
			agent, live, failed := liveSubagent(ctx, s.Terminal, s.Window, s.now())
			switch {
			case failed:
				// A session whose subagents cannot be looked for may have one: not
				// closing.
				continue
			case !live:
				subagentSince = time.Time{}
			case subagentSince.IsZero():
				subagentSince = s.now()
				if _, err := s.say(ctx, fmt.Sprintf("waiting: subagent %s of this window's session is writing its transcript", agent)); err != nil {
					return ReapReport{}, err
				}
				continue
			case s.now().Sub(subagentSince) < agentWait:
				continue
			default:
				subagentWaitedOut = true
				if _, err := s.say(ctx, fmt.Sprintf("gave up waiting for the subagent after %s; closing over it (%s)", agentWait, agent)); err != nil {
					return ReapReport{}, err
				}
			}
		}

		if !waitedOut {
			story, running, err := s.Terminal.NextRunning(ctx, s.Window)
			switch {
			case err != nil:
				// A run that cannot be looked for may be there: not closing.
				continue
			case !running:
				waitingSince = time.Time{}
				toldGate = false
			case s.waitsForGate(story):
				// A run queued for the gate lock is waiting its turn: the time
				// spent there does not count toward NextWait, which runs from
				// when the gate was last seen to be waited on.
				waitingSince = s.now()
				if !toldGate {
					toldGate = true
					if _, err := s.say(ctx, fmt.Sprintf("waiting: %s waits for the gate", nextCommand(story))); err != nil {
						return ReapReport{}, err
					}
				}
				continue
			case waitingSince.IsZero():
				waitingSince = s.now()
				if _, err := s.say(ctx, fmt.Sprintf("waiting: %s runs in this window", nextCommand(story))); err != nil {
					return ReapReport{}, err
				}
				continue
			case s.now().Sub(waitingSince) < nextWait:
				continue
			default:
				waitedOut = true
				if _, err := s.say(ctx, fmt.Sprintf("gave up waiting for %s after %s; closing", nextCommand(story), nextWait)); err != nil {
					return ReapReport{}, err
				}
			}
		}

		// A pane stopped at the usage limit works nothing typed into it
		// before the reset, and one holding unsent text is not typed over: it
		// is closed over the mail, which waits for the seat's next session.
		if s.WhenIdle && s.Mail != nil && limit == nil && !draft {
			waiting, err := s.Mail.Inbox(ctx, s.Mailbox)
			if err != nil {
				idle = 0
				if !unknown {
					unknown = true
					if _, err := s.say(ctx, fmt.Sprintf("the unread mail for %s could not be counted: %v; not closing", s.Mailbox, err)); err != nil {
						return ReapReport{}, err
					}
				}
				continue
			}
			unknown = false
			if len(waiting) > 0 {
				idle = 0
				if tokens, past := s.Line.PastBy(ctx, window); past {
					if !toldPast {
						toldPast = true
						if _, err := s.say(ctx, fmt.Sprintf("not nudging: the session is at context %d, past its line of %d, with %d unread mail(s) for %s; the context watch closes this window and springs a successor", tokens, s.Line.HandoffAt, len(waiting), s.Mailbox)); err != nil {
							return ReapReport{}, err
						}
					}
					continue
				}
				text := s.nudge(waiting)
				outcome, err := TypeConfirmed(ctx, s.Terminal, ReapWindow{ID: s.Window, Name: s.Window}, text, s.Settle)
				if err != nil {
					if _, err := s.say(ctx, fmt.Sprintf("the mail nudge could not be typed: %v; not closing", err)); err != nil {
						return ReapReport{}, err
					}
					continue
				}
				nudged = s.now()
				if _, err := s.say(ctx, fmt.Sprintf("nudged: %d unread mail(s) for %s; not closing", len(waiting), s.Mailbox)); err != nil {
					return ReapReport{}, err
				}
				if said := outcome.Said(s.Window, text); said != "" {
					if _, err := s.say(ctx, said); err != nil {
						return ReapReport{}, err
					}
				}
				continue
			}
		}

		if err := s.Terminal.Close(ctx, s.Window); err != nil {
			report, sayErr := s.end(ctx, ReapFailed, fmt.Sprintf("closing the window failed: %v", err))
			if sayErr != nil {
				return report, sayErr
			}
			return report, fmt.Errorf("closing the window %s: %w", s.Window, err)
		}
		return s.end(ctx, ReapClosed, s.closedLine(limit, draft))
	}

	gaveUp := fmt.Sprintf("gave up after %s without closing anything", limit)
	if lastCommand != "" {
		gaveUp += fmt.Sprintf("; %s still ran in this window", lastCommand)
	}
	report, err := s.end(ctx, ReapGaveUp, gaveUp)
	if err != nil {
		return report, err
	}
	return report, fmt.Errorf("%s", report.Said)
}

// waitsForGate reports whether a ticket in the host's gate or test-runner queue
// names the story: its `mw next` is waiting for its turn (mw-gq6.1509).
func (s SeatReap) waitsForGate(story string) bool {
	if story == "" || s.GateWaiters == nil {
		return false
	}
	return (&gateTickets{holders: s.GateWaiters()}).hold(story)
}

// nextCommand is the running `mw next` as the log names it.
func nextCommand(story string) string {
	if story == "" {
		return "mw next"
	}
	return "mw next " + story
}

// held reports whether what the watch waits for has happened: in successor
// mode, the acting file names someone else whose window is open; in idle mode,
// a handoff was written after the window was opened, and after the last mail
// nudge, nudged, when there was one. A window nothing can date
// counts as opened when the watch was armed, so that only a handoff that is
// surely newer than it can close it.
func (s SeatReap) held(ctx context.Context, window ReapWindow, was string, armed, nudged time.Time) (bool, error) {
	start, err := s.Seats.SeatStart(ctx, s.Seat, s.Host)
	if err != nil {
		return false, err
	}

	if s.WhenIdle {
		opened := openedOr(window, armed)
		if nudged.After(opened) {
			opened = nudged
		}
		_, since := newestHandoffSince(start.Handoffs, opened)
		return since, nil
	}

	if strings.TrimSpace(start.Acting) == was {
		return false, nil
	}
	open, err := s.Terminal.OpenWindows(ctx)
	if err != nil {
		return false, err
	}
	for _, other := range open {
		if other.ID != window.ID && other.Name != "" && other.Name != window.Name && strings.Contains(start.Acting, other.Name) {
			return true, nil
		}
	}
	return false, nil
}

// Finished is one look, by the rule of idle mode, at whether the session in a
// window is finished: a handoff was written after the window was opened, and its
// pane is idle at an empty input line. It says when the newest handoff was
// written. Idle mode asks it on two looks in a row; a caller that closes on it
// asks twice, and a look that cannot be made is a look at a session that is not
// finished. The window nothing can date counts as opened at now, so that only a
// handoff that is surely newer finishes it.
func (s SeatReap) Finished(ctx context.Context, window ReapWindow) (handoff time.Time, finished bool) {
	start, err := s.Seats.SeatStart(ctx, s.Seat, s.Host)
	if err != nil {
		return time.Time{}, false
	}
	handoff, since := newestHandoffSince(start.Handoffs, openedOr(window, s.now()))
	if !since || !s.paneIdle(ctx, window.ID) {
		return time.Time{}, false
	}
	if _, held := holdsBackgroundAgents(ctx, s.Terminal, window.ID, handoff, s.now()); held {
		return time.Time{}, false
	}
	if _, held := holdsRunningCommand(ctx, s.Terminal, window.ID, handoff, s.now()); held {
		return time.Time{}, false
	}
	return handoff, true
}

// openedOr is when a window was opened, or the time given when nothing can say.
func openedOr(window ReapWindow, unknown time.Time) time.Time {
	if window.Opened.IsZero() {
		return unknown
	}
	return window.Opened
}

// newestHandoffSince is when the newest handoff was written, and whether any was
// written after the window was opened.
func newestHandoffSince(handoffs []Handoff, opened time.Time) (time.Time, bool) {
	var newest time.Time
	for _, handoff := range handoffs {
		if handoff.Written.After(opened) && handoff.Written.After(newest) {
			newest = handoff.Written
		}
	}
	return newest, !newest.IsZero()
}

// paneClosable reports whether the window's pane may be closed under a seat
// whose session is done: it is idle, or it holds only unsent text and no turn
// is running (PaneDraft), which a session that has handed off leaves behind
// when it stops (mw-gq6.709), or it is stopped at the usage limit, which holds
// no draft and will not be idle again before the reset (mw-gq6.473); the limit
// is given when it is, and draft says it was text. A pane that cannot be read
// is not closable.
func (s SeatReap) paneClosable(ctx context.Context, window ReapWindow, armed time.Time) (limit *PaneLimit, draft, closable bool) {
	state, err := s.Terminal.PaneState(ctx, window.ID)
	switch {
	case err != nil:
		return nil, false, false
	case state == PaneIdle:
		return nil, false, true
	case state == PaneDraft:
		return nil, true, true
	case state != PaneLimited:
		return nil, false, false
	}
	found, on := paneLimitOf(ctx, s.Terminal, window, armed)
	if !on {
		return nil, false, false
	}
	return &found, false, true
}

// paneIdle reports whether the window's pane is idle: a pane that cannot be read
// is not.
func (s SeatReap) paneIdle(ctx context.Context, window string) bool {
	state, err := s.Terminal.PaneState(ctx, window)
	return err == nil && state == PaneIdle
}

// find is the window being reaped, among those open.
func (s SeatReap) find(ctx context.Context) (ReapWindow, bool, error) {
	open, err := s.Terminal.OpenWindows(ctx)
	if err != nil {
		return ReapWindow{}, false, err
	}
	for _, window := range open {
		if window.ID == s.Window {
			return window, true, nil
		}
	}
	return ReapWindow{}, false, nil
}

// wait sleeps out one interval, ending early with the context's error when the
// context ends first.
func (s SeatReap) wait(ctx context.Context, interval time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, interval)
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// say logs one line, dated and named for the window, and prints it. It returns
// the line as it was logged.
func (s SeatReap) say(ctx context.Context, text string) (string, error) {
	line := fmt.Sprintf("%s reap %s: %s", s.now().UTC().Format(time.RFC3339), s.Window, text)
	if err := s.Log.Note(ctx, s.Seat, line); err != nil {
		return line, fmt.Errorf("the reaper could not log %q: %w", line, err)
	}
	if s.Out != nil {
		fmt.Fprintln(s.Out, line)
	}
	return line, nil
}

// end logs the line a watch ends with and reports it.
func (s SeatReap) end(ctx context.Context, outcome ReapOutcome, text string) (ReapReport, error) {
	line, err := s.say(ctx, text)
	return ReapReport{Seat: s.Seat, Window: s.Window, Outcome: outcome, Said: line}, err
}

func (s SeatReap) armedLine() string {
	if s.WhenIdle {
		return "armed in idle mode; waiting for a handoff newer than the window and an idle pane"
	}
	return fmt.Sprintf("armed; waiting for %s to name a successor whose window is open, and an idle pane", ActingFileName(s.Seat))
}

func (s SeatReap) closedLine(limit *PaneLimit, draft bool) string {
	pane := "the pane was idle"
	switch {
	case limit != nil:
		pane = "the pane was " + limit.String()
	case draft:
		pane = "the pane held only unsent text on its input line"
	}
	if s.WhenIdle {
		return "closed: the seat has written a handoff since this window opened, and " + pane
	}
	return "closed: the seat is held by someone else, and " + pane
}

// nudge is the line typed to tell an idle session the waiting messages wait
// for it, naming their ids (MailNudgeLine).
func (s SeatReap) nudge(waiting []Message) string {
	return MailNudgeLine(s.Mailbox, messageIds(waiting))
}

func (s SeatReap) now() time.Time {
	if s.Now == nil {
		return time.Now() //mw:realclock the default of the injected Now, used where none is set
	}
	return s.Now()
}
