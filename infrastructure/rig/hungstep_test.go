package rig_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// aSilenceCeiling is a ceiling short enough to meet in a test, and long enough
// that a command still printing is never taken for a silent one on a busy host.
const aSilenceCeiling = 3 * time.Second

// aHungLine is a command line that prints one line and then sleeps for ever, with
// a child of its own that holds the output pipe. child reads that child's pid.
func aHungLine(t *testing.T) (line string, child func() int) {
	t.Helper()
	pidfile := filepath.Join(t.TempDir(), "child.pid")
	line = `echo the-line-before-the-hang; sleep 1000 & echo $! > ` + pidfile + `; wait`
	child = func() int {
		said, err := os.ReadFile(pidfile)
		if err != nil {
			t.Fatalf("reading the child's pid: %v", err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(said)))
		if err != nil {
			t.Fatalf("a pid that is none: %q", said)
		}
		return pid
	}
	return line, child
}

func assertSaysItEndedASilentCommand(t *testing.T, output, command string) {
	t.Helper()
	for _, want := range []string{command, "ceiling of 3s", "written nothing for", "the-line-before-the-hang"} {
		if !strings.Contains(output, want) {
			t.Errorf("expected the output to say %q, got:\n%s", want, output)
		}
	}
}

func TestAGateStepThatNeverEndsIsEndedAtItsBound(t *testing.T) {
	t.Parallel()
	line, child := aHungLine(t)
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil {
		t.Fatalf("expected a red run, got the error %v", err)
	}
	if ctx.Err() != nil {
		t.Fatalf("the hung command was ended by the test's own guard, not at its ceiling")
	}
	if checked.Passed || checked.NotRun {
		t.Errorf("expected a run that was made and did not pass, got %+v", checked)
	}
	assertSaysItEndedASilentCommand(t, checked.Output, line)
	assertEnded(t, []int{child()})
}

// A command that answers SIGTERM by exiting 0 was still ended for its silence.
func TestAHungCommandThatExitsZeroOnBeingToldToStopIsNotAPass(t *testing.T) {
	t.Parallel()
	line := `trap 'exit 0' TERM; echo the-line-before-the-hang; while :; do sleep 0.1; done`
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil {
		t.Fatalf("expected a red run, got the error %v", err)
	}
	if checked.Passed || checked.NotRun {
		t.Errorf("expected a run that was made and did not pass, got %+v", checked)
	}
	assertSaysItEndedASilentCommand(t, checked.Output, line)
}

func TestACommandThatKeepsPrintingPastTheCeilingIsNotEnded(t *testing.T) {
	t.Parallel()
	// Ten lines half a second apart: longer in all than the ceiling, never silent
	// for more than a sixth of it.
	line := `for i in 1 2 3 4 5 6 7 8 9 10; do echo at-work $i; sleep 0.5; done; echo all-done`
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()
	began := time.Now()

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil || !checked.Passed || !strings.Contains(checked.Output, "all-done") {
		t.Fatalf("expected the command to pass, got %v %+v", err, checked)
	}
	if took := time.Since(began); took <= aSilenceCeiling {
		t.Errorf("the command ran for %s, which is no longer than the ceiling, so this shows nothing", took)
	}
	if strings.Contains(checked.Output, "written nothing for") {
		t.Errorf("expected no word of silence, got:\n%s", checked.Output)
	}
}

func TestAChangedSpecsRunThatGoesSilentIsEndedAtItsBound(t *testing.T) {
	t.Parallel()
	dir := specsRepo(t, "tests/e2e/a.spec.ts")
	line, child := aHungLine(t)
	line = ": {specs}; " + line
	checks := rig.NewChecks(rig.WithSpecCommands(map[string]string{"millwright": line}), rig.WithSilenceCeiling(aSilenceCeiling))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()

	run, err := checks.RunSpecs(ctx, "millwright", dir, "main")

	if err != nil {
		t.Fatalf("expected a red run, got the error %v", err)
	}
	if ctx.Err() != nil {
		t.Fatalf("the hung command was ended by the test's own guard, not at its ceiling")
	}
	if run.Passed || run.NotRun {
		t.Errorf("expected a run that was made and did not pass, got %+v", run.Checked)
	}
	assertSaysItEndedASilentCommand(t, run.Output, run.Command)
	assertEnded(t, []int{child()})
}

// A caller's own bound that is reached first still ends the run as cut.
func TestACallersBoundReachedBeforeTheCeilingStillCutsTheRun(t *testing.T) {
	t.Parallel()
	line, _ := aHungLine(t)
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(time.Hour))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()

	_, err := checks.Run(application.WithRunBound(ctx, aSilenceCeiling), "millwright", t.TempDir())

	var cut *application.RunCutError
	if !errors.As(err, &cut) {
		t.Fatalf("expected the run to be cut at its bound with a RunCutError, got %v", err)
	}
}
