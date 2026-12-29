package application

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A story whose merged tests fail only because the target branch itself is red
// is not the story's to fix (mw-gq6.645): before a close-out blames the story
// for a gate failure (sends it back, refuses it, counts an attempt) it runs just
// the tests that failed, by name, on the target branch alone. When main fails
// them too, the story is held on main's fix instead, and its close-out is run
// again, alone, once that fix is closed.

// NamedRun is one try at a rig's named-tests line: the tests that failed, run by
// name. Ran is false when nothing was run, because the rig names no line.
type NamedRun struct {
	Checked
	Ran bool
}

// NamedChecks is the port a rig's named-tests line is run through.
type NamedChecks interface {
	// RunNamed runs just the tests named, by name, in dir, as the rig's tests
	// are run. A rig with no named-tests line runs nothing. Tests that fail are
	// a NamedRun that did not pass, not an error.
	RunNamed(ctx context.Context, rig, dir string, tests []string) (NamedRun, error)
}

// NamedElsewhere is the port the failing tests are asked of another host by
// (mw-gq6.1395): the far end of an ssh, which opens a throwaway worktree of the
// target there and runs them by name as NamedChecks does here.
type NamedElsewhere interface {
	// RunNamedOn runs just the tests named, by name, on host, in a worktree of ref
	// (the target branch) made there. A host that could not be asked is an error;
	// tests that fail are a NamedRun that did not pass.
	RunNamedOn(ctx context.Context, host, rig, ref string, tests []string) (NamedRun, error)
}

const (
	// MainRedState is the state dimension that says a story is held on main's
	// own red: its value is the bead that carries the fix, and MainRedFixed
	// once that bead is closed and the close-out is to be run again.
	MainRedState = "mainred"
	MainRedFixed = "fixed"

	// MailMainRed is the verdict a close-out's mail goes under for a story held
	// on main's red, which would else have been sent back or refused.
	MailMainRed = "Main is red"

	// ReasonMainRed is the code a story held on main's red is filed under.
	ReasonMainRed Reason = "main-red"

	// MailHostGap and ReasonHostGap are MailMainRed and ReasonMainRed for a story
	// whose failing tests fail on this host's run of main and pass on the home's:
	// the host's gap, not main's red (mw-gq6.1395).
	MailHostGap          = "Host gap"
	ReasonHostGap Reason = "host-gap"
)

// playwrightFailure is a Playwright line that names a failed test: the list
// reporter's `✘  1 [shots] › tests/e2e/x.spec.ts:106:7 › title (31.0s)` and the
// numbered header of a failure's detail, which the dot and line reporters print,
// `1) [shots] › tests/e2e/x.spec.ts:106:7 › title ───`. The project in brackets
// is optional; the file and the line are kept, the column is not.
var playwrightFailure = regexp.MustCompile(`^\s*(?:✘\s+\d+|\d+\))\s+(?:\[[^\]]*\]\s+›\s+)?(\S+\.spec\.[cm]?[jt]sx?):(\d+):\d+\s+›(.*)$`)

// vitestFailure is a vitest line that says a test file failed: a test's `FAIL
// src/a.test.ts > title`, or `FAIL  src/a.test.ts [ src/a.test.ts ]` for a suite
// that failed whole, by an import or a hook. A workspace puts the project's
// label, `|web|`, before the file of either.
var vitestFailure = regexp.MustCompile(`^FAIL\s+(?:\|[^|]*\|\s+)?(\S+\.(?:test|spec)\.[cm]?[jt]sx?)(?:\s+>(.*)|\s+\[\s.*\s\])\s*$`)

// readVitestFailure is the test file a vitest FAIL line names and the title of
// the test, empty for a suite; ok is false for any other line.
func readVitestFailure(line string) (file, title string, ok bool) {
	m := vitestFailure.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	return m[1], strings.TrimSpace(m[2]), true
}

