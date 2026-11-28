package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// unitFailedRig is a doctor's unit-failed with a clock the test moves.
type unitFailedRig struct {
	units    *apptest.FakeUnitSystem
	failures *apptest.FakeUnitFailures
	mailbox  *apptest.FakeMailbox
	now      time.Time
}

func newUnitFailedRig(unit string, timer bool) *unitFailedRig {
	units := apptest.NewFakeUnitSystem()
	units.SetTimer(unit, timer)
	return &unitFailedRig{
		units:    units,
		failures: apptest.NewFakeUnitFailures(),
		mailbox:  apptest.NewFakeMailbox(),
		now:      time.Date(2026, 11, 28, 19, 4, 0, 0, time.UTC),
	}
}

// fail is one failure of the unit, after the clock moved by after.
func (r *unitFailedRig) fail(t *testing.T, unit string, after time.Duration) {
	t.Helper()
	r.now = r.now.Add(after)
	_, err := application.UnitFailed{
		Units: r.units, Failures: r.failures, Mailbox: r.mailbox, Host: "laptop",
		Now: func() time.Time { return r.now },
	}.Run(context.Background(), unit)
	if err != nil {
		t.Fatalf("unit-failed: %v", err)
	}
}

func (r *unitFailedRig) clean(unit string, after time.Duration) {
	r.now = r.now.Add(after)
	r.units.RanClean(unit, r.now)
}

func (r *unitFailedRig) mails(t *testing.T, want int) {
	t.Helper()
	sent, err := r.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != want {
		t.Fatalf("the Mayor has %d mails, want %d", len(sent), want)
	}
}

const usageUnit = "mw-usage-read.service"

func TestUnitFailedMailsALastingFaultOnceNotOnEverySecondFailure(t *testing.T) {
	r := newUnitFailedRig(usageUnit, true)
	for i := 0; i < 4; i++ {
		r.fail(t, usageUnit, 30*time.Minute)
	}
	r.mails(t, 1)
}

func TestUnitFailedRemindsOnceADayWhileItGoesOnFailing(t *testing.T) {
	r := newUnitFailedRig(usageUnit, true)
	r.fail(t, usageUnit, 30*time.Minute)
	r.fail(t, usageUnit, 30*time.Minute) // the mail
	r.mails(t, 1)

	r.fail(t, usageUnit, 23*time.Hour) // 23h after the mail: still quiet
	r.mails(t, 1)
	r.fail(t, usageUnit, time.Hour+time.Minute) // 24h after the mail
	r.mails(t, 2)

	r.fail(t, usageUnit, 12*time.Hour)
	r.fail(t, usageUnit, 11*time.Hour) // 23h after the reminder
	r.mails(t, 2)
	r.fail(t, usageUnit, 61*time.Minute) // 24h after the reminder
	r.mails(t, 3)
}

func TestUnitFailedMailsAgainWhenTwoFailuresFollowACleanRun(t *testing.T) {
	r := newUnitFailedRig(usageUnit, true)
	r.fail(t, usageUnit, 30*time.Minute)
	r.fail(t, usageUnit, 30*time.Minute)
	r.fail(t, usageUnit, 30*time.Minute)
	r.mails(t, 1)

	r.clean(usageUnit, 10*time.Minute)
	r.fail(t, usageUnit, 10*time.Minute) // the first of a new pair
	r.mails(t, 1)
	r.fail(t, usageUnit, 30*time.Minute)
	r.mails(t, 2)
	r.fail(t, usageUnit, 30*time.Minute) // and quiet again
	r.mails(t, 2)
}

func TestUnitFailedMailsAUnitNoTimerRunsOnEveryFailure(t *testing.T) {
	const unit = "mw-view-follow.service"
	r := newUnitFailedRig(unit, false)
	for i := 0; i < 4; i++ {
		r.fail(t, unit, 30*time.Minute)
	}
	r.mails(t, 4)
}

func TestUnitFailedKeepsTheMailedFailureWithWhenItWasMailed(t *testing.T) {
	r := newUnitFailedRig(usageUnit, true)
	r.fail(t, usageUnit, 30*time.Minute)
	first := r.now
	r.fail(t, usageUnit, 30*time.Minute)
	got, ok, err := r.failures.Load(context.Background(), usageUnit)
	if err != nil || !ok {
		t.Fatalf("the failure was not kept after the mail: %v, %v", ok, err)
	}
	if !got.At.Equal(first) || !got.MailedAt.Equal(r.now) {
		t.Errorf("kept %+v, want At %v and MailedAt %v", got, first, r.now)
	}
}
