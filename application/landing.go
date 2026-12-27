package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LandingPrefix is what the throwaway worktree a story is landed in is named
// after — it is made beside the rig's story worktrees, with something unique
// after this prefix, so that two landings never share a directory. MergeTries is how many times a landing will fetch, merge and push again
// after losing the race to the other host. Bounded, because a host that keeps
// losing the race is a host with something else wrong with it.
const (
	LandingPrefix = ".mw-landing-"
	MergeTries    = 3
)

// The ways a landing stops that mw itself knows what to do about: a merge it
// will not resolve, a push the remote refused because somebody else got there
// first, and a push that failed on a fault at the remote itself — never a
// stated refusal — worth trying again. Adapters wrap their own words around
// these.
var (
	ErrMergeConflict = errors.New("the merge has conflicts")
	ErrPushRejected  = errors.New("the push was rejected: the branch moved on the remote")
	ErrPushTransient = errors.New("the push failed: a fault at the remote, not a stated refusal")
	// ErrPushPrivateTerm is a push mw would not make: a commit it would send
	// adds a line holding a term of the private list, even if a later commit
	// takes it out (mw-gq6.1543). The refusal names the commit and file, never
	// the term nor the line.
	ErrPushPrivateTerm = errors.New("the push was not made: a commit adds a line holding a term of the private list")
)

// MergeConflict is a merge that could not be made, with the paths git left
// unmerged, read before the merge was undone (mw-gq6.559). It is an
// ErrMergeConflict whatever wraps it; ConflictFiles reads the paths back.
type MergeConflict struct {
	// Files are the conflicting paths, relative to the rig.
	Files []string
	// Said is the error as it reads, git's lines included.
	Said string
}

func (c *MergeConflict) Error() string { return c.Said }

// Is makes a MergeConflict an ErrMergeConflict for errors.Is.
func (c *MergeConflict) Is(target error) bool { return target == ErrMergeConflict }

// ConflictFiles are the paths err says a merge conflicted in; none when it
// does not say, as with a bare ErrMergeConflict.
func ConflictFiles(err error) []string {
	var c *MergeConflict
	if errors.As(err, &c) {
		return c.Files
	}
	return nil
}

// Landed is one merge of a story's branch into its target branch: the commit
// the target branch now points at, and whether the branch simply moved forward
// onto the story's work or a merge commit had to be made. A merge commit means
// the target branch moved while the story was worked, and so that the merged
// result is a combination nothing has ever been tested on.
//
// Before is the commit the landing worktree was at before the merge: the target
// branch as the remote had it. Version, when it is not empty, is the version
// the landing raised the rig to, in a commit of its own that Commit then is.
type Landed struct {
	Commit      string
	FastForward bool
	Before      string
	Version     string
	// Unioned are the files the merge conflicted in that the rig lists
	// (union_merge_files) and mw's trim-safe driver settled: each side's added
	// lines kept, and each side's removed ones left out (mw-gq6.499). Empty for
	// a merge that had no conflict.
	Unioned []string
	// Regenerated are the generated files the merge conflicted in that the rig
	// lists (regenerated_files) and whose generator was run on the merged tree,
	// each with the command that wrote it again. Empty for a merge that had no
	// such conflict.
	Regenerated []Regeneration
}

// Regeneration is one generated file a merge settled by running its generator:
// the file, and the rig's command that wrote it again.
type Regeneration struct {
	Path string
	Run  string
}

// String is 'regenerated <path> by <run>', as the batch's notes and the
// landing's report say it.
func (r Regeneration) String() string { return "regenerated " + r.Path + " by " + r.Run }

// RegenerationLines are the lines of regenerations, one each, in their order.
func RegenerationLines(regenerated []Regeneration) []string {
	lines := make([]string, 0, len(regenerated))
	for _, r := range regenerated {
		lines = append(lines, r.String())
	}
	return lines
}

