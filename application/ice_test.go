package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

var iceNow = time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)

// iceFixture is an epic with an open story and a held one.
func iceFixture(t *testing.T) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-i", domain.Path{})
	for _, id := range []string{"mw-i.1", "mw-i.2", "mw-i.3"} {
		tracker.AddStory("mw-i", domain.Story{ID: id, Title: "Story " + id})
	}
	mustDo(t, tracker.SetStatus("mw-i.2", apptest.StatusDeferred))
	mustDo(t, tracker.SetStatus("mw-i.3", apptest.StatusDeferred))
	return tracker
}

func ice(t *testing.T, tracker *apptest.FakeTracker, id, reason string) error {
	t.Helper()
	return application.Ice{Tracker: tracker, Notes: tracker, Now: func() time.Time { return iceNow }}.Run(context.Background(), id, reason)
}

func thaw(t *testing.T, tracker *apptest.FakeTracker, id string, priority *int) error {
	t.Helper()
	return application.Thaw{Tracker: tracker, Notes: tracker, Now: func() time.Time { return iceNow }}.Run(context.Background(), id, priority)
}

func TestIceLabelsHoldsAndCommentsInOneWord(t *testing.T) {
	tracker := iceFixture(t)
	if err := ice(t, tracker, "mw-i.1", "waiting on the new rig"); err != nil {
		t.Fatalf("icing: %v", err)
	}

	d, err := tracker.ShowStory(context.Background(), "mw-i.1")
	mustDo(t, err)
	if !slices.Contains(d.Labels, application.LabelIcebox) {
		t.Errorf("expected the label %q, got %v", application.LabelIcebox, d.Labels)
	}
	if d.Priority != 4 {
		t.Errorf("expected priority 4, got %d", d.Priority)
	}
	if d.Status != apptest.StatusDeferred {
		t.Errorf("expected the bead held, got %s", d.Status)
	}
	if got := tracker.Comments("mw-i.1"); len(got) != 1 || got[0] != "HELD: Iced: waiting on the new rig" {
		t.Errorf("expected the one comment 'HELD: Iced: waiting on the new rig', got %v", got)
	}
}

func TestIceNeedsAReasonAndAnUnclaimedBead(t *testing.T) {
	tracker := iceFixture(t)
	if err := ice(t, tracker, "mw-i.1", "  "); err == nil {
		t.Error("expected icing without a reason to be refused")
	}
	mustDo(t, tracker.ClaimAs("mw-i.1", "mw@laptop", iceNow))
	if err := ice(t, tracker, "mw-i.1", "later"); err == nil || !strings.Contains(err.Error(), "claimed") {
		t.Errorf("expected a claimed bead to be refused, got %v", err)
	}
	mustDo(t, tracker.SetStatus("mw-i.3", apptest.StatusClosed))
	if err := ice(t, tracker, "mw-i.3", "later"); err == nil {
		t.Error("expected a closed bead to be refused")
	}
	d, err := tracker.ShowStory(context.Background(), "mw-i.3")
	mustDo(t, err)
	if slices.Contains(d.Labels, application.LabelIcebox) || len(tracker.Comments("mw-i.3")) != 0 {
		t.Error("expected a refused ice to write nothing")
	}
}

func TestThawReversesTheLabelAndPriorityAndLeavesTheBeadHeld(t *testing.T) {
	tracker := iceFixture(t)
	mustDo(t, ice(t, tracker, "mw-i.1", "later"))
	mustDo(t, thaw(t, tracker, "mw-i.1", nil))

	d, err := tracker.ShowStory(context.Background(), "mw-i.1")
	mustDo(t, err)
	if slices.Contains(d.Labels, application.LabelIcebox) {
		t.Errorf("expected the label gone, got %v", d.Labels)
	}
	if d.Priority != 3 {
		t.Errorf("expected the default thaw priority 3, got %d", d.Priority)
	}
	if d.Status != apptest.StatusDeferred {
		t.Errorf("expected the bead still held, got %s", d.Status)
	}
	if got := tracker.Comments("mw-i.1"); len(got) != 2 || got[1] != "Thawed" {
		t.Errorf("expected the comment 'Thawed' after the ice, got %v", got)
	}

	two := 2
	mustDo(t, ice(t, tracker, "mw-i.2", "later"))
	mustDo(t, thaw(t, tracker, "mw-i.2", &two))
	d, err = tracker.ShowStory(context.Background(), "mw-i.2")
	mustDo(t, err)
	if d.Priority != 2 {
		t.Errorf("expected priority 2, got %d", d.Priority)
	}
	nine := 9
	mustDo(t, ice(t, tracker, "mw-i.3", "later"))
	if err := thaw(t, tracker, "mw-i.3", &nine); err == nil {
		t.Error("expected a priority of 9 to be refused")
	}
	d, err = tracker.ShowStory(context.Background(), "mw-i.3")
	mustDo(t, err)
	if !slices.Contains(d.Labels, application.LabelIcebox) {
		t.Error("expected a refused thaw to leave the bead iced")
	}
}

