package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1659: a story that needs a grist key is passed over by the host with no
// key for that, and by the host that has it for its own room. The alarm named
// the keyless host's reason, which reads as if no host could take the story.
func twoHostsOneKeylessOneFull(t *testing.T, laptop application.StarvedRig) *apptest.FakeTracker {
	t.Helper()
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.1", "One", "auto")
	notes := map[string]application.StarvedRig{
		"cloud3": {Rig: "millwright", Since: statusNow.Add(-4 * time.Hour), Hold: application.StarvedHolds["no-grist-key"], Reason: "its checks run mw grist eval, and cloud3 has no grist test key (grist_test_key_file in the config file): it waits for a host that has one"},
		"laptop": laptop,
	}
	for host, note := range notes {
		if err := tracker.SetNote(context.Background(), application.StarvedKey(host), application.FormatStarved([]application.StarvedRig{note})); err != nil {
			t.Fatal(err)
		}
	}
	return tracker
}

func laptopHolding(hold, reason string) application.StarvedRig {
	return application.StarvedRig{Rig: "millwright", Since: statusNow.Add(-3 * time.Hour), Hold: application.StarvedHolds[hold], Reason: reason}
}

func TestAStarvedAlarmNamesTheKeyedHostsNoRoomNotTheKeylessHostsMissingKey(t *testing.T) {
	alarms := starvedAlarms(t, twoHostsOneKeylessOneFull(t, laptopHolding("no-room", "laptop has no room: load 20.4 of 20 cores")))
	if len(alarms) != 1 {
		t.Fatalf("expected one alarm, got %+v", alarms)
	}
	for _, want := range []string{"waits for laptop: no room", "load 20.4 of 20"} {
		if !strings.Contains(alarms[0].Text, want) {
			t.Errorf("expected %q in the alarm, got %q", want, alarms[0].Text)
		}
	}
	if strings.Contains(alarms[0].Text, "grist") || strings.Contains(alarms[0].Text, "cloud3") {
		t.Errorf("expected the keyless host's reason left out, got %q", alarms[0].Text)
	}
	if !alarms[0].Wait {
		t.Errorf("expected a wait for the keyed host's room, not a fault: %+v", alarms[0])
	}
}

func TestAStarvedAlarmNamesTheKeyedHostsCapNotTheKeylessHostsMissingKey(t *testing.T) {
	alarms := starvedAlarms(t, twoHostsOneKeylessOneFull(t, laptopHolding("cap", "laptop has taken 4 of the 4 sessions it may run at once")))
	if len(alarms) != 1 || !strings.Contains(alarms[0].Text, "waits for laptop: cap") || strings.Contains(alarms[0].Text, "grist") || !alarms[0].Wait {
		t.Errorf("expected the laptop's cap as a wait, got %+v", alarms)
	}
}

func TestAStarvedAlarmStillNamesBothHostsWhenTheKeyedHostIsHeldByAFault(t *testing.T) {
	alarms := starvedAlarms(t, twoHostsOneKeylessOneFull(t, laptopHolding("smoke-hold", "the grist smoke of cairn failed")))
	if len(alarms) != 1 {
		t.Fatalf("expected one alarm, got %+v", alarms)
	}
	for _, want := range []string{"cloud3: no grist key", "laptop: smoke hold"} {
		if !strings.Contains(alarms[0].Text, want) {
			t.Errorf("expected %q in the alarm, got %q", want, alarms[0].Text)
		}
	}
	if strings.Contains(alarms[0].Text, "waits for laptop") || alarms[0].Wait {
		t.Errorf("expected a fault with no waits-for, got %+v", alarms[0])
	}
}

// A story pinned to the laptop is passed over by every other host as "another
// host", and by the laptop for its room: the room is the block.
func TestAStarvedAlarmNamesThePinnedHostsNoRoomNotAnotherHostsPassingItOver(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.1", "One", "laptop")
	notes := map[string]application.StarvedRig{
		"cloud3": {Rig: "millwright", Since: statusNow.Add(-4 * time.Hour), Hold: application.StarvedHolds["other-host"], Reason: "it is worked on laptop"},
		"laptop": laptopHolding("no-room", "laptop has no room: load 20.4 of 20 cores"),
	}
	for host, note := range notes {
		if err := tracker.SetNote(context.Background(), application.StarvedKey(host), application.FormatStarved([]application.StarvedRig{note})); err != nil {
			t.Fatal(err)
		}
	}
	alarms := starvedAlarms(t, tracker)
	if len(alarms) != 1 || !strings.Contains(alarms[0].Text, "waits for laptop: no room") || strings.Contains(alarms[0].Text, "cloud3") || !alarms[0].Wait {
		t.Errorf("expected the pinned host's no room as a wait, got %+v", alarms)
	}
}

