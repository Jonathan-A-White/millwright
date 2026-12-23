package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mapsTracker is groomSource with the beads a listing of stories leaves out
// (epics), read by id, and a count of each read. It has no write method.
type mapsTracker struct {
	groomSource
	epics                             []application.StoryDetail
	storyReads, graphReads, showReads int
	commentReads                      int
}

func (s *mapsTracker) StoriesSince(ctx context.Context, since time.Time) ([]application.StoryDetail, error) {
	s.storyReads++
	return s.groomSource.StoriesSince(ctx, since)
}

func (s *mapsTracker) StoriesComments(ctx context.Context, ids []string) (map[string][]application.Comment, error) {
	s.commentReads++
	return s.groomSource.StoriesComments(ctx, ids)
}

func (s *mapsTracker) BeadGraph(ctx context.Context) ([]domain.GraphBead, error) {
	s.graphReads++
	return s.groomSource.BeadGraph(ctx)
}

func (s *mapsTracker) ShowBeads(_ context.Context, ids []string) ([]application.StoryDetail, error) {
	s.showReads++
	var found []application.StoryDetail
	for _, id := range ids {
		for _, d := range s.epics {
			if d.Story.ID == id {
				found = append(found, d)
			}
		}
	}
	return found, nil
}

// says adds a comment to a bead, made days ago.
func (s *mapsTracker) says(id string, daysAgo int, text string) {
	if s.comments == nil {
		s.comments = map[string][]application.Comment{}
	}
	s.comments[id] = append(s.comments[id], application.Comment{Text: text, Created: groomDaysAgo(daysAgo)})
}

// grilling adds a grilling filed days ago, held or open.
func (s *mapsTracker) grilling(id, status string, filedDaysAgo int, labels ...string) {
	s.add(groomSpec{id: id, title: "Grilling: " + id, status: status, created: groomDaysAgo(filedDaysAgo),
		labels: labels})
}

// updated sets when a story was last changed.
func (s *mapsTracker) updated(id string, at time.Time) {
	for i := range s.stories {
		if s.stories[i].Story.ID == id {
			s.stories[i].Updated = at
		}
	}
}

type fakeRigCommits struct {
	rigs  []string
	warm  map[string]bool
	since []time.Time
	err   error
}

func (f *fakeRigCommits) Rigs(context.Context) ([]string, error) { return f.rigs, nil }

func (f *fakeRigCommits) CommittedSince(_ context.Context, rig string, since time.Time) (bool, error) {
	f.since = append(f.since, since)
	return f.warm[rig], f.err
}

func runGroomMaps(t *testing.T, source *mapsTracker, commits application.RigCommits, asJSON bool) (application.MapsReport, string) {
	t.Helper()
	var out bytes.Buffer
	report, err := application.GroomMaps{
		Source: source, Commits: commits, Now: func() time.Time { return groomNow }, JSON: asJSON, Out: &out,
	}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report, out.String()
}

// mapsReasons is what the report says of a bead: its reason codes joined with a
// comma, "-" when the bead is not listed.
func mapsReasons(report application.MapsReport, id string) string {
	for _, b := range report.Beads {
		if b.ID != id {
			continue
		}
		var codes []string
		for _, r := range b.Reasons {
			codes = append(codes, r.Code)
		}
		return strings.Join(codes, ",")
	}
	return "-"
}

func wantReasons(t *testing.T, report application.MapsReport, out, id, want string) {
	t.Helper()
	if got := mapsReasons(report, id); got != want {
		t.Errorf("%s: reasons %q, want %q\n%s", id, got, want, out)
	}
}

func TestGroomMapsFinished(t *testing.T) {
	s := &mapsTracker{}
	s.epic("mw-map", "Map: done", "open")
	s.epics = append(s.epics, mapEpic("mw-map", "Map: done", "open", groomDaysAgo(10)))
	s.add(groomSpec{id: "mw-map.1", title: "one", status: "closed", parent: "mw-map"})
	s.add(groomSpec{id: "mw-map.2", title: "two", status: "closed", parent: "mw-map"})
	s.epic("mw-busy", "Map: going", "deferred")
	s.epics = append(s.epics, mapEpic("mw-busy", "Map: going", "deferred", groomDaysAgo(10)))
	s.add(groomSpec{id: "mw-busy.1", title: "one", status: "closed", parent: "mw-busy"})
	s.add(groomSpec{id: "mw-busy.2", title: "two", parent: "mw-busy"})

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-map", "finished")
	wantReasons(t, report, out, "mw-busy", "-")
	if !strings.Contains(out, "finished: every child closed (2)") {
		t.Errorf("text should say why:\n%s", out)
	}
}

