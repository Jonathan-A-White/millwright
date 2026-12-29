package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newCheckCmd builds `mw check`: the checks mw next makes before it lands a
// story, run on a story's branch by the session working it. It is read-only —
// it writes nothing to the tracker, the ledger, the vault or git — and it exits
// non-zero when any check fails.
func newCheckCmd() *cobra.Command {
	var noSlot, whole, background, logIsStdout, partWorker, specsWorker, gateWorker bool
	var part int
	cmd := &cobra.Command{
		Use:   "check <story-id>",
		Short: "Run the checks mw next makes before landing a story, on its branch, and change nothing",
		Long: "check runs what mw next would refuse a story's branch for, while the session that is working the\n" +
			"story can still do something about it: the branch must hold commits, none of those commits may be\n" +
			"signed by a machine, every step of the story's formula must be closed, and the rig's own tests\n" +
			"must pass in the story's worktree. Each refusal is printed as mw next would word it, all of them\n" +
			"at once rather than the first only, and check exits non-zero when there is any.\n\n" +
			"check is read-only: it writes no comment, run state or ledger line, commits nothing in the vault\n" +
			"(bar the story's check log, below),\n" +
			"and does not fetch, merge or push. The two things it takes are the rig's merge slot, around the\n" +
			"rig's tests, so that a close-out's tests and a check's on one rig do not run at once and starve\n" +
			"each other, and then this host's gate lock, the one a close-out's gate takes, so that one gate-weight\n" +
			"run goes at a time on the host whoever asked for it (mw-gq6.906). In the foreground it waits for both\n" +
			"together, nine minutes at most, under the 600 seconds a tool call is given by default, saying every minute who\n" +
			"holds each and since when. A wait that runs out keeps this check's place in the queue for ten\n" +
			"minutes and ends with one line (exit 0, nothing run): what is still held, by whom and since when,\n" +
			"'your place N of M in the queue is kept for 10 minutes: run the same command again to go on\n" +
			"waiting'. Run the same command again, in a fresh call, as often as the session allows: it takes up\n" +
			"the same place, not the back of the queue (mw-gq6.939). --wait 40m (or --background, which gives it\n" +
			"40 minutes) is the long wait for a call that is not cut off: a wait that outlasts it ends with one\n" +
			"line saying the wait limit was reached, with no place kept and nothing run. When the story's formula step\n" +
			"'Run the full build, tests and vet' is still open, that line names it by its id and says to close it with\n" +
			"bd -C <vault> close <id> --reason \"gate left to the close-out: <the check's log>\", to close the remaining steps\n" +
			"your own runs prove, to write the closing comment and to end the turn: mw next runs the gate itself\n" +
			"(mw-gq6.1557); with no such step open it says to comment naming the holder and hand back at once.\n" +
			"A foreground check that gets the gate lock when the rig's usual gate on this host (the vault's gate\n" +
			"times) would not end inside the call's budget (540 seconds of the default 600) does not start the gate: it gives the lock back,\n" +
			"keeps its place for ten minutes and says the gate needs about so long and only so long is left in\n" +
			"this call, to run the same command again (mw-gq6.940); a gate longer than a whole call is started.\n" +
			"--no-slot skips both waits. mw check --part N does not take the gate lock.\n\n" +
			"check treats a busy host as the close-out does (mw-gq6.228): it waits, up to the close-out's bound,\n" +
			"for the host to calm before the tests, and runs tests that failed while it was busy once more when\n" +
			"it has calmed, reporting only a second failure and saying it ran twice.\n\n" +
			"Every check also writes its whole output to runs/<story>/check-<attempt>.log in the vault, named\n" +
			"for its story and attempt so that no other story's check can overwrite it. --background starts the\n" +
			"check detached, writing that log, prints the log's path and returns at once: the tests can outlast\n" +
			"a tool call's time limit, and the verdict is the last lines of the log when the check is done.\n" +
			"A check that passes on a clean worktree names the commit it passed at on a tip line just before\n" +
			"its verdict: on a rig that lands in batches, mw next closing out that very commit trusts it and\n" +
			"does not run the rig's tests again, and its ledger line says so (plans/0117).\n\n" +
			"Two of the checks read the branch's diff, before the formula and the tests: a file the branch adds that\n" +
			"is build output or very large (an executable at the repo root, over 2 MB outside testdata), and a\n" +
			"git+ssh:// line the branch adds to any package-lock.json (mw-gq6.740, mw-fof4qr). npm writes one when it\n" +
			"locks a github:<owner>/<repo>#<sha> dependency, and a host with no GitHub SSH key cannot npm ci it;\n" +
			"the refusal quotes the line(s) and the one fix, sed -i 's#git+ssh://git@github.com/#git+https://github.com/#g'\n" +
			"<file>. Lines the target branch already holds are not the story's and are not refused.\n\n" +
			"It does not read the session's result, which is not written\n" +
			"until the session ends, and it does not try the merge, so a branch that passes here can still be\n" +
			"stopped by a conflict or by the other host's work. The commits are counted against the target\n" +
			"branch as the rig last saw the remote's.\n\n" +
			"A rig whose file in the vault names changelog_check (a command line) also has it run, before the tests, in a\n" +
			"throwaway worktree of the branch with the story's What's new line (its title when it has none yet) written\n" +
			"into changelog_files as the landing writes it, so that a test of the shown text fails here and not in the\n" +
			"batch (mw-gq6.1610); mw next runs it too, whatever earlier pass it trusts.\n\n" +
			"A rig whose config file has a [data_parts.<rig>] table (paths and command, mw-gq6.1589) gates a story whose every\n" +
			"changed file is inside its paths by the command alone, as one part named \"data scope\": the check says so in its\n" +
			"first lines, mw check <story> --part 1 runs it, and mw next trusts its pass at the tip. One file outside\n" +
			"the paths, or no table, and the rig's whole gate and parts are run as before; the batch gate never reads it.\n\n" +
			"A rig whose config file says [builder_gate] <rig> = \"related\" (mw-svhwiaj.3) gates every other story by the\n" +
			"tests its change reaches: its [related_tests] line, given the files the branch changed, as one part named\n" +
			"\"reached\". The check says so in its first lines, mw check <story> --part 1 runs it, and mw next trusts its\n" +
			"pass at the tip. --whole runs every part of the rig's gate instead (and in place of a data scope), and\n" +
			"a rig that lands in batches trusts that as before. A branch that leaves no file for the line, or a rig with no line in force, is\n" +
			"gated whole, and the check says why. A step of an epic branch (its branch is epic/<epic id>) of a rig\n" +
			"that names a [related_tests] line is gated that way with no key (mw-svhwiaj.10): the files are those changed\n" +
			"since the epic branch, and the story that lands the epic on main runs the whole gate.\n\n" +
			"A rig whose whole gate outruns a foreground tool call's 600 seconds (the default cap) is named as parts in the host's\n" +
			"config file (the [test_parts.<rig>] tables, mw-gq6.567). mw check <story> --part N then runs part N\n" +
			"alone, after the same wait for a calm host a whole check makes (up to nine minutes, ending in one line\n" +
			"naming the load and the part to run again), and keeps what it said at the branch's tip. A part that failed while\n" +
			"the host was at twice its cores or more is run once more when it has calmed, and only that second run counts,\n" +
			"as a whole check's tests are, saying it ran twice (mw-gq6.1060);\n" +
			"run it once for each part, each as a call of its own, and then mw check <story> with no --part: that\n" +
			"runs none of the gate again, it reads the parts' records and reports the whole gate green, or names\n" +
			"each part that failed or was not run at this commit, with the call that runs it. A part that only\n" +
			"runs tools in the worktree (npm ci, npm run typecheck|lint|build, npx vitest, go build|vet|test)\n" +
			"takes no merge slot; any other part waits up to nine minutes for it while a landing holds it, saying\n" +
			"each minute who holds it and since when, and then says to run the same part again, with its place in\n" +
			"the queue kept for ten minutes (mw-gq6.814, mw-gq6.939). A part that passed keeps how long it took,\n" +
			"by part number and host, in the story's run (check-<attempt>-part-<n>.took); a part that waited for\n" +
			"the slot and wins it with less of the call's budget left than that part's usual time on\n" +
			"this host (the median of its last ten runs) is not started: it gives the slot back, keeps its place\n" +
			"and says what it needs and what is left, to run the same part again (mw-gq6.944).\n" +
			"A part that takes no merge slot is run by a process of its own that outlives the call (mw-gq6.1029), and\n" +
			"so is a part that takes the slot and either has no figure on this host (mw-gq6.1331) or usually takes\n" +
			"a whole call or longer (mw-gq6.1289): that process waits for the slot itself and holds it until the part is done:\n" +
			"the call waits for it for what is left of its budget (540 seconds), then ends with one line saying the part is\n" +
			"still running and that `mw check <story> --part N` waits for it, which finds the process and does not\n" +
			"start the part again; when the part is done that call says what it said and exits non-zero if it failed.\n" +
			"The changed specs of a whole check kept to a call are run the same way (mw-gq6.988): by a process of\n" +
			"its own, which takes the merge slot and gate lock itself and keeps what the specs said in\n" +
			"check-<attempt>-specs.result. A call that ends before the specs do says where that verdict will be, and\n" +
			"`mw check <story>`, run again, reads it without running the rig's tests or the specs again.\n" +
			"A whole check kept to a call whose rig's gate usually takes at least the whole call on this host is\n" +
			"run the same way (mw-gq6.1273): the whole check, as a process of its own that takes the merge slot\n" +
			"and gate lock itself and keeps its verdict in check-<attempt>-gate.result (what it prints is in\n" +
			"check-<attempt>-gate.out). A call that ends before it does says so in one line, and `mw check <story>`,\n" +
			"run again, waits for it and reads the verdict without running the rig's gate again.\n\n" +
			"A rig whose file says builder_call = \"55m\" (10m to 55m) gives its Builders' sessions one Bash call of that\n" +
			"length (BASH_MAX_TIMEOUT_MS in their environment, mw-t5shinh.14). A check that finds that variable\n" +
			"larger than the default 600 seconds spends the call less 50 seconds: every wait above (the slot, the\n" +
			"gate lock, a calm host, a part or the specs still running) may take as much, and the 540 seconds and\n" +
			"nine minutes are what it keeps to when the variable is unset. A place is kept ten minutes either way.\n\n" +
			"A story worked on another host (named so by its claim or its path) whose branch is not in this host's\n" +
			"checkout is checked there instead (mw-gq6.1623): mw check <story> with the same --part, --wait and\n" +
			"--no-slot is run on that host over ssh, as mw retry reaches it, and what it printed is shown; nothing is\n" +
			"checked or kept here, and the exit is non-zero when the check there did not pass.\n\n" +
			"check reads the tracker through the Builder's bd script (mw bd) with MW_BD_WAIT=0, so it does not wait for\n" +
			"another session's bd to end before it starts, a --part N included (mw-gq6.1979).\n\n" +
			"The formula's last step is normally still open when a session runs check, so a session runs it\n" +
			"after committing and closes that step once nothing else is refused.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// The Builder's call began when this command did: the configuration, the
			// vault's reads and every tracker call of a loaded host come out of its
			// budget (mw-gq6.1251).
			callBegan := time.Now() //mw:realclock the real start of the command, which the call's waits are measured from
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			if background {
				_, err := application.CheckBackground{
					Tracker: checkGateway(dir, host),
					Logs:    mwVault(dir, host),
					Starter: checkStarter{noSlot: noSlot, whole: whole, wait: checkBackgroundWait(cmd)},
					Out:     cmd.OutOrStdout(),
				}.Run(cmd.Context(), args[0])
				return err
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			if partWorker && part < 1 {
				return fmt.Errorf("--part-worker runs a part, so it needs --part N")
			}
			if specsWorker && (part > 0 || partWorker) {
				return fmt.Errorf("--specs-worker runs the changed specs of a whole check, so it takes no --part")
			}
			if gateWorker && (part > 0 || partWorker || specsWorker || !cmd.Flags().Changed("wait")) {
				return fmt.Errorf("--gate-worker runs a whole check as the process a check kept to a call started for it, so it takes no --part and needs --wait")
			}

			var slot application.MergeSlot
			var gateLock application.GateLock
			var gateExpected func(ctx context.Context, rigName string) time.Duration
			var partExpected func(ctx context.Context, rigName string, part int) time.Duration
			if !noSlot {
				gateLock = hostGateLock()
				bench, err := config.Benchmark()
				if err != nil {
					return err
				}
				book := vault.Benchmarks{Vault: mwVault(dir, host)}
				gateExpected = func(ctx context.Context, rigName string) time.Duration {
					history, err := book.Recent(ctx)
					if err != nil {
						return 0
					}
					return application.GateExpectedFor(history, rigName, host, benchmarkLimits(bench))
				}
				partExpected = func(ctx context.Context, rigName string, n int) time.Duration {
					history, err := vault.PartTimes{Vault: mwVault(dir, host)}.RecentParts(ctx)
					if err != nil {
						return 0
					}
					return application.GatePartExpectedFor(history, rigName, host, n, benchmarkLimits(bench))
				}
				slot = hostSlots(
					gateScaledSlotWait(vault.Benchmarks{Vault: mwVault(dir, host)}, rigs, host, benchmarkLimits(bench)),
					rig.WithSlotNotice(func(said string) { fmt.Fprint(cmd.ErrOrStderr(), said) }))
			}
			worktrees := rig.New()
			var modes application.TranscriptModes
			if projects, err := claude.DefaultProjectsRoot(); err == nil {
				modes = claude.NewTranscripts(projects)
			}
			checks, err := landingChecks(dir, gateCommands{parts: true})
			if err != nil {
				return err
			}
			// The call this check is run in: the harness's 600 seconds, or the longer
			// one the Builder's rig gave it (BASH_MAX_TIMEOUT_MS, mw-t5shinh.14).
			call := checkCallLimits()
			waitLimit, handBackAtOnce, keepPlace := checkWaitLimit(cmd, part, call)
			callBudget := checkCallBudget(cmd, keepPlace, call)
			k := application.Check{
				Tracker:        checkGateway(dir, host),
				BdLocks:        hostBdLockNotes(),
				Landing:        worktrees,
				Checks:         checks,
				SpecChecks:     checks,
				NamedChecks:    checks,
				Changes:        worktrees,
				AddedLines:     worktrees,
				Rules:          mwVault(dir, host),
				Slot:           slot,
				GateLock:       gateLock,
				Parts:          checks,
				Records:        mwVault(dir, host),
				KeepFirstRuns:  true,
				Vault:          dir,
				Part:           part,
				Whole:          whole,
				PartSlotWait:   waitLimit,
				HandBackAtOnce: handBackAtOnce,
				KeepPlace:      keepPlace,
				CallBudget:     callBudget,
				CallBegan:      callBegan,
				GateExpected:   gateExpected,
				PartExpected:   partExpected,
				Load:           hostload.Proc{},
				Modes:          modes,
				Host:           host,
				Rigs:           rigs,
				Out:            cmd.OutOrStdout(),
				There:          sshChecks{out: cmd.ErrOrStderr()},
				ThereFlags:     checkThereFlags(cmd, part, noSlot),
			}
			if !logIsStdout {
				k.Logs = mwVault(dir, host)
			}
			// A whole check's waits do not count what this host gave way, read from its
			// own give-way record (mw-gq6.1458).
			k.GaveWay = hostGiveWaySpans()
			// A --part that takes no merge slot is run by a process of its own, so a
			// part that outruns this call goes on (mw-gq6.1029).
			k.PartWorker = partWorker
			if part > 0 && !partWorker {
				k.PartStarter = partProcess{whole: whole}
			}
			// The changed specs of a whole check kept to this call are run by a process
			// of its own too, so that specs that outrun the call keep their verdict
			// (mw-gq6.988).
			k.SpecsWorker = specsWorker
			if part == 0 && !specsWorker && callBudget > 0 {
				k.SpecsStarter = specsProcess{noSlot: noSlot, whole: whole}
			}
			// A whole check whose rig's gate usually takes longer than this whole call
			// is run by a process of its own, so that the gate is not cut off with the
			// call and the gate lock held (mw-gq6.1273).
			k.GateWorker = gateWorker
			if part == 0 && !specsWorker && !gateWorker && callBudget > 0 {
				k.GateStarter = gateProcess{noSlot: noSlot, whole: whole}
			}
			_, err = k.Run(cmd.Context(), args[0])
			return err
		},
	}
	cmd.Flags().BoolVar(&background, "background", false, "start the check detached, writing its whole output to runs/<story>/check-<attempt>.log in the vault, print that log's path and return at once")
	cmd.Flags().BoolVar(&logIsStdout, "log-is-stdout", false, "the output of this check is already being written to the story's log (set by --background)")
	_ = cmd.Flags().MarkHidden("log-is-stdout")
	cmd.Flags().BoolVar(&partWorker, "part-worker", false, "run part N alone as the process a --part call started for it: no wait for a calm host or the slot (set by mw check --part)")
	_ = cmd.Flags().MarkHidden("part-worker")
	cmd.Flags().BoolVar(&specsWorker, "specs-worker", false, "run the rig's changed specs alone as the process a whole check started for them: waits for the merge slot and gate lock itself, and keeps what the specs said (set by mw check)")
	_ = cmd.Flags().MarkHidden("specs-worker")
	cmd.Flags().BoolVar(&gateWorker, "gate-worker", false, "run the whole check as the process a check kept to a call started for it, its rig's gate being longer than the call: keeps its verdict for that check to read and writes no check log of its own (set by mw check)")
	_ = cmd.Flags().MarkHidden("gate-worker")
	cmd.Flags().IntVar(&part, "part", 0, "run part N of the rig's gate alone, for a rig whose host names its gate as parts, and keep what it said; a check with no --part then reports the whole gate from the parts' records")
	cmd.Flags().BoolVar(&whole, "whole", false, "gate the story by every part of the rig's gate, also when it is one the host gates by one part alone: the tests its change reaches ([builder_gate]) or its data scope ([data_parts.<rig>]); with --part N, part N of the rig's own")
	cmd.Flags().Duration("wait", CheckWait, "the most a check queues for the rig's merge slot, this host's gate lock and a calm host together: nine minutes in the foreground (the call's budget in a rig's longer call), ending with the place kept and a line to run it again; a whole check given this (or --background, 40m) ends with the wait limit reached and, while the formula step of the gate is open, a line to close it as left to the close-out and end the turn (mw next runs the gate), else a line to hand back; when the tests of such a check pass, the changed specs get as long again")
	cmd.Flags().BoolVar(&noSlot, "no-slot", false, "run the rig's tests without taking the rig's merge slot, so without waiting for a close-out's gate")
	return cmd
}

