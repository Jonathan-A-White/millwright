package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// DeputySeat is the seat `mw deputy` brings up, and the prefix of the name of
// every one of its windows: a window named deputy-<date>-<nn> is the Deputy's.
const DeputySeat = "deputy"

// DeputyUpExit is the status mw leaves with when it started nothing because a
// Deputy is already up. It is a status of its own so that the Mayor, reading
// nothing but the number, can tell "already up: mail it and go" from a failure.
const DeputyUpExit = 8

// DeputyEffort is how hard the Deputy is asked to think.
const DeputyEffort = domain.EffortHigh

// DeputyMailbox is the mailbox the Deputy's events wait is armed on.
const DeputyMailbox = "deputy"

// DeputyAlreadyUp is a Deputy bring-up that started nothing because a window of
// the Deputy's is already open. It is not a fault: it carries DeputyUpExit and
// says so in one line. Busy says the pane was at work and unread mail was left
// waiting for it, and Pane says why that pane is not idle: PaneWorking, a turn
// is running; PaneDraft, text waits unsent on the input line and the session
// has not handed off; any other state, the pane is not at a prompt. Limit,
// when set, says the pane is stopped at the harness's usage limit, which has
// not reset yet (mw-gq6.473).
type DeputyAlreadyUp struct {
	Window string
	Busy   bool
	Pane   PaneState
	Limit  *PaneLimit
}

// Error is the one line that says nothing was started and why.
func (u *DeputyAlreadyUp) Error() string {
	if u.Limit != nil {
		return fmt.Sprintf("the Deputy in window %s is %s; the mail waits for the reset", u.Window, u.Limit)
	}
	if u.Busy {
		switch u.Pane {
		case PaneDraft:
			return fmt.Sprintf("text waits unsent on the input line of the Deputy in window %s, and the session has not handed off; the mail waits", u.Window)
		case PaneWorking:
			return fmt.Sprintf("the Deputy is busy in window %s: a turn is running; the mail waits", u.Window)
		}
		return fmt.Sprintf("the Deputy in window %s is not at its prompt (a question or a menu is up); the mail waits", u.Window)
	}
	return fmt.Sprintf("the Deputy is already up in the window %s: nothing was started", u.Window)
}

// DeputyIsUp reports whether err is a bring-up that found the Deputy already
// up, and in which window.
func DeputyIsUp(err error) (*DeputyAlreadyUp, bool) {
	var up *DeputyAlreadyUp
	return up, errors.As(err, &up)
}

// Deputy brings up the Deputy: `mw seat up deputy`, on the model config names,
// at high effort, with the reaper armed to close the window once the session
// has handed off. The kickoff is told to arm mw events wait on the Deputy's own
// mailbox, work what comes, report by mail and hand off when idle, and then the
// reason it was brought up.
//
// It starts nothing, and says so with DeputyAlreadyUp, when a window of the
// Deputy's is already open: the Mayor mails a Deputy that is up and fires one
// only when none is. Given a Terminal and a Mail, an open window whose pane is
// idle at an empty input line while its box holds unread mail is typed the
// mail nudge instead, and Run says it nudged; a pane at work is left alone and
// the refusal says the mail waits. An open window whose session has handed off
// and whose pane is idle is closed instead, and a fresh Deputy is started. A
// pane stopped at the harness's usage limit is typed nothing: before the limit
// resets the refusal says so, and until when, and that the mail waits for the
// reset; after it, the window is closed and a fresh Deputy started.
type Deputy struct {
	Seats    SeatFiles
	Windows  Windows
	Harness  SeatHarness
	Terminal ReapTerminal
	Armer    ReapArmer

	// Mail is the box the Deputy's unread mail is counted in, to wake an idle
	// Deputy with. Without it a Deputy that is up is only said to be.
	Mail Mailbox

	// Events, when set, is the event log a Deputy found stopped at the usage
	// limit is told in, once for the limit (TellSeatLimited).
	Events EventLog

	// Line, when set, is the context size at which the Deputy's session must
	// hand off, read from its transcript: a window whose session is past it,
	// idle, with unread mail, is closed and a fresh Deputy started
	// (mw-gq6.975).
	Line SeatLine

	// Host is the host the Deputy is brought up on.
	Host string

	// Reason is why, told to the session after its standing instructions.
	Reason string

	// Model is what the Deputy runs on.
	Model domain.Model

	// Now is the clock the window's date is taken from; nil is time.Now.
	Now func() time.Time

	// Settle is how long after the mail nudge is typed the input line is read,
	// to see that Enter took it (TypeConfirmed). Zero reads it at once.
	Settle time.Duration

	// Out is where what seat up says is printed. A nil Out prints nothing.
	Out io.Writer
}

