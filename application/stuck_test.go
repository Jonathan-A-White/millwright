package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

var stuckNow = time.Date(2026, 10, 19, 6, 0, 0, 0, time.UTC)

func blocks(ids ...string) []domain.BeadEdge {
	var edges []domain.BeadEdge
	for _, id := range ids {
		edges = append(edges, domain.BeadEdge{To: id, Kind: "blocks"})
	}
	return edges
}

// stuckFixture is a graph and the tracker that holds the comments and claims
// of the same beads.
type stuckFixture struct {
	graph   *apptest.FakeBeadGraph
	tracker *apptest.FakeTracker
}

func newStuckFixture() *stuckFixture {
	f := &stuckFixture{graph: &apptest.FakeBeadGraph{}, tracker: apptest.NewFakeTracker()}
	f.tracker.AddEpic("mw-s", domain.Path{})
	return f
}

// bead adds one bead to both the graph and the tracker.
func (f *stuckFixture) bead(id, status string, labels []string, needs ...string) {
	f.graph.Add(id, "Bead "+id, status, "task", labels, blocks(needs...)...)
	f.tracker.AddStory("mw-s", domain.Story{ID: id, Title: "Bead " + id})
}

func (f *stuckFixture) find(t *testing.T) application.StuckReport {
	t.Helper()
	report, err := application.StuckSurvey{
		Graph: f.graph, Comments: f.tracker, Claims: f.tracker, Descriptions: f.tracker, Now: func() time.Time { return stuckNow },
	}.Find(context.Background())
	if err != nil {
		t.Fatalf("mw stuck: %v", err)
	}
	return report
}

func rootIDs(r application.StuckReport) []string {
	var ids []string
	for _, root := range r.Roots {
		ids = append(ids, root.ID)
	}
	return ids
}

func TestStuckListsAnIcedRootWithEveryLiveBeadBehindIt(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "deferred", []string{"icebox"})
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	f.bead("mw-s.3", "open", nil, "mw-s.2")
	f.bead("mw-s.4", "closed", nil, "mw-s.1")
	f.bead("mw-s.5", "open", nil)

	report := f.find(t)
	if got := rootIDs(report); len(got) != 1 || got[0] != "mw-s.1" {
		t.Fatalf("roots = %v, want only mw-s.1", got)
	}
	root := report.Roots[0]
	if strings.Join(root.Behind, " ") != "mw-s.2 mw-s.3" {
		t.Errorf("behind = %v, want mw-s.2 and mw-s.3 (the closed one and the free one are not behind it)", root.Behind)
	}
	if !strings.Contains(root.Why, "iced") {
		t.Errorf("why = %q, want it to say iced", root.Why)
	}
	if report.LiveBehind() != 2 {
		t.Errorf("live behind = %d, want 2", report.LiveBehind())
	}
}

func TestStuckListsAHeldRootWithNoReasonOnceEveryBlockerIsClosed(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.0", "closed", nil)
	f.bead("mw-s.1", "deferred", nil, "mw-s.0")
	f.bead("mw-s.2", "open", nil, "mw-s.1")

	report := f.find(t)
	if got := rootIDs(report); len(got) != 1 || got[0] != "mw-s.1" {
		t.Fatalf("roots = %v, want only the reasonless held mw-s.1", got)
	}
	if !strings.Contains(report.Roots[0].Why, "no reason") {
		t.Errorf("why = %q, want it to say there is no reason", report.Roots[0].Why)
	}
}

