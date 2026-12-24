package config_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/configfile"
)

// writeConfig puts a config file under a fresh home directory and makes it the
// home directory of this test.
func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "mw")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("making the config directory: %v", err)
	}
	if contents != "" {
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(contents), 0o644); err != nil {
			t.Fatalf("writing the config file: %v", err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("MW_VAULT", "")
	t.Setenv("MW_HOST", "")
	t.Setenv("MW_CAP", "")
	t.Setenv("MW_STALE_HOURS", "")
	t.Setenv("MW_HOST_SILENT_HOURS", "")
	t.Setenv("MW_HANDOFF_AT", "")
	t.Setenv("MW_RIG_MEMORY_BYTES", "")
	t.Setenv("MW_MILLHAND_ROUTINE_MODEL", "")
	t.Setenv("MW_MILLHAND_REVIEW_MODEL", "")
	t.Setenv("MW_DISPATCH_SYNC_TRIES", "")
	t.Setenv("MW_DISPATCH_SYNC_WAIT", "")
	t.Setenv("MW_MAX_ATTEMPTS", "")
	t.Setenv("MW_NUDGE_AFTER_MINUTES", "")
	t.Setenv("MW_NUDGE_SYNC_STALE_MINUTES", "")
	t.Setenv("MW_POSTERN_BACKEND", "")
	t.Setenv("MW_POSTERN_FLOAT_SATS", "")
	t.Setenv("MW_POSTERN_GOVERNOR_KEY", "")
	t.Setenv("MW_POSTERN_KEY_FILE", "")
	t.Setenv("MW_POSTERN_SNAPSHOT_PATH", "")
	t.Setenv("MW_POSTERN_VIEW_PATH", "")
	t.Setenv("MW_BEADS_SYNC", "")
	t.Setenv("MW_BEADS_BACKUP_MINUTES", "")
	t.Setenv("BEADS_DOLT_SERVER_HOST", "")
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	t.Setenv("MW_POSTERN_CHANNEL", "")
	t.Setenv("MW_POSTERN_TRANSCRIBE_CMD", "")
	t.Setenv("MW_HANDS_ROOT_HELPER", "")
	t.Setenv("MW_GRIST_KEY_FILE", "")
	t.Setenv("MW_GRIST_STATE_DIR", "")
	return home
}

// The VPS's own config file, as the README gives it, so that what the factory
// is told to write is what the factory can read.
const vpsConfig = `vault = "/root/millwright-vault"
host = "vps"
cap = 1

[rigs]
millwright = "/root/millwright"
`

func TestTheVPSConfigFileReadsBack(t *testing.T) {
	writeConfig(t, vpsConfig)

	dir, err := config.Vault()
	if err != nil || dir != "/root/millwright-vault" {
		t.Fatalf("expected the vault, got %q: %v", dir, err)
	}
	host, err := config.Host()
	if err != nil || host != "vps" {
		t.Fatalf("expected the host, got %q: %v", host, err)
	}
	atOnce, err := config.Cap()
	if err != nil || atOnce != 1 {
		t.Fatalf("expected a cap of 1, got %d: %v", atOnce, err)
	}
	rigs, err := config.Rigs()
	if err != nil {
		t.Fatalf("reading the rigs: %v", err)
	}
	if len(rigs) != 1 || rigs["millwright"] != "/root/millwright" {
		t.Fatalf("expected the millwright rig's checkout, got %+v", rigs)
	}
}

func TestCapIsOneUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	atOnce, err := config.Cap()
	if err != nil {
		t.Fatalf("reading the cap: %v", err)
	}
	if atOnce != config.DefaultCap {
		t.Fatalf("expected the default cap %d, got %d", config.DefaultCap, atOnce)
	}

	t.Setenv("MW_CAP", "3")
	if atOnce, err = config.Cap(); err != nil || atOnce != 3 {
		t.Fatalf("expected MW_CAP to win with 3, got %d: %v", atOnce, err)
	}
}

// A cap of 0 is a host drained for a restart: it starts nothing and goes on
// syncing and closing out (mw-gq6.1044).
func TestCapOfZeroIsAHostDrainedNotAnError(t *testing.T) {
	writeConfig(t, "cap = 0\n")
	if atOnce, err := config.Cap(); err != nil || atOnce != 0 {
		t.Fatalf("expected a cap of 0 to be read as 0, got %d: %v", atOnce, err)
	}
	writeConfig(t, "cap = 3\n")
	t.Setenv("MW_CAP", "0")
	if atOnce, err := config.Cap(); err != nil || atOnce != 0 {
		t.Fatalf("expected MW_CAP=0 to win with 0, got %d: %v", atOnce, err)
	}
}

func TestCapRefusesANegativeNumberOrOneThatIsNotANumber(t *testing.T) {
	writeConfig(t, "cap = -1\n")
	if _, err := config.Cap(); err == nil {
		t.Fatal("expected a cap of -1 to be refused")
	}

	writeConfig(t, "cap = \"lots\"\n")
	if _, err := config.Cap(); err == nil {
		t.Fatal("expected a cap that is not a number to be refused")
	}
}

func TestTickRecheckSecondsIsThirtyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	seconds, err := config.TickRecheckSeconds()
	if err != nil || seconds != config.DefaultTickRecheckSeconds {
		t.Fatalf("expected the default of %d seconds, got %d: %v", config.DefaultTickRecheckSeconds, seconds, err)
	}

	writeConfig(t, "tick_recheck_seconds = 10\n")
	if seconds, err = config.TickRecheckSeconds(); err != nil || seconds != 10 {
		t.Fatalf("expected the config file's tick_recheck_seconds to read back as 10, got %d: %v", seconds, err)
	}

	t.Setenv("MW_TICK_RECHECK_SECONDS", "0")
	if seconds, err = config.TickRecheckSeconds(); err != nil || seconds != 0 {
		t.Fatalf("expected MW_TICK_RECHECK_SECONDS to win with 0, got %d: %v", seconds, err)
	}

	t.Setenv("MW_TICK_RECHECK_SECONDS", "-1")
	if _, err = config.TickRecheckSeconds(); err == nil {
		t.Fatal("expected a negative wait to be refused")
	}
	t.Setenv("MW_TICK_RECHECK_SECONDS", "soon")
	if _, err = config.TickRecheckSeconds(); err == nil {
		t.Fatal("expected a wait that is not a number to be refused")
	}
}

func TestHandoffAtIs180000UntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	tokens, err := config.HandoffAt()
	if err != nil {
		t.Fatalf("reading the handoff limit: %v", err)
	}
	if config.DefaultHandoffAt != 180000 || tokens != config.DefaultHandoffAt {
		t.Fatalf("expected the default of 180000 tokens, got %d", tokens)
	}

	writeConfig(t, "handoff_at = 120000\n")
	if tokens, err = config.HandoffAt(); err != nil || tokens != 120000 {
		t.Fatalf("expected the config file's handoff_at to read back as 120000, got %d: %v", tokens, err)
	}

	t.Setenv("MW_HANDOFF_AT", "90000")
	if tokens, err = config.HandoffAt(); err != nil || tokens != 90000 {
		t.Fatalf("expected MW_HANDOFF_AT to win with 90000, got %d: %v", tokens, err)
	}
}

func TestHandoffAtRefusesWhatWouldHandEveryoneOffOrIsNotANumber(t *testing.T) {
	writeConfig(t, "handoff_at = 0\n")
	if _, err := config.HandoffAt(); err == nil {
		t.Fatal("expected a handoff limit of 0 to be refused")
	}

	writeConfig(t, "handoff_at = \"soon\"\n")
	if _, err := config.HandoffAt(); err == nil {
		t.Fatal("expected a handoff limit that is not a number to be refused")
	}
}

func TestHostSilentHoursIsTwoUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	hours, err := config.HostSilentHours()
	if err != nil {
		t.Fatalf("reading how long a host may be silent: %v", err)
	}
	if hours != config.DefaultHostSilentHours {
		t.Fatalf("expected the default of %d hours, got %d", config.DefaultHostSilentHours, hours)
	}

	t.Setenv(config.HostSilenceEnv, "6")
	if hours, err = config.HostSilentHours(); err != nil || hours != 6 {
		t.Fatalf("expected %s to win with 6, got %d: %v", config.HostSilenceEnv, hours, err)
	}

	writeConfig(t, "host_silent_hours = 4\n")
	if hours, err = config.HostSilentHours(); err != nil || hours != 4 {
		t.Fatalf("expected the config file's host_silent_hours to read back as 4, got %d: %v", hours, err)
	}
}

func TestHostSilentHoursRefusesWhatWouldCallEveryHostAsleepOrIsNotANumber(t *testing.T) {
	writeConfig(t, "host_silent_hours = 0\n")
	if _, err := config.HostSilentHours(); err == nil {
		t.Fatal("expected a host silence threshold of 0 to be refused")
	}

	writeConfig(t, "host_silent_hours = \"a while\"\n")
	if _, err := config.HostSilentHours(); err == nil {
		t.Fatal("expected a host silence threshold that is not a number to be refused")
	}
}

func TestNudgeAfterMinutesIsSixtyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	minutes, err := config.NudgeAfterMinutes()
	if err != nil {
		t.Fatalf("reading how long a story may run before the quiet alarm names it: %v", err)
	}
	if minutes != config.DefaultNudgeAfterMinutes {
		t.Fatalf("expected the default of %d minutes, got %d", config.DefaultNudgeAfterMinutes, minutes)
	}

	t.Setenv(config.NudgeAfterMinutesEnv, "90")
	if minutes, err = config.NudgeAfterMinutes(); err != nil || minutes != 90 {
		t.Fatalf("expected %s to win with 90, got %d: %v", config.NudgeAfterMinutesEnv, minutes, err)
	}

	writeConfig(t, "nudge_after_minutes = 45\n")
	if minutes, err = config.NudgeAfterMinutes(); err != nil || minutes != 45 {
		t.Fatalf("expected the config file's nudge_after_minutes to read back as 45, got %d: %v", minutes, err)
	}
}

func TestNudgeAfterMinutesRefusesWhatWouldNameEveryStoryAtOnceOrIsNotANumber(t *testing.T) {
	writeConfig(t, "nudge_after_minutes = 0\n")
	if _, err := config.NudgeAfterMinutes(); err == nil {
		t.Fatal("expected a story limit of 0 minutes to be refused")
	}

	writeConfig(t, "nudge_after_minutes = \"a while\"\n")
	if _, err := config.NudgeAfterMinutes(); err == nil {
		t.Fatal("expected a story limit that is not a number to be refused")
	}
}

func TestNudgeSyncStaleMinutesIsTwentyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	minutes, err := config.NudgeSyncStaleMinutes()
	if err != nil {
		t.Fatalf("reading how stale another host's sync may be before the quiet alarm names it: %v", err)
	}
	if minutes != config.DefaultNudgeSyncStaleMinutes {
		t.Fatalf("expected the default of %d minutes, got %d", config.DefaultNudgeSyncStaleMinutes, minutes)
	}

	t.Setenv(config.NudgeSyncStaleMinutesEnv, "10")
	if minutes, err = config.NudgeSyncStaleMinutes(); err != nil || minutes != 10 {
		t.Fatalf("expected %s to win with 10, got %d: %v", config.NudgeSyncStaleMinutesEnv, minutes, err)
	}

	writeConfig(t, "nudge_sync_stale_minutes = 30\n")
	if minutes, err = config.NudgeSyncStaleMinutes(); err != nil || minutes != 30 {
		t.Fatalf("expected the config file's nudge_sync_stale_minutes to read back as 30, got %d: %v", minutes, err)
	}
}

func TestNudgeSyncStaleMinutesRefusesWhatWouldNameEveryHostAtOnceOrIsNotANumber(t *testing.T) {
	writeConfig(t, "nudge_sync_stale_minutes = 0\n")
	if _, err := config.NudgeSyncStaleMinutes(); err == nil {
		t.Fatal("expected a sync staleness limit of 0 minutes to be refused")
	}

	writeConfig(t, "nudge_sync_stale_minutes = \"a while\"\n")
	if _, err := config.NudgeSyncStaleMinutes(); err == nil {
		t.Fatal("expected a sync staleness limit that is not a number to be refused")
	}
}

func TestRigsAreEmptyWhenNoneAreCheckedOutAndMustBeFullPaths(t *testing.T) {
	writeConfig(t, "host = \"vps\"\n")
	rigs, err := config.Rigs()
	if err != nil {
		t.Fatalf("reading the rigs of a machine with none: %v", err)
	}
	if len(rigs) != 0 {
		t.Fatalf("expected no rigs, got %+v", rigs)
	}

	writeConfig(t, "[rigs]\nmillwright = \"../millwright\"\n")
	if _, err := config.Rigs(); err == nil {
		t.Fatal("expected a rig named by a relative path to be refused")
	}
}

func TestRigsReadOnlyTheirOwnTable(t *testing.T) {
	writeConfig(t, "[rigs]\nmillwright = \"/root/millwright\"  # the factory itself\n\n[elsewhere]\nfellowship = \"/root/fellowship\"\n")

	rigs, err := config.Rigs()
	if err != nil {
		t.Fatalf("reading the rigs: %v", err)
	}
	if len(rigs) != 1 || rigs["millwright"] != "/root/millwright" {
		t.Fatalf("expected only the rigs table to be read, got %+v", rigs)
	}
	if names := config.RigNames(rigs); len(names) != 1 || names[0] != "millwright" {
		t.Fatalf("expected the rig names, got %q", names)
	}
}

func TestVaultPrefersTheEnvironment(t *testing.T) {
	writeConfig(t, "vault = \"/from/the/file\"\n")
	t.Setenv("MW_VAULT", "/from/the/environment")

	got, err := config.Vault()
	if err != nil {
		t.Fatalf("finding the vault: %v", err)
	}
	if got != "/from/the/environment" {
		t.Fatalf("expected MW_VAULT to win, got %q", got)
	}
}

func TestVaultFallsBackToTheConfigFile(t *testing.T) {
	writeConfig(t, "# where the beads live\nvault = \"/root/millwright-vault\"  # the one database\n")

	got, err := config.Vault()
	if err != nil {
		t.Fatalf("finding the vault: %v", err)
	}
	if got != "/root/millwright-vault" {
		t.Fatalf("expected the vault from the config file, got %q", got)
	}
}

func TestVaultReadsSingleQuotesAndBareValues(t *testing.T) {
	for _, line := range []string{"vault = '/root/millwright-vault'", "vault=/root/millwright-vault"} {
		writeConfig(t, line+"\n")
		got, err := config.Vault()
		if err != nil {
			t.Fatalf("finding the vault from %q: %v", line, err)
		}
		if got != "/root/millwright-vault" {
			t.Fatalf("expected the vault from %q, got %q", line, got)
		}
	}
}

func TestVaultIgnoresKeysInsideATable(t *testing.T) {
	writeConfig(t, "[laptop]\nvault = \"/elsewhere\"\n")

	if _, err := config.Vault(); err == nil {
		t.Fatal("expected a vault set inside a table to be ignored")
	}
}

func TestHostIsWhichOfTheFactorysHostsThisMachineIs(t *testing.T) {
	writeConfig(t, "vault = \"/root/millwright-vault\"\nhost = \"vps\"\n")

	got, err := config.Host()
	if err != nil {
		t.Fatalf("finding the host: %v", err)
	}
	if got != "vps" {
		t.Fatalf("expected the host from the config file, got %q", got)
	}

	t.Setenv("MW_HOST", "laptop")
	got, err = config.Host()
	if err != nil {
		t.Fatalf("finding the host: %v", err)
	}
	if got != "laptop" {
		t.Fatalf("expected MW_HOST to win, got %q", got)
	}
}

func TestHostSaysHowToSetItWhenItIsNotSet(t *testing.T) {
	writeConfig(t, "vault = \"/root/millwright-vault\"\n")

	_, err := config.Host()
	if err == nil {
		t.Fatal("expected an error when the host is set nowhere")
	}
	for _, want := range []string{"MW_HOST", "config.toml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to mention %q, got %q", want, err.Error())
		}
	}
}

func TestVaultSaysHowToSetItWhenItIsNotSet(t *testing.T) {
	writeConfig(t, "")

	_, err := config.Vault()
	if err == nil {
		t.Fatal("expected an error when the vault is set nowhere")
	}
	for _, want := range []string{"MW_VAULT", "config.toml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to mention %q, got %q", want, err.Error())
		}
	}
}

func TestTestsSayHowEachRigIsChecked(t *testing.T) {
	writeConfig(t, `host = "vps"

[rigs]
millwright = "/root/millwright"

[tests]
millwright = "make test"
fellowship = "go test -tags integration ./..."
`)

	tests, err := config.Tests()
	if err != nil {
		t.Fatalf("reading how the rigs are tested: %v", err)
	}
	if len(tests) != 2 {
		t.Fatalf("expected both rigs, got %+v", tests)
	}
	if tests["millwright"] != "make test" || tests["fellowship"] != "go test -tags integration ./..." {
		t.Errorf("expected each rig's own command line, got %+v", tests)
	}
}

func TestAHostThatSaysNothingAboutTestsIsNotAnError(t *testing.T) {
	writeConfig(t, vpsConfig)

	tests, err := config.Tests()
	if err != nil {
		t.Fatalf("reading how the rigs are tested: %v", err)
	}
	if len(tests) != 0 {
		t.Errorf("expected no rig to say how it is tested, got %+v", tests)
	}
}

func TestAfterLandingSaysWhatEachRigRunsOnceALandingMovedIt(t *testing.T) {
	writeConfig(t, `host = "laptop"

[tests]
millwright = "make test"

[after_landing]
millwright = "make build"
`)

	after, err := config.AfterLanding()
	if err != nil {
		t.Fatalf("reading what runs after a landing: %v", err)
	}
	if len(after) != 1 || after["millwright"] != "make build" {
		t.Errorf("expected only the rig's own command line, not the tests', got %+v", after)
	}
}

func TestChangedSpecsSaysWhatEachRigRunsOnTheSpecsAStoryChanged(t *testing.T) {
	writeConfig(t, `host = "laptop"

[tests]
lampas = "npm test"

[changed_specs]
lampas = "npx playwright test {specs}"
`)

	specs, err := config.ChangedSpecs()
	if err != nil {
		t.Fatalf("reading the changed-specs commands: %v", err)
	}
	if len(specs) != 1 || specs["lampas"] != "npx playwright test {specs}" {
		t.Errorf("expected only the rig's changed-specs command, got %+v", specs)
	}
}

func TestRelatedTestsSaysWhatEachRigsGateRunsOnTheFilesAStoryChanged(t *testing.T) {
	writeConfig(t, `host = "laptop"

[tests]
lampas = "npm test"

[related_tests]
lampas = "npx vitest related --run {files}"
`)

	related, err := config.RelatedTests()
	if err != nil {
		t.Fatalf("reading the related-tests lines: %v", err)
	}
	if len(related) != 1 || related["lampas"] != "npx vitest related --run {files}" {
		t.Errorf("expected only the rig's related-tests line, got %+v", related)
	}
}

func TestRelatedTestsIsEmptyOnAHostWithNoSuchTable(t *testing.T) {
	writeConfig(t, `host = "laptop"

[tests]
lampas = "npm test"
`)

	related, err := config.RelatedTests()
	if err != nil {
		t.Fatalf("reading the related-tests lines: %v", err)
	}
	if len(related) != 0 {
		t.Errorf("expected no related-tests line, got %+v", related)
	}
}

func TestAfterLandingLimitSaysHowLongEachRigsCommandMayRun(t *testing.T) {
	writeConfig(t, `host = "laptop"

[after_landing]
postern = "deploy"

[after_landing_limit]
postern = "20m"
millwright = "90s"
`)

	limits, err := config.AfterLandingLimits()
	if err != nil {
		t.Fatalf("reading the after-landing limits: %v", err)
	}
	if len(limits) != 2 || limits["postern"] != 20*time.Minute || limits["millwright"] != 90*time.Second {
		t.Errorf("expected each rig's own limit, got %+v", limits)
	}
}

func TestAHostThatNamesNoAfterLandingLimitLeavesTheDefault(t *testing.T) {
	writeConfig(t, vpsConfig)

	limits, err := config.AfterLandingLimits()
	if err != nil {
		t.Fatalf("reading the after-landing limits: %v", err)
	}
	if len(limits) != 0 {
		t.Errorf("expected no limit, got %+v", limits)
	}
}

func TestAnAfterLandingLimitThatIsNotADurationIsRefusedByName(t *testing.T) {
	writeConfig(t, "[after_landing_limit]\npostern = \"soon\"\n")

	_, err := config.AfterLandingLimits()
	if err == nil || !strings.Contains(err.Error(), "postern") {
		t.Errorf("expected an error naming the rig whose limit is not a duration, got %v", err)
	}
}

