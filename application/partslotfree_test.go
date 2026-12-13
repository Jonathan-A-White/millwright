package application_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// lampasDataCommand is the command the Mayor placed in the Laptop's
// [data_parts.lampas] (mw-gq6.1589), as the design mw-gq6.1995 quotes it.
const lampasDataCommand = `npm ci --no-audit --no-fund && npm run typecheck && TZ=UTC npx vitest run $(grep -rlE "lxx|msb-david|audio-timings" tests/unit)`

// mw-gq6.2002: a read-only listing in a $( ) does not make a part take the merge slot.
func TestPartNeedsSlotLetsAReadOnlyListingGoWithoutTheSlot(t *testing.T) {
	free := []string{
		lampasDataCommand,
		strings.Replace(lampasDataCommand, `$(grep -rlE "lxx|msb-david|audio-timings" tests/unit)`, "$(git ls-files tests/unit)", 1),
	}
	for _, command := range free {
		if application.PartNeedsSlot(application.GatePart{Command: command}) {
			t.Errorf("expected %q, a read-only listing, to take no merge slot", command)
		}
	}
	keep := []string{
		"npx vitest run $(ls)",
		"npx vitest run $(grep -rl lxx tests/unit | head -3)",
		`npx vitest run $(grep -rl "$(cat x)" tests)`,
		"npx vitest run $(grep -rl `cat x` tests)",
		"npx vitest run $(grep -rl lxx tests > /tmp/x)",
		"npx vitest run $(grep -rl lxx tests; rm -rf x)",
		"npx vitest run $(grep -rl lxx tests",
		"npx vitest run $(grep -rl lxx tests) ; rm -rf x",
		"make test $(grep -rl lxx tests)",
	}
	for _, command := range keep {
		if !application.PartNeedsSlot(application.GatePart{Command: command}) {
			t.Errorf("expected %q to keep the merge slot", command)
		}
	}
}

// dataSlotRig is a rig with a data scope whose command is the lampas one, run
// by the test and passing.
type dataSlotRig struct {
	mu  sync.Mutex
	ran []string
}

func (d *dataSlotRig) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "lint"}}
}

func (d *dataSlotRig) DataScope(string) (application.DataScope, bool) {
	return application.DataScope{Paths: []string{"data/lxx/**"}, Command: lampasDataCommand}, true
}

func (d *dataSlotRig) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ran = append(d.ran, command)
	return application.Checked{Command: command, Passed: true}, nil
}

func TestADataScopePartRunsAtOnceWhileALandingHoldsTheSlot(t *testing.T) {
	gate := &dataSlotRig{}
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	tracker.AddFormula("tdd-feature", application.FormulaStep{ID: "s-1", Title: "Run the full build, tests and vet"})
	poured, err := tracker.PourFormula(context.Background(), "tdd-feature", "mw-x.1", "One", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{application.MoleculeField: poured.RootID}); err != nil {
		t.Fatal(err)
	}
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())

	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	_, err = application.Check{
		Tracker: tracker, Landing: &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip},
		Checks: &scriptedChecks{passes: []bool{true}}, Changes: dataFilesChanged{"data/lxx/choices/1ch-06.tsv"},
		Slot: slots, Parts: gate, Records: &mapRecords{}, Part: 1, PartSlotWait: 150 * time.Millisecond,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatalf("expected the data part to run at once with a landing holding the slot, got %v", err)
	}
	if len(gate.ran) != 1 || gate.ran[0] != lampasDataCommand {
		t.Errorf("expected the data command to run, got %q", gate.ran)
	}
}

// mw-gq6.2003: PartSlotReason is empty exactly when PartNeedsSlot is false.
func TestPartSlotReasonIsEmptyExactlyWhenThePartNeedsNoSlot(t *testing.T) {
	var table []application.GatePart
	for _, command := range []string{
		lampasDataCommand,
		strings.Replace(lampasDataCommand, `$(grep -rlE "lxx|msb-david|audio-timings" tests/unit)`, "$(git ls-files tests/unit)", 1),
		"npx vitest run $(ls)",
		"npx vitest run $(grep -rl lxx tests/unit | head -3)",
		`npx vitest run $(grep -rl "$(cat x)" tests)`,
		"npx vitest run $(grep -rl `cat x` tests)",
		"npx vitest run $(grep -rl lxx tests > /tmp/x)",
		"npx vitest run $(grep -rl lxx tests; rm -rf x)",
		"npx vitest run $(grep -rl lxx tests",
		"npx vitest run $(grep -rl lxx tests) ; rm -rf x",
		"make test $(grep -rl lxx tests)",
		"", "   ", "npm ci && ", "npm ci; npm test", "npm run gate:shots", "git merge origin/main && npm test",
	} {
		table = append(table, application.GatePart{Name: "p", Command: command})
	}
	table = append(table, lampasParts().parts...)
	for _, part := range table {
		reason := application.PartSlotReason(part)
		if needs := application.PartNeedsSlot(part); needs != (reason != "") {
			t.Errorf("%q: PartNeedsSlot is %v but the reason is %q", part.Command, needs, reason)
		}
	}
}

