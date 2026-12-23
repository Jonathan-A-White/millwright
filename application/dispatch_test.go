package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// features/dispatch.feature covers dispatching against a real git rig; these
// are the corners around it — what a dispatch refuses, what it passes over, and
// what it leaves behind when a step fails — walked through with stand-ins for
// everything, including git.

// fakeWorktrees is an in-memory application.Worktrees: nothing is cut, and the
// test says which step fails.
type fakeWorktrees struct {
	mu      sync.Mutex
	fetched []string
	added   []string
	removed []string

	FetchErr, AddErr, RemoveErr error

	// SetupNoteVal is what the fake says Add did beyond cutting the worktree.
	SetupNoteVal string

	// OnAdd, when set, runs before Add returns AddErr — the hook a test uses to
	// stand in for a second dispatcher winning the race for the same story in
	// the instant between this one's Add failing and its release running.
	OnAdd func()

	// ExistsVal and ExistsErr are what Exists reports for ExistsBranch — or
	// for every branch, when ExistsBranch is empty: a test's word that a
	// worktree or branch was left behind by an earlier attempt.
	ExistsVal    bool
	ExistsBranch string
	ExistsErr    error
	// OnExists, when set, runs before Exists returns ExistsVal — the hook a
	// test uses to stand in for a second dispatcher starting its session in
	// the instant between this one's Exists check and its own.
	OnExists func()

	// dirs and branches, once Leave has been called, are the worktrees and
	// branches that are really "there": Exists reports them, Add refuses one
	// that is there as git does, and RemoveWithoutForce and RenameBranch change
	// them. renamed is every "from to" RenameBranch was given.
	dirs, branches map[string]bool
	renamed        []string
	RenameErr      error

	// HuskDir, when set, is a worktree dir Husk says has lost its link to git.
	HuskDir string

	// FetchEntered, when set, is closed the instant Fetch is called, so a test
	// can wait until a dispatch has claimed a story and reached the fetch
	// before it cancels the context Fetch is blocking on.
	FetchEntered chan struct{}
	// FetchBlocks, when true, makes Fetch wait for its context to be done
	// rather than return at once, standing in for a fetch a slow link never
	// finishes (mw-gq6.110).
	FetchBlocks bool
}

var _ application.Worktrees = (*fakeWorktrees)(nil)

func (f *fakeWorktrees) Fetch(ctx context.Context, rigDir string) error {
	f.mu.Lock()
	f.fetched = append(f.fetched, rigDir)
	entered, blocks := f.FetchEntered, f.FetchBlocks
	f.mu.Unlock()
	if entered != nil {
		close(entered)
	}
	if blocks {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.FetchErr
}

// Leave says a worktree at dir and a branch were left by an earlier attempt.
func (f *fakeWorktrees) Leave(dir, branch string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dirs == nil {
		f.dirs, f.branches = map[string]bool{}, map[string]bool{}
	}
	f.dirs[dir], f.branches[branch] = true, true
}

func (f *fakeWorktrees) Husk(dir string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.HuskDir != "" && dir == f.HuskDir
}

func (f *fakeWorktrees) Exists(_ context.Context, _, dir, branch string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.OnExists != nil {
		f.OnExists()
	}
	if f.dirs != nil {
		return (dir != "" && f.dirs[dir]) || (branch != "" && f.branches[branch]), f.ExistsErr
	}
	if f.ExistsBranch != "" && branch != f.ExistsBranch {
		return false, nil
	}
	return f.ExistsVal, f.ExistsErr
}

func (f *fakeWorktrees) Add(_ context.Context, _, dir, branch, start string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dirs != nil {
		if f.branches[branch] {
			return fmt.Errorf("fatal: a branch named '%s' already exists", branch)
		}
		if f.dirs[dir] {
			return fmt.Errorf("fatal: '%s' already exists", dir)
		}
		f.dirs[dir], f.branches[branch] = true, true
	}
	if f.AddErr != nil {
		if f.OnAdd != nil {
			f.OnAdd()
		}
		return f.AddErr
	}
	f.added = append(f.added, fmt.Sprintf("%s %s %s", dir, branch, start))
	return nil
}

// SetupNote is the fake's word that Add did more than cut the worktree.
var _ application.WorktreeSetup = (*fakeWorktrees)(nil)

func (f *fakeWorktrees) SetupNote(dir string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.SetupNoteVal
}

func (f *fakeWorktrees) Remove(_ context.Context, _, dir, branch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, dir+" "+branch)
	return f.RemoveErr
}

func (f *fakeWorktrees) RemoveWithoutForce(_ context.Context, _, dir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, dir)
	if f.RemoveErr == nil && f.dirs != nil {
		delete(f.dirs, dir)
	}
	return f.RemoveErr
}

func (f *fakeWorktrees) DeleteBranch(_ context.Context, _, _ string) error {
	return nil
}

func (f *fakeWorktrees) RenameBranch(_ context.Context, _, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RenameErr != nil {
		return f.RenameErr
	}
	if f.branches != nil {
		if !f.branches[from] {
			return fmt.Errorf("error: refname refs/heads/%s not found", from)
		}
		if f.branches[to] {
			return fmt.Errorf("fatal: a branch named '%s' already exists", to)
		}
		delete(f.branches, from)
		f.branches[to] = true
	}
	f.renamed = append(f.renamed, from+" "+to)
	return nil
}

func (f *fakeWorktrees) renames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.renamed...)
}

func (f *fakeWorktrees) was() (added, removed []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.added...), append([]string(nil), f.removed...)
}

// aFactory is a dispatch with everything stood in for: a vault on disk holding
// the Builder's charter, a fake tracker holding one epic, and fakes for the
// worktrees and the runner.
func aFactory(t *testing.T) (application.Dispatch, *apptest.FakeTracker, *fakeWorktrees, *apptest.FakeRunner, string) {
	t.Helper()

	dir := t.TempDir()
	charter := filepath.Join(dir, vault.SeatsDir, "builder", vault.CharterFile)
	if err := os.MkdirAll(filepath.Dir(charter), 0o755); err != nil {
		t.Fatalf("making the vault: %v", err)
	}
	if err := os.WriteFile(charter, []byte("# Builder — charter\n\nYou work one story.\n"), 0o644); err != nil {
		t.Fatalf("writing the charter: %v", err)
	}

	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-gq6", domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "vps",
	})
	// Installed with no steps: what most of this file's tests care about is
	// everything past the claim, not the formula. The tests about the formula
	// itself install it with their own steps, or leave it out on purpose.
	tracker.AddFormula("tdd-feature")
	worktrees, runner := &fakeWorktrees{}, apptest.NewFakeRunner()

	return application.Dispatch{
		Tracker:   tracker,
		Worktrees: worktrees,
		Runner:    runner,
		Boot: application.SeatBoot{
			Vault:   vault.New(dir),
			Harness: claude.New(),
			Seat:    "builder",
			Host:    "vps",
		},
		Host: "vps",
		Cap:  1,
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
	}, tracker, worktrees, runner, dir
}

func TestDispatchRefusesWhatItCannotDo(t *testing.T) {
	ctx := context.Background()
	whole, _, _, _, _ := aFactory(t)

	for _, refused := range []struct {
		why      string
		dispatch application.Dispatch
		says     string
	}{
		{"no tracker", application.Dispatch{Host: "vps", Cap: 1}, "work tracker"},
		{"no host", application.Dispatch{
			Tracker: whole.Tracker, Worktrees: whole.Worktrees, Runner: whole.Runner, Cap: 1,
		}, "MW_HOST"},
		{"a cap under nothing", application.Dispatch{
			Tracker: whole.Tracker, Worktrees: whole.Worktrees, Runner: whole.Runner, Host: "vps", Cap: -1,
		}, "cap"},
	} {
		if _, err := refused.dispatch.Run(ctx); err == nil {
			t.Errorf("expected a dispatch with %s to be refused", refused.why)
		} else if !strings.Contains(err.Error(), refused.says) {
			t.Errorf("expected the refusal of %s to say %q, got %q", refused.why, refused.says, err)
		}
	}
}

