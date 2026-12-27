package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A rig whose stories sometimes change nothing but data files (a book's mapping
// file, a voice's JSON) need not run its whole gate on them. A host can name, in
// the `[data_parts.<rig>]` table of its config file, the paths of the rig's data
// files and the command that checks them (the data's own tests, a typecheck). A
// story whose branch changes only files inside those paths has, in place of the
// rig's gate and its parts, one part of its own, named "data scope": mw check runs
// the command as that part, and mw next trusts a pass of it at the tip as it trusts
// the parts of a split gate (nextparts.go). One file outside the paths and the story
// is gated whole, as for a rig with no key. The batch gate (mw land) and the
// nightly suite never read the key: they run everything on the merged result.

// DataScope is the `[data_parts.<rig>]` key of a rig: Paths are globs of its data
// files, a file, a directory or a glob as domain.Covers reads them, and Command is
// the line that checks the data.
type DataScope struct {
	Paths   []string
	Command string
}

// DataScopes is the optional part of a GateParts that says a rig's data scope:
// nothing, for a rig with no `[data_parts.<rig>]` key.
type DataScopes interface {
	DataScope(rig string) (DataScope, bool)
}

// DataScopeName is the name of the one part of a story gated in its data scope, in
// what a check prints and in the ledger line.
const DataScopeName = "data scope"

// dataGate is the gate of one story that is one part in place of the rig's gate: of
// one whose every changed file is inside its rig's data paths, the command that checks
// the data, or (reached) of any other on a host that says so, the tests its change
// reaches; and how many files it changed.
type dataGate struct {
	scope DataScope
	rig   string
	files int
	// reached is set when the one part is not the data's check but the tests the
	// story's change reaches (reachedgate.go); step is then the epic branch the story
	// is a step of, when that and not the rig's key is why.
	reached *ReachedLine
	step    string
}

// part is the one part of the story's gate.
func (d *dataGate) part() GatePart {
	if d.reached != nil {
		return reachedPart(d.reached)
	}
	return GatePart{Name: DataScopeName, Command: d.scope.Command}
}

// parts is the story's gate as a split gate of one part.
func (d *dataGate) parts() []GatePart { return []GatePart{d.part()} }

// name is the name of the one part, as a ledger line says it.
func (d *dataGate) name() string { return d.part().Name }

// line is the line a check says of such a story, and its log keeps.
func (d *dataGate) line() string {
	if d.reached != nil {
		return reachedLineStart + d.words()
	}
	return dataScopeLineStart + d.words()
}

// passedSaid is what a last call that passed says the gate was.
func (d *dataGate) passedSaid() string {
	if d.reached != nil {
		return fmt.Sprintf("the gate ran as the tests the change reaches (%d changed file(s)), not as the rig's parts, and it passed at the tip", d.files)
	}
	return fmt.Sprintf("the gate ran in its data scope (%d changed file(s)), not as the rig's parts, and it passed at the tip", d.files)
}

// words are what a check says of such a story, after its name.
func (d *dataGate) words() string {
	if d.reached != nil {
		return d.reachedWords()
	}
	return fmt.Sprintf("%d changed file(s), every one inside the [data_parts.%s] paths, so the rig's data check runs in place of the rig's parts: `%s`",
		d.files, d.rig, d.scope.Command)
}

// dataScopeLineStart begins the line of a check's output that says the story was
// gated in its data scope (CheckedDataScope).
const dataScopeLineStart = "  " + DataScopeName + "  "

// CheckedDataScope says the log a check kept is of a check in the data scope, and
// of how many files: the line words writes, which a check of the whole gate never
// prints. It is how mw next tells a pass of the data's own checks from a pass of
// the whole gate.
func CheckedDataScope(log string) (files int, ok bool) {
	return checkedOnePart(log, dataScopeLineStart)
}

// checkedOnePart reads the line that begins with start in the log of a check.
func checkedOnePart(log, start string) (files int, ok bool) {
	for _, line := range strings.Split(log, "\n") {
		if rest, found := strings.CutPrefix(line, start); found {
			if _, err := fmt.Sscanf(rest, "%d changed file(s)", &files); err == nil {
				return files, true
			}
		}
	}
	return 0, false
}

// dataGateOf reads, once for a close-out or check, whether the story is gated by one
// part in place of the rig's gate: its data scope, which goes first, or the tests its
// change reaches (reachedGateOf). Nil is neither: the story is gated whole. base is
// the commit the branch's files are counted from. An epic's landing story
// (epiclanding.go) is always gated whole: what it would have had is put aside, so
// that a pass of that one part is not read as a part of the rig's.
func dataGateOf(ctx context.Context, parts GateParts, changes BranchChanges, base string, c *closeOut) *dataGate {
	if c.dataRead {
		return c.data
	}
	c.dataRead = true
	if c.data = dataScopeOf(ctx, parts, changes, base, c); c.data == nil {
		c.data = reachedGateOf(ctx, parts, base, c)
	}
	if epicLanding(c) {
		c.dataState = c.ofTheRigsParts()
	}
	return c.data
}

// dataScopeOf reads whether the story's whole change is inside its rig's data
// paths: nil when the host names none for the rig, when the branch changes no file
// or one file outside them, or when its files cannot be read; the story is then
// not in its data scope.
func dataScopeOf(ctx context.Context, parts GateParts, changes BranchChanges, base string, c *closeOut) *dataGate {
	scopes, ok := parts.(DataScopes)
	if !ok || changes == nil {
		return nil
	}
	scope, ok := scopes.DataScope(c.path.Rig)
	if !ok || scope.Command == "" || len(scope.Paths) == 0 {
		return nil
	}
	files, err := changes.ChangedFiles(ctx, c.rigDir, base, c.branch)
	if err != nil || len(files) == 0 {
		return nil
	}
	for _, file := range files {
		if !insideDataPaths(scope.Paths, file) {
			return nil
		}
	}
	return &dataGate{scope: scope, rig: c.path.Rig, files: len(files)}
}

func insideDataPaths(paths []string, file string) bool {
	for _, written := range paths {
		for _, glob := range domain.FileList(written) {
			if domain.Covers(glob, file) {
				return true
			}
		}
	}
	return false
}

// dataState is what a close-out knows of the story's gate of one part, its data scope
// or the tests its change reaches: the gate it read (nil is an answer once read says
// so), and whether the check mw next trusts is of that part, not of the rig's whole
// gate.
type dataState struct {
	data        *dataGate
	dataRead    bool
	trustedData bool
	// whole is mw check --whole, and aside the gate of one part it put aside for the
	// rig's own parts, nil when the story has none.
	whole bool
	aside *dataGate
	// reachedNot says why a story of a rig gated by the tests its change reaches is
	// gated whole all the same; empty for any other.
	reachedNot string
}

// landedOutcome is the outcome of a story that landed by itself: that mw next
// re-ran the rig's tests, or, when a check that passed at the tip was trusted in
// place of the rig's gate in the worktree (the data's own, any on an epic branch,
// or a whole one where the target had moved), that. A merge that was no
// fast-forward was tested whole all the same, and the line says so.
func (c *closeOut) landedOutcome(landed Landed, report *NextReport) string {
	outcome := fmt.Sprintf("%s, %d commits, mw next re-ran the rig's tests: pass", landed.LandedAs(c.target), report.Commits)
	said := c.trustedSaid()
	if said == "" {
		said = c.parts.tested()
	}
	if said == "" {
		return outcome
	}
	if !landed.FastForward {
		said += "; the merged result was tested by mw next"
	}
	report.TestedParts = said
	return fmt.Sprintf("%s, %d commits, %s", landed.LandedAs(c.target), report.Commits, said)
}
