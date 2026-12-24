package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	mwconfig "github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

const namedTestsVault = `# header
[tests]
postern = "npm test"

[named_tests]
lampas = "npx vitest run -t {tests}"
postern = "npm test -- --grep {tests}"
other = "never cloned"

[test_parts.postern]
"shots" = "npm run gate:shots"
`

// bootstrapRun runs script after the named functions of contrib/boost-bootstrap.sh
// as they stand, with the vault file and the rigs a Boost has in its environment.
func bootstrapRun(t *testing.T, functions []string, script string, env ...string) string {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash to run the bootstrap's functions with")
	}
	var text strings.Builder
	for _, name := range functions {
		text.WriteString(bootstrapFunction(t, name) + "\n")
	}
	text.WriteString(script)
	cmd := exec.Command("bash", "-c", text.String())
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	return string(out)
}

// TestBootstrapGivesABoostTheNamedTestsLines: a new Boost's config.toml holds the
// vault file's [named_tests] line of each rig it has, and an existing one that
// has no such table gets it appended, every other line kept, as a
// [test_parts.<rig>] table is (mw-gq6.592, mw-gq6.1223).
func TestBootstrapGivesABoostTheNamedTestsLines(t *testing.T) {
	dir := t.TempDir()
	vault := filepath.Join(dir, "boost-config.toml")
	if err := os.WriteFile(vault, []byte(namedTestsVault), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"TABLES_FILE=" + vault, "RIG_NAMES=lampas postern", "RIG=/rig"}

	fresh := bootstrapRun(t, []string{"rig_list", "table_line", "config_table"}, "config_table named_tests", env...)
	want := "\n[named_tests]\nlampas = \"npx vitest run -t {tests}\"\npostern = \"npm test -- --grep {tests}\"\n"
	if fresh != want {
		t.Errorf("a new Boost's [named_tests] = %q, want %q", fresh, want)
	}

	// config_lines is what a new config is written from.
	lines := bootstrapRun(t, []string{"rig_list", "table_line", "config_table", "parts_table", "config_parts", "session_table", "config_session", "after_landing_line", "config_lines"},
		"config_lines", append(env, "BOOST_VAULT=/v", "BOOST_HOST=cloud1", "BOOST_CAP=2", "BOOST_BEADS_HOST=x", "BOOST_RIGS_DIR=/r")...)
	if !strings.Contains(lines, want) {
		t.Errorf("config_lines lacks the [named_tests] table:\n%s", lines)
	}

	existing := filepath.Join(dir, "config.toml")
	old := "host = \"cloud1\"  # mine\n\n[rigs]\npostern = \"/r/postern\"\n\n[tests]\npostern = \"npm test\"\n"
	if err := os.WriteFile(existing, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	functions := []string{"rig_list", "table_line", "config_table", "has_table", "with_table"}
	got := bootstrapRun(t, functions, "with_table "+existing+" named_tests", env...)
	if !strings.HasPrefix(got, old) {
		t.Errorf("a line of the existing config was changed:\n%s", got)
	}
	if !strings.HasSuffix(got, want) {
		t.Errorf("the [named_tests] table is not appended at the end:\n%s", got)
	}

	// A config that has the table is left as it is.
	if err := os.WriteFile(existing, []byte(old+"\n[named_tests]\npostern = \"mine\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := bootstrapRun(t, functions, "with_table "+existing+" named_tests", env...); got != old+"\n[named_tests]\npostern = \"mine\"\n" {
		t.Errorf("a config with a [named_tests] table was edited:\n%s", got)
	}
}

// TestBootstrapInstallsFfmpegForTheRigsThatConvertAudio: a fresh Boost's package
// list holds ffmpeg, the tool a rig's run-book test needs before it reaches what
// it checks. A cloud box without it failed the test on its own, and mw next took
// that for main's red (mw-gq6.1395).
func TestBootstrapInstallsFfmpegForTheRigsThatConvertAudio(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "contrib", "boost-bootstrap.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var packages []string
	for _, line := range strings.Split(string(script), "\n") {
		if rest, ok := strings.CutPrefix(line, "PKGS="); ok {
			packages = strings.Fields(strings.Trim(rest, `"`))
		}
	}
	if len(packages) == 0 {
		t.Fatal("contrib/boost-bootstrap.sh has no PKGS line")
	}
	for _, want := range []string{"ffmpeg", "git", "tmux", "jq", "ripgrep", "wireguard-tools"} {
		found := false
		for _, p := range packages {
			found = found || p == want
		}
		if !found {
			t.Errorf("the packages a Boost installs lack %s: %v", want, packages)
		}
	}
}

// bootstrapPackagesLine runs contrib/boost-bootstrap.sh --dry-run on a box where
// no package is installed, with a vault that holds the given rigs/ files (none
// when rigs is nil), and returns the apt-get install line of its packages step.
func bootstrapPackagesLine(t *testing.T, rigs map[string]string) (line string, pkgs []string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash to run the bootstrap with")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "contrib", "boost-bootstrap.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(text), "\n") {
		if rest, ok := strings.CutPrefix(l, "PKGS="); ok {
			pkgs = strings.Fields(strings.Trim(rest, `"`))
		}
	}
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	if rigs != nil {
		if err := os.MkdirAll(filepath.Join(vault, "rigs"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range rigs {
			if err := os.WriteFile(filepath.Join(vault, "rigs", name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	bin := filepath.Join(dir, "bin")
	home := filepath.Join(dir, "home")
	for _, d := range []string{bin, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// a box with nothing installed: dpkg-query finds no package
	if err := os.WriteFile(filepath.Join(bin, "dpkg-query"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// a sudo that notes what it was asked and does nothing: a read of a root-only
	// file on this host must never reach the real sudo (mw-gq6.1594).
	sudoCalls := filepath.Join(dir, "sudo-calls")
	stub := "#!/bin/sh\necho \"$*\" >>" + sudoCalls + "\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "root")
	cmd, err := bootstrapScriptCmd(script, []string{
		"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "BOOST_VAULT=" + vault,
		"BOOST_HOST=cloud9", "BOOST_WG_ADDRESS=10.88.0.9", "BOOST_BEADS_HOST=10.88.0.1",
		"BOOST_WG_HUB_PUBKEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"BOOST_ROOT=" + root,
	}, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	// the run stops at the vault step (the temp vault is no checkout); the
	// packages step is printed first.
	out, _ := cmd.CombinedOutput()
	if calls, err := os.ReadFile(sudoCalls); err == nil {
		for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
			for _, arg := range strings.Fields(call) {
				if strings.HasPrefix(arg, "/") && !strings.HasPrefix(arg, "//") && !strings.HasPrefix(arg, root+"/") { // "//p" is sed's own
					t.Errorf("the dry run asked sudo to read a path of this host: %q (BOOST_ROOT is not the prefix of every read)", call)
				}
			}
		}
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "would: apt-get install") {
			line = strings.TrimSpace(l)
			break
		}
	}
	if line == "" {
		t.Fatalf("the dry run printed no apt-get install line:\n%s", out)
	}
	return line, pkgs
}

func countWord(line, word string) int {
	n := 0
	for _, f := range strings.Fields(line) {
		if f == word {
			n++
		}
	}
	return n
}

// TestBootstrapInstallsTheSystemPackagesOfTheRigsInTheVault: a rig's file in the
// vault may list system_packages, and the packages step installs the union of
// those and mw's own, each once (mw-gq6.1396).
func TestBootstrapInstallsTheSystemPackagesOfTheRigsInTheVault(t *testing.T) {
	line, pkgs := bootstrapPackagesLine(t, map[string]string{
		"lampas.toml":  "files_expected = true\nsystem_packages = [\"ffmpeg\", \"sox\"]\nsite_url = \"https://x/\"\n",
		"cairn.toml":   "files_expected = true\n",
		"voicey.toml":  "system_packages = [\n  \"espeak\", # speech\n  \"fontconfig\",\n]\n",
		"strange.toml": "# system_packages = [\"nope\"]\nnote = \"system_packages = [\\\"nope2\\\"]\"\n",
	})
	if got := countWord(line, "ffmpeg"); got != 1 {
		t.Errorf("ffmpeg appears %d times, want once: %s", got, line)
	}
	for _, want := range append(append([]string{}, pkgs...), "sox", "espeak", "fontconfig") {
		if countWord(line, want) != 1 {
			t.Errorf("%s is not named once: %s", want, line)
		}
	}
	for _, not := range []string{"nope", "nope2"} {
		if countWord(line, not) != 0 {
			t.Errorf("%s is named though no rig lists it: %s", not, line)
		}
	}
}

// TestBootstrapPackagesAreMwsOwnWhenNoRigListsAny: a rig file with no
// system_packages key, or a vault with no rigs/ folder, changes nothing.
func TestBootstrapPackagesAreMwsOwnWhenNoRigListsAny(t *testing.T) {
	for name, rigs := range map[string]map[string]string{
		"a rig file without the key": {"cairn.toml": "files_expected = true\n"},
		"no rigs folder":             nil,
	} {
		line, pkgs := bootstrapPackagesLine(t, rigs)
		want := "would: apt-get install -y --no-install-recommends " + strings.Join(pkgs, " ")
		if line != want {
			t.Errorf("%s: line = %q, want %q", name, line, want)
		}
	}
}

// bootstrapScriptCmd is the one way a test runs contrib/boost-bootstrap.sh whole:
// the script reads /etc/wireguard/wg0.conf and more with `sudo -n` under
// BOOST_ROOT, and with it unset that is this host's own file, so env must name
// BOOST_ROOT as a folder under the temp dir (mw-gq6.1594).
func bootstrapScriptCmd(script string, env []string, args ...string) (*exec.Cmd, error) {
	root := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "BOOST_ROOT="); ok {
			root = v
		}
	}
	if root == "" {
		return nil, errBootRootUnset
	}
	if !strings.HasPrefix(filepath.Clean(root), filepath.Clean(os.TempDir())+string(filepath.Separator)) {
		return nil, errBootRootNotTemp
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = env
	return cmd, nil
}

var (
	errBootRootUnset   = errors.New("BOOST_ROOT is unset: the script would read this host's real /etc and /root through sudo -n")
	errBootRootNotTemp = errors.New("BOOST_ROOT is not under the temp dir: the script would read a real path of this host")
)

// TestBootstrapScriptCmdRefusesARunThatCouldReadTheHostsRoot: a run of the whole
// script without BOOST_ROOT, or with one outside the temp dir, is refused.
func TestBootstrapScriptCmdRefusesARunThatCouldReadTheHostsRoot(t *testing.T) {
	temp := filepath.Join(t.TempDir(), "root")
	for name, tc := range map[string]struct {
		env  []string
		want error
	}{
		"unset":     {[]string{"HOME=/h"}, errBootRootUnset},
		"empty":     {[]string{"BOOST_ROOT="}, errBootRootUnset},
		"the host":  {[]string{"BOOST_ROOT=/"}, errBootRootNotTemp},
		"elsewhere": {[]string{"BOOST_ROOT=/etc"}, errBootRootNotTemp},
		"a temp":    {[]string{"BOOST_ROOT=" + temp}, nil},
	} {
		if _, err := bootstrapScriptCmd("s.sh", tc.env); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

// TestEveryTestThatRunsTheWholeBootstrapScriptGoesThroughBootstrapScriptCmd reads
// the test sources of this package: none builds its own bash command on the
// script, so none can leave BOOST_ROOT unset (mw-gq6.1594).
func TestEveryTestThatRunsTheWholeBootstrapScriptGoesThroughBootstrapScriptCmd(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	needle := "exec.Command(\"bash\", " + "script"
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, needle) && !strings.Contains(line, "append([]string{script}") {
				t.Errorf("%s runs the bootstrap script itself: %s; use bootstrapScriptCmd", f, strings.TrimSpace(line))
			}
		}
	}
}

// homeGuardedLine is the millwright [after_landing] line of the home: make build,
// then the scorer's install where its unit is present, a no-op where it is not.
const homeGuardedLine = `make build && { [ ! -f "$HOME/.config/systemd/user/mw-scorer.service" ] || sh contrib/scorer/install.sh; }`

// afterLandingFunctions are what config_lines and s_config's after-landing step read.
var afterLandingFunctions = []string{"rig_list", "table_line", "config_table", "parts_table", "config_parts", "session_table", "config_session", "after_landing_line", "config_lines", "has_after_landing", "with_after_landing"}

// exportedHome writes the vault file mw config export-boost writes from a home
// whose millwright [after_landing] line is line (none when line is empty), by
// the command itself, and returns the file's path.
func exportedHome(t *testing.T, line string) string {
	t.Helper()
	tables, err := domain.BoostTablesOf(mustParseTOML(t, "[tests]\nmillwright = \"make test\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	tables.AfterLandingMillwright = line
	path := filepath.Join(t.TempDir(), "boost-config.toml")
	if err := os.WriteFile(path, []byte(tables.Text()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustParseTOML(t *testing.T, text string) *domain.ConfigTOML {
	t.Helper()
	file, err := domain.ParseConfigTOML(text)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// boostAfterLanding is the millwright [after_landing] line of a config.toml a
// new Boost named host is given, read the way mw reads it.
func boostAfterLanding(t *testing.T, vaultFile, host string) string {
	t.Helper()
	config := bootstrapRun(t, afterLandingFunctions, "config_lines",
		"TABLES_FILE="+vaultFile, "RIG_NAMES=", "RIG=/rig", "BOOST_VAULT=/v", "BOOST_HOST="+host, "BOOST_CAP=2", "BOOST_BEADS_HOST=x", "BOOST_RIGS_DIR=/r")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".config", "mw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "mw", "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := mwconfig.AfterLanding()
	if err != nil {
		t.Fatalf("a new Boost's config does not read: %v\n%s", err, config)
	}
	return lines["millwright"]
}

// TestBootstrapGivesANewBoostTheHomesMillwrightAfterLandingLine: the config a new
// Boost is written holds the line the home's export carries, whole, and not a
// hard-coded make build, which made every new box differ from the home and raise
// after-landing-agrees on every host (mw-gq6.1790).
func TestBootstrapGivesANewBoostTheHomesMillwrightAfterLandingLine(t *testing.T) {
	if got := boostAfterLanding(t, exportedHome(t, homeGuardedLine), "cloud1"); got != homeGuardedLine {
		t.Errorf("a new Boost's [after_landing] millwright = %q, want the home's %q", got, homeGuardedLine)
	}
	// A home that names none leaves the default, which is what a host with no key runs.
	if got := boostAfterLanding(t, exportedHome(t, ""), "cloud1"); got != "make build" {
		t.Errorf("with no line on the home a new Boost's line = %q, want make build", got)
	}
}

// TestBootstrapAddsTheHomesMillwrightAfterLandingLineToAnExistingConfigWithNone:
// an existing config with no millwright key gets the home's line, every other
// line as it was, and one that has a key is left alone.
func TestBootstrapAddsTheHomesMillwrightAfterLandingLineToAnExistingConfigWithNone(t *testing.T) {
	vault := exportedHome(t, homeGuardedLine)
	existing := filepath.Join(t.TempDir(), "config.toml")
	old := "host = \"cloud1\"\n\n[after_landing]\nlampas = \"mine\"\n"
	if err := os.WriteFile(existing, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got := bootstrapRun(t, afterLandingFunctions, "with_after_landing "+existing, "TABLES_FILE="+vault, "RIG_NAMES=", "RIG=/rig")
	parsed, err := domain.ParseConfigTOML(got)
	if err != nil {
		t.Fatalf("the config does not parse: %v\n%s", err, got)
	}
	literal, _ := parsed.Lookup("after_landing", "millwright")
	if line, _ := domain.TOMLString(literal); line != homeGuardedLine {
		t.Errorf("the added line = %q, want the home's %q\n%s", line, homeGuardedLine, got)
	}
	if !strings.Contains(got, "lampas = \"mine\"\n") || !strings.HasPrefix(got, "host = \"cloud1\"\n") {
		t.Errorf("a line of the existing config was changed:\n%s", got)
	}
}

// TestAfterLandingAgreesPassesForTwoBoostsAndTheHomeMadeByTheBootstrap: two boxes
// bootstrapped from the home's export and the home itself leave the same
// fingerprint of the millwright line, so the check reads ok on each (mw-gq6.1790).
func TestAfterLandingAgreesPassesForTwoBoostsAndTheHomeMadeByTheBootstrap(t *testing.T) {
	vault := exportedHome(t, homeGuardedLine)
	lines := map[string]map[string]string{
		"laptop": {"millwright": homeGuardedLine},
		"cloud1": {"millwright": boostAfterLanding(t, vault, "cloud1")},
		"cloud2": {"millwright": boostAfterLanding(t, vault, "cloud2")},
	}
	for _, host := range []string{"laptop", "cloud1", "cloud2"} {
		notes := apptest.NewFakeDoctorNotes()
		for other, own := range lines {
			if other != host {
				_ = notes.SetNote(context.Background(), application.AfterLandingKey(other), application.AfterLandingFingerprints(own))
			}
		}
		check := doctor.NewAfterLandingAgrees(host, notes)
		check.Own = func() (map[string]string, error) { return lines[host], nil }
		check.Hosts = func(context.Context) ([]string, error) { return []string{"laptop", "cloud1", "cloud2"}, nil }
		if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
			t.Errorf("after-landing-agrees on %s = %s (%s), want ok", host, verdict, reason)
		}
	}
}

// TestBootstrapGivesABoostTheShadowParts: the vault file's [shadow_parts.<rig>]
// tables of the rigs a Boost has are written into a new config after the gate's
// parts, each table's lines in order, so a shadow run the home sends there
// splits as it does on the home (mw-svhwiaj.31).
func TestBootstrapGivesABoostTheShadowParts(t *testing.T) {
	vault := filepath.Join(t.TempDir(), "boost-config.toml")
	gate := "[test_parts.lampas]\n\"install\" = \"npm ci\"\n"
	shadow := "[shadow_parts.lampas]\n\"install\" = \"npm ci\"\n\"vitest 2/2\" = \"npx vitest run --shard 2/2\"\n\"vitest 1/2\" = \"npx vitest run --shard 1/2\"\n"
	if err := os.WriteFile(vault, []byte("# header\n\n"+gate+"\n"+shadow+"\n[shadow_parts.other]\n\"x\" = \"never cloned\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"TABLES_FILE=" + vault, "RIG_NAMES=lampas", "RIG=/rig"}

	got := bootstrapRun(t, []string{"rig_list", "parts_table", "config_parts"}, "config_parts", env...)
	if want := "\n" + gate + "\n" + shadow; got != want {
		t.Errorf("a new Boost's parts = %q, want %q", got, want)
	}

	// A config made before the table was exported gets it on a re-run (s_config),
	// every line it had kept.
	dir := t.TempDir()
	old := "host = \"cloud1\"\n\n[rigs]\nlampas = \"/r/lampas\"\n\n" + gate + "\n[after_landing]\nmillwright = \"make build\"\n"
	existing := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(existing, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	stubs := "step() { :; }; skip() { :; }; note() { :; }; act() { :; }; put() { printf '%s\\n' \"$3\" >\"$2\"; }\n"
	functions := []string{"rig_list", "table_line", "config_table", "parts_table", "config_parts", "session_table", "config_session", "after_landing_line", "config_lines",
		"has_table", "with_table", "has_after_landing", "with_after_landing", "config_host", "with_host", "s_config"}
	bootstrapRun(t, functions, stubs+"s_config", append(env, "MW_DIR="+dir, "BOOST_VAULT=/v", "BOOST_HOST=cloud1", "BOOST_CAP=2", "BOOST_BEADS_HOST=x", "BOOST_RIGS_DIR=/r")...)
	written, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(written), old) || !strings.Contains(string(written), "\n"+shadow) || strings.Count(string(written), "[test_parts.lampas]") != 1 {
		t.Errorf("an existing config did not get the [shadow_parts.lampas] table alone:\n%s", written)
	}
}

// TestBootstrapGivesABoostTheShortGateTables: a new Boost's config holds the
// home's [related_tests], [always_run] and [data_parts.<rig>] of the rigs it
// has and of no other, as the export writes them; an existing one gets the
// tables it lacks, every line it had kept, and one that has them is left as it
// is (mw-svhwiaj.39).
func TestBootstrapGivesABoostTheShortGateTables(t *testing.T) {
	home, err := domain.BoostTablesOf(mustParseTOML(t, "[related_tests]\nlampas = \"npm run test:reached -- {files}\"\nother = \"never cloned\"\n\n"+
		"[always_run]\nlampas = [\"tests/a.test.ts\", \"tests/b.test.ts\"]\nother = [\"never-cloned\"]\n\n"+
		"[data_parts.lampas]\npaths = [\"data/**\"]\ncommand = \"npx vitest run data\"\n\n"+
		"[data_parts.other]\npaths = [\"never-cloned\"]\ncommand = \"c\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	vault := filepath.Join(t.TempDir(), "boost-config.toml")
	if err := os.WriteFile(vault, []byte(home.Text()), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"TABLES_FILE=" + vault, "RIG_NAMES=lampas", "RIG=/rig", "BOOST_VAULT=/v", "BOOST_HOST=cloud1", "BOOST_CAP=2", "BOOST_BEADS_HOST=x", "BOOST_RIGS_DIR=/r"}
	related := "[related_tests]\nlampas = \"npm run test:reached -- {files}\"\n"
	always := "[always_run]\nlampas = [\"tests/a.test.ts\", \"tests/b.test.ts\"]\n"
	data := "[data_parts.lampas]\npaths = [\"data/**\"]\ncommand = \"npx vitest run data\"\n"
	check := func(what, got string) {
		t.Helper()
		for _, want := range []string{"\n" + related, "\n" + always, "\n" + data} {
			if strings.Count(got, want) != 1 {
				t.Errorf("%s does not hold %q once:\n%s", what, want, got)
			}
		}
		if strings.Contains(got, "never") {
			t.Errorf("%s holds a table of a rig the Boost has not:\n%s", what, got)
		}
		if _, err := domain.ParseConfigTOML(got); err != nil {
			t.Errorf("%s does not parse: %v\n%s", what, err, got)
		}
	}

	functions := []string{"rig_list", "table_line", "config_table", "parts_table", "config_parts", "session_table", "config_session", "after_landing_line", "config_lines"}
	check("a new Boost's config", bootstrapRun(t, functions, "config_lines", env...))

	dir := t.TempDir()
	existing := filepath.Join(dir, "config.toml")
	functions = append(functions, "has_table", "with_table", "has_after_landing", "with_after_landing", "config_host", "with_host", "s_config")
	stubs := "step() { :; }; skip() { :; }; note() { :; }; act() { :; }; put() { printf '%s\\n' \"$3\" >\"$2\"; }\n"
	rerun := func(config string) string {
		t.Helper()
		if err := os.WriteFile(existing, []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
		bootstrapRun(t, functions, stubs+"s_config", append(env, "MW_DIR="+dir)...)
		written, err := os.ReadFile(existing)
		if err != nil {
			t.Fatal(err)
		}
		return string(written)
	}
	old := "host = \"cloud1\"\n\n[rigs]\nlampas = \"/r/lampas\"\n\n[after_landing]\nmillwright = \"make build\"\n"
	got := rerun(old)
	if !strings.HasPrefix(got, old) {
		t.Errorf("a line of the existing config was changed:\n%s", got)
	}
	check("an existing config that had none", got)

	mine := old + "\n[related_tests]\nlampas = \"mine\"\n\n[always_run]\nlampas = [\"mine\"]\n\n[data_parts.lampas]\npaths = [\"mine\"]\ncommand = \"mine\"\n"
	if got := rerun(mine); got != mine {
		t.Errorf("a config that has the three tables was edited:\n%s", got)
	}

	// A header with a comment, or a quoted rig, is that table's header: a second
	// one would leave a config that does not parse.
	spelled := old + "\n[related_tests] # mine\nlampas = \"mine\"\n\n[always_run]\nlampas = [\"mine\"]\n\n[data_parts.\"lampas\"]  # mine\npaths = [\"mine\"]\ncommand = \"mine\"\n"
	if got := rerun(spelled); got != spelled {
		t.Errorf("a config whose headers are spelled another way was edited:\n%s", got)
	}
}
