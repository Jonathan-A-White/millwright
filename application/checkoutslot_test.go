package application_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2168: a landing fast-forwarded ~/postern under another story's
// after-landing run, which then built and tested a mix of two versions.

// behindRig is a checkout of a rig one commit behind its origin's main.
type behindRig struct {
	dir, old, landed string
}

func slotGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newBehindRig(t *testing.T) behindRig {
	t.Helper()
	root := t.TempDir()
	origin, dir := filepath.Join(root, "origin"), filepath.Join(root, "postern")
	slotGit(t, root, "init", "-q", "-b", "main", origin)
	slotGit(t, origin, "commit", "-q", "--allow-empty", "-m", "version 0.8.170")
	slotGit(t, root, "clone", "-q", origin, dir)
	r := behindRig{dir: dir, old: slotGit(t, dir, "rev-parse", "HEAD")}
	if err := os.WriteFile(filepath.Join(origin, "package.json"), []byte("0.8.171\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	slotGit(t, origin, "add", "package.json")
	slotGit(t, origin, "commit", "-q", "-m", "version 0.8.171")
	r.landed = slotGit(t, origin, "rev-parse", "HEAD")
	slotGit(t, dir, "fetch", "-q")
	return r
}

func (r behindRig) head(t *testing.T) string { return slotGit(t, r.dir, "rev-parse", "HEAD") }

// headAtRun is an after-landing command that keeps the commit its checkout held
// when it began.
type headAtRun struct {
	t   *testing.T
	ran []string
}

func (h *headAtRun) Command(string) string { return "npm run shots:latest" }

func (h *headAtRun) Run(_ context.Context, _, dir string) (application.Ran, error) {
	h.ran = append(h.ran, slotGit(h.t, dir, "rev-parse", "HEAD"))
	return application.Ran{Command: "npm run shots:latest"}, nil
}

func afterLandingSlots() *rig.Slots {
	return rig.NewSlots(rig.WithSlotSuffix(rig.AfterLandingSlotSuffix), rig.WithSlotPoll(5*time.Millisecond))
}

func slotLanding(after application.AfterLanding) application.Next {
	return application.Next{Landing: rig.New(), DeploySlot: afterLandingSlots(), AfterLanding: after, Host: "laptop"}
}

func TestALandingLeavesACheckoutItsAfterLandingRunHolds(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	holding, err := afterLandingSlots().Take(ctx, r.dir, "another story's after-landing run")
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Release(ctx)
	report := &application.NextReport{Landed: true}

	slotLanding(&headAtRun{t: t}).AdvanceRigForTest(ctx, "postern", r.dir, "main", r.landed, report)

	if at := r.head(t); at != r.old {
		t.Fatalf("expected the checkout left at %s under the running after-landing run, it is at %s", r.old, at)
	}
	want := "left at " + r.old[:7] + ": its after-landing run holds it"
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, want) {
		t.Errorf("expected the report to say %q, got %q", want, said)
	}
}

func TestTheNextHolderOfTheSlotFastForwardsBeforeItsFirstStep(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	holding, err := afterLandingSlots().Take(ctx, r.dir, "another story's after-landing run")
	if err != nil {
		t.Fatal(err)
	}
	after := &headAtRun{t: t}
	n := slotLanding(after)
	// The other run ends once this landing's own is waiting for the slot.
	waited := false
	n.DeploySlot = rig.NewSlots(rig.WithSlotSuffix(rig.AfterLandingSlotSuffix), rig.WithSlotPoll(5*time.Millisecond),
		rig.WithSlotNotice(func(string) {
			waited = true
			if err := holding.Release(ctx); err != nil {
				t.Error(err)
			}
		}))
	report := &application.NextReport{Landed: true}
	n.AdvanceRigForTest(ctx, "postern", r.dir, "main", r.landed, report)

	n.AfterLandingForTest(ctx, "postern", r.dir, "main", report)

	if !waited {
		t.Fatal("expected the landing's after-landing run to wait for the slot")
	}
	if len(after.ran) != 1 || after.ran[0] != r.landed {
		t.Fatalf("expected one run, at the landed commit %s, got %v; notes %q", r.landed, after.ran, report.Notes)
	}
	want := fmt.Sprintf("ran at %s", r.landed[:7])
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, want) {
		t.Errorf("expected the report to say %q, got %q", want, said)
	}
}

