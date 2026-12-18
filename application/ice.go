package application

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// The icebox is work the Governor has decided not to do yet, and has not
// decided against. It was three edits by hand — a label, priority 4, held —
// and shows among the real holds; mw ice and mw thaw make it one word each.
const (
	// LabelIcebox marks an iced bead. It is the truth of the icebox: the
	// notes beside it only remember when.
	LabelIcebox = "icebox"

	// IcedPriority is the priority an iced bead has: the least urgent.
	IcedPriority = LeastUrgentPriority

	// ThawedPriority is the priority a thawed bead comes back at when the
	// thaw names none.
	ThawedPriority = 3

	// IceboxThawedWindow is how far back mw status counts thaws.
	IceboxThawedWindow = 7 * 24 * time.Hour

	// IcedNotePrefix and ThawedNotePrefix start the notes that remember when
	// a bead was iced (cleared by the thaw) and when it was last thawed.
	IcedNotePrefix    = "icebox.iced."
	ThawedNotePrefix  = "icebox.thawed."
	icedCommentPrefix = HeldCommentPrefix + " Iced: "
	thawedComment     = "Thawed"
)

// IcedNoteKey is the note the time a bead was iced is kept under.
func IcedNoteKey(id string) string { return IcedNotePrefix + id }

// ThawedNoteKey is the note the time a bead was thawed is kept under.
func ThawedNoteKey(id string) string { return ThawedNotePrefix + id }

// Iced reports whether the bead is in the icebox.
func (d StoryDetail) Iced() bool { return hasLabel(d.Labels, LabelIcebox) }

// IceNotes is where the icebox remembers when: PosternNotes and the tracker's
// own notes, narrowed.
type IceNotes interface {
	SetNote(ctx context.Context, key, value string) error
	ClearNote(ctx context.Context, key string) error
	NotesWithPrefix(ctx context.Context, prefix string) (map[string]string, error)
}

// IcedBeads lists the beads in the icebox: held, carrying LabelIcebox, epics
// left out. The beads gateway is the one reader.
type IcedBeads interface {
	IcedBeads(ctx context.Context) ([]StoryDetail, error)
}

// Ice puts a bead in the icebox: the label, the least urgent priority, held,
// and one comment saying why. Nothing is written for a bead that cannot be
// iced: an epic, a finished one, or one a session has claimed.
type Ice struct {
	Tracker WorkTracker
	// Notes remembers when; nil remembers nothing.
	Notes IceNotes
	Now   func() time.Time
	// Graph and Wires, both set, make icing move the bead behind the live beads
	// that waited on it (IceRewire); either nil leaves the waits as they are.
	Graph BeadGraph
	Wires BlockerWires
	// Pause waits between the tries of a wait the tracker could not write for a
	// passing fault; nil waits for real.
	Pause func(context.Context, time.Duration) error
	// Err is where a try again is said; nil says nothing.
	Err io.Writer
}

// now is the clock: Now, or the real one when none is set.
func (i Ice) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

// Run ices the bead for the reason.
func (i Ice) Run(ctx context.Context, id, reason string) error {
	_, err := i.Do(ctx, id, reason)
	return err
}

// Do ices the bead for the reason and, when Graph and Wires are set, moves it
// behind the live beads that waited on it, and says what it moved. The rewiring
// follows the icing: an icing that fails moves nothing, and returns a report
// with no Iced; a rewiring that fails returns what it moved so far, Iced set,
// and the error.
//
// A bead already iced is not iced again (no reason is needed, nothing is
// written to it): only the rewiring runs, so a bead iced before the rewiring
// existed, or by hand, can be moved behind its dependents. The rewiring is
// idempotent: a second run moves nothing, and the report says Already.
func (i Ice) Do(ctx context.Context, id, reason string) (IceRewire, error) {
	already, err := i.ice(ctx, id, reason)
	if err != nil {
		return IceRewire{}, err
	}
	if i.Graph == nil || i.Wires == nil {
		return IceRewire{Iced: id, Already: already}, nil
	}
	report, err := IceRewireOf(ctx, i.Graph, i.Wires, id, i.Pause, i.sayRetry)
	report.Iced = id // the bead is iced whether or not its dependents were moved
	report.Already = already
	return report, err
}

// ice writes the icing and says whether the bead was iced already, in which
// case it writes nothing.
func (i Ice) ice(ctx context.Context, id, reason string) (already bool, err error) {
	detail, err := i.Tracker.ShowStory(ctx, id)
	if err != nil {
		return false, fmt.Errorf("reading %s to ice it: %w", id, err)
	}
	switch {
	case detail.IsEpic:
		return false, fmt.Errorf("icing %s: it is an epic; ice its stories one by one", id)
	case detail.Closed():
		return false, fmt.Errorf("icing %s: it is closed", id)
	case detail.Iced():
		return true, nil
	case strings.EqualFold(strings.TrimSpace(detail.Status), StatusInProgress) || strings.TrimSpace(detail.Assignee) != "":
		return false, fmt.Errorf("icing %s: it is claimed by %s; end the session first", id, detail.Assignee)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return false, fmt.Errorf("icing %s: say why with --reason", id)
	}
	// A story a running batch holds is landed whatever is written on it: icing
	// it would only give the batch a state it does not expect (mw-gq6.2037).
	if mark, taken := batchHolding(detail, i.now()); taken {
		return false, fmt.Errorf("icing %s: %s", id, mark.refusedForBatch(detail.Merged().Rig, id))
	}
	if err := i.Tracker.AddLabel(ctx, id, LabelIcebox); err != nil {
		return false, fmt.Errorf("labelling %s %s: %w", id, LabelIcebox, err)
	}
	if err := i.Tracker.SetStoryPriority(ctx, id, IcedPriority); err != nil {
		return false, fmt.Errorf("setting %s to priority %d: %w", id, IcedPriority, err)
	}
	if err := i.Tracker.HoldStory(ctx, id); err != nil {
		return false, fmt.Errorf("holding %s: %w", id, err)
	}
	if err := i.Tracker.CommentOnStory(ctx, id, icedCommentPrefix+reason); err != nil {
		return false, fmt.Errorf("commenting on %s: %w", id, err)
	}
	if i.Notes != nil {
		if err := i.Notes.SetNote(ctx, IcedNoteKey(id), i.now().UTC().Format(time.RFC3339)); err != nil {
			return false, fmt.Errorf("noting when %s was iced: %w", id, err)
		}
	}
	return false, nil
}

