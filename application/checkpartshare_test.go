package application_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// heldParts is a rig's gate in two parts whose commands are run by the test: each
// run says it has started, then stays until the test lets the parts go.
type heldParts struct {
	mu      sync.Mutex
	started chan string
	release chan struct{}
	ran     []string
	// lag is how long a part takes to start once asked, as a loaded host makes it.
	lag time.Duration
}

func newHeldParts() *heldParts {
	return &heldParts{started: make(chan string, 8), release: make(chan struct{})}
}

func (h *heldParts) Parts(string) []application.GatePart {
	return []application.GatePart{{Name: "lint", Command: "lint"}, {Name: "unit", Command: "unit"}}
}

func (h *heldParts) RunLine(_ context.Context, _, dir, command string) (application.Checked, error) {
	h.mu.Lock()
	h.ran = append(h.ran, filepath.Base(dir)+" "+command)
	h.mu.Unlock()
	time.Sleep(h.lag)
	h.started <- filepath.Base(dir)
	<-h.release
	return application.Checked{Command: command, Passed: true}, nil
}

type mapRecords struct {
	mu    sync.Mutex
	files map[string]string
}

func (m *mapRecords) PutRunFile(_ context.Context, story, name, contents string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files == nil {
		m.files = map[string]string{}
	}
	m.files[story+"/"+name] = contents
	return name, nil
}

func (m *mapRecords) ReadRunFile(_ context.Context, story, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if text, ok := m.files[story+"/"+name]; ok {
		return text, nil
	}
	return "", os.ErrNotExist
}

// twoStoriesOnOneRig is a rig with two stories being checked and the real merge
// slot of a rig checkout under a temporary directory.
func twoStoriesOnOneRig(t *testing.T, parts *heldParts, wait time.Duration) (func(id string, part int) error, *rig.Slots, string) {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.2", Title: "Two"})
	rigDir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(rigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slots := rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond))
	records := &mapRecords{}
	check := func(id string, part int) error {
		_, err := application.Check{
			Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
			Slot: slots, Parts: parts, Records: records, Part: part, PartSlotWait: wait,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": rigDir},
			Out:  io.Discard,
		}.Run(context.Background(), id)
		return err
	}
	return check, slots, rigDir
}

func TestPartsOfTwoStoriesRunAtTheSameTimeAndALandingWaitsForThemAndTheyForIt(t *testing.T) {
	parts := newHeldParts()
	check, slots, rigDir := twoStoriesOnOneRig(t, parts, time.Minute)

	done := make(chan error, 2)
	for _, id := range []string{"mw-x.1", "mw-x.2"} {
		go func() { done <- check(id, 1) }()
	}
	// Both parts are running at once: neither has finished, and both started.
	for range 2 {
		select {
		case <-parts.started:
		case <-time.After(hangGuard):
			t.Fatal("expected the parts of both stories to run at the same time, the second never started")
		}
	}

	// A landing needs the slot alone, so it waits for both running parts.
	waiting, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if landing, err := slots.Take(waiting, rigDir, "mw land on laptop, landing a batch of millwright"); err == nil {
		landing.Release(context.Background())
		t.Fatal("expected a landing to wait while two parts were running")
	} else if !strings.Contains(err.Error(), "checking mw-x.") {
		t.Errorf("expected the landing to be told which checks it waits for, got %v", err)
	}

	close(parts.release)
	for range 2 {
		if err := <-done; err != nil {
			t.Errorf("expected the part to pass, got %v", err)
		}
	}

	// With the checks done the landing has the slot. (A part waiting for a
	// landing is the next test.)
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatalf("expected the landing to get the slot once the parts were done: %v", err)
	}
	landing.Release(context.Background())
}