func TestDispatchPassesOverAStoryWhoseRigIsNotCheckedOutHere(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	dispatch.Rigs = map[string]string{"fellowship": "/rigs/fellowship"}
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 0 || len(runner.Names()) != 0 {
		t.Fatalf("expected nothing started, got %+v", report.Started)
	}
	if len(report.Passed) != 1 || !strings.Contains(report.Passed[0].Why, "millwright") {
		t.Fatalf("expected the story passed over for want of its rig, got %+v", report.Passed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Assignee != "" {
		t.Fatalf("expected an untouched story to be unclaimed, got %q", detail.Assignee)
	}
}

// mw-gq6.95: a story whose path names a formula this vault has not installed
// is refused before it is claimed, rather than started anyway with nothing
// poured for it — the boot file mw-gq6.94 left behind, with no step beads and
// nothing for the Builder to follow but the rig's own docs.
func TestDispatchDoesNotClaimAStoryWhoseFormulaIsNotInstalled(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{
		ID: "mw-gq6.1", Title: "A story",
		Overrides: domain.Path{Formula: "story"},
	})

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 0 || len(runner.Names()) != 0 {
		t.Fatalf("expected nothing to be started, got %+v", report)
	}
	if len(report.Passed) != 1 || !strings.Contains(report.Passed[0].Why, "formula story is not installed") {
		t.Fatalf("expected the story to be passed over for its formula, got %+v", report.Passed)
	}
	if status, err := tracker.ShowStory(ctx, "mw-gq6.1"); err != nil || status.Status != application.StatusOpen {
		t.Fatalf("expected the story to stay unclaimed, got %+v (%v)", status, err)
	}
	if got := tracker.Comments("mw-gq6.1"); len(got) != 1 || !strings.Contains(got[0], application.ReasonFormulaNotInstalled) {
		t.Fatalf("expected exactly one comment naming the reason, got %q", got)
	}

	// A second dispatch says nothing more.
	if _, err := dispatch.Run(ctx); err != nil {
		t.Fatalf("dispatching again: %v", err)
	}
	if got := tracker.Comments("mw-gq6.1"); len(got) != 1 {
		t.Fatalf("expected the comment not to be repeated, got %q", got)
	}
}

func TestDispatchGivesBackTheClaimAndTheWorktreeWhenTheBootFails(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	// A seat that is not in the vault: the boot cannot be assembled.
	dispatch.Boot.Seat = "nobody"

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if len(report.Failed) != 1 || !report.Failed[0].Released {
		t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
	}
	if len(runner.Names()) != 0 {
		t.Fatalf("expected no session, got %q", runner.Names())
	}

	added, removed := worktrees.was()
	if len(added) != 1 || len(removed) != 1 {
		t.Fatalf("expected the worktree cut and then removed, got added %q removed %q", added, removed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Assignee != "" || detail.Status == apptest.StatusInProgress {
		t.Fatalf("expected the claim to be given back, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	if comments := tracker.Comments("mw-gq6.1"); len(comments) != 1 {
		t.Fatalf("expected one comment saying why, got %q", comments)
	}
}

func TestDispatchWorksAnOpenMoleculeAgainAndDoesNotCallItLeftBehindWhenTheBootFails(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "One"}, application.FormulaStep{Title: "Two"})
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	first, err := tracker.PourFormula(ctx, "tdd-feature", "mw-gq6.1", "A story", false)
	if err != nil {
		t.Fatalf("pouring: %v", err)
	}
	if err := tracker.SetStoryMetadata(ctx, "mw-gq6.1", map[string]string{application.MoleculeField: first.RootID}); err != nil {
		t.Fatalf("recording the molecule: %v", err)
	}
	dispatch.Boot.Seat = "nobody"

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if tracker.Molecules() != 1 {
		t.Fatalf("expected the open molecule to be reused, got %d molecules", tracker.Molecules())
	}
	if strings.Contains(err.Error(), "left behind") || strings.Contains(report.Failed[0].Err.Error(), "poured as") {
		t.Fatalf("expected the failure not to say a molecule was poured and left behind, got %q", err)
	}
}

func TestDispatchGivesBackTheClaimWhenTheTrackerCannotSayIfTheMoleculeIsOpen(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "One"})
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	if err := tracker.SetStoryMetadata(ctx, "mw-gq6.1", map[string]string{application.MoleculeField: "f-mol-1"}); err != nil {
		t.Fatalf("recording the molecule: %v", err)
	}
	tracker.FailOn("OpenMolecule", fmt.Errorf("the database is locked"))

	report, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), "the database is locked") {
		t.Fatalf("expected the dispatch to say why, got %v", err)
	}
	if len(report.Failed) != 1 || !report.Failed[0].Released {
		t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
	}
	if tracker.Molecules() != 0 {
		t.Fatalf("expected no second molecule poured on a guess, got %d", tracker.Molecules())
	}
	if len(runner.Names()) != 0 {
		t.Fatalf("expected no session, got %q", runner.Names())
	}
	if _, removed := worktrees.was(); len(removed) != 1 {
		t.Fatalf("expected the worktree removed, got %q", removed)
	}
}

func TestDispatchKeepsTheClaimWhenTheSessionIsAlreadyRunning(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "Understand", Description: "Read it."})

	// The story is dispatched, and only the recording of it fails. A session
	// that is spending fuel is never given back.
	dispatch.Tracker = &stateRefusing{FakeTracker: tracker}

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report that the run state was not recorded")
	}
	if len(report.Started) != 1 || len(runner.Names()) != 1 {
		t.Fatalf("expected the session to be running, got %+v", report)
	}
	if len(report.Failed) != 1 || report.Failed[0].Released {
		t.Fatalf("expected the failure to leave the claim alone, got %+v", report.Failed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress {
		t.Fatalf("expected the story to stay claimed under a live session, got %q", detail.Status)
	}
	if molecule, poured := tracker.Poured("mw-gq6.1"); !poured || !molecule.Poured() {
		t.Fatalf("expected the formula to have been poured, got %+v", molecule)
	}
}

// startOldSession leaves a session under the story's name on the runner, as an
// earlier run did, and returns the name.
func startOldSession(t *testing.T, runner *apptest.FakeRunner, id string) string {
	t.Helper()
	name := application.SessionName(id)
	if err := runner.Start(context.Background(), application.SessionSpec{Name: name, Dir: "/old", Command: []string{"claude"}}); err != nil {
		t.Fatalf("starting the earlier session: %v", err)
	}
	return name
}

// claimedStory adds a story already claimed here, as one an earlier dispatch
// started and mw next has not closed out looks: still in_progress, carrying
// the attempts an earlier session was counted at.
func claimedStory(t *testing.T, tracker *apptest.FakeTracker, id string, attempts int) {
	t.Helper()
	tracker.AddStory("mw-gq6", domain.Story{ID: id, Title: "A story"})
	if err := tracker.ClaimStory(context.Background(), id); err != nil {
		t.Fatalf("claiming %s: %v", id, err)
	}
	if attempts > 0 {
		if err := tracker.SetStoryMetadata(context.Background(), id,
			map[string]string{application.AttemptsField: fmt.Sprint(attempts)}); err != nil {
			t.Fatalf("recording %s's attempts: %v", id, err)
		}
	}
}

// mw-gq6.106: dispatch counted a claimed story's tmux window as its session
// still running whether or not the window's pane was actually alive, so a
// Builder that died left its claim standing forever. These four tests walk
// the window through the states the bug report actually saw (mw-1589l.6/.11,
// 2026-09-24 23:16-23:35Z): a live pane, a dead one with the lease expired,
// a dead one with the lease still good, and no window at all.

func TestDispatchCountsALivePaneAsRunningAndDoesNotReclaim(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	if err := tracker.SetLeaseExpires("mw-gq6.9", now.Add(-time.Hour)); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	session := startOldSession(t, runner, "mw-gq6.9")

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 1 || len(report.Reclaimed) != 0 {
		t.Fatalf("expected the live session counted running and nothing reclaimed, got %+v", report)
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected the live window left untouched, got %q closed", closed)
	}
	if status, _ := runner.Status(ctx, session); !status.Running() {
		t.Fatalf("expected the session still running, got %+v", status)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.9")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress || detail.Assignee == "" {
		t.Fatalf("expected the claim left exactly as it was, got status %q assignee %q", detail.Status, detail.Assignee)
	}
}

func TestDispatchReclaimsADeadPaneWithAnExpiredLeaseAndRedispatchesTheNextAttempt(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	expires := now.Add(-33 * time.Minute)
	if err := tracker.SetLeaseExpires("mw-gq6.9", expires); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	session := startOldSession(t, runner, "mw-gq6.9")
	runner.Exit(session, 1)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the story to be reclaimed and redispatched, got %v", err)
	}
	if report.Running != 0 {
		t.Fatalf("expected the dead pane not counted running, got %+v", report)
	}
	if len(report.Reclaimed) != 1 || report.Reclaimed[0].StoryID != "mw-gq6.9" || report.Reclaimed[0].Session != session {
		t.Fatalf("expected mw-gq6.9's dead window reported reclaimed, got %+v", report.Reclaimed)
	}
	if !report.Reclaimed[0].LeaseExpired.Equal(expires) {
		t.Fatalf("expected the report to carry the lease's expiry, got %v", report.Reclaimed[0].LeaseExpired)
	}
	if closed := runner.Closed(); len(closed) != 1 || closed[0] != session {
		t.Fatalf("expected the dead window closed, got %q closed", closed)
	}
	if len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.9" || report.Started[0].Attempt != 1 {
		t.Fatalf("expected mw-gq6.9 started again as attempt 1, the one it ended refunded, got %+v", report.Started)
	}
	if status, _ := runner.Status(ctx, session); !status.Running() {
		t.Fatalf("expected the fresh session running under the same name, got %+v", status)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.9")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress {
		t.Fatalf("expected the story claimed again under the new attempt, got %q", detail.Status)
	}
	comments := tracker.Comments("mw-gq6.9")
	if len(comments) == 0 || !strings.Contains(comments[0], "dead pane") {
		t.Fatalf("expected a comment naming the dead pane, got %q", comments)
	}
	printed := report.String()
	if !strings.Contains(printed, "dead pane") || !strings.Contains(printed, expires.UTC().Format(time.RFC3339)) {
		t.Fatalf("expected the printed report to name the dead pane and the expired lease, got:\n%s", printed)
	}
}

