package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The ways a bug names its check, in the order dispatch looks for them
// (mw-gq6.775).
const (
	CheckFromSuite = "the suite's spec"
	CheckFromLine  = "a Check: line"
	CheckFromEval  = "a grist eval line"
	CheckFromTitle = "a spec path in the title"

	noCheckNamed    = "no check named: dispatching"
	noGristKeyHere  = "no key on this host: dispatching"
	checkLinePrefix = "check:"
)

// BugCheck is the check a bug names for itself: one spec to run alone on its
// rig's main, or the examples of one grind to send with mw grist eval.
type BugCheck struct {
	// Source is how the bug named it (the CheckFrom words).
	Source string
	// Spec is the test file, when the check is one spec.
	Spec string
	// App, Kind and Examples are the grind and its examples, when the check is
	// mw grist eval <App> <Kind> --example <Examples>.
	App, Kind string
	Examples  []string
}

// IsExample says the check sends grist examples and not a spec.
func (c BugCheck) IsExample() bool { return c.App != "" }

// String is the check as the dispatch line and the closing reason name it.
func (c BugCheck) String() string {
	if !c.IsExample() {
		return c.Spec
	}
	return fmt.Sprintf("mw grist eval %s %s --example %s", c.App, c.Kind, strings.Join(c.Examples, " --example "))
}

// bugCheck is the check a bug names, and whether dispatch re-runs the story at
// all: a story that is not a bug, or a flaky file's or a flaky example's bug, is
// never re-run, and
// says nothing of it. A bug that names no check is asked about, and found is
// false. The order is the suite spec field, a line beginning "Check:", a line
// running mw grist eval with --example, a test file in the title.
func bugCheck(detail StoryDetail, files string) (check BugCheck, found, asked bool) {
	if spec, suite := suiteSpec(detail, files); suite {
		return BugCheck{Source: CheckFromSuite, Spec: spec}, true, true
	}
	title := detail.Story.Title
	if !hasLabel(detail.Labels, LabelBug) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(title)), "[bug]") {
		return BugCheck{}, false, false
	}
	if flaky := testFileName.FindString(title); flaky != "" && strings.Contains(title, flaky+flakyOnMain) {
		return BugCheck{}, false, false
	}
	if flakeBug(detail) {
		return BugCheck{}, false, false
	}
	for _, text := range []string{detail.Description, detail.Acceptance} {
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if len(line) < len(checkLinePrefix) || strings.ToLower(line[:len(checkLinePrefix)]) != checkLinePrefix {
				continue
			}
			rest := line[len(checkLinePrefix):]
			if _, assigned := commandRunner(rest); assigned {
				// The check runs under an environment the recheck cannot give it:
				// the bare run on main is not it (mw-gq6.845).
				return BugCheck{}, false, true
			}
			if one, ok := gristEvalCheck(rest); ok {
				one.Source = CheckFromLine
				return one, true, true
			}
			if spec := testFileName.FindString(rest); spec != "" {
				return BugCheck{Source: CheckFromLine, Spec: spec}, true, true
			}
		}
	}
	for _, text := range []string{detail.Description, detail.Acceptance} {
		if one, ok := gristEvalCheck(text); ok {
			one.Source = CheckFromEval
			return one, true, true
		}
	}
	if spec := testFileName.FindString(title); spec != "" && !acceptanceRunsAnother(detail.Acceptance, spec) {
		return BugCheck{Source: CheckFromTitle, Spec: spec}, true, true
	}
	return BugCheck{}, false, true
}

// commandRunners are the first words of a command an acceptance criterion runs.
var commandRunners = map[string]bool{
	"npx": true, "npm": true, "pnpm": true, "yarn": true, "bun": true, "node": true,
	"go": true, "mw": true, "make": true, "vitest": true, "playwright": true,
}

// textTools are the shell tools that read a file or test its text. A criterion
// that begins with one is another check even when it names the title's spec: it
// reads the spec, it does not run it (mw-gq6.1828).
var textTools = map[string]bool{
	"sed": true, "grep": true, "awk": true, "sh": true, "bash": true,
	"test": true, "find": true, "wc": true,
}

// envAssignment is a leading NAME=value word of a command.
var envAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// commandRunner is the first word of command that is not a NAME=value
// assignment, and whether any assignment came before it (mw-gq6.845).
func commandRunner(command string) (runner string, assigned bool) {
	for _, word := range strings.Fields(command) {
		if !envAssignment.MatchString(word) {
			return word, assigned
		}
		assigned = true
	}
	return "", assigned
}

var (
	numberedCriterion  = regexp.MustCompile(`^\s*\d+[.)]\s+`)
	criterionBackticks = regexp.MustCompile("`([^`]+)`")
)

