package application

import "context"

// AdvanceRigForTest is a landing's move of this host's checkout of the rig, the
// step its tail takes once the work is pushed, and AfterLandingForTest the one
// that follows it, on the same report.
func (n Next) AdvanceRigForTest(ctx context.Context, rig, rigDir, target, commit string, report *NextReport) {
	report.How.Commit = commit
	n.advanceRig(ctx, forTestCloseOut(rig, rigDir, target), report)
}

// AfterLandingForTest is the landing's after-landing step.
func (n Next) AfterLandingForTest(ctx context.Context, rig, rigDir, target string, report *NextReport) {
	n.afterLanding(ctx, forTestCloseOut(rig, rigDir, target), report)
}

func forTestCloseOut(rig, rigDir, target string) *closeOut {
	c := &closeOut{id: "mw-1.1", target: target, rigDir: rigDir}
	c.path.Rig = rig
	return c
}