func TestDispatchLeavesADeadPaneCountedRunningUntilItsLeaseExpires(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	if err := tracker.SetLeaseExpires("mw-gq6.9", now.Add(time.Hour)); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	session := startOldSession(t, runner, "mw-gq6.9")
	runner.Exit(session, 1)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 1 || len(report.Reclaimed) != 0 {
		t.Fatalf("expected the claim left counted running while its lease still holds, got %+v", report)
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected the dead window left untouched, got %q closed", closed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.9")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress || detail.Assignee == "" {
		t.Fatalf("expected the claim left exactly as it was, got status %q assignee %q", detail.Status, detail.Assignee)
	}
}

func TestDispatchLeavesARefusedStoryClaimedWhateverItsDeadPaneAndLeaseAndDoesNotCountIt(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 2)
	if err := tracker.SetLeaseExpires("mw-gq6.9", now.Add(-time.Hour)); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	if err := tracker.SetStoryState(ctx, "mw-gq6.9", application.RunState, application.RunBlocked, "(tests-fail) the tests fail"); err != nil {
		t.Fatalf("recording the refusal: %v", err)
	}
	session := startOldSession(t, runner, "mw-gq6.9")
	runner.Exit(session, 1)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 0 || len(report.Reclaimed) != 0 || len(report.Started) != 0 {
		t.Fatalf("expected the refused story left uncounted and nothing started, got %+v", report)
	}
	if len(report.HeldRefused) != 1 || report.HeldRefused[0].StoryID != "mw-gq6.9" {
		t.Fatalf("expected the refused story reported held, got %+v", report.HeldRefused)
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected the window left alone, got %q closed", closed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.9")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress || detail.Assignee == "" {
		t.Fatalf("expected the claim kept, got status %q assignee %q", detail.Status, detail.Assignee)
	}
}

// mw-gq6.211: a refused story waiting on the Mayor holds no session, so it does
// not take one of the host's cap slots; a live one still does.

func TestDispatchStartsTheReadyStoryPastARefusedStoryWithADeadPane(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	dispatch.Cap = 2
	now := time.Date(2026, 10, 1, 18, 35, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 2)
	if err := tracker.SetStoryState(ctx, "mw-gq6.9", application.RunState, application.RunBlocked, "(tests-fail) the tests fail"); err != nil {
		t.Fatalf("recording the refusal: %v", err)
	}
	runner.Exit(startOldSession(t, runner, "mw-gq6.9"), 1)
	// A second refused story whose window is gone outright counts no more.
	claimedStory(t, tracker, "mw-gq6.8", 2)
	if err := tracker.SetStoryState(ctx, "mw-gq6.8", application.RunState, application.RunBlocked, "(tests-fail) the tests fail"); err != nil {
		t.Fatalf("recording the refusal: %v", err)
	}
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A ready story"})

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 0 || len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.1" {
		t.Fatalf("expected the ready story started in a free slot, got %+v", report)
	}
	if len(report.HeldRefused) != 2 || len(report.Reclaimed) != 0 {
		t.Fatalf("expected both refused stories reported held and none reclaimed, got %+v", report)
	}
	printed := report.String()
	if strings.Count(printed, "refused, waiting on the Mayor: not counted") != 2 {
		t.Fatalf("expected each refused story named once as not counted, got:\n%s", printed)
	}
	for _, id := range []string{"mw-gq6.9", "mw-gq6.8"} {
		detail, err := tracker.ShowStory(ctx, id)
		if err != nil {
			t.Fatalf("showing %s: %v", id, err)
		}
		if detail.Status != apptest.StatusInProgress || detail.Assignee == "" {
			t.Fatalf("expected %s left claimed, got status %q assignee %q", id, detail.Status, detail.Assignee)
		}
		if got := tracker.Comments(id); len(got) != 0 {
			t.Fatalf("expected %s left as it was, got comments %q", id, got)
		}
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected the refused story's window left alone, got %q closed", closed)
	}
}

func TestDispatchDryRunDoesNotCountARefusedStoryWithADeadPane(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	dispatch.Cap = 2
	dispatch.DryRun = true
	claimedStory(t, tracker, "mw-gq6.9", 2)
	if err := tracker.SetStoryState(ctx, "mw-gq6.9", application.RunState, application.RunBlocked, "(tests-fail) the tests fail"); err != nil {
		t.Fatalf("recording the refusal: %v", err)
	}
	runner.Exit(startOldSession(t, runner, "mw-gq6.9"), 1)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dry run to run cleanly, got %v", err)
	}
	if report.Running != 0 || len(report.HeldRefused) != 1 {
		t.Fatalf("expected the refused story named and not counted, got %+v", report)
	}
	if !strings.Contains(report.String(), "0 of 2 sessions were already running") {
		t.Fatalf("expected the printed count to leave it out, got:\n%s", report.String())
	}
}

func TestDispatchCountsARefusedStoryWhoseSessionIsStillAlive(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	dispatch.Cap = 2
	claimedStory(t, tracker, "mw-gq6.9", 2)
	if err := tracker.SetStoryState(ctx, "mw-gq6.9", application.RunState, application.RunBlocked, "(tests-fail) the tests fail"); err != nil {
		t.Fatalf("recording the refusal: %v", err)
	}
	startOldSession(t, runner, "mw-gq6.9")
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A ready story"})

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 1 || len(report.HeldRefused) != 0 {
		t.Fatalf("expected the live session counted and not reported held, got %+v", report)
	}
	if len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.1" {
		t.Fatalf("expected the one free slot to take the ready story, got %+v", report)
	}
}

// mw-gq6.576: mw-ev7oyy.28 was claimed on the desktop and its session never
// started (no window, no run folder), and the claim sat in_progress for 34
// hours, because a window gone outright was left counted running whatever its
// lease said. A gone window with a lapsed lease is given back like a dead pane.
func TestDispatchGivesBackAClaimWhoseSessionNeverStartedOnceItsLeaseHasLapsed(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	expires := now.Add(-time.Hour)
	if err := tracker.SetLeaseExpires("mw-gq6.9", expires); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	// No session of this name was ever started: the window is gone outright.

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if len(report.Reclaimed) != 1 || report.Reclaimed[0].StoryID != "mw-gq6.9" || !report.Reclaimed[0].LeaseExpired.Equal(expires) {
		t.Fatalf("expected the claim with no session given back, got %+v", report.Reclaimed)
	}
	if len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.9" || report.Started[0].Attempt != 1 {
		t.Fatalf("expected the story dispatched again as attempt 1, the one that never ran refunded, got %+v", report.Started)
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected nothing closed for a window that was never there, got %q", closed)
	}
	comments := tracker.Comments("mw-gq6.9")
	if len(comments) == 0 || !strings.Contains(comments[0], "no session") {
		t.Fatalf("expected a comment saying there was no session, got %q", comments)
	}
}

func TestDispatchLeavesAClaimWithNoWindowCountedRunningWhileItsLeaseHolds(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	now := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	claimedStory(t, tracker, "mw-gq6.9", 1)
	if err := tracker.SetLeaseExpires("mw-gq6.9", now.Add(10*time.Minute)); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the dispatch to run cleanly, got %v", err)
	}
	if report.Running != 1 || len(report.Reclaimed) != 0 {
		t.Fatalf("expected the claim still counted running, got %+v", report)
	}
	if closed := runner.Closed(); len(closed) != 0 {
		t.Fatalf("expected nothing closed for a window that was never there, got %q", closed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.9")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress || detail.Assignee == "" {
		t.Fatalf("expected the claim left exactly as it was, got status %q assignee %q", detail.Status, detail.Assignee)
	}
}

