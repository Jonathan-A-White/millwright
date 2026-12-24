package application

import (
	"context"
	"fmt"
	"strings"
)

// A Builder's own check of a rig whose whole suite takes hours runs, when the host
// says `[builder_gate] <rig> = "related"`, only the tests the story's change can
// reach: the rig's [related_tests] line, given the files the branch changed, as the
// one part of the story's gate, named "reached" (mw-svhwiaj.3). It is a gate of one
// part as a data scope's is (datascope.go), which goes first where both would
// apply. mw check <story> --whole runs every part of the rig's gate all the same.
// A branch that leaves no file for the line is gated whole.

// ReachedLine is a rig's related-tests line for one branch: Line as the config file
// has it, with {files} in it, Command with the branch's files put there, and Files
// how many files the branch changed that it was given. Command is empty when there is
// nothing to run it on, or the rig names no line.
type ReachedLine struct {
	Line    string
	Command string
	Files   int
}

// ReachedGates is the optional part of a GateParts that says which rigs gate a
// Builder's own check by the tests its change reaches: BuilderGateReached is the
// rig's `[builder_gate]` key, and ReachedLine its related-tests line on the files
// HEAD of dir changed since its merge-base with base.
type ReachedGates interface {
	BuilderGateReached(rig string) bool
	ReachedLine(ctx context.Context, rig, dir, base string) (ReachedLine, error)
}

// ReachedName is the name of the one part of a story gated by the tests its change
// reaches, in what a check prints and in the ledger line. A part's record names it
// after its commit, so that it is never read as the rig's own part 1.
const ReachedName = "reached"

// reachedGateOf is the gate of a story by the tests its change reaches: nil when the
// rig is not gated so on this host, when it names no line in force, when the branch
// leaves no file for the line, or when its files cannot be read; the story is then
// gated whole, and, of a rig that is gated so, c.reachedNot says why. It is the one
// place that decides whether a story is gated so.
func reachedGateOf(ctx context.Context, parts GateParts, base string, c *closeOut) *dataGate {
	gates, ok := parts.(ReachedGates)
	if !ok || !gates.BuilderGateReached(c.path.Rig) {
		return nil
	}
	line, err := gates.ReachedLine(ctx, c.path.Rig, c.worktree, base)
	switch {
	case err != nil:
		c.reachedNot = fmt.Sprintf("the files the branch changed could not be read for the rig's [related_tests] line, so the rig's whole gate runs: %v", err)
	case line.Line == "":
		c.reachedNot = fmt.Sprintf("[builder_gate] says %s is checked by the tests a change reaches, but no [related_tests] line of it is in force on this host, so the rig's whole gate runs", c.path.Rig)
	case line.Command == "":
		c.reachedNot = "the branch leaves no file for the rig's [related_tests] line, so the rig's whole gate runs"
	default:
		return &dataGate{rig: c.path.Rig, files: line.Files, reached: &line}
	}
	return nil
}

// reachedPart is the one part of such a gate. Whether it takes the merge slot is
// judged by the line, not by the names of the files put in it.
func reachedPart(line *ReachedLine) GatePart {
	return GatePart{Name: ReachedName, Command: line.Command, SlotLine: strings.NewReplacer("{files}", "files").Replace(line.Line)}
}

// reachedWords are what a check says of such a story, after its name.
func (d *dataGate) reachedWords() string {
	return fmt.Sprintf("%d changed file(s), so the rig's [related_tests] line runs on them in place of the rig's parts ([builder_gate] %s; --whole runs every part): `%s`",
		d.files, d.rig, d.reached.Line)
}

// reachedLineStart begins the line of a check's output that says the story was gated
// by the tests its change reaches (CheckedReached).
const reachedLineStart = "  " + ReachedName + "  "

// CheckedReached is CheckedDataScope for a check of the tests the change reaches.
func CheckedReached(log string) (files int, ok bool) {
	return checkedOnePart(log, reachedLineStart)
}

// The words a part's record may have after its commit, for a gate other than the one
// a part of that number is read as when it says nothing: the tests the change reaches,
// and a part of the rig's gate run by mw check --whole of a story that has a gate of
// one part. A pass of one is not a pass of the other, though both are part 1.
const (
	recordReached = ReachedName
	recordWhole   = "whole"
)

// recordWord is the word the records of the parts this check runs have after their
// commit, empty for a gate that is told by none.
func (d dataState) recordWord() string {
	switch {
	case d.data != nil && d.data.reached != nil:
		return recordReached
	case d.data == nil && d.aside != nil:
		return recordWhole
	}
	return ""
}

// readsRecord says whether a part's record with that word is one of the gate the story
// is read by. The rig's own parts are told by no word or by recordWhole; when the
// story's data scope was put aside for them, by recordWhole alone, since the data
// part's records have no word either.
func (d dataState) readsRecord(word string) bool {
	switch {
	case d.data != nil:
		return word == d.recordWord()
	case d.aside != nil && d.aside.reached == nil:
		return word == recordWhole
	}
	return word == "" || word == recordWhole
}

// ofTheRigsParts is d for a story whose gate of one part is put aside for the rig's
// own parts, as --whole does.
func (d dataState) ofTheRigsParts() dataState {
	if d.data != nil {
		d.aside, d.data = d.data, nil
	}
	return d
}

// recordHead is the first line of the record of a part this check runs: the commit,
// partNoTip when tip is empty, and the word its gate is told by.
func (d dataState) recordHead(tip string) string {
	if tip == "" {
		tip = partNoTip
	}
	return strings.TrimSpace(partTipWord + " " + tip + " " + d.recordWord())
}

// partHead reads the first line of a part's record: the commit and the word of its
// gate, ok false when it is no such line.
func partHead(line string) (tip, word string, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 || len(fields) > 3 || fields[0] != partTipWord {
		return "", "", false
	}
	if len(fields) == 3 {
		word = fields[2]
	}
	return fields[1], word, true
}

// wholeFlag is what the command that runs this check again ends with.
func (d dataState) wholeFlag() string {
	if d.whole {
		return " --whole"
	}
	return ""
}
