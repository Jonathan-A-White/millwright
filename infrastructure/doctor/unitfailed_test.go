package doctor_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// standIn writes a program that prints text and exits with status, and notes
// its arguments in args.
func standIn(t *testing.T, name, text string, status int) (program, args string) {
	t.Helper()
	dir := t.TempDir()
	args = filepath.Join(dir, "args")
	program = filepath.Join(dir, name)
	script := "#!/bin/sh\necho \"$*\" >> " + args + "\ncat <<'EOF'\n" + text + "\nEOF\nexit " + strconv.Itoa(status) + "\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, args
}

func TestUserUnitsRunByTimerReadsTheTimersLoadState(t *testing.T) {
	for _, tc := range []struct {
		state, unit string
		want        bool
	}{
		{"loaded", "mw-dispatch.service", true},
		{"not-found", "mw-report.service", false},
		{"loaded", "mw-dispatch.timer", false},
	} {
		program, args := standIn(t, "systemctl", tc.state, 0)
		got, err := doctor.UserUnits{Systemctl: program}.RunByTimer(context.Background(), tc.unit)
		if err != nil || got != tc.want {
			t.Errorf("%s with the timer %s: got %v, %v; want %v", tc.unit, tc.state, got, err, tc.want)
		}
		if data, _ := os.ReadFile(args); strings.HasSuffix(tc.unit, ".service") &&
			!strings.Contains(string(data), "--user show "+strings.TrimSuffix(tc.unit, ".service")+".timer") {
			t.Errorf("systemctl was run with %q", data)
		}
	}
}

func TestUserUnitsJournalTailAsksForTheLastLines(t *testing.T) {
	program, args := standIn(t, "journalctl", "line one\nline two", 0)
	got, err := doctor.UserUnits{Journalctl: program}.JournalTail(context.Background(), "mw-dispatch.service")
	if err != nil || got != "line one\nline two" {
		t.Fatalf("got %q, %v", got, err)
	}
	if data, _ := os.ReadFile(args); !strings.Contains(string(data), "--user -u mw-dispatch.service -n 20") {
		t.Errorf("journalctl was run with %q", data)
	}
}

func TestUserUnitsRanCleanSinceFindsSystemdsFinishedLine(t *testing.T) {
	since := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		journal string
		want    bool
	}{
		{"mw-dispatch.service: Failed with result 'exit-code'.\nFailed to start mw-dispatch.service - Dispatch.", false},
		{"started mw-gq6.716\nFinished mw-dispatch.service - Dispatch ready stories.", true},
		{"mw-dispatch.service: Deactivated successfully.", true},
		{"mw-dispatch.service: Succeeded.", true},
		{"Finished mw-doctor.service - Cure faults.", false},
		{"", false},
	} {
		program, args := standIn(t, "journalctl", tc.journal, 0)
		got, err := doctor.UserUnits{Journalctl: program}.RanCleanSince(context.Background(), "mw-dispatch.service", since)
		if err != nil || got != tc.want {
			t.Errorf("journal %q: got %v, %v; want %v", tc.journal, got, err, tc.want)
		}
		if data, _ := os.ReadFile(args); !strings.Contains(string(data), "--since @"+"1792756800") {
			t.Errorf("journalctl was run with %q", data)
		}
	}
}

func TestUnitFailureFilesKeepOneFailurePerUnit(t *testing.T) {
	files := doctor.UnitFailureFiles{Dir: filepath.Join(t.TempDir(), "unit-failed")}
	ctx := context.Background()
	if _, ok, err := files.Load(ctx, "mw-dispatch.service"); ok || err != nil {
		t.Fatalf("an empty directory: ok=%v err=%v", ok, err)
	}
	failure := application.UnitFailure{At: time.Date(2026, 10, 23, 12, 0, 5, 0, time.UTC), Journal: "a\nb"}
	if err := files.Save(ctx, "mw-dispatch.service", failure); err != nil {
		t.Fatal(err)
	}
	got, ok, err := files.Load(ctx, "mw-dispatch.service")
	if err != nil || !ok || !got.At.Equal(failure.At) || got.Journal != "a\nb" {
		t.Fatalf("got %+v, %v, %v", got, ok, err)
	}
	if _, ok, _ := files.Load(ctx, "mw-doctor.service"); ok {
		t.Error("another unit's failure was read")
	}
	if err := files.Clear(ctx, "mw-dispatch.service"); err != nil {
		t.Fatal(err)
	}
	if err := files.Clear(ctx, "mw-dispatch.service"); err != nil {
		t.Errorf("clearing none: %v", err)
	}
	if _, ok, _ := files.Load(ctx, "mw-dispatch.service"); ok {
		t.Error("the failure is still kept after Clear")
	}
}

