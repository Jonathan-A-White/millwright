package beads

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mainRedHoldsQuery is a row for each story not closed that carries a mainred
// label other than mainred:fixed (application.MainRedState): its id, its own
// metadata, the label, and the id of the epic it hangs from. The epics'
// metadata, which holds the Path a story's rig is read from, is read apart by
// the ids found, as readQueuedStories reads it (mw-gq6.2030).
var mainRedHoldsQuery = "select i.id as id, i.metadata as metadata, l.label as label, d.depends_on_issue_id as parent_id" +
	" from issues i join labels l on l.issue_id = i.id" +
	" left join dependencies d on d.issue_id = i.id and d.type = 'parent-child'" +
	" where l.label like " + sqlQuoted(application.MainRedState+":%") +
	" and l.label <> " + sqlQuoted(application.MainRedState+":"+application.MainRedFixed) +
	" and i.status <> 'closed' order by i.id"

// MainRedHolds implements application.MainRedHoldReader over the kept
// connection: one query for the stories held on main's red and one more, by
// their ids, for their epics. With no connection, or when it fails (said in the
// follower's log), it errs and the follower names no carrier by these holds.
func (g *Gateway) MainRedHolds(ctx context.Context) ([]application.MainRedHold, error) {
	db := g.keptDB()
	if db == nil {
		return nil, errNoKeptConnection
	}
	holds, err := readMainRedHolds(ctx, db)
	if err != nil {
		g.keptFailed(ctx, "the stories held on main's red", err)
		return nil, err
	}
	return holds, nil
}

func readMainRedHolds(ctx context.Context, db *sql.DB) ([]application.MainRedHold, error) {
	bounded, cancel := context.WithTimeout(ctx, headQueryBound)
	defer cancel()
	rows, err := db.QueryContext(bounded, mainRedHoldsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type held struct {
		id, wait, parent string
		metadata         sql.NullString
	}
	var found []held
	var epics []string
	for rows.Next() {
		var h held
		var label string
		var parent sql.NullString
		if err := rows.Scan(&h.id, &h.metadata, &label, &parent); err != nil {
			return nil, err
		}
		h.wait, h.parent = strings.TrimPrefix(label, application.MainRedState+":"), parent.String
		if h.parent != "" {
			epics = append(epics, h.parent)
		}
		found = append(found, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(found) == 0 {
		return nil, nil
	}
	slices.Sort(epics)
	epicBeads, err := readBeadsByID(bounded, db, slices.Compact(epics))
	if err != nil {
		return nil, err
	}
	var holds []application.MainRedHold
	for _, h := range found {
		story := bead{ID: h.id, Metadata: metadataOf(h.metadata)}
		defaults := domain.PathFromMetadata(bead{Metadata: metadataOf(epicBeads[h.parent].metadata)}.pathMetadata())
		rig := defaults.Overlay(domain.PathFromMetadata(story.pathMetadata())).Rig
		holds = append(holds, application.MainRedHold{ID: h.id, Rig: rig, Wait: h.wait})
	}
	return holds, nil
}

var _ application.MainRedHoldReader = (*Gateway)(nil)
