package main

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/gitcmd"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newGroomCmd builds `mw groom <rig> [--json]` and `mw groom maps [--json]`: the Mayor's weekly grooming
// list of a rig, at zero tokens (mw-6ww.119.10.7).
func newGroomCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "groom <rig> [--json] | maps [--json]",
		Short: "List what a rig's weekly grooming looks at: FEATURES against target, the fix budget, finished epics, stuck holds, ice candidates, paced lists, fold groups",
		Long: "groom reads the tracker once and prints, for the rig, the week's lists the Mayor grooms from:\n\n" +
			"  - FEATURES: the last 7 days' landings by lane against the rig's feature_share, and its feature_floor\n" +
			"    against the features ready now\n" +
			"  - the fix budget: (1 - feature_share) of the week's non-express landings, against the fixes landed,\n" +
			"    running and ready\n" +
			"  - every open epic whose every child is closed ('done, still open') and every epic whose only\n" +
			"    unfinished children are demos\n" +
			"  - every held bead with live beads behind it and no '" + application.HeldCommentPrefix + "' reason (as mw stuck)\n" +
			"  - features whose root blocker is a bug, with the bug\n" +
			"  - auto-found beads (found-at-close, a Tester's, [taste]) held 21 days or more: ice candidates, never\n" +
			"    one labelled his-report or his-priority, nor one a feature waits on\n" +
			"  - paced lists (plans/*/release-order*.txt) of the rig with nothing open or running\n" +
			"  - fold groups of 3 or more, as mw fold groups them (class, screen or dir:<directory>), with\n" +
			"    found-at-close and [taste] beads counted as bugs too\n\n" +
			"--json prints the same as eight keys: features, fix_budget, epics, held_no_reason, blocked_features,\n" +
			"ice_candidates, paced_lists, fold_groups. It runs no model and writes nothing.\n\n" +
			"mw groom maps is the weekly list of grillings and maps, of every rig and none (see its own help).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			_, err = application.Groom{
				Source: gateway, Rig: args[0], Rules: groomRules{vault.New(dir)}, Lists: vaultPacedLists{dir: dir},
				JSON: asJSON, Out: cmd.OutOrStdout(),
			}.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	cmd.AddCommand(newGroomMapsCmd())
	return cmd
}

// newGroomMapsCmd builds `mw groom maps [--json]`: the weekly list of open and
// held grillings and maps with a reason to look at each, at zero tokens
// (mw-gq6.2120).
func newGroomMapsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "maps [--json]",
		Short: "List the open and held grillings and maps that have a reason to be looked at again",
		Long: "groom maps reads the tracker once and lists the open and held grillings and maps (and every bead\n" +
			"labelled wayfinder:map) that have a reason:\n\n" +
			"  - finished: every child closed\n" +
			"  - wait over: every bead it names as its wait (a blocks link, or 'waits on', 'after' and the like\n" +
			"    in its hold reason) has closed\n" +
			"  - date passed: a YYYY-MM-DD date in its hold reason or title, ahead when written, is behind us\n" +
			"  - app warm again: labelled icebox, its ice reason says cool, and the rig it names (else its own)\n" +
			"    has commits here in the last 10 days\n" +
			"  - answered: his words on it are newer than the last verdict\n" +
			"  - asked, no answer: a QUESTION comment unanswered for 14 days\n" +
			"  - quiet: over 60 days since his last word (the day it was filed when he has none), the five\n" +
			"    quietest of the beads with no other reason\n" +
			"  - mislabelled: wayfinder:map on a child ticket\n\n" +
			"A verdict is one comment on the bead, 'map pass <date>: <verdict>, <reason>'. A bead with one newer\n" +
			"than its last change is left out. --json prints considered, judged_unchanged, beads, rigs_unread.\n" +
			"It runs no model and writes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
			// One run cache: the stories, the graph and the epics by id are
			// one listing.
			gateway, err := beads.FromConfig(append(slices.Clone(followerGatewayOptions), beads.WithRunCache())...)
			if err != nil {
				return err
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			_, err = application.GroomMaps{
				Source: gateway, Commits: checkoutCommits(rigs), JSON: asJSON, Out: cmd.OutOrStdout(),
			}.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	return cmd
}

// checkoutCommits reads the commits of the rigs checked out on this host, by rig
// name: every ref of the checkout, origin's as last fetched among them.
type checkoutCommits map[string]string

func (c checkoutCommits) Rigs(context.Context) ([]string, error) {
	return slices.Sorted(maps.Keys(c)), nil
}

func (c checkoutCommits) CommittedSince(ctx context.Context, rig string, since time.Time) (bool, error) {
	dir, known := c[rig]
	if !known {
		return false, fmt.Errorf("no checkout of it on this host")
	}
	var out, errs bytes.Buffer
	cmd := gitcmd.Command(ctx, "git", dir, "log", "--all", "--since="+since.UTC().Format(time.RFC3339), "--max-count=1", "--format=%h")
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("git log in %s: %w: %s", dir, err, bytes.TrimSpace(errs.Bytes()))
	}
	return strings.TrimSpace(out.String()) != "", nil
}

// groomRules reads a rig's file as a landing does: a key this mw does not know
// is no reason to lose the share and the floor.
type groomRules struct{ files *vault.Vault }

func (r groomRules) EpicRequirements(ctx context.Context, rig string) (domain.EpicRequirements, error) {
	required, _, err := r.files.LandingRequirements(ctx, rig)
	return required, err
}

// vaultPacedLists finds the paced lists the vault keeps: the files
// plans/<plan>/release-order*.txt and plans/<plan>/*-order.txt, one story id a
// line. A landing runs the lists a landed story is on (mw-gq6.1682).
type vaultPacedLists struct{ dir string }

func (v vaultPacedLists) PacedLists(context.Context) ([]application.PacedList, error) {
	var names []string
	for _, pattern := range []string{"release-order*.txt", "*-order.txt"} {
		found, err := filepath.Glob(filepath.Join(v.dir, "plans", "*", pattern))
		if err != nil {
			return nil, err
		}
		for _, name := range found {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	var lists []application.PacedList
	for _, name := range names {
		text, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		list := application.PacedList{}
		list.Name, _ = filepath.Rel(v.dir, name)
		for _, line := range strings.Split(string(text), "\n") {
			if line, _, _ = strings.Cut(line, "#"); strings.TrimSpace(line) != "" {
				list.IDs = append(list.IDs, strings.TrimSpace(line))
			}
		}
		lists = append(lists, list)
	}
	return lists, nil
}
