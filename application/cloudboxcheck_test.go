package application_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// boxCheckNow is the clock of these tests: the night cloud4 and cloud5 came up
// from the snapshot with corrupt disks (mw-gq6.1172).
var boxCheckNow = time.Date(2026, 11, 13, 0, 20, 0, 0, time.UTC)

// boxCheckPlan is cloudPlan with an idle time long enough that a box with no
// story is still there when it is checked again.
var boxCheckPlan = func() application.CloudPlan {
	plan := cloudPlan
	plan.Idle = 3 * time.Hour
	return plan
}()

// madeBox is a box Vultr has made and the home has not yet checked: up, its
// make over, as cloud4 was at 21:17Z.
func madeBox(name string) application.CloudBox {
	made := boxCheckNow.Add(-3 * time.Minute)
	return application.CloudBox{Name: name, Up: made.Add(-time.Hour), Made: made, IdleSince: made, Cap: 2, Pace: application.CloudPaceFive}
}

// boxCheck runs one cloud check at now over the book, with the tracker's notes
// as the gate each box's dispatch reads.
func boxCheck(t *testing.T, cloud *apptest.FakeCloud, book *apptest.FakeCloudBook, tracker *apptest.FakeTracker, now time.Time) application.CloudReport {
	t.Helper()
	report, err := application.CloudCheck{
		Work: tracker, Notes: tracker, Gate: tracker, Provider: cloud, Book: book, Host: "laptop",
		Plan: boxCheckPlan, Now: func() time.Time { return now },
	}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func gateOf(t *testing.T, tracker *apptest.FakeTracker, box string) string {
	t.Helper()
	said, err := tracker.Note(context.Background(), application.BoxGateKey(box))
	if err != nil {
		t.Fatal(err)
	}
	return said
}

func bookBox(t *testing.T, book *apptest.FakeCloudBook, name string) application.CloudBox {
	t.Helper()
	for _, box := range book.State.Boxes {
		if box.Name == name {
			return box
		}
	}
	t.Fatalf("the book holds no box %s: %+v", name, book.State.Boxes)
	return application.CloudBox{}
}

// cloud4 came up from the snapshot with a corrupt vault pack and EXT4-fs errors
// in its kernel log, and took stories all the same. A box whose own check finds
// such faults takes no story: the book says why, its sessions are not counted
// free, its gate stays shut, and the book raises one alarm that names the one
// command, at every check after without the box being asked again.
func TestABoxThatFailsItsOwnCheckTakesNoStoryAndOneAlarmNamesTheCommand(t *testing.T) {
	cloud := &apptest.FakeCloud{CheckFaults: map[string][]string{"cloud4": {
		"~/millwright-vault: git fsck: error: unknown object type 0 at offset 57790430",
		"dmesg: 8 lines of EXT4-fs error, the last: EXT4-fs error (device vda2): bad block bitmap checksum",
	}}}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{madeBox("cloud4")}}}
	tracker := apptest.NewFakeTracker()

	report := boxCheck(t, cloud, book, tracker, boxCheckNow)

	box := bookBox(t, book, "cloud4")
	if box.MayWork() {
		t.Fatalf("a box that failed its own check may work: %+v", box)
	}
	if !strings.Contains(box.CheckFault, "unknown object type 0") || !strings.Contains(box.CheckFault, "EXT4-fs error") {
		t.Errorf("the book's fault is %q, want what the check found", box.CheckFault)
	}
	if report.Free != 0 || report.Coming != 0 {
		t.Errorf("the failed box counts %d sessions free and %d coming, want none of either", report.Free, report.Coming)
	}
	if said := gateOf(t, tracker, "cloud4"); strings.HasPrefix(said, application.BoxGateOK) || said == "" {
		t.Errorf("the gate of the failed box says %q, want a hold", said)
	}
	if text := report.String(); !strings.Contains(text, "cloud4 failed its own check") || !strings.Contains(text, "mw cloud down cloud4") {
		t.Errorf("the check's report does not say the box failed, with the command:\n%s", text)
	}
	alarms := book.State.MakeAlarms(cloudPlan, boxCheckNow)
	if len(alarms) != 1 || alarms[0].Key != "cloud.check:cloud4" || !strings.Contains(alarms[0].Text, "mw cloud down cloud4") || !strings.Contains(alarms[0].Text, "unknown object type 0") {
		t.Fatalf("the book's alarms are %+v, want one for cloud4's failed check with the command", alarms)
	}

	later := boxCheck(t, cloud, book, tracker, boxCheckNow.Add(time.Minute))
	if calls := cloud.CheckCalls(); len(calls) != 1 {
		t.Errorf("the box was asked to check itself %d times, want once: a failed box waits for mw cloud down", len(calls))
	}
	if len(later.Moves) != 0 {
		t.Errorf("the next check said it again: %v", later.Moves)
	}
	again := book.State.MakeAlarms(cloudPlan, boxCheckNow.Add(time.Minute))
	if len(again) != 1 || again[0].Identity != alarms[0].Identity {
		t.Errorf("the alarm a minute later is %+v, want the same one alarm (identity %q)", again, alarms[0].Identity)
	}
}

