package application_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// viewNow is the clock every live view test reads.
var viewNow = time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)

// viewDoc builds the live view of tracker on host "desktop", failing the test
// on an error.
func viewDoc(t *testing.T, tracker *apptest.FakeTracker) application.PosternViewDoc {
	t.Helper()
	doc, err := application.PosternView{
		Tracker: tracker,
		Notes:   tracker,
		Host:    "desktop",
		Now:     func() time.Time { return viewNow },
	}.Build(context.Background())
	if err != nil {
		t.Fatalf("building the view: %v", err)
	}
	return doc
}

// viewBead is the bead id in doc, failing the test when it is not there.
func viewBead(t *testing.T, doc application.PosternViewDoc, id string) application.PosternViewBead {
	t.Helper()
	for _, b := range doc.Beads {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("the view has no bead %s; it has %v", id, viewIDs(doc))
	return application.PosternViewBead{}
}

func viewIDs(doc application.PosternViewDoc) []string {
	ids := make([]string, 0, len(doc.Beads))
	for _, b := range doc.Beads {
		ids = append(ids, b.ID)
	}
	return ids
}

func viewHas(doc application.PosternViewDoc, id string) bool {
	for _, b := range doc.Beads {
		if b.ID == id {
			return true
		}
	}
	return false
}

// viewNeeds is doc's needs as "kind:bead" strings, in the order the view
// lists them.
func viewNeeds(doc application.PosternViewDoc) []string {
	out := make([]string, 0, len(doc.Needs))
	for _, n := range doc.Needs {
		out = append(out, n.Kind+":"+n.Bead)
	}
	return out
}

func viewNeed(t *testing.T, doc application.PosternViewDoc, kind, bead string) application.PosternViewNeed {
	t.Helper()
	for _, n := range doc.Needs {
		if n.Kind == kind && n.Bead == bead {
			return n
		}
	}
	t.Fatalf("the view has no %s need on %q; it has %v", kind, bead, viewNeeds(doc))
	return application.PosternViewNeed{}
}

func viewLacksNeed(t *testing.T, doc application.PosternViewDoc, kind, bead string) {
	t.Helper()
	for _, n := range doc.Needs {
		if n.Kind == kind && n.Bead == bead {
			t.Fatalf("expected no %s need on %q, got %+v", kind, bead, n)
		}
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// liveEpic files an open epic with defaults, titled after its id.
func liveEpic(tracker *apptest.FakeTracker, id string, defaults domain.Path) {
	tracker.AddEpic(id, defaults)
	tracker.DescribeEpic(id, "Epic "+id, apptest.StatusOpen, 1)
}

// closedAt closes a story as mw next lands one: recorded run:landed.
func closedAt(t *testing.T, tracker *apptest.FakeTracker, id string, at time.Time) {
	t.Helper()
	mustDo(t, tracker.SetStoryState(context.Background(), id, application.RunState, application.RunLanded, "landed on main"))
	droppedAt(t, tracker, id, at)
}

// droppedAt closes a story that never landed: the Governor dropped it, so no
// run state is recorded.
func droppedAt(t *testing.T, tracker *apptest.FakeTracker, id string, at time.Time) {
	t.Helper()
	mustDo(t, tracker.SetStatus(id, apptest.StatusClosed))
	mustDo(t, tracker.SetClosedAt(id, at))
}

// The view carries every live epic and every bead under it, with the §11
// fields: the story's merged Path, its type, labels, times, attempts, a plain
// summary cut to 280 runes and its comment count; a bead closed within 7 days
// is in it, one closed earlier only counts in its epic's done_earlier.
func TestPosternViewCarriesEveryLiveEpicAndItsBeadsWithTheSectionElevenFields(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{Rig: "postern", Branch: "main", Host: "desktop", Model: "sonnet"})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Pick the storage engine", Overrides: domain.Path{Effort: "high"}})
	mustDo(t, tracker.SetType("mw-a.1", "bug"))
	mustDo(t, tracker.SetLabels("mw-a.1", "hitl"))
	mustDo(t, tracker.SetCreated("mw-a.1", viewNow.Add(-27*time.Hour)))
	mustDo(t, tracker.SetUpdated("mw-a.1", viewNow.Add(-2*time.Hour)))
	mustDo(t, tracker.SetDescription("mw-a.1", "## Why\n\nThe **store** must be `fast`.\n"+strings.Repeat("x", 400)))
	mustDo(t, tracker.SetStoryMetadata(context.Background(), "mw-a.1", map[string]string{application.AttemptsField: "2"}))
	mustDo(t, tracker.CommentOnStory(context.Background(), "mw-a.1", "one"))

	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Landed this week"})
	closedAt(t, tracker, "mw-a.2", viewNow.Add(-3*24*time.Hour))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "Landed last month"})
	closedAt(t, tracker, "mw-a.3", viewNow.Add(-30*24*time.Hour))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.4", Title: "Landed long ago, time unknown"})
	mustDo(t, tracker.SetStatus("mw-a.4", apptest.StatusClosed))

	liveEpic(tracker, "mw-z", domain.Path{})
	tracker.DescribeEpic("mw-z", "Long finished", apptest.StatusClosed, 2)
	tracker.AddStory("mw-z", domain.Story{ID: "mw-z.1", Title: "Not live"})

	doc := viewDoc(t, tracker)

	if doc.V != 2 || doc.Host != "desktop" || doc.WrittenAt != "2026-09-28T12:00:00Z" {
		t.Fatalf("expected v 2 written by desktop at 12:00, got v %d host %q at %q", doc.V, doc.Host, doc.WrittenAt)
	}
	for _, gone := range []string{"mw-a.3", "mw-a.4", "mw-z", "mw-z.1"} {
		if viewHas(doc, gone) {
			t.Errorf("expected %s not to be in the view, got %v", gone, viewIDs(doc))
		}
	}
	epic := viewBead(t, doc, "mw-a")
	if epic.Type != "epic" || epic.Status != "open" || epic.Priority != 1 || epic.Parent != "" || epic.DoneEarlier != 2 {
		t.Errorf("expected the open root epic with 2 children done earlier, got %+v", epic)
	}
	if epic.Path == nil || epic.Path.Rig != "postern" || epic.Path.Model != "sonnet" {
		t.Errorf("expected the epic's own defaults as its path, got %+v", epic.Path)
	}

	story := viewBead(t, doc, "mw-a.1")
	if story.Type != "bug" || story.Parent != "mw-a" || story.Priority != 2 || story.Attempts != 2 || story.Comments != 1 {
		t.Errorf("expected the bug under mw-a with 2 attempts and 1 comment, got %+v", story)
	}
	if len(story.Labels) != 1 || story.Labels[0] != "hitl" {
		t.Errorf("expected the hitl label, got %v", story.Labels)
	}
	if story.Created != "2026-09-27T09:00:00Z" || story.Updated != "2026-09-28T10:00:00Z" || story.Started != "" || story.Closed != "" {
		t.Errorf("expected RFC 3339 times or empty, got created %q updated %q started %q closed %q",
			story.Created, story.Updated, story.Started, story.Closed)
	}
	if story.Path == nil || *story.Path != (application.PosternViewPath{Rig: "postern", Branch: "main", Host: "desktop", Model: "sonnet", Effort: "high"}) {
		t.Errorf("expected the merged path, got %+v", story.Path)
	}
	if n := len([]rune(story.Summary)); n > 280 {
		t.Errorf("expected a summary of at most 280 runes, got %d", n)
	}
	if !strings.HasPrefix(story.Summary, "Why The store must be fast. xxx") {
		t.Errorf("expected a plain-text summary, got %q", story.Summary)
	}
	if landed := viewBead(t, doc, "mw-a.2"); landed.Closed != "2026-09-25T12:00:00Z" || landed.Status != "closed" {
		t.Errorf("expected mw-a.2 closed three days ago, got %+v", landed)
	}
}