// checkGateway is the beads gateway mw check reads the tracker through. A
// Builder's bd is a script that runs mw bd, which waits up to two minutes for
// every other bd on the host to end before it runs one; a `bd list --parent ...`
// of another session kept a check (a --part N too) from starting for that long
// and then failed it (mw-gq6.1979). A check only reads, so its bd calls are told
// to wait for nothing: mw bd still runs them again on a passing fault of the
// beads server.
func checkGateway(dir, host string) *beads.Gateway {
	return readOnlyGateway(dir, host)
}

// CheckWait is how long a whole mw check queues for the host's gate lock, the
// rig's merge slot and a calm host together when it is given --wait or started
// with --background: past the longest gate a Builder is likely to queue behind
// (mw-gq6.938), where nine minutes handed the check back to be tried again at the
// back of the queue. A foreground call is not given it (mw-gq6.939): the tool that
// runs it is cut off at 600 seconds (its default cap) with no words.
const CheckWait = 40 * time.Minute

// checkWaitLimit is the limit of the check's waits, whether a wait that runs out
// tells the Builder to hand back at once, and how long its place in the queue is
// kept when it does not.
//
// A foreground check, whole or a --part N, waits the nine minutes it has always
// had, under the 600 seconds a Builder's tool call is cut off at by default (or,
// when BASH_MAX_TIMEOUT_MS raises that cap, the call's budget, call.Wait); a wait that runs out
// keeps the check's place in the queue for ten minutes and ends in one line saying
// to run the same command again (mw-gq6.939). A whole check given --wait is the
// long wait: it takes that limit and, when it runs out, says the limit was reached
// and to hand back, with no place kept.
func checkWaitLimit(cmd *cobra.Command, part int, call application.CheckCallLimits) (limit time.Duration, handBackAtOnce bool, keep time.Duration) {
	given := cmd.Flags().Changed("wait")
	limit, _ = cmd.Flags().GetDuration("wait")
	if !given {
		limit = call.Wait
	}
	if part == 0 && given {
		return limit, true, 0
	}
	// A part's worker outlives the call, so no Builder's next call is there to
	// take a place kept for it up: it keeps none (mw-gq6.1508).
	if worker, _ := cmd.Flags().GetBool("part-worker"); worker {
		return limit, false, 0
	}
	return limit, false, call.Keep
}

