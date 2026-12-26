package application_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// The two files a close-out may commit in the vault, and the message it commits
// them under. Everything a story writes in the vault is written by one of two
// hands — mw's ledger line and the session's memory of the rig — and these are
// the paths those hands are allowed to reach.

func TestSeatWorkIsTheLedgerAndTheRigMemoryAndNothingElse(t *testing.T) {
	work := application.SeatWork("builder", "millwright")
	want := []string{"seats/builder/ledger.md", "seats/builder/rigs/millwright.md"}
	if strings.Join(work, "\n") != strings.Join(want, "\n") {
		t.Fatalf("expected %q, got %q", want, work)
	}
}

func TestSeatWorkIsTheLedgerAloneWhenNoRigWasWorked(t *testing.T) {
	work := application.SeatWork("mayor", "")
	if len(work) != 1 || work[0] != "seats/mayor/ledger.md" {
		t.Fatalf("expected the ledger alone, got %q", work)
	}
}

func TestSeatWorkIsNothingWithoutASeat(t *testing.T) {
	if work := application.SeatWork("", "millwright"); len(work) != 0 {
		t.Fatalf("expected no paths without a seat, got %q", work)
	}
}

func TestSeatWorkRefusesANameThatWouldReachOutsideTheVault(t *testing.T) {
	if work := application.SeatWork("../../etc", "millwright"); len(work) != 0 {
		t.Fatalf("expected a seat name reaching outside the vault to give no paths, got %q", work)
	}
	work := application.SeatWork("builder", "../../etc/passwd")
	if len(work) != 1 || work[0] != "seats/builder/ledger.md" {
		t.Fatalf("expected a rig name reaching outside the vault to leave the ledger alone in the list, got %q", work)
	}
}

