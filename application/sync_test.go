package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
)

// level is the time the tests pin a sync to, so that the note a host leaves can
// be compared exactly.
var level = time.Date(2026, 9, 18, 14, 30, 0, 0, time.UTC)

// syncing is a sync of a clean vault and a tracker that has nothing to say,
// with the clock pinned.
func syncing(t *testing.T) (application.Sync, *apptest.FakeVaultFiles, *apptest.FakeTracker) {
	t.Helper()
	files := &apptest.FakeVaultFiles{}
	tracker := apptest.NewFakeTracker()
	return application.Sync{
		Vault:   files,
		Tracker: tracker,
		Host:    "vps",
		Now:     func() time.Time { return level },
		Sleep:   func(context.Context, time.Duration) error { return nil },
	}, files, tracker
}

func TestSyncMarksPullsPushesAndRecordsWhenItWasLevel(t *testing.T) {
	sync, files, tracker := syncing(t)
	files.Marked = true
	files.Incoming, files.Outgoing = 2, 1

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if !report.Marked || report.Pulled != 2 || report.Pushed != 1 {
		t.Fatalf("expected a marked vault with 2 pulled and 1 pushed, got %+v", report)
	}
	if report.Quiet() {
		t.Fatal("expected a sync that moved commits not to be quiet")
	}
	if !report.At.Equal(level) {
		t.Fatalf("expected the sync to be level at %s, got %s", level, report.At)
	}

	note, err := tracker.Note(context.Background(), application.LastSyncKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	if note != level.Format(time.RFC3339) {
		t.Fatalf("expected host.vps.last_sync to be %q, got %q", level.Format(time.RFC3339), note)
	}
	if got := tracker.Syncs(); got != 1 {
		t.Fatalf("expected one synchronisation cycle, got %d", got)
	}
}

func TestSyncPublishesTheNoteInTheSameCycleThatWroteIt(t *testing.T) {
	sync, _, tracker := syncing(t)

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got, want := tracker.PublishedNote(application.LastSyncKey("vps")), level.Format(application.LastSyncFormat); got != want {
		t.Fatalf("expected the other host to read host.vps.last_sync as %q after one sync, got %q", want, got)
	}
}

func TestAHaltedSyncTakesTheNoteBackToWhatItWas(t *testing.T) {
	key := application.LastSyncKey("vps")
	earlier := level.Add(-time.Hour).Format(application.LastSyncFormat)

	for name, before := range map[string]string{"a first sync": "", "a later one": earlier} {
		t.Run(name, func(t *testing.T) {
			sync, _, tracker := syncing(t)
			if before != "" {
				if err := tracker.SetNote(context.Background(), key, before); err != nil {
					t.Fatalf("writing the earlier note: %v", err)
				}
			}
			tracker.SyncExits(2, "conflict")

			if _, err := sync.Run(context.Background()); err == nil {
				t.Fatal("expected the halt to stop the sync")
			}
			note, err := tracker.Note(context.Background(), key)
			if err != nil {
				t.Fatalf("reading the note: %v", err)
			}
			if note != before {
				t.Fatalf("expected host.vps.last_sync to be back to %q, got %q", before, note)
			}
		})
	}
}

// mw-gq6.98: a plain `mw sync` (contrib/mail-notify's step) never touched
// this host's own local sync-halted mark, only mw dispatch and mw millhand
// tick did — so a quiet alarm reading that mark saw nothing halted even while
// this host's own beads sync was stuck on a merge conflict. A sync's halt now
// writes it, the same shape as mw dispatch's own test.
func TestSyncMarksASyncHaltOnItsOwnLocalMarker(t *testing.T) {
	sync, _, tracker := syncing(t)
	marker := apptest.NewFakeSyncHaltMarker()
	sync.SyncHalts = marker
	tracker.SyncExits(2, "conflict in the working set")

	if _, err := sync.Run(context.Background()); err == nil {
		t.Fatal("expected the halt to stop the sync")
	}
	info, there, err := marker.Read(context.Background())
	if err != nil || !there {
		t.Fatalf("expected the marker written, there=%v, err=%v", there, err)
	}
	if !strings.Contains(info.Said, "conflict in the working set") {
		t.Fatalf("expected the marker to hold what bd said, got %+v", info)
	}
}

// TestSyncClearsItsOwnLocalMarkerOnceLevelAgain is the other half: a sync
// that gets level again clears the mark, so a later quiet alarm does not go
// on naming a halt that has already cleared.
func TestSyncClearsItsOwnLocalMarkerOnceLevelAgain(t *testing.T) {
	sync, _, _ := syncing(t)
	marker := apptest.NewFakeSyncHaltMarker()
	if err := marker.Write(context.Background(), application.SyncHaltInfo{At: level.Add(-time.Hour), Said: "old"}); err != nil {
		t.Fatalf("seeding the marker: %v", err)
	}
	sync.SyncHalts = marker

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("expected a level sync to succeed, got %v", err)
	}
	if _, there, _ := marker.Read(context.Background()); there {
		t.Fatal("expected a level sync to clear the marker")
	}
}

func TestSyncWithNothingToDoIsQuiet(t *testing.T) {
	sync, _, _ := syncing(t)

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if !report.Quiet() {
		t.Fatalf("expected a quiet sync, got %+v", report)
	}
	if !strings.Contains(report.String(), "already level") {
		t.Fatalf("expected the report to say the vault was already level, got %q", report.String())
	}
}

func TestSyncMarksLedgersBeforeItPulls(t *testing.T) {
	sync, files, _ := syncing(t)
	files.PullErr = errors.New("the remote went away")

	if _, err := sync.Run(context.Background()); err == nil {
		t.Fatal("expected a pull that failed to stop the sync")
	}
	marks, pulls, pushes := files.Moves()
	if marks != 1 || pulls != 0 || pushes != 0 {
		t.Fatalf("expected the vault marked once and nothing pushed, got %d marks, %d pulls, %d pushes", marks, pulls, pushes)
	}
}