func TestStuckLeavesAHeldBeadWithAReasonAndARootWithNothingLiveBehindIt(t *testing.T) {
	f := newStuckFixture()
	for i, label := range []string{"grilling", "hitl", "demo", "hitl:card"} {
		id := "mw-s.l" + string(rune('a'+i))
		f.bead(id, "deferred", []string{label})
		f.bead(id+"x", "open", nil, id)
	}
	// Held on a written word, not a label.
	f.bead("mw-s.w", "deferred", nil)
	f.bead("mw-s.wx", "open", nil, "mw-s.w")
	mustDo(t, f.tracker.CommentOnStory(context.Background(), "mw-s.w", "HELD: waits for his word on the colour"))
	// Held with a blocker still open: waiting, not stuck.
	f.bead("mw-s.b", "open", nil)
	f.bead("mw-s.h", "deferred", nil, "mw-s.b")
	f.bead("mw-s.hx", "open", nil, "mw-s.h")
	// Iced with nothing live behind it, and held with only closed beads behind it.
	f.bead("mw-s.i", "deferred", []string{"icebox"})
	f.bead("mw-s.c", "deferred", nil)
	f.bead("mw-s.cx", "closed", nil, "mw-s.c")

	if got := rootIDs(f.find(t)); len(got) != 0 {
		t.Fatalf("roots = %v, want none", got)
	}
}

// A held grilling carrying only the label wayfinder:grilling, with no HELD:
// comment and a title that does not say grilling, was listed as held with no
// reason written (mw-gq6.2123).
func TestStuckTakesAWayfinderGrillingLabelAsAHoldReason(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.0", "closed", nil)
	f.bead("mw-s.1", "deferred", []string{"wayfinder:grilling"}, "mw-s.0")
	f.bead("mw-s.2", "open", nil, "mw-s.1")

	report := f.find(t)
	if got := rootIDs(report); len(got) != 0 {
		t.Errorf("roots = %v, want none: the label wayfinder:grilling says why mw-s.1 is held", got)
	}
	if len(report.ForgottenHolds) != 0 {
		t.Errorf("forgotten holds = %v, want none", report.ForgottenHolds)
	}
}

func TestStuckListsAClaimWhoseLeaseRanOutOverSixHoursAgo(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "open", nil)
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	f.bead("mw-s.3", "open", nil)
	f.bead("mw-s.4", "open", nil, "mw-s.3")
	mustDo(t, f.tracker.SetStatus("mw-s.1", apptest.StatusInProgress))
	mustDo(t, f.tracker.SetLeaseExpires("mw-s.1", stuckNow.Add(-7*time.Hour)))
	mustDo(t, f.tracker.SetStatus("mw-s.3", apptest.StatusInProgress))
	mustDo(t, f.tracker.SetLeaseExpires("mw-s.3", stuckNow.Add(-2*time.Hour)))

	report := f.find(t)
	if got := rootIDs(report); len(got) != 1 || got[0] != "mw-s.1" {
		t.Fatalf("roots = %v, want only mw-s.1 (mw-s.3's lease ran out 2 hours ago)", got)
	}
	if !strings.Contains(report.Roots[0].Why, "claim") {
		t.Errorf("why = %q, want it to say claim", report.Roots[0].Why)
	}
}

func TestStuckSaysWhatItFoundOnePerRoot(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "deferred", []string{"icebox"})
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	said := f.find(t).String()
	for _, want := range []string{"1 live bead behind 1 held root", "mw-s.1", "iced", "mw-s.2"} {
		if !strings.Contains(said, want) {
			t.Errorf("stuck said %q, want it to hold %q", said, want)
		}
	}
	if none := newStuckFixture().find(t).String(); !strings.Contains(none, "nothing is stuck") {
		t.Errorf("with nothing stuck, said %q", none)
	}
}

