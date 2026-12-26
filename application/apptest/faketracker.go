// Package apptest holds in-memory stand-ins for the application's ports, so
// that a use case can be tested without a beads database, a git worktree or a
// harness. It is test support that ships in the module: any package's tests
// may import it.
package apptest

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// Statuses a story in the fake tracker can be in. They are the tracker's own
// names, which are beads' own names.
const (
	StatusOpen       = application.StatusOpen
	StatusInProgress = application.StatusInProgress
	StatusDeferred   = application.StatusHeld
	StatusClosed     = application.StatusClosed
)

// Actor is the assignee the fake records when a story is claimed, unless
// ActAs names another.
const Actor = "fake"

// LeaseTTL is how long a claim's lease runs in the fake, from the claim or the
// last heartbeat: five minutes, as bd 1.3.0 grants it and does not let be set.
const LeaseTTL = 5 * time.Minute

// FakeTracker is an in-memory application.WorkTracker. Stories are listed in
// the order they were added, so a test can assert on the whole list.
//
// A story it holds is ready when it is open (neither held nor claimed nor
// closed), under the epic asked about, pointed at the host asked about, and
// every story it waits on is closed — which is what beads does too.
type FakeTracker struct {
	mu sync.Mutex

	defaults map[string]domain.Path // epic id -> its default path
	titles   map[string]string      // epic id -> what it is called
	epicSays map[string]epicFacts   // epic id -> its status and priority, when set
	epicSaid map[string][]string    // epic id -> the comments on it, oldest first
	// epicSaidAt is when each of epicSaid was left, by position; a comment
	// past its end, or added without a time, has none.
	epicSaidAt map[string][]time.Time
	epicDesc   map[string]string   // root epic id -> its description
	epicLabels map[string][]string // root epic id -> its labels
	epicShut   map[string]string   // root epic id -> the reason it was closed for
	stories    map[string]*fakeStory
	order      []string
	epics      []string

	formulas    map[string][]application.FormulaStep // formula name -> its steps
	molecules   []application.Molecule
	poured      map[string]string // story id -> the molecule poured for it
	pouredBugs  map[string]bool   // story id -> its molecule was poured as a bug's
	closedSteps map[string]bool   // step id -> closed by the session working it
	closedRoots map[string]bool   // molecule root id -> closed
	formulaShut map[string]string // step or root id -> the reason CloseStory closed it with

	// refused is the stories CloseStory turns down, by the reason it gives.
	refused map[string]string

	// actor is the name the fake acts under, set by ActAs; "" is Actor.
	actor string

	// writes counts the calls that changed something, so that a test can say a
	// reading wrote nothing.
	writes int

	// trails is, per story, the states of the bead machine it passed through
	// as it was written (application.BeadState), the one it was in before its
	// first write first, a repeat of the one before left out: what the event
	// follower would have said of it, were it watching every write.
	trails map[string][]string

	notes map[string]string
	// published is the notes as the last sync that got through left them: what
	// the other host reads on its next sync. A note set after that sync is in
	// notes and not yet here.
	published map[string]string
	syncs     int
	// gcs counts the calls to GC, so a test can say whether one happened.
	gcs int
	// repacks counts the calls to GC that a real Gateway would also have
	// repacked the Dolt git-remote-cache on, mirroring gcs: the fake reclaims
	// nothing on disk, but a test still wants to say that a due GC is the one
	// call that carries the repack too, and a GC that never ran carries
	// neither.
	repacks int
	// packChecks counts every successful call to Sync, mirroring the check a
	// real Gateway now also makes after every `bd sync`: whether a
	// git-remote-cache has grown past the repack threshold. Unlike repacks,
	// this runs on every sync, the daily GC's own cadence or not — the fake
	// holds no cache to crowd, but a test still wants to say the question was
	// asked.
	packChecks int
	// GCErr, when set, is what GC reports instead of collecting.
	GCErr error
	// RepackErr, when set, is what a successful Sync says its check of the
	// remote caches found wrong, once (TakeRepackErr), as the beads gateway's
	// failed repack is (mw-gq6.619).
	RepackErr error
	// history is how many commits HistoryCommits reports; squashes counts
	// the calls to SquashHistory that got through.
	history  int
	squashes int
	// HistoryErr and SquashErr, when set, are what HistoryCommits and
	// SquashHistory report instead.
	HistoryErr, SquashErr error
	// FlushErr, when set, is what Flush fails with; FlushClean makes it find
	// a clean working set. AutoCommitIs is what AutoCommit answers ("on" when
	// empty).
	FlushErr     error
	FlushClean   bool
	AutoCommitIs string
	// size is what Size reports.
	size int64
	// asked is the dispatch-facing calls in the order they were made, so that a
	// test can say the hosts were levelled before anything was claimed.
	asked []string

	// commentReads counts each call to StoryComments, by story id, so that a
	// test can say a story's comments were never read.
	commentReads map[string]int

	// noteReads and noteWrites count each call to Note and to SetNote, by key,
	// so that a test can say a note was read once and written only when its
	// content changed.
	noteReads  map[string]int
	noteWrites map[string]int

	// beadStates, beadNewest and beadChanges are what the fake's BeadFeed
	// reports (fakebeadfeed.go).
	beadStates  []application.BeadNow
	beadNewest  time.Time
	beadChanges []application.BeadChange

	// showEpicsCalls counts each call to ShowEpics, and storiesCommentsCalls
	// each call to StoriesComments, so that a test can say a batch of epics or
	// stories was read in one tracker call rather than one per epic or story.
	showEpicsCalls       int
	storiesCommentsCalls int

	// reads counts the per-story reads and their batches by method name
	// (StoryState, StoriesState, StoryComments, StoriesComments, OpenMolecule,
	// OpenMolecules), so that a test can say a pass read them together
	// (Reads).
	reads map[string]int

	// inProgressReads counts each read of the in-progress list: RunningStories,
	// RunningElsewhere and RunningEverywhere each cost the real tracker one.
	inProgressReads int

	// batchErr is what StoriesState and OpenMolecules fail with (FailBatches).
	batchErr error

	// failing is the methods FailOn makes fail, by the error each gives.
	failing map[string]error

	// releaseFaults is how a give-back goes wrong on its first tries: each
	// ReleaseClaim or ReleaseClaimHeldBy takes the next fault off the front.
	releaseFaults []ReleaseFault
	// pourFaults is how the next pours fail, one error each in order, before the
	// ones after them work again (FailPours).
	pourFaults []error

	// Clock is what a claim's lease is counted from. A nil Clock reads the
	// real one.
	Clock func() time.Time

	// Err, when set, is returned by every method instead of doing the work.
	Err error
	// SyncErr, when set, is what Sync reports instead of synchronising. Use
	// SyncExits to make it the halt a beads exit code stands for.
	SyncErr error
	// syncErrOnce, when set, is what the very next Sync call reports, after
	// which it clears itself; set with SyncExitsOnce. It is checked before
	// SyncErr, so a test can chain "fails once, then fails a different way"
	// by setting both.
	syncErrOnce error
}

// epicFacts is what DescribeEpic gave an epic beyond its title.
type epicFacts struct {
	status   string
	priority int
}

// fakeStory is one story as the fake remembers it.
type fakeStory struct {
	detail   application.StoryDetail
	metadata map[string]string
	states   map[string]string
	reasons  map[string]string // dimension -> why it was last set
	needs    []string
	comments []string
	// commentTimes is comments' own timestamps, index for index; a comment
	// left through CommentOnStory rather than CommentOnStoryAt carries the
	// zero time, same as a real tracker asked for one it never recorded.
	commentTimes []time.Time
	closeReason  string
}

// NewFakeTracker returns an empty fake work tracker.
func NewFakeTracker() *FakeTracker {
	return &FakeTracker{
		defaults:   map[string]domain.Path{},
		titles:     map[string]string{},
		epicSays:   map[string]epicFacts{},
		epicSaid:   map[string][]string{},
		epicSaidAt: map[string][]time.Time{},
		epicShut:   map[string]string{},
		epicDesc:   map[string]string{},
		epicLabels: map[string][]string{},
		stories:    map[string]*fakeStory{},
		formulas:   map[string][]application.FormulaStep{},
		poured:     map[string]string{},
		pouredBugs: map[string]bool{},
		notes:      map[string]string{},
		published:  map[string]string{},
	}
}

// AddEpic records an epic and the default Path its stories inherit.
func (f *FakeTracker) AddEpic(id string, defaults domain.Path) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, seen := f.defaults[id]; !seen {
		f.epics = append(f.epics, id)
	}
	f.defaults[id] = defaults
}

// DescribeEpic gives an epic the title, status and priority a reading of it
// reports. An epic never described reads as untitled, open and at
// application.DefaultPriority.
func (f *FakeTracker) DescribeEpic(id, title, status string, priority int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.titles[id] = title
	f.epicSays[id] = epicFacts{status: status, priority: priority}
}

// DescribeEpicText gives a root epic the description a reading of it reports,
// and EpicLabels reports the labels it carries. They are fixtures for a
// scenario that filed an epic without CreateEpic.
func (f *FakeTracker) DescribeEpicText(id, description string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.epicDesc[id] = description
}

// EpicLabels reports the labels a root epic carries, as AddLabel put them.
func (f *FakeTracker) EpicLabels(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.epicLabels[id]...)
}

// EpicComments reports the comments left on a root epic, oldest first.
func (f *FakeTracker) EpicComments(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.epicSaid[id]...)
}

// AddEpicComment records a comment already left on an epic, after those before
// it. It is a fixture, not a write: Writes does not count it.
func (f *FakeTracker) AddEpicComment(id, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.epicSaid[id] = append(f.epicSaid[id], text)
}

// AddStory records an open, unclaimed story under an epic. Its Overrides are
// the fields of the epic's default Path it departs from.
func (f *FakeTracker) AddStory(epicID string, story domain.Story) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, seen := f.stories[story.ID]; !seen {
		f.order = append(f.order, story.ID)
	}
	f.stories[story.ID] = &fakeStory{
		detail: application.StoryDetail{
			Story:    story,
			Defaults: f.defaults[epicID],
			EpicID:   epicID,
			Status:   StatusOpen,
			Priority: application.DefaultPriority,
		},
		metadata: map[string]string{},
	}
}