func TestAHostWithNoMillwrightCheckoutAndNoAfterLandingTableRunsNothing(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"cloud1\"\n\n[rigs]\nlampas = \"/root/lampas\"\n")

	after, err := config.AfterLanding()
	if err != nil {
		t.Fatalf("reading what runs after a landing: %v", err)
	}
	if len(after) != 0 {
		t.Errorf("expected no rig to have a command, got %+v", after)
	}
}

// A Boost's mw is as old as its last build unless a landing or a tick rebuilds
// it, and its config copies no [after_landing] table (mw-gq6.521): a host with
// the millwright checkout rebuilds it unless it says otherwise.
func TestAHostWithTheMillwrightCheckoutAndNoEntryRebuildsItWithMakeBuild(t *testing.T) {
	for name, contents := range map[string]string{
		"no table":          vpsConfig,
		"a table of others": vpsConfig + "\n[after_landing]\npostern = \"deploy\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, contents)

			after, err := config.AfterLanding()
			if err != nil {
				t.Fatalf("reading what runs after a landing: %v", err)
			}
			if after["millwright"] != "make build" {
				t.Errorf("expected make build for millwright, got %+v", after)
			}
		})
	}
}

func TestAnEntryForMillwrightIsKeptAndAnEmptyOneRunsNothing(t *testing.T) {
	writeConfig(t, vpsConfig+"\n[after_landing]\nmillwright = \"make build && make install\"\n")
	after, err := config.AfterLanding()
	if err != nil || after["millwright"] != "make build && make install" {
		t.Errorf("expected the host's own command, got %+v, %v", after, err)
	}

	writeConfig(t, vpsConfig+"\n[after_landing]\nmillwright = \"\"\n")
	after, err = config.AfterLanding()
	if err != nil {
		t.Fatalf("reading what runs after a landing: %v", err)
	}
	if after["millwright"] != "" {
		t.Errorf("expected an explicit empty entry to run nothing, got %+v", after)
	}
}

func TestRigMemoryBytesIsEightThousandUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	bytes, err := config.RigMemoryBytes()
	if err != nil {
		t.Fatalf("reading how large a rig's memory may be: %v", err)
	}
	if config.DefaultRigMemoryBytes != 8000 || bytes != config.DefaultRigMemoryBytes {
		t.Fatalf("expected the default of 8000 bytes, got %d", bytes)
	}

	t.Setenv(config.RigMemoryEnv, "500")
	if bytes, err = config.RigMemoryBytes(); err != nil || bytes != 500 {
		t.Fatalf("expected %s to win with 500, got %d: %v", config.RigMemoryEnv, bytes, err)
	}

	t.Setenv(config.RigMemoryEnv, "")
	writeConfig(t, "rig_memory_bytes = 6000\n")
	if bytes, err = config.RigMemoryBytes(); err != nil || bytes != 6000 {
		t.Fatalf("expected the config file's rig_memory_bytes to read back as 6000, got %d: %v", bytes, err)
	}
}

func TestRigMemoryBytesRefusesWhatWouldCallEveryRigOverBudgetOrIsNotANumber(t *testing.T) {
	writeConfig(t, "rig_memory_bytes = 0\n")
	if _, err := config.RigMemoryBytes(); err == nil {
		t.Fatal("expected a rig memory budget of 0 to be refused")
	}

	writeConfig(t, "rig_memory_bytes = \"plenty\"\n")
	if _, err := config.RigMemoryBytes(); err == nil {
		t.Fatal("expected a rig memory budget that is not a number to be refused")
	}
}

func TestBeadsBudgetBytesIsOneAndAHalfGigabytesUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	bytes, err := config.BeadsBudgetBytes()
	if err != nil {
		t.Fatalf("reading how large the beads database may be: %v", err)
	}
	if config.DefaultBeadsBudgetBytes != 1_500_000_000 || bytes != config.DefaultBeadsBudgetBytes {
		t.Fatalf("expected the default of 1.5 GB, got %d", bytes)
	}

	t.Setenv(config.BeadsBudgetEnv, "500")
	if bytes, err = config.BeadsBudgetBytes(); err != nil || bytes != 500 {
		t.Fatalf("expected %s to win with 500, got %d: %v", config.BeadsBudgetEnv, bytes, err)
	}

	t.Setenv(config.BeadsBudgetEnv, "")
	writeConfig(t, "beads_budget_bytes = 3000000000\n")
	if bytes, err = config.BeadsBudgetBytes(); err != nil || bytes != 3_000_000_000 {
		t.Fatalf("expected the config file's beads_budget_bytes to read back as 3000000000, got %d: %v", bytes, err)
	}
}

func TestBeadsBudgetBytesRefusesZeroOrANonNumberNamingTheKey(t *testing.T) {
	for _, text := range []string{"0", "\"plenty\"", "-5", "1.5"} {
		writeConfig(t, "beads_budget_bytes = "+text+"\n")
		_, err := config.BeadsBudgetBytes()
		if err == nil {
			t.Fatalf("expected a beads budget of %s to be refused", text)
		}
		if !strings.Contains(err.Error(), "beads_budget_bytes") {
			t.Fatalf("expected the error for %s to name beads_budget_bytes, got: %v", text, err)
		}
	}

	writeConfig(t, "")
	t.Setenv(config.BeadsBudgetEnv, "lots")
	if _, err := config.BeadsBudgetBytes(); err == nil || !strings.Contains(err.Error(), "beads_budget_bytes") {
		t.Fatalf("expected a bad %s to be refused naming beads_budget_bytes, got: %v", config.BeadsBudgetEnv, err)
	}
}

func TestMaxAttemptsIsThreeUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\n")

	tries, err := config.MaxAttempts()
	if err != nil {
		t.Fatalf("reading how many times a story is tried: %v", err)
	}
	if config.DefaultMaxAttempts != 3 || tries != config.DefaultMaxAttempts {
		t.Fatalf("expected the default of 3 attempts, got %d", tries)
	}

	writeConfig(t, "max_attempts = 5\n")
	if tries, err = config.MaxAttempts(); err != nil || tries != 5 {
		t.Fatalf("expected the config file's max_attempts to read back as 5, got %d: %v", tries, err)
	}

	t.Setenv(config.MaxAttemptsEnv, "2")
	if tries, err = config.MaxAttempts(); err != nil || tries != 2 {
		t.Fatalf("expected %s to win with 2, got %d: %v", config.MaxAttemptsEnv, tries, err)
	}
}

func TestMaxAttemptsRefusesWhatWouldTryNothingOrIsNotANumber(t *testing.T) {
	writeConfig(t, "max_attempts = 0\n")
	if _, err := config.MaxAttempts(); err == nil {
		t.Fatal("expected a max_attempts of 0 to be refused")
	}

	writeConfig(t, "max_attempts = \"many\"\n")
	if _, err := config.MaxAttempts(); err == nil {
		t.Fatal("expected a max_attempts that is not a number to be refused")
	}
}

func TestTheMillhandsModelsAreSonnetForRoutineAndOpusForReviewUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	routine, err := config.MillhandRoutineModel()
	if err != nil || routine != "sonnet" {
		t.Errorf("expected sonnet for a routine wake, got %q, %v", routine, err)
	}
	review, err := config.MillhandReviewModel()
	if err != nil || review != "opus" {
		t.Errorf("expected opus for a review wake, got %q, %v", review, err)
	}
}

func TestTheMillhandsModelsAreReadFromTheEnvironmentAheadOfTheFile(t *testing.T) {
	writeConfig(t, "millhand_routine_model = \"haiku\"\nmillhand_review_model = 'fable'\n\n[rigs]\nmillhand_review_model = \"nothing\"\n")
	routine, err := config.MillhandRoutineModel()
	if err != nil || routine != "haiku" {
		t.Errorf("expected the file's haiku for a routine wake, got %q, %v", routine, err)
	}
	review, err := config.MillhandReviewModel()
	if err != nil || review != "fable" {
		t.Errorf("expected the file's fable for a review wake, got %q, %v", review, err)
	}

	t.Setenv("MW_MILLHAND_ROUTINE_MODEL", "opus")
	t.Setenv("MW_MILLHAND_REVIEW_MODEL", "sonnet")
	if routine, _ := config.MillhandRoutineModel(); routine != "opus" {
		t.Errorf("expected the environment to win for a routine wake, got %q", routine)
	}
	if review, _ := config.MillhandReviewModel(); review != "sonnet" {
		t.Errorf("expected the environment to win for a review wake, got %q", review)
	}
}

func TestAMachineWithNoWatchTableWatchesNothing(t *testing.T) {
	writeConfig(t, vpsConfig)

	watch, err := config.Watch()
	if err != nil {
		t.Fatalf("expected no table not to be an error, got %v", err)
	}
	if watch.SSH != "" || watch.Host != "" || len(watch.Outside) != 0 || watch.Blog != "" {
		t.Errorf("expected nothing to watch, got %+v", watch)
	}
}

func TestTheWatchTableReadsBack(t *testing.T) {
	writeConfig(t, vpsConfig+`
[watch]
ssh     = "vps-ssh"   # what ssh calls it
host    = "vps"
outside = ["https://one.example", 'https://two.example']
blog    = "https://blog.example"
`)

	watch, err := config.Watch()
	if err != nil {
		t.Fatalf("expected the table to read, got %v", err)
	}
	if watch.SSH != "vps-ssh" || watch.Host != "vps" || watch.Blog != "https://blog.example" {
		t.Errorf("expected the watch table read back, got %+v", watch)
	}
	if got := strings.Join(watch.Outside, " "); got != "https://one.example https://two.example" {
		t.Errorf("expected the two outside places, got %q", got)
	}
}

func TestTheWatchTableReadsOnlyItself(t *testing.T) {
	writeConfig(t, `[watch]
ssh = "vps-ssh"
host = "vps"
outside = "https://one.example, https://two.example"

[rigs]
ssh = "/not/this"
`)

	watch, err := config.Watch()
	if err != nil {
		t.Fatalf("expected the table to read, got %v", err)
	}
	if watch.SSH != "vps-ssh" || len(watch.Outside) != 2 || watch.Blog != "" {
		t.Errorf("expected only the watch table, with no blog, got %+v", watch)
	}
}

func TestAWatchTableThatCannotBeUsedSaysWhatIsMissing(t *testing.T) {
	writeConfig(t, "[watch]\nblog = \"https://blog.example\"\n")

	_, err := config.Watch()
	if err == nil || !strings.Contains(err.Error(), "ssh, host, outside") {
		t.Fatalf("expected the refusal to name what is missing, got %v", err)
	}
}

func TestDoctorUnitsIsTheShippedFiveUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	units, err := config.DoctorUnits()
	if err != nil {
		t.Fatalf("reading the doctor's units: %v", err)
	}
	if strings.Join(units, ",") != strings.Join(config.DefaultDoctorUnits, ",") {
		t.Fatalf("expected the default units, got %+v", units)
	}
	if !slices.Contains(units, "mw-report.service") {
		t.Fatalf("expected the default units to name mw-report.service, got %+v", units)
	}

	writeConfig(t, "[doctor]\nunits = [\"mw-dispatch.service\", \"mw-doctor.service\"]\n")
	units, err = config.DoctorUnits()
	if err != nil {
		t.Fatalf("reading the doctor's units: %v", err)
	}
	if got := strings.Join(units, " "); got != "mw-dispatch.service mw-doctor.service" {
		t.Fatalf("expected the file's units, got %q", got)
	}
}

func TestDoctorStateDirIsUnderHomeUntilAHostSaysOtherwise(t *testing.T) {
	home := writeConfig(t, vpsConfig)

	dir, err := config.DoctorStateDir()
	if err != nil {
		t.Fatalf("reading the doctor's state dir: %v", err)
	}
	if want := filepath.Join(home, config.DefaultDoctorStateDir); dir != want {
		t.Fatalf("expected %q, got %q", want, dir)
	}

	writeConfig(t, "[doctor]\nstate_dir = \"/var/lib/mw-doctor\"\n")
	if dir, err = config.DoctorStateDir(); err != nil || dir != "/var/lib/mw-doctor" {
		t.Fatalf("expected the file's state_dir, got %q: %v", dir, err)
	}
}

func TestDoctorStateDirRefusesARelativePath(t *testing.T) {
	writeConfig(t, "[doctor]\nstate_dir = \"relative/path\"\n")
	if _, err := config.DoctorStateDir(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative state_dir to be refused, got %v", err)
	}
}

func TestDoctorReachIsTheShippedTwoUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	reach, err := config.DoctorReach()
	if err != nil {
		t.Fatalf("reading the doctor's reach: %v", err)
	}
	if strings.Join(reach, ",") != strings.Join(config.DefaultDoctorReach, ",") {
		t.Fatalf("expected the default reach, got %+v", reach)
	}

	writeConfig(t, "[doctor]\nreach = [\"example.com:443\"]\n")
	reach, err = config.DoctorReach()
	if err != nil {
		t.Fatalf("reading the doctor's reach: %v", err)
	}
	if got := strings.Join(reach, " "); got != "example.com:443" {
		t.Fatalf("expected the file's reach, got %q", got)
	}
}

func TestDoctorPowershellIsTheShippedPathUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	powershell, err := config.DoctorPowershell()
	if err != nil {
		t.Fatalf("reading the doctor's powershell path: %v", err)
	}
	if powershell != config.DefaultDoctorPowershell {
		t.Fatalf("expected the default powershell path, got %q", powershell)
	}

	writeConfig(t, "[doctor]\npowershell = \"/mnt/c/somewhere/powershell.exe\"\n")
	if powershell, err = config.DoctorPowershell(); err != nil || powershell != "/mnt/c/somewhere/powershell.exe" {
		t.Fatalf("expected the file's powershell path, got %q: %v", powershell, err)
	}
}

func TestDoctorTunnelSettingsAreTheShippedDefaultsUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "[watch]\nssh = \"vps-ssh\"\nhost = \"vps\"\noutside = [\"https://one.example\"]\n")

	unit, err := config.DoctorTunnelUnit()
	if err != nil || unit != config.DefaultDoctorTunnelUnit {
		t.Fatalf("expected the default tunnel unit, got %q: %v", unit, err)
	}
	probe, err := config.DoctorTunnelProbe()
	if err != nil || probe != config.DefaultDoctorTunnelProbe {
		t.Fatalf("expected the default tunnel probe, got %q: %v", probe, err)
	}
	host, err := config.DoctorTunnelHost()
	if err != nil || host != "vps" {
		t.Fatalf("expected the [watch] table's host, got %q: %v", host, err)
	}

	writeConfig(t, "[watch]\nssh = \"vps-ssh\"\nhost = \"vps\"\noutside = [\"https://one.example\"]\n\n"+
		"[doctor]\ntunnel_unit = \"other-tunnel.service\"\ntunnel_host = \"other-vps\"\ntunnel_probe = \"ss -ltn\"\n")

	if unit, err = config.DoctorTunnelUnit(); err != nil || unit != "other-tunnel.service" {
		t.Fatalf("expected the file's tunnel_unit, got %q: %v", unit, err)
	}
	if probe, err = config.DoctorTunnelProbe(); err != nil || probe != "ss -ltn" {
		t.Fatalf("expected the file's tunnel_probe, got %q: %v", probe, err)
	}
	if host, err = config.DoctorTunnelHost(); err != nil || host != "other-vps" {
		t.Fatalf("expected the file's tunnel_host, got %q: %v", host, err)
	}
}

func TestDoctorWgSettingsAreTheShippedDefaultsUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")

	hub, err := config.DoctorWgHub()
	if err != nil || hub != config.DefaultDoctorWgHub {
		t.Fatalf("expected the default wg hub, got %q: %v", hub, err)
	}
	unit, err := config.DoctorWgUnit()
	if err != nil || unit != config.DefaultDoctorWgUnit {
		t.Fatalf("expected the default wg unit, got %q: %v", unit, err)
	}

	writeConfig(t, "[doctor]\ndoctor_wg_hub = \"10.88.0.1:2222\"\ndoctor_wg_unit = \"other-wg.service\"\n")

	if hub, err = config.DoctorWgHub(); err != nil || hub != "10.88.0.1:2222" {
		t.Fatalf("expected the file's doctor_wg_hub, got %q: %v", hub, err)
	}
	if unit, err = config.DoctorWgUnit(); err != nil || unit != "other-wg.service" {
		t.Fatalf("expected the file's doctor_wg_unit, got %q: %v", unit, err)
	}
}

func TestDoctorTmpLeftoversBudgetIsTheShippedDefaultUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")

	budget, err := config.DoctorTmpLeftoversBudgetBytes()
	if err != nil || budget != config.DefaultDoctorTmpLeftoversBudgetBytes {
		t.Fatalf("expected the default tmp-leftovers budget, got %d: %v", budget, err)
	}

	writeConfig(t, "[doctor]\ntmp_leftovers_budget_bytes = 500000000\n")
	if budget, err = config.DoctorTmpLeftoversBudgetBytes(); err != nil || budget != 500_000_000 {
		t.Fatalf("expected the file's tmp_leftovers_budget_bytes, got %d: %v", budget, err)
	}
}

func TestDoctorTmpLeftoversBudgetRefusesANonNumberOrLessThanOne(t *testing.T) {
	writeConfig(t, "[doctor]\ntmp_leftovers_budget_bytes = \"a lot\"\n")
	if _, err := config.DoctorTmpLeftoversBudgetBytes(); err == nil || !strings.Contains(err.Error(), "whole number") {
		t.Fatalf("expected a non-number to be refused, got %v", err)
	}

	writeConfig(t, "[doctor]\ntmp_leftovers_budget_bytes = 0\n")
	if _, err := config.DoctorTmpLeftoversBudgetBytes(); err == nil || !strings.Contains(err.Error(), "over budget") {
		t.Fatalf("expected zero to be refused, got %v", err)
	}
}

func TestDoctorGoBuildBudgetIsTwoGigabytesUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "[doctor]\ntmp_leftovers_budget_bytes = 500000000\n")
	budget, err := config.DoctorGoBuildBudgetBytes()
	if err != nil || budget != 2_000_000_000 {
		t.Fatalf("expected go-build's own 2 GB default, apart from tmp_leftovers_budget_bytes, got %d: %v", budget, err)
	}

	writeConfig(t, "[doctor]\ngo_build_budget_bytes = 5000000000\n")
	if budget, err = config.DoctorGoBuildBudgetBytes(); err != nil || budget != 5_000_000_000 {
		t.Fatalf("expected the file's go_build_budget_bytes, got %d: %v", budget, err)
	}

	writeConfig(t, "[doctor]\ngo_build_budget_bytes = 0\n")
	if _, err := config.DoctorGoBuildBudgetBytes(); err == nil || !strings.Contains(err.Error(), "go_build_budget_bytes") {
		t.Fatalf("expected zero to be refused, got %v", err)
	}
}

func TestDoctorRootDiskBudgetIsZeroUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")

	budget, err := config.DoctorRootDiskBudgetBytes()
	if err != nil || budget != 0 {
		t.Fatalf("expected the default root-disk budget of 0 (inert), got %d: %v", budget, err)
	}

	writeConfig(t, "[doctor]\nroot_disk_budget_bytes = 280000000000\n")
	if budget, err = config.DoctorRootDiskBudgetBytes(); err != nil || budget != 280_000_000_000 {
		t.Fatalf("expected the file's root_disk_budget_bytes, got %d: %v", budget, err)
	}
}

func TestDoctorRootDiskBudgetRefusesANonNumberOrANegative(t *testing.T) {
	writeConfig(t, "[doctor]\nroot_disk_budget_bytes = \"a lot\"\n")
	if _, err := config.DoctorRootDiskBudgetBytes(); err == nil || !strings.Contains(err.Error(), "whole number") {
		t.Fatalf("expected a non-number to be refused, got %v", err)
	}

	writeConfig(t, "[doctor]\nroot_disk_budget_bytes = -1\n")
	if _, err := config.DoctorRootDiskBudgetBytes(); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Fatalf("expected a negative to be refused, got %v", err)
	}
}

func TestDoctorRootDiskMarginIsTenGigabytesUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")

	margin, err := config.DoctorRootDiskMarginBytes()
	if err != nil || margin != 10_000_000_000 {
		t.Fatalf("expected the default root-disk margin of 10 GB, got %d: %v", margin, err)
	}

	writeConfig(t, "[doctor]\nroot_disk_margin_bytes = 5000000000\n")
	if margin, err = config.DoctorRootDiskMarginBytes(); err != nil || margin != 5_000_000_000 {
		t.Fatalf("expected the file's root_disk_margin_bytes, got %d: %v", margin, err)
	}
}

func TestDoctorRootDiskMarginRefusesANonNumberOrANegative(t *testing.T) {
	writeConfig(t, "[doctor]\nroot_disk_margin_bytes = \"plenty\"\n")
	if _, err := config.DoctorRootDiskMarginBytes(); err == nil || !strings.Contains(err.Error(), "whole number") {
		t.Fatalf("expected a non-number to be refused, got %v", err)
	}

	writeConfig(t, "[doctor]\nroot_disk_margin_bytes = -5\n")
	if _, err := config.DoctorRootDiskMarginBytes(); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Fatalf("expected a negative to be refused, got %v", err)
	}
}

