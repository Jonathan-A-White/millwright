package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The reasons mw groom maps lists a bead for.
const (
	MapsFinished    = "finished"
	MapsWaitOver    = "wait over"
	MapsDatePassed  = "date passed"
	MapsAppWarm     = "app warm again"
	MapsAnswered    = "answered"
	MapsAsked       = "asked, no answer"
	MapsQuiet       = "quiet"
	MapsMislabelled = "mislabelled"
)

const (
	// MapsWarmWindow is how far back a rig's commits make an app warm again.
	MapsWarmWindow = 10 * 24 * time.Hour
	// MapsUnansweredAge is how long a question stands unanswered before it is
	// named.
	MapsUnansweredAge = 14 * 24 * time.Hour
	// MapsQuietDays is how many days past his last word make a bead quiet.
	MapsQuietDays = 60
	// MapsQuietMax is the most quiet beads one weekly list names.
	MapsQuietMax = 5

	// mapsVerdictSlack is how long after a verdict the bead's update time may
	// fall and still be the verdict's own write.
	mapsVerdictSlack = time.Minute

	wayfinderMapLabel = "wayfinder:map"
)

var (
	// mapsVerdictComment is a pass's verdict: "map pass <date>: <verdict>,
	// <reason>".
	mapsVerdictComment = regexp.MustCompile(`(?i)^\s*map pass (\d{4}-\d{2}-\d{2}):`)
	// mapsHisWords is a comment that holds his own words: a card's ANSWER, or a
	// message of his as the factory copies it onto a bead.
	mapsHisWords = regexp.MustCompile(`^\s*(ANSWER |(?i:his (words|answer))\b|The Governor(,| |'s (answer|words)\b))`)
	// mapsAnsweredClear is a card cleared because he answered it.
	mapsAnsweredClear = regexp.MustCompile(`(?i)^\s*card cleared by mw postern clear:.*\b(answered|he answer)`)
	// mapsWaitPhrase is a bead named as what a hold waits on, one or a list.
	mapsWaitPhrase = regexp.MustCompile(`(?i)\b(?:wait(?:s|ing)?(?:\s+(?:on|for))?|queued\s+after|held\s+until|blocked\s+(?:by|on)|until|after|behind)\s+` +
		`(?:(?:the\s+)?(?:research|story|epic|grilling|ticket)\s+)?` +
		`(mw-[a-z0-9]+(?:\.[0-9]+)*(?:(?:\s*,\s*|\s+and\s+)mw-[a-z0-9]+(?:\.[0-9]+)*)*)`)
	// mapsIced opens a hold reason IsHoldComment does not take: a triage's
	// "ICED by ..." and "HELD, <time>: ...".
	mapsIced = regexp.MustCompile(`^(ICED\b|HELD,)`)
	// mapsCool is an ice reason that says an app is cool.
	mapsCool = regexp.MustCompile(`(?i)\bcool\b`)
)

// MapsSource is what mw groom maps reads: what mw groom reads, and beads by id,
// for the epics a listing of stories leaves out. It has no write method.
type MapsSource interface {
	GroomSource
	ShowBeads(ctx context.Context, ids []string) ([]StoryDetail, error)
}

// RigCommits says what the rigs checked out on this host have committed lately.
type RigCommits interface {
	// Rigs names the rigs checked out here.
	Rigs(ctx context.Context) ([]string, error)
	// CommittedSince reports whether the rig has a commit made at since or later.
	CommittedSince(ctx context.Context, rig string, since time.Time) (bool, error)
}

// GroomMaps is `mw groom maps`: the weekly list of open and held grillings and
// maps that have a reason to be looked at again, from one read of the tracker.
// A bead judged by a "map pass" comment and unchanged since is left out. It
// runs no model and writes nothing (mw-gq6.2120).
type GroomMaps struct {
	Source MapsSource
	// Commits reads the rigs' commits; nil names no app warm again.
	Commits RigCommits
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// JSON prints the report as JSON in place of text.
	JSON bool
	Out  io.Writer
}

// MapReason is one reason a bead is listed: Code is one of the Maps constants,
// Why says what it saw.
type MapReason struct {
	Code string `json:"code"`
	Why  string `json:"why"`
}

// MapBead is a grilling or a map with a reason to be looked at.
type MapBead struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is "grilling", "map", or "ticket" for a child ticket labelled as a map.
	Kind    string      `json:"kind"`
	Held    bool        `json:"held"`
	Reasons []MapReason `json:"reasons"`
}

// MapsReport is what mw groom maps found.
type MapsReport struct {
	// Considered is how many open and held grillings and maps there are.
	Considered int `json:"considered"`
	// Judged is how many of them have a verdict newer than their last change.
	Judged int       `json:"judged_unchanged"`
	Beads  []MapBead `json:"beads"`
	// RigsUnread says each rig whose commits could not be read, and why.
	RigsUnread []string `json:"rigs_unread"`
}

