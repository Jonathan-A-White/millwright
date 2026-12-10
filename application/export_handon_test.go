package application

import "context"

// HeldErr lets the tests of package application_test read what mw land returns
// for a batch report, and so its exit status (heldErr, mw-gq6.1917).
func (r BatchReport) HeldErr() error { return r.heldErr() }

// HandOnLockOf is the gate lock the batch's gate run takes for report
// (handOnFirstTurn).
func (b BatchLand) HandOnLockOf(ctx context.Context, report *BatchReport, lock GateLock) GateLock {
	return b.handOnFirstTurn(ctx, report, lock)
}
