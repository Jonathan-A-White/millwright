package application_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

func TestFailingFilesNamesEachFileOnceWithItsFirstTestAndError(t *testing.T) {
	vitest := "\x1b[31m FAIL \x1b[39m  src/dates.test.ts > parses dates > in UTC\n" +
		"AssertionError: expected 1 to be 2\n" +
		" ❯ src/dates.test.ts:12:5\n\n" +
		" FAIL  src/dates.test.ts > formats dates\n" +
		"Error: later\n" +
		" FAIL  src/config.test.ts\n" +
		"Error: suite failed to run\n"
	got := application.FailingFiles(vitest)
	want := []application.FailedFile{
		{File: "src/dates.test.ts", Test: "parses dates > in UTC", Error: "AssertionError: expected 1 to be 2\n❯ src/dates.test.ts:12:5"},
		{File: "src/config.test.ts", Error: "Error: suite failed to run"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("vitest: got %+v\nwant %+v", got, want)
	}

	playwright := "Running 3 tests using 1 worker\n" +
		"  ✓  1 [shots] › tests/e2e/a.spec.ts:3:1 › fine (1.0s)\n" +
		"  ✘  2 [shots] › tests/e2e/immersive-reader.spec.ts:44:5 › shows the group (2.1s)\n\n\n" +
		"  1) [shots] › tests/e2e/immersive-reader.spec.ts:44:5 › shows the group ──────\n\n" +
		"    Error: expect(locator).toBeVisible()\n\n" +
		"    Locator: getByText('x')\n"
	got = application.FailingFiles(playwright)
	want = []application.FailedFile{{
		File:  "tests/e2e/immersive-reader.spec.ts",
		Test:  "shows the group",
		Error: "Error: expect(locator).toBeVisible()\nLocator: getByText('x')",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("playwright: got %+v\nwant %+v", got, want)
	}

	// The line and dot reporters print no progress lines, only the numbered headers.
	got = application.FailingFiles("  1) [shots] › tests/e2e/b.spec.ts:9:1 › the title ──────\n\n    Error: nope\n")
	want = []application.FailedFile{{File: "tests/e2e/b.spec.ts", Test: "the title", Error: "Error: nope"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("playwright headers: got %+v\nwant %+v", got, want)
	}

	if got := application.FailingFiles("--- FAIL: TestX (0.00s)\nFAIL\n"); len(got) != 0 {
		t.Errorf("a go test failure names no file, got %+v", got)
	}
}

// lampasSuite is a suite of the rig lampas on fakes whose runner answers each
// command line from answers, and which files under the epic mw-suite.
func lampasSuite(t *testing.T, answers map[string]application.Checked) (application.Suite, *apptest.FakeSuiteRecords, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	heads := apptest.NewFakeRigHeads()
	heads.SetHead("/rigs/lampas", "11541bc0d")
	tracker, mailbox, rules := apptest.NewFakeTracker(), apptest.NewFakeMailbox(), apptest.NewFakeEpicRules()
	tracker.AddEpic("mw-suite", domain.Path{Rig: "lampas", Branch: "main"})
	rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEpic: "mw-suite"})
	records := &apptest.FakeSuiteRecords{}
	runner := &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
		if answer, ok := answers[command]; ok {
			return answer, nil
		}
		t.Errorf("the suite ran %q, which the test did not expect", command)
		return application.Checked{Passed: true}, nil
	}}
	suite := application.Suite{
		Trees: &apptest.FakeSuiteTrees{}, Heads: heads, Runner: runner, Records: records,
		Now:          func() time.Time { return time.Date(2026, 10, 19, 8, 0, 1, 0, time.UTC) },
		Host:         "laptop",
		Rigs:         map[string]string{"lampas": "/rigs/lampas"},
		Tests:        map[string]string{"lampas": "npm test"},
		ChangedSpecs: map[string]string{"lampas": "npx playwright test {specs}"},
		Filer:        &application.SuiteFiler{Tracker: tracker, Rules: rules, Mailbox: mailbox, Host: "laptop"},
	}
	return suite, records, tracker, mailbox
}

// TestARecheckThatRunsNoTestIsVoidAndNotFiledAsABug: the Lampas nightly suite of
// 2026-10-19 filed four bugs whose re-runs alone never ran a test: each died on
// the preview server's port being used (mw-gq6.625). A re-run that fails
// without running the file's test, by a port in use or a build that fails, is
// recheck void: said so in the summary and the mail, and filed as no bug; a
// file that fails again alone is still filed.
func TestARecheckThatRunsNoTestIsVoidAndNotFiledAsABug(t *testing.T) {
	whole := "Running 580 tests using 4 workers\n" +
		"  1) [shots] › tests/e2e/ipa-course.spec.ts:9:1 › the Optional entry fits the phone ──────\n\n    Error: expect(locator).toBeVisible()\n\n" +
		"  2) [shots] › tests/e2e/teach.spec.ts:4:1 › Words lists a word ──────\n\n    Error: timed out\n\n" +
		"  3) [shots] › tests/e2e/unlock-room.spec.ts:7:1 › Licence page fits ──────\n\n    Error: nope\n\n" +
		"  3 failed\n  577 passed (21.0m)\n"
	suite, records, tracker, mailbox := lampasSuite(t, map[string]application.Checked{
		"npm test":             {Passed: true, Output: "ok\n"},
		"npx playwright test ": {Output: whole},
		"npx playwright test tests/e2e/ipa-course.spec.ts": {Output: "> vite build\n✓ built in 5.78s\n" +
			"Error: http://localhost:5142 is already used, make sure that nothing is running on the port/url or set reuseExistingServer:true in config.webServer.\n"},
		"npx playwright test tests/e2e/teach.spec.ts": {Output: "> tsc -b && vite build\nsrc/teach.ts(3,1): error TS2304: Cannot find name 'x'.\n"},
		"npx playwright test tests/e2e/unlock-room.spec.ts": {Output: "Running 1 test using 1 worker\n" +
			"  1) [shots] › tests/e2e/unlock-room.spec.ts:7:1 › Licence page fits ──────\n\n    Error: nope\n\n  1 failed\n"},
	})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	void := map[string]bool{}
	for _, file := range report.Result.Failing {
		void[file.File] = file.Void
		if file.Void != strings.HasPrefix(file.Alone, "recheck void") {
			t.Errorf("%s: void is %v but alone says %q", file.File, file.Void, file.Alone)
		}
	}
	if want := map[string]bool{"tests/e2e/ipa-course.spec.ts": true, "tests/e2e/teach.spec.ts": true, "tests/e2e/unlock-room.spec.ts": false}; !reflect.DeepEqual(void, want) {
		t.Errorf("void by file: got %v, want %v", void, want)
	}

	if stories := tracker.Stories(); len(stories) != 1 {
		t.Errorf("expected one bug filed, for the file that failed again alone, got %v", stories)
	}
	for _, id := range tracker.Stories() {
		story, _ := tracker.ShowStory(context.Background(), id)
		if !strings.Contains(story.Story.Title, "unlock-room.spec.ts") {
			t.Errorf("expected the one bug to be for unlock-room.spec.ts, got %q", story.Story.Title)
		}
	}

	raw, _ := records.File("runs/suite/lampas/2026-10-19.json")
	var kept struct {
		Failing []map[string]any `json:"failing_files"`
	}
	if err := json.Unmarshal([]byte(raw), &kept); err != nil {
		t.Fatalf("reading the summary: %v\n%s", err, raw)
	}
	for _, file := range kept.Failing {
		if want := file["file"] != "tests/e2e/unlock-room.spec.ts"; (file["void"] == true) != want {
			t.Errorf("the summary of %v should say void %v:\n%s", file["file"], want, raw)
		}
	}

	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, "recheck void  tests/e2e/ipa-course.spec.ts") || !strings.Contains(mail[0].Body, "is already used") {
		t.Errorf("expected the mail to name the void rechecks and why, got %+v", mail)
	}
	if printed := report.String(); !strings.Contains(printed, "tests/e2e/teach.spec.ts  recheck void") {
		t.Errorf("expected the printed summary to say recheck void, got:\n%s", printed)
	}
}

