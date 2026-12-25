package application

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-svhwiaj.35: mw next's own push asks its epic branch again after its gate.

// aLandingGainingAStep merges as a fast-forward, and counts a step the branch
// lacks once the rig has fetched.
type aLandingGainingAStep struct {
	Landing
	Worktrees
	fetched bool
	pushes  int
}

func (l *aLandingGainingAStep) Merge(context.Context, string, string) (Landed, error) {
	return Landed{Commit: "merged", FastForward: true}, nil
}

func (l *aLandingGainingAStep) Fetch(context.Context, string) error {
	l.fetched = true
	return nil
}

func (l *aLandingGainingAStep) RefHead(context.Context, string, string) (string, error) {
	return "abc123", nil
}

func (l *aLandingGainingAStep) Ahead(context.Context, string, string, string) (int, error) {
	if l.fetched {
		return 1, nil
	}
	return 0, nil
}

func (l *aLandingGainingAStep) Push(context.Context, string, string, string) error {
	l.pushes++
	return nil
}

func TestMwNextDoesNotPushAnEpicLandingThatGainedAStepDuringTheGate(t *testing.T) {
	landing := &aLandingGainingAStep{}
	c := &closeOut{
		id: "mw-x.9", branch: "mw/mw-x.9", target: "main", rigDir: "/rig",
		path:   domain.Path{Rig: "millwright", Branch: "main"},
		detail: StoryDetail{EpicID: "mw-x", Labels: []string{domain.EpicLandingLabel}},
	}
	_, err := (Next{Landing: landing, Worktrees: landing}).push(context.Background(), c, &NextReport{}, "/landing", VersionBump{}, domain.MergeRules{})
	if err == nil || !strings.Contains(err.Error(), "origin/epic/mw-x has 1 commit that mw/mw-x.9 lacks") {
		t.Fatalf("expected the push refused for the step it lacks, got %v", err)
	}
	if landing.pushes != 0 {
		t.Errorf("expected nothing pushed, got %d pushes", landing.pushes)
	}
}
