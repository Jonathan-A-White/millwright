package rig_test

import (
	"time"

	"context"
	"github.com/Jonathan-A-White/millwright/application"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// aRigWithAServer is a rig whose main holds a server/ and a site, and a story
// branch cut from it.
func aRigWithAServer(t *testing.T) (here string) {
	t.Helper()
	here, _ = aRig(t)
	write(t, here, "server/main.txt", "the backend\n")
	write(t, here, "src/app.txt", "the app\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A server and an app")
	run(t, here, "git", "push", "-q", "origin", "main")
	return here
}

func TestChangedSaysWhetherTheStoryTouchedTheDirectory(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()

	run(t, here, "git", "checkout", "-q", "-b", "mw/app-only")
	write(t, here, "src/app.txt", "a newer app\n")
	run(t, here, "git", "commit", "-qam", "Only the app")
	run(t, here, "git", "checkout", "-q", "-b", "mw/both", "main")
	write(t, here, "server/new.txt", "a route\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A route")

	for branch, want := range map[string]bool{"mw/app-only": false, "mw/both": true} {
		got, err := worktrees.Changed(ctx, here, "main", branch, "server")
		if err != nil || got != want {
			t.Errorf("%s: expected %v, got %v, %v", branch, want, got, err)
		}
	}

	// What the target gained meanwhile is not the story's change.
	run(t, here, "git", "checkout", "-q", "main")
	write(t, here, "server/other.txt", "another host's route\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Another host's route")
	if got, err := worktrees.Changed(ctx, here, "main", "mw/app-only", "server"); err != nil || got {
		t.Errorf("expected the story that left server/ alone to be so, got %v, %v", got, err)
	}

	if _, err := worktrees.Changed(ctx, here, "main", "mw/both", "../elsewhere"); err == nil {
		t.Error("expected a directory outside the rig to be refused")
	}
}

// Building leaves the binary where it was told and the rig as it was, and never
// reaches for install or systemctl: stand-ins for both are first on PATH, and
// either being run would leave its mark.
func TestBuildStagesTheBinaryAtTheCommitAndTouchesNothingLive(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	commit := run(t, here, "git", "rev-parse", "HEAD")

	bin := t.TempDir()
	marks := filepath.Join(t.TempDir(), "marks")
	for _, name := range []string{"install", "systemctl"} {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> " + marks + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	// A later commit the build must not see.
	write(t, here, "server/main.txt", "a later backend\n")
	run(t, here, "git", "commit", "-qam", "Later")

	live := filepath.Join(t.TempDir(), "postern")
	if err := os.WriteFile(live, []byte("the live binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "stage", "postern-"+commit[:7])
	if err := worktrees.Build(ctx, here, commit, "server", "cat main.txt > {out}", out); err != nil {
		t.Fatalf("building: %v", err)
	}

	got, err := os.ReadFile(out)
	if err != nil || string(got) != "the backend\n" {
		t.Fatalf("expected the binary built at the landed commit in server/, got %q, %v", got, err)
	}
	if left, _ := filepath.Glob(out + "*"); len(left) != 1 {
		t.Errorf("expected only the binary beside itself, got %v", left)
	}
	if kept, _ := os.ReadFile(live); string(kept) != "the live binary\n" {
		t.Errorf("expected the live binary untouched, got %q", kept)
	}
	if marked, err := os.ReadFile(marks); err == nil {
		t.Errorf("expected neither install nor systemctl to be run, got %q", marked)
	}
	if listed := run(t, here, "git", "worktree", "list"); strings.Count(listed, "\n") != 0 {
		t.Errorf("expected the throwaway worktree gone, got\n%s", listed)
	}
	if siblings, _ := filepath.Glob(filepath.Join(filepath.Dir(here), rig.BackendWorktreePrefix+"*")); len(siblings) != 0 {
		t.Errorf("expected no directory left beside the rig, got %v", siblings)
	}

	// Building it again is not building it again: the binary stays as it is.
	if err := os.WriteFile(out, []byte("kept\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := worktrees.Build(ctx, here, commit, "server", "false", out); err != nil {
		t.Fatalf("expected a staged binary to be left alone, got %v", err)
	}
}

func TestAFailedBuildLeavesNothingStagedAndNothingBehind(t *testing.T) {
	here := aRigWithAServer(t)
	commit := run(t, here, "git", "rev-parse", "HEAD")
	out := filepath.Join(t.TempDir(), "postern-x")

	err := rig.New().Build(context.Background(), here, commit, "server", "echo half > {out}; echo the compiler said no; exit 3", out)
	if err == nil || !strings.Contains(err.Error(), "the compiler said no") {
		t.Fatalf("expected the failure with what the build printed, got %v", err)
	}
	if left, _ := filepath.Glob(out + "*"); len(left) != 0 {
		t.Errorf("expected nothing staged, got %v", left)
	}
	if listed := run(t, here, "git", "worktree", "list"); strings.Count(listed, "\n") != 0 {
		t.Errorf("expected the throwaway worktree gone, got\n%s", listed)
	}
}

// A commit the other host landed is not in this checkout until it is fetched.
func TestBuildFetchesACommitThisCheckoutHasNotSeen(t *testing.T) {
	here, other := aRig(t)
	write(t, other, "server/main.txt", "from the other host\n")
	run(t, other, "git", "add", "-A")
	run(t, other, "git", "commit", "-qm", "The other host's backend")
	run(t, other, "git", "push", "-q", "origin", "main")
	commit := run(t, other, "git", "rev-parse", "HEAD")

	out := filepath.Join(t.TempDir(), "postern-y")
	if err := rig.New().Build(context.Background(), here, commit, "server", "cat main.txt > {out}", out); err != nil {
		t.Fatalf("building: %v", err)
	}
	if got, _ := os.ReadFile(out); string(got) != "from the other host\n" {
		t.Fatalf("expected the other host's backend built, got %q", got)
	}
}

// fakeSSH is an ssh that runs the remote command line in sh, in a directory of
// its own, so that a copy over it is real and reaches nothing.
func fakeSSH(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fakessh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec sh -c \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShipCopiesTheBinaryExecutableAndLeavesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "postern-4c9db71")
	if err := os.WriteFile(src, []byte("binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "remote", "stage", "postern-4c9db71")

	err := rig.BackendShip{Reach: map[string]string{"vps": fakeSSH(t)}}.Ship(context.Background(), "vps", src, dest)
	if err != nil {
		t.Fatalf("Ship: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "binary" {
		t.Fatalf("expected the binary at %s, got %q, %v", dest, got, err)
	}
	if info, _ := os.Stat(dest); info.Mode().Perm() != 0o755 {
		t.Errorf("expected mode 755, got %v", info.Mode().Perm())
	}
	if _, err := os.Stat(dest + ".partial"); err == nil {
		t.Error("a partial file was left behind")
	}
}

func TestShipRefusesAHostNoHandsHostNames(t *testing.T) {
	err := rig.BackendShip{}.Ship(context.Background(), "vps", "/nope", "/nope")
	if err == nil || !strings.Contains(err.Error(), "hands_hosts") {
		t.Fatalf("expected a refusal naming [hands_hosts], got %v", err)
	}
}

// mw-gq6.319: a landing's grist smoke asks Changed about git pathspecs with a
// glob in them ("application/grist*.go"), which match a file at any depth.
func TestChangedTakesAGlobPathspec(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	run(t, here, "git", "checkout", "-q", "-b", "mw/grist")
	write(t, here, "application/gristsend.go", "package application\n")
	write(t, here, "application/next.go", "package application\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Grist send")

	for spec, want := range map[string]bool{"application/grist*.go": true, "application/next.go": true, "application/gristeval*.go": false, "infrastructure/grist": false} {
		if got, err := worktrees.Changed(ctx, here, "main", "mw/grist", spec); err != nil || got != want {
			t.Errorf("%s: expected %v, got %v, %v", spec, want, got, err)
		}
	}
}

// NewestChange reads the remote's main: the newest commit that touched the
// backend directory, not the newest commit, and not one that is only local.
func TestNewestChangeIsTheNewestCommitOfTheRemotesMainThatTouchedTheDirectory(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	served := run(t, here, "git", "rev-parse", "HEAD")

	write(t, here, "src/app.txt", "a newer app\n")
	run(t, here, "git", "commit", "-qam", "Only the app")
	run(t, here, "git", "push", "-q", "origin", "main")
	write(t, here, "server/main.txt", "a local backend\n")
	run(t, here, "git", "commit", "-qam", "Not pushed (mw-local.1)")

	got, err := worktrees.NewestChange(ctx, here, "server")
	if err != nil || got.Commit != served || got.Subject != "A server and an app" {
		t.Fatalf("expected the pushed commit that touched server/, got %+v, %v", got, err)
	}
	if got, err := worktrees.NewestChange(ctx, here, "nowhere"); err != nil || got.Commit != "" {
		t.Errorf("expected no commit for a directory nothing touched, got %+v, %v", got, err)
	}
	if _, err := worktrees.NewestChange(ctx, here, "../elsewhere"); err == nil {
		t.Error("expected a directory outside the rig to be refused")
	}
}

// mw-gq6.2088: a commit that changes only Go test files under the directory is
// not a change of the backend: NewestChange, asked with the exclusion after the
// directory as Changed is, answers the commit before it; a commit that changes a
// test file and a code file together is answered itself.
func TestNewestChangeLeavesOutACommitOfOnlyTestFiles(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	served := run(t, here, "git", "rev-parse", "HEAD")
	const butTests = "server\n:(exclude)*_test.go"

	write(t, here, "server/main_test.go", "package main\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Only a test")
	run(t, here, "git", "push", "-q", "origin", "main")

	if got, err := worktrees.NewestChange(ctx, here, butTests); err != nil || got.Commit != served {
		t.Fatalf("expected the commit before the test-only one (%s), got %+v, %v", served, got, err)
	}
	if got, err := worktrees.NewestChange(ctx, here, "server"); err != nil || got.Commit == served || got.Commit == "" {
		t.Fatalf("expected the test-only commit when no exclusion is given, got %+v, %v", got, err)
	}

	write(t, here, "server/main_test.go", "package main // changed\n")
	write(t, here, "server/route.go", "package main\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A test and a route")
	run(t, here, "git", "push", "-q", "origin", "main")
	both := run(t, here, "git", "rev-parse", "HEAD")

	if got, err := worktrees.NewestChange(ctx, here, butTests); err != nil || got.Commit != both || got.Subject != "A test and a route" {
		t.Fatalf("expected the commit that changed a test and a code file (%s), got %+v, %v", both, got, err)
	}
}

// NewestChange refuses a directory outside the rig, with or without an exclusion.
func TestNewestChangeRefusesADirectoryOutsideTheRigWithAnExclusion(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	for _, spec := range []string{"../elsewhere", "../elsewhere\n:(exclude)*_test.go"} {
		if _, err := worktrees.NewestChange(ctx, here, spec); err == nil {
			t.Errorf("expected %q to be refused", spec)
		}
	}
}

// mw-gq6.2088: Changed, asked with the exclusion after the directory, is false
// for a branch that changes only Go test files there, true when it also changes
// a code file.
func TestChangedLeavesOutGoTestFilesWhenTheExclusionFollows(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	const butTests = "server\n:(exclude)*_test.go"

	run(t, here, "git", "checkout", "-q", "-b", "mw/tests-only")
	write(t, here, "server/main_test.go", "package main\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "Only a test")
	run(t, here, "git", "checkout", "-q", "-b", "mw/test-and-code", "main")
	write(t, here, "server/main_test.go", "package main\n")
	write(t, here, "server/route.go", "package main\n")
	run(t, here, "git", "add", "-A")
	run(t, here, "git", "commit", "-qm", "A test and a route")

	for branch, want := range map[string]bool{"mw/tests-only": false, "mw/test-and-code": true} {
		if got, err := worktrees.Changed(ctx, here, "main", branch, butTests); err != nil || got != want {
			t.Errorf("%s: expected %v, got %v, %v", branch, want, got, err)
		}
	}
	if got, err := worktrees.Changed(ctx, here, "main", "mw/tests-only", "server"); err != nil || !got {
		t.Errorf("expected the directory alone to count a test file, got %v, %v", got, err)
	}
}

// A binary staged at a later commit of main covers an earlier one, because the
// landing on the home stages the version commit that follows the backend change;
// one built at a commit before it, or off main, does not.
func TestStagedIsTrueForABinaryBuiltAtTheCommitOrALaterOneOfMain(t *testing.T) {
	here := aRigWithAServer(t)
	ctx := context.Background()
	worktrees := rig.New()
	changed := run(t, here, "git", "rev-parse", "HEAD")
	stage := t.TempDir()

	if got, err := worktrees.Staged(ctx, here, stage, "postern", changed); err != nil || got {
		t.Fatalf("expected an empty stage to cover nothing, got %v, %v", got, err)
	}

	write(t, here, "src/app.txt", "a newer app\n")
	run(t, here, "git", "commit", "-qam", "Version 0.1.1")
	run(t, here, "git", "push", "-q", "origin", "main")
	later := run(t, here, "git", "rev-parse", "HEAD")

	older := filepath.Join(stage, "postern-fffffff")
	if err := os.WriteFile(older, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := worktrees.Staged(ctx, here, stage, "postern", later); got {
		t.Fatal("expected a binary of another commit not to cover the later one")
	}
	os.Remove(older)

	if err := os.WriteFile(filepath.Join(stage, "postern-"+later[:7]), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := worktrees.Staged(ctx, here, stage, "postern", changed); err != nil || !got {
		t.Fatalf("expected the binary of the later commit to cover the change, got %v, %v", got, err)
	}
	if got, err := worktrees.Staged(ctx, here, stage, "other", changed); err != nil || got {
		t.Fatalf("expected another binary's name not to count, got %v, %v", got, err)
	}
}

// A backend build is called slow at its rig's limit ([after_landing_limit], as the
// after-landing step has it) and stopped only at the limit stretched, so that a
// build that runs on past the limit and ends is kept (mw-gq6.1291).
func TestABackendBuildPastItsLimitButInsideTheStretchIsKept(t *testing.T) {
	here := aRigWithAServer(t)
	commit := run(t, here, "git", "rev-parse", "HEAD")
	// The limit is 0.5s and the stretch twenty times that: the build's 2s is four
	// times the limit and a fifth of where it is stopped, so a busy host cannot
	// move it across either.
	worktrees := rig.New(
		rig.WithBuildLimits(map[string]time.Duration{here: 500 * time.Millisecond}),
		rig.WithBuildStretch(20),
	)
	out := filepath.Join(t.TempDir(), "postern-slow")

	if err := worktrees.Build(context.Background(), here, commit, "server", "sleep 2; cat main.txt > {out}", out); err != nil {
		t.Fatalf("expected a build that ends after its limit but inside the stretch to be kept, got %v", err)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != "the backend\n" {
		t.Errorf("expected the binary staged, got %q, %v", got, err)
	}
}

func TestABackendBuildPastItsLimitAndTheStretchIsStoppedAndSaysSo(t *testing.T) {
	here := aRigWithAServer(t)
	commit := run(t, here, "git", "rev-parse", "HEAD")
	worktrees := rig.New(
		rig.WithBuildLimits(map[string]time.Duration{here: 500 * time.Millisecond}),
		rig.WithBuildStretch(4),
	)
	out := filepath.Join(t.TempDir(), "postern-hung")

	// The sleep outlasts the hang guard: a build that waited for it is ended by the
	// guard, not by its limit.
	err := hangguard.Call(t, "the build", func() error {
		return worktrees.Build(context.Background(), here, commit, "server", "sleep 600; cat main.txt > {out}", out)
	})

	if err == nil || !strings.Contains(err.Error(), "stopped after 2s") || !strings.Contains(err.Error(), "limit of 500ms") {
		t.Fatalf("expected the build to be stopped at 4 x 500ms and the error to say so, got %v", err)
	}
	if left, _ := filepath.Glob(out + "*"); len(left) != 0 {
		t.Errorf("expected nothing staged, got %v", left)
	}
}

// A rig the table does not name has the default limit, stretched by the default.
func TestABackendBuildPastItsLimitIsWaitedForByTheDefaultsToo(t *testing.T) {
	if application.AfterLandingStretch != 2 {
		t.Fatalf("expected the stretch to be 2, got %d", application.AfterLandingStretch)
	}
	here := aRigWithAServer(t)
	commit := run(t, here, "git", "rev-parse", "HEAD")
	worktrees := rig.New(rig.WithBuildLimits(map[string]time.Duration{here: 0, "/elsewhere": time.Second}))
	out := filepath.Join(t.TempDir(), "postern-default")
	if err := worktrees.Build(context.Background(), here, commit, "server", "cat main.txt > {out}", out); err != nil {
		t.Fatalf("building: %v", err)
	}
}

// A landed story's branch is on main, where Changed finds nothing: its own
// commits are told from where it was cut, or last rebased (mw-gq6.2234).
func TestLandedChangedReadsTheStorysOwnCommitsOnceTheyAreOnMain(t *testing.T) {
	ctx := context.Background()
	worktrees := rig.New()
	commit := func(t *testing.T, here, file, subject string) {
		t.Helper()
		write(t, here, file, subject+"\n")
		run(t, here, "git", "add", "-A")
		run(t, here, "git", "commit", "-qm", subject)
	}
	// landed merges branch into main, after which Changed finds nothing.
	landed := func(t *testing.T, here, branch string, want bool) {
		t.Helper()
		run(t, here, "git", "checkout", "-q", "main")
		run(t, here, "git", "merge", "-q", "--no-edit", branch)
		if got, err := worktrees.Changed(ctx, here, "main", branch, "server"); err != nil || got {
			t.Fatalf("expected Changed to find nothing once landed, got %v, %v", got, err)
		}
		if got, err := worktrees.LandedChanged(ctx, here, branch, "server"); err != nil || got != want {
			t.Errorf("%s: expected %v, got %v, %v", branch, want, got, err)
		}
	}

	t.Run("fast-forwarded", func(t *testing.T) {
		for file, want := range map[string]bool{"server/route.txt": true, "src/page.txt": false} {
			here := aRigWithAServer(t)
			run(t, here, "git", "checkout", "-q", "-b", "mw/x", "main")
			commit(t, here, file, "The story")
			landed(t, here, "mw/x", want)
		}
	})

	t.Run("main merged into it, the backend changed there", func(t *testing.T) {
		here := aRigWithAServer(t)
		run(t, here, "git", "checkout", "-q", "-b", "mw/x", "main")
		commit(t, here, "src/page.txt", "The story")
		run(t, here, "git", "checkout", "-q", "main")
		commit(t, here, "server/theirs.txt", "Another story's route")
		run(t, here, "git", "checkout", "-q", "mw/x")
		run(t, here, "git", "merge", "-q", "--no-edit", "main")
		landed(t, here, "mw/x", false)
	})

	t.Run("rebased onto a main that changed the backend", func(t *testing.T) {
		here := aRigWithAServer(t)
		run(t, here, "git", "checkout", "-q", "-b", "mw/x", "main")
		commit(t, here, "src/page.txt", "The story")
		run(t, here, "git", "checkout", "-q", "main")
		commit(t, here, "server/theirs.txt", "Another story's route")
		run(t, here, "git", "checkout", "-q", "mw/x")
		run(t, here, "git", "rebase", "-q", "main")
		landed(t, here, "mw/x", false)
	})

	t.Run("cut from a kept attempt, or not there", func(t *testing.T) {
		here := aRigWithAServer(t)
		run(t, here, "git", "branch", "mw/kept", "main")
		run(t, here, "git", "branch", "mw/x", "mw/kept")
		for _, branch := range []string{"mw/x", "mw/never"} {
			if _, err := worktrees.LandedChanged(ctx, here, branch, "server"); err == nil {
				t.Errorf("%s: expected where its commits begin not to be known", branch)
			}
		}
	})
}
