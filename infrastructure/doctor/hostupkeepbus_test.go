package doctor_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// A host with no user bus is told with "No such file or directory" among the
// words, which is also how a unit with no file is told (mw-gq6.2394).
func TestHostUpkeepReadsAMissingBusAsNoUserManager(t *testing.T) {
	for _, c := range []struct {
		name, said string
		verdict    application.Verdict
		reason     string
	}{
		{"a missing bus is n/a", "Failed to connect to bus: No such file or directory", application.DoctorOK, ""},
		{"a unit with no file is off", "Failed to get unit file state for x: No such file or directory", application.DoctorFaulty, "not enabled"},
	} {
		t.Run(c.name, func(t *testing.T) {
			onPath(t, droppedBusSystemctl(t, "echo '"+c.said+"' >&2; exit 1"))
			check := newUpkeepWorld(t).check()
			check.TimerEnabled = nil
			verdict, reason := check.Probe(context.Background())
			if verdict != c.verdict || !strings.Contains(reason, c.reason) || (c.reason == "" && reason != "") {
				t.Errorf("got %v %q, want %v holding %q", verdict, reason, c.verdict, c.reason)
			}
		})
	}
}

// The timers check asks unitNotFound first too: a missing bus is no user
// manager there, not units that are not installed.
func TestTimersReadAMissingBusAsNoUserManager(t *testing.T) {
	for _, c := range []struct{ name, said, reason string }{
		{"a missing bus", "Failed to connect to bus: No such file or directory", "no user manager"},
		{"a unit with no file", "Failed to get unit file state for x: No such file or directory", "installed here"},
	} {
		t.Run(c.name, func(t *testing.T) {
			check := &doctor.Timers{Units: []string{"mw-dispatch.service"}, Program: droppedBusSystemctl(t, "echo '"+c.said+"' >&2; exit 1")}
			verdict, reason := check.Probe(context.Background())
			if verdict != application.DoctorOK || !strings.Contains(reason, c.reason) {
				t.Errorf("got %v %q, want ok holding %q", verdict, reason, c.reason)
			}
		})
	}
}
