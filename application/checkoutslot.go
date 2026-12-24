package application

import (
	"context"
	"fmt"
)

// While a rig's after-landing slot is held on this host, nobody moves that rig's
// checkout (mw-gq6.2168): the run that holds it builds, tests or copies from the
// checkout, and a fast-forward under it gave it a mix of two commits. Every move
// of a rig's checkout goes through holdCheckout, which takes the slot without
// waiting and keeps it while the checkout is moved. The one that does not is a
// run that already holds the slot (Next.lookAgainAtCheckout), which is where a
// checkout left behind is brought up: the holder moves it before its first step.
//
// The slot is a lock the kernel gives back when its process ends, so a holder
// that died holds nothing and keeps no checkout behind.

// checkoutAdvancer is what moves a checkout: Landing and FactoryCheckout both.
type checkoutAdvancer interface {
	Advance(ctx context.Context, rigDir, branch, commit string) (Advanced, error)
}

// checkoutHeadReader is a checkoutAdvancer that can also say the commit a
// checkout is at, as the host's git can.
type checkoutHeadReader interface {
	Head(ctx context.Context, rigDir string) (string, error)
}

// holdCheckout is the one check before a rig's checkout is moved. When nothing
// holds the rig's after-landing slot it takes it, and gives back the slot a run
// made while the checkout is held is to take (use) and what lets it go
// (release). When a run holds it, busy says where the checkout was left and by
// whom, and nothing may move it.
func holdCheckout(ctx context.Context, slot MergeSlot, checkout checkoutAdvancer, rigDir, holder string) (use MergeSlot, busy *Advanced, heldBy *SlotHeldError, release func()) {
	use, heldBy, release = tryAfterLandingSlot(ctx, slot, rigDir, holder)
	if heldBy == nil {
		return use, nil, nil, release
	}
	at := "where it was"
	if head := checkoutHead(ctx, checkout, rigDir); head != "" {
		at = "at " + updatedRevision(head)
	}
	return use, &Advanced{Busy: "left " + at + ": its after-landing run holds it"}, heldBy, release
}

// checkoutHead is the commit the checkout is at, empty when it cannot be read.
func checkoutHead(ctx context.Context, checkout checkoutAdvancer, rigDir string) string {
	reader, ok := checkout.(checkoutHeadReader)
	if !ok {
		return ""
	}
	head, err := reader.Head(ctx, rigDir)
	if err != nil {
		return ""
	}
	return head
}

// advanceIdleCheckout fast-forwards the checkout onto commit unless the rig's
// after-landing run holds it, in which case it does not wait: Advanced.Busy says
// it was left.
func advanceIdleCheckout(ctx context.Context, slot MergeSlot, checkout checkoutAdvancer, rigDir, branch, commit, holder string) (Advanced, error) {
	_, busy, _, release := holdCheckout(ctx, slot, checkout, rigDir, holder)
	defer release()
	if busy != nil {
		return *busy, nil
	}
	return checkout.Advance(ctx, rigDir, branch, commit)
}

// advanceUnlessDeploying is a landing's own move of this host's checkout, which
// does not wait for a running after-landing run: a checkout left to it is said in
// the report, and the landing's own after-landing run brings it up.
func (n Next) advanceUnlessDeploying(ctx context.Context, c *closeOut, report *NextReport) (Advanced, error) {
	advanced, err := advanceIdleCheckout(ctx, n.DeploySlot, n.Landing, c.rigDir, c.target, report.How.Commit,
		fmt.Sprintf("%s bringing the checkout of %s up to %s", SeatIdentity(MwSeat, n.Host), c.path.Rig, updatedRevision(report.How.Commit)))
	if advanced.Busy != "" {
		report.Notes = append(report.Notes, fmt.Sprintf("the rig checkout %s was %s", c.rigDir, advanced.Busy))
	}
	return advanced, err
}

// sayRanAt names, for a checkout this landing had left to a running after-landing
// run, the commit its own run finds it at once it holds the slot.
func (n Next) sayRanAt(ctx context.Context, c *closeOut, report *NextReport, command string) {
	commit := checkoutHead(ctx, n.Landing, c.rigDir)
	if commit == "" {
		commit = report.How.Commit
	}
	report.Notes = append(report.Notes, afterLandingLine(command, "the checkout was brought up once the after-landing lock was held; ran at "+updatedRevision(commit)))
}
