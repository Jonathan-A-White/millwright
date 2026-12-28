package beads_test

import (
	"context"
	"database/sql"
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

// standInLists writes a stand-in bd that answers each call whose arguments hold
// one of the patterns (the first that does) with its JSON, and fails any other.
func standInLists(t *testing.T, answers [][2]string) (program, asked string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	dir := t.TempDir()
	asked = filepath.Join(dir, "asked")
	var cases strings.Builder
	for i, answer := range answers {
		file := filepath.Join(dir, fmt.Sprintf("answer%d", i))
		if err := os.WriteFile(file, []byte(answer[1]), 0o600); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&cases, "*%q*) cat %q ;;\n", answer[0], file)
	}
	program = filepath.Join(dir, "bd-lists")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %q\ncase \" $* \" in\n%s*) echo \"unexpected bd call: $*\" >&2; exit 1 ;;\nesac\n", asked, cases.String())
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, asked
}

const listedEpic = `[{"id":"mw-e","title":"The bead mw-e","status":"open","issue_type":"epic","metadata":{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"desktop"}}]`

// listedBead is a bead as bd list prints it, and as keptBead holds it: filed at
// hour on the day, hung from parent ("" for none), waiting on each of blockers.
func listedBead(id, status, typ, parent string, priority, hour int, labels []string, blockers ...string) string {
	var edges, quoted []string
	if parent != "" {
		edges = append(edges, fmt.Sprintf(`{"issue_id":%q,"depends_on_id":%q,"type":"parent-child"}`, id, parent))
	}
	for _, blocker := range blockers {
		edges = append(edges, fmt.Sprintf(`{"issue_id":%q,"depends_on_id":%q,"type":"blocks"}`, id, blocker))
	}
	for _, label := range labels {
		quoted = append(quoted, fmt.Sprintf("%q", label))
	}
	at := fmt.Sprintf("2026-10-18T%02d:00:00Z", hour)
	return fmt.Sprintf(`{"id":%q,"title":"The bead %s","description":"said of %s","status":%q,"issue_type":%q,"parent":%q,"priority":%d,"labels":[%s],"created_at":%q,"updated_at":%q,"dependencies":[%s]}`,
		id, id, id, status, typ, parent, priority, strings.Join(quoted, ","), at, at, strings.Join(edges, ","))
}

// keptBead adds to server the bead listedBead prints.
func keptBead(server *factoryServer, id, status, typ, parent string, priority, hour int, labels []string, blockers ...string) {
	at := fmt.Sprintf("2026-10-18 %02d:00:00", hour)
	server.beads = append(server.beads, []driver.Value{id, "The bead " + id, "said of " + id, "", status, typ, nil, nil, at, nil, at, nil, int64(priority), `{}`, nil, int64(0)})
	if parent != "" {
		server.edges = append(server.edges, [3]string{id, parent, "parent-child"})
	}
	for _, blocker := range blockers {
		server.edges = append(server.edges, [3]string{id, blocker, "blocks"})
	}
	for _, label := range labels {
		server.labels = append(server.labels, [2]string{id, label})
	}
}

type listed struct {
	id, status, typ, parent string
	priority, hour          int
	labels                  []string
	blockers                []string
}

// factoryOf is a server holding the epic mw-e, a closed bead mw-e.9 and beads.
func factoryOf(asked string, beads []listed) *factoryServer {
	server := &factoryServer{asked: asked, notes: map[string]string{}}
	keptBead(server, "mw-e", "open", "epic", "", 2, 9, nil)
	server.beads[0][13] = `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"desktop"}`
	keptBead(server, "mw-e.9", "closed", "task", "mw-e", 2, 9, nil)
	for _, b := range beads {
		keptBead(server, b.id, b.status, b.typ, b.parent, b.priority, b.hour, b.labels, b.blockers...)
	}
	return server
}

// printed is bd's list of the beads, in the order given.
func printed(beads []listed, ids ...string) string {
	byID := map[string]listed{}
	for _, b := range beads {
		byID[b.id] = b
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		b := byID[id]
		out = append(out, listedBead(b.id, b.status, b.typ, b.parent, b.priority, b.hour, b.labels, b.blockers...))
	}
	return "[" + strings.Join(out, ",") + "]"
}