// TestACappedSuiteLogKeepsItsTail: a phase's output over the cap keeps its first
// part and its last, where Playwright prints its summary and failure blocks.
func TestACappedSuiteLogKeepsItsTail(t *testing.T) {
	long := "Running 580 tests using 4 workers\n" + strings.Repeat("  ✓  1 [shots] › tests/e2e/a.spec.ts:3:1 › fine (1.0s)\n", application.GateLogCap/40) +
		"  1) [shots] › tests/e2e/b.spec.ts:9:1 › the title ──────\n\n    Error: nope\n\n  1 failed\n  579 passed (21.0m)\n"
	suite, records, _, _ := lampasSuite(t, map[string]application.Checked{
		"npm test":             {Passed: true, Output: "ok\n"},
		"npx playwright test ": {Output: long},
		"npx playwright test tests/e2e/b.spec.ts": {Output: "  1) [shots] › tests/e2e/b.spec.ts:9:1 › the title ──────\n\n    Error: nope\n\n  1 failed\n"},
	})
	suite.Filer = nil
	if _, err := suite.Run(context.Background(), "lampas"); err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	log, _ := records.File("runs/suite/lampas/2026-10-19.log")
	if len(log) > 2*application.GateLogCap {
		t.Errorf("expected the log to be capped, it is %d bytes", len(log))
	}
	for _, want := range []string{"Running 580 tests using 4 workers", "bytes left out by mw", "Error: nope", "579 passed (21.0m)"} {
		if !strings.Contains(log, want) {
			t.Errorf("expected the capped log to keep %q", want)
		}
	}
}

// lampasChain is Lampas's [tests] line: the file a failed run names lands on the
// end of it when it is appended, as an argument to the build.
const lampasChain = "npm ci --no-audit --no-fund && TZ=UTC npm test && npm run typecheck && npm run lint && npm run build"

// TestAFailingUnitFileIsRunAloneByTheUnitRunnerAndNotByTheWholeChain: the Lampas
// suite of 2026-11-03 re-ran three files by appending each to the whole [tests]
// chain, so npm test ran all 828 files again, an hour each, and the 'alone' was
// another whole run under load (mw-gq6.924). The re-run is the chain's unit
// runner step with the file, and no other step of the chain.
func TestAFailingUnitFileIsRunAloneByTheUnitRunnerAndNotByTheWholeChain(t *testing.T) {
	whole := " FAIL  tests/unit/variant-render.test.ts > renders\nAssertionError: expected 1 to be 2\n Test Files  1 failed | 827 passed (828)\n"
	alone := " FAIL  tests/unit/variant-render.test.ts > renders\nAssertionError: expected 1 to be 2\n Test Files  1 failed (1)\n"
	suite, _, _, _ := lampasSuite(t, map[string]application.Checked{
		lampasChain: {Output: whole},
		"TZ=UTC npm test -- tests/unit/variant-render.test.ts": {Output: alone},
		"npx playwright test ":                                 {Passed: true, Output: "ok\n"},
	})
	suite.Tests = map[string]string{"lampas": lampasChain}
	suite.Filer = nil

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	var ran []string
	for _, one := range suite.Runner.(*apptest.FakeSuiteRunner).Ran() {
		ran = append(ran, one.Command)
	}
	want := []string{lampasChain, "TZ=UTC npm test -- tests/unit/variant-render.test.ts", "npx playwright test "}
	if !reflect.DeepEqual(ran, want) {
		t.Fatalf("the commands run: got\n%q\nwant\n%q", ran, want)
	}
	if len(report.Result.Failing) != 1 || report.Result.Failing[0].Alone != "failed" || report.Result.Failing[0].Void {
		t.Errorf("expected the file to have failed twice, got %+v", report.Result.Failing)
	}
}

// TestARerunThatRanMoreThanTheFileIsVoidAndNotCalledAlone: a runner that is given
// a file and runs the rig's other files too has not run the file alone, and its
// failure says nothing of the file by itself.
func TestARerunThatRanMoreThanTheFileIsVoidAndNotCalledAlone(t *testing.T) {
	whole := " FAIL  tests/unit/a.test.ts > renders\nError: x\n Test Files  1 failed | 827 passed (828)\n"
	suite, _, _, _ := lampasSuite(t, map[string]application.Checked{
		lampasChain: {Output: whole},
		"TZ=UTC npm test -- tests/unit/a.test.ts": {Output: whole},
		"npx playwright test ":                    {Passed: true, Output: "ok\n"},
	})
	suite.Tests = map[string]string{"lampas": lampasChain}

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	file := report.Result.Failing[0]
	if !file.Void || !strings.Contains(file.Alone, "828") || strings.Contains(file.Alone, "failed twice") {
		t.Errorf("expected a void recheck that says it ran 828 files, got %+v", file)
	}
}

// TestARigWithNoUnitRunnerStepHasItsFailingFileMarkedVoidAndRunsNoChainAgain: a
// [tests] line with no step that takes a file to run alone (a make target) is
// not run again with the file added; the file is recheck void with the reason,
// and filed as no bug that 'failed twice' (mw-gq6.924).
func TestARigWithNoUnitRunnerStepHasItsFailingFileMarkedVoidAndRunsNoChainAgain(t *testing.T) {
	const makeLine = "make test && scripts/check-codemap.sh"
	whole := "--- FAIL: TestX (0.00s)\nFAIL\tgithub.com/x/y/application\n FAIL  src/x.test.ts > TestX\nError: boom\n"
	suite, _, tracker, mailbox := lampasSuite(t, map[string]application.Checked{
		makeLine: {Output: whole},
	})
	suite.Tests = map[string]string{"lampas": makeLine}
	suite.ChangedSpecs = nil
	suite.Runner.(*apptest.FakeSuiteRunner).Respond = func(_, command string) (application.Checked, error) {
		if command != makeLine {
			t.Errorf("the suite ran %q: the chain's other steps and the file must not be run again", command)
		}
		return application.Checked{Output: whole}, nil
	}

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	for _, file := range report.Result.Failing {
		if !file.Void || !strings.Contains(file.Alone, "no unit runner step") || file.Flaky {
			t.Errorf("expected %s to be recheck void with its reason, got %+v", file.File, file)
		}
	}
	if len(report.Result.Failing) == 0 {
		t.Fatalf("the test's output names no failing file: %q", whole)
	}
	if stories := tracker.Stories(); len(stories) != 0 {
		t.Errorf("expected no bug filed for a void recheck, got %v", stories)
	}
	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || strings.Contains(mail[0].Body, "failed twice") {
		t.Errorf("expected one mail that does not say failed twice, got %+v", mail)
	}
}

// A suite on a host that was far over its cores while a command line ran (mw-gq6.1069).

// loadedSuite is lampasSuite whose host reads readings in turn (the last again
// and again) and whose waits take no time, with a calm bound of three polls.
func loadedSuite(t *testing.T, answers map[string]application.Checked, readings ...application.LoadReading) (application.Suite, *apptest.FakeHostLoad, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	suite, _, tracker, mailbox := lampasSuite(t, answers)
	suite.ChangedSpecs = nil
	load := &apptest.FakeHostLoad{Readings: readings}
	suite.Load = load
	suite.LoadPoll = time.Second
	suite.LoadBound = 3 * time.Second
	suite.LoadWait = func(context.Context, time.Duration) error { return nil }
	return suite, load, tracker, mailbox
}

