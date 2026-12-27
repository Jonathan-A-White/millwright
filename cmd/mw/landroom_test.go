package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// an ssh that answers for the hosts of a book: cloud14 has room, cloud2's gate is
// held, boost1 does not answer.
func aBookOfHostsOverSSH(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$@" >> ` + log + `
case "$*" in
*cloud14*--room*) printf 'rig: yes\ngate: free\nload: 0.5 8 0\n' ;;
*cloud2*--room*) printf 'rig: yes\ngate: held by mw-x.1 check\nload: 1 8 0\n' ;;
*boost1*--room*) echo "ssh: connect to host boost1: Connection timed out" >&2; exit 255 ;;
*cloud14*) exit 0 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func testBatchHosts(t *testing.T) sshBatchHosts {
	h := newSSHBatchHosts("desktop", &apartproc.Landings{Dir: t.TempDir(), Program: "unused", Scope: noScopeRun(t), Poll: 20 * time.Millisecond})
	h.reach = func(context.Context) (map[string]string, map[string]string, error) {
		return map[string]string{"desktop": "ssh desktop", "cloud2": "ssh mw@cloud2", "cloud14": "ssh mw@cloud14", "boost1": "ssh mw@boost1"}, nil, nil
	}
	return h
}

func TestTheHostBookAsksEveryOtherHostForItsRoomAndNamesWhoCouldNotBeAsked(t *testing.T) {
	aBookOfHostsOverSSH(t)
	rooms, err := testBatchHosts(t).Rooms(context.Background(), "lampas")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	free := ""
	for _, r := range rooms {
		names = append(names, r.Host)
		if r.Free() {
			free = r.Host
		}
	}
	if got := strings.Join(names, ","); got != "boost1,cloud14,cloud2" {
		t.Fatalf("expected every host but the home asked, in name order, got %s", got)
	}
	if free != "cloud14" {
		t.Fatalf("expected only cloud14 to have room, got %q from %+v", free, rooms)
	}
	for _, r := range rooms {
		if r.Host == "boost1" && !strings.Contains(r.Trouble, "Connection timed out") {
			t.Errorf("expected boost1's trouble said, got %+v", r)
		}
		if r.Host == "cloud2" && r.GateHeldBy != "mw-x.1 check" {
			t.Errorf("expected cloud2's gate holder said, got %+v", r)
		}
	}
}

func TestTheHostBookLandsABatchOnAHostOverSSHAndWaitsForIt(t *testing.T) {
	log := aBookOfHostsOverSSH(t)
	h := testBatchHosts(t)
	if err := h.Land(context.Background(), "cloud14", "lampas", application.LandScope{}); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "mw@cloud14 bash -lc 'mw land '\\''lampas'\\'''") {
		t.Fatalf("expected mw land lampas run on cloud14 over ssh, got %q", calls)
	}
	if err := h.Land(context.Background(), "cloud99", "lampas", application.LandScope{}); err == nil || !strings.Contains(err.Error(), "no way to reach cloud99") {
		t.Fatalf("expected a host that is not in the book refused, got %v", err)
	}
}

// noScopeRun stands for systemd-run: it runs what follows its own options.
func noScopeRun(t *testing.T) string {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "systemd-run")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\nwhile [ \"$1\" != sh ]; do shift; done\nexec \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

func TestMwLandRoomSaysWhetherThisHostHasTheRigAndLandsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, ".config", "mw")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("[rigs]\nlampas = \""+home+"/lampas\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for rig, want := range map[string]string{"lampas": "rig: yes\n", "millwright": "rig: no\n"} {
		var out strings.Builder
		cmd := newLandCmd()
		cmd.SetOut(&out)
		cmd.SetArgs([]string{rig, "--room"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.String(), want) || !strings.Contains(out.String(), "\ngate: ") || !strings.Contains(out.String(), "\nload: ") {
			t.Fatalf("expected the room of %s to open with %q and say its gate and load, got %q", rig, want, out.String())
		}
	}
}

func TestMwLandRoomGoesWithNoOtherFlag(t *testing.T) {
	cmd := newLandCmd()
	cmd.SetArgs([]string{"lampas", "--room", "--one"})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--room") {
		t.Fatalf("expected --room with --one refused, got %v", err)
	}
}

// mw-gq6.1918: a host with a gate queued for its gate lock says so, so the home
// does not hand its batch to a host it would wait on.
func TestMwLandRoomSaysWhenGatesAreQueuedForTheGateLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, ".config", "mw")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("[rigs]\nlampas = \""+home+"/lampas\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gate := hostlock.NewGate(filepath.Join(home, SyncHaltStateDir), hostlock.WithGatePoll(5*time.Millisecond))
	first, err := gate.Take(context.Background(), "mw-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Holding.Release(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		gate.Take(ctx, "mw-b", nil)
	}()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(hangguard.Bound)
	for len(gate.Queued()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	var out strings.Builder
	cmd := newLandCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"lampas", "--room"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\nqueue: 1 mw-b\n") {
		t.Fatalf("expected a queue line naming mw-b, got %q", out.String())
	}
}

// mw-gq6.2149: the follower asks a landing on another host to hand on by running
// mw land <rig> --hand-on there over ssh.
func TestTheHostBookAsksALandingOnAHostToHandOnAndRemovesTheAsk(t *testing.T) {
	log := aBookOfHostsOverSSH(t)
	h := testBatchHosts(t)
	if err := h.AskHandOn(context.Background(), "cloud14", "lampas"); err != nil {
		t.Fatal(err)
	}
	if err := h.DropHandOn(context.Background(), "cloud14", "lampas"); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	for _, word := range []string{"ask", "drop"} {
		want := "mw@cloud14 bash -lc 'mw land '\\''lampas'\\'' --hand-on '\\''" + word + "'\\'''"
		if !strings.Contains(string(calls), want) {
			t.Errorf("expected --hand-on %s run on cloud14 over ssh, got %q", word, calls)
		}
	}
	if err := h.AskHandOn(context.Background(), "cloud99", "lampas"); err == nil || !strings.Contains(err.Error(), "no way to reach cloud99") {
		t.Fatalf("expected a host that is not in the book refused, got %v", err)
	}
}

