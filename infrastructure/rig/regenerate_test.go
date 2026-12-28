package rig_test

// A rig's regenerated_files (mw-gq6.1666): a landing merge that conflicts only
// in generated files takes the target's side of each, runs the generator on the
// merged tree and commits; any other conflict, or a generator that fails or
// leaves a conflict marker, is the whole merge undone. Real git, a stand-in for
// the rig's generator.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

const generatedTable = "# GENERATED: do not edit\nch1 a\nch2 b\nch3 c\n"

// twoStoriesRegenerating opens a rig whose files each hold a table, cuts mw/one
// and mw/two from it, each changing the second row of every file to its own,
// and lands mw/one on main at the origin: so that merging mw/two conflicts in
// each of files.
func twoStoriesRegenerating(t *testing.T, files ...string) string {
	t.Helper()
	here, _ := aRig(t)
	for _, file := range files {
		write(t, here, file, generatedTable)
	}
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The tables open")
	run(t, here, "git", "push", "-q", "origin", "main")
	for _, story := range []string{"one", "two"} {
		run(t, here, "git", "checkout", "-q", "-b", "mw/"+story, "main")
		for _, file := range files {
			write(t, here, file, strings.Replace(generatedTable, "ch2 b", "ch2 from "+story, 1))
		}
		run(t, here, "git", "commit", "-qam", "Story "+story)
	}
	run(t, here, "git", "checkout", "-q", "main")
	if err := landWith(t, rig.New(), here, "mw/one", nil); err != nil {
		t.Fatalf("landing the first story: %v", err)
	}
	return here
}

// aGenerator is a stand-in for the rig's generator: it records the commands it
// is run by, in which directory, and rewrites each file it is told to as the
// merged tree would have it.
type aGenerator struct {
	ran   []string
	dirs  []string
	write map[string]string
	said  string
	err   error
}

func (g *aGenerator) run(_ context.Context, dir, command string) (string, error) {
	g.ran, g.dirs = append(g.ran, command), append(g.dirs, dir)
	for file, text := range g.write {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	return g.said, g.err
}

// mergeRuled merges branch into a fresh landing at origin/main by rules, and
// reports what it said, and the landing's own state afterwards.
func mergeRuled(t *testing.T, here, branch string, worktrees *rig.Worktrees, rules domain.MergeRules) (landed application.Landed, left string, err error) {
	t.Helper()
	ctx := context.Background()
	run(t, here, "git", "fetch", "-q", "origin")
	dir, err := worktrees.OpenLanding(ctx, here, "origin/main")
	if err != nil {
		t.Fatalf("opening the landing: %v", err)
	}
	defer func() {
		if err := worktrees.CloseLanding(ctx, here, dir); err != nil {
			t.Errorf("closing the landing: %v", err)
		}
	}()
	landed, err = worktrees.MergeRuled(ctx, dir, branch, rules)
	left = run(t, dir, "git", "status", "--porcelain")
	return landed, left, err
}

func TestAMergeConflictingOnlyInAGeneratedFileRunsItsGeneratorAndCommits(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/gen.txt")
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": "# GENERATED\nch1 a\nch2 regenerated\nch3 c\n"}}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	landed, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the merge settled by the generator, got %v", err)
	}
	if want := []application.Regeneration{{Path: "docs/gen.txt", Run: "npm run gen"}}; fmt.Sprint(landed.Regenerated) != fmt.Sprint(want) {
		t.Errorf("regenerated = %v, want %v", landed.Regenerated, want)
	}
	if got := landed.Regenerated[0].String(); got != "regenerated docs/gen.txt by npm run gen" {
		t.Errorf("the line reads %q", got)
	}
	if len(generator.ran) != 1 || generator.ran[0] != "npm run gen" {
		t.Errorf("expected the generator run once, got %v", generator.ran)
	}
	if got := run(t, here, "git", "show", landed.Commit+":docs/gen.txt"); !strings.Contains(got, "ch2 regenerated") || strings.Contains(got, "<<<<<<<") {
		t.Errorf("expected the merge commit to hold what the generator wrote, got %q", got)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected nothing left uncommitted in the landing, got %q", left)
	}
	if landed.FastForward || landed.Commit == "" || landed.Commit == landed.Before {
		t.Errorf("expected a merge commit of its own, got %+v", landed)
	}
}