func TestDoctorTunnelHostWithNoWatchTableIsEmpty(t *testing.T) {
	writeConfig(t, vpsConfig)

	host, err := config.DoctorTunnelHost()
	if err != nil || host != "" {
		t.Fatalf("expected no host with no [watch] table to fall back to, got %q: %v", host, err)
	}
}

func TestDispatchWaitsThreeTriesFifteenSecondsApartUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	tries, err := config.DispatchSyncTries()
	if err != nil || tries != 3 {
		t.Fatalf("expected 3 tries, got %d: %v", tries, err)
	}
	wait, err := config.DispatchSyncWait()
	if err != nil || wait != 15*time.Second {
		t.Fatalf("expected a wait of 15s, got %s: %v", wait, err)
	}

	writeConfig(t, "dispatch_sync_tries = 4\ndispatch_sync_wait = \"20s\"\n")
	if tries, err = config.DispatchSyncTries(); err != nil || tries != 4 {
		t.Fatalf("expected the file's 4 tries, got %d: %v", tries, err)
	}
	if wait, err = config.DispatchSyncWait(); err != nil || wait != 20*time.Second {
		t.Fatalf("expected the file's wait of 20s, got %s: %v", wait, err)
	}

	t.Setenv("MW_DISPATCH_SYNC_TRIES", "2")
	t.Setenv("MW_DISPATCH_SYNC_WAIT", "5s")
	if tries, err = config.DispatchSyncTries(); err != nil || tries != 2 {
		t.Fatalf("expected the environment's 2 tries ahead of the file, got %d: %v", tries, err)
	}
	if wait, err = config.DispatchSyncWait(); err != nil || wait != 5*time.Second {
		t.Fatalf("expected the environment's wait of 5s ahead of the file, got %s: %v", wait, err)
	}
}

func TestDispatchSyncKnobsRefuseWhatIsNotANumberOrWouldRunPastTheUnit(t *testing.T) {
	for _, bad := range []struct{ file, want string }{
		{"dispatch_sync_tries = 0\n", "1 or more"},
		{"dispatch_sync_tries = many\n", "not a whole number"},
		{"dispatch_sync_wait = soon\n", "not a duration"},
		{"dispatch_sync_wait = \"-5s\"\n", "negative"},
		{"dispatch_sync_tries = 10\ndispatch_sync_wait = \"15s\"\n", "2 minutes"},
	} {
		writeConfig(t, bad.file)
		_, triesErr := config.DispatchSyncTries()
		_, waitErr := config.DispatchSyncWait()
		err := triesErr
		if err == nil {
			err = waitErr
		}
		if err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("expected %q to be refused, saying %q, got %v", bad.file, bad.want, err)
		}
	}
}

func TestDispatchSyncWaitOfZeroIsAllowedSoATestNeverSleeps(t *testing.T) {
	writeConfig(t, "dispatch_sync_wait = \"0s\"\n")
	wait, err := config.DispatchSyncWait()
	if err != nil || wait != 0 {
		t.Fatalf("expected a wait of 0, got %s: %v", wait, err)
	}
}

func TestPushTriesFourWithABaseWaitOfTwentySecondsUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	tries, err := config.PushTries()
	if err != nil || tries != 4 {
		t.Fatalf("expected 4 tries (three retries), got %d: %v", tries, err)
	}
	wait, err := config.PushWaitSeconds()
	if err != nil || wait != 20 {
		t.Fatalf("expected a wait of 20 seconds, got %d: %v", wait, err)
	}

	writeConfig(t, "push_tries = 5\npush_wait_seconds = 30\n")
	if tries, err = config.PushTries(); err != nil || tries != 5 {
		t.Fatalf("expected the file's 5 tries, got %d: %v", tries, err)
	}
	if wait, err = config.PushWaitSeconds(); err != nil || wait != 30 {
		t.Fatalf("expected the file's wait of 30s, got %d: %v", wait, err)
	}

	t.Setenv("MW_PUSH_TRIES", "2")
	t.Setenv("MW_PUSH_WAIT_SECONDS", "0")
	if tries, err = config.PushTries(); err != nil || tries != 2 {
		t.Fatalf("expected the environment's 2 tries ahead of the file, got %d: %v", tries, err)
	}
	if wait, err = config.PushWaitSeconds(); err != nil || wait != 0 {
		t.Fatalf("expected the environment's wait of 0 ahead of the file, got %d: %v", wait, err)
	}
}

func TestPushKnobsRefuseWhatIsNotANumber(t *testing.T) {
	for _, bad := range []struct{ file, want string }{
		{"push_tries = 0\n", "1 or more"},
		{"push_tries = many\n", "not a whole number"},
		{"push_wait_seconds = soon\n", "not a whole number"},
		{"push_wait_seconds = -5\n", "negative"},
	} {
		writeConfig(t, bad.file)
		_, triesErr := config.PushTries()
		_, waitErr := config.PushWaitSeconds()
		err := triesErr
		if err == nil {
			err = waitErr
		}
		if err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("expected %q to be refused, saying %q, got %v", bad.file, bad.want, err)
		}
	}
}

func TestPosternBackendIsTheDesktopUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	backend, err := config.PosternBackend()
	if err != nil {
		t.Fatalf("reading the postern backend: %v", err)
	}
	if config.DefaultPosternBackend != "http://desktop.mw:8787" || backend != config.DefaultPosternBackend {
		t.Fatalf("expected the default backend, got %q", backend)
	}

	t.Setenv(config.PosternBackendEnv, "http://elsewhere:1234")
	if backend, err = config.PosternBackend(); err != nil || backend != "http://elsewhere:1234" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternBackendEnv, backend, err)
	}

	t.Setenv(config.PosternBackendEnv, "")
	writeConfig(t, "postern_backend = \"http://file:8787\"\n")
	if backend, err = config.PosternBackend(); err != nil || backend != "http://file:8787" {
		t.Fatalf("expected the config file's postern_backend to read back, got %q: %v", backend, err)
	}
}

func TestPosternFloatSatsIsOneHundredThousandUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	sats, err := config.PosternFloatSats()
	if err != nil {
		t.Fatalf("reading the postern float cap: %v", err)
	}
	if config.DefaultPosternFloatSats != 100000 || sats != config.DefaultPosternFloatSats {
		t.Fatalf("expected the default of 100000 satoshis, got %d", sats)
	}

	t.Setenv(config.PosternFloatSatsEnv, "5000")
	if sats, err = config.PosternFloatSats(); err != nil || sats != 5000 {
		t.Fatalf("expected %s to win with 5000, got %d: %v", config.PosternFloatSatsEnv, sats, err)
	}

	t.Setenv(config.PosternFloatSatsEnv, "")
	writeConfig(t, "postern_float_sats = 2000\n")
	if sats, err = config.PosternFloatSats(); err != nil || sats != 2000 {
		t.Fatalf("expected the config file's postern_float_sats to read back as 2000, got %d: %v", sats, err)
	}
}

func TestPosternFloatSatsRefusesWhatIsNegativeOrIsNotANumber(t *testing.T) {
	writeConfig(t, "postern_float_sats = -1\n")
	if _, err := config.PosternFloatSats(); err == nil {
		t.Fatal("expected a negative postern float cap to be refused")
	}

	writeConfig(t, "postern_float_sats = \"plenty\"\n")
	if _, err := config.PosternFloatSats(); err == nil {
		t.Fatal("expected a postern float cap that is not a number to be refused")
	}
}

func TestPosternGovernorKeyIsEmptyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	key, err := config.PosternGovernorKey()
	if err != nil {
		t.Fatalf("reading the postern governor key: %v", err)
	}
	if key != "" {
		t.Fatalf("expected no postern governor key by default, got %q", key)
	}

	t.Setenv(config.PosternGovernorKeyEnv, "02abc")
	if key, err = config.PosternGovernorKey(); err != nil || key != "02abc" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternGovernorKeyEnv, key, err)
	}

	t.Setenv(config.PosternGovernorKeyEnv, "")
	writeConfig(t, "postern_governor_key = \"03def\"\n")
	if key, err = config.PosternGovernorKey(); err != nil || key != "03def" {
		t.Fatalf("expected the config file's postern_governor_key to read back, got %q: %v", key, err)
	}
}

func TestPosternKeyFileIsUnderHomeUntilAHostSaysOtherwise(t *testing.T) {
	home := writeConfig(t, vpsConfig)

	path, err := config.PosternKeyFile()
	if err != nil {
		t.Fatalf("reading the postern key file: %v", err)
	}
	if want := filepath.Join(home, config.DefaultPosternKeyFile); path != want {
		t.Fatalf("expected %q, got %q", want, path)
	}

	writeConfig(t, "postern_key_file = \"/etc/mw/postern.key\"\n")
	if path, err = config.PosternKeyFile(); err != nil || path != "/etc/mw/postern.key" {
		t.Fatalf("expected the file's postern_key_file, got %q: %v", path, err)
	}
}

func TestPosternKeyFileRefusesARelativePath(t *testing.T) {
	writeConfig(t, "postern_key_file = \"relative/path\"\n")
	if _, err := config.PosternKeyFile(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative postern_key_file to be refused, got %v", err)
	}
}

func TestPosternSnapshotPathIsUnderHomeUntilAHostSaysOtherwise(t *testing.T) {
	home := writeConfig(t, vpsConfig)

	path, err := config.PosternSnapshotPath()
	if err != nil {
		t.Fatalf("reading the postern snapshot path: %v", err)
	}
	if want := filepath.Join(home, config.DefaultPosternSnapshotPath); path != want {
		t.Fatalf("expected %q, got %q", want, path)
	}

	t.Setenv(config.PosternSnapshotPathEnv, "/tmp/snapshot.bin")
	if path, err = config.PosternSnapshotPath(); err != nil || path != "/tmp/snapshot.bin" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternSnapshotPathEnv, path, err)
	}

	t.Setenv(config.PosternSnapshotPathEnv, "")
	writeConfig(t, "postern_snapshot_path = \"/etc/mw/snapshot.bin\"\n")
	if path, err = config.PosternSnapshotPath(); err != nil || path != "/etc/mw/snapshot.bin" {
		t.Fatalf("expected the file's postern_snapshot_path, got %q: %v", path, err)
	}
}

func TestPosternSnapshotPathRefusesARelativePath(t *testing.T) {
	writeConfig(t, "postern_snapshot_path = \"relative/path\"\n")
	if _, err := config.PosternSnapshotPath(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative postern_snapshot_path to be refused, got %v", err)
	}
}

func TestBeadsSyncIsRemoteUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)
	mode, err := config.BeadsSync()
	if err != nil || mode != config.BeadsSyncRemote {
		t.Fatalf("expected %q by default, got %q: %v", config.BeadsSyncRemote, mode, err)
	}

	writeConfig(t, "beads_sync = \"backup\"\n")
	if mode, err = config.BeadsSync(); err != nil || mode != config.BeadsSyncBackup {
		t.Fatalf("expected the file's backup, got %q: %v", mode, err)
	}

	t.Setenv(config.BeadsSyncEnv, "shared")
	if mode, err = config.BeadsSync(); err != nil || mode != config.BeadsSyncShared {
		t.Fatalf("expected %s's shared ahead of the file, got %q: %v", config.BeadsSyncEnv, mode, err)
	}
}

func TestBeadsSyncKnowsAutoAndTheServerHostAndBackupMinutesAreSaidOrNot(t *testing.T) {
	t.Setenv(config.BeadsServerHostEnv, "")
	t.Setenv(config.BeadsBackupMinutesEnv, "")
	writeConfig(t, "beads_sync = \"auto\"\n")
	if mode, err := config.BeadsSync(); err != nil || mode != config.BeadsSyncAuto {
		t.Fatalf("expected auto, got %q: %v", mode, err)
	}
	if host, err := config.BeadsServerHost(); err != nil || host != "" {
		t.Fatalf("expected no server host said, got %q: %v", host, err)
	}
	if _, said, err := config.BeadsBackupMinutesSaid(); err != nil || said {
		t.Fatalf("expected no backup minutes said, got said=%v: %v", said, err)
	}

	writeConfig(t, "beads_sync = \"auto\"\nbeads_server_host = \"10.88.0.2\"\nbeads_backup_minutes = 7\n")
	if host, err := config.BeadsServerHost(); err != nil || host != "10.88.0.2" {
		t.Fatalf("expected the file's server host, got %q: %v", host, err)
	}
	if minutes, said, err := config.BeadsBackupMinutesSaid(); err != nil || !said || minutes != 7 {
		t.Fatalf("expected 7 said, got %d %v: %v", minutes, said, err)
	}
}

func TestBeadsSyncRefusesAnythingButItsThreeChoicesNamingThem(t *testing.T) {
	writeConfig(t, "beads_sync = \"server\"\n")
	_, err := config.BeadsSync()
	if err == nil {
		t.Fatal("expected beads_sync = server to be refused")
	}
	for _, want := range []string{`"server"`, "remote", "backup", "shared", "beads_sync"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got %q", want, err)
		}
	}
}

func TestBeadsBackupMinutesIsThirtyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)
	minutes, err := config.BeadsBackupMinutes()
	if err != nil || minutes != 30 || config.DefaultBeadsBackupMinutes != 30 {
		t.Fatalf("expected 30 minutes by default, got %d: %v", minutes, err)
	}

	writeConfig(t, "beads_backup_minutes = 60\n")
	if minutes, err = config.BeadsBackupMinutes(); err != nil || minutes != 60 {
		t.Fatalf("expected the file's 60, got %d: %v", minutes, err)
	}

	t.Setenv(config.BeadsBackupMinutesEnv, "15")
	if minutes, err = config.BeadsBackupMinutes(); err != nil || minutes != 15 {
		t.Fatalf("expected %s's 15 ahead of the file, got %d: %v", config.BeadsBackupMinutesEnv, minutes, err)
	}
}

func TestBeadsBackupMinutesRefusesWhatIsNotANumberOrLessThanOne(t *testing.T) {
	for _, bad := range []struct{ file, want string }{
		{"beads_backup_minutes = 0\n", "1 or more"},
		{"beads_backup_minutes = often\n", "not a whole number"},
	} {
		writeConfig(t, bad.file)
		if _, err := config.BeadsBackupMinutes(); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("expected %q to be refused, saying %q, got %v", bad.file, bad.want, err)
		}
	}
}

func TestBeadsServerAddressIsBdsOwnHostAndPort(t *testing.T) {
	writeConfig(t, vpsConfig)
	if addr, err := config.BeadsServerAddress(); err != nil || addr != "" {
		t.Fatalf("expected no address with no %s, got %q: %v", config.BeadsDoltServerHostEnv, addr, err)
	}

	t.Setenv(config.BeadsDoltServerHostEnv, "10.88.0.3")
	if addr, err := config.BeadsServerAddress(); err != nil || addr != "10.88.0.3:"+config.DefaultBeadsDoltServerPort {
		t.Fatalf("expected the host on bd's default port, got %q: %v", addr, err)
	}

	t.Setenv(config.BeadsDoltServerPortEnv, "3306")
	if addr, err := config.BeadsServerAddress(); err != nil || addr != "10.88.0.3:3306" {
		t.Fatalf("expected 10.88.0.3:3306, got %q: %v", addr, err)
	}

	t.Setenv(config.BeadsDoltServerPortEnv, "a port")
	if _, err := config.BeadsServerAddress(); err == nil || !strings.Contains(err.Error(), config.BeadsDoltServerPortEnv) {
		t.Fatalf("expected a port that is not a number to be refused naming %s, got %v", config.BeadsDoltServerPortEnv, err)
	}
}

func TestPosternViewPathIsUnderHomeUntilAHostSaysOtherwise(t *testing.T) {
	home := writeConfig(t, vpsConfig)

	path, err := config.PosternViewPath()
	if err != nil {
		t.Fatalf("reading the postern view path: %v", err)
	}
	if want := filepath.Join(home, ".local", "state", "postern", "view.b64"); path != want || path != filepath.Join(home, config.DefaultPosternViewPath) {
		t.Fatalf("expected %q, got %q", want, path)
	}

	t.Setenv(config.PosternViewPathEnv, "/tmp/view.b64")
	if path, err = config.PosternViewPath(); err != nil || path != "/tmp/view.b64" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternViewPathEnv, path, err)
	}

	t.Setenv(config.PosternViewPathEnv, "")
	writeConfig(t, "postern_view_path = \"/srv/postern/view.b64\"\n")
	if path, err = config.PosternViewPath(); err != nil || path != "/srv/postern/view.b64" {
		t.Fatalf("expected the file's postern_view_path, got %q: %v", path, err)
	}

	writeConfig(t, "postern_view_path = \"relative/view.b64\"\n")
	if _, err := config.PosternViewPath(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative postern_view_path to be refused, got %v", err)
	}
}

func TestPosternChannelIsChainUntilAHostSaysDirect(t *testing.T) {
	writeConfig(t, vpsConfig)

	channel, err := config.PosternChannel()
	if err != nil {
		t.Fatalf("reading the postern channel: %v", err)
	}
	if channel != "chain" || config.DefaultPosternChannel != "chain" {
		t.Fatalf("expected the chain channel by default, got %q", channel)
	}

	t.Setenv(config.PosternChannelEnv, "direct")
	if channel, err = config.PosternChannel(); err != nil || channel != "direct" {
		t.Fatalf("expected %s to win with direct, got %q: %v", config.PosternChannelEnv, channel, err)
	}

	t.Setenv(config.PosternChannelEnv, "")
	writeConfig(t, "postern_channel = \"Direct\"\n")
	if channel, err = config.PosternChannel(); err != nil || channel != "direct" {
		t.Fatalf("expected the file's postern_channel read as direct, got %q: %v", channel, err)
	}

	writeConfig(t, "postern_channel = \"pigeon\"\n")
	if _, err := config.PosternChannel(); err == nil || !strings.Contains(err.Error(), "pigeon") {
		t.Fatalf("expected an unknown postern_channel to be refused, naming it, got %v", err)
	}
}

func TestPosternTranscribeCmdIsEmptyUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)

	cmd, err := config.PosternTranscribeCmd()
	if err != nil || cmd != "" {
		t.Fatalf("expected no transcriber by default, got %q: %v", cmd, err)
	}

	t.Setenv(config.PosternTranscribeCmdEnv, "/usr/local/bin/postern-transcribe")
	if cmd, err = config.PosternTranscribeCmd(); err != nil || cmd != "/usr/local/bin/postern-transcribe" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternTranscribeCmdEnv, cmd, err)
	}

	t.Setenv(config.PosternTranscribeCmdEnv, "")
	writeConfig(t, "postern_transcribe_cmd = \"postern-transcribe --quiet\"\n")
	if cmd, err = config.PosternTranscribeCmd(); err != nil || cmd != "postern-transcribe --quiet" {
		t.Fatalf("expected the file's postern_transcribe_cmd, got %q: %v", cmd, err)
	}
}

func TestHandsHostsIsTheHandsHostsTable(t *testing.T) {
	writeConfig(t, vpsConfig)
	hosts, err := config.HandsHosts()
	if err != nil || len(hosts) != 0 {
		t.Fatalf("expected no hands hosts by default, got %v: %v", hosts, err)
	}

	writeConfig(t, "host = \"desktop\"\n\n[hands_hosts]\nlaptop = \"ssh laptop\"\nvps = \"ssh root@allmymind.org\"  # the VPS\n")
	hosts, err = config.HandsHosts()
	if err != nil {
		t.Fatalf("reading the hands hosts: %v", err)
	}
	if len(hosts) != 2 || hosts["laptop"] != "ssh laptop" || hosts["vps"] != "ssh root@allmymind.org" {
		t.Fatalf("expected the laptop and the vps, got %v", hosts)
	}
}

func TestHandsRootHelperIsTheInstalledPathUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)
	path, err := config.HandsRootHelper()
	if err != nil || path != "/usr/local/sbin/mw-hands-root" || config.DefaultHandsRootHelper != "/usr/local/sbin/mw-hands-root" {
		t.Fatalf("expected /usr/local/sbin/mw-hands-root, got %q: %v", path, err)
	}

	writeConfig(t, "hands_root_helper = \"/opt/mw/mw-hands-root\"\n")
	if path, err = config.HandsRootHelper(); err != nil || path != "/opt/mw/mw-hands-root" {
		t.Fatalf("expected the file's hands_root_helper, got %q: %v", path, err)
	}

	writeConfig(t, "hands_root_helper = \"mw-hands-root\"\n")
	if _, err := config.HandsRootHelper(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative hands_root_helper refused, got %v", err)
	}
}