func TestRunRecordIsTheResultOfTheStoryAndNotItsBootFile(t *testing.T) {
	if got, want := application.RunRecord("mw-gq6.48"), "runs/mw-gq6.48/result.json"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestRunRecordRefusesAStoryThatWouldReachOutsideTheVault(t *testing.T) {
	for _, id := range []string{"", "../seats/builder", "a/b"} {
		if got := application.RunRecord(id); got != "" {
			t.Fatalf("expected no path for the story %q, got %q", id, got)
		}
	}
}

func TestLandingErrorRecordIsBesideTheResultOfTheStory(t *testing.T) {
	if got, want := application.LandingErrorRecord("mw-gq6.58"), "runs/mw-gq6.58/landing-error.txt"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	for _, id := range []string{"", "../seats/builder", "a/b"} {
		if got := application.LandingErrorRecord(id); got != "" {
			t.Fatalf("expected no path for the story %q, got %q", id, got)
		}
	}
}

func TestVaultCommitMessageNamesTheStoryAndSignsNothing(t *testing.T) {
	message := application.VaultCommitMessage("mw-gq6.40", "mw next cannot sync\nafter its own landing")
	for _, want := range []string{"mw-gq6.40", "mw next cannot sync after its own landing"} {
		if !strings.Contains(message, want) {
			t.Fatalf("expected the message to hold %q, got %q", want, message)
		}
	}
	if strings.Contains(message, "\n") {
		t.Fatalf("expected one plain line, got %q", message)
	}
	if signature := application.AIAttribution(message); signature != "" {
		t.Fatalf("expected a message signed by nobody, got %q", signature)
	}
}

func TestVaultCommitMessageNamesTheStoryWhenItHasNoTitle(t *testing.T) {
	message := application.VaultCommitMessage("mw-gq6.40", "   ")
	if !strings.Contains(message, "mw-gq6.40") {
		t.Fatalf("expected the message to name the story, got %q", message)
	}
}

// The rig's merge slot across hosts is held only while a close-out fetches,
// merges, re-runs the merged tests and pushes: never while it waits in line
// for this host's own merge slot (mw-gq6.421). On 2026-10-14 the Laptop's
// close-out of mw-5r3p30.341 took the cross-host slot of lampas and then
// waited for the Laptop's own lampas slot, which mw-5r3p30.340 held through its
// gate; the desktop's close-out of mw-86e9r1.21 waited the whole 180m cap
// behind it while nothing landed.

// aHostSlot is one host's merge slot of a rig while close-out A holds it:
// whoever takes it says so on waiting and waits until A gives it back.
type aHostSlot struct {
	waiting chan struct{}
	free    chan struct{}
}

func (s *aHostSlot) Take(ctx context.Context, _, _ string) (application.Holding, error) {
	s.waiting <- struct{}{}
	select {
	case <-s.free:
		return aHolding{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// aCrossSlotOn is a rig's merge slot across hosts as host sees it, on the
// shared server notes, quick enough for a test. Every poll it makes, which is
// a wait for somebody else's lease, is counted on polls and cut short, so that
// a close-out that would wait says so at once rather than hang the test.
func aCrossSlotOn(notes application.SlotNotes, host string, polls *atomic.Int32) application.CrossSlot {
	const poll = 7 * time.Millisecond
	return application.CrossSlot{
		Notes: notes, Host: host, TTL: time.Minute, Poll: poll, Settle: time.Millisecond, Retry: time.Second,
		Wait: func(ctx context.Context, d time.Duration) error {
			if d == poll {
				polls.Add(1)
				return errors.New("a test does not wait for another close-out's lease")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
	}
}

// aCloseOutOn is a close-out of a finished story on host, under slot and
// cross, whose branch merges as lands says.
func aCloseOutOn(host, id string, slot application.MergeSlot, cross application.CrossSlot, lands application.Landing, checks application.Checks) application.Next {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: host})
	tracker.AddStory("mw-x", domain.Story{ID: id, Title: "A story"})
	vault := newFakeVault()
	vault.written[id+"/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	return application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands.(application.Worktrees), Landing: lands,
		Checks: checks, Slot: slot, CrossSlot: cross,
		Runner: apptest.NewFakeRunner(), Mailbox: apptest.NewFakeMailbox(),
		Boot: application.SeatBoot{Vault: vault, Harness: claude.New(), Seat: "builder", Host: host},
		Seat: "builder", Host: host,
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}
}

func TestACloseOutWaitingForItsHostsMergeSlotLeavesTheSlotAcrossHostsToTheOtherHost(t *testing.T) {
	ctx := context.Background()
	server := apptest.NewFakeTracker()
	desktop := &aHostSlot{waiting: make(chan struct{}, 4), free: make(chan struct{})}
	var desktopPolls, laptopPolls atomic.Int32

	// A holds the desktop's own slot of millwright; B, on the desktop too,
	// waits in line for it.
	type ended struct {
		report application.NextReport
		err    error
	}
	b := make(chan ended, 1)
	go func() {
		report, err := aCloseOutOn("desktop", "mw-x.2", desktop, aCrossSlotOn(server, "desktop", &desktopPolls),
			&aLandingLanding{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}}).Run(ctx, "mw-x.2")
		b <- ended{report, err}
	}()
	select {
	case <-desktop.waiting:
	case <-hangguard.After():
		t.Fatal("expected close-out B to wait for the desktop's merge slot")
	}

	// C, on the laptop, takes the slot across hosts at once and lands.
	c, err := aCloseOutOn("laptop", "mw-x.3", aSlot{}, aCrossSlotOn(server, "laptop", &laptopPolls),
		&aLandingLanding{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}}).Run(ctx, "mw-x.3")
	if err != nil || !c.Landed {
		t.Fatalf("expected close-out C on the laptop to land, got %v and %+v", err, c)
	}
	if n := laptopPolls.Load(); n != 0 || len(c.CrossSlot) != 0 {
		t.Fatalf("expected close-out C to take the slot across hosts at once, without waiting for A or B: it polled %d times and its report says %q", n, c.CrossSlot)
	}

	// A gives the desktop's slot back: B takes it, then the slot across hosts,
	// and lands.
	close(desktop.free)
	var got ended
	select {
	case got = <-b:
	case <-hangguard.After():
		t.Fatal("expected close-out B to end once A gave the desktop's slot back")
	}
	if got.err != nil || !got.report.Landed || desktopPolls.Load() != 0 {
		t.Fatalf("expected close-out B to land without waiting on the slot across hosts, got %v, %d polls and %+v", got.err, desktopPolls.Load(), got.report)
	}
	if note, _ := server.Note(ctx, application.CrossSlotKey("millwright")); note != "" {
		t.Fatalf("expected nobody to hold the slot across hosts, it says %s", note)
	}
}

// aConflictingLanding is a branch that does not merge into its target.
type aConflictingLanding struct{ fakeRetryLanding }

func (*aConflictingLanding) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{}, fmt.Errorf("CONFLICT (content): Merge conflict in a.go: %w", application.ErrMergeConflict)
}

// aCrossSlotWatcher is the shared server, saying whether a close-out held the
// slot across hosts at any time.
type aCrossSlotWatcher struct {
	*apptest.FakeTracker
	held atomic.Bool
}

func (w *aCrossSlotWatcher) SetNote(ctx context.Context, key, value string) error {
	if _, ok := application.ReadCrossSlotLease(value); ok {
		w.held.Store(true)
	}
	return w.FakeTracker.SetNote(ctx, key, value)
}

func TestAStorySentBackGivesBackTheSlotAcrossHostsItHeld(t *testing.T) {
	for name, landing := range map[string]struct {
		lands  application.Landing
		reason application.Reason
	}{
		"merge conflict":    {&aConflictingLanding{fakeRetryLanding{AheadCount: 1}}, application.ReasonMergeConflict},
		"merged tests fail": {&mergingLanding{fakeRetryLanding{AheadCount: 1}}, application.ReasonMergedTestsFail},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			server := &aCrossSlotWatcher{FakeTracker: apptest.NewFakeTracker()}
			var polls atomic.Int32
			report, err := aCloseOutOn("desktop", "mw-x.4", aSlot{}, aCrossSlotOn(server, "desktop", &polls),
				landing.lands, &scriptedChecks{passes: []bool{true, false}}).Run(ctx, "mw-x.4")
			if report.SentBack == "" || report.Reason != landing.reason {
				t.Fatalf("expected the story sent back for %s, got %v and %+v", landing.reason, err, report)
			}
			if !server.held.Load() {
				t.Fatal("expected the close-out to have held the slot across hosts while it merged")
			}
			if note, _ := server.Note(ctx, application.CrossSlotKey("millwright")); note != "" {
				t.Fatalf("expected the slot across hosts given back, it says %s", note)
			}
		})
	}
}

