//go:build beads_integration

package beads_test

// This test drives a real bd against throwaway databases in temp directories.
// It never touches the factory's vault. bd is slow to start (about a second a
// call on the VPS, several for `bd init`), so each case works a whole story —
// create, show, list, claim, write, close — in one database of its own.
//
// It is behind a build tag because it is most of this package's clock: a plain
// `go test ./infrastructure/beads` skips it (see beads_integration_skipped_test.go)
// and `make test` runs it with -tags beads_integration.
//
// `bd init` is paid once, in TestMain; each case starts from a copy of that
// database, so the cases stay as separate from one another as they were when
// each ran its own `bd init`.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
)

// templateVault is an empty beads database, made once for the whole binary and
// copied for each case; templateSkip says why there is none when bd or git is
// missing, and the cases skip with it.
var (
	templateVault string
	templateSkip  string
)

func TestMain(m *testing.M) {
	// A session that carries bd's database and Dolt server settings must not
	// point a test at its own vault or server (see clearHostBeadsEnv).
	clearHostBeadsEnv()
	gittest.Isolate()

	root, err := os.MkdirTemp("", "mw-beads-template-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "making the template database directory:", err)
		os.Exit(1)
	}
	code := func() int {
		defer os.RemoveAll(root)
		switch {
		case !beads.Available():
			templateSkip = beads.Program + " is not on PATH"
		default:
			if _, err := exec.LookPath("git"); err != nil {
				templateSkip = "git is not on PATH"
				break
			}
			realBd, err := realBdFor(os.Getenv, exec.LookPath)
			if err != nil {
				templateSkip = "no real bd to run: " + err.Error()
				break
			}
			if _, err := exec.LookPath("timeout"); err != nil {
				templateSkip = "timeout is not on PATH"
				break
			}
			// The wrapper is outside root: root is the template database, copied
			// into every case's vault.
			tools, err := os.MkdirTemp("", "mw-beads-bd-")
			if err != nil {
				fmt.Fprintln(os.Stderr, "making the bd with a deadline per call:", err)
				return 1
			}
			defer os.RemoveAll(tools)
			wrapped, err := bdWithCallDeadline(tools, realBd, realBdCallDeadline)
			if err != nil {
				fmt.Fprintln(os.Stderr, "making the bd with a deadline per call:", err)
				return 1
			}
			os.Setenv("PATH", wrapped+string(os.PathListSeparator)+os.Getenv("PATH"))
			templateVault = root
			for _, args := range [][]string{
				{"git", "init", "-q"},
				{beads.Program, "init", "-p", "t", "--non-interactive",
					"--role", "maintainer", "--skip-agents", "--skip-hooks", "-q"},
			} {
				cmd := gittest.Command(args[0], args[1:]...)
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					fmt.Fprintf(os.Stderr, "%s: %v\n%s", strings.Join(args, " "), err, out)
					return 1
				}
			}
		}
		return m.Run()
	}()
	os.Exit(code)
}

// realBdCallDeadline is how long one real bd call is waited for before it is
// ended as hung. It is there to end a hung bd, not to judge a slow one: the
// cases of this package run in parallel, each starting a bd per call, and under
// load one call has taken more than ten seconds and a whole case more than ninety
// and been right (mw-gq6.863). The wait is per call, never over a case: a case
// is some forty calls, and any one deadline over their sum is passed by a host
// busy enough (mw-gq6.900; load 42 of 16). It is kept by the bd on the test's
// PATH (bdWithCallDeadline), so every call of every case has it, a setup
// bdRun as much as a Gateway call.
const realBdCallDeadline = 5 * time.Minute

// realBdContext is the context for one case that runs a real bd; the case defers
// the cancel it returns. It has no deadline (TestNoRealBdCaseSetsAWholeCase-
// Deadline): what ends a hung bd is realBdCallDeadline, per call, and what a
// stopped test ends is the cancel.
func realBdContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithCancel(context.Background())
}

// bdWithCallDeadline writes into a new directory under root a bd that runs the
// bd at program with a deadline of its own, d, and returns the directory. A bd that
// has not ended by then is killed, and says on standard error which call it was
// and how long it waited, so that the step that hung is in the message the test
// fails with; the exit status is timeout's, 124. `timeout` is run --foreground
// so bd stays in the process group the Gateway made for it and the Gateway can
// still end the whole group.
func bdWithCallDeadline(root, program string, d time.Duration) (string, error) {
	dir, err := os.MkdirTemp(root, "bd-")
	if err != nil {
		return "", err
	}
	seconds := int(d.Seconds())
	script := fmt.Sprintf(`#!/bin/sh
timeout --foreground --kill-after=10 %d %s "$@"
status=$?
if [ "$status" -eq 124 ] || [ "$status" -eq 137 ]; then
	echo "bd $*: no end to it after %d seconds, killed as hung (exit $status)" >&2
fi
exit "$status"
`, seconds, program, seconds)
	return dir, os.WriteFile(filepath.Join(dir, beads.Program), []byte(script), 0o755)
}

// settleExecutable returns once path can be started. A script this test has just
// written is "text file busy" (ETXTBSY) to exec for as long as any process still
// has its write descriptor: the cases of this package run in parallel and each
// starts bd and git, so a fork made between the write's open and its close holds
// that descriptor until the child's own exec. The wait is for that to be over,
// not a guess at how long it takes: the file is started (under a process group of
// its own, ended at once) until the start is not refused with ETXTBSY. Any other
// start error is returned. It fails the case once, after a minute, and not
// before (mw-gq6.920 saw TestAHungBdEndsTheCallAndNamesTheStep fail on it).
func settleExecutable(path string) error {
	deadline := time.Now().Add(time.Minute)
	for {
		cmd := exec.Command(path)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		err := cmd.Start()
		if err == nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Wait()
			return nil
		}
		if !errors.Is(err, syscall.ETXTBSY) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s is still text file busy after a minute: %w", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// mw-gq6.920: TestAHungBdEndsTheCallAndNamesTheStep failed at 0.02 s with "fork/exec
// ...: text file busy", the stand-in written a moment before another case's fork
// held its descriptor. A held write descriptor is made here on purpose, released
// after a while, and settleExecutable must wait for that release and not fail.
func TestASettledScriptIsNotStartedWhileSomeoneStillHasItOpenForWriting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("writing the script: %v", err)
	}
	holder, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("opening the script for writing: %v", err)
	}
	probe := exec.Command(path)
	if err := probe.Run(); !errors.Is(err, syscall.ETXTBSY) {
		holder.Close()
		t.Skipf("this host starts a file held open for writing (got %v), nothing to settle", err)
	}

	var released atomic.Bool
	go func() {
		time.Sleep(150 * time.Millisecond)
		released.Store(true)
		holder.Close()
	}()
	if err := settleExecutable(path); err != nil {
		t.Fatalf("expected the wait to end when the write descriptor was closed, got %v", err)
	}
	if !released.Load() {
		t.Errorf("expected settleExecutable to return only after the write descriptor was closed")
	}
}

// mw-gq6.900: a bd that hangs still ends a case, and the message names the
// call. The stand-in below never answers; the bd with a deadline per call, the
// one every case runs, is given two seconds for it.
func TestAHungBdEndsTheCallAndNamesTheStep(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	dir := t.TempDir()
	hung := filepath.Join(dir, "hung")
	if err := os.MkdirAll(hung, 0o755); err != nil {
		t.Fatalf("making %s: %v", hung, err)
	}
	standIn := filepath.Join(hung, "hung-bd")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\nexec sleep 300\n"), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	wrapped, err := bdWithCallDeadline(dir, standIn, 2*time.Second)
	if err != nil {
		t.Fatalf("making the bd with a deadline per call: %v", err)
	}
	// Both scripts were written a moment ago, beside cases that fork: neither
	// is started until no one has it open for writing (settleExecutable). The
	// 2 s is not a margin load can fail: the stand-in sleeps 300 s, so the
	// call ends at the deadline whatever the host does, only later.
	for _, script := range []string{standIn, filepath.Join(wrapped, beads.Program)} {
		if err := settleExecutable(script); err != nil {
			t.Fatalf("settling %s: %v", script, err)
		}
	}

	gateway := beads.New(vault, beads.WithProgram(filepath.Join(wrapped, beads.Program)))
	_, err = gateway.ShowStory(ctx, "mw-nothing-hangs-here")
	if err == nil {
		t.Fatalf("expected a bd that never answers to end in an error")
	}
	for _, want := range []string{"show", "mw-nothing-hangs-here", "killed as hung"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to name the call and say it hung (%q), got %v", want, err)
		}
	}
}

// throwawayVault makes an empty beads database in a temp directory, a copy of
// the template, and returns the directory it is in.
func throwawayVault(t *testing.T) string {
	t.Helper()
	if templateSkip != "" {
		t.Skip(templateSkip)
	}

	vault := t.TempDir()
	if err := copyTree(templateVault, vault); err != nil {
		t.Fatalf("copying the template database into %s: %v", vault, err)
	}
	return vault
}

// copyTree copies the regular files and directories under src into dst, which
// exists, keeping their permissions.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case info.Mode().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, content, info.Mode().Perm())
		default:
			return fmt.Errorf("%s is neither a file nor a directory", path)
		}
	})
}

// bdRun runs one setup command in the throwaway vault and fails the test if it
// does not succeed. It returns the trimmed standard output, and only that: what
// is said on standard error (a wrapper's notice, a bd warning) is no part of an
// id, and is shown only when the command fails (mw-gq6.1023).
func bdRun(t *testing.T, vault, program string, args ...string) string {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = vault
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s%s", program, strings.Join(args, " "), err, out, errs.String())
	}
	return strings.TrimSpace(string(out))
}

// mw-gq6.1023: on the Laptop the bd on a Builder's PATH is a script that runs
// mw bd, and mw bd says on standard error how long it waited for the host to be
// quiet. bdRun read standard output and standard error as one, so the id a
// create printed came back with that line ahead of it and 22 real-bd cases
// failed on a parent or bead "not found". bdRun reads standard output only.
func TestBdRunReadsOnlyWhatBdWritesToStandardOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "bd")
	body := "#!/bin/sh\necho 'mw bd: waited 1.5s for the host to be quiet' >&2\necho t-mnc\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := settleExecutable(script); err != nil {
		t.Fatalf("starting %s: %v", script, err)
	}
	if got := bdRun(t, dir, script, "create", "A story", "--silent"); got != "t-mnc" {
		t.Errorf("bdRun read %q, want the id bd printed, %q, and nothing of its standard error", got, "t-mnc")
	}
}