func TestALandingFastForwardsACheckoutNobodyHolds(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	report := &application.NextReport{Landed: true}

	slotLanding(&headAtRun{t: t}).AdvanceRigForTest(ctx, "postern", r.dir, "main", r.landed, report)

	if at := r.head(t); at != r.landed || !report.Rig.Moved {
		t.Fatalf("expected the checkout moved to %s, it is at %s with %+v", r.landed, at, report.Rig)
	}
	holding, err := afterLandingSlots().TryTake(ctx, r.dir, "a deploy")
	if err != nil {
		t.Fatalf("expected the slot given back after the fast-forward: %v", err)
	}
	_ = holding.Release(ctx)
}

func TestASlotWhoseHolderDiedDoesNotKeepTheCheckoutBehind(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	// What a holder that died leaves: its words in the slot file and no lock.
	path := filepath.Join(filepath.Dir(r.dir), application.WorktreesDir, "postern"+rig.AfterLandingSlotSuffix)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	said := fmt.Sprintf("a run that died\npid %d\ntaken 2026-12-24T05:00:00Z\n", gone.Process.Pid)
	if err := os.WriteFile(path, []byte(said), 0o644); err != nil {
		t.Fatal(err)
	}
	report := &application.NextReport{Landed: true}

	slotLanding(&headAtRun{t: t}).AdvanceRigForTest(ctx, "postern", r.dir, "main", r.landed, report)

	if at := r.head(t); at != r.landed {
		t.Fatalf("expected the checkout moved to %s past a dead holder, it is at %s: %q", r.landed, at, report.Notes)
	}
}

// marksInMemory is a host's built marks.
type marksInMemory map[string]string

func (m marksInMemory) Built(_ context.Context, key string) (string, error) { return m[key], nil }

func (m marksInMemory) MarkBuilt(_ context.Context, key, commit string) error {
	m[key] = commit
	return nil
}

// The factory rig's build is a run of its after-landing command too: the home's
// tick neither moves nor builds the checkout while one holds the slot.
func TestSelfUpdateLeavesTheFactoryCheckoutItsAfterLandingRunHolds(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	holding, err := afterLandingSlots().Take(ctx, r.dir, "a landing's build")
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Release(ctx)
	after := &headAtRun{t: t}
	update := application.SelfUpdate{
		Rigs: map[string]string{application.FactoryRig: r.dir}, Checkout: rig.New(), After: after,
		Built: marksInMemory{}, Slot: afterLandingSlots(), Host: "laptop",
	}

	notes := update.Run(ctx)

	if r.head(t) != r.old || len(after.ran) != 0 {
		t.Fatalf("expected nothing moved or built, the checkout is at %s, runs %v", r.head(t), after.ran)
	}
	want := "checkout left at " + r.old[:7] + ": its after-landing run holds it"
	if said := strings.Join(notes, "\n"); !strings.Contains(said, want) {
		t.Errorf("expected the tick to say %q, got %q", want, said)
	}

	if err := holding.Release(ctx); err != nil {
		t.Fatal(err)
	}
	update.Run(ctx)
	if len(after.ran) != 1 || after.ran[0] != r.landed {
		t.Errorf("expected the next tick to build at %s, runs %v", r.landed, after.ran)
	}
}

func TestGristLevelLeavesACheckoutItsAfterLandingRunHolds(t *testing.T) {
	ctx := context.Background()
	r := newBehindRig(t)
	holding, err := afterLandingSlots().Take(ctx, r.dir, "a landing's after-landing run")
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Release(ctx)
	var out strings.Builder
	level := application.GristLevel{
		Apps: map[string]string{"postern": r.dir}, Checkout: rig.New(), Out: &out, Host: "laptop",
		After: application.AfterLandingRun{Slot: afterLandingSlots()},
	}

	if err := level.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if r.head(t) != r.old {
		t.Fatalf("expected the checkout left at %s, it is at %s", r.old, r.head(t))
	}
	if !strings.Contains(out.String(), "its after-landing run holds it") {
		t.Errorf("expected the pass to say it left the checkout, got %q", out.String())
	}
}
