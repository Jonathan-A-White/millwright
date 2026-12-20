package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

// guardStdin is the JSON Claude Code gives a Stop hook on its standard input:
// the shape the Mayor saw on 2026-11-23 (mw-gq6.1676), with the fields the guard
// reads and the ones it does not.
func guardStdin(session string, active bool) string {
	raw, _ := json.Marshal(map[string]any{
		"session_id": session, "hook_event_name": "Stop", "stop_hook_active": active,
		"cwd": "/home/jwhite/.mw-worktrees/mw-gq6.1", "last_assistant_message": "Done.",
	})
	return string(raw)
}

// guardWorld is a story with a poured formula of three steps, the first closed:
// two are open.
type guardWorld struct {
	tracker *apptest.FakeTracker
	files   *vault.Vault
	steps   []application.FormulaStep
}

func newGuardWorld(t *testing.T) *guardWorld {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddStory("", domain.Story{ID: "mw-gq6.1", Title: "The story", Overrides: domain.Path{Rig: "millwright"}})
	tracker.AddFormula("tdd-feature",
		application.FormulaStep{Title: "Understand the story"},
		application.FormulaStep{Title: "Write the failing test"},
		application.FormulaStep{Title: "Run the full build"},
	)
	molecule, err := tracker.PourFormula(context.Background(), "tdd-feature", "mw-gq6.1", "The story", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", map[string]string{application.MoleculeField: molecule.RootID}); err != nil {
		t.Fatal(err)
	}
	tracker.CloseStep(molecule.Steps[0].ID)
	return &guardWorld{tracker: tracker, files: vault.New(t.TempDir()), steps: molecule.Steps}
}

func (w *guardWorld) guard(out *strings.Builder) application.OpenStepsGuard {
	return application.OpenStepsGuard{Tracker: w.tracker, Notes: w.tracker, Records: w.files, Out: out, Vault: "/home/me/vault"}
}

func TestOpenStepsGuardBlocksAndNamesEachStep(t *testing.T) {
	w := newGuardWorld(t)
	var said strings.Builder

	blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil {
		t.Fatalf("the guard failed: %v", err)
	}
	if !blocked {
		t.Fatalf("the guard let a session end with two steps open")
	}
	for _, step := range w.steps[1:] {
		if want := step.ID + " · " + step.Title; !strings.Contains(said.String(), want) {
			t.Errorf("the message does not name %q:\n%s", want, said.String())
		}
	}
	if strings.Contains(said.String(), w.steps[0].ID) {
		t.Errorf("the message names the closed step %s:\n%s", w.steps[0].ID, said.String())
	}
	for _, want := range []string{"close it", "bd -C /home/me/vault close " + w.steps[1].ID, "mark it the Governor's", "mw step governor mw-gq6.1 " + w.steps[1].ID, "reason"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the message does not say %q:\n%s", want, said.String())
		}
	}
}

func TestOpenStepsGuardBlocksAtMostThreeTimes(t *testing.T) {
	w := newGuardWorld(t)
	for try := 1; try <= application.OpenStepsGuardMaxBlocks; try++ {
		var said strings.Builder
		blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", try > 1)))
		if err != nil || !blocked {
			t.Fatalf("end %d of the session: blocked %v, err %v; want blocked", try, blocked, err)
		}
		if !strings.Contains(said.String(), "block "+string(rune('0'+try))+" of 3") {
			t.Errorf("end %d does not say which block it is:\n%s", try, said.String())
		}
	}
	var said strings.Builder
	blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", true)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("the fourth end: blocked %v, err %v, said %q; want it let through, saying nothing", blocked, err, said.String())
	}

	// Another session of the same story is a new count.
	blocked, err = w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-2", false)))
	if err != nil || !blocked {
		t.Errorf("a second session's first end: blocked %v, err %v; want blocked", blocked, err)
	}
}

func TestOpenStepsGuardPassesWhenEveryStepIsClosed(t *testing.T) {
	w := newGuardWorld(t)
	w.tracker.CloseStep(w.steps[1].ID)
	w.tracker.CloseStep(w.steps[2].ID)
	var said strings.Builder
	blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("blocked %v, err %v, said %q; want a pass saying nothing", blocked, err, said.String())
	}
}

