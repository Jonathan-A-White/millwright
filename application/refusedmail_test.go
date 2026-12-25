package application_test

import (
	"context"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2182, sweep: two hosts' doctors that both read what the Mayor was
// mailed of the stories refused open before either writes it mail him once
// (seen 2026-12-25 09:12Z, from the laptop and the yoga).
func TestTwoHostsThatReadBeforeEitherWritesMailARefusedStoryOnce(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	mailbox := apptest.NewFakeMailbox()
	refusedCheck := func(host string) *application.StarvedRigCheck {
		c := aStarvedRigCheckOnHost(host, statusNow, tracker, mailbox)
		c.Alarms = func(context.Context) ([]application.DamperAlarm, error) { return nil, nil }
		c.Refused = func(context.Context) ([]application.DamperAlarm, error) {
			return []application.DamperAlarm{{Text: "mw-1 refused open", Identity: "mw-1", Beads: []string{"mw-1"}}}, nil
		}
		return c
	}
	checks := []*application.StarvedRigCheck{refusedCheck("laptop"), refusedCheck("yoga")}
	for _, err := range atOnce(tracker, application.StarvedRefusedMailedKey, checks, func(c *application.StarvedRigCheck) error {
		if verdict, reason := c.Probe(ctx); verdict != application.DoctorOK {
			t.Errorf("%s: expected an ok probe, got %v %q", c.Host, verdict, reason)
		}
		return nil
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if inbox := mailsToTheMayor(t, mailbox); len(inbox) != 1 {
		t.Fatalf("expected one mail for the one refused story two hosts saw at once, got %d: %+v", len(inbox), inbox)
	}
}
