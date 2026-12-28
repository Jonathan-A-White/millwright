package application_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1129: a hold through mw bd refuses a story a Builder has claimed,
// unless --over-claim says why.

func claimedBd(id string) *apptest.FakeBd {
	bd := apptest.NewFakeBd(id)
	bd.Claim(id, "mw@cloud2", time.Now().Add(time.Hour))
	return bd
}

func TestAHoldOfAClaimedStoryIsRefusedNamingTheClaimerAndTheFlag(t *testing.T) {
	for _, status := range []string{"deferred", "blocked"} {
		t.Run(status, func(t *testing.T) {
			bd := claimedBd("mw-x.1")
			run := runBdRetry(t, bd, "-C", "/vault", "--actor", "root", "update", "mw-x.1", "--status", status)
			if run.exit == 0 {
				t.Fatalf("a hold of a claimed story exited 0: %q", run.errs.String())
			}
			for _, said := range []string{"mw-x.1", "mw@cloud2", "--over-claim"} {
				if !strings.Contains(run.errs.String(), said) {
					t.Errorf("the refusal should say %q, it said %q", said, run.errs.String())
				}
			}
			if got := bd.Status("mw-x.1"); got != "in_progress" {
				t.Errorf("the story is %s, want it unchanged", got)
			}
			for _, call := range bd.Calls() {
				if strings.Contains(strings.Join(call, " "), "update") {
					t.Errorf("bd update was run: %v", call)
				}
			}
		})
	}
}

func TestAHoldWithEqualsStatusAndShortFlagIsRefusedToo(t *testing.T) {
	for _, args := range [][]string{
		{"update", "mw-x.1", "--status=deferred"},
		{"update", "-s", "blocked", "mw-x.1"},
		{"update", "--title", "t", "mw-x.1", "--status", "deferred"},
	} {
		bd := claimedBd("mw-x.1")
		if run := runBdRetry(t, bd, args...); run.exit == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}

func TestAHoldWithOverClaimHoldsAndWritesTheWhyOnTheBead(t *testing.T) {
	bd := claimedBd("mw-x.1")
	run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred", "--over-claim", "amending the criteria")
	if run.exit != 0 {
		t.Fatalf("exit %d: %q", run.exit, run.errs.String())
	}
	if got := bd.Status("mw-x.1"); got != "deferred" {
		t.Errorf("the story is %s, want deferred", got)
	}
	comments := bd.Comments("mw-x.1")
	if len(comments) != 1 || !strings.Contains(comments[0], "amending the criteria") || !strings.Contains(comments[0], "mw@cloud2") {
		t.Errorf("want one comment with the why and the claimer, got %q", comments)
	}
	for _, call := range bd.Calls() {
		if strings.Contains(strings.Join(call, " "), "--over-claim") {
			t.Errorf("bd was given mw bd's own flag: %v", call)
		}
	}
}

// mw-gq6.2104: the comment of a hold over a claim tells the Builder that a
// finished run will not land the held story.
func TestAHoldOverAClaimSaysAFinishedRunWillNotLand(t *testing.T) {
	bd := claimedBd("mw-x.1")
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred", "--over-claim", "amending the criteria"); run.exit != 0 {
		t.Fatalf("exit %d: %q", run.exit, run.errs.String())
	}
	comments := bd.Comments("mw-x.1")
	if len(comments) != 1 || !strings.Contains(comments[0], "a finished run will not land") || !strings.Contains(comments[0], "mw release mw-x.1") {
		t.Errorf("expected the comment to say a finished run will not land and how to let it, got %q", comments)
	}
}

func TestOverClaimWithEqualsFormAndWithNoReason(t *testing.T) {
	bd := claimedBd("mw-x.1")
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--over-claim=why not", "--status=deferred"); run.exit != 0 || bd.Status("mw-x.1") != "deferred" {
		t.Errorf("exit %d, status %s: %q", run.exit, bd.Status("mw-x.1"), run.errs.String())
	}
	bd = claimedBd("mw-x.1")
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred", "--over-claim", "  "); run.exit == 0 || bd.Status("mw-x.1") != "in_progress" {
		t.Errorf("a blank reason should be refused, exit %d, status %s", run.exit, bd.Status("mw-x.1"))
	}
}