// mw-gq6.1660: a host whose last good dispatch run is over StarvedPassStale old
// has its note left out of the alarm as not current, and the alarm named only the
// other host's hold, as if it were the whole of what held the rig.
func TestAStarvedAlarmSaysWhenAHostsHoldWasLeftOutAsNotCurrent(t *testing.T) {
	tracker := twoHostsOneKeylessOneFull(t, laptopHolding("no-room", "laptop has no room: load 20.4 of 20 cores"))
	held := application.HostTicks{Dispatch: application.TickCount{Known: true, LastGood: statusNow.Add(-application.StarvedPassStale - time.Hour)}}
	if err := tracker.SetNote(context.Background(), application.TicksKey("laptop"), held.Note()); err != nil {
		t.Fatal(err)
	}
	alarms := starvedAlarms(t, tracker)
	if len(alarms) != 1 {
		t.Fatalf("expected one alarm, got %+v", alarms)
	}
	for _, want := range []string{"held by no grist key", "left out", "laptop", "no good dispatch run for 2h"} {
		if !strings.Contains(alarms[0].Text, want) {
			t.Errorf("expected %q in the alarm, got %q", want, alarms[0].Text)
		}
	}
	if strings.Contains(alarms[0].Text, "load 20.4") {
		t.Errorf("expected the left-out host's reason not named as a hold, got %q", alarms[0].Text)
	}
	if alarms[0].Wait {
		t.Errorf("expected a fault, the keyless host's hold standing alone: %+v", alarms[0])
	}
}

// A host that gives way is left out too, and the alarm says that, not that it
// has made no pass.
func TestAStarvedAlarmSaysWhenAHostThatGivesWayWasLeftOut(t *testing.T) {
	tracker := twoHostsOneKeylessOneFull(t, laptopHolding("no-room", "laptop has no room: load 20.4 of 20 cores"))
	if err := tracker.SetNote(context.Background(), application.GiveWayKey("laptop"), application.GiveWayNote{Since: statusNow.Add(-time.Hour), By: "person", Seen: statusNow}.String()); err != nil {
		t.Fatal(err)
	}
	alarms := starvedAlarms(t, tracker)
	if len(alarms) != 1 || !strings.Contains(alarms[0].Text, "left out") || !strings.Contains(alarms[0].Text, "laptop gives way") {
		t.Errorf("expected the alarm to say laptop gives way and was left out, got %+v", alarms)
	}
}

// theHostsOwnLacks are the holds that say one host lacks something of its own
// (mw-gq6.2142), each with the reason dispatch gives for it.
var theHostsOwnLacks = map[string]string{
	"rig-not-checked-out":   "the rig millwright is not checked out on desktop: add it under [rigs] in the config file",
	"metered-network":       "the rig millwright installs dependencies and the network is metered (hotspot): it waits for one that is not",
	"formula-not-installed": "its formula tdd-feature is not installed here, so it is not claimed",
}

// lackingHold is the note of a desktop that lacks gate's thing, held for held.
func lackingHold(gate string, held time.Duration) application.StarvedRig {
	return application.StarvedRig{Rig: "millwright", Since: statusNow.Add(-held), Hold: application.StarvedHolds[gate], Reason: theHostsOwnLacks[gate]}
}

// oneStarvedAlarm is the one alarm the tracker's notes make.
func oneStarvedAlarm(t *testing.T, tracker *apptest.FakeTracker) application.DamperAlarm {
	t.Helper()
	alarms := starvedAlarms(t, tracker)
	if len(alarms) != 1 {
		t.Fatalf("expected one alarm for the rig, got %+v", alarms)
	}
	return alarms[0]
}

