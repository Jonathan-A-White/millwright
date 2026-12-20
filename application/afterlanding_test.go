package application_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// A command that ran past its limit and finished of itself is not said to be
// stopped or half-deployed; one stopped at the stretched limit is (mw-gq6.1268).
func TestALateCommandIsSaidToHaveFinishedByItselfAndNotToHaveBeenStopped(t *testing.T) {
	late := application.Ran{Command: "npm run lxx:ship", Limit: 5 * time.Minute, Took: 7 * time.Minute}
	if !late.Succeeded() || !late.Late() {
		t.Fatalf("expected a late pass, got %+v", late)
	}
	want := "after landing: npm run lxx:ship: ok, but it ran 7m0s, past its limit of 5m0s, and finished by itself"
	if got := late.Line(); got != want {
		t.Errorf("expected %q, got %q", want, got)
	}

	onTime := application.Ran{Command: "make build", Limit: 5 * time.Minute, Took: 4 * time.Minute}
	if onTime.Late() || onTime.Line() != "after landing: make build: ok" {
		t.Errorf("expected a run inside its limit to read as it always did, got %q", onTime.Line())
	}

	failed := application.Ran{Command: "make build", Status: 2, Output: "boom\n", Limit: time.Minute, Took: 2 * time.Minute}
	if line := failed.Line(); !strings.Contains(line, "exit status 2 (it ran 2m0s, past its limit of 1m0s, and finished by itself): boom") {
		t.Errorf("expected a late failure to say so, got %q", line)
	}

	hung := application.Ran{Command: "make build", Status: -1, TimedOut: 10 * time.Minute, Limit: 5 * time.Minute, Took: 10 * time.Minute}
	if hung.Late() || hung.Succeeded() || !strings.Contains(hung.Line(), "stopped after 10m0s, still running") {
		t.Errorf("expected a hung command to be stopped and said so, got %q", hung.Line())
	}
}

// A command stopped at twice its limit says the limit it was stopped at, that the
// stop is at twice the rig's limit, and the table that gives the rig longer
// (mw-gq6.1292).
func TestAStoppedCommandNamesItsLimitAndTheTableThatGivesTheRigLonger(t *testing.T) {
	hung := application.Ran{Command: "make build", Status: -1, TimedOut: 10 * time.Minute, Limit: 5 * time.Minute, Took: 10 * time.Minute}
	got := hung.StoppedWords("lampas")
	for _, want := range []string{
		"stopped at twice the rig's limit of 5m0s",
		`set [after_landing_limit] lampas = "<time>" in the config file to give this rig longer`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q to hold %q", got, want)
		}
	}
	if quiet := (application.Ran{Command: "make build", Limit: 5 * time.Minute, Took: time.Minute}).StoppedWords("lampas"); quiet != "" {
		t.Errorf("expected a command that was not stopped to say nothing, got %q", quiet)
	}
	untimed := application.Ran{Command: "make build", Status: -1, TimedOut: 10 * time.Minute}
	if got := untimed.StoppedWords("lampas"); !strings.Contains(got, "[after_landing_limit] lampas") || strings.Contains(got, "0s") {
		t.Errorf("expected an untimed stop to name the table and no limit, got %q", got)
	}
}

// A line of five steps stopped at its limit in the fifth says the whole line was
// stopped and what each step took, and does not say the fifth used the ten
// minutes: the install, the build and the upload had (mw-gq6.2076).
func TestAStoppedLineSaysTheWholeWasStoppedAndWhatEachStepTook(t *testing.T) {
	steps := []string{"npm ci", "npm run build", "rsync dist host:", "make shots", "hosts/lampas-morpheus-sync.sh"}
	took := []time.Duration{130 * time.Second, 331 * time.Second, 4 * time.Second, 133 * time.Second, 2 * time.Second}
	hung := application.Ran{Command: strings.Join(steps, " && "), Steps: steps, Step: 5, StepTook: took, Status: -1,
		TimedOut: 10 * time.Minute, Limit: 5 * time.Minute, Took: 10 * time.Minute, Output: "syncing\n"}
	line := hung.Line()
	for _, want := range []string{
		"the whole line was stopped after 10m0s (limit 5m0s, twice)",
		"step 1 2m10s", "step 2 5m31s", "step 3 4s", "step 4 2m13s", "step 5 2s, still running",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("expected %q to hold %q", line, want)
		}
	}
	for _, not := range []string{"step 5 of 5", "stopped after 10m0s, still running"} {
		if strings.Contains(line, not) {
			t.Errorf("expected %q not to blame the fifth step for the whole's time with %q", line, not)
		}
	}
	if !strings.Contains(line, "syncing") {
		t.Errorf("expected the last output to be kept, got %q", line)
	}
}

// A line of one step, a failure by exit status and a run with no step times read
// as they did.
func TestAStoppedRunWithoutStepTimesOrOfOneStepReadsAsItDid(t *testing.T) {
	one := application.Ran{Command: "make build", Steps: []string{"make build"}, Step: 1, StepTook: []time.Duration{10 * time.Minute}, Status: -1, TimedOut: 10 * time.Minute, Limit: 5 * time.Minute}
	if got, want := one.Line(), "after landing: make build: stopped after 10m0s, still running"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	steps := []string{"a", "b"}
	failed := application.Ran{Command: "a && b", Steps: steps, Step: 2, StepTook: []time.Duration{time.Second, time.Second}, Status: 3, Output: "boom\n"}
	if got, want := failed.Line(), "after landing: a && b: step 2 of 2, b: exit status 3: boom"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// The mail of a rig with no limit of its own names the key to set; one with a
// limit set says its value.
func TestAStoppedLineNamesTheKeyToSetAndTheLimitInForce(t *testing.T) {
	steps := []string{"a", "b"}
	own := application.Ran{Command: "a && b", Steps: steps, Step: 2, StepTook: []time.Duration{time.Minute, time.Minute}, Status: -1, TimedOut: 30 * time.Minute, Limit: 15 * time.Minute}
	if got := own.StoppedWords("lampas"); !strings.Contains(got, "of 15m0s") || !strings.Contains(got, "[after_landing_limit] lampas") {
		t.Errorf("expected the limit in force and the key, got %q", got)
	}
	none := application.Ran{Command: "a && b", Steps: steps, Step: 2, StepTook: []time.Duration{time.Minute, time.Minute}, Status: -1, TimedOut: 10 * time.Minute}
	if got := none.StoppedWords("lampas"); !strings.Contains(got, "[after_landing_limit] lampas") {
		t.Errorf("expected the key to set, got %q", got)
	}
}
