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

// The steps of features/ac_not_met.feature (mw-gq6.602): a landing whose closing
// comment says an acceptance criterion is not met. They hang off nextContext.

// registerAcNotMetSteps registers the steps of features/ac_not_met.feature.
func registerAcNotMetSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the story "([^"]*)" has the acceptance:$`, c.theStoryHasTheAcceptance)

	ctx.Then(`^exactly (\d+) bugs? (?:was|were) filed under "([^"]*)"$`, c.exactlyNBugsWereFiled)
	ctx.Then(`^the filed bug is titled "([^"]*)"$`, c.theFiledBugIsTitled)
	ctx.Then(`^the filed bug is held and labelled "([^"]*)" and "([^"]*)"$`, c.theFiledBugIsHeldAndLabelled)
	ctx.Then(`^the filed bug's description quotes: (.+)$`, c.theFiledBugsDescriptionQuotes)
	ctx.Then(`^the filed bug has the path of "([^"]*)" but the default model and effort$`, c.theFiledBugHasThePathOf)
	ctx.Then(`^the filed bug's acceptance has a line beginning "([^"]*)"$`, c.theFiledBugsAcceptanceHasALine)
}

func (c *nextContext) theStoryHasTheAcceptance(id string, text *godog.DocString) error {
	return c.tracker.SetAcceptance(id, text.Content)
}

// filedBugs are the stories of the epic that mw next filed as bugs.
func (c *nextContext) filedBugs(epic string) ([]application.StoryDetail, error) {
	stories, err := c.tracker.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		return nil, err
	}
	var bugs []application.StoryDetail
	for _, d := range stories {
		if d.EpicID == epic && strings.HasPrefix(d.Story.Title, "[bug] ") {
			bugs = append(bugs, d)
		}
	}
	return bugs, nil
}

func (c *nextContext) theFiledBug() (application.StoryDetail, error) {
	bugs, err := c.filedBugs("mw-gq6")
	if err != nil {
		return application.StoryDetail{}, err
	}
	if len(bugs) != 1 {
		return application.StoryDetail{}, fmt.Errorf("expected exactly one filed bug, got %d", len(bugs))
	}
	return bugs[0], nil
}

func (c *nextContext) exactlyNBugsWereFiled(n int, epic string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	if len(bugs) != n {
		titles := make([]string, len(bugs))
		for i, b := range bugs {
			titles[i] = b.Story.Title
		}
		return fmt.Errorf("expected %d bugs filed under %s, got %d: %q", n, epic, len(bugs), titles)
	}
	return nil
}

func (c *nextContext) theFiledBugIsTitled(title string) error {
	bug, err := c.theFiledBug()
	if err != nil {
		return err
	}
	if bug.Story.Title != title {
		return fmt.Errorf("the filed bug is titled %q, expected %q", bug.Story.Title, title)
	}
	return nil
}

func (c *nextContext) theFiledBugIsHeldAndLabelled(first, second string) error {
	bug, err := c.theFiledBug()
	if err != nil {
		return err
	}
	if !bug.Held() {
		return fmt.Errorf("the filed bug %s is %q, expected it held", bug.Story.ID, bug.Status)
	}
	for _, want := range []string{first, second} {
		found := false
		for _, label := range bug.Labels {
			found = found || label == want
		}
		if !found {
			return fmt.Errorf("the filed bug %s has the labels %v, expected %q", bug.Story.ID, bug.Labels, want)
		}
	}
	return nil
}

func (c *nextContext) theFiledBugsDescriptionQuotes(quote string) error {
	bug, err := c.theFiledBug()
	if err != nil {
		return err
	}
	if !strings.Contains(bug.Description, quote) {
		return fmt.Errorf("the filed bug's description does not hold %q:\n%s", quote, bug.Description)
	}
	return nil
}