func TestThawRefusesABeadThatIsNotIced(t *testing.T) {
	tracker := iceFixture(t)
	if err := thaw(t, tracker, "mw-i.1", nil); err == nil || !strings.Contains(err.Error(), "not iced") {
		t.Errorf("expected 'not iced', got %v", err)
	}
	if len(tracker.Comments("mw-i.1")) != 0 {
		t.Error("expected nothing written")
	}
}

func TestStatusShowsTheIceboxAndLeavesIcedBeadsOutOfHeld(t *testing.T) {
	tracker := iceFixture(t)
	handsNote := func(id string) {
		raw, err := json.Marshal([]map[string]string{{"id": "speak", "host": "laptop", "as": "user", "run": "true"}})
		mustDo(t, err)
		mustDo(t, tracker.SetNote(context.Background(), application.HandsStepsKey(id), string(raw)))
	}
	handsNote("mw-i.2")
	handsNote("mw-i.3")

	// Iced a week and a day ago, and thawed two days ago.
	icedAt := iceNow.AddDate(0, 0, -8)
	mustDo(t, tracker.SetNote(context.Background(), application.IcedNoteKey("mw-i.3"), icedAt.Format(time.RFC3339)))
	mustDo(t, ice(t, tracker, "mw-i.1", "later"))
	mustDo(t, ice(t, tracker, "mw-i.3", "later"))
	mustDo(t, tracker.SetNote(context.Background(), application.IcedNoteKey("mw-i.3"), icedAt.Format(time.RFC3339)))
	mustDo(t, tracker.SetNote(context.Background(), application.ThawedNoteKey("mw-i.9"), iceNow.Add(-48*time.Hour).Format(time.RFC3339)))
	mustDo(t, tracker.SetNote(context.Background(), application.ThawedNoteKey("mw-i.8"), iceNow.AddDate(0, 0, -9).Format(time.RFC3339)))

	mayor := application.MayorReader{Tracker: tracker, Notes: tracker}
	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "vps", Seat: "builder",
		HeldHands: mayor,
		Icebox:    application.IceboxReader{Beads: tracker, Notes: tracker, Now: func() time.Time { return iceNow }},
		Now:       func() time.Time { return iceNow },
	}.Run(context.Background())
	mustDo(t, err)
	text := report.String()

	if !strings.Contains(text, "ICEBOX: 2 · oldest 8d · thawed 1 in 7 days") {
		t.Errorf("expected the ICEBOX line, got:\n%s", text)
	}
	held := text[strings.Index(text, application.HeldHandsHeading):]
	if !strings.Contains(held, "mw-i.2") {
		t.Errorf("expected the plain held bead under HELD, got:\n%s", text)
	}
	if strings.Contains(held, "mw-i.3") {
		t.Errorf("expected the iced bead out of HELD, got:\n%s", text)
	}
}

func TestStatusWithNoIcedBeadsStillShowsTheLine(t *testing.T) {
	tracker := iceFixture(t)
	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "vps", Seat: "builder",
		Icebox: application.IceboxReader{Beads: tracker, Notes: tracker, Now: func() time.Time { return iceNow }},
		Now:    func() time.Time { return iceNow },
	}.Run(context.Background())
	mustDo(t, err)
	if !strings.Contains(report.String(), "ICEBOX: 0") {
		t.Errorf("expected 'ICEBOX: 0', got:\n%s", report.String())
	}
}