func TestAHoldOfAnUnclaimedStoryAndEveryOtherCallBehaveAsBefore(t *testing.T) {
	bd := apptest.NewFakeBd("mw-x.1", "mw-x.2")
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred"); run.exit != 0 || bd.Status("mw-x.1") != "deferred" {
		t.Errorf("hold of an open story: exit %d, status %s, %q", run.exit, bd.Status("mw-x.1"), run.errs.String())
	}
	if got := len(bd.Calls()); got < 1 {
		t.Fatalf("no calls")
	}
	// A claimed story may be moved to other statuses, and updated for other things.
	bd = claimedBd("mw-x.1")
	for _, args := range [][]string{
		{"update", "mw-x.1", "--status", "closed"},
		{"update", "mw-x.1", "--title", "deferred"},
		{"show", "mw-x.1", "--json"},
		{"comments", "add", "mw-x.1", "hello"},
	} {
		if run := runBdRetry(t, bd, args...); run.exit != 0 {
			t.Errorf("%v exited %d: %q", args, run.exit, run.errs.String())
		}
	}
	if got := bd.Status("mw-x.1"); got != "closed" {
		t.Errorf("the status update did not run, status %s", got)
	}
}

func TestAHoldOfAStoryWhoseClaimLapsedStillRefusesInProgress(t *testing.T) {
	bd := apptest.NewFakeBd("mw-x.1")
	bd.Claim("mw-x.1", "mw@laptop", time.Now().Add(-time.Hour))
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred"); run.exit == 0 {
		t.Errorf("an in-progress story with a lapsed lease was held")
	}
}

func TestAHoldIsNotBlockedWhenTheStoryCannotBeRead(t *testing.T) {
	bd := apptest.NewFakeBd("mw-x.1")
	bd.FailReads(apptest.BdFault{Said: "something odd"})
	if run := runBdRetry(t, bd, "update", "mw-x.1", "--status", "deferred"); run.exit != 0 || bd.Status("mw-x.1") != "deferred" {
		t.Errorf("exit %d, status %s", run.exit, bd.Status("mw-x.1"))
	}
}

// The same flag on mw path set: a re-path of a claimed story.

func TestPathSetOfAClaimedStoryNamesTheFlagAndWithItWritesTheWhy(t *testing.T) {
	tracker := aVaultWithTwoFormulas()
	if err := tracker.ClaimAs("mw-gq6.2", "mw@laptop", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_, err := application.PathSet{Tracker: tracker}.Run(context.Background(), "mw-gq6.2", "", []string{"model=sonnet"})
	if err == nil || !strings.Contains(err.Error(), "in_progress") || !strings.Contains(err.Error(), "--over-claim") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("want a refusal naming the status and --over-claim, got %v", err)
	}
	if detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.2"); detail.Story.Overrides.Model != "" {
		t.Errorf("the path changed: %+v", detail.Story.Overrides)
	}

	if _, err := (application.PathSet{Tracker: tracker, OverClaim: "the Builder is on the wrong model"}).Run(context.Background(), "mw-gq6.2", "", []string{"model=sonnet"}); err != nil {
		t.Fatalf("with --over-claim: %v", err)
	}
	detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.2")
	if detail.Story.Overrides.Model != domain.ModelSonnet {
		t.Errorf("the path was not set: %+v", detail.Story.Overrides)
	}
	comments := tracker.Comments("mw-gq6.2")
	if !strings.Contains(strings.Join(comments, "\n"), "wrong model") {
		t.Errorf("the why is not on the story: %q", comments)
	}
}

