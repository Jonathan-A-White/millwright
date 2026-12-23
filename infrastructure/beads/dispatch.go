package beads

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// ReadyForHost implements application.WorkTracker. bd is asked once for
// everything ready and unclaimed anywhere in the database; each story's epic is
// then read for the defaults it inherits, once per epic however many stories
// hang from it.
//
// A story whose Path names no host is not offered to any host. A dispatcher
// that took one would be guessing, and the cheapest guess to get wrong on a
// two-host factory is which machine a story belongs on. A story whose Path
// names domain.HostAuto is offered to every host: whichever takes it writes
// its own name in place of "auto" when it claims.
//
// A story that has child beads is offered all the same, with Children set:
// it is a parent, and mw dispatch says so when it passes it over rather than
// leaving it out unexplained (mw-gq6.1086).
//
// A Gateway with a kept connection reads it, and RunningStories,
// RunningElsewhere, RunningEverywhere and WorkInHand, from the live beads over
// that connection (keptwork.go), and starts no bd unless it fails (mw-gq6.612).
func (g *Gateway) ReadyForHost(ctx context.Context, host string) ([]application.StoryDetail, error) {
	if host == "" {
		return nil, fmt.Errorf("which host are the ready stories for?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return onHost(live.ready(), host, true), nil
	}
	out, err := g.call(ctx, "ready", "--unassigned", "--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	stories, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what is ready on %s: %w", host, err)
	}
	on, err := g.onHost(ctx, stories, host, true)
	if err != nil {
		return nil, err
	}
	return g.withChildren(ctx, on)
}

// withChildren sets, on each of details, how many beads that are not closed hang
// from it (mw-gq6.1086): one more bd list, and only when there is a story to
// look at. The kept connection counts them from the live beads it has already
// read (liveListing.ready).
func (g *Gateway) withChildren(ctx context.Context, details []application.StoryDetail) ([]application.StoryDetail, error) {
	if len(details) == 0 {
		return details, nil
	}
	live, ok := g.unfinishedInRun(ctx)
	if !ok {
		out, err := g.call(ctx, "list", "--status", strings.Join(unfinishedStatuses, ","),
			"--exclude-type", "mail,event", "--limit", "0", "--json")
		if err != nil {
			return nil, err
		}
		if live, err = decodeBeads(out); err != nil {
			return nil, fmt.Errorf("reading which beads have children: %w", err)
		}
	}
	counts := map[string]int{}
	for _, b := range live {
		if b.Parent != "" {
			counts[b.Parent]++
		}
	}
	for i := range details {
		details[i].Children = counts[details[i].Story.ID]
	}
	return details, nil
}

// ReadyWithLabel implements application.WorkTracker. It is `bd ready` narrowed
// by a label, so bd applies its own idea of blocked, held and claimed, and
// unlike ReadyForHost it neither asks for unassigned beads nor drops the ones
// whose Path names no host: a bead for the Governor is nobody's to dispatch.
// A Gateway with a kept connection reads it from the live beads as bd's idea of
// ready is applied there (keptwork.go), and StoryState from the story's labels
// (mw-gq6.613).
func (g *Gateway) ReadyWithLabel(ctx context.Context, label string) ([]application.StoryDetail, error) {
	if strings.TrimSpace(label) == "" {
		return nil, fmt.Errorf("which label are the ready stories carrying?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return live.readyWithLabel(label), nil
	}
	out, err := g.call(ctx, "ready", "--label", label, "--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	beads, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what is ready under the label %s: %w", label, err)
	}
	details, err := g.overlaid(ctx, beads)
	if err != nil {
		return nil, err
	}
	// As the kept connection's listing does, the ones with children carry their
	// count (mw-gq6.1090).
	return g.withChildren(ctx, details)
}

// ClosedWithLabel implements application.ClosedTodoCards: `bd list` of the
// closed beads carrying label, closed at since or later, epics left out.
func (g *Gateway) ClosedWithLabel(ctx context.Context, label string, since time.Time) ([]application.StoryDetail, error) {
	if strings.TrimSpace(label) == "" {
		return nil, fmt.Errorf("which label are the closed beads carrying?")
	}
	out, err := g.call(ctx, "list", "--status", StatusClosed, "--label", label, "--closed-after", since.UTC().Format(time.RFC3339),
		"--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	beads, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what was closed under the label %s: %w", label, err)
	}
	return g.overlaid(ctx, beads)
}

var _ application.VerifyBeads = (*Gateway)(nil)

// ClosedStories implements application.VerifyBeads: `bd list` of the closed
// beads, closed at since or later, epics left out, each with the reason it was
// closed and whether it carries a supersedes link (bd supersede leaves no
// close reason, only the link).
func (g *Gateway) ClosedStories(ctx context.Context, since time.Time) ([]application.ClosedStory, error) {
	if g.cache != nil {
		if kept, ok := g.cache.closed.get("all", since); ok {
			return kept, nil
		}
	}
	closed, err := g.readClosedStories(ctx, since)
	if err == nil && g.cache != nil {
		g.cache.closed.put("all", since, closed)
	}
	return closed, err
}