// AddChildEpic records an epic filed under another epic, as a listing of the
// parent's children returns it: among its stories, marked as an epic. It can be
// shown in its own right, with the defaults of its parent.
func (f *FakeTracker) AddChildEpic(parentID, id, title string) {
	f.AddStory(parentID, domain.Story{ID: id, Title: title})
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stories[id].detail.IsEpic = true
	if _, seen := f.defaults[id]; !seen {
		f.epics = append(f.epics, id)
	}
	f.defaults[id] = f.defaults[parentID]
	f.titles[id] = title
}

// SetPriority sets the priority of a story the fake holds, 0 being the most
// urgent. A story added without one has application.DefaultPriority.
func (f *FakeTracker) SetPriority(id string, priority int) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Priority = priority
		return nil
	})
}

// SetStatus sets the status of a story the fake holds, whatever it was: how a
// fixture makes a story held, in progress or closed without walking it there.
func (f *FakeTracker) SetStatus(id, status string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Status = status
		return nil
	})
}

// SetDescription sets the description a story reports, as ShowEpic(s) and
// ShowStory already carry it from a real bd show: a reader gets it straight
// off StoryDetail, no further call.
func (f *FakeTracker) SetDescription(id, description string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Description = description
		return nil
	})
}

// SetAcceptance sets the acceptance criteria a story reports, as a real bd show
// carries them on StoryDetail.
func (f *FakeTracker) SetAcceptance(id, acceptance string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Acceptance = acceptance
		return nil
	})
}

// SetCreated sets when a story the fake holds was filed. A story added without
// one has no creation time, which a dispatch reads as no age to order it by.
func (f *FakeTracker) SetCreated(id string, created time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Created = created
		return nil
	})
}

// SetStarted sets when a story the fake holds was claimed. ClaimStory leaves it
// alone: a scenario that wants a claim from long ago says so here.
func (f *FakeTracker) SetStarted(id string, started time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Started = started
		return nil
	})
}

// SetLeaseExpires sets when a story the fake holds's claim lease expires. A
// story added without one has no lease, which a dispatch never reads as
// expired (mw-gq6.106).
func (f *FakeTracker) SetLeaseExpires(id string, expires time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.LeaseExpires = expires
		return nil
	})
}

// SetUpdated sets when a story the fake holds was last changed. A story added
// without one has no updated time.
func (f *FakeTracker) SetUpdated(id string, updated time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Updated = updated
		return nil
	})
}

// SetClosedAt sets when a story the fake holds was closed. CloseStory leaves
// it alone: a scenario that wants a landing from days ago says so here.
func (f *FakeTracker) SetClosedAt(id string, closed time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.ClosedAt = closed
		return nil
	})
}

// SetLabels sets the labels of a story the fake holds, replacing any it had. A
// story added without any has none.
func (f *FakeTracker) SetLabels(id string, labels ...string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Labels = append([]string(nil), labels...)
		return nil
	})
}

// CreateEpic implements application.WorkTracker. The fake mints ids the way
// beads does — f-1 for an epic, f-1.1 for its first story — so that a test can
// read a tree without knowing them in advance.
func (f *FakeTracker) CreateEpic(_ context.Context, epic application.NewEpic) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if epic.Title == "" {
		return "", fmt.Errorf("an epic needs a title")
	}
	f.writes++
	id := fmt.Sprintf("f-%d", len(f.epics)+1)
	f.epics = append(f.epics, id)
	f.defaults[id] = epic.Defaults
	f.titles[id] = epic.Title
	f.epicDesc[id] = epic.Description
	if epic.MostUrgent || epic.Priority > 0 { // else the default stands
		f.epicSays[id] = epicFacts{status: StatusOpen, priority: priorityOr(epic.Priority, epic.MostUrgent)}
	}
	return id, nil
}

// CreateStory implements application.WorkTracker. The story is filed held, and
// stays that way until it is released.
func (f *FakeTracker) CreateStory(_ context.Context, story application.NewStory) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	switch {
	case story.Title == "" || len(story.Title) > domain.MaxTitleLength:
		return "", titleRefused(story.Title)
	case story.EpicID == "" && !story.Standalone:
		return "", fmt.Errorf("a story needs an epic to be filed under")
	}
	for _, need := range story.Needs {
		if _, filed := f.stories[need]; !filed {
			return "", fmt.Errorf("story %q waits on %q, which is not filed", story.Title, need)
		}
	}

	f.writes++
	under := 0
	for _, id := range f.order {
		if f.stories[id].detail.EpicID == story.EpicID {
			under++
		}
	}
	id := fmt.Sprintf("%s.%d", story.EpicID, under+1)
	if story.EpicID == "" {
		id = fmt.Sprintf("mw-standalone.%d", under+1)
	}

	f.order = append(f.order, id)
	f.stories[id] = &fakeStory{
		detail: application.StoryDetail{
			Story: domain.Story{
				ID:        id,
				Title:     story.Title,
				Overrides: story.Overrides,
			},
			Defaults:        f.defaults[story.EpicID],
			EpicID:          story.EpicID,
			Status:          StatusDeferred,
			Priority:        priorityOr(story.Priority, story.MostUrgent),
			Description:     story.Description,
			Acceptance:      story.Acceptance,
			EstimateMinutes: story.EstimateMinutes,
			Labels:          append([]string(nil), story.Labels...),
		},
		metadata: story.Overrides.Metadata(),
		needs:    append([]string(nil), story.Needs...),
	}
	return id, nil
}

// ReleaseStory implements application.WorkTracker.
func (f *FakeTracker) ReleaseStory(_ context.Context, id string) error {
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory && f.Err == nil {
		if _, isEpic := f.defaults[id]; isEpic {
			// A root epic has no story entry: it reads as held by what it says.
			says, described := f.epicSays[id]
			if described && says.status == StatusDeferred {
				says.status = StatusOpen
				f.epicSays[id] = says
			}
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		// bd update --status open opens a held story and one left in progress.
		if s.detail.Status == StatusDeferred || s.detail.Status == StatusInProgress {
			s.detail.Status = StatusOpen
		}
		return nil
	})
}

// Epics reports the ids of the epics filed, in the order they were filed.
func (f *FakeTracker) Epics() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.epics...)
}

// Stories reports the ids of every story the fake holds, in the order they
// arrived — so that a test can say that nothing at all was written.
func (f *FakeTracker) Stories() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.order...)
}

// ActAs names the actor the fake acts under from now on — what it claims as,
// and the only assignee it lets close a story in progress — as a gateway acts
// under this host's mw name. It is set before the fake is used.
func (f *FakeTracker) ActAs(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actor = name
}

// me is the name the fake acts under. It takes no lock: ActAs is called
// before anything reads it.
func (f *FakeTracker) me() string {
	if f.actor == "" {
		return Actor
	}
	return f.actor
}

// ClaimAs claims a story for another assignee than the fake's own Actor, with
// a lease until the time given: the claim another host's dispatcher made.
func (f *FakeTracker) ClaimAs(id, holder string, until time.Time) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Assignee = holder
		s.detail.Status = StatusInProgress
		s.detail.LeaseExpires = until
		return nil
	})
}

// Needs sets the ids of the stories a story waits on, as if they had been
// named when it was filed. It is for a fixture that adds a story with
// AddStory and gives it a dependency afterwards, rather than filing it
// through CreateStory.
func (f *FakeTracker) Needs(id string, needs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stories[id]; ok {
		s.needs = append([]string(nil), needs...)
	}
}

// Comments reports the comments left on a story, oldest first.
func (f *FakeTracker) Comments(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.stories[id]
	if !ok {
		return nil
	}
	return append([]string(nil), s.comments...)
}

// CommentReads reports how many times StoryComments was called for id, so
// that a test can say a story's comments were never read.
func (f *FakeTracker) CommentReads(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.commentReads[id]
}

// Writes reports how many calls changed something — a story or epic filed, a
// story written to, a note set or cleared — so that a test can say that a
// reading wrote nothing.
func (f *FakeTracker) Writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

// StoryComments implements application.WorkTracker. The fake keeps only what a
// comment said, so each comes back from the actor, with the zero time unless
// CommentOnStoryAt gave it one.
func (f *FakeTracker) StoryComments(_ context.Context, id string) ([]application.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("StoryComments")
	return f.commentsOf(id)
}

// commentsOf is StoryComments with the lock held by the caller.
func (f *FakeTracker) commentsOf(id string) ([]application.Comment, error) {
	if f.commentReads == nil {
		f.commentReads = map[string]int{}
	}
	f.commentReads[id]++
	if f.Err != nil {
		return nil, f.Err
	}
	texts := f.epicSaid[id]
	var times []time.Time
	if s, ok := f.stories[id]; ok {
		texts = s.comments
		times = s.commentTimes
	} else if _, epic := f.defaults[id]; !epic {
		return nil, fmt.Errorf("no story %q", id)
	} else {
		times = f.epicSaidAt[id]
	}
	comments := make([]application.Comment, 0, len(texts))
	for i, text := range texts {
		var at time.Time
		if i < len(times) {
			at = times[i]
		}
		comments = append(comments, application.Comment{Author: f.me(), Text: text, Created: at})
	}
	return comments, nil
}

// StoriesComments implements application.WorkTracker: the comments of each id,
// keyed by id. Each one still counts in CommentReads, the way a test written
// against the single-story call already counts them; the one call to
// StoriesComments itself is counted by StoriesCommentsCalls and Reads, and adds
// nothing to Reads of StoryComments.
func (f *FakeTracker) StoriesComments(_ context.Context, ids []string) (map[string][]application.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.storiesCommentsCalls++
	f.count("StoriesComments")
	out := make(map[string][]application.Comment, len(ids))
	for _, id := range ids {
		comments, err := f.commentsOf(id)
		if err != nil {
			return nil, err
		}
		out[id] = comments
	}
	return out, nil
}

// CloseReason reports why a story was closed, or "" if it is still open.
func (f *FakeTracker) CloseReason(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stories[id]; ok {
		return s.closeReason
	}
	if reason, ok := f.formulaShut[id]; ok {
		return reason
	}
	return f.epicShut[id]
}

// Metadata reports the metadata fields written onto a story.
func (f *FakeTracker) Metadata(id string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	if s, ok := f.stories[id]; ok {
		for k, v := range s.metadata {
			out[k] = v
		}
	}
	return out
}

