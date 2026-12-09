package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

// changeFactory is a factory whose clock reads 2026-10-20, with the story
// mw-c.1 on the millwright rig landed on 2026-10-01: its week before is
// 2026-09-24 to 09-30 and its week after is 2026-10-02 to 10-08.
type changeFactory struct {
	t         *testing.T
	tracker   *apptest.FakeTracker
	files     *vault.Vault
	mailbox   *apptest.FakeMailbox
	snapshots *apptest.FakeMetricSnapshots
	// review, when set, is his review queue and demos waiting today.
	review *reviewCounts
	now    time.Time
	n      int
}

func newChangeFactory(t *testing.T) *changeFactory {
	t.Helper()
	return &changeFactory{
		t: t, tracker: apptest.NewFakeTracker(), files: vault.New(t.TempDir()),
		mailbox: apptest.NewFakeMailbox(), snapshots: &apptest.FakeMetricSnapshots{},
		now: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC),
	}
}

// story files a story of a rig, with acceptance criteria.
func (f *changeFactory) story(id, title, rig, acceptance string) {
	f.t.Helper()
	f.tracker.AddStory("", domain.Story{ID: id, Title: title, Overrides: domain.Path{Rig: rig, Host: "laptop", Model: "sonnet"}})
	if err := f.tracker.SetAcceptance(id, acceptance); err != nil {
		f.t.Fatal(err)
	}
	if err := f.tracker.SetUpdated(id, f.now); err != nil {
		f.t.Fatal(err)
	}
}

// rows puts landed and refused ledger rows of a rig on a day.
func (f *changeFactory) rows(day, rig string, landed, refused int) {
	f.t.Helper()
	at, err := time.Parse(application.LedgerDate, day)
	if err != nil {
		f.t.Fatal(err)
	}
	for i := 0; i < landed+refused; i++ {
		f.n++
		id := "row-" + rig + "-" + day + "-" + string(rune('a'+i))
		outcome := "landed on main"
		if i >= landed {
			outcome = application.NotLanded(application.Reason("tests-fail"), "red")
		}
		f.story(id, "Row "+id, rig, "")
		f.ledger(at, id, outcome)
	}
}

func (f *changeFactory) ledger(at time.Time, id, outcome string) {
	f.t.Helper()
	line := application.LedgerLine{When: at, StoryID: id, Title: "The story " + id, Outcome: outcome,
		Path: domain.Path{Model: "sonnet", Effort: "high"}}.String()
	if err := f.files.AppendToLedger(context.Background(), "builder", line); err != nil {
		f.t.Fatal(err)
	}
}

// change files the millwright story mw-c.1 and lands it on day.
func (f *changeFactory) change(acceptance, day string) {
	f.t.Helper()
	f.story("mw-c.1", "Make refusals rarer", "millwright", acceptance)
	at, err := time.Parse(application.LedgerDate, day)
	if err != nil {
		f.t.Fatal(err)
	}
	f.ledger(at, "mw-c.1", "landed on main")
}

func (f *changeFactory) report(withWrites bool) (application.FactoryReportResult, string) {
	f.t.Helper()
	var out strings.Builder
	report := application.FactoryReport{
		Tracker: f.tracker, Files: f.files, Seat: "builder", Benchmarks: &apptest.FakeBenchmarks{},
		Now: func() time.Time { return f.now }, Out: &out,
	}
	report.History = f.snapshots
	if f.review != nil {
		report.Review = f.review
	}
	if withWrites {
		report.Notes, report.Mailbox, report.Snapshots = f.tracker, f.mailbox, f.snapshots
	}
	result, err := report.Run(context.Background())
	if err != nil {
		f.t.Fatalf("mw report failed: %v", err)
	}
	return result, out.String()
}