// TestNamesOf is the failing tests of a run's output as a rig's named-tests line
// takes them, each once, in order: go test's `--- FAIL: TestX/sub` as TestX,
// Playwright's `[shots] › tests/e2e/x.spec.ts:106:7 › title` as
// `tests/e2e/x.spec.ts:106` (a retry is the same test), a vitest FAIL line
// (readVitestFailure) as the file, which `vitest run <file>` runs alone; any
// other line as it is, except a title with no file and a name that starts with a
// dash, which a command would read as an option. A name the line can run alone
// on the target is what lets main's own red be found (mw-gq6.934). One function
// names the tests of the story's run and of the run on the target, so the two
// are compared by one name.
func TestNamesOf(output string) []string {
	failing, _ := FailingTests(output, 1<<30)
	for _, line := range strings.Split(strings.ReplaceAll(domain.StripANSI(WithoutExpectedFailures(output)), "\r\n", "\n"), "\n") {
		// The detail header of a failure, which the dot and line reporters print
		// in place of a ✘ line.
		if playwrightFailure.MatchString(line) {
			failing = append(failing, strings.TrimSpace(line))
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, line := range failing {
		name := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(name, "--- FAIL: "):
			name = strings.Fields(strings.TrimPrefix(name, "--- FAIL: "))[0]
			name, _, _ = strings.Cut(name, "/")
		case vitestFailure.MatchString(name):
			name, _, _ = readVitestFailure(name)
		case playwrightFailure.MatchString(name):
			m := playwrightFailure.FindStringSubmatch(name)
			name = m[1] + ":" + m[2]
		case strings.HasPrefix(name, "FAIL "):
			name = strings.TrimSpace(strings.TrimPrefix(name, "FAIL "))
		case strings.HasPrefix(name, "× "), strings.HasPrefix(name, "✘ "):
			// A title with no file: vitest's `× title` (its `FAIL file > title` line
			// names the same test) and a Playwright line the pattern above did not
			// read. A title is no name a command can run, and `--list` in one was
			// read by vitest as its option (mw-gq6.1569).
			name = ""
		}
		// A name that starts with a dash would be read as an option by the command
		// it is given to.
		if name != "" && !strings.HasPrefix(name, "-") && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// PlaywrightTitles is the title of each Playwright test a run's output says
// failed, by the name TestNamesOf gives it (`tests/e2e/x.spec.ts:106`): the last
// of the `›`-separated words of its line, without the duration or retry mark.
// A line's number changes when a branch adds a line above the test; its title
// does not (mw-gq6.967).
func PlaywrightTitles(output string) map[string]string {
	titles := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(domain.StripANSI(WithoutExpectedFailures(output)), "\r\n", "\n"), "\n") {
		m := playwrightFailure.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		words := strings.Split(playwrightTestKey(m[3]), " › ")
		if title := strings.TrimSpace(words[len(words)-1]); title != "" {
			if name := m[1] + ":" + m[2]; titles[name] == "" {
				titles[name] = title
			}
		}
	}
	return titles
}

// playwrightTestCall is a line that calls a Playwright test (`test(`,
// `test.only(`, `it.skip(`); test.describe( is a group, not a test.
var playwrightTestCall = regexp.MustCompile(`\b(?:test|it)(?:\.(?:only|skip|fixme|fail|slow))*\s*\(`)

// testCallLookback is how many lines above its title a test's call may start.
const testCallLookback = 5

// LineOfTestTitled is the line of the test titled title in a spec file's text:
// the line of its test( call, which is the line Playwright names it by, found
// from the line that holds the title. When the title is on several, the one
// nearest near; false when none holds it as a test's title.
func LineOfTestTitled(source, title string, near int) (int, bool) {
	lines := strings.Split(source, "\n")
	found, best := false, 0
	for i, text := range lines {
		if !strings.Contains(text, title) {
			continue
		}
		for j := i; j >= 0 && j >= i-testCallLookback; j-- {
			if !playwrightTestCall.MatchString(lines[j]) {
				continue
			}
			line := j + 1
			if !found || abs(line-near) < abs(best-near) {
				found, best = true, line
			}
			break
		}
	}
	return best, found
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// FailingPackages is the Go packages a run's output says failed, each once, in
// order: the import path of each `FAIL<tab><package>` line go test prints.
func FailingPackages(output string) []string {
	var packages []string
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "FAIL\t") {
			continue
		}
		if fields := strings.Fields(line); len(fields) > 1 && !seen[fields[1]] {
			seen[fields[1]] = true
			packages = append(packages, fields[1])
		}
	}
	return packages
}

// PackagesOutsideTheStory is the failing packages of a run's output when none of
// them holds a file the story changed (mw-gq6.861: the mail-notify tests failed
// the gate of stories that touched nothing under contrib/). It is nil when the
// output names no package, when a changed file lies in one of them, or when a
// changed file is one a build of every package reads (a Go file or module file
// at the root, the Makefile): the failure may be the story's then. A package is
// the directory a changed file is in, the tail of its import path.
func PackagesOutsideTheStory(output string, changed []string) []string {
	failing := FailingPackages(output)
	for _, file := range changed {
		dir := path.Dir(file)
		if dir == "." {
			switch base := path.Base(file); {
			case base == "go.mod", base == "go.sum", base == "go.work", base == "Makefile", strings.HasSuffix(base, ".go"):
				return nil
			}
			continue
		}
		for _, pkg := range failing {
			if pkg == dir || strings.HasSuffix(pkg, "/"+dir) {
				return nil
			}
		}
	}
	return failing
}

// MainRed is what a close-out found out about main: the tests it fails too, how
// long the finding took, and the bead that carries its fix.
type MainRed struct {
	Tests   []string
	Command string
	Took    time.Duration
	Bug     string
	NewBug  bool
	// Titles are the Playwright titles of Tests, by the same names (nil when
	// there are none): a later main that moved a test is asked by its title.
	Titles map[string]string
	// Sha is the commit of main the tests were seen to fail at, read from the
	// landing worktree they ran in ("" when it could not be read): the bug that
	// carries the red names it as 'Main's sha:', so a dispatch that sees its check
	// pass at that very commit holds it as a flake, not closes it as fixed
	// (mw-gq6.1750).
	Sha string

	// Others are the failing tests main does not fail, which passed alone on the
	// tree OthersPassedOn names (mw-gq6.2256): Tests are only those main fails.
	// Both are empty when main fails every failing test.
	Others         []string
	OthersPassedOn string

	// Gap is set when the home runs the same tests and passes them: the failure
	// is this host's, and Bug is the bug filed against the host (mw-gq6.1395).
	Gap *HostGap

	// Passed over are the open bugs that name the failing tests and were not
	// taken as the carrier, because each waits, itself or through the beads it
	// waits on, on the story held: a story held on such a bug would wait for a
	// bug that waits for it (mw-gq6.1908).
	PassedOver []PassedOverCarrier

	// Unchecked is why main alone was not seen red, when the check of it was cut
	// at its bound and every failing file is carried by an open bug (Carriers):
	// the story is held on them though main was not seen red (mw-gq6.2029). Bug
	// then holds the carriers joined by MainRedCarrierSep.
	Unchecked string
	Carriers  []string
}

// PassedOverCarrier is an open bug that would have carried main's red but waits
// on a story the hold is for, and the story it waits on.
type PassedOverCarrier struct {
	ID, Title string
	// Waits is the held story it waits on.
	Waits string
}

// HostGap is a failure of one host's own: the tests main fails there pass on the
// home.
type HostGap struct {
	// Host is the host that fails them, Home the host that passes them.
	Host, Home string
	// Line is the error line of the failing run, as the Builder of the bug is to
	// find it.
	Line string
}

// shaLine is the line 'Main's sha: <commit>' that ends a bug's description, as
// mw suite writes it for a failing file, or "" when the commit is not known.
func (m MainRed) shaLine() string {
	if sha := strings.TrimSpace(m.Sha); sha != "" {
		return fmt.Sprintf("\nMain's sha: %s\n", sha)
	}
	return ""
}

// Reason is the code a story held on this finding is filed under.
func (m MainRed) Reason() Reason {
	if m.Gap != nil {
		return ReasonHostGap
	}
	return ReasonMainRed
}

// RefusedWhy is the why of a refusal for tests the target (or a host's run of it)
// fails too: main is red, or the host has a gap.
func (m MainRed) RefusedWhy(target, command string) string {
	if m.Unchecked != "" {
		return m.uncheckedWhy()
	}
	var others string
	if len(m.Others) > 0 {
		others = fmt.Sprintf("; %s passed alone on %s", strings.Join(m.Others, ", "), m.OthersPassedOn)
	}
	if g := m.Gap; g != nil {
		return fmt.Sprintf("host gap: %s: %s; %s fail on %s alone on %s too (`%s`) and pass on %s, so the failure is not this branch's%s", g.Host, g.Line, m.tests(), target, g.Host, command, g.Home, others)
	}
	return fmt.Sprintf("main is red: %s fail on %s alone too (`%s`), so the failure is not this branch's%s", m.tests(), target, command, others)
}

// HeldOn is whose fix a story held on this finding waits for.
func (m MainRed) HeldOn() string {
	if m.Unchecked != "" {
		return m.carriedBySaid()
	}
	if m.Gap != nil {
		return m.Gap.Host + "'s fix"
	}
	return "main's fix"
}

// isHeldOnMainsFailure says a refusal's reason is the one a hold on main's red
// or on a host's gap answers.
func isHeldOnMainsFailure(r Reason) bool { return r == ReasonMainRed || r == ReasonHostGap }

func (m MainRed) tests() string { return strings.Join(m.Tests, ", ") }

// Title is prefix and then the failing tests, each named once (DistinctTests),
// as many as fit the title bd takes, and then how many more there are: bd
// refuses a title over domain.MaxTitleLength, and lampas main's red, whose
// tests together were 665 characters, went unfiled (mw-gq6.1521). The whole
// list stays in the bug's description and acceptance, where carriedBy looks.
func (m MainRed) Title(prefix string) string {
	names := DistinctTests(m.Tests)
	if len(names) == 0 {
		return domain.FitTitle(strings.TrimSpace(prefix))
	}
	more := func(shown int) string {
		if rest := len(names) - shown; rest > 0 {
			return fmt.Sprintf(" (+%d more)", rest)
		}
		return ""
	}
	for shown := len(names); shown > 0; shown-- {
		if title := prefix + strings.Join(names[:shown], ", ") + more(shown); len(title) <= domain.MaxTitleLength {
			return title
		}
	}
	// The first name alone is over the limit: it is cut short to fit.
	return domain.FitTitleToSteps(prefix+names[0], "", []string{"{{title}}" + more(1)}) + more(1)
}

// DistinctTests is tests with each failing test once, in their order: a bare
// step line (`× Then it works`) and the path that ends in it (`a.feature >
// Feature > Scenario > Then it works`, or Playwright's ` › `) name one test,
// and the bare line, the shorter, is kept.
func DistinctTests(tests []string) []string {
	bare := map[string]bool{}
	for _, test := range tests {
		if _, isPath := lastStepOf(test); !isPath {
			bare[strings.TrimSpace(strings.TrimLeft(test, "×✘✗ "))] = true
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, test := range tests {
		if step, isPath := lastStepOf(test); (isPath && bare[step]) || seen[test] {
			continue
		}
		seen[test] = true
		names = append(names, test)
	}
	return names
}

// lastStepOf is the last step of a test's path, and whether it is a path.
func lastStepOf(test string) (string, bool) {
	for _, sep := range []string{" > ", " › "} {
		if i := strings.LastIndex(test, sep); i >= 0 {
			return strings.TrimSpace(test[i+len(sep):]), true
		}
	}
	return "", false
}

// DefaultMainAloneBound is how long the run of the failing tests on the target
// branch may take (mw-gq6.929): the Clerk it stands in for took 27 minutes, and
// a close-out that waits as long has told the Mayor nothing sooner.
const DefaultMainAloneBound = 10 * time.Minute

// DefaultMainAloneSlotWait is how long the run of the failing tests on main may
// wait for one of the host's test-runner slots before it is given up on
// (mw-gq6.1421). The wait is no part of DefaultMainAloneBound: a host whose
// slots are all taken for a quarter of an hour had the run cut at 10 minutes
// without it ever starting, and the story was refused as its own fault.
const DefaultMainAloneSlotWait = 30 * time.Minute

type runBoundKey struct{}

// WithRunBound is ctx with how long the run it is given to may take once it has
// started: a NamedChecks adapter that waits for a test-runner slot before it runs
// begins this clock after the wait, as the gate's and the after-landing command's
// limits do (mw-gq6.1421). An adapter that reads none keeps the context's own
// deadline, the old whole-run bound.
func WithRunBound(ctx context.Context, bound time.Duration) context.Context {
	return context.WithValue(ctx, runBoundKey{}, bound)
}

// RunBoundOf is the bound WithRunBound gave ctx, 0 when it has none.
func RunBoundOf(ctx context.Context) time.Duration {
	bound, _ := ctx.Value(runBoundKey{}).(time.Duration)
	return bound
}

// RunCutError is what a run says when it began and was stopped at its bound
// (WithRunBound): the run was asked, and has no answer.
type RunCutError struct{ Bound time.Duration }

func (e *RunCutError) Error() string {
	return fmt.Sprintf("the run did not end in %s", e.Bound)
}

// MainNotCheckedWords start the first line of a refusal whose failing tests were
// not run alone on main (mw-gq6.1421): the Mayor reads the stop as main's
// unchecked word, not as the story's fault.
const MainNotCheckedWords = "main not checked"

// The labels a failing test is given in the note of a check of main alone
// (mw-gq6.929), one per test: it fails on main too, it fails only on the
// branch, or main was not asked, and why.
const (
	FailsOnMainToo = "fails on main too"
	BranchOnly     = "branch only"
	// NotOnMain is a test the target does not have, the branch added it, as each
	// runner tells it (namesOnTarget, mw-gq6.967, mw-gq6.2255).
	NotOnMain    = "not on main: the branch added it"
	NotRunPrefix = "not run: "
	// FailsOnTheHostOnly is the label of a test that fails on main on this host
	// but passes on the home (%s is this host): the host's gap (mw-gq6.1395).
	FailsOnTheHostOnly = "fails on %s only"
)

// maxLabelled is how many failing tests a note of labels lists one by one; the
// rest are counted by label.
const maxLabelled = 20

// labelNote is the note that says, of each of tests, whether it fails on main,
// by what it was checked at ("origin/main at abc1234"); label gives each test
// its label.
func labelNote(tests []string, at string, label func(test string) string) string {
	var lines []string
	counted := map[string]int{}
	var order []string
	for i, test := range tests {
		l := label(test)
		if i < maxLabelled {
			lines = append(lines, test+": "+l)
			continue
		}
		if counted[l] == 0 {
			order = append(order, l)
		}
		counted[l]++
	}
	for _, l := range order {
		lines = append(lines, fmt.Sprintf("and %d more: %s", counted[l], l))
	}
	return fmt.Sprintf("of the failing tests, run alone on %s: %s", at, strings.Join(lines, "; "))
}

// labelMain keeps note, the labels of a check of main alone, on the report: as a
// note, which the close-out's mail and ledger line carry, and as MainLabels,
// which a batch's mail has no notes to carry it by.
func labelMain(report *NextReport, note string) {
	report.Notes = append(report.Notes, note)
	report.MainLabels = note
}

// mainNotRunNote labels every test of tests "not run: <why>"; the story stops as it
// would have, since main was not asked.
func mainNotRunNote(tests []string, why string) string {
	return labelNote(tests, "main", func(string) string { return NotRunPrefix + why })
}

// labelNotRun is labelMain for tests main was not asked: every one is labelled
// "not run: <why>", and the report says main was not checked, so that the refusal
// opens with it (mw-gq6.1421).
func labelNotRun(report *NextReport, tests []string, why string) {
	report.MainNotChecked = why
	labelMain(report, mainNotRunNote(tests, why))
}

// mainNotCheckedWhy is why with "main not checked (<reason>)" before it when
// the stop is for failing tests and the check of main alone was not made, so
// that the refusal's first words say the story's fault is not told (mw-gq6.1421).
func (r *NextReport) mainNotCheckedWhy(reason Reason, why string) string {
	if (reason == ReasonTestsFail || reason == ReasonMergedTestsFail) && r.MainNotChecked != "" {
		return fmt.Sprintf("%s (%s): %s", MainNotCheckedWords, r.MainNotChecked, why)
	}
	return why
}

// mainAloneRun names the run of the failing tests on main alone in the waits for a
// calm host and the notes that come of them.
const mainAloneRun = "the run of the failing tests on main alone"

// waitForRoomFor says why the host has no room for the run what names, of the
// failing tests alone, or "" when it has. A host over its cores is waited on
// first, with the gate's own wait for a calm host (Next.calmed, up to Next.loadBound), because main's red holds a
// story and a host that is busy by day would otherwise charge the story an
// attempt for it (mw-gq6.930); the wait says so in the output and the notes. A
// host whose load or memory cannot be read has room. The factory's own running
// part workers are not counted against it (NoRoomBesidesPartWorkers, mw-gq6.1438).
func (n Next) waitForRoomFor(ctx context.Context, c *closeOut, report *NextReport, what string) string {
	reading, ok := n.readLoad(ctx)
	if !ok {
		return ""
	}
	if reading.NoRoomBesidesPartWorkers(n.Room) == "" {
		return ""
	}
	if reading.Busy() {
		var err error
		if reading, _, err = n.aloneWaits().calmedThen(ctx, report, c, what, "was not made", false, false); err != nil {
			// Far over its cores at the end of the bound: the host's own error
			// is the note of why, and the reading is the one it ended on.
			report.Notes = append(report.Notes, err.Error())
		}
	}
	why := reading.NoRoomBesidesPartWorkers(n.Room)
	if why != "" {
		// Waited for until the call had no time left: that is why it was not made.
		n.inCall.spent(n.Host + " has no room: " + why)
	}
	return why
}

// lacksRoom says whether waitForRoomFor would find the host with no room now.
func (n Next) lacksRoom(ctx context.Context) bool {
	reading, ok := n.readLoad(ctx)
	return ok && reading.NoRoomBesidesPartWorkers(n.Room) != ""
}

// mainAloneBounds is the bound a run of tests by name is cut at, and the most it
// may wait for a test-runner slot besides.
func (n Next) mainAloneBounds() (bound, slotWait time.Duration) {
	bound = n.MainAloneBound
	if bound <= 0 {
		bound = DefaultMainAloneBound
	}
	slotWait = n.MainAloneSlotWait
	if slotWait <= 0 {
		slotWait = DefaultMainAloneSlotWait
	}
	return bound, slotWait
}

// runNamedBounded runs tests by name in dir as rig's named-tests line does, and
// says why when the run was cut at its bound (mainAloneBounds): what a run cut
// there printed is not an answer (mw-gq6.1421).
func (n Next) runNamedBounded(ctx context.Context, rig string) func(dir string, names []string) (NamedRun, error, string) {
	bound, slotWait := n.mainAloneBounds()
	// The run is cut at its bound, which an adapter that waits for a test-runner
	// slot starts counting after the wait (WithRunBound); the wait and the run
	// together are cut at the bound and the most the wait may take.
	return func(dir string, names []string) (run NamedRun, err error, cut string) {
		bounded, cancel := context.WithTimeout(ctx, slotWait+bound)
		defer cancel()
		run, err = n.NamedChecks.RunNamed(WithRunBound(bounded, bound), rig, dir, names)
		var ended *RunCutError
		switch {
		case errors.As(err, &ended):
			return run, err, fmt.Sprintf("the run did not end in %s", ended.Bound)
		case ctx.Err() == nil && bounded.Err() != nil:
			return run, err, fmt.Sprintf("the run did not end in %s, a wait of up to %s for a test-runner slot not counted", bound, slotWait)
		}
		return run, err, ""
	}
}

// runWatched is run, a run of failing tests alone, with the host's wall clock
// watched through it (Next.Clock; nil watches nothing). stepped says why its red
// is no answer, when the clock was stepping meanwhile (mw-gq6.2343): the run is
// then read as one that could not be made, so that no bug is filed and no story
// held for the clock alone. It is "" of every other run, a green one too.
func (n Next) runWatched(ctx context.Context, run func() (NamedRun, error, string)) (got NamedRun, err error, cut, stepped string) {
	stop := WatchClockSteps(ctx, n.Clock)
	began := n.now()
	got, err, cut = run()
	steps := len(stop())
	if cut == "" && err == nil && got.Ran && !got.NotRun && !got.Passed && clockStepping(steps, n.now().Sub(began)) {
		stepped = fmt.Sprintf("%s's wall clock stepped back %d %s while it ran, over %d an hour, so its red is not counted",
			n.Host, steps, plural(steps, "time", "times"), SuiteClockStepsAnHour)
	}
	return got, err, cut, stepped
}

// mainAlone runs the tests failed (a failed run of the rig's tests) names, by
// name, on the target branch alone, in a throwaway landing worktree at base, and
// reports main's red when it fails every one of them too. Nil when it cannot be
// told, when main passes, or when main fails other tests than the story's: today's
// blame of the story then stands. The time the check took is a note of the run,
// and so on the ledger line.
//
// Whatever came of it, a note says of each failing test whether it fails on main
// too, fails on the branch only, passes alone on both main and the tree that
// failed (mainredmerged.go), is new on the branch (and then whether it passes
// alone on that tree, mw-gq6.2233), or was not run and why (mw-gq6.929), so that the
// Mayor reads it in the mail and sends no Clerk to find out. The run is made
// only when the host has room, is cut at Next.MainAloneBound, and its worktree is
// always taken away; none of that changes what the story's stop is.
func (n Next) mainAlone(ctx context.Context, c *closeOut, report *NextReport, failed Checked, base string) *MainRed {
	if n.NamedChecks == nil {
		return nil
	}
	tests := TestNamesOf(failed.Output)
	return n.mainAloneNamed(ctx, c, report, tests, PlaywrightTitles(failed.Output), goTestPackages(failed.Output), base, func() string {
		return n.whoseFailure(ctx, c, report, failed, base)
	})
}

// mainAloneNamed is mainAlone for tests already named, by the names TestNamesOf
// gives them, with titles the Playwright titles of them and packages the Go
// packages they failed in (each nil when there are none): a batch's check of the
// tests its rig's last hold on main's red named runs it on the new main before
// the gate (mw-gq6.1706). whose says whose the failure is, where main does not
// fail them all the same way.
func (n Next) mainAloneNamed(ctx context.Context, c *closeOut, report *NextReport, tests []string, titles map[string]string, packages map[string][]string, base string, whose func() string) *MainRed {
	if n.NamedChecks == nil || len(tests) == 0 {
		return nil
	}
	began := n.now()
	// The gate lock is waited for first, and the landing opened after: a host's
	// gate can queue for an hour, and the target moves meanwhile (mw-gq6.872). It is
	// given back for each wait for a calm host, the wait for room and the wait to run
	// again, and taken again after it (holdingWhole, mw-gq6.1085).
	defer n.holdingWhole(c, report, n.waitForTheGateLock(ctx, c, report, "the failing tests run alone"))()
	var at, dir, landedAt string
	var onTarget map[string]string
	var added map[string]bool
	closeTarget := func() {
		if dir == "" {
			return
		}
		if closeErr := n.Landing.CloseLanding(ctx, c.rigDir, dir); closeErr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, closeErr))
		}
		dir = ""
	}
	defer closeTarget()
	openTarget := func() bool {
		at = base
		if base == StartPoint(n.remote(), c.target) {
			// The target as the remote has it now; a batch's base is a commit and
			// stays the commit its gate ran on.
			at = n.freshTarget(ctx, c, report)
		}
		opened, err := n.Landing.OpenLanding(ctx, c.rigDir, base)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("main alone was not checked for %s: a landing of %s at %s could not be opened: %v", strings.Join(tests, ", "), c.path.Rig, base, err))
			labelNotRun(report, tests, fmt.Sprintf("a worktree of %s could not be opened: %s", base, firstLine(err.Error())))
			return false
		}
		dir = opened
		// The commit the landing worktree is at is the one the tests are run on.
		landedAt, _ = n.Landing.RefHead(ctx, dir, "HEAD")
		// A Playwright test is asked for on main at the line main has it at, which
		// a branch that added a line above it has moved (mw-gq6.967).
		onTarget, added = namesOnTarget(dir, tests, titles, packages)
		return true
	}
	// The wait for room is for the run on main, so it is not made where every
	// failing test is new and main has nothing to run (mw-gq6.2257): the run on
	// the tree makes its own. Where a test may be new the target is looked at
	// first, and taken away for the wait, as it moves meanwhile.
	look := mayBeNew(tests, titles, packages)
	if look && !openTarget() {
		return nil
	}
	if !look || (len(added) < len(tests) && n.lacksRoom(ctx)) {
		closeTarget()
		if why := n.waitForRoomFor(ctx, c, report, mainAloneRun); why != "" {
			labelNotRun(report, tests, n.Host+" has no room: "+why)
			return nil
		}
		if !openTarget() {
			return nil
		}
	}
	label := func(test, label string) string {
		if added[test] {
			return NotOnMain
		}
		return label
	}
	// shownLabel is label, but for a test the run on the tree showed to pass where
	// it did not clear them all: that test is told as passing there (mw-gq6.2286).
	shownLabel := func(test, otherwise string) string {
		switch {
		case c.alone.tree == nil || !slices.Contains(c.alone.shown, test):
			return label(test, otherwise)
		case added[test]:
			return c.alone.tree.newLabel()
		}
		return c.alone.tree.aloneLabel()
	}
	var asked, held []string // held are the tests main has
	askedSeen := map[string]bool{}
	for _, test := range tests {
		if added[test] {
			continue
		}
		held = append(held, test)
		if name := onTarget[test]; !askedSeen[name] {
			askedSeen[name] = true
			asked = append(asked, name)
		}
	}
	bound, slotWait := n.mainAloneBounds()
	runIn := n.runNamedBounded(ctx, c.path.Rig)
	if len(asked) == 0 {
		// Main has none of them, so there is nothing to run there: they are run
		// alone on the tree that failed, and nothing is said of main (mw-gq6.2233).
		if passed, alone := n.passesOnTheFailedTree(ctx, c, report, c.alone.tree, tests, runIn); passed {
			n.noVerdictOnTheStory(ctx, c, report, tests, added, 0, alone)
			labelMain(report, labelNote(tests, c.alone.tree.name(), func(string) string { return c.alone.tree.newLabel() }))
			return nil
		}
		labelMain(report, labelNote(tests, at, func(test string) string { return shownLabel(test, NotOnMain) }))
		return nil
	}
	runOnMain := func() (NamedRun, error, string, string) {
		return n.runWatched(ctx, func() (NamedRun, error, string) { return runIn(dir, asked) })
	}
	notRun := func(why string) *MainRed {
		report.Notes = append(report.Notes, fmt.Sprintf("main alone was not checked for %s: %s", strings.Join(tests, ", "), why))
		labelNotRun(report, tests, why)
		return nil
	}
	// A run cut at its bound is no verdict on the story: where every failing file
	// is carried by an open bug the story is held on them (mw-gq6.2029).
	cutRun := func(why string) *MainRed {
		notRun(why)
		return n.heldOnCarriersOfACutRun(ctx, c, report, tests, why, began)
	}
	before, _ := n.readLoad(ctx)
	run, err, cut, stepped := runOnMain()
	if cut != "" {
		return cutRun(cut)
	}
	if err == nil && run.Ran && !run.NotRun && !run.Passed {
		// A failure read with the host far over its cores is the host's more than
		// main's (mw-gq6.1064): it waits for the host to calm, as a gate does, and
		// the run is made once more; the second run's result stands.
		busy, again, waitErr := n.aloneWaits().waitToRunAgain(ctx, c, report, mainAloneRun, "them", before, false)
		if waitErr != nil {
			if n.inCall.spent(firstLine(waitErr.Error())) {
				return notRun(firstLine(waitErr.Error()))
			}
			return cutRun(firstLine(waitErr.Error()))
		}
		if again {
			first := run.Checked
			kept := n.keepAloneRun(ctx, c, report, "main alone", true, first)
			run, err, cut, stepped = runOnMain()
			n.keepAloneRun(ctx, c, report, "main alone", false, run.Checked)
			if cut != "" {
				return cutRun(cut)
			}
			report.Notes = append(report.Notes, firstRunKeptAt(ranTwice(mainAloneRun, n.Host, busy, first, run.Checked, err), kept))
		}
	}
	took := n.now().Sub(began)
	switch {
	case err != nil:
		report.Notes = append(report.Notes, fmt.Sprintf("main alone was not checked for %s: %v", strings.Join(tests, ", "), err))
		labelNotRun(report, tests, firstLine(err.Error()))
		return nil
	case !run.Ran:
		labelNotRun(report, tests, "the rig names no command to run tests by name")
		return nil
	case run.NotRun:
		labelNotRun(report, tests, n.namedWhy(ctx, "the command to run them by name did not start", c, report, run.Output))
		return nil
	case stepped != "":
		return notRun(stepped)
	case run.Passed && len(SkippedTests(run.Output, asked)) > 0:
		// A test that skipped itself has not passed: main alone cannot say whose the
		// failure is, and the refusal opens with main's unchecked word (mw-gq6.1878).
		skippedOnMain := skippedAmong(tests, onTarget, SkippedTests(run.Output, asked))
		why := "skipped itself on main"
		report.Notes = append(report.Notes, fmt.Sprintf("main alone skipped %s: cannot tell whose the failure is (checked in %s)", strings.Join(skippedOnMain, ", "), took.Round(time.Second)))
		report.MainNotChecked = fmt.Sprintf("%s %s", strings.Join(skippedOnMain, ", "), why)
		labelMain(report, labelNote(tests, at, func(test string) string {
			for _, s := range skippedOnMain {
				if s == test {
					return NotRunPrefix + why
				}
			}
			return label(test, BranchOnly)
		}))
		return nil
	case run.Passed:
		if passed, alone := n.passesOnTheFailedTree(ctx, c, report, c.alone.tree, tests, runIn); passed {
			// No verdict on the story: nothing is said of whose the failure is.
			n.noVerdictOnTheStory(ctx, c, report, tests, added, took, alone)
			labelMain(report, labelNote(tests, at, func(test string) string {
				if added[test] {
					return c.alone.tree.newLabel()
				}
				return c.alone.tree.label()
			}))
			return nil
		}
		report.Notes = append(report.Notes, fmt.Sprintf("main alone passes %s (checked in %s): %s", strings.Join(held, ", "), took.Round(time.Second), whose()))
		labelMain(report, labelNote(tests, at, func(test string) string { return shownLabel(test, BranchOnly) }))
		return nil
	}
	onMain := map[string]bool{}
	for _, name := range TestNamesOf(run.Output) {
		onMain[name] = true
	}
	// Each test is told by the name main knows it by.
	for _, test := range tests {
		if !added[test] && onMain[onTarget[test]] {
			onMain[test] = true
		}
	}
	if len(onMain) == 0 {
		// Failed, and named no test: a build that broke, say. Nothing is said of
		// any one test.
		labelNotRun(report, tests, n.namedWhy(ctx, "the run on main failed without naming a test", c, report, run.Output))
		return nil
	}
	// A test the branch added never fails on main, though main may hold another
	// at its line.
	failsOnMain := func(test string) bool { return !added[test] && onMain[test] }
	allOnMain := true
	var others []string // the tests main does not fail
	for _, test := range tests {
		if !failsOnMain(test) {
			allOnMain = false
			others = append(others, test)
		}
	}
	// What main does not fail is run alone on the tree that failed. No second
	// gate comes of it: what main fails stays main's and would fail it again.
	othersPass := false
	if !allOnMain {
		othersPass, _ = n.passesOnTheFailedTree(ctx, c, report, c.alone.tree, others, runIn)
	}
	c.alone.mainFails = slices.DeleteFunc(slices.Clone(tests), func(test string) bool { return !failsOnMain(test) })
	// What main fails is main's red where main fails them all, or where every
	// other one passes alone on the tree, which shows none of them to be the
	// story's (mw-gq6.2256): the story is held on those alone, and the run after
	// the hold judges the others afresh.
	mains := c.alone.mainFails
	var mainNames []string // main's names for the tests it fails
	for _, test := range mains {
		mainNames = append(mainNames, onTarget[test])
	}
	isRed := allOnMain || (othersPass && len(mains) > 0)
	// Main fails them on this host. When this host is not the home, the home is
	// asked to run them too before main is called red from this host's run alone: a
	// tool a cloud box lacks fails them there and nowhere else (mw-gq6.1395).
	var gap *HostGap
	if isRed {
		onHome := slices.DeleteFunc(slices.Clone(asked), func(name string) bool { return !slices.Contains(mainNames, name) })
		gap = n.hostGap(ctx, report, c.path.Rig, base, onHome, run, bound, slotWait)
	}
	labelMain(report, labelNote(tests, at, func(test string) string {
		if failsOnMain(test) {
			if gap != nil {
				return fmt.Sprintf(FailsOnTheHostOnly, gap.Host)
			}
			return FailsOnMainToo
		}
		return shownLabel(test, BranchOnly)
	}))
	if !allOnMain {
		said := ""
		if othersPass {
			said = fmt.Sprintf("%s passes alone on %s, so the failing tests are not shown to be the story's", strings.Join(others, ", "), c.alone.tree.name())
		} else {
			said = whose()
		}
		report.Notes = append(report.Notes, fmt.Sprintf("main alone fails other tests than %s (checked in %s): %s", strings.Join(tests, ", "), took.Round(time.Second), said))
		if !isRed {
			if othersPass {
				c.alone.mainFailsNoneOfThem(others)
			}
			return nil
		}
	}
	// The bug that carries main's red names the tests by main's own lines, which
	// a branch that moved a test does not change: a later story that fails the
	// same test at another line finds the same bug (mw-gq6.967).
	red := &MainRed{Tests: mainNames, Command: run.Command, Took: took, Gap: gap, Titles: titlesOnMain(mains, mainNames, titles), Sha: landedAt}
	if !allOnMain {
		red.Others, red.OthersPassedOn = others, c.alone.tree.name()
	}
	if gap != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("main alone fails %s on %s (checked in %s), and %s passes them by name: host gap, not main's red", red.tests(), gap.Host, took.Round(time.Second), gap.Home))
		return red
	}
	report.Notes = append(report.Notes, fmt.Sprintf("main alone fails %s too (checked in %s): main is red", red.tests(), took.Round(time.Second)))
	return red
}

