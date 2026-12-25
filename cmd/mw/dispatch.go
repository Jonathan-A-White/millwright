package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/benchflag"
	"github.com/Jonathan-A-White/millwright/infrastructure/closeout"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/synchalt"
	"github.com/Jonathan-A-White/millwright/infrastructure/ticketq"
	"github.com/Jonathan-A-White/millwright/infrastructure/ticklog"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// BuilderSeat is the seat a dispatched session boots into. Every story is
// worked by the Builder; the model and the effort come from the story's path,
// not from the seat.
const BuilderSeat = "builder"

// mwGateway is the beads gateway every command uses: the one in the configured
// vault, acting under mw's own name on this host. mw names itself on every bd
// call rather than leaving it to $BEADS_ACTOR, because a claim made under the
// dispatcher's shell and a close attempted from inside a Builder session are
// the same act by the same program, and bd lets only the actor that claimed a
// story close it.
func mwGateway(dir, host string, more ...beads.Option) *beads.Gateway {
	return beads.New(dir, append(append([]beads.Option{beads.WithActor(application.SeatIdentity(application.MwSeat, host))}, followerGatewayOptions...), more...)...)
}

// readOnlyGateway is mwGateway for a command whose only tracker calls are reads,
// that a Builder runs in its own session (mw check, mw brief, mw lint-checkit, the
// tracker read of mw memory). A Builder's bd is a script that runs mw bd, which
// waits up to two minutes for every other bd on the host to end before it runs
// one, so another session's bd failed such a command (mw-gq6.1979, mw-gq6.1999).
// A read tells mw bd to wait for nothing (MW_BD_WAIT=0); a command that writes
// (mw step, mw memory add) keeps mw bd's one-writer wait and uses mwGateway.
func readOnlyGateway(dir, host string, more ...beads.Option) *beads.Gateway {
	return mwGateway(dir, host, append([]beads.Option{beads.WithEnviron(bdWaitEnv + "=0")}, more...)...)
}

// followerGatewayOptions are what every Gateway made while the follower runs
// is given besides its actor, and nothing otherwise: runEventsFollow sets them
// before it builds anything and clears them when it returns.
var followerGatewayOptions []beads.Option

// mwVault is the vault's files as every command uses them: the clone in the
// configured directory, committing under the same name mwGateway writes to the
// tracker under, so that the tracker's history and git's tell the same story.
func mwVault(dir, host string) *vault.Vault {
	return vault.New(dir, vault.WithAuthor(application.SeatIdentity(application.MwSeat, host)))
}

// DispatchStateDir is where mw dispatch keeps its log, under the home
// directory, beside the Millhand tick's. It is this host's own: nothing in it is
// synced anywhere, though the counts of what is in it are.
var DispatchStateDir = filepath.Join(".local", "state", "mw-dispatch")

// RecheckSkipStateDir is where mw dispatch keeps the log of the re-runs of a suite
// bug's spec that it did not make, under the home directory (mw-gq6.640).
var RecheckSkipStateDir = filepath.Join(".local", "state", "mw-dispatch-rechecks")

// SyncHaltStateDir is where this host marks its own sync halted, under the
// home directory: shared between mw dispatch and mw millhand tick, and read
// straight back by mw status here. Nothing in it is synced anywhere.
var SyncHaltStateDir = filepath.Join(".local", "state", "mw")

// hostCloseOuts is where close-outs running on this host leave their marks,
// kept under SyncHaltStateDir. A host with no home directory keeps none.
func hostCloseOuts() application.CloseOutMarks {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return closeout.New(filepath.Join(home, SyncHaltStateDir, closeout.Dir))
}

// hostDeployedMarks is where this host remembers, per rig, the commit its last
// passing after-landing run ran at (mw-gq6.564), in the same directory as the
// built marks the tick's self-update keeps. A host with no home directory keeps none.
func hostDeployedMarks() application.BuiltMarks {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return rig.NewBuiltMarks(filepath.Join(home, SyncHaltStateDir))
}

// hostBenchFlags is the calibration flags printed on this host, kept under
// SyncHaltStateDir. A host with no home directory keeps none.
func hostBenchFlags() application.BenchFlagMemory {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return benchflag.New(filepath.Join(home, SyncHaltStateDir, benchflag.Dir))
}