// suiteAnswers makes a Respond that answers each command from a list of
// answers in turn (the last again), and counts how many times it was run.
func suiteAnswers(suite application.Suite, byCommand map[string][]application.Checked) {
	runs := map[string]int{}
	suite.Runner.(*apptest.FakeSuiteRunner).Respond = func(_, command string) (application.Checked, error) {
		answers := byCommand[command]
		if len(answers) == 0 {
			return application.Checked{Passed: true, Output: "ok\n"}, nil
		}
		i := min(runs[command], len(answers)-1)
		runs[command]++
		return answers[i], nil
	}
}

func ranCount(suite application.Suite, command string) int {
	n := 0
	for _, one := range suite.Runner.(*apptest.FakeSuiteRunner).Ran() {
		if one.Command == command {
			n++
		}
	}
	return n
}

var (
	calmHost     = application.LoadReading{Load: 2, Cores: 16}
	farOverHost  = application.LoadReading{Load: 40, Cores: 16}
	busyHost     = application.LoadReading{Load: 20, Cores: 16}
	failedAFile  = application.Checked{Output: " FAIL  tests/unit/a.test.ts > renders\nError: boom\n Test Files  1 failed | 9 passed (10)\n"}
	failedAlone  = application.Checked{Output: " FAIL  tests/unit/a.test.ts > renders\nError: boom\n Test Files  1 failed (1)\n"}
	passedAlone  = application.Checked{Passed: true, Output: " Test Files  1 passed (1)\n"}
	aloneCommand = "npm test -- tests/unit/a.test.ts"
)

func TestACommandLineThatFailsFarOverTheCoresAndPassesWhenTheHostCalmsFilesNothing(t *testing.T) {
	suite, _, tracker, mailbox := loadedSuite(t, nil, calmHost, farOverHost, calmHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile, {Passed: true, Output: "ok\n"}}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, "npm test"); got != 2 {
		t.Errorf("expected the line to be run again once the host calmed, it ran %d times", got)
	}
	if !report.Result.Passed || len(report.Result.Failing) != 0 || len(tracker.Stories()) != 0 {
		t.Errorf("expected the second run to stand and nothing filed, got %+v and %v", report.Result, tracker.Stories())
	}
	if printed := report.String(); !strings.Contains(printed, "ran again after load 40.0 of 16") {
		t.Errorf("expected the summary to say it ran again after load 40.0 of 16, got:\n%s", printed)
	}
	if mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox); len(mail) != 1 || !strings.Contains(mail[0].Body, "ran again after load 40.0 of 16") {
		t.Errorf("expected the mail to say it ran again after load 40.0 of 16, got %+v", mail)
	}
}

func TestACommandLineThatFailsFarOverTheCoresAndFailsAgainIsFiledAsToday(t *testing.T) {
	suite, _, tracker, _ := loadedSuite(t, nil, calmHost, farOverHost, calmHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, "npm test"); got != 2 {
		t.Errorf("expected the line to be run twice, it ran %d times", got)
	}
	if len(report.Result.Failing) != 1 || report.Result.Failing[0].Alone != "failed" || len(tracker.Stories()) != 1 {
		t.Errorf("expected the file filed as failing twice, got %+v and %v", report.Result.Failing, tracker.Stories())
	}
}

func TestACommandLineThatFailsFarOverTheCoresOnAHostThatNeverCalmsFilesNothingAndIsListedAsSkippedForLoad(t *testing.T) {
	suite, _, tracker, mailbox := loadedSuite(t, nil, calmHost, farOverHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, "npm test"); got != 1 {
		t.Errorf("expected no second run on a host that never calmed, the line ran %d times", got)
	}
	if got := ranCount(suite, aloneCommand); got != 0 {
		t.Errorf("expected no re-run of a file of a line skipped for load, got %d", got)
	}
	if report.Result.Passed || len(tracker.Stories()) != 0 {
		t.Errorf("expected a suite that is not passed and files nothing, got passed %v and %v", report.Result.Passed, tracker.Stories())
	}
	printed := report.String()
	for _, want := range []string{"skipped for load", "tests/unit/a.test.ts", "load 40.0 of 16"} {
		if !strings.Contains(printed, want) {
			t.Errorf("expected the summary to hold %q, got:\n%s", want, printed)
		}
	}
	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, "skipped for load") || strings.Contains(mail[0].Subject, "all pass") {
		t.Errorf("expected the mail to list the file as skipped for load and not say all pass, got %+v", mail)
	}
}

func TestACommandLineThatFailsBusyButNotFarOverTheCoresIsRunOnceAndFiledAsToday(t *testing.T) {
	suite, _, tracker, _ := loadedSuite(t, nil, calmHost, busyHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, "npm test"); got != 1 {
		t.Errorf("expected one run of the line at load 20 of 16, it ran %d times", got)
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected the failure filed as today, got %v", tracker.Stories())
	}
	if printed := report.String(); !strings.Contains(printed, "load 20.0 of 16") || strings.Contains(printed, "ran again") {
		t.Errorf("expected the load in the summary and no second run, got:\n%s", printed)
	}
}

func TestAFileRerunThatFailsFarOverTheCoresAndPassesWhenTheHostCalmsIsTheSecondRun(t *testing.T) {
	suite, _, _, _ := loadedSuite(t, nil, calmHost, calmHost, farOverHost, calmHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone, passedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, aloneCommand); got != 2 {
		t.Errorf("expected the re-run to be run again once the host calmed, it ran %d times", got)
	}
	if len(report.Result.Failing) != 1 || report.Result.Failing[0].Alone != "passed" || !report.Result.Failing[0].Flaky {
		t.Errorf("expected the second re-run to stand: passed alone, got %+v", report.Result.Failing)
	}
	if printed := report.String(); !strings.Contains(printed, "ran again after load 40.0 of 16") {
		t.Errorf("expected the summary to say it ran again after load 40.0 of 16, got:\n%s", printed)
	}
}

func TestAFileRerunThatFailsFarOverTheCoresAndFailsAgainIsFiledAsToday(t *testing.T) {
	suite, _, tracker, _ := loadedSuite(t, nil, calmHost, calmHost, farOverHost, calmHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, aloneCommand); got != 2 {
		t.Errorf("expected the re-run twice, it ran %d times", got)
	}
	if len(report.Result.Failing) != 1 || report.Result.Failing[0].Alone != "failed" || len(tracker.Stories()) != 1 {
		t.Errorf("expected the file filed as failing twice, got %+v and %v", report.Result.Failing, tracker.Stories())
	}
}

func TestAFileRerunThatFailsFarOverTheCoresOnAHostThatNeverCalmsFilesNothingAndIsListedAsSkippedForLoad(t *testing.T) {
	suite, _, tracker, mailbox := loadedSuite(t, nil, calmHost, calmHost, farOverHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, aloneCommand); got != 1 {
		t.Errorf("expected no second re-run on a host that never calmed, it ran %d times", got)
	}
	if len(report.Result.Failing) != 0 || report.Result.Passed || len(tracker.Stories()) != 0 {
		t.Errorf("expected nothing failing, nothing filed and a suite not passed, got %+v and %v", report.Result, tracker.Stories())
	}
	printed := report.String()
	for _, want := range []string{"skipped for load", "tests/unit/a.test.ts", "load 40.0 of 16"} {
		if !strings.Contains(printed, want) {
			t.Errorf("expected the summary to hold %q, got:\n%s", want, printed)
		}
	}
	if mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox); len(mail) != 1 || !strings.Contains(mail[0].Body, "skipped for load") {
		t.Errorf("expected the mail to list the file as skipped for load, got %+v", mail)
	}
}

