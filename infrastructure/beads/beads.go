// Package beads reads and writes the factory's stories by shelling out to the
// `bd` command in the vault. It is the adapter behind application.WorkTracker.
//
// The beads database takes a single-writer lock, so a Gateway holds a mutex
// across every `bd` it starts: no two run at once through one Gateway. The one
// exception is a read against a beads server, which takes reads side by side
// and, over a link with a long round trip, is read together (mw-gq6.356).
package beads

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// Program is the beads command this package shells out to.
const Program = "bd"

// Beads' own names for the statuses the factory puts a story in: claimed, held
// back from every dispatcher, released to them again, and finished.
const (
	StatusInProgress = application.StatusInProgress
	StatusDeferred   = application.StatusHeld
	StatusOpen       = application.StatusOpen
	StatusClosed     = application.StatusClosed
)

// TypeEpic is beads' name for the type of bead an epic is filed as.
const TypeEpic = "epic"

// TypeEvent and TypeMolecule are the types of the event and molecule beads: with
// mail, most of a database.
const (
	TypeEvent    = "event"
	TypeMolecule = "molecule"
)

// typeGate is the type of a gate bead, which bd list hides.
const typeGate = "gate"

// Gateway reads and writes stories in one vault's beads database.
type Gateway struct {
	vault   string
	program string
	// dolt is the Dolt command line, run as the local user in a served host's
	// data folder for the collection the server's beads user may not call.
	dolt  string
	actor string
	sleep func(ctx context.Context, d time.Duration) error
	// createBound is how long a bd create may run before it is stopped; zero
	// is DefaultCreateBound.
	createBound time.Duration
	mu          sync.RWMutex
	reads       chan struct{}
	// now is the Gateway's clock; nil is time.Now.
	now func() time.Time
	// headDB is the connection the head is read over, kept open for the life of
	// the Gateway; nil reads it by starting a bd (mw-gq6.596).
	headDB *sql.DB
	// headSkipUntil is when a failed headDB is tried again, and headMu guards it.
	headMu        sync.Mutex
	headSkipUntil time.Time
	// keptSaid is where the Gateway says that the kept connection failed and bd
	// read instead; nil says nothing.
	keptSaid io.Writer
	// notes keeps what Note read for a while; nil reads every note from bd.
	notes *noteCache
	// cache keeps what one run of a command that only reads asked of bd
	// (WithRunCache); nil asks bd every time.
	cache *runCache
	// withoutTexts is set by WithoutStoryTexts.
	withoutTexts bool
	// environ is what WithEnviron adds to each bd's environment.
	environ []string
	// repackErr is why the repack the last successful Sync ended with failed,
	// and repackMu guards it (TakeRepackErr).
	repackMu  sync.Mutex
	repackErr error
}

// Gateway satisfies the ports.
var (
	_ application.WorkTracker     = (*Gateway)(nil)
	_ application.ClosedTodoCards = (*Gateway)(nil)
)

// Option is a setting of a Gateway, given to New.
type Option func(*Gateway)

// WithoutStoryTexts makes the live beads the kept connection reads (the ready,
// blocked and running stories) carry no description and no acceptance criteria:
// they are most of a 2.9 MB read that took over a second at load 14, and a
// command that prints neither (mw queue) is better without them (mw-gq6.1340).
// A story read this way must not be shown or written back from what it holds.
func WithoutStoryTexts() Option {
	return func(g *Gateway) { g.withoutTexts = true }
}

// WithProgram names the beads command to run, for a host that keeps it
// somewhere unusual — and for a test that needs a stand-in for bd rather than
// the real thing.
func WithProgram(program string) Option {
	return func(g *Gateway) { g.program = program }
}

// WithEnviron adds NAME=value settings to the environment of every bd this
// Gateway runs, after the ones mw itself was started with (so they win). A
// command that only reads uses it to tell the Builder's bd script (mw bd) not to
// wait for another session's bd (mw-gq6.1979).
func WithEnviron(settings ...string) Option {
	return func(g *Gateway) { g.environ = append(g.environ, settings...) }
}

// WithDoltProgram names the Dolt command line to run, for a host that keeps it
// somewhere unusual — and for a test that needs a stand-in for it. The default
// is dolt, found on PATH.
func WithDoltProgram(program string) Option {
	return func(g *Gateway) { g.dolt = program }
}

// WithActor names who beads records as the actor of everything this Gateway
// does. It is passed to bd on every call, rather than left to $BEADS_ACTOR,
// because mw is run from several environments that carry several names — a
// dispatcher's shell, a timer, a Builder session signed as its own seat — and
// bd lets only the actor that claimed a story close it. A Gateway with no name
// leaves bd to its own default, which is what a person running bd by hand gets.
func WithActor(actor string) Option {
	return func(g *Gateway) { g.actor = strings.TrimSpace(actor) }
}

// WithSleep gives the Gateway the wait it takes between the tries of a bd that
// met a breaker that is open or a commit conflict, in place of a real sleep: for
// a test, whose clock is a fake one.
func WithSleep(sleep func(ctx context.Context, d time.Duration) error) Option {
	return func(g *Gateway) { g.sleep = sleep }
}

// DefaultCreateBound is how long a bd create may run before it is stopped. A
// create is one small write; one that has not finished in this long is waiting
// on the database's single-writer lock or on a Dolt server under load, and the
// caller's own, longer bound would only end it with no word of why (mw-gq6.563).
const DefaultCreateBound = 90 * time.Second

// WithClock gives the Gateway the clock its waits (a head connection that
// failed, a kept note) are told by, in place of time.Now: for a test.
func WithClock(now func() time.Time) Option {
	return func(g *Gateway) { g.now = now }
}

// clock is the time now, by the Gateway's clock.
func (g *Gateway) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// WithCreateBound sets how long a bd create may run before it is stopped, in
// place of DefaultCreateBound: for a test that cannot wait that long.
func WithCreateBound(d time.Duration) Option {
	return func(g *Gateway) { g.createBound = d }
}

