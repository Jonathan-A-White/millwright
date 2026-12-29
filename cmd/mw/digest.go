package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"

	"github.com/spf13/cobra"
)

// newDigestCmd builds `mw digest`, the Governor's weekly digest of the demos
// the Mayor verified himself.
func newDigestCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "digest",
		Short: "The weekly digest: one card for the factory demos the Mayor verified himself",
		Args:  cobra.NoArgs,
	}
	root.AddCommand(newDigestSendCmd())
	return root
}

// newDigestSender is what mw digest send posts its card through: the very
// application.PosternSend mw postern send builds, set up only when the card
// is sent, so a dry run needs no postern key. A test swaps it.
var newDigestSender = func(gateway *beads.Gateway) application.PosternSender {
	return handsPush{gateway: gateway}
}

// newDigestSendCmd builds `mw digest send`.
func newDigestSendCmd() *cobra.Command {
	var dryRun bool
	var parent string
	cmd := &cobra.Command{
		Use:   "send [--dry-run] [--parent <bead>]",
		Short: "File a 'Weekly digest <date>' bead of the verified demos labelled digest and send one decision card on it",
		Long: "send lists every open or held, unclaimed demo labelled " + application.LabelDigest + " whose comments include one\n" +
			"beginning VERIFIED, files an open task bead 'Weekly digest <YYYY-MM-DD>: N factory demos' under\n" +
			"--parent (default " + application.DigestDefaultParent + ") listing each one's id, title and VERIFIED line, and sends one\n" +
			"decision-needed card on it naming each demo by its full id, offering 'A: Looks good on all N'\n" +
			"(recommended) and '" + application.DigestHoldOption + "'. A labelled demo with no VERIFIED comment is\n" +
			"printed as not verified, left out. After the demos the card carries a 'Factory loop' section read\n" +
			"as mw loop brief reads it: PICKS (the investment stories filed in the last 7 days, each with its\n" +
			"Expect line), VERDICTS (factory changes that reached 14 days with KEPT or WORSE, and the mw invest\n" +
			"outcomes recorded) and SHARE (the investment line and its bound, with 'moved to N% on <date>' when\n" +
			"the target differs from the one the previous digest bead recorded). With no demos but a pick or a\n" +
			"verdict the card still goes out, saying 'no factory demos this week'; with neither it prints\n" +
			"'nothing to digest' and sends nothing. The card also lists, under 'Questions held for Monday', every open\n" +
			"bead whose newest '" + application.QuestionForMondayPrefix + "' comment (what mw postern send writes instead of a card while his review\n" +
			"queue is over its limit) has no later ANSWER, no card sent and no '" + application.QuestionWithdrawnPrefix + " <why>'\n" +
			"comment (mw note writes it, and the why is required) on that bead: the bead id and the question,\n" +
			"one line each, at most [digest] max_questions of them (default 5, the hot rigs first, ending '+N more: " + application.DigestMoreCommand + "';\n" +
			"0 lists them all), then under '" + application.DigestTwiceHeading + "' each question a card was sent for on\n" +
			"[digest] provisional_after digests (default 2; 0 prints no heading) with no ANSWER: a listing for the Mayor, who decides; mw changes no bead. A week with only\n" +
			"those still goes out. After the new card is sent, the card of an older weekly digest with no ANSWER is cleared, with\n" +
			"'replaced by the weekly digest of <date>' written on that digest's bead; an answered one is left alone. --dry-run prints the card and files and sends nothing.",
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
			gateway := mwGateway(dir, here)
			loop, err := newDigestLoop(dir, here)
			if err != nil {
				return err
			}
			settings, err := config.Digest()
			if err != nil {
				return err
			}
			send := digestOf(gateway, loop, settings, cmd.OutOrStdout())
			send.Notes, send.Parent, send.DryRun = gateway, parent, dryRun
			_, err = send.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the card; file and send nothing")
	cmd.Flags().StringVar(&parent, "parent", application.DigestDefaultParent, "the bead the digest is filed under")
	return cmd
}

// digestSpringJob is the job that sends the weekly digest (mw digest send) by
// itself: on Mondays from 11:00 UTC, once, on the home only. Its events' actor
// is digest@<host>.
func digestSpringJob(host string, out io.Writer) (application.SpringJob, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.SpringJob{}, err
	}
	gateway := mwGateway(dir, host)
	weekly := &application.DigestWeekly{
		Notes: gateway,
		Home: func(ctx context.Context) (bool, error) {
			return application.IsHome(ctx, mwVault(dir, host), host)
		},
		Send: func(ctx context.Context) error {
			loop, err := newDigestLoop(dir, host)
			if err != nil {
				return fmt.Errorf("mw digest send: %w", err)
			}
			settings, err := config.Digest()
			if err != nil {
				return fmt.Errorf("mw digest send: %w", err)
			}
			_, err = digestOf(gateway, loop, settings, out).Run(ctx)
			if err != nil {
				return fmt.Errorf("mw digest send: %w", err)
			}
			return nil
		},
		Err: out,
	}
	return weekly.Job(), nil
}

// digestOf is the digest both the hand and the follower send: the card holds at
// most the [digest] table's max_questions held questions, lists those twice
// unanswered under provisional_after, and clears the card of an older weekly
// digest nobody answered.
func digestOf(gateway *beads.Gateway, loop application.LoopSource, settings config.DigestSettings, out io.Writer) application.Digest {
	sender := newDigestSender(gateway)
	return application.Digest{
		Tracker: gateway, Sender: sender, Loop: loop, Graph: gateway, Out: out,
		MaxQuestions: settings.MaxQuestions, ProvisionalAfter: settings.ProvisionalAfter,
		// Quiet: the old card goes, and his Channels gain no unread row for it.
		Clear: application.PosternClear{Beads: gateway, Notes: gateway, Sender: sender, Quiet: true},
	}
}

// newDigestLoop is the digest card's Factory loop section's source: the loop
// brief's reads over the default window, with the investment stories filed in it.
func newDigestLoop(dir, here string) (application.LoopSource, error) {
	run, err := newLoopBriefRun(dir, here, time.Time{})
	if err != nil {
		return nil, err
	}
	run.Picks = true
	return run, nil
}
