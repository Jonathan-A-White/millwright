package application

import (
	"context"
	"strings"
	"testing"
	"time"
)

// claimNotes is a tracker's key-value store, in memory.
type claimNotes map[string]string

func (n claimNotes) Note(_ context.Context, key string) (string, error) { return n[key], nil }
func (n claimNotes) SetNote(_ context.Context, key, value string) error {
	n[key] = value
	return nil
}
func (n claimNotes) ClearNote(_ context.Context, key string) error {
	delete(n, key)
	return nil
}

// mw-gq6.2015: a landing's deploy waits for another host's deploy of the rig, then
// runs once, and records the commit it put live for the other hosts.
func TestAfterLandingOfALandingWaitsForAnotherHostsDeployOfTheRig(t *testing.T) {
	notes := claimNotes{}
	now := time.Date(2026, 12, 15, 17, 4, 0, 0, time.UTC)
	// A holding's renewal waits a third of the lease's life: it waits for its release.
	renewal := func(ctx context.Context, d time.Duration) (bool, error) {
		if d != DeployClaimTTL/3 {
			return false, nil
		}
		<-ctx.Done()
		return true, ctx.Err()
	}
	other := DeployClaim{Notes: notes, Host: "desktop", Now: func() time.Time { return now }, Wait: func(ctx context.Context, d time.Duration) error {
		_, err := renewal(ctx, d)
		return err
	}}
	got := other.Take(context.Background(), "lampas", "mw land on desktop")
	if got.Holding == nil {
		t.Fatalf("expected the claim taken, got %+v", got)
	}
	deploy := &fakeDeploy{}
	polled := 0
	claim := DeployClaim{Notes: notes, Host: "laptop", Now: func() time.Time { return now }, Wait: func(ctx context.Context, d time.Duration) error {
		if waited, err := renewal(ctx, d); waited {
			return err
		}
		now = now.Add(d)
		if d == CrossSlotPoll {
			if polled++; deploy.ran != 0 {
				t.Errorf("the line ran while desktop still deployed")
			}
			got.Holding.Release(context.Background())
		}
		return nil
	}}
	n := Next{AfterLanding: deploy, Tracker: &smokeComments{}, Host: "laptop", Deployed: markedBuilt{}, DeployClaim: claim}
	c := &closeOut{id: "mw-1.1", target: "main", rigDir: "/rigs/lampas"}
	c.path.Rig = "lampas"
	report := &NextReport{Rig: Advanced{Moved: true}, Landed: true}
	report.How.Commit = "abc1234def"

	n.afterLanding(context.Background(), c, report)

	if polled == 0 || deploy.ran != 1 {
		t.Fatalf("expected a wait for desktop's deploy and one run, got %d polls, %d runs", polled, deploy.ran)
	}
	if said := strings.Join(report.Notes, "\n"); !strings.Contains(said, "desktop's deploy of lampas") {
		t.Errorf("expected the wait said in the notes, got %q", said)
	}
	if commit, host := claim.Deployed(context.Background(), "lampas"); commit != "abc1234def" || host != "laptop" {
		t.Errorf("expected the deploy recorded, got %q by %q", commit, host)
	}
	if held := notes[DeployClaimKey("lampas")]; held != "" {
		t.Errorf("expected the claim given back, got %q", held)
	}
}
