package application_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// A batch's gate of a rig that names a [related_tests] line runs the line, and
// not the rig's [test_parts] (mw-svhwiaj.2). The parts took the line's place
// (mw-gq6.1275) so that other gates could go between them; a batch has kept the
// lock across its parts since mw-gq6.1450, so nobody does, and every Lampas
// landing ran the whole suite.

// aSixPartBatch is batch 600 of lampas over a git checkout whose HEAD changed
// src/changed.ts since origin/main, or only deleted a file, on a host that names
// the rig's gate as six parts and, when line is set, as a related-tests line. The
// parts and the line each note what ran in the file it returns.
func aSixPartBatch(t *testing.T, line, onlyDeletes bool) (gate application.Checked, report *application.BatchReport, ran string, log string, lock *aWatchedGateLock) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := gittest.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name string) {
		t.Helper()
		mustDo(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		mustDo(t, os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644))
	}
	git("init", "-q")
	write("src/kept.ts")
	write("src/old.ts")
	git("add", ".")
	git("commit", "-qm", "base")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	if onlyDeletes {
		git("rm", "-q", "src/old.ts")
	} else {
		write("src/changed.ts")
		git("add", ".")
	}
	git("commit", "-qm", "the batch")

	noted := filepath.Join(t.TempDir(), "ran")
	var parts []application.GatePart
	for i := 1; i <= 6; i++ {
		parts = append(parts, application.GatePart{Name: fmt.Sprintf("part %d", i), Command: fmt.Sprintf("echo part-%d >> %s", i, noted)})
	}
	opts := []rig.CheckOption{
		rig.WithCommand("echo whole >> " + noted),
		rig.WithParts(map[string][]application.GatePart{"lampas": parts}),
	}
	if line {
		opts = append(opts, rig.WithRelatedCommands(map[string]string{"lampas": "echo related {files} >> " + noted}))
	}
	checks := rig.NewChecks(opts...)

	clock := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	lock = &aWatchedGateLock{clock: &clock}
	var out strings.Builder
	land := application.BatchLand{Next: application.Next{
		Tracker: apptest.NewFakeTracker(), Vault: newFakeVault(), Checks: checks, GateParts: checks,
		RelatedChecks: checks, GateLock: lock, Now: func() time.Time { return clock },
		Host: "laptop", Seat: "builder", Out: &out, Err: io.Discard,
	}}
	report = &application.BatchReport{Rig: "lampas", Number: 600, Target: "main", Base: "origin/main",
		Merged: []application.BatchStory{{ID: "mw-x.1"}}}
	gate, err, _ := land.GateTheBatchRun(context.Background(), dir, report)
	if err != nil {
		t.Fatalf("the batch's gate: %v\n%s", err, out.String())
	}
	data, err := os.ReadFile(noted)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return gate, report, string(data), out.String(), lock
}

// gateKindWritten is the gate_kind of the line the batch leaves in
// metrics/factory.jsonl.
func gateKindWritten(t *testing.T, report application.BatchReport) string {
	t.Helper()
	line, err := json.Marshal(report.Metric(time.Date(2026, 12, 23, 16, 0, 0, 0, time.UTC)))
	mustDo(t, err)
	var fields map[string]any
	mustDo(t, json.Unmarshal(line, &fields))
	kind, _ := fields["gate_kind"].(string)
	return kind
}

const sixPartsRan = "part-1\npart-2\npart-3\npart-4\npart-5\npart-6\n"

func TestABatchOfARigWithARelatedTestsLineRunsTheLineOnceAndNoneOfItsParts(t *testing.T) {
	gate, report, ran, log, _ := aSixPartBatch(t, true, false)

	if !gate.Passed {
		t.Fatalf("expected the batch's gate to pass, got %+v\n%s", gate, log)
	}
	if ran != "related src/changed.ts\n" {
		t.Fatalf("expected the related-tests line run once on the batch's changed file and none of the six parts, ran:\n%s\n%s", ran, log)
	}
	if first, _, _ := strings.Cut(report.GateLog, "\n"); !strings.HasPrefix(first, "$ echo related ") || !strings.Contains(first, "src/changed.ts") {
		t.Errorf("expected gate.log's first line to name the command that ran, got %q", first)
	}
	if kind := gateKindWritten(t, *report); kind != "related" {
		t.Errorf("expected the batch's line to carry gate_kind related, got %q", kind)
	}
}

func TestABatchOfARigWithNoRelatedTestsLineRunsItsPartsInOrderKeepingTheLock(t *testing.T) {
	gate, report, ran, log, lock := aSixPartBatch(t, false, false)

	if !gate.Passed || ran != sixPartsRan {
		t.Fatalf("expected the six parts run in order, got %+v, ran:\n%s\n%s", gate, ran, log)
	}
	if lock.taken != 1 || !strings.Contains(log, "keeps laptop's gate lock across its 6 parts") {
		t.Errorf("expected the lock taken once and kept across the six parts, it was taken %d times\n%s", lock.taken, log)
	}
	if kind := gateKindWritten(t, *report); kind != "whole" {
		t.Errorf("expected the batch's line to carry gate_kind whole, got %q", kind)
	}
}

func TestABatchThatOnlyDeletedFilesRunsTheWholeGate(t *testing.T) {
	gate, report, ran, log, _ := aSixPartBatch(t, true, true)

	if !gate.Passed || ran != sixPartsRan {
		t.Fatalf("expected the whole gate, its six parts, and no related run, got %+v, ran:\n%s\n%s", gate, ran, log)
	}
	if kind := gateKindWritten(t, *report); kind != "whole" {
		t.Errorf("expected the batch's line to carry gate_kind whole, got %q", kind)
	}
}

