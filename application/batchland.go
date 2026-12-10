package application

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// BatchDir is where mw land keeps what each batch did: runs/batch/<rig>/<n>/,
// numbered from 1 per rig.
const BatchDir = "runs/batch"

// The files a batch's records hold: the order its branches were merged in and
// what became of each, the whole output of its one gate run, and its outcome,
// whose first word is "landed" or "held".
const (
	BatchOrderFile   = "merge-order.txt"
	BatchGateLogFile = "gate.log"
	BatchOutcomeFile = "outcome.txt"
	// BatchFixerFile is what became of the batch's fixer, when it had one:
	// why it was started, how it ended, and its word on what it touched.
	BatchFixerFile = "fixer.txt"
	// BatchFixerBundleFile is a git bundle of the commits the batch's fixer
	// left ahead of the batch it was given, kept when the batch is held so that
	// its work is not lost with the landing worktree (mw-gq6.865).
	BatchFixerBundleFile = "fixer.bundle"
	// BatchFixerLeftoversFile is what a fixer that did not end in success left
	// uncommitted in the landing, as a diff: the files are discarded from the
	// landing, and kept here (mw-qqxlwm3.1).
	BatchFixerLeftoversFile = "fixer-uncommitted.diff"
)

// The subjects of mw land's mail to the Mayor about a batch that did not land
// whole: Held when nothing of it landed, Set aside when the rest of it did.
// Each story that landed is mailed Landed, as mw next mails one.
const (
	MailHeld     = "Held"
	MailSetAside = "Set aside"
	// MailNotCommitted is the subject when a batch landed whole but its records
	// could not be committed in the vault (mw-gq6.554).
	MailNotCommitted = "Not committed"
	// MailSmokeFailed is the subject when the grist smoke made after a batch
	// landed failed: the batch is landed, and the rig's open stories are held
	// until a smoke passes (mw-gq6.626).
	MailSmokeFailed = "Smoke failed"
)

// BatchRecords is the port a batch's records are kept through, in the vault
// under BatchDir.
type BatchRecords interface {
	// NewBatch makes the directory of the rig's next batch and reports its
	// number: one more than the highest already there, 1 for the first.
	NewBatch(ctx context.Context, rig string) (int, error)

	// PutBatchFile writes one file of a batch's records and reports its path
	// from the vault's root.
	PutBatchFile(ctx context.Context, rig string, number int, name, contents string) (string, error)

	// BatchFilePath is where a file of a batch's records is, or is to be, on
	// disk: for a file git makes (a bundle) rather than one PutBatchFile writes.
	// Empty for a name or a batch that has no place.
	BatchFilePath(rig string, number int, name string) string
}

// BatchGivenBack is the part of a batch's records that takes a batch back: a
// batch that ran nothing and is no fault of its stories (BatchReport.noFault)
// gives its directory and its number back, as if it had not begun
// (mw-gq6.1925). A BatchRecords that is also BatchGivenBack is asked after such a
// batch has been held.
type BatchGivenBack interface {
	// GiveBackBatch removes the batch's directory when it holds nothing of the
	// batch's own, and gives its number back to those that number batches, when
	// no other batch has taken a higher one. A directory that holds a file is
	// kept, and the error says so.
	GiveBackBatch(ctx context.Context, rig string, number int) error
}

// BatchFolders is the part of a batch's records that guards its folder against
// another host's: the records of this landing are kept only in its own
// runs/batch/<rig>/<n> (mw-gq6.1665). A BatchRecords that is also BatchFolders
// is asked before the batch's records are committed.
type BatchFolders interface {
	// BatchTakenInOrigin reports whether the vault's origin, fetched, already
	// holds the folder of batch number of rig: another host's batch with this
	// landing's number, which this landing's files would overwrite. A vault
	// with no origin, or one that cannot be fetched, reports false.
	BatchTakenInOrigin(ctx context.Context, rig string, number int) (bool, error)

	// KeepBatchApart moves this checkout's folder of the batch out of the
	// numbered place, so that it is overwritten by nothing and overwrites
	// nothing, and writes why at the end of its outcome.txt. It reports the
	// folder's new path from the vault's root.
	KeepBatchApart(ctx context.Context, rig string, number int, why string) (string, error)
}

// BatchHistory reads the batch lines back, oldest first; none and no error when
// there are none.
type BatchHistory interface {
	Batches(ctx context.Context) ([]BatchMetric, error)
}

// BatchMetrics is where mw land keeps its batch lines, in the same appended
// file the daily snapshots are in. The real adapter is infrastructure/vault;
// the fake is apptest.FakeBatchMetrics.
type BatchMetrics interface {
	BatchHistory
	AppendBatch(ctx context.Context, metric BatchMetric) error
}

// BatchLand is mw land <rig> (plans/0117, Land Rush 3): it lands the stories
// mw next queued on a rig that lands in batches, several under one gate run.
//
// In a landing worktree detached at the target branch as the origin has it, it
// merges each queued story's branch as the origin has it (mw/<id>), oldest
// queued first, by the rig's union rules; a branch that does not merge is set
// aside with git's conflict list, and one with a commit signed as a machine's
// work (AIAttribution) is set aside, never merged, naming the commit. It
// raises the rig's version once for the batch, with one changelog entry per
// story; it runs the rig's tests once on the batch, under the host's gate lock and the calm rule, and after them the rig's
// changed-specs command once on the union of the specs the batch added or changed (mw-gq6.627); and only when
// those pass does it push the target branch, which is a fast-forward of what
// the origin had, never forced. Each story merged is then closed run=landed,
// naming the batch's commit and its own merge commit, with a chain stamp and a
// ledger line naming the batch; the rig's checkout is brought up, and the
// after-landing command and the grist smoke run once. A set-aside story stays
// queued, or is handed back (handBackRepeaters), and the Mayor is mailed its name
// and its conflict.
//
// A red gate, a batch of which nothing merged, and a push that fails push
// nothing: the batch is held, every story in it not handed back stays queued, and
// the Mayor is mailed each story and why. The fixer that mends a held batch is Land Rush 5's;
// a batch of which nothing merged only because every branch conflicts is given
// it too.
//
// What the batch did is kept under runs/batch/<rig>/<n>/ either way. A dry run
// reads the queue and prints the batch it would make, and does nothing else.
type BatchLand struct {
	// Next is the close-out mw next is, and is used for what a landing does the
	// same way for a story and for a batch: its ports, its fetch and push tried
	// again on passing faults, its gate under the gate lock and the calm rule,
	// its changelog entries, its chain stamps, its after-landing command and
	// smoke, and its mail.
	Next    Next
	Records BatchRecords
	// Metrics, when set, is given a line for the batch once it is over
	// (BatchMetric), whether it landed or was held. Nil keeps none.
	Metrics BatchMetrics
	DryRun  bool
	// Fix lets a batch that was set aside or red be given its one fixer
	// (Land Rush 5): a session of the seat, assembled by Next.Boot and run
	// through Next.Runner, in the batch's landing worktree. Without it such a
	// batch is landed or held as Land Rush 3 lands or holds it.
	Fix bool
	// One takes only the oldest queued story, whatever else is queued: how a
	// rig flipped back to landing = each lands what was left in its queue, one
	// story at a time (the follower's batch-land job, Land Rush 4).
	One bool
	// Only, when set, takes just these queued stories, and Without leaves these
	// queued ones out of the batch (mw land --only, --without): the follower
	// lands a held batch's stories in parts through them, the Mayor leaves a
	// suspect out by hand (mw-6ww.119.11.1.2). What they skip stays queued.
	Only    []string
	Without []string
	// Apart, when set, is where the grist smoke of a landed batch is handed
	// to be made in a process of its own, so that mw land ends without it
	// (mw-apvyg8j). Nil makes the smoke in mw land, as the process that is
	// handed one (SmokeLanded) does.
	Apart SmokeApart
	// Claim is the rig's batch claim across hosts, taken before the merge slot
	// and held until the batch has landed or been held; an mw land that finds
	// another host's batch holding it lands nothing (mw-gq6.1616). The zero
	// Claim takes none.
	Claim BatchClaim
	// SmokeHere says the smoke is made by this BatchLand, whatever Apart is:
	// set by SmokeLanded, so that the process handed a smoke does not hand it
	// on.
	SmokeHere bool
	// HandOn is the follower's ask to hand the batch on (BatchHandOn), read every
	// HandOnPoll (zero: the const) while the batch waits for its first turn at the
	// gate lock: asked, it ends there held, nothing landed (mw-gq6.1917).
	HandOn     BatchHandOn
	HandOnPoll time.Duration

	// slot is the merge slot Run holds, once it does.
	slot *batchSlot
}

// BatchStory is one queued story as a batch took it, in the order it was
// merged.
type BatchStory struct {
	ID       string
	Title    string
	QueuedAt time.Time
	// Branch is the story's branch as the origin has it, which is what is
	// merged: a story queued on the other host has no branch here of its own.
	Branch  string
	Commits int
	// OnTarget says the branch held nothing beyond the target when the batch
	// merged it: another landing had put its work there already, and wrote its
	// What's new line, so the batch writes none for it (mw-gq6.514).
	OnTarget bool

	// Merge is the commit the batch was at once this story was merged into it,
	// FastForward that the merge simply moved onto its branch, and Unioned the
	// files the rig's union rules settled. Empty when it was set aside.
	Merge       string
	FastForward bool
	Unioned     []string
	// Regenerated are the generated files the merge settled by running the rig's
	// generator (regenerated_files).
	Regenerated []Regeneration

	// Why says why it was set aside, and Conflicts are git's conflict lines
	// when it was because the branch conflicts with the batch.
	Why       string
	Conflicts []string
	// ConflictFiles are the paths the merge conflicted in, as the landing read
	// them, also kept on the story (ConflictFilesField).
	ConflictFiles []string
	// ByFixer says the story was set aside and the batch's fixer merged it.
	ByFixer bool
	// ConflictSetAsides is how many batches, this one included, set the story
	// aside for a conflict (BatchConflictsField); HandedBack says this one gave it
	// back to a Builder: for the second time (MaxBatchConflicts), or at once when
	// it ConflictsWithTarget, not merging into the target even without its mates.
	ConflictSetAsides   int
	HandedBack          bool
	ConflictsWithTarget bool
	// ConflictsWithLanded says the story, set aside for a conflict, does not merge
	// onto the main its batch landed either (tryOnLandedMain): handed back at once.
	ConflictsWithLanded bool

	detail StoryDetail
	path   domain.Path
}

// BatchReport is what mw land did, or with DryRun what it would do.
type BatchReport struct {
	Rig    string
	Host   string
	Mode   domain.LandingMode
	Target string
	Number int
	DryRun bool

	// Base is the commit the target branch was at on the origin when the batch
	// began; Commit the batch's commit, pushed when Landed.
	Base   string
	Commit string

	// tags is what became of the release tags in the batch's range, as the
	// whole batch's; each story's mail takes its own part (PublishedTags.ForStory).
	tags PublishedTags

	// Queue is every story the batch took, oldest queued first; Merged and
	// SetAside are the two parts of it.
	Queue    []BatchStory
	Merged   []BatchStory
	SetAside []BatchStory

	Version string
	Tested  bool
	// changelogFiles and changelogWritten are the What's new lines mw wrote
	// into the batch at its version bump, and writtenAfterFixer says its fixer
	// had ended by then: the Held mail names them when a failing test names
	// the file (mw-gq6.942).
	changelogFiles    []string
	changelogWritten  []domain.ChangelogEntry
	writtenAfterFixer bool
	// Gate is the last run of the rig's tests on the batch: the one, or the
	// one mw made once the fixer had ended.
	Gate Checked
	// GateLog is what the last gate ran, as gate.log holds it: the rig's
	// tests, and after them the rig's changed-specs command when the batch
	// added or changed a spec (mw-gq6.627). Gate is then the run that decided.
	GateLog string
	// GateRuns are the runs of the rig's tests the batch made, and GateTook
	// how long they took together.
	GateRuns int
	GateTook time.Duration
	// RedAt is when the rig's tests first failed on the batch; zero when they
	// never did.
	RedAt time.Time
	// RedAloneBack is the story of a batch of one whose tests were red, handed
	// back to a Builder because a batch held it red alone before (mw-gq6.1634).
	RedAloneBack []BatchStory
	// gate is what the batch's gate runs measured of the rig's tests and the
	// host, as a close-out's does: each story the batch lands has it written
	// into its result file as its benchmark (mw-gq6.966).
	gate gateRecord
	// Fixer is the one fixer the batch was given (Land Rush 5), nil when it
	// was given none.
	Fixer *BatchFixing
	// HeldOnMainRed says the batch was held because main's own red failed its
	// tests too (the bug that carries it named in Held): the batch's line then
	// holds Base as main's head (mw-gq6.1704).
	HeldOnMainRed bool
	// handedOn says the follower had the batch handed on before its gate (heldErr).
	handedOn bool
	// leftQueued says the batch was held for the host's sake (it gave way, or was
	// still busy) after it began, before any fixer was started: nothing ran and
	// every story stays queued, no fault of theirs, so the Mayor is mailed no Held
	// for it (mw-gq6.1923).
	leftQueued bool
	// mergeRules are the rig's files' rules the batch merged its queue by, read
	// as the batch began (mergeAll): the hand-back reads the rig's file again and
	// tries a story afresh when it says otherwise by then (retryOnNewRules).
	mergeRules domain.MergeRules
	// mainTests and mainBug are the tests main fails alone, by main's names, and
	// the bug that carries them, of a batch held on main's red: its line keeps
	// them for the rig's next batch to run them again first (mw-gq6.1706).
	mainTests  []string
	mainBug    string
	mainTitles map[string]string
	// failingOwner is the one story of the batch whose branch alone changed
	// the files of the tests that failed (findFailingOwner); empty when none.
	failingOwner string
	// changelogChecked are the stories whose What's new line the rig's changelog
	// check has been run on in this batch (changelogWhy), each with the why it was
	// refused or empty, so a batch made again neither runs it twice nor merges
	// a story it refused.
	changelogChecked map[string]string
	// changelogRead is each story's What's new entry read before it was merged.
	changelogRead changelogReads
	// leftOutRed says a story was left out of the batch for the tests it failed
	// and the rest made again without it (leaveRedStoryOut), which is done once;
	// landing is then the worktree the batch was made again in.
	leftOutRed bool
	landing    string
	// green records the stories landed by the first push before the fixer is
	// given a story set aside (batchgreenfirst.go); nil when none was made.
	green *greenRecord

	Landed bool
	// Held is why nothing of the batch landed, empty when it landed.
	Held string

	// Closed are the stories closed once landed; Checkout what became of the
	// rig's own checkout.
	Closed []string
	// DemoHeld are the landed demos left open, waiting for the Governor's
	// "Looks good" and not closed.
	DemoHeld []string
	Checkout Advanced
	RigDir   string

	Records   []string
	Committed []string
	Mailed    []string
	Notes     []string
	// MainLabels says of each failing test of the batch's gate whether it fails
	// on main too (mw-gq6.929).
	MainLabels string
	// MainNotChecked is why the batch's failing tests were not run alone on main,
	// when they were not (mw-gq6.1454): the mail opens with it.
	MainNotChecked string

	// versionCommit is the commit that raised the batch's version: no work of
	// any story's, and so left out of the files the rig's related-tests line is
	// given (mw-gq6.601).
	versionCommit string
}

