package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/bdprogram"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/procs"
	"github.com/Jonathan-A-White/millwright/infrastructure/tmux"
)

// bdRealEnv names the bd that mw bd runs. The bd a Builder session finds first
// on its PATH is a script that runs mw bd, so the real one is named for it.
const bdRealEnv = "MW_BD_REAL"

// bdWaitFlag and bdWaitEnv set how long mw bd waits for its turn and for quiet
// (mw-gq6.568). The flag counts only as mw bd's first argument, so that no flag
// of bd's own is taken from it; every other argument goes to bd as given.
const (
	bdWaitFlag = "--mw-wait"
	bdWaitEnv  = "MW_BD_WAIT"
)

// bdWaitFrom reads the wait limit from a leading --mw-wait flag, or the
// environment, and returns the arguments left for bd. A zero duration given is
// no waiting (negative to BdRetry); no duration given is its default.
func bdWaitFrom(args []string, env string) (time.Duration, []string, error) {
	text, left := env, args
	if len(args) > 0 {
		switch {
		case args[0] == bdWaitFlag && len(args) > 1:
			text, left = args[1], args[2:]
		case strings.HasPrefix(args[0], bdWaitFlag+"="):
			text, left = strings.TrimPrefix(args[0], bdWaitFlag+"="), args[1:]
		case args[0] == bdWaitFlag:
			return 0, nil, fmt.Errorf("%s needs a duration, such as 30s", bdWaitFlag)
		}
	}
	if text == "" {
		return 0, left, nil
	}
	d, err := time.ParseDuration(text)
	if err != nil || d < 0 {
		return 0, nil, fmt.Errorf("%s %q is not a duration such as 30s (0 waits for nothing)", bdWaitFlag, text)
	}
	if d == 0 {
		d = -1
	}
	return d, left, nil
}

// newBdQuiet is the table of processes mw bd looks at for another bd or a sync;
// a test replaces it so that no bd of the machine it runs on is waited for.
var newBdQuiet = func() application.UserProcesses { return procs.Table{} }

// bdOwnDir is the beads directory this mw bd works on: the -C of its arguments,
// else the directory it runs in; "" when that cannot be told.
func bdOwnDir(args []string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return application.BdBeadsDir(args, cwd)
}

// bdTurn is this host's turn to run a bd in, kept beside the sync lock. A host
// with no home directory keeps none, and bd waits only for quiet.
func bdTurn(args []string) application.BdTurn {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return hostlock.NewBdTurn(filepath.Join(home, SyncLockStateDir), "mw bd "+strings.Join(args, " "))
}

// hostBdLockNotes is where this host keeps what a mw bd leaves for mw next when
// a close of formula steps gave up on the bd lock (mw-gq6.1505), beside the bd
// turn. A host with no home directory keeps none.
func hostBdLockNotes() application.BdLockNotes {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return hostlock.NewBdLockNotes(filepath.Join(home, SyncLockStateDir))
}