// Nor is the slot across hosts held while a close-out's gate on a merged
// result waits for this host's gate lock, or for the host to calm
// (mw-gq6.422): the other host's close-out of the rig would wait for this
// host's whole queue of gates, any rig's, up to the gate lock's 3h cap.

// anotherRigsGate is this host's gate lock, which another rig's gate takes
// once the first free takes are over. A close-out asking for it without
// waiting (cancelling its context when told it is held) is refused at once;
// one that waits runs whileWaiting, and then has it.
type anotherRigsGate struct {
	free         int
	whileWaiting func()
	takes        int
}

func (g *anotherRigsGate) Take(ctx context.Context, _ string, held func(string)) (application.GateTurn, error) {
	if g.takes++; g.takes <= g.free {
		return application.GateTurn{Holding: aHolding{}}, nil
	}
	if held != nil {
		held("mw-other.1")
	}
	if err := ctx.Err(); err != nil {
		return application.GateTurn{}, err
	}
	g.whileWaiting()
	return application.GateTurn{Holding: aHolding{}, Waited: 4 * time.Minute, For: "mw-other.1"}, nil
}

func TestACloseOutWaitingForItsHostsGateLockLeavesTheSlotAcrossHostsToTheOtherHost(t *testing.T) {
	ctx := context.Background()
	server := apptest.NewFakeTracker()
	waiting, ended := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	otherGateEnds := func() { once.Do(func() { close(ended) }) }
	defer otherGateEnds()
	var desktopPolls, laptopPolls atomic.Int32

	// A, on the desktop, merges into a merge commit; its gate on the merged
	// result finds the desktop's gate lock taken by another rig's gate.
	type endedRun struct {
		report application.NextReport
		err    error
	}
	a := make(chan endedRun, 1)
	go func() {
		next := aCloseOutOn("desktop", "mw-x.5", aSlot{}, aCrossSlotOn(server, "desktop", &desktopPolls),
			&mergingLanding{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}})
		next.GateLock = &anotherRigsGate{free: 1, whileWaiting: func() { waiting <- struct{}{}; <-ended }}
		report, err := next.Run(ctx, "mw-x.5")
		a <- endedRun{report, err}
	}()
	select {
	case <-waiting:
	case <-hangguard.After():
		t.Fatal("expected close-out A to wait for the desktop's gate lock")
	}

	// C, on the laptop, takes the slot across hosts at once and lands.
	c, err := aCloseOutOn("laptop", "mw-x.6", aSlot{}, aCrossSlotOn(server, "laptop", &laptopPolls),
		&aLandingLanding{fakeRetryLanding{AheadCount: 1}}, &scriptedChecks{passes: []bool{true}}).Run(ctx, "mw-x.6")
	if err != nil || !c.Landed {
		t.Fatalf("expected close-out C on the laptop to land, got %v and %+v", err, c)
	}
	if n := laptopPolls.Load(); n != 0 || len(c.CrossSlot) != 0 {
		t.Fatalf("expected close-out C to take the slot across hosts at once, without waiting for the desktop's gate lock: it polled %d times and its report says %q", n, c.CrossSlot)
	}

	// The other gate ends: A takes the lock, takes the slot across hosts
	// again, merges afresh and lands.
	otherGateEnds()
	var got endedRun
	select {
	case got = <-a:
	case <-hangguard.After():
		t.Fatal("expected close-out A to end once the other gate gave the lock back")
	}
	if got.err != nil || !got.report.Landed || desktopPolls.Load() != 0 {
		t.Fatalf("expected close-out A to land without waiting on the slot across hosts, got %v, %d polls and %+v", got.err, desktopPolls.Load(), got.report)
	}
	if !strings.Contains(strings.Join(got.report.CrossSlot, "\n"), "gave the cross-host merge slot of millwright back while it waited for desktop's gate lock, held by mw-other.1") {
		t.Fatalf("expected A's report to say it gave the slot back while it waited, got %q", got.report.CrossSlot)
	}
	if note, _ := server.Note(ctx, application.CrossSlotKey("millwright")); note != "" {
		t.Fatalf("expected nobody to hold the slot across hosts, it says %s", note)
	}
}