func TestAChangeThatMovedItsMetricTheWrongWayPastTheBandIsWorse(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1) // before: 1 of 5 refused, 20%
	f.rows("2026-10-05", "lampas", 2, 2) // after: 2 of 4 refused, 50%
	f.change("1. It works.\n2. Expect: refusals down", "2026-10-01")

	result, printed := f.report(false)
	if len(result.Changes) != 1 || result.Changes[0].Verdict != application.ChangeWorse {
		t.Fatalf("changes %+v, want one WORSE", result.Changes)
	}
	for _, want := range []string{"FACTORY CHANGES", "10%", "Make refusals rarer (mw-c.1)", "Expect: refusals down", "20% → 50%", "WORSE"} {
		if !strings.Contains(printed, want) {
			t.Errorf("the report does not say %q:\n%s", want, printed)
		}
	}
	for _, line := range strings.Split(printed, "\n") {
		if len([]rune(line)) > application.ReportWidth {
			t.Errorf("a line is wider than %d columns: %q", application.ReportWidth, line)
		}
	}
}

func TestAChangeIsBetterLevelOrWorseOnlyPastTheBand(t *testing.T) {
	for _, c := range []struct {
		name, acceptance string
		beforeL, beforeR int
		afterL, afterR   int
		verdict          string
	}{
		{"down and fell", "Expect: refusals down", 4, 1, 5, 0, application.ChangeKept},
		{"down and rose", "Expect: refusals down", 4, 1, 3, 2, application.ChangeWorse},
		{"up and fell", "Expect: refusals up", 3, 2, 4, 1, application.ChangeWorse},
		{"up and rose", "Expect: refusals up", 4, 1, 3, 2, application.ChangeKept},
		{"level", "Expect: refusals down", 4, 1, 4, 1, application.ChangeKept},
		{"none is never worse", "Expect: none, because a doc", 4, 1, 1, 4, application.ChangeNone},
		{"no Expect named", "1. It works.", 4, 1, 1, 4, application.ChangeNoExpect},
		{"no landings after", "Expect: attempts/landing down", 4, 1, 0, 0, application.ChangeNoData},
	} {
		f := newChangeFactory(t)
		f.rows("2026-09-27", "lampas", c.beforeL, c.beforeR)
		f.rows("2026-10-05", "lampas", c.afterL, c.afterR)
		f.change(c.acceptance, "2026-10-01")
		result, _ := f.report(false)
		if len(result.Changes) != 1 || result.Changes[0].Verdict != c.verdict {
			t.Errorf("%s: changes %+v, want the verdict %q", c.name, result.Changes, c.verdict)
		}
	}
}

func TestTheWorseBandIsTenPercentOfTheWeekBefore(t *testing.T) {
	if application.ChangeBand != 0.10 {
		t.Fatalf("the band is %v, the story says 10%%", application.ChangeBand)
	}
	// Attempts per landing: 1.00 the week before; with ten landings after, one
	// that took two attempts is 1.10, on the band, and two is 1.20, past it.
	for slow, verdict := range map[int]string{1: application.ChangeKept, 2: application.ChangeWorse} {
		f := newChangeFactory(t)
		f.rows("2026-09-27", "lampas", 10, 0)
		f.rows("2026-10-05", "lampas", 10, 0)
		for i := 0; i < slow; i++ {
			id := "row-lampas-2026-10-05-" + string(rune('a'+i))
			if err := f.tracker.SetStoryMetadata(context.Background(), id, map[string]string{application.AttemptsField: "2"}); err != nil {
				t.Fatal(err)
			}
		}
		f.change("Expect: attempts/landing down", "2026-10-01")
		result, printed := f.report(false)
		if len(result.Changes) != 1 || result.Changes[0].Verdict != verdict {
			t.Errorf("%d slow landings: changes %+v, want %q\n%s", slow, result.Changes, verdict, printed)
		}
	}
}

func TestAChangeLessThanAWeekOldIsTooSoon(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-10-15", "lampas", 4, 1)
	f.change("Expect: refusals down", "2026-10-17") // the week after runs to 10-24
	result, printed := f.report(false)
	if len(result.Changes) != 1 || result.Changes[0].Verdict != application.ChangeTooSoon {
		t.Fatalf("changes %+v, want one too soon", result.Changes)
	}
	if !strings.Contains(printed, "too soon") {
		t.Errorf("the report does not say too soon:\n%s", printed)
	}
}