func TestSyncLeavesABlockedVaultAloneAndSyncsBeadsAnyway(t *testing.T) {
	sync, files, tracker := syncing(t)
	files.Dirty = []string{"seats/mayor/ledger.md", "seats/builder/rigs/millwright.md"}

	report, err := sync.Run(context.Background())
	if err == nil {
		t.Fatal("expected a vault holding uncommitted work to block the vault half of the sync")
	}
	blocked, stopped := application.Blocked(err)
	if !stopped {
		t.Fatalf("expected a blocked vault, got %T: %v", err, err)
	}
	if blocked.Host != "vps" {
		t.Fatalf("expected the blocked vault to name the host, got %q", blocked.Host)
	}
	if len(blocked.Files) != 2 {
		t.Fatalf("expected both files in the way, got %v", blocked.Files)
	}
	for _, want := range []string{"uncommitted", "seats/mayor/ledger.md", "seats/builder/rigs/millwright.md"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected the message to say %q, got %q", want, err)
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Fatalf("expected one line a timer can log, got %q", err)
	}
	if got := application.ExitStatus(err); got != application.VaultBlockedExit {
		t.Fatalf("expected mw to leave with %d, got %d", application.VaultBlockedExit, got)
	}

	if marks, pulls, pushes := files.Moves(); marks+pulls+pushes != 0 {
		t.Fatalf("expected the vault left alone, got %d marks, %d pulls, %d pushes", marks, pulls, pushes)
	}
	if got := tracker.Syncs(); got != 1 {
		t.Fatalf("expected the beads half to run anyway, got %d cycles", got)
	}

	if !report.At.IsZero() {
		t.Fatalf("expected no time to be recorded for a host that is not level, got %s", report.At)
	}
	note, err := tracker.Note(context.Background(), application.LastSyncKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	if note != "" {
		t.Fatalf("expected nothing recorded under host.vps.last_sync, got %q", note)
	}
	if len(report.Blocked) != 2 {
		t.Fatalf("expected the report to hold what blocked it, got %v", report.Blocked)
	}
	if report.Quiet() {
		t.Fatal("expected a blocked sync not to be called quiet")
	}
	if said := report.String(); !strings.Contains(said, "seats/mayor/ledger.md") || !strings.Contains(said, "beads synced") {
		t.Fatalf("expected the report to name the files and say beads were synced, got %q", said)
	}
}

func TestABlockedVaultHasAStatusOfItsOwn(t *testing.T) {
	for _, taken := range []int{0, 1, 2, 3, 4} {
		if application.VaultBlockedExit == taken {
			t.Fatalf("expected a status distinct from a plain failure and from bd's own, got %d", taken)
		}
	}
}

func TestExitStatusSaysWhatStoppedMw(t *testing.T) {
	if got := application.ExitStatus(nil); got != 0 {
		t.Fatalf("expected nothing wrong to leave with 0, got %d", got)
	}
	if got := application.ExitStatus(errors.New("something else went wrong")); got != 1 {
		t.Fatalf("expected an ordinary failure to leave with 1, got %d", got)
	}
	for code, want := range map[int]int{0: 1, 1: 1, 2: 2, 3: 3, 4: 4} {
		if got := application.ExitStatus(&application.SyncHalt{Code: code}); got != want {
			t.Fatalf("expected a halt on %d to leave with %d, got %d", code, want, got)
		}
	}
	blocked := &application.VaultBlocked{Host: "vps", Files: []string{"seats/mayor/ledger.md"}}
	if got := application.ExitStatus(fmt.Errorf("dispatching on vps: %w", blocked)); got != application.VaultBlockedExit {
		t.Fatalf("expected a blocked vault to leave with %d even when it is wrapped, got %d", application.VaultBlockedExit, got)
	}
}

func TestALocalNetworkFaultHasAStatusOfItsOwn(t *testing.T) {
	for _, taken := range []int{0, 1, 2, 3, 4, application.VaultBlockedExit, application.MillhandUpExit, application.WatchWakeExit} {
		if application.NetworkFaultExit == taken {
			t.Fatalf("expected a status distinct from every other mw leaves with, got %d", taken)
		}
	}
	fault := &application.LocalNetworkFault{Said: "Could not resolve host: github.com", Tries: 3}
	if got := application.ExitStatus(fmt.Errorf("dispatching: %w", fault)); got != application.NetworkFaultExit {
		t.Fatalf("expected a local network fault to leave with %d, got %d", application.NetworkFaultExit, got)
	}
	if want := "local network fault: Could not resolve host: github.com; nothing dispatched"; fault.Line() != want {
		t.Fatalf("expected the line %q, got %q", want, fault.Line())
	}
}

// A name that could not be resolved is still whatever failed underneath, so a
// sync run by hand leaves with the status it always did.
func TestAnUnresolvedNameKeepsTheHaltUnderneathItsExitCode(t *testing.T) {
	halted := &application.NameNotResolved{Said: "no such host", Err: &application.SyncHalt{Code: 3}}
	if got := application.ExitStatus(halted); got != 3 {
		t.Fatalf("expected the halt underneath to decide the status, got %d", got)
	}
	if got := application.ExitStatus(&application.NameNotResolved{Said: "no such host"}); got != 1 {
		t.Fatalf("expected a name that could not be resolved, run by hand, to be a plain failure, got %d", got)
	}
}

func TestSyncStopsWhenBeadsHaltsEvenThoughTheVaultWasBlockedToo(t *testing.T) {
	sync, files, tracker := syncing(t)
	files.Dirty = []string{"seats/mayor/ledger.md"}
	tracker.SyncExits(2, "bd said so")

	_, err := sync.Run(context.Background())
	halt, stopped := application.Halted(err)
	if !stopped {
		t.Fatalf("expected the beads halt to be what stopped the sync, got %T: %v", err, err)
	}
	if halt.Code != 2 {
		t.Fatalf("expected bd's own exit 2, got %d", halt.Code)
	}
	if got := application.ExitStatus(err); got != 2 {
		t.Fatalf("expected mw to leave with 2, got %d", got)
	}
	if got := tracker.Syncs(); got != 2 {
		t.Fatalf("expected the conflict's one retry even though the vault was blocked, got %d cycles", got)
	}
}

// A merge conflict is the one exit code that gets a retry: TestASyncConflict*
// below covers it. Every other halt is surfaced on the first try.
func TestSyncSurfacesAHaltAndNeverRetriesIt(t *testing.T) {
	for _, halt := range []struct {
		code int
		says []string
	}{
		{4, []string{"stuck", "nothing was pushed"}},
	} {
		sync, _, tracker := syncing(t)
		tracker.SyncExits(halt.code, "bd said so")

		_, err := sync.Run(context.Background())
		if err == nil {
			t.Fatalf("expected exit %d to stop the sync", halt.code)
		}
		for _, want := range append(halt.says, "bd said so") {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("expected the failure of exit %d to say %q, got %q", halt.code, want, err)
			}
		}
		stopped, ok := application.Halted(err)
		if !ok {
			t.Fatalf("expected exit %d to come back as a halt, got %T", halt.code, err)
		}
		if stopped.Code != halt.code {
			t.Fatalf("expected the halt to carry exit %d, got %d", halt.code, stopped.Code)
		}
		if stopped.Transient() {
			t.Fatalf("expected exit %d not to be called transient", halt.code)
		}
		if got := tracker.Syncs(); got != 1 {
			t.Fatalf("expected exit %d to be synced once and never retried, got %d cycles", halt.code, got)
		}
		note, _ := tracker.Note(context.Background(), application.LastSyncKey("vps"))
		if note != "" {
			t.Fatalf("expected a halted sync to record no time, got %q", note)
		}
	}
}

