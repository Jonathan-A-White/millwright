package beads_test

import (
	"context"
	"database/sql/driver"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// standInSince writes a stand-in bd that lists, of the beads, those updated
// strictly after the --updated-after it is given, as bd does, and fails a list
// of every bead that gives none; a read of a bead by id answers epic.
func standInSince(t *testing.T, epic string, updated map[string]string) (program, asked string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	dir := t.TempDir()
	asked = filepath.Join(dir, "asked")
	if err := os.WriteFile(filepath.Join(dir, "epic"), []byte("["+epic+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	var rows strings.Builder
	for id, at := range updated {
		fmt.Fprintf(&rows, "row %s %s\n", id, at)
	}
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %[1]q
row() {
	if expr "$after" \< "$2" >/dev/null; then
		printf '%%s{"id":"%%s","title":"A story","status":"open","issue_type":"task","parent":"t-1","created_at":"%%s","updated_at":"%%s"}' "$sep" "$1" "$2" "$2"
		sep=,
	fi
}
case " $* " in
*" --id "*|*" show "*) cat %[2]q ;;
*" --updated-after "*)
	after=$(printf '%%s\n' "$*" | sed 's/.*--updated-after //; s/ .*//')
	sep=
	printf '['
%[3]s	printf ']' ;;
*) echo "unexpected bd call: $*" >&2; exit 1 ;;
esac
`, asked, filepath.Join(dir, "epic"), rows.String())
	path := filepath.Join(dir, "bd-since")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, asked
}

// mw-gq6.2315: StoriesSince with a real since ran `bd list --all` of every bead
// ever filed and dropped the old ones afterwards, which timed out on a loaded
// host. It asks bd for those updated since, from a little earlier because bd
// leaves out one updated exactly then, and reads each story's epic, which is
// older than since and not in that answer, for its defaults.
func TestStoriesSinceAsksBdForTheBeadsUpdatedSince(t *testing.T) {
	since := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	epic := `{"id":"t-1","title":"Epic","status":"open","issue_type":"epic","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","metadata":{"rig":"lampas","branch":"main","host":"laptop"}}`
	program, asked := standInSince(t, epic, map[string]string{
		"t-1.1": "2026-12-01T12:00:00Z", // exactly at since
		"t-1.2": "2026-12-02T12:00:00Z", // after
		"t-1.3": "2026-12-01T11:59:00Z", // a minute before
		"t-1.4": "2026-03-01T00:00:00Z", // long before
	})

	// A zone other than UTC, as a caller's clock may give.
	stories, err := beads.New(t.TempDir(), beads.WithProgram(program)).
		StoriesSince(context.Background(), since.In(time.FixedZone("east", 5*3600)))
	if err != nil {
		t.Fatal(err)
	}
	got := detailIDs(stories)
	slices.Sort(got)
	if want := []string{"t-1.1", "t-1.2"}; !slices.Equal(got, want) {
		t.Fatalf("expected the story at since and the one after, got %q", got)
	}
	for _, d := range stories {
		if d.Merged().Rig != "lampas" || d.Merged().Host != "laptop" {
			t.Errorf("expected %s to have its old epic's path, got %+v", d.Story.ID, d.Merged())
		}
	}
	data, err := os.ReadFile(asked)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--all", "--exclude-type mail,event,molecule", "--limit 0"} {
		if first, _, _ := strings.Cut(string(data), "\n"); !strings.Contains(first, want) {
			t.Errorf("expected the list to carry %q, got %q", want, first)
		}
	}
}

// A kept connection that fails leaves the read to bd, which is asked no more
// than it is with none.
func TestStoriesSinceAsksBdForTheBeadsUpdatedSinceWhenTheKeptConnectionFails(t *testing.T) {
	s := &keptServer{}
	s.fail.Store(true)
	program, _ := standInSince(t, `{"id":"t-1","title":"Epic","status":"open","issue_type":"epic"}`,
		map[string]string{"t-1.1": "2026-12-02T12:00:00Z"})

	stories, err := beads.New(t.TempDir(), beads.WithProgram(program), beads.WithHeadDB(s.open(t)), beads.WithKeptSaid(io.Discard)).
		StoriesSince(context.Background(), time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got := detailIDs(stories); !slices.Equal(got, []string{"t-1.1"}) {
		t.Fatalf("expected the one story updated since, got %q", got)
	}
}

// unfinishedAsBdListsIt is what bd answers `list --status` with for the vault
// unfinishedFactory holds: newest first, as bd prints it.
const unfinishedAsBdListsIt = `[
 {"id":"mw-e.7","title":"The bead mw-e.7","status":"deferred","issue_type":"task","parent":"mw-e","created_at":"2026-10-18T10:00:00Z","updated_at":"2026-10-18T10:00:00Z","dependencies":[{"issue_id":"mw-e.7","depends_on_id":"mw-e","type":"parent-child"}]},
 {"id":"mw-e.6","title":"The bead mw-e.6","status":"blocked","issue_type":"task","parent":"mw-e","created_at":"2026-10-18T08:00:00Z","updated_at":"2026-10-18T08:00:00Z","dependencies":[{"issue_id":"mw-e.6","depends_on_id":"mw-e","type":"parent-child"},{"issue_id":"mw-e.6","depends_on_id":"mw-wisp-1","type":"blocks"}]},
 {"id":"mw-mol-abc","title":"A step","status":"open","issue_type":"task","created_at":"2026-10-18T09:00:00Z"},
 {"id":"mw-e.5","title":"The bead mw-e.5","status":"in_progress","issue_type":"task","assignee":"mw@laptop","parent":"mw-e","labels":["run:running"],"metadata":{"host":"laptop"},"created_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z","dependencies":[{"issue_id":"mw-e.5","depends_on_id":"mw-e","type":"parent-child"}]},
 {"id":"mw-e.4","title":"The bead mw-e.4","status":"open","issue_type":"task","parent":"mw-e","created_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z","dependencies":[{"issue_id":"mw-e.4","depends_on_id":"mw-e","type":"parent-child"},{"issue_id":"mw-e.4","depends_on_id":"mw-e.5","type":"blocks"}]},
 {"id":"mw-e.3","title":"The bead mw-e.3","status":"open","issue_type":"task","parent":"mw-e","metadata":{"host":"laptop"},"created_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z","dependencies":[{"issue_id":"mw-e.3","depends_on_id":"mw-e","type":"parent-child"}]},
 {"id":"mw-e.2","title":"The bead mw-e.2","status":"open","issue_type":"task","parent":"mw-e","comment_count":1,"created_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z","dependencies":[{"issue_id":"mw-e.2","depends_on_id":"mw-e","type":"parent-child"},{"issue_id":"mw-e.2","depends_on_id":"mw-e.9","type":"blocks"}]},
 {"id":"mw-e.1","title":"The bead mw-e.1","status":"in_progress","issue_type":"task","assignee":"mw@desktop","parent":"mw-e","labels":["run:running"],"metadata":{"host":"desktop"},"created_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z","dependencies":[{"issue_id":"mw-e.1","depends_on_id":"mw-e","type":"parent-child"}]}
]`

// unfinishedFactory is aQuietFactory with the beads UnfinishedStories must
// leave out, or put in order, as well.
func unfinishedFactory(asked string) *factoryServer {
	server := aQuietFactory(asked)
	more := func(id, status, typ, at string) []driver.Value {
		return []driver.Value{id, "The bead " + id, "", "", status, typ, nil, nil, at, nil, at, nil, int64(2), `{}`, nil, int64(0)}
	}
	server.beads = append(server.beads,
		more("mw-e.6", "blocked", "task", "2026-10-18 08:00:00"),
		more("mw-e.7", "deferred", "task", "2026-10-18 10:00:00"),
		more("mw-e.8", "pinned", "task", "2026-10-18 09:00:00"),
		more("mw-g", "open", "gate", "2026-10-18 09:00:00"),
		more("mw-mol-1", "open", "molecule", "2026-10-18 09:00:00"),
		more("mw-mol-abc", "open", "task", "2026-10-18 09:00:00"),
	)
	for _, id := range []string{"mw-e.6", "mw-e.7", "mw-e.8"} {
		server.edges = append(server.edges, [3]string{id, "mw-e", "parent-child"})
	}
	server.edges = append(server.edges, [3]string{"mw-e.6", "mw-wisp-1", "blocks"})
	return server
}

// mw-gq6.2315 (mw-gq6.2316): UnfinishedStories started a bd though the Gateway
// held a kept connection that reads the beads not closed, and every blocker they
// name, a closed one too.
func TestUnfinishedStoriesIsReadOverTheKeptConnectionAsBdListsIt(t *testing.T) {
	ctx := context.Background()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	epic := `{"id":"mw-e","title":"The bead mw-e","status":"open","issue_type":"epic","metadata":{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"desktop"}}`
	program, asked := standInSnapshotProgram(t, unfinishedAsBdListsIt, bdTable)
	byID, _ := standInSince(t, epic, nil)
	// The stand-in that lists has no show: the epic is read by the other.
	both := filepath.Join(filepath.Dir(program), "bd-both")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in\n*\" show \"*|*\" --id \"*) exec %q \"$@\" ;;\n*) exec %q \"$@\" ;;\nesac\n", byID, program)
	if err := os.WriteFile(both, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	fromBd, err := beads.New(t.TempDir(), beads.WithProgram(both)).UnfinishedStories(ctx)
	if err != nil {
		t.Fatalf("reading by bd: %v", err)
	}
	before := bdsStarted(t, asked)

	server := unfinishedFactory(asked)
	kept, err := beads.New(t.TempDir(), beads.WithProgram(both), beads.WithHeadDB(server.open(t)), beads.WithKeptSaid(io.Discard)).
		UnfinishedStories(ctx)
	if err != nil {
		t.Fatalf("reading over the kept connection: %v", err)
	}
	if got := bdsStarted(t, asked); got != before {
		t.Errorf("expected no bd started over the kept connection, got %d", got-before)
	}
	if len(server.unknown) > 0 {
		t.Errorf("the stand-in server was asked what it does not know:\n%s", strings.Join(server.unknown, "\n"))
	}

	shown := func(details []application.StoryDetail) []string {
		var out []string
		for _, d := range details {
			out = append(out, fmt.Sprintf("%s status=%s assignee=%q needs=%v labels=%v host=%s rig=%s epic=%s comments=%d",
				d.Story.ID, d.Status, d.Assignee, d.Needs, d.Labels, d.Merged().Host, d.Merged().Rig, d.EpicID, d.CommentCount))
		}
		return out
	}
	if want, got := shown(fromBd), shown(kept); !slices.Equal(want, got) {
		t.Errorf("expected what bd lists:\n%s\ngot:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	if got := strings.Join(detailIDs(kept), " "); got != "mw-e.6 mw-e.1 mw-e.2 mw-e.3 mw-e.4 mw-e.5 mw-e.7" {
		t.Errorf("expected the stories not closed in the order filed, got %s", got)
	}
	for _, d := range kept {
		if d.Story.ID == "mw-e.2" && !slices.Equal(d.Needs, []string{"mw-e.9"}) {
			t.Errorf("expected mw-e.2 to name its closed blocker, got %v", d.Needs)
		}
	}
}
