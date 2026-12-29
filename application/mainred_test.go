package application_test

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestTestNamesOfNamesTheTopLevelTestsThatFailed(t *testing.T) {
	cases := map[string]struct {
		output string
		want   []string
	}{
		"go test, a subtest and its parent once": {
			"--- FAIL: TestScorerScoresTheFixtureClips (21.93s)\n    --- FAIL: TestScorerScoresTheFixtureClips/clip_1 (1.00s)\n--- FAIL: TestOther (0.00s)\nFAIL\tgithub.com/x/contrib\t64.042s\n",
			[]string{"TestScorerScoresTheFixtureClips", "TestOther"},
		},
		"none": {"ok  \tgithub.com/x/y\t1.2s\n", nil},
		// mw-gq6.934: a name the rig's line can run alone on the target.
		"playwright list reporter, project and column left out": {
			"  \u2718  1 [shots] \u203a tests/e2e/keyboard-composer.spec.ts:106:7 \u203a composer keeps focus (31.0s)\n",
			[]string{"tests/e2e/keyboard-composer.spec.ts:106"},
		},
		"playwright retries and the summary name a test once": {
			"  \u2718  1 [shots] \u203a tests/e2e/a.spec.ts:12:5 \u203a one (1.0s)\n  \u2718  2 [shots] \u203a tests/e2e/a.spec.ts:12:5 \u203a one (retry #1) (1.0s)\n  \u2718  3 [shots] \u203a tests/e2e/b.spec.ts:7:3 \u203a two (2.0s)\n",
			[]string{"tests/e2e/a.spec.ts:12", "tests/e2e/b.spec.ts:7"},
		},
		"vitest, two tests of one file run as the file": {
			"FAIL  src/a.test.ts > does a thing\nFAIL  src/a.test.ts > another > nested\nFAIL  src/b.test.tsx > b\n",
			[]string{"src/a.test.ts", "src/b.test.tsx"},
		},
		// mw-gq6.1569: vitest's `×` line names the test by its title, which a
		// re-run took as an argument; `--list` in a title was read as an option.
		"vitest, the × line and the FAIL line of one test name the file only": {
			"  × lists Genesis 27 with 'Peradventure', as lxx:align-choose --list --book gen --chapter 27 prints it 12ms\n" +
				"FAIL  tests/unit/x.test.ts > lxx > lists Genesis 27 with 'Peradventure', as lxx:align-choose --list --book gen --chapter 27 prints it\n",
			[]string{"tests/unit/x.test.ts"},
		},
		"a × or ✘ line alone is not a name a command can take": {
			"  × lists --list 12ms\n  ✘ a title --x\n--- FAIL: TestKept (0.00s)\n",
			[]string{"TestKept"},
		},
		"a name that starts with a dash is not one a command can take": {
			"FAIL  --list\nFAIL  src/a.test.ts > one\n",
			[]string{"src/a.test.ts"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := application.TestNamesOf(c.output); !reflect.DeepEqual(got, c.want) {
				t.Errorf("TestNamesOf = %q, want %q", got, c.want)
			}
		})
	}
}