// Every bead under a live epic at any depth: a live child epic is read as the
// live epic it is; a held one, which is not live, is read too, so its own
// children are still in the view.
func TestPosternViewReadsChildEpicsAtAnyDepth(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{Rig: "millwright", Branch: "main"})
	tracker.AddChildEpic("mw-a", "mw-a.1", "Live child epic")
	tracker.DescribeEpic("mw-a.1", "Live child epic", apptest.StatusInProgress, 2)
	tracker.AddStory("mw-a.1", domain.Story{ID: "mw-a.1.1", Title: "Grandchild"})

	tracker.AddChildEpic("mw-a", "mw-a.2", "Held child epic")
	tracker.DescribeEpic("mw-a.2", "Held child epic", apptest.StatusDeferred, 2)
	mustDo(t, tracker.SetStatus("mw-a.2", apptest.StatusDeferred))
	tracker.AddStory("mw-a.2", domain.Story{ID: "mw-a.2.1", Title: "Under the held epic"})
	mustDo(t, tracker.SetStatus("mw-a.2.1", apptest.StatusDeferred))

	doc := viewDoc(t, tracker)

	for _, id := range []string{"mw-a", "mw-a.1", "mw-a.1.1", "mw-a.2", "mw-a.2.1"} {
		if !viewHas(doc, id) {
			t.Errorf("expected %s in the view, got %v", id, viewIDs(doc))
		}
	}
	if child := viewBead(t, doc, "mw-a.1"); child.Parent != "mw-a" || child.Type != "epic" || child.Status != "in_progress" {
		t.Errorf("expected the live child epic under mw-a, got %+v", child)
	}
	if held := viewBead(t, doc, "mw-a.2"); held.Parent != "mw-a" || held.Status != "deferred" {
		t.Errorf("expected the held child epic under mw-a, got %+v", held)
	}
	if grand := viewBead(t, doc, "mw-a.2.1"); grand.Parent != "mw-a.2" {
		t.Errorf("expected mw-a.2.1 under mw-a.2, got %+v", grand)
	}
}

// A live epic's parent chain is in the view up to its root, however the
// parents stand, read in one batch rather than once each.
func TestPosternViewCarriesALiveEpicsParentChainToTheRoot(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-root", domain.Path{})
	tracker.DescribeEpic("mw-root", "The map", apptest.StatusDeferred, 2)
	tracker.AddChildEpic("mw-root", "mw-root.1", "Held middle")
	tracker.DescribeEpic("mw-root.1", "Held middle", apptest.StatusDeferred, 2)
	mustDo(t, tracker.SetStatus("mw-root.1", apptest.StatusDeferred))
	tracker.AddChildEpic("mw-root.1", "mw-root.1.1", "Live leaf epic")
	tracker.DescribeEpic("mw-root.1.1", "Live leaf epic", apptest.StatusOpen, 2)
	tracker.AddStory("mw-root.1.1", domain.Story{ID: "mw-root.1.1.1", Title: "Work"})

	doc := viewDoc(t, tracker)

	for _, id := range []string{"mw-root", "mw-root.1", "mw-root.1.1", "mw-root.1.1.1"} {
		if !viewHas(doc, id) {
			t.Errorf("expected %s in the view, got %v", id, viewIDs(doc))
		}
	}
	if root := viewBead(t, doc, "mw-root"); root.Parent != "" || root.Status != "deferred" {
		t.Errorf("expected the held root with no parent, got %+v", root)
	}
	if middle := viewBead(t, doc, "mw-root.1"); middle.Parent != "mw-root" {
		t.Errorf("expected the middle epic under the root, got %+v", middle)
	}
}

// waits names the unfinished beads a bead waits on, a blocker in another
// tree included, and never a finished one.
func TestPosternViewWaitsNameOnlyUnfinishedBlockers(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Done"})
	closedAt(t, tracker, "mw-a.1", viewNow.Add(-time.Hour))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Open"})
	tracker.AddEpic("mw-held", domain.Path{})
	tracker.DescribeEpic("mw-held", "Held elsewhere", apptest.StatusDeferred, 2)
	tracker.AddStory("mw-held", domain.Story{ID: "mw-held.1", Title: "Elsewhere, open"})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "Waits"})
	tracker.Needs("mw-a.3", "mw-a.1", "mw-a.2", "mw-held.1")

	doc := viewDoc(t, tracker)

	if got := viewBead(t, doc, "mw-a.3").Waits; !equalStrings(got, []string{"mw-a.2", "mw-held.1"}) {
		t.Fatalf("expected mw-a.3 to wait on mw-a.2 and mw-held.1, got %v", got)
	}
	if got := viewBead(t, doc, "mw-a.2").Waits; got == nil || len(got) != 0 {
		t.Fatalf("expected an empty, non-null waits for mw-a.2, got %#v", got)
	}
	if viewHas(doc, "mw-held.1") {
		t.Fatalf("expected a blocker in another, held tree not to be drawn in the view, got %v", viewIDs(doc))
	}
}

// Every kind of need in §11's table, each with its options.
func TestPosternViewListsEveryKindOfNeed(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{Host: "desktop"})

	// question: asked by postern, its note carrying what was asked.
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Which storage engine?"})
	note, _ := json.Marshal(map[string]any{"txid": "q-txid", "options": []string{"A", "B"},
		"asked": "2026-09-28T10:00:00Z", "q": "Which storage engine?", "rec": "A"})
	mustDo(t, tracker.SetNote(ctx, application.PosternQuestionKey("mw-a.1"), string(note)))

	// approve: two held stories.
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Held one"})
	mustDo(t, tracker.SetStatus("mw-a.2", apptest.StatusDeferred))
	mustDo(t, tracker.SetCreated("mw-a.2", viewNow.Add(-5*time.Hour)))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "Held two"})
	mustDo(t, tracker.SetStatus("mw-a.3", apptest.StatusDeferred))

	// verify: landed an hour ago, not verified; another verified; another a
	// day and a half ago.
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.4", Title: "Landed"})
	closedAt(t, tracker, "mw-a.4", viewNow.Add(-time.Hour))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.4", "HOW TO CHECK IT: 1. Open the app."))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.5", Title: "Landed and verified"})
	closedAt(t, tracker, "mw-a.5", viewNow.Add(-time.Hour))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.5", "VERIFIED by the Governor via postern (x)"))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.6", Title: "Landed long ago"})
	closedAt(t, tracker, "mw-a.6", viewNow.Add(-31*24*time.Hour))

	// demo and hands.
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.7", Title: "Show it"})
	mustDo(t, tracker.SetLabels("mw-a.7", "demo"))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.8", Title: "Plug the cable in"})
	mustDo(t, tracker.SetLabels("mw-a.8", "hitl"))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.9", Title: "Hands, but done"})
	mustDo(t, tracker.SetLabels("mw-a.9", "hitl"))
	closedAt(t, tracker, "mw-a.9", viewNow.Add(-40*time.Hour))

	// alarm: a story out of attempts.
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.10", Title: "Out of attempts"})
	mustDo(t, tracker.SetStoryMetadata(ctx, "mw-a.10", map[string]string{
		application.AttemptsField: "3", application.AttemptsExhaustedField: "3"}))

	doc := viewDoc(t, tracker)

	for _, n := range doc.Needs {
		if n.WaitsFor != "you" && n.WaitsFor != "mayor" && n.WaitsFor != "factory" {
			t.Errorf("expected every need to say who it waits on, got %q on %s:%s", n.WaitsFor, n.Kind, n.Bead)
		}
	}
	q := viewNeed(t, doc, "question", "mw-a.1")
	if q.Epic != "mw-a" || q.Title != "Which storage engine?" || q.Text != "Which storage engine?" ||
		q.Recommended != "A" || !equalStrings(q.Options, []string{"A", "B"}) || q.Since != "2026-09-28T10:00:00Z" {
		t.Errorf("expected the question as its note recorded it, got %+v", q)
	}
	if tracker.CommentReads("mw-a.1") != 0 {
		t.Errorf("expected a question whose note says what was asked never to have its comments read, got %d", tracker.CommentReads("mw-a.1"))
	}
	approve := viewNeed(t, doc, "approve", "mw-a")
	if approve.Epic != "mw-a" || len(approve.Options) != 0 || approve.WaitsFor != application.PosternWaitsMayor || !approve.NotReady || !strings.Contains(approve.Text, "2") ||
		approve.Since != "2026-09-28T07:00:00Z" || approve.Blocks != 2 {
		t.Errorf("expected an approve need for 2 held stories, blocking both, since the oldest was filed, got %+v", approve)
	}
	verify := viewNeed(t, doc, "verify", "mw-a.4")
	if !equalStrings(verify.Options, []string{"Verified"}) || verify.Since != "2026-09-28T11:00:00Z" {
		t.Errorf("expected a verify need since mw-a.4 closed, got %+v", verify)
	}
	viewLacksNeed(t, doc, "verify", "mw-a.5")
	viewLacksNeed(t, doc, "verify", "mw-a.6")
	if demo := viewNeed(t, doc, "demo", "mw-a.7"); demo.Options == nil || len(demo.Options) != 0 {
		t.Errorf("expected a demo need with an empty options array, got %#v", demo.Options)
	}
	viewNeed(t, doc, "hands", "mw-a.8")
	viewLacksNeed(t, doc, "hands", "mw-a.9")
	alarm := viewNeed(t, doc, "alarm", "mw-a.10")
	if !strings.Contains(alarm.Text, "3") {
		t.Errorf("expected the alarm to say how many attempts were used, got %+v", alarm)
	}
}

