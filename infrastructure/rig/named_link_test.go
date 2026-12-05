package rig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// A rig whose real-data tests need a link its landing lacks (lampas: data/raw,
// made by npm run lxx:link) names the link line, and RunNamed runs it in the
// landing before the named tests (mw-ocvmnyc).
func TestRunNamedRunsTheRigsLinkLineBeforeTheNamedTests(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(
		rig.WithNamedCommands(map[string]string{"lampas": "echo tests >> " + log}),
		rig.WithNamedLinks(map[string]string{"lampas": "echo link >> " + log}),
	)

	run, err := checks.RunNamed(context.Background(), "lampas", dir, []string{"a.test.ts"})
	if err != nil {
		t.Fatal(err)
	}
	if !run.Ran || !run.Passed {
		t.Errorf("expected a passed run of the line, got %+v", run)
	}
	order, _ := os.ReadFile(log)
	if want := "link\ntests\n"; string(order) != want {
		t.Errorf("the lines ran in the order %q, want %q", order, want)
	}
}

// A link that fails leaves the tests unrun, and the run is a failed one that
// names no test: they would skip or fail for want of the data, and main alone
// could not decide whose the failure is.
func TestRunNamedDoesNotRunTheTestsWhenTheLinkLineFails(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(
		rig.WithNamedCommands(map[string]string{"lampas": "echo tests >> " + log}),
		rig.WithNamedLinks(map[string]string{"lampas": "echo no data/raw to link; exit 3"}),
	)

	run, err := checks.RunNamed(context.Background(), "lampas", dir, []string{"a.test.ts"})
	if err != nil {
		t.Fatal(err)
	}
	if !run.Ran || run.Passed || !strings.Contains(run.Output, "no data/raw to link") {
		t.Errorf("expected a failed run, saying the link's words, got %+v", run)
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("the named tests ran after the link line failed")
	}
}

// A rig with no link line runs the named tests as it did.
func TestRunNamedWithNoLinkLineRunsTheTestsAlone(t *testing.T) {
	dir := t.TempDir()
	checks := rig.NewChecks(
		rig.WithNamedCommands(map[string]string{"lampas": "true"}),
		rig.WithNamedLinks(map[string]string{"another": "exit 1"}),
	)
	run, err := checks.RunNamed(context.Background(), "lampas", dir, []string{"a.test.ts"})
	if err != nil || !run.Ran || !run.Passed {
		t.Errorf("RunNamed = %+v, %v; want a passed run", run, err)
	}
}