// A box Vultr reports locked is not asked to check itself and takes no story,
// however long its make has been over; once Vultr says it is not, its own check
// runs, and only a pass opens its gate and counts its sessions free.
func TestABoxVultrReportsLockedTakesNoStoryUntilItIsUnlockedAndItsCheckPasses(t *testing.T) {
	cloud := &apptest.FakeCloud{Orphans: []application.CloudInstance{{ID: "e038798f", Label: "cloud5", Status: "active", Server: "locked"}}}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{madeBox("cloud5")}}}
	tracker := apptest.NewFakeTracker()

	report := boxCheck(t, cloud, book, tracker, boxCheckNow)
	if box := bookBox(t, book, "cloud5"); box.MayWork() {
		t.Fatalf("a box Vultr reports locked may work: %+v", box)
	}
	if calls := cloud.CheckCalls(); len(calls) != 0 {
		t.Errorf("a locked box was asked to check itself: %v", calls)
	}
	if report.Free != 0 {
		t.Errorf("a locked box counts %d sessions free, want none", report.Free)
	}
	if said := gateOf(t, tracker, "cloud5"); strings.HasPrefix(said, application.BoxGateOK) || !strings.Contains(said, "locked") {
		t.Errorf("the gate of the locked box says %q, want a hold that says locked", said)
	}

	cloud.Orphans[0].Server = "ok"
	report = boxCheck(t, cloud, book, tracker, boxCheckNow.Add(time.Minute))
	box := bookBox(t, book, "cloud5")
	if !box.MayWork() || box.Checked.IsZero() {
		t.Fatalf("the box, unlocked and its check passed, may not work: %+v", box)
	}
	if calls := cloud.CheckCalls(); len(calls) != 1 || calls[0] != "cloud5" {
		t.Errorf("the checks asked were %v, want cloud5 once", calls)
	}
	if report.Free != 2 {
		t.Errorf("the cleared box counts %d sessions free, want its cap of 2", report.Free)
	}
	if said := gateOf(t, tracker, "cloud5"); !strings.HasPrefix(said, application.BoxGateOK) {
		t.Errorf("the gate of the cleared box says %q, want %s", said, application.BoxGateOK)
	}

	// Vultr locks it again: the gate shuts, and a new pass of its check is needed.
	cloud.Orphans[0].Server = "locked"
	boxCheck(t, cloud, book, tracker, boxCheckNow.Add(2*time.Minute))
	if box := bookBox(t, book, "cloud5"); box.MayWork() {
		t.Errorf("a cleared box Vultr locks again may still work: %+v", box)
	}
	if said := gateOf(t, tracker, "cloud5"); strings.HasPrefix(said, application.BoxGateOK) {
		t.Errorf("the gate of the box locked again says %q, want a hold", said)
	}
}

