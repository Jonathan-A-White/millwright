package features

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Jonathan-A-White/millwright/features/steps"

	"github.com/cucumber/godog"
	"github.com/cucumber/godog/colors"
)

// TestMain clears bd's Dolt server settings before any scenario runs. A session
// on a host whose bd runs in server mode carries them (beads.env), and the real
// `bd init` some scenarios run would then make its throwaway database on the
// host's shared server instead of in the scenario's temp directory.
//
// It also puts the real bd first on PATH (realBdFirst), for the scenarios that
// run one and for every feature's child process, which inherits it.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "BEADS_DOLT_") {
			os.Unsetenv(name)
		}
	}
	dir, err := realBdFirst(os.Getenv("MW_BD_REAL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "putting the real bd first on PATH:", err)
		os.Exit(1)
	}
	code := m.Run()
	if dir != "" {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

// realBdFirst puts the bd that real names first on PATH, through a link in a
// new directory it returns, and does nothing when real is "". A Builder's
// session names the real bd in MW_BD_REAL because the bd first on its PATH is a
// script that runs mw bd, and through mw bd a scenario's bd waits its turn on
// the host's one bd turn behind the factory's own bd calls: under load that
// wait outran the 1m30s a mail send is given (mw-gq6.1023). The scenarios test
// bd, not mw bd.
func realBdFirst(real string) (string, error) {
	if real == "" {
		return "", nil
	}
	path, err := exec.LookPath(real)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "mw-features-bd-")
	if err != nil {
		return "", err
	}
	if err := os.Symlink(path, filepath.Join(dir, "bd")); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// MW_FEATURE narrows a run to one feature file, or one scenario within it,
// without touching `make test` (which leaves it unset and so still runs
// every feature). The value is a path relative to this directory, exactly
// as godog's own CLI accepts it: "sweep.feature" for one feature, or
// "sweep.feature:17" for the one scenario starting at that line. godog
// resolves the path itself and fails the suite (non-zero, caught below) if
// it does not exist, so an unknown feature name cannot pass with zero
// scenarios.
//
// Without MW_FEATURE, each feature file runs in a child process of this test
// binary, side by side: the steps set HOME and other variables of their own
// process, so scenarios cannot share one, but features can each have theirs. A
// child that fails has its whole output reported under its feature's name.
func TestFeatures(t *testing.T) {
	if f := os.Getenv("MW_FEATURE"); f != "" {
		runFeatures(t, []string{f})
		return
	}

	var files []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".feature") {
			files = append(files, path)
		}
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("listing the feature files: %v (%d found)", err, len(files))
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("finding this test binary: %v", err)
	}
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			child := exec.Command(self, "-test.run=^TestFeatures$", "-test.count=1")
			child.Env = append(os.Environ(), "MW_FEATURE="+file)
			if out, err := child.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", file, err, out)
			}
		})
	}
}

// runFeatures runs the scenarios of the given godog paths in this process.
func runFeatures(t *testing.T, paths []string) {
	opts := godog.Options{
		Format:   "pretty",
		Output:   colors.Colored(os.Stdout),
		Paths:    paths,
		Strict:   true,
		TestingT: t,
	}

	var started atomic.Int64
	suite := godog.TestSuite{
		ScenarioInitializer: func(ctx *godog.ScenarioContext) {
			ctx.Before(func(c context.Context, _ *godog.Scenario) (context.Context, error) {
				started.Add(1)
				return c, nil
			})
			initializeScenarios(ctx)
		},
		Options: &opts,
	}

	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run feature tests")
	}
	if started.Load() == 0 {
		t.Fatalf("MW_FEATURE=%s ran no scenario: it names no feature file, or a line that starts no scenario", strings.Join(paths, " "))
	}
}