// VersionBump asks a landing worktree to raise the rig's version after a merge:
// Files are the files that carry it, relative to the rig, the first of which
// is the one read; Before is the commit the merge started from and Branch the
// story's branch, whose own changes to the version are told from the target
// branch's; StoryID names the story in the commit.
//
// Changelog, when it is not empty, are the rig's changelog files (a .json and a
// .md one) and Entry the note to put at the top of each, under the version the
// rig comes to: it rides in the same commit as the version. Entry.Version is
// the landing's to fill in.
//
// Entries, when it is not empty, stands in for Entry: a batch's notes, one per
// story it lands, put at the top of each file in their order, so that the last
// is on top, all under the one version the batch raises the rig to. Branch is
// then the batch's own HEAD, and StoryID names the batch.
type VersionBump struct {
	Files     []string
	Before    string
	Branch    string
	StoryID   string
	Minor     bool
	Changelog []string
	Entry     domain.ChangelogEntry
	Entries   []domain.ChangelogEntry
	// NoRaise writes Entries under the version the files hold now and raises
	// nothing: the notes of a story that joined the batch after its Version
	// commit was made, in a commit of its own (mw-gq6.1826).
	NoRaise bool
}

// Notes are the changelog entries a bump writes, in the order they are put at
// the top of the files: Entries, or Entry alone; one with no text is none.
func (b VersionBump) Notes() []domain.ChangelogEntry {
	all := b.Entries
	if len(all) == 0 {
		all = []domain.ChangelogEntry{b.Entry}
	}
	var notes []domain.ChangelogEntry
	for _, entry := range all {
		if entry.Text != "" {
			notes = append(notes, entry)
		}
	}
	return notes
}

// Bumped is what a VersionBump did: the version the files now hold and the
// commit that raised it. Version is empty when the story's branch had changed
// the version itself; then Commit is empty too, unless the story's note was
// committed under that version ("What's new X.Y.Z (<story>)").
//
// Tidied says, a sentence each, what the changelog files held twice that the
// bump took out or folded on its way (mw-gq6.514): a landing notes each, for a
// file that holds one was written wrong before.
type Bumped struct {
	Version string
	Commit  string
	Tidied  []string
}

