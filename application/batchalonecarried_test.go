package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2286: what a run alone showed of some failing tests, and what main alone
// fails, was read by the batch's suspect only in part: the words of a story left
// out, the fails-alone note, the labels and the suspect still spoke of every
// failing test of the gate.

// vitestRed fails the same way in a test of mw-e.1's file and one of mw-e.2's, as
// vitest prints them: the title alone, then the file with the title.
const (
	vitestRed = " × sums > adds one 5ms\n × sums > adds two 5ms\n" +
		" FAIL  src/a.test.ts > sums > adds one\n FAIL  src/b.test.ts > sums > adds two\n"
	vitestAlone = " × sums > adds two 5ms\n FAIL  src/b.test.ts > sums > adds two\n"
)

// theLeftOutWords is why the one story of the batch was set aside.
func theLeftOutWords(t *testing.T, a aBatchSlowUnderLoad, id string) string {
	t.Helper()
	r := a.report
	if len(r.SetAside) != 1 || r.SetAside[0].ID != id {
		t.Fatalf("expected %s left out, got set aside %+v, held %q, notes %s", id, r.SetAside, r.Held, a.notes())
	}
	return r.SetAside[0].Why
}

func TestALeftOutStorysWordsNameNoTestThatPassedAlone(t *testing.T) {
	t.Run("by the files of its tests", func(t *testing.T) {
		a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(twoAlone))
		a.run(t)

		why := theLeftOutWords(t, a, "mw-e.2")
		if !strings.Contains(why, "failing: --- FAIL: TestTwo)") || strings.Contains(why, "TestOne") {
			t.Errorf("expected the words to name TestTwo and not TestOne, got %q", why)
		}
		comments := strings.Join(a.tracker.Comments("mw-e.2"), "\n")
		if strings.Contains(comments, "TestOne") || !strings.Contains(comments, "TestTwo") {
			t.Errorf("expected the note on mw-e.2 to name TestTwo and not TestOne, got %q", comments)
		}
	})
	t.Run("by the word of a fixer that failed", func(t *testing.T) {
		a := aBatchThatFailsUnderLoad(t, []bool{false, true}, false, namedPasses, namedFailsWith(twoAlone))
		a.gate.outputs = []string{twoStoriesRed}
		a.land.Next.Vault.(*fakeVault).written["batch-millwright-595/"+application.ResultFileName] =
			`{"subtype":"error_max_turns","is_error":true,"result":"I ran out.\nCAUSE mw-e.2: its test expects 3"}`
		a.run(t)

		if why := theLeftOutWords(t, a, "mw-e.2"); !strings.Contains(why, "TestTwo") || strings.Contains(why, "TestOne") {
			t.Errorf("expected the words to name TestTwo and not TestOne, got %q", why)
		}
	})
	t.Run("the title vitest prints with no file", func(t *testing.T) {
		a := aBatchOfTwoRedStories(t, vitestRed, namedFailsWith(vitestAlone))
		a.land.Next.Changes = redBranchFiles{
			"origin/mw/mw-e.1": {"src/a.test.ts"},
			"origin/mw/mw-e.2": {"src/b.test.ts"},
		}
		a.run(t)

		why := theLeftOutWords(t, a, "mw-e.2")
		if !strings.Contains(why, "adds two") || strings.Contains(why, "adds one") || strings.Contains(why, "a.test.ts") {
			t.Errorf("expected the words to name adds two and nothing of adds one, got %q", why)
		}
	})
}

// namesTheFailedAndThePassed wants the note on a run alone on tree to say TestTwo
// failed there and TestOne passed, not that both failed.
func namesTheFailedAndThePassed(t *testing.T, notes, tree string) {
	t.Helper()
	for _, want := range []string{"TestTwo fails alone on " + tree + " too", "TestOne passes alone there"} {
		if !strings.Contains(notes, want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "TestOne, TestTwo fails alone") {
		t.Errorf("expected no word that TestOne fails alone, got:\n%s", notes)
	}
}

func TestAFailsAloneNoteNamesOnlyTheTestsThatFailed(t *testing.T) {
	t.Run("a batch", func(t *testing.T) {
		a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(twoAlone))
		a.run(t)

		namesTheFailedAndThePassed(t, a.notes(), "the batch")
	})
	t.Run("a story's own gate", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false, true}}
		gate.output = twoStoriesRed
		got := aWorktreeThatFails(t, gate, namedPasses, namedFailsWith(twoAlone))

		namesTheFailedAndThePassed(t, got.notes(), "the story's tree")
	})
}

