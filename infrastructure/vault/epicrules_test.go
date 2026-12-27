package vault_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

func writeRigFile(t *testing.T, dir, rig, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "rigs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rigs", rig+".toml"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEpicRequirementsAreReadFromTheRigsFileInTheVault(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "spell-forge", "# what a spell-forge epic needs\nepic_sections = [\"Demo\"]\nepic_last_story_labels = ['demo']  # last\n")

	got, err := v.EpicRequirements(context.Background(), "spell-forge")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{Sections: []string{"Demo"}, LastStoryLabels: []string{"demo"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}

	// Another host reads the same clone and gets the same answer.
	again, err := vault.New(dir).EpicRequirements(context.Background(), "spell-forge")
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Errorf("a second reader got %+v, %v", again, err)
	}
}

func TestAddingASectionNameEnforcesItWithNoCodeChange(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	epic := domain.EpicShape{Description: "## Demo\nshow it"}

	writeRigFile(t, dir, "spell-forge", `epic_sections = ["Demo"]`)
	rules, _ := v.EpicRequirements(context.Background(), "spell-forge")
	if short := rules.Check(epic); len(short) != 0 {
		t.Fatalf("an epic with a Demo section meets [Demo]: %v", short)
	}

	// The Governor adds a second name to the list in the vault; nothing is rebuilt.
	writeRigFile(t, dir, "spell-forge", "epic_sections = [\n  \"Demo\",\n  \"Rollback\",\n]\n")
	rules, err := v.EpicRequirements(context.Background(), "spell-forge")
	if err != nil {
		t.Fatalf("reading the longer list: %v", err)
	}
	short := rules.Check(epic)
	if len(short) != 1 || short[0].Name != "Rollback" {
		t.Errorf("the same epic must now lack Rollback, got %v", short)
	}
}

func TestARigWithNoFileOrNoKeysIsUnchecked(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	got, err := v.EpicRequirements(context.Background(), "millwright")
	if err != nil || got.Any() {
		t.Errorf("a rig with no file: %+v, %v", got, err)
	}
	writeRigFile(t, dir, "empty", "# nothing required\n")
	got, err = v.EpicRequirements(context.Background(), "empty")
	if err != nil || got.Any() {
		t.Errorf("a rig whose file lists nothing: %+v, %v", got, err)
	}
}

func TestAMisspeltKeyOrARigNameOutsideTheVaultIsRefused(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "spell-forge", `epic_section = ["Demo"]`)
	if _, err := v.EpicRequirements(context.Background(), "spell-forge"); err == nil || !strings.Contains(err.Error(), "epic_section") {
		t.Errorf("a misspelt key must be named in the refusal, got %v", err)
	}
	if _, err := v.EpicRequirements(context.Background(), "../seats"); err == nil {
		t.Error("a rig name reaching outside the vault must be refused")
	}
	writeRigFile(t, dir, "bare", `epic_sections = [Demo]`)
	if _, err := v.EpicRequirements(context.Background(), "bare"); err == nil {
		t.Error("an unquoted name must be refused")
	}
}

