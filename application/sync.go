package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LedgerPattern is the part of the vault both hosts append to and neither one
// edits, and MergeUnion is how git is told to merge it: keep both sides' lines
// rather than call two appends a conflict. Together they are the line the
// vault's .gitattributes carries — LedgerMark.
const (
	LedgerPattern = "seats/*/ledger.md"
	MergeUnion    = "merge=union"
	LedgerMark    = LedgerPattern + " " + MergeUnion

	// MetricsMark is the same for the file of metric lines: the day's and each
	// batch's, which any host that lands appends to (mw-gq6.1462).
	MetricsMark = MetricsFile + " " + MergeUnion

	// LedgerAttributesFile is the vault file that carries LedgerMark.
	LedgerAttributesFile = ".gitattributes"

	// VaultIgnoreFile is the vault file that lists what git leaves alone; mw
	// init copies it from the template, so a line the template later drops
	// stays in every vault already made (mw-gq6.1492).
	VaultIgnoreFile = ".gitignore"
)

// LastSyncKey is where a host records when it was last level with the other
// one. Both hosts read each other's, so the name carries the host: the key for
// the VPS is host.vps.last_sync.
func LastSyncKey(host string) string { return "host." + host + ".last_sync" }

// NoteOfAnOlderBox says whether a note read under host's name, written at at,
// is one a box that is gone left, and so is none of the box now holding the
// name (mw-gq6.1145, mw-gq6.1171). It is, in two cases: host is a box the plan
// gives and the book holds no box of that name (destroyed, so every note under
// it is the old box's); or the book holds a box of that name asked for after
// at, whose notes stay in the vault under the name a new box takes. The box's
// start is its Up, the same bound seeDispatch holds a first dispatch to. A
// name the plan gives no box (the laptop), or a note at or after the box's
// start, is not one.
//
// at is the host's last sync (lastSyncOf) for a note of any kind: the sync
// writes the ticks and the mw commit beside it, and the notes the host's
// timers leave come after one. A host that has left none is at the zero time,
// older than any make. A caller whose book
// could not be read does not ask: it reads the notes as they are. This is the
// one test: a reader does not keep its own copy.
func (s CloudState) NoteOfAnOlderBox(plan CloudPlan, host string, at time.Time) bool {
	for _, box := range s.Boxes {
		if box.Name == host {
			return at.Before(box.Up)
		}
	}
	return s.BoxGone(plan, host)
}

// BoxGone says host is a box the plan gives and the book holds no box of: one
// the cloud destroyed. A host that is no box's name (the laptop) is never one.
// It is the first case of NoteOfAnOlderBox, for a reader that has no note to
// date, such as a row of benchmarks (DestroyedBox).
func (s CloudState) BoxGone(plan CloudPlan, host string) bool {
	if !plan.isBox(host) {
		return false
	}
	for _, box := range s.Boxes {
		if box.Name == host {
			return false
		}
	}
	return true
}

// boxBook is the cloud's book read once by a reader of per-name notes, asking
// CloudState.NoteOfAnOlderBox. The zero value, a nil book and a book that
// cannot be read judge nothing: every note is read as it was.
type boxBook struct {
	state CloudState
	plan  CloudPlan
	read  bool
}

// readBoxBook reads the book for a reader of per-name notes.
func readBoxBook(ctx context.Context, book CloudBook, plan CloudPlan) boxBook {
	if book == nil {
		return boxBook{}
	}
	state, err := book.Read(ctx)
	return boxBook{state: state, plan: plan, read: err == nil}
}

// older says a note under host's name, written at at, is a gone box's.
func (b boxBook) older(host string, at time.Time) bool {
	return b.read && b.state.NoteOfAnOlderBox(b.plan, host, at)
}

// gone says host is a box the cloud destroyed.
func (b boxBook) gone(host string) bool { return b.read && b.state.BoxGone(b.plan, host) }

// lastSyncOf is when a host's last-sync note says it was last level: the zero
// time when the note is missing or not a time, older than any make.
func lastSyncOf(said string) time.Time {
	at, err := time.Parse(LastSyncFormat, strings.TrimSpace(said))
	if err != nil {
		return time.Time{}
	}
	return at
}

// MwCommitKey is where a host leaves the short commit its mw was built from, on
// every sync, beside LastSyncKey: mw status reads it for each other host and says
// when it is not main's (mw-gq6.521).
func MwCommitKey(host string) string { return "host." + host + ".mw_commit" }

// HarnessKey is where a host leaves the version of its Claude Code, on every
// sync, beside MwCommitKey: mw doctor's harness-level check reads it for each
// Builder host and alarms on one older than the home's (mw-gq6.1059).
func HarnessKey(host string) string { return "host." + host + ".harness" }

// BeadsSyncMode is how mw sync treats this host's beads database: where the
// database lives, and so what the tracker's remote is for.
//
// The notes a host leaves — when it was last level, its timers' counts, a
// halt — mean the same in every mode: "last synced N min ago" is always "that
// host's timers last got it level N min ago". What differs is only whether
// the note reaches the other hosts through the tracker's remote (remote) or
// is written straight into the one database they all read (backup, shared).
type BeadsSyncMode string

const (
	// BeadsSyncRemote is every host keeping a copy of the database and
	// bringing it level with the others through the tracker's remote on every
	// sync. The default, and what every host did before the factory moved to
	// one home.
	BeadsSyncRemote BeadsSyncMode = "remote"

	// BeadsSyncBackup is this host holding the one database every other host
	// reaches. The tracker's remote is only a backup of it: one cycle every
	// BackupInterval, never what keeps the hosts level, and a cycle that halts
	// is said but stops nothing.
	BeadsSyncBackup BeadsSyncMode = "backup"

	// BeadsSyncShared is this host's tracker reaching another host's database
	// over the network, with no copy of its own: there is nothing here to
	// push, pull or collect, and the database's own host does all three.
	BeadsSyncShared BeadsSyncMode = "shared"

	// BeadsSyncAuto is a mode chosen by where the home is: backup on the home,
	// shared on the boost, so that moving the home needs no edit to either
	// host's config. It is never what a sync or a report says it did: Run and
	// ResolveBeadsSync turn it into one of the other two, or refuse.
	BeadsSyncAuto BeadsSyncMode = "auto"
)

// ParseBeadsSyncMode reads a mode as a config file says it. "" is
// BeadsSyncRemote; anything but the four is refused, naming them.
func ParseBeadsSyncMode(said string) (BeadsSyncMode, error) {
	switch mode := BeadsSyncMode(strings.TrimSpace(said)); mode {
	case "":
		return BeadsSyncRemote, nil
	case BeadsSyncRemote, BeadsSyncBackup, BeadsSyncShared, BeadsSyncAuto:
		return mode, nil
	default:
		return "", fmt.Errorf("the beads sync mode %q is none of %s, %s, %s or %s", said, BeadsSyncRemote, BeadsSyncBackup, BeadsSyncShared, BeadsSyncAuto)
	}
}

// OneDatabase reports whether every host reads this mode's notes straight out
// of the one database, rather than out of a copy that is a sync behind.
func (m BeadsSyncMode) OneDatabase() bool { return m == BeadsSyncBackup || m == BeadsSyncShared }

// DefaultBackupInterval is how long the host that holds the one database
// waits between two backups of it to the tracker's remote, when nothing says
// otherwise. infrastructure/config.DefaultBeadsBackupMinutes is the same
// interval, in minutes.
const DefaultBackupInterval = 30 * time.Minute

// LastBackupKey is where the host that holds the one database records when a
// backup of it last got through to the tracker's remote. It is written only
// once a cycle has, so a backup that halts is tried again on the next sync.
func LastBackupKey(host string) string { return "host." + host + ".last_backup" }

// LastGCKey is where a host records when it last asked the tracker to
// reclaim the disk space its own history piles up, so that mw sync does not
// ask more often than GCInterval. Only this host ever reads its own key: no
// other host has a reason to know.
func LastGCKey(host string) string { return "host." + host + ".last_gc" }

// DefaultGCInterval is how long a host waits between asking the tracker to
// reclaim disk space, when nothing says otherwise. A tracker that commits
// after every write, which is bd's own default, can run up thousands of
// commits between one full collection and the next; asking on every sync
// would cost every sync the minutes a full collection can take on a large
// store, to reclaim space that waiting a day does not meaningfully lose.
const DefaultGCInterval = 24 * time.Hour

// LastSyncFormat is how a sync time is written down: RFC 3339 in UTC, so that
// two hosts in two time zones compare as text.
const LastSyncFormat = time.RFC3339

// SyncHaltKey is where a host that just halted a sync worth an alarm — a merge
// conflict or a stuck working set, bd exit 2 or 4 — says so, so that another
// host's sync reads it once it can. The one thing it cannot carry is the halt
// that is stopping it: nothing written here is published until a later sync
// gets through, so a host reading this key sees the word only once the halt it
// names has already cleared. Both hosts read each other's, so the key carries
// the host, like LastSyncKey.
func SyncHaltKey(host string) string { return "host." + host + ".sync_halted" }

// SyncHaltInfo is what a sync-halted mark holds, wherever it is kept: when the
// halt happened, in UTC, and the first line bd said about it.
type SyncHaltInfo struct {
	At   time.Time
	Said string
}

// FormatSyncHalt is a SyncHaltInfo as a mark holds it: the time on its own
// first line, in LastSyncFormat, and what bd said after it.
func FormatSyncHalt(info SyncHaltInfo) string {
	return info.At.UTC().Format(LastSyncFormat) + "\n" + info.Said
}