func TestReleaseLeavesAnIcedChildHeldAndSaysSo(t *testing.T) {
	tracker := iceFixture(t)
	mustDo(t, ice(t, tracker, "mw-i.2", "later"))
	out := &strings.Builder{}

	if _, err := (application.Release{Tracker: tracker, Out: out}).Run(context.Background(), "mw-i"); err != nil {
		t.Fatalf("releasing: %v", err)
	}
	for id, want := range map[string]string{"mw-i.2": apptest.StatusDeferred, "mw-i.3": apptest.StatusOpen} {
		d, err := tracker.ShowStory(context.Background(), id)
		mustDo(t, err)
		if d.Status != want {
			t.Errorf("expected %s %s, got %s", id, want, d.Status)
		}
	}
	if !strings.Contains(out.String(), "Left iced: mw-i.2") {
		t.Errorf("expected the release to name the iced child, got:\n%s", out.String())
	}
	if strings.Contains(out.String(), "Ready now: mw-i.2") || strings.Contains(out.String(), ", mw-i.2") {
		t.Errorf("expected the iced child not offered as ready, got:\n%s", out.String())
	}
}

func TestReleaseByIdRefusesAnIcedStory(t *testing.T) {
	tracker := iceFixture(t)
	mustDo(t, ice(t, tracker, "mw-i.2", "later"))
	out := &strings.Builder{}
	if _, err := (application.Release{Tracker: tracker, Out: out}).Run(context.Background(), "mw-i.2"); err != nil {
		t.Fatalf("releasing: %v", err)
	}
	d, err := tracker.ShowStory(context.Background(), "mw-i.2")
	mustDo(t, err)
	if d.Status != apptest.StatusDeferred {
		t.Errorf("expected the iced story still held, got %s", d.Status)
	}
	if !strings.Contains(out.String(), "iced") {
		t.Errorf("expected the output to say it is iced, got:\n%s", out.String())
	}
}

func TestApplyThawsAnIcedBeadOnTheGovernorsTap(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, application.Ice{Tracker: f.tracker, Notes: f.tracker}.Run(context.Background(), "mw-e.1", "later"))
	f.action(t, "tx-thaw", map[string]any{"action": "thaw", "bead": "mw-e.1"})

	f.apply(t)

	d, err := f.tracker.ShowStory(context.Background(), "mw-e.1")
	mustDo(t, err)
	if slices.Contains(d.Labels, application.LabelIcebox) || d.Priority != 3 || d.Status != apptest.StatusDeferred {
		t.Errorf("expected thawed at 3 and held, got labels %v priority %d status %s", d.Labels, d.Priority, d.Status)
	}
	if got := f.subjects(t); len(got) != 1 || got[0] != "Thawed: mw-e.1" {
		t.Errorf("expected one mail to the Mayor, got %v", got)
	}
}

func TestApplyThawWithAPriorityAndRefusalOfABeadNotIced(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, application.Ice{Tracker: f.tracker, Notes: f.tracker}.Run(context.Background(), "mw-e.1", "later"))
	f.action(t, "tx-t1", map[string]any{"action": "thaw", "bead": "mw-e.1", "priority": 1})
	f.action(t, "tx-t2", map[string]any{"action": "thaw", "bead": "mw-e.2"})

	f.apply(t)

	d, err := f.tracker.ShowStory(context.Background(), "mw-e.1")
	mustDo(t, err)
	if d.Priority != 1 {
		t.Errorf("expected priority 1, got %d", d.Priority)
	}
	if got := f.subjects(t); len(got) != 2 || got[1] != "Not applied: thaw mw-e.2" {
		t.Errorf("expected the second thaw refused, got %v", got)
	}
}

func TestApplyDoesNotThawOnAnotherKeysWord(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, application.Ice{Tracker: f.tracker, Notes: f.tracker}.Run(context.Background(), "mw-e.1", "later"))
	f.message(t, "someone-elses-key", "tx-other", `{"action":"thaw","bead":"mw-e.1"}`)

	f.apply(t)

	d, err := f.tracker.ShowStory(context.Background(), "mw-e.1")
	mustDo(t, err)
	if !slices.Contains(d.Labels, application.LabelIcebox) || d.Priority != 4 {
		t.Errorf("expected the bead still iced, got labels %v priority %d", d.Labels, d.Priority)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-other")); note != "" {
		t.Errorf("expected the stranger's word not applied, got %q", note)
	}
}

