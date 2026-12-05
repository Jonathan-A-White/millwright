package rig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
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

// The gate's whole-suite run in a landing is Run, and it runs the rig's link line
// first as RunNamed does: a real-data test of the rig would otherwise skip itself
// there for want of the data (mw-98ly6eh).
func TestRunRunsTheRigsLinkLineBeforeItsTests(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(
		rig.WithCommands(map[string]string{"lampas": "echo tests >> " + log}),
		rig.WithNamedLinks(map[string]string{"lampas": "echo link >> " + log}),
	)

	checked, err := checks.Run(context.Background(), "lampas", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !checked.Passed {
		t.Errorf("expected a passed run, got %+v", checked)
	}
	order, _ := os.ReadFile(log)
	if want := "link\ntests\n"; string(order) != want {
		t.Errorf("the lines ran in the order %q, want %q", order, want)
	}
	if want := checks.Command("lampas"); checked.Command != want {
		t.Errorf("the run names its command %q, want the rig's tests line %q", checked.Command, want)
	}
}

// A link that fails is a failed run of the whole suite, and the tests are not run.
func TestRunDoesNotRunTheTestsWhenTheLinkLineFails(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(
		rig.WithCommands(map[string]string{"lampas": "echo tests >> " + log}),
		rig.WithNamedLinks(map[string]string{"lampas": "echo no data/raw to link; exit 3"}),
	)

	checked, err := checks.Run(context.Background(), "lampas", dir)
	if err != nil {
		t.Fatal(err)
	}
	if checked.Passed || !strings.Contains(checked.Output, "no data/raw to link") {
		t.Errorf("expected a failed run, saying the link's words, got %+v", checked)
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("the tests ran after the link line failed")
	}
}

// A rig with no link line has its whole suite run as it was.
func TestRunWithNoLinkLineRunsTheTestsAlone(t *testing.T) {
	checks := rig.NewChecks(
		rig.WithCommands(map[string]string{"lampas": "true"}),
		rig.WithNamedLinks(map[string]string{"another": "exit 1"}),
	)
	checked, err := checks.Run(context.Background(), "lampas", t.TempDir())
	if err != nil || !checked.Passed {
		t.Errorf("Run = %+v, %v; want a passed run", checked, err)
	}
}

// The rig's related-tests line and its changed-specs line are run in a landing
// as the named tests and the whole suite are, so each runs the rig's link line
// first: a real-data test of the rig would otherwise skip itself there for want
// of the data (mw-8sc7igh).
func TestRunRelatedRunsTheRigsLinkLineBeforeItsTests(t *testing.T) {
	t.Run("related tests", func(t *testing.T) {
		dir := specsRepo(t, "src/x.ts")
		log := filepath.Join(t.TempDir(), "order.txt")
		checks := rig.NewChecks(
			rig.WithRelatedCommands(map[string]string{"lampas": "echo tests {files} >> " + log}),
			rig.WithNamedLinks(map[string]string{"lampas": "echo link >> " + log}),
		)

		run, err := checks.RunRelated(context.Background(), "lampas", dir, application.RelatedSpan{Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		if !run.Ran || !run.Passed {
			t.Errorf("expected a passed run of the line, got %+v", run)
		}
		order, _ := os.ReadFile(log)
		if want := "link\ntests src/x.ts\n"; string(order) != want {
			t.Errorf("the lines ran in the order %q, want %q", order, want)
		}
		if want := "echo tests src/x.ts >> " + log; run.Command != want {
			t.Errorf("the run names its command %q, want the rig's tests line %q", run.Command, want)
		}
	})

	t.Run("changed specs", func(t *testing.T) {
		dir := specsRepo(t, "tests/e2e/talk-fit.spec.ts")
		log := filepath.Join(t.TempDir(), "order.txt")
		checks := rig.NewChecks(
			rig.WithSpecCommands(map[string]string{"lampas": "echo tests {specs} >> " + log}),
			rig.WithNamedLinks(map[string]string{"lampas": "echo link >> " + log}),
		)

		run, err := checks.RunSpecs(context.Background(), "lampas", dir, "main")
		if err != nil {
			t.Fatal(err)
		}
		if !run.Passed {
			t.Errorf("expected a passed run, got %+v", run)
		}
		order, _ := os.ReadFile(log)
		if want := "link\ntests tests/e2e/talk-fit.spec.ts\n"; string(order) != want {
			t.Errorf("the lines ran in the order %q, want %q", order, want)
		}
		if want := "echo tests tests/e2e/talk-fit.spec.ts >> " + log; run.Command != want {
			t.Errorf("the run names its command %q, want the rig's specs line %q", run.Command, want)
		}
	})

	t.Run("a failed link leaves the tests unrun", func(t *testing.T) {
		dir := specsRepo(t, "src/x.ts", "tests/e2e/talk-fit.spec.ts")
		log := filepath.Join(t.TempDir(), "order.txt")
		checks := rig.NewChecks(
			rig.WithRelatedCommands(map[string]string{"lampas": "echo tests >> " + log + " # {files}"}),
			rig.WithSpecCommands(map[string]string{"lampas": "echo tests >> " + log + " # {specs}"}),
			rig.WithNamedLinks(map[string]string{"lampas": "echo no data/raw to link; exit 3"}),
		)

		related, err := checks.RunRelated(context.Background(), "lampas", dir, application.RelatedSpan{Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		if related.Passed || !strings.Contains(related.Output, "no data/raw to link") {
			t.Errorf("expected a failed related run, saying the link's words, got %+v", related)
		}
		specs, err := checks.RunSpecs(context.Background(), "lampas", dir, "main")
		if err != nil {
			t.Fatal(err)
		}
		if specs.Passed || !strings.Contains(specs.Output, "no data/raw to link") {
			t.Errorf("expected a failed specs run, saying the link's words, got %+v", specs)
		}
		if _, err := os.Stat(log); err == nil {
			t.Errorf("the tests ran after the link line failed")
		}
	})
}

// A part of a rig's gate, or a line of its suite, is a line of its tests: RunTestsLine
// runs the rig's link line before it where RunLine runs it as it is (mw-q5j0ooe).
func TestRunTestsLineRunsTheRigsLinkLineBeforeTheLineAndRunLineDoesNot(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(rig.WithNamedLinks(map[string]string{"lampas": "echo link >> " + log}))

	bare, err := checks.RunLine(context.Background(), "lampas", dir, "echo part >> "+log)
	if err != nil || !bare.Passed {
		t.Fatalf("RunLine = %+v, %v; want a passed run", bare, err)
	}
	linked, err := checks.RunTestsLine(context.Background(), "lampas", dir, "echo part >> "+log)
	if err != nil || !linked.Passed {
		t.Fatalf("RunTestsLine = %+v, %v; want a passed run", linked, err)
	}
	if linked.Command != "echo part >> "+log {
		t.Errorf("the run names %q, not the part's own line", linked.Command)
	}
	order, _ := os.ReadFile(log)
	if want := "part\nlink\npart\n"; string(order) != want {
		t.Errorf("the lines ran in the order %q, want %q", order, want)
	}
}

// A link that fails leaves the part unrun, and the run is a failed one.
func TestRunTestsLineDoesNotRunTheLineWhenTheLinkLineFails(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "order.txt")
	checks := rig.NewChecks(rig.WithNamedLinks(map[string]string{"lampas": "echo no data/raw; exit 3"}))

	run, err := checks.RunTestsLine(context.Background(), "lampas", dir, "echo part >> "+log)
	if err != nil || run.Passed || !strings.Contains(run.Output, "no data/raw") {
		t.Errorf("RunTestsLine = %+v, %v; want a failed run saying the link's words", run, err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("the part ran after the link line failed")
	}
}
