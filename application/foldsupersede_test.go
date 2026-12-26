package application_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// loggedFoldTracker records the order of the writes a supersede makes.
type loggedFoldTracker struct {
	*apptest.FakeTracker
	log []string
}

func (l *loggedFoldTracker) HoldStory(ctx context.Context, id string) error {
	l.log = append(l.log, "hold "+id)
	return l.FakeTracker.HoldStory(ctx, id)
}

func (l *loggedFoldTracker) ReleaseStory(ctx context.Context, id string) error {
	l.log = append(l.log, "release "+id)
	return l.FakeTracker.ReleaseStory(ctx, id)
}

func (l *loggedFoldTracker) AddBlocker(ctx context.Context, blocked, blocker string) error {
	l.log = append(l.log, "add "+blocked+" "+blocker)
	return l.FakeTracker.AddBlocker(ctx, blocked, blocker)
}

func (l *loggedFoldTracker) RemoveBlocker(ctx context.Context, blocked, blocker string) error {
	l.log = append(l.log, "remove "+blocked+" "+blocker)
	return l.FakeTracker.RemoveBlocker(ctx, blocked, blocker)
}

func (l *loggedFoldTracker) SupersedeStory(ctx context.Context, id, with string) error {
	l.log = append(l.log, "supersede "+id+" "+with)
	return l.FakeTracker.SupersedeStory(ctx, id, with)
}

// supersedeTracker is a rig lampas with the fold mw-f carrying six bugs: b.1 and
// b.2 are eligible (b.2 has an outside story d.1 waiting on it, and b.1 waits on
// the fold as the fold rule makes it), b.3 is running, b.4 is closed, b.5 is
// missing from the fold's acceptance criteria, and b.6 has b.1 waiting on it.
func supersedeTracker(t *testing.T) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelSonnet, Effort: domain.EffortHigh, Host: "laptop", Formula: "tdd-feature"})
	add := func(id, title string) {
		tracker.AddStory("mw-e", domain.Story{ID: id, Title: title})
	}
	add("mw-f", "[bug] lampas: Lampas fold: Talk")
	for i := 1; i <= 6; i++ {
		add(fmt.Sprintf("mw-b.%d", i), fmt.Sprintf("[bug] lampas: Talk: fault %d", i))
	}
	add("mw-d.1", "Lampas: a story that waits on b.2")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tracker.SetDescription("mw-f", "Folded bugs (each keeps its own check):\n\n"+
		"• mw-b.1: [bug] lampas: Talk: fault 1\n• mw-b.2: [bug] lampas: Talk: fault 2\n• mw-b.3: [bug] lampas: Talk: fault 3\n"+
		"• mw-b.4: [bug] lampas: Talk: fault 4\n• mw-b.5: [bug] lampas: Talk: fault 5\n• mw-b.6: [bug] lampas: Talk: fault 6\n\n"+
		"Folded on the Governor's word."))
	must(tracker.SetAcceptance("mw-f", "1. Each folded bug's own check passes:\n• mw-b.1: npx vitest run a\n• mw-b.2: npx vitest run b\n"+
		"• mw-b.3: npx vitest run c\n• mw-b.4: npx vitest run d\n• mw-b.6: npx vitest run f\n"))
	must(tracker.SetStatus("mw-b.3", apptest.StatusInProgress))
	must(tracker.SetStatus("mw-b.4", apptest.StatusClosed))
	tracker.Needs("mw-b.1", "mw-f", "mw-b.6")
	tracker.Needs("mw-b.2", "mw-f")
	tracker.Needs("mw-d.1", "mw-b.2")
	return tracker
}

func runSupersede(t *testing.T, tracker application.FoldWriter, dry bool) (application.FoldSupersedeReport, string) {
	t.Helper()
	var out bytes.Buffer
	report, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", DryRun: dry, Out: &out}.Run(context.Background())
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return report, out.String()
}