func storiesShown(details []application.StoryDetail) string {
	var out []string
	for _, d := range details {
		out = append(out, fmt.Sprintf("%s status=%s needs=%v labels=%v path=%+v epic=%s children=%d said=%q",
			d.Story.ID, d.Status, d.Needs, d.Labels, d.Merged(), d.EpicID, d.Children, d.Description))
	}
	return strings.Join(out, "\n")
}

// keptGateway is a gateway with program and a kept connection to server.
func keptGateway(t *testing.T, program string, db *sql.DB) *beads.Gateway {
	t.Helper()
	return beads.New(t.TempDir(), beads.WithProgram(program), beads.WithHeadDB(db), beads.WithKeptSaid(io.Discard))
}

// listsAsked are the bd list calls the stand-in recorded after the first from.
func listsAsked(t *testing.T, asked string, from int) []string {
	t.Helper()
	var lists []string
	for _, call := range bdCallsSince(t, asked, from) {
		if strings.Contains(" "+call+" ", " list ") {
			lists = append(lists, call)
		}
	}
	return lists
}

// unfinishedChildren are the beads under mw-e: one waits on a closed bead, one
// has a child of its own (and a gate, which bd hides), one is a gate, and one
// has lost its parent-child link, which bd still lists under mw-e by its id.
var unfinishedChildren = []listed{
	{id: "mw-e.1", status: "in_progress", typ: "task", parent: "mw-e", priority: 2, hour: 9, labels: []string{"run:running"}},
	{id: "mw-e.2", status: "open", typ: "task", parent: "mw-e", priority: 2, hour: 9, blockers: []string{"mw-e.9"}},
	{id: "mw-e.2.1", status: "open", typ: "task", parent: "mw-e.2", priority: 2, hour: 9},
	{id: "mw-e.2.2", status: "open", typ: "gate", parent: "mw-e.2", priority: 2, hour: 9},
	{id: "mw-e.3", status: "deferred", typ: "bug", parent: "mw-e", priority: 1, hour: 10, labels: []string{"bug", "suite"}},
	{id: "mw-e.4", status: "blocked", typ: "molecule", parent: "mw-e", priority: 2, hour: 8},
	{id: "mw-e.5", status: "open", typ: "gate", parent: "mw-e", priority: 2, hour: 9},
	{id: "mw-e.6", status: "open", typ: "task", priority: 2, hour: 9},
}

// mw-gq6.2356: ShowEpicUnfinished started a bd list of the epic's children though
// the kept connection holds them.
func TestShowEpicUnfinishedIsReadOverTheKeptConnectionAsBdListsIt(t *testing.T) {
	ctx := context.Background()
	children := []string{"mw-e.3", "mw-e.1", "mw-e.2", "mw-e.6", "mw-e.4"}
	program, asked := standInLists(t, [][2]string{
		{" show ", listedEpic},
		{"--parent mw-e ", printed(unfinishedChildren, children...)},
		{" list --status ", printed(unfinishedChildren, "mw-e.1", "mw-e.2", "mw-e.2.1", "mw-e.3", "mw-e.4", "mw-e.6")},
	})

	fromBd, err := beads.New(t.TempDir(), beads.WithProgram(program)).ShowEpicUnfinished(ctx, "mw-e")
	if err != nil {
		t.Fatalf("reading by bd: %v", err)
	}
	from := len(bdCallsSince(t, asked, 0))

	server := factoryOf(asked, unfinishedChildren)
	kept, err := keptGateway(t, program, server.open(t)).ShowEpicUnfinished(ctx, "mw-e")
	if err != nil {
		t.Fatalf("reading over the kept connection: %v", err)
	}
	if lists := listsAsked(t, asked, from); len(lists) != 0 {
		t.Errorf("expected no bd list over the kept connection, got %q", lists)
	}
	if len(server.unknown) > 0 {
		t.Errorf("the stand-in server was asked what it does not know:\n%s", strings.Join(server.unknown, "\n"))
	}
	if want, got := storiesShown(fromBd.Stories), storiesShown(kept.Stories); want != got {
		t.Errorf("expected what bd lists:\n%s\ngot:\n%s", want, got)
	}
	if got := strings.Join(detailIDs(kept.Stories), " "); got != "mw-e.1 mw-e.2 mw-e.3 mw-e.4 mw-e.6" {
		t.Errorf("expected the unfinished children in sibling order, got %s", got)
	}
	for _, d := range kept.Stories {
		if d.Story.ID == "mw-e.2" && (!slices.Equal(d.Needs, []string{"mw-e.9"}) || d.Children != 1) {
			t.Errorf("expected mw-e.2 to name its closed blocker and count one child, got %v, %d", d.Needs, d.Children)
		}
	}
}

