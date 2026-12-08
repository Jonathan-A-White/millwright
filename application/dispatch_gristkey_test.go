package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// aGristKeyFactory is a factory with two ready stories and room for one: .1 is
// the one under test, .2 names no grist check. host is the story's host.
func aGristKeyFactory(t *testing.T, hasKey bool) (application.Dispatch, *apptest.FakeTracker) {
	t.Helper()
	dispatch, tracker, _, _, _ := aFactory(t)
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "Checks its grist"})
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.2", Title: "Changes a heading"})
	dispatch.HasGristTestKey = func() bool { return hasKey }
	return dispatch, tracker
}

func passedFor(report application.DispatchReport, id string) *application.Passed {
	for i := range report.Passed {
		if report.Passed[i].StoryID == id {
			return &report.Passed[i]
		}
	}
	return nil
}

func TestDispatchOnAHostWithNoGristKeyPassesOverAStoryWhoseAcceptanceRunsGristEval(t *testing.T) {
	for _, command := range []string{"mw grist eval lampas", "mw grist smoke lampas --kind talk"} {
		dispatch, tracker := aGristKeyFactory(t, false)
		if err := tracker.SetAcceptance("mw-gq6.1", "1. `"+command+"` passes."); err != nil {
			t.Fatal(err)
		}
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("%s: dispatching: %v", command, err)
		}
		if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.2" {
			t.Fatalf("%s: started %v, want only mw-gq6.2", command, ids)
		}
		passed := passedFor(report, "mw-gq6.1")
		if passed == nil || passed.Gate != "no-grist-key" || !strings.Contains(passed.Why, "grist test key") {
			t.Fatalf("%s: passed %+v, want mw-gq6.1 passed over with gate no-grist-key", command, report.Passed)
		}
		if d, _ := tracker.ShowStory(context.Background(), "mw-gq6.1"); d.Assignee != "" || d.Status != "open" {
			t.Fatalf("%s: the story was claimed: status %q assignee %q", command, d.Status, d.Assignee)
		}
	}
}

func TestDispatchOnAHostWithNoGristKeyPassesOverAStoryWhoseDescriptionRunsGristSmokeOrNamesSmokeExamples(t *testing.T) {
	dispatch, tracker := aGristKeyFactory(t, false)
	if err := tracker.SetDescription("mw-gq6.1", "Run mw grist smoke lampas and read it."); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.2", map[string]string{application.SmokeExamplesField: "lampas/talk/one"}); err != nil {
		t.Fatal(err)
	}
	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if len(startedIDs(report)) != 0 {
		t.Fatalf("started %v, want nothing", startedIDs(report))
	}
	for _, id := range []string{"mw-gq6.1", "mw-gq6.2"} {
		if passed := passedFor(report, id); passed == nil || passed.Gate != "no-grist-key" {
			t.Errorf("%s: passed %+v, want gate no-grist-key", id, report.Passed)
		}
	}
}

func TestDispatchOnAHostWithTheGristKeyClaimsAStoryWhoseAcceptanceRunsGristEval(t *testing.T) {
	dispatch, tracker := aGristKeyFactory(t, true)
	if err := tracker.SetAcceptance("mw-gq6.1", "1. `mw grist eval lampas` passes."); err != nil {
		t.Fatal(err)
	}
	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatalf("dispatching: %v", err)
	}
	if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
		t.Fatalf("started %v, want mw-gq6.1", ids)
	}
	if passed := passedFor(report, "mw-gq6.1"); passed != nil {
		t.Fatalf("passed over %+v on a host with the key", passed)
	}
}

func TestDispatchGristKeyLeavesAStoryNamingNeitherToBothHosts(t *testing.T) {
	for _, hasKey := range []bool{false, true} {
		dispatch, _ := aGristKeyFactory(t, hasKey)
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("key %v: dispatching: %v", hasKey, err)
		}
		if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
			t.Fatalf("key %v: started %v, want mw-gq6.1", hasKey, ids)
		}
	}
}

func TestDispatchGristKeyHoldsAStoryPathedToThisHostToo(t *testing.T) {
	dispatch, tracker := aGristKeyFactory(t, false)
	if err := tracker.SetAcceptance("mw-gq6.1", "1. `mw grist eval lampas` passes."); err != nil {
		t.Fatal(err)
	}
	// The factory's epic names host vps, which is this host: not auto.
	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if passed := passedFor(report, "mw-gq6.1"); passed == nil || passed.Gate != "no-grist-key" {
		t.Fatalf("passed %+v, want the story pathed to this host passed over", report.Passed)
	}
}

func TestADispatchWithNoGristKeyReaderHoldsNothingBack(t *testing.T) {
	dispatch, tracker := aGristKeyFactory(t, false)
	dispatch.HasGristTestKey = nil
	if err := tracker.SetAcceptance("mw-gq6.1", "1. `mw grist eval lampas` passes."); err != nil {
		t.Fatal(err)
	}
	report, err := dispatch.Run(context.Background())
	if err != nil || len(startedIDs(report)) != 1 || startedIDs(report)[0] != "mw-gq6.1" {
		t.Fatalf("started %v, %v; want mw-gq6.1", startedIDs(report), err)
	}
}