func lineWith(out, needle string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

func status(t *testing.T, tracker *apptest.FakeTracker, id string) string {
	t.Helper()
	d, err := tracker.ShowStory(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Status
}

func TestFoldSupersedeClosesTheEligibleBugsAndMovesTheirDependents(t *testing.T) {
	tracker := supersedeTracker(t)
	_, out := runSupersede(t, tracker, false)
	for _, id := range []string{"mw-b.1", "mw-b.2", "mw-b.6"} {
		if status(t, tracker, id) != apptest.StatusClosed || tracker.SupersededBy(id) != "mw-f" {
			t.Errorf("%s is not closed as superseded by the fold (status %s, by %q)\n%s", id, status(t, tracker, id), tracker.SupersededBy(id), out)
		}
	}
	for id, want := range map[string]string{"mw-b.3": apptest.StatusInProgress, "mw-b.4": apptest.StatusClosed, "mw-b.5": apptest.StatusOpen} {
		if got := status(t, tracker, id); got != want {
			t.Errorf("%s changed: status %s, want %s", id, got, want)
		}
		if tracker.SupersededBy(id) != "" {
			t.Errorf("%s was superseded", id)
		}
	}
	d, _ := tracker.ShowStory(context.Background(), "mw-d.1")
	if d.Status != apptest.StatusOpen {
		t.Errorf("the dependent was left %s, want it put back to open", d.Status)
	}
	all, _ := tracker.StoriesSince(context.Background(), time.Time{})
	for _, s := range all {
		if s.Story.ID == "mw-d.1" && strings.Join(s.Needs, ",") != "mw-b.2,mw-f" {
			t.Errorf("the dependent waits on %v, want mw-b.2 and mw-f", s.Needs)
		}
	}
	for needle, want := range map[string]string{"mw-b.3": "in progress", "mw-b.4": "already closed", "mw-b.5": "not in the fold's acceptance criteria"} {
		if line := lineWith(out, needle); !strings.Contains(line, want) {
			t.Errorf("the line for %s lacks %q: %q\n%s", needle, want, line, out)
		}
	}
	if line := lineWith(out, "mw-b.2"); !strings.Contains(line, "mw-d.1") {
		t.Errorf("the line for mw-b.2 does not name the dependent it moved: %q", line)
	}
	if line := lineWith(out, "mw-b.1"); strings.Contains(line, "mw-b.6") {
		t.Errorf("a bug of the same fold waiting on b.6 is moved, nothing to say: %q", line)
	}
}

func TestFoldSupersedeHoldsAnOpenDependentWhileItMovesIt(t *testing.T) {
	tracker := &loggedFoldTracker{FakeTracker: supersedeTracker(t)}
	runSupersede(t, tracker, false)
	log := strings.Join(tracker.log, "|")
	if !strings.Contains(log, "hold mw-d.1|add mw-d.1 mw-f|release mw-d.1") {
		t.Errorf("the dependent is not held around the move: %s", log)
	}
	// a bug that already waits on the fold has the link removed before it is superseded
	if !strings.Contains(log, "remove mw-b.2 mw-f|supersede mw-b.2 mw-f") {
		t.Errorf("the link to the fold is not removed before the supersede: %s", log)
	}
}

func TestFoldSupersedeMovesABugOfAnotherFoldAsItsFoldWaiting(t *testing.T) {
	tracker := supersedeTracker(t)
	tracker.AddStory("mw-e", domain.Story{ID: "mw-g", Title: "[bug] lampas: Lampas fold: Settings"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-c.1", Title: "[bug] lampas: Settings: fault"})
	if err := tracker.SetDescription("mw-g", "Folded bugs:\n\n• mw-c.1: [bug] lampas: Settings: fault\n"); err != nil {
		t.Fatal(err)
	}
	tracker.Needs("mw-c.1", "mw-g", "mw-b.2")
	_, out := runSupersede(t, tracker, false)
	all, _ := tracker.StoriesSince(context.Background(), time.Time{})
	needs := map[string][]string{}
	for _, s := range all {
		needs[s.Story.ID] = s.Needs
	}
	if strings.Join(needs["mw-g"], ",") != "mw-f" {
		t.Errorf("the other fold waits on %v, want mw-f\n%s", needs["mw-g"], out)
	}
	if strings.Join(needs["mw-c.1"], ",") != "mw-g,mw-b.2" {
		t.Errorf("a bug of another fold was moved itself: %v", needs["mw-c.1"])
	}
}

func TestFoldSupersedeLeavesOutAnEdgeThatWouldMakeACycle(t *testing.T) {
	tracker := supersedeTracker(t)
	tracker.Needs("mw-f", "mw-d.1")
	_, out := runSupersede(t, tracker, false)
	if status(t, tracker, "mw-b.2") != apptest.StatusClosed {
		t.Errorf("the bug is not superseded for want of one edge\n%s", out)
	}
	all, _ := tracker.StoriesSince(context.Background(), time.Time{})
	for _, s := range all {
		if s.Story.ID == "mw-d.1" && strings.Contains(strings.Join(s.Needs, ","), "mw-f") {
			t.Errorf("the edge was forced: %v", s.Needs)
		}
	}
	if line := lineWith(out, "mw-b.2"); !strings.Contains(line, "cycle") || !strings.Contains(line, "mw-d.1") {
		t.Errorf("the line does not say the edge was left out: %q", line)
	}
}

func TestFoldSupersedeDryRunWritesNothingAndPrintsThePlan(t *testing.T) {
	tracker := supersedeTracker(t)
	before := tracker.Writes()
	_, dryOut := runSupersede(t, tracker, true)
	if tracker.Writes() != before {
		t.Errorf("a dry run wrote %d times", tracker.Writes()-before)
	}
	for _, id := range []string{"mw-b.1", "mw-b.2", "mw-b.6"} {
		if status(t, tracker, id) != apptest.StatusOpen {
			t.Errorf("%s was changed by a dry run", id)
		}
	}
	_, realOut := runSupersede(t, supersedeTracker(t), false)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, "would be superseded", "superseded")
		s = strings.ReplaceAll(s, "would move", "moved")
		if strings.HasPrefix(s, "dry run:") {
			_, s, _ = strings.Cut(s, "\n")
		}
		return s
	}
	if norm(dryOut) != norm(realOut) {
		t.Errorf("the dry run does not print the same plan:\n--- dry\n%s\n--- real\n%s", dryOut, realOut)
	}
	if !strings.Contains(dryOut, "would be superseded") {
		t.Errorf("a dry run does not say it would: %s", dryOut)
	}
}

func TestFoldSupersedeNeedsAFoldWithFoldedBugs(t *testing.T) {
	tracker := supersedeTracker(t)
	if err := tracker.SetDescription("mw-f", "nothing folded here"); err != nil {
		t.Fatal(err)
	}
	_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &bytes.Buffer{}}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Folded bugs") {
		t.Errorf("expected a refusal naming Folded bugs, got %v", err)
	}
}

