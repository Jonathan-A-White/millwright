package application_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	// mw-gq6.1969: the kinds that name their own cause, by class.
	for class, reasons := range map[string][]application.Reason{
		application.CauseTooling: {application.ReasonGateWait, application.ReasonMergeSlot, application.ReasonHostBusy, application.ReasonUnreachable, application.ReasonLoginExpired},
		application.CauseProcess: {application.ReasonOpenSteps, application.ReasonNoClosingComment, application.ReasonUnmetCriterion},
	} {
		for _, reason := range reasons {
			if got := table[reason].Class; got != class {
				t.Errorf("%s: expected the class %s, got %q", reason, class, got)
			}
		}
	}
	// Every kind is named, by class or by its rerun: none is left for a hand.
	for reason, kind := range table {
		if kind.Class == "" && !kind.ByRerun {
			t.Errorf("%s has no class and is not named by its rerun, so its refusal is written with its cause unset", reason)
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
	if detail.RefusalCauses[1] != "process" || detail.AttemptCauses[1] != "" {
		t.Errorf("expected refusal_causes 1:process and no attempt cause, got %v and %v", detail.RefusalCauses, detail.AttemptCauses)
	}
}

// mw-gq6.2160: the comment on a usage-limit stop says the attempt is not
// counted, so its sentence on the cause does not say it still counts; a turn
// cap's still does.
func TestRefusalCauseInferredSaysNothingOfTheCountForAUsageLimit(t *testing.T) {
	const counts = "the attempt still counts"
	const aUsageLimitedResult = `{"type":"result","subtype":"success","is_error":true,"num_turns":3,` +
		`"duration_ms":600000,"result":"You've hit your weekly limit · resets Oct 25, 9am (Europe/London)"}`
	for _, tc := range []struct {
		result string
		reason application.Reason
		counts bool
	}{
		{aUsageLimitedResult, application.ReasonUsageLimit, false},
		{aTurnCappedResult, application.ReasonTurnCap, true},
	} {
		next, tracker, _ := aNextWithNothingToLand(t)
		vault := newFakeVault()
		if _, err := vault.PutRunFile(context.Background(), "mw-x.1", "result.json", tc.result); err != nil {
			t.Fatal(err)
		}
		next.Vault = vault

		report, _ := next.Run(context.Background(), "mw-x.1")
		if report.Reason != tc.reason {
			t.Fatalf("expected a refusal for %s, got %q: %s", tc.reason, report.Reason, report.Why)
		}
		comment := strings.Join(tracker.Comments("mw-x.1"), "\n")
		if !strings.Contains(comment, "from the refusal kind ("+string(tc.reason)+")") {
			t.Errorf("%s: expected the comment to say the cause named, got %q", tc.reason, comment)
		}
		if got := strings.Contains(comment, counts); got != tc.counts {
			t.Errorf("%s: expected %q in the comment to be %v, got %q", tc.reason, counts, tc.counts, comment)
		}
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

// mw-gq6.1969: tests-fail is named test when the tests, run again at the same
// commit, passed, and code when they did not.
func TestRefusalCauseTestsFailByRerun(t *testing.T) {
	for _, reason := range []application.Reason{application.ReasonTestsFail, application.ReasonMergedTestsFail} {
		if got := application.RefusalClass(reason, true); got != application.CauseTest {
			t.Errorf("%s with a rerun that passed: expected test, got %q", reason, got)
		}
		if got := application.RefusalClass(reason, false); got != application.OwnCause {
			t.Errorf("%s with a rerun that failed: expected code, got %q", reason, got)
		}
	}
	if got := application.RefusalClass(application.ReasonOpenSteps, true); got != application.CauseProcess {
		t.Errorf("a kind not named by its rerun keeps its class, got %q", got)
	}

	// A refusal for a failing test, with no run that passed again, is code.
	next, tracker, _ := aNextWithNothingToLand(t)
	lands := &fakeRetryLanding{AheadCount: 1}
	next.Worktrees, next.Landing = lands, lands
	next.Checks = &scriptedChecks{passes: []bool{false}}

	report, err := next.Run(context.Background(), "mw-x.1")
	if err == nil || report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a refusal for tests-fail, got %v and reason %q", err, report.Reason)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != "code" || detail.CauseWhy != "inferred from the refusal kind: tests-fail" {
		t.Errorf("expected code, inferred from the refusal kind: tests-fail, got %q (%q)", detail.Cause, detail.CauseWhy)
	}
}

// mw-gq6.1969: the landing (mw land's merge, the push) refuses with its cause on
// the story and its line in the ledger.
func TestLandWritesTheCauseOnARefusalLine(t *testing.T) {
	ctx := context.Background()
	id := "mw-x.7"
	next := aCloseOutOn("laptop", id, aSlot{}, aCrossSlotOn(apptest.NewFakeTracker(), "laptop", new(atomic.Int32)), &aLandingConflictedIn{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}})
	next.Runner = nil

	report, _ := next.Run(ctx, id)
	if report.Reason != application.ReasonMergeConflict {
		t.Fatalf("expected a merge conflict, got %+v", report)
	}
	detail := causeOf(t, next.Tracker.(*apptest.FakeTracker), id)
	if detail.Cause != application.OwnCause || detail.CauseWhy != application.InferredCausePrefix+"merge-conflict" {
		t.Errorf("expected code, inferred from the refusal kind: merge-conflict, got %q (%q)", detail.Cause, detail.CauseWhy)
	}
	lines, _ := next.Vault.ReadLedger(ctx, next.Seat)
	var written bool
	for _, line := range lines {
		written = written || strings.Contains(line, "not landed (merge-conflict)")
	}
	if !written {
		t.Errorf("expected the refusal line in the ledger, got %q", lines)
	}
}
