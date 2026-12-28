package application

import (
	"context"
	"fmt"
	"regexp"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A story whose branch is an epic branch, epic/<epic id> (domain.IsEpicBranch,
// docs/epic-branch.md), is a step of a piece that is not on main yet
// (mw-svhwiaj.8). mw next lands it there by itself, whatever the rig's landing
// mode, trusting a pass of mw check at its tip; it raises no version, writes no
// What's new line and deploys nothing. The epic's last story, whose branch is
// main, is an ordinary one, and does each of those once.

// landsInBatches says whether a story bound for target waits for a batch of its
// rig: the rig lands in batches, and target is no epic branch.
func landsInBatches(rules domain.EpicRequirements, target string) bool {
	return rules.LandingSettings().Mode == domain.LandingBatch && !domain.IsEpicBranch(target)
}

// versionFilesOn is the files a landing on target raises the rig's version in:
// none on an epic branch, whose version would be one nobody is given and would
// conflict with main's when the two meet. With no version there is no What's new
// line either.
func versionFilesOn(rules domain.EpicRequirements, target string) []string {
	if domain.IsEpicBranch(target) {
		return nil
	}
	return rules.VersionFiles
}

// landedOn is target as a landing's close reason, ledger line and mail name it:
// an epic branch says that main does not have the work yet.
func landedOn(target string) string {
	if domain.IsEpicBranch(target) {
		return target + " and not on main yet"
	}
	return target
}

// epicReads and epicAfterPush are singleReads and singleAfterPush for a landing
// on an epic branch. Nothing of it reaches the host or the Governor: the rig's
// checkout, which is on main, is not brought up, the after-landing command, the
// live check and the grist smoke are not run, and no backend swap is staged for
// him to approve. The epic's last story takes all of them, for everything the
// branch holds.
var (
	epicReads     = []string{stepReadFiles}
	epicAfterPush = []string{stepRunState, stepChainStamp, stepSayFiles, stepSpringTester}
)

// readsOn is the reads a single landing on target takes before its merge.
func readsOn(target string) []string {
	if domain.IsEpicBranch(target) {
		return epicReads
	}
	return singleReads
}

// afterPushOn is the steps a single landing on target takes once it has pushed.
func afterPushOn(target string) []string {
	if domain.IsEpicBranch(target) {
		return epicAfterPush
	}
	return singleAfterPush
}

// epicStepLine is the line of a close-out's report, and so of its mail, that
// says what a landing on an epic branch did not do; empty for any other target.
func (r NextReport) epicStepLine() string {
	if !r.Landed || !domain.IsEpicBranch(r.Target) {
		return ""
	}
	return fmt.Sprintf("  step    on %s: no version was raised and nothing was deployed; the epic's last story lands it on main", landedOn(r.Target))
}

// onEpicBranch says whether the story's path lands it on an epic branch.
func onEpicBranch(d StoryDetail) bool { return domain.IsEpicBranch(d.Merged().Branch) }

// epicBranchName is an epic branch's name in a sentence. A close reason names
// the branch before the commit, and an epic's id can read as a short commit.
var epicBranchName = regexp.MustCompile(regexp.QuoteMeta(domain.EpicBranchPrefix) + `\S+`)

// trustTheCheck reads the story's branch's tip and, when mw check passed at that
// very commit, or parts of a split gate did, records it for the checks to trust in
// place of running the rig's tests again.
func (n Next) trustTheCheck(ctx context.Context, c *closeOut) {
	tip, err := n.Landing.RefHead(ctx, c.rigDir, c.branch)
	if err != nil {
		// The queue reads it again, and stops there if it still cannot; a landing
		// on an epic branch trusts nothing, and runs the rig's tests.
		return
	}
	c.tip = tip
	n.dataGate(ctx, c)
	if log, err := n.Vault.ReadRunFile(ctx, c.id, CheckLogFileName(c.attempt())); err == nil && CheckedTip(log) == tip {
		// A check of the story's data scope, or of the tests its change reaches, is
		// trusted only while the story is still gated so: its pass is of that one part,
		// not of the rig's gate.
		_, ofData := CheckedDataScope(log)
		_, ofReached := CheckedReached(log)
		still := true
		switch {
		case ofData:
			still = c.data != nil && c.data.reached == nil
		case ofReached:
			still = c.data != nil && c.data.reached != nil
		}
		if still {
			c.trusted, c.trustedData = tip, ofData || ofReached
			return
		}
	}
	// No whole check passed at the tip: the part records of the attempt say which
	// parts of a split gate did, and the close-out runs only the rest
	// (mw-6ww.119.11.1.1).
	c.parts = n.readPartsAtTip(ctx, c, tip)
}

// trustedSaid is what the ledger line says of the whole check the close-out
// trusted in place of the rig's tests, empty when it trusted none. A pass of the
// story's own one part is said as that, not as the rig's tests.
func (c *closeOut) trustedSaid() string {
	switch {
	case c.trusted == "":
		return ""
	case c.trustedKept:
		// A rig flipped to batch since is queued, and its batch runs them.
		specs := "ran on the merged result"
		if c.batch {
			specs = "run with its batch"
		}
		return fmt.Sprintf("the rig's tests passed in mw check at %s; its changed specs did not finish there and %s", shortCommit(c.trusted), specs)
	case c.trustedData:
		return fmt.Sprintf("tested by mw check, %s at %s: pass (%d changed file(s))", c.data.name(), shortCommit(c.trusted), c.data.files)
	}
	return fmt.Sprintf("tested by mw check at %s: pass", shortCommit(c.trusted))
}
