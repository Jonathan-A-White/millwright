package application

import (
	"context"
	"testing"
	"time"
)

// mw-gq6.1935: the Tester close-out counted the branch's commits with one bare
// Ahead, so a ref that mw's own retry was renaming and rebasing, missing for a
// moment ('unknown revision'), stopped it git-failed at once, where the
// close-out of any other story counts again (mw-gq6.1933).

func TestTheTesterCloseOutCountsTheBranchsCommitsAgainWhenTheRefIsMissingForAMoment(t *testing.T) {
	landing := &countLanding{err: refMissing(), fails: 1}
	n := Next{Landing: landing, RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", worktree: "/wt", branch: "mw/mw-t.1", target: "main"}
	report := &NextReport{}
	found := n.testerRefusals(context.Background(), c, report, false)
	if landing.counts != 2 {
		t.Errorf("expected the count made twice, got %d", landing.counts)
	}
	// With the count read, the close-out goes on to the FINDINGS, which this
	// story (naming no landed story) has none of.
	if len(found) != 1 || found[0].Reason != ReasonNoFindings {
		t.Fatalf("expected the count tried again and the close-out to go on to %s, got %+v", ReasonNoFindings, found)
	}
	if len(report.Notes) != 1 {
		t.Errorf("expected one note of the retry, got %v", report.Notes)
	}
}

func TestTheTesterCloseOutStopsGitFailedOnlyOnceEveryCountFailed(t *testing.T) {
	landing := &countLanding{err: refMissing(), fails: 100}
	n := Next{Landing: landing, RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", worktree: "/wt", branch: "mw/mw-t.1", target: "main"}
	found := n.testerRefusals(context.Background(), c, &NextReport{}, false)
	if len(found) != 1 || found[0].Reason != ReasonGitFailed {
		t.Fatalf("expected %s once every try failed, got %+v", ReasonGitFailed, found)
	}
	if landing.counts != ReadRetries+1 {
		t.Errorf("expected %d counts, got %d", ReadRetries+1, landing.counts)
	}
}