// New returns a Gateway onto the beads database in a vault directory.
func New(vault string, opts ...Option) *Gateway {
	g := &Gateway{vault: vault, program: Program, reads: make(chan struct{}, maxSideBySide)}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// FromConfig returns a Gateway onto the vault this host is configured with,
// acting under this host's name for mw — mw@<host>. A host that does not say
// which host it is is a plain refusal here, before any bd is started: mw writes
// under one name or it does not write.
func FromConfig(opts ...Option) (*Gateway, error) {
	vault, err := config.Vault()
	if err != nil {
		return nil, err
	}
	actor, err := ActorFromConfig()
	if err != nil {
		return nil, err
	}
	return New(vault, append([]Option{WithActor(actor)}, opts...)...), nil
}

// ActorFromConfig is the name mw acts under on this host: the mw seat on the
// host the config file names. The error is the one config.Host gives, which
// says how to set it.
func ActorFromConfig() (string, error) {
	host, err := config.Host()
	if err != nil {
		return "", err
	}
	return application.SeatIdentity(application.MwSeat, host), nil
}

// Vault reports the directory this Gateway runs bd in.
func (g *Gateway) Vault() string { return g.vault }

// Actor reports the name beads records for everything this Gateway does, or ""
// when it leaves that to bd.
func (g *Gateway) Actor() string { return g.actor }

// Available reports whether the beads command is on PATH. Tests that need a
// real database skip themselves when it is not.
func Available() bool {
	_, err := exec.LookPath(Program)
	return err == nil
}

// CreateEpic implements application.WorkTracker. An epic's success criteria go
// in a section of its description rather than in the acceptance field: that is
// where `bd lint` looks for them, and where the epics already in the factory's
// tracker carry them.
func (g *Gateway) CreateEpic(ctx context.Context, epic application.NewEpic) (string, error) {
	if strings.TrimSpace(epic.Title) == "" {
		return "", fmt.Errorf("an epic needs a title")
	}
	description := strings.TrimSpace(epic.Description)
	if criteria := strings.TrimSpace(epic.SuccessCriteria); criteria != "" {
		description = strings.TrimSpace(description + "\n\n## Success Criteria\n\n" + criteria)
	}
	title, description := fitTitle(epic.Title, description)
	args := []string{"create", title, "--type", "epic"}
	if description != "" {
		args = append(args, "--description", description)
	}
	if epic.MostUrgent {
		args = append(args, "--priority", "0")
	} else if epic.Priority > 0 {
		args = append(args, "--priority", strconv.Itoa(epic.Priority))
	}
	metadata, err := metadataJSON(epic.Defaults.Metadata())
	if err != nil {
		return "", fmt.Errorf("writing the default path of the epic %q: %w", epic.Title, err)
	}
	if metadata != "" {
		args = append(args, "--metadata", metadata)
	}
	return g.created(ctx, "the epic "+epic.Title, args)
}

// CreateStory implements application.WorkTracker. The story is created
// deferred, which is beads' own way of holding work back: a deferred story is
// in the database, with its path, its acceptance criteria and everything it
// waits on, and `bd ready` will not offer it to anybody until it is released.
func (g *Gateway) CreateStory(ctx context.Context, story application.NewStory) (string, error) {
	switch {
	case strings.TrimSpace(story.Title) == "":
		return "", fmt.Errorf("a story needs a title")
	case strings.TrimSpace(story.EpicID) == "" && !story.Standalone:
		return "", fmt.Errorf("the story %q needs an epic to be filed under", story.Title)
	}
	title, description := fitTitle(story.Title, strings.TrimSpace(story.Description))
	args := []string{"create", title, "--status", StatusDeferred}
	if epic := strings.TrimSpace(story.EpicID); epic != "" {
		// bd copies the parent's labels onto a child unless told not to, which
		// put the Governor's his-priority on stories he never prioritised
		// (mw-gq6.757): a story carries the labels it is given, below.
		args = append(args, "--parent", epic, "--no-inherit-labels")
	}

	if description != "" {
		args = append(args, "--description", description)
	}
	if acceptance := strings.TrimSpace(story.Acceptance); acceptance != "" {
		args = append(args, "--acceptance", acceptance)
	}
	if story.MostUrgent {
		args = append(args, "--priority", "0")
	} else if story.Priority > 0 {
		args = append(args, "--priority", strconv.Itoa(story.Priority))
	}
	if story.EstimateMinutes > 0 {
		args = append(args, "--estimate", strconv.Itoa(story.EstimateMinutes))
	}
	metadata, err := metadataJSON(story.Overrides.Metadata())
	if err != nil {
		return "", fmt.Errorf("writing the path of the story %q: %w", story.Title, err)
	}
	if metadata != "" {
		args = append(args, "--metadata", metadata)
	}
	for _, need := range story.Needs {
		args = append(args, "--deps", "blocked-by:"+need)
	}
	if len(story.Labels) > 0 {
		args = append(args, "--labels", strings.Join(story.Labels, ","))
	}
	return g.created(ctx, "the story "+story.Title, args)
}

// fitTitle is title as bd takes it, cut short with an ellipsis when it is over
// domain.MaxTitleLength, and description with the whole title at its head when
// it was cut. bd refuses a longer title outright, and the bug that carried
// lampas main's red was lost for one (mw-gq6.1521): every create goes through
// here, so no title a use case builds loses its write this way.
func fitTitle(title, description string) (string, string) {
	fit := domain.FitTitle(title)
	if fit == title {
		return title, description
	}
	return fit, strings.TrimSpace("Title in full: " + strings.TrimSpace(title) + "\n\n" + description)
}

// ReleaseStory implements application.WorkTracker: a held story becomes an open
// one, and beads offers it as soon as nothing blocks it.
func (g *Gateway) ReleaseStory(ctx context.Context, id string) error {
	_, err := g.call(ctx, "update", id, "--status", StatusOpen)
	return err
}

// created runs one `bd create` and reads back the id it gave what it created.
func (g *Gateway) created(ctx context.Context, what string, args []string) (string, error) {
	bound := g.createBound
	if bound <= 0 {
		bound = DefaultCreateBound
	}
	bounded, stop := context.WithTimeout(ctx, bound)
	defer stop()
	out, err := g.call(bounded, append(args, "--silent")...)
	if err != nil {
		if ctx.Err() == nil && errors.Is(bounded.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%s create for %s did not finish in %s and was stopped; no bead was made (check bd list before filing it again): "+
				"bd is waiting on the database's single-writer lock (another bd or mw running) or on a Dolt server under load", g.program, what, bound)
		}
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("%s created %s without saying what id it gave it", g.program, what)
	}
	return id, nil
}

// metadataJSON is the metadata as bd's --metadata flag takes it, or "" when
// there is none to write.
func metadataJSON(fields map[string]string) (string, error) {
	if len(fields) == 0 {
		return "", nil
	}
	written, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	return string(written), nil
}

// ShowStory implements application.WorkTracker. It reads the story, and the
// defaults it inherits from its parent bead — from the copy of the parent that
// bd embeds in the story, or from a second look if that copy is not there.
func (g *Gateway) ShowStory(ctx context.Context, id string) (application.StoryDetail, error) {
	story, err := g.showOne(ctx, id)
	if err != nil {
		return application.StoryDetail{}, err
	}

	var defaults domain.Path
	if story.Parent != "" {
		var found bool
		if defaults, found = story.parentPath(); !found {
			epic, err := g.showOne(ctx, story.Parent)
			if err != nil {
				return application.StoryDetail{}, fmt.Errorf("reading the epic %s of story %s: %w", story.Parent, id, err)
			}
			defaults = domain.PathFromMetadata(epic.pathMetadata())
		}
	}
	return story.detail(defaults), nil
}

// ShowEpic implements application.WorkTracker: an epic as it stands, with the
// default Path its stories inherit and every story filed under it — closed and
// claimed ones included, which is why the listing asks bd for everything rather
// than take its default of the unfinished. It only reads; releasing is a
// separate call per story, so that a failure half way through has released
// exactly the stories it says it did.
func (g *Gateway) ShowEpic(ctx context.Context, id string) (application.EpicDetail, error) {
	if strings.TrimSpace(id) == "" {
		return application.EpicDetail{}, fmt.Errorf("reading an epic: which epic?")
	}
	epic, err := g.epicOwn(ctx, id)
	if err != nil {
		return application.EpicDetail{}, err
	}
	if epic.Type != "" && epic.Type != TypeEpic {
		return application.EpicDetail{}, fmt.Errorf("%s is a %s, %w", id, epic.Type, application.ErrNotAnEpic)
	}
	defaults := domain.PathFromMetadata(epic.pathMetadata())

	stories, err := g.childrenOf(ctx, id, defaults)
	if err != nil {
		return application.EpicDetail{}, err
	}
	if stories, err = g.countingChildren(ctx, stories); err != nil {
		return application.EpicDetail{}, err
	}
	return application.EpicDetail{
		ID: epic.ID, Title: epic.Title, Status: epic.Status, Priority: epic.priority(), Defaults: defaults,
		Bead: epic.ownBead(), Stories: stories,
	}, nil
}