// checkWorkerFlags are the flags of the processes a check kept to a call starts
// to outlive it: partProcess, specsProcess and gateProcess.
var checkWorkerFlags = []string{"part-worker", "specs-worker", "gate-worker"}

// checkCallBudget is how much of a Builder's foreground call the check keeps to:
// the call's budget for a check run in the call, which is one whose place in the
// queue is kept (keep, from checkWaitLimit), and none for any other. Only a
// foreground check is cut off with its call: a whole check given --wait and
// --background are the long wait of a call that is not (mw-gq6.940), and a
// --part is a foreground call (mw-gq6.944) but for the worker it starts. A
// worker process, of a part, the specs or the whole gate, outlives the call that
// started it, so no call's clock cuts it off, and its waits do not count what the
// host gave way (mw-gq6.1479).
func checkCallBudget(cmd *cobra.Command, keep time.Duration, call application.CheckCallLimits) time.Duration {
	for _, flag := range checkWorkerFlags {
		if worker, _ := cmd.Flags().GetBool(flag); worker {
			return 0
		}
	}
	if keep <= 0 {
		return 0
	}
	return call.Budget
}

// checkCallLimits are the times a foreground check keeps to, from the
// BASH_MAX_TIMEOUT_MS of its own environment: today's when it says nothing, the
// longer call's less 50 seconds when a rig gave its Builders one (builder_call).
func checkCallLimits() application.CheckCallLimits {
	return application.CheckCallLimitsFor(os.Getenv(application.BashMaxTimeoutEnv))
}