func TestAConflictThatClearsOnRetryIsLevelWithTheNotice(t *testing.T) {
	sync, _, tracker := syncing(t)
	var waited []time.Duration
	sync.Sleep = func(_ context.Context, d time.Duration) error {
		waited = append(waited, d)
		return nil
	}
	tracker.SyncExitsOnce(2, "conflict in the working set")

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("expected the conflict to clear on retry, got %v", err)
	}
	if want := "conflict cleared on retry (bd said: conflict in the working set)"; report.Retried != want {
		t.Fatalf("expected the retry notice %q, got %q", want, report.Retried)
	}
	if !strings.Contains(report.String(), report.Retried) {
		t.Fatalf("expected the printed report to carry the notice, got %q", report.String())
	}
	if !report.At.Equal(level) {
		t.Fatalf("expected the sync to be level at %s, got %s", level, report.At)
	}
	if got := tracker.Syncs(); got != 2 {
		t.Fatalf("expected the conflict retried exactly once, got %d cycles", got)
	}
	if len(waited) != 1 || waited[0] != application.ConflictRetryDelay {
		t.Fatalf("expected one wait of %s before the retry, got %v", application.ConflictRetryDelay, waited)
	}
	note, err := tracker.Note(context.Background(), application.LastSyncKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	if note != level.Format(application.LastSyncFormat) {
		t.Fatalf("expected host.vps.last_sync to be recorded once the retry cleared, got %q", note)
	}
}

func TestAConflictThatDoesNotClearOnRetryHaltsCarryingBothFirstLines(t *testing.T) {
	sync, _, tracker := syncing(t)
	tracker.SyncExitsOnce(2, "first conflict")
	tracker.SyncExits(2, "second conflict")

	_, err := sync.Run(context.Background())
	halt, stopped := application.Halted(err)
	if !stopped {
		t.Fatalf("expected the halt to survive the retry, got %T: %v", err, err)
	}
	if halt.Code != 2 {
		t.Fatalf("expected bd's own exit 2, got %d", halt.Code)
	}
	for _, want := range []string{"first conflict", "second conflict"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected the halt to carry both first lines, missing %q in %q", want, err)
		}
	}
	if got := tracker.Syncs(); got != 2 {
		t.Fatalf("expected exactly one retry, got %d cycles", got)
	}
	note, _ := tracker.Note(context.Background(), application.LastSyncKey("vps"))
	if note != "" {
		t.Fatalf("expected a halt that survives the retry to record no time, got %q", note)
	}
}

func TestSyncCallsALostPushRaceTransient(t *testing.T) {
	sync, _, tracker := syncing(t)
	tracker.SyncExits(3, "")

	_, err := sync.Run(context.Background())
	stopped, ok := application.Halted(err)
	if !ok {
		t.Fatalf("expected exit 3 to come back as a halt, got %v", err)
	}
	if !stopped.Transient() {
		t.Fatal("expected a lost push race to be transient")
	}
	if got := tracker.Syncs(); got != 1 {
		t.Fatalf("expected mw not to retry the tracker's own retries, got %d cycles", got)
	}
}

func TestSyncNeedsAHostAndItsPorts(t *testing.T) {
	files, tracker := &apptest.FakeVaultFiles{}, apptest.NewFakeTracker()
	for what, sync := range map[string]application.Sync{
		"no host":    {Vault: files, Tracker: tracker},
		"no vault":   {Tracker: tracker, Host: "vps"},
		"no tracker": {Vault: files, Host: "vps"},
	} {
		if _, err := sync.Run(context.Background()); err == nil {
			t.Fatalf("expected a sync with %s to be refused", what)
		}
	}
}

func TestLastSyncKeyNamesTheHost(t *testing.T) {
	if got := application.LastSyncKey("vps"); got != "host.vps.last_sync" {
		t.Fatalf("expected host.vps.last_sync, got %q", got)
	}
	if got := application.LastSyncKey("laptop"); got != "host.laptop.last_sync" {
		t.Fatalf("expected host.laptop.last_sync, got %q", got)
	}
}

func TestLedgerMarkIsTheLineTheVaultNeeds(t *testing.T) {
	if application.LedgerMark != "seats/*/ledger.md merge=union" {
		t.Fatalf("expected the ledger mark to be the gitattributes line, got %q", application.LedgerMark)
	}
}

func TestSyncLeavesTheCountsOfItsTicksBesideTheNoteOfWhenItWasLevel(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.Ticks = application.TickLogs{
		Dispatch: heldLog(t, "2026-09-21T09:00:00Z ok: 1 started", "2026-09-21T09:15:00Z failed: no", "2026-09-21T09:30:00Z failed: no"),
	}
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}

	note, err := tracker.Note(context.Background(), application.TicksKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	held := application.ParseHostTicks(note)
	if !held.Dispatch.Known || held.Dispatch.Failed != 2 || held.Millhand.Known {
		t.Fatalf("expected host.vps.ticks to hold 2 failed dispatch runs and nothing of the tick, got %q", note)
	}
	if key := application.TicksKey("vps"); key != "host.vps.ticks" {
		t.Fatalf("expected the key to sit beside host.vps.last_sync, got %q", key)
	}
}

func TestSyncWithNoLogsLeavesNoNoteOfTicks(t *testing.T) {
	sync, _, tracker := syncing(t)
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if note, _ := tracker.Note(context.Background(), application.TicksKey("vps")); note != "" {
		t.Fatalf("expected no note of ticks without a log, got %q", note)
	}
}

func TestSyncLeavesTheCommitOfItsMwBesideTheNoteOfWhenItWasLevel(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.MwCommit = "243b096"
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.MwCommitKey("vps")); got != "243b096" {
		t.Fatalf("expected host.vps.mw_commit to hold the commit, got %q", got)
	}
	if key := application.MwCommitKey("vps"); key != "host.vps.mw_commit" {
		t.Fatalf("expected the key to sit beside host.vps.last_sync, got %q", key)
	}
}

func TestAHostThatKeepsTheOneDatabaseLeavesTheCommitOfItsMwOnEverySync(t *testing.T) {
	sync, _, tracker := keeping(t)
	backedUpAgo(t, tracker, 10*time.Minute)
	sync.MwCommit = "b3273a6"
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.MwCommitKey("vps")); got != "b3273a6" {
		t.Fatalf("expected host.vps.mw_commit to hold the commit, got %q", got)
	}
}

func TestSyncThatKnowsNoCommitLeavesNoNoteOfIt(t *testing.T) {
	sync, _, tracker := syncing(t)
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.MwCommitKey("vps")); got != "" {
		t.Fatalf("expected no note of a commit nobody named, got %q", got)
	}
}

func TestSyncLeavesTheVersionOfItsClaudeCodeForTheHomeToRead(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.Harness = "2.1.300"
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.HarnessKey("vps")); got != "2.1.300" {
		t.Fatalf("expected host.vps.harness to hold the version, got %q", got)
	}
	if key := application.HarnessKey("vps"); key != "host.vps.harness" {
		t.Fatalf("unexpected key %q", key)
	}
}

func TestAHostThatKeepsTheOneDatabaseLeavesTheVersionOfItsClaudeCodeOnEverySync(t *testing.T) {
	sync, _, tracker := keeping(t)
	backedUpAgo(t, tracker, 10*time.Minute)
	sync.Harness = "2.1.322"
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.HarnessKey("vps")); got != "2.1.322" {
		t.Fatalf("expected host.vps.harness to hold the version, got %q", got)
	}
}

func TestSyncThatKnowsNoClaudeCodeLeavesNoNoteOfIt(t *testing.T) {
	sync, _, tracker := syncing(t)
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.HarnessKey("vps")); got != "" {
		t.Fatalf("expected no note of a version nobody named, got %q", got)
	}
}

