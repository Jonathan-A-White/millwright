package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// findFailingOwner looks, for a batch held after its tests went red, for the one
// story whose branch alone changed the files of the tests that failed, and
// notes it on the report (failingOwner) for the batch's line to carry as its
// suspect (mw-6ww.119.11.1.2). It is a guess from the run's own output: a
// failing test that names no file, a file two branches changed, or a branch
// that cannot be read, leaves no suspect, and the stories are landed in halves
// instead. passedAlone are the failing tests the run alone on the batch showed to
// pass (mw-gq6.2260), and report.mainFails those main alone failed too
// (mw-gq6.2286): none is any story's, so their lines are not read, and a note
// names each and says why. It reads git and writes nothing but those notes.
func (b BatchLand) findFailingOwner(ctx context.Context, rigDir string, report *BatchReport, passedAlone []string) {
	if report.RedAt.IsZero() || len(report.Merged) < 2 || report.Gate.Passed || b.Next.Changes == nil {
		return
	}
	var setAside []string
	for _, why := range []struct {
		tests []string
		said  string
	}{
		{passedAlone, "passed alone on the batch"},
		{report.mainFails, "fails on main alone too"},
	} {
		var named []string
		for _, name := range TestNamesOf(report.Gate.Output) {
			if slices.Contains(why.tests, name) && !slices.Contains(setAside, name) {
				named = append(named, name)
			}
		}
		if len(named) > 0 {
			report.Notes = append(report.Notes, fmt.Sprintf("%s %s, so no story of the batch is taken as the suspect for it", strings.Join(named, ", "), why.said))
			setAside = append(setAside, named...)
		}
	}
	text := failureText(report.Gate.Output, setAside)
	if text == "" {
		return
	}
	owners := map[string][]string{} // a test file of the failure -> the stories that changed it
	for _, s := range report.Merged {
		files, err := b.Next.Changes.ChangedFiles(ctx, rigDir, report.Base, s.Branch)
		if err != nil {
			return
		}
		for _, file := range files {
			if isTestFile(file) && namedIn(text, file) {
				owners[file] = append(owners[file], s.ID)
			}
		}
	}
	var only string
	for _, ids := range owners {
		if len(ids) != 1 || only != "" && only != ids[0] {
			return
		}
		only = ids[0]
	}
	report.failingOwner = only
}

// failureText is the lines of a test run's output that say a test failed, each
// with the few indented lines under it (where go test names the file and line
// of the failure): the text a failing test's file is looked for in. A file that
// only passing tests name is not in it, nor is what stands under a test of
// without.
func failureText(output string, without []string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	var kept []string
	for i, line := range lines {
		if names, _ := FailingTests(line, 1); len(names) == 0 {
			continue
		}
		if slices.ContainsFunc(TestNamesOf(line), func(name string) bool { return slices.Contains(without, name) }) {
			continue
		}
		kept = append(kept, line)
		for _, next := range lines[i+1 : min(i+5, len(lines))] {
			if next == "" || next[0] != ' ' && next[0] != '\t' || isTestResultLine(next) {
				break
			}
			kept = append(kept, next)
		}
	}
	return strings.Join(kept, "\n")
}

// runCutShort are the words of a run that say not every test it was asked for
// was run: a package that did not build, a test binary that died, or a runner
// that stopped before its end.
var runCutShort = regexp.MustCompile(`(?m)\[(build|setup) failed\]|^\s*(panic|fatal error): |^signal: |^\s*\d+ (did not run|interrupted)\b`)

// passedAmongTheFailed are the tests of a run by name that failed which it did
// not fail: each is named by no failing line and was not skipped. None when the
// run was cut short, as a test it does not name may then not have run.
func passedAmongTheFailed(tests []string, output string) []string {
	if runCutShort.MatchString(domain.StripANSI(output)) {
		return nil
	}
	failed := TestNamesOf(output)
	skipped := SkippedTests(output, tests)
	var passed []string
	for _, test := range tests {
		// Held within another name, not only equal to it: a runner may name a
		// file that did not load by more than the file.
		if !slices.Contains(skipped, test) && !slices.ContainsFunc(failed, func(name string) bool { return strings.Contains(name, test) }) {
			passed = append(passed, test)
		}
	}
	return passed
}

// isTestResultLine says a line is the result of a test of its own, which ends
// the lines kept under a failure: a passing test's file is not a failing one's.
func isTestResultLine(line string) bool {
	line = strings.TrimSpace(line)
	for _, mark := range []string{"✓", "✔", "✘", "×", "---", "===", "FAIL", "PASS", "ok ", "-  "} {
		if strings.HasPrefix(line, mark) {
			return true
		}
	}
	return false
}

// isTestFile says a path is one a test lives in, by the names the rigs' own
// runners use: _test.go, .test.ts, .spec.ts, a test or e2e directory, a
// feature file.
func isTestFile(path string) bool {
	p := strings.ToLower(path)
	for _, mark := range []string{"_test.", ".test.", ".spec.", "/test/", "/tests/", "/e2e/", ".feature"} {
		if strings.Contains(p, mark) {
			return true
		}
	}
	return strings.HasPrefix(p, "test/") || strings.HasPrefix(p, "tests/") || strings.HasPrefix(p, "e2e/")
}

// namedIn says text names the file, by its path or by its base name.
func namedIn(text, file string) bool {
	if strings.Contains(text, file) {
		return true
	}
	base := file[strings.LastIndex(file, "/")+1:]
	return len(base) > 0 && strings.Contains(text, base)
}