func TestAFileRerunThatFailsBusyButNotFarOverTheCoresIsRunOnceAndFiledAsToday(t *testing.T) {
	suite, _, tracker, _ := loadedSuite(t, nil, calmHost, calmHost, busyHost)
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {failedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if got := ranCount(suite, aloneCommand); got != 1 {
		t.Errorf("expected one run of the re-run at load 20 of 16, it ran %d times", got)
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected the failure filed as today, got %v", tracker.Stories())
	}
	if printed := report.String(); !strings.Contains(printed, "load 20.0 of 16") || strings.Contains(printed, "ran again") {
		t.Errorf("expected the load in the summary and no second run, got:\n%s", printed)
	}
}

// mw-svhwiaj.32: the run again of a command line made in parts ran every part
// again, the passed ones too.
func TestAFarOverFailureRunsAgainOnlyTheFailedPart(t *testing.T) {
	parts := partsOfTheRig{"lampas": {{Name: "one", Command: "part one"}, {Name: "two", Command: "part two"}, {Name: "three", Command: "part three"}}}
	passedPart := application.Checked{Passed: true, Output: "ok\n"}

	t.Run("a suite runs the failed part and those after it", func(t *testing.T) {
		suite, _, tracker, _ := loadedSuite(t, nil, calmHost, farOverHost, calmHost)
		suite.Parts = parts
		suiteAnswers(suite, map[string][]application.Checked{"part two": {failedAFile, passedPart}})

		report, err := suite.Run(context.Background(), "lampas")
		if err != nil {
			t.Fatalf("running the suite: %v", err)
		}
		var ran []string
		for _, one := range suite.Runner.(*apptest.FakeSuiteRunner).Ran() {
			ran = append(ran, one.Command)
		}
		if want := []string{"part one", "part two", "part two", "part three"}; !reflect.DeepEqual(ran, want) {
			t.Errorf("expected the passed part not run again, ran %v, want %v", ran, want)
		}
		if !report.Result.Passed || len(tracker.Stories()) != 0 {
			t.Errorf("expected the second run to stand and nothing filed, got %+v and %v", report.Result, tracker.Stories())
		}
		if want := "run again: part 2 of 3 (two), part 3 of 3 (three)"; !strings.Contains(report.String(), want) {
			t.Errorf("expected the note to say %q, got:\n%s", want, report.String())
		}
	})

	t.Run("a shadow run runs the failed part alone", func(t *testing.T) {
		h := newShadowedHome(t)
		batch := aShortLanding(556)
		h.landed(batch)
		var ran []string
		h.runner = &apptest.FakeSuiteRunner{Respond: func(_, command string) (application.Checked, error) {
			h.now = h.now.Add(time.Minute)
			ran = append(ran, command)
			if command == "part two" && len(ran) == 2 {
				return failedAFile, nil
			}
			return passedPart, nil
		}}
		shadow := h.shadow()
		shadow.Suite.Parts = parts
		shadow.Suite.Load = &apptest.FakeHostLoad{Readings: []application.LoadReading{calmHost, farOverHost, calmHost}}
		shadow.Suite.LoadWait = func(context.Context, time.Duration) error { return nil }

		record, err := shadow.Run(context.Background(), "lampas", batch)
		mustDo(t, err)
		if want := []string{"part one", "part two", "part three", "part two"}; !reflect.DeepEqual(ran, want) {
			t.Errorf("expected only the failed part run again, ran %v, want %v", ran, want)
		}
		if len(record.NotTold)+len(record.Misses)+len(record.FalseAlarms) != 0 || record.WholeMinutes != 3 {
			t.Errorf("expected all passed, over the 3 minutes of the three parts that stand, got %+v", record)
		}
	})
}

// A spec rechecked alone that fails while the host is far over its cores (mw-gq6.1070).

// loadedRecheck is recheckSuite whose host reads readings in turn (the last
// again and again), whose waits take no time, and whose runner answers each run
// from answers in turn (the last again).
func loadedRecheck(answers []application.Checked, readings ...application.LoadReading) (application.Suite, *apptest.FakeSuiteRunner, *apptest.FakeHostLoad) {
	n := 0
	runs := &apptest.FakeSuiteRunner{Respond: func(_, _ string) (application.Checked, error) {
		one := answers[min(n, len(answers)-1)]
		n++
		return one, nil
	}}
	suite, _ := recheckSuite(runs)
	suite.Host = "cloud1"
	load := &apptest.FakeHostLoad{Readings: readings}
	suite.Load = load
	suite.LoadPoll = time.Second
	suite.LoadBound = 3 * time.Second
	suite.LoadWait = func(context.Context, time.Duration) error { return nil }
	return suite, runs, load
}

var (
	specFailed = application.Checked{Output: "  1) [shots] › " + greekSpec + ":4:1 › plays\n  1 failed\n"}
	specPassed = application.Checked{Passed: true, Output: "Running 3 tests using 1 worker\n  3 passed (4.1s)\n"}
)

func TestARecheckThatFailsFarOverTheCoresAndPassesWhenTheHostCalmsPasses(t *testing.T) {
	suite, runs, _ := loadedRecheck([]application.Checked{specFailed, specPassed}, farOverHost, calmHost)

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil {
		t.Fatalf("re-running: %v", err)
	}
	if !got.Passed || got.Tests != 3 {
		t.Errorf("expected the second run to stand: passed, 3 tests, got %+v", got)
	}
	if n := len(runs.Ran()); n != 2 {
		t.Errorf("expected the spec run twice, ran %d times", n)
	}
}

func TestARecheckThatFailsFarOverTheCoresAndFailsAgainAfterTheHostCalmsFails(t *testing.T) {
	suite, runs, _ := loadedRecheck([]application.Checked{specFailed}, farOverHost, calmHost)

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil || got.Passed {
		t.Errorf("expected the second failure to stand as an answer, got %+v, %v", got, err)
	}
	if n := len(runs.Ran()); n != 2 {
		t.Errorf("expected the spec run twice, ran %d times", n)
	}
}

func TestARecheckThatFailsFarOverTheCoresOnAHostThatNeverCalmsIsABusyHostNotAnAnswer(t *testing.T) {
	suite, runs, _ := loadedRecheck([]application.Checked{specFailed}, farOverHost)

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err == nil {
		t.Fatalf("expected an error for a host that never calmed, got %+v", got)
	}
	if want := "not re-checked: cloud1 stayed at load 40.0 of 16"; !strings.Contains(err.Error(), want) {
		t.Errorf("expected %q in the error, got %q", want, err.Error())
	}
	if n := len(runs.Ran()); n != 1 {
		t.Errorf("expected no second run on a host that never calmed, ran %d times", n)
	}
}

func TestARecheckThatFailsBusyButNotFarOverTheCoresIsRunOnce(t *testing.T) {
	suite, runs, _ := loadedRecheck([]application.Checked{specFailed, specPassed}, busyHost)

	got, err := suite.Recheck(context.Background(), "lampas", greekSpec)
	if err != nil || got.Passed {
		t.Errorf("expected the failure to stand at once, got %+v, %v", got, err)
	}
	if n := len(runs.Ran()); n != 1 {
		t.Errorf("expected one run at 20 of 16, ran %d times", n)
	}
}

func TestARecheckThatPassesReadsNoLoad(t *testing.T) {
	suite, _, load := loadedRecheck([]application.Checked{specPassed}, farOverHost)
	if got, err := suite.Recheck(context.Background(), "lampas", greekSpec); err != nil || !got.Passed {
		t.Fatalf("got %+v, %v", got, err)
	}
	if load.Reads != 0 {
		t.Errorf("a pass needs no look at the load, it was read %d times", load.Reads)
	}
}

// TestSuiteRunReRunsAFailingGoTestFileAlone: a rig whose [tests] is go test got
// no failing file from FailingFiles, which read no go test output, so a failed
// run was filed as Unnamed and no file was re-run (mw-gq6.1872). The file go
// names in the failure's own line (`x_test.go:12:`) and the package of the
// `FAIL <import path>` line that follows are one file of the module, and it is
// re-run alone with go test of its package, filed as failing, not as unnamed.
func TestSuiteRunReRunsAFailingGoTestFileAlone(t *testing.T) {
	rigDir := t.TempDir()
	dir := application.WorktreeDir(rigDir, application.SuiteTreePrefix+"millwright")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/mill\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	whole := "--- FAIL: TestX (0.00s)\n    x_test.go:12: boom\nFAIL\nFAIL\texample.com/mill/application\t0.012s\nok  \texample.com/mill/domain\t0.003s\nFAIL\n"
	alone := "--- FAIL: TestX (0.00s)\n    x_test.go:12: boom\nFAIL\nFAIL\texample.com/mill/application\t0.010s\nFAIL\n"
	const again = "go test ./application -count=1"
	suite, _, tracker, _ := lampasSuite(t, map[string]application.Checked{
		"go test ./...": {Output: whole},
		again:           {Output: alone},
	})
	heads := apptest.NewFakeRigHeads()
	heads.SetHead(rigDir, "11541bc0d")
	suite.Heads = heads
	suite.Rigs = map[string]string{"millwright": rigDir}
	suite.Tests = map[string]string{"millwright": "go test ./..."}
	suite.ChangedSpecs = nil
	rules := apptest.NewFakeEpicRules()
	rules.Require("millwright", domain.EpicRequirements{NightlySuite: true, SuiteEpic: "mw-suite"})
	tracker.AddEpic("mw-suite", domain.Path{Rig: "millwright", Branch: "main"})
	suite.Filer = &application.SuiteFiler{Tracker: tracker, Rules: rules, Mailbox: apptest.NewFakeMailbox(), Host: "laptop"}

	report, err := suite.Run(context.Background(), "millwright")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if len(report.Result.Unnamed) != 0 {
		t.Errorf("the go test failure was filed as unnamed: %v", report.Result.Unnamed)
	}
	if len(report.Result.Failing) != 1 {
		t.Fatalf("expected one failing file, got %+v", report.Result.Failing)
	}
	got := report.Result.Failing[0]
	if got.File != "application/x_test.go" || got.Alone != "failed" || got.Void || got.Flaky {
		t.Errorf("expected application/x_test.go failed alone and not void, got %+v", got)
	}
}

// TestFailingFilesInReadsGoTestFailuresAsPathsOfTheModule: two packages fail and
// one failure names no file; each file comes out once, as a path of the module.
func TestFailingFilesInReadsGoTestFailuresAsPathsOfTheModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/mill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := "--- FAIL: TestA (0.00s)\n    a_test.go:3: no\n    --- FAIL: TestA/sub (0.00s)\n    a_test.go:4: no again\nFAIL\nFAIL\texample.com/mill/domain\t0.1s\n" +
		"--- FAIL: TestB (0.00s)\n    b_test.go:9: bad\nFAIL\nFAIL\texample.com/mill\t0.1s\n" +
		"--- FAIL: TestC (0.00s)\nFAIL\nFAIL\texample.com/mill/infra\t0.1s\n"
	var got []string
	for _, file := range application.FailingFilesIn(dir, output) {
		got = append(got, file.File+" "+file.Test)
	}
	if want := []string{"domain/a_test.go TestA", "b_test.go TestB"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := application.FailingFilesIn(t.TempDir(), output); len(got) != 0 {
		t.Errorf("with no go.mod the go test failures name no file, got %+v", got)
	}
}

// mw-q5j0ooe: the suite's tests line is run in a tree cut bare, so the rig's
// named_tests_link line is run before it and before each test file run alone.
func TestTheSuiteRunsTheRigsLinkLineBeforeItsTestsLine(t *testing.T) {
	suite, _, _, _ := lampasSuite(t, map[string]application.Checked{
		"npm run lxx:link":     {Passed: true},
		"npm test":             {Passed: true, Output: "ok\n"},
		"npx playwright test ": {Passed: true, Output: "ok\n"},
	})
	runner := suite.Runner.(*apptest.FakeSuiteRunner)
	runner.Links = map[string]string{"lampas": "npm run lxx:link"}

	if _, err := suite.Run(context.Background(), "lampas"); err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	var got []string
	for _, ran := range runner.Ran() {
		got = append(got, ran.Command)
	}
	want := []string{"npm run lxx:link", "npm test", "npm run lxx:link", "npx playwright test "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the suite ran %q, want %q", got, want)
	}
}

// TestSuiteRunAloneThatSkippedTests: a file that failed in the whole run and
// whose run alone passed having skipped tests (3 passed | 46 skipped) may have
// skipped the failing ones, so the pass is no proof the file is flaky: it is
// not marked Flaky and stays a failing file to be filed (mw-gq6.2099).
func TestSuiteRunAloneThatSkippedTests(t *testing.T) {
	suite, _, tracker, _ := loadedSuite(t, nil, calmHost, calmHost, calmHost)
	skippedAlone := application.Checked{Passed: true, Output: " Test Files  1 passed (1)\n      Tests  3 passed | 46 skipped (49)\n"}
	suiteAnswers(suite, map[string][]application.Checked{"npm test": {failedAFile}, aloneCommand: {skippedAlone}})

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if len(report.Result.Failing) != 1 {
		t.Fatalf("expected one failing file, got %+v", report.Result.Failing)
	}
	got := report.Result.Failing[0]
	if got.Flaky || got.Void || !strings.Contains(got.Alone, "skipped 46 tests") {
		t.Errorf("expected the file failing, not flaky nor void, its Alone saying it skipped 46 tests, got %+v", got)
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected the failure filed as a bug, got %v", tracker.Stories())
	}
}

// aRunnerUnderTestRuns is the fake suite runner behind this host's test-runner
// slots, as rig.Checks is: a line takes a slot before it runs (mw-gq6.2138).
type aRunnerUnderTestRuns struct {
	*apptest.FakeSuiteRunner
	runs *rig.TestRuns
	// reaching, when set, is run between the suite giving the gate lock back and
	// its wait for a slot, where a loaded host may hold it up (mw-svhwiaj.14).
	reaching func()
}

func (r aRunnerUnderTestRuns) TryRunSlot(ctx context.Context, name string) (context.Context, func(), bool, error) {
	return r.runs.TryTake(ctx, "tests of "+name)
}

func (r aRunnerUnderTestRuns) AwaitRunSlot(ctx context.Context, name string, said func(string)) error {
	if r.reaching != nil {
		r.reaching()
	}
	return r.runs.Await(ctx, "tests of "+name, said)
}

func (r aRunnerUnderTestRuns) RunTestsLine(ctx context.Context, name, dir, command string) (application.Checked, error) {
	release, err := r.runs.Take(ctx, "tests of "+name)
	if err != nil {
		return application.Checked{}, err
	}
	defer release()
	return r.FakeSuiteRunner.RunTestsLine(ctx, name, dir, command)
}

// aCloseOutComingAsTheTreeIsCut has a close-out come while the suite cuts its
// worktree, which it does with the gate lock held.
type aCloseOutComingAsTheTreeIsCut struct {
	*apptest.FakeSuiteTrees
	come func()
}

func (c aCloseOutComingAsTheTreeIsCut) AddDetached(ctx context.Context, rigDir, dir, commit string) error {
	c.come()
	return c.FakeSuiteTrees.AddDetached(ctx, rigDir, dir, commit)
}

// aSuiteBesideTheSlots is a suite on a host of one test-runner slot, with a
// close-out that queues for the gate lock while the suite holds it.
type aSuiteBesideTheSlots struct {
	*aSuiteBesideTheHostsGateLock
	runs     *rig.TestRuns
	runsDir  string
	ctx      context.Context
	closeOut chan application.GateTurn
	suite    application.Suite
	heldBy   []string
}

func newSuiteBesideTheSlots(t *testing.T) *aSuiteBesideTheSlots {
	t.Helper()
	w := &aSuiteBesideTheSlots{closeOut: make(chan application.GateTurn, 1)}
	w.aSuiteBesideTheHostsGateLock = newSuiteBesideTheGateLock(t, func(_, command string) (application.Checked, error) {
		w.heldBy = append(w.heldBy, w.gate.Holder())
		return application.Checked{Passed: true}, nil
	})
	w.runsDir = t.TempDir()
	w.runs = rig.NewTestRuns(w.runsDir, 1, rig.WithTestRunsClock(time.Now, func(ctx context.Context, _ time.Duration) error {
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Millisecond): // a real-time wait: the poll of real slot flocks, which signal nothing
		}
		return ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w.ctx = ctx
	w.suite = w.aSuiteBesideTheHostsGateLock.suite()
	w.suite.GateYieldPoll = 5 * time.Millisecond
	w.suite.Runner = aRunnerUnderTestRuns{FakeSuiteRunner: w.runner, runs: w.runs}
	return w
}

func (w *aSuiteBesideTheSlots) aCloseOutComesWhileTheSuiteHoldsTheLock(t *testing.T) {
	w.suite.Trees = aCloseOutComingAsTheTreeIsCut{FakeSuiteTrees: w.trees, come: func() {
		go func() {
			turn, err := w.gate.Take(w.ctx, "mw-gq6.2129", nil)
			if err == nil {
				w.closeOut <- turn
			}
		}()
		w.queued(t)
	}}
}

func (w *aSuiteBesideTheSlots) start() chan error {
	done := make(chan error, 1)
	go func() {
		_, err := w.suite.Run(w.ctx, "lampas")
		done <- err
	}()
	return done
}

func TestASuiteWithNoFreeTestRunnerSlotGivesTheGateLockBackToAQueuedCloseOut(t *testing.T) {
	w := newSuiteBesideTheSlots(t)
	w.aCloseOutComesWhileTheSuiteHoldsTheLock(t)
	anotherRun, err := w.runs.Take(w.ctx, "tests of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer anotherRun()
	// The suite is slow to reach its wait for a slot: it gets there once the slot
	// is given up, or after a stretch in which it is not.
	givenUp := make(chan struct{})
	runner := w.suite.Runner.(aRunnerUnderTestRuns)
	runner.reaching = func() {
		select {
		case <-givenUp:
		case <-quietFor(100 * time.Millisecond):
		}
	}
	w.suite.Runner = runner
	done := w.start()

	var turn application.GateTurn
	select {
	case turn = <-w.closeOut:
	case <-time.After(hangGuard):
		t.Fatalf("expected the suite to give the gate lock back to the close-out while every test-runner slot was taken, it said %q", w.told.String())
	}
	// The lock is given back before the suite looks at the slots' queue, so the slot
	// stays taken until the suite has said it waits for one: freed sooner, there is
	// no wait to say, or no holder left to name (mw-svhwiaj.14).
	hangguard.Call(t, "the suite to say it waits for a test-runner slot", func() bool {
		for !strings.Contains(w.told.String(), "waiting for a test-runner slot") {
			time.Sleep(5 * time.Millisecond) // a real-time wait: the poll of what the suite has said, which signals nothing
		}
		return true
	})
	anotherRun()
	close(givenUp)
	select {
	case err := <-done:
		t.Fatalf("expected the suite to wait behind the close-out that holds the gate lock, it ended with %v and said %q", err, w.told.String())
	case <-quietFor(150 * time.Millisecond):
	}
	if ran := w.runner.Ran(); len(ran) != 0 {
		t.Fatalf("expected the suite to run nothing beside the close-out, it ran %+v", ran)
	}
	turn.Holding.Release(context.Background())
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected the suite to pass, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatalf("expected the suite to run its part after the close-out, it said %q", w.told.String())
	}
	if len(w.heldBy) != 1 || w.heldBy[0] != "suite lampas" {
		t.Errorf("expected the suite to run its part once, holding the gate lock, it ran under %q", w.heldBy)
	}
	said := w.told.String()
	for _, want := range []string{"waiting for a test-runner slot, the gate lock given back", "tests of millwright"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the suite to say %q, it said %q", want, said)
		}
	}
	if n := strings.Count(said, "waiting for a test-runner slot"); n != 1 {
		t.Errorf("expected the suite to say once, within a minute, that it waits for a slot, it said it %d times: %q", n, said)
	}
}

func TestASuiteWithAFreeTestRunnerSlotHoldsTheGateLockFromBeforeItsPartToAfterIt(t *testing.T) {
	var held []string
	w := newSuiteBesideTheSlots(t)
	w.runner.Respond = func(string, string) (application.Checked, error) {
		held = append(held, w.gate.Holder())
		held = append(held, w.gate.Holder())
		return application.Checked{Passed: true}, nil
	}
	select {
	case err := <-w.start():
		if err != nil {
			t.Fatalf("expected the suite to pass, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatalf("expected the suite to run its part, it said %q", w.told.String())
	}
	if len(held) != 2 || held[0] != "suite lampas" || held[1] != "suite lampas" {
		t.Errorf("expected the gate lock held from before the part to after it, it was held by %q", held)
	}
	if said := w.told.String(); strings.Contains(said, "test-runner slot") || strings.Contains(said, "gate lock") {
		t.Errorf("expected the suite to wait for nothing, it said %q", said)
	}
	release, err := w.runs.Take(w.ctx, "tests of millwright")
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestASuiteAndAGateThatHoldsTheLockAndWantsTheOnlyTestRunnerSlotBothEnd(t *testing.T) {
	w := newSuiteBesideTheSlots(t)
	w.aCloseOutComesWhileTheSuiteHoldsTheLock(t)
	anotherRun, err := w.runs.Take(w.ctx, "tests of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer anotherRun()
	done := w.start()

	gate := make(chan error, 1)
	go func() {
		var turn application.GateTurn
		select {
		case turn = <-w.closeOut:
		case <-w.ctx.Done():
			return
		}
		defer turn.Holding.Release(context.Background())
		release, err := w.runs.Take(w.ctx, "tests of mw-gq6.2129")
		if err == nil {
			release()
		}
		gate <- err
	}()
	// The slot comes free only once the suite and the gate both wait for it.
	hangguard.Call(t, "the suite and the gate to queue for the test-runner slot", func() bool {
		for {
			entries, _ := os.ReadDir(filepath.Join(w.runsDir, rig.TestRunsQueueDir))
			tickets := 0
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), ".") { // a ticket still being written is no wait yet
					tickets++
				}
			}
			if tickets == 2 {
				return true
			}
			time.Sleep(5 * time.Millisecond) // a real-time wait: the poll of the slot queue's tickets, which signal nothing
		}
	})
	anotherRun()
	for _, one := range []struct {
		name string
		ch   chan error
	}{{"the gate", gate}, {"the suite", done}} {
		select {
		case err := <-one.ch:
			if err != nil {
				t.Errorf("expected %s to end well, got %v", one.name, err)
			}
		case <-time.After(hangGuard):
			t.Fatalf("expected %s to end: a deadlock, the suite said %q", one.name, w.told.String())
		}
	}
}

// The re-run of a failing file at the end of a suite holds the gate lock too.
func TestASuitesRunOfOneFileAloneGivesTheGateLockBackWhileNoTestRunnerSlotIsFree(t *testing.T) {
	w := newSuiteBesideTheSlots(t)
	w.aCloseOutComesWhileTheSuiteHoldsTheLock(t)
	anotherRun, err := w.runs.Take(w.ctx, "tests of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer anotherRun()
	done := make(chan error, 1)
	go func() {
		_, err := w.suite.Alone(w.ctx, "lampas", "tests/a.test.ts")
		done <- err
	}()
	select {
	case turn := <-w.closeOut:
		anotherRun()
		turn.Holding.Release(context.Background())
	case <-time.After(hangGuard):
		t.Fatalf("expected the suite to give the gate lock back to the close-out, it said %q", w.told.String())
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected the file to be run, got %v", err)
		}
	case <-time.After(hangGuard):
		t.Fatalf("expected the file to be run after the close-out, it said %q", w.told.String())
	}
	if len(w.heldBy) != 1 || w.heldBy[0] != "suite lampas" {
		t.Errorf("expected the file run once, holding the gate lock, it ran under %q", w.heldBy)
	}
}

// heldTrees is the fake trees with the real lock of a tree (mw-svhwiaj.36).
type heldTrees struct {
	*apptest.FakeSuiteTrees
	hostlock.TreeHolds
}

// aRunnerHeldOpen runs every line as passed, the first of them once release is
// closed; began is closed when that line is under way.
type aRunnerHeldOpen struct {
	once           sync.Once
	began, release chan struct{}
}

func newRunnerHeldOpen() *aRunnerHeldOpen {
	return &aRunnerHeldOpen{began: make(chan struct{}), release: make(chan struct{})}
}

func (r *aRunnerHeldOpen) RunLine(context.Context, string, string, string) (application.Checked, error) {
	first := false
	r.once.Do(func() { first = true })
	if first {
		close(r.began)
		<-r.release
	}
	return application.Checked{Passed: true, Output: "ok\n"}, nil
}

// saidWaiting is closed the first time a line saying "waiting for it" is written.
type saidWaiting struct {
	mu   sync.Mutex
	said strings.Builder
	once sync.Once
	seen chan struct{}
}

func (w *saidWaiting) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.said.Write(p)
	if strings.Contains(string(p), "waiting for it") {
		w.once.Do(func() { close(w.seen) })
	}
	return len(p), nil
}

func (w *saidWaiting) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.said.String()
}

