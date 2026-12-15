package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
	"github.com/Jonathan-A-White/millwright/infrastructure/grist"
	"github.com/Jonathan-A-White/millwright/infrastructure/notify"
	"github.com/Jonathan-A-White/millwright/infrastructure/reaper"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/ticklog"
	"github.com/Jonathan-A-White/millwright/infrastructure/tmux"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
	"github.com/Jonathan-A-White/millwright/infrastructure/watch"

	"github.com/spf13/cobra"
)

// MillhandTickStateDir is where mw millhand tick keeps its log, under the home
// directory. It is this host's own: nothing in it is synced anywhere.
var MillhandTickStateDir = filepath.Join(".local", "state", "mw-millhand-tick")

// hostSelfUpdate is how this host keeps its mw level with the factory rig's
// main (application.SelfUpdate), shared by the Millhand's tick and the dispatch
// tick: the built marker is kept in SyncHaltStateDir under home, so that a host
// running both builds a commit once.
//
// The build runs under builder_nice and builder_jobs (nice, jobs), as a
// landing's after-landing command does (mw-gq6.1308).
//
// The home's tick also installs a changed formulas/ into the vault's
// .beads/formulas (mw-gq6.314), as the vault's own commit.
func hostSelfUpdate(gateway *beads.Gateway, rigs, afterLanding map[string]string, afterLimits map[string]time.Duration, deploySteps rig.AfterLandingOption, nice, jobs int, home string, files *vault.Vault, host string) application.SelfUpdate {
	return application.SelfUpdate{
		Formulas: vault.NewFormulas(files),
		Home:     files,
		Host:     host,
		Rigs:     rigs,
		Checkout: rig.New(),
		After:    rig.NewAfterLanding(rig.WithAfterCommands(afterLanding), rig.WithAfterLimits(afterLimits), deploySteps, rig.WithAfterNice(nice), rig.WithAfterJobs(jobs)),
		Built:    rig.NewBuiltMarks(filepath.Join(home, SyncHaltStateDir)),
		Units:    hostUnits(),
		Slot:     hostSlots(rig.WithSlotSuffix(rig.AfterLandingSlotSuffix)),
		Claim:    hostDeployClaim(gateway, host),
		Landed:   rig.New(),
		Live:     hostDeployCheck(gateway, files, host),
		Heal:     rig.New(),
		Box:      cloudBoxName(host),
	}
}

// hostDeployClaim is the rig's deploy across hosts (application.DeployClaim,
// mw-gq6.2015): kept in the tracker's key-value store every host shares, so that
// two hosts never run one rig's [after_landing] line at once. No gateway makes the
// zero claim, which takes none.
func hostDeployClaim(gateway *beads.Gateway, host string) application.DeployClaim {
	if gateway == nil {
		return application.DeployClaim{}
	}
	return application.DeployClaim{Notes: gateway, Host: host}
}

// cloudBoxName is host when its name is a cloud box's (the prefix and a number,
// as cloudPlan reads the plan), empty on a host that is none. A box has no
// [cloud] table of its own to ask (mw-gq6.1125).
func cloudBoxName(host string) string {
	if (application.CloudPlan{}).IsBox(host) {
		return host
	}
	return ""
}

// hostDeployCheck is the live check every path that puts a rig live shares
// (application.DeployCheck, mw-t5shinh.27): it reads the rig's site and healthz
// through verifyWeb and writes DEPLOYED-CHECKED through the tracker.
func hostDeployCheck(gateway *beads.Gateway, rules application.EpicRules, host string) application.DeployCheck {
	return application.DeployCheck{Web: verifyWeb{}, Rules: rules, Tracker: gateway, Host: host}
}