// aRemoteBothHostsLandOn merges into a merge commit and pushes to a remote the
// other host lands on too: a push made from a fetch older than the remote's
// newest landing is refused, as git refuses it.
type aRemoteBothHostsLandOn struct {
	fakeRetryLanding
	remote, fetched, pushes int
}

func (r *aRemoteBothHostsLandOn) Fetch(context.Context, string) error {
	r.fetched = r.remote
	return nil
}

func (*aRemoteBothHostsLandOn) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{Commit: "0123456789abcdef"}, nil
}

func (r *aRemoteBothHostsLandOn) Push(context.Context, string, string, string) error {
	r.pushes++
	if r.fetched != r.remote {
		return fmt.Errorf("! [rejected] main -> main (fetch first): %w", application.ErrPushRejected)
	}
	r.remote++
	return nil
}

// aLoadThatWaitingCalms is a host that is busy from the moment the merged
// result's first run begins until a close-out waits for it to calm.
type aLoadThatWaitingCalms struct{ busy bool }

func (l *aLoadThatWaitingCalms) Load(context.Context) (application.LoadReading, error) {
	if l.busy {
		return farOver(), nil
	}
	return calm(), nil
}

// checksThatBusyTheHost are the rig's tests: the worktree's run passes, the
// merged result's first fails while it busies the host, the second passes.
type checksThatBusyTheHost struct {
	load *aLoadThatWaitingCalms
	runs int
}

func (c *checksThatBusyTheHost) Run(context.Context, string, string) (application.Checked, error) {
	c.runs++
	if c.runs == 2 {
		c.load.busy = true
		return application.Checked{Command: "make test", Output: "FAIL: timed out\n"}, nil
	}
	return application.Checked{Command: "make test", Passed: true}, nil
}

func TestACloseOutThatGivesTheSlotAcrossHostsBackToWaitStillLandsWithNoTryLost(t *testing.T) {
	ctx := context.Background()
	server := apptest.NewFakeTracker()
	remote := &aRemoteBothHostsLandOn{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	load := &aLoadThatWaitingCalms{}
	var polls atomic.Int32
	var underTheSlot []string
	// The other host lands whenever the slot across hosts is free, which it
	// must be whenever this close-out waits for this host.
	theOtherHostLands := func(waitingFor string) {
		if note, _ := server.Note(ctx, application.CrossSlotKey("millwright")); note != "" {
			underTheSlot = append(underTheSlot, waitingFor)
			return
		}
		remote.remote++
	}

	next := aCloseOutOn("desktop", "mw-x.7", aSlot{}, aCrossSlotOn(server, "desktop", &polls),
		remote, &checksThatBusyTheHost{load: load})
	next.Tries = 1
	next.GateLock = &anotherRigsGate{free: 1, whileWaiting: func() { theOtherHostLands("the gate lock") }}
	next.Load = load
	next.LoadWait = func(context.Context, time.Duration) error {
		theOtherHostLands("the host to calm")
		load.busy = false
		return nil
	}
	report, err := next.Run(ctx, "mw-x.7")
	if len(underTheSlot) > 0 {
		t.Fatalf("expected the slot across hosts given back while the close-out waited, it held it while it waited for %q", underTheSlot)
	}
	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed in its one try, got %v and %+v", err, report)
	}
	// The other host lands while this one waits for its gate lock, for the host to
	// calm, and for the lock again, given back for that wait (mw-gq6.1420).
	if remote.pushes != 1 || report.Pushes != 1 || remote.remote != 4 {
		t.Fatalf("expected one push, after the other host's 3 landings, got %d pushes and %d landings in all", remote.pushes, remote.remote)
	}
	gaveBack := 0
	for _, said := range report.CrossSlot {
		if strings.HasPrefix(said, "gave the cross-host merge slot of millwright back") {
			gaveBack++
		}
	}
	if gaveBack != 2 {
		t.Fatalf("expected the slot given back twice, for the gate lock and for the host to calm, got %q", report.CrossSlot)
	}
	if !strings.Contains(report.String(), "ran twice") {
		t.Fatalf("expected the report to say the merged result's tests ran twice, got:\n%s", report.String())
	}
}

// A landing whose own branch passes check-codemap, and whose union-merged map
// is over its cap only because sibling landings grew it, lands inside a band
// and files one open bug to trim the map (mw-gq6.598).

// aCodemapGate is the rig's tests: the first run, in the story's worktree, and
// each one after it, on the merged result, say what they print and whether they
// pass.
type aCodemapGate struct {
	runs []application.Checked
	ran  int
}

func (g *aCodemapGate) Run(context.Context, string, string) (application.Checked, error) {
	run := g.runs[min(g.ran, len(g.runs)-1)]
	g.ran++
	run.Command = "make test && scripts/check-codemap.sh"
	return run, nil
}

var passingGate = application.Checked{Passed: true, Output: "ok  \tgithub.com/Jonathan-A-White/millwright/application\t3.1s\nOK: docs/codemap.md is 9000 bytes\n"}