func TestPosternDataIsAFullPathAHostMustSay(t *testing.T) {
	t.Setenv(config.PosternDataEnv, "")
	writeConfig(t, "")
	if _, err := config.PosternData(); err == nil || !strings.Contains(err.Error(), "postern_data") {
		t.Fatalf("expected a missing postern_data to be refused, naming it, got %v", err)
	}

	writeConfig(t, "postern_data = \"/srv/postern/\"\n")
	if path, err := config.PosternData(); err != nil || path != "/srv/postern" {
		t.Fatalf("expected the file's postern_data without its trailing slash, got %q: %v", path, err)
	}

	t.Setenv(config.PosternDataEnv, "/tmp/data")
	if path, err := config.PosternData(); err != nil || path != "/tmp/data" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternDataEnv, path, err)
	}

	t.Setenv(config.PosternDataEnv, "relative")
	if _, err := config.PosternData(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative postern_data to be refused, got %v", err)
	}
}

func TestPosternLocalURLIsThisHostsOwnNameUnlessSaid(t *testing.T) {
	t.Setenv(config.PosternLocalURLEnv, "")
	writeConfig(t, "postern_backend = \"http://desktop.mw:8787\"\n")
	if url, err := config.PosternLocalURL("laptop"); err != nil || url != "http://laptop.mw:8787" {
		t.Fatalf("expected this host's own name, not postern_backend, got %q: %v", url, err)
	}
	writeConfig(t, "postern_local_url = \"http://10.88.0.2:8787/\"\n")
	if url, err := config.PosternLocalURL("laptop"); err != nil || url != "http://10.88.0.2:8787" {
		t.Fatalf("expected the file's url without its trailing slash, got %q: %v", url, err)
	}
	t.Setenv(config.PosternLocalURLEnv, "http://127.0.0.1:9000")
	if url, err := config.PosternLocalURL("laptop"); err != nil || url != "http://127.0.0.1:9000" {
		t.Fatalf("expected %s to win, got %q: %v", config.PosternLocalURLEnv, url, err)
	}
}

func TestHomeMoveBeadIsTheEpicUnlessSaid(t *testing.T) {
	t.Setenv(config.HomeMoveBeadEnv, "")
	writeConfig(t, "")
	if bead, err := config.HomeMoveBead(); err != nil || bead != config.DefaultHomeMoveBead {
		t.Fatalf("expected %s, got %q: %v", config.DefaultHomeMoveBead, bead, err)
	}
	writeConfig(t, "home_move_bead = \"mw-demo\"\n")
	if bead, err := config.HomeMoveBead(); err != nil || bead != "mw-demo" {
		t.Fatalf("expected the file's bead, got %q: %v", bead, err)
	}
	t.Setenv(config.HomeMoveBeadEnv, "mw-env")
	if bead, err := config.HomeMoveBead(); err != nil || bead != "mw-env" {
		t.Fatalf("expected %s to win, got %q: %v", config.HomeMoveBeadEnv, bead, err)
	}
}

func TestPosternWatchdogTargetIsEmptyUntilAHostSaysOne(t *testing.T) {
	t.Setenv(config.PosternWatchdogEnv, "")
	writeConfig(t, "")
	if target, err := config.PosternWatchdogTarget(); err != nil || target != "" {
		t.Fatalf("expected no target, got %q: %v", target, err)
	}
	writeConfig(t, "postern_watchdog_target = \"root@vps:/var/lib/postern-watchdog/\"\n")
	if target, err := config.PosternWatchdogTarget(); err != nil || target != "root@vps:/var/lib/postern-watchdog/" {
		t.Fatalf("expected the file's target, got %q: %v", target, err)
	}
}

// The mill key and the mill's state live under the home directory unless
// config or the environment says otherwise, and a path said is a full one.
func TestGristKeyFileAndStateDirDefaultUnderTheHome(t *testing.T) {
	home := writeConfig(t, "")
	key, err := config.GristKeyFile()
	if err != nil || key != filepath.Join(home, ".config", "mw", "mill.key") {
		t.Fatalf("expected ~/.config/mw/mill.key, got %q %v", key, err)
	}
	state, err := config.GristStateDir()
	if err != nil || state != filepath.Join(home, ".local", "state", "mw", "grist") {
		t.Fatalf("expected ~/.local/state/mw/grist, got %q %v", state, err)
	}
}

func TestGristKeyFileAndStateDirAreRead(t *testing.T) {
	writeConfig(t, "grist_key_file = \"/keys/mill.key\"\ngrist_state_dir = \"/state/grist\"\n")
	if key, err := config.GristKeyFile(); err != nil || key != "/keys/mill.key" {
		t.Fatalf("expected the config's key file, got %q %v", key, err)
	}
	if state, err := config.GristStateDir(); err != nil || state != "/state/grist" {
		t.Fatalf("expected the config's state dir, got %q %v", state, err)
	}
	t.Setenv("MW_GRIST_KEY_FILE", "/env/mill.key")
	if key, _ := config.GristKeyFile(); key != "/env/mill.key" {
		t.Fatalf("expected the environment ahead of the file, got %q", key)
	}
}

func TestGristKeyFileMustBeAFullPath(t *testing.T) {
	writeConfig(t, "grist_key_file = \"mill.key\"\n")
	if _, err := config.GristKeyFile(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative key file refused, got %v", err)
	}
}

// The mill key is never the Mayor's postern key: named the same, or through a link.
func TestGristKeyFileRefusesTheMayorsPosternKey(t *testing.T) {
	home := writeConfig(t, "")
	t.Setenv("MW_POSTERN_KEY_FILE", "")
	t.Setenv("MW_GRIST_KEY_FILE", filepath.Join(home, ".config", "mw", "postern.key"))
	if _, err := config.GristKeyFile(); err == nil || !strings.Contains(err.Error(), "Mayor's postern key") {
		t.Fatalf("expected the Mayor's key refused, got %v", err)
	}
	if err := os.Symlink(filepath.Join(home, ".config", "mw", "postern.key"), filepath.Join(home, "link.key")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MW_GRIST_KEY_FILE", filepath.Join(home, "link.key"))
	if _, err := config.GristKeyFile(); err == nil {
		t.Fatal("expected a link to the Mayor's key refused")
	}
	t.Setenv("MW_GRIST_KEY_FILE", filepath.Join(home, "elsewhere", "mill.key"))
	if _, err := config.GristKeyFile(); err != nil {
		t.Fatalf("expected a key of its own allowed, got %v", err)
	}
}

// The smoke's test key lives under the home directory unless config or the
// environment says otherwise, a path said is a full one, and it is never the
// mill's key or the Mayor's.
func TestGristTestKeyFileDefaultsUnderTheHomeAndIsRead(t *testing.T) {
	t.Setenv(config.GristTestKeyFileEnv, "")
	t.Setenv("MW_GRIST_KEY_FILE", "")
	t.Setenv("MW_POSTERN_KEY_FILE", "")
	home := writeConfig(t, "")
	if key, err := config.GristTestKeyFile(); err != nil || key != filepath.Join(home, ".config", "mw", "grist-test.key") {
		t.Fatalf("expected ~/.config/mw/grist-test.key, got %q %v", key, err)
	}
	writeConfig(t, "grist_test_key_file = \"/keys/test.key\"\n")
	if key, err := config.GristTestKeyFile(); err != nil || key != "/keys/test.key" {
		t.Fatalf("expected the config's key file, got %q %v", key, err)
	}
	t.Setenv(config.GristTestKeyFileEnv, "/env/test.key")
	if key, _ := config.GristTestKeyFile(); key != "/env/test.key" {
		t.Fatalf("expected the environment ahead of the file, got %q", key)
	}
	t.Setenv(config.GristTestKeyFileEnv, "relative/test.key")
	if _, err := config.GristTestKeyFile(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative path refused, got %v", err)
	}
	t.Setenv(config.GristTestKeyFileEnv, "")
	writeConfig(t, "grist_test_key_file = \"/keys/mill.key\"\ngrist_key_file = \"/keys/mill.key\"\n")
	if _, err := config.GristTestKeyFile(); err == nil || !strings.Contains(err.Error(), "mill's or the Mayor's") {
		t.Fatalf("expected the mill's key refused, got %v", err)
	}
}

func TestGristSmokePathsAreTheRigsClientPaths(t *testing.T) {
	writeConfig(t, "")
	if paths, err := config.GristSmokePaths(); err != nil || len(paths) != 0 {
		t.Fatalf("expected none without the table, got %v %v", paths, err)
	}
	writeConfig(t, "[grist_smoke]\ntrade-tracker = \"src/grist, src/api/grist.ts\"\n")
	paths, err := config.GristSmokePaths()
	if err != nil || len(paths["trade-tracker"]) != 2 || paths["trade-tracker"][1] != "src/api/grist.ts" {
		t.Fatalf("expected the rig's two paths, got %v %v", paths, err)
	}
}

// With no [grist] table the ceilings are the defaults.
func TestGristCeilingsDefault(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Grist()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Models, ",") != "haiku,sonnet,opus" || strings.Join(got.Efforts, ",") != "low,medium,high" || got.MaxAttachments != 4 || got.MaxAttachmentBytes != 8388608 ||
		got.DailyLimit != 50 || got.Concurrency != 2 || got.Timeout != 10*time.Minute ||
		got.PoolQuiet != 10*time.Minute || got.PoolMaxAge != 15*time.Minute || !got.PersonCap ||
		got.TalkContextCap != 80000 || got.TalkMaxTurns != 40 {
		t.Fatalf("expected the default ceilings, got %+v", got)
	}
}

func TestGristCeilingsAreReadFromTheTable(t *testing.T) {
	writeConfig(t, `host = "laptop"

[grist]
models = ["haiku", "sonnet"]
efforts = "low,xhigh"
max_attachments = 2
max_attachment_bytes = 4194304
daily_limit = 20
concurrency = 3
timeout = "5m"
pool_quiet = "0s"
pool_max_age = "20m"
talk_context_cap = 50000
talk_max_turns = 12

[grist-apps]
cairn = "/home/jwhite/rigs/Cairn"
`)
	got, err := config.Grist()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Models, ",") != "haiku,sonnet" || strings.Join(got.Efforts, ",") != "low,xhigh" || got.MaxAttachments != 2 || got.MaxAttachmentBytes != 4194304 ||
		got.DailyLimit != 20 || got.Concurrency != 3 || got.Timeout != 5*time.Minute ||
		got.PoolQuiet != 0 || got.PoolMaxAge != 20*time.Minute || got.TalkContextCap != 50000 || got.TalkMaxTurns != 12 {
		t.Fatalf("expected the table's ceilings, got %+v", got)
	}
	apps, err := config.GristApps()
	if err != nil || len(apps) != 1 || apps["cairn"] != "/home/jwhite/rigs/Cairn" {
		t.Fatalf("expected cairn's checkout, got %v %v", apps, err)
	}
}

// person_cap is on unless the table says false (mw-cvwm1u.6).
func TestGristPersonCapIsOnUnlessTheTableSaysFalse(t *testing.T) {
	for said, want := range map[string]bool{"": true, "person_cap = true": true, "person_cap = false": false} {
		writeConfig(t, "[grist]\n"+said+"\n")
		got, err := config.Grist()
		if err != nil || got.PersonCap != want {
			t.Errorf("%q: expected person_cap %v, got %v %v", said, want, got.PersonCap, err)
		}
	}
	writeConfig(t, "[grist]\nperson_cap = maybe\n")
	if _, err := config.Grist(); err == nil || !strings.Contains(err.Error(), "person_cap") {
		t.Fatalf("expected person_cap = maybe refused, naming it, got %v", err)
	}
}

// api_credits is off, and api_key_file is ~/.config/mw/anthropic-api.key, unless
// the table says otherwise (mw-5k4qcj.1).
func TestGristAPICreditsAreOffUnlessTheTableSaysTrue(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Grist()
	home, _ := os.UserHomeDir()
	if err != nil || got.APICredits || got.APIKeyFile != filepath.Join(home, ".config", "mw", "anthropic-api.key") {
		t.Fatalf("expected api_credits off and the default key file, got %+v %v", got, err)
	}
	writeConfig(t, "[grist]\napi_credits = true\napi_key_file = \"~/keys/a.key\"\n")
	home, _ = os.UserHomeDir()
	got, err = config.Grist()
	if err != nil || !got.APICredits || got.APIKeyFile != filepath.Join(home, "keys", "a.key") {
		t.Fatalf("expected api_credits on and the table's key file, got %+v %v", got, err)
	}
	for _, bad := range []string{"api_credits = maybe", `api_key_file = "a.key"`} {
		writeConfig(t, "[grist]\n"+bad+"\n")
		if _, err := config.Grist(); err == nil || !strings.Contains(err.Error(), "api_") {
			t.Errorf("expected %q refused, naming the key, got %v", bad, err)
		}
	}
}

// api_daily_limit (the grists a day of a person marked API only) is 30 and
// credits_renew_day (the day of the month the API credit renews) 17, unless
// the table says otherwise (mw-gq6.1518).
func TestGristAPIDailyLimitAndCreditsRenewDay(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Grist()
	if err != nil || got.APIDailyLimit != 30 || got.CreditsRenewDay != 17 {
		t.Fatalf("expected an api daily limit of 30 and the 17th, got %+v %v", got, err)
	}
	writeConfig(t, "[grist]\napi_daily_limit = 12\ncredits_renew_day = 3\n")
	got, err = config.Grist()
	if err != nil || got.APIDailyLimit != 12 || got.CreditsRenewDay != 3 {
		t.Fatalf("expected the table's 12 and the 3rd, got %+v %v", got, err)
	}
	for _, bad := range []string{"api_daily_limit = 0", "api_daily_limit = lots", "credits_renew_day = 0", "credits_renew_day = 32"} {
		writeConfig(t, "[grist]\n"+bad+"\n")
		if _, err := config.Grist(); err == nil || !strings.Contains(err.Error(), strings.Fields(bad)[0]) {
			t.Errorf("expected %q refused, naming the key, got %v", bad, err)
		}
	}
}

func TestGristCeilingsThatAreNotNumbersAreRefused(t *testing.T) {
	for _, bad := range []string{"daily_limit = 0", "concurrency = 0", "concurrency = two", "max_attachments = four", `timeout = "soon"`,
		`pool_quiet = "-1m"`, `pool_quiet = "soon"`, `pool_max_age = "0s"`, "talk_context_cap = 0", "talk_context_cap = lots", "talk_max_turns = 0", "talk_max_turns = -3"} {
		writeConfig(t, "[grist]\n"+bad+"\n")
		if _, err := config.Grist(); err == nil {
			t.Errorf("expected %q refused", bad)
		}
	}
}

func TestGristAppsMustBeFullPaths(t *testing.T) {
	writeConfig(t, "[grist-apps]\ncairn = \"rigs/Cairn\"\n")
	if _, err := config.GristApps(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative checkout refused, got %v", err)
	}
	writeConfig(t, "")
	if apps, err := config.GristApps(); err != nil || len(apps) != 0 {
		t.Fatalf("expected no apps and no error, got %v %v", apps, err)
	}
}

// A host runs the mill only where the config file has a [grist] table, an
// empty one included; [grist-apps] alone is not it.
func TestGristConfiguredIsATableInTheConfigFile(t *testing.T) {
	for name, text := range map[string]string{
		"no file":       "",
		"no table":      "host = \"laptop\"\n",
		"only the apps": "[grist-apps]\ncairn = \"/rigs/cairn\"\n",
		"a comment":     "# [grist]\n",
	} {
		writeConfig(t, text)
		if got, err := config.GristConfigured(); err != nil || got {
			t.Errorf("%s: expected [grist] not configured, got %v %v", name, got, err)
		}
	}
	for name, text := range map[string]string{
		"empty":   "host = \"laptop\"\n[grist]\n",
		"filled":  "[grist]\nmodels = \"sonnet\"\n[grist-apps]\n",
		"spaced":  "  [ grist ]  \n",
		"trailer": "[grist]",
	} {
		writeConfig(t, text)
		if got, err := config.GristConfigured(); err != nil || !got {
			t.Errorf("%s: expected [grist] configured, got %v %v", name, got, err)
		}
	}
}

func TestBackendsReadsEachRigsBackendTable(t *testing.T) {
	writeConfig(t, `host = "laptop"

[rigs]
postern = "/home/j/postern"
millwright = "/home/j/millwright"

[backend.postern]
build = "go build -o {out} ./cmd/postern"
stage = "/home/j/.local/share/postern"
live = "/home/j/.local/bin/postern"
service = "postern-backend"
health = "https://postern.example.org/api/healthz"
check = "/home/j/.local/bin/mw postern inbox --unread-count"
`)

	backends, err := config.Backends()
	if err != nil {
		t.Fatalf("reading the backends: %v", err)
	}
	if len(backends) != 1 {
		t.Fatalf("expected only postern to have a backend, got %+v", backends)
	}
	got := backends["postern"]
	if got.Dir != "server" || got.Build != "go build -o {out} ./cmd/postern" || got.Service != "postern-backend" ||
		got.Live != "/home/j/.local/bin/postern" || got.Stage != "/home/j/.local/share/postern" ||
		got.Health != "https://postern.example.org/api/healthz" || got.Check != "/home/j/.local/bin/mw postern inbox --unread-count" {
		t.Errorf("expected the table read back with dir defaulted to server, got %+v", got)
	}
}

func TestABackendSwapsItselfUnlessItsTableSaysHands(t *testing.T) {
	base := `[rigs]
postern = "/home/j/postern"

[backend.postern]
build = "go build -o {out} ./cmd/postern"
stage = "/s"
live = "/l"
service = "u"
health = "http://h"
`
	for swap, want := range map[string]string{"": "auto", `swap = "auto"`: "auto", `swap = "hands"`: "hands"} {
		writeConfig(t, base+swap+"\n")
		backends, err := config.Backends()
		if err != nil || backends["postern"].Swap != want {
			t.Errorf("swap %q: expected %q, got %+v, %v", swap, want, backends["postern"], err)
		}
	}
	writeConfig(t, base+`swap = "sometimes"`+"\n")
	if _, err := config.Backends(); err == nil || !strings.Contains(err.Error(), "swap") {
		t.Errorf("expected a swap other than auto or hands refused, got %v", err)
	}
}

func TestAHostThatSaysNothingAboutBackendsHasNone(t *testing.T) {
	writeConfig(t, vpsConfig)
	backends, err := config.Backends()
	if err != nil || len(backends) != 0 {
		t.Fatalf("expected no backend, got %+v, %v", backends, err)
	}
}

func TestAHalfSetBackendTableIsRefusedNamingWhatIsMissing(t *testing.T) {
	base := `[rigs]
postern = "/home/j/postern"

[backend.postern]
build = "go build -o {out} ./cmd/postern"
stage = "/s"
live = "/l"
service = "u"
health = "http://h"
`
	for name, c := range map[string]struct{ from, to, want string }{
		"no service":    {"service = \"u\"\n", "", "no service"},
		"no health":     {"health = \"http://h\"\n", "", "no health"},
		"no {out}":      {"{out}", "x", "{out}"},
		"relative live": {"live = \"/l\"", "live = \"bin/l\"", "full path"},
	} {
		writeConfig(t, strings.Replace(base, c.from, c.to, 1))
		if _, err := config.Backends(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: expected a refusal naming %q, got %v", name, c.want, err)
		}
	}
}

func TestEventsLogPathIsUnderHomeUntilAHostSaysOtherwise(t *testing.T) {
	home := writeConfig(t, vpsConfig)
	t.Setenv(config.EventsLogPathEnv, "")
	path, err := config.EventsLogPath()
	if err != nil {
		t.Fatalf("reading the event log's path: %v", err)
	}
	if want := filepath.Join(home, ".local", "state", "mw", "events", "log.jsonl"); path != want {
		t.Fatalf("expected %q, got %q", want, path)
	}
	t.Setenv(config.EventsLogPathEnv, "/tmp/events/log.jsonl")
	if path, err = config.EventsLogPath(); err != nil || path != "/tmp/events/log.jsonl" {
		t.Fatalf("expected %s to win, got %q: %v", config.EventsLogPathEnv, path, err)
	}
	t.Setenv(config.EventsLogPathEnv, "")
	writeConfig(t, "events_log_path = \"relative/log.jsonl\"\n")
	if _, err := config.EventsLogPath(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative events_log_path to be refused, got %v", err)
	}
}

// With no [events] table the follower sends on chain, up to 500 records a day.
func TestEventsKnobsDefault(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Events()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Chain || got.ChainDailyCap != 500 || got.EmergencyDailyCap != 20 {
		t.Fatalf("expected chain on, a cap of 500 and an emergency allowance of 20, got %+v", got)
	}
}

