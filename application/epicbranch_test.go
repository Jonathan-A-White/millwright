package application_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// A story whose branch is epic/<epic id> (docs/epic-branch.md, mw-svhwiaj.8).

// loggedWeb is the rig's live site, which log says was read.
type loggedWeb struct{ log *portLog }

func (w loggedWeb) Get(_ context.Context, url string) (int, []byte, error) {
	w.log.add("read the site %s", url)
	return 200, []byte("a page"), nil
}

// aLandingOn lands mw-x.1 on target, on a rig with every step a landing can take
// after its push wired to a stand-in: an after-landing command, a live site, and
// a grist smoke for a change of grist. The rig lands in batches when batch says
// so, and its checkout is one to build from.
func aLandingOn(t *testing.T, target string, batch bool) (report application.NextReport, calls, steps []string, tracker *apptest.FakeTracker, vault *fakeVault, mail application.Message) {
	t.Helper()
	ctx := context.Background()
	log, trace := &portLog{}, &tailTrace{}
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	n := aCloseOutOn("desktop", "mw-x.1", aSlot{}, application.CrossSlot{}, lands, &scriptedChecks{passes: []bool{true}})
	tracker, vault = n.Tracker.(*apptest.FakeTracker), n.Vault.(*fakeVault)
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story", Overrides: domain.Path{Branch: target}})
	n = logged(n, lands, log).WithTailTrace(trace.add)
	moved := n.Landing.(loggedLanding)
	moved.moved = true
	n.Landing, n.Worktrees = moved, moved

	rules := apptest.NewFakeEpicRules()
	needs := domain.EpicRequirements{SiteURL: "https://rig.example/"}
	if batch {
		needs.Landing.Mode = domain.LandingBatch
	}
	rules.Require("millwright", needs)
	n.Rules = rules
	held := false
	n.AfterLanding = deployWatch{held: &held, log: log}
	n.LiveSite = loggedWeb{log}
	n.Smoke = application.GristSmokeAfter{
		Touches: touchedAll{}, Smoke: smokeWatchHeld{held: &held, log: log},
		Book: application.GristSmokeBook{Notes: apptest.NewFakeTracker(), Host: "desktop"},
		Apps: map[string]string{"millwright": "/rigs/millwright"}, Rigs: map[string]string{"millwright": "/rigs/millwright"},
	}
	box := apptest.NewFakeMailbox()
	n.Mailbox = loggedMailbox{Mailbox: box, log: log}

	report, err := n.Run(ctx, "mw-x.1")
	if err != nil || !report.Landed {
		t.Fatalf("expected mw-x.1 to land on %s, got %v and %+v", target, err, report)
	}
	inbox, err := box.Inbox(ctx, application.MayorMailbox)
	if err != nil || len(inbox) != 1 {
		t.Fatalf("expected one mail to the Mayor, got %v and %v", inbox, err)
	}
	return report, log.seen(), trace.taken(), tracker, vault, inbox[0]
}

// deployed is the calls that take a landing to the host or the site.
func deployed(calls []string) (found []string) {
	for _, call := range calls {
		for _, prefix := range []string{"advance the rig", "after-landing ran", "read the site", "smoke of"} {
			if strings.HasPrefix(call, prefix) {
				found = append(found, call)
			}
		}
	}
	return found
}