func TestATestThatPassedAloneIsNotLabelledBranchOnly(t *testing.T) {
	const added = "tests/e2e/immersive-place.spec.ts:120"
	const failed = "tests/e2e/immersive-place.spec.ts:200"
	addedLine := "  2) [shots] › " + added + ":7 › " + otherTitle + " ─────\n"
	failedLine := "  3) [shots] › " + failed + ":7 › a third title ─────\n"
	wantLabels := func(t *testing.T, notes string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(notes, want) {
				t.Errorf("expected a note that says %q, got:\n%s", want, notes)
			}
		}
		if strings.Contains(notes, placeSpec+":299: branch only") {
			t.Errorf("expected the test that passed alone not labelled branch only, got:\n%s", notes)
		}
	}
	t.Run("main passes them all", func(t *testing.T) {
		gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: placeFailure + "\n" + addedLine + failedLine, mainDir: aSpecOnMain(t, placeTitle, mainLine)}
		got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedPasses, namedFailsWith(failedLine)}, nil)

		wantLabels(t, got.notes(),
			placeSpec+":299: passes alone on the merged tree",
			added+": not on main: the branch added it, passes alone on the merged tree",
			failed+": not on main: the branch added it")
		if strings.Contains(got.notes(), failed+": not on main: the branch added it, passes") {
			t.Errorf("expected the test that failed alone not said to pass, got:\n%s", got.notes())
		}
	})
	t.Run("main fails one of them", func(t *testing.T) {
		const red = "tests/e2e/immersive-place.spec.ts:299"
		output := placeFailure + "\n" + addedLine + "--- FAIL: TestRed (0.01s)\n--- FAIL: TestSlow (280.00s)\n"
		gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: output, mainDir: aSpecOnMain(t, placeTitle, mainLine)}
		onMain := namedFailsWith("--- FAIL: TestRed (0.01s)\nFAIL\n")
		got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){onMain, namedFailsWith("--- FAIL: TestSlow (280.00s)\nFAIL\n")}, nil)

		wantLabels(t, got.notes(),
			red+": passes alone on the merged tree",
			added+": not on main: the branch added it, passes alone on the merged tree",
			"TestSlow: branch only",
			"TestRed: fails on main too")
	})
	t.Run("the branch added every one", func(t *testing.T) {
		gate := &aHostLoadedByTheMergedGate{merged: []bool{false, true}, output: addedLine + failedLine, mainDir: aSpecOnMain(t, placeTitle, mainLine)}
		got := aMergedResultThatFails(t, gate, []func() (application.NamedRun, error){namedFailsWith(failedLine)}, nil)

		wantLabels(t, got.notes(),
			added+": not on main: the branch added it, passes alone on the merged tree",
			failed+": not on main: the branch added it")
		if strings.Contains(got.notes(), failed+": not on main: the branch added it, passes") {
			t.Errorf("expected the test that failed alone not said to pass, got:\n%s", got.notes())
		}
	})
}

func TestABatchOwnerIsNotTakenFromATestMainFails(t *testing.T) {
	onMain := namedFailsWith("--- FAIL: TestOne (1.00s)\n    one_test.go:9: no\nFAIL\n")
	a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(twoAlone))
	a.named.answers = []func() (application.NamedRun, error){onMain, namedFailsWith(twoAlone), namedPasses}
	a.run(t)

	r := a.report
	if !r.Landed || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Fatalf("expected mw-e.2 left out and the rest landed, got landed %v, set aside %+v, held %q, notes %s", r.Landed, r.SetAside, r.Held, a.notes())
	}
	if got := a.runner.Started(); len(got) != 0 {
		t.Errorf("expected no fixer started, got %v", got)
	}
	want := "TestOne fails on main alone too, so no story of the batch is taken as the suspect for it"
	if got := strings.Count(a.notes(), want); got != 1 {
		t.Errorf("expected the notes to say %q once, got %d times:\n%s", want, got, a.notes())
	}
}