// Label names the batch in a sentence: "batch 3 of lampas".
func (r BatchReport) Label() string { return BatchLabel(r.Rig, r.Number) }

// noFault says the batch was held and it is no fault of its stories: it was
// handed on before its gate, the host gave way or was still busy before any fixer
// started, or main's own red (or a host gap) failed it with no fixer run. Nothing
// of theirs failed, every story stays queued, and the next batch, or the carrier
// bug of main's red, is the word the Mayor has (mw-gq6.1925). It is the one
// reading of keepRecords, keepMetric and mailTheMayor.
func (r BatchReport) noFault() bool {
	return r.Held != "" && !r.Landed && (r.handedOn || r.leftQueued || r.HeldOnMainRed)
}

// ranNothing says a no-fault held batch ran no gate and so left nothing to keep:
// no records, no metrics line and no batch number. One held on main's red ran its
// gate, and its line is what the rule that waits on main's head reads (mw-gq6.1704),
// so it keeps both.
func (r BatchReport) ranNothing() bool { return r.noFault() && !r.HeldOnMainRed }

// BatchLabel names batch number of rig in a sentence, as the batch's version
// commit names it: "Version <v> (batch 3 of lampas)".
func BatchLabel(rig string, number int) string {
	return fmt.Sprintf("batch %d of %s", number, rig)
}

// gateOnTheBatch is the one run of the rig's tests, as what it says names it.
const gateOnTheBatch = "the rig's tests on the batch"

// Run lands the queue of rig, or with DryRun says what it would land. The
// error is what stopped it, or the batch held; a batch of which some stories
// landed and some were set aside is no error.
func (b BatchLand) Run(ctx context.Context, rig string) (BatchReport, error) {
	// A batch goes ahead of single stories' checks and close-outs in every queue it
	// waits in: the merge slot, the gate lock and the test-runner slots (mw-gq6.1450).
	ctx = WithQueuePrecedence(ctx)
	n := b.Next
	// A batch is not a story: no close-out mark is written for it.
	n.CloseOuts = nil
	report := BatchReport{Rig: rig, Host: n.Host, DryRun: b.DryRun}
	switch {
	case n.Tracker == nil || n.Vault == nil || n.Worktrees == nil || n.Landing == nil || n.Checks == nil || n.Slot == nil || b.Records == nil:
		return report, fmt.Errorf("landing a batch: it needs a work tracker, a vault, worktrees, a landing, the rig's checks, a merge slot and the batch records")
	case n.Host == "":
		return report, fmt.Errorf("landing a batch: which host is this? set MW_HOST, or host in the config file")
	case strings.TrimSpace(rig) == "":
		return report, fmt.Errorf("landing a batch: of which rig?")
	}
	rigDir, checkedOut := n.Rigs[rig]
	if !checkedOut {
		return report, fmt.Errorf("landing a batch of %s: the rig is not checked out on %s: add it under [rigs] in the config file", rig, n.Host)
	}
	report.RigDir = rigDir

	var rules domain.EpicRequirements
	if n.Rules != nil {
		read, unknown, err := n.landingRequirements(ctx, rig)
		if err != nil {
			return report, fmt.Errorf("landing a batch of %s: the rig's file could not be read: %w", rig, err)
		}
		rules = read
		for _, key := range unknown {
			report.Notes = append(report.Notes, fmt.Sprintf("%s/%s.toml has a key this mw does not know: %s (rebuild mw on %s)", RigsDir, rig, key, n.Host))
		}
		for _, warning := range rules.Warnings {
			report.Notes = append(report.Notes, fmt.Sprintf("%s/%s.toml: %s", RigsDir, rig, warning))
		}
	}
	report.Mode = rules.LandingSettings().Mode

	// What the close-out's helpers note on the way, gathered into the report.
	var nr NextReport
	gather := func() {
		report.Notes = append(report.Notes, nr.Notes...)
		nr.Notes = nil
	}
	noted := len(report.Notes)
	if err := b.readQueue(ctx, rig, rigDir, &report, &nr, rules.LandingSettings().BatchMax); err != nil {
		gather()
		return report, err
	}
	if len(report.Queue) == 0 {
		n.print(report.String())
		return report, nil
	}

	if b.DryRun {
		b.dryRun(ctx, rigDir, &report)
		gather()
		n.print(report.String())
		return report, nil
	}

	// The rig's batch claim across hosts: one batch of a rig at a time on any
	// host, taken before the merge slot so that no host waits for the slot of a
	// batch another host is landing (mw-gq6.1616).
	claimSaid, unclaim, claimed := b.claimTheRig(ctx, rig, &report)
	if !claimed {
		gather()
		n.print(report.String())
		return report, nil
	}
	defer unclaim()

	// The rig's merge slot on this host, as a close-out takes it: no other
	// landing of the rig here while the batch is made, tested and pushed.
	holding, err := n.Slot.Take(ctx, rigDir, fmt.Sprintf("mw land on %s, landing a batch of %s", n.Host, rig))
	if err != nil {
		gather()
		return report, fmt.Errorf("landing %s: the merge slot could not be taken: %w", rig, err)
	}
	b.slot = &batchSlot{holding: holding}
	b.Next.SlotYield = b.slot.yield
	b.Next.SlotShared = b.slot.shared
	release := func() {
		report.Notes = append(report.Notes, b.slot.notes...)
		if err := holding.Release(ctx); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the merge slot of %s could not be given back: %v", rig, err))
		}
	}
	// The queue and the target are read again now that the slot is ours. A
	// batch that waited for it while the batch before it was made, tested and
	// pushed read a queue that batch has since landed and a target it has since
	// moved: landing those stories again wrote their What's new lines a second
	// time, under the version the batch before had raised (mw-gq6.514).
	report.Notes = append(report.Notes[:noted], claimSaid...)
	if err := b.readQueue(ctx, rig, rigDir, &report, &nr, rules.LandingSettings().BatchMax); err != nil {
		release()
		gather()
		return report, err
	}
	if len(report.Queue) == 0 {
		release()
		report.Notes = append(report.Notes, "the batch before this one landed the whole queue while this one waited for the merge slot")
		gather()
		n.print(report.String())
		return report, nil
	}
	if report.Number, err = b.Records.NewBatch(ctx, rig); err != nil {
		release()
		gather()
		return report, fmt.Errorf("landing %s: the batch's records could not be begun: %w", rig, err)
	}

	// The batch's stories are held while it runs: their leases lapsed while they
	// queued, and a sweep must not take a story the batch has landed for stuck
	// before the batch has closed it (mw-5r3p30.1206).
	unhold := b.holdQueue(ctx, report.Queue, report.Number)
	defer unhold()

	// The landing is cut at the very commit read as the base, never at the
	// branch's name: the version is raised from what the base holds, and a
	// landing cut later than its base would take the version the batch before
	// raised for one the batch raised itself.
	dir, err := n.Landing.OpenLanding(ctx, rigDir, report.Base)
	if err != nil {
		report.Held = fmt.Sprintf("a landing of %s at %s could not be opened: %v", rig, shortCommit(report.Base), err)
	} else {
		report.green = b.greenRecorder(rigDir, &nr)
		b.landIn(ctx, dir, rigDir, rules, &report, &nr)
		// A batch made again without a story that was red is in a worktree of its
		// own: the first was taken away when it was made.
		if report.landing != "" {
			dir = report.landing
		}
		if report.Held != "" {
			b.bundleFixer(ctx, dir, &report)
		}
		if err := n.Landing.CloseLanding(ctx, rigDir, dir); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, err))
		}
	}

	b.tryOnLandedMain(ctx, rigDir, rules.MergeRules(), &report)
	b.retryOnNewRules(ctx, rigDir, &report)
	b.handBackRepeaters(ctx, &report)
	b.handBackRedAlone(ctx, &report)
	if report.Landed {
		b.noteSetAside(ctx, &report)
	}

	// The grist smoke sends every example of every app the batch touched, and
	// nothing it does needs the rig's merge slot or holds back a mail: the
	// landed tail lets the slot go before it, and the next landing of the rig
	// goes ahead meanwhile (mw-gq6.626).
	if report.Landed {
		b.recordLanded(ctx, rigDir, &report, &nr, release)
	} else {
		release()
	}
	b.keepRecords(ctx, &report)
	b.keepMetric(ctx, &report)
	b.mailTheMayor(ctx, &report, &nr)
	b.commit(ctx, &report)
	gather()
	n.print(report.String())
	return report, report.heldErr()
}

// readQueue reads the batch as it stands: the stories queued for it, then, when
// there are any, the rig brought up to date with the remote, the target's head
// as Base and each story's branch at the remote.
func (b BatchLand) readQueue(ctx context.Context, rig, rigDir string, report *BatchReport, nr *NextReport, batchMax int) error {
	n := b.Next
	queue, err := b.queued(ctx, rig, report, batchMax)
	if err != nil {
		return err
	}
	report.Queue = queue
	if len(queue) == 0 {
		return nil
	}
	report.Target = queue[0].path.Branch
	if err := n.fetchRetrying(ctx, nr, rigDir); err != nil {
		return fmt.Errorf("landing %s: the rig could not be brought up to date with %s: %w", rig, n.remote(), err)
	}
	base := StartPoint(n.remote(), report.Target)
	if report.Base, err = n.Landing.RefHead(ctx, rigDir, base); err != nil {
		return fmt.Errorf("landing %s: %s could not be read: %w", rig, base, err)
	}
	for i := range report.Queue {
		s := &report.Queue[i]
		s.Branch = StartPoint(n.remote(), StoryBranch(s.ID))
	}
	return nil
}

