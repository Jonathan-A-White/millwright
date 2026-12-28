package doctor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/configfile"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

func boostConfigOnTheHome(t *testing.T, config, target string) *doctor.BoostConfig {
	t.Helper()
	return boostConfigOn(t, "laptop", config, target)
}

func boostConfigOnABoost(t *testing.T, config, target string) *doctor.BoostConfig {
	t.Helper()
	return boostConfigOn(t, "desktop", config, target)
}

// boostConfigOn is the check on the host named host, the home being "laptop".
func boostConfigOn(t *testing.T, host, config, target string) *doctor.BoostConfig {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if text != "" {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	return doctor.NewBoostConfig(&apptest.FakeHomeFile{Text: "laptop 2026-10-15T00:00:00Z mw@laptop"}, host,
		configfile.New(write("config.toml", config)), configfile.New(write("vault/"+application.BoostConfigFile, target)))
}

func TestBoostConfigCureNamesWhatTheProbeFound(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = \"npm test\"\n", "[tests]\n")
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorFaulty || !strings.Contains(reason, "[tests] argus: missing") {
		t.Fatalf("expected faulty naming argus, got %s (%s)", verdict, reason)
	}
	if err := check.Cure(context.Background()); err == nil || !strings.Contains(err.Error(), "argus") || !strings.Contains(err.Error(), "mw config export-boost") {
		t.Fatalf("expected no cure, naming argus and the command, got %v", err)
	}
}

func TestBoostConfigCannotTellWithoutTheConfigOrTheHome(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\n", "[tests]\n")
	check.ConfigErr = errors.New("no home directory")
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell with no config path, got %s", verdict)
	}

	check = boostConfigOnTheHome(t, "", "[tests]\nargus = \"npm test\"\n")
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell with no config file, got %s (%s)", verdict, reason)
	}

	check = boostConfigOnTheHome(t, "[tests]\n", "[tests]\n")
	check.Home = &apptest.FakeHomeFile{Missing: true}
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell with no home file, got %s", verdict)
	}
}

func TestBoostConfigCannotTellWhenTheHomesConfigHoldsANonString(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = 5\n", "[tests]\n")
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorCannotTell || !strings.Contains(reason, "argus") {
		t.Fatalf("expected cannot-tell naming argus, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostIsFaultyForADifferingTestsLine(t *testing.T) {
	check := boostConfigOnABoost(t, "[tests]\nmillwright = \"make test\"\n", "[tests]\nmillwright = \"make test && scripts/check-codemap.sh\"\n")
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
	}
	for _, want := range []string{`tests.millwright`, `here "make test"`, `vault "make test && scripts/check-codemap.sh"`, `mw config set tests.millwright "make test && scripts/check-codemap.sh"`} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
}

func TestBoostConfigOnABoostIsFaultyForADifferingChangedSpecsLine(t *testing.T) {
	check := boostConfigOnABoost(t,
		"[tests]\nlampas = \"npm test\"\n\n[changed_specs]\nlampas = \"npx playwright test {specs}\"\n",
		"[tests]\nlampas = \"npm test\"\n\n[changed_specs]\nlampas = \"npx playwright test --project=shots {specs}\"\n")
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "changed_specs.lampas") || strings.Contains(reason, "tests.lampas") {
		t.Fatalf("expected faulty naming only changed_specs.lampas, got %s (%s)", verdict, reason)
	}
	if !strings.Contains(reason, `mw config set changed_specs.lampas`) {
		t.Errorf("reason lacks the fix: %s", reason)
	}
}