// A closed bead labelled hitl is his own hands, a step he ran or a bead he
// closed, not a landing for him to check: it makes no verify need, while a
// landing closed in the same window keeps its own.
func TestPosternViewAClosedHandsBeadMakesNoVerifyNeed(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Hands, done"})
	mustDo(t, tracker.SetLabels("mw-a.1", "hitl"))
	closedAt(t, tracker, "mw-a.1", viewNow.Add(-time.Hour))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Landed"})
	closedAt(t, tracker, "mw-a.2", viewNow.Add(-time.Hour))

	doc := viewDoc(t, tracker)

	viewLacksNeed(t, doc, "verify", "mw-a.1")
	viewNeed(t, doc, "verify", "mw-a.2")
}

// A question whose note is a bare txid, written before the note said what
// was asked, is read back from its QUESTION comment — one read, shared with
// the verify candidates.
func TestPosternViewReadsAnOlderQuestionFromItsComment(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Ship now?"})
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.1",
		"QUESTION 2026-09-27T09:30:00Z asked by postern, txid t1: Ship now or wait? (recommended ship; options ship, wait)"))
	mustDo(t, tracker.SetNote(ctx, application.PosternQuestionKey("mw-a.1"), "t1"))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Landed"})
	closedAt(t, tracker, "mw-a.2", viewNow.Add(-time.Hour))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.2", "landed fine"))

	doc := viewDoc(t, tracker)

	q := viewNeed(t, doc, "question", "mw-a.1")
	if q.Text != "Ship now or wait?" || q.Recommended != "ship" || !equalStrings(q.Options, []string{"ship", "wait"}) || q.Since != "2026-09-27T09:30:00Z" {
		t.Fatalf("expected the question read from its comment, got %+v", q)
	}
	viewNeed(t, doc, "verify", "mw-a.2")
	if calls := tracker.StoriesCommentsCalls(); calls != 1 {
		t.Fatalf("expected one batched comment read for the question and the landing together, got %d", calls)
	}
}

// A host whose last sync is over 20 minutes old, with work pathed to it, is
// an alarm with no bead; every host with a last sync is listed.
func TestPosternViewAlarmsForAHostThatHasNotSynced(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{Rig: "millwright", Branch: "main"})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "On the laptop", Overrides: domain.Path{Host: "laptop"}})
	mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("laptop"), viewNow.Add(-34*time.Minute).Format(time.RFC3339)))
	mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("vps"), viewNow.Add(-2*time.Hour).Format(time.RFC3339)))
	mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("desktop"), viewNow.Add(-time.Minute).Format(time.RFC3339)))

	doc := viewDoc(t, tracker)

	var hosts []string
	for _, h := range doc.Hosts {
		hosts = append(hosts, h.Name+"@"+h.LastSync)
	}
	want := []string{"desktop@2026-09-28T11:59:00Z", "laptop@2026-09-28T11:26:00Z", "vps@2026-09-28T10:00:00Z"}
	if !equalStrings(hosts, want) {
		t.Fatalf("expected hosts %v, got %v", want, hosts)
	}
	alarm := viewNeed(t, doc, "alarm", "")
	if alarm.Epic != "" || !strings.Contains(alarm.Title, "laptop") || alarm.Since != "2026-09-28T11:26:00Z" {
		t.Fatalf("expected an alarm for the laptop, got %+v", alarm)
	}
	alarms := 0
	for _, n := range doc.Needs {
		if n.Kind == "alarm" {
			alarms++
		}
	}
	if alarms != 1 {
		t.Fatalf("expected one alarm (the vps has no work pathed to it), got %v", viewNeeds(doc))
	}
}

// needs are ordered most blocking first, then oldest; blocks counts every
// unfinished bead that waits on the need's bead, directly or through others.
func TestPosternViewOrdersNeedsByWhatTheyBlockThenAge(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Old demo, blocks nothing"})
	mustDo(t, tracker.SetLabels("mw-a.1", "demo"))
	mustDo(t, tracker.SetCreated("mw-a.1", viewNow.Add(-48*time.Hour)))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Young hands, blocks two"})
	mustDo(t, tracker.SetLabels("mw-a.2", "hitl"))
	mustDo(t, tracker.SetCreated("mw-a.2", viewNow.Add(-time.Hour)))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "Waits on .2"})
	tracker.Needs("mw-a.3", "mw-a.2")
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.4", Title: "Waits on .3"})
	tracker.Needs("mw-a.4", "mw-a.3")
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.5", Title: "Newer demo, blocks nothing"})
	mustDo(t, tracker.SetLabels("mw-a.5", "demo"))
	mustDo(t, tracker.SetCreated("mw-a.5", viewNow.Add(-24*time.Hour)))
	_ = ctx

	doc := viewDoc(t, tracker)

	if got, want := viewNeeds(doc), []string{"hands:mw-a.2", "demo:mw-a.1", "demo:mw-a.5"}; !equalStrings(got, want) {
		t.Fatalf("expected needs %v, got %v", want, got)
	}
	if blocks := viewNeed(t, doc, "hands", "mw-a.2").Blocks; blocks != 2 {
		t.Fatalf("expected mw-a.2 to block 2 beads, got %d", blocks)
	}
}

// The view costs one tracker call per live epic for its children, plus a
// handful in all: the live epics, their own fields, every note at once, and
// comments only for a question or landing that needs them — never for the
// rest. A landing's verdict is remembered between runs, so a second run reads
// no comments at all.
func TestPosternViewKeepsItsTrackerCallsFew(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	for _, e := range []string{"mw-a", "mw-b", "mw-c"} {
		liveEpic(tracker, e, domain.Path{})
		for i := 1; i <= 4; i++ {
			id := fmt.Sprintf("%s.%d", e, i)
			tracker.AddStory(e, domain.Story{ID: id, Title: id})
			mustDo(t, tracker.CommentOnStory(ctx, id, "chatter"))
		}
	}
	closedAt(t, tracker, "mw-b.2", viewNow.Add(-2*time.Hour))

	doc := viewDoc(t, tracker)
	viewNeed(t, doc, "verify", "mw-b.2")

	if calls := tracker.ShowEpicsCalls(); calls != 1 {
		t.Errorf("expected every live epic read in one ShowEpics, got %d calls", calls)
	}
	if calls := tracker.StoriesCommentsCalls(); calls != 1 {
		t.Errorf("expected one batched comment read, got %d", calls)
	}
	for _, id := range []string{"mw-a.1", "mw-b.1", "mw-c.4"} {
		if reads := tracker.CommentReads(id); reads != 0 {
			t.Errorf("expected %s's comments never read, got %d", id, reads)
		}
	}
	for _, asked := range tracker.Asked() {
		if asked == "ShowBeads" {
			t.Errorf("expected no extra bead reads when every parent and blocker is in the tree, got %v", tracker.Asked())
		}
	}

	viewDoc(t, tracker)
	if reads := tracker.CommentReads("mw-b.2"); reads != 1 {
		t.Errorf("expected the landing's verdict remembered, its comments read once in two runs, got %d", reads)
	}
}