// ShowEpicUnfinished implements application.WorkTracker: ShowEpic with only the
// stories that are not closed, never read by a list of its closed ones
// (mw-gq6.1934). A Gateway with a kept connection reads them from the live beads
// (mw-gq6.2356); otherwise it is one bd list of the epic's unfinished children,
// bounded to one more than application.BdBigParentChildren.
func (g *Gateway) ShowEpicUnfinished(ctx context.Context, id string) (application.EpicDetail, error) {
	if strings.TrimSpace(id) == "" {
		return application.EpicDetail{}, fmt.Errorf("reading an epic: which epic?")
	}
	epic, err := g.epicOwn(ctx, id)
	if err != nil {
		return application.EpicDetail{}, err
	}
	if epic.Type != "" && epic.Type != TypeEpic {
		return application.EpicDetail{}, fmt.Errorf("%s is a %s, %w", id, epic.Type, application.ErrNotAnEpic)
	}
	defaults := domain.PathFromMetadata(epic.pathMetadata())

	live, overConnection := g.liveOverConnection(ctx)
	var children []bead
	var kept bool
	if overConnection {
		children, kept = live.unfinishedChildren(id), true
	} else {
		children, kept = g.childrenInRun(ctx, id, false)
	}
	if !kept {
		out, err := g.call(ctx, "list", "--parent", id, "--status", strings.Join(unfinishedStatuses, ","),
			"--limit", strconv.Itoa(application.BdBigParentChildren+1), "--json")
		if err != nil {
			return application.EpicDetail{}, err
		}
		if children, err = decodeBeads(out); err != nil {
			return application.EpicDetail{}, fmt.Errorf("reading the unfinished stories of %s: %w", id, err)
		}
	}
	if len(children) > application.BdBigParentChildren {
		return application.EpicDetail{}, fmt.Errorf("%s has more than %d children that are not closed, and listing them all stalls bd for every seat on the host, so they were not read: "+
			"read it with mw brief %s", id, application.BdBigParentChildren, id)
	}
	var stories []application.StoryDetail
	for _, story := range inSiblingOrder(children) {
		stories = append(stories, story.detail(defaults))
	}
	if overConnection {
		counts := live.unfinishedChildCounts()
		for i := range stories {
			stories[i].Children = counts[stories[i].Story.ID]
		}
	} else if stories, err = g.countingChildren(ctx, stories); err != nil {
		return application.EpicDetail{}, err
	}
	return application.EpicDetail{
		ID: epic.ID, Title: epic.Title, Status: epic.Status, Priority: epic.priority(), Defaults: defaults,
		Bead: epic.ownBead(), Stories: stories,
	}, nil
}

// childrenOf lists every story filed under an epic, in the order they were
// filed, each with the epic's defaults overlaid: one bd list, closed and
// claimed stories included, up to application.BdBigParentChildren of them.
func (g *Gateway) childrenOf(ctx context.Context, id string, defaults domain.Path) ([]application.StoryDetail, error) {
	stories, kept := g.childrenInRun(ctx, id, true)
	if !kept {
		// Never --limit 0: a list of every child of a big epic stalled bd for
		// every seat on the host (mw-gq6.1504). One more than the limit is asked
		// for, so that an epic over it is told from one at it.
		out, err := g.call(ctx, "list", "--parent", id, "--limit", strconv.Itoa(application.BdBigParentChildren+1), "--all", "--json")
		if err != nil {
			return nil, err
		}
		if stories, err = decodeBeads(out); err != nil {
			return nil, fmt.Errorf("reading the stories of %s: %w", id, err)
		}
		if len(stories) > application.BdBigParentChildren {
			return nil, fmt.Errorf("%s has more than %d children, and listing them all stalls bd for every seat on the host, so they were not read: "+
				"read it with mw brief %s", id, application.BdBigParentChildren, id)
		}
	}
	var filed []application.StoryDetail
	for _, story := range inSiblingOrder(stories) {
		filed = append(filed, story.detail(defaults))
	}
	return filed, nil
}

// countingChildren sets on each story of a listing of an epic's children how
// many beads that are not closed hang from it, so a task-typed bead with
// children of its own reads as a parent (StoryDetail.IsParent, mw-gq6.1095).
// The Gateway's cache counts them from its one list of every bead; without
// one, a single bd list of the live beads does (withChildren). Nothing is read
// when every child is closed. ShowEpic and ShowEpics count them; a bead page
// (ShowBeadPage) is held to three bd calls and counts them as far as that allows.
func (g *Gateway) countingChildren(ctx context.Context, filed []application.StoryDetail) ([]application.StoryDetail, error) {
	open := false
	for _, d := range filed {
		open = open || !d.Closed()
	}
	if !open {
		return filed, nil
	}
	if g.cache != nil {
		if all, err := g.listing(ctx); err == nil {
			counts := map[string]int{}
			for _, b := range all {
				if b.Parent != "" && b.Status != StatusClosed {
					counts[b.Parent]++
				}
			}
			for i := range filed {
				filed[i].Children = counts[filed[i].Story.ID]
			}
			return filed, nil
		}
	}
	return g.withChildren(ctx, filed)
}

// ShowBeadPage implements application.WorkTracker: one bd show
// --include-comments reads the bead, its comments, and the copy of its parent
// bd embeds (the parent's type and default Path), and one bd list --parent
// reads the children of the bead, whatever its type, and of its parent. A parent
// bd did not embed is read the way ShowEpic reads it. A parent that cannot be
// read as an epic is left out of the page rather than failing it.
func (g *Gateway) ShowBeadPage(ctx context.Context, id string) (application.BeadPage, bool, error) {
	out, err := g.call(ctx, "show", id, "--include-comments", "--json")
	if err != nil {
		if beadMissing(err) {
			return application.BeadPage{}, false, nil
		}
		return application.BeadPage{}, false, err
	}
	found, err := decodeBeads(out)
	if err != nil {
		return application.BeadPage{}, false, fmt.Errorf("reading %s: %w", id, err)
	}
	said, err := decodeCommentsByID(out)
	if err != nil {
		return application.BeadPage{}, false, fmt.Errorf("reading the comments of %s: %w", id, err)
	}
	var b bead
	var shown bool
	for _, one := range found {
		if one.ID == id {
			b, shown = one, true
			break
		}
	}
	if !shown {
		return application.BeadPage{}, false, nil
	}

	parentKind, parentDefaults, embedded := b.parentLink()
	page := application.BeadPage{Bead: b.detail(parentDefaults), Comments: said[id]}
	page.Children, err = g.childrenOf(ctx, id, domain.PathFromMetadata(b.pathMetadata()))
	if err != nil {
		return application.BeadPage{}, false, fmt.Errorf("reading the children of %s: %w", id, err)
	}
	// A child of the page that has children of its own is a parent
	// (mw-gq6.1097). The count is one more bd list, which the page can afford
	// only when it reads no embedded epic's children: show, the bead's children
	// and the epic's children are its three bd calls. A Gateway with a run cache
	// counts from its list at no bd call, so it counts them all.
	readsSiblings := b.Parent != "" && embedded && (parentKind == "" || parentKind == TypeEpic)
	if !readsSiblings || g.cache != nil {
		if page.Children, err = g.countingChildren(ctx, page.Children); err != nil {
			return application.BeadPage{}, false, fmt.Errorf("counting the children of the children of %s: %w", id, err)
		}
	}
	if b.Parent == "" {
		return page, true, nil
	}
	if !embedded {
		if parent, err := g.ShowEpic(ctx, b.Parent); err == nil {
			page.Parent = &parent
		}
		return page, true, nil
	}
	if parentKind != "" && parentKind != TypeEpic {
		return page, true, nil
	}
	if stories, err := g.childrenOf(ctx, b.Parent, parentDefaults); err == nil {
		if g.cache != nil {
			if counted, err := g.countingChildren(ctx, stories); err == nil {
				stories = counted
			}
		}
		page.Parent = &application.EpicDetail{ID: b.Parent, Defaults: parentDefaults, Stories: stories}
	}
	return page, true, nil
}