// aShadowOfLampas is the shadow run of batch of lampas, its tree in rigDir's
// .mw-worktrees.
func aShadowOfLampas(rigDir string, trees application.SuiteTrees, runner application.SuiteRunner, batch int) application.Suite {
	heads := apptest.NewFakeRigHeads()
	commit := fmt.Sprintf("commit%d", batch)
	heads.SetHead(rigDir, "mainshead")
	heads.AddCommit(rigDir, commit)
	return application.Suite{
		Trees: trees, Heads: heads, Runner: runner, Records: &apptest.FakeSuiteRecords{}, Host: "laptop",
		Rigs: map[string]string{"lampas": rigDir}, Tests: map[string]string{"lampas": "npm test"},
		Shadow:        &application.SuiteShadow{Batch: batch, Commit: commit},
		GateYieldPoll: 5 * time.Millisecond,
	}
}

// mw-svhwiaj.36: the second run of a rig and kind took the first's tree for one a
// killed run had left, removed it and cut its own at another commit.
func TestASecondRunOfARigLeavesTheFirstRunsTreeUntilThatRunHasEnded(t *testing.T) {
	for _, kind := range []struct {
		name, holder  string
		shadow        bool
		first, second string
	}{
		{"shadow runs", "the shadow run of batch 1 of lampas", true, "commit1", "commit2"},
		{"suites", "the suite of lampas", false, "mainshead", "mainshead"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			aSecondRunLeavesTheFirstsTree(t, kind.shadow, kind.holder, kind.first, kind.second)
		})
	}
}

