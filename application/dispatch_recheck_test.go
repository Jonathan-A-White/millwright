package application_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

const greekSpec = "tests/e2e/greek-audio.spec.ts"

// stubRechecks is the SpecRechecker a dispatch test gives: it answers what it
// was told to and remembers what it was asked.
type stubRechecks struct {
	answer application.SpecRecheck
	err    error
	asked  []string
	// lock, when it is set, is the gate lock the re-run is watched under: held
	// holds how many locks were out when each re-run began.
	lock *aGateLock
	held []int
	// during, when it is set, runs inside each re-run: what happens elsewhere
	// while the spec runs.
	during func()
}

func (s *stubRechecks) Recheck(_ context.Context, rig, spec string) (application.SpecRecheck, error) {
	s.asked = append(s.asked, rig+" "+spec)
	if s.during != nil {
		s.during()
	}
	if s.lock != nil {
		s.held = append(s.held, s.lock.taken-s.lock.freed)
	}
	return s.answer, s.err
}

// aSuiteBug is a ready story of the factory's epic filed the way mw suite --file
// files one: labelled bug and suite, naming the one spec in its files key.
func aSuiteBug(t *testing.T, tracker *apptest.FakeTracker, id string, labels ...string) {
	t.Helper()
	tracker.AddStory("mw-gq6", domain.Story{
		ID:        id,
		Title:     "[bug] lampas main: " + greekSpec + " fails on main",
		Overrides: domain.Path{Files: greekSpec},
	})
	if err := tracker.SetLabels(id, labels...); err != nil {
		t.Fatalf("labelling %s: %v", id, err)
	}
}

func TestADispatchClosesASuiteBugWhoseSpecPassesOnMainAndStartsNoSession(t *testing.T) {
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	recheck := &stubRechecks{answer: application.SpecRecheck{
		Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: true, Tests: 3, Tail: "  3 passed (4.1s)\n",
	}}
	dispatch.Rechecks = recheck

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(recheck.asked) != 1 || recheck.asked[0] != "millwright "+greekSpec {
		t.Fatalf("the re-run was asked for %v, want the spec of the bug on its rig", recheck.asked)
	}
	want := "already fixed on main at 9f3c2ab41: " + greekSpec + " passes (3 tests)"
	if got := tracker.CloseReason("mw-gq6.1"); got != want {
		t.Errorf("close reason:\n got %q\nwant %q", got, want)
	}
	if said := strings.Join(tracker.Comments("mw-gq6.1"), "\n"); !strings.Contains(said, "3 passed (4.1s)") {
		t.Errorf("the comment should carry the run's tail, got %q", said)
	}
	if len(report.Started) != 0 || len(report.Failed) != 0 {
		t.Errorf("nothing should be started, got %+v", report)
	}
	if len(report.FixedOnMain) != 1 || report.FixedOnMain[0].StoryID != "mw-gq6.1" {
		t.Errorf("the report should name the story closed, got %+v", report.FixedOnMain)
	}
	if d, _ := tracker.ShowStory(context.Background(), "mw-gq6.1"); d.Assignee != "" {
		t.Errorf("the story was claimed by %q", d.Assignee)
	}
	if len(worktrees.added) != 0 {
		t.Errorf("a worktree was cut: %v", worktrees.added)
	}
	if sessions := runner.Started(); len(sessions) != 0 {
		t.Errorf("a session was started: %v", sessions)
	}
	if !strings.Contains(report.String(), "already fixed on main at") {
		t.Errorf("the report should say it, got:\n%s", report.String())
	}
}

func TestADispatchStartsASuiteBugWhoseSpecStillFailsOnMain(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: "9f3c2ab", Passed: false, Tail: "1 failed"}}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
		t.Fatalf("started %v, want the bug dispatched as before", ids)
	}
	if len(report.FixedOnMain) != 0 || tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("a failing spec must not close the bug: %+v", report.FixedOnMain)
	}
}

func TestADispatchStartsASuiteBugItCouldNotRerunAndSaysWhy(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	dispatch.Rechecks = &stubRechecks{err: errors.New("cutting a worktree of millwright: no tree")}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
		t.Fatalf("started %v, want the bug dispatched as before", ids)
	}
	if !strings.Contains(report.Started[0].Recheck, "no tree") {
		t.Errorf("the started story should carry why it was not re-run, got %q", report.Started[0].Recheck)
	}
	if !strings.Contains(report.String(), "not re-run on main first: ") || !strings.Contains(report.String(), "no tree") {
		t.Errorf("the dispatch line should say so, got:\n%s", report.String())
	}
	if tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("a re-run that could not be made must not close the bug")
	}
}