// DeputyStanding is what the Deputy's kickoff is always told, ahead of the
// reason it was brought up.
const DeputyStanding = "Standing instructions: arm `mw events wait --for " + DeputyMailbox + " --kinds mail`" +
	" in the background (it blocks at no cost until mail for the Deputy arrives) so that mail wakes you; work the mail; report by mail, never by typing " +
	"into another seat's window; and hand off when you are idle."

// Run brings the Deputy up, or says that one is. Every refusal happens before
// anything is opened.
func (d Deputy) Run(ctx context.Context) (SeatUpReport, error) {
	if d.Seats == nil || d.Windows == nil {
		return SeatUpReport{}, fmt.Errorf("bringing up the Deputy needs its files and a terminal to look for its window in")
	}
	up, err := seatWindowOpen(ctx, d.Windows, DeputySeat)
	if err != nil {
		return SeatUpReport{}, err
	}
	if up != "" {
		closed, err := d.closeAtLimit(ctx, up)
		if err != nil {
			return SeatUpReport{}, err
		}
		if !closed {
			closed, err = d.closeHandedOff(ctx, up)
			if err != nil {
				return SeatUpReport{}, err
			}
		}
		if !closed {
			closed, err = d.closePastLine(ctx, up)
			if err != nil {
				return SeatUpReport{}, err
			}
		}
		if !closed {
			return d.wakeIdle(ctx, up)
		}
	}

	told := DeputyStanding
	if reason := strings.TrimSpace(d.Reason); reason != "" {
		told += " Woken for: " + reason
	}
	return SeatUp{
		Seats:   d.Seats,
		Windows: d.Windows,
		Harness: d.Harness,
		Seat:    DeputySeat,
		Host:    d.Host,
		Model:   d.Model,
		Effort:  DeputyEffort,
		Reason:  told,
		Now:     d.Now,
		Out:     d.Out,

		Terminal:     d.Terminal,
		Armer:        d.Armer,
		ReapWhenIdle: true,
	}.Run(ctx)
}

// closeAtLimit is what Run does with a Deputy whose pane is stopped at the
// harness's usage limit. Before the limit resets it refuses, with
// DeputyAlreadyUp naming the limit: nothing typed is worked there, and a fresh
// Deputy would meet the same limit. Once the reset has passed it closes the
// window, says so, and reports that it did, so that Run starts a fresh Deputy.
// A pane that is not at the limit, or a terminal that cannot be read, is left
// to the rules after it.
func (d Deputy) closeAtLimit(ctx context.Context, name string) (bool, error) {
	if d.Terminal == nil {
		return false, nil
	}
	window, there := d.openWindow(ctx, name)
	if !there {
		return false, nil
	}
	limit, on := paneLimitOf(ctx, d.Terminal, window, d.now())
	if !on {
		return false, nil
	}
	// The event is a note for whoever waits on the log: a log that cannot be
	// written leaves the Deputy's rule as it was.
	if err := TellSeatLimited(ctx, d.Events, d.now, DeputySeat, d.Host, window, limit); err != nil && d.Out != nil {
		fmt.Fprintf(d.Out, "could not write the seat_limited event: %s\n", oneLine(err.Error()))
	}
	if !limit.Over(d.now()) {
		return false, &DeputyAlreadyUp{Window: name, Limit: &limit}
	}
	// A command of the session still running is lost with the window: it is left
	// up for it until it has run DefaultReapAgentWait past the reset (mw-gq6.1822).
	if _, held := holdsRunningCommand(ctx, d.Terminal, window.ID, limit.Resets, d.now()); held {
		return false, nil
	}
	if err := d.Terminal.Close(ctx, window.ID); err != nil {
		return false, fmt.Errorf("closing the window %s of the Deputy stopped at the usage limit: %w", name, err)
	}
	if d.Out != nil {
		fmt.Fprintf(d.Out, "closed the window %s: its Deputy was %s\n", name, limit.resetLine())
	}
	return true, nil
}