// A refusal says what to write to pass it (mw-gq6.1853).
func TestFoldSupersedeNamesTheBulletShapeWhenItReadsNoList(t *testing.T) {
	for name, description := range map[string]string{
		"no heading":              "nothing folded here",
		"a heading and no bullet": "Folded bugs:\n\nmw-b.1 and mw-b.2 are folded\n",
	} {
		tracker := supersedeTracker(t)
		if err := tracker.SetDescription("mw-f", description); err != nil {
			t.Fatal(err)
		}
		_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &bytes.Buffer{}}.Run(context.Background())
		if err == nil {
			t.Fatalf("%s: expected a refusal", name)
		}
		for _, want := range []string{"Folded bugs", "• <id>: <text>", "acceptance criteria"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal does not say %q: %v", name, want, err)
			}
		}
	}
}

func TestFoldSupersedeRefusalsSayWhatToWrite(t *testing.T) {
	// no such story
	_, err := application.FoldSupersede{Tracker: supersedeTracker(t), Fold: "mw-nope", Out: &bytes.Buffer{}}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Folded bugs") {
		t.Errorf("the refusal for no such story does not say which story to give: %v", err)
	}
	// closed and not landed
	_, err = application.FoldSupersede{Tracker: aLandedFold(t), Fold: "mw-f", Out: &bytes.Buffer{}}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "once it has landed") {
		t.Errorf("the refusal for a fold not landed does not say what to do: %v", err)
	}
	// an id not in the acceptance criteria, and one not found
	tracker := supersedeTracker(t)
	if err := tracker.SetDescription("mw-f", "Folded bugs:\n\n• mw-b.5: five\n• mw-zz: gone\n"); err != nil {
		t.Fatal(err)
	}
	_, out := runSupersede(t, tracker, false)
	if line := lineWith(out, "mw-b.5"); !strings.Contains(line, "name mw-b.5 in the fold's acceptance criteria") {
		t.Errorf("the line for a bug not in the acceptance does not say what to write: %q", line)
	}
	if line := lineWith(out, "mw-zz"); !strings.Contains(line, "no story has this id") {
		t.Errorf("the line for a bug not found does not say what is wrong: %q", line)
	}
}

