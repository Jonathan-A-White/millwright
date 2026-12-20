package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// blockedSyncing is a sync on a vault with one uncommitted tracked file, a
// mark of its own, and a clock the test moves.
func blockedSyncing(t *testing.T) (application.Sync, *apptest.FakeVaultFiles, *apptest.FakeVaultBlockedMarker, *time.Time) {
	t.Helper()
	sync, files, _ := syncing(t)
	mark := &apptest.FakeVaultBlockedMarker{}
	now := level
	sync.Now = func() time.Time { return now }
	sync.BlockedMark = mark
	files.Dirty = []string{"seats/mayor/ledger.md"}
	return sync, files, mark, &now
}

func runBlocked(t *testing.T, sync application.Sync) (application.SyncReport, *application.VaultBlocked) {
	t.Helper()
	report, err := sync.Run(context.Background())
	blocked, ok := application.Blocked(err)
	if !ok {
		t.Fatalf("expected the vault to be blocked, got %v", err)
	}
	return report, blocked
}

// mw-gq6.2081: the first refusal on an uncommitted file is most often a sibling
// mid-edit; the full check of the object store (minutes on a big vault, under
// the sync lock) waits for a refusal that stands.
func TestTheFirstBlockedSyncDoesNotAskTheFullCheckAndNamesTheFile(t *testing.T) {
	sync, files, _, _ := blockedSyncing(t)
	files.Damaged = application.VaultDamage{Corrupt: "missing tree b447c73f"}

	_, blocked := runBlocked(t, sync)

	if files.DamageReads() != 0 {
		t.Errorf("expected no full check on the first refusal, got %d", files.DamageReads())
	}
	if files.QuickDamageReads() != 1 {
		t.Errorf("expected the cheap read once, got %d", files.QuickDamageReads())
	}
	if blocked.Damage.Any() {
		t.Errorf("expected no damage said on the first refusal, got %+v", blocked.Damage)
	}
	if len(blocked.Files) != 1 || blocked.Files[0] != "seats/mayor/ledger.md" || !strings.Contains(blocked.Error(), "seats/mayor/ledger.md") {
		t.Errorf("expected the refusal to name the file, got %v", blocked)
	}
}

func TestAVaultStillBlockedPastTheWaitAsksTheFullCheckOnceWhileItPasses(t *testing.T) {
	sync, files, mark, now := blockedSyncing(t)

	runBlocked(t, sync) // the first: marks
	if _, held := mark.Held(); !held {
		t.Fatal("expected the first refusal to leave a mark")
	}

	*now = now.Add(application.FullCheckAfterBlocked - time.Second)
	runBlocked(t, sync)
	if files.DamageReads() != 0 {
		t.Fatalf("expected no full check before the wait is out, got %d", files.DamageReads())
	}

	*now = now.Add(2 * time.Second)
	runBlocked(t, sync)
	if files.DamageReads() != 1 {
		t.Fatalf("expected the full check once the refusal has stood past the wait, got %d", files.DamageReads())
	}
	if got, _ := mark.Held(); !got.Checked {
		t.Errorf("expected the mark to say the check passed, got %+v", got)
	}

	*now = now.Add(time.Hour)
	runBlocked(t, sync)
	if files.DamageReads() != 1 {
		t.Errorf("expected a check that passed not to be asked again while the refusal stands, got %d", files.DamageReads())
	}
}

func TestAFullCheckThatFindsDamageIsAskedAgainOnTheNextRefusal(t *testing.T) {
	sync, files, mark, now := blockedSyncing(t)
	files.Damaged = application.VaultDamage{Corrupt: "error: packed object c6bf6432 is corrupt"}

	runBlocked(t, sync)
	*now = now.Add(application.FullCheckAfterBlocked)
	report, blocked := runBlocked(t, sync)
	if !blocked.Damage.Any() || !report.Damage.Any() || !strings.Contains(blocked.Damage.Corrupt, "c6bf6432") {
		t.Fatalf("expected the pack corrupt elsewhere to be named by the later refusal, got %+v / %+v", report.Damage, blocked.Damage)
	}
	if got, _ := mark.Held(); got.Checked {
		t.Errorf("expected a check that found damage not to be marked as passed")
	}
	runBlocked(t, sync)
	if files.DamageReads() != 2 {
		t.Errorf("expected the next refusal to ask again, got %d", files.DamageReads())
	}
}

func TestASyncThatIsNotBlockedClearsTheMark(t *testing.T) {
	sync, files, mark, now := blockedSyncing(t)
	runBlocked(t, sync)
	*now = now.Add(application.FullCheckAfterBlocked)
	runBlocked(t, sync)
	if got, held := mark.Held(); !held || !got.Checked {
		t.Fatalf("expected a checked mark, got %+v (%v)", got, held)
	}

	files.Dirty = nil
	if _, err := sync.Run(context.Background()); err != nil {
		t.Fatalf("expected a sync with nothing in the way to get through, got %v", err)
	}
	if _, held := mark.Held(); held {
		t.Fatal("expected a sync that is not blocked to clear the mark")
	}

	// The next refusal is a first one again: no full check. (The fake has no
	// cheap read of a stopped rebase, so a clean sync asked its whole read.)
	before := files.DamageReads()
	files.Dirty = []string{"seats/mayor/ledger.md"}
	*now = now.Add(time.Hour)
	runBlocked(t, sync)
	if files.DamageReads() != before {
		t.Errorf("expected a new refusal to wait out the wait again, got %d full checks more", files.DamageReads()-before)
	}
}

func TestACorruptHeadTreeAndAStoppedRebaseAreNamedOnTheFirstRefusal(t *testing.T) {
	sync, files, _, _ := blockedSyncing(t)
	files.QuickCorrupt = "fatal: unable to read tree b447c73f"
	_, blocked := runBlocked(t, sync)
	if blocked.Damage.Corrupt != files.QuickCorrupt || files.DamageReads() != 0 {
		t.Errorf("expected the unreadable HEAD tree named with no full check, got %+v (%d full)", blocked.Damage, files.DamageReads())
	}

	sync, files, _, _ = blockedSyncing(t)
	files.Damaged = application.VaultDamage{Rebasing: true}
	_, blocked = runBlocked(t, sync)
	if !blocked.Damage.Rebasing || files.DamageReads() != 0 {
		t.Errorf("expected the stopped rebase named with no full check, got %+v (%d full)", blocked.Damage, files.DamageReads())
	}
}

func TestAMarkThatCannotBeReadOrWrittenNeverFailsTheSync(t *testing.T) {
	sync, files, mark, now := blockedSyncing(t)
	mark.ReadErr = errors.New("no such directory")
	mark.WriteErr = errors.New("read-only file system")
	mark.ClearErr = errors.New("read-only file system")

	runBlocked(t, sync)
	*now = now.Add(time.Hour)
	_, blocked := runBlocked(t, sync)
	if len(blocked.Files) != 1 {
		t.Errorf("expected the refusal still to name the file, got %v", blocked)
	}
	if files.DamageReads() != 0 {
		t.Errorf("expected a mark that cannot be read to count as a first refusal, got %d full checks", files.DamageReads())
	}

	files.Dirty = nil
	files.Incoming = 1
	if report, err := sync.Run(context.Background()); err != nil || report.Pulled != 1 {
		t.Errorf("expected an unclearable mark not to fail a level sync, got %+v / %v", report, err)
	}
}
