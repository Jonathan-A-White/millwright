package application_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// installAlarmsOf is the DAMPERS alarms an mw status of the VPS reads about
// host, whose doctor left verdict ago ago (mw-gq6.1429).
func installAlarmsOf(t *testing.T, host string, verdict application.DoctorVerdict) []application.DamperAlarm {
	t.Helper()
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.9", "A story", host)
	syncedAt(t, tracker, host, time.Minute)
	leftTicks(t, tracker, host)
	if err := tracker.SetNote(context.Background(), application.DoctorVerdictKey(host), verdict.Note()); err != nil {
		t.Fatalf("leaving the verdict of %s: %v", host, err)
	}
	var found []application.DamperAlarm
	for _, alarm := range otherHostStatus(t, tracker).Dampers.Alarms {
		if strings.Contains(alarm.Text, host+":") {
			found = append(found, alarm)
		}
	}
	return found
}

// leftTicks is the ticks note of a host whose timers have run, so that a
// fixture about another alarm is not also named for leaving none (mw-gq6.1522).
func leftTicks(t *testing.T, tracker *apptest.FakeTracker, host string) {
	t.Helper()
	note := application.HostTicks{Dispatch: application.TickCount{Known: true}}.Note()
	if err := tracker.SetNote(context.Background(), application.TicksKey(host), note); err != nil {
		t.Fatalf("leaving the ticks of %s: %v", host, err)
	}
}

// mw-gq6.1429: the desktop's doctor report was a week old when its fstrim
// drop-ins and Windows drive task were still not installed, and a stale report
// is no DAMPERS alarm, so nobody heard. A WSL host whose last report said an
// install was missing keeps that alarm, by host and by install, until a report
// says it is installed.
func TestDampersNamesAWSLHostMissingAnInstall(t *testing.T) {
	trim := application.DoctorFinding{Check: "wsl-trim", Reason: "fstrim.timer has never run on this WSL host; cure: mw host trim-setup"}
	drive := application.DoctorFinding{Check: "wsl-drive-free", Reason: "no report of the Windows drive's free space; `mw host wsl-flag --install-line` prints the line"}

	t.Run("a fresh report names the host and the missing install", func(t *testing.T) {
		alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-time.Hour), Faulty: []application.DoctorFinding{trim, drive}})
		if len(alarms) != 2 {
			t.Fatalf("expected one alarm for each missing install, got %+v", alarms)
		}
		for i, want := range []string{"wsl-trim", "wsl-drive-free"} {
			if !strings.Contains(alarms[i].Text, want) || !strings.Contains(alarms[i].Line(), "desktop") {
				t.Errorf("expected alarm %d to name desktop and %s, got %q", i, want, alarms[i].Line())
			}
		}
	})

	t.Run("a report a week old still names them, and says how old it is", func(t *testing.T) {
		alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-7 * 24 * time.Hour), Faulty: []application.DoctorFinding{trim, drive}})
		if len(alarms) != 2 {
			t.Fatalf("expected both installs still named from a stale report, got %+v", alarms)
		}
		for _, alarm := range alarms {
			if !strings.Contains(alarm.Text, "7d") || !strings.Contains(alarm.Text, "stale") {
				t.Errorf("expected the alarm to say the report is 7d old and stale, got %q", alarm.Text)
			}
		}
	})

	t.Run("a stale report of some other fault is still no alarm", func(t *testing.T) {
		other := application.DoctorFinding{Check: "beads-size", Reason: "too big"}
		if alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-7 * 24 * time.Hour), Faulty: []application.DoctorFinding{other}}); len(alarms) != 0 {
			t.Fatalf("expected no alarm from a stale report of another check, got %+v", alarms)
		}
	})

	t.Run("a report that says nothing is faulty names nothing", func(t *testing.T) {
		for _, ago := range []time.Duration{time.Hour, 7 * 24 * time.Hour} {
			if alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-ago)}); len(alarms) != 0 {
				t.Fatalf("expected nothing once installed (report %s old), got %+v", ago, alarms)
			}
		}
	})
}

