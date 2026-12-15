package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2015: two hosts ran a rig's after-landing deploy for one landing at once
// and their rsync --delete runs into the same target raced. The rig's deploy is
// one at a time across hosts.

func aDeployClaim(tracker *apptest.FakeTracker, host string, k *slotClock) application.DeployClaim {
	k.renew = slotTTL / 3
	return application.DeployClaim{Notes: tracker, Host: host, TTL: slotTTL, Settle: slotSettle, Poll: slotPoll, Now: k.Now, Wait: k.Wait}
}

const posternAtTip = "bfd385cbbbbbbbb"

// Host A holds the deploy of postern; host B's self-update brings its checkout
// level at C: B does not run the line, and says whose deploy it is.
func TestAfterLandingOfARigAnotherHostIsDeployingIsNotRunByTheSelfUpdate(t *testing.T) {
	tracker, k := apptest.NewFakeTracker(), newSlotClock()
	update, postern, after, built := aHomeWithPostern(t, "desktop")
	update.Claim = aDeployClaim(tracker, "desktop", k)

	other := aDeployClaim(tracker, "cloud14", k).Take(context.Background(), "postern", "mw land on cloud14")
	if other.Holding == nil {
		t.Fatalf("expected the other host to take the claim, got %+v", other)
	}
	defer other.Holding.Release(context.Background())

	notes := strings.Join(update.Run(context.Background()), "\n")
	if after.runs["postern"] != 0 {
		t.Fatalf("expected no run of the line while cloud14 deploys, it ran %d times; notes %q", after.runs["postern"], notes)
	}
	if postern.head != posternAtTip {
		t.Errorf("expected the checkout brought level all the same, got %s", postern.head)
	}
	for _, want := range []string{"self-update: postern", "cloud14 is deploying postern", "not run"} {
		if !strings.Contains(notes, want) {
			t.Errorf("expected %q in %q", want, notes)
		}
	}
	if built["postern.deployed"] == posternAtTip {
		t.Errorf("expected the deployed mark left behind the commit nobody here deployed, got %q", built["postern.deployed"])
	}
}

// The other host finished: its deploy of C is on record, so the next tick sets
// the mark to C without running the line.
func TestAfterLandingOfACommitAnotherHostAlreadyDeployedIsNotRunAgain(t *testing.T) {
	tracker, k := apptest.NewFakeTracker(), newSlotClock()
	update, _, after, built := aHomeWithPostern(t, "desktop")
	update.Claim = aDeployClaim(tracker, "desktop", k)
	if said := aDeployClaim(tracker, "cloud14", k).Record(context.Background(), "postern", posternAtTip); said != "" {
		t.Fatal(said)
	}

	notes := strings.Join(update.Run(context.Background()), "\n")
	if after.runs["postern"] != 0 {
		t.Fatalf("expected no run of a commit cloud14 deployed, it ran %d times; notes %q", after.runs["postern"], notes)
	}
	if want := "already deployed by cloud14"; !strings.Contains(notes, want) {
		t.Errorf("expected %q in %q", want, notes)
	}
	if built["postern.deployed"] != posternAtTip {
		t.Errorf("expected the deployed mark set to %s, got %q", posternAtTip, built["postern.deployed"])
	}
	if again := update.Run(context.Background()); len(again) != 0 {
		t.Errorf("expected nothing more said on the next tick, got %q", again)
	}
}

// No other host is deploying and the mark is behind: the self-update deploys as it
// always did, holds the claim while it runs, gives it back and records the commit.
func TestAfterLandingWithNoOtherHostDeployingStillRunsAndRecordsTheCommit(t *testing.T) {
	tracker, k := apptest.NewFakeTracker(), newSlotClock()
	update, _, after, built := aHomeWithPostern(t, "desktop")
	update.Claim = aDeployClaim(tracker, "desktop", k)

	notes := strings.Join(update.Run(context.Background()), "\n")
	if after.runs["postern"] != 1 || built["postern.deployed"] != posternAtTip {
		t.Fatalf("expected one run and the mark set, ran %d, mark %q; notes %q", after.runs["postern"], built["postern.deployed"], notes)
	}
	if want := "deployed by the home"; !strings.Contains(notes, want) {
		t.Errorf("expected %q in %q", want, notes)
	}
	if held, err := tracker.Note(context.Background(), application.DeployClaimKey("postern")); err != nil || strings.TrimSpace(held) != "" {
		t.Errorf("expected the claim given back, got %q (%v)", held, err)
	}
	if commit, host := aDeployClaim(tracker, "x", k).Deployed(context.Background(), "postern"); commit != posternAtTip || host != "desktop" {
		t.Errorf("expected the deploy recorded for the other hosts, got %q by %q", commit, host)
	}
}

// mw after-landing by hand waits for another host's deploy, then runs once.
func TestAfterLandingByHandWaitsForAnotherHostsDeployThenRuns(t *testing.T) {
	tracker, k := apptest.NewFakeTracker(), newSlotClock()
	dir := t.TempDir()
	after := &rigCommands{commands: map[string]string{"postern": "make deploy"}}
	var out strings.Builder
	run := application.AfterLandingRun{
		AfterLanding: after,
		Rigs:         map[string]string{"postern": dir},
		Host:         "desktop",
		Checkout:     &fakeCheckout{head: posternAtTip, tip: posternAtTip},
		Built:        fakeBuilt{},
		Claim:        aDeployClaim(tracker, "desktop", k),
		Out:          &out,
	}
	other := aDeployClaim(tracker, "cloud14", k).Take(context.Background(), "postern", "mw land on cloud14")
	if other.Holding == nil {
		t.Fatalf("expected the other host to take the claim, got %+v", other)
	}
	polls := 0
	k.paused = func(d time.Duration) {
		if d != slotPoll {
			return
		}
		if polls++; after.runs["postern"] != 0 {
			t.Errorf("the line ran while cloud14 still deployed")
		}
		other.Holding.Release(context.Background())
	}

	if err := run.Run(context.Background(), "postern"); err != nil {
		t.Fatal(err)
	}
	if polls == 0 || after.runs["postern"] != 1 {
		t.Fatalf("expected one wait for cloud14 and one run, got %d polls, %d runs; said %q", polls, after.runs["postern"], out.String())
	}
	if want := "waited"; !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "cloud14's deploy of postern") {
		t.Errorf("expected the wait for cloud14's deploy said, got %q", out.String())
	}
}
