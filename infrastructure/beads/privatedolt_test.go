package beads

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// privateDolt starts a Dolt server of the test's own, on a free port of this
// host with a data folder and a home under the test's temp directory, never the
// served one (the beads server on this host is not read or written), and returns
// a database opened on it. It skips the test when there is no dolt on PATH. The
// database is named sf, as the beads the Governor's hosts serve are, and holds
// the tables the kept reads touch (privateSchema).
func privateDolt(t *testing.T) *recordedDB {
	t.Helper()
	dolt, err := exec.LookPath("dolt")
	if err != nil {
		t.Skip("dolt is not on PATH")
	}
	root := t.TempDir()
	home, data := filepath.Join(root, "home"), filepath.Join(root, "data")
	for _, dir := range []string{home, data} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "HOME="+home, "DOLT_ROOT_PATH="+home)
	for _, args := range [][]string{
		{"config", "--global", "--add", "user.name", "mw-test"},
		{"config", "--global", "--add", "user.email", "mw-test@example.invalid"},
		{"init"},
	} {
		cmd := exec.Command(dolt, args...)
		cmd.Dir, cmd.Env = data, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("dolt %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	listener.Close()

	server := exec.Command(dolt, "sql-server", "-H", "127.0.0.1", "-P", port)
	server.Dir, server.Env = data, env
	if err := server.Start(); err != nil {
		t.Fatalf("starting the private dolt server: %v", err)
	}
	t.Cleanup(func() {
		server.Process.Kill()
		server.Wait()
	})

	cfg := mysql.NewConfig()
	cfg.User, cfg.Net, cfg.Addr = "root", "tcp", "127.0.0.1:"+port
	cfg.Timeout = 5 * time.Second
	var admin *sql.DB
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		admin, err = sql.Open("mysql", cfg.FormatDSN())
		if err == nil && admin.Ping() == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the private dolt server did not come up: %v", err)
		}
	}
	t.Cleanup(func() { admin.Close() })
	if _, err := admin.Exec("create database sf"); err != nil {
		t.Fatal(err)
	}
	cfg.DBName = "sf"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	recorded := &recordedDB{}
	recorded.DB = sql.OpenDB(&recordingConnector{Connector: connector, into: recorded})
	t.Cleanup(func() { recorded.DB.Close() })
	for _, statement := range privateSchema {
		if _, err := recorded.DB.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	// The server gathers the statistics its planner reads in the background, table
	// by table, and a plan made while only some tables had theirs was a different
	// one (mw-gq6.2043); the collector is stopped, so the state of the statistics
	// is what gatherStats says and nothing else.
	if _, err := recorded.DB.Exec("call dolt_stats_stop()"); err != nil {
		t.Fatal(err)
	}
	recorded.reset()
	return recorded
}

// seededTables are the tables of the beads' own that the seeded queue fills.
var seededTables = []string{"issues", "labels", "dependencies"}

