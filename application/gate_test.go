package application_test

import (
	"bytes"
	"context"
	"errors"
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

// aRelatedLine is a rig's related-tests line as a runner that picks tests by
// import graph runs it: the files the branch changed select nothing that fails,
// so the run fails only when it is given a test file in Also, as a source-scanning
// test the branch never touched would be.
type aRelatedLine struct {
	spans []application.RelatedSpan
	// scans is the test file that fails whenever the line is given it.
	scans string
}

func (a *aRelatedLine) RunRelated(_ context.Context, _, _ string, span application.RelatedSpan) (application.RelatedRun, error) {
	a.spans = append(a.spans, span)
	run := application.RelatedRun{Files: append([]string{"src/changed.ts"}, span.Also...), Ran: true}
	run.Command = "npx vitest related --run src/changed.ts"
	run.Passed = true
	for _, file := range span.Also {
		if file == a.scans {
			run.Passed = false
			run.Output = " FAIL  " + file + " > scans the source > finds nothing\n"
		}
	}
	return run, nil
}

// aPartRecord is what mw check --part keeps of a part: the commit it ran at,
// what it came to, and the tail of what it printed.
func aPartRecord(result, tail string) string { return "tip 0123abc\n" + result + "\n" + tail }

const aVitestFailure = "\n ⎯⎯⎯ Failed Tests 1 ⎯⎯⎯\n\n FAIL  tests/unit/one-scheme.test.ts > every sound comes from the scheme > finds no rule outside it\nAssertionError: expected [ Array(1) ] to deeply equal []\n"

// aCloseOutWithRelated closes out a finished story of a rig that names a related-tests line, the
// vault holding the run files given.
func aCloseOutWithRelated(t *testing.T, related *aRelatedLine, files map[string]string) (application.NextReport, error, *fakeVault) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	for name, text := range files {
		vault.written["mw-x.1/"+name] = text
	}
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, RelatedChecks: related, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	return report, err, vault
}

func TestAStoryWhoseOwnCheckFailedATestItsFilesDoNotSelectIsGatedOnThatTestToo(t *testing.T) {
	related := &aRelatedLine{scans: "tests/unit/one-scheme.test.ts"}
	report, err, _ := aCloseOutWithRelated(t, related, map[string]string{
		"check-1-part-1.log": aPartRecord("passed", "ok\n"),
		"check-1-part-2.log": aPartRecord("failed", aVitestFailure),
	})

	if len(related.spans) == 0 || !reflect.DeepEqual(related.spans[0].Also, []string{"tests/unit/one-scheme.test.ts"}) {
		t.Fatalf("expected the related run given the test file the own check failed, got %+v", related.spans)
	}
	if err == nil || !report.Refused || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected the close-out refused for %s, got err %v and %+v", application.ReasonTestsFail, err, report)
	}
	if !strings.Contains(err.Error(), "tests/unit/one-scheme.test.ts") {
		t.Errorf("expected the refusal to name the test, got %q", err)
	}
}

func TestAWholeCheckLogThatNamesAFailedTestFileGivesItToTheRelatedRunToo(t *testing.T) {
	related := &aRelatedLine{scans: "tests/unit/one-scheme.test.ts"}
	report, _, _ := aCloseOutWithRelated(t, related, map[string]string{"check-1.log": "check on laptop: mw-x.1\n  tests failed\n" + aVitestFailure})

	if !report.Refused || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected the close-out refused for failing tests, got %+v", report)
	}
}

func TestAStoryWhoseOwnCheckPassedOrLeftNoLogIsGatedOnItsChangedFilesOnly(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no check log":      nil,
		"a passing part":    {"check-1-part-1.log": aPartRecord("passed", "ok\n")},
		"a passed check":    {"check-1.log": "check on laptop: mw-x.1\n  all checks passed\n"},
		"another attempt's": {"check-2-part-1.log": aPartRecord("failed", aVitestFailure)},
	} {
		t.Run(name, func(t *testing.T) {
			related := &aRelatedLine{scans: "tests/unit/one-scheme.test.ts"}
			report, err, _ := aCloseOutWithRelated(t, related, files)

			if len(related.spans) == 0 || len(related.spans[0].Also) != 0 {
				t.Fatalf("expected the related run given no failed test file, got %+v", related.spans)
			}
			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got err %v and %+v", err, report)
			}
		})
	}
}