func TestOpenStepsGuardReadsNoStdinAsASessionOfItsOwn(t *testing.T) {
	w := newGuardWorld(t)
	var said strings.Builder
	blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader("not json"))
	if err != nil || !blocked {
		t.Errorf("blocked %v, err %v; want blocked: the hook's input is not what decides a step is open", blocked, err)
	}
}

func TestOpenStepsGuardLetsASessionEndWhenItCannotReadTheSteps(t *testing.T) {
	w := newGuardWorld(t)
	w.tracker.Err = context.DeadlineExceeded
	var said strings.Builder
	blocked, err := w.guard(&said).Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false)))
	if err == nil || blocked {
		t.Errorf("blocked %v, err %v; want an error and no block: a session is not held for what mw could not read", blocked, err)
	}
}

func TestAStepMarkedTheGovernorsLetsTheGuardPassAndIsNamedWithItsReason(t *testing.T) {
	w := newGuardWorld(t)
	ctx := context.Background()
	mark := application.GovernorsStepMark{Tracker: w.tracker, Notes: w.tracker, Now: func() time.Time { return time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) }}

	if _, err := mark.Run(ctx, "mw-gq6.1", w.steps[1].ID, "  "); err == nil {
		t.Errorf("a mark with no reason was kept")
	}
	if _, err := mark.Run(ctx, "mw-gq6.1", "no-such-step", "he signs in"); err == nil {
		t.Errorf("a mark of a step the story has no open step of was kept")
	}
	if _, err := mark.Run(ctx, "mw-gq6.1", w.steps[0].ID, "he signs in"); err == nil {
		t.Errorf("a mark of a step already closed was kept")
	}

	if _, err := mark.Run(ctx, "mw-gq6.1", w.steps[1].ID, "only he can sign in to the bank"); err != nil {
		t.Fatalf("marking the step: %v", err)
	}
	var said strings.Builder
	blocked, err := w.guard(&said).Run(ctx, "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || !blocked || strings.Contains(said.String(), w.steps[1].ID) || !strings.Contains(said.String(), w.steps[2].ID) {
		t.Errorf("one step marked, one open: blocked %v, err %v, said:\n%s\nwant it to name only %s", blocked, err, said.String(), w.steps[2].ID)
	}

	if _, err := mark.Run(ctx, "mw-gq6.1", w.steps[2].ID, "only he holds the key"); err != nil {
		t.Fatalf("marking the second step: %v", err)
	}
	said.Reset()
	blocked, err = w.guard(&said).Run(ctx, "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked {
		t.Errorf("both steps marked: blocked %v, err %v; want a pass", blocked, err)
	}

	marked, err := application.GovernorsSteps(ctx, w.tracker, "mw-gq6.1")
	if err != nil || len(marked) != 2 || marked[w.steps[1].ID].Reason != "only he can sign in to the bank" {
		t.Errorf("the marks kept: %+v, err %v", marked, err)
	}
}

func TestAStoryWithAMarkedStepIsAHandsWaitInTheReport(t *testing.T) {
	tracker, files := apptest.NewFakeTracker(), vault.New(t.TempDir())
	openStepsRows(t, tracker, files)
	raw, _ := json.Marshal(application.GovernorsStep{Story: "os-3", Step: "mol.2", Reason: "he signs in", At: "2026-10-17T09:00:00Z"})
	if err := tracker.SetNote(context.Background(), application.GovernorsStepKey("os-3", "mol.2"), string(raw)); err != nil {
		t.Fatal(err)
	}

	_, printed := runOpenStepsReport(t, tracker, files, tracker)

	if line := "open-steps 5: left open 4 · hands waiting on him 1"; !strings.Contains(printed, line) {
		t.Errorf("the report does not say %q:\n%s", line, printed)
	}
}

// guardCommits is the commits of a story's branch, as the guard reads them.
type guardCommits struct{ at time.Time }

func (g guardCommits) Commits(context.Context, string, string, string) ([]application.Commit, error) {
	return []application.Commit{{Committed: g.at}}, nil
}

