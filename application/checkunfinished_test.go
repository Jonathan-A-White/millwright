package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A check whose process of its own ended with the record it was started with
// (running, tip '-', no commits) has no verdict: the call prints no 'passed' line,
// which would say "mw next would land it" for 0 commits, and it ends in an error
// (mw-oycjczl, seen by mw-g2cslw4.32).
func TestAGateRecordStillRunningIsNotPrintedAsAPass(t *testing.T) {
	f := newForegroundCheckOnAGateLongerThanTheCall(t, true)
	// The process ends having kept nothing but the record it was started with.
	f.starter.run = func() {}
	_, err := f.check()
	if err == nil {
		t.Fatalf("expected an error for a check that kept no verdict, got none\n%s", f.w.told.String())
	}
	if !strings.Contains(err.Error(), "without keeping a verdict") {
		t.Errorf("expected the error to say no verdict was kept, got %v", err)
	}
	if said := f.w.told.String(); strings.Contains(said, "passed") || strings.Contains(said, "mw next would land it") {
		t.Errorf("expected no passed line for a record still running, got:\n%s", said)
	}
	if log, _ := f.records.ReadRunFile(context.Background(), "mw-x.1", application.CheckLogFileName(1)); strings.Contains(log, "mw next would land it") {
		t.Errorf("expected the kept log not to hold a pass, got %q", log)
	}
}

// onePartGate is a gate of one part whose command passes or fails as told and
// counts its runs.
type onePartGate struct {
	passes bool
	ran    int
}

func (g *onePartGate) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "lint"}}
}

func (g *onePartGate) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	g.ran++
	return application.Checked{Command: command, Passed: g.passes}, nil
}

// aPartCheckWithAddedLines is mw check mw-x.1 --part 1 of a story whose branch
// adds and removes the lines given, with the comments given written on the story.
func aPartCheckWithAddedLines(t *testing.T, gate *onePartGate, added []application.AddedLine, removed []application.RemovedLine, comments ...string) (error, string) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	for _, text := range comments {
		if err := tracker.CommentOnStoryAt("mw-x.1", text, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	_, err := application.Check{
		Tracker: tracker, Landing: &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip},
		Checks: &scriptedChecks{passes: []bool{true}}, AddedLines: someAddedLines{lines: added, removed: removed},
		Parts: gate, Records: &mapRecords{}, Part: 1, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  &out,
	}.Run(context.Background(), "mw-x.1")
	return err, out.String()
}

// mw-gq6.2110: mw-qtu3zvz.317 ran its 11 parts and was refused at the end for
// two marked lines the first report had named at once; a part says it at its start.
func TestAPartOfABranchThatWouldBeRefusedForMarkedLinesWarnsOncePerFileAndLineAndStillRuns(t *testing.T) {
	gate := &onePartGate{passes: true}
	added := []application.AddedLine{
		{Path: "src/handsFree/commands.ts", Number: 20, Text: "// " + markWord + ", the Governor to confirm"},
		{Path: "src/sermons/openWeb.ts", Number: 19, Text: "// " + markWord + ", the Governor to confirm"},
	}
	err, out := aPartCheckWithAddedLines(t, gate, added, nil)
	if err != nil {
		t.Fatalf("expected the part to pass as it did, got %v\n%s", err, out)
	}
	if gate.ran != 1 {
		t.Errorf("expected the part to run once, ran %d times", gate.ran)
	}
	var warns []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "WARN") {
			warns = append(warns, line)
		}
	}
	if len(warns) != 1 {
		t.Fatalf("expected one WARN line, got %q\n%s", warns, out)
	}
	for _, want := range []string{"src/handsFree/commands.ts:20", "src/sermons/openWeb.ts:19", "every part has to run again"} {
		if !strings.Contains(warns[0], want) {
			t.Errorf("expected the WARN line to hold %q, got %q", want, warns[0])
		}
	}
	if warn, ran := strings.Index(out, "WARN"), strings.Index(out, "lint"); ran >= 0 && warn > ran {
		t.Errorf("expected the WARN line before the part's own lines, got:\n%s", out)
	}
}

func TestAFailingPartOfAMarkedBranchStillExitsAsThePartDid(t *testing.T) {
	gate := &onePartGate{passes: false}
	added := []application.AddedLine{theJohnLine()}
	err, out := aPartCheckWithAddedLines(t, gate, added, nil)
	if err == nil {
		t.Fatalf("expected the failing part's error, got none\n%s", out)
	}
	if !strings.Contains(out, "WARN") {
		t.Errorf("expected the WARN line, got:\n%s", out)
	}
}

func TestAPartOfACleanOrAcceptedBranchPrintsNoWarning(t *testing.T) {
	accepted := aClosingCommentWith("Accepted gap: John 3 only; the Mayor files the other chapters.")
	added, removed := theEditedLines()
	for name, c := range map[string]struct {
		added    []application.AddedLine
		removed  []application.RemovedLine
		comments []string
	}{
		"no added lines":       {},
		"a clean line":         {added: []application.AddedLine{{Path: "a.go", Number: 1, Text: "// all read"}}},
		"an edit of a mark":    {added: added, removed: removed},
		"an accepted gap":      {added: []application.AddedLine{theJohnLine()}, comments: []string{accepted}},
		"a mark in a markdown": {added: []application.AddedLine{{Path: "README.md", Number: 1, Text: markWord}}},
	} {
		gate := &onePartGate{passes: true}
		err, out := aPartCheckWithAddedLines(t, gate, c.added, c.removed, c.comments...)
		if err != nil || strings.Contains(out, "WARN") || gate.ran != 1 {
			t.Errorf("%s: expected the part to run with no WARN line, got err %v, ran %d\n%s", name, err, gate.ran, out)
		}
	}
}
