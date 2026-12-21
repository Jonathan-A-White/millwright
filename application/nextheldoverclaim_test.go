package application_test

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2104: mw-qtu3zvz.313 was held over its claim (mw bd update --status
// deferred --over-claim) while its Builder worked, and the finished session's
// mw next landed it all the same. A story held over its claim is left held,
// with its branch and worktree, and one mail says so.

// aLandingThatCounts is a landing that fast-forwards and counts what a landing
// writes: merges, pushes, and the worktree and branch taken away.
type aLandingThatCounts struct {
	aLandingLanding
	merges, pushes, takenAway atomic.Int32
}

func (l *aLandingThatCounts) Merge(ctx context.Context, dir, branch string) (application.Landed, error) {
	l.merges.Add(1)
	return l.aLandingLanding.Merge(ctx, dir, branch)
}

func (l *aLandingThatCounts) Push(context.Context, string, string, string) error {
	l.pushes.Add(1)
	return nil
}

func (l *aLandingThatCounts) Remove(context.Context, string, string, string) error {
	l.takenAway.Add(1)
	return nil
}

func (l *aLandingThatCounts) RemoveWithoutForce(context.Context, string, string) error {
	l.takenAway.Add(1)
	return nil
}

func (l *aLandingThatCounts) DeleteBranch(context.Context, string, string) error {
	l.takenAway.Add(1)
	return nil
}

// aHeldStoryAtItsCloseOut is mw-x.1, claimed by its Builder and finished, with
// the status the test gives it, and a close-out ready to run on it.
type aHeldStoryAtItsCloseOut struct {
	tracker *apptest.FakeTracker
	lands   *aLandingThatCounts
	mailbox *apptest.FakeMailbox
	vault   *fakeVault
	out     *strings.Builder
}

func aClaimedStoryWithStatus(t *testing.T, status string) *aHeldStoryAtItsCloseOut {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	mustDo(t, tracker.ClaimStory(context.Background(), "mw-x.1"))
	if status != "" {
		mustDo(t, tracker.SetStatus("mw-x.1", status))
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	return &aHeldStoryAtItsCloseOut{
		tracker: tracker, lands: &aLandingThatCounts{aLandingLanding: aLandingLanding{fakeRetryLanding{AheadCount: 1}}},
		mailbox: apptest.NewFakeMailbox(), vault: vault, out: &strings.Builder{},
	}
}

func (h *aHeldStoryAtItsCloseOut) closeOut() (application.NextReport, error) {
	return application.Next{
		Tracker: h.tracker, Vault: h.vault, Worktrees: h.lands, Landing: h.lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: h.mailbox,
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  h.out, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
}

func TestAStoryHeldOverItsClaimWhileItsSessionRanIsNotLandedByNext(t *testing.T) {
	h := aClaimedStoryWithStatus(t, application.StatusHeld)

	report, err := h.closeOut()

	if err == nil || report.Landed || report.Closed {
		t.Fatalf("expected a story held over its claim not landed, got err %v and %+v", err, report)
	}
	if report.Reason != application.ReasonHeldOverClaim {
		t.Errorf("expected the reason %s, got %q", application.ReasonHeldOverClaim, report.Reason)
	}
	if h.lands.merges.Load() != 0 || h.lands.pushes.Load() != 0 {
		t.Errorf("expected nothing merged or pushed, got %d merges and %d pushes", h.lands.merges.Load(), h.lands.pushes.Load())
	}
	if h.lands.takenAway.Load() != 0 {
		t.Errorf("expected the worktree and the branch kept, got %d taken away", h.lands.takenAway.Load())
	}
	detail, derr := h.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, derr)
	if !detail.Held() || detail.Assignee == "" {
		t.Errorf("expected the story left held, its claim as it was, got status %q held by %q", detail.Status, detail.Assignee)
	}
	if len(h.vault.ledger) != 0 {
		t.Errorf("expected no ledger line for a story not judged, got %q", h.vault.ledger)
	}
	mail, _ := h.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 {
		t.Fatalf("expected one mail to the Mayor, got %+v", mail)
	}
	for _, want := range []string{"held", "mw-x.1", "not landed", "mw release mw-x.1"} {
		if !strings.Contains(strings.ToLower(mail[0].Subject+"\n"+mail[0].Body), strings.ToLower(want)) {
			t.Errorf("expected the mail to say %q, got %+v", want, mail[0])
		}
	}
}

// AC 4: a story that was never held lands as before, and one released lands.
func TestAStoryNeverHeldLandsAndOneReleasedLands(t *testing.T) {
	for name, status := range map[string]string{"never held": "", "released": application.StatusOpen} {
		h := aClaimedStoryWithStatus(t, application.StatusHeld)
		if status == "" {
			h = aClaimedStoryWithStatus(t, "")
		} else {
			mustDo(t, h.tracker.SetStatus("mw-x.1", status))
		}
		report, err := h.closeOut()
		if err != nil || !report.Landed {
			t.Errorf("%s: expected the story landed, got err %v and %+v", name, err, report)
		}
		if h.lands.merges.Load() == 0 {
			t.Errorf("%s: expected the branch merged", name)
		}
	}
}

// A held story with no claim was given back held by mw itself (a stub comment, a
// hand-back): the Mayor who runs mw next on it lands it by his own hand.
func TestAHeldStoryWithNoClaimIsNotTakenForOneHeldOverItsClaim(t *testing.T) {
	h := aClaimedStoryWithStatus(t, "")
	mustDo(t, h.tracker.HoldClaimHeldBy(context.Background(), "mw-x.1", "", time.Time{}))
	detail, err := h.tracker.ShowStory(context.Background(), "mw-x.1")
	mustDo(t, err)
	if !detail.Held() || detail.Assignee != "" {
		t.Fatalf("expected a story held with its claim given back, got status %q held by %q", detail.Status, detail.Assignee)
	}
	report, err := h.closeOut()
	if report.Reason == application.ReasonHeldOverClaim {
		t.Errorf("expected a held story with no claim not refused as held over its claim, got err %v", err)
	}
}