func TestBoostConfigOnTheHomeCountsTheSessionDenyList(t *testing.T) {
	home := "[session]\ndeny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"
	for name, c := range map[string]struct{ target, want string }{
		"missing":       {"[tests]\n", "[session] deny: missing"},
		"differs":       {"[session]\ndeny = [\"Bash(scp *)\"]\n", "[session] deny: differs"},
		"order matters": {"[session]\ndeny = [\"Read(~/.ssh/**)\", \"Bash(scp *)\"]\n", "[session] deny: differs"},
	} {
		t.Run(name, func(t *testing.T) {
			verdict, reason := boostConfigOnTheHome(t, home, c.target).Probe(context.Background())
			if verdict != application.DoctorFaulty || !strings.Contains(reason, c.want) {
				t.Fatalf("expected faulty naming %q, got %s (%s)", c.want, verdict, reason)
			}
		})
	}
	if verdict, reason := boostConfigOnTheHome(t, home, home).Probe(context.Background()); verdict != application.DoctorOK {
		t.Errorf("a level deny list should be ok, got %s (%s)", verdict, reason)
	}
	if verdict, reason := boostConfigOnTheHome(t, "[session]\ndeny = 5\n", home).Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Errorf("a deny that is not an array should be cannot-tell, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostIsFaultyForADifferingTestPartsTable(t *testing.T) {
	check := boostConfigOnABoost(t,
		"[test_parts.lampas]\n\"install\" = \"npm ci\"\n\"vitest 1/2\" = \"npx vitest run --shard 1/2\"\n",
		"[test_parts.lampas]\n\"install\" = \"npm ci\"\n\"vitest 1/6\" = \"npx vitest run --shard 1/6\"\n")
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
	}
	for _, want := range []string{"test_parts.lampas", "vitest 1/2", "vitest 1/6"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
}

func TestBoostConfigOnABoostIsOkWhenLevelOrOnlyLackingALine(t *testing.T) {
	level := "[tests]\nargus = \"npm test\"\n\n[test_parts.lampas]\n\"install\" = \"npm ci\"\n"
	if verdict, reason := boostConfigOnABoost(t, level, level).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok when level, got %s (%s)", verdict, reason)
	}
	here := "[tests]\nlampas = \"x\"\n"
	vault := here + "argus = \"npm test\"\n\n[changed_specs]\nargus = \"npx playwright test {specs}\"\n\n[test_parts.argus]\n\"a\" = \"b\"\n"
	if verdict, reason := boostConfigOnABoost(t, here, vault).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok when the Boost only lacks lines, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostIsOkWithNothingToCompare(t *testing.T) {
	if verdict, reason := boostConfigOnABoost(t, "", "[tests]\nargus = \"npm test\"\n").Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with no config file, got %s (%s)", verdict, reason)
	}
	if verdict, reason := boostConfigOnABoost(t, "[tests]\nargus = \"npm test\"\n", "").Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with no vault file, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostIsFaultyForADifferingSessionDeny(t *testing.T) {
	vault := "[session]\ndeny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"
	for name, here := range map[string]string{
		"fewer rules": "[session]\ndeny = [\"Bash(scp *)\"]\n",
		"other order": "[session]\ndeny = [\"Read(~/.ssh/**)\", \"Bash(scp *)\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			verdict, reason := boostConfigOnABoost(t, here, vault).Probe(context.Background())
			if verdict != application.DoctorFaulty {
				t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
			}
			for _, want := range []string{"session.deny", `["Bash(scp *)", "Read(~/.ssh/**)"]`, `mw config set session.deny '["Bash(scp *)", "Read(~/.ssh/**)"]'`} {
				if !strings.Contains(reason, want) {
					t.Errorf("reason lacks %q: %s", want, reason)
				}
			}
		})
	}
	// A Boost without the key, or with one the vault lacks, is left to sync.
	if verdict, reason := boostConfigOnABoost(t, "[tests]\n", vault).Probe(context.Background()); verdict != application.DoctorOK {
		t.Errorf("a Boost without the key should be ok, got %s (%s)", verdict, reason)
	}
	if verdict, reason := boostConfigOnABoost(t, vault, "[tests]\n").Probe(context.Background()); verdict != application.DoctorOK {
		t.Errorf("a vault without the key should be ok, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostIsFaultyForADifferingNamedTestsLine(t *testing.T) {
	vault := "[named_tests]\npostern = \"npm test -- --grep {tests}\"\n"
	check := boostConfigOnABoost(t, "[named_tests]\npostern = \"npm test -- -t {tests}\"\n", vault)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
	}
	for _, want := range []string{"named_tests.postern", `here "npm test -- -t {tests}"`, `vault "npm test -- --grep {tests}"`, `mw config set named_tests.postern`} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
	if verdict, reason := boostConfigOnABoost(t, vault, vault).Probe(context.Background()); verdict != application.DoctorOK {
		t.Errorf("a level [named_tests] line should be ok, got %s (%s)", verdict, reason)
	}
}