func TestAPartThatCannotGetTheSlotInItsWaitEndsWithOneLineNamingTheHolderAndTheNextCommand(t *testing.T) {
	parts := newHeldParts()
	check, slots, rigDir := twoStoriesOnOneRig(t, parts, 150*time.Millisecond)

	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatalf("taking the slot as a landing: %v", err)
	}
	defer landing.Release(context.Background())

	started := time.Now()
	err = check("mw-x.1", 2)
	if err == nil {
		t.Fatal("expected the part not to run while a landing held the slot")
	}
	if time.Since(started) > hangGuard {
		t.Errorf("expected the part to give up at its wait, it took %s", time.Since(started))
	}
	said := err.Error()
	for _, want := range []string{"part 2 of 2 (unit)", "did not start", "mw land on laptop, landing a batch of millwright", "since ", "nothing was run", "`mw check mw-x.1 --part 2`"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the line to say %q, got %q", want, said)
		}
	}
	if strings.Contains(said, "\n") {
		t.Errorf("expected one line, got %q", said)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// The line is the whole answer; callers need not see a bare timeout.
		t.Logf("the line wraps the deadline: %v", err)
	}
	select {
	case <-parts.started:
		t.Error("expected no part to have run")
	default:
	}
}

// headedLanding is a landing whose story branch has a tip.
type headedLanding struct {
	*fakeRetryLanding
	head string
}

func (h *headedLanding) RefHead(context.Context, string, string) (string, error) { return h.head, nil }

// A story whose formula is left with steps open names, in the refusal mw next
// mails the Mayor, each part of the rig's split gate that has not been run at
// the tip and the command that runs it (mw-6zgnz5y).
func TestOpenStepsOfAStoryWithAnUnrunSplitGateNameTheUnrunPartsAndTheCommand(t *testing.T) {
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
	records := &mapRecords{}
	// Part 1 passed at the tip; part 2 was never run.
	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	landing := &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip}
	if _, err := records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1), "tip "+tip+"\npassed\nok\n"); err != nil {
		t.Fatal(err)
	}

	report, _ := application.Check{
		Tracker: tracker, Landing: landing, Checks: &scriptedChecks{passes: []bool{true}},
		Parts: newHeldParts(), Records: records,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")

	var open *application.Refusal
	for i := range report.Refusals {
		if report.Refusals[i].Reason == application.ReasonOpenSteps {
			open = &report.Refusals[i]
		}
	}
	if open == nil {
		t.Fatalf("expected an open-steps refusal, got %+v", report.Refusals)
	}
	if !strings.Contains(open.Said, "part 2 (unit) has not been run") || !strings.Contains(open.Said, "mw check mw-x.1 --part 2") {
		t.Errorf("expected the refusal to name the unrun part and the command, got:\n%s", open.Said)
	}
	if strings.Contains(open.Said, "part 1 (lint)") {
		t.Errorf("expected the part that passed not to be named, got:\n%s", open.Said)
	}
}

// namedParts is a rig's gate in the parts a test names, run as heldParts' are.
type namedParts struct {
	*heldParts
	parts []application.GatePart
}

func (n *namedParts) Parts(string) []application.GatePart { return n.parts }

// checkWith is twoStoriesOnOneRig's check, for a rig whose parts the test names
// and whose records the test reads.
func checkWith(t *testing.T, parts *namedParts, wait time.Duration) (func(id string, part int) error, *rig.Slots, string, *mapRecords) {
	t.Helper()
	_, slots, rigDir := twoStoriesOnOneRig(t, parts.heldParts, wait)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	records := &mapRecords{}
	check := func(id string, part int) error {
		_, err := application.Check{
			Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
			Slot: slots, Parts: parts, Records: records, Part: part, PartSlotWait: wait,
			Host: "laptop", Remote: "origin",
			Rigs: map[string]string{"millwright": rigDir},
			Out:  io.Discard,
		}.Run(context.Background(), id)
		return err
	}
	return check, slots, rigDir, records
}

// The lampas gate as the home's config names it: every part but the shots runs
// a tool in the story's worktree at the branch's tip and never touches the
// merge target.
func lampasParts() *namedParts {
	return &namedParts{heldParts: newHeldParts(), parts: []application.GatePart{
		{Name: "install", Command: "npm ci --no-audit --no-fund"},
		{Name: "vitest 1/6", Command: "TZ=UTC npx vitest run --shard 1/6"},
		{Name: "typecheck", Command: "npm run typecheck"},
		{Name: "lint", Command: "npm run lint"},
		{Name: "build", Command: "npm run build"},
		{Name: "server", Command: "cd server && go build ./... && go test ./..."},
		{Name: "shots", Command: "npm run gate:shots"},
		{Name: "deploy", Command: "git merge origin/main && npm test"},
	}}
}