// wantWaitNaming checks the alarm is a wait that names each of want.
func wantWaitNaming(t *testing.T, alarm application.DamperAlarm, want ...string) {
	t.Helper()
	if !alarm.Wait {
		t.Errorf("expected a wait, got a fault: %q", alarm.Line())
	}
	for _, w := range want {
		if !strings.Contains(alarm.Line(), w) {
			t.Errorf("expected %q in the line, got %q", w, alarm.Line())
		}
	}
}

// mw-gq6.2142: a desktop on a metered network, its note the oldest, while the
// hosts that could take the story are full.
func TestAStarvedRigOneMeteredHostWaitsForTheRoomOfTheOthers(t *testing.T) {
	tracker := threeHostsWithOneStarved(t, 0, map[string]application.StarvedRig{"desktop": lackingHold("metered-network", 4*time.Hour)})
	wantWaitNaming(t, oneStarvedAlarm(t, tracker), "desktop: metered network", "yoga: cap", "laptop: cap")
}

func TestAStarvedRigOneHostWithoutTheFormulaWaitsForTheRoomOfTheOthers(t *testing.T) {
	tracker := threeHostsWithOneStarved(t, 0, map[string]application.StarvedRig{"desktop": lackingHold("formula-not-installed", 4*time.Hour)})
	wantWaitNaming(t, oneStarvedAlarm(t, tracker), "desktop: formula not installed", "yoga: cap", "laptop: cap")
}

// mw-gq6.2142: a host full for one auto story, and passing over another that is
// pinned elsewhere, only waits for its room.
func TestAStarvedAlarmOfAHostThatWaitsAndStepsAsideIsAWait(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.1", "One", "auto")
	full := laptopHolding("cap", "laptop has taken 5 of the 5 sessions it may run at once")
	elsewhere := laptopHolding("other-host", "it is worked on yoga")
	if err := tracker.SetNote(context.Background(), application.StarvedKey("laptop"), application.FormatStarved([]application.StarvedRig{full, elsewhere})); err != nil {
		t.Fatal(err)
	}
	alarm := oneStarvedAlarm(t, tracker)
	wantWaitNaming(t, alarm, "waits for laptop: cap", "5 of the 5")
	if strings.Contains(alarm.Text, "another host") {
		t.Errorf("expected only the room named, got %q", alarm.Text)
	}
}

// mw-gq6.2142: with no host waiting for room, a host's own lack is a fault.
func TestAStarvedRigOfAHostsOwnLackIsAFaultWhenNoHostWaitsForRoom(t *testing.T) {
	for gate := range theHostsOwnLacks {
		elsewhere := application.StarvedRig{Rig: "millwright", Since: statusNow.Add(-3 * time.Hour), Hold: application.StarvedHolds["other-host"], Reason: "it is worked on desktop"}
		for name, others := range map[string]application.StarvedRig{
			"every host lacks it":   lackingHold(gate, 3*time.Hour),
			"the others step aside": elsewhere,
		} {
			t.Run(gate+", "+name, func(t *testing.T) {
				tracker := threeHostsWithOneStarved(t, 0, map[string]application.StarvedRig{
					"desktop": lackingHold(gate, 4*time.Hour), "yoga": others, "laptop": others,
				})
				if alarm := oneStarvedAlarm(t, tracker); alarm.Wait {
					t.Errorf("expected a fault, got a wait: %q", alarm.Line())
				}
			})
		}
	}
}

// mw-gq6.2142: a third host with a fault of its own makes it a fault still,
// whether the lacking host's note is the oldest or the newest.
func TestAStarvedRigOfAHostsOwnLackIsAFaultBesideAnotherHostsFault(t *testing.T) {
	exhausted := application.StarvedRig{Rig: "millwright", Since: statusNow.Add(-2 * time.Hour), Hold: application.StarvedHolds["attempts-exhausted"], Reason: "it has used 3 of 3 attempts"}
	for gate := range theHostsOwnLacks {
		for name, desktopFor := range map[string]time.Duration{"oldest": 4 * time.Hour, "newest": 90 * time.Minute} {
			t.Run(gate+", the lacking host's note is the "+name, func(t *testing.T) {
				tracker := threeHostsWithOneStarved(t, 0, map[string]application.StarvedRig{"desktop": lackingHold(gate, desktopFor), "laptop": exhausted})
				if alarm := oneStarvedAlarm(t, tracker); alarm.Wait {
					t.Errorf("expected a fault, got a wait: %q", alarm.Line())
				}
			})
		}
	}
}