// ParseSyncHalt reads a mark back. ok is false when text does not even carry a
// time: a mark nobody wrote, or one too garbled to trust, reads the same as no
// mark at all.
func ParseSyncHalt(text string) (SyncHaltInfo, bool) {
	line, rest, _ := strings.Cut(text, "\n")
	at, err := time.Parse(LastSyncFormat, strings.TrimSpace(line))
	if err != nil {
		return SyncHaltInfo{}, false
	}
	return SyncHaltInfo{At: at, Said: rest}, true
}

// SyncHaltMarker is where a host that halts a sync says so outside the
// tracker: a mark only this host reads, written by mw dispatch and mw
// millhand tick and read straight by mw status here, so that this host's own
// report never waits on the very sync that is stuck to carry the word. The
// adapter is a file in this host's state directory.
type SyncHaltMarker interface {
	// Write records info, replacing whatever mark was already there.
	Write(ctx context.Context, info SyncHaltInfo) error

	// Read reports the mark, and whether there is one. No mark, not a failure
	// to read one, is (SyncHaltInfo{}, false, nil).
	Read(ctx context.Context) (SyncHaltInfo, bool, error)

	// Clear removes the mark. One that is not there is already what was asked
	// for, and is not an error.
	Clear(ctx context.Context) error
}

// RecordSyncHalt keeps marker level with what a sync's error says: a halt on a
// merge conflict or a stuck working set (bd exit 2 or 4) writes it once — a
// mark already there from an earlier halt is left alone, so that "since" keeps
// naming when this run of halts began rather than its latest tick — and it
// reports whether this write was the first one, the one moment worth a
// notice. Every other outcome, a halt this is not raised over included, leaves
// the mark as it found it: clearing it is ClearSyncHalt's, called once a sync
// is level again, never this. A nil marker, or one that cannot be read or
// written, changes nothing and is never called fresh: a host that cannot tell
// whether it already said so must not say so twice.
func RecordSyncHalt(ctx context.Context, marker SyncHaltMarker, err error, now time.Time) bool {
	if marker == nil {
		return false
	}
	halt, isHalt := Halted(err)
	if !isHalt || (halt.Code != 2 && halt.Code != 4) {
		return false
	}
	if _, already, readErr := marker.Read(ctx); readErr != nil || already {
		return false
	}
	if writeErr := marker.Write(ctx, SyncHaltInfo{At: now, Said: halt.Said}); writeErr != nil {
		return false
	}
	return true
}

// KeepSyncHalt keeps marker level with one whole sync: err is what it failed
// with, and report what it said. A sync that failed is RecordSyncHalt's; one
// that got level clears the mark, unless it got level with its backup of the
// one database halted (report.BackupErr), which is recorded the same way a
// failed sync's halt is — the halt is real, it only stops nothing. It reports
// whether this was the mark's first write, the one moment worth a notice.
func KeepSyncHalt(ctx context.Context, marker SyncHaltMarker, report SyncReport, err error, now time.Time) bool {
	if err == nil {
		err = report.BackupErr
	}
	if err != nil {
		return RecordSyncHalt(ctx, marker, err, now)
	}
	ClearSyncHalt(ctx, marker)
	return false
}

// ClearSyncHalt takes marker back out once a sync is level again. A nil
// marker, or a clear that fails, changes nothing worth failing a run over.
func ClearSyncHalt(ctx context.Context, marker SyncHaltMarker) {
	if marker != nil {
		_ = marker.Clear(ctx)
	}
}

// ConflictRetryDelay is how long Sync.Run waits before giving a merge conflict
// (bd exit 2) its one retry, so that a conflict that is about to clear on its
// own has had a moment to do so.
const ConflictRetryDelay = 5 * time.Second

// HostLock is the port that keeps two syncs on this host from running the
// beads half at once. Without it, a dispatch tick, the Millhand's tick, its
// own sync, and the sync mw next runs after a landing can each write this
// host's note of when it was last level into the same beads working set
// before any of them has committed, which is what a merge the tracker
// refuses looks like from the outside: "local changes would be stomped by
// merge". Take waits for the lock, bounded by the adapter's own wait, and
// reports the release to call once the caller is done with it; a lock still
// held past that bound is refused, naming the file that would not clear. The
// adapter is a file lock in this host's state directory.
type HostLock interface {
	// Take waits for this host's sync lock, or for ctx to end, whichever comes
	// first.
	Take(ctx context.Context) (release func(), err error)
}

// VaultUnignorer is what a VaultFiles adapter may also do: take the line out of
// the vault's .gitignore that still hides metrics/ from git, as the template
// did before mw-gq6.1462 made metrics/factory.jsonl a committed file. An
// ignored file is expendable to git, and the pull that brings the tracked one
// would overwrite it with the other host's lines, so the sync lets go of the
// line, and commits it with the file, before it pulls (mw-gq6.1492).
type VaultUnignorer interface {
	// UnignoreMetrics reports whether it had to write the .gitignore.
	UnignoreMetrics(ctx context.Context) (bool, error)
}

// VaultFiles is the port mw keeps the vault's files in step with the other
// host through. One adapter is the vault's git clone on disk.
//
// Nothing here forces anything: a clone that cannot be brought level says so
// and leaves the vault as it found it.
type VaultFiles interface {
	// MarkLedgers makes sure the vault tells git that ledgers are appended to
	// by both hosts and merged by keeping every line — LedgerMark in the
	// vault's .gitattributes. It reports whether it had to write it; the sync
	// commits what was written. A vault already marked is left alone.
	MarkLedgers(ctx context.Context) (bool, error)

	// Uncommitted lists the tracked files changed but not committed. A vault
	// with any of them cannot be rebased onto the other host's work, and
	// committing them is not a sync's job. Files git does not track are not
	// listed: they are in nobody's way.
	Uncommitted(ctx context.Context) ([]string, error)

	// Commit records exactly the paths it is given, each one from the vault's
	// root, under message, and reports which of them there was really something
	// to commit in. Nothing else the vault holds is touched — not a file
	// somebody else changed, not one somebody else staged — and a path that is
	// not there, or that has not changed, is left out rather than refused: a
	// commit with nothing in it is not made at all, and that is not an error.
	//
	// It is how the one thing mw writes in the vault during a story, and the one
	// thing the session may write beside it, stop standing in the way of the
	// next sync. Anything else uncommitted is still somebody's to commit.
	//
	// A vault whose HEAD is on no branch (a rebase stopped there) gets no
	// commit: the error says so and the files stay written (mw-gq6.1447).
	Commit(ctx context.Context, message string, paths []string) ([]string, error)

	// Pull brings the other host's commits in and replays this host's on top,
	// reporting how many came in. It is a plain rebase: nothing is forced, and
	// a rebase that stops on a conflict is undone before the error comes back,
	// so that the vault is left as it was.
	Pull(ctx context.Context) (int, error)

	// Push publishes the commits this host has and the other one does not,
	// reporting how many went out. A clone with nothing to push does not reach
	// the remote at all.
	Push(ctx context.Context) (int, error)

	// Head reports the commit the vault's clone has checked out right now, so
	// that a caller that has just committed something there can name it by.
	Head(ctx context.Context) (string, error)

	// Branch reports the name of the branch the vault's clone has checked out.
	Branch(ctx context.Context) (string, error)

	// HeadSubject reports the first line of the message of the commit Head
	// names.
	HeadSubject(ctx context.Context) (string, error)
}

// TrackerSync is the port mw brings the one beads database level with the other
// host through, and the small notes the hosts leave each other in it. The beads
// gateway is the adapter; an in-memory one stands in for it in tests.
//
// It is deliberately narrow: mw asks for one synchronisation cycle and reads
// what came back. It never migrates the database, never resolves a conflict and
// never forces a push — the tracker itself decides what it can settle.
type TrackerSync interface {
	// Sync runs one synchronisation cycle against the tracker's remote. A cycle
	// that halted comes back as a *SyncHalt carrying the tracker's own exit
	// code, so that mw can say plainly what stopped and stop too.
	Sync(ctx context.Context) error

	// Note reads one value out of the tracker's key-value store, or "" when the
	// key is not there.
	Note(ctx context.Context, key string) (string, error)

	// SetNote writes one value into the tracker's key-value store.
	SetNote(ctx context.Context, key, value string) error

	// ClearNote deletes one key from the tracker's key-value store. A key that
	// is not there is already what was asked for, and is not an error.
	ClearNote(ctx context.Context, key string) error

	// GC asks the tracker to reclaim the disk space its own history piles
	// up. It is never part of a synchronisation cycle itself — Sync.Run calls
	// it on its own cadence, at most once per GCInterval per host — and it
	// must never delete tracked work: choosing to do that is a person's call.
	GC(ctx context.Context) error
}

// TrackerRepackSaid is what a tracker may say besides: the housekeeping it
// does at the end of a Sync that got through — repacking the remote caches —
// never fails the sync, but a failure there is not to go unsaid
// (mw-gq6.619). TakeRepackErr gives why the last such repack failed, once;
// nil when it got through or none was due.
type TrackerRepackSaid interface {
	TakeRepackErr() error
}

// TrackerHistory is the history the one beads database keeps of itself: a
// commit for every write, about 35 KB each on the Laptop's, and every one of
// them reachable, so no collection ever reclaims any (mw-gq6.455: 96,100
// commits filled 3.1 GB of a store whose rows take under 100 MB). The beads
// gateway is the adapter.
type TrackerHistory interface {
	// HistoryCommits counts the commits the database's history holds.
	HistoryCommits(ctx context.Context) (int, error)

	// SquashHistory folds the whole history into one commit on top of the
	// first, every row kept as it stands, forgets the remote-tracking
	// branches that would keep the old history alive, and collects every
	// generation so that the space comes back. It never touches the working
	// set, so a write that lands meanwhile is kept.
	SquashHistory(ctx context.Context) error
}