func TestAGuestRigsFileNamesItsOwnerAndStillRefusesAnUnknownKey(t *testing.T) {
	dir := t.TempDir()
	v := vault.New(dir)

	writeRigFile(t, dir, "argus", "# Luke's rig\nguest = \"Luke\"  # A32\nepic_sections = [\"Demo\"]\n")
	got, err := v.EpicRequirements(context.Background(), "argus")
	if err != nil {
		t.Fatalf("reading a guest rig's file: %v", err)
	}
	want := domain.EpicRequirements{Sections: []string{"Demo"}, Guest: "Luke"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	writeRigFile(t, dir, "argus", "guest = 'Luke (lukeaverywhite-alt)'\n")
	got, err = v.EpicRequirements(context.Background(), "argus")
	if err != nil || got.Guest != "Luke (lukeaverywhite-alt)" {
		t.Errorf("single quotes and parentheses: got %+v, %v", got, err)
	}

	writeRigFile(t, dir, "argus", "guest = Luke\n")
	if _, err := v.EpicRequirements(context.Background(), "argus"); err == nil {
		t.Error("expected an unquoted owner to be an error")
	}

	writeRigFile(t, dir, "argus", "gest = \"Luke\"\n")
	if _, err := v.EpicRequirements(context.Background(), "argus"); err == nil || !strings.Contains(err.Error(), "gest") {
		t.Errorf("expected an unknown key to be an error naming it, got %v", err)
	}
}

func TestARigsFileNamesTheFilesWhoseVersionLandingRaises(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "version_files = [\"package.json\", \"package-lock.json\"]  # the patch at landing\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{VersionFiles: []string{"package.json", "package-lock.json"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
	if got.Any() {
		t.Errorf("version_files is no requirement of an epic, but Any() = true")
	}

	// A list over several lines, beside the other keys.
	writeRigFile(t, dir, "whisper-hid", "epic_sections = [\"Demo\"]\nversion_files = [\n  \"pwa/package.json\",\n  \"pwa/package-lock.json\",\n]\n")
	got, err = v.EpicRequirements(context.Background(), "whisper-hid")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want = domain.EpicRequirements{Sections: []string{"Demo"}, VersionFiles: []string{"pwa/package.json", "pwa/package-lock.json"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
}

func TestVersionFilesStillRefusesAnUnknownKeyAndAPathOutsideTheRig(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	writeRigFile(t, dir, "lampas", "version_files = [\"package.json\"]\nversion_file = [\"package.json\"]\n")
	if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "version_file") {
		t.Errorf("a misspelt key beside version_files: err = %v, want it to name the key", err)
	}

	for _, bad := range []string{`["/etc/passwd"]`, `["../package.json"]`, `["a/../../b.json"]`} {
		writeRigFile(t, dir, "lampas", "version_files = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "version_files") {
			t.Errorf("version_files = %s: err = %v, want a refusal naming version_files", bad, err)
		}
	}
}

func TestARigsFileNamesTheChangelogFilesALandingWrites(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "version_files = [\"package.json\"]\nchangelog_files = [\"public/changelog.json\", \"CHANGELOG.md\"]\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{VersionFiles: []string{"package.json"}, ChangelogFiles: []string{"public/changelog.json", "CHANGELOG.md"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
	if got.Any() {
		t.Errorf("changelog_files is no requirement of an epic, but Any() = true")
	}

	for _, bad := range []string{`["/etc/passwd.md"]`, `["../CHANGELOG.md"]`, `["changelog.txt"]`} {
		writeRigFile(t, dir, "lampas", "changelog_files = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "changelog_files") {
			t.Errorf("changelog_files = %s: err = %v, want a refusal naming changelog_files", bad, err)
		}
	}
}

func TestARigsFileNamesItsPublicURLAndRefusesOneThatIsNotAnHTTPSAddress(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "public_url = \"https://github.com/Jonathan-A-White/lampas/\" # public\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := (domain.EpicRequirements{PublicURL: "https://github.com/Jonathan-A-White/lampas"}); !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
	if got.Any() {
		t.Errorf("public_url is no requirement of an epic, but Any() = true")
	}

	for _, bad := range []string{`github.com/x/y`, `"http://github.com/x/y"`, `["https://github.com/x/y"]`} {
		writeRigFile(t, dir, "lampas", "public_url = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "public_url") {
			t.Errorf("public_url = %s: err = %v, want a refusal naming public_url", bad, err)
		}
	}
}

func TestARigsFileNamesItsSiteAndHealthzURLsForMwVerifyAndRefusesAnythingElse(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "leaderboard", "site_url = \"https://jonah.allmymind.org/\" # the board\nhealthz_url = \"https://jonah.allmymind.org/api/leaderboard/healthz\"\n")

	got, err := v.EpicRequirements(context.Background(), "leaderboard")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{SiteURL: "https://jonah.allmymind.org/", HealthzURL: "https://jonah.allmymind.org/api/leaderboard/healthz"}
	if !reflect.DeepEqual(got, want) || got.Any() {
		t.Errorf("requirements = %+v (Any %v), want %+v and no epic requirement", got, got.Any(), want)
	}

	for _, key := range []string{"site_url", "healthz_url"} {
		for _, bad := range []string{`jonah.allmymind.org`, `["https://jonah.allmymind.org/"]`, `"ftp://x"`} {
			writeRigFile(t, dir, "leaderboard", key+" = "+bad+"\n")
			if _, err := v.EpicRequirements(context.Background(), "leaderboard"); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s = %s: err = %v, want a refusal naming %s", key, bad, err, key)
			}
		}
	}
}

func TestARigsFileSaysWhetherItExpectsAFilesKeyAndRefusesAnythingElse(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	for written, want := range map[string]bool{"files_expected = true # busy\n": true, "files_expected = false\n": false} {
		writeRigFile(t, dir, "lampas", written)
		got, err := v.EpicRequirements(context.Background(), "lampas")
		if err != nil {
			t.Fatalf("%q: reading the rig's file: %v", written, err)
		}
		if got.FilesExpected != want {
			t.Errorf("%q: FilesExpected = %v, want %v", written, got.FilesExpected, want)
		}
		if got.Any() {
			t.Errorf("files_expected is no requirement of an epic, but Any() = true")
		}
	}

	for _, bad := range []string{`yes`, `"true"`, `[true]`, ``} {
		writeRigFile(t, dir, "lampas", "files_expected = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "files_expected") {
			t.Errorf("files_expected = %s: err = %v, want a refusal naming files_expected", bad, err)
		}
	}
}