func TestAHaltWorthAnAlarmNotesItselfForTheOtherHost(t *testing.T) {
	for _, code := range []int{2, 4} {
		sync, _, tracker := syncing(t)
		tracker.SyncExits(code, "bd said so")

		if _, err := sync.Run(context.Background()); err == nil {
			t.Fatalf("expected exit %d to stop the sync", code)
		}
		note, err := tracker.Note(context.Background(), application.SyncHaltKey("vps"))
		if err != nil {
			t.Fatalf("reading the note: %v", err)
		}
		info, ok := application.ParseSyncHalt(note)
		if !ok {
			t.Fatalf("expected a sync-halted note for exit %d, got %q", code, note)
		}
		if !info.At.Equal(level) || !strings.Contains(info.Said, "bd said so") {
			t.Fatalf("expected the note to hold %s and %q, got %+v", level, "bd said so", info)
		}
	}
}

func TestAHaltNotWorthAnAlarmLeavesNoNote(t *testing.T) {
	sync, _, tracker := syncing(t)
	tracker.SyncExits(3, "lost the push race")

	if _, err := sync.Run(context.Background()); err == nil {
		t.Fatal("expected exit 3 to stop the sync")
	}
	if note, _ := tracker.Note(context.Background(), application.SyncHaltKey("vps")); note != "" {
		t.Fatalf("expected no sync-halted note for a lost push race, got %q", note)
	}
}

func TestARepeatedHaltLeavesTheFirstNoteAlone(t *testing.T) {
	sync, _, tracker := syncing(t)
	earlier := level.Add(-time.Hour)
	if err := tracker.SetNote(context.Background(), application.SyncHaltKey("vps"),
		application.FormatSyncHalt(application.SyncHaltInfo{At: earlier, Said: "first conflict"})); err != nil {
		t.Fatalf("writing the earlier note: %v", err)
	}
	tracker.SyncExits(2, "second conflict")

	if _, err := sync.Run(context.Background()); err == nil {
		t.Fatal("expected the halt to stop the sync")
	}
	note, err := tracker.Note(context.Background(), application.SyncHaltKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	info, ok := application.ParseSyncHalt(note)
	if !ok || !info.At.Equal(earlier) || info.Said != "first conflict" {
		t.Fatalf("expected the note to keep naming the first halt, got %+v (ok=%v)", info, ok)
	}
}

func TestALevelSyncClearsTheHaltNote(t *testing.T) {
	sync, _, tracker := syncing(t)
	if err := tracker.SetNote(context.Background(), application.SyncHaltKey("vps"),
		application.FormatSyncHalt(application.SyncHaltInfo{At: level.Add(-time.Hour), Said: "old conflict"})); err != nil {
		t.Fatalf("writing the earlier note: %v", err)
	}

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if note, _ := tracker.Note(context.Background(), application.SyncHaltKey("vps")); note != "" {
		t.Fatalf("expected a level sync to clear the sync-halted note, got %q", note)
	}
}

func TestABlockedVaultDoesNotClearTheHaltNote(t *testing.T) {
	sync, files, tracker := syncing(t)
	files.Dirty = []string{"seats/mayor/ledger.md"}
	if err := tracker.SetNote(context.Background(), application.SyncHaltKey("vps"),
		application.FormatSyncHalt(application.SyncHaltInfo{At: level.Add(-time.Hour), Said: "old conflict"})); err != nil {
		t.Fatalf("writing the earlier note: %v", err)
	}

	if _, err := sync.Run(context.Background()); err == nil {
		t.Fatal("expected a blocked vault to stop the sync from being level")
	}
	if note, _ := tracker.Note(context.Background(), application.SyncHaltKey("vps")); note == "" {
		t.Fatal("expected a sync that is not level to leave the sync-halted note alone")
	}
}

func TestSyncHaltKeyNamesTheHost(t *testing.T) {
	if got := application.SyncHaltKey("vps"); got != "host.vps.sync_halted" {
		t.Fatalf("expected host.vps.sync_halted, got %q", got)
	}
}

func TestFormatAndParseSyncHaltRoundTrip(t *testing.T) {
	info := application.SyncHaltInfo{At: level, Said: "the beads database has a merge conflict"}
	parsed, ok := application.ParseSyncHalt(application.FormatSyncHalt(info))
	if !ok || !parsed.At.Equal(info.At) || parsed.Said != info.Said {
		t.Fatalf("expected the mark to round-trip, got %+v (ok=%v)", parsed, ok)
	}
}

func TestParseSyncHaltRefusesTextWithNoTime(t *testing.T) {
	if _, ok := application.ParseSyncHalt("not a time\nsome text"); ok {
		t.Fatal("expected text with no time on its first line to read as no mark")
	}
	if _, ok := application.ParseSyncHalt(""); ok {
		t.Fatal("expected empty text to read as no mark")
	}
}

func TestRecordSyncHaltIsFreshOnlyOnce(t *testing.T) {
	marker := apptest.NewFakeSyncHaltMarker()
	halt := &application.SyncHalt{Code: 2, Said: "conflict"}

	if fresh := application.RecordSyncHalt(context.Background(), marker, halt, level); !fresh {
		t.Fatal("expected the first halt to be fresh")
	}
	if fresh := application.RecordSyncHalt(context.Background(), marker, halt, level.Add(time.Minute)); fresh {
		t.Fatal("expected a second halt to not be fresh")
	}
	info, there, err := marker.Read(context.Background())
	if err != nil || !there {
		t.Fatalf("expected the marker to hold the first halt, got %+v, there=%v, err=%v", info, there, err)
	}
	if !info.At.Equal(level) {
		t.Fatalf("expected the marker to keep naming the first halt at %s, got %s", level, info.At)
	}
}

func TestRecordSyncHaltIgnoresAHaltNotWorthAnAlarm(t *testing.T) {
	marker := apptest.NewFakeSyncHaltMarker()
	if fresh := application.RecordSyncHalt(context.Background(), marker, &application.SyncHalt{Code: 3}, level); fresh {
		t.Fatal("expected a lost push race not to be recorded")
	}
	if fresh := application.RecordSyncHalt(context.Background(), marker, errors.New("not a halt"), level); fresh {
		t.Fatal("expected an ordinary error not to be recorded")
	}
	if fresh := application.RecordSyncHalt(context.Background(), nil, &application.SyncHalt{Code: 2}, level); fresh {
		t.Fatal("expected a nil marker never to be called fresh")
	}
	if _, there, _ := marker.Read(context.Background()); there {
		t.Fatal("expected nothing recorded")
	}
}

func TestClearSyncHaltRemovesTheMarker(t *testing.T) {
	marker := apptest.NewFakeSyncHaltMarker()
	application.RecordSyncHalt(context.Background(), marker, &application.SyncHalt{Code: 2, Said: "x"}, level)

	application.ClearSyncHalt(context.Background(), marker)
	if _, there, _ := marker.Read(context.Background()); there {
		t.Fatal("expected the marker to be cleared")
	}
	// A nil marker must not panic.
	application.ClearSyncHalt(context.Background(), nil)
}

func TestASyncThatCannotReadALogStillSyncs(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.Ticks = application.TickLogs{Dispatch: &apptest.FakeTickLog{ReadErr: errors.New("unreadable")}}
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("expected a log nobody can read not to stop a sync, got %v", err)
	}
	if got := tracker.Syncs(); got != 1 {
		t.Fatalf("expected one cycle, got %d", got)
	}
}