// ShowEpics implements application.WorkTracker: ShowEpic for several epics at
// once. Their own fields — title, status, priority — are read in a single bd
// call (readOwn) rather than one per epic; each epic's children still cost their
// own bd list --parent call underneath, since bd's --parent flag takes only
// one parent at a time and there is no way found to ask for several epics'
// children in one call without losing what a story waits on (mw-tfne4.17).
// Those calls are made together, which a beads server lets run side by side.
func (g *Gateway) ShowEpics(ctx context.Context, ids []string) ([]application.EpicDetail, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	byID, err := g.readOwn(ctx, ids)
	if err != nil {
		return nil, err
	}

	epics := make([]bead, 0, len(ids))
	for _, id := range ids {
		epic, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("no bead %s in %s", id, g.vault)
		}
		if epic.Type != "" && epic.Type != TypeEpic {
			return nil, fmt.Errorf("%s is a %s, %w", id, epic.Type, application.ErrNotAnEpic)
		}
		epics = append(epics, epic)
	}

	// Each epic's children are a bd of their own; against a beads server those
	// run side by side, so over a slow link the epics cost one round of waiting
	// and not one apiece.
	out := make([]application.EpicDetail, len(epics))
	failed := make([]error, len(epics))
	var wg sync.WaitGroup
	for i, epic := range epics {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defaults := domain.PathFromMetadata(epic.pathMetadata())
			stories, err := g.childrenOf(ctx, epic.ID, defaults)
			failed[i] = err
			out[i] = application.EpicDetail{
				ID: epic.ID, Title: epic.Title, Status: epic.Status, Priority: epic.priority(), Defaults: defaults,
				Bead: epic.ownBead(), Stories: stories,
			}
		}()
	}
	wg.Wait()
	for _, err := range failed {
		if err != nil {
			return nil, err
		}
	}
	// Each child carries how many beads that are not closed hang from it
	// (mw-gq6.1097), counted once for all the epics: one bd list, not one apiece.
	var every []application.StoryDetail
	for _, epic := range out {
		every = append(every, epic.Stories...)
	}
	every, err = g.countingChildren(ctx, every)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if n := len(out[i].Stories); n > 0 {
			out[i].Stories, every = every[:n:n], every[n:]
		}
	}
	return out, nil
}

// ShowBeads implements application.WorkTracker: bd show takes any number of
// ids and prints each as a whole bead, its blockers as whole linked beads
// (so its Needs narrow to the unfinished) and its parent embedded (so a
// story's Defaults are its parent's, with no second look). A bead bd says it
// has no record of is left out: asked about alone, bd refuses it; asked
// about among others, the rest are read one at a time so that one unknown id
// does not hide the beads that are there. A Gateway with a kept connection reads
// them by id over it (keptshow.go) and asks bd only for what it did not find.
func (g *Gateway) ShowBeads(ctx context.Context, ids []string) ([]application.StoryDetail, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if details, ok := g.showBeadsInRun(ctx, ids); ok {
		return details, nil
	}
	return g.showWithoutList(ctx, ids)
}

// showWithoutList is ShowBeads read by id, over the kept connection when there
// is one and by bd otherwise, and never from the list of every bead.
func (g *Gateway) showWithoutList(ctx context.Context, ids []string) ([]application.StoryDetail, error) {
	details, ok := g.showOverConnection(ctx, ids)
	if !ok {
		return g.showByBd(ctx, ids)
	}
	// A bead the vault's issues do not hold may be one bd shows from elsewhere (a
	// wisp), so what the connection did not find is asked of bd, and only that.
	read := make(map[string]application.StoryDetail, len(details))
	for _, detail := range details {
		read[detail.Story.ID] = detail
	}
	var missing []string
	for _, id := range ids {
		if _, there := read[id]; !there && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return details, nil
	}
	elsewhere, err := g.showByBd(ctx, missing)
	if err != nil {
		return nil, err
	}
	for _, detail := range elsewhere {
		read[detail.Story.ID] = detail
	}
	out := make([]application.StoryDetail, 0, len(ids))
	for _, id := range ids {
		if detail, there := read[id]; there {
			out = append(out, detail)
		}
	}
	return out, nil
}

// showByBd is ShowBeads asked of bd show.
func (g *Gateway) showByBd(ctx context.Context, ids []string) ([]application.StoryDetail, error) {
	found, err := g.showMany(ctx, ids)
	if err != nil {
		if !beadMissing(err) {
			return nil, err
		}
		if len(ids) == 1 {
			return nil, nil
		}
		var each []application.StoryDetail
		for _, id := range ids {
			one, err := g.showByBd(ctx, []string{id})
			if err != nil {
				return nil, err
			}
			each = append(each, one...)
		}
		return each, nil
	}
	byID := make(map[string]bead, len(found))
	for _, b := range found {
		byID[b.ID] = b
	}
	out := make([]application.StoryDetail, 0, len(ids))
	for _, id := range ids {
		b, ok := byID[id]
		if !ok {
			continue
		}
		defaults, _ := b.parentPath()
		out = append(out, b.detail(defaults))
	}
	return out, nil
}

// beadMissing reports whether err is bd saying it has no record of a bead,
// in any of the ways it has been seen to say so.
func beadMissing(err error) bool {
	said := strings.ToLower(err.Error())
	for _, missing := range []string{"no issue found", "no issues found", "not found"} {
		if strings.Contains(said, missing) {
			return true
		}
	}
	return false
}

// SetStoryPriority implements application.WorkTracker: one bd update, refused
// before bd is asked when the priority is not one beads holds.
func (g *Gateway) SetStoryPriority(ctx context.Context, id string, priority int) error {
	if err := application.ValidPriority(priority); err != nil {
		return err
	}
	_, err := g.call(ctx, "update", id, "--priority", strconv.Itoa(priority))
	return err
}

// EditStory implements application.WorkTracker: one bd update --title, --description
// and/or --acceptance, for whichever the edit names.
func (g *Gateway) EditStory(ctx context.Context, id string, edit application.StoryEdit) error {
	args := []string{"update", id}
	if edit.Title != nil {
		if strings.TrimSpace(*edit.Title) == "" {
			return fmt.Errorf("a story needs a title")
		}
		title := strings.TrimSpace(*edit.Title)
		if domain.FitTitle(title) != title {
			// bd refuses a longer title outright (mw-gq6.1538): cut it as a create
			// does, and keep the whole at the head of the description, the edit's
			// own or else the one the story holds.
			notes, err := g.notesFor(ctx, id, edit)
			if err != nil {
				return err
			}
			var fit string
			fit, notes = fitTitle(title, notes)
			edit.Description = &notes
			title = fit
		}
		args = append(args, "--title", title)
	}
	if edit.Description != nil {
		args = append(args, "--description", *edit.Description, "--allow-empty-description")
	}
	if edit.Acceptance != nil {
		args = append(args, "--acceptance", *edit.Acceptance)
	}
	if len(args) == 2 {
		return nil
	}
	_, err := g.call(ctx, args...)
	return err
}