// initializeScenarios registers the step definitions of every feature.
func initializeScenarios(ctx *godog.ScenarioContext) {
	steps.InitializeBackendSwapScenario(ctx)
	steps.InitializeAskScenario(ctx)
	steps.InitializeGdriveSelftestScenario(ctx)
	steps.InitializeBrowserScenario(ctx)
	steps.InitializePathSetScenario(ctx)
	steps.InitializeBdRetryScenario(ctx)
	steps.InitializeBriefScenario(ctx)
	steps.InitializeBuilderJobsScenario(ctx)
	steps.InitializeChainStampScenario(ctx)
	steps.InitializeCloudScenario(ctx)
	steps.InitializeCloudCapScenario(ctx)
	steps.InitializeConfigExportBoostScenario(ctx)
	steps.InitializeConfigSetScenario(ctx)
	steps.InitializeCardScenario(ctx)
	steps.InitializeDispatchScenario(ctx)
	steps.InitializeDispatchWindowsScenario(ctx)
	steps.InitializeDoctorScenario(ctx)
	steps.InitializeErrorsScenario(ctx)
	steps.InitializeEventClockRestartScenario(ctx)
	steps.InitializeEventFollowScenario(ctx)
	steps.InitializeEventGristSpringScenario(ctx)
	steps.InitializeFileCallersScenario(ctx)
	steps.InitializeFilePlanScenario(ctx)
	steps.InitializeFilesExpectedScenario(ctx)
	steps.InitializeStuckHoldScenario(ctx)
	steps.InitializeDigestQuestionsScenario(ctx)
	steps.InitializeGiveWayScenario(ctx)
	steps.InitializeGiveWayHomeScenario(ctx)
	steps.InitializeGristEvalScenario(ctx)
	steps.InitializeGristCreditsCommandScenario(ctx)
	steps.InitializeGristKeyScenario(ctx)
	steps.InitializeGristScenario(ctx)
	steps.InitializeGristSendScenario(ctx)
	steps.InitializeGristSmokeScenario(ctx)
	steps.InitializeGristLevelScenario(ctx)
	steps.InitializeScorerScenario(ctx)
	steps.InitializeHandsScenario(ctx)
	steps.InitializeIdeasOnlyScenario(ctx)
	steps.InitializePromptScenario(ctx)
	steps.InitializeProveScenario(ctx)
	steps.InitializeStampScenario(ctx)
	steps.InitializeHomeScenario(ctx)
	steps.InitializeInitScenario(ctx)
	steps.InitializeMemberScenario(ctx)
	steps.InitializeMailBeadsScenario(ctx)
	steps.InitializeMailScenario(ctx)
	steps.InitializeMemoryScenario(ctx)
	steps.InitializeMergeSlotScenario(ctx)
	steps.InitializeNextScenario(ctx)
	steps.InitializePathScenario(ctx)
	steps.InitializePauseScenario(ctx)
	steps.InitializeAfterLandingScenario(ctx)
	steps.InitializeBatchLandHeldScenario(ctx)
	steps.InitializeBatchLandHostsScenario(ctx)
	steps.InitializePeekScenario(ctx)
	steps.InitializePosternBeadScenario(ctx)
	steps.InitializePosternInboxScenario(ctx)
	steps.InitializePosternKeyScenario(ctx)
	steps.InitializePosternRequestSignatureScenario(ctx)
	steps.InitializePosternSendScenario(ctx)
	steps.InitializePosternServeScenario(ctx)
	steps.InitializePosternSnapshotScenario(ctx)
	steps.InitializePosternViewScenario(ctx)
	steps.InitializeReadyStoriesScenario(ctx)
	steps.InitializeReleaseScenario(ctx)
	steps.InitializeCauseScenario(ctx)
	steps.InitializeNoteScenario(ctx)
	steps.InitializeTocScenario(ctx)
	steps.InitializeReportScenario(ctx)
	steps.InitializeInvestScenario(ctx)
	steps.InitializeReportSendScenario(ctx)
	steps.InitializeRetryScenario(ctx)
	steps.InitializeSeatBootScenario(ctx)
	steps.InitializeSelfUpdateScenario(ctx)
	steps.InitializeSeatContextScenario(ctx)
	steps.InitializeSeatReapScenario(ctx)
	steps.InitializeSeatTakeScenario(ctx)
	steps.InitializeSessionEnvScenario(ctx)
	steps.InitializeSeatUpScenario(ctx)
	steps.InitializeContributeBackScenario(ctx)
	steps.InitializeEpicLevelScenario(ctx)
	steps.InitializeSecretsScenario(ctx)
	steps.InitializeStatusScenario(ctx)
	steps.InitializeSuiteScenario(ctx)
	steps.InitializeSuiteNightlyScenario(ctx)
	steps.InitializeSweepScenario(ctx)
	steps.InitializeTalkModelScenario(ctx)
	steps.InitializeTalkSayScenario(ctx)
	steps.InitializeTalkWaitScenario(ctx)
	steps.InitializeTidyScenario(ctx)
	steps.InitializeTimingNightlyScenario(ctx)
	steps.InitializeUnitFailedScenario(ctx)
	steps.InitializeTodoDueScenario(ctx)
	steps.InitializeTodoRankScenario(ctx)
	steps.InitializeTodoNightlyScenario(ctx)
	steps.InitializeNeedsSweepScenario(ctx)
	steps.InitializeVerifyMatchScenario(ctx)
	steps.InitializeVerifyConfirmScenario(ctx)
	steps.InitializeVerifyRealtimeScenario(ctx)
	steps.InitializeTodoSizeScenario(ctx)
	steps.InitializeWatchScenario(ctx)
	steps.InitializeSyncScenario(ctx)
	steps.InitializeVPSNginxScenario(ctx)
	// Last: its After hook removes the directories the others made, so it runs
	// after theirs.
	steps.InitializeTempDirScenario(ctx)
}
