package application_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1967: the merged result a close-out tests holds the generated docs the
// rig's rules regenerate in the merge, so a doc the branch changed that main's
// change made stale is not what the tests run on.

// aLandingThatRegeneratesTheDoc opens its landing worktree in a real directory
// and, merging by the rig's rules, writes the regenerated doc there as the real
// landing does for a doc only the branch changed.
type aLandingThatRegeneratesTheDoc struct {
	aMovedTargetLanding
	dir string
}

func (l *aLandingThatRegeneratesTheDoc) OpenLanding(context.Context, string, string) (string, error) {
	return l.dir, nil
}

func (l *aLandingThatRegeneratesTheDoc) CloseLanding(context.Context, string, string) error {
	return nil
}

func (l *aLandingThatRegeneratesTheDoc) MergeRuled(_ context.Context, dir, _ string, rules domain.MergeRules) (application.Landed, error) {
	if len(rules.Regenerated) != 1 {
		return application.Landed{}, &application.MergeConflict{Files: []string{"docs/gen.txt"}, Said: "the rig's rules were not given"}
	}
	if err := os.WriteFile(filepath.Join(dir, "docs-gen.txt"), []byte("regenerated\n"), 0o644); err != nil {
		return application.Landed{}, err
	}
	return application.Landed{Commit: "0123456789abcdef", Before: "fedcba9876543210",
		Regenerated: []application.Regeneration{{Path: "docs/gen.txt", Run: rules.Regenerated[0].Run}}}, nil
}

// aChecksOfTheDoc fails in the story's worktree, which holds no regenerated doc, and in a
// directory passes only when the doc there is the regenerated one.
type aChecksOfTheDoc struct {
	saw []string
}

func (c *aChecksOfTheDoc) Run(_ context.Context, _, dir string) (application.Checked, error) {
	text, _ := os.ReadFile(filepath.Join(dir, "docs-gen.txt"))
	c.saw = append(c.saw, strings.TrimSpace(string(text)))
	return application.Checked{Command: "make test", Passed: strings.TrimSpace(string(text)) == "regenerated", Output: "run\n"}, nil
}

func TestTheMergedTreeTheCloseOutTestsHoldsTheDocTheMergeRegenerated(t *testing.T) {
	landing := t.TempDir()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingThatRegeneratesTheDoc{aMovedTargetLanding: aMovedTargetLanding{fakeRetryLanding{AheadCount: 1, BehindCount: 3}}, dir: landing}
	checks := &aChecksOfTheDoc{}
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: aBatchRigThatListsGenTxt{},
		Checks: checks, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"lampas": "/rigs/lampas"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), "mw-x.1")

	if err != nil || !report.Queued {
		t.Fatalf("expected the story queued, its merged tree tested on the regenerated doc, got err %v and %+v (the runs saw %q)", err, report, checks.saw)
	}
	if len(checks.saw) != 2 || checks.saw[0] != "" || checks.saw[1] != "regenerated" {
		t.Errorf("expected the worktree's stale doc (no regenerated doc there) to fail and the merged tree's regenerated doc to be tested, got %q", checks.saw)
	}
}