func TestAPartThatOnlyRunsToolsInTheWorktreeTakesNoMergeSlotAndRunsWhileALandingHoldsIt(t *testing.T) {
	parts := lampasParts()
	close(parts.release)
	parts.lag = 150 * time.Millisecond // a host loaded past the cores starts a part this late
	// A part that wrongly waited for the slot would give up at this wait with the
	// merge slot error below: that is the test of "at once", not a wall-clock bound.
	check, slots, rigDir, _ := checkWith(t, parts, 10*time.Second)
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())

	for n := 1; n <= 6; n++ {
		if err := check("mw-x.1", n); err != nil {
			t.Errorf("expected part %d (%s) to run at once with a landing holding the slot, got %v", n, parts.parts[n-1].Name, err)
		}
	}
}

func TestAPartThatCouldTouchTheMergeTargetStillWaitsForALandingsSlot(t *testing.T) {
	for _, n := range []int{7, 8} {
		parts := lampasParts()
		close(parts.release)
		check, slots, rigDir, _ := checkWith(t, parts, 100*time.Millisecond)
		landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
		if err != nil {
			t.Fatal(err)
		}
		err = check("mw-x.1", n)
		landing.Release(context.Background())
		if err == nil || !strings.Contains(err.Error(), "merge slot") {
			t.Errorf("expected part %d (%s) to wait on the landing's slot, got %v", n, parts.parts[n-1].Name, err)
		}
	}
}

func TestPartNeedsSlotListsTheLampasGateAsNeedingItForNoPartButTheShots(t *testing.T) {
	needs := map[string]bool{}
	for _, part := range lampasParts().parts {
		needs[part.Name] = application.PartNeedsSlot(part)
	}
	want := map[string]bool{"install": false, "vitest 1/6": false, "typecheck": false, "lint": false, "build": false, "server": false, "shots": true, "deploy": true}
	for name, wanted := range want {
		if needs[name] != wanted {
			t.Errorf("part %s: want needs-slot %v, got %v", name, wanted, needs[name])
		}
	}
	for _, command := range []string{"npm run lint:fix", "npm run lint | tee x", "npm ci; rm -rf x", "npm test > /tmp/x", "TZ=UTC npx vitest $(ls)", "make test"} {
		if !application.PartNeedsSlot(application.GatePart{Command: command}) {
			t.Errorf("expected %q, a command this rule does not know to leave the target alone, to keep the slot", command)
		}
	}
}

func TestAPartWaitsAboutAsLongAsAForegroundCallAllowsAndEndsInWords(t *testing.T) {
	if application.CheckPartSlotWait != 9*time.Minute {
		t.Errorf("expected a part to wait 9 minutes for the slot, got %s", application.CheckPartSlotWait)
	}
	if application.CheckPartSlotWait >= 590*time.Second {
		t.Errorf("expected the wait to end before a Builder's 590 second foreground call does, got %s", application.CheckPartSlotWait)
	}
}

func TestAPartHandedBackTwiceOnTheSlotInOneAttemptIsOneWaitToldTheSameWayBothTimes(t *testing.T) {
	parts := lampasParts()
	close(parts.release)
	check, slots, rigDir, records := checkWith(t, parts, 60*time.Millisecond)
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())

	first := check("mw-x.1", 7)
	second := check("mw-x.1", 7)
	for i, err := range []error{first, second} {
		if err == nil {
			t.Fatalf("hand-back %d: expected the part not to run while a landing held the slot", i+1)
		}
		for _, want := range []string{"`mw check mw-x.1 --part 7`", "the same part", "not a failure of the part"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("hand-back %d: expected %q, got %q", i+1, want, err)
			}
		}
	}
	if !strings.Contains(second.Error(), "again") || !strings.Contains(second.Error(), "counted once") {
		t.Errorf("expected the repeat to say it counts once, got %q", second)
	}
	// One record of the wait for the part of the attempt, however often it was told.
	var held []string
	for name := range records.files {
		if strings.Contains(name, "part-7") {
			held = append(held, name)
		}
	}
	if len(held) != 1 {
		t.Errorf("expected one record of part 7's waits in the attempt, got %v", held)
	}
}