// A box that cannot be reached for its check is neither passed nor failed: it
// takes no story, raises no alarm of a failed check, and is asked again at the
// next check.
func TestABoxThatCannotBeAskedToCheckItselfStaysHeldAndIsAskedAgain(t *testing.T) {
	cloud := &apptest.FakeCloud{Unreachable: map[string]bool{"cloud4": true}}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{madeBox("cloud4")}}}
	tracker := apptest.NewFakeTracker()

	boxCheck(t, cloud, book, tracker, boxCheckNow)
	box := bookBox(t, book, "cloud4")
	if box.MayWork() || box.CheckFault != "" {
		t.Fatalf("a box that could not be asked is %+v, want held with no fault found", box)
	}
	if alarms := book.State.MakeAlarms(cloudPlan, boxCheckNow); len(alarms) != 0 {
		t.Errorf("a box that could not be asked raised %+v", alarms)
	}
	cloud.Unreachable = nil
	boxCheck(t, cloud, book, tracker, boxCheckNow.Add(time.Minute))
	if box := bookBox(t, book, "cloud4"); !box.MayWork() {
		t.Errorf("the box, reached and passed, may not work: %+v", box)
	}
	if calls := cloud.CheckCalls(); len(calls) != 2 {
		t.Errorf("the box was asked %d times, want twice", len(calls))
	}
}

// cloud4's faults showed hours after it came up. A cleared box is asked to
// check itself again every CloudBoxRecheck, and one that fails then takes no
// new story: its gate shuts and the alarm names the command.
func TestAClearedBoxIsCheckedAgainAndAFailureShutsItsGate(t *testing.T) {
	cloud := &apptest.FakeCloud{}
	box := madeBox("cloud4")
	box.Dispatched = box.Made.Add(time.Minute)
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{box}}}
	tracker := apptest.NewFakeTracker()

	boxCheck(t, cloud, book, tracker, boxCheckNow)
	boxCheck(t, cloud, book, tracker, boxCheckNow.Add(application.CloudBoxRecheck-time.Minute))
	if calls := cloud.CheckCalls(); len(calls) != 1 {
		t.Fatalf("a box cleared less than %s ago was asked %d times, want once", application.CloudBoxRecheck, len(calls))
	}
	cloud.CheckFaults = map[string][]string{"cloud4": {"~/millwright: git fsck: error: wrong index v1 file size in pack-507c018c.idx"}}
	later := boxCheckNow.Add(application.CloudBoxRecheck + time.Minute)
	boxCheck(t, cloud, book, tracker, later)
	box = bookBox(t, book, "cloud4")
	if box.MayWork() || !strings.Contains(box.CheckFault, "wrong index v1 file size") {
		t.Fatalf("the box that failed its later check is %+v, want held with the fault", box)
	}
	if said := gateOf(t, tracker, "cloud4"); strings.HasPrefix(said, application.BoxGateOK) {
		t.Errorf("the gate of the box says %q after its failed check, want a hold", said)
	}
	if alarms := book.State.MakeAlarms(cloudPlan, later); len(alarms) != 1 || !strings.Contains(alarms[0].Text, "mw cloud down cloud4") {
		t.Errorf("the alarms are %+v, want one with the command", alarms)
	}
}

// A box being made has its gate shut before the provider is asked for it, so
// that a note a destroyed box of the name left open is not the new box's.
func TestAMakeShutsTheGateOfTheNameBeforeTheBoxIsAskedFor(t *testing.T) {
	cloud := &apptest.FakeCloud{}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11"}}
	tracker := apptest.NewFakeTracker()
	if err := tracker.SetNote(context.Background(), application.BoxGateKey("cloud1"), application.BoxGateOK+" 2026-11-11T05:00:00Z"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		tracker.AddStory("", domain.Story{ID: "mw-any." + string(rune('1'+i)), Title: "A story for any host"})
	}
	for _, id := range []string{"mw-any.1", "mw-any.2", "mw-any.3"} {
		if err := tracker.SetStoryMetadata(context.Background(), id, map[string]string{"rig": "millwright", "branch": "main", "harness": "claude", "model": "opus", "effort": "high", "formula": "tdd-feature", "host": domain.HostAuto}); err != nil {
			t.Fatal(err)
		}
	}
	report := boxCheck(t, cloud, book, tracker, boxCheckNow)
	if len(report.Making) != 1 || report.Making[0] != "cloud1" {
		t.Fatalf("the check made %v, want cloud1 (report: %s)", report.Making, report)
	}
	if said := gateOf(t, tracker, "cloud1"); strings.HasPrefix(said, application.BoxGateOK) || said == "" {
		t.Errorf("the gate of the box being made says %q, want a hold", said)
	}
}

