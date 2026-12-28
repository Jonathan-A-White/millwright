package application_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A run that fails in the worktree and passes with the target merged in leaves no
// other trace of why it failed, so what it printed is kept in the story's run as
// any failed run's is, and the note names the file (mw-gq6.2352).
func TestAFailedRunFollowedByOneOnTheMergeKeepsItsOutput(t *testing.T) {
	const flake = "--- FAIL: TestFlake (2.70s)\n    flake_test.go:12: the clock had moved on\nFAIL\n"
	name := application.CheckFailedLogFileName(1, 1)

	wantKept := func(t *testing.T, kept, notes string) {
		t.Helper()
		if !strings.Contains(kept, "flake_test.go:12: the clock had moved on") {
			t.Errorf("expected %s to keep what the failed run printed, got %q", name, kept)
		}
		var note string
		for _, line := range strings.Split(notes, "\n") {
			if strings.Contains(line, "the rig's tests failed in the worktree") {
				note = line
			}
		}
		if !strings.Contains(note, "mw-x.1/"+name) {
			t.Errorf("expected the note to name %s, got %q in:\n%s", name, note, notes)
		}
	}
	wantNothing := func(t *testing.T, kept, notes string) {
		t.Helper()
		if kept != "" {
			t.Errorf("expected nothing kept of a run that passed, got %q", kept)
		}
		if strings.Contains(notes, "failed in the worktree") || strings.Contains(notes, name) {
			t.Errorf("expected nothing said of a run that passed, got:\n%s", notes)
		}
	}

	batchRules := func() *apptest.FakeEpicRules {
		rules := apptest.NewFakeEpicRules()
		rules.Require("millwright", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingBatch}})
		return rules
	}

	for _, rig := range []struct {
		name  string
		batch bool
	}{{"lands in batches", true}, {"lands each", false}} {
		for _, run := range []struct {
			name   string
			passes []bool
			want   func(*testing.T, string, string)
		}{
			{"the first run fails", []bool{false, true}, wantKept},
			{"the first run passes", []bool{true}, wantNothing},
		} {
			t.Run("mw next, "+rig.name+", "+run.name, func(t *testing.T) {
				gate := &aGateLoadedAsItFails{passes: run.passes}
				gate.output = flake
				var vault *fakeVault
				got := aMergedResultClosedOut(t, &aHostLoadedByTheMergedGate{}, nil, nil, io.Discard, func(n *application.Next) {
					gate.load = 2
					n.Checks, n.Load, n.LoadWait = gate, gate, gate.wait
					n.Landing.(*aLandingAt).BehindCount = 1 // the target has moved
					if rig.batch {
						n.Rules = batchRules()
					}
					vault = n.Vault.(*fakeVault)
				})

				run.want(t, vault.written["mw-x.1/"+name], got.notes())
			})

			t.Run("mw check, "+rig.name+", "+run.name, func(t *testing.T) {
				gate := &aGateLoadedAsItFails{passes: run.passes}
				gate.load, gate.output = 2, flake
				records := &mapRecords{}
				logs := loggedRecords{records}
				check := application.Check{
					Tracker: aStoryOnTheLaptop(), Checks: gate, Load: gate, LoadWait: gate.wait,
					Landing: &fakeRetryLanding{AheadCount: 1, BehindCount: 1}, Slot: aSlot{},
					Records: records, Logs: logs, KeepFirstRuns: true,
					Host: "laptop", Remote: "origin",
					Rigs: map[string]string{"millwright": t.TempDir()},
					Out:  io.Discard,
				}
				if rig.batch {
					check.Rules = batchRules()
				}

				report, _ := check.Run(context.Background(), "mw-x.1")

				kept, _ := logs.ReadRunFile(context.Background(), "mw-x.1", name)
				run.want(t, kept, strings.Join(report.Notes, "\n"))
			})
		}
	}
}
