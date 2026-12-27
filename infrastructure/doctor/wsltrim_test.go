package doctor_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// fakeTrimSystemctl writes a stand-in for systemctl that answers
// `show fstrim.timer -p LoadState -p LastTriggerUSec --timestamp=unix` the way
// systemd 255 does: LastTriggerUSec empty for a timer that never ran, '@<unix
// seconds>' for one that did, and logs every call to a file this test reads
// back. loadState is what the timer's unit file says (loaded, not-found).
func fakeTrimSystemctl(t *testing.T, loadState, lastTrigger string) (program, callLog string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for systemctl is a shell script")
	}
	dir := t.TempDir()
	program = filepath.Join(dir, "systemctl-stand-in")
	callLog = filepath.Join(dir, "calls")
	script := fmt.Sprintf(`#!/bin/sh
echo "$*" >>%q
if [ "$1" = show ] && [ "$2" = fstrim.timer ]; then
  echo "LastTriggerUSec=%s"
  echo "LoadState=%s"
  exit 0
fi
exit 1
`, callLog, lastTrigger, loadState)
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	return program, callLog
}

func detectVirt(kind string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return kind, nil }
}

var trimNow = time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC)

func trimCheck(t *testing.T, virt, loadState, lastTrigger string) *doctor.WSLTrim {
	t.Helper()
	program, _ := fakeTrimSystemctl(t, loadState, lastTrigger)
	return &doctor.WSLTrim{Program: program, DetectVirt: detectVirt(virt), Now: func() time.Time { return trimNow }}
}

func unixAt(ago time.Duration) string { return fmt.Sprintf("@%d", trimNow.Add(-ago).Unix()) }

// A WSL host whose fstrim.timer never ran is the bug: the unit's
// ConditionVirtualization=!container stops it on WSL.
func TestWSLTrimIsFaultyWhenFstrimTimerNeverRan(t *testing.T) {
	check := trimCheck(t, "wsl", "loaded", "")
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty for a timer that never ran, got %v %q", verdict, reason)
	}
	for _, want := range []string{"never", "fstrim.timer", "mw host trim-setup"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected the reason to name %q, got %q", want, reason)
		}
	}
}

func TestWSLTrimIsFaultyWhenFstrimTimerLastRanOverEightDaysAgo(t *testing.T) {
	check := trimCheck(t, "wsl", "loaded", unixAt(8*24*time.Hour+time.Minute))
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty for a trim over 8 days old, got %v %q", verdict, reason)
	}
	for _, want := range []string{"8 days ago", "mw host trim-setup"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected the reason to name %q, got %q", want, reason)
		}
	}
}

func TestWSLTrimIsOkWhenFstrimTimerRanInTheLastEightDays(t *testing.T) {
	check := trimCheck(t, "wsl", "loaded", unixAt(7*24*time.Hour))
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok for a trim 7 days ago, got %v %q", verdict, reason)
	}
}

// A host that is not WSL trims by systemd's own timer; the check asks nothing
// of systemctl there.
func TestWSLTrimIsInertOnAHostThatIsNotWSL(t *testing.T) {
	program, callLog := fakeTrimSystemctl(t, "loaded", "")
	check := &doctor.WSLTrim{Program: program, DetectVirt: detectVirt("none"), Now: func() time.Time { return trimNow }}
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK || !strings.HasPrefix(reason, "n/a") {
		t.Fatalf("expected an n/a ok off WSL, got %v %q", verdict, reason)
	}
	if calls, _ := os.ReadFile(callLog); len(calls) != 0 {
		t.Errorf("expected systemctl not asked off WSL, got %q", calls)
	}
}

func TestWSLTrimCannotTellWithoutAnFstrimTimerUnit(t *testing.T) {
	check := trimCheck(t, "wsl", "not-found", "")
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorCannotTell || !strings.Contains(reason, "fstrim.timer") {
		t.Fatalf("expected cannot-tell naming fstrim.timer, got %v %q", verdict, reason)
	}
}

func TestWSLTrimCannotTellWhenSystemctlCannotBeRun(t *testing.T) {
	check := &doctor.WSLTrim{Program: "/no/such/systemctl", DetectVirt: detectVirt("wsl"), Now: func() time.Time { return trimNow }}
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell, got %v", verdict)
	}
}