func TestPathSetOfAClosedStoryIsRefusedEvenOverClaim(t *testing.T) {
	tracker := aVaultWithTwoFormulas()
	if err := tracker.SetStatus("mw-gq6.2", apptest.StatusClosed); err != nil {
		t.Fatal(err)
	}
	_, err := application.PathSet{Tracker: tracker, OverClaim: "why"}.Run(context.Background(), "mw-gq6.2", "", []string{"model=sonnet"})
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// mw-gq6.2106: a hold or a re-path over a claim is typed into the Builder's live
// session, as mw note --to-builder types its note, and not only written.

// aLiveBuilderSession starts the session of id on a fake runner.
func aLiveBuilderSession(t *testing.T, id string) *apptest.FakeRunner {
	t.Helper()
	runner := apptest.NewFakeRunner()
	if err := runner.Start(context.Background(), application.SessionSpec{
		Name: application.SessionName(id), Command: []string{"claude"},
	}); err != nil {
		t.Fatalf("starting the session: %v", err)
	}
	return runner
}

// runBdRetryTyping runs mw bd with a Typer for host cloud2, where claimedBd claims.
func runBdRetryTyping(t *testing.T, bd *apptest.FakeBd, typer application.BuilderTyper, args ...string) *bdRetryRun {
	t.Helper()
	run := &bdRetryRun{bd: bd}
	run.exit, run.err = application.BdRetry{
		Program: bd, Typer: typer,
		Wait: func(context.Context, time.Duration) error { return nil },
		Out:  &run.out, Err: &run.errs,
	}.Run(context.Background(), args)
	return run
}

func TestAHoldOverAClaimIsTypedIntoTheLiveSession(t *testing.T) {
	bd := claimedBd("mw-x.1")
	runner := aLiveBuilderSession(t, "mw-x.1")
	typer := application.BuilderTyper{Host: "cloud2", Runner: runner}
	run := runBdRetryTyping(t, bd, typer, "update", "mw-x.1", "--status", "deferred", "--over-claim", "amending the criteria")
	if run.exit != 0 {
		t.Fatalf("exit %d: %q", run.exit, run.errs.String())
	}
	typed := runner.Input(application.SessionName("mw-x.1"))
	if len(typed) != 1 || !strings.Contains(typed[0], "a finished run will not land") || !strings.Contains(typed[0], "amending the criteria") ||
		!strings.HasSuffix(typed[0], "\n") || strings.Count(typed[0], "\n") != 1 {
		t.Errorf("want one line saying a finished run will not land, got %q", typed)
	}
}

func TestAHoldOverAClaimOfAStoryOnAnotherHostIsTypedThereByReach(t *testing.T) {
	bd := claimedBd("mw-x.1")
	reach := &reachSpy{}
	typer := application.BuilderTyper{Host: "laptop", Reach: reach}
	if run := runBdRetryTyping(t, bd, typer, "update", "mw-x.1", "--status", "deferred", "--over-claim", "why"); run.exit != 0 {
		t.Fatalf("exit %d: %q", run.exit, run.errs.String())
	}
	if reach.host != "cloud2" || reach.story != "mw-x.1" || !strings.Contains(reach.line, "a finished run will not land") {
		t.Errorf("want the line typed on cloud2, got %+v", reach)
	}
}

func TestAHoldOverAClaimWithNoLiveSessionTypesNothingAndExitsZero(t *testing.T) {
	bd := claimedBd("mw-x.1")
	runner := apptest.NewFakeRunner() // no session started
	typer := application.BuilderTyper{Host: "cloud2", Runner: runner}
	run := runBdRetryTyping(t, bd, typer, "update", "mw-x.1", "--status", "deferred", "--over-claim", "why")
	if run.exit != 0 || bd.Status("mw-x.1") != "deferred" {
		t.Fatalf("exit %d, status %s: %q", run.exit, bd.Status("mw-x.1"), run.errs.String())
	}
	if got := runner.Input(application.SessionName("mw-x.1")); len(got) != 0 {
		t.Errorf("typed into a session that is not there: %q", got)
	}
	if len(bd.Comments("mw-x.1")) != 1 || run.errs.String() != "" {
		t.Errorf("want the comment as before and nothing said, got %q and %q", bd.Comments("mw-x.1"), run.errs.String())
	}
}

func TestAHoldOverAClaimWhoseLineCannotBeTypedSaysSoAndStillLands(t *testing.T) {
	bd := claimedBd("mw-x.1")
	reach := &reachSpy{err: errors.New("ssh: no route")}
	typer := application.BuilderTyper{Host: "laptop", Reach: reach}
	run := runBdRetryTyping(t, bd, typer, "update", "mw-x.1", "--status", "deferred", "--over-claim", "why")
	if run.exit != 0 || bd.Status("mw-x.1") != "deferred" || len(bd.Comments("mw-x.1")) != 1 {
		t.Fatalf("the hold should stand: exit %d, status %s, comments %q", run.exit, bd.Status("mw-x.1"), bd.Comments("mw-x.1"))
	}
	if !strings.Contains(run.errs.String(), "no route") || !strings.Contains(run.errs.String(), "mw-x.1") {
		t.Errorf("want the failure said on stderr, got %q", run.errs.String())
	}
}

func TestPathSetOverClaimIsTypedIntoTheLiveSessionNamingTheKeys(t *testing.T) {
	tracker := aVaultWithTwoFormulas()
	if err := tracker.ClaimAs("mw-gq6.2", "mw@laptop", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	runner := aLiveBuilderSession(t, "mw-gq6.2")
	set := application.PathSet{Tracker: tracker, OverClaim: "wrong model", Typer: application.BuilderTyper{Host: "laptop", Runner: runner}}
	if _, err := set.Run(context.Background(), "mw-gq6.2", "", []string{"model=sonnet", "effort=high"}); err != nil {
		t.Fatalf("with --over-claim: %v", err)
	}
	typed := runner.Input(application.SessionName("mw-gq6.2"))
	if len(typed) != 1 || !strings.Contains(typed[0], "model") || !strings.Contains(typed[0], "effort") || !strings.Contains(typed[0], "wrong model") {
		t.Errorf("want one line naming the keys changed, got %q", typed)
	}
}

func TestPathSetOverClaimWithNoLiveSessionTypesNothingAndFailureIsSaid(t *testing.T) {
	tracker := aVaultWithTwoFormulas()
	if err := tracker.ClaimAs("mw-gq6.2", "mw@laptop", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	runner := apptest.NewFakeRunner()
	set := application.PathSet{Tracker: tracker, OverClaim: "why", Typer: application.BuilderTyper{Host: "laptop", Runner: runner}}
	if _, err := set.Run(context.Background(), "mw-gq6.2", "", []string{"model=sonnet"}); err != nil {
		t.Fatalf("with no session: %v", err)
	}
	if got := runner.Input(application.SessionName("mw-gq6.2")); len(got) != 0 {
		t.Errorf("typed into a session that is not there: %q", got)
	}

	var errs bytes.Buffer
	reach := &reachSpy{err: errors.New("ssh: no route")}
	set = application.PathSet{Tracker: tracker, OverClaim: "why", Err: &errs, Typer: application.BuilderTyper{Host: "vps", Reach: reach}}
	if _, err := set.Run(context.Background(), "mw-gq6.2", "", []string{"model=opus"}); err != nil {
		t.Fatalf("a line that cannot be typed is no error: %v", err)
	}
	if detail, _ := tracker.ShowStory(context.Background(), "mw-gq6.2"); detail.Story.Overrides.Model != domain.ModelOpus {
		t.Errorf("the path should stand: %+v", detail.Story.Overrides)
	}
	if !strings.Contains(errs.String(), "no route") {
		t.Errorf("want the failure said on stderr, got %q", errs.String())
	}
}

// mw-gq6.2340: the other two writes of 'hold, amend, un-hold' are refused on a
// claimed story too: setting it open, and rewriting its acceptance.

func TestBdRefusesToReopenOrAmendAClaimedStory(t *testing.T) {
	spellings := map[string][]string{
		"--status open":            {"--status", "open"},
		"--status=open":            {"--status=open"},
		"-s open":                  {"-s", "open"},
		"-sopen":                   {"-sopen"},
		"-s=open":                  {"-s=open"},
		"-qsopen":                  {"-qsopen"},
		"-qs open":                 {"-qs", "open"},
		"--acceptance":             {"--acceptance", "new text"},
		"--acceptance=":            {"--acceptance=new text"},
		"--acceptance-criteria":    {"--acceptance-criteria", "new text"},
		"--acceptance-criteria=":   {"--acceptance-criteria=new text"},
		"--acceptance of nothing":  {"--acceptance="},
		"--acceptance with a dash": {"--acceptance", "-- none --"},
	}
	amends := func(name string) bool { return strings.HasPrefix(name, "--acceptance") }
	ran := func(bd *apptest.FakeBd) (updates [][]string) {
		for _, call := range bd.Calls() {
			for _, arg := range call {
				if arg == "update" {
					updates = append(updates, call)
					break
				}
			}
		}
		return updates
	}

	for name, flags := range spellings {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"-C", "/vault", "update", "mw-x.1"}, flags...)

			bd := claimedBd("mw-x.1")
			run := runBdRetry(t, bd, args...)
			if held := runBdRetry(t, claimedBd("mw-x.1"), "update", "mw-x.1", "--status", "deferred"); run.exit != held.exit {
				t.Errorf("exit %d, a refused hold exits %d", run.exit, held.exit)
			}
			said := []string{"mw-x.1", "mw@cloud2", "nothing was written", `--over-claim "<why>"`}
			if amends(name) {
				said = append(said, "mw note mw-x.1 --to-builder")
			}
			for _, want := range said {
				if !strings.Contains(run.errs.String(), want) {
					t.Errorf("the refusal should say %q, it said %q", want, run.errs.String())
				}
			}
			if got := ran(bd); len(got) != 0 {
				t.Errorf("bd update was run: %v", got)
			}

			bd = claimedBd("mw-x.1")
			over := append(append([]string(nil), args...), "--over-claim", "the criteria were wrong")
			if run := runBdRetry(t, bd, over...); run.exit != 0 {
				t.Fatalf("with --over-claim: exit %d: %q", run.exit, run.errs.String())
			}
			if got := ran(bd); len(got) != 1 || strings.Join(got[0], "\x00") != strings.Join(args, "\x00") {
				t.Errorf("want bd run once with %q, got %q", args, got)
			}
			comments := bd.Comments("mw-x.1")
			if len(comments) != 1 || !strings.HasPrefix(comments[0], application.OverClaimPrefix) ||
				!strings.Contains(comments[0], "the criteria were wrong") || !strings.Contains(comments[0], "mw@cloud2") {
				t.Errorf("want one comment with the why and the claimer, got %q", comments)
			}

			bd = claimedBd("mw-x.1")
			blank := append(append([]string(nil), args...), "--over-claim", " ")
			if run := runBdRetry(t, bd, blank...); run.exit == 0 || len(ran(bd)) != 0 {
				t.Errorf("--over-claim with no reason should be refused: exit %d, ran %v", run.exit, ran(bd))
			}

			closed := apptest.NewFakeBd("mw-x.1")
			if run := runBdRetry(t, closed, "close", "mw-x.1"); run.exit != 0 {
				t.Fatalf("closing: exit %d", run.exit)
			}
			for state, bd := range map[string]*apptest.FakeBd{"unclaimed": apptest.NewFakeBd("mw-x.1"), "closed": closed} {
				if run := runBdRetry(t, bd, args...); run.exit != 0 || len(ran(bd)) != 1 || run.errs.String() != "" {
					t.Errorf("%s: exit %d, ran %v, said %q", state, run.exit, ran(bd), run.errs.String())
				}
			}
		})
	}

	t.Run("other writes are not guarded", func(t *testing.T) {
		for _, args := range [][]string{
			{"update", "mw-x.1", "--title", "open"},
			{"update", "mw-x.1", "--notes", "--acceptance"},
			{"update", "mw-x.1", "--set-metadata", "attempts=0"},
			{"update", "mw-x.1", "--add-label", "x"},
			{"update", "mw-x.1", "-d", "-s", "--priority", "1"},
			{"update", "mw-x.1", "-ds", "open"},
			{"update", "mw-x.1", "--status", "in_progress"},
		} {
			bd := claimedBd("mw-x.1")
			if run := runBdRetry(t, bd, args...); run.exit != 0 || len(ran(bd)) != 1 {
				t.Errorf("%v: exit %d, ran %v, said %q", args, run.exit, ran(bd), run.errs.String())
			}
		}
	})
}