func TestEventsKnobsAreReadFromTheTable(t *testing.T) {
	writeConfig(t, "[events]\nchain = false\nchain_daily_cap = 20\n")
	got, err := config.Events()
	if err != nil {
		t.Fatal(err)
	}
	if got.Chain || got.ChainDailyCap != 20 {
		t.Fatalf("expected chain off and a cap of 20, got %+v", got)
	}
	writeConfig(t, "[events]\nemergency_daily_cap = 5\n")
	if got, err = config.Events(); err != nil || got.EmergencyDailyCap != 5 {
		t.Fatalf("expected an emergency allowance of 5, got %+v %v", got, err)
	}
	writeConfig(t, "[events]\nemergency_daily_cap = 0\n")
	if _, err = config.Events(); err == nil || !strings.Contains(err.Error(), "emergency_daily_cap") {
		t.Fatalf("expected an emergency_daily_cap of 0 to be refused, got %v", err)
	}
	writeConfig(t, "[events]\nchain = \"true\"\n")
	if got, err = config.Events(); err != nil || !got.Chain {
		t.Fatalf("expected chain on from the quoted word, got %+v %v", got, err)
	}
}

// An idle factory's jobs are sprung by events with an hour's heartbeat, the
// sync job runs on a clock of five minutes, and the factory is called idle
// after ten minutes with no event but its jobs'.
func TestEventsHeartbeatKnobsDefaultAndAreReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Events()
	if err != nil {
		t.Fatal(err)
	}
	if got.Heartbeat != time.Hour || got.Clock != 5*time.Minute || got.IdleAfter != 10*time.Minute {
		t.Fatalf("expected an hour, 5m and 10m, got %v %v %v", got.Heartbeat, got.Clock, got.IdleAfter)
	}
	writeConfig(t, "[events]\nheartbeat = \"30m\"\nclock = 1m\nidle_after = \"20m\"\n")
	if got, err = config.Events(); err != nil {
		t.Fatal(err)
	}
	if got.Heartbeat != 30*time.Minute || got.Clock != time.Minute || got.IdleAfter != 20*time.Minute {
		t.Fatalf("expected 30m, 1m and 20m, got %v %v %v", got.Heartbeat, got.Clock, got.IdleAfter)
	}
}

func TestEventsHeartbeatKnobsThatAreNotUnderstoodAreRefused(t *testing.T) {
	for _, bad := range []string{"heartbeat = soon", "heartbeat = 0s", "heartbeat = -5m", "clock = 0", "idle_after = lots"} {
		writeConfig(t, "[events]\n"+bad+"\n")
		if _, err := config.Events(); err == nil {
			t.Errorf("expected %q refused", bad)
		}
	}
}

// The nightly whole suite is run from 08:00 UTC unless the table names an hour.
func TestEventsSuiteHourDefaultsToEightAndIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Events()
	if err != nil || got.SuiteHour != 8 {
		t.Fatalf("expected 8, got %d: %v", got.SuiteHour, err)
	}
	for said, want := range map[string]int{"suite_hour = 0": 0, "suite_hour = 3": 3, "suite_hour = \"23\"": 23} {
		writeConfig(t, "[events]\n"+said+"\n")
		if got, err = config.Events(); err != nil || got.SuiteHour != want {
			t.Errorf("%s: expected %d, got %d: %v", said, want, got.SuiteHour, err)
		}
	}
}

func TestEventsSuiteHourThatIsNotAnHourIsRefused(t *testing.T) {
	for _, bad := range []string{"suite_hour = 24", "suite_hour = -1", "suite_hour = late", "suite_hour = 8.5"} {
		writeConfig(t, "[events]\n"+bad+"\n")
		if _, err := config.Events(); err == nil || !strings.Contains(err.Error(), "suite_hour") {
			t.Errorf("expected %q refused naming suite_hour, got %v", bad, err)
		}
	}
}

func TestEventsKnobsThatAreNotUnderstoodAreRefused(t *testing.T) {
	for _, bad := range []string{"chain = maybe", "chain_daily_cap = 0", "chain_daily_cap = lots"} {
		writeConfig(t, "[events]\n"+bad+"\n")
		if _, err := config.Events(); err == nil {
			t.Errorf("expected %q refused", bad)
		}
	}
}

func TestDoctorMayorStaleMinutesIsTheShippedDefaultUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	if minutes, err := config.DoctorMayorStaleMinutes(); err != nil || minutes != config.DefaultDoctorMayorStaleMinutes {
		t.Fatalf("expected the default, got %d: %v", minutes, err)
	}

	writeConfig(t, "[doctor]\nmayor_stale_minutes = 25\n")
	if minutes, err := config.DoctorMayorStaleMinutes(); err != nil || minutes != 25 {
		t.Fatalf("expected the file's mayor_stale_minutes, got %d: %v", minutes, err)
	}

	writeConfig(t, "[doctor]\nmayor_stale_minutes = 0\n")
	if _, err := config.DoctorMayorStaleMinutes(); err == nil {
		t.Fatalf("expected zero to be refused")
	}
	writeConfig(t, "[doctor]\nmayor_stale_minutes = \"soon\"\n")
	if _, err := config.DoctorMayorStaleMinutes(); err == nil {
		t.Fatalf("expected a non-number to be refused")
	}
}

func TestDoctorBatteryThresholdsAreTheShippedDefaultsUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	if low, critical, err := config.DoctorBatteryThresholds(); err != nil || low != 25 || critical != 10 {
		t.Fatalf("expected 25 and 10, got %d and %d: %v", low, critical, err)
	}

	writeConfig(t, "[doctor]\nbattery_low_percent = 30\nbattery_critical_percent = 15\n")
	if low, critical, err := config.DoctorBatteryThresholds(); err != nil || low != 30 || critical != 15 {
		t.Fatalf("expected the file's 30 and 15, got %d and %d: %v", low, critical, err)
	}

	for _, bad := range []string{
		"battery_low_percent = 0",
		"battery_low_percent = \"soon\"",
		"battery_critical_percent = 100",
		"battery_low_percent = 10\nbattery_critical_percent = 10",
	} {
		writeConfig(t, "[doctor]\n"+bad+"\n")
		if _, _, err := config.DoctorBatteryThresholds(); err == nil {
			t.Fatalf("expected %q to be refused", bad)
		}
	}
}

func TestMeteredIsAutoUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)
	t.Setenv(config.MeteredEnv, "")
	if got, err := config.Metered(); err != nil || got != "auto" {
		t.Fatalf("metered = %q, %v; want auto", got, err)
	}
	writeConfig(t, "metered = \"yes\"\n")
	if got, err := config.Metered(); err != nil || got != "yes" {
		t.Fatalf("metered = %q, %v; want yes", got, err)
	}
	t.Setenv(config.MeteredEnv, "No")
	if got, err := config.Metered(); err != nil || got != "no" {
		t.Fatalf("MW_METERED=No gave %q, %v; want no", got, err)
	}
	t.Setenv(config.MeteredEnv, "maybe")
	if _, err := config.Metered(); err == nil || !strings.Contains(err.Error(), "auto, yes or no") {
		t.Fatalf("metered = maybe gave %v, want a refusal naming auto, yes and no", err)
	}
}

func TestHeavyNetNamesTheRigsThatInstallDependencies(t *testing.T) {
	writeConfig(t, "[heavy_net]\npostern = true\ncairn = true\nmillwright = false\n")
	heavy, err := config.HeavyNet()
	if err != nil {
		t.Fatalf("reading heavy_net: %v", err)
	}
	if !heavy["postern"] || !heavy["cairn"] || heavy["millwright"] || heavy["argus"] {
		t.Fatalf("heavy_net read as %+v", heavy)
	}

	writeConfig(t, vpsConfig)
	if heavy, err := config.HeavyNet(); err != nil || len(heavy) != 0 {
		t.Fatalf("no table read as %+v, %v; want none and no error", heavy, err)
	}

	writeConfig(t, "[heavy_net]\npostern = sometimes\n")
	if _, err := config.HeavyNet(); err == nil || !strings.Contains(err.Error(), "postern") {
		t.Fatalf("a value that is not a bool gave %v, want an error naming the rig", err)
	}
}

func TestABackendTableMayNameTheVPSStandbyAndMustSetItWhole(t *testing.T) {
	base := `[rigs]
postern = "/home/j/postern"

[backend.postern]
build = "go build -o {out} ./cmd/postern"
stage = "/s"
live = "/l"
service = "u"
health = "http://h"
vps_host = "vps"
vps_stage = "/var/lib/postern"
vps_live = "/usr/local/bin/postern"
vps_service = "postern"
vps_health = "http://vps.mw:8787/healthz"
`
	writeConfig(t, base)
	backends, err := config.Backends()
	got := backends["postern"]
	if err != nil || got.VPSHost != "vps" || got.VPSStage != "/var/lib/postern" || got.VPSLive != "/usr/local/bin/postern" ||
		got.VPSService != "postern" || got.VPSHealth != "http://vps.mw:8787/healthz" {
		t.Fatalf("expected the standby read back, got %+v, %v", got, err)
	}
	for name, c := range map[string]struct{ from, to, want string }{
		"no vps_service": {"vps_service = \"postern\"\n", "", "no vps_service"},
		"no vps_health":  {"vps_health = \"http://vps.mw:8787/healthz\"\n", "", "no vps_health"},
		"relative stage": {"vps_stage = \"/var/lib/postern\"", "vps_stage = \"stage\"", "full path"},
	} {
		writeConfig(t, strings.Replace(base, c.from, c.to, 1))
		if _, err := config.Backends(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: expected a refusal naming %q, got %v", name, c.want, err)
		}
	}
}

func TestScorersDefaultToTheLocalEngineAtItsPort(t *testing.T) {
	writeConfig(t, "")
	s, err := config.Scorers()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.Engines, ",") != "local" || s.LocalURL != "http://127.0.0.1:8765" || s.AzureKeyFile != "" || s.AzureRegion != "" {
		t.Fatalf("unexpected defaults %+v", s)
	}
}

func TestScorersAreReadFromTheirTable(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n\n[scorers]\nengines = [\"local\", \"azure\"]\nlocal_url = \"http://10.0.0.5:9000/\"\nazure_key_file = \"/keys/azure.key\"\nazure_region = \"westus2\"\n")
	s, err := config.Scorers()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.Engines, ",") != "local,azure" || s.LocalURL != "http://10.0.0.5:9000" ||
		s.AzureKeyFile != "/keys/azure.key" || s.AzureRegion != "westus2" {
		t.Fatalf("unexpected settings %+v", s)
	}
}

func TestScorersAzureKeyFileMustBeAFullPath(t *testing.T) {
	writeConfig(t, "[scorers]\nazure_key_file = \"azure.key\"\n")
	if _, err := config.Scorers(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a refusal naming a full path, got %v", err)
	}
}

func TestScorersLocalURLMustBeAnHTTPAddress(t *testing.T) {
	writeConfig(t, "[scorers]\nlocal_url = \"127.0.0.1:8765\"\n")
	if _, err := config.Scorers(); err == nil || !strings.Contains(err.Error(), "local_url") {
		t.Fatalf("expected a refusal naming local_url, got %v", err)
	}
}

func TestBuilderNiceIsTenUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, vpsConfig)
	t.Setenv(config.BuilderNiceEnv, "")
	if got, err := config.BuilderNice(); err != nil || got != 10 {
		t.Fatalf("builder_nice = %d, %v; want 10", got, err)
	}
	writeConfig(t, "builder_nice = 5\n")
	if got, err := config.BuilderNice(); err != nil || got != 5 {
		t.Fatalf("builder_nice = %d, %v; want 5", got, err)
	}
	writeConfig(t, "builder_nice = 0\n")
	if got, err := config.BuilderNice(); err != nil || got != 0 {
		t.Fatalf("builder_nice = 0 gave %d, %v; want 0 (off)", got, err)
	}
	t.Setenv(config.BuilderNiceEnv, "15")
	if got, err := config.BuilderNice(); err != nil || got != 15 {
		t.Fatalf("MW_BUILDER_NICE=15 gave %d, %v; want 15", got, err)
	}
}

func TestBuilderNiceRefusesWhatNiceCannotTake(t *testing.T) {
	t.Setenv(config.BuilderNiceEnv, "")
	for _, bad := range []string{"-5", "20", "lots", "1.5"} {
		writeConfig(t, "builder_nice = "+bad+"\n")
		if _, err := config.BuilderNice(); err == nil || !strings.Contains(err.Error(), "builder_nice") {
			t.Errorf("builder_nice = %s gave %v, want a refusal naming builder_nice", bad, err)
		}
	}
}

func TestAgeKeyFileDefaultsUnderTheHomeAndIsRead(t *testing.T) {
	home := writeConfig(t, "")
	t.Setenv("MW_AGE_KEY_FILE", "")
	if key, err := config.AgeKeyFile(); err != nil || key != filepath.Join(home, ".config", "mw", "age.key") {
		t.Fatalf("expected ~/.config/mw/age.key, got %q %v", key, err)
	}
	writeConfig(t, "age_key_file = \"/keys/age.key\"\n")
	if key, err := config.AgeKeyFile(); err != nil || key != "/keys/age.key" {
		t.Fatalf("expected the config's key file, got %q %v", key, err)
	}
	t.Setenv("MW_AGE_KEY_FILE", "/env/age.key")
	if key, _ := config.AgeKeyFile(); key != "/env/age.key" {
		t.Fatalf("expected the environment ahead of the file, got %q", key)
	}
}

func TestAgeKeyFileMustBeAFullPath(t *testing.T) {
	writeConfig(t, "age_key_file = \"age.key\"\n")
	t.Setenv("MW_AGE_KEY_FILE", "")
	if _, err := config.AgeKeyFile(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative key file refused, got %v", err)
	}
}

func TestTesterReadsTheTrialAndRefusesAHalfSetTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n\n[tester]\nrigs = [\"lampas\"]\nuntil = \"2026-10-16T20:00:00Z\"  # a week from the landing\n")
	tester, err := config.Tester()
	if err != nil {
		t.Fatalf("reading [tester]: %v", err)
	}
	want := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	if len(tester.Rigs) != 1 || tester.Rigs[0] != "lampas" || !tester.Until.Equal(want) ||
		tester.Model != config.DefaultTesterModel || tester.Effort != config.DefaultTesterEffort {
		t.Errorf("expected lampas until %s on sonnet/high, got %+v", want, tester)
	}

	writeConfig(t, "host = \"laptop\"\n")
	if tester, err := config.Tester(); err != nil || len(tester.Rigs) != 0 || !tester.Until.IsZero() {
		t.Errorf("expected no table to be no trial, got %+v, %v", tester, err)
	}

	for _, table := range []string{
		"[tester]\nuntil = \"2026-10-16T20:00:00Z\"\n",
		"[tester]\nrigs = [\"lampas\"]\n",
		"[tester]\nrigs = [\"lampas\"]\nuntil = \"next friday\"\n",
	} {
		writeConfig(t, table)
		if _, err := config.Tester(); err == nil {
			t.Errorf("expected %q to be refused", table)
		}
	}
}

// With no [dispatch] table a host needs a core's worth of load and 2 GB.
func TestRoomDefaults(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Room()
	if err != nil {
		t.Fatal(err)
	}
	if got.LoadPerCore != 1.0 || got.MinFreeMB != 2048 {
		t.Fatalf("expected 1.0 a core and 2048 MB, got %+v", got)
	}
}

func TestRoomIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "[dispatch]\nroom_load_per_core = 0.75\nroom_min_free_mb = 4096\n")
	got, err := config.Room()
	if err != nil {
		t.Fatal(err)
	}
	if got.LoadPerCore != 0.75 || got.MinFreeMB != 4096 {
		t.Fatalf("expected 0.75 a core and 4096 MB, got %+v", got)
	}
	for _, bad := range []string{"room_load_per_core = 0\n", "room_load_per_core = lots\n", "room_min_free_mb = 0\n", "room_min_free_mb = 1.5\n"} {
		writeConfig(t, "[dispatch]\n"+bad)
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "room_") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

// mw-gq6.1381: the Windows drive's floor is 15 GB (10 before mw-gq6.1428) until
// the table says another, and 0 turns the guard off.
func TestMinDriveFreeGBIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	if got, err := config.Room(); err != nil || got.MinDriveFreeGB != 15 {
		t.Fatalf("expected 15 GB by default, got %+v, %v", got, err)
	}
	for said, want := range map[string]int64{"20": 20, "0": 0} {
		writeConfig(t, "[dispatch]\nmin_drive_free_gb = "+said+"\n")
		if got, err := config.Room(); err != nil || got.MinDriveFreeGB != want {
			t.Errorf("min_drive_free_gb = %s: got %+v, %v, want %d", said, got, err, want)
		}
	}
	for _, bad := range []string{"min_drive_free_gb = -1\n", "min_drive_free_gb = lots\n", "min_drive_free_gb = 1.5\n"} {
		writeConfig(t, "[dispatch]\n"+bad)
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "min_drive_free_gb") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

// mw-gq6.2136: a batch waits 20 minutes for room for its fixer until the table
// says another; 0 is one look.
func TestBatchFixerRoomWaitMinutesIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	if got, err := config.Room(); err != nil || got.BatchFixerRoomWaitMinutes != 20 {
		t.Fatalf("expected 20 minutes by default, got %+v, %v", got, err)
	}
	for said, want := range map[string]int{"45": 45, "0": 0} {
		writeConfig(t, "[dispatch]\nbatch_fixer_room_wait_minutes = "+said+"\n")
		if got, err := config.Room(); err != nil || got.BatchFixerRoomWaitMinutes != want {
			t.Errorf("batch_fixer_room_wait_minutes = %s: got %+v, %v, want %d", said, got, err, want)
		}
	}
	for _, bad := range []string{"-1", "lots", "1.5"} {
		writeConfig(t, "[dispatch]\nbatch_fixer_room_wait_minutes = "+bad+"\n")
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "batch_fixer_room_wait_minutes") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

func TestGristRoomIsReadFromTheDispatchTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Room()
	if err != nil {
		t.Fatal(err)
	}
	if got.GristCap != 0 || got.GristRecentSeconds != 600 || got.GristSlowFactor != 1.5 {
		t.Fatalf("expected the cap left to the host's less 2, 600 s and 1.5, got %+v", got)
	}
	writeConfig(t, "[dispatch]\ngrist_cap = 3\ngrist_recent_s = 300\ngrist_slow_factor = 2\n")
	if got, err = config.Room(); err != nil || got.GristCap != 3 || got.GristRecentSeconds != 300 || got.GristSlowFactor != 2 {
		t.Fatalf("expected 3, 300 s and 2, got %+v, %v", got, err)
	}
	for _, bad := range []string{"grist_cap = 0\n", "grist_cap = many\n", "grist_recent_s = -5\n", "grist_slow_factor = 1\n", "grist_slow_factor = fast\n"} {
		writeConfig(t, "[dispatch]\n"+bad)
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "grist_") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

// Measured makes took 24 to 61 minutes (median about 45), so a make is slow
// only past 75 (mw-gq6.1148).
func TestCloudSlowMakeMinutesDefaultsToSeventyFive(t *testing.T) {
	writeConfig(t, "[cloud]\ncommand = \"/x/vultr-boost\"\n")
	got, ok, err := config.Cloud()
	if err != nil || !ok || got.SlowMakeMinutes != 75 || config.DefaultCloudSlowMakeMinutes != 75 {
		t.Errorf("expected a config with no slow_make_minutes to read 75, got %+v, %v, %v", got, ok, err)
	}
}

// The config's default for up_minutes fills the make's deadline whenever [cloud]
// does not name it, so it must outlast the slowest restore of the 350 GiB
// snapshot seen (mw-gq6.1847); it is the same two restores the code's own
// DefaultCloudUp is.
func TestTheCloudDefaultUpMinutesIsLongerThanTheSlowestRestoreSeen(t *testing.T) {
	deadline := time.Duration(config.DefaultCloudUpMinutes) * time.Minute
	if deadline <= application.SlowestCloudRestoreSeen {
		t.Errorf("DefaultCloudUpMinutes is %d minutes, not past the slowest restore seen, %s", config.DefaultCloudUpMinutes, application.SlowestCloudRestoreSeen)
	}
	if deadline != application.DefaultCloudUp {
		t.Errorf("DefaultCloudUpMinutes is %d minutes, but the code's DefaultCloudUp is %s", config.DefaultCloudUpMinutes, application.DefaultCloudUp)
	}
	writeConfig(t, "[cloud]\ncommand = \"/x/vultr-boost\"\n")
	got, ok, err := config.Cloud()
	if err != nil || !ok || got.UpMinutes != config.DefaultCloudUpMinutes {
		t.Errorf("expected a config with no up_minutes to read %d, got %+v, %v, %v", config.DefaultCloudUpMinutes, got, ok, err)
	}
}