// checkBackgroundWait is how long a check started with --background waits: --wait
// when the Builder gave it, else the long forty minutes, since the detached check
// has no tool call to fit.
func checkBackgroundWait(cmd *cobra.Command) time.Duration {
	wait, _ := cmd.Flags().GetDuration("wait")
	return wait
}

// checkStarter implements application.CheckStarter: it runs this same mw as
// `mw check <story>` in a session and process group of its own, so that it
// outlives the tool call that asked, with its output appended to the story's log.
type checkStarter struct {
	noSlot bool
	whole  bool
	// wait is --wait for the detached check: the Builder's, else CheckWait.
	wait time.Duration
}

func (s checkStarter) Start(_ context.Context, storyID, logPath string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding mw to run the check with: %w", err)
	}
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("opening the log %s: %w", logPath, err)
	}
	defer log.Close()
	args := []string{"check", storyID, "--log-is-stdout"}
	if s.noSlot {
		args = append(args, "--no-slot")
	}
	if s.whole {
		args = append(args, "--whole")
	}
	if s.wait > 0 {
		args = append(args, "--wait", s.wait.String())
	}
	// Not exec.CommandContext: the check is meant to outlive the context it was
	// started in.
	cmd := exec.Command(self, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the check: %w", err)
	}
	// Nobody waits for it: let go of it rather than leave a zombie of this process.
	return cmd.Process.Release()
}