// TrackerFlush is the port mw commits the beads database's pending writes
// through, and reads how this host's bd commits them. The beads gateway is the
// adapter; apptest.FakeTracker stands in for it in tests.
type TrackerFlush interface {
	// Flush commits the working set: committed is false when it was clean,
	// which is a pass and not a failure. at is named in the commit message.
	Flush(ctx context.Context, at time.Time) (committed bool, err error)

	// AutoCommit is what this host's bd answers for dolt.auto-commit: on,
	// batch or off.
	AutoCommit(ctx context.Context) (string, error)
}

// BeadsFlushEvery is how often the home flushes the beads database's working
// set into a commit when bd's dolt.auto-commit is batch: also the longest the
// backup can be behind, and the most a lost disk can take (mw-gq6.508).
const BeadsFlushEvery = 15 * time.Minute

// BeadsFlushLate is how old the last good flush may be, with batch on, before
// mw doctor calls it a fault: two flushes missed.
const BeadsFlushLate = 30 * time.Minute

// The values of bd's dolt.auto-commit.
const (
	AutoCommitOn    = "on"
	AutoCommitBatch = "batch"
)

// DefaultSquashAt is how many commits the home's history may hold before its
// collection squashes it: about 1.7 GB of history at the Laptop's 35 KB a
// commit, some ten days of the factory's writes, kept under a 4 GB budget with
// room beside the git-remote-cache.
const DefaultSquashAt = 50_000

// BackupDownBeforeSquash is how long the home's backup must have failed to get
// through before the home may squash its history. A backup that gets through
// holds the old history: squashed under it, its next pull would merge every
// old commit back in, or halt on a conflict for every row changed since.
const BackupDownBeforeSquash = 24 * time.Hour

// SyncHalt is a tracker synchronisation that stopped without publishing
// anything. Code is the tracker's own exit code, surfaced as it was: mw neither
// hides it nor interprets it beyond saying, in plain words, what it means.
//
// The codes are beads': 1 an error, 2 a merge conflict it will not resolve
// itself, 3 a push race it has already retried, 4 a working set only a person
// can clear. A conflict that looks stuck sometimes clears within seconds, so
// Sync.Run gives exit 2 exactly one retry before declaring the halt; nothing
// else is ever retried by mw — 4 because no retry can help, 3 because the
// tracker has already spent its own retries.
type SyncHalt struct {
	Code int
	// Said is what the tracker printed, kept so that a person reading the
	// failure sees the tracker's own words after mw's.
	Said string
}

// Error is the plain sentence a person reads when a sync stops, with the
// tracker's own exit code in it and the tracker's own words after it.
func (h *SyncHalt) Error() string {
	message := fmt.Sprintf("%s (bd sync exited %d)", h.reason(), h.Code)
	if said := strings.TrimSpace(h.Said); said != "" {
		return message + "; bd said: " + said
	}
	return message
}

// reason says in plain words what the tracker's exit code means.
func (h *SyncHalt) reason() string {
	switch h.Code {
	case 2:
		return "the beads database has a merge conflict this sync will not resolve for you: " +
			"nothing was pushed, and no later sync will push until it is resolved by hand"
	case 3:
		return "the beads database lost the push race too many times: " +
			"nothing was pushed, and the next sync will try again"
	case 4:
		return "the beads database has a stuck working set that no retry will clear: " +
			"nothing was pushed, and it stays that way until a person clears it by hand"
	default:
		return "the beads database could not be synced"
	}
}

// Transient reports whether trying again later could get past this halt. Only a
// lost push race is transient; a conflict or a stuck working set waits for a
// person, and mw retries neither.
func (h *SyncHalt) Transient() bool { return h.Code == 3 }

// Halted reports whether err is a tracker sync that stopped, and what stopped
// it.
func Halted(err error) (*SyncHalt, bool) {
	var halt *SyncHalt
	return halt, errors.As(err, &halt)
}

// VaultBlockedExit is the status mw leaves with when the one thing in a sync's
// way was work somebody has not committed in the vault. It is a status of its
// own on purpose: 1 is any plain failure and 2, 3 and 4 are beads' own, so a
// timer reading nothing but the number can tell "one forgotten edit is waiting
// for whoever wrote it" from "something is broken".
const VaultBlockedExit = 5

// VaultBlocked is a sync whose vault half could not run because the vault holds
// changes to tracked files that nobody has committed. Committing them belongs
// to whoever wrote them — mw never commits on a seat's behalf — so the vault is
// left exactly as it was found, and the beads half runs anyway: hosts that stay
// level in beads keep working while one edit waits.
//
// It is not a fault, and a timer should not treat it as one: it carries
// VaultBlockedExit, and says what is in the way in one line.
type VaultBlocked struct {
	Host string
	// Files are the tracked files changed but not committed, as the vault
	// reported them.
	Files []string
	// Damage is what is wrong with the vault's git repository itself, when
	// something is: files that "differ" because the repository cannot be read, or
	// because a rebase stopped, are not work anybody has to commit (mw-gq6.1167).
	// The zero value is a sound repository, and Files are somebody's edits.
	Damage VaultDamage
}

// VaultDamage is what a vault's git repository is found to be wrong with when a
// sync is blocked on its files. A corrupt object store makes every tracked file
// look changed, and a rebase that stopped leaves the checkout half-way, so the
// files a status lists then are the symptom and not the work: committing them is
// the wrong cure.
type VaultDamage struct {
	// Corrupt is what git said of the repository it cannot read, one line; empty
	// when it reads.
	Corrupt string
	// Rebasing says a rebase (or an am) stopped in the vault and was never ended.
	Rebasing bool
}

// Any says whether the repository is found damaged at all.
func (d VaultDamage) Any() bool { return d.Corrupt != "" || d.Rebasing }

// Sentence says what is wrong, in a clause that stands after "the vault ...".
func (d VaultDamage) Sentence() string {
	switch {
	case d.Corrupt != "" && d.Rebasing:
		return "the vault's git repository is corrupt (git said: " + d.Corrupt + ") and a rebase stopped in it and was never ended"
	case d.Corrupt != "":
		return "the vault's git repository is corrupt (git said: " + d.Corrupt + ")"
	default:
		return "a rebase stopped in the vault's git repository and was never ended"
	}
}

// Cure is the command, or the few of them, that mend the repository, run in the
// vault at dir (empty is the vault the command is run in). A corrupt repository
// is fetched again whole; a rebase that only stopped is ended with its abort.
func (d VaultDamage) Cure(dir, host string) string {
	git := "git"
	if dir != "" {
		git = "git -C " + shellWord(dir)
	}
	if d.Corrupt == "" {
		return git + " rebase --abort"
	}
	cure := git + " fetch --refetch origin, then move the corrupt pack out of .git/objects/pack, " +
		"check it with " + git + " fsck --connectivity-only"
	if d.Rebasing {
		cure += ", and end the stopped rebase (" + git + " rebase --abort, or rm -rf .git/rebase-merge then " + git + " reset --hard origin/main once " +
			git + " log origin/main..HEAD shows nothing of this host's)"
	}
	return cure
}

// VaultDamageReader is the optional half of the VaultFiles adapter that can tell
// a damaged repository from uncommitted work. A sync that blocks asks it, once.
type VaultDamageReader interface {
	Damage(ctx context.Context) (VaultDamage, error)
}

// VaultRebaseReader is the optional, cheap half of a VaultDamageReader: it says
// only whether a rebase stopped in the vault and was never ended, which is a
// look at the git directory and not a check of every object. A sync whose status
// is clean asks it on every run, where Damage (which checks the object store)
// would be too much to ask each tick; a vault that cannot say it more cheaply is
// asked Damage.
type VaultRebaseReader interface {
	StoppedRebase(ctx context.Context) (bool, error)
}

// Error is the one line a person, or a timer's log, reads: which host, which
// files, and what mw did and did not do about them.
func (b *VaultBlocked) Error() string {
	if b.Damage.Any() && len(b.Files) == 0 {
		return fmt.Sprintf("%s: %s, so the vault was left alone: nothing was pulled, nothing was pushed; "+
			"beads were synced all the same; git lists no file as changed: %s",
			b.Host, b.Damage.Sentence(), b.Damage.Cure("", b.Host))
	}
	if b.Damage.Any() {
		return fmt.Sprintf("%s: %s, so the vault was left alone: nothing was pulled, nothing was pushed; "+
			"beads were synced all the same. Do not commit the %d files git lists: %s",
			b.Host, b.Damage.Sentence(), len(b.Files), b.Damage.Cure("", b.Host))
	}
	return fmt.Sprintf("%s: the vault holds uncommitted changes to %s, so the vault was left alone: "+
		"nothing was pulled, nothing was pushed, and mw commits nobody's work for them; "+
		"beads were synced all the same, so commit them when you can",
		b.Host, strings.Join(b.Files, ", "))
}

// Blocked reports whether err is a sync whose vault half was blocked by work
// nobody committed, and what was in the way.
func Blocked(err error) (*VaultBlocked, bool) {
	var blocked *VaultBlocked
	return blocked, errors.As(err, &blocked)
}

