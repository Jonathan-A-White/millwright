package application

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A test that is only slow under load fails in the whole suite of a busy host
// and passes when it is run alone on a calm one (mw-gq6.2209): main alone
// passing it says nothing of the story until it has been run alone on the tree
// that failed too, the merged result or the story's own worktree (mw-gq6.2231).
// When it passes there as well, the failure is no verdict on the story, and the
// gate is run again whole, once. A batch's red gate is judged the same way, its
// tree being the batch's own landing worktree (mw-gq6.2232), before a story is
// left out or a fixer is started for it, and so are the gates of the batch made
// again without a story and of the batch its fixer left, before a fixer is
// started or the batch is held (judgedGateOnTheBatch, mw-gq6.2258), and so is
// the gate on what a fixer merged after the batch's push, before its merges are
// thrown away (fixAfterPush, mw-gq6.2273): each of those trees is run again once
// at most. A story's changed specs are judged the same way too, main not being
// asked first (specsRunAgainIfAlonePasses, mw-gq6.2244).

// mergedAloneRun, treeAloneRun and batchAloneRun name the run of the failing
// tests on the tree that failed, alone, in the waits for a calm host and the
// notes that come of them.
const (
	mergedAloneRun = "the run of the failing tests on the merged tree alone"
	treeAloneRun   = "the run of the failing tests on the story's tree alone"
	batchAloneRun  = "the run of the failing tests on the batch alone"
)

// onMergedIn is the gate on the target merged into the branch in a throwaway
// landing worktree, as what it says names it (batchRunOnTheMerge).
const onMergedIn = "the rig's tests with the target merged in"

// failedTree is the tree whose gate failed, told so that the failing tests can be
// run on it alone: the story's worktree or the batch's landing worktree as it is,
// or a merged result, which is made again from the commit of the target the merge
// started from.
type failedTree struct {
	// worktree is the worktree the gate ran in, when it is still there: a story's
	// own, or a batch's landing; else empty.
	worktree string
	batch    bool
	// merged says the worktree holds a merged result, not a story's own branch:
	// the landing worktree the changed specs have just failed in.
	merged bool
	base   string
	merge  func(ctx context.Context, report *NextReport, dir string) error
}

// name is the tree as the labels and notes say it.
func (t *failedTree) name() string {
	if t.batch {
		return "the batch"
	}
	if t.worktree != "" && !t.merged {
		return "the story's tree"
	}
	return "the merged tree"
}

// aloneRun is the run of the failing tests on the tree alone, as it is named.
func (t *failedTree) aloneRun() string {
	if t.batch {
		return batchAloneRun
	}
	if t.worktree != "" && !t.merged {
		return treeAloneRun
	}
	return mergedAloneRun
}

// label is the label of a failing test that passes alone on main and on the tree.
func (t *failedTree) label() string { return "passes alone on main and on " + t.name() }

// aloneLabel is the label of a test main does not fail, among others it does,
// that passes alone on the tree.
func (t *failedTree) aloneLabel() string { return "passes alone on " + t.name() }

// newLabel is the label of a test the branch added that passes alone on the tree:
// it says nothing of a run on main, which has no such test (mw-gq6.2233).
func (t *failedTree) newLabel() string { return NotOnMain + ", " + t.aloneLabel() }

// onFailedTree runs use on the tree t: the worktree as it is, or the merged
// result made again in a throwaway landing worktree, taken away after. Its error
// says why the tree could not be made, and use was not run.
func (n Next) onFailedTree(ctx context.Context, c *closeOut, report *NextReport, t *failedTree, use func(dir string)) error {
	if t.worktree != "" {
		use(t.worktree)
		return nil
	}
	dir, err := n.Landing.OpenLanding(ctx, c.rigDir, t.base)
	if err != nil {
		return fmt.Errorf("a worktree for it could not be opened: %s", firstLine(err.Error()))
	}
	defer func() {
		if closeErr := n.Landing.CloseLanding(ctx, c.rigDir, dir); closeErr != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the landing worktree %s could not be taken away: %v", dir, closeErr))
		}
	}()
	if err := t.merge(ctx, report, dir); err != nil {
		return fmt.Errorf("the branch could not be merged again: %s", firstLine(err.Error()))
	}
	use(dir)
	return nil
}

