package application

import (
	"context"

	"github.com/Jonathan-A-White/millwright/domain"
)

// TryTheMergeForTest is the trial merge a close-out makes before the rig's gate,
// run on a story's branch alone: the conflict it kept, and the report's notes.
func (n Next) TryTheMergeForTest(ctx context.Context, rigDir, branch, target string) (error, []string) {
	c := &closeOut{id: "mw-x.9", rigDir: rigDir, branch: branch, target: target, path: domain.Path{Rig: "millwright"}}
	report := &NextReport{}
	n.conflictsBeforeTheGate(ctx, c, report)
	return c.conflict, report.Notes
}