// queued are the stories queued for batch landing on rig, on any host,
// oldest queued first, all targeting the branch the oldest targets.
//
// A batch takes at most the rig's batch_max of them (the oldest): batch_max is
// not only when a batch is due but how many it takes, since a bigger batch has
// a bigger related-tests gate and more ways to go red (mw-gq6.1262). The rest
// stay queued for the next batch.
func (b BatchLand) queued(ctx context.Context, rig string, report *BatchReport, batchMax int) ([]BatchStory, error) {
	n := b.Next
	work, err := readRetrying(ctx, n, nil, "the claimed stories", func() (WorkInHand, error) { return n.Tracker.WorkInHand(ctx) })
	if err != nil {
		return nil, fmt.Errorf("landing a batch of %s: the queued stories could not be read: %w", rig, err)
	}
	for _, detail := range work.QueuedHeld() {
		if path, err := detail.Path(); err == nil && path.Rig == rig {
			if mark, taken := batchHolding(detail, n.now()); taken {
				report.Notes = append(report.Notes, fmt.Sprintf("%s is in %s, landing on %s since %s: it was held after that batch took it, and the batch lands it, so it is not in this one",
					detail.Story.ID, mark.inBatchWords(rig), mark.By, mark.Since.UTC().Format(QueuedClock)))
				continue
			}
			report.Notes = append(report.Notes, fmt.Sprintf("%s is queued, but it is held, so it is left out: release it and the next batch takes it", detail.Story.ID))
		}
	}
	var queue []BatchStory
	for _, detail := range work.Queued() {
		path, err := detail.Path()
		if err != nil {
			b.handBackUnreadablePath(ctx, rig, detail, err, report)
			continue
		}
		if path.Rig != rig {
			continue
		}
		queue = append(queue, BatchStory{ID: detail.Story.ID, Title: detail.Story.Title, QueuedAt: detail.QueuedAt, detail: detail, path: path})
	}
	SortOldestQueued(queue)
	queue = b.narrow(queue, report)
	queue = b.leaveOutHeldAlone(ctx, rig, queue, report)
	queue = b.leaveCarrierFirst(ctx, rig, queue, report)
	if len(queue) == 0 {
		return nil, nil
	}
	target := queue[0].path.Branch
	kept := queue[:0]
	for _, s := range queue {
		if s.path.Branch != target {
			report.Notes = append(report.Notes, fmt.Sprintf("%s targets %s, not %s, so it waits for a batch of its own", s.ID, s.path.Branch, target))
			continue
		}
		kept = append(kept, s)
	}
	if b.One && len(kept) > 1 {
		kept = kept[:1]
	}
	if batchMax > 0 && len(kept) > batchMax {
		for _, s := range kept[batchMax:] {
			report.Notes = append(report.Notes, fmt.Sprintf("%s is queued, but this batch takes only %d (batch_max), so it waits for the next batch", s.ID, batchMax))
		}
		kept = kept[:batchMax]
	}
	return kept, nil
}

// narrow keeps of the queue what --only names and leaves out what --without
// names, each said in the report: what it skips stays queued for the next batch.
func (b BatchLand) narrow(queue []BatchStory, report *BatchReport) []BatchStory {
	if len(b.Only) == 0 && len(b.Without) == 0 {
		return queue
	}
	queuedIDs := storyIDs(queue)
	for _, id := range b.Only {
		if !slices.Contains(queuedIDs, id) {
			report.Notes = append(report.Notes, fmt.Sprintf("%s was asked for with --only, but it is not queued, so it is not in this batch", id))
		}
	}
	var kept []BatchStory
	for _, s := range queue {
		switch {
		case len(b.Only) > 0 && !slices.Contains(b.Only, s.ID):
			// Not asked for: it waits, and says nothing of it.
		case slices.Contains(b.Without, s.ID):
			report.Notes = append(report.Notes, fmt.Sprintf("%s is left out of this batch (--without): it stays queued for the next", s.ID))
		default:
			kept = append(kept, s)
		}
	}
	return kept
}

// leaveOutHeldAlone takes out of the queue each story whose tests were red when
// it was landed alone since the rig last landed a batch: it made the batch it
// was in red, and with it at the head every later batch would be red too, the
// rest of the queue waiting behind it (mw-gq6.1246). Its hold was mailed; it is
// taken again once a batch of the rig lands, or when nothing else is queued; a batch of it
// alone that is red again hands it back to a Builder (handBackRedAlone).
func (b BatchLand) leaveOutHeldAlone(ctx context.Context, rig string, queue []BatchStory, report *BatchReport) []BatchStory {
	if b.Metrics == nil {
		return queue
	}
	alone := HeldRedAlone(rigBatches(readBatches(ctx, b.Metrics), rig))
	if len(alone) == 0 {
		return queue
	}
	var kept, out []BatchStory
	for _, s := range queue {
		if _, held := alone[s.ID]; held {
			out = append(out, s)
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) == 0 {
		return queue
	}
	for _, s := range out {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was held red alone in %s since the rig last landed, so it is left out: the rest land without it, and it is taken again once a batch of %s lands",
			s.ID, BatchLabel(rig, alone[s.ID]), rig))
	}
	return kept
}

// SortOldestQueued puts a queue in the order a batch merges it: oldest queued
// first. A story with no queued time was queued by an mw that recorded none,
// before any that has one; ties go by when the story was first claimed, then
// by id, so that the order never depends on the tracker's.
func SortOldestQueued(queue []BatchStory) {
	sort.SliceStable(queue, func(i, j int) bool {
		a, b := queue[i], queue[j]
		if !a.QueuedAt.Equal(b.QueuedAt) {
			return a.QueuedAt.Before(b.QueuedAt)
		}
		if !a.detail.Started.Equal(b.detail.Started) {
			return a.detail.Started.Before(b.detail.Started)
		}
		return a.ID < b.ID
	})
}

// dryRun reads what the batch would merge: each story's branch at the origin,
// and how many commits it holds beyond the target. Nothing is merged.
func (b BatchLand) dryRun(ctx context.Context, rigDir string, report *BatchReport) {
	for i := range report.Queue {
		s := &report.Queue[i]
		if _, err := b.Next.Landing.RefHead(ctx, rigDir, s.Branch); err != nil {
			s.Why = fmt.Sprintf("its branch %s is not at the rig's origin", s.Branch)
			continue
		}
		if ahead, err := b.Next.Landing.Ahead(ctx, rigDir, s.Branch, report.Base); err == nil {
			s.Commits = ahead
		}
	}
}

// landIn makes the batch in the landing worktree dir: merges, the version, the
// one gate run and the push. It says Landed, or Held and why.
func (b BatchLand) landIn(ctx context.Context, dir, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) {
	n := b.Next
	// A rig whose last batch was held on main's own red is not gated again for a
	// move of main's head that left that red alone (mw-gq6.1706).
	if b.mainStillRed(ctx, rigDir, report, nr) {
		return
	}
	b.mergeAll(ctx, dir, rigDir, rules, report, nr)
	// A branch set aside for its conflicts is the fixer's to merge, before the
	// version is raised and the tests are run: what it merges then gets its
	// changelog entry, and the batch is tested once, after it. But only a batch
	// of which every branch was set aside for its conflicts is given it before
	// the push: only when nothing is left for the fixer to merge, or none can
	// start, is that batch held. A batch of which some branches merged lands
	// those first, tested as merged, and the ones set aside are not waited for:
	// the green part is never held for a fixer, which a slow one held for 13
	// hours in batch 595 of lampas (mw-qqxlwm3.2). handBackRepeaters says which
	// of them stay queued.
	if b.mayFix() && report.conflicted() && len(report.Merged) == 0 {
		why := fmt.Sprintf("%s set aside for conflicts", strings.Join(storyIDs(report.SetAside), ", "))
		if !b.fix(ctx, dir, rigDir, rules, report, why, nr) {
			return
		}
	}
	if len(report.Merged) == 0 {
		report.Held = "no branch of the batch merged onto " + report.Target
		if report.Fixer != nil && report.Fixer.Started {
			report.Held += ", even after its fixer " + report.Fixer.Name + " had ended"
		}
		return
	}

	if !b.raiseVersion(ctx, dir, rigDir, rules, report, nr) {
		return
	}

	gate := b.runGate(ctx, dir, rigDir, report, nr)
	// A batch whose failing tests fail on the target branch alone is not the
	// stories' to fix: no fixer is started, and the batch is held on the bead that
	// carries main's red (mw-gq6.645).
	if gate.Err == nil && !gate.Checked.NotRun && !gate.Checked.Passed && report.Fixer == nil {
		bc, red := b.mainAlone(ctx, rigDir, report, nr, gate.Checked)
		if red != nil {
			if n.holdBatchOnMainRed(ctx, bc, nr, red) {
				report.HeldOnMainRed = true
				report.keepMainRed(red)
				report.Held = fmt.Sprintf("main is red: %s, carried by %s; no fixer was started and the stories stay queued", red.tests(), red.Bug)
				if red.Gap != nil {
					report.Held = fmt.Sprintf("host gap: %s: %s; %s passes %s by name; carried by %s; no fixer was started and the stories stay queued", red.Gap.Host, red.Gap.Line, red.Gap.Home, red.tests(), red.Bug)
				}
				return
			}
		}
	}
	// A red batch of which one story's branch alone changed the files of the
	// failing tests lands the rest first: that story is left out, queued with the
	// tests it failed, and the others are tested as merged without it and pushed,
	// not held for a fixer or for the drain to land them in parts
	// (mw-qqxlwm3.6).
	if gate.Err == nil && !gate.Checked.NotRun && !gate.Checked.Passed && report.Fixer == nil {
		b.findFailingOwner(ctx, rigDir, report)
		if redo, remade := b.leaveRedStoryOut(ctx, &dir, rigDir, rules, report, nr, report.failingOwner); remade {
			gate = redo
		}
	}
	if report.Held != "" {
		return
	}
	// A red batch is given its one fixer, unless it had it already; once the
	// fixer has ended mw runs the tests again itself: its word is not the gate.
	if gate.Err == nil && !gate.Checked.NotRun && !gate.Checked.Passed && b.mayFix() && report.Fixer == nil {
		if !b.fix(ctx, dir, rigDir, rules, report, fmt.Sprintf("%s failed: `%s`", gateOnTheBatch, gate.Checked.Command), nr) {
			// A fixer that failed on a red batch holds the green part no longer, when
			// the batch can say which story made it red (mw-qqxlwm3.6).
			redo, remade := b.leaveRedStoryOutAfterFixer(ctx, &dir, rigDir, rules, report, nr)
			if !remade || report.Held != "" {
				return
			}
			gate = redo
		} else if !b.noteFixerMerged(ctx, dir, rigDir, rules, report, nr) {
			return
		} else {
			gate = b.runGate(ctx, dir, rigDir, report, nr)
		}
	}
	after := ""
	if report.Fixer != nil && report.Fixer.Started {
		after = ", after its fixer " + report.Fixer.Name + " had ended, and no second fixer is started"
	}
	switch {
	case errors.Is(gate.Err, ErrHandedOn):
		report.Held, report.handedOn = gate.Err.Error(), true
		// What this batch counted is discarded with it (mw-gq6.1920).
		b.uncountSetAsides(ctx, report)
		return
	case isGivesWay(gate.Err):
		// The host gave way after the batch began: nothing more of the gate was
		// started, the stories stay queued for the next landing (mw-2891blf.19).
		report.Held = gate.Err.Error() + after + "; the stories stay queued"
		report.leftQueued = after == ""
		return
	case isHostStillBusy(gate.Err):
		// The host's load and not the stories': nothing ran, no fixer was
		// started, and the stories stay queued for the next landing.
		report.Held = gate.Err.Error()
		report.leftQueued = after == ""
		return
	case gate.Err != nil:
		report.Held = fmt.Sprintf("%s could not be run%s: %v", gateOnTheBatch, after, gate.Err)
		return
	case gate.Checked.NotRun:
		report.Held = fmt.Sprintf("%s could not be run%s: `%s` did not start", gateOnTheBatch, after, gate.Checked.Command)
		return
	case !gate.Checked.Passed:
		report.Held = fmt.Sprintf("%s failed%s: `%s`", gateOnTheBatch, after, gate.Checked.Command)
		if gate.Said != "" {
			report.Held += " (" + gate.Said + ")"
		}
		return
	}

	commit, err := n.Landing.RefHead(ctx, dir, "HEAD")
	if err != nil {
		report.Held = fmt.Sprintf("the batch's commit could not be read: %v", err)
		return
	}
	if err := n.pushRetrying(ctx, nr, dir, report.Target); err != nil {
		if Rejected(err) {
			report.Held = fmt.Sprintf("%s moved on at %s while the batch was made and tested, and mw forces nothing: %v", report.Target, n.remote(), firstLine(err.Error()))
		} else {
			report.Held = fmt.Sprintf("the push to %s failed: %v", report.Target, firstLine(err.Error()))
		}
		return
	}
	// Outside the landed tail, and why (outsideTheTail, landedtail.go).
	report.tags = n.publishTags(ctx, nr, dir, report.Base, versionTagsOf(report.Merged))
	report.Commit, report.Landed = commit, true
	b.fixAfterPush(ctx, dir, rigDir, rules, report, nr)
}

// allOnTarget says every story the batch merged was on the target already.
func (r BatchReport) allOnTarget() bool {
	for _, s := range r.Merged {
		if !s.OnTarget {
			return false
		}
	}
	return true
}