// The gates of mw-gq6.858 and mw-gq6.859 failed the mail-notify tests of
// contrib/ though neither story touched it (mw-gq6.861): a close-out does not
// put such a failure down to the story.
func TestPackagesOutsideTheStoryAreThoseThatHoldNoChangedFile(t *testing.T) {
	failed := "--- FAIL: TestALineThatNeverGoes (62.07s)\nFAIL\n" +
		"FAIL\tgithub.com/x/millwright/contrib\t93.086s\n" +
		"FAIL\tgithub.com/x/millwright/infrastructure/beads\t1.0s\n"
	cases := map[string]struct {
		changed []string
		want    []string
	}{
		"the story changes other packages": {
			[]string{"application/next.go", "docs/a.md", "mw-gq6.858.md"},
			[]string{"github.com/x/millwright/contrib", "github.com/x/millwright/infrastructure/beads"},
		},
		"a failing package holds a changed file": {[]string{"application/next.go", "contrib/mail-notify"}, nil},
		"a package of the same name deeper down is not it": {
			[]string{"infrastructure/beads/sub/x.go"},
			[]string{"github.com/x/millwright/contrib", "github.com/x/millwright/infrastructure/beads"},
		},
		"a Go file at the root is read by every package": {[]string{"main.go"}, nil},
		"go.mod is read by every package":                {[]string{"go.mod"}, nil},
		"the story changed nothing":                      {nil, []string{"github.com/x/millwright/contrib", "github.com/x/millwright/infrastructure/beads"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := application.PackagesOutsideTheStory(failed, c.changed); !reflect.DeepEqual(got, c.want) {
				t.Errorf("PackagesOutsideTheStory = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNoPackageIsOutsideTheStoryWhenTheOutputNamesNone(t *testing.T) {
	if got := application.PackagesOutsideTheStory("--- FAIL: TestX (0.01s)\n", []string{"application/next.go"}); got != nil {
		t.Errorf("PackagesOutsideTheStory = %q, want none: with no package named the failure may be the story's", got)
	}
}

// mw-gq6.1412: the wait for room before the run on main alone judges the host by
// the Next's own Room, so dispatch.min_drive_free_gb = 0 (NoDriveGuard) turns the
// Windows-drive guard off there as it does for a story's start.
func TestMainRedWaitHonoursTheDriveGuardOff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		room    application.RoomLimits
		wantRun bool
	}{
		{"the guard on, the drive under 10 GB", application.RoomLimits{}, false},
		{"the guard off, the drive under 10 GB", application.RoomLimits{NoDriveGuard: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			named := &namedTestsThat{run: failingOnMain("--- FAIL: TestA (0.01s)\nFAIL\n")}
			load := &apptest.FakeHostLoad{Reading: aDriveWith(10 << 30)}
			tracker := apptest.NewFakeTracker()
			tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
			tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
			vault := newFakeVault()
			vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
			landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
			mailbox := apptest.NewFakeMailbox()
			report, err := application.Next{
				Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
				Checks: twoFailingTests{}, Slot: aSlot{}, Mailbox: mailbox,
				NamedChecks: named, Load: load, Room: tc.room,
				LoadWait: func(context.Context, time.Duration) error { return nil },
				Seat:     "builder", Host: "laptop",
				Rigs: map[string]string{"millwright": "/rigs/millwright"},
				Out:  io.Discard, Err: io.Discard,
			}.Run(context.Background(), "mw-x.1")
			if report.Reason != application.ReasonTestsFail && report.Reason != application.ReasonMainRed {
				t.Fatalf("expected a stop for the failing tests, got %q (%v)", report.Reason, err)
			}
			inbox, _ := mailbox.Inbox(context.Background(), application.MayorMailbox)
			var mail string
			for _, m := range inbox {
				mail += m.Body + "\n"
			}
			if ran := len(named.asked) > 0; ran != tc.wantRun {
				t.Errorf("run on main alone made = %v, want %v (asked %q)", ran, tc.wantRun, named.asked)
			}
			if said := strings.Contains(mail, "D: has 10.0 GB free"); said == tc.wantRun {
				t.Errorf("mail says the drive has no room = %v, want %v:\n%s", said, !tc.wantRun, mail)
			}
		})
	}
}

// A bug that carries main's red runs on the factory's default route, not on
// the finder's (mw-gq6.1550, folded into mw-gq6.1640).
func TestAMainRedBugGetsItsOwnModelAndEffortNotTheFinders(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelFable, Effort: domain.EffortXHigh, Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", theSourceStory())
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	named := &namedTestsThat{run: failingOnMain("--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n")}
	before := tracker.Stories()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingTests{}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: named, MainAloneBound: 0,
		LoadWait: func(context.Context, time.Duration) error { return nil },
		Seat:     "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if report.Reason != application.ReasonMainRed {
		t.Fatalf("expected the story held on main's red, got %q (%v)", report.Reason, err)
	}
	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 || !strings.Contains(filed[0].Story.Title, "main is red") {
		t.Fatalf("expected 1 main-red bug filed, got %d: %+v", len(filed), filed)
	}
	if got := filed[0].Merged(); got.Model != domain.ModelSonnet || got.Effort != domain.EffortHigh {
		t.Errorf("expected the main-red bug on sonnet at high, got %s at %s", got.Model, got.Effort)
	}
}

// aLandingAtACommit answers HEAD of the landing worktree with a commit, as git does.
type aLandingAtACommit struct {
	*aMainLanding
	sha string
}

func (l aLandingAtACommit) RefHead(ctx context.Context, dir, ref string) (string, error) {
	if ref == "HEAD" {
		return l.sha, nil
	}
	return l.aMainLanding.RefHead(ctx, dir, ref)
}

// mw-gq6.1750: the bug mw next files for main's red named its tests and no
// "Main's sha:", so a dispatch that saw its check pass at the very commit it
// failed at closed it as fixed instead of holding it as a flake.
func TestAMainRedBugNamesTheCommitItFailedAt(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", theSourceStory())
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	const sha = "0123456789abcdef0123456789abcdef01234567"
	landing := aLandingAtACommit{aMainLanding: &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}, sha: sha}
	named := &namedTestsThat{run: failingOnMain("--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n")}
	before := tracker.Stories()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingTests{}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: named, MainAloneBound: 0,
		LoadWait: func(context.Context, time.Duration) error { return nil },
		Seat:     "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if report.Reason != application.ReasonMainRed {
		t.Fatalf("expected the story held on main's red, got %q (%v)", report.Reason, err)
	}
	filed := theTestersFiled(t, tracker, before)
	if len(filed) != 1 {
		t.Fatalf("expected 1 main-red bug filed, got %d: %+v", len(filed), filed)
	}
	if want := "Main's sha: " + sha; !strings.Contains(filed[0].Description, want) {
		t.Errorf("expected the bug to name the commit it failed at (%q), got:\n%s", want, filed[0].Description)
	}
}

