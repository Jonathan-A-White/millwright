package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/cloud"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/peekremote"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// CloudJobName is the follower's job that runs the cloud check.
const CloudJobName = "cloud"

// cloudEvery is how often the follower runs the cloud check.
const cloudEvery = time.Minute

// newCloudCmd builds `mw cloud`: the elastic cloud of the [cloud] table.
func newCloudCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cloud",
		Short: "The cloud boxes made and destroyed by demand",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Make a cloud box if stories wait and every host is full, destroy an idle one",
		Long: "check is one look at the cloud, which the home's follower makes every minute: when more\n" +
			"stories wait for any host than there are sessions free across the hosts of [cloud.caps]\n" +
			"and the boxes (a story held on a file a running story names is left out: no box can start\n" +
			"it), it makes one box with contrib/vultr-boost; a box with no story for\n" +
			"idle_minutes is destroyed (a story queued for its rig's batch has no session, so it does\n" +
			"not keep a box busy); and no box is made, or kept, past monthly_cap_usd. Each move\n" +
			"is a cloud event and a line of mw status. It runs on the home only.\n\n" +
			"A box is not waited for: the check writes it into the book as being made and starts\n" +
			"the make in a session of its own, which a stopped caller does not stop; the book says\n" +
			"when it is up.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			check, ok, err := cloudCheck(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(cmd.OutOrStdout(), "mw cloud: no [cloud] table in the config, or this host is not home: nothing to do")
				return nil
			}
			report, ran, err := runCloudCheck(cmd.Context(), check)
			if !ran {
				fmt.Fprintln(cmd.OutOrStdout(), "mw cloud: another cloud check is running here; this one did nothing")
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), report)
			return err
		},
	})
	cmd.AddCommand(newCloudMakeCmd())
	cmd.AddCommand(newCloudCapCmd())
	cmd.AddCommand(newCloudDrainCmd(false))
	cmd.AddCommand(newCloudDrainCmd(true))
	cmd.AddCommand(newCloudDownCmd())
	cmd.AddCommand(newCloudRunCmd())
	return cmd
}

// newCloudDownCmd builds `mw cloud down <box>`: a box destroyed by hand, and
// its stories taken off it.
func newCloudDownCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "down <box>",
		Short: "Destroy a cloud box and re-path its open and deferred stories to host=auto",
		Long: "down destroys the box (cloud1, cloud2, ...) as the cloud check does an idle one, and takes it\n" +
			"out of the book. Every open or deferred story whose path names the box is set to host=auto,\n" +
			"so that it is not left waiting for a host that is gone; a story on another host is left alone,\n" +
			"and so is a claimed one with a session, running or ended. A claim queued for its rig's batch\n" +
			"has no session: it is given back and set to host=auto, keeping its queued state so that\n" +
			"mw land takes it. It says which stories it moved. The cloud check does the same for a\n" +
			"box it destroys itself. It runs on the home only.\n\n" +
			"A box's unpushed work is saved into the vault first, and a box whose work cannot be saved stays\n" +
			"up and billed. --force destroys it without saving anything, and says the work was not saved.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			check, ok, err := cloudCheck(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no [cloud] table in the config, or this host is not home: no box is destroyed")
			}
			report, err := downCloudBox(cmd.Context(), check, args[0], force)
			if report != "" {
				fmt.Fprintln(cmd.OutOrStdout(), report)
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "destroy the box without saving its kept worktrees: the work not yet in the vault is lost")
	return cmd
}

// sshBoxRunner is application.BoxRunner over ssh, reaching a box as mw retry and
// mw next --met-by-mayor reach it. The reach is read when a command is run.
type sshBoxRunner struct{ out io.Writer }

var _ application.BoxRunner = sshBoxRunner{}

// RunOn implements application.BoxRunner.
func (s sshBoxRunner) RunOn(ctx context.Context, box string, argv []string) (string, int, error) {
	reach, gaps, err := storyReach(ctx, s.out)
	if err != nil {
		return "", 0, err
	}
	return peekremote.Remote{Reach: reach, Gaps: gaps}.RunOn(ctx, box, argv)
}

// boxCommandExit is a command run on a box that exited non-zero: mw leaves with
// the same status.
type boxCommandExit struct{ code int }

func (e *boxCommandExit) Error() string {
	return fmt.Sprintf("the command exited with status %d on the box", e.code)
}

// cloudRunArgs reads `<box> -- <cmd>`: the box before the dash, the command after it.
func cloudRunArgs(cmd *cobra.Command, args []string) (box string, argv []string, err error) {
	at := cmd.ArgsLenAtDash()
	if at < 0 {
		return "", nil, fmt.Errorf("give the command after --: mw cloud run <box> -- <cmd>")
	}
	if at != 1 {
		return "", nil, fmt.Errorf("give one box before --: mw cloud run <box> -- <cmd>")
	}
	if len(args) == at {
		return "", nil, fmt.Errorf("no command after --: mw cloud run %s -- <cmd>", args[0])
	}
	return args[0], args[at:], nil
}

