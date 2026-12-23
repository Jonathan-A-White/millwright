package application

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// countingSlot is an after-landing lock that counts what is taken and given back.
type countingSlot struct{ taken, released int }

func (s *countingSlot) Take(context.Context, string, string) (Holding, error) {
	s.taken++
	return countingHolding{s}, nil
}

type countingHolding struct{ s *countingSlot }

func (h countingHolding) Release(context.Context) error { h.s.released++; return nil }
func (h countingHolding) HeldBy() string                { return "test" }

type markedBuilt map[string]string

func (m markedBuilt) Built(_ context.Context, rig string) (string, error) { return m[rig], nil }
func (m markedBuilt) MarkBuilt(_ context.Context, rig, commit string) error {
	m[rig] = commit
	return nil
}

// mw-gq6.564: a landing's own deploy that passes sets the rig's deployed mark on
// this host, so that the home's tick does not deploy the commit again.
func TestALandingsPassingDeploySetsTheDeployedMark(t *testing.T) {
	marks := markedBuilt{}
	deploy := &fakeDeploy{}
	n := Next{AfterLanding: deploy, Tracker: &smokeComments{}, Host: "desktop", Deployed: marks}
	c := &closeOut{id: "mw-1.1", target: "main", rigDir: "/rigs/lampas"}
	c.path.Rig = "lampas"
	report := &NextReport{Rig: Advanced{Moved: true}, Landed: true}
	report.How.Commit = "abc1234def"

	n.afterLanding(context.Background(), c, report)

	if deploy.ran != 1 || marks["lampas.deployed"] != "abc1234def" {
		t.Errorf("expected one run and the mark set to the landed commit, ran %d, marks %v", deploy.ran, marks)
	}
}

// mw-gq6.2118: a landing deploys the site once. The level tick ran the rig's
// line for the landed commit and set the deployed mark, so the landing's own
// run, once it has the after-landing lock, finds the mark at its commit and
// skips with one line, and its live version check still runs.
func TestALandingSkipsTheDeployWhenTheLevelTickAlreadyDeployedItsCommit(t *testing.T) {
	marks := markedBuilt{"lampas.deployed": "abc1234def"}
	deploy := &fakeDeploy{}
	web := &siteWeb{pages: map[string]string{lampasSite: `<meta content="2.4.7">`}}
	tracker := &commentedStories{}
	n := checkedNext(web, domain.EpicRequirements{SiteURL: lampasSite}, tracker)
	n.AfterLanding, n.Host, n.Deployed = deploy, "desktop", marks
	c := &closeOut{id: "mw-1.1", target: "main", rigDir: "/rigs/lampas"}
	c.path.Rig = "lampas"
	report := &NextReport{Rig: Advanced{Moved: true}, Landed: true}
	report.How.Commit = "abc1234def"

	n.afterLanding(context.Background(), c, report)

	if deploy.ran != 0 {
		t.Errorf("expected the command not run for a commit the deployed mark holds, ran %d times", deploy.ran)
	}
	if len(report.Notes) != 1 || !strings.Contains(report.Notes[0], "not run") || !strings.Contains(report.Notes[0], "already deployed") {
		t.Errorf("expected one line saying it was not run, the commit already deployed, got %q", report.Notes)
	}
	if !report.AfterLandingPassed || report.AfterLandingSkipped != "" {
		t.Errorf("expected the landing to count as deployed and not as skipped, got passed %v, skipped %q", report.AfterLandingPassed, report.AfterLandingSkipped)
	}

	n.deployedChecked(context.Background(), "lampas", report, "abc1234def", "2.4.7", []liveStory{{id: "mw-1.1"}})

	if web.asked[lampasSite] != 1 || len(tracker.said["mw-1.1"]) != 1 || !strings.HasPrefix(tracker.said["mw-1.1"][0], "DEPLOYED-CHECKED") {
		t.Errorf("expected the live version check to run after the skip, asked %v, comments %q", web.asked, tracker.said)
	}
}

// A mark of another commit, or none, is no reason to skip.
func TestALandingStillDeploysWhenTheDeployedMarkIsAnotherCommit(t *testing.T) {
	for name, marks := range map[string]markedBuilt{
		"another commit": {"lampas.deployed": "0000000aaa"},
		"no mark":        {},
	} {
		t.Run(name, func(t *testing.T) {
			deploy := &fakeDeploy{}
			n := Next{AfterLanding: deploy, Tracker: &smokeComments{}, Host: "desktop", Deployed: marks}
			c := &closeOut{id: "mw-1.1", target: "main", rigDir: "/rigs/lampas"}
			c.path.Rig = "lampas"
			report := &NextReport{Rig: Advanced{Moved: true}, Landed: true}
			report.How.Commit = "abc1234def"

			n.afterLanding(context.Background(), c, report)

			if deploy.ran != 1 || marks["lampas.deployed"] != "abc1234def" || !report.AfterLandingPassed {
				t.Errorf("expected one run and the mark set to the landed commit, ran %d, marks %v, notes %q", deploy.ran, marks, report.Notes)
			}
		})
	}
}

// mw-gq6.2118: the run that is not a landing's, the level tick's or the home's,
// reads the mark once it holds the after-landing lock, and skips when it is the
// checkout's commit; a run asked for by hand (Force) still runs.
func TestAfterLandingRunSkipsWhenTheDeployedMarkIsTheCheckoutsCommit(t *testing.T) {
	cases := []struct {
		name  string
		marks markedBuilt
		force bool
		ran   int
		said  string
	}{
		{"mark is the commit", markedBuilt{"postern.deployed": "abc1234def5678"}, false, 0, "already deployed"},
		{"mark is another commit", markedBuilt{"postern.deployed": "0000000"}, false, 1, "ok"},
		{"asked for by hand", markedBuilt{"postern.deployed": "abc1234def5678"}, true, 1, "ok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deploy := &fakeDeploy{}
			slot := &countingSlot{}
			var out bytes.Buffer
			err := AfterLandingRun{
				AfterLanding: deploy, Slot: slot, Rigs: map[string]string{"postern": t.TempDir()}, Host: "laptop",
				Built: tc.marks, Checkout: fakeCheckoutHead{head: "abc1234def5678"}, Force: tc.force, Out: &out,
			}.Run(context.Background(), "postern")
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if deploy.ran != tc.ran || !strings.Contains(out.String(), tc.said) {
				t.Errorf("expected %d runs and a line with %q, ran %d, said %q", tc.ran, tc.said, deploy.ran, out.String())
			}
			if slot.taken != 1 || slot.released != 1 {
				t.Errorf("expected the lock taken and given back once, took %d, released %d", slot.taken, slot.released)
			}
		})
	}
}
