// Package peekremote reaches another host's mw by ssh to peek at a session
// there. It is the adapter behind application.PeekRemote.
package peekremote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd"
)

// Remote runs `mw named-here` to run tests by name there, `mw peek --here` on the host a story is worked on, and
// `mw retry --worktree-state` to ask what its worktree there holds, and
// `mw retry` to have it bundle that work and give the claim back.
type Remote struct {
	// Reach is how this host reaches each other host: an ssh prefix by host
	// name (`ssh desktop`), the last word of it the host itself — config
	// [hands_hosts].
	Reach map[string]string
	// Gaps are the hosts left out of Reach, each with why: a cloud box whose
	// address could not be read.
	Gaps map[string]string
}

var (
	_ application.PeekRemote     = Remote{}
	_ application.WorktreeRemote = Remote{}
	_ application.NamedElsewhere = Remote{}
	_ application.MayorAnswers   = Remote{}
	_ application.CheckElsewhere = Remote{}
	_ application.BoxRunner      = Remote{}
)

// unattendedSSH keeps ssh from stopping to ask a question nobody is there to
// answer, and from holding a connection to a host that has died: it fails the ssh
// (exit 255) within about a minute of the host going silent (ServerAliveInterval
// 15 seconds, three missed answers), and a host that cannot be reached at all
// within 15 seconds (mw-d3n4ym0).
var unattendedSSH = []string{
	"-o", "BatchMode=yes",
	"-o", "ConnectTimeout=15",
	"-o", "ServerAliveInterval=15",
	"-o", "ServerAliveCountMax=3",
}

// Peek implements application.PeekRemote. The far end is run in a login shell,
// so that mw is on its PATH as it is for the person who logs in.
func (r Remote) Peek(ctx context.Context, host, storyID string) (string, error) {
	return r.run(ctx, host, "mw peek --here "+quote(storyID))
}

// WorktreeState implements application.WorktreeRemote: what the far end prints
// must say where the worktree is, or the host is taken not to have been asked.
func (r Remote) WorktreeState(ctx context.Context, host, storyID string) (application.WorktreeState, error) {
	text, err := r.run(ctx, host, "mw retry --worktree-state "+quote(storyID))
	if err != nil {
		return application.WorktreeState{}, err
	}
	return application.ParseWorktreeState(text)
}

// RetryThere implements application.WorktreeRemote: it runs mw retry on host, so
// that the host bundles its own worktree into its own vault clone and gives the
// claim back, and returns what that retry printed.
func (r Remote) RetryThere(ctx context.Context, host, storyID string, flags []string) (string, error) {
	command := "mw retry"
	for _, flag := range flags {
		command += " " + quote(flag)
	}
	return r.run(ctx, host, command+" "+quote(storyID))
}

// NextThere implements application.MayorAnswers: it runs mw next on host, which
// closes the story out where its branch, worktree and run record are, with the
// flags that carry the Mayor's word, and returns what it printed, also when it
// refused (its report is on its standard output, the refusal on its error).
func (r Remote) NextThere(ctx context.Context, host, storyID string, flags []string) (string, error) {
	command := "mw next " + quote(storyID)
	for _, flag := range flags {
		command += " " + quote(flag)
	}
	return r.runOut(ctx, host, command)
}

// CheckThere implements application.CheckElsewhere: it runs mw check on host,
// which checks the story where its worktree and branch are, with the flags of the
// call, and returns what it printed, also when the check did not pass (mw-gq6.1623).
func (r Remote) CheckThere(ctx context.Context, host, storyID string, flags []string) (string, error) {
	command := "mw check"
	for _, flag := range flags {
		command += " " + quote(flag)
	}
	return r.runOut(ctx, host, command+" "+quote(storyID))
}

// RunNamedOn implements application.NamedElsewhere: it runs mw named-here on
// host, which makes a landing of ref there and runs the tests by name, and reads
// how they came out from what it printed.
func (r Remote) RunNamedOn(ctx context.Context, host, rig, ref string, tests []string) (application.NamedRun, error) {
	command := "mw named-here " + quote(rig) + " " + quote(ref)
	for _, test := range tests {
		command += " " + quote(test)
	}
	text, err := r.run(ctx, host, command)
	if err != nil {
		return application.NamedRun{}, err
	}
	return application.ParseNamedHere(text)
}

// LandRoom implements application.BatchElsewhere's ask: it runs mw land <rig>
// --room on host, which says whether the rig is checked out there, whose gate
// holds its gate lock and its load, and reads that from what it printed.
func (r Remote) LandRoom(ctx context.Context, host, rig string) (application.BatchRoom, error) {
	text, err := r.run(ctx, host, "mw land "+quote(rig)+" --room")
	if err != nil {
		return application.BatchRoom{}, err
	}
	return application.ParseBatchRoom(host, text)
}

// LandHandOn implements application.BatchElsewhere's ask to hand on: it runs mw
// land <rig> --hand-on <word> ("ask" or "drop") on host, which writes or removes
// the ask that host's own landing of the rig reads (mw-gq6.2149).
func (r Remote) LandHandOn(ctx context.Context, host, rig, word string) error {
	_, err := r.run(ctx, host, "mw land "+quote(rig)+" --hand-on "+quote(word))
	return err
}