func aSecondRunLeavesTheFirstsTree(t *testing.T, shadow bool, holder, firstCommit, secondCommit string) {
	t.Helper()
	rigDir := filepath.Join(t.TempDir(), "lampas")
	trees := &apptest.FakeSuiteTrees{}
	held := heldTrees{FakeSuiteTrees: trees}
	firstRuns := newRunnerHeldOpen()
	first := aShadowOfLampas(rigDir, held, firstRuns, 1)
	said := &saidWaiting{seen: make(chan struct{})}
	second := aShadowOfLampas(rigDir, held, &apptest.FakeSuiteRunner{}, 2)
	second.Out = said
	if !shadow {
		first.Shadow, second.Shadow = nil, nil
	}

	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := first.Run(context.Background(), "lampas")
		firstDone <- err
	}()
	hangguard.Wait(t, "the first run to begin its tests", firstRuns.began)
	go func() {
		_, err := second.Run(context.Background(), "lampas")
		secondDone <- err
	}()
	select {
	case <-said.seen:
	case err := <-secondDone:
		secondDone <- err
	case <-time.After(hangguard.Bound):
		t.Fatal("the second run neither waited nor ended")
	}
	if removed, added := trees.Removed(), trees.Added(); len(removed) != 0 || len(added) != 1 {
		t.Errorf("expected the first run's tree left alone, got removed %v and cut %+v", removed, added)
	}
	if !strings.Contains(said.String(), holder) {
		t.Errorf("expected the second run to say which run holds the tree, got %q", said.String())
	}

	close(firstRuns.release)
	mustDo(t, hangguard.Wait(t, "the first run to end", firstDone))
	mustDo(t, hangguard.Wait(t, "the second run to end", secondDone))
	if added := trees.Added(); len(added) != 2 || added[0].Commit != firstCommit || added[1].Commit != secondCommit || trees.Live() != 0 {
		t.Errorf("expected each run to cut its own tree at its own commit, got %+v (%d left)", added, trees.Live())
	}
}

