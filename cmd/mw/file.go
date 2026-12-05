package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// newFileCmd builds `mw file`: the one way the Mayor's plan becomes tracked
// work. It writes nothing until the whole plan holds together, and what it
// writes is held back from every dispatcher until somebody approves it.
func newFileCmd() *cobra.Command {
	var approved bool
	var waive []string
	var because string
	var guestAsk string
	var check bool
	var parent string

	cmd := &cobra.Command{
		Use:   "file <plan.json>",
		Short: "File the Mayor's plan as an epic and its stories, held until approved",
		Long: "file reads a plan — an epic with the default path its stories inherit, and the stories,\n" +
			"each with its acceptance criteria, its estimate, whatever it overrides of that path and\n" +
			"what it needs done first — and checks the whole of it before writing any of it: every\n" +
			"story must resolve to a path, carry acceptance criteria, and wait only on stories the\n" +
			"plan has and not on itself, directly or in a circle.\n\n" +
			"A story may name the repo paths it expects to change as \"files\", which is filed as its\n" +
			"files key. A story's overrides may also name its \"size\", one of XS|S|M|L|XL, filed as its\n" +
			"size key. Under each story filed, mw prints the open or running stories on its rig whose\n" +
			"files overlap (the running ones on its rig, if it names none) as 'in flight: <id> <title>\n" +
			"(shares <path>)', with the bd dep add that would make it wait. It adds nothing itself.\n" +
			"A story whose files exist in none of its rig's checkout on this host is named, as a warning,\n" +
			"'<id>: none of its files exist in <rig>: wrong rig?'; a story of new files alone may be\n" +
			"warned of too.\n\n" +
			"Every story is filed held, so that nothing can be dispatched from a plan nobody has\n" +
			"approved. --approve releases them all as they are filed; without it, mw asks, and an\n" +
			"unattended run leaves them held.\n\n" +
			"A rig's file in the vault (rigs/<rig>.toml) may list epic_sections, headings the epic's\n" +
			"description must contain, and epic_last_story_labels, labels the epic must carry on a story\n" +
			"that waits on every other: a plan that lacks either is refused, naming each, and nothing is\n" +
			"written. Only the Governor's word excuses one: --waive <name> (once for each) with --because\n" +
			"\"<his words>\", which are written on the epic.\n\n" +
			"A rig's file may also say guest = \"<owner>\": a guest repo, whose owner is not the Governor.\n" +
			"A plan with a story in one is refused, naming the rig and the owner, and nothing is\n" +
			"written, unless the owner asked: --guest-ask \"<their words>\", which are written on the\n" +
			"epic. mw status and mw brief show 'guest: <owner>' beside such a rig's stories.\n\n" +
			"A story that names files and a size is told 'test callers: N for size S (allows M)': N is the\n" +
			"rig's test files (features/, tests/, *_test.go) that call something its files declare (a Go\n" +
			"file's exported names, a TS or JS file's import path), counted in the checkout on this host. XS allows 5, S 10, M 20, L 35, XL 50.\n" +
			"Over that, 'WARN: N test callers for size S; split ... or size up; or, where no signature changes, callers_ok=\"<why>\"' goes to stderr, and --check\n" +
			"fails, unless the story says why not as \"callers_ok\": \"<why>\", which is also written to the filed\n" +
			"story's metadata, so that mw path set on it is quiet too.\n\n" +
			"A story of size L or XL whose acceptance criteria ask for more than one of a new setting, a new\n" +
			"component and a removal is warned of on stderr, naming the criteria of each (mw-gq6.852): it is\n" +
			"more than one session finishes. Never a refusal.\n\n" +
			"A story whose acceptance has a criterion that says it is the landing check 'from his use' or 'not the Builder's'\n" +
			"is warned of on stderr, as mw path set warns: a Builder is held to every acceptance line, so that check\n" +
			"belongs on a VERIFY AFTER LANDING line of the description (mw-gq6.1567). Never a refusal.\n\n" +
			"A criterion that runs 'vitest run' on a .feature file is warned of too, naming the steps file\n" +
			"(features/steps/<x>.steps.tsx) to run instead, since vitest runs 0 tests on a .feature file (mw-gq6.1775).\n\n" +
			"--parent <epic-id> files the plan's stories, held, under an epic that exists already (a design\n" +
			"story's build stories, say): no epic is made, the plan's epic block gives only the default path,\n" +
			"and each story carries that whole path on its own metadata. A story's \"needs\" may then also name a\n" +
			"bead outside the plan; one that does not exist is refused, naming it. What the rig requires of an\n" +
			"epic (epic_sections, epic_last_story_labels) is not asked, and --waive does not apply. The stories are\n" +
			"released one by one (mw release <story-id>), never by the epic, which holds other stories.\n\n" +
			"--check runs every one of these checks and files nothing: it prints every refusal across\n" +
			"every story of the plan at once, exits non-zero if there is any, and otherwise prints\n" +
			"the priority each story would be filed at (P0 to P4) and 'ok: <n> stories would be filed'.\n" +
			"--waive and --guest-ask count as they do when filing.\n\n" +
			"An epic's or a story's \"priority\" is 0 (P0, the most urgent) to 4; absent, the tracker's\n" +
			"default (P2) stands. Any other number is refused, naming the story. The tree mw file prints\n" +
			"says each story's priority beside its state.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			written, err := os.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("reading the plan: %w", err)
			}
			plan, err := domain.ParsePlan(written)
			if err != nil {
				return fmt.Errorf("reading %s: %w", args[0], err)
			}

			gateway, err := beads.FromConfig()
			if err != nil {
				return err
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}

			// A rig table that cannot be read costs the plan only the wrong-rig warning.
			rigs, _ := config.Rigs()
			gristApps, _ := config.GristApps()
			retired, err := config.RetiredHosts()
			if err != nil {
				return err
			}
			host, _ := config.Host() // only names the vault checkout the book is read from
			cloudBook, cloudPlan := cloudStatus(dir, host)
			// Limits that cannot be read leave the fix queue its default limit.
			dampers, _ := config.Dampers()
			filing := application.File{
				Graph:     gateway,
				FixLimit:  dampers.ReadyFixesPerRig,
				Retired:   retired,
				CloudBook: cloudBook,
				CloudPlan: cloudPlan,
				Tracker:   gateway,
				Rules:     vault.New(dir),
				Rigs:      rigs,
				RigFiles:  rig.Files{},
				GristApps: gristApps,
				Waive:     application.EpicWaiver{Names: waive, Because: because},
				GuestAsk:  guestAsk,
				Parent:    parent,
				Contacts:  contactBook(),
				Out:       cmd.OutOrStdout(),
				Err:       cmd.ErrOrStderr(),
				Approve:   approval(cmd, approved),
			}
			if check {
				return filing.Check(cmd.Context(), plan)
			}
			_, err = filing.Run(cmd.Context(), plan)
			return err
		},
	}

	cmd.Flags().BoolVar(&approved, "approve", false,
		"release the stories as they are filed, instead of leaving them held")
	cmd.Flags().StringArrayVar(&waive, "waive", nil,
		"a requirement of the rig the Governor waived for this epic, by name; needs --because")
	cmd.Flags().StringVar(&because, "because", "",
		"the Governor's own words for waiving it, written on the epic")
	cmd.Flags().StringVar(&guestAsk, "guest-ask", "",
		"the owner's own words asking for work in a guest rig, written on the epic; needed to file a plan in one")
	cmd.Flags().StringVar(&parent, "parent", "",
		"file the stories under this existing epic instead of making one: held, each carrying the plan's default path")
	cmd.Flags().BoolVar(&check, "check", false,
		"run every check filing runs, print every refusal across the plan, and file nothing")
	return cmd
}

