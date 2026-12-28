package doctor_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

var windowsStateNow = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

const windowsStateScriptHash = "ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789"

// goodWindowsState is a state file the Windows task wrote a minute ago, with
// nothing wrong in it. A test changes one line of it.
func goodWindowsState() map[string]string {
	return map[string]string{
		"time":                  windowsStateNow.Add(-time.Minute).Format("2006-01-02T15:04:05Z"),
		"script_sha256":         windowsStateScriptHash,
		"boot_time":             "2026-11-20T08:00:00Z",
		"restart_pending":       "no",
		"restart_pending_since": "none",
		"vhdx_drive":            "D 536870912000 107374182400",
		"c_free":                "53687091200",
		"vhdx_size":             "214748364800",
		"memory_total":          "34359738368",
		"memory_free":           "8589934592",
		"ac_standby_timeout":    "0",
		"wsl_version":           "2.6.1.0",
		"task1":                 "Start WSL (millwright)|Ready|0|Interactive",
		"task2":                 "millwright-wsl-flag-watch|Running|267009|Interactive",
		"disk1":                 "Samsung SSD 980|SSD|Healthy",
		"wslconfig_memory":      "16GB",
		"wslconfig_processors":  "8",
		"wslconfig_swap":        "unset",
	}
}

// stateText renders the map as the task writes it: 'key value' lines, the
// task and disk lines repeated.
func stateText(m map[string]string) string {
	order := []string{"time", "script_sha256", "boot_time", "restart_pending", "restart_pending_since", "vhdx_drive", "c_free", "vhdx_size",
		"memory_total", "memory_free", "ac_standby_timeout", "wsl_version", "task1", "task2", "disk1", "wslconfig_memory", "wslconfig_processors", "wslconfig_swap"}
	var b strings.Builder
	for _, k := range order {
		v, ok := m[k]
		if !ok {
			continue
		}
		key := strings.TrimRight(k, "0123456789")
		if strings.HasPrefix(k, "wslconfig") || strings.HasPrefix(k, "restart") || strings.HasPrefix(k, "memory") || strings.HasPrefix(k, "script") {
			key = k
		}
		b.WriteString(key + " " + v + "\n")
	}
	return b.String()
}