// aloneOnTheTree is what a close-out knows of its failing tests run alone on the
// tree that failed. tree is nil but for a story's own gate and a batch's, so that
// the changed specs of a story make no such run.
type aloneOnTheTree struct {
	tree *failedTree
	// passed are the tests that passed alone on the tree, and on main those of
	// them main has; added are those of them the branch added.
	passed, added []string
	// shown are the tests the run on the tree showed to pass, whether or not it
	// failed others: passed is set only when the gate is to be run again.
	shown []string
	// failed are the tests a run on the tree showed to fail there too.
	failed []string
	// mainFails are the failing tests of the gate that the run on main alone
	// failed too.
	mainFails []string
	// failedAgain says the gate run again whole failed too.
	failedAgain bool
	// noneMains are the tests of a gate, all it failed, that passed alone on the
	// tree while main's run failed other tests only (mainFailsNoneOfThem). Only a
	// batch's gate is run again for them (gateAgainOnTheBatch, mw-gq6.2344): a
	// story's keeps its send-back and no second run, so they are not passed.
	noneMains []string
	// besideMain is why the send-back is kept after main's run failed: of a story
	// that could not be held on main's red though only some of its failing tests
	// are main's (mainRedBeside), and of one none of whose failing tests are
	// (mainFailsNoneOfThem).
	besideMain string
}

// redShown is what the runs alone leave no evidence against the story. Where the
// gate was run again whole (passed), a second red keeps its own words, which
// name what passed alone and then failed in both runs: nothing is left out.
func (a aloneOnTheTree) redShown() redShown {
	if len(a.passed) > 0 {
		return redShown{}
	}
	shown := redShown{mainFails: a.mainFails}
	if a.tree != nil {
		shown.passed, shown.tree = a.shown, a.tree.name()
	}
	return shown
}

// mainFailsNoneOfThem keeps that main's run failed other tests only, and that
// tests, all the gate failed, passed alone on the tree (mw-gq6.2295): none is
// told to be the story's, and none is main's to hold it on.
func (a *aloneOnTheTree) mainFailsNoneOfThem(tests []string) {
	a.noneMains = tests
	a.besideMain = fmt.Sprintf("%s passed alone on %s and main alone fails none of them, so the failure is not told to be this story's and its send-back is kept",
		strings.Join(tests, ", "), a.tree.name())
}

// mainRedBeside keeps what red says of a story that could not be held on it, when
// only some of its failing tests are main's: see keepsTheSendBack.
func (a *aloneOnTheTree) mainRedBeside(red *MainRed) {
	if len(red.Others) > 0 {
		a.besideMain = fmt.Sprintf("%s fails on main alone too and %s passed alone on %s, so the failure is not told to be this story's and its send-back is kept",
			red.tests(), strings.Join(red.Others, ", "), red.OthersPassedOn)
	}
}

// keepsTheSendBack is why a story whose failing tests are not told to be its own
// is not sent back for them: they passed alone and the gate then failed again,
// main fails some and the rest passed alone (mw-gq6.2256), or main fails others
// only and they all passed alone (mw-gq6.2295). Empty otherwise.
func (a aloneOnTheTree) keepsTheSendBack() string {
	if a.besideMain != "" {
		return a.besideMain
	}
	if !a.failedAgain {
		return ""
	}
	return fmt.Sprintf("%s passed alone on %s, so the failure is not told to be this story's and its send-back is kept", strings.Join(a.passed, ", "), a.tree.name())
}

// passedAlone says where the passed tests passed alone, claiming nothing of main
// for a test it does not have.
func (a aloneOnTheTree) passedAlone() string {
	tree := a.tree.name()
	var held []string
	for _, test := range a.passed {
		if !slices.Contains(a.added, test) {
			held = append(held, test)
		}
	}
	switch {
	case len(a.added) == 0:
		return "passed alone on main and passed alone on " + tree
	case len(held) == 0:
		return "new on the branch, passed alone on " + tree
	}
	return fmt.Sprintf("passed alone on %s (main passes %s alone, and the branch added %s)", tree, strings.Join(held, ", "), strings.Join(a.added, ", "))
}