func TestADispatchNeverRerunsAStoryThatIsNotASuiteBugOrNamesMoreThanOneSpec(t *testing.T) {
	for name, story := range map[string]struct {
		labels []string
		files  string
	}{
		"no suite label":   {[]string{application.LabelBug}, greekSpec},
		"no label at all":  {nil, greekSpec},
		"two files":        {[]string{application.LabelBug, application.LabelSuite}, greekSpec + ",tests/e2e/b.spec.ts"},
		"a glob":           {[]string{application.LabelBug, application.LabelSuite}, "tests/e2e/*.spec.ts"},
		"not a test file":  {[]string{application.LabelBug, application.LabelSuite}, "src/audio.ts"},
		"no files at all":  {[]string{application.LabelBug, application.LabelSuite}, ""},
		"a flaky bug":      {[]string{application.LabelBug, application.LabelSuite}, greekSpec},
		"a spec with text": {[]string{application.LabelBug, application.LabelSuite}, greekSpec + " and more"},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			title := "A story"
			if name == "a flaky bug" {
				title = "[bug] lampas main: " + greekSpec + " is flaky on main (failed, then passed alone)"
			}
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: title, Overrides: domain.Path{Files: story.files}})
			if err := tracker.SetLabels("mw-gq6.1", story.labels...); err != nil {
				t.Fatal(err)
			}
			recheck := &stubRechecks{answer: application.SpecRecheck{Passed: true}}
			dispatch.Rechecks = recheck

			report, err := dispatch.Run(context.Background())
			if err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			if len(recheck.asked) != 0 {
				t.Errorf("the re-run was asked for %v, want none", recheck.asked)
			}
			if ids := startedIDs(report); len(ids) != 1 {
				t.Errorf("started %v, want the story dispatched as before", ids)
			}
		})
	}
}

func TestADryRunDoesNotRerunASuiteBug(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	recheck := &stubRechecks{answer: application.SpecRecheck{Passed: true}}
	dispatch.Rechecks = recheck
	dispatch.DryRun = true

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(recheck.asked) != 0 || len(report.FixedOnMain) != 0 {
		t.Errorf("a dry run re-ran %v and closed %v", recheck.asked, report.FixedOnMain)
	}
}

// A closed-before-dispatch story takes none of the sessions the cap counts.
func TestAStoryClosedBeforeDispatchTakesNoSlotOfTheCap(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.2", Title: "Another story"})
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: "abc", Passed: true, Tests: 1}}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.2" {
		t.Fatalf("started %v, want mw-gq6.2 to take the one slot", ids)
	}
}

// aBusyGateLock is a host gate lock another gate holds for as long as the
// asker is willing to wait.
type aBusyGateLock struct{ by string }

func (b aBusyGateLock) Take(ctx context.Context, _ string, held func(string)) (application.GateTurn, error) {
	if held != nil {
		held(b.by)
	}
	<-ctx.Done()
	return application.GateTurn{}, ctx.Err()
}

func TestTheSuiteBugRecheckRunsOnlyWhileTheGateLockIsHeldAndGivesItBackWhateverItFinds(t *testing.T) {
	for name, answer := range map[string]struct {
		found application.SpecRecheck
		err   error
	}{
		"a pass":       {found: application.SpecRecheck{Spec: greekSpec, Sha: "abc", Passed: true, Tests: 1}},
		"a fail":       {found: application.SpecRecheck{Spec: greekSpec, Sha: "abc", Passed: false}},
		"a cannot-run": {err: errors.New("no tree")},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
			lock := &aGateLock{}
			recheck := &stubRechecks{answer: answer.found, err: answer.err, lock: lock}
			dispatch.Rechecks = recheck
			dispatch.GateLock = lock

			if _, err := dispatch.Run(context.Background()); err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			if len(recheck.held) != 1 || recheck.held[0] != 1 {
				t.Errorf("the re-run should begin with the gate lock held once, got %v", recheck.held)
			}
			if lock.taken != 1 || lock.freed != 1 {
				t.Errorf("the lock should be taken once and given back, got taken %d freed %d", lock.taken, lock.freed)
			}
			if lock.holders[0] != "mw-gq6.1" {
				t.Errorf("the lock should be taken for the story, got %v", lock.holders)
			}
		})
	}
}

func TestASuiteBugIsNotRerunWhileAnotherGateHoldsTheLockAndIsDispatchedAsBefore(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	recheck := &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: "abc", Passed: true, Tests: 1}}
	dispatch.Rechecks = recheck
	dispatch.GateLock = aBusyGateLock{by: "mw-x.9"}
	dispatch.GateWait = time.Millisecond

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(recheck.asked) != 0 {
		t.Errorf("the re-run was made without the gate lock: %v", recheck.asked)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
		t.Fatalf("started %v, want the bug dispatched as before", ids)
	}
	if tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("a bug that was not re-run must not be closed")
	}
	if !strings.Contains(report.Started[0].Recheck, "not re-checked: the gate is busy") {
		t.Errorf("the started story should say the gate was busy, got %q", report.Started[0].Recheck)
	}
	if !strings.Contains(report.String(), "not re-checked: the gate is busy") {
		t.Errorf("the dispatch line should say so, got:\n%s", report.String())
	}
}

