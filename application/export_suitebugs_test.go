package application

import "context"

// SuiteBugs lets the tests of package application_test ask where each failing
// file of a suite result stands under the suite epic, as mw status's SUITE line
// says it.
func (s Status) SuiteBugs(ctx context.Context, epic, day string, result SuiteResult) []SuiteBug {
	return s.suiteBugs(ctx, epic, day, result)
}

// SnapshotRead wraps tracker as Status wraps a tracker that offers a snapshot,
// the snapshot being the tracker itself.
func SnapshotRead(tracker WorkTracker) WorkTracker {
	return snapshotRead{WorkTracker: tracker, taken: func() (WorkTracker, error) { return tracker, nil }}
}

// SuiteStatuses lets the tests read the lines of the SUITE section as the report
// holds them.
func (s Status) SuiteStatuses(ctx context.Context) []SuiteStatus { return s.suiteStatuses(ctx) }