// passedThenNoVerdict is the note of a gate that passed when run again whole, its
// failing tests having passed alone (alone says where).
func passedThenNoVerdict(id, tests, what, alone string, busy, before LoadReading, took, again time.Duration) string {
	return fmt.Sprintf("%s failed %s %s after %s, %s, and %s passed when run again whole %s in %s: the failure was the host's load, not %s's",
		tests, what, atLoad(busy), gateWaited(took), alone, what, atLoad(before), gateWaited(again), id)
}

// failedThoughPassedAlone says of a gate that failed again that its failing tests
// passed alone on the tree.
func failedThoughPassedAlone(tests, tree, what string) string {
	return fmt.Sprintf("%s passed alone on %s, and %s failed again when run again whole", tests, tree, what)
}

// mergeInSlot takes the rig's merge slot, on this host and across hosts, makes
// the landing and gives both back, with the gate lock the gate on the merged
// result kept. A slot that could not be taken is an error of ReasonMergeSlot.
//
// Only one close-out at a time may touch a rig's target branch: this host's own
// slot keeps this host's out, and inside it the rig's slot across hosts keeps the
// other host's (mw-gq6.359). The slot across hosts is the wider, so it is taken
// last and given back first: a close-out waiting in line on this host never keeps
// the other host waiting too (mw-gq6.421), nor does one whose gate on the merged
// result waits for this host's gate lock or calm, which gives it back while it
// waits (mw-gq6.422). Whatever race gets past both is settled by the remote
// itself (merge).
func (n Next) mergeInSlot(ctx context.Context, c *closeOut, report *NextReport) (Landed, error) {
	holding, err := slotOn(n.Slot, c.target).Take(byPriority(ctx, c), c.rigDir, Holders(n.Seat, n.Host, c.id))
	if err != nil {
		return Landed{}, failedFor(ReasonMergeSlot, fmt.Errorf("the merge slot of %s could not be taken: %w", c.slotName(), err))
	}
	n.takeCrossSlot(ctx, c, report)
	landed, landErr := n.mergeYielding(ctx, c, report, holding)
	report.Notes = append(report.Notes, c.cross.Release(ctx)...)
	c.cross = nil
	if c.merged.lock != nil {
		n.giveTheGateLockBack(report, c.merged.lock)
		c.merged.asked, c.merged.lock = false, nil
	}
	if err := holding.Release(ctx); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the merge slot of %s could not be given back: %v", c.slotName(), err))
	}
	return landed, landErr
}

// landJudged is mergeInSlot, with a failed gate on the merged result looked at
// before anything is said of whose it is: the failing tests are run alone on main
// (mainAlone), whose red is returned, and where main passes them and the merged
// tree passes them alone too, the landing is made once more, its gate run again
// whole after the wait for a calm host, as a failure read far over the cores is.
func (n Next) landJudged(ctx context.Context, c *closeOut, report *NextReport) (Landed, *MainRed, error) {
	before := c.gate.seconds
	landed, err := n.mergeInSlot(ctx, c, report)
	if err == nil || reasonOf(err) != ReasonMergedTestsFail || ctx.Err() != nil {
		return landed, nil, err
	}
	took := time.Duration((c.gate.seconds - before) * float64(time.Second))
	red := n.mainAlone(ctx, c, report, c.mergedFailed, StartPoint(n.remote(), c.target))
	// A red with the clock stepping, that no run alone speaks for, is made
	// again too (gateclock.go).
	steps, byClock := c.gate.stepped, len(c.alone.passed) == 0 && c.gate.redByClock(c.alone)
	if red != nil || (len(c.alone.passed) == 0 && !byClock) {
		return landed, red, c.alone.redShown().reword(err, c.mergedFailed.Output)
	}
	// The next run is the second of this gate: only its failure counts.
	busy, first := c.gate.at, c.mergedFailed
	c.merged = mergedGate{failed: busy.Cores > 0, busy: busy, first: first}
	c.mergedFailed = Checked{}
	before = c.gate.seconds
	landed, err = n.mergeInSlot(ctx, c, report)
	again := time.Duration((c.gate.seconds - before) * float64(time.Second))
	tests := strings.Join(c.alone.passed, ", ")
	switch {
	case err == nil && byClock:
		report.Notes = append(report.Notes, n.passedAfterSteps(c.id, onMerged, steps, again))
	case err == nil:
		report.Notes = append(report.Notes, passedThenNoVerdict(c.id, tests, onMerged, c.alone.passedAlone(), busy, c.merged.before, took, again))
	case reasonOf(err) == ReasonMergedTestsFail && c.mergedFailed.Command != "":
		if !byClock {
			c.alone.failedAgain = true
			err = failedFor(ReasonMergedTestsFail, fmt.Errorf("%s: %w", failedThoughPassedAlone(tests, c.alone.tree.name(), onMerged), err))
		}
		if steps > 0 {
			err = failedFor(ReasonMergedTestsFail, fmt.Errorf("%s: %w", n.failedAfterSteps(onMerged, steps), err))
		}
	}
	return landed, nil, err
}