func TestARigsFileSaysWhetherItReleasesOnPathSetAndReadsAsTodayWithoutTheKey(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	for written, want := range map[string]bool{"release_on_path = true # trial\n": true, "release_on_path = false\n": false, "files_expected = true\n": false} {
		writeRigFile(t, dir, "lampas", written)
		got, err := v.EpicRequirements(context.Background(), "lampas")
		if err != nil {
			t.Fatalf("%q: reading the rig's file: %v", written, err)
		}
		if got.ReleaseOnPath != want {
			t.Errorf("%q: ReleaseOnPath = %v, want %v", written, got.ReleaseOnPath, want)
		}
		if got.Any() {
			t.Errorf("release_on_path is no requirement of an epic, but Any() = true")
		}
	}

	// A rig's file without the key reads exactly as it did.
	writeRigFile(t, dir, "lampas", "files_expected = true\nepic_sections = [\"Demo\"]\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{FilesExpected: true, Sections: []string{"Demo"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a file without release_on_path reads %+v, want %+v", got, want)
	}

	for _, bad := range []string{`yes`, `"true"`, `[true]`, ``} {
		writeRigFile(t, dir, "lampas", "release_on_path = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "release_on_path") {
			t.Errorf("release_on_path = %s: err = %v, want a refusal naming release_on_path", bad, err)
		}
	}

	// A landing's lenient read still takes the key.
	writeRigFile(t, dir, "lampas", "release_on_path = true\n")
	if _, unknown, err := v.LandingRequirements(context.Background(), "lampas"); err != nil || len(unknown) != 0 {
		t.Errorf("a landing read of release_on_path = true: unknown %v, err %v; want neither", unknown, err)
	}
}

func TestARigsFileSaysWhetherItsSuiteRunsNightlyAndUnderWhichEpic(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	writeRigFile(t, dir, "lampas", "nightly_suite = true # every night\nsuite_epic = \"mw-x\"\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := (domain.EpicRequirements{NightlySuite: true, SuiteEpic: "mw-x"}); !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
	if got.Any() {
		t.Errorf("nightly_suite and suite_epic are no requirement of an epic, but Any() = true")
	}

	writeRigFile(t, dir, "lampas", "nightly_suite = false\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || got.NightlySuite {
		t.Errorf("nightly_suite = false: %+v, %v; want it off", got, err)
	}

	for key, bads := range map[string][]string{
		"nightly_suite": {`"yes"`, `yes`, `"true"`, `[true]`, ``},
		"suite_epic":    {`mw-x`, `""`, `["mw-x"]`, `"mw x"`, `"../x"`},
	} {
		for _, bad := range bads {
			writeRigFile(t, dir, "lampas", key+" = "+bad+"\n")
			if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s = %s: err = %v, want a refusal naming %s", key, bad, err, key)
			}
		}
	}
}

func TestALandingReadsPastAKeyThisMwDoesNotKnowButNotPastABadKnownOne(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	ctx := context.Background()
	writeRigFile(t, dir, "lampas", "version_files = [\"package.json\"]\nsome_future_key = true\nfuture_list = [\n  \"a\", # one\n  \"b\"\n]\nlater_text = \"x\"\n")

	got, unknown, err := v.LandingRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("a landing's read stopped at an unknown key: %v", err)
	}
	if want := []string{"package.json"}; !reflect.DeepEqual(got.VersionFiles, want) {
		t.Errorf("version files = %v, want %v", got.VersionFiles, want)
	}
	if want := []string{"some_future_key", "future_list", "later_text"}; !reflect.DeepEqual(unknown, want) {
		t.Errorf("unknown keys = %v, want %v", unknown, want)
	}

	// Outside a landing the same file is still refused, as before.
	if _, err := v.EpicRequirements(ctx, "lampas"); err == nil || !strings.Contains(err.Error(), "some_future_key") {
		t.Errorf("the strict read = %v, want the refusal naming some_future_key", err)
	}

	// A malformed value of a key it knows, or a line that is no key at all, still stops a landing.
	for _, bad := range []string{"version_files = package.json\n", "version_files = [\"/etc/passwd\"]\n", "some_future_key = true\nnot a line\n", "files_expected = maybe\n"} {
		writeRigFile(t, dir, "lampas", bad)
		if _, _, err := v.LandingRequirements(ctx, "lampas"); err == nil {
			t.Errorf("a landing read %q without complaint", bad)
		}
	}
}