// installFormula copies one of the rig's formulas into a throwaway database's
// own formulas directory, which is where bd looks for them first.
func installFormula(t *testing.T, vault, name string) {
	t.Helper()
	dir := filepath.Join(vault, ".beads", "formulas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("making %s: %v", dir, err)
	}
	written, err := os.ReadFile(filepath.Join("..", "..", "formulas", name+".formula.json"))
	if err != nil {
		t.Fatalf("reading the %s formula: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".formula.json"), written, 0o644); err != nil {
		t.Fatalf("installing the %s formula: %v", name, err)
	}
}

func TestGatewayWorksAStoryThroughBeads(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "A walking skeleton", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","formula":"tdd-feature","host":"vps"}`,
		"--silent")
	storyID := bdRun(t, vault, beads.Program, "create", "Beads gateway",
		"--metadata", `{"model":"haiku"}`,
		"--acceptance", "make test passes", "-e", "90",
		"--parent", epicID, "--silent")

	gateway := beads.New(vault)

	// The story's Path is the epic's defaults with the story's override on top.
	detail, err := gateway.ShowStory(ctx, storyID)
	if err != nil {
		t.Fatalf("showing %s: %v", storyID, err)
	}
	if detail.Story.Title != "Beads gateway" || detail.EpicID != epicID {
		t.Errorf("expected the story's title and epic, got %+v", detail)
	}
	if detail.Acceptance != "make test passes" || detail.EstimateMinutes != 90 {
		t.Errorf("expected the acceptance criteria and estimate, got %q and %d", detail.Acceptance, detail.EstimateMinutes)
	}
	path, err := detail.Path()
	if err != nil {
		t.Fatalf("the story has no path: %v", err)
	}
	want := domain.Path{
		Rig:     "millwright",
		Branch:  "main",
		Harness: domain.HarnessClaude,
		Model:   domain.ModelHaiku,
		Effort:  domain.EffortHigh,
		Formula: "tdd-feature",
		Host:    "vps",
	}
	if path != want {
		t.Fatalf("expected the merged path %+v, got %+v", want, path)
	}

	// It is ready on the host its Path names, which it inherits from the epic.
	ready, err := readyInEpic(ctx, gateway, epicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories: %v", err)
	}
	if len(ready) != 1 || ready[0].Story.ID != storyID {
		t.Fatalf("expected %s to be ready on vps, got %+v", storyID, ready)
	}
	if model := ready[0].Merged().Model; model != domain.ModelHaiku {
		t.Errorf("expected a ready story to carry its merged path, got model %q", model)
	}

	// And not on another host.
	elsewhere, err := readyInEpic(ctx, gateway, epicID, "laptop")
	if err != nil {
		t.Fatalf("listing the ready stories for laptop: %v", err)
	}
	if len(elsewhere) != 0 {
		t.Fatalf("expected nothing ready on laptop, got %+v", elsewhere)
	}

	// A dispatcher asks for what is ready anywhere, not under one epic, and for
	// what this host already has in flight.
	anywhere, err := gateway.ReadyForHost(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is ready on vps: %v", err)
	}
	if len(anywhere) != 1 || anywhere[0].Story.ID != storyID {
		t.Fatalf("expected %s to be ready on vps, got %+v", storyID, anywhere)
	}
	if elsewhere, err := gateway.ReadyForHost(ctx, "laptop"); err != nil || len(elsewhere) != 0 {
		t.Fatalf("expected nothing ready on laptop, got %+v: %v", elsewhere, err)
	}
	if inFlight, err := gateway.RunningStories(ctx, "vps"); err != nil || len(inFlight) != 0 {
		t.Fatalf("expected nothing running on vps yet, got %+v: %v", inFlight, err)
	}

	// And mw status, reading from the other host, sees the same story as work
	// pathed away from it — with the epic's defaults overlaid, since that is
	// where its host came from. From the VPS itself it is not work elsewhere.
	inHand, err := gateway.WorkInHand(ctx)
	if err != nil {
		t.Fatalf("listing what is in hand: %v", err)
	}
	away := inHand.Elsewhere("laptop")
	if len(away) != 1 || away[0].Story.ID != storyID || away[0].Merged().Host != "vps" {
		t.Fatalf("expected %s to be work elsewhere as far as laptop is concerned, got %+v", storyID, away)
	}
	if here := inHand.Elsewhere("vps"); len(here) != 0 {
		t.Fatalf("expected nothing pathed away from vps, got %+v", here)
	}

	// Claiming it takes it out of the ready stories.
	if err := gateway.ClaimStory(ctx, storyID); err != nil {
		t.Fatalf("claiming %s: %v", storyID, err)
	}
	ready, err = readyInEpic(ctx, gateway, epicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories after the claim: %v", err)
	}
	if len(ready) != 0 {
		t.Fatalf("expected a claimed story not to be ready, got %+v", ready)
	}

	// A claimed story is what the concurrency cap counts, and releasing the
	// claim makes it ready again — which is what a dispatch that failed after
	// claiming does.
	inFlight, err := gateway.RunningStories(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is running on vps: %v", err)
	}
	if len(inFlight) != 1 || inFlight[0].Story.ID != storyID {
		t.Fatalf("expected %s to be running on vps, got %+v", storyID, inFlight)
	}
	// A claimed story is still work pathed elsewhere: that is exactly the work
	// that strands when its host stops syncing.
	inHand, err = gateway.WorkInHand(ctx)
	if err != nil {
		t.Fatalf("listing what is in hand after the claim: %v", err)
	}
	if away := inHand.Elsewhere("laptop"); len(away) != 1 || away[0].Story.ID != storyID {
		t.Fatalf("expected the claimed %s to still be work elsewhere, got %+v", storyID, away)
	}
	if err := gateway.ReleaseClaim(ctx, storyID); err != nil {
		t.Fatalf("giving back the claim on %s: %v", storyID, err)
	}
	given, err := gateway.ReadyForHost(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is ready after the claim was given back: %v", err)
	}
	if len(given) != 1 || given[0].Story.ID != storyID {
		t.Fatalf("expected %s to be ready again once the claim was given back, got %+v", storyID, given)
	}
	if err := gateway.ClaimStory(ctx, storyID); err != nil {
		t.Fatalf("claiming %s again: %v", storyID, err)
	}

	// A claim given back to held (mw retry --hold, mw-gq6.597) is deferred and
	// unassigned, in the one update, and is not ready for anyone.
	claimed, err := gateway.ShowStory(ctx, storyID)
	if err != nil {
		t.Fatalf("reading who holds %s: %v", storyID, err)
	}
	if err := gateway.HoldClaimHeldBy(ctx, storyID, claimed.Assignee, time.Time{}); err != nil {
		t.Fatalf("giving back the claim on %s to held: %v", storyID, err)
	}
	if detail, err := gateway.ShowStory(ctx, storyID); err != nil || !detail.Held() || detail.Assignee != "" {
		t.Fatalf("expected %s held and unassigned, got %+v: %v", storyID, detail, err)
	}
	if held, err := gateway.ReadyForHost(ctx, "vps"); err != nil || len(held) != 0 {
		t.Fatalf("expected nothing ready once %s was held, got %+v: %v", storyID, held, err)
	}
	if err := gateway.ReleaseStory(ctx, storyID); err != nil {
		t.Fatalf("letting %s through again: %v", storyID, err)
	}
	if err := gateway.ClaimStory(ctx, storyID); err != nil {
		t.Fatalf("claiming %s once more: %v", storyID, err)
	}

	// What mw records on a dispatched story: run=running, with where it runs.
	if err := gateway.SetStoryState(ctx, storyID, application.RunState, application.RunRunning,
		"dispatched by the test"); err != nil {
		t.Fatalf("recording the run state of %s: %v", storyID, err)
	}
	if state := bdRun(t, vault, beads.Program, "state", storyID, application.RunState); state != application.RunRunning {
		t.Fatalf("expected %s to be recorded %s=%s, got %q", storyID, application.RunState, application.RunRunning, state)
	}

	// Metadata written is metadata read back, Path fields included.
	if err := gateway.SetStoryMetadata(ctx, storyID, map[string]string{"effort": "max", "run": "running", application.AttemptsField: "2"}); err != nil {
		t.Fatalf("setting metadata on %s: %v", storyID, err)
	}
	detail, err = gateway.ShowStory(ctx, storyID)
	if err != nil {
		t.Fatalf("showing %s after the write: %v", storyID, err)
	}
	if detail.Merged().Effort != domain.EffortMax {
		t.Errorf("expected the written effort to be read back, got %q", detail.Merged().Effort)
	}
	// bd keeps the count as a number; it comes back as the count.
	if detail.Attempts != 2 || detail.Exhausted {
		t.Errorf("expected the written attempts to be read back as 2, got %d (exhausted %v)", detail.Attempts, detail.Exhausted)
	}
	if detail.Status != beads.StatusInProgress || detail.Assignee == "" {
		t.Errorf("expected a claimed story, got status %q assignee %q", detail.Status, detail.Assignee)
	}

	// A claim whose lease has not run out is not stale. The lease is the claim's
	// own, read back, not the host's clock: a host that takes minutes over the
	// calls since the claim must not make a lease of five minutes lapse.
	stale, err := gateway.StaleClaims(ctx, detail.LeaseExpires.Add(-time.Second))
	if err != nil {
		t.Fatalf("listing the stale claims: %v", err)
	}
	for _, claim := range stale {
		if claim.Story.ID == storyID {
			t.Errorf("expected a fresh claim not to be stale, got %+v", claim)
		}
	}

	// Commenting and closing.
	if err := gateway.CommentOnStory(ctx, storyID, "Green, with a note: bd prints dependencies two ways."); err != nil {
		t.Fatalf("commenting on %s: %v", storyID, err)
	}
	if err := gateway.CloseStory(ctx, storyID, "the gateway reads and writes stories"); err != nil {
		t.Fatalf("closing %s: %v", storyID, err)
	}
	detail, err = gateway.ShowStory(ctx, storyID)
	if err != nil {
		t.Fatalf("showing %s after the close: %v", storyID, err)
	}
	if detail.Status != "closed" {
		t.Fatalf("expected %s to be closed, got status %q", storyID, detail.Status)
	}

	// The rig's own formula, installed where bd pours from, poured for a story:
	// the steps come back in the order they are worked, whatever order bd
	// listed them in, and none of them is offered to a dispatcher as a story of
	// its own — a step bead carries no path, and so belongs to no host.
	installFormula(t, vault, "tdd-feature")
	installed, err := gateway.Formulas(ctx)
	if err != nil {
		t.Fatalf("listing the installed formulas: %v", err)
	}
	if len(installed) != 1 || installed[0] != "tdd-feature" {
		t.Fatalf("expected tdd-feature to be installed, got %q", installed)
	}

	molecule, err := gateway.PourFormula(ctx, "tdd-feature", storyID, "Beads gateway", false)
	if err != nil {
		t.Fatalf("pouring tdd-feature for %s: %v", storyID, err)
	}
	if !molecule.Poured() || molecule.RootID == "" {
		t.Fatalf("expected a poured molecule, got %+v", molecule)
	}
	worked := make([]string, 0, len(molecule.Steps))
	for _, step := range molecule.Steps {
		worked = append(worked, step.Title)
	}
	if len(worked) != 7 {
		t.Fatalf("expected the seven steps of tdd-feature, got %q", worked)
	}
	if !strings.HasPrefix(worked[0], "Understand "+storyID) {
		t.Fatalf("expected the first step to be understanding the story, got %q", worked[0])
	}
	for at, want := range map[int]string{1: "failing", 2: "green", 3: "vet", 6: "closing comment"} {
		if !strings.Contains(worked[at], want) {
			t.Fatalf("expected step %d to be about %q, got %q (all: %q)", at+1, want, worked[at], worked)
		}
	}
	if steps, err := gateway.ReadyForHost(ctx, "vps"); err != nil || len(steps) != 0 {
		t.Fatalf("expected poured steps not to be offered as stories, got %+v: %v", steps, err)
	}

	// What a close-out asks before it lands anything: is every step of the
	// story's formula closed? A step closed the way a session closes its own
	// comes off the list, and the ones left come back in the order they are
	// worked.
	open, err := gateway.OpenSteps(ctx, molecule.RootID)
	if err != nil {
		t.Fatalf("reading the open steps of %s: %v", molecule.RootID, err)
	}
	if len(open) != len(molecule.Steps) || open[0].ID != molecule.Steps[0].ID {
		t.Fatalf("expected every poured step open and in worked order, got %d of %d: %+v",
			len(open), len(molecule.Steps), open)
	}
	bdRun(t, vault, beads.Program, "close", molecule.Steps[0].ID, "--reason", "understood")
	open, err = gateway.OpenSteps(ctx, molecule.RootID)
	if err != nil {
		t.Fatalf("reading the open steps of %s again: %v", molecule.RootID, err)
	}
	if len(open) != len(molecule.Steps)-1 {
		t.Fatalf("expected the closed step to come off the list, got %d of %d", len(open), len(molecule.Steps))
	}
	for _, step := range open {
		if step.ID == molecule.Steps[0].ID {
			t.Fatalf("expected %s to be closed, but it is still open", step.ID)
		}
	}
	if none, err := gateway.OpenSteps(ctx, ""); err != nil || len(none) != 0 {
		t.Fatalf("expected a story with no formula poured to have no open steps, got %+v: %v", none, err)
	}

	// What a dispatch asks before it pours again: is the molecule the story
	// recorded still open, and which of its steps are left? One bd has no record
	// of is missing, not a failure, and a root that is closed is not worked again.
	reopened, err := gateway.OpenMolecule(ctx, molecule.RootID)
	if err != nil {
		t.Fatalf("reading the molecule %s: %v", molecule.RootID, err)
	}
	if reopened.RootID != molecule.RootID || len(reopened.Steps) != len(molecule.Steps)-1 || reopened.Steps[0].ID != open[0].ID {
		t.Fatalf("expected the open molecule with its %d open steps in worked order, got %+v", len(open), reopened)
	}
	if missing, err := gateway.OpenMolecule(ctx, "mw-nope-zzz"); err != nil || missing.Poured() || missing.RootID != "" {
		t.Fatalf("expected a molecule bd has no record of to be none, got %+v: %v", missing, err)
	}
	if none, err := gateway.OpenMolecule(ctx, ""); err != nil || none.RootID != "" {
		t.Fatalf("expected no molecule recorded to be none, got %+v: %v", none, err)
	}
	bdRun(t, vault, beads.Program, "close", molecule.RootID, "--force", "--reason", "finished")
	if closed, err := gateway.OpenMolecule(ctx, molecule.RootID); err != nil || closed.RootID != "" || closed.Poured() {
		t.Fatalf("expected a closed molecule to be none, got %+v: %v", closed, err)
	}

	// And what it writes when it has landed, read back the way mw reads it.
	if err := gateway.SetStoryState(ctx, storyID, application.RunState, application.RunLanded, "landed by the test"); err != nil {
		t.Fatalf("recording the run state of %s: %v", storyID, err)
	}
	state, err := gateway.StoryState(ctx, storyID, application.RunState)
	if err != nil || state != application.RunLanded {
		t.Fatalf("expected %s=%s to be read back, got %q: %v", application.RunState, application.RunLanded, state, err)
	}
	unset, err := gateway.StoryState(ctx, storyID, "nothing-anybody-set")
	if err != nil || unset != "" {
		t.Fatalf("expected a dimension nobody set to read as nothing, got %q: %v", unset, err)
	}

	// The note each host leaves saying when it was last level with the other.
	// Reading one nobody has written is not a failure: it is a host the other
	// has never heard from. `bd sync` itself is never run here — it would reach
	// the factory's real remote — so only the note is exercised against bd.
	key := application.LastSyncKey("vps")
	before, err := gateway.Note(ctx, key)
	if err != nil {
		t.Fatalf("reading %s before anything wrote it: %v", key, err)
	}
	if before != "" {
		t.Fatalf("expected no note yet, got %q", before)
	}
	level := time.Now().UTC().Format(application.LastSyncFormat)
	if err := gateway.SetNote(ctx, key, level); err != nil {
		t.Fatalf("writing %s: %v", key, err)
	}
	after, err := gateway.Note(ctx, key)
	if err != nil {
		t.Fatalf("reading %s: %v", key, err)
	}
	if after != level {
		t.Fatalf("expected %s to be %q, got %q", key, level, after)
	}

	// Taking a note back is how a sync that halted leaves no claim of having
	// been level; clearing one that is already gone is not a failure either.
	if err := gateway.ClearNote(ctx, key); err != nil {
		t.Fatalf("clearing %s: %v", key, err)
	}
	if cleared, err := gateway.Note(ctx, key); err != nil || cleared != "" {
		t.Fatalf("expected %s to be gone after clearing it, got %q: %v", key, cleared, err)
	}
	if err := gateway.ClearNote(ctx, key); err != nil {
		t.Fatalf("expected clearing a note that is not there to be no failure, got %v", err)
	}
}

