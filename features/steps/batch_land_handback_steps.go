package steps

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"

	"github.com/cucumber/godog"
)

// registerBatchLandHandBackSteps is the step of a story a landed batch handed
// back at once, for a conflict with the main it landed (mw-gq6.1833).
func registerBatchLandHandBackSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Then(`^the story "([^"]*)" is handed back to a Builder at once, off the batch queue, for its conflict with the main the batch landed$`, c.theStoryIsHandedBackOnTheLandedMain)
}

func (c *nextContext) theStoryIsHandedBackOnTheLandedMain(id string) error {
	if got := c.tracker.State(id, application.RunState); got == application.RunQueued {
		return fmt.Errorf("expected %s taken off the batch queue, it is still %s=%s\n%s", id, application.RunState, got, c.said())
	}
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Closed() || detail.Assignee != "" || detail.Status != application.StatusOpen {
		return fmt.Errorf("expected %s open for a Builder, its claim given back, got status %q held by %q", id, detail.Status, detail.Assignee)
	}
	comments := strings.Join(c.tracker.Comments(id), "\n---\n")
	if !strings.Contains(comments, "Handed back by batch") || !strings.Contains(comments, "as this batch landed it") {
		return fmt.Errorf("expected a comment on %s handing it back for its conflict with the main the batch landed, got:\n%s", id, comments)
	}
	return nil
}
