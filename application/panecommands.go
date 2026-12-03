package application

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

// RunningCommand is the first of the command lines of a window's processes
// (ReapTerminal.RunningCommands) that holds the window open, and whether any
// does. A window whose pane reads idle may still have a shell command of its
// session running below it, a `mw land` that is half way through its gate; a
// reaper that closes the window kills it (mw-gq6.1822).
//
// A command holds the window when it is an `mw` command other than the ones
// that only wait or watch — `mw events wait` and `mw talk wait`, which a session
// idle at its prompt leaves running by design, and `mw seat reap`, the reaper
// itself — or a `go` or `make` of the rig's build and tests. The session itself,
// its helpers and an idle shell hold nothing. `mw next` holds it only when
// withNext says so: a reaper looks for it apart (ReapTerminal.NextRunning) to
// tell one that waits for the gate from one that is stuck, but a closer that
// looks once takes it as any other command.
func RunningCommand(commands []string, withNext bool) (string, bool) {
	for _, command := range commands {
		if holdsWindow(strings.Fields(command), withNext) {
			return strings.Join(strings.Fields(command), " "), true
		}
	}
	return "", false
}

// holdsWindow reports whether a process, given as its program and arguments,
// is a command that holds its window open (RunningCommand).
func holdsWindow(args []string, withNext bool) bool {
	if len(args) == 0 {
		return false
	}
	switch filepath.Base(args[0]) {
	case "go", "make":
		return true
	case "mw":
	default:
		return false
	}
	var words []string
	for _, arg := range args[1:] {
		if !strings.HasPrefix(arg, "-") {
			words = append(words, arg)
		}
	}
	switch {
	case len(words) == 0:
		return true
	case words[0] == "next":
		return withNext
	case (words[0] == "events" || words[0] == "talk") && len(words) > 1 && words[1] == "wait":
		return false
	case words[0] == "seat" && len(words) > 1 && words[1] == "reap":
		return false
	}
	return true
}

// neverClosedOver reports whether a command that holds its window
// (RunningCommand) is one no closer closes over, however long it runs: an
// `mw land`, `mw next`, `mw retry` or `mw sync`. A land takes half an hour or
// more (a lampas land took 36 minutes), and killing it, a close-out gate or a
// retry half done leaves a story or a landing half made, so the agent wait that
// frees a window from a stuck build does not apply to them: the closer waits
// while they run and gives up only at its own limit (mw-gq6.1823). Any other
// command, a build or a test run, is closed over after DefaultReapAgentWait.
func neverClosedOver(command string) bool {
	args := strings.Fields(command)
	if len(args) == 0 || filepath.Base(args[0]) != "mw" {
		return false
	}
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		switch arg {
		case "land", "next", "retry", "sync":
			return true
		}
		return false
	}
	return false
}

// holdsRunningCommand is the rule of the closers that look once and are looked
// again later (the Deputy's start, the Millhand's tick, a window found past its
// line): a window with a command of its session still running below its pane
// (RunningCommand) is not closed, until the command has run for
// DefaultReapAgentWait since the session was finished (since, the handoff's
// time; zero for a session with no handoff, which is held for as long as the
// command runs). A command neverClosedOver is held for as long as it runs,
// whatever since says. It gives the command that holds the window. Processes that
// cannot be listed may hold one, so they hold.
func holdsRunningCommand(ctx context.Context, terminal ReapTerminal, window string, since, now time.Time) (string, bool) {
	commands, err := terminal.RunningCommands(ctx, window)
	if err != nil {
		return "the pane's processes could not be listed", true
	}
	command, running := RunningCommand(commands, true)
	switch {
	case !running:
		return "", false
	case neverClosedOver(command):
		return command, true
	case !since.IsZero() && now.Sub(since) >= DefaultReapAgentWait:
		return command, false
	}
	return command, true
}
