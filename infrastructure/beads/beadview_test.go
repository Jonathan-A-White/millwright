package beads_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// showTwoBeadsJSON is what bd show prints for a story and its epic asked for
// together: the story embeds its parent and a closed and an open blocker as
// whole linked beads; the epic is filed under a map.
const showTwoBeadsJSON = `[
  {"id": "t-e.2", "title": "A bug", "status": "open", "priority": 1, "issue_type": "bug",
   "labels": ["hitl"], "created_at": "2026-09-27T09:00:00Z", "updated_at": "2026-09-28T10:00:00Z",
   "comment_count": 3, "metadata": {"model": "sonnet"}, "parent": "t-e",
   "dependencies": [
     {"id": "t-e", "title": "An epic", "status": "open", "issue_type": "epic",
      "metadata": {"rig": "postern", "branch": "main"}, "dependency_type": "parent-child"},
     {"id": "t-e.1", "title": "Done", "status": "closed", "issue_type": "task", "dependency_type": "blocks"},
     {"id": "t-e.3", "title": "Not yet", "status": "open", "issue_type": "task", "dependency_type": "blocks"}
   ]},
  {"id": "t-e", "title": "An epic", "status": "deferred", "priority": 2, "issue_type": "epic",
   "labels": ["wayfinder:map"], "parent": "t-m", "metadata": {"rig": "postern", "branch": "main"}}
]`

// ShowBeads reads several beads in one bd show, whatever their type, in the
// order asked: a story with its parent's Path overlaid from the copy bd
// embeds, its waits narrowed to the unfinished, and an epic with its own.
func TestShowBeadsReadsSeveralBeadsInOneShow(t *testing.T) {
	gateway, log := leaseStandIn(t, map[string]string{"show": showTwoBeadsJSON})

	found, err := gateway.ShowBeads(context.Background(), []string{"t-e", "t-e.2"})
	if err != nil {
		t.Fatalf("showing the beads: %v", err)
	}
	if len(found) != 2 || found[0].Story.ID != "t-e" || found[1].Story.ID != "t-e.2" {
		t.Fatalf("expected t-e then t-e.2, got %+v", found)
	}
	epic, story := found[0], found[1]
	if !epic.IsEpic || epic.Type != "epic" || epic.EpicID != "t-m" || epic.Status != "deferred" || len(epic.Labels) != 1 {
		t.Errorf("expected the held epic under the map, got %+v", epic)
	}
	if story.Type != "bug" || story.CommentCount != 3 || story.EpicID != "t-e" || story.Priority != 1 {
		t.Errorf("expected the bug with three comments under t-e, got %+v", story)
	}
	if merged := story.Merged(); merged.Rig != "postern" || merged.Branch != "main" || merged.Model != "sonnet" {
		t.Errorf("expected the story's Path overlaid on its epic's, got %+v", merged)
	}
	if len(story.Needs) != 1 || story.Needs[0] != "t-e.3" {
		t.Errorf("expected t-e.2 to wait on t-e.3 only, got %v", story.Needs)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(asked)), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "show t-e t-e.2 --json") {
		t.Fatalf("expected one bd show of both ids, got %q", asked)
	}
}

