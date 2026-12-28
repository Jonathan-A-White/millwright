package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// An epic branch (epicbranch.go, docs/epic-branch.md) is kept level with main:
// once a UTC day main is merged into it, the tests the epic's own changes reach
// are run on the result, and it is pushed only when they pass (mw-svhwiaj.12), so
// that a branch open for days does not meet all of main at its end. A conflict or
// a red run pushes nothing and mails the Mayor; the epic's steps go on, and its
// landing story meets what is left. While that story is at work nothing is pushed
// under it: it merges main itself, through the gate (mw-svhwiaj.29). A red run
// that names its tests has them run alone on the merged tree first, and where they
// pass the tests are run again whole, once, and only that run counts
// (mw-gq6.2274).

const (
	// EpicLevelTries is how many times a level merges, tests and pushes: a push
	// refused because a step landed meanwhile is tried once more from the new tip.
	EpicLevelTries = 2

	// EpicLevelJobName is the name of the follower's job that levels the epic
	// branches: its events' actor is epic-level@<host>.
	EpicLevelJobName = "epic-level"

	// EpicLevelEvery is how often the job looks at the rigs' origins for a branch
	// that is due.
	EpicLevelEvery = time.Hour
)

// EpicBranches is the port a rig's branches are read through, at its origin as it
// is now: the name of its main branch, and every branch that begins epic/.
type EpicBranches interface {
	EpicBranches(ctx context.Context, rigDir string) (main string, branches []string, err error)
}

// EpicLevelNotes is the part of the tracker's key-value store, which every host
// shares, that remembers the last day a branch was levelled.
type EpicLevelNotes interface {
	Note(ctx context.Context, key string) (string, error)
	SetNote(ctx context.Context, key, value string) error
}

// How a level of an epic branch ended.
const (
	EpicLevelled      = "levelled"
	EpicLevelAlready  = "already level"
	EpicLevelClosed   = "epic closed"
	EpicLevelConflict = "conflict"
	EpicLevelRed      = "red"
	EpicLevelLanding  = "landing story at work"
)

// EpicLevelDay is what is kept of the last level of a branch: its UTC day
// (YYYY-MM-DD), how it ended, and whether the Mayor was mailed of the branch that
// day. A level that ended without a verdict (a host too busy, a fetch that failed,
// a branch left to its landing story) is not kept, so that it is tried again.
type EpicLevelDay struct {
	Day     string `json:"day"`
	Outcome string `json:"outcome"`
	Mailed  bool   `json:"mailed,omitempty"`
}

// EpicLevelKey is the tracker note an epic branch's EpicLevelDay is kept under.
func EpicLevelKey(rig, epic string) string { return "epic-level." + rig + "." + epic }

// readEpicLevelDay is the kept day of a branch, the zero one when none is.
func readEpicLevelDay(ctx context.Context, notes EpicLevelNotes, rig, epic string) (EpicLevelDay, error) {
	said, err := notes.Note(ctx, EpicLevelKey(rig, epic))
	if err != nil {
		return EpicLevelDay{}, fmt.Errorf("reading when epic/%s of %s was last levelled: %w", epic, rig, err)
	}
	var day EpicLevelDay
	if json.Unmarshal([]byte(said), &day) != nil {
		return EpicLevelDay{}, nil // nothing kept, or nothing that can be read: it is due
	}
	return day, nil
}

func utcDay(at time.Time) string { return at.UTC().Format(time.DateOnly) }

// EpicLevel merges main into an epic branch: `mw epic level <epic id>`. It lands as
// mw next lands: Next gives it the worktrees, the rig's merge rules, the
// related-tests line, the host's gate lock and calm rule, the slots and the mailbox.
type EpicLevel struct {
	Next     Next
	Branches EpicBranches
	Notes    EpicLevelNotes
}