// The cure needs root, which a Builder or the doctor has not: it is one note
// to the Mayor naming the command that files the Governor's step.
func TestWSLTrimCureWritesOneNoteNamingTheCommandAndChangesNothingElse(t *testing.T) {
	check := trimCheck(t, "wsl", "loaded", "")
	var notes []string
	check.Note = func(_ context.Context, text string) error { notes = append(notes, text); return nil }
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("cure: %v", err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "mw host trim-setup") || !strings.Contains(notes[0], "fstrim.timer") {
		t.Fatalf("expected one note naming the command, got %q", notes)
	}
	wait, cap := check.Damper()
	if wait < 24*time.Hour || cap != 0 {
		t.Errorf("expected a day's wait and no cap for a note-only cure, got %v %d", wait, cap)
	}
	if check.Name() != "wsl-trim" || check.WayBack() == "" {
		t.Errorf("unexpected name %q or empty way back", check.Name())
	}
}

// The root script is the one thing run as root on the host, by the hands step
// and inside the PowerShell line; it holds neither quote, so the line survives
// PowerShell and wsl.exe.
func TestWSLTrimRootScriptWritesBothDropInsAndRestartsTheTimer(t *testing.T) {
	script := doctor.WSLTrimRootScript()
	if strings.ContainsAny(script, "'\"`$") {
		t.Errorf("expected no quote, backtick or dollar in the script, got %q", script)
	}
	for _, want := range []string{
		"/etc/systemd/system/fstrim.timer.d/wsl.conf", "/etc/systemd/system/fstrim.service.d/wsl.conf",
		"systemctl daemon-reload", "systemctl restart fstrim.timer",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("expected the script to hold %q, got %q", want, script)
		}
	}
}

// An antivirus took the base64 form of this paste for a threat and quarantined
// the Governor's PowerShell history (mw-gq6.1431): the drop-in text is in the
// script as written, and nothing here decodes it.
func TestWSLTrimRootScriptWritesPlainText(t *testing.T) {
	script := doctor.WSLTrimRootScript()
	for _, banned := range []string{"base64", "encodedcommand"} {
		if strings.Contains(strings.ToLower(script), banned) {
			t.Errorf("expected plain text, the script holds %q: %q", banned, script)
		}
	}
	for _, path := range doctor.WSLTrimDropIns {
		if !strings.Contains(script, "> "+path) {
			t.Errorf("expected the script to write %s with a redirect, got %q", path, script)
		}
	}
	// two printfs: the service's drop-in is the [Unit] section and an empty
	// ConditionVirtualization=; the timer's adds its calendar (see the daily test)
	if got := strings.Count(script, `printf \[Unit]\\nConditionVirtualization=\\n > `+doctor.WSLTrimDropIns[1]); got != 1 {
		t.Errorf("expected the service drop-in printed as written, got %d in %q", got, script)
	}
	if got := strings.Count(script, `printf \[Unit]\\nConditionVirtualization=\\n`); got != 2 {
		t.Errorf("expected both drop-ins to start with the [Unit] section, got %d in %q", got, script)
	}
}

// mw-gq6.1614: a weekly fstrim is slower than the desktop's churn (about 60 GB
// a day) on a vhdx that fills its drive, so the timer's drop-in resets the
// calendar and sets it to daily.
func TestWSLTrimRootScriptSetsTheTimerDaily(t *testing.T) {
	script := doctor.WSLTrimRootScript()
	want := `printf \[Unit]\\nConditionVirtualization=\\n\[Timer]\\nOnCalendar=\\nOnCalendar=daily\\n > ` + doctor.WSLTrimDropIns[0]
	if !strings.Contains(script, want) {
		t.Errorf("expected the timer drop-in to reset OnCalendar= and set OnCalendar=daily, want %q in %q", want, script)
	}
	if strings.Contains(script, "weekly") {
		t.Errorf("expected no weekly calendar in %q", script)
	}
	if strings.ContainsAny(script, "'\"`$") {
		t.Errorf("expected no quote, backtick or dollar in the script, got %q", script)
	}
}