// ExitStatus is the status mw leaves with when a command reports err: beads'
// own exit code when beads stopped a sync, VaultBlockedExit when nothing was
// wrong but somebody's uncommitted vault work, MillhandUpExit when the Millhand
// was not started because one is up, DeputyUpExit likewise for the Deputy, WatchWakeExit when mw watch calls for a
// wake, DoctorFaultExit when mw doctor leaves a check faulty and uncured,
// HomeUnknownExit when mw home --check cannot tell which host is home,
// NetworkFaultExit when a dispatch waited out the network and it did not
// come back, GristUnanswered's own 1 or 2 when a grist was refused, failed or
// not answered in time, SuiteNotRunExit when mw suite could not take the gate lock
// and ran no test, 1 for anything else, and 0 for nothing wrong at all.
// cmd/mw leaves with it.
func ExitStatus(err error) int {
	if err == nil {
		return 0
	}
	if halt, stopped := Halted(err); stopped && halt.Code != 0 {
		return halt.Code
	}
	if _, stopped := Blocked(err); stopped {
		return VaultBlockedExit
	}
	if _, up := MillhandIsUp(err); up {
		return MillhandUpExit
	}
	if _, up := DeputyIsUp(err); up {
		return DeputyUpExit
	}
	if _, wake := WatchWakes(err); wake {
		return WatchWakeExit
	}
	if _, fault := DoctorFaults(err); fault {
		return DoctorFaultExit
	}
	if _, unknown := HomeUnknownIn(err); unknown {
		return HomeUnknownExit
	}
	if _, fault := LocalFault(err); fault {
		return NetworkFaultExit
	}
	if unanswered, ok := GristUnansweredIn(err); ok {
		return unanswered.Code()
	}
	if errors.Is(err, ErrHandedOn) {
		return BatchHandedOnExit
	}
	if errors.Is(err, ErrSuiteNotRun) {
		return SuiteNotRunExit
	}
	return 1
}

// SyncReport is what one sync did. Marked says the vault had to be told that
// ledgers merge by union; Pulled and Pushed count the commits that moved; At is
// the time recorded for this host, and is zero when nothing was recorded.
type SyncReport struct {
	Host   string
	Marked bool
	// Unignored says the vault's .gitignore still hid metrics/ and no longer
	// does, the file's own lines being committed with it (mw-gq6.1492).
	Unignored bool
	Pulled    int
	Pushed    int
	At        time.Time

	// ConfigAppended names what this sync appended to the Boost's config.toml
	// from the vault's hosts/boost-config.toml ("[test_parts.postern]"),
	// ConfigDiffers what the config holds differently and was left, and
	// ConfigNote why the config could not be brought level (mw-gq6.593).
	ConfigAppended, ConfigDiffers []string
	ConfigNote                    string

	// StampNote is why the chain stamp of what this sync pushed was not
	// queued. Empty when it was, or when nothing was pushed.
	StampNote string

	// Blocked names the uncommitted tracked files that kept the vault half from
	// running at all. It is empty for every sync that got to touch the vault.
	Blocked []string
	// Damage is what is wrong with the vault's repository when Blocked is set
	// and the files it names are the symptom of that (mw-gq6.1167).
	Damage VaultDamage

	// RunRecordNote is why the run record of a story in progress here, which
	// the sync commits as found, was not: the tracker could not say what is
	// running, or the commit failed. Empty when there was nothing to commit or
	// it was committed (mw-vwveeq.1).
	RunRecordNote string

	// CloudFilesNote is why the cloud's files a make left in the vault of a host
	// that is not home, which the sync commits as found, were not. Empty when
	// there was nothing to commit or it was committed (mw-gq6.1180).
	CloudFilesNote string

	// Retried is the notice that a merge conflict on the first beads cycle
	// cleared on the one retry, naming what bd said on that first try. Empty
	// when no retry happened.
	Retried string

	// GCed says this sync also asked the tracker to reclaim its disk space,
	// on the cadence GCInterval sets. False on most syncs: it is not that
	// nothing needed reclaiming, only that it was not this sync's turn.
	GCed bool

	// GCErr is why the collection this sync asked for failed; nil when it
	// got through or was not due. It is never the sync's own error: the
	// collection is tried again on the next sync.
	GCErr error

	// RepackErr is why the repack of the remote caches, which a sync that got
	// through ends with, failed; nil when it got through or none was due. It
	// is never the sync's own error (mw-gq6.619).
	RepackErr error

	// Squashed is how many commits of the beads history this sync folded
	// into one, on the host that keeps the one database. Zero on most syncs.
	Squashed int

	// SquashErr is why a squash this sync tried failed, the history left as
	// it was; nil when none was tried or it got through (mw-gq6.615).
	SquashErr error

	// Mode is how this sync treated the beads database. Empty reads
	// BeadsSyncRemote.
	Mode BeadsSyncMode

	// Why says how Mode was chosen when beads_sync is auto ("auto: home",
	// "auto: boost of laptop"); empty for a mode that was configured.
	Why string

	// BackedUp says this sync, on the host that holds the one database, ran
	// the tracker's remote cycle as its backup and it got through. False on
	// most syncs there: a backup is due only once every BackupInterval.
	BackedUp bool

	// BackupSkipped says this sync, on the host that holds the one database,
	// was told to leave the backup to another run and did.
	BackupSkipped bool

	// BackupMetered says a backup was due and was left alone because the
	// network is metered; the next sync on an unmetered one takes it.
	BackupMetered bool

	// BackupErr is why a backup this sync tried did not get through — a
	// *SyncHalt carrying the tracker's own exit code, as a failed remote
	// cycle's error would be. Nil when none was tried, or it got through. It
	// is never the sync's own error: KeepSyncHalt is how a caller that marks
	// halts reads it.
	BackupErr error
}

// Quiet reports whether the sync found nothing to do: nothing to mark, nothing
// to pull and nothing to push. A sync the vault blocked is not quiet — it has
// something to say, even though nothing moved.
func (r SyncReport) Quiet() bool {
	return !r.Marked && !r.Unignored && r.Pulled == 0 && r.Pushed == 0 && len(r.Blocked) == 0 && !r.Damage.Any()
}

// String is the one line mw prints when a sync finishes.
func (r SyncReport) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: ", r.Host)
	switch {
	case len(r.Blocked) == 0 && r.Damage.Any():
		fmt.Fprintf(&b, "the vault was left alone, %s (git lists no file as changed): %s", r.Damage.Sentence(), r.Damage.Cure("", r.Host))
	case len(r.Blocked) > 0:
		if r.Damage.Any() {
			fmt.Fprintf(&b, "the vault was left alone, %s (git lists %d files as changed, and they are not work to commit): %s",
				r.Damage.Sentence(), len(r.Blocked), r.Damage.Cure("", r.Host))
		} else {
			fmt.Fprintf(&b, "the vault was left alone, it holds uncommitted changes to %s", strings.Join(r.Blocked, ", "))
		}
	case r.Quiet():
		b.WriteString("the vault was already level")
	default:
		fmt.Fprintf(&b, "pulled %d, pushed %d", r.Pulled, r.Pushed)
		if r.Marked {
			fmt.Fprintf(&b, "; marked %s as %s (commit it, so the other host is covered too)", LedgerPattern, MergeUnion)
		}
		if r.Unignored {
			fmt.Fprintf(&b, "; %s no longer ignores metrics/, and metrics/factory.jsonl is committed", VaultIgnoreFile)
		}
	}
	b.WriteString(r.beadsPhrase())
	if r.RunRecordNote != "" {
		fmt.Fprintf(&b, "; run record: %s", r.RunRecordNote)
	}
	if r.CloudFilesNote != "" {
		fmt.Fprintf(&b, "; cloud files: %s", r.CloudFilesNote)
	}
	if r.Retried != "" {
		fmt.Fprintf(&b, "; %s", r.Retried)
	}
	if r.StampNote != "" {
		fmt.Fprintf(&b, "; chain stamp: not queued: %s", r.StampNote)
	}
	if len(r.ConfigAppended) > 0 {
		fmt.Fprintf(&b, "; config.toml: appended %s", strings.Join(r.ConfigAppended, ", "))
	}
	if len(r.ConfigDiffers) > 0 {
		fmt.Fprintf(&b, "; config.toml differs from %s and was left: %s", BoostConfigFile, strings.Join(r.ConfigDiffers, ", "))
	}
	if r.ConfigNote != "" {
		fmt.Fprintf(&b, "; config.toml: not brought level: %s", r.ConfigNote)
	}
	if r.Squashed > 0 {
		fmt.Fprintf(&b, "; squashed %d commits of beads history", r.Squashed)
	}
	if r.SquashErr != nil {
		fmt.Fprintf(&b, "; beads history not squashed: %v", r.SquashErr)
	}
	if r.RepackErr != nil {
		fmt.Fprintf(&b, "; remote cache repack failed: %v", r.RepackErr)
	}
	if r.GCed {
		b.WriteString("; garbage collected")
	}
	if r.GCErr != nil {
		fmt.Fprintf(&b, "; garbage collection failed: %v", r.GCErr)
	}
	if !r.At.IsZero() {
		fmt.Fprintf(&b, "; level at %s", r.At.UTC().Format(LastSyncFormat))
	}
	return b.String()
}

// beadsPhrase is what the one line says of the beads half, in whichever mode
// it ran.
func (r SyncReport) beadsPhrase() string {
	phrase := r.beadsMode()
	if r.Why != "" {
		phrase += " (" + r.Why + ")"
	}
	return phrase
}

func (r SyncReport) beadsMode() string {
	switch r.Mode {
	case BeadsSyncBackup:
		switch {
		case r.BackupSkipped:
			return "; beads kept here, backup left to another run"
		case r.BackupMetered:
			return "; beads kept here, backup skipped: metered network"
		case r.BackedUp:
			return "; beads kept here, backed up"
		case r.BackupErr != nil:
			return "; beads kept here, backup halted: " + r.BackupErr.Error()
		default:
			return "; beads kept here, backup not due"
		}
	case BeadsSyncShared:
		return "; beads kept on another host, nothing to sync"
	default:
		return "; beads synced"
	}
}