func TestAGeneratorIsRunOnceForEveryFileOfItsEntryThatConflicted(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/gen.txt", "docs/exo.txt")
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": generatedTable, "docs/exo.txt": generatedTable}}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	landed, _, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the merge settled by the generator, got %v", err)
	}
	if len(generator.ran) != 1 || len(landed.Regenerated) != 2 {
		t.Errorf("expected one run and two files named, got %v and %v", generator.ran, landed.Regenerated)
	}
	if len(generator.dirs) == 1 && !strings.Contains(generator.dirs[0], ".mw-landing-") {
		t.Errorf("expected the generator run in the landing worktree, got %s", generator.dirs[0])
	}
}

func TestAGeneratedFileAndAUnionFileTogetherAreBothSettled(t *testing.T) {
	here, _ := aRig(t)
	write(t, here, "docs/gen.txt", generatedTable)
	write(t, here, "ATTRIBUTION.md", "# attributions\n\nkept\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Open")
	run(t, here, "git", "push", "-q", "origin", "main")
	for _, story := range []string{"one", "two"} {
		run(t, here, "git", "checkout", "-q", "-b", "mw/"+story, "main")
		write(t, here, "docs/gen.txt", strings.Replace(generatedTable, "ch2 b", "ch2 from "+story, 1))
		write(t, here, "ATTRIBUTION.md", "# attributions\n\nkept\nadded by "+story+"\n")
		run(t, here, "git", "commit", "-qam", "Story "+story)
	}
	run(t, here, "git", "checkout", "-q", "main")
	rules := domain.MergeRules{Union: []string{"ATTRIBUTION.md"}, Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "make gen"}}}
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": generatedTable}}
	worktrees := rig.New(rig.WithRegenerator(generator.run))
	if _, _, err := mergeRuled(t, here, "mw/one", worktrees, domain.MergeRules{}); err != nil {
		t.Fatal(err)
	}
	run(t, here, "git", "push", "-q", "origin", "mw/one:main")

	landed, _, err := mergeRuled(t, here, "mw/two", worktrees, rules)
	if err != nil {
		t.Fatalf("expected both settled, got %v", err)
	}
	if len(landed.Unioned) != 1 || len(landed.Regenerated) != 1 || len(generator.ran) != 1 {
		t.Errorf("unioned %v, regenerated %v, ran %v", landed.Unioned, landed.Regenerated, generator.ran)
	}
}

func TestAConflictInAnUnlistedFileSetsTheMergeAsideAsBefore(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/gen.txt", "src/code.txt")
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": generatedTable}}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "npm run gen"}}}

	_, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if !application.Conflicted(err) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if files := application.ConflictFiles(err); len(files) != 2 {
		t.Errorf("expected both files named as in conflict, got %v", files)
	}
	if len(generator.ran) != 0 {
		t.Errorf("expected no generator run for a merge that is set aside, got %v", generator.ran)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected the landing as it was found, got %q", left)
	}
}

func TestAGeneratorThatFailsOrLeavesAMarkerSetsTheMergeAsideSayingWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		generator aGenerator
		want      []string
	}{
		"exits non-zero": {
			aGenerator{said: "line1\nline2\nTypeError: no such book\n", err: errors.New("exit status 2")},
			[]string{"npm run gen", "failed", "exit status 2", "TypeError: no such book", "CONFLICT"},
		},
		"leaves a marker": {
			aGenerator{write: map[string]string{"docs/gen.txt": "ch1 a\n<<<<<<< ours\nch2 x\n"}},
			[]string{"docs/gen.txt", "conflict marker", "CONFLICT"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			here := twoStoriesRegenerating(t, "docs/gen.txt")
			generator := tc.generator
			rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "npm run gen"}}}

			_, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
			if !application.Conflicted(err) {
				t.Fatalf("expected a conflict, got %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the refusal to say %q, got %v", want, err)
				}
			}
			if strings.TrimSpace(left) != "" {
				t.Errorf("expected the merge undone, got %q", left)
			}
		})
	}
}

func TestARealShellRunsTheGeneratorInTheLandingWorktree(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/gen.txt")
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "printf 'made by sh\\n' > docs/gen.txt"}}}

	landed, _, err := mergeRuled(t, here, "mw/two", rig.New(), rules)
	if err != nil {
		t.Fatalf("expected the merge settled, got %v", err)
	}
	if len(landed.Regenerated) != 1 {
		t.Fatalf("regenerated = %v", landed.Regenerated)
	}
	if got := run(t, here, "git", "show", landed.Commit+":docs/gen.txt"); got != "made by sh" {
		t.Errorf("the merge holds %q", got)
	}
}

