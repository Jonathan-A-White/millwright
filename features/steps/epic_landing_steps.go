package steps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"

	"github.com/cucumber/godog"
)

// registerEpicLandingSteps registers the steps of features/epic_landing.feature:
// the epic's last story, on main and labelled epic-landing (mw-svhwiaj.11).
func registerEpicLandingSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the branch of "([^"]*)" has merged "([^"]*)"$`, c.theStoryMerged)
	ctx.Given(`^a later step landed on "([^"]*)" at the rig's origin$`, c.aLaterStepLanded)
	ctx.Then(`^the close-out's reason says: (.+)$`, c.theCloseOutsReasonSays)
	ctx.Then(`^the story "([^"]*)" was never queued$`, c.theStoryWasNeverQueued)
}

// theStoryMerged merges origin's epic branch into the story's own, as the epic's
// landing story does first.
func (c *nextContext) theStoryMerged(id, branch string) error {
	dir := application.WorktreeDir(c.rig, id)
	if err := gitRun(dir, "git", "fetch", "-q", "origin"); err != nil {
		return err
	}
	return gitRun(dir, "git", "merge", "-q", "--no-edit", application.StartPoint("origin", branch))
}

// aLaterStepLanded moves the epic branch at the origin again, with a file of its
// own (anotherStepLanded's is there already).
func (c *nextContext) aLaterStepLanded(branch string) error {
	if err := gitRun(c.seed, "git", "fetch", "-q", "origin"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "checkout", "-q", "-B", branch, "origin/"+branch); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(c.seed, "a-later-step.md"), []byte("a later step\n"), 0o644); err != nil {
		return err
	}
	if err := commitIn(c.seed, "A later step of the epic"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "push", "-q", "origin", branch); err != nil {
		return err
	}
	return gitRun(c.seed, "git", "checkout", "-q", "main")
}

func (c *nextContext) theCloseOutsReasonSays(want string) error {
	if !strings.Contains(c.report.Why, want) {
		return fmt.Errorf("expected the close-out's reason to say %q, got %q", want, c.report.Why)
	}
	return nil
}

func (c *nextContext) theStoryWasNeverQueued(id string) error {
	if got := c.tracker.State(id, application.RunState); got == application.RunQueued || c.report.Queued {
		return fmt.Errorf("expected %s not queued, got %s=%q and queued %v", id, application.RunState, got, c.report.Queued)
	}
	return nil
}