func TestFoldRuleSaysTheBugIsClosedAsSuperseded(t *testing.T) {
	if !strings.Contains(application.FoldRule, "copied into the fold's acceptance criteria") || !strings.Contains(application.FoldRule, "superseded by the fold") {
		t.Errorf("the fold rule is out of date: %q", application.FoldRule)
	}
}

// aLandedFold is a fold that has landed and closed (mw-gq6.1797): mw-f carries
// three bugs: l.1 is held, l.2 is open with the story l.d waiting on it, and l.3
// was closed already.
func aLandedFold(t *testing.T) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelSonnet, Effort: domain.EffortHigh, Host: "laptop", Formula: "tdd-feature"})
	for _, id := range []string{"mw-f", "mw-l.1", "mw-l.2", "mw-l.3", "mw-l.d"} {
		tracker.AddStory("mw-e", domain.Story{ID: id, Title: "[bug] lampas: " + id})
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tracker.SetDescription("mw-f", "Folded bugs:\n\n• mw-l.1: one\n• mw-l.2: two\n• mw-l.3: three\n"))
	must(tracker.SetAcceptance("mw-f", "1. Each folded bug's own check passes:\n• mw-l.1: a\n• mw-l.2: b\n• mw-l.3: c\n"))
	must(tracker.SetStatus("mw-l.1", apptest.StatusDeferred))
	must(tracker.SetStatus("mw-l.3", apptest.StatusClosed))
	tracker.Needs("mw-l.d", "mw-l.2")
	must(tracker.SetStatus("mw-f", apptest.StatusClosed))
	return tracker
}

func TestFoldSupersedeAcceptsAFoldThatLandedAndClosed(t *testing.T) {
	tracker := &loggedFoldTracker{FakeTracker: aLandedFold(t)}
	if err := tracker.SetStoryState(context.Background(), "mw-f", application.RunState, application.RunLanded, "landed"); err != nil {
		t.Fatal(err)
	}
	_, out := runSupersede(t, tracker, false)
	for _, id := range []string{"mw-l.1", "mw-l.2"} {
		if status(t, tracker.FakeTracker, id) != apptest.StatusClosed || tracker.SupersededBy(id) != "mw-f" {
			t.Errorf("%s is not closed as superseded by the fold\n%s", id, out)
		}
	}
	if tracker.SupersededBy("mw-l.3") != "" {
		t.Errorf("a bug closed already was superseded")
	}
	if line := lineWith(out, "mw-l.3"); !strings.Contains(line, "already closed") {
		t.Errorf("the closed bug is not said to be left alone: %q\n%s", line, out)
	}
	for _, entry := range tracker.log {
		if strings.HasPrefix(entry, "add ") {
			t.Errorf("an edge was moved onto the closed fold: %s", entry)
		}
	}
	all, _ := tracker.StoriesSince(context.Background(), time.Time{})
	for _, s := range all {
		if s.Story.ID == "mw-l.d" && strings.Contains(strings.Join(s.Needs, ","), "mw-f") {
			t.Errorf("the waiting story was moved onto the closed fold: %v", s.Needs)
		}
	}
}

func TestFoldSupersedeRefusesAClosedFoldThatDidNotLand(t *testing.T) {
	tracker := aLandedFold(t)
	var out bytes.Buffer
	_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not landed") {
		t.Fatalf("expected a refusal saying the fold did not land, got %v", err)
	}
	if status(t, tracker, "mw-l.2") == apptest.StatusClosed {
		t.Errorf("a bug was superseded by a fold that did not land")
	}
}