// EpicLevelReport is what became of one epic branch.
type EpicLevelReport struct {
	Epic, Title string
	Rig, Branch string
	Outcome     string
	// Main is the rig's main branch, MainAt the commit of it that was merged, and
	// Behind how many commits of it the branch lacked.
	Main, MainAt string
	Behind       int
	// Commit is what was pushed to the branch; empty when nothing was.
	Commit string
	// LandingStory is the epic's landing story the branch was left to.
	LandingStory string
	// Command is the line that was run on the merged result; empty when none was.
	Command string
	// Files are what the merge conflicted in, Failing the tests that failed and
	// Tail the last lines of what they printed.
	Files   []string
	Failing string
	Tail    string
	// FailedAlone are the failing tests of a red that stands which failed when run
	// alone on the merged tree too, and PassedAlone those that passed there before
	// the tests run again whole failed. PassedBeside are those that passed alone
	// there while others did not, and so are not named as failing.
	FailedAlone  []string
	PassedAlone  []string
	PassedBeside []string
	Notes        []string
}

// beside is the tests of a red level that passed alone on the merged tree beside
// others, as its words tell them.
func (r EpicLevelReport) beside() redShown {
	return redShown{passed: r.PassedBeside, tree: (&failedTree{merged: true}).name()}
}

// NotLevel says whether main could not be brought in: a conflict or a red run.
func (r EpicLevelReport) NotLevel() bool {
	return r.Outcome == EpicLevelConflict || r.Outcome == EpicLevelRed
}

// behind is how many commits of main the branch lacked, in words.
func (r EpicLevelReport) behind() string {
	return fmt.Sprintf("%d %s", r.Behind, plural(r.Behind, "commit", "commits"))
}

// said is how the level ended, in one sentence with no full stop.
func (r EpicLevelReport) said() string {
	of := r.Branch + " of " + r.Rig
	at := shortCommit(r.MainAt)
	switch r.Outcome {
	case EpicLevelClosed:
		return fmt.Sprintf("%s was left alone: its epic is closed", of)
	case EpicLevelAlready:
		return fmt.Sprintf("%s was left alone: it already holds %s", of, r.Main)
	case EpicLevelLanding:
		return fmt.Sprintf("%s was left alone: %s, which puts it on %s, is at work and merges %s itself", of, r.LandingStory, r.Main, r.Main)
	case EpicLevelConflict:
		return fmt.Sprintf("%s (%s, %s the branch lacks) does not merge into %s, so nothing was pushed", r.Main, at, r.behind(), of)
	case EpicLevelRed:
		return fmt.Sprintf("the tests fail on %s with %s of %s (%s) merged in, so nothing was pushed", of, r.behind(), r.Main, at)
	}
	tested := "with nothing of its own to test"
	if r.Command != "" {
		tested = "tested by `" + r.Command + "`"
	}
	return fmt.Sprintf("%s has %s of %s (%s) merged in, %s, and was pushed at %s", of, r.behind(), r.Main, at, tested, shortCommit(r.Commit))
}

func (r EpicLevelReport) String() string {
	lines := []string{"level   " + r.said()}
	if len(r.Files) > 0 {
		lines = append(lines, "  files   "+strings.Join(r.Files, ", "))
	}
	if r.Outcome == EpicLevelRed {
		lines = append(lines, "  tests   "+r.Command+": "+r.Failing)
		for _, line := range r.beside().lines() {
			lines = append(lines, "  tests   "+line)
		}
		lines = append(lines, r.Tail)
	}
	for _, note := range r.Notes {
		lines = append(lines, "  note    "+note)
	}
	return strings.Join(lines, "\n") + "\n"
}

// Run levels epic's branch in every rig of the host whose origin has it, or in
// only, when it names one. A branch that could not be brought level because of a
// conflict or a red run is in the report, not an error; an error is a level that
// came to no verdict.
func (l EpicLevel) Run(ctx context.Context, epic, only string) ([]EpicLevelReport, error) {
	branch := domain.EpicBranchPrefix + epic
	if !domain.IsEpicBranch(branch) {
		return nil, fmt.Errorf("%q is no epic's id, so it has no epic branch", epic)
	}
	rigs := []string{only}
	if only == "" {
		rigs = sortedKeys(l.Next.Rigs)
	} else if l.Next.Rigs[only] == "" {
		return nil, fmt.Errorf("%s has no rig %q checked out", l.Next.Host, only)
	}
	shown, err := l.Next.Tracker.ShowBeads(ctx, []string{epic})
	if err != nil {
		return nil, fmt.Errorf("reading the epic %s: %w", epic, err)
	}
	if len(shown) == 0 {
		return nil, fmt.Errorf("the tracker has no epic %s", epic)
	}
	var reports []EpicLevelReport
	var problems []error
	for _, rig := range rigs {
		main, branches, err := l.Branches.EpicBranches(ctx, l.Next.Rigs[rig])
		if err != nil {
			problems = append(problems, fmt.Errorf("reading the epic branches of %s: %w", rig, err))
			continue
		}
		if !slices.Contains(branches, branch) {
			continue
		}
		report, err := l.level(ctx, rig, main, branch, shown[0])
		if err != nil {
			problems = append(problems, fmt.Errorf("levelling %s of %s: %w", branch, rig, err))
			continue
		}
		reports = append(reports, report)
	}
	if len(reports) == 0 && len(problems) == 0 {
		return nil, fmt.Errorf("no %s at the origin of %s", branch, strings.Join(rigs, ", "))
	}
	return reports, errors.Join(problems...)
}

