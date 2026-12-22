package steps

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// queuedClock is how the report writes a time of a queued story, as these
// steps expect to read it.
const queuedClock = "2006-01-02 15:04Z"

// registerStatusQueuedSteps registers the steps of the scenarios about stories
// queued for batch landing (mw-gq6.604).
func registerStatusQueuedSteps(ctx *godog.ScenarioContext, c *statusContext) {
	ctx.Given(`^the rig "([^"]*)" lands in batches every (\d+) minutes$`, c.theRigLandsInBatchesEvery)
	ctx.Given(`^the status story "([^"]*)" was queued for batch landing (\d+) minutes ago$`, c.theStoryWasQueuedMinutesAgo)
	ctx.Given(`^the batch running took "([^"]*)" as its batch 1067$`, c.theBatchRunningTookTheStory)
	ctx.Given(`^a batch-land job for the rig "([^"]*)" began running (\d+) minutes ago$`, c.aBatchLandJobBeganRunning)
	ctx.Given(`^the batch-land job ended$`, c.theBatchLandJobEnded)
	ctx.Given(`^the follower restarted and ran the batch-land job again$`, c.theFollowerRestartedTheBatchLandJob)
	ctx.Given(`^(\d+) other events were written since$`, c.otherEventsWrittenSince)
	ctx.Then(`^reading status scanned fewer than (\d+) events of the log$`, c.statusScannedFewerThan)
	ctx.Then(`^the report says "([^"]*)" is queued for batch landing since (\d+) minutes ago$`, c.theReportSaysQueuedSince)
	ctx.Then(`^the report says "([^"]*)" is in batch 1067, running since (\d+) minutes ago$`, c.theReportSaysInTheBatchSince)
	ctx.Given(`^a landing of the rig "([^"]*)" is running$`, c.aLandingIsRunning)
	ctx.Given(`^the host's gate lock is held by "([^"]*)"$`, c.theGateLockIsHeldBy)
	ctx.Then(`^the report says "([^"]*)" is waiting for the gate held by "([^"]*)"$`, c.theReportSaysWaitingForTheGate)
	ctx.Then(`^the report says "([^"]*)" is landing in a batch now$`, c.theReportSaysLandingNow)
	ctx.Given(`^the batch of the rig "([^"]*)" is landing on "([^"]*)"$`, c.theBatchIsLandingOn)
	ctx.Given(`^the batch of the rig "([^"]*)" was landing on "([^"]*)" until (\d+) minutes ago$`, c.theBatchWasLandingOnUntil)
	ctx.Then(`^the report says "([^"]*)" has its batch landing on "([^"]*)"$`, c.theReportSaysBatchLandingOn)
	ctx.Then(`^the report does not say "([^"]*)" has its batch landing on "([^"]*)"$`, c.theReportDoesNotSayBatchLandingOn)
	ctx.Then(`^the report does not say "([^"]*)" is waiting for the gate held by "([^"]*)"$`, c.theReportDoesNotSayWaitingForTheGate)
	ctx.Then(`^the report says "([^"]*)" is queued too long$`, c.theReportSaysQueuedTooLong)
	ctx.Then(`^the report does not say any story is queued too long$`, c.theReportSaysNoQueuedTooLong)
	ctx.Then(`^the report does not call any story stranded$`, c.theReportCallsNoneStranded)
	ctx.Then(`^the report calls "([^"]*)" stranded$`, c.theReportCallsStranded)
	ctx.Then(`^the report says "([^"]*)" is refused and kept, waiting on the Mayor$`, c.theReportSaysKeptRefused)
}

func (c *statusContext) theRigLandsInBatchesEvery(rig, minutes string) error {
	var every int
	if _, err := fmt.Sscanf(minutes, "%d", &every); err != nil {
		return fmt.Errorf("the minutes %q are not a number: %w", minutes, err)
	}
	c.epicRules.Require(rig, domain.EpicRequirements{Landing: domain.LandingSettings{
		Mode:       domain.LandingBatch,
		BatchEvery: time.Duration(every) * time.Minute,
	}})
	return nil
}

func (c *statusContext) minutesAgo(minutes string) (time.Time, error) {
	var n int
	if _, err := fmt.Sscanf(minutes, "%d", &n); err != nil {
		return time.Time{}, fmt.Errorf("the minutes %q are not a number: %w", minutes, err)
	}
	return c.now.Add(-time.Duration(n) * time.Minute), nil
}

