package pause

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

type committer struct{ paths [][]string }

func (c *committer) Commit(_ context.Context, _ string, paths []string) ([]string, error) {
	c.paths = append(c.paths, paths)
	return paths, nil
}

type notes map[string]string

func (n notes) Note(_ context.Context, k string) (string, error) { return n[k], nil }
func (n notes) SetNote(_ context.Context, k, v string) error     { n[k] = v; return nil }
func (n notes) ClearNote(_ context.Context, k string) error      { delete(n, k); return nil }

func TestBookKeepsTheSetInTheVaultAndCommitsIt(t *testing.T) {
	root := t.TempDir()
	files, kv := &committer{}, notes{}
	book := Book{Root: root, Files: files, Notes: kv}
	set := application.PausedSet{Date: "2026-10-22", Reason: "x", Stories: []application.PausedStory{{Story: "mw-a.1", Branch: "mw/mw-a.1"}}}

	if err := book.Write(context.Background(), "plans/pause-2026-10-22", set); err != nil {
		t.Fatal(err)
	}
	if got := files.paths[0][0]; got != "plans/pause-2026-10-22/paused.json" {
		t.Fatalf("committed %q", got)
	}
	back, err := book.Read(context.Background(), "plans/pause-2026-10-22")
	if err != nil || len(back.Stories) != 1 || back.Stories[0].Branch != "mw/mw-a.1" {
		t.Fatalf("read back %+v, %v", back, err)
	}
	if _, ok, _ := book.Current(context.Background()); ok {
		t.Fatal("a pause is in force before one was marked")
	}
	_ = book.SetCurrent(context.Background(), "plans/pause-2026-10-22")
	if dir, ok, _ := book.Current(context.Background()); !ok || dir != "plans/pause-2026-10-22" {
		t.Fatalf("current %q %v", dir, ok)
	}
	_ = book.ClearCurrent(context.Background())
	if _, ok, _ := book.Current(context.Background()); ok {
		t.Fatal("still in force after it was cleared")
	}
}

func TestFleetReachesAnotherHostByAnSSHRunningMwHere(t *testing.T) {
	var got []string
	fleet := Fleet{
		Home:  "laptop",
		Reach: map[string]string{"desktop": "ssh desktop", "cloud1": "ssh mw@10.88.0.5"},
		Run: func(_ context.Context, argv []string) (string, error) {
			got = argv
			return `{"host":"desktop","cap":"4","hold_until":"2026-10-23T09:30:00Z"}`, nil
		},
	}
	hosts, _ := fleet.Hosts(context.Background())
	if strings.Join(hosts, ",") != "laptop,cloud1,desktop" {
		t.Fatalf("hosts %v", hosts)
	}
	paused, err := fleet.Pause(context.Background(), "desktop", application.HostPauseOrder{Reason: "it's late"})
	if err != nil || paused.Cap != "4" || paused.Host != "desktop" {
		t.Fatalf("paused %+v, %v", paused, err)
	}
	want := []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "desktop"}
	if strings.Join(got[:10], " ") != strings.Join(want, " ") {
		t.Fatalf("ssh argv %q", got)
	}
	if !strings.HasPrefix(got[10], "bash -lc ") || !strings.Contains(got[10], "mw pause --here --order ") || !strings.Contains(got[10], "late") {
		t.Fatalf("remote command %q", got[10])
	}
}

func TestFleetRefusesAHostItHasNoWayToReach(t *testing.T) {
	_, err := Fleet{Home: "laptop"}.Resume(context.Background(), "desktop", application.HostResumeOrder{})
	if err == nil || !strings.Contains(err.Error(), "hands_hosts") {
		t.Fatalf("error %v", err)
	}
}

