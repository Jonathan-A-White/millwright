package main

import (
	"fmt"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newLoopCmd builds `mw loop`: the factory's weekly improvement loop.
func newLoopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "loop",
		Short: "The weekly improvement loop's reads",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newLoopBriefCmd(), newLoopRankCmd(), newLoopDismissCmd(), newLoopDoneCmd())
	return cmd
}

// newLoopBriefCmd builds `mw loop brief`: the one read for the weekly loop sitting.
func newLoopBriefCmd() *cobra.Command {
	var since string
	var asJSON, noErrors bool
	cmd := &cobra.Command{
		Use:   "brief [--since 7d] [--no-errors] [--json]",
		Short: "One read for the weekly loop sitting: the week's numbers, causes, errors, verdicts due, unfiled ideas and the investment share",
		Long: "brief builds ONE mw report result for the window (--since, 7d by default) and prints, in order:\n" +
			"QUALITY, SPEED, FUEL (the summary lines of mw report, each against the days before, then MODELS\n" +
			"when there is one); CAUSES (refusals by cause class per rig, the uncaused count last); ERRORS\n" +
			"(the count of error classes of the register with an occurrence dated in the window, then only\n" +
			"the classes seen twice or more in it, each with its rigs and shared-component verdict;\n" +
			"--no-errors leaves the list out and keeps the count); VERDICTS (each FACTORY CHANGES entry whose 14th day falls\n" +
			"in the window, then what mw invest due lists); IDEAS (the improvements ledger's ideas with no\n" +
			"bead filed and none decided, each with its Expect line, then one line saying how many were\n" +
			"dropped as filed or decided: mw loop dismiss records one); SHARE (the investment line of mw report).\n" +
			"No number is computed here that mw report does not compute. It spends no fuel, starts no agent\n" +
			"and writes nothing. ERRORS is the one part the brief shortens: the others are bounded (CAUSES by\n" +
			"the rigs, VERDICTS by the 14-day window, IDEAS and SHARE are what the sitting acts on).\n" +
			"--json prints the six parts as one object: quality_speed_fuel, causes,\n" +
			"errors, verdicts, ideas, share.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			here, err := config.Host()
			if err != nil {
				return err
			}
			from, around, err := application.ReadReportSince(since, time.Now())
			if err != nil {
				return err
			}
			if around != "" {
				return fmt.Errorf("--since %q names a landing; the brief reads a window: 7d, a day or a UTC time", since)
			}
			run, err := newLoopBriefRun(dir, here, from)
			if err != nil {
				return err
			}
			run.JSON, run.NoErrors, run.Out = asJSON, noErrors, cmd.OutOrStdout()
			_, err = run.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "where the window starts: 7d, a day (2026-10-09) or a UTC time; 7d by default")
	cmd.Flags().BoolVar(&noErrors, "no-errors", false, "leave the ERRORS list out, keeping the count of classes")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the six parts as one JSON object")
	return cmd
}

// newLoopDoneCmd builds `mw loop done`: the record that a weekly loop sitting was held.
func newLoopDoneCmd() *cobra.Command {
	var day string
	cmd := &cobra.Command{
		Use:   "done [--day YYYY-MM-DD]",
		Short: "Record that the weekly loop sitting was held",
		Long: "done is run by the Mayor at the end of the weekly loop sitting. It keeps the sitting's day (today, UTC,\n" +
			"or --day) in the tracker's note loop.sitting, and writes nothing else. mw status and mw stuck --dampers\n" +
			"then raise an 'ageing' line, 'weekly loop sitting overdue: the last was <day>', when no sitting is\n" +
			"recorded in the last 8 days, and a line saying none is recorded while the note is empty. A day earlier\n" +
			"than the one already recorded changes nothing; a day in the future is refused.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			here, err := config.Host()
			if err != nil {
				return err
			}
			return application.LoopDone{Notes: mwGateway(dir, here), Day: day, Out: cmd.OutOrStdout()}.Run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&day, "day", "", "the day of the sitting, YYYY-MM-DD; today (UTC) by default")
	return cmd
}