// theStoryWasQueuedMinutesAgo records a story as mw next does when it queues
// one: run=queued and the time it was queued.
func (c *statusContext) theStoryWasQueuedMinutesAgo(id, minutes string) error {
	at, err := c.minutesAgo(minutes)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if err := c.tracker.SetStoryState(ctx, id, application.RunState, application.RunQueued, "queued by the test"); err != nil {
		return err
	}
	return c.tracker.SetStoryMetadata(ctx, id, map[string]string{application.QueuedAtField: at.UTC().Format(time.RFC3339)})
}

// aBatchLandJobBeganRunning leaves the two events the follower's batch-land
// job writes when it springs: scheduled, naming the rig, and running.
func (c *statusContext) aBatchLandJobBeganRunning(rig, minutes string) error {
	at, err := c.minutesAgo(minutes)
	if err != nil {
		return err
	}
	if c.log == nil {
		c.log = &apptest.FakeEventLog{}
	}
	actor := application.BatchLandJobName + "@" + statusHost
	_, err = c.log.Append(context.Background(), []events.Event{
		{Ts: at, Kind: events.KindJob, Lane: events.LaneNormal, Actor: actor, To: events.JobScheduled, Detail: fmt.Sprintf("landing of %s (3 queued)", rig)},
		{Ts: at, Kind: events.KindJob, Lane: events.LaneNormal, Actor: actor, From: events.JobScheduled, To: events.JobRunning},
	})
	return err
}

// theBatchLandJobEnded leaves the done event the follower writes when the
// batch-land job's pass ends.
func (c *statusContext) theBatchLandJobEnded() error {
	_, err := c.log.Append(context.Background(), []events.Event{
		{Ts: c.now, Kind: events.KindJob, Lane: events.LaneNormal, Actor: application.BatchLandJobName + "@" + statusHost, From: events.JobRunning, To: events.JobDone},
	})
	return err
}

