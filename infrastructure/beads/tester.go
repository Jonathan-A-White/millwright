package beads

import (
	"context"
	"fmt"
	"slices"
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

// UnfinishedStories implements application.UnfinishedLister: the beads of the
// statuses that are not closed, epics, mail, events, molecules and their steps
// left out, each story with its epic's defaults and every blocker it names. It
// is never the list of every bead, which timed out on a loaded host
// (mw-gq6.2261). A Gateway with a kept connection reads them from the live
// beads, whose edges are read by their own ids and so name a closed blocker too,
// and starts no bd unless the connection fails (mw-gq6.2315); otherwise it is
// one bd list of those statuses.
func (g *Gateway) UnfinishedStories(ctx context.Context) ([]application.StoryDetail, error) {
	if live, ok := g.liveOverConnection(ctx); ok {
		return g.unfinishedOf(ctx, live)
	}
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

// unfinishedOf is UnfinishedStories read from the live beads: those bd's own
// list would hold, gates hidden as bd hides them.
func (g *Gateway) unfinishedOf(ctx context.Context, live *liveListing) ([]application.StoryDetail, error) {
	var stories []bead
	for _, b := range live.beads {
		if !slices.Contains(unfinishedStatuses, b.Status) || application.IsPouredID(b.ID) {
			continue
		}
		switch b.Type {
		case TypeEpic, TypeMail, TypeEvent, TypeMolecule, typeGate:
			continue
		}
		stories = append(stories, b)
	}
	return g.overlaidFrom(ctx, live, inFiledOrder(stories))
}

// overlaidFrom is beads of the live listing read as stories, each with its
// parent's default Path overlaid, in the order given. What a story waits on is
// not narrowed to the open beads, as liveListing.shown narrows it. A parent the
// live beads lack, one that is closed and no epic, is read for its defaults.
func (g *Gateway) overlaidFrom(ctx context.Context, live *liveListing, stories []bead) ([]application.StoryDetail, error) {
	var absent []string
	for _, b := range stories {
		if _, held := live.byID[b.Parent]; !held && b.Parent != "" && !slices.Contains(absent, b.Parent) {
			absent = append(absent, b.Parent)
		}
	}
	closed, err := g.readOwn(ctx, absent)
	if err != nil {
		return nil, fmt.Errorf("reading the epics %s: %w", strings.Join(absent, ", "), err)
	}
	var details []application.StoryDetail
	for _, b := range stories {
		parent, held := live.byID[b.Parent]
		if !held && b.Parent != "" {
			if parent, held = closed[b.Parent]; !held {
				return nil, fmt.Errorf("reading the epic %s of story %s: no bead %s in %s", b.Parent, b.ID, b.Parent, g.vault)
			}
		}
		var defaults domain.Path
		if held {
			defaults = domain.PathFromMetadata(parent.pathMetadata())
		}
		details = append(details, b.detail(defaults))
	}
	return details, nil
}

// StoriesSince implements application.TesterStories: the beads, closed ones
// included, read as stories with their parent's defaults overlaid; epics, mail,
// events, molecules and their steps are left out, and so is a story whose times
// bd gives are all before since. A since that is not zero asks bd for no more
// than the beads updated since (listingSince).
func (g *Gateway) StoriesSince(ctx context.Context, since time.Time) ([]application.StoryDetail, error) {
	all, whole, err := g.listingSince(ctx, since, TypeMail, TypeEvent, TypeMolecule)
	if err != nil {
		return nil, err
	}
	var recent []bead
	for _, b := range inFiledOrder(all) {
		if b.Type != TypeEpic && !application.IsPouredID(b.ID) && touchedSince(b, since) {
			recent = append(recent, b)
		}
	}
	// A list of the beads updated since holds no parent that was not, so the
	// parents are read for their defaults.
	if !whole {
		return g.overlaid(ctx, recent)
	}
	byID := make(map[string]bead, len(all))
	for _, b := range all {
		byID[b.ID] = b
	}
	var touched []application.StoryDetail
	for _, b := range recent {
		var defaults domain.Path
		if parent, held := byID[b.Parent]; held {
			defaults = domain.PathFromMetadata(parent.pathMetadata())
		}
		touched = append(touched, b.detail(defaults))
	}
	return touched, nil
}

// touchedSince says whether any time bd gives of b is at since or later, or bd
// gives none.
func touchedSince(b bead, since time.Time) bool {
	d := b.ownBead()
	known := false
	for _, at := range []time.Time{d.Created, d.Updated, d.ClosedAt} {
		if at.IsZero() {
			continue
		}
		if !at.Before(since) {
			return true
		}
		known = true
	}
	return !known
}

// listingSince is the beads StoriesSince picks from, leaving out the types in
// leave, and whole says whether it is every bead, as listing reads them. A zero
// since is every bead. So is a later one where the whole list costs no bd: a run
// cache that holds it already, or a kept connection that answers, over which a
// command's sections share the one list (mw-gq6.659). Otherwise it is one bd
// list of the beads updated since (mw-gq6.2315), asked from a little earlier:
// bd's --updated-after leaves out a bead updated exactly then, and a bead's
// updated_at may lie a moment before its closed_at.
func (g *Gateway) listingSince(ctx context.Context, since time.Time, leave ...string) (all []bead, whole bool, err error) {
	if since.IsZero() || g.cache != nil && g.cache.beads.held() {
		all, err = g.listing(ctx, leave...)
		return all, true, err
	}
	if all, ok := g.keptList(ctx); ok {
		return withoutTypes(all, leave), true, nil
	}
	all, err = g.listFromBd(ctx, leave, "--updated-after", since.Add(-closedUpdatedSlack).UTC().Format(time.RFC3339))
	return all, false, err
}

// keptList is every bead but mail and events read over the kept connection, and
// kept in the run cache when there is one; ok is false when there is no
// connection or it failed.
func (g *Gateway) keptList(ctx context.Context) ([]bead, bool) {
	if g.cache == nil {
		return g.listAllOverConnection(ctx)
	}
	all, err := g.cache.beads.get(func() ([]bead, error) {
		if all, ok := g.listAllOverConnection(ctx); ok {
			return all, nil
		}
		return nil, errNoKeptConnection
	})
	return all, err == nil
}