func TestAnOpenStepsRefusalNamesAPartThatWaitedOnTheSlotAsHeldNotFailed(t *testing.T) {
	parts := lampasParts()
	close(parts.release)
	check, slots, rigDir, records := checkWith(t, parts, 60*time.Millisecond)
	landing, err := slots.Take(context.Background(), rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	defer landing.Release(context.Background())
	_ = check("mw-x.1", 7)

	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	gate, _ := application.RecordedGateForTest(records, "mw-x.1", 1, parts.parts, tip).Run(context.Background(), "", "")
	if gate.Passed {
		t.Fatal("expected the gate not to pass with its parts unrun")
	}
	var waited, others []string
	for _, line := range strings.Split(gate.Output, "\n") {
		if strings.HasPrefix(line, "part 7 (shots)") {
			waited = append(waited, line)
		} else if strings.Contains(line, "waited on the merge slot") {
			others = append(others, line)
		}
	}
	if len(waited) != 1 {
		t.Fatalf("expected one line for part 7, got:\n%s", gate.Output)
	}
	for _, want := range []string{"has not been run at this commit", "waited on the merge slot", "mw land on laptop", "not a failure", "mw check mw-x.1 --part 7"} {
		if !strings.Contains(waited[0], want) {
			t.Errorf("expected the unrun part to say %q, got %q", want, waited[0])
		}
	}
	if len(others) != 0 {
		t.Errorf("expected only the part that waited to say so, got %q", others)
	}
}

// A part that cannot get the slot in its nine minutes keeps its place in the queue
// too, and its line says to run the same command again (mw-gq6.939).
func TestAPartThatCannotGetTheSlotKeepsItsPlaceAndSaysToRunItAgain(t *testing.T) {
	parts := newHeldParts()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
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

	_, err = application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
		Slot: slots, Parts: parts, Records: &mapRecords{}, Part: 2, PartSlotWait: 150 * time.Millisecond,
		KeepPlace: 10 * time.Minute, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir}, Out: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err == nil {
		t.Fatal("expected the part not to run while a landing held the slot")
	}
	for _, want := range []string{"part 2 of 2 (unit) did not start", "the merge slot of millwright is still held by mw land on laptop", "your place 1 of 1 in the queue is kept for 10 minutes", "run the same command again to go on waiting"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the line to say %q, got %q", want, err.Error())
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("expected one line, got %q", err.Error())
	}
}

// openStepsSaidOfPartTwo is the open-steps refusal of a story whose part 1 passed
// at the tip and whose part 2's record is the text given (no record when empty).
func openStepsSaidOfPartTwo(t *testing.T, record string) string {
	t.Helper()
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
	records := &mapRecords{}
	tip := "abc1234abc1234abc1234abc1234abc1234abc12"
	landing := &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1}, head: tip}
	if _, err := records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 1), "tip "+tip+"\npassed\nok\n"); err != nil {
		t.Fatal(err)
	}
	if record != "" {
		if _, err := records.PutRunFile(context.Background(), "mw-x.1", application.CheckPartFileName(1, 2), strings.ReplaceAll(record, "<tip>", tip)); err != nil {
			t.Fatal(err)
		}
	}
	report, _ := application.Check{
		Tracker: tracker, Landing: landing, Checks: &scriptedChecks{passes: []bool{true}},
		Parts: newHeldParts(), Records: records,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard,
	}.Run(context.Background(), "mw-x.1")
	for _, r := range report.Refusals {
		if r.Reason == application.ReasonOpenSteps {
			return r.Said
		}
	}
	t.Fatalf("expected an open-steps refusal, got %+v", report.Refusals)
	return ""
}