// Over the kept connection too, an epic over application.BdBigParentChildren is
// refused.
func TestShowEpicUnfinishedRefusesABigEpicOverTheKeptConnection(t *testing.T) {
	var many []listed
	for i := range application.BdBigParentChildren + 1 {
		many = append(many, listed{id: fmt.Sprintf("mw-e.%d", i+10), status: "open", typ: "task", parent: "mw-e", priority: 2, hour: 9})
	}
	program, asked := standInLists(t, [][2]string{{" show ", listedEpic}})
	_, err := keptGateway(t, program, factoryOf(asked, many).open(t)).ShowEpicUnfinished(context.Background(), "mw-e")
	if err == nil || !strings.Contains(err.Error(), "mw brief mw-e") {
		t.Fatalf("expected the epic refused, got %v", err)
	}
	if lists := listsAsked(t, asked, 0); len(lists) != 0 {
		t.Errorf("expected no bd list, got %q", lists)
	}
}

func TestShowEpicUnfinishedAsksBdWhenTheKeptConnectionFails(t *testing.T) {
	s := &keptServer{}
	s.fail.Store(true)
	program, _ := standInLists(t, [][2]string{
		{" show ", listedEpic},
		{"--parent mw-e ", printed(unfinishedChildren, "mw-e.1")},
		{" list --status ", "[]"},
	})
	epic, err := keptGateway(t, program, s.open(t)).ShowEpicUnfinished(context.Background(), "mw-e")
	if err != nil {
		t.Fatal(err)
	}
	if got := detailIDs(epic.Stories); !slices.Equal(got, []string{"mw-e.1"}) {
		t.Fatalf("expected bd's one child, got %q", got)
	}
}

var listedEpics = []listed{
	{id: "mw-i", status: "open", typ: "epic", priority: 2, hour: 9},
	{id: "mw-f", status: "in_progress", typ: "epic", parent: "mw-e", priority: 3, hour: 8},
	{id: "mw-g", status: "closed", typ: "epic", priority: 2, hour: 7},
	{id: "mw-h", status: "deferred", typ: "epic", priority: 2, hour: 7},
	{id: "mw-t", status: "open", typ: "task", priority: 2, hour: 7},
}

// mw-gq6.2356: LiveEpics listed the open and in-progress epics by bd without
// trying the kept connection.
func TestLiveEpicsIsReadOverTheKeptConnectionAsBdListsIt(t *testing.T) {
	ctx := context.Background()
	all := append([]listed{{id: "mw-e", status: "open", typ: "epic", priority: 2, hour: 9}}, listedEpics...)
	program, asked := standInLists(t, [][2]string{{" list --type epic ", printed(all, "mw-e", "mw-i", "mw-f")}})

	fromBd, err := beads.New(t.TempDir(), beads.WithProgram(program)).LiveEpics(ctx)
	if err != nil {
		t.Fatalf("reading by bd: %v", err)
	}
	from := len(bdCallsSince(t, asked, 0))

	server := factoryOf(asked, listedEpics)
	kept, err := keptGateway(t, program, server.open(t)).LiveEpics(ctx)
	if err != nil {
		t.Fatalf("reading over the kept connection: %v", err)
	}
	if calls := bdCallsSince(t, asked, from); len(calls) != 0 {
		t.Errorf("expected no bd started, got %q", calls)
	}
	if want := []string{"mw-f", "mw-e", "mw-i"}; !slices.Equal(fromBd, want) || !slices.Equal(kept, want) {
		t.Errorf("expected %q both ways, got %q by bd and %q kept", want, fromBd, kept)
	}
}

func TestLiveEpicsAsksBdWhenTheKeptConnectionFails(t *testing.T) {
	s := &keptServer{}
	s.fail.Store(true)
	program, _ := standInLists(t, [][2]string{{" list --type epic ", printed(listedEpics, "mw-i")}})
	ids, err := keptGateway(t, program, s.open(t)).LiveEpics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"mw-i"}) {
		t.Fatalf("expected bd's one epic, got %q", ids)
	}
}

