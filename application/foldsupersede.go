package application

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// UnfinishedLister is the tracker narrowed to the read of the stories not
// closed, for a reader that needs no closed one: a list of every bead ever
// filed timed out on a loaded host (mw-gq6.2261, mw-gq6.2281).
type UnfinishedLister interface {
	// UnfinishedStories lists every story not closed, epics and the steps of a
	// poured formula left out, each with its epic's defaults overlaid and every
	// blocker its links name, a closed one too.
	UnfinishedStories(ctx context.Context) ([]StoryDetail, error)
}

// FoldWriter is the tracker narrowed to what mw fold supersede does: it reads
// the fold and its bugs by id and the stories not closed, moves the stories that
// wait on a folded bug to wait on the fold, and closes the bug as superseded by
// the fold. It reads no closed story but those it is given the id of: the list
// of every bead timed out on a loaded host (mw-gq6.2261).
type FoldWriter interface {
	// ShowBeads reads the beads of ids, one the tracker does not hold left out.
	// Their Needs may be narrowed to the unfinished.
	ShowBeads(ctx context.Context, ids []string) ([]StoryDetail, error)
	UnfinishedLister
	HoldStory(ctx context.Context, id string) error
	ReleaseStory(ctx context.Context, id string) error
	// AddBlocker makes blocker block blocked; the tracker refuses one that would
	// make a cycle, with an error that says so.
	AddBlocker(ctx context.Context, blocked, blocker string) error
	// RemoveBlocker takes the wait of blocked on blocker away.
	RemoveBlocker(ctx context.Context, blocked, blocker string) error
	// SupersedeStory closes id as superseded by with.
	SupersedeStory(ctx context.Context, id, with string) error
}

// RequestMover moves the request linked to a bead to another bead, telling its
// sender (GristRequest is the one that does).
type RequestMover interface {
	// Linked reports whether the bead is linked to a request this host follows.
	Linked(ctx context.Context, bead string) (bool, error)
	// MoveRequest moves the request linked to from to to.
	MoveRequest(ctx context.Context, from, to string) error
}

// FoldSupersede is `mw fold supersede <fold>`: each bug under 'Folded bugs' in
// the fold's description is closed as superseded by the fold, after whatever
// waited on it is moved to wait on the fold. A bug that a session works, one
// already closed, and one whose id is not in the fold's acceptance criteria are
// left alone and said. With DryRun it writes nothing and prints the same plan
// (mw-gq6.606).
type FoldSupersede struct {
	Tracker FoldWriter
	// Requests moves a folded bug's linked request to the fold; nil moves none.
	Requests RequestMover
	Fold     string
	DryRun   bool
	Out      io.Writer
	// Pause waits between the tries of a wait the tracker could not write for a
	// passing fault; nil waits for real.
	Pause func(context.Context, time.Duration) error
	// Now reads the clock a running batch's mark is judged live by (mw-gq6.2036);
	// nil is the real clock.
	Now func() time.Time
}

func (f FoldSupersede) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

// FoldSupersedeBug is what became of one folded bug.
type FoldSupersedeBug struct {
	ID string `json:"id"`
	// Outcome is superseded, in progress, already closed, not in the acceptance
	// criteria or not found.
	Outcome string `json:"outcome"`
	// Moved is the stories now waiting on the fold in its place; LeftOut the
	// ones whose edge would make a cycle and was not made.
	Moved   []string `json:"moved,omitempty"`
	LeftOut []string `json:"left_out,omitempty"`
	// HeldByBatch is the stories a running batch holds, whose wait was not moved:
	// writing to a story the batch is landing would give it a state it does not
	// expect (mw-gq6.2036).
	HeldByBatch []string `json:"held_by_batch,omitempty"`
	// RequestMoved is true when the bug's linked request moved to the fold
	// (would, in a dry run); RequestLeft says why one stayed on the bug.
	RequestMoved bool   `json:"request_moved,omitempty"`
	RequestLeft  string `json:"request_left,omitempty"`
}