// level is one branch of one rig brought level, and what is kept and mailed of it.
func (l EpicLevel) level(ctx context.Context, rig, main, branch string, epic StoryDetail) (EpicLevelReport, error) {
	n := l.Next
	r := EpicLevelReport{Epic: epic.Story.ID, Title: epic.Story.Title, Rig: rig, Branch: branch, Main: main}
	if epic.Status == StatusClosed {
		r.Outcome = EpicLevelClosed
		return r, nil
	}
	day := utcDay(n.now())
	nr := &NextReport{}
	// The level as the gate takes a close-out: the branch it lands is main and its
	// target the epic branch, whose own slots it therefore takes. It stands in the
	// queue for the gate lock by its epic's priority.
	c := &closeOut{
		id: "the level of " + branch, keepsIn: epic.Story.ID, detail: StoryDetail{Priority: epic.Priority},
		path: domain.Path{Rig: rig, Branch: branch}, rigDir: n.Rigs[rig],
		branch: StartPoint(n.remote(), main), target: branch, began: n.now(), own: []ownCheck{},
	}
	if err := n.fetchRetrying(ctx, nr, c.rigDir); err != nil {
		return r, fmt.Errorf("the rig could not be brought up to date with %s: %w", n.remote(), err)
	}
	var err error
	for try := 1; ; try++ {
		if r.Behind, err = n.Landing.Ahead(ctx, c.rigDir, c.branch, StartPoint(n.remote(), branch)); err != nil {
			return r, fmt.Errorf("counting the commits of %s it lacks: %w", main, err)
		}
		if r.Behind == 0 {
			r.Outcome, r.Notes = EpicLevelAlready, nr.Notes
			return r, nil
		}
		if err = l.once(ctx, c, nr, &r); err == nil {
			break
		}
		if !Rejected(err) {
			return r, err
		}
		if try == EpicLevelTries {
			return r, fmt.Errorf("a step landed on it during each of %d tries, so nothing of this was pushed: %w", try, err)
		}
		nr.Notes = append(nr.Notes, fmt.Sprintf("a step landed on %s while main was merged and tested, so it is done once more from the new tip", branch))
	}
	r.Notes = nr.Notes
	if r.Outcome == EpicLevelAlready || r.Outcome == EpicLevelLanding {
		return r, nil
	}
	return r, l.keep(ctx, r, day)
}