func TestUnitFailureFilesReadAFileWrittenBeforeTheMailedMarkAsNotMailed(t *testing.T) {
	dir := t.TempDir()
	old := "2026-11-28T21:04:48Z\nJun 01 mw-usage-read: failed\nsecond line"
	if err := os.WriteFile(filepath.Join(dir, "mw-usage-read.service"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok, err := doctor.UnitFailureFiles{Dir: dir}.Load(context.Background(), "mw-usage-read.service")
	if err != nil || !ok {
		t.Fatalf("got %+v, %v, %v", got, ok, err)
	}
	if !got.MailedAt.IsZero() {
		t.Errorf("an old file reads as mailed at %v", got.MailedAt)
	}
	if got.Journal != "Jun 01 mw-usage-read: failed\nsecond line" {
		t.Errorf("the journal is %q", got.Journal)
	}
}

func TestUnitFailureFilesMailedMarkRoundTrips(t *testing.T) {
	files := doctor.UnitFailureFiles{Dir: t.TempDir()}
	ctx := context.Background()
	failure := application.UnitFailure{
		At:       time.Date(2026, 11, 28, 21, 4, 48, 0, time.UTC),
		MailedAt: time.Date(2026, 11, 28, 21, 34, 28, 0, time.UTC),
		Journal:  "a\nb",
	}
	if err := files.Save(ctx, "mw-usage-read.service", failure); err != nil {
		t.Fatal(err)
	}
	got, ok, err := files.Load(ctx, "mw-usage-read.service")
	if err != nil || !ok {
		t.Fatalf("got %+v, %v, %v", got, ok, err)
	}
	if !got.At.Equal(failure.At) || !got.MailedAt.Equal(failure.MailedAt) || got.Journal != "a\nb" {
		t.Errorf("got %+v, want %+v", got, failure)
	}
	// An unmailed failure stays unmailed through a save and a load.
	failure.MailedAt = time.Time{}
	if err := files.Save(ctx, "mw-usage-read.service", failure); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := files.Load(ctx, "mw-usage-read.service"); !got.MailedAt.IsZero() {
		t.Errorf("an unmailed failure loads as mailed at %v", got.MailedAt)
	}
}

// invocationStandIns writes a systemctl that answers with id for InvocationID
// and a journalctl that holds two invocations of the unit: the earlier one's
// lines name a failure, the later one's name another.
func invocationStandIns(t *testing.T, id string, systemctlStatus int) (systemctl, journalctl, args string) {
	t.Helper()
	dir := t.TempDir()
	args = filepath.Join(dir, "args")
	systemctl = filepath.Join(dir, "systemctl")
	journalctl = filepath.Join(dir, "journalctl")
	sc := "#!/bin/sh\necho \"$*\" >> " + args + "\necho '" + id + "'\nexit " + strconv.Itoa(systemctlStatus) + "\n"
	jc := "#!/bin/sh\necho \"$*\" >> " + args + "\n" +
		"case \"$*\" in\n" +
		"*_SYSTEMD_INVOCATION_ID=old-run*) echo 'old run: error: the first run broke';;\n" +
		"*_SYSTEMD_INVOCATION_ID=new-run*) echo 'starting'; echo 'REFUSED: the list shrank'; echo 'done with errors (see above)';;\n" +
		"*) echo 'a journal asked for with no invocation id' >&2; exit 2;;\n" +
		"esac\n"
	for path, text := range map[string]string{systemctl: sc, journalctl: jc} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return systemctl, journalctl, args
}

func TestUserUnitsFailedRunReadsTheJournalOfTheFailedInvocationOnly(t *testing.T) {
	systemctl, journalctl, args := invocationStandIns(t, "new-run", 0)
	run, err := doctor.UserUnits{Systemctl: systemctl, Journalctl: journalctl}.FailedRun(context.Background(), "mw-dispatch.service")
	if err != nil {
		t.Fatal(err)
	}
	if run.InvocationID != "new-run" {
		t.Errorf("the invocation id is %q", run.InvocationID)
	}
	if strings.Contains(run.Journal, "first run broke") || !strings.Contains(run.Journal, "REFUSED: the list shrank") {
		t.Errorf("the journal is %q: want the later run's lines and not the earlier run's", run.Journal)
	}
	data, _ := os.ReadFile(args)
	for _, want := range []string{"--user show mw-dispatch.service -p InvocationID --value", "--user _SYSTEMD_INVOCATION_ID=new-run"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the programs were run with %q, want %q among them", data, want)
		}
	}
	if said := application.SaidWhy(run.Journal, "mw-dispatch.service"); len(said) != 2 || said[0] != "REFUSED: the list shrank" {
		t.Errorf("said why: %q", said)
	}
}

func TestUserUnitsFailedRunSaysWhatItCouldNotRead(t *testing.T) {
	systemctl, journalctl, _ := invocationStandIns(t, "", 0)
	if _, err := (doctor.UserUnits{Systemctl: systemctl, Journalctl: journalctl}).FailedRun(context.Background(), "mw-dispatch.service"); err == nil || !strings.Contains(err.Error(), "no invocation id") {
		t.Errorf("an empty invocation id: %v", err)
	}
	systemctl, journalctl, _ = invocationStandIns(t, "new-run", 1)
	if _, err := (doctor.UserUnits{Systemctl: systemctl, Journalctl: journalctl}).FailedRun(context.Background(), "mw-dispatch.service"); err == nil {
		t.Error("a systemctl that fails: no error")
	}
	systemctl, journalctl, _ = invocationStandIns(t, "unknown-run", 0)
	if _, err := (doctor.UserUnits{Systemctl: systemctl, Journalctl: journalctl}).FailedRun(context.Background(), "mw-dispatch.service"); err != nil {
		t.Logf("a journalctl that has nothing for the id: %v", err)
	}
}