func (g *Gateway) readClosedStories(ctx context.Context, since time.Time) ([]application.ClosedStory, error) {
	if closed, ok := g.closedOverConnection(ctx, since); ok {
		return closed, nil
	}
	out, err := g.call(ctx, "list", "--status", StatusClosed, "--closed-after", since.UTC().Format(time.RFC3339),
		"--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	beads, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what was closed since %s: %w", since.UTC().Format(time.RFC3339), err)
	}
	closed := make([]application.ClosedStory, 0, len(beads))
	for _, b := range beads {
		story := application.ClosedStory{
			ID: b.ID, Title: b.Title, Type: b.Type, EpicID: b.Parent, CloseReason: b.CloseReason, ClosedAt: b.closedAt(),
			Rig: b.pathMetadata()["rig"], Host: b.pathMetadata()["host"],
		}
		for _, e := range b.edges() {
			if e.Kind == "supersedes" && e.Issue == b.ID {
				story.Superseded = true
			}
		}
		closed = append(closed, story)
	}
	return closed, nil
}

// ClosedStoriesOfRig is `bd list` of the stories of one rig closed at since or
// later, newest first and at most limit of them, epics left out and the free text
// of each row omitted (mw-gq6.790). The rig and host of each row are its own
// metadata's: a story that carries no path of its own (it takes its epic's) has
// none here.
//
// With a run cache a rig read again in the run, from a time no earlier, is
// answered from the first read (mw-gq6.1286). Over a kept connection it is one
// query and no bd, and a row holds no epic (mw-gq6.1323).
func (g *Gateway) ClosedStoriesOfRig(ctx context.Context, rig string, since time.Time, limit int) ([]application.ClosedStory, error) {
	key := "rig " + rig + " " + strconv.Itoa(limit)
	if g.cache != nil {
		if kept, ok := g.cache.closed.get(key, since); ok {
			return kept, nil
		}
	}
	closed, err := g.readClosedStoriesOfRig(ctx, rig, since, limit)
	if err == nil && g.cache != nil {
		g.cache.closed.put(key, since, closed)
	}
	return closed, err
}

func (g *Gateway) readClosedStoriesOfRig(ctx context.Context, rig string, since time.Time, limit int) ([]application.ClosedStory, error) {
	if closed, ok := g.closedOfRigOverConnection(ctx, rig, since, limit); ok {
		return closed, nil
	}
	out, err := g.call(ctx, "list", "--status", StatusClosed, "--closed-after", since.UTC().Format(time.RFC3339),
		"--exclude-type", "epic", "--metadata-field", "rig="+rig, "--sort", "closed", "--brief",
		"--limit", strconv.Itoa(limit), "--json")
	if err != nil {
		return nil, err
	}
	beads, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what %s closed since %s: %w", rig, since.UTC().Format(time.RFC3339), err)
	}
	closed := make([]application.ClosedStory, 0, len(beads))
	for _, b := range beads {
		closed = append(closed, application.ClosedStory{
			ID: b.ID, Title: b.Title, Type: b.Type, EpicID: b.Parent, CloseReason: b.CloseReason, ClosedAt: b.closedAt(),
			Rig: b.pathMetadata()["rig"], Host: b.pathMetadata()["host"],
		})
	}
	return closed, nil
}

// IcedBeads implements application.IcedBeads: `bd list` of the held beads
// carrying the icebox label, epics left out.
func (g *Gateway) IcedBeads(ctx context.Context) ([]application.StoryDetail, error) {
	beads, err := g.storiesWithStatus(ctx, StatusDeferred, application.LabelIcebox)
	if err != nil {
		return nil, fmt.Errorf("reading the iced beads: %w", err)
	}
	return g.overlaid(ctx, beads)
}

var _ application.HeldWithLabel = (*Gateway)(nil)