// What Sweep remembers of a session between runs is a note in bd's key-value
// store, not state on the story: every `bd set-state` files a closed event bead
// under the story, and a sweep every few minutes would file two per pass. This
// shows the note round-trips against a real database and files nothing, where
// set-state files an event, and that the claim time Sweep counts its first
// silence from is read back off a claimed story.
func TestGatewayKeepsWhatSweepSawWithoutFilingEvents(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "A walking skeleton", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","formula":"tdd-feature","host":"vps"}`,
		"--silent")
	storyID := bdRun(t, vault, beads.Program, "create", "A story a sweep watches",
		"--parent", epicID, "--silent")

	gateway := beads.New(vault, beads.WithActor("mw@vps"))
	var _ application.SweepNotes = gateway

	before := time.Now().UTC().Add(-time.Minute)
	if err := gateway.ClaimStory(ctx, storyID); err != nil {
		t.Fatalf("claiming %s: %v", storyID, err)
	}
	running, err := gateway.RunningStories(ctx, "vps")
	if err != nil || len(running) != 1 {
		t.Fatalf("expected %s to be running on vps, got %+v: %v", storyID, running, err)
	}
	if started := running[0].Started; started.Before(before) || started.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("expected %s to have been claimed just now, bd says %v", storyID, started)
	}

	events := func() int {
		out := bdRun(t, vault, beads.Program, "list", "--parent", storyID, "--all", "--limit", "0", "--json")
		return strings.Count(out, `"issue_type": "event"`)
	}
	if got := events(); got != 0 {
		t.Fatalf("expected %s to have no event beads yet, got %d", storyID, got)
	}

	key := application.SweepKey(storyID)
	if seen, err := gateway.Note(ctx, key); err != nil || seen != "" {
		t.Fatalf("expected sweep to remember nothing of %s yet, got %q: %v", storyID, seen, err)
	}
	for _, note := range []string{"0123456789abcdef 1789000000", "fedcba9876543210 1789003600"} {
		if err := gateway.SetNote(ctx, key, note); err != nil {
			t.Fatalf("remembering %q of %s: %v", note, storyID, err)
		}
		if got, err := gateway.Note(ctx, key); err != nil || got != note {
			t.Fatalf("expected %s to be remembered as %q, got %q: %v", storyID, note, got, err)
		}
	}
	if got := events(); got != 0 {
		t.Fatalf("expected remembering what a sweep saw to file no event beads, got %d", got)
	}

	if err := gateway.ClearNote(ctx, key); err != nil {
		t.Fatalf("forgetting %s: %v", storyID, err)
	}
	if got, err := gateway.Note(ctx, key); err != nil || got != "" {
		t.Fatalf("expected sweep to remember nothing of %s after clearing it, got %q: %v", storyID, got, err)
	}

	// The one state sweep does write is a label and a dated line in the story's own
	// notes: bd files no event bead for it (mw-t5shinh.12).
	if err := gateway.SetStoryState(ctx, storyID, application.RunState, application.RunStuck, "stuck, found by the test"); err != nil {
		t.Fatalf("recording %s stuck: %v", storyID, err)
	}
	if got := events(); got != 0 {
		t.Fatalf("expected recording run=stuck to file no event bead, got %d", got)
	}
	if got, err := gateway.StoryState(ctx, storyID, application.RunState); err != nil || got != application.RunStuck {
		t.Fatalf("expected %s to be labelled run:stuck, got %q: %v", storyID, got, err)
	}
	notes := storyNotes(t, vault, storyID)
	if lines := strings.Split(strings.TrimRight(notes, "\n"), "\n"); !strings.HasSuffix(lines[len(lines)-1], " run=stuck mw@vps stuck, found by the test") {
		t.Fatalf("expected the notes to end with a line holding run=stuck and the reason, got %q", notes)
	}
}