// ShowStory implements application.WorkTracker.
func (f *FakeTracker) ShowStory(_ context.Context, id string) (application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return application.StoryDetail{}, f.Err
	}
	s, ok := f.stories[id]
	if !ok {
		return application.StoryDetail{}, fmt.Errorf("no story %q", id)
	}
	detail := s.detail
	detail.Needs = append([]string(nil), s.needs...)
	detail.CommentCount = len(s.comments)
	return detail, nil
}

// ShowEpic implements application.WorkTracker. The stories come back in the
// order they were filed, each carrying what it waits on.
func (f *FakeTracker) ShowEpic(_ context.Context, id string) (application.EpicDetail, error) {
	return f.showEpic(id, false)
}

// ShowEpicUnfinished implements application.WorkTracker: ShowEpic with only the
// stories that are not closed, so an epic of more than
// application.BdBigParentChildren children, most of them closed, is read as the
// beads gateway reads it.
func (f *FakeTracker) ShowEpicUnfinished(_ context.Context, id string) (application.EpicDetail, error) {
	return f.showEpic(id, true)
}

// showEpic is ShowEpic, or with unfinished ShowEpicUnfinished. As the beads
// gateway does, it refuses to list more than application.BdBigParentChildren
// children (closed ones counted too unless unfinished).
func (f *FakeTracker) showEpic(id string, unfinished bool) (application.EpicDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return application.EpicDetail{}, f.Err
	}
	if story, filed := f.stories[id]; filed && !story.detail.IsEpic {
		return application.EpicDetail{}, fmt.Errorf("%s is a story, %w", id, application.ErrNotAnEpic)
	}
	if _, filed := f.defaults[id]; !filed {
		return application.EpicDetail{}, fmt.Errorf("no epic %q", id)
	}

	epic := application.EpicDetail{ID: id, Title: f.titles[id], Defaults: f.defaults[id],
		Status: StatusOpen, Priority: application.DefaultPriority}
	if says, described := f.epicSays[id]; described {
		epic.Status, epic.Priority = says.status, says.priority
	}
	epic.Bead = f.epicBead(id, epic)
	for _, storyID := range f.order {
		s := f.stories[storyID]
		if s.detail.EpicID != id || (unfinished && s.detail.Status == StatusClosed) {
			continue
		}
		detail := s.detail
		detail.Needs = append([]string(nil), s.needs...)
		detail.CommentCount = len(s.comments)
		detail.Children = f.openChildren(storyID) // a listing of an epic's stories counts each one's children
		epic.Stories = append(epic.Stories, detail)
	}
	if len(epic.Stories) > application.BdBigParentChildren {
		return application.EpicDetail{}, fmt.Errorf("%s has more than %d children, and listing them all stalls bd for every seat on the host, so they were not read: "+
			"read it with mw brief %s", id, application.BdBigParentChildren, id)
	}
	return epic, nil
}

// epicBead is an epic's own bead as the fake holds it, the lock held by the
// caller: the story entry a child epic was filed as (AddChildEpic), its
// title, status and priority those of epic, or — for a root epic, which has
// none — a bead made of what epic says and the comments left on it.
func (f *FakeTracker) epicBead(id string, epic application.EpicDetail) application.StoryDetail {
	bead := application.StoryDetail{Story: domain.Story{ID: id}, IsEpic: true, Type: "epic"}
	if s, filed := f.stories[id]; filed {
		bead = s.detail
		bead.Labels = append([]string(nil), s.detail.Labels...)
		bead.CommentCount = len(s.comments)
		bead.Defaults = domain.Path{}
		bead.IsEpic = true
		if bead.Type == "" {
			bead.Type = "epic"
		}
	} else {
		bead.CommentCount = len(f.epicSaid[id])
	}
	if _, filed := f.stories[id]; !filed {
		bead.Description = f.epicDesc[id]
		bead.Labels = append([]string(nil), f.epicLabels[id]...)
	}
	bead.Story.Title = epic.Title
	bead.Story.Overrides = epic.Defaults
	bead.Status = epic.Status
	bead.Priority = epic.Priority
	if epic.Status == StatusClosed && bead.CloseReason == "" {
		bead.CloseReason = f.epicShut[id]
	}
	return bead
}

// ShowBeads implements application.WorkTracker: each id the fake holds, story
// or epic, in the order asked, an unknown one left out. A story's Needs are
// narrowed to the unfinished, as bd show's whole linked beads let the real
// tracker narrow them.
func (f *FakeTracker) ShowBeads(ctx context.Context, ids []string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	f.asked = append(f.asked, "ShowBeads")
	err := f.Err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var found []application.StoryDetail
	for _, id := range ids {
		f.mu.Lock()
		s, isStory := f.stories[id]
		_, isEpic := f.defaults[id]
		var detail application.StoryDetail
		if isStory && !s.detail.IsEpic {
			detail = s.detail
			detail.CommentCount = len(s.comments)
			for _, need := range s.needs {
				if blocker, filed := f.stories[need]; !filed || blocker.detail.Status != StatusClosed {
					detail.Needs = append(detail.Needs, need)
				}
			}
		}
		f.mu.Unlock()
		switch {
		case isStory && !s.detail.IsEpic:
			found = append(found, detail)
		case isEpic:
			epic, err := f.ShowEpic(ctx, id)
			if err != nil {
				return nil, err
			}
			found = append(found, epic.Bead)
		}
	}
	return found, nil
}

// ShowBeadPage implements application.WorkTracker, from the reads the fake
// already has: ShowBeads, StoryComments and ShowEpic. A parent ShowEpic
// refuses is left off the page, as the real tracker leaves it.
func (f *FakeTracker) ShowBeadPage(ctx context.Context, id string) (application.BeadPage, bool, error) {
	found, err := f.ShowBeads(ctx, []string{id})
	if err != nil || len(found) == 0 {
		return application.BeadPage{}, false, err
	}
	page := application.BeadPage{Bead: found[0]}
	if page.Comments, err = f.StoryComments(ctx, id); err != nil {
		return application.BeadPage{}, false, err
	}
	f.mu.Lock()
	for _, storyID := range f.order {
		if f.stories[storyID].detail.EpicID != id {
			continue
		}
		child := f.stories[storyID].detail
		child.Needs = append([]string(nil), f.stories[storyID].needs...)
		child.CommentCount = len(f.stories[storyID].comments)
		page.Children = append(page.Children, child)
	}
	f.mu.Unlock()
	if page.Bead.EpicID != "" {
		if parent, err := f.ShowEpic(ctx, page.Bead.EpicID); err == nil {
			page.Parent = &parent
		}
	}
	return page, true, nil
}

// SetTitle sets the title of a story the fake holds, as a fixture.
func (f *FakeTracker) SetTitle(id, title string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Story.Title = title
		return nil
	})
}

// SetType sets the tracker's word for what kind of bead a story is — bug,
// feature, chore — as a fixture. A story added without one reports none.
func (f *FakeTracker) SetType(id, kind string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Type = kind
		return nil
	})
}

// SetStoryPriority implements application.WorkTracker: a story's priority,
// or a root epic's, which DescribeEpic otherwise sets.
func (f *FakeTracker) SetStoryPriority(_ context.Context, id string, priority int) error {
	if err := application.ValidPriority(priority); err != nil {
		return err
	}
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory {
		if _, isEpic := f.defaults[id]; isEpic {
			says, described := f.epicSays[id]
			if !described {
				says = epicFacts{status: StatusOpen}
			}
			says.priority = priority
			f.epicSays[id] = says
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.SetPriority(id, priority)
}

// EditStory implements application.WorkTracker, for a story the fake holds.
func (f *FakeTracker) EditStory(_ context.Context, id string, edit application.StoryEdit) error {
	if edit.Title != nil && strings.TrimSpace(*edit.Title) == "" {
		return fmt.Errorf("a story needs a title")
	}
	return f.write(id, func(s *fakeStory) error {
		if edit.Title != nil {
			s.detail.Story.Title = strings.TrimSpace(*edit.Title)
		}
		if edit.Description != nil {
			s.detail.Description = *edit.Description
		}
		if edit.Acceptance != nil {
			s.detail.Acceptance = *edit.Acceptance
		}
		return nil
	})
}

// MoveStory implements application.WorkTracker, for a story the fake holds.
func (f *FakeTracker) MoveStory(_ context.Context, id, parent string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.EpicID = parent
		s.detail.Defaults = f.defaults[parent]
		return nil
	})
}

// AddLabel implements application.WorkTracker, for a story the fake holds.
func (f *FakeTracker) AddLabel(_ context.Context, id, label string) error {
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory {
		if _, isEpic := f.defaults[id]; isEpic {
			if !carries(f.epicLabels[id], label) {
				f.epicLabels[id] = append(f.epicLabels[id], label)
			}
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		if !carries(s.detail.Labels, label) {
			s.detail.Labels = append(append([]string(nil), s.detail.Labels...), label)
		}
		return nil
	})
}

// RemoveLabel implements application.WorkTracker, for a story the fake holds.
func (f *FakeTracker) RemoveLabel(_ context.Context, id, label string) error {
	without := func(labels []string) []string {
		var kept []string
		for _, l := range labels {
			if l != label {
				kept = append(kept, l)
			}
		}
		return kept
	}
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory {
		if _, isEpic := f.defaults[id]; isEpic {
			f.epicLabels[id] = without(f.epicLabels[id])
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		s.detail.Labels = without(s.detail.Labels)
		return nil
	})
}

// AddBlocker implements application.WorkTracker, for a story the fake holds.
func (f *FakeTracker) AddBlocker(_ context.Context, blocked, blocker string) error {
	f.mu.Lock()
	failing := f.failing["AddBlocker"]
	f.mu.Unlock()
	if failing != nil {
		return failing
	}
	return f.write(blocked, func(s *fakeStory) error {
		if f.waitsOnLocked(blocker, blocked) {
			return fmt.Errorf("adding %s as a blocker of %s would create a cycle", blocker, blocked)
		}
		if !carries(s.needs, blocker) {
			s.needs = append(append([]string(nil), s.needs...), blocker)
		}
		return nil
	})
}

// waitsOnLocked is true when the story id waits, directly or through others, on
// target, or is target: what makes bd refuse a blocker as a cycle. The caller
// holds the lock.
func (f *FakeTracker) waitsOnLocked(id, target string) bool {
	seen := map[string]bool{}
	var walk func(string) bool
	walk = func(at string) bool {
		if at == target {
			return true
		}
		if seen[at] {
			return false
		}
		seen[at] = true
		if s, ok := f.stories[at]; ok {
			for _, need := range s.needs {
				if walk(need) {
					return true
				}
			}
		}
		return false
	}
	return walk(id)
}