func TestFailingTestFilesAreTheFilesAFailingRunNamesEachOnce(t *testing.T) {
	output := " FAIL  tests/unit/a.test.ts > one\n FAIL  tests/unit/a.test.ts > two\n" +
		" FAIL  src/b.spec.tsx:12:3 > three\n✘  1 [chromium] › tests/e2e/c.spec.ts:9:5 › four (2.1s)\n" +
		"--- FAIL: TestGo (0.00s)\nFAIL\tgithub.com/x/y\t0.4s\n × tests/unit/a.test.ts > five\n"
	want := []string{"tests/unit/a.test.ts", "src/b.spec.tsx", "tests/e2e/c.spec.ts"}
	if got := application.FailingTestFiles(output); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestFailingTestFilesReadsTheOtherMarks(t *testing.T) {
	output := "  ✗ tests/unit/a.test.ts > one\n  ✕ tests/unit/b.test.ts > two\n" +
		"    x tests/unit/c.test.ts > three\n    x is not defined\n    x = f(a)\n"
	want := []string{"tests/unit/a.test.ts", "tests/unit/b.test.ts", "tests/unit/c.test.ts"}
	if got := application.FailingTestFiles(output); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestABatchesRelatedGateIsGivenTheTestFilesEveryMembersOwnCheckFailed(t *testing.T) {
	related := &aRelatedLine{scans: "tests/unit/one-scheme.test.ts"}
	vault := newFakeVault()
	vault.written["mw-x.1/check-1.log"] = "check on laptop: mw-x.1\n  all checks passed\n"
	vault.written["mw-x.2/check-1-part-1.log"] = aPartRecord("passed", "ok\n")
	vault.written["mw-x.2/check-1-part-2.log"] = aPartRecord("failed", aVitestFailure)
	vault.written["mw-x.3/check-1-part-1.log"] = aPartRecord("failed", " FAIL  tests/unit/other.test.ts > a\n")
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: vault, Checks: &scriptedChecks{passes: []bool{true}}, RelatedChecks: related,
		Host: "laptop", Seat: "builder", Out: io.Discard, Err: io.Discard,
	}}
	report := &application.BatchReport{
		Rig: "millwright", Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}, {ID: "mw-x.2"}, {ID: "mw-x.3"}},
	}

	gate := land.GateTheBatch(context.Background(), t.TempDir(), report)

	if len(related.spans) != 1 {
		t.Fatalf("expected the related line run once, got %+v", related.spans)
	}
	want := []string{"tests/unit/one-scheme.test.ts", "tests/unit/other.test.ts"}
	if got := related.spans[0].Also; !reflect.DeepEqual(got, want) {
		t.Errorf("expected the batch's gate given the files %v, got %v", want, got)
	}
	if gate.Passed {
		t.Errorf("expected the batch's gate to fail on the source-scanning test, got %+v", gate)
	}
}

// The rule of mw-gq6.903, from the desktop's close-outs of 2026-10-26 to 11-03:
// a gate is run again only when its failure was read far over the cores (twice
// them), a gate is not run while the host stays far over after the wait, and a
// failure that ends with the host far over is the host's, handed back without an
// attempt.

func halfOver() application.LoadReading { return application.LoadReading{Load: 30, Cores: 20} }

func TestALoadOfTwiceTheCoresIsFarOverAndOneJustUnderItIsNot(t *testing.T) {
	for _, c := range []struct {
		reading application.LoadReading
		want    bool
	}{
		{application.LoadReading{Load: 40, Cores: 20}, true},
		{application.LoadReading{Load: 39.9, Cores: 20}, false},
		{application.LoadReading{Load: 20, Cores: 20}, false},
		{application.LoadReading{Load: 90, Cores: 0}, false},
	} {
		if got := c.reading.FarOver(); got != c.want {
			t.Errorf("load %.1f of %d cores: expected FarOver %v, got %v", c.reading.Load, c.reading.Cores, c.want, got)
		}
	}
}