func TestCloudReadsTheTableWithItsDefaultsAndRefusesABadOne(t *testing.T) {
	writeConfig(t, "host = \"desktop\"\n\n[rigs]\nmillwright = \"/home/m/millwright\"\n\n[cloud]\nsnapshot = \"snap-1\"  # made by contrib/vultr-boost snapshot\nmonthly_cap_usd = 40.5\n\n[cloud.caps]\ndesktop = 2\nlaptop = 1\n")
	cloud, ok, err := config.Cloud()
	if err != nil || !ok {
		t.Fatalf("reading [cloud]: %v, %v", ok, err)
	}
	if cloud.Provider != "vultr" || cloud.MaxBoxes != 2 || cloud.MonthlyCapUSD != 40.5 || cloud.IdleMinutes != 30 ||
		cloud.HourlyUSD != config.DefaultCloudHourlyUSD || cloud.BoxCap != 2 || cloud.UpMinutes != 120 || cloud.SlowMakeMinutes != 75 || cloud.NoDispatchMinutes != 30 || cloud.Snapshot != "snap-1" ||
		cloud.Command != "/home/m/millwright/contrib/vultr-boost" || cloud.HostCaps["desktop"] != 2 || cloud.HostCaps["laptop"] != 1 {
		t.Errorf("expected the defaults beside what the table says, got %+v", cloud)
	}

	writeConfig(t, "[cloud]\nup_minutes = 90\ncommand = \"/x/vultr-boost\"\n")
	if got, _, err := config.Cloud(); err != nil || got.UpMinutes != 90 {
		t.Errorf("expected up_minutes = 90 to be read, got %+v, %v", got, err)
	}

	writeConfig(t, "[cloud]\nslow_make_minutes = 20\ncommand = \"/x/vultr-boost\"\n")
	if got, _, err := config.Cloud(); err != nil || got.SlowMakeMinutes != 20 {
		t.Errorf("expected slow_make_minutes = 20 to be read, got %+v, %v", got, err)
	}

	writeConfig(t, "[cloud]\nno_dispatch_minutes = 45\ncommand = \"/x/vultr-boost\"\n")
	if got, _, err := config.Cloud(); err != nil || got.NoDispatchMinutes != 45 {
		t.Errorf("expected no_dispatch_minutes = 45 to be read, got %+v, %v", got, err)
	}

	writeConfig(t, "host = \"desktop\"\n")
	if _, ok, err := config.Cloud(); ok || err != nil {
		t.Errorf("expected no table to be no cloud, got %v, %v", ok, err)
	}

	for _, table := range []string{
		"[cloud]\nprovider = \"aws\"\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\nmonthly_cap_usd = 0\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\nidle_minutes = \"soon\"\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\nmax_boxes = -1\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\nup_minutes = 0\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\nup_minutes = \"long\"\ncommand = \"/x/vultr-boost\"\n",
		"[cloud]\ncommand = \"contrib/vultr-boost\"\n",
		"[cloud]\nmax_boxes = 1\n",
	} {
		writeConfig(t, table)
		if _, _, err := config.Cloud(); err == nil {
			t.Errorf("expected %q to be refused", table)
		}
	}
}

func TestBenchmarkIsReadFromTheTableAndLeavesTheRestZero(t *testing.T) {
	writeConfig(t, "host = \"desktop\"\n")
	if got, err := config.Benchmark(); err != nil || got != (config.BenchmarkSettings{}) {
		t.Fatalf("expected zero settings, which read as the defaults, got %+v, %v", got, err)
	}

	writeConfig(t, "[benchmark]\nusual_gates = 7\npar_window = 12\npar_min = 3\ncalibration_window = 40\nerror_flag_percent = 25.5\nover_par_factor = 3\n")
	got, err := config.Benchmark()
	if err != nil {
		t.Fatal(err)
	}
	want := config.BenchmarkSettings{UsualGates: 7, ParWindow: 12, ParMin: 3, CalibrationWindow: 40, ErrorFlagPercent: 25.5, OverParFactor: 3}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}

	for _, bad := range []string{"usual_gates = 0\n", "par_window = many\n", "par_min = 1.5\n", "calibration_window = -1\n", "error_flag_percent = 0\n", "over_par_factor = lots\n"} {
		writeConfig(t, "[benchmark]\n"+bad)
		key, _, _ := strings.Cut(bad, " ")
		if _, err := config.Benchmark(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

func TestPosternVerifyDaysIsFourUntilThePosternTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	days, err := config.PosternVerifyDays()
	if err != nil || days != 4 {
		t.Fatalf("expected 4 days by default, got %d: %v", days, err)
	}

	writeConfig(t, "[postern]\nverify_days = 2\n")
	if days, err = config.PosternVerifyDays(); err != nil || days != 2 {
		t.Fatalf("expected the [postern] table's 2 days, got %d: %v", days, err)
	}
}

func TestPosternVerifyDaysRefusesWhatIsNotAWholeNumberOfDays(t *testing.T) {
	for _, bad := range []string{"0", "-1", "soon", "1.5"} {
		writeConfig(t, "[postern]\nverify_days = "+bad+"\n")
		if _, err := config.PosternVerifyDays(); err == nil || !strings.Contains(err.Error(), "verify_days") {
			t.Errorf("expected verify_days = %s to be refused, naming the key, got %v", bad, err)
		}
	}
}

func TestBuilderJobsIsUnsetUntilAHostSaysOtherwise(t *testing.T) {
	t.Setenv(config.BuilderJobsEnv, "")
	writeConfig(t, "cap = 4\n")
	if got, err := config.BuilderJobs(); err != nil || got != 0 {
		t.Fatalf("builder_jobs = %d, %v; want 0 (no limit)", got, err)
	}
	writeConfig(t, "builder_jobs = 6\n")
	if got, err := config.BuilderJobs(); err != nil || got != 6 {
		t.Fatalf("builder_jobs = %d, %v; want 6", got, err)
	}
	t.Setenv(config.BuilderJobsEnv, "2")
	if got, err := config.BuilderJobs(); err != nil || got != 2 {
		t.Fatalf("MW_BUILDER_JOBS=2 gave %d, %v; want 2", got, err)
	}
}

func TestBuilderTestRunsIsUnsetUntilAHostSaysOtherwise(t *testing.T) {
	t.Setenv(config.BuilderTestRunsEnv, "")
	writeConfig(t, "cap = 4\n")
	if got, err := config.BuilderTestRuns(); err != nil || got != 0 {
		t.Fatalf("builder_test_runs = %d, %v; want 0 (no limit)", got, err)
	}
	writeConfig(t, "builder_test_runs = 3\n")
	if got, err := config.BuilderTestRuns(); err != nil || got != 3 {
		t.Fatalf("builder_test_runs = %d, %v; want 3", got, err)
	}
	writeConfig(t, "builder_test_runs = 0\n")
	if got, err := config.BuilderTestRuns(); err != nil || got != 0 {
		t.Fatalf("builder_test_runs = 0 gave %d, %v; want 0 (no limit)", got, err)
	}
	t.Setenv(config.BuilderTestRunsEnv, "2")
	if got, err := config.BuilderTestRuns(); err != nil || got != 2 {
		t.Fatalf("MW_BUILDER_TEST_RUNS=2 gave %d, %v; want 2", got, err)
	}
}

func TestBuilderTestRunsRefusesWhatIsNotACount(t *testing.T) {
	t.Setenv(config.BuilderTestRunsEnv, "")
	for _, bad := range []string{"-1", "two", "1.5"} {
		writeConfig(t, "builder_test_runs = "+bad+"\n")
		if _, err := config.BuilderTestRuns(); err == nil || !strings.Contains(err.Error(), "builder_test_runs") {
			t.Errorf("builder_test_runs = %s gave %v, want a refusal naming builder_test_runs", bad, err)
		}
	}
}

func TestBuilderJobsRefusesWhatCapsNothing(t *testing.T) {
	t.Setenv(config.BuilderJobsEnv, "")
	for _, bad := range []string{"0", "-1", "two", "1.5"} {
		writeConfig(t, "builder_jobs = "+bad+"\n")
		if _, err := config.BuilderJobs(); err == nil || !strings.Contains(err.Error(), "builder_jobs") {
			t.Errorf("builder_jobs = %s gave %v, want a refusal naming builder_jobs", bad, err)
		}
	}
}

// The contribute-back review is filed from the 1st unless the table names a day.
func TestEventsContributeBackDayDefaultsToTheFirstAndIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Events()
	if err != nil || got.ContributeBackDay != 1 {
		t.Fatalf("expected 1, got %d: %v", got.ContributeBackDay, err)
	}
	for said, want := range map[string]int{"contribute_back_day = 1": 1, "contribute_back_day = 15": 15, "contribute_back_day = \"28\"": 28} {
		writeConfig(t, "[events]\n"+said+"\n")
		if got, err = config.Events(); err != nil || got.ContributeBackDay != want {
			t.Errorf("%s: expected %d, got %d: %v", said, want, got.ContributeBackDay, err)
		}
	}
}

func TestEventsContributeBackDayThatIsNotADayOfEveryMonthIsRefused(t *testing.T) {
	for _, bad := range []string{"contribute_back_day = 0", "contribute_back_day = 29", "contribute_back_day = -1", "contribute_back_day = first"} {
		writeConfig(t, "[events]\n"+bad+"\n")
		if _, err := config.Events(); err == nil || !strings.Contains(err.Error(), "contribute_back_day") {
			t.Errorf("expected %q refused naming contribute_back_day, got %v", bad, err)
		}
	}
}

// The epic branches are levelled each day unless the table turns it off (mw-svhwiaj.12).
func TestEventsEpicLevelIsOnUntilTheTableTurnsItOff(t *testing.T) {
	for said, want := range map[string]bool{"": true, "epic_level = true": true, "epic_level = false": false} {
		writeConfig(t, "[events]\n"+said+"\n")
		if got, err := config.EpicLevel(); err != nil || got != want {
			t.Errorf("%q: expected %v, got %v: %v", said, want, got, err)
		}
	}
	writeConfig(t, "[events]\nepic_level = 0.5\n")
	if _, err := config.EpicLevel(); err == nil || !strings.Contains(err.Error(), "epic_level") {
		t.Errorf("expected a refusal naming epic_level, got %v", err)
	}
}

func TestSeatHandoffsListTheDeputyAndMillhandAt200000UntilTheConfigSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	got, err := config.SeatHandoffs()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["deputy"] != 200000 || got["millhand"] != 200000 {
		t.Fatalf("expected the Deputy and the Millhand at 200000, got %v", got)
	}
}

func TestSeatHandoffsTakeAnySeatTheConfigListsAndLetItChangeOrUnlistTheDefaults(t *testing.T) {
	writeConfig(t, "handoff_at = 180000\n\n[seats.scribe]\nhandoff_at = 50000\n\n[seats.deputy]\nhandoff_at = 150000 # earlier\n\n[seats.millhand]\nhandoff_at = 0\n\n[rigs]\nx = \"/x\"\n")
	got, err := config.SeatHandoffs()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["scribe"] != 50000 || got["deputy"] != 150000 {
		t.Fatalf("expected scribe at 50000 and the deputy at 150000, with the millhand unlisted, got %v", got)
	}
}

func TestSeatHandoffsRefuseAValueThatIsNotANumber(t *testing.T) {
	writeConfig(t, "[seats.scribe]\nhandoff_at = \"soon\"\n")
	if _, err := config.SeatHandoffs(); err == nil || !strings.Contains(err.Error(), "scribe") {
		t.Fatalf("expected an error naming the seat, got %v", err)
	}
}

// next.max_turns (mw-1ljpo9.6) caps a Builder's session: 120 turns until the
// [next] table says otherwise, and 0 sets no cap, the rollback.
func TestNextMaxTurnsIs120UntilTheNextTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"vps\"\nmax_turns = 7\n")
	turns, err := config.NextMaxTurns()
	if err != nil {
		t.Fatalf("reading next.max_turns: %v", err)
	}
	if turns != 120 || config.DefaultNextMaxTurns != 120 {
		t.Fatalf("expected the default 120, not a root-table key, got %d", turns)
	}

	writeConfig(t, "[next]\nmax_turns = 160\n")
	if turns, err = config.NextMaxTurns(); err != nil || turns != 160 {
		t.Fatalf("expected the [next] table's 160, got %d: %v", turns, err)
	}

	writeConfig(t, "[next]\nmax_turns = 0\n")
	if turns, err = config.NextMaxTurns(); err != nil || turns != 0 {
		t.Fatalf("expected 0 to read back as no cap, got %d: %v", turns, err)
	}
}

// mw-gq6.852: a host that says next.max_turns makes it the ceiling of every
// size's cap; one that says nothing leaves each size its own.
func TestNextMaxTurnsSaidTellsAHostThatSetItFromOneThatDidNot(t *testing.T) {
	writeConfig(t, "[next]\nretry_from_branch = true\n")
	if turns, said, err := config.NextMaxTurnsSaid(); err != nil || said || turns != 120 {
		t.Fatalf("expected the default 120 unsaid, got %d, %v: %v", turns, said, err)
	}
	writeConfig(t, "[next]\nmax_turns = 90\n")
	if turns, said, err := config.NextMaxTurnsSaid(); err != nil || !said || turns != 90 {
		t.Fatalf("expected 90 said, got %d, %v: %v", turns, said, err)
	}
	writeConfig(t, "[next]\nmax_turns = 0\n")
	if turns, said, err := config.NextMaxTurnsSaid(); err != nil || !said || turns != 0 {
		t.Fatalf("expected 0 said, got %d, %v: %v", turns, said, err)
	}
}

// next.retry_from_branch (mw-1ljpo9.7) is on until the [next] table turns it
// off, the rollback; anything but true or false is refused.
func TestNextRetryFromBranchIsOnUntilTheNextTableTurnsItOff(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nretry_from_branch = false\n")
	if on, err := config.NextRetryFromBranch(); err != nil || !on {
		t.Fatalf("expected the default on, not a root-table key, got %v: %v", on, err)
	}
	writeConfig(t, "[next]\nretry_from_branch = false\n")
	if on, err := config.NextRetryFromBranch(); err != nil || on {
		t.Fatalf("expected the [next] table's false, got %v: %v", on, err)
	}
	writeConfig(t, "[next]\nretry_from_branch = \"sometimes\"\n")
	if _, err := config.NextRetryFromBranch(); err == nil {
		t.Fatalf("expected retry_from_branch = \"sometimes\" to be refused")
	}
}

// sync.beads_squash (mw-gq6.504) is off until the [sync] table turns it on: a
// squash cannot be undone, so nothing but an explicit true switches it on.
func TestSyncBeadsSquashIsOffUntilTheSyncTableTurnsItOn(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	if on, err := config.SyncBeadsSquash(); err != nil || on {
		t.Fatalf("expected the default off, got %v: %v", on, err)
	}
	writeConfig(t, "vault = \"/v\"\nbeads_squash = true\n")
	if on, err := config.SyncBeadsSquash(); err != nil || on {
		t.Fatalf("expected a root-table key to leave it off, got %v: %v", on, err)
	}
	writeConfig(t, "[sync]\nbeads_squash = true\n")
	if on, err := config.SyncBeadsSquash(); err != nil || !on {
		t.Fatalf("expected the [sync] table's true, got %v: %v", on, err)
	}
	writeConfig(t, "[sync]\nbeads_squash = \"sometimes\"\n")
	if _, err := config.SyncBeadsSquash(); err == nil {
		t.Fatalf("expected beads_squash = \"sometimes\" to be refused")
	}
}

func TestNextMaxTurnsRefusesWhatIsNotAWholeNumber(t *testing.T) {
	for _, bad := range []string{"-1", "\"lots\""} {
		writeConfig(t, "[next]\nmax_turns = "+bad+"\n")
		if _, err := config.NextMaxTurns(); err == nil {
			t.Errorf("expected next.max_turns = %s to be refused", bad)
		}
	}
}

// [todo] (mw-ht6gsw.2): mw todo rank runs on sonnet at medium in the
// Governor's zone until the table says otherwise; a tz that is no zone is
// refused.
func TestTodoRanksOnSonnetAtMediumUntilTheTodoTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nrank_model = \"opus\"\n")
	todo, err := config.Todo()
	if err != nil {
		t.Fatalf("reading [todo]: %v", err)
	}
	if todo.RankModel != "sonnet" || todo.RankEffort != "medium" || todo.Zone.String() != "America/New_York" {
		t.Fatalf("expected the defaults sonnet, medium and America/New_York, not a root-table key, got %+v", todo)
	}

	writeConfig(t, "[todo]\nrank_model = \"haiku\"\nrank_effort = \"low\"\ntz = \"Europe/London\"\n")
	if todo, err = config.Todo(); err != nil || todo.RankModel != "haiku" || todo.RankEffort != "low" || todo.Zone.String() != "Europe/London" {
		t.Fatalf("expected the [todo] table's haiku, low and Europe/London, got %+v: %v", todo, err)
	}

	writeConfig(t, "[todo]\ntz = \"Mars/Olympus\"\n")
	if _, err := config.Todo(); err == nil || !strings.Contains(err.Error(), "Mars/Olympus") {
		t.Fatalf("expected tz = \"Mars/Olympus\" refused, naming it, got %v", err)
	}
}

// [todo] rank_hour and week_start (mw-ht6gsw.3): the nightly pass is due from
// 07:00 UTC and the weekly Let go card is posted on Monday until the table says
// otherwise; an hour outside 0 to 23 and a day that is no weekday are refused.
func TestTodoRanksAtSevenAndWeeksBeginOnMondayUntilTheTodoTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	todo, err := config.Todo()
	if err != nil || todo.RankHour != 7 || todo.WeekStart != time.Monday {
		t.Fatalf("expected rank_hour 7 and week_start monday, got %+v: %v", todo, err)
	}

	writeConfig(t, "[todo]\nrank_hour = 0\nweek_start = \"Sunday\"\n")
	if todo, err = config.Todo(); err != nil || todo.RankHour != 0 || todo.WeekStart != time.Sunday {
		t.Fatalf("expected the [todo] table's hour 0 and sunday, got %+v: %v", todo, err)
	}

	for _, bad := range []string{"rank_hour = 24", "rank_hour = \"soon\"", "week_start = \"someday\""} {
		writeConfig(t, "[todo]\n"+bad+"\n")
		if _, err := config.Todo(); err == nil || !strings.Contains(err.Error(), strings.Split(bad, " = ")[0]) {
			t.Fatalf("expected %q refused, naming the key, got %v", bad, err)
		}
	}
}

// [factory] invest_share (mw-2zh33g.15) is the share of landings meant to be
// investments: one in three until the config says otherwise, and mw config set
// changes it.
func TestFactoryInvestShareIsOneInThreeUntilConfigSetChangesIt(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\ninvest_share = 0.5\n")
	if share, err := config.FactoryInvestShare(); err != nil || share != 0.33 {
		t.Fatalf("expected the default 0.33, not a root-table key, got %v: %v", share, err)
	}
	path, err := config.FilePath()
	if err != nil {
		t.Fatal(err)
	}
	set := application.ConfigSet{File: configfile.New(path), Out: io.Discard, Now: func() time.Time { return time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC) }}
	if err := set.Run(context.Background(), "factory.invest_share", "0.2", false); err != nil {
		t.Fatalf("mw config set factory.invest_share 0.2: %v", err)
	}
	if share, err := config.FactoryInvestShare(); err != nil || share != 0.2 {
		t.Fatalf("expected the share mw config set wrote, 0.2, got %v: %v", share, err)
	}
	for _, bad := range []string{"0", "1.5", "-0.2", "\"lots\""} {
		writeConfig(t, "[factory]\ninvest_share = "+bad+"\n")
		if _, err := config.FactoryInvestShare(); err == nil {
			t.Errorf("expected factory.invest_share = %s to be refused", bad)
		}
	}
}

// [report] parent_hour and name (mw-9rp4hu.22) say when a member's parent's note
// goes out and who it is about: 7 local and nobody until the table says.
func TestReportParentIsSevenLocalUntilTheTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nparent_hour = 9\n")
	if name, hour, err := config.ReportParent(); err != nil || name != "" || hour != 7 {
		t.Fatalf("expected the default 7 and no name, not a root-table key, got %q, %d: %v", name, hour, err)
	}
	writeConfig(t, "[report]\nname = \"Luke\"\nparent_hour = 6\n")
	if name, hour, err := config.ReportParent(); err != nil || name != "Luke" || hour != 6 {
		t.Fatalf("expected the table's Luke at 6, got %q, %d: %v", name, hour, err)
	}
	for _, bad := range []string{"24", "-1", "\"early\""} {
		writeConfig(t, "[report]\nparent_hour = "+bad+"\n")
		if _, _, err := config.ReportParent(); err == nil || !strings.Contains(err.Error(), "parent_hour") {
			t.Errorf("expected parent_hour = %s refused naming the key, got %v", bad, err)
		}
	}
}