// Sync brings this host level with the other one: the vault's files, then the
// beads database, carrying a note of when this host was last level.
//
// The order is the point. The vault's ledgers merge cleanly only once git has
// been told they do, so the mark goes in before anything is pulled. The note is
// written once the vault's half is level and before the beads cycle, because
// that cycle is what pushes it: the other host reads it on its next sync, not
// one cycle later. A cycle that halts pushed nothing, so the note is taken back
// out and never says a host was level when it was not.
//
// Nothing here is forced, and the only retry is the beads cycle's own: a merge
// conflict is given one more try before it is declared a halt. A sync that
// cannot finish leaves the vault as it found it and hands back the reason.
//
// One thing stops half of it rather than all of it. A vault holding work nobody
// committed blocks the vault's half only: mw commits nobody's edits, so it
// leaves them alone, syncs beads anyway, and comes back with a *VaultBlocked
// naming the files. That is what lets a sync run on a timer — one forgotten
// ledger edit no longer costs the hosts every later tick — and it is still a
// stop, so nothing that must not run on a stale vault runs after it.
//
// All of that is the remote mode, the default. On a host whose Mode is
// BeadsSyncBackup or BeadsSyncShared the notes are written straight into the
// one database every host reads, so nothing waits on a cycle to carry them
// and a cycle that halts takes none of them back: the vault half, the note of
// when this host was level and its timers' counts are written on every sync,
// exactly as before. What changes is the tracker's remote. On the host that
// holds the database it is a backup, one cycle every BackupInterval, and a
// backup that halts is said in the report and marked like any halt but stops
// nothing, since no host's view of the work waits on it; the GC cadence is
// the same as ever, and that GC squashes the database's history first when it
// has grown long while the backup is down (History). On a host whose tracker
// reaches that database over the network there is no cycle and no GC at all.
type Sync struct {
	Vault   VaultFiles
	Tracker TrackerSync
	Host    string

	// Mode is how this host's beads database is treated. Empty reads
	// BeadsSyncRemote; anything but the four is refused before anything runs.
	// BeadsSyncAuto is read off Home, and on the home that holds the database
	// reads a zero BackupInterval as AutoBackupInterval.
	Mode BeadsSyncMode

	// BackupInterval is how long the host that holds the one database waits
	// between two backups of it. Zero reads DefaultBackupInterval. It is read
	// only when the host acts as backup.
	BackupInterval time.Duration

	// SkipBackup leaves the backup of the one database, and the collection
	// that follows a backup, to some other run, even when one is due: the
	// push to the tracker's remote can outlast a caller that is cheap by design
	// (the mail notifier, whose unit is killed at its timeout). Nothing is
	// recorded, so the backup is still due on the next sync that does not skip
	// it. It changes nothing on a host that is not the one holding the
	// database: there the beads cycle is the sync itself.
	SkipBackup bool

	// Network says whether the network is metered. While it is, a backup that
	// is due is skipped as SkipBackup would, and said so: the push to the
	// tracker's remote is the one thing a sync sends that is not small. It is
	// asked only when a backup is due. Nil asks nothing.
	Network NetworkReader

	// Home reads the vault's home file. It is needed only when Mode is
	// BeadsSyncAuto, which is decided by it: with none, auto refuses.
	Home HomeFile

	// Ticks are the logs this host's timers keep. Every sync that gets level
	// leaves the counts of them beside the note of when it was, as TicksKey, so
	// that the other host can say how this one's timers are doing without a
	// tunnel to it. A host that keeps no log leaves no note, and a log that
	// cannot be read, or a note that cannot be written, is left out: none of them
	// is the sync's to fail.
	Ticks TickLogs

	// MwCommit is the short commit this host's mw was built from. Every sync
	// that gets level leaves it as MwCommitKey, beside the note of when it was
	// level. Empty leaves no note: a build that knows no commit says nothing.
	MwCommit string

	// Harness is the version of this host's Claude Code (HarnessNumber of what
	// `claude --version` prints). Every sync that gets level leaves it as
	// HarnessKey. Empty leaves no note: a host with no Claude Code, or one that
	// will not say, leaves the other hosts to say it is unread.
	Harness string

	// AfterLanding reads this host's [after_landing] lines, by rig. Every sync
	// that gets level leaves a fingerprint of each as AfterLandingKey, so that
	// mw doctor's after-landing-agrees check can say when two hosts hold
	// different lines for one rig (mw-gq6.1765). Nil leaves no note; a read that
	// fails leaves the note as it was.
	AfterLanding func() (map[string]string, error)

	// AfterLandingTables reads this host's per-rig [after_landing_limit] and
	// [after_landing_deploy_step] values, by table then rig, to be fingerprinted
	// in the same note (mw-gq6.1766). Nil leaves them out; a read that fails
	// leaves the note as it was.
	AfterLandingTables func() (map[string]map[string]string, error)

	// BoostConfig is this host's ~/.config/mw/config.toml and BoostTarget the
	// vault's hosts/boost-config.toml. On a host that is not the home, a sync
	// whose vault half got level appends to BoostConfig any [tests],
	// [changed_specs] or [named_tests] line or [test_parts.<rig>] table of the rigs it has that
	// BoostTarget holds and it lacks, and says what it appended; a line it has
	// is never edited, and one that differs is only said (mw-gq6.593). Nil of
	// either, or an unknown home, does nothing.
	BoostConfig, BoostTarget ConfigFile

	// GCInterval is how long this host waits between asking the tracker to
	// reclaim disk space. Zero reads DefaultGCInterval.
	GCInterval time.Duration

	// History is the beads database's own history. On the host that keeps
	// the one database, a collection that is due squashes it once it holds
	// SquashAt commits and the backup has not got through for
	// BackupDownBeforeSquash. A nil History never squashes.
	History TrackerHistory

	// Squash is sync.beads_squash of the config file (mw-gq6.504): without it
	// the history is never squashed, the zero value, because a squash erases
	// the only copy of it while the backup is down and cannot be undone.
	Squash bool

	// SquashAt is how many commits the history may hold before it is
	// squashed. Zero reads DefaultSquashAt.
	SquashAt int

	// Lock keeps this host's whole sync, vault and beads, from running twice at
	// once. A nil Lock runs it unlocked, which is never mw's own choice — every
	// command that builds a Sync sets one — and is only ever a test's, for a
	// test that has no stake in this race.
	Lock HostLock

	// Stamps is where a vault push leaves a chain stamp of the pushed head for
	// the follower's chain-stamp job to broadcast (docs/chain-stamps.md). A nil
	// Stamps queues none, and a queue that will not take one is a note on the
	// report, never a failed sync.
	Stamps StampQueue

	// SyncHalts is this host's own mark of a halted sync: written once the
	// beads cycle halts on a merge conflict or a stuck working set, left alone
	// on a halt that repeats, and cleared once the cycle is level again. It is
	// a mark only this host reads, unlike noteHalt's, which is written into
	// the tracker for the OTHER host to read once a later sync gets through. A
	// nil SyncHalts writes and clears nothing.
	SyncHalts SyncHaltMarker

	// CloudBook and CloudPlan are the cloud's book, where a box made under a
	// name an older box had is told from it: the notes of when this host last
	// backed up and collected are read as none when they are dated before the
	// box's Up, as the old box's (mw-gq6.1434). A nil CloudBook, or one that
	// cannot be read, reads them as they are.
	CloudBook CloudBook
	CloudPlan CloudPlan

	// CloudLock takes this host's cloud lock without waiting, the lock a cloud
	// check or make holds while it runs, and says whether it was taken: only
	// then, with no check running, is a cloud file left dirty on the home
	// committed as found. Nil, or an error, leaves such a file alone
	// (mw-gq6.1185).
	CloudLock func(ctx context.Context) (release func(), taken bool, err error)

	// Now is the clock, so that a test can pin the time a sync was level at.
	// The zero value reads the real one.
	Now func() time.Time

	// Sleep waits out the pause before a conflict's one retry, or until ctx
	// ends; a nil Sleep sleeps for real.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Run does one sync and reports what moved.
func (s Sync) Run(ctx context.Context) (SyncReport, error) {
	switch {
	case s.Vault == nil || s.Tracker == nil:
		return SyncReport{}, fmt.Errorf("syncing: a sync needs a vault and a work tracker")
	case s.Host == "":
		return SyncReport{}, fmt.Errorf("syncing: which host is this? set MW_HOST, or host in the config file")
	}
	mode, err := ParseBeadsSyncMode(string(s.Mode))
	if err != nil {
		return SyncReport{}, fmt.Errorf("syncing on %s: %w", s.Host, err)
	}
	report := SyncReport{Host: s.Host, Mode: mode}
	if mode == BeadsSyncAuto {
		// Decided before anything is touched: a host that cannot tell which
		// side of the move it is on must not guess, and does nothing.
		resolved, err := s.resolveAuto(ctx)
		if err != nil {
			return SyncReport{}, fmt.Errorf("syncing on %s: %w", s.Host, err)
		}
		mode, report.Mode, report.Why = resolved.Mode, resolved.Mode, resolved.Why
		if s.BackupInterval <= 0 {
			s.BackupInterval = AutoBackupInterval
		}
	}

	// Two syncs on this host must not both be in here at once: the whole of it,
	// the vault's git as much as the beads half, runs under this host's own lock,
	// so that a second caller waits for the first rather than racing it in git or
	// to write the note.
	release, err := s.takeLock(ctx)
	if err != nil {
		return report, err
	}
	defer release()

	// A vault holding work nobody has committed cannot be rebased onto the
	// other host's, and committing someone else's work is not a sync's job. So
	// the vault's half is skipped whole — nothing marked, nothing pulled,
	// nothing pushed — and the beads half runs anyway: on a timer, one forgotten
	// edit must not keep the hosts from seeing each other's claims every tick.
	dirty, err := s.Vault.Uncommitted(ctx)
	if err != nil {
		return report, fmt.Errorf("syncing the vault on %s: %w", s.Host, err)
	}
	report.Blocked = s.commitRunRecords(ctx, dirty, &report)
	report.Blocked = s.commitCloudFilesOffHome(ctx, report.Blocked, &report)

	// A status with nothing listed is no proof of a sound repository: a rebase
	// stopped in the vault leaves it clean, and a pull onto it would run into the
	// half-way checkout. So the damage is read before the vault is touched, and
	// what is found stops the vault half like files in the way (mw-gq6.1206).
	if len(report.Blocked) == 0 {
		s.readStoppedRebase(ctx, &report)
	}
	damaged := report.Damage.Any()

	if len(report.Blocked) == 0 && !damaged {
		if report.Marked, err = s.Vault.MarkLedgers(ctx); err != nil {
			return report, fmt.Errorf("syncing the vault on %s: %w", s.Host, err)
		}
		if report.Marked {
			// The mark is a write to a tracked vault file: committed in the same
			// step, or this clone's next sync and dispatch refuse on it
			// (mw-gq6.530).
			if _, err = commitWritten(ctx, s.Vault, "mw sync: mark the ledgers as merged by union", []string{LedgerAttributesFile}); err != nil {
				return report, fmt.Errorf("syncing the vault on %s: the ledger mark is written but not committed: %w", s.Host, err)
			}
		}
		if unignorer, ok := s.Vault.(VaultUnignorer); ok {
			if report.Unignored, err = unignorer.UnignoreMetrics(ctx); err != nil {
				return report, fmt.Errorf("syncing the vault on %s: %w", s.Host, err)
			}
			if report.Unignored {
				// Committed with the file it hid, before the pull: the lines this
				// host kept while git ignored the file are in a commit by then, and
				// merge by union with the other host's (mw-gq6.1492).
				if _, err = commitWritten(ctx, s.Vault, "mw sync: stop ignoring metrics/, keep metrics/factory.jsonl", []string{VaultIgnoreFile, MetricsFile}); err != nil {
					return report, fmt.Errorf("syncing the vault on %s: the .gitignore is written but not committed: %w", s.Host, err)
				}
			}
		}
		if report.Pulled, err = s.pastASiblingsWrite(ctx, &report, s.Vault.Pull); err != nil {
			return report, fmt.Errorf("syncing the vault on %s: %w", s.Host, err)
		}
		if len(report.Blocked) == 0 {
			if report.Pushed, err = s.pastASiblingsWrite(ctx, &report, s.Vault.Push); err != nil {
				return report, fmt.Errorf("syncing the vault on %s: %w", s.Host, err)
			}
		}
		if len(report.Blocked) == 0 {
			if report.Pushed > 0 {
				s.queueStamp(ctx, &report)
			}
			s.levelBoostConfig(ctx, &report)
		}
	}

	// A host whose vault half never ran is not level, and the note says it was.
	// So nothing is recorded, the beads half runs anyway, and what is in the way
	// is handed back afterwards — with a status of its own, because nothing here
	// is broken.
	//
	// On the host that holds the one database the beads half is its backup,
	// run if it is due; on a host whose database is another's, there is none.
	if len(report.Blocked) > 0 || damaged {
		if !damaged {
			s.readDamage(ctx, &report)
		}
		switch mode {
		case BeadsSyncBackup:
			s.backupIfDue(ctx, &report)
			if !s.SkipBackup {
				s.collectTheOneDatabase(ctx, &report)
			}
		case BeadsSyncShared:
		default:
			retried, err := s.syncTrackerMarking(ctx, &report)
			s.maybeGC(ctx, &report)
			if err != nil {
				return report, fmt.Errorf("syncing the beads database on %s: %w", s.Host, err)
			}
			report.Retried = retried
		}
		return report, &VaultBlocked{Host: s.Host, Files: report.Blocked, Damage: report.Damage}
	}

	// The vault half is level, so this is the moment the host is. The note goes
	// in before the beads cycle, because that cycle is what pushes it: written
	// after, it would wait for the next one. If the cycle then halts nothing was
	// pushed, and the note is put back the way it was.
	if mode.OneDatabase() {
		return s.recordLevelInTheOneDatabase(ctx, report)
	}
	return s.syncBeadsRecordingLevel(ctx, report)
}

// commitCloudFilesOffHome commits, as they were found, the cloud's files
// (hosts/vultr/) that show among dirty on a host the vault's home file says is
// not home, and returns what the vault still holds uncommitted. The home alone
// makes and destroys boxes, so a cloud file dirty anywhere else is what a make
// that outlived a home move left, not work anyone is editing; with nothing
// putting it away, the vault was never pulled or pushed again and the went-on
// mail repeated hourly (mw-gq6.1180). It is the home's book that wins: the
// commit goes out with the next push for the home to reconcile, and nothing is
// thrown away, since a box's sealed state may be the only copy.
//
// The home itself commits them only when CloudLock says no check or make is
// running: a cloud file there is the home's own book, which a running check
// commits itself, and one left by a check cut short is put away here. A home
// that cannot be told commits nothing. Best effort: a commit that fails leaves
// dirty as it was and is noted on the report.
func (s Sync) commitCloudFilesOffHome(ctx context.Context, dirty []string, report *SyncReport) []string {
	var cloud []string
	for _, file := range dirty {
		if vaultFileIsCloudFile(file) {
			cloud = append(cloud, file)
		}
	}
	if len(cloud) == 0 || s.Home == nil {
		return dirty
	}
	home, err := IsHome(ctx, s.Home, s.Host)
	if err != nil {
		return dirty
	}
	message := fmt.Sprintf("mw sync: commit as found the cloud files a make left on %s, which is not home", s.Host)
	if home {
		// The home's own book, left by a check or make cut short. It is put
		// away only while no check or make runs, and under the cloud's lock so
		// that none begins writing it meanwhile (mw-gq6.1185).
		if s.CloudLock == nil {
			return dirty
		}
		release, taken, err := s.CloudLock(ctx)
		if err != nil || !taken {
			return dirty
		}
		defer release()
		message = fmt.Sprintf("mw sync: commit as found the cloud files a check or make cut short left on %s, the home", s.Host)
	}
	if _, err := commitWritten(ctx, s.Vault, message, cloud); err != nil {
		report.CloudFilesNote = fmt.Sprintf("the cloud files left here were not committed: %s", firstLine(err.Error()))
		return dirty
	}
	still, err := s.Vault.Uncommitted(ctx)
	if err != nil {
		report.CloudFilesNote = fmt.Sprintf("the cloud files were committed but the vault could not be read again: %s", firstLine(err.Error()))
		return dirty
	}
	return still
}

// readDamage asks the vault, once a sync is blocked on its files, whether the
// repository is damaged: a corrupt pack or a rebase that stopped makes files read
// as changed that nobody touched, and the refusal must not say they are work to
// commit (mw-gq6.1167). A vault that cannot say leaves the refusal as it was.
func (s Sync) readDamage(ctx context.Context, report *SyncReport) {
	reader, ok := s.Vault.(VaultDamageReader)
	if !ok {
		return
	}
	if damage, err := reader.Damage(ctx); err == nil {
		report.Damage = damage
	}
}

// readStoppedRebase is readDamage for a vault whose status is clean, run on
// every sync: it asks only whether a rebase stopped when the vault can say that
// without checking the object store, and the whole damage when it cannot.
func (s Sync) readStoppedRebase(ctx context.Context, report *SyncReport) {
	if damage, ok := stoppedRebaseOf(ctx, s.Vault); ok {
		report.Damage = damage
	}
}

// stoppedRebaseOf is the damage a vault with a clean status is found to have
// before it is pulled: a rebase that stopped, read the cheap way when the vault
// can say it so, else through its whole damage read. A vault that cannot say is
// judged sound (ok false), as a sync always judged it.
func stoppedRebaseOf(ctx context.Context, vault VaultFiles) (VaultDamage, bool) {
	if reader, ok := vault.(VaultRebaseReader); ok {
		if rebasing, err := reader.StoppedRebase(ctx); err == nil && rebasing {
			return VaultDamage{Rebasing: true}, true
		}
		return VaultDamage{}, false
	}
	if reader, ok := vault.(VaultDamageReader); ok {
		if damage, err := reader.Damage(ctx); err == nil && damage.Any() {
			return damage, true
		}
	}
	return VaultDamage{}, false
}

// siblingWriteWaits are the pauses before each retry of a pull or push that git
// refused because a sibling mw command on this host (a close-out, a landing) had
// written tracked vault files and not yet committed them: the commit is moments
// behind its write, so a few seconds clear it (mw-gq6.706).
var siblingWriteWaits = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}