// notesFor is the description an edit's cut title is kept in: the edit's own,
// or the story's as it stands when the edit names none.
func (g *Gateway) notesFor(ctx context.Context, id string, edit application.StoryEdit) (string, error) {
	if edit.Description != nil {
		return strings.TrimSpace(*edit.Description), nil
	}
	story, err := g.showOne(ctx, id)
	if err != nil {
		return "", fmt.Errorf("reading story %s to keep the whole of its title: %w", id, err)
	}
	return strings.TrimSpace(story.Description), nil
}

// MoveStory implements application.WorkTracker: one bd update --parent.
func (g *Gateway) MoveStory(ctx context.Context, id, parent string) error {
	_, err := g.call(ctx, "update", id, "--parent", parent)
	return err
}

// AddLabel implements application.WorkTracker: one bd update --add-label,
// which leaves the bead's other labels alone and one it already carries as
// it is.
func (g *Gateway) AddLabel(ctx context.Context, id, label string) error {
	_, err := g.call(ctx, "update", id, "--add-label", label)
	return err
}

// RemoveLabel implements application.WorkTracker: one bd update
// --remove-label, which leaves the bead's other labels alone and a bead
// without the label as it is.
func (g *Gateway) RemoveLabel(ctx context.Context, id, label string) error {
	_, err := g.call(ctx, "update", id, "--remove-label", label)
	return err
}

// AddBlocker implements application.WorkTracker: one bd dep add, which leaves a
// dependency already there as it is. The link goes in a file of one line of
// JSON, with --no-cycle-check: the two-id form reads every link of the database
// once for each step of the blocker's chain, past bd's fixed 10 s read deadline
// on a grown home (mw-gq6.1964, docs/bd-timeouts.md). bd's check before its
// commit still refuses a cycle and names the chain; the flag leaves out only the
// slow read. The error names both beads, since the command no longer does, and
// is one line, since mw's notes keep only the first and bd gives its reason for
// refusing a file on the second.
func (g *Gateway) AddBlocker(ctx context.Context, blocked, blocker string) error {
	file, err := writeLinkFile(blocked, blocker)
	if err == nil {
		defer os.Remove(file)
		_, err = g.call(ctx, "dep", "add", "--file", file, "--no-cycle-check")
	}
	if err != nil {
		return oneLine{fmt.Errorf("adding %s as a blocker of %s: %w", blocker, blocked, err)}
	}
	return nil
}

// oneLine is err with its words on one line; errors.Is and errors.As still see
// all that it wraps.
type oneLine struct{ err error }

func (e oneLine) Error() string {
	lines := strings.Split(e.err.Error(), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, " ")
}

func (e oneLine) Unwrap() error { return e.err }

// writeLinkFile writes the wait of blocked on blocker to a temp file of its own,
// as the line bd dep add --file reads, and returns the file's name.
func writeLinkFile(blocked, blocker string) (string, error) {
	file, err := os.CreateTemp("", "mw-dep-*.jsonl")
	if err != nil {
		return "", fmt.Errorf("making the file for bd dep add: %w", err)
	}
	link := struct {
		From string `json:"from"`
		To   string `json:"to"`
	}{blocked, blocker}
	err = errors.Join(json.NewEncoder(file).Encode(link), file.Close())
	if err != nil {
		os.Remove(file.Name())
		return "", fmt.Errorf("writing the file for bd dep add: %w", err)
	}
	return file.Name(), nil
}

// Gateway satisfies the narrowed port mw fold supersede writes through.
var _ application.FoldWriter = (*Gateway)(nil)

// RemoveBlocker implements application.FoldWriter: one bd dep remove, which
// takes the blocked bead first.
func (g *Gateway) RemoveBlocker(ctx context.Context, blocked, blocker string) error {
	_, err := g.call(ctx, "dep", "remove", blocked, blocker)
	return err
}

// SupersedeStory implements application.FoldWriter: one bd supersede, which
// closes the bead with a reference to its replacement.
func (g *Gateway) SupersedeStory(ctx context.Context, id, with string) error {
	_, err := g.call(ctx, "supersede", id, "--with", with)
	return err
}

// HoldStory implements application.WorkTracker: the story goes back to
// deferred, beads' own way of holding work, the status CreateStory files it
// in. The hold is guarded on nobody holding the story (--if-assignee with an empty value), so a
// claim that lands between the caller's read of the story and this write is
// not held over: bd writes nothing and exits 13, and the Builder's run stays in
// progress (mw-gq6.1150). The refusal is told apart from any other failure by
// reading the story back, as ClaimStory does, rather than by bd's wording. A
// story already held or open and unassigned is held as before.
func (g *Gateway) HoldStory(ctx context.Context, id string) error {
	_, err := g.call(ctx, "update", id, "--status", StatusDeferred, "--if-assignee", "")
	if err == nil {
		return nil
	}
	story, readErr := g.showOne(ctx, id)
	if readErr == nil && story.Assignee != "" {
		return fmt.Errorf("%s is claimed by %s, so it was not held and nothing was written: %w", id, story.Assignee, err)
	}
	return err
}

// showMany reads several beads: bd show takes any number of ids and prints
// them in the same JSON array shape showOne reads one bead from.
func (g *Gateway) showMany(ctx context.Context, ids []string) ([]bead, error) {
	printed, err := g.showEach(ctx, ids)
	if err != nil {
		return nil, err
	}
	var found []bead
	for _, out := range printed {
		some, err := decodeBeads(out)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", strings.Join(ids, ", "), err)
		}
		found = append(found, some...)
	}
	return found, nil
}

// showEach runs bd show for the ids, with extra flags after them, and returns
// what it printed, in the order of the ids. bd show does its reads of the
// beads one after another inside its one process, so against a beads server a
// batch costs a round trip per id, 2 to 2.5 s each over wg0 (measured on the
// desktop, mw-gq6.358): 46 beads were 98 s. A bd apiece, side by side, cost one
// wait for as many as the Gateway has reads under way (maxSideBySide). Against
// a database in the vault, which takes one bd at a time and has no round trips
// to hide, the ids go in one bd.
func (g *Gateway) showEach(ctx context.Context, ids []string, extra ...string) ([][]byte, error) {
	if len(ids) < 2 || !g.sideBySide([]string{"show"}) {
		args := append(append([]string{"show"}, ids...), extra...)
		out, err := g.call(ctx, append(args, "--json")...)
		if err != nil {
			return nil, err
		}
		return [][]byte{out}, nil
	}

	printed := make([][]byte, len(ids))
	failed := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := append(append([]string{"show", id}, extra...), "--json")
			printed[i], failed[i] = g.call(ctx, args...)
		}()
	}
	wg.Wait()
	for _, err := range failed {
		if err != nil {
			return nil, err
		}
	}
	return printed, nil
}