// Each state of a part's record the whole-gate verdict reads, and the line it
// gets: a part killed as hung and a part handed back have their own lines; the
// rest are 'not run' on purpose (mw-82lb97i.14).
func TestWholeGateVerdictLineOfEachStateOfAPartsRecord(t *testing.T) {
	cases := []struct {
		name, record string
		want, not    []string
	}{
		{"killed as hung", "tip -\nhung\nchecking mw-x.1: part 2 hung on laptop: no output for 20m0s\n",
			[]string{"part 2 (unit) was killed as hung", "no output for 20m0s", "mw check mw-x.1 --part 2"},
			[]string{"has not been run at this commit"}},
		{"handed back", "tip -\nhanded-back\nchecking mw-x.1: the worker ended in an error: boom\n",
			[]string{"part 2 (unit) was handed back without a result", "the worker ended in an error: boom", "mw check mw-x.1 --part 2"},
			[]string{"has not been run at this commit"}},
		{"failed", "tip <tip>\nfailed\nbad\n",
			[]string{"part 2 (unit) failed at this commit", "mw check mw-x.1 --part 2"}, nil},
		{"passed at an earlier tip", "tip 1111111111111111111111111111111111111111\npassed\nok\n",
			[]string{"part 2 (unit) has not been run at this commit", "it passed at 111111111111, an earlier commit"}, nil},
		{"unknown second line", "tip <tip>\nsurprised\nok\n",
			[]string{"part 2 (unit) has not been run at this commit", "mw check mw-x.1 --part 2"}, []string{"killed as hung", "handed back"}},
		{"no record", "",
			[]string{"part 2 (unit) has not been run at this commit", "mw check mw-x.1 --part 2"}, []string{"killed as hung", "handed back"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			said := openStepsSaidOfPartTwo(t, tc.record)
			for _, w := range tc.want {
				if !strings.Contains(said, w) {
					t.Errorf("expected %q in the verdict, got:\n%s", w, said)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(said, n) {
					t.Errorf("expected no %q in the verdict, got:\n%s", n, said)
				}
			}
		})
	}
}

// A foreground part that takes the merge slot and usually takes at least a whole
// call is run by a process of its own that holds the slot past the call. A check
// with no way to start one (no PartStarter, no Logs, as with --log-is-stdout)
// cannot, and a call cannot go on holding the slot after it ends: it ends in one
// line before it takes the slot or runs the part, saying how to run it
// (mw-gq6.1322).
func TestAForegroundPartThatTakesTheSlotAndNoWayToDetachEndsInOneLine(t *testing.T) {
	for name, expected := range map[string]time.Duration{
		"as long as the call":  time.Minute,
		"longer than the call": time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPartBesideTheMergeSlot(t)
			_, err := p.checkPart(1, time.Minute, time.Minute, func(int) time.Duration { return expected })
			if err == nil {
				t.Fatal("expected the part not to be started by a call that cannot hold the slot past its end")
			}
			for _, want := range []string{
				"part 1 of 2 (lint) did not start",
				"takes the merge slot of millwright",
				"nothing was run",
				"run it without --log-is-stdout",
				"`mw check mw-x.1 --part 1`",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the line to say %q, got %q", want, err.Error())
				}
			}
			if strings.Contains(err.Error(), "\n") {
				t.Errorf("expected one line, got %q", err.Error())
			}
			if p.parts.ranCount() != 0 {
				t.Errorf("expected the part not to run, it ran %d time(s)", p.parts.ranCount())
			}
			if got := p.queued(); got != 0 {
				t.Errorf("expected no place kept in the queue, it holds %d", got)
			}
		})
	}
}

// linkedNamedParts is namedParts whose runner runs the rig's link line before a
// line of its tests, as the rig's own does (mw-q5j0ooe).
type linkedNamedParts struct{ *namedParts }

func (l linkedNamedParts) RunTestsLine(ctx context.Context, rig, dir, command string) (application.Checked, error) {
	if _, err := l.RunLine(ctx, rig, dir, "npm run lxx:link"); err != nil {
		return application.Checked{}, err
	}
	return l.RunLine(ctx, rig, dir, command)
}

func TestAPartOfMwCheckPartRunsTheRigsLinkLineFirst(t *testing.T) {
	parts := lampasParts()
	close(parts.release)
	_, slots, rigDir := twoStoriesOnOneRig(t, parts.heldParts, 10*time.Second)
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "One"})
	_, err := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: &scriptedChecks{passes: []bool{true}},
		Slot: slots, Parts: linkedNamedParts{parts}, Records: &mapRecords{}, Part: 3, PartSlotWait: 10 * time.Second,
		Host: "laptop", Remote: "origin", Rigs: map[string]string{"millwright": rigDir}, Out: io.Discard,
	}.Run(context.Background(), "mw-x.1")
	if err != nil {
		t.Fatal(err)
	}
	parts.mu.Lock()
	defer parts.mu.Unlock()
	var commands []string
	for _, ran := range parts.ran {
		commands = append(commands, ran[strings.Index(ran, " ")+1:])
	}
	if want := []string{"npm run lxx:link", "npm run typecheck"}; !reflect.DeepEqual(commands, want) {
		t.Errorf("expected the link line before part 3, got %q", commands)
	}
}