// overTheCap is the run of the rig's tests on a merged result whose map is
// bytes long and fails only check-codemap's SIZE, as scripts/check-codemap.sh
// says it.
func overTheCap(bytes int) application.Checked { return overTheLimit(bytes, 7700) }

// overTheLimit is overTheCap for a script whose line names limit: the cap is
// whatever the line says, written nowhere in application/ (mw-gq6.2085).
func overTheLimit(bytes, limit int) application.Checked {
	return application.Checked{Output: fmt.Sprintf("ok  \tgithub.com/Jonathan-A-White/millwright/application\t3.1s\n"+
		"check-codemap: docs/codemap.md is %d bytes, over the %d-byte limit; make room by merging rows or shortening them\n", bytes, limit)}
}

type aCodemapLanding struct {
	tracker *apptest.FakeTracker
	mail    *apptest.FakeMailbox
}

func aCodemapTracker() *apptest.FakeTracker {
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story", Overrides: domain.Path{Files: "application/next.go", Size: domain.SizeS, CallersOK: "additive, the callers are unchanged"}})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.2", Title: "Another story"})
	return tracker
}

// closeOutWithMap closes out the finished story id on tracker, its branch
// merging into a merge commit whose tests then run as gate says; behind is how
// many commits the target has that the branch was cut before.
func closeOutWithMap(t *testing.T, tracker application.WorkTracker, id string, behind int, gate *aCodemapGate) (application.NextReport, error) {
	t.Helper()
	vault := newFakeVault()
	vault.written[id+"/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &mergingLanding{fakeRetryLanding{AheadCount: 1, BehindCount: behind}}
	return application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands, Rules: apptest.NewFakeEpicRules(),
		Checks: gate, Slot: aSlot{}, Mailbox: apptest.NewFakeMailbox(),
		Seat: "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(context.Background(), id)
}

// trimBugs are the open bugs on tracker that ask for the map to be trimmed.
func trimBugs(t *testing.T, tracker *apptest.FakeTracker) []application.StoryDetail {
	t.Helper()
	all, err := tracker.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var bugs []application.StoryDetail
	for _, d := range all {
		if strings.HasPrefix(d.Story.Title, "docs/codemap.md is ") && !d.Closed() {
			bugs = append(bugs, d)
		}
	}
	return bugs
}

func TestALandingWhoseMergedMapIsOverTheCapByUnderTenPercentLandsAndFilesOneTrimBug(t *testing.T) {
	for _, bytes := range []int{7701, 8470} {
		t.Run(fmt.Sprint(bytes), func(t *testing.T) {
			tracker := aCodemapTracker()
			report, err := closeOutWithMap(t, tracker, "mw-x.1", 0, &aCodemapGate{runs: []application.Checked{passingGate, overTheCap(bytes)}})
			if err != nil || !report.Landed {
				t.Fatalf("expected the story landed, got %v and %+v", err, report)
			}
			bugs := trimBugs(t, tracker)
			if len(bugs) != 1 {
				t.Fatalf("expected one trim bug, got %+v", bugs)
			}
			bug := bugs[0]
			if want := fmt.Sprintf("docs/codemap.md is %d bytes over its 7700-byte cap after mw-x.1: merge or shorten rows", bytes-7700); bug.Story.Title != want {
				t.Errorf("expected the title %q, got %q", want, bug.Story.Title)
			}
			if bug.Status != apptest.StatusOpen || bug.Priority != 2 || !slices.Contains(bug.Labels, application.LabelBug) || bug.EpicID != "mw-x" {
				t.Errorf("expected an open P2 bug under mw-x, got status %q, P%d, labels %v, epic %q", bug.Status, bug.Priority, bug.Labels, bug.EpicID)
			}
			path := bug.Merged()
			want := domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: domain.HostAuto,
				Files: "docs/codemap.md", Size: domain.SizeXS}
			// The source is pinned to the laptop with no host_why, so its bug is not
			// (mw-gq6.1716).
			if path != want {
				t.Errorf("expected the path %+v, got %+v", want, path)
			}
			if !strings.Contains(bug.Acceptance, "scripts/check-codemap.sh") || domain.SweepOf(bug.Acceptance) != domain.SweepGiven {
				t.Errorf("expected an acceptance that runs scripts/check-codemap.sh and has a Sweep line, got %q", bug.Acceptance)
			}
			if !strings.Contains(bug.Description, "mw-x.1") || !strings.Contains(bug.Description, fmt.Sprint(bytes)) {
				t.Errorf("expected the description to name the story and the bytes, got %q", bug.Description)
			}
		})
	}
}

