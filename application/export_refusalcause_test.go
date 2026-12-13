package application

import (
	"context"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LedgerForTest lets the tests of package application_test run Next.ledger on a
// story, as a close-out of it that landed nothing does, with the outcome given.
func (n Next) LedgerForTest(ctx context.Context, id, outcome string) error {
	c := &closeOut{id: id, rigDir: "/rig", worktree: "/wt/" + id, branch: "mw/" + id, target: "main", path: domain.Path{Rig: "rig"}}
	c.detail.Story.ID = id
	return n.ledger(ctx, c, &NextReport{}, outcome)
}