func TestOnlyMillwrightLandingsOfTheLastThirtyDaysAreChanges(t *testing.T) {
	f := newChangeFactory(t)
	f.story("lampas-x", "A lampas feature", "lampas", "Expect: refusals down")
	f.ledger(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), "lampas-x", "landed on main")
	f.story("mw-old", "Long ago", "millwright", "Expect: refusals down")
	f.ledger(time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC), "mw-old", "landed on main")
	f.story("mw-new", "In window", "millwright", "Expect: refusals down")
	f.ledger(time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC), "mw-new", "landed on main")
	result, _ := f.report(false)
	if len(result.Changes) != 1 || result.Changes[0].Story != "mw-new" {
		t.Errorf("changes %+v, want only mw-new", result.Changes)
	}
}

func TestAWorseChangeWritesOneEventToTheMayorOnce(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 2, 2)
	f.change("Expect: refusals down", "2026-10-01")

	f.report(true)
	f.report(true)
	inbox, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil || len(inbox) != 1 {
		t.Fatalf("the Mayor's inbox holds %d messages (%v), want 1", len(inbox), err)
	}
	for _, want := range []string{"Make refusals rarer", "mw-c.1", "refusals", "20%", "50%"} {
		if !strings.Contains(inbox[0].Subject+inbox[0].Body, want) {
			t.Errorf("the message does not say %q: %+v", want, inbox[0])
		}
	}
}

func TestAChangeThatIsNotWorseWritesNoEvent(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 5, 0)
	f.change("Expect: refusals down", "2026-10-01")
	f.report(true)
	if inbox, _ := f.mailbox.Inbox(context.Background(), application.MayorMailbox); len(inbox) != 0 {
		t.Errorf("the Mayor was written to for a change that got better: %+v", inbox)
	}
}

func TestAReportWithNoWritersWritesNoEventAndNoSnapshot(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 2, 2)
	f.change("Expect: refusals down", "2026-10-01")
	f.report(false)
	if inbox, _ := f.mailbox.Inbox(context.Background(), application.MayorMailbox); len(inbox) != 0 {
		t.Errorf("a plain report wrote to the Mayor: %+v", inbox)
	}
	if got := f.snapshots.All(); len(got) != 0 {
		t.Errorf("a plain report took a snapshot: %+v", got)
	}
}

func TestOneSnapshotADayOfTheKeyMetricsIsKept(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-10-16", "lampas", 3, 1) // inside the week to 2026-10-20
	f.rows("2026-10-01", "lampas", 9, 9) // outside it

	f.report(true)
	f.report(true)
	got := f.snapshots.All()
	if len(got) != 1 {
		t.Fatalf("two reports on one day left %d snapshots, want 1: %+v", len(got), got)
	}
	s := got[0]
	if s.Day != "2026-10-20" || s.Landed != 3 || s.Refused != 1 || s.RefusalRate != 25 {
		t.Errorf("snapshot %+v, want 2026-10-20 with 3 landed, 1 refused, 25%%", s)
	}

	f.now = f.now.AddDate(0, 0, 1)
	f.report(true)
	if got := f.snapshots.All(); len(got) != 2 || got[0].Day != "2026-10-20" || got[1].Day != "2026-10-21" {
		t.Errorf("the next day's report left %+v, want the two days in order", got)
	}
}

func TestAChangeIsJudgedOnlyOnceFourteenDaysHavePassed(t *testing.T) {
	for _, c := range []struct {
		landed, verdict string
	}{
		{"2026-10-10", application.ChangeTooSoon}, // ten days: past the old week, not yet 14
		{"2026-10-06", application.ChangeTooSoon}, // the 14 days after run to 10-20, today
		{"2026-10-05", application.ChangeWorse},   // the 14 days after ended 10-19
	} {
		f := newChangeFactory(t)
		at, _ := time.Parse(application.LedgerDate, c.landed)
		f.rows(at.AddDate(0, 0, -3).Format(application.LedgerDate), "lampas", 4, 1)
		f.rows(at.AddDate(0, 0, 3).Format(application.LedgerDate), "lampas", 2, 2)
		f.change("Expect: refusals down", c.landed)
		result, printed := f.report(false)
		if len(result.Changes) != 1 || result.Changes[0].Verdict != c.verdict {
			t.Errorf("landed %s: changes %+v, want %q\n%s", c.landed, result.Changes, c.verdict, printed)
		}
	}
}