// Landing is the port a story's work is put on its target branch through. One
// adapter is git; it works in a throwaway worktree of the rig cut from the
// target branch as the remote has it, so that neither the rig's own checkout nor
// the story's worktree is disturbed by the landing.
//
// Nothing here ever forces anything. A push that is refused comes back as
// ErrPushRejected for the caller to fetch and try again, and a merge that
// conflicts comes back as ErrMergeConflict with the landing already undone. A
// merge that could not be made with no file in conflict is an ordinary error, and
// no verdict on the branch (mw-gq6.2293).
type Landing interface {
	// Ahead counts the commits branch has that base does not: what landing the
	// story would actually put on the target branch. Zero means the session
	// committed nothing, and there is nothing to land.
	Ahead(ctx context.Context, rigDir, branch, base string) (int, error)

	// MergedInto reports the commit at branch's tip and whether branch has work
	// of its own that base already holds: the branch is there, it has moved on
	// from where it was cut, and its tip is an ancestor of base. It is the sign
	// that a close-out got past its merge, asked of a story whose session died
	// before the story was closed (mw-gq6.161). A branch that is absent, or
	// that holds nothing of its own, is not merged, and is no error.
	MergedInto(ctx context.Context, rigDir, branch, base string) (tip string, merged bool, err error)

	// Uncommitted lists the paths the working tree at dir has changed and not
	// committed — modified, added, deleted and untracked alike, each file on its
	// own line of the list, ignored files not at all. Empty means the worktree
	// is clean. It is how a close-out tells a session that did nothing from one
	// that did the work and never committed it.
	Uncommitted(ctx context.Context, dir string) ([]string, error)

	// CommitLeftovers commits everything left uncommitted in the working tree
	// at dir — tracked and untracked alike — under message, and reports the
	// commit it made. It is how a retry keeps a session's unfinished work
	// rather than losing it once the worktree that holds it is bundled and
	// removed.
	CommitLeftovers(ctx context.Context, dir, message string) (string, error)

	// Commits is those same commits themselves — the ones landing would put on
	// the target branch — oldest first, each with the short hash a person names
	// it by and its whole message, trailers and all. It is how a close-out
	// reads what it is about to land before it lands it.
	Commits(ctx context.Context, rigDir, branch, base string) ([]Commit, error)

	// OpenLanding cuts a throwaway worktree of the rig at base, detached from
	// every branch, and reports where it is. It is where the merge is made, the
	// merged result is tested and the push is made from.
	OpenLanding(ctx context.Context, rigDir, base string) (string, error)

	// RefHead reports the commit ref points at, as the rig has it. It is how a
	// close-out records the target branch's head a conflicted story was sent
	// back against, to tell whether the branch has moved since.
	RefHead(ctx context.Context, rigDir, ref string) (string, error)

	// UnionNotes makes the repository the worktree at dir belongs to merge
	// CLAUDE.md by mw's trim-safe driver (`CLAUDE.md merge=trimsafe` in its
	// info/attributes, in place of the `CLAUDE.md merge=union` an older mw
	// wrote), so that two stories appending lines to it merge, and rebase,
	// without a conflict, and one that trims it keeps its trim (mw-gq6.499).
	// Nothing tracked changes, and doing it again changes nothing.
	// OpenLanding does the same for every landing it opens.
	UnionNotes(ctx context.Context, dir string) error

	// Merge merges branch into what the landing worktree has checked out. A
	// merge that conflicts is undone before the error comes back, so that the
	// landing worktree is left as it was found.
	Merge(ctx context.Context, landingDir, branch string) (Landed, error)

	// MergeUnion is Merge for a rig that lists files whose conflicts are settled
	// (mw-gq6.424): when the merge conflicts in files that all match one of
	// union's paths or globs, each is resolved by mw's trim-safe driver, never
	// git's union (mw-gq6.499), the merge is committed, and Unioned names them.
	// A file the driver cannot settle is a conflict as well. A conflict in any
	// other file as well is undone exactly as Merge undoes it, none of the
	// listed files merged. Nothing is written to the rig's attributes.
	MergeUnion(ctx context.Context, landingDir, branch string, union []string) (Landed, error)

	// MergeRuled is MergeUnion for a rig that also lists generated files
	// (regenerated_files): when the merge conflicts only in files that rules
	// list, as union or as regenerated, each union file is settled as MergeUnion
	// settles it and each regenerated one takes the target's side; then each
	// regenerated entry that matched a conflicted file runs its command once in
	// the landing worktree, what it rewrote is staged, and the merge is
	// committed, Regenerated naming each file and command. A command that exits
	// non-zero or leaves a conflict marker in a file is a conflict as well, its
	// last lines in the error. A file both rules list is regenerated.
	MergeRuled(ctx context.Context, landingDir, branch string, rules domain.MergeRules) (Landed, error)

	// BumpVersion raises the patch of the version in the first of bump.Files,
	// writes it into all of them and commits that as "Version X.Y.Z (<story>)"
	// in the landing worktree, unless the story's branch changed that version
	// since it was cut and the target's version before the merge is below it: then
	// the Builder raised it deliberately, and nothing is touched. When the target
	// already holds that version or a higher one (another landing took the same
	// number while the story waited), the version is raised once more from what
	// the merge holds, so each landing has a version of its own (mw-vvrix1t). The files keep every byte but the version fields. With bump.Changelog
	// the entry is written into those files in the same commit, or, for a story
	// that raised the version itself, in a commit of its own. With bump.NoRaise the
	// version is left as it is and the entries go under it in a commit of their own.
	BumpVersion(ctx context.Context, landingDir string, bump VersionBump) (Bumped, error)

	// Push publishes what the landing worktree has checked out as branch on the
	// remote. A remote that has moved on refuses it, and the refusal comes back
	// as ErrPushRejected; a fault at the remote itself, worth trying again,
	// comes back as ErrPushTransient. Nothing is ever forced.
	Push(ctx context.Context, landingDir, remote, branch string) error

	// KeepOrigin makes the branch the worktree at dir has checked out one the
	// remote's copy of branch can be fast-forwarded to, without changing a file
	// of it: when the remote holds branch at a commit this one does not contain
	// (an earlier attempt's push, the branch since rebuilt), that tip is merged
	// in keeping this branch's tree, dated no later than the tip it merges onto
	// so that a closing comment written after that tip is still after the
	// newest commit. A branch the remote lacks, or holds at an ancestor, is left
	// as it is. Remote is the remote's tip as read ("" when it has none), Head
	// the worktree's commit afterwards. Nothing is pushed or forced.
	KeepOrigin(ctx context.Context, dir, remote, branch string) (KeptOrigin, error)

	// CloseLanding takes the throwaway worktree away again. Closing what is not
	// there is not an error.
	CloseLanding(ctx context.Context, rigDir, landingDir string) error

	// Bundle captures every commit branch has that base does not into one
	// self-contained file at dest, replayable into any clone of this rig, and
	// reports the commit at branch's tip that it captured. It makes dest's
	// directory if it is not there yet. It is how a retry keeps a branch's
	// work safe before the branch itself is deleted.
	Bundle(ctx context.Context, rigDir, branch, base, dest string) (string, error)

	// VerifyBundle checks that a bundle Bundle made can be replayed into this
	// rig — that every commit it is built on is here. A bundle that cannot is
	// an error: nothing may rely on one that does not verify.
	VerifyBundle(ctx context.Context, rigDir, dest string) error

	// FilesBetween lists the files `git diff --name-only from...to` names in the
	// worktree at dir: what to changed since its merge base with from. A fixer's
	// commit is asked as hash^ to hash, a story's branch as the batch's base to
	// the branch (mw-gq6.1014).
	FilesBetween(ctx context.Context, dir, from, to string) ([]string, error)

	// OnBranch says whether commit is reachable from ref in the worktree at
	// dir: a fixer's commit the story's branch already holds needs no pick
	// (mw-gq6.1055).
	OnBranch(ctx context.Context, dir, commit, ref string) (bool, error)

	// Carry cherry-picks commits, in order, onto onto in the worktree at dir,
	// pushes the result as branch on the remote (never forced), and puts the
	// worktree back where it stood, whatever came of it. It reports the commit
	// pushed. A pick that conflicts, or a push the remote refuses, is an error
	// and nothing is pushed; a commit onto already holds, or whose pick comes
	// out empty, is skipped as nothing to do (mw-gq6.1055). It is how a held
	// batch's fixer's commits for one story reach that story's branch
	// (mw-gq6.1014).
	Carry(ctx context.Context, dir, remote string, commits []string, onto, branch string) (string, error)

	// Advance fast-forwards the rig's own checkout onto commit, the one a landing
	// has just put on branch at the remote. The landing was made in a worktree of
	// its own, so this checkout is behind it until it is moved. It is moved only
	// when it is on branch, has no uncommitted work and is behind commit;
	// anything else is left exactly as it was and Left says why. Nothing is ever
	// merged or forced, and an error is git failing, not a checkout left alone.
	Advance(ctx context.Context, rigDir, branch, commit string) (Advanced, error)
}

