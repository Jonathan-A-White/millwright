package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The epic's last story puts the epic branch on main (docs/epic-branch.md): its
// steps were each checked by the tests their change reaches alone, so this is the
// one time everything runs on all of them (mw-svhwiaj.11). Labelled epic-landing
// (domain.IsEpicLanding), it is gated by the rig's whole gate and every changed
// spec, whatever would shorten another story's: the [builder_gate] key and a data
// scope are put aside (dataGateOf), so a pass of either at its tip is not trusted;
// mw next's and a batch's gate run no [related_tests] line for it (timedChecks);
// and the boot does not tell it its check is one part. It is refused too while
// origin's epic branch has commits it lacks, a step landed after its merge, and a
// batch asks that again and sets it aside (lacksOfTheEpicWhy). Each push asks it
// once more, after a fetch (batchepicgained.go, stoppedBeforePush). From
// there it is a story like any other: queued, one version, one What's new line,
// one deploy. Without the label it is one in every way.

// ReasonEpicLanding is an epic's landing story that lacks commits of its epic
// branch, or whose tip only a shorter check than the whole gate passed.
const ReasonEpicLanding Reason = "epic-landing"

// epicLanding says whether the close-out or check is of a story that puts its
// epic's branch on main.
func epicLanding(c *closeOut) bool { return domain.IsEpicLanding(c.detail.Labels, c.target) }

// epicLandingSaid is the line a check of such a story begins with, after the one
// that names it.
func epicLandingSaid(c *closeOut) string {
	return fmt.Sprintf("  %s  %s is labelled %s, so its check runs every part of the rig's gate and the changed specs, whatever [builder_gate] or a data scope says: this is the one run of everything on all of the epic",
		domain.EpicLandingLabel, c.id, domain.EpicLandingLabel)
}

// epicLandingRefusals is refusalsRead, behind the two things an epic's landing
// story is refused for before any test is run: a test of a tip that lacks a step,
// or that only a shorter check passed, is no proof of what would land. A check
// (all) is not asked the second, for it is the one that runs the whole gate.
func (n Next) epicLandingRefusals(ctx context.Context, c *closeOut, report *NextReport, all bool) []Refusal {
	if epicLanding(c) {
		if refusal, refused := n.lacksOfTheEpic(ctx, c, report); refused {
			return []Refusal{refusal}
		}
		if !all {
			if refusal, refused := n.shorterPassOnly(ctx, c); refused {
				return []Refusal{refusal}
			}
		}
	}
	return n.refusalsRead(ctx, c, report, all)
}

// lacksOfTheEpic refuses an epic's landing story whose branch lacks commits of its
// epic branch, as this rig last saw origin's, and one with no such branch to be
// held to. A check does not fetch, so it goes by what the rig has; mw next has
// fetched.
func (n Next) lacksOfTheEpic(ctx context.Context, c *closeOut, report *NextReport) (Refusal, bool) {
	if c.detail.EpicID == "" {
		return Refusal{ReasonEpicLanding, fmt.Sprintf("%s is labelled %s and belongs to no epic, so there is no epic branch to hold it to: file it under its epic, or take the label off", c.id, domain.EpicLandingLabel), ""}, true
	}
	epic := domain.EpicBranchOf(c.detail.EpicID)
	theirs := StartPoint(n.remote(), epic)
	if _, err := n.Landing.RefHead(ctx, c.rigDir, theirs); err != nil {
		return Refusal{ReasonEpicLanding, fmt.Sprintf("%s is labelled %s and there is no %s at %s as this rig last saw it, so nothing says it holds the epic's steps: bring the rig up to date with `git -C %s fetch %s`, or take the label off if the epic has no branch (%s)",
			c.id, domain.EpicLandingLabel, epic, n.remote(), c.rigDir, n.remote(), firstLine(err.Error())), ""}, true
	}
	lacked, err := readRetrying(ctx, n, report, "the count of the commits of "+theirs+" that "+c.branch+" lacks",
		func() (int, error) { return n.Landing.Ahead(ctx, c.rigDir, theirs, c.branch) })
	if err != nil {
		return Refusal{ReasonGitFailed, fmt.Sprintf("the commits of %s that %s lacks could not be counted: %v", theirs, c.branch, err), ""}, true
	}
	if lacked == 0 {
		return Refusal{}, false
	}
	return Refusal{ReasonEpicLanding, fmt.Sprintf("%s has %d %s that %s lacks, so what would land is not the whole epic: merge %s into the branch (`git -C %s fetch %s`, then `git -C %s merge %s`), then run `mw check %s` again",
		theirs, lacked, plural(lacked, "commit", "commits"), c.branch, theirs, c.rigDir, n.remote(), c.worktree, theirs, c.id), ""}, true
}

