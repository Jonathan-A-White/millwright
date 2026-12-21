package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Plan is the Mayor's plan for one epic, as it is written down before it is
// filed: the epic with the default Path its stories inherit, and the stories,
// in the order the Mayor wrote them. It is a document, not a tracker: the
// stories name each other by the keys the plan itself gives them, because
// nothing in it has a bead id until it is filed.
type Plan struct {
	Epic    PlanEpic    `json:"epic"`
	Stories []PlanStory `json:"stories"`
}

// PlanEpic is the epic a plan delivers. Defaults is the Path its stories are
// worked by except where a story overrides it. A Priority that is absent means
// the plan does not say, and the tracker's own default stands; a Priority of 0
// is P0, the most urgent, and is filed as that (mw-gq6.1321).
type PlanEpic struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Priority    *int   `json:"priority"`
	Description string `json:"description"`
	Success     string `json:"success_criteria"`
	Defaults    Path   `json:"defaults"`
	// HostWhy is why the epic's host default must stay as it is (mw-gq6.1981):
	// written as the epic's own key because a Path's host_why is no key of its
	// path. ParsePlan folds it into Defaults.HostWhy, where every reader of the
	// epic's defaults finds it. Empty says none.
	HostWhy string `json:"host_why,omitempty"`
}

// PlanStory is one story of a plan. Overrides are the fields of the epic's
// default Path this story departs from; Needs are the keys of the stories that
// must be finished before this one can be worked. A Priority that is absent
// means the plan does not say and the tracker's default stands; 0 is P0, the
// most urgent. An Estimate of zero means the plan does not say: a story of no
// minutes is not one anybody means, so zero cannot be meant there.
type PlanStory struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Priority    *int     `json:"priority"`
	Estimate    int      `json:"estimate"`
	Description string   `json:"description"`
	Acceptance  string   `json:"acceptance"`
	Overrides   Path     `json:"path"`
	Needs       []string `json:"needs"`
	// Files are the repo paths or globs the story expects to change, comma
	// separated, as the story's files key has them. It is the same as writing
	// them as "files" in the story's path, and wins over that if both are written.
	Files string `json:"files,omitempty"`
	// Labels are the tags the story is filed with, as the tracker spells them.
	Labels []string `json:"labels"`
	// CallersOK is why the story may name files that more test files call than
	// its size allows (mw-gq6.661): the Mayor's reason, which waives mw file
	// --check's failure for it and is written to the filed story's metadata
	// (mw-gq6.672). Empty waives nothing.
	CallersOK string `json:"callers_ok,omitempty"`
	// FilesOK is why the story may name more files than its size allows
	// (mw-gq6.2100): the Mayor's reason, which mw path set's release on a
	// release_on_path rig takes in place of a size-up. It is written to the filed
	// story's metadata as callers_ok is. Empty waives nothing.
	FilesOK string `json:"files_ok,omitempty"`
	// HostWhy is why the story's host key must stay as it is (mw-gq6.1165): the
	// Mayor's reason, which a plan writes as the story's own key because a Path's
	// host_why is no key of its path. Empty says none.
	HostWhy string `json:"host_why,omitempty"`
	// FoldedBugs are the member bugs of a fold story (mw-gq6.1973): each id with
	// its text. They are filed into the description as a 'Folded bugs' line and
	// one '• <id>: <text>' bullet per bug, the list mw fold supersede reads.
	// Empty files the description as written.
	FoldedBugs []PlanFoldedBug `json:"folded_bugs,omitempty"`
}

// PlanFoldedBug is one member bug of a fold story: its id and its text.
type PlanFoldedBug struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// FoldedBugsHeading is the line that opens the list of a fold's member bugs in
// its description, as mw fold supersede finds it.
const FoldedBugsHeading = "Folded bugs:"

