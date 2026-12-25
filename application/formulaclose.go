package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// A story's formula is closed when what became of the story is settled: mw
// next closes it once the story lands or is refused, mw retry once the story is
// given back for a fresh attempt, and mw tidy closes what is left open of the
// formula of any story already closed (mw-gq6.438). Every next attempt starts
// on a fresh branch, and dispatch pours it a fresh formula, so nothing an ended
// session left open is worked again.

// FormulaClosed is what closing a story's formula closed: the steps its
// session left open, and whether the root was closed after them.
type FormulaClosed struct {
	Root  string
	Steps []string
	// RootClosed says the root was open and was closed; a root closed already
	// had only its steps closed.
	RootClosed bool
}

// Any says something was closed.
func (f FormulaClosed) Any() bool { return f.RootClosed || len(f.Steps) > 0 }

// String is what a report prints of it.
func (f FormulaClosed) String() string {
	steps := counted(len(f.Steps), "step", "steps") + " left open"
	switch {
	case !f.RootClosed:
		return steps + " of " + f.Root
	case len(f.Steps) == 0:
		return f.Root
	}
	return f.Root + " and " + steps
}

// closeFormulaWith closes what is still open of the formula poured as root:
// each step left open, in the order they are worked, and then the root itself,
// each by closeOne, which carries the reason. An empty root, a story no formula
// was recorded for, has nothing to close; a root closed already has only its
// steps closed. It stops at the first close that fails, so that a root is never
// closed over a step still open, and says what it closed before it. mw next and
// mw retry close each bead through their own retry of a write (mw-gq6.990,
// mw-gq6.1120).
func closeFormulaWith(ctx context.Context, beads WorkTracker, root, reason string, closeOne func(id string) error) (FormulaClosed, error) {
	closed := FormulaClosed{Root: root}
	if strings.TrimSpace(root) == "" {
		return closed, nil
	}
	molecule, err := beads.OpenMolecule(ctx, root)
	if err != nil {
		return closed, err
	}
	steps, rootOpen := molecule.Steps, molecule.RootID != ""
	if !rootOpen {
		if steps, err = beads.OpenSteps(ctx, root); err != nil {
			return closed, fmt.Errorf("reading the steps of %s: %w", root, err)
		}
	}
	for _, step := range steps {
		if err := closeOne(step.ID); err != nil {
			return closed, fmt.Errorf("closing the step %s: %w", step.ID, err)
		}
		closed.Steps = append(closed.Steps, step.ID)
	}
	if rootOpen {
		if err := closeOne(root); err != nil {
			return closed, fmt.Errorf("closing the root %s: %w", root, err)
		}
		closed.RootClosed = true
	}
	return closed, nil
}

// FormulaClosedWhy is the reason a close-out or a retry closes a story's
// formula with: who closed it, on which host, and why.
func FormulaClosedWhy(command, host, storyID, what string) string {
	return fmt.Sprintf("Closed by %s on %s: %s %s", command, host, storyID, what)
}

// formulaStory reads the story a step's title names: every formula's first
// step is titled "<Verb> <story>: <title>" ("Understand {{story}}: {{title}}",
// "Do {{story}}: {{title}}").
var formulaStory = regexp.MustCompile(`^[A-Z][a-z]+ ([a-z0-9]+-[A-Za-z0-9.-]+): `)

// FormulaStoryOf is the story a formula step's title names, or "" when it
// names none.
func FormulaStoryOf(title string) string {
	if m := formulaStory.FindStringSubmatch(title); m != nil && !IsPouredID(m[1]) {
		return m[1]
	}
	return ""
}

// IsPouredID says whether id is that of a bead bd made by pouring a formula: a
// molecule's root or one of its steps, which bd names <prefix>-mol-<id>. A step
// is typed task, with no label and no metadata, so its id is what tells it from a
// story.
func IsPouredID(id string) bool {
	return strings.Contains(id, "-mol-")
}