// Thaw takes a bead out of the icebox: the label off, the priority set, one
// comment. The bead stays held: releasing it is a separate yes.
type Thaw struct {
	Tracker WorkTracker
	Notes   IceNotes
	Now     func() time.Time
	// Comment is what is written on the bead; empty writes "Thawed".
	Comment string
}

// Run thaws the bead at the priority, or ThawedPriority when it is nil.
func (th Thaw) Run(ctx context.Context, id string, priority *int) error {
	level := ThawedPriority
	if priority != nil {
		level = *priority
	}
	if err := ValidPriority(level); err != nil {
		return fmt.Errorf("thawing %s: %w", id, err)
	}
	detail, err := th.Tracker.ShowStory(ctx, id)
	if err != nil {
		return fmt.Errorf("reading %s to thaw it: %w", id, err)
	}
	if !detail.Iced() {
		return fmt.Errorf("thawing %s: it is not iced", id)
	}
	if err := th.Tracker.RemoveLabel(ctx, id, LabelIcebox); err != nil {
		return fmt.Errorf("taking the label off %s: %w", id, err)
	}
	if err := th.Tracker.SetStoryPriority(ctx, id, level); err != nil {
		return fmt.Errorf("setting %s to priority %d: %w", id, level, err)
	}
	comment := th.Comment
	if comment == "" {
		comment = thawedComment
	}
	if err := th.Tracker.CommentOnStory(ctx, id, comment); err != nil {
		return fmt.Errorf("commenting on %s: %w", id, err)
	}
	if th.Notes != nil {
		now := time.Now
		if th.Now != nil {
			now = th.Now
		}
		if err := th.Notes.SetNote(ctx, ThawedNoteKey(id), now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("noting when %s was thawed: %w", id, err)
		}
		if err := th.Notes.ClearNote(ctx, IcedNoteKey(id)); err != nil {
			return fmt.Errorf("clearing when %s was iced: %w", id, err)
		}
	}
	return nil
}

// IceboxSummary is what mw status says of the icebox.
type IceboxSummary struct {
	// Known is false when the report was not asked to read the icebox.
	Known bool
	Count int
	// Oldest is how long the longest-iced bead has been in; zero when none is
	// iced or none says when.
	Oldest time.Duration
	// Thawed is how many beads were thawed within IceboxThawedWindow.
	Thawed int
}

// Line is the one line the report prints.
func (s IceboxSummary) Line() string {
	line := fmt.Sprintf("ICEBOX: %d", s.Count)
	if s.Count > 0 && s.Oldest > 0 {
		line += " · oldest " + iceAge(s.Oldest)
	}
	return fmt.Sprintf("%s · thawed %d in 7 days", line, s.Thawed)
}

func iceAge(d time.Duration) string {
	if d >= 24*time.Hour {
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return Clock(d)
}

// IceboxReader reads the icebox for mw status.
type IceboxReader struct {
	Beads IcedBeads
	// Notes, when set, says when each bead was iced and how many were thawed
	// this week.
	Notes IceNotes
	Now   func() time.Time
}

// Icebox reads the beads in the icebox and, from the notes, how long the
// oldest has been there and how many were thawed in the last week.
func (r IceboxReader) Icebox(ctx context.Context) (IceboxSummary, error) {
	now := r.now()
	iced, err := r.Beads.IcedBeads(ctx)
	if err != nil {
		return IceboxSummary{}, fmt.Errorf("reading the iced beads: %w", err)
	}
	summary := IceboxSummary{Known: true, Count: len(iced)}
	var iceTimes, thawTimes map[string]string
	if r.Notes != nil {
		if iceTimes, err = r.Notes.NotesWithPrefix(ctx, IcedNotePrefix); err != nil {
			return IceboxSummary{}, fmt.Errorf("reading when beads were iced: %w", err)
		}
		if thawTimes, err = r.Notes.NotesWithPrefix(ctx, ThawedNotePrefix); err != nil {
			return IceboxSummary{}, fmt.Errorf("reading when beads were thawed: %w", err)
		}
	}
	var since []time.Time
	for _, d := range iced {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(iceTimes[IcedNoteKey(d.Story.ID)]))
		if err != nil {
			at = d.Updated
		}
		if !at.IsZero() {
			since = append(since, at)
		}
	}
	sort.Slice(since, func(a, b int) bool { return since[a].Before(since[b]) })
	if len(since) > 0 {
		summary.Oldest = now.Sub(since[0])
	}
	for _, value := range thawTimes {
		if at, err := time.Parse(time.RFC3339, strings.TrimSpace(value)); err == nil && now.Sub(at) <= IceboxThawedWindow {
			summary.Thawed++
		}
	}
	return summary, nil
}

// now is the injected clock, or the host's when none is set.
func (r IceboxReader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

// sayRetry tells a try again of a wait on Err; a nil Err says nothing.
func (i Ice) sayRetry(format string, args ...any) {
	if i.Err != nil {
		fmt.Fprintf(i.Err, format, args...)
	}
}