func TestARigsFileListsTheSharedDocsALandingMergesByUnion(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "union_merge_files = [\"ATTRIBUTION.md\", \"docs/*.md\"]\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := []string{"ATTRIBUTION.md", "docs/*.md"}; !reflect.DeepEqual(got.UnionMergeFiles, want) {
		t.Errorf("union merge files = %v, want %v", got.UnionMergeFiles, want)
	}
	if got.Any() {
		t.Errorf("union_merge_files is no requirement of an epic, but Any() = true")
	}

	// A landing of an older mw sets the key aside as one it does not know; this
	// one reads it.
	landing, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || len(unknown) != 0 || !reflect.DeepEqual(landing.UnionMergeFiles, got.UnionMergeFiles) {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}

	for _, bad := range []string{`["/etc/passwd"]`, `["../CLAUDE.md"]`, `["docs/[.md"]`, `"ATTRIBUTION.md"`} {
		writeRigFile(t, dir, "lampas", "union_merge_files = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "union_merge_files") {
			t.Errorf("union_merge_files = %s: err = %v, want a refusal naming union_merge_files", bad, err)
		}
	}
}

func TestARigsFileSetsHowItsStoriesLand(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	ctx := context.Background()
	writeRigFile(t, dir, "lampas", "landing = \"batch\"\nbatch_every = \"45m\"\nbatch_min = 3\nbatch_max = 8\nbatch_fixer_model = \"opus\"\nbatch_fixer_effort = \"max\"\nbatch_fixer_turns = 90\n")

	want := domain.LandingSettings{Mode: domain.LandingBatch, BatchEvery: 45 * time.Minute, BatchMin: 3, BatchMax: 8,
		FixerModel: "opus", FixerEffort: "max", FixerTurns: 90}
	got, err := v.EpicRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if have := got.LandingSettings(); have != want {
		t.Errorf("landing settings = %+v, want %+v", have, want)
	}
	if len(got.Warnings) != 0 || got.Any() {
		t.Errorf("warnings = %v, Any() = %v, want neither", got.Warnings, got.Any())
	}

	// A landing reads the same seven keys as known ones, not as unknown.
	landing, unknown, err := v.LandingRequirements(ctx, "lampas")
	if err != nil || len(unknown) != 0 || landing.LandingSettings() != want {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}
}

func TestARigWithoutLandingKeysLandsEachWithTheDefaults(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	ctx := context.Background()
	want := domain.LandingSettings{Mode: domain.LandingEach, BatchEvery: 30 * time.Minute, BatchMin: 2, BatchMax: 6,
		FixerModel: "sonnet", FixerEffort: "high", FixerTurns: 60}

	// A rig with no file, and a rig whose file says nothing of landing.
	got, err := v.EpicRequirements(ctx, "no-file")
	if err != nil || got.LandingSettings() != want {
		t.Errorf("a rig with no file: %+v, %v, want %+v", got.LandingSettings(), err, want)
	}
	writeRigFile(t, dir, "lampas", "version_files = [\"package.json\"]\n")
	got, err = v.EpicRequirements(ctx, "lampas")
	if err != nil || got.LandingSettings() != want || len(got.Warnings) != 0 {
		t.Errorf("a rig with another key: %+v, warnings %v, %v, want %+v", got.LandingSettings(), got.Warnings, err, want)
	}
}

func TestAnUnknownLandingValueReadsAsEachWithAWarningNotAnError(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	ctx := context.Background()
	writeRigFile(t, dir, "lampas", "landing = \"rush\"\n")

	got, err := v.EpicRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("an unknown landing value stopped the read: %v", err)
	}
	if mode := got.LandingSettings().Mode; mode != domain.LandingEach {
		t.Errorf("landing = %q, want each", mode)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "rush") || !strings.Contains(got.Warnings[0], "landing") {
		t.Errorf("warnings = %v, want one naming landing and rush", got.Warnings)
	}

	landing, unknown, err := v.LandingRequirements(ctx, "lampas")
	if err != nil || len(unknown) != 0 || landing.LandingSettings().Mode != domain.LandingEach || len(landing.Warnings) != 1 {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}

	// A value of another batch key that does not make sense falls back to its default, with a warning, just as lenient.
	writeRigFile(t, dir, "lampas", "batch_every = \"soon\"\nbatch_min = 0\nbatch_max = many\nbatch_fixer_turns = -4\nbatch_fixer_model = \"\"\nlanding = batch\n")
	got, err = v.EpicRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("a nonsense batch value stopped the read: %v", err)
	}
	if want := (domain.EpicRequirements{}).LandingSettings(); got.LandingSettings() != want {
		t.Errorf("landing settings = %+v, want the defaults %+v", got.LandingSettings(), want)
	}
	if len(got.Warnings) != 6 {
		t.Errorf("warnings = %v, want six", got.Warnings)
	}
}

func TestARigsFileListsTheTimingTestsALandingGateLeavesOut(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "timing_tests = [\"tests/timing/**\", \"**/*.timing.test.ts\"]\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := []string{"tests/timing/**", "**/*.timing.test.ts"}; !reflect.DeepEqual(got.TimingTests, want) {
		t.Errorf("timing tests = %v, want %v", got.TimingTests, want)
	}
	if got.Any() {
		t.Errorf("timing_tests is no requirement of an epic, but Any() = true")
	}

	writeRigFile(t, dir, "lampas", "union_merge_files = [\"docs/*.md\"]\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || len(got.TimingTests) != 0 {
		t.Errorf("a file without the key read %v, %v; want none", got.TimingTests, err)
	}

	// A landing reads the key, and still reads past one it does not know.
	writeRigFile(t, dir, "lampas", "timing_tests = [\"a/**\"]\nfuture_key = [\"x\"]\n")
	landing, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || !reflect.DeepEqual(unknown, []string{"future_key"}) || !reflect.DeepEqual(landing.TimingTests, []string{"a/**"}) {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}

	for _, bad := range []string{`"x"`, `["/etc/*"]`, `["../x"]`, `["a/[.ts"]`} {
		writeRigFile(t, dir, "lampas", "timing_tests = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "timing_tests") {
			t.Errorf("timing_tests = %s: err = %v, want a refusal naming timing_tests", bad, err)
		}
	}
}

func TestTimingTestsOfEveryRigAreReadAndAnUnreadableFileIsLeftOut(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "timing_tests = [\"tests/timing/**\"]\n")
	writeRigFile(t, dir, "spell-forge", "epic_sections = [\"Demo\"]\n")
	writeRigFile(t, dir, "broken", "timing_tests = \"x\"\n")
	got := v.TimingTests(context.Background())
	if want := map[string][]string{"lampas": {"tests/timing/**"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("timing tests = %v, want %v", got, want)
	}
	if got := vault.New(t.TempDir()).TimingTests(context.Background()); len(got) != 0 {
		t.Errorf("a vault with no rigs gave %v", got)
	}
}