// closePastLine is what Run does with a Deputy whose session is past its
// context line, sits idle and leaves mail unread: it was told to hand off and
// stopped without, and the nudge wakeIdle would type only asks a seat that has
// refused to work. The window is closed, a seat_past_line event naming the
// seat, its tokens and the unread mail is written, and Run starts a fresh
// Deputy to read the mail (mw-gq6.975). Anything else, or a look that cannot
// be made, is left to the rules after it.
func (d Deputy) closePastLine(ctx context.Context, name string) (bool, error) {
	if d.Terminal == nil || d.Mail == nil {
		return false, nil
	}
	window, there := d.openWindow(ctx, name)
	if !there {
		return false, nil
	}
	tokens, past := d.Line.PastBy(ctx, window)
	if !past {
		return false, nil
	}
	unread, stopped, err := stoppedPastLine(ctx, d.Terminal, d.Mail, SeatMailboxes(DeputySeat, d.Host), window)
	if err != nil || !stopped {
		return false, nil
	}
	if err := d.Terminal.Close(ctx, window.ID); err != nil {
		return false, fmt.Errorf("closing the window %s of the Deputy stopped past its context line: %w", name, err)
	}
	line := events.SeatPastLine{Seat: DeputySeat, Window: name, Tokens: tokens, HandoffAt: d.Line.HandoffAt, Unread: unread}
	if err := TellSeatPastLine(ctx, d.Events, d.now, d.Host, line); err != nil && d.Out != nil {
		fmt.Fprintf(d.Out, "could not write the seat_past_line event: %s\n", oneLine(err.Error()))
	}
	if d.Out != nil {
		fmt.Fprintf(d.Out, "closed the window %s: its Deputy stopped at context %d, past %d, with %d unread mail(s)\n", name, tokens, d.Line.HandoffAt, unread)
	}
	return true, nil
}

// openWindow is the open window of that name, as the terminal reports it.
func (d Deputy) openWindow(ctx context.Context, name string) (ReapWindow, bool) {
	open, err := d.Terminal.OpenWindows(ctx)
	if err != nil {
		return ReapWindow{}, false
	}
	for _, window := range open {
		if window.Name == name {
			return window, true
		}
	}
	return ReapWindow{}, false
}

func (d Deputy) now() time.Time {
	if d.Now == nil {
		//mw:realclock the default clock, when no Now is injected: the host's time
		return time.Now()
	}
	return d.Now()
}

