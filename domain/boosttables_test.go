package domain

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func mustParse(t *testing.T, text string) *ConfigTOML {
	t.Helper()
	file, err := ParseConfigTOML(text)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestBoostTablesOfReadsOnlyTestsAndChangedSpecs(t *testing.T) {
	home := mustParse(t, `vault = "/v"

[rigs]
argus = "/h/argus"

[tests]
argus = "npm test"
lampas = 'npm ci && TZ=UTC npm test'

[changed_specs]
lampas = "npm run build && npx playwright test {specs}"

[after_landing]
millwright = "make build"
`)
	got, err := BoostTablesOf(home)
	if err != nil {
		t.Fatal(err)
	}
	want := BoostTables{Lines: map[string]map[string]string{
		"tests":         {"argus": "npm test", "lampas": "npm ci && TZ=UTC npm test"},
		"changed_specs": {"lampas": "npm run build && npx playwright test {specs}"},
		"named_tests":   {},
	}, Parts: map[string][]BoostPart{}, AfterLandingMillwright: "make build"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The home's millwright [after_landing] line, whole, is what a Boost copies, and
// no other rig's: a deploy line of another rig names the home's own hosts and keys
// (mw-gq6.1790).
func TestBoostTablesCarryTheHomesMillwrightAfterLandingLineAlone(t *testing.T) {
	guarded := `make build && { [ ! -f "$HOME/.config/systemd/user/mw-scorer.service" ] || sh contrib/scorer/install.sh; }`
	home := mustParse(t, "[after_landing]\nmillwright = 'make build && { [ ! -f \"$HOME/.config/systemd/user/mw-scorer.service\" ] || sh contrib/scorer/install.sh; }'\nlampas = \"npm run deploy\"\n")
	tables, err := BoostTablesOf(home)
	if err != nil {
		t.Fatal(err)
	}
	if tables.AfterLandingMillwright != guarded {
		t.Fatalf("got %q, want %q", tables.AfterLandingMillwright, guarded)
	}
	text := tables.Text()
	if strings.Contains(text, "lampas") {
		t.Errorf("another rig's after-landing line is exported:\n%s", text)
	}
	back, err := BoostTablesOf(mustParse(t, text))
	if err != nil {
		t.Fatalf("the text does not parse: %v\n%s", err, text)
	}
	if back.AfterLandingMillwright != guarded {
		t.Errorf("the text reads back as %q, want %q:\n%s", back.AfterLandingMillwright, guarded, text)
	}
	if none, _ := BoostTablesOf(mustParse(t, "[tests]\nargus = \"x\"\n")); none.AfterLandingMillwright != "" || strings.Contains(none.Text(), "[after_landing]") {
		t.Errorf("a home with no millwright line exports one: %q", none.Text())
	}
	if _, err := BoostTablesOf(mustParse(t, "[after_landing]\nmillwright = 5\n")); err == nil {
		t.Errorf("a millwright line that is not a string is not refused")
	}
	vault := BoostTables{}
	if got := BoostTablesDrift(tables, vault); !reflect.DeepEqual(got, []string{"[after_landing] millwright: missing"}) {
		t.Errorf("drift when the vault lacks it = %q", got)
	}
	vault.AfterLandingMillwright = "make build"
	if got := BoostTablesDrift(tables, vault); !reflect.DeepEqual(got, []string{"[after_landing] millwright: differs"}) {
		t.Errorf("drift when the vault's differs = %q", got)
	}
	if got := BoostTablesDrift(BoostTables{}, tables); !reflect.DeepEqual(got, []string{"[after_landing] millwright: not on the home"}) {
		t.Errorf("drift when the home has none = %q", got)
	}
	if got := BoostTablesDrift(tables, tables); len(got) != 0 {
		t.Errorf("level tables drift: %q", got)
	}
}

func TestBoostTablesOfRefusesALineThatIsNotAString(t *testing.T) {
	_, err := BoostTablesOf(mustParse(t, "[tests]\nargus = 5\n"))
	if err == nil || !strings.Contains(err.Error(), "argus") {
		t.Fatalf("expected an error naming argus, got %v", err)
	}
}

func TestBoostTablesTextIsOneLinePerRigInEachTable(t *testing.T) {
	tables := BoostTables{Lines: map[string]map[string]string{
		"tests": {"millwright": "make test", "argus": `npm test -- --grep "a\b"`, "weird": "true"},
	}}
	text := tables.Text()
	if !strings.HasPrefix(text, "#") {
		t.Fatalf("expected the file to open with its header comment, got %q", text)
	}
	body := text[strings.Index(text, "\n[tests]\n")+1:]
	want := "[tests]\n" +
		`argus = "npm test -- --grep \"a\\b\""` + "\n" +
		`millwright = "make test"` + "\n" +
		`weird = "true"` + "\n" +
		"\n[changed_specs]\n" +
		"\n[named_tests]\n"
	if body != want {
		t.Fatalf("got\n%s\nwant\n%s", body, want)
	}
	back, err := BoostTablesOf(mustParse(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Lines["tests"], tables.Lines["tests"]) || len(back.Lines["changed_specs"]) != 0 {
		t.Fatalf("the text does not read back as the tables: %v", back)
	}
}

func TestBoostTablesTextKeepsACommandOnOneLine(t *testing.T) {
	text := BoostTables{Lines: map[string]map[string]string{"tests": {"argus": "npm ci\nnpm test"}}}.Text()
	if !strings.Contains(text, `argus = "npm ci\u000Anpm test"`+"\n") {
		t.Fatalf("expected the command on one line, got %q", text)
	}
}

func TestBoostTablesDriftNamesEachRigMissingDifferentOrExtra(t *testing.T) {
	home := BoostTables{Lines: map[string]map[string]string{
		"tests":         {"argus": "npm test", "postern": "npm ci && npm test", "millwright": "make test"},
		"changed_specs": {"lampas": "npx playwright test {specs}"},
	}}
	vault := BoostTables{Lines: map[string]map[string]string{
		"tests": {"postern": "npm test", "millwright": "make test", "gone": "make"},
	}}
	want := []string{
		"[tests] argus: missing",
		"[tests] gone: not on the home",
		"[tests] postern: differs",
		"[changed_specs] lampas: missing",
	}
	if got := BoostTablesDrift(home, vault); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := BoostTablesDrift(home, home); len(got) != 0 {
		t.Fatalf("level tables drift: %q", got)
	}
}

const homeWithParts = `[tests]
lampas = "npm test"

[test_parts.lampas]
"install" = "npm ci"
"vitest 2/2" = "npx vitest run --shard 2/2"
"vitest 1/2" = "npx vitest run --shard 1/2"

[test_parts.postern]
"shots" = 'npm run gate:shots'

[heavy_net]
postern = true
`

func TestBoostTablesOfReadsTestPartsInTheOrderTheFileHasThem(t *testing.T) {
	got, err := BoostTablesOf(mustParse(t, homeWithParts))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]BoostPart{
		"lampas": {
			{"install", "npm ci"},
			{"vitest 2/2", "npx vitest run --shard 2/2"},
			{"vitest 1/2", "npx vitest run --shard 1/2"},
		},
		"postern": {{"shots", "npm run gate:shots"}},
	}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Fatalf("got %v, want %v", got.Parts, want)
	}
}

func TestBoostTablesOfRefusesATestPartThatIsNotAString(t *testing.T) {
	_, err := BoostTablesOf(mustParse(t, "[test_parts.lampas]\n\"install\" = 5\n"))
	if err == nil || !strings.Contains(err.Error(), "install") {
		t.Fatalf("expected an error naming install, got %v", err)
	}
}

func TestBoostTablesTextWritesEachRigsPartsAfterTheLinesAndReadsBack(t *testing.T) {
	tables, err := BoostTablesOf(mustParse(t, homeWithParts))
	if err != nil {
		t.Fatal(err)
	}
	text := tables.Text()
	body := text[strings.Index(text, "\n[test_parts.lampas]\n")+1:]
	want := "[test_parts.lampas]\n" +
		`"install" = "npm ci"` + "\n" +
		`"vitest 2/2" = "npx vitest run --shard 2/2"` + "\n" +
		`"vitest 1/2" = "npx vitest run --shard 1/2"` + "\n" +
		"\n[test_parts.postern]\n" +
		`"shots" = "npm run gate:shots"` + "\n"
	if body != want {
		t.Fatalf("got\n%s\nwant\n%s", body, want)
	}
	back, err := BoostTablesOf(mustParse(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Parts, tables.Parts) {
		t.Fatalf("the text does not read back as the parts: %v", back.Parts)
	}
}

func TestBoostTablesDriftNamesATestPartsTableMissingDifferentOrExtra(t *testing.T) {
	home := BoostTables{Parts: map[string][]BoostPart{
		"lampas":  {{"a", "1"}, {"b", "2"}},
		"postern": {{"a", "1"}},
		"argus":   {{"a", "1"}},
	}}
	vault := BoostTables{Parts: map[string][]BoostPart{
		"lampas": {{"b", "2"}, {"a", "1"}},
		"argus":  {{"a", "1"}},
		"gone":   {{"a", "1"}},
	}}
	want := []string{
		"[test_parts.gone]: not on the home",
		"[test_parts.lampas]: differs",
		"[test_parts.postern]: missing",
	}
	if got := BoostTablesDrift(home, vault); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

const levelVaultText = `# header
[tests]
lampas = "npm ci && npm test"
postern = "make test"

[changed_specs]
lampas = "npx playwright test {specs}"

[test_parts.lampas]
"unit" = "npm test"
"e2e" = "npx playwright test"

[test_parts.postern]
"gate" = "make gate"
`

func levelVault(t *testing.T) BoostTables {
	t.Helper()
	tables, err := BoostTablesOf(mustParse(t, levelVaultText))
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func TestLevelBoostConfigAppendsATableAndLinesTheConfigLacksAndChangesNoOtherByte(t *testing.T) {
	config := "vault = \"/v\" # mine\nhost = \"cloud1\"\n\n[rigs]\nmillwright = \"/m\"\nlampas = \"/l\"\npostern = \"/p\"\n\n[tests]\nlampas = \"npm ci && npm test\"\n\n[test_parts.lampas]\n\"unit\" = \"npm test\"\n\"e2e\" = \"npx playwright test\"\n"
	out, appended, differing, err := LevelBoostConfig(config, levelVault(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(differing) != 0 {
		t.Errorf("differing = %v, want none", differing)
	}
	wantAppended := []string{"[tests] postern", "[changed_specs] lampas", "[test_parts.postern]"}
	if !reflect.DeepEqual(appended, wantAppended) {
		t.Errorf("appended = %v, want %v", appended, wantAppended)
	}
	for _, line := range strings.Split(strings.TrimSuffix(config, "\n"), "\n") {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("the line %q was lost from\n%s", line, out)
		}
	}
	if !strings.HasSuffix(out, "\n[test_parts.postern]\n\"gate\" = \"make gate\"\n") {
		t.Errorf("the postern parts table is not appended whole at the end:\n%s", out)
	}
	parsed := mustParse(t, out)
	got, err := BoostTablesOf(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if got.Lines["tests"]["postern"] != "make test" || got.Lines["changed_specs"]["lampas"] != "npx playwright test {specs}" {
		t.Errorf("the lines were not appended: %+v", got.Lines)
	}

	again, appended, differing, err := LevelBoostConfig(out, levelVault(t))
	if err != nil || again != out || len(appended) != 0 || len(differing) != 0 {
		t.Errorf("a second run changed %q (appended %v, differing %v, err %v)", again, appended, differing, err)
	}
}

func TestLevelBoostConfigSaysADifferentLineAndLeavesIt(t *testing.T) {
	config := "[rigs]\nlampas = \"/l\"\n\n[tests]\nlampas = \"make test\"\n\n[test_parts.lampas]\n\"unit\" = \"npm test\"\n"
	out, appended, differing, err := LevelBoostConfig(config, levelVault(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "lampas = \"make test\"\n") || strings.Contains(out, "npm ci") {
		t.Errorf("a differing line was overwritten:\n%s", out)
	}
	want := []string{"[tests] lampas: differs", "[test_parts.lampas]: differs"}
	if !reflect.DeepEqual(differing, want) {
		t.Errorf("differing = %v, want %v", differing, want)
	}
	if !reflect.DeepEqual(appended, []string{"[changed_specs] lampas"}) {
		t.Errorf("appended = %v", appended)
	}
}

func TestLevelBoostConfigTakesOnlyTheRigsTheBoostHas(t *testing.T) {
	config := "[rigs]\nmillwright = \"/m\"\n"
	out, appended, _, err := LevelBoostConfig(config, levelVault(t))
	if err != nil || out != config || len(appended) != 0 {
		t.Errorf("a Boost with no lampas or postern took %q, %v (err %v)", out, appended, err)
	}
}

const homeWithSession = "[tests]\nargus = \"npm test\"\n\n[session]\ndeny = [\"Bash(scp *)\", 'Read(~/.ssh/**)']\n"

func TestBoostTablesOfReadsTheSessionDenyRulesInOrder(t *testing.T) {
	got, err := BoostTablesOf(mustParse(t, homeWithSession))
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasSessionDeny || !reflect.DeepEqual(got.SessionDeny, []string{"Bash(scp *)", "Read(~/.ssh/**)"}) {
		t.Errorf("got %+v", got)
	}
	none, err := BoostTablesOf(mustParse(t, "[tests]\nargus = \"npm test\"\n"))
	if err != nil || none.HasSessionDeny {
		t.Errorf("a config with no [session] deny should hold none, got %+v, %v", none, err)
	}
	if _, err := BoostTablesOf(mustParse(t, "[session]\ndeny = 5\n")); err == nil || !strings.Contains(err.Error(), "session.deny") {
		t.Errorf("a deny that is not an array of strings should be refused naming it, got %v", err)
	}
}

func TestBoostTablesTextWritesTheSessionDenyOnOneLineAndReadsBack(t *testing.T) {
	tables, err := BoostTablesOf(mustParse(t, homeWithSession))
	if err != nil {
		t.Fatal(err)
	}
	text := tables.Text()
	if want := "\n[session]\ndeny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"; !strings.HasSuffix(text, want) {
		t.Errorf("expected the text to end with %q, got:\n%s", want, text)
	}
	back, err := BoostTablesOf(mustParse(t, text))
	if err != nil || !reflect.DeepEqual(back, tables) {
		t.Errorf("the text did not read back as the tables: %+v vs %+v (%v)", back, tables, err)
	}
	// A home with no deny writes no [session] table at all.
	none, _ := BoostTablesOf(mustParse(t, "[tests]\nargus = \"npm test\"\n"))
	if strings.Contains(none.Text(), "\n[session]\n") {
		t.Errorf("expected no [session] table, got:\n%s", none.Text())
	}
}

func TestBoostTablesDriftNamesTheSessionDenyMissingDifferentOrGone(t *testing.T) {
	home, _ := BoostTablesOf(mustParse(t, homeWithSession))
	other, _ := BoostTablesOf(mustParse(t, "[session]\ndeny = [\"Bash(scp *)\"]\n"))
	reordered, _ := BoostTablesOf(mustParse(t, "[session]\ndeny = [\"Read(~/.ssh/**)\", \"Bash(scp *)\"]\n"))
	for name, c := range map[string]struct {
		home, vault BoostTables
		want        string
	}{
		"missing":   {home, BoostTables{}, "[session] deny: missing"},
		"differs":   {home, other, "[session] deny: differs"},
		"order":     {home, reordered, "[session] deny: differs"},
		"not there": {BoostTables{}, home, "[session] deny: not on the home"},
	} {
		if got := BoostTablesDrift(c.home, c.vault); !slices.Contains(got, c.want) {
			t.Errorf("%s: expected %q in %v", name, c.want, got)
		}
	}
	if got := BoostTablesDrift(home, home); len(got) != 0 {
		t.Errorf("a level deny should be no drift, got %v", got)
	}
}

func TestBoostTablesHeldDifferentlyNamesADifferingSessionDeny(t *testing.T) {
	vault, _ := BoostTablesOf(mustParse(t, homeWithSession))
	other, _ := BoostTablesOf(mustParse(t, "[session]\ndeny = [\"Bash(scp *)\"]\n"))
	reordered, _ := BoostTablesOf(mustParse(t, "[session]\ndeny = [\"Read(~/.ssh/**)\", \"Bash(scp *)\"]\n"))
	for name, here := range map[string]BoostTables{"fewer rules": other, "other order": reordered} {
		got := BoostTablesHeldDifferently(here, vault)
		want := []BoostHeld{{Key: "session.deny", Here: SessionDenyLiteral(here.SessionDeny), Vault: SessionDenyLiteral(vault.SessionDeny)}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	// A level list, a Boost without the key and a vault without it are left out:
	// sync levels what a Boost lacks.
	for name, c := range map[string]struct{ here, vault BoostTables }{
		"level":       {vault, vault},
		"boost lacks": {BoostTables{}, vault},
		"vault lacks": {vault, BoostTables{}},
		"both lack":   {BoostTables{}, BoostTables{}},
	} {
		if got := BoostTablesHeldDifferently(c.here, c.vault); len(got) != 0 {
			t.Errorf("%s: expected nothing held differently, got %+v", name, got)
		}
	}
}

const levelVaultSessionText = levelVaultText + "\n[session]\ndeny = [\"Bash(scp *)\", 'Read(~/.ssh/**)']\n"

func levelVaultWithSession(t *testing.T) BoostTables {
	t.Helper()
	tables, err := BoostTablesOf(mustParse(t, levelVaultSessionText))
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func TestLevelBoostConfigAppendsTheSessionDenyTheConfigLacks(t *testing.T) {
	wantLine := "deny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"
	for name, c := range map[string]struct{ before, after string }{
		"no session table": {
			"host = \"desktop\" # mine\n\n[rigs]\nmillwright = \"/m\"\n",
			"host = \"desktop\" # mine\n\n[rigs]\nmillwright = \"/m\"\n\n[session]\n" + wantLine},
		"a session table with no deny": {
			"[rigs]\nmillwright = \"/m\"\n\n[session]\nother = 1\n\n[tests]\nx = \"y\"\n",
			"[rigs]\nmillwright = \"/m\"\n\n[session]\nother = 1\n" + wantLine + "\n[tests]\nx = \"y\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			out, appended, differing, err := LevelBoostConfig(c.before, levelVaultWithSession(t))
			if err != nil {
				t.Fatal(err)
			}
			if out != c.after {
				t.Errorf("out =\n%q\nwant\n%q", out, c.after)
			}
			if !reflect.DeepEqual(appended, []string{"[session] deny"}) || len(differing) != 0 {
				t.Errorf("appended = %v, differing = %v", appended, differing)
			}
			again, appended, _, err := LevelBoostConfig(out, levelVaultWithSession(t))
			if err != nil || again != out || len(appended) != 0 {
				t.Errorf("a second run changed %q (appended %v, err %v)", again, appended, err)
			}
		})
	}
}

func TestLevelBoostConfigNeverEditsASessionDenyTheConfigHolds(t *testing.T) {
	same := "[rigs]\nmillwright = \"/m\"\n\n[session]\ndeny = [\"Bash(scp *)\", \"Read(~/.ssh/**)\"]\n"
	out, appended, differing, err := LevelBoostConfig(same, levelVaultWithSession(t))
	if err != nil || out != same || len(appended) != 0 || len(differing) != 0 {
		t.Errorf("the same deny: out %q, appended %v, differing %v, err %v", out, appended, differing, err)
	}
	other := "[rigs]\nmillwright = \"/m\"\n\n[session]\ndeny = [\"Bash(rm *)\"]\n"
	out, appended, differing, err = LevelBoostConfig(other, levelVaultWithSession(t))
	if err != nil || out != other || len(appended) != 0 || !reflect.DeepEqual(differing, []string{"[session] deny: differs"}) {
		t.Errorf("a differing deny: out %q, appended %v, differing %v, err %v", out, appended, differing, err)
	}
}

func TestLevelBoostConfigAppendsNoSessionDenyWhenTheVaultHoldsNone(t *testing.T) {
	config := "[rigs]\nmillwright = \"/m\"\n"
	out, appended, differing, err := LevelBoostConfig(config, levelVault(t))
	if err != nil || out != config || len(appended) != 0 || len(differing) != 0 {
		t.Errorf("out %q, appended %v, differing %v, err %v", out, appended, differing, err)
	}
}

func TestLevelBoostConfigAppendsANamedTestsLineTheConfigLacks(t *testing.T) {
	vault, err := BoostTablesOf(mustParse(t, "[named_tests]\npostern = \"npm test -- --grep {tests}\"\nlampas = \"npx vitest run -t {tests}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	config := "[rigs]\npostern = \"/p\"\nlampas = \"/l\"\n\n[named_tests]\nlampas = \"npx vitest run -t {tests}\"\n"
	out, appended, differing, err := LevelBoostConfig(config, vault)
	if err != nil || len(differing) != 0 {
		t.Fatalf("err %v, differing %v", err, differing)
	}
	if !reflect.DeepEqual(appended, []string{"[named_tests] postern"}) {
		t.Errorf("appended = %v", appended)
	}
	got, err := BoostTablesOf(mustParse(t, out))
	if err != nil || got.Lines["named_tests"]["postern"] != "npm test -- --grep {tests}" || got.Lines["named_tests"]["lampas"] != "npx vitest run -t {tests}" {
		t.Errorf("the line was not appended: %+v (%v)\n%s", got.Lines, err, out)
	}
}

// A box already made holds the old hard-coded `make build` line, or none: the
// vault's millwright [after_landing] line is named when the box holds another,
// and appended when it holds none, so after-landing-agrees reads level on it
// (mw-gq6.1791).
func TestBoostTablesHeldDifferentlyNamesAfterLanding(t *testing.T) {
	guarded := `make build && { [ ! -f "$HOME/.config/systemd/user/mw-scorer.service" ] || sh contrib/scorer/install.sh; }`
	vault := BoostTables{AfterLandingMillwright: guarded}
	here := BoostTables{AfterLandingMillwright: "make build"}
	want := []BoostHeld{{Key: "after_landing.millwright", Here: "make build", Vault: guarded}}
	if got := BoostTablesHeldDifferently(here, vault); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// Level, a box with no line and a vault with none are left out: sync appends
	// what a box lacks, and a box may hold a line the vault does not.
	for name, c := range map[string]struct{ here, vault BoostTables }{
		"level":       {vault, vault},
		"boost lacks": {BoostTables{}, vault},
		"vault lacks": {here, BoostTables{}},
	} {
		if got := BoostTablesHeldDifferently(c.here, c.vault); len(got) != 0 {
			t.Errorf("%s: expected nothing held differently, got %+v", name, got)
		}
	}

	config := "host = \"cloud1\"\n\n[rigs]\nmillwright = \"/m\"\n"
	out, appended, differing, err := LevelBoostConfig(config, vault)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(appended, []string{"[after_landing] millwright"}) || len(differing) != 0 {
		t.Errorf("appended = %v, differing = %v", appended, differing)
	}
	back, err := BoostTablesOf(mustParse(t, out))
	if err != nil || back.AfterLandingMillwright != guarded {
		t.Errorf("the line was not appended: %q (%v)\n%s", back.AfterLandingMillwright, err, out)
	}
	if !strings.HasPrefix(out, config) {
		t.Errorf("a byte of the config changed:\n%s", out)
	}
	again, appended, _, err := LevelBoostConfig(out, vault)
	if err != nil || again != out || len(appended) != 0 {
		t.Errorf("a second run changed %q (appended %v, err %v)", again, appended, err)
	}

	// A line the config holds is never edited, only named.
	old := config + "\n[after_landing]\nmillwright = \"make build\"\n"
	out, appended, differing, err = LevelBoostConfig(old, vault)
	if err != nil || out != old || len(appended) != 0 || !reflect.DeepEqual(differing, []string{"[after_landing] millwright: differs"}) {
		t.Errorf("a differing line: out %q, appended %v, differing %v, err %v", out, appended, differing, err)
	}
}

// A shadow run the home sends to another host splits there as it does on the
// home only when the host holds the rig's [shadow_parts.<rig>] table, so the
// table is exported, compared and levelled as [test_parts.<rig>] is, its parts
// in their order (mw-svhwiaj.31).
func TestBoostTablesCarryShadowParts(t *testing.T) {
	gate := "[test_parts.lampas]\n\"install\" = \"npm ci\"\n\"vitest\" = \"npx vitest run\"\n"
	shadow := "[shadow_parts.lampas]\n\"install\" = \"npm ci\"\n\"vitest 2/2\" = \"npx vitest run --shard 2/2\"\n\"vitest 1/2\" = \"npx vitest run --shard 1/2\"\n"
	home, err := BoostTablesOf(mustParse(t, gate+"\n"+shadow))
	if err != nil {
		t.Fatal(err)
	}
	text := home.Text()
	if !strings.Contains(text, "\n"+gate+"\n"+shadow) {
		t.Fatalf("the exported text lacks the [shadow_parts.lampas] table after the gate's parts:\n%s", text)
	}
	if !strings.Contains(BoostTablesHeader, "[shadow_parts.<rig>]") {
		t.Errorf("the header does not name [shadow_parts.<rig>]: %s", BoostTablesHeader)
	}
	vault, err := BoostTablesOf(mustParse(t, text))
	if err != nil {
		t.Fatalf("the text does not parse: %v\n%s", err, text)
	}
	if got := BoostTablesDrift(home, vault); len(got) != 0 {
		t.Errorf("the text read back drifts from the home: %q", got)
	}

	without, _ := BoostTablesOf(mustParse(t, gate))
	other, _ := BoostTablesOf(mustParse(t, gate+"\n[shadow_parts.lampas]\n\"vitest\" = \"npx vitest run\"\n"))
	for _, c := range []struct {
		home, vault BoostTables
		want        string
	}{
		{home, without, "[shadow_parts.lampas]: missing"},
		{home, other, "[shadow_parts.lampas]: differs"},
		{without, home, "[shadow_parts.lampas]: not on the home"},
	} {
		if got := BoostTablesDrift(c.home, c.vault); !reflect.DeepEqual(got, []string{c.want}) {
			t.Errorf("drift = %q, want %q", got, c.want)
		}
	}
	held := BoostTablesHeldDifferently(other, vault)
	if len(held) != 1 || held[0].Key != "shadow_parts.lampas" {
		t.Errorf("a differing [shadow_parts.lampas] is held as %v", held)
	}

	config := "[rigs]\nlampas = \"/r/lampas\"\n\n" + gate
	out, appended, differing, err := LevelBoostConfig(config, vault)
	if err != nil {
		t.Fatal(err)
	}
	if out != config+"\n"+shadow || !reflect.DeepEqual(appended, []string{"[shadow_parts.lampas]"}) || len(differing) != 0 {
		t.Errorf("levelling a config with no [shadow_parts.lampas]: appended %q, differing %q:\n%s", appended, differing, out)
	}
	mine := config + "\n[shadow_parts.lampas]\n\"vitest\" = \"mine\"\n"
	out, appended, differing, err = LevelBoostConfig(mine, vault)
	if err != nil {
		t.Fatal(err)
	}
	if out != mine || len(appended) != 0 || !reflect.DeepEqual(differing, []string{"[shadow_parts.lampas]: differs"}) {
		t.Errorf("a [shadow_parts.lampas] the config holds: appended %q, differing %q:\n%s", appended, differing, out)
	}
	if _, err := BoostTablesOf(mustParse(t, "[shadow_parts.lampas]\n\"install\" = 5\n")); err == nil {
		t.Errorf("a shadow part that is not a string is not refused")
	}
}