// the home's check cures by running mw config export-boost (mw-gq6.1241).
func TestBoostConfigOnTheHomeCuresByExportingAndCommitting(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = \"npm test\"\n", "[tests]\n")
	vault := &apptest.FakeVaultFiles{}
	check.Vault = vault
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty before the cure, got %s", verdict)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("expected the cure to run, got %v", err)
	}
	commits := vault.Commits()
	if len(commits) != 1 || len(commits[0].Paths) != 1 || commits[0].Paths[0] != application.BoostConfigFile {
		t.Fatalf("expected one commit of %s by that path alone, got %+v", application.BoostConfigFile, commits)
	}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected the check to clear after the cure, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnTheHomeCuresAMissingFile(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = \"npm test\"\n", "")
	check.Vault = &apptest.FakeVaultFiles{}
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty before the cure, got %s", verdict)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("expected the cure to run, got %v", err)
	}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected the check to clear after the cure, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigCureThatCannotCommitFailsAndSaysWhy(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = \"npm test\"\n", "[tests]\n")
	check.Vault = &apptest.FakeVaultFiles{CommitErr: errors.New("hosts/boost-config.toml has local changes")}
	check.Probe(context.Background())
	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not committed") || !strings.Contains(err.Error(), "local changes") {
		t.Fatalf("expected the cure to fail saying why, got %v", err)
	}
	if wait, capPer := check.Damper(); wait != 0 || capPer != 1 {
		t.Fatalf("expected a failed cure to damp after one try, got %v %d", wait, capPer)
	}
}

// a Boost's cure is what the finding says: mw config set of each line held
// differently (mw-gq6.1274).
func TestBoostConfigOnABoostCuresADifferingLineWithConfigSet(t *testing.T) {
	cases := map[string]struct{ here, vault string }{
		"tests":         {"[tests]\nmillwright = \"make test\"\n", "[tests]\nmillwright = \"make test && scripts/check-codemap.sh\"\n"},
		"changed_specs": {"[changed_specs]\nargus = \"npx playwright test\"\n", "[changed_specs]\nargus = \"npx playwright test {specs}\"\n"},
		"named_tests":   {"[named_tests]\npostern = \"npm test -- -t {tests}\"\n", "[named_tests]\npostern = \"npm test -- --grep {tests}\"\n"},
		"session deny":  {"[session]\ndeny = [\"Bash(scp *)\"]\n", "[session]\ndeny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			check := boostConfigOnABoost(t, c.here, c.vault)
			vault := &apptest.FakeVaultFiles{}
			check.Vault = vault
			if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorFaulty {
				t.Fatalf("expected faulty before the cure, got %s (%s)", verdict, reason)
			}
			if err := check.Cure(context.Background()); err != nil {
				t.Fatalf("expected the cure to set the line, got %v", err)
			}
			if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
				t.Fatalf("expected ok after the cure, got %s (%s)", verdict, reason)
			}
			if len(vault.Commits()) != 0 {
				t.Fatalf("expected nothing committed on a Boost, got %+v", vault.Commits())
			}
		})
	}
}