// readOwn reads beads by id for their own fields only — an epic's title, status
// and the metadata its stories' Paths default from — and returns them by id.
// Against a server that is one bd list --id, a single query for any number of
// ids, where bd show makes a round trip an id; what it prints of a bead is what
// a listing of its parent's children prints. An id it does not print (a type bd
// list hides, or a bead bd has no record of) is read as readBeads reads it, so
// a bead is lost only when bd show says it is not there. Against a database in
// the vault there is no round trip to save, and readBeads reads them whole.
func (g *Gateway) readOwn(ctx context.Context, ids []string) (map[string]bead, error) {
	// Before the run cache is asked, which would index every bead to answer
	// nothing (mw-gq6.2356).
	if len(ids) == 0 {
		return map[string]bead{}, nil
	}
	if held, ok := g.beadsInRun(ctx, ids); ok {
		return held, nil
	}
	if !g.sideBySide([]string{"list"}) {
		return g.readBeads(ctx, ids)
	}
	out, err := g.call(ctx, "list", "--id", strings.Join(ids, ","), "--all", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	listed, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", strings.Join(ids, ", "), err)
	}
	byID := make(map[string]bead, len(ids))
	for _, b := range listed {
		byID[b.ID] = b
	}
	var unlisted []string
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			unlisted = append(unlisted, id)
		}
	}
	more, err := g.readBeads(ctx, unlisted)
	if err != nil {
		return nil, err
	}
	for id, b := range more {
		byID[id] = b
	}
	return byID, nil
}

// readBeads reads beads by id in one bd call and returns them by id. An id bd
// has no record of is left out. When bd refuses a batch for naming one, each is
// read on its own so that the rest still come back.
func (g *Gateway) readBeads(ctx context.Context, ids []string) (map[string]bead, error) {
	byID := make(map[string]bead, len(ids))
	if len(ids) == 0 {
		return byID, nil
	}
	found, err := g.showMany(ctx, ids)
	if err != nil {
		if len(ids) == 1 || !beadMissing(err) {
			return nil, err
		}
		for _, id := range ids {
			one, err := g.showMany(ctx, []string{id})
			if err != nil {
				if beadMissing(err) {
					continue
				}
				return nil, err
			}
			found = append(found, one...)
		}
	}
	for _, b := range found {
		byID[b.ID] = b
	}
	return byID, nil
}

// LiveEpics implements application.WorkTracker: every epic bd has open or in
// progress, oldest filed first, whatever it is nested under. A Gateway with a
// kept connection reads them from the live beads (mw-gq6.2356).
func (g *Gateway) LiveEpics(ctx context.Context) ([]string, error) {
	var beads []bead
	if live, ok := g.liveOverConnection(ctx); ok {
		beads = live.liveEpics()
	} else {
		out, err := g.call(ctx, "list", "--type", TypeEpic, "--status", StatusOpen+","+StatusInProgress, "--limit", "0", "--json")
		if err != nil {
			return nil, err
		}
		if beads, err = decodeBeads(out); err != nil {
			return nil, fmt.Errorf("reading the live epics: %w", err)
		}
	}
	beads = inFiledOrder(beads)
	ids := make([]string, 0, len(beads))
	for _, b := range beads {
		ids = append(ids, b.ID)
	}
	return ids, nil
}

// ClaimStory implements application.WorkTracker. `bd update --claim` is
// already the conditional claim: it takes a story nobody holds, is harmless on
// one this actor holds, and refuses one another actor holds, writing nothing —
// and it is the only update that grants a lease, which is why it is not
// `--if-assignee` (bd will not combine the two). A refusal is told apart from
// any other failure by reading the story back rather than by bd's wording: a
// story found in progress under an assignee is held by someone else, since
// bd would have let this actor's own claim stand.
//
// The same update removes every run:* label: a story given back by a failed
// dispatch, or by a host that refused it, keeps the label it carried, and the
// event follower reads an in-progress story carrying run:blocked, run:stopped
// or run:stuck as refused, so a fresh claim would show as refused until start
// wrote its own (mw-gq6.258). bd takes a label the story does not carry as
// nothing to do, so the same call serves a story that has none.
func (g *Gateway) ClaimStory(ctx context.Context, id string) error {
	args := []string{"update", id, "--claim"}
	for _, run := range application.RunStates {
		args = append(args, "--remove-label", application.RunState+":"+run)
	}
	_, err := g.call(ctx, args...)
	if err == nil {
		return nil
	}
	story, readErr := g.showOne(ctx, id)
	if readErr == nil && story.Status == StatusInProgress && story.Assignee != "" && story.Assignee != g.actor {
		return &application.ClaimHeldError{ID: id, Holder: story.Assignee}
	}
	return err
}