func TestASecondLandingInTheBandAddsToTheOpenTrimBugAndFilesNoSecond(t *testing.T) {
	tracker := aCodemapTracker()
	for id, bytes := range map[string]int{"mw-x.1": 7800, "mw-x.2": 8300} {
		report, err := closeOutWithMap(t, tracker, id, 0, &aCodemapGate{runs: []application.Checked{passingGate, overTheCap(bytes)}})
		if err != nil || !report.Landed {
			t.Fatalf("expected %s landed, got %v and %+v", id, err, report)
		}
	}
	bugs := trimBugs(t, tracker)
	if len(bugs) != 1 {
		t.Fatalf("expected the one open trim bug, got %d: %+v", len(bugs), bugs)
	}
	for _, want := range []string{"mw-x.1", "mw-x.2", "7800", "8300"} {
		if !strings.Contains(bugs[0].Description, want) {
			t.Errorf("expected the trim bug to name %q, got %q", want, bugs[0].Description)
		}
	}
}

func TestALandingOutsideTheBandIsRefusedAsBeforeNamingTheCheck(t *testing.T) {
	const other = "--- FAIL: TestSomething (0.00s)\nFAIL\n"
	for name, c := range map[string]struct {
		gate   *aCodemapGate
		behind int
	}{
		"map over the band": {&aCodemapGate{runs: []application.Checked{passingGate, overTheCap(8471)}}, 0},
		"branch failing check-codemap against its own base": {&aCodemapGate{runs: []application.Checked{
			{Output: overTheCap(8000).Output}, overTheCap(8000)}}, 1},
		"a test failing beside the size": {&aCodemapGate{runs: []application.Checked{passingGate,
			{Output: other + overTheCap(8000).Output}}}, 0},
		"make failing beside the size": {&aCodemapGate{runs: []application.Checked{passingGate,
			{Output: overTheCap(8000).Output + "make: *** [Makefile:31: test] Error 1\n"}}}, 0},
		"a missing path": {&aCodemapGate{runs: []application.Checked{passingGate,
			{Output: "check-codemap: docs/codemap.md, docs/codemap-detail.md or docs/adding-a-command.md names `x/y.go`, which does not exist\n"}}}, 0},
		"a conflict marker": {&aCodemapGate{runs: []application.Checked{passingGate,
			{Output: "check-codemap: docs/codemap.md line 4 is a conflict marker: <<<<<<< HEAD\n"}}}, 0},
		"a stale row": {&aCodemapGate{runs: []application.Checked{passingGate,
			{Output: "check-codemap: docs/codemap.md line 9 repeats line 3: | Show |\n"}}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			tracker := aCodemapTracker()
			report, err := closeOutWithMap(t, tracker, "mw-x.1", c.behind, c.gate)
			if report.Landed || report.Reason != application.ReasonMergedTestsFail {
				t.Fatalf("expected a refusal for failing tests, got %v and %+v", err, report)
			}
			if err == nil || !strings.Contains(err.Error(), "check-codemap") && !strings.Contains(err.Error(), "FAIL") {
				t.Errorf("expected the refusal to show the failing check, got %v", err)
			}
			if !strings.Contains(err.Error(), "failed on the merged result") {
				t.Errorf("expected the refusal to say the tests failed on the merged result, got %v", err)
			}
			if bugs := trimBugs(t, tracker); len(bugs) != 0 {
				t.Errorf("expected no trim bug, got %+v", bugs)
			}
		})
	}
}

// The cap follows the limit the script's line names: at 4000 the band is up to
// 4400 bytes, so 4400 lands and 4401 is refused, and a map of 7701 bytes that
// is over no limit of that script's is no business of the band.
func TestTheBandFollowsTheLimitTheScriptsLineNames(t *testing.T) {
	tracker := aCodemapTracker()
	report, err := closeOutWithMap(t, tracker, "mw-x.1", 0, &aCodemapGate{runs: []application.Checked{passingGate, overTheLimit(4400, 4000)}})
	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed, got %v and %+v", err, report)
	}
	bugs := trimBugs(t, tracker)
	if len(bugs) != 1 || bugs[0].Story.Title != "docs/codemap.md is 400 bytes over its 4000-byte cap after mw-x.1: merge or shorten rows" {
		t.Fatalf("expected one trim bug naming the 4000, got %+v", bugs)
	}
	if !strings.Contains(bugs[0].Acceptance, "is at most 4000.") {
		t.Errorf("expected the acceptance to name 4000, got %q", bugs[0].Acceptance)
	}
	refused := aCodemapTracker()
	report, _ = closeOutWithMap(t, refused, "mw-x.1", 0, &aCodemapGate{runs: []application.Checked{passingGate, overTheLimit(4401, 4000)}})
	if report.Landed || report.Reason != application.ReasonMergedTestsFail || len(trimBugs(t, refused)) != 0 {
		t.Fatalf("expected 4401 bytes over a 4000 limit refused, got %+v", report)
	}
}

// aRemoteThatRefusesEveryPush refuses each push as a rejection, in words that
// number it, so that a test can see which refusals an error names.
type aRemoteThatRefusesEveryPush struct {
	fakeRetryLanding
	pushes int
}

func (*aRemoteThatRefusesEveryPush) Merge(context.Context, string, string) (application.Landed, error) {
	return application.Landed{Commit: "0123456789abcdef"}, nil
}