func TestASyncAsksTheTrackerToCollectWhenItHasNeverAsked(t *testing.T) {
	sync, _, tracker := syncing(t)

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if !report.GCed {
		t.Fatal("expected a host that has never asked before to ask this time")
	}
	if got := tracker.GCs(); got != 1 {
		t.Fatalf("expected one collection, got %d", got)
	}
	if got := tracker.Repacked(); got != 1 {
		t.Fatalf("expected the due collection to also carry the git-remote-cache repack, got %d", got)
	}
	note, err := tracker.Note(context.Background(), application.LastGCKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	if note != level.Format(application.LastSyncFormat) {
		t.Fatalf("expected host.vps.last_gc to be %q, got %q", level.Format(application.LastSyncFormat), note)
	}
}

func TestASyncDoesNotAskTheTrackerToCollectBeforeItsCadence(t *testing.T) {
	sync, _, tracker := syncing(t)
	if err := tracker.SetNote(context.Background(), application.LastGCKey("vps"),
		level.Add(-time.Hour).UTC().Format(application.LastSyncFormat)); err != nil {
		t.Fatalf("seeding the last collection: %v", err)
	}

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if report.GCed {
		t.Fatal("expected a host that collected an hour ago not to ask again before its cadence")
	}
	if got := tracker.GCs(); got != 0 {
		t.Fatalf("expected no collection, got %d", got)
	}
	if got := tracker.Repacked(); got != 0 {
		t.Fatalf("expected a GC held back by its cadence to carry no repack either, got %d", got)
	}
}

func TestASyncAsksTheTrackerToCollectOncePastItsCadence(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.GCInterval = time.Hour
	if err := tracker.SetNote(context.Background(), application.LastGCKey("vps"),
		level.Add(-2*time.Hour).UTC().Format(application.LastSyncFormat)); err != nil {
		t.Fatalf("seeding the last collection: %v", err)
	}

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if !report.GCed {
		t.Fatal("expected a host past its cadence to ask again")
	}
	if got := tracker.GCs(); got != 1 {
		t.Fatalf("expected one collection, got %d", got)
	}
}

// TestASyncChecksPackCountsEvenWhenGCIsNotDue is mw-gq6.104's friction: the
// Dolt git-remote-cache grows on every sync, far faster than the once-a-day
// GC can keep up, so every sync asks the tracker to check it — not only the
// syncs that happen to fall on the daily GC's own cadence.
func TestASyncChecksPackCountsEvenWhenGCIsNotDue(t *testing.T) {
	sync, _, tracker := syncing(t)
	if err := tracker.SetNote(context.Background(), application.LastGCKey("vps"),
		level.Add(-time.Hour).UTC().Format(application.LastSyncFormat)); err != nil {
		t.Fatalf("seeding the last collection: %v", err)
	}

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if report.GCed {
		t.Fatal("expected a host that collected an hour ago not to ask again before its cadence")
	}
	if got := tracker.GCs(); got != 0 {
		t.Fatalf("expected no collection, got %d", got)
	}
	if got := tracker.PackChecks(); got != 1 {
		t.Fatalf("expected the not-due sync to still check the git-remote-cache pack counts, got %d", got)
	}
}

// A backup remote that has stopped answering (mw-gq6.449: the dolt pull said
// "Blob not found" from 2026-10-05) must not starve the collection: the
// database the factory runs on went ten days without one and passed its budget.
func TestAHaltedRemoteDoesNotStarveTheCollectionWhenItIsDue(t *testing.T) {
	cases := map[string]func(*testing.T) (application.Sync, *apptest.FakeTracker){
		"a host that keeps the one database": func(t *testing.T) (application.Sync, *apptest.FakeTracker) {
			sync, _, tracker := keeping(t)
			return sync, tracker
		},
		"a host whose beads cycle is the sync": func(t *testing.T) (application.Sync, *apptest.FakeTracker) {
			sync, _, tracker := syncing(t)
			return sync, tracker
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			sync, tracker := build(t)
			tracker.SyncErr = errors.New("dolt pull: Blob not found")
			if err := tracker.SetNote(context.Background(), application.LastGCKey("vps"),
				level.Add(-2*application.DefaultGCInterval).UTC().Format(application.LastSyncFormat)); err != nil {
				t.Fatalf("seeding the last collection: %v", err)
			}

			report, _ := sync.Run(context.Background())

			if got := tracker.GCs(); got != 1 {
				t.Fatalf("expected one collection although the remote failed, got %d", got)
			}
			if !report.GCed {
				t.Fatal("expected the report to say the collection ran")
			}
			if got, want := note(t, tracker, application.LastGCKey("vps")), level.Format(application.LastSyncFormat); got != want {
				t.Fatalf("expected host.vps.last_gc to be %q, got %q", want, got)
			}
		})
	}
}

func TestAHaltedRemoteDoesNotRunACollectionThatIsNotDue(t *testing.T) {
	cases := map[string]func(*testing.T) (application.Sync, *apptest.FakeTracker){
		"a host that keeps the one database": func(t *testing.T) (application.Sync, *apptest.FakeTracker) {
			sync, _, tracker := keeping(t)
			return sync, tracker
		},
		"a host whose beads cycle is the sync": func(t *testing.T) (application.Sync, *apptest.FakeTracker) {
			sync, _, tracker := syncing(t)
			return sync, tracker
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			sync, tracker := build(t)
			tracker.SyncErr = errors.New("dolt pull: Blob not found")
			if err := tracker.SetNote(context.Background(), application.LastGCKey("vps"),
				level.Add(-time.Hour).UTC().Format(application.LastSyncFormat)); err != nil {
				t.Fatalf("seeding the last collection: %v", err)
			}

			report, _ := sync.Run(context.Background())

			if got := tracker.GCs(); got != 0 || report.GCed {
				t.Fatalf("expected no collection an hour after the last, got %d (GCed=%v)", got, report.GCed)
			}
		})
	}
}

// A vault with uncommitted work skips the vault half, not the beads half, and
// the beads database still wants its collection.
func TestABlockedVaultDoesNotStarveTheCollection(t *testing.T) {
	sync, files, tracker := syncing(t)
	files.Dirty = []string{"notes.md"}

	report, err := sync.Run(context.Background())
	if _, blocked := err.(*application.VaultBlocked); !blocked {
		t.Fatalf("expected the vault to be blocked, got %v", err)
	}
	if got := tracker.GCs(); got != 1 || !report.GCed {
		t.Fatalf("expected the collection to run on a blocked vault, got %d (GCed=%v)", got, report.GCed)
	}
}