// mergedAgain is the merged result of a landing, made again from base by union.
func (n Next) mergedAgain(c *closeOut, base string, union domain.MergeRules) *failedTree {
	return &failedTree{base: base, merge: func(ctx context.Context, _ *NextReport, dir string) error {
		_, err := n.mergeBy(ctx, dir, c.branch, union)
		return err
	}}
}

// trialMergedAgain is the target merged into the branch before the landing
// (batchRunOnTheMerge), made again from base.
func (n Next) trialMergedAgain(c *closeOut, base string) *failedTree {
	return &failedTree{base: base, merge: func(ctx context.Context, report *NextReport, dir string) error {
		_, err := n.mergeForTheTrial(ctx, c, report, dir)
		return err
	}}
}

// rigsSaid is what the rig's own tests said of a story before it lands.
type rigsSaid struct {
	gate gated
	// where is the tree the run that stands was made on.
	where string
	// mergedRun says that run was made with the target merged in, and onward that
	// its failure goes on to the landing's merged result instead of refusing.
	mergedRun, onward bool
	// red is main's red, when main alone fails the failing tests too.
	red *MainRed
	// shown is what the runs alone showed to be no evidence against the story.
	shown redShown
}

// rigsGate runs the rig's tests in the worktree the session left, and, on a rig
// that lands in batches or for a check, once more with the target merged in where
// they fail. A failure that is to refuse the story is looked at first
// (judgedBeforeTheLanding). base is the target the branch is measured against.
func (n Next) rigsGate(ctx context.Context, c *closeOut, report *NextReport, all bool, base string) rigsSaid {
	ran := c.gate.seconds
	said := rigsSaid{gate: n.gate(ctx, c, report, c.worktree, "the rig's tests", RelatedSpan{Base: base}), where: c.worktree}
	failed := func() bool {
		return said.gate.Err == nil && !said.gate.Checked.NotRun && !said.gate.Checked.Passed
	}
	if failed() && (all || c.batch) {
		// A rig that lands in batches has no merge of its own here, and a check
		// only reads, so the target is merged in a throwaway landing worktree
		// and the tests run there once more, before anything is refused
		// (mw-gq6.553).
		worktreeRan := c.gate.seconds
		if merged, dir, ok := n.batchRunOnTheMerge(ctx, c, report, said.gate.Checked, base); ok {
			// A merged run that did not start leaves the worktree's to be told.
			merged = secondStopped(merged, "the rig's tests", said.gate.Checked)
			if merged.Err != nil {
				dir = cmp.Or(dir, c.worktree)
			}
			said.gate, said.where, said.mergedRun, ran = merged, dir, true, worktreeRan
		}
	}
	said.onward = failed() && !all && !c.batch && n.failureGoesOnToTheMerge(ctx, c, report, said.gate.Checked, base)
	if failed() && !said.onward {
		n.judgedBeforeTheLanding(ctx, c, report, &said, base, time.Duration((c.gate.seconds-ran)*float64(time.Second)))
	}
	said.shown = c.alone.redShown()
	c.alone = aloneOnTheTree{} // the look at a merged result of the landing starts afresh
	return said
}