// LeftoversKeeper is what a Landing may also do: keep what the worktree at dir
// holds uncommitted, tracked and untracked alike, as a diff against HEAD in the
// file dest (its directory made if it is not there), and then leave the worktree
// exactly as HEAD has it, clean. It is how a failed fixer's files are discarded
// without being lost (mw-qqxlwm3.1).
type LeftoversKeeper interface {
	KeepLeftovers(ctx context.Context, dir, dest string) error
}

// KeptOrigin is what Landing.KeepOrigin found: Remote the tip the remote holds
// the branch at (empty when it holds none), Head the commit the worktree is at
// once it was done, and Merged whether that tip was merged in to make it so.
type KeptOrigin struct {
	Remote string
	Head   string
	Merged bool
}

// Advanced is what became of the rig's own checkout after a landing: Moved when
// it was fast-forwarded onto the landed commit, Left as the plain reason when it
// was left alone. Level is a checkout that already held the landed commit, on
// the target branch, so there was nothing to move (something else brought it up
// before mw looked); Held is then the reason it is still no place to build from
// (it is on another branch, or has uncommitted work), empty when it is. Held is
// also what a git that failed leaves, with Level false. Busy is a checkout not
// looked at at all, because the rig's after-landing run holds it (holdCheckout):
// where it was left and why.
type Advanced struct {
	Moved bool
	Level bool
	Left  string
	Held  string
	Busy  string
}