func TestWSLTrimPowerShellLineRunsTheScriptAsRootInUbuntu(t *testing.T) {
	line := doctor.WSLTrimPowerShellLine()
	prefix := "wsl -d Ubuntu-24.04 -u root -- sh -c '"
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, "'") {
		t.Fatalf("expected the line to be %s<script>', got %q", prefix, line)
	}
	if got := strings.TrimSuffix(strings.TrimPrefix(line, prefix), "'"); got != doctor.WSLTrimRootScript() {
		t.Errorf("expected the line to carry the root script, got %q", got)
	}
	if strings.Contains(line, "\n") || strings.HasPrefix(line, "PS ") {
		t.Errorf("expected one line with no prompt, got %q", line)
	}
}

func TestWSLTrimDropInsAreWhereTheProbeLooks(t *testing.T) {
	for _, path := range doctor.WSLTrimDropIns {
		if !strings.Contains(doctor.WSLTrimRootScript(), path) {
			t.Errorf("expected the script to write %s", path)
		}
	}
}

func TestWSLTrimProbeScriptSaysWSLAndDropIn(t *testing.T) {
	script := doctor.WSLTrimProbeScript()
	for _, want := range []string{"systemd-detect-virt", doctor.WSLTrimDropIns[0], doctor.WSLTrimDropIns[1],
		doctor.WSLTrimNotWSL, doctor.WSLTrimHasDropIn, doctor.WSLTrimLacksDropIn} {
		if !strings.Contains(script, want) {
			t.Errorf("expected the probe to hold %q", want)
		}
	}
}

