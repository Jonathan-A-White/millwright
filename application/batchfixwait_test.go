package application_test

// batch 153 of spell-forge: a fixer that could not be waited on held the batch
// and left its session behind in tmux (mw-gq6.2211).

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// anUnwaitableRunner starts a fixer and cannot be told how it ended; closeErr,
// when set, is what Close answers instead of closing.
type anUnwaitableRunner struct {
	*apptest.FakeRunner
	closeErr error
}

func (r anUnwaitableRunner) Wait(context.Context, string) (application.SessionStatus, error) {
	return application.SessionStatus{}, errors.New("tmux has not answered for 10m0s")
}

func (r anUnwaitableRunner) Close(ctx context.Context, name string) error {
	if r.closeErr != nil {
		return r.closeErr
	}
	return r.FakeRunner.Close(ctx, name)
}

func TestABatchWhoseFixerCannotBeWaitedOnClosesItsSession(t *testing.T) {
	for _, tc := range []struct {
		name     string
		closeErr error
	}{
		{"and the session closes", nil},
		{"and the session cannot be closed either", errors.New("tmux kill-session did not finish")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := aBatchWaitingForRoom(t, 20*time.Minute, calm())
			runner := apptest.NewFakeRunner()
			w.land.Next.Runner = anUnwaitableRunner{FakeRunner: runner, closeErr: tc.closeErr}
			w.fix()

			started := runner.Started()
			if len(started) != 1 {
				t.Fatalf("expected one fixer session started, got %v (held %q)", started, w.report.Held)
			}
			session := started[0]
			if !strings.Contains(w.report.Held, "could not be waited on: tmux has not answered for 10m0s") {
				t.Errorf("expected the batch held as not waited on, got %q", w.report.Held)
			}
			stillRunning := strings.Contains(w.report.Held, "its session "+session+" may still be running")
			if tc.closeErr == nil {
				if closed := runner.Closed(); !slices.Equal(closed, []string{session}) {
					t.Errorf("expected the session %s closed, closed %v", session, closed)
				}
				if stillRunning {
					t.Errorf("expected nothing said of a session that was closed, got %q", w.report.Held)
				}
				return
			}
			if !stillRunning || !strings.Contains(w.report.Held, tc.closeErr.Error()) {
				t.Errorf("expected the Held reason to say session %s may still be running and why, got %q", session, w.report.Held)
			}
		})
	}
}