// FoldSupersedeReport is what mw fold supersede did, or would do.
type FoldSupersedeReport struct {
	Fold   string             `json:"fold"`
	DryRun bool               `json:"dry_run,omitempty"`
	Bugs   []FoldSupersedeBug `json:"bugs"`
}

const (
	foldSuperseded  = "superseded"
	foldInProgress  = "in progress"
	foldClosed      = "already closed"
	foldNotInAC     = "not in the fold's acceptance criteria"
	foldNotFound    = "not found"
	foldBugsHeading = "folded bugs"
)

// FoldListShape says what mw fold supersede reads: the refusals and the
// command's help say it in the same words (mw-gq6.1853).
const FoldListShape = "a line holding 'Folded bugs', then one bullet line per bug in the shape '• <id>: <text>' (a '-' or '*' bullet also reads), up to the first blank line after them; each id must also be named in the fold's acceptance criteria"

var (
	foldBulletID = regexp.MustCompile(`^\s*[•*-]\s*([A-Za-z0-9][A-Za-z0-9._-]*?)\s*:`)
	foldIDToken  = regexp.MustCompile(`[A-Za-z0-9]+(?:-[A-Za-z0-9]+)+(?:\.[A-Za-z0-9]+)*`)
)

// foldedBugIDs is the ids under the 'Folded bugs' heading of a fold's
// description: the bullet lines after it, up to the first blank line that
// follows them.
func foldedBugIDs(description string) []string {
	var ids []string
	inList, started := false, false
	for _, line := range strings.Split(description, "\n") {
		if !inList {
			inList = strings.Contains(strings.ToLower(line), foldBugsHeading)
			continue
		}
		if strings.TrimSpace(line) == "" {
			if started {
				break
			}
			continue
		}
		if m := foldBulletID.FindStringSubmatch(line); m != nil {
			ids = append(ids, m[1])
			started = true
		}
	}
	return ids
}

