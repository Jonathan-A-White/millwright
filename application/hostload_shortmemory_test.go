package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A drive report that is old because Windows had no memory is not mended by the
// install paste, so the blind drive's words name the memory first (mw-gq6.2349).
func TestBlindDriveSaysShortMemory(t *testing.T) {
	const short = "Windows was short of memory at windows-state's last reading (0.42 GB free)"
	const line = "mw host wsl-flag --install-line"
	said := func(reading application.LoadReading) (why, alarm string) {
		a, found := reading.DriveFloorAlarm("desktop", application.RoomLimits{})
		if !found {
			t.Fatalf("a blind WSL host has a drive floor alarm, got none")
		}
		return reading.NoRoom(application.RoomLimits{}), a.Text
	}

	why, alarm := said(application.LoadReading{WSL: true, DriveShortMemory: short})
	for name, got := range map[string]string{"NoRoom": why, "DriveFloorAlarm": alarm} {
		memory, paste := strings.Index(got, short), strings.Index(got, line)
		if memory < 0 || paste < 0 || memory > paste {
			t.Errorf("%s: expected Windows' memory named before the install line, got %q", name, got)
		}
	}

	// Memory enough, or unknown: today's words.
	const today = "this WSL host cannot see its Windows drive (no current windows-drive-free report), so nothing would stop its vhdx filling it; " +
		"`mw host wsl-flag --install-line` prints the line that installs the Windows task that writes it"
	why, alarm = said(application.LoadReading{WSL: true})
	if why != today {
		t.Errorf("NoRoom: expected today's words, got %q", why)
	}
	if want := "desktop: " + today + ": dispatch starts no new Builder on desktop until the report is written (`mw doctor wsl-drive-free`)"; alarm != want {
		t.Errorf("DriveFloorAlarm: expected today's words %q, got %q", want, alarm)
	}
}