func TestMwLandHandOnWritesTheAskTheLandingHereReadsAndRemovesIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	asks := apartproc.HandOns{Dir: landStateDir(home)}
	run := func(args ...string) error {
		cmd := newLandCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		return cmd.Execute()
	}
	for _, step := range []struct {
		word  string
		asked bool
	}{{"ask", true}, {"drop", false}} {
		if err := run("lampas", "--hand-on", step.word); err != nil {
			t.Fatal(err)
		}
		if got := asks.Asked(context.Background(), "lampas"); got != step.asked {
			t.Fatalf("after --hand-on %s expected asked=%v, got %v", step.word, step.asked, got)
		}
	}
	for _, args := range [][]string{{"lampas", "--hand-on", "now"}, {"lampas", "--hand-on", "ask", "--one"}} {
		if err := run(args...); err == nil {
			t.Errorf("expected %v refused", args)
		}
	}
}

// mw-gq6.2299: a WSL host that cannot see its Windows drive starts no Builder, so
// it says so in its room and the home hands it no batch.
func TestMwLandRoomSaysWhyThisHostsDiskGuardRefusesABuilder(t *testing.T) {
	for _, c := range []struct {
		name, config, report string
		disk                 bool
	}{
		{name: "no current report", disk: true},
		{name: "a current report over the floor", report: fmt.Sprintf("D: %d %d\n", int64(100)<<30, time.Now().Unix())},
		{name: "the drive guard off", config: "[dispatch]\nmin_drive_free_gb = 0\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			cfg := filepath.Join(home, ".config", "mw")
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				t.Fatal(err)
			}
			version, report := filepath.Join(home, "version"), filepath.Join(home, "drive-free")
			files := map[string]string{
				filepath.Join(cfg, "config.toml"): "[rigs]\nlampas = \"" + home + "/lampas\"\n" + c.config,
				version:                           "Linux version 6.6.87.2-microsoft-standard-WSL2\n",
			}
			if c.report != "" {
				files[report] = c.report
			}
			for path, text := range files {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			was := landRoomLoad
			t.Cleanup(func() { landRoomLoad = was })
			landRoomLoad = hostload.Proc{VersionFile: version, DriveFile: report,
				RootFree: func() (int64, error) { return 100 << 30, nil }}
			var out strings.Builder
			cmd := newLandCmd()
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"lampas", "--room"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if !c.disk {
				if strings.Contains(out.String(), "disk: ") {
					t.Fatalf("expected no disk line, got %q", out.String())
				}
				return
			}
			// NoRoom's own words for a host that cannot see its drive and is
			// short of nothing else.
			words := application.LoadReading{WSL: true}.NoRoom(application.RoomLimits{})
			if !strings.Contains(out.String(), "\ndisk: "+words+"\n") {
				t.Fatalf("expected the line %q, got %q", "disk: "+words, out.String())
			}
		})
	}
}

// mw-gq6.2302: a host under its memory floor starts no Builder, and so no fixer
// of a batch, so it says so in its room though its load is under its cores.
func TestMwLandRoomSaysWhenThisHostsMemoryIsUnderItsFloor(t *testing.T) {
	for _, c := range []struct {
		name, config string
		availableKB  int64
		short        bool
	}{
		{name: "under the floor", availableKB: 512 * 1024, short: true},
		{name: "at the floor", availableKB: 2048 * 1024},
		{name: "under the default floor, over the config's", config: "[dispatch]\nroom_min_free_mb = 256\n", availableKB: 512 * 1024},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			cfg := filepath.Join(home, ".config", "mw")
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				t.Fatal(err)
			}
			version, loadavg, meminfo := filepath.Join(home, "version"), filepath.Join(home, "loadavg"), filepath.Join(home, "meminfo")
			for path, text := range map[string]string{
				filepath.Join(cfg, "config.toml"): "[rigs]\nlampas = \"" + home + "/lampas\"\n" + c.config,
				version:                           "Linux version 6.8.0-generic\n",
				loadavg:                           "0.10 0.10 0.10 1/100 1\n",
				meminfo:                           fmt.Sprintf("MemAvailable: %d kB\n", c.availableKB),
			} {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			was := landRoomLoad
			t.Cleanup(func() { landRoomLoad = was })
			landRoomLoad = hostload.Proc{File: loadavg, MemFile: meminfo, Cores: 8, VersionFile: version,
				DriveFile: filepath.Join(home, "drive-free"),
				RootFree:  func() (int64, error) { return 100 << 30, nil }}
			var out strings.Builder
			cmd := newLandCmd()
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"lampas", "--room"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if !c.short {
				if strings.Contains(out.String(), "memory: ") {
					t.Fatalf("expected no memory line, got %q", out.String())
				}
				return
			}
			// NoRoom's own words for a host short of memory alone.
			words := application.LoadReading{MemAvailableMB: c.availableKB / 1024, MemKnown: true}.NoRoom(application.RoomLimits{})
			if !strings.Contains(out.String(), "\nmemory: "+words+"\n") {
				t.Fatalf("expected the line %q, got %q", "memory: "+words, out.String())
			}
			room, err := application.ParseBatchRoom("desktop", out.String())
			if err != nil {
				t.Fatal(err)
			}
			if room.Free() {
				t.Fatalf("expected a host under its memory floor to have no room, got %+v", room)
			}
		})
	}
}