func TestASuiteBugIsDispatchedWhenTheGateLockCannotBeTakenForAnotherReason(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	recheck := &stubRechecks{answer: application.SpecRecheck{Passed: true}}
	dispatch.Rechecks = recheck
	dispatch.GateLock = &aGateLock{refuse: errors.New("no room for the lock file")}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(recheck.asked) != 0 || len(startedIDs(report)) != 1 {
		t.Fatalf("re-ran %v, started %v", recheck.asked, startedIDs(report))
	}
	if got := report.Started[0].Recheck; !strings.Contains(got, "not re-checked") || !strings.Contains(got, "no room for the lock file") {
		t.Errorf("the line should say why, got %q", got)
	}
}

func recheckSuite(runs *apptest.FakeSuiteRunner) (application.Suite, *apptest.FakeSuiteTrees) {
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/lampas", "9f3c2ab41d0e")
	trees := &apptest.FakeSuiteTrees{}
	return application.Suite{
		Trees:  trees,
		Heads:  heads,
		Runner: runs,
		Rigs:   map[string]string{"lampas": "/rigs/lampas"},
		Tests:  map[string]string{"lampas": "npm test"},
		ChangedSpecs: map[string]string{
			"lampas": "npx playwright test " + application.SpecsPlaceholder,
		},
	}, trees
}

func TestASuiteRechecksOneSpecAloneOnMainWithTheCommandItRunsFilesWith(t *testing.T) {
	runs := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		return application.Checked{Passed: true, Output: "Running 3 tests using 1 worker\n  3 passed (4.1s)\n"}, nil
	}}
	suite, trees := recheckSuite(runs)

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil {
		t.Fatalf("re-running: %v", err)
	}
	if !got.Passed || got.Tests != 3 || got.Sha != "9f3c2ab41d0e" || got.Spec != greekSpec {
		t.Errorf("got %+v, want a pass of 3 tests at the main sha", got)
	}
	if !strings.Contains(got.Tail, "3 passed") {
		t.Errorf("the tail should hold the end of the run, got %q", got.Tail)
	}
	ran := runs.Ran()
	if len(ran) != 1 || ran[0].Command != "npx playwright test "+greekSpec {
		t.Fatalf("ran %+v, want the changed-specs command with just the spec", ran)
	}
	if len(trees.Added()) != 1 || trees.Live() != 0 {
		t.Errorf("one worktree should be cut and taken away, added %v live %d", trees.Added(), trees.Live())
	}
}

func TestASuiteRechecksAnUnitTestFileWithTheTestsCommand(t *testing.T) {
	runs := &apptest.FakeSuiteRunner{}
	suite, _ := recheckSuite(runs)
	if _, err := suite.Recheck(context.Background(), "lampas", "src/dates.test.ts"); err != nil {
		t.Fatal(err)
	}
	if ran := runs.Ran(); len(ran) != 1 || ran[0].Command != "npm test -- src/dates.test.ts" {
		t.Errorf("ran %+v, want the unit runner with the file after --", ran)
	}
}

func TestASuiteRecheckOfASpecThatFailsIsNotAPassAndOneThatCannotRunIsAnError(t *testing.T) {
	failing := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		return application.Checked{Passed: false, Output: "  1) [shots] › " + greekSpec + ":4:1 › plays\n  1 failed\n"}, nil
	}}
	suite, _ := recheckSuite(failing)
	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil || got.Passed {
		t.Errorf("a failing spec is an answer, not an error: %+v, %v", got, err)
	}

	notRun := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		return application.Checked{NotRun: true, Output: "sh: npx: not found"}, nil
	}}
	suite, _ = recheckSuite(notRun)
	if _, err := suite.Recheck(context.Background(), "lampas", greekSpec); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a command that could not be run is an error saying why, got %v", err)
	}

	suite, _ = recheckSuite(&apptest.FakeSuiteRunner{})
	if _, err := suite.Recheck(context.Background(), "nosuchrig", greekSpec); err == nil {
		t.Errorf("a rig this host does not have is an error")
	}
}