// pastASiblingsWrite runs step, a pull or a push of the vault, and runs it
// again after a pause while git refuses it with ErrVaultBeingWritten, up to
// len(siblingWriteWaits) times. The vault was read clean before the step, so
// what changed under it is a sibling's write. If the refusal outlasts the waits
// and the vault is dirty when read again, that is a vault holding uncommitted
// work like any other: report.Blocked names the files and the caller takes the
// blocked path, which mails the Mayor if the same files stay. Any other error,
// and a refusal that outlasts the waits on a clean vault, is the step's error.
func (s Sync) pastASiblingsWrite(ctx context.Context, report *SyncReport, step func(context.Context) (int, error)) (int, error) {
	moved, err := retryPastASiblingsWrite(ctx, s.wait, step)
	if err != nil && errors.Is(err, ErrVaultBeingWritten) {
		if dirty, readErr := s.Vault.Uncommitted(ctx); readErr == nil && len(dirty) > 0 {
			report.Blocked = dirty
			return 0, nil
		}
	}
	return moved, err
}

// retryPastASiblingsWrite runs step, a pull or a push of the vault, and runs it
// again after each of siblingWriteWaits while git refuses it with
// ErrVaultBeingWritten. wait is the pause, which ends early with an error when
// ctx does. Every verb that pulls or pushes the vault outside a sync goes
// through it too, so that none is the one that races a sibling's commit.
func retryPastASiblingsWrite(ctx context.Context, wait func(context.Context, time.Duration) error, step func(context.Context) (int, error)) (int, error) {
	moved, err := step(ctx)
	for _, pause := range siblingWriteWaits {
		if err == nil || !errors.Is(err, ErrVaultBeingWritten) {
			return moved, err
		}
		if waited := wait(ctx, pause); waited != nil {
			return 0, fmt.Errorf("%w (and waiting for the sibling's commit was cut short: %v)", err, waited)
		}
		moved, err = step(ctx)
	}
	return moved, err
}

