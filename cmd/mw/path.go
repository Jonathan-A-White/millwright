package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/tmux"

	"github.com/spf13/cobra"
)

// newPathCmd builds `mw path`: setting and reading a story's path keys.
func newPathCmd() *cobra.Command {
	path := &cobra.Command{
		Use:   "path",
		Short: "Set or show a story's path",
	}
	path.AddCommand(newPathSetCmd(), newPathShowCmd())
	return path
}

func newPathSetCmd() *cobra.Command {
	var from, after, hold, overClaim, force string
	cmd := &cobra.Command{
		Use:   "set <story-id> [--from <sibling-id>] [--after <ids|none>] [--hold \"<why>\"] [key=value ...]",
		Short: "Set a story's path keys in one write",
		Long: "set gives a story its path keys (rig, branch, harness, model, effort, formula, host,\n" +
			"files, size) in one write, in place of one bd update --set-metadata call for each.\n" +
			"size=XS|S|M|L|XL is how big the Mayor judges the story: a key of the path, never a line in\n" +
			"the body. files is the comma-separated repo paths or globs the story expects to change:\n" +
			"dispatch does not start it while a running story on its rig shares one. bump=minor has the landing raise\n" +
			"the rig's minor version, patch reset to 0, in place of its patch: the epic's last story\n" +
			"says it here, and a Builder never edits the version itself.\n\n" +
			"  mw path set B --from A               copy the seven keys from the story A\n" +
			"  mw path set B --from A model=opus    copy them, with model overridden\n" +
			"  mw path set B rig=lampas             set only the rig\n" +
			"  mw path set B size=M                 set only the size (XS, S, M, L or XL)\n" +
			"  mw path set B files=src/Reader.tsx,src/data/Rows.ts\n\n" +
			"Only the seven keys are copied from the sibling, never its files nor its other\n" +
			"metadata. --from does not copy size (nor bump): a size is the story's own, so give it\n" +
			"as size=S after --from. On a rig whose file says files_expected = true, --from with no files= prints\n" +
			"'files not copied from A: pass files=' on stderr. An unknown key, a sibling with no rig, and a story that is in\n" +
			"progress or closed are refused, and nothing is written: a path is adjusted only before a story starts.\n" +
			"So is a files key naming a directory of more than " + strconv.Itoa(application.MostFilesInADirectory) + " files in the rig's checkout here, a glob matching more than that, or\n" +
			"a whole directory (src/, src/**) or a glob ending in a wildcard (tests/e2e/*.ts) where the rig is not\n" +
			"checked out to count it.\n\n" +
			"--over-claim \"<why>\" adjusts the path of a story a Builder has claimed all the same, writes the why on it as an\n" +
			"OVER-CLAIM: comment and, when a session works the story, types a line naming the keys changed into it, as\n" +
			"mw note --to-builder does (a line that cannot be typed is said on stderr and the path stands); a closed story\n" +
			"is refused whatever it says.\n\n" +
			"A story with files and a size is told 'test callers: N for size S (allows M)': the rig's test\n" +
			"files (features/, tests/, *_test.go) calling what its files declare, against XS 5, S 10, M 20,\n" +
			"L 35, XL 50. Over that, a WARN on stderr says to split the story or size it up, or, where no signature changes, to give callers_ok; nothing is refused.\n" +
			"callers_ok=\"<why>\" is the story's own reason the callers are fine (say, the change is additive): the count\n" +
			"line still prints for it, the WARN does not, and --from does not copy it. On a rig whose file says\n" +
			"release_on_path = true, a story over its size's callers with no callers_ok is not released by --after: it stays held with a\n" +
			"HELD: comment naming the count and the limit, and 'NOT released' is printed; size it up or give callers_ok, and run it again.\n" +
			"The files key is counted against the size too: XS 4, S 8, M 12, L 16, XL 24 files ('WARN: files named: N for size S (allows M)' on stderr).\n" +
			"Likewise files_ok=\"<why>\" is the story's own reason it may name more: on a release_on_path rig a story over its size's files with\n" +
			"no files_ok is not released by --after, and stays held with a HELD: comment naming the count and the allowance; size it up or give\n" +
			"files_ok, and run it again. --from does not copy it (mw-gq6.2100).\n" +
			"Likewise a fix that would take its rig's ready fixes past the [dampers] ready_fixes_per_rig limit is not released by\n" +
			"--after: one 'held: <id>: fix queue · <rig>: N of limit L: release refused' line says so; release it with\n" +
			"mw release <id> --over-damper \"<why>\" (mw-gq6.1871).\n\n" +
			"Writing a size L or XL on a story whose acceptance criteria ask for more than one of a new\n" +
			"setting, a new component and a removal says so on stderr, naming the criteria (mw-gq6.852).\n" +
			"The size is also the story's turn cap: XS 60, S 90, M 120, L 160, XL 200, unless max_turns is set.\n\n" +
			"An acceptance criterion that says it is the landing check 'from his use' or 'not the Builder's' gets a WARN on\n" +
			"stderr: a Builder is held to every line of the acceptance and cannot run it; put it on a VERIFY AFTER\n" +
			"LANDING line of the description (mw-gq6.1567). Nothing is refused.\n\n" +
			"An acceptance criterion that runs 'vitest run' on a .feature file gets a WARN on stderr naming the steps file\n" +
			"(features/steps/<x>.steps.tsx) to run instead: vitest runs 0 tests on a .feature file (mw-gq6.1775). Nothing is refused.\n\n" +
			"An acceptance criterion that names a live URL of a served rig, or says it is judged after the fix lands, gets a\n" +
			"WARN on stderr, and on --after a release (on a release_on_path rig) is refused for it: the story stays held with one\n" +
			"'held:' line naming the criterion, since no Builder can meet it before landing. Move it to a 'Verify strings:' line\n" +
			"or to mw verify, or give --force \"<why>\" to release the story anyway: the why is written on the story as a\n" +
			"RELEASED WITH --force: comment (mw-gq6.1686).\n\n" +
			"An acceptance criterion that names mw budget, the age key, gdrive or YNAB, on a story whose host is not a home\n" +
			"host (laptop or desktop), gets a WARN on stderr, as mw release prints it: those secrets live on a home host alone,\n" +
			"so pin the story there (mw-gq6.1578). Nothing is refused.\n\n" +
			"On a rig whose file lists laptop_only_terms (lampas: lxx:rechoose, lxx:ship, lxx:twins, data/raw), a story whose\n" +
			"acceptance or description names one is refused when the path would leave it host=auto, or pinned with no host_why\n" +
			"(dispatch moves that to auto): a cloud host lacks the data and the Morpheus cache. Pin it with its reason, as\n" +
			"mw path set <id> host=laptop host_why=\"<why>\"; nothing is written otherwise (mw-gq6.1877).\n\n" +
			"After the write, a story that mw dispatch would pass over is named, before it is un-held: no files key on a\n" +
			"rig whose file says files_expected = true, a bug with no Sweep: line, a Tester story with no Landed story:\n" +
			"line. A warning only; nothing is refused for it.\n\n" +
			"host_why=\"<why>\" is the key that says " + application.HostWhyHelp + " (say, only the Laptop has Docker).\n" +
			"A host named with no host_why on the story or its epic gets a WARN on stderr: mw dispatch moves the story to\n" +
			"host=auto once that host has had no room for repath_no_room_minutes (60 by default), so add host_why=\"<why>\" to\n" +
			"keep it. Nothing is refused (mw-gq6.1702).\n\n" +
			"A path that pins a story to a home host (laptop or desktop) on a rig named under [heavy_net] gets a\n" +
			"WARN on stderr naming host=auto: that rig installs dependencies, so its stories are not started while\n" +
			"the host's network is metered, and a pin keeps any other host from taking them. It is set all the same.\n\n" +
			"A story in an epic whose rig asks for a last story (epic_last_story_labels) with exactly one\n" +
			"open or held story carrying it is made a need of that story, and one line says so.\n\n" +
			"--after <id,id|none> names the stories this one waits on: each is added as a blocker before the\n" +
			"path is written, in the one command (--after none is a story that waits on nothing). On a rig\n" +
			"whose file in the vault says release_on_path = true (off by default), a held story given --after\n" +
			"is then released, last, as mw release <id> releases it, with the comment 'released on path set'.\n" +
			"It stays held, and one 'held: <id>: <reason>' line says why, when it has a hold label (grilling,\n" +
			"wayfinder:grilling, hitl, demo, icebox), a HELD: comment, a hold on the Governor's word, no files\n" +
			"key on a rig that expects one, no rig or branch, or a gate mw dispatch would pass it over at (a bug\n" +
			"with no Sweep: line, a Tester story with no Landed story: line), or, for a story labelled model-story, the pace of\n" +
			"mw release-paced: usage over 60% of the week, missing or stale, or 3 model stories of its epic open\n" +
			"or running. With no --after nothing is released, and on a release_on_path rig one 'held:' line on stderr says so; on a rig\n" +
			"without the key --after only adds the dependencies, and one 'held:' line on stderr says a held story is still held and\n" +
			"names mw release <id>.\n" +
			"--hold \"<why>\" keeps a held story held, and holds an open one, and writes HELD: <why> on it, so a hold always has a\n" +
			"written reason; it releases nothing, with or without --after (mw-gq6.1904).\n" +
			"--hold or --after given alone, with no key=value and no --from, does its own job on a story that has a path: it\n" +
			"writes no path key, only the HELD: comment or the waits (and the release, on a release_on_path rig). With none of\n" +
			"--from, key=value, --hold and --after, nothing is set and the command says so (mw-gq6.1901).",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			// A rig table that cannot be read leaves no checkout to count a
			// directory in: a whole directory is refused, a plain name taken.
			rigs, _ := config.Rigs()
			// Likewise a [heavy_net] table that cannot be read warns of nothing.
			heavy, _ := config.HeavyNet()
			if cmd.Flags().Changed("over-claim") && strings.TrimSpace(overClaim) == "" {
				return fmt.Errorf("--over-claim needs a reason, as --over-claim \"the Builder is on the wrong model\"")
			}
			var afterIDs []string
			if cmd.Flags().Changed("after") {
				if afterIDs, err = parseAfter(after); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("hold") && strings.TrimSpace(hold) == "" {
				return fmt.Errorf("--hold needs a reason, as --hold \"waits for the demo\"")
			}
			// The usage readings pace a story labelled model-story, as mw release-paced does.
			var readings application.UsageReadings
			if dir, vaultErr := config.Vault(); vaultErr == nil {
				if host, hostErr := config.Host(); hostErr == nil {
					readings = application.UsageReadings{Notes: mwGateway(dir, host)}
				}
			}
			usageLine, err := config.PaceUsageLine()
			if err != nil {
				return err
			}
			maxAtOnce, err := config.PaceMaxAtOnce()
			if err != nil {
				return err
			}
			retired, err := config.RetiredHosts()
			if err != nil {
				return err
			}
			var cloudBook application.CloudBook
			var cloudPlan application.CloudPlan
			if dir, vaultErr := config.Vault(); vaultErr == nil {
				if host, hostErr := config.Host(); hostErr == nil {
					cloudBook, cloudPlan = cloudStatus(dir, host)
				}
			}
			// A config that cannot be read costs the warning of a pin only its number of minutes.
			repathNoRoom, _ := config.RepathNoRoom()
			// Limits that cannot be read leave the fix queue its default limit.
			dampers, _ := config.Dampers()
			fixLimit := dampers.ReadyFixesPerRig
			_, err = application.PathSet{Tracker: gateway, RepathNoRoom: repathNoRoom, Retired: retired, CloudBook: cloudBook, CloudPlan: cloudPlan, Readings: readings, Graph: gateway, FixLimit: fixLimit, UsageLine: usageLine, MaxAtOnce: maxAtOnce, Rigs: rigs, HeavyNet: heavy, RigFiles: rig.Files{}, Rules: rigRulesIfKnown(), Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(),
				After: afterIDs, Hold: hold, OverClaim: overClaim, Typer: pathTyper(cmd, overClaim), Force: force}.
				Run(cmd.Context(), args[0], from, args[1:])
			return err
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the sibling story to copy the seven path keys from")
	cmd.Flags().StringVar(&after, "after", "", "the stories this one waits on, comma-separated, or none; on a rig with release_on_path = true it also releases the held story")
	cmd.Flags().StringVar(&overClaim, "over-claim", "", "why the path of a story a Builder has claimed (in progress, or a live claim) is adjusted all the same; written as an OVER-CLAIM: comment")
	cmd.Flags().StringVar(&force, "force", "", "why a story with a criterion no Builder can meet before landing (a live URL, or judged after the fix lands) is released on --after all the same; written as a RELEASED WITH --force: comment")
	cmd.Flags().StringVar(&hold, "hold", "", "why the story stays held: written as a HELD: comment; nothing is released")
	return cmd
}

// parseAfter reads --after: story ids separated by commas, or the one word none
// for a story that waits on nothing, which is an empty list that is given.
func parseAfter(after string) ([]string, error) {
	after = strings.TrimSpace(after)
	if after == "" {
		return nil, fmt.Errorf("--after needs story ids separated by commas, or none")
	}
	if strings.EqualFold(after, "none") {
		return []string{}, nil
	}
	ids := strings.Split(after, ",")
	for _, id := range ids {
		if strings.EqualFold(strings.TrimSpace(id), "none") {
			return nil, fmt.Errorf("--after none stands alone: it is a story that waits on nothing, so it cannot be listed with other ids")
		}
	}
	return ids, nil
}

func newPathShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <story-id>",
		Short: "Print a story's ten path keys",
		Long: "show prints the eleven path keys of a story as it is worked by them. On a rig whose file\n" +
			"in the vault says files_expected = true, a story with no files key also gets one line\n" +
			"saying so: a warning, and the keys are printed all the same. So does a bug with no Sweep: line and a\n" +
			"Tester story with no Landed story: line: each is a story mw dispatch passes over.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			_, err = application.PathShow{Tracker: gateway, Rules: rigRulesIfKnown(), Out: cmd.OutOrStdout()}.Run(cmd.Context(), args[0])
			return err
		},
	}
}

// pathTyper is how a path set over a claim reaches the Builder's live session, as
// mw note --to-builder types its note (mw-gq6.2106). It reads the host only when
// --over-claim is given.
func pathTyper(cmd *cobra.Command, overClaim string) application.BuilderTyper {
	if overClaim == "" {
		return application.BuilderTyper{}
	}
	host, err := config.Host()
	if err != nil {
		return application.BuilderTyper{}
	}
	return application.BuilderTyper{Host: host, Runner: tmux.New(), Reach: lazyBuilderReach{out: cmd.ErrOrStderr()}}
}