// A re-run is made in a worktree just cut from main, which has no node_modules:
// a changed-specs command that builds first (lampas's) finds no tsc there. The
// runner below is as honest as that: the dependencies are there only when the
// command installs them before it builds (mw-gq6.638).
func TestASuiteRecheckInstallsTheRigsDependenciesBeforeItBuildsAndRunsTheSpec(t *testing.T) {
	runs := &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
		install, build := strings.Index(command, "npm ci"), strings.Index(command, "npm run build")
		if build >= 0 && (install < 0 || install > build) {
			return application.Checked{NotRun: true, Output: "> tsc -b && vite build\nsh: 1: tsc: not found\n"}, nil
		}
		return application.Checked{Passed: true, Output: "  2 passed (6.0s)\n"}, nil
	}}
	suite, _ := recheckSuite(runs)
	suite.Tests["lampas"] = "npm ci --no-audit --no-fund && TZ=UTC npm test && npm run typecheck && npm run build"
	suite.ChangedSpecs["lampas"] = "npm run build && TZ=UTC npx playwright test --project=shots " + application.SpecsPlaceholder

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil || !got.Passed || got.Tests != 2 {
		t.Fatalf("got %+v, %v, want a pass of 2 tests", got, err)
	}
	ran := runs.Ran()
	want := "npm ci --no-audit --no-fund && npm run build && TZ=UTC npx playwright test --project=shots " + greekSpec
	if len(ran) != 1 || ran[0].Command != want {
		t.Errorf("ran %+v, want the install, then the changed-specs command: %s", ran, want)
	}
}

func TestASuiteRecheckOfAnUnitTestFileAddsNoSecondInstall(t *testing.T) {
	runs := &apptest.FakeSuiteRunner{}
	suite, _ := recheckSuite(runs)
	suite.Tests["lampas"] = "npm ci --no-audit --no-fund && npm test"
	if _, err := suite.Recheck(context.Background(), "lampas", "src/dates.test.ts"); err != nil {
		t.Fatal(err)
	}
	if ran := runs.Ran(); len(ran) != 1 || ran[0].Command != "npm ci --no-audit --no-fund && npm test -- src/dates.test.ts" {
		t.Errorf("ran %+v, want the install and the unit runner with the file, one install", ran)
	}
}

func TestASuiteRecheckOfARigWhoseTestsInstallNothingRunsTheSpecCommandAsItIs(t *testing.T) {
	runs := &apptest.FakeSuiteRunner{}
	suite, _ := recheckSuite(runs)
	suite.Tests["lampas"] = "make test"
	if _, err := suite.Recheck(context.Background(), "lampas", greekSpec); err != nil {
		t.Fatal(err)
	}
	if ran := runs.Ran(); len(ran) != 1 || ran[0].Command != "npx playwright test "+greekSpec {
		t.Errorf("ran %+v, want the changed-specs command alone", ran)
	}
}

// A rig's [tests] line is the whole gate (lampas's runs typecheck, lint and
// build after its unit tests); a re-run of one unit-test file runs the file
// through the unit runner and nothing else (mw-gq6.639).
func TestASuiteRecheckOfAnUnitTestFileRunsOnlyTheFileThroughTheUnitRunnerNotTheWholeTestsLine(t *testing.T) {
	for name, c := range map[string]struct{ tests, want string }{
		"lampas: install, unit runner, then the rest of the gate": {
			"npm ci --no-audit --no-fund && TZ=UTC npm test && npm run typecheck && npm run lint && npm run build",
			"npm ci --no-audit --no-fund && TZ=UTC npm test -- src/dates.test.ts",
		},
		"unit runner last, after lint and tsc": {
			"npm ci --no-audit --no-fund && npm run lint && npx tsc -b && npm test",
			"npm ci --no-audit --no-fund && npm test -- src/dates.test.ts",
		},
		"no install": {"npm run lint && npm run test", "npm run test -- src/dates.test.ts"},
		"runner that already has arguments": {
			"npm ci && npm test -- --reporter=dot && npm run build",
			"npm ci && npm test -- --reporter=dot src/dates.test.ts",
		},
		"vitest called directly": {"npm ci && npx vitest run && npm run build", "npm ci && npx vitest run src/dates.test.ts"},
	} {
		t.Run(name, func(t *testing.T) {
			runs := &apptest.FakeSuiteRunner{}
			suite, _ := recheckSuite(runs)
			suite.Tests["lampas"] = c.tests
			if _, err := suite.Recheck(context.Background(), "lampas", "src/dates.test.ts"); err != nil {
				t.Fatal(err)
			}
			if ran := runs.Ran(); len(ran) != 1 || ran[0].Command != c.want {
				t.Errorf("ran %+v, want %q", ran, c.want)
			}
		})
	}
}