// The quiet alarm and the starved-rig check read a box that may not work as a
// box that is down: it has no sync to be quiet about.
func TestABoxThatMayNotWorkIsDownToTheQuietAlarm(t *testing.T) {
	held, cleared := madeBox("cloud4"), madeBox("cloud2")
	cleared.Checked = boxCheckNow
	book := &apptest.FakeCloudBook{State: application.CloudState{Boxes: []application.CloudBox{held, cleared}}}
	down := application.CloudBoxesDown{Book: book, Plan: cloudPlan}
	if is, err := down.Down(context.Background(), "cloud4"); err != nil || !is {
		t.Errorf("a box whose check has not passed is down=%v (%v), want down", is, err)
	}
	if is, err := down.Down(context.Background(), "cloud2"); err != nil || is {
		t.Errorf("a cleared box is down=%v (%v), want up", is, err)
	}
}

// On the box, a dispatch claims nothing until the home has opened its gate: no
// note, or a hold, stops the pass before the sync, and the pass says why.
func TestDispatchOnABoxClaimsNothingUntilTheHomeOpensItsGate(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	var out bytes.Buffer
	ticks := &apptest.FakeTickLog{}
	dispatch.Host, dispatch.Memory, dispatch.Out, dispatch.Log = "cloud4", tracker, &out, ticks
	dispatch.Boot.Host = "cloud4"
	tracker.AddEpic("mw-box", domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "cloud4",
	})
	tracker.AddStory("mw-box", domain.Story{ID: "mw-box.1", Title: "A story"})

	for _, gate := range []string{"", application.BoxGateHold + " 2026-11-13T00:20:00Z: it failed its own check: git fsck: unknown object type 0"} {
		if gate != "" {
			if err := tracker.SetNote(ctx, application.BoxGateKey("cloud4"), gate); err != nil {
				t.Fatal(err)
			}
		}
		out.Reset()
		report, err := dispatch.Run(ctx)
		if err != nil {
			t.Fatalf("dispatching with the gate %q: %v", gate, err)
		}
		if report.BoxHeld == "" || len(report.Started) != 0 || len(runner.Names()) != 0 {
			t.Fatalf("with the gate %q the box started %+v (held %q)", gate, report.Started, report.BoxHeld)
		}
		if d, _ := tracker.ShowStory(ctx, "mw-box.1"); d.Assignee != "" {
			t.Fatalf("with the gate %q the box claimed the story for %q", gate, d.Assignee)
		}
		if !strings.Contains(out.String(), "cloud4") || !strings.Contains(out.String(), "takes no story") {
			t.Errorf("with the gate %q the pass said %q, want it to say the box takes no story", gate, out.String())
		}
	}
	if lines := ticks.Lines(); len(lines) != 2 || !strings.Contains(lines[1], " "+application.DispatchLogBoxHeld) {
		t.Errorf("the dispatch log says %q, want two lines of %q", lines, application.DispatchLogBoxHeld)
	}

	if err := tracker.SetNote(ctx, application.BoxGateKey("cloud4"), application.BoxGateOK+" 2026-11-13T00:21:00Z"); err != nil {
		t.Fatal(err)
	}
	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching with the gate open: %v", err)
	}
	if report.BoxHeld != "" || len(report.Started) != 1 {
		t.Fatalf("with the gate open: held %q, started %d, want one story started", report.BoxHeld, len(report.Started))
	}
}

// A host that is no box has no gate: the home's own dispatch reads none.
func TestDispatchOnAHostThatIsNoBoxReadsNoGate(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	dispatch.Memory = tracker
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.BoxHeld != "" || len(report.Started) != 1 {
		t.Fatalf("the vps, no box, was held %q and started %d", report.BoxHeld, len(report.Started))
	}
	if reads := tracker.NoteReads(application.BoxGateKey("vps")); reads != 0 {
		t.Errorf("the vps read a box gate %d times", reads)
	}
}

