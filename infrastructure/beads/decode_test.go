package beads

// The fixtures here are `bd --json` output captured verbatim from bd, so that
// the decoding is pinned to the shapes bd really prints. The two commands print
// a bead's dependencies differently — show prints the linked beads, ready
// prints the edges — and both have to be survivable.
//
// Captured from 1.0.4 and re-checked against 1.3.0, which prints these same
// fields plus some the factory ignores (revision, heartbeat_at, the *_count
// fields — lease_expires_at is read, mw-gq6.106). 1.3.0 stopped inlining a
// bead's comments and dependents without --include-comments /
// --include-dependents; it still inlines dependencies, which is where a
// story's parent epic is read from.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

const showStoryJSON = `[
  {
    "id": "t-42s.1",
    "title": "A story",
    "acceptance_criteria": "it works",
    "status": "open",
    "priority": 2,
    "issue_type": "task",
    "estimated_minutes": 45,
    "created_at": "2026-09-18T18:08:08Z",
    "created_by": "root",
    "updated_at": "2026-09-18T18:08:08Z",
    "metadata": {
      "model": "haiku"
    },
    "dependencies": [
      {
        "id": "t-42s",
        "title": "An epic",
        "status": "open",
        "priority": 2,
        "issue_type": "epic",
        "metadata": {
          "rig": "millwright",
          "host": "vps",
          "model": "opus",
          "branch": "main",
          "effort": "high",
          "formula": "tdd-feature",
          "harness": "claude"
        },
        "dependency_type": "parent-child"
      }
    ],
    "parent": "t-42s"
  }
]`

const readyStoryJSON = `[
  {
    "id": "t-42s.1",
    "title": "A story",
    "acceptance_criteria": "it works",
    "status": "open",
    "priority": 2,
    "issue_type": "task",
    "estimated_minutes": 45,
    "metadata": {
      "host": "vps",
      "model": "haiku"
    },
    "dependencies": [
      {
        "issue_id": "t-42s.1",
        "depends_on_id": "t-42s",
        "type": "parent-child",
        "created_at": "2026-09-18T18:08:07Z",
        "created_by": "root",
        "metadata": "{}"
      }
    ],
    "dependency_count": 0,
    "parent": "t-42s"
  }
]`

// What `bd list --parent <epic> --all --limit 0 --json` prints for an epic with
// two stories, the second waiting on the first: children newest first, and the
// waiting written as an edge whose type is "blocks". Captured from bd 1.3.0.
const listChildrenJSON = `[
  {
    "id": "t-c3i.2",
    "title": "Story B",
    "acceptance_criteria": "y",
    "status": "deferred",
    "priority": 2,
    "issue_type": "task",
    "created_at": "2026-09-18T22:05:44Z",
    "updated_at": "2026-09-18T22:05:44Z",
    "metadata": {
      "model": "sonnet"
    },
    "dependencies": [
      {
        "issue_id": "t-c3i.2",
        "depends_on_id": "t-c3i",
        "type": "parent-child",
        "created_at": "2026-09-18T22:05:44Z",
        "metadata": "{}"
      },
      {
        "issue_id": "t-c3i.2",
        "depends_on_id": "t-c3i.1",
        "type": "blocks",
        "created_at": "2026-09-18T22:05:44Z",
        "metadata": "{}"
      }
    ],
    "dependency_count": 1,
    "parent": "t-c3i"
  },
  {
    "id": "t-c3i.1",
    "title": "Story A",
    "acceptance_criteria": "x",
    "status": "closed",
    "priority": 2,
    "issue_type": "task",
    "estimated_minutes": 60,
    "created_at": "2026-09-18T22:05:42Z",
    "updated_at": "2026-09-18T22:07:00Z",
    "dependencies": [
      {
        "issue_id": "t-c3i.1",
        "depends_on_id": "t-c3i",
        "type": "parent-child",
        "created_at": "2026-09-18T22:05:42Z",
        "metadata": "{}"
      }
    ],
    "dependency_count": 0,
    "parent": "t-c3i"
  }
]`