// judgedBeforeTheLanding is landJudged for the gate made before the landing: the
// failing tests are run alone on main (mainAlone), whose red is kept, and where
// main passes them and the tree that failed passes them alone too, the gate is
// run again whole, once, after the wait for a calm host, and only that run counts;
// so it is where the clock was stepping and no run alone speaks (gateclock.go).
// took is how long the failed run was.
func (n Next) judgedBeforeTheLanding(ctx context.Context, c *closeOut, report *NextReport, said *rigsSaid, base string, took time.Duration) {
	if c.alone.tree == nil && !said.mergedRun {
		c.alone.tree = &failedTree{worktree: c.worktree}
	}
	first := said.gate.Checked
	busy := c.gate.at
	said.red = n.mainAlone(ctx, c, report, first, base)
	steps, byClock := c.gate.stepped, len(c.alone.passed) == 0 && c.gate.redByClock(c.alone)
	if said.red != nil || (len(c.alone.passed) == 0 && !byClock) {
		return
	}
	tree, tests := c.alone.tree, strings.Join(c.alone.passed, ", ")
	what := "the rig's tests"
	if said.mergedRun {
		what = onMergedIn
	}
	ran := c.gate.seconds
	again, before, dir := n.gateAgainOnTheTree(ctx, c, report, tree, what, base, busy, first)
	// A lock handed back before the run, or a tree not made again, is told the same.
	again = secondStopped(again, what, first)
	said.gate, said.where = again, dir
	whole := time.Duration((c.gate.seconds - ran) * float64(time.Second))
	switch {
	case again.Err != nil || again.Checked.NotRun:
	case again.Checked.Passed && byClock:
		report.Notes = append(report.Notes, n.passedAfterSteps(c.id, what, steps, whole))
	case again.Checked.Passed:
		report.Notes = append(report.Notes, passedThenNoVerdict(c.id, tests, what, c.alone.passedAlone(), busy, before, took, whole))
	default:
		if !byClock {
			said.gate.Said = failedThoughPassedAlone(tests, tree.name(), what) + "; " + again.Said
		}
		if steps > 0 {
			said.gate.Said = n.failedAfterSteps(what, steps) + "; " + said.gate.Said
		}
	}
}

// gateAgainOnTheTree runs the gate that failed again whole on the tree t, in a
// turn of the host's gate lock of its own, after the wait for a calm host. It
// returns the run, the load it was made at and the directory it was made in.
func (n Next) gateAgainOnTheTree(ctx context.Context, c *closeOut, report *NextReport, t *failedTree, what, base string, busy LoadReading, first Checked) (again gated, before LoadReading, dir string) {
	lock, err := n.takeTheGateLock(ctx, c, report, what)
	if err != nil {
		return gated{Err: err}, before, t.worktree
	}
	defer n.holdingWhole(c, report, lock)()
	if err := n.onFailedTree(ctx, c, report, t, func(on string) {
		dir = on
		again, before = n.gateRunAgain(ctx, c, report, on, what, RelatedSpan{Base: base}, busy, first, lock)
	}); err != nil {
		again = gated{Err: fmt.Errorf("%s could not be run again: %w", what, err)}
	}
	return again, before, dir
}

// mainAlone runs the batch's failing tests on the target branch alone, and
// keeps what it printed with the batch's records, naming it on the report. dir,
// when given, is the batch's landing worktree, where the tests main passes are
// run alone too (mw-gq6.2232).
func (b BatchLand) mainAlone(ctx context.Context, dir, rigDir string, report *BatchReport, nr *NextReport, failed Checked) (*closeOut, *MainRed) {
	bc := b.batchCloseOut(report, rigDir)
	if dir != "" {
		bc.alone.tree = &failedTree{worktree: dir, batch: true}
	}
	red := b.Next.mainAlone(ctx, bc, nr, failed, report.Base)
	report.MainLabels = nr.MainLabels
	report.MainNotChecked = nr.MainNotChecked
	if record := bc.recordPath(bc.mainLog); bc.mainLog != "" && record != "" {
		report.Records = appendNew(report.Records, record)
	}
	return bc, red
}