func TestARigsFileKeepsItsCapacityFactsForMwDoctorAndRefusesAValueThatIsNoWholeNumber(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "leaderboard", "capacity_viewers = 300 # the trunk-or-treat crowd\ncapacity_sse_cap = 500\ncapacity_nginx_worker_connections = 1024\ncapacity_memory_free_mb = 800\n")

	got, err := v.EpicRequirements(context.Background(), "leaderboard")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.Capacity{ExpectedViewers: 300, SSECap: 500, NginxWorkerConnections: 1024, MemoryFreeMB: 800}
	if got.Capacity != want || got.Any() {
		t.Errorf("capacity = %+v (Any %v), want %+v and no epic requirement", got.Capacity, got.Any(), want)
	}

	for _, key := range []string{"capacity_viewers", "capacity_sse_cap", "capacity_nginx_worker_connections", "capacity_memory_free_mb"} {
		for _, bad := range []string{`"many"`, `0`, `-3`, `1.5`} {
			writeRigFile(t, dir, "leaderboard", key+" = "+bad+"\n")
			if _, err := v.EpicRequirements(context.Background(), "leaderboard"); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s = %s: err = %v, want a refusal naming %s", key, bad, err, key)
			}
		}
	}
}

// A rig's file may give its Builders a longer Bash call: builder_call = "55m",
// ten to 55 minutes. A file without the key reads as none (mw-t5shinh.14).
func TestARigsFileMayGiveItsBuildersALongerCallAndRefusesOneOutOfRange(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "builder_call = \"55m\"\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if got.BuilderCall != 55*time.Minute {
		t.Errorf("builder_call = %v, want 55m", got.BuilderCall)
	}
	if got.Any() {
		t.Errorf("builder_call is no requirement of an epic, but Any() = true")
	}
	writeRigFile(t, dir, "lampas", "builder_call = \"10m\"\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || got.BuilderCall != 10*time.Minute {
		t.Errorf("10m read as %v, %v", got.BuilderCall, err)
	}

	writeRigFile(t, dir, "lampas", "union_merge_files = [\"docs/*.md\"]\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || got.BuilderCall != 0 {
		t.Errorf("a file without the key read %v, %v; want none", got.BuilderCall, err)
	}

	for _, bad := range []string{`"9m"`, `"56m"`, `"soon"`, `55m`, `""`} {
		writeRigFile(t, dir, "lampas", "# a comment\nbuilder_call = "+bad+"\n")
		_, err := v.EpicRequirements(context.Background(), "lampas")
		if err == nil || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), "builder_call") {
			t.Errorf("builder_call = %s: err = %v, want a refusal naming line 2 and builder_call", bad, err)
		}
	}

	// Every rig's call, by rig name, leaves out a rig that gives none and a file
	// that cannot be read.
	writeRigFile(t, dir, "lampas", "builder_call = \"55m\"\n")
	writeRigFile(t, dir, "millwright", "nightly_suite = true\n")
	writeRigFile(t, dir, "broken", "builder_call = \"soon\"\n")
	if calls := v.BuilderCalls(context.Background()); !reflect.DeepEqual(calls, map[string]time.Duration{"lampas": 55 * time.Minute}) {
		t.Errorf("builder calls = %v, want only lampas at 55m", calls)
	}
}

func TestARigsFileNamesItsSuiteHostAndHowOftenItRunsThereAndRefusesTheRest(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	writeRigFile(t, dir, "lampas", "nightly_suite = true\nsuite_every = \"6h\" # four runs a day\nsuite_host = \"desktop\"\n")
	for name, read := range map[string]func() (domain.EpicRequirements, error){
		"strict": func() (domain.EpicRequirements, error) { return v.EpicRequirements(context.Background(), "lampas") },
		"lenient": func() (domain.EpicRequirements, error) {
			got, _, err := v.LandingRequirements(context.Background(), "lampas")
			return got, err
		},
	} {
		got, err := read()
		if err != nil {
			t.Fatalf("%s read: %v", name, err)
		}
		if got.SuiteEvery != 6*time.Hour || got.SuiteHost != "desktop" || !got.NightlySuite {
			t.Errorf("%s read: %+v, want suite_every 6h and suite_host desktop", name, got)
		}
		if got.Any() {
			t.Errorf("%s read: suite_every and suite_host are no requirement of an epic, but Any() = true", name)
		}
	}

	for _, bad := range []string{
		"suite_host = \"desktop\"\n",                        // a host and no interval
		"suite_every = \"6h\"\n",                            // an interval and no host
		"suite_every = \"59m\"\nsuite_host = \"desktop\"\n", // under an hour
		"suite_every = \"0s\"\nsuite_host = \"desktop\"\n",
		"suite_every = 6\nsuite_host = \"desktop\"\n",
		"suite_every = \"soon\"\nsuite_host = \"desktop\"\n",
		"suite_every = \"6h\"\nsuite_host = \"\"\n",
		"suite_every = \"6h\"\nsuite_host = desktop\n",
		"suite_every = \"6h\"\nsuite_host = [\"desktop\"]\n",
	} {
		writeRigFile(t, dir, "lampas", bad)
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil {
			t.Errorf("strict read of %q: no refusal", bad)
		}
		if _, _, err := v.LandingRequirements(context.Background(), "lampas"); err == nil {
			t.Errorf("lenient read of %q: no refusal", bad)
		}
	}

	// A rig that names neither key reads as before.
	writeRigFile(t, dir, "lampas", "nightly_suite = true\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || got.SuiteEvery != 0 || got.SuiteHost != "" {
		t.Errorf("neither key: %+v, %v", got, err)
	}
}

