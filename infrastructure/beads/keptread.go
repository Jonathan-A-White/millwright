package beads

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// The follower builds the Governor's view every ten seconds and reads the
// beads' feed on every head, and each of those reads started a bd: a view was
// two, and every bd costs the server several new connections (mw-gq6.600, 400
// to 1000 a minute). A Gateway given a database (WithHeadDB) reads them over
// the connection it already keeps for the head, and starts a bd only when that
// connection fails.

// keptDB is the kept connection, or nil when there is none or it failed lately
// and is being left alone.
func (g *Gateway) keptDB() *sql.DB {
	if g.headDB == nil {
		return nil
	}
	g.headMu.Lock()
	defer g.headMu.Unlock()
	if g.clock().Before(g.headSkipUntil) {
		return nil
	}
	return g.headDB
}

// keptFailed leaves the kept connection alone for HeadConnRetryWait, unless
// the caller's own context ended it, and says in the Gateway's log (WithKeptSaid)
// that bd reads in the meantime.
func (g *Gateway) keptFailed(ctx context.Context, what string, err error) {
	if ctx.Err() != nil {
		return
	}
	g.headMu.Lock()
	first := !g.clock().Before(g.headSkipUntil)
	g.headSkipUntil = g.clock().Add(HeadConnRetryWait)
	g.headMu.Unlock()
	if first && g.keptSaid != nil {
		fmt.Fprintf(g.keptSaid, "mw: the kept beads connection failed reading %s (%v); bd reads for the next %s\n", what, err, HeadConnRetryWait)
	}
}