// RemoveBlocker implements application.FoldWriter: blocked no longer waits on
// blocker; a link that is not there is left as it is.
func (f *FakeTracker) RemoveBlocker(_ context.Context, blocked, blocker string) error {
	return f.write(blocked, func(s *fakeStory) error {
		var kept []string
		for _, need := range s.needs {
			if need != blocker {
				kept = append(kept, need)
			}
		}
		s.needs = kept
		return nil
	})
}

// BeadGraph implements application.BeadGraph over the stories the fake holds,
// closed ones included: each carries a 'blocks' edge to everything it waits on,
// finished or not, as the real graph does.
func (f *FakeTracker) BeadGraph(_ context.Context) ([]domain.GraphBead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	graph := make([]domain.GraphBead, 0, len(f.order))
	for _, id := range f.order {
		s := f.stories[id]
		kind := "task"
		if s.detail.IsEpic {
			kind = "epic"
		}
		one := domain.GraphBead{ID: id, Title: s.detail.Story.Title, Status: s.detail.Status, Type: kind,
			Labels: append([]string(nil), s.detail.Labels...), Priority: s.detail.Priority}
		for _, need := range s.needs {
			one.Edges = append(one.Edges, domain.BeadEdge{To: need, Kind: "blocks"})
		}
		graph = append(graph, one)
	}
	return graph, nil
}

// SupersedeStory implements application.FoldWriter as bd supersede does: the
// story is closed with a reference to its replacement, and a story that already
// waits on its replacement is refused ("already exists with type blocks").
func (f *FakeTracker) SupersedeStory(_ context.Context, id, with string) error {
	return f.write(id, func(s *fakeStory) error {
		if carries(s.needs, with) {
			return fmt.Errorf("dependency %s -> %s already exists with type blocks", id, with)
		}
		s.detail.Status = StatusClosed
		s.closeReason = "Superseded by " + with
		return nil
	})
}

// SupersededBy is the story a story was superseded by through SupersedeStory;
// empty when it was not.
func (f *FakeTracker) SupersededBy(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stories[id]; ok {
		if with, ok := strings.CutPrefix(s.closeReason, "Superseded by "); ok {
			return with
		}
	}
	return ""
}

// HoldStory implements application.WorkTracker.
func (f *FakeTracker) HoldStory(_ context.Context, id string) error {
	return f.write(id, func(s *fakeStory) error {
		s.detail.Status = StatusDeferred
		return nil
	})
}

// ShowEpics implements application.WorkTracker: ShowEpic for each id, in
// order. The fake holds nothing that costs more calls to read together, so it
// simply asks ShowEpic once per id; it counts the one call to ShowEpics
// itself, so a test can say a caller asked for a batch of epics in one
// tracker call rather than one per epic.
func (f *FakeTracker) ShowEpics(ctx context.Context, ids []string) ([]application.EpicDetail, error) {
	f.mu.Lock()
	f.showEpicsCalls++
	f.mu.Unlock()
	out := make([]application.EpicDetail, 0, len(ids))
	for _, id := range ids {
		epic, err := f.ShowEpic(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, epic)
	}
	return out, nil
}

// ShowEpicsCalls reports how many times ShowEpics was called, so that a test
// can say several epics were read in one batch rather than one call each.
func (f *FakeTracker) ShowEpicsCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.showEpicsCalls
}

// InProgressReads reports how many times the in-progress list was read, by
// whichever of RunningStories, RunningElsewhere and RunningEverywhere, so that
// a test can say a dispatch tick read it once.
func (f *FakeTracker) InProgressReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inProgressReads
}

// StoriesCommentsCalls reports how many times StoriesComments was called, so
// that a test can say several stories' comments were read in one batch
// rather than one call each.
func (f *FakeTracker) StoriesCommentsCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.storiesCommentsCalls
}

// LiveEpics implements application.WorkTracker: the epics added (AddEpic or
// AddChildEpic) or created (CreateEpic), in that order, narrowed to the ones
// open or in progress. An epic never described (DescribeEpic) is open, like
// ShowEpic's own default.
func (f *FakeTracker) LiveEpics(_ context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var live []string
	for _, id := range f.epics {
		status := StatusOpen
		if says, described := f.epicSays[id]; described && says.status != "" {
			status = says.status
		}
		if strings.EqualFold(status, StatusOpen) || strings.EqualFold(status, StatusInProgress) {
			live = append(live, id)
		}
	}
	return live, nil
}

// ClosedEpicLandings implements application.ClosedEpicLandings: the stories
// added under an epic that is closed (described closed, or a child epic whose
// story is closed), not epics themselves, closed at since or later, in the
// order added.
func (f *FakeTracker) ClosedEpicLandings(_ context.Context, since time.Time) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	closedEpic := func(id string) bool {
		if says, described := f.epicSays[id]; described {
			return strings.EqualFold(says.status, StatusClosed)
		}
		if s, filed := f.stories[id]; filed && s.detail.IsEpic {
			return s.detail.Status == StatusClosed
		}
		return false
	}
	var out []application.StoryDetail
	for _, id := range f.order {
		d := f.stories[id].detail
		if d.IsEpic || d.EpicID == "" || d.Status != StatusClosed || d.ClosedAt.IsZero() || d.ClosedAt.Before(since) || !closedEpic(d.EpicID) {
			continue
		}
		d.Needs = nil
		d.CommentCount = len(f.stories[id].comments)
		out = append(out, d)
	}
	return out, nil
}

// LoneStories implements application.LoneStories: the stories added under no
// epic that are not epics and carry a rig in their own Path, in the order
// added. Mail and every step of a molecule carry none, or hang from a root.
// An open hitl:todo bead is one too, under any parent.
func (f *FakeTracker) LoneStories(_ context.Context) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var lone []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.IsEpic || !application.IsLoneStory(s.detail, s.detail.EpicID, s.detail.Story.Overrides.Rig) {
			continue
		}
		detail := s.detail
		detail.Needs = nil
		for _, need := range s.needs {
			if blocker, filed := f.stories[need]; !filed || blocker.detail.Status != StatusClosed {
				detail.Needs = append(detail.Needs, need)
			}
		}
		detail.CommentCount = len(s.comments)
		lone = append(lone, detail)
	}
	return lone, nil
}

// StoriesSince implements application.TesterStories: every story the fake
// holds, epics and formula steps left out, filed, changed or closed at since or
// later, in the order they arrived. A story with none of those times set is
// listed.
func (f *FakeTracker) StoriesSince(_ context.Context, since time.Time) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("StoriesSince")
	if f.Err != nil {
		return nil, f.Err
	}
	var touched []application.StoryDetail
	for _, id := range f.order {
		d := f.stories[id].detail
		if d.IsEpic || application.IsPouredID(id) {
			continue
		}
		times := []time.Time{d.Created, d.Updated, d.ClosedAt}
		known, recent := false, false
		for _, at := range times {
			known = known || !at.IsZero()
			recent = recent || (!at.IsZero() && !at.Before(since))
		}
		if !known || recent {
			d.CommentCount = len(f.stories[id].comments)
			if d.Status == StatusClosed && d.CloseReason == "" {
				d.CloseReason = f.stories[id].closeReason
			}
			// Every blocker, a closed one too, as the real listing's edges say.
			d.Needs = append([]string(nil), f.stories[id].needs...)
			touched = append(touched, d)
		}
	}
	return touched, nil
}

// UnfinishedStories implements application.FoldWriter: every story the fake
// holds that is not closed, epics and formula steps left out, in the order they
// arrived, each with every blocker, a closed one too.
func (f *FakeTracker) UnfinishedStories(_ context.Context) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("UnfinishedStories")
	if f.Err != nil {
		return nil, f.Err
	}
	var unfinished []application.StoryDetail
	for _, id := range f.order {
		d := f.stories[id].detail
		if d.IsEpic || application.IsPouredID(id) || d.Status == StatusClosed {
			continue
		}
		d.CommentCount = len(f.stories[id].comments)
		d.Needs = append([]string(nil), f.stories[id].needs...)
		unfinished = append(unfinished, d)
	}
	return unfinished, nil
}

// AddFormula installs a formula in the fake, with the steps pouring it makes.
func (f *FakeTracker) AddFormula(name string, steps ...application.FormulaStep) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.formulas[name] = append([]application.FormulaStep(nil), steps...)
}

// FormulaStepTitles implements application.FormulaTitles: the titles of the
// steps of an installed formula, as they were given to AddFormula.
func (f *FakeTracker) FormulaStepTitles(_ context.Context, formula string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	steps, installed := f.formulas[formula]
	if !installed {
		return nil, fmt.Errorf("no formula %q is installed", formula)
	}
	titles := make([]string, 0, len(steps))
	for _, step := range steps {
		titles = append(titles, step.Title)
	}
	return titles, nil
}

// Formulas implements application.WorkTracker.
func (f *FakeTracker) Formulas(_ context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	names := make([]string, 0, len(f.formulas))
	for name := range f.formulas {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// PourFormula implements application.WorkTracker. The step beads are named
// after the molecule they belong to, as beads' own are, so that a test can tell
// two pourings of one formula apart.
func (f *FakeTracker) PourFormula(_ context.Context, formula, storyID, title string, bug bool) (application.Molecule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "PourFormula")
	if f.Err != nil {
		return application.Molecule{}, f.Err
	}
	if err := f.failing["PourFormula"]; err != nil {
		return application.Molecule{}, err
	}
	if len(f.pourFaults) > 0 {
		var err error
		err, f.pourFaults = f.pourFaults[0], f.pourFaults[1:]
		return application.Molecule{}, err
	}
	steps, installed := f.formulas[formula]
	if !installed {
		return application.Molecule{}, fmt.Errorf("no formula %q is installed", formula)
	}

	root := fmt.Sprintf("f-mol-%d", len(f.molecules)+1)
	poured := application.Molecule{Formula: formula, RootID: root}
	for i, step := range steps {
		poured.Steps = append(poured.Steps, application.FormulaStep{
			ID:          fmt.Sprintf("%s.%d", root, i+1),
			Title:       strings.NewReplacer("{{story}}", storyID, "{{title}}", title).Replace(step.Title),
			Description: strings.NewReplacer("{{story}}", storyID, "{{title}}", title).Replace(step.Description),
		})
		// bd's own limit, so that a pour that would be refused is refused here too.
		if n := len(poured.Steps[i].Title); n > domain.MaxTitleLength {
			return application.Molecule{}, &application.PourRefused{Formula: formula, Story: storyID,
				Reason: fmt.Sprintf("title must be %d characters or less (got %d)", domain.MaxTitleLength, n)}
		}
	}
	f.molecules = append(f.molecules, poured)
	f.poured[storyID] = root
	f.pouredBugs[storyID] = bug
	return poured, nil
}

// PouredAsBug reports whether the molecule poured for a story was poured as a
// bug's.
func (f *FakeTracker) PouredAsBug(storyID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pouredBugs[storyID]
}

// Poured reports the molecule poured for a story, and whether one was.
func (f *FakeTracker) Poured(storyID string) (application.Molecule, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	root, ok := f.poured[storyID]
	if !ok {
		return application.Molecule{}, false
	}
	for _, molecule := range f.molecules {
		if molecule.RootID == root {
			return molecule, true
		}
	}
	return application.Molecule{}, false
}

// Molecules reports how many formulas have been poured, so that a test can say
// that nothing was.
func (f *FakeTracker) Molecules() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.molecules)
}

