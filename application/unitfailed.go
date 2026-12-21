package application

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// UnitFailedSeat is the seat the failure mail is signed by, as the unit
// mw-unit-failed@.service has always sent it: doctor@<host>.
const UnitFailedSeat = "doctor"

// UnitFailure is the first of what may become two failures in a row of one unit:
// when its mail was asked for, and the last lines of the unit's journal then.
type UnitFailure struct {
	At time.Time

	// MailedAt is when the Mayor was last mailed of this run of failures; zero
	// when none was. A failure kept with it is a fault that lasts: no further
	// failure mails until UnitFailedReminder has passed since, or a clean run
	// has come between.
	MailedAt time.Time

	Journal string
}

// UnitFailedReminder is how long after its last mail a unit that still fails
// with no clean run between is mailed again.
const UnitFailedReminder = 24 * time.Hour

// UnitSystem is what UnitFailed asks the init system about a unit. The adapter
// is systemctl and journalctl (infrastructure/doctor/unitfailed.go); a fake
// stands in for tests.
type UnitSystem interface {
	// RunByTimer says whether a timer starts the unit: a unit started by hand
	// or by another unit is not one a later run would follow.
	RunByTimer(ctx context.Context, unit string) (bool, error)

	// JournalTail is the last lines of the unit's journal.
	JournalTail(ctx context.Context, unit string) (string, error)

	// FailedRun is the unit's latest run, the one that has just failed: its
	// invocation id (systemctl show -p InvocationID) and what the run printed
	// (the journal's _SYSTEMD_INVOCATION_ID lines, not systemd's own). An error
	// when either cannot be read.
	FailedRun(ctx context.Context, unit string) (UnitRun, error)

	// RanCleanSince says whether the unit had a run that ended clean after
	// since.
	RanCleanSince(ctx context.Context, unit string, since time.Time) (bool, error)
}

// UnitFailures keeps, per unit, the one failure that has not yet been followed
// by a second or by a clean run.
type UnitFailures interface {
	// Load reports the failure kept for a unit; ok is false when none is.
	Load(ctx context.Context, unit string) (failure UnitFailure, ok bool, err error)

	// Save keeps a unit's failure, replacing any kept.
	Save(ctx context.Context, unit string, failure UnitFailure) error

	// Clear forgets a unit's failure; clearing none is not an error.
	Clear(ctx context.Context, unit string) error
}

// UnitFailed is what runs when a unit ends in failure
// (contrib/systemd/mw-unit-failed@.service). A unit a timer runs often fails
// once and is clean on its next run, so the first failure is only kept; a
// second, with no clean run between, is mailed to the Mayor with the unit, the
// count and the command that prints its journal (not the journal), and a clean
// run in between starts the count again. After that mail the failure is kept
// marked as mailed: a unit that goes on failing with no clean run is not mailed
// again until UnitFailedReminder has passed since the last mail. A unit no
// timer runs is mailed at once, as every failure was before.
type UnitFailed struct {
	Units    UnitSystem
	Failures UnitFailures
	Mailbox  Mailbox

	// Host is this host's name, in the mail's subject and the seat that signs it.
	Host string

	// Now reads the clock; nil reads the real one.
	Now func() time.Time

	// Out says what was done, in one line; nil prints nothing.
	Out io.Writer
}

// UnitFailedOutcome says what Run did.
type UnitFailedOutcome int

const (
	// UnitFailureKept: a timer unit's first failure was recorded, no mail sent.
	UnitFailureKept UnitFailedOutcome = iota
	// UnitFailureMailed: the Mayor was mailed.
	UnitFailureMailed
)

// Run handles the failure of unit. A record or a systemd answer that cannot be
// read never holds a mail back: the Mayor is told at once, which is all the
// unit did before there was a count.
func (u UnitFailed) Run(ctx context.Context, unit string) (UnitFailedOutcome, error) {
	unit = strings.TrimSpace(unit)
	if unit == "" || strings.ContainsAny(unit, "/\\") {
		return UnitFailureKept, fmt.Errorf("unit-failed needs the name of a unit, not %q", unit)
	}
	now := time.Now
	if u.Now != nil {
		now = u.Now
	}
	at := now()
	journal := u.journal(ctx, unit)

	timer, err := u.Units.RunByTimer(ctx, unit)
	if err != nil || !timer {
		// Nothing says a later run is coming: tell now. Nothing is kept.
		u.forget(ctx, unit)
		return UnitFailureMailed, u.mail(ctx, unit, fmt.Sprintf("unit failed: %s on %s", unit, u.Host), u.oneFailureBody(ctx, unit, journal))
	}

	first, kept, err := u.Failures.Load(ctx, unit)
	if err != nil {
		u.say("%s: cannot read the failure kept for it (%v); telling the Mayor\n", unit, err)
		return UnitFailureMailed, u.mail(ctx, unit, fmt.Sprintf("unit failed: %s on %s", unit, u.Host), u.oneFailureBody(ctx, unit, journal))
	}
	if kept {
		clean, err := u.Units.RanCleanSince(ctx, unit, first.At)
		if err != nil {
			// Cannot tell whether it was clean between: two failures is
			// enough to tell the Mayor.
			clean = false
		}
		if !clean {
			return u.stillFailing(ctx, unit, first, at)
		}
	}

	if err := u.Failures.Save(ctx, unit, UnitFailure{At: at, Journal: journal}); err != nil {
		u.say("%s: cannot keep this failure (%v); telling the Mayor\n", unit, err)
		return UnitFailureMailed, u.mail(ctx, unit, fmt.Sprintf("unit failed: %s on %s", unit, u.Host), u.oneFailureBody(ctx, unit, journal))
	}
	u.say("%s failed once; recorded, no mail until it fails again without a clean run between\n", unit)
	return UnitFailureKept, nil
}