func TestASuiteRecheckOfAnUnitTestFileOfARigWithNoWayToRunOneFileAloneRunsNothingAndSaysSo(t *testing.T) {
	for name, tests := range map[string]string{
		"make":      "make test && scripts/check-codemap.sh",
		"coverage":  "npm ci && npm run lint && npm run test:coverage && npm run build",
		"a wrapper": "whisper-hid-gate",
	} {
		t.Run(name, func(t *testing.T) {
			runs := &apptest.FakeSuiteRunner{}
			suite, trees := recheckSuite(runs)
			suite.Tests["lampas"] = tests
			_, err := suite.Recheck(context.Background(), "lampas", "src/dates.test.ts")
			if err == nil || !strings.Contains(err.Error(), "no way to run one unit-test file alone") {
				t.Fatalf("got %v, want an error saying the rig has no way to run one file alone", err)
			}
			if ran := runs.Ran(); len(ran) != 0 || len(trees.Added()) != 0 {
				t.Errorf("nothing should be run or cut, ran %+v, added %v", ran, trees.Added())
			}
		})
	}
}

func TestADispatchLineSaysAUnitTestBugOfARigWithNoWayToRunOneFileAloneWasNotReRun(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{
		ID: "mw-gq6.1", Title: "[bug] millwright main: src/dates.test.ts fails on main",
		Overrides: domain.Path{Files: "src/dates.test.ts"},
	})
	if err := tracker.SetLabels("mw-gq6.1", application.LabelBug, application.LabelSuite); err != nil {
		t.Fatal(err)
	}
	runs := &apptest.FakeSuiteRunner{}
	suite, _ := recheckSuite(runs)
	suite.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	suite.Tests = map[string]string{"millwright": "make test"}
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/millwright", "9f3c2ab41d0e")
	suite.Heads = heads
	dispatch.Rechecks = suite

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
		t.Fatalf("started %v, want the bug dispatched as before", ids)
	}
	if !strings.Contains(report.String(), "not re-run on main first: ") || !strings.Contains(report.String(), "no way to run one unit-test file alone") {
		t.Errorf("the dispatch line should say so, got:\n%s", report.String())
	}
	if ran := runs.Ran(); len(ran) != 0 {
		t.Errorf("ran %+v", ran)
	}
}

// A bug whose spec fails on main while the host is far over its cores, and
// never calms, was neither found fixed nor found still broken (mw-gq6.1070):
// the dispatch notes a skip, says so on the started line, and does not close or
// claim it as a settled answer.
func TestADispatchNotesASkipForASuiteBugWhoseRecheckFailedOnAHostThatNeverCalmed(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	runs := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		return application.Checked{Output: "  1) [shots] › " + greekSpec + ":4:1 › plays\n  1 failed\n"}, nil
	}}
	suite, _ := recheckSuite(runs)
	suite.Rigs = map[string]string{"millwright": "/rigs/millwright"}
	suite.Tests = map[string]string{"millwright": "npm test"}
	suite.ChangedSpecs = map[string]string{"millwright": "npx playwright test " + application.SpecsPlaceholder}
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/millwright", "9f3c2ab41d0e")
	suite.Heads = heads
	suite.Host = "cloud1"
	suite.Load = &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 40, Cores: 16}}
	suite.LoadPoll, suite.LoadBound = time.Second, 3*time.Second
	suite.LoadWait = func(context.Context, time.Duration) error { return nil }
	dispatch.Rechecks = suite
	log := &apptest.FakeTickLog{}
	dispatch.RecheckSkips = log
	dispatch.Now = func() time.Time { return skipNow }

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if n := len(runs.Ran()); n != 1 {
		t.Errorf("the spec should be run once and not again on a host that never calmed, ran %d times", n)
	}
	want := "not re-checked: cloud1 stayed at load 40.0 of 16"
	lines := log.Lines()
	if len(lines) != 1 || !strings.Contains(lines[0], "mw-gq6.1 "+want) {
		t.Errorf("recheck log = %q, want a skip naming the story and %q", lines, want)
	}
	if len(report.FixedOnMain) != 0 || tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("the bug must not be closed as fixed, got %+v", report.FixedOnMain)
	}
	if ids := startedIDs(report); len(ids) != 1 {
		t.Fatalf("started %v, want the bug dispatched as before", ids)
	}
	if got := report.Started[0].Recheck; !strings.Contains(got, want) || strings.Contains(got, "still fails") {
		t.Errorf("the started line should say it was not re-checked, not that it still fails, got %q", got)
	}
}

// A re-run that waits for the host to calm does not hold the gate lock while it
// waits (mw-gq6.1082).