func TestFleetListsABoxItCannotReachAndSaysWhy(t *testing.T) {
	fleet := Fleet{Home: "laptop", Reach: map[string]string{"desktop": "ssh desktop"},
		Gaps: map[string]string{"cloud1": "cloud1 is not a peer of the hub: it has no address"}}
	hosts, _ := fleet.Hosts(context.Background())
	if strings.Join(hosts, ",") != "laptop,cloud1,desktop" {
		t.Errorf("hosts = %v, want the box that cannot be reached among them", hosts)
	}
	_, err := fleet.Pause(context.Background(), "cloud1", application.HostPauseOrder{})
	if err == nil || !strings.Contains(err.Error(), "no way to reach cloud1: cloud1 is not a peer of the hub") {
		t.Fatalf("expected the reason, got %v", err)
	}
}

func TestFleetRefusesWhatMwHereDidNotPrint(t *testing.T) {
	fleet := Fleet{Home: "laptop", Reach: map[string]string{"desktop": "ssh desktop"},
		Run: func(context.Context, []string) (string, error) { return "mw: command not found", nil }}
	if _, err := fleet.Pause(context.Background(), "desktop", application.HostPauseOrder{}); err == nil {
		t.Fatal("garbage was taken for a report")
	}
}

func TestTimerSchedulesAOneShotUserTimerAtTheTimeInUTC(t *testing.T) {
	var got []string
	timer := Timer{Mw: "/usr/local/bin/mw", Path: "/usr/bin", Run: func(_ context.Context, argv []string) (string, error) { got = argv; return "", nil }}
	unit, err := timer.Schedule(context.Background(), time.Date(2026, 10, 23, 9, 30, 0, 0, time.UTC), "mw-resume-2026-10-22")
	if err != nil || unit != "mw-resume-2026-10-22.timer" {
		t.Fatalf("unit %q, %v", unit, err)
	}
	line := strings.Join(got, " ")
	for _, want := range []string{"systemd-run --user", "--unit=mw-resume-2026-10-22", "--on-calendar=2026-10-23 09:30:00 UTC", "Persistent=true", "--setenv=PATH=/usr/bin", "/usr/local/bin/mw resume"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q is not in %q", want, line)
		}
	}
}

// The unit that mw resume runs in reaches the Laptop's served beads only through
// BEADS_DOLT_* in ~/.config/mw/beads.env: without the file bd said "a beads
// server-mode vault" and mw-resume-2026-10-29.service failed (mw-gq6.849). A
// transient unit's EnvironmentFile must be an absolute path, so the home is read
// here, not left as %h.
func TestTimerUnitReadsTheBeadsEnvFile(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	var got []string
	timer := Timer{Mw: "/usr/local/bin/mw", Path: "/usr/bin", Run: func(_ context.Context, argv []string) (string, error) { got = argv; return "", nil }}
	if _, err := timer.Schedule(context.Background(), time.Date(2026, 10, 23, 9, 30, 0, 0, time.UTC), "mw-resume-2026-10-22"); err != nil {
		t.Fatal(err)
	}
	want := "--property=EnvironmentFile=-/home/someone/.config/mw/beads.env"
	at, mwAt := -1, -1
	for i, arg := range got {
		switch arg {
		case want:
			at = i
		case "/usr/local/bin/mw":
			mwAt = i
		}
	}
	if at < 0 {
		t.Fatalf("%q is not in %q", want, strings.Join(got, " "))
	}
	if at > mwAt {
		t.Errorf("the property is after the command, where systemd-run takes it for the command's own argument: %q", strings.Join(got, " "))
	}
}

func TestTimerCancelIgnoresATimerThatIsGone(t *testing.T) {
	timer := Timer{Run: func(context.Context, []string) (string, error) {
		return "", os.ErrNotExist
	}}
	if err := timer.Cancel(context.Background(), "mw-resume-x.timer"); err == nil {
		t.Fatal("a real failure was swallowed")
	}
	gone := Timer{Run: func(context.Context, []string) (string, error) {
		return "", &notLoaded{}
	}}
	if err := gone.Cancel(context.Background(), "mw-resume-x.timer"); err != nil {
		t.Fatalf("a timer that is not loaded is no fault: %v", err)
	}
}

type notLoaded struct{}

func (*notLoaded) Error() string { return "Unit mw-resume-x.timer not loaded." }