// storyNotes is the notes field of one story, as bd shows it.
func storyNotes(t *testing.T, vault, id string) string {
	t.Helper()
	out := bdRun(t, vault, beads.Program, "show", id, "--json")
	var shown []struct {
		Notes string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil || len(shown) != 1 {
		t.Fatalf("reading the notes of %s: %v\n%s", id, err, out)
	}
	return shown[0].Notes
}

// A story's state changes are its label and one dated line each in its own notes,
// in order; a reason with a newline or a quote is kept whole, and mainred moves
// from a bead to fixed leaving one label (mw-t5shinh.12).
func TestGatewayKeepsEachStateChangeAsALineInTheStorysNotes(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	storyID := bdRun(t, vault, beads.Program, "create", "A story whose states are noted", "--silent")
	gateway := beads.New(vault, beads.WithActor("mw@laptop"))

	steps := []struct{ dimension, value, reason string }{
		{application.RunState, application.RunRunning, "dispatched"},
		{application.RunState, application.RunBlocked, "it said \"no\"\nand then stopped"},
		{application.RebaseState, application.RebaseSentBack, "conflicts"},
		{application.MergedTestsState, application.MergedTestsSentBack, "tests red"},
		{application.MainRedState, "mw-bug.7", "main is red"},
		{application.MainRedState, application.MainRedFixed, "fixed"},
	}
	for _, step := range steps {
		if err := gateway.SetStoryState(ctx, storyID, step.dimension, step.value, step.reason); err != nil {
			t.Fatalf("recording %s=%s: %v", step.dimension, step.value, err)
		}
	}

	notes := storyNotes(t, vault, storyID)
	at := 0
	for _, step := range steps {
		line := step.dimension + "=" + step.value + " mw@laptop " + step.reason
		found := strings.Index(notes[at:], line)
		if found < 0 {
			t.Fatalf("expected the notes to hold %q in order after offset %d, got:\n%s", line, at, notes)
		}
		start := strings.LastIndex(notes[:at+found], "\n") + 1
		if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ $`).MatchString(notes[start : at+found]) {
			t.Fatalf("expected the line for %s=%s to begin with a UTC time, got %q", step.dimension, step.value, notes[start:at+found])
		}
		at += found + len(line)
	}
	for dimension, want := range map[string]string{
		application.RunState:         application.RunBlocked,
		application.RebaseState:      application.RebaseSentBack,
		application.MergedTestsState: application.MergedTestsSentBack,
		application.MainRedState:     application.MainRedFixed,
	} {
		if got, err := gateway.StoryState(ctx, storyID, dimension); err != nil || got != want {
			t.Errorf("expected %s=%s, got %q: %v", dimension, want, got, err)
		}
	}
	shown := bdRun(t, vault, beads.Program, "show", storyID, "--json")
	if got := strings.Count(shown, `"mainred:`); got != 1 {
		t.Errorf("expected exactly one mainred label, got %d:\n%s", got, shown)
	}
	if got := strings.Count(shown, `"run:`); got != 1 {
		t.Errorf("expected exactly one run label, got %d:\n%s", got, shown)
	}
}

// mw doctor writes a note per check under application.DoctorNotePrefix, and
// mw millhand tick finds every one of them without knowing the checks' names
// ahead of time, by NotesWithPrefix over bd's own `kv list --json`. This
// shows that round trip against a real database: writing two checks' notes
// and a note outside the prefix, and reading back only the two that match.
func TestGatewayNotesWithPrefixFindsTheDoctorsNotes(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	gateway := beads.New(vault)
	var _ application.DoctorNotes = gateway

	if found, err := gateway.NotesWithPrefix(ctx, application.DoctorNotePrefix); err != nil || len(found) != 0 {
		t.Fatalf("expected no doctor notes yet, got %+v: %v", found, err)
	}

	wifi := application.DoctorNoteKey("laptop", "wifi")
	tunnel := application.DoctorNoteKey("laptop", "tunnel")
	if err := gateway.SetNote(ctx, wifi, "2026-09-23T12:00:00Z cannot-tell faulty (waiting 5m)"); err != nil {
		t.Fatalf("writing %s: %v", wifi, err)
	}
	if err := gateway.SetNote(ctx, tunnel, "2026-09-23T12:00:00Z damped restart failed"); err != nil {
		t.Fatalf("writing %s: %v", tunnel, err)
	}
	if err := gateway.SetNote(ctx, "not-a-doctor-note", "unrelated"); err != nil {
		t.Fatalf("writing an unrelated note: %v", err)
	}

	found, err := gateway.NotesWithPrefix(ctx, application.DoctorNotePrefix)
	if err != nil {
		t.Fatalf("reading the doctor notes: %v", err)
	}
	if len(found) != 2 || found[wifi] == "" || found[tunnel] == "" {
		t.Fatalf("expected exactly the two doctor notes, got %+v", found)
	}

	if err := gateway.ClearNote(ctx, wifi); err != nil {
		t.Fatalf("clearing %s: %v", wifi, err)
	}
	found, err = gateway.NotesWithPrefix(ctx, application.DoctorNotePrefix)
	if err != nil {
		t.Fatalf("reading the doctor notes after clearing one: %v", err)
	}
	if len(found) != 1 || found[tunnel] == "" {
		t.Fatalf("expected only the tunnel note left, got %+v", found)
	}
}

// A story is filed with no parent only when it says it is standalone: the swap
// of a backend whose landed story had no epic (mw-5kuu6z).
func TestGatewayFilesAStandaloneStoryOnlyWhenItSaysSo(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	gateway := beads.New(vault)
	if _, err := gateway.CreateStory(ctx, application.NewStory{Title: "Forgot the epic"}); err == nil {
		t.Fatalf("expected a story with no epic and no say-so to be refused")
	}
	id, err := gateway.CreateStory(ctx, application.NewStory{Title: "A swap with no epic", Standalone: true, Labels: []string{application.LabelHitl}})
	if err != nil {
		t.Fatalf("filing the standalone story: %v", err)
	}
	if err := gateway.ReleaseStory(ctx, id); err != nil {
		t.Fatalf("releasing %s: %v", id, err)
	}
	detail, err := gateway.ShowStory(ctx, id)
	if err != nil {
		t.Fatalf("showing %s: %v", id, err)
	}
	if detail.EpicID != "" || detail.Status != application.StatusOpen || !detail.Hitl() {
		t.Errorf("expected an open hitl story under no epic, got %+v", detail)
	}
}

// Filing a plan is the other half of the gateway: it writes beads rather than
// reading them. Everything here goes into one throwaway database too.
func TestGatewayFilesAnEpicWithItsStoriesHeld(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	gateway := beads.New(vault)
	defaults := domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "vps",
	}

	epicID, err := gateway.CreateEpic(ctx, application.NewEpic{
		Title:           "Walking skeleton",
		Description:     "The smallest mw that closes the loop.",
		SuccessCriteria: "One story goes from the plan file to a commit.",
		Priority:        1,
		Defaults:        defaults,
	})
	if err != nil {
		t.Fatalf("filing the epic: %v", err)
	}

	first, err := gateway.CreateStory(ctx, application.NewStory{
		EpicID:          epicID,
		Title:           "Go module and the Path domain",
		Description:     "Create the module.",
		Acceptance:      "make test passes.",
		Priority:        1,
		EstimateMinutes: 60,
	})
	if err != nil {
		t.Fatalf("filing the first story: %v", err)
	}
	second, err := gateway.CreateStory(ctx, application.NewStory{
		EpicID:     epicID,
		Title:      "First formulas",
		Acceptance: "Both formulas cook.",
		Priority:   2,
		Overrides:  domain.Path{Model: domain.ModelSonnet, Formula: "chore"},
		Needs:      []string{first},
		Labels:     []string{"demo"},
	})
	if err != nil {
		t.Fatalf("filing the second story: %v", err)
	}

	// Held: beads offers a dispatcher neither of them, path or no path.
	ready, err := readyInEpic(ctx, gateway, epicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories of a held plan: %v", err)
	}
	if len(ready) != 0 {
		t.Fatalf("expected a held plan to leave nothing ready, got %+v", ready)
	}

	// The story carries its structured fields and its path override.
	detail, err := gateway.ShowStory(ctx, second)
	if err != nil {
		t.Fatalf("showing %s: %v", second, err)
	}
	if detail.Acceptance != "Both formulas cook." || detail.EpicID != epicID {
		t.Errorf("expected the filed story's acceptance criteria and epic, got %+v", detail)
	}
	if len(detail.Labels) != 1 || detail.Labels[0] != "demo" {
		t.Errorf("expected the filed story to carry the label demo, got %v", detail.Labels)
	}

	// A waiver is a label and a comment on the epic, and the epic reads back
	// with its description and the label, as mw status needs.
	if err := gateway.AddLabel(ctx, epicID, domain.WaiverLabel(true, "Demo")); err != nil {
		t.Fatalf("labelling the epic: %v", err)
	}
	if err := gateway.CommentOnStory(ctx, epicID, `Epic requirement waived: Demo. The Governor's word: "no demo"`); err != nil {
		t.Fatalf("commenting on the epic: %v", err)
	}
	shown, err := gateway.ShowBeads(ctx, []string{epicID})
	if err != nil || len(shown) != 1 {
		t.Fatalf("reading the epic as a bead: %v, %d beads", err, len(shown))
	}
	if !domain.Waives(shown[0].Labels, domain.Shortfall{Name: "Demo", Section: true}) || !strings.Contains(shown[0].Description, "The smallest mw") {
		t.Errorf("expected the epic to read back with its waiver label and description, got %+v", shown[0])
	}
	path, err := detail.Path()
	if err != nil {
		t.Fatalf("the filed story has no path: %v", err)
	}
	want := defaults
	want.Model, want.Formula = domain.ModelSonnet, "chore"
	if path != want {
		t.Errorf("expected the filed story's path %+v, got %+v", want, path)
	}

	// An epic's success criteria are where bd lint looks for them.
	epic, err := gateway.ShowStory(ctx, epicID)
	if err != nil {
		t.Fatalf("showing %s: %v", epicID, err)
	}
	if !strings.Contains(epic.Description, "## Success Criteria") {
		t.Errorf("expected the epic to carry its success criteria, got %q", epic.Description)
	}

	// The whole epic read back is what `mw release` prints and releases from:
	// the epic's title and defaults, and its stories in the order they were
	// filed, each with what it waits on and what it is.
	whole, err := gateway.ShowEpic(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the epic %s: %v", epicID, err)
	}
	if whole.ID != epicID || whole.Title != "Walking skeleton" || whole.Defaults != defaults {
		t.Errorf("expected the epic's id, title and defaults, got %+v", whole)
	}
	if len(whole.Stories) != 2 || whole.Stories[0].Story.ID != first || whole.Stories[1].Story.ID != second {
		t.Fatalf("expected %s then %s, got %+v", first, second, application.EpicDetail{Stories: whole.Stories}.Stories)
	}
	if !whole.Stories[0].Held() || !whole.Stories[1].Held() {
		t.Errorf("expected both stories to be read back held, got %q and %q",
			whole.Stories[0].Status, whole.Stories[1].Status)
	}
	if got := whole.Stories[0].Needs; len(got) != 0 {
		t.Errorf("expected %s to wait on nothing, got %v", first, got)
	}
	if got := whole.Stories[1].Needs; len(got) != 1 || got[0] != first {
		t.Errorf("expected %s to wait on %s, got %v", second, first, got)
	}
	if got := whole.Stories[1].Merged().Formula; got != "chore" {
		t.Errorf("expected the story's own formula over the epic's, got %q", got)
	}
	// The bounded read of the unfinished stories (mw-gq6.1934) is a bd list
	// real bd takes, and a held (deferred) story is one of them.
	unfinished, err := gateway.ShowEpicUnfinished(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the unfinished stories of %s: %v", epicID, err)
	}
	if unfinished.Defaults != defaults || len(unfinished.Stories) != 2 || unfinished.Stories[0].Story.ID != first || unfinished.Stories[1].Story.ID != second {
		t.Fatalf("expected %s then %s, both held, under the epic's defaults, got %+v", first, second, unfinished)
	}
	if _, err := gateway.ShowEpic(ctx, "t-nope"); err == nil {
		t.Error("expected reading an epic nobody filed to fail")
	}
	if _, err := gateway.ShowEpic(ctx, first); err == nil {
		t.Errorf("expected reading the story %s as an epic to fail", first)
	}

	// bd's own lint is the cheapest check that what was filed is specified
	// well enough to be worked: it exits 1 and says what is missing when an
	// epic has no success criteria or a story no acceptance criteria.
	if said := bdRun(t, vault, beads.Program, "lint", epicID, first, second); !strings.Contains(said, "No template warnings") {
		t.Errorf("expected a filed plan to pass bd lint, got %q", said)
	}

	// Released: the one that waits on nothing is ready, the other is not.
	for _, id := range []string{first, second} {
		if err := gateway.ReleaseStory(ctx, id); err != nil {
			t.Fatalf("releasing %s: %v", id, err)
		}
	}
	ready, err = readyInEpic(ctx, gateway, epicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories of a released plan: %v", err)
	}
	if len(ready) != 1 || ready[0].Story.ID != first {
		t.Fatalf("expected only %s to be ready, got %+v", first, ready)
	}

	// The story waiting on it is released too, but not ready: it is blocked,
	// with the epic's defaults overlaid the same way ShowStory reads them.
	blocked, err := gateway.BlockedForHost(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is blocked on vps: %v", err)
	}
	if len(blocked) != 1 || blocked[0].Story.ID != second {
		t.Fatalf("expected only %s to be blocked, got %+v", second, blocked)
	}
	if got := blocked[0].Merged().Formula; got != "chore" {
		t.Errorf("expected the blocked story's own formula over the epic's, got %q", got)
	}
	if elsewhere, err := gateway.BlockedForHost(ctx, "laptop"); err != nil || len(elsewhere) != 0 {
		t.Fatalf("expected nothing blocked on laptop, got %+v: %v", elsewhere, err)
	}

	// And beads lets the second one through once the first is closed.
	if err := gateway.CloseStory(ctx, first, "worked"); err != nil {
		t.Fatalf("closing %s: %v", first, err)
	}
	ready, err = readyInEpic(ctx, gateway, epicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories after the close: %v", err)
	}
	if len(ready) != 1 || ready[0].Story.ID != second {
		t.Fatalf("expected %s to be ready once %s is closed, got %+v", second, first, ready)
	}
	if blocked, err := gateway.BlockedForHost(ctx, "vps"); err != nil || len(blocked) != 0 {
		t.Fatalf("expected nothing blocked once %s is closed, got %+v: %v", first, blocked, err)
	}
	// And it no longer says it waits on it: a wait on work that is finished is
	// not a wait, and bd hands the whole blocking bead over with its status, so
	// a story read on its own can say which of its waits are still waits.
	stillWaiting, err := gateway.ShowStory(ctx, second)
	if err != nil {
		t.Fatalf("reading %s back: %v", second, err)
	}
	if len(stillWaiting.Needs) != 0 {
		t.Errorf("expected %s to wait on nothing once %s is closed, got %v", second, first, stillWaiting.Needs)
	}

	// A story that is finished is still part of its epic: the tree a release
	// prints shows the work already done, so the reading asks bd for the closed
	// ones too, which its listing leaves out by default.
	whole, err = gateway.ShowEpic(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the epic %s after the close: %v", epicID, err)
	}
	if len(whole.Stories) != 2 || whole.Stories[0].Story.ID != first {
		t.Fatalf("expected the closed story to still be part of the epic, got %+v", whole.Stories)
	}
	if !whole.Stories[0].Closed() {
		t.Errorf("expected %s to be read back closed, got %q", first, whole.Stories[0].Status)
	}

	// The listing reads only direct children, so an epic filed under the epic
	// comes back among them: marked as an epic, which is how a tree tells it from
	// a story, and readable in its own right.
	child := bdRun(t, vault, beads.Program, "create", "Later work", "-t", "epic", "--parent", epicID, "--silent")
	whole, err = gateway.ShowEpic(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the epic %s with an epic under it: %v", epicID, err)
	}
	if len(whole.Stories) != 3 {
		t.Fatalf("expected the two stories and the child epic, got %+v", whole.Stories)
	}
	for _, detail := range whole.Stories {
		if got := detail.Story.ID == child; detail.IsEpic != got {
			t.Errorf("expected %s to be an epic: %v, got %v", detail.Story.ID, got, detail.IsEpic)
		}
	}
	if _, err := gateway.ShowEpic(ctx, child); err != nil {
		t.Errorf("expected the child epic %s to be readable as an epic: %v", child, err)
	}
}