func mapEpic(id, title, status string, created time.Time) application.StoryDetail {
	d := application.StoryDetail{Status: status, Type: "epic", IsEpic: true, Created: created}
	d.Story.ID, d.Story.Title = id, title
	return d
}

func TestGroomMapsWaitOver(t *testing.T) {
	s := &mapsTracker{}
	s.add(groomSpec{id: "mw-r", title: "research", status: "closed"})
	s.add(groomSpec{id: "mw-o", title: "open research"})
	s.add(groomSpec{id: "mw-g1", title: "Grilling: needs", status: "deferred", created: groomDaysAgo(5), needs: []string{"mw-r"}})
	s.grilling("mw-g2", "deferred", 5)
	s.says("mw-g2", 4, "HELD: queued after mw-r, the research")
	s.add(groomSpec{id: "mw-g3", title: "Grilling: half", status: "deferred", created: groomDaysAgo(5), needs: []string{"mw-r", "mw-o"}})
	s.grilling("mw-g4", "deferred", 5)
	s.says("mw-g4", 4, "HELD: filed by the Deputy, see mw-r")

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-g1", "wait over")
	wantReasons(t, report, out, "mw-g2", "wait over")
	wantReasons(t, report, out, "mw-g3", "-")
	wantReasons(t, report, out, "mw-g4", "-")
}

func TestGroomMapsDatePassed(t *testing.T) {
	s := &mapsTracker{}
	s.grilling("mw-held", "deferred", 40)
	s.says("mw-held", 30, "HELD: re-measure on "+groomDaysAgo(3).Format("2006-01-02"))
	s.grilling("mw-iced", "deferred", 40, "icebox")
	s.says("mw-iced", 30, "ICED by the triage "+groomDaysAgo(30).Format("2006-01-02")+": thaws "+groomDaysAgo(1).Format("2006-01-02"))
	s.add(groomSpec{id: "mw-title", title: "Grilling: decide by " + groomDaysAgo(2).Format("2006-01-02"),
		created: groomDaysAgo(30)})
	// A stamp of the day it was written is no deadline, nor is a date still ahead.
	s.grilling("mw-stamp", "deferred", 40)
	s.says("mw-stamp", 30, "HELD: parked "+groomDaysAgo(30).Format("2006-01-02")+"; review "+groomDaysAgo(-9).Format("2006-01-02"))
	s.add(groomSpec{id: "mw-mine", title: "Grilling (parked, his /do " + groomDaysAgo(30).Format("2006-01-02") + "): x",
		created: groomDaysAgo(30)})

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-held", "date passed")
	wantReasons(t, report, out, "mw-iced", "date passed")
	wantReasons(t, report, out, "mw-title", "date passed")
	wantReasons(t, report, out, "mw-stamp", "-")
	wantReasons(t, report, out, "mw-mine", "-")
}

func TestGroomMapsAppWarmAgain(t *testing.T) {
	s := &mapsTracker{}
	ice := "ICED by the triage: SpellForge is cool; comes back with the app"
	s.grilling("mw-warm", "deferred", 20, "icebox") // rig lampas by default in groomSpec
	s.says("mw-warm", 10, ice)
	s.add(groomSpec{id: "mw-cold", title: "Grilling: cold", rig: "cairn", status: "deferred", created: groomDaysAgo(20), labels: []string{"icebox"}})
	s.says("mw-cold", 10, "HELD: Iced: Cairn is cool")
	s.add(groomSpec{id: "mw-other", title: "Grilling: not cool", rig: "spell-forge", status: "deferred", created: groomDaysAgo(20), labels: []string{"icebox"}})
	s.says("mw-other", 10, "HELD: Iced: not in the arc")
	commits := &fakeRigCommits{rigs: []string{"cairn", "spell-forge"}, warm: map[string]bool{"spell-forge": true}}

	report, out := runGroomMaps(t, s, commits, false)
	wantReasons(t, report, out, "mw-warm", "app warm again")
	wantReasons(t, report, out, "mw-cold", "-")
	wantReasons(t, report, out, "mw-other", "-")
	if len(commits.since) == 0 || !commits.since[0].Equal(groomNow.AddDate(0, 0, -10)) {
		t.Errorf("commits should be asked for since 10 days ago, got %v", commits.since)
	}
}