// skippedAmong is the tests of tests that main was asked for by a name in
// skipped (onTarget gives the name main is asked for each).
func skippedAmong(tests []string, onTarget map[string]string, skipped []string) []string {
	asked := map[string]bool{}
	for _, name := range skipped {
		asked[name] = true
	}
	var found []string
	for _, test := range tests {
		if asked[onTarget[test]] {
			found = append(found, test)
		}
	}
	return found
}

// hostGap asks the home to run the tests main fails on this host by name, when
// this host is not the home and the port is given, and returns the gap when the
// home passes them: the failure is this host's. A home that fails them too, or
// could not be asked, leaves main's red as this host's run found it; why is a
// note either way (mw-gq6.1395). The home's run is given its bound as this
// host's is: counted from when it has a test-runner slot, so the call may take
// the bound and the most the wait for a slot may take (mw-gq6.1453).
func (n Next) hostGap(ctx context.Context, report *NextReport, rigName, base string, tests []string, here NamedRun, bound, slotWait time.Duration) *HostGap {
	if n.NamedElsewhere == nil || n.Home == nil {
		return nil
	}
	record, err := WhereIsHome(ctx, n.Home)
	if err != nil || record.Host == "" || record.Host == n.Host {
		return nil
	}
	home := record.Host
	bounded, cancel := context.WithTimeout(ctx, slotWait+bound)
	defer cancel()
	far, err := n.NamedElsewhere.RunNamedOn(WithRunBound(bounded, bound), home, rigName, base, tests)
	why := ""
	switch {
	case err != nil:
		why = firstLine(err.Error())
	case !far.Ran:
		why = "the rig names no command to run tests by name there"
	case far.NotRun:
		why = "the command to run them by name did not start: " + LastMeaningfulLines(far.Output, notRunLines, notRunLineLong)
	case far.Passed && len(SkippedTests(far.Output, tests)) > 0:
		why = "it skipped " + strings.Join(SkippedTests(far.Output, tests), ", ") + " itself, which is no pass"
	case !far.Passed:
		report.Notes = append(report.Notes, fmt.Sprintf("%s fails %s by name too: main is red, not the gap of %s", home, strings.Join(tests, ", "), n.Host))
		return nil
	}
	if why != "" {
		report.Notes = append(report.Notes, fmt.Sprintf("the failing tests were not run on %s, so main's failure on %s is not told from the host's own gap: %s", home, n.Host, why))
		return nil
	}
	return &HostGap{Host: n.Host, Home: home, Line: ErrorLineOf(here.Output)}
}

