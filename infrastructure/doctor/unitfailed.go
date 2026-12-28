package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

var (
	_ application.UnitSystem   = (*UserUnits)(nil)
	_ application.UnitFailures = (*UnitFailureFiles)(nil)
)

// UnitFailedLines is how many lines of a unit's journal a failure keeps and
// mails.
const UnitFailedLines = 20

// UserUnits is application.UnitSystem over this user's systemd, read through
// systemctl --user and journalctl --user.
type UserUnits struct {
	// Systemctl and Journalctl are the programs run; empty reads the name on PATH.
	Systemctl, Journalctl string
}

// RunByTimer implements application.UnitSystem: the unit's own timer, named
// after it (mw-dispatch.service is run by mw-dispatch.timer), is a unit
// systemd has loaded. A unit that is not a service has none.
func (s UserUnits) RunByTimer(ctx context.Context, unit string) (bool, error) {
	base, ok := strings.CutSuffix(unit, ".service")
	if !ok {
		return false, nil
	}
	out, err := exec.CommandContext(ctx, orDefault(s.Systemctl, "systemctl"),
		"--user", "show", base+".timer", "-p", "LoadState", "--value").Output()
	if err != nil {
		return false, fmt.Errorf("asking systemctl about %s.timer: %w", base, withStderr(err))
	}
	return strings.TrimSpace(string(out)) == "loaded", nil
}

// JournalTail implements application.UnitSystem.
func (s UserUnits) JournalTail(ctx context.Context, unit string) (string, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, orDefault(s.Journalctl, "journalctl"),
		"--user", "-u", unit, "-n", strconv.Itoa(UnitFailedLines), "--no-pager")
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimRight(out.String(), "\n"), err
}

// FailedRun implements application.UnitSystem: the invocation id systemd holds
// for the unit (its latest run, which is the one that has just failed when the
// unit's OnFailure= unit runs), and the journal lines of that invocation. Those
// lines are the unit's own (_SYSTEMD_INVOCATION_ID); systemd's lines about the
// unit carry INVOCATION_ID and are not among them. The text is cut at
// failedRunBytes.
func (s UserUnits) FailedRun(ctx context.Context, unit string) (application.UnitRun, error) {
	out, err := exec.CommandContext(ctx, orDefault(s.Systemctl, "systemctl"),
		"--user", "show", unit, "-p", "InvocationID", "--value").Output()
	if err != nil {
		return application.UnitRun{}, fmt.Errorf("asking systemctl for the invocation of %s: %w", unit, withStderr(err))
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return application.UnitRun{}, fmt.Errorf("systemctl holds no invocation id for %s", unit)
	}
	journal, err := exec.CommandContext(ctx, orDefault(s.Journalctl, "journalctl"),
		"--user", "_SYSTEMD_INVOCATION_ID="+id, "--no-pager", "-o", "cat").Output()
	if err != nil {
		return application.UnitRun{}, fmt.Errorf("reading the journal of invocation %s: %w", id, err)
	}
	if len(journal) > failedRunBytes {
		journal = journal[:failedRunBytes]
	}
	return application.UnitRun{InvocationID: id, Journal: string(journal)}, nil
}

// failedRunBytes is how much of a failed run's journal is read for the lines
// that say why: a run's cause is early, and a mail never carries the run.
const failedRunBytes = 4 << 20

// RanCleanSince implements application.UnitSystem: the journal since then holds
// the line systemd logs when a oneshot service finishes without failing.
func (s UserUnits) RanCleanSince(ctx context.Context, unit string, since time.Time) (bool, error) {
	out, err := exec.CommandContext(ctx, orDefault(s.Journalctl, "journalctl"),
		"--user", "-u", unit, "--since", "@"+strconv.FormatInt(since.Unix(), 10), "--no-pager", "-o", "cat").Output()
	if err != nil {
		return false, fmt.Errorf("reading the journal of %s: %w", unit, err)
	}
	return journalShowsCleanRun(string(out), unit), nil
}

// journalShowsCleanRun says whether journal text (message lines only) holds
// systemd's word that unit ended without failing: "Finished <unit> - ...", or,
// from a systemd that logs it, "<unit>: Deactivated successfully." (older ones:
// "<unit>: Succeeded.").
func journalShowsCleanRun(text, unit string) bool {
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "Finished "+unit):
			return true
		case strings.HasPrefix(line, unit+": Deactivated successfully"), strings.HasPrefix(line, unit+": Succeeded"):
			return true
		}
	}
	return false
}

func orDefault(program, fallback string) string {
	if program != "" {
		return program
	}
	return fallback
}

// UnitFailureFiles keeps each unit's first failure in a file of its own in Dir
// named for the unit: the failure's time on the first line, followed, once the
// Mayor was mailed of it, by a space and the time of that mail; the journal's
// lines after it. A file with no second time reads as not mailed.
type UnitFailureFiles struct{ Dir string }

// Load implements application.UnitFailures. A file that cannot be read as a
// failure is an error, not a missing one.
func (f UnitFailureFiles) Load(_ context.Context, unit string) (application.UnitFailure, bool, error) {
	data, err := os.ReadFile(f.path(unit))
	if errors.Is(err, os.ErrNotExist) {
		return application.UnitFailure{}, false, nil
	}
	if err != nil {
		return application.UnitFailure{}, false, err
	}
	first, journal, _ := strings.Cut(string(data), "\n")
	times := strings.Fields(first)
	if len(times) == 0 {
		times = []string{""}
	}
	at, err := time.Parse(time.RFC3339Nano, times[0])
	if err != nil {
		return application.UnitFailure{}, false, fmt.Errorf("%s does not start with a time: %w", f.path(unit), err)
	}
	var mailed time.Time
	if len(times) > 1 {
		if mailed, err = time.Parse(time.RFC3339Nano, times[1]); err != nil {
			return application.UnitFailure{}, false, fmt.Errorf("%s has a mailed mark that is not a time: %w", f.path(unit), err)
		}
	}
	return application.UnitFailure{At: at, MailedAt: mailed, Journal: journal}, true, nil
}

// Save implements application.UnitFailures.
func (f UnitFailureFiles) Save(_ context.Context, unit string, failure application.UnitFailure) error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	head := failure.At.UTC().Format(time.RFC3339Nano)
	if !failure.MailedAt.IsZero() {
		head += " " + failure.MailedAt.UTC().Format(time.RFC3339Nano)
	}
	return os.WriteFile(f.path(unit), []byte(head+"\n"+failure.Journal), 0o644)
}

// Clear implements application.UnitFailures.
func (f UnitFailureFiles) Clear(_ context.Context, unit string) error {
	if err := os.Remove(f.path(unit)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (f UnitFailureFiles) path(unit string) string { return filepath.Join(f.Dir, unit) }