// [factory] invest_share_min and invest_share_max (mw-gordcw.3) bound the
// investment share: a tenth and a third until the table says otherwise, min
// below max, and mw config set refuses a share outside them.
func TestFactoryInvestShareBoundsAreTenAndThirtyThreePercentUntilTheTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	if min, max, err := config.FactoryInvestShareBounds(); err != nil || min != 0.10 || max != 0.33 {
		t.Fatalf("expected the defaults 0.10 and 0.33, got %v and %v: %v", min, max, err)
	}
	writeConfig(t, "[factory]\ninvest_share_min = 0.05\ninvest_share_max = 0.5\n")
	if min, max, err := config.FactoryInvestShareBounds(); err != nil || min != 0.05 || max != 0.5 {
		t.Fatalf("expected the table's 0.05 and 0.5, got %v and %v: %v", min, max, err)
	}
	writeConfig(t, "[factory]\ninvest_share_min = 0.4\ninvest_share_max = 0.3\n")
	_, _, err := config.FactoryInvestShareBounds()
	if err == nil || !strings.Contains(err.Error(), "invest_share_min") || !strings.Contains(err.Error(), "invest_share_max") {
		t.Fatalf("expected min 0.4 over max 0.3 refused naming both keys, got %v", err)
	}
}

func TestConfigSetRefusesAnInvestShareOutsideTheBoundsNamingThem(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	path, err := config.FilePath()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	set := application.ConfigSet{File: configfile.New(path), Out: &out, Now: func() time.Time { return time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC) }}
	err = set.Run(context.Background(), "factory.invest_share", "0.5", false)
	if err == nil || !strings.Contains(err.Error(), "invest_share_min 0.1") || !strings.Contains(err.Error(), "invest_share_max 0.33") {
		t.Fatalf("expected 0.5 refused naming both bounds, got %v", err)
	}
	if _, _, err := config.FactoryInvestShareBounds(); err != nil {
		t.Fatal(err)
	}
	if share, _ := config.FactoryInvestShare(); share != 0.33 {
		t.Fatalf("a refused set changed the share to %v", share)
	}
	if err := set.Run(context.Background(), "factory.invest_share", "0.2", false); err != nil {
		t.Fatalf("mw config set factory.invest_share 0.2: %v", err)
	}
	if share, err := config.FactoryInvestShare(); err != nil || share != 0.2 {
		t.Fatalf("expected 0.2, got %v: %v", share, err)
	}
	if err := set.Run(context.Background(), "factory.invest_share_max", "0.15", false); err != nil {
		t.Fatalf("a ceiling under the share is the bounds' business, not a refusal: %v", err)
	}
	if err := set.Run(context.Background(), "factory.invest_share_min", "0.2", false); err == nil || !strings.Contains(err.Error(), "invest_share_max") {
		t.Fatalf("expected min 0.2 over max 0.15 refused naming both keys, got %v", err)
	}
}

// A test part named with a space or a slash ("vitest 1/6") is a quoted key of
// its table, and mw config set and mw config get take it quoted, as TOML does
// (mw-gq6.1393); every other byte of the file stays as it was.
func TestConfigSetAQuotedDottedKeySegmentKeepsEveryOtherByte(t *testing.T) {
	const before = "# my config\nvault = \"/v\"\n\n[test_parts.lampas]\ninstall = \"npm ci\" # first\n\"vitest build\" = \"npm run build\"  # the gate\n\n[cap]\nx = 1\n"
	writeConfig(t, before)
	path, err := config.FilePath()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	set := application.ConfigSet{File: configfile.New(path), Out: &out, Now: func() time.Time { return time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC) }}
	if err := set.Run(context.Background(), `test_parts.lampas."vitest build"`, "npx vite build", false); err != nil {
		t.Fatalf("mw config set on a quoted key: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, `"npm run build"`, `"npx vite build"`, 1)
	if string(got) != want {
		t.Fatalf("expected only the one value changed:\n%s\ngot:\n%s", want, got)
	}

	var read strings.Builder
	get := application.ConfigGet{File: configfile.New(path), Out: &read}
	if err := get.Run(context.Background(), `test_parts.lampas."vitest build"`); err != nil || read.String() != "npx vite build\n" {
		t.Fatalf("mw config get on a quoted key: %q, %v", read.String(), err)
	}

	// A key the file lacks is added quoted, after the table's last key.
	if err := set.Run(context.Background(), `test_parts.lampas."vitest 1/6"`, "npx vitest run --shard 1/6", false); err != nil {
		t.Fatalf("mw config set of a new quoted key: %v", err)
	}
	got, _ = os.ReadFile(path)
	want = strings.Replace(want, "# the gate\n", "# the gate\n\"vitest 1/6\" = \"npx vitest run --shard 1/6\"\n", 1)
	if string(got) != want {
		t.Fatalf("expected the new key quoted:\n%s\ngot:\n%s", want, got)
	}
}

func TestDampersAreReadFromTheTableAndLeaveTheRestZero(t *testing.T) {
	writeConfig(t, "host = \"desktop\"\n")
	if got, err := config.Dampers(); err != nil || got != (config.DampersSettings{}) {
		t.Fatalf("expected zero settings, which read as the defaults, got %+v, %v", got, err)
	}

	writeConfig(t, "[dampers]\nready_p1 = 12\np1_untouched_days = 4\ndemo_waiting_days = 6\ngrilling_days = 9\ntesters_per_rig = 2\nreview_queue = 5\nneeds_you = 40\nready_fixes_per_rig = 7\n")
	got, err := config.Dampers()
	if err != nil {
		t.Fatal(err)
	}
	want := config.DampersSettings{ReadyP1: 12, P1UntouchedDays: 4, DemoWaitingDays: 6, GrillingDays: 9, TestersPerRig: 2, ReviewQueue: 5, NeedsYou: 40, ReadyFixesPerRig: 7}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}

	for _, bad := range []string{"ready_p1 = 0\n", "review_queue = many\n", "grilling_days = -1\n", "needs_you = 0\n", "ready_fixes_per_rig = 0\n"} {
		writeConfig(t, "[dampers]\n"+bad)
		key, _, _ := strings.Cut(bad, " ")
		if _, err := config.Dampers(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

func TestEventsSleepHourDefaultsToHalfPastSevenAndIsReadFromTheTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Events()
	if err != nil || got.SleepHour != 7 || got.SleepMinute != 30 {
		t.Fatalf("expected 07:30, got %02d:%02d: %v", got.SleepHour, got.SleepMinute, err)
	}
	for said, want := range map[string][2]int{
		"sleep_hour = \"06:15\"": {6, 15}, "sleep_hour = 5": {5, 0}, "sleep_hour = \"23:59\"": {23, 59}, "sleep_hour = \"0:00\"": {0, 0},
	} {
		writeConfig(t, "[events]\n"+said+"\n")
		if got, err = config.Events(); err != nil || got.SleepHour != want[0] || got.SleepMinute != want[1] {
			t.Errorf("%s: expected %v, got %02d:%02d: %v", said, want, got.SleepHour, got.SleepMinute, err)
		}
	}
}

func TestEventsSleepHourThatIsNotATimeIsRefused(t *testing.T) {
	for _, bad := range []string{"sleep_hour = 24", "sleep_hour = \"07:60\"", "sleep_hour = late", "sleep_hour = \"7:\""} {
		writeConfig(t, "[events]\n"+bad+"\n")
		if _, err := config.Events(); err == nil || !strings.Contains(err.Error(), "sleep_hour") {
			t.Errorf("expected %q refused naming sleep_hour, got %v", bad, err)
		}
	}
}

func TestSleepNamesTheNightlyAndTheSundayModelAndEffort(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Sleep()
	want := config.SleepSettings{NightlyModel: "opus", NightlyEffort: "medium", SundayModel: "fable", SundayEffort: "xhigh"}
	if err != nil || got != want {
		t.Fatalf("defaults = %+v (%v), want %+v", got, err, want)
	}
	writeConfig(t, "[sleep]\nnightly_model = \"sonnet\"\nnightly_effort = low\nsunday_model = opus\nsunday_effort = \"high\"\n")
	got, err = config.Sleep()
	want = config.SleepSettings{NightlyModel: "sonnet", NightlyEffort: "low", SundayModel: "opus", SundayEffort: "high"}
	if err != nil || got != want {
		t.Fatalf("read = %+v (%v), want %+v", got, err, want)
	}
}

func TestVerifyDefaultsToHaikuMediumAndEightTenths(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Verify()
	want := config.VerifySettings{Model: "haiku", Effort: "medium", Confidence: 0.8, Realtime: true}
	if err != nil || got != want {
		t.Fatalf("defaults = %+v (%v), want %+v", got, err, want)
	}
}

func TestVerifyNamesTheModelTheEffortAndTheConfidence(t *testing.T) {
	writeConfig(t, "[verify]\nmodel = \"sonnet\"\neffort = high\nconfidence = 0.65\n")
	got, err := config.Verify()
	want := config.VerifySettings{Model: "sonnet", Effort: "high", Confidence: 0.65, Realtime: true}
	if err != nil || got != want {
		t.Fatalf("read = %+v (%v), want %+v", got, err, want)
	}
	// each key alone leaves the others at their defaults
	writeConfig(t, "[verify]\nconfidence = 1\n")
	if got, err = config.Verify(); err != nil || got != (config.VerifySettings{Model: "haiku", Effort: "medium", Confidence: 1, Realtime: true}) {
		t.Fatalf("confidence alone = %+v (%v)", got, err)
	}
}

func TestVerifyRealtimeIsOnUntilTheTableSaysFalse(t *testing.T) {
	for said, want := range map[string]bool{"true": true, "false": false, `"false"`: false} {
		writeConfig(t, "[verify]\nrealtime = "+said+"\n")
		got, err := config.Verify()
		if err != nil || got.Realtime != want || got.Model != "haiku" {
			t.Errorf("realtime = %s read %+v (%v), want Realtime %v and the other defaults", said, got, err, want)
		}
	}
	writeConfig(t, "[verify]\nrealtime = sometimes\n")
	if _, err := config.Verify(); err == nil || !strings.Contains(err.Error(), "realtime") {
		t.Errorf("expected a realtime that is not a bool refused naming realtime, got %v", err)
	}
}

func TestVerifyConfidenceThatIsNotAFractionIsRefused(t *testing.T) {
	for _, bad := range []string{"0", "-0.2", "1.5", "high"} {
		writeConfig(t, "[verify]\nconfidence = "+bad+"\n")
		if _, err := config.Verify(); err == nil || !strings.Contains(err.Error(), "confidence") {
			t.Errorf("expected %q refused naming confidence, got %v", bad, err)
		}
	}
}

// The Google OAuth client's JSON lives under the home directory unless config
// or the environment says otherwise, and a path said is a full one; the token
// is always ~/.config/mw/google-token.json, never a setting that could point
// it into the vault.
func TestGoogleClientFileDefaultsUnderTheHomeAndIsRead(t *testing.T) {
	t.Setenv(config.GoogleClientFileEnv, "")
	home := writeConfig(t, "")
	if path, err := config.GoogleClientFile(); err != nil || path != filepath.Join(home, ".config", "mw", "google-client.json") {
		t.Fatalf("expected ~/.config/mw/google-client.json, got %q %v", path, err)
	}
	if path, err := config.GoogleTokenFile(); err != nil || path != filepath.Join(home, ".config", "mw", "google-token.json") {
		t.Fatalf("expected ~/.config/mw/google-token.json, got %q %v", path, err)
	}
	writeConfig(t, "google_client_file = \"/keys/client.json\"\n")
	if path, err := config.GoogleClientFile(); err != nil || path != "/keys/client.json" {
		t.Fatalf("expected the config's client file, got %q %v", path, err)
	}
	t.Setenv(config.GoogleClientFileEnv, "/env/client.json")
	if path, _ := config.GoogleClientFile(); path != "/env/client.json" {
		t.Fatalf("expected the environment ahead of the file, got %q", path)
	}
	t.Setenv(config.GoogleClientFileEnv, "relative/client.json")
	if _, err := config.GoogleClientFile(); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("expected a relative path refused, got %v", err)
	}
}

func TestTestPartsNamesEachRigsGateInTheOrderTheFileHasIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "mw")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[tests]\nlampas = \"npm test\"\n\n" +
		"[test_parts.lampas]\n" +
		"\"vitest 1/2\" = \"TZ=UTC npx vitest run --shard 1/2\" # the first half\n" +
		"lint = 'npm run lint'\n" +
		"# a comment\n\n" +
		"[test_parts.postern]\n" +
		"go = \"cd server && go test ./...\"\n" +
		"[after_landing]\n" +
		"lampas = \"make build\"\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	parts, err := config.TestParts()
	if err != nil {
		t.Fatalf("TestParts: %v", err)
	}
	want := map[string][]config.TestPart{
		"lampas":  {{Name: "vitest 1/2", Command: "TZ=UTC npx vitest run --shard 1/2"}, {Name: "lint", Command: "npm run lint"}},
		"postern": {{Name: "go", Command: "cd server && go test ./..."}},
	}
	if !reflect.DeepEqual(parts, want) {
		t.Fatalf("TestParts = %+v, want %+v", parts, want)
	}
}

func TestDataPartsNamesEachRigsDataPathsAndTheCommandThatChecksThem(t *testing.T) {
	writeConfig(t, "[test_parts.lampas]\nlint = \"npm run lint\"\n\n"+
		"[data_parts.lampas]\n"+
		"paths = [\"data/lxx/**\", \"docs/lxx-*.md\"] # the Septuagint\n"+
		"command = \"npm ci && npx vitest run tests/unit/lxx-*.test.ts\"\n\n"+
		"[data_parts.postern]\n"+
		"paths = [\n  \"data/**\", # all of it\n  'docs/data.md',\n]\n"+
		"command = 'npm run check:data'\n\n"+
		"[data_parts.nocommand]\npaths = [\"data/**\"]\n\n"+
		"[data_parts.nopaths]\ncommand = \"true\"\n\n"+
		"[after_landing]\nlampas = \"make build\"\n")

	scopes, err := config.DataParts()
	if err != nil {
		t.Fatalf("DataParts: %v", err)
	}
	want := map[string]config.DataPart{
		"lampas":  {Paths: []string{"data/lxx/**", "docs/lxx-*.md"}, Command: "npm ci && npx vitest run tests/unit/lxx-*.test.ts"},
		"postern": {Paths: []string{"data/**", "docs/data.md"}, Command: "npm run check:data"},
	}
	if !reflect.DeepEqual(scopes, want) {
		t.Fatalf("DataParts = %+v, want %+v (a rig missing its paths or its command has none)", scopes, want)
	}
}

func TestDataPartsOfAHostWithNoConfigFileOrNoKeyIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if scopes, err := config.DataParts(); err != nil || len(scopes) != 0 {
		t.Fatalf("DataParts = %+v, %v; want none", scopes, err)
	}
	writeConfig(t, "[test_parts.lampas]\nlint = \"npm run lint\"\n")
	if scopes, err := config.DataParts(); err != nil || len(scopes) != 0 {
		t.Fatalf("DataParts = %+v, %v; want none for a host with only test_parts", scopes, err)
	}
}

func TestTestPartsOfAHostWithNoConfigFileIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	parts, err := config.TestParts()
	if err != nil || len(parts) != 0 {
		t.Fatalf("TestParts = %+v, %v; want none", parts, err)
	}
}

func TestDoctorBeadsChurnPerMinuteIsTheShippedDefaultUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	if limit, err := config.DoctorBeadsChurnPerMinute(); err != nil || limit != 300 {
		t.Fatalf("expected the default 300, got %d: %v", limit, err)
	}

	writeConfig(t, "[doctor]\nbeads_churn_per_minute = 450\n")
	if limit, err := config.DoctorBeadsChurnPerMinute(); err != nil || limit != 450 {
		t.Fatalf("expected the file's beads_churn_per_minute, got %d: %v", limit, err)
	}

	for _, bad := range []string{"0", "-5", `"many"`} {
		writeConfig(t, "[doctor]\nbeads_churn_per_minute = "+bad+"\n")
		if _, err := config.DoctorBeadsChurnPerMinute(); err == nil {
			t.Errorf("expected beads_churn_per_minute = %s refused", bad)
		}
	}
}

// next.harness (mw-9rp4hu.14) is the harness this host starts sessions with:
// claude until the [next] table says codex.
func TestNextHarnessIsClaudeUntilTheNextTableSaysCodex(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nharness = \"codex\"\n")
	if got, err := config.NextHarness(); err != nil || got != domain.HarnessClaude {
		t.Fatalf("expected claude, not a root-table key, got %q: %v", got, err)
	}

	writeConfig(t, "[next]\nharness = \"codex\"\n")
	if got, err := config.NextHarness(); err != nil || got != domain.HarnessCodex {
		t.Fatalf("expected the [next] table's codex, got %q: %v", got, err)
	}

	writeConfig(t, "[next]\nharness = \"gemini\"\n")
	if _, err := config.NextHarness(); err == nil || !strings.Contains(err.Error(), "gemini") {
		t.Fatalf("expected an error naming the value, got %v", err)
	}
}

func TestAlwaysRunSaysWhichTestsEachRigsRelatedGateRunsWhateverFilesChanged(t *testing.T) {
	writeConfig(t, `host = "laptop"

[related_tests]
lampas = "npx vitest related --run {files}"

[always_run]
lampas = ["tests/unit/open-tutor-only.test.ts", "tests/unit/b.test.ts"]
postern = "tests/guard.test.ts"
`)

	always, err := config.AlwaysRun()
	if err != nil {
		t.Fatalf("reading the always-run tests: %v", err)
	}
	if got := always["lampas"]; !reflect.DeepEqual(got, []string{"tests/unit/open-tutor-only.test.ts", "tests/unit/b.test.ts"}) {
		t.Errorf("lampas always-run = %v", got)
	}
	if got := always["postern"]; !reflect.DeepEqual(got, []string{"tests/guard.test.ts"}) {
		t.Errorf("postern always-run = %v", got)
	}
}

func TestAlwaysRunIsEmptyOnAHostWithNoSuchTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")

	always, err := config.AlwaysRun()
	if err != nil || len(always) != 0 {
		t.Errorf("expected no always-run tests, got %+v (error: %v)", always, err)
	}
}

// The named-tests line of the millwright rig has double quotes inside it, which
// a TOML basic string writes as \" (mw-gq6.947): a value read up to the first
// quote of any kind ended the line at `-run \`, and go test was given a pattern
// of one backslash.
func TestNamedTestsReadsAQuotedLineWithEscapedQuotesInIt(t *testing.T) {
	writeConfig(t, "[named_tests]\n"+
		`millwright = "go test -tags beads_integration -run \"^($(echo {tests} | tr ' ' '|'))$\" ./..."`+"\n"+
		`postern = "for t in \"$@\"; do echo \"$t\"; done # not a comment"`+"\n"+
		`literal = 'echo "{tests}" \n'`+"\n"+
		`windows = "dir C:\\temp\tx"`+"\n")
	got, err := config.NamedTests()
	if err != nil {
		t.Fatalf("NamedTests: %v", err)
	}
	want := map[string]string{
		"millwright": `go test -tags beads_integration -run "^($(echo {tests} | tr ' ' '|'))$" ./...`,
		"postern":    `for t in "$@"; do echo "$t"; done # not a comment`,
		"literal":    `echo "{tests}" \n`,
		"windows":    "dir C:\\temp\tx",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NamedTests = %q, want %q", got, want)
	}
}

func TestTheAfterLandingDeployStepIsReadPerRig(t *testing.T) {
	writeConfig(t, "[after_landing_deploy_step]\npostern = 4\n")

	steps, err := config.AfterLandingDeploySteps()
	if err != nil {
		t.Fatalf("reading the after-landing deploy steps: %v", err)
	}
	if len(steps) != 1 || steps["postern"] != 4 {
		t.Errorf("expected postern deployed after step 4, got %+v", steps)
	}
}

func TestAHostThatNamesNoAfterLandingDeployStepHasNone(t *testing.T) {
	writeConfig(t, vpsConfig)

	steps, err := config.AfterLandingDeploySteps()
	if err != nil || len(steps) != 0 {
		t.Errorf("expected no deploy step and no error, got %+v, %v", steps, err)
	}
}

func TestAnAfterLandingDeployStepThatIsNotAStepNumberIsRefusedByRigAndValue(t *testing.T) {
	for _, value := range []string{"0", "-1", "four", "2.5", `""`} {
		writeConfig(t, "[after_landing_deploy_step]\npostern = "+value+"\n")

		_, err := config.AfterLandingDeploySteps()
		if err == nil || !strings.Contains(err.Error(), "postern") || !strings.Contains(err.Error(), strings.Trim(value, `"`)) {
			t.Errorf("value %s: expected an error naming the rig and the value, got %v", value, err)
		}
	}
}