func windowsStateCheck(t *testing.T, virt string, m map[string]string) *doctor.WindowsState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "windows-state")
	if m != nil {
		if err := os.WriteFile(path, []byte(stateText(m)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &doctor.WindowsState{Path: path, ScriptSHA256: windowsStateScriptHash, DetectVirt: detectVirt(virt), Now: func() time.Time { return windowsStateNow }}
}

func TestWindowsStateIsOkWhenNothingIsWrong(t *testing.T) {
	verdict, reason := windowsStateCheck(t, "wsl", goodWindowsState()).Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsOkNotWSLOffWSL(t *testing.T) {
	verdict, reason := windowsStateCheck(t, "none", nil).Probe(context.Background())
	if verdict != application.DoctorOK || !strings.Contains(reason, "not WSL") {
		t.Fatalf("expected ok, 'not WSL', got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyWithNoFileAndNamesTheInstallLine(t *testing.T) {
	verdict, reason := windowsStateCheck(t, "wsl", nil).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "windows-state") || !strings.Contains(reason, "mw host wsl-flag --install-line") {
		t.Fatalf("expected faulty naming the file and the install line, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyWhenTheFileIsOverTenMinutesOld(t *testing.T) {
	m := goodWindowsState()
	m["time"] = windowsStateNow.Add(-11 * time.Minute).Format("2006-01-02T15:04:05Z")
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "11 minutes") {
		t.Fatalf("expected faulty saying the state is 11 minutes old, got %v %q", verdict, reason)
	}
	m["time"] = windowsStateNow.Add(-9 * time.Minute).Format("2006-01-02T15:04:05Z")
	if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok at 9 minutes, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyWhenTheACStandbyTimeoutIsNotZero(t *testing.T) {
	m := goodWindowsState()
	m["ac_standby_timeout"] = "1800"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "standby") || !strings.Contains(reason, "1800") {
		t.Fatalf("expected faulty naming the standby timeout, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyForADisabledTaskAndAFailedTask(t *testing.T) {
	m := goodWindowsState()
	m["task1"] = "Start WSL (millwright)|Disabled|0|Interactive"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "Start WSL (millwright)") || !strings.Contains(reason, "disabled") {
		t.Fatalf("expected faulty naming the disabled task, got %v %q", verdict, reason)
	}
	m = goodWindowsState()
	m["task2"] = "millwright-wsl-flag-watch|Ready|2147942402|Interactive"
	verdict, reason = windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "millwright-wsl-flag-watch") || !strings.Contains(reason, "2147942402") {
		t.Fatalf("expected faulty naming the failed task and its result, got %v %q", verdict, reason)
	}
	// 'running' (267009) and 'has not yet run' (267011) are not failures
	m = goodWindowsState()
	m["task1"] = "Start WSL (millwright)|Ready|267011|Interactive"
	if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected a task that has not yet run to be ok, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyForADiskThatIsNotHealthy(t *testing.T) {
	m := goodWindowsState()
	m["disk1"] = "Samsung SSD 980|SSD|Warning"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "Samsung SSD 980") || !strings.Contains(reason, "Warning") {
		t.Fatalf("expected faulty naming the disk and its health, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsFaultyForAnInstalledScriptThatIsNotThisMws(t *testing.T) {
	m := goodWindowsState()
	m["script_sha256"] = "0000000000000000000000000000000000000000000000000000000000000000"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "mw host wsl-flag --install-line") {
		t.Fatalf("expected faulty with the cure: paste the install line again, got %v %q", verdict, reason)
	}
	// the hash is compared whatever its case
	m["script_sha256"] = strings.ToLower(windowsStateScriptHash)
	if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected a hash in lower case to match, got %v %q", verdict, reason)
	}
}

func TestWindowsStateNamesEachFaultAtOnce(t *testing.T) {
	m := goodWindowsState()
	m["ac_standby_timeout"] = "900"
	m["disk1"] = "Samsung SSD 980|SSD|Unhealthy"
	m["task1"] = "Start WSL (millwright)|Disabled|0|Interactive"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %v %q", verdict, reason)
	}
	for _, want := range []string{"standby", "Samsung SSD 980", "Start WSL (millwright)"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected every fault named, %q missing from %q", want, reason)
		}
	}
}

func TestWindowsStateSaysARestartPendingForOverThreeDaysInItsOkLine(t *testing.T) {
	m := goodWindowsState()
	m["restart_pending"] = "yes"
	m["restart_pending_since"] = windowsStateNow.Add(-4 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorOK || !strings.Contains(reason, "restart pending") || !strings.Contains(reason, "4 days") {
		t.Fatalf("expected ok saying a restart has been pending 4 days, got %v %q", verdict, reason)
	}
	m["restart_pending_since"] = windowsStateNow.Add(-2 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")
	verdict, reason = windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorOK || strings.Contains(reason, "restart pending") {
		t.Fatalf("expected a restart pending 2 days to go unsaid, got %v %q", verdict, reason)
	}
}

func TestWindowsStateCannotTellFromAFileItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "windows-state")
	if err := os.WriteFile(path, []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := &doctor.WindowsState{Path: path, DetectVirt: detectVirt("wsl"), Now: func() time.Time { return windowsStateNow }}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot tell, got %v %q", verdict, reason)
	}
}

// The cure is one note to the Mayor naming the faults: nothing on Windows can
// be changed from WSL.
func TestWindowsStateCureWritesOneNoteNamingTheFaults(t *testing.T) {
	m := goodWindowsState()
	m["ac_standby_timeout"] = "900"
	check := windowsStateCheck(t, "wsl", m)
	var notes []string
	check.Note = func(_ context.Context, text string) error { notes = append(notes, text); return nil }
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Fatal("expected faulty")
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "standby") || !strings.Contains(notes[0], "windows-state") {
		t.Errorf("expected one note naming the standby fault, got %q", notes)
	}
	if check.Name() != "windows-state" {
		t.Errorf("expected the name windows-state, got %q", check.Name())
	}
}

// windowsActsCheck is the check over a state file with a windows-acts file
// beside it holding acts (nil: no such file).
func windowsActsCheck(t *testing.T, acts []string) *doctor.WindowsState {
	t.Helper()
	w := windowsStateCheck(t, "wsl", goodWindowsState())
	if acts != nil {
		if err := os.WriteFile(filepath.Join(filepath.Dir(w.Path), "windows-acts"), []byte(strings.Join(acts, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func actAt(ago time.Duration, text string) string {
	return windowsStateNow.Add(-ago).Format("2006-01-02T15:04:05Z") + " " + text
}

func TestWindowsStateNamesTheNewestActOfTheLast24HoursInItsOkLine(t *testing.T) {
	w := windowsActsCheck(t, []string{
		actAt(30*time.Hour, "hung: restarted"),
		actAt(5*time.Hour, "not running: started"),
		actAt(2*time.Hour, "hung: restarted"),
	})
	verdict, reason := w.Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %v %q", verdict, reason)
	}
	if !strings.Contains(reason, "hung: restarted") || !strings.Contains(reason, "2026-11-21T10:00:00Z") {
		t.Errorf("expected the newest act (hung: restarted at 10:00) named, got %q", reason)
	}
	if strings.Contains(reason, "not running: started") {
		t.Errorf("only the newest act is named, got %q", reason)
	}
}

func TestWindowsStateNamesNoActOlderThan24Hours(t *testing.T) {
	w := windowsActsCheck(t, []string{actAt(25*time.Hour, "hung: restarted")})
	verdict, reason := w.Probe(context.Background())
	if verdict != application.DoctorOK || strings.Contains(reason, "hung: restarted") {
		t.Fatalf("expected ok naming no act older than 24 hours, got %v %q", verdict, reason)
	}
}

func TestWindowsStateIsOkWithNoActsFileAndSkipsGarbageLines(t *testing.T) {
	if verdict, reason := windowsActsCheck(t, nil).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with no windows-acts, got %v %q", verdict, reason)
	}
	w := windowsActsCheck(t, []string{"garbage", actAt(time.Hour, "down: started again"), "not-a-time something"})
	verdict, reason := w.Probe(context.Background())
	if verdict != application.DoctorOK || !strings.Contains(reason, "down: started again") {
		t.Fatalf("expected the one good act named, got %v %q", verdict, reason)
	}
}

func TestWindowsStateActsLineComesEvenWhenAnActIsInTheFuture(t *testing.T) {
	// a clock a little ahead of the writer's is not a reason to hide the act
	w := windowsActsCheck(t, []string{actAt(-2*time.Minute, "not running: started")})
	if _, reason := w.Probe(context.Background()); !strings.Contains(reason, "not running: started") {
		t.Fatalf("expected the act named, got %q", reason)
	}
}

// On the desktop (2026-11-22) a WSL host with no windows-state file was reported
// 'cured', way back 'nothing was changed on the host', while the file was still
// absent: the cure is a note, and a note puts nothing right. Run through the
// doctor with its cure, the check is faulty (the note written) and then damped,
// never cured, and the other hosts read it faulty on every tick.
func TestWindowsStateWithNoFileIsNeverReportedCuredByTheDoctor(t *testing.T) {
	check := windowsStateCheck(t, "wsl", nil)
	notes := 0
	check.Note = func(context.Context, string) error { notes++; return nil }
	now := windowsStateNow
	verdicts := apptest.NewFakeTracker()
	runner := application.Doctor{
		Checks: application.DoctorChecks{check},
		State:  apptest.NewFakeDoctorState(), Log: &apptest.FakeDoctorLog{}, Verdicts: verdicts,
		Host: "desktop", Now: func() time.Time { return now },
	}
	for _, at := range []time.Duration{0, 5 * time.Minute, 7 * time.Hour} {
		now = windowsStateNow.Add(at)
		report, _ := runner.Run(context.Background(), "", false)
		if len(report.Results) != 1 {
			t.Fatalf("at +%s: expected one result, got %+v", at, report.Results)
		}
		got := report.Results[0]
		if got.Verdict != "faulty" && got.Verdict != "damped" {
			t.Errorf("at +%s: expected faulty or damped, got %q (%s)", at, got.Verdict, got.String())
		}
		if strings.Contains(got.String(), "cured") {
			t.Errorf("at +%s: the report says cured: %s", at, got.String())
		}
		said, _ := verdicts.Note(context.Background(), application.DoctorVerdictKey("desktop"))
		if verdict, ok := application.ParseDoctorVerdict(said); !ok || len(verdict.Faulty) != 1 || verdict.Faulty[0].Check != doctor.WindowsStateName {
			t.Errorf("at +%s: expected the verdict to hold windows-state faulty, got %q", at, said)
		}
	}
	if notes != 2 {
		t.Errorf("expected one note at the start and one after the 6 hour damper, got %d", notes)
	}
}

// A drive that filled and was freed by the watcher (mw-6ww.185.4) is never healed
// in silence: the check is faulty for 24 hours after the act, so the Mayor is told
// to find what filled the drive.
func TestWindowsStateIsFaultyFor24HoursAfterTheDriveFilledAndWasFreed(t *testing.T) {
	freed := "drive full: freed (vhdx 305.0 GB -> 140.0 GB; D: free 0.5 GB -> 165.0 GB)"
	w := windowsActsCheck(t, []string{actAt(3*time.Hour, freed)})
	verdict, reason := w.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty after the drive was freed, got %v %q", verdict, reason)
	}
	for _, want := range []string{"the drive filled and was freed at 2026-11-21T09:00:00Z", "find what filled it"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected %q in %q", want, reason)
		}
	}
}

func TestWindowsStateIsOkAgain24HoursAfterTheDriveWasFreed(t *testing.T) {
	w := windowsActsCheck(t, []string{actAt(25*time.Hour, "drive full: freed (vhdx 305.0 GB -> 140.0 GB; D: free 0.5 GB -> 165.0 GB)")})
	if verdict, reason := w.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok after 24 hours, got %v %q", verdict, reason)
	}
}

func TestWindowsStateSaysAFailedFreeingOfTheDriveToo(t *testing.T) {
	w := windowsActsCheck(t, []string{actAt(time.Hour, "drive full: failed: diskpart exit 1 (vhdx 305.0 GB -> 305.0 GB; D: free 0.5 GB -> 0.5 GB)")})
	verdict, reason := w.Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "the drive filled and could not be freed at 2026-11-21T11:00:00Z") {
		t.Fatalf("expected faulty naming the failed freeing, got %v %q", verdict, reason)
	}
}

func TestWindowsStateOtherActsLeaveItOk(t *testing.T) {
	w := windowsActsCheck(t, []string{actAt(time.Hour, "hung: restarted")})
	if verdict, reason := w.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %v %q", verdict, reason)
	}
}

