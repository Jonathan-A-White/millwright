package steps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"

	"github.com/cucumber/godog"
)

// The steps of a story that lands on an epic branch (features/epic_branch.feature,
// mw-svhwiaj.8). They hang off nextContext, whose close-out and check are the
// real ones, against a bare origin of the rig's own.

// registerEpicBranchSteps registers the steps of features/epic_branch.feature.
func registerEpicBranchSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the epic branch "([^"]*)" is cut from main at the rig's origin$`, c.theEpicBranchIsCut)
	ctx.Given(`^another step landed on "([^"]*)" at the rig's origin$`, c.anotherStepLanded)
	ctx.Then(`^the story "([^"]*)" was not queued for batch landing$`, c.theStoryWasNotQueued)
	ctx.Then(`^the last ledger line says it was tested by mw check at the commit now at the tip of "([^"]*)"$`, c.theLedgerTrustsTheCheckAtTheTip)
	ctx.Then(`^main at the rig's origin has not moved$`, c.mainHasNotMoved)
	ctx.Then(`^the worktree of "([^"]*)" was cut from the tip of "([^"]*)" at the rig's origin$`, c.theWorktreeWasCutFrom)
	ctx.Then(`^these files on "([^"]*)" at the rig's origin are byte for byte those of main:$`, c.theFilesAreMains)
	ctx.Then(`^the close reason of "([^"]*)" begins "([^"]*)" and names the commit that landed on "([^"]*)"$`, c.theCloseReasonBegins)
}

// theEpicBranchIsCut makes the branch as a person does by hand
// (docs/epic-branch.md): mw never makes one.
func (c *nextContext) theEpicBranchIsCut(branch string) error {
	return gitRun(c.seed, "git", "push", "-q", "origin", "main:refs/heads/"+branch)
}

// anotherStepLanded moves the epic branch at the origin from another clone, as
// a second step worked beside this one does.
func (c *nextContext) anotherStepLanded(branch string) error {
	if err := gitRun(c.seed, "git", "fetch", "-q", "origin"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "checkout", "-q", "-B", branch, "origin/"+branch); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(c.seed, "another-step.md"), []byte("another step\n"), 0o644); err != nil {
		return err
	}
	if err := commitIn(c.seed, "Another step of the epic"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "push", "-q", "origin", branch); err != nil {
		return err
	}
	return gitRun(c.seed, "git", "checkout", "-q", "main")
}

func (c *nextContext) theStoryWasNotQueued(id string) error {
	if got := c.tracker.State(id, application.RunState); got != application.RunLanded || c.report.Queued {
		return fmt.Errorf("expected %s recorded %s=%s and never queued, got %q and queued %v",
			id, application.RunState, application.RunLanded, got, c.report.Queued)
	}
	return nil
}

// theLedgerTrustsTheCheckAtTheTip reads the origin's branch: a fast-forward put
// the checked commit there, and the story's own branch is gone by now.
func (c *nextContext) theLedgerTrustsTheCheckAtTheTip(branch string) error {
	tip, err := gitSay(c.origin(), "rev-parse", "refs/heads/"+branch)
	if err != nil {
		return err
	}
	last, err := c.lastLedgerLine()
	if err != nil {
		return err
	}
	if want := "tested by mw check at " + tip[:12] + ": pass"; !strings.Contains(last, want) {
		return fmt.Errorf("expected the last ledger line to say %q, got:\n%s", want, last)
	}
	return nil
}

func (c *nextContext) mainHasNotMoved() error {
	now, err := gitSay(c.origin(), "rev-parse", "main")
	if err != nil {
		return err
	}
	if now != c.originBefore {
		return fmt.Errorf("expected main at the origin to be untouched at %s, got %s", c.originBefore, now)
	}
	return nil
}

func (c *nextContext) theWorktreeWasCutFrom(id, branch string) error {
	tip, err := gitSay(c.origin(), "rev-parse", "refs/heads/"+branch)
	if err != nil {
		return err
	}
	head, err := gitSay(application.WorktreeDir(c.rig, id), "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if head != tip {
		return fmt.Errorf("expected the worktree of %s cut from %s, the tip of %s, got %s", id, tip, branch, head)
	}
	return nil
}

func (c *nextContext) theFilesAreMains(branch string, table *godog.Table) error {
	for _, row := range table.Rows {
		file := row.Cells[0].Value
		there, err := gitSay(c.origin(), "rev-parse", "refs/heads/"+branch+":"+file)
		if err != nil {
			return err
		}
		mains, err := gitSay(c.origin(), "rev-parse", "main:"+file)
		if err != nil {
			return err
		}
		if there != mains {
			return fmt.Errorf("expected %s on %s to be main's own, blob %s, got %s", file, branch, mains, there)
		}
	}
	return nil
}

func (c *nextContext) theCloseReasonBegins(id, begins, branch string) error {
	tip, err := gitSay(c.origin(), "rev-parse", "refs/heads/"+branch)
	if err != nil {
		return err
	}
	reason := c.tracker.CloseReason(id)
	if !strings.HasPrefix(reason, begins) || !strings.Contains(reason, tip[:12]) {
		return fmt.Errorf("expected the close reason of %s to begin %q and name %s, got %q", id, begins, tip[:12], reason)
	}
	return nil
}