// flakyFoldTracker fails the first fault tries of a wait on the fold with the
// message fault, as bd does when its cycle check times out, then writes.
type flakyFoldTracker struct {
	*apptest.FakeTracker
	fault string
	left  int
	tries int
}

func (f *flakyFoldTracker) AddBlocker(ctx context.Context, blocked, blocker string) error {
	if blocked == "mw-d.1" && blocker == "mw-f" {
		f.tries++
		if f.left > 0 {
			f.left--
			return fmt.Errorf("%s", f.fault)
		}
	}
	return f.FakeTracker.AddBlocker(ctx, blocked, blocker)
}

func TestFoldSupersedeRetriesPassingFault(t *testing.T) {
	tracker := &flakyFoldTracker{FakeTracker: supersedeTracker(t), fault: "dolt: i/o timeout", left: 1}
	pauses := 0
	var out bytes.Buffer
	report, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out,
		Pause: func(context.Context, time.Duration) error { pauses++; return nil }}.Run(context.Background())
	if err != nil {
		t.Fatalf("a passing fault stopped the supersede: %v\n%s", err, out.String())
	}
	if tracker.tries != 2 || pauses != 1 {
		t.Errorf("tries %d, pauses %d, want 2 and 1\n%s", tracker.tries, pauses, out.String())
	}
	var moved []string
	for _, bug := range report.Bugs {
		if bug.ID == "mw-b.2" {
			moved = bug.Moved
		}
	}
	if len(moved) != 1 || moved[0] != "mw-d.1" {
		t.Errorf("mw-d.1 was not moved to the fold: %v\n%s", moved, out.String())
	}
	if status(t, tracker.FakeTracker, "mw-b.2") != apptest.StatusClosed {
		t.Errorf("mw-b.2 was not superseded\n%s", out.String())
	}
}

func TestFoldSupersedeStopsOnAPassingFaultThatLastsAndNamesIt(t *testing.T) {
	// the fault holds the word cycle, as bd's cycle check failure does; it is not a cycle
	tracker := &flakyFoldTracker{FakeTracker: supersedeTracker(t), fault: "failed to check for dependency cycle: invalid connection", left: 100}
	var out bytes.Buffer
	_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out,
		Pause: func(context.Context, time.Duration) error { return nil }}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid connection") {
		t.Fatalf("a lasting passing fault was not an error: %v\n%s", err, out.String())
	}
	if tracker.tries != application.WaitTries {
		t.Errorf("tries %d, want %d", tracker.tries, application.WaitTries)
	}
	if status(t, tracker.FakeTracker, "mw-b.2") == apptest.StatusClosed {
		t.Errorf("mw-b.2 was superseded with its dependent's wait unmoved")
	}
}

// mw-gq6.2036: the move of a wait held an open dependent and released it back,
// which opened a story a running batch (batch 730) holds under that batch. Such a
// dependent is left as it is, its wait is not moved, and the batch is named.
func TestFoldDoesNotHoldAStoryARunningBatchHolds(t *testing.T) {
	ctx := context.Background()
	tracker := &loggedFoldTracker{FakeTracker: supersedeTracker(t)}
	if err := tracker.SetStoryState(ctx, "mw-d.1", application.RunState, application.RunQueued, "queued for batch landing"); err != nil {
		t.Fatal(err)
	}
	takenByBatch730(t, tracker.FakeTracker, "mw-d.1", batchTakenAt.Add(4*time.Minute))
	before, err := tracker.ShowStory(ctx, "mw-d.1")
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	report, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out, Now: func() time.Time { return batchTakenAt }}.Run(ctx)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, entry := range tracker.log {
		if strings.Contains(entry, "mw-d.1") {
			t.Errorf("expected no write to the story a batch holds, got %q (log %v)", entry, tracker.log)
		}
	}
	after, err := tracker.ShowStory(ctx, "mw-d.1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != before.Status || strings.Join(after.Labels, ",") != strings.Join(before.Labels, ",") {
		t.Errorf("expected the story unchanged, was %+v now %+v", before, after)
	}
	line := lineWith(out.String(), "mw-b.2")
	if !strings.Contains(line, "batch 730") || !strings.Contains(line, "mw-d.1") {
		t.Errorf("expected the line for mw-b.2 to name mw-d.1 and batch 730, got %q", line)
	}
	for _, bug := range report.Bugs {
		if bug.ID == "mw-b.2" && (len(bug.Moved) != 0 || len(bug.HeldByBatch) != 1) {
			t.Errorf("expected mw-b.2 to move nothing and name the batch's story, got %+v", bug)
		}
	}
	if tracker.SupersededBy("mw-b.2") != "mw-f" {
		t.Errorf("expected mw-b.2 still superseded by the fold")
	}
}