// mw-gq6.2037: mw ice labelled, re-prioritised and held a queued story that a
// running batch had taken, which the batch lands all the same.
func TestIceRefusesAStoryARunningBatchHolds(t *testing.T) {
	ctx := context.Background()
	tracker := iceFixture(t)
	mustDo(t, tracker.SetStoryState(ctx, "mw-i.1", application.RunState, application.RunQueued, "queued for batch landing"))
	takenByBatch730(t, tracker, "mw-i.1", batchTakenAt.Add(4*time.Minute))
	before, err := tracker.ShowStory(ctx, "mw-i.1")
	mustDo(t, err)

	err = application.Ice{Tracker: tracker, Notes: tracker, Now: func() time.Time { return batchTakenAt }}.Run(ctx, "mw-i.1", "later")
	if err == nil {
		t.Fatal("expected the icing of a story a running batch holds to be refused")
	}
	for _, want := range []string{"mw-i.1", "batch 730", "laptop"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to name %q, got %q", want, err)
		}
	}
	after, err := tracker.ShowStory(ctx, "mw-i.1")
	mustDo(t, err)
	if after.Status != before.Status || after.Priority != before.Priority || strings.Join(after.Labels, ",") != strings.Join(before.Labels, ",") {
		t.Errorf("expected the story unchanged, was %+v now %+v", before, after)
	}
	if after.Iced() {
		t.Errorf("expected the story not iced, got labels %v", after.Labels)
	}
	if comments := tracker.Comments("mw-i.1"); len(comments) != 0 {
		t.Errorf("expected no comment, got %q", comments)
	}
}

// A mark whose lease has lapsed is a batch that died: the story is iced.
func TestIceRefusesAStoryARunningBatchHoldsButNotOneWhoseMarkHasLapsed(t *testing.T) {
	ctx := context.Background()
	tracker := iceFixture(t)
	mustDo(t, tracker.SetStoryState(ctx, "mw-i.1", application.RunState, application.RunQueued, "queued for batch landing"))
	takenByBatch730(t, tracker, "mw-i.1", batchTakenAt.Add(-time.Second))

	mustDo(t, application.Ice{Tracker: tracker, Notes: tracker, Now: func() time.Time { return batchTakenAt }}.Run(ctx, "mw-i.1", "later"))
	after, err := tracker.ShowStory(ctx, "mw-i.1")
	mustDo(t, err)
	if !after.Iced() || after.Status != apptest.StatusDeferred || after.Priority != 4 {
		t.Errorf("expected the story iced, held, at priority 4, got %+v", after)
	}
}

// countingGraph is a tracker whose BeadGraph says how often it was read.
type countingGraph struct {
	*apptest.FakeTracker
	reads int
}

func (c *countingGraph) BeadGraph(ctx context.Context) ([]domain.GraphBead, error) {
	c.reads++
	return c.FakeTracker.BeadGraph(ctx)
}

// manyFixture is an epic with six open stories mw-m.1 to mw-m.6.
func manyFixture(t *testing.T) *apptest.FakeTracker {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-m", domain.Path{})
	for _, id := range []string{"mw-m.1", "mw-m.2", "mw-m.3", "mw-m.4", "mw-m.5", "mw-m.6"} {
		tracker.AddStory("mw-m", domain.Story{ID: id, Title: "Story " + id})
	}
	return tracker
}

func iceMany(tracker application.BeadGraph, fake *apptest.FakeTracker) application.Ice {
	return application.Ice{Tracker: fake, Notes: fake, Graph: tracker, Wires: fake, Now: func() time.Time { return iceNow },
		Pause: func(context.Context, time.Duration) error { return nil }}
}