// mw-gq6.1668: batch 642 of lampas set a story aside on a conflict only in the two
// files of one regenerated_files entry, and its note held git's CONFLICT lines
// and nothing of the generator.
func TestAnEntryOfTwoPathsInTwoFoldersIsRegeneratedForBothAndEachIsNamed(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/lxx-align/gen.txt", "data/lxx/align/gen.expect.json")
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{
		Paths: []string{"docs/lxx-align/gen.txt", "data/lxx/align/gen.expect.json"},
		Run:   "printf 'made\\n' > docs/lxx-align/gen.txt && printf '{}\\n' > data/lxx/align/gen.expect.json",
	}}}

	landed, left, err := mergeRuled(t, here, "mw/two", rig.New(), rules)
	if err != nil {
		t.Fatalf("expected both files settled, got %v", err)
	}
	said := strings.Join(application.RegenerationLines(landed.Regenerated), "\n")
	for _, file := range []string{"docs/lxx-align/gen.txt", "data/lxx/align/gen.expect.json"} {
		if !strings.Contains(said, "regenerated "+file+" by printf") {
			t.Errorf("expected a line for %s, got %q", file, said)
		}
	}
	if got := run(t, here, "git", "show", landed.Commit+":data/lxx/align/gen.expect.json"); got != "{}" {
		t.Errorf("the merge holds %q", got)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected nothing left uncommitted, got %q", left)
	}
}

// whatABatchSays is what a batch writes as the Why of a story set aside: git's
// CONFLICT lines and whatever mw added to them.
func whatABatchSays(err error) string {
	return strings.Join(application.ConflictLines(err.Error()), "\n")
}

func TestWhatABatchSaysOfAGeneratorThatFailedCarriesItsLastLines(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/lxx-align/gen.txt", "data/lxx/align/gen.expect.json")
	generator := aGenerator{said: "line1\nTypeError: not shipped on this host\n", err: errors.New("exit status 2")}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{
		Paths: []string{"docs/lxx-align/gen.txt", "data/lxx/align/gen.expect.json"}, Run: "npm run gen"}}}

	_, _, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if !application.Conflicted(err) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	said := whatABatchSays(err)
	for _, want := range []string{"Merge conflict in docs/lxx-align/gen.txt", "npm run gen", "failed", "TypeError: not shipped on this host"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the batch to say %q, got:\n%s", want, said)
		}
	}
}

// A merge that the generator settled and git then refused to commit, and a conflict in
// a file no entry lists, are said by mw's own words after git's: the batch's Why kept
// only the lines that name a CONFLICT, so they were lost.
func TestWhatABatchSaysOfARefusalAfterTheGeneratorIsNotLeftOut(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		hook  bool
		want  []string
	}{
		"git refuses the commit": {
			files: []string{"docs/gen.txt"}, hook: true,
			want: []string{"Merge conflict in docs/gen.txt", "no commits on a Monday"},
		},
		"a file no entry lists": {
			files: []string{"docs/gen.txt", "src/code.txt"},
			want:  []string{"Merge conflict in src/code.txt", "src/code.txt is in conflict and the rig does not list it"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			here := twoStoriesRegenerating(t, tc.files...)
			if tc.hook {
				hook := filepath.Join(here, ".git", "hooks", "pre-commit")
				write(t, here, ".git/hooks/pre-commit", "#!/bin/sh\necho 'no commits on a Monday' >&2\nexit 1\n")
				if err := os.Chmod(hook, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			generator := &aGenerator{write: map[string]string{"docs/gen.txt": generatedTable}}
			rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "npm run gen"}}}

			_, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
			if !application.Conflicted(err) {
				t.Fatalf("expected a conflict, got %v", err)
			}
			said := whatABatchSays(err)
			for _, want := range tc.want {
				if !strings.Contains(said, want) {
					t.Errorf("expected the batch to say %q, got:\n%s", want, said)
				}
			}
			if strings.TrimSpace(left) != "" {
				t.Errorf("expected the merge undone, got %q", left)
			}
		})
	}
}