// runTrimProbe runs the probe script as a shell does, with its two drop-in
// paths pointed at a temp dir (where the timer's holds timerText and the
// service's serviceText, a file absent when its text is empty) and a
// systemd-detect-virt that says virt.
func runTrimProbe(t *testing.T, virt, timerText, serviceText string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the probe is a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/sh\necho " + virt + "\n"
	if err := os.WriteFile(filepath.Join(bin, "systemd-detect-virt"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	script := doctor.WSLTrimProbeScript()
	for i, text := range []string{timerText, serviceText} {
		path := filepath.Join(dir, fmt.Sprintf("dropin%d.conf", i))
		if text != "" {
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		script = strings.ReplaceAll(script, doctor.WSLTrimDropIns[i], path)
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the probe script failed: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// mw-6ww.185.17: the probe said has-dropin for any host holding both files, so
// the daily calendar of mw-gq6.1614 reached no host already set up (the desktop,
// the Laptop, whose timer drop-in holds [Unit] ConditionVirtualization= only).
func TestWSLTrimProbeReadsTheOldWeeklyDropInAsNotDone(t *testing.T) {
	const old = "[Unit]\nConditionVirtualization=\n"
	const service = "[Unit]\nConditionVirtualization=\n"
	daily := old + "[Timer]\nOnCalendar=\nOnCalendar=daily\n"
	for _, tt := range []struct{ name, virt, timer, service, want string }{
		{"the old drop-in", "wsl", old, service, doctor.WSLTrimOldDropIn},
		{"the daily drop-in", "wsl", daily, service, doctor.WSLTrimHasDropIn},
		{"no timer drop-in", "wsl", "", service, doctor.WSLTrimLacksDropIn},
		{"no service drop-in", "wsl", daily, "", doctor.WSLTrimLacksDropIn},
		{"a weekly calendar set by hand", "wsl", old + "[Timer]\nOnCalendar=weekly\n", service, doctor.WSLTrimOldDropIn},
		{"not WSL", "none", old, service, doctor.WSLTrimNotWSL},
	} {
		if got := runTrimProbe(t, tt.virt, tt.timer, tt.service); got != tt.want {
			t.Errorf("%s: the probe printed %q, want %q", tt.name, got, tt.want)
		}
	}
}

// fakeTrimSystemctlCalendar is a stand-in for systemctl whose fstrim.timer ran at
// ranAt and whose calendar systemd lists as calendar (TimersCalendar, as `systemctl
// show` prints it).
func fakeTrimSystemctlCalendar(t *testing.T, ranAt time.Time, calendar string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for systemctl is a shell script")
	}
	program := filepath.Join(t.TempDir(), "systemctl-stand-in")
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = show ] && [ "$2" = fstrim.timer ]; then
  echo "LastTriggerUSec=@%d"
  echo "LoadState=loaded"
  echo "TimersCalendar={ OnCalendar=%s ; next_elapse=Mon 2026-11-09 00:00:00 UTC }"
  exit 0
fi
exit 1
`, ranAt.Unix(), calendar)
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	return program
}

// mw-6ww.185.17: a host whose fstrim timer is weekly is faulty even when the
// weekly trim ran lately, and the doctor names the root line that makes it daily.
func TestWSLTrimIsFaultyWhenFstrimTimerIsWeekly(t *testing.T) {
	program := fakeTrimSystemctlCalendar(t, trimNow.Add(-time.Hour), "weekly")
	check := &doctor.WSLTrim{Program: program, DetectVirt: detectVirt("wsl"), DropIns: []string{}, Now: func() time.Time { return trimNow }}
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty for a weekly timer that ran an hour ago, got %v %q", verdict, reason)
	}
	for _, want := range []string{"weekly", "daily", "mw host trim-setup", doctor.WSLTrimRootScript()} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected the reason to name %q, got %q", want, reason)
		}
	}
}

func TestWSLTrimIsOkWhenFstrimTimerIsDaily(t *testing.T) {
	program := fakeTrimSystemctlCalendar(t, trimNow.Add(-time.Hour), "daily")
	check := &doctor.WSLTrim{Program: program, DetectVirt: detectVirt("wsl"), DropIns: []string{}, Now: func() time.Time { return trimNow }}
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok for a daily timer that ran an hour ago, got %v %q", verdict, reason)
	}
}

// mw-gq6.1681: systemctl show lists a daily timer as '*-*-* 00:00:00', never the
// word daily, so a host with the daily drop-in set was called weekly.
func TestWSLTrimCountsSystemdsNormalizedDailyAsDaily(t *testing.T) {
	cases := []struct {
		calendar string
		daily    bool
	}{
		{"*-*-* 00:00:00", true},
		{"Mon *-*-* 00:00:00", false},
		{"Mon..Fri *-*-* 00:00:00", false},
		{"*-*-01 00:00:00", false},
	}
	for _, c := range cases {
		program := fakeTrimSystemctlCalendar(t, trimNow.Add(-time.Hour), c.calendar)
		check := &doctor.WSLTrim{Program: program, DetectVirt: detectVirt("wsl"), DropIns: []string{}, Now: func() time.Time { return trimNow }}
		verdict, reason := check.Probe(context.Background())
		if c.daily && verdict != application.DoctorOK {
			t.Errorf("calendar %q: expected ok, got %v %q", c.calendar, verdict, reason)
		}
		if !c.daily {
			if verdict != application.DoctorFaulty {
				t.Errorf("calendar %q: expected faulty, got %v %q", c.calendar, verdict, reason)
			} else if !strings.Contains(reason, "mw host trim-setup") {
				t.Errorf("calendar %q: expected the reason to name the cure, got %q", c.calendar, reason)
			}
		}
	}
}

// driveFreeCheck is the check over a report file in a temp dir holding text
// (nothing when text is empty and missing is true).
func driveFreeCheck(t *testing.T, virt string, text string, missing bool) *doctor.WSLDriveFree {
	t.Helper()
	path := filepath.Join(t.TempDir(), "windows-drive-free")
	if !missing {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatalf("writing the report: %v", err)
		}
	}
	return &doctor.WSLDriveFree{Path: path, DetectVirt: detectVirt(virt), Now: func() time.Time { return trimNow }}
}

// report is a line the Windows task writes: the drive, its free bytes, and the
// unix second it was read.
func report(drive string, freeGB float64, ago time.Duration) string {
	return fmt.Sprintf("%s %d %d\n", drive, int64(freeGB*(1<<30)), trimNow.Add(-ago).Unix())
}

// The desktop's D: sat at 0.01 GB free with nothing in the doctor able to see
// it (mw-gq6.1366): a free figure under 5 GB is the alarm.
func TestWSLDriveFreeIsFaultyUnderFiveGigabytes(t *testing.T) {
	check := driveFreeCheck(t, "wsl", report("D:", 0.01, time.Minute), false)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty for 0.01 GB free, got %v %q", verdict, reason)
	}
	for _, want := range []string{"D:", "0.0 GB free", "5 GB", "wsl --shutdown"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected the reason to hold %q, got %q", want, reason)
		}
	}
}

func TestWSLDriveFreeIsOkWhenWellOverTheFloorsAndSaysTheFigure(t *testing.T) {
	check := driveFreeCheck(t, "wsl", report("D:", 42, time.Minute), false)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK || !strings.Contains(reason, "D:") || !strings.Contains(reason, "42 GB free") {
		t.Fatalf("expected ok saying D: has 42 GB free, got %v %q", verdict, reason)
	}
	// At exactly 5 GB it is no longer the full drive's alarm: dispatch is
	// refusing, said as a warning (mw-gq6.1428).
	check = driveFreeCheck(t, "wsl", report("C:", 5, time.Minute), false)
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorFaulty || strings.Contains(reason, "wsl --shutdown") || !strings.Contains(reason, "refusing now") {
		t.Fatalf("expected the warning that dispatch is refusing at exactly 5 GB, got %v %q", verdict, reason)
	}
}

func TestWSLDriveFreeIsInertOnAHostThatIsNotWSL(t *testing.T) {
	check := driveFreeCheck(t, "none", "", true)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK || !strings.HasPrefix(reason, "n/a") {
		t.Fatalf("expected an n/a ok off WSL, got %v %q", verdict, reason)
	}
}

// A WSL host with no report is a host whose Windows drive nothing can see: a
// named alarm (the Laptop had none, mw-gq6.1428), with the line that installs
// the task that writes it.
func TestWSLDriveFreeIsFaultyWithoutAReportAndNamesTheInstallLine(t *testing.T) {
	check := driveFreeCheck(t, "wsl", "", true)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty with no report, got %v %q", verdict, reason)
	}
	if !strings.Contains(reason, "mw host wsl-flag --install-line") {
		t.Errorf("expected the reason to name the install line, got %q", reason)
	}
}

// A report it cannot read is one it cannot tell from; one over a day old is a
// task that is not running, faulty (TestAWSLHostMissingEitherInstallIsAStandingAlarm).
func TestWSLDriveFreeCannotTellFromAReportItCannotRead(t *testing.T) {
	for name, text := range map[string]string{
		"garbage":   "not a report\n",
		"no number": "D: lots " + fmt.Sprint(trimNow.Unix()) + "\n",
	} {
		verdict, reason := driveFreeCheck(t, "wsl", text, false).Probe(context.Background())
		if verdict != application.DoctorCannotTell {
			t.Errorf("%s: expected cannot-tell, got %v %q", name, verdict, reason)
		}
	}
}

// A stale report does not hide a full drive: what it last said is still said.
func TestWSLDriveFreeStaleReportStillSaysAFullDrive(t *testing.T) {
	verdict, reason := driveFreeCheck(t, "wsl", report("D:", 0.01, 3*24*time.Hour), false).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "3 days old") {
		t.Fatalf("expected faulty naming the report's age, got %v %q", verdict, reason)
	}
}

func TestWSLDriveFreeCureWritesOneNoteAndChangesNothingElse(t *testing.T) {
	check := driveFreeCheck(t, "wsl", report("D:", 0.01, time.Minute), false)
	var notes []string
	check.Note = func(_ context.Context, text string) error { notes = append(notes, text); return nil }
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("cure: %v", err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "5 GB") {
		t.Fatalf("expected one note naming the threshold, got %q", notes)
	}
	if wait, cap := check.Damper(); wait <= 0 || cap != 0 {
		t.Errorf("expected a wait and no cap for a note-only cure, got %v %d", wait, cap)
	}
	if check.Name() != "wsl-drive-free" || check.WayBack() == "" {
		t.Errorf("unexpected name %q or empty way back", check.Name())
	}
}

// mw-gq6.1428: a second, higher floor (30 GB) warns before dispatch's own
// (15 GB) stops it, and says so; the 5 GB faulty floor is as it was.
func TestWSLDriveFreeWarnsUnderTheHigherFloor(t *testing.T) {
	check := driveFreeCheck(t, "wsl", report("D:", 25, time.Minute), false)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected a warning (faulty) for 25 GB free, got %v %q", verdict, reason)
	}
	for _, want := range []string{"D:", "25.0 GB", "30 GB", "low, not yet refusing", "15 GB"} {
		if !strings.Contains(reason, want) {
			t.Errorf("expected the warning to hold %q, got %q", want, reason)
		}
	}
	if strings.Contains(reason, "wsl --shutdown") {
		t.Errorf("a warning is not the full drive's alarm, got %q", reason)
	}
	// The cure's note says it is a low warning, not the drive full.
	var note string
	check.Note = func(_ context.Context, text string) error { note = text; return nil }
	if err := check.Cure(context.Background()); err != nil || !strings.Contains(note, "not yet refusing") {
		t.Errorf("expected the cure to note a low, not-yet-refusing drive, got %q (%v)", note, err)
	}

	check = driveFreeCheck(t, "wsl", report("D:", 40, time.Minute), false)
	if verdict, reason := check.Probe(context.Background()); verdict != application.DoctorOK || !strings.Contains(reason, "40 GB free") {
		t.Errorf("expected ok for 40 GB free, got %v %q", verdict, reason)
	}

	check = driveFreeCheck(t, "wsl", report("D:", 3, time.Minute), false)
	verdict, reason = check.Probe(context.Background())
	if verdict != application.DoctorFaulty || strings.Contains(reason, "not yet refusing") || !strings.Contains(reason, "wsl --shutdown") {
		t.Errorf("expected the faulty alarm for 3 GB free, got %v %q", verdict, reason)
	}

	// The warning floor is the config's: 50 GB warns 40 GB free.
	check = driveFreeCheck(t, "wsl", report("D:", 40, time.Minute), false)
	check.WarnGB = 50
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Errorf("expected a warning at 40 GB free under a 50 GB warning floor, got %v", verdict)
	}
}

// mw-gq6.1490: a WSL host whose config names the mount of its Windows drive
// (the Laptop's /mnt/c) writes the drive's report itself from statfs, in the
// format the Windows task writes, before reading it.
func TestWSLDriveFreeWritesItsOwnReportFromTheMount(t *testing.T) {
	mount := t.TempDir()
	const freeBytes = int64(48) << 30
	statfs := func(path string) (int64, error) {
		if path != mount {
			t.Errorf("statfs read %q, want the mount %q", path, mount)
		}
		return freeBytes, nil
	}
	check := driveFreeCheck(t, "wsl", "", true)
	check.Mount, check.MountDrive, check.Statfs = mount, "C:", statfs

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK || !strings.Contains(reason, "C: has 48 GB free") {
		t.Fatalf("expected ok saying C: has 48 GB free, got %v %q", verdict, reason)
	}
	raw, err := os.ReadFile(check.Path)
	if err != nil {
		t.Fatalf("expected the probe to write the report: %v", err)
	}
	if want := fmt.Sprintf("C: %d %d\n", freeBytes, trimNow.Unix()); string(raw) != want {
		t.Errorf("report = %q, want %q", raw, want)
	}

	// A report the Windows task wrote is overwritten by the fresher reading.
	if err := os.WriteFile(check.Path, []byte(report("C:", 1, time.Hour)), 0o644); err != nil {
		t.Fatal(err)
	}
	if verdict, reason = check.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected the self-written reading over the old report, got %v %q", verdict, reason)
	}

	// The key unset: nothing is written, and the task's report is read as before.
	check = driveFreeCheck(t, "wsl", "", true)
	check.Statfs = statfs
	if verdict, _ = check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Errorf("expected faulty with no key and no report, got %v", verdict)
	}
	if _, err := os.Stat(check.Path); err == nil {
		t.Errorf("a report was written with the key unset")
	}
	check = driveFreeCheck(t, "wsl", report("D:", 42, time.Minute), false)
	check.Statfs = statfs
	if verdict, reason = check.Probe(context.Background()); verdict != application.DoctorOK || !strings.Contains(reason, "D: has 42 GB free") {
		t.Errorf("expected the task's report read with the key unset, got %v %q", verdict, reason)
	}

	// The mount named but absent: nothing is written, and the task's report is read.
	check = driveFreeCheck(t, "wsl", report("D:", 42, time.Minute), false)
	check.Mount, check.MountDrive, check.Statfs = filepath.Join(t.TempDir(), "no-such-mount"), "C:", statfs
	if verdict, reason = check.Probe(context.Background()); verdict != application.DoctorOK || !strings.Contains(reason, "D: has 42 GB free") {
		t.Errorf("expected the task's report read with the mount absent, got %v %q", verdict, reason)
	}
	check = driveFreeCheck(t, "wsl", "", true)
	check.Mount, check.MountDrive, check.Statfs = filepath.Join(t.TempDir(), "no-such-mount"), "C:", statfs
	check.Probe(context.Background())
	if _, err := os.Stat(check.Path); err == nil {
		t.Errorf("a report was written for a mount that is absent")
	}
}

// A host that is not WSL writes nothing, mount or no mount.
func TestWSLDriveFreeWritesNoReportOffWSL(t *testing.T) {
	check := driveFreeCheck(t, "none", "", true)
	check.Mount, check.MountDrive = t.TempDir(), "C:"
	check.Statfs = func(string) (int64, error) { return 1 << 40, nil }
	check.Probe(context.Background())
	if _, err := os.Stat(check.Path); err == nil {
		t.Errorf("a report was written on a host that is not WSL")
	}
}

// systemd 255 prints `systemctl show` times in the host's zone whatever
// --timestamp=unix says: the Laptop (America/New_York) printed 'EST' and every
// timer read as never run (mw-6ww.185.22).
func TestSystemdTimeReadsALocalZoneUTCAndUnixForms(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("no tz database: %v", err)
	}
	saved := time.Local
	time.Local = zone
	defer func() { time.Local = saved }()

	for _, tc := range []struct {
		in   string
		want time.Time
	}{
		{"Sat 2026-11-21 20:47:28 EST", time.Date(2026, 11, 22, 1, 47, 28, 0, time.UTC)},
		{"Tue 2026-11-17 14:12:19 UTC", time.Date(2026, 11, 17, 14, 12, 19, 0, time.UTC)},
		{"@1763769000", time.Unix(1763769000, 0)},
	} {
		got, ok := doctor.SystemdTime(tc.in)
		if !ok || !got.Equal(tc.want) {
			t.Errorf("SystemdTime(%q) = %v, %v; want %v", tc.in, got, ok, tc.want)
		}
	}
	for _, in := range []string{"", "n/a", "@0"} {
		if _, ok := doctor.SystemdTime(in); ok {
			t.Errorf("SystemdTime(%q) says it ran", in)
		}
	}
}

// On the desktop (2026-12-25) wsl-drive-free said only that the task had stopped
// while windows-state's last reading beside it held 0.42 GB of memory free: no
// install paste mends a task that Windows has no memory to run (mw-gq6.2307).
func TestWSLDriveFreeOldReportSaysShortMemory(t *testing.T) {
	const stopped = "the Windows task has stopped writing it"
	old := func(memoryFree string) (string, []string) {
		check := driveFreeCheck(t, "wsl", report("D:", 50, 48*time.Hour), false)
		if memoryFree != "" {
			state := "time 2026-11-22T12:00:00Z\nmemory_free " + memoryFree + "\n"
			path := filepath.Join(filepath.Dir(check.Path), doctor.WindowsStateFile)
			if err := os.WriteFile(path, []byte(state), 0o644); err != nil {
				t.Fatalf("writing windows-state: %v", err)
			}
		}
		var notes []string
		check.Note = func(_ context.Context, text string) error { notes = append(notes, text); return nil }
		verdict, reason := check.Probe(context.Background())
		if verdict != application.DoctorFaulty || !strings.Contains(reason, "2 days old") {
			t.Fatalf("memory_free %q: expected faulty saying 2 days old, got %v %q", memoryFree, verdict, reason)
		}
		if err := check.Cure(context.Background()); err != nil {
			t.Fatalf("cure: %v", err)
		}
		return reason, notes
	}

	reason, notes := old("417738752")
	memory := strings.Index(reason, "Windows was short of memory at windows-state's last reading (0.42 GB free)")
	line := strings.Index(reason, "mw host wsl-flag --install-line")
	if memory < 0 || line < 0 || memory > line {
		t.Errorf("expected the memory and its figure said before the install line, got %q", reason)
	}
	if strings.Contains(reason, stopped) {
		t.Errorf("a PC short of memory is not told its task has stopped, got %q", reason)
	}
	note := strings.Join(notes, "\n")
	if m, l := strings.Index(note, "0.42 GB free"), strings.Index(note, "install-line"); m < 0 || l < 0 || m > l {
		t.Errorf("expected the note to say the memory before the install line, got %q", note)
	}

	for _, free := range []string{"8000000000", "1000000000", "unknown", ""} {
		reason, notes := old(free)
		if strings.Contains(reason, "memory") || !strings.Contains(reason, stopped) {
			t.Errorf("memory_free %q: expected the line as before, got %q", free, reason)
		}
		if note := strings.Join(notes, "\n"); strings.Contains(note, "memory") {
			t.Errorf("memory_free %q: expected the note as before, got %q", free, note)
		}
	}
}