// aGatedFarOverRecheck is a dispatch with a suite bug of the rig millwright whose
// spec fails once with the host far over its cores and passes after it calms,
// under a gate lock that counts what is out: held lists the locks out at each
// run of the spec and at each wait for the host to calm.
func aGatedFarOverRecheck(t *testing.T, answers []application.Checked, readings ...application.LoadReading) (application.Dispatch, *apptest.FakeTracker, *aGateLock, *[]string, *apptest.FakeSuiteRunner) {
	t.Helper()
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBug(t, tracker, "mw-gq6.1", application.LabelBug, application.LabelSuite)
	lock := &aGateLock{}
	var seen []string
	n := 0
	runs := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		seen = append(seen, fmt.Sprintf("run:%d", lock.taken-lock.freed))
		one := answers[min(n, len(answers)-1)]
		n++
		return one, nil
	}}
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/millwright", "9f3c2ab41d0e")
	suite := application.Suite{
		Trees: &apptest.FakeSuiteTrees{}, Heads: heads, Runner: runs,
		Rigs:         map[string]string{"millwright": "/rigs/millwright"},
		Tests:        map[string]string{"millwright": "npm test"},
		ChangedSpecs: map[string]string{"millwright": "npx playwright test " + application.SpecsPlaceholder},
		Host:         "cloud1",
		Load:         &apptest.FakeHostLoad{Readings: readings},
		LoadPoll:     time.Second,
		LoadBound:    3 * time.Second,
		LoadWait: func(context.Context, time.Duration) error {
			seen = append(seen, fmt.Sprintf("wait:%d", lock.taken-lock.freed))
			return nil
		},
	}
	dispatch.Rechecks = suite
	dispatch.GateLock = lock
	return dispatch, tracker, lock, &seen, runs
}

func TestAReRunThatWaitsForTheHostToCalmHoldsNoGateLockWhileItWaitsAndHoldsOneForEachRun(t *testing.T) {
	dispatch, tracker, lock, seen, runs := aGatedFarOverRecheck(t, []application.Checked{specFailed, specPassed}, farOverHost, farOverHost, calmHost)

	if _, err := dispatch.Run(context.Background()); err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if got, want := strings.Join(*seen, " "), "run:1 wait:0 run:1"; got != want {
		t.Errorf("locks out at each run and each wait of the host to calm:\n got %q\nwant %q", got, want)
	}
	if n := len(runs.Ran()); n != 2 {
		t.Errorf("expected the spec run twice, ran %d times", n)
	}
	if got := tracker.CloseReason("mw-gq6.1"); !strings.Contains(got, "already fixed on main") {
		t.Errorf("the second run's pass should stand and close the bug, got %q", got)
	}
	if lock.taken != lock.freed || lock.taken != 2 {
		t.Errorf("expected the lock taken twice and given back twice, got taken %d freed %d", lock.taken, lock.freed)
	}
}

func TestAReRunThatNeverSeesTheHostCalmIsASkipWithTheGateLockGivenBack(t *testing.T) {
	dispatch, tracker, lock, seen, runs := aGatedFarOverRecheck(t, []application.Checked{specFailed}, farOverHost)

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	for _, s := range *seen {
		if s == "wait:1" {
			t.Errorf("the gate lock was held while waiting for the host to calm: %v", *seen)
		}
	}
	if n := len(runs.Ran()); n != 1 {
		t.Errorf("expected no second run on a host that never calmed, ran %d times", n)
	}
	if len(report.Started) != 1 || !strings.Contains(report.Started[0].Recheck, "not re-checked: cloud1 stayed at load 40.0 of 16") {
		t.Errorf("expected the busy-host skip on the started story, got %+v", report.Started)
	}
	if tracker.CloseReason("mw-gq6.1") != "" {
		t.Errorf("a bug that was not re-checked must not be closed")
	}
	if lock.taken != lock.freed {
		t.Errorf("the gate lock must be given back, got taken %d freed %d", lock.taken, lock.freed)
	}
}

func TestAReRunThatCannotTakeTheGateLockAgainAfterTheCalmIsABusyGateAndGivesNothingBack(t *testing.T) {
	dispatch, _, lock, _, runs := aGatedFarOverRecheck(t, []application.Checked{specFailed, specPassed}, farOverHost, farOverHost, calmHost)
	dispatch.GateLock = &aGateLockOnce{aGateLock: lock}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if n := len(runs.Ran()); n != 1 {
		t.Errorf("expected no second run without the lock, ran %d times", n)
	}
	if len(report.Started) != 1 || !strings.Contains(report.Started[0].Recheck, "not re-checked: the gate is busy") {
		t.Errorf("expected the busy-gate skip, got %+v", report.Started)
	}
	if lock.taken != lock.freed {
		t.Errorf("the gate lock must be given back, got taken %d freed %d", lock.taken, lock.freed)
	}
}

// aGateLockOnce is a gate lock that is free the first time and held by another
// gate every time after.
type aGateLockOnce struct {
	*aGateLock
	took bool
}

func (g *aGateLockOnce) Take(ctx context.Context, holder string, held func(string)) (application.GateTurn, error) {
	if g.took {
		if held != nil {
			held("mw-x.9")
		}
		return application.GateTurn{}, context.DeadlineExceeded
	}
	g.took = true
	return g.aGateLock.Take(ctx, holder, held)
}