// theFollowerRestartedTheBatchLandJob leaves the events a follower restarted in
// the middle of a batch writes: the pass cut short, then scheduled again with a
// reason that names no rig, and running (mw-gq6.727).
func (c *statusContext) theFollowerRestartedTheBatchLandJob() error {
	actor := application.BatchLandJobName + "@" + statusHost
	_, err := c.log.Append(context.Background(), []events.Event{
		{Ts: c.now, Kind: events.KindJob, Lane: events.LaneNormal, Actor: actor, From: events.JobRunning, To: events.JobDone, Detail: application.SpringInterruptedDetail},
		{Ts: c.now, Kind: events.KindJob, Lane: events.LaneNormal, Actor: actor, From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
		{Ts: c.now, Kind: events.KindJob, Lane: events.LaneNormal, Actor: actor, From: events.JobScheduled, To: events.JobRunning},
	})
	return err
}

// otherEventsWrittenSince buries what is in the log under n events of no job.
func (c *statusContext) otherEventsWrittenSince(n int) error {
	evs := make([]events.Event, n)
	for i := range evs {
		evs[i] = events.Event{Ts: c.now, Kind: events.KindBeadChanged, Lane: events.LaneNormal, Actor: "mayor@" + statusHost, Bead: "mw-other", From: "running", To: "running", Detail: "comment"}
	}
	_, err := c.log.Append(context.Background(), evs)
	return err
}

func (c *statusContext) theReportSaysQueuedSince(id, minutes string) error {
	at, err := c.minutesAgo(minutes)
	if err != nil {
		return err
	}
	return c.reportSaysOf(id, "queued for batch landing since "+at.UTC().Format(queuedClock))
}

func (c *statusContext) theReportSaysInTheBatchSince(id, minutes string) error {
	at, err := c.minutesAgo(minutes)
	if err != nil {
		return err
	}
	return c.reportSaysOf(id, "in batch 1067, running since "+at.UTC().Format(queuedClock))
}

func (c *statusContext) theReportSaysQueuedTooLong(id string) error {
	return c.reportSaysOf(id, "QUEUED TOO LONG")
}

// reportSaysOf checks the words are printed in the story's own block of the
// report: from the line that opens with its id to the next blank line.
func (c *statusContext) reportSaysOf(id, words string) error {
	if err := c.readingStatusSucceeds(); err != nil {
		return err
	}
	printed := c.report.String()
	from := strings.Index(printed, id)
	if from < 0 {
		return fmt.Errorf("%s is not in the report:\n%s", id, printed)
	}
	block := printed[from:]
	if to := strings.Index(block, "\n\n"); to >= 0 {
		block = block[:to]
	}
	// A line is wrapped to fit a phone: judge the words as one run.
	if !strings.Contains(strings.Join(strings.Fields(block), " "), words) {
		return fmt.Errorf("expected the block of %s to say %q, got:\n%s", id, words, block)
	}
	return nil
}

func (c *statusContext) theReportSaysNoQueuedTooLong() error {
	if err := c.readingStatusSucceeds(); err != nil {
		return err
	}
	if strings.Contains(c.report.String(), "QUEUED TOO LONG") {
		return fmt.Errorf("expected no story queued too long, got:\n%s", c.report.String())
	}
	return nil
}

func (c *statusContext) theReportCallsNoneStranded() error {
	if err := c.readingStatusSucceeds(); err != nil {
		return err
	}
	if strings.Contains(c.report.String(), "STRANDED") {
		return fmt.Errorf("expected no story called stranded, got:\n%s", c.report.String())
	}
	return nil
}

func (c *statusContext) theReportSaysKeptRefused(id string) error {
	return c.reportSaysOf(id, refusedWords)
}

func (c *statusContext) theReportCallsStranded(id string) error {
	return c.reportSaysOf(id, "STRANDED: lease ran out")
}

// statusScannedFewerThan holds that the reading of status handed fewer than n
// events of the log to its readers: the log was not scanned for a job's state.
func (c *statusContext) statusScannedFewerThan(n int) error {
	if got := c.log.Scanned(); got >= n {
		return fmt.Errorf("reading status scanned %d events of the log, want fewer than %d", got, n)
	}
	return nil
}

// aLandingIsRunning leaves an `mw land <rig>` process alive on this host, as the
// follower's batch-land job begins one for each rig it lands.
func (c *statusContext) aLandingIsRunning(rig string) error {
	if c.landings == nil {
		c.landings = &apptest.FakeLandProcesses{}
	}
	return c.landings.Begin(context.Background(), rig, false)
}

// theGateLockIsHeldBy leaves the host's gate lock held by the gate holder names.
func (c *statusContext) theGateLockIsHeldBy(holder string) error {
	c.gateHolder = holder
	return nil
}

func (c *statusContext) theReportSaysWaitingForTheGate(id, holder string) error {
	return c.reportSaysOf(id, "its batch waiting for the gate held by "+holder)
}

func (c *statusContext) theReportSaysLandingNow(id string) error {
	return c.reportSaysOf(id, "its batch is landing now")
}

// theBatchIsLandingOn leaves the rig's batch claim (mw-gq6.1616) held by host.
func (c *statusContext) theBatchIsLandingOn(rig, host string) error {
	return c.batchClaimUntil(rig, host, c.now.Add(application.BatchClaimTTL))
}

// theBatchWasLandingOnUntil leaves a claim whose lease ran out minutes ago.
func (c *statusContext) theBatchWasLandingOnUntil(rig, host, minutes string) error {
	ago, err := c.minutesAgo(minutes)
	if err != nil {
		return err
	}
	return c.batchClaimUntil(rig, host, ago)
}

func (c *statusContext) batchClaimUntil(rig, host string, expires time.Time) error {
	lease := application.CrossSlotLease{Holder: "mw land on " + host + ", landing a batch of " + rig, Host: host,
		Token: "claim-" + host, Taken: expires.Add(-application.BatchClaimTTL), Expires: expires}
	return c.tracker.SetNote(context.Background(), application.BatchClaimKey(rig), lease.Note())
}

func (c *statusContext) theReportSaysBatchLandingOn(id, host string) error {
	return c.reportSaysOf(id, "its batch landing on "+host)
}

func (c *statusContext) theReportDoesNotSayBatchLandingOn(id, host string) error {
	return c.reportDoesNotSayOf(id, "its batch landing on "+host)
}

func (c *statusContext) theReportDoesNotSayWaitingForTheGate(id, holder string) error {
	return c.reportDoesNotSayOf(id, "its batch waiting for the gate held by "+holder)
}

// reportDoesNotSayOf is reportSaysOf turned about: the block of the story does
// not say words.
func (c *statusContext) reportDoesNotSayOf(id, words string) error {
	if err := c.reportSaysOf(id, ""); err != nil {
		return err
	}
	if err := c.reportSaysOf(id, words); err == nil {
		return fmt.Errorf("expected the block of %s not to say %q:\n%s", id, words, c.report.String())
	}
	return nil
}

// theBatchRunningTookTheStory leaves the closing_out mark a batch writes on a
// story it takes (holdQueue): its host, when it took it, and its number.
func (c *statusContext) theBatchRunningTookTheStory(id string) error {
	mark := application.ClosingOut{By: statusHost, Since: c.now, Until: c.now.Add(application.ClosingOutLease), Batch: 1067}
	return c.tracker.SetStoryMetadata(context.Background(), id, map[string]string{application.ClosingOutField: mark.String()})
}