// specsProcess implements application.SpecsStarter: it runs this same mw as
// `mw check <story> --specs-worker` in a session of its own, so that it outlives
// the tool call that asked, with its output appended to the file named. The
// process waits for the slot and gate lock as long as a --wait check does.
type specsProcess struct{ noSlot, whole bool }

func (s specsProcess) Start(_ context.Context, storyID, logPath string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("finding mw to run the changed specs with: %w", err)
	}
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", logPath, err)
	}
	defer log.Close()
	args := s.args(storyID)
	// Not exec.CommandContext: the specs are meant to outlive the context they were
	// started in.
	cmd := exec.Command(self, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("starting the changed specs: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// args are what the specs process is run with, after mw.
func (s specsProcess) args(storyID string) []string {
	args := []string{"check", storyID, "--specs-worker", "--wait", CheckWait.String()}
	if s.noSlot {
		args = append(args, "--no-slot")
	}
	if s.whole {
		args = append(args, "--whole")
	}
	return args
}

// Alive says whether the process Start returned is still running: not ended, and
// not a pid some other process has since been given.
func (specsProcess) Alive(pid int) bool { return processAlive(pid, "--specs-worker") }

// LiveWorkers implements application.PartWorkerFinder: the changed-specs workers of
// the story this host runs, by their command lines, whatever the specs' .run says
// (mw-gq6.2023). The part number is none.
func (specsProcess) LiveWorkers(storyID string, _ int) []int {
	return hostload.Proc{}.SpecsWorkersOf(storyID)
}

// gateProcess implements application.GateStarter: it runs this same mw as
// `mw check <story> --gate-worker --wait 40m` in a session of its own, so that it
// outlives the tool call that asked, with its output appended to the file named.
type gateProcess struct{ noSlot, whole bool }

func (s gateProcess) Start(_ context.Context, storyID, logPath string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("finding mw to run the check with: %w", err)
	}
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", logPath, err)
	}
	defer log.Close()
	args := s.args(storyID)
	// Not exec.CommandContext: the check is meant to outlive the context it was
	// started in.
	cmd := exec.Command(self, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("starting the check: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// args are what the gate process is run with, after mw.
func (s gateProcess) args(storyID string) []string {
	args := []string{"check", storyID, "--gate-worker", "--wait", CheckWait.String()}
	if s.noSlot {
		args = append(args, "--no-slot")
	}
	if s.whole {
		args = append(args, "--whole")
	}
	return args
}

// Alive says whether the process Start returned is still running: not ended, and
// not a pid some other process has since been given.
func (gateProcess) Alive(pid int) bool { return processAlive(pid, "--gate-worker") }

// LiveWorkers implements application.PartWorkerFinder: the gate workers of the
// story's whole check this host runs, by their command lines, whatever the gate's
// .run says (mw-gq6.2023). The part number is none.
func (gateProcess) LiveWorkers(storyID string, _ int) []int {
	return hostload.Proc{}.GateWorkersOf(storyID)
}

// partProcess implements application.PartStarter: it runs this same mw as
// `mw check <story> --part N --part-worker` in a session of its own, so that it
// outlives the tool call that asked, with its output appended to the file named.
type partProcess struct{ whole bool }

func (p partProcess) Start(_ context.Context, storyID string, part int, logPath string, takesSlot bool) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("finding mw to run the part with: %w", err)
	}
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", logPath, err)
	}
	defer log.Close()
	// Not exec.CommandContext: the part is meant to outlive the context it was
	// started in.
	cmd := exec.Command(self, p.args(storyID, part, takesSlot)...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("starting the part: %w", err)
	}
	// While this call lives, wait for the process so that it does not stay a
	// zombie that still looks alive; once this call is gone init does.
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// args are what the part's process is run with, after mw.
func (p partProcess) args(storyID string, part int, takesSlot bool) []string {
	args := []string{"check", storyID, "--part", strconv.Itoa(part), "--part-worker"}
	if takesSlot {
		// A part that takes the merge slot waits for it itself, for as long as a
		// check not kept to a call does (mw-gq6.1289).
		args = append(args, "--wait", CheckWait.String())
	} else {
		args = append(args, "--no-slot")
	}
	if p.whole {
		args = append(args, "--whole")
	}
	return args
}

// Kill stops the part's process and everything in its group (Start made it the
// leader of a session of its own): the worker is told to stop first, so that it
// stops the command it runs, which keeps a group of its own, and the group is
// killed outright once the process is gone or has not gone in killWait.
func (partProcess) Kill(pid int) error { return killGroup(pid, processAliveAny, killWait) }

// killWait is how long a process told to stop is given before its group is killed.
var killWait = 15 * time.Second

// processAliveAny says whether pid is running, whatever it is.
func processAliveAny(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// killGroup sends SIGTERM to the group led by pid, waits up to wait for pid to be
// gone, then kills the whole group with SIGKILL, so that what the process started
// goes with it.
func killGroup(pid int, alive func(int) bool, wait time.Duration) error {
	if pid <= 1 {
		return fmt.Errorf("not a process to stop: %d", pid)
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	for deadline := time.Now().Add(wait); alive(pid) && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// Alive says whether the process Start returned is still running: not ended, and
// not a pid some other process has since been given.
func (partProcess) Alive(pid int) bool { return processAlive(pid, "--part-worker") }

// processAlive says whether pid is running and, where /proc says, still the mw
// that was given flag.
func processAlive(pid int, flag string) bool { return processAliveWith(pid, flag) }

// A process just started does not show its command line yet: between fork and
// exec it shows its parent's, and for an instant after, none. One that shows no
// flag and is younger than youngProcess is looked at again for up to execSettle
// before it is called dead (mw-gq6.2140).
const (
	execSettle   = 500 * time.Millisecond
	youngProcess = 5 * time.Second
)

// processAliveWith is processAlive of a mw given any one of flags. Only a young
// process that is no zombie and shows none of them costs a wait, so a caller
// that polls a live worker, a dead one or an old one is answered at once.
func processAliveWith(pid int, flags ...string) bool {
	var until time.Time
	for {
		if !processAliveAny(pid) {
			return false
		}
		args, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			// No /proc to say, unless the process went as it was read.
			return processAliveAny(pid)
		}
		if slices.ContainsFunc(flags, func(flag string) bool { return strings.Contains(string(args), flag) }) {
			return true
		}
		if until.IsZero() {
			until = time.Now().Add(execSettle)
		}
		if !time.Now().Before(until) || !justStarted(pid) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

// userHZ is the clock ticks a second /proc/<pid>/stat counts in (USER_HZ).
const userHZ = 100

// justStarted says whether pid began less than youngProcess ago and has not
// ended: a zombie, whose command line is empty for good, is not. One whose age
// cannot be read is not either.
func justStarted(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// The name, in parentheses, may hold anything: the fields are counted from
	// after it. The first of them is the state (field 3), and the 20th the start
	// time (field 22).
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	if len(fields) < 20 || fields[0] == "Z" || fields[0] == "X" {
		return false
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return false
	}
	uptime, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(uptime), " ")
	up, err := strconv.ParseFloat(first, 64)
	if err != nil {
		return false
	}
	return time.Duration((up-float64(ticks)/userHZ)*float64(time.Second)) < youngProcess
}

// LiveWorkers implements application.PartWorkerFinder: the workers of the story's
// part this host runs, by their command lines (mw-gq6.2019).
func (partProcess) LiveWorkers(storyID string, part int) []int {
	return hostload.Proc{}.PartWorkersOf(storyID, part)
}

var _ application.PartWorkerFinder = partProcess{}

// LockStart implements application.PartStartLocker: it takes an exclusive flock on
// the file at path, made if need be, so that of two calls of mw check for one part,
// in two processes, only one reads the part's run and starts its worker at a time
// (mw-bstskmd). The lock goes when release is called or the call's process ends.
func (partProcess) LockStart(ctx context.Context, path string) (func(), error) {
	return flockStart(ctx, path)
}

// LockStart implements application.PartStartLocker for the whole check's gate
// process: of two calls of mw check for one story, only one reads the gate's run and
// starts its process at a time (mw-gq6.2020).
func (gateProcess) LockStart(ctx context.Context, path string) (func(), error) {
	return flockStart(ctx, path)
}

// LockStart implements application.PartStartLocker for the changed specs' process
// (mw-gq6.2020).
func (specsProcess) LockStart(ctx context.Context, path string) (func(), error) {
	return flockStart(ctx, path)
}

var (
	_ application.PartStartLocker = partProcess{}
	_ application.PartStartLocker = gateProcess{}
	_ application.PartStartLocker = specsProcess{}

	_ application.PartWorkerFinder = gateProcess{}
	_ application.PartWorkerFinder = specsProcess{}
)

// flockStart takes an exclusive flock on the file at path, made if need be, and
// waits for it until ctx ends.
func flockStart(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
				_ = file.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			file.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