// newCloudRunCmd builds `mw cloud run <box> -- <cmd>`: a command run on a cloud box.
func newCloudRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run <box> -- <cmd>",
		Short: "Run a command on a cloud box, in its worktree directory, and exit with its status",
		Long: "run runs cmd on the box (cloud1, cloud2, ...) over ssh, as mw retry and mw next reach the host a\n" +
			"story was worked on, in the box's worktree directory (~/.mw-worktrees, where each story's worktree\n" +
			"is a directory named by it). It prints what the command printed and exits with its status. It is how\n" +
			"a story whose branch lives on a box alone is checked from here: mw cloud run cloud1 -- sh -c\n" +
			"'cd mw-x.1 && go test ./...'. A box the book does not hold is refused, naming the boxes it does,\n" +
			"and nothing is run. It runs on the home only.",
		Args: func(cmd *cobra.Command, args []string) error {
			_, _, err := cloudRunArgs(cmd, args)
			return err
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			box, argv, err := cloudRunArgs(cmd, args)
			if err != nil {
				return err
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			if home, err := application.IsHome(cmd.Context(), mwVault(dir, host), host); err != nil || !home {
				if err != nil {
					return err
				}
				return fmt.Errorf("this host is not home: mw cloud run runs on the home only")
			}
			got, err := application.CloudRun{
				Book:   vault.CloudBook{Vault: mwVault(dir, host)},
				Runner: sshBoxRunner{out: cmd.ErrOrStderr()},
			}.Run(cmd.Context(), box, argv)
			fmt.Fprint(cmd.OutOrStdout(), got.Output)
			if err != nil {
				return err
			}
			if got.Status != 0 {
				return &boxCommandExit{code: got.Status}
			}
			return nil
		},
	}
}

// downCloudBox destroys one box under the cloud lock, so that it does not run
// beside a check. force destroys it without the salvage of its work.
func downCloudBox(ctx context.Context, check application.CloudCheck, name string, force bool) (string, error) {
	release, err := waitForCloudLock(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	if force {
		return check.DownForce(ctx, name)
	}
	return check.Down(ctx, name)
}

// newCloudCapCmd builds `mw cloud cap <n>`: box_cap, changed where the cloud
// keeps it, for the next cloud check to set on the boxes already up.
func newCloudCapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cap <n>",
		Short: "Set how many sessions each cloud box runs at once, boxes up now included",
		Long: "cap writes box_cap, n from 1 to 8, in the [cloud] table of the home's ~/.config/mw/config.toml,\n" +
			"in the vault's copy of it (hosts/vultr/cloud-table.toml) and as cap in\n" +
			"hosts/vultr/vultr-boost.tfvars, which the next box is made with, and commits the vault's two.\n" +
			"It prints the old value, the way back. It reaches no box: the next cloud check, within a\n" +
			"minute, sets the cap on each box up, raised or lowered; running sessions finish and none\n" +
			"starts above a lowered cap. It runs on the home only.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("a box runs 1 to %d sessions at once, not %q", application.CloudBoxCapMax, args[0])
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			files := mwVault(dir, host)
			report, err := application.CloudCap{
				Files: cloud.CapFiles{Config: filepath.Join(home, config.File), Vault: files},
				Home:  files,
				Host:  host,
			}.Run(cmd.Context(), n)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), report)
			return nil
		},
	}
}

// newCloudDrainCmd builds `mw cloud drain`, or with undrain `mw cloud undrain`:
// the cloud told to finish what it runs and take nothing new, and told it may
// again.
func newCloudDrainCmd(undrain bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "drain",
		Short: "Let the cloud boxes finish and add no more: max_boxes 0, each box held",
		Long: "drain sets max_boxes to 0 in the [cloud] table of the home's ~/.config/mw/config.toml and in\n" +
			"the vault's copy of it (hosts/vultr/cloud-table.toml, committed by path), keeping the old value\n" +
			"beside it as drained_max_boxes, and puts each box up on a drained hold of its own\n" +
			"(host.<box>.drained): it claims nothing new, and says the cloud is drained, not that the harness\n" +
			"stopped. Running sessions finish, and an idle box is destroyed at idle_minutes as ever. A\n" +
			"second drain keeps the first old value. It prints the old value, the way back. It runs on the\n" +
			"home only.",
		Args: cobra.NoArgs,
	}
	if undrain {
		cmd.Use = "undrain"
		cmd.Short = "Put max_boxes back at the value drain kept and clear the drained holds"
		cmd.Long = "undrain puts max_boxes back at the value drain kept, in the home's config and the vault's copy,\n" +
			"and clears the drained hold of each box. On a cloud that is not drained it says so and changes\n" +
			"nothing. It runs on the home only."
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		dir, err := config.Vault()
		if err != nil {
			return err
		}
		host, err := config.Host()
		if err != nil {
			return err
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		files := mwVault(dir, host)
		drain := application.CloudDrain{
			Files: cloud.CapFiles{Config: filepath.Join(home, config.File), Vault: files, DefaultMaxBoxes: config.DefaultCloudMaxBoxes},
			Book:  vault.CloudBook{Vault: files},
			Notes: mwGateway(dir, host),
			Home:  files,
			Host:  host,
			Now:   time.Now,
		}
		run := drain.Drain
		if undrain {
			run = drain.Undrain
		}
		report, err := run(cmd.Context())
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), report)
		return nil
	}
	return cmd
}

