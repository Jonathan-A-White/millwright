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

const (
	tipBeforeTocFix = "4a316fc9320b4a316fc9320b"
	tipAfterTocFix  = "636e6590246b636e6590246b"
)

// aBranchWhoseTocIsFixed is a story's branch, as a Changes and a Landing both
// see it: one doc with a stale table of contents, and a head that moves to a new
// commit when mw's toc fix commits in the worktree (the branch and the worktree
// are at the same commit, as git has them).
type aBranchWhoseTocIsFixed struct {
	fakeRetryLanding
	head      string
	fixed     bool
	pushedAt  string
	mergedAt  string
	mergedDir string
}

const aStaleTocDoc = "# Title\n\n<!-- toc -->\n\n- [Old](#old)\n\n<!-- /toc -->\n\n## New\n\ntext\n"
const aFreshTocDoc = "# Title\n\n<!-- toc -->\n\n- [New](#new)\n\n<!-- /toc -->\n\n## New\n\ntext\n"

func (b *aBranchWhoseTocIsFixed) ChangedFiles(context.Context, string, string, string) ([]string, error) {
	return []string{"docs/a.md"}, nil
}

func (b *aBranchWhoseTocIsFixed) AddedFiles(context.Context, string, string, string) ([]application.AddedFile, error) {
	return nil, nil
}

func (b *aBranchWhoseTocIsFixed) DiffLines(context.Context, string, string, string, string) ([]application.DiffLine, error) {
	return nil, nil
}

func (b *aBranchWhoseTocIsFixed) ReadBranchFile(context.Context, string, string, string) ([]byte, bool, error) {
	if b.fixed {
		return []byte(aFreshTocDoc), true, nil
	}
	return []byte(aStaleTocDoc), true, nil
}

func (b *aBranchWhoseTocIsFixed) CommitToc(context.Context, string, []string, string) error {
	b.fixed, b.head = true, tipAfterTocFix
	return nil
}

func (b *aBranchWhoseTocIsFixed) RefHead(_ context.Context, _, ref string) (string, error) {
	if strings.HasPrefix(ref, application.DefaultRemote+"/") {
		return "", nil
	}
	return b.head, nil
}

func (b *aBranchWhoseTocIsFixed) Push(_ context.Context, _, _, _ string) error {
	b.pushedAt = b.head
	return nil
}

func (b *aBranchWhoseTocIsFixed) Merge(_ context.Context, dir, _ string) (application.Landed, error) {
	b.mergedAt, b.mergedDir = b.head, dir
	return application.Landed{Commit: "0123456789abcdef", Before: "fedcba9876543210"}, nil
}

func aCloseOutOfABranchWithAStaleToc(t *testing.T, rules application.EpicRules) (application.NextReport, error, *aBranchWhoseTocIsFixed) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	branch := &aBranchWhoseTocIsFixed{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}, head: tipBeforeTocFix}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: branch, Landing: branch, Changes: branch, Rules: rules,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"lampas": "/rigs/lampas"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	return report, err, branch
}

// A close-out whose mw toc fix commits on the branch queues the branch at that
// commit: the worktree's new head is the tip, not what was read before the fix
// (mw-gq6.1927).
func TestATocFixedCloseOutStillQueues(t *testing.T) {
	report, err, branch := aCloseOutOfABranchWithAStaleToc(t, aBatchRigsRules{})

	if err != nil || !report.Queued || report.Reason == application.ReasonGitFailed {
		t.Fatalf("expected the story queued after its table of contents was fixed, got err %v and %+v", err, report)
	}
	if !branch.fixed {
		t.Fatalf("expected the table of contents fixed and committed, got %+v", report)
	}
	if branch.pushedAt != tipAfterTocFix {
		t.Errorf("expected the branch pushed at the toc-fix commit %s, got %q", tipAfterTocFix, branch.pushedAt)
	}
}

// On a rig that lands each story, the merge after a toc fix is of the branch by
// name, so the toc-fix commit lands with it.
func TestAMergedCloseOutAfterATocFixLandsTheTocFixCommit(t *testing.T) {
	report, err, branch := aCloseOutOfABranchWithAStaleToc(t, nil)

	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed after its table of contents was fixed, got err %v and %+v", err, report)
	}
	if branch.mergedAt != tipAfterTocFix {
		t.Errorf("expected the merge to land the toc-fix commit %s, got the branch at %q", tipAfterTocFix, branch.mergedAt)
	}
}