// runGate is one run of the rig's tests on the batch, and after them of its
// changed specs, under the gate lock and the calm rule, counted with the others
// the batch made.
func (b BatchLand) runGate(ctx context.Context, dir, rigDir string, report *BatchReport, nr *NextReport) gated {
	// As Run asks it: the gate is a batch's, ahead of single stories' (mw-gq6.1450).
	ctx = WithQueuePrecedence(ctx)
	n := b.Next
	n.GateLock = b.handOnFirstTurn(ctx, report, n.GateLock)
	began := n.now()
	// Each run of the gate is taken with a close-out of its own; what it
	// measured is kept on the report, the first run's reading of the host and
	// the time of every run added.
	bc := b.batchCloseOut(report, rigDir)
	bc.waitsWhenBusy = true
	bc.readsGiveWay = true
	bc.gate = report.gate
	gate, log := n.gateWithSpecs(ctx, bc, nr, dir, gateOnTheBatch, RelatedSpan{Base: report.Base, Skip: report.versionCommit})
	b.say("%s", gateTook(report.Label(), n.Host, gateEnded(gate), n.now().Sub(began), bc.gate.lockWaited-report.gate.lockWaited, bc.gate.calmWaited-report.gate.calmWaited))
	report.gate = bc.gate
	if lost := b.slotLost(); lost != "" {
		gate = gated{Err: fmt.Errorf("%s", lost)}
	}
	report.Tested, report.Gate, report.GateLog = true, gate.Checked, log
	report.GateRuns++
	report.GateTook += n.now().Sub(began)
	if gate.Err == nil && !gate.Checked.NotRun && !gate.Checked.Passed && report.RedAt.IsZero() {
		report.RedAt = n.now()
	}
	return gate
}

// mergeAll merges the queue into the batch in order. A story whose branch is
// not at the origin, whose commits are signed as a machine's, whose What's new
// line the rig's changelog check refuses or cannot be read, or that does not
// merge, is set aside and counted on the story, whatever the reason, so that one
// the batches set aside again and again is handed back and not queued for ever
// (mw-gq6.1631, mw-gq6.1632); the merge of the next is made on the batch as it
// stood: a merge that conflicts is undone by the landing before it comes back.
func (b BatchLand) mergeAll(ctx context.Context, dir, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) {
	n := b.Next
	union := rules.MergeRules()
	report.mergeRules = union
	for _, s := range report.Queue {
		if _, err := n.Landing.RefHead(ctx, rigDir, s.Branch); err != nil {
			s.Why = fmt.Sprintf("its branch %s is not at the rig's origin", s.Branch)
			b.countSetAside(ctx, &s, report, nil)
			report.SetAside = append(report.SetAside, s)
			continue
		}
		if ahead, err := n.Landing.Ahead(ctx, rigDir, s.Branch, report.Base); err == nil {
			s.Commits, s.OnTarget = ahead, ahead == 0
		}
		// A branch whose commits sign the work as a machine's is refused here as
		// mw next refuses it: it is never merged, whatever else is in the batch.
		if why := b.signedWhy(ctx, rigDir, s.Branch, report.Base, "its branch "+s.Branch); why != "" {
			s.Why = why
			b.countSetAside(ctx, &s, report, nil)
			report.SetAside = append(report.SetAside, s)
			continue
		}
		// A What's new line the rig's changelog check refuses sets the story aside
		// before it is merged, as it is refused at the story's own close-out.
		if why := b.changelogWhy(ctx, rigDir, s, rules, report, nr); why != "" {
			s.Why = why
			b.countSetAside(ctx, &s, report, nil)
			report.SetAside = append(report.SetAside, s)
			continue
		}
		landed, err := n.mergeBy(ctx, dir, s.Branch, union)
		if err != nil {
			if Conflicted(err) {
				b.countConflict(ctx, &s, err, rigDir, union, report)
			} else {
				s.Why = "it could not be merged: " + firstLine(err.Error())
				b.countSetAside(ctx, &s, report, nil)
			}
			report.SetAside = append(report.SetAside, s)
			continue
		}
		s.Merge, s.FastForward, s.Unioned, s.Regenerated = landed.Commit, landed.FastForward, landed.Unioned, landed.Regenerated
		for _, line := range RegenerationLines(s.Regenerated) {
			report.Notes = append(report.Notes, s.ID+": "+line)
		}
		report.Merged = append(report.Merged, s)
	}
}

// signedWhy reads the commits of branch beyond base and says, in a sentence that
// begins with whose they are, why they may not land: the first one that carries
// an AIAttribution, by its hash and the line, or that they could not be read —
// a close-out that cannot tell lands nothing. It is empty when every commit is
// clean.
func (b BatchLand) signedWhy(ctx context.Context, dir, branch, base, whose string) string {
	commits, err := b.Next.Landing.Commits(ctx, dir, branch, base)
	if err != nil {
		return fmt.Sprintf("the commit messages on %s could not be read: %v", branch, firstLine(err.Error()))
	}
	for _, commit := range commits {
		if line := AIAttribution(commit.Message); line != "" {
			return fmt.Sprintf("%s holds commit %s, signed as a machine's work, which this factory's commits never are: %s", whose, commit.Hash, line)
		}
	}
	return ""
}

// ConflictLines are git's own lines naming what a merge conflicted in
// ("CONFLICT (content): Merge conflict in x"), and what mw adds about a
// conflict the rig's union rules could not settle; the first line of what was
// said when git named none.
func ConflictLines(said string) []string {
	var lines []string
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "CONFLICT"); i >= 0 {
			lines = append(lines, line[i:])
		}
	}
	if len(lines) == 0 {
		return []string{firstLine(said)}
	}
	return lines
}

// BatchLogPrefix opens every line mw land prints as a step is made, as against
// the report it prints at the end.
const BatchLogPrefix = "mw land: "

// say prints one line of what mw land is doing, as it does it, so that a log
// read while a landing runs shows how far it has come (mw-gq6.626).
func (b BatchLand) say(format string, args ...any) {
	b.Next.print(BatchLogPrefix + fmt.Sprintf(format, args...) + "\n")
}

// recordLanded is everything that follows the push, for each story of the
// batch and then once: none of it undoes the landing or stops the rest. It
// walks the landed tail in the batch's order (batchOrder), which holds the merge
// slot through the rig's checkout, its after-landing command and the Landed
// mails, and calls release to let it go before the grist smoke.
func (b BatchLand) recordLanded(ctx context.Context, rigDir string, report *BatchReport, nr *NextReport, release func()) {
	t := &tail{n: b.Next, ctx: ctx, batch: &batchTail{land: b, report: report, nr: nr, rigDir: rigDir, release: release}}
	if g := report.green; g != nil && g.tail != nil {
		// The green part was recorded before the fixer ran (greenRecord): the
		// walk goes on from there, over the stories the fixer merged.
		t = g.tail
		t.ctx, t.batch.release = ctx, release
	} else {
		b.say("landed %s on %s at %s, %d stories", report.Label(), report.Target, shortCommit(report.Commit), len(report.Merged))
	}
	t.batch.together = mergedIDs(report.Merged)
	t.walkBatch()
}

// LandedSmoke is what the grist smoke of a landed batch needs of the landing
// that asked for it, when it is made in a process apart from mw land
// (SmokeApart): the batch, the commit it landed at, the apps whose grist it
// changed, and the id of its newest story, which a failure is written on.
type LandedSmoke struct {
	Rig    string
	Number int
	Target string
	Commit string
	Story  string
	Apps   []string
}

// SmokeApart is the port mw land hands the grist smoke of a landed batch to:
// the smoke is made in a process of its own, apart from mw land (`mw
// land-smoke`), which then ends, so that the follower, which begins no landing
// of a rig while its last mw land runs, lands the rig's next batch while the
// smoke goes on (mw-apvyg8j). Begin returns once the process is started, not
// when it ends. The real adapter is infrastructure/apartproc (Smokes).
type SmokeApart interface {
	Begin(ctx context.Context, smoke LandedSmoke) error
}

// smoke makes the grist smoke of the apps a landed batch changed the grist of,
// after the rig's merge slot is let go, and says each step of it in the log. Its
// lines are notes of the report. A smoke that fails mails the Mayor, naming the
// batch, besides what it always does: the comment on the story, the alarm event
// and the hold on the rig's open stories (GristSmokeBook). It undoes nothing.
//
// With an Apart, the smoke is begun in a process of its own and mw land goes
// on without it: what it finds is said in that process's log, and a failure
// mails the Mayor from there. A process that cannot be begun leaves the smoke
// to be made here, as it was.
func (b BatchLand) smoke(ctx context.Context, last *closeOut, once *NextReport, report *BatchReport, nr *NextReport) {
	n := b.Next
	noted := len(once.Notes)
	if !n.smokeWanted(ctx, last, once) {
		b.sayNotes(once, noted, nr)
		return
	}
	if b.Apart != nil && !b.SmokeHere {
		handed := b.handApart(ctx, last, report, once)
		b.sayNotes(once, noted, nr)
		if handed {
			return
		}
		noted = len(once.Notes)
	}
	b.makeSmoke(ctx, last, once, report, nr, noted)
}

// makeSmoke makes the grist smoke here, which smokeWanted already said is to
// be made, when it could not be handed apart.
func (b BatchLand) makeSmoke(ctx context.Context, last *closeOut, once *NextReport, report *BatchReport, nr *NextReport, noted int) {
	b.say("the merge slot of %s is let go; starting the grist smoke of %s", report.Rig, strings.Join(last.smokeApps, ", "))
	failed := b.Next.smokeMade(ctx, last, once)
	b.sayNotes(once, noted, nr)
	b.mailSmokeFailed(ctx, last, once, report, nr, failed)
}

// sayNotes prints the notes the report got since noted and gives them to nr.
func (b BatchLand) sayNotes(once *NextReport, noted int, nr *NextReport) {
	for _, note := range once.Notes[noted:] {
		b.say("%s", note)
	}
	nr.Notes = append(nr.Notes, once.Notes[noted:]...)
}

// handApart begins the grist smoke of the batch in a process of its own and
// says so; false, with a note, when it could not be begun.
func (b BatchLand) handApart(ctx context.Context, last *closeOut, report *BatchReport, once *NextReport) bool {
	err := b.Apart.Begin(ctx, LandedSmoke{
		Rig: report.Rig, Number: report.Number, Target: report.Target, Commit: report.Commit,
		Story: last.id, Apps: last.smokeApps,
	})
	if err != nil {
		once.Notes = append(once.Notes, fmt.Sprintf("the grist smoke of %s could not be begun apart, so it is made here: %v", report.Label(), err))
		return false
	}
	once.Notes = append(once.Notes, fmt.Sprintf("grist smoke: begun apart for %s, which goes on without mw land; its result is in the log of mw land-smoke and, if it fails, in the mail %q", strings.Join(last.smokeApps, ", "), MailSmokeFailed))
	return true
}

// mailSmokeFailed mails the Mayor that the grist smoke of the batch failed, in
// the lines of the apps that did; nothing when none did.
func (b BatchLand) mailSmokeFailed(ctx context.Context, last *closeOut, once *NextReport, report *BatchReport, nr *NextReport, failed []string) {
	if len(failed) == 0 {
		return
	}
	n := b.Next
	mail := NewMessage{
		From:    SeatIdentity(MwSeat, n.Host),
		To:      MayorMailbox,
		Subject: MailSmokeFailed + ": " + report.Label(),
		Body: fmt.Sprintf("mw land on %s landed %s on %s at %s, and the grist smoke it made afterwards failed. "+
			"The landing is not undone; the open stories of %s are held until a smoke passes.\n\n%s\n",
			n.Host, report.Label(), report.Target, shortCommit(report.Commit), report.Rig, strings.Join(failed, "\n")),
	}
	if err := n.sendMayorMail(ctx, last, once, mail, MailSmokeFailed); err != nil {
		nr.Notes = append(nr.Notes, fmt.Sprintf("the mail to %s about the grist smoke of %s could not be sent: %v", MayorMailbox, report.Label(), err))
		return
	}
	b.say("mailed %s: %s", MailSmokeFailed, report.Label())
}

// SmokeLanded is the process BatchLand.smoke hands the smoke to (`mw
// land-smoke`): the grist smoke of a batch that landed, made as mw land would
// have made it, with the mail to the Mayor when it fails. The smokes of one rig
// follow each other (SmokeSlot), as they did while each held its landing.
func (b BatchLand) SmokeLanded(ctx context.Context, s LandedSmoke) error {
	n := b.Next
	if n.SmokeSlot != nil {
		holding, err := n.SmokeSlot.Take(ctx, n.Rigs[s.Rig], fmt.Sprintf("the grist smoke of %s on %s", BatchLabel(s.Rig, s.Number), n.Host))
		if err != nil {
			b.say("the grist smoke of %s waited for the one before it and gave up: %v; it goes on", BatchLabel(s.Rig, s.Number), err)
		} else {
			defer holding.Release(context.WithoutCancel(ctx))
		}
	}
	last := &closeOut{id: s.Story, path: domain.Path{Rig: s.Rig}, target: s.Target, smokeApps: s.Apps}
	once := &NextReport{StoryID: BatchLabel(s.Rig, s.Number), Host: n.Host, Target: s.Target, Rig: Advanced{Level: true}, How: Landed{Commit: s.Commit}}
	report := &BatchReport{Rig: s.Rig, Number: s.Number, Target: s.Target, Commit: s.Commit}
	b.SmokeHere = true
	b.smoke(ctx, last, once, report, &NextReport{})
	return nil
}

// appendNew adds to list what it does not hold yet.
func appendNew(list []string, more ...string) []string {
	for _, item := range more {
		found := false
		for _, had := range list {
			if had == item {
				found = true
				break
			}
		}
		if !found {
			list = append(list, item)
		}
	}
	return list
}

