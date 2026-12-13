package application_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// movableTip is the landing of these tests, whose story branch's tip a test moves:
// a check run again at another commit starts its process again.
type movableTip struct {
	*fakeRetryLanding
	mu  sync.Mutex
	tip string
}

func (l *movableTip) RefHead(ctx context.Context, dir, ref string) (string, error) {
	if ref == application.StoryBranch("mw-x.1") {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.tip, nil
	}
	return l.fakeRetryLanding.RefHead(ctx, dir, ref)
}

func (l *movableTip) moveTo(tip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tip = tip
}

// mw-gq6.2004: the specs' process and the gate's process emptied their output file
// when they started, so a failed run's output was lost when the same attempt's check
// ran again at a commit that moved. The output of the run before is kept in a
// .failed file beside the new one's.
func TestDetachedOutputKeptWhenRunAgain(t *testing.T) {
	read := func(t *testing.T, r *logRecords, name string) string {
		t.Helper()
		text, err := r.ReadRunFile(context.Background(), "mw-x.1", name)
		if err != nil {
			return ""
		}
		return text
	}

	t.Run("specs worker", func(t *testing.T) {
		d := aWholeCheckWhoseSpecsOutrunTheCall(t, false)
		close(d.specs.release)
		if _, err := d.check(); err == nil {
			t.Fatal("expected the failing specs to be refused")
		}
		first := read(t, d.records, application.CheckSpecsOutFileName(1))
		if strings.TrimSpace(first) == "" {
			t.Fatal("expected the first run to have printed something")
		}
		d.landing.moveTo("def5678")
		if _, err := d.check(); err == nil {
			t.Fatal("expected the failing specs to be refused again")
		}
		if d.starter.startedCount() != 2 {
			t.Fatalf("expected the specs to be run again, started %d time(s)", d.starter.startedCount())
		}
		if got := read(t, d.records, application.CheckSpecsFailedFileName(1, 1)); got != first {
			t.Errorf("expected the first run's output in %s, got %q, wanted %q", application.CheckSpecsFailedFileName(1, 1), got, first)
		}
		d.landing.moveTo("fed9876")
		second := read(t, d.records, application.CheckSpecsOutFileName(1))
		if _, err := d.check(); err == nil {
			t.Fatal("expected the failing specs to be refused a third time")
		}
		if got := read(t, d.records, application.CheckSpecsFailedFileName(1, 2)); got != second {
			t.Errorf("expected the second run's output in %s, got %q, wanted %q", application.CheckSpecsFailedFileName(1, 2), got, second)
		}
		if got := read(t, d.records, application.CheckSpecsFailedFileName(1, 1)); got != first {
			t.Errorf("expected the first run's output to stay, got %q", got)
		}
	})

	t.Run("gate worker", func(t *testing.T) {
		f := newForegroundCheckOnAGateLongerThanTheCall(t, false)
		close(f.gate.release)
		for i := 0; i < 2; i++ {
			// The call waits for the process, whose gate fails at once, and tells its verdict.
			_, _ = f.check()
			f.starter.wait()
			if i == 0 {
				first := read(t, f.records, application.CheckGateOutFileName(1))
				if strings.TrimSpace(first) == "" {
					t.Fatal("expected the first run to have printed something")
				}
				f.landing.moveTo("def5678")
				defer func() {
					if got := read(t, f.records, application.CheckGateFailedFileName(1, 1)); got != first {
						t.Errorf("expected the first run's output in %s, got %q, wanted %q", application.CheckGateFailedFileName(1, 1), got, first)
					}
				}()
			}
		}
		if f.starter.startedCount() != 2 {
			t.Fatalf("expected the gate to be run again, started %d time(s)", f.starter.startedCount())
		}
	})
}