// aSuiteBugAt is a suite bug whose description names the main sha it failed at,
// as mw suite --file writes it.
func aSuiteBugAt(t *testing.T, tracker *apptest.FakeTracker, id, sha string) {
	t.Helper()
	aSuiteBug(t, tracker, id, application.LabelBug, application.LabelSuite)
	description := greekSpec + " on lampas main at " + sha + ": failed twice (in the whole run and again alone).\n\nMain's sha: " + sha + "\n"
	if err := tracker.SetDescription(id, description); err != nil {
		t.Fatalf("describing %s: %v", id, err)
	}
}

func TestADispatchDoesNotCallASuiteBugFixedByAStoryWhenMainHasNotMovedFromTheShaItNames(t *testing.T) {
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	const sha = "bf12d63a1c0e9d47b2a5f6083c1d9e7a4b5c6d70"
	aSuiteBugAt(t, tracker, "mw-gq6.1", sha)
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: sha, Passed: true, Tests: 9, Tail: "  9 passed\n"}}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if got := tracker.CloseReason("mw-gq6.1"); got != "" {
		t.Errorf("the bug was closed as %q: a pass at the sha it failed at is a flake, not a fix", got)
	}
	if d, _ := tracker.ShowStory(context.Background(), "mw-gq6.1"); d.Status != apptest.StatusDeferred {
		t.Errorf("the bug's status is %q, want it held (%q)", d.Status, apptest.StatusDeferred)
	}
	said := strings.Join(tracker.Comments("mw-gq6.1"), "\n")
	if !strings.HasPrefix(said, application.HeldCommentPrefix) || !strings.Contains(said, "flaky") || !strings.Contains(said, "bf12d63a1") {
		t.Errorf("the comment should open HELD:, say flaky and name the sha, got %q", said)
	}
	if strings.Contains(said, "landed after the bug was filed") || strings.Contains(report.String(), "already fixed") {
		t.Errorf("no story fixed it, yet: comment %q, report %q", said, report.String())
	}
	if len(report.FixedOnMain) != 0 || len(report.Started) != 0 || len(worktrees.added) != 0 || len(runner.Started()) != 0 {
		t.Errorf("nothing should be closed or started: %+v", report)
	}
}

func TestADispatchStillClosesASuiteBugWhenMainHasMovedFromTheShaItNames(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBugAt(t, tracker, "mw-gq6.1", "bf12d63a1c0e9d47b2a5f6083c1d9e7a4b5c6d70")
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: true, Tests: 3, Tail: "  3 passed\n"}}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if got := tracker.CloseReason("mw-gq6.1"); !strings.HasPrefix(got, "already fixed on main at 9f3c2ab41") {
		t.Errorf("close reason %q, want already fixed on main", got)
	}
	if len(report.FixedOnMain) != 1 {
		t.Errorf("the report should name the story closed, got %+v", report.FixedOnMain)
	}
}