// holdTreeFor names, in the environment of the test binary run again, the tree
// it is to hold until it is killed.
const holdTreeFor = "MW_TEST_HOLD_TREE"

func TestAnotherProcessThatHoldsATree(t *testing.T) {
	dir := os.Getenv(holdTreeFor)
	if dir == "" {
		t.Skip("run only as another process, by the tests of a tree's lock")
	}
	_, _, free, err := hostlock.TreeHolds{}.HoldTree(dir, "the shadow run of batch 7 of lampas")
	mustDo(t, err)
	fmt.Println("held", free)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// mw-svhwiaj.36: a run that was killed holds nothing, and the tree it left is
// cleared by the next.
func TestTheTreeOfARunThatWasKilledIsClearedAndCutAgain(t *testing.T) {
	rigDir := filepath.Join(t.TempDir(), "lampas")
	dir := application.WorktreeDir(rigDir, application.ShadowTreePrefix+"lampas")
	cmd := exec.Command(os.Args[0], "-test.run=^TestAnotherProcessThatHoldsATree$", "-test.v")
	cmd.Env = append(os.Environ(), holdTreeFor+"="+dir)
	stdin, err := cmd.StdinPipe()
	mustDo(t, err)
	defer stdin.Close()
	out, err := cmd.StdoutPipe()
	mustDo(t, err)
	mustDo(t, cmd.Start())
	defer cmd.Process.Kill()
	held := make(chan bool, 1)
	go func() {
		for lines := bufio.NewScanner(out); lines.Scan(); {
			if lines.Text() == "held true" {
				held <- true
			}
		}
	}()
	hangguard.Wait(t, "the other process to hold the tree", held)
	if _, holder, free, err := (hostlock.TreeHolds{}).HoldTree(dir, "this test"); err != nil || free || !strings.HasPrefix(holder, "the shadow run of batch 7 of lampas (pid ") {
		t.Fatalf("expected the tree held by the other process, got free %v, holder %q, %v", free, holder, err)
	}
	mustDo(t, cmd.Process.Kill())
	_ = cmd.Wait()

	trees := &apptest.FakeSuiteTrees{Present: []string{dir}}
	suite := aShadowOfLampas(rigDir, heldTrees{FakeSuiteTrees: trees}, &apptest.FakeSuiteRunner{}, 2)
	_, err = suite.Run(context.Background(), "lampas")
	mustDo(t, err)
	if added := trees.Added(); len(added) != 1 || added[0].Dir != dir || added[0].Commit != "commit2" || trees.Live() != 0 {
		t.Errorf("expected the left tree cleared and one cut at commit2, got %+v (%d left)", added, trees.Live())
	}
}

// mw-svhwiaj.36: a re-run has no wait for another's tree, for it may hold the
// gate lock that the other needs to end: it is refused, naming the holder.
func TestAReRunIsRefusedTheTreeAnotherReRunHolds(t *testing.T) {
	rigDir := filepath.Join(t.TempDir(), "lampas")
	trees := &apptest.FakeSuiteTrees{}
	suite := aShadowOfLampas(rigDir, heldTrees{FakeSuiteTrees: trees}, &apptest.FakeSuiteRunner{}, 1)
	suite.Shadow = nil
	release, _, _, err := hostlock.TreeHolds{}.HoldTree(application.WorktreeDir(rigDir, application.RecheckTreePrefix+"lampas"), "a re-run on lampas")
	mustDo(t, err)

	_, err = suite.RecheckFinding(context.Background(), "lampas", "", nil)
	if err == nil || !strings.Contains(err.Error(), "is held by a re-run on lampas (pid ") {
		t.Errorf("expected a refusal naming the holder, got %v", err)
	}
	if len(trees.Added()) != 0 || len(trees.Removed()) != 0 {
		t.Errorf("expected no tree touched, cut %+v, removed %v", trees.Added(), trees.Removed())
	}
	release()
	_, err = suite.RecheckFinding(context.Background(), "lampas", "", nil)
	mustDo(t, err)
}

// A suite on a host whose wall clock kept stepping back (mw-gq6.2296): the
// desktop stepped back 352 times in 5.1 hours, 28 files failed on a time limit
// and passed alone, and each was filed.

const (
	steppingWhole       = " FAIL  src/a.test.ts > renders\nError: Test timed out in 5000ms.\n FAIL  src/b.test.ts > saves\nAssertionError: expected 1 to be 2\n Test Files  2 failed | 8 passed (10)\n"
	steppingAloneFailed = " FAIL  src/b.test.ts > saves\nAssertionError: expected 1 to be 2\n Test Files  1 failed (1)\n"
)

// steppingSuite is lampasSuite whose clock steps back steps times while its first
// command line runs, which takes ran by the suite's clock: src/a.test.ts fails in
// the whole run and passes alone, src/b.test.ts fails both times.
func steppingSuite(t *testing.T, steps int, ran time.Duration) (application.Suite, *apptest.FakeSuiteRecords, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	suite, records, tracker, mailbox := lampasSuite(t, map[string]application.Checked{
		"npm test":                  {Output: steppingWhole},
		"npm test -- src/a.test.ts": passedAlone,
		"npm test -- src/b.test.ts": {Output: steppingAloneFailed},
		"npx playwright test ":      {Passed: true, Output: "ok\n"},
	})
	back := make([]time.Duration, steps)
	for i := range back {
		back[i] = -1300 * time.Millisecond
	}
	clock := newScriptedClock(back...)
	now := time.Date(2026, 10, 19, 8, 0, 1, 0, time.UTC)
	suite.Now = func() time.Time { return now }
	long := false
	suite.Runner = waitedFor{inner: suite.Runner, clock: clock, t: t, during: func() {
		if !long {
			long, now = true, now.Add(ran)
		}
	}}
	suite.Clock = clock
	suite.Host = "desktop"
	return suite, records, tracker, mailbox
}

// filedTitles is the titles of the bugs filed under the suite epic.
func filedTitles(t *testing.T, tracker *apptest.FakeTracker) string {
	t.Helper()
	epic, err := tracker.ShowEpicUnfinished(context.Background(), "mw-suite")
	mustDo(t, err)
	var titles []string
	for _, story := range epic.Stories {
		titles = append(titles, story.Story.Title)
	}
	return strings.Join(titles, "; ")
}

func TestASuiteOnAHostWhoseClockKeepsSteppingBackFilesNoFlakyFile(t *testing.T) {
	suite, _, tracker, mailbox := steppingSuite(t, 352, 5*time.Hour)

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if titles := filedTitles(t, tracker); strings.Contains(titles, "src/a.test.ts") || !strings.Contains(titles, "src/b.test.ts fails on main") {
		t.Errorf("expected only the file that failed twice filed, got %q", titles)
	}
	for _, filed := range report.Filed {
		if filed.File == "src/a.test.ts" {
			t.Errorf("expected nothing filed or commented on for the flaky file, got %+v", filed)
		}
	}
	const line = "desktop's wall clock stepped back 352 times while the suite ran, over 20 an hour: 1 file that failed and passed alone set aside, not filed"
	if printed := report.String(); !strings.Contains(printed, line) {
		t.Errorf("expected the report to hold %q, got:\n%s", line, printed)
	}
	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, line) || strings.Contains(mail[0].Subject, "all pass") {
		t.Errorf("expected one mail holding the line, got %+v", mail)
	}
	aside, failing := report.Result.SetAsideForClock, report.Result.Failing
	if len(aside) != 1 || aside[0].File != "src/a.test.ts" || len(failing) != 1 || failing[0].File != "src/b.test.ts" || report.Result.Passed || !report.Fails() {
		t.Errorf("expected src/a.test.ts set aside, src/b.test.ts failing and no pass, got set aside %+v, failing %+v", aside, failing)
	}
}