// The dogfood failure of 2026-09-19, against a real bd: `mw dispatch` claimed a
// story under whatever name the shell that ran it carried, and the `mw next`
// chained onto the session ran with the Builder's BEADS_ACTOR, so bd refused the
// close — "assignee is root, actor is builder@vps". A gateway that names itself
// on every call claims and closes under one name whatever the environment says,
// and this test runs both halves the way Dispatch and Next run them.
func TestAStoryClaimedTheWayDispatchDoesIsClosedTheWayNextDoes(t *testing.T) {
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	// The environment of a Builder session: its own name, which is not the name
	// the dispatcher claimed under.
	t.Setenv("BEADS_ACTOR", "builder@vps")

	epicID := bdRun(t, vault, beads.Program, "create", "A walking skeleton", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"vps"}`,
		"--silent")
	claimed := bdRun(t, vault, beads.Program, "create", "A story mw claims and closes",
		"--parent", epicID, "--silent")
	byHand := bdRun(t, vault, beads.Program, "create", "A story mw claims and somebody else tries to close",
		"--parent", epicID, "--silent")

	mw := beads.New(vault, beads.WithActor("mw@vps"))

	// What `mw dispatch` does.
	if err := mw.ClaimStory(ctx, claimed); err != nil {
		t.Fatalf("claiming %s the way a dispatch does: %v", claimed, err)
	}
	// What `mw next` does at the end of the session, in the session's own
	// environment.
	if err := mw.CloseStory(ctx, claimed, "landed on main, 3 commits"); err != nil {
		t.Fatalf("closing %s the way a close-out does: %v", claimed, err)
	}
	detail, err := mw.ShowStory(ctx, claimed)
	if err != nil {
		t.Fatalf("reading %s back: %v", claimed, err)
	}
	if !detail.Closed() {
		t.Fatalf("expected %s to be closed, got %q", claimed, detail.Status)
	}

	// And the refusal this story exists because of, still there: a gateway that
	// names nobody acts as whatever BEADS_ACTOR says, and bd will not let it
	// close what mw claimed. That is why the name is passed rather than left to
	// the environment — and it is the escape hatch too, the other way round: a
	// story claimed by hand as root is closed by hand with `bd --actor root`.
	if err := mw.ClaimStory(ctx, byHand); err != nil {
		t.Fatalf("claiming %s the way a dispatch does: %v", byHand, err)
	}
	err = beads.New(vault).CloseStory(ctx, byHand, "closed by somebody else")
	if err == nil {
		t.Fatalf("expected bd to refuse a close of %s by an actor that is not the assignee", byHand)
	}
	if !strings.Contains(err.Error(), "mw@vps") {
		t.Fatalf("expected the refusal to name the assignee mw@vps, got %q", err)
	}
	if err := beads.New(vault, beads.WithActor("mw@vps")).CloseStory(ctx, byHand, "closed under the same name"); err != nil {
		t.Fatalf("closing %s under the name it was claimed under: %v", byHand, err)
	}
}

// A batch lands on one host the stories queued on others (mw-gq6.1954): a story
// claimed by mw@desktop is closed by the landing under mw@laptop. bd refuses a
// close by an actor that is not the assignee, so the gateway's close is the one
// write that closes a story another mw@<host> holds, whatever status the queue
// left it in; a claim held by a name that is not mw@<host> stays refused.
func TestAStoryAnotherHostClaimedIsClosedByTheBatchLandingOnThisOne(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "A walking skeleton", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"desktop"}`,
		"--silent")
	story := func(title string) string {
		return bdRun(t, vault, beads.Program, "create", title, "--parent", epicID, "--silent")
	}
	desktop := beads.New(vault, beads.WithActor("mw@desktop"))
	laptop := beads.New(vault, beads.WithActor("mw@laptop"))

	// Claimed on the desktop and still in progress, as a queued story is.
	inProgress := story("A story queued on the desktop, in progress")
	if err := desktop.ClaimStory(ctx, inProgress); err != nil {
		t.Fatalf("claiming %s on the desktop: %v", inProgress, err)
	}
	if err := laptop.CloseStory(ctx, inProgress, "landed on main, batch 960"); err != nil {
		t.Fatalf("closing %s, claimed by mw@desktop, as mw@laptop: %v", inProgress, err)
	}

	// Claimed on the desktop and left open, as a hold and un-hold of a queued
	// story leaves it: open, still assigned.
	open := story("A story queued on the desktop, open and claimed")
	if err := desktop.ClaimStory(ctx, open); err != nil {
		t.Fatalf("claiming %s on the desktop: %v", open, err)
	}
	bdRun(t, vault, beads.Program, "update", open, "--status", "open")
	if err := laptop.CloseStory(ctx, open, "landed on main, batch 960"); err != nil {
		t.Fatalf("closing %s, open and claimed by mw@desktop, as mw@laptop: %v", open, err)
	}

	for _, id := range []string{inProgress, open} {
		detail, err := laptop.ShowStory(ctx, id)
		if err != nil {
			t.Fatalf("reading %s back: %v", id, err)
		}
		if !detail.Closed() {
			t.Fatalf("expected %s to be closed, got %q", id, detail.Status)
		}
	}

	// A claim held by anyone but an mw host is still refused, in progress or open.
	for _, holder := range []string{"builder@cloud1", "jwhite"} {
		for _, status := range []string{"in_progress", "open"} {
			id := story("A story held by " + holder + " (" + status + ")")
			bdRun(t, vault, beads.Program, "update", id, "--assignee", holder, "--status", status)
			err := laptop.CloseStory(ctx, id, "landed on main, batch 960")
			if err == nil {
				t.Fatalf("expected a close of %s, held by %s (%s), to be refused", id, holder, status)
			}
			if !strings.Contains(err.Error(), holder) {
				t.Fatalf("expected the refusal to name the holder %s, got %q", holder, err)
			}
			detail, showErr := laptop.ShowStory(ctx, id)
			if showErr != nil {
				t.Fatalf("reading %s back: %v", id, showErr)
			}
			if detail.Closed() {
				t.Fatalf("%s, held by %s, was closed all the same", id, holder)
			}
		}
	}
}

// A story labelled hitl is one the Governor must be present for. The gateway
// has to tell that label on every way it reads a story that a dispatch reads:
// one story shown, an epic's listing, what is ready, and what is running.
func TestGatewayTellsAStorysLabels(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "An epic", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"vps"}`,
		"--silent")
	// --no-inherit-labels: bd hands a parent's labels down to its children, and
	// what is wanted here is the labels a story was given itself.
	withLabel := bdRun(t, vault, beads.Program, "create", "With the Governor", "--parent", epicID,
		"--labels", "hitl,other", "--no-inherit-labels", "--silent")
	plain := bdRun(t, vault, beads.Program, "create", "On its own", "--parent", epicID,
		"--no-inherit-labels", "--silent")

	gateway := beads.New(vault)

	shown, err := gateway.ShowStory(ctx, withLabel)
	if err != nil {
		t.Fatalf("showing %s: %v", withLabel, err)
	}
	if got := append([]string(nil), shown.Labels...); !slicesEqual(sorted(got), []string{"hitl", "other"}) {
		t.Errorf("expected %s to carry the labels hitl and other, got %q", withLabel, got)
	}
	if !shown.Hitl() {
		t.Errorf("expected %s to be a story the Governor must be present for", withLabel)
	}
	if shown, err := gateway.ShowStory(ctx, plain); err != nil || len(shown.Labels) != 0 || shown.Hitl() {
		t.Errorf("expected %s to carry no labels, got %+v: %v", plain, shown, err)
	}

	epic, err := gateway.ShowEpic(ctx, epicID)
	if err != nil {
		t.Fatalf("showing the epic %s: %v", epicID, err)
	}
	if hitl := hitlIDs(epic.Stories); len(hitl) != 1 || hitl[0] != withLabel {
		t.Errorf("expected only %s in the epic to be hitl, got %q", withLabel, hitl)
	}

	ready, err := gateway.ReadyForHost(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is ready on vps: %v", err)
	}
	if len(ready) != 2 {
		t.Fatalf("expected both stories to be ready on vps, got %+v", ready)
	}
	if hitl := hitlIDs(ready); len(hitl) != 1 || hitl[0] != withLabel {
		t.Errorf("expected only %s among what is ready to be hitl, got %q", withLabel, hitl)
	}

	if err := gateway.ClaimStory(ctx, withLabel); err != nil {
		t.Fatalf("claiming %s: %v", withLabel, err)
	}
	running, err := gateway.RunningStories(ctx, "vps")
	if err != nil {
		t.Fatalf("listing what is running on vps: %v", err)
	}
	if len(running) != 1 || !running[0].Hitl() {
		t.Errorf("expected %s to be running on vps and hitl, got %+v", withLabel, running)
	}
}

// A story whose Path says host=auto is ready on every host, while one that names
// a host is ready only there; once claimed and given this host's name it is
// running on that host alone.
func TestGatewayOffersAnAutoStoryToEveryHost(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "An epic", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"vps"}`,
		"--silent")
	anywhere := bdRun(t, vault, beads.Program, "create", "Runs anywhere", "--parent", epicID,
		"--metadata", `{"host":"auto"}`, "--silent")
	bdRun(t, vault, beads.Program, "create", "Runs on the vps", "--parent", epicID, "--silent")

	gateway := beads.New(vault)
	laptop, err := gateway.ReadyForHost(ctx, "laptop")
	if err != nil {
		t.Fatalf("listing what is ready on laptop: %v", err)
	}
	if len(laptop) != 1 || laptop[0].Story.ID != anywhere {
		t.Fatalf("expected only %s ready on laptop, got %+v", anywhere, laptop)
	}
	if vps, err := gateway.ReadyForHost(ctx, "vps"); err != nil || len(vps) != 2 {
		t.Fatalf("expected both stories ready on vps, got %+v: %v", vps, err)
	}

	if err := gateway.ClaimStory(ctx, anywhere); err != nil {
		t.Fatalf("claiming %s: %v", anywhere, err)
	}
	if err := gateway.SetStoryMetadata(ctx, anywhere, map[string]string{"host": "laptop"}); err != nil {
		t.Fatalf("writing the host of %s: %v", anywhere, err)
	}
	if running, err := gateway.RunningStories(ctx, "laptop"); err != nil || len(running) != 1 {
		t.Fatalf("expected %s running on laptop, got %+v: %v", anywhere, running, err)
	}
	if running, err := gateway.RunningStories(ctx, "vps"); err != nil || len(running) != 0 {
		t.Fatalf("expected nothing running on vps, got %+v: %v", running, err)
	}
	if away, err := gateway.RunningElsewhere(ctx, "vps"); err != nil || len(away) != 1 || away[0].Story.ID != anywhere {
		t.Fatalf("expected %s running beside vps, on laptop, got %+v: %v", anywhere, away, err)
	}
	if away, err := gateway.RunningElsewhere(ctx, "laptop"); err != nil || len(away) != 0 {
		t.Fatalf("expected nothing running beside laptop, got %+v: %v", away, err)
	}
}

// A bead labelled hitl that no epic gave a Path — the ticket a Mayor files for
// the Governor — is found by its label alone, if it is open and not blocked;
// one that is closed, blocked, claimed or unlabelled is not.
func TestGatewayListsWhatIsReadyUnderALabelWhateverItsPath(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "An epic", "-t", "epic",
		"--metadata", `{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","host":"laptop"}`,
		"--silent")
	pathless := bdRun(t, vault, beads.Program, "create", "Governor: turn on the mail notifier",
		"--labels", "hitl,wayfinder:task", "--priority", "1", "--silent")
	pathed := bdRun(t, vault, beads.Program, "create", "A story for the Governor", "--parent", epicID,
		"--labels", "hitl", "--no-inherit-labels", "--silent")
	closed := bdRun(t, vault, beads.Program, "create", "Already done", "--labels", "hitl", "--silent")
	bdRun(t, vault, beads.Program, "close", closed, "--reason", "done")
	blocker := bdRun(t, vault, beads.Program, "create", "The errand first", "--silent")
	blocked := bdRun(t, vault, beads.Program, "create", "The errand after", "--labels", "hitl", "--silent")
	bdRun(t, vault, beads.Program, "dep", "add", blocked, blocker)
	claimed := bdRun(t, vault, beads.Program, "create", "Being done now", "--labels", "hitl", "--silent")
	bdRun(t, vault, beads.Program, "update", claimed, "--claim")
	bdRun(t, vault, beads.Program, "create", "Not for the Governor", "--silent")

	found, err := beads.New(vault).ReadyWithLabel(ctx, application.LabelHitl)
	if err != nil {
		t.Fatalf("listing what is ready under hitl: %v", err)
	}
	var ids []string
	for _, story := range found {
		ids = append(ids, story.Story.ID)
	}
	if want := sorted([]string{pathless, pathed}); !slicesEqual(sorted(ids), want) {
		t.Fatalf("expected %q ready under hitl, got %q", want, ids)
	}
	for _, story := range found {
		switch story.Story.ID {
		case pathless:
			if got := story.Merged().Rig; got != "" || story.Priority != 1 {
				t.Errorf("expected %s to have no rig and priority 1, got rig %q priority %d", pathless, got, story.Priority)
			}
		case pathed:
			if got := story.Merged().Host; got != "laptop" {
				t.Errorf("expected %s to inherit the host laptop, got %q", pathed, got)
			}
		}
	}
}

