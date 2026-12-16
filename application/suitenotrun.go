package application

import "errors"

// ErrSuiteNotRun marks the error of a suite that stopped only because the host's
// gate lock could not be taken (held past the most a close-out waits): no test
// ran to a result, so nothing failed on the rig's main. It is no red run, and
// nobody reads it as one: mw suite leaves with SuiteNotRunExit, the follower
// tells it as a suite that did not run, and its mail does not say that main
// failed (mw-gq6.2028).
var ErrSuiteNotRun = errors.New("the suite did not run: its gate lock could not be taken, so no test ran to a result")

// SuiteNotRunExit is mw suite's exit status for ErrSuiteNotRun, which is how the
// follower, waiting on the suite apart from it, tells it from a red run (1).
const SuiteNotRunExit = 10

// suiteNotRun is an ErrSuiteNotRun that says why in its own words and keeps the
// gate lock's own error.
type suiteNotRun struct {
	why   string
	cause error
}

func (e *suiteNotRun) Error() string { return e.why }

func (e *suiteNotRun) Unwrap() []error { return []error{e.cause, ErrSuiteNotRun} }

// SuiteNotRunError is the error of a suite that did not run because its gate
// lock could not be taken: why is what it says, cause what the lock gave up with.
func SuiteNotRunError(why string, cause error) error {
	return &suiteNotRun{why: why, cause: cause}
}