// acceptanceRunsAnother says a numbered criterion of the acceptance runs a command
// that is not a run of spec: the bug's own check, so a test its title names is the
// symptom's and not the check (mw-gq6.841). A command is a backticked span or the
// rest of the line, beginning with a runner such as npx, npm, go, mw or make,
// or a shell text tool such as sed, grep or awk (which counts even when it names
// spec), after any NAME=value assignments. A command that runs spec under such an
// assignment is another check too: the bare run is not it (mw-gq6.845).
func acceptanceRunsAnother(acceptance, spec string) bool {
	for _, line := range strings.Split(acceptance, "\n") {
		loc := numberedCriterion.FindStringIndex(line)
		if loc == nil {
			continue
		}
		rest := strings.TrimSpace(line[loc[1]:])
		commands := []string{}
		for _, m := range criterionBackticks.FindAllStringSubmatch(rest, -1) {
			commands = append(commands, strings.TrimSpace(m[1]))
		}
		commands = append(commands, rest)
		for _, command := range commands {
			runner, assigned := commandRunner(command)
			if textTools[runner] || commandRunners[runner] && (assigned || !strings.Contains(command, spec)) {
				return true
			}
		}
	}
	return false
}

// flakeWords are the words that say a bug is about a flake; manyRuns are the ways
// an acceptance asks for more than one run ("3 of 3", "five in a row");
// runsInRuns reads "1 in 3" and "6 runs in 6", whose first number must not pass
// the second to be a count of runs ("Psalm 23 in 3 John" is not one).
var (
	flakeWords = regexp.MustCompile(`(?i)\bflak(?:e|es|ed|ing|y)\b`)
	manyRuns   = regexp.MustCompile(`(?i)\b(?:\d+|one|two|three|four|five|six|seven|eight|nine|ten) of \d+\b|\bin a row\b`)
	runsInRuns = regexp.MustCompile(`(?i)\b(\d+)(?: runs?)? in (\d+)\b`)
)

// asksManyRuns says text names a count of runs: "3 of 3", "five in a row",
// "1 in 3", "6 runs in 6".
func asksManyRuns(text string) bool {
	if manyRuns.MatchString(text) {
		return true
	}
	for _, m := range runsInRuns.FindAllStringSubmatch(text, -1) {
		n, errN := strconv.Atoi(m[1])
		of, errOf := strconv.Atoi(m[2])
		if errN == nil && errOf == nil && n <= of {
			return true
		}
	}
	return false
}

// flakeBug says a bug is about a flake, or asks for more than one passing run:
// one pass on main does not fix it, so the recheck leaves it to a session
// (mw-gq6.784). The same rule as a flaky file's bug, whose title says so. A bug
// filed from a grist smoke carries its failing examples (SmokeExamplesField): a
// miss of 1 in 3 passes one send two times in three, so it is a flake bug too
// (mw-gq6.812).
func flakeBug(detail StoryDetail) bool {
	if len(detail.SmokeExamples) > 0 {
		return true
	}
	if flakeWords.MatchString(detail.Story.Title) || flakeWords.MatchString(detail.Description) {
		return true
	}
	return asksManyRuns(detail.Story.Title) || asksManyRuns(detail.Description) || asksManyRuns(detail.Acceptance)
}

// appendExample adds name to examples unless it is a placeholder (`<name>`): a
// bug's text that shows the shape of the command names no example by it.
func appendExample(examples []string, name string) []string {
	if strings.HasPrefix(name, "<") {
		return examples
	}
	return append(examples, name)
}

// gristEvalCheck reads the first `mw grist eval <app> <kind> --example <name>`
// in text: the app and the kind, then every example named. A line that reads a
// ref (--ref), which is no check of main, or names no example (a placeholder
// such as <name> names none), is none.
func gristEvalCheck(text string) (BugCheck, bool) {
	for _, line := range strings.Split(text, "\n") {
		before, rest, found := strings.Cut(line, "mw grist eval ")
		if !found {
			continue
		}
		if last := strings.Fields(before); len(last) > 0 && envAssignment.MatchString(strings.TrimLeft(last[len(last)-1], "`'\"(")) {
			continue
		}
		var positional, examples []string
		fields := strings.Fields(strings.NewReplacer("`", " ", "'", " ", `"`, " ").Replace(rest))
		ref := false
		for i := 0; i < len(fields); i++ {
			field := strings.TrimRight(fields[i], ".,;:)")
			switch {
			case field == "--example" && i+1 < len(fields):
				i++
				examples = appendExample(examples, strings.TrimRight(fields[i], ".,;:)"))
			case strings.HasPrefix(field, "--example="):
				examples = appendExample(examples, strings.TrimPrefix(field, "--example="))
			case field == "--ref" || strings.HasPrefix(field, "--ref="):
				ref = true
			case field == "--wait" && i+1 < len(fields):
				i++
			case strings.HasPrefix(field, "-"):
			case len(examples) == 0 && len(positional) < 2:
				positional = append(positional, field)
			}
		}
		if len(positional) == 2 && len(examples) > 0 && !ref {
			return BugCheck{App: positional[0], Kind: positional[1], Examples: examples}, true
		}
	}
	return BugCheck{}, false
}