// depAddFailure is what Gateway.AddBlocker gives back when bd dep add says said
// (mw-gq6.1964): the command named in it holds the word cycle itself.
func depAddFailure(said string) string {
	return "adding mw-f as a blocker of mw-d.1: bd dep add --file /tmp/mw-dep-1.jsonl --no-cycle-check: exit status 1: Error: " + said
}

func TestFoldSupersedeReadsEachWordingOfARefusedCycleAsACycle(t *testing.T) {
	for _, said := range []string{
		"dependency cycle would be created: C → A → B → C (no edges added; run 'bd dep cycles' for analysis)",
		"adding dependency would create a cycle",
	} {
		tracker := &flakyFoldTracker{FakeTracker: supersedeTracker(t), fault: depAddFailure(said), left: 100}
		var out bytes.Buffer
		_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out,
			Pause: func(context.Context, time.Duration) error {
				t.Errorf("a refused cycle was waited on: %s", said)
				return nil
			}}.Run(context.Background())
		if err != nil {
			t.Fatalf("%q was not read as a cycle: %v\n%s", said, err, out.String())
		}
		if tracker.tries != 1 {
			t.Errorf("%q: tries %d, want 1", said, tracker.tries)
		}
		if line := lineWith(out.String(), "mw-b.2"); !strings.Contains(line, "cycle") || !strings.Contains(line, "mw-d.1") {
			t.Errorf("%q: the line does not say the edge was left out: %q", said, line)
		}
	}
}

func TestFoldSupersedeDoesNotReadTheNoCycleCheckFlagAsACycle(t *testing.T) {
	tracker := &flakyFoldTracker{FakeTracker: supersedeTracker(t),
		fault: depAddFailure("bulk dependency validation failed: line 1: cannot add dependency: mw-d.1 is already a child of mw-f"), left: 100}
	_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f",
		Pause: func(context.Context, time.Duration) error { return nil }}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "already a child") {
		t.Fatalf("expected the refusal as an error, got %v", err)
	}
	if status(t, tracker.FakeTracker, "mw-b.2") == apptest.StatusClosed {
		t.Errorf("mw-b.2 was superseded with its dependent's wait unmoved")
	}
}

func TestFoldSupersedeRetriesAPassingFaultOfTheFileForm(t *testing.T) {
	for _, said := range []string{"invalid connection", "read tcp 10.0.0.2:3307: i/o timeout"} {
		tracker := &flakyFoldTracker{FakeTracker: supersedeTracker(t), fault: depAddFailure("final cycle check failed (no edges added): " + said), left: 2}
		var out bytes.Buffer
		_, err := application.FoldSupersede{Tracker: tracker, Fold: "mw-f", Out: &out,
			Pause: func(context.Context, time.Duration) error { return nil }}.Run(context.Background())
		if err != nil {
			t.Fatalf("%q: a passing fault stopped the supersede: %v\n%s", said, err, out.String())
		}
		if tracker.tries != 3 {
			t.Errorf("%q: tries %d, want 3", said, tracker.tries)
		}
	}
}

// noReadOfAllStories fails the test on any read of every story, closed ones
// too: on a loaded host that read times out (mw-gq6.2261).
type noReadOfAllStories struct {
	*apptest.FakeTracker
	t *testing.T
}

