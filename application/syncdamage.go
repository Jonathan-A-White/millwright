package application

import (
	"context"
	"time"
)

// FullCheckAfterBlocked is how long a vault must have gone on refusing a sync
// before the whole object store is checked (git fsck): a refusal that clears
// within it was a sibling's edit, not damage, and the check costs minutes under
// the host's sync lock on a big vault (mw-gq6.2081).
const FullCheckAfterBlocked = 3 * time.Minute

// VaultQuickDamageReader is the cheap half of a VaultDamageReader: it says
// whether HEAD's tree can be read and whether a rebase stopped, and leaves the
// rest of the object store unchecked. A sync blocked on files asks it on every
// refusal; the whole read (Damage) waits for a refusal that stands.
type VaultQuickDamageReader interface {
	QuickDamage(ctx context.Context) (VaultDamage, error)
}

// VaultBlockedMark is a host's own note that its vault half was refused: since
// when the refusal has stood without a sync getting through, and whether the
// whole object store was checked and passed meanwhile.
type VaultBlockedMark struct {
	Since   time.Time
	Checked bool
}

// VaultBlockedMarker keeps the VaultBlockedMark in this host's state directory,
// beside its sync lock, and never in a tracked vault file. A mark that cannot
// be read or written changes nothing a sync does but when it checks.
type VaultBlockedMarker interface {
	// Read reports the mark, and whether there is one.
	Read(ctx context.Context) (VaultBlockedMark, bool, error)
	// Write replaces the mark.
	Write(ctx context.Context, mark VaultBlockedMark) error
	// Clear removes the mark; one not there is not an error.
	Clear(ctx context.Context) error
}

// readDamage asks the vault, once a sync is blocked on its files, whether the
// repository is damaged: a corrupt pack or a rebase that stopped makes files read
// as changed that nobody touched, and the refusal must not say they are work to
// commit (mw-gq6.1167). A vault that cannot say leaves the refusal as it was.
//
// The cheap questions (HEAD's tree, a stopped rebase) are asked on every
// refusal. The full check of the object store is asked only once the refusal
// has stood for FullCheckAfterBlocked, and not again after it passed while the
// same refusal stands (mw-gq6.2081). A vault with no cheap read, or a sync with
// no mark to keep, asks the whole read each time, as it always did.
func (s Sync) readDamage(ctx context.Context, report *SyncReport) {
	full, hasFull := s.Vault.(VaultDamageReader)
	quick, hasQuick := s.Vault.(VaultQuickDamageReader)
	if !hasQuick || s.BlockedMark == nil {
		if hasFull {
			if damage, err := full.Damage(ctx); err == nil {
				report.Damage = damage
			}
		}
		return
	}
	damage, err := quick.QuickDamage(ctx)
	if err != nil {
		return
	}
	if damage.Any() {
		report.Damage = damage
		return
	}
	if !hasFull {
		return
	}
	mark, due := s.fullCheckDue(ctx)
	if !due {
		return
	}
	damage, err = full.Damage(ctx)
	if err != nil {
		return
	}
	report.Damage = damage
	if !damage.Any() {
		mark.Checked = true
		_ = s.BlockedMark.Write(ctx, mark)
	}
}

// fullCheckDue says whether the whole check should run now, and returns the
// mark as it stands. The first refusal writes the mark and is not due; a mark
// that cannot be read is taken as the first refusal, and one that cannot be
// written is no failure.
func (s Sync) fullCheckDue(ctx context.Context) (VaultBlockedMark, bool) {
	mark, held, err := s.BlockedMark.Read(ctx)
	if err != nil || !held {
		mark = VaultBlockedMark{Since: s.now()}
		_ = s.BlockedMark.Write(ctx, mark)
		return mark, false
	}
	if mark.Checked {
		return mark, false
	}
	return mark, s.now().Sub(mark.Since) >= FullCheckAfterBlocked
}

// clearBlockedMark ends a refusal's mark once a sync is not blocked.
func (s Sync) clearBlockedMark(ctx context.Context) {
	if s.BlockedMark != nil {
		_ = s.BlockedMark.Clear(ctx)
	}
}