// HeldWithLabel implements application.HeldWithLabel: the held beads carrying
// label, epics left out, read from the live beads over a kept connection and by
// `bd list --status deferred --label` otherwise. Each carries the count of its
// open children, as ReadyWithLabel's do.
func (g *Gateway) HeldWithLabel(ctx context.Context, label string) ([]application.StoryDetail, error) {
	if strings.TrimSpace(label) == "" {
		return nil, fmt.Errorf("which label are the held beads carrying?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		var found []application.StoryDetail
		children := live.childCounts()
		for _, b := range live.withStatus(StatusDeferred) {
			if slices.Contains(b.Labels, label) {
				detail := live.shown(b)
				detail.Children = children[detail.Story.ID]
				found = append(found, detail)
			}
		}
		return found, nil
	}
	beads, err := g.storiesWithStatus(ctx, StatusDeferred, label)
	if err != nil {
		return nil, fmt.Errorf("reading the held beads under the label %s: %w", label, err)
	}
	details, err := g.overlaid(ctx, beads)
	if err != nil {
		return nil, err
	}
	return g.withChildren(ctx, details)
}

// RunningStories implements application.WorkTracker: what this host has in
// flight, which is what a concurrency cap counts.
func (g *Gateway) RunningStories(ctx context.Context, host string) ([]application.StoryDetail, error) {
	if host == "" {
		return nil, fmt.Errorf("which host's running stories?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return onHost(live.details(live.withStatus(StatusInProgress)), host, false), nil
	}
	stories, err := g.inProgressStories(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading what is running on %s: %w", host, err)
	}
	return g.onHost(ctx, stories, host, false)
}

// RunningElsewhere implements application.WorkTracker: what the hosts other
// than this one have in flight. A story whose Path names no host, or still names
// domain.HostAuto, was claimed by none and is left out.
func (g *Gateway) RunningElsewhere(ctx context.Context, host string) ([]application.StoryDetail, error) {
	if host == "" {
		return nil, fmt.Errorf("which host's running stories are the others'?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return elsewhere(live.details(live.withStatus(StatusInProgress)), host), nil
	}
	stories, err := g.inProgressStories(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading what is running beside %s: %w", host, err)
	}
	details, err := g.overlaid(ctx, stories)
	if err != nil {
		return nil, err
	}
	return elsewhere(details, host), nil
}

// RunningEverywhere implements application.RunningEverywhere: the in-progress
// list read once and narrowed twice, to what is running on host, as
// RunningStories lists it, and to what the other hosts hold, as RunningElsewhere
// does. Each read of the list is seconds against a server (mw-gq6.492).
func (g *Gateway) RunningEverywhere(ctx context.Context, host string) (here, away []application.StoryDetail, err error) {
	if host == "" {
		return nil, nil, fmt.Errorf("which host's running stories?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		running := live.details(live.withStatus(StatusInProgress))
		return onHost(running, host, false), elsewhere(running, host), nil
	}
	stories, err := g.inProgressStories(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("reading what is running on %s and beside it: %w", host, err)
	}
	details, err := g.overlaid(ctx, stories)
	if err != nil {
		return nil, nil, err
	}
	for _, detail := range details {
		switch {
		case detail.Merged().Host == host:
			here = append(here, detail)
		case detail.ClaimedAwayFrom(host) != "":
			away = append(away, detail)
		}
	}
	return here, away, nil
}

// LiveClaims implements application.LiveClaims: the open and held stories
// pathed to host whose claim lease is live, which a session works though a hold
// and un-hold made them something other than in progress (mw-gq6.879). Over the
// kept connection it is read from the one listing the pass already holds; without
// one it lists the open stories, one bd, and the held ones are left out as
// WorkInHand leaves them.
func (g *Gateway) LiveClaims(ctx context.Context, host string, now time.Time) ([]application.StoryDetail, error) {
	if host == "" {
		return nil, fmt.Errorf("which host's live claims?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return application.LiveOpenClaims(now, onHost(live.details(append(live.withStatus(StatusOpen), live.withStatus(StatusDeferred)...)), host, false)), nil
	}
	open, err := g.storiesWithStatus(ctx, StatusOpen, "")
	if err != nil {
		return nil, fmt.Errorf("reading what is open on %s: %w", host, err)
	}
	var claimed []bead
	for _, story := range open {
		if application.ClaimHost(story.Assignee) != "" {
			claimed = append(claimed, story)
		}
	}
	details, err := g.onHost(ctx, claimed, host, false)
	if err != nil {
		return nil, err
	}
	return application.LiveOpenClaims(now, details), nil
}

// HeldStories implements application.HeldStories: the held beads, epics and the
// iced left out. Over the kept connection it is read from the listing the pass
// already holds; without one, one bd list.
func (g *Gateway) HeldStories(ctx context.Context) ([]application.StoryDetail, error) {
	var details []application.StoryDetail
	if live, ok := g.liveOverConnection(ctx); ok {
		details = live.details(live.withStatus(StatusDeferred))
	} else {
		beads, err := g.storiesWithStatus(ctx, StatusDeferred, "")
		if err != nil {
			return nil, fmt.Errorf("reading the held stories: %w", err)
		}
		if details, err = g.overlaid(ctx, beads); err != nil {
			return nil, err
		}
	}
	var held []application.StoryDetail
	for _, detail := range details {
		if !detail.Iced() {
			held = append(held, detail)
		}
	}
	return held, nil
}

// WorkInHand implements application.WorkTracker: everything ready and
// unclaimed, and everything claimed and unfinished, on every host. It is the
// two listings a dispatcher makes, read once each with every distinct epic's
// defaults read once between them: two bd calls, plus one per distinct epic
// whose defaults a story inherits and bd did not inline.
//
// Nothing here narrows to a host, and nothing judges whether a host is awake:
// mw status does both, from what this returns and the note the host left.
func (g *Gateway) WorkInHand(ctx context.Context) (application.WorkInHand, error) {
	if live, ok := g.liveOverConnection(ctx); ok {
		return live.workInHand(), nil
	}
	out, err := g.call(ctx, "ready", "--unassigned", "--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return application.WorkInHand{}, err
	}
	ready, err := decodeBeads(out)
	if err != nil {
		return application.WorkInHand{}, fmt.Errorf("reading what is ready: %w", err)
	}

	claimed, err := g.inProgressStories(ctx)
	if err != nil {
		return application.WorkInHand{}, fmt.Errorf("reading what is claimed: %w", err)
	}

	// An open story that still names a host as its assignee is in neither
	// listing above: `bd ready --unassigned` skips it for the claim and the
	// in-progress listing for the status (mw-gq6.417).
	open, err := g.storiesWithStatus(ctx, StatusOpen, "")
	if err != nil {
		return application.WorkInHand{}, fmt.Errorf("reading what is open: %w", err)
	}
	var stale []bead
	for _, story := range open {
		if story.Status == StatusOpen && application.ClaimHost(story.Assignee) != "" {
			stale = append(stale, story)
		}
	}

	// What is held, as the kept connection's listing has it (mw-gq6.1090).
	held, err := g.storiesWithStatus(ctx, StatusDeferred, "")
	if err != nil {
		return application.WorkInHand{}, fmt.Errorf("reading what is held: %w", err)
	}

	n, m, k := len(ready), len(ready)+len(claimed), len(ready)+len(claimed)+len(stale)
	details, err := g.overlaid(ctx, append(append(append(ready, claimed...), stale...), held...))
	if err != nil {
		return application.WorkInHand{}, err
	}
	// Every story carries how many children hang from it, as the kept
	// connection's listing does (mw-gq6.1089, mw-gq6.1097): mw status shows a
	// parent as ready otherwise, and a claimed, running or held task with
	// children of its own is a parent to the readers of those lists as well.
	counted, err := g.withChildren(ctx, details)
	if err != nil {
		return application.WorkInHand{}, err
	}
	return application.WorkInHand{Ready: counted[:n:n], Running: counted[n:m:m], OpenClaimed: counted[m:k:k], Held: counted[k:]}, nil
}

// onHost narrows beads to the stories worked on one host, with each story's
// epic defaults overlaid. A story that may be worked on any host is admitted
// only when anyHost says so: what is ready may be taken anywhere, but what is
// running is on the host that claimed it, which wrote its name on it.
func (g *Gateway) onHost(ctx context.Context, stories []bead, host string, anyHost bool) ([]application.StoryDetail, error) {
	details, err := g.overlaid(ctx, stories)
	if err != nil {
		return nil, err
	}
	return onHost(details, host, anyHost), nil
}

// overlaid is beads read as stories, each with its epic's default Path
// overlaid. Every distinct epic is read once, however many stories hang from
// it, and not at all when bd inlined the epic with the story; all the epics
// wanted are read in a single bd, since over a slow link a bd apiece is
// seconds apiece (mw-gq6.356).
func (g *Gateway) overlaid(ctx context.Context, stories []bead) ([]application.StoryDetail, error) {
	var wanted []string
	seen := map[string]bool{}
	for _, story := range stories {
		if _, found := story.parentPath(); !found && story.Parent != "" && !seen[story.Parent] {
			seen[story.Parent] = true
			wanted = append(wanted, story.Parent)
		}
	}
	epics, err := g.readOwn(ctx, wanted)
	if err != nil {
		return nil, fmt.Errorf("reading the epics %s: %w", strings.Join(wanted, ", "), err)
	}

	var details []application.StoryDetail
	for _, story := range stories {
		path, found := story.parentPath()
		if !found && story.Parent != "" {
			epic, known := epics[story.Parent]
			if !known {
				return nil, fmt.Errorf("reading the epic %s of story %s: no bead %s in %s", story.Parent, story.ID, story.Parent, g.vault)
			}
			path = domain.PathFromMetadata(epic.pathMetadata())
		}
		details = append(details, story.detail(path))
	}
	return details, nil
}

// BlockedForHost implements application.WorkTracker. `bd blocked --json` finds
// the stories a dependency holds back, but not their epic: its rows carry
// no parent, and no labels. So the candidates are read back, all of them in one
// bd list (readOwn) and not a bd show apiece, which against a server was a
// connection and a dozen statements each: 240 connections and 3,565 statements
// took 195.87 s at load 25 (mw-gq6.1341). A listing prints a story's links as
// edges, closed blockers among them, so what a story waits on is narrowed to
// the blockers its row in `bd blocked` names, as bd show narrows it. The epics'
// defaults are overlaid once for all of them, each epic read once however many
// stories hang from it.
//
// The poured steps of every running story are in `bd blocked` too, each waiting
// on the step before it, and there are far more of them than stories. A row
// carries nothing to tell a step by but its id, whose "-mol-" bd gives every
// bead of a molecule (the same mark the event spring reads), so steps are left
// out before any read: over a slow link each read is seconds.
//
// A Gateway with a kept connection reads the blocked stories from the live
// beads (liveListing.blockedForHost) and starts no bd: `bd blocked` alone was
// 385 statements and 25 s for 188 blocked stories (mw-gq6.1341).
func (g *Gateway) BlockedForHost(ctx context.Context, host string) ([]application.StoryDetail, error) {
	if host == "" {
		return nil, fmt.Errorf("which host are the blocked stories for?")
	}
	if live, ok := g.liveOverConnection(ctx); ok {
		return live.blockedForHost(host), nil
	}
	out, err := g.call(ctx, "blocked", "--json")
	if err != nil {
		return nil, err
	}
	candidates, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading what is blocked on %s: %w", host, err)
	}

	var wanted []string
	stillOpen := map[string][]string{}
	for _, candidate := range candidates {
		if candidate.Type == TypeEpic || candidate.Status != StatusOpen || candidate.Assignee != "" || isPouredStep(candidate.ID) {
			continue
		}
		wanted = append(wanted, candidate.ID)
		stillOpen[candidate.ID] = candidate.BlockedBy
	}
	read, err := g.readOwn(ctx, wanted)
	if err != nil {
		return nil, fmt.Errorf("reading the blocked stories: %w", err)
	}
	var shown []bead
	for _, id := range wanted {
		story, ok := read[id]
		if !ok {
			return nil, fmt.Errorf("reading the blocked story %s: no bead %s in %s", id, id, g.vault)
		}
		shown = append(shown, story)
	}
	details, err := g.overlaid(ctx, shown)
	if err != nil {
		return nil, err
	}

	var blocked []application.StoryDetail
	for _, detail := range details {
		if open := stillOpen[detail.Story.ID]; len(open) > 0 {
			detail.Needs = slices.DeleteFunc(slices.Clone(detail.Needs), func(need string) bool { return !slices.Contains(open, need) })
		}
		if detail.Merged().Host == host {
			blocked = append(blocked, detail)
		}
	}
	return blocked, nil
}

// isPouredStep says whether a bead's id is that of a bead bd made by pouring a
// formula: a molecule's root or one of its steps, which bd names <prefix>-mol-<id>.
func isPouredStep(id string) bool {
	return strings.Contains(id, "-mol-")
}

// ReleaseClaim implements application.WorkTracker. The story goes back to open
// and to nobody: bd offers only unassigned stories as ready, so leaving the
// assignee on a released story would hide it from every dispatcher. A Gateway
// that names its actor has the update carry --if-assignee naming it, so a
// give-back can never clear a claim another actor has since taken: bd writes
// nothing and exits 13 when the story is no longer this actor's to give back.
// A Gateway with no actor of its own — the same case run guards with
// --actor — has nothing to compare against and asks for none.
func (g *Gateway) ReleaseClaim(ctx context.Context, id string) error {
	return g.ReleaseClaimHeldBy(ctx, id, g.actor, time.Time{})
}

// ReleaseClaimHeldBy implements application.WorkTracker: ReleaseClaim with
// --if-assignee naming holder, the actor the story is assigned to, which for a
// claim made on another host is that host's and not this Gateway's. An empty
// holder is this Gateway's own actor.
//
// claimedAt, when the claim the caller read was made (zero asks for no check),
// is compared as ReleaseQueuedHeldBy does: bd guards on the assignee alone, so a
// claim given back and taken again by the same actor is told apart by reading
// the story back just before the update (mw-gq6.1751).
func (g *Gateway) ReleaseClaimHeldBy(ctx context.Context, id, holder string, claimedAt time.Time) error {
	return g.giveClaimBack(ctx, id, holder, StatusOpen, claimedAt)
}

// HoldClaimHeldBy implements application.WorkTracker: ReleaseClaimHeldBy that
// leaves the story deferred (held) instead of open, in the one bd update, so no
// dispatcher sees it open in between (mw-gq6.597).
func (g *Gateway) HoldClaimHeldBy(ctx context.Context, id, holder string, claimedAt time.Time) error {
	return g.giveClaimBack(ctx, id, holder, StatusDeferred, claimedAt)
}

// ClearRunState implements application.WorkTracker: the one `bd update` that
// ClaimStory's run:* removal is, without the claim. bd takes a label the story
// does not carry as nothing to do.
func (g *Gateway) ClearRunState(ctx context.Context, id string) error {
	args := []string{"update", id}
	for _, run := range application.RunStates {
		args = append(args, "--remove-label", application.RunState+":"+run)
	}
	_, err := g.call(ctx, args...)
	return err
}

// ReleaseQueuedHeldBy implements application.WorkTracker: ClearRunState and
// ReleaseClaimHeldBy in the one `bd update`, guarded with --if-assignee on
// holder, which an empty holder makes "nobody" (bd's own reading of an empty
// value). A refusal is told apart from another failure by reading the story
// back, as HoldStory does: one now held by someone else wraps
// application.ErrStoryMovedOn.
//
// bd guards on the assignee and the status only, not on a claim's own record
// (ClaimedAtField), so a claim given back and taken again by the same actor is
// told apart by reading the story back just before the update: claimedAt, when
// the claim the caller read was made, is compared with it. That leaves the span
// of one read and one update, not the caller's whole run (mw-gq6.1743).
func (g *Gateway) ReleaseQueuedHeldBy(ctx context.Context, id, holder string, claimedAt time.Time) error {
	if err := g.claimMovedOn(ctx, id, holder, claimedAt); err != nil {
		return err
	}
	args := []string{"update", id, "--status", StatusOpen, "--assignee", ""}
	for _, run := range application.RunStates {
		args = append(args, "--remove-label", application.RunState+":"+run)
	}
	args = append(args, "--if-assignee", holder)
	_, err := g.call(ctx, args...)
	if err == nil {
		return nil
	}
	if story, readErr := g.showOne(ctx, id); readErr == nil && story.Assignee != holder {
		return fmt.Errorf("%s is held by %q, not %q, so nothing was written: %w (%w)", id, story.Assignee, holder, application.ErrStoryMovedOn, err)
	}
	return err
}

// claimMovedOn reads the story back and says, wrapping ErrStoryMovedOn, that the
// claim holder holds was made at some other time than claimedAt: it was given
// back and taken again by the same actor since the caller read it. A zero
// claimedAt asks for no check, and a story that cannot be read is left to the
// update's own guard.
func (g *Gateway) claimMovedOn(ctx context.Context, id, holder string, claimedAt time.Time) error {
	if claimedAt.IsZero() {
		return nil
	}
	if story, err := g.showOne(ctx, id); err == nil && story.Assignee == holder && !story.claimedAt().Equal(claimedAt) {
		return fmt.Errorf("%s was claimed at %s, not %s, so nothing was written: %w", id, story.claimedAt().Format(time.RFC3339), claimedAt.Format(time.RFC3339), application.ErrStoryMovedOn)
	}
	return nil
}

// giveClaimBack clears the assignee and sets status, guarded on holder and, when
// claimedAt is not zero, on the claim made at that time.
func (g *Gateway) giveClaimBack(ctx context.Context, id, holder, status string, claimedAt time.Time) error {
	if holder == "" {
		holder = g.actor
	}
	if err := g.claimMovedOn(ctx, id, holder, claimedAt); err != nil {
		return err
	}
	args := []string{"update", id, "--status", status, "--assignee", ""}
	if holder != "" {
		args = append(args, "--if-assignee", holder)
	}
	_, err := g.call(ctx, args...)
	return err
}

// StateNotesLayout is the time at the head of each line SetStoryState appends to a
// story's notes: UTC, to the second, ending in Z. The line is
// "<time> <dimension>=<value> <actor> <reason>" (docs/bd-timeouts.md).
const StateNotesLayout = "2006-01-02T15:04:05Z"

// SetStoryState implements application.WorkTracker. A story's state is its
// `<dimension>:<value>` label, which a person or a later mw reads at a glance,
// and one dated line in the story's own notes saying what changed, by whom and
// why. It is one `bd update`: no event bead is filed, so no dependency cycle
// check runs to meet bd's 10 s pool deadline (mw-t5shinh.12, docs/bd-timeouts.md).
//
// A dimension with a fixed set of values (run, rebase, mergedtests) has the
// others' labels removed blind, as ClearRunState does, so nothing is read first;
// one whose values are open (mainred names a bead) has its label read first.
func (g *Gateway) SetStoryState(ctx context.Context, id, dimension, value, reason string) error {
	if dimension == "" {
		return fmt.Errorf("recording the state of %s: which dimension?", id)
	}
	var old []string
	if known, fixed := fixedStates(dimension); fixed {
		old = known
	} else {
		var err error
		if old, err = g.labelledValues(ctx, id, dimension); err != nil {
			return err
		}
	}
	args := []string{"update", id}
	for _, was := range old {
		if was != value {
			args = append(args, "--remove-label", dimension+":"+was)
		}
	}
	actor := g.actor
	if actor == "" {
		actor = "unknown"
	}
	line := fmt.Sprintf("%s %s=%s %s %s", g.clock().UTC().Format(StateNotesLayout), dimension, value, actor, reason)
	args = append(args, "--add-label", dimension+":"+value, "--append-notes="+strings.TrimRight(line, " "))
	_, err := g.call(ctx, args...)
	return err
}

// fixedStates is every value a dimension of a story's state takes, when mw names
// them all.
func fixedStates(dimension string) ([]string, bool) {
	switch dimension {
	case application.RunState:
		return application.RunStates, true
	case application.RebaseState:
		return []string{application.RebaseSentBack}, true
	case application.MergedTestsState:
		return []string{application.MergedTestsSentBack}, true
	}
	return nil, false
}

// labelledValues is the values the story carries under dimension now, read over
// the kept connection or by one show. A story that cannot be read is an error:
// writing the new label beside an old one would leave two.
func (g *Gateway) labelledValues(ctx context.Context, id, dimension string) ([]string, error) {
	if value, ok := g.stateOverConnection(ctx, id, dimension); ok {
		if value == "" {
			return nil, nil
		}
		return []string{value}, nil
	}
	story, err := g.showOne(ctx, id)
	if err != nil {
		return nil, err
	}
	var values []string
	for _, label := range story.Labels {
		if value, found := strings.CutPrefix(label, dimension+":"); found {
			values = append(values, value)
		}
	}
	return values, nil
}

// StoryState implements application.WorkTracker. A dimension nobody has ever
// set is not a failure here — a story nobody has recorded anything about simply
// has no state, which is "". bd says so in two ways, depending on the version:
// by exiting non-zero, and by printing "(no <dimension> state set)" and exiting
// zero (verified on bd 1.3.0). Both are read as nothing.
func (g *Gateway) StoryState(ctx context.Context, id, dimension string) (string, error) {
	switch {
	case strings.TrimSpace(id) == "":
		return "", fmt.Errorf("reading a state: which story?")
	case strings.TrimSpace(dimension) == "":
		return "", fmt.Errorf("reading the state of %s: which dimension?", id)
	}
	if value, ok := g.stateOverConnection(ctx, id, dimension); ok {
		return value, nil
	}
	out, _, err := g.run(ctx, "state", id, dimension)
	if err != nil {
		return "", nil
	}
	said := strings.TrimSpace(string(out))
	if strings.HasPrefix(said, "(no ") && strings.HasSuffix(said, "state set)") {
		return "", nil
	}
	return said, nil
}

var _ application.StoriesState = (*Gateway)(nil)
var _ application.OpenMolecules = (*Gateway)(nil)

// StoriesState implements application.StoriesState: StoryState for several
// stories. Over the kept connection it is one query for all of them; without it,
// or when it fails, each is read as StoryState reads it, and one that cannot be
// read is left out for the caller to read alone.
func (g *Gateway) StoriesState(ctx context.Context, ids []string, dimension string) (map[string]string, error) {
	if strings.TrimSpace(dimension) == "" {
		return nil, fmt.Errorf("reading the states of %d stories: which dimension?", len(ids))
	}
	var wanted []string
	for _, id := range ids {
		if strings.TrimSpace(id) != "" && !slices.Contains(wanted, id) {
			wanted = append(wanted, id)
		}
	}
	if states, ok := g.statesOverConnection(ctx, wanted, dimension); ok {
		return states, nil
	}
	states := make(map[string]string, len(wanted))
	for _, id := range wanted {
		if value, err := g.StoryState(ctx, id, dimension); err == nil {
			states[id] = value
		}
	}
	return states, nil
}

// OpenMolecules implements application.OpenMolecules: OpenMolecule for several
// roots. Over the kept connection it is one read of the live beads for all of
// them, a root not found open in it left out for the caller to read alone;
// without it, or when it fails, each is read as OpenMolecule reads it, and
// one that cannot be read is left out for the caller to read alone, to fail as a
// read of it alone does.
func (g *Gateway) OpenMolecules(ctx context.Context, rootIDs []string) (map[string]application.Molecule, error) {
	var wanted []string
	for _, id := range rootIDs {
		if strings.TrimSpace(id) != "" && !slices.Contains(wanted, id) {
			wanted = append(wanted, id)
		}
	}
	if open, ok := g.moleculesOverConnection(ctx, wanted); ok {
		return open, nil
	}
	open := make(map[string]application.Molecule, len(wanted))
	for _, id := range wanted {
		if molecule, err := g.OpenMolecule(ctx, id); err == nil {
			open[id] = molecule
		}
	}
	return open, nil
}

// OpenMolecule implements application.WorkTracker: the root bead of a poured
// formula, if it is still open, with the steps of it that are not closed. A root
// bd says it has no record of is a missing molecule, not a failure; any other
// way of not being able to read it is one, so that a dispatch that cannot tell
// does not pour a second molecule on a guess.
func (g *Gateway) OpenMolecule(ctx context.Context, rootID string) (application.Molecule, error) {
	if strings.TrimSpace(rootID) == "" {
		return application.Molecule{}, nil
	}
	root, err := g.showOne(ctx, rootID)
	if err != nil {
		if strings.Contains(err.Error(), "no issues found") || strings.Contains(err.Error(), "not found") {
			return application.Molecule{}, nil
		}
		return application.Molecule{}, fmt.Errorf("reading the molecule %s: %w", rootID, err)
	}
	if root.Status == StatusClosed {
		return application.Molecule{}, nil
	}
	open, err := g.OpenSteps(ctx, rootID)
	if err != nil {
		return application.Molecule{}, err
	}
	return application.Molecule{RootID: rootID, Steps: open}, nil
}

// OpenSteps implements application.WorkTracker: the step beads of a poured
// formula that are not closed. They come back in the order they are worked, so
// that the first one still open is the first thing the session did not do.
func (g *Gateway) OpenSteps(ctx context.Context, moleculeID string) ([]application.FormulaStep, error) {
	if strings.TrimSpace(moleculeID) == "" {
		return nil, nil
	}
	poured, kept := g.childrenInRun(ctx, moleculeID, false)
	if !kept {
		out, err := g.call(ctx, "list", "--parent", moleculeID, "--limit", "0", "--json")
		if err != nil {
			return nil, err
		}
		if poured, err = decodeBeads(out); err != nil {
			return nil, fmt.Errorf("reading the steps of %s: %w", moleculeID, err)
		}
	}

	open := make([]bead, 0, len(poured))
	for _, step := range poured {
		if step.Status != StatusClosed {
			open = append(open, step)
		}
	}
	return inWorkedOrder(open), nil
}

// Formulas implements application.WorkTracker: the formulas bd can pour here,
// which are the files installed under the database's own formulas directory.
func (g *Gateway) Formulas(ctx context.Context) ([]string, error) {
	out, err := g.call(ctx, "formula", "list", "--json")
	if err != nil {
		return nil, err
	}
	var installed []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &installed); err != nil {
		return nil, fmt.Errorf("reading the installed formulas: %w", err)
	}
	names := make([]string, 0, len(installed))
	for _, formula := range installed {
		if formula.Name != "" {
			names = append(names, formula.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// PourFormula implements application.WorkTracker. Pouring is two calls: bd
// makes the beads and says which id it gave each step, and then the steps are
// read back for what they say, because the pouring says only their ids.
func (g *Gateway) PourFormula(ctx context.Context, formula, storyID, title string, bug bool) (application.Molecule, error) {
	switch {
	case strings.TrimSpace(formula) == "":
		return application.Molecule{}, fmt.Errorf("pouring a formula for %s: which formula?", storyID)
	case strings.TrimSpace(storyID) == "":
		return application.Molecule{}, fmt.Errorf("pouring %s: which story?", formula)
	}

	args := []string{"mol", "pour", formula, "--var", "story=" + storyID, "--var", "title=" + title}
	if bug {
		// A formula that does not declare kind takes it without complaint, so a
		// vault whose copy is older than the rig's still pours.
		args = append(args, "--var", "kind=bug")
	}
	args = append(args, "--json")
	since := time.Now().Add(-pourSinceMargin)
	out, errs, err := g.run(ctx, args...)
	if err != nil {
		// bd refusing what it was asked to make (a step title over its limit) is
		// the story's fault and will be the same next time; a bd that could not
		// be run, or reached its database, is not, and is reported as before.
		reason := said(out, errs)
		if refusedAtPour(reason) {
			return application.Molecule{}, &application.PourRefused{Formula: formula, Story: storyID, Reason: reason}
		}
		failure := g.failed(err, out, errs, args)
		// An open breaker or a refused connection is before bd did anything.
		if breakerOpen(reason) {
			return application.Molecule{}, &application.PourLeft{Err: failure}
		}
		return application.Molecule{}, g.pourLeft(ctx, failure, title, since)
	}
	var poured struct {
		Root string `json:"new_epic_id"`
	}
	if err := json.Unmarshal(out, &poured); err != nil {
		return application.Molecule{}, g.pourLeft(ctx, fmt.Errorf("reading what pouring %s for %s made: %w", formula, storyID, err), title, since)
	}
	if poured.Root == "" {
		return application.Molecule{}, g.pourLeft(ctx, fmt.Errorf("%s poured %s for %s without saying what it made", g.program, formula, storyID), title, since)
	}

	steps, err := g.steps(ctx, poured.Root)
	if err != nil {
		return application.Molecule{}, &application.PourLeft{
			Err:   fmt.Errorf("reading the steps of %s poured for %s: %w", formula, storyID, err),
			Beads: []string{poured.Root},
		}
	}
	return application.Molecule{Formula: formula, RootID: poured.Root, Steps: steps}, nil
}

// pourSinceMargin is how far before a pour began its molecule is looked for:
// bd writes a bead's creation time, on this host's clock, to the second.
const pourSinceMargin = 2 * time.Second

// pourLeft is the failure why of a pour, with the molecules it made before it
// failed: a pour that timed out after bd's SQL commit has made them all. They
// are the molecules of the story's title made since the try began, read by one
// bd list; when that fails too, the failure says they could not be read.
func (g *Gateway) pourLeft(ctx context.Context, why error, title string, since time.Time) *application.PourLeft {
	left := &application.PourLeft{Err: why}
	out, err := g.call(ctx, "list", "--type", TypeMolecule, "--all", "--created-after", since.UTC().Format(time.RFC3339), "--limit", "0", "--json")
	if err != nil {
		left.Unread = err
		return left
	}
	made, err := decodeBeads(out)
	if err != nil {
		left.Unread = err
		return left
	}
	for _, molecule := range made {
		if strings.TrimSpace(molecule.Title) == strings.TrimSpace(title) {
			left.Beads = append(left.Beads, molecule.ID)
		}
	}
	return left
}

// refusedAtPour says whether what bd said on failing to pour is a refusal of
// the beads it would make, rather than a fault of bd or its database: its
// limit on the length of a title, which a step title with the story's title
// in it can pass although the story's own does not (mw-gq6.244).
func refusedAtPour(said string) bool {
	return strings.Contains(said, "characters or less")
}

// FormulaStepTitles implements application.FormulaTitles: the titles of an
// installed formula's steps, with {{story}} and {{title}} still in them.
func (g *Gateway) FormulaStepTitles(ctx context.Context, formula string) ([]string, error) {
	out, err := g.call(ctx, "formula", "show", formula, "--json")
	if err != nil {
		return nil, err
	}
	var shown struct {
		Steps []struct {
			Title string `json:"title"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(out, &shown); err != nil {
		return nil, fmt.Errorf("reading the steps of the formula %s: %w", formula, err)
	}
	titles := make([]string, 0, len(shown.Steps))
	for _, step := range shown.Steps {
		titles = append(titles, step.Title)
	}
	return titles, nil
}

// steps reads a molecule's step beads and puts them in the order they are
// worked. bd lists them in no particular order, but each step waits on the one
// before it, so the order is in the dependencies.
func (g *Gateway) steps(ctx context.Context, root string) ([]application.FormulaStep, error) {
	out, err := g.call(ctx, "list", "--parent", root, "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	poured, err := decodeBeads(out)
	if err != nil {
		return nil, err
	}
	return inWorkedOrder(poured), nil
}

// inWorkedOrder sorts a molecule's steps into the order they are worked: a step
// comes after every sibling it waits on. Steps that wait on nothing, and steps
// whose waiting cannot be untangled, come out in id order, so that the result
// is the same however bd happened to list them.
func inWorkedOrder(steps []bead) []application.FormulaStep {
	sort.Slice(steps, func(i, j int) bool { return steps[i].ID < steps[j].ID })

	sibling := make(map[string]bool, len(steps))
	for _, step := range steps {
		sibling[step.ID] = true
	}
	waitingOn := make(map[string][]string, len(steps))
	for _, step := range steps {
		for _, edge := range step.edges() {
			if edge.Kind != "parent-child" && sibling[edge.DependsOn] && edge.Issue == step.ID {
				waitingOn[step.ID] = append(waitingOn[step.ID], edge.DependsOn)
			}
		}
	}

	done := make(map[string]bool, len(steps))
	ordered := make([]application.FormulaStep, 0, len(steps))
	for len(ordered) < len(steps) {
		took := false
		for _, step := range steps {
			if done[step.ID] || !ready(waitingOn[step.ID], done) {
				continue
			}
			done[step.ID] = true
			ordered = append(ordered, application.FormulaStep{
				ID: step.ID, Title: step.Title, Description: step.Description,
			})
			took = true
		}
		if took {
			continue
		}
		// Every step left waits on another that is itself waiting: a circle bd
		// should not have poured. Take them in id order rather than loop.
		for _, step := range steps {
			if done[step.ID] {
				continue
			}
			done[step.ID] = true
			ordered = append(ordered, application.FormulaStep{
				ID: step.ID, Title: step.Title, Description: step.Description,
			})
		}
	}
	return ordered
}

// ready reports whether every step this one waits on has been taken already.
func ready(waitingOn []string, done map[string]bool) bool {
	for _, on := range waitingOn {
		if !done[on] {
			return false
		}
	}
	return true
}

// FiledSmokeExamples implements application.GristSmokeFiled: one `bd list` of
// the beads carrying the smoke_examples metadata, closed ones left out (bd's
// list leaves them out unless asked), each example with the bead that names it;
// and, when examples are asked after, one `bd list` of every open bead, whose
// title or description may name one of them (application.NamesSmokeExample); a
// mail, a molecule and its steps are not asked (application.FilesSmokeExample).
func (g *Gateway) FiledSmokeExamples(ctx context.Context, examples []string) (map[string]string, error) {
	out, err := g.call(ctx, "list", "--has-metadata-key", application.SmokeExamplesField, "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	beads, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading the beads that name failing smoke examples: %w", err)
	}
	found := map[string]string{}
	for _, b := range beads {
		detail := b.detail(domain.Path{})
		if detail.Closed() {
			continue
		}
		for _, example := range detail.SmokeExamples {
			if _, named := found[example]; !named {
				found[example] = b.ID
			}
		}
	}
	if len(examples) == 0 {
		return found, nil
	}
	out, err = g.call(ctx, "list", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	all, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading the open beads that name failing smoke examples in their text: %w", err)
	}
	for _, b := range all {
		detail := b.detail(domain.Path{})
		if detail.Closed() || !application.FilesSmokeExample(b.Type, b.ID) {
			continue
		}
		for _, example := range examples {
			if _, named := found[example]; !named && (application.NamesSmokeExample(detail.Story.Title, example) || application.NamesSmokeExample(detail.Description, example)) {
				found[example] = b.ID
			}
		}
	}
	return found, nil
}

var _ application.GristSmokeFiled = (*Gateway)(nil)