// The system drive (C:) is where WSL's swap files and crash dumps land, and the
// vhdx's own drive is watched by another check (mw-6ww.185.41).
func TestWindowsStateIsFaultyWhenTheSystemDriveIsUnderItsMarginAndNamesTheCure(t *testing.T) {
	m := goodWindowsState()
	m["c_free"] = "12000000000" // 12 GB, under the 15 GB default
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty with 12 GB free on C:, got %v %q", verdict, reason)
	}
	for _, want := range []string{"C:", "12.0 GB", "15.0 GB", "swap.vhdx", "wsl-crashes"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected %q in the fault, which must name the figures and the cure: %q", want, reason)
		}
	}
}

func TestWindowsStateIsOkWhenTheSystemDriveIsOverItsMargin(t *testing.T) {
	m := goodWindowsState()
	m["c_free"] = "16000000000"
	if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with 16 GB free on C:, got %v %q", verdict, reason)
	}
	m["c_free"] = "15000000000" // exactly the margin is not under it
	if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with exactly 15 GB free on C:, got %v %q", verdict, reason)
	}
}

func TestWindowsStateSystemDriveMarginIsTheHostsOwnWhenItSetsOne(t *testing.T) {
	m := goodWindowsState()
	m["c_free"] = "12000000000"
	check := windowsStateCheck(t, "wsl", m)
	check.SystemDriveMarginBytes = 10_000_000_000
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok with 12 GB free over a 10 GB margin, got %v %q", verdict, reason)
	}
	check = windowsStateCheck(t, "wsl", m)
	check.SystemDriveMarginBytes = 20_000_000_000
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorFaulty || !strings.Contains(reason, "20.0 GB") {
		t.Fatalf("expected faulty with 12 GB free under a 20 GB margin, got %v %q", verdict, reason)
	}
}