func TestDispatchClearsAnEndedSessionOfTheSameNameWhateverItsExitWas(t *testing.T) {
	for name, end := range map[string]func(*apptest.FakeRunner, string){
		"exited":         func(r *apptest.FakeRunner, n string) { r.Exit(n, 1) },
		"status unknown": func(r *apptest.FakeRunner, n string) { r.ExitUnknown(n) },
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, worktrees, runner, _ := aFactory(t)
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
			session := startOldSession(t, runner, "mw-gq6.1")
			end(runner, session)

			report, err := dispatch.Run(context.Background())
			if err != nil {
				t.Fatalf("expected the story to be dispatched again, got %v", err)
			}
			if len(report.Started) != 1 || len(runner.Names()) != 1 {
				t.Fatalf("expected one session, got %+v", report)
			}
			if closed := runner.Closed(); len(closed) != 1 || closed[0] != session {
				t.Errorf("expected the dead %s to be closed, got %q", session, closed)
			}
			if status, _ := runner.Status(context.Background(), session); !status.Running() {
				t.Errorf("expected the new session to be running, got %+v", status)
			}
			if _, removed := worktrees.was(); len(removed) != 0 {
				t.Errorf("expected the worktree to be kept, got %q removed", removed)
			}
		})
	}
}

func TestDispatchGivesBackTheClaimAndTheWorktreeWhenTheDeadSessionWillNotClose(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	runner.Exit(startOldSession(t, runner, "mw-gq6.1"), 1)
	dispatch.Runner = &closeRefusing{FakeRunner: runner}

	report, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), "clearing the dead session") {
		t.Fatalf("expected the dispatch to say the dead session could not be cleared, got %v", err)
	}
	if len(report.Failed) != 1 || !report.Failed[0].Released {
		t.Fatalf("expected the claim to be given back, got %+v", report.Failed)
	}
	if _, removed := worktrees.was(); len(removed) != 1 {
		t.Errorf("expected the worktree this dispatch cut to be removed, got %q", removed)
	}
}

// mw-gq6.96: two dispatchers can pass the namesake check and claim the same
// story in the same instant — the check at the top of start is not atomic
// with the claim — and then race to cut its worktree. The loser here fails
// cutting the worktree with the error git gives when the branch already
// exists, because the winner has already cut it and, by the time the loser
// gets to release, started its session too. The loser must not clear a claim
// the winner is now working under.
func TestDispatchLeavesTheClaimWhenAnotherDispatcherStartedTheStoryInTheSameInstant(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	worktrees.AddErr = fmt.Errorf("fatal: a branch named 'mw/mw-gq6.1' already exists")
	session := application.SessionName("mw-gq6.1")
	worktrees.OnAdd = func() {
		if err := runner.Start(ctx, application.SessionSpec{Name: session, Dir: "/other", Command: []string{"claude"}}); err != nil {
			t.Fatalf("starting the other dispatcher's session: %v", err)
		}
	}

	report, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), session) {
		t.Fatalf("expected the failure to name the running session %s, got %v", session, err)
	}
	if len(report.Failed) != 1 || report.Failed[0].Released {
		t.Fatalf("expected one failure that left the claim alone, got %+v", report.Failed)
	}
	for _, asked := range tracker.Asked() {
		if asked == "ReleaseClaim" {
			t.Fatalf("expected the claim not to be released, got %q", tracker.Asked())
		}
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress {
		t.Fatalf("expected the story to stay claimed under the running session, got %q", detail.Status)
	}
	if comments := tracker.Comments("mw-gq6.1"); len(comments) != 1 || !strings.Contains(comments[0], session) {
		t.Fatalf("expected one comment naming the running session, got %q", comments)
	}
}

// racedRunner is a runner on which another dispatcher's session takes the name
// in the instant before this dispatch's own Start.
type racedRunner struct {
	*apptest.FakeRunner
	first application.SessionSpec
}

func (r *racedRunner) Start(ctx context.Context, spec application.SessionSpec) error {
	if err := r.FakeRunner.Start(ctx, r.first); err != nil {
		return err
	}
	return r.FakeRunner.Start(ctx, spec)
}