// closeHandedOff closes the Deputy's window when its session has already handed
// off — a handoff was written after the window was opened — and its pane sits
// idle: a session that has handed off will not work the mail, so nudging it
// would leave the mail unread. A pane idle at an empty input line is done, and
// so is one holding only unsent text with no turn running (PaneDraft): it is
// what a session that handed off and stopped leaves behind (mw-gq6.709). It
// says whether it closed the window, and Run then starts a fresh Deputy. A
// window nothing can date, a pane with a turn running or at a question, or a
// terminal or handoff that cannot be read is a Deputy that is up.
func (d Deputy) closeHandedOff(ctx context.Context, name string) (bool, error) {
	if d.Terminal == nil {
		return false, nil
	}
	listed, err := d.Windows.List(ctx)
	if err != nil {
		return false, nil
	}
	var opened time.Time
	for _, window := range listed {
		if window.Name == name {
			opened = window.Opened
		}
	}
	if opened.IsZero() {
		return false, nil
	}
	start, err := d.Seats.SeatStart(ctx, DeputySeat, d.Host)
	if err != nil || !handedOffSince(start.Handoffs, opened) {
		return false, nil
	}
	open, err := d.Terminal.OpenWindows(ctx)
	if err != nil {
		return false, nil
	}
	for _, window := range open {
		if window.Name != name {
			continue
		}
		if state, err := d.Terminal.PaneState(ctx, window.ID); err != nil || (state != PaneIdle && state != PaneDraft) {
			return false, nil
		}
		// A background agent still running is lost with the window: the Deputy
		// is left up for it, until it has run for DefaultReapAgentWait after the
		// handoff (mw-gq6.833).
		handoff, _ := newestHandoffSince(start.Handoffs, opened)
		agents, held := holdsBackgroundAgents(ctx, d.Terminal, window.ID, handoff, d.now())
		if held {
			return false, nil
		}
		// A command of the session still running is lost with the window the same
		// way (mw-gq6.1822).
		command, held := holdsRunningCommand(ctx, d.Terminal, window.ID, handoff, d.now())
		if held {
			return false, nil
		}
		if command != "" && d.Out != nil {
			fmt.Fprintf(d.Out, "closing the window %s over a command that has run since its handoff: %s\n", name, command)
		}
		if agents != "" && d.Out != nil {
			fmt.Fprintf(d.Out, "closing the window %s over a background agent that has run since its handoff: %s\n", name, agents)
		}
		if err := d.Terminal.Close(ctx, window.ID); err != nil {
			return false, fmt.Errorf("closing the window %s of the Deputy that has handed off: %w", name, err)
		}
		if d.Out != nil {
			fmt.Fprintf(d.Out, "closed the window %s: its Deputy had handed off\n", name)
		}
		return true, nil
	}
	return false, nil
}

// wakeIdle is what Run does with a Deputy that is up. When its box holds unread
// mail and its pane sits idle at an empty input line, it types the nudge and
// says so; when the pane is not idle it leaves it alone and says the mail
// waits. Anything it cannot tell — no terminal or mail wired, no mail, a pane
// or box that cannot be read — is the plain "already up" refusal it always was.
func (d Deputy) wakeIdle(ctx context.Context, name string) (SeatUpReport, error) {
	up := &DeputyAlreadyUp{Window: name}
	if d.Terminal == nil || d.Mail == nil {
		return SeatUpReport{}, up
	}
	open, err := d.Terminal.OpenWindows(ctx)
	if err != nil {
		return SeatUpReport{}, up
	}
	id := ""
	for _, window := range open {
		if window.Name == name {
			id = window.ID
		}
	}
	if id == "" {
		return SeatUpReport{}, up
	}
	inbox, err := d.Mail.Inbox(ctx, DeputyMailbox)
	if err != nil || len(inbox) == 0 {
		return SeatUpReport{}, up
	}
	state, err := d.Terminal.PaneState(ctx, id)
	if err != nil {
		return SeatUpReport{}, up
	}
	if state != PaneIdle {
		return SeatUpReport{}, &DeputyAlreadyUp{Window: name, Busy: true, Pane: state}
	}
	text := MailNudgeLine(DeputyMailbox, messageIds(inbox))
	outcome, err := TypeConfirmed(ctx, d.Terminal, ReapWindow{ID: id, Name: name}, text, d.Settle)
	if err != nil {
		return SeatUpReport{}, fmt.Errorf("typing the mail nudge into the window %s: %w", name, err)
	}
	if d.Out != nil {
		fmt.Fprintf(d.Out, "nudged the Deputy in window %s\n", name)
		if said := outcome.Said(name, text); said != "" {
			fmt.Fprintf(d.Out, "%s\n", said)
		}
	}
	return SeatUpReport{}, nil
}