func TestWindowsStateSystemDriveCheckIsInertWithoutAReading(t *testing.T) {
	for _, c := range []string{"", "unknown", "garbage"} {
		m := goodWindowsState()
		if c == "" {
			delete(m, "c_free")
		} else {
			m["c_free"] = c
		}
		if verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background()); verdict != application.DoctorOK {
			t.Errorf("c_free %q: expected ok (the field is inert), got %v %q", c, verdict, reason)
		}
	}
}

// On the desktop (2026-12-25) the give way tick ended with 267014 (0x41306: the
// task was terminated) with 0.55 GB of Windows memory free. It is said as
// stopped before it ended, and no paste mends it (mw-gq6.2210).
func TestWindowsStateSaysATerminatedTaskWasStoppedBeforeItEnded(t *testing.T) {
	m := goodWindowsState()
	m["task1"] = "millwright give way (tick)|Ready|267014|Interactive"
	m["memory_free"] = "550000000"
	verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %v %q", verdict, reason)
	}
	for _, want := range []string{"millwright give way (tick)", "stopped before it ended", "267014", "short of memory", "look at Windows' memory first", "0.55 GB"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected %q in %q", want, reason)
		}
	}
	if strings.Contains(reason, "install-line") {
		t.Errorf("a stopped task is given no install line, got %q", reason)
	}
	if got := application.WindowsStateCure(reason); got != application.HostFitCureMemory {
		t.Errorf("expected the memory cure of mw host fit, got %q", got)
	}
}