// mw-gq6.140: the loser of a race between two dispatchers, whose own session
// start fails because the winner's session holds the name, must leave the
// winner's worktree and branch where they are, and its claim with it.
func TestDispatchRemovesNoWorktreeWhenTheSessionStartFailsUnderAnotherDispatchersSession(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	session := application.SessionName("mw-gq6.1")
	// The other dispatcher's session appears after this one has looked for a
	// namesake and before it starts its own.
	dispatch.Runner = &racedRunner{FakeRunner: runner, first: application.SessionSpec{Name: session, Dir: "/other", Command: []string{"claude"}}}

	report, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), session) || !strings.Contains(err.Error(), "no worktree or branch was removed") {
		t.Fatalf("expected the failure to name the running session and say nothing was removed, got %v", err)
	}
	if len(report.Failed) != 1 || report.Failed[0].Released {
		t.Fatalf("expected one failure that left the claim alone, got %+v", report.Failed)
	}
	if _, removed := worktrees.was(); len(removed) != 0 {
		t.Fatalf("expected the running session's worktree to stay, but removed %q", removed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != apptest.StatusInProgress {
		t.Fatalf("expected the story to stay claimed under the running session, got %q", detail.Status)
	}
}

// mw-gq6.140: a second dispatch on the host, run while one holds the host's
// dispatch lock, does nothing at all and is not a failure.
func TestDispatchDoesNothingWhileAnotherDispatchHoldsTheHostLock(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	lock := &apptest.FakeGristLock{}
	lock.Hold()
	var out strings.Builder
	dispatch.Exclusive, dispatch.Out = lock, &out

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected a dispatch that finds another running to leave quietly, got %v", err)
	}
	if !strings.Contains(out.String(), "another mw dispatch is running here; nothing done") {
		t.Fatalf("expected it to say another dispatch is running, got %q", out.String())
	}
	if len(report.Started) != 0 || len(runner.Names()) != 0 {
		t.Fatalf("expected nothing started, got %+v", report)
	}
	if added, _ := worktrees.was(); len(added) != 0 {
		t.Fatalf("expected no worktree cut, got %q", added)
	}
	if asked := tracker.Asked(); len(asked) != 0 {
		t.Fatalf("expected the tracker not to be asked to write anything, got %q", asked)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status == apptest.StatusInProgress {
		t.Fatalf("expected nothing claimed, got %q", detail.Status)
	}
}

// mw-gq6.140: a dispatch that does take the lock holds it for the whole run
// and lets it go at the end.
func TestDispatchHoldsTheHostLockForItsRunAndLetsItGo(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	lock := &apptest.FakeGristLock{}
	dispatch.Exclusive = lock

	if _, err := dispatch.Run(ctx); err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if lock.Taken != 1 || len(runner.Names()) != 1 {
		t.Fatalf("expected the lock taken once and the story started, got taken %d, sessions %q", lock.Taken, runner.Names())
	}
	if held, _ := lock.Held(ctx); held {
		t.Fatal("expected the lock let go when the run ended")
	}
}

// mw-gq6.96: the same worktree failure, but with no session of the story's
// name running anywhere — the ordinary case, where this dispatcher really is
// the only one, and the claim it took is given back exactly as before.
func TestDispatchStillGivesBackTheClaimWhenTheWorktreeFailsAndNoSessionIsRunning(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	worktrees.AddErr = fmt.Errorf("fatal: a branch named 'mw/mw-gq6.1' already exists")

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if len(report.Failed) != 1 || !report.Failed[0].Released {
		t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
	}
	if len(runner.Names()) != 0 {
		t.Fatalf("expected no session, got %q", runner.Names())
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Assignee != "" || detail.Status == apptest.StatusInProgress {
		t.Fatalf("expected the claim to be given back, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	if comments := tracker.Comments("mw-gq6.1"); len(comments) != 1 {
		t.Fatalf("expected one comment saying why, got %q", comments)
	}
}

// closeRefusing is a runner that cannot close a session.
type closeRefusing struct {
	*apptest.FakeRunner
}

func (r *closeRefusing) Close(context.Context, string) error {
	return fmt.Errorf("the runner would not close it")
}

// stateRefusing is a tracker that does everything but record a story's state.
type stateRefusing struct {
	*apptest.FakeTracker
}

func (t *stateRefusing) SetStoryState(context.Context, string, string, string, string) error {
	return fmt.Errorf("the tracker would not write the state")
}

func TestDispatchMarksASyncHaltAndLeavesNothingClaimed(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	sync := &stubSync{err: &application.SyncHalt{Code: 2, Said: "conflict in the working set"}}
	marker := apptest.NewFakeSyncHaltMarker()
	dispatch.Sync = sync
	dispatch.SyncHalts = marker

	if _, err := dispatch.Run(ctx); err == nil {
		t.Fatal("expected a halted sync to stop the dispatch")
	}
	info, there, err := marker.Read(ctx)
	if err != nil || !there {
		t.Fatalf("expected the marker written, there=%v, err=%v", there, err)
	}
	if info.Said != "conflict in the working set" {
		t.Fatalf("expected the marker to hold what bd said, got %+v", info)
	}
}

func TestDispatchClearsTheMarkerOnceLevelAgain(t *testing.T) {
	ctx := context.Background()
	dispatch, _, _, _, _ := aFactory(t)
	sync := &stubSync{}
	marker := apptest.NewFakeSyncHaltMarker()
	if err := marker.Write(ctx, application.SyncHaltInfo{At: time.Now().Add(-time.Hour), Said: "old"}); err != nil {
		t.Fatalf("seeding the marker: %v", err)
	}
	dispatch.Sync = sync
	dispatch.SyncHalts = marker

	if _, err := dispatch.Run(ctx); err != nil {
		t.Fatalf("expected a level sync with nothing ready to succeed, got %v", err)
	}
	if _, there, _ := marker.Read(ctx); there {
		t.Fatal("expected a level sync to clear the marker")
	}
}

// mw-gq6.107, mw-gq6.326: a dead-pane reclaim or a mw retry gives a story's
// claim back but may leave the worktree and branch an earlier attempt cut,
// and the fresh attempt used to fail every tick on git's own "already
// exists" refusal. These tests walk dispatch through what it does instead:
// keep the old branch under mw/<id>-attempt<N>, take the clean old worktree
// away, cut fresh; and, for a dirty worktree, touch nothing and say which.

// aLeftover is a dispatch with a story whose earlier attempt (the first) left
// its worktree and branch, and nothing running for it.
func aLeftover(t *testing.T) (application.Dispatch, *apptest.FakeTracker, *fakeWorktrees, *apptest.FakeRunner) {
	t.Helper()
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	claimedStory(t, tracker, "mw-gq6.1", 1)
	if err := tracker.ReleaseClaim(context.Background(), "mw-gq6.1"); err != nil {
		t.Fatalf("giving back the claim: %v", err)
	}
	worktrees.Leave(application.WorktreeDir("/rigs/millwright", "mw-gq6.1"), application.StoryBranch("mw-gq6.1"))
	dispatch.Landing = &fakeRetryLanding{}
	return dispatch, tracker, worktrees, runner
}

func TestDispatchKeepsALeftoverBranchUnderItsAttemptBeforeCuttingFresh(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.1" {
		t.Fatalf("expected mw-gq6.1 started, got %+v (failed: %+v)", report.Started, report.Failed)
	}
	if report.Started[0].Attempt != 2 {
		t.Fatalf("expected attempt 2, got %d", report.Started[0].Attempt)
	}
	if kept := report.Started[0].KeptBranch; kept != "mw/mw-gq6.1-attempt1" {
		t.Errorf("expected the report to name the branch kept, got %q", kept)
	}
	if got := worktrees.renames(); len(got) != 1 || got[0] != "mw/mw-gq6.1 mw/mw-gq6.1-attempt1" {
		t.Errorf("expected the old branch renamed to its attempt, got %q", got)
	}
	added, removed := worktrees.was()
	if len(removed) != 1 {
		t.Errorf("expected the old worktree removed before the fresh cut, got %q", removed)
	}
	if len(added) != 1 {
		t.Errorf("expected a fresh worktree cut, got %q", added)
	}
	if printed := report.String(); !strings.Contains(printed, "mw/mw-gq6.1-attempt1") {
		t.Errorf("expected the printed report to name the branch kept, got:\n%s", printed)
	}
}

// mw-gq6.2012: a leftover worktree that is a husk (its link to git gone, from a
// removal killed partway) is not read with git status, which would refuse 'not a
// git repository' every tick: it is taken away and the branch kept as ever.
func TestDispatchKeepsALeftoverBranchWhoseWorktreeIsAHuskWithoutReadingIt(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)
	landing := &fakeRetryLanding{HuskDir: true}
	dispatch.Landing = landing
	worktrees.HuskDir = application.WorktreeDir("/rigs/millwright", "mw-gq6.1")

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if landing.uncommittedCalls != 0 {
		t.Errorf("expected git status never to be run in the husk, it was run %d times", landing.uncommittedCalls)
	}
	if got := worktrees.renames(); len(got) != 1 {
		t.Errorf("expected the old branch kept under its attempt, got %q", got)
	}
	if _, removed := worktrees.was(); len(removed) != 1 {
		t.Errorf("expected the husk taken away, got %q", removed)
	}
}

func TestDispatchKeepsALeftoverBranchWhoseWorktreeIsAlreadyGone(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)
	delete(worktrees.dirs, application.WorktreeDir("/rigs/millwright", "mw-gq6.1"))

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if got := worktrees.renames(); len(got) != 1 {
		t.Errorf("expected the old branch kept, got %q", got)
	}
	// git refuses a cut at a path it still has a record of, however long gone
	// the directory: the record is cleared through the same call that removes a
	// worktree, which has nothing to take away here (mw-gq6.1037).
	if _, removed := worktrees.was(); len(removed) != 1 || removed[0] != application.WorktreeDir("/rigs/millwright", "mw-gq6.1") {
		t.Errorf("expected git's record of the gone worktree cleared, got %q", removed)
	}
}

func TestDispatchKeepsALeftoverWorktreeWhoseBranchIsAlreadyGone(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)
	delete(worktrees.branches, application.StoryBranch("mw-gq6.1"))

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if got := worktrees.renames(); len(got) != 0 {
		t.Errorf("expected no branch to rename, got %q", got)
	}
	if _, removed := worktrees.was(); len(removed) != 1 {
		t.Errorf("expected the old worktree removed, got %q", removed)
	}
}

func TestDispatchNeverWritesOverABranchKeptBefore(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)
	worktrees.branches["mw/mw-gq6.1-attempt1"] = true

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if got := worktrees.renames(); len(got) != 1 || got[0] != "mw/mw-gq6.1 mw/mw-gq6.1-attempt1-2" {
		t.Errorf("expected the old branch kept under a name not yet taken, got %q", got)
	}
}

// mw-gq6.669: a turn-capped story leaves its work uncommitted, and mw retry
// commits it; dispatch used to refuse it and fail the unit, so the two are one
// helper now and only a live session, or a commit that fails, holds it back.
func TestDispatchCommitsADeadAttemptsUncommittedWorkBeforeKeepingItsBranch(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, _ := aLeftover(t)
	landing := &fakeRetryLanding{UncommittedPaths: []string{"half-done.go"}}
	dispatch.Landing = landing

	report, err := dispatch.Run(ctx)
	if err != nil || len(report.Started) != 1 {
		t.Fatalf("expected mw-gq6.1 started, got %+v, %v (failed: %+v)", report.Started, err, report.Failed)
	}
	if got := landing.leftoverMessages; len(got) != 1 || got[0] != "mw-gq6.1 attempt 1: uncommitted leftovers" {
		t.Errorf("expected the leftovers committed once under retry's message, got %q", got)
	}
	if got := worktrees.renames(); len(got) != 1 || got[0] != "mw/mw-gq6.1 mw/mw-gq6.1-attempt1" {
		t.Errorf("expected the old branch kept as its attempt, got %q", got)
	}
	if added, removed := worktrees.was(); len(added) != 1 || len(removed) != 1 {
		t.Errorf("expected the old worktree removed and a fresh one cut, got %q %q", added, removed)
	}
}