// icedBeads are held beads in the icebox, among one held without the label, one
// not held, a gate (bd hides it) and an epic.
var icedBeads = []listed{
	{id: "mw-e.1", status: "deferred", typ: "task", parent: "mw-e", priority: 2, hour: 9, labels: []string{"icebox"}, blockers: []string{"mw-e.9"}},
	{id: "mw-e.2", status: "deferred", typ: "task", parent: "mw-e", priority: 2, hour: 10, labels: []string{"icebox"}},
	{id: "mw-e.12", status: "deferred", typ: "task", parent: "mw-e", priority: 2, hour: 9, labels: []string{"icebox"}},
	{id: "mw-e.3", status: "deferred", typ: "bug", parent: "mw-e", priority: 1, hour: 8, labels: []string{"bug", "icebox"}},
	{id: "mw-z", status: "deferred", typ: "task", priority: 0, hour: 7, labels: []string{"icebox"}},
	{id: "mw-mol-1", status: "deferred", typ: "molecule", priority: 3, hour: 9, labels: []string{"icebox"}},
	{id: "mw-e.4", status: "deferred", typ: "task", parent: "mw-e", priority: 2, hour: 9},
	{id: "mw-e.5", status: "open", typ: "task", parent: "mw-e", priority: 2, hour: 9, labels: []string{"icebox"}},
	{id: "mw-e.6", status: "deferred", typ: "gate", parent: "mw-e", priority: 2, hour: 9, labels: []string{"icebox"}},
	{id: "mw-f", status: "deferred", typ: "epic", priority: 2, hour: 9, labels: []string{"icebox"}},
}

// mw-gq6.2356: IcedBeads started a bd though the kept connection holds the held
// beads. bd lists them the most urgent first, the newest first among those, and
// by id among those filed at once.
func TestIcedBeadsIsReadOverTheKeptConnectionAsBdListsIt(t *testing.T) {
	ctx := context.Background()
	order := []string{"mw-z", "mw-e.3", "mw-e.2", "mw-e.1", "mw-e.12", "mw-mol-1"}
	program, asked := standInLists(t, [][2]string{
		{" show ", listedEpic},
		{"--label icebox", printed(icedBeads, order...)},
	})

	fromBd, err := beads.New(t.TempDir(), beads.WithProgram(program)).IcedBeads(ctx)
	if err != nil {
		t.Fatalf("reading by bd: %v", err)
	}
	from := len(bdCallsSince(t, asked, 0))

	server := factoryOf(asked, icedBeads)
	kept, err := keptGateway(t, program, server.open(t)).IcedBeads(ctx)
	if err != nil {
		t.Fatalf("reading over the kept connection: %v", err)
	}
	if calls := bdCallsSince(t, asked, from); len(calls) != 0 {
		t.Errorf("expected no bd started, got %q", calls)
	}
	if len(server.unknown) > 0 {
		t.Errorf("the stand-in server was asked what it does not know:\n%s", strings.Join(server.unknown, "\n"))
	}
	if want, got := storiesShown(fromBd), storiesShown(kept); want != got {
		t.Errorf("expected what bd lists:\n%s\ngot:\n%s", want, got)
	}
	if got := detailIDs(kept); !slices.Equal(got, order) {
		t.Errorf("expected bd's order %q, got %q", order, got)
	}
}

func TestIcedBeadsAsksBdWhenTheKeptConnectionFails(t *testing.T) {
	s := &keptServer{}
	s.fail.Store(true)
	program, _ := standInLists(t, [][2]string{
		{" show ", listedEpic},
		{"--label icebox", printed(icedBeads, "mw-e.3")},
	})
	iced, err := keptGateway(t, program, s.open(t)).IcedBeads(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := detailIDs(iced); !slices.Equal(got, []string{"mw-e.3"}) || iced[0].Merged().Rig != "millwright" {
		t.Fatalf("expected bd's one iced bead with its epic's path, got %q", got)
	}
}

// mw-gq6.2356: a read of no ids built the index of every bead under a run cache.
func TestReadOwnOfNoIDsReadsNoList(t *testing.T) {
	program, asked := standInLists(t, [][2]string{{" ready ", "[]"}, {" list ", "[]"}})
	// Nothing ready has no epics to read.
	ready, err := beads.New(t.TempDir(), beads.WithProgram(program), beads.WithRunCache()).
		ReadyWithLabel(context.Background(), "hitl")
	if err != nil {
		t.Fatal(err)
	}
	if len(ready) != 0 {
		t.Fatalf("expected nothing ready, got %v", detailIDs(ready))
	}
	if lists := listsAsked(t, asked, 0); len(lists) != 0 {
		t.Errorf("expected no list asked for no ids, got %q", lists)
	}
}