// aStoryWithItsStepsClosed is a story whose formula is done, in an epic that
// gives it a full path, so that the guard can find the rig its branch is in.
func aStoryWithItsStepsClosed(t *testing.T) *guardWorld {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-e.1", Title: "The story"})
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "Understand the story"}, application.FormulaStep{Title: "Write the closing comment"})
	molecule, err := tracker.PourFormula(context.Background(), "tdd-feature", "mw-e.1", "The story", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStoryMetadata(context.Background(), "mw-e.1", map[string]string{application.MoleculeField: molecule.RootID}); err != nil {
		t.Fatal(err)
	}
	for _, step := range molecule.Steps {
		tracker.CloseStep(step.ID)
	}
	return &guardWorld{tracker: tracker, files: vault.New(t.TempDir()), steps: molecule.Steps}
}

// A Builder can close every step and end with no closing comment written after
// its newest commit: the guard names the comment (mw-gq6.1679).
func TestOpenStepsGuardBlocksAnEndWithNoClosingComment(t *testing.T) {
	ctx := context.Background()
	committed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	closing := "Done.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"
	w := aStoryWithItsStepsClosed(t)
	// A closing comment written before the newest commit is not one.
	if err := w.tracker.CommentOnStoryAt("mw-e.1", closing, committed.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	g := w.guard(&said)
	g.Comments, g.Landing, g.Rigs = w.tracker, guardCommits{at: committed}, map[string]string{"millwright": "/rigs/millwright"}

	blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || !blocked {
		t.Fatalf("every step closed and no closing comment after the newest commit: blocked %v, err %v; want blocked", blocked, err)
	}
	for _, want := range []string{"closing comment", "HOW TO CHECK IT", "For the rig memory:", "block 1 of 3"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the message does not say %q:\n%s", want, said.String())
		}
	}

	// Written after the commit, it lets the session end.
	if err := w.tracker.CommentOnStoryAt("mw-e.1", closing, committed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	said.Reset()
	blocked, err = g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("a closing comment after the newest commit: blocked %v, err %v, said %q; want a pass saying nothing", blocked, err, said.String())
	}
}

// A comment that only points back is read as the closing comment is (the one
// reader), and the guard keeps to its three blocks.
func TestOpenStepsGuardBlocksAtMostThreeTimesForAMissingClosingComment(t *testing.T) {
	committed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	w := aStoryWithItsStepsClosed(t)
	var said strings.Builder
	g := w.guard(&said)
	g.Comments, g.Landing, g.Rigs = w.tracker, guardCommits{at: committed}, map[string]string{"millwright": "/rigs/millwright"}
	for try := 1; try <= application.OpenStepsGuardMaxBlocks; try++ {
		blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", try > 1)))
		if err != nil || !blocked {
			t.Fatalf("end %d: blocked %v, err %v; want blocked", try, blocked, err)
		}
	}
	said.Reset()
	blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", true)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("the fourth end: blocked %v, err %v, said %q; want it let through", blocked, err, said.String())
	}
}

// guardWithAClosingComment is a story whose steps are closed and whose closing
// comment, written after its newest commit, says text of the criteria.
func guardWithAClosingComment(t *testing.T, text string) (application.OpenStepsGuard, *strings.Builder) {
	t.Helper()
	committed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	w := aStoryWithItsStepsClosed(t)
	if err := w.tracker.SetAcceptance("mw-e.1", "1. One passes.\n2. Two passes.\n3. Three passes.\n4. Four passes."); err != nil {
		t.Fatal(err)
	}
	comment := text + "\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"
	if err := w.tracker.CommentOnStoryAt("mw-e.1", comment, committed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	said := &strings.Builder{}
	g := w.guard(said)
	g.Comments, g.Landing, g.Rigs = w.tracker, guardCommits{at: committed}, map[string]string{"millwright": "/rigs/millwright"}
	return g, said
}

// A closing comment that says a criterion is not run, with no reason of an
// allowed kind, holds the session back, as the close-out would refuse it after
// the session was over (mw-gq6.1968).
func TestOpenStepsGuardBlocksOnAnUnmetCriterion(t *testing.T) {
	ctx := context.Background()
	g, said := guardWithAClosingComment(t, "AC 1 holds. AC 2 not run.")

	for try := 1; try <= application.OpenStepsGuardMaxBlocks; try++ {
		said.Reset()
		blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", try > 1)))
		if err != nil || !blocked {
			t.Fatalf("end %d: blocked %v, err %v; want blocked for AC 2 not run", try, blocked, err)
		}
		for _, want := range []string{"AC 2 not run", "block " + string(rune('0'+try)) + " of 3"} {
			if !strings.Contains(said.String(), want) {
				t.Errorf("end %d: the message does not say %q:\n%s", try, want, said.String())
			}
		}
		if strings.Contains(said.String(), "AC 1 holds") {
			t.Errorf("end %d: the message names a sentence that says no criterion unmet:\n%s", try, said.String())
		}
	}
	said.Reset()
	blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", true)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("the fourth end: blocked %v, err %v, said %q; want it let through, as the count of blocks is shared", blocked, err, said.String())
	}
}

