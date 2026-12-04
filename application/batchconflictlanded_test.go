package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.1833: spell-forge batch 66 set mw-g2cslw4.34 aside for conflicts with
// batch mates that landed, and kept it queued for one more batch; its conflict
// was now with main itself, so the next batch was sure to set it aside again.
// A story set aside for a conflict is tried on the main its batch landed: still
// in conflict, it is handed back to a Builder at once; merging clean, it stays
// queued.

// newMainDir is where the fake cuts a landing at the commit the batch landed.
const newMainDir = "/rigs/millwright/.landing-newmain"

// aLandingWithANewMain opens a landing of its own at the batch's commit, where
// the branches in stillConflict conflict in the files a real merge names.
type aLandingWithANewMain struct {
	aConflictInFiles
	commit        string
	stillConflict map[string]bool
	opened        []string
	closed        []string
}

func (l *aLandingWithANewMain) OpenLanding(ctx context.Context, rig, base string) (string, error) {
	if base == l.commit {
		l.opened = append(l.opened, base)
		return newMainDir, nil
	}
	return l.aConflictInFiles.OpenLanding(ctx, rig, base)
}

func (l *aLandingWithANewMain) CloseLanding(ctx context.Context, rig, dir string) error {
	if dir == newMainDir {
		l.closed = append(l.closed, dir)
		return nil
	}
	return l.aConflictInFiles.CloseLanding(ctx, rig, dir)
}

func (l *aLandingWithANewMain) Merge(ctx context.Context, dir, branch string) (application.Landed, error) {
	if dir != newMainDir {
		return l.aConflictInFiles.Merge(ctx, dir, branch)
	}
	if l.stillConflict[branch] {
		return application.Landed{}, &application.MergeConflict{
			Files: []string{"docs/testing.md", "playwright.config.ts"},
			Said:  "merging " + branch + ": CONFLICT (content): Merge conflict in docs/testing.md\nCONFLICT (content): Merge conflict in playwright.config.ts",
		}
	}
	return application.Landed{Commit: "trial-" + branch}, nil
}

// aBatchThatSetsTwoAsideBesideItsMates is a batch of four in which mw-e.3 and
// mw-e.4 conflict with their batch mates only, and mw-e.4 conflicts with the
// main the batch lands as well.
func aBatchThatSetsTwoAsideBesideItsMates(t *testing.T) (aSetAsideBatch, *aLandingWithANewMain) {
	t.Helper()
	a := aBatchOf(t, 4, "mw-e.3", "mw-e.4")
	a.landing.onlyBesideMates("mw-e.3")
	a.landing.onlyBesideMates("mw-e.4")
	a = aQueuedClaim(t, a)
	l := &aLandingWithANewMain{
		aConflictInFiles: aConflictInFiles{a.landing},
		commit:           "batchcommit1",
		stillConflict:    map[string]bool{"origin/mw/mw-e.4": true},
	}
	a.land.Next.Landing = l
	return a, l
}

func TestAStorySetAsideForAConflictThatStillConflictsWithTheMainTheBatchLandedIsHandedBackAtOnce(t *testing.T) {
	a, l := aBatchThatSetsTwoAsideBesideItsMates(t)
	a.run(t)

	if !a.report.Landed || len(a.report.Merged) != 2 {
		t.Fatalf("expected the other two landed, got landed %v, merged %d, held %q", a.report.Landed, len(a.report.Merged), a.report.Held)
	}
	if len(l.opened) != 2 || l.opened[0] != a.report.Commit {
		t.Errorf("expected a landing cut at the batch's commit %q for each story set aside, got %v", a.report.Commit, l.opened)
	}
	if len(l.closed) != len(l.opened) {
		t.Errorf("expected each landing cut at the batch's commit taken away, opened %v, closed %v", l.opened, l.closed)
	}
	handedBack(t, a, "mw-e.4", "docs/testing.md", "playwright.config.ts", "batchcommit1", "rebase")
	notSaidToStayQueued(t, a, "mw-e.4")
	var back bool
	for _, s := range a.report.SetAside {
		if s.ID == "mw-e.4" {
			back = s.HandedBack
		}
	}
	if !back {
		t.Errorf("expected mw-e.4 handed back in the report, got %+v", a.report.SetAside)
	}
	if got := a.tracker.Metadata("mw-e.4")[application.BatchConflictsField]; got != "1" {
		t.Errorf("expected the set-aside still counted on the story, got %q", got)
	}
}

func TestAStorySetAsideForAConflictThatMergesOntoTheMainTheBatchLandedStaysQueued(t *testing.T) {
	a, _ := aBatchThatSetsTwoAsideBesideItsMates(t)
	a.run(t)

	if got := a.tracker.State("mw-e.3", application.RunState); got != application.RunQueued {
		t.Errorf("expected mw-e.3, which merges onto the new main, left queued, got run=%q", got)
	}
	detail, _ := a.tracker.ShowStory(context.Background(), "mw-e.3")
	if detail.Assignee == "" {
		t.Errorf("expected the claim on mw-e.3 kept")
	}
	comments := strings.Join(a.tracker.Comments("mw-e.3"), "\n---\n")
	for _, want := range []string{"Set aside by batch 595 of millwright", "stays queued; if the next batch sets it aside for a conflict too, it is handed back to a Builder"} {
		if !strings.Contains(comments, want) {
			t.Errorf("expected the note on mw-e.3 to say %q, got:\n%s", want, comments)
		}
	}
}
