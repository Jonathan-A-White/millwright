package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/pause"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newNudgeCmd builds `mw nudge`: what contrib/mail-notify's quiet alarm has to
// say, this tick. It is read-only and zero-token — it starts no session, and
// it writes nothing to beads, the ledger, git or tmux.
func newNudgeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "nudge",
		Short: "Print the quiet alarm's clauses for this host, one a line",
		Long: "nudge reads this host's claimed stories and, of each, whether it has run longer than\n" +
			"nudge_after_minutes (default 60) with nothing landed, refused or blocked mailed to the\n" +
			"Mayor about it since it was claimed, counted from the latest claim a dispatch recorded, or from\n" +
			"the latest time mw next sent its branch back to a fresh session, if later. It\n" +
			"then reads every other host that holds a claim and, of each, whether its last recorded sync\n" +
			"is older than nudge_sync_stale_minutes (default 20): a host that is simply off, holding no\n" +
			"claim, is not an alarm. On a host the vault's home file says is not home, it prints nothing.\n" +
			"A need that has waited on the Mayor more than 30 minutes (the ones mw status lists under\n" +
			"WAITING ON THE MAYOR) is a clause too, keyed mayor.<bead>.\n" +
			"A story whose close-out (mw next) is running on this host is not quiet and is left out, however\n" +
			"long it has been claimed: mw status shows it as closing out, and as waiting for calm when it is.\n" +
			"So is a story whose session's transcript (read beside its rig's checkout, subagents included)\n" +
			"was written in the last 15 minutes: it is working, however long it has gone with no mail. So is\n" +
			"one whose current attempt has a check part (mw check --part N) with a live process: its session\n" +
			"waits in that call and writes nothing to its transcript, and a part that hangs is killed by mw. So\n" +
			"is one whose current attempt has a changed-specs process alive and begun less than 2 hours ago;\n" +
			"past that it is named again, since nothing kills a hung specs run. A\n" +
			"story named says how long its transcript has been quiet, or that it has none; where its rig\n" +
			"is not checked out on this host it is judged by its mail and age alone.\n" +
			"When this host's own sync is halted, the other hosts' ages are read off notes\n" +
			"this host cannot currently refresh, so they are left out in favour of one clause naming\n" +
			"this host's own halt instead — unless beads_sync is backup or shared, where every host's note\n" +
			"is read live out of the one database and the ages are kept beside the halt. For each clause\n" +
			"that holds, it prints one line, tab-separated:\n" +
			"a key a caller can damp a condition still holding by, and the clause itself. contrib/mail-notify\n" +
			"is the only caller: it composes the clauses into the one line it types into the Mayor's\n" +
			"window, damped to at most once a condition an hour.\n\n" +
			"Nothing is claimed, nothing is written and no session is started: nudge only reads.",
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
			after, err := config.NudgeAfterMinutes()
			if err != nil {
				return err
			}
			stale, err := config.NudgeSyncStaleMinutes()
			if err != nil {
				return err
			}
			setting, err := hostBeads(cmd.Context(), mwVault(dir, host), host)
			if err != nil {
				return err
			}

			// Each running story's transcript is read beside its rig's checkout,
			// where Claude Code keeps it. A rigs table that cannot be read, or a
			// host with no home, judges the stories by their mail alone rather
			// than silencing the alarm.
			var transcripts application.TranscriptWrites
			rigs, rigsErr := config.Rigs()
			if projects, err := claude.DefaultProjectsRoot(); err == nil && rigsErr == nil {
				transcripts = claude.NewTranscripts(projects)
			}

			// The quiet alarm is run every minute by contrib/mail-notify, and a bd
			// started for each read was most of the Laptop's new connections to the
			// beads server: they are read over one connection (mw-gq6.613). Kept
			// after hostBeads, which may point this process at the home's server.
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()

			retired, err := config.RetiredHosts()
			if err != nil {
				return err
			}
			tracker := mwGateway(dir, host)
			cloudBook, cloudPlan := cloudStatus(dir, host)
			clauses, err := application.Nudge{
				CloudBook:    cloudBook,
				CloudPlan:    cloudPlan,
				Retired:      retired,
				FeatureFloor: featureFloors(dir),
				Graph:        tracker,
				Tracker:      tracker,
				Notes:        tracker,
				Mayor:        application.MayorReader{Tracker: tracker, Notes: tracker},
				Host:         host,
				Home:         mwVault(dir, host),
				Signs:        mwVault(dir, host),
				SyncHalt:     hostSyncHalt(),
				CloseOuts:    hostCloseOuts(),
				Transcripts:  transcripts,
				PartRuns:     mwVault(dir, host),
				PartAlive:    quietAlarmAlive,
				Rigs:         rigs,
				Down:         boxesDown{files: mwVault(dir, host), book: pause.Book{Root: dir, Files: mwVault(dir, host), Notes: tracker}, cloud: application.CloudBoxesDown{Book: cloudBook, Plan: cloudPlan}},
				SyncMode:     setting.Mode(),
				GiveWayStale: giveWayStaleSetting(),
				NudgeAfter:   time.Duration(after) * time.Minute,
				SyncStale:    time.Duration(stale) * time.Minute,
			}.Run(cmd.Context())
			if err != nil {
				return err
			}
			for _, c := range clauses {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", c.Key, c.Text)
			}
			return nil
		},
	}
}

// quietAlarmAlive is the quiet alarm's reading of whether the process a run
// record names is still a worker of mw check: a part's, the changed specs' or
// the whole check's gate's. Each starter's own Alive knows only its own command
// line, and asking them in turn would wait on a young worker for each.
func quietAlarmAlive(pid int) bool {
	return processAliveWith(pid, "--part-worker", "--specs-worker", "--gate-worker")
}

// boxesDown is application.DownHosts: a host is a down box when the pause in
// force brought it down, or when its name is one the cloud gives a box and the
// cloud book holds no such box, or one still being made or restored (mw cloud
// down destroyed the box that wrote the sync note; a new box under the name has
// written none, mw-gq6.1127).
type boxesDown struct {
	files *vault.Vault
	book  pause.Book
	cloud application.CloudBoxesDown
}

func (d boxesDown) Down(ctx context.Context, host string) (bool, error) {
	if dir, paused, err := d.book.Current(ctx); err == nil && paused {
		if set, err := d.book.Read(ctx, dir); err == nil && slices.Contains(set.Boxes, host) {
			return true, nil
		}
	}
	return d.cloud.Down(ctx, host)
}
