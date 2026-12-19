package beads

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// seedQueue fills the private server with the stories of the queue: each of the
// five waits (or does not) in its own way, and a few thousand other beads and
// edges stand about them, so that the server's plan is the one it makes of a
// vault with work in it (mw-gq6.2030).
func seedQueue(t *testing.T, db *recordedDB) {
	t.Helper()
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.DB.Exec(statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	bead := func(id, status, kind, assignee, metadata string) {
		var holder any
		if assignee != "" {
			holder = assignee
		}
		exec("insert into issues (id, status, issue_type, assignee, metadata, description, acceptance_criteria, created_at, updated_at)"+
			" values (?, ?, ?, ?, ?, '', '', now(), now())", id, status, kind, holder, metadata)
	}
	edge := func(from, to, kind string) {
		exec("insert into dependencies (issue_id, depends_on_issue_id, type, created_at) values (?, ?, ?, now())", from, to, kind)
	}
	queued := func(id string) { exec("insert into labels (issue_id, label) values (?, 'run:queued')", id) }

	path := `{"rig":"lampas","branch":"main","harness":"claude","model":"opus","effort":"high","host":"desktop"}`
	bead("ep-free", "open", "epic", "", path)
	bead("ep-held", "open", "epic", "", path)
	bead("b-open", "open", "task", "", `{}`)
	bead("b-closed", "closed", "task", "", `{}`)
	bead("b-open2", "in_progress", "task", "", `{}`)

	// a story with no blocker, hung from an epic that has none
	bead("s-free", "open", "task", "", `{"queued_at":"2026-12-18T05:00:00Z"}`)
	edge("s-free", "ep-free", "parent-child")
	queued("s-free")
	// one blocked by an open bead, and claimed by an mw
	bead("s-open", "in_progress", "task", "mw@laptop", `{"queued_at":"2026-12-18T05:01:00Z","size":"S"}`)
	edge("s-open", "ep-free", "parent-child")
	edge("s-open", "b-open", "blocks")
	queued("s-open")
	// one blocked by a closed bead: no wait
	bead("s-closed", "open", "task", "", `{"queued_at":"2026-12-18T05:02:00Z"}`)
	edge("s-closed", "ep-free", "parent-child")
	edge("s-closed", "b-closed", "waits-for")
	queued("s-closed")
	// one blocked by a bead that is no bead: a wait
	bead("s-missing", "open", "task", "", `{"queued_at":"2026-12-18T05:03:00Z"}`)
	edge("s-missing", "ep-free", "parent-child")
	edge("s-missing", "b-gone", "conditional-blocks")
	queued("s-missing")
	// one whose epic is blocked
	bead("s-epic", "open", "task", "", `{"queued_at":"2026-12-18T05:04:00Z"}`)
	edge("s-epic", "ep-held", "parent-child")
	edge("ep-held", "b-open2", "blocks")
	queued("s-epic")
	// edges that are no wait: a link to a bead open, and a story with no epic
	bead("s-related", "open", "task", "", `{"rig":"millwright"}`)
	edge("s-related", "b-open", "relates-to")
	queued("s-related")
	// a story held on main's red, which no queue reads
	bead("s-red", "open", "task", "", `{}`)
	edge("s-red", "ep-free", "parent-child")
	exec("insert into labels (issue_id, label) values ('s-red', 'mainred:carrier-x')")
	// a story a batch does not land: an epic, and one closed
	bead("ep-queued", "open", "epic", "", path)
	queued("ep-queued")
	bead("s-done", "closed", "task", "", `{}`)
	queued("s-done")

	// the rest of the vault: closed beads, each with an edge to its epic and one
	// to another bead, and some with labels
	var issues, edges, labels []string
	for i := 0; i < 3000; i++ {
		id := fmt.Sprintf("old-%d", i)
		issues = append(issues, fmt.Sprintf("('%s', 'closed', 'task', null, '{}')", id))
		edges = append(edges,
			fmt.Sprintf("('%s', 'ep-free', 'parent-child', now())", id),
			fmt.Sprintf("('%s', 'old-%d', 'blocks', now())", id, i/2))
		if i%3 == 0 {
			labels = append(labels, fmt.Sprintf("('%s', 'run:done')", id))
		}
	}
	exec("insert into issues (id, status, issue_type, assignee, metadata) values " + strings.Join(issues, ", "))
	exec("insert into dependencies (issue_id, depends_on_issue_id, type, created_at) values " + strings.Join(edges, ", "))
	exec("insert into labels (issue_id, label) values " + strings.Join(labels, ", "))
}

// The queue is read over the kept connection from a real server: the five ways a
// story waits or does not come out as the one query that read them with a clause
// for each row gave them, and the queue is asked of the server in no query that
// asks it, once for each queued story, whether the story waits (mw-gq6.2030).
func TestQueuedStoriesAreReadFromAPrivateServerAsTheClauseForEachRowReadThem(t *testing.T) {
	db := privateDolt(t)
	seedQueue(t, db)
	db.gatherStats(t, seededTables...)
	g := New(t.TempDir(), WithHeadDB(db.DB))

	got, err := g.QueuedStories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	at := func(clock string) time.Time {
		parsed, err := time.Parse(time.RFC3339, "2026-12-18T"+clock+"Z")
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	want := []application.QueuedStory{
		{ID: "s-closed", Rig: "lampas", QueuedAt: at("05:02:00"), Status: "open"},
		{ID: "s-epic", Rig: "lampas", QueuedAt: at("05:04:00"), Status: "open", Blocked: true},
		{ID: "s-free", Rig: "lampas", QueuedAt: at("05:00:00"), Status: "open"},
		{ID: "s-missing", Rig: "lampas", QueuedAt: at("05:03:00"), Status: "open", Blocked: true},
		{ID: "s-open", Rig: "lampas", QueuedAt: at("05:01:00"), Status: "in_progress", Claimed: true, Blocked: true},
		{ID: "s-related", Rig: "millwright", Status: "open"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected\n%+v\ngot\n%+v", want, got)
	}

	assertPlansAreSmall(t, db, db.queries())
}

// assertPlansAreSmall fails for each of queries whose plan has a fault
// (planFaults).
func assertPlansAreSmall(t *testing.T, db *recordedDB, queries []string) {
	t.Helper()
	for _, query := range queries {
		plan, err := db.plan(query)
		if err != nil {
			t.Fatalf("the plan of %q: %v", query, err)
		}
		t.Logf("QUERY %s\nPLAN\n%s", query, plan)
		if faults := planFaults(plan); len(faults) > 0 {
			t.Errorf("the server reads every row of a table, or a subquery for each row (%s), in the plan of\n%s\n%s",
				strings.Join(faults, ", "), query, plan)
		}
	}
}

// The steps of a formula's root are found by the edges that name the root and
// read by their ids, and no query of the read has the server read every bead or
// every dependency (mw-gq6.2030: the same fault as the queue's, a subquery over
// the dependencies in the condition on the beads).
func TestTheStepsOfARootAreReadByTheirIdsFromAPrivateServer(t *testing.T) {
	db := privateDolt(t)
	seedQueue(t, db)
	db.gatherStats(t, seededTables...)
	var said strings.Builder
	g := New(t.TempDir(), WithHeadDB(db.DB), WithKeptSaid(&said))

	steps, ok := g.stepsOverConnection(context.Background(), "ep-held")
	if !ok {
		t.Fatalf("expected the steps to be read over the connection: %s", said.String())
	}
	if len(steps) != 1 || steps[0].ID != "s-epic" {
		t.Fatalf("expected the one step s-epic, got %+v", steps)
	}
	if len(steps[0].edges()) == 0 {
		t.Fatalf("expected the step to carry its edges, got %+v", steps[0])
	}
	none, ok := g.stepsOverConnection(context.Background(), "b-closed")
	if !ok || len(none) != 0 {
		t.Fatalf("expected no steps of a bead nothing hangs from, got %+v, %v", none, ok)
	}

	assertPlansAreSmall(t, db, db.queries())
}

// The reads of the queue keep their plans whichever of the tables the server has
// gathered the statistics of: its collector works through the tables one after
// another, and the plan of the queue's read, made after the statistics of the
// labels and before those of the beads, joined the dependencies as a table read
// whole, and failed the gate now and then (mw-gq6.2043). Every set of the three
// tables is put in the server in turn, and each read is planned under it.
func TestTheReadsOfTheQueueKeepTheirPlansInEveryStateOfTheStatisticsOfAPrivateServer(t *testing.T) {
	db := privateDolt(t)
	seedQueue(t, db)
	g := New(t.TempDir(), WithHeadDB(db.DB), WithKeptSaid(&strings.Builder{}))

	for _, state := range statsStates() {
		t.Run("gathered:"+strings.Join(state, ","), func(t *testing.T) {
			db.gatherStats(t, state...)
			if _, err := g.QueuedStories(context.Background()); err != nil {
				t.Fatal(err)
			}
			queued := db.queries()

			db.reset()
			holds, err := g.MainRedHolds(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if want := []application.MainRedHold{{ID: "s-red", Rig: "lampas", Wait: "carrier-x"}}; !reflect.DeepEqual(holds, want) {
				t.Fatalf("expected %+v, got %+v", want, holds)
			}
			mainRed := db.queries()
			if len(mainRed) == 0 {
				t.Fatal("expected the reads of the stories held on main's red")
			}

			db.reset()
			if _, ok := g.stepsOverConnection(context.Background(), "ep-held"); !ok {
				t.Fatal("expected the steps to be read over the connection")
			}
			steps := db.queries()

			// the edges of the live beads, as readLiveOverConnection asks for them
			edges := []string{liveEdgesOf([]string{"s-free", "s-open", "ep-free"})}
			assertPlansAreSmall(t, db, append(append(append(queued, mainRed...), steps...), edges...))
		})
	}
}

// The edges of the live beads give the status of the bead each names (open,
// closed, or none for a target that is no bead), and the stories held on main's
// red are the one the seed holds, not one labelled mainred:fixed or one closed.
func TestTheLiveEdgesAndTheHoldsOnMainRedKeepTheirRowsOnAPrivateServer(t *testing.T) {
	db := privateDolt(t)
	seedQueue(t, db)
	db.gatherStats(t, seededTables...)

	rows, err := db.DB.Query(liveEdgesOf([]string{"s-open", "s-closed", "s-missing"}))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var from, kind string
		var to, status sql.NullString
		if err := rows.Scan(&from, &to, &kind, &status); err != nil {
			t.Fatal(err)
		}
		got[from+" "+kind+" "+to.String] = status.String
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"s-open parent-child ep-free":         "open",
		"s-open blocks b-open":                "open",
		"s-closed parent-child ep-free":       "open",
		"s-closed waits-for b-closed":         "closed",
		"s-missing parent-child ep-free":      "open",
		"s-missing conditional-blocks b-gone": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected\n%v\ngot\n%v", want, got)
	}

	// a story labelled mainred:fixed and one closed, beside the one held
	for _, statement := range []string{
		"insert into issues (id, status, issue_type, metadata) values ('s-fixed', 'open', 'task', '{}')",
		"insert into labels (issue_id, label) values ('s-fixed', 'mainred:fixed')",
		"insert into issues (id, status, issue_type, metadata) values ('s-red-closed', 'closed', 'task', '{}')",
		"insert into labels (issue_id, label) values ('s-red-closed', 'mainred:carrier-y')",
	} {
		if _, err := db.DB.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	g := New(t.TempDir(), WithHeadDB(db.DB), WithKeptSaid(&strings.Builder{}))
	holds, err := g.MainRedHolds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := []application.MainRedHold{{ID: "s-red", Rig: "lampas", Wait: "carrier-x"}}; !reflect.DeepEqual(holds, want) {
		t.Fatalf("expected %+v, got %+v", want, holds)
	}
}

// feedTables are the tables the follower's reads of the changes touch and whose
// statistics the server may have gathered, or not, when a plan is asked for.
var feedTables = []string{"issues", "labels", "events", "comments"}

// feedStatsStates is each set of feedTables a plan may be made under.
func feedStatsStates() [][]string {
	var states [][]string
	for mask := 0; mask < 1<<len(feedTables); mask++ {
		var state []string
		for i, table := range feedTables {
			if mask&(1<<i) != 0 {
				state = append(state, table)
			}
		}
		states = append(states, state)
	}
	return states
}

// feedNewest is the time of the newest change of the seeded feed.
var feedNewest = time.Date(2026, 12, 19, 16, 30, 0, 0, time.UTC)

// seedFeed fills the private server as a vault with a long history is: the
// beads of seedQueue, tens of thousands of events and comments spread over days
// behind them, and in the last minutes before feedNewest a change of a bead with
// a run:* label (s-free), of one with none (b-open) and of an event bead (ev-1),
// each at a time of its own (mw-gq6.2052).
func seedFeed(t *testing.T, db *recordedDB) {
	t.Helper()
	seedQueue(t, db)
	exec := func(statement string) {
		t.Helper()
		if _, err := db.DB.Exec(statement); err != nil {
			t.Fatalf("%.200s: %v", statement, err)
		}
	}
	exec("insert into issues (id, status, issue_type, metadata) values ('ev-1', 'closed', 'event', '{}')")
	stamp := func(ago time.Duration) string { return feedNewest.Add(-ago).Format(time.DateTime) }
	var events, comments []string
	flush := func() {
		if len(events) > 0 {
			exec("insert into events (id, issue_id, event_type, actor, created_at) values " + strings.Join(events, ", "))
			events = nil
		}
		if len(comments) > 0 {
			exec("insert into comments (id, issue_id, author, text, created_at) values " + strings.Join(comments, ", "))
			comments = nil
		}
	}
	// the history: one change every 20 s, back from an hour before the newest
	for i := 0; i < 40000; i++ {
		at := stamp(time.Hour + time.Duration(i)*20*time.Second)
		events = append(events, fmt.Sprintf("('e-old-%d', 'old-%d', 'status_changed', 'mw@laptop', '%s')", i, i%3000, at))
		if i%2 == 0 {
			comments = append(comments, fmt.Sprintf("('c-old-%d', 'old-%d', 'mw@laptop', 'note %d', '%s')", i, i%3000, i, at))
		}
		if len(events) == 5000 {
			flush()
		}
	}
	flush()
	// the last minutes
	for _, change := range []struct {
		bead string
		ago  time.Duration
	}{{"ev-1", 4 * time.Minute}, {"b-open", 3 * time.Minute}, {"s-free", 2 * time.Minute}, {"old-0", 0}} {
		events = append(events, fmt.Sprintf("('e-new-%s', '%s', 'label_added', 'mw@laptop', '%s')", change.bead, change.bead, stamp(change.ago)))
		comments = append(comments, fmt.Sprintf("('c-new-%s', '%s', 'mw@laptop', 'ANSWER x, txid direct:abc: yes', '%s')",
			change.bead, change.bead, stamp(change.ago+time.Second)))
	}
	flush()
}

// The follower's reads of what changed are planned by the time of the change: the
// events found by events.created_at from the since time and the beads they
// belong to looked up by id, not every event read by its bead and filtered by
// the time (395,000 rows, 2 to 5 s a pass on 2026-12-19, mw-gq6.2052). The plan
// holds in every state of the statistics of the four tables the reads touch.
func TestTheFollowersReadsOfTheChangesAreOfTheRecentRowsOnlyOnAPrivateServer(t *testing.T) {
	db := privateDolt(t)
	seedFeed(t, db)
	since := feedNewest.Add(-5 * time.Minute).Format(time.DateTime)
	for _, state := range feedStatsStates() {
		t.Run("gathered:"+strings.Join(state, ","), func(t *testing.T) {
			db.gatherStats(t, state...)
			for _, read := range []struct{ name, query, index string }{
				{"changes", changesQuery, "index: [events.created_at]"},
				{"comments", commentsQuery, "index: [comments.created_at]"},
			} {
				query := strings.ReplaceAll(read.query, "{since}", since)
				plan, err := db.plan(query)
				if err != nil {
					t.Fatalf("the plan of the %s read: %v", read.name, err)
				}
				t.Logf("%s\n%s", read.name, plan)
				if !strings.Contains(plan, read.index) || !strings.Contains(plan, "{["+since) {
					t.Errorf("expected the %s read to read by %s from the since time %s, the plan is\n%s", read.name, read.index, since, plan)
				}
				if faults := planFaults(plan); len(faults) > 0 {
					t.Errorf("the %s read has a fault in its plan (%s):\n%s", read.name, strings.Join(faults, ", "), plan)
				}
			}
		})
	}
}

// the reads as they were before mw-gq6.2052: every row of the table found by its
// bead and then filtered by the time
const (
	changesQueryBefore = "select e.id as k, e.issue_id as id, e.event_type as what, e.actor as actor, e.created_at as at, " + feedBead +
		" from events e join issues i on i.id = e.issue_id " + feedRun +
		" where e.created_at >= '{since}' and i.issue_type <> 'event'" +
		" group by e.id, e.issue_id, e.event_type, e.actor, e.created_at, i.issue_type, i.status, i.assignee order by e.created_at"
	commentsQueryBefore = "select c.id as k, c.issue_id as id, c.author as actor, c.text as text, c.created_at as at, " + feedBead +
		" from comments c join issues i on i.id = c.issue_id " + feedRun +
		" where c.created_at >= '{since}' and i.issue_type <> 'event'" +
		" group by c.id, c.issue_id, c.author, c.text, c.created_at, i.issue_type, i.status, i.assignee order by c.created_at"
)

// stringRows is every row of query as text, one slice of cells to a row, in the
// order the server gave them.
func stringRows(t *testing.T, db *recordedDB, query string) [][]string {
	t.Helper()
	rows, err := db.DB.Query(query)
	if err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	all := [][]string{cols}
	for rows.Next() {
		cells := make([]sql.NullString, len(cols))
		pointers := make([]any, len(cols))
		for i := range cells {
			pointers[i] = &cells[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		row := make([]string, len(cols))
		for i, cell := range cells {
			row[i] = cell.String
			if !cell.Valid {
				row[i] = "<null>"
			}
		}
		all = append(all, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// The reads give the rows, in the order, they gave before: the change of a bead
// with a run:* label, of one with none, and not that of an event bead; over a
// window of minutes, one of a day and one with no row in it.
func TestTheFollowersReadsOfTheChangesGiveTheRowsTheyGaveBeforeOnAPrivateServer(t *testing.T) {
	db := privateDolt(t)
	seedFeed(t, db)
	db.gatherStats(t, feedTables...)
	g := New(t.TempDir(), WithHeadDB(db.DB), WithKeptSaid(&strings.Builder{}))

	for _, since := range []time.Time{feedNewest.Add(-5 * time.Minute), feedNewest.Add(-24 * time.Hour), feedNewest.Add(time.Minute)} {
		at := since.Format(time.DateTime)
		for _, read := range []struct{ name, now, before string }{
			{"changes", changesQuery, changesQueryBefore},
			{"comments", commentsQuery, commentsQueryBefore},
		} {
			now := stringRows(t, db, strings.ReplaceAll(read.now, "{since}", at))
			before := stringRows(t, db, strings.ReplaceAll(read.before, "{since}", at))
			if !reflect.DeepEqual(now, before) {
				t.Errorf("the %s read since %s: expected\n%v\ngot\n%v", read.name, at, before, now)
			}
			if since.Equal(feedNewest.Add(-5 * time.Minute)) {
				var beads []string
				for _, row := range now[1:] {
					beads = append(beads, row[1])
				}
				if want := []string{"b-open", "s-free", "old-0"}; !reflect.DeepEqual(beads, want) {
					t.Errorf("the %s read since %s: expected the beads %v (the event bead left out), got %v", read.name, at, want, beads)
				}
			}
			if since.After(feedNewest) && len(now) != 1 {
				t.Errorf("the %s read since %s: expected no row, got %v", read.name, at, now[1:])
			}
		}
	}

	got, err := g.BeadChanges(context.Background(), feedNewest.Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range got {
		ids = append(ids, c.Bead.ID)
	}
	if want := []string{"b-open", "b-open", "s-free", "s-free", "old-0", "old-0"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("expected the changes of %v, got %v", want, ids)
	}
	if run := got[2].Bead.Run; run != "queued" {
		t.Fatalf("expected the bead s-free to carry its run state queued, got %q", run)
	}
}