// mw-tfne4.17: postern's snapshot reads several live epics and several
// stories' comments without paying one bd call per epic and per story. This
// checks ShowEpics and StoriesComments, each in a single bd call, against two
// epics with children and comments, and that they report exactly what
// calling ShowEpic and StoryComments once per id would have.
func TestGatewayReadsSeveralEpicsAndStoriesCommentsInOneCallEach(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	firstEpic := bdRun(t, vault, beads.Program, "create", "First epic", "-t", "epic", "-p", "1", "--silent")
	firstChild := bdRun(t, vault, beads.Program, "create", "First epic's child", "--parent", firstEpic, "--silent")
	bdRun(t, vault, beads.Program, "comments", "add", firstChild, "First child's first comment.")
	bdRun(t, vault, beads.Program, "comments", "add", firstChild, "First child's second comment.")

	secondEpic := bdRun(t, vault, beads.Program, "create", "Second epic", "-t", "epic", "-p", "2", "--silent")
	secondChild := bdRun(t, vault, beads.Program, "create", "Second epic's child", "--parent", secondEpic, "--silent")
	bdRun(t, vault, beads.Program, "comments", "add", secondChild, "Second child's only comment.")

	gateway := beads.New(vault)

	epics, err := gateway.ShowEpics(ctx, []string{firstEpic, secondEpic})
	if err != nil {
		t.Fatalf("reading both epics: %v", err)
	}
	if len(epics) != 2 {
		t.Fatalf("expected both epics, got %+v", epics)
	}
	for i, id := range []string{firstEpic, secondEpic} {
		want, err := gateway.ShowEpic(ctx, id)
		if err != nil {
			t.Fatalf("reading %s on its own: %v", id, err)
		}
		if epics[i].ID != want.ID || epics[i].Title != want.Title || epics[i].Status != want.Status ||
			epics[i].Priority != want.Priority || len(epics[i].Stories) != len(want.Stories) {
			t.Fatalf("expected ShowEpics(%s) to match ShowEpic(%s), got %+v want %+v", id, id, epics[i], want)
		}
	}
	if _, err := gateway.ShowEpics(ctx, []string{firstEpic, "t-nope"}); err == nil {
		t.Error("expected reading an epic nobody filed among a batch to fail")
	}

	comments, err := gateway.StoriesComments(ctx, []string{firstChild, secondChild})
	if err != nil {
		t.Fatalf("reading both children's comments: %v", err)
	}
	if len(comments[firstChild]) != 2 || comments[firstChild][0].Text != "First child's first comment." ||
		comments[firstChild][1].Text != "First child's second comment." {
		t.Errorf("expected %s's two comments oldest first, got %+v", firstChild, comments[firstChild])
	}
	if len(comments[secondChild]) != 1 || comments[secondChild][0].Text != "Second child's only comment." {
		t.Errorf("expected %s's one comment, got %+v", secondChild, comments[secondChild])
	}

	if empty, err := gateway.StoriesComments(ctx, nil); err != nil || len(empty) != 0 {
		t.Errorf("expected no ids to read nothing without failing, got %+v: %v", empty, err)
	}
}

// mw-t64a3.12: a bead's page is read in one bd show and a bd list per tree, and
// says what the separate reads — ShowBeads, StoryComments, ShowEpic — say.
func TestGatewayReadsABeadPageAsTheSeparateReadsDo(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epic := bdRun(t, vault, beads.Program, "create", "The epic", "-t", "epic", "--silent",
		"--metadata", `{"rig":"postern","model":"sonnet"}`)
	story := bdRun(t, vault, beads.Program, "create", "The story", "--parent", epic, "--silent",
		"--metadata", `{"model":"opus"}`)
	after := bdRun(t, vault, beads.Program, "create", "After", "--parent", epic, "--silent", "--deps", "blocked-by:"+story)
	child := bdRun(t, vault, beads.Program, "create", "Sub-epic", "-t", "epic", "--parent", epic, "--silent")
	grandchild := bdRun(t, vault, beads.Program, "create", "Grandchild", "--parent", child, "--silent")
	bdRun(t, vault, beads.Program, "comments", "add", story, "First word.")
	bdRun(t, vault, beads.Program, "comments", "add", story, "Second word.")

	gateway := beads.New(vault)

	page, found, err := gateway.ShowBeadPage(ctx, story)
	if err != nil || !found {
		t.Fatalf("reading the page of %s: found %v, %v", story, found, err)
	}
	wantBead, err := gateway.ShowBeads(ctx, []string{story})
	if err != nil || len(wantBead) != 1 {
		t.Fatalf("reading %s on its own: %+v, %v", story, wantBead, err)
	}
	if !reflect.DeepEqual(page.Bead, wantBead[0]) {
		t.Errorf("expected the page's bead to be ShowBeads's, got %+v want %+v", page.Bead, wantBead[0])
	}
	wantComments, err := gateway.StoryComments(ctx, story)
	if err != nil {
		t.Fatal(err)
	}
	if len(wantComments) != 2 || !reflect.DeepEqual(page.Comments, wantComments) {
		t.Errorf("expected the page's comments to be StoryComments's, got %+v want %+v", page.Comments, wantComments)
	}
	wantParent, err := gateway.ShowEpic(ctx, epic)
	if err != nil {
		t.Fatal(err)
	}
	// ShowEpic counts each child's open children (mw-gq6.1095); a bead page is held
	// to three bd calls and does not, so the two agree on everything else.
	uncounted := append([]application.StoryDetail(nil), wantParent.Stories...)
	for i := range uncounted {
		uncounted[i].Children = 0
	}
	if page.Parent == nil || page.Parent.Defaults != wantParent.Defaults || !reflect.DeepEqual(page.Parent.Stories, uncounted) {
		t.Errorf("expected the page's parent to be ShowEpic's, got %+v want %+v", page.Parent, wantParent)
	}
	if page.Children != nil {
		t.Errorf("expected a story to have no children, got %+v", page.Children)
	}
	if len(page.Parent.Stories) != 3 || page.Parent.Stories[1].Story.ID != after {
		t.Errorf("expected the epic's three children in filed order, got %+v", page.Parent.Stories)
	}
	// A listing of an epic's children counts each one's own open children, so a
	// child with children of its own reads as a parent (mw-gq6.1095).
	for _, filed := range wantParent.Stories {
		if want := map[bool]int{true: 1, false: 0}[filed.Story.ID == child]; filed.Children != want {
			t.Errorf("expected %s to count %d open children, got %d", filed.Story.ID, want, filed.Children)
		}
	}

	// An epic with a parent: its own children and its parent's.
	subPage, found, err := gateway.ShowBeadPage(ctx, child)
	if err != nil || !found {
		t.Fatalf("reading the page of %s: found %v, %v", child, found, err)
	}
	wantChildren, err := gateway.ShowEpic(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if len(subPage.Children) != 1 || subPage.Children[0].Story.ID != grandchild ||
		!reflect.DeepEqual(subPage.Children, wantChildren.Stories) {
		t.Errorf("expected %s's one child, got %+v", child, subPage.Children)
	}
	if subPage.Parent == nil || len(subPage.Parent.Stories) != 3 {
		t.Errorf("expected the sub-epic's parent's children, got %+v", subPage.Parent)
	}

	// A story whose parent is not an epic leaves the parent off the page.
	orphaned := bdRun(t, vault, beads.Program, "create", "Under a task", "--parent", story, "--silent")
	under, found, err := gateway.ShowBeadPage(ctx, orphaned)
	if err != nil || !found || under.Parent != nil {
		t.Errorf("expected a page with no parent for a story under a task, got %+v found %v: %v", under.Parent, found, err)
	}

	// A task is a parent too: its page lists its children.
	taskPage, found, err := gateway.ShowBeadPage(ctx, story)
	if err != nil || !found || len(taskPage.Children) != 1 || taskPage.Children[0].Story.ID != orphaned {
		t.Errorf("expected %s's page to list its one child %s, got %+v found %v: %v", story, orphaned, taskPage.Children, found, err)
	}

	if _, found, err := gateway.ShowBeadPage(ctx, "t-nope"); err != nil || found {
		t.Errorf("expected a bead nobody filed to be not found without failing, got %v: %v", found, err)
	}
}

func sorted(in []string) []string {
	sort.Strings(in)
	return in
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// hitlIDs is the ids among the stories that are hitl.
func hitlIDs(stories []application.StoryDetail) []string {
	var ids []string
	for _, story := range stories {
		if story.Hitl() {
			ids = append(ids, story.Story.ID)
		}
	}
	return ids
}

func TestGatewayReportsWhatBeadsRefused(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	_, err := beads.New(vault).ShowStory(ctx, "t-nope")
	if err == nil {
		t.Fatal("expected showing an unknown story to fail")
	}
	if !strings.Contains(err.Error(), "t-nope") {
		t.Fatalf("expected the error to name the story, got %q", err)
	}
}

// mw-gq6.1964: AddBlocker writes its link by bd dep add --file
// --no-cycle-check. The real bd still refuses a cycle there, through a closed
// bead too, and names the chain; and it refuses an id that does not exist,
// writing nothing, so AddBlocker fails and names it.
func TestGatewayAddBlockerIsRefusedACycleAndAnIdThatDoesNotExist(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	a := bdRun(t, vault, beads.Program, "create", "A", "--silent")
	b := bdRun(t, vault, beads.Program, "create", "B", "--silent")
	c := bdRun(t, vault, beads.Program, "create", "C", "--silent")
	gateway := beads.New(vault)
	for _, link := range [][2]string{{a, b}, {b, c}, {a, b}} {
		if err := gateway.AddBlocker(ctx, link[0], link[1]); err != nil {
			t.Fatalf("making %s wait on %s: %v", link[0], link[1], err)
		}
	}
	bdRun(t, vault, beads.Program, "close", b, "--force", "--reason", "done")

	err := gateway.AddBlocker(ctx, c, a)
	if err == nil || !strings.Contains(err.Error(), "dependency cycle would be created: "+c+" → "+a+" → "+b+" → "+c) {
		t.Errorf("expected bd to refuse the cycle and name its chain, got %v", err)
	}

	for _, link := range [][2]string{{a, "t-nothere"}, {"t-nothere", a}} {
		err := gateway.AddBlocker(ctx, link[0], link[1])
		if err == nil || !strings.Contains(err.Error(), `no issue found matching "t-nothere"`) || strings.Contains(err.Error(), "\n") {
			t.Errorf("expected making %s wait on %s to fail and name t-nothere, got %v", link[0], link[1], err)
		}
	}
	if said := bdRun(t, vault, beads.Program, "show", a, "--json"); strings.Contains(said, "t-nothere") {
		t.Errorf("expected nothing written for the id that does not exist, got %s", said)
	}
}

// A brief reads an epic's status and priority beside its stories, and the
// comments of any bead, whole and oldest first. Reading writes nothing.
func TestGatewayReadsAnEpicsStatusPriorityAndComments(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epicID := bdRun(t, vault, beads.Program, "create", "A map", "-t", "epic", "-p", "1", "--silent")
	bdRun(t, vault, beads.Program, "create", "A child", "--parent", epicID, "--silent")
	bdRun(t, vault, beads.Program, "comments", "add", epicID, "The first.")
	bdRun(t, vault, beads.Program, "comments", "add", epicID, "The second,\n\nwhole.")

	gateway := beads.New(vault)
	epic, err := gateway.ShowEpic(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the epic %s: %v", epicID, err)
	}
	if epic.Status != application.StatusOpen || epic.Priority != 1 || len(epic.Stories) != 1 {
		t.Errorf("expected an open epic at priority 1 with one story, got %+v", epic)
	}

	comments, err := gateway.StoryComments(ctx, epicID)
	if err != nil {
		t.Fatalf("reading the comments of %s: %v", epicID, err)
	}
	if len(comments) != 2 || comments[0].Text != "The first." || comments[1].Text != "The second,\n\nwhole." {
		t.Errorf("expected the two comments oldest first and whole, got %+v", comments)
	}

	if _, err := gateway.StoryComments(ctx, "no-such-bead"); err == nil {
		t.Error("expected the comments of a bead that does not exist to be an error")
	}
}

// plainTracker is the gateway with its Snapshot hidden: the per-call reads the
// view was built from before mw-jrx0s.17.
type plainTracker struct{ application.WorkTracker }

// countingProgram writes a stand-in for bd that writes down every argv and
// runs the real one, and returns it with the file it writes to.
func countingProgram(t *testing.T) (program, log string) {
	t.Helper()
	real, err := exec.LookPath(beads.Program)
	if err != nil {
		t.Skip(beads.Program + " is not on PATH")
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "asked.log")
	program = filepath.Join(dir, "bd-counting")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %s\nexec %s \"$@\"\n", log, real)
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	return program, log
}

// mw-jrx0s.17: the view built through the gateway's snapshot is the very view
// the per-call reads build, in a few bd calls however many epics are live. The throwaway vault is embedded, where bd has no sql, so the second call falls back to the separate reads; the two-call build is TestSnapshotReadsTheNotesAndTheCommentsInOneSqlCall's.
func TestGatewaySnapshotBuildsTheViewTheSeparateReadsBuild(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()
	create := func(args ...string) string {
		return bdRun(t, vault, beads.Program, append([]string{"create"}, append(args, "--silent")...)...)
	}

	// A live epic with defaults, a child epic under it, a story that waits on a
	// finished story and on an unfinished one in another epic, a story with a
	// comment, and a held story; and a second live epic and a closed one.
	first := create("First epic", "-t", "epic", "-p", "1", "--metadata", `{"rig":"millwright","model":"sonnet"}`)
	done := create("Finished", "--parent", first, "--metadata", `{"host":"laptop"}`)
	bdRun(t, vault, beads.Program, "close", done, "--reason", "done")
	second := create("Second epic", "-t", "epic", "-p", "2")
	other := create("Elsewhere", "--parent", second, "--metadata", `{"model":"opus"}`)
	waiting := create("Waiting", "--parent", first)
	bdRun(t, vault, beads.Program, "dep", "add", waiting, done)
	bdRun(t, vault, beads.Program, "dep", "add", waiting, other)
	bdRun(t, vault, beads.Program, "comments", "add", waiting, "A comment.")
	sub := create("Sub epic", "-t", "epic", "--parent", first)
	create("Deep", "--parent", sub, "--label", "demo")
	holder := create("Holder", "--parent", second)
	bdRun(t, vault, beads.Program, "dep", "add", holder, waiting)
	bdRun(t, vault, beads.Program, "update", waiting, "--status", "deferred")
	gone := create("Closed epic", "-t", "epic")
	bdRun(t, vault, beads.Program, "close", gone, "--reason", "done")
	// The view reads comments for a hands bead with no steps and for a landing
	// the memory does not hold; those comments ride the same call as the notes.
	hands := create("By hand", "--parent", first, "--label", "hitl")
	bdRun(t, vault, beads.Program, "comments", "add", hands, "BY HAND: do the thing.")
	landed := create("Landed", "--parent", first)
	bdRun(t, vault, beads.Program, "comments", "add", landed, "HOW TO CHECK IT\n1. Look.")
	bdRun(t, vault, beads.Program, "set-state", landed, "run=landed", "--reason", "landed")
	bdRun(t, vault, beads.Program, "close", landed, "--reason", "done")

	program, log := countingProgram(t)
	gateway := beads.New(vault, beads.WithProgram(program))
	now := time.Now().UTC().Truncate(time.Second)
	view := func(tracker application.WorkTracker) application.PosternViewDoc {
		doc, err := application.PosternView{
			Tracker: tracker, Notes: gateway, Host: "laptop", Now: func() time.Time { return now },
		}.Build(ctx)
		if err != nil {
			t.Fatalf("building the view: %v", err)
		}
		return doc
	}

	before := view(plainTracker{gateway})
	if err := os.Remove(log); err != nil {
		t.Fatalf("clearing the log: %v", err)
	}
	after := view(gateway)
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("reading what bd was asked for: %v", err)
	}

	if !reflect.DeepEqual(before, after) {
		got, _ := json.Marshal(after)
		want, _ := json.Marshal(before)
		t.Fatalf("expected the snapshot to build the same view\n got: %s\nwant: %s", got, want)
	}
	if !strings.Contains(string(mustJSON(t, after)), "do the thing") {
		t.Errorf("expected the hands bead's BY HAND comment in the view, got %s", mustJSON(t, after))
	}
	if len(after.Beads) < 6 {
		t.Fatalf("expected the fixture to put its beads in the view, got %d", len(after.Beads))
	}
	if calls := len(strings.Split(strings.TrimSpace(string(asked)), "\n")); calls > 4 {
		t.Errorf("expected the view in at most four bd calls, got %d:\n%s", calls, asked)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encoding %T: %v", v, err)
	}
	return encoded
}

