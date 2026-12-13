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