// lacksOfTheEpicWhy is lacksOfTheEpic as a batch asks it of each story it takes,
// after its fetch and of the branch at the origin, which is what it merges: the
// check and mw next asked it before the story was queued, and a step pushed to the
// epic branch since would be left out of main in silence (mw-svhwiaj.30). It is
// why the story is set aside, and empty for one that may be merged. A branch
// that is on the target already is not asked: nothing of it is left to land.
func (b BatchLand) lacksOfTheEpicWhy(ctx context.Context, rigDir string, s BatchStory, nr *NextReport) string {
	c := b.storyCloseOut(s, rigDir)
	if s.OnTarget || !epicLanding(c) {
		return ""
	}
	c.branch = s.Branch
	refusal, _ := b.Next.lacksOfTheEpic(ctx, c, nr)
	return refusal.Why
}

// stoppedBeforePush is what mw next asks last before it pushes. A step may have
// been pushed to an epic's branch while the gate on the merged result ran, so for
// its landing story the rig is fetched and lacksOfTheEpic asked again
// (mw-svhwiaj.35). Then the merge slot must still be held (slotLostBeforePush).
func (n Next) stoppedBeforePush(ctx context.Context, c *closeOut, report *NextReport) error {
	if !epicLanding(c) {
		return c.slotLostBeforePush()
	}
	if err := n.fetchRetrying(ctx, report, c.rigDir); err != nil {
		return failedFor(ReasonGitFailed, fmt.Errorf("the rig could not be brought up to date with %s to ask whether the epic gained a step, so nothing was pushed: %w", n.remote(), err))
	}
	if refusal, refused := n.lacksOfTheEpic(ctx, c, report); refused {
		return failedFor(refusal.Reason, fmt.Errorf("%s, so nothing was pushed", refusal.Why))
	}
	return c.slotLostBeforePush()
}

// shorterPassOnly refuses an epic's landing story whose tip a shorter check than
// the whole gate passed, the tests its change reaches or its data's, with no whole
// pass there: a check made before the label was put on, or by an older mw. A tip
// no check passed at is not refused here: the close-out runs the whole gate on it.
func (n Next) shorterPassOnly(ctx context.Context, c *closeOut) (Refusal, bool) {
	tip, err := n.Landing.RefHead(ctx, c.rigDir, c.branch)
	if err != nil {
		return Refusal{}, false // the close-out reads it again, and runs the whole gate
	}
	passed := ""
	if n.Vault != nil {
		if log, err := n.Vault.ReadRunFile(ctx, c.id, CheckLogFileName(c.attempt())); err == nil && CheckedTip(log) == tip {
			if _, ofData := CheckedDataScope(log); ofData {
				passed = DataScopeName
			} else if _, ofReached := CheckedReached(log); ofReached {
				passed = ReachedName
			} else {
				return Refusal{}, false // a whole check passed there
			}
		}
	}
	if n.GateParts != nil && n.GateRecords != nil {
		if whole := n.partsPassedAt(ctx, c, tip, n.GateParts.Parts(c.path.Rig), c.ofTheRigsParts()); whole.all() {
			return Refusal{}, false
		}
		// The one part of the tests a change reaches, run and not yet followed by
		// the last call that writes the log.
		reached := dataState{data: &dataGate{reached: &ReachedLine{}}}
		if passed == "" && n.partsPassedAt(ctx, c, tip, []GatePart{{Name: ReachedName}}, reached) != nil {
			passed = ReachedName
		}
	}
	if passed == "" {
		return Refusal{}, false
	}
	return Refusal{ReasonEpicLanding, fmt.Sprintf("%s is labelled %s, and what passed at %s is the %s check alone: only a pass of the rig's whole gate and the changed specs lands it; run `mw check %s`, which names each part not yet run",
		c.id, domain.EpicLandingLabel, shortCommit(tip), passed, c.id), ""}, true
}