// newMillhandTickCmd builds `mw millhand tick`: what the routine timer runs.
func newMillhandTickCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "tick [--dry-run]",
		Short: "Wake the Millhand only if mail has come for it or a story is stuck",
		Long: "tick is run every 15 minutes by a timer, and spends no tokens unless the Millhand is needed.\n" +
			"If a window named millhand-* is already open it says \"already up\" and stops, unless that Millhand\n" +
			"is finished: it has written a handoff newer than its window and its pane is idle at an empty input\n" +
			"line on two looks, the rule mw seat reap --when-idle closes by, the looks tick_recheck_seconds\n" +
			"(30) apart. Then the tick closes the window, adds one line to .millhand-reaper.log in the vault,\n" +
			"says so in its line and goes on as if no Millhand were up. A Millhand idle on the same two looks\n" +
			"with no handoff since its window opened never got going: the tick closes its window, says\n" +
			"\"restarted\" in its line and ends with a wake that tells the fresh Millhand why. A window whose\n" +
			"input line holds text, or whose pane is working, is never closed. Otherwise, with a [watch] table in the config file, it applies mw watch's rule to\n" +
			"the host it watches, before anything else: local-fault (this host's own network is down) is said\n" +
			"in the line, wakes nobody and skips the sync, which would only time out. Then it runs one mw sync (a sync that fails is\n" +
			"said in the line, and the tick looks on this host all the same), and looks for unread mail for\n" +
			"millhand@<host> or millhand, for a story mw sweep newly finds stuck on this host, for a\n" +
			"watched host that is unwell, stale or down, and for a doctor.<host>.<check> note of its own\n" +
			"host that mw doctor has newly written or changed; another host's own note is left alone.\n" +
			"With none of them it says \"quiet\". With any, it starts ONE routine wake\n" +
			"of the Millhand (as `mw millhand --wake routine` does) whose reason lists the mail subjects\n" +
			"and the stuck story titles, five of each and then a count, the watch line verbatim, and every\n" +
			"doctor note with its check's name and a standing instruction to run mw doctor by hand. If the\n" +
			"host is down or its Mayor is gone the reason ends with the charter's one exception. The mail\n" +
			"is left unread; a doctor note is woken for once, until it clears and comes back.\n\n" +
			"It prints one dated line and appends it to ~/.local/state/mw-millhand-tick/log on this host,\n" +
			"which is cut to its last " + fmt.Sprint(application.TickLogLines) + " lines. It leaves with 0 for everything but a fault of its\n" +
			"own, a wake that could not be started included. With --dry-run it says what it would do and\n" +
			"starts nothing; it runs neither the sweep, the watch nor the doctor note look-up, since each\n" +
			"records what it finds and would leave nobody to wake for it, and it writes nothing to the log.\n" +
			"With no [watch] table it does not consult mw watch.\n\n" +
			"First of all, before any of that and whether or not a Millhand is up, it keeps this host's mw level\n" +
			"with the factory rig's main, on a host whose [after_landing] table names a command for the millwright\n" +
			"rig (make build when it names none and the host checks the rig out; README, [after_landing]): a clean checkout behind origin's main is fast-forwarded and the command\n" +
			"run in it, and the line says \"self-update: millwright <old> → <new>, built\". A dirty checkout, one on\n" +
			"another branch or one with commits of its own is left alone, and the line says why. A build that\n" +
			"fails keeps the old bin/mw, is said in the line, and is tried again by the next tick.\n\n" +
			"On the home it does the same for every other rig the host's [after_landing] table names: a rig\n" +
			"story landed on a cloud box moves only that box's checkout, so the home fast-forwards a clean\n" +
			"checkout on main that is behind origin and runs the rig's command in it, as mw after-landing\n" +
			"does (the rig's lock, the [after_landing_limit]), and the line says \"self-update: <rig> <old> →\n" +
			"<new>, deployed by the home\". A dirty checkout, one on another branch or one with commits of its\n" +
			"own is left alone and said once. A rig is deployed when its checkout HEAD differs from its deployed\n" +
			"mark (the commit its last passing after-landing run ran at), moved this tick or not; a rig with no\n" +
			"mark is only marked, not deployed, and the line says so once. A deploy that fails is said, with the\n" +
			"mw after-landing to run by hand, tried once more by the next tick and then left until HEAD moves.\n" +
			"A host that is not home does this for no rig but millwright.\n\n" +
			"A dry run moves, fetches and builds nothing, and says for each rig the host names an\n" +
			"[after_landing] command for whether its checkout is level with origin's main, as the last fetch\n" +
			"saw it.",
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
			routine, err := config.MillhandRoutineModel()
			if err != nil {
				return err
			}
			review, err := config.MillhandReviewModel()
			if err != nil {
				return err
			}
			recheck, err := config.TickRecheckSeconds()
			if err != nil {
				return err
			}
			settings, err := config.Watch()
			if err != nil {
				return err
			}
			reach, err := config.DoctorReach()
			if err != nil {
				return err
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			afterLanding, err := config.AfterLanding()
			if err != nil {
				return err
			}
			afterLimits, err := config.AfterLandingLimits()
			if err != nil {
				return err
			}
			deploySteps, err := afterLandingDeploySteps(afterLanding)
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
			home, err := os.UserHomeDir()
			if err != nil {
				return fmt.Errorf("there is no home directory to keep the tick log in: %w", err)
			}
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("finding the mw that is running, to arm a reaper with: %w", err)
			}

			pushWaitSeconds, err := config.PushWaitSeconds()
			if err != nil {
				return err
			}
			windows := seatWindows()
			files := vault.New(dir)
			// The tick reads the mail, the running stories, the notes and the
			// rest, and each read started a bd, several new connections to the
			// beads server every few minutes (mw-gq6.1514): they are read over
			// one connection kept open for the run, as mw next's are.
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
			gateway := mwGateway(dir, host)
			sync, err := hostSync(application.Sync{Vault: mwVault(dir, host), Tracker: gateway, Host: host, Ticks: hostTickLogs(), Lock: hostSyncLock(dir)})
			if err != nil {
				return err
			}
			tidy := application.Tidy{Mail: gateway, Notes: gateway, Beads: gateway, Formulas: gateway, Molecules: gateway,
				PushWait: time.Duration(pushWaitSeconds) * time.Second, Host: host}
			tick := application.MillhandTick{
				Millhand: application.Millhand{
					Seats:    files,
					Windows:  readyWindows(windows, host),
					Harness:  claudeHarness(dir, host, sessionTuning{}),
					Terminal: windows,
					Armer:    reaper.New(exe),
					Settle:   application.TypeSettle,

					Host:         host,
					RoutineModel: domain.Model(routine),
					ReviewModel:  domain.Model(review),
				},
				Sync:        sync,
				Mail:        gateway,
				DoctorNotes: gateway,
				Sweep: application.Sweep{
					Tracker:  gateway,
					Host:     host,
					Sessions: tmux.New(),

					Notes: gateway, GiveWayStale: giveWayStaleSetting(),
				},
				SelfUpdate: hostSelfUpdate(gateway, rigs, afterLanding, afterLimits, deploySteps, nice, jobs, home, mwVault(dir, host), host),
				Backend:    hostBackend(gateway, mwVault(dir, host), host, rigs, cmd.ErrOrStderr()),
				Tidy:       tidy,
				Reach:      doctor.NetReach{Hosts: reach},
				ReapLog:    files,
				Events:     homeEventLog(),
				Recheck:    time.Duration(recheck) * time.Second,
				SyncHalts:  hostSyncHalt(),
				Notify:     notify.New(),
				Host:       host,
				DryRun:     dryRun,
				Out:        cmd.OutOrStdout(),
			}
			watching := application.WatchSettings{
				SSH: settings.SSH, Host: settings.Host, Outside: settings.Outside, Blog: settings.Blog,
			}
			if !watching.Empty() {
				tick.Watch = application.Watch{
					Probes:   watch.New(filepath.Join(home, WatchStateDir)),
					Notes:    gateway,
					Settings: watching,
				}
			}
			// The host that runs the mill sweeps what it kept past 30 days.
			if mill, err := config.GristConfigured(); err != nil {
				return err
			} else if mill {
				stateDir, err := config.GristStateDir()
				if err != nil {
					return err
				}
				tick.GristTidy = application.GristTidy{Runs: grist.NewRuns(stateDir), Forwards: grist.NewForwards(stateDir), Cwd: grist.NewTalks(stateDir), Record: grist.New(stateDir)}
			}
			// A rehearsal is not a tick: it leaves nothing in the log.
			if !dryRun {
				tick.Log = ticklog.New(filepath.Join(home, MillhandTickStateDir))
			}
			_, err = tick.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what would be done, and start nothing")
	return cmd
}