// What `bd show` prints for that same second story: the beads it waits on are
// whole beads with a "dependency_type", not edges. Captured from bd 1.3.0,
// trimmed to the fields the factory reads.
const showBlockedStoryJSON = `[
  {
    "id": "t-c3i.2",
    "title": "Story B",
    "status": "deferred",
    "issue_type": "task",
    "created_at": "2026-09-18T22:05:44Z",
    "metadata": { "model": "sonnet" },
    "dependencies": [
      {
        "id": "t-c3i",
        "title": "Epic one",
        "issue_type": "epic",
        "metadata": { "rig": "millwright" },
        "dependency_type": "parent-child"
      },
      {
        "id": "t-c3i.1",
        "title": "Story A",
        "status": "closed",
        "issue_type": "task",
        "dependency_type": "blocks"
      },
      {
        "id": "t-c3i.3",
        "title": "Story C",
        "status": "open",
        "issue_type": "task",
        "dependency_type": "blocks"
      }
    ],
    "parent": "t-c3i"
  }
]`

const errorJSON = `{
  "error": "--days must be at least 1",
  "schema_version": 1
}`

func TestDecodeBeadsReadsAStoryAndItsEmbeddedEpic(t *testing.T) {
	got, err := decodeBeads([]byte(showStoryJSON))
	if err != nil {
		t.Fatalf("decoding a shown story: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one bead, got %d", len(got))
	}

	b := got[0]
	if b.ID != "t-42s.1" || b.Title != "A story" || b.Parent != "t-42s" {
		t.Errorf("expected the story's id, title and parent, got %+v", b)
	}
	if b.Acceptance != "it works" || b.EstimatedMinutes != 45 {
		t.Errorf("expected the acceptance criteria and estimate, got %q and %d", b.Acceptance, b.EstimatedMinutes)
	}
	if got := domain.PathFromMetadata(b.pathMetadata()); got != (domain.Path{Model: domain.ModelHaiku}) {
		t.Errorf("expected only the story's own override, got %+v", got)
	}

	defaults, ok := b.parentPath()
	if !ok {
		t.Fatal("expected the epic embedded in the story's dependencies to be found")
	}
	want := domain.Path{
		Rig:     "millwright",
		Branch:  "main",
		Harness: domain.HarnessClaude,
		Model:   domain.ModelOpus,
		Effort:  domain.EffortHigh,
		Formula: "tdd-feature",
		Host:    "vps",
	}
	if defaults != want {
		t.Fatalf("expected the epic's default path %+v, got %+v", want, defaults)
	}
}

func TestAStoryCarriesItsPriorityAndWhenItWasFiled(t *testing.T) {
	got, err := decodeBeads([]byte(`[
  {"id": "t-a", "title": "Urgent", "status": "open", "priority": 0, "created_at": "2026-09-19T07:06:14Z"},
  {"id": "t-b", "title": "Unranked", "status": "open", "created_at": "not a time"}
]`))
	if err != nil {
		t.Fatalf("decoding two beads: %v", err)
	}

	urgent := got[0].detail(domain.Path{})
	if urgent.Priority != 0 || !urgent.Created.Equal(time.Date(2026, 9, 19, 7, 6, 14, 0, time.UTC)) {
		t.Errorf("expected priority 0 filed at 2026-09-19T07:06:14Z, got %d and %v", urgent.Priority, urgent.Created)
	}

	// Priority 0 is the most urgent there is, so a bead that says nothing about
	// it must not be read as one, and a time that is not a time is no time.
	unranked := got[1].detail(domain.Path{})
	if unranked.Priority != application.DefaultPriority || !unranked.Created.IsZero() {
		t.Errorf("expected the default priority and no creation time, got %d and %v", unranked.Priority, unranked.Created)
	}
}

func TestDecodeBeadsSurvivesTheDependencyEdgeShape(t *testing.T) {
	got, err := decodeBeads([]byte(readyStoryJSON))
	if err != nil {
		t.Fatalf("decoding a ready story: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one bead, got %d", len(got))
	}
	if _, ok := got[0].parentPath(); ok {
		t.Error("expected no epic path from an edge, which carries none")
	}
	if got := domain.PathFromMetadata(got[0].pathMetadata()); got.Host != "vps" {
		t.Errorf("expected the story's own metadata to be read, got %+v", got)
	}
}