// Asked reports the dispatch-facing calls the fake was made, in order: Sync,
// RunningStories, ReadyForHost, WorkInHand, ClaimStory, ReleaseClaim,
// OpenMolecule, PourFormula, SetStoryState and GC. It is how a test says what was done before
// what.
func (f *FakeTracker) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

// ReadyForHost implements application.WorkTracker. Unlike ReadyWithLabel and
// BlockedForHost it does not narrow to what is unblocked: bd's own ready set
// is what decides that in the real tracker, and what it decides is not always
// caught up with a dependency filed moments before (mw-gq6.93) — so a story is
// offered here open, unassigned and pathed to the host, whatever it still
// waits on, with every one of its needs carried on it for Dispatch's own guard
// to read back and judge for itself. A story pathed to domain.HostAuto is
// offered to every host.
func (f *FakeTracker) ReadyForHost(_ context.Context, host string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "ReadyForHost")
	if f.Err != nil {
		return nil, f.Err
	}
	if host == "" {
		return nil, fmt.Errorf("which host are the ready stories for?")
	}
	var ready []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		switch {
		case s.detail.Status != StatusOpen,
			s.detail.Assignee != "",
			s.detail.Merged().Host != host && s.detail.Merged().Host != domain.HostAuto:
			continue
		}
		detail := s.detail
		detail.Needs = append([]string(nil), s.needs...)
		detail.CommentCount = len(s.comments) // bd ready carries it, as bd show does
		detail.Children = f.openChildren(id)  // and the gateway counts the children not closed
		ready = append(ready, detail)
	}
	return ready, nil
}

// RunningStories implements application.WorkTracker.
func (f *FakeTracker) RunningStories(_ context.Context, host string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "RunningStories")
	f.inProgressReads++
	if f.Err != nil {
		return nil, f.Err
	}
	var running []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.Status == StatusInProgress && s.detail.Merged().Host == host {
			running = append(running, s.detail)
		}
	}
	return running, nil
}

// RunningElsewhere implements application.WorkTracker.
func (f *FakeTracker) RunningElsewhere(_ context.Context, host string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "RunningElsewhere")
	f.inProgressReads++
	if f.Err != nil {
		return nil, f.Err
	}
	var running []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.Status == StatusInProgress && s.detail.ClaimedAwayFrom(host) != "" {
			running = append(running, s.detail)
		}
	}
	return running, nil
}

// RunningEverywhere implements application.RunningEverywhere: RunningStories and
// RunningElsewhere in one read of the in-progress list, which is how the call is
// recorded.
func (f *FakeTracker) RunningEverywhere(_ context.Context, host string) (here, away []application.StoryDetail, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "RunningStories")
	f.inProgressReads++
	if f.Err != nil {
		return nil, nil, f.Err
	}
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.Status != StatusInProgress {
			continue
		}
		switch {
		case s.detail.Merged().Host == host:
			here = append(here, s.detail)
		case s.detail.ClaimedAwayFrom(host) != "":
			away = append(away, s.detail)
		}
	}
	return here, away, nil
}

// LiveClaims implements application.LiveClaims: the open and held stories
// pathed to host that hold a live claim lease. It is no read of the in-progress
// list and is not recorded as one.
func (f *FakeTracker) LiveClaims(_ context.Context, host string, now time.Time) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var others []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if !s.detail.IsEpic && s.detail.Merged().Host == host && (s.detail.Status == StatusOpen || s.detail.Status == StatusDeferred) {
			others = append(others, s.detail)
		}
	}
	return application.LiveOpenClaims(now, others), nil
}

// HeldStories implements application.HeldStories: the held stories that are no
// epic and not iced.
func (f *FakeTracker) HeldStories(_ context.Context) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var held []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if !s.detail.IsEpic && s.detail.Status == StatusDeferred && !s.detail.Iced() {
			held = append(held, s.detail)
		}
	}
	return held, nil
}

// HeldWithLabel implements application.HeldWithLabel: the held stories that
// carry the label and are no epic, in the order filed.
func (f *FakeTracker) HeldWithLabel(_ context.Context, label string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "HeldWithLabel")
	if f.Err != nil {
		return nil, f.Err
	}
	if label == "" {
		return nil, fmt.Errorf("which label are the held beads carrying?")
	}
	var held []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if !s.detail.IsEpic && s.detail.Status == StatusDeferred && carries(s.detail.Labels, label) {
			detail := s.detail
			detail.CommentCount = len(s.comments)
			held = append(held, detail)
		}
	}
	return held, nil
}

// BlockedForHost implements application.WorkTracker.
func (f *FakeTracker) BlockedForHost(_ context.Context, host string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	if host == "" {
		return nil, fmt.Errorf("which host are the blocked stories for?")
	}
	var blocked []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		switch {
		case s.detail.Status != StatusOpen,
			s.detail.Assignee != "",
			s.detail.Merged().Host != host,
			!f.waiting(s):
			continue
		}
		detail := s.detail
		// Only what it is still waiting for: a story it waits on that is
		// already finished is no longer a wait, which is what the real tracker
		// says too when it is asked about one story at a time.
		for _, need := range s.needs {
			if blocker, filed := f.stories[need]; !filed || blocker.detail.Status != StatusClosed {
				detail.Needs = append(detail.Needs, need)
			}
		}
		blocked = append(blocked, detail)
	}
	return blocked, nil
}

// ReadyWithLabel implements application.WorkTracker: open, unblocked and
// carrying the label, whatever host — or none — the Path names.
func (f *FakeTracker) ReadyWithLabel(_ context.Context, label string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "ReadyWithLabel")
	if f.Err != nil {
		return nil, f.Err
	}
	if label == "" {
		return nil, fmt.Errorf("which label are the ready stories carrying?")
	}
	var ready []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.Status != StatusOpen || f.waiting(s) || !carries(s.detail.Labels, label) {
			continue
		}
		detail := s.detail
		detail.CommentCount = len(s.comments) // bd ready carries it, as bd show does
		ready = append(ready, detail)
	}
	return ready, nil
}

// ClosedWithLabel implements application.ClosedTodoCards: every story the
// fake holds that carries label and was closed at since or later (by the time
// SetClosedAt gave it), in the order filed. An epic is not listed.
func (f *FakeTracker) ClosedWithLabel(_ context.Context, label string, since time.Time) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "ClosedWithLabel")
	if f.Err != nil {
		return nil, f.Err
	}
	var closed []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.IsEpic || s.detail.Status != StatusClosed || !carries(s.detail.Labels, label) || s.detail.ClosedAt.Before(since) {
			continue
		}
		closed = append(closed, s.detail)
	}
	return closed, nil
}

// IcedBeads implements application.IcedBeads: every held story the fake holds
// that carries the icebox label, in the order filed. An epic is not listed.
func (f *FakeTracker) IcedBeads(_ context.Context) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "IcedBeads")
	if f.Err != nil {
		return nil, f.Err
	}
	var iced []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		if s.detail.IsEpic || s.detail.Status != StatusDeferred || !carries(s.detail.Labels, application.LabelIcebox) {
			continue
		}
		iced = append(iced, s.detail)
	}
	return iced, nil
}

// carries reports whether a story's labels include the one asked for.
func carries(labels []string, label string) bool {
	for _, have := range labels {
		if strings.EqualFold(strings.TrimSpace(have), label) {
			return true
		}
	}
	return false
}

// WorkInHand implements application.WorkTracker: every story ready to be taken
// or claimed and unfinished, whatever host — or none — its Path names.
func (f *FakeTracker) WorkInHand(_ context.Context) (application.WorkInHand, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "WorkInHand")
	if f.Err != nil {
		return application.WorkInHand{}, f.Err
	}
	var work application.WorkInHand
	for _, id := range f.order {
		s := f.stories[id]
		detail := s.detail
		detail.CommentCount = len(s.comments) // bd list carries it
		switch {
		case s.detail.Status == StatusInProgress:
			work.Running = append(work.Running, detail)
		case s.detail.Status == StatusOpen && s.detail.Assignee == "" && !f.waiting(s):
			detail.Children = f.openChildren(id) // what is ready carries its children, as the gateway's does
			work.Ready = append(work.Ready, detail)
		case s.detail.Status == StatusOpen && application.ClaimHost(s.detail.Assignee) != "":
			work.OpenClaimed = append(work.OpenClaimed, detail)
		case s.detail.Status == StatusDeferred && !s.detail.IsEpic:
			work.Held = append(work.Held, detail)
		}
	}
	return work, nil
}

// SetStoryState implements application.WorkTracker.
func (f *FakeTracker) SetStoryState(_ context.Context, id, dimension, value, reason string) error {
	f.note("SetStoryState")
	if dimension == "" {
		return fmt.Errorf("a state needs a dimension")
	}
	f.mu.Lock()
	failing := f.failing["SetStoryState"]
	f.mu.Unlock()
	if failing != nil {
		return failing
	}
	return f.write(id, func(s *fakeStory) error {
		if s.states == nil {
			s.states = map[string]string{}
		}
		s.states[dimension] = value
		// A state is kept as a label, dimension:value (and a dated line in the
		// story's notes, which the fake does not hold), and a new value replaces
		// the dimension's old one.
		kept := s.detail.Labels[:0:0]
		for _, label := range s.detail.Labels {
			if !strings.HasPrefix(label, dimension+":") {
				kept = append(kept, label)
			}
		}
		s.detail.Labels = append(kept, dimension+":"+value)
		if s.reasons == nil {
			s.reasons = map[string]string{}
		}
		s.reasons[dimension] = reason
		return nil
	})
}