// Pouring tdd-feature for a bug makes the red and closing steps that ask for the
// regression test, the class and the sweep, and only those; pouring it for any
// other story makes the plain ones, which do not.
func TestPouringTddFeatureForABugAsksForTheRegressionTestAndTheSweep(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()
	installFormula(t, vault, "tdd-feature")
	gateway := beads.New(vault)

	asked := func(m application.Molecule) string {
		var all []string
		for _, step := range m.Steps {
			all = append(all, step.Title+"\n"+step.Description)
		}
		return strings.Join(all, "\n---\n")
	}
	for _, tc := range []struct {
		name string
		bug  bool
	}{{"a bug", true}, {"a feature", false}} {
		molecule, err := gateway.PourFormula(ctx, "tdd-feature", "mw-x.1", "A story", tc.bug)
		if err != nil {
			t.Fatalf("pouring tdd-feature for %s: %v", tc.name, err)
		}
		if len(molecule.Steps) != 7 {
			t.Fatalf("expected seven steps poured for %s, got %q", tc.name, asked(molecule))
		}
		text := asked(molecule)
		for _, phrase := range []string{
			"regression test", "fail for the reason he saw",
			"Regression test: <file:line>", "Class: <the kind of bug, one line>; sweep:",
		} {
			if got := strings.Contains(text, phrase); got != tc.bug {
				t.Errorf("for %s: expected %q present = %v, got %v in %q", tc.name, phrase, tc.bug, got, text)
			}
		}
	}
}

// The Tester formula (mw-it6qk5.5), poured by a real bd: its steps follow the
// landed story's HOW TO CHECK IT at a phone's 390x844, try at least five
// adversarial moves, re-run each finding on main's head, file the ones still
// there as held stories, commit nothing, and write FINDINGS; the fuel is mw next's to read.
func TestPouringTheTesterFormulaDrivesTheLandedAppAndCommitsNothing(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()
	installFormula(t, vault, "tester")
	gateway := beads.New(vault)

	molecule, err := gateway.PourFormula(ctx, "tester", "mw-l.9", "Test: The mic", false)
	if err != nil {
		t.Fatalf("pouring tester: %v", err)
	}
	if !molecule.Poured() || len(molecule.Steps) != 7 {
		t.Fatalf("expected the seven steps of tester poured, got %+v", molecule)
	}
	var all []string
	for _, step := range molecule.Steps {
		all = append(all, step.Title+"\n"+step.Description)
	}
	text := strings.Join(all, "\n---\n")
	for _, phrase := range []string{
		"HOW TO CHECK IT", "390x844", "at least five adversarial moves", "commits nothing",
		"'FINDINGS'", "'FINDINGS: none'", "[bug]", "[taste]", "/tmp/tester-mw-l.9/", "/tmp/tester-mw-l.9/main",
		"still on main: yes", "still on main: no (<version>)", "mw tester file mw-l.9", "held: <id>",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("expected the poured tester steps to name %q, got:\n%s", phrase, text)
		}
	}
	if strings.Contains(text, "Tester fuel") {
		t.Errorf("expected the poured tester steps to ask for no fuel line: mw next reads it from the result, got:\n%s", text)
	}
	moves := 0
	for _, move := range []string{"leave the app and come back", "hold and let go at once", "tap twice fast", "slow 3G", "rotate", "Back at each screen"} {
		if strings.Contains(text, move) {
			moves++
		}
	}
	if moves < 5 {
		t.Errorf("expected at least five adversarial moves named, found %d in:\n%s", moves, text)
	}
}

// mw tester report reads every story touched since the trial began, closed ones
// included, each with its epic's rig, and no epic.
func TestGatewayListsTheStoriesTouchedSinceAMoment(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()
	gateway := beads.New(vault)

	epicID := bdRun(t, vault, beads.Program, "create", "Lampas", "-t", "epic",
		"--metadata", `{"rig":"lampas","branch":"main","harness":"claude","model":"opus","effort":"high","host":"laptop"}`, "--silent")
	landed := bdRun(t, vault, beads.Program, "create", "The mic", "--parent", epicID, "--silent")
	bdRun(t, vault, beads.Program, "close", landed, "--reason", "landed")
	tester := bdRun(t, vault, beads.Program, "create", "Test: The mic", "--parent", epicID, "-l", "tester",
		"--metadata", `{"formula":"tester","model":"sonnet"}`, "--silent")

	stories, err := gateway.StoriesSince(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("listing the stories since an hour ago: %v", err)
	}
	seen := map[string]application.StoryDetail{}
	for _, d := range stories {
		seen[d.Story.ID] = d
	}
	if _, listed := seen[epicID]; listed || len(seen) != 2 {
		t.Fatalf("expected the two stories and not the epic, got %q", apptestIDs(stories))
	}
	if d := seen[landed]; !d.Closed() || d.Merged().Rig != "lampas" {
		t.Errorf("expected %s closed and on lampas, got %+v", landed, d)
	}
	if d := seen[tester]; !application.IsTesterStory(d) {
		t.Errorf("expected %s to read as a Tester story, got %+v", tester, d)
	}

	later, err := gateway.StoriesSince(ctx, time.Now().Add(time.Hour))
	if err != nil || len(later) != 0 {
		t.Errorf("expected nothing touched an hour from now, got %q: %v", apptestIDs(later), err)
	}
}

func apptestIDs(stories []application.StoryDetail) []string {
	ids := make([]string, 0, len(stories))
	for _, d := range stories {
		ids = append(ids, d.Story.ID)
	}
	return ids
}

// The Governor's hand edits to a card (mw-ev7oyy.6): its words change, it
// moves to another list, and its todo_rank reads back as the text it was
// written as even though bd hands a number back as a number.
func TestGatewayEditsAndMovesACardAndReadsItsRank(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	errands := bdRun(t, vault, beads.Program, "create", "Errands", "-t", "epic", "--silent")
	chores := bdRun(t, vault, beads.Program, "create", "Chores", "-t", "epic", "--silent")
	card := bdRun(t, vault, beads.Program, "create", "Buy a hose", "--parent", errands,
		"--description", "the green one", "--labels", "hitl,hitl:todo", "--no-inherit-labels", "--silent")
	gateway := beads.New(vault)

	title, notes := "Buy two hoses", ""
	if err := gateway.EditStory(ctx, card, application.StoryEdit{Title: &title, Description: &notes}); err != nil {
		t.Fatalf("editing %s: %v", card, err)
	}
	if err := gateway.MoveStory(ctx, card, chores); err != nil {
		t.Fatalf("moving %s: %v", card, err)
	}
	if err := gateway.SetStoryMetadata(ctx, card, map[string]string{application.TodoRankField: "1.5"}); err != nil {
		t.Fatalf("ranking %s: %v", card, err)
	}

	shown, err := gateway.ShowBeads(ctx, []string{card})
	if err != nil || len(shown) != 1 {
		t.Fatalf("showing %s: %v, %d beads", card, err, len(shown))
	}
	got := shown[0]
	if got.Story.Title != title || got.Description != "" || got.EpicID != chores || got.TodoRank != "1.5" || !got.Todo() {
		t.Errorf("expected %s retitled, without notes, under %s, ranked 1.5 and still a card, got %+v", card, chores, got)
	}
}