func TestEveryJudgedChangePrintsItsVerdict(t *testing.T) {
	for _, c := range []struct {
		name, acceptance string
		beforeL, beforeR int
		afterL, afterR   int
		want             string
	}{
		{"kept, moved the right way", "Expect: refusals down", 4, 1, 5, 0, "20% → 0% (-100%): KEPT"},
		{"kept, level", "Expect: refusals down", 4, 1, 4, 1, "20% → 20% (+0%): KEPT"},
		{"worse", "Expect: refusals down", 4, 1, 2, 2, "20% → 50% (+150%): WORSE"},
		{"none", "Expect: none, because a doc", 4, 1, 2, 2, "NONE: no metric to judge"},
	} {
		f := newChangeFactory(t)
		f.rows("2026-09-27", "lampas", c.beforeL, c.beforeR)
		f.rows("2026-10-05", "lampas", c.afterL, c.afterR)
		f.change(c.acceptance, "2026-10-01")
		_, printed := f.report(false)
		if !strings.Contains(printed, c.want) {
			t.Errorf("%s: the report does not say %q:\n%s", c.name, c.want, printed)
		}
	}
}

func TestAWorseChangeWithNoFixIsACheapWin(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 2, 2)
	f.change("Expect: refusals down", "2026-10-01")

	result, printed := f.report(false)
	var win *application.CheapWin
	for i := range result.CheapWins {
		if result.CheapWins[i].Rule == application.WinWorseChange {
			win = &result.CheapWins[i]
		}
	}
	if win == nil || !win.Shown || len(win.IDs) != 1 || win.IDs[0] != "mw-c.1" {
		t.Fatalf("cheap wins %+v, want one shown naming mw-c.1", result.CheapWins)
	}
	want := "1. mw-c.1 made refusals worse: file a fix (Fixes: mw-c.1)"
	if !strings.Contains(printed, want) {
		t.Errorf("CHEAP WINS does not say %q:\n%s", want, printed)
	}

	// A story that names it as its fix takes it off the list.
	f.story("mw-fix", "Undo the refusals", "millwright", "1. Refusals fall back.\nFixes: mw-c.1\nExpect: refusals down")
	result, printed = f.report(false)
	for _, w := range result.CheapWins {
		if w.Rule == application.WinWorseChange {
			t.Errorf("a WORSE change with a story fixing it is still a cheap win: %+v\n%s", w, printed)
		}
	}
}

func TestAKeptChangeIsNoCheapWin(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 5, 0)
	f.change("Expect: refusals down", "2026-10-01")
	result, _ := f.report(false)
	for _, w := range result.CheapWins {
		if w.Rule == application.WinWorseChange {
			t.Errorf("a KEPT change is a cheap win: %+v", w)
		}
	}
}

// reviewCounts is the DAMPERS counts of his time as a report reads them.
type reviewCounts struct{ queue, demos int }

func (r *reviewCounts) DamperCounts(context.Context) (application.DampersReport, error) {
	return application.DampersReport{Counts: application.DamperCounts{ReviewQueue: r.queue, DemosWaiting: r.demos}}, nil
}

// snapshotOn keeps a day's snapshot with his time counts, as an earlier report send did.
func (f *changeFactory) snapshotOn(day string, queue, demos float64) {
	f.t.Helper()
	if err := f.snapshots.Append(context.Background(), application.MetricSnapshot{Day: day, ReviewQueue: &queue, DemosWaiting: &demos}); err != nil {
		f.t.Fatal(err)
	}
}