// [test_parts.<rig>] cannot be set with mw config set, so it stays a person's,
// and the line beside it that can be set is still cured.
func TestBoostConfigOnABoostLeavesATestPartsTableToAPerson(t *testing.T) {
	check := boostConfigOnABoost(t,
		"[tests]\nmillwright = \"a\"\n\n[test_parts.argus]\n\"unit\" = \"npm test\"\n",
		"[tests]\nmillwright = \"b\"\n\n[test_parts.argus]\n\"unit\" = \"npm run unit\"\n")
	check.Probe(context.Background())
	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no cure") || !strings.Contains(err.Error(), "test_parts.argus") {
		t.Fatalf("expected no cure naming the parts table, got %v", err)
	}
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty || strings.Contains(reason, "tests.millwright") || !strings.Contains(reason, "test_parts.argus") {
		t.Fatalf("expected only the parts table left, got %s (%s)", verdict, reason)
	}
}

func TestBoostConfigOnABoostWithNothingFaultyHasNoCure(t *testing.T) {
	check := boostConfigOnABoost(t, "[tests]\nmillwright = \"a\"\n", "[tests]\nmillwright = \"a\"\n")
	check.Probe(context.Background())
	if err := check.Cure(context.Background()); err == nil || !strings.Contains(err.Error(), "no cure") {
		t.Fatalf("expected no cure with nothing to cure, got %v", err)
	}
}

// A box made before the home's guarded millwright [after_landing] line was
// carried holds `make build`: the check names it with a fix the shell reads
// whole ($HOME is not expanded), and the cure sets it (mw-gq6.1791).
func TestBoostConfigOnABoostNamesAndCuresAnOldAfterLandingLine(t *testing.T) {
	guarded := `make build && { [ ! -f "$HOME/.config/systemd/user/mw-scorer.service" ] || sh contrib/scorer/install.sh; }`
	vaultText := "[after_landing]\nmillwright = '" + guarded + "'\n"
	check := boostConfigOnABoost(t, "[after_landing]\nmillwright = \"make build\"\n", vaultText)
	check.Vault = &apptest.FakeVaultFiles{}
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
	}
	for _, want := range []string{"after_landing.millwright", `here "make build"`, "mw config set after_landing.millwright '" + guarded + "'"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("expected the cure to set the line, got %v", err)
	}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok after the cure, got %s (%s)", verdict, reason)
	}
	// A Boost with no line is left to sync.
	if verdict, reason := boostConfigOnABoost(t, "[tests]\n", vaultText).Probe(context.Background()); verdict != application.DoctorOK {
		t.Errorf("a Boost without the line should be ok, got %s (%s)", verdict, reason)
	}
}

// countingOrigin is origin's hosts/boost-config.toml, and how often it was asked for.
type countingOrigin struct {
	text   string
	exists bool
	err    error
	reads  int
}

func (o *countingOrigin) Read(context.Context) ([]byte, bool, error) {
	o.reads++
	return []byte(o.text), o.exists, o.err
}

const (
	oldGateLine = "[tests]\nspell-forge = \"npm test\"\n"
	newGateLine = "[tests]\nspell-forge = \"npm test && npm run --if-present test:ocr-changed\"\n"
)

// mw-gq6.2072: the clone had not pulled the home's new line, and the cure wrote
// the old one back over the Boost's new one.
func TestBoostConfigDoesNotCureFromAStaleClone(t *testing.T) {
	check := boostConfigOnABoost(t, newGateLine, oldGateLine)
	origin := &countingOrigin{text: newGateLine, exists: true}
	check.Origin = origin
	check.Vault = &apptest.FakeVaultFiles{}
	before, err := os.ReadFile(check.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok when origin holds the Boost's line, got %s (%s)", verdict, reason)
	}
	if err := check.Cure(context.Background()); err == nil {
		t.Errorf("expected nothing to cure")
	}
	after, err := os.ReadFile(check.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("the config changed:\n%s\nwas:\n%s", after, before)
	}
	if entries, _ := filepath.Glob(check.Config.Path() + ".bak-*"); len(entries) != 0 {
		t.Errorf("expected no backup, got %v", entries)
	}
}

