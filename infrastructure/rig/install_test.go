package rig_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// anInstallBound is a bound short enough to meet in a test, and long enough that
// a stand-in npm that ends is never taken for one that hangs on a busy host.
const anInstallBound = 3 * time.Second

// aHangingNpm is a stand-in npm in a folder of its own that prints, and on each
// of its first hangs runs then sleeps for ever with a child of its own. count
// reads how many runs there were, and children the pids of the sleepers.
func aHangingNpm(t *testing.T, hangs int) (bin string, count func() int, children func() []int) {
	t.Helper()
	bin = t.TempDir()
	runs := filepath.Join(bin, "runs")
	pids := filepath.Join(bin, "pids")
	body := "#!/bin/sh\necho \"$*\" >> " + runs + "\nn=$(wc -l < " + runs + ")\n" +
		"echo \"npm $* try $n\"\n" +
		"if [ \"$n\" -le " + strconv.Itoa(hangs) + " ]; then sleep 1000 & echo $! >> " + pids + "; wait; fi\n" +
		"mkdir -p node_modules\n"
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(body), 0o755); err != nil {
		t.Fatalf("writing the stand-in npm: %v", err)
	}
	count = func() int {
		said, _ := os.ReadFile(runs)
		return strings.Count(string(said), "\n")
	}
	children = func() []int {
		said, _ := os.ReadFile(pids)
		var found []int
		for _, line := range strings.Fields(string(said)) {
			pid, err := strconv.Atoi(line)
			if err != nil {
				t.Fatalf("a pid that is none: %q", line)
			}
			found = append(found, pid)
		}
		return found
	}
	return bin, count, children
}

// assertEnded says each pid is gone, giving a killed process a moment to be
// reaped.
func assertEnded(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		for try := 0; ; try++ {
			if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				break
			}
			if try > 500 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Errorf("the child %d of the hung step is still running", pid)
				break
			}
			// a real-time wait: a killed orphan is reaped at the kernel's own pace, with nothing to wait on
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func gateWithNpm(t *testing.T, bin, line string) (application.Checked, error) {
	t.Helper()
	checks := rig.NewChecks(rig.WithCommand("PATH="+bin+":$PATH && "+line), rig.WithInstallBound(anInstallBound))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()
	return checks.Run(ctx, "millwright", t.TempDir())
}

func TestAnNpmCiThatNeverEndsIsEndedWithItsChildAndRunOnceMore(t *testing.T) {
	t.Parallel()
	bin, count, children := aHangingNpm(t, 1)

	checked, err := gateWithNpm(t, bin, "npm ci --no-audit --no-fund && echo the-tests-ran")

	if err != nil {
		t.Fatalf("expected the gate to go on, got %v", err)
	}
	if !checked.Passed || !strings.Contains(checked.Output, "the-tests-ran") {
		t.Errorf("expected the gate to pass, got %+v", checked)
	}
	if got := count(); got != 2 {
		t.Errorf("expected npm ci run twice, got %d", got)
	}
	for _, want := range []string{"npm ci --no-audit --no-fund", "3s", "npm ci --no-audit --no-fund try 1", "once more"} {
		if !strings.Contains(checked.Output, want) {
			t.Errorf("expected the output to say %q, got:\n%s", want, checked.Output)
		}
	}
	assertEnded(t, children())
}

func TestAnNpmCiOverItsBoundTwiceIsAFaultOfTheHost(t *testing.T) {
	t.Parallel()
	bin, count, children := aHangingNpm(t, 2)

	_, err := gateWithNpm(t, bin, "npm ci --no-audit --no-fund && echo the-tests-ran")

	var hung *application.InstallHungError
	if !errors.As(err, &hung) {
		t.Fatalf("expected an InstallHungError, got %v", err)
	}
	for _, want := range []string{"npm ci --no-audit --no-fund", "3s", "host"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %q", want, err)
		}
	}
	if got := count(); got != 2 {
		t.Errorf("expected npm ci run twice and no more, got %d", got)
	}
	assertEnded(t, children())
}

