package application

// freshClaim reports whether detail's claim is younger than NeverStartedGrace:
// a dispatch writes the claim before it cuts the worktree and starts the
// session, so a claim in that gap has no session yet and is not abandoned. A
// claim of unknown age is not fresh (mw-gq6.1998).
func (n Next) freshClaim(detail StoryDetail) bool {
	started := detail.ClaimStarted()
	return !started.IsZero() && n.now().Sub(started) < NeverStartedGrace
}
