package application

import (
	"cmp"
	"context"
	"fmt"
	"strings"
)

// The output file of the specs' process and of the gate's process
// (check-<attempt>-specs.out, check-<attempt>-gate.out) is emptied when a process
// of the same attempt starts, so that a run again of the check, at a commit that
// moved, lost what the run before it printed, a failure with it (mw-gq6.2004). The
// output of the run before is therefore kept, when the next process starts, in a
// file of its own that no later run touches, as a failed whole check's log is
// (CheckFailedLogFileName), unless that run passed. Nothing reads these files as a
// result.

// CheckSpecsFailedFileName is the name of the file that keeps the which-th output
// of the changed specs' process of a story's attempt that did not pass:
// check-<attempt>-specs.failed.out for the first, .failed-2.out for the second, and
// so on, each its own file, never written over.
func CheckSpecsFailedFileName(attempt, which int) string {
	return failedOutName(fmt.Sprintf("check-%d-specs", max(attempt, 1)), which)
}

// CheckGateFailedFileName is the same for the process of a whole check:
// check-<attempt>-gate.failed.out, .failed-2.out, and so on.
func CheckGateFailedFileName(attempt, which int) string {
	return failedOutName(fmt.Sprintf("check-%d-gate", max(attempt, 1)), which)
}

func failedOutName(stem string, which int) string {
	if which <= 1 {
		return stem + ".failed.out"
	}
	return fmt.Sprintf("%s.failed-%d.out", stem, which)
}

// outputsKept is the most outputs of one process of one attempt that are kept
// apart; one past it is kept over the last.
const outputsKept = 50

// keepLastOut keeps what the last process of the attempt printed (the file outName,
// which the next process empties) in the next free failedName, unless it is empty
// or that run passed. A write that fails is noted, not a reason to stop the start.
func (k Check) keepLastOut(ctx context.Context, storyID, outName string, passed bool, failedName func(which int) string) {
	if passed || k.Logs == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	text, err := k.Logs.ReadRunFile(ctx, storyID, outName)
	if err != nil || strings.TrimSpace(text) == "" {
		return
	}
	which := 1
	for which < outputsKept {
		if _, err := k.Logs.ReadRunFile(ctx, storyID, failedName(which)); err != nil {
			break
		}
		which++
	}
	if _, err := k.Logs.PutRunFile(ctx, storyID, failedName(which), text); err != nil && k.Out != nil {
		fmt.Fprintf(k.Out, "  note    what the last run printed could not be kept in the run of %s: %v\n", storyID, err)
	}
}

// CheckGateFlakedFileName is the name of the file that keeps the which-th first
// run of a gate of a story's attempt that failed and was run again
// (mw-gq6.2335): check-<attempt>-gate.flaked.out, .flaked-2.out, and so on.
func CheckGateFlakedFileName(attempt, which int) string {
	stem := fmt.Sprintf("check-%d-gate", max(attempt, 1))
	if which <= 1 {
		return stem + ".flaked.out"
	}
	return fmt.Sprintf("%s.flaked-%d.out", stem, which)
}

// keepFirstRun keeps what first printed, a gate's failed run that has been made
// again, so that what the second run says does not lose which tests failed
// (mw-gq6.2335): in the next free CheckGateFlakedFileName of the close-out's
// attempt, in the story's run or the batch's folder, with mw check's own records
// standing for the vault it has none of. It reports the file's path from the
// vault's root, empty when nothing was kept: there was nothing to keep, or no
// place to keep it, or the write failed, which is a note and never a refusal.
//
// again is why the second run could not be made whole. A batch keeps nothing
// then: one that ran nothing gives its folder and number back, which a file in
// the folder would stop (mw-gq6.1925).
func (n Next) keepFirstRun(ctx context.Context, c *closeOut, report *NextReport, first Checked, again error) string {
	id := cmp.Or(c.keepsIn, c.id)
	var records CheckRecords = n.GateRecords
	if n.Vault != nil {
		records = n.Vault
	}
	// A label with a space in it, a batch with no folder, is no run's name.
	if strings.TrimSpace(first.Output) == "" || c.place != nil && again != nil || c.place == nil && (records == nil || strings.Contains(id, " ")) {
		return ""
	}
	ctx = context.WithoutCancel(ctx)
	// A batch's folder is this landing's own, so what it holds is counted; a
	// story's run is read, as an earlier close-out of the attempt wrote there too.
	which := 1
	if c.place != nil {
		if c.firstRuns != nil {
			*c.firstRuns++
			which = *c.firstRuns
		}
	} else {
		for which < outputsKept {
			if _, err := records.ReadRunFile(ctx, id, CheckGateFlakedFileName(c.attempt(), which)); err != nil {
				break
			}
			which++
		}
	}
	name := CheckGateFlakedFileName(c.attempt(), which)
	text := capRunLog(name, first.Output)
	var kept string
	var err error
	if c.place != nil {
		kept, err = n.putRunFile(ctx, c, name, text)
	} else if kept = runFilePath(id, name); kept != "" {
		_, err = records.PutRunFile(ctx, id, name, text)
	}
	if err != nil {
		note := fmt.Sprintf("what the first run printed could not be kept in the run of %s: %v", id, err)
		n.print("  note    " + note + "\n")
		report.Notes = append(report.Notes, note)
		return ""
	}
	// A story's file is one git ignores (runs/*/check-*), and is left there; a
	// batch's folder is committed by name, so the batch's records take it.
	if c.place != nil && c.firstRunRecords != nil && kept != "" {
		*c.firstRunRecords = append(*c.firstRunRecords, kept)
	}
	return kept
}

// firstRunKeptAt is the end of a Flaked note: where the first run's output is
// kept, when it was.
func firstRunKeptAt(said, kept string) string {
	if kept == "" || !strings.Contains(said, ". Flaked: ") {
		return said
	}
	return said + "; the first run's output is kept at " + kept
}