// Current says the checkout holds the landed commit and may be built from: it
// was moved onto it, or was level with it and clean. It is what the rig's
// after-landing command and grist smoke wait for.
func (a Advanced) Current() bool { return a.Moved || (a.Level && a.Held == "") }

// NotCurrent is the plain reason the checkout is not one to build from, for the
// note that says the after-landing command was not run; empty when it is
// Current. target is the branch the landing was made on.
func (a Advanced) NotCurrent(target string) string {
	switch {
	case a.Current():
		return ""
	case a.Busy != "":
		return "the rig checkout was " + a.Busy
	case a.Left != "":
		return "the rig checkout was left as it was: " + a.Left
	case a.Held != "" && a.Level:
		return "the rig checkout is at the landed commit but is no place to build from: " + a.Held
	case a.Held != "":
		return "the rig checkout could not be brought up to " + target + ": " + a.Held
	}
	return "the rig checkout was not brought up to " + target + " and git gave no reason"
}

// Commit is one commit a landing would put on the target branch: the short hash
// a person names it by, its whole message, when it was committed and when it
// was authored (each zero when the adapter could not say). A rebase moves the
// committer date and keeps the author date (mw-gq6.1933).
type Commit struct {
	Hash      string
	Message   string
	Committed time.Time
	Authored  time.Time
}

// madeAt is when the commit's work was made, the time a comment on the story is
// measured against: its author date, which mw's own rebase of the branch keeps
// with the patch, else its committer date when the adapter gave none
// (mw-gq6.1933).
func (c Commit) madeAt() time.Time {
	if c.Authored.IsZero() {
		return c.Committed
	}
	return c.Authored
}

// The two ways a commit message says a machine wrote it. Both are matched with
// the case folded away, because a trailer git wrote and a trailer a model wrote
// do not agree on it.
const (
	// coAuthoredBy is a trailer naming a second author. This factory has one
	// human and no other contributors, so on a branch mw is about to land there
	// is no innocent one: any Co-Authored-By at all is an AI signing the work.
	coAuthoredBy = "co-authored-by:"

	// generatedWith is the line Claude Code puts in a pull request description
	// — "Generated with [Claude Code](...)" — and that sessions copy into
	// commit messages.
	generatedWith = "generated with"
)