// once is one try: main merged into the branch as the origin has both now, the
// tests run on the result, and a push. The host's gate lock is waited for first
// (mw-gq6.872), and given back before the branch's merge slot is asked for: a step
// takes the slot and then the lock (gateslotlock.go), and the two orders at once
// would stop both. The slot is held for the push alone, so no step waits on these
// tests; one that lands meanwhile makes the push refused, and never forced. The
// epic's landing story is looked for before the lock is asked for, and again before
// the push, since it may be claimed while the level waits or tests.
func (l EpicLevel) once(ctx context.Context, c *closeOut, nr *NextReport, r *EpicLevelReport) error {
	n := l.Next
	if left, err := l.leftToLanding(ctx, r); left || err != nil {
		return err
	}
	what := fmt.Sprintf("the tests on %s with %s merged in", c.target, r.Main)
	lock, err := n.takeTheGateLock(ctx, c, nr, what)
	if err != nil {
		return err
	}
	unlock := sync.OnceFunc(n.holdingWhole(c, nr, lock))
	defer unlock()

	if err := n.fetchRetrying(ctx, nr, c.rigDir); err != nil {
		return fmt.Errorf("the rig could not be brought up to date with %s: %w", n.remote(), err)
	}
	rules, err := l.mergeRules(ctx, r.Rig)
	if err != nil {
		return err
	}
	base := StartPoint(n.remote(), c.target)
	if r.MainAt, err = n.Landing.RefHead(ctx, c.rigDir, c.branch); err != nil {
		return fmt.Errorf("%s could not be read: %w", c.branch, err)
	}
	// Counted again after the wait for the lock: a step may have brought main in.
	if r.Behind, err = n.Landing.Ahead(ctx, c.rigDir, c.branch, base); err != nil {
		return fmt.Errorf("counting the commits of %s it lacks: %w", r.Main, err)
	}
	if r.Behind == 0 {
		r.Outcome = EpicLevelAlready
		return nil
	}
	dir, err := n.Landing.OpenLanding(ctx, c.rigDir, base)
	if err != nil {
		return fmt.Errorf("a landing of it could not be opened: %w", err)
	}
	defer func() {
		// The worktree is taken away though the caller gave up meanwhile.
		if err := n.Landing.CloseLanding(context.WithoutCancel(ctx), c.rigDir, dir); err != nil {
			nr.Notes = append(nr.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, err))
		}
	}()

	landed, err := n.mergeBy(ctx, dir, c.branch, rules)
	if Conflicted(err) {
		r.Outcome, r.Files = EpicLevelConflict, ConflictFiles(err)
		if len(r.Files) == 0 {
			r.Files = ConflictLines(err.Error())
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s could not be merged into it: %w", c.branch, err)
	}
	// A branch that only moved forward onto main holds nothing of the epic's yet,
	// and is main itself: there is nothing to test.
	if !landed.FastForward {
		// The commit of main that was merged, as the merge itself has it: another
		// process of the host may have fetched a newer one since it was read above.
		if r.MainAt, err = n.Landing.RefHead(ctx, dir, "HEAD^2"); err != nil {
			return fmt.Errorf("the merged commit of %s could not be read: %w", r.Main, err)
		}
		if err := l.tested(ctx, c, nr, r, dir, what); err != nil || r.Outcome == EpicLevelRed {
			return err
		}
	}
	unlock()
	if left, err := l.leftToLanding(ctx, r); left || err != nil {
		return err
	}
	if err := l.push(ctx, c, nr, dir); err != nil {
		return err
	}
	r.Outcome, r.Commit = EpicLevelled, landed.Commit
	return nil
}

// leftToLanding says whether the branch is its landing story's to bring level: an
// open story of the epic that puts it on main (domain.IsEpicLanding) is claimed, as
// one closing out still is, or is queued for a batch. r then says so.
func (l EpicLevel) leftToLanding(ctx context.Context, r *EpicLevelReport) (bool, error) {
	epic, err := l.Next.Tracker.ShowEpicUnfinished(ctx, r.Epic)
	if err != nil {
		return false, fmt.Errorf("looking for the story that puts it on %s: %w", r.Main, err)
	}
	for _, story := range epic.Stories {
		if !domain.IsEpicLanding(story.Labels, story.Merged().Branch) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(story.Status), StatusInProgress) || QueuedForBatch(story) {
			r.Outcome, r.LandingStory = EpicLevelLanding, story.Story.ID
			return true, nil
		}
	}
	return false, nil
}

// mergeRules is how a landing of the rig settles a conflict in the files it lists.
func (l EpicLevel) mergeRules(ctx context.Context, rig string) (domain.MergeRules, error) {
	if l.Next.Rules == nil {
		return domain.MergeRules{}, nil
	}
	rules, _, err := l.Next.landingRequirements(ctx, rig)
	if err != nil {
		return domain.MergeRules{}, fmt.Errorf("reading the merge rules of %s: %w", rig, err)
	}
	return rules.MergeRules(), nil
}