func TestDispatchLeavesADeadAttemptAloneWhenALiveSessionIsInItsWorktree(t *testing.T) {
	ctx := context.Background()
	dispatch, _, worktrees, runner := aLeftover(t)
	landing := &fakeRetryLanding{UncommittedPaths: []string{"half-done.go"}}
	dispatch.Landing = landing
	session := application.SessionName("mw-gq6.1")
	// The session is not there when the leftover is first looked for, and is by
	// the time its worktree is read: the instant another dispatcher wins.
	var asked int
	worktrees.OnExists = func() {
		asked++
		if asked == 2 {
			if err := runner.Start(ctx, application.SessionSpec{Name: session, Dir: "/other", Command: []string{"claude"}}); err != nil {
				t.Fatalf("starting the live session: %v", err)
			}
		}
	}

	report, _ := dispatch.Run(ctx)
	if len(report.Failed) != 0 || len(report.Passed) != 1 || report.Passed[0].StoryID != "mw-gq6.1" || report.Passed[0].Gate != application.LeftoverRefusedGate {
		t.Fatalf("expected the story passed over as refused, got passed %+v failed %+v", report.Passed, report.Failed)
	}
	if why := report.Passed[0].Why; !strings.Contains(why, "mw-gq6.1") || !strings.Contains(why, session) {
		t.Errorf("expected the refusal to name the story and the live session %s, got %q", session, why)
	}
	if len(landing.leftoverMessages) != 0 {
		t.Errorf("expected nothing committed, got %q", landing.leftoverMessages)
	}
	if got := worktrees.renames(); len(got) != 0 {
		t.Errorf("expected nothing renamed, got %q", got)
	}
	if added, removed := worktrees.was(); len(added) != 0 || len(removed) != 0 {
		t.Errorf("expected nothing cut or removed, got %q %q", added, removed)
	}
}

// A commit that fails refuses that story alone: the unit does not fail, and
// the other ready story is still worked.
func TestDispatchPassesOverADeadAttemptWhoseLeftoversCannotBeCommitted(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, _ := aLeftover(t)
	dispatch.Cap = 2
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.2", Title: "Another story"})
	dispatch.Landing = &fakeRetryLanding{UncommittedPaths: []string{"half-done.go"}, LeftoversErr: fmt.Errorf("git: hook refused")}

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("expected the run not to fail for one refused story, got %v", err)
	}
	if len(report.Passed) != 1 || report.Passed[0].StoryID != "mw-gq6.1" || report.Passed[0].Gate != application.LeftoverRefusedGate ||
		!strings.Contains(report.Passed[0].Why, "hook refused") {
		t.Fatalf("expected mw-gq6.1 refused with the reason, got %+v", report.Passed)
	}
	var startedOther bool
	for _, started := range report.Started {
		startedOther = startedOther || started.StoryID == "mw-gq6.2"
	}
	if !startedOther {
		t.Fatalf("expected the other ready story to dispatch, got %+v", report.Started)
	}
	if got := worktrees.renames(); len(got) != 0 {
		t.Errorf("expected nothing renamed, got %q", got)
	}
}

func TestDispatchStopsOnlyThatStoryWhenAKeptBranchCannotBeRenamed(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, _ := aLeftover(t)
	dispatch.Cap = 2
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.2", Title: "Another story"})
	worktrees.RenameErr = fmt.Errorf("the disk is full")

	report, _ := dispatch.Run(ctx)
	if len(report.Failed) != 1 || report.Failed[0].StoryID != "mw-gq6.1" || !strings.Contains(report.Failed[0].Err.Error(), "the disk is full") {
		t.Fatalf("expected mw-gq6.1 to fail with the reason, got %+v", report.Failed)
	}
	var startedOther bool
	for _, started := range report.Started {
		startedOther = startedOther || started.StoryID == "mw-gq6.2"
	}
	if !startedOther {
		t.Fatalf("expected the other ready story to still dispatch, got %+v", report.Started)
	}
}

// mw-gq6.96/mw-gq6.107: a live session under the story's name is a genuine
// race with another dispatcher, not a leftover from a dead attempt — moving
// its branch away would pull the ground from under work going on right now.
func TestDispatchDoesNotKeepALeftoverWhenAnotherDispatcherWinsTheRaceAtThatInstant(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, runner := aLeftover(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	session := application.SessionName("mw-gq6.1")
	worktrees.OnExists = func() {
		if err := runner.Start(ctx, application.SessionSpec{Name: session, Dir: "/other", Command: []string{"claude"}}); err != nil {
			t.Fatalf("starting the other dispatcher's session: %v", err)
		}
	}

	report, err := dispatch.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), session) {
		t.Fatalf("expected the failure to name the running session %s, got %v", session, err)
	}
	if got := worktrees.renames(); len(got) != 0 {
		t.Fatalf("expected nothing renamed once a live session held the name, got %q", got)
	}
	if len(report.Failed) != 1 || report.Failed[0].Released {
		t.Fatalf("expected one failure that left the claim alone, got %+v", report.Failed)
	}
}

// TestDispatchWithNoLeftoverDispatchesExactlyAsBefore pins that wiring Landing
// in at all must not change what happens to a story with nothing left over.
func TestDispatchWithNoLeftoverDispatchesExactlyAsBefore(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, _, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	dispatch.Landing = &fakeRetryLanding{}

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 1 || report.Started[0].KeptBranch != "" {
		t.Fatalf("expected a plain start with nothing kept, got %+v", report.Started)
	}
	if added, _ := worktrees.was(); len(added) != 1 {
		t.Fatalf("expected exactly one worktree cut, got %q", added)
	}
	if got := worktrees.renames(); len(got) != 0 {
		t.Fatalf("expected nothing renamed, got %q", got)
	}
}

// mw-gq6.110: a dispatch tick killed mid-flight — TimeoutStartSec on a slow
// link, 2026-09-25 — left no trace of what it had claimed, because the report
// was only ever printed once Run returned; and the give-back it tried on its
// way out used the same context the tick was cancelled on, which mw-gq6.108
// made a real bd or git command refuse outright, leaving the claim stuck
// (mw-1589l.19, cured by hand). These two tests walk a cancellation between
// the claim and the launch, the exact gap that incident fell into.

// cancelRefusingTracker refuses ReleaseClaim and CommentOnStory when the
// context they are given is already done, standing in for a real bd command
// that mw-gq6.108 made a cancelled context kill outright: giving a claim back
// on the same context a cancelled tick runs under would be refused for
// exactly that reason.
type cancelRefusingTracker struct {
	*apptest.FakeTracker
}

func (t *cancelRefusingTracker) ReleaseClaim(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return t.FakeTracker.ReleaseClaim(ctx, id)
}

func (t *cancelRefusingTracker) CommentOnStory(ctx context.Context, id, text string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return t.FakeTracker.CommentOnStory(ctx, id, text)
}

func TestDispatchPrintsTheClaimBeforeAFetchThatNeverReturns(t *testing.T) {
	dispatch, tracker, worktrees, _, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	entered := make(chan struct{})
	worktrees.FetchEntered = entered
	worktrees.FetchBlocks = true
	out := &bytes.Buffer{}
	dispatch.Out = out

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		dispatch.Run(ctx)
		close(done)
	}()

	select {
	case <-entered:
	case <-hangguard.After():
		t.Fatal("expected the fetch to be reached before the test gives up")
	}
	if !strings.Contains(out.String(), "mw-gq6.1") {
		t.Fatalf("expected the claim of mw-gq6.1 to already be printed while the fetch is still blocked, got %q", out.String())
	}

	cancel()
	select {
	case <-done:
	case <-hangguard.After():
		t.Fatal("expected the cancelled dispatch to return")
	}
}

func TestDispatchGivesBackAClaimCancelledBetweenTheClaimAndTheLaunch(t *testing.T) {
	dispatch, tracker, worktrees, runner, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	dispatch.Tracker = &cancelRefusingTracker{FakeTracker: tracker}
	entered := make(chan struct{})
	worktrees.FetchEntered = entered
	worktrees.FetchBlocks = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		dispatch.Run(ctx)
		close(done)
	}()

	select {
	case <-entered:
	case <-hangguard.After():
		t.Fatal("expected the fetch to be reached before the test gives up")
	}
	cancel()
	select {
	case <-done:
	case <-hangguard.After():
		t.Fatal("expected the cancelled dispatch to return")
	}

	if len(runner.Names()) != 0 {
		t.Fatalf("expected no session started, got %q", runner.Names())
	}
	detail, err := tracker.ShowStory(context.Background(), "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != application.StatusOpen || detail.Assignee != "" {
		t.Fatalf("expected the claim given back and the story left open, got status %q assignee %q", detail.Status, detail.Assignee)
	}
}

// mw-43v9x.3: bd keeps started_at from the first claim ever, so a story
// re-claimed by another host reads as running since the old claim. A dispatch
// records when this claim was made, for whoever measures how long it has run.
func TestDispatchRecordsWhenTheClaimWasMade(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	at := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return at }
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})

	if _, err := dispatch.Run(ctx); err != nil {
		t.Fatalf("dispatching: %v", err)
	}

	if got, want := tracker.Metadata("mw-gq6.1")[application.ClaimedAtField], "2026-09-29T12:00:00Z"; got != want {
		t.Fatalf("expected the claim recorded as %s=%s, got %q", application.ClaimedAtField, want, got)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if !detail.ClaimedAt.Equal(at) {
		t.Fatalf("expected the story to read back claimed at %v, got %v", at, detail.ClaimedAt)
	}
}