func TestDispatchOnAHostWithNoGristKeyReadsTheFilesKeyForGrinds(t *testing.T) {
	for files, held := range map[string]bool{
		"grinds/word-list.json":                     true,
		"grinds/examples/x/y.json":                  true,
		"application/x.go,grinds/examples/*/*.json": true,
		"grinds/**":                  true,
		"grinds":                     true,
		"./grinds/word-list.json":    true,
		"application/x.go,docs/y.md": false,
		"docs/grinds/notes.md":       false,
		"grindstone/x.go":            false,
	} {
		dispatch, tracker := aGristKeyFactory(t, false)
		if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", map[string]string{"files": files}); err != nil {
			t.Fatal(err)
		}
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("files %q: dispatching: %v", files, err)
		}
		if passed := passedFor(report, "mw-gq6.1"); (passed != nil && passed.Gate == "no-grist-key") != held {
			t.Errorf("files %q: passed %+v, want held = %v", files, passed, held)
		}
	}
}

func TestDispatchGristKeyHoldsAStoryWhoseFilesKeyNamesGrindsOnAHostWithNoKey(t *testing.T) {
	for _, hasKey := range []bool{false, true} {
		dispatch, tracker := aGristKeyFactory(t, hasKey)
		if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", map[string]string{"files": "grinds/examples/word-list/x.json"}); err != nil {
			t.Fatal(err)
		}
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("key %v: dispatching: %v", hasKey, err)
		}
		passed := passedFor(report, "mw-gq6.1")
		if hasKey {
			if passed != nil {
				t.Fatalf("passed over %+v on a host with the key", passed)
			}
			continue
		}
		if passed == nil || passed.Gate != "no-grist-key" || !strings.Contains(passed.Why, "files key") {
			t.Fatalf("passed %+v, want mw-gq6.1 passed over with gate no-grist-key naming the files key", report.Passed)
		}
	}
}

// A story that asks for its grist evals in other words than the literal command
// still needs the key, whatever its files key names (mw-gq6.1658).
func TestDispatchOnAHostWithNoGristKeyReadsTheAcceptanceForGristEvalsInOtherWords(t *testing.T) {
	for acceptance, held := range map[string]bool{
		"1. The grist evals for the hands-free sermon pass live.":     true,
		"1. Every grind eval of the talk kind passes.":                true,
		"1. The evals of the grist examples all pass.":                true,
		"1. Run the grinds' evals against the live mill.":             true,
		"1. The grist eval for lampas passes.":                        true,
		"1. The tutor links render.":                                  false,
		"1. The grind is evaluated by hand, no mill.":                 false,
		"1. The grist word list is sorted. 2. Evals of the parser.":   false,
		"1. A grist smoke of nothing; the retrieval of a grindstone.": false,
	} {
		dispatch, tracker := aGristKeyFactory(t, false)
		if err := tracker.SetAcceptance("mw-gq6.1", acceptance); err != nil {
			t.Fatal(err)
		}
		if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", map[string]string{"files": "src/TutorLinks.tsx"}); err != nil {
			t.Fatal(err)
		}
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("%q: dispatching: %v", acceptance, err)
		}
		passed := passedFor(report, "mw-gq6.1")
		if got := passed != nil && passed.Gate == "no-grist-key"; got != held {
			t.Errorf("%q: passed %+v, want held = %v", acceptance, passed, held)
		}
	}
}

// A story whose acceptance names a grinds/ path needs the key whatever its files
// key names and whether or not it says eval; a description that only quotes
// grinds/ does not pin the story (mw-gq6.1913).
func TestDispatchOnAHostWithNoGristKeyReadsTheAcceptanceForAGrindsPath(t *testing.T) {
	const acceptance = "4. grinds/examples/word-list is added and reads well."
	for _, hasKey := range []bool{false, true} {
		dispatch, tracker := aGristKeyFactory(t, hasKey)
		if err := tracker.SetAcceptance("mw-gq6.1", acceptance); err != nil {
			t.Fatal(err)
		}
		if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", map[string]string{"files": "src/WordList.tsx"}); err != nil {
			t.Fatal(err)
		}
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("key %v: dispatching: %v", hasKey, err)
		}
		passed := passedFor(report, "mw-gq6.1")
		if got := passed != nil && passed.Gate == "no-grist-key"; got == hasKey {
			t.Errorf("key %v: passed %+v, want held = %v", hasKey, passed, !hasKey)
		}
		if hasKey {
			if ids := startedIDs(report); len(ids) != 1 || ids[0] != "mw-gq6.1" {
				t.Errorf("key %v: started %v, want mw-gq6.1", hasKey, ids)
			}
		}
	}
}

func TestDispatchOnAHostWithNoGristKeyLeavesAStoryWhoseDescriptionAloneNamesGrinds(t *testing.T) {
	dispatch, tracker := aGristKeyFactory(t, false)
	if err := tracker.SetDescription("mw-gq6.1", "The gate reads grinds/examples/word-list in prose."); err != nil {
		t.Fatal(err)
	}
	if err := tracker.SetAcceptance("mw-gq6.1", "1. The gate's table names it."); err != nil {
		t.Fatal(err)
	}
	report, err := dispatch.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if passed := passedFor(report, "mw-gq6.1"); passed != nil {
		t.Errorf("passed %+v, want mw-gq6.1 not passed over", passed)
	}
}