// StateReason reports why one dimension of a story's operational state was last
// set, or "" when it never was.
func (f *FakeTracker) StateReason(id, dimension string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stories[id]; ok {
		return s.reasons[dimension]
	}
	return ""
}

// State reports one dimension of a story's operational state, or "" when it has
// never been set.
func (f *FakeTracker) State(id, dimension string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stories[id]; ok {
		return s.states[dimension]
	}
	return ""
}

// note records one dispatch-facing call under the lock.
func (f *FakeTracker) note(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, call)
}

// ReadyStories lists an epic's stories that are ready on a host. It is the fake's
// alone: the gateway's bd ready --parent timed out and had no caller (mw-gq6.1343).
func (f *FakeTracker) ReadyStories(_ context.Context, epicID, host string) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var ready []application.StoryDetail
	for _, id := range f.order {
		s := f.stories[id]
		switch {
		case s.detail.EpicID != epicID,
			s.detail.Status != StatusOpen,
			s.detail.Assignee != "",
			s.detail.Merged().Host != host,
			f.waiting(s):
			continue
		}
		ready = append(ready, s.detail)
	}
	return ready, nil
}

// ClaimStory implements application.WorkTracker.
func (f *FakeTracker) ClaimStory(_ context.Context, id string) error {
	f.note("ClaimStory")
	return f.write(id, func(s *fakeStory) error {
		if s.detail.Assignee != "" && s.detail.Assignee != f.me() {
			return &application.ClaimHeldError{ID: id, Holder: s.detail.Assignee}
		}
		s.detail.Assignee = f.me()
		s.detail.Status = StatusInProgress
		s.detail.LeaseExpires = f.now().Add(LeaseTTL)
		// A run state an earlier attempt left on the story is not this claim's:
		// it would read as the claim being refused before anything started.
		s.clearRunState()
		return nil
	})
}

// ClearRunState implements application.WorkTracker: the run state and every
// run:* label off the story, as ClaimStory leaves it.
func (f *FakeTracker) ClearRunState(_ context.Context, id string) error {
	f.note("ClearRunState")
	return f.write(id, func(s *fakeStory) error {
		s.clearRunState()
		return nil
	})
}

func (s *fakeStory) clearRunState() {
	delete(s.states, application.RunState)
	delete(s.reasons, application.RunState)
	kept := s.detail.Labels[:0:0]
	for _, label := range s.detail.Labels {
		if !strings.HasPrefix(label, application.RunState+":") {
			kept = append(kept, label)
		}
	}
	s.detail.Labels = kept
}

// SetStoryMetadata implements application.WorkTracker.
func (f *FakeTracker) SetStoryMetadata(_ context.Context, id string, fields map[string]string) error {
	return f.write(id, func(s *fakeStory) error {
		for k, v := range fields {
			s.metadata[k] = v
			// The molecule a story carries is read back off the story, as beads
			// reads it off the bead's metadata.
			if k == application.MoleculeField {
				s.detail.Molecule.RootID = v
			}
			// So are the attempts, and the mark that the Mayor was told of them.
			if k == application.AttemptsField {
				s.detail.Attempts, _ = strconv.Atoi(v)
			}
			if k == application.AttemptsRefundedField {
				s.detail.AttemptsRefunded, _ = strconv.Atoi(v)
			}
			if k == application.RebaseSendsField {
				s.detail.RebaseSends, _ = strconv.Atoi(v)
			}
			if k == application.RebaseBaseField {
				s.detail.RebaseBase = v
			}
			if k == application.FilesChangedField {
				s.detail.FilesChanged = domain.FileList(v)
			}
			if k == application.BatchConflictsField {
				s.detail.BatchConflicts, _ = strconv.Atoi(v)
			}
			if k == application.ConflictFilesField {
				s.detail.ConflictFiles = domain.FileList(v)
			}
			if k == application.SmokeExamplesField {
				s.detail.SmokeExamples = application.ParseSmokeExamples(v)
			}
			switch k {
			case application.LandedMailedField:
				s.detail.LandedMailed, _ = strconv.Atoi(v)
			case application.CauseField:
				s.detail.Cause = v
			case application.CauseWhyField:
				s.detail.CauseWhy = v
			case application.CauseFixField:
				s.detail.CauseFix = v
			case application.AttemptCausesField:
				s.detail.AttemptCauses = application.ParseAttemptCauses(v)
			case application.RefusalCausesField:
				s.detail.RefusalCauses = application.ParseAttemptCauses(v)
			case application.TodoRankField:
				s.detail.TodoRank = v
			case application.TodoDueField:
				s.detail.TodoDue = v
			case application.TodoImportantField:
				s.detail.TodoImportant = v == "true"
			case application.TodoSizeField:
				s.detail.TodoSize = v
			case application.TodoThenField:
				s.detail.TodoThen = v
			case application.TodoRowField:
				s.detail.TodoRow = v
			case application.TodoRowWhyField:
				s.detail.TodoRowWhy = v
			case application.TodoSlippedField:
				s.detail.TodoSlipped = v
			case application.TodoSlippedToldField:
				s.detail.TodoSlippedTold = v
			case application.TodoRemindedField:
				s.detail.TodoReminded = v
			}
			if k == application.AcceptanceAtClaimField {
				s.detail.AcceptanceAtClaim = v
			}
			if k == application.ClaimedAtField {
				s.detail.ClaimedAt, _ = time.Parse(time.RFC3339, v)
			}
			if k == application.SentBackAtField {
				s.detail.SentBackAt, _ = time.Parse(time.RFC3339, v)
			}
			if k == application.QueuedAtField {
				s.detail.QueuedAt, _ = time.Parse(time.RFC3339, v)
			}
			if k == application.ClosingOutField {
				s.detail.ClosingOut, _ = application.ParseClosingOut(v)
			}
			if k == application.AttemptsExhaustedField {
				s.detail.Exhausted = v != ""
			}
			// Path fields are metadata: keep the story's overrides in step.
			_ = s.detail.Story.Overrides.Set(k, v)
		}
		return nil
	})
}

// StoryState implements application.WorkTracker.
func (f *FakeTracker) StoryState(_ context.Context, id, dimension string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("StoryState")
	if f.Err != nil {
		return "", f.Err
	}
	if s, ok := f.stories[id]; ok {
		return s.states[dimension], nil
	}
	return "", fmt.Errorf("no story %q", id)
}

// MainRedHolds implements application.MainRedHoldReader: the stories not closed
// that carry a mainred state other than fixed, with the rig their path names.
func (f *FakeTracker) MainRedHolds(_ context.Context) ([]application.MainRedHold, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("MainRedHolds")
	if f.Err != nil {
		return nil, f.Err
	}
	var holds []application.MainRedHold
	for _, id := range f.order {
		s := f.stories[id]
		wait := s.states[application.MainRedState]
		if wait == "" || wait == application.MainRedFixed || s.detail.Status == StatusClosed {
			continue
		}
		path, _ := s.detail.Path()
		holds = append(holds, application.MainRedHold{ID: id, Rig: path.Rig, Wait: wait})
	}
	return holds, nil
}

// StoriesState implements application.StoriesState: StoryState for several
// stories in one read.
func (f *FakeTracker) StoriesState(_ context.Context, ids []string, dimension string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("StoriesState")
	if f.Err != nil {
		return nil, f.Err
	}
	if f.batchErr != nil {
		return nil, f.batchErr
	}
	states := make(map[string]string, len(ids))
	for _, id := range ids {
		s, ok := f.stories[id]
		if !ok {
			return nil, fmt.Errorf("no story %q", id)
		}
		states[id] = s.states[dimension]
	}
	return states, nil
}

// FailBatches makes the reads of several stories together, StoriesState and
// OpenMolecules, fail with err, and leaves the reads of one story alone. A nil
// err lets them work again.
func (f *FakeTracker) FailBatches(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchErr = err
}

// Reads is how many times the method was called, by the name it bears
// (StoryState, StoriesState, StoryComments, StoriesComments, OpenMolecule,
// OpenMolecules). StoriesComments does not add to StoryComments.
func (f *FakeTracker) Reads(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[method]
}

// count adds a call to Reads; the lock is held by the caller.
func (f *FakeTracker) count(method string) {
	if f.reads == nil {
		f.reads = map[string]int{}
	}
	f.reads[method]++
}

// CloseStep closes one step of a poured molecule, as a session does as it works
// its formula.
func (f *FakeTracker) CloseStep(stepID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closedSteps == nil {
		f.closedSteps = map[string]bool{}
	}
	f.closedSteps[stepID] = true
}

// FailOn makes one method, named as Asked names it, fail with err instead of
// doing its work, and leaves every other method alone. A nil err lets it work
// again. Only OpenMolecule, PourFormula, SetStoryState, TakeOverClaim and AddBlocker look at it so far.
func (f *FakeTracker) FailOn(method string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failing == nil {
		f.failing = map[string]error{}
	}
	if err == nil {
		delete(f.failing, method)
		return
	}
	f.failing[method] = err
}

// FailPours makes the next pours, one error each in order, fail before the ones
// after them work again, as a database that answers slowly and then answers.
func (f *FakeTracker) FailPours(errs ...error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pourFaults = append(f.pourFaults, errs...)
}

// ReleaseFault is one way a give-back goes wrong: it fails with Err, or, with
// no Err, reports success and changes nothing — a lost write.
type ReleaseFault struct{ Err error }

// FailReleases makes the next give-backs, one fault each in order, go wrong
// before the ones after them work again.
func (f *FakeTracker) FailReleases(faults ...ReleaseFault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releaseFaults = append(f.releaseFaults, faults...)
}

// CloseMolecule closes the root bead of a poured molecule, as whoever finishes
// with a story does. Its steps are left as they were.
func (f *FakeTracker) CloseMolecule(rootID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closedRoots == nil {
		f.closedRoots = map[string]bool{}
	}
	f.closedRoots[rootID] = true
}

// OpenMolecule implements application.WorkTracker.
func (f *FakeTracker) OpenMolecule(_ context.Context, rootID string) (application.Molecule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "OpenMolecule")
	f.count("OpenMolecule")
	return f.openMolecule(rootID)
}