// asToday wants the words, labels and suspect of a batch whose failing tests were
// shown nothing of: oneOwnedRed leaves mw-e.1 the suspect, its words naming both
// tests and each labelled "branch only".
func asToday(t *testing.T, a aBatchSlowUnderLoad) {
	t.Helper()
	why := theLeftOutWords(t, a, "mw-e.1")
	for _, want := range []string{"TestOne", "TestTwo"} {
		if !strings.Contains(why, want) {
			t.Errorf("expected the words to name %s, got %q", want, why)
		}
	}
	for _, want := range []string{"TestOne: branch only", "TestTwo: branch only"} {
		if !strings.Contains(a.notes(), want) {
			t.Errorf("expected a note that says %q, got:\n%s", want, a.notes())
		}
	}
	if strings.Contains(a.notes(), "no story of the batch is taken as the suspect") {
		t.Errorf("expected no test set aside from the suspect, got:\n%s", a.notes())
	}
}

func TestWithNoRunAloneTheWordsLabelsAndSuspectAreAsToday(t *testing.T) {
	a := aBatchOfTwoRedStories(t, oneOwnedRed, func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	})
	a.run(t)

	asToday(t, a)
}

func TestARunAloneCutShortLeavesTheWordsLabelsAndSuspectAsToday(t *testing.T) {
	a := aBatchOfTwoRedStories(t, oneOwnedRed, namedFailsWith(twoAlone+"FAIL\texample.com/app/one [build failed]\n"))
	a.run(t)

	asToday(t, a)
	if !strings.Contains(a.notes(), "TestOne, TestTwo fails alone on the batch too") {
		t.Errorf("expected today's note on the run alone, got:\n%s", a.notes())
	}
}

// mw-gq6.2324: the same knowledge was not carried to a story's own refusal, an
// epic level, the words of a left-out story or the note of a skipped run alone.

// refusalSaid is what a close-out told of a story it refused or held: its why,
// its comments and its mail.
func refusalSaid(m mergedAlone) string {
	return m.report.Why + "\n" + strings.Join(m.tracker.Comments("mw-x.1"), "\n") + "\n" + m.mail
}

// wantOnlyTheFailedNamed wants said to hold a failing-tests block of TestTwo
// alone, and one line that says TestOne passed alone on tree.
func wantOnlyTheFailedNamed(t *testing.T, said, tree string) {
	t.Helper()
	for _, want := range []string{"Failing tests (1):\n- --- FAIL: TestTwo", "passed alone on " + tree + ": TestOne"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected %q, got:\n%s", want, said)
		}
	}
	for _, unwanted := range []string{"- --- FAIL: TestOne", "Failing tests (2)"} {
		if strings.Contains(said, unwanted) {
			t.Errorf("expected no %q, got:\n%s", unwanted, said)
		}
	}
}

func wantWhyFailing(t *testing.T, why, failing string) {
	t.Helper()
	if !strings.Contains(why, "["+failing+"]") {
		t.Errorf("expected the why to say [%s], got %q", failing, why)
	}
}

// onABatchRig closes the story out as one of a rig that lands in batches, whose
// tests fail in the worktree and with the target merged in.
func onABatchRig(gate *aGateLoadedAsItFails) func(*application.Next) {
	return func(n *application.Next) {
		rules := apptest.NewFakeEpicRules()
		rules.Require("millwright", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingBatch}})
		n.Rules, n.Checks, n.Load, n.LoadWait = rules, gate, gate, gate.wait
		n.Landing.(*aLandingAt).BehindCount = 1 // the target has moved
	}
}

