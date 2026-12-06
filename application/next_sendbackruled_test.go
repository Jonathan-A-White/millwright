package application_test

import (
	"context"
	"io"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
)

// mw-gq6.1891: the send-back for failing merged tests merges the target into
// the story's worktree by the rig's rules, as the landing does, not by plain
// Merge.

// aRigThatListsGenTxt is the file of a rig that lists gen.txt as regenerated.
type aRigThatListsGenTxt struct{}

func (aRigThatListsGenTxt) EpicRequirements(context.Context, string) (domain.EpicRequirements, error) {
	return domain.EpicRequirements{
		RegeneratedFiles: []domain.RegeneratedFiles{{Paths: []string{"gen.txt"}, Run: "make gen"}},
	}, nil
}

// aLandingWhoseGenTxtOnlyMergesRuled fails a merge by plain Merge on gen.txt and
// makes one by the rig's rules (MergeRuled) go through, as the real landing does.
type aLandingWhoseGenTxtOnlyMergesRuled struct {
	fakeRetryLanding
	plain int
	ruled []domain.MergeRules
}

func (l *aLandingWhoseGenTxtOnlyMergesRuled) Merge(context.Context, string, string) (application.Landed, error) {
	l.plain++
	return application.Landed{}, &application.MergeConflict{Files: []string{"gen.txt"}, Said: application.ErrMergeConflict.Error() + ": CONFLICT (content): gen.txt"}
}

func (l *aLandingWhoseGenTxtOnlyMergesRuled) MergeRuled(_ context.Context, _, _ string, rules domain.MergeRules) (application.Landed, error) {
	l.ruled = append(l.ruled, rules)
	return application.Landed{Commit: "0123456789abcdef"}, nil
}

func TestASendBackMergesByTheRigsRules(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-gq6", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.9", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-gq6.9/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingWhoseGenTxtOnlyMergesRuled{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	runner := apptest.NewFakeRunner()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: aRigThatListsGenTxt{},
		Checks: &scriptedChecks{passes: []bool{true, false}}, Slot: aSlot{},
		Runner: runner, Mailbox: apptest.NewFakeMailbox(),
		Boot: application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: "laptop"},
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-gq6.9")

	if err != nil || report.SentBack == "" || report.Reason != application.ReasonMergedTestsFail {
		t.Fatalf("expected the story sent back to fix the merged tests, got err %v and %+v", err, report)
	}
	if lands.plain != 0 {
		t.Errorf("expected no merge by plain Merge, got %d", lands.plain)
	}
	if len(lands.ruled) != 2 || len(lands.ruled[1].Regenerated) != 1 {
		t.Errorf("expected the landing and the send-back both merged by the rig's rules naming gen.txt, got %+v", lands.ruled)
	}
}