// His time is read from the daily snapshots: the mean of those in the 14 days
// before the landing day against the mean of those in the 14 days after it.
func TestAChangeIsJudgedOnHisTimeFromTheMeanOfTheDailySnapshots(t *testing.T) {
	for _, c := range []struct {
		name, acceptance string
		counts           []float64 // on 09-25, 09-28 (before) and 10-03, 10-06 (after)
		verdict, printed string
	}{
		{"queue fell", "Expect: review queue down", []float64{6, 8, 3, 5}, application.ChangeKept, "7.0 → 4.0 (-43%): KEPT"},
		{"queue rose", "Expect: review queue down", []float64{3, 5, 6, 8}, application.ChangeWorse, "4.0 → 7.0 (+75%): WORSE"},
		{"queue held in the band", "Expect: review queue down", []float64{10, 10, 10, 10}, application.ChangeKept, "10.0 → 10.0 (+0%): KEPT"},
		{"demos rose", "Expect: demos waiting down", []float64{1, 1, 4, 4}, application.ChangeWorse, "1.0 → 4.0 (+300%): WORSE"},
	} {
		f := newChangeFactory(t)
		metric := func(day string, v float64) {
			if c.acceptance == "Expect: demos waiting down" {
				f.snapshotOn(day, 0, v)
			} else {
				f.snapshotOn(day, v, 0)
			}
		}
		for i, day := range []string{"2026-09-25", "2026-09-28", "2026-10-03", "2026-10-06"} {
			metric(day, c.counts[i])
		}
		f.snapshotOn("2026-10-01", 99, 99) // the landing day is in neither
		f.snapshotOn("2026-09-10", 99, 99) // nor is a day before the 14
		f.snapshotOn("2026-10-16", 99, 99) // nor one after
		f.change(c.acceptance, "2026-10-01")
		result, printed := f.report(false)
		if len(result.Changes) != 1 || result.Changes[0].Verdict != c.verdict {
			t.Errorf("%s: changes %+v, want %q\n%s", c.name, result.Changes, c.verdict, printed)
		}
		if !strings.Contains(printed, c.printed) {
			t.Errorf("%s: the report does not say %q:\n%s", c.name, c.printed, printed)
		}
	}
}

func TestAChangeOnHisTimeWithNoSnapshotsOnOneSideHasNoData(t *testing.T) {
	f := newChangeFactory(t)
	f.snapshotOn("2026-09-27", 6, 1) // none after
	f.change("Expect: review queue down", "2026-10-01")
	result, _ := f.report(false)
	if len(result.Changes) != 1 || result.Changes[0].Verdict != application.ChangeNoData {
		t.Errorf("changes %+v, want no data", result.Changes)
	}
}

func TestTheReportPrintsHisTimeForTheWholeFactoryAndKeepsItInTheDailySnapshot(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-10-16", "lampas", 3, 1)
	f.review = &reviewCounts{queue: 5, demos: 0}
	result, printed := f.report(true)
	if result.Review == nil || result.Review.Queue != 5 || result.Review.DemosWaiting != 0 {
		t.Fatalf("review %+v, want a queue of 5 and no demos waiting", result.Review)
	}
	for _, want := range []string{"HIS TIME", "  review queue 5 (limit 8)\n", "  demos waiting 0 (7 days or more)\n"} {
		if !strings.Contains(printed, want) {
			t.Errorf("the report does not say %q:\n%s", want, printed)
		}
	}
	got := f.snapshots.All()
	if len(got) != 1 || got[0].ReviewQueue == nil || *got[0].ReviewQueue != 5 || got[0].DemosWaiting == nil || *got[0].DemosWaiting != 0 {
		t.Errorf("snapshots %+v, want one with a review queue of 5 and 0 demos waiting", got)
	}
	data, err := json.Marshal(got[0])
	if err != nil || !strings.Contains(string(data), `"review_queue":5`) || !strings.Contains(string(data), `"demos_waiting":0`) {
		t.Errorf("the snapshot as JSON is %s (%v), want review_queue and demos_waiting", data, err)
	}
	if summary := result.Summary(); !strings.Contains(summary, "review queue 5") {
		t.Errorf("the summary does not say the review queue:\n%s", summary)
	}
}

func TestAReportWithNoReviewCountsLeavesHisTimeOut(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-10-16", "lampas", 3, 1)
	result, printed := f.report(true)
	if result.Review != nil || strings.Contains(printed, "HIS TIME") {
		t.Errorf("review %+v printed:\n%s", result.Review, printed)
	}
	if got := f.snapshots.All(); len(got) != 1 || got[0].ReviewQueue != nil || got[0].DemosWaiting != nil {
		t.Errorf("snapshots %+v, want his time left out", got)
	}
}

