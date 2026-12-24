package apartproc_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
)

func TestAShadowRunOutlivesTheFollowerAndTheNextBatchsIsARunOfItsOwn(t *testing.T) {
	prog := heldStandIn(t)
	s := &apartproc.Shadows{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	stopped, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		look := time.NewTicker(5 * time.Millisecond)
		defer look.Stop()
		for range look.C {
			if _, err := os.Stat(prog + ".args"); err == nil || stopped.Err() != nil { // the run is under way
				stop()
				return
			}
		}
	}()
	if err := s.Run(stopped, "lampas", 556); err == nil {
		t.Fatal("expected the wait cut short by the follower stopping")
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, batch := range []int{556, 557} {
		if err := s.Run(context.Background(), "lampas", batch); err != nil {
			t.Fatal(err)
		}
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.TrimSpace(string(args)); got != "suite lampas --shadow 556\nsuite lampas --shadow 557" {
		t.Errorf("expected each batch run once, got %q", got)
	}
}

func TestAShadowRunThatKeptNoComparisonIsToldWithItsBatch(t *testing.T) {
	s := &apartproc.Shadows{Dir: t.TempDir(), Program: standIn(t, "0", 1), Scope: noScope(t), Poll: 20 * time.Millisecond}
	err := s.RunOn(context.Background(), "lampas", 556, "cloud9", []string{s.Program})
	if err == nil || !strings.Contains(err.Error(), "the shadow run of batch 556 of lampas on cloud9 kept no comparison") {
		t.Errorf("got %v", err)
	}
}

// mw-svhwiaj.36: a follower that comes back finds the run of any batch of the rig
// still going, waits for it and begins none; a run whose process is gone, and
// another rig's, do not count.
func TestAShadowRunStillGoingIsFoundByItsRigAndWaitedFor(t *testing.T) {
	prog := heldStandIn(t)
	s := &apartproc.Shadows{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	if _, running, err := s.Running(context.Background(), "lampas"); err != nil || running {
		t.Fatalf("expected none running yet, got %v, %v", running, err)
	}
	stopped, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		look := time.NewTicker(5 * time.Millisecond)
		defer look.Stop()
		for range look.C {
			if _, err := os.Stat(prog + ".args"); err == nil || stopped.Err() != nil { // the run is under way
				stop()
				return
			}
		}
	}()
	if err := s.Run(stopped, "lampas", 1086); err == nil {
		t.Fatal("expected the wait cut short by the follower stopping")
	}

	back := &apartproc.Shadows{Dir: s.Dir, Program: prog, Scope: s.Scope, Poll: s.Poll}
	if batch, running, err := back.Running(context.Background(), "lampas"); err != nil || !running || batch != 1086 {
		t.Fatalf("expected batch 1086 running, got %d, %v, %v", batch, running, err)
	}
	for _, other := range []string{"lamp", "lampas-web"} {
		if batch, running, err := back.Running(context.Background(), other); err != nil || running {
			t.Errorf("expected no run of %s, got %d, %v", other, batch, err)
		}
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := back.Await(context.Background(), "lampas", 1086); err != nil {
		t.Fatal(err)
	}
	if batch, running, err := back.Running(context.Background(), "lampas"); err != nil || running {
		t.Errorf("expected the run that ended not to count, got %d, %v", batch, err)
	}

	// A run that was killed wrote no status: its pid is all it left.
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Dir, "lampas-1085")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(gone.Process.Pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if batch, running, err := back.Running(context.Background(), "lampas"); err != nil || running {
		t.Errorf("expected the killed run not to count, got %d, %v", batch, err)
	}
	if args, _ := os.ReadFile(prog + ".args"); strings.TrimSpace(string(args)) != "suite lampas --shadow 1086" {
		t.Errorf("expected one run begun, got %q", args)
	}
}