// approval is who says whether the filed stories may be released: --approve if
// it was given, the person at the terminal if there is one, and nobody at all
// otherwise — an unattended run files the plan and leaves it held, which is the
// safe way round.
func approval(cmd *cobra.Command, approved bool) func(context.Context, application.FiledPlan) (bool, error) {
	if approved {
		return func(context.Context, application.FiledPlan) (bool, error) { return true, nil }
	}
	in := cmd.InOrStdin()
	if !atATerminal(in) {
		return nil
	}
	return func(_ context.Context, filed application.FiledPlan) (bool, error) {
		return confirm(in, cmd.OutOrStdout(),
			fmt.Sprintf("\nRelease all %d stories of %s to the dispatcher? [y/N] ", len(filed.Stories), filed.EpicID))
	}
}

// confirm asks a question and reads the answer. Anything but a plain yes is a
// no: filing again is cheap, and releasing work nobody meant to release is not.
func confirm(in io.Reader, out io.Writer, question string) (bool, error) {
	fmt.Fprint(out, question)

	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// atATerminal reports whether there is a person to ask on the other end. It is
// the standard library's answer to that question rather than a true isatty,
// which would cost a dependency: a terminal is a character device, and so is
// /dev/null, which is how an unattended run is usually given no input. Both
// ends of the guess are safe — a pipe is never asked, and a run nobody answers
// leaves the plan held.
func atATerminal(in io.Reader) bool {
	file, isFile := in.(*os.File)
	if !isFile {
		return false
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return file.Name() != os.DevNull
}
