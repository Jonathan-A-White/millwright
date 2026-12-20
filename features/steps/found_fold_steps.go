package steps

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"

	"github.com/cucumber/godog"
)

// The steps of the folds in features/found_not_fixed.feature (mw-gq6.2060): a
// finding that matches an open fold joins its acceptance list instead of being
// filed as a bug.

// registerFoundFoldSteps registers them with nextContext.
func registerFoundFoldSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the config says findings join_folds is false$`, c.theConfigSaysJoinFoldsIsFalse)
	ctx.Given(`^the open fold "([^"]*)" titled "([^"]*)" with files "([^"]*)" and (\d+) acceptance lines$`, c.theOpenFold)
	ctx.Given(`^the open bug "([^"]*)" titled "([^"]*)" with files "([^"]*)" and the acceptance "([^"]*)"$`, c.theOpenBug)
	ctx.Then(`^exactly (\d+) bugs? from findings (?:was|were) filed under "([^"]*)"$`, c.exactlyNBugsFromFindings)
	ctx.Then(`^the fold "([^"]*)" has (\d+) acceptance lines$`, c.theFoldHasAcceptanceLines)
	ctx.Then(`^the acceptance of "([^"]*)" says: (.+)$`, c.theAcceptanceOfSays)
	ctx.Then(`^the acceptance of "([^"]*)" does not say: (.+)$`, c.theAcceptanceOfDoesNotSay)
	ctx.Then(`^a fold titled "([^"]*)" is open and held$`, c.aFoldTitledIsOpenAndHeld)
	ctx.Then(`^the acceptance of that fold says: (.+)$`, c.theAcceptanceOfThatFoldSays)
	ctx.Then(`^the description of that fold lists the folded bugs: (.+)$`, c.theDescriptionOfThatFoldLists)
	ctx.Then(`^the story "([^"]*)" waits on that fold$`, c.theStoryWaitsOnThatFold)
	ctx.Then(`^no fold was opened$`, c.noFoldWasOpened)
	ctx.Then(`^no bead is titled like "([^"]*)"$`, c.noBeadIsTitledLike)
	ctx.Then(`^a bead is titled like "([^"]*)"$`, c.aBeadIsTitledLike)
}

func (c *nextContext) theConfigSaysJoinFoldsIsFalse() error {
	c.joinFoldsOff = true
	return nil
}

func (c *nextContext) theOpenFold(id, title, files string, lines int) error {
	c.tracker.AddStory(c.lastEpic, domain.Story{ID: id, Title: title})
	if err := c.tracker.SetStoryMetadata(context.Background(), id, map[string]string{"files": files}); err != nil {
		return err
	}
	var acceptance []string
	for i := 1; i <= lines; i++ {
		acceptance = append(acceptance, fmt.Sprintf("%d. earlier finding %d: go test ./application -run TestEarlier%d passes", i, i, i))
	}
	return c.tracker.SetAcceptance(id, strings.Join(acceptance, "\n"))
}

func (c *nextContext) theOpenBug(id, title, files, acceptance string) error {
	c.tracker.AddStory(c.lastEpic, domain.Story{ID: id, Title: title})
	if err := c.tracker.SetStoryMetadata(context.Background(), id, map[string]string{"files": files}); err != nil {
		return err
	}
	if err := c.tracker.SetLabels(id, application.LabelBug); err != nil {
		return err
	}
	return c.tracker.SetAcceptance(id, acceptance)
}

func (c *nextContext) allStories() ([]application.StoryDetail, error) {
	return c.tracker.StoriesSince(context.Background(), time.Time{})
}

func (c *nextContext) storyNamed(id string) (application.StoryDetail, error) {
	stories, err := c.allStories()
	if err != nil {
		return application.StoryDetail{}, err
	}
	for _, d := range stories {
		if d.Story.ID == id {
			return d, nil
		}
	}
	return application.StoryDetail{}, fmt.Errorf("no story %s", id)
}

func (c *nextContext) exactlyNBugsFromFindings(n int, epic string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	var got []string
	for _, bug := range bugs {
		if slices.Contains(bug.Labels, application.LabelFoundAtClose) {
			got = append(got, bug.Story.Title)
		}
	}
	if len(got) != n {
		return fmt.Errorf("expected %d bugs from findings filed under %s, got %d: %q", n, epic, len(got), got)
	}
	return nil
}

func acceptanceLineCount(acceptance string) int {
	return len(domain.AcceptanceCriteria(acceptance))
}