func TestBoostConfigOnABoostWithAnOldLineIsCuredToOriginsLineAlsoWhenItsCloneIsBehind(t *testing.T) {
	// The clone holds a line older than the Boost's, origin the newest.
	clone := "[tests]\nspell-forge = \"make test\"\n"
	check := boostConfigOnABoost(t, oldGateLine, clone)
	check.Origin = &countingOrigin{text: newGateLine, exists: true}
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "npm run --if-present test:ocr-changed") {
		t.Fatalf("expected faulty naming origin's line, got %s (%s)", verdict, reason)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("expected the cure, got %v", err)
	}
	data, err := os.ReadFile(check.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "test:ocr-changed") || strings.Contains(string(data), `"make test"`) {
		t.Fatalf("expected origin's line in the config, got:\n%s", data)
	}
}

func TestBoostConfigOriginThatCannotBeReadIsCannotTellAndCuresNothing(t *testing.T) {
	check := boostConfigOnABoost(t, oldGateLine, newGateLine)
	check.Origin = &countingOrigin{err: errors.New("fetching origin: timed out after 8s")}
	before, _ := os.ReadFile(check.Config.Path())
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorCannotTell || !strings.Contains(reason, "timed out after 8s") {
		t.Fatalf("expected cannot-tell saying why, got %s (%s)", verdict, reason)
	}
	if err := check.Cure(context.Background()); err == nil {
		t.Errorf("expected no cure")
	}
	after, _ := os.ReadFile(check.Config.Path())
	if string(after) != string(before) {
		t.Fatalf("the config changed:\n%s", after)
	}
}

func TestBoostConfigAsksOriginOnlyWhenTheCloneShowsADrift(t *testing.T) {
	level := newGateLine
	check := boostConfigOnABoost(t, level, level)
	origin := &countingOrigin{text: oldGateLine, exists: true}
	check.Origin = origin
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %s (%s)", verdict, reason)
	}
	if origin.reads != 0 {
		t.Fatalf("expected no fetch with no drift from the clone's file, got %d", origin.reads)
	}
	// A line the Boost lacks is no drift either.
	check = boostConfigOnABoost(t, "[tests]\n", level)
	check.Origin = origin
	check.Probe(context.Background())
	if origin.reads != 0 {
		t.Fatalf("expected no fetch for a lacking line, got %d", origin.reads)
	}
	// A drift asks once.
	check = boostConfigOnABoost(t, oldGateLine, newGateLine)
	check.Origin = origin
	check.Probe(context.Background())
	if origin.reads != 1 {
		t.Fatalf("expected one fetch for a drift, got %d", origin.reads)
	}
}

// ticksOf is a doctor running check alone, a tick every five minutes of its own
// clock, and what one tick says of it.
func ticksOf(t *testing.T, check application.DoctorCheck) func() application.DoctorResult {
	t.Helper()
	now := time.Date(2026, 12, 27, 21, 32, 31, 0, time.UTC)
	doc := application.Doctor{
		Checks: application.DoctorChecks{check},
		State:  apptest.NewFakeDoctorState(),
		Log:    &apptest.FakeDoctorLog{},
		Notes:  apptest.NewFakeDoctorNotes(),
		Host:   "laptop",
		Now:    func() time.Time { return now },
	}
	return func() application.DoctorResult {
		t.Helper()
		report, err := doc.Run(context.Background(), "", false)
		if _, faulty := application.DoctorFaults(err); err != nil && !faulty {
			t.Fatal(err)
		}
		now = now.Add(5 * time.Minute)
		return report.Results[0]
	}
}

func rewrite(t *testing.T, file application.ConfigFile, text string) {
	t.Helper()
	if err := file.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
}