func TestAStepLandedOnAnEpicBranchRunsNoAfterLandingCommandLiveCheckOrSmoke(t *testing.T) {
	// The stand-ins are asked by a landing on main, so that not being asked means
	// something below.
	_, onMain, _, _, _, _ := aLandingOn(t, "main", false)
	for _, want := range []string{"after-landing ran", "read the site", "smoke of"} {
		if !strings.Contains(strings.Join(onMain, "\n"), want) {
			t.Fatalf("expected a landing on main to ask for %q, it asked\n  %s", want, strings.Join(onMain, "\n  "))
		}
	}

	_, calls, steps, _, _, _ := aLandingOn(t, "epic/mw-x", true)
	if got := deployed(calls); len(got) > 0 {
		t.Errorf("expected nothing deployed, checked or smoked for a step on an epic branch, got %q", got)
	}
	want := []string{
		"read the files outside the key mw-x.1",
		"write the run state mw-x.1", "queue the chain stamp mw-x.1", "say the files outside the key mw-x.1", "spring the Tester mw-x.1",
		"take the worktree away mw-x.1", "record the benchmark mw-x.1", "write the ledger line mw-x.1",
		"commit the vault mw-x.1", "close the story mw-x.1", "close the formula mw-x.1", "mail the Mayor mw-x.1",
		"release the paced lists", "look for abandoned stories mw-x.1", "carry on mw-x.1",
	}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("a landing on an epic branch took\n  %s\nexpected\n  %s", strings.Join(steps, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestAStepLandedOnAnEpicBranchSaysItIsNotOnMainYetInItsMailItsCloseReasonAndItsLedgerLine(t *testing.T) {
	const said, commit = "on epic/mw-x and not on main yet", "0123456789ab"
	report, _, _, tracker, vault, mail := aLandingOn(t, "epic/mw-x", true)

	if first, _, _ := strings.Cut(mail.Body, "\n"); strings.HasPrefix(first, application.AfterLandingNotRunLine) || report.AfterLandingSkipped != "" {
		t.Errorf("expected no mail opening %q, got %q", application.AfterLandingNotRunLine, first)
	}
	line := strings.TrimPrefix(vault.ledger[len(vault.ledger)-1], "builder: ")
	for what, text := range map[string]string{"mail": mail.Body, "close reason": tracker.CloseReason("mw-x.1"), "ledger line": line} {
		if !strings.Contains(text, said) || !strings.Contains(text, commit) {
			t.Errorf("expected the %s to say %q and name %s, got:\n%s", what, said, commit, text)
		}
	}
	if reason := tracker.CloseReason("mw-x.1"); !strings.HasPrefix(reason, "landed on ") {
		t.Errorf("expected the close reason to begin %q, got %q", "landed on ", reason)
	}
	if !application.LedgerLandsStory(line, "mw-x.1") {
		t.Errorf("expected the ledger line read as a landing: %s", line)
	}
}

// A step whose close failed after its landing is closed by a later run, whose
// close reason says the same.
func TestAStepClosedByALaterRunSaysItIsNotOnMainYet(t *testing.T) {
	ctx := context.Background()
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	n := aCloseOutOn("desktop", "mw-x.1", aSlot{}, application.CrossSlot{}, lands, &scriptedChecks{passes: []bool{true}})
	tracker := n.Tracker.(*apptest.FakeTracker)
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story", Overrides: domain.Path{Branch: "epic/mw-x"}})
	mustDo(t, tracker.SetStoryState(ctx, "mw-x.1", application.RunState, application.RunLanded, "landed"))

	if _, err := n.Run(ctx, "mw-x.1"); err != nil {
		t.Fatal(err)
	}
	if reason, want := tracker.CloseReason("mw-x.1"), "landed on epic/mw-x and not on main yet by an earlier mw next"; !strings.HasPrefix(reason, want) {
		t.Errorf("expected the close reason to begin %q, got %q", want, reason)
	}
}

// The Governor's phone does not have a step on an epic branch, so the view asks
// him nothing of it; the same story landed on main is his to verify.
func TestTheViewHasNoVerifyNeedForAStepLandedOnAnEpicBranch(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	liveEpic(tracker, "mw-a", domain.Path{Host: "desktop", Branch: "epic/mw-a"})
	for id, branch := range map[string]string{"mw-a.1": "", "mw-a.2": "main"} {
		tracker.AddStory("mw-a", domain.Story{ID: id, Title: "Landed", Overrides: domain.Path{Branch: branch}})
		closedAt(t, tracker, id, viewNow.Add(-time.Hour))
		mustDo(t, tracker.CommentOnStory(ctx, id, "HOW TO CHECK IT: 1. Open the app."))
	}

	var asked []string
	for _, need := range viewDoc(t, tracker).Needs {
		if need.Kind == application.PosternNeedVerify {
			asked = append(asked, need.Bead)
		}
	}
	if want := []string{"mw-a.2"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("expected a verify need on %q alone, got %q", want, asked)
	}
}

// noParts is a rig whose gate is not split, with a runner for its changelog check.
type noParts struct{ *apptest.FakeSuiteRunner }

func (noParts) Parts(string) []application.GatePart { return nil }

// batchOn lands two queued stories with What's new lines as one batch on target,
// the second set aside on a conflict and merged by the fixer, on a rig that
// raises a version, keeps a changelog and checks it with a line that fails.
func batchOn(t *testing.T, target string) (aSetAsideBatch, *aFixerMergingLanding, *apptest.FakeSuiteRunner) {
	t.Helper()
	ctx := context.Background()
	a := aBatchOf(t, 2, "mw-e.2")
	a.report.Target = target
	landing := &aFixerMergingLanding{aBranchConflictLanding: a.landing, started: func() bool { return len(a.runner.Started()) > 0 }}
	a.land.Next.Landing = landing
	a.checks.passes = []bool{false, true} // red as merged, green after the fixer
	for _, id := range []string{"mw-e.1", "mw-e.2"} {
		mustDo(t, a.tracker.CommentOnStory(ctx, id, "What's new: New: "+id+" does a thing"))
	}
	aQueuedInTheTracker(t, a)
	rules := domain.EpicRequirements{
		VersionFiles: []string{"package.json"}, ChangelogFiles: []string{"CHANGELOG.md"}, ChangelogCheck: "check the changelog",
	}
	known := apptest.NewFakeEpicRules()
	known.Require("", rules) // a BatchStory made here has no path, so no rig
	a.land.Next.Rules = known
	check := &apptest.FakeSuiteRunner{Respond: func(string, string) (application.Checked, error) {
		return application.Checked{Command: "check the changelog"}, nil
	}}
	a.land.Next.GateParts = noParts{check}

	a.land.LandTheBatchUnder(ctx, "/rigs/millwright/.landing-595", rules, a.report)
	return a, landing, check
}

func TestABatchOnAnEpicBranchRaisesNoVersion(t *testing.T) {
	// On main the check holds its lines against the stories, so that its not being
	// asked on the epic branch means something.
	onMain, _, check := batchOn(t, "main")
	if len(check.Ran()) == 0 || len(onMain.report.SetAside) == 0 {
		t.Fatalf("expected a batch on main to run the changelog check and set aside, ran %d, set aside %+v", len(check.Ran()), onMain.report.SetAside)
	}

	a, landing, check := batchOn(t, "epic/mw-e")
	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the batch landed, got landed %v, held %q", r.Landed, r.Held)
	}
	if r.Fixer == nil || len(r.Fixer.Merged) != 1 {
		t.Fatalf("expected the fixer to have merged mw-e.2, got %+v", r.Fixer)
	}
	if len(landing.bumps) != 0 || r.Version != "" {
		t.Errorf("expected no version raised and no What's new line written on an epic branch, got version %q and %+v", r.Version, landing.bumps)
	}
	if ran := check.Ran(); len(ran) != 0 {
		t.Errorf("expected no changelog check held against a story, it ran %+v", ran)
	}
	boot, written := a.land.Next.Vault.(*fakeVault).written[r.Fixer.Name+"/boot.md"]
	if !written || strings.Contains(boot, "What mw writes into the batch itself") {
		t.Errorf("expected the fixer told of no version and no line, got boot file written %v:\n%s", written, boot)
	}
}

// mw verify match offers no step on an epic branch as a landing: his phone does
// not have it. The branch may be the story's own or its epic's default.
func TestVerifyCandidatesLeaveOutAStepOnAnEpicBranch(t *testing.T) {
	step := func(id string, own, epics domain.Path) application.StoryDetail {
		return application.StoryDetail{Story: domain.Story{ID: id, Overrides: own}, Defaults: epics}
	}
	beads := &apptest.FakeVerifyBeads{
		Closed: []application.ClosedStory{
			verifyClosed("s-own", "e-1", "landed on epic/e-1 and not on main yet", time.Hour),
			verifyClosed("s-epics", "e-1", "landed on epic/e-1 and not on main yet", time.Hour),
			verifyClosed("s-main", "e-1", "landed on main", time.Hour),
		},
		Details: map[string]application.StoryDetail{
			"s-own":   step("s-own", domain.Path{Branch: "epic/e-1"}, domain.Path{Branch: "main"}),
			"s-epics": step("s-epics", domain.Path{}, domain.Path{Branch: "epic/e-1"}),
			"s-main":  step("s-main", domain.Path{Branch: "main"}, domain.Path{Branch: "epic/e-1"}),
		},
		Comments: map[string][]application.Comment{
			"s-own": verifyComment(closingWithCheck), "s-epics": verifyComment(closingWithCheck), "s-main": verifyComment(closingWithCheck),
		},
	}

	got, err := application.VerifyCandidates(context.Background(), beads, verifyNow, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range got {
		ids = append(ids, c.Bead)
	}
	if want := []string{"s-main"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("expected the candidates %v, got %v", want, ids)
	}
}

// The NOT MET card of a landing goes on waiting on the factory while its fix is
// landed on an epic branch only; a fix on main asks him itself, so the card goes.
func TestANotMetLandingWaitsWhileItsFixIsOnAnEpicBranch(t *testing.T) {
	doc := func(branch string) application.PosternViewDoc {
		ctx := context.Background()
		tracker := apptest.NewFakeTracker()
		liveEpic(tracker, "mw-a", domain.Path{})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.1", Title: "Open in the app"})
		tracker.AddStory("mw-a", domain.Story{ID: "mw-a.2", Title: "Make Open in the app work", Overrides: domain.Path{Branch: branch}})
		closedAt(t, tracker, "mw-a.1", viewNow.Add(-5*24*time.Hour))
		closedAt(t, tracker, "mw-a.2", viewNow.Add(-time.Hour))
		mustDo(t, tracker.CommentOnStory(ctx, "mw-a.1", "HOW TO CHECK IT, for the Governor: 1. Open the app."))
		mustDo(t, tracker.CommentOnStory(ctx, "mw-a.1", application.NotMetComment("direct:abc", "2026-11-04 21:17Z", "mw-a.2")))
		return viewDoc(t, tracker)
	}

	viewLacksNeed(t, doc("main"), "verify", "mw-a.1")

	n := viewNeed(t, doc("epic/mw-a"), "verify", "mw-a.1")
	if n.WaitsFor != application.PosternWaitsFactory || !n.NotReady || len(n.Options) != 0 {
		t.Errorf("expected a factory wait with no options, got %+v", n)
	}
	if !reflect.DeepEqual(n.WaitingOn, []string{"Make Open in the app work"}) {
		t.Errorf("expected a wait on the fix's title, got %q", n.WaitingOn)
	}
	if !strings.Contains(n.Text, "epic/mw-a and not on main yet") {
		t.Errorf("expected the text to say the fix is not on main yet, got %q", n.Text)
	}
}