// ErrNoGristKey is why a grist example was not sent: this host holds no grist
// test key.
var ErrNoGristKey = errors.New("no grist test key on this host")

// ExampleRechecker sends the examples of an app's grind of kind as they stand on
// the app's main. SpecRecheck.Passed is whether every example met its expect;
// an error is a send that could not be made, ErrNoGristKey among them.
type ExampleRechecker interface {
	RecheckExamples(ctx context.Context, app, kind string, examples []string) (SpecRecheck, error)
}

// GristExampleRecheck is the ExampleRechecker that runs mw grist eval <app> <kind>
// --example against the app's main through the backend, as the test key. It sends
// nothing from a host without the key.
type GristExampleRecheck struct {
	Smoke GristSmoke
	// HasKey says whether this host holds the grist test key; nil holds it.
	HasKey func() bool
	// Calm is the suite whose rule for a host far over its cores the recheck
	// follows (mw-gq6.1083): only its Load, Host, LoadPoll, LoadBound, LoadWait and
	// Out are read. A zero Calm reads no load, and an example is run once.
	Calm Suite
}

var _ ExampleRechecker = GristExampleRecheck{}

// RecheckExamples implements ExampleRechecker.
func (g GristExampleRecheck) RecheckExamples(ctx context.Context, app, kind string, examples []string) (SpecRecheck, error) {
	if g.HasKey != nil && !g.HasKey() {
		return SpecRecheck{}, ErrNoGristKey
	}
	_, commit, err := g.Smoke.open(ctx, "mw grist eval", app)
	if err != nil {
		return SpecRecheck{}, err
	}
	found, err := g.evalOnce(ctx, app, kind, examples, commit)
	if err != nil || found.Passed || g.Calm.Load == nil {
		return found, err
	}
	// A failure read while the host was far over its cores may be the host's
	// (mw-gq6.1083), as for a spec (mw-gq6.1070): wait for it to calm by the suite's
	// rule and send the examples once more, and the second result stands. A host
	// that never calms gives no answer, so the caller notes a skip and claims
	// nothing.
	busy, readErr := g.Calm.Load.Load(ctx)
	if readErr != nil || !busy.FarOver() {
		return found, nil
	}
	spec := found.Spec
	g.Calm.say("  retry   `%s` failed while %s was at load %.1f of %d cores: running it once more when it calms\n", spec, g.Calm.Host, busy.Load, busy.Cores)
	calm, _, _, gaveUp, err := g.Calm.calmed(ctx, "the re-run of "+spec)
	if err != nil {
		return SpecRecheck{}, fmt.Errorf("waiting for %s to calm: %w", g.Calm.Host, err)
	}
	if gaveUp {
		return SpecRecheck{}, gateBusy{fmt.Sprintf("not re-checked: %s stayed at load %.1f of %d", g.Calm.Host, calm.Load, calm.Cores)}
	}
	return g.evalOnce(ctx, app, kind, examples, commit)
}

// evalOnce sends the examples once, against main at commit, and says whether each
// met its expect. An error is a send that could not be made.
func (g GristExampleRecheck) evalOnce(ctx context.Context, app, kind string, examples []string, commit string) (SpecRecheck, error) {
	var out bytes.Buffer
	err := GristEvalExamples{Smoke: g.Smoke, Out: &out}.Run(ctx, app, kind, examples)
	found := SpecRecheck{
		Spec: BugCheck{App: app, Kind: kind, Examples: examples}.String(), Sha: commit,
		Tail: lastLines(out.String(), SpecRecheckTail),
	}
	switch {
	case err == nil:
		found.Passed = true
	case errors.Is(err, ErrGristEvalFailed):
		// Examples the mill could not be asked of ran nothing (mw-gq6.2368).
		var unasked gristEvalNotRun
		if errors.As(err, &unasked) {
			found.Void = "it ran no example: " + unasked.why
		}
	default:
		return SpecRecheck{}, err
	}
	return found, nil
}

// lastLines is the last n non-empty lines of text.
func lastLines(text string, n int) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