func TestAStorysRefusalNamesNoTestThatPassedAlone(t *testing.T) {
	alone := []func() (application.NamedRun, error){namedPasses, namedFailsWith(twoAlone)}
	t.Run("in the worktree", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false}}
		gate.output = twoStoriesRed
		got := aWorktreeThatFails(t, gate, alone...)

		wantWhyFailing(t, got.report.Why, "failing: --- FAIL: TestTwo")
		wantOnlyTheFailedNamed(t, refusalSaid(got.mergedAlone), "the story's tree")
	})
	t.Run("with the target merged in before the landing", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false}}
		gate.output = twoStoriesRed
		got := aMergedResultClosedOut(t, &aHostLoadedByTheMergedGate{}, alone, nil, io.Discard, onABatchRig(gate))

		if !strings.Contains(got.report.Why, "merged into the branch") {
			t.Fatalf("expected the merged run refused, got %q, notes %s", got.report.Why, got.notes())
		}
		wantWhyFailing(t, got.report.Why, "failing: --- FAIL: TestTwo")
		wantOnlyTheFailedNamed(t, refusalSaid(got), "the merged tree")
	})
	t.Run("on the merged result of the landing", func(t *testing.T) {
		got := aMergedResultThatFails(t, &aHostLoadedByTheMergedGate{merged: []bool{false}, output: twoStoriesRed}, alone, nil)

		if got.report.Reason != application.ReasonMergedTestsFail {
			t.Fatalf("expected merged-tests-fail, got %q, why %q, notes %s", got.report.Reason, got.report.Why, got.notes())
		}
		wantOnlyTheFailedNamed(t, refusalSaid(got), "the merged tree")
	})
}

func TestAStoryWhoseFailingTestsAreAllLeftOutIsNotToldItNamesNone(t *testing.T) {
	t.Run("main fails one and the other passes alone, at mw check", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
		tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
		gate := &aGateLoadedAsItFails{passes: []bool{false}}
		gate.load, gate.output = 2, twoStoriesRed
		report, err := application.Check{
			Tracker: tracker, Checks: gate, Load: gate, LoadWait: gate.wait,
			Landing:     &aFastForwardLanding{aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}},
			NamedChecks: &namedRunsIn{answers: []func() (application.NamedRun, error){namedFailsWith(twoAlone), namedPasses}},
			Host:        "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": "/rigs/millwright"},
			Out:  io.Discard,
		}.Run(context.Background(), "mw-x.1")

		if len(report.Refusals) != 1 {
			t.Fatalf("expected one refusal, got err %v, refusals %v", err, report.Refusals)
		}
		said := report.Refusals[0].Why + "\n" + report.Refusals[0].Said
		for _, want := range []string{"No failing test is left to answer for.", "passed alone on the story's tree: TestOne", "fails on main alone too: TestTwo"} {
			if !strings.Contains(said, want) {
				t.Errorf("expected %q, got:\n%s", want, said)
			}
		}
		if strings.Contains(said, "names no test") || strings.Contains(said, "Failing tests (") {
			t.Errorf("expected no list and no word that the output names no test, got:\n%s", said)
		}
	})
	t.Run("a story left out after the run again failed", func(t *testing.T) {
		a := aBatchThatFailsUnderLoad(t, []bool{false, false, true}, false, namedPasses, namedPasses)
		a.gate.outputs = []string{twoStoriesRed}
		a.land.Next.Vault.(*fakeVault).written["batch-millwright-595/"+application.ResultFileName] =
			`{"subtype":"error_max_turns","is_error":true,"result":"I ran out.\nCAUSE mw-e.2: its test expects 3"}`
		a.run(t)

		why := theLeftOutWords(t, a, "mw-e.2")
		if !strings.Contains(why, "(no failing test is left to answer for)") || strings.Contains(why, "names no test") {
			t.Errorf("expected the words to say no failing test is left, got %q", why)
		}
		if !strings.Contains(a.notes(), "passed alone on the batch: TestOne, TestTwo") {
			t.Errorf("expected a note that names the tests left out, got:\n%s", a.notes())
		}
	})
}