func (c *nextContext) theFiledBugHasThePathOf(id string) error {
	bug, err := c.theFiledBug()
	if err != nil {
		return err
	}
	landed, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	// A filed bug's model and effort are its own, not its finder's
	// (mw-gq6.1640): sonnet at high, the default route.
	want := landed.Merged()
	want.Model, want.Effort = domain.ModelSonnet, domain.EffortHigh
	// Its host stays only with its host_why, else it is host=auto (mw-gq6.1716).
	if want.Host != "" && want.Host != domain.HostAuto && strings.TrimSpace(want.HostWhy) == "" {
		want.Host = domain.HostAuto
	}
	if got := bug.Merged(); got != want {
		return fmt.Errorf("the filed bug's path is %+v, expected %+v", got, want)
	}
	return nil
}

func (c *nextContext) theFiledBugsAcceptanceHasALine(prefix string) error {
	bug, err := c.theFiledBug()
	if err != nil {
		return err
	}
	for _, line := range strings.Split(bug.Acceptance, "\n") {
		if strings.HasPrefix(line, prefix) {
			return nil
		}
	}
	return fmt.Errorf("no line of the filed bug's acceptance begins %q:\n%s", prefix, bug.Acceptance)
}

// The steps of features/found_not_fixed.feature (mw-t5shinh.24): the bugs a
// landing files from the 'Found, not fixed:' section of a closing comment.

// registerFoundNotFixedSteps registers the steps of features/found_not_fixed.feature.
func registerFoundNotFixedSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Then(`^the bugs filed under "([^"]*)" are held and labelled "([^"]*)" and "([^"]*)"$`, c.theBugsAreHeldAndLabelled)
	ctx.Then(`^a bug filed under "([^"]*)" quotes: (.+)$`, c.aBugFiledQuotes)
	ctx.Then(`^the bugs filed under "([^"]*)" all quote: (.+)$`, c.theBugsFiledAllQuote)
	ctx.Then(`^one bug filed under "([^"]*)" quotes both: (.+) \| (.+)$`, c.oneBugFiledQuotesBoth)
	ctx.Then(`^the bugs filed under "([^"]*)" have the path of "([^"]*)" and no acceptance$`, c.theBugsHaveThePathAndNoAcceptance)
	ctx.Given(`^the finder "([^"]*)" expects to change the files "([^"]*)"$`, c.theFinderExpectsToChange)
	ctx.Then(`^the mail "([^"]*)" says: (.+)$`, c.theMailSubjectSays)
	ctx.Then(`^the bug filed under "([^"]*)" quoting "([^"]*)" has the files "([^"]*)"$`, c.theBugQuotingHasTheFiles)
	ctx.Then(`^the bug filed under "([^"]*)" quoting "([^"]*)" is labelled "([^"]*)"$`, c.theBugQuotingIsLabelled)
	ctx.Then(`^the bug filed under "([^"]*)" quoting "([^"]*)" says no origin or reach$`, c.theBugQuotingSaysNoOriginOrReach)
}

func (c *nextContext) theBugsAreHeldAndLabelled(epic, first, second string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	if len(bugs) == 0 {
		return fmt.Errorf("no bug was filed under %s", epic)
	}
	for _, bug := range bugs {
		if !bug.Held() {
			return fmt.Errorf("the filed bug %s is %q, expected it held", bug.Story.ID, bug.Status)
		}
		for _, want := range []string{first, second} {
			if !slices.Contains(bug.Labels, want) {
				return fmt.Errorf("the filed bug %s has the labels %v, expected %q", bug.Story.ID, bug.Labels, want)
			}
		}
	}
	return nil
}

func (c *nextContext) aBugFiledQuotes(epic, quote string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	for _, bug := range bugs {
		if strings.Contains(bug.Description, quote) {
			return nil
		}
	}
	return fmt.Errorf("no bug filed under %s quotes %q", epic, quote)
}

func (c *nextContext) theBugsFiledAllQuote(epic, quote string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	if len(bugs) == 0 {
		return fmt.Errorf("no bug was filed under %s", epic)
	}
	for _, bug := range bugs {
		if !strings.Contains(bug.Description, quote) {
			return fmt.Errorf("the description of %s does not hold %q:\n%s", bug.Story.ID, quote, bug.Description)
		}
	}
	return nil
}