// A rate is judged past an absolute floor as well as the relative band, so one
// point on a rate near 10% is not an alarm (mw-gq6.1320).
func TestARateIsWorseOnlyPastTheFloorInPointsAsWellAsTheBand(t *testing.T) {
	if application.ChangeRateFloor < 2 {
		t.Fatalf("the floor is %v points, the story says at least 2", application.ChangeRateFloor)
	}
	for _, c := range []struct {
		name             string
		beforeL, beforeR int
		afterL, afterR   int
		verdict          string
	}{
		{"10% to 11% is held", 90, 10, 89, 11, application.ChangeKept},
		{"8% to 9% is a point past the 10% band, and held", 92, 8, 91, 9, application.ChangeKept},
		{"10% to 12% is two points, on the floor, and held", 90, 10, 88, 12, application.ChangeKept},
		{"10% to 13% is worse", 90, 10, 87, 13, application.ChangeWorse},
	} {
		f := newChangeFactory(t)
		f.rows("2026-09-27", "lampas", c.beforeL, c.beforeR)
		f.rows("2026-10-05", "lampas", c.afterL, c.afterR)
		f.change("Expect: refusals down", "2026-10-01")
		result, _ := f.report(false)
		if len(result.Changes) != 1 || result.Changes[0].Verdict != c.verdict {
			t.Errorf("%s: changes %+v, want the verdict %q", c.name, result.Changes, c.verdict)
		}
	}
}

func TestTheChangesHeaderSaysTheFloorBesideTheBand(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 5, 0)
	f.change("Expect: refusals down", "2026-10-01")
	_, printed := f.report(false)
	if !strings.Contains(printed, "WORSE past a 10% band\n  and, for a rate, past 2 points\n") {
		t.Errorf("the header does not say the floor beside the band:\n%s", printed)
	}
}

func TestChangesLandedTheSameDayOnTheSameMetricAreOneMailThatNamesThemAll(t *testing.T) {
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 4, 1)
	f.rows("2026-10-05", "lampas", 2, 2)
	f.change("Expect: refusals down", "2026-10-01")
	f.story("mw-c.2", "Make refusals rarer still", "millwright", "Expect: refusals down")
	f.ledger(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), "mw-c.2", "landed on main")
	// A third change of the same day that expects another metric is its own mail.
	f.story("mw-c.3", "Make attempts fewer", "millwright", "Expect: attempts/landing down")
	f.ledger(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), "mw-c.3", "landed on main")

	f.report(true)
	f.report(true)
	inbox, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	var refusals []string
	for _, m := range inbox {
		if strings.Contains(m.Subject, "refusals") {
			refusals = append(refusals, m.Subject+"\n"+m.Body)
		}
	}
	if len(refusals) != 1 {
		t.Fatalf("the Mayor got %d mails on refusals, want 1: %+v", len(refusals), inbox)
	}
	for _, want := range []string{"mw-c.1", "mw-c.2", "Make refusals rarer", "Make refusals rarer still", "20%", "50%"} {
		if !strings.Contains(refusals[0], want) {
			t.Errorf("the one mail does not say %q:\n%s", want, refusals[0])
		}
	}
	if strings.Contains(refusals[0], "mw-c.3") {
		t.Errorf("the mail names a change of another metric:\n%s", refusals[0])
	}
}