// storyCloseOut is a story of the batch as the close-out's helpers take one.
func (b BatchLand) storyCloseOut(s BatchStory, rigDir string) *closeOut {
	return &closeOut{
		id: s.ID, detail: s.detail, path: s.path, rigDir: rigDir,
		worktree: WorktreeDir(rigDir, s.ID), branch: StoryBranch(s.ID), target: s.path.Branch,
		began: b.Next.now(),
	}
}

// mainAlone runs the batch's failing tests on the target branch alone, and
// keeps what it printed with the batch's records, naming it on the report.
func (b BatchLand) mainAlone(ctx context.Context, rigDir string, report *BatchReport, nr *NextReport, failed Checked) (*closeOut, *MainRed) {
	bc := b.batchCloseOut(report, rigDir)
	red := b.Next.mainAlone(ctx, bc, nr, failed, report.Base)
	report.MainLabels = nr.MainLabels
	report.MainNotChecked = nr.MainNotChecked
	if record := bc.recordPath(bc.mainLog); bc.mainLog != "" && record != "" {
		report.Records = append(report.Records, record)
	}
	return bc, red
}

// batchCloseOut is the batch itself as the gate takes it: named for the
// batch, in the rig, on its target.
func (b BatchLand) batchCloseOut(report *BatchReport, rigDir string) *closeOut {
	own := []ownCheck{}
	for _, s := range report.Merged {
		own = append(own, ownCheck{id: s.ID, attempt: max(1, s.detail.Attempts)})
	}
	bc := &closeOut{
		id: report.Label(), path: domain.Path{Rig: report.Rig, Branch: report.Target}, rigDir: rigDir,
		target: report.Target, began: b.Next.now(), own: own,
	}
	if b.Records != nil {
		bc.place = &batchPlace{records: b.Records, rig: report.Rig, number: report.Number}
	}
	return bc
}

// batchPlace is where a batch's close-out keeps the files it writes: with the
// batch's other records under BatchDir, never in runs/<label>/, for the label,
// 'batch 3 of lampas', is a sentence and not a directory's name (mw-gq6.969).
type batchPlace struct {
	records BatchRecords
	rig     string
	number  int
}

// putRunFile keeps one file of the close-out c's run: in runs/<story>/ for a
// story, in the batch's own directory for a batch. It reports the file's path
// from the vault's root, empty with no error for a story whose id is no name
// for a directory, where nothing is written.
func (n Next) putRunFile(ctx context.Context, c *closeOut, name, contents string) (string, error) {
	if c.place != nil {
		return c.place.records.PutBatchFile(ctx, c.place.rig, c.place.number, name, contents)
	}
	record := runFilePath(c.id, name)
	if record == "" {
		return "", nil
	}
	if _, err := n.Vault.PutRunFile(ctx, c.id, name, contents); err != nil {
		return "", err
	}
	return record, nil
}

// recordPath is the path from the vault's root of the file name in the
// close-out's run, empty when it has none.
func (c *closeOut) recordPath(name string) string {
	if c.place != nil {
		return path.Join(BatchDir, c.place.rig, strconv.Itoa(c.place.number), name)
	}
	return runFilePath(c.id, name)
}

// gateLog is the last gate run as gate.log holds it.
func (r BatchReport) gateLog() string {
	if r.GateLog != "" {
		return r.GateLog
	}
	return gateLogOf(r.Gate)
}

// keepRecords writes the batch's three records. One that cannot be written is
// a note: the batch is landed, or held, as it is.
func (b BatchLand) keepRecords(ctx context.Context, report *BatchReport) {
	// A batch that ran nothing and is no fault of its stories keeps no directory:
	// its number is given back, so it leaves no gap in the numbers and no held
	// batch whose outcome reads as a fault (mw-gq6.1925).
	if report.ranNothing() {
		b.giveBackNumber(ctx, report)
		return
	}
	gateLog := "not run: " + report.heldWhy() + "\n"
	if report.Tested {
		gateLog = report.gateLog()
	}
	if f := report.Fixer; f != nil && f.Tested && report.GateRuns > 1 {
		gateLog = fmt.Sprintf("%s\n# the fixer %s was given the batch; once it had ended mw ran the tests again:\n%s",
			f.gateLog(), f.Name, gateLog)
	}
	outcome := fmt.Sprintf("landed %s on %s, %d stories: %s\n", report.Commit, report.Target, len(report.Merged), strings.Join(storyIDs(report.Merged), ", "))
	if !report.Landed {
		outcome = fmt.Sprintf("held: %s\nnothing was pushed; %s stays at %s, and every story in the batch stays queued unless named below as handed back\n", report.heldWhy(), report.Target, report.Base)
	}
	if !report.Landed {
		outcome += report.fixerBundleLines()
	}
	queued, back := report.setAsideSplit()
	if len(queued) > 0 {
		outcome += fmt.Sprintf("set aside, still queued: %s\n", strings.Join(storyIDs(queued), ", "))
	}
	if len(report.RedAloneBack) > 0 {
		outcome += fmt.Sprintf("held red alone again, handed back to a Builder: %s\n", strings.Join(storyIDs(report.RedAloneBack), ", "))
	}
	if len(back) > 0 {
		outcome += fmt.Sprintf("set aside, handed back to a Builder to rebase: %s\n", strings.Join(storyIDs(back), ", "))
	}
	files := []struct{ name, contents string }{
		{BatchOrderFile, report.mergeOrder()},
		{BatchGateLogFile, gateLog},
		{BatchOutcomeFile, outcome},
	}
	if report.Fixer != nil {
		files = append(files, struct{ name, contents string }{BatchFixerFile, report.fixerRecord()})
	}
	for _, file := range files {
		kept, err := b.Records.PutBatchFile(ctx, report.Rig, report.Number, file.name, file.contents)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the %s of %s could not be kept: %v", file.name, report.Label(), err))
			continue
		}
		report.Records = append(report.Records, kept)
	}
}

// giveBackNumber gives back the number of a batch that kept nothing, when the
// records can take it back (BatchGivenBack). A number that cannot be given back is
// a note: the batch is held as it is, with a gap in the numbers.
func (b BatchLand) giveBackNumber(ctx context.Context, report *BatchReport) {
	giving, ok := b.Records.(BatchGivenBack)
	if !ok || report.Number < 1 {
		return
	}
	if err := giving.GiveBackBatch(ctx, report.Rig, report.Number); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the number of %s could not be given back: %v", report.Label(), err))
	}
}

// keepMetric appends the batch's line to metrics/factory.jsonl and names the
// file among the batch's records to commit. One that cannot be written is a note: the batch is landed, or held, as it is.
func (b BatchLand) keepMetric(ctx context.Context, report *BatchReport) {
	if b.Metrics == nil {
		return
	}
	// A batch handed on, or left queued for the host's sake, landed nothing and is
	// no fault of its stories: its line would read as a held batch to
	// BatchLandings.History, and the batch that takes the stories is the one line
	// for them (mw-gq6.1922, mw-gq6.1925).
	if report.ranNothing() {
		return
	}
	if err := b.Metrics.AppendBatch(ctx, report.Metric(b.Next.now())); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the metrics line of %s could not be kept: %v", report.Label(), err))
		return
	}
	// Committed with the batch's records, so that the sync carries it to the
	// other hosts (mw-gq6.1462).
	report.Records = append(report.Records, MetricsFile)
}

func storyIDs(stories []BatchStory) []string {
	ids := make([]string, len(stories))
	for i, s := range stories {
		ids[i] = s.ID
	}
	return ids
}