func TestGroomMapsAppWarmNamesARigItCannotRead(t *testing.T) {
	s := &mapsTracker{}
	s.grilling("mw-warm", "deferred", 20, "icebox")
	s.says("mw-warm", 10, "ICED: SpellForge is cool")
	commits := &fakeRigCommits{rigs: []string{"spell-forge"}, err: fmt.Errorf("no such repository")}
	report, out := runGroomMaps(t, s, commits, false)
	wantReasons(t, report, out, "mw-warm", "-")
	if len(report.RigsUnread) == 0 || !strings.Contains(out, "no such repository") {
		t.Errorf("an unread rig should be said: %+v\n%s", report.RigsUnread, out)
	}
}

func TestGroomMapsAnswered(t *testing.T) {
	s := &mapsTracker{}
	s.grilling("mw-new", "open", 30)
	s.says("mw-new", 20, "map pass 2026-10-30: PARK, waits on his word")
	s.says("mw-new", 2, "ANSWER 2026-11-18T10:00:00Z from abc, txid direct:1: A")
	s.grilling("mw-old", "open", 30)
	s.says("mw-old", 20, "The Governor by postern 2026-10-30T10:00:00Z, txid direct:2, on x: yes")
	s.says("mw-old", 10, "map pass 2026-11-10: GO, his yes")
	s.updated("mw-old", groomDaysAgo(9))
	s.grilling("mw-first", "open", 30)
	s.says("mw-first", 2, "HIS WORDS (verbatim): do it")
	s.grilling("mw-mayor", "open", 30)
	s.says("mw-mayor", 2, "Mayor 1: a note of mine")

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-new", "answered")
	wantReasons(t, report, out, "mw-old", "-")
	wantReasons(t, report, out, "mw-first", "answered")
	wantReasons(t, report, out, "mw-mayor", "-")
}

func TestGroomMapsAskedNoAnswer(t *testing.T) {
	s := &mapsTracker{}
	ask := "QUESTION 2026-11-01T00:00:00Z asked by postern, txid direct:3: A or B?"
	s.grilling("mw-late", "open", 30)
	s.says("mw-late", 15, ask)
	s.grilling("mw-monday", "deferred", 30)
	s.says("mw-monday", 20, "QUESTION for Monday: may the tutor read the web?")
	s.grilling("mw-soon", "open", 30)
	s.says("mw-soon", 13, ask)
	s.grilling("mw-answered", "open", 30)
	s.says("mw-answered", 20, ask)
	s.says("mw-answered", 19, "Card cleared by mw postern clear: answered A by his tap on the card")
	// Asked again after a first card: the wait is counted from the first.
	s.grilling("mw-again", "open", 30)
	s.says("mw-again", 16, ask)
	s.says("mw-again", 1, ask)

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-late", "asked, no answer")
	wantReasons(t, report, out, "mw-monday", "asked, no answer")
	wantReasons(t, report, out, "mw-soon", "-")
	wantReasons(t, report, out, "mw-answered", "-")
	wantReasons(t, report, out, "mw-again", "asked, no answer")
}

func TestGroomMapsQuietListsTheFiveQuietest(t *testing.T) {
	s := &mapsTracker{}
	for i := 1; i <= 7; i++ {
		s.grilling(fmt.Sprintf("mw-q%d", i), "deferred", 60+i)
	}
	s.grilling("mw-sixty", "deferred", 60)
	s.grilling("mw-spoke", "deferred", 200)
	s.says("mw-spoke", 30, "The Governor by postern: not yet")
	s.says("mw-spoke", 29, "map pass 2026-10-22: PARK, his not yet")
	s.updated("mw-spoke", groomDaysAgo(29))

	report, out := runGroomMaps(t, s, nil, false)
	for i := 3; i <= 7; i++ {
		wantReasons(t, report, out, fmt.Sprintf("mw-q%d", i), "quiet")
	}
	for _, id := range []string{"mw-q1", "mw-q2", "mw-sixty", "mw-spoke"} {
		wantReasons(t, report, out, id, "-")
	}
}

