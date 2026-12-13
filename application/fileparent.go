package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// parentRead is what File reads of the epic a plan is filed under (File.Parent)
// before it files: its title, the beads outside the plan that stories wait on,
// and why any of those cannot be used (mw-gq6.1831). The zero value is a plan
// that creates its own epic.
type parentRead struct {
	Title string
	// Outside are the ids each story, by plan key, waits on besides the stories of
	// the plan: beads that exist already. They are written as waits after the
	// story is filed, after the ones inside the plan.
	Outside map[string][]string
	Reasons []string
	// Err is a read of the tracker that failed, as refusals takes one.
	Err error
}

// readParent is the plan to be checked and what is read of its parent. With no
// Parent it is the plan unchanged. With one, a wait on a key the plan does not
// have is a wait on an existing bead: it is taken out of the plan returned, which
// is the plan as Validate and Order read it, and noted in Outside, and the bead
// must exist, or the plan is refused naming it. The plan given is not changed.
func (f File) readParent(ctx context.Context, plan domain.Plan) (domain.Plan, parentRead) {
	if f.Parent == "" {
		return plan, parentRead{}
	}
	read := parentRead{Outside: map[string][]string{}}
	keys := make(map[string]bool, len(plan.Stories))
	for _, story := range plan.Stories {
		keys[story.Key] = true
	}
	plan.Stories = slices.Clone(plan.Stories)
	ids := []string{f.Parent}
	for i, story := range plan.Stories {
		var inside []string
		for _, need := range story.Needs {
			if keys[need] {
				inside = append(inside, need)
				continue
			}
			read.Outside[story.Key] = append(read.Outside[story.Key], need)
			if !slices.Contains(ids, need) {
				ids = append(ids, need)
			}
		}
		plan.Stories[i].Needs = inside
	}

	beads, err := f.Tracker.ShowBeads(ctx, ids)
	if err != nil {
		read.Err = fmt.Errorf("reading the epic %s a plan is filed under: %w", f.Parent, err)
		return plan, read
	}
	found := make(map[string]StoryDetail, len(beads))
	for _, bead := range beads {
		found[bead.Story.ID] = bead
	}
	switch parent, ok := found[f.Parent]; {
	case !ok:
		read.Reasons = append(read.Reasons, fmt.Sprintf("--parent %s: there is no such bead to file the plan's stories under", f.Parent))
	case !parent.IsEpic:
		read.Reasons = append(read.Reasons, fmt.Sprintf("--parent %s is a %s, not an epic", f.Parent, strings.TrimSpace(parent.Type+" bead")))
	default:
		read.Title = parent.Story.Title
	}
	for _, story := range plan.Stories {
		for _, need := range read.Outside[story.Key] {
			if _, ok := found[need]; !ok {
				read.Reasons = append(read.Reasons, fmt.Sprintf("story %s waits on %s, which is neither a story of this plan nor a bead the tracker holds", story.Key, need))
			}
		}
	}
	return plan, read
}

// underParentRefusals is what a plan filed under an existing epic is refused for
// beyond the plan's own: the rig's requirements of an epic (its sections and its
// last story) are not applied, since the epic exists already, so a waiver has
// nothing to excuse.
func (f File) underParentRefusals() error {
	if f.Waive.None() {
		return nil
	}
	return &domain.PlanRefused{Reasons: []string{
		"--waive and --because excuse what the rig requires of an epic filed with the plan, and --parent files under an epic that exists: drop them",
	}}
}

// pathOverrides are the overrides a story is filed with. Under a parent the story
// carries its whole path on its own metadata, as a story filed by hand under an
// epic of mw file does, since the epic it is filed under does not hold the plan's
// defaults; otherwise it holds only what it departs from the epic's.
func (f File) pathOverrides(story domain.PlanStory, path domain.Path) domain.Path {
	if f.Parent == "" {
		return story.PathOverrides()
	}
	return path
}

// filedUnder is the epic a plan filed under File.Parent is filed under, and says
// so on Out. An open parent is the parent. A closed one drops its open children
// out of mw brief and the weighing by vision, so the plan goes where OpenParent
// sends any other story filed under it: where the epic's close reason says its
// open work moved, else the nearest open ancestor, else under none (standalone
// true, epicID empty). title is the epic's own title when it is not the parent
// the plan was read with (mw-gq6.1724). would says the plan is checked, not filed.
func (f File) filedUnder(ctx context.Context, parent parentRead, would bool) (epicID string, standalone bool, title string) {
	epicID, title = f.Parent, parent.Title
	if f.Parent == "" || f.Tracker == nil {
		return epicID, false, title
	}
	chosen, alone, why := OpenParent(ctx, f.Tracker, f.Parent)
	if why == "" {
		return epicID, false, title
	}
	verb := "is filed"
	if would {
		verb = "would be filed"
	}
	f.sayOut("the plan %s %s\n", verb, why)
	title = ""
	if beads, err := f.Tracker.ShowBeads(ctx, []string{chosen}); err == nil && len(beads) > 0 {
		title = beads[0].Story.Title
	}
	return chosen, alone, title
}
