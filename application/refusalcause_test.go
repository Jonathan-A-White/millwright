package application_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1785: a close-out refusal whose kind is its cause (open steps, no
// commits, a turn cap) names the attempt process, with the words 'inferred
// from the refusal kind', so that only a real failure waits for a hand mw cause.

const aTurnCappedResult = `{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":90,` +
	`"duration_ms":600000,"session_id":"s-cap","total_cost_usd":1.5}`

// causeOf reads what the tracker holds of the cause of mw-x.1.
func causeOf(t *testing.T, tracker *apptest.FakeTracker, id string) application.StoryDetail {
	t.Helper()
	detail, err := tracker.ShowStory(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

// reasonConstants is every constant of type Reason that the application
// package declares outside its tests, by name, with its value.
func reasonConstants(t *testing.T) map[string]application.Reason {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]application.Reason{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				if ident, ok := value.Type.(*ast.Ident); !ok || ident.Name != "Reason" {
					continue
				}
				for i, name := range value.Names {
					literal, ok := value.Values[i].(*ast.BasicLit)
					if !ok {
						t.Errorf("%s: its value is not a string literal, so the test cannot tell its kind", name.Name)
						continue
					}
					found[name.Name] = application.Reason(strings.Trim(literal.Value, `"`))
				}
			}
		}
	}
	return found
}

// The kind-to-class table is one map, and every refusal kind is placed in it:
// inferred, named by its own handler, or left for a hand cause.
func TestRefusalCauseInferredTableHoldsEveryKind(t *testing.T) {
	table := application.RefusalCauses()
	constants := reasonConstants(t)
	if len(constants) < 30 {
		t.Fatalf("expected to find the Reason constants, found %d", len(constants))
	}
	placed := map[application.Reason]bool{}
	for name, reason := range constants {
		if _, ok := table[reason]; !ok {
			t.Errorf("%s (%q) is in no place in the kind-to-class table: say whether it is inferred, named by its own handler or left for a hand mw cause", name, reason)
		}
		placed[reason] = true
	}
	for reason := range table {
		if !placed[reason] {
			t.Errorf("the table places %q, which is no Reason constant", reason)
		}
	}
	for _, reason := range []application.Reason{application.ReasonOpenSteps, application.ReasonNoCommits, application.ReasonTurnCap} {
		if got := table[reason]; got != (application.RefusalCause{Class: application.CauseProcess, Inferred: true}) {
			t.Errorf("%s: expected process, inferred, got %+v", reason, got)
		}
	}
	for _, reason := range []application.Reason{application.ReasonTestsFail, application.ReasonMergedTestsFail, application.ReasonUnmetCriterion} {
		if got := table[reason]; got != (application.RefusalCause{}) {
			t.Errorf("%s: expected to be left for a hand cause, got %+v", reason, got)
		}
	}
}

func TestRefusalCauseInferredForNoCommits(t *testing.T) {
	next, tracker, _ := aNextWithNothingToLand(t)

	report, err := next.Run(context.Background(), "mw-x.1")
	if err == nil || report.Reason != application.ReasonNoCommits {
		t.Fatalf("expected a refusal for no-commits, got %v and reason %q", err, report.Reason)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "process" || detail.CauseWhy != "inferred from the refusal kind: no-commits" {
		t.Errorf("expected process, inferred from the refusal kind: no-commits, got %+v", detail)
	}
}

func TestRefusalCauseInferredForOpenSteps(t *testing.T) {
	report, tracker, _ := anOpenStepsStopWith(t, "")
	if report.Reason != application.ReasonOpenSteps {
		t.Fatalf("expected a refusal for open-steps, got %q", report.Reason)
	}
	detail := causeOf(t, tracker, "mw-gq6.9")
	if detail.Cause != "process" || detail.CauseWhy != "inferred from the refusal kind: open-steps" {
		t.Errorf("expected process, inferred from the refusal kind: open-steps, got %+v", detail)
	}
	// The attempt is not named process in attempt_causes, which would stop it
	// counting toward max_attempts: a story that keeps leaving steps open must
	// still use its attempts up.
	if own, _ := application.OwnAttempts(detail); own != 1 {
		t.Errorf("expected the attempt still counted against the story, %d counted", own)
	}
}

func TestRefusalCauseInferredForATurnCap(t *testing.T) {
	next, tracker, _ := aNextWithNothingToLand(t)
	vault := newFakeVault()
	if _, err := vault.PutRunFile(context.Background(), "mw-x.1", "result.json", aTurnCappedResult); err != nil {
		t.Fatal(err)
	}
	next.Vault = vault

	report, err := next.Run(context.Background(), "mw-x.1")
	if err == nil || report.Reason != application.ReasonTurnCap {
		t.Fatalf("expected a refusal for turn-cap, got %v and reason %q", err, report.Reason)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "process" || detail.CauseWhy != "inferred from the refusal kind: turn-cap" {
		t.Errorf("expected process, inferred from the refusal kind: turn-cap, got %+v", detail)
	}
}

// A cause already named for the attempt is kept.
func TestRefusalCauseInferredKeepsACauseAlreadyNamed(t *testing.T) {
	next, tracker, _ := aNextWithNothingToLand(t)
	mustDo(t, tracker.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{
		application.AttemptsField: "1", application.CauseField: "tooling", application.CauseWhyField: "gh was down",
		application.AttemptCausesField: "1:tooling",
	}))

	if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
		t.Fatal("expected a refusal")
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "tooling" || detail.CauseWhy != "gh was down" || detail.AttemptCauses[1] != "tooling" {
		t.Errorf("expected the named cause kept, got %+v", detail)
	}
}

// A hand mw cause after an inferred one replaces it, and mw cause list shows
// the inferred one with its words.
func TestRefusalCauseInferredIsReplacedByAHandCauseAndListed(t *testing.T) {
	next, tracker, _ := aNextWithNothingToLand(t)
	if _, err := next.Run(context.Background(), "mw-x.1"); err == nil {
		t.Fatal("expected a refusal")
	}

	var listed strings.Builder
	list := application.CauseList{Tracker: tracker, Out: &listed}
	if _, err := list.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listed.String(), "mw-x.1") || !strings.Contains(listed.String(), "inferred from the refusal kind: no-commits") {
		t.Errorf("expected mw cause list to show the inferred cause with its words, got %q", listed.String())
	}

	cause := application.Cause{Tracker: tracker, Out: io.Discard}
	if _, err := cause.Run(context.Background(), "mw-x.1", "code", "the session never started the work", ""); err != nil {
		t.Fatal(err)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "code" || detail.CauseWhy != "the session never started the work" || detail.AttemptCauses[1] != "code" {
		t.Errorf("expected the hand cause to replace the inferred one, got %+v", detail)
	}
}

// A refusal of another kind stays without a cause, so mw retry still says so.
func TestRefusalCauseInferredLeavesATestFailureToAHand(t *testing.T) {
	next, tracker, _ := aNextWithNothingToLand(t)
	lands := &fakeRetryLanding{AheadCount: 1}
	next.Worktrees, next.Landing = lands, lands
	next.Checks = &scriptedChecks{passes: []bool{false}}

	report, err := next.Run(context.Background(), "mw-x.1")
	if err == nil || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a refusal for tests-fail, got %v and reason %q", err, report.Reason)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "" || detail.CauseWhy != "" || len(detail.AttemptCauses) != 0 {
		t.Errorf("expected no cause named for a failing test, got %+v", detail)
	}
}