// sqlRows is `bd sql --json query` as the JSON array of rows bd prints, read
// over the kept connection when there is one that answers, and by bd when there
// is not. The rows read the same either way: a number is a number, a time is
// RFC 3339, anything else a string, and a null is null.
func (g *Gateway) sqlRows(ctx context.Context, query string) ([]byte, error) {
	if db := g.keptDB(); db != nil {
		out, err := keptRowsJSON(ctx, db, query)
		if err == nil {
			return out, nil
		}
		g.keptFailed(ctx, "sql", err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return g.call(ctx, "sql", "--json", query)
}

// keptRowsJSON runs query on db and prints its rows as bd sql --json does.
func keptRowsJSON(ctx context.Context, db *sql.DB, query string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, keptQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		raw := make([]sql.RawBytes, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c.Name()] = jsonOfColumn(c.DatabaseTypeName(), raw[i])
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// keptQueryBound is how long one read over the kept connection may take: a
// listing of every bead is a large read.
const keptQueryBound = 60 * time.Second

// jsonOfColumn is a column's value as bd sql --json prints it. raw is nil for a
// null; the text protocol sends every value as text, so the column's type says
// which are numbers.
func jsonOfColumn(typ string, raw sql.RawBytes) any {
	if raw == nil {
		return nil
	}
	text := string(raw)
	switch strings.TrimPrefix(strings.ToUpper(typ), "UNSIGNED ") {
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT":
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n
		}
	case "DATETIME", "TIMESTAMP":
		return rfc3339Of(text)
	}
	return text
}

// rfc3339Of is a datetime as the server prints it ("2006-01-02 15:04:05", UTC)
// in the form bd prints it; text it cannot read is left as it is.
func rfc3339Of(text string) string {
	t, err := time.ParseInLocation(time.DateTime, text, time.UTC)
	if err != nil {
		return text
	}
	return t.Format(time.RFC3339)
}

// beadsListQuery, beadLabelsQuery and beadEdgesQuery are `bd list --all` as the
// served database holds it, less the mail and the event beads: every other bead
// with its lease and a count of its comments, every label and every dependency
// of those (an edge to a bead, a wisp or an external reference, whichever it
// names). There were 14,323 mails and 10,295 events among 64,776 beads, none of
// them work, and the listing is read for every view the follower builds
// (mw-t5shinh.13). A caller that wants one of them asks for it by id. The edges
// are read from the dependencies alone and readListing keeps those of the beads
// it holds: a join with the listing's condition took 0.8 to 1.1 s of the server
// at load 12 and over, and an order by on the 90,000 dependencies as much, where
// the plain read takes 0.15 s (mw-gq6.1445). A bead's edges so come in the
// table's own order.
const (
	listedWhere     = "i.issue_type not in ('mail', 'event')"
	beadsListQuery  = beadColumns + " where " + listedWhere + " order by i.created_at, i.id"
	beadLabelsQuery = "select l.issue_id, l.label from labels l join issues i on i.id = l.issue_id where " + listedWhere +
		" order by l.issue_id, l.label"
	beadEdgesQuery = "select d.issue_id, coalesce(d.depends_on_issue_id, d.depends_on_wisp_id, d.depends_on_external) as depends_on_id, d.type" +
		" from dependencies d"
)

// beadColumns is a bead as a listing reads it, with its lease and a count of
// comments of 0, for a where and an order to follow. The count is read apart, for
// the ids of the beads listed (commentCountsOf): a subselect that grouped the
// comments of every bead there is read the whole table for any listing
// (mw-gq6.1532).
const beadColumns = "select i.id as id, i.title as title, i.description as description, i.acceptance_criteria as acceptance_criteria," +
	" i.status as status, i.issue_type as issue_type, i.assignee as assignee, i.estimated_minutes as estimated_minutes," +
	" i.created_at as created_at, i.started_at as started_at, i.updated_at as updated_at, i.closed_at as closed_at," +
	" i.priority as priority, i.metadata as metadata, le.lease_expires_at as lease_expires_at, 0 as comment_count" +
	" from issues i left join leases le on le.issue_id = i.id"

// sideChunk is how many ids one side query of a listing names at most.
const sideChunk = 1000

// idsIn is the condition that a column is one of ids: how a side query of a
// listing (its edges, its comment counts) is scoped to the beads the listing
// found, which the server reads by an index, where a join with the listing's own
// condition read the whole table (mw-gq6.1530, mw-gq6.1532).
func idsIn(column string, ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = sqlQuoted(id)
	}
	return column + " in (" + strings.Join(quoted, ", ") + ")"
}

// beadEdgesOf is beadEdgesQuery for the beads ids names: no join, no order by.
func beadEdgesOf(ids []string) string {
	return beadEdgesQuery + " where " + idsIn("d.issue_id", ids)
}

// commentCountsOf is the statements that count the comments of the beads ids
// names, one for each sideChunk of them, each a row of a bead and its count.
func commentCountsOf(ids []string) []string {
	var queries []string
	for chunk := range slices.Chunk(ids, sideChunk) {
		queries = append(queries, "select c.issue_id, count(*) as n from comments c where "+idsIn("c.issue_id", chunk)+" group by c.issue_id")
	}
	return queries
}

// listingQueries are the three reads of a listing: its beads, their labels and
// their edges. A listing whose edges are read by the ids of the beads it found
// (edgesOf) leaves edges empty: the server finds them by an index on those ids,
// where a join with the beads' own condition scanned the 90,000 dependencies
// and took three times as long (mw-gq6.1340).
type listingQueries struct {
	beads, labels, edges string
	edgesOf              func(ids []string) string
	// wholeEdges, when set, gives every row of the dependencies, read once for
	// several listings (Gateway.wholeEdges); a listing with it leaves edges empty.
	wholeEdges func(context.Context, *sql.DB) ([]edgeRow, error)
	// commentsOf, when set, gives the statements that count the comments of the
	// beads found; a listing with none leaves every count 0.
	commentsOf func(ids []string) []string
}

// listAllOverConnection is the beads `bd list --all --json` prints, read over
// the kept connection in three queries, less mail and event beads; ok is false
// when there is no connection or it failed, and the caller starts a bd.
func (g *Gateway) listAllOverConnection(ctx context.Context) (all []bead, ok bool) {
	db := g.keptDB()
	if db == nil {
		return nil, false
	}
	all, err := readListing(ctx, db, listingQueries{beads: beadsListQuery, labels: beadLabelsQuery, wholeEdges: g.wholeEdges, commentsOf: commentCountsOf}, nil)
	if err != nil {
		g.keptFailed(ctx, "every bead", err)
		return nil, false
	}
	return all, true
}

// readListing reads the beads of a listing from db, with their labels and
// dependencies. An edges query with a fourth column, the status of the bead an
// edge names, leaves it in targets by that bead's id.
func readListing(ctx context.Context, db *sql.DB, q listingQueries, targets map[string]string) ([]bead, error) {
	bounded, cancel := context.WithTimeout(ctx, keptQueryBound)
	defer cancel()

	rows, err := db.QueryContext(bounded, q.beads)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []bead
	at := map[string]int{}
	for rows.Next() {
		var (
			b                                      bead
			assignee, started, closed, lease, meta sql.NullString
			created, updated                       sql.NullString
			minutes                                sql.NullInt64
			priority                               sql.NullInt64
		)
		if err := rows.Scan(&b.ID, &b.Title, &b.Description, &b.Acceptance, &b.Status, &b.Type, &assignee, &minutes,
			&created, &started, &updated, &closed, &priority, &meta, &lease, &b.CommentCount); err != nil {
			return nil, err
		}
		b.Assignee = assignee.String
		b.EstimatedMinutes = int(minutes.Int64)
		b.CreatedAt, b.UpdatedAt = rfc3339Of(created.String), rfc3339Of(updated.String)
		if started.Valid {
			b.StartedAt = rfc3339Of(started.String)
		}
		if closed.Valid {
			b.ClosedAt = rfc3339Of(closed.String)
		}
		if lease.Valid {
			b.LeaseExpiresAt = rfc3339Of(lease.String)
		}
		if priority.Valid {
			p := int(priority.Int64)
			b.Priority = &p
		}
		if meta.Valid && meta.String != "" {
			var m map[string]any
			if json.Unmarshal([]byte(meta.String), &m) == nil && len(m) > 0 {
				b.Metadata = m
			}
		}
		at[b.ID] = len(all)
		all = append(all, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	labels, err := db.QueryContext(bounded, q.labels)
	if err != nil {
		return nil, err
	}
	defer labels.Close()
	for labels.Next() {
		var id, label string
		if err := labels.Scan(&id, &label); err != nil {
			return nil, err
		}
		if i, held := at[id]; held {
			all[i].Labels = append(all[i].Labels, label)
		}
	}
	if err := labels.Err(); err != nil {
		return nil, err
	}

	if q.commentsOf != nil && len(all) > 0 {
		ids := make([]string, len(all))
		for i, b := range all {
			ids[i] = b.ID
		}
		for _, query := range q.commentsOf(ids) {
			if err := readCommentCounts(bounded, db, query, all, at); err != nil {
				return nil, err
			}
		}
	}

	if q.wholeEdges != nil {
		rows, err := q.wholeEdges(ctx, db)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if i, held := at[r.issue]; held {
				if err := keepEdge(all, i, edge{Issue: r.issue, DependsOn: r.to, Kind: r.kind}); err != nil {
					return nil, err
				}
			}
		}
		return all, nil
	}

	edgesQuery := q.edges
	if q.edgesOf != nil {
		if len(all) == 0 {
			return all, nil
		}
		ids := make([]string, len(all))
		for i, b := range all {
			ids[i] = b.ID
		}
		edgesQuery = q.edgesOf(ids)
	}
	edges, err := db.QueryContext(bounded, edgesQuery)
	if err != nil {
		return nil, err
	}
	defer edges.Close()
	cols, err := edges.Columns()
	if err != nil {
		return nil, err
	}
	for edges.Next() {
		var e edge
		var target, status sql.NullString
		into := []any{&e.Issue, &target, &e.Kind}
		if len(cols) > 3 {
			into = append(into, &status)
		}
		if err := edges.Scan(into...); err != nil {
			return nil, err
		}
		e.DependsOn = target.String
		if targets != nil && e.DependsOn != "" {
			targets[e.DependsOn] = status.String
		}
		i, held := at[e.Issue]
		if !held {
			continue
		}
		if err := keepEdge(all, i, e); err != nil {
			return nil, err
		}
	}
	return all, edges.Err()
}

// keepEdge gives the bead at all[i] the edge e, printed as bd prints it.
func keepEdge(all []bead, i int, e edge) error {
	printed, err := json.Marshal(e)
	if err != nil {
		return err
	}
	all[i].Dependencies = append(all[i].Dependencies, printed)
	if e.Kind == "parent-child" {
		all[i].Parent = e.DependsOn
	}
	return nil
}

// readCommentCounts runs one commentCountsOf statement and gives each bead it
// names its count.
func readCommentCounts(ctx context.Context, db *sql.DB, query string, all []bead, at map[string]int) error {
	counts, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer counts.Close()
	for counts.Next() {
		var id string
		var n int
		if err := counts.Scan(&id, &n); err != nil {
			return err
		}
		if i, held := at[id]; held {
			all[i].CommentCount = n
		}
	}
	return counts.Err()
}

// queuedStoriesQuery is a row for each story in hand that carries the
// run:queued label: its id, its own metadata, its status, and whether an mw
// holds it. An epic is not a story a batch lands. The epic each hangs from, the
// epic's metadata, which holds the Path the batch is landed by, and whether the
// story waits are read apart (readQueuedStories), by the ids this query found:
// the clause for each row that read them in this query, a correlated exists over
// the dependencies joined to the beads, took 5.3 s of the served Dolt for each of
// its two uses at load 18 to 25, where the rows without it took 0.38 s, and
// passed headQueryBound (mw-gq6.2030). A left join with the dependencies, too,
// was planned as a read of every dependency whenever the server had gathered the
// statistics of the labels and not yet those of the beads (mw-gq6.2043).
var queuedStoriesQuery = "select i.id as id, i.metadata as metadata, i.status as status," +
	" coalesce(i.assignee, '') like 'mw@%' as claimed" +
	" from issues i join labels l on l.issue_id = i.id" +
	" where l.label = 'run:queued' and i.status in ('in_progress', 'open') and i.issue_type <> 'epic'" +
	" order by i.id"

// waitEdgesOf is the blocking edges (blockingKinds) of the beads ids names: a
// row for each, the bead and the bead it names, which is null for a wisp or an
// external reference. The server finds them by the index on the bead's id,
// where a join with the beads they name made it read every dependency there is.
func waitEdgesOf(ids []string) string {
	kinds := make([]string, len(blockingKinds))
	for i, kind := range blockingKinds {
		kinds[i] = sqlQuoted(kind)
	}
	return "select w.issue_id, w.depends_on_issue_id from dependencies w" +
		" where " + idsIn("w.issue_id", ids) + " and w.type in (" + strings.Join(kinds, ", ") + ")"
}

// parentEdgesOf is the edge each of the beads ids names has to the epic it hangs
// from: a row for each, the bead and the epic, read by the index on the bead's id.
func parentEdgesOf(ids []string) string {
	return "select p.issue_id, p.depends_on_issue_id from dependencies p" +
		" where " + idsIn("p.issue_id", ids) + " and p.type = 'parent-child'"
}

// readParents is the epic each of the beads ids names hangs from (parentEdgesOf),
// by the id of the bead; a bead hung from none has no entry.
func readParents(ctx context.Context, db *sql.DB, ids []string) (map[string]string, error) {
	parents := map[string]string{}
	for chunk := range slices.Chunk(ids, sideChunk) {
		rows, err := db.QueryContext(ctx, parentEdgesOf(chunk))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var from string
			var to sql.NullString
			if err := rows.Scan(&from, &to); err != nil {
				rows.Close()
				return nil, err
			}
			if _, kept := parents[from]; !kept && to.String != "" {
				parents[from] = to.String
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return parents, nil
}

// beadsByIDOf is the status and the metadata of the beads ids names, read by the
// key of the beads.
func beadsByIDOf(ids []string) string {
	return "select i.id, i.status, i.metadata from issues i where " + idsIn("i.id", ids)
}

// QueuedStories implements application.QueuedStoryReader over the kept
// connection: one query in place of the listings of the work in hand. With no
// connection, or when it fails (said in the follower's log), it errs and the
// caller lists the work.
func (g *Gateway) QueuedStories(ctx context.Context) ([]application.QueuedStory, error) {
	db := g.keptDB()
	if db == nil {
		return nil, errNoKeptConnection
	}
	stories, err := readQueuedStories(ctx, db)
	if err != nil {
		g.keptFailed(ctx, "the queued stories", err)
		return nil, err
	}
	return stories, nil
}

// readQueuedStories reads the queued stories from db. A story whose Path is not
// a whole one is read with the rig its path names, which may be none: the batch
// that lands that rig answers it (mw-gq6.1747).
func readQueuedStories(ctx context.Context, db *sql.DB) ([]application.QueuedStory, error) {
	bounded, cancel := context.WithTimeout(ctx, headQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, queuedStoriesQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type queued struct {
		id, status, parent string
		metadata           sql.NullString
		claimed            bool
	}
	var found []queued
	for rows.Next() {
		var q queued
		if err := rows.Scan(&q.id, &q.metadata, &q.status, &q.claimed); err != nil {
			return nil, err
		}
		found = append(found, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// The epic each hangs from, whether each waits, and the epics' metadata, are
	// read for the ids found.
	var ids []string
	for _, q := range found {
		ids = append(ids, q.id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	parents, err := readParents(bounded, db, ids)
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].parent = parents[found[i].id]
	}
	for _, q := range found {
		if q.parent != "" {
			ids = append(ids, q.parent)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	edges, err := readWaitEdges(bounded, db, ids)
	if err != nil {
		return nil, err
	}
	var named []string
	for _, q := range found {
		if q.parent != "" {
			named = append(named, q.parent)
		}
	}
	for _, targets := range edges {
		for _, target := range targets {
			if target != "" {
				named = append(named, target)
			}
		}
	}
	slices.Sort(named)
	held, err := readBeadsByID(bounded, db, slices.Compact(named))
	if err != nil {
		return nil, err
	}
	// A bead waits when it has a blocking edge to a bead that is not closed or is
	// no bead (an edge to a wisp or an external reference names none).
	waits := func(id string) bool {
		for _, target := range edges[id] {
			if status, ok := held[target]; target == "" || !ok || status.status != "closed" {
				return true
			}
		}
		return false
	}

	stories := []application.QueuedStory{}
	for _, q := range found {
		story := bead{ID: q.id, Metadata: metadataOf(q.metadata)}
		epic, hung := held[q.parent]
		hung = hung && q.parent != ""
		defaults := domain.PathFromMetadata(bead{Metadata: metadataOf(epic.metadata)}.pathMetadata())
		storyPath := domain.PathFromMetadata(story.pathMetadata())
		// A path that is not a whole one is still queued: the batch answers
		// it, so the rig it names (none, maybe) is kept (mw-gq6.1747).
		rig := defaults.Overlay(storyPath).Rig
		if path, err := (domain.Story{Overrides: storyPath}).PathFrom(defaults); err == nil {
			rig = path.Rig
		}
		stories = append(stories, application.QueuedStory{
			ID: q.id, Rig: rig, QueuedAt: story.queuedAt(), Status: q.status, Claimed: q.claimed,
			Blocked: waits(q.id) || (hung && waits(q.parent)),
		})
	}
	return stories, nil
}

// readWaitEdges is the blocking edges (waitEdgesOf) of the beads ids names, as
// the ids of the beads each names (empty for none), by the id of each bead.
func readWaitEdges(ctx context.Context, db *sql.DB, ids []string) (map[string][]string, error) {
	edges := map[string][]string{}
	for chunk := range slices.Chunk(ids, sideChunk) {
		rows, err := db.QueryContext(ctx, waitEdgesOf(chunk))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var from string
			var to sql.NullString
			if err := rows.Scan(&from, &to); err != nil {
				rows.Close()
				return nil, err
			}
			edges[from] = append(edges[from], to.String)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return edges, nil
}

// heldBead is the status and the metadata of a bead read by its id.
type heldBead struct {
	status   string
	metadata sql.NullString
}

// readBeadsByID is the beads ids names that exist (beadsByIDOf), by id.
func readBeadsByID(ctx context.Context, db *sql.DB, ids []string) (map[string]heldBead, error) {
	held := map[string]heldBead{}
	for chunk := range slices.Chunk(ids, sideChunk) {
		rows, err := db.QueryContext(ctx, beadsByIDOf(chunk))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var b heldBead
			var status sql.NullString
			if err := rows.Scan(&id, &status, &b.metadata); err != nil {
				rows.Close()
				return nil, err
			}
			b.status = status.String
			held[id] = b
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return held, nil
}

// metadataOf is a bead's metadata column read as bd prints it: an object, or
// nothing when the column is null or holds anything else.
func metadataOf(column sql.NullString) map[string]any {
	var metadata map[string]any
	if column.Valid && json.Unmarshal([]byte(column.String), &metadata) != nil {
		return nil
	}
	return metadata
}

var errNoKeptConnection = errors.New("there is no kept connection to the beads server")

var _ application.QueuedStoryReader = (*Gateway)(nil)

// todoDueCardsQuery is a row for each open To do card that is not an epic: its
// id and its own metadata, which holds the due time and the one it was last
// reminded for.
const todoDueCardsQuery = "select i.id as id, i.metadata as metadata" +
	" from issues i join labels l on l.issue_id = i.id" +
	" where l.label = " + "'" + application.LabelHitlTodo + "'" + " and i.status = 'open' and i.issue_type <> 'epic'" +
	" order by i.id"

// TodoDueCards implements application.TodoDueReader over the kept connection:
// the open To do cards that carry a due time, in one query, in place of the
// listing of every ready card. With no connection, or when it fails (said in
// the follower's log), it errs and the caller lists the ready cards.
func (g *Gateway) TodoDueCards(ctx context.Context) ([]application.TodoDueCard, error) {
	db := g.keptDB()
	if db == nil {
		return nil, errNoKeptConnection
	}
	cards, err := readTodoDueCards(ctx, db)
	if err != nil {
		g.keptFailed(ctx, "the To do cards", err)
		return nil, err
	}
	return cards, nil
}

// readTodoDueCards reads the To do cards with a due time from db.
func readTodoDueCards(ctx context.Context, db *sql.DB) ([]application.TodoDueCard, error) {
	bounded, cancel := context.WithTimeout(ctx, headQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, todoDueCardsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []application.TodoDueCard{}
	for rows.Next() {
		var id string
		var own sql.NullString
		if err := rows.Scan(&id, &own); err != nil {
			return nil, err
		}
		card := bead{ID: id, Metadata: metadataOf(own)}
		due := strings.TrimSpace(card.text(application.TodoDueField))
		if due == "" {
			continue
		}
		cards = append(cards, application.TodoDueCard{ID: id, Due: due, Reminded: strings.TrimSpace(card.text(application.TodoRemindedField))})
	}
	return cards, rows.Err()
}

var _ application.TodoDueReader = (*Gateway)(nil)

// noteOverConnection is `bd kv get key` over the kept connection: the note's
// value, "" for a key that is not there; ok is false when there is no
// connection or it failed, and the caller starts a bd.
func (g *Gateway) noteOverConnection(ctx context.Context, key string) (value string, ok bool) {
	db := g.keptDB()
	if db == nil {
		return "", false
	}
	bounded, cancel := context.WithTimeout(ctx, headQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, "select `value` from config where `key` = "+sqlQuoted("kv."+key))
	if err != nil {
		g.keptFailed(ctx, "a note", err)
		return "", false
	}
	defer rows.Close()
	var found sql.NullString
	if rows.Next() {
		if err := rows.Scan(&found); err != nil {
			g.keptFailed(ctx, "a note", err)
			return "", false
		}
	}
	if err := rows.Err(); err != nil {
		g.keptFailed(ctx, "a note", err)
		return "", false
	}
	return strings.TrimSpace(found.String), true
}

// notesOverConnection is `bd kv list` over the kept connection, narrowed to the
// keys with prefix; ok is false when there is no connection or it failed. With a
// run cache the table is read once and each prefix is answered from it.
func (g *Gateway) notesOverConnection(ctx context.Context, prefix string) (map[string]string, bool) {
	db := g.keptDB()
	if db == nil {
		return nil, false
	}
	var table map[string]string
	if g.cache == nil {
		var ok bool
		if table, ok = g.readKeptNotes(ctx, db); !ok {
			return nil, false
		}
	} else {
		var err error
		table, err = g.cache.keptNotes.get(func() (map[string]string, error) {
			read, ok := g.readKeptNotes(ctx, db)
			if !ok {
				return nil, errKeptNotes
			}
			return read, nil
		})
		if err != nil {
			return nil, false
		}
	}
	found := map[string]string{}
	for key, value := range table {
		if strings.HasPrefix(key, prefix) {
			found[key] = value
		}
	}
	return found, true
}

// errKeptNotes is the read of the notes over the kept connection failing, which
// readKeptNotes has already said.
var errKeptNotes = errors.New("the notes could not be read over the kept connection")

// readKeptNotes is every note, a null value left out; ok is false when the
// query failed.
func (g *Gateway) readKeptNotes(ctx context.Context, db *sql.DB) (map[string]string, bool) {
	bounded, cancel := context.WithTimeout(ctx, keptQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, "select substr(`key`, 4) as k, `value` as v from config where `key` like 'kv.%'")
	if err != nil {
		g.keptFailed(ctx, "the notes", err)
		return nil, false
	}
	defer rows.Close()
	found := map[string]string{}
	for rows.Next() {
		var key string
		var value sql.NullString
		if err := rows.Scan(&key, &value); err != nil {
			g.keptFailed(ctx, "the notes", err)
			return nil, false
		}
		if value.Valid {
			found[key] = value.String
		}
	}
	if err := rows.Err(); err != nil {
		g.keptFailed(ctx, "the notes", err)
		return nil, false
	}
	return found, true
}

// inboxWhere is the open mail assigned to a mailbox, as `bd list --type mail
// --assignee <box> --status open` lists it.
func inboxWhere(mailbox string) string {
	return "i.issue_type = 'mail' and i.assignee = " + sqlQuoted(mailbox) + " and i.status = 'open'"
}

// inboxOverConnection is the open mail of a mailbox as `bd list` prints it, read
// over the kept connection; ok is false when there is no connection or it
// failed, and the caller starts a bd.
func (g *Gateway) inboxOverConnection(ctx context.Context, mailbox string) (found []bead, ok bool) {
	return g.whereOverConnection(ctx, inboxWhere(mailbox), "a mailbox")
}