func TestPartSlotReasonNamesThePieceThatDecidedIt(t *testing.T) {
	for command, want := range map[string]string{
		"npm run gate:shots":                    "npm run gate:shots",
		"npm ci && npm run gate:shots":          "npm run gate:shots",
		"TZ=UTC make test":                      "make test",
		"npm ci; npm test":                      "`;`",
		"npm run lint | tee x":                  "`|`",
		"npm test > /tmp/x":                     "`>`",
		"npx vitest run $(ls)":                  "`$(ls)`",
		"npx vitest run $(grep -rl x t) ; rm x": "`;`",
		"npx vitest run $(grep -rl x t":         "$(",
	} {
		reason := application.PartSlotReason(application.GatePart{Command: command})
		if !strings.Contains(reason, want) {
			t.Errorf("%q: expected the reason to name %s, got %q", command, want, reason)
		}
	}
}

// commandRig is a rig whose one part has the command given, run by the test and passing.
type commandRig struct{ command string }

func (r commandRig) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "unit", Command: r.command}}
}

func (r commandRig) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	return application.Checked{Command: command, Passed: true}, nil
}

// slotRigCheck is a check of part 1 of a story on a rig whose part has the
// command given, with a landing holding the rig's slot when held is set.
func slotRigCheck(t *testing.T, command string, held bool, keep time.Duration, out io.Writer) error {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
	if held {
		landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
		if err != nil {
			t.Fatal(err)
		}
		defer landing.Release(context.Background())
	}
	_, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
		Slot: slots, Parts: commandRig{command}, Records: &mapRecords{}, Part: 1, PartSlotWait: 50 * time.Millisecond,
		KeepPlace: keep, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir}, Out: out,
	}.Run(context.Background(), "mw-x.1")
	return err
}

func TestAPartThatTakesTheSlotSaysWhyBeforeItWaits(t *testing.T) {
	for command, want := range map[string]string{
		"npm run gate:shots":   "npm run gate:shots",
		"npm ci; npm test":     "`;`",
		"npx vitest run $(ls)": "$(ls)",
	} {
		var out strings.Builder
		if err := slotRigCheck(t, command, false, 0, &out); err != nil {
			t.Fatalf("%q: %v", command, err)
		}
		var note string
		for _, line := range strings.Split(out.String(), "\n") {
			if strings.HasPrefix(line, "  note    part 1 of 1 (unit) takes the merge slot of millwright: ") {
				note = line
			}
		}
		if note == "" {
			t.Errorf("%q: expected a note that the part takes the merge slot, got %q", command, out.String())
			continue
		}
		if !strings.Contains(note, want) || !strings.HasSuffix(note, "; a landing holds that slot alone through its tests") {
			t.Errorf("%q: expected the note to name %s and say a landing holds the slot, got %q", command, want, note)
		}
	}
	var out strings.Builder
	if err := slotRigCheck(t, lampasDataCommand, false, 0, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "takes the merge slot") {
		t.Errorf("expected no note from a part that takes no slot, got %q", out.String())
	}
}

func TestAPartHandedBackOnTheSlotNamesWhyItTookIt(t *testing.T) {
	for _, keep := range []time.Duration{0, 10 * time.Minute} {
		err := slotRigCheck(t, "npx vitest run $(ls)", true, keep, io.Discard)
		if err == nil {
			t.Fatalf("keep %s: expected the part not to run while a landing held the slot", keep)
		}
		said := err.Error()
		for _, want := range []string{"mw land on laptop, landing a batch of millwright", "the part takes the slot because", "`$(ls)`"} {
			if !strings.Contains(said, want) {
				t.Errorf("keep %s: expected the line to say %q, got %q", keep, want, said)
			}
		}
		if keep > 0 && !strings.Contains(said, "kept for 10 minutes") {
			t.Errorf("expected a place kept, got %q", said)
		}
		if keep == 0 && strings.Contains(said, "kept for") {
			t.Errorf("expected no place kept, got %q", said)
		}
	}
}