func TestDecodeBeadsReportsAnErrorObject(t *testing.T) {
	_, err := decodeBeads([]byte(errorJSON))
	if err == nil {
		t.Fatal("expected bd's error object to be reported as an error")
	}
	if err.Error() != "--days must be at least 1" {
		t.Fatalf("expected bd's own message, got %q", err.Error())
	}
}

func TestDecodeBeadsAcceptsAnEmptyList(t *testing.T) {
	got, err := decodeBeads([]byte("[]\n"))
	if err != nil {
		t.Fatalf("decoding an empty list: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no beads, got %d", len(got))
	}
}

func TestWhatAStoryWaitsOnIsReadFromEitherDependencyShape(t *testing.T) {
	listed, err := decodeBeads([]byte(listChildrenJSON))
	if err != nil {
		t.Fatalf("decoding a listing of an epic's children: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected two beads, got %d", len(listed))
	}
	for _, b := range listed {
		got := b.needs()
		switch b.ID {
		case "t-c3i.2":
			if len(got) != 1 || got[0] != "t-c3i.1" {
				t.Errorf("expected %s to wait on t-c3i.1, got %v", b.ID, got)
			}
		case "t-c3i.1":
			if len(got) != 0 {
				t.Errorf("expected %s to wait on nothing, got %v", b.ID, got)
			}
		}
	}

	// A shown story carries its blockers whole, so a wait on work that is
	// already closed can be — and is — left out: it waits on t-c3i.3, not on
	// the finished t-c3i.1 and not on the epic it hangs from.
	shown, err := decodeBeads([]byte(showBlockedStoryJSON))
	if err != nil {
		t.Fatalf("decoding a shown story: %v", err)
	}
	if got := shown[0].needs(); len(got) != 1 || got[0] != "t-c3i.3" {
		t.Errorf("expected the shown story to wait on t-c3i.3 alone, got %v", got)
	}
	// And the story detail carries it, which is what a tree of an epic reads.
	if got := shown[0].detail(domain.Path{}).Needs; len(got) != 1 || got[0] != "t-c3i.3" {
		t.Errorf("expected the story detail to carry what it waits on, got %v", got)
	}
}

func TestChildrenComeBackInTheOrderTheyWereFiled(t *testing.T) {
	listed, err := decodeBeads([]byte(listChildrenJSON))
	if err != nil {
		t.Fatalf("decoding a listing of an epic's children: %v", err)
	}
	ordered := inFiledOrder(listed)
	if ordered[0].ID != "t-c3i.1" || ordered[1].ID != "t-c3i.2" {
		t.Fatalf("expected the oldest child first, got %s then %s", ordered[0].ID, ordered[1].ID)
	}

	// Beads bd stamped in the same second fall back to id order, counting the
	// parts between the dots as the numbers they are.
	same := []bead{
		{ID: "t-a.10", CreatedAt: "2026-09-18T22:05:44Z"},
		{ID: "t-a.9", CreatedAt: "2026-09-18T22:05:44Z"},
		{ID: "t-a.2", CreatedAt: "2026-09-18T22:05:44Z"},
	}
	want := []string{"t-a.2", "t-a.9", "t-a.10"}
	for i, b := range inFiledOrder(same) {
		if b.ID != want[i] {
			t.Fatalf("expected %v, got %s in place %d", want, b.ID, i)
		}
	}
}