func TestTheDampersSectionNamesTheStuckRootsWhenSomeLiveBeadIsBehindOne(t *testing.T) {
	report := application.ReadDampers(application.DamperFacts{
		Now: stuckNow,
		Stuck: application.StuckReport{Roots: []application.StuckRoot{
			{ID: "mw-s.1", Why: "iced", Behind: []string{"mw-s.2", "mw-s.3", "mw-s.4"}},
			{ID: "mw-s.5", Why: "held, no reason", Behind: []string{"mw-s.6"}},
		}},
	}, application.DamperLimits{})
	var b strings.Builder
	report.Write(&b)
	if want := "stuck: 4 live beads behind 2 held roots: mw-s.1 mw-s.5"; !strings.Contains(b.String(), want) {
		t.Errorf("the DAMPERS section = %q, want the line %q", b.String(), want)
	}

	quiet := application.ReadDampers(application.DamperFacts{Now: stuckNow}, application.DamperLimits{})
	b.Reset()
	quiet.Write(&b)
	if strings.Contains(b.String(), "stuck") || len(quiet.Alarms) != 0 {
		t.Errorf("with nothing stuck, the DAMPERS section = %q", b.String())
	}
}

func TestTheDampersSurveyReadsTheStuckRootsItIsGiven(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "deferred", []string{"icebox"})
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	survey := application.DamperSurvey{
		Tracker: f.tracker,
		Stuck:   application.StuckSurvey{Graph: f.graph, Comments: f.tracker, Claims: f.tracker, Now: func() time.Time { return stuckNow }},
	}
	report, err := survey.Dampers(context.Background(), application.WorkInHand{}, stuckNow)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	report.Write(&b)
	if !strings.Contains(b.String(), "stuck: 1 live bead behind 1 held root: mw-s.1") {
		t.Errorf("the DAMPERS section = %q", b.String())
	}
}

// refusedOpen is a story that is open, not running, with run set to run, last
// touched idle ago: what a retry-less hold looks like (mw-gq6.1026).
func refusedOpen(id, run string, idle time.Duration, labels ...string) application.StoryDetail {
	d := damperStory(id, 2, idle, append(labels, application.RunState+":"+run)...)
	d.Updated = stuckNow.Add(-idle)
	return d
}

func openRefusedAlarms(work application.WorkInHand) []application.DamperAlarm {
	report := application.ReadDampers(application.DamperFacts{Now: stuckNow, Work: work}, application.DamperLimits{})
	var found []application.DamperAlarm
	for _, a := range report.Alarms {
		if a.Principle == application.DamperOpenRefused {
			found = append(found, a)
		}
	}
	return found
}

func TestTheDampersNameAnOpenStoryLeftRefusedForOverTwoHoursWithItsAgeAndTheCommandToGoOn(t *testing.T) {
	for name, work := range map[string]application.WorkInHand{
		"unclaimed, in ready": {Ready: []application.StoryDetail{refusedOpen("mw-q.3", application.RunBlocked, 3*time.Hour)}},
		"claimed, no session": {OpenClaimed: []application.StoryDetail{refusedOpen("mw-q.3", application.RunBlocked, 3*time.Hour)}},
	} {
		alarms := openRefusedAlarms(work)
		if len(alarms) != 1 {
			t.Fatalf("%s: %d open-refused alarms, want 1: %+v", name, len(alarms), alarms)
		}
		line := alarms[0].Line()
		for _, want := range []string{"mw-q.3", "run:blocked", "3h00m", "mw retry mw-q.3"} {
			if !strings.Contains(line, want) {
				t.Errorf("%s: the alarm %q lacks %q", name, line, want)
			}
		}
	}
}

func TestTheDampersLeaveAnOpenRefusedStoryAloneUntilItIsOverHalfAnHourOld(t *testing.T) {
	young := application.WorkInHand{Ready: []application.StoryDetail{refusedOpen("mw-q.3", application.RunBlocked, 20*time.Minute)}}
	if got := openRefusedAlarms(young); len(got) != 0 {
		t.Errorf("a story refused 20 minutes ago raised %+v", got)
	}
}

