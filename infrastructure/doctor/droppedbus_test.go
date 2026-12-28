package doctor_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// droppedBus is what systemctl --user says on stderr, exit 1, when its call to
// the user manager's bus was dropped.
const droppedBus = "Transport endpoint is not connected"

// droppedBusSystemctl writes a stand-in named systemctl that first runs answers
// (shell lines that may answer a call and exit), then fails every other call as
// a dropped bus call does.
func droppedBusSystemctl(t *testing.T, answers string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for systemctl is a shell script")
	}
	program := filepath.Join(t.TempDir(), "systemctl")
	script := "#!/bin/sh\n" + answers + "\necho 'Failed to get properties: " + droppedBus + "' >&2\nexit 1\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	return program
}

// onPath puts program's directory first on PATH, for a check that runs
// "systemctl" by name.
func onPath(t *testing.T, program string) {
	t.Helper()
	t.Setenv("PATH", filepath.Dir(program)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func holdsDroppedBus(t *testing.T, what, text string) {
	t.Helper()
	if !strings.Contains(text, droppedBus) {
		t.Errorf("%s should hold %q, got %q", what, droppedBus, text)
	}
}

func probesCannotTellDroppedBus(t *testing.T, check application.DoctorCheck) {
	t.Helper()
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorCannotTell {
		t.Errorf("verdict = %v %q, want cannot-tell", verdict, reason)
	}
	holdsDroppedBus(t, "the reason", reason)
}

func TestTimersSayADroppedBusCallFromIsEnabled(t *testing.T) {
	probesCannotTellDroppedBus(t, &doctor.Timers{Units: []string{"mw-dispatch.service"}, Program: droppedBusSystemctl(t, "")})
}

func TestTimersSayADroppedBusCallFromIsActive(t *testing.T) {
	program := droppedBusSystemctl(t, `[ "$2" = is-enabled ] && { echo enabled; exit 0; }`)
	probesCannotTellDroppedBus(t, &doctor.Timers{Units: []string{"mw-dispatch.service"}, Program: program})
}

func TestTimersSayADroppedBusCallFromStart(t *testing.T) {
	program := droppedBusSystemctl(t, `[ "$2" = is-enabled ] && { echo enabled; exit 0; }
[ "$2" = is-active ] && { echo inactive; exit 3; }`)
	check := &doctor.Timers{Units: []string{"mw-dispatch.service"}, Program: program}
	err := check.Cure(context.Background())
	if err == nil {
		t.Fatal("the cure should fail")
	}
	holdsDroppedBus(t, "the cure's error", err.Error())
}

func TestDaemonReloadSaysADroppedBusCall(t *testing.T) {
	probesCannotTellDroppedBus(t, &doctor.DaemonReload{
		Units: []string{"mw-dispatch.service"}, Program: droppedBusSystemctl(t, ""), Root: func() bool { return false },
	})
}

func TestHostUpkeepSaysADroppedBusCall(t *testing.T) {
	onPath(t, droppedBusSystemctl(t, ""))
	check := newUpkeepWorld(t).check()
	check.TimerEnabled = nil
	probesCannotTellDroppedBus(t, check)
}

func TestUserUnitsSayADroppedBusCall(t *testing.T) {
	units := doctor.UserUnits{Systemctl: droppedBusSystemctl(t, "")}
	_, err := units.RunByTimer(context.Background(), "mw-dispatch.service")
	if err == nil {
		t.Fatal("RunByTimer should fail")
	}
	holdsDroppedBus(t, "RunByTimer's error", err.Error())
	_, err = units.FailedRun(context.Background(), "mw-dispatch.service")
	if err == nil {
		t.Fatal("FailedRun should fail")
	}
	holdsDroppedBus(t, "FailedRun's error", err.Error())
}

func TestUsageFreshSaysADroppedBusCall(t *testing.T) {
	onPath(t, droppedBusSystemctl(t, ""))
	check := usageFreshCheck(t, 11*time.Hour, 24*time.Hour)
	check.Timer = doctor.SystemctlUsageTimer
	// The timer's error is in the alarm's fix, not in a cannot-tell reason.
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Errorf("verdict = %v, want faulty", verdict)
	}
	holdsDroppedBus(t, "the reason", reason)
}

func TestWSLTrimSaysADroppedBusCall(t *testing.T) {
	probesCannotTellDroppedBus(t, &doctor.WSLTrim{Program: droppedBusSystemctl(t, ""), DetectVirt: detectVirt("wsl")})
}

func TestTunnelCureSaysADroppedBusCall(t *testing.T) {
	check := &doctor.Tunnel{Host: "vps", Systemctl: droppedBusSystemctl(t, "")}
	err := check.Cure(context.Background())
	if err == nil {
		t.Fatal("the cure should fail")
	}
	holdsDroppedBus(t, "the cure's error", err.Error())
}

func TestUnitEnvSaysADroppedBusCallFromTheListing(t *testing.T) {
	probesCannotTellDroppedBus(t, &doctor.UnitEnv{Program: droppedBusSystemctl(t, "")})
}

func TestUnitEnvSaysADroppedBusCallFromShow(t *testing.T) {
	program := droppedBusSystemctl(t, `case "$2" in list-*) echo 'mw-dispatch.service loaded'; exit 0 ;; esac`)
	probesCannotTellDroppedBus(t, &doctor.UnitEnv{Program: program})
}

// The words the checks already read off stderr and stdout are read as before.

func TestDroppedBusKeepsTheAnswersThatWereRight(t *testing.T) {
	const timer = "mw-dispatch.service"
	for _, c := range []struct {
		name, answers string
		verdict       application.Verdict
		want          string
	}{
		{"disabled is off", `echo disabled; exit 1`, application.DoctorOK, ""},
		{"no unit file is not installed", `echo 'Failed to get unit file state for x: No such file or directory' >&2; exit 1`, application.DoctorOK, "installed"},
		{"no user manager is n/a", `echo 'Failed to connect to bus: No medium found' >&2; exit 1`, application.DoctorOK, "no user manager"},
	} {
		t.Run(c.name, func(t *testing.T) {
			check := &doctor.Timers{Units: []string{timer}, Program: droppedBusSystemctl(t, c.answers)}
			verdict, reason := check.Probe(context.Background())
			if verdict != c.verdict || !strings.Contains(reason, c.want) {
				t.Errorf("got %v %q, want %v holding %q", verdict, reason, c.verdict, c.want)
			}
		})
	}
}
