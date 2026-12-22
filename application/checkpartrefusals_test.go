package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// aBranchOfFiles is a branch's changes: the files it adds, the docs it changes
// (by path, with their text) and the lockfile lines it changes.
type aBranchOfFiles struct {
	added []application.AddedFile
	docs  map[string]string
	lines []application.DiffLine
}

func (b aBranchOfFiles) ChangedFiles(context.Context, string, string, string) ([]string, error) {
	var paths []string
	for path := range b.docs {
		paths = append(paths, path)
	}
	return paths, nil
}

func (b aBranchOfFiles) AddedFiles(context.Context, string, string, string) ([]application.AddedFile, error) {
	return b.added, nil
}

func (b aBranchOfFiles) DiffLines(context.Context, string, string, string, string) ([]application.DiffLine, error) {
	return b.lines, nil
}

func (b aBranchOfFiles) ReadBranchFile(_ context.Context, _, _, path string) ([]byte, bool, error) {
	text, ok := b.docs[path]
	return []byte(text), ok, nil
}

// signedLanding is a landing whose branch carries the commits given.
type signedLanding struct {
	*headedLanding
	commits []application.Commit
}

func (s signedLanding) Commits(context.Context, string, string, string) ([]application.Commit, error) {
	return s.commits, nil
}

// aPartCheckOfABranch is mw check mw-x.1 --part 1 of a story whose branch is the
// one given, with commits the commits it carries.
func aPartCheckOfABranch(t *testing.T, gate *onePartGate, changes aBranchOfFiles, commits ...application.Commit) (error, string) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	var out strings.Builder
	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	_, err := application.Check{
		Tracker: tracker, Landing: signedLanding{&headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip}, commits},
		Checks: &scriptedChecks{passes: []bool{true}}, Changes: changes,
		Parts: gate, Records: &mapRecords{}, Part: 1, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  &out,
	}.Run(context.Background(), "mw-x.1")
	return err, out.String()
}

func warnLinesOf(out string) []string {
	var warns []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "WARN") {
			warns = append(warns, line)
		}
	}
	return warns
}

// mw-gq6.2112: the refusals a whole check makes for what the commits add are
// said at the start of a part, as the unfinished marks are, so a Builder who has
// run every part is not made to run them all again.
func TestAPartOfABranchThatAddsATrackedBinaryWarnsOnceNamingTheFileAndStillRuns(t *testing.T) {
	gate := &onePartGate{passes: true}
	changes := aBranchOfFiles{added: []application.AddedFile{{Path: "mw", Executable: true}, {Path: "docs/a.txt", Size: 10}}}
	err, out := aPartCheckOfABranch(t, gate, changes)
	if err != nil || gate.ran != 1 {
		t.Fatalf("expected the part to run once and pass, got err %v, ran %d\n%s", err, gate.ran, out)
	}
	warns := warnLinesOf(out)
	if len(warns) != 1 {
		t.Fatalf("expected one WARN line, got %q\n%s", warns, out)
	}
	for _, want := range []string{"mw is an executable", "every part has to run again"} {
		if !strings.Contains(warns[0], want) {
			t.Errorf("expected the WARN line to hold %q, got %q", want, warns[0])
		}
	}
	if warn, ran := strings.Index(out, "WARN"), strings.Index(out, "lint"); ran >= 0 && warn > ran {
		t.Errorf("expected the WARN line before the part's own lines, got:\n%s", out)
	}
}

func TestAPartOfABranchWithALockfileSSHLineAStaleTocOrASignedCommitWarnsOfEach(t *testing.T) {
	line := `      "resolved": "git+ssh://git@github.com/o/a.git#abc",`
	for name, c := range map[string]struct {
		changes aBranchOfFiles
		commits []application.Commit
		want    string
	}{
		"a lockfile":      {changes: aBranchOfFiles{lines: []application.DiffLine{{Path: "package-lock.json", Text: line, Added: true}}}, want: "package-lock.json"},
		"a stale toc":     {changes: aBranchOfFiles{docs: map[string]string{"docs/a.md": docWithTheMarkersAndNoHeadings}}, want: "docs/a.md"},
		"a signed commit": {commits: []application.Commit{{Hash: "deadbee", Message: "Fix\n\nCo-Authored-By: Claude <noreply@anthropic.com>"}}, want: "deadbee"},
	} {
		gate := &onePartGate{passes: true}
		err, out := aPartCheckOfABranch(t, gate, c.changes, c.commits...)
		warns := warnLinesOf(out)
		if err != nil || gate.ran != 1 || len(warns) != 1 || !strings.Contains(warns[0], c.want) {
			t.Errorf("%s: expected the part to run once with one WARN naming %q, got err %v, ran %d, warns %q", name, c.want, err, gate.ran, warns)
		}
	}
}

func TestAPartOfACleanBranchPrintsNoRefusalWarning(t *testing.T) {
	gate := &onePartGate{passes: true}
	changes := aBranchOfFiles{
		added: []application.AddedFile{{Path: "a.go", Size: 100}, {Path: "testdata/big.bin", Size: application.MaxTrackedBytes + 1}},
		docs:  map[string]string{"docs/a.md": "# Title\n\n## One\n\ntext\n"},
		lines: []application.DiffLine{{Path: "package-lock.json", Text: `"resolved": "git+https://github.com/o/a.git#abc",`, Added: true}},
	}
	err, out := aPartCheckOfABranch(t, gate, changes, application.Commit{Hash: "abc", Message: "A plain commit"})
	if err != nil || gate.ran != 1 || len(warnLinesOf(out)) != 0 {
		t.Errorf("expected the part to run with no WARN line, got err %v, ran %d\n%s", err, gate.ran, out)
	}
}