// A host's wall clock can step back between two `bd create`s (WSL2 does, a
// fraction of a second at a time), so a later child can carry an earlier
// created_at. Siblings are numbered as bd files them: their ids are the order.
func TestSiblingsComeBackInIdOrderWhateverTheirClockSaid(t *testing.T) {
	siblings := []bead{
		{ID: "t-a.10", CreatedAt: "2026-09-18T22:05:50Z"},
		{ID: "t-a.2", CreatedAt: "2026-09-18T22:05:44Z"},
		{ID: "t-a.1", CreatedAt: "2026-09-18T22:05:45Z"},
		{ID: "t-a.9", CreatedAt: "2026-09-18T22:05:44Z"},
	}
	want := []string{"t-a.1", "t-a.2", "t-a.9", "t-a.10"}
	for i, b := range inSiblingOrder(siblings) {
		if b.ID != want[i] {
			t.Fatalf("expected %v, got %s in place %d", want, b.ID, i)
		}
	}

	// Children whose ids do not count up fall back to when they were filed.
	unnumbered := []bead{
		{ID: "t-a.zz", CreatedAt: "2026-09-18T22:05:45Z"},
		{ID: "t-a.aa", CreatedAt: "2026-09-18T22:05:44Z"},
	}
	if got := inSiblingOrder(unnumbered); got[0].ID != "t-a.aa" {
		t.Fatalf("expected the oldest first when ids are not numbers, got %s", got[0].ID)
	}
}

func TestPathMetadataIgnoresValuesThatAreNotStrings(t *testing.T) {
	b := bead{Metadata: map[string]any{"rig": "millwright", "priority": 2.0}}
	if got := b.pathMetadata(); len(got) != 1 || got["rig"] != "millwright" {
		t.Fatalf("expected only the string metadata, got %v", got)
	}
}

// mw-gq6.2179: a host that closes a story reads from it that another host
// mailed the Mayor of its landing, whether bd printed the number or the text.
func TestAStoryCarriesTheAttemptWhoseMailHasGone(t *testing.T) {
	for _, value := range []any{2.0, "2"} {
		b := bead{Metadata: map[string]any{application.LandedMailedField: value}}
		if got := b.detail(domain.Path{}).LandedMailed; got != 2 {
			t.Errorf("expected attempt 2 read from %#v, got %d", value, got)
		}
	}
}

func TestCommentsComeBackOldestFirstWithTheirTextWhole(t *testing.T) {
	printed := `[
	  {"id":"b","issue_id":"t-a","author":"mayor@laptop","text":"second\n\nin full","created_at":"2026-09-19T09:22:00Z"},
	  {"id":"a","issue_id":"t-a","author":"governor","text":"first","created_at":"2026-09-18T10:00:00Z"}
	]`
	got, err := decodeComments([]byte(printed))
	if err != nil {
		t.Fatalf("decoding comments: %v", err)
	}
	if len(got) != 2 || got[0].Text != "first" || got[1].Text != "second\n\nin full" || got[1].Author != "mayor@laptop" {
		t.Fatalf("expected the comments oldest first and whole, got %+v", got)
	}

	none, err := decodeComments([]byte("[]"))
	if err != nil || len(none) != 0 {
		t.Fatalf("expected no comments from an empty list, got %+v, %v", none, err)
	}
	if _, err := decodeComments([]byte(`{"error":"no issue found"}`)); err == nil {
		t.Fatal("expected bd's error object to come back as an error")
	}
}

func TestAStoryCarriesWhenItWasClaimed(t *testing.T) {
	got, err := decodeBeads([]byte(`[
  {"id": "t-a", "title": "Claimed", "status": "in_progress", "started_at": "2026-09-19T12:30:41Z"},
  {"id": "t-b", "title": "Never claimed", "status": "open"},
  {"id": "t-c", "title": "Odd", "status": "in_progress", "started_at": "not a time"}
]`))
	if err != nil {
		t.Fatalf("decoding three beads: %v", err)
	}

	if started := got[0].detail(domain.Path{}).Started; !started.Equal(time.Date(2026, 9, 19, 12, 30, 41, 0, time.UTC)) {
		t.Errorf("expected a claim at 2026-09-19T12:30:41Z, got %v", started)
	}
	// No claim, or a time that is not a time, is no time: sweep then counts
	// from its own first look instead.
	for _, b := range got[1:] {
		if started := b.detail(domain.Path{}).Started; !started.IsZero() {
			t.Errorf("expected %s to have no claim time, got %v", b.ID, started)
		}
	}
}