// mw-gq6.1792: an entry's run takes the match of the glob that listed a file as
// {1}, so a new book needs no block of its own; two conflicting books run the
// command once each, and a book's two files run it once.
func TestAGlobEntryRunsItsCommandOncePerMatchWithTheMatchInIt(t *testing.T) {
	here := twoStoriesRegenerating(t, "docs/lxx-align/1sa.txt", "data/lxx/align/1sa.expect.json", "docs/lxx-align/rut.txt")
	generator := &aGenerator{}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{
		Paths: []string{"docs/lxx-align/*.txt", "data/lxx/align/*.expect.json"},
		Run:   "npm run lxx:align-expect -- --book {1}",
	}}}

	landed, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the merge settled by the generator, got %v", err)
	}
	want := []string{"npm run lxx:align-expect -- --book 1sa", "npm run lxx:align-expect -- --book rut"}
	if fmt.Sprint(generator.ran) != fmt.Sprint(want) {
		t.Errorf("the generator ran %q, want %q", generator.ran, want)
	}
	said := strings.Join(application.RegenerationLines(landed.Regenerated), "\n")
	for _, line := range []string{
		"regenerated docs/lxx-align/1sa.txt by npm run lxx:align-expect -- --book 1sa",
		"regenerated data/lxx/align/1sa.expect.json by npm run lxx:align-expect -- --book 1sa",
		"regenerated docs/lxx-align/rut.txt by npm run lxx:align-expect -- --book rut",
	} {
		if !strings.Contains(said, line) {
			t.Errorf("expected the line %q in %q", line, said)
		}
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected nothing left uncommitted, got %q", left)
	}
}

// twoStoriesChangingApartIn is a rig whose files each hold a table, cut into
// mw/one and mw/two: mw/one changes the first row of each of changed and mw/two
// the last, and mw/one lands on main at the origin. Merging mw/two merges
// cleanly (the rows are not the same lines) and yet each of changed is stale on
// the merged tree (mw-cdumygf). Every file of others is changed by mw/two only.
func twoStoriesChangingApartIn(t *testing.T, changed []string, others ...string) string {
	t.Helper()
	here, _ := aRig(t)
	for _, file := range append(append([]string{}, changed...), others...) {
		write(t, here, file, generatedTable)
	}
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The tables open")
	run(t, here, "git", "push", "-q", "origin", "main")
	rows := map[string]string{"one": "ch1 a", "two": "ch3 c"}
	for _, story := range []string{"one", "two"} {
		run(t, here, "git", "checkout", "-q", "-b", "mw/"+story, "main")
		files := others
		if story == "one" {
			files = nil
		}
		files = append(append([]string{}, files...), changed...)
		for _, file := range files {
			if story == "one" && !contains(changed, file) {
				continue
			}
			write(t, here, file, strings.Replace(generatedTable, rows[story], rows[story]+" from "+story, 1))
		}
		run(t, here, "git", "commit", "-qam", "Story "+story)
	}
	run(t, here, "git", "checkout", "-q", "main")
	if err := landWith(t, rig.New(), here, "mw/one", nil); err != nil {
		t.Fatalf("landing the first story: %v", err)
	}
	return here
}

func contains(files []string, file string) bool {
	for _, f := range files {
		if f == file {
			return true
		}
	}
	return false
}

func TestACleanMergeOfARegeneratedFileBothSidesChangedRunsItsGeneratorIntoTheMergeCommit(t *testing.T) {
	here := twoStoriesChangingApartIn(t, []string{"docs/gen.txt"})
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": "# GENERATED\nch1 regenerated\nch2 b\nch3 regenerated\n"}}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	landed, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the clean merge to go through, got %v", err)
	}
	if want := []application.Regeneration{{Path: "docs/gen.txt", Run: "npm run gen"}}; fmt.Sprint(landed.Regenerated) != fmt.Sprint(want) {
		t.Errorf("regenerated = %v, want %v", landed.Regenerated, want)
	}
	if len(generator.ran) != 1 || generator.ran[0] != "npm run gen" {
		t.Errorf("expected the generator run once, got %v", generator.ran)
	}
	if got := run(t, here, "git", "show", landed.Commit+":docs/gen.txt"); !strings.Contains(got, "ch1 regenerated") {
		t.Errorf("expected the merge commit to hold what the generator wrote, got %q", got)
	}
	if parents := strings.Fields(run(t, here, "git", "rev-list", "--parents", "-n", "1", landed.Commit)); len(parents) != 3 {
		t.Errorf("expected the merge commit kept as a merge of two parents, got %v", parents)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected nothing left uncommitted in the landing, got %q", left)
	}
	if landed.FastForward || landed.Commit == landed.Before {
		t.Errorf("expected a merge commit of its own, got %+v", landed)
	}
}