func (r *aRemoteThatRefusesEveryPush) Push(context.Context, string, string, string) error {
	r.pushes++
	return fmt.Errorf("! [remote rejected] main -> main (cannot lock ref, refusal %d): %w", r.pushes, application.ErrPushRejected)
}

// A landing refused every time stops push-lost and the error names the first
// refusal as well as the last (mw-gq6.637).
func TestALandingRefusedEveryTimeNamesTheFirstRefusalAndTheLast(t *testing.T) {
	remote := &aRemoteThatRefusesEveryPush{fakeRetryLanding: fakeRetryLanding{AheadCount: 1}}
	next := aCloseOutOn("laptop", "mw-x.7", aSlot{}, application.CrossSlot{}, remote, &scriptedChecks{passes: []bool{true}})
	next.Tries = 2

	_, err := next.Run(context.Background(), "mw-x.7")
	if err == nil {
		t.Fatal("expected the landing to fail when every push is refused")
	}
	said := err.Error()
	for _, want := range []string{"refusal 1", "refusal 2"} {
		if !strings.Contains(said, want) {
			t.Errorf("expected the error to name %q, got %v", want, err)
		}
	}
	if remote.pushes != 2 {
		t.Errorf("expected 2 pushes, got %d", remote.pushes)
	}
}

// mw-gq6.1933: a story the Mayor re-scoped and answered with his closing comment
// was stopped no-closing-comment once mw's own rebase moved the branch's commits,
// and the stop gave the claim back: the next dispatch tick started a second
// attempt at finished work. With the Mayor's RESCOPED-BY-MAYOR comment on the
// bead, the stop keeps the claim for the Mayor, as the stub stop holds it.
func TestANoClosingCommentStopOnAStoryTheMayorRescopedKeepsTheClaimForTheMayor(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	claimedStory(t, tracker, "mw-gq6.9", 1)
	rescope := application.RescopedMark + " AC 3 reworded\n" + application.RescopedAcceptanceLine + "abc123"
	if err := tracker.CommentOnStory(context.Background(), "mw-gq6.9", rescope); err != nil {
		t.Fatalf("writing the re-scope: %v", err)
	}
	n := application.Next{
		Tracker: tracker, Vault: dispatch.Boot.Vault, Memory: tracker, Mailbox: apptest.NewFakeMailbox(), Files: &apptest.FakeVaultFiles{},
		Seat: "builder", Host: "laptop", Now: func() time.Time { return time.Date(2026, 12, 11, 12, 12, 0, 0, time.UTC) },
		Out: io.Discard, Err: io.Discard,
	}
	if _, err := n.StopForTest(context.Background(), "mw-gq6.9", 1, application.ReasonNoClosingComment, "no closing comment"); err != nil {
		t.Logf("the stop said: %v", err)
	}
	comments := tracker.Comments("mw-gq6.9")
	note := comments[len(comments)-1]
	if strings.Contains(note, "dispatch tick takes it") || !strings.Contains(note, "the claim was not given back") {
		t.Errorf("expected the note to say the claim was kept and no tick takes the story, got:\n%s", note)
	}
	if !strings.Contains(note, application.RescopedMark) || !strings.Contains(note, "kept for the Mayor") {
		t.Errorf("expected the note to say the claim is kept for the Mayor because of his re-scope, got:\n%s", note)
	}
	detail, err := tracker.ShowStory(context.Background(), "mw-gq6.9")
	if err != nil {
		t.Fatalf("reading the story: %v", err)
	}
	if detail.Assignee == "" || detail.Status == application.StatusOpen {
		t.Errorf("expected the story still claimed, got status %q held by %q", detail.Status, detail.Assignee)
	}
}

// mw-gq6.1936: in the incident of mw-gq6.1933, run 1 of mw next --no-dispatch
// --rescoped-by-mayor recorded the re-scope and stopped acceptance-changed, since
// the Mayor's comment of that minute was a note, not a closing comment (his
// closing comment came a minute later), and the stop gave the claim back while
// its own words told the Mayor to write one and run the recipe again: the
// dispatch tick took the story first. With a Mayor's closing comment already
// after the newest commit, the first run lands; without one, the stop keeps the
// claim for the Mayor, and his run after he writes it lands.

// aRescopedStoryForTheMayor is mw-gq6.9 given back and claimed again, its
// acceptance reworded since the claim, and the branch's newest commit made at
// the returned time.
func aRescopedStoryForTheMayor(t *testing.T) (*apptest.FakeTracker, *aCommittedLanding, time.Time) {
	t.Helper()
	_, tracker, lands, _ := aStoryGivenBackAfterItsLeaseRanOut(t, false)
	mustDo(t, tracker.SetAcceptance("mw-gq6.9", "1. AC 3 narrowed to the guess rows: npm run check prints 0."))
	return tracker, lands, lands.at
}

