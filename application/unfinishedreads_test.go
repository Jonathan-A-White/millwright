package application_test

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2281: a list of every bead ever filed times out on a loaded host, so a
// reader that needs no closed story reads only the unfinished ones. Each test
// here gives its reader a tracker that fails any read of the whole list.

func TestClosedEpicsReadsNoClosedStories(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-old", domain.Path{Rig: "lampas", Branch: "main"})
	tracker.AddStory("mw-old", domain.Story{ID: "mw-old.1", Title: "A bug"})
	tracker.AddStory("mw-old", domain.Story{ID: "mw-old.2", Title: "Finished"})
	mustDo(t, tracker.SetStatus("mw-old.2", apptest.StatusClosed))
	tracker.ShutEpic("mw-old", "moved on")

	found, err := application.ClosedEpicsWithOpenChildren(context.Background(), noReadOfAllStories{FakeTracker: tracker, t: t}, tracker)

	if err != nil || len(found) != 1 || found[0].ID != "mw-old" || found[0].Open != 1 {
		t.Errorf("expected mw-old named with 1 open child, got %+v (%v)", found, err)
	}
}

func TestAKeptBranchIsNumberedByTheStorysAttemptReadByItsID(t *testing.T) {
	r := aBoxWithWork(aheadTree)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-5r3p30", domain.Path{Rig: "millwright", Branch: "main"})
	tracker.AddStory("mw-5r3p30", domain.Story{ID: aheadTree.Story, Title: "A story"})
	mustDo(t, tracker.SetStoryMetadata(context.Background(), aheadTree.Story, map[string]string{application.AttemptsField: "3"}))
	r.check.Stories = noReadOfAllStories{FakeTracker: tracker, t: t}

	if _, err := r.check.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	if want := []string{aheadTree.Story + "/" + application.BundleFileName(3)}; !slices.Equal(r.box.bundled, want) {
		t.Errorf("expected the bundle %v, got %v", want, r.box.bundled)
	}
}

func TestADestroyedBoxIsRepathedWithNoReadOfClosedStories(t *testing.T) {
	now := time.Date(2026, 10, 17, 22, 0, 0, 0, time.UTC)
	tracker := pathedStories(t)
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-10", Boxes: []application.CloudBox{{Name: "cloud1", Up: now.Add(-time.Hour)}}}}

	report, err := application.CloudCheck{
		Work: tracker, Stories: noReadOfAllStories{FakeTracker: tracker, t: t}, Provider: &apptest.FakeCloud{}, Book: book, Host: "desktop",
		Plan: cloudPlan, Now: func() time.Time { return now },
	}.Down(context.Background(), "cloud1")

	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"mw-c.1": domain.HostAuto, "mw-c.2": "cloud1", "mw-c.3": "cloud2", "mw-c.4": "cloud1"} {
		if got := hostOf(t, tracker, id); got != want {
			t.Errorf("expected %s on host %s, got %s\n%s", id, want, got, report)
		}
	}
}

func TestFoldReadsNoClosedStories(t *testing.T) {
	tracker := foldTracker(t)
	want, wantText := runFold(t, tracker, 2)
	var out bytes.Buffer

	got, err := application.Fold{Tracker: noReadOfAllStories{FakeTracker: tracker, t: t}, Rig: "lampas", Min: 2, Out: &out}.Run(context.Background())

	if err != nil || out.String() != wantText || got.Bugs != want.Bugs || len(want.Groups) == 0 {
		t.Errorf("expected the fold list unchanged (%d bugs):\n%s\ngot %d bugs (%v):\n%s", want.Bugs, wantText, got.Bugs, err, out.String())
	}
}

func TestTheSleepBundlesFoldListReadsNoClosedStories(t *testing.T) {
	gather := gatherFixture()
	gather.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `{"id":"mw-e.1","type":"task","status":"open","rig":"lampas","labels":["bug"],"p":1}`+"\n")
		return err
	}
	gather.Stories = noReadOfAllStories{FakeTracker: foldTracker(t), t: t}

	bundle, err := gather.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16", Deep: true})

	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, part := range bundle {
		all.WriteString(part.Text)
	}
	if !strings.Contains(all.String(), "class:stale-state") {
		t.Errorf("expected lampas's fold group in the bundle, got:\n%s", all.String())
	}
}