// ErrorLineOf is the line of a failing run's output that says what went wrong:
// the first meaningful line after the header of the first failure the output
// names (go test's `--- FAIL:`, vitest's ` FAIL  <file> > <title>` or
// Playwright's numbered `1) [project] › file:line › title`), which is the
// test's own message; else the last meaningful line of the output. Without
// this, vitest's closing Duration line was taken for the error (mw-gq6.1956).
func ErrorLineOf(output string) string {
	lines := strings.Split(strings.ReplaceAll(domain.StripANSI(output), "\r\n", "\n"), "\n")
	for i, line := range lines {
		if !isFailureHeader(strings.TrimSpace(line)) {
			continue
		}
		for _, next := range lines[i+1:] {
			next = strings.TrimSpace(next)
			if next != "" && next != "FAIL" && !strings.HasPrefix(next, "--- ") && !strings.HasPrefix(next, "=== ") && !isFailureHeader(next) {
				if said := LastMeaningfulLines(next, 1, notRunLineLong); said != "" {
					return said
				}
			}
		}
	}
	return LastMeaningfulLines(output, 1, notRunLineLong)
}

// failureHeaders are the headers of one failure in the runners' output other
// than go test's: vitest's `FAIL  <file> > <title>` (two or more spaces after
// FAIL, where go test's package line has a tab) and Playwright's `1) ... › ...`.
var failureHeaders = []*regexp.Regexp{
	regexp.MustCompile(`^FAIL {2,}\S`),
	regexp.MustCompile(`^\d+\) .*›`),
}