func TestAGateThatFailsBetweenOnceAndTwiceTheCoresCountsAtOnceAndIsNotRunAgain(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false, true}, []application.LoadReading{calm(), halfOver(), calm()}, 15*time.Minute)

	if run.err == nil || run.report.Landed || run.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal, got err %v and %+v", run.err, run.report)
	}
	if checks.runs != 1 {
		t.Errorf("expected one run, as the failure was not read far over the cores, got %d", checks.runs)
	}
	if strings.Contains(run.report.Why, "twice") {
		t.Errorf("expected no second run to be named, got %q", run.report.Why)
	}
}

func TestAGateWhoseWaitEndsFarOverTheCoresRunsNothingAndIsHandedBackWithNoAttempt(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{true}, []application.LoadReading{farOver()}, 2*time.Minute)

	if checks.runs != 0 {
		t.Errorf("expected no run of the gate far over the cores, got %d", checks.runs)
	}
	assertHandedBackForTheHost(t, run)
	if !strings.Contains(run.err.Error(), "load 45.0 of 20 cores") {
		t.Errorf("expected the hand-back to name the load, got %q", run.err)
	}
}

func TestAGateWhoseRetryWaitEndsFarOverTheCoresIsNotRunAgainAndIsHandedBack(t *testing.T) {
	// calm before the first run, far over after it and for every read after.
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false, true}, []application.LoadReading{calm(), farOver()}, 2*time.Minute)

	if checks.runs != 1 {
		t.Errorf("expected the one run made at a calm host, and none far over, got %d", checks.runs)
	}
	assertHandedBackForTheHost(t, run)
}

func TestASecondRunThatFailsWithTheHostFarOverAfterItIsTheHostsAndIsHandedBack(t *testing.T) {
	// calm, failed far over, calm for the second run, far over again after it.
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false}, []application.LoadReading{calm(), farOver(), calm(), farOver()}, 15*time.Minute)

	if checks.runs != 2 {
		t.Errorf("expected the gate run twice, got %d", checks.runs)
	}
	assertHandedBackForTheHost(t, run)
}

func TestASecondRunThatFailsOnACalmHostIsTheStorysAndRefuses(t *testing.T) {
	run, checks := aCloseOutWhoseTestsGo(t, []bool{false}, []application.LoadReading{calm(), farOver(), calm()}, 15*time.Minute)

	if checks.runs != 2 || run.report.Reason != application.ReasonTestsFail || run.report.HandedBack {
		t.Fatalf("expected a tests-fail refusal after two runs, got %d runs and %+v", checks.runs, run.report)
	}
}

// assertHandedBackForTheHost says the close-out was handed back for the host's
// load: its close-out is to be run again alone, nothing is refused, mailed as a
// failure or counted as an attempt.
func assertHandedBackForTheHost(t *testing.T, run *gateRun) {
	t.Helper()
	if run.err == nil || run.report.Landed || run.report.Refused || !run.report.HandedBack || run.report.Reason != application.ReasonHostBusy {
		t.Fatalf("expected a hand-back for %s, got err %v and %+v", application.ReasonHostBusy, run.err, run.report)
	}
	state, err := run.tracker.StoryState(context.Background(), "mw-x.1", application.RunState)
	if err != nil || state != application.RunCloseOutAgain {
		t.Errorf("expected the run state %q, got %q (%v)", application.RunCloseOutAgain, state, err)
	}
	if d, _ := run.tracker.ShowStory(context.Background(), "mw-x.1"); d.Attempts > 1 {
		t.Errorf("expected no attempt spent, got %d", d.Attempts)
	}
	if len(run.vault.ledger) != 1 || !strings.Contains(run.vault.ledger[0], "host-busy") {
		t.Errorf("expected one ledger line naming host-busy, got %q", run.vault.ledger)
	}
}