func TestALeftOutStorysWordsNameNoTestMainFails(t *testing.T) {
	onMain := namedFailsWith("--- FAIL: TestOne (1.00s)\n    one_test.go:9: no\nFAIL\n")
	a := aBatchOfTwoRedStories(t, twoStoriesRed, namedFailsWith(twoAlone))
	a.named.answers = []func() (application.NamedRun, error){onMain, namedFailsWith(twoAlone), namedPasses}
	a.run(t)

	why := theLeftOutWords(t, a, "mw-e.2")
	if !strings.Contains(why, "failing: --- FAIL: TestTwo)") || strings.Contains(why, "TestOne") {
		t.Errorf("expected the words to name TestTwo and not TestOne, got %q", why)
	}
	if !strings.Contains(a.notes(), "fails on main alone too: TestOne") {
		t.Errorf("expected a note that says TestOne fails on main alone too, got:\n%s", a.notes())
	}
}

func TestASkippedRunAloneNoteNamesOnlyTheSkippedTest(t *testing.T) {
	skipped := func(output string) func() (application.NamedRun, error) {
		return func() (application.NamedRun, error) {
			return application.NamedRun{Ran: true, Checked: application.Checked{Command: "make test", Passed: true, Output: output}}, nil
		}
	}
	t.Run("one of them", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false}}
		gate.output = twoStoriesRed
		got := aWorktreeThatFails(t, gate, namedPasses, skipped("--- SKIP: TestTwo (0.00s)\nPASS\n"))

		want := "TestTwo was not run alone on the story's tree: TestTwo skipped itself on the story's tree, and TestOne passes alone there"
		if !strings.Contains(got.notes(), want) || strings.Contains(got.notes(), "TestOne, TestTwo was not run alone") {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
		wantWhyFailing(t, got.report.Why, "failing: --- FAIL: TestTwo")
	})
	t.Run("every one", func(t *testing.T) {
		gate := &aGateLoadedAsItFails{passes: []bool{false}}
		gate.output = twoStoriesRed
		got := aWorktreeThatFails(t, gate, namedPasses, skipped("--- SKIP: TestOne (0.00s)\n--- SKIP: TestTwo (0.00s)\nPASS\n"))

		want := "TestOne, TestTwo was not run alone on the story's tree: TestOne, TestTwo skipped itself on the story's tree"
		if !strings.Contains(got.notes(), want) || strings.Contains(got.notes(), "passes alone there") {
			t.Errorf("expected a note that says %q, got:\n%s", want, got.notes())
		}
	})
}

// specsSlowOnce is a rig's changed-specs command that fails TestSpec once and
// passes when it is run again.
type specsSlowOnce struct{ runs int }

func (s *specsSlowOnce) RunSpecs(context.Context, string, string, string) (application.SpecsChecked, error) {
	s.runs++
	checked := application.Checked{Command: "make specs", Passed: s.runs > 1}
	if !checked.Passed {
		checked.Output = "--- FAIL: TestSpec (1.00s)\nFAIL\n"
	}
	return application.SpecsChecked{Specs: []string{"spec_test.go"}, Checked: checked}, nil
}

// What the changed specs' run alone showed says nothing of a later red gate.
func TestASpecThatPassedAloneIsNotToldOfALaterRedGate(t *testing.T) {
	cut := func() (application.NamedRun, error) {
		return application.NamedRun{}, &application.RunCutError{Bound: 10 * time.Minute}
	}
	gate := &aHostLoadedByTheMergedGate{merged: []bool{false}, output: twoStoriesRed}
	got := aMergedResultClosedOut(t, gate, []func() (application.NamedRun, error){namedPasses, namedPasses, cut}, nil, io.Discard,
		func(n *application.Next) { n.SpecChecks = &specsSlowOnce{} })

	if got.report.Reason != application.ReasonMergedTestsFail || !strings.Contains(got.notes(), "TestSpec passes alone on") {
		t.Fatalf("expected a spec run alone and then merged-tests-fail, got %q, why %q, notes %s", got.report.Reason, got.report.Why, got.notes())
	}
	if said := refusalSaid(got); strings.Contains(said, "passed alone on the merged tree: TestSpec") {
		t.Errorf("expected no word of TestSpec beside the gate's failing tests, got:\n%s", said)
	}
}
