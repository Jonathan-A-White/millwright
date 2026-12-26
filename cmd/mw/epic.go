package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"

	"github.com/spf13/cobra"
)

// newEpicCmd builds `mw epic`: what mw does with an epic's own branch.
func newEpicCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "epic",
		Short: "Keep an epic's branch, epic/<epic id>, level with main",
	}
	cmd.AddCommand(newEpicLevelCmd())
	return cmd
}

// newEpicLevelCmd builds `mw epic level <epic id>` (mw-svhwiaj.12).
func newEpicLevelCmd() *cobra.Command {
	var only string
	cmd := &cobra.Command{
		Use:   "level <epic id>",
		Short: "Merge main into an epic's branch, and push it when the tests the epic's changes reach pass",
		Long: "level merges the rig's main branch into epic/<epic id> (docs/epic-branch.md), in a throwaway\n" +
			"worktree cut from the branch as the origin has it, by the rig's merge rules (union_merge_files,\n" +
			"regenerated_files). It then runs the rig's [related_tests] line on the result, given the files the\n" +
			"epic changed and none that only main did, under this host's gate lock and after letting a busy\n" +
			"host calm; a rig with no line runs its tests. When they pass it pushes the branch, never forced,\n" +
			"under the branch's own merge slot. A push refused because a step landed meanwhile is tried once\n" +
			"more from the new tip.\n\n" +
			"A conflict or a red run pushes nothing, mails the Mayor the files or the tests, once a UTC day for\n" +
			"each branch, and exits non-zero. A branch that already holds main, or whose epic is closed, is\n" +
			"left alone, and so is one whose landing story (labelled epic-landing) is claimed or queued for\n" +
			"a batch: it merges main itself.\n\n" +
			"The home's follower runs it once a UTC day for each open epic's branch that lacks commits of main\n" +
			"(the job epic-level@<host>). `mw config set events.epic_level false` turns that off; this command\n" +
			"works all the same.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			level, err := hostEpicLevel(cmd)
			if err != nil {
				return err
			}
			reports, err := level.Run(cmd.Context(), args[0], only)
			behind := 0
			for _, report := range reports {
				fmt.Fprint(cmd.OutOrStdout(), report.String())
				if report.NotLevel() {
					behind++
				}
			}
			if err == nil && behind > 0 {
				err = fmt.Errorf("epic/%s was not brought level: nothing was pushed", args[0])
			}
			return err
		},
	}
	cmd.Flags().StringVar(&only, "rig", "", "the one rig whose branch is levelled, instead of every rig here whose origin has it")
	return cmd
}

// hostEpicLevel is the level as this host makes it: with the ports mw next lands by.
func hostEpicLevel(cmd *cobra.Command) (application.EpicLevel, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.EpicLevel{}, err
	}
	host, err := config.Host()
	if err != nil {
		return application.EpicLevel{}, err
	}
	rigs, err := config.Rigs()
	if err != nil {
		return application.EpicLevel{}, err
	}
	pushTries, err := config.PushTries()
	if err != nil {
		return application.EpicLevel{}, err
	}
	checks, err := landingChecks(dir, gateCommands{related: true})
	if err != nil {
		return application.EpicLevel{}, err
	}
	room, err := config.Room()
	if err != nil {
		return application.EpicLevel{}, err
	}
	gateway := mwGateway(dir, host)
	worktrees := rig.New()
	return application.EpicLevel{
		Next: withHostNextRoom(application.Next{
			Tracker:       gateway,
			Worktrees:     worktrees,
			Landing:       worktrees,
			Checks:        checks,
			RelatedChecks: checks,
			// A red level's failing tests are run alone on the merged tree
			// before the branch is called red (mw-gq6.2274).
			NamedChecks: checks,
			Load:        hostload.Proc{SwapSample: benchmarkSwapSample},
			Slot:        hostSlots(),
			CrossSlot:   application.CrossSlot{Notes: gateway, Host: host},
			GateLock:    hostGateLock(),
			GiveWay:     hostGiveWayGate(host),
			Rules:       mwVault(dir, host),
			Mailbox:     gateway,
			Seat:        application.MwSeat,
			Host:        host,
			Rigs:        rigs,
			PushTries:   pushTries,
			PushWait:    closePushWait(),
			Out:         cmd.OutOrStdout(),
			Err:         cmd.ErrOrStderr(),
		}, room),
		Branches: worktrees,
		Notes:    gateway,
	}, nil
}

// epicLevelSpringJob is the job that levels the epic branches: on the home only, each
// `mw epic level <epic> --rig <rig>` in a process of its own, which a restart of the
// follower does not end.
func epicLevelSpringJob(host string) (application.SpringJob, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.SpringJob{}, err
	}
	self, err := os.Executable()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the mw binary to level the epic branches with: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the home directory to keep the levels' state in: %w", err)
	}
	gateway := mwGateway(dir, host)
	levels := &apartproc.EpicLevels{Dir: nightlyStateDir(home, "epic-level"), Program: self}
	job := &application.EpicLevels{
		On: config.EpicLevel, Rigs: config.Rigs, Branches: rig.New(), Tracker: gateway, Notes: gateway,
		Home: func(ctx context.Context) (bool, error) {
			return application.IsHome(ctx, mwVault(dir, host), host)
		},
		Level: levels.Run,
	}
	return job.Job(), nil
}
