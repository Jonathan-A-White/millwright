package application

import (
	"fmt"
	"strings"
)

// UnitRun is one run of a unit, the one that failed: its invocation id and
// everything it printed, systemd's own lines about it left out.
type UnitRun struct {
	InvocationID string
	Journal      string
}

// Said-why bounds: a failure mail names at most SaidWhyLines lines of the
// failed run, each cut at SaidWhyWidth characters.
const (
	SaidWhyLines = 5
	SaidWhyWidth = 200
)

// saidWhyWords are the words, in any letter case, of a line that names a failure.
var saidWhyWords = []string{"error", "refused", "failed", "fatal", "panic", "cannot"}

// SaidWhy is the first lines of a run's journal that name a failure, at most
// SaidWhyLines of them, each cut at SaidWhyWidth characters. A cause is said
// once, early, and a run may end on a generic line, so the first lines are
// taken, not the last. A line systemd wrote about the unit (it starts with the
// unit's name and a colon) is left out.
func SaidWhy(journal, unit string) []string {
	var said []string
	for _, line := range strings.Split(journal, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, unit+": ") || strings.HasPrefix(line, "Failed to start "+unit) {
			continue
		}
		lower := strings.ToLower(line)
		for _, word := range saidWhyWords {
			if strings.Contains(lower, word) {
				if r := []rune(line); len(r) > SaidWhyWidth {
					line = string(r[:SaidWhyWidth])
				}
				said = append(said, line)
				break
			}
		}
		if len(said) == SaidWhyLines {
			break
		}
	}
	return said
}

// saidWhyPart is the 'Said why:' part of a failure mail, from the failed run
// or from what could not be read of it.
func saidWhyPart(run UnitRun, unit string, readErr error) string {
	if readErr != nil {
		return fmt.Sprintf("Said why: not found; the failed run could not be read (%v)", readErr)
	}
	said := SaidWhy(run.Journal, unit)
	if len(said) == 0 {
		return "Said why: no line of that run names a failure"
	}
	return "Said why:\n  " + strings.Join(said, "\n  ")
}

// FailedRunCommand is the command that prints the whole of a failed run: the
// journal of its invocation, not the last lines of the unit's journal. Run on
// the host that mailed it. A run whose invocation id could not be read gets the
// last UnitFailedLogLines lines of the unit's journal instead.
func FailedRunCommand(run UnitRun, unit string, readErr error) string {
	if readErr != nil || run.InvocationID == "" {
		return JournalCommand(unit)
	}
	return fmt.Sprintf("journalctl --user _SYSTEMD_INVOCATION_ID=%s --no-pager", run.InvocationID)
}