func TestARescopeByTheMayorWithHisClosingCommentAfterTheNewestCommitLandsOnTheFirstRun(t *testing.T) {
	tracker, lands, committed := aRescopedStoryForTheMayor(t)
	mustDo(t, tracker.CommentOnStoryAt("mw-gq6.9", aMayorsClosingComment, committed.Add(2*time.Hour)))
	report, err := theMayorLands(t, tracker, lands, func(n *application.Next) { n.RescopedByMayor = "AC 3 narrowed" })
	if report.Reason == application.ReasonAcceptanceChanged {
		t.Fatalf("expected the first run not to stop %s, got:\n%s", application.ReasonAcceptanceChanged, report.Why)
	}
	if err != nil || !report.Landed {
		t.Fatalf("expected the story landed on the first run, got err %v and %+v", err, report)
	}
}

func TestARescopeByTheMayorAwaitingHisClosingCommentKeepsTheClaimForHim(t *testing.T) {
	tracker, lands, committed := aRescopedStoryForTheMayor(t)
	// The Mayor's note of the re-scope, written before his closing comment.
	mustDo(t, tracker.CommentOnStoryAt("mw-gq6.9", "RESCOPED by the Mayor: AC 3 narrowed to the guess rows. Land the branch as it stands.", committed.Add(2*time.Hour)))
	report, _ := theMayorLands(t, tracker, lands, func(n *application.Next) { n.RescopedByMayor = "AC 3 narrowed" })
	if report.Landed || report.Reason != application.ReasonAcceptanceChanged {
		t.Fatalf("expected run 1 stopped %s with no closing comment of the Mayor's, got %+v", application.ReasonAcceptanceChanged, report)
	}
	comments := tracker.Comments("mw-gq6.9")
	note := comments[len(comments)-1]
	if strings.Contains(note, "dispatch tick takes it") || strings.Contains(note, "The claim is given back") || !strings.Contains(note, "the claim was not given back") {
		t.Errorf("expected the stop to say the claim was kept and no tick takes the story, got:\n%s", note)
	}
	if !strings.Contains(note, "kept for the Mayor") {
		t.Errorf("expected the stop to say the claim is kept for the Mayor, got:\n%s", note)
	}
	detail, err := tracker.ShowStory(context.Background(), "mw-gq6.9")
	mustDo(t, err)
	if detail.Assignee == "" || detail.Status == application.StatusOpen {
		t.Fatalf("expected the story still claimed for the Mayor, got status %q held by %q", detail.Status, detail.Assignee)
	}

	// The Mayor writes his closing comment and runs the recipe again.
	mustDo(t, tracker.CommentOnStoryAt("mw-gq6.9", aMayorsClosingComment, committed.Add(3*time.Hour)))
	report, err = theMayorLands(t, tracker, lands, func(n *application.Next) { n.RescopedByMayor = "AC 3 narrowed" })
	if err != nil || !report.Landed {
		t.Fatalf("expected run 2 to land the story, got err %v and %+v", err, report)
	}
}

// mw-gq6.1947: a stop that keeps the claim for the Mayor (mw-gq6.1936) wrote the
// note that the story's next attempt continues its branch before it knew it
// kept the claim, so its comment said "Its next attempt continues this branch"
// though no next attempt follows a kept claim.
func TestAKeptForTheMayorStopSaysNoNextAttempt(t *testing.T) {
	dispatch, tracker, _, _, _ := aFactory(t)
	claimedStory(t, tracker, "mw-gq6.9", 1)
	rescope := application.RescopedMark + " AC 3 reworded\n" + application.RescopedAcceptanceLine + "abc123"
	if err := tracker.CommentOnStory(context.Background(), "mw-gq6.9", rescope); err != nil {
		t.Fatalf("writing the re-scope: %v", err)
	}
	n := application.Next{
		Tracker: tracker, Vault: dispatch.Boot.Vault, Memory: tracker, Mailbox: apptest.NewFakeMailbox(), Files: &apptest.FakeVaultFiles{},
		Seat: "builder", Host: "laptop", RetryFromBranch: true, Now: func() time.Time { return time.Date(2026, 12, 11, 12, 12, 0, 0, time.UTC) },
		Out: io.Discard, Err: io.Discard,
	}
	if _, err := n.StopForTest(context.Background(), "mw-gq6.9", 1, application.ReasonNoClosingComment, "no closing comment"); err != nil {
		t.Logf("the stop said: %v", err)
	}
	comments := tracker.Comments("mw-gq6.9")
	note := comments[len(comments)-1]
	if !strings.Contains(note, "kept for the Mayor") {
		t.Fatalf("expected the stop to keep the claim for the Mayor, got:\n%s", note)
	}
	for _, unwanted := range []string{"next attempt continues", "mw retry --from-main"} {
		if strings.Contains(note, unwanted) {
			t.Errorf("expected no %q after a claim kept for the Mayor, got:\n%s", unwanted, note)
		}
	}
	if writes := tracker.NoteWrites(application.ContinueKey("mw-gq6.9")); writes != 0 {
		t.Errorf("expected no note that a next attempt continues the branch, got %d writes", writes)
	}
}