// LandArgv is the command that runs mw land <rig> on host over its ssh line, for
// a landing begun apart from the follower (apartproc.Landings.BeginOn), with
// --one, --only and --without as the scope names them.
func (r Remote) LandArgv(host, rig string, scope application.LandScope) ([]string, error) {
	command := "mw land " + quote(rig)
	if scope.One {
		command += " --one"
	}
	if len(scope.Only) > 0 {
		command += " --only " + quote(strings.Join(scope.Only, ","))
	}
	if len(scope.Without) > 0 {
		command += " --without " + quote(strings.Join(scope.Without, ","))
	}
	return r.argv(host, command)
}

// NightlyHandOn runs mw suite <rig> --hand-on <word> on host (mw timing <rig>
// --hand-on for the timing run, mw suite <rig> --shadow-hand-on for a shadow
// run), which writes or removes there the ask that the run of that kind hand
// itself on (mw-gq6.2153).
func (r Remote) NightlyHandOn(ctx context.Context, host, kind, rig, word string) error {
	var command string
	switch kind {
	case application.NightlySuiteKind:
		command = "mw suite " + quote(rig) + " --hand-on "
	case application.NightlyTimingKind:
		command = "mw timing " + quote(rig) + " --hand-on "
	case application.NightlyShadowKind:
		command = "mw suite " + quote(rig) + " --shadow-hand-on "
	default:
		return fmt.Errorf("no nightly run of the kind %q to hand on from %s", kind, host)
	}
	_, err := r.run(ctx, host, command+quote(word))
	return err
}

// readsHandOn is put before a run's command so that the run reads an ask to hand
// it on (application.HandOnEnv).
const readsHandOn = application.HandOnEnv + "=" + application.HandOnRead + " "

// NightlyArgv is the command that runs the nightly kind of rig on host over its
// ssh line ("suite": mw suite <rig> --file; "timing": mw timing <rig>), for a run
// begun apart from the follower (apartproc.Processes.BeginOn).
func (r Remote) NightlyArgv(host, kind, rig string) ([]string, error) {
	switch kind {
	case application.NightlySuiteKind:
		return r.argv(host, readsHandOn+"mw suite "+quote(rig)+" --file")
	case application.NightlyTimingKind:
		return r.argv(host, readsHandOn+"mw timing "+quote(rig))
	}
	return nil, fmt.Errorf("no nightly run of the kind %q to run on %s", kind, host)
}

// RunOn implements application.BoxRunner: it runs argv on box in a login shell,
// in the box's worktree directory (~/.mw-worktrees), and returns what it printed
// (standard output and standard error together) and its exit status. A command
// that exits non-zero is no error here; one that cannot be run at all (no way to
// reach the box, ssh itself failing with its status 255 aside) is, and so is
// one that was cut off, with what it had printed.
func (r Remote) RunOn(ctx context.Context, box string, argv []string) (string, int, error) {
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = quote(a)
	}
	command := `cd "$HOME/.mw-worktrees" && ` + strings.Join(words, " ")
	args, err := r.argv(box, command)
	if err != nil {
		return "", 0, err
	}
	cmd := boundcmd.Group(exec.CommandContext(ctx, args[0], args[1:]...))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := boundcmd.Ended(cmd.Run()); err != nil {
		var exit *exec.ExitError
		if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() >= 0 {
			return out.String(), exit.ExitCode(), nil
		}
		reach := strings.Join(strings.Fields(r.Reach[box]), " ")
		if why := ctx.Err(); why != nil {
			return out.String(), 0, fmt.Errorf("%s: the command was cut off: %w: %w", reach, why, err)
		}
		return out.String(), 0, fmt.Errorf("%s: %w", reach, err)
	}
	return out.String(), 0, nil
}

// argv is the ssh command that runs command on host, in a login shell.
func (r Remote) argv(host, command string) ([]string, error) {
	prefix := strings.Fields(r.Reach[host])
	if len(prefix) < 2 {
		if why := r.Gaps[host]; why != "" {
			return nil, fmt.Errorf("no way to reach %s: %s", host, why)
		}
		return nil, fmt.Errorf("no way to reach %s: set `%s = \"ssh <alias>\"` under [hands_hosts] in the config file", host, host)
	}
	args := append(append(append([]string{}, prefix[1:len(prefix)-1]...), unattendedSSH...), prefix[len(prefix)-1],
		"bash -lc "+quote(command))
	return append([]string{prefix[0]}, args...), nil
}

// run runs command on host over its ssh line and returns what it printed.
func (r Remote) run(ctx context.Context, host, command string) (string, error) {
	out, err := r.runOut(ctx, host, command)
	if err != nil {
		return "", err
	}
	return out, nil
}

// runOut is run that keeps what the command printed when it fails.
func (r Remote) runOut(ctx context.Context, host, command string) (string, error) {
	argv, err := r.argv(host, command)
	if err != nil {
		return "", err
	}
	prefix := strings.Fields(r.Reach[host])
	cmd := boundcmd.Group(exec.CommandContext(ctx, argv[0], argv[1:]...))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := boundcmd.Ended(cmd.Run()); err != nil {
		return stdout.String(), fmt.Errorf("%s: %w: %s", strings.Join(prefix, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// quote makes s one word for a shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