// mw-gq6.2279: the names of a run's tests and the files of its failures are read
// by two readers, which find the same file from each shape of vitest's FAIL line.
func TestEveryVitestFailureShapeNamesOneFileToBothReaders(t *testing.T) {
	for name, output := range map[string]string{
		"a title":           " FAIL  src/a.test.ts > title\n",
		"a suite":           " FAIL  src/a.test.ts [ src/a.test.ts ]\n",
		"a project's title": " FAIL  |web| src/a.test.ts > title\n",
		"a project's suite": " FAIL  |web| src/a.test.ts [ src/a.test.ts ]\n",
	} {
		t.Run(name, func(t *testing.T) {
			want := []string{"src/a.test.ts"}
			if got := application.TestNamesOf(output); !reflect.DeepEqual(got, want) {
				t.Errorf("TestNamesOf = %q, want %q", got, want)
			}
			if got := application.FailingTestFiles(output); !reflect.DeepEqual(got, want) {
				t.Errorf("FailingTestFiles = %q, want %q", got, want)
			}
		})
	}
}

// mw-gq6.2335: a gate that passed on its second run threw away what the first
// run printed, so a flake had no name but the outer test's.
const (
	flakedPrinted = "--- FAIL: TestSlowThing (0.31s)\n    slow_test.go:42: timed out\nFAIL\n"
	flakedRecord  = "mw-x.1/check-1-gate.flaked.out"
)

func aGateThatFlakes(t *testing.T, passes []bool, seed ...func(*fakeVault)) *gateRun {
	t.Helper()
	checks := &scriptedChecks{passes: passes, outputs: []string{flakedPrinted, "ok\n"}}
	run, _ := aCloseOutWhoseTestsPrint(t, checks, []application.LoadReading{calm(), farOver(), calm()}, 15*time.Minute, seed...)
	return run
}

// flakedNote is the note that says the gate flaked.
func flakedNote(t *testing.T, notes []string) string {
	t.Helper()
	for _, note := range notes {
		if strings.Contains(note, "Flaked: ") {
			return note
		}
	}
	t.Fatalf("expected a note that says what flaked, got %q", notes)
	return ""
}

func TestAGateThatPassesOnItsSecondRunKeepsWhatTheFirstRunPrinted(t *testing.T) {
	run := aGateThatFlakes(t, []bool{false, true})

	if run.err != nil || !run.report.Landed {
		t.Fatalf("expected the story landed, got err %v and %+v", run.err, run.report)
	}
	if got := run.vault.written[flakedRecord]; got != flakedPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q", flakedRecord, got)
	}
	if note := flakedNote(t, run.report.Notes); !strings.HasSuffix(note, "check-1-gate.flaked.out") {
		t.Errorf("expected the note to end with the file's name, got %q", note)
	}
}

func TestASecondFlakeOfTheSameAttemptIsKeptInAFileOfItsOwn(t *testing.T) {
	run := aGateThatFlakes(t, []bool{false, true}, func(v *fakeVault) { v.written[flakedRecord] = "an earlier run\n" })

	if got := run.vault.written[flakedRecord]; got != "an earlier run\n" {
		t.Errorf("expected the earlier file left as it was, got %q", got)
	}
	if got := run.vault.written["mw-x.1/check-1-gate.flaked-2.out"]; got != flakedPrinted {
		t.Errorf("expected the first run's output in a file of its own, got %q", got)
	}
	if note := flakedNote(t, run.report.Notes); !strings.HasSuffix(note, "check-1-gate.flaked-2.out") {
		t.Errorf("expected the note to end with the file's name, got %q", note)
	}
}

func TestAGateThatFailsBothRunsStillKeepsWhatTheFirstRunPrinted(t *testing.T) {
	run := aGateThatFlakes(t, []bool{false})

	if got := run.vault.written[flakedRecord]; got != flakedPrinted {
		t.Errorf("expected %s to hold the first run's output, got %q", flakedRecord, got)
	}
}