// OpenMolecules implements application.OpenMolecules: OpenMolecule for several
// roots in one read. One that fails for a root fails them all, as the batch of
// a real tracker does.
func (f *FakeTracker) OpenMolecules(_ context.Context, rootIDs []string) (map[string]application.Molecule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("OpenMolecules")
	if f.batchErr != nil {
		return nil, f.batchErr
	}
	open := make(map[string]application.Molecule, len(rootIDs))
	for _, rootID := range rootIDs {
		molecule, err := f.openMolecule(rootID)
		if err != nil {
			return nil, err
		}
		open[rootID] = molecule
	}
	return open, nil
}

// openMolecule is OpenMolecule with the lock held by the caller.
func (f *FakeTracker) openMolecule(rootID string) (application.Molecule, error) {
	if f.Err != nil {
		return application.Molecule{}, f.Err
	}
	if err := f.failing["OpenMolecule"]; err != nil {
		return application.Molecule{}, err
	}
	for _, molecule := range f.molecules {
		if molecule.RootID != rootID || f.closedRoots[rootID] {
			continue
		}
		open := application.Molecule{RootID: rootID}
		for _, step := range molecule.Steps {
			if !f.closedSteps[step.ID] {
				open.Steps = append(open.Steps, step)
			}
		}
		return open, nil
	}
	return application.Molecule{}, nil
}

// closeFormulaBead closes a step or a root of a poured molecule with a reason,
// the lock held by the caller, and says whether id named one.
func (f *FakeTracker) closeFormulaBead(id, reason string) bool {
	for _, molecule := range f.molecules {
		step := false
		for _, each := range molecule.Steps {
			step = step || each.ID == id
		}
		if !step && molecule.RootID != id {
			continue
		}
		if f.closedSteps == nil {
			f.closedSteps = map[string]bool{}
		}
		if f.closedRoots == nil {
			f.closedRoots = map[string]bool{}
		}
		if f.formulaShut == nil {
			f.formulaShut = map[string]string{}
		}
		if step {
			f.closedSteps[id] = true
		} else {
			f.closedRoots[id] = true
		}
		f.formulaShut[id] = reason
		f.writes++
		return true
	}
	return false
}

// OpenFormulas implements application.TidyFormulas: every poured molecule with
// a step or its root still open, its story read from its steps' titles as the
// beads adapter reads it, and the story not closed that records it, if any.
func (f *FakeTracker) OpenFormulas(_ context.Context) ([]application.PouredFormula, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var open []application.PouredFormula
	for _, molecule := range f.molecules {
		poured := application.PouredFormula{Root: molecule.RootID, RootOpen: !f.closedRoots[molecule.RootID]}
		for _, step := range molecule.Steps {
			if !f.closedSteps[step.ID] {
				poured.Steps = append(poured.Steps, step.ID)
			}
			if poured.Story == "" {
				poured.Story = application.FormulaStoryOf(step.Title)
			}
		}
		if !poured.RootOpen && len(poured.Steps) == 0 {
			continue
		}
		for _, id := range f.order {
			if s := f.stories[id]; s.detail.Molecule.RootID == molecule.RootID && s.detail.Status != StatusClosed {
				poured.LiveStory = id
			}
		}
		open = append(open, poured)
	}
	return open, nil
}

// CloseFormulaBead implements application.TidyFormulas: it closes a step or a
// root of a poured molecule, and refuses any other id.
func (f *FakeTracker) CloseFormulaBead(_ context.Context, id, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if !f.closeFormulaBead(id, reason) {
		return fmt.Errorf("%s is not a bead of a poured formula, so it was not closed", id)
	}
	return nil
}

// OpenSteps implements application.WorkTracker.
func (f *FakeTracker) OpenSteps(_ context.Context, moleculeID string) ([]application.FormulaStep, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var open []application.FormulaStep
	for _, molecule := range f.molecules {
		if molecule.RootID != moleculeID {
			continue
		}
		for _, step := range molecule.Steps {
			if !f.closedSteps[step.ID] {
				open = append(open, step)
			}
		}
	}
	return open, nil
}

// CommentOnStory implements application.WorkTracker. An id that names a story
// is written there, as always; an id that names an epic with no story entry
// of its own — one filed with AddEpic and never also added as a story — is
// written to the epic's own comments (StoryComments already reads these
// back), so a question or an answer can land on an epic bead directly.
func (f *FakeTracker) CommentOnStory(_ context.Context, id, text string) error {
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory {
		if _, isEpic := f.defaults[id]; isEpic {
			f.epicSaid[id] = append(f.epicSaid[id], text)
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		s.comments = append(s.comments, text)
		s.commentTimes = append(s.commentTimes, time.Time{})
		return nil
	})
}

// CommentOnStoryAt is CommentOnStory with an explicit time, for a fixture that
// needs a comment's own timestamp back — a snapshot's newest three, for
// instance.
func (f *FakeTracker) CommentOnStoryAt(id, text string, at time.Time) error {
	f.mu.Lock()
	if _, isStory := f.stories[id]; !isStory {
		if _, isEpic := f.defaults[id]; isEpic {
			for len(f.epicSaidAt[id]) < len(f.epicSaid[id]) {
				f.epicSaidAt[id] = append(f.epicSaidAt[id], time.Time{})
			}
			f.epicSaid[id] = append(f.epicSaid[id], text)
			f.epicSaidAt[id] = append(f.epicSaidAt[id], at)
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		s.comments = append(s.comments, text)
		s.commentTimes = append(s.commentTimes, at)
		return nil
	})
}

// RefuseToClose makes CloseStory turn a story down, saying why — the way beads
// turns down a close by an actor that is not the story's assignee. An empty why
// lets closes through again, so that a test can walk a story from a close that
// was refused to the run that closes it.
func (f *FakeTracker) RefuseToClose(id, why string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refused == nil {
		f.refused = map[string]string{}
	}
	if why == "" {
		delete(f.refused, id)
		return
	}
	f.refused[id] = why
}

// CloseStory implements application.WorkTracker.
func (f *FakeTracker) CloseStory(_ context.Context, id, reason string) error {
	f.mu.Lock()
	// bd closes a step, and a molecule's root, the way it closes a story: by
	// its id.
	if f.Err == nil && f.closeFormulaBead(id, reason) {
		f.mu.Unlock()
		return nil
	}
	if open := f.openChildren(id); f.Err == nil && open > 0 {
		f.mu.Unlock()
		return fmt.Errorf("cannot close %s: %d open child issues", id, open)
	}
	if _, isStory := f.stories[id]; !isStory && f.Err == nil {
		if _, isEpic := f.defaults[id]; isEpic {
			// A root epic has no story entry: it reads as closed by what it says.
			says, described := f.epicSays[id]
			if !described {
				says = epicFacts{priority: application.DefaultPriority}
			}
			says.status = StatusClosed
			f.epicSays[id] = says
			f.epicShut[id] = reason
			f.writes++
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.write(id, func(s *fakeStory) error {
		if why := f.refused[id]; why != "" {
			return fmt.Errorf("%s", why)
		}
		// bd lets only the claim's holder close a story in progress, but the
		// gateway closes a claim of another mw host (mw@<host>) in one forced
		// write (mw-gq6.1954), so the fake lets that close through.
		if s.detail.Status == StatusInProgress && s.detail.Assignee != "" && s.detail.Assignee != f.me() &&
			application.ClaimHost(s.detail.Assignee) == "" {
			return &application.CloseHeldError{ID: id, Holder: s.detail.Assignee, Actor: f.me()}
		}
		s.detail.Status = StatusClosed
		s.closeReason = reason
		return nil
	})
}

// TakeOverClaim implements application.WorkTracker.
func (f *FakeTracker) TakeOverClaim(_ context.Context, id, holder string) error {
	f.note("TakeOverClaim")
	f.mu.Lock()
	failing := f.failing["TakeOverClaim"]
	f.mu.Unlock()
	if failing != nil {
		return failing
	}
	return f.write(id, func(s *fakeStory) error {
		if s.detail.Assignee != holder {
			return fmt.Errorf("taking over the claim on %s: it is held by %q, not %q", id, s.detail.Assignee, holder)
		}
		s.detail.Assignee = f.me()
		return nil
	})
}

// openChildren is how many of the stories filed under epic id are not closed,
// the lock held by the caller: beads will not close an epic while it has any.
func (f *FakeTracker) openChildren(id string) int {
	open := 0
	for _, s := range f.stories {
		if s.detail.EpicID == id && s.detail.Status != StatusClosed {
			open++
		}
	}
	return open
}

// StaleClaims implements application.WorkTracker.
func (f *FakeTracker) StaleClaims(_ context.Context, now time.Time) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var stale []application.StoryDetail
	for _, id := range f.order {
		if s := f.stories[id]; lapsed(s.detail, now) {
			stale = append(stale, s.detail)
		}
	}
	return stale, nil
}

// HeartbeatClaim implements application.WorkTracker.
func (f *FakeTracker) HeartbeatClaim(_ context.Context, id string) error {
	return f.write(id, func(s *fakeStory) error {
		if s.detail.Status != StatusInProgress || s.detail.Assignee != f.me() {
			return fmt.Errorf("heartbeat %s: it is %s and held by %q, not a claim of %s", id, s.detail.Status, s.detail.Assignee, f.me())
		}
		s.detail.LeaseExpires = f.now().Add(LeaseTTL)
		return nil
	})
}

// ReclaimStory implements application.WorkTracker.
// A lease that still holds is left alone and counts as no write.
func (f *FakeTracker) ReclaimStory(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return false, f.Err
	}
	s, ok := f.stories[id]
	if !ok {
		return false, fmt.Errorf("no story %q", id)
	}
	if !lapsed(s.detail, f.now()) {
		return false, nil
	}
	s.detail.Status = StatusOpen
	s.detail.Assignee = ""
	s.detail.LeaseExpires = time.Time{}
	f.writes++
	return true, nil
}

// lapsed reports whether a story is claimed under a lease that had run out by
// now. A claim with no lease has not lapsed: nothing says when it would.
func lapsed(detail application.StoryDetail, now time.Time) bool {
	return detail.Status == StatusInProgress && !detail.LeaseExpires.IsZero() && now.After(detail.LeaseExpires)
}