// mw-gq6.1878: a run on main alone that passed because a test skipped itself
// (lampas's real-data tests skip where data/raw is not linked) did not pass it.
func TestSkippedTestsAreThoseTheRunOnMainReportsSkipped(t *testing.T) {
	cases := map[string]struct {
		output string
		tests  []string
		want   []string
	}{
		"go test names the test it skipped": {
			"=== RUN   TestA\n--- SKIP: TestA (0.00s)\n    a_test.go:9: no data/raw\n--- PASS: TestB (0.00s)\nPASS\n",
			[]string{"TestA", "TestB"}, []string{"TestA"},
		},
		"go test, a skipped subtest skips its parent's name too": {
			"    --- SKIP: TestA/clip_1 (0.00s)\n--- PASS: TestA (0.00s)\n",
			[]string{"TestA"}, []string{"TestA"},
		},
		"nothing skipped": {
			"--- PASS: TestA (0.00s)\nPASS\nok  \tgithub.com/x/y\t0.1s\n",
			[]string{"TestA"}, nil,
		},
		"vitest file line that counts a skipped test": {
			" ✓ tests/unit/lxx-rechoose.test.ts (16 tests | 1 skipped) 55ms\n ✓ tests/unit/b.test.ts (2 tests) 5ms\n\n Test Files  2 passed (2)\n      Tests  17 passed | 1 skipped (18)\n",
			[]string{"tests/unit/lxx-rechoose.test.ts", "tests/unit/b.test.ts"}, []string{"tests/unit/lxx-rechoose.test.ts"},
		},
		"vitest file skipped whole": {
			" ↓ tests/unit/a.test.ts (3 tests | 3 skipped)\n",
			[]string{"tests/unit/a.test.ts"}, []string{"tests/unit/a.test.ts"},
		},
		"vitest summary alone, no line names the file": {
			" Test Files  1 passed (1)\n      Tests  15 passed | 1 skipped (16)\n",
			[]string{"tests/unit/a.test.ts"}, []string{"tests/unit/a.test.ts"},
		},
		"vitest summary with no skip": {
			" Test Files  1 passed (1)\n      Tests  16 passed (16)\n",
			[]string{"tests/unit/a.test.ts"}, nil,
		},
		"vitest json status": {
			`{"numPendingTests":1,"testResults":[{"name":"/w/tests/unit/a.test.ts","assertionResults":[{"status":"skipped"}]}]}`,
			[]string{"tests/unit/a.test.ts"}, []string{"tests/unit/a.test.ts"},
		},
		"vitest json with none pending": {
			`{"numPendingTests":0,"testResults":[{"name":"/w/tests/unit/a.test.ts","assertionResults":[{"status":"passed"}]}]}`,
			[]string{"tests/unit/a.test.ts"}, nil,
		},
		"playwright skipped line names the test by file and line": {
			"  -  1 [shots] › tests/e2e/a.spec.ts:12:5 › one\n  ✓  2 [shots] › tests/e2e/b.spec.ts:7:3 › two (1.0s)\n  1 skipped\n  1 passed (2.0s)\n",
			[]string{"tests/e2e/a.spec.ts:12", "tests/e2e/b.spec.ts:7"}, []string{"tests/e2e/a.spec.ts:12"},
		},
		"a test whose title says skipped is not skipped": {
			" ✓ prints one “Morpheus skipped:” line 570ms\n",
			[]string{"tests/unit/a.test.ts"}, nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := application.SkippedTests(c.output, c.tests); !reflect.DeepEqual(got, c.want) {
				t.Errorf("SkippedTests = %q, want %q", got, c.want)
			}
		})
	}
}