func TestIceManyReadsTheGraphOnceForFiveBeads(t *testing.T) {
	fake := manyFixture(t)
	graph := &countingGraph{FakeTracker: fake}
	ids := []string{"mw-m.1", "mw-m.2", "mw-m.3", "mw-m.4", "mw-m.5"}

	batch := iceMany(graph, fake).DoMany(context.Background(), ids, "quiet")
	if err := batch.Err(); err != nil {
		t.Fatalf("icing five beads: %v", err)
	}
	if graph.reads != 1 {
		t.Errorf("the graph was read %d times, want 1", graph.reads)
	}
	for _, id := range ids {
		detail, err := fake.ShowStory(context.Background(), id)
		mustDo(t, err)
		if !detail.Iced() || detail.Priority != application.IcedPriority || !strings.EqualFold(detail.Status, apptest.StatusDeferred) {
			t.Errorf("%s: iced %v, priority %d, status %q; want iced, priority %d, held", id, detail.Iced(), detail.Priority, detail.Status, application.IcedPriority)
		}
		if got := fake.Comments(id); len(got) != 1 || !strings.Contains(got[0], "Iced: quiet") {
			t.Errorf("%s comments = %v, want the one Iced comment", id, got)
		}
		if _, ok := noteOf(t, fake, application.IcedNoteKey(id)); !ok {
			t.Errorf("%s has no note of when it was iced", id)
		}
	}
	if len(batch.Results) != 5 || len(batch.NotReached) != 0 {
		t.Errorf("results %d, not reached %v; want 5 and none", len(batch.Results), batch.NotReached)
	}
}

func noteOf(t *testing.T, notes application.IceNotes, key string) (string, bool) {
	t.Helper()
	all, err := notes.NotesWithPrefix(context.Background(), key)
	mustDo(t, err)
	value, ok := all[key]
	return value, ok
}

func TestIceManyReadsTheGraphAgainAfterABeadThatMovedAWait(t *testing.T) {
	fake := manyFixture(t)
	fake.AddStory("mw-m", domain.Story{ID: "mw-m.7", Title: "Waiter"})
	fake.Needs("mw-m.7", "mw-m.2")
	graph := &countingGraph{FakeTracker: fake}

	batch := iceMany(graph, fake).DoMany(context.Background(), []string{"mw-m.1", "mw-m.2", "mw-m.3"}, "quiet")
	if err := batch.Err(); err != nil {
		t.Fatalf("icing: %v", err)
	}
	if graph.reads != 2 {
		t.Errorf("the graph was read %d times, want 2 (before the first bead, and again after the wait moved)", graph.reads)
	}
	if got := blockersNow(t, fake, "mw-m.7"); len(got) != 0 {
		t.Errorf("mw-m.7 waits on %v, want it freed of the iced mw-m.2", got)
	}
	if got := blockersNow(t, fake, "mw-m.2"); !slices.Equal(got, []string{"mw-m.7"}) {
		t.Errorf("mw-m.2 waits on %v, want it behind mw-m.7", got)
	}
	if len(batch.Results[1].Report.Moves) != 1 {
		t.Errorf("the second bead's report = %+v, want one move", batch.Results[1].Report)
	}
}

func TestIceManyDoesNotMoveABeadBehindAnIcedOneThatWaitsOnIt(t *testing.T) {
	// mw-m.1 waits on mw-m.2. Iced in that order, with one read of the graph,
	// mw-m.1 must be seen as iced when mw-m.2 is: it is not a live waiter to move.
	fake := manyFixture(t)
	fake.Needs("mw-m.1", "mw-m.2")
	graph := &countingGraph{FakeTracker: fake}

	batch := iceMany(graph, fake).DoMany(context.Background(), []string{"mw-m.1", "mw-m.2"}, "quiet")
	if err := batch.Err(); err != nil {
		t.Fatalf("icing: %v", err)
	}
	if graph.reads != 1 {
		t.Errorf("the graph was read %d times, want 1", graph.reads)
	}
	if got := blockersNow(t, fake, "mw-m.1"); !slices.Equal(got, []string{"mw-m.2"}) {
		t.Errorf("mw-m.1 waits on %v, want it left waiting on the iced mw-m.2", got)
	}
}