// gatherStats puts the statistics of the server in one known state: every
// statistic it held is dropped, and then those of the tables named are gathered,
// none for none.
func (r *recordedDB) gatherStats(t *testing.T, tables ...string) {
	t.Helper()
	for _, statement := range append([]string{"call dolt_stats_purge()"}, analyses(tables)...) {
		if _, err := r.DB.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	r.reset()
}

func analyses(tables []string) []string {
	var statements []string
	for _, table := range tables {
		statements = append(statements, "analyze table "+table)
	}
	return statements
}

// statsStates is every set of the seeded tables whose statistics may have been
// gathered when a plan is asked for: the server's collector passes through each
// of them while it works over a vault's tables one after another.
func statsStates() [][]string {
	var states [][]string
	for mask := 0; mask < 1<<len(seededTables); mask++ {
		var state []string
		for i, table := range seededTables {
			if mask&(1<<i) != 0 {
				state = append(state, table)
			}
		}
		states = append(states, state)
	}
	return states
}

// planFaults is what a plan says that a read of a few rows may not: a subquery
// for each row (a derived table, SubqueryAlias, is none), a first key with no
// end, or every row of the beads or of the dependencies read as a table
// (mw-gq6.2030).
func planFaults(plan string) []string {
	// a derived table is a SubqueryAlias node, read once; a subquery for each row
	// is a Subquery or an exists
	lowered := strings.ReplaceAll(strings.ToLower(plan), "subqueryalias", "")
	var faults []string
	for _, fault := range []string{"exists", "subquery", "semilookupjoin", "name: issues", "name: dependencies"} {
		if strings.Contains(lowered, fault) {
			faults = append(faults, fault)
		}
	}
	// a first key with no end is a read of the whole table (the plan of an edge
	// read by a join with the beads it names was one over every dependency)
	if strings.Contains(plan, "{[NULL, ∞)") {
		faults = append(faults, "{[NULL, ∞)")
	}
	return faults
}

// privateSchema is the part of the beads' tables the kept reads of the queue and
// the follower's reads touch, with the keys the beads' own tables carry on the
// columns they are read by: the bead's id, a dependency's issue and the issue it
// names, a label's issue and the label, an event's or a comment's issue and time.
var privateSchema = []string{
	"create table issues (id varchar(255) primary key, status varchar(32) not null default 'open'," +
		" issue_type varchar(32) not null default 'task', assignee varchar(255), metadata json," +
		" title varchar(500) not null default '', description text, acceptance_criteria text, estimated_minutes int," +
		" created_at datetime, started_at datetime, updated_at datetime, closed_at datetime, priority int not null default 2," +
		" index idx_issues_status (status))",
	"create table comments (id char(36) primary key, issue_id varchar(255) not null, author varchar(255) not null default ''," +
		" text longtext, created_at datetime not null default current_timestamp," +
		" index idx_comments_created_at (created_at), index idx_comments_issue (issue_id)," +
		" index idx_comments_issue_created_id (issue_id, created_at, id))",
	"create table events (id char(36) primary key, issue_id varchar(255) not null, event_type varchar(32) not null," +
		" actor varchar(255) not null default '', created_at datetime not null default current_timestamp," +
		" index idx_events_created_at (created_at), index idx_events_issue (issue_id))",
	"create table leases (issue_id varchar(255) primary key, lease_expires_at datetime)",
	"create table labels (issue_id varchar(255) not null, label varchar(255) not null," +
		" primary key (issue_id, label), index idx_labels_label (label))",
	"create table dependencies (issue_id varchar(255) not null, depends_on_issue_id varchar(255)," +
		" depends_on_wisp_id varchar(255), depends_on_external varchar(255), type varchar(32) not null," +
		" created_at datetime, index idx_dependencies_issue (issue_id), index idx_dependencies_depends (depends_on_issue_id))",
}

// recordedDB is a database that keeps the text of every statement sent over it.
type recordedDB struct {
	*sql.DB
	mu   sync.Mutex
	sent []string
}

func (r *recordedDB) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = nil
}

// queries is every statement sent since the last reset.
func (r *recordedDB) queries() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sent...)
}

func (r *recordedDB) record(query string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, query)
}

// plan is what the server says it will do for query, one line to a node.
func (r *recordedDB) plan(query string) (string, error) {
	rows, err := r.DB.Query("explain format=tree " + query)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		plan = append(plan, line)
	}
	return strings.Join(plan, "\n"), rows.Err()
}

type recordingConnector struct {
	driver.Connector
	into *recordedDB
}

func (c *recordingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &recordingConn{Conn: conn, into: c.into}, nil
}

type recordingConn struct {
	driver.Conn
	into *recordedDB
}

func (c *recordingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	queryer, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, fmt.Errorf("the driver's connection cannot be asked directly")
	}
	c.into.record(query)
	return queryer.QueryContext(ctx, query, args)
}
