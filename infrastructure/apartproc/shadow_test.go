package apartproc_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
)

func TestAShadowRunOutlivesTheFollowerAndTheNextBatchsIsARunOfItsOwn(t *testing.T) {
	prog := heldStandIn(t)
	s := &apartproc.Shadows{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	stopped, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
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