// mw-gq6.2362: named_tests was set a minute after the tick that cured the last
// change, so the next tick found the check faulty with no ok tick between.
func TestBoostConfigOnTheHomeCuresAChangeMadeRightAfterACure(t *testing.T) {
	first := "[named_tests]\nbsv-kit = \"npm test {tests}\"\n"
	check := boostConfigOnTheHome(t, first, "[tests]\n")
	vault := &apptest.FakeVaultFiles{}
	check.Vault = vault
	tick := ticksOf(t, check)

	if got := tick(); got.Verdict != "cured" {
		t.Fatalf("first change: expected cured, got %s (%s)", got.Verdict, got.Reason)
	}
	rewrite(t, check.Config, first+"night-stack = \"npm test {tests}\"\n")
	if got := tick(); got.Verdict != "cured" {
		t.Fatalf("second change: expected cured, got %s (%s)", got.Verdict, got.Reason)
	}
	if commits := vault.Commits(); len(commits) != 2 {
		t.Fatalf("expected a commit for each change, got %+v", commits)
	}
	if got := tick(); got.Verdict != "ok" {
		t.Fatalf("expected ok once level, got %s (%s)", got.Verdict, got.Reason)
	}
}

func TestBoostConfigOnABoostCuresAChangeMadeRightAfterACure(t *testing.T) {
	check := boostConfigOnABoost(t, "[tests]\nargus = \"a\"\n", "[tests]\nargus = \"b\"\n")
	tick := ticksOf(t, check)

	if got := tick(); got.Verdict != "cured" {
		t.Fatalf("first change: expected cured, got %s (%s)", got.Verdict, got.Reason)
	}
	rewrite(t, check.Target, "[tests]\nargus = \"c\"\n")
	if got := tick(); got.Verdict != "cured" {
		t.Fatalf("second change: expected cured, got %s (%s)", got.Verdict, got.Reason)
	}
}

func TestBoostConfigCureThatCannotCommitIsTriedOnceThenDamped(t *testing.T) {
	check := boostConfigOnTheHome(t, "[tests]\nargus = \"npm test\"\n", "[tests]\n")
	check.Vault = &apptest.FakeVaultFiles{CommitErr: errors.New("hosts/boost-config.toml has local changes")}
	tick := ticksOf(t, check)

	if got := tick(); got.Verdict != "cure-failed" {
		t.Fatalf("expected cure-failed, got %s (%s)", got.Verdict, got.Reason)
	}
	// The export wrote the file before the commit failed, so it is a further
	// change that the next tick finds.
	rewrite(t, check.Config, "[tests]\nargus = \"npm test\"\nlampas = \"npm test\"\n")
	if got := tick(); got.Verdict != "damped" {
		t.Fatalf("expected damped, got %s (%s)", got.Verdict, got.Reason)
	}
}

func TestBoostConfigOnABoostCureThatFailsIsTriedOnceThenDamped(t *testing.T) {
	check := boostConfigOnABoost(t,
		"[test_parts.argus]\n\"unit\" = \"npm test\"\n\n[tests]\nargus = \"a\"\n",
		"[test_parts.argus]\n\"unit\" = \"npm run unit\"\n\n[tests]\nargus = \"b\"\n")
	tick := ticksOf(t, check)

	if got := tick(); got.Verdict != "cure-failed" {
		t.Fatalf("expected cure-failed, got %s (%s)", got.Verdict, got.Reason)
	}
	if got := tick(); got.Verdict != "damped" {
		t.Fatalf("expected damped, got %s (%s)", got.Verdict, got.Reason)
	}
}

// An export that finds the file already level commits nothing, so it does not
// end the episode: a probe that stays faulty after it is damped, not cured
// again on every tick.
func TestBoostConfigCureThatCommittedNothingDoesNotEndTheEpisode(t *testing.T) {
	config := "[tests]\nargus = \"npm test\"\n"
	check := boostConfigOnTheHome(t, config, "[tests]\n")
	check.Vault = &apptest.FakeVaultFiles{}
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Fatal("expected faulty before the cure")
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !check.CureEndedEpisode() {
		t.Fatal("expected a cure that committed to end the episode")
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if check.CureEndedEpisode() {
		t.Fatal("expected a cure that committed nothing not to end the episode")
	}
}