// Run reads the fold and its bugs and does, or with DryRun only says, the
// moves and the supersedes, one line per bug. It stops at the first write the
// tracker refuses, other than a cycle, and says which.
func (f FoldSupersede) Run(ctx context.Context) (FoldSupersedeReport, error) {
	report := FoldSupersedeReport{Fold: f.Fold, DryRun: f.DryRun, Bugs: []FoldSupersedeBug{}}
	if f.Tracker == nil {
		return report, fmt.Errorf("superseding the bugs of %s: there is no work tracker to read", f.Fold)
	}
	byID := map[string]StoryDetail{}
	needs := map[string][]string{}
	if err := f.showStories(ctx, []string{f.Fold}, byID, needs); err != nil {
		return report, err
	}
	fold, ok := byID[f.Fold]
	if !ok {
		return report, fmt.Errorf("superseding the bugs of %s: there is no such story; give the id of the fold, the story whose description holds the 'Folded bugs' list", f.Fold)
	}
	// A fold that landed and closed is accepted (mw-gq6.1797): the Mayor leaves a
	// folded bug held until the fold lands, so its supersede comes after the
	// close. One closed without landing is refused, and says so.
	landed := false
	if strings.ToLower(strings.TrimSpace(fold.Status)) == StatusClosed {
		if !f.foldLanded(ctx, fold) {
			return report, fmt.Errorf("superseding the bugs of %s: it is closed and not landed (its run is not recorded %s=%s); a fold closed without landing carries no work to supersede its bugs by; run this once it has landed", f.Fold, RunState, RunLanded)
		}
		landed = true
	}
	ids := foldedBugIDs(fold.Description)
	if len(ids) == 0 {
		if strings.Contains(strings.ToLower(fold.Description), foldBugsHeading) {
			return report, fmt.Errorf("superseding the bugs of %s: its description has a 'Folded bugs' line but no bullet line after it that mw can read; write %s", f.Fold, FoldListShape)
		}
		return report, fmt.Errorf("superseding the bugs of %s: its description has no 'Folded bugs' list; write %s", f.Fold, FoldListShape)
	}
	inFold := map[string]bool{}
	for _, id := range ids {
		inFold[id] = true
	}
	inAcceptance := map[string]bool{}
	for _, token := range foldIDToken.FindAllString(fold.Acceptance, -1) {
		inAcceptance[token] = true
	}
	if err := f.showStories(ctx, ids, byID, needs); err != nil {
		return report, err
	}
	stories, err := f.Tracker.UnfinishedStories(ctx)
	if err != nil {
		return report, fmt.Errorf("reading the stories not closed to supersede the bugs of %s: %w", f.Fold, err)
	}
	// The listing's Needs replace a bead's as read by id: it names the closed
	// blockers too, as a bug's wait on a fold that landed is.
	for _, d := range stories {
		byID[d.Story.ID] = d
		needs[d.Story.ID] = append([]string(nil), d.Needs...)
	}
	// the open folds other than this one, with the bugs each carries
	otherFold := map[string]string{}
	for _, d := range stories {
		if d.Story.ID == f.Fold || d.IsEpic || !strings.Contains(strings.ToLower(d.Description), foldBugsHeading) || strings.ToLower(strings.TrimSpace(d.Status)) == StatusClosed {
			continue
		}
		for _, id := range foldedBugIDs(d.Description) {
			if _, taken := otherFold[id]; !taken {
				otherFold[id] = d.Story.ID
			}
		}
	}
	if f.DryRun && f.Out != nil {
		// The plan knows no wait of a closed bead; the tracker does (mw-gq6.2282).
		fmt.Fprintf(f.Out, "dry run: nothing is written; this is the plan for %s (a cycle through a closed bead is found only by the real run)\n", f.Fold)
	}
	var failure error
	for _, id := range ids {
		bug := FoldSupersedeBug{ID: id}
		d, found := byID[id]
		switch status := strings.ToLower(strings.TrimSpace(d.Status)); {
		case !found:
			bug.Outcome = foldNotFound
		case status == StatusClosed:
			bug.Outcome = foldClosed
		case status == StatusInProgress:
			bug.Outcome = foldInProgress
		case !inAcceptance[id]:
			bug.Outcome = foldNotInAC
		default:
			bug.Outcome = foldSuperseded
		}
		if bug.Outcome == foldSuperseded {
			failure = f.supersede(ctx, &bug, byID, needs, inFold, otherFold, landed)
		}
		report.Bugs = append(report.Bugs, bug)
		f.printBug(bug, byID, failure)
		if failure != nil {
			break
		}
	}
	return report, failure
}

// showStories reads the stories of ids by id into byID and needs. An epic or a
// step of a poured formula is not a story, and is left out.
func (f FoldSupersede) showStories(ctx context.Context, ids []string, byID map[string]StoryDetail, needs map[string][]string) error {
	found, err := f.Tracker.ShowBeads(ctx, ids)
	if err != nil {
		return fmt.Errorf("reading %s to supersede the bugs of %s: %w", strings.Join(ids, ", "), f.Fold, err)
	}
	for _, d := range found {
		if d.IsEpic || IsPouredID(d.Story.ID) {
			continue
		}
		byID[d.Story.ID] = d
		needs[d.Story.ID] = append([]string(nil), d.Needs...)
	}
	return nil
}