func TestARegeneratedFileOnlyTheTargetChangedIsNotRegenerated(t *testing.T) {
	// mw/one (main) changes data/in.txt only; mw/two changes docs/gen.txt only.
	here := aDocStaleAgainstMain(t)
	// The rule lists only data/in.txt, which main alone changed: the branch did
	// not write it, and main's side was regenerated where it was made.
	generator := &aGenerator{}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"data/in.txt"}, Run: "npm run gen"}}}

	landed, _, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the clean merge to go through, got %v", err)
	}
	if len(generator.ran) != 0 || len(landed.Regenerated) != 0 {
		t.Errorf("expected no generator run for a file only main changed, got %v and %v", generator.ran, landed.Regenerated)
	}
}

// aDocStaleAgainstMain opens a rig whose docs/gen.txt is generated from
// data/in.txt: mw/one changes only the data and lands on main, mw/two changes
// only the generated doc. Their merge is clean, and the doc mw/two wrote is
// stale against main's data (mw-gq6.1967).
func aDocStaleAgainstMain(t *testing.T) string {
	t.Helper()
	here, _ := aRig(t)
	write(t, here, "data/in.txt", "in a\n")
	write(t, here, "docs/gen.txt", generatedTable)
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The doc opens")
	run(t, here, "git", "push", "-q", "origin", "main")
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "data/in.txt", "in b\n")
	run(t, here, "git", "commit", "-qam", "Story one changes the data")
	run(t, here, "git", "checkout", "-q", "-b", "mw/two", "main")
	write(t, here, "docs/gen.txt", strings.Replace(generatedTable, "ch2 b", "ch2 from two", 1))
	run(t, here, "git", "commit", "-qam", "Story two changes the doc")
	run(t, here, "git", "checkout", "-q", "main")
	if err := landWith(t, rig.New(), here, "mw/one", nil); err != nil {
		t.Fatalf("landing the first story: %v", err)
	}
	return here
}

func TestADocOnlyTheBranchChangedIsRegeneratedWhenMainsDataMovedUnderIt(t *testing.T) {
	here := aDocStaleAgainstMain(t)
	generator := &aGenerator{write: map[string]string{"docs/gen.txt": "# GENERATED\nfrom data b\n"}}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	landed, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the clean merge to go through, got %v", err)
	}
	if want := []application.Regeneration{{Path: "docs/gen.txt", Run: "npm run gen"}}; fmt.Sprint(landed.Regenerated) != fmt.Sprint(want) {
		t.Errorf("regenerated = %v, want %v", landed.Regenerated, want)
	}
	if got := run(t, here, "git", "show", landed.Commit+":docs/gen.txt"); !strings.Contains(got, "from data b") {
		t.Errorf("expected the merge commit to hold the regenerated doc, got %q", got)
	}
	if parents := strings.Fields(run(t, here, "git", "rev-list", "--parents", "-n", "1", landed.Commit)); len(parents) != 3 {
		t.Errorf("expected the merge commit kept as a merge of two parents, got %v", parents)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected nothing left uncommitted in the landing, got %q", left)
	}
}

func TestABranchOnATargetThatHasNotMovedRegeneratesNothing(t *testing.T) {
	here := aDocStaleAgainstMain(t)
	// mw/three is cut from main as it now stands: its merge is a fast-forward,
	// which brought nothing from main.
	run(t, here, "git", "fetch", "-q", "origin")
	run(t, here, "git", "checkout", "-q", "-b", "mw/three", "origin/main")
	write(t, here, "docs/gen.txt", strings.Replace(generatedTable, "ch2 b", "ch2 from three", 1))
	run(t, here, "git", "commit", "-qam", "Story three changes the doc")
	run(t, here, "git", "checkout", "-q", "main")
	generator := &aGenerator{}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	landed, _, err := mergeRuled(t, here, "mw/three", rig.New(rig.WithRegenerator(generator.run)), rules)
	if err != nil {
		t.Fatalf("expected the merge to go through, got %v", err)
	}
	if len(generator.ran) != 0 || len(landed.Regenerated) != 0 {
		t.Errorf("expected no generator run when main has not moved, got %v and %v", generator.ran, landed.Regenerated)
	}
}