// newCloudMakeCmd builds `mw cloud make <box>`: the process the cloud check
// begins, in a session of its own, for a box it wrote into the book as being
// made. Hidden: nobody runs it by hand.
func newCloudMakeCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "make <box>",
		Short:  "Make one cloud box the check began, and write how it ended into the book",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			check, ok, err := cloudCheck(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no [cloud] table in the config, or this host is not home: no box is made")
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			files := mwVault(dir, host)
			return application.CloudMake{
				Provider: check.Provider,
				Book:     check.Book,
				Holds:    check.Holds,
				Log:      check.Log,
				Notice:   check.Notice,
				Host:     check.Host,
				Plan:     check.Plan,
				Out:      check.Out,
				Lock:     waitForCloudLock,
				Home: func(ctx context.Context) (bool, error) {
					return application.IsHome(ctx, files, host)
				},
			}.Run(cmd.Context(), args[0])
		},
	}
}

// cloudMakeLockWait is how long a make waits for a cloud check's lock: a check
// holds it for a moment, a minute at most.
const cloudMakeLockWait = 10 * time.Minute

// waitForCloudLock takes this host's cloud lock, waiting for a check that holds
// it.
func waitForCloudLock(ctx context.Context) (func(), error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, cloudMakeLockWait)
	defer cancel()
	lock := hostlock.NewTry(filepath.Join(home, DispatchStateDir), cloudLockFile)
	for {
		release, taken, err := lock.TryTake(ctx)
		if err != nil || taken {
			return release, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// cloudCheck is the cloud check of this host, and whether there is one to
// run: a host with no [cloud] table, or that is not home, has none.
func cloudCheck(ctx context.Context, out io.Writer) (application.CloudCheck, bool, error) {
	settings, ok, err := config.Cloud()
	if err != nil || !ok {
		return application.CloudCheck{}, false, err
	}
	dir, err := config.Vault()
	if err != nil {
		return application.CloudCheck{}, false, err
	}
	host, err := config.Host()
	if err != nil {
		return application.CloudCheck{}, false, err
	}
	files := mwVault(dir, host)
	if home, err := application.IsHome(ctx, files, host); err != nil || !home {
		return application.CloudCheck{}, false, err
	}
	plan, err := cloudPlan(settings, host)
	if err != nil {
		return application.CloudCheck{}, false, err
	}
	self, err := os.Executable()
	if err != nil {
		return application.CloudCheck{}, false, fmt.Errorf("finding mw to make a box with: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return application.CloudCheck{}, false, err
	}
	gateway := mwGateway(dir, host)
	provider := cloud.Vultr{
		Command: settings.Command, Snapshot: settings.Snapshot, Out: out,
		UpLimit: time.Duration(settings.UpMinutes) * time.Minute,
		Self:    self, MakeLog: filepath.Join(home, DispatchStateDir, cloudMakeLog),
	}
	return application.CloudCheck{
		Work:    gateway,
		Stories: gateway,
		Notes:   gateway,
		// A hold a box's name kept from an older box is cleared as a box is made
		// under it (mw-gq6.1394).
		Holds: gateway,
		// Each box's gate note, which its dispatch reads before it takes a story
		// (mw-gq6.1172).
		Gate:     gateway,
		Provider: provider,
		// A box's kept worktrees are bundled into the vault over ssh before the
		// box is destroyed (mw-gq6.1012).
		Box:    cloud.BoxWork{Address: provider.Address},
		Vault:  files,
		Files:  files,
		Book:   vault.CloudBook{Vault: files},
		Log:    homeEventLog(),
		Notice: governorNotice{},
		Host:   host,
		Plan:   plan,
		Out:    out,
		// A box is brought to the Claude Code the home has before its timer is
		// set (mw-gq6.1059).
		HarnessVersion: ownHarnessVersion,
		// A box is brought to the home's [session] deny list (mw-t5shinh.33).
		SessionDeny: func(context.Context) ([]string, error) { return config.SessionDeny() },
	}, true, nil
}

// governorNotice is application.CloudNotice over mw card send: a card to the
// Governor, sealed to his key. A host that cannot send a card says so, and the
// cloud check goes on without.
type governorNotice struct{}

func (governorNotice) Tell(ctx context.Context, title, text string) error {
	cards, err := posternCards(nil)
	if err != nil {
		return err
	}
	_, _, err = cards.Send(ctx, application.CardSendRequest{Title: title, Items: []string{strings.NewReplacer("|", "/", "\n", " ").Replace(text)}})
	return err
}

// cloudPlan is the [cloud] table as the check reads it. Without [cloud.caps]
// the hosts are this one alone, at its own cap. The hosts of retired_hosts are
// named in the plan, and the check counts no sessions free on them.
func cloudPlan(settings config.CloudSettings, host string) (application.CloudPlan, error) {
	retired, err := config.RetiredHosts()
	if err != nil {
		return application.CloudPlan{}, err
	}
	caps := settings.HostCaps
	if len(caps) == 0 {
		n, err := config.Cap()
		if err != nil {
			return application.CloudPlan{}, err
		}
		caps = map[string]int{host: n}
	}
	return application.CloudPlan{
		MaxBoxes:      settings.MaxBoxes,
		MonthlyCapUSD: settings.MonthlyCapUSD,
		HourlyUSD:     settings.HourlyUSD,
		Idle:          time.Duration(settings.IdleMinutes) * time.Minute,
		BoxCap:        settings.BoxCap,
		Up:            time.Duration(settings.UpMinutes) * time.Minute,
		MakeSlow:      time.Duration(settings.SlowMakeMinutes) * time.Minute,
		NoDispatch:    time.Duration(settings.NoDispatchMinutes) * time.Minute,
		// A box made from a snapshot is cleared by two checks that far apart
		// (mw-gq6.1187).
		Snapshot: settings.Snapshot != "",
		HostCaps: caps,
		Prefix:   settings.Prefix,
		// A retired host's line in [cloud.caps] counts no sessions (mw-gq6.1111).
		Retired: retired,
	}, nil
}

// cloudSpringJob is the follower's cloud job: the cloud check every minute,
// on a host whose config has a [cloud] table, and only while it is home.
func cloudSpringJob(out io.Writer) (application.SpringJob, bool, error) {
	if _, ok, err := config.Cloud(); err != nil || !ok {
		return application.SpringJob{}, false, err
	}
	return application.ClockJob(CloudJobName, cloudEvery, func(ctx context.Context) error {
		check, ok, err := cloudCheck(ctx, out)
		if err != nil || !ok {
			return err
		}
		_, _, err = runCloudCheck(ctx, check)
		return err
	}), true, nil
}

// cloudLockFile is the lock one cloud check holds while it runs, beside the
// dispatch lock: the follower's check and one by hand never make a box at once.
const cloudLockFile = "cloud.lock"

// tryCloudLock takes this host's cloud lock without waiting and says whether it
// did, for a sync to put away the cloud files a check cut short left only when
// none runs (mw-gq6.1185).
func tryCloudLock(ctx context.Context) (func(), bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, false, err
	}
	return hostlock.NewTry(filepath.Join(home, DispatchStateDir), cloudLockFile).TryTake(ctx)
}

// cloudMakeLog is the file the processes making boxes append their output to,
// beside the lock.
const cloudMakeLog = "cloud-make.log"

// runCloudCheck runs the check under this host's cloud lock, and reports
// whether it ran: a check that finds the lock held does nothing.
func runCloudCheck(ctx context.Context, check application.CloudCheck) (application.CloudReport, bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return application.CloudReport{}, false, err
	}
	release, taken, err := hostlock.NewTry(filepath.Join(home, DispatchStateDir), cloudLockFile).TryTake(ctx)
	if err != nil || !taken {
		return application.CloudReport{}, false, err
	}
	defer release()
	report, err := check.Run(ctx)
	return report, true, err
}

// cloudStatus is the cloud's book and plan for mw status, or nil and the
// zero plan where the config has no [cloud] table.
func cloudStatus(dir, host string) (application.CloudBook, application.CloudPlan) {
	settings, ok, err := config.Cloud()
	if err != nil || !ok {
		return nil, application.CloudPlan{}
	}
	plan, err := cloudPlan(settings, host)
	if err != nil {
		return nil, application.CloudPlan{}
	}
	return vault.CloudBook{Vault: mwVault(dir, host)}, plan
}
