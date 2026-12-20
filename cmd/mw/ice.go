package main

import (
	"fmt"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"

	"github.com/spf13/cobra"
)

// newIceCmd builds `mw ice`: the icebox as one word.
func newIceCmd() *cobra.Command {
	var reason, idsFrom string
	cmd := &cobra.Command{
		Use:   "ice <id> [<id>...] --reason <text> [--ids-from <file>]",
		Short: "Put beads in the icebox: label icebox, priority 4, held, one comment each",
		Long: "ice sets the label icebox, the priority 4 and the status held on a bead and writes the\n" +
			"comment 'HELD: Iced: <reason>': work that is not decided against, only not yet. mw status counts\n" +
			"it on its ICEBOX line and not among the held, and mw release leaves it held.\n\n" +
			"An epic, a finished bead and a claimed one are refused, and nothing is written.\n\n" +
			"A bead that is iced already is not iced again and needs no --reason: only the move below runs again,\n" +
			"for a bead iced by hand or before the move existed. It is idempotent: a second run changes nothing and says so.\n\n" +
			"An iced bead never blocks a live one: for each live bead X that waited on the iced bead I, X stops\n" +
			"waiting on I, waits on I's open blockers instead, and I waits on X. mw ice prints what it moved.\n" +
			"An X that reaches I through a closed bead cannot be waited on (bd refuses it as a cycle): it is\n" +
			"freed of I and I is not made to wait on it, and the line says so.\n\n" +
			"Many ids ice each in turn, with the same writes, refusals and lines, and the bead graph is read once\n" +
			"for the whole call (again only after a bead whose icing moved a wait). --ids-from <file> reads ids one\n" +
			"a line, blank lines skipped (- is standard input), beside any ids named on the line. A bead that is\n" +
			"refused is named with its reason and the rest go on; the exit status is non-zero when any was refused\n" +
			"or failed. A tracker that fails three beads in a row stops the call, and it names the ids not reached.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := application.IceIDs(args, idsFrom, cmd.InOrStdin())
			if err != nil {
				return err
			}
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			if len(ids) > 1 {
				ice := application.Ice{Tracker: gateway, Notes: gateway, Graph: gateway, Wires: gateway, Err: cmd.ErrOrStderr()}
				batch := ice.DoMany(cmd.Context(), ids, reason)
				batch.Say(cmd.OutOrStdout(), cmd.ErrOrStderr())
				return batch.Err()
			}
			args = ids
			moved, err := (application.Ice{Tracker: gateway, Notes: gateway, Graph: gateway, Wires: gateway, Err: cmd.ErrOrStderr()}).Do(cmd.Context(), args[0], reason)
			if moved.Iced == "" {
				return err // the icing itself failed: nothing was written
			}
			if !moved.Already {
				fmt.Fprintf(cmd.OutOrStdout(), "Iced %s.\n", args[0])
			}
			fmt.Fprint(cmd.OutOrStdout(), moved.String())
			return err
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the bead is iced (required)")
	cmd.Flags().StringVar(&idsFrom, "ids-from", "", "a file of ids to ice, one a line (- is standard input)")
	return cmd
}

// newThawCmd builds `mw thaw`: the icebox's way out.
func newThawCmd() *cobra.Command {
	var priority int
	cmd := &cobra.Command{
		Use:   "thaw <id> [--priority n]",
		Short: "Take a bead out of the icebox: label off, priority set (default 3), still held",
		Long: "thaw takes the label icebox off a bead, sets its priority (3 unless --priority says\n" +
			"otherwise) and writes the comment 'Thawed'. The bead stays held: mw release is the yes.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			var level *int
			if cmd.Flags().Changed("priority") {
				level = &priority
			}
			if err := (application.Thaw{Tracker: gateway, Notes: gateway}).Run(cmd.Context(), args[0], level); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Thawed %s; it is still held.\n", args[0])
			return nil
		},
	}
	cmd.Flags().IntVar(&priority, "priority", application.ThawedPriority, "the priority it comes back at, 0 to 4")
	return cmd
}