// mw-gq6.1496: a WSL host whose doctor never left a verdict was named by no
// alarm, so a host whose doctor never ran was as silent as before. A host with
// no doctor note is one standing alarm, by host, until a report is left.
func TestDampersNamesAWSLHostWithNoDoctorReport(t *testing.T) {
	t.Run("a host that never left a verdict is named", func(t *testing.T) {
		tracker := aTrackerPathedToVPS(t)
		storyOn(t, tracker, "mw-gq6.9", "A story", "desktop")
		syncedAt(t, tracker, "desktop", time.Minute)
		leftTicks(t, tracker, "desktop")
		var found []application.DamperAlarm
		for _, alarm := range otherHostStatus(t, tracker).Dampers.Alarms {
			if strings.Contains(alarm.Text, "desktop:") {
				found = append(found, alarm)
			}
		}
		if len(found) != 1 || !strings.Contains(found[0].Text, "no doctor report") || found[0].Principle != application.DamperDoctor {
			t.Fatalf("expected one doctor alarm saying desktop has no doctor report, got %+v", found)
		}
	})

	t.Run("a host that has left a verdict, ok, is not named", func(t *testing.T) {
		if alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-time.Hour)}); len(alarms) != 0 {
			t.Fatalf("expected nothing from an ok report, got %+v", alarms)
		}
	})

	t.Run("a retired host is not named", func(t *testing.T) {
		w := application.HostWork{Host: "desktop", Retired: true}
		if alarms := w.DoctorAlarms(); len(alarms) != 0 {
			t.Fatalf("expected nothing for a retired host, got %+v", alarms)
		}
	})
}

// A host that has never synced is already said to be asleep, never synced:
// its missing doctor report is no second alarm.
func TestDampersNamesNoDoctorReportOfAHostThatNeverSynced(t *testing.T) {
	w := application.HostWork{Host: "desktop"}
	if alarms := w.DoctorAlarms(); len(alarms) != 0 {
		t.Fatalf("expected nothing for a host that never synced, got %+v", alarms)
	}
}

// mw-gq6.1522: a host that has synced but left no ticks note was named by no
// alarm and no line, because the TICKS section is written only when the note is
// known. A synced host with no ticks note is one standing alarm, by host.
func TestDampersNamesAHostWithNoTicksNote(t *testing.T) {
	ticksAlarmsOf := func(t *testing.T, leaveTicks bool) []application.DamperAlarm {
		t.Helper()
		tracker := aTrackerPathedToVPS(t)
		storyOn(t, tracker, "mw-gq6.9", "A story", "desktop")
		syncedAt(t, tracker, "desktop", time.Minute)
		if leaveTicks {
			leftTicks(t, tracker, "desktop")
		}
		var found []application.DamperAlarm
		for _, alarm := range otherHostStatus(t, tracker).Dampers.Alarms {
			if strings.Contains(alarm.Text, "desktop:") && strings.Contains(alarm.Text, "ticks") {
				found = append(found, alarm)
			}
		}
		return found
	}

	t.Run("a synced host with no ticks note is named", func(t *testing.T) {
		found := ticksAlarmsOf(t, false)
		if len(found) != 1 || !strings.Contains(found[0].Text, "no ticks note") || found[0].Principle != application.DamperDoctor {
			t.Fatalf("expected one alarm saying desktop has no ticks note, got %+v", found)
		}
	})

	t.Run("a host that left a ticks note is not named", func(t *testing.T) {
		if found := ticksAlarmsOf(t, true); len(found) != 0 {
			t.Fatalf("expected nothing from a host with a ticks note, got %+v", found)
		}
	})

	t.Run("a host that never synced, or is retired, is not named", func(t *testing.T) {
		for _, w := range []application.HostWork{{Host: "desktop"}, {Host: "desktop", Said: "x", Retired: true}} {
			if alarms := w.TicksAlarms(); len(alarms) != 0 {
				t.Fatalf("expected nothing for %+v, got %+v", w, alarms)
			}
		}
	})
}

// mw-6ww.185.20: windows-state faulty is a fix the Governor makes by hand on the
// Windows side (the wsl-flag task, a restart, the system drive's room), so a
// stale report that last said it faulty still names it, as for the installs.
func TestDoctorInstallChecksNameWindowsStateAmongThoseKeptAfterTheReportGoesStale(t *testing.T) {
	if !slices.Contains(application.DoctorInstallChecks, "windows-state") {
		t.Fatalf("expected windows-state among the install checks, got %v", application.DoctorInstallChecks)
	}
	state := application.DoctorFinding{Check: "windows-state", Reason: "the system drive C: has 9 GB free, under 15 GB"}
	alarms := installAlarmsOf(t, "desktop", application.DoctorVerdict{At: statusNow.Add(-7 * 24 * time.Hour), Faulty: []application.DoctorFinding{state}})
	if len(alarms) != 1 {
		t.Fatalf("expected the stale windows-state fault still named once, got %+v", alarms)
	}
	for _, want := range []string{"windows-state faulty", "7d", "stale", "9 GB free"} {
		if !strings.Contains(alarms[0].Text, want) {
			t.Errorf("expected the alarm to say %q, got %q", want, alarms[0].Text)
		}
	}
}