func TestASyncThatCannotCollectStillSucceeds(t *testing.T) {
	sync, _, tracker := syncing(t)
	tracker.GCErr = errors.New("no space to write a compacted commit")

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("expected a failed collection not to stop a sync, got %v", err)
	}
	if report.GCed {
		t.Fatal("expected a failed collection not to be reported as one")
	}
	if !strings.Contains(report.String(), "beads synced") {
		t.Fatalf("expected the sync to still report as synced, got %q", report.String())
	}
}

// span is when one beads cycle a delayedTracker ran started and ended.
type span struct{ start, end time.Time }

// delayedTracker wraps a FakeTracker but makes each Sync cycle take a
// measurable amount of real time, without holding the fake's own lock while
// it waits, and records when each cycle started and ended — so that a test of
// Sync.Lock can tell whether two callers' beads cycles overlapped, rather than
// only whether both got through.
type delayedTracker struct {
	*apptest.FakeTracker
	delay time.Duration

	mu     stdsync.Mutex
	cycles []span
}

func (d *delayedTracker) Sync(ctx context.Context) error {
	start := time.Now()
	time.Sleep(d.delay)
	err := d.FakeTracker.Sync(ctx)
	d.mu.Lock()
	d.cycles = append(d.cycles, span{start: start, end: time.Now()})
	d.mu.Unlock()
	return err
}

func TestTwoSyncsOnOneHostNeverInterleaveTheirBeadsCycle(t *testing.T) {
	lockDir := t.TempDir()
	lock := hostlock.New(lockDir, hostlock.WithPoll(5*time.Millisecond))
	tracker := &delayedTracker{FakeTracker: apptest.NewFakeTracker(), delay: 100 * time.Millisecond}

	newSync := func() application.Sync {
		return application.Sync{
			Vault:   &apptest.FakeVaultFiles{},
			Tracker: tracker,
			Host:    "vps",
			Lock:    lock,
			Now:     func() time.Time { return level },
		}
	}

	var wg stdsync.WaitGroup
	reports := make([]application.SyncReport, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			reports[i], errs[i] = newSync().Run(context.Background())
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		if !reports[i].At.Equal(level) {
			t.Fatalf("sync %d: expected to end level at %s, got %+v", i, level, reports[i])
		}
	}
	if got := tracker.FakeTracker.Syncs(); got != 2 {
		t.Fatalf("expected exactly two beads cycles, got %d", got)
	}
	if len(tracker.cycles) != 2 {
		t.Fatalf("expected two cycles recorded, got %d", len(tracker.cycles))
	}
	first, second := tracker.cycles[0], tracker.cycles[1]
	if first.start.Before(second.end) && second.start.Before(first.end) {
		t.Fatalf("expected the two cycles not to overlap, got %+v and %+v", first, second)
	}

	note, err := tracker.Note(context.Background(), application.LastSyncKey("vps"))
	if err != nil {
		t.Fatalf("reading the note: %v", err)
	}
	if note != level.UTC().Format(application.LastSyncFormat) {
		t.Fatalf("expected host.vps.last_sync to be %q, got %q", level.UTC().Format(application.LastSyncFormat), note)
	}
	if halted, _ := tracker.Note(context.Background(), application.SyncHaltKey("vps")); halted != "" {
		t.Fatalf("expected no halt, and so no restore, got %q", halted)
	}
}

// delayedVault wraps a FakeVaultFiles but makes each Pull take a measurable
// amount of real time and records when each one started and ended, so that a
// test can tell whether two syncs' vault pulls overlapped.
type delayedVault struct {
	*apptest.FakeVaultFiles
	delay time.Duration

	mu    stdsync.Mutex
	pulls []span
}

func (d *delayedVault) Pull(ctx context.Context) (int, error) {
	start := time.Now()
	time.Sleep(d.delay)
	n, err := d.FakeVaultFiles.Pull(ctx)
	d.mu.Lock()
	d.pulls = append(d.pulls, span{start: start, end: time.Now()})
	d.mu.Unlock()
	return n, err
}

func TestTwoSyncsOnOneHostNeverInterleaveTheirVaultPulls(t *testing.T) {
	lock := hostlock.New(t.TempDir(), hostlock.WithPoll(5*time.Millisecond))
	vault := &delayedVault{FakeVaultFiles: &apptest.FakeVaultFiles{}, delay: 100 * time.Millisecond}

	var wg stdsync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = application.Sync{
				Vault:   vault,
				Tracker: apptest.NewFakeTracker(),
				Host:    "vps",
				Lock:    lock,
				Now:     func() time.Time { return level },
			}.Run(context.Background())
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
	}
	if len(vault.pulls) != 2 {
		t.Fatalf("expected two vault pulls, got %d", len(vault.pulls))
	}
	first, second := vault.pulls[0], vault.pulls[1]
	if first.start.Before(second.end) && second.start.Before(first.end) {
		t.Fatalf("expected the two vault pulls not to overlap, got %+v and %+v", first, second)
	}
}

func TestASyncLockHeldPastItsBoundNamesTheLockFile(t *testing.T) {
	lockDir := t.TempDir()
	holding, err := hostlock.New(lockDir, hostlock.WithWait(50*time.Millisecond), hostlock.WithPoll(5*time.Millisecond)).
		Take(context.Background())
	if err != nil {
		t.Fatalf("taking the lock to hold it: %v", err)
	}
	defer holding()

	sync, _, _ := syncing(t)
	sync.Lock = hostlock.New(lockDir, hostlock.WithWait(50*time.Millisecond), hostlock.WithPoll(5*time.Millisecond))

	_, err = sync.Run(context.Background())
	if err == nil {
		t.Fatal("expected a sync to fail while another already holds this host's sync lock")
	}
	if want := filepath.Join(lockDir, hostlock.File); !strings.Contains(err.Error(), want) {
		t.Fatalf("expected the failure to name the lock file %q, got %q", want, err)
	}
}

func TestSyncQueuesAStampOfTheVaultsPushedHead(t *testing.T) {
	sync, files, _ := syncing(t)
	stamps := apptest.NewFakeStampQueue()
	sync.Stamps = stamps
	files.Outgoing = 2
	files.HeadSHA = "0123456789abcdef0123456789abcdef01234567"
	files.BranchName = "main"
	files.HeadTitle = "vault: the day's ledgers"

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if report.Pushed != 2 || report.StampNote != "" {
		t.Fatalf("expected 2 pushed and no stamp note, got %+v", report)
	}
	pending, err := stamps.Pending(context.Background())
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected one pending stamp, got %v, %v", pending, err)
	}
	got := pending[0].Stamp
	if got.Rig != "vault" || got.Branch != "main" || got.Commit != files.HeadSHA ||
		got.Story != "" || got.Title != "vault: the day's ledgers" || got.Host != "vps" || !got.At.Equal(level) {
		t.Fatalf("expected the vault's head stamped, got %+v", got)
	}
}

func TestSyncThatPushesNothingQueuesNoStamp(t *testing.T) {
	sync, files, _ := syncing(t)
	stamps := apptest.NewFakeStampQueue()
	sync.Stamps = stamps
	files.Incoming = 3
	files.HeadSHA = "0123456789abcdef0123456789abcdef01234567"

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if pending, _ := stamps.Pending(context.Background()); len(pending) != 0 {
		t.Fatalf("expected no stamp when nothing was pushed, got %v", pending)
	}
}

