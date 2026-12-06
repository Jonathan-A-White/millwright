package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mergeForTheTrial merges the story's branch into the landing worktree dir that
// a batch rig's trial run of the tests on the merged code is made in, by the
// rig's rules as the batch itself merges (mw-gq6.1890): a branch that conflicts
// only in a file the rig lists as regenerated or union is merged there as it
// will be when the batch lands it, not refused for a conflict the batch settles.
// A rig's file that cannot be read merges by plain Merge, and says so in a note.
func (n Next) mergeForTheTrial(ctx context.Context, c *closeOut, report *NextReport, dir string) (Landed, error) {
	return n.mergeByTheRigsRules(ctx, c, report, dir, c.branch, "the trial merge")
}

// mergeByTheRigsRules merges branch into dir by the rig's rules as the landing
// does (mw-gq6.1891): the trial run's merge of the story into the target, and
// the send-back's merge of the target into the story's worktree, both settle a
// file the rig lists as regenerated or union. A rig's file that cannot be read
// merges by plain Merge, and says so in a note naming what.
func (n Next) mergeByTheRigsRules(ctx context.Context, c *closeOut, report *NextReport, dir, branch, what string) (Landed, error) {
	var rules domain.MergeRules
	if n.Rules != nil {
		read, _, err := n.landingRequirements(ctx, c.path.Rig)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s/%s.toml could not be read for the rig's merge rules, so %s is plain: %v", RigsDir, c.path.Rig, what, err))
		} else {
			rules = read.MergeRules()
		}
	}
	return n.mergeBy(ctx, dir, branch, rules)
}