// A day's key metrics, kept in metrics/factory.jsonl, are committed in the vault
// the day they are kept, so that the sync carries them to the other hosts and
// leaves the vault clean (mw-gq6.1462).
func TestTheDaysKeyMetricsKeptAreCommittedInTheVault(t *testing.T) {
	f := newChangeFactory(t)
	committer := &apptest.FakeVaultFiles{}
	var out strings.Builder
	report := application.FactoryReport{
		Tracker: f.tracker, Files: f.files, Seat: "builder", Benchmarks: &apptest.FakeBenchmarks{},
		Now: func() time.Time { return f.now }, Out: &out,
		Notes: f.tracker, Mailbox: f.mailbox, Snapshots: f.snapshots, History: f.snapshots,
		Vault: committer,
	}
	if _, err := report.Run(context.Background()); err != nil {
		t.Fatalf("mw report failed: %v", err)
	}
	commits := committer.Commits()
	if len(commits) != 1 || len(commits[0].Paths) != 1 || commits[0].Paths[0] != application.MetricsFile {
		t.Fatalf("commits %+v, want one of %s", commits, application.MetricsFile)
	}

	// The same day's snapshot is kept once, and committed once.
	if _, err := report.Run(context.Background()); err != nil {
		t.Fatalf("mw report failed: %v", err)
	}
	if got := len(committer.Commits()); got != 1 {
		t.Fatalf("%d commits after a second report of the day, want 1", got)
	}
}

// swingFactory has six millwright changes that expect refusals down, two on each
// of 2026-10-03, 10-04 and 10-05, with a quiet week before them and a bad one
// after: the whole factory's refusals rise, and each change would read WORSE
// on its own.
func swingFactory(t *testing.T) *changeFactory {
	t.Helper()
	f := newChangeFactory(t)
	f.rows("2026-09-27", "lampas", 9, 1)
	f.rows("2026-10-10", "lampas", 1, 4)
	for i, day := range []string{"2026-10-03", "2026-10-03", "2026-10-04", "2026-10-04", "2026-10-05", "2026-10-05"} {
		id := "mw-s." + string(rune('1'+i))
		f.story(id, "Change "+id, "millwright", "Expect: refusals down")
		at, err := time.Parse(application.LedgerDate, day)
		if err != nil {
			t.Fatal(err)
		}
		f.ledger(at, id, "landed on main")
	}
	return f
}

func TestSwingSixChangesOnThreeNeighbouringDaysReadSwingAndALoneOneReadsWorse(t *testing.T) {
	expect := domain.Expect{Metric: "dispatch-to-landing", Direction: "down"}
	before, after := 4680.0, 8760.0
	worse := func(id, day string) application.FactoryChange {
		return application.FactoryChange{Story: id, Landed: day, Expect: expect, Before: &before, After: &after, Verdict: application.ChangeWorse}
	}
	changes := []application.FactoryChange{
		worse("mw-a.1", "2026-11-21"), worse("mw-a.2", "2026-11-21"), worse("mw-a.3", "2026-11-21"),
		worse("mw-a.4", "2026-11-22"), worse("mw-a.5", "2026-11-22"), worse("mw-a.6", "2026-11-23"),
		worse("mw-lone", "2026-12-13"), // 20 days apart
	}
	application.MarkSwings(changes)
	for _, c := range changes[:6] {
		if c.Verdict != application.ChangeSwing {
			t.Errorf("%s reads %s, want SWING", c.Story, c.Verdict)
		}
	}
	if changes[6].Verdict != application.ChangeWorse {
		t.Errorf("the change 20 days apart reads %s, want WORSE", changes[6].Verdict)
	}

	// Two alone still read WORSE; so do changes of another Expect, or ones past 3 days.
	two := []application.FactoryChange{worse("mw-b.1", "2026-11-21"), worse("mw-b.2", "2026-11-22")}
	other := worse("mw-b.3", "2026-11-22")
	other.Expect = domain.Expect{Metric: "refusals", Direction: "down"}
	far := worse("mw-b.4", "2026-11-27")
	two = append(two, other, far)
	application.MarkSwings(two)
	for _, c := range two {
		if c.Verdict != application.ChangeWorse {
			t.Errorf("%s reads %s, want WORSE", c.Story, c.Verdict)
		}
	}
}

