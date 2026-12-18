package beads

import (
	"context"
	"database/sql"
	"slices"
)

// The tidy's two reads, the open mail of every mailbox and the open beads that
// hold the formulas, over the kept connection (mw-gq6.1544): each was a bd of
// its own in every tick of the Millhand, the only two left.
const (
	// openMailWhere is `bd list --type mail --status open`.
	openMailWhere = "i.issue_type = 'mail' and i.status = 'open'"
	// openBeadsWhere is `bd list --exclude-type mail,event`: every bead not
	// closed, mail and events left out.
	openBeadsWhere = "i.status <> 'closed' and i.issue_type not in ('mail', 'event')"
)

// openMailOverConnection is the open mail of every mailbox as `bd list` prints
// it, read over the kept connection; ok is false when there is no connection or
// it failed, and the caller starts a bd.
func (g *Gateway) openMailOverConnection(ctx context.Context) (found []bead, ok bool) {
	return g.whereOverConnection(ctx, openMailWhere, "the open mail")
}

// openBeadsOverConnection is every bead not closed, less mail and events, as
// `bd list --brief` prints it (no description, no acceptance criteria); ok is
// false when there is no connection or it failed, and the caller starts a bd.
func (g *Gateway) openBeadsOverConnection(ctx context.Context) (found []bead, ok bool) {
	db := g.keptDB()
	if db == nil {
		return nil, false
	}
	found, err := readListing(ctx, db, listingQueries{
		beads: withoutTexts(beadColumns) + " where " + openBeadsWhere + " order by i.created_at, i.id",
		labels: "select l.issue_id, l.label from labels l join issues i on i.id = l.issue_id where " + openBeadsWhere +
			" order by l.issue_id, l.label",
		edgesOf: liveEdgesOf,
	}, nil)
	if err != nil {
		g.keptFailed(ctx, "the open beads", err)
		return nil, false
	}
	return found, true
}

// whereOverConnection is the beads a condition on the issues (i) holds, with
// their labels and edges, oldest first, read over the kept connection; ok is
// false when there is no connection or it failed, and the caller starts a bd.
func (g *Gateway) whereOverConnection(ctx context.Context, where, what string) (found []bead, ok bool) {
	db := g.keptDB()
	if db == nil {
		return nil, false
	}
	found, err := readListing(ctx, db, listingQueries{
		beads: beadColumns + " where " + where + " order by i.created_at, i.id",
		labels: "select l.issue_id, l.label from labels l join issues i on i.id = l.issue_id where " + where +
			" order by l.issue_id, l.label",
		edgesOf:    beadEdgesOf,
		commentsOf: commentCountsOf,
	}, nil)
	if err != nil {
		g.keptFailed(ctx, what, err)
		return nil, false
	}
	return found, true
}

// stepsOverConnection is every bead, closed ones too, that hangs from a formula's
// root, as `bd list --parent <root> --all --brief` prints them; ok is false when
// there is no connection or it failed, and the caller starts a bd. The steps are
// found first, by the index on the bead each names, and then read by id: a
// condition that put the root's edges in a subquery of the beads' own was
// planned by the server as a read of every bead with a probe of the dependencies
// for each (mw-gq6.2030).
func (g *Gateway) stepsOverConnection(ctx context.Context, root string) (found []bead, ok bool) {
	db := g.keptDB()
	if db == nil {
		return nil, false
	}
	ids, err := readStepIDs(ctx, db, root)
	if err != nil {
		g.keptFailed(ctx, "the steps of a formula", err)
		return nil, false
	}
	if len(ids) == 0 {
		return nil, true
	}
	var steps []bead
	for chunk := range slices.Chunk(ids, sideChunk) {
		got, err := readListing(ctx, db, listingQueries{
			beads:      beadColumns + " where " + idsIn("i.id", chunk) + " order by i.created_at, i.id",
			labels:     "select l.issue_id, l.label from labels l where " + idsIn("l.issue_id", chunk) + " order by l.issue_id, l.label",
			edgesOf:    beadEdgesOf,
			commentsOf: commentCountsOf,
		}, nil)
		if err != nil {
			g.keptFailed(ctx, "the steps of a formula", err)
			return nil, false
		}
		steps = append(steps, got...)
	}
	return steps, true
}

// stepIDsQuery is the ids of the beads that hang from root.
func stepIDsQuery(root string) string {
	return "select d.issue_id from dependencies d where d.depends_on_issue_id = " + sqlQuoted(root) + " and d.type = 'parent-child'"
}

// readStepIDs is the ids of the beads that hang from root.
func readStepIDs(ctx context.Context, db *sql.DB, root string) ([]string, error) {
	bounded, cancel := context.WithTimeout(ctx, keptQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, stepIDsQuery(root))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
