package application

import (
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