func TestAnNpmCiThatEndsInTimeIsRunOnce(t *testing.T) {
	t.Parallel()
	bin, count, _ := aHangingNpm(t, 0)

	// The shell of a line is the same as ever: a cd, an env assignment and a
	// failure are read as they were.
	checked, err := gateWithNpm(t, bin, "mkdir sub && cd sub && TZ=UTC npm ci && pwd && npm test && false")

	if err != nil || checked.Passed || checked.NotRun {
		t.Fatalf("expected a failing run, got %v and %+v", err, checked)
	}
	if got := count(); got != 2 {
		t.Errorf("expected npm ci and npm test run once each, got %d runs", got)
	}
	if !strings.Contains(checked.Output, "/sub\n") || strings.Contains(checked.Output, "once more") {
		t.Errorf("expected the line run as ever, got:\n%s", checked.Output)
	}
}

func TestAnNpmCiOfANewWorktreeOrALandingHasTheBoundToo(t *testing.T) {
	t.Parallel()
	for _, hangs := range []int{1, 2} {
		t.Run(strconv.Itoa(hangs), func(t *testing.T) {
			t.Parallel()
			here, _, _ := aNodeRig(t, false)
			bin, count, children := aHangingNpm(t, hangs)
			ctx, cancel := hangguard.Context(context.Background())
			defer cancel()
			worktrees := rig.New(rig.WithNpm(filepath.Join(bin, "npm")), rig.WithNpmBound(anInstallBound))
			if err := worktrees.Fetch(ctx, here); err != nil {
				t.Fatalf("fetch: %v", err)
			}
			dir := application.WorktreeDir(here, "mw-a.1")

			err := worktrees.Add(ctx, here, dir, application.StoryBranch("mw-a.1"), application.StartPoint(rig.DefaultRemote, "main"))

			var hung *application.InstallHungError
			if hangs == 1 && err != nil {
				t.Fatalf("Add: %v", err)
			}
			if hangs == 2 && !errors.As(err, &hung) {
				t.Fatalf("expected an InstallHungError, got %v", err)
			}
			if got := count(); got != 2 {
				t.Errorf("expected npm ci run twice, got %d", got)
			}
			assertEnded(t, children())
		})
	}
}

func TestAGeneratorsNpmCiOverItsBoundTwiceIsNoConflictAndTheMergeIsUndone(t *testing.T) {
	t.Parallel()
	for name, fixture := range map[string]func(t *testing.T) string{
		"a merge in conflict": func(t *testing.T) string {
			here := aNodeRigRegenerating(t)
			if err := os.RemoveAll(filepath.Join(here, "node_modules")); err != nil {
				t.Fatal(err)
			}
			return here
		},
		"a clean merge": func(t *testing.T) string {
			return twoStoriesChangingApartIn(t, []string{"docs/gen.txt"}, "package-lock.json")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			here := fixture(t)
			bin, count, children := aHangingNpm(t, 2)
			rules := domain.MergeRules{Regenerated: []domain.RegeneratedFiles{{Paths: []string{"docs/gen.txt"}, Run: "node_modules/.bin/gen docs/gen.txt"}}}
			worktrees := rig.New(rig.WithNpm(filepath.Join(bin, "npm")), rig.WithNpmBound(anInstallBound))

			_, left, err := mergeRuled(t, here, "mw/two", worktrees, rules)

			var hung *application.InstallHungError
			if !errors.As(err, &hung) || application.Conflicted(err) {
				t.Fatalf("expected an InstallHungError and no conflict, got %v", err)
			}
			if got := count(); got != 2 {
				t.Errorf("expected npm ci run twice, got %d", got)
			}
			if strings.TrimSpace(left) != "" {
				t.Errorf("expected the merge undone, got %q", left)
			}
			assertEnded(t, children())
		})
	}
}