// mw host fit reads the cure from this check's own words.
func TestWindowsStateFailedTaskWordsGiveTheCureOfTheTask(t *testing.T) {
	m := goodWindowsState()
	m["task1"] = "millwright give way (tick)|Ready|1|Interactive"
	_, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if got := application.WindowsStateCure(reason); got != application.HostFitCureGiveWay {
		t.Errorf("a give way task: cure %q of %q", got, reason)
	}
	m["task1"] = "millwright give way (tick)|Disabled|0|Interactive"
	_, reason = windowsStateCheck(t, "wsl", m).Probe(context.Background())
	if got := application.WindowsStateCure(reason); got != application.HostFitCureGiveWay {
		t.Errorf("a disabled give way task: cure %q of %q", got, reason)
	}
}

func TestWindowsStateOldFileSaysWindowsWasShortOfMemoryAtThatReading(t *testing.T) {
	old := func(free, cure string) string {
		m := goodWindowsState()
		m["time"] = windowsStateNow.Add(-17 * time.Minute).Format("2006-01-02T15:04:05Z")
		m["memory_free"] = free
		verdict, reason := windowsStateCheck(t, "wsl", m).Probe(context.Background())
		if verdict != application.DoctorFaulty || !strings.Contains(reason, "17 minutes old") {
			t.Fatalf("memory_free %q: expected faulty saying 17 minutes old, got %v %q", free, verdict, reason)
		}
		if got := application.WindowsStateCure(reason); got != cure {
			t.Errorf("memory_free %q: expected the cure %q, got %q", free, cure, got)
		}
		return reason
	}
	short := old("550000000", application.HostFitCureMemory)
	memory := strings.Index(short, "Windows was short of memory at that reading (0.55 GB free)")
	line := strings.Index(short, "mw host wsl-flag --install-line")
	if memory < 0 || line < 0 || memory > line {
		t.Errorf("expected the memory and its figure said before the install line, got %q", short)
	}
	for _, free := range []string{"8000000000", "1000000000", "unknown"} {
		reason := old(free, application.HostFitCureWindows)
		if strings.Contains(reason, "memory") || !strings.Contains(reason, "the Windows task has stopped, or the PC is asleep or off") {
			t.Errorf("memory_free %q: expected the line as before, got %q", free, reason)
		}
	}
}