// The book of cloud4 and cloud5 kept "active locked", Vultr's word of their
// makes, for hours after Vultr had said ok. Once a box is made the word is
// dropped: LockedSince alone says a made box is locked.
func TestTheBookDropsVultrsWordOfTheMakeOnceTheBoxIsMade(t *testing.T) {
	cloud := &apptest.FakeCloud{Orphans: []application.CloudInstance{{ID: "758a84ee", Label: "cloud4", Status: "active", Server: "ok"}}}
	box := madeBox("cloud4")
	box.Vultr = "active locked"
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{box}}}
	boxCheck(t, cloud, book, apptest.NewFakeTracker(), boxCheckNow)
	if got := bookBox(t, book, "cloud4"); got.Vultr != "" || !got.LockedSince.IsZero() || !got.MayWork() {
		t.Errorf("the made box Vultr says is ok is %+v, want no word of its make, not locked, and cleared", got)
	}
}

// A box of a [cloud] prefix other than cloud is gated as the cloud boxes are:
// the plan the dispatch carries names the prefix, so farm3 takes no story
// until the home opens its gate (mw-gq6.1190).
func TestDispatchOnABoxOfAnotherPrefixReadsItsGate(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	dispatch.Host, dispatch.Memory = "farm3", tracker
	dispatch.CloudPlan = application.CloudPlan{Prefix: "farm"}
	dispatch.Boot.Host = "farm3"
	tracker.AddEpic("mw-box", domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "farm3",
	})
	tracker.AddStory("mw-box", domain.Story{ID: "mw-box.1", Title: "A story"})

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.BoxHeld == "" || len(report.Started) != 0 || len(runner.Names()) != 0 {
		t.Fatalf("farm3 with no gate note started %+v (held %q), want it held", report.Started, report.BoxHeld)
	}
	if err := tracker.SetNote(ctx, application.BoxGateKey("farm3"), application.BoxGateOK+" 2026-11-13T00:21:00Z"); err != nil {
		t.Fatal(err)
	}
	report, err = dispatch.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.BoxHeld != "" || len(report.Started) != 1 {
		t.Fatalf("farm3 with the gate open: held %q, started %d, want one story started", report.BoxHeld, len(report.Started))
	}
}

// mw-gq6.1281: the home replaced cloud8's Claude Code while the box's own
// dispatch started a story, whose session found no claude to run. The box's gate
// is shut while its install runs, which is what its dispatch reads before it
// takes a story, and open again once the install is over and claude answers.
func TestABoxsGateIsShutWhileItsClaudeCodeIsReplacedAndOpenAgainAfter(t *testing.T) {
	var during string
	tracker := apptest.NewFakeTracker()
	cloud := &apptest.FakeCloud{Harnesses: map[string]string{"cloud8": "2.1.323"}}
	cloud.DuringHarness = func(name string) { during = gateOf(t, tracker, name) }
	box := madeBox("cloud8")
	box.Checked, box.Gate, box.Harness = boxCheckNow.Add(-time.Minute), application.BoxGateOK, "2.1.323"
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{box}}}
	if err := tracker.SetNote(context.Background(), application.BoxGateKey("cloud8"), application.BoxGateOK); err != nil {
		t.Fatal(err)
	}

	_, err := application.CloudCheck{
		Work: tracker, Notes: tracker, Gate: tracker, Provider: cloud, Book: book, Host: "laptop",
		Plan: boxCheckPlan, Now: func() time.Time { return boxCheckNow },
		HarnessVersion: func(context.Context) (string, error) { return "2.1.325", nil },
	}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if got := cloud.HarnessCalls(); len(got) != 1 || got[0] != "cloud8 2.1.325" {
		t.Fatalf("expected one install of 2.1.325, got %v", got)
	}
	if !strings.HasPrefix(during, application.BoxGateHold) || !strings.Contains(during, "Claude Code") {
		t.Errorf("expected the gate shut while the install ran, it said %q", during)
	}
	if after := gateOf(t, tracker, "cloud8"); !strings.HasPrefix(after, application.BoxGateOK) {
		t.Errorf("expected the gate open again after the install, it says %q", after)
	}
	if got := bookBox(t, book, "cloud8").Gate; got != application.BoxGateOK {
		t.Errorf("expected the book to keep the gate open, it says %q", got)
	}
}