// mw-gq6.106: a dispatch that finds a claim's tmux pane dead trusts the
// lease bd itself keeps on the claim, not a clock of mw's own, to say
// whether the claim is worth taking back.
func TestAStoryCarriesWhenItsLeaseExpires(t *testing.T) {
	got, err := decodeBeads([]byte(`[
  {"id": "t-a", "title": "Claimed", "status": "in_progress", "lease_expires_at": "2026-09-24T22:57:41Z"},
  {"id": "t-b", "title": "Never claimed", "status": "open"},
  {"id": "t-c", "title": "Odd", "status": "in_progress", "lease_expires_at": "not a time"}
]`))
	if err != nil {
		t.Fatalf("decoding three beads: %v", err)
	}

	if expires := got[0].detail(domain.Path{}).LeaseExpires; !expires.Equal(time.Date(2026, 9, 24, 22, 57, 41, 0, time.UTC)) {
		t.Errorf("expected the lease to expire at 2026-09-24T22:57:41Z, got %v", expires)
	}
	for _, b := range got[1:] {
		if expires := b.detail(domain.Path{}).LeaseExpires; !expires.IsZero() {
			t.Errorf("expected %s to carry no lease, got %v", b.ID, expires)
		}
	}
}

// bd stores a number written with --set-metadata as a number, so the count
// mw writes comes back as one; a count edited by hand may be text.
func TestAStoryCarriesHowManyTimesItWasStarted(t *testing.T) {
	got, err := decodeBeads([]byte(`[
  {"id": "t-a", "title": "Started twice", "status": "open", "metadata": {"attempts": 2}},
  {"id": "t-b", "title": "Count as text", "status": "open", "metadata": {"attempts": "3", "attempts_exhausted": "3"}},
  {"id": "t-c", "title": "Never started", "status": "open", "metadata": {"model": "haiku", "attempts_exhausted": ""}},
  {"id": "t-d", "title": "Odd", "status": "open", "metadata": {"attempts": "lots"}}
]`))
	if err != nil {
		t.Fatalf("decoding four beads: %v", err)
	}

	for i, want := range []struct {
		attempts  int
		exhausted bool
	}{{2, false}, {3, true}, {0, false}, {0, false}} {
		detail := got[i].detail(domain.Path{})
		if detail.Attempts != want.attempts || detail.Exhausted != want.exhausted {
			t.Errorf("%s: expected %d attempts and exhausted=%v, got %d and %v",
				got[i].ID, want.attempts, want.exhausted, detail.Attempts, detail.Exhausted)
		}
	}
}

// mw-tfne4.24: a snapshot reader skips reading a story's comments back when
// bd's own listing already says there are none to find, so the count bd
// prints on every bead must come through as a story's own field.
func TestAStoryCarriesHowManyCommentsItHas(t *testing.T) {
	got, err := decodeBeads([]byte(`[
  {"id": "t-a", "title": "Talked about", "status": "closed", "comment_count": 3},
  {"id": "t-b", "title": "Never commented on", "status": "closed"}
]`))
	if err != nil {
		t.Fatalf("decoding two beads: %v", err)
	}

	if got := got[0].detail(domain.Path{}).CommentCount; got != 3 {
		t.Errorf("expected comment_count 3, got %d", got)
	}
	if got := got[1].detail(domain.Path{}).CommentCount; got != 0 {
		t.Errorf("expected a bead with no comment_count field to read as 0, got %d", got)
	}
}

