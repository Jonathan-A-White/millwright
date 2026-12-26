package main

import (
	"fmt"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/spf13/cobra"
)

// suiteLoad is the host's load as mw suite reads it; a test that is not about the
// wait for a calm host sets it nil, so that a busy host does not slow it.
var suiteLoad application.HostLoad = hostload.Proc{}

// newSuiteCmd builds `mw suite <rig>`: the rig's whole test suite, run on a
// fresh worktree of its origin's main, with the result kept in the vault. It
// spends no tokens.
func newSuiteCmd() *cobra.Command {
	var calmBound time.Duration
	var file bool
	var shadow shadowFlags
	var handOn, shadowHandOn string
	cmd := &cobra.Command{
		Use:   "suite <rig>",
		Short: "Run a rig's whole test suite on its main and keep the result in the vault",
		Long: "suite runs the whole of a rig's tests on the head of its origin's default branch, where a\n" +
			"story's gate runs only what the story touched. It cuts a fresh detached worktree named\n" +
			"suite-<rig> beside the rig's story worktrees (never the rig's own checkout) and removes it\n" +
			"after. What runs is the rig's [tests] command from the config file, then, if the rig has a\n" +
			"[changed_specs] command, that command with {specs} replaced by nothing, so every spec runs.\n" +
			"A rig with no [tests] entry is refused. A rig whose gate the host names as more than one part\n" +
			"([test_parts.<rig>]) has its parts run one after another in place of the [tests] line, the\n" +
			"gate lock given back after each part, so a gate waits behind one part and not the suite.\n\n" +
			"It first takes the host's gate lock, the one a close-out's gate and a whole mw check take, so\n" +
			"that it never runs beside a gate: it says every minute whom it waits for and since when, and a\n" +
			"lock that cannot be taken ends the suite with nothing run. It holds the lock until its tests\n" +
			"have ended. It never waits for a test-runner slot (builder_test_runs) with the lock held:\n" +
			"with none free it gives the lock back, waits for one and then takes the lock again. Then\n" +
			"it waits for the host to be calm, by the rule a close-out's gate uses (the\n" +
			"load under the core count), for at most --calm-bound (default 2h); a host that never calms is\n" +
			"run on anyway, and the result says so.\n\n" +
			"Each test file that failed is then run once more alone: for a failure of [tests], the\n" +
			"one step of the [tests] line that runs unit tests (npm test, pnpm or yarn test, vitest,\n" +
			"jest) with the file given to it, and none of the line's other steps (so `npm test -- <file>`,\n" +
			"not the install, type check, lint and build again); for a spec, the [changed_specs] command\n" +
			"with just that spec. A [tests] line with no such step has its failing file marked recheck\n" +
			"void, with the reason, and it is not run again and not filed; so is a re-run whose output\n" +
			"says it ran more than one test file. A file that fails twice is a failure; one that passes\n" +
			"alone is marked flaky.\n\n" +
			"The whole output is written to runs/suite/<rig>/<UTC date>.log in the vault (each run's\n" +
			"output capped as a gate log is), and a summary to runs/suite/<rig>/<UTC date>.json: main's\n" +
			"sha, when it started, how long it took, the load it started at, whether it gave up waiting,\n" +
			"and each failing file with its first failing test, the first lines of its error, and\n" +
			"whether it is flaky; and, when the host's wall clock stepped back by over 100 ms while a command\n" +
			"line ran, a clock_steps_back key with how many, the largest and the first 200 (the bug, comment and\n" +
			"mail then say so in one line). Over 20 such steps in an hour of command lines, a file that passed\n" +
			"alone is set aside (set_aside_for_clock): not filed or commented on, and the run is not passed; one\n" +
			"that failed alone too is filed as ever. Both are\n" +
			"committed in the vault, not pushed; mw sync carries them. A\n" +
			"second run on the same UTC day replaces the first's files.\n\n" +
			"With --file, what it found is then written down in the tracker: each failing file gets one\n" +
			"held [bug] under the rig's suite_epic (labels bug,suite, the epic's path and files=<file>), or,\n" +
			"when an open bead under that epic labelled suite already names the file, a dated comment on it\n" +
			"and no second bug. One mail to the mayor then names each bead and whether it is new. A rig with\n" +
			"no suite_epic in its rules file is refused with --file before anything runs. Without --file\n" +
			"nothing is filed and no mail is sent.\n\n" +
			"With --shadow <batch> it is the shadow run of a landed batch, which the home's follower makes for the\n" +
			"first landings of a rig in [shadow_suite] that ran its [related_tests] line: the whole [tests] line on\n" +
			"the commit the batch landed at, and no changed specs. A rig with a [shadow_parts.<rig>] table (written as [test_parts.<rig>]\n" +
			"is) has those parts run in place of the gate's; nothing else reads it. A gate queued for the lock ends the command line\n" +
			"in hand and goes first, up to 3 times a line, after which the line is let finish while the gate waits; a part\n" +
			"that fails does not end the run; each failing file is run alone once the host is calm. A file that passes\n" +
			"alone is a false alarm; one that fails again is a real miss,\n" +
			"filed as a held bug and mailed. It keeps one line in metrics/factory.jsonl and exits 0 whatever failed:\n" +
			"1 says no comparison was kept. --shadow-line gives the batch's line of that file, for a vault that has\n" +
			"not synced it. The second real miss puts the rig back on its whole gate until --shadow-clear, which\n" +
			"runs nothing and starts the rig's count again (docs/dispatch-gates.md).\n\n" +
			"A run the follower began, on the home or another host (" + application.HandOnEnv + "=" + application.HandOnRead + "), reads, while it waits\n" +
			"for its host to calm before its first command line or for its first turn at the gate lock, the ask the\n" +
			"follower writes on that host (with --hand-on ask, or --shadow-hand-on for a shadow run, when the host\n" +
			"is another) once another host has room: it then ends with nothing run, exit 9, and the run is made on\n" +
			"that host. --hand-on drop removes the ask.\n\n" +
			"Exits 0 when everything passed and 1 when any file failed or the suite could not be run, except\n" +
			"that a run whose every failing file is flaky (passed alone) and named, with --file, on a bead\n" +
			"already open exits 0: its mail and summary say it failed, and a unit that failed too would\n" +
			"only send the Mayor a second mail. A run that stopped only because the gate lock could not be\n" +
			"taken (held past the most a close-out waits) ran no test to a result: it exits 10, not 1, so that\n" +
			"the follower tells it as a suite that did not run and not as a failure of main.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if handOn != "" {
				return runHandOnAsk(cmd.Context(), "suite", application.NightlySuiteKind, args[0], handOn)
			}
			if shadowHandOn != "" {
				return runHandOnAsk(cmd.Context(), "suite", shadowStateKind, args[0], shadowHandOn)
			}
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			host, err := config.Host()
			if err != nil {
				return err
			}
			if shadow.line != "" && !cmd.Flags().Changed("shadow") {
				return fmt.Errorf("--shadow-line is the line of the batch --shadow names: say --shadow <batch> too")
			}
			if shadow.clear {
				return clearShadows(cmd.Context(), cmd.OutOrStdout(), dir, host, args[0])
			}
			rigs, err := config.Rigs()
			if err != nil {
				return err
			}
			tests, err := config.Tests()
			if err != nil {
				return err
			}
			changedSpecs, err := config.ChangedSpecs()
			if err != nil {
				return err
			}
			nice, err := config.BuilderNice()
			if err != nil {
				return err
			}
			jobs, err := config.BuilderJobs()
			if err != nil {
				return err
			}
			testRuns, err := hostTestRuns()
			if err != nil {
				return err
			}

			configuredParts, err := config.TestParts()
			if err != nil {
				return err
			}
			files := mwVault(dir, host)
			var filer *application.SuiteFiler
			if file {
				gateway := mwGateway(dir, host)
				filer = &application.SuiteFiler{Tracker: gateway, Rules: vault.New(dir), Mailbox: gateway, Host: host}
			}
			worktrees := rig.New()
			checks := rig.NewChecks(rig.WithNice(nice), rig.WithJobs(jobs), rig.WithTestRuns(testRuns), rig.WithTimingTests(vault.New(dir).TimingTests(cmd.Context())))
			suite := application.Suite{
				Trees:        worktrees,
				Heads:        worktrees,
				Runner:       checks,
				Records:      files,
				Files:        files,
				Filer:        filer,
				Load:         suiteLoad,
				Clock:        &doctor.RealClock{},
				GateLock:     hostGateLock(),
				Parts:        partTable(gateParts(configuredParts)),
				LoadBound:    calmBound,
				Host:         host,
				Rigs:         rigs,
				Tests:        tests,
				ChangedSpecs: changedSpecs,
				Out:          cmd.OutOrStdout(),
			}
			kind := application.NightlySuiteKind
			if cmd.Flags().Changed("shadow") {
				kind = shadowStateKind
			}
			suite.HandOn = askedHandOn(kind)
			if cmd.Flags().Changed("shadow") {
				read, gateway := vault.New(dir), mwGateway(dir, host)
				batch, err := shadow.theBatch(cmd.Context(), read, args[0])
				if err != nil {
					return err
				}
				shadowParts, err := config.ShadowParts()
				if err != nil {
					return err
				}
				_, err = application.ShadowSuite{Suite: suite, Parts: partTable(gateParts(shadowParts)), Records: read, Tracker: gateway, Rules: read, Mailbox: gateway}.Run(cmd.Context(), args[0], batch)
				return err
			}
			report, err := suite.Run(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if report.Fails() {
				return fmt.Errorf("the suite of %s failed on its main (see %s)", args[0], report.ResultPath)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&file, "file", false, "file a held bug per failing file under the rig's suite_epic (or comment on its open one) and mail the mayor")
	cmd.Flags().DurationVar(&calmBound, "calm-bound", application.SuiteCalmBound, "the longest to wait for a busy host to calm before the suite runs anyway")
	cmd.Flags().IntVar(&shadow.batch, "shadow", 0, "run the whole tests on the commit this landed batch landed at, and keep the comparison with its short gate")
	cmd.Flags().StringVar(&shadow.line, "shadow-line", "", "with --shadow, the batch's line of metrics/factory.jsonl, for a vault that has not got it yet")
	cmd.Flags().BoolVar(&shadow.clear, "shadow-clear", false, "put the rig back on its short gate after two real misses, its next short landings checked afresh")
	cmd.Flags().StringVar(&handOn, "hand-on", "", "ask (ask) or drop (drop) the ask that this host's suite of the rig, waiting for calm or the gate lock, hand itself on; runs nothing")
	cmd.Flags().StringVar(&shadowHandOn, "shadow-hand-on", "", "--hand-on for this host's shadow run of the rig")
	cmd.MarkFlagsMutuallyExclusive("file", "shadow", "shadow-clear", "hand-on", "shadow-hand-on")
	return cmd
}