// Every list in the view is an array, never null, so a strict reader never
// meets a null where §11 promises an array.
func TestPosternViewWritesEmptyListsAsArrays(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Bare"})

	raw, err := json.Marshal(viewDoc(t, tracker))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Fatalf("expected no null in the view, got %s", raw)
	}
	empty, err := json.Marshal(viewDoc(t, apptest.NewFakeTracker()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"needs":[]`) || !strings.Contains(string(empty), `"beads":[]`) || !strings.Contains(string(empty), `"hosts":[{"name":"desktop","last_sync":""}]`) {
		t.Fatalf("expected empty needs and beads arrays and this host listed, got %s", empty)
	}
}

// Run seals the view as §11 says — gzip of the JSON, BRC-78 to the
// Governor's key, base64 — and writes it through File; the plaintext opens
// back to the same view.
func TestPosternViewRunSealsTheViewAndWritesIt(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	cipher := apptest.NewFakeCipher()
	cipher.From = "mayor-pubkey-hex"
	file := apptest.NewFakeSnapshotFile("/state/postern/view.b64")
	var out strings.Builder

	doc, err := application.PosternView{
		Tracker: tracker, Notes: tracker, Cipher: cipher, File: file,
		GovernorKey: "governor-pubkey-hex", Host: "desktop",
		Now: func() time.Time { return viewNow }, Out: &out,
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("running the view: %v", err)
	}
	var opened application.PosternViewDoc
	if err := application.OpenPosternDoc(cipher, "any-private-key", string(file.Written()), &opened); err != nil {
		t.Fatalf("opening what was written: %v", err)
	}
	if opened.V != 2 || len(opened.Beads) != len(doc.Beads) || opened.Beads[0].ID != "mw-a" {
		t.Fatalf("expected the written view to open to the built one, got %+v", opened)
	}
	text, _, err := cipher.Decrypt("any-private-key", string(file.Written()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "\x1f\x8b") {
		t.Fatalf("expected the plaintext to be gzip, starting 1f 8b, got %q", text[:2])
	}
	if !strings.Contains(out.String(), "/state/postern/view.b64") {
		t.Fatalf("expected Run to say where it wrote, got %q", out.String())
	}
}

// Run checks everything writing needs before it reads the tracker.
func TestPosternViewRunRefusesWithoutAGovernorKeyBeforeReadingTheTracker(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.Err = fmt.Errorf("the tracker was read before the governor key was checked")

	_, err := application.PosternView{
		Tracker: tracker, Notes: tracker, Cipher: apptest.NewFakeCipher(),
		File: apptest.NewFakeSnapshotFile("/tmp/view.b64"), Host: "desktop",
	}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "postern_governor_key") {
		t.Fatalf("expected a refusal naming postern_governor_key, got %v", err)
	}
}

// The view and the snapshot keep one landed memory: a landing's comments the
// view read are not read again by the snapshot that follows it, and the
// snapshot still shows them.
func TestPosternViewAndSnapshotShareTheLandedMemory(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Landed"})
	closedAt(t, tracker, "mw-a.1", viewNow.Add(-time.Hour))
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.1", "landed on main"))

	viewDoc(t, tracker)
	snapshot, err := application.PosternSnapshot{
		Tracker: tracker, Notes: tracker, Now: func() time.Time { return viewNow },
	}.Build(ctx)
	if err != nil {
		t.Fatalf("building the snapshot: %v", err)
	}
	if reads := tracker.CommentReads("mw-a.1"); reads != 1 {
		t.Fatalf("expected the landing's comments read once between the two, got %d", reads)
	}
	landed := epicOf(t, snapshot, "mw-a").Landed
	if len(landed) != 1 || len(landed[0].Comments) != 1 || landed[0].Comments[0].Text != "landed on main" {
		t.Fatalf("expected the snapshot to show the remembered comment, got %+v", landed)
	}
}

// A hands need carries its bead's steps (§17): each with the sha256 his
// approval binds and, once it has run, how — read from the notes the view
// already reads in one go, at no further tracker call.
func TestPosternViewHandsNeedCarriesItsStepsAndHowTheyRan(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-f758y", domain.Path{})
	tracker.AddStory("mw-f758y", domain.Story{ID: "mw-f758y.8", Title: "Enable lingering"})
	mustDo(t, tracker.SetLabels("mw-f758y.8", "hitl"))
	linger := domain.HandsStep{ID: "linger", Host: "desktop", As: "root", Run: "loginctl enable-linger jwhite", WayBack: "loginctl disable-linger jwhite"}
	restart := domain.HandsStep{ID: "restart", Host: "vps", As: "user", Run: "systemctl --user restart mw-dispatch"}
	steps, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: linger, AddedAt: "x"}, {HandsStep: restart, AddedAt: "y"}})
	mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey("mw-f758y.8"), string(steps)))
	mustDo(t, tracker.SetNote(ctx, application.HandsRanKey("mw-f758y.8", "linger"), `{"at":"2026-09-28T12:03:00Z","exit":0,"host":"desktop"}`))

	doc := viewDoc(t, tracker)

	hands := viewNeed(t, doc, "hands", "mw-f758y.8")
	if len(hands.Steps) != 2 {
		t.Fatalf("expected two steps on the hands need, got %+v", hands.Steps)
	}
	first, second := hands.Steps[0], hands.Steps[1]
	if first.ID != "linger" || first.Host != "desktop" || first.As != "root" || first.Run != linger.Run || first.WayBack != linger.WayBack ||
		first.SHA256 != domain.HandsSHA256("mw-f758y.8", linger) {
		t.Fatalf("expected the linger step with its hash, got %+v", first)
	}
	if first.Ran == nil || *first.Ran != (application.HandsRan{At: "2026-09-28T12:03:00Z", Exit: 0, Host: "desktop"}) {
		t.Fatalf("expected linger's run, got %+v", first.Ran)
	}
	if second.Ran != nil || second.SHA256 != domain.HandsSHA256("mw-f758y.8", restart) {
		t.Fatalf("expected restart with its hash and no run, got %+v", second)
	}
	raw, _ := json.Marshal(hands)
	if !strings.Contains(string(raw), `"steps":[{"id":"linger","host":"desktop","as":"root","run":"loginctl enable-linger jwhite","way_back":"loginctl disable-linger jwhite","sha256":"`) ||
		strings.Count(string(raw), `"ran":`) != 1 {
		t.Fatalf("expected §17's step shape, ran only once run, got %s", raw)
	}
	for _, n := range doc.Needs {
		if n.Kind != "hands" && n.Steps != nil {
			t.Fatalf("expected steps only on a hands need, got %+v", n)
		}
	}
}

// A hitl bead whose every hands step has run with exit 0 no longer waits on
// his hands, only on the Mayor's acceptance check: it leaves the hands needs.
// A step that failed or has not run keeps it; a hitl bead with no steps at
// all keeps it as before.
func TestPosternViewHandsNeedLeavesOnceEveryStepRanWithExitZero(t *testing.T) {
	ranZero := `{"at":"2026-09-28T12:03:00Z","exit":0,"host":"desktop"}`
	ranOne := `{"at":"2026-09-28T12:03:00Z","exit":1,"host":"desktop"}`
	cases := []struct {
		name  string
		steps []string
		ran   map[string]string
		want  bool
	}{
		{"one step ran with exit 0", []string{"a"}, map[string]string{"a": ranZero}, false},
		{"two steps both ran with exit 0", []string{"a", "b"}, map[string]string{"a": ranZero, "b": ranZero}, false},
		{"one step ran with exit 1", []string{"a"}, map[string]string{"a": ranOne}, true},
		{"one step has not run", []string{"a"}, nil, true},
		{"one of two has not run", []string{"a", "b"}, map[string]string{"a": ranZero}, true},
		{"one of two failed", []string{"a", "b"}, map[string]string{"a": ranZero, "b": ranOne}, true},
		{"no steps at all", nil, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			tracker := apptest.NewFakeTracker()
			liveEpic(tracker, "mw-f758y", domain.Path{})
			tracker.AddStory("mw-f758y", domain.Story{ID: "mw-f758y.8", Title: "Hands"})
			mustDo(t, tracker.SetLabels("mw-f758y.8", "hitl"))
			var records []application.HandsStepRecord
			for _, id := range tc.steps {
				records = append(records, application.HandsStepRecord{HandsStep: domain.HandsStep{ID: id, Host: "desktop", As: "user", Run: "true"}})
			}
			if records != nil {
				raw, _ := json.Marshal(records)
				mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey("mw-f758y.8"), string(raw)))
			}
			for id, ran := range tc.ran {
				mustDo(t, tracker.SetNote(ctx, application.HandsRanKey("mw-f758y.8", id), ran))
			}

			doc := viewDoc(t, tracker)

			var got bool
			for _, n := range doc.Needs {
				if n.Kind == "hands" && n.Bead == "mw-f758y.8" {
					got = true
				}
			}
			if got != tc.want {
				t.Fatalf("expected a hands need: %v, got %v (needs %+v)", tc.want, got, doc.Needs)
			}
		})
	}
}

// A demo bead is filed labelled demo and hitl so dispatch leaves it alone, but
// it is his to look at once: it gets the demo card only, and a hands card as
// well only when it carries a hands step. A hitl bead without the demo label
// keeps its hands card.
func TestPosternViewADemoBeadGetsAHandsNeedOnlyWhenItHasAHandsStep(t *testing.T) {
	cases := []struct {
		name   string
		labels []string
		step   bool
		want   []string
	}{
		{"demo and hitl, no hands step", []string{"demo", "hitl"}, false, []string{"demo"}},
		{"demo and hitl, one step not yet run", []string{"demo", "hitl"}, true, []string{"demo", "hands"}},
		{"hitl alone, no hands step", []string{"hitl"}, false, []string{"hands"}},
		{"demo alone", []string{"demo"}, false, []string{"demo"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			tracker := apptest.NewFakeTracker()
			liveEpic(tracker, "mw-a", domain.Path{})
			tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Show it"})
			mustDo(t, tracker.SetLabels("mw-a.1", tc.labels...))
			if tc.step {
				raw, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: domain.HandsStep{ID: "s", Host: "desktop", As: "user", Run: "true"}}})
				mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey("mw-a.1"), string(raw)))
			}

			doc := viewDoc(t, tracker)

			var got []string
			for _, n := range doc.Needs {
				if n.Bead == "mw-a.1" {
					got = append(got, n.Kind)
				}
			}
			sort.Strings(got)
			want := append([]string(nil), tc.want...)
			sort.Strings(want)
			if !equalStrings(got, want) {
				t.Fatalf("expected the needs %v on the bead, got %v", want, got)
			}
		})
	}
}