// TestSpecRecheckRunsGoTestFile: a Go test file is re-run on main with go test
// of its package and the Test functions it holds, whatever the rig's [tests]
// line is (mw-gq6.1869).
func TestSpecRecheckRunsGoTestFile(t *testing.T) {
	rigs := t.TempDir()
	rigDir := filepath.Join(rigs, "millwright")
	tree := application.WorktreeDir(rigDir, application.RecheckTreePrefix+"millwright")
	if err := os.MkdirAll(filepath.Join(tree, "application"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"foo_test.go":   "package application\n\nfunc TestFoo(t *testing.T) {}\n\nfunc helper() {}\n\nfunc TestBar_Baz(t *testing.T) {}\n",
		"bare_test.go":  "package application\n\nfunc helper() {}\n",
		"other_test.go": "package application\n\nfunc TestOnly(t *testing.T) {}\n",
	} {
		if err := os.WriteFile(filepath.Join(tree, "application", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct{ spec, want string }{
		"one test":         {"application/other_test.go", "go test ./application -run '^(TestOnly)$' -count=1"},
		"several tests":    {"application/foo_test.go", "go test ./application -run '^(TestFoo|TestBar_Baz)$' -count=1"},
		"no test named":    {"application/bare_test.go", "go test ./application -count=1"},
		"file not in tree": {"application/gone_test.go", "go test ./application -count=1"},
		"top-level file":   {"x_test.go", "go test . -count=1"},
	} {
		t.Run(name, func(t *testing.T) {
			runs := &apptest.FakeSuiteRunner{}
			suite, _ := recheckSuite(runs)
			suite.Rigs = map[string]string{"millwright": rigDir}
			suite.Tests = map[string]string{"millwright": "make test && scripts/check-codemap.sh"}
			suite.ChangedSpecs = nil
			heads := apptest.NewFakeRigHeads()
			heads.SetHead(rigDir, "9f3c2ab41d0e")
			suite.Heads = heads
			if _, err := suite.Recheck(context.Background(), "millwright", c.spec); err != nil {
				t.Fatalf("a Go test file is re-run whatever the [tests] line is: %v", err)
			}
			if ran := runs.Ran(); len(ran) != 1 || ran[0].Command != c.want {
				t.Errorf("ran %+v, want %q", ran, c.want)
			}
		})
	}
}

// TestASuiteRecheckReadsTheSkippedCountOfAUnitRunnerAndOfPlaywright: a run that
// skipped tests says how many, so that a pass of the rest is not read as proof
// (mw-gq6.2093).
func TestASuiteRecheckReadsTheSkippedCountOfAUnitRunnerAndOfPlaywright(t *testing.T) {
	for name, c := range map[string]struct {
		spec, output      string
		tests, skipped    int
		skippedOfTheTotal int
	}{
		"vitest":     {"src/lxx.test.ts", " Test Files  1 passed (1)\n      Tests  3 passed | 46 skipped (49)\n", 3, 46, 49},
		"vitest all": {"src/lxx.test.ts", " Test Files  1 passed (1)\n      Tests  49 passed (49)\n", 49, 0, 49},
		"playwright": {greekSpec, "Running 4 tests using 1 worker\n  1 skipped\n  3 passed (4.1s)\n", 3, 1, 4},
		"ansi":       {"src/lxx.test.ts", "      Tests  \x1b[32m3 passed\x1b[39m | \x1b[33m46 skipped\x1b[39m (49)\n", 3, 46, 49},
	} {
		t.Run(name, func(t *testing.T) {
			runs := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
				return application.Checked{Passed: true, Output: c.output}, nil
			}}
			suite, _ := recheckSuite(runs)
			got, err := suite.Recheck(context.Background(), "lampas", c.spec)
			if err != nil {
				t.Fatalf("re-running: %v", err)
			}
			if !got.Passed || got.Tests != c.tests || got.Skipped != c.skipped || got.Total() != c.skippedOfTheTotal {
				t.Errorf("got %+v (total %d), want %d passed and %d skipped of %d", got, got.Total(), c.tests, c.skipped, c.skippedOfTheTotal)
			}
		})
	}
}

// TestADispatchTakesNoRecheckThatSkippedTestsAsProofAndStartsTheBug: a re-run on
// main that passes but skipped tests may have skipped the bug's own, so the bug
// is neither closed as fixed nor held as flaky; it is dispatched as usual and
// its line says why (mw-gq6.2093).
func TestADispatchTakesNoRecheckThatSkippedTestsAsProofAndStartsTheBug(t *testing.T) {
	const tail = "      Tests  3 passed | 46 skipped (49)\n"
	for name, named := range map[string]string{
		"main moved from the sha the bug names": "bf12d63a1c0e9d47b2a5f6083c1d9e7a4b5c6d70",
		"main still at the sha the bug names":   "9f3c2ab41d0e",
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			aSuiteBugAt(t, tracker, "mw-gq6.1", named)
			dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{
				Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: true, Tests: 3, Skipped: 46, Tail: tail,
			}}

			report, err := dispatch.Run(context.Background())
			if err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
				t.Fatalf("started %v, want the bug dispatched as usual", ids)
			}
			if got := tracker.CloseReason("mw-gq6.1"); got != "" || len(report.FixedOnMain) != 0 {
				t.Errorf("the bug was closed as %q: a pass that skipped tests is not proof", got)
			}
			if d, _ := tracker.ShowStory(context.Background(), "mw-gq6.1"); d.Status == apptest.StatusDeferred {
				t.Errorf("the bug was held: a pass that skipped tests is not proof of a flake either")
			}
			if said := report.Started[0].Recheck; !strings.Contains(said, "re-run on main passes but skipped 46 of 49 tests: not proof") {
				t.Errorf("the line should say the pass is not proof, got %q", said)
			}
		})
	}
}

func TestADispatchStillClosesABugWhoseRecheckPassedWithNoTestSkipped(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	aSuiteBugAt(t, tracker, "mw-gq6.1", "bf12d63a1c0e9d47b2a5f6083c1d9e7a4b5c6d70")
	dispatch.Rechecks = &stubRechecks{answer: application.SpecRecheck{
		Spec: greekSpec, Sha: "9f3c2ab41d0e", Passed: true, Tests: 49, Tail: "      Tests  49 passed (49)\n",
	}}

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if got := tracker.CloseReason("mw-gq6.1"); !strings.HasPrefix(got, "already fixed on main at 9f3c2ab41") {
		t.Errorf("close reason %q, want already fixed on main", got)
	}
	if len(report.FixedOnMain) != 1 || len(report.Started) != 0 {
		t.Errorf("the bug should be closed and none started, got %+v", report)
	}
}
