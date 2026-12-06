package application_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1890: the trial run of a batch rig's story on the target merged in
// merges by the rig's rules, as the batch does, not by plain Merge.

// aBatchRigThatListsGenTxt is the file of a rig that lands in batches and lists
// gen.txt as regenerated.
type aBatchRigThatListsGenTxt struct{}

func (aBatchRigThatListsGenTxt) EpicRequirements(context.Context, string) (domain.EpicRequirements, error) {
	return domain.EpicRequirements{
		Landing:          domain.LandingSettings{Mode: domain.LandingBatch},
		RegeneratedFiles: []domain.RegeneratedFiles{{Paths: []string{"gen.txt"}, Run: "make gen"}},
	}, nil
}

// aLandingThatConflictsOnGenTxt makes a merge by plain Merge fail on gen.txt,
// and one by the rig's rules (MergeRuled) go through, as the real landing does
// for a file the rig lists as regenerated.
type aLandingThatConflictsOnGenTxt struct {
	aMergeCountingLanding
	ruled []domain.MergeRules
}

func (l *aLandingThatConflictsOnGenTxt) Merge(context.Context, string, string) (application.Landed, error) {
	l.merged++
	return application.Landed{}, &application.MergeConflict{Files: []string{"gen.txt"}, Said: application.ErrMergeConflict.Error() + ": CONFLICT (content): gen.txt"}
}

func (l *aLandingThatConflictsOnGenTxt) MergeRuled(_ context.Context, _, _ string, rules domain.MergeRules) (application.Landed, error) {
	l.ruled = append(l.ruled, rules)
	return application.Landed{Commit: "0123456789abcdef", Before: "fedcba9876543210"}, nil
}

func TestABatchRunOnTheMergeSettlesARegeneratedFile(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingThatConflictsOnGenTxt{aMergeCountingLanding: aMergeCountingLanding{aMovedTargetLanding: aMovedTargetLanding{fakeRetryLanding{AheadCount: 1, BehindCount: 3}}}}
	checks := &scriptedChecks{passes: []bool{false, true}}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: aBatchRigThatListsGenTxt{},
		Checks: checks, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"lampas": "/rigs/lampas"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if err != nil || !report.Queued {
		t.Fatalf("expected the story queued after a trial run on the merged code, got err %v and %+v", err, report)
	}
	if len(lands.ruled) != 1 || len(lands.ruled[0].Regenerated) != 1 {
		t.Errorf("expected one merge by the rig's rules naming gen.txt, got %+v", lands.ruled)
	}
	if lands.merged != 0 {
		t.Errorf("expected no merge by plain Merge, got %d", lands.merged)
	}
	if checks.runs != 2 {
		t.Errorf("expected the rig's tests run in the worktree and on the merged code, got %d runs", checks.runs)
	}
	if said := strings.Join(report.Notes, "\n"); strings.Contains(said, "could not be merged") {
		t.Errorf("expected no note that the merge could not be made, got %q", said)
	}
}