// A main-red carrier that waits on a closed story carries as before.
func TestMainRedCarrierIsFoundWithNoReadOfClosedStories(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", theSourceStory())
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.8", Title: "Finished"})
	mustDo(t, tracker.SetStatus("mw-x.8", apptest.StatusClosed))
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.9", Title: "[bug] TestA and TestB fail"})
	mustDo(t, tracker.SetDescription("mw-x.9", "TestA and TestB fail on main."))
	tracker.Needs("mw-x.9", "mw-x.8")
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	landing := &aMainLanding{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}

	report, err := application.Next{
		Tracker: noReadOfAllStories{FakeTracker: tracker, t: t}, Vault: vault, Worktrees: landing, Landing: landing,
		Checks: twoFailingTests{}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		NamedChecks: &namedTestsThat{run: failingOnMain("--- FAIL: TestA (0.01s)\n--- FAIL: TestB (0.01s)\nFAIL\n")},
		LoadWait:    func(context.Context, time.Duration) error { return nil },
		Seat:        "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")

	if report.MainRed == nil || report.MainRed.Bug != "mw-x.9" {
		t.Fatalf("expected the story held on mw-x.9, got %q (%v) %+v", report.Reason, err, report.MainRed)
	}
}

func TestCarriersOfACutRunAreFoundWithNoReadOfClosedStories(t *testing.T) {
	got := aCutRunThrough(t, func(tracker *apptest.FakeTracker) application.WorkTracker {
		return noReadOfAllStories{FakeTracker: tracker, t: t}
	}, nil,
		aBugWithFiles("mw-b.1", "tests/unit/memorize-screen.test.tsx"),
		aBugWithFiles("mw-b.2", "features/steps/cross-references-back.steps.tsx"),
	)

	if got.err != nil || got.report.MainRed == nil || got.report.MainRed.Bug != "mw-b.1+mw-b.2" {
		t.Fatalf("expected the story held on both bugs, got %q (%v) %+v", got.report.Reason, got.err, got.report.MainRed)
	}
}

func TestTheOpenCodemapTrimBugIsFoundWithNoReadOfClosedStories(t *testing.T) {
	tracker := aCodemapTracker()
	reading := noReadOfAllStories{FakeTracker: tracker, t: t}
	for _, land := range []struct {
		id    string
		bytes int
	}{{"mw-x.1", 7800}, {"mw-x.2", 8300}} {
		report, err := closeOutWithMap(t, reading, land.id, 0, &aCodemapGate{runs: []application.Checked{passingGate, overTheCap(land.bytes)}})
		if err != nil || !report.Landed {
			t.Fatalf("expected %s landed, got %v and %+v", land.id, err, report)
		}
	}

	bugs := trimBugs(t, tracker)
	if len(bugs) != 1 || !strings.Contains(bugs[0].Description, "Also after mw-x.2: 8300 bytes") {
		t.Errorf("expected the one trim bug told of the second landing, got %+v", bugs)
	}
}

func TestTesterFilingFindsAnOpenTwinWithNoReadOfClosedStories(t *testing.T) {
	tracker, rules := testerFileEpic(t)
	reading := noReadOfAllStories{FakeTracker: tracker, t: t}
	first, err := application.TesterFiler{Tracker: reading, Rules: rules}.File(context.Background(), "mw-e.2", testerFinding())
	if err != nil || first.ID == "" {
		t.Fatalf("expected the finding filed, got %+v (%v)", first, err)
	}

	second, err := application.TesterFiler{Tracker: reading, Rules: rules}.File(context.Background(), "mw-e.2", testerFinding())

	if err != nil || second.Duplicate != first.ID {
		t.Errorf("expected the second finding named a duplicate of %s, got %+v (%v)", first.ID, second, err)
	}
}

// mw-gq6.2282: the plan knows no wait of a closed bead, so the dry run says
// that a cycle through one is found only by the real run.
func TestFoldSupersedeDryRunSaysACycleThroughAClosedBeadIsFoundOnlyByTheRealRun(t *testing.T) {
	tracker := supersedeTracker(t)

	_, out := runSupersede(t, tracker, true)

	if n := strings.Count(out, "a cycle through a closed bead is found only by the real run"); n != 1 {
		t.Errorf("expected the dry run to say it once, said %d times:\n%s", n, out)
	}
	if _, real := runSupersede(t, tracker, false); strings.Contains(real, "found only by the real run") {
		t.Errorf("expected the real run not to say it:\n%s", real)
	}
}
