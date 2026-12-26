package main

import (
	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newCloseFixedCmd builds `mw close-fixed <story-id> <commit>`: the close of a
// story refused as no-commits because its fix was on main already, which took a
// person a bd close --force and a hand clear of the worktree (mw-gq6.1829).
func newCloseFixedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "close-fixed <story-id> <commit>",
		Short: "Close a story refused as no-commits because its fix is already on main",
		Long: "close-fixed is for a story whose session committed nothing because the commit you name,\n" +
			"which fixed it, is on the rig's main already. In order, refusing at the first that does not\n" +
			"hold and changing nothing: the commit must be on the rig's main (this host's checkout is\n" +
			"fetched, and origin's main read); then the claim of any host is given back, the story left\n" +
			"held so that no dispatch takes it, a comment names the commit, and the story and its\n" +
			"formula are closed, with no bd close --force. Last this host's worktree of the story and\n" +
			"its branch mw/<id> are taken away, the worktree never forced: one that holds uncommitted\n" +
			"work stays, and the error says so.\n\n" +
			"What the story's closing comment has that only a landing's mail passes on (a finding not\n" +
			"fixed, a memory line, a common-error line) is filed and mailed to the Mayor. Each paced list\n" +
			"that names the story is then run again, as after a landing.\n\n" +
			"A story worked on another host has its worktree there: close-fixed closes the story and\n" +
			"prints the one line to run on that host, which is this same command, and on a story\n" +
			"already closed takes only that host's worktree and branch away (a closed story's host is read\n" +
			"from its ledger line, as a forced close leaves no claim). Run it again after a\n" +
			"failure: each step that is done is left as it is.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := config.Host()
			if err != nil {
				return err
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			worktrees := rig.New()
			_, err = application.CloseFixed{
				Tracker:   gateway,
				Worktrees: worktrees,
				Git:       worktrees,
				Host:      host,
				Rigs:      rigs,
				Vault:     vault.New(dir),
				Seat:      BuilderSeat,
				Mailbox:   gateway,
				JoinFolds: findingsJoinFolds(cmd.ErrOrStderr()),
				Events:    homeEventLog(),
				Paced:     pacedAfterLanding(dir, gateway),
				Out:       cmd.OutOrStdout(),
			}.Run(cmd.Context(), args[0], args[1])
			return err
		},
	}
}