// A relates-to, discovered-from or other soft link is no wait: mw brief read a
// released story's relates-to link to a parked bead as "waits on" (mw-gq6.578).
// Only a blocking link is a wait, in either of the shapes bd prints.
func TestOnlyABlockingLinkIsWhatAStoryWaitsOn(t *testing.T) {
	const shown = `[{
  "id": "t-r.1", "title": "Story", "status": "open", "issue_type": "task", "parent": "t-r",
  "dependencies": [
    {"id": "t-r", "issue_type": "epic", "status": "open", "dependency_type": "parent-child"},
    {"id": "t-r.2", "status": "open", "issue_type": "task", "dependency_type": "relates-to"},
    {"id": "t-r.3", "status": "open", "issue_type": "task", "dependency_type": "discovered-from"},
    {"id": "t-r.4", "status": "open", "issue_type": "task", "dependency_type": "blocks"},
    {"id": "t-r.5", "status": "open", "issue_type": "task", "dependency_type": "waits-for"}
  ]
}]`
	const listed = `[{
  "id": "t-r.1", "title": "Story", "status": "open", "issue_type": "task", "parent": "t-r",
  "dependencies": [
    {"issue_id": "t-r.1", "depends_on_id": "t-r", "type": "parent-child"},
    {"issue_id": "t-r.1", "depends_on_id": "t-r.2", "type": "relates-to"},
    {"issue_id": "t-r.1", "depends_on_id": "t-r.3", "type": "discovered-from"},
    {"issue_id": "t-r.1", "depends_on_id": "t-r.4", "type": "blocks"},
    {"issue_id": "t-r.1", "depends_on_id": "t-r.5", "type": "conditional-blocks"}
  ]
}]`
	for name, text := range map[string]string{"shown": shown, "listed": listed} {
		beads, err := decodeBeads([]byte(text))
		if err != nil {
			t.Fatalf("decoding the %s story: %v", name, err)
		}
		got := beads[0].needs()
		if len(got) != 2 || got[0] != "t-r.4" || got[1] != "t-r.5" {
			t.Errorf("the %s story: expected it to wait on t-r.4 and t-r.5 only, got %v", name, got)
		}
	}
}

// The Mayor's report: mw-gq6.570 linked relates-to to a parked bead, and mw
// brief printed "waits on" for it. The decoded story goes to the brief as the
// tracker would hand it; a blocks link still prints the wait.
func TestBriefPrintsNoWaitOnARelatesToLink(t *testing.T) {
	const shown = `[{
  "id": "t-b.1", "title": "Released story", "status": "open", "issue_type": "task", "parent": "t-b",
  "dependencies": [
    {"id": "t-b", "issue_type": "epic", "status": "open", "dependency_type": "parent-child"},
    {"id": "t-x.1", "title": "Parked talk", "status": "open", "issue_type": "task", "dependency_type": "relates-to"}
  ]
}, {
  "id": "t-b.2", "title": "Held back story", "status": "open", "issue_type": "task", "parent": "t-b",
  "dependencies": [
    {"id": "t-b", "issue_type": "epic", "status": "open", "dependency_type": "parent-child"},
    {"id": "t-x.2", "title": "Real blocker", "status": "open", "issue_type": "task", "dependency_type": "blocks"}
  ]
}]`
	beads, err := decodeBeads([]byte(shown))
	if err != nil {
		t.Fatalf("decoding the stories: %v", err)
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("t-b", domain.Path{})
	tracker.AddEpic("t-x", domain.Path{})
	tracker.AddStory("t-x", domain.Story{ID: "t-x.1", Title: "Parked talk"})
	tracker.AddStory("t-x", domain.Story{ID: "t-x.2", Title: "Real blocker"})
	for _, b := range beads {
		tracker.AddStory("t-b", domain.Story{ID: b.ID, Title: b.Title})
		tracker.Needs(b.ID, b.detail(domain.Path{}).Needs...)
	}

	report, err := application.Brief{Tracker: tracker}.Run(context.Background(), "t-b")
	if err != nil {
		t.Fatalf("briefing: %v", err)
	}
	waits := map[string][]string{}
	for _, line := range report.Beads[0].Open {
		waits[line.Story.Story.ID] = line.Waits
	}
	if got := waits["t-b.1"]; len(got) != 0 {
		t.Errorf("expected the relates-to story to wait on nothing, got %v", got)
	}
	if got := waits["t-b.2"]; len(got) != 1 || got[0] != "Real blocker" {
		t.Errorf("expected the blocked story to wait on Real blocker, got %v", got)
	}
	if text := report.String(); strings.Count(text, "waits on") != 1 {
		t.Errorf("expected one \"waits on\" in the brief, got:\n%s", text)
	}
}