// A single story's close-out gate is as it was: a related-tests line beside the
// rig's parts does not take their place, and it takes turns between them.
func TestAStorysCloseOutOfARigWithARelatedTestsLineStillTakesTurnsBetweenItsParts(t *testing.T) {
	clock := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	lock := &aWatchedGateLock{clock: &clock, wait: time.Minute}
	parts := &elevenParts{clock: &clock, part: time.Minute, lock: lock}
	related := &aRelatedLine{}
	var out lockedBuffer
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("lp-1", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("lp-1", domain.Story{ID: "lp-1.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["lp-1.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	_, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: parts, GateParts: parts, RelatedChecks: related, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(), GateLock: lock,
		Now: func() time.Time { return clock }, Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"lampas": t.TempDir()},
		Out:  writerOf(&out), Err: writerOf(&out),
	}.Run(context.Background(), "lp-1.1")
	log := out.String()
	if err != nil || len(parts.ran) != 11 || len(related.spans) != 0 {
		t.Fatalf("expected the story's gate to pass by its 11 parts and no related run, got %d parts, %d related runs and %v\n%s", len(parts.ran), len(related.spans), err, log)
	}
	if !strings.Contains(log, "takes it again behind whoever waits for it") {
		t.Errorf("expected the story's gate to take turns between its parts\n%s", log)
	}
}

// aRedOnceRig is a rig of six parts whose first run of the gate is red: the
// related-tests line's when it names one, else its first part's.
type aRedOnceRig struct {
	line    bool
	related []application.RelatedSpan
	parts   []string
	whole   int
}

func (r *aRedOnceRig) Run(context.Context, string, string) (application.Checked, error) {
	r.whole++
	return application.Checked{Command: "npm test", Passed: true}, nil
}

func (r *aRedOnceRig) Parts(string) []application.GatePart {
	var parts []application.GatePart
	for i := 1; i <= 6; i++ {
		parts = append(parts, application.GatePart{Name: fmt.Sprintf("part %d", i), Command: fmt.Sprintf("npm run part-%d", i)})
	}
	return parts
}

func (r *aRedOnceRig) RunLine(_ context.Context, _, _, command string) (application.Checked, error) {
	r.parts = append(r.parts, command)
	return application.Checked{Command: command, Passed: len(r.parts) > 1}, nil
}

func (r *aRedOnceRig) RunRelated(_ context.Context, _, _ string, span application.RelatedSpan) (application.RelatedRun, error) {
	if !r.line {
		return application.RelatedRun{}, nil
	}
	r.related = append(r.related, span)
	return application.RelatedRun{Checked: application.Checked{Command: "npm run test:reached", Passed: len(r.related) > 1}, Ran: true}, nil
}

func TestARedRelatedRunStartsTheBatchsFixerAsARedPartDoesAndTheLineRunsAgainAfterIt(t *testing.T) {
	for _, c := range []struct {
		name           string
		line           bool
		related, parts int
		failed, kind   string
	}{
		{name: "a red related run", line: true, related: 2, failed: "`npm run test:reached`", kind: "related"},
		{name: "a red part", parts: 7, failed: "`npm run part-1`", kind: "whole"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := aBatchOf(t, 2)
			aQueuedInTheTracker(t, a)
			// The fixer's batch holds every branch, so that it lands.
			a.land.Next.Landing = &aFixerMergingLanding{aBranchConflictLanding: a.landing, started: func() bool { return len(a.runner.Started()) > 0 }}
			checks := &aRedOnceRig{line: c.line}
			clock := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
			a.land.Next.Checks, a.land.Next.GateParts, a.land.Next.RelatedChecks = checks, checks, checks
			a.land.Next.GateLock = &aWatchedGateLock{clock: &clock}

			a.run(t)

			r := a.report
			if !r.Landed || r.Fixer == nil || !r.Fixer.Started || len(a.runner.Started()) != 1 {
				t.Fatalf("expected the red batch given its one fixer and landed, got landed %v, held %q, fixer %+v", r.Landed, r.Held, r.Fixer)
			}
			if !strings.Contains(r.Fixer.Why, c.failed) {
				t.Errorf("expected the fixer told %s failed, got %q", c.failed, r.Fixer.Why)
			}
			if len(checks.related) != c.related || len(checks.parts) != c.parts || checks.whole != 0 || r.GateRuns != 2 {
				t.Errorf("expected %d related runs and %d parts over 2 runs of the gate, got %d, %d, %d whole runs and %d runs",
					c.related, c.parts, len(checks.related), len(checks.parts), checks.whole, r.GateRuns)
			}
			if kind := gateKindWritten(t, *r); kind != c.kind {
				t.Errorf("expected the batch's line to carry gate_kind %s, got %q", c.kind, kind)
			}
		})
	}
}

// A check that finds a batch holding the lock does not say the batch keeps it
// across its parts when the batch runs the related-tests line in their place.
func TestACheckBehindABatchOfARigWithARelatedTestsLineSaysNothingOfItsParts(t *testing.T) {
	six := map[string][]application.GatePart{"lampas": (&aRedOnceRig{}).Parts("lampas")}
	said := func(opts ...rig.CheckOption) string {
		k := application.Check{Host: "laptop", Parts: rig.NewChecks(append(opts, rig.WithParts(six))...)}
		return k.HeldLineSaid("batch 600 of lampas")
	}
	if got := said(); !strings.Contains(got, "keeps the lock across its 6 parts") {
		t.Errorf("expected a batch of a rig with parts and no line said to keep the lock across them, got %q", got)
	}
	got := said(rig.WithRelatedCommands(map[string]string{"lampas": "npm run test:reached -- {files}"}))
	if strings.Contains(got, "parts") || !strings.Contains(got, "a batch goes ahead of single stories") {
		t.Errorf("expected nothing said of parts the batch does not run, got %q", got)
	}
}
