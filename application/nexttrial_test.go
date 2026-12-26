package application_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2249: a close-out tries the merge before the rig's gate.

// aLandingWhoseTrialCannotBeMade fails its first merge, which is the trial's, for
// a reason that is not a conflict, and merges after that.
type aLandingWhoseTrialCannotBeMade struct {
	fakeRetryLanding
	merges int
}

func (*aLandingWhoseTrialCannotBeMade) OpenTrialMerge(context.Context, string, string) (string, error) {
	return "/trial", nil
}

func (l *aLandingWhoseTrialCannotBeMade) Merge(context.Context, string, string) (application.Landed, error) {
	if l.merges++; l.merges == 1 {
		return application.Landed{}, errors.New("git merge: fatal: unable to write new index file")
	}
	return application.Landed{Commit: "0123456789abcdef"}, nil
}

func TestATrialMergeThatCannotBeMadeLeavesTheGateToRun(t *testing.T) {
	lands := &aLandingWhoseTrialCannotBeMade{fakeRetryLanding: fakeRetryLanding{AheadCount: 1, BehindCount: 1}}
	checks := &scriptedChecks{passes: []bool{true}}
	report, err := aCloseOutOn("desktop", "mw-x.5", aSlot{}, application.CrossSlot{}, lands, checks).Run(context.Background(), "mw-x.5")

	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed, got %v and %+v", err, report)
	}
	if checks.runs == 0 {
		t.Error("expected the rig's tests to have run")
	}
	if notes := strings.Join(report.Notes, "\n"); !strings.Contains(notes, "could not be tried against main") || !strings.Contains(notes, "unable to write new index file") {
		t.Errorf("expected a note that the trial merge could not be made, got %q", notes)
	}
}

// aRigWithAConflict is a rig checked out from a bare origin, whose story's
// branch, worked in a worktree of its own, conflicts with what main has since.
type aRigWithAConflict struct {
	origin, rigDir, worktree, branch string
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-m", text)
}

func newRigWithAConflict(t *testing.T) aRigWithAConflict {
	t.Helper()
	root := t.TempDir()
	r := aRigWithAConflict{
		origin:   filepath.Join(root, "origin.git"),
		rigDir:   filepath.Join(root, "millwright"),
		worktree: filepath.Join(root, "story"),
		branch:   application.StoryBranch("mw-x.9"),
	}
	other := filepath.Join(root, "other")
	gitIn(t, root, "init", "--bare", "-b", "main", r.origin)
	gitIn(t, root, "clone", r.origin, other)
	commitFile(t, other, "first")
	gitIn(t, other, "push", "origin", "HEAD:main")
	gitIn(t, root, "clone", r.origin, r.rigDir)
	gitIn(t, r.rigDir, "config", "user.name", "t")
	gitIn(t, r.rigDir, "config", "user.email", "t@t")
	gitIn(t, r.rigDir, "worktree", "add", "-b", r.branch, r.worktree, "main")
	commitFile(t, r.worktree, "the story's")
	commitFile(t, other, "the other host's")
	gitIn(t, other, "push", "origin", "HEAD:main")
	// The close-out fetches before it tries the merge.
	gitIn(t, r.rigDir, "fetch", "origin")
	return r
}

// state is everything the trial is to leave as it was: the origin's refs, the
// rig's branches, the story's worktree and the worktrees the rig has.
func (r aRigWithAConflict) state(t *testing.T) string {
	t.Helper()
	landings, err := filepath.Glob(filepath.Join(filepath.Dir(r.rigDir), application.LandingPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join([]string{
		gitIn(t, r.origin, "show-ref"),
		gitIn(t, r.rigDir, "show-ref", "--heads"),
		gitIn(t, r.worktree, "rev-parse", "HEAD"),
		gitIn(t, r.worktree, "status", "--porcelain"),
		gitIn(t, r.rigDir, "worktree", "list"),
		strings.Join(landings, " "),
	}, "\n--\n")
}

// The real landing calls any merge git would not make a conflict: one that
// names no file, as of two histories with nothing in common, is none, and the
// close-out goes on to the gate.
func TestAMergeGitRefusesForAnotherReasonIsNoConflict(t *testing.T) {
	r := newRigWithAConflict(t)
	gitIn(t, r.worktree, "checkout", "--orphan", "unrelated")
	gitIn(t, r.worktree, "commit", "-m", "a history of its own")
	real := rig.New()

	conflict, notes := application.Next{Landing: real, Worktrees: real}.TryTheMergeForTest(context.Background(), r.rigDir, "unrelated", "main")

	if conflict != nil {
		t.Errorf("expected no conflict, got %v", conflict)
	}
	if said := strings.Join(notes, "\n"); !strings.Contains(said, "could not be tried against main") || !strings.Contains(said, "unrelated histories") {
		t.Errorf("expected a note saying why the trial could not be made, got %q", said)
	}
}

// aLandingCancelledAtItsMerge is the real landing, whose caller stops it before
// or after its merge.
type aLandingCancelledAtItsMerge struct {
	*rig.Worktrees
	cancel context.CancelFunc
	before bool
}

func (l aLandingCancelledAtItsMerge) Merge(ctx context.Context, dir, branch string) (application.Landed, error) {
	if l.before {
		l.cancel()
		return l.Worktrees.Merge(ctx, dir, branch)
	}
	landed, err := l.Worktrees.Merge(ctx, dir, branch)
	l.cancel()
	return landed, err
}

func TestTheTrialMergeLeavesEverythingAsItWas(t *testing.T) {
	for name, stopped := range map[string]struct{ cancelled, before bool }{
		"a conflict":                {},
		"stopped before git merged": {cancelled: true, before: true},
		"stopped after git merged":  {cancelled: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := newRigWithAConflict(t)
			real := rig.New()
			var lands application.Landing = real
			if stopped.cancelled {
				lands = aLandingCancelledAtItsMerge{Worktrees: real, cancel: cancel, before: stopped.before}
			}
			before := r.state(t)

			conflict, notes := application.Next{Landing: lands, Worktrees: real}.TryTheMergeForTest(ctx, r.rigDir, r.branch, "main")

			if stopped.cancelled {
				if conflict != nil {
					t.Errorf("a trial that was stopped is no conflict, got %v", conflict)
				}
			} else if !application.Conflicted(conflict) || strings.Join(application.ConflictFiles(conflict), ",") != "a.txt" {
				t.Errorf("expected a conflict in a.txt, got %v (notes %q)", conflict, notes)
			}
			if after := r.state(t); after != before {
				t.Errorf("expected everything as it was:\n%s\nnow:\n%s", before, after)
			}
		})
	}
}