func TestOpenStepsGuardNamesEachUnmetSentence(t *testing.T) {
	g, said := guardWithAClosingComment(t, "AC 2 not run.\nAC 3 NOT met.\nAC 4 holds.")
	blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || !blocked {
		t.Fatalf("blocked %v, err %v; want blocked", blocked, err)
	}
	for _, want := range []string{"AC 2 not run", "AC 3 NOT met"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the message does not name %q:\n%s", want, said.String())
		}
	}
}

// A criterion not run for a reason of an allowed kind does not hold the session.
func TestOpenStepsGuardLetsAnAllowedReasonEnd(t *testing.T) {
	for name, text := range map[string]string{
		"needs his phone":       "AC 2 not run: it needs his phone.",
		"needs another host":    "AC 2 not run: it needs another host, the laptop.",
		"hitl":                  "AC 2 not run: hitl.",
		"HITL after":            "AC 3 NOT verified, the step is HITL for the Governor.",
		"the phone of his":      "AC 2 not run because it needs the Governor's phone.",
		"the criteria all hold": "AC 1, AC 2 and AC 3 hold; each was run and passes.",
	} {
		t.Run(name, func(t *testing.T) {
			g, said := guardWithAClosingComment(t, text)
			blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
			if err != nil || blocked || said.Len() != 0 {
				t.Errorf("blocked %v, err %v, said %q; want a pass saying nothing", blocked, err, said.String())
			}
		})
	}
}

// A criterion handed to the Mayor where the criterion names him as its runner is
// left out, as the close-out leaves it out (UnmetCriteriaAfterHandoff).
func TestOpenStepsGuardLetsACriterionHandedToTheMayorEnd(t *testing.T) {
	committed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	w := aStoryWithItsStepsClosed(t)
	if err := w.tracker.SetAcceptance("mw-e.1", "1. One passes.\n2. The Mayor runs mw verify and it passes."); err != nil {
		t.Fatal(err)
	}
	comment := "AC 2 NOT run; handed to the Mayor.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"
	if err := w.tracker.CommentOnStoryAt("mw-e.1", comment, committed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	g := w.guard(&said)
	g.Comments, g.Landing, g.Rigs = w.tracker, guardCommits{at: committed}, map[string]string{"millwright": "/rigs/millwright"}
	blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked {
		t.Errorf("blocked %v, err %v, said %q; want a pass", blocked, err, said.String())
	}
}

// A comment written before the newest commit is not read: the guard names the
// missing comment, as it did (mw-gq6.1679).
func TestOpenStepsGuardReadsOnlyTheCommentAfterTheNewestCommit(t *testing.T) {
	committed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	w := aStoryWithItsStepsClosed(t)
	old := "AC 2 not run.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"
	fresh := "AC 2 holds, run and passed.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory: nothing"
	for _, c := range []struct {
		text string
		at   time.Time
	}{{old, committed.Add(-time.Minute)}, {fresh, committed.Add(time.Minute)}} {
		if err := w.tracker.CommentOnStoryAt("mw-e.1", c.text, c.at); err != nil {
			t.Fatal(err)
		}
	}
	var said strings.Builder
	g := w.guard(&said)
	g.Comments, g.Landing, g.Rigs = w.tracker, guardCommits{at: committed}, map[string]string{"millwright": "/rigs/millwright"}
	blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked {
		t.Errorf("blocked %v, err %v, said %q; want a pass: the comment after the commit says every criterion holds", blocked, err, said.String())
	}
}

// mw-gq6.2058: with the criteria check on, a closing comment that gives a
// criterion no line of its own holds the session back once, naming the
// criterion and its words; a comment with a line for each lets it end at once.
func TestCriteriaGuardHoldsOnceForACriterionWithNoLine(t *testing.T) {
	ctx := context.Background()
	g, said := guardWithAClosingComment(t, "AC 1 met: go test ./... passes.\nAC 2 and AC 3 hold: ran them, both pass.")
	g.Criteria = true
	blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || !blocked {
		t.Fatalf("AC 4 has no line: blocked %v, err %v; want blocked", blocked, err)
	}
	for _, want := range []string{"AC 4: Four passes.", "block 1 of 3", "'AC 3 met: <what you ran and what it printed>'"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the message does not say %q:\n%s", want, said.String())
		}
	}
	for _, not := range []string{"AC 1: One", "AC 2: Two", "AC 3: Three"} {
		if strings.Contains(said.String(), not) {
			t.Errorf("the message names %q, a criterion with a line:\n%s", not, said.String())
		}
	}
	said.Reset()
	blocked, err = g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", true)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("the second end: blocked %v, err %v, said %q; want it let through, the criteria check holds once", blocked, err, said.String())
	}
}