func TestTheDampersLeaveAlone(t *testing.T) {
	epic := refusedOpen("mw-q.1", application.RunBlocked, 5*time.Hour)
	epic.IsEpic = true
	// A story in progress whose session was lost is the dispatch tick's to give
	// back; only a kept refused claim (run:blocked) is named (mw-gq6.1166).
	running := refusedOpen("mw-q.2", application.RunStopped, 5*time.Hour)
	running.Status = "in_progress"
	hitl := refusedOpen("mw-q.4", application.RunBlocked, 5*time.Hour, application.LabelHitl)
	queued := refusedOpen("mw-q.5", application.RunQueued, 5*time.Hour)
	ran := refusedOpen("mw-q.6", application.RunRunning, 5*time.Hour)
	unknownAge := refusedOpen("mw-q.7", application.RunBlocked, 5*time.Hour)
	unknownAge.Updated, unknownAge.Created = time.Time{}, time.Time{}
	for name, d := range map[string]application.StoryDetail{
		"an epic": epic, "a story in progress whose session was lost": running, "a hands-on story for him": hitl,
		"a story queued for its batch": queued, "a story that is running": ran, "a story whose age is unknown": unknownAge,
	} {
		if got := openRefusedAlarms(application.WorkInHand{Ready: []application.StoryDetail{d}}); len(got) != 0 {
			t.Errorf("%s raised %+v", name, got)
		}
	}
}

func TestTheDampersNameEveryRunStateThatStopsDispatchOnAnOpenStory(t *testing.T) {
	for run, command := range map[string]string{
		application.RunBlocked: "mw retry mw-q.9", application.RunStopped: "mw retry mw-q.9",
		application.RunStuck: "mw retry mw-q.9", application.RunLanded: "mw next mw-q.9",
	} {
		alarms := openRefusedAlarms(application.WorkInHand{Ready: []application.StoryDetail{refusedOpen("mw-q.9", run, 4*time.Hour)}})
		if len(alarms) != 1 || !strings.Contains(alarms[0].Line(), "run:"+run) || !strings.Contains(alarms[0].Line(), command) {
			t.Errorf("run:%s open for 4h: alarms %+v, want one naming run:%s and %q", run, alarms, run, command)
		}
	}
}

func TestTheStatusDampersSectionNamesAnOpenRefusedStory(t *testing.T) {
	facts := aCleanDamperFixture()
	facts.Now = stuckNow
	facts.Work.Ready = append(facts.Work.Ready, refusedOpen("mw-q.3", application.RunBlocked, 3*time.Hour))
	var b strings.Builder
	application.ReadDampers(facts, application.DamperLimits{}).Write(&b)
	if got := b.String(); !strings.Contains(got, "mw retry mw-q.3") || !strings.Contains(got, application.DampersHeading) {
		t.Errorf("the DAMPERS section = %q", got)
	}
}