// mw-gq6.1878: main alone "passes" a test that skipped itself where its data is
// not linked; that is no answer, and the refusal does not call the failure the
// story's.
func TestAStopDoesNotBlameTheStoryWhenMainAloneSkippedTheFailingTest(t *testing.T) {
	named := &namedTestsThat{run: func(context.Context, []string) (application.NamedRun, error) {
		return application.NamedRun{Checked: application.Checked{Command: "go test -run", Passed: true,
			Output: "--- SKIP: TestA (0.00s)\n    a_test.go:9: no data/raw\n--- PASS: TestB (0.00s)\nPASS\n"}, Ran: true}, nil
	}}
	got := aTestsFailStop(t, named, nil, 0, nil)
	if got.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected tests-fail, got %q (%v)", got.report.Reason, got.err)
	}
	all := strings.Join(got.report.Notes, "\n") + "\n" + got.mail
	if !strings.Contains(all, "main alone skipped TestA: cannot tell whose the failure is") {
		t.Errorf("expected the note to say main alone skipped TestA and cannot tell, got:\n%s", all)
	}
	if strings.Contains(all, "the failure is the story's") {
		t.Errorf("expected no word that the failure is the story's, got:\n%s", all)
	}
	for _, want := range []string{"TestA: not run: skipped itself on main", "TestB: branch only"} {
		if !strings.Contains(got.mail, want) {
			t.Errorf("expected the refused mail to say %q, got:\n%s", want, got.mail)
		}
	}
	if !strings.Contains(got.report.MainNotChecked, "TestA") {
		t.Errorf("expected main to be reported not checked for TestA, got %q", got.report.MainNotChecked)
	}
}