// now is the fake's clock: Clock when set, the real one otherwise.
func (f *FakeTracker) now() time.Time {
	if f.Clock != nil {
		return f.Clock()
	}
	//mw:realclock the default clock, when no Now is injected: the host's time
	return time.Now()
}

// Sync implements application.TrackerSync. Nothing is synchronised: the fake
// counts the cycle and reports SyncErr, so that a use case can be walked
// through a halted sync without a database or a remote. A cycle that gets
// through publishes the notes as they stand; a halted one publishes nothing.
func (f *FakeTracker) Sync(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "Sync")
	if f.Err != nil {
		return f.Err
	}
	f.syncs++
	if f.syncErrOnce != nil {
		err := f.syncErrOnce
		f.syncErrOnce = nil
		return err
	}
	if f.SyncErr != nil {
		return f.SyncErr
	}
	f.published = make(map[string]string, len(f.notes))
	for key, value := range f.notes {
		f.published[key] = value
	}
	f.packChecks++
	return nil
}

// TakeRepackErr implements application.TrackerRepackSaid.
func (f *FakeTracker) TakeRepackErr() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.RepackErr
	f.RepackErr = nil
	return err
}

// PackChecks reports how many successful synchronisation cycles checked the
// git-remote-cache pack counts, so that a test can say every sync asks the
// question, whether or not it was also the daily GC's turn.
func (f *FakeTracker) PackChecks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.packChecks
}

// Note implements application.TrackerSync.
func (f *FakeTracker) Note(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noteReads == nil {
		f.noteReads = map[string]int{}
	}
	f.noteReads[key]++
	if f.Err != nil {
		return "", f.Err
	}
	return f.notes[key], nil
}

// SetNote implements application.TrackerSync.
func (f *FakeTracker) SetNote(_ context.Context, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if key == "" {
		return fmt.Errorf("a note needs a key")
	}
	if f.noteWrites == nil {
		f.noteWrites = map[string]int{}
	}
	f.noteWrites[key]++
	f.writes++
	f.notes[key] = value
	return nil
}

// NoteReads reports how many times Note was called for key, so that a test
// can say a note was read once per Build rather than once per candidate.
func (f *FakeTracker) NoteReads(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.noteReads[key]
}

// NoteWrites reports how many times SetNote was called for key, so that a
// test can say a note already matching what would be written was left alone.
func (f *FakeTracker) NoteWrites(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.noteWrites[key]
}

// FiledSmokeExamples implements application.GristSmokeFiled: the examples the
// open stories name in their metadata, and those of examples their title or
// description names, each with the story that names it.
func (f *FakeTracker) FiledSmokeExamples(_ context.Context, examples []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	found := map[string]string{}
	for _, id := range f.order {
		if s := f.stories[id]; s != nil && !s.detail.Closed() {
			for _, example := range s.detail.SmokeExamples {
				if _, named := found[example]; !named {
					found[example] = id
				}
			}
		}
	}
	for _, id := range f.order {
		s := f.stories[id]
		if s == nil || s.detail.Closed() || !application.FilesSmokeExample(s.detail.Type, id) {
			continue
		}
		for _, example := range examples {
			if _, named := found[example]; !named && (application.NamesSmokeExample(s.detail.Story.Title, example) || application.NamesSmokeExample(s.detail.Description, example)) {
				found[example] = id
			}
		}
	}
	return found, nil
}

// NotesWithPrefix implements application.DoctorNotes.
func (f *FakeTracker) NotesWithPrefix(_ context.Context, prefix string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	found := map[string]string{}
	for key, value := range f.notes {
		if strings.HasPrefix(key, prefix) {
			found[key] = value
		}
	}
	return found, nil
}

// PublishedNote reads a note as the other host would on its next sync: as it
// stood when the last sync that got through pushed it. "" when that sync did
// not carry the key, or none has got through.
func (f *FakeTracker) PublishedNote(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.published[key]
}

// ClearNote implements application.TrackerSync.
func (f *FakeTracker) ClearNote(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if key == "" {
		return fmt.Errorf("a note needs a key")
	}
	f.writes++
	delete(f.notes, key)
	return nil
}

// SyncExits makes the next Sync halt the way a beads exit code says it did.
// Code 0 clears it.
func (f *FakeTracker) SyncExits(code int, said string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == 0 {
		f.SyncErr = nil
		return
	}
	f.SyncErr = &application.SyncHalt{Code: code, Said: said}
}

// SyncExitsOnce makes only the very next Sync call halt the way a beads exit
// code says it did; the call after that reports SyncErr (or nothing, when
// SyncErr is unset) as if the tracker had come right on its own. It is how a
// test stands in for a conflict that clears on retry, or for one that does not
// but says something different the second time.
func (f *FakeTracker) SyncExitsOnce(code int, said string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncErrOnce = &application.SyncHalt{Code: code, Said: said}
}

// Syncs reports how many synchronisation cycles were asked for, so that a test
// can say a halt was not retried.
func (f *FakeTracker) Syncs() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.syncs
}

// GC implements application.TrackerSync. Nothing is actually collected: the
// fake counts the call, so a test can say whether mw sync asked for one — and
// counts it again as a repack, since the real Gateway this stands in for
// repacks the git-remote-cache in the same call.
func (f *FakeTracker) GC(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "GC")
	if f.Err != nil {
		return f.Err
	}
	if f.GCErr != nil {
		return f.GCErr
	}
	f.gcs++
	f.repacks++
	return nil
}

// SetHistory makes HistoryCommits report commits, as if the beads database's
// history held that many.
func (f *FakeTracker) SetHistory(commits int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history = commits
}

// HistoryCommits implements application.TrackerHistory.
func (f *FakeTracker) HistoryCommits(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.HistoryErr != nil {
		return 0, f.HistoryErr
	}
	return f.history, nil
}

// SquashHistory implements application.TrackerHistory: the history is left
// one commit long, as a real squash leaves it.
func (f *FakeTracker) SquashHistory(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "SquashHistory")
	if f.SquashErr != nil {
		return f.SquashErr
	}
	f.squashes++
	f.history = 1
	return nil
}

// Squashes reports how many times the history was squashed.
func (f *FakeTracker) Squashes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.squashes
}

// GCs reports how many times GC was asked to collect, so that a test can say
// a cadence held it back.
func (f *FakeTracker) GCs() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gcs
}

// Repacked reports how many of those collections also carried the
// git-remote-cache repack, so that a test can say a due GC carries it and a
// GC held back by its cadence carries neither.
func (f *FakeTracker) Repacked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.repacks
}

// SetSize makes Size report bytes, as if the beads database were that large
// on disk.
func (f *FakeTracker) SetSize(bytes int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.size = bytes
}

// Size implements application.TrackerNotes.
func (f *FakeTracker) Size(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return 0, f.Err
	}
	return f.size, nil
}

// waiting reports whether this story still waits on another that is not
// finished. The lock is held by the caller.
func (f *FakeTracker) waiting(s *fakeStory) bool {
	for _, need := range s.needs {
		blocker, filed := f.stories[need]
		if !filed || blocker.detail.Status != StatusClosed {
			return true
		}
	}
	return false
}

// write applies a change to one story under the lock.
func (f *FakeTracker) write(id string, change func(*fakeStory) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	s, ok := f.stories[id]
	if !ok {
		return fmt.Errorf("no story %q", id)
	}
	before := beadStateOf(s)
	if err := change(s); err != nil {
		return err
	}
	f.writes++
	if f.trails == nil {
		f.trails = map[string][]string{}
	}
	trail := f.trails[id]
	if len(trail) == 0 {
		trail = append(trail, before)
	}
	if now := beadStateOf(s); now != trail[len(trail)-1] {
		trail = append(trail, now)
	}
	f.trails[id] = trail
	return nil
}

// beadStateOf is the state of the bead machine a story is in, as the event
// follower reads it: its status and its run state.
func beadStateOf(s *fakeStory) string {
	return application.BeadState(application.BeadNow{Status: s.detail.Status, Run: s.states[application.RunState]})
}

// Trail reports the states of the bead machine a story passed through as it was
// written, in order (open, claimed, running ...), the state it had before the
// first write included.
func (f *FakeTracker) Trail(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.trails[id]...)
}

// IDs reports the ids of the stories in a listing, in order — a convenience
// for tests that assert on what came back.
func IDs(details []application.StoryDetail) []string {
	ids := make([]string, 0, len(details))
	for _, d := range details {
		ids = append(ids, d.Story.ID)
	}
	return ids
}

// FakeTracker satisfies the ports the beads gateway stands behind.
var (
	_ application.WorkTracker    = (*FakeTracker)(nil)
	_ application.TrackerSync    = (*FakeTracker)(nil)
	_ application.TrackerHistory = (*FakeTracker)(nil)
	_ application.TrackerNotes   = (*FakeTracker)(nil)
	_ application.DoctorNotes    = (*FakeTracker)(nil)
)

// priorityOr is a priority a story was filed with, or the default when it was
// filed with none: zero means "unset" in a NewStory, unless it is MostUrgent (P0).
func priorityOr(priority int, mostUrgent bool) int {
	if priority == 0 && !mostUrgent {
		return application.DefaultPriority
	}
	return priority
}

// Flush implements application.TrackerFlush: the call is recorded as "Flush",
// and a FlushErr is what it fails with. A flush made while FlushClean is set
// finds nothing to commit and says so, as bd does.
func (f *FakeTracker) Flush(_ context.Context, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "Flush")
	if f.FlushErr != nil {
		return false, f.FlushErr
	}
	return !f.FlushClean, nil
}

// AutoCommit implements application.TrackerFlush: "on" unless AutoCommitIs
// says otherwise.
func (f *FakeTracker) AutoCommit(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.AutoCommitIs == "" {
		return application.AutoCommitOn, nil
	}
	return f.AutoCommitIs, nil
}

// FakeFlushLog is an in-memory application.BeadsFlushLog.
type FakeFlushLog struct {
	mu     sync.Mutex
	record application.BeadsFlushRecord
	// Err, when set, is what Last and Record fail with.
	Err error
}

// Last implements application.BeadsFlushLog.
func (l *FakeFlushLog) Last(context.Context) (application.BeadsFlushRecord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.record, l.Err
}

// Record implements application.BeadsFlushLog.
func (l *FakeFlushLog) Record(_ context.Context, record application.BeadsFlushRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Err != nil {
		return l.Err
	}
	l.record = record
	return nil
}