// isFailureHeader says whether line, trimmed, opens the report of one failed
// test in go test's, vitest's or Playwright's output.
func isFailureHeader(line string) bool {
	if strings.HasPrefix(line, "--- FAIL: ") {
		return true
	}
	for _, header := range failureHeaders {
		if header.MatchString(line) {
			return true
		}
	}
	return false
}

// titlesOnMain is the title of each test by the name main knows it by: titles
// is by the names tests were asked for, onMain the names main has them at.
func titlesOnMain(tests, onMain []string, titles map[string]string) map[string]string {
	kept := map[string]string{}
	for i, test := range tests {
		if title := titles[test]; title != "" {
			kept[onMain[i]] = title
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// namesOnTarget says how each failing test is asked for on the target, in dir,
// a worktree of it: a Playwright test (one titles names) by the line its title
// is at in the target's spec file, every other name as it is. added is the
// tests the target does not have, the branch added them, as each runner tells
// it: a Playwright test whose title the target's spec file does not hold, a
// vitest file that no file of the target is, and a Go test that no _test.go file
// of the packages it failed in declares on the target (packages, of
// goTestPackages). Where that cannot be told (dir cannot be read, the output
// named no package, no go.mod holds it) the test is not new: the target is asked.
func namesOnTarget(dir string, tests []string, titles map[string]string, packages map[string][]string) (names map[string]string, added map[string]bool) {
	names, added = map[string]string{}, map[string]bool{}
	tree := &targetTree{dir: dir}
	for _, test := range tests {
		names[test] = test
		title := titles[test]
		file, lineText, found := strings.Cut(test, ":")
		line, err := strconv.Atoi(lineText)
		if title == "" || !found || err != nil {
			switch {
			case len(packages[test]) > 0:
				if tree.lacksGoTest(test, packages[test]) {
					added[test] = true
				}
			case vitestFileName.MatchString(test):
				if tree.lacksFile(test) {
					added[test] = true
				}
			}
			continue
		}
		var source []byte
		if filepath.IsLocal(filepath.FromSlash(file)) {
			source, _ = os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		}
		if mainLine, there := LineOfTestTitled(string(source), title, line); there {
			names[test] = file + ":" + strconv.Itoa(mainLine)
		} else {
			added[test] = true
		}
	}
	return names, added
}

// mayBeNew says whether namesOnTarget could find any of tests new: one with a
// Playwright title or a Go package, or a vitest file.
func mayBeNew(tests []string, titles map[string]string, packages map[string][]string) bool {
	return slices.ContainsFunc(tests, func(test string) bool {
		return titles[test] != "" || len(packages[test]) > 0 || vitestFileName.MatchString(test)
	})
}

// vitestFileName is a test's name that is a vitest file, as TestNamesOf gives it.
var vitestFileName = regexp.MustCompile(`^\S+\.(?:test|spec)\.[cm]?[jt]sx?$`)

// goTestPackages is the Go packages each failing go test of output failed in, by
// the name TestNamesOf gives it: go test prints a package's `--- FAIL:` lines
// and then its `FAIL<tab><package>` line. A test whose package is not said is not
// in it.
func goTestPackages(output string) map[string][]string {
	packages := map[string][]string{}
	var waiting []string // failed tests whose package line is still to come
	for _, line := range strings.Split(strings.ReplaceAll(domain.StripANSI(WithoutExpectedFailures(output)), "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "--- FAIL: ") && len(fields) > 2:
			name, _, _ := strings.Cut(fields[2], "/")
			waiting = append(waiting, name)
		case strings.HasPrefix(line, "ok  \t"):
			waiting = nil
		case strings.HasPrefix(line, "FAIL\t") && len(fields) > 1:
			for _, name := range waiting {
				if !slices.Contains(packages[name], fields[1]) {
					packages[name] = append(packages[name], fields[1])
				}
			}
			waiting = nil
		}
	}
	return packages
}

// targetTree is a worktree of the target, asked which tests it has. Its files
// are listed once, when first asked for.
type targetTree struct {
	dir    string
	listed bool
	// files are its files by their slash paths from dir; nil when dir cannot be
	// read, so that nothing is said to be missing from it.
	files []string
}

func (t *targetTree) list() []string {
	if t.listed {
		return t.files
	}
	t.listed = true
	var files []string
	err := filepath.WalkDir(t.dir, func(file string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules"):
			return filepath.SkipDir
		case !entry.IsDir():
			rel, err := filepath.Rel(t.dir, file)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err == nil {
		t.files = files
	}
	return t.files
}

// lacksFile says the target has no file at name, at its root or below a
// directory a runner may have been run in. A name that leads out of the tree is
// not said to be missing.
func (t *targetTree) lacksFile(name string) bool {
	name = path.Clean(name)
	if !filepath.IsLocal(filepath.FromSlash(name)) || len(t.list()) == 0 {
		return false
	}
	return !slices.ContainsFunc(t.files, func(file string) bool {
		return file == name || strings.HasSuffix(file, "/"+name)
	})
}

// lacksGoTest says that in none of packages does the target declare the test
// name. A package no go.mod of the target holds cannot be looked in, and is not
// said to lack it.
func (t *targetTree) lacksGoTest(name string, packages []string) bool {
	declared := regexp.MustCompile(`(?m)^func\s+` + regexp.QuoteMeta(name) + `\s*[(\[]`)
	for _, pkg := range packages {
		dir, ok := t.packageDir(pkg)
		if !ok {
			return false
		}
		for _, file := range t.files {
			if path.Dir(file) != dir || !strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(filepath.Join(t.dir, filepath.FromSlash(file)))
			if err != nil || declared.Match(source) {
				return false
			}
		}
	}
	return true
}

// goModule is the line of a go.mod that names its module.
var goModule = regexp.MustCompile(`(?m)^module\s+"?([^\s"]+)`)

// packageDir is the directory of the package pkg in the target, by the go.mod of
// the longest module path that holds it; false when none does.
func (t *targetTree) packageDir(pkg string) (string, bool) {
	dir, longest := "", ""
	for _, file := range t.list() {
		if path.Base(file) != "go.mod" {
			continue
		}
		source, err := os.ReadFile(filepath.Join(t.dir, filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		m := goModule.FindSubmatch(source)
		if m == nil {
			continue
		}
		module := string(m[1])
		if (pkg != module && !strings.HasPrefix(pkg, module+"/")) || len(module) <= len(longest) {
			continue
		}
		longest, dir = module, path.Join(path.Dir(file), strings.TrimPrefix(pkg, module))
	}
	return dir, longest != ""
}

// MainAloneLogFileName is the file in a story's run that holds the whole output
// of a run on main alone that failed and named no test (mw-gq6.937).
const MainAloneLogFileName = "main-alone.log"

// The bounds of what a not-run label quotes of a run's output: this many of its
// last meaningful lines, each cut to this many characters.
const (
	notRunLines    = 3
	notRunLineLong = 120
)

// LastMeaningfulLines is the last lines of output that say something, up to
// lines of them, joined by " / ", each cut to long characters: a line with no
// letter or digit (a rule, a bare brace) says nothing, and nor does go test's
// bare FAIL or exit status line.
func LastMeaningfulLines(output string, lines, long int) string {
	all := strings.Split(strings.ReplaceAll(domain.StripANSI(output), "\r\n", "\n"), "\n")
	var kept []string
	for i := len(all) - 1; i >= 0 && len(kept) < lines; i-- {
		line := strings.TrimSpace(all[i])
		if !strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		if line == "FAIL" || strings.HasPrefix(line, "exit status ") {
			continue
		}
		if r := []rune(line); len(r) > long {
			line = string(r[:long]) + "..."
		}
		kept = append([]string{line}, kept...)
	}
	return strings.Join(kept, " / ")
}

// namedWhy is the label's reason for a run on main that did not give a name: a
// build that broke, a taken port, a hang, a name the parser missed. It says what
// the run printed last and keeps all of it beside the gate logs
// (runs/<story>/main-alone.log), naming the file, so that nobody has to guess
// from the command, which says nothing (mw-gq6.937).
func (n Next) namedWhy(ctx context.Context, what string, c *closeOut, report *NextReport, output string) string {
	why := what
	if last := LastMeaningfulLines(output, notRunLines, notRunLineLong); last != "" {
		why += ", it ended: " + last
	} else {
		why += " and printed nothing to say why"
	}
	if kept := n.keepMainAloneLog(ctx, c, report, output, ""); kept != "" {
		why += " (all of it in " + kept + ")"
	}
	return why
}

// aloneRunCap is the most main-alone.log holds of one of two runs of the failing
// tests alone, so that two such pairs, main's and the tree's, are no more than
// a gate log.
const aloneRunCap = GateLogCap/4 - 1<<10

// keepAloneRun keeps one of the two runs of the failing tests alone in where
// (main, or the tree that failed), the second having been made on a calmed host,
// under a line of main-alone.log that says which (mw-gq6.2373). A close-out with
// no vault, mw check's, keeps the first as a gate's first run is kept
// (keepFirstRun) and not the second, which stands. It returns the path of what it
// kept, empty when nothing was.
func (n Next) keepAloneRun(ctx context.Context, c *closeOut, report *NextReport, where string, first bool, run Checked) string {
	if n.Vault == nil && c.place == nil {
		if !first {
			return ""
		}
		return n.keepFirstRun(ctx, c, report, run, nil)
	}
	which := where + ", second run"
	if first {
		which = where + ", first run"
	}
	return n.keepMainAloneLog(ctx, c, report, run.Output, which)
}

// keepMainAloneLog writes the whole output of a run on main alone beside the
// story's gate logs, capped, after what an earlier run of the close-out or the
// batch left there, under a line that says which gate it was for (and, of a run
// that was made twice, which of the two it is: which), and returns
// its path from the vault's root, empty when there is nothing to keep, no vault
// (mw check writes nothing anywhere) or the write failed, which is a note and not a reason to say less.
func (n Next) keepMainAloneLog(ctx context.Context, c *closeOut, report *NextReport, output, which string) string {
	if n.Vault == nil || strings.TrimSpace(output) == "" {
		return ""
	}
	// A run that was made twice is kept already when its label asks for it again.
	if which == "" && output == c.mainLast {
		return c.recordPath(c.mainLog)
	}
	name := attemptRunFileName(MainAloneLogFileName, c.attempt())
	if c.mainKept == nil {
		c.mainKept = new(string)
	}
	var kept string
	switch {
	case which != "":
		kept = "=== mw: " + which + ", for " + c.gateSaid() + " ===\n" + capRunLogTo(name, output, aloneRunCap, aloneRunCap/4)
		if *c.mainKept != "" {
			kept = *c.mainKept + "\n" + kept
		}
		kept = capRunLog(name, kept)
	case *c.mainKept != "":
		kept = *c.mainKept + "\n=== mw: main alone again, for " + c.gateSaid() + " ===\n" + capRunLog(name, output)
	default:
		kept = capRunLog(name, output)
	}
	record, err := n.putRunFile(ctx, c, name, kept)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the whole output of the run on main alone could not be kept in the run of %s: %v", c.id, err))
		return ""
	}
	if record == "" {
		return ""
	}
	c.mainLog, *c.mainKept = name, kept
	if which != "" {
		c.mainLast = output
	}
	return record
}

// gateSaid is the gate a later run on main alone is for, as main-alone.log heads
// it.
func (c *closeOut) gateSaid() string {
	switch {
	case c.place == nil:
		return "a later gate of " + c.id
	case c.gateRun == 0:
		return "the check of main's red before the batch's gate"
	}
	return fmt.Sprintf("run %d of the gate on the batch", c.gateRun)
}

// whoseFailure is the end of the note a check of main alone leaves when main did
// not fail the story's tests the same way: "the failure is the story's", unless
// the packages that failed hold none of the files the story changed, which it
// says instead, so a flaky test in a package the story never touched is not put
// down to the story (mw-gq6.861).
func (n Next) whoseFailure(ctx context.Context, c *closeOut, report *NextReport, failed Checked, base string) string {
	const story = "the failure is the story's"
	if n.Changes == nil {
		return story
	}
	changed, err := n.Changes.ChangedFiles(ctx, c.rigDir, base, c.branch)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the files %s changed could not be read to tell whether the failing tests are outside them: %v", c.id, err))
		return story
	}
	if outside := PackagesOutsideTheStory(failed.Output, changed); len(outside) > 0 {
		return fmt.Sprintf("the failing tests are outside the story's files (%s holds none of the %d files it changed), so the failure may not be the story's", strings.Join(outside, ", "), len(changed))
	}
	return story
}

// carriedBy finds the open bug whose description names every failing test, or
// files a new held [bug] naming them, and records it on red. Only a story that
// is open or in progress carries: a held (deferred) one is not released, so a
// story waiting on it would wait without end (mw-gq6.1906). A story titled for
// main's red (MainRedCarrierPrefix, or HostGapCarrierPrefix for a gap) is taken
// before one that merely names the tests. Reading the open stories and filing
// are the close-out's only writes to beads that are not the story's own; a bug
// that could not be filed leaves red.Bug empty and says so.
func (n Next) carriedBy(ctx context.Context, c *closeOut, report *NextReport, red *MainRed) {
	if len(red.Carriers) > 0 {
		// Found by the files each carries (mw-gq6.2029).
		return
	}
	if lister, ok := n.Tracker.(UnfinishedLister); ok {
		stories, err := readRetrying(ctx, n, report, "the open stories", func() ([]StoryDetail, error) { return lister.UnfinishedStories(ctx) })
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the bug that carries main's red could not be looked for, the open stories being unreadable: %v", err))
		}
		prefix := MainRedCarrierPrefix
		if red.Gap != nil {
			prefix = HostGapCarrierPrefix
		}
		held := heldStoryIDs(c)
		waits := waitsOf(stories)
		var named string
	found:
		for _, d := range stories {
			if d.IsEpic || d.Closed() || d.Story.ID == c.id || (d.Merged().Rig != c.path.Rig && d.Merged().Rig != "") {
				continue
			}
			if status := strings.ToLower(strings.TrimSpace(d.Status)); status != StatusOpen && status != StatusInProgress {
				continue
			}
			for _, name := range red.Tests {
				if !strings.Contains(d.Description, name) {
					continue found
				}
			}
			// A bug of one host's gap carries that host's story only, and a bug of
			// main's red carries no host's.
			if (red.Gap != nil) != strings.HasPrefix(d.Story.Title, HostGapCarrierPrefix) ||
				(red.Gap != nil && !strings.HasPrefix(d.Story.Title, HostGapCarrierPrefix+red.Gap.Host+":")) {
				continue
			}
			// A bug that waits on the story held would never be released, and the
			// story would never run its close-out again (mw-gq6.1908).
			if on := waitsOnAny(waits, d.Story.ID, held); on != "" {
				red.PassedOver = append(red.PassedOver, PassedOverCarrier{ID: d.Story.ID, Title: d.Story.Title, Waits: on})
				continue
			}
			if strings.HasPrefix(d.Story.Title, prefix) {
				red.Bug = d.Story.ID
				return
			}
			if named == "" {
				named = d.Story.ID
			}
		}
		if named != "" {
			red.Bug = named
			return
		}
	}
	path := FiledPath(c.path, "", TesterKindBug)
	path.Files = ""
	story := NewStory{
		EpicID:     c.detail.EpicID,
		Standalone: c.detail.EpicID == "",
		Title:      red.Title(MainRedCarrierPrefix),
		Description: fmt.Sprintf("%s fails on %s by itself, with no story merged in: %s.\n\nFound by mw next on %s while closing out %s, whose merged result failed the same tests; "+
			"`%s` fails them too in a clean worktree of %s. Until it is fixed every landing of %s that runs the rig's tests meets the same failure, and the story is held on this bug (mw-gq6.645).\n",
			red.tests(), c.target, red.tests(), n.Host, c.id, red.Command, c.target, c.path.Rig) + red.shaLine(),
		Acceptance: fmt.Sprintf("1. %s pass on %s, run by name.\n2. The rig's gate passes.\nSweep: none, because mw next found the failure by running the tests on %s alone.", red.tests(), c.target, c.target),
		Priority:   1,
		Overrides:  path,
		Labels:     []string{LabelBug},
	}
	if gap := red.Gap; gap != nil {
		// The fix is on the host (a tool it lacks), so the bug is pathed to it, with
		// the why: a pin with no host_why is one dispatch moves to auto once the host
		// is full (mw-gq6.1996).
		path.Host = gap.Host
		path.HostWhy = fmt.Sprintf("the fix is a tool %s lacks, and only a session on %s can install and check it", gap.Host, gap.Host)
		story = NewStory{
			EpicID:     c.detail.EpicID,
			Standalone: c.detail.EpicID == "",
			Title:      red.Title(fmt.Sprintf(HostGapCarrierPrefix+"%s: %s fails ", gap.Host, gap.Line)),
			Description: fmt.Sprintf("%s fails on %s on %s, and passes on %s (the home): this is %s's gap, not main's red.\n\nThe error line: %s\n\nFound by mw next on %s while closing out %s, whose merged result failed the same tests; "+
				"`%s` fails them in a clean worktree of %s on %s, and %s passes them by name. The story is held on this bug until it is fixed, and then its close-out runs again (mw-gq6.1395).\n",
				red.tests(), c.target, gap.Host, gap.Home, gap.Host, gap.Line, n.Host, c.id, red.Command, c.target, gap.Host, gap.Home) + red.shaLine(),
			Acceptance: fmt.Sprintf("1. %s pass on %s, run by name on %s.\n2. The rig's gate passes on %s.\nSweep: other tools the rig's tests need that %s lacks; see the rig's README and contrib/boost-bootstrap.sh.", red.tests(), c.target, gap.Host, gap.Host, gap.Host),
			Priority:   1,
			Overrides:  path,
			Labels:     []string{LabelBug},
		}
	}
	if why := UnderOpenParent(ctx, n.Tracker, &story); why != "" {
		report.Notes = append(report.Notes, "the bug that carries main's red is filed "+why)
	}
	var id string
	err := writeRetrying(ctx, n, report, "the bug that carries main's red", func() error {
		var err error
		id, err = n.Tracker.CreateStory(ctx, story)
		return err
	})
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the bug that carries main's red could not be filed: %v", err))
		n.mailLostWrite(ctx, c, report, "the bug that carries main's red", fmt.Sprintf("%s is red on %s and nothing carries its fix; file a bug naming %s: %v", c.target, c.path.Rig, red.tests(), err))
		return
	}
	red.Bug, red.NewBug = id, true
}

// heldStoryIDs are the stories a hold on main's red is for: the story of a
// close-out, or every story a batch merged.
func heldStoryIDs(c *closeOut) []string {
	ids := []string{c.id}
	for _, own := range c.own {
		ids = append(ids, own.id)
	}
	return ids
}

// waitsOf maps each open story to the ids it waits on, as the listing says. A
// closed story waits on nothing that matters.
func waitsOf(stories []StoryDetail) map[string][]string {
	waits := make(map[string][]string, len(stories))
	for _, d := range stories {
		if d.Closed() {
			continue
		}
		waits[d.Story.ID] = d.Needs
	}
	return waits
}

// waitsOnAny is the one of targets that the story id waits on, directly or
// through the stories it waits on, or "" when it waits on none of them.
func waitsOnAny(waits map[string][]string, id string, targets []string) string {
	seen := map[string]bool{}
	var walk func(string) string
	walk = func(at string) string {
		if seen[at] {
			return ""
		}
		seen[at] = true
		for _, need := range waits[at] {
			if slices.Contains(targets, need) {
				return need
			}
			if found := walk(need); found != "" {
				return found
			}
		}
		return ""
	}
	return walk(id)
}

// passedOverNote says, for the hold's comment and mail, which open bugs were not
// taken as the carrier for waiting on the held story, and what was done instead.
func (r MainRed) passedOverNote() string {
	var lines []string
	for _, p := range r.PassedOver {
		lines = append(lines, fmt.Sprintf("%s (%s) names the failing tests but waits on %s, so it was not taken as the carrier: %s would wait for it and it for %s, and neither would move.", p.ID, p.Title, p.Waits, p.Waits, p.Waits))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\nIts wait was left as it is; the Mayor may drop it if main's red is the reason it exists."
}

// tellPassedOver comments on each open bug that was not taken as the carrier for
// waiting on a held story, so the Mayor who reads the bug finds why.
func (n Next) tellPassedOver(ctx context.Context, c *closeOut, report *NextReport, red *MainRed) {
	for _, p := range red.PassedOver {
		text := fmt.Sprintf("mw next on %s did not hold %s on this bug for main's red, though it names %s: this bug waits on %s, and the held story would wait for a bug that waits for it. Its wait on %s was left as it is; if main's red is why it waits, drop it with `bd dep remove %s %s`.",
			n.Host, c.id, red.tests(), p.Waits, p.Waits, p.ID, p.Waits)
		n.writeOrSay(ctx, c, report, "the note on the bug passed over", fmt.Sprintf("%s could not be told it was passed over", p.ID),
			func() error { return n.Tracker.CommentOnStory(ctx, p.ID, text) })
	}
}

// holdOnMainRed is what a close-out does in place of blaming a story for a
// failure main has too: the story is held waiting on the bead that carries
// main's fix (it blocks the story), recorded as run=close-out-again with
// mainred=<bead>, and nothing is merged, pushed, sent back or counted as an
// attempt. The next dispatch tick that finds the bead closed runs the close-out
// alone again, never a fresh Builder session. The mail says "Main is red", and
// goes only when a carrier awaits the Mayor's release (carrierAwaitsTheMayor).
//
// It holds only a story it can name the carrying bead for and make wait on it:
// when the bead could not be found or filed (the Mayor is mailed), or the
// tracker refused or failed the wait (a note says so), the story is not held,
// held is false, and the close-out goes on as it would have, keeping the
// send-back where only some of the failing tests are main's (mw-gq6.2256).
func (n Next) holdOnMainRed(ctx context.Context, c *closeOut, report *NextReport, red *MainRed, kept string) (rep NextReport, held bool) {
	if ctx.Err() != nil {
		return NextReport{}, false
	}
	defer func() {
		if !held {
			c.alone.mainRedBeside(red)
		}
	}()
	n.carriedBy(ctx, c, report, red)
	carrier := red.Bug
	if carrier == "" {
		return NextReport{}, false
	}
	// The wait is what holds the story: written first, and a story that cannot be
	// made to wait is not held (a hold on a bead it does not wait on parks it for
	// good), so the close-out goes on as it would have (mw-gq6.1911).
	for _, bead := range strings.Split(carrier, MainRedCarrierSep) {
		if err := writeRetrying(ctx, n, report, "the wait on main's fix", func() error { return n.Tracker.AddBlocker(ctx, c.id, bead) }); err != nil {
			why := fmt.Sprintf("%s could not be made to wait on %s: %v; it was not held on main's red", c.id, bead, err)
			if red.NewBug {
				why += fmt.Sprintf(" (%s was filed held by mw next for main's red, for the Mayor)", bead)
			}
			report.Notes = append(report.Notes, why)
			n.saidInEvents(ctx, report, c, why)
			return NextReport{}, false
		}
	}
	report.MainRed = red
	report.Reason = red.Reason()
	report.Why = fmt.Sprintf("main is red: %s, carried by %s", red.tests(), carrier)
	if red.Gap != nil {
		report.Why = fmt.Sprintf("host gap: %s: %s; %s passes %s by name; carried by %s", red.Gap.Host, red.Gap.Line, red.Gap.Home, red.tests(), carrier)
	}
	if red.Unchecked != "" {
		report.Why = red.uncheckedWhy()
	}

	note := fmt.Sprintf("mw next on %s did not blame %s (%s): the rig's tests fail on the merged result in %s, and `%s` fails them on %s alone too (checked in %s). Main is red.\n\n"+
		"%s carries the fix. The story is held waiting on it: its claim, worktree %s and branch %s are kept, it was not sent back, no attempt was counted, and "+
		"the next dispatch tick after %s is closed runs its close-out alone again, not a new Builder session. Nothing was pushed.",
		n.Host, c.id, ReasonMainRed, c.target, red.Command, c.target, red.Took.Round(time.Second), carrier, c.worktree, c.branch, carrier)
	subject := MailMainRed
	if gap := red.Gap; gap != nil {
		// The same hold, said as the host's: main is not red, one host lacks something.
		subject = MailHostGap
		note = fmt.Sprintf("mw next on %s did not blame %s (%s): the rig's tests fail on the merged result in %s, and `%s` fails them on %s alone too (checked in %s), "+
			"but %s runs %s by name and passes them. The failure is %s's own, not main's: %s\n\n"+
			"%s carries the fix, pathed to %s. The story is held waiting on it: its claim, worktree %s and branch %s are kept, it was not sent back, no attempt was counted, and "+
			"the next dispatch tick after %s is closed runs its close-out alone again, not a new Builder session. Nothing was pushed.",
			n.Host, c.id, ReasonHostGap, c.target, red.Command, c.target, red.Took.Round(time.Second), gap.Home, red.tests(), gap.Host, gap.Line,
			carrier, gap.Host, c.worktree, c.branch, carrier)
	}
	if red.Unchecked != "" {
		// Main was not seen red: its check was cut, and the bugs that carry the
		// failing files hold the story (mw-gq6.2029).
		subject = MailMainNotChecked
		note = fmt.Sprintf("mw next on %s did not blame %s: %s. The check of the failing tests on %s alone was cut (%s), so main was not seen red, and it was not seen green. "+
			"Every failing file (%s) is in the files key of an open bug, %s, so the story is held on them: its claim, worktree %s and branch %s are kept, it was not sent back, no attempt was counted, and "+
			"the next dispatch tick after the last of them is closed runs its close-out alone again, not a new Builder session. Nothing was pushed.",
			n.Host, c.id, report.Why, c.target, red.Unchecked, red.tests(), red.carriedBySaid(), c.worktree, c.branch)
	}
	if red.NewBug {
		note += fmt.Sprintf("\n\n%s was filed held by mw next, for the Mayor.", red.Bug)
	}
	if over := red.passedOverNote(); over != "" {
		note += "\n\n" + over
		n.tellPassedOver(ctx, c, report, red)
	}
	if kept != "" {
		note += "\n\n" + kept
	}
	n.writeOrSay(ctx, c, report, "the main-red state", fmt.Sprintf("%s could not be recorded as %s=%s", c.id, MainRedState, red.Bug),
		func() error { return n.Tracker.SetStoryState(ctx, c.id, MainRedState, red.Bug, report.Why) })
	n.writeOrSay(ctx, c, report, "the run state", fmt.Sprintf("%s could not be recorded as %s=%s", c.id, RunState, RunCloseOutAgain),
		func() error {
			return n.Tracker.SetStoryState(ctx, c.id, RunState, RunCloseOutAgain, "("+string(red.Reason())+") "+report.Why)
		})
	n.writeOrSay(ctx, c, report, "the hold on the story", "the hold could not be written on the story",
		func() error { return n.Tracker.CommentOnStory(ctx, c.id, note) })
	if err := n.ledger(ctx, c, report, NotLanded(red.Reason(), report.Why+"; held, close-out again once it is fixed")); err != nil {
		report.Notes = append(report.Notes, err.Error())
	}
	n.commit(ctx, c, report)
	if n.carrierAwaitsTheMayor(ctx, report, red) {
		n.mailTheMayor(ctx, c, report, subject, note)
	}
	return *report, true
}

// carrierAwaitsTheMayor says whether a hold on main's red asks the Mayor for
// anything (mw-gq6.2371): a bead mw filed now is held until the Mayor releases
// it, and so is one deferred since. With every carrier filed before and open or
// in progress the fix is in hand, and the hold is told on the story alone.
// Carriers that cannot be read are taken to await him, so nothing goes untold.
func (n Next) carrierAwaitsTheMayor(ctx context.Context, report *NextReport, red *MainRed) bool {
	if red.NewBug {
		return true
	}
	ids := strings.Split(red.Bug, MainRedCarrierSep)
	beads, err := readRetrying(ctx, n, report, "the beads that carry main's red", func() ([]StoryDetail, error) { return n.Tracker.ShowBeads(ctx, ids) })
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("whether %s is released could not be read, so the hold is mailed: %v", red.Bug, err))
		return true
	}
	released := map[string]bool{}
	for _, d := range beads {
		status := strings.ToLower(strings.TrimSpace(d.Status))
		released[d.Story.ID] = status == StatusOpen || status == StatusInProgress
	}
	return slices.ContainsFunc(ids, func(id string) bool { return !released[id] })
}

// mainRedWaitOver says whether a story held on main's red (MainRedState) may have
// its close-out run again: the bead that carries the fix is closed, or gone, or
// nothing was waited on. Unreadable, it is still waiting. wait is the bead.
func mainRedWaitOver(ctx context.Context, tracker WorkTracker, id string) (wait string, over bool, err error) {
	wait, err = tracker.StoryState(ctx, id, MainRedState)
	if err != nil {
		return "", false, err
	}
	if wait == "" || wait == MainRedFixed {
		return wait, true, nil
	}
	// A story held on several bugs (MainRedCarrierSep) waits for the last of them.
	ids := strings.Split(wait, MainRedCarrierSep)
	beads, err := tracker.ShowBeads(ctx, ids)
	if err != nil {
		return wait, false, err
	}
	for _, d := range beads {
		if slices.Contains(ids, d.Story.ID) && !d.Closed() {
			return wait, false, nil
		}
	}
	return wait, true, nil
}

// holdBatchOnMainRed is carriedBy for a batch that went red on main's own red:
// there is no one story to hold, so the bead that carries main's red is found or
// filed, and the batch is held with its stories queued; the Held mail says so.
func (n Next) holdBatchOnMainRed(ctx context.Context, bc *closeOut, nr *NextReport, red *MainRed) bool {
	n.carriedBy(ctx, bc, nr, red)
	if over := red.passedOverNote(); over != "" {
		nr.Notes = append(nr.Notes, over)
		n.tellPassedOver(ctx, bc, nr, red)
	}
	if red.Bug == "" {
		return false
	}
	nr.MainRed = red
	return true
}

var (
	goSkipLine      = regexp.MustCompile(`^\s*--- SKIP: (\S+)`)
	fileSkipCount   = regexp.MustCompile(`\(\d+ tests?[^)]*\b[1-9]\d* skipped`)
	summarySkipLine = regexp.MustCompile(`^\s*(?:Tests\s.*\b[1-9]\d* skipped|[1-9]\d* skipped\s*$)`)
	jsonSkipped     = regexp.MustCompile(`"status"\s*:\s*"(?:skipped|pending|todo)"|"numPendingTests"\s*:\s*[1-9]`)
)

// SkippedTests is the tests of tests the output of a run reports skipped: a test
// that skipped itself, for want of data/raw that is not linked in the checkout it
// ran in, has not passed, and a run of it alone says nothing of whose a failure
// is (mw-gq6.1878). go test's `--- SKIP:` lines name a test (a subtest by its
// parent); a vitest file line that counts skipped tests, or a `↓` line, and a
// Playwright `-` line name the file or file:line they hold. Where no line names
// one of tests but the run's summary, or its JSON, counts a skipped test, every
// one of tests is returned, as the run cannot say which it was.
func SkippedTests(output string, tests []string) []string {
	skipped := map[string]bool{}
	summary := false
	for _, line := range strings.Split(strings.ReplaceAll(domain.StripANSI(output), "\r\n", "\n"), "\n") {
		if m := goSkipLine.FindStringSubmatch(line); m != nil {
			parent, _, _ := strings.Cut(m[1], "/")
			skipped[parent] = true
			continue
		}
		trimmed := strings.TrimSpace(line)
		counted := fileSkipCount.MatchString(line)
		arrow := strings.HasPrefix(trimmed, "\u2193 ")
		dash := strings.HasPrefix(trimmed, "- ")
		if counted || arrow || dash {
			for _, test := range tests {
				if strings.Contains(line, test) && (counted || arrow || strings.Contains(line, test+":")) {
					skipped[test] = true
				}
			}
		}
		summary = summary || summarySkipLine.MatchString(line) || jsonSkipped.MatchString(line)
	}
	var found []string
	for _, test := range tests {
		if skipped[test] {
			found = append(found, test)
		}
	}
	if len(found) == 0 && summary {
		return append([]string(nil), tests...)
	}
	return found
}
