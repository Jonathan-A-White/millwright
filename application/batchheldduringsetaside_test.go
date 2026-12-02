package application_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.1818: mw land --set-aside held mw-u2w5klk.191 while batch 801 of lampas
// was running with it alone; the batch then held red, handed .191 back to a
// Builder (run:queued cleared, claim given back, status open) and the hold was
// lost. A hold written after the batch took a story stays, and the hand-back
// comment names it.

// setAsideWhileTheBatchRuns sets story id aside by hand, as mw land --set-aside
// does, after the batch's queue was read and before it acts on the story.
func setAsideWhileTheBatchRuns(t *testing.T, a aSetAsideBatch, id string) {
	t.Helper()
	set := application.SetAside{Tracker: a.tracker, Host: "desktop", Out: io.Discard}
	mustDo(t, set.Run(context.Background(), "millwright", id, "its spec fails on main"))
}

func TestAStoryHeldByHandWhileABatchRunsStaysHeldWhenTheBatchHandsItBack(t *testing.T) {
	const id = "mw-e.1"
	a, _ := aRedAloneBatch(t, aHeldRedAloneLine(594))
	setAsideWhileTheBatchRuns(t, a, id)
	a.run(t)

	detail, err := a.tracker.ShowStory(context.Background(), id)
	mustDo(t, err)
	if detail.Status != application.StatusHeld {
		t.Errorf("expected %s still held after the batch's hand-back, got status %q", id, detail.Status)
	}
	all := a.tracker.Comments(id)
	comments := strings.Join(all, "\n---\n")
	if last := all[len(all)-1]; !strings.Contains(last, "batch 595 of millwright left this story held") || !strings.Contains(last, application.SetAsidePrefix+" its spec fails on main") {
		t.Errorf("expected the batch's comment on %s to name the earlier hold, got:\n%s", id, last)
	}
	if strings.Contains(comments, "Handed back by") {
		t.Errorf("expected no hand-back comment saying the story went to a Builder, got:\n%s", comments)
	}
	if joined := strings.Join(a.report.Notes, "\n"); !strings.Contains(joined, id+" was held after this batch took it") {
		t.Errorf("expected a note that %s was held and left alone, got %q", id, a.report.Notes)
	}
}

// The conflict repeater's hand-back, a story set aside for a conflict again and
// again, leaves a hold written meanwhile as it is.
func TestAStoryHeldByHandWhileABatchRunsStaysHeldWhenItIsHandedBackForConflicts(t *testing.T) {
	const id = "mw-e.2"
	a := aBatchOf(t, 3, id)
	a.landing.onlyBesideMates(id)
	a = aQueuedClaim(t, a)
	setAsideWhileTheBatchRuns(t, a, id)
	a.run(t)
	a = aLaterBatch(a, 596)
	a.run(t)

	detail, err := a.tracker.ShowStory(context.Background(), id)
	mustDo(t, err)
	if detail.Status != application.StatusHeld {
		t.Errorf("expected %s still held, got status %q", id, detail.Status)
	}
}
