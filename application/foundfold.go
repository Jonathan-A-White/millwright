package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The join of a finding to its fold (mw-gq6.2060): a finding of a closing
// comment's 'Found, not fixed:' section that matches an open fold by rig, folder
// and error class is added to the fold's acceptance list, one numbered line, and
// files no bug. See [findings] join_folds in the README.

const (
	// foldLineCap is how many lines a fold's acceptance holds; the next finding
	// opens a second fold, titled as the first with ' (part 2)'.
	foldLineCap = 8
	// foldOpenAt is how many open bugs of one class in one folder open a fold.
	foldOpenAt = 3
)

// foldKey is what a finding, a fold and a bug are matched by.
type foldKey struct {
	rig string
	// dir is the directory of the files; class is the error class as a slug.
	dir, class string
	// name is the class as the finding or the title spells it, for a fold's title.
	name string
}

func (k foldKey) valid() bool { return k.rig != "" && k.dir != "" && k.class != "" }

// foldSlug is a class or a screen as a slug: lower case, each run of other
// characters one '-'.
func foldSlug(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

var (
	// findingClassPattern is a class a finding names itself: 'class:<slug>'.
	findingClassPattern = regexp.MustCompile(`(?i)\bclass:([A-Za-z0-9][A-Za-z0-9_-]*)`)
	// findingScreenPattern is a plausible screen or class name at the head of a
	// finding: words, not a path or a sentence with a call in it.
	findingScreenPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 _-]{0,39}$`)
	foldPartPattern      = regexp.MustCompile(`\s*\(part \d+\)\s*$`)
)

// findingFoldKey is the key of a finding filed with overrides: its rig, the
// directory of the first file its own words name, and its class, the 'class:<slug>'
// it carries, else the screen its title would name ('[bug] Parser: drops a
// line' names Parser). A finding that names no file, or no class, has none.
func findingFoldKey(what string, overrides domain.Path) (foldKey, bool) {
	key := foldKey{rig: strings.TrimSpace(overrides.Rig)}
	if len(foundPaths(what)) > 0 {
		key.dir = filesDir(overrides.Files)
	}
	if m := findingClassPattern.FindStringSubmatch(what); m != nil {
		key.name = m[1]
	} else {
		key.name = titleClass(what, key.rig)
	}
	key.class = foldSlug(key.name)
	return key, key.valid()
}

// storyClass is the class of a story: its class:<slug> label, else the screen
// its title names.
func storyClass(d StoryDetail, rig string) (name string) {
	for _, label := range d.Labels {
		if strings.HasPrefix(label, ClassLabelPrefix) {
			if slug := strings.TrimSpace(strings.TrimPrefix(label, ClassLabelPrefix)); slug != "" {
				return slug
			}
		}
	}
	return titleClass(d.Story.Title, rig)
}

// titleClass is the words a title leads with, up to its first ':' (after a [bug]
// or [taste] tag, and after the rig's own name when it comes first): 'Parser' for
// '[bug] Parser: drops a line (application/parse.go:12)', which titleScreen,
// reading the ':' of a path:line as well, does not give. Empty when what leads is
// no short name.
func titleClass(title, rig string) string {
	title = strings.TrimSpace(title)
	for _, tag := range []string{"[" + TesterKindBug + "]", "[" + TesterKindTaste + "]"} {
		title = strings.TrimSpace(strings.TrimPrefix(title, tag))
	}
	head, rest, found := strings.Cut(title, ":")
	if found && strings.EqualFold(strings.TrimSpace(head), rig) {
		head, _, found = strings.Cut(rest, ":")
	}
	head = strings.TrimSpace(head)
	if !found || !findingScreenPattern.MatchString(head) {
		return ""
	}
	return head
}

// foldBook is the stories a close-out reads, kept as its writes change them, so
// the findings of one comment see each other's joins.
type foldBook struct {
	stories []StoryDetail
}

func (b *foldBook) at(id string) *StoryDetail {
	for i := range b.stories {
		if b.stories[i].Story.ID == id {
			return &b.stories[i]
		}
	}
	return nil
}

// openFolds are the folds of the key not closed and not being worked, by id.
func (b *foldBook) openFolds(key foldKey) []StoryDetail {
	var folds []StoryDetail
	for _, d := range b.stories {
		status := strings.ToLower(strings.TrimSpace(d.Status))
		if d.IsEpic || (status != StatusOpen && status != StatusHeld) || !isFoldTitle(d.Story.Title, key.rig) || d.Merged().Rig != key.rig {
			continue
		}
		class := strings.TrimSuffix(strings.TrimSpace(storyClass(d, key.rig)), " fold")
		if foldSlug(class) == key.class && filesDir(d.Merged().Files) == key.dir {
			folds = append(folds, d)
		}
	}
	sort.SliceStable(folds, func(i, j int) bool { return folds[i].Story.ID < folds[j].Story.ID })
	return folds
}

// openBugs are the open or held bugs of the key that wait on no fold.
func (b *foldBook) openBugs(key foldKey) []StoryDetail {
	openFolds := map[string]bool{}
	for _, d := range b.stories {
		if strings.ToLower(strings.TrimSpace(d.Status)) != StatusClosed && isFoldTitle(d.Story.Title, key.rig) {
			openFolds[d.Story.ID] = true
		}
	}
	var bugs []StoryDetail
	for _, d := range b.stories {
		status := strings.ToLower(strings.TrimSpace(d.Status))
		if d.IsEpic || IsTesterStory(d) || d.Iced() || d.Merged().Rig != key.rig || (status != StatusOpen && status != StatusHeld) {
			continue
		}
		if !hasLabel(d.Labels, LabelBug) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(d.Story.Title)), "[bug]") {
			continue
		}
		if isFoldTitle(d.Story.Title, key.rig) || waitsOnFold(d, openFolds) {
			continue
		}
		if foldSlug(storyClass(d, key.rig)) == key.class && filesDir(d.Merged().Files) == key.dir {
			bugs = append(bugs, d)
		}
	}
	sort.SliceStable(bugs, func(i, j int) bool { return bugs[i].Story.ID < bugs[j].Story.ID })
	return bugs
}

// foldFindingLine is a finding as a line of a fold's acceptance: its words, then
// its own check, as mw fold supersede copies a bug's.
func foldFindingLine(item FoundItem) string {
	if item.AC == "" {
		return fmt.Sprintf("%s (%s)", item.What, NoACReason)
	}
	line := fmt.Sprintf("%s: %s", item.What, foundNumberedPattern.ReplaceAllString(item.AC, ""))
	if item.Sweep != "" {
		line += " Sweep: " + item.Sweep
	}
	return line
}

// foldBugLine is an open bug as a line of a fold's acceptance: its id, then its
// acceptance on one line.
func foldBugLine(d StoryDetail) string {
	var checks []string
	for _, criterion := range domain.AcceptanceCriteria(d.Acceptance) {
		checks = append(checks, strings.Join(strings.Fields(criterion.Text), " "))
	}
	if len(checks) == 0 {
		return fmt.Sprintf("%s: %s (no acceptance on the bug)", d.Story.ID, d.Story.Title)
	}
	return fmt.Sprintf("%s: %s", d.Story.ID, strings.Join(checks, " "))
}

// foldNextNumber is the number the next line of an acceptance list takes, and
// how many lines it holds.
func foldNextNumber(acceptance string) (next, lines int) {
	criteria := domain.AcceptanceCriteria(acceptance)
	for _, criterion := range criteria {
		next = max(next, criterion.Number)
	}
	return next + 1, len(criteria)
}

func foldHolds(acceptance, what string) bool {
	return strings.Contains(strings.Join(strings.Fields(acceptance), " "), strings.Join(strings.Fields(what), " "))
}

// joinFold adds the finding to the open fold it matches, opening the fold where
// the folder holds three open bugs of its class and a second half where the fold
// holds foldLineCap lines. It returns the line the close-out's report carries and
// true when the finding joined; false leaves it to be filed as a bug, as it is
// when a write fails.
func (n Next) joinFold(ctx context.Context, c *closeOut, report *NextReport, book *foldBook, bug foundBug, overrides domain.Path, epicID string, standalone bool) (string, bool) {
	item := *bug.item
	key, ok := findingFoldKey(item.What, overrides)
	if !ok {
		return "", false
	}
	text := foldFindingLine(item)
	folds := book.openFolds(key)
	for _, d := range folds {
		if foldHolds(d.Acceptance, item.What) {
			report.Notes = append(report.Notes, fmt.Sprintf("%s already holds the finding of %s: %s", d.Story.ID, c.id, item.What))
			return fmt.Sprintf("joined to %s: %s", d.Story.ID, item.What), true
		}
	}
	for _, d := range folds {
		number, lines := foldNextNumber(d.Acceptance)
		if lines >= foldLineCap {
			continue
		}
		acceptance := strings.TrimRight(d.Acceptance, "\n")
		if acceptance != "" {
			acceptance += "\n"
		}
		acceptance += fmt.Sprintf("%d. %s", number, text)
		if err := writeRetrying(ctx, n, report, "the acceptance of a fold a finding joins", func() error {
			return n.Tracker.EditStory(ctx, d.Story.ID, StoryEdit{Acceptance: &acceptance})
		}); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the finding of %s could not join %s, so its bug is filed: %v", c.id, d.Story.ID, err))
			return "", false
		}
		book.at(d.Story.ID).Acceptance = acceptance
		n.joined(ctx, c, report, d.Story.ID, item, key)
		note := fmt.Sprintf("Joined from the closing comment of %s: %s", c.id, item.What)
		if err := writeRetrying(ctx, n, report, "the note of a fold a finding joins", func() error {
			return n.Tracker.CommentOnStory(ctx, d.Story.ID, note)
		}); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s took the line, but its note (%s) could not be written: %v", d.Story.ID, note, err))
		}
		return fmt.Sprintf("joined to %s: %s", d.Story.ID, item.What), true
	}

	// No open fold has room: a second half of the full one, or a fold opened on
	// the bugs the folder holds.
	var (
		title, description string
		acceptance         []string
		folded             []StoryDetail
		files              = key.dir + "/"
	)
	switch {
	case len(folds) > 0:
		base := strings.TrimSpace(foldPartPattern.ReplaceAllString(folds[0].Story.Title, ""))
		for part := len(folds) + 1; ; part++ {
			title = fmt.Sprintf("%s (part %d)", base, part)
			if !book.hasTitle(title) {
				break
			}
		}
		files = folds[0].Merged().Files
		description = fmt.Sprintf("A second half of %s, which holds %d lines of acceptance, the most a fold holds. mw next opened it for a finding of %s that matches its rig, folder and class.", folds[0].Story.ID, foldLineCap, c.id)
	default:
		folded = book.openBugs(key)
		if len(folded) < foldOpenAt {
			return "", false
		}
		title = fmt.Sprintf("[bug] %s: %s fold: %s", key.rig, key.name, key.dir)
		if book.hasTitle(title) {
			return "", false
		}
		var list []string
		for _, d := range folded {
			acceptance = append(acceptance, foldBugLine(d))
			list = append(list, fmt.Sprintf("• %s: %s", d.Story.ID, d.Story.Title))
		}
		description = fmt.Sprintf("mw next opened this fold: the folder %s holds %d open bugs of the class %s, and a finding of %s joins them.\n\nFolded bugs:\n%s\n\n%s", key.dir, len(folded), key.name, c.id, strings.Join(list, "\n"), FoldRule)
	}
	acceptance = append(acceptance, text)
	for i := range acceptance {
		acceptance[i] = fmt.Sprintf("%d. %s", i+1, acceptance[i])
	}
	foldOverrides := overrides
	foldOverrides.Files = files
	foldOverrides.Size = ""
	parentWhy := ""
	if epicID != "" {
		if chosen, alone, why := OpenParent(ctx, n.Tracker, epicID); why != "" {
			epicID, standalone, parentWhy = chosen, alone, why
		}
	}
	story := NewStory{
		EpicID:      epicID,
		Standalone:  standalone,
		Title:       title,
		Description: description,
		Acceptance:  strings.Join(acceptance, "\n"),
		Priority:    foundBugPriority,
		Overrides:   foldOverrides,
		Labels:      []string{LabelBug},
	}
	var id string
	if err := writeRetrying(ctx, n, report, "the fold a finding joins", func() error {
		var err error
		id, err = n.Tracker.CreateStory(ctx, story)
		return err
	}); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the fold %q for the finding of %s could not be opened, so its bug is filed: %v", title, c.id, err))
		return "", false
	}
	report.Notes = append(report.Notes, fmt.Sprintf("opened %s, held: the fold %q, which the finding of %s joins", id, title, c.id))
	if parentWhy != "" {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was filed %s.", id, parentWhy))
	}
	for _, d := range folded {
		if err := writeRetrying(ctx, n, report, "the wait of a bug on its fold", func() error {
			return n.Tracker.AddBlocker(ctx, d.Story.ID, id)
		}); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s could not be made to wait on the fold %s: %v", d.Story.ID, id, err))
		}
	}
	book.stories = append(book.stories, StoryDetail{
		Story:       domain.Story{ID: id, Title: title, Overrides: foldOverrides},
		Defaults:    n.foldDefaults(c, epicID),
		EpicID:      epicID,
		Status:      StatusHeld,
		Description: description,
		Acceptance:  story.Acceptance,
	})
	n.joined(ctx, c, report, id, item, key)
	return fmt.Sprintf("joined to %s: %s (a fold opened for it)", id, item.What), true
}

// foldDefaults are the defaults a fold the close-out opened has: the finder's
// own epic's, when the fold is filed under it.
func (n Next) foldDefaults(c *closeOut, epicID string) domain.Path {
	if epicID != "" && epicID == c.detail.EpicID {
		return c.detail.Defaults
	}
	return domain.Path{}
}

func (b *foldBook) hasTitle(title string) bool {
	return slices.ContainsFunc(b.stories, func(d StoryDetail) bool { return d.Story.Title == title })
}

// joined keeps the join in the run's log and says it in the report's notes.
func (n Next) joined(ctx context.Context, c *closeOut, report *NextReport, fold string, item FoundItem, key foldKey) {
	n.keepJoin(ctx, c, report, fmt.Sprintf("joined the finding %q of %s to the fold %s (rig %s, folder %s, class %s)", item.What, c.id, fold, key.rig, key.dir, key.class))
	report.Notes = append(report.Notes, fmt.Sprintf("joined to %s: %s", fold, item.What))
}