// mergeOrder is the merge-order record: the batch's base, then each story in
// the order it was taken and what became of it.
func (r BatchReport) mergeOrder() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s onto %s at %s, on %s\n", r.Label(), r.Target, r.Base, r.Host)
	for i, s := range r.Queue {
		fmt.Fprintf(&b, "%d. %s %s", i+1, s.ID, s.Branch)
		if !s.QueuedAt.IsZero() {
			fmt.Fprintf(&b, " queued %s", s.QueuedAt.UTC().Format(time.RFC3339))
		}
		if merged, ok := r.merged(s.ID); ok {
			how := "merged at"
			switch {
			case merged.ByFixer:
				how = "set aside, then merged by the fixer, at"
			case merged.FastForward:
				how = "fast-forwarded to"
			}
			fmt.Fprintf(&b, " %s %s", how, merged.Merge)
			if len(merged.Unioned) > 0 {
				fmt.Fprintf(&b, " (trim-merged %s)", strings.Join(merged.Unioned, ", "))
			}
			for _, line := range RegenerationLines(merged.Regenerated) {
				fmt.Fprintf(&b, " (%s)", line)
			}
			b.WriteString("\n")
			continue
		}
		for _, aside := range r.SetAside {
			if aside.ID == s.ID {
				fmt.Fprintf(&b, " set aside: %s", aside.Why)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (r BatchReport) merged(id string) (BatchStory, bool) {
	for _, s := range r.Merged {
		if s.ID == id {
			return s, true
		}
	}
	return BatchStory{}, false
}

// mailTheMayor sends the one mail about a batch that did not land whole: Held,
// naming every story in it, or Set aside, naming those that were. A mail that
// cannot be sent is a note.
func (b BatchLand) mailTheMayor(ctx context.Context, report *BatchReport, nr *NextReport) {
	n := b.Next
	notCommitted := report.notCommitted()
	// A batch that is no fault of its stories (noFault) is told by the one that
	// takes them or by the carrier bug of main's red: the far host's batch for one
	// handed on (mw-gq6.1919), the next batch for one the host gave way under
	// (mw-gq6.1923), the carrier bug for one held on main's red (mw-gq6.1925).
	if report.noFault() && len(notCommitted) == 0 {
		return
	}
	if n.Mailbox == nil || (report.Landed && len(report.SetAside) == 0 && len(notCommitted) == 0) {
		return
	}
	var body strings.Builder
	for _, line := range notCommitted {
		body.WriteString(line + "\n")
	}
	verdict := MailHeld
	if report.Landed && len(report.SetAside) == 0 {
		verdict = MailNotCommitted
		fmt.Fprintf(&body, "mw land on %s landed %s on %s at %s, but could not commit its records in the vault.\n\n", n.Host, report.Label(), report.Target, shortCommit(report.Commit))
	} else if report.Landed {
		verdict = MailSetAside
		fmt.Fprintf(&body, "mw land on %s landed %s on %s at %s, but set these aside; each stays queued (run=queued, open and claimed) for a later batch, unless it says it was handed back to a Builder to rebase:\n\n",
			n.Host, report.Label(), report.Target, shortCommit(report.Commit))
	} else {
		fmt.Fprintf(&body, "mw land on %s held %s: %s.\nNothing was pushed: %s stays at %s on %s. Every story below stays queued (run=queued, open and claimed), unless it says it was handed back to a Builder to rebase.\n\n",
			n.Host, report.Label(), firstLine(report.heldWhy()), report.Target, shortCommit(report.Base), n.remote())
	}
	listed := report.SetAside
	if !report.Landed {
		listed = report.Queue
	}
	for _, s := range listed {
		why := s.Why
		if aside, ok := report.setAside(s.ID); ok {
			why = "set aside: " + aside.Why
		} else if _, ok := report.merged(s.ID); ok {
			why = "merged into the batch, which was held"
		}
		fmt.Fprintf(&body, "- %s %s: %s\n", s.ID, strings.Join(strings.Fields(s.Title), " "), why)
	}
	if f := report.Fixer; f != nil && !report.Landed {
		fmt.Fprintf(&body, "\n%s", report.fixerMail())
	}
	if !report.Landed {
		if said := report.changelogMail(); said != "" {
			fmt.Fprintf(&body, "\n%s", said)
		}
	}
	if !report.Landed && report.MainLabels != "" {
		fmt.Fprintf(&body, "\nOn main: %s\n", report.MainLabels)
	}
	if !report.Landed && report.Tested && !report.Gate.Passed && report.Gate.Command != "" {
		fmt.Fprintf(&body, "\n%s, `%s`, ended:\n\n```\n%s\n```\n", gateOnTheBatch, report.Gate.Command, report.Gate.Tail(CheckLines))
	}
	fmt.Fprintf(&body, "\nThe batch's records: %s/%s/%d/\n", BatchDir, report.Rig, report.Number)
	subject := fmt.Sprintf("%s: %s, %s", verdict, report.Label(), countStories(len(listed)))
	if verdict == MailNotCommitted {
		subject = fmt.Sprintf("%s: %s", verdict, report.Label())
	}
	mail := NewMessage{From: SeatIdentity(MwSeat, n.Host), To: MayorMailbox, Subject: subject, Body: body.String()}
	err := writeRetrying(ctx, n, nr, "the mail to the Mayor", func() error {
		_, err := n.Mailbox.Send(ctx, mail)
		return err
	})
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the mail to %s about %s could not be sent: %v", MayorMailbox, report.Label(), err))
		return
	}
	report.Mailed = append(report.Mailed, subject)
}

// heldWhy is Held with "main not checked (<reason>)" before it when the batch's
// failing tests were not run alone on main, so that the mail's first line says
// the stories' fault is not told, as a refused story's does (mw-gq6.1454).
func (r BatchReport) heldWhy() string {
	if r.MainNotChecked == "" {
		return r.Held
	}
	return fmt.Sprintf("%s (%s): %s", MainNotCheckedWords, r.MainNotChecked, r.Held)
}

func (r BatchReport) setAside(id string) (BatchStory, bool) {
	for _, s := range r.SetAside {
		if s.ID == id {
			return s, true
		}
	}
	return BatchStory{}, false
}

func countStories(count int) string {
	if count == 1 {
		return "1 story"
	}
	return strconv.Itoa(count) + " stories"
}

// commitLedger commits the seat's ledger on its own, right after a landed
// story's line is appended to it: it and the story's result file are the only
// tracked files the batch has written by the time its long steps begin. A commit that cannot be made is a
// note, as it is for the commit that ends the batch. The result file the story's
// benchmark was written into goes in the same commit, so that nothing tracked is
// left modified while the long steps run (mw-gq6.966).
func (b BatchLand) commitLedger(ctx context.Context, report *BatchReport, also ...string) {
	b.commitPaths(ctx, report, append([]string{path.Join(SeatsDir, b.Next.Seat, LedgerFileName)}, also...))
}

// commit records in the vault exactly what the batch wrote there: the seat's
// ledger and the batch's records, by path. A commit that cannot be made is a
// note, as it is for a close-out. The ledger was committed already when the
// batch landed; naming it again is no more than a safeguard, for a path that
// has not changed is left out.
func (b BatchLand) commit(ctx context.Context, report *BatchReport) {
	paths := append([]string(nil), report.Records...)
	paths = b.keepApartIfTaken(ctx, report, paths)
	if report.Landed {
		paths = append(paths, path.Join(SeatsDir, b.Next.Seat, LedgerFileName))
	}
	b.commitPaths(ctx, report, paths)
}

func (b BatchLand) commitPaths(ctx context.Context, report *BatchReport, paths []string) {
	n := b.Next
	if n.Files == nil || len(paths) == 0 {
		return
	}
	verb := "Land"
	if !report.Landed {
		verb = "Hold"
	}
	committed, err := commitWritten(ctx, n.Files, fmt.Sprintf("%s %s: %s", verb, report.Label(), strings.Join(storyIDs(report.Queue), ", ")), paths)
	if err != nil {
		report.Notes = append(report.Notes, NotCommittedLine(paths, err))
		return
	}
	report.Committed = append(report.Committed, committed...)
}

// notCommitted is the lines of the batch's notes that say files were written in
// the vault and not committed (NotCommittedLine).
func (r BatchReport) notCommitted() []string {
	var lines []string
	for _, note := range r.Notes {
		if strings.HasPrefix(note, notCommittedPrefix) {
			lines = append(lines, note)
		}
	}
	return lines
}

// String is the batch as a person reads it.
func (r BatchReport) String() string {
	var b strings.Builder
	mode := string(r.Mode)
	if mode == "" {
		mode = string(domain.LandingEach)
	}
	fmt.Fprintf(&b, "land on %s: %s (landing = %q)\n", r.Host, r.Rig, mode)
	if len(r.Queue) == 0 {
		b.WriteString("  queue   nothing is queued for batch landing\n")
		writeNotes(&b, r.Notes)
		return b.String()
	}
	if r.DryRun {
		fmt.Fprintf(&b, "  dry run would merge onto %s at %s, oldest queued first:\n", r.Target, shortCommit(r.Base))
		for i, s := range r.Queue {
			fmt.Fprintf(&b, "    %d. %s  %s", i+1, s.ID, s.Branch)
			if s.Why != "" {
				fmt.Fprintf(&b, "  WOULD BE SET ASIDE: %s", s.Why)
			} else {
				fmt.Fprintf(&b, "  %d commits", s.Commits)
			}
			if !s.QueuedAt.IsZero() {
				fmt.Fprintf(&b, "  queued %s", s.QueuedAt.UTC().Format(time.RFC3339))
			}
			fmt.Fprintf(&b, "  %s\n", strings.Join(strings.Fields(s.Title), " "))
		}
		fmt.Fprintf(&b, "          then run the rig's tests once on the batch, and push %s only if they pass\n", r.Target)
		b.WriteString("          nothing was merged, tested, pushed, recorded or mailed\n")
		writeNotes(&b, r.Notes)
		return b.String()
	}
	fmt.Fprintf(&b, "  batch   %s onto %s at %s\n", r.Label(), r.Target, shortCommit(r.Base))
	for i, s := range r.Queue {
		if merged, ok := r.merged(s.ID); ok {
			fmt.Fprintf(&b, "    %d. %s  merged at %s\n", i+1, s.ID, shortCommit(merged.Merge))
		} else if aside, ok := r.setAside(s.ID); ok {
			fmt.Fprintf(&b, "    %d. %s  SET ASIDE %s\n", i+1, s.ID, aside.Why)
		}
	}
	if r.Version != "" {
		fmt.Fprintf(&b, "  version %s, once for the batch\n", r.Version)
	}
	if f := r.Fixer; f != nil {
		if f.Started {
			fmt.Fprintf(&b, "  fixer   %s, for %s: ended %s", f.Name, f.Why, f.Ended.State)
			if len(f.Merged) > 0 {
				fmt.Fprintf(&b, ", merged %s", strings.Join(f.Merged, ", "))
			}
			b.WriteString("\n")
		} else {
			fmt.Fprintf(&b, "  fixer   %s %s\n", f.Name, f.Trouble)
		}
	}
	if r.Tested {
		verdict := "pass"
		if !r.Gate.Passed {
			verdict = "FAIL"
		}
		times := "once"
		if r.GateRuns > 1 {
			times = fmt.Sprintf("%d times, the last after the fixer", r.GateRuns)
		}
		fmt.Fprintf(&b, "  tested  %s, %s: %s\n", gateOnTheBatch, times, verdict)
	}
	if r.Landed {
		fmt.Fprintf(&b, "  landed  %s at %s, one push, a fast-forward: %s\n", r.Target, shortCommit(r.Commit), strings.Join(storyIDs(r.Merged), ", "))
		if len(r.Closed) > 0 {
			fmt.Fprintf(&b, "  closed  %s\n", strings.Join(r.Closed, ", "))
		}
		if len(r.DemoHeld) > 0 {
			fmt.Fprintf(&b, "  open    %s: %s\n", strings.Join(r.DemoHeld, ", "), DemoLeftOpen)
		}
	} else {
		fmt.Fprintf(&b, "  HELD    %s\n", firstLine(r.heldWhy()))
		fmt.Fprintf(&b, "          nothing was pushed; every story in the batch not handed back stays queued\n")
	}
	switch {
	case r.Checkout.Moved:
		fmt.Fprintf(&b, "  rig     %s fast-forwarded to %s on %s\n", r.RigDir, shortCommit(r.Commit), r.Target)
	case r.Checkout.Left != "":
		fmt.Fprintf(&b, "  rig     %s left as it was, not brought up to %s: %s\n", r.RigDir, r.Target, r.Checkout.Left)
	case r.Checkout.Level && r.Checkout.Held == "":
		fmt.Fprintf(&b, "  rig     %s was already at %s on %s\n", r.RigDir, shortCommit(r.Commit), r.Target)
	case r.Checkout.Held != "":
		fmt.Fprintf(&b, "  rig     %s is not a place to build %s from: %s\n", r.RigDir, r.Target, r.Checkout.Held)
	}
	for _, kept := range r.Records {
		fmt.Fprintf(&b, "  record  %s\n", kept)
	}
	for _, mailed := range r.Mailed {
		fmt.Fprintf(&b, "  mailed  %s\n", mailed)
	}
	writeNotes(&b, r.Notes)
	return b.String()
}

func writeNotes(b *strings.Builder, notes []string) {
	for _, note := range notes {
		fmt.Fprintf(b, "  note    %s\n", note)
	}
}

// BatchLandJobName is the name of the follower's job that lands the queues of
// the rigs that land in batches: its events' actor is batch-land@<host>.
const BatchLandJobName = "batch-land"

// BatchDue says whether a queue of queued stories, the oldest queued at oldest,
// is to be landed at now: BatchMax queued is due at once, and BatchMin queued
// is due once the oldest has waited BatchEvery. A batch then takes the BatchMax
// oldest of the queue, no more (BatchLand.queued); the rest wait for the next.
// An oldest with no time was
// queued by an mw that recorded none, before any that has one, so it has waited
// long enough. An empty queue is never due.
func BatchDue(s domain.LandingSettings, queued int, oldest, now time.Time) bool {
	switch {
	case queued <= 0:
		return false
	case queued >= s.BatchMax:
		return true
	case queued < s.BatchMin:
		return false
	}
	return oldest.IsZero() || now.Sub(oldest) >= s.BatchEvery
}

// BatchQueues is the port the batch-land job reads the queues through: the
// stories in hand, among which are those run=queued.
type BatchQueues interface {
	WorkInHand(ctx context.Context) (WorkInHand, error)
}

// QueuedStory is a story queued for batch landing as the queue read says it:
// the rig its Path names, and when mw queued it (zero when it recorded none).
type QueuedStory struct {
	ID       string
	Rig      string
	QueuedAt time.Time
	// Status is the story's status in the tracker (StatusOpen, StatusInProgress);
	// Claimed says an open story's assignee is a claim mw made; Blocked says an
	// open story waits on a bead that is not closed, or hangs from an epic that
	// does. They are what Taken judges by.
	Status  string
	Claimed bool
	Blocked bool
}

// Taken says whether mw land takes the story into its batch: the stories
// WorkInHand.Queued lists, which are those in progress, open and claimed by an
// mw, and open, unclaimed and not blocked. An open story anyone else holds, or
// one that waits, is left alone (mw-gq6.824). The follower's probe counts by it.
func (s QueuedStory) Taken() bool {
	switch s.Status {
	case StatusInProgress:
		return true
	case StatusOpen:
		return s.Claimed || !s.Blocked
	}
	return false
}

// QueuedStoryReader is a tracker that can read the stories queued for batch
// landing (run=queued, claimed) in one cheap read: the follower asks the
// batch-land job every pass, and listing the work in hand each time was most of
// the connections the beads server saw (mw-gq6.600, mw-gq6.605). A tracker that
// is not one, or whose read fails, is asked for the work in hand as before.
type QueuedStoryReader interface {
	QueuedStories(ctx context.Context) ([]QueuedStory, error)
}

// BatchLandings is the follower's job that runs mw land on every rig of this
// host whose queue is due, on the home only (plans/0117, Land Rush 4).
//
// A rig that lands in batches is due by BatchDue, under its own keys. A rig
// whose file says landing = each is due as soon as a story is queued on it: it
// was flipped back, and what it had queued is landed one story at a time, the
// oldest first, until none remains. A pass lands each due rig on its own, so a
// rig's long landing does not hold back another rig's (mw-gq6.754); a rig has
// one landing at a time, the follower keeps the job in flight at most once, and
// mw land takes the rig's merge slot besides. The host's gate lock stays one for
// all rigs, so their tests still run one after another.
//
// A batch the home would wait for, because its load has reached its cores or its
// gate lock is held by another's gate, is landed on another host instead when one
// has the rig checked out, a free gate lock and a load under its cores: the job
// runs mw land <rig> there over ssh (BatchElsewhere), and the fixer of that batch
// is a session of that host. A rig has one batch at a time across all hosts, by
// its batch claim (BatchClaim), which mw land itself takes (mw-gq6.1616).
// Each landing of a drain (--one) and each part of a held batch (--only) is
// handed on the same way, deciding for itself (mw-gq6.1618).
//
// A rig whose landing failed (a held batch, which the Mayor is mailed, or a
// story landed that left the queue as it was) is not tried again until
// BatchEvery has passed, so a red batch is not run again every pass, nor while
// the harness holds this host for a limit of the factory's: a batch held for
// its fixer's harness stop waits for the stop's time (mw-gq6.472). A rig whose
// landing ended clean with its queue as it was (mw land took nothing from it)
// waits BatchEvery the same way, unless its queue changes first (mw-gq6.824).
//
// A rig whose last batch was held red with more than one story in it (its
// History) has those stories landed again in parts, at once the first time:
// one story's red held the rest, and the next batch would take them all again
// (mw-gq6.1246). The story its fixer named as the cause is left out of the
// others, which land together, and lands alone after them; with none named they
// land as two halves, and only a half held red again goes one story at a time,
// stopping at the first that fails (mw-6ww.119.11.1.2). The story held red
// alone is left out of the batches after it until one lands.
type BatchLandings struct {
	// Rigs are the rigs checked out on this host, by name, as the follower
	// started; ReadRigs, when set, is asked on every pass for the rigs as they
	// are now, so that a rig added to the host's config while the follower runs
	// is landed too (mw-gq6.748). A read that fails leaves the rigs last known.
	Rigs     map[string]string
	ReadRigs func() (map[string]string, error)
	// Rules is where each rig's landing keys are read from.
	Rules EpicRules
	// Tracker is where the queued stories are read from.
	Tracker BatchQueues
	// Home says whether this host is the home: only the home lands.
	Home func(ctx context.Context) (bool, error)
	// Land does mw land <rig>, or with one mw land <rig> --one.
	Land func(ctx context.Context, rig string, one bool) error
	// LandScoped does mw land <rig> --only <ids> and --without <ids> for the
	// stories a scope names: how a batch held red is landed again in parts
	// (mw-6ww.119.11.1.2). Nil lands what is left of such a batch as the whole
	// queue, in one.
	LandScoped func(ctx context.Context, rig string, scope LandScope) error
	// Pending, when set, names the rigs whose landing runs on apart from the
	// follower, or ended with no follower told how (DetachedLand.Pending):
	// each pass waits for those first, due or not, so that a landing a
	// follower before this one began is told once.
	Pending func(ctx context.Context) ([]string, error)
	// Notes and Host are where this host's hold after a harness stop is read
	// (HarnessHoldKey); nil Notes reads none.
	Notes SweepNotes
	Host  string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Recheck is how often a pass with a landing still running looks again
	// for a rig that has fallen due; zero is DefaultBatchRecheck.
	Recheck time.Duration
	// History is the batch lines (BatchMetric), read for each rig's last
	// batch: one held red with more than one story is landed again in parts,
	// at once (mw-gq6.1246, mw-6ww.119.11.1.2). Nil reads none.
	History BatchHistory
	// MainHead reads the head of branch on the origin of rig, for a rig whose
	// last batch was held on main's own red: it is not landed again until the
	// head moves (mw-gq6.1704). Nil, or a read that fails, holds nothing back.
	MainHead func(ctx context.Context, rig, branch string) (string, error)
	// Elsewhere, Load, GateHolder and GateQueue land a due batch on another host
	// when the home is busy (mw-gq6.1616): Load is the home's own, GateHolder says
	// whose gate holds its gate lock, GateQueue whose gates wait for it
	// (mw-gq6.1915), Elsewhere is the host book and the ssh. With the home not busy,
	// or no host with room, a batch lands here; nil Elsewhere never lands elsewhere.
	Elsewhere  BatchElsewhere
	Load       HostLoad
	GateHolder func() string
	GateQueue  func() []string
	// HandOn asks a landing begun here, still waiting for the gate lock, to hand
	// its batch to a host that has freed since (landAtHome, mw-gq6.1917), looking
	// every HandOnEvery (zero: HandOnLook); nil looks once, as the landing begins.
	HandOn      BatchHandOn
	HandOnEvery time.Duration

	rigsMu sync.Mutex // guards Rigs once ReadRigs has replaced it

	mu     sync.Mutex
	failed map[string]time.Time // rig -> when its landing last failed
	// drained is, for each rig, the number of the batch held red together
	// whose stories this follower began to land again in parts: it does so at
	// once only once, and after that as any failed landing waits.
	drained map[string]int
	// nothing is, for a rig whose last landing ended clean and left its queue
	// as it was (mw land found nothing it takes), the queue then and when.
	nothing map[string]landedNothing
}

type landedNothing struct {
	at    time.Time
	queue batchQueue
}

// rigs is the rigs checked out on this host now: ReadRigs' answer, kept for the
// next pass if a later read fails, else Rigs as made.
func (b *BatchLandings) rigs() map[string]string {
	b.rigsMu.Lock()
	defer b.rigsMu.Unlock()
	if b.ReadRigs != nil {
		if rigs, err := b.ReadRigs(); err == nil {
			b.Rigs = rigs
		}
	}
	return b.Rigs
}

func (b *BatchLandings) now() time.Time {
	if b.Now != nil {
		return b.Now().UTC()
	}
	//mw:realclock the default clock, when no Now is injected: the host's time
	return time.Now().UTC()
}

// Job is the follower's job: no event springs it; every pass asks whether a
// queue is due.
func (b *BatchLandings) Job() SpringJob {
	return SpringJob{
		Name: BatchLandJobName,
		Probe: func(ctx context.Context) (string, bool) {
			due, _ := b.due(ctx)
			if len(due) == 0 {
				return "", false
			}
			parts := make([]string, len(due))
			for i, d := range due {
				parts[i] = d.String()
			}
			return "landing of " + strings.Join(parts, ", "), true
		},
		Run: b.run,
	}
}

// batchDue is a rig whose queue is to be landed now.
type batchDue struct {
	rig    string
	each   bool
	queued int
	queue  batchQueue
	// heldRed is the batch held red together whose stories this landing
	// lands again in parts (mw-gq6.1246); 0 for any other landing. held are
	// the stories of it still queued, in the order it merged them, and suspect
	// the one it named, when it is among them.
	heldRed int
	held    []string
	suspect string
	// adopted is a landing begun before this follower, waited for and not begun
	// again, there or elsewhere.
	adopted bool
	// carrier is the open bug that carries the rig's main-red hold, landed alone
	// while main's head is unchanged (mw-gq6.1708); "" for any other landing.
	carrier string
}

func (d batchDue) String() string {
	if d.carrier != "" {
		return fmt.Sprintf("%s (%s carries main's red, landed alone)", d.rig, d.carrier)
	}
	if d.heldRed > 0 {
		return fmt.Sprintf("%s (%d queued, batch %d held red, landed in parts)", d.rig, d.queued, d.heldRed)
	}
	if d.each {
		return fmt.Sprintf("%s (%d queued, one at a time)", d.rig, d.queued)
	}
	return fmt.Sprintf("%s (%d queued)", d.rig, d.queued)
}

// batchQueue is what a rig has queued: how many, and when the oldest was.
type batchQueue struct {
	queued int
	oldest time.Time
	// ids are the queued stories' ids, in name order: what the queue is,
	// to tell a queue that changed from one a land left as it was.
	ids []string
}

// among is the ids that the queue holds, in the order given.
func (q batchQueue) among(ids []string) []string {
	var held []string
	for _, id := range ids {
		if slices.Contains(q.ids, id) {
			held = append(held, id)
		}
	}
	return held
}

// same says whether q holds the stories of other and no more.
func (q batchQueue) same(other batchQueue) bool {
	return slices.Equal(q.ids, other.ids)
}

// queues reads the queue of every rig of this host that has one: in one read
// when the tracker can (the beads gateway, over its kept connection, which says
// in the follower's log when it fails), else, or when that read fails, from the
// work in hand.
func (b *BatchLandings) queues(ctx context.Context) (map[string]batchQueue, error) {
	rigs := b.rigs()
	if reader, ok := b.Tracker.(QueuedStoryReader); ok {
		if stories, err := reader.QueuedStories(ctx); err == nil {
			queues := map[string]batchQueue{}
			for _, story := range stories {
				if story.Taken() {
					b.addToQueue(queues, rigs, story.Rig, story.ID, story.QueuedAt)
				}
			}
			return finishQueues(queues), nil
		}
	}
	work, err := b.Tracker.WorkInHand(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the queued stories: %w", err)
	}
	queues := map[string]batchQueue{}
	for _, detail := range work.Queued() {
		// A story whose path cannot be read is counted where the batch will
		// answer it (handBackUnreadablePath): in the rig its own path names.
		rig := detail.Merged().Rig
		if path, err := detail.Path(); err == nil {
			rig = path.Rig
		}
		b.addToQueue(queues, rigs, rig, detail.Story.ID, detail.QueuedAt)
	}
	return finishQueues(queues), nil
}

// finishQueues puts each queue's ids in order, so two reads of one queue are
// the same.
func finishQueues(queues map[string]batchQueue) map[string]batchQueue {
	for _, q := range queues {
		sort.Strings(q.ids)
	}
	return queues
}

// addToQueue counts a story queued at queuedAt in the queue of its rig, if the
// rig is checked out on this host. A story that names no rig (its path cannot be
// read, and nothing says whose it is) is answered by whichever batch reads it
// first, so it is counted in the first rig of this host by name.
func (b *BatchLandings) addToQueue(queues map[string]batchQueue, rigs map[string]string, rig, id string, queuedAt time.Time) {
	if rig == "" {
		for name := range rigs {
			if rig == "" || name < rig {
				rig = name
			}
		}
	}
	if _, here := rigs[rig]; !here {
		return
	}
	q := queues[rig]
	if q.queued == 0 || queuedAt.Before(q.oldest) {
		q.oldest = queuedAt
	}
	q.queued++
	q.ids = append(q.ids, id)
	queues[rig] = q
}

// due is the rigs whose queue is to be landed now, in name order. A rig whose
// rules cannot be read is left out and the error comes back beside the rest.
func (b *BatchLandings) due(ctx context.Context) ([]batchDue, error) {
	// Home first: it reads one file in the vault, and the queues are read
	// from the tracker.
	if at, err := b.Home(ctx); err != nil || !at {
		return nil, err
	}
	queues, err := b.queues(ctx)
	if err != nil || len(queues) == 0 {
		return nil, err
	}
	names := make([]string, 0, len(queues))
	for name := range queues {
		names = append(names, name)
	}
	sort.Strings(names)

	now := b.now()
	batches := readBatches(ctx, b.History)
	hold, held := readHarnessHold(ctx, b.Notes, b.Host)
	held = held && hold.Until.After(now)
	b.mu.Lock()
	defer b.mu.Unlock()
	var due []batchDue
	var errs []error
	for _, name := range names {
		rules, err := b.requirements(ctx, name)
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the rules of %s: %w", name, err))
			continue
		}
		settings := rules.LandingSettings()
		q := queues[name]
		// A rig whose last batch was held on main's own red is not gated again
		// while main's head is where that batch held: every landing, whole or in
		// parts, meets the same red (batches 674 and 675 of lampas, mw-gq6.1704).
		// The carrier of that red, queued, is the one landing that does not wait:
		// its landing moves the head (mw-gq6.1708).
		carrier, waits := b.redCarrierDue(ctx, name, rigBatches(batches, name), q)
		if waits {
			continue
		}
		// A batch held red with more than one story in it is landed again in
		// parts, at once the first time: one story's red held the rest, and the
		// next batch would take them all again with it (batch 524 of lampas,
		// mw-gq6.1246). The story its fixer named is left out of the others,
		// which land together; with none named the batch lands as two halves
		// (mw-6ww.119.11.1.2).
		together, heldTogether := HeldRedTogether(rigBatches(batches, name))
		var heldIDs []string
		if heldTogether && settings.Mode == domain.LandingBatch {
			heldIDs = q.among(together.IDs)
		}
		alone := len(heldIDs)
		first := alone > 0 && b.drained[name] != together.Batch
		if failed, was := b.failed[name]; was && (held || (!first && now.Sub(failed) < settings.BatchEvery)) {
			continue
		}
		if found, was := b.nothing[name]; was {
			if !found.queue.same(q) {
				delete(b.nothing, name) // the queue changed: land it
			} else if now.Sub(found.at) < settings.BatchEvery {
				continue
			}
		}
		if carrier != "" {
			due = append(due, batchDue{rig: name, queued: 1, queue: q, carrier: carrier})
			continue
		}
		if alone > 0 {
			due = append(due, batchDue{rig: name, each: true, queued: alone, queue: q, heldRed: together.Batch,
				held: heldIDs, suspect: together.Suspect})
			continue
		}
		if settings.Mode == domain.LandingEach {
			due = append(due, batchDue{rig: name, each: true, queued: q.queued, queue: q})
		} else if BatchDue(settings, q.queued, q.oldest, now) {
			due = append(due, batchDue{rig: name, queued: q.queued, queue: q})
		}
	}
	return due, errors.Join(errs...)
}

// waitsOnMain says the rig's last batch was held on main's own red and main's
// head on the origin is still the one it was held at. A head that cannot be read
// waits for nothing: the rig is landed as before.
func (b *BatchLandings) waitsOnMain(ctx context.Context, rig string, lines []BatchMetric) bool {
	held, ok := HeldOnMainRed(lines)
	if !ok || b.MainHead == nil {
		return false
	}
	branch := held.MainBranch
	if branch == "" {
		return false
	}
	head, err := b.MainHead(ctx, rig, branch)
	return err == nil && head != "" && head == held.MainHead
}

// requirements reads a rig's file as a landing does: a key this mw does not
// know does not stop it.
func (b *BatchLandings) requirements(ctx context.Context, rig string) (domain.EpicRequirements, error) {
	if lenient, ok := b.Rules.(LandingRules); ok {
		rules, _, err := lenient.LandingRequirements(ctx, rig)
		return rules, err
	}
	return b.Rules.EpicRequirements(ctx, rig)
}

// DefaultBatchRecheck is how often a pass with a landing still running looks
// again for a rig that has fallen due (BatchLandings.Recheck).
const DefaultBatchRecheck = time.Minute

// run lands each due rig, each in its own goroutine, so that a landing that
// goes on for long (the grist smoke after a landing of lampas ran an hour)
// does not hold back another rig's (mw-gq6.803): the gate lock and the merge
// slot keep apart what must not overlap. While any landing runs, the pass
// looks again every Recheck for a rig that has fallen due since, and lands it
// too; a rig is landed once in a pass. A rig whose landing failed does not stop
// the others; the pass then fails, naming each.
func (b *BatchLandings) run(ctx context.Context) error {
	due, err := b.due(ctx)
	due, perr := b.pending(ctx, due)
	if len(due) == 0 {
		return errors.Join(err, perr)
	}
	var (
		errMu   sync.Mutex
		errs    = []error{err, perr}
		started = map[string]bool{}
		running int
		ended   = make(chan struct{}, len(due))
	)
	start := func(d batchDue) {
		started[d.rig] = true
		running++
		go func() {
			defer func() { ended <- struct{}{} }()
			err := b.landRig(ctx, d)
			if err == nil {
				b.noteNothingLanded(ctx, d)
				return
			}
			// ErrLeftRunning: the landing goes on apart, and the follower that
			// comes back tells it.
			if !errors.Is(err, ErrLeftRunning) {
				b.mu.Lock()
				if b.failed == nil {
					b.failed = map[string]time.Time{}
				}
				b.failed[d.rig] = b.now()
				b.mu.Unlock()
			}
			errMu.Lock()
			errs = append(errs, fmt.Errorf("landing %s: %w", d.rig, err))
			errMu.Unlock()
		}()
	}
	for _, d := range due {
		if ctx.Err() != nil {
			errMu.Lock()
			errs = append(errs, ctx.Err())
			errMu.Unlock()
			break
		}
		start(d)
	}

	recheck := b.Recheck
	if recheck <= 0 {
		recheck = DefaultBatchRecheck
	}
	tick := time.NewTicker(recheck)
	defer tick.Stop()
	for running > 0 {
		select {
		case <-ended:
			running--
		case <-tick.C:
			if ctx.Err() != nil {
				continue
			}
			// Only this goroutine starts landings, so started and running need no lock.
			again, _ := b.due(ctx) // a read that fails is told by the next pass
			for _, d := range again {
				if !started[d.rig] {
					start(d)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// noteNothingLanded remembers a rig whose landing ended clean with its queue as
// the follower saw it: mw land took nothing from it, and begun again it would
// take nothing again. due leaves the rig be until BatchEvery has passed or the
// queue changes (mw-gq6.824). A read that fails is not held against the rig.
func (b *BatchLandings) noteNothingLanded(ctx context.Context, d batchDue) {
	queues, err := b.queues(ctx)
	if err != nil {
		return
	}
	after, queued := queues[d.rig]
	if !queued || !after.same(d.queue) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nothing == nil {
		b.nothing = map[string]landedNothing{}
	}
	b.nothing[d.rig] = landedNothing{at: b.now(), queue: after}
}

// pending puts first in due each rig of this host whose landing is pending
// (Pending) and is not due already, on the home only: a landing begun by a
// follower before this one, waited for whether or not its queue is due now.
func (b *BatchLandings) pending(ctx context.Context, due []batchDue) ([]batchDue, error) {
	if b.Pending == nil {
		return due, nil
	}
	names, err := b.Pending(ctx)
	if err != nil {
		return due, fmt.Errorf("reading the landings in flight: %w", err)
	}
	var adopt []batchDue
	rigs := b.rigs()
	for _, name := range names {
		if _, here := rigs[name]; !here || slices.ContainsFunc(due, func(d batchDue) bool { return d.rig == name }) {
			continue
		}
		adopt = append(adopt, batchDue{rig: name, adopted: true})
	}
	if len(adopt) == 0 {
		return due, nil
	}
	if at, err := b.Home(ctx); err != nil || !at {
		return due, err
	}
	return append(adopt, due...), nil
}

// landRig lands the queue of one rig: all of it at once, or on a rig that lands
// each story by itself, one story at a time until none is left. A landing that
// leaves the queue as long as it was stops the drain, so that it cannot go on
// for ever.
func (b *BatchLandings) landRig(ctx context.Context, d batchDue) error {
	if d.carrier != "" {
		return b.landCarrier(ctx, d)
	}
	if !d.each {
		return b.landWhole(ctx, d)
	}
	if d.heldRed > 0 {
		return b.landHeld(ctx, d)
	}
	for left := d.queued; left > 0; {
		if err := b.landOne(ctx, d); err != nil {
			return err
		}
		queues, err := b.queues(ctx)
		if err != nil {
			return err
		}
		remaining := queues[d.rig].queued
		if remaining >= left {
			return fmt.Errorf("a story was landed by itself and %d are still queued", remaining)
		}
		left = remaining
		// A drain takes long: the home may move between two of its landings.
		// What is left is then the new home's to land (mw-gq6.1207).
		if left > 0 {
			if at, err := b.Home(ctx); err != nil || !at {
				return err
			}
		}
	}
	return nil
}

// landWhole lands the whole queue of a rig. A busy home does not make a rig
// wait for its load and its gate lock while another host sits idle: it has the
// batch landed there (the batch claim keeps it one batch at a time,
// mw-gq6.1616). So do the landings of a drain (landOne) and of a held batch in
// parts (landPart), each deciding for itself (mw-gq6.1618), and each landing here
// is handed on when a host frees while it waits for the gate lock (landAtHome).
func (b *BatchLandings) landWhole(ctx context.Context, d batchDue) error {
	if host, elsewhere := b.freeHost(ctx, d); elsewhere {
		return b.Elsewhere.Land(ctx, host, d.rig, LandScope{})
	}
	return b.landAtHome(ctx, d, LandScope{}, func(ctx context.Context) error { return b.Land(ctx, d.rig, false) })
}

// landOne lands the oldest queued story of a rig by itself, on a host with room
// when the home is busy, as mw land <rig> --one there.
func (b *BatchLandings) landOne(ctx context.Context, d batchDue) error {
	if host, elsewhere := b.freeHost(ctx, d); elsewhere {
		return b.Elsewhere.Land(ctx, host, d.rig, LandScope{One: true})
	}
	return b.landAtHome(ctx, d, LandScope{One: true}, func(ctx context.Context) error { return b.Land(ctx, d.rig, true) })
}

// landScoped lands the stories a scope names (mw land <rig> --only), on a host
// with room when the home is busy.
func (b *BatchLandings) landScoped(ctx context.Context, d batchDue, scope LandScope) error {
	if host, elsewhere := b.freeHost(ctx, d); elsewhere {
		return b.Elsewhere.Land(ctx, host, d.rig, scope)
	}
	return b.landAtHome(ctx, d, scope, func(ctx context.Context) error { return b.LandScoped(ctx, d.rig, scope) })
}

// LandScope is which of a rig's queued stories an mw land takes: Only, when set,
// just these, and Without leaves these out; One takes the oldest only.
type LandScope struct {
	One     bool
	Only    []string
	Without []string
}

// landHeld lands again the stories of a batch held red together, in parts
// (mw-6ww.119.11.1.2): the stories but its suspect as one batch, then the suspect
// alone; with no suspect, in two halves, oldest first. A part held red again,
// of several, goes one story at a time, stopping at the first held red alone:
// that story is left out of the batches after it (BatchLand.leaveOutHeldAlone),
// so the rest of the queue lands without it (mw-gq6.1246). A part held does not
// stop the next: it is separate work, and what was in it stays queued.
func (b *BatchLandings) landHeld(ctx context.Context, d batchDue) error {
	b.mu.Lock()
	if b.drained == nil {
		b.drained = map[string]int{}
	}
	b.drained[d.rig] = d.heldRed
	b.mu.Unlock()
	if b.LandScoped == nil {
		return b.landWhole(ctx, d)
	}
	var errs []error
	for i, part := range heldParts(d.held, d.suspect) {
		if i > 0 {
			if at, err := b.Home(ctx); err != nil || !at {
				return errors.Join(append(errs, err)...)
			}
		}
		if err := b.landPart(ctx, d, part); err != nil {
			if errors.Is(err, ErrLeftRunning) || ctx.Err() != nil {
				return err
			}
			errs = append(errs, err)
			// A part held on main's own red says the rest would meet it too:
			// they stay queued until main's head moves (mw-gq6.1704).
			if _, onMain := HeldOnMainRed(rigBatches(readBatches(ctx, b.History), d.rig)); onMain {
				break
			}
		}
	}
	return errors.Join(errs...)
}

// heldParts divides the stories of a held batch (oldest first) into the batches
// they are landed again in: all but the suspect, then the suspect; or, with no
// suspect among them, two halves. One story is one part.
func heldParts(ids []string, suspect string) [][]string {
	switch {
	case len(ids) == 0:
		return nil
	case len(ids) == 1:
		return [][]string{ids}
	case slices.Contains(ids, suspect):
		var rest []string
		for _, id := range ids {
			if id != suspect {
				rest = append(rest, id)
			}
		}
		return [][]string{rest, {suspect}}
	}
	half := len(ids) / 2
	return [][]string{ids[:half], ids[half:]}
}

// landPart lands ids as one batch. A batch of several that ends held red, as
// the rig's last batch line says, is landed again one story at a time.
func (b *BatchLandings) landPart(ctx context.Context, d batchDue, ids []string) error {
	err := b.landScoped(ctx, d, LandScope{Only: ids})
	if err == nil || len(ids) < 2 || errors.Is(err, ErrLeftRunning) || !b.heldRedAgain(ctx, d.rig, ids) {
		return err
	}
	for _, id := range ids {
		if err := b.landScoped(ctx, d, LandScope{Only: []string{id}}); err != nil {
			return err
		}
	}
	return nil
}

// heldRedAgain says the rig's last batch line is a batch held red of exactly
// ids.
func (b *BatchLandings) heldRedAgain(ctx context.Context, rig string, ids []string) bool {
	lines := rigBatches(readBatches(ctx, b.History), rig)
	if len(lines) == 0 {
		return false
	}
	last := lines[len(lines)-1]
	if !last.heldRed() || len(last.IDs) != len(ids) {
		return false
	}
	for _, id := range last.IDs {
		if !slices.Contains(ids, id) {
			return false
		}
	}
	return true
}

// BatchFixerName is the name the fixer of a batch is run under, and its run's
// directory under runs/: batch-<rig>-<n>.
func BatchFixerName(rig string, number int) string {
	return fmt.Sprintf("batch-%s-%d", rig, number)
}

// holdQueue keeps the stories a batch took held for as long as it runs: the
// lease of each claim is renewed, and each carries the batch's closing-out mark
// the way a single close-out's story does (markClosingOut). A story queued for
// hours has a lapsed lease by design; once the batch lands it, that lapsed lease
// and its landed run are all mw sweep, mw dispatch and a close-out's look for
// abandoned stories see of it, while the batch is still writing its close
// (mw-5r3p30.1206). The renewal is best effort and says nothing of a story
// already closed: the batch closes them one by one while it holds the rest. The
// release it returns stops both and clears the marks.
func (b BatchLand) holdQueue(ctx context.Context, queue []BatchStory, number int) (release func() []string) {
	n := b.Next
	if n.Tracker == nil || len(queue) == 0 {
		return func() []string { return nil }
	}
	ctx, cancel := context.WithCancel(ctx)
	beat := func() {
		for _, s := range queue {
			// A claim already closed, or one that is another host's, is no reason to stop.
			_ = n.Tracker.HeartbeatClaim(ctx, s.ID)
		}
	}
	beat()
	var unmarks []func()
	for _, s := range queue {
		_, unmark := n.markClosingOutOfBatch(ctx, s.ID, number)
		unmarks = append(unmarks, unmark)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n.wait(ctx, HeartbeatInterval) == nil {
			if ctx.Err() != nil {
				return
			}
			beat()
		}
	}()
	return func() []string {
		cancel()
		<-done
		for _, unmark := range unmarks {
			unmark()
		}
		return nil
	}
}

// keepApartIfTaken stops this landing's records going into a folder another
// host's batch has in the vault's origin. Its files are kept in a folder beside
// the numbered ones, which no reader of the batches takes for a batch, the
// outcome there says so, and the report's notes say so: the other host's records
// are never written over (mw-gq6.1665). It returns the paths to commit, the
// batch's own where they were moved.
func (b BatchLand) keepApartIfTaken(ctx context.Context, report *BatchReport, paths []string) []string {
	folders, ok := b.Records.(BatchFolders)
	if !ok || report.Number < 1 {
		return paths
	}
	taken, err := folders.BatchTakenInOrigin(ctx, report.Rig, report.Number)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("whether the vault's origin already holds %s could not be read: %v", report.Label(), err))
		return paths
	}
	if !taken {
		return paths
	}
	why := fmt.Sprintf("NOT KEPT AS BATCH %d: another host's batch %d of %s is already in the vault's origin, so this landing's records were not written over it", report.Number, report.Number, report.Rig)
	apart, err := folders.KeepBatchApart(ctx, report.Rig, report.Number, why)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %s, and its folder could not be moved aside, so its records are not committed: %v", report.Label(), why, err))
		return nil
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s: %s; its records are kept in %s", report.Label(), why, apart))
	numbered := path.Join(BatchDir, report.Rig, strconv.Itoa(report.Number)) + "/"
	moved := make([]string, 0, len(paths))
	for _, p := range paths {
		if rest, found := strings.CutPrefix(p, numbered); found {
			p = path.Join(apart, rest)
		}
		moved = append(moved, p)
	}
	report.Records = moved
	return moved
}
