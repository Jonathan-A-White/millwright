package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2104: a story held over its claim is not landed by a batch, whether it
// was queued when the hold was written or a batch had already taken it.

func TestAStoryHeldOverItsClaimWhileABatchRunsIsNotLandedByIt(t *testing.T) {
	const held = "mw-e.2"
	a := aBatchOf(t, 3)
	aQueuedInTheTracker(t, a)
	mustDo(t, a.tracker.SetStatus(held, application.StatusHeld))

	a.run(t)

	r := a.report
	if !r.Landed || strings.Join(landedIDs(r), ",") != "mw-e.1,mw-e.3" {
		t.Fatalf("expected mw-e.1 and mw-e.3 landed and %s left, got landed %v, merged %v, held %q", held, r.Landed, landedIDs(r), r.Held)
	}
	for _, s := range r.Queue {
		if s.ID == held {
			t.Errorf("expected %s out of the batch, got the queue %v", held, r.Queue)
		}
	}
	detail, err := a.tracker.ShowStory(context.Background(), held)
	mustDo(t, err)
	if !detail.Held() || detail.Assignee == "" || !application.QueuedForBatch(detail) {
		t.Errorf("expected %s left held, claimed and queued as it was, got status %q held by %q", held, detail.Status, detail.Assignee)
	}
	if joined := strings.Join(r.Notes, "\n"); !strings.Contains(joined, held+" is held over its claim") || !strings.Contains(joined, "mw release "+held) {
		t.Errorf("expected a note that %s was left out for its hold, got %q", held, r.Notes)
	}
}

func TestABatchOfStoriesAllHeldOverTheirClaimsMergesNothingAndSaysWhy(t *testing.T) {
	a := aBatchOf(t, 1)
	aQueuedInTheTracker(t, a)
	mustDo(t, a.tracker.SetStatus("mw-e.1", application.StatusHeld))

	a.run(t)

	if a.report.Landed || len(a.report.Merged) != 0 || a.landing.pushed != 0 {
		t.Fatalf("expected nothing merged or pushed, got landed %v, merged %v, %d pushes", a.report.Landed, landedIDs(a.report), a.landing.pushed)
	}
	if !strings.Contains(a.report.Held, "mw-e.1 is held over its claim") {
		t.Errorf("expected the batch's held line to name the hold, got %q", a.report.Held)
	}
}

// A hold mw itself wrote gave the claim back with it: the queue never takes such
// a story, and one still in a batch is not a hold over a claim.
func TestAStoryHeldWithNoClaimIsNotLeftOutAsHeldOverItsClaim(t *testing.T) {
	a := aBatchOf(t, 2)
	aQueuedInTheTracker(t, a)
	mustDo(t, a.tracker.HoldClaimHeldBy(context.Background(), "mw-e.2", "", time.Time{}))

	a.run(t)

	if got := strings.Join(landedIDs(a.report), ","); got != "mw-e.1,mw-e.2" {
		t.Errorf("expected a held story with no claim landed as before, got %s", got)
	}
}

// A story queued and held over its claim is left out of the next batch, and one a
// running batch has already taken is said to be left held by that batch too.
func TestAQueuedStoryHeldOverItsClaimIsLeftOutAndOneAlreadyTakenIsSaidNotToLand(t *testing.T) {
	land, tracker, _ := aBatchRig(t)
	mustDo(t, tracker.SetStatus("mw-gq6.1", application.StatusHeld))
	mustDo(t, tracker.SetStatus("mw-gq6.4", application.StatusHeld))
	now := time.Now()
	taken := application.ClosingOut{By: "desktop", Since: now, Until: now.Add(time.Hour), Batch: 7}
	mustDo(t, tracker.SetStoryMetadata(context.Background(), "mw-gq6.4", map[string]string{application.ClosingOutField: taken.String()}))

	report, err := land.Run(context.Background(), "millwright")
	mustDo(t, err)

	if len(report.Queue) != 1 || report.Queue[0].ID != "mw-gq6.2" {
		t.Fatalf("expected the batch to be mw-gq6.2 alone, got %+v", report.Queue)
	}
	joined := strings.Join(report.Notes, "\n")
	for _, want := range []string{"mw-gq6.1 is queued, but it is held", "mw-gq6.4 is in batch 7", "held over its claim after that batch took it", "does not land it"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected a note saying %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "and the batch lands it") {
		t.Errorf("expected no note that a batch lands a story held over its claim, got:\n%s", joined)
	}
}