// judgedGateOnTheBatch is runGate for one tree of a batch, the one in dir, its
// red judged as a story's own gate is: the failing tests are run alone on main
// (mainAlone), then on the tree, and where both pass them the gate is run again
// whole (gateAgainOnTheBatch). Each tree has one call: the first batch, the batch
// made again without a story, the batch its fixer left, and what a fixer merged
// after the push. onMain says the batch is held on main's own red, which only
// holdsOnMain allows; else main's red is a note and the gate stands as it ran.
func (b BatchLand) judgedGateOnTheBatch(ctx context.Context, dir, rigDir string, report *BatchReport, nr *NextReport, holdsOnMain bool) (gate gated, onMain bool) {
	redAt, ran := report.RedAt, report.gate.seconds
	report.passedAlone, report.mainFails = nil, nil
	gate = b.runGate(ctx, dir, rigDir, report, nr)
	if gate.Err != nil || gate.Checked.NotRun || gate.Checked.Passed {
		return gate, false
	}
	took := time.Duration((report.gate.seconds - ran) * float64(time.Second))
	// What an earlier gate's check said of main is not said of this one's tests.
	nr.MainLabels, nr.MainNotChecked = "", ""
	bc, red := b.mainAlone(ctx, dir, rigDir, report, nr, gate.Checked)
	// What the runs alone showed is read by whoever reads this gate's output next.
	report.passedAlone, report.mainFails = bc.alone.shown, bc.alone.mainFails
	// A batch whose failing tests fail on the target branch alone is not the
	// stories' to fix: no fixer is started, and the batch is held on the bead that
	// carries main's red (mw-gq6.645).
	if red != nil && holdsOnMain && b.Next.holdBatchOnMainRed(ctx, bc, nr, red) {
		report.HeldOnMainRed = true
		report.keepMainRed(red)
		report.Held = fmt.Sprintf("main is red: %s, carried by %s; no fixer was started and the stories stay queued", red.tests(), red.Bug)
		if red.Gap != nil {
			report.Held = fmt.Sprintf("host gap: %s: %s; %s passes %s by name; carried by %s; no fixer was started and the stories stay queued", red.Gap.Host, red.Gap.Line, red.Gap.Home, red.tests(), red.Bug)
		}
		return gate, true
	}
	// Failing tests that pass alone on main and on the batch are no verdict yet on
	// any story (mw-gq6.2232).
	return b.gateAgainOnTheBatch(ctx, dir, rigDir, report, nr, bc, gate, took, redAt), false
}

// gateRerun is a batch's gate run again whole: the load the first run failed at
// and what it printed, and, once it has run, the load it was made at.
type gateRerun struct {
	busy, before LoadReading
	first        Checked
}

// gateAgainOnTheBatch is judgedBeforeTheLanding for a batch: where its failing
// tests passed alone on main and on the batch (bc.alone), or all passed alone on
// the batch while main alone failed other tests only (mw-gq6.2344), or the clock
// was stepping and no run alone speaks (gateclock.go), the gate that failed is
// run again whole, once, after the wait for a calm host, and only that run
// counts. Otherwise it returns failed as it was. A run that reaches no
// verdict is the host's: that gate is not kept as red, so BatchReport.RedAt goes
// back to redAt, what it was before the gate, and the first run's log is kept.
// took is how long the failed run was.
func (b BatchLand) gateAgainOnTheBatch(ctx context.Context, dir, rigDir string, report *BatchReport, nr *NextReport, bc *closeOut, failed gated, took time.Duration, redAt time.Time) gated {
	passed, tree, alone := bc.alone.passed, "the batch", ""
	steps, byClock := report.gate.stepped, false
	switch {
	case len(passed) > 0:
		alone = bc.alone.passedAlone()
	case len(bc.alone.noneMains) > 0:
		// Nothing is said of main passing them: its run failed others only.
		passed, tree = bc.alone.noneMains, "the batch (main alone fails none of them)"
		alone = "passed alone on " + tree
	default:
		if byClock = report.gate.redByClock(bc.alone); !byClock {
			return failed
		}
	}
	first, firstLog, ran := report.Gate, report.GateLog, report.gate.seconds
	rerun := &gateRerun{busy: report.gate.at, first: failed.Checked}
	report.ranAgain = true
	again := b.runGate(ctx, dir, rigDir, report, nr, rerun)
	tests := strings.Join(passed, ", ")
	whole := time.Duration((report.gate.seconds - ran) * float64(time.Second))
	switch {
	case again.Err != nil || again.Checked.NotRun:
		report.RedAt, report.Gate, report.GateLog = redAt, first, firstLog
	case again.Checked.Passed && byClock:
		nr.Notes = append(nr.Notes, b.Next.passedAfterSteps(report.Label(), gateOnTheBatch, steps, whole))
	case again.Checked.Passed:
		nr.Notes = append(nr.Notes, passedThenNoVerdict(report.Label(), tests, gateOnTheBatch, alone,
			rerun.busy, rerun.before, took, whole))
	default:
		var said string
		if !byClock {
			said = failedThoughPassedAlone(tests, tree, gateOnTheBatch)
		}
		if steps > 0 {
			said = strings.TrimSuffix(b.Next.failedAfterSteps(gateOnTheBatch, steps)+"; "+said, "; ")
		}
		// A fixer that holds the batch says its own words, not again.Said, so
		// what main alone fails none of, and the clock, are noted for the mail too.
		if len(bc.alone.passed) == 0 || steps > 0 {
			nr.Notes = append(nr.Notes, said)
		}
		if again.Said != "" {
			said += "; " + again.Said
		}
		again.Said = said
	}
	return again
}