// A hands or demo need that is not ready says what it waits on and is marked
// not ready, so the app offers neither Approve nor Done; a ready one is as it
// always was.
func TestPosternViewNeedNotReadyNamesWhatItWaitsOn(t *testing.T) {
	ctx := context.Background()
	oneStep := func(t *testing.T, tracker *apptest.FakeTracker, bead string) {
		raw, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: domain.HandsStep{ID: "a", Host: "desktop", As: "user", Run: "true"}}})
		mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey(bead), string(raw)))
	}
	build := func(t *testing.T, label string, blocked, closeBlocker, steps bool) application.PosternViewNeed {
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Wire the relay"})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Flash the board"})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "The card"})
		mustDo(t, tracker.SetLabels("mw-a.3", label))
		if blocked {
			tracker.Needs("mw-a.3", "mw-a.1", "mw-a.2")
			if closeBlocker {
				closedAt(t, tracker, "mw-a.1", viewNow.Add(-time.Hour))
				closedAt(t, tracker, "mw-a.2", viewNow.Add(-time.Hour))
			}
		}
		if steps {
			oneStep(t, tracker, "mw-a.3")
		}
		kind := "hands"
		if label == "demo" {
			kind = "demo"
		}
		return viewNeed(t, viewDoc(t, tracker), kind, "mw-a.3")
	}

	t.Run("hands with no steps waits on the Mayor to write them", func(t *testing.T) {
		n := build(t, "hitl", false, false, false)
		if !n.NotReady || !equalStrings(n.WaitingOn, []string{"the Mayor to write the steps"}) ||
			n.Text != "Not ready yet: waiting on the Mayor to write the steps" {
			t.Fatalf("expected a not-ready need waiting on the Mayor, got %+v", n)
		}
		if len(n.Options) != 0 {
			t.Fatalf("expected no action on a not-ready need, got %v", n.Options)
		}
	})
	t.Run("hands with steps but an open blocker names the blocker's title", func(t *testing.T) {
		n := build(t, "hitl", true, false, true)
		if !n.NotReady || !equalStrings(n.WaitingOn, []string{"Wire the relay", "Flash the board"}) ||
			n.Text != "Not ready yet: waiting on Wire the relay, Flash the board" {
			t.Fatalf("expected a not-ready need naming both blockers, got %+v", n)
		}
	})
	t.Run("hands with no steps and an open blocker names the blockers and the Mayor", func(t *testing.T) {
		n := build(t, "hitl", true, false, false)
		if !n.NotReady || !equalStrings(n.WaitingOn, []string{"Wire the relay", "Flash the board", "the Mayor to write the steps"}) {
			t.Fatalf("expected the blockers then the Mayor, got %+v", n)
		}
	})
	t.Run("demo with an open blocker is not ready", func(t *testing.T) {
		n := build(t, "demo", true, false, false)
		if !n.NotReady || !equalStrings(n.WaitingOn, []string{"Wire the relay", "Flash the board"}) ||
			n.Text != "Not ready yet: waiting on Wire the relay, Flash the board" || len(n.Options) != 0 {
			t.Fatalf("expected a not-ready demo naming both blockers, got %+v", n)
		}
	})
	t.Run("demo with no blocker is ready as today", func(t *testing.T) {
		n := build(t, "demo", false, false, false)
		if n.NotReady || n.WaitingOn != nil {
			t.Fatalf("expected a ready demo, got %+v", n)
		}
	})
	t.Run("hands with the blockers closed and a step is ready as today", func(t *testing.T) {
		n := build(t, "hitl", true, true, true)
		if n.NotReady || n.WaitingOn != nil || len(n.Steps) != 1 {
			t.Fatalf("expected a ready hands need with its step, got %+v", n)
		}
		raw, _ := json.Marshal(n)
		if strings.Contains(string(raw), "not_ready") || strings.Contains(string(raw), "waiting_on") {
			t.Fatalf("expected a ready need to carry neither field, got %s", raw)
		}
	})
}

// A stale need's since is when it went stale, so it sorts by that; and only a
// need past its window reads its comments.
func TestPosternViewStaleNeedSortsBySinceItWentStaleAndReadsItsComments(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	at := viewNow.Add(-4 * 24 * time.Hour)
	for _, id := range []string{"mw-a.1", "mw-a.2"} {
		tracker.AddStory("mw-a", domain.Story{ID: id, Title: "Story " + id})
		mustDo(t, tracker.SetCreated(id, at))
		mustDo(t, tracker.CommentOnStory(context.Background(), id, "a word"))
	}
	mustDo(t, tracker.SetLabels("mw-a.1", "hitl"))
	fileOneStep(t, tracker, "mw-a.1")
	mustDo(t, tracker.SetLabels("mw-a.2", "demo"))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.3", Title: "Young hands"})
	mustDo(t, tracker.SetLabels("mw-a.3", "hitl"))
	mustDo(t, tracker.SetCreated("mw-a.3", viewNow.Add(-time.Hour)))
	mustDo(t, tracker.CommentOnStory(context.Background(), "mw-a.3", "a word"))
	// It has a step, so its comments are not read for a BY HAND instruction.
	raw, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: domain.HandsStep{ID: "a", Host: "desktop", As: "user", Run: "true"}}})
	mustDo(t, tracker.SetNote(context.Background(), application.HandsStepsKey("mw-a.3"), string(raw)))

	doc := viewDoc(t, tracker)

	// The stale need's since is created + 3 days, a day after the demo's.
	if got, want := viewNeeds(doc), []string{"demo:mw-a.2", "stale:mw-a.1", "hands:mw-a.3"}; !equalStrings(got, want) {
		t.Fatalf("expected needs %v, got %v", want, got)
	}
	if reads := tracker.CommentReads("mw-a.3"); reads != 0 {
		t.Fatalf("expected no comment read for a hands need inside its window, got %d", reads)
	}
	if reads := tracker.CommentReads("mw-a.1"); reads != 1 {
		t.Fatalf("expected one comment read for the stale need, got %d", reads)
	}
}

// A step's why rides to the app on steps[].ran.why, only when it has one.
func TestPosternViewHandsStepCarriesWhyItFailed(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-f758y", domain.Path{})
	tracker.AddStory("mw-f758y", domain.Story{ID: "mw-f758y.8", Title: "Reload nginx"})
	mustDo(t, tracker.SetLabels("mw-f758y.8", "hitl"))
	steps, _ := json.Marshal([]application.HandsStepRecord{
		{HandsStep: domain.HandsStep{ID: "dry", Host: "vps", As: "user", Run: "nginx -t"}},
		{HandsStep: domain.HandsStep{ID: "ok", Host: "vps", As: "user", Run: "true"}},
	})
	mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey("mw-f758y.8"), string(steps)))
	mustDo(t, tracker.SetNote(ctx, application.HandsRanKey("mw-f758y.8", "dry"), `{"at":"2026-09-29T18:52:00Z","exit":-1,"host":"vps","why":"the step could not be started: root"}`))
	mustDo(t, tracker.SetNote(ctx, application.HandsRanKey("mw-f758y.8", "ok"), `{"at":"2026-09-29T18:52:00Z","exit":0,"host":"vps"}`))

	hands := viewNeed(t, viewDoc(t, tracker), "hands", "mw-f758y.8")

	raw, _ := json.Marshal(hands.Steps)
	if !strings.Contains(string(raw), `"ran":{"at":"2026-09-29T18:52:00Z","exit":-1,"host":"vps","why":"the step could not be started: root"}`) ||
		strings.Count(string(raw), `"why"`) != 1 {
		t.Fatalf("expected why on the failed step only, got %s", raw)
	}
}

// Only a comment that begins with VERIFIED marks a landing checked: a
// Builder's closing comment saying it VERIFIED by running the tests, and a
// NOT VERIFIED or UNVERIFIED, leave the verify need standing, while the
// Mayor's and the Governor's marks (leading white space allowed) clear it
// (mw-gq6.152).
func TestPosternViewOnlyACommentBeginningVERIFIEDClearsAVerifyNeed(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	comments := []struct{ id, text string }{
		{"mw-a.1", "Done. VERIFIED by running: make test ./... passed."},
		{"mw-a.2", "VERIFIED by the Mayor's check of the landing."},
		{"mw-a.3", "  \n\tVERIFIED by the Mayor's check of the landing."},
		{"mw-a.4", "NOT VERIFIED yet."},
		{"mw-a.5", "UNVERIFIED: nobody looked."},
	}
	for _, c := range comments {
		tracker.AddStory("mw-a", domain.Story{ID: c.id, Title: "Landed " + c.id})
		closedAt(t, tracker, c.id, viewNow.Add(-time.Hour))
		mustDo(t, tracker.CommentOnStory(ctx, c.id, "HOW TO CHECK IT: 1. Open the app."))
		mustDo(t, tracker.CommentOnStory(ctx, c.id, c.text))
	}

	doc := viewDoc(t, tracker)

	viewNeed(t, doc, "verify", "mw-a.1")
	viewLacksNeed(t, doc, "verify", "mw-a.2")
	viewLacksNeed(t, doc, "verify", "mw-a.3")
	viewNeed(t, doc, "verify", "mw-a.4")
	viewNeed(t, doc, "verify", "mw-a.5")
}

