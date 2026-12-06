package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1889: batch 892 of lampas read the rig's file as it began, before the
// entry for docs/lxx-align/eze.txt had reached the host, and handed mw-u2w5klk.227
// back "in conflict with main, not the batch" on a file the rig lists as regenerated
// by the time the batch ended. A story handed back at once for a conflict is tried
// again by the rig's file as it is read then, and stays queued when that settles it.

const generatedFile = "docs/lxx-align/eze.txt"

// aLandingThatNeedsTheEntry merges every branch, but the one named conflicts in
// generatedFile unless the rules it is handed list it as regenerated, as the real
// landing does (CONFLICT (not settled)). The rig's file gains the entry when the
// batch pushes, as the vault does while the batch's gate runs.
type aLandingThatNeedsTheEntry struct {
	*aBranchConflictLanding
	branch string
	rules  *apptest.FakeEpicRules
	entry  domain.EpicRequirements
	seen   []domain.MergeRules
}

func (l *aLandingThatNeedsTheEntry) merge(branch string, rules domain.MergeRules) (application.Landed, error) {
	l.seen = append(l.seen, rules)
	if branch == l.branch {
		for _, entry := range rules.Regenerated {
			if entry.Matches(generatedFile) {
				return application.Landed{Commit: "merge-" + branch, Regenerated: []application.Regeneration{{Path: generatedFile, Run: entry.Run}}}, nil
			}
		}
		return application.Landed{}, &application.MergeConflict{Files: []string{generatedFile},
			Said: application.ErrMergeConflict.Error() + ": CONFLICT (content): Merge conflict in " + generatedFile +
				"\nCONFLICT (not settled): " + generatedFile + " is in conflict and the rig does not list it to be merged by union or regenerated"}
	}
	return application.Landed{Commit: "merge-" + branch}, nil
}

func (l *aLandingThatNeedsTheEntry) Merge(_ context.Context, _, branch string) (application.Landed, error) {
	return l.merge(branch, domain.MergeRules{})
}

func (l *aLandingThatNeedsTheEntry) MergeUnion(_ context.Context, _, branch string, union []string) (application.Landed, error) {
	return l.merge(branch, domain.MergeRules{Union: union})
}

func (l *aLandingThatNeedsTheEntry) MergeRuled(_ context.Context, _, branch string, rules domain.MergeRules) (application.Landed, error) {
	return l.merge(branch, rules)
}

func (l *aLandingThatNeedsTheEntry) Push(ctx context.Context, dir, remote, branch string) error {
	l.rules.Require("millwright", l.entry)
	return l.aBranchConflictLanding.Push(ctx, dir, remote, branch)
}

func aBatchWhoseRigFileGainsTheEntryWhileItRuns(t *testing.T) (aSetAsideBatch, *aLandingThatNeedsTheEntry) {
	t.Helper()
	a := aQueuedClaim(t, aBatchOf(t, 2))
	rules := apptest.NewFakeEpicRules()
	landing := &aLandingThatNeedsTheEntry{aBranchConflictLanding: a.landing, branch: "origin/mw/mw-e.2", rules: rules,
		entry: domain.EpicRequirements{RegeneratedFiles: []domain.RegeneratedFiles{{Paths: []string{generatedFile}, Run: "npm run gen"}}}}
	a.land.Next.Landing = landing
	a.land.Next.Rules = rules
	return a, landing
}

func TestAStoryHandedBackForAFileTheRigListedAfterTheBatchReadItsFileStaysQueued(t *testing.T) {
	a, landing := aBatchWhoseRigFileGainsTheEntryWhileItRuns(t)

	a.land.LandTheBatchUnderAndHandBack(context.Background(), "/rigs/millwright/.landing-595", domain.EpicRequirements{}, a.report)

	r := a.report
	if !r.Landed || len(r.Merged) != 1 || len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Fatalf("expected mw-e.1 landed and mw-e.2 set aside, got landed %v, merged %+v, set aside %+v", r.Landed, r.Merged, r.SetAside)
	}
	if got := a.tracker.State("mw-e.2", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.2 left queued for the next batch, which merges it by the rig's entry, got run=%q", got)
	}
	if r.SetAside[0].HandedBack || r.SetAside[0].ConflictsWithTarget {
		t.Errorf("expected mw-e.2 not handed back as conflicting with main, got %+v", r.SetAside[0])
	}
	for _, said := range append(a.tracker.Comments("mw-e.2"), r.SetAside[0].Why) {
		if strings.Contains(said, "no later batch could merge it") || strings.Contains(said, "Handed back by") {
			t.Errorf("expected no hand-back said of mw-e.2, got %q", said)
		}
	}
	if notes := strings.Join(r.Notes, "\n"); !strings.Contains(notes, "mw-e.2") || !strings.Contains(notes, "lists") {
		t.Errorf("expected a note saying the rig's file lists what it did not when the batch read it, got %q", r.Notes)
	}
	// The trial that settled it was made by the rules read at the hand-back.
	last := landing.seen[len(landing.seen)-1]
	if len(last.Regenerated) != 1 {
		t.Errorf("expected the last merge tried by the entry the rig's file now lists, got %s", fmt.Sprint(landing.seen))
	}
}

// A rig whose file did not change is as before: the story is handed back at once.
func TestAStoryThatConflictsWithMainByAnUnchangedRigFileIsStillHandedBackAtOnce(t *testing.T) {
	a, landing := aBatchWhoseRigFileGainsTheEntryWhileItRuns(t)
	landing.entry = domain.EpicRequirements{}

	a.land.LandTheBatchUnderAndHandBack(context.Background(), "/rigs/millwright/.landing-595", domain.EpicRequirements{}, a.report)

	handedBack(t, a, "mw-e.2", withMain, generatedFile)
}