// hostGateLock is this host's gate lock, kept under SyncHaltStateDir: one rig
// gate at a time on the host, whatever the rig (mw-gq6.388). A host with no
// home directory keeps none. What the host gave way in a wait for it is not
// counted against its cap (mw-gq6.1478).
func hostGateLock() application.GateLock {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return hostlock.NewGate(filepath.Join(home, SyncHaltStateDir), hostlock.WithGateGaveWay(hostGiveWaySpans()))
}

// TestRunsDir is where this host's test-runner slots live, inside the state
// directory the gate lock is kept in.
const TestRunsDir = "test-runs"

// hostTestRuns is this host's limit on how many test runners start at once, from
// builder_test_runs (mw-gq6.1303): every Checks and AfterLanding mw builds to run a
// rig's own command is given it, so the limit is the one place a runner start
// goes through. Nil when the key is unset or 0: no limit, as it was. A wait for a
// slot says who it waits for on the standard error.
func hostTestRuns() (*rig.TestRuns, error) {
	limit, err := config.BuilderTestRuns()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if limit <= 0 || err != nil || home == "" {
		return nil, nil
	}
	return rig.NewTestRuns(filepath.Join(home, SyncHaltStateDir, TestRunsDir), limit,
		rig.WithTestRunsNotice(func(said string) { fmt.Fprintln(os.Stderr, said) })), nil
}

// hostRecheckSuite is the suite that re-runs one spec alone on a rig's main: the
// dispatch re-runs a bug's spec with it before it claims the bug (mw-gq6.414), and
// mw next re-runs it for a bug whose Builder found it fixed already (mw-gq6.869).
// It reads the host's load and waits for a calm host before a second run as mw suite
// does (mw-gq6.1081), with the same calm bound.
func hostRecheckSuite(ctx context.Context, worktrees *rig.Worktrees, files *vault.Vault, rigs, tests, changedSpecs map[string]string, nice, jobs int, host string) application.Suite {
	// A limit that cannot be read is no limit here, as jobs read in the same way.
	testRuns, _ := hostTestRuns()
	return application.Suite{
		Trees: worktrees, Heads: worktrees, Runner: rig.NewChecks(rig.WithNice(nice), rig.WithJobs(jobs), rig.WithTestRuns(testRuns), rig.WithTimingTests(files.TimingTests(ctx))),
		Rigs: rigs, Tests: tests, ChangedSpecs: changedSpecs,
		Load: hostload.Proc{}, LoadBound: application.SuiteCalmBound, Host: host,
	}
}

// withHostRechecks gives a dispatch what it re-runs a bug's check with before it
// claims the bug, under the host's gate lock: every dispatch cmd/mw builds has it,
// the timer's and the one that ends a close-out alike (mw-gq6.869;
// TestEveryDispatchCmdMwBuildsRechecksABugOnMainFirst). A nightly-suite bug whose
// spec passes on main is closed with no session, whichever dispatch finds it.
func withHostRechecks(d application.Dispatch, suite application.Suite) application.Dispatch {
	d.Rechecks = suite
	d.ExampleRechecks = hostExampleRecheck{calm: suite}
	d.GateLock = hostGateLock()
	d.Deployed = hostDeployedMarks()
	d.GiveWayStale = giveWayStaleSetting()
	// A host that gives way to the person at its screen starts nothing, whichever
	// dispatch it is: the timer's, the follower's, or the one that ends a close-out.
	if way, ok := hostGiveWay(d.Host); ok {
		d.GiveWay = way
	}
	return d
}

// withHostLateMail wires what a close-out finished late asks or queues
// (application/closeoutrecord.go): the chain stamp queue, this host's backend
// tables and the deploy record the other hosts write. A stamp queue that cannot
// be placed is said, and queues nothing.
func withHostLateMail(d application.Dispatch, gateway *beads.Gateway, host string, backend application.BackendStage, errs io.Writer) application.Dispatch {
	if stamps, err := stampQueue(); err != nil {
		fmt.Fprintf(errs, "chain stamp: not queued for a close-out finished late: %v\n", err)
	} else {
		d.Stamps = stamps
	}
	d.LandedBackend, d.DeployClaim = backend, hostDeployClaim(gateway, host)
	return d
}

