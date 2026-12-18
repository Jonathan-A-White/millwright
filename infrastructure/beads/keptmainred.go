package beads

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mainRedHoldsQuery is a row for each label of the form mainred:<state>
// (application.MainRedState): the story's id and the label. One range of the
// label, and mainred:fixed left out by readMainRedHolds: with the second range
// a `<>` makes, the server read the labels by their key of the story's id, every
// one, whenever it had no statistics of them (mw-gq6.2044).
// The stories' own status and metadata, the epic each hangs from and the epics'
// metadata, which holds the Path a story's rig is read from, are read apart by
// the ids found, as readQueuedStories reads them (mw-gq6.2030). A join of the
// labels with the beads, and a left join with the dependencies before it, were
// each planned as a read of every row of a table when the server had gathered
// the statistics of some tables and not of others (mw-gq6.2043, mw-gq6.2044).
var mainRedHoldsQuery = "select l.issue_id as id, l.label as label from labels l" +
	" where l.label like " + sqlQuoted(application.MainRedState+":%")

// MainRedHolds implements application.MainRedHoldReader over the kept
// connection: one query for the labels that hold a story on main's red, and
// others, by ids, for the stories not closed and for their epics. With no
// connection, or when it fails (said in the follower's log), it errs and the
// follower names no carrier by these holds.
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
	var labelled []held
	var ids, epics []string
	for rows.Next() {
		var h held
		var label string
		if err := rows.Scan(&h.id, &label); err != nil {
			return nil, err
		}
		h.wait = strings.TrimPrefix(label, application.MainRedState+":")
		if h.wait == application.MainRedFixed {
			continue
		}
		labelled = append(labelled, h)
		ids = append(ids, h.id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(labelled) == 0 {
		return nil, nil
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	stories, err := readBeadsByID(bounded, db, ids)
	if err != nil {
		return nil, err
	}
	// a story that is no bead, or is closed, holds nothing
	var found []held
	ids = ids[:0]
	for _, h := range labelled {
		story, exists := stories[h.id]
		if !exists || story.status == "closed" {
			continue
		}
		h.metadata = story.metadata
		found = append(found, h)
		ids = append(ids, h.id)
	}
	if len(found) == 0 {
		return nil, nil
	}
	slices.Sort(ids)
	parents, err := readParents(bounded, db, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].parent = parents[found[i].id]
		if found[i].parent != "" {
			epics = append(epics, found[i].parent)
		}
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
