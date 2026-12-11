package application

import "context"

// aheadRetrying counts the commits of branch beyond base, and when the read
// met a passing fault, a ref that was missing for a moment while mw's own retry
// renamed or rebased branches, waits and reads it again, as CloseRetry waits
// out a close (mw-gq6.1943). A read that fails any other way, or every time,
// comes back in git's own words.
func (d Dispatch) aheadRetrying(ctx context.Context, rigDir, branch, base string) (int, error) {
	wait := CloseRetry{RetryWait: d.RetryWait}.wait
	return retryWrite(ctx, d.PushWait, wait, nil, "read", "the commits of "+branch, func() (int, error) {
		return d.Landing.Ahead(ctx, rigDir, branch, base)
	})
}

// hasWorkAhead says whether branch has commits beyond base that are not
// landed, or may have: a count that fails after being read again (mw-gq6.1949)
// is work ahead while the branch is still there, since a failed read does not
// show nothing is ahead. A branch that is gone, as one deleted once it landed
// is, has none.
func (d Dispatch) hasWorkAhead(ctx context.Context, rigDir, branch, base string) bool {
	ahead, err := d.aheadRetrying(ctx, rigDir, branch, base)
	if err == nil {
		return ahead > 0
	}
	_, err = d.Landing.RefHead(ctx, rigDir, branch)
	return err == nil
}