// SetStoryMetadata implements application.WorkTracker. The fields are written
// in a stable order, so that what ran can be read off a failure.
func (g *Gateway) SetStoryMetadata(ctx context.Context, id string, fields map[string]string) error {
	if len(fields) == 0 {
		return nil
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	args := []string{"update", id}
	for _, key := range keys {
		args = append(args, "--set-metadata", key+"="+fields[key])
	}
	_, err := g.call(ctx, args...)
	return err
}

// CommentOnStory implements application.WorkTracker.
func (g *Gateway) CommentOnStory(ctx context.Context, id, text string) error {
	_, err := g.call(ctx, "comment", id, text)
	return err
}

// CommentOnStoryIfQueued implements application.WorkTracker: the story is read
// back just before the comment, and one no longer queued for batch landing is
// left without it, the error wrapping application.ErrStoryMovedOn (mw-gq6.1744).
// A story that cannot be read is taken to be queued still, as the batch's own
// re-read takes it.
func (g *Gateway) CommentOnStoryIfQueued(ctx context.Context, id, text string) error {
	if detail, err := g.ShowStory(ctx, id); err == nil && !application.QueuedForBatch(detail) {
		return fmt.Errorf("%s is no longer queued for batch landing, so nothing was written: %w", id, application.ErrStoryMovedOn)
	}
	return g.CommentOnStory(ctx, id, text)
}

// StoryComments implements application.WorkTracker. bd lists them oldest first;
// they are put in that order here too, by the time each says it was left, so
// that a caller taking the newest never depends on it.
func (g *Gateway) StoryComments(ctx context.Context, id string) ([]application.Comment, error) {
	out, err := g.call(ctx, "comments", id, "--json")
	if err != nil {
		return nil, err
	}
	comments, err := decodeComments(out)
	if err != nil {
		return nil, fmt.Errorf("reading the comments of %s: %w", id, err)
	}
	return comments, nil
}

// StoriesComments implements application.WorkTracker: StoryComments for
// several stories at once, keyed by id. bd show --include-comments streams
// every comment inline for as many ids as it is given in one process, rather
// than one bd comments process per story (mw-tfne4.17). Against a server that
// bd show reads its ids one round trip after another, so the comments are one
// bd sql instead (commentsOf), and a bd show apiece, together (see showEach),
// only if that fails. Either way an id bd does not recognise is left out of the
// result rather than failing the whole call, the way bd show itself skips it.
func (g *Gateway) StoriesComments(ctx context.Context, ids []string) (map[string][]application.Comment, error) {
	if len(ids) == 0 {
		return map[string][]application.Comment{}, nil
	}
	// Over a kept connection the one query costs no bd, however few the ids
	// (mw-gq6.612).
	if (len(ids) > 1 && g.sideBySide([]string{"show"})) || g.keptDB() != nil {
		if said, err := g.commentsOf(ctx, ids); err == nil {
			return said, nil
		}
	}
	printed, err := g.showEach(ctx, ids, "--include-comments")
	if err != nil {
		return nil, err
	}
	said := map[string][]application.Comment{}
	for _, out := range printed {
		some, err := decodeCommentsByID(out)
		if err != nil {
			return nil, fmt.Errorf("reading the comments of %s: %w", strings.Join(ids, ", "), err)
		}
		for id, comments := range some {
			said[id] = comments
		}
	}
	return said, nil
}

// CloseStory implements application.WorkTracker. bd closes a story in
// progress only for the actor holding its claim; a refusal is told apart from
// any other failure as ClaimStory tells one, by reading the story back rather
// than by bd's wording: one found in progress under another assignee is held.
//
// A story another host of the factory holds (assignee mw@<host>) is the
// factory's own claim, as a story queued on one host and landed by a batch on
// another is (mw-gq6.1954): it is closed in the one write, `bd close --force`,
// whatever status the queue left it in, since a take-over first would be a
// second write that can itself be lost. A claim held by any other name, a
// person or a Builder seat, is not: that close is refused, as before.
func (g *Gateway) CloseStory(ctx context.Context, id, reason string) error {
	_, err := g.call(ctx, "close", id, "--reason", reason)
	if err == nil || g.actor == "" {
		return err
	}
	story, readErr := g.showOne(ctx, id)
	if readErr != nil || story.Assignee == "" || story.Assignee == g.actor || story.Status == StatusClosed {
		return err
	}
	if application.ClaimHost(story.Assignee) != "" {
		_, forced := g.call(ctx, "close", id, "--reason", reason, "--force")
		return forced
	}
	if story.Status == StatusInProgress {
		return &application.CloseHeldError{ID: id, Holder: story.Assignee, Actor: g.actor, Said: err.Error()}
	}
	return err
}

// TakeOverClaim implements application.WorkTracker. `bd update --assignee`
// takes a live claim from another actor only with --force, and bd will not
// combine --force with --if-assignee, so the guard is a read just before: a
// story holder no longer holds is left alone.
func (g *Gateway) TakeOverClaim(ctx context.Context, id, holder string) error {
	if g.actor == "" {
		return fmt.Errorf("taking over the claim on %s: mw acts under no name of its own here", id)
	}
	story, err := g.showOne(ctx, id)
	if err != nil {
		return err
	}
	if story.Assignee != holder {
		return fmt.Errorf("taking over the claim on %s: it is held by %q, not %q", id, story.Assignee, holder)
	}
	_, err = g.call(ctx, "update", id, "--assignee", g.actor, "--force")
	return err
}

// ResumeClaim implements application.WorkTracker. `bd update --claim` refuses
// a held story ("issue not claimable: status deferred"), so the status and the
// assignee are written together, which leaves it in no state between held and
// claimed for a dispatcher to take it in.
func (g *Gateway) ResumeClaim(ctx context.Context, id string) error {
	if g.actor == "" {
		return fmt.Errorf("claiming %s: mw acts under no name of its own here", id)
	}
	_, err := g.call(ctx, "update", id, "--status", StatusInProgress, "--assignee", g.actor)
	return err
}

// StaleClaims implements application.WorkTracker. It reads what is claimed,
// as RunningStories does, and keeps the claims whose lease bd says had run out
// by now. A claim bd shows no lease for is never listed: one made before bd
// kept leases, or — bd's heartbeat help calls leases node-local — one made on
// the other host. This host cannot say when that one was last heard from.
func (g *Gateway) StaleClaims(ctx context.Context, now time.Time) ([]application.StoryDetail, error) {
	// Read over the kept connection when there is one, so that the pass of a
	// dispatch that looks for the claims no host names (mw-gq6.877) starts no bd.
	if live, ok := g.liveOverConnection(ctx); ok {
		var lapsed []application.StoryDetail
		for _, detail := range live.details(live.withStatus(StatusInProgress)) {
			if !detail.LeaseExpires.IsZero() && now.After(detail.LeaseExpires) {
				lapsed = append(lapsed, detail)
			}
		}
		return lapsed, nil
	}
	out, err := g.call(ctx, "list", "--status", StatusInProgress, "--exclude-type", "epic", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	claimed, err := decodeBeads(out)
	if err != nil {
		return nil, fmt.Errorf("reading the stale claims: %w", err)
	}
	var lapsed []bead
	for _, story := range claimed {
		if expires := story.leaseExpires(); !expires.IsZero() && now.After(expires) {
			lapsed = append(lapsed, story)
		}
	}
	return g.overlaid(ctx, lapsed)
}

// HeartbeatClaim implements application.WorkTracker. bd refuses a heartbeat
// from anyone but the claim's holder, and on a story no longer in progress.
func (g *Gateway) HeartbeatClaim(ctx context.Context, id string) error {
	_, err := g.call(ctx, "heartbeat", id)
	return err
}

// ReclaimStory implements application.WorkTracker. `bd reclaim` itself judges
// whether the lease has run out, so it is asked for no grace beyond that
// (--older-than 0s) and for exactly this story; what it reports reclaimed says
// whether it did. It is never given --any-replica, which bd warns reverts a
// lease another replica granted however alive its holder is: who may reclaim
// the other host's claims is not settled.
func (g *Gateway) ReclaimStory(ctx context.Context, id string) (bool, error) {
	out, err := g.call(ctx, "reclaim", "--older-than", "0s", "--id", id, "--json")
	if err != nil {
		return false, err
	}
	var report struct {
		Reclaimed []struct {
			ID string `json:"id"`
		} `json:"reclaimed"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return false, fmt.Errorf("reading what bd reclaimed of %s: %w", id, err)
	}
	for _, reclaimed := range report.Reclaimed {
		if reclaimed.ID == id {
			return true, nil
		}
	}
	return false, nil
}

// epicOwn reads an epic for its own fields: from the run's list when the Gateway
// keeps one that holds it, else as showOne.
func (g *Gateway) epicOwn(ctx context.Context, id string) (bead, error) {
	if held, ok := g.beadsInRun(ctx, []string{id}); ok {
		return held[id], nil
	}
	return g.showOne(ctx, id)
}

// showOne reads exactly one bead.
func (g *Gateway) showOne(ctx context.Context, id string) (bead, error) {
	out, err := g.call(ctx, "show", id, "--json")
	if err != nil {
		return bead{}, err
	}
	found, err := decodeBeads(out)
	if err != nil {
		return bead{}, fmt.Errorf("reading %s: %w", id, err)
	}
	if len(found) == 0 {
		return bead{}, fmt.Errorf("no bead %s in %s", id, g.vault)
	}
	return found[0], nil
}

// call runs one bd command in the vault and returns its standard output, or
// what bd said about why it would not.
func (g *Gateway) call(ctx context.Context, args ...string) ([]byte, error) {
	out, errs, err := g.run(ctx, args...)
	if err != nil {
		return nil, g.failed(err, out, errs, args)
	}
	return out, nil
}

// failed is the error call makes of a bd that failed: the command, bd's own
// error and what it said. When what it said is a passing fault of the network
// — a Dolt server that did not answer in time — the error is also an
// application.TransientFault, so that a caller that reads may try again
// (mw-gq6.374); its words are bd's own all the same.
func (g *Gateway) failed(err error, out, errs []byte, args []string) error {
	told := said(out, errs)
	if told == "" {
		return fmt.Errorf("%s %s: %w", g.program, strings.Join(args, " "), err)
	}
	failure := fmt.Errorf("%s %s: %w: %s", g.program, strings.Join(args, " "), err, told)
	if ctx := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded); !ctx {
		if why, passing := passingFault(told); passing {
			return &application.TransientFault{Why: why, Err: failure}
		}
	}
	return failure
}

// passingFaults are the words bd uses for a Dolt server it could not reach or
// whose answer did not come, as against a reason it states that trying again
// will never change, each with the short name a note gives it.
var passingFaults = []struct{ phrase, why string }{
	{"dolt server unreachable", "dolt server unreachable"},
	{"circuit breaker is open", "dolt circuit breaker open"},
	{"server appears down", "dolt server appears down"},
	{"connection refused", "connection refused"},
	{"i/o timeout", "i/o timeout"},
	{"connection reset by peer", "connection reset"},
	{"no such host", "could not resolve host"},
	{"temporary failure in name resolution", "could not resolve host"},
	{"serialization failure", "dolt commit conflict (error 1213)"},
	{"error 1213", "dolt commit conflict (error 1213)"},
}

// passingFault reports whether what bd said is a passing fault of the network,
// and names it in a few words.
func passingFault(said string) (string, bool) {
	said = strings.ToLower(said)
	for _, fault := range passingFaults {
		if strings.Contains(said, fault.phrase) {
			return fault.why, true
		}
	}
	return "", false
}

// killGrace is how long a bd that has ended, or been told to stop, is given to
// let go of its output before mw stops waiting for it. On a busy host a bd that
// exited 0 can take more than a second to close its output, and a shorter wait
// reports that success as a failure (mw-gq6.1746). A stop kills the whole
// process group, which closes the output at once, so a stopped bd does not wait
// this long.
const killGrace = 10 * time.Second

// breakerWaits are the waits between the tries of a bd that failed fast because
// its Dolt client's circuit breaker is open: a little longer than the 5 s
// cooldown the breaker names, then twice that, three tries and about 20 s in
// all (mw-gq6.538). The breaker opens on a blip of the server and fails every
// call until its cooldown is over, so a call that gave up at once lost its
// write for nothing.
var breakerWaits = []time.Duration{6 * time.Second, 14 * time.Second}

// breakerOpen reports whether what bd said is a Dolt server that failed fast or
// refused the connection, as against a reason it states that trying again will
// never change. Both are refusals before bd did anything, so a write that met
// one has not been done and is safe to try again; a timeout, which may have
// been done, is not among them.
func breakerOpen(said string) bool {
	said = strings.ToLower(said)
	for _, phrase := range []string{"circuit breaker is open", "server appears down", "connection refused"} {
		if strings.Contains(said, phrase) {
			return true
		}
	}
	return false
}

// run is runOnce, tried again after the breaker's cooldown when bd failed fast
// on an open breaker or a refused connection, at most len(breakerWaits) more
// times, and after a short wait when Dolt rolled its write back because another
// client committed first (application.CommitConflict). Every other failure comes
// back at once, and so does the last of these. The Gateway's lock is let go of
// while it waits, so that the reads beside it are not held back.
func (g *Gateway) run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if g.cache != nil && !readsOnly(args) {
		g.cache.reset()
	}
	breaks, conflicts := 0, 0
	for {
		out, errs, err := g.runOnce(ctx, args...)
		if err == nil || ctx.Err() != nil {
			return out, errs, err
		}
		var pause time.Duration
		switch told := said(out, errs); {
		case application.CommitConflict(told):
			wait, again := application.CommitConflictWait(conflicts)
			if !again {
				return out, errs, err
			}
			pause, conflicts = wait, conflicts+1
		case breaks < len(breakerWaits) && breakerOpen(told):
			pause, breaks = breakerWaits[breaks], breaks+1
		default:
			return out, errs, err
		}
		if waitErr := g.wait(ctx, pause); waitErr != nil {
			return out, errs, err
		}
	}
}

// wait waits d, or until ctx ends, on the Gateway's sleep.
func (g *Gateway) wait(ctx context.Context, d time.Duration) error {
	if g.sleep != nil {
		return g.sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// runOnce runs one bd command in the vault and hands back both streams and the
// unwrapped error, so that a caller that cares about bd's exit code can read
// it. Only one bd runs at a time: the database takes a single-writer lock.
//
// bd runs in a process group of its own, so that a context that ends — mw
// told to stop by a signal, or a dispatch tick giving up — takes with it not
// only bd but the git it may have started underneath (`bd sync` talks to the
// remote through git itself), rather than leaving them behind for the next
// tick to trip over.
func (g *Gateway) runOnce(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if g.sideBySide(args) {
		select {
		case g.reads <- struct{}{}:
			defer func() { <-g.reads }()
		case <-ctx.Done():
			return nil, nil, fmt.Errorf("stopped: %w", ctx.Err())
		}
		g.mu.RLock()
		defer g.mu.RUnlock()
	} else {
		g.mu.Lock()
		defer g.mu.Unlock()
	}

	if err := g.serverModeRefusal(); err != nil {
		return nil, nil, err
	}

	full := []string{"-C", g.vault}
	if g.actor != "" {
		// --actor is a flag of every bd subcommand, and naming it on reads as
		// well as writes keeps one rule rather than a list of which calls write.
		full = append(full, "--actor", g.actor)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, g.program, full...)
	// bd is given no standard input (the null device, which reads as empty), never
	// mw's own: every text it is given goes as an argument, so a bd that waited
	// on stdin would wait on whatever holds the other end open (mw-gq6.563).
	cmd.Stdin = nil
	if len(g.environ) > 0 {
		cmd.Env = append(os.Environ(), g.environ...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killGrace
	var out, errs bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errs

	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		// The context ended, not bd: this is mw stopping, not bd failing, and the
		// exit code underneath (a process this host just killed) is not bd's own
		// to be faithful to.
		err = fmt.Errorf("stopped: %w", ctx.Err())
	}
	return out.Bytes(), errs.Bytes(), err
}

// maxSideBySide is how many reads one Gateway has under way at once against a
// beads server: enough to hide the round trips of a slow link, few enough not
// to swamp the server or the host.
const maxSideBySide = 16

// sideBySide says whether this bd may run beside others: it only reads, and
// the beads are in a server, which takes reads together. A database in the
// vault takes one bd at a time, and a write takes the Gateway whole.
func (g *Gateway) sideBySide(args []string) bool {
	if strings.TrimSpace(os.Getenv("BEADS_DOLT_SERVER_HOST")) == "" || len(args) == 0 {
		return false
	}
	switch args[0] {
	case "show", "list", "ready", "blocked", "state", "comments":
		return true
	case "kv":
		return len(args) > 1 && (args[1] == "get" || args[1] == "list")
	case "sql":
		// A select only reads; a CALL of the squash writes and takes the
		// Gateway whole. Taken whole, a select waited for every read under way
		// and held back each one after it (mw-gq6.492).
		return len(args) > 1 && strings.HasPrefix(strings.ToLower(strings.TrimSpace(args[len(args)-1])), "select")
	}
	return false
}

// serverModeRefusal is why bd is not to be started in a vault in server mode
// (one holding .beads/dolt) when BEADS_DOLT_SERVER_HOST is empty: a bd run
// without BEADS_DOLT_* does not fail there, it exits 0 and makes a second,
// empty database in .beads/embeddeddolt. A vault without .beads/dolt is
// unaffected.
func (g *Gateway) serverModeRefusal() error {
	info, err := os.Stat(filepath.Join(g.vault, ".beads", "dolt"))
	if err != nil || !info.IsDir() {
		return nil
	}
	if strings.TrimSpace(os.Getenv("BEADS_DOLT_SERVER_HOST")) != "" {
		return nil
	}
	return fmt.Errorf("%s is a beads server-mode vault (it holds .beads/dolt) but BEADS_DOLT_SERVER_HOST is empty: "+
		"bd would make a second database in .beads/embeddeddolt; run source ~/.config/mw/beads.env first", g.vault)
}

// said is what bd told us about a failure: its error object if it printed one,
// otherwise whatever it wrote, standard error first.
func said(out, errs []byte) string {
	for _, printed := range [][]byte{errs, out} {
		var reported struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(printed, &reported) == nil && reported.Error != "" {
			return reported.Error
		}
	}
	return strings.TrimSpace(string(errs) + "\n" + string(out))
}