// [session] deny is a list of Claude Code permission rules (mw-t5shinh.22).
func TestSessionDenyIsReadFromItsTable(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n\n[session]\ndeny = [\"Bash(scp *)\", 'Read(~/.ssh/**)'] # nothing is copied out\n")
	rules, err := config.SessionDeny()
	if err != nil {
		t.Fatalf("reading [session]: %v", err)
	}
	if want := []string{"Bash(scp *)", "Read(~/.ssh/**)"}; !slices.Equal(rules, want) {
		t.Errorf("expected %v, got %v", want, rules)
	}

	writeConfig(t, "host = \"laptop\"\n")
	if rules, err := config.SessionDeny(); err != nil || len(rules) != 0 {
		t.Errorf("expected a missing table to be no rules, got %v, %v", rules, err)
	}
	writeConfig(t, "[session]\ndeny = []\n")
	if rules, err := config.SessionDeny(); err != nil || len(rules) != 0 {
		t.Errorf("expected an empty list to be no rules, got %v, %v", rules, err)
	}
}

func TestSessionDenyThatIsNotAnArrayIsAnErrorNamingTheKey(t *testing.T) {
	for _, body := range []string{"deny = \"x\"\n", "deny = [1, 2]\n"} {
		writeConfig(t, "[session]\n"+body)
		if _, err := config.SessionDeny(); err == nil || !strings.Contains(err.Error(), "session.deny") {
			t.Errorf("expected %q to be an error naming session.deny, got %v", body, err)
		}
	}
}

func TestRetiredHostsAreNoneUntilTheConfigNamesThem(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nhost = \"laptop\"\n")
	hosts, err := config.RetiredHosts()
	if err != nil || len(hosts) != 0 {
		t.Fatalf("expected no retired hosts, got %v: %v", hosts, err)
	}

	writeConfig(t, "vault = \"/v\"\nretired_hosts = [\"desktop\", \"vps\"] # off\n\n[hands_hosts]\nretired_hosts = \"nope\"\n")
	hosts, err = config.RetiredHosts()
	if err != nil || len(hosts) != 2 || hosts[0] != "desktop" || hosts[1] != "vps" {
		t.Fatalf("expected desktop and vps retired, got %v: %v", hosts, err)
	}
}

// mw-gq6.1165: how long a host may have had no room before its stories move.
func TestRepathNoRoomIsAnHourUntilTheConfigSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\n")
	if got, err := config.RepathNoRoom(); err != nil || got != time.Hour {
		t.Fatalf("expected an hour, got %v: %v", got, err)
	}
	writeConfig(t, "vault = \"/v\"\nrepath_no_room_minutes = 90 # a little longer\n")
	if got, err := config.RepathNoRoom(); err != nil || got != 90*time.Minute {
		t.Fatalf("expected 90 minutes, got %v: %v", got, err)
	}
	for _, bad := range []string{"0", "-5", "\"an hour\""} {
		writeConfig(t, "vault = \"/v\"\nrepath_no_room_minutes = "+bad+"\n")
		if _, err := config.RepathNoRoom(); err == nil || !strings.Contains(err.Error(), "repath_no_room_minutes") {
			t.Errorf("repath_no_room_minutes = %s: expected an error naming the key, got %v", bad, err)
		}
	}
}

// mw-2891blf.7: the tmux servers give way looks at: the default, $MW_TMUX_SOCKET
// (the seat commands' server) and the host's giveway_tmux_sockets.
func TestGiveWayTmuxSocketsAreTheEnvironmentsAndTheConfigsAndNoneByDefault(t *testing.T) {
	t.Setenv("MW_TMUX_SOCKET", "")
	t.Setenv("MW_GIVEWAY_TMUX_SOCKETS", "")
	writeConfig(t, "vault = \"/v\"\n")
	if got, err := config.GiveWayTmuxSockets(); err != nil || len(got) != 0 {
		t.Fatalf("no socket named: %v %v", got, err)
	}

	writeConfig(t, "vault = \"/v\"\ngiveway_tmux_sockets = [\"mw-seat\", \"factory\"] # -L names\n\n[x]\ngiveway_tmux_sockets = \"no\"\n")
	t.Setenv("MW_TMUX_SOCKET", "seats")
	got, err := config.GiveWayTmuxSockets()
	if want := []string{"seats", "mw-seat", "factory"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("sockets = %v, %v, want %v", got, err, want)
	}

	// The environment overrides the config's list; a name given twice is kept once.
	t.Setenv("MW_GIVEWAY_TMUX_SOCKETS", "one, two,seats")
	got, err = config.GiveWayTmuxSockets()
	if want := []string{"seats", "one", "two"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("sockets = %v, %v, want %v", got, err, want)
	}
}

func TestNeedsMinAgeDefaultsToADayAndReadsHoursAndDays(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	if got, err := config.Needs(); err != nil || got.MinAge != 24*time.Hour {
		t.Fatalf("defaults = %+v (%v)", got, err)
	}
	for said, want := range map[string]time.Duration{"36h": 36 * time.Hour, `"2d"`: 48 * time.Hour} {
		writeConfig(t, "[needs]\nmin_age = "+said+"\n")
		if got, err := config.Needs(); err != nil || got.MinAge != want {
			t.Errorf("min_age = %s read %+v (%v), want %v", said, got, err, want)
		}
	}
	for _, bad := range []string{"soon", "0h", "-3h", "0d"} {
		writeConfig(t, "[needs]\nmin_age = "+bad+"\n")
		if _, err := config.Needs(); err == nil || !strings.Contains(err.Error(), "min_age") {
			t.Errorf("min_age = %s was not refused: %v", bad, err)
		}
	}
}

// mw-gq6.1428: the two floors of the Windows drive are config keys of the
// [dispatch] table: min_drive_free_gb (dispatch starts no Builder under it,
// default 15) and drive_warn_gb (mw doctor warns under it, default 30).
func TestDriveFloorKeys(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Room()
	if err != nil || got.MinDriveFreeGB != 15 || got.DriveWarnGB != 30 {
		t.Fatalf("expected floors 15 and 30 by default, got %+v, %v", got, err)
	}
	writeConfig(t, "[dispatch]\nmin_drive_free_gb = 20\ndrive_warn_gb = 50\n")
	got, err = config.Room()
	if err != nil || got.MinDriveFreeGB != 20 || got.DriveWarnGB != 50 {
		t.Fatalf("expected the floors set to 20 and 50, got %+v, %v", got, err)
	}
	writeConfig(t, "[dispatch]\ndrive_warn_gb = 0\n")
	if got, err := config.Room(); err != nil || got.DriveWarnGB != 0 || got.MinDriveFreeGB != 15 {
		t.Errorf("expected drive_warn_gb = 0 to turn the warning off, got %+v, %v", got, err)
	}
	for _, bad := range []string{"drive_warn_gb = -1\n", "drive_warn_gb = lots\n", "drive_warn_gb = 1.5\n"} {
		writeConfig(t, "[dispatch]\n"+bad)
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "drive_warn_gb") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

func TestWindowsDriveMountKey(t *testing.T) {
	writeConfig(t, vpsConfig)
	mount, drive, err := config.DoctorWindowsDrive()
	if err != nil || mount != "" || drive != "" {
		t.Fatalf("expected no mount by default, got %q %q: %v", mount, drive, err)
	}

	writeConfig(t, "[doctor]\nwindows_drive_mount = \"/mnt/c\"\n")
	if mount, drive, err = config.DoctorWindowsDrive(); err != nil || mount != "/mnt/c" || drive != "C:" {
		t.Fatalf("expected /mnt/c reporting as C:, got %q %q: %v", mount, drive, err)
	}

	writeConfig(t, "[doctor]\nwindows_drive_mount = \"/mnt/d\"\nwindows_drive_name = \"X:\"\n")
	if mount, drive, err = config.DoctorWindowsDrive(); err != nil || mount != "/mnt/d" || drive != "X:" {
		t.Fatalf("expected /mnt/d reporting as X:, got %q %q: %v", mount, drive, err)
	}

	writeConfig(t, "[doctor]\nwindows_drive_mount = \"mnt/c\"\n")
	if _, _, err = config.DoctorWindowsDrive(); err == nil {
		t.Errorf("a mount that is not a full path was no error")
	}
}

// [pace] usage_line (mw-6ww.119.10.8) is the week's usage, in percent, over which
// a paced release lets nothing go: 60 until the config says otherwise.
func TestPaceUsageLineIsSixtyUntilTheTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nusage_line = 85\n")
	if line, err := config.PaceUsageLine(); err != nil || line != 60 {
		t.Fatalf("expected the default 60, not a root-table key, got %v: %v", line, err)
	}
	writeConfig(t, "[pace]\nusage_line = 85\n")
	if line, err := config.PaceUsageLine(); err != nil || line != 85 {
		t.Fatalf("expected 85, got %v: %v", line, err)
	}
	for _, bad := range []string{"0", "101", "-5", "\"lots\""} {
		writeConfig(t, "[pace]\nusage_line = "+bad+"\n")
		if _, err := config.PaceUsageLine(); err == nil {
			t.Errorf("expected pace.usage_line = %s to be refused", bad)
		}
	}
}

// [pace] max_at_once (mw-gq6.1695) is how many stories of a list a paced release
// lets run or be open at once: 3 until the config says otherwise.
func TestPaceMaxAtOnceIsThreeUntilTheTableSaysOtherwise(t *testing.T) {
	writeConfig(t, "vault = \"/v\"\nmax_at_once = 5\n")
	if n, err := config.PaceMaxAtOnce(); err != nil || n != 3 {
		t.Fatalf("expected the default 3, not a root-table key, got %v: %v", n, err)
	}
	writeConfig(t, "[pace]\nmax_at_once = 5\n")
	if n, err := config.PaceMaxAtOnce(); err != nil || n != 5 {
		t.Fatalf("expected 5, got %v: %v", n, err)
	}
	for _, bad := range []string{"0", "-2", "2.5", "\"many\""} {
		writeConfig(t, "[pace]\nmax_at_once = "+bad+"\n")
		_, err := config.PaceMaxAtOnce()
		if err == nil {
			t.Errorf("expected pace.max_at_once = %s to be refused", bad)
		} else if !strings.Contains(err.Error(), "max_at_once") {
			t.Errorf("expected the refusal to name max_at_once, got %v", err)
		}
	}
}

// mw-6ww.119.11.1.3: the [dispatch] table's skip_rigs names the rigs a host
// declines, skip_rigs_wait_min the way out (default 20).
func TestSkipRigsKeys(t *testing.T) {
	writeConfig(t, "host = \"laptop\"\n")
	got, err := config.Room()
	if err != nil || len(got.Skip.Rigs) != 0 || got.Skip.WaitMinutes != 20 {
		t.Fatalf("expected no rigs skipped and a way out of 20 minutes by default, got %+v, %v", got.Skip, err)
	}
	writeConfig(t, "[dispatch]\nskip_rigs = [\"millwright\", \"fellowship\"]\nskip_rigs_wait_min = 45\n")
	got, err = config.Room()
	if err != nil || strings.Join(got.Skip.Rigs, ",") != "millwright,fellowship" || got.Skip.WaitMinutes != 45 {
		t.Fatalf("expected the two rigs and 45 minutes, got %+v, %v", got.Skip, err)
	}
	for _, bad := range []string{"skip_rigs_wait_min = 0\n", "skip_rigs_wait_min = soon\n", "skip_rigs_wait_min = -5\n"} {
		writeConfig(t, "[dispatch]\n"+bad)
		if _, err := config.Room(); err == nil || !strings.Contains(err.Error(), "skip_rigs_wait_min") {
			t.Errorf("expected %q to be refused naming the key, got %v", bad, err)
		}
	}
}

// mw-gq6.1676: closeout.open_steps_guard is on unless the config says false.
func TestOpenStepsGuardIsOnUntilTheConfigSaysFalse(t *testing.T) {
	for _, body := range []string{"", "host = \"laptop\"\n", "[closeout]\n", "[closeout]\nopen_steps_guard = true\n"} {
		writeConfig(t, body)
		if on, err := config.OpenStepsGuard(); err != nil || !on {
			t.Errorf("config %q: expected the guard on, got %v, %v", body, on, err)
		}
	}
	writeConfig(t, "[closeout]\nopen_steps_guard = false # off while I look\n")
	if on, err := config.OpenStepsGuard(); err != nil || on {
		t.Errorf("expected the guard off, got %v, %v", on, err)
	}
}

func TestOpenStepsGuardThatIsNotABooleanIsAnErrorNamingTheKey(t *testing.T) {
	writeConfig(t, "[closeout]\nopen_steps_guard = \"maybe\"\n")
	if _, err := config.OpenStepsGuard(); err == nil || !strings.Contains(err.Error(), "closeout.open_steps_guard") {
		t.Errorf("expected an error naming closeout.open_steps_guard, got %v", err)
	}
}

// mw-gq6.2058: closeout.criteria_guard is on unless the config says false, and
// turning it off leaves closeout.open_steps_guard as it was.
func TestCriteriaGuardIsOnUntilTheConfigSaysFalse(t *testing.T) {
	for _, body := range []string{"", "host = \"laptop\"\n", "[closeout]\n", "[closeout]\nopen_steps_guard = true\n", "[closeout]\ncriteria_guard = true\n"} {
		writeConfig(t, body)
		if on, err := config.CriteriaGuard(); err != nil || !on {
			t.Errorf("config %q: expected the criteria guard on, got %v, %v", body, on, err)
		}
	}
	writeConfig(t, "[closeout]\ncriteria_guard = false # off while I look\n")
	if on, err := config.CriteriaGuard(); err != nil || on {
		t.Errorf("expected the criteria guard off, got %v, %v", on, err)
	}
	if on, err := config.OpenStepsGuard(); err != nil || !on {
		t.Errorf("expected the open-steps guard still on with only criteria_guard false, got %v, %v", on, err)
	}
}

func TestCriteriaGuardThatIsNotABooleanIsAnErrorNamingTheKey(t *testing.T) {
	writeConfig(t, "[closeout]\ncriteria_guard = \"maybe\"\n")
	if _, err := config.CriteriaGuard(); err == nil || !strings.Contains(err.Error(), "closeout.criteria_guard") {
		t.Errorf("expected an error naming closeout.criteria_guard, got %v", err)
	}
}

// mw-gq6.2060: findings.join_folds is true when the file, the table or the key is
// missing, false when the config says false, and an error naming the key for
// any other value.
func TestJoinFoldsIsOnUntilTheConfigSaysFalse(t *testing.T) {
	for _, body := range []string{"", "host = \"laptop\"\n", "[findings]\n", "[closeout]\ncriteria_guard = false\n", "[findings]\njoin_folds = true\n"} {
		writeConfig(t, body)
		if on, err := config.JoinFolds(); err != nil || !on {
			t.Errorf("config %q: expected join_folds on, got %v, %v", body, on, err)
		}
	}
	writeConfig(t, "[findings]\njoin_folds = false # back to the placeholder\n")
	if on, err := config.JoinFolds(); err != nil || on {
		t.Errorf("expected join_folds off, got %v, %v", on, err)
	}
}

func TestJoinFoldsThatIsNotABooleanIsAnErrorNamingTheKey(t *testing.T) {
	for _, bad := range []string{"\"maybe\"", "2", "yes please"} {
		writeConfig(t, "[findings]\njoin_folds = "+bad+"\n")
		if _, err := config.JoinFolds(); err == nil || !strings.Contains(err.Error(), "findings.join_folds") {
			t.Errorf("join_folds = %s: expected an error naming findings.join_folds, got %v", bad, err)
		}
	}
}

// mw-gq6.2061: digest.max_questions and digest.provisional_after default to 5 and
// 2, accept 0 (which turns each off), and refuse what is not a whole number.
func TestDigestSettingsDefaultToFiveAndTwoWhenTheFileTableOrKeyIsMissing(t *testing.T) {
	for _, body := range []string{"", "host = \"laptop\"\n", "[digest]\n", "[dampers]\nreview_queue = 3\n"} {
		writeConfig(t, body)
		got, err := config.Digest()
		if err != nil || got.MaxQuestions != 5 || got.ProvisionalAfter != 2 {
			t.Errorf("config %q: expected 5 and 2, got %+v, %v", body, got, err)
		}
	}
	writeConfig(t, "[digest]\nmax_questions = 7\n")
	if got, err := config.Digest(); err != nil || got.MaxQuestions != 7 || got.ProvisionalAfter != 2 {
		t.Errorf("expected 7 and the default 2, got %+v, %v", got, err)
	}
}

func TestDigestSettingsAcceptZero(t *testing.T) {
	writeConfig(t, "[digest]\nmax_questions = 0\nprovisional_after = 0 # off\n")
	if got, err := config.Digest(); err != nil || got.MaxQuestions != 0 || got.ProvisionalAfter != 0 {
		t.Errorf("expected 0 and 0, got %+v, %v", got, err)
	}
}

func TestDigestSettingsThatAreNotWholeNumbersAreAnErrorNamingTheKey(t *testing.T) {
	for key, bad := range map[string]string{"max_questions": "\"many\"", "provisional_after": "2.5"} {
		for _, value := range []string{bad, "-1"} {
			writeConfig(t, "[digest]\n"+key+" = "+value+"\n")
			if _, err := config.Digest(); err == nil || !strings.Contains(err.Error(), "digest."+key) {
				t.Errorf("%s = %s: expected an error naming digest.%s, got %v", key, value, key, err)
			}
		}
	}
}

func TestDoctorSystemDriveMarginIsFifteenGigabytesUntilAHostSaysOtherwise(t *testing.T) {
	writeConfig(t, "")
	margin, err := config.DoctorSystemDriveMarginBytes()
	if err != nil || margin != 15_000_000_000 {
		t.Fatalf("expected the default system-drive margin of 15 GB, got %d: %v", margin, err)
	}
	writeConfig(t, "[doctor]\nsystem_drive_margin_bytes = 8000000000\n")
	if margin, err = config.DoctorSystemDriveMarginBytes(); err != nil || margin != 8_000_000_000 {
		t.Fatalf("expected the file's system_drive_margin_bytes, got %d: %v", margin, err)
	}
	writeConfig(t, "[doctor]\nsystem_drive_margin_bytes = \"plenty\"\n")
	if _, err := config.DoctorSystemDriveMarginBytes(); err == nil || !strings.Contains(err.Error(), "whole number") {
		t.Fatalf("expected a non-number to be refused, got %v", err)
	}
}

func TestBuilderGateNamesTheRigsCheckedByTheTestsAChangeReaches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if gated, err := config.BuilderGate(); err != nil || len(gated) != 0 {
		t.Fatalf("BuilderGate = %+v, %v; want none on a host with no config file", gated, err)
	}
	writeConfig(t, "[related_tests]\npostern = \"true\"\n[builder_gate]\nlampas = \"related\" # after the week\n")
	if gated, err := config.BuilderGate(); err != nil || !reflect.DeepEqual(gated, map[string]bool{"lampas": true}) {
		t.Fatalf("BuilderGate = %+v, %v; want lampas alone", gated, err)
	}
	writeConfig(t, "[builder_gate]\nlampas = \"relatd\"\n")
	if _, err := config.BuilderGate(); err == nil || !strings.Contains(err.Error(), `lampas = "related"`) {
		t.Fatalf("expected a value mw does not know refused with what to write, got %v", err)
	}
}

// mw-svhwiaj.26: [shadow_parts.<rig>] is written as [test_parts.<rig>] is, and
// neither table is read as the other.
func TestShadowParts(t *testing.T) {
	writeConfig(t, "[test_parts.lampas]\nlint = \"npm run lint\"\n\n"+
		"[shadow_parts.lampas]\n"+
		"\"vitest 2/2\" = \"npx vitest run --shard 2/2\" # written first\n"+
		"# a comment\n"+
		"\"vitest 1/2\" = 'npx vitest run --shard 1/2'\n\n"+
		"[after_landing]\nlampas = \"make build\"\n")
	parts, err := config.ShadowParts()
	if err != nil {
		t.Fatalf("ShadowParts: %v", err)
	}
	want := map[string][]config.TestPart{"lampas": {
		{Name: "vitest 2/2", Command: "npx vitest run --shard 2/2"},
		{Name: "vitest 1/2", Command: "npx vitest run --shard 1/2"},
	}}
	if !reflect.DeepEqual(parts, want) {
		t.Fatalf("ShadowParts = %+v, want %+v", parts, want)
	}
	gate, err := config.TestParts()
	if err != nil || !reflect.DeepEqual(gate, map[string][]config.TestPart{"lampas": {{Name: "lint", Command: "npm run lint"}}}) {
		t.Fatalf("TestParts = %+v, %v; want the gate's part alone", gate, err)
	}

	writeConfig(t, "[test_parts.lampas]\nlint = \"npm run lint\"\n")
	if parts, err := config.ShadowParts(); err != nil || len(parts) != 0 {
		t.Fatalf("ShadowParts with no table = %+v, %v; want none", parts, err)
	}
	t.Setenv("HOME", t.TempDir())
	if parts, err := config.ShadowParts(); err != nil || len(parts) != 0 {
		t.Fatalf("ShadowParts with no config file = %+v, %v; want none", parts, err)
	}
}
