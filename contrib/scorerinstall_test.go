package contrib_test

// install.sh copies the scorer's code and unit file before it restarts the
// unit, and a host's [after_landing] line runs it again only when those copies
// differ from the checkout. A run that failed after the copies must leave them
// differing, or the scorer is never restarted (mw-gq6.2354).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scorerAfterLanding is the scorer's part of the home's [after_landing]
// millwright line (the vault's hosts/boost-config.toml), after its `make build`.
const scorerAfterLanding = `[ ! -f "$HOME/.config/systemd/user/mw-scorer.service" ] || { diff -rq -x __pycache__ contrib/scorer/mw_scorer "$HOME/.local/share/mw-scorer/app/mw_scorer" >/dev/null && cmp -s contrib/scorer/mw-scorer.service "$HOME/.config/systemd/user/mw-scorer.service"; } || sh contrib/scorer/install.sh`

// scorerMarker is what install.sh leaves in the installed package until the
// scorer has answered.
const scorerMarker = "install-unfinished"

// scorerHost is a temporary HOME with a scorer unit and no copy of the code, and
// a PATH whose first directory stands in for every command of install.sh that
// reaches the host or the network. A file fail-<step> in flags makes that step
// fail.
type scorerHost struct {
	home, bin, flags, calls string
}

func newScorerHost(t *testing.T) scorerHost {
	t.Helper()
	dir := t.TempDir()
	h := scorerHost{
		home:  filepath.Join(dir, "home"),
		bin:   filepath.Join(dir, "bin"),
		flags: filepath.Join(dir, "flags"),
		calls: filepath.Join(dir, "systemctl.calls"),
	}
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(h.flags, 0o755); err != nil {
		t.Fatal(err)
	}
	fails := func(step string) string { return "[ ! -e '" + filepath.Join(h.flags, "fail-"+step) + "' ]" }
	write(filepath.Join(h.bin, "systemctl"), "#!/bin/sh\necho \"$*\" >>'"+h.calls+"'\n[ ! -e '"+h.flags+"'/fail-\"$2\" ]\n")
	write(filepath.Join(h.bin, "curl"), "#!/bin/sh\n"+fails("health")+" && echo '{\"status\": \"ok\"}'\n")
	write(filepath.Join(h.bin, "sleep"), "#!/bin/sh\n")
	write(filepath.Join(h.bin, "uv"), "#!/bin/sh\n")
	write(filepath.Join(h.bin, "espeak-ng"), "#!/bin/sh\n")
	write(filepath.Join(h.home, ".local", "share", "mw-scorer", "venv", "bin", "python"), "#!/bin/sh\n"+fails("download")+"\n")
	// The unit an earlier install wrote is the checkout's: the change to
	// install is in the code alone.
	unit, err := os.ReadFile(filepath.Join("scorer", "mw-scorer.service"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(h.home, ".config", "systemd", "user", "mw-scorer.service"), string(unit))
	return h
}

// afterLanding runs the scorer's after-landing line from the checkout's root.
func (h scorerHost) afterLanding(t *testing.T) (string, error) {
	t.Helper()
	cmd := command(t, "sh", "-c", scorerAfterLanding)
	cmd.Dir = ".."
	cmd.Env = []string{"HOME=" + h.home, "PATH=" + h.bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (h scorerHost) systemctlCalls(t *testing.T) string {
	t.Helper()
	got, err := os.ReadFile(h.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(got)
}

func (h scorerHost) app() string { return filepath.Join(h.home, ".local", "share", "mw-scorer", "app") }

func TestTheScorersAfterLandingRunsInstallAgainAfterAFailedOne(t *testing.T) {
	t.Parallel()
	readScorerSources(t)
	// Each step of install.sh that can fail once the code is copied.
	for _, step := range []string{"download", "daemon-reload", "enable", "restart", "health"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			h := newScorerHost(t)
			flag := filepath.Join(h.flags, "fail-"+step)
			if err := os.WriteFile(flag, nil, 0o644); err != nil {
				t.Fatal(err)
			}

			out, err := h.afterLanding(t)
			if err == nil {
				t.Fatalf("the run whose %s fails exited 0:\n%s", step, out)
			}
			if err := os.Remove(flag); err != nil {
				t.Fatal(err)
			}
			before := h.systemctlCalls(t)

			out, err = h.afterLanding(t)
			if err != nil {
				t.Fatalf("the run after a failed one: %v\n%s", err, out)
			}
			if after := strings.TrimPrefix(h.systemctlCalls(t), before); !strings.Contains(after, "--user restart mw-scorer.service") {
				t.Fatalf("the run after a failed %s did not restart the scorer; systemctl calls of it: %q\n%s", step, after, out)
			}
			if _, err := os.Stat(filepath.Join(h.app(), "mw_scorer", scorerMarker)); !os.IsNotExist(err) {
				t.Errorf("a good install left its marker (stat: %v)", err)
			}
			before = h.systemctlCalls(t)

			out, err = h.afterLanding(t)
			if err != nil || out != "" || h.systemctlCalls(t) != before {
				t.Errorf("the run after a good one started something: err %v, systemctl %q\n%s", err, strings.TrimPrefix(h.systemctlCalls(t), before), out)
			}
		})
	}
}

func TestTheScorerRunsWithAnInstallMarkerPresent(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	readScorerSources(t)
	app := t.TempDir()
	if out, err := command(t, "cp", "-R", "scorer/mw_scorer", app).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(app, "mw_scorer", scorerMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := command(t, "python3", "-m", "mw_scorer", "--help")
	cmd.Dir = app
	cmd.Env = append(os.Environ(), "PYTHONPATH="+app, "PYTHONDONTWRITEBYTECODE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python3 -m mw_scorer --help with the marker present: %v\n%s", err, out)
	}
}
