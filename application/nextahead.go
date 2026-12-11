package application

import "context"

// hasWorkAhead says whether the story's branch has commits beyond the target
// that are not landed, or may have: a count that fails after being read again
// (mw-gq6.1953) is work ahead while the branch is still there, since a failed
// read does not show nothing is ahead. A branch that is gone, as one deleted
// once it landed is, has none.
func (n Next) hasWorkAhead(ctx context.Context, c *closeOut, report *NextReport) bool {
	base := StartPoint(n.remote(), c.target)
	ahead, err := readRetrying(ctx, n, report, "the count of the commits on "+c.branch, func() (int, error) { return n.Landing.Ahead(ctx, c.rigDir, c.branch, base) })
	if err == nil {
		return ahead > 0
	}
	_, refErr := n.Landing.RefHead(ctx, c.rigDir, c.branch)
	return refErr == nil
}
