package application

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// SuiteErrorLines is the most lines of a failing file's error a suite keeps,
// and SuiteErrorWidth the longest it keeps of one.
const (
	SuiteErrorLines = 6
	SuiteErrorWidth = 200
)

var (
	// testFileName is a test file inside a line of a test run's output:
	// vitest's `src/a.test.ts`, Playwright's `tests/e2e/a.spec.ts` (its
	// `:44:5` is not part of the name) and go's `a_test.go`.
	testFileName = regexp.MustCompile(`[A-Za-z0-9_@./\-]+(?:\.(?:test|spec)\.[cm]?[jt]sx?|_test\.go)`)
	// errorHeader is the line a run's error detail follows: vitest's
	// `FAIL <file> > <test>` and Playwright's `1) [project] › <file>:<line> ›`.
	errorHeader = regexp.MustCompile(`^\s*(FAIL +\S|\d+\) )`)
	atLine      = regexp.MustCompile(`^:\d+(:\d+)?`)
	// numberedHeader is Playwright's `1) [project] › <file>:<line> › <test>`.
	numberedHeader = regexp.MustCompile(`^\s*\d+\) `)
)

// FailedFile is a test file a run's output says failed: its first failing test
// as the output names it (empty when the output names none, as for a file that
// failed to load) and the first lines of its error.
type FailedFile struct {
	File  string
	Test  string
	Error string
}

// FailingFiles is the test files a run's output says failed, each once, in the
// order the output said them. It reads the same lines FailingTests does — the
// failing test lines of vitest, Playwright and go test — and keeps those that
// name a test file; a failure whose output names none (go test's, which names
// packages) comes back as no file.
func FailingFiles(output string) []FailedFile {
	lines := strings.Split(strings.ReplaceAll(domain.StripANSI(WithoutExpectedFailures(output)), "\r\n", "\n"), "\n")
	var files []FailedFile
	seen := map[string]bool{}
	for _, line := range lines {
		// A Playwright run that prints no progress lines (the line or dot
		// reporter) names its failures only by the numbered headers of its detail.
		if !failingTest.MatchString(line) && !numberedHeader.MatchString(line) {
			continue
		}
		file := testFileName.FindString(line)
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		test := testAfter(line, file)
		// A vitest suite that failed whole names no test: what follows its file is
		// the file again, in brackets (mw-gq6.2312).
		if _, title, ok := readVitestFailure(strings.TrimSpace(line)); ok && title == "" {
			test = ""
		}
		files = append(files, FailedFile{File: file, Test: test, Error: errorOf(lines, file)})
	}
	return files
}

// testAfter is the part of a failing test line that follows the file: the
// test's name, without the line and column Playwright adds or the duration.
func testAfter(line, file string) string {
	rest := line[strings.Index(line, file)+len(file):]
	rest = strings.Join(strings.Fields(trailingTime.ReplaceAllString(strings.TrimSpace(rest), "")), " ")
	rest = atLine.ReplaceAllString(rest, "")
	rest = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(rest), ">›"))
	// Playwright draws a rule of box characters after a header's test name.
	return strings.TrimSpace(strings.TrimRight(rest, "─ "))
}

// errorOf is the first lines that follow the first error header naming file:
// the blank ones left out, up to the next failing test line.
func errorOf(lines []string, file string) string {
	for i, line := range lines {
		if !errorHeader.MatchString(line) || !strings.Contains(line, file) {
			continue
		}
		var kept []string
		for _, next := range lines[i+1:] {
			if failingTest.MatchString(next) || errorHeader.MatchString(next) || len(kept) == SuiteErrorLines {
				break
			}
			next = strings.TrimSpace(next)
			if next == "" {
				continue
			}
			if len(next) > SuiteErrorWidth {
				next = strings.ToValidUTF8(next[:SuiteErrorWidth], "") + "..."
			}
			kept = append(kept, next)
		}
		return strings.Join(kept, "\n")
	}
	return ""
}

var (
	// goFailLine is a top-level test go test says failed: `--- FAIL: TestX (0.00s)`.
	goFailLine = regexp.MustCompile(`^--- FAIL: (\S+)`)
	// goFileLine is the line a Go test failure names its file by: the base name of
	// the test file and the line, `    x_test.go:12: boom`.
	goFileLine = regexp.MustCompile(`^\s+([A-Za-z0-9_.\-]+_test\.go):\d+`)
	// goPackageFail is the line that ends a failed package: `FAIL<tab>import/path<tab>0.1s`.
	goPackageFail = regexp.MustCompile(`^FAIL\t(\S+)`)
	// goModuleLine is the module line of a go.mod.
	goModuleLine = regexp.MustCompile(`(?m)^module\s+(\S+)`)
)

// goFailure is a failed Go test whose file and package are not yet both known.
type goFailure struct {
	test, file string
	errLines   []string
}

// FailingFilesIn is FailingFiles, and the Go test files a go test run says failed
// too, as paths of the tree at dir. go test names no file in the line of a failed
// test: the file is the base name of the first `x_test.go:12:` line after it, and
// its directory is the package of the `FAIL <import path>` line that ends the
// package, less the module path of dir's go.mod. A failure whose file or package
// cannot be found there is no file, as before (mw-gq6.1872).
func FailingFilesIn(dir, output string) []FailedFile {
	files := FailingFiles(output)
	module := ""
	if body, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		if found := goModuleLine.FindSubmatch(body); found != nil {
			module = string(found[1])
		}
	}
	if module == "" {
		return files
	}
	seen := map[string]bool{}
	for _, file := range files {
		seen[file.File] = true
	}
	lines := strings.Split(strings.ReplaceAll(domain.StripANSI(output), "\r\n", "\n"), "\n")
	var pending []*goFailure
	var current *goFailure
	for _, line := range lines {
		if found := goFailLine.FindStringSubmatch(line); found != nil {
			current = &goFailure{test: found[1]}
			pending = append(pending, current)
			continue
		}
		if found := goPackageFail.FindStringSubmatch(line); found != nil {
			pkg, ok := strings.CutPrefix(found[1], module)
			if ok && (pkg == "" || strings.HasPrefix(pkg, "/")) {
				pkg = strings.TrimPrefix(pkg, "/")
				for _, failure := range pending {
					if failure.file == "" {
						continue
					}
					name := path.Join(pkg, failure.file)
					if seen[name] {
						continue
					}
					seen[name] = true
					files = append(files, FailedFile{File: name, Test: failure.test, Error: strings.Join(failure.errLines, "\n")})
				}
			}
			pending, current = nil, nil
			continue
		}
		if current == nil {
			continue
		}
		if found := goFileLine.FindStringSubmatch(line); found != nil && current.file == "" {
			current.file = found[1]
		}
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "--- FAIL") && text != "FAIL" && len(current.errLines) < SuiteErrorLines {
			if len(text) > SuiteErrorWidth {
				text = strings.ToValidUTF8(text[:SuiteErrorWidth], "") + "..."
			}
			current.errLines = append(current.errLines, text)
		}
	}
	return files
}