// A story closed without landing, dropped on his word, is not a landing for
// him to check: only a story mw next landed, which it records as run:landed,
// makes a verify need.
func TestPosternViewADroppedStoryMakesNoVerifyNeed(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Landed"})
	closedAt(t, tracker, "mw-a.1", viewNow.Add(-time.Hour))
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Dropped"})
	droppedAt(t, tracker, "mw-a.2", viewNow.Add(-time.Hour))

	doc := viewDoc(t, tracker)

	viewNeed(t, doc, "verify", "mw-a.1")
	viewLacksNeed(t, doc, "verify", "mw-a.2")
}

// snapshotting is a tracker that offers a snapshot of itself, as the beads
// gateway does, and counts how often it was asked for one.
type snapshotting struct {
	*apptest.FakeTracker
	snap  application.WorkTracker
	taken int
	err   error // what taking a snapshot fails with, when set
}

func (s *snapshotting) Snapshot(context.Context) (application.WorkTracker, error) {
	s.taken++
	if s.err != nil {
		return nil, s.err
	}
	return s.snap, nil
}

// mw-jrx0s.17: a tracker that can hand out a snapshot is read through it, once
// per build, and not at all through its own per-call reads.
func TestPosternViewReadsThroughTheTrackersSnapshotWhenItOffersOne(t *testing.T) {
	fill := func() *apptest.FakeTracker {
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "one"})
		return tracker
	}
	live, snap := fill(), fill()
	offering := &snapshotting{FakeTracker: live, snap: snap}

	doc, err := application.PosternView{
		Tracker: offering, Notes: live, Host: "desktop", Now: func() time.Time { return viewNow },
	}.Build(context.Background())
	if err != nil {
		t.Fatalf("building the view: %v", err)
	}
	viewBead(t, doc, "mw-a.1")

	if offering.taken != 1 {
		t.Errorf("expected one snapshot per build, got %d", offering.taken)
	}
	if calls := snap.ShowEpicsCalls(); calls != 1 {
		t.Errorf("expected the view read through the snapshot, got %d ShowEpics calls on it", calls)
	}
	if calls := live.ShowEpicsCalls(); calls != 0 {
		t.Errorf("expected the tracker's own reads left alone, got %d ShowEpics calls", calls)
	}
}

// The follower runs the view on every beads change, and every run is a new
// sealed file with a new ETag the Governor's phone downloads again: with a
// memo, a run whose view differs from the last written only in written_at
// writes nothing, and one whose view changed writes again.
func TestPosternViewRunWritesOnlyWhenTheViewChangedApartFromWrittenAt(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Do it"})
	cipher := apptest.NewFakeCipher()
	file := apptest.NewFakeSnapshotFile("/state/postern/view.b64")
	clock := viewNow
	var out strings.Builder
	memo := &application.PosternViewMemo{}
	run := func() {
		t.Helper()
		_, err := application.PosternView{
			Tracker: tracker, Notes: tracker, Cipher: cipher, File: file,
			GovernorKey: "governor-pubkey-hex", Host: "desktop", Memo: memo,
			Now: func() time.Time { return clock }, Out: &out,
		}.Run(ctx)
		if err != nil {
			t.Fatalf("running the view: %v", err)
		}
	}

	run()
	if file.Writes() != 1 {
		t.Fatalf("expected the first run to write, got %d writes", file.Writes())
	}
	first := file.Written()
	wrote := out.String()

	clock = clock.Add(5 * time.Second)
	run()
	if file.Writes() != 1 || string(file.Written()) != string(first) {
		t.Fatalf("expected an unchanged view to leave the file alone, got %d writes", file.Writes())
	}
	if out.String() != wrote {
		t.Fatalf("expected a skipped run to say nothing, got %q after %q", out.String(), wrote)
	}

	mustDo(t, tracker.SetStatus("mw-a.1", apptest.StatusInProgress))
	clock = clock.Add(5 * time.Second)
	run()
	if file.Writes() != 2 {
		t.Fatalf("expected a changed bead to write the view again, got %d writes", file.Writes())
	}
	var opened application.PosternViewDoc
	if err := application.OpenPosternDoc(cipher, "any-private-key", string(file.Written()), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.WrittenAt != clock.Format(time.RFC3339) {
		t.Fatalf("expected the new view stamped %s, got %s", clock.Format(time.RFC3339), opened.WrittenAt)
	}

	clock = clock.Add(5 * time.Second)
	run()
	if file.Writes() != 2 {
		t.Fatalf("expected the changed view, once written, to be left alone, got %d writes", file.Writes())
	}
}

// A write that failed is not remembered, so the next run tries again.
func TestPosternViewRunRetriesAWriteThatFailedEvenWhenTheViewIsUnchanged(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	file := apptest.NewFakeSnapshotFile("/state/postern/view.b64")
	memo := &application.PosternViewMemo{}
	view := application.PosternView{
		Tracker: tracker, Notes: tracker, Cipher: apptest.NewFakeCipher(), File: file,
		GovernorKey: "governor-pubkey-hex", Host: "desktop", Memo: memo,
		Now: func() time.Time { return viewNow },
	}

	file.Err = fmt.Errorf("disk full")
	if _, err := view.Run(ctx); err == nil {
		t.Fatal("expected the failed write to be reported")
	}
	file.Err = nil
	if _, err := view.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if file.Writes() != 1 {
		t.Fatalf("expected the retry to write, got %d writes", file.Writes())
	}
}

// A cloud box the factory destroyed leaves its last_sync note behind; the
// view leaves it out of its hosts, so that Postern shows no red chip for a
// teardown that was planned (mw-ev7oyy.45). A box up but silent is still
// listed, and so is one made again under the same name.
func TestPosternViewHostsLeaveOutADestroyedCloudBox(t *testing.T) {
	ctx := context.Background()
	stale := viewNow.Add(-4 * time.Hour).Format(time.RFC3339)
	fresh := viewNow.Add(-time.Minute).Format(time.RFC3339)
	// A box is made before the notes it is read by: its Up is hours back.
	madeBefore := viewNow.Add(-5 * time.Hour)
	cases := []struct {
		name  string
		book  *apptest.FakeCloudBook
		notes map[string]string
		want  []string
	}{
		{"destroyed box is left out", &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud2", Up: madeBefore}}}},
			map[string]string{"cloud1": stale, "cloud2": stale, "laptop": stale},
			[]string{"cloud2@2026-09-28T08:00:00Z", "desktop@", "laptop@2026-09-28T08:00:00Z"}},
		{"box up but silent still shows", &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud1", Up: madeBefore}}}},
			map[string]string{"cloud1": stale},
			[]string{"cloud1@2026-09-28T08:00:00Z", "desktop@"}},
		{"box made again under the same name shows", &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud1", Up: madeBefore, Making: true}}}},
			map[string]string{"cloud1": fresh},
			[]string{"cloud1@2026-09-28T11:59:00Z", "desktop@"}},
		{"a live box shows", &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud3", Up: madeBefore}}}},
			map[string]string{"cloud3": fresh},
			[]string{"cloud3@2026-09-28T11:59:00Z", "desktop@"}},
		{"box made after its last sync note shows no sync", &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud1", Up: viewNow.Add(-time.Hour)}}}},
			map[string]string{"cloud1": stale},
			[]string{"cloud1@", "desktop@"}},
		{"a host that is no cloud box is never left out", &apptest.FakeCloudBook{},
			map[string]string{"cloudy": stale, "vps": stale},
			[]string{"cloudy@2026-09-28T08:00:00Z", "desktop@", "vps@2026-09-28T08:00:00Z"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tracker := apptest.NewFakeTracker()
			for host, at := range c.notes {
				mustDo(t, tracker.SetNote(ctx, application.LastSyncKey(host), at))
			}
			doc, err := application.PosternView{
				Tracker: tracker, Notes: tracker, Host: "desktop", Cloud: c.book,
				Now: func() time.Time { return viewNow },
			}.Build(ctx)
			if err != nil {
				t.Fatalf("building the view: %v", err)
			}
			var hosts []string
			for _, h := range doc.Hosts {
				hosts = append(hosts, h.Name+"@"+h.LastSync)
			}
			if !equalStrings(hosts, c.want) {
				t.Fatalf("expected hosts %v, got %v", c.want, hosts)
			}
		})
	}

	// A box made after its last sync note raises no "last synced" need, though
	// work is pathed to it: the note is the destroyed box's.
	t.Run("box made after its last sync note raises no need", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{Rig: "millwright", Branch: "main"})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "On the box", Overrides: domain.Path{Host: "cloud1"}})
		mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("cloud1"), stale))
		book := &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{{Name: "cloud1", Up: viewNow.Add(-time.Hour)}}}}
		doc, err := application.PosternView{
			Tracker: tracker, Notes: tracker, Host: "desktop", Cloud: book,
			Now: func() time.Time { return viewNow },
		}.Build(ctx)
		if err != nil {
			t.Fatalf("building the view: %v", err)
		}
		for _, n := range doc.Needs {
			if n.Kind == "alarm" {
				t.Fatalf("expected no alarm for a box made after its last sync note, got %+v", n)
			}
		}
		for _, h := range doc.Hosts {
			if h.Name == "cloud1" && h.LastSync != "" {
				t.Fatalf("expected no last sync for cloud1, got %q", h.LastSync)
			}
		}
	})
}