// A card's due time (mw-ev7oyy.8) is metadata: it reads back from a show and
// from the ready list the reminders read, and setting it empty takes it off.
func TestGatewayReadsAndClearsACardsDueTime(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	errands := bdRun(t, vault, beads.Program, "create", "Errands", "-t", "epic", "--silent")
	card := bdRun(t, vault, beads.Program, "create", "Buy a hose", "--parent", errands,
		"--labels", "hitl,hitl:todo", "--no-inherit-labels", "--silent")
	gateway := beads.New(vault)

	const due = "2026-10-15T17:00:00-04:00"
	if err := gateway.SetStoryMetadata(ctx, card, map[string]string{application.TodoDueField: due, application.TodoRemindedField: due}); err != nil {
		t.Fatalf("setting the due time of %s: %v", card, err)
	}
	ready, err := gateway.ReadyWithLabel(ctx, application.LabelHitlTodo)
	if err != nil || len(ready) != 1 {
		t.Fatalf("listing the ready cards: %v, %+v", err, ready)
	}
	if ready[0].TodoDue != due || ready[0].TodoReminded != due {
		t.Errorf("expected the ready card due and reminded %s, got %q and %q", due, ready[0].TodoDue, ready[0].TodoReminded)
	}

	if err := gateway.SetStoryMetadata(ctx, card, map[string]string{application.TodoDueField: ""}); err != nil {
		t.Fatalf("clearing the due time of %s: %v", card, err)
	}
	shown, err := gateway.ShowBeads(ctx, []string{card})
	if err != nil || len(shown) != 1 {
		t.Fatalf("showing %s: %v, %d beads", card, err, len(shown))
	}
	if shown[0].TodoDue != "" || shown[0].TodoReminded != due {
		t.Errorf("expected no due time and the reminder kept, got %q and %q", shown[0].TodoDue, shown[0].TodoReminded)
	}

	if err := gateway.SetStoryMetadata(ctx, card, map[string]string{application.TodoImportantField: "true"}); err != nil {
		t.Fatalf("starring %s: %v", card, err)
	}
	if shown, err = gateway.ShowBeads(ctx, []string{card}); err != nil || len(shown) != 1 || !shown[0].TodoImportant {
		t.Errorf("expected %s starred, got %v, %+v", card, err, shown)
	}
	if err := gateway.SetStoryMetadata(ctx, card, map[string]string{application.TodoImportantField: ""}); err != nil {
		t.Fatalf("unstarring %s: %v", card, err)
	}
	if shown, err = gateway.ShowBeads(ctx, []string{card}); err != nil || len(shown) != 1 || shown[0].TodoImportant {
		t.Errorf("expected %s not starred, got %v, %+v", card, err, shown)
	}
}

// mw verify match reads the closed stories since a time with the reason each was
// closed and whether a supersedes link marks it (mw-4xdnis.2).
func TestGatewayListsTheClosedStoriesWithTheirReasonAndSupersedes(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	epic := bdRun(t, vault, beads.Program, "create", "An epic", "-t", "epic", "--silent")
	landed := bdRun(t, vault, beads.Program, "create", "Landed", "--parent", epic, "--silent")
	old := bdRun(t, vault, beads.Program, "create", "Folded", "--silent")
	fresh := bdRun(t, vault, beads.Program, "create", "Its fold", "--silent")
	bdRun(t, vault, beads.Program, "close", landed, "--reason", "landed on main")
	bdRun(t, vault, beads.Program, "supersede", old, "--with", fresh)
	gateway := beads.New(vault)

	closed, err := gateway.ClosedStories(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]application.ClosedStory{}
	for _, c := range closed {
		by[c.ID] = c
	}
	if c := by[landed]; c.EpicID != epic || c.CloseReason != "landed on main" || c.ClosedAt.IsZero() || c.Superseded {
		t.Errorf("expected %s landed under %s, got %+v", landed, epic, c)
	}
	if c, ok := by[old]; !ok || !c.Superseded {
		t.Errorf("expected %s marked superseded, got %+v (%v)", old, c, ok)
	}
	if _, ok := by[epic]; ok {
		t.Errorf("an epic is left out")
	}
	if closed, err = gateway.ClosedStories(ctx, time.Now().Add(time.Hour)); err != nil || len(closed) != 0 {
		t.Fatalf("expected none closed in the hour to come, got %v: %+v", err, closed)
	}
}

// The starved alarm reads one rig's newest closed stories, bounded, with the rig
// and host each carries (mw-gq6.790).
func TestGatewayListsOneRigsNewestClosedStoriesWithTheirHost(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	// The sleep keeps two closes apart by more than the whole second bd stamps
	// them to, so the order is the closing order; yet twice a gate saw two of
	// them stamped alike (mw-gq6.955), a tie `--sort closed` has no order for. The
	// test therefore holds what the gateway owes, not an order bd does not give:
	// the rig's two stories and no other, each with its own host, non-increasing
	// in closed time, and the limit keeping the newest closed time. A tie is
	// logged with the wall clock of each close, so the next sighting explains itself.
	var ids []string
	var closedAround []string
	for _, c := range []struct{ title, rig, host string }{
		{"First", "millwright", "desktop"}, {"Second", "millwright", "laptop"}, {"Third", "lampas", "desktop"},
	} {
		id := bdRun(t, vault, beads.Program, "create", c.title, "--silent", "--metadata", `{"rig":"`+c.rig+`","host":"`+c.host+`"}`)
		before := time.Now().UTC()
		bdRun(t, vault, beads.Program, "close", id, "--reason", "landed")
		closedAround = append(closedAround, fmt.Sprintf("%s closed between %s and %s", c.title, before.Format("15:04:05.000"), time.Now().UTC().Format("15:04:05.000")))
		ids = append(ids, id)
		time.Sleep(1100 * time.Millisecond)
	}
	gateway := beads.New(vault)

	got, err := gateway.ClosedStoriesOfRig(ctx, "millwright", time.Now().Add(-time.Hour), 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("expected the rig's two stories, got %v: %+v", err, got)
	}
	hostOf := map[string]string{ids[0]: "desktop", ids[1]: "laptop"}
	for _, s := range got {
		if want, ok := hostOf[s.ID]; !ok || s.Host != want || s.Rig != "millwright" {
			t.Errorf("expected only the rig's own stories, each with its host, got %+v", s)
		}
	}
	if got[0].ID == got[1].ID {
		t.Fatalf("expected two different stories, got %+v", got)
	}
	if got[0].ClosedAt.Before(got[1].ClosedAt) {
		t.Fatalf("expected the newest closed first, got %+v then %+v (%v)", got[0], got[1], closedAround)
	}
	if got[0].ClosedAt.Equal(got[1].ClosedAt) {
		t.Logf("both stories read closed at %s, which `--sort closed` has no order for: %v", got[0].ClosedAt, closedAround)
	}
	limited, err := gateway.ClosedStoriesOfRig(ctx, "millwright", time.Now().Add(-time.Hour), 1)
	if err != nil || len(limited) != 1 || !limited[0].ClosedAt.Equal(got[0].ClosedAt) {
		t.Fatalf("expected the limit to keep the newest only, got %v: %+v", err, limited)
	}
}

// The ranking pass (mw-ht6gsw.2) reads the cards closed since a time, and a
// card's row and why read back as metadata.
func TestGatewayListsTheCardsClosedSinceATimeAndReadsTheirRow(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()

	errands := bdRun(t, vault, beads.Program, "create", "Errands", "-t", "epic", "--silent")
	done := bdRun(t, vault, beads.Program, "create", "Mow the lawn", "--parent", errands,
		"--labels", "hitl,hitl:todo", "--no-inherit-labels", "--silent")
	open := bdRun(t, vault, beads.Program, "create", "Buy a hose", "--parent", errands,
		"--labels", "hitl,hitl:todo", "--no-inherit-labels", "--silent")
	plain := bdRun(t, vault, beads.Program, "create", "Not a card", "--silent")
	bdRun(t, vault, beads.Program, "close", done, "--reason", "done")
	bdRun(t, vault, beads.Program, "close", plain, "--reason", "done")
	gateway := beads.New(vault)

	closed, err := gateway.ClosedWithLabel(ctx, application.LabelHitlTodo, time.Now().Add(-time.Hour))
	if err != nil || len(closed) != 1 || closed[0].Story.ID != done || closed[0].ClosedAt.IsZero() || closed[0].EpicID != errands {
		t.Fatalf("expected only %s, closed under %s, got %v: %+v", done, errands, err, closed)
	}
	if closed, err = gateway.ClosedWithLabel(ctx, application.LabelHitlTodo, time.Now().Add(time.Hour)); err != nil || len(closed) != 0 {
		t.Fatalf("expected none closed in the hour to come, got %v: %+v", err, closed)
	}

	if err := gateway.SetStoryMetadata(ctx, open, map[string]string{
		application.TodoRowField: "now", application.TodoRowWhyField: "Due tomorrow", application.TodoSlippedField: "2026-10-15T17:00:00Z",
	}); err != nil {
		t.Fatalf("ranking %s: %v", open, err)
	}
	shown, err := gateway.ShowBeads(ctx, []string{open})
	if err != nil || len(shown) != 1 {
		t.Fatalf("showing %s: %v, %d beads", open, err, len(shown))
	}
	if got := shown[0]; got.TodoRow != "now" || got.TodoRowWhy != "Due tomorrow" || got.TodoSlipped != "2026-10-15T17:00:00Z" {
		t.Errorf("expected %s ranked now because Due tomorrow and slipped, got %q, %q, %q", open, got.TodoRow, got.TodoRowWhy, got.TodoSlipped)
	}
}

// readyInEpic is what bd offers host from one epic: the ready set ReadyForHost
// reads, narrowed to the stories filed under epicID.
func readyInEpic(ctx context.Context, gateway *beads.Gateway, epicID, host string) ([]application.StoryDetail, error) {
	offered, err := gateway.ReadyForHost(ctx, host)
	if err != nil {
		return nil, err
	}
	var ready []application.StoryDetail
	for _, story := range offered {
		if story.EpicID == epicID {
			ready = append(ready, story)
		}
	}
	return ready, nil
}

// mw fold supersede reads only the stories not closed (mw-gq6.2261): each with
// its epic's rig and every blocker it names, a closed one too, and no epic.
func TestGatewayListsTheStoriesNotClosed(t *testing.T) {
	t.Parallel()
	vault := throwawayVault(t)
	ctx, cancel := realBdContext(t)
	defer cancel()
	gateway := beads.New(vault)

	epicID := bdRun(t, vault, beads.Program, "create", "Lampas", "-t", "epic",
		"--metadata", `{"rig":"lampas","branch":"main","harness":"claude","model":"opus","effort":"high","host":"laptop"}`, "--silent")
	shut := bdRun(t, vault, beads.Program, "create", "The mic", "--parent", epicID, "--silent")
	bdRun(t, vault, beads.Program, "close", shut, "--reason", "landed")
	open := bdRun(t, vault, beads.Program, "create", "The speaker", "--parent", epicID, "--silent")
	held := bdRun(t, vault, beads.Program, "create", "The screen", "--parent", epicID, "--silent")
	bdRun(t, vault, beads.Program, "update", held, "--status", beads.StatusDeferred)
	bdRun(t, vault, beads.Program, "dep", "add", open, shut)

	stories, err := gateway.UnfinishedStories(ctx)
	if err != nil {
		t.Fatalf("listing the stories not closed: %v", err)
	}
	seen := map[string]application.StoryDetail{}
	for _, d := range stories {
		seen[d.Story.ID] = d
	}
	if len(seen) != 2 {
		t.Fatalf("expected %s and %s only, got %q", open, held, apptestIDs(stories))
	}
	if d := seen[open]; d.Merged().Rig != "lampas" || strings.Join(d.Needs, ",") != shut {
		t.Errorf("expected %s on lampas, waiting on the closed %s, got %+v", open, shut, d)
	}
	if d := seen[held]; d.Status != beads.StatusDeferred {
		t.Errorf("expected %s held, got %+v", held, d)
	}
}
