package application_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-qqxlwm3.9: the version tags a story's acceptance names were published after
// the batch's first push only. A story the fixer merged once the green part had
// pushed was pushed in a second push, and its tags were not published.

// aTagPublishingFixerLanding is the landing of a fixer that merges mw-e.2, and
// remembers each publication of tags it is asked for.
type aTagPublishingFixerLanding struct {
	aLandingWhoseFixerMerges
	pushedAtPublish []int
	named           [][]string
}

func (l *aTagPublishingFixerLanding) PublishTags(_ context.Context, _, _, _ string, named []string) (application.PublishedTags, error) {
	l.aBranchConflictLanding.mu3.Lock()
	defer l.aBranchConflictLanding.mu3.Unlock()
	l.pushedAtPublish = append(l.pushedAtPublish, l.aBranchConflictLanding.pushed)
	l.named = append(l.named, named)
	var pushed []string
	for _, tag := range named {
		pushed = append(pushed, tag)
	}
	return application.PublishedTags{Pushed: pushed}, nil
}

func TestFixerAfterPushTagsAreThoseOfTheStoryTheFixerMerged(t *testing.T) {
	a := aBatchOf(t, 3, "mw-e.2")
	a.landing.onlyBesideMates("mw-e.2")
	a.report.Queue[0] = application.QueuedStoryWithAcceptance("mw-e.1", "The story mw-e.1", "1. v1.0.0 is tagged.")
	a.report.Queue[1] = application.QueuedStoryWithAcceptance("mw-e.2", "The story mw-e.2", "1. The release v1.1.0 is tagged.")
	a = aQueuedClaim(t, a)
	lands := &aTagPublishingFixerLanding{aLandingWhoseFixerMerges: aLandingWhoseFixerMerges{a.landing, "mw-e.2"}}
	a.land.Next.Landing = lands
	a.checks.passes = []bool{true, true}

	a.run(t)
	if !a.report.Landed || a.report.Fixer != nil {
		t.Fatalf("expected the first batch to land its green part with no fixer, got landed %v, fixer %+v, held %q", a.report.Landed, a.report.Fixer, a.report.Held)
	}
	second := aLaterBatch(a, 596)
	second.run(t)
	r := second.report

	if !r.Landed || r.Held != "" || len(r.SetAside) != 0 || len(r.Merged) != 3 {
		t.Fatalf("expected all three landed, got landed %v, held %q, merged %d, set aside %+v", r.Landed, r.Held, len(r.Merged), r.SetAside)
	}
	// The second batch publishes twice: after the green part's push, and after the fixer's.
	if len(lands.named) != 3 {
		t.Fatalf("expected tags published after each of the three pushes, got %v", lands.named)
	}
	last := lands.named[len(lands.named)-1]
	if !reflect.DeepEqual(last, []string{"v1.1.0"}) {
		t.Errorf("expected v1.1.0, the tag the story the fixer merged names, published after its push, got %v", last)
	}
	if got := lands.pushedAtPublish[len(lands.pushedAtPublish)-1]; got != 3 {
		t.Errorf("expected the tags published after the fixer's push (the third), got after push %d", got)
	}
	if joined := strings.Join(r.Notes, "\n"); !strings.Contains(joined, "pushed tag(s) v1.1.0") {
		t.Errorf("expected a note that v1.1.0 was pushed, got %q", r.Notes)
	}
}