func TestConfigReadsAndSetsMaxBoxesWithTheWayBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("cap = 5\n\n[cloud]\nmax_boxes = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cfg := Config{Path: path, Out: &out}
	if v, set, err := cfg.MaxBoxes(context.Background()); err != nil || !set || v != "4" {
		t.Fatalf("max_boxes %q %v %v", v, set, err)
	}
	if err := cfg.SetMaxBoxes(context.Background(), "0"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := cfg.MaxBoxes(context.Background()); v != "0" {
		t.Fatalf("max_boxes is %q", v)
	}
	if !strings.Contains(out.String(), "way back: cp ") {
		t.Fatalf("no way back printed: %q", out.String())
	}
	if err := cfg.SetMaxBoxes(context.Background(), "0"); err != nil {
		t.Fatalf("setting what it already holds is no fault: %v", err)
	}
}

func TestRetryAddsForceOnlyWhenAsked(t *testing.T) {
	var got [][]string
	r := Retry{Mw: "/bin/mw", Run: func(_ context.Context, argv []string) (string, error) {
		got = append(got, argv)
		return "", nil
	}}
	if _, err := r.Retry(context.Background(), "mw-a.1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Retry(context.Background(), "mw-b.2", true); err != nil {
		t.Fatal(err)
	}
	if want := "/bin/mw retry mw-a.1"; strings.Join(got[0], " ") != want {
		t.Fatalf("got %v, want %s", got[0], want)
	}
	if want := "/bin/mw retry mw-b.2 --force"; strings.Join(got[1], " ") != want {
		t.Fatalf("got %v, want %s", got[1], want)
	}
}

func TestBuilderReachTypesOverSshAsAQuotedWord(t *testing.T) {
	var got []string
	reach := BuilderReach{
		Reach: map[string]string{"desktop": "ssh desktop"},
		Run:   func(_ context.Context, argv []string) (string, error) { got = argv; return "", nil },
	}
	if err := reach.Type(context.Background(), "desktop", "mw-gq6.30", "NOTE it's here\n"); err != nil {
		t.Fatalf("typing: %v", err)
	}
	if len(got) < 2 || got[0] != "ssh" || got[len(got)-2] != "desktop" {
		t.Fatalf("expected ssh to desktop, got %q", got)
	}
	if line := " " + strings.Join(got, " ") + " "; !strings.Contains(line, " -o ServerAliveInterval=15 ") || !strings.Contains(line, " -o ServerAliveCountMax=3 ") || !strings.Contains(line, " -o ConnectTimeout=15 ") {
		t.Fatalf("expected the keepalive and the connect timeout, got %q", got)
	}
	command := got[len(got)-1]
	if !strings.Contains(command, "mw note") || !strings.Contains(command, "--type-here") {
		t.Fatalf("expected the line as one quoted word of the command, got %q", command)
	}

	if err := (BuilderReach{Gaps: map[string]string{"box": "no address"}}).Type(context.Background(), "box", "x", "y"); err == nil || !strings.Contains(err.Error(), "no address") {
		t.Fatalf("expected a gap to say why, got %v", err)
	}
}

func TestFleetNeverListsOrAsksARetiredHost(t *testing.T) {
	var ran [][]string
	fleet := Fleet{Home: "laptop", Retired: []string{"desktop", "cloud1"},
		Reach: map[string]string{"desktop": "ssh desktop", "vps": "ssh vps"},
		Gaps:  map[string]string{"cloud1": "no address"},
		Run: func(_ context.Context, argv []string) (string, error) {
			ran = append(ran, argv)
			return `{}`, nil
		}}
	hosts, err := fleet.Hosts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(hosts, ",") != "laptop,vps" {
		t.Errorf("hosts = %v, want laptop,vps", hosts)
	}
	for _, host := range []string{"desktop", "cloud1"} {
		_, err := fleet.Resume(context.Background(), host, application.HostResumeOrder{})
		if err == nil || !strings.Contains(err.Error(), "retired") {
			t.Errorf("Resume(%s) = %v, want a refusal saying it is retired", host, err)
		}
	}
	if len(ran) != 0 {
		t.Errorf("ran %v, want no ssh to a retired host", ran)
	}
}