// tested runs the rig's related-tests line in dir, given the files that differ from
// the main that was merged, which are the epic's own; its whole tests when it has no
// line. A red run is judged by its failing tests run alone first
// (runAgainIfAlonePasses). An error is a run that says nothing of the branch.
func (l EpicLevel) tested(ctx context.Context, c *closeOut, nr *NextReport, r *EpicLevelReport, dir, what string) error {
	r.FailedAlone, r.PassedAlone, r.PassedBeside = nil, nil, nil // of an earlier try's run
	ran := c.gate.seconds
	gate := l.Next.gateOnACalmHost(ctx, c, nr, dir, what, RelatedSpan{Base: r.MainAt})
	if gate.Err == nil && !gate.Checked.NotRun && !gate.Checked.Passed {
		took := time.Duration((c.gate.seconds - ran) * float64(time.Second))
		gate = l.runAgainIfAlonePasses(ctx, c, nr, r, dir, what, gate, took)
	}
	var tails []string
	for _, run := range runsOf(gate.Err) {
		tails = append(tails, run.Tail(CheckLines))
	}
	switch checked := gate.Checked; {
	case len(tails) > 0:
		return fmt.Errorf("%s gave no verdict: %w: %s", what, gate.Err, strings.Join(tails, "\n"))
	case gate.Err != nil:
		return fmt.Errorf("%s could not be run: %w", what, gate.Err)
	case checked.NotRun:
		return fmt.Errorf("%s did not start: `%s`: %s", what, checked.Command, checked.Tail(CheckLines))
	case checked.Passed:
		r.Command = checked.Command
	default:
		r.Outcome, r.Command, r.Tail = EpicLevelRed, checked.Command, checked.Tail(CheckLines)
		if r.Failing = r.beside().short(checked.Output); r.Failing == "" {
			r.Failing = "its output names no test"
		}
	}
	return nil
}

// runAgainIfAlonePasses is the rule of mainredmerged.go for a level's red run,
// failed, which took took (mw-gq6.2274): its failing tests are run alone on the
// merged tree in dir, and where they pass there the tests are run again whole,
// after the wait for a calm host, and that run is returned. Otherwise failed is,
// a note saying why. Main alone is not asked: the level judges the merged tree,
// and a red that main shares is still not to be pushed. It is done once at most
// for each level, under the gate lock the caller holds.
func (l EpicLevel) runAgainIfAlonePasses(ctx context.Context, c *closeOut, nr *NextReport, r *EpicLevelReport, dir, what string, failed gated, took time.Duration) gated {
	n := l.Next
	if n.NamedChecks == nil {
		return failed
	}
	tree := &failedTree{worktree: dir, merged: true}
	if c.alone.tree != nil {
		nr.Notes = append(nr.Notes, "the failing tests of this level were run alone once already, so this failure counts at once")
		return failed
	}
	tests := TestNamesOf(failed.Checked.Output)
	if len(tests) == 0 {
		nr.Notes = append(nr.Notes, fmt.Sprintf("the related tests named no failing test, so none was run alone on %s", tree.name()))
		return failed
	}
	c.alone.tree = tree
	busy := c.gate.at
	if passed, _ := n.passesOnTheFailedTree(ctx, c, nr, tree, tests, n.runNamedBounded(ctx, r.Rig)); !passed {
		r.FailedAlone, r.PassedBeside = c.alone.failed, c.alone.shown
		return failed
	}
	names := strings.Join(tests, ", ")
	nr.Notes = append(nr.Notes, fmt.Sprintf("%s passes alone on %s: no verdict on %s, so the tests are run again whole", names, tree.name(), c.id))
	n.nameBugsThatWait(ctx, c, nr, tests)
	ran := c.gate.seconds
	again, before := n.gateRunAgain(ctx, c, nr, dir, what, RelatedSpan{Base: r.MainAt}, busy, failed.Checked, nil)
	switch {
	case again.Err != nil || again.Checked.NotRun:
	case again.Checked.Passed:
		nr.Notes = append(nr.Notes, passedThenNoVerdict(c.id, names, what, "passed alone on "+tree.name(), busy, before, took,
			time.Duration((c.gate.seconds-ran)*float64(time.Second))))
	default:
		r.PassedAlone = tests
		nr.Notes = append(nr.Notes, failedThoughPassedAlone(names, tree.name(), what))
	}
	return again
}