// mw-gq6.1878: the home's pass of the tests by name, where they skipped
// themselves, does not make main's failure on this host a host gap.
func TestAHomeThatSkippedTheTestsDoesNotMakeTheFailureAHostGap(t *testing.T) {
	home := apptest.NewFakeNamedElsewhere()
	home.Runs("desktop", application.NamedRun{Checked: application.Checked{Command: "go test -run", Passed: true,
		Output: "--- SKIP: TestA (0.00s)\n--- SKIP: TestB (0.00s)\nPASS\n"}, Ran: true})
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	named := &namedTestsThat{run: failingOnMain("--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n")}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingTests{}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: named, LoadWait: func(context.Context, time.Duration) error { return nil },
		NamedElsewhere: home,
		Home:           &apptest.FakeHomeFile{Text: "desktop 2026-09-29T00:10:00Z mw@desktop"},
		Seat:           "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatal(err)
	}
	if report.Reason == application.ReasonHostGap || (report.MainRed != nil && report.MainRed.Gap != nil) {
		t.Errorf("expected no host gap from a home that skipped the tests, got reason %q, notes %q", report.Reason, report.Notes)
	}
	if !strings.Contains(strings.Join(report.Notes, "\n"), "skipped TestA, TestB itself") {
		t.Errorf("expected a note that the home skipped the tests, got %q", report.Notes)
	}
}

// mw-gq6.2279: vitest names a suite that failed whole, by an import or a hook,
// as `FAIL  file [ file ]`: the file is the name the line can run alone.
func TestNamesOfReadsAVitestSuiteFailureAsItsFile(t *testing.T) {
	for name, output := range map[string]string{
		"the suite line alone":                     " FAIL  src/a.test.ts [ src/a.test.ts ]\n",
		"the suite line and a title line":          " FAIL  src/a.test.ts [ src/a.test.ts ]\n FAIL  src/a.test.ts > title\n",
		"a bracket within the file's own name":     " FAIL  src/a.test.ts [ packages/[id]/src/a.test.ts ]\n",
		"coloured, as a terminal's reporter draws": "\x1b[31m FAIL \x1b[39m src/a.test.ts\x1b[2m [ src/a.test.ts ]\x1b[22m\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := application.TestNamesOf(output), []string{"src/a.test.ts"}; !reflect.DeepEqual(got, want) {
				t.Errorf("TestNamesOf = %q, want %q", got, want)
			}
		})
	}
}

// mw-gq6.2279: a workspace puts a project's label before the file.
func TestNamesOfReadsAVitestProjectLineAsItsFile(t *testing.T) {
	for name, output := range map[string]string{
		"a title":                  " FAIL  |web| src/a.test.ts > title\n",
		"a suite":                  " FAIL  |web| src/a.test.ts [ src/a.test.ts ]\n",
		"a label with a space":     " FAIL  |web (chromium)| src/a.test.ts > title\n",
		"one file in two projects": " FAIL  |web| src/a.test.ts > title\n FAIL  |node| src/a.test.ts > title\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := application.TestNamesOf(output), []string{"src/a.test.ts"}; !reflect.DeepEqual(got, want) {
				t.Errorf("TestNamesOf = %q, want %q", got, want)
			}
		})
	}
}

// aHoldOnMainRed is a story held on main's red with the carrier beads the case
// asks for, and what the hold wrote and mailed.
type aHoldOnMainRed struct {
	tracker *apptest.FakeTracker
	vault   *fakeVault
	mailbox *apptest.FakeMailbox
	report  application.NextReport
}

const heldStory = "mw-x.1"

// holdsOnMainRed holds mw-x.1 on red. carriers are the titles of bugs filed
// before the hold, naming TestA, with the status of each; a red that names no
// bead of its own has one found or filed by the hold.
func holdsOnMainRed(t *testing.T, red application.MainRed, byFiles bool, carriers map[string]string) aHoldOnMainRed {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: heldStory, Title: "A story"})
	var ids []string
	for title, status := range carriers {
		id := fmt.Sprintf("mw-x.%d", len(ids)+2)
		tracker.AddStory("mw-x", domain.Story{ID: id, Title: title})
		if err := tracker.SetDescription(id, "TestA fails"); err != nil {
			t.Fatal(err)
		}
		if err := tracker.SetStatus(id, status); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if byFiles {
		slices.Sort(ids)
		red.Carriers, red.Bug = ids, strings.Join(ids, application.MainRedCarrierSep)
	}
	got := aHoldOnMainRed{tracker: tracker, vault: newFakeVault(), mailbox: apptest.NewFakeMailbox()}
	n := application.Next{
		Tracker: tracker, Vault: got.vault, Mailbox: got.mailbox,
		Seat: "builder", Host: "vps", Out: io.Discard, Err: io.Discard,
	}
	var held bool
	got.report, held = n.HoldOnMainRed(context.Background(), heldStory, "main", &red)
	if !held {
		t.Fatalf("expected %s held on main's red, got %+v", heldStory, got.report)
	}
	return got
}