// hostGateHolder is whose gate holds this host's gate lock now, "" for nobody:
// what mw status names a lander that waits for the gate. A host with no home
// directory has none.
func hostGateHolder() func() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return hostlock.NewGate(filepath.Join(home, SyncHaltStateDir)).Holder
}

// hostGateStalled says whose ticket heads this host's gate queue while the queue
// is stalled, its lock free and its head not taking it (hostlock.Gate.Stalled),
// "" when it is not: what mw status names in place of 'waiting for calm'
// (mw-gq6.1940). A host with no home directory has none.
func hostGateStalled() func() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return hostlock.NewGate(filepath.Join(home, SyncHaltStateDir)).Stalled
}

// hostGateQueue says whose gate waits for this host's gate lock now, oldest
// first, read without taking a place in the queue: the gates behind the holder.
// The batch-land job counts such a queue as a busy home (mw-gq6.1915). A host with
// no home directory has none.
func hostGateQueue() func() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return hostlock.NewGate(filepath.Join(home, SyncHaltStateDir)).Queued
}

// hostGateWaiters says whose wait each live ticket in this host's gate queue and
// test-runner queue stands for: what mw status counts the sessions that wait for
// the gate lock or a test-runner slot by (mw-gq6.1463). A host with no home
// directory has none.
func hostGateWaiters() func() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	state := filepath.Join(home, SyncHaltStateDir)
	return func() []string {
		now := time.Now
		gate := &ticketq.Queue{Dir: filepath.Join(state, hostlock.GateQueueDir), Cap: hostlock.GateCap, Now: now}
		runs := &ticketq.Queue{Dir: filepath.Join(state, TestRunsDir, rig.TestRunsQueueDir), Cap: rig.TestRunsCap, Now: now}
		return append(gate.Holders(), runs.Holders()...)
	}
}

// hostLandings are the landings alive on this host, as the batch-land job
// begins them (batchLandSpringJob). A host with no home directory has none.
func hostLandings() application.LandingsInFlight {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return &apartproc.Landings{Dir: landStateDir(home)}
}

// landStateDir is where the landings the follower begins keep their state.
func landStateDir(home string) string {
	return filepath.Join(home, ".local", "state", "mw", "land")
}

// hostSyncHalt is this host's own mark of a halted sync, kept in
// SyncHaltStateDir. A host with no home directory keeps none.
func hostSyncHalt() application.SyncHaltMarker {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return synchalt.New(filepath.Join(home, SyncHaltStateDir))
}

// SyncLockStateDir is where this host's sync lock lives, under the home
// directory, beside the sync-halted mark: shared by every command that syncs
// — mw dispatch, mw millhand tick, mw next and mw sync itself — so that two of
// them never run the beads half at once.
var SyncLockStateDir = filepath.Join(".local", "state", "mw")

// hostSyncLock is this host's own sync lock for the vault in vault, kept in
// SyncLockStateDir under a name taken from the vault's path, so that one user
// serving two vaults holds two. A host with no home directory keeps none, and
// syncs unlocked.
func hostSyncLock(vault string) application.HostLock {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return hostlock.New(filepath.Join(home, SyncLockStateDir), hostlock.WithFile(hostlock.SyncFileFor(vault)))
}

// hostDispatchLock is this host's dispatch lock for the vault in vault, kept in
// DispatchStateDir under a name taken from the vault's path: held for the whole
// of a real mw dispatch, so that two on one vault never run at once. A host with
// no home directory keeps none.
func hostDispatchLock(vault string) application.GristLock {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return hostlock.NewTry(filepath.Join(home, DispatchStateDir), hostlock.DispatchFileFor(vault))
}

// hostTickLogs are the logs this host's timers keep, in the home directory. A
// host with no home directory has none.
func hostTickLogs() application.TickLogs {
	home, err := os.UserHomeDir()
	if err != nil {
		return application.TickLogs{}
	}
	return application.TickLogs{
		Dispatch: ticklog.New(filepath.Join(home, DispatchStateDir)),
		Millhand: ticklog.New(filepath.Join(home, MillhandTickStateDir)),
		// The re-runs of a suite bug's spec that dispatch did not make, read by
		// mw status and mw doctor (mw-gq6.640).
		RecheckSkips: ticklog.New(filepath.Join(home, RecheckSkipStateDir)),
	}
}