// newBdCmd builds `mw bd <bd arguments>`: the real bd, run again when it meets a
// passing fault of the beads server. The Builder's session finds it as `bd`.
func newBdCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "bd <bd arguments>",
		Short: "Run bd, again when it meets a passing fault of the beads server",
		Long: "bd runs the real bd with the arguments it is given, and when bd fails on a passing fault of the\n" +
			"beads server (dolt server unreachable, connection refused, i/o timeout, write commit result\n" +
			"indeterminate) it waits and runs it again, for up to two minutes. A close or a comment that bd\n" +
			"said was indeterminate is checked on the bead first, so that it is never written twice; a create is\n" +
			"never run again. Dolt's error 1213 (serialization failure: another client committed first) wrote\n" +
			"nothing, so any command, a create too, is run again, up to three more times after short waits.\n" +
			"A command that still fails leaves with bd's status and says which fault it met.\n\n" +
			"A bd list --parent <id> with --limit 0 (or -n 0, unbounded), with a limit above " + strconv.Itoa(application.BdBigParentChildren) + ", or with neither\n" +
			"a limit nor --all, and any bd ready --parent <id>, of a parent with more than " + strconv.Itoa(application.BdBigParentChildren) + " children is refused,\n" +
			"naming the faster command (mw brief <id>) and the bounded form, and nothing is run: one such list stalled bd\n" +
			"for every seat on the host for 25 minutes, and another for over 15 (mw-gq6.1504, mw-gq6.994, mw-gq6.1916).\n" +
			"List a page (--all --limit 50) or read a map with mw brief <map>. A parent of " + strconv.Itoa(application.BdBigParentChildren) + " children or\n" +
			"fewer, and a parent that cannot be counted, are listed as before.\n\n" +
			"Three writes to a story a Builder has claimed (in progress, or holding a live claim lease) are refused,\n" +
			"naming the claimer, and nothing is written: a hold (bd update <id> --status deferred or blocked), which would\n" +
			"leave that run held mid-work; setting it open (--status open), which would let it be dispatched a second\n" +
			"time; and rewriting its acceptance (--acceptance), which was recorded at the claim, so mw next would refuse\n" +
			"the finished work (mw note <id> --to-builder tells the Builder what changed). " + application.BdOverClaimFlag + " \"<why>\" lets the\n" +
			"write land and writes the why on the bead as an " + application.OverClaimPrefix + " comment and, when a session works the story,\n" +
			"types a line saying so into it, as mw note --to-builder does (a line that cannot be typed is said on stderr\n" +
			"and the write stands); bd never sees the flag. A bead nobody has claimed, a closed one, and one that cannot\n" +
			"be read are written as before.\n\n" +
			"A bd create (or new) with --parent is run with --no-inherit-labels added, because bd hands a parent's\n" +
			"labels (his-priority, hitl) down to the child, and a child filed by a Clerk or the Mayor would then say the\n" +
			"Governor set what he never saw (mw-gq6.2091). " + application.BdInheritLabelsFlag + " keeps the parent's labels; bd never sees it.\n\n" +
			"A comment (bd comment, bd comments add) that opens " + application.VerifiedWord + " on a bead with a HOW TO CHECK IT for the\n" +
			"Governor and no " + application.VerifiedWord + " yet is refused, unless it says it is his use or the Governor's, and\n" +
			"nothing is written: that word records the landing as verified by his use, so open a factory's own\n" +
			"check with " + application.VerifiedNoteSuggestion + " instead (mw-gq6.2097).\n\n" +
			"A Builder's session runs it as `bd`, through a script ahead of the real bd on its PATH. The real bd\n" +
			"is named in " + bdRealEnv + ", or is the first bd on PATH.\n\n" +
			"Before it runs bd it waits for this host's turn (one mw bd at a time) and for quiet: no other bd\n" +
			"and no mw sync running (a bd of a test suite's throwaway vault in the temporary directory is not\n" +
			"counted, nor is a bd of another beads directory, by its -C or where it runs). It waits for up to two minutes; a leading " + bdWaitFlag + " <duration> (or " + bdWaitEnv + ")\n" +
			"changes that, 0 waits for nothing. When the limit passes it runs no bd, exits 1 and names the process\n" +
			"it waited for and the mw bd command to run again; a close of formula steps that gives up so leaves a note,\n" +
			"and mw next then names the steps' close as lost to the bd lock, not as steps left open. bd's own environment and exit status are the caller's.",
		DisableFlagParsing: true,
		SilenceUsage:       true,
		SilenceErrors:      true,
		RunE: func(cmd *cobra.Command, args []string) error {
			real := os.Getenv(bdRealEnv)
			if real == "" {
				found, err := exec.LookPath("bd")
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "mw bd: there is no bd to run: %v\n", err)
					return &handedOffExit{code: 1}
				}
				real = found
			}
			wait, args, err := bdWaitFrom(args, os.Getenv(bdWaitEnv))
			if err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "mw bd: %v\n", err)
				return &handedOffExit{code: 1}
			}
			exit, err := application.BdRetry{
				Program:   bdprogram.Program{Path: real},
				Turn:      bdTurn(args),
				Quiet:     newBdQuiet(),
				QuietWait: wait,
				Dir:       bdOwnDir(args),
				LockNotes: hostBdLockNotes(),
				ReadFile:  os.ReadFile,
				Typer:     overClaimTyper(args, cmd.ErrOrStderr()),
				Out:       cmd.OutOrStdout(),
				Err:       cmd.ErrOrStderr(),
			}.Run(cmd.Context(), args)
			if err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "mw bd: %v\n", err)
				return &handedOffExit{code: 1}
			}
			if exit != 0 {
				return &handedOffExit{code: exit}
			}
			return nil
		},
	}
}

// overClaimTyper is how a hold over a claim reaches the Builder's live session:
// this host's sessions, and ssh for a story on another host, as mw note
// --to-builder types (mw-gq6.2106). Only a call that gives --over-claim reads the
// host; any other, and a host that cannot be read, gets a typer that types nothing.
func overClaimTyper(args []string, errs io.Writer) application.BuilderTyper {
	for _, arg := range args {
		if arg == application.BdOverClaimFlag || strings.HasPrefix(arg, application.BdOverClaimFlag+"=") {
			host, err := config.Host()
			if err != nil {
				return application.BuilderTyper{}
			}
			return application.BuilderTyper{Host: host, Runner: tmux.New(), Reach: lazyBuilderReach{out: errs}}
		}
	}
	return application.BuilderTyper{}
}
