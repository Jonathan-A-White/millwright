package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// batchLandEvents are the events of a batch-land job at one host: each state in
// turn, with the detail the follower wrote.
func batchLandEvents(t *testing.T, log *apptest.FakeEventLog, steps ...events.Event) {
	t.Helper()
	for i := range steps {
		steps[i].Kind = events.KindJob
		steps[i].Lane = events.LaneNormal
		steps[i].Actor = application.BatchLandJobName + "@laptop"
	}
	if _, err := log.Append(context.Background(), steps); err != nil {
		t.Fatal(err)
	}
}

// A follower that restarts in the middle of a batch writes a scheduled event
// whose reason names no rig; the batch it runs is still the one for the rigs
// first scheduled (mw-gq6.727).
func TestBatchJobsRunningNamesTheRigsAfterTheFollowerRestarted(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 10, 23, h, m, s, 0, time.UTC) }
	cases := map[string][]events.Event{
		"restarted once": {
			{Ts: at(17, 11, 9), To: events.JobScheduled, Detail: "landing of lampas (6 queued)"},
			{Ts: at(17, 11, 10), From: events.JobScheduled, To: events.JobRunning},
			{Ts: at(17, 17, 50), From: events.JobRunning, To: events.JobDone, Detail: application.SpringInterruptedDetail},
			{Ts: at(17, 18, 0), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
			{Ts: at(17, 18, 1), From: events.JobScheduled, To: events.JobRunning},
		},
		"restarted twice": {
			{Ts: at(17, 11, 9), To: events.JobScheduled, Detail: "landing of lampas (6 queued)"},
			{Ts: at(17, 11, 10), From: events.JobScheduled, To: events.JobRunning},
			{Ts: at(17, 17, 50), From: events.JobRunning, To: events.JobDone, Detail: application.SpringInterruptedDetail},
			{Ts: at(17, 18, 0), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
			{Ts: at(17, 18, 1), From: events.JobScheduled, To: events.JobRunning},
			{Ts: at(17, 19, 50), From: events.JobRunning, To: events.JobDone, Detail: application.SpringInterruptedDetail},
			{Ts: at(17, 20, 0), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
			{Ts: at(17, 20, 1), From: events.JobScheduled, To: events.JobRunning},
		},
	}
	for name, evs := range cases {
		t.Run(name, func(t *testing.T) {
			log := &apptest.FakeEventLog{}
			batchLandEvents(t, log, evs...)
			running := application.Status{Log: log}.BatchJobsRunning(context.Background())
			last := evs[len(evs)-1].Ts
			if got, ok := running["lampas"]; !ok || !got.Equal(last) {
				t.Fatalf("the rigs of the batch running = %v, want lampas since %v", running, last)
			}
		})
	}
}

// A restarted pass with no scheduled event before it that names a rig names none.
func TestBatchJobsRunningNamesNoRigForARestartWithNoBatchBefore(t *testing.T) {
	at := time.Date(2026, 10, 23, 17, 18, 0, 0, time.UTC)
	log := &apptest.FakeEventLog{}
	batchLandEvents(t, log,
		events.Event{Ts: at, To: events.JobScheduled, Detail: application.SpringRestartedReason},
		events.Event{Ts: at, From: events.JobScheduled, To: events.JobRunning},
	)
	if running := (application.Status{Log: log}).BatchJobsRunning(context.Background()); len(running) != 0 {
		t.Fatalf("rigs of the batch running = %v, want none", running)
	}
}

// A batch whose process runs on while the follower stops and comes back is one
// batch: the follower writes done with SpringLeftRunningDetail, scheduled and
// running again, and the batch began at its first running event, not the newest
// (mw-gq6.2113).
func TestBatchJobsRunningSaysSinceTheFirstRunningOfWorkLeftRunning(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 22, h, m, s, 0, time.UTC) }
	log := &apptest.FakeEventLog{}
	batchLandEvents(t, log,
		events.Event{Ts: at(2, 47, 0), To: events.JobScheduled, Detail: "landing of lampas (6 queued)"},
		events.Event{Ts: at(2, 48, 0), From: events.JobScheduled, To: events.JobRunning},
		events.Event{Ts: at(3, 53, 0), From: events.JobRunning, To: events.JobDone, Detail: application.SpringLeftRunningDetail},
		events.Event{Ts: at(3, 53, 1), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
		events.Event{Ts: at(3, 53, 2), From: events.JobScheduled, To: events.JobRunning},
		events.Event{Ts: at(4, 48, 0), From: events.JobRunning, To: events.JobDone, Detail: application.SpringLeftRunningDetail},
		events.Event{Ts: at(4, 48, 1), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
		events.Event{Ts: at(4, 48, 2), From: events.JobScheduled, To: events.JobRunning},
	)
	running := application.Status{Log: log}.BatchJobsRunning(context.Background())
	if got, ok := running["lampas"]; !ok || !got.Equal(at(2, 48, 0)) {
		t.Fatalf("the rigs of the batch running = %v, want lampas since %v", running, at(2, 48, 0))
	}
}

// A batch that ended for any other reason, and ran again, runs since its newer
// running event, even when a follower stopped in the batch before it.
func TestBatchJobsRunningSaysSinceTheNewerRunningAfterAnotherEnd(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 22, h, m, s, 0, time.UTC) }
	for name, end := range map[string]events.Event{
		"done":   {To: events.JobDone, Detail: "landed 6 stories"},
		"failed": {To: events.JobFailed, Detail: "the gate failed"},
	} {
		t.Run(name, func(t *testing.T) {
			log := &apptest.FakeEventLog{}
			end.Ts, end.From = at(3, 0, 0), events.JobRunning
			batchLandEvents(t, log,
				events.Event{Ts: at(1, 59, 0), To: events.JobScheduled, Detail: "landing of lampas (6 queued)"},
				events.Event{Ts: at(2, 0, 0), From: events.JobScheduled, To: events.JobRunning},
				events.Event{Ts: at(2, 30, 0), From: events.JobRunning, To: events.JobDone, Detail: application.SpringLeftRunningDetail},
				events.Event{Ts: at(2, 30, 1), From: events.JobDone, To: events.JobScheduled, Detail: application.SpringRestartedReason},
				events.Event{Ts: at(2, 30, 2), From: events.JobScheduled, To: events.JobRunning},
				end,
				events.Event{Ts: at(3, 59, 0), From: end.To, To: events.JobScheduled, Detail: "landing of lampas (2 queued)"},
				events.Event{Ts: at(4, 0, 0), From: events.JobScheduled, To: events.JobRunning},
			)
			running := application.Status{Log: log}.BatchJobsRunning(context.Background())
			if got, ok := running["lampas"]; !ok || !got.Equal(at(4, 0, 0)) {
				t.Fatalf("the rigs of the batch running = %v, want lampas since %v", running, at(4, 0, 0))
			}
		})
	}
}