// supersede moves what waits on the bug to wait on the fold, then closes the
// bug as superseded by it. needs is the waits as read, kept up to date as edges
// are made.
//
// A fold that landed and closed has nothing to wait on, so no wait is moved
// onto it: closing the bug frees what waited on it.
func (f FoldSupersede) supersede(ctx context.Context, bug *FoldSupersedeBug, byID map[string]StoryDetail, needs map[string][]string, inFold map[string]bool, otherFold map[string]string, foldLanded bool) error {
	var dependents []string
	for id, waits := range needs {
		if foldLanded || id == f.Fold || inFold[id] || !slices.Contains(waits, bug.ID) || strings.ToLower(strings.TrimSpace(byID[id].Status)) == StatusClosed {
			continue
		}
		dependents = append(dependents, id)
	}
	sort.Strings(dependents)
	moved := map[string]bool{}
	for _, id := range dependents {
		// a bug of another fold stays as it is: its fold waits on this one
		waiter := id
		if other, folded := otherFold[id]; folded {
			waiter = other
		}
		if moved[waiter] || slices.Contains(needs[waiter], f.Fold) {
			continue
		}
		moved[waiter] = true
		if reaches(needs, f.Fold, waiter) {
			bug.LeftOut = append(bug.LeftOut, waiter)
			continue
		}
		// A story a running batch holds is that batch's: a hold and a release
		// would open it under the batch (mw-gq6.2036), so it is left as it is.
		if _, taken := batchHolding(byID[waiter], f.now()); taken {
			bug.HeldByBatch = append(bug.HeldByBatch, waiter)
			continue
		}
		left, err := f.moveToFold(ctx, waiter, byID[waiter])
		if err != nil {
			return err
		}
		if left {
			bug.LeftOut = append(bug.LeftOut, waiter)
			continue
		}
		needs[waiter] = append(needs[waiter], f.Fold)
		bug.Moved = append(bug.Moved, waiter)
	}
	if f.Requests != nil {
		linked, err := f.Requests.Linked(ctx, bug.ID)
		switch {
		case err != nil:
			bug.RequestLeft = err.Error()
		case linked && f.DryRun:
			bug.RequestMoved = true
		case linked:
			// Not fatal: a request that cannot move stays on the bug, said.
			if err := f.Requests.MoveRequest(ctx, bug.ID, f.Fold); err != nil {
				bug.RequestLeft = err.Error()
			} else {
				bug.RequestMoved = true
			}
		}
	}
	if f.DryRun {
		return nil
	}
	if slices.Contains(needs[bug.ID], f.Fold) {
		if err := f.Tracker.RemoveBlocker(ctx, bug.ID, f.Fold); err != nil {
			return fmt.Errorf("taking %s's wait on %s away: %w", bug.ID, f.Fold, err)
		}
	}
	if err := f.Tracker.SupersedeStory(ctx, bug.ID, f.Fold); err != nil {
		return fmt.Errorf("superseding %s by %s: %w", bug.ID, f.Fold, err)
	}
	return nil
}

// moveToFold makes the fold block waiter, holding an open waiter while the edge
// is added so a dispatch cannot race the edit. It reports true, writing nothing
// wrong, when the tracker refuses the edge as a cycle. A dry run writes nothing.
func (f FoldSupersede) moveToFold(ctx context.Context, id string, d StoryDetail) (bool, error) {
	if f.DryRun {
		return false, nil
	}
	held := strings.ToLower(strings.TrimSpace(d.Status)) == StatusOpen
	if held {
		if err := f.Tracker.HoldStory(ctx, id); err != nil {
			return false, fmt.Errorf("holding %s to move its wait to %s: %w", id, f.Fold, err)
		}
	}
	// A passing fault is tried again after a pause, as mw file does (mw-gq6.1864);
	// the error kept is the last the tracker gave, whole, so that cycleRefused
	// reads all of it.
	var addErr error
	writeWaits(ctx, lastWaitError{tracker: f.Tracker, err: &addErr}, f.Pause, f.sayRetry, id, []string{f.Fold})
	if held {
		if err := f.Tracker.ReleaseStory(ctx, id); err != nil {
			return false, fmt.Errorf("releasing %s after moving its wait to %s: %w", id, f.Fold, err)
		}
	}
	if addErr != nil {
		if cycleRefused(addErr) {
			return true, nil
		}
		return false, fmt.Errorf("making %s wait on %s: %w", id, f.Fold, addErr)
	}
	return false, nil
}