func TestTheNeedsYouStaleListHoldsAnOpenRefusedStoryWithItsAgeAndCommand(t *testing.T) {
	facts := needsYouFixture()
	facts.Now = stuckNow
	facts.Work.Ready = append(facts.Work.Ready, refusedOpen("mw-q.3", application.RunBlocked, 3*time.Hour))
	facts.Graph = append(facts.Graph, domain.GraphBead{ID: "mw-q.3", Title: "Sermons B3", Status: "open"})
	text := facts.Text(application.SleepBudgetOf(application.SleepNeedsYouFile))
	stale, rest, ok := strings.Cut(text, "OTHER ITEMS")
	if !ok {
		t.Fatalf("needs-you.txt has no OTHER ITEMS section:\n%s", text)
	}
	for _, want := range []string{"mw-q.3", "run:blocked", "3h00m", "mw retry mw-q.3"} {
		if !strings.Contains(stale, want) {
			t.Errorf("the stale candidates lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(rest, "mw-q.3") {
		t.Errorf("the refused story is also among the other items:\n%s", text)
	}
	if got := facts.QueueSize(); got != needsYouFixture().QueueSize() {
		t.Errorf("a refused story changed his review queue size to %d", got)
	}
}

func TestAStoryQueuedForABatchLandingIsNamedAsQueuedNotAsClaimedWithNoSession(t *testing.T) {
	f := &stuckFixture{graph: &apptest.FakeBeadGraph{}, tracker: apptest.NewFakeTracker()}
	f.tracker.AddEpic("mw-s", domain.Path{Rig: "lampas"})
	f.bead("mw-s.1", "open", nil)
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	mustDo(t, f.tracker.SetStatus("mw-s.1", apptest.StatusInProgress))
	mustDo(t, f.tracker.SetLeaseExpires("mw-s.1", stuckNow.Add(-7*time.Hour)))
	mustDo(t, f.tracker.SetLabels("mw-s.1", application.RunState+":"+application.RunQueued))
	mustDo(t, f.tracker.SetStoryMetadata(context.Background(), "mw-s.1",
		map[string]string{application.QueuedAtField: stuckNow.Add(-8*time.Hour - 30*time.Minute).Format(time.RFC3339)}))

	report := f.find(t)
	if got := rootIDs(report); len(got) != 1 || got[0] != "mw-s.1" {
		t.Fatalf("roots = %v, want only mw-s.1 (its 28 behind are really behind it)", got)
	}
	why := report.Roots[0].Why
	if strings.Contains(why, "no session") {
		t.Errorf("why = %q, a story queued for its batch has no session by design", why)
	}
	for _, want := range []string{"queued for lampas's batch landing", "8h30m"} {
		if !strings.Contains(why, want) {
			t.Errorf("why = %q, want it to hold %q", why, want)
		}
	}
	if said := report.String(); !strings.Contains(said, "mw-s.1 (queued for lampas's batch landing") {
		t.Errorf("stuck said %q, want the root's line to name the batch landing", said)
	}
}

func TestAClaimNotQueuedForABatchStillReadsClaimedNoSession(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "open", nil)
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	mustDo(t, f.tracker.SetStatus("mw-s.1", apptest.StatusInProgress))
	mustDo(t, f.tracker.SetLeaseExpires("mw-s.1", stuckNow.Add(-7*time.Hour)))
	mustDo(t, f.tracker.SetLabels("mw-s.1", application.RunState+":"+application.RunRunning))

	report := f.find(t)
	if len(report.Roots) != 1 || report.Roots[0].Why != "claimed, no session for over 6 hours" {
		t.Fatalf("roots = %+v, want mw-s.1 claimed with no session for over 6 hours", report.Roots)
	}
}

// forgottenFixture holds one story of each kind a forgotten-hold survey must
// tell apart, every one with the closed bead mw-s.done as its wait unless it
// says otherwise.
func forgottenFixture(t *testing.T) *stuckFixture {
	t.Helper()
	f := newStuckFixture()
	f.bead("mw-s.done", "closed", nil)
	f.bead("mw-s.open", "open", nil)
	say := func(id, text string) {
		mustDo(t, f.tracker.CommentOnStory(context.Background(), id, text))
	}
	f.bead("mw-s.default", "deferred", nil, "mw-s.done")
	say("mw-s.default", "HELD: for the Mayor to release (push triage)")
	f.bead("mw-s.filed", "deferred", nil, "mw-s.done")
	say("mw-s.filed", "HELD: filed held")
	f.bead("mw-s.silent", "deferred", nil, "mw-s.done")
	f.bead("mw-s.person", "deferred", nil, "mw-s.done")
	say("mw-s.person", "HELD: waits for Jonathan's pick of the colour")
	f.bead("mw-s.dated", "deferred", nil, "mw-s.done")
	say("mw-s.dated", "HELD: for the Mayor to release after 2026-12-25")
	f.bead("mw-s.bead", "deferred", nil, "mw-s.done")
	say("mw-s.bead", "HELD: for the Mayor to release once mw-s.open lands")
	f.bead("mw-s.waiting", "deferred", nil, "mw-s.open")
	say("mw-s.waiting", "HELD: for the Mayor to release")
	f.bead("mw-s.nowait", "deferred", nil)
	say("mw-s.nowait", "HELD: for the Mayor to release")
	f.bead("mw-s.iced", "deferred", []string{"icebox"}, "mw-s.done")
	f.bead("mw-s.grilling", "deferred", []string{"grilling"}, "mw-s.done")
	return f
}

func TestForgottenHoldsAreStoriesHeldOnlyByADefaultWithEveryWaitClosed(t *testing.T) {
	got := forgottenFixture(t).find(t).ForgottenHolds
	want := []string{"mw-s.default", "mw-s.filed", "mw-s.silent"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("forgotten holds = %v, want %v", got, want)
	}
}

// writtenHoldFixture holds the held stories the Mayor 1091's sweep found false
// alarms in the forgotten-holds line (mw-gq6.1789), each with the closed bead
// mw-s.done as its wait, worded as the real ones are, and the two that must still
// be listed.
func writtenHoldFixture(t *testing.T) *stuckFixture {
	t.Helper()
	f := newStuckFixture()
	f.bead("mw-s.done", "closed", nil)
	say := func(id, text string) {
		mustDo(t, f.tracker.CommentOnStory(context.Background(), id, text))
	}
	describe := func(id, text string) {
		mustDo(t, f.tracker.SetDescription(id, text))
	}
	titled := func(id, title string, needs ...string) {
		f.graph.Add(id, title, "deferred", "task", nil, blocks(needs...)...)
		f.tracker.AddStory("mw-s", domain.Story{ID: id, Title: title})
	}
	titled("mw-s.grill", "Grilling (parked): which colour", "mw-s.done")
	titled("mw-s.demo", "DEMO the new screen", "mw-s.done")
	titled("mw-s.demolow", "Demo of the new screen", "mw-s.done")
	titled("mw-s.hands", "Hands: sign in to the box", "mw-s.done")
	titled("mw-s.taste", "a taste", "mw-s.done")
	say("mw-s.taste", "Held by Mayor 918: a taste for the colour. His call.")
	titled("mw-s.monday", "a question", "mw-s.done")
	say("mw-s.monday", "HELD for his word. QUESTION for Monday: which colour?")
	titled("mw-s.longer", "a longer comment", "mw-s.done")
	say("mw-s.longer", "Checked the code again; nothing moved.\nHELD by the Mayor 902 until the box is back.")
	titled("mw-s.desc", "reason in the description", "mw-s.done")
	describe("mw-s.desc", "Something.\nHELD by the Mayor (427): waits for the box.")
	titled("mw-s.mayorhold", "mayor hold in the description", "mw-s.done")
	describe("mw-s.mayorhold", "MAYOR HOLD: do not release.")
	titled("mw-s.triage", "push triage", "mw-s.done")
	say("mw-s.triage", "HELD: PUSH TRIAGE of the push list, filed held for the Mayor to release")
	titled("mw-s.bare", "bare", "mw-s.done")
	describe("mw-s.bare", "A plain description of the work.")
	return f
}

func TestForgottenHoldsSkipWrittenReasonsAndNameTheDefaultsAmongThem(t *testing.T) {
	got := writtenHoldFixture(t).find(t).ForgottenHolds
	want := []string{"mw-s.bare", "mw-s.triage"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("forgotten holds = %v, want %v", got, want)
	}
}

func TestAHoldWrittenInTheDescriptionIsNotAHeldRootWithNoReason(t *testing.T) {
	f := newStuckFixture()
	f.bead("mw-s.1", "deferred", nil)
	f.bead("mw-s.2", "open", nil, "mw-s.1")
	mustDo(t, f.tracker.SetDescription("mw-s.1", "HELD by the Mayor (427): waits for the box."))
	if got := rootIDs(f.find(t)); len(got) != 0 {
		t.Errorf("roots = %v, want none: the reason is in the description", got)
	}
}