func (c *nextContext) oneBugFiledQuotesBoth(epic, first, second string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	for _, bug := range bugs {
		if strings.Contains(bug.Description, first) && strings.Contains(bug.Description, second) {
			return nil
		}
	}
	return fmt.Errorf("no one bug filed under %s quotes both %q and %q", epic, first, second)
}

func (c *nextContext) theBugsHaveThePathAndNoAcceptance(epic, id string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	landed, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	for _, bug := range bugs {
		// The files key is the finding's own when it names a file
		// (mw-gq6.1068) and the host is auto (mw-gq6.1255); everything else is the
		// finder's, except the model and effort, which are the default route's,
		// sonnet at high (mw-gq6.1426).
		got, want := bug.Merged(), landed.Merged()
		got.Files, want.Files = "", ""
		want.Host = domain.HostAuto
		want.Model, want.Effort = domain.ModelSonnet, domain.EffortHigh
		if got != want {
			return fmt.Errorf("the path of %s is %+v, expected %+v", bug.Story.ID, got, want)
		}
		if strings.TrimSpace(bug.Acceptance) != "" {
			return fmt.Errorf("%s has an acceptance, expected none (the Mayor words it): %s", bug.Story.ID, bug.Acceptance)
		}
	}
	return nil
}

func (c *nextContext) theBugQuotingHasTheFiles(epic, quote, files string) error {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return err
	}
	for _, bug := range bugs {
		if strings.Contains(bug.Description, quote) {
			if got := bug.Merged().Files; got != files {
				return fmt.Errorf("the bug %s quoting %q has the files %q, expected %q", bug.Story.ID, quote, got, files)
			}
			return nil
		}
	}
	return fmt.Errorf("no bug filed under %s quotes %q", epic, quote)
}

// originAndReachOfTheBugQuoting is the origin: and reach: labels of the filed
// bug that quotes quote, in the order it has them (mw-gq6.2420).
func (c *nextContext) originAndReachOfTheBugQuoting(epic, quote string) (string, error) {
	bugs, err := c.filedBugs(epic)
	if err != nil {
		return "", err
	}
	for _, bug := range bugs {
		if !strings.Contains(bug.Description, quote) {
			continue
		}
		var found []string
		for _, label := range bug.Labels {
			if strings.HasPrefix(label, application.LabelOriginPrefix) || strings.HasPrefix(label, application.LabelReachPrefix) {
				found = append(found, label)
			}
		}
		return strings.Join(found, ","), nil
	}
	return "", fmt.Errorf("no bug filed under %s quotes %q", epic, quote)
}

func (c *nextContext) theBugQuotingIsLabelled(epic, quote, labels string) error {
	got, err := c.originAndReachOfTheBugQuoting(epic, quote)
	if err == nil && got != labels {
		err = fmt.Errorf("the bug quoting %q is labelled %q, expected %q", quote, got, labels)
	}
	return err
}

func (c *nextContext) theBugQuotingSaysNoOriginOrReach(epic, quote string) error {
	return c.theBugQuotingIsLabelled(epic, quote, "")
}

func (c *nextContext) theFinderExpectsToChange(id, files string) error {
	return c.tracker.SetStoryMetadata(context.Background(), id, map[string]string{"files": files})
}

// theMailSubjectSays reads the mail of that subject, among several.
func (c *nextContext) theMailSubjectSays(subject, line string) error {
	sent, err := c.mailSent()
	if err != nil {
		return err
	}
	for _, mail := range sent {
		if mail.Subject == subject {
			if want := c.spoken(line); !strings.Contains(mail.Body, want) {
				return fmt.Errorf("expected the body of %q to say %q, got:\n%s", subject, want, mail.Body)
			}
			return nil
		}
	}
	return fmt.Errorf("no mail is subjected %q among %+v", subject, sent)
}
