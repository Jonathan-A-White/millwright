package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

const nightlyFile = "tests/e2e/septuagint-own-paradigm.spec.ts"

// nightlyOneFile is the nightly run of lampas on 2026-12-03 (mw-gq6.1824): the
// whole run fails one file, and it is run alone and answers alone. open says
// whether a bead under the suite epic that is open already names the file.
func nightlyOneFile(t *testing.T, alone application.Checked, open bool) (application.Suite, *apptest.FakeTracker, *apptest.FakeMailbox) {
	t.Helper()
	whole := "Running 580 tests using 4 workers\n" +
		"  1) [shots] › " + nightlyFile + ":4:1 › paradigm ──────\n\n    Error: timed out\n\n" +
		"  1 failed\n  579 passed (21.0m)\n"
	suite, _, tracker, mailbox := lampasSuite(t, map[string]application.Checked{
		"npm test":                           {Passed: true, Output: "ok\n"},
		"npx playwright test ":               {Output: whole},
		"npx playwright test " + nightlyFile: alone,
	})
	if open {
		if _, err := tracker.CreateStory(context.Background(), application.NewStory{
			EpicID: "mw-suite", Title: "[bug] lampas main: " + nightlyFile + " is flaky on main (failed, then passed alone)",
			Labels: []string{application.LabelBug, application.LabelSuite},
		}); err != nil {
			t.Fatal(err)
		}
	}
	return suite, tracker, mailbox
}

// A suite whose only failing file is flaky and is named on an open bead is no
// failure of the unit: mw suite exits 0, and its Suite mail still says it.
func TestASuiteWhoseOnlyFailureIsAFlakeOnAnOpenBeadExitsZeroAndStillMails(t *testing.T) {
	suite, tracker, mailbox := nightlyOneFile(t, application.Checked{Passed: true, Output: "ok\n"}, true)
	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if len(report.Result.Failing) != 1 || !report.Result.Failing[0].Flaky {
		t.Fatalf("expected one flaky file, got %+v", report.Result.Failing)
	}
	if report.Fails() {
		t.Errorf("expected exit 0 for a flake an open bead names, got a failing report: %+v", report.Filed)
	}
	mail, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || mail[0].Subject != "Suite: lampas main 11541bc0d: 1 failing" || !strings.Contains(mail[0].Body, nightlyFile) {
		t.Errorf("expected the Suite mail unchanged, got %+v", mail)
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected no new bug, got %v", tracker.Stories())
	}
}

// A file that failed twice fails the unit, though an open bead names it.
func TestASuiteWithARealFailureExitsOne(t *testing.T) {
	suite, _, _ := nightlyOneFile(t, application.Checked{Output: "  1) [shots] › " + nightlyFile + ":4:1 › paradigm ──────\n\n    Error: timed out\n  1 failed\n"}, true)
	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if len(report.Result.Failing) != 1 || report.Result.Failing[0].Flaky || !report.Fails() {
		t.Errorf("expected a file that failed twice to exit 1, got %+v, fails %v", report.Result.Failing, report.Fails())
	}
}

// A flake no open bead names fails the unit, and is filed as a new bug as before.
func TestASuiteWithAFlakeNoOpenBeadNamesExitsOne(t *testing.T) {
	suite, tracker, _ := nightlyOneFile(t, application.Checked{Passed: true, Output: "ok\n"}, false)
	report, err := suite.Run(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("running the suite: %v", err)
	}
	if len(report.Result.Failing) != 1 || !report.Result.Failing[0].Flaky || !report.Fails() {
		t.Errorf("expected a flake no bead names to exit 1, got %+v, fails %v", report.Result.Failing, report.Fails())
	}
	if len(tracker.Stories()) != 1 {
		t.Errorf("expected the flake filed as a new bug, got %v", tracker.Stories())
	}
}

// A flake an open bead names beside a failure that is not one still exits 1, as
// does a run that failed with no file named, and a run with no --file, which
// cannot know what a bead names.
func TestASuiteExitsOneWhenAnythingBesideTheNamedFlakeFailsOrNothingWasFiled(t *testing.T) {
	flake := application.SuiteFile{File: nightlyFile, Flaky: true, Alone: "passed"}
	named := []application.SuiteFiled{{ID: "mw-x.1", File: nightlyFile}}
	for name, report := range map[string]application.SuiteReport{
		"a flake and a real failure": {Failed: true, Filed: append(named, application.SuiteFiled{ID: "mw-x.2", File: "b.spec.ts", New: true}),
			Result: application.SuiteResult{Failing: []application.SuiteFile{flake, {File: "b.spec.ts", Alone: "failed"}}}},
		"a flake and a failure with no file": {Failed: true, Filed: named,
			Result: application.SuiteResult{Failing: []application.SuiteFile{flake}, Unnamed: []string{"`go test` failed"}}},
		"a flake and a skip for load": {Failed: true, Filed: named,
			Result: application.SuiteResult{Failing: []application.SuiteFile{flake}, SkippedForLoad: []application.SuiteSkipped{{Command: "npm test"}}}},
		"a flake with no filing": {Failed: true,
			Result: application.SuiteResult{Failing: []application.SuiteFile{flake}}},
		"a flake whose bead was not found": {Failed: true, Filed: []application.SuiteFiled{{File: nightlyFile, Mended: "passed at abc"}},
			Result: application.SuiteResult{Failing: []application.SuiteFile{flake}}},
		"a void recheck": {Failed: true, Filed: named,
			Result: application.SuiteResult{Failing: []application.SuiteFile{{File: nightlyFile, Void: true}}}},
	} {
		if !report.Fails() {
			t.Errorf("%s: expected exit 1", name)
		}
	}
	passed := application.SuiteReport{Result: application.SuiteResult{Passed: true}}
	if passed.Fails() {
		t.Errorf("a pass exits 0")
	}
}
