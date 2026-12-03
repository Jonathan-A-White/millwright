package application_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1826: lampas batch 833 merged two stories, set a third aside on a
// conflict, wrote its Version commit with the first two's What's new lines, and
// went red; the fixer then merged the third, whose line was written nowhere.

// aFixerMergingLanding is a landing whose batch HEAD moves on when the fixer has
// been started, holds every branch from then on (the fixer merged what was set
// aside), and records each version bump it is asked for.
type aFixerMergingLanding struct {
	*aBranchConflictLanding
	started func() bool
	mu4     sync.Mutex
	bumps   []application.VersionBump
}

func (l *aFixerMergingLanding) RefHead(ctx context.Context, dir, ref string) (string, error) {
	if ref == "HEAD" && l.started() {
		return "fixercommit", nil
	}
	return l.aBranchConflictLanding.RefHead(ctx, dir, ref)
}

func (l *aFixerMergingLanding) Ahead(ctx context.Context, rigDir, branch, base string) (int, error) {
	if base == "fixercommit" {
		return 0, nil
	}
	return l.aBranchConflictLanding.Ahead(ctx, rigDir, branch, base)
}

func (l *aFixerMergingLanding) BumpVersion(_ context.Context, _ string, bump application.VersionBump) (application.Bumped, error) {
	l.mu4.Lock()
	defer l.mu4.Unlock()
	l.bumps = append(l.bumps, bump)
	if bump.NoRaise {
		return application.Bumped{Commit: "notecommit"}, nil
	}
	return application.Bumped{Version: "0.7.492", Commit: "versioncommit"}, nil
}

func TestAStoryTheFixerMergesAfterItWasSetAsideGetsItsWhatsNewLineUnderTheBatchsVersion(t *testing.T) {
	a := aBatchOf(t, 2, "mw-e.2")
	landing := &aFixerMergingLanding{aBranchConflictLanding: a.landing, started: func() bool { return len(a.runner.Started()) > 0 }}
	a.land.Next.Landing = landing
	a.checks.passes = []bool{false, true} // red as merged, green after the fixer
	ctx := context.Background()
	if err := a.tracker.CommentOnStory(ctx, "mw-e.1", "What's new: New: The first thing works."); err != nil {
		t.Fatal(err)
	}
	if err := a.tracker.CommentOnStory(ctx, "mw-e.2", "What's new: Fixed: The second thing is set out as its neighbours are."); err != nil {
		t.Fatal(err)
	}
	aQueuedInTheTracker(t, a)
	rules := domain.EpicRequirements{VersionFiles: []string{"package.json"}, ChangelogFiles: []string{"CHANGELOG.md", "public/changelog.json"}}

	a.land.LandTheBatchUnder(ctx, "/rigs/millwright/.landing-595", rules, a.report)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the batch landed after its fixer, got landed %v, held %q", r.Landed, r.Held)
	}
	if r.Fixer == nil || len(r.Fixer.Merged) != 1 || r.Fixer.Merged[0] != "mw-e.2" {
		t.Fatalf("expected the fixer to have merged mw-e.2, got %+v", r.Fixer)
	}
	written := map[string]string{}
	raised := 0
	for _, bump := range landing.bumps {
		if !bump.NoRaise {
			raised++
		}
		for _, entry := range bump.Notes() {
			written[entry.Story] = entry.Text
		}
	}
	if raised != 1 {
		t.Errorf("expected the version raised once for the batch, got %d raises", raised)
	}
	if got := written["mw-e.1"]; !strings.Contains(got, "first thing") {
		t.Errorf("expected the What's new line of mw-e.1 written, got %q", got)
	}
	if got := written["mw-e.2"]; !strings.Contains(got, "second thing") {
		t.Errorf("expected the What's new line of mw-e.2, merged by the fixer, written under the batch's version, got %q (bumps %+v)", got, landing.bumps)
	}
}