// A rig's file keeps the share of its running stories that are features, the
// bounds the loop may move it between, and the floor of features kept ready
// (plans/balance-2026-11-19, S2). A file without the keys reads as none.
func TestFeatureShareKeysAreReadFromARigsFile(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "feature_share = 0.6 # his word\nfeature_share_min = 0.4\nfeature_share_max = 0.8\nfeature_floor = 5\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if got.FeatureShare != 0.6 || got.FeatureShareMin != 0.4 || got.FeatureShareMax != 0.8 || got.FeatureFloor != 5 || got.Any() {
		t.Errorf("feature keys = %v %v %v %v (Any %v), want 0.6 0.4 0.8 5 and no epic requirement",
			got.FeatureShare, got.FeatureShareMin, got.FeatureShareMax, got.FeatureFloor, got.Any())
	}

	writeRigFile(t, dir, "lampas", "feature_share = 0.6\n")
	if got, err = v.EpicRequirements(context.Background(), "lampas"); err != nil || got.FeatureShare != 0.6 || got.FeatureShareMin != 0 || got.FeatureFloor != 0 {
		t.Errorf("the share alone: %+v, %v", got, err)
	}

	writeRigFile(t, dir, "lampas", "epic_sections = [\"Demo\"]\n")
	if got, err = v.EpicRequirements(context.Background(), "lampas"); err != nil || got.FeatureShare != 0 {
		t.Errorf("without the keys: share = %v, %v, want 0", got.FeatureShare, err)
	}

	// A landing reads the keys too, and does not set them aside as unknown.
	writeRigFile(t, dir, "lampas", "feature_share = 0.6\nfeature_floor = 5\n")
	got, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || len(unknown) != 0 || got.FeatureShare != 0.6 || got.FeatureFloor != 5 {
		t.Errorf("a landing read: %+v, unknown %v, %v", got, unknown, err)
	}
}

func TestFeatureShareKeysRefuseAValueOutOfRange(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	for _, key := range []string{"feature_share", "feature_share_min", "feature_share_max"} {
		for _, bad := range []string{`"most"`, `0`, `-0.1`, `1.5`, `60%`} {
			writeRigFile(t, dir, "lampas", key+" = "+bad+"\n")
			if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s = %s: err = %v, want a refusal naming %s", key, bad, err, key)
			}
		}
	}
	writeRigFile(t, dir, "lampas", "feature_share = 1\n")
	if got, err := v.EpicRequirements(context.Background(), "lampas"); err != nil || got.FeatureShare != 1 {
		t.Errorf("feature_share = 1: %v, %v, want it read", got.FeatureShare, err)
	}
	for _, bad := range []string{`"five"`, `0`, `-3`, `1.5`} {
		writeRigFile(t, dir, "lampas", "feature_floor = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "feature_floor") {
			t.Errorf("feature_floor = %s: err = %v, want a refusal naming feature_floor", bad, err)
		}
	}
}

func TestFeatureShareMustLieFromItsMinimumToItsMaximumAndTheRefusalNamesBothKeys(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	cases := []struct {
		file string
		keys []string
	}{
		{"feature_share = 0.9\nfeature_share_max = 0.8\n", []string{"feature_share", "feature_share_max"}},
		{"feature_share = 0.3\nfeature_share_min = 0.4\n", []string{"feature_share", "feature_share_min"}},
		{"feature_share_min = 0.8\nfeature_share_max = 0.4\n", []string{"feature_share_min", "feature_share_max"}},
	}
	for _, c := range cases {
		writeRigFile(t, dir, "lampas", c.file)
		_, err := v.EpicRequirements(context.Background(), "lampas")
		if err == nil {
			t.Errorf("%q: read, want a refusal", c.file)
			continue
		}
		for _, key := range c.keys {
			if !strings.Contains(err.Error(), key+" =") {
				t.Errorf("%q: %v does not name %s", c.file, err, key)
			}
		}
	}
	// A share on a bound, and a share with no bound set, are read.
	for _, ok := range []string{"feature_share = 0.8\nfeature_share_max = 0.8\n", "feature_share = 0.4\nfeature_share_min = 0.4\nfeature_share_max = 0.8\n", "feature_share = 0.9\n"} {
		writeRigFile(t, dir, "lampas", ok)
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err != nil {
			t.Errorf("%q: %v, want it read", ok, err)
		}
	}
}

