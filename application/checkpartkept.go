package application

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// A part that failed once and passed on its run again left nothing to name the
// flake by: the next run of the part wrote over its record, its output file and its
// progress file, a run again counted only the second run, and the record kept the
// last CheckLines lines, which can be below the failure line. Each run of a part
// that fails (or hangs) is therefore kept, when it ends, in a file of its own that
// no later run of the part touches, with the failing tests read from the whole of
// its output (mw-gq6.1970). The part's record names them too. Nothing reads these
// files as a result: mw next's trust of a check reads CheckPartFileName alone.

// CheckPartFailedFileName is the name of the file that keeps the which-th run of
// part n of a story's attempt that failed or hung: check-<attempt>-part-<n>.failed.log
// for the first, .failed-2.log for the second, and so on, each its own file, never
// written over. Its ending keeps it apart from the part's record, which ends .log
// after the part number, and from the check's log.
func CheckPartFailedFileName(attempt, n, which int) string {
	if attempt < 1 {
		attempt = 1
	}
	if which <= 1 {
		return fmt.Sprintf("check-%d-part-%d.failed.log", attempt, n)
	}
	return fmt.Sprintf("check-%d-part-%d.failed-%d.log", attempt, n, which)
}

// CheckPartProgressFailedFileName is the name of the file that keeps the which-th
// progress of part n of a story's attempt that did not pass, as the part's progress
// file (CheckPartProgressFileName) held it when the part started again:
// check-<attempt>-part-<n>.failed.prog for the first, .failed-2.prog for the second,
// and so on, each its own file, never written over (mw-gq6.2006).
func CheckPartProgressFailedFileName(attempt, n, which int) string {
	if attempt < 1 {
		attempt = 1
	}
	if which <= 1 {
		return fmt.Sprintf("check-%d-part-%d.failed.prog", attempt, n)
	}
	return fmt.Sprintf("check-%d-part-%d.failed-%d.prog", attempt, n, which)
}

// keepLastProgress keeps what the part's last run streamed to its progress file,
// which the next start of the part empties, in the next free
// CheckPartProgressFailedFileName, unless that run passed (its record says so) or
// the file is empty (mw-gq6.2006). It is read before the record is made to say that
// the part is running.
func (k Check) keepLastProgress(ctx context.Context, c *closeOut, attempt int) {
	passed := false
	if k.Records != nil {
		if record, err := k.Records.ReadRunFile(ctx, c.id, CheckPartFileName(attempt, k.Part)); err == nil {
			lines := strings.Split(record, "\n")
			passed = len(lines) >= 2 && strings.TrimSpace(lines[1]) == partPassed
		}
	}
	k.keepLastOut(ctx, c.id, CheckPartProgressFileName(attempt, k.Part), passed,
		func(which int) string { return CheckPartProgressFailedFileName(attempt, k.Part, which) })
}

// partFailuresKept is the most failed runs of one part of one attempt that are kept
// apart; a run past it is kept over the last.
const partFailuresKept = 50

// partRecordOf is the record of a part's run: head, its first line, the commit it ran
// at and the word of its gate (dataState.recordHead), what it came to, for a failed run the tests its whole output says failed, less
// those shown leaves out (redShown), and the last CheckLines lines of its output.
func partRecordOf(head, result string, checked Checked, shown redShown) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n", head, result)
	if !checked.Passed {
		if block := shown.block(checked.Output); block != "" {
			b.WriteString(block + "\n")
		}
	}
	b.WriteString(checked.Tail(CheckLines) + "\n")
	return b.String()
}

// tipAfterRun is tip when the branch's tip is still it after the part ran, empty
// when it moved or could not be read: the record names a commit only when nothing
// else was in the worktree and the tip did not move while the part ran.
func (k Check) tipAfterRun(ctx context.Context, c *closeOut, tip string) string {
	if after, err := k.Landing.RefHead(ctx, c.rigDir, c.branch); tip != "" && (err != nil || after != tip) {
		return ""
	}
	return tip
}

// keepFailedRun keeps a failed run of the part in the next file free of
// CheckPartFailedFileName, as its record would say it: the commit, the failure, the
// failing tests of the whole output, the tail, and then the whole output, capped as
// a gate log is. A write that fails is not the part's failure: the run is still
// told to the call, and the note says it was not kept. It is kept at once, before
// anything more is run; reword words the failing tests of the same file again by
// what a run alone then showed (mw-gq6.2364), the whole output as it was.
func (k Check) keepFailedRun(ctx context.Context, c *closeOut, attempt int, tip string, checked Checked) (reword func(redShown)) {
	head := c.recordHead(k.tipAfterRun(ctx, c, tip))
	name := k.keepRun(ctx, c, attempt, partRecordOf(head, partFailed, checked, redShown{}), checked.Output)
	return func(shown redShown) {
		if name != "" && len(shown.leftOut()) > 0 {
			k.putRun(ctx, c, name, partRecordOf(head, partFailed, checked, shown), checked.Output)
		}
	}
}

// keepRun writes record, and the whole output when it is not empty, to the next
// free failed-run file of the part, and returns its name, empty when it could not
// be kept.
func (k Check) keepRun(ctx context.Context, c *closeOut, attempt int, record, output string) string {
	if k.Records == nil {
		return ""
	}
	ctx = context.WithoutCancel(ctx)
	which := 1
	for which < partFailuresKept {
		if _, err := k.Records.ReadRunFile(ctx, c.id, CheckPartFailedFileName(attempt, k.Part, which)); err != nil {
			break
		}
		which++
	}
	name := CheckPartFailedFileName(attempt, k.Part, which)
	if !k.putRun(ctx, c, name, record, output) {
		return ""
	}
	return name
}

// putRun writes record and output (keepRun) to the failed-run file name, and says
// whether it could.
func (k Check) putRun(ctx context.Context, c *closeOut, name, record, output string) bool {
	ctx = context.WithoutCancel(ctx)
	text := record
	if strings.TrimSpace(output) != "" {
		text += "\nthe whole output of the run (capped as a gate log is):\n" + capRunLog(name, output)
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
	}
	if _, err := k.Records.PutRunFile(ctx, c.id, name, text); err != nil {
		if k.Out != nil {
			fmt.Fprintf(k.Out, "  note    a failed run of part %d could not be kept in the run: %v\n", k.Part, err)
		}
		return false
	}
	return true
}

// keptFailuresSaid is the line a call that ran the part ends its report with when
// runs of the part failed before in this attempt: that they did, and where each is
// kept. A part that passed says it failed before; one that failed says which runs
// of it are kept. Empty when none is.
func (k Check) keptFailuresSaid(ctx context.Context, c *closeOut, attempt int, passed bool) string {
	if k.Records == nil {
		return ""
	}
	var names []string
	for which := 1; which <= partFailuresKept; which++ {
		name := CheckPartFailedFileName(attempt, k.Part, which)
		if _, err := k.Records.ReadRunFile(ctx, c.id, name); err != nil {
			break
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ""
	}
	where := "the run of " + c.id
	if k.Logs != nil {
		where = filepath.Dir(k.Logs.RunFile(c.id, names[0]))
	}
	if passed {
		return fmt.Sprintf("part %d failed before in this attempt and passed on this run: the failed run is kept in %s as %s", k.Part, where, strings.Join(names, ", "))
	}
	return fmt.Sprintf("part %d has failed runs in this attempt, kept in %s as %s", k.Part, where, strings.Join(names, ", "))
}