// mw-gq6.1126: what a worktree's setup did (npm ci in a node rig) is on the run's notes.
func TestDispatchSaysOnTheRunsNotesWhatTheWorktreesSetupDid(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, worktrees, _, _ := aFactory(t)
	worktrees.SetupNoteVal = "ran npm ci in the new worktree (61 s), as this host has no checkout of the rig with node_modules to link from"
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})

	if _, err := dispatch.Run(ctx); err != nil {
		t.Fatalf("dispatching: %v", err)
	}

	if got := tracker.StateReason("mw-gq6.1", application.RunState); !strings.Contains(got, ", ran npm ci in the new worktree (61 s)") {
		t.Fatalf("expected the run's notes to say npm ci ran, got %q", got)
	}
}

// racedClaimTracker is a tracker on which another dispatcher pours the story's
// formula and records the molecule in the instant between this dispatch's look at
// the ready list and its claim (mw-gq6.193).
type racedClaimTracker struct {
	*apptest.FakeTracker
	other application.Molecule
}

func (r *racedClaimTracker) ClaimStory(ctx context.Context, id string) error {
	molecule, err := r.FakeTracker.PourFormula(ctx, "tdd-feature", id, "A story", false)
	if err != nil {
		return err
	}
	r.other = molecule
	if err := r.FakeTracker.SetStoryMetadata(ctx, id, map[string]string{application.MoleculeField: molecule.RootID}); err != nil {
		return err
	}
	return r.FakeTracker.ClaimStory(ctx, id)
}

// mw-gq6.193: a story whose molecule was recorded by another dispatcher after
// this one read the ready list is worked on that molecule: no second pour, and
// metadata.molecule is left naming the first.
func TestDispatchDoesNotPourOverAMoleculeRecordedAfterItReadTheReadyList(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, runner, _ := aFactory(t)
	tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "One"}, application.FormulaStep{Title: "Two"})
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	raced := &racedClaimTracker{FakeTracker: tracker}
	dispatch.Tracker = raced

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if tracker.Molecules() != 1 {
		t.Fatalf("expected the molecule the other dispatcher poured to be the only one, got %d", tracker.Molecules())
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Molecule.RootID != raced.other.RootID {
		t.Fatalf("expected metadata.molecule to stay %q, got %q", raced.other.RootID, detail.Molecule.RootID)
	}
	if len(report.Started) != 1 || !report.Started[0].Reused || len(runner.Names()) != 1 {
		t.Fatalf("expected one start working the first molecule again, got %+v", report.Started)
	}
}

// A story of type bug, or one whose title starts [bug], is poured as a bug, so
// that its steps ask for the regression test first and the class and sweep at
// the end; any other story is poured as it always was.
func TestDispatchPoursABugStoryAsABugByItsTypeOrByItsTitle(t *testing.T) {
	for _, tc := range []struct {
		name, title, kind string
		bug               bool
	}{
		{"by type", "Mail shows twice", "bug", true},
		{"by title", "[bug] Mail shows twice", "task", true},
		{"a feature", "Mail shows twice", "feature", false},
		{"no type", "Mail shows twice", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: tc.title})
			tracker.AddFormula("tdd-feature", application.FormulaStep{Title: "Understand"})
			if tc.kind != "" {
				if err := tracker.SetType("mw-gq6.1", tc.kind); err != nil {
					t.Fatalf("setting the type: %v", err)
				}
			}
			if _, err := dispatch.Run(context.Background()); err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			if _, poured := tracker.Poured("mw-gq6.1"); !poured {
				t.Fatal("expected the formula to be poured")
			}
			if got := tracker.PouredAsBug("mw-gq6.1"); got != tc.bug {
				t.Errorf("expected the pour of %q (type %q) to be as a bug: %v, got %v", tc.title, tc.kind, tc.bug, got)
			}
		})
	}
}

// mw-gq6.372: a pour that fails on a Dolt timeout leaves the connection no
// better for the give-back, and a write bd reported done can be lost. The
// comment says the claim was given back only once the tracker reports the story
// open and unclaimed, so the give-back is tried again until it has.
func TestDispatchTriesTheGiveBackAgainWhenTheFirstOneWasLost(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	dispatch.Wait = func(context.Context, time.Duration) error { return nil }
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	tracker.FailOn("PourFormula", errors.New("read tcp 10.88.0.3:49398->10.88.0.2:3307: i/o timeout"))
	tracker.FailReleases(apptest.ReleaseFault{}, apptest.ReleaseFault{Err: errors.New("invalid connection")})

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if len(report.Failed) != 1 || !report.Failed[0].Released {
		t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != application.StatusOpen || detail.Assignee != "" {
		t.Fatalf("expected the story open and unclaimed, got status %q assignee %q", detail.Status, detail.Assignee)
	}
	comments := tracker.Comments("mw-gq6.1")
	if len(comments) != 1 || !strings.Contains(comments[0], "the claim was given back") || strings.Contains(comments[0], "STILL") {
		t.Fatalf("expected one comment saying the claim was given back, got %q", comments)
	}
}

func TestDispatchSaysTheClaimIsStillHeldWhenNoGiveBackTook(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	dispatch.Wait = func(context.Context, time.Duration) error { return nil }
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	tracker.FailOn("PourFormula", errors.New("read tcp 10.88.0.3:49398->10.88.0.2:3307: i/o timeout"))
	lost := make([]apptest.ReleaseFault, 20)
	tracker.FailReleases(lost...)

	report, err := dispatch.Run(ctx)
	if err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if len(report.Failed) != 1 || report.Failed[0].Released {
		t.Fatalf("expected one failure with the claim NOT given back, got %+v", report.Failed)
	}
	detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
	if err != nil {
		t.Fatalf("showing the story: %v", err)
	}
	if detail.Status != application.StatusInProgress {
		t.Fatalf("expected the lost writes to leave the story in progress, got %q", detail.Status)
	}
	comments := tracker.Comments("mw-gq6.1")
	if len(comments) != 1 || !strings.Contains(comments[0], "STILL held") || strings.Contains(comments[0], "was given back") {
		t.Fatalf("expected one comment saying the claim is STILL held, got %q", comments)
	}
	if got := report.Failed[0].Err.Error(); !strings.Contains(got, "i/o timeout") || !strings.Contains(got, "needs releasing by hand") {
		t.Fatalf("expected the original failure and that the claim needs releasing by hand, got %v", got)
	}
}

// mw-gq6.386: a Dolt server under load answers slowly, not never, so a pour that
// timed out is tried again after a pause before the claim is given back.
func TestDispatchPoursAgainWhenTheDatabaseTimesOutAtThePour(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	var waits []time.Duration
	dispatch.Wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	timeout := errors.New("read tcp 10.88.0.3:49398->10.88.0.2:3307: i/o timeout")
	tracker.FailPours(timeout, timeout)

	report, err := dispatch.Run(ctx)
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 1 || len(report.Failed) != 0 {
		t.Fatalf("expected the story started on the third try, got started %+v failed %+v", report.Started, report.Failed)
	}
	if got := countAsked(tracker, "PourFormula"); got != 3 {
		t.Errorf("expected 3 pours, asked %d", got)
	}
	if len(waits) != 2 || waits[0] != 15*time.Second || waits[1] != 15*time.Second {
		t.Errorf("expected two pauses of 15s, got %v", waits)
	}
	if _, poured := tracker.Poured("mw-gq6.1"); !poured {
		t.Error("expected the formula to be poured")
	}
}

func TestDispatchGivesTheClaimBackAfterThreeTimedOutPoursAndSaysTheLoad(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		load *apptest.FakeHostLoad
		want string
	}{
		"read":    {&apptest.FakeHostLoad{Reading: application.LoadReading{Load: 24.5, Cores: 20}}, "load 24.5 on 20 cores"},
		"unknown": {&apptest.FakeHostLoad{Err: errors.New("no /proc")}, "home load unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			dispatch.Wait = func(context.Context, time.Duration) error { return nil }
			dispatch.Load = tc.load
			dispatch.Room = application.RoomLimits{LoadPerCore: 2}
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
			tracker.FailPours(errors.New("i/o timeout"), errors.New("invalid connection"), errors.New("Dolt server unreachable"), errors.New("i/o timeout"))

			report, err := dispatch.Run(ctx)
			if err == nil {
				t.Fatal("expected the dispatch to report the failure")
			}
			if len(report.Failed) != 1 || !report.Failed[0].Released {
				t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
			}
			if got := countAsked(tracker, "PourFormula"); got != 3 {
				t.Errorf("expected 3 pours, asked %d", got)
			}
			detail, err := tracker.ShowStory(ctx, "mw-gq6.1")
			if err != nil {
				t.Fatalf("showing the story: %v", err)
			}
			if detail.Status != application.StatusOpen || detail.Assignee != "" || detail.Attempts != 0 {
				t.Errorf("expected the story open, unclaimed and with no attempt counted, got %q %q attempts %d", detail.Status, detail.Assignee, detail.Attempts)
			}
			comments := tracker.Comments("mw-gq6.1")
			if len(comments) != 1 || !strings.Contains(comments[0], "3 tries") || !strings.Contains(comments[0], tc.want) {
				t.Errorf("expected one comment naming 3 tries and %q, got %q", tc.want, comments)
			}
		})
	}
}