// VaultRig is the rig name a stamp of a vault push carries: the vault is no
// rig mw lands stories in, but it is stamped the way one is.
const VaultRig = "vault"

// queueStamp leaves a chain stamp of the vault's head, the commit a push has
// just published, with no story: the chain-stamp job comments on none. It never
// fails the sync: whatever stops it is a note on the report.
func (s Sync) queueStamp(ctx context.Context, report *SyncReport) {
	if s.Stamps == nil {
		return
	}
	stamp := domain.Stamp{Rig: VaultRig, Host: s.Host, At: s.now().UTC()}
	var err error
	if stamp.Commit, err = s.Vault.Head(ctx); err == nil {
		if stamp.Branch, err = s.Vault.Branch(ctx); err == nil {
			stamp.Title, err = s.Vault.HeadSubject(ctx)
		}
	}
	if err == nil {
		err = s.Stamps.Append(ctx, stamp)
	}
	if err != nil {
		report.StampNote = firstLine(err.Error())
	}
}

// levelBoostConfig brings a Boost's config.toml level with the vault's
// hosts/boost-config.toml, as the vault's half has just pulled it
// (mw-gq6.593). Best effort, like the stamp: whatever stops it is a note on the
// report, never the sync's failure. The home's config is the source of the
// file, so it is left alone, as is any host while the home cannot be told.
func (s Sync) levelBoostConfig(ctx context.Context, report *SyncReport) {
	if s.BoostConfig == nil || s.BoostTarget == nil || s.Home == nil {
		return
	}
	if home, err := IsHome(ctx, s.Home, s.Host); err != nil || home {
		return
	}
	target, exists, err := s.BoostTarget.Read()
	if err != nil {
		report.ConfigNote = firstLine(err.Error())
		return
	}
	data, there, err := s.BoostConfig.Read()
	if err != nil {
		report.ConfigNote = firstLine(err.Error())
		return
	}
	if !exists || !there {
		return
	}
	parsed, err := domain.ParseConfigTOML(string(target))
	if err != nil {
		report.ConfigNote = firstLine(fmt.Sprintf("%s does not parse as TOML: %v", s.BoostTarget.Path(), err))
		return
	}
	tables, err := domain.BoostTablesOf(parsed)
	if err != nil {
		report.ConfigNote = firstLine(fmt.Sprintf("%s: %v", s.BoostTarget.Path(), err))
		return
	}
	out, appended, differing, err := domain.LevelBoostConfig(string(data), tables)
	if err != nil {
		report.ConfigNote = firstLine(fmt.Sprintf("%s: %v", s.BoostConfig.Path(), err))
		return
	}
	report.ConfigDiffers = differing
	if len(appended) == 0 {
		return
	}
	if err := s.BoostConfig.Write([]byte(out)); err != nil {
		report.ConfigNote = firstLine(fmt.Sprintf("writing %s: %v", s.BoostConfig.Path(), err))
		return
	}
	report.ConfigAppended = appended
}

// noteTicks leaves this host's timers' counts as TicksKey, unless the note
// there already says them (HostTicks.SaidBy). Best effort, as the counts are.
func (s Sync) noteTicks(ctx context.Context) {
	held := ReadHostTicks(ctx, s.Ticks)
	if !held.Known() {
		return
	}
	if kept, err := s.Tracker.Note(ctx, TicksKey(s.Host)); err == nil && held.SaidBy(ParseHostTicks(kept)) {
		return
	}
	_ = s.Tracker.SetNote(ctx, TicksKey(s.Host), held.Note())
}

// noteMwCommit leaves the commit of this host's mw for the other hosts to read.
// It is best effort, like the counts of the timers: a note that cannot be
// written costs the other host a reading and is not the sync's to fail.
func (s Sync) noteMwCommit(ctx context.Context) {
	if s.MwCommit != "" {
		_ = s.Tracker.SetNote(ctx, MwCommitKey(s.Host), s.MwCommit)
	}
}

// noteHarness leaves the version of this host's Claude Code for the home to
// read, as noteMwCommit leaves the commit; best effort.
func (s Sync) noteHarness(ctx context.Context) {
	if s.Harness != "" {
		_ = s.Tracker.SetNote(ctx, HarnessKey(s.Host), s.Harness)
	}
}

// recordLevelInTheOneDatabase is the beads half on a host whose notes go
// straight into the one database every host reads: the note of when this host
// was level and its timers' counts, written on every sync because nothing has
// to carry them anywhere; then, on the host that holds that database, a
// backup if one is due and a GC on its usual cadence. A backup that halts
// takes no note back — every other host already reads this one — and stops
// nothing, the GC included: it is local work on its own cadence, and a halted
// backup must not starve it (mw-gq6.449).
//
// On a host whose database is another's nothing here can halt, so a mark or
// note of a halt left from before is cleared: it can only be stale.
func (s Sync) recordLevelInTheOneDatabase(ctx context.Context, report SyncReport) (SyncReport, error) {
	at := s.now()
	noteErr := s.Tracker.SetNote(ctx, LastSyncKey(s.Host), at.UTC().Format(LastSyncFormat))
	s.noteTicks(ctx)
	s.noteMwCommit(ctx)
	s.noteHarness(ctx)
	s.noteAfterLanding(ctx)

	if report.Mode == BeadsSyncShared {
		ClearSyncHalt(ctx, s.SyncHalts)
		_ = s.Tracker.ClearNote(ctx, SyncHaltKey(s.Host))
	} else {
		s.backupIfDue(ctx, &report)
	}

	// The collection is local work on the database and has nothing to wait for
	// from the backup: a remote that keeps failing must not starve it (mw-gq6.449).
	if report.Mode == BeadsSyncBackup && !s.SkipBackup {
		s.collectTheOneDatabase(ctx, &report)
	}
	if noteErr != nil {
		return report, recordingLevelFailed(report.Mode, s.Host, noteErr)
	}
	report.At = at
	return report, nil
}

// backupIfDue runs the tracker's remote cycle as a backup of the one
// database when it has been at least BackupInterval since the last one got
// through, and says in report what came of it. A cycle that halts is marked
// the way any halt is — this host's own mark, and the note in the database —
// and its words kept for the report; one that gets through clears both and
// records when, so that the next is due BackupInterval from now. A backup
// that fails is never a failure of the sync: nothing any host reads waits on
// it.
func (s Sync) backupIfDue(ctx context.Context, report *SyncReport) {
	if s.SkipBackup {
		report.BackupSkipped = true
		return
	}
	if !s.dueForBackup(ctx) {
		return
	}
	if s.Network != nil && s.Network.Read(ctx).Metered {
		report.BackupMetered = true
		return
	}
	retried, err := s.syncTrackerMarking(ctx, report)
	report.Retried = retried
	if err != nil {
		report.BackupErr = err
		return
	}
	_ = s.Tracker.ClearNote(ctx, SyncHaltKey(s.Host))
	_ = s.Tracker.SetNote(ctx, LastBackupKey(s.Host), s.now().UTC().Format(LastSyncFormat))
	report.BackedUp = true
}

// dueForBackup reports whether it has been at least BackupInterval since the
// last backup of the one database got through. Never having backed up, and a
// note that cannot be read as a time, both read as due, the same as
// dueForGC.
func (s Sync) dueForBackup(ctx context.Context) bool {
	last, err := s.ownTimedNote(ctx, LastBackupKey(s.Host))
	if err != nil || last == "" {
		return true
	}
	at, err := time.Parse(LastSyncFormat, last)
	if err != nil {
		return true
	}
	return s.now().Sub(at) >= s.backupInterval()
}

// ownTimedNote reads a note this host left of a time it did something (the last
// backup, the last collection), as empty, never done, when the time is before
// the box's Up: the note is the old box's, left under a name this box now holds,
// and its interval is not this box's to wait out (mw-gq6.1434). The note is
// dated by itself, the one test being CloudState.NoteOfAnOlderBox, through
// boxBook. A note that is not a time is returned as it is.
func (s Sync) ownTimedNote(ctx context.Context, key string) (string, error) {
	said, err := s.Tracker.Note(ctx, key)
	if err != nil || said == "" {
		return said, err
	}
	at, perr := time.Parse(LastSyncFormat, strings.TrimSpace(said))
	if perr != nil {
		return said, nil
	}
	if readBoxBook(ctx, s.CloudBook, s.CloudPlan).older(s.Host, at) {
		return "", nil
	}
	return said, nil
}

// backupInterval is how long the host that holds the one database waits
// between two backups of it.
func (s Sync) backupInterval() time.Duration {
	if s.BackupInterval <= 0 {
		return DefaultBackupInterval
	}
	return s.BackupInterval
}

// takeLock waits for this host's sync lock, when Lock is set, and reports the
// release to call once the caller is done with it. A nil Lock is never mw's
// own choice, so it runs unlocked rather than refusing to sync.
func (s Sync) takeLock(ctx context.Context) (func(), error) {
	if s.Lock == nil {
		return func() {}, nil
	}
	release, err := s.Lock.Take(ctx)
	if err != nil {
		return nil, fmt.Errorf("syncing the beads database on %s: %w", s.Host, err)
	}
	return release, nil
}