// newLoopRankCmd builds `mw loop rank`: the unfiled ideas in the order the weekly sitting files them.
func newLoopRankCmd() *cobra.Command {
	var top int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rank [--top N] [--json]",
		Short: "The improvements ledger's unfiled ideas, ordered by his criteria",
		Long: "rank prints the ideas of plans/improvements/ledger.jsonl that have no bead filed and none decided\n" +
			"(mw loop dismiss), a line each: its\n" +
			"rank, title, the four axes as arrows (quality, his_time, fuel, speed; ↑ up, → level, ↓ down), C\n" +
			"when it compounds, its size and its Expect line. The order is quality up first, then his time,\n" +
			"fuel and speed (each down last), then a compounding change before one that does not, then the\n" +
			"smallest size, then the ledger's own order. An idea missing a field, or whose Expect line\n" +
			"mw report cannot read, is listed last as unscored with the field named; none is dropped.\n" +
			"A last line gives the ranking stamp (each --json idea carries it as ranking): mw loop dismiss <n>\n" +
			"takes it as --ranking, and refuses the numbers once the ranking has changed. --top N prints the first N\n" +
			"(the stamp is of the whole ranking); --json prints them as a list. It changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if top < 0 {
				return fmt.Errorf("--top %d: give a number of ideas, 1 or more", top)
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			here, err := config.Host()
			if err != nil {
				return err
			}
			return application.LoopRank{Vault: mwVault(dir, here), Top: top, JSON: asJSON, Out: cmd.OutOrStdout()}.Run(cmd.Context())
		},
	}
	cmd.Flags().IntVar(&top, "top", 0, "print only the first N ideas")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the ideas as a JSON list")
	return cmd
}

// newLoopDismissCmd builds `mw loop dismiss`: record ideas as filed or decided.
func newLoopDismissCmd() *cobra.Command {
	var bead, why, ranking string
	cmd := &cobra.Command{
		Use:   "dismiss (<n>... --ranking <stamp> | <words>...) (--bead <id> | --why \"<reason>\")",
		Short: "Record improvement ideas as filed under a bead or decided, so the brief and rank drop them",
		Long: "dismiss records ideas of plans/improvements/ledger.jsonl as dealt with, so mw loop brief and mw loop\n" +
			"rank no longer list them. Name each idea by its number in mw loop rank, several at once\n" +
			"(mw loop dismiss 3 5 9 --ranking <stamp> --bead mw-x), or by words of its title (they must fit one\n" +
			"open idea). A number means the same idea only while the ranking is the one it was printed in, so\n" +
			"mw loop rank prints a ranking stamp and numbers are taken only with it (--ranking); when the ranking\n" +
			"changed since (an idea dismissed or added), they are refused, nothing is written, and the refusal\n" +
			"names what to run. Words of a title need no stamp.\n" +
			"--bead <id> records the idea as filed under that bead; --why \"<reason>\" records it as decided,\n" +
			"with the reason. Give one of the two. The idea's line stays in the ledger, never deleted, with the\n" +
			"bead or reason and the day (UTC) added; no other line changes. A later night's idea with the same\n" +
			"title (the same words after lower-casing and trimming; no fuzzier match) is dropped too. Every idea is\n" +
			"placed before anything is written, so one that fits none refuses them all. The change is committed\n" +
			"and pushed in the vault.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			here, err := config.Host()
			if err != nil {
				return err
			}
			return application.LoopDismiss{Vault: mwVault(dir, here), Ranking: ranking, Warn: cmd.ErrOrStderr(), Out: cmd.OutOrStdout()}.
				Run(cmd.Context(), args, bead, why)
		},
	}
	cmd.Flags().StringVar(&bead, "bead", "", "the bead the idea was filed under")
	cmd.Flags().StringVar(&why, "why", "", "why the idea was decided against or already done")
	cmd.Flags().StringVar(&ranking, "ranking", "", "the ranking stamp mw loop rank printed with the numbers (required for numbers)")
	return cmd
}

// newLoopBriefRun is the loop's reads as mw loop brief and the weekly digest
// make them: one report from since (zero is the default window), the register,
// the investments and the improvements ledger, all in the vault at dir.
func newLoopBriefRun(dir, here string, since time.Time) (application.LoopBriefRun, error) {
	share, shareMin, shareMax, err := investShareSettings()
	if err != nil {
		return application.LoopBriefRun{}, err
	}
	files := mwVault(dir, here)
	return application.LoopBriefRun{
		Report: application.FactoryReport{
			Tracker:     mwGateway(dir, here),
			Files:       files,
			Benchmarks:  vault.Benchmarks{Vault: files},
			Rules:       files,
			Seat:        BuilderSeat,
			Since:       since,
			Investments: files,
			InvestShare: share, InvestShareMin: shareMin, InvestShareMax: shareMax,
		},
		Errors:       files,
		Seat:         BuilderSeat,
		Investments:  files,
		Improvements: files,
	}, nil
}