func TestARigsFileReadsTermsTitleAndRefusesWhatIsNoRegularExpression(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)

	writeRigFile(t, dir, "sermon-index", "terms_title = \"^sermon-index: source \" # a new web source\n")
	got, err := v.EpicRequirements(context.Background(), "sermon-index")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if got.TermsTitle != "^sermon-index: source" {
		t.Errorf("TermsTitle = %q, want the quoted expression", got.TermsTitle)
	}
	if got.Any() {
		t.Errorf("terms_title is no requirement of an epic, but Any() = true")
	}

	for _, bad := range []string{`^source`, `"(unclosed"`, `["a", "b"]`} {
		writeRigFile(t, dir, "sermon-index", "terms_title = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "sermon-index"); err == nil || !strings.Contains(err.Error(), "terms_title") {
			t.Errorf("terms_title = %s: err = %v, want a refusal naming terms_title", bad, err)
		}
	}
}

func TestARigsFileNamesTheChangelogCheckAsOneCommandLine(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", `changelog_check = 'npm ci && npx vitest run -t "shown, text" # not a comment'  # a comment`+"\n")

	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	want := domain.EpicRequirements{ChangelogCheck: `npm ci && npx vitest run -t "shown, text" # not a comment`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requirements = %+v, want %+v", got, want)
	}
	if got.Any() {
		t.Errorf("changelog_check is no requirement of an epic, but Any() = true")
	}

	for _, bad := range []string{`npm test`, `""`, `["npm test"]`, `"npm ci", "npm test"`} {
		writeRigFile(t, dir, "lampas", "changelog_check = "+bad+"\n")
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "changelog_check") {
			t.Errorf("changelog_check = %s: err = %v, want a refusal naming changelog_check", bad, err)
		}
	}
}

func TestARigsFileNamesTheHostsThatHoldItsDataAndTheFilesTheyHold(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "data_hosts = [\"laptop\", \"desktop\"]\ndata_files = [\"docs/lxx-report.md\", \"docs/lxx-align/**\"]\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := []string{"laptop", "desktop"}; !reflect.DeepEqual(got.DataHosts, want) {
		t.Errorf("data hosts = %v, want %v", got.DataHosts, want)
	}
	if want := []string{"docs/lxx-report.md", "docs/lxx-align/**"}; !reflect.DeepEqual(got.DataFiles, want) {
		t.Errorf("data files = %v, want %v", got.DataFiles, want)
	}
	if got.Any() {
		t.Errorf("data_hosts is no requirement of an epic, but Any() = true")
	}
	if !got.NeedsDataHost("cloud1", "docs/lxx-align/gen.txt") || got.NeedsDataHost("laptop", "docs/lxx-report.md") || got.NeedsDataHost("cloud1", "docs/other.md") {
		t.Errorf("NeedsDataHost does not say the data files need a data host, and nothing else")
	}

	// A landing reads the keys too.
	landing, _, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || !reflect.DeepEqual(landing.DataHosts, []string{"laptop", "desktop"}) {
		t.Errorf("a landing read %+v, %v", landing, err)
	}

	for _, bad := range []string{
		"data_hosts = [\"laptop\"]\n",
		"data_files = [\"docs/x.md\"]\n",
		"data_hosts = [\"laptop\"]\ndata_files = [\"/etc/*\"]\n",
		"data_hosts = [\"lap top\"]\ndata_files = [\"a\"]\n",
	} {
		writeRigFile(t, dir, "lampas", bad)
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil || !strings.Contains(err.Error(), "data_") {
			t.Errorf("%q: err = %v, want a refusal naming data_hosts or data_files", bad, err)
		}
	}
}

