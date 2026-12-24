package application

import (
	"context"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-svhwiaj.11: the gate of mw next and of a batch runs no [related_tests] line
// for an epic's landing story, and its boot does not tell it of one part.

type relatedCounted struct{ runs int }

func (r *relatedCounted) RunRelated(context.Context, string, string, RelatedSpan) (RelatedRun, error) {
	r.runs++
	return RelatedRun{Ran: true, Checked: Checked{Command: "related", Passed: true}}, nil
}

type wholeCounted struct{ runs int }

func (w *wholeCounted) Run(context.Context, string, string) (Checked, error) {
	w.runs++
	return Checked{Command: "whole", Passed: true}, nil
}

func TestTheGateOfAnEpicLandingRunsNoRelatedTestsLine(t *testing.T) {
	landing := BatchStory{ID: "mw-x.9", path: domain.Path{Rig: "millwright", Branch: "main"}, detail: StoryDetail{Labels: []string{domain.EpicLandingLabel}}}
	other := BatchStory{ID: "mw-y.1", path: domain.Path{Rig: "millwright", Branch: "main"}}
	batch := func(stories ...BatchStory) *closeOut {
		return BatchLand{}.batchCloseOut(&BatchReport{Rig: "millwright", Target: "main", Merged: stories}, "/rig")
	}
	for name, tc := range map[string]struct {
		c     *closeOut
		whole bool
	}{
		"a story of no label":                 {c: &closeOut{path: other.path, target: "main"}},
		"the epic's landing story":            {c: &closeOut{path: landing.path, target: "main", detail: landing.detail}, whole: true},
		"a batch of others":                   {c: batch(other)},
		"a batch that holds the epic landing": {c: batch(other, landing), whole: true},
	} {
		related, whole := &relatedCounted{}, &wholeCounted{}
		if _, err := (Next{RelatedChecks: related, Checks: whole}).timedChecks(context.Background(), tc.c, &NextReport{}, "/wt", RelatedSpan{Base: "origin/main"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ran := whole.runs == 1 && related.runs == 0; ran != tc.whole {
			t.Errorf("%s: the whole tests ran %d times and the related line %d times", name, whole.runs, related.runs)
		}
	}
}

func TestAnEpicLandingIsOneLabelledStoryOnNoEpicBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		labels []string
		target string
		want   bool
	}{
		"labelled, on main":   {labels: []string{"demo", "epic-landing"}, target: "main", want: true},
		"no label":            {labels: []string{"demo"}, target: "main"},
		"labelled, on a step": {labels: []string{"epic-landing"}, target: "epic/mw-x"},
	} {
		if got := domain.IsEpicLanding(tc.labels, tc.target); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