// push pushes the merged result to the epic branch under the branch's own merge
// slot, on this host and across hosts.
func (l EpicLevel) push(ctx context.Context, c *closeOut, nr *NextReport, dir string) error {
	n := l.Next
	holding, err := slotOn(n.Slot, c.target).Take(ctx, c.rigDir, Holders(n.Seat, n.Host, c.id))
	if err != nil {
		return fmt.Errorf("the merge slot of %s could not be taken: %w", c.slotName(), err)
	}
	n.takeCrossSlot(ctx, c, nr)
	pushed := n.pushRetrying(ctx, nr, dir, c.target)
	after := context.WithoutCancel(ctx)
	nr.Notes = append(nr.Notes, c.cross.Release(after)...)
	c.cross = nil
	if err := holding.Release(after); err != nil {
		nr.Notes = append(nr.Notes, fmt.Sprintf("the merge slot of %s could not be given back: %v", c.slotName(), err))
	}
	return pushed
}

// keep mails the Mayor of a branch main could not be merged into, once a UTC day
// however often it is tried, and then keeps the day's level.
func (l EpicLevel) keep(ctx context.Context, r EpicLevelReport, day string) error {
	last, err := readEpicLevelDay(ctx, l.Notes, r.Rig, r.Epic)
	if err != nil {
		return err
	}
	kept := EpicLevelDay{Day: day, Outcome: r.Outcome, Mailed: last.Day == day && last.Mailed}
	if r.NotLevel() && !kept.Mailed {
		if _, err := l.Next.Mailbox.Send(ctx, l.mail(r)); err != nil {
			return fmt.Errorf("mailing the Mayor that %s: %w", r.said(), err)
		}
		kept.Mailed = true
	}
	said, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if err := l.Notes.SetNote(ctx, EpicLevelKey(r.Rig, r.Epic), string(said)); err != nil {
		return fmt.Errorf("keeping that %s: %w", r.said(), err)
	}
	return nil
}

