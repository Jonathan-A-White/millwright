package application

import (
	"context"
	"fmt"
	"strings"
)

// warnUnfinishedMarks is what a part of mw check --part N says before it starts
// when the whole check would refuse the branch for lines that say the work is
// unfinished (mw-gq6.2110): one WARN line naming each file:line, and that taking
// them out later makes a new commit, so every part has to run again. A part run
// at one commit counts at that commit alone, and mw-qtu3zvz.317 ran its 11 parts
// before it was told. It refuses nothing and changes no exit code: a Builder may
// be waiting on the Mayor's 'Accepted gap:' line, which silences it. A branch it
// cannot read, or a rig with no AddedLines, is not warned.
func (k Check) warnUnfinishedMarks(ctx context.Context, c *closeOut) {
	if k.Out == nil || k.AddedLines == nil {
		return
	}
	n := Next{Tracker: k.Tracker, Landing: k.Landing, AddedLines: k.AddedLines, Remote: k.Remote, Now: k.CallNow}
	marked, err := n.unacceptedMarks(ctx, c, &NextReport{}, StartPoint(n.remote(), c.target))
	if err != nil || len(marked) == 0 {
		return
	}
	var named []string
	for _, line := range marked {
		named = append(named, fmt.Sprintf("%s:%d", line.Path, line.Number))
	}
	fmt.Fprintf(k.Out, "  WARN    %s adds %d line(s) that say the work is unfinished: %s; mw check without --part will refuse them unless the closing comment has an %q line, and taking them out later makes a new commit, so every part has to run again\n",
		c.branch, len(marked), strings.Join(named, ", "), AcceptedGapMark)
}

// warnRefusalsOfTheCommits is what a part of mw check --part N says before it
// starts when the whole check would refuse the branch for what its commits add
// or say (mw-gq6.2112): build output or a very large file, a git+ssh:// line in a
// lockfile, a stale table of contents, a commit signed as a machine's. One WARN
// line each, with the refusal's own words, and that mending any of them makes a
// new commit, so every part has to run again. It refuses nothing and changes no
// exit code, and it writes nothing: the table of contents is read as a check
// reads it, not mended. A branch it cannot read, or a rig with no Changes, is not
// warned.
func (k Check) warnRefusalsOfTheCommits(ctx context.Context, c *closeOut) {
	if k.Out == nil {
		return
	}
	n := Next{Tracker: k.Tracker, Landing: k.Landing, Changes: k.Changes, Remote: k.Remote, Now: k.CallNow}
	report := &NextReport{}
	var refusals []Refusal
	if k.Changes != nil {
		if r, refused := n.trackedBinaryRefusal(ctx, c, report); refused {
			refusals = append(refusals, r)
		}
		if r, refused := n.lockfileSSHRefusal(ctx, c, report); refused {
			refusals = append(refusals, r)
		}
		if r, refused := n.tocRefusal(ctx, c, report, true); refused {
			refusals = append(refusals, r)
		}
	}
	if k.Landing != nil {
		if stopped, reason, why, _ := n.signedByAMachine(ctx, c); stopped && reason == ReasonSignedCommit {
			refusals = append(refusals, Refusal{Reason: reason, Why: why})
		}
	}
	for _, r := range refusals {
		fmt.Fprintf(k.Out, "  WARN    %s; mw check without --part will refuse it, and mending it makes a new commit, so every part has to run again\n", r.Why)
	}
}