// mapsWorld is what the pass reads, indexed.
type mapsWorld struct {
	now      time.Time
	graph    map[string]domain.GraphBead
	children map[string][]string
	beads    map[string]StoryDetail
	comments map[string][]Comment

	commits RigCommits
	rigs    []string
	warm    map[string]bool
	unread  []string
}

// mapsBead is one candidate as it is judged.
type mapsBead struct {
	bead    MapBead
	verdict time.Time
	// changed is the latest thing that happened to the bead: its update, a
	// comment that is no verdict, or what a reason saw happen.
	changed time.Time
	// silent is how long since his last word.
	silent time.Duration
}

// Run reads the tracker once and prints the list.
func (g GroomMaps) Run(ctx context.Context) (MapsReport, error) {
	report := MapsReport{Beads: []MapBead{}, RigsUnread: []string{}}
	if g.Source == nil {
		return report, fmt.Errorf("grooming the maps: there is no work tracker to read")
	}
	w := &mapsWorld{now: g.now(), graph: map[string]domain.GraphBead{}, children: map[string][]string{},
		beads: map[string]StoryDetail{}, comments: map[string][]Comment{}, commits: g.Commits, warm: map[string]bool{}}

	stories, err := g.Source.StoriesSince(ctx, time.Time{})
	if err != nil {
		return report, fmt.Errorf("grooming the maps: reading the stories: %w", err)
	}
	graph, err := g.Source.BeadGraph(ctx)
	if err != nil {
		return report, fmt.Errorf("grooming the maps: reading the beads: %w", err)
	}
	for _, d := range stories {
		w.beads[d.Story.ID] = d
	}
	for _, b := range graph {
		w.graph[b.ID] = b
		for _, e := range b.Edges {
			if e.Kind == domain.EdgeParentChild {
				w.children[e.To] = append(w.children[e.To], b.ID)
			}
		}
	}

	var candidates []domain.GraphBead
	var ids []string
	for _, b := range graph {
		if w.candidate(b) {
			candidates = append(candidates, b)
			ids = append(ids, b.ID)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	report.Considered = len(candidates)
	if len(ids) > 0 {
		if w.comments, err = g.Source.StoriesComments(ctx, ids); err != nil {
			return report, fmt.Errorf("grooming the maps: reading the comments: %w", err)
		}
	}
	if err := w.readOthers(ctx, g.Source, candidates); err != nil {
		return report, fmt.Errorf("grooming the maps: reading the epics: %w", err)
	}
	if g.Commits != nil {
		if w.rigs, err = g.Commits.Rigs(ctx); err != nil {
			return report, fmt.Errorf("grooming the maps: reading the rigs of this host: %w", err)
		}
	}

	var quiet []mapsBead
	for _, b := range candidates {
		judged := w.judge(ctx, b)
		unchanged := !judged.verdict.IsZero() && !judged.changed.After(judged.verdict)
		switch {
		case unchanged:
			report.Judged++
		case len(judged.bead.Reasons) > 0:
			report.Beads = append(report.Beads, judged.bead)
		case judged.silent > MapsQuietDays*24*time.Hour:
			quiet = append(quiet, judged)
		}
	}
	// The quietest first: a weekly list takes MapsQuietMax of them.
	sort.SliceStable(quiet, func(i, j int) bool { return quiet[i].silent > quiet[j].silent })
	for _, q := range quiet[:min(len(quiet), MapsQuietMax)] {
		q.bead.Reasons = []MapReason{{MapsQuiet, fmt.Sprintf("%d days since his last word", int(q.silent/(24*time.Hour)))}}
		report.Beads = append(report.Beads, q.bead)
	}
	sort.Slice(report.Beads, func(i, j int) bool { return report.Beads[i].ID < report.Beads[j].ID })
	report.RigsUnread = append(report.RigsUnread, w.unread...)

	if g.Out != nil {
		if g.JSON {
			body, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return report, err
			}
			fmt.Fprintf(g.Out, "%s\n", body)
		} else {
			report.print(g.Out)
		}
	}
	return report, nil
}

// candidate is whether a bead is an open or held grilling or map, or carries
// the map label.
func (w *mapsWorld) candidate(b domain.GraphBead) bool {
	switch strings.ToLower(strings.TrimSpace(b.Status)) {
	case StatusOpen, StatusInProgress, StatusHeld:
	default:
		return false
	}
	title := strings.ToLower(strings.TrimSpace(b.Title))
	return b.IsGrilling() || hasLabel(b.Labels, wayfinderMapLabel) || strings.HasPrefix(title, "map:")
}

// childTicket is whether a bead is a ticket under another: it has a parent, no
// children and is no epic.
func (w *mapsWorld) childTicket(b domain.GraphBead) bool {
	return b.Type != "epic" && len(w.children[b.ID]) == 0 &&
		slices.ContainsFunc(b.Edges, func(e domain.BeadEdge) bool { return e.Kind == domain.EdgeParentChild })
}

// readOthers reads by id, at once, the candidates, their children and the beads
// they wait on that the listing of stories left out: the epics.
func (w *mapsWorld) readOthers(ctx context.Context, source MapsSource, candidates []domain.GraphBead) error {
	var missing []string
	want := func(id string) {
		if _, known := w.graph[id]; !known {
			return
		}
		if _, read := w.beads[id]; !read && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	for _, b := range candidates {
		want(b.ID)
		for _, id := range w.children[b.ID] {
			want(id)
		}
		for _, id := range w.waits(b) {
			want(id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := source.ShowBeads(ctx, missing)
	if err != nil {
		return err
	}
	for _, d := range found {
		w.beads[d.Story.ID] = d
	}
	return nil
}

// waits are the beads a bead names as its wait: what blocks it, and what its
// hold reason says it waits on.
func (w *mapsWorld) waits(b domain.GraphBead) []string {
	ids := slices.Clone(blockedOn(b))
	reason, _ := w.holdReason(b.ID)
	for _, m := range mapsWaitPhrase.FindAllStringSubmatch(reason.Text, -1) {
		ids = append(ids, beadRef.FindAllString(m[1], -1)...)
	}
	sort.Strings(ids)
	ids = slices.Compact(ids)
	return slices.DeleteFunc(ids, func(id string) bool {
		_, known := w.graph[id]
		return !known || id == b.ID
	})
}

// holdReason is the newest comment that says why the bead is held or iced.
func (w *mapsWorld) holdReason(id string) (Comment, bool) {
	said := w.comments[id]
	for n := len(said) - 1; n >= 0; n-- {
		text := strings.TrimSpace(said[n].Text)
		if IsHoldComment(text) || mapsIced.MatchString(text) {
			return said[n], true
		}
	}
	return Comment{}, false
}

// judge gives a candidate every reason but quiet, which the list rations.
func (w *mapsWorld) judge(ctx context.Context, b domain.GraphBead) mapsBead {
	d := w.beads[b.ID]
	out := mapsBead{bead: MapBead{ID: b.ID, Title: b.Title, Kind: "map", Held: strings.EqualFold(b.Status, StatusHeld),
		Reasons: []MapReason{}}}
	ticket := hasLabel(b.Labels, wayfinderMapLabel) && w.childTicket(b)
	switch {
	case b.IsGrilling():
		out.bead.Kind = "grilling"
	case ticket:
		out.bead.Kind = "ticket"
	}
	// happened records a thing that changed the bead after its own update.
	happened := func(at time.Time) {
		if at.After(out.changed) {
			out.changed = at
		}
	}
	add := func(code, why string) { out.bead.Reasons = append(out.bead.Reasons, MapReason{code, why}) }

	var hisLast, askedAt time.Time
	for _, c := range w.comments[b.ID] {
		if m := mapsVerdictComment.FindStringSubmatch(c.Text); m != nil {
			at := c.Created
			if at.IsZero() {
				at, _ = time.Parse("2006-01-02", m[1])
			}
			if at.After(out.verdict) {
				out.verdict = at
			}
			continue
		}
		happened(c.Created)
		switch {
		case mapsHisWords.MatchString(c.Text):
			if c.Created.After(hisLast) {
				hisLast = c.Created
			}
			askedAt = time.Time{}
		case mapsAnsweredClear.MatchString(c.Text):
			askedAt = time.Time{}
		case strings.HasPrefix(c.Text, "QUESTION ") && askedAt.IsZero():
			askedAt = c.Created
		}
	}
	if d.Updated.After(out.verdict.Add(mapsVerdictSlack)) {
		happened(d.Updated)
	}

	if children := w.children[b.ID]; len(children) > 0 && w.allClosed(children) {
		add(MapsFinished, fmt.Sprintf("every child closed (%d)", len(children)))
		happened(w.lastClosed(children))
	}
	if waits := w.waits(b); len(waits) > 0 && w.allClosed(waits) {
		add(MapsWaitOver, fmt.Sprintf("%s %s closed", strings.Join(waits, ", "), plural(len(waits), "has", "have")))
		happened(w.lastClosed(waits))
	}
	if day, where := w.datePassed(b, d); !day.IsZero() {
		add(MapsDatePassed, fmt.Sprintf("%s in its %s is behind us", day.Format("2006-01-02"), where))
		happened(day.AddDate(0, 0, 1))
	}
	if rig := w.warmAgain(ctx, b, d); rig != "" {
		add(MapsAppWarm, fmt.Sprintf("iced as cool, and %s has commits in the last %d days", rig, int(MapsWarmWindow/(24*time.Hour))))
	}
	if !hisLast.IsZero() && hisLast.After(out.verdict) {
		add(MapsAnswered, "his words of "+hisLast.UTC().Format("2006-01-02")+" have no verdict since")
	}
	if !askedAt.IsZero() && w.now.Sub(askedAt) >= MapsUnansweredAge {
		add(MapsAsked, "asked "+askedAt.UTC().Format("2006-01-02")+" and no answer")
		happened(askedAt.Add(MapsUnansweredAge))
	}
	if ticket {
		add(MapsMislabelled, wayfinderMapLabel+" on a child ticket")
	}

	since := hisLast
	if since.IsZero() {
		since = b.Created
		if since.IsZero() {
			since = d.Created
		}
	}
	if !since.IsZero() {
		out.silent = w.now.Sub(since)
	}
	return out
}

func (w *mapsWorld) allClosed(ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { return !strings.EqualFold(w.graph[id].Status, StatusClosed) })
}

// lastClosed is when the last of the beads was closed; zero when unknown.
func (w *mapsWorld) lastClosed(ids []string) time.Time {
	var last time.Time
	for _, id := range ids {
		if at := w.beads[id].ClosedAt; at.After(last) {
			last = at
		}
	}
	return last
}

// datePassed is the newest date behind us that was still ahead when it was
// written: in the hold reason (after the day of the comment) or in the title
// (after the day the bead was filed). A date no later than that is a stamp of
// when it was said, not something waited for.
func (w *mapsWorld) datePassed(b domain.GraphBead, d StoryDetail) (time.Time, string) {
	today := w.now.UTC().Truncate(24 * time.Hour)
	var found time.Time
	var where string
	look := func(text string, written time.Time, name string) {
		written = written.UTC().Truncate(24 * time.Hour)
		for _, said := range isoDate.FindAllString(text, -1) {
			day, err := time.Parse("2006-01-02", said)
			if err == nil && day.Before(today) && day.After(written) && day.After(found) {
				found, where = day, name
			}
		}
	}
	if reason, ok := w.holdReason(b.ID); ok && strings.EqualFold(b.Status, StatusHeld) {
		look(reason.Text, reason.Created, "hold reason")
	}
	filed := b.Created
	if filed.IsZero() {
		filed = d.Created
	}
	look(b.Title, filed, "title")
	return found, where
}

// warmAgain names a rig with commits lately for a bead iced as cool: a rig the
// ice reason names, else the bead's own; "" for none.
func (w *mapsWorld) warmAgain(ctx context.Context, b domain.GraphBead, d StoryDetail) string {
	if w.commits == nil || !hasLabel(b.Labels, LabelIcebox) {
		return ""
	}
	reason, ok := w.holdReason(b.ID)
	if !ok || !mapsCool.MatchString(reason.Text) {
		return ""
	}
	var named []string
	for _, rig := range w.rigs {
		// "spell-forge" is written SpellForge and Spell Forge too.
		spelt := strings.ReplaceAll(regexp.QuoteMeta(rig), "-", "[- ]?")
		if regexp.MustCompile(`(?i)\b` + spelt + `\b`).MatchString(reason.Text) {
			named = append(named, rig)
		}
	}
	if own := d.Merged().Rig; len(named) == 0 && own != "" {
		named = []string{own}
	}
	sort.Strings(named)
	for _, rig := range named {
		warm, asked := w.warm[rig]
		if !asked {
			var err error
			if warm, err = w.commits.CommittedSince(ctx, rig, w.now.Add(-MapsWarmWindow)); err != nil {
				warm = false
				w.unread = append(w.unread, fmt.Sprintf("%s: %v", rig, err))
			}
			w.warm[rig] = warm
		}
		if warm {
			return rig
		}
	}
	return ""
}

// print writes the report as text: the count, then each bead with its reasons.
func (r MapsReport) print(out io.Writer) {
	fmt.Fprintf(out, "groom maps: %d of %d open and held grillings and maps have a reason (%d judged and unchanged since)\n",
		len(r.Beads), r.Considered, r.Judged)
	for _, b := range r.Beads {
		state := "open"
		if b.Held {
			state = "held"
		}
		fmt.Fprintf(out, "\n%s  [%s, %s]  %s\n", b.ID, b.Kind, state, b.Title)
		for _, reason := range b.Reasons {
			fmt.Fprintf(out, "  %s: %s\n", reason.Code, reason.Why)
		}
	}
	for _, unread := range r.RigsUnread {
		fmt.Fprintf(out, "\ncommits not read, so no app warm again from it: %s\n", unread)
	}
}

// now is the injected clock, or the host's when none is set.
func (g GroomMaps) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}