func (n noReadOfAllStories) StoriesSince(context.Context, time.Time) ([]application.StoryDetail, error) {
	n.t.Error("mw fold supersede read every story, closed ones too")
	return nil, fmt.Errorf("bd list --all: read tcp 127.0.0.1:3307: i/o timeout")
}

// mw-gq6.2261: `mw fold supersede` of one bug failed twice, about 30 s each,
// reading every bead the factory ever had.
func TestFoldSupersedeReadsNoClosedStories(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelSonnet, Effort: domain.EffortHigh, Host: "laptop", Formula: "tdd-feature"})
	for _, id := range []string{"mw-f", "mw-b.1", "mw-b.2", "mw-w.open", "mw-w.held", "mw-w.run", "mw-w.shut", "mw-g", "mw-c.1"} {
		tracker.AddStory("mw-e", domain.Story{ID: id, Title: "[bug] lampas: " + id})
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tracker.SetDescription("mw-f", "Folded bugs:\n\n• mw-b.1: one\n• mw-b.2: two\n"))
	must(tracker.SetAcceptance("mw-f", "1. Each folded bug's own check passes:\n• mw-b.1: a\n• mw-b.2: b\n"))
	must(tracker.SetDescription("mw-g", "Folded bugs:\n\n• mw-c.1: three\n"))
	must(tracker.SetStatus("mw-w.held", apptest.StatusDeferred))
	must(tracker.SetStatus("mw-w.run", apptest.StatusInProgress))
	must(tracker.SetStatus("mw-w.shut", apptest.StatusClosed))
	tracker.Needs("mw-w.open", "mw-b.1")
	tracker.Needs("mw-w.held", "mw-b.1")
	tracker.Needs("mw-w.run", "mw-b.2")
	tracker.Needs("mw-w.shut", "mw-b.2")
	tracker.Needs("mw-c.1", "mw-g", "mw-b.2")

	_, out := runSupersede(t, noReadOfAllStories{FakeTracker: tracker, t: t}, false)

	for _, id := range []string{"mw-b.1", "mw-b.2"} {
		if status(t, tracker, id) != apptest.StatusClosed || tracker.SupersededBy(id) != "mw-f" {
			t.Errorf("%s is not closed as superseded by the fold\n%s", id, out)
		}
	}
	all, err := tracker.StoriesSince(ctx, time.Time{})
	must(err)
	needs := map[string]string{}
	for _, s := range all {
		needs[s.Story.ID] = strings.Join(s.Needs, ",")
	}
	for id, want := range map[string]string{
		"mw-w.open": "mw-b.1,mw-f",
		"mw-w.held": "mw-b.1,mw-f",
		"mw-w.run":  "mw-b.2,mw-f",
		"mw-w.shut": "mw-b.2",
		"mw-g":      "mw-f",
		"mw-c.1":    "mw-g,mw-b.2",
	} {
		if needs[id] != want {
			t.Errorf("%s waits on %q, want %q\n%s", id, needs[id], want, out)
		}
	}
	for id, want := range map[string]string{"mw-w.open": apptest.StatusOpen, "mw-w.held": apptest.StatusDeferred, "mw-w.run": apptest.StatusInProgress} {
		if got := status(t, tracker, id); got != want {
			t.Errorf("%s was left %s, want %s", id, got, want)
		}
	}
}

// A folded bug waits on its fold, as the fold rule makes it, and the fold has
// landed and closed: the link is still taken away before the supersede, for bd
// holds one link between two beads (mw-gq6.2261).
func TestFoldSupersedeTakesABugsWaitOnALandedFoldAway(t *testing.T) {
	tracker := &loggedFoldTracker{FakeTracker: aLandedFold(t)}
	tracker.Needs("mw-l.2", "mw-f")
	if err := tracker.SetStoryState(context.Background(), "mw-f", application.RunState, application.RunLanded, "landed"); err != nil {
		t.Fatal(err)
	}
	_, out := runSupersede(t, tracker, false)
	if log := strings.Join(tracker.log, "|"); !strings.Contains(log, "remove mw-l.2 mw-f|supersede mw-l.2 mw-f") {
		t.Errorf("the link to the landed fold is not removed before the supersede: %s\n%s", log, out)
	}
}
