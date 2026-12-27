package rig_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hostileChildEnv marks the run of this test binary that the test below makes
// under a hostile HOME, so that run does not make another.
const hostileChildEnv = "MW_TEST_HOSTILE_HOME_CHILD"

// hostileGitConfig is a host's git config out to change a test's verdict: a
// rewrite of every ssh github url, an identity of its own, a hooks path whose
// pre-commit always refuses, signing through a program that always fails, and
// a default branch that is not main (mw-gq6.1027, after mw-gq6.1017).
func hostileGitConfig(hooks string) string {
	return "[user]\n\tname = Hostile Host\n\temail = hostile@host.invalid\n" +
		"[core]\n\thooksPath = " + hooks + "\n" +
		"[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /bin/false\n" +
		"[init]\n\tdefaultBranch = trunk\n" +
		"[url \"https://hostile.invalid/\"]\n\tinsteadOf = git@github.com:\n"
}

// TestThePackagesSuitePassesUnderAHostileHostGitConfig runs this package's own
// test binary again, whole, with HOME and XDG_CONFIG_HOME at a directory whose
// git config is hostile and with no GIT_CONFIG_GLOBAL or GIT_CONFIG_NOSYSTEM
// set: what a host with an insteadOf, an identity, a hooks path or a signing
// key gives the suite. Every git the suite runs, its fixtures and the adapters
// under test alike, must keep that config out.
func TestThePackagesSuitePassesUnderAHostileHostGitConfig(t *testing.T) {
	if os.Getenv(hostileChildEnv) != "" {
		t.Skip("this is the run under the hostile HOME")
	}
	home := t.TempDir()
	hooks := filepath.Join(home, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\necho hostile hook >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := hostileGitConfig(hooks)
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config", "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "git", "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	env := []string{}
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "GIT_CONFIG_"), strings.HasPrefix(kv, "HOME="), strings.HasPrefix(kv, "XDG_CONFIG_HOME="):
		default:
			env = append(env, kv)
		}
	}
	env = append(env, "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), hostileChildEnv+"=1")

	var left time.Duration
	deadline, bounded := t.Deadline()
	if bounded {
		left = time.Until(deadline)
	}
	cmd := exec.Command(os.Args[0], hostileChildTimeoutFlag(left, bounded))
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(hostileFailure(err, string(out)))
	}
}

// hostileNamed is the most failed tests of the child a failure names.
const hostileNamed = 10

// hostileFailure is what the test above says of a child run that failed: the
// tests its output says failed first, so that the gate's own words name them
// (mw-gq6.2335), and then the end of the output.
func hostileFailure(err error, out string) string {
	var named []string
	for _, line := range strings.Split(out, "\n") {
		rest, failed := strings.CutPrefix(strings.TrimSpace(line), "--- FAIL: ")
		if fields := strings.Fields(rest); failed && len(fields) > 0 && len(named) < hostileNamed {
			named = append(named, fields[0])
		}
	}
	said := fmt.Sprintf("the suite fails under a hostile host git config: %v\n%s", err, tail(out, 6000))
	if len(named) > 0 {
		said = strings.Join(named, ", ") + ": " + said
	}
	return said
}

// hostileChildTimeout is the bound the child run gets: what the parent has
// left of its own -timeout less a little (a tenth, at most 30 s), so that only
// the parent's bound cuts the child, however loaded the host. A parent with no
// deadline gives the child none (mw-gq6.2067).
func hostileChildTimeout(left time.Duration, bounded bool) (time.Duration, bool) {
	if !bounded {
		return 0, false
	}
	little := left / 10
	if little > 30*time.Second {
		little = 30 * time.Second
	}
	return left - little, true
}

// hostileChildTimeoutFlag is that bound as the child's -test.timeout flag;
// with no bound it is 0, which switches the binary's own 10 minute default off.
func hostileChildTimeoutFlag(left time.Duration, bounded bool) string {
	d, ok := hostileChildTimeout(left, bounded)
	if !ok {
		return "-test.timeout=0"
	}
	d = d.Truncate(time.Millisecond)
	if d <= 0 {
		d = time.Millisecond // 0 would mean no bound at all
	}
	return "-test.timeout=" + d.String()
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

func TestAHostileRunsFailureBeginsWithTheNamesOfTheTestsThatFailedInIt(t *testing.T) {
	child := "=== RUN   TestOne\n--- FAIL: TestOne (0.01s)\n    a_test.go:9: bad\n" +
		"    --- FAIL: TestTwo/sub (0.00s)\n" + strings.Repeat("noise\n", 2000) + "FAIL\n"
	if got := hostileFailure(errors.New("exit status 1"), child); !strings.HasPrefix(got, "TestOne, TestTwo/sub: ") {
		t.Errorf("expected the failure to begin with both names, got:\n%.300s", got)
	}
}