func TestASuiteOnAHostWhoseClockSteppedBackSeldomFilesAFlakyFile(t *testing.T) {
	// The Laptop's night: 31 steps in 10 hours.
	suite, _, tracker, _ := steppingSuite(t, 31, 10*time.Hour)

	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if titles := filedTitles(t, tracker); !strings.Contains(titles, "src/a.test.ts is flaky on main") || !strings.Contains(titles, "src/b.test.ts fails on main") {
		t.Errorf("expected both files filed, got %q", titles)
	}
	if len(report.Result.SetAsideForClock) != 0 || len(report.Result.Failing) != 2 || strings.Contains(report.String(), "set aside") {
		t.Errorf("expected nothing set aside, got %+v", report.Result)
	}
}

// mw status must not call a night with files set aside a pass.
func TestSuiteStatusSaysTheFilesSetAsideForAHostsClock(t *testing.T) {
	cases := []struct {
		name  string
		whole string
		want  string
	}{
		{"one set aside, one failing", steppingWhole,
			"lampas 2026-10-19 11541bc0d: 1 failing: mw-suite.1 · 1 file set aside, desktop's clock stepped back 352 times"},
		{"all set aside", " FAIL  src/a.test.ts > renders\nError: Test timed out in 5000ms.\n Test Files  1 failed | 9 passed (10)\n",
			"lampas 2026-10-19 11541bc0d: 1 file set aside, desktop's clock stepped back 352 times"},
	}
	for _, c := range cases {
		suite, records, tracker, _ := steppingSuite(t, 352, 5*time.Hour)
		answering := suite.Runner.(waitedFor).inner.(*apptest.FakeSuiteRunner)
		respond := answering.Respond
		answering.Respond = func(dir, command string) (application.Checked, error) {
			if command == "npm test" {
				return application.Checked{Output: c.whole}, nil
			}
			return respond(dir, command)
		}
		if _, err := suite.Run(context.Background(), "lampas"); err != nil {
			t.Fatalf("%s: running the suite: %v", c.name, err)
		}
		rules := apptest.NewFakeEpicRules()
		rules.Require("lampas", domain.EpicRequirements{NightlySuite: true, SuiteEpic: "mw-suite"})
		status, err := application.Status{
			Tracker: tracker, Notes: tracker, Host: "laptop", Seat: "builder",
			Rigs: suite.Rigs, Rules: rules, Suites: records,
			Now: func() time.Time { return time.Date(2026, 10, 19, 20, 0, 0, 0, time.UTC) },
		}.Run(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(status.Suites) != 1 {
			t.Fatalf("%s: expected lampas's line, got %+v", c.name, status.Suites)
		}
		if got := status.Suites[0].Line(); got != c.want || strings.Contains(got, "all pass") {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