func TestCriteriaGuardLetsACommentWithALineForEachEnd(t *testing.T) {
	for name, text := range map[string]string{
		"one line each":     "AC 1 met: a.\nAC 2 met: b.\nAC 3 met: c.\nAC 4 met: d.",
		"a range":           "AC 1-4 met: make test passes.",
		"a list in bullets": "- **AC 1, 2 and 3** met: go test passes.\n- AC4 holds: make lint is clean.",
		"an allowed reason": "AC 1-3 met: go test passes.\nAC 4 not run: it needs his phone.",
		"a range in words":  "ACs 1 to 4 pass: go test ./... run at the last commit.",
	} {
		t.Run(name, func(t *testing.T) {
			g, said := guardWithAClosingComment(t, text)
			g.Criteria = true
			blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
			if err != nil || blocked || said.Len() != 0 {
				t.Errorf("blocked %v, err %v, said %q; want a pass saying nothing", blocked, err, said.String())
			}
		})
	}
}

// A criterion said not met is held once by the criteria check, which says to
// finish it or ask for a rescope, and then by the unmet check as before, within
// the guard's three blocks in all.
func TestCriteriaGuardThenTheUnmetCheckWithinTheGuardsThreeBlocks(t *testing.T) {
	ctx := context.Background()
	g, said := guardWithAClosingComment(t, "AC 1, 3 and 4 met: go test passes.\nAC 2 not run: the fixture is missing.")
	g.Criteria = true
	for try := 1; try <= application.OpenStepsGuardMaxBlocks; try++ {
		said.Reset()
		blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", try > 1)))
		if err != nil || !blocked {
			t.Fatalf("end %d: blocked %v, err %v; want blocked", try, blocked, err)
		}
		if !strings.Contains(said.String(), "AC 2 not run: the fixture is missing") || !strings.Contains(said.String(), "the story's AC 2: Two passes.") {
			t.Errorf("end %d: the message does not name the sentence and its acceptance line:\n%s", try, said.String())
		}
		if rescope := strings.Contains(said.String(), "ask the Mayor for a rescope in this session"); rescope != (try == 1) {
			t.Errorf("end %d: the rescope advice is said %v, want it on the first end only:\n%s", try, rescope, said.String())
		}
	}
	said.Reset()
	if blocked, err := g.Run(ctx, "mw-e.1", strings.NewReader(guardStdin("sess-1", true))); err != nil || blocked {
		t.Errorf("the fourth end: blocked %v, err %v, said %q; want it let through", blocked, err, said.String())
	}
}

// closeout.criteria_guard = false (Criteria off): a criterion with no line does
// not hold the session, and the open-steps guard still does.
func TestCriteriaGuardOffLeavesTheOpenStepsGuard(t *testing.T) {
	g, said := guardWithAClosingComment(t, "AC 1 met: go test ./... passes.")
	blocked, err := g.Run(context.Background(), "mw-e.1", strings.NewReader(guardStdin("sess-1", false)))
	if err != nil || blocked || said.Len() != 0 {
		t.Errorf("criteria check off: blocked %v, err %v, said %q; want a pass", blocked, err, said.String())
	}
	w := newGuardWorld(t)
	var open strings.Builder
	guard := w.guard(&open)
	if blocked, err := guard.Run(context.Background(), "mw-gq6.1", strings.NewReader(guardStdin("sess-1", false))); err != nil || !blocked {
		t.Errorf("criteria check off and two steps open: blocked %v, err %v; want the open-steps guard to hold", blocked, err)
	}
}