// atLoad is the load a run was made at, as a note says it.
func atLoad(reading LoadReading) string {
	if reading.Cores == 0 {
		return "at a load that could not be read"
	}
	return fmt.Sprintf("at load %.1f of %d cores", reading.Load, reading.Cores)
}

// passesOnTheFailedTree runs tests, which main alone did not fail or was not
// asked, by name on tree, the tree they failed on, alone, by run
// (runNamedBounded), in the gate turn of the caller. It says whether they passed
// there, and how long that took, and keeps on c.alone.shown those that did,
// where others of them failed too; its note then names each as it went. A run
// that cannot be made (no room, cut at its bound), or whose red fell while the
// host's clock was stepping (runWatched), is false with the reason in a note,
// and today's label and words stand; so is no tree, with no note.
func (n Next) passesOnTheFailedTree(ctx context.Context, c *closeOut, report *NextReport, tree *failedTree, tests []string,
	run func(dir string, names []string) (NamedRun, error, string)) (bool, time.Duration) {
	if tree == nil {
		return false, 0
	}
	names := strings.Join(tests, ", ")
	notRun := func(why string) (bool, time.Duration) {
		report.Notes = append(report.Notes, fmt.Sprintf("%s was not run alone on %s: %s", names, tree.name(), why))
		return false, 0
	}
	// Some skipped themselves: only they were not run, and the others passed.
	onlySkipped := func(skipped []string) {
		c.alone.shown = slices.DeleteFunc(slices.Clone(tests), func(test string) bool { return slices.Contains(skipped, test) })
		why := strings.Join(skipped, ", ") + " skipped itself on " + tree.name()
		if len(c.alone.shown) > 0 {
			names = strings.Join(skipped, ", ")
			why += fmt.Sprintf(", and %s passes alone there", strings.Join(c.alone.shown, ", "))
		}
		notRun(why)
	}
	if why := n.waitForRoomFor(ctx, c, report, tree.aloneRun()); why != "" {
		return notRun(n.Host + " has no room: " + why)
	}
	began := n.now()
	passed := false
	if err := n.onFailedTree(ctx, c, report, tree, func(dir string) {
		before, _ := n.readLoad(ctx)
		watched := func() (NamedRun, error, string, string) {
			return n.runWatched(ctx, func() (NamedRun, error, string) { return run(dir, tests) })
		}
		got, err, cut, stepped := watched()
		if cut == "" && err == nil && got.Ran && !got.NotRun && !got.Passed {
			// As on main: a failure read with the host far over its cores is run
			// once more when it has calmed.
			busy, again, waitErr := n.aloneWaits().waitToRunAgain(ctx, c, report, tree.aloneRun(), "them", before, false)
			if waitErr != nil {
				n.inCall.spent(firstLine(waitErr.Error()))
				notRun(firstLine(waitErr.Error()))
				return
			}
			if again {
				first, where := got.Checked, tree.name()+" alone"
				kept := n.keepAloneRun(ctx, c, report, where, true, first)
				got, err, cut, stepped = watched()
				n.keepAloneRun(ctx, c, report, where, false, got.Checked)
				if cut == "" {
					report.Notes = append(report.Notes, firstRunKeptAt(ranTwice(tree.aloneRun(), n.Host, busy, first, got.Checked, err), kept))
				}
			}
		}
		var skipped []string
		if err == nil && got.Passed {
			skipped = SkippedTests(got.Output, tests)
		}
		switch {
		case cut != "":
			notRun(cut)
		case err != nil:
			notRun(firstLine(err.Error()))
		case !got.Ran:
			notRun("the rig names no command to run tests by name")
		case got.NotRun:
			notRun("the command to run them by name did not start: " + LastMeaningfulLines(got.Output, notRunLines, notRunLineLong))
		case stepped != "":
			notRun(stepped)
		case len(skipped) > 0:
			onlySkipped(skipped)
		case !got.Passed:
			if !slices.ContainsFunc(TestNamesOf(got.Output), func(name string) bool { return slices.Contains(tests, name) }) {
				notRun("the run failed without naming a test, it ended: " + LastMeaningfulLines(got.Output, notRunLines, notRunLineLong))
				return
			}
			c.alone.shown = passedAmongTheFailed(tests, got.Output)
			c.alone.failed = slices.DeleteFunc(slices.Clone(tests), func(test string) bool { return slices.Contains(c.alone.shown, test) })
			said := fmt.Sprintf("%s fails alone on %s too", strings.Join(c.alone.failed, ", "), tree.name())
			if len(c.alone.shown) > 0 {
				said += fmt.Sprintf(", and %s passes alone there", strings.Join(c.alone.shown, ", "))
			}
			report.Notes = append(report.Notes, fmt.Sprintf("%s (checked in %s)", said, n.now().Sub(began).Round(time.Second)))
		default:
			passed = true
			c.alone.shown = tests
		}
	}); err != nil {
		return notRun(err.Error())
	}
	if !passed {
		return false, 0
	}
	return true, n.now().Sub(began)
}

