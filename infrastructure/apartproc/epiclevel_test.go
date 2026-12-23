package apartproc_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
)

func TestALevelRunsMwEpicLevelForItsRigAndTellsHowItEnded(t *testing.T) {
	l := &apartproc.EpicLevels{Dir: t.TempDir(), Program: standIn(t, "0", 1), Scope: noScope(t), Poll: 20 * time.Millisecond}
	err := l.Run(context.Background(), "lampas", "mw-x")
	if err == nil || !strings.Contains(err.Error(), "the level of epic/mw-x in lampas did not bring it level (exit status 1") {
		t.Errorf("got %v", err)
	}
	if args, _ := os.ReadFile(l.Program + ".args"); strings.TrimSpace(string(args)) != "epic level mw-x --rig lampas" {
		t.Errorf("ran mw %q", args)
	}
}