// A hands need with a step for a host the factory has no [hands_hosts] route to
// says why it offers no Approve, in words he can read, and waits on the Mayor;
// a step for a reachable host, or a view told nothing of routes, is as it was
// (mw-gq6.584).
func TestPosternViewHandsNeedWithNoRouteSaysWhyThereIsNoApprove(t *testing.T) {
	ctx := context.Background()
	build := func(t *testing.T, host string, reaches func(string) bool) application.PosternViewNeed {
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Rebuild the boxes"})
		mustDo(t, tracker.SetLabels("mw-a.1", "hitl"))
		raw, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: domain.HandsStep{ID: "rebuild", Host: host, As: "user", Run: "true"}}})
		mustDo(t, tracker.SetNote(ctx, application.HandsStepsKey("mw-a.1"), string(raw)))
		doc, err := application.PosternView{Tracker: tracker, Notes: tracker, Host: "laptop", Reaches: reaches,
			Now: func() time.Time { return viewNow }}.Build(ctx)
		mustDo(t, err)
		return viewNeed(t, doc, "hands", "mw-a.1")
	}
	reaches := application.HandsReaches("laptop", map[string]string{"desktop": "ssh desktop"})

	t.Run("a host with no route is not ready and says why", func(t *testing.T) {
		n := build(t, "cloud1", reaches)
		want := "no Approve: the factory cannot reach cloud1 (no [hands_hosts] entry for it); the Mayor adds the route, or run it by hand"
		if !n.NotReady || n.WaitsFor != application.PosternWaitsMayor || !equalStrings(n.WaitingOn, []string{want}) ||
			n.Text != "Not ready yet: waiting on "+want || len(n.Options) != 0 {
			t.Fatalf("expected a not-ready need waiting on the Mayor with the reason, got %+v", n)
		}
	})
	t.Run("a host with a route offers Approve as before", func(t *testing.T) {
		if n := build(t, "desktop", reaches); n.NotReady || n.WaitingOn != nil {
			t.Fatalf("expected a ready need, got %+v", n)
		}
	})
	t.Run("this host needs no route", func(t *testing.T) {
		if n := build(t, "laptop", reaches); n.NotReady {
			t.Fatalf("expected a ready need, got %+v", n)
		}
	})
	t.Run("a view told nothing of routes judges none", func(t *testing.T) {
		if n := build(t, "cloud1", nil); n.NotReady {
			t.Fatalf("expected a ready need, got %+v", n)
		}
	})
}

// One bead makes one card: a standing question note makes the question need
// alone, and a hands bead nobody wrote a step for waits on the Mayor at any
// age, where one with a step goes stale on his line.
func TestPosternViewOneBeadMakesOneCard(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	old := viewNow.Add(-5 * 24 * time.Hour)
	for _, id := range []string{"mw-a.1", "mw-a.2", "mw-a.3", "mw-a.4"} {
		tracker.AddStory("mw-a", domain.Story{ID: id, Title: "Story " + id})
		mustDo(t, tracker.SetCreated(id, old))
		mustDo(t, tracker.SetLabels(id, "hitl"))
	}
	// mw-a.1 stands on a question; mw-a.2 has no step; mw-a.3 has a step;
	// mw-a.4 has no step but a BY HAND comment.
	mustDo(t, tracker.SetNote(ctx, application.PosternQuestionKey("mw-a.1"), "txid-mw-a.1"))
	fileOneStep(t, tracker, "mw-a.3")
	mustDo(t, tracker.CommentOnStory(ctx, "mw-a.4", "BY HAND: switch it off"))

	doc := viewDoc(t, tracker)

	if got, want := viewNeeds(doc), []string{"hands:mw-a.2", "question:mw-a.1", "stale:mw-a.3", "stale:mw-a.4"}; !equalStrings(sortedCopy(got), want) {
		t.Fatalf("expected needs %v, got %v", want, got)
	}
	n := viewNeed(t, doc, "hands", "mw-a.2")
	if n.WaitsFor != application.PosternWaitsMayor || !n.NotReady {
		t.Fatalf("expected the hands bead with no step to wait on the Mayor, got %+v", n)
	}
	if s := viewNeed(t, doc, "stale", "mw-a.3"); s.WaitsFor != application.PosternWaitsYou {
		t.Fatalf("expected the stale need of the bead with a step to wait on him, got %+v", s)
	}
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// fileOneStep files one unrun hands step on bead.
func fileOneStep(t *testing.T, tracker *apptest.FakeTracker, bead string) {
	t.Helper()
	raw, _ := json.Marshal([]application.HandsStepRecord{{HandsStep: domain.HandsStep{ID: "a", Host: "desktop", As: "user", Run: "true"}}})
	mustDo(t, tracker.SetNote(context.Background(), application.HandsStepsKey(bead), string(raw)))
}

// needsCountsDoc is a view holding needs of every kind, waiting on him and on
// the Mayor, some of them folded.
func needsCountsDoc() application.PosternViewDoc {
	need := func(kind, bead, waits string, folded bool) application.PosternViewNeed {
		return application.PosternViewNeed{Kind: kind, Bead: bead, Title: "Secret title of " + bead, Text: "Secret text of " + bead, WaitsFor: waits, Folded: folded}
	}
	return application.PosternViewDoc{Needs: []application.PosternViewNeed{
		need(application.PosternNeedVerify, "mw-n.1", application.PosternWaitsYou, false),
		need(application.PosternNeedVerify, "mw-n.2", application.PosternWaitsYou, false),
		need(application.PosternNeedVerify, "mw-n.3", application.PosternWaitsYou, true),
		need(application.PosternNeedStale, "mw-n.4", application.PosternWaitsYou, false),
		need(application.PosternNeedApprove, "mw-n.5", application.PosternWaitsYou, false),
		need(application.PosternNeedApprove, "mw-n.6", application.PosternWaitsMayor, false),
		need(application.PosternNeedDemo, "mw-n.7", application.PosternWaitsYou, false),
		need(application.PosternNeedQuestion, "mw-n.8", application.PosternWaitsYou, false),
		need(application.PosternNeedHands, "mw-n.9", application.PosternWaitsYou, false),
		need(application.PosternNeedHands, "mw-n.10", application.PosternWaitsMayor, false),
		need(application.PosternNeedHands, "mw-n.11", application.PosternWaitsFactory, false),
		need(application.PosternNeedDecision, "mw-n.12", application.PosternWaitsYou, false),
	}}
}

func TestPosternNeedsCountsFollowTheBadgeRule(t *testing.T) {
	counts := application.CountPosternNeeds(needsCountsDoc(), viewNow)
	if counts.You.Total != 8 {
		t.Errorf("you total = %d, want 8 (the folded verify and the other waiters are not his)", counts.You.Total)
	}
	want := map[string]int{"verify": 2, "stale": 1, "approve": 1, "demo": 1, "question": 1, "hands": 1, "decision": 1}
	if !reflect.DeepEqual(counts.You.Kinds, want) {
		t.Errorf("you kinds = %v, want %v", counts.You.Kinds, want)
	}
	if counts.Mayor.Total != 2 || counts.Mayor.Kinds["approve"] != 1 || counts.Mayor.Kinds["hands"] != 1 {
		t.Errorf("mayor counts = %+v, want 2: an approve and a hands", counts.Mayor)
	}
	if counts.WrittenAt != viewNow.UTC().Format(time.RFC3339) {
		t.Errorf("written_at = %q", counts.WrittenAt)
	}
}

func TestRunWritesTheNeedsCountsBesideTheViewWithNoBeadIDOrText(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	cipher := apptest.NewFakeCipher()
	file := apptest.NewFakeSnapshotFile("/state/postern/view.b64")
	counts := apptest.NewFakeSnapshotFile("/state/postern/" + application.PosternNeedsCountsFile)
	view := application.PosternView{
		Tracker: tracker, Notes: tracker, Cipher: cipher, File: file, CountsFile: counts,
		GovernorKey: "governor-pubkey-hex", Host: "desktop", Now: func() time.Time { return viewNow },
	}
	doc, err := view.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(counts.Written()) == 0 {
		t.Fatal("no counts file was written")
	}
	var got application.PosternNeedsCounts
	if err := json.Unmarshal(counts.Written(), &got); err != nil {
		t.Fatalf("the counts file is not JSON: %v", err)
	}
	if want := application.CountPosternNeeds(doc, viewNow); !reflect.DeepEqual(got, want) {
		t.Errorf("counts file = %+v, want %+v", got, want)
	}

	// the counts of a view with needs of each kind hold no bead id, title or text
	raw, err := application.PosternNeedsCountsJSON(needsCountsDoc(), viewNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"mw-n", "Secret", "title", "bead"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the counts file holds %q: %s", leak, raw)
		}
	}
}

