package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// aCountingLanding counts the Ahead reads a fakeRetryLanding is asked.
type aCountingLanding struct {
	*fakeRetryLanding
	mu    sync.Mutex
	reads int
}

func (l *aCountingLanding) Ahead(ctx context.Context, rigDir, branch, base string) (int, error) {
	l.mu.Lock()
	l.reads++
	l.mu.Unlock()
	return l.fakeRetryLanding.Ahead(ctx, rigDir, branch, base)
}

// aRebasesAlways is a Rebases whose every rebase goes through.
type aRebasesAlways struct{}

func (aRebasesAlways) Rebase(context.Context, string, string) (bool, error) { return true, nil }

// A ref that is missing for a moment (mw's own retry renames and rebases the
// branches) failed the dispatch of the next attempt, though the same read a
// moment later would have found the kept branch (mw-gq6.1943).
func TestDispatchContinuingReadsTheKeptBranchsCommitsAgainAfterAPassingFault(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _ := aLeftover(t)
	landing := &aCountingLanding{fakeRetryLanding: &fakeRetryLanding{
		AheadCount: 2, AheadErrTimes: 1,
		AheadErr: &application.TransientFault{Why: "a ref that was not there", Err: errors.New("fatal: unknown revision or path not in the working tree.")},
	}}
	dispatch.Landing, dispatch.Memory, dispatch.Rebases, dispatch.RetryFromBranch = landing, tracker, aRebasesAlways{}, true
	if err := tracker.SetNote(ctx, application.ContinueKey("mw-gq6.1"), "1"); err != nil {
		t.Fatalf("setting the continue note: %v", err)
	}

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if landing.reads != 2 {
		t.Errorf("expected the kept branch's commits counted twice, the first read having met a passing fault, got %d reads", landing.reads)
	}
	if started := report.Started[0]; started.Handed != 1 || started.KeptBranch != "mw/mw-gq6.1-attempt1" {
		t.Errorf("expected the next attempt to continue attempt 1's kept branch, got handed %d, kept %q", started.Handed, started.KeptBranch)
	}
}