// mw check's own gate has no vault: it keeps the file with the check's records.
func TestAWholeCheckThatPassesOnItsSecondRunKeepsWhatTheFirstRunPrinted(t *testing.T) {
	checks := &scriptedChecks{passes: []bool{false, true}, outputs: []string{flakedPrinted, "ok\n"}}
	w := newWholeCheckBesideTheGateLock(t, checks)
	records := &logRecords{dir: t.TempDir()}
	if _, err := (application.Check{
		Tracker: aStoryOnTheLaptop(), Landing: aLandingAtATip{&fakeRetryLanding{AheadCount: 1}, "abc1234"}, Checks: checks,
		Slot: w.slots, GateLock: w.gate, Records: records, Logs: records, KeepFirstRuns: true,
		Load:     &apptest.FakeHostLoad{Readings: []application.LoadReading{calm(), farOver(), calm()}},
		LoadWait: func(context.Context, time.Duration) error { return nil },
		Host:     "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": w.rigDir}, Out: writerOf(w.told),
	}).Run(context.Background(), "mw-x.1"); err != nil {
		t.Fatalf("expected the check to pass, got %v", err)
	}
	got, err := records.ReadRunFile(context.Background(), "mw-x.1", application.CheckGateFlakedFileName(1, 1))
	if err != nil || got != flakedPrinted {
		t.Errorf("expected the run to hold the first run's output, got %q (%v)", got, err)
	}
}

// aFlakingGate is a batch's gate that fails every first run with its host left
// far over its cores, and passes the run made once it has calmed.
type aFlakingGate struct {
	runs int
	load float64
}

func (g *aFlakingGate) Load(context.Context) (application.LoadReading, error) {
	return application.LoadReading{Load: g.load, Cores: 8}, nil
}

func (g *aFlakingGate) wait(context.Context, time.Duration) error { g.load = 2; return nil }

func (g *aFlakingGate) Run(context.Context, string, string) (application.Checked, error) {
	g.runs++
	if g.runs%2 == 1 {
		g.load = 24
		return application.Checked{Command: "make test", Output: flakedPrinted}, nil
	}
	return application.Checked{Command: "make test", Passed: true, Output: "ok\n"}, nil
}

// unwritableRecords is a batch's records that nothing can be written to.
type unwritableRecords struct{ batchFilesKept }

func (*unwritableRecords) PutBatchFile(context.Context, string, int, string, string) (string, error) {
	return "", errors.New("the disk is full")
}

func theBatchGateTwice(t *testing.T, records application.BatchRecords) (notes []string) {
	t.Helper()
	gate := &aFlakingGate{load: 2}
	var out bytes.Buffer
	land := application.BatchLand{Records: records, Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: gate,
		Load: gate, LoadWait: gate.wait,
		Host: "laptop", Seat: "builder", Out: &out, Err: &out,
	}}
	report := &application.BatchReport{Rig: "lampas", Number: 410, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}}}
	for range 2 {
		checked, err, said := land.GateTheBatchRun(context.Background(), t.TempDir(), report)
		if err != nil || !checked.Passed {
			t.Fatalf("expected the gate to pass on its second run, got %+v and %v:\n%s", checked, err, out.String())
		}
		notes = append(notes, said...)
	}
	return notes
}

func TestABatchsGateKeepsWhatItsFirstRunsPrintedInTheBatchsFolder(t *testing.T) {
	records := &batchFilesKept{put: map[string]string{}}
	notes := theBatchGateTwice(t, records)

	for _, name := range []string{"check-1-gate.flaked.out", "check-1-gate.flaked-2.out"} {
		where := application.BatchDir + "/lampas/410/" + name
		if got := records.put[where]; got != flakedPrinted {
			t.Errorf("expected %s to hold the first run's output, got %q of %v", where, got, records.put)
		}
		if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "Flaked: ") && strings.HasSuffix(n, where) }) {
			t.Errorf("expected a Flaked note ending with %s, got %q", where, notes)
		}
	}
}

func TestABatchsFirstRunThatCannotBeKeptIsANoteAndNotARefusal(t *testing.T) {
	notes := theBatchGateTwice(t, &unwritableRecords{})

	if !slices.ContainsFunc(notes, func(n string) bool {
		return strings.Contains(n, "could not be kept") && strings.Contains(n, "the disk is full")
	}) {
		t.Errorf("expected a note saying the first run's output could not be kept, got %q", notes)
	}
}
