package application

import (
	"context"
	"fmt"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// QueuedForBatch reports whether a story is queued for batch landing
// (RunQueued), as the run label on the story says: a story whose close-out
// passed on a rig that lands in batches, its claim and worktree kept and its
// session gone by design. Read off the listing, so that whatever walks the
// claimed stories can pass it over without asking the tracker again.
func QueuedForBatch(detail StoryDetail) bool {
	return hasLabel(detail.Labels, RunState+":"+RunQueued)
}

// LandedRun reports whether a story's last run landed it (RunLanded), as the
// run label on the listing says: its branch is on the target and only its close
// is left to write, by the batch or close-out that landed it. Such a story
// carries a lapsed lease and no session as surely as a queued one, so whatever
// walks the claimed stories passes it over the same way: a state written over
// run=landed hides it from the close that is being written (mw-ydkbsbr).
func LandedRun(detail StoryDetail) bool {
	return hasLabel(detail.Labels, RunState+":"+RunLanded)
}

// landedNow is LandedRun read fresh: the listing a walk began with may be older
// than the landing that happened since. A read that fails says no, as
// recordedGone does, so that a tracker that cannot answer is not a reason to
// leave a story unexamined.
func landedNow(ctx context.Context, tracker WorkTracker, detail StoryDetail) bool {
	if LandedRun(detail) {
		return true
	}
	was, err := tracker.StoryState(ctx, detail.Story.ID, RunState)
	return err == nil && was == RunLanded
}

// readLanding reads how the story's rig lands its stories, before its checks:
// on a rig that lands in batches, the commit at the branch's tip, and whether
// mw check passed at that very commit, which the checks then trust in place of
// running the rig's tests again (plans/0117, his answer to Q2). A rig that
// lands each by itself, one whose file says nothing of it, and one whose file
// cannot be read are left exactly as they were: the landing reads the file
// again, and says what is wrong with it there.
func (n Next) readLanding(ctx context.Context, c *closeOut, report *NextReport) {
	if n.Rules == nil {
		return
	}
	rules, _, err := n.landingRequirements(ctx, c.path.Rig)
	if err != nil {
		c.landingReadErr = fmt.Errorf("the read of %s/%s.toml before the rig's tests failed: %w", RigsDir, c.path.Rig, err)
		return
	}
	for _, warning := range rules.Warnings {
		report.Notes = append(report.Notes, fmt.Sprintf("%s/%s.toml: %s", RigsDir, c.path.Rig, warning))
	}
	if rules.LandingSettings().Mode != domain.LandingBatch {
		n.markData(ctx, c)
		return
	}
	n.markBatch(ctx, c)
}

// dataGate reads whether the story is gated in its data scope, once.
func (n Next) dataGate(ctx context.Context, c *closeOut) *dataGate {
	if n.GateParts == nil {
		return nil
	}
	return dataGateOf(ctx, n.GateParts, n.Changes, StartPoint(n.remote(), c.target), c)
}

// markData reads, for a rig that lands each story, whether the story is gated in
// its data scope and its data check passed at the tip, which the close-out then
// trusts in place of the rig's gate in the worktree. A rig with no data key, and
// a story with a file outside the paths, are left as they were.
func (n Next) markData(ctx context.Context, c *closeOut) {
	if n.dataGate(ctx, c) == nil {
		return
	}
	if tip, err := n.Landing.RefHead(ctx, c.rigDir, c.branch); err == nil {
		c.parts = n.readPartsAtTip(ctx, c, tip)
	}
}

// markBatch records that the story is to be queued: its branch's tip, and the
// commit mw check passed at, which the checks trust when it is that very tip.
func (n Next) markBatch(ctx context.Context, c *closeOut) {
	c.batch = true
	tip, err := n.Landing.RefHead(ctx, c.rigDir, c.branch)
	if err != nil {
		// The queue reads it again, and stops there if it still cannot.
		return
	}
	c.tip = tip
	n.dataGate(ctx, c)
	if log, err := n.Vault.ReadRunFile(ctx, c.id, CheckLogFileName(c.attempt())); err == nil && CheckedTip(log) == tip {
		// A check in the data scope is trusted only while the story is still in it:
		// its pass is of the data's own check, not of the rig's gate.
		if _, ofData := CheckedDataScope(log); !ofData || c.data != nil {
			c.trusted, c.trustedData = tip, ofData
			return
		}
	}
	// No whole check passed at the tip: the part records of the attempt say which
	// parts of a split gate did, and the close-out runs only the rest
	// (mw-6ww.119.11.1.1).
	c.parts = n.readPartsAtTip(ctx, c, tip)
}

// rereadLanding settles, once the checks have passed, whether the rig lands in
// batches, for a close-out whose first read, before them, said it lands each or
// could not be made. The checks take minutes, and the vault is brought level
// by the hosts meanwhile, so a rig flipped to batch while its story ran is
// read as the batch rig it is now and queued, not stopped by the merge's guard
// (mw-gq6.697). A read that fails again is left to the guard in merge, which
// names it.
func (n Next) rereadLanding(ctx context.Context, c *closeOut, report *NextReport) {
	if n.Rules == nil || c.batch {
		return
	}
	rules, _, err := n.landingRequirements(ctx, c.path.Rig)
	if err != nil {
		c.landingReadErr = fmt.Errorf("the read of %s/%s.toml after the rig's tests failed: %w", RigsDir, c.path.Rig, err)
		return
	}
	c.landingReadErr = nil
	if rules.LandingSettings().Mode != domain.LandingBatch {
		return
	}
	report.Notes = append(report.Notes, fmt.Sprintf("%s lands in batches now: %s/%s.toml said otherwise when this close-out began, and was read again after the rig's tests, so the story is queued",
		c.path.Rig, RigsDir, c.path.Rig))
	n.markBatch(ctx, c)
}

// queuePushTries is how many times the queue's push is made when the remote
// refuses it: once, and once more if origin's copy of the branch moved after it
// was merged in.
const queuePushTries = 2

// pushQueued pushes the story's branch to the remote as itself, never forced.
// The remote may already hold the branch at a commit this head does not contain
// (an earlier attempt's push, the branch since rebuilt: mw-gq6.818), which git
// refuses as not a fast-forward; so before each push origin's tip is merged in
// keeping this branch's files, and the branch's tip, which is what is recorded
// as queued, is the merge. A push still refused after that stops with both tips
// and the one command a person can run to land the branch over origin's.
func (n Next) pushQueued(ctx context.Context, c *closeOut, report *NextReport) error {
	var (
		kept    KeptOrigin
		keepErr error
		err     error
	)
	for try := 0; try < queuePushTries; try++ {
		kept, keepErr = n.Landing.KeepOrigin(ctx, c.worktree, n.remote(), c.branch)
		if keepErr != nil {
			// The push says what is wrong if anything is.
			report.Notes = append(report.Notes, fmt.Sprintf("origin's %s could not be read to merge it in: %s", c.branch, firstLine(keepErr.Error())))
		} else if kept.Merged {
			c.tip = kept.Head
			report.Notes = append(report.Notes, fmt.Sprintf("%s at %s held %s, which the attempt's branch did not contain: merged it in keeping the attempt's files, so the branch is at %s",
				c.branch, n.remote(), shortCommit(kept.Remote), shortCommit(kept.Head)))
		}
		if err = n.pushRetrying(ctx, report, c.worktree, c.branch); err == nil || !Rejected(err) {
			return err
		}
	}
	theirs := "(not read: " + firstLine(fmt.Sprint(keepErr)) + ")"
	lease := ""
	if keepErr == nil && kept.Remote != "" {
		theirs, lease = shortCommit(kept.Remote), "="+c.branch+":"+kept.Remote
	}
	return failedFor(ReasonLandingFailed, fmt.Errorf("%s at %s is at %s and the branch here is at %s, and the push was refused even with origin's tip merged in (mw forces nothing); to put the branch here over origin's: git -C %s push --force-with-lease%s %s HEAD:refs/heads/%s: %w",
		c.branch, n.remote(), theirs, shortCommit(c.tip), c.worktree, lease, n.remote(), c.branch, err))
}

// queue is what a close-out that passed does on a rig that lands in batches,
// in place of the merge: the story's branch pushed to the remote as itself,
// mw/<id>, never forced; run=queued recorded; one line in the seat's ledger
// saying so and which run of the rig's tests it trusted; the vault committed;
// and the baton carried on. The story stays open and claimed, its worktree is
// kept, and the target branch is not touched: its batch lands it (plans/0117,
// Land Rush 3). A push that fails stops the close-out as a landing that failed
// does, and nothing is recorded queued.
func (n Next) queue(ctx context.Context, c *closeOut, report *NextReport) (NextReport, error) {
	if c.tip == "" {
		tip, err := n.Landing.RefHead(ctx, c.rigDir, c.branch)
		if err != nil {
			return n.stop(ctx, c, report, ReasonGitFailed, fmt.Sprintf("the tip of %s could not be read to queue it: %v", c.branch, err), "")
		}
		c.tip = tip
	}
	// What is pushed is the worktree's HEAD: it must be the commit the checks
	// passed, or nothing is pushed.
	if head, err := n.Landing.RefHead(ctx, c.worktree, "HEAD"); err != nil || head != c.tip {
		why := fmt.Sprintf("the worktree %s is not at the tip of %s (%s), so it was not queued", c.worktree, c.branch, shortCommit(c.tip))
		if err != nil {
			why = fmt.Sprintf("the commit the worktree %s is at could not be read, so it was not queued: %v", c.worktree, err)
		}
		return n.stop(ctx, c, report, ReasonGitFailed, why, "")
	}
	if err := n.pushQueued(ctx, c, report); err != nil {
		kept := n.keepLandingError(ctx, c, report, err)
		return n.stop(ctx, c, report, reasonOf(err), firstLine(err.Error()), kept)
	}
	report.Queued, report.QueuedAs, report.Trusted = true, c.branch+" at "+n.remote(), c.trusted

	tested := "mw next re-ran the rig's tests: pass"
	if c.trusted != "" && c.trustedData {
		// What mw check passed at the tip is the data's own check: the ledger and the
		// mail say so, and not that the rig's tests were not run again.
		tested = fmt.Sprintf("tested by mw check, %s at %s: pass (%d changed file(s))", DataScopeName, shortCommit(c.trusted), c.data.files)
		report.Trusted, report.TestedParts = "", tested
	} else if c.trusted != "" {
		tested = fmt.Sprintf("tested by mw check at %s: pass", shortCommit(c.trusted))
	} else if said := c.parts.tested(); said != "" {
		tested, report.TestedParts = said, said
	}
	outcome := fmt.Sprintf("queued for batch landing as %s at %s (%s), %d commits, %s",
		c.branch, n.remote(), shortCommit(c.tip), report.Commits, tested)

	// Written first, as a landing's run=landed is: it is what tells the
	// dispatch, the sweep and a later close-out that the story waits for its
	// batch rather than for a session.
	n.writeOrSay(ctx, c, report, "the run state", fmt.Sprintf("%s could not be recorded as %s=%s", c.id, RunState, RunQueued),
		func() error { return n.Tracker.SetStoryState(ctx, c.id, RunState, RunQueued, outcome) })
	// When it was queued, which mw land merges the queue in the order of.
	n.writeOrSay(ctx, c, report, "the time it was queued", fmt.Sprintf("%s could not be recorded as queued at a time", c.id),
		func() error {
			return n.Tracker.SetStoryMetadata(ctx, c.id, map[string]string{QueuedAtField: n.now().UTC().Format(time.RFC3339)})
		})
	n.liftHandBackHold(ctx, c, report)
	if err := n.ledger(ctx, c, report, outcome); err != nil {
		report.Notes = append(report.Notes, err.Error())
	}
	n.commit(ctx, c, report)

	report.Abandoned = n.abandoned(ctx, c.id, report)
	return n.carryOn(ctx, c, report)
}