func TestARigsFileNamesTheTermsOfAStoryOnlyTheLaptopCanRun(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "laptop_only_terms = [\"lxx:rechoose\", \"lxx:ship\", \"data/raw\"]\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := []string{"lxx:rechoose", "lxx:ship", "data/raw"}; !reflect.DeepEqual(got.LaptopOnlyTerms, want) {
		t.Errorf("laptop only terms = %v, want %v", got.LaptopOnlyTerms, want)
	}
	if got.Any() {
		t.Errorf("laptop_only_terms is no requirement of an epic, but Any() = true")
	}
	landing, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || len(unknown) != 0 || !reflect.DeepEqual(landing.LaptopOnlyTerms, got.LaptopOnlyTerms) {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}

	for _, bad := range []string{"laptop_only_terms = \"lxx:ship\"\n"} {
		writeRigFile(t, dir, "lampas", bad)
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestARigsFileNamesTheLinkLineRunBeforeItsNamedTests(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	writeRigFile(t, dir, "lampas", "named_tests_link = \"npm run lxx:link\"\n")
	writeRigFile(t, dir, "another", "guest = \"Luke\"\n")
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if got.NamedTestsLink != "npm run lxx:link" {
		t.Errorf("named tests link = %q, want %q", got.NamedTestsLink, "npm run lxx:link")
	}
	if got.Any() {
		t.Errorf("named_tests_link is no requirement of an epic, but Any() = true")
	}
	landing, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || len(unknown) != 0 || landing.NamedTestsLink != got.NamedTestsLink {
		t.Errorf("a landing read %+v, unknown %v, %v", landing, unknown, err)
	}
	if links, want := v.NamedTestsLinks(context.Background()), map[string]string{"lampas": "npm run lxx:link"}; !reflect.DeepEqual(links, want) {
		t.Errorf("the links of the rigs = %v, want %v", links, want)
	}

	for _, bad := range []string{"named_tests_link = [\"npm run lxx:link\"]\n", "named_tests_link = \"\"\n", "named_tests_link = npm\n"} {
		writeRigFile(t, dir, "lampas", bad)
		if _, err := v.EpicRequirements(context.Background(), "lampas"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestEpicRulesReadBatchHosts(t *testing.T) {
	dir := aVault(t)
	v := vault.New(dir)
	ctx := context.Background()

	writeRigFile(t, dir, "lampas", "data_hosts = [\"laptop\", \"desktop\"]\ndata_files = [\"docs/lxx-report.md\"]\nbatch_hosts = [\"cloud1\", \"cloud2\"]\n")
	got, err := v.EpicRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if want := []string{"cloud1", "cloud2"}; !reflect.DeepEqual(got.BatchHosts, want) {
		t.Errorf("batch hosts = %v, want %v", got.BatchHosts, want)
	}
	if want := []string{"laptop", "desktop"}; !reflect.DeepEqual(got.DataHosts, want) {
		t.Errorf("data hosts = %v, want %v (batch_hosts must leave them alone)", got.DataHosts, want)
	}
	if want := []string{"cloud1", "cloud2"}; !reflect.DeepEqual(got.BatchLandHosts(), want) {
		t.Errorf("hosts a batch may land on = %v, want %v", got.BatchLandHosts(), want)
	}
	if got.Any() {
		t.Errorf("batch_hosts is no requirement of an epic, but Any() = true")
	}
	landing, _, err := v.LandingRequirements(ctx, "lampas")
	if err != nil || !reflect.DeepEqual(landing.BatchHosts, []string{"cloud1", "cloud2"}) {
		t.Errorf("a landing read %+v, %v", landing, err)
	}

	// Absent, it defaults to data_hosts.
	writeRigFile(t, dir, "lampas", "data_hosts = [\"laptop\", \"desktop\"]\ndata_files = [\"docs/lxx-report.md\"]\n")
	got, err = v.EpicRequirements(ctx, "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if len(got.BatchHosts) != 0 {
		t.Errorf("batch hosts = %v, want none named", got.BatchHosts)
	}
	if want := []string{"laptop", "desktop"}; !reflect.DeepEqual(got.BatchLandHosts(), want) {
		t.Errorf("hosts a batch may land on = %v, want data_hosts %v", got.BatchLandHosts(), want)
	}

	// batch_hosts does not need data_hosts or data_files.
	writeRigFile(t, dir, "lampas", "batch_hosts = [\"cloud1\"]\n")
	if got, err = v.EpicRequirements(ctx, "lampas"); err != nil || !reflect.DeepEqual(got.BatchLandHosts(), []string{"cloud1"}) {
		t.Errorf("batch_hosts alone: %+v, %v", got, err)
	}

	for _, bad := range []string{"batch_hosts = [\"lap top\"]\n", "batch_hosts = \"cloud1\"\n"} {
		writeRigFile(t, dir, "lampas", bad)
		if _, err := v.EpicRequirements(ctx, "lampas"); err == nil || !strings.Contains(err.Error(), "batch_hosts") {
			t.Errorf("%q: err = %v, want a refusal naming batch_hosts", bad, err)
		}
	}
}

func TestARigsFileSaysWhyItHasNoShortRunAndAnEmptyWhyIsRefusedByAStrictRead(t *testing.T) {
	dir := t.TempDir()
	writeRigFile(t, dir, "millwright", `no_short_run = "its landings reach every slow test, anyway" # not this`+"\n")
	for _, rig := range []string{"postern", "argus"} {
		writeRigFile(t, dir, rig, `no_short_run = ""`+"\n")
	}
	rules := vault.New(dir)
	ctx := context.Background()

	strict, err := rules.EpicRequirements(ctx, "millwright")
	if err != nil {
		t.Fatalf("reading strictly: %v", err)
	}
	lenient, unknown, err := rules.LandingRequirements(ctx, "millwright")
	if err != nil || len(unknown) != 0 {
		t.Fatalf("reading leniently: %v, unknown keys %v", err, unknown)
	}
	for read, got := range map[string]string{"strict": strict.NoShortRun, "lenient": lenient.NoShortRun} {
		if want := "its landings reach every slow test, anyway"; got != want {
			t.Errorf("the %s read's NoShortRun = %q, want %q", read, got, want)
		}
	}

	if _, err := rules.EpicRequirements(ctx, "postern"); err == nil || !strings.Contains(err.Error(), "no_short_run is empty") {
		t.Errorf("a strict read of an empty no_short_run = %v, want it refused", err)
	}
	// It stops no landing: the lenient read warns and reads no why.
	got, _, err := rules.LandingRequirements(ctx, "argus")
	if err != nil || got.NoShortRun != "" || len(got.Warnings) != 1 {
		t.Errorf("a lenient read of an empty no_short_run = %q, warnings %v, error %v", got.NoShortRun, got.Warnings, err)
	}
}
