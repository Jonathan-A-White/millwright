package domain_test

import (
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1792: lampas needed one regenerated_files block per Septuagint book; an
// entry's run may take the match of the `*` of the glob that listed the file as {1}.
func lxxEntry() domain.RegeneratedFiles {
	return domain.RegeneratedFiles{
		Paths: []string{"docs/lxx-align/*.txt", "data/lxx/align/*.expect.json"},
		Run:   "npm run lxx:align-expect -- --book {1}",
	}
}

func TestARunTakesTheGlobsMatchAsItsFirstWord(t *testing.T) {
	entry := lxxEntry()
	for file, want := range map[string]string{
		"docs/lxx-align/1sa.txt":         "npm run lxx:align-expect -- --book 1sa",
		"data/lxx/align/1sa.expect.json": "npm run lxx:align-expect -- --book 1sa",
		"docs/lxx-align/rut.txt":         "npm run lxx:align-expect -- --book rut",
		"data/lxx/align/dan.expect.json": "npm run lxx:align-expect -- --book dan",
	} {
		if !entry.Matches(file) {
			t.Errorf("%s should match the entry", file)
		}
		if got := entry.RunFor(file); got != want {
			t.Errorf("RunFor(%s) = %q, want %q", file, got, want)
		}
	}
}

func TestARunWithNoPlaceholderIsTheSameForEveryFile(t *testing.T) {
	entry := domain.RegeneratedFiles{Paths: []string{"docs/*.txt", "a.txt"}, Run: "make gen"}
	for _, file := range []string{"docs/x.txt", "a.txt"} {
		if got := entry.RunFor(file); got != "make gen" {
			t.Errorf("RunFor(%s) = %q, want the run as written", file, got)
		}
	}
}

func TestAMatchWithShellWordsIsQuotedInTheRun(t *testing.T) {
	entry := domain.RegeneratedFiles{Paths: []string{"docs/*.txt"}, Run: "gen {1}"}
	if got := entry.RunFor("docs/a b;rm.txt"); got != "gen 'a b;rm'" {
		t.Errorf("RunFor = %q", got)
	}
	if got := entry.RunFor("docs/it's.txt"); got != `gen 'it'\''s'` {
		t.Errorf("RunFor = %q", got)
	}
}

func TestTheFirstStarOfAGlobWithTwoIsTheFirstWord(t *testing.T) {
	entry := domain.RegeneratedFiles{Paths: []string{"out/*/*.txt"}, Run: "gen {1}"}
	if got := entry.RunFor("out/gen/1sa.txt"); got != "gen gen" {
		t.Errorf("RunFor = %q", got)
	}
}