// newDispatchCmd builds `mw dispatch`: the command that turns ready stories
// into running sessions. It is the one command in the factory that spends fuel,
// so everything it does before spending any is reversible, and --dry-run does
// none of it.
func newDispatchCmd() *cobra.Command {
	var dryRun bool
	var capOverride int

	cmd := &cobra.Command{
		Use:   "dispatch",
		Short: "Start a fresh Builder session for each story ready on this host",
		Long: "dispatch brings this host level with the other one, asks beads what is ready here, and for\n" +
			"each story it may take: claims it, cuts a worktree of its rig on branch mw/<story> from the\n" +
			"freshly fetched target branch, pours its formula into step beads, writes the boot file, and\n" +
			"starts the session. It never takes more than the cap allows (a cap of 0 drains the host for a\n" +
			"restart: it still syncs and closes out, starts nothing, and passes every ready story under the\n" +
			"gate \"drained\"), never takes a story whose path\n" +
			"names another host or no host at all, and gives the claim back if anything fails before the\n" +
			"session starts.\n\n" +
			"A story is started at most max_attempts times in all (3 unless the config file says\n" +
			"otherwise). One that has been started that many times is not started again: it is left\n" +
			"unclaimed and marked run=blocked, and the Mayor is mailed once. Only resetting its\n" +
			"attempts counter by hand lets it be started again.\n\n" +
			"If the sync cannot resolve a name (a host just woken from standby has no network for a\n" +
			"minute), dispatch waits and tries the sync again, dispatch_sync_tries times in all,\n" +
			"dispatch_sync_wait apart. If the name still cannot be resolved it claims nothing, prints one\n" +
			"line beginning \"local network fault\" and leaves with " + fmt.Sprint(application.NetworkFaultExit) + ", which a timer may\n" +
			"treat as a wait. Every other sync failure is not retried. The fetch of a rig's origin before a\n" +
			"session starts waits the same way, and a lasting fault there gives the claim back and leaves\n" +
			"with the same status.\n\n" +
			"A sync that cannot reach a git remote (a connection that failed or timed out, a TLS handshake\n" +
			"that did not finish, an HTTP 5xx) is one tick's blip: dispatch claims nothing, logs \"skipped:\n" +
			"<remote> unreachable: <reason>\" and leaves with 0. The third such tick in a row fails, once,\n" +
			"naming the remote and the time of the first; a tick that reaches it again resets the count.\n" +
			"A Boost whose bd cannot write its note of when it was level because the home's beads Dolt server\n" +
			"does not answer (unreachable, i/o timeout: the home under load) is the same blip, the server's\n" +
			"address standing for the remote, and counts the same way; the host that holds the database\n" +
			"fails as ever.\n" +
			"A local network fault counts the same way: the third in a row fails, once, naming the fault\n" +
			"and the time of the first, instead of leaving with " + fmt.Sprint(application.NetworkFaultExit) + ".\n" +
			"So does a self-update (this host's mw brought level with the factory rig) that fails at its\n" +
			"fetch, fast-forward or build: the third tick in a row fails, naming the step and its error.\n\n" +
			"Only one real dispatch runs on a host at a time: one started while another holds the\n" +
			"host's dispatch lock (~/.local/state/mw-dispatch/lock-<vault hash>) prints \"another mw dispatch is running\n" +
			"here; nothing done\" and leaves with 0.\n\n" +
			"Once it holds that lock, before the sync, a real dispatch keeps this host's mw level with the\n" +
			"factory rig's main as mw millhand tick does, so a host that runs no Millhand tick stays level too:\n" +
			"on a host whose [after_landing] table names a command for the millwright rig (make build, when it\n" +
			"names none and the host checks the rig out), a clean checkout\n" +
			"behind origin's main is fast-forwarded and the command run in it, and it prints \"self-update:\n" +
			"millwright <old> → <new>, built\". A commit already built (by either tick) is not built again; a\n" +
			"dirty checkout is left alone, and a build that fails keeps the old mw and is tried by the next tick.\n\n" +
			"On the host that is home (mw home), and where the config file has a [grist] table, it then\n" +
			"runs one pass of the grist mill (mw grist grind), so a grist left waiting for a slot is\n" +
			"answered by this tick. The mill has grind slots of its own ([grist] concurrency): a grind takes\n" +
			"none of the sessions the cap counts, and the cap never holds a grind back.\n\n" +
			"While the network is metered (config `metered`, or Windows' own setting read from WSL) it\n" +
			"starts no story whose rig is named under [heavy_net] in the config file (`postern = true`),\n" +
			"because its gate or close-out installs dependencies: the story stays open, and the first tick\n" +
			"after the network is unmetered takes it. Any change of the network's state is one event.\n\n" +
			"A host starts a story only while it has room (mw-t0z3fu.1), whatever host the story names: its\n" +
			"1-minute load under room_load_per_core of a core each (default 1.0) and at least room_min_free_mb\n" +
			"of memory available (default 2048), both under the config file's [dispatch] table. On a WSL host\n" +
			"it also needs min_drive_free_gb (default 15, 0 is off) free on the Windows drive holding the\n" +
			"vhdx, read from the report the Windows task writes (mw host wsl-flag --install-line); a WSL\n" +
			"host with no current report starts nothing. mw status names the refusal under DAMPERS. The cap is still\n" +
			"the ceiling. A story held back stays ready and claimed by nobody; a host that loses its room, and one\n" +
			"that has it back, are each one event, and mw status says why. A load or memory that cannot be read\n" +
			"holds nothing back.\n\n" +
			"Grist comes first (mw-t0z3fu.4): on the host where the mill runs, while a tutor is in use (a grind\n" +
			"running, or one answered within grist_recent_s, default 600; the factory's own smokes and evals,\n" +
			"running or ended, are not a tutor) it starts no more stories than grist_cap\n" +
			"(default: the cap less 2, never under 1), and while the last 5 answers of a kind take over\n" +
			"grist_slow_factor (default 1.5) times that kind's par (its median over the last 50) it starts none,\n" +
			"until they recover; the reason is the room event's. Stories already running are never stopped, and\n" +
			"a grind never waits for a slot.\n\n" +
			"A bug is re-checked first, before it is claimed (mw-gq6.414, mw-gq6.775). Its check is, in this\n" +
			"order: the one test file of a story labelled suite; a line beginning \"Check:\" that names a test\n" +
			"file or a mw grist eval <app> <kind> --example line; any such eval line; a test file named in the\n" +
			"title. A spec is run alone on a fresh worktree of the rig's origin main, with the command mw suite\n" +
			"runs a file alone with; an eval line sends those examples through the backend as the test key against\n" +
			"the app's main, from a host that holds the grist test key. If the check passes, a story that landed\n" +
			"since the bug was filed has fixed it: the bug is closed (\"already fixed on main at <sha>: <check>\n" +
			"passes\") with the end of the run in a comment, and no session is started, unless the main it passes\n" +
			"at is the very sha the bug says it failed at (mw-gq6.993): no story has landed, so it is flaky, not\n" +
			"fixed, and the bug is held with a HELD: comment saying so. If it fails, or cannot be\n" +
			"run, the story is dispatched as ever and its line says so; a bug that names no check is dispatched\n" +
			"and its line says \"no check named\", and one that names an example on a host without the key says\n" +
			"\"no key on this host\". A story that is not a bug, a flaky file's bug and a dry run are never re-run.\n\n" +
			"--dry-run prints what it would start and writes nothing: nothing is synced, claimed, cut,\n" +
			"poured or started.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			atOnce, err := config.Cap()
			if err != nil {
				return err
			}
			if capOverride > 0 {
				atOnce = capOverride
			}
			room, err := config.Room()
			if err != nil {
				return err
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			if len(rigs) == 0 {
				return fmt.Errorf("no rig is checked out on %s: add one under [%s] in ~/%s, as `<rig> = \"<directory>\"`",
					host, config.RigsTable, config.File)
			}
			tests, err := config.Tests()
			if err != nil {
				return err
			}
			changedSpecs, err := config.ChangedSpecs()
			if err != nil {
				return err
			}
			nice, err := config.BuilderNice()
			if err != nil {
				return err
			}
			jobs, err := config.BuilderJobs()
			if err != nil {
				return err
			}
			turns, turnsSaid, err := config.NextMaxTurnsSaid()
			if err != nil {
				return err
			}
			fromBranch, err := config.NextRetryFromBranch()
			if err != nil {
				return err
			}

			tries, err := config.DispatchSyncTries()
			if err != nil {
				return err
			}
			wait, err := config.DispatchSyncWait()
			if err != nil {
				return err
			}

			maxAttempts, err := config.MaxAttempts()
			if err != nil {
				return err
			}

			testers, err := testersPerRig()
			if err != nil {
				return err
			}

			heavy, err := config.HeavyNet()
			if err != nil {
				return err
			}

			// The hosts that cannot take a story, for the re-path of one pinned to
			// them (mw-gq6.1165): the retired ones, the cloud's book, and how long a
			// full host may stay full.
			retired, err := config.RetiredHosts()
			if err != nil {
				return err
			}
			repathNoRoom, err := config.RepathNoRoom()
			if err != nil {
				return err
			}
			// A rehearsal only looks: it keeps no answer and writes no event.
			net, err := hostNetwork(dryRun)
			if err != nil {
				return err
			}

			// What is running and ready, what the candidates wait on and the
			// notes of every gate were each a bd a minute, most of a host's new
			// connections to the beads server (mw-gq6.612): they are read over
			// one connection, and a note written only when it changes.
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
			gateway := mwGateway(dir, host)
			files := mwVault(dir, host)
			logs := hostTickLogs()
			worktrees := rig.New()
			sync, err := hostSync(application.Sync{Vault: files, Tracker: gateway, Host: host, Ticks: logs, Lock: hostSyncLock(dir), Network: net})
			if err != nil {
				return err
			}
			recheckSuite := hostRecheckSuite(cmd.Context(), worktrees, files, rigs, tests, changedSpecs, nice, jobs, host)
			dispatch := withHostRoom(withHostRechecks(application.Dispatch{
				Tracker:       gateway,
				Worktrees:     worktrees,
				Landing:       worktrees,
				Runner:        harnessReadyRunner(host, cmd.ErrOrStderr()),
				Boot:          builderBoot(files, host, tests, nice, jobs, turns, turnsSaid),
				Memory:        gateway,
				Sync:          sync,
				SyncTries:     tries,
				SyncWait:      wait,
				SyncHalts:     hostSyncHalt(),
				Host:          host,
				Cap:           atOnce,
				MaxAttempts:   maxAttempts,
				TestersPerRig: testers,
				Mailbox:       gateway,
				PushWait:      closePushWait(),
				VaultDir:      dir,
				Load:          hostload.Proc{},
				CloseOuts:     hostCloseOuts(),
				Paced:         pacedAfterLanding(dir, gateway),
				JoinFolds:     findingsJoinFolds(cmd.ErrOrStderr()),
				Tester:        testerTrialSaid("mw dispatch", cmd.ErrOrStderr()),
				Apart:         hostSmokeApart(),
				Rigs:          rigs,
				Changes:       worktrees,
				Rules:         files,
				Network:       net,
				HeavyNet:      heavy,
				Exclusive:     hostDispatchLock(dir),
				Events:        homeEventLog(),
				Retired:       retired,
				RepathNoRoom:  repathNoRoom,
				SmokeHolds:    gristSmokeBook(gateway, host),
				Home:          files,
				DryRun:        dryRun,
				Out:           cmd.OutOrStdout(),

				RetryFromBranch: fromBranch,
				Rebases:         worktrees,

				HasGristTestKey: hostHasGristTestKey,
			}, recheckSuite), room)
			dispatch.CloudBook, dispatch.CloudPlan = cloudStatus(dir, host)
			if !dryRun {
				dispatch = withHostLateMail(dispatch, gateway, host, hostBackend(gateway, files, host, rigs, nil), cmd.ErrOrStderr())
			}
			// [stuck] thawable = false turns off the mail to the Mayor of a host that has had
			// room for 15 minutes with nothing to start (mw-gq6.1645).
			if dispatch.IdleHostMail, err = config.StuckThawable(); err != nil {
				return err
			}
			// The mill answers what it left waiting, on the host that is home and
			// where a [grist] table says so. A mill that cannot be set up costs
			// the tick its grist pass and nothing else.
			if configured, err := config.GristConfigured(); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "no grist pass this tick: %v\n", err)
			} else if configured && !dryRun {
				if mill, err := newMill(cmd.OutOrStdout()); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no grist pass this tick: %v\n", err)
				} else {
					dispatch.Mill = mill
				}
				if statuses, err := newRequestStatus(cmd.OutOrStdout()); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no request status pass this tick: %v\n", err)
				} else {
					dispatch.Statuses = statuses
				}
			}
			// The tick keeps this host's mw level with the factory rig's main
			// first, as the Millhand's tick does, for a host that runs no
			// Millhand tick. A config or home that cannot be read costs the tick
			// that look and nothing else.
			if !dryRun {
				if afterLanding, err := config.AfterLanding(); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: %v\n", err)
				} else if afterLimits, err := config.AfterLandingLimits(); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: %v\n", err)
				} else if deploySteps, err := afterLandingDeploySteps(afterLanding); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: %v\n", err)
				} else if nice, err := config.BuilderNice(); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: %v\n", err)
				} else if jobs, err := config.BuilderJobs(); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: %v\n", err)
				} else if home, err := os.UserHomeDir(); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "no self-update this tick: there is no home directory to remember a build in: %v\n", err)
				} else {
					dispatch.SelfUpdate = hostSelfUpdate(gateway, rigs, afterLanding, afterLimits, deploySteps, nice, jobs, home, files, host)
				}
				dispatch.Backend = hostBackend(gateway, files, host, rigs, cmd.ErrOrStderr())
			}
			// A rehearsal is not a run: it leaves nothing in the log.
			if !dryRun {
				dispatch.Log = logs.Dispatch
				dispatch.RecheckSkips = logs.RecheckSkips
			}
			// The stop floor comes before anything is started (mw-6ww.185.7): a host
			// under it freezes its Builders and frees space, and the dispatch below
			// finds its marker and starts nothing. A rehearsal changes nothing.
			if !dryRun {
				runDiskGuard(cmd, host, room, gateway)
			}
			report, err := dispatch.Run(cmd.Context())
			// The tick has synced, so what this host holds is level with the home's
			// give-back: a session of a story another host holds now is ended
			// (mw-6ww.185.10). A tick that failed ends none for the stale view it left.
			if err == nil {
				endLostSessions(cmd, gateway, host, dryRun)
			}
			if _, gaveUp := application.LocalFault(err); gaveUp {
				// The one line naming it has been printed, so cobra is not to print
				// the error too: only the status it leaves with says so.
				cmd.SilenceErrors = true
			}
			if err != nil {
				return err
			}
			if len(report.Started) > 0 && !report.DryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "Attach to a session with: tmux attach -t =%s\n", report.Started[0].Session)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false,
		"print what would be started and write nothing")
	cmd.Flags().IntVar(&capOverride, "cap", 0,
		"how many sessions may run at once, instead of what the config file says")
	return cmd
}