// stillFailing handles a failure that follows a kept one with no clean run
// between. Not yet mailed: this is the second, and the Mayor is told. Mailed
// already: the fault lasts, and the Mayor is told again only when
// UnitFailedReminder has passed since the last mail; the first failure's time
// stays, so a clean run since it is still what ends the run of failures.
func (u UnitFailed) stillFailing(ctx context.Context, unit string, first UnitFailure, at time.Time) (UnitFailedOutcome, error) {
	if !first.MailedAt.IsZero() && at.Sub(first.MailedAt) < UnitFailedReminder {
		u.say("%s failed again; the Mayor was mailed at %s, no mail until %s or a clean run\n",
			unit, first.MailedAt.UTC().Format(time.RFC3339), first.MailedAt.Add(UnitFailedReminder).UTC().Format(time.RFC3339))
		return UnitFailureKept, nil
	}
	// The mail names the unit, the count, the lines of the failed run that say
	// why and the command that prints that run, and does not carry the log: it
	// was most of the mail's size.
	run, runErr := u.Units.FailedRun(ctx, unit)
	why := saidWhyPart(run, unit, runErr) + "\n"
	command := FailedRunCommand(run, unit, runErr)
	subject := fmt.Sprintf("unit failed twice in a row: %s on %s", unit, u.Host)
	body := fmt.Sprintf("%s failed 2 times in a row on %s: at %s and at %s.\n%s\nThe log: %s",
		unit, u.Host, first.At.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339), why, command)
	if !first.MailedAt.IsZero() {
		subject = fmt.Sprintf("unit still failing: %s on %s", unit, u.Host)
		body = fmt.Sprintf("%s has failed with no clean run since %s on %s; the last mail of it was at %s, this one at %s.\n%s\nThe log: %s",
			unit, first.At.UTC().Format(time.RFC3339), u.Host, first.MailedAt.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339), why, command)
	}
	// A fault that lasts is mailed once, then once a day: the failure is kept,
	// marked as mailed, in place of forgotten.
	first.MailedAt = at
	if err := u.Failures.Save(ctx, unit, first); err != nil {
		u.say("%s: cannot keep the mark that the Mayor was mailed (%v)\n", unit, err)
	}
	return UnitFailureMailed, u.mail(ctx, unit, subject, body)
}

// UnitFailedLogLines is how many lines of a unit's journal the command of
// JournalCommand prints.
const UnitFailedLogLines = 40

// JournalCommand is the command that prints the end of a unit's journal, run on
// the host that mailed it: what a mail holds when the failed run's invocation
// id could not be read.
func JournalCommand(unit string) string {
	return fmt.Sprintf("journalctl --user -u %s -n %d --no-pager", unit, UnitFailedLogLines)
}

func (u UnitFailed) journal(ctx context.Context, unit string) string {
	text, err := u.Units.JournalTail(ctx, unit)
	if err != nil {
		return fmt.Sprintf("(the journal could not be read: %v)\n%s", err, text)
	}
	return text
}

// oneFailureBody is the mail of a failure told at once: the end of the unit's
// journal, the lines of the failed run that say why, and the command that
// prints that run.
func (u UnitFailed) oneFailureBody(ctx context.Context, unit, journal string) string {
	run, runErr := u.Units.FailedRun(ctx, unit)
	return fmt.Sprintf("%s\n\n%s\n\nThe log: %s", journal, saidWhyPart(run, unit, runErr), FailedRunCommand(run, unit, runErr))
}

func (u UnitFailed) forget(ctx context.Context, unit string) {
	if err := u.Failures.Clear(ctx, unit); err != nil {
		u.say("%s: cannot forget the failure kept for it: %v\n", unit, err)
	}
}

func (u UnitFailed) mail(ctx context.Context, unit, subject, body string) error {
	if strings.TrimSpace(body) == "" {
		body = NoBody
	}
	id, err := u.Mailbox.Send(ctx, NewMessage{
		From:    SeatIdentity(UnitFailedSeat, u.Host),
		To:      MayorMailbox,
		Subject: subject,
		Body:    body,
	})
	if err != nil {
		return err
	}
	u.say("%s -> %s\n", id, MayorMailbox)
	return nil
}

func (u UnitFailed) say(format string, args ...any) {
	if u.Out != nil {
		fmt.Fprintf(u.Out, format, args...)
	}
}