func TestDispatchDoesNotPourAgainOnAFailureThatIsNotTheDatabaseSlow(t *testing.T) {
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	dispatch.Wait = func(context.Context, time.Duration) error {
		t.Error("paused for a failure that is not transient")
		return nil
	}
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
	tracker.FailPours(errors.New("no such formula"))

	if _, err := dispatch.Run(ctx); err == nil {
		t.Fatal("expected the dispatch to report the failure")
	}
	if got := countAsked(tracker, "PourFormula"); got != 1 {
		t.Errorf("expected one pour, asked %d", got)
	}
}

// mw-gq6.1939: mw-2y20jqq, a P1 close-out, sat 'waiting for calm' on the Laptop
// at load 27 of 20 for over 100 minutes while dispatch there went on starting
// P2 and P3 sessions that kept the host loaded. A close-out of this host waiting
// for calm holds every story of lower priority back; one of its own priority or
// higher is still started.
func calmWaitFactory(t *testing.T, calming bool) (application.Dispatch, *apptest.FakeTracker) {
	t.Helper()
	ctx := context.Background()
	dispatch, tracker, _, _, _ := aFactory(t)
	now := time.Date(2026, 12, 11, 15, 35, 0, 0, time.UTC)
	dispatch.Now = func() time.Time { return now }
	tracker.Clock = func() time.Time { return now }
	dispatch.Cap = 4
	claimedStory(t, tracker, "mw-gq6.9", 1)
	if err := tracker.SetLeaseExpires("mw-gq6.9", now.Add(10*time.Minute)); err != nil {
		t.Fatalf("setting the lease: %v", err)
	}
	marks := apptest.NewFakeCloseOutMarks()
	_ = marks.Write(ctx, application.CloseOutMark{Story: "mw-gq6.9", Since: now.Add(-time.Hour), Calming: calming})
	dispatch.CloseOuts = marks
	for _, s := range []struct {
		id       string
		priority int
	}{{"mw-gq6.9", 1}, {"mw-gq6.2", 2}, {"mw-gq6.3", 3}, {"mw-gq6.4", 1}} {
		if s.id != "mw-gq6.9" {
			tracker.AddStory("mw-gq6", domain.Story{ID: s.id, Title: "A story " + s.id})
		}
		if err := tracker.SetStoryPriority(ctx, s.id, s.priority); err != nil {
			t.Fatalf("setting %s's priority: %v", s.id, err)
		}
	}
	return dispatch, tracker
}

func TestDispatchStartsNoLowerPriorityStoryWhileAP1CloseOutWaitsForCalm(t *testing.T) {
	dispatch, _ := calmWaitFactory(t, true)
	var out bytes.Buffer
	dispatch.Out = &out

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 1 || report.Started[0].StoryID != "mw-gq6.4" {
		t.Fatalf("expected only the P1 story mw-gq6.4 started beside the P1 close-out waiting for calm, got %+v", report.Started)
	}
	for _, id := range []string{"mw-gq6.2", "mw-gq6.3"} {
		var why string
		for _, p := range report.Passed {
			if p.StoryID == id {
				why = p.Why
			}
		}
		if !strings.Contains(why, "a P1 close-out waits for calm: mw-gq6.9") {
			t.Errorf("expected %s passed over because a P1 close-out waits for calm: mw-gq6.9, got %q (passed %+v)", id, why, report.Passed)
		}
	}
	if got := report.String(); !strings.Contains(got, "passed  mw-gq6.2 · ") || !strings.Contains(got, "a P1 close-out waits for calm: mw-gq6.9") {
		t.Errorf("expected the passed line to say a P1 close-out waits for calm, got:\n%s", got)
	}
}

func TestDispatchStartsLowerPriorityStoriesWhenTheP1CloseOutIsNotWaitingForCalm(t *testing.T) {
	dispatch, _ := calmWaitFactory(t, false)

	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(report.Started) != 3 {
		t.Fatalf("expected all three ready stories started with no close-out waiting for calm, got %+v (passed %+v)", report.Started, report.Passed)
	}
}

// mw-gq6.1568: a pour that timed out can have made its molecule before it
// failed. When a later try works, one comment on the story names what the
// failed tries left, each bead once; when they left nothing there is none.
func TestDispatchNamesTheBeadsFailedPoursLeftOnceAPourWorks(t *testing.T) {
	ctx := context.Background()
	timeout := errors.New("read tcp 10.88.0.3:49398->10.88.0.2:3307: i/o timeout")
	for name, tc := range map[string]struct {
		first, second application.PourLeft
		comments      int
		want          []string
	}{
		"left": {
			application.PourLeft{Err: timeout, Beads: []string{"f-mol-aaa"}},
			application.PourLeft{Err: timeout, Beads: []string{"f-mol-aaa", "f-mol-bbb"}},
			1, []string{"f-mol-aaa, f-mol-bbb"},
		},
		"none": {application.PourLeft{Err: timeout}, application.PourLeft{Err: timeout}, 0, nil},
		"unread": {
			application.PourLeft{Err: timeout, Unread: errors.New("bd list: i/o timeout")},
			application.PourLeft{Err: timeout, Beads: []string{"f-mol-bbb"}},
			1, []string{"f-mol-bbb", "could not be read", "bd list: i/o timeout"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			dispatch.Wait = func(context.Context, time.Duration) error { return nil }
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
			tracker.FailPours(&tc.first, &tc.second)

			report, err := dispatch.Run(ctx)
			if err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			if len(report.Started) != 1 || len(report.Failed) != 0 {
				t.Fatalf("expected the story started on the third try, got started %+v failed %+v", report.Started, report.Failed)
			}
			comments := tracker.Comments("mw-gq6.1")
			if len(comments) != tc.comments {
				t.Fatalf("expected %d comments, got %q", tc.comments, comments)
			}
			for _, want := range tc.want {
				if !strings.Contains(comments[0], want) {
					t.Errorf("expected the comment to hold %q, got %q", want, comments[0])
				}
			}
		})
	}
}

// mw-gq6.1568: when every try fails the claim is given back as before, and the
// comment names the beads the tries left behind, or says there are none.
func TestDispatchSaysWhatFailedPoursLeftWhenNoTryWorks(t *testing.T) {
	ctx := context.Background()
	timeout := errors.New("i/o timeout")
	left := func(ids ...string) error { return &application.PourLeft{Err: timeout, Beads: ids} }
	for name, tc := range map[string]struct {
		faults []error
		want   string
	}{
		"left":   {[]error{left("f-mol-aaa"), left("f-mol-bbb"), left("f-mol-ccc")}, "left behind and not recorded on the story: f-mol-aaa, f-mol-bbb, f-mol-ccc (each with its steps)"},
		"none":   {[]error{left(), left(), left()}, "the failed tries left no beads behind"},
		"unread": {[]error{left(), left(), &application.PourLeft{Err: timeout, Unread: errors.New("bd list: broke")}}, "could not be read"},
		"not a transient failure": {[]error{&application.PourLeft{Err: errors.New("stage and commit failed"), Beads: []string{"f-mol-ddd"}}},
			"left behind and not recorded on the story: f-mol-ddd"},
	} {
		t.Run(name, func(t *testing.T) {
			dispatch, tracker, _, _, _ := aFactory(t)
			dispatch.Wait = func(context.Context, time.Duration) error { return nil }
			tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
			tracker.FailPours(tc.faults...)

			report, err := dispatch.Run(ctx)
			if err == nil {
				t.Fatal("expected the dispatch to report the failure")
			}
			if len(report.Failed) != 1 || !report.Failed[0].Released {
				t.Fatalf("expected one failure with the claim given back, got %+v", report.Failed)
			}
			comments := tracker.Comments("mw-gq6.1")
			if len(comments) != 1 || !strings.Contains(comments[0], tc.want) {
				t.Errorf("expected one comment holding %q, got %q", tc.want, comments)
			}
		})
	}
}