func TestAStampQueueThatFailsNeitherFailsTheSyncNorChangesWhatItPushed(t *testing.T) {
	sync, files, _ := syncing(t)
	stamps := apptest.NewFakeStampQueue()
	stamps.AppendErr = errors.New("disk full")
	sync.Stamps = stamps
	files.Outgoing = 2
	files.HeadSHA = "0123456789abcdef0123456789abcdef01234567"

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("expected the sync to stand, got %v", err)
	}
	if report.Pushed != 2 {
		t.Fatalf("expected the push count to stay 2, got %d", report.Pushed)
	}
	if !strings.Contains(report.StampNote, "disk full") || !strings.Contains(report.String(), "chain stamp: not queued") {
		t.Fatalf("expected the error noted on the report, got %q / %s", report.StampNote, report)
	}
}

func TestAVaultHeadThatCannotBeReadIsNotedAndNothingIsQueued(t *testing.T) {
	sync, files, _ := syncing(t)
	stamps := apptest.NewFakeStampQueue()
	sync.Stamps = stamps
	files.Outgoing = 1
	files.HeadErr = errors.New("no head")

	report, err := sync.Run(context.Background())
	if err != nil || report.Pushed != 1 || !strings.Contains(report.StampNote, "no head") {
		t.Fatalf("expected a noted head error and the sync standing, got %+v, %v", report, err)
	}
	if pending, _ := stamps.Pending(context.Background()); len(pending) != 0 {
		t.Fatalf("expected nothing queued, got %v", pending)
	}
}

func TestSyncCommitsTheMarkItWroteBeforeItPulls(t *testing.T) {
	sync, files, _ := syncing(t)
	files.Marked = true

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	commits := files.Commits()
	if len(commits) != 1 || len(commits[0].Paths) != 1 || commits[0].Paths[0] != application.LedgerAttributesFile {
		t.Fatalf("expected the mark committed alone, got %+v", commits)
	}

	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing again: %v", err)
	}
	if got := len(files.Commits()); got != 1 {
		t.Fatalf("expected a marked vault to be committed nothing, got %d commits", got)
	}
}

// A make that outlived a home move leaves the cloud's files uncommitted in the
// vault of a host that is not home: the sync commits them as found, so that
// the vault is clean, the home's commits come in and nothing keeps refusing
// (mw-gq6.1180).
func TestSyncPutsBackTheCloudFilesOfAHostThatIsNotHome(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	files.Incoming = 1
	files.Dirty = []string{"hosts/vultr/cloud.json", "hosts/vultr/cloud6.tfstate.age"}

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("expected the cloud files of a host that is not home not to block the sync, got %v", err)
	}
	if report.Pulled != 1 {
		t.Fatalf("expected the home's commit to be pulled, got %+v", report)
	}
	if len(report.Blocked) != 0 || len(files.Dirty) != 0 {
		t.Fatalf("expected the vault left clean, got blocked %v and dirty %v", report.Blocked, files.Dirty)
	}
	commits := files.Commits()
	if len(commits) != 1 || len(commits[0].Paths) != 2 {
		t.Fatalf("expected one commit of both cloud files, got %+v", commits)
	}
}

func TestSyncLeavesTheCloudFilesOfTheHomeAlone(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Host = "laptop"
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	files.Dirty = []string{"hosts/vultr/cloud.json"}

	_, err := sync.Run(context.Background())
	if _, blocked := application.Blocked(err); !blocked {
		t.Fatalf("expected the home's own cloud file to block the vault half, got %v", err)
	}
	if len(files.Commits()) != 0 {
		t.Fatalf("expected nothing committed, got %+v", files.Commits())
	}
}

// A cloud file left uncommitted on the home by a check or make that was cut
// short, with no check or make running now, is the home's own book as it was
// written: the sync commits it as found, holding the cloud's lock while it does
// so, so that nothing is blocked for as long as the file stays (mw-gq6.1185).
func TestSyncCommitsTheCloudFilesOfTheHomeWhenNoCheckIsRunning(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Host = "laptop"
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	held, released := 0, 0
	sync.CloudLock = func(context.Context) (func(), bool, error) {
		held++
		return func() { released++ }, true, nil
	}
	files.Dirty = []string{"hosts/vultr/cloud.json"}

	report, err := sync.Run(context.Background())
	if err != nil {
		t.Fatalf("expected the home's cloud file, with no check running, not to block the sync, got %v", err)
	}
	if len(report.Blocked) != 0 || len(files.Dirty) != 0 {
		t.Fatalf("expected the vault left clean, got blocked %v and dirty %v", report.Blocked, files.Dirty)
	}
	if commits := files.Commits(); len(commits) != 1 || len(commits[0].Paths) != 1 || commits[0].Paths[0] != "hosts/vultr/cloud.json" {
		t.Fatalf("expected the cloud file committed alone, got %+v", commits)
	}
	if held != 1 || released != 1 {
		t.Fatalf("expected the cloud's lock taken and let go once, got %d and %d", held, released)
	}
}

// With a check or make running the file is its own, to be committed by its next
// write: the sync leaves it, and the vault half waits as before.
func TestSyncLeavesTheCloudFilesOfTheHomeWhileACheckIsRunning(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Host = "laptop"
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	sync.CloudLock = func(context.Context) (func(), bool, error) { return func() {}, false, nil }
	files.Dirty = []string{"hosts/vultr/cloud.json"}

	_, err := sync.Run(context.Background())
	if _, blocked := application.Blocked(err); !blocked {
		t.Fatalf("expected the file of a running check to block the vault half, got %v", err)
	}
	if len(files.Commits()) != 0 {
		t.Fatalf("expected nothing committed, got %+v", files.Commits())
	}
}

// A lock that cannot be asked about leaves the file alone: nobody is sure that
// no check is running.
func TestSyncLeavesTheCloudFilesOfTheHomeWhenTheLockCannotBeAsked(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Host = "laptop"
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	sync.CloudLock = func(context.Context) (func(), bool, error) { return nil, false, errors.New("no state dir") }
	files.Dirty = []string{"hosts/vultr/cloud.json"}

	_, err := sync.Run(context.Background())
	if _, blocked := application.Blocked(err); !blocked || len(files.Commits()) != 0 {
		t.Fatalf("expected the file left and the vault half blocked, got %v and %+v", err, files.Commits())
	}
}

func TestSyncLeavesACloudFileBesideOtherDirtyFilesAlone(t *testing.T) {
	sync, files, _ := syncing(t)
	sync.Home = &apptest.FakeHomeFile{Text: "laptop 2026-11-12T23:31:00Z mayor\n"}
	files.Dirty = []string{"hosts/vultr/cloud.json", "seats/mayor/ledger.md"}

	_, err := sync.Run(context.Background())
	blocked, ok := application.Blocked(err)
	if !ok || len(blocked.Files) != 1 || blocked.Files[0] != "seats/mayor/ledger.md" {
		t.Fatalf("expected only the ledger to block, got %v", err)
	}
	if commits := files.Commits(); len(commits) != 1 || commits[0].Paths[0] != "hosts/vultr/cloud.json" {
		t.Fatalf("expected the cloud file alone committed, got %+v", commits)
	}
}