// A bead bd says it has no record of is simply absent, never a failure.
func TestShowBeadsLeavesOutABeadBdDoesNotKnow(t *testing.T) {
	gateway, _ := leaseStandIn(t, map[string]string{"show": `fail:Error: no issue found matching "t-nope"`})

	found, err := gateway.ShowBeads(context.Background(), []string{"t-nope"})
	if err != nil {
		t.Fatalf("expected no error for an unknown bead, got %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("expected nothing found, got %+v", found)
	}
}

// ShowEpic carries the epic's own bead: its parent, labels and times, for a
// reader that shows the epic as one bead among the rest.
func TestShowEpicCarriesTheEpicsOwnBeadFromTheSameShow(t *testing.T) {
	gateway, _ := leaseStandIn(t, map[string]string{
		"show": `[{"id": "t-e", "title": "An epic", "status": "open", "issue_type": "epic", "parent": "t-m",
		          "labels": ["wayfinder:map"], "comment_count": 2, "created_at": "2026-09-20T08:00:00Z"}]`,
		"list": `[]`,
	})

	epic, err := gateway.ShowEpic(context.Background(), "t-e")
	if err != nil {
		t.Fatalf("showing the epic: %v", err)
	}
	if epic.Bead.EpicID != "t-m" || !epic.Bead.IsEpic || epic.Bead.CommentCount != 2 || epic.Bead.Created.IsZero() || len(epic.Bead.Labels) != 1 {
		t.Fatalf("expected the epic's own bead under t-m, got %+v", epic.Bead)
	}
}

func TestSetStoryPriorityAndHoldStoryAreOneBdUpdateEach(t *testing.T) {
	gateway, log := recorder(t, nil...)
	ctx := context.Background()

	if err := gateway.SetStoryPriority(ctx, "t-1", 0); err != nil {
		t.Fatalf("setting the priority: %v", err)
	}
	if err := gateway.HoldStory(ctx, "t-1"); err != nil {
		t.Fatalf("holding: %v", err)
	}
	if err := gateway.SetStoryPriority(ctx, "t-1", 7); err == nil {
		t.Fatal("expected priority 7 to be refused before bd is asked")
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(asked)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two bd calls, got %q", asked)
	}
	if !strings.HasSuffix(lines[0], "update t-1 --priority 0") {
		t.Errorf("expected bd update t-1 --priority 0, got %q", lines[0])
	}
	if !strings.HasSuffix(lines[1], "update t-1 --status deferred --if-assignee") {
		t.Errorf("expected bd update t-1 --status deferred --if-assignee '', got %q", lines[1])
	}
}

// NotesWithPrefix reads every note in one bd kv list; a bd that prints
// nothing lists no notes rather than failing the read.
func TestNotesWithPrefixIsOneListAndReadsNothingPrintedAsNoNotes(t *testing.T) {
	gateway, log := leaseStandIn(t, map[string]string{
		"list": `{"host.vps.last_sync": "2026-09-28T11:00:00Z", "postern.question.t-1": "{}", "schema_version": 3}`,
	})
	found, err := gateway.NotesWithPrefix(context.Background(), "host.")
	if err != nil {
		t.Fatalf("listing the notes: %v", err)
	}
	if len(found) != 1 || found["host.vps.last_sync"] != "2026-09-28T11:00:00Z" {
		t.Fatalf("expected only the host note, got %v", found)
	}
	asked, _ := os.ReadFile(log)
	if !strings.Contains(string(asked), "kv list --json") {
		t.Fatalf("expected one bd kv list --json, got %q", asked)
	}

	silent, _ := recorder(t)
	if found, err := silent.NotesWithPrefix(context.Background(), ""); err != nil || len(found) != 0 {
		t.Fatalf("expected no notes and no error from a bd that printed nothing, got %v: %v", found, err)
	}
}

func TestAddBlockerIsOneBdDepAddBlockedFirst(t *testing.T) {
	gateway, log := recorder(t)
	if err := gateway.AddBlocker(context.Background(), "t-1", "t-0"); err != nil {
		t.Fatalf("adding the blocker: %v", err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(asked)); !strings.HasSuffix(got, "dep add t-1 t-0") || strings.Count(got, "\n") != 0 {
		t.Fatalf("expected one bd dep add t-1 t-0, got %q", got)
	}
}

func TestAddLabelIsOneBdUpdate(t *testing.T) {
	gateway, log := recorder(t)
	if err := gateway.AddLabel(context.Background(), "t-1", "hitl"); err != nil {
		t.Fatalf("adding the label: %v", err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(asked)); !strings.HasSuffix(got, "update t-1 --add-label hitl") || strings.Count(got, "\n") != 0 {
		t.Fatalf("expected one bd update t-1 --add-label hitl, got %q", got)
	}
}

func TestRemoveLabelIsOneBdUpdate(t *testing.T) {
	gateway, log := recorder(t)
	if err := gateway.RemoveLabel(context.Background(), "t-1", "waiting:others"); err != nil {
		t.Fatalf("removing the label: %v", err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(asked)); !strings.HasSuffix(got, "update t-1 --remove-label waiting:others") || strings.Count(got, "\n") != 0 {
		t.Fatalf("expected one bd update t-1 --remove-label waiting:others, got %q", got)
	}
}

func TestEditStoryAndMoveStoryAreOneBdUpdateEach(t *testing.T) {
	gateway, log := recorder(t)
	ctx := context.Background()
	title, notes := " Buy two hoses ", "one green"

	if err := gateway.EditStory(ctx, "t-1", application.StoryEdit{Title: &title, Description: &notes}); err != nil {
		t.Fatalf("editing: %v", err)
	}
	if err := gateway.EditStory(ctx, "t-1", application.StoryEdit{}); err != nil {
		t.Fatalf("an edit that names nothing: %v", err)
	}
	blank := "  "
	if err := gateway.EditStory(ctx, "t-1", application.StoryEdit{Title: &blank}); err == nil {
		t.Fatal("expected a blank title to be refused before bd is asked")
	}
	if err := gateway.MoveStory(ctx, "t-1", "t-2"); err != nil {
		t.Fatalf("moving: %v", err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(asked)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two bd calls, got %q", asked)
	}
	if !strings.HasSuffix(lines[0], "update t-1 --title Buy two hoses --description one green --allow-empty-description") {
		t.Errorf("expected bd update t-1 with the title and description, got %q", lines[0])
	}
	if !strings.HasSuffix(lines[1], "update t-1 --parent t-2") {
		t.Errorf("expected bd update t-1 --parent t-2, got %q", lines[1])
	}
}

// mw-gq6.2060: an edit that names an acceptance is one bd update --acceptance.
func TestEditStoryWithAnAcceptanceIsOneBdUpdateAcceptance(t *testing.T) {
	gateway, log := recorder(t)
	acceptance := "1. one\n2. two"
	if err := gateway.EditStory(context.Background(), "t-1", application.StoryEdit{Acceptance: &acceptance}); err != nil {
		t.Fatalf("editing: %v", err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(asked)); !strings.Contains(got, "update t-1 --acceptance 1. one") || strings.Contains(got, "--title") {
		t.Errorf("expected bd update t-1 --acceptance only, got %q", got)
	}
}

// bd hands a metadata value set as 1.5 back as a number; the rank is read as
// the text it was written as either way.
func TestShowBeadsReadsATodoRankWhetherBdHoldsItAsTextOrANumber(t *testing.T) {
	gateway, _ := leaseStandIn(t, map[string]string{
		"show": `[{"id": "t-1", "title": "A", "status": "open", "metadata": {"todo_rank": 1.5}},
		          {"id": "t-2", "title": "B", "status": "open", "metadata": {"todo_rank": "3"}},
		          {"id": "t-3", "title": "C", "status": "open"}]`,
	})
	found, err := gateway.ShowBeads(context.Background(), []string{"t-1", "t-2", "t-3"})
	if err != nil || len(found) != 3 {
		t.Fatalf("showing: %v, %+v", err, found)
	}
	if found[0].TodoRank != "1.5" || found[1].TodoRank != "3" || found[2].TodoRank != "" {
		t.Errorf("expected the ranks 1.5, 3 and none, got %q, %q, %q", found[0].TodoRank, found[1].TodoRank, found[2].TodoRank)
	}
}

// A card is starred when todo_important holds "true", as text or as a boolean;
// anything else, or nothing, is not important.
func TestShowBeadsReadsATodoImportantOnlyWhenItIsTrue(t *testing.T) {
	gateway, _ := leaseStandIn(t, map[string]string{
		"show": `[{"id": "t-1", "title": "A", "status": "open", "metadata": {"todo_important": "true"}},
		          {"id": "t-2", "title": "B", "status": "open", "metadata": {"todo_important": true}},
		          {"id": "t-3", "title": "C", "status": "open", "metadata": {"todo_important": "yes"}},
		          {"id": "t-4", "title": "D", "status": "open"}]`,
	})
	found, err := gateway.ShowBeads(context.Background(), []string{"t-1", "t-2", "t-3", "t-4"})
	if err != nil || len(found) != 4 {
		t.Fatalf("showing: %v, %+v", err, found)
	}
	got := []bool{found[0].TodoImportant, found[1].TodoImportant, found[2].TodoImportant, found[3].TodoImportant}
	if !got[0] || !got[1] || got[2] || got[3] {
		t.Errorf("expected important, important, not, not, got %v", got)
	}
}

// ShowEpicUnfinished reads an epic's stories with one bd list of its children
// that are not closed, bounded and never --all, so a suite epic whose closed
// children pass application.BdBigParentChildren is still read (mw-gq6.1934).
func TestShowEpicUnfinishedListsOnlyTheChildrenNotClosedBounded(t *testing.T) {
	gateway, log := leaseStandIn(t, map[string]string{
		"show": `[{"id": "t-e", "title": "The suite", "status": "open", "issue_type": "epic", "metadata": {"rig": "lampas", "branch": "main"}}]`,
		"list": `[{"id": "t-e.7", "title": "[bug] lampas main: tests/a.spec.ts fails on main", "status": "deferred", "issue_type": "task",
		           "labels": ["bug", "suite"], "parent": "t-e"}]`,
	})

	epic, err := gateway.ShowEpicUnfinished(context.Background(), "t-e")
	if err != nil {
		t.Fatalf("showing the epic: %v", err)
	}
	if epic.ID != "t-e" || len(epic.Stories) != 1 || epic.Stories[0].Story.ID != "t-e.7" || epic.Stories[0].Merged().Rig != "lampas" {
		t.Fatalf("expected t-e with its one held bug, the epic's Path overlaid, got %+v", epic)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := "list --parent t-e --status open,in_progress,blocked,deferred --limit 501 --json"
	if !strings.Contains(string(asked), want) {
		t.Errorf("expected %q, got %q", want, asked)
	}
	for _, line := range strings.Split(string(asked), "\n") {
		if strings.Contains(line, "--parent") && (strings.Contains(line, "--all") || strings.Contains(line, "--limit 0")) {
			t.Errorf("expected no unbounded or closed-including list of the epic's children, got %q", line)
		}
	}
}