func TestRunWritesTheNeedsCountsEvenWhenTheMemoSkipsTheView(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{})
	file := apptest.NewFakeSnapshotFile("/state/postern/view.b64")
	counts := apptest.NewFakeSnapshotFile("/state/postern/needs-counts.json")
	now := viewNow
	view := application.PosternView{
		Tracker: tracker, Notes: tracker, Cipher: apptest.NewFakeCipher(), File: file, CountsFile: counts,
		GovernorKey: "governor-pubkey-hex", Host: "desktop", Memo: &application.PosternViewMemo{},
		Now: func() time.Time { return now },
	}
	if _, err := view.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := string(counts.Written())
	now = now.Add(time.Hour)
	if _, err := view.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if string(counts.Written()) == first {
		t.Errorf("the counts file kept its written_at while the view was skipped: %s", first)
	}
}

func TestNeedsCountsPathIsBesideTheView(t *testing.T) {
	if got := application.PosternNeedsCountsPath("/state/postern/view.b64"); got != "/state/postern/needs-counts.json" {
		t.Errorf("path = %q", got)
	}
}

// A host the Governor retired (retired_hosts) is no place a dispatch starts a
// story, so the Map's Up next lists no group for it, though its old sync note
// still names it (mw-gq6.1164). A host=auto story is listed under each live
// host, since a dispatch on any of them would start it.
func TestTheViewListsNoUpNextForARetiredHost(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-r", domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: domain.HostAuto,
	})
	for _, id := range []string{"mw-r.1", "mw-r.2"} {
		tracker.AddStory("mw-r", domain.Story{ID: id, Title: "Story " + id})
	}
	for _, host := range []string{"laptop", "cloud4", "desktop"} {
		if err := tracker.SetNote(context.Background(), "host."+host+".last_sync", viewNow.Format(application.LastSyncFormat)); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := application.PosternView{
		Tracker: tracker,
		Notes:   tracker,
		Host:    "laptop",
		Retired: []string{"desktop", "vps"},
		Now:     func() time.Time { return viewNow },
	}.Build(context.Background())
	if err != nil {
		t.Fatalf("building the view: %v", err)
	}
	upNext := map[string]int{}
	for _, h := range doc.Hosts {
		upNext[h.Name] = len(h.UpNext)
	}
	if upNext["laptop"] != 2 || upNext["cloud4"] != 2 {
		t.Fatalf("expected the live hosts to list the two stories, got %v", upNext)
	}
	if n := upNext["desktop"]; n != 0 {
		t.Fatalf("expected no Up next group for the retired desktop, got %d stories (hosts %+v)", n, doc.Hosts)
	}
}

// A host the Governor retired (retired_hosts) is no host the Map lists, though
// its old sync note still names it and a story is still pathed to it: it
// raises no "has not synced" alarm either (mw-gq6.1178).
func TestTheViewLeavesARetiredHostOut(t *testing.T) {
	tracker := aHostSyncedLongAgoHoldingAClaim(t)
	syncedAt(t, tracker, "laptop", 0)
	doc, err := application.PosternView{
		Tracker: tracker,
		Notes:   tracker,
		Host:    "laptop",
		Retired: []string{"cloud2"},
		Now:     func() time.Time { return statusNow },
	}.Build(context.Background())
	if err != nil {
		t.Fatalf("building the view: %v", err)
	}
	for _, h := range doc.Hosts {
		if h.Name == "cloud2" {
			t.Fatalf("expected no retired host in the Map's hosts, got %+v", doc.Hosts)
		}
	}
	if len(doc.Hosts) != 1 || doc.Hosts[0].Name != "laptop" {
		t.Fatalf("expected the live laptop to stay listed, got %+v", doc.Hosts)
	}
	for _, need := range doc.Needs {
		if need.Kind == application.PosternNeedAlarm {
			t.Fatalf("expected no not-synced alarm for a retired host, got %+v", need)
		}
	}
}

// A host that gives way to the Governor at his screen (its give-way note
// stands) is not down, however old its last sync: its chip says it gives way
// and why, and it raises no "has not synced" alarm (mw-gq6.1962).
func TestPosternViewHostChipOfAHostThatGivesWay(t *testing.T) {
	ctx := context.Background()
	staleSync := viewNow.Add(-8 * time.Hour).Format(application.LastSyncFormat)
	note := application.GiveWayNote{Since: viewNow.Add(-9 * time.Hour), By: "windows-unlock", Seen: viewNow.Add(-time.Minute)}
	build := func(t *testing.T, giveWay string) application.PosternViewDoc {
		t.Helper()
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{Rig: "millwright", Branch: "main"})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "On the laptop", Overrides: domain.Path{Host: "laptop"}})
		mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("laptop"), staleSync))
		if giveWay != "" {
			mustDo(t, tracker.SetNote(ctx, application.GiveWayKey("laptop"), giveWay))
		}
		return viewDoc(t, tracker)
	}
	chip := func(t *testing.T, doc application.PosternViewDoc) application.PosternViewHost {
		t.Helper()
		for _, h := range doc.Hosts {
			if h.Name == "laptop" {
				return h
			}
		}
		t.Fatalf("expected the laptop among the hosts, got %+v", doc.Hosts)
		return application.PosternViewHost{}
	}
	alarms := func(doc application.PosternViewDoc) int {
		n := 0
		for _, need := range doc.Needs {
			if need.Kind == "alarm" {
				n++
			}
		}
		return n
	}

	t.Run("a standing note says it gives way and is not down", func(t *testing.T) {
		doc := build(t, note.String())
		h := chip(t, doc)
		if h.Chip != "gives way (windows-unlock)" || h.Down || h.GivesWay != "windows-unlock" {
			t.Fatalf("expected the chip 'gives way (windows-unlock)', not down, got %+v", h)
		}
		if h.LastSync != "2026-09-28T04:00:00Z" {
			t.Fatalf("expected the last sync kept, got %q", h.LastSync)
		}
		if n := alarms(doc); n != 0 {
			t.Fatalf("expected no has-not-synced alarm for a host that gives way, got %+v", doc.Needs)
		}
	})

	t.Run("a note nobody renews is not believed", func(t *testing.T) {
		old := application.GiveWayNote{Since: viewNow.Add(-30 * time.Hour), By: "windows-unlock", Seen: viewNow.Add(-24 * time.Hour)}
		doc := build(t, old.String())
		h := chip(t, doc)
		if h.Chip != "" || h.GivesWay != "" || !h.Down {
			t.Fatalf("expected a stale note to leave the chip as the age, down, got %+v", h)
		}
		if n := alarms(doc); n != 1 {
			t.Fatalf("expected the has-not-synced alarm back, got %+v", doc.Needs)
		}
	})

	t.Run("no note gives the age and is down", func(t *testing.T) {
		doc := build(t, "")
		h := chip(t, doc)
		if h.Chip != "" || h.GivesWay != "" || !h.Down {
			t.Fatalf("expected no chip text, down, got %+v", h)
		}
		if n := alarms(doc); n != 1 {
			t.Fatalf("expected the has-not-synced alarm, got %+v", doc.Needs)
		}
	})

	t.Run("a host synced a minute ago is not down", func(t *testing.T) {
		tracker := apptest.NewFakeTracker()
		mustDo(t, tracker.SetNote(ctx, application.LastSyncKey("laptop"), viewNow.Add(-time.Minute).Format(application.LastSyncFormat)))
		if h := chip(t, viewDoc(t, tracker)); h.Down || h.Chip != "" {
			t.Fatalf("expected a fresh host not down, got %+v", h)
		}
	})
}