func TestIceManyNamesARefusedBeadAndGoesOn(t *testing.T) {
	fake := manyFixture(t)
	graph := &countingGraph{FakeTracker: fake}

	fake.AddChildEpic("mw-m", "mw-m.e", "An epic")
	batch := iceMany(graph, fake).DoMany(context.Background(), []string{"mw-m.1", "mw-m.e", "mw-m.2", "mw-m.3"}, "quiet")
	err := batch.Err()
	if err == nil {
		t.Fatal("the call's error is nil, want one for the epic")
	}
	for _, id := range []string{"mw-m.1", "mw-m.2", "mw-m.3"} {
		detail, _ := fake.ShowStory(context.Background(), id)
		if !detail.Iced() {
			t.Errorf("%s was not iced", id)
		}
	}
	var out, errs strings.Builder
	batch.Say(&out, &errs)
	if !strings.Contains(errs.String(), "mw-m.e") || !strings.Contains(errs.String(), "it is an epic") {
		t.Errorf("the epic is not named with its reason: %q", errs.String())
	}
	if !strings.Contains(out.String(), "Iced mw-m.3.") {
		t.Errorf("the lines of the iced beads are missing: %q", out.String())
	}
	if len(batch.NotReached) != 0 {
		t.Errorf("not reached %v, want none: a refusal does not stop the call", batch.NotReached)
	}
}

func TestIceManyStopsAfterThreeFailuresInARowAndNamesTheRest(t *testing.T) {
	fake := manyFixture(t)
	fake.Err = errors.New("dolt is down")
	graph := &countingGraph{FakeTracker: fake}

	batch := iceMany(graph, fake).DoMany(context.Background(), []string{"mw-m.1", "mw-m.2", "mw-m.3", "mw-m.4", "mw-m.5"}, "quiet")
	if len(batch.Results) != 3 {
		t.Errorf("%d beads were tried, want 3", len(batch.Results))
	}
	if !slices.Equal(batch.NotReached, []string{"mw-m.4", "mw-m.5"}) {
		t.Errorf("not reached = %v, want mw-m.4 and mw-m.5", batch.NotReached)
	}
	err := batch.Err()
	if err == nil || !strings.Contains(err.Error(), "mw-m.4") || !strings.Contains(err.Error(), "mw-m.5") {
		t.Errorf("the error = %v, want it to name the ids not reached", err)
	}
}

func TestIceManyCountsOnlyFailuresInARowNotRefusals(t *testing.T) {
	fake := manyFixture(t)
	// Three epics in a row are refused, not failed: the call goes on to the end.
	for _, id := range []string{"mw-e1", "mw-e2", "mw-e3"} {
		fake.AddChildEpic("mw-m", id, "Epic "+id)
	}
	batch := iceMany(&countingGraph{FakeTracker: fake}, fake).DoMany(context.Background(), []string{"mw-e1", "mw-e2", "mw-e3", "mw-m.1"}, "quiet")
	if len(batch.NotReached) != 0 || len(batch.Results) != 4 {
		t.Errorf("results %d, not reached %v; want 4 and none", len(batch.Results), batch.NotReached)
	}
}

func TestIceIDsReadsAFileSkippingBlankLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ids")
	mustDo(t, os.WriteFile(path, []byte("mw-a.1\n\n  mw-a.2  \n\r\nmw-a.1\n"), 0o644))

	ids, err := application.IceIDs([]string{"mw-x.1"}, path, nil)
	if err != nil {
		t.Fatalf("reading ids: %v", err)
	}
	if want := []string{"mw-x.1", "mw-a.1", "mw-a.2"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v (blank lines skipped, a repeat once)", ids, want)
	}
}

func TestIceIDsReadsStandardInputForADash(t *testing.T) {
	ids, err := application.IceIDs(nil, "-", strings.NewReader("mw-a.1\n\nmw-a.2"))
	if err != nil || !slices.Equal(ids, []string{"mw-a.1", "mw-a.2"}) {
		t.Errorf("ids = %v, err = %v", ids, err)
	}
}

func TestIceIDsRefusesACallWithNoIdAtAll(t *testing.T) {
	if _, err := application.IceIDs(nil, "", nil); err == nil {
		t.Error("no id and no --ids-from was accepted")
	}
	if _, err := application.IceIDs(nil, "-", strings.NewReader("\n\n")); err == nil {
		t.Error("a file of blank lines was accepted")
	}
	if _, err := application.IceIDs(nil, filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Error("a missing file was accepted")
	}
}