// withHostRoom gives a dispatch what it judges the host's room by: the load and
// memory limits, the WSL drive floor and the grist room, and the rigs the host
// declines (skip_rigs), all from one config's room. The timer's dispatch and the one that ends a close-out are both built
// through it, so a Builder started straight after a close-out meets the same room
// as one the timer starts (mw-gq6.1469;
// TestEveryDispatchCmdMwBuildsIsGivenTheHostRoom).
func withHostRoom(d application.Dispatch, room config.RoomSettings) application.Dispatch {
	d.Room = roomLimits(room)
	d.Grist = hostGristRoom(room)
	d.SkipRigs = application.SkipRigs{Rigs: room.Skip.Rigs, Wait: time.Duration(room.Skip.WaitMinutes) * time.Minute}
	return d
}

// roomLimits is the config file's room as dispatch and status judge a host by:
// min_drive_free_gb = 0 turns the Windows drive's guard off (mw-gq6.1381), and
// min_root_free_gb = 0 the root filesystem's (mw-6ww.185.6).
func roomLimits(room config.RoomSettings) application.RoomLimits {
	return application.RoomLimits{
		LoadPerCore: room.LoadPerCore, MinFreeMB: room.MinFreeMB,
		MinDriveFreeGB: room.MinDriveFreeGB, NoDriveGuard: room.MinDriveFreeGB == 0,
		MinRootFreeGB: room.MinRootFreeGB, NoRootGuard: room.MinRootFreeGB == 0,
		FixerRoomWait: time.Duration(room.BatchFixerRoomWaitMinutes) * time.Minute,
	}
}
