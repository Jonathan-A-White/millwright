package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"

	"github.com/spf13/cobra"
)

// newStuckCmd builds `mw stuck`: the held beads that live beads wait behind.
func newStuckCmd() *cobra.Command {
	var inversions, dampers bool
	cmd := &cobra.Command{
		Use:   "stuck",
		Short: "List the held beads that live beads wait behind and that cannot move on their own",
		Long: "stuck lists every held root that live beads wait behind, transitively, over 'blocks' links: a chain\n" +
			"that can never move until the root does. A live bead is open or in progress, and not an epic. The\n" +
			"roots are:\n\n" +
			"  - an iced bead (label icebox); mw ice moves a bead behind its dependents when it ices it\n" +
			"  - a held (deferred) bead whose blockers are all closed and which has no reason to be held: none of\n" +
			"    the labels grilling, wayfinder:grilling, hitl (or hitl:<kind>), demo or icebox, and no comment opening '" + application.HeldCommentPrefix + "'\n" +
			"    (write 'HELD: <why>', or 'HELD by <who>: <why>', on a bead held on purpose and it is left alone)\n" +
			"  - a claimed bead whose lease ran out over " + strconv.Itoa(int(application.StuckClaimAge/time.Hour)) + " hours ago with no heartbeat since: a claim with no\n" +
			"    session (a claim bd shows no lease for is not seen)\n\n" +
			"Each root is printed with the count and the ids of the live beads behind it; a root with nothing live\n" +
			"behind it is not listed.\n\n" +
			"After the roots, it lists the held stories past their reason, grouped by epic, with the count: held (not\n" +
			"iced, no reason label, no blocker unfinished), whose newest '" + application.HeldCommentPrefix + "' comment names beads (mw-...) that have all\n" +
			"closed. One whose reason names a bead still open, or none, is not listed; mw release puts one back.\n\n" +
			"mw status shows the roots as a 'stuck:' line in its DAMPERS section, and the\n" +
			"sleep pass reads this output. It reads and writes nothing, runs no model and always exits 0 when it\n" +
			"could read the beads.\n\n" +
			"With --inversions it prints instead every priority inversion, one a line, with no cut (mw status cuts\n" +
			"its list at 8): a bead below the priority of the live beads that wait on it, as 'id P2→P1 waited on by\n" +
			"<id> (P1)', the raise being a proposal; a his-priority bead prints 'id P3 (his)' and no raise. With none\n" +
			"it prints a single line saying so. It reads and writes nothing.\n\n" +
			"With --dampers it prints instead every DAMPERS alarm mw status shows, each with every bead it names,\n" +
			"one a line (mw status cuts a list at 5 and ends it '+N (all: mw stuck --dampers)'): the review queue's\n" +
			"cards, demos and hands steps, the untouched P1s, the waiting demos, the grillings with no card, the\n" +
			"needs-you line when his badge's count is over needs_you. With\n" +
			"no alarm tripped it prints a single line saying so. After the alarms it always prints two lines: his\n" +
			"review queue against its limit (the limit of review_queue is judged on that alone) and, beside it,\n" +
			"the number Postern's Needs you badge shows, split by kind (cards, demos, hands steps, landings\n" +
			"waiting for his look, other), with his To do items beside it. A bead is counted once in the review\n" +
			"queue: one that is a demo and has a card is one line, and its hands steps are on that line with their\n" +
			"ids. After the queue it lists every question held for Monday and, under '" + application.DigestTwiceHeading + "',\n" +
			"each question a card was sent for on [digest] provisional_after digests (default 2; 0 prints no\n" +
			"heading) with no ANSWER. It reads and writes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if dampers {
				dir, err := config.Vault()
				if err != nil {
					return err
				}
				host, err := config.Host()
				if err != nil {
					return err
				}
				// The alarms read the list of every bead for the work in hand, the
				// graph and the stuck check: the status tracker keeps it, so bd is
				// asked for it once (mw-6ww.175.30).
				tracker, stop := keptStatusTracker(dir, host, cmd.ErrOrStderr())
				defer stop()
				survey, err := damperSurvey(tracker, dir, host)
				if err != nil {
					return err
				}
				report, err := survey.DamperCounts(cmd.Context())
				if err != nil {
					return err
				}
				fmt.Fprint(cmd.OutOrStdout(), report.FullList(), report.QueueLines())
				// The questions the digest cut at max_questions are listed here in
				// full, with the twice unanswered under their heading: a listing for
				// the Mayor to read, written to no bead.
				settings, err := config.Digest()
				if err != nil {
					return err
				}
				listing, err := application.QuestionListing{Reader: application.QuestionReader{
					Tracker: tracker, Graph: tracker, ProvisionalAfter: settings.ProvisionalAfter,
				}}.Text(cmd.Context())
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "mw stuck --dampers: the questions are not listed: %v\n", err)
					return nil
				}
				fmt.Fprint(cmd.OutOrStdout(), listing)
				return nil
			}
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			if inversions {
				list, err := application.InversionLister{Graph: gateway}.List(cmd.Context())
				if err != nil {
					return err
				}
				fmt.Fprint(cmd.OutOrStdout(), list)
				return nil
			}
			report, err := application.StuckSurvey{Graph: gateway, Comments: gateway, Descriptions: gateway, Claims: gateway, GiveWay: application.GiveWayReader{Notes: gateway, Stale: giveWayStaleSetting()}}.Find(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), report.String())
			return nil
		},
	}
	cmd.Flags().BoolVar(&inversions, "inversions", false, "print every priority inversion, one a line, instead of the stuck roots")
	cmd.Flags().BoolVar(&dampers, "dampers", false, "print every DAMPERS alarm with all the beads it names, one a line, instead of the stuck roots")
	cmd.MarkFlagsMutuallyExclusive("inversions", "dampers")
	return cmd
}