// snapshotBoxCheck is boxCheck over a plan whose boxes are made from a snapshot.
func snapshotBoxCheck(t *testing.T, cloud *apptest.FakeCloud, book *apptest.FakeCloudBook, tracker *apptest.FakeTracker, now time.Time) application.CloudReport {
	t.Helper()
	plan := boxCheckPlan
	plan.Snapshot = true
	report, err := application.CloudCheck{
		Work: tracker, Notes: tracker, Gate: tracker, Provider: cloud, Book: book, Host: "laptop",
		Plan: plan, Now: func() time.Time { return now },
	}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func snapshotBox(name string) application.CloudBox {
	box := madeBox(name)
	box.FromSnapshot = true
	return box
}

// Vultr says a restored box active and ok while the restore of a 350 GiB disk
// may still be writing, so a bootstrap and a check that passed then can be
// followed by corrupt files (mw-gq6.1187). A box made from a snapshot is
// cleared by two passing checks at least CloudDiskSettle apart, and no story
// is taken before the second.
func TestABoxMadeFromASnapshotIsNotClearedUntilItsDiskHasSettled(t *testing.T) {
	cloud := &apptest.FakeCloud{}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{snapshotBox("cloud4")}}}
	tracker := apptest.NewFakeTracker()

	report := snapshotBoxCheck(t, cloud, book, tracker, boxCheckNow)
	box := bookBox(t, book, "cloud4")
	if box.MayWork() || !box.Checked.IsZero() {
		t.Fatalf("a snapshot box that passed once may work: %+v", box)
	}
	if !box.DiskPassed.Equal(boxCheckNow) {
		t.Errorf("the first pass is kept as %v, want %v", box.DiskPassed, boxCheckNow)
	}
	if said := gateOf(t, tracker, "cloud4"); strings.HasPrefix(said, application.BoxGateOK) || said == "" {
		t.Errorf("the gate after one pass says %q, want a hold", said)
	}
	if report.Free != 0 {
		t.Errorf("the box counts %d sessions free after one pass, want none", report.Free)
	}

	// Inside the wait the box is not asked again and stays held.
	snapshotBoxCheck(t, cloud, book, tracker, boxCheckNow.Add(application.CloudDiskSettle-time.Minute))
	if calls := cloud.CheckCalls(); len(calls) != 1 {
		t.Errorf("the box was asked %d times inside the wait, want once", len(calls))
	}
	if bookBox(t, book, "cloud4").MayWork() {
		t.Fatalf("the box may work before its disk has had %s to settle", application.CloudDiskSettle)
	}

	// At the end of the wait the second pass clears it.
	later := snapshotBoxCheck(t, cloud, book, tracker, boxCheckNow.Add(application.CloudDiskSettle))
	box = bookBox(t, book, "cloud4")
	if !box.MayWork() {
		t.Fatalf("the box that passed twice, %s apart, may not work: %+v", application.CloudDiskSettle, box)
	}
	if calls := cloud.CheckCalls(); len(calls) != 2 {
		t.Errorf("the box was asked %d times, want twice", len(calls))
	}
	if said := gateOf(t, tracker, "cloud4"); !strings.HasPrefix(said, application.BoxGateOK) {
		t.Errorf("the gate after two passes says %q, want ok", said)
	}
	if later.Free == 0 {
		t.Errorf("the cleared box counts no free sessions: %+v", later)
	}
}

// A second check that finds a fault holds the box with it, and its first pass
// is forgotten: a box Vultr locks again starts over too.
func TestASnapshotBoxThatFailsItsSecondCheckIsHeldAndStartsOverIfLocked(t *testing.T) {
	cloud := &apptest.FakeCloud{}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{snapshotBox("cloud4")}}}
	tracker := apptest.NewFakeTracker()

	snapshotBoxCheck(t, cloud, book, tracker, boxCheckNow)
	cloud.CheckFaults = map[string][]string{"cloud4": {"dmesg: EXT4-fs error"}}
	snapshotBoxCheck(t, cloud, book, tracker, boxCheckNow.Add(application.CloudDiskSettle))
	box := bookBox(t, book, "cloud4")
	if box.MayWork() || !strings.Contains(box.CheckFault, "EXT4-fs error") || !box.DiskPassed.IsZero() {
		t.Fatalf("expected the second check's fault held and the first pass forgotten, got %+v", box)
	}

	// A box locked after a first pass is not asked and forgets it.
	book2 := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{snapshotBox("cloud5")}}}
	cloud2 := &apptest.FakeCloud{Orphans: []application.CloudInstance{{ID: "e038798f", Label: "cloud5", Status: "active", Server: "ok"}}}
	snapshotBoxCheck(t, cloud2, book2, tracker, boxCheckNow)
	if bookBox(t, book2, "cloud5").DiskPassed.IsZero() {
		t.Fatalf("expected a first pass kept for cloud5: %+v", bookBox(t, book2, "cloud5"))
	}
	cloud2.Orphans[0].Server = "locked"
	snapshotBoxCheck(t, cloud2, book2, tracker, boxCheckNow.Add(2*time.Minute))
	if got := bookBox(t, book2, "cloud5"); !got.DiskPassed.IsZero() || got.MayWork() {
		t.Fatalf("expected a locked box to forget its first pass, got %+v", got)
	}
}