func (l EpicLevel) mail(r EpicLevelReport) NewMessage {
	found := "Conflicted files: " + strings.Join(r.Files, ", ")
	if r.Outcome == EpicLevelRed {
		found = fmt.Sprintf("`%s`, on the files the epic changed: %s\n\n%s", r.Command, r.Failing, fenced(r.Tail))
		for _, line := range r.beside().lines() {
			found += "\n\n" + line
		}
		switch {
		case len(r.FailedAlone) > 0:
			found += fmt.Sprintf("\n\n%s failed when run alone on the merged tree too.", strings.Join(r.FailedAlone, ", "))
		case len(r.PassedAlone) > 0:
			found += fmt.Sprintf("\n\n%s passed alone on the merged tree, and the tests failed again when run again whole.", strings.Join(r.PassedAlone, ", "))
		}
	}
	return NewMessage{
		From:    SeatIdentity(MwSeat, l.Next.Host),
		To:      MayorMailbox,
		Subject: fmt.Sprintf("Epic branch not level with %s: %s of %s (%s)", r.Main, r.Branch, r.Rig, r.Outcome),
		Body: fmt.Sprintf("%s.\n\n%s\n\nThe steps of %s (%s) go on as they were. The epic's landing story meets this, unless a story on %s settles it first. mw tries again tomorrow (UTC); to try now: mw epic level %s --rig %s",
			upperFirst(r.said()), found, r.Epic, r.Title, r.Branch, r.Epic, r.Rig),
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// EpicLevels is the follower's job that, on the home, levels each epic branch once a
// UTC day: every EpicLevelEvery it reads the branches at each rig's origin, and one
// whose epic is open and that has had no level today is levelled. One that already
// holds main costs a look and is looked at again, so a branch is levelled at the
// first look of the day that finds it behind.
type EpicLevels struct {
	// On is the config's key for the job, read on every pass; false does nothing.
	On       func() (bool, error)
	Rigs     func() (map[string]string, error)
	Branches EpicBranches
	Tracker  interface {
		ShowBeads(ctx context.Context, ids []string) ([]StoryDetail, error)
	}
	Notes EpicLevelNotes
	Home  func(ctx context.Context) (bool, error)
	// Level runs the level of one branch, apart from the follower, and waits for it:
	// mw epic level <epic> --rig <rig>. It fails for a branch left behind, too.
	Level func(ctx context.Context, rig, epic string) error
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu   sync.Mutex
	next time.Time
}

func (j *EpicLevels) now() time.Time {
	if j.Now != nil {
		return j.Now().UTC()
	}
	//mw:realclock the default of the injected Now, used where none is set
	return time.Now().UTC()
}

// Job is the follower's job: no event springs it, every pass asks whether a look is due.
func (j *EpicLevels) Job() SpringJob {
	return SpringJob{
		Name:        EpicLevelJobName,
		About:       "hourly on the home: main is merged into each open epic branch behind it, once a UTC day",
		TellFailure: true,
		ProbeFirst:  true,
		Probe: func(ctx context.Context) (string, bool) {
			due, _ := j.due(ctx)
			return "a look for epic branches behind main", due
		},
		Run: j.run,
	}
}

func (j *EpicLevels) due(ctx context.Context) (bool, error) {
	j.mu.Lock()
	early := j.now().Before(j.next)
	j.mu.Unlock()
	if early {
		return false, nil
	}
	if on, err := j.On(); err != nil || !on {
		return false, err
	}
	// Home last, for it reads a file in the vault.
	return j.Home(ctx)
}

func (j *EpicLevels) run(ctx context.Context) error {
	due, err := j.due(ctx)
	if err != nil {
		return err
	}
	if !due {
		return SkippedPass("no epic branch was looked at: the last look was under an hour ago, [events] epic_level is false, or this host is not the home")
	}
	j.mu.Lock()
	j.next = j.now().Add(EpicLevelEvery)
	j.mu.Unlock()

	rigs, err := j.Rigs()
	if err != nil {
		return err
	}
	var problems []error
	var unread []string
	levelled := 0
	for _, rig := range sortedKeys(rigs) {
		_, branches, err := j.Branches.EpicBranches(ctx, rigs[rig])
		if err != nil {
			// The network's fault more often than the rig's, and asked again at the
			// next look: said in the job's event, and no mail.
			unread = append(unread, fmt.Sprintf("%s (%s)", rig, firstLine(err.Error())))
			continue
		}
		ran, err := j.levelRig(ctx, rig, branches)
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		levelled += ran
		problems = append(problems, err)
	}
	if err := errors.Join(problems...); err != nil {
		return err
	}
	if len(unread) > 0 {
		return SkippedPass("looked again in an hour, the origin could not be read: " + strings.Join(unread, "; "))
	}
	if levelled == 0 {
		return SkippedPass("no open epic branch waits for its level of the day")
	}
	return nil
}

// levelRig levels each of a rig's epic branches that is due today, and says how many
// levels it ran.
func (j *EpicLevels) levelRig(ctx context.Context, rig string, branches []string) (ran int, err error) {
	var epics []string
	for _, branch := range branches {
		if domain.IsEpicBranch(branch) {
			epics = append(epics, strings.TrimPrefix(branch, domain.EpicBranchPrefix))
		}
	}
	if len(epics) == 0 {
		return 0, nil
	}
	shown, err := j.Tracker.ShowBeads(ctx, epics)
	if err != nil {
		return 0, fmt.Errorf("reading the epics of the branches of %s: %w", rig, err)
	}
	var problems []error
	for _, epic := range shown {
		id := epic.Story.ID
		if epic.Status == StatusClosed {
			continue
		}
		now := j.now()
		last, err := readEpicLevelDay(ctx, j.Notes, rig, id)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if last.Day == utcDay(now) {
			continue
		}
		ran++
		// A level begun yesterday that no follower was told of is not today's.
		err = j.Level(WithRunNotBefore(ctx, now.Truncate(24*time.Hour)), rig, id)
		if ctx.Err() != nil {
			return ran, err
		}
		if err == nil {
			continue
		}
		// A conflict or a red run is the day's level, and the Mayor has its mail.
		if last, readErr := readEpicLevelDay(ctx, j.Notes, rig, id); readErr == nil && last.Day >= utcDay(now) {
			continue
		}
		problems = append(problems, err)
	}
	return ran, errors.Join(problems...)
}