func TestAGeneratorThatFailsOnADocOnlyTheBranchChangedSetsTheMergeAsideNamingIt(t *testing.T) {
	here := aDocStaleAgainstMain(t)
	generator := &aGenerator{said: "no Morpheus cache\n", err: errors.New("exit status 1")}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/*.txt"}, Run: "npm run gen"}}}

	_, left, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), rules)
	if !application.Conflicted(err) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if files := application.ConflictFiles(err); len(files) != 1 || files[0] != "docs/gen.txt" {
		t.Errorf("expected the generated file named, got %v", files)
	}
	for _, want := range []string{"npm run gen", "no Morpheus cache", "CONFLICT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got %v", want, err)
		}
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected the merge undone, got %q", left)
	}
}

// Every shape of entry a rig lists (a plain path, a glob with the match in the
// run, a pair of paths) is regenerated after a clean merge when only the branch
// changed the file: the sweep over the rigs' regenerated_files (mw-gq6.1967).
func TestEveryKindOfRegeneratedEntryIsRegeneratedWhenOnlyTheBranchChangedItsFile(t *testing.T) {
	entries := map[string]domain.RegeneratedFiles{
		"a plain path":    {Paths: []string{"docs/gen.txt"}, Run: "gen"},
		"a glob":          {Paths: []string{"docs/*.txt"}, Run: "gen {1}"},
		"a pair of paths": {Paths: []string{"data/in.txt", "docs/gen.txt"}, Run: "gen"},
	}
	for name, entry := range entries {
		t.Run(name, func(t *testing.T) {
			here := aDocStaleAgainstMain(t)
			generator := &aGenerator{write: map[string]string{"docs/gen.txt": "# GENERATED\nfresh\n"}}
			landed, _, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), domain.MergeRules{Regenerated: []domain.RegeneratedFiles{entry}})
			if err != nil {
				t.Fatalf("expected the clean merge to go through, got %v", err)
			}
			if len(generator.ran) == 0 {
				t.Errorf("expected the generator run, got none")
			}
			if got := run(t, here, "git", "show", landed.Commit+":docs/gen.txt"); !strings.Contains(got, "fresh") {
				t.Errorf("expected the merge commit to hold the regenerated doc, got %q", got)
			}
		})
	}
}

func TestARegeneratorThatFailsAfterACleanMergeUndoesTheMerge(t *testing.T) {
	here := twoStoriesChangingApartIn(t, []string{"docs/gen.txt"})
	generator := &aGenerator{said: "line1\nTypeError: no such book\n", err: errors.New("exit status 2")}
	rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "npm run gen"}}}

	worktrees := rig.New(rig.WithRegenerator(generator.run))
	run(t, here, "git", "fetch", "-q", "origin")
	before := strings.TrimSpace(run(t, here, "git", "rev-parse", "origin/main"))
	_, left, err := mergeRuled(t, here, "mw/two", worktrees, rules)
	if !application.Conflicted(err) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	for _, want := range []string{"npm run gen", "failed", "exit status 2", "TypeError: no such book", "CONFLICT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got %v", want, err)
		}
	}
	if files := application.ConflictFiles(err); len(files) != 1 || files[0] != "docs/gen.txt" {
		t.Errorf("expected the generated file named, got %v", files)
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected the merge undone, got %q", left)
	}
	if got := strings.TrimSpace(run(t, here, "git", "rev-parse", "origin/main")); got != before {
		t.Errorf("origin/main moved from %s to %s", before, got)
	}
}

// lampasRegenerated are the regenerated_files entries of rigs/lampas.toml, the
// only rig that set any on 2026-12-13 (mw-gq6.1967): copied, as the rig's file
// is in the vault, not in this repo.
func lampasRegenerated() []domain.RegeneratedFiles {
	return []domain.RegeneratedFiles{
		{Paths: []string{"eslint-suppressions.json"}, Run: "npx eslint . --prune-suppressions"},
		{Paths: []string{"docs/lxx-report.md"}, Run: "npm run lxx:report"},
		{
			Paths:  []string{"docs/lxx-align/*.txt", "data/lxx/align/*.expect.json"},
			Except: []string{"docs/lxx-align/*-notes.txt"},
			Run:    "npm run lxx:align-expect -- --book {1}",
		},
		{Paths: []string{"docs/lxx-grammar-gaps.md"}, Run: "npm run lxx:link && npm run lxx:ship -- --out dist/data-lxx && npm run lxx:grammar-gaps"},
	}
}

// The sweep: each file the lampas rig lists as regenerated, changed by the
// branch alone while main moved on another file, is regenerated after the clean
// merge, and a hand-written notes file its glob excepts is not (mw-gq6.1967).
func TestEveryFileOfTheLampasRigsRegeneratedFilesIsRegeneratedWhenOnlyTheBranchChangedIt(t *testing.T) {
	generated := []string{
		"eslint-suppressions.json", "docs/lxx-report.md", "docs/lxx-align/gen.txt",
		"data/lxx/align/gen.expect.json", "docs/lxx-grammar-gaps.md",
	}
	notes := "docs/lxx-align/gen-notes.txt"
	here, _ := aRig(t)
	write(t, here, "data/lxx/choices/gen.tsv", "a\n")
	for _, file := range append([]string{notes}, generated...) {
		write(t, here, file, "old\n")
	}
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "The docs open")
	run(t, here, "git", "push", "-q", "origin", "main")
	run(t, here, "git", "checkout", "-q", "-b", "mw/one", "main")
	write(t, here, "data/lxx/choices/gen.tsv", "b\n")
	run(t, here, "git", "commit", "-qam", "Main's input moves")
	run(t, here, "git", "checkout", "-q", "-b", "mw/two", "main")
	for _, file := range append([]string{notes}, generated...) {
		write(t, here, file, "branch\n")
	}
	run(t, here, "git", "commit", "-qam", "The branch changes the docs")
	run(t, here, "git", "checkout", "-q", "main")
	if err := landWith(t, rig.New(), here, "mw/one", nil); err != nil {
		t.Fatalf("landing the first story: %v", err)
	}

	generator := &aGenerator{}
	landed, _, err := mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerator(generator.run)), domain.MergeRules{Regenerated: lampasRegenerated()})
	if err != nil {
		t.Fatalf("expected the clean merge to go through, got %v", err)
	}
	got := map[string]bool{}
	for _, done := range landed.Regenerated {
		got[done.Path] = true
	}
	for _, file := range generated {
		if !got[file] {
			t.Errorf("expected %s regenerated after the clean merge, got %v", file, landed.Regenerated)
		}
	}
	if got[notes] {
		t.Errorf("expected the hand-written %s left alone, got %v", notes, landed.Regenerated)
	}
}

// A generator whose child sleeps for ever and holds the output pipe is ended
// with that child at its limit, not waited for.
func TestAGeneratorThatLeavesAChildIsEndedAtItsLimit(t *testing.T) {
	// A loaded host can start sh later than a short limit ends it. The pid file is
	// written after the print: until a merge leaves it, merge a fresh rig again
	// with a longer limit, and judge the last one whole (mw-gq6.2337).
	var (
		pidfile, left string
		err           error
		limit         time.Duration
	)
	for _, limit = range []time.Duration{3 * time.Second, 30 * time.Second} {
		here := twoStoriesRegenerating(t, "docs/gen.txt")
		pidfile = filepath.Join(t.TempDir(), "child.pid")
		command := "echo generating; sleep 1000 & echo $! > " + pidfile + "; wait"
		rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: command}}}
		_, left, err = mergeRuled(t, here, "mw/two", rig.New(rig.WithRegenerateLimit(limit)), rules)
		if said, readErr := os.ReadFile(pidfile); readErr == nil && strings.HasSuffix(string(said), "\n") {
			break
		}
	}

	var conflict *application.MergeConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("expected a merge conflict, got %v", err)
	}
	for _, want := range []string{"limit of " + limit.String(), "its last lines: generating", "docs/gen.txt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %v", want, err)
		}
	}
	if strings.TrimSpace(left) != "" {
		t.Errorf("expected the merge undone, got %q", left)
	}
	said, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("reading the child's pid: %v", err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(said)))
	if err != nil {
		t.Fatalf("a pid that is none: %q", said)
	}
	assertEnded(t, []int{child})
}