// A box not made from a snapshot is cleared by one pass, as before.
func TestABoxNotMadeFromASnapshotIsClearedByOnePass(t *testing.T) {
	cloud := &apptest.FakeCloud{}
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{madeBox("cloud4")}}}
	boxCheck(t, cloud, book, apptest.NewFakeTracker(), boxCheckNow)
	if !bookBox(t, book, "cloud4").MayWork() {
		t.Fatalf("a box not from a snapshot is held after its first pass: %+v", bookBox(t, book, "cloud4"))
	}
}

// Both places a box becomes made say it came from a snapshot when the plan's
// boxes do, and a box adopted after a restore always did.
func TestABoxMadeUnderASnapshotPlanIsMarkedAsMadeFromIt(t *testing.T) {
	now := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	plan := cloudPlan
	plan.Snapshot = true
	book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11",
		Boxes: []application.CloudBox{{Name: "cloud1", Up: now, Making: true}}}}
	if err := (application.CloudMake{Provider: &apptest.FakeCloud{}, Book: book, Host: "laptop", Plan: plan,
		Now: func() time.Time { return now }}).Run(context.Background(), "cloud1"); err != nil {
		t.Fatal(err)
	}
	if box := book.State.Boxes[0]; box.Made.IsZero() || !box.FromSnapshot {
		t.Errorf("expected cloud1 made and marked from the snapshot, got %+v", box)
	}

	plain := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11",
		Boxes: []application.CloudBox{{Name: "cloud1", Up: now, Making: true}}}}
	if err := (application.CloudMake{Provider: &apptest.FakeCloud{}, Book: plain, Host: "laptop", Plan: cloudPlan,
		Now: func() time.Time { return now }}).Run(context.Background(), "cloud1"); err != nil {
		t.Fatal(err)
	}
	if box := plain.State.Boxes[0]; box.FromSnapshot {
		t.Errorf("expected a plan with no snapshot to mark none, got %+v", box)
	}
}

// A box made from a snapshot takes no story for CloudDiskSettle after its
// make, so the wait for its first dispatch, and the destroying of a box that
// never dispatches, begin that much later than a plain box's (mw-gq6.1187).
func TestTheWaitForTheFirstDispatchOfASnapshotBoxBeginsWhenItsDiskSettles(t *testing.T) {
	for _, tc := range []struct {
		name     string
		snapshot bool
		age      time.Duration
		gone     bool
	}{
		{"a plain box at 35m", false, 35 * time.Minute, true},
		{"a snapshot box at 35m", true, 35 * time.Minute, false},
		{"a snapshot box at 55m", true, 55 * time.Minute, true},
	} {
		cloud := &apptest.FakeCloud{}
		box := madeBox("cloud4")
		box.FromSnapshot = tc.snapshot
		box.Made = boxCheckNow.Add(-tc.age)
		box.Up = box.Made.Add(-time.Hour)
		book := &apptest.FakeCloudBook{State: application.CloudState{Month: "2026-11", Boxes: []application.CloudBox{box}}}
		snapshotBoxCheck(t, cloud, book, apptest.NewFakeTracker(), boxCheckNow)
		held := slices.ContainsFunc(book.State.Boxes, func(b application.CloudBox) bool { return b.Name == "cloud4" })
		if held == tc.gone {
			t.Errorf("%s: box held in the book is %v, want %v; calls %v", tc.name, held, !tc.gone, cloud.Calls())
		}
	}
}
