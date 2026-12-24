package steps

import (
	"context"
	"os"
	"path/filepath"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"

	"github.com/cucumber/godog"
)

// registerEpicReachedSteps registers the steps of features/epic_reached.feature: a
// step of an epic branch, its worktree cut from that branch, checked by the tests
// its change reaches (mw-svhwiaj.10).
func registerEpicReachedSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the story "([^"]*)" has been worked in its own worktree cut from "([^"]*)", changing only these files:$`, c.aStepChangedOnlyThese)
	ctx.Given(`^the story "([^"]*)" has been worked in its own worktree cut from "([^"]*)", only deleting the file "([^"]*)"$`, c.aStepOnlyDeleted)
	ctx.Given(`^the host's config names no related-tests line for the rig$`, func() error {
		c.related = nil
		return nil
	})
}

// workedFrom is worked for a story whose branch is cut from branch, as a
// dispatch cuts a step of an epic.
func (c *nextContext) workedFrom(id, branch string) (string, error) {
	ctx := context.Background()
	if err := c.aStoryReadyHere(id); err != nil {
		return "", err
	}
	if err := c.tracker.ClaimStory(ctx, id); err != nil {
		return "", err
	}
	if err := c.tracker.SetStoryState(ctx, id, application.RunState, application.RunRunning, "dispatched"); err != nil {
		return "", err
	}
	worktrees := rig.New(rig.WithNpm("true"))
	if err := worktrees.Fetch(ctx, c.rig); err != nil {
		return "", err
	}
	dir := application.WorktreeDir(c.rig, id)
	if err := worktrees.Add(ctx, c.rig, dir, application.StoryBranch(id), application.StartPoint("origin", branch)); err != nil {
		return "", err
	}
	return dir, gitIdentify(dir)
}

func (c *nextContext) aStepChangedOnlyThese(id, branch string, table *godog.Table) error {
	dir, err := c.workedFrom(id, branch)
	if err != nil {
		return err
	}
	for _, row := range table.Rows {
		full := filepath.Join(dir, filepath.FromSlash(row.Cells[0].Value))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte("the work of "+id+"\n"), 0o644); err != nil {
			return err
		}
	}
	return commitIn(dir, "The work of "+id)
}

func (c *nextContext) aStepOnlyDeleted(id, branch, file string) error {
	dir, err := c.workedFrom(id, branch)
	if err != nil {
		return err
	}
	for _, args := range [][]string{{"rm", "-q", file}, {"commit", "-qm", "Deletes " + file}} {
		if err := gitRun(dir, "git", args...); err != nil {
			return err
		}
	}
	return nil
}