// mw-gq6.2114: mw status said of every queued story of a rig whose batch runs
// that it was "in the batch", though the batch had begun without it. The batch a
// story is in is the one its closing_out mark names (holdQueue writes one on
// every story a batch takes).

// aBatchRunningOverAQueuedStory is the status of a host whose rig millwright has
// a batch-land job running since 20 minutes before statusNow, and a story queued
// a day ago that carries mark as its closing_out ("" for none).
func aBatchRunningOverAQueuedStory(t *testing.T, mark string) string {
	t.Helper()
	q := newAQueuedStoryOnMillwright(t)
	if mark != "" {
		mustDo(t, q.tracker.SetStoryMetadata(context.Background(), "mw-gq6.60", map[string]string{application.ClosingOutField: mark}))
	}
	report, err := application.Status{
		Tracker:     q.tracker,
		Notes:       q.tracker,
		Batches:     q.history,
		Log:         aBatchLandJobRunning(t, "millwright", statusNow.Add(-20*time.Minute)),
		MainHead:    func(context.Context, string, string) (string, error) { return q.head, nil },
		Host:        "vps",
		Seat:        "builder",
		HostSilence: 2 * time.Hour,
		Now:         func() time.Time { return statusNow },
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	return strings.Join(strings.Fields(report.String()), " ")
}

// aBatchMark is a closing_out mark of batch 1067 taken at since and held until.
func aBatchMark(since, until time.Time) string {
	return application.ClosingOut{By: "vps", Since: since, Until: until, Batch: 1067}.String()
}

func TestStatusSaysAStoryIsInTheBatchOnlyWhenItsMarkNamesOne(t *testing.T) {
	began := statusNow.Add(-20 * time.Minute).UTC().Format(application.QueuedClock)
	t.Run("taken by the batch", func(t *testing.T) {
		printed := aBatchRunningOverAQueuedStory(t, aBatchMark(statusNow.Add(-15*time.Minute), statusNow.Add(3*time.Minute)))
		if want := "in batch 1067, running since " + began; !strings.Contains(printed, want) {
			t.Fatalf("expected %q, got:\n%s", want, printed)
		}
		if strings.Contains(printed, "waits for the next batch") {
			t.Fatalf("expected a story the batch took not to wait for the next, got:\n%s", printed)
		}
	})
	t.Run("not taken by it", func(t *testing.T) {
		printed := aBatchRunningOverAQueuedStory(t, "")
		want := "queued for batch landing since " + statusNow.Add(-24*time.Hour).UTC().Format(application.QueuedClock) +
			", waits for the next batch (one is running since " + began + ")"
		if !strings.Contains(printed, want) {
			t.Fatalf("expected %q, got:\n%s", want, printed)
		}
		if strings.Contains(printed, "in batch") || strings.Contains(printed, "in the batch") || strings.Contains(printed, "QUEUED TOO LONG") {
			t.Fatalf("expected a story the batch did not take not to be said in it, got:\n%s", printed)
		}
	})
	// The mark's lease lapsed during a long gate (the heartbeat renews it, but a
	// slow tracker may not): the same batch still runs, so the story is still in it.
	t.Run("taken by it, its lease lapsed while the same batch runs", func(t *testing.T) {
		printed := aBatchRunningOverAQueuedStory(t, aBatchMark(statusNow.Add(-15*time.Minute), statusNow.Add(-10*time.Minute)))
		if want := "in batch 1067, running since " + began; !strings.Contains(printed, want) {
			t.Fatalf("expected %q for a lapsed lease of the same batch, got:\n%s", want, printed)
		}
	})
	// A mark from before the running batch began is an earlier batch's, left behind.
	t.Run("a mark an earlier batch left", func(t *testing.T) {
		printed := aBatchRunningOverAQueuedStory(t, aBatchMark(statusNow.Add(-3*time.Hour), statusNow.Add(-170*time.Minute)))
		if !strings.Contains(printed, "waits for the next batch (one is running since "+began+")") {
			t.Fatalf("expected the story to wait for the next batch, got:\n%s", printed)
		}
	})
}

// aBatchClaimOn keeps millwright's or another rig's batch claim for host on
// tracker, its lease running out at expires, as mw land writes it.
func aBatchClaimOn(t *testing.T, tracker *apptest.FakeTracker, rig, host string, expires time.Time) {
	t.Helper()
	lease := application.CrossSlotLease{Holder: "mw land on " + host, Host: host, Token: "t1",
		Taken: statusNow.Add(-70 * time.Minute), Expires: expires}
	mustDo(t, tracker.SetNote(context.Background(), application.BatchClaimKey(rig), lease.Note()))
}

// mw-gq6.2294: an mw land begun by hand is in no state directory of the
// follower's, so mw status called the queued stories of its rig QUEUED TOO LONG,
// with no batch running, while it ran. This host's live batch claim says it runs.
func TestStatusCountsThisHostsBatchClaimAsALandingOfTheRig(t *testing.T) {
	printed := func(t *testing.T, expires time.Time) string {
		t.Helper()
		q := newAQueuedStoryOnMillwright(t)
		aBatchClaimOn(t, q.tracker, "millwright", "vps", expires)
		report, err := application.Status{
			Tracker: q.tracker, Notes: q.tracker, Batches: q.history, Landings: landingsAlive{},
			MainHead: func(context.Context, string, string) (string, error) { return q.head, nil },
			Host:     "vps", Seat: "builder", HostSilence: 2 * time.Hour,
			Now: func() time.Time { return statusNow },
		}.Run(context.Background())
		if err != nil {
			t.Fatalf("reading status: %v", err)
		}
		return strings.Join(strings.Fields(report.String()), " ")
	}
	t.Run("live", func(t *testing.T) {
		got := printed(t, statusNow.Add(3*time.Minute))
		if !strings.Contains(got, "its batch is landing now") || strings.Contains(got, "QUEUED TOO LONG") {
			t.Fatalf("expected the story's batch said to be landing now, got:\n%s", got)
		}
	})
	t.Run("run out", func(t *testing.T) {
		got := printed(t, statusNow.Add(-time.Minute))
		if !strings.Contains(got, "QUEUED TOO LONG") || strings.Contains(got, "its batch is landing now") {
			t.Fatalf("expected a claim run out to count for nothing, got:\n%s", got)
		}
	})
}