// FiledDescription is the story's description as it is filed: the plan's own,
// then, when the story lists member bugs, a blank line, the 'Folded bugs' line
// and one '• <id>: <text>' bullet per bug.
func (s PlanStory) FiledDescription() string {
	if len(s.FoldedBugs) == 0 {
		return s.Description
	}
	var b strings.Builder
	if strings.TrimSpace(s.Description) != "" {
		b.WriteString(strings.TrimRight(s.Description, "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString(FoldedBugsHeading)
	for _, bug := range s.FoldedBugs {
		b.WriteString("\n• " + strings.TrimSpace(bug.ID) + ": " + strings.Join(strings.Fields(bug.Text), " "))
	}
	return b.String()
}

// The priorities a plan may give, as the tracker holds them: 0 is the most
// urgent (P0), 4 the least (P4).
const (
	planMostUrgent  = 0
	planLeastUrgent = 4
)

// PriorityLabel is a priority as a person reads it: P0 to P4.
func PriorityLabel(priority int) string {
	return fmt.Sprintf("P%d", priority)
}

// priorityRefusal is why a plan's priority is not one the tracker holds, or
// empty when it is absent or in range. who names the epic or story it is of.
func priorityRefusal(who string, priority *int) string {
	if priority == nil || (*priority >= planMostUrgent && *priority <= planLeastUrgent) {
		return ""
	}
	return fmt.Sprintf("%s has the priority %d, and priorities run %d (P0, most urgent) to %d (P%d)",
		who, *priority, planMostUrgent, planLeastUrgent, planLeastUrgent)
}

// PathOverrides are the fields of the epic's default Path this story departs
// from, as it is filed: its path, with its files written as the files key.
func (s PlanStory) PathOverrides() Path {
	overrides := s.Overrides
	if strings.TrimSpace(s.Files) != "" {
		overrides.Files = strings.TrimSpace(s.Files)
	}
	// The plan's callers_ok is stored on the filed story as its metadata, so a
	// later mw path set on it stays quiet too (mw-gq6.672).
	if why := strings.TrimSpace(s.CallersOK); why != "" {
		overrides.CallersOK = why
	}
	// And the plan's files_ok (mw-gq6.2100).
	if why := strings.TrimSpace(s.FilesOK); why != "" {
		overrides.FilesOK = why
	}
	// Likewise the plan's host_why, which wins over the path's own, as files does
	// (mw-ziz1ngu).
	if why := strings.TrimSpace(s.HostWhy); why != "" {
		overrides.HostWhy = why
	}
	return overrides
}

// rig is the rig this planned story would be worked in: its own, else the
// epic's default, whether or not the rest of its Path is whole.
func (s PlanStory) rig(defaults Path) string {
	if rig := strings.TrimSpace(s.Overrides.Rig); rig != "" {
		return rig
	}
	return strings.TrimSpace(defaults.Rig)
}

// PathFrom is the Path this planned story would be worked by: the epic's
// defaults with the story's own overrides on top, or the reason it is no Path.
func (s PlanStory) PathFrom(defaults Path) (Path, error) {
	return Story{ID: s.Key, Title: s.Title, Overrides: s.PathOverrides()}.PathFrom(defaults)
}

// PlanRefused is a plan that cannot be filed, carrying every reason it cannot
// rather than only the first: a plan is read and rewritten by a person, and one
// reason at a time is one round trip at a time.
type PlanRefused struct {
	Reasons []string
}

// Error is the whole refusal, one reason to a line.
func (r *PlanRefused) Error() string {
	return "this plan cannot be filed:\n  - " + strings.Join(r.Reasons, "\n  - ")
}

// ParsePlan reads a plan from the JSON the Mayor wrote. A key the format does
// not know is a refusal rather than a silence: a misspelt "brnach" would
// otherwise be dropped without a word and become a story with no path.
func ParsePlan(written []byte) (Plan, error) {
	decoder := json.NewDecoder(bytes.NewReader(written))
	decoder.DisallowUnknownFields()

	var plan Plan
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("this is not a plan: %w", err)
	}
	if why := strings.TrimSpace(plan.Epic.HostWhy); why != "" {
		plan.Epic.Defaults.HostWhy = why
	}
	return plan, nil
}

// MaxTitleLength is the longest title bd will take for an epic or a story, as
// bd counts it: bytes. A longer one is refused by bd at the create, after the
// epic may already be filed, so a plan is refused for it before anything is
// written.
const MaxTitleLength = 500

// StoryIDReserve is how many bytes a story's id is reckoned to take where a
// formula's step title names it as {{story}}. The id is not known until the
// story is filed, and the ids this tracker gives are well under it.
const StoryIDReserve = 16

// StepTitleOverhead is how many bytes a formula's step titles add to a story's
// title when the formula is poured: for the longest step title that carries
// {{title}}, what it says besides the title, with {{story}} reckoned at
// StoryIDReserve. A step title without {{title}} does not grow with the
// story's, so adds nothing here. bd counts the step's whole title against
// MaxTitleLength, so a story's title is filable only up to MaxTitleLength less
// this (mw-gq6.244).
func StepTitleOverhead(stepTitles []string) int {
	var longest int
	for _, title := range stepTitles {
		if !strings.Contains(title, "{{title}}") {
			continue
		}
		bare := strings.ReplaceAll(title, "{{title}}", "")
		bare = strings.ReplaceAll(bare, "{{story}}", strings.Repeat("x", StoryIDReserve))
		if len(bare) > longest {
			longest = len(bare)
		}
	}
	return longest
}

// Ellipsis is what ends a title that was shortened to fit.
const Ellipsis = "\u2026"

// FitTitleToSteps is the story's title as it can go into a formula's step
// titles whatever its length: unchanged if the longest step title that carries
// {{title}} still fits MaxTitleLength with it, and otherwise cut short, at a
// character, with an Ellipsis at the end, so that it does. {{story}} is the
// story's own id here, not StoryIDReserve, because the story is already filed.
// A pour never fails for the length of a title (mw-gq6.295).
func FitTitleToSteps(title, storyID string, stepTitles []string) string {
	var overhead int
	for _, step := range stepTitles {
		if !strings.Contains(step, "{{title}}") {
			continue
		}
		bare := strings.ReplaceAll(step, "{{story}}", storyID)
		bare = strings.ReplaceAll(bare, "{{title}}", "")
		if len(bare) > overhead {
			overhead = len(bare)
		}
	}
	room := MaxTitleLength - overhead
	if len(title) <= room {
		return title
	}
	room -= len(Ellipsis)
	if room < 0 {
		room = 0
	}
	cut := room
	for cut > 0 && !utf8.RuneStart(title[cut]) {
		cut--
	}
	return title[:cut] + Ellipsis
}

// FitTitle is title as bd will take it: unchanged within MaxTitleLength, and
// otherwise cut short, at a character, with an Ellipsis at the end
// (mw-gq6.1521).
func FitTitle(title string) string { return FitTitleToSteps(title, "", nil) }

// Validate reports every reason this plan cannot be filed: an epic with no
// title or a priority outside 0..4, a story with no key, no title, a priority outside 0..4, a title over MaxTitleLength, no acceptance criteria or no Path, a
// bug (a [bug] title or the bug label) whose acceptance has no Sweep line SweepOf passes, a
// story of the FactoryRig whose acceptance has no Expect line ParseExpect reads, a
// story waiting on a key no story in the plan has, and stories waiting on each
// other. It comes back as a *PlanRefused, or nil when the plan is filable.
func (p Plan) Validate() error { return p.validate(false) }

// ValidateUnderParent is Validate for a plan filed under an epic that exists
// already (mw file --parent): the plan's epic block gives only the default path,
// so its title and priority are not asked for (mw-gq6.1831).
func (p Plan) ValidateUnderParent() error { return p.validate(true) }

func (p Plan) validate(underParent bool) error {
	var reasons []string

	if !underParent {
		if strings.TrimSpace(p.Epic.Title) == "" {
			reasons = append(reasons, "the epic has no title")
		}
		if n := len(p.Epic.Title); n > MaxTitleLength {
			reasons = append(reasons, fmt.Sprintf("the epic has a title %d bytes long, and the tracker takes at most %d", n, MaxTitleLength))
		}
		if why := priorityRefusal("the epic", p.Epic.Priority); why != "" {
			reasons = append(reasons, why)
		}
	}
	if len(p.Stories) == 0 {
		reasons = append(reasons, "the plan has no stories")
	}

	seen := map[string]bool{}
	for i, story := range p.Stories {
		name := story.name(i)
		switch {
		case strings.TrimSpace(story.Key) == "":
			reasons = append(reasons, name+" has no key, so no other story can wait on it")
		case seen[story.Key]:
			reasons = append(reasons, fmt.Sprintf("two stories share the key %s", story.Key))
		}
		seen[story.Key] = true

		if strings.TrimSpace(story.Title) == "" {
			reasons = append(reasons, name+" has no title")
		}
		if n := len(story.Title); n > MaxTitleLength {
			reasons = append(reasons, fmt.Sprintf("%s has a title %d bytes long, and the tracker takes at most %d", story.nameByKey(i), n, MaxTitleLength))
		}
		if why := priorityRefusal(name, story.Priority); why != "" {
			reasons = append(reasons, why)
		}
		if strings.TrimSpace(story.Acceptance) == "" {
			reasons = append(reasons, name+" has no acceptance criteria, so nobody could say it was done")
		}
		for _, bug := range story.FoldedBugs {
			if strings.TrimSpace(bug.ID) == "" || strings.ContainsAny(bug.ID, " \t\n:") {
				reasons = append(reasons, fmt.Sprintf("%s lists a folded bug with the id %q, and an id is one word with no colon", name, bug.ID))
			}
		}
		if _, err := story.PathFrom(p.Epic.Defaults); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s has no path: %s", name, err))
		}
		// A plan is filed now, after SweepRuleFrom, so every bug in it owes a sweep.
		if verdict := SweepOfStory(story.Acceptance, story.Description); IsBug("", story.Title, story.Labels) && !verdict.Passes() {
			reasons = append(reasons, name+": "+verdict.FilingRefusal())
		}
		if OwesAnExpect(story.rig(p.Epic.Defaults)) {
			if _, err := ParseExpect(story.Acceptance); err != nil {
				reasons = append(reasons, name+": "+ExpectRefusalIn(err, story.Description))
			}
		}
	}

	for i, story := range p.Stories {
		name := story.name(i)
		for _, need := range story.Needs {
			switch {
			case need == story.Key:
				reasons = append(reasons, name+" waits on itself")
			case !seen[need]:
				reasons = append(reasons, fmt.Sprintf("%s waits on %s, which no story in this plan is", name, need))
			}
		}
	}

	if cycle := p.cycle(); len(cycle) > 0 {
		reasons = append(reasons, "these stories wait on each other: "+strings.Join(cycle, " needs "))
	}

	if len(reasons) == 0 {
		return nil
	}
	return &PlanRefused{Reasons: reasons}
}

// Order is the plan's stories in the order they can be filed: no story comes
// before a story it waits on, and stories that wait on nothing keep the order
// the Mayor wrote them in. Stories that wait on each other have no such order,
// and say so.
func (p Plan) Order() ([]PlanStory, error) {
	filed := make(map[string]bool, len(p.Stories))
	order := make([]PlanStory, 0, len(p.Stories))

	for len(order) < len(p.Stories) {
		placed := false
		for _, story := range p.Stories {
			if filed[story.Key] || !canBeFiled(story, filed) {
				continue
			}
			order = append(order, story)
			filed[story.Key] = true
			placed = true
		}
		if !placed {
			if loop := p.cycle(); len(loop) > 0 {
				return nil, &PlanRefused{Reasons: []string{
					"these stories wait on each other: " + strings.Join(loop, " needs "),
				}}
			}
			var stuck []string
			for i, story := range p.Stories {
				if !filed[story.Key] {
					stuck = append(stuck, story.name(i))
				}
			}
			return nil, &PlanRefused{Reasons: []string{
				"these stories wait on stories this plan does not have: " + strings.Join(stuck, ", "),
			}}
		}
	}
	return order, nil
}

// cycle is one loop of stories that wait on each other, written as the way
// round it goes and ending where it started, or nothing when there is no loop.
// A story waiting on a key no story has is not a loop: Validate says that.
func (p Plan) cycle() []string {
	needs := make(map[string][]string, len(p.Stories))
	for _, story := range p.Stories {
		needs[story.Key] = story.Needs
	}

	const (
		walking = 1
		done    = 2
	)
	state := map[string]int{}
	var path []string

	var walk func(key string) []string
	walk = func(key string) []string {
		if _, known := needs[key]; !known || state[key] == done {
			return nil
		}
		if state[key] == walking {
			// The loop is the tail of the path from where this key first
			// appeared, closed by the key itself.
			for i, seen := range path {
				if seen == key {
					return append(append([]string{}, path[i:]...), key)
				}
			}
			return []string{key, key}
		}

		state[key] = walking
		path = append(path, key)
		for _, need := range needs[key] {
			if loop := walk(need); len(loop) > 0 {
				return loop
			}
		}
		path = path[:len(path)-1]
		state[key] = done
		return nil
	}

	for _, story := range p.Stories {
		if loop := walk(story.Key); len(loop) > 0 {
			return loop
		}
	}
	return nil
}

// name is what a reason calls this story: its key, or its place in the plan
// when it has no key to be called by.
// nameByKey is name without the title: a refusal about an over-long title must
// not print the title.
func (s PlanStory) nameByKey(i int) string {
	if key := strings.TrimSpace(s.Key); key != "" {
		return "story " + key
	}
	return fmt.Sprintf("story %d", i+1)
}

func (s PlanStory) name(i int) string {
	if key := strings.TrimSpace(s.Key); key != "" {
		return "story " + key
	}
	if title := strings.TrimSpace(s.Title); title != "" {
		return fmt.Sprintf("story %d (%s)", i+1, title)
	}
	return fmt.Sprintf("story %d", i+1)
}

// canBeFiled reports whether every story this one waits on is filed already.
func canBeFiled(story PlanStory, filed map[string]bool) bool {
	for _, need := range story.Needs {
		if !filed[need] {
			return false
		}
	}
	return true
}

// Shape is the plan as an epic's requirements read it: the epic's description
// and the stories, which name each other by their plan keys.
func (p Plan) Shape() EpicShape {
	shape := EpicShape{Description: p.Epic.Description}
	for _, story := range p.Stories {
		shape.Stories = append(shape.Stories, StoryShape{Key: story.Key, Labels: story.Labels, Needs: story.Needs})
	}
	return shape
}