// noVerdictOnTheStory keeps tests, which passed alone on the tree in alone, as no
// verdict on the story, so that the gate is run again whole. added are the tests
// the branch added, and onMain is how long main's run of the others took.
func (n Next) noVerdictOnTheStory(ctx context.Context, c *closeOut, report *NextReport, tests []string, added map[string]bool, onMain, alone time.Duration) {
	c.alone.passed, c.alone.added = tests, nil
	var held []string
	for _, test := range tests {
		if added[test] {
			c.alone.added = append(c.alone.added, test)
		} else {
			held = append(held, test)
		}
	}
	tree, names := c.alone.tree.name(), strings.Join(tests, ", ")
	took := alone.Round(time.Second)
	var said string
	switch {
	case len(c.alone.added) == 0:
		said = fmt.Sprintf("main alone passes %s (checked in %s), and so does %s alone (checked in %s)", names, onMain.Round(time.Second), tree, took)
	case len(held) == 0:
		said = fmt.Sprintf("the branch added %s, so main has nothing to run, and %s passes them alone (checked in %s)", names, tree, took)
	default:
		said = fmt.Sprintf("main alone passes %s (checked in %s), the branch added %s, and %s passes them all alone (checked in %s)",
			strings.Join(held, ", "), onMain.Round(time.Second), strings.Join(c.alone.added, ", "), tree, took)
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s: no verdict on %s, so the rig's tests are run again whole", said, c.id))
	n.nameBugsThatWait(ctx, c, report, tests)
}

// nameBugsThatWait says, in a note the mail carries, which held or closed bugs of
// the rig name one of tests, so that the Mayor can release the one that fixes it.
func (n Next) nameBugsThatWait(ctx context.Context, c *closeOut, report *NextReport, tests []string) {
	lister, ok := n.Tracker.(TesterStories)
	if !ok {
		return
	}
	stories, err := readRetrying(ctx, n, report, "the bugs that name the failing tests", func() ([]StoryDetail, error) { return lister.StoriesSince(ctx, time.Time{}) })
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the held or closed bugs that name %s could not be looked for: %v", strings.Join(tests, ", "), err))
		return
	}
	var named []string
	for _, d := range stories {
		held := strings.EqualFold(strings.TrimSpace(d.Status), StatusHeld)
		if d.IsEpic || d.Story.ID == c.id || (!held && !d.Closed()) || (d.Merged().Rig != c.path.Rig && d.Merged().Rig != "") ||
			(!domain.IsBugStory(d.Type, d.Story.Title) && !slices.Contains(d.Labels, LabelBug)) {
			continue
		}
		if !slices.ContainsFunc(tests, func(test string) bool {
			return strings.Contains(d.Story.Title, test) || strings.Contains(d.Description, test)
		}) {
			continue
		}
		state := "held"
		if d.Closed() {
			state = "closed"
		}
		named = append(named, fmt.Sprintf("%s (%s) %s", d.Story.ID, state, d.Story.Title))
	}
	if len(named) > 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("held or closed bugs name the failing tests, for the Mayor to release: %s", strings.Join(named, "; ")))
	}
}