func TestGroomMapsMislabelledAndNoReason(t *testing.T) {
	s := &mapsTracker{}
	s.epic("mw-map", "Map: the root", "open")
	s.epics = append(s.epics, mapEpic("mw-map", "Map: the root", "open", groomDaysAgo(10)))
	s.add(groomSpec{id: "mw-map.1", title: "A ticket", parent: "mw-map", labels: []string{"wayfinder:map"}, created: groomDaysAgo(10)})
	s.add(groomSpec{id: "mw-map.2", title: "Grilling: nothing to say", parent: "mw-map", created: groomDaysAgo(10)})
	s.add(groomSpec{id: "mw-plain", title: "An ordinary story", status: "deferred", created: groomDaysAgo(90)})
	s.add(groomSpec{id: "mw-closed", title: "Grilling: closed", status: "closed", created: groomDaysAgo(90)})

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-map.1", "mislabelled")
	wantReasons(t, report, out, "mw-map.2", "-")
	wantReasons(t, report, out, "mw-map", "-")
	wantReasons(t, report, out, "mw-plain", "-")
	wantReasons(t, report, out, "mw-closed", "-")
	if strings.Contains(out, "mw-map.2") {
		t.Errorf("a bead with no reason is not listed:\n%s", out)
	}
}

func TestGroomMapsSkipsAJudgedBeadUntilItChanges(t *testing.T) {
	s := &mapsTracker{}
	// Judged after its last change, the verdict's own write stamping it.
	s.add(groomSpec{id: "mw-a", title: "Grilling: a", parent: "mw-e", labels: []string{"wayfinder:map"}, created: groomDaysAgo(20)})
	s.says("mw-a", 5, "map pass 2026-11-15: PARK, waits")
	s.updated("mw-a", groomDaysAgo(5).Add(time.Second))
	// The same, changed since by an edit.
	s.add(groomSpec{id: "mw-b", title: "Grilling: b", parent: "mw-e", labels: []string{"wayfinder:map"}, created: groomDaysAgo(20)})
	s.says("mw-b", 5, "map pass 2026-11-15: PARK, waits")
	s.updated("mw-b", groomDaysAgo(2))
	// The same, changed since by a comment that leaves the update time alone.
	s.add(groomSpec{id: "mw-c", title: "Grilling: c", parent: "mw-e", labels: []string{"wayfinder:map"}, created: groomDaysAgo(20)})
	s.says("mw-c", 5, "map pass 2026-11-15: PARK, waits")
	s.says("mw-c", 2, "Mayor 2: something new")
	s.updated("mw-c", groomDaysAgo(8))
	// Judged, then a child closed: finished is news.
	s.grilling("mw-d", "open", 20)
	s.says("mw-d", 5, "map pass 2026-11-15: GO, one story")
	s.add(groomSpec{id: "mw-d.1", title: "story", status: "closed", parent: "mw-d", closedAt: groomDaysAgo(1)})

	report, out := runGroomMaps(t, s, nil, false)
	wantReasons(t, report, out, "mw-a", "-")
	wantReasons(t, report, out, "mw-b", "mislabelled")
	wantReasons(t, report, out, "mw-c", "mislabelled")
	wantReasons(t, report, out, "mw-d", "finished")
	if report.Judged != 1 {
		t.Errorf("judged and unchanged: got %d, want 1\n%s", report.Judged, out)
	}
}

func TestGroomMapsReadsTheTrackerOnce(t *testing.T) {
	s := &mapsTracker{}
	s.epic("mw-map", "Map: done", "open")
	s.epics = append(s.epics, mapEpic("mw-map", "Map: done", "open", groomDaysAgo(10)))
	s.add(groomSpec{id: "mw-map.1", title: "one", status: "closed", parent: "mw-map"})
	s.grilling("mw-g", "open", 100)
	_, out := runGroomMaps(t, s, nil, true)
	if s.storyReads != 1 || s.graphReads != 1 || s.showReads > 1 || s.commentReads != 1 {
		t.Errorf("reads: stories %d, graph %d, show %d, comments %d, want one each", s.storyReads, s.graphReads, s.showReads, s.commentReads)
	}
	var report application.MapsReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if len(report.Beads) != 2 || report.Considered != 2 {
		t.Errorf("want the map and the grilling of 2 considered, got %+v", report)
	}
}

func TestGroomMapsWithNothingToListSaysSo(t *testing.T) {
	_, out := runGroomMaps(t, &mapsTracker{}, nil, false)
	if !strings.Contains(out, "0 of 0") {
		t.Errorf("want a count of nothing, got:\n%s", out)
	}
}
