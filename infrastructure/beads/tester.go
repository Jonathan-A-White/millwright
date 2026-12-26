package beads

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// Gateway satisfies the ports.
var (
	_ application.TesterStories    = (*Gateway)(nil)
	_ application.UnfinishedLister = (*Gateway)(nil)
)

// UnfinishedStories implements application.UnfinishedLister: one bd list of the
// statuses that are not closed, epics, mail, events, molecules and their steps
// left out, each story with its epic's defaults and every blocker it names. It
// is never the list of every bead, which timed out on a loaded host
// (mw-gq6.2261).
func (g *Gateway) UnfinishedStories(ctx context.Context) ([]application.StoryDetail, error) {
	out, err := g.call(ctx, "list", "--status", strings.Join(unfinishedStatuses, ","),
		"--exclude-type", strings.Join([]string{TypeEpic, TypeMail, TypeEvent, TypeMolecule}, ","), "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	all, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading the stories not closed: %w", err)
	}
	var stories []bead
	for _, b := range inFiledOrder(all) {
		if !application.IsPouredID(b.ID) {
			stories = append(stories, b)
		}
	}
	return g.overlaid(ctx, stories)
}

// StoriesSince implements application.TesterStories: one bd list of every
// bead, closed ones included, read as stories with their parent's defaults
// overlaid; epics, mail, events, molecules and their steps are left out, and so
// is a story whose times bd gives are all before since.
func (g *Gateway) StoriesSince(ctx context.Context, since time.Time) ([]application.StoryDetail, error) {
	all, err := g.listing(ctx, TypeMail, TypeEvent, TypeMolecule)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]bead, len(all))
	for _, b := range all {
		byID[b.ID] = b
	}
	var touched []application.StoryDetail
	for _, b := range inFiledOrder(all) {
		if b.Type == TypeEpic || application.IsPouredID(b.ID) {
			continue
		}
		var defaults domain.Path
		if parent, held := byID[b.Parent]; held {
			defaults = domain.PathFromMetadata(parent.pathMetadata())
		}
		d := b.detail(defaults)
		known, recent := false, false
		for _, at := range []time.Time{d.Created, d.Updated, d.ClosedAt} {
			known = known || !at.IsZero()
			recent = recent || (!at.IsZero() && !at.Before(since))
		}
		if !known || recent {
			touched = append(touched, d)
		}
	}
	return touched, nil
}
