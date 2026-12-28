package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2338: the Checks mw makes read this host's own give-way record, so a
// command stopped while the host gives way is not ended as silent.
func TestTheChecksMwMakesDoNotCountWhatThisHostGaveWay(t *testing.T) {
	aStandingMarker(t)
	checks := hostChecks(rig.WithCommand("sleep 5; echo after-it-went-on"), rig.WithSilenceCeiling(3*time.Second))

	// The marker stands from before the run, so none of its silence is its own.
	checked, err := checks.Run(context.Background(), "millwright", t.TempDir())

	if err != nil || !checked.Passed || !strings.Contains(checked.Output, "after-it-went-on") {
		t.Fatalf("expected the command to pass, got %v %+v", err, checked)
	}
}

func TestEveryChecksMwMakesIsMadeByHostChecks(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(source), "rig.NewChecks(")
		if n > 0 && file != "giveway.go" {
			t.Errorf("%s calls rig.NewChecks: make it with hostChecks", file)
		}
		made += n
	}
	if made != 1 {
		t.Errorf("expected rig.NewChecks called once, in hostChecks, it is called %d time(s)", made)
	}
}
