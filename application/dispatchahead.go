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