func (c *nextContext) theFoldHasAcceptanceLines(id string, n int) error {
	d, err := c.storyNamed(id)
	if err != nil {
		return err
	}
	if got := acceptanceLineCount(d.Acceptance); got != n {
		return fmt.Errorf("the fold %s has %d acceptance lines, expected %d:\n%s", id, got, n, d.Acceptance)
	}
	return nil
}

func (c *nextContext) theAcceptanceOfSays(id, want string) error {
	d, err := c.storyNamed(id)
	if err != nil {
		return err
	}
	if !strings.Contains(d.Acceptance, want) {
		return fmt.Errorf("the acceptance of %s does not say %q:\n%s", id, want, d.Acceptance)
	}
	return nil
}

func (c *nextContext) theAcceptanceOfDoesNotSay(id, unwanted string) error {
	d, err := c.storyNamed(id)
	if err != nil {
		return err
	}
	if strings.Contains(d.Acceptance, unwanted) {
		return fmt.Errorf("the acceptance of %s says %q:\n%s", id, unwanted, d.Acceptance)
	}
	return nil
}

// foldTitled is the story the tracker holds with that title.
func (c *nextContext) foldTitled(title string) (application.StoryDetail, error) {
	stories, err := c.allStories()
	if err != nil {
		return application.StoryDetail{}, err
	}
	for _, d := range stories {
		if d.Story.Title == title {
			return d, nil
		}
	}
	var titles []string
	for _, d := range stories {
		titles = append(titles, d.Story.Title)
	}
	return application.StoryDetail{}, fmt.Errorf("no fold is titled %q among %q", title, titles)
}

func (c *nextContext) aFoldTitledIsOpenAndHeld(title string) error {
	d, err := c.foldTitled(title)
	if err != nil {
		return err
	}
	if !d.Held() {
		return fmt.Errorf("the fold %s is %q, expected it held", d.Story.ID, d.Status)
	}
	c.openedFold = d.Story.ID
	return nil
}

func (c *nextContext) thatFold() (application.StoryDetail, error) {
	if c.openedFold == "" {
		return application.StoryDetail{}, fmt.Errorf("no fold was named before this step")
	}
	return c.storyNamed(c.openedFold)
}

func (c *nextContext) theAcceptanceOfThatFoldSays(want string) error {
	d, err := c.thatFold()
	if err != nil {
		return err
	}
	if !strings.Contains(d.Acceptance, want) {
		return fmt.Errorf("the acceptance of %s does not say %q:\n%s", d.Story.ID, want, d.Acceptance)
	}
	return nil
}

func (c *nextContext) theDescriptionOfThatFoldLists(ids string) error {
	d, err := c.thatFold()
	if err != nil {
		return err
	}
	for _, id := range strings.Split(ids, ", ") {
		if !strings.Contains(d.Description, "• "+id+":") {
			return fmt.Errorf("the description of %s does not list the folded bug %s:\n%s", d.Story.ID, id, d.Description)
		}
	}
	return nil
}

func (c *nextContext) theStoryWaitsOnThatFold(id string) error {
	d, err := c.storyNamed(id)
	if err != nil {
		return err
	}
	if !slices.Contains(d.Needs, c.openedFold) {
		return fmt.Errorf("%s waits on %v, expected it to wait on %s", id, d.Needs, c.openedFold)
	}
	return nil
}

func (c *nextContext) noFoldWasOpened() error {
	stories, err := c.allStories()
	if err != nil {
		return err
	}
	for _, d := range stories {
		if strings.Contains(strings.ToLower(d.Story.Title), " fold") {
			return fmt.Errorf("a fold stands: %s %q", d.Story.ID, d.Story.Title)
		}
	}
	return nil
}

func (c *nextContext) noBeadIsTitledLike(words string) error {
	stories, err := c.allStories()
	if err != nil {
		return err
	}
	for _, d := range stories {
		if strings.Contains(d.Story.Title, words) {
			return fmt.Errorf("%s is titled %q", d.Story.ID, d.Story.Title)
		}
	}
	return nil
}

func (c *nextContext) aBeadIsTitledLike(words string) error {
	stories, err := c.allStories()
	if err != nil {
		return err
	}
	for _, d := range stories {
		if strings.Contains(d.Story.Title, words) {
			return nil
		}
	}
	return fmt.Errorf("no bead is titled like %q", words)
}