// lastWaitError is the tracker narrowed to the one write writeWaits makes,
// keeping the last error that write gave.
type lastWaitError struct {
	tracker FoldWriter
	err     *error
}

func (l lastWaitError) AddBlocker(ctx context.Context, blocked, blocker string) error {
	*l.err = l.tracker.AddBlocker(ctx, blocked, blocker)
	return *l.err
}

// sayRetry tells a try again of a wait; it goes to Out, if there is one.
func (f FoldSupersede) sayRetry(format string, args ...any) {
	if f.Out != nil {
		fmt.Fprintf(f.Out, format, args...)
	}
}

func (f FoldSupersede) printBug(bug FoldSupersedeBug, details map[string]StoryDetail, failure error) {
	if f.Out == nil {
		return
	}
	verb := "superseded by"
	if f.DryRun {
		verb = "would be superseded by"
	}
	line := fmt.Sprintf("%s  %s", bug.ID, bug.Outcome)
	if bug.Outcome == foldSuperseded {
		line = fmt.Sprintf("%s  %s %s", bug.ID, verb, f.Fold)
		if failure != nil {
			line = fmt.Sprintf("%s  NOT superseded: %v", bug.ID, failure)
		}
	} else {
		line += ": left as it is"
		switch bug.Outcome {
		case foldNotInAC:
			line += fmt.Sprintf(" (name %s in the fold's acceptance criteria, with its check, to supersede it)", bug.ID)
		case foldNotFound:
			line += " (no story has this id; correct it in the 'Folded bugs' list)"
		}
	}
	if len(bug.Moved) > 0 {
		moveVerb := "moved"
		if f.DryRun {
			moveVerb = "would move"
		}
		line += fmt.Sprintf("; %s %s to wait on %s", moveVerb, strings.Join(bug.Moved, ", "), f.Fold)
	}
	if bug.RequestMoved {
		requestVerb := "request moved to"
		if f.DryRun {
			requestVerb = "request would move to"
		}
		line += fmt.Sprintf("; %s %s", requestVerb, f.Fold)
	}
	if bug.RequestLeft != "" {
		line += fmt.Sprintf("; its request stays on it: %s", bug.RequestLeft)
	}
	for _, id := range bug.HeldByBatch {
		mark, _ := batchHolding(details[id], f.now())
		line += fmt.Sprintf("; %s left as it is, it is in %s (its lease holds until %s) and its wait is not moved", id, mark.inBatchWords(details[id].Merged().Rig), mark.Until.UTC().Format("15:04Z"))
	}
	if len(bug.LeftOut) > 0 {
		line += fmt.Sprintf("; left out, it would make a cycle: %s waiting on %s", strings.Join(bug.LeftOut, ", "), f.Fold)
	}
	fmt.Fprintln(f.Out, line)
}

// reaches is true when from waits on to, directly or through other stories.
func reaches(needs map[string][]string, from, to string) bool {
	seen := map[string]bool{}
	var walk func(string) bool
	walk = func(at string) bool {
		if at == to {
			return true
		}
		if seen[at] {
			return false
		}
		seen[at] = true
		for _, next := range needs[at] {
			if walk(next) {
				return true
			}
		}
		return false
	}
	return walk(from)
}

// foldLanded is whether the fold's last run landed it: the run label on the
// listing, or, where the tracker can say, the run state read fresh.
func (f FoldSupersede) foldLanded(ctx context.Context, fold StoryDetail) bool {
	if LandedRun(fold) {
		return true
	}
	states, ok := f.Tracker.(interface {
		StoryState(ctx context.Context, id, dimension string) (string, error)
	})
	if !ok {
		return false
	}
	was, err := states.StoryState(ctx, fold.Story.ID, RunState)
	return err == nil && was == RunLanded
}