// syncBeadsRecordingLevel runs the beads half with the note of when this host
// was level already in the database, so that the one cycle carries it out.
//
// A note that cannot be written does not keep the cycle from running — hosts
// that stay level in beads keep working — but it is still a failure, said after
// the cycle, and nothing is claimed to have been recorded.
func (s Sync) syncBeadsRecordingLevel(ctx context.Context, report SyncReport) (SyncReport, error) {
	key := LastSyncKey(s.Host)
	at := s.now()
	before, noteErr := s.Tracker.Note(ctx, key)
	if noteErr == nil {
		noteErr = s.Tracker.SetNote(ctx, key, at.UTC().Format(LastSyncFormat))
	}

	// The counts go out in the same cycle. They are a report and not a claim
	// that this host was level, so a cycle that halts leaves them where they are:
	// the next one carries fresher ones. They are best effort: a note that cannot
	// be written costs the other host a reading, and must not cost this one its
	// dispatch.
	s.noteTicks(ctx)
	s.noteMwCommit(ctx)
	s.noteHarness(ctx)
	s.noteAfterLanding(ctx)

	retried, err := s.syncTrackerMarking(ctx, &report)
	// A cycle that halted still went through the database, which keeps growing
	// whether or not the remote answers: the collection runs on its own
	// cadence either way (mw-gq6.449).
	s.maybeGC(ctx, &report)
	if err != nil {
		err = fmt.Errorf("syncing the beads database on %s: %w", s.Host, err)
		if noteErr == nil {
			if restoreErr := s.restoreNote(ctx, key, before); restoreErr != nil {
				err = fmt.Errorf("%w; and taking back the note of when %s was level: %v", err, s.Host, restoreErr)
			}
		}
		return report, err
	}
	// A sync that got level again is not halted any more, whatever it said
	// about itself earlier.
	_ = s.Tracker.ClearNote(ctx, SyncHaltKey(s.Host))
	report.Retried = retried
	if noteErr != nil {
		return report, fmt.Errorf("recording when %s was last level: %w", s.Host, noteErr)
	}
	report.At = at
	return report, nil
}

// maybeGC asks the tracker to reclaim disk space when it has been at least
// GCInterval since this host last did, and says in report whether it did.
// Nothing here is worth failing a sync over: a tracker that fails to collect
// leaves its words in the report, and the next sync tries again.
func (s Sync) maybeGC(ctx context.Context, report *SyncReport) {
	if !s.dueForGC(ctx) {
		return
	}
	s.gc(ctx, report)
}

// gc asks the tracker to reclaim disk space and records when, saying in
// report whether it did, or why not (mw-gq6.615): a failure is not recorded,
// so the next sync tries again.
func (s Sync) gc(ctx context.Context, report *SyncReport) {
	if err := s.Tracker.GC(ctx); err != nil {
		report.GCErr = err
		return
	}
	_ = s.Tracker.SetNote(ctx, LastGCKey(s.Host), s.now().UTC().Format(LastSyncFormat))
	report.GCed = true
}

// collectTheOneDatabase is the collection on the host that keeps the one
// database, on the cadence any other host's runs on, with the history squashed
// first when it is time to (maybeSquash).
func (s Sync) collectTheOneDatabase(ctx context.Context, report *SyncReport) {
	if !s.dueForGC(ctx) {
		return
	}
	report.Squashed, report.SquashErr = s.maybeSquash(ctx, *report)
	s.gc(ctx, report)
}

// maybeSquash squashes the beads history, when the config has turned Squash
// on, once it holds SquashAt commits and
// nothing can pull the old history back in: no backup has got through for
// BackupDownBeforeSquash, this sync's own included. It reports how many
// commits it folded, 0 when it did not, and why a squash it tried failed.
// Like the collection it never fails a sync: a history that cannot be counted
// or squashed is left as it was, for the next collection to try.
func (s Sync) maybeSquash(ctx context.Context, report SyncReport) (int, error) {
	if !s.Squash || s.History == nil || report.BackedUp || !s.backupDownFor(ctx, BackupDownBeforeSquash) {
		return 0, nil
	}
	commits, err := s.History.HistoryCommits(ctx)
	if err != nil {
		return 0, fmt.Errorf("counting the history: %w", err)
	}
	if commits < s.squashAt() {
		return 0, nil
	}
	if err := s.History.SquashHistory(ctx); err != nil {
		return 0, err
	}
	return commits, nil
}

// backupDownFor reports whether no backup of the one database has got through
// for at least down. One that never has is down; a note that cannot be read,
// or read as a time, is not: squashing on a guess is what this must not do.
func (s Sync) backupDownFor(ctx context.Context, down time.Duration) bool {
	last, err := s.Tracker.Note(ctx, LastBackupKey(s.Host))
	if err != nil {
		return false
	}
	if last == "" {
		return true
	}
	at, err := time.Parse(LastSyncFormat, last)
	if err != nil {
		return false
	}
	return s.now().Sub(at) >= down
}

// squashAt is how many commits the history may hold before it is squashed.
func (s Sync) squashAt() int {
	if s.SquashAt <= 0 {
		return DefaultSquashAt
	}
	return s.SquashAt
}

// dueForGC reports whether it has been at least GCInterval since this host
// last asked the tracker to reclaim disk space. Never having asked, and a
// note that cannot be read as a time, both read as due: better one collection
// too many than a cadence that silently never runs.
func (s Sync) dueForGC(ctx context.Context) bool {
	last, err := s.ownTimedNote(ctx, LastGCKey(s.Host))
	if err != nil || last == "" {
		return true
	}
	at, err := time.Parse(LastSyncFormat, last)
	if err != nil {
		return true
	}
	return s.now().Sub(at) >= s.gcInterval()
}

// gcInterval is how long this host waits between asking the tracker to
// reclaim disk space.
func (s Sync) gcInterval() time.Duration {
	if s.GCInterval <= 0 {
		return DefaultGCInterval
	}
	return s.GCInterval
}

// syncTracker runs one tracker synchronisation cycle. A merge conflict (bd
// exit 2) gets exactly one retry, after a short wait: the friction that
// motivated this was a conflict that halted `mw sync` and then cleared on its
// own, by hand, forty seconds later. Nothing else is retried — 4 because no
// retry can help, 3 because the tracker has already spent its own.
//
// A retry that clears reports the notice to print, naming what bd said the
// first time, and no error. A retry that does not clear returns the second
// halt with the first attempt's words folded in, so that a person reading it
// sees both.
func (s Sync) syncTracker(ctx context.Context) (string, error) {
	err := s.Tracker.Sync(ctx)
	halt, isHalt := Halted(err)
	if !isHalt || halt.Code != 2 {
		if isHalt {
			s.noteHalt(ctx, halt)
		}
		return "", err
	}
	firstSaid := halt.Said

	if waitErr := s.wait(ctx, ConflictRetryDelay); waitErr != nil {
		return "", err
	}
	if retryErr := s.Tracker.Sync(ctx); retryErr == nil {
		return fmt.Sprintf("conflict cleared on retry (bd said: %s)", firstSaid), nil
	} else if retryHalt, ok := Halted(retryErr); ok {
		retryHalt.Said = fmt.Sprintf("%s; retried, and bd said: %s", firstSaid, retryHalt.Said)
		s.noteHalt(ctx, retryHalt)
		return "", retryHalt
	} else {
		return "", retryErr
	}
}

// syncTrackerMarking runs syncTracker and keeps SyncHalts level with what it
// found: a halt records it, unless a halt already recorded is still there,
// and getting level again clears it. This is separate from noteHalt, which
// publishes the halt into the tracker for the other host to read once it
// can; SyncHalts is read straight by this host's own mw status and mw nudge,
// so it must not wait on the very sync that is stuck to carry the word.
func (s Sync) syncTrackerMarking(ctx context.Context, report *SyncReport) (string, error) {
	retried, err := s.syncTracker(ctx)
	if err != nil {
		RecordSyncHalt(ctx, s.SyncHalts, err, s.now())
	} else {
		ClearSyncHalt(ctx, s.SyncHalts)
		if saying, ok := s.Tracker.(TrackerRepackSaid); ok {
			report.RepackErr = saying.TakeRepackErr()
		}
	}
	return retried, err
}

// noteHalt writes SyncHaltKey once for a halt worth an alarm elsewhere — a
// merge conflict or a stuck working set — so that another host's sync reads it
// once it can. A note already there from an earlier halt is left alone, so it
// keeps naming when this run of halts began. Best effort: a note that cannot
// be written costs another host a reading, not this sync.
func (s Sync) noteHalt(ctx context.Context, halt *SyncHalt) {
	if halt.Code != 2 && halt.Code != 4 {
		return
	}
	key := SyncHaltKey(s.Host)
	if existing, err := s.Tracker.Note(ctx, key); err != nil || existing != "" {
		return
	}
	_ = s.Tracker.SetNote(ctx, key, FormatSyncHalt(SyncHaltInfo{At: s.now(), Said: halt.Said}))
}

// wait pauses for the given duration, or ends early when ctx does.
func (s Sync) wait(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// restoreNote puts a note back the way it was: the value it had, or no value at
// all when it had none.
func (s Sync) restoreNote(ctx context.Context, key, before string) error {
	if before == "" {
		return s.Tracker.ClearNote(ctx, key)
	}
	return s.Tracker.SetNote(ctx, key, before)
}

// now is the clock this sync reads.
func (s Sync) now() time.Time {
	if s.Now == nil {
		//mw:realclock the default of the injected Now, used where none is set
		return time.Now()
	}
	return s.Now()
}