// The note to the Mayor says what the finding says of Windows' memory
// (mw-gq6.2349).
func TestWindowsStateOldFileNoteSaysShortMemory(t *testing.T) {
	note := func(free string) string {
		m := goodWindowsState()
		m["time"] = windowsStateNow.Add(-17 * time.Minute).Format("2006-01-02T15:04:05Z")
		m["memory_free"] = free
		check := windowsStateCheck(t, "wsl", m)
		var said string
		check.Note = func(_ context.Context, text string) error { said = text; return nil }
		check.Probe(context.Background())
		if err := check.Cure(context.Background()); err != nil {
			t.Fatal(err)
		}
		return said
	}
	short := note("417738752")
	if want := "windows-state is 17 minutes old: Windows was short of memory at windows-state's last reading (0.42 GB free), so look at Windows' memory first."; !strings.Contains(short, want) {
		t.Errorf("expected the note to name the memory and its figure, got %q", short)
	}
	const today = "windows-state: the Windows side of this WSL host is not as it must be: windows-state is 17 minutes old" +
		". Nothing in WSL can change Windows; `mw host wsl-flag inventory` has the Windows task write the long report (windows-inventory.txt) and prints it."
	for _, free := range []string{"8000000000", "1000000000", "unknown"} {
		if got := note(free); got != today {
			t.Errorf("memory_free %q: expected the note as before, got %q", free, got)
		}
	}
}

// mw host fit asks why an old give way renew is a want of memory (mw-gq6.2307).
func TestWindowsStateGiveWayWantOfMemory(t *testing.T) {
	for _, c := range []struct{ name, tick, memory, want string }{
		{"the tick task stopped", "Ready|267014", "8000000000", "stopped before it ended"},
		{"0.42 GB free", "Ready|0", "417738752", "0.42 GB of memory free"},
		{"neither", "Ready|0", "8000000000", ""},
		{"a tick task that failed otherwise", "Ready|1", "8000000000", ""},
		{"no memory_free line", "Ready|0", "", ""},
	} {
		m := goodWindowsState()
		m["task1"] = "millwright give way (tick)|" + c.tick + "|Interactive"
		m["memory_free"] = c.memory
		if c.memory == "" {
			delete(m, "memory_free")
		}
		got := windowsStateCheck(t, "wsl", m).GiveWayWantOfMemory()
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: want %q, got %q", c.name, c.want, got)
		}
	}
	absent := &doctor.WindowsState{Path: filepath.Join(t.TempDir(), doctor.WindowsStateFile)}
	if got := absent.GiveWayWantOfMemory(); got != "" {
		t.Errorf("no windows-state file: want nothing said, got %q", got)
	}
}