// AIAttribution is the line of a commit message that signs the work as a
// machine's, or the empty string when the message carries none. A line is one
// when, ignoring case and surrounding space, it begins with a Co-Authored-By
// trailer or holds the words "generated with" anywhere in it, provided
// "generated" begins a word: a word boundary (the start of the line or any
// character that is not a letter or digit) must come before it, so "Data
// regenerated with --infer-text" passes and "Generated with Claude Code" does not.
//
// This is the whole rule, and it is deliberately blunt: a seat outlives every
// session that occupies it, so the seat signs the work and the model never
// does, and a history that cannot be read as one human's is not worth arguing
// about line by line.
func AIAttribution(message string) string {
	for _, line := range strings.Split(message, "\n") {
		said := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(said, coAuthoredBy) || startsAWord(said, generatedWith) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// startsAWord reports whether phrase occurs in said with a word boundary before
// it: at the start of said, or after a character that is neither a letter nor a
// digit.
func startsAWord(said, phrase string) bool {
	for from := 0; ; {
		at := strings.Index(said[from:], phrase)
		if at < 0 {
			return false
		}
		at += from
		if at == 0 {
			return true
		}
		before, _ := utf8.DecodeLastRuneInString(said[:at])
		if !unicode.IsLetter(before) && !unicode.IsDigit(before) {
			return true
		}
		from = at + 1
	}
}

// Checked is one run of a rig's own tests: whether they passed, what they
// printed, and the command that was run, so that a person reading a story that
// was stopped can run the same thing by hand.
//
// NotRun is a run that did not get as far as running any tests: the shell found
// no program to run (exit status 127) or could not run the one it found (126).
// It is a host missing its toolchain, not a story with a red test, and so it is
// told apart from Passed being false. It is never set together with Passed.
type Checked struct {
	Command string
	Passed  bool
	NotRun  bool
	Output  string

	// Read says how the command line was read when the port reads it afresh for
	// each run of the gate (mw-gq6.1006); zero when it does not.
	Read GateRead
}

// Tail is the last lines of what the tests printed, for a comment on a story.
// The whole output of a test run is far too long to write onto a bead.
func (c Checked) Tail(lines int) string { return RecentLines(c.Output, lines) }

// Checks is the port a rig's own tests are run through. What the command is
// belongs to the rig and to the host it is run on, not to this package: a rig
// whose tests are `make test` and a rig whose tests are something else are the
// same thing here.
type Checks interface {
	// Run runs a rig's tests in a directory — the story's worktree, or the
	// throwaway worktree a landing was merged in. The rig is named as well as
	// the directory because what the tests are belongs to the rig, while where
	// they are run changes with every story. Tests that fail are a Checked that
	// did not pass, not an error: an error is the command not running at all.
	Run(ctx context.Context, rig, dir string) (Checked, error)
}

// RelatedRun is one try at a rig's related-tests line: the files the branch
// changed, and what the line came to. Ran is false when nothing was run, and
// then NoFiles says why: the rig names a line but the branch left no file to
// give it (a branch that only deleted files); with NoFiles false, the rig names
// no line.
type RelatedRun struct {
	Checked
	Files   []string
	Ran     bool
	NoFiles bool
}

// RelatedSpan is what a related-tests line is given the files of: what the
// worktree's HEAD changed since its merge-base with Base (three dots, as
// SpecChecks has it). Skip, when it is not empty, is a commit of mw's own that
// is not the branch's work, the version bump of a landing: its changes are
// left out (a bump of package.json would otherwise make a rig's test runner
// relate that file to a great part of its tests), and what comes after it is
// not. Also are test files that the stories' own checks failed (mw-gq6.808): a
// line that picks tests by import graph never selects a test that reads source
// files as text, so those files are given to it as well as the changed ones.
type RelatedSpan struct {
	Base string
	Skip string
	Also []string
}

// RelatedChecks is the port a rig's related-tests line is run through
// (mw-gq6.601): the rig's own command for the part of its tests that bear on
// the files a branch changed, given those files, in place of the rig's whole
// tests at the landing gate. Only the gate is given this port; mw suite
// runs the whole tests, and so does mw check unless the host gates the rig's Builders
// by the tests a change reaches (ReachedGates).
type RelatedChecks interface {
	RunRelated(ctx context.Context, rig, dir string, span RelatedSpan) (RelatedRun, error)
}

// SpecsChecked is one run of a rig's changed-specs command: the spec files it
// was run on (empty when the story changed none, or the rig names no command, and
// then nothing was run) and what that run came to. LeftOut are the changed
// specs the rig's timing_tests name, which are not given to the command: they
// run only in the nightly timing job (mw-gq6.682).
type SpecsChecked struct {
	Checked
	Specs   []string
	LeftOut []string
	// RanAgain says the run that stands is already a run again, so that no more
	// is made of it; PassedAlone names the failing tests of the run before it that
	// passed alone on the tree, when this is the run again after they did
	// (mw-gq6.2244). A process of its own keeps both with its result.
	RanAgain    bool
	PassedAlone []string
}

// SpecChecks is the port a rig's changed-specs command is run through
// (mw-gq6.366): the rig's own command for end-to-end specs the rig's gate does
// not run, given only the spec files the story's branch added or changed since
// its merge-base with base. A rig that names no command, and a story that changed
// no spec, are a SpecsChecked with no Specs and nothing run.
type SpecChecks interface {
	RunSpecs(ctx context.Context, rig, dir, base string) (SpecsChecked, error)
}

// MergeSlot is the port that keeps two close-outs from landing on one rig's
// target branch at the same time. It is per rig and per host: the other host
// has its own, and the two hosts take turns by the rig's CrossSlot, taken
// inside it (mw-gq6.359, mw-gq6.421). The remote still settles whatever race
// gets past both.
type MergeSlot interface {
	// Take waits for the rig's slot and reports the holding, which the caller
	// gives back. holder says who has it, for whoever finds it taken. It gives
	// up when ctx does.
	Take(ctx context.Context, rigDir, holder string) (Holding, error)
}

// SharedMergeSlot is a MergeSlot that can also be held together with other
// holders of the same kind: the rig's worktree checks (mw check, a part or the
// whole of the gate) share it, so one story's gate never waits for a sibling
// story's, while a landing, which Take gives the slot to alone, still waits for
// every running check and they for it (mw-6zgnz5y). A shared hold and an
// exclusive one never overlap; waiters take their turns in the order they came,
// so a landing is not starved by checks arriving behind it.
type SharedMergeSlot interface {
	MergeSlot
	// TakeShared waits for the rig's slot to be free of any exclusive hold
	// and reports a holding that other shared holdings may sit beside.
	TakeShared(ctx context.Context, rigDir, holder string) (Holding, error)
}

// YieldingHolding is a Holding taken alone that can give up the exclusive hold
// for a wait of its own without letting go of the slot: a batch landing waits
// for its fixer and for a busy host to calm with the slot shared, so that the
// rig's checks run beside the wait, and takes it alone again before its tests,
// which no check may run beside (mw-4hqh0en). Yield makes the hold shared, at
// once and with no moment in which the slot is free; Resume makes it exclusive
// again, waiting for the checks that started in the meantime to end, and keeping
// new ones out while it does. Both do nothing when the holding is not in the
// state they change.
type YieldingHolding interface {
	Holding
	Yield(ctx context.Context) error
	Resume(ctx context.Context) error
}

// SlotSharers is what a YieldingHolding may also say: whether another holder
// shares the slot beside it while it is yielded. A check that took the slot
// shared but is not yet queued for the gate lock is such a holder, and is no
// waiter a gate lock's Waiting counts (mw-gq6.1351).
type SlotSharers interface {
	SharedByOthers() bool
}

// takeForCheck takes the rig's slot for a worktree check: shared when the slot
// can be, exclusive when it cannot.
func takeForCheck(ctx context.Context, slot MergeSlot, rigDir, holder string) (Holding, error) {
	if shared, ok := slot.(SharedMergeSlot); ok {
		return shared.TakeShared(ctx, rigDir, holder)
	}
	return slot.Take(ctx, rigDir, holder)
}

// SlotWaitError is what a wait for the merge slot returns when its context gave
// up while the slot was still held: who held it, since when, and how long the
// wait had gone on. Err is why the wait ended (the context's error).
type SlotWaitError struct {
	Path   string
	Holder string
	// Since is when the holder took the slot, zero when the slot does not say.
	Since  time.Time
	Waited time.Duration
	Err    error
}

func (e *SlotWaitError) Error() string {
	return fmt.Sprintf("waiting for the merge slot %s, held by %q: %v", e.Path, e.Holder, e.Err)
}

func (e *SlotWaitError) Unwrap() error { return e.Err }

// ErrSlotCap is what a MergeSlot's Take wraps when it waited the overall most a
// close-out waits for the slot and it was still held (mw-gq6.467): the holder
// was alive and still at its close-out, or the slot kept changing hands. The
// close-out's work is not at fault, so the story is handed back for its
// close-out alone (RunCloseOutAgain) rather than stopped.
var ErrSlotCap = errors.New("the merge slot was still held at the overall most a close-out waits for it")

// SlotNotes is the part of the shared tracker's key-value store a rig's
// cross-host merge slot is kept in (CrossSlot). It is TrackerSync's own Note,
// SetNote and ClearNote, narrowed.
type SlotNotes interface {
	Note(ctx context.Context, key string) (string, error)
	SetNote(ctx context.Context, key, value string) error
	ClearNote(ctx context.Context, key string) error
}

// Holding is a merge slot somebody has. Releasing it twice is harmless.
type Holding interface {
	// Release gives the slot back.
	Release(ctx context.Context) error

	// HeldBy is who took it, as it was told.
	HeldBy() string
}

// Dispatcher is the port mw carries the baton on with: whatever is ready on
// this host becomes a running session. Dispatch is the implementation; the port
// is here so that closing out a story can be tested without one, and so that a
// close-out depends on the act rather than on the use case.
type Dispatcher interface {
	Run(ctx context.Context) (DispatchReport, error)
}

// Dispatch satisfies the port.
var _ Dispatcher = Dispatch{}

// Rejected reports whether err is a push the remote refused because the branch
// had moved: one of the two landing failures worth trying again.
func Rejected(err error) bool { return errors.Is(err, ErrPushRejected) }

// Transient reports whether err is a push that failed on a fault at the
// remote itself, worth trying again, as against a reason the remote states
// and will never take back.
func Transient(err error) bool { return errors.Is(err, ErrPushTransient) }

// Conflicted reports whether err is a merge that could not be made.
func Conflicted(err error) bool { return errors.Is(err, ErrMergeConflict) }

// LandedAs is how a landing is written down in the ledger and on the story. One
// on an epic branch says it is not on main yet (landedOn).
func (l Landed) LandedAs(target string) string {
	how := "merge commit"
	if l.FastForward {
		how = "fast-forward"
	}
	if l.Version != "" {
		return fmt.Sprintf("landed on %s (%s, %s, version %s)", landedOn(target), how, shortCommit(l.Commit), l.Version)
	}
	return fmt.Sprintf("landed on %s (%s, %s)", landedOn(target), how, shortCommit(l.Commit))
}

// shortCommit is a commit as a person names it, in a sentence.
func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

// Holders is the line written into a rig's merge slot, saying who has it.
func Holders(seat, host, storyID string) string {
	return fmt.Sprintf("%s closing out %s", SeatIdentity(seat, host), storyID)
}

// firstLine is the first line of a message, for somewhere only one line fits.
func firstLine(text string) string {
	if cut := strings.IndexByte(text, '\n'); cut >= 0 {
		return strings.TrimSpace(text[:cut])
	}
	return strings.TrimSpace(text)
}

// mergeWhy is the one line a merge that conflicted says of itself in a story's
// state and ledger: git's lines naming the conflicts and what mw added after
// them (what a generator said when it failed), as a batch says them, and not
// the first line of the error, which is git's command (mw-gq6.1668). The first
// line of an error that is no conflict.
func mergeWhy(err error) string {
	if !Conflicted(err) {
		return firstLine(err.Error())
	}
	return strings.Join(ConflictLines(err.Error()), "; ")
}

// mergeBy merges branch into the landing worktree dir by the rig's rules: by
// MergeRuled when the rig lists generated files, by MergeUnion when it lists
// union files, and by Merge otherwise.
func (n Next) mergeBy(ctx context.Context, dir, branch string, rules domain.MergeRules) (Landed, error) {
	switch {
	case len(rules.Regenerated) > 0:
		return n.Landing.MergeRuled(ctx, dir, branch, rules)
	case len(rules.Union) > 0:
		return n.Landing.MergeUnion(ctx, dir, branch, rules.Union)
	}
	return n.Landing.Merge(ctx, dir, branch)
}