func TestSwingFactoryChangesPrintsASwingOnceAfterTheChanges(t *testing.T) {
	f := swingFactory(t)
	result, printed := f.report(false)
	for _, c := range result.Changes {
		if c.Verdict != application.ChangeSwing {
			t.Fatalf("%s reads %s, want SWING: %+v", c.Story, c.Verdict, result.Changes)
		}
	}
	section := printed[strings.Index(printed, "FACTORY CHANGES"):]
	if n := strings.Count(section, ": SWING"); n != 6 {
		t.Errorf("%d changes print SWING, want 6:\n%s", n, section)
	}
	if strings.Contains(section, ": WORSE") {
		t.Errorf("a change of the swing still prints WORSE:\n%s", section)
	}
	flat := strings.Join(strings.Fields(section), " ")
	if n := strings.Count(flat, "one swing of the whole factory, not judged change by change"); n != 1 {
		t.Fatalf("the swing is said %d times, want once:\n%s", n, section)
	}
	for _, want := range []string{"SWING refusals:", "6 changes landed 2026-10-03, 2026-10-04, 2026-10-05"} {
		if !strings.Contains(flat, want) {
			t.Errorf("the swing line does not say %q:\n%s", want, section)
		}
	}
	// It comes after the last change.
	if strings.LastIndex(section, "escaped bugs") > strings.Index(section, "one swing of the whole factory") {
		t.Errorf("the swing is printed before the last change:\n%s", section)
	}
	for _, line := range strings.Split(printed, "\n") {
		if len([]rune(line)) > application.ReportWidth {
			t.Errorf("a line is wider than %d columns: %q", application.ReportWidth, line)
		}
	}
}

func TestSwingCheapWinsAsksOneQuestionAndNoFixPerChange(t *testing.T) {
	f := swingFactory(t)
	result, printed := f.report(false)
	var wins []application.CheapWin
	for _, w := range result.CheapWins {
		if w.Rule == application.WinWorseChange {
			wins = append(wins, w)
		}
	}
	if len(wins) != 1 || len(wins[0].IDs) != 6 || !wins[0].Shown {
		t.Fatalf("cheap wins %+v, want one shown win naming the six", result.CheapWins)
	}
	text := wins[0].Text
	for _, want := range []string{"refusals went 10% -> ", " in the days after 2026-10-03: find the cause; 6 changes share it: mw-s.1 mw-s.2 mw-s.3 mw-s.4 mw-s.5 mw-s.6"} {
		if !strings.Contains(text, want) {
			t.Errorf("the win does not say %q: %s", want, text)
		}
	}
	if strings.Contains(text, "file a fix") || strings.Contains(printed, "made refusals worse") {
		t.Errorf("a change of the swing is asked a fix story of its own:\n%s", printed)
	}
	if !strings.Contains(strings.Join(strings.Fields(printed[strings.Index(printed, "CHEAP WINS"):]), " "), "mw-s.6") {
		t.Errorf("CHEAP WINS does not print the swing's ids:\n%s", printed)
	}

	// A story that names one change of the swing as its fix takes the question off the list.
	f.story("mw-fix", "Find the cause", "millwright", "1. Found.\nFixes: mw-s.1\nExpect: refusals down")
	result, _ = f.report(false)
	for _, w := range result.CheapWins {
		if w.Rule == application.WinWorseChange {
			t.Errorf("a swing with a fix story is still a cheap win: %+v", w)
		}
	}
}

func TestSwingMailsTheMayorOnceNotOnceADay(t *testing.T) {
	f := swingFactory(t)
	f.report(true)
	f.report(true)
	inbox, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 {
		t.Fatalf("the Mayor got %d mails for the swing of six, want 1: %+v", len(inbox), inbox)
	}
	for _, want := range []string{"mw-s.1", "mw-s.6", "refusals", "one swing"} {
		if !strings.Contains(inbox[0].Subject+inbox[0].Body, want) {
			t.Errorf("the mail does not say %q:\n%s\n%s", want, inbox[0].Subject, inbox[0].Body)
		}
	}
}

func TestSwingANoteMadeForOneChangeOfTheSwingKeepsTheMailBack(t *testing.T) {
	f := swingFactory(t)
	if err := f.tracker.SetNote(context.Background(), application.ChangeWorseKey("mw-s.2"), "2026-10-19"); err != nil {
		t.Fatal(err)
	}
	f.report(true)
	inbox, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 0 {
		t.Fatalf("the Mayor got %d mails for a swing already told of, want none: %+v", len(inbox), inbox)
	}
}