// A rebase stopped in the vault with nothing listed as changed (the status is
// clean) is damage all the same: the sync names it and does not pull onto the
// half-way checkout (mw-gq6.1206).
func TestASyncOnAStoppedRebaseWithACleanStatusNamesItAndDoesNotPull(t *testing.T) {
	sync, files, _ := syncing(t)
	files.Damaged = application.VaultDamage{Rebasing: true}
	files.Incoming = 2

	report, err := sync.Run(context.Background())
	blocked, ok := application.Blocked(err)
	if !ok {
		t.Fatalf("expected the vault to be blocked, got %v", err)
	}
	if !report.Damage.Rebasing || !blocked.Damage.Rebasing {
		t.Errorf("expected the stopped rebase on the report and the refusal, got %+v / %+v", report.Damage, blocked.Damage)
	}
	if files.PullTries() != 0 {
		t.Errorf("expected no pull onto a stopped rebase, got %d", files.PullTries())
	}
	if report.Quiet() {
		t.Errorf("a sync that found a stopped rebase is not quiet: %s", report)
	}
	if got := err.Error(); !strings.Contains(got, "rebase") || strings.Contains(got, "0 files") {
		t.Errorf("expected the refusal to name the rebase and no files, got %q", got)
	}
	if got := report.String(); !strings.Contains(got, "rebase") || strings.Contains(got, "0 files") {
		t.Errorf("expected the report to name the rebase and no files, got %q", got)
	}
}

// A vault whose damage cannot be read is judged sound, as before.
func TestASyncWhoseDamageCannotBeReadGoesOnToPull(t *testing.T) {
	sync, files, _ := syncing(t)
	files.DamageErr = errors.New("git is slow")
	files.Incoming = 1

	report, err := sync.Run(context.Background())
	if err != nil || report.Pulled != 1 {
		t.Fatalf("expected a pull, got %+v / %v", report, err)
	}
}

func TestSyncLeavesAFingerprintOfEachAfterLandingLineNotTheLine(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.AfterLanding = func() (map[string]string, error) {
		return map[string]string{"lampas": "npm ci && npm run build", "postern": "", "millwright": "make build"}, nil
	}
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	got := note(t, tracker, application.AfterLandingKey("vps"))
	if key := application.AfterLandingKey("vps"); key != "host.vps.after_landing" {
		t.Fatalf("unexpected key %q", key)
	}
	fingerprints := application.ParseAfterLandingFingerprints(got)
	if len(fingerprints) != 2 || fingerprints["lampas"] == "" || fingerprints["millwright"] == "" {
		t.Fatalf("expected fingerprints for lampas and millwright only, got %q", got)
	}
	if strings.Contains(got, "npm") || strings.Contains(got, "make build") {
		t.Fatalf("the line itself must never be published, got %q", got)
	}
}

func TestAHostThatKeepsTheOneDatabaseLeavesTheFingerprintsOnEverySync(t *testing.T) {
	sync, _, tracker := keeping(t)
	backedUpAgo(t, tracker, 10*time.Minute)
	sync.AfterLanding = func() (map[string]string, error) { return map[string]string{"lampas": "x"}, nil }
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := application.ParseAfterLandingFingerprints(note(t, tracker, application.AfterLandingKey("vps"))); got["lampas"] == "" {
		t.Fatalf("expected a fingerprint for lampas, got %v", got)
	}
}

func TestSyncTakesBackTheFingerprintsOfAHostThatNowHasNoAfterLandingLine(t *testing.T) {
	sync, _, tracker := syncing(t)
	if err := tracker.SetNote(context.Background(), application.AfterLandingKey("vps"), "lampas abc\n"); err != nil {
		t.Fatal(err)
	}
	sync.AfterLanding = func() (map[string]string, error) { return map[string]string{}, nil }
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.AfterLandingKey("vps")); got != "" {
		t.Fatalf("expected the old fingerprints gone, got %q", got)
	}
}

func TestSyncLeavesTheFingerprintsAloneWhenTheConfigCannotBeRead(t *testing.T) {
	sync, _, tracker := syncing(t)
	if err := tracker.SetNote(context.Background(), application.AfterLandingKey("vps"), "lampas abc\n"); err != nil {
		t.Fatal(err)
	}
	sync.AfterLanding = func() (map[string]string, error) { return nil, errors.New("bad toml") }
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.AfterLandingKey("vps")); got != "lampas abc\n" {
		t.Fatalf("expected the old fingerprints kept, got %q", got)
	}
}

func TestSyncThatKnowsNoAfterLandingLinesLeavesNoNoteOfThem(t *testing.T) {
	sync, _, tracker := syncing(t)
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("syncing: %v", err)
	}
	if got := note(t, tracker, application.AfterLandingKey("vps")); got != "" {
		t.Fatalf("expected no note, got %q", got)
	}
}

func TestSyncLeavesAFingerprintOfEachAfterLandingLimitAndDeployStepNotTheValue(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.AfterLanding = func() (map[string]string, error) { return map[string]string{"lampas": "x"}, nil }
	sync.AfterLandingTables = func() (map[string]map[string]string, error) {
		return map[string]map[string]string{
			application.AfterLandingLimitTable:      {"lampas": "20m0s"},
			application.AfterLandingDeployStepTable: {"lampas": "3"},
		}, nil
	}
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := note(t, tracker, application.AfterLandingKey("vps"))
	tables := application.ParseAfterLandingTableFingerprints(got)
	for _, table := range application.AfterLandingTableNames {
		if len(tables[table]["lampas"]) != 64 {
			t.Errorf("expected a sha256 for %s, got %q", table, got)
		}
	}
	if strings.Contains(got, "20m") {
		t.Errorf("the value itself must not be left: %q", got)
	}
	if application.ParseAfterLandingFingerprints(got)["lampas"] == "" {
		t.Errorf("the line's fingerprint must stay: %q", got)
	}
}

func TestSyncLeavesAnExplicitNoneForARigNamedWithNoValueInATable(t *testing.T) {
	sync, _, tracker := syncing(t)
	sync.AfterLanding = func() (map[string]string, error) { return map[string]string{"lampas": "x"}, nil }
	sync.AfterLandingTables = func() (map[string]map[string]string, error) {
		return map[string]map[string]string{
			application.AfterLandingLimitTable:      {"lampas": ""},
			application.AfterLandingDeployStepTable: {"lampas": "3"},
		}, nil
	}
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	tables := application.ParseAfterLandingTableFingerprints(note(t, tracker, application.AfterLandingKey("vps")))
	if got := tables[application.AfterLandingLimitTable]["lampas"]; got != application.AfterLandingNoValue {
		t.Errorf("expected the marker for a rig with no limit, got %q", got)
	}
	if got := tables[application.AfterLandingDeployStepTable]["lampas"]; len(got) != 64 {
		t.Errorf("expected a sha256 for the step, got %q", got)
	}
}