// subjects are the mail's three subjects of a hold on main's red.
func mainRedSubjects() map[string]struct {
	red     application.MainRed
	byFiles bool
	carrier string
} {
	red := application.MainRed{Tests: []string{"TestA"}, Command: "go test -run TestA"}
	gap := red
	gap.Gap = &application.HostGap{Host: "vps", Home: "laptop", Line: "no ffmpeg"}
	unchecked := red
	unchecked.Unchecked = "cut at its bound"
	return map[string]struct {
		red     application.MainRed
		byFiles bool
		carrier string
	}{
		"main is red":      {red: red, carrier: "[bug] TestA fails"},
		"host gap":         {red: gap, carrier: application.HostGapCarrierPrefix + "vps: no ffmpeg"},
		"main not checked": {red: unchecked, byFiles: true, carrier: "[bug] TestA is slow"},
	}
}

func inboxOf(t *testing.T, mailbox *apptest.FakeMailbox) []string {
	t.Helper()
	inbox, err := mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, m := range inbox {
		subjects = append(subjects, m.Subject)
	}
	return subjects
}

// mw-gq6.2371: a hold whose carriers are all filed and released asks nothing of
// the Mayor, so it mails nothing; everything else it writes is as before.
func TestAHoldOnAReleasedCarrierMailsNothing(t *testing.T) {
	for name, tc := range mainRedSubjects() {
		for _, status := range []string{application.StatusOpen, application.StatusInProgress} {
			t.Run(name+", carrier "+status, func(t *testing.T) {
				got := holdsOnMainRed(t, tc.red, tc.byFiles, map[string]string{tc.carrier: status})
				if mail := inboxOf(t, got.mailbox); len(mail) != 0 {
					t.Errorf("expected no mail, got %q", mail)
				}
				if said := got.tracker.Comments(heldStory); len(said) != 1 || !strings.Contains(said[0], "mw-x.2") {
					t.Errorf("expected the hold's comment naming the carrier, got %q", said)
				}
				for dimension, want := range map[string]string{application.MainRedState: "mw-x.2", application.RunState: application.RunCloseOutAgain} {
					if state, err := got.tracker.StoryState(context.Background(), heldStory, dimension); err != nil || state != want {
						t.Errorf("expected %s=%s, got %q (%v)", dimension, want, state, err)
					}
				}
				if len(got.vault.ledger) != 1 || !strings.Contains(got.vault.ledger[0], "not landed (") {
					t.Errorf("expected the ledger line of a hold, got %q", got.vault.ledger)
				}
			})
		}
	}
}

// The same hold is still mailed when the Mayor must release a carrier: one mw
// filed now is held, as is one that has been deferred.
func TestAHoldWhoseCarrierTheMayorMustReleaseIsStillMailed(t *testing.T) {
	for name, tc := range mainRedSubjects() {
		cases := map[string]map[string]string{"a carrier is deferred": {tc.carrier: application.StatusOpen, tc.carrier + " too": application.StatusHeld}}
		if !tc.byFiles {
			cases = map[string]map[string]string{"mw filed the carrier now": nil}
		}
		for what, carriers := range cases {
			t.Run(name+", "+what, func(t *testing.T) {
				got := holdsOnMainRed(t, tc.red, tc.byFiles, carriers)
				if mail := inboxOf(t, got.mailbox); len(mail) != 1 {
					t.Errorf("expected one mail, got %q", mail)
				}
			})
		}
	}
}
