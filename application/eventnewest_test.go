package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// plainLog hides the Newest of the log it wraps: a log that keeps nothing of
// its jobs' newest events.
type plainLog struct{ application.EventLog }

func TestNewestOfReadsTheWholeLogWhenTheLogKeepsNothingOfItsJobs(t *testing.T) {
	fake := &apptest.FakeEventLog{}
	at := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	evs := []events.Event{
		{Ts: at, Kind: events.KindJob, Actor: "dispatch@laptop", To: events.JobScheduled, Lane: events.LaneNormal},
		{Ts: at, Kind: events.KindJob, Actor: "dispatch@laptop", From: events.JobScheduled, To: events.JobRunning, Lane: events.LaneNormal},
		{Ts: at, Kind: events.KindJob, Actor: "dispatch@laptop", From: events.JobRunning, To: events.JobFailed, Detail: "boom", Lane: events.LaneNormal},
		{Ts: at, Kind: events.KindMail, Bead: "mw-m", Actor: "mw@laptop", Detail: "mayor", Lane: events.LaneNormal},
	}
	for i := 0; i < 3000; i++ {
		evs = append(evs, events.Event{Ts: at, Kind: events.KindMail, Bead: "mw-m", Actor: "mw@laptop", Detail: "mayor", Lane: events.LaneNormal})
	}
	if _, err := fake.Append(context.Background(), evs); err != nil {
		t.Fatal(err)
	}
	got, err := application.NewestOf(context.Background(), plainLog{fake})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := application.NewestOf(context.Background(), fake)
	if err != nil {
		t.Fatal(err)
	}
	job := got.Jobs["dispatch@laptop"]
	if got.Seq != 3004 || got.First.Seq != 1 || got.Other.Seq != 3004 || job.Last.To != events.JobFailed || job.Ended.Detail != "boom" || job.Running.Seq != 2 || job.Scheduled.Seq != 1 {
		t.Fatalf("newest = %+v; want the whole log folded", got)
	}
	if kept.Seq != got.Seq || kept.Jobs["dispatch@laptop"] != job {
		t.Fatalf("a log that keeps its newest events says %+v, a scan says %+v; want the same", kept, got)
	}
}

// A job's Began is the first running event of its unbroken work: a done that
// says the follower stopped while the work runs on does not end it, any other
// end does (mw-gq6.2113).
func TestEventNewestBeganSurvivesOnlyAFollowerStoppingWhileTheWorkRunsOn(t *testing.T) {
	at := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	step := func(seq uint64, from, to, detail string) events.Event {
		return events.Event{Seq: seq, Ts: at.Add(time.Duration(seq) * time.Minute), Kind: events.KindJob, Actor: "batch-land@laptop", From: from, To: to, Detail: detail, Lane: events.LaneNormal}
	}
	var n application.EventNewest
	n.Add(step(1, events.JobScheduled, events.JobRunning, ""))
	n.Add(step(2, events.JobRunning, events.JobDone, application.SpringLeftRunningDetail))
	n.Add(step(3, events.JobDone, events.JobScheduled, application.SpringRestartedReason))
	n.Add(step(4, events.JobScheduled, events.JobRunning, ""))
	if j := n.Jobs["batch-land@laptop"]; j.Began.Seq != 1 || j.Running.Seq != 4 {
		t.Fatalf("after a follower left the work running, began %d running %d; want 1 and 4", j.Began.Seq, j.Running.Seq)
	}
	n.Add(step(5, events.JobRunning, events.JobDone, "landed"))
	if j := n.Jobs["batch-land@laptop"]; j.Began.Seq != 0 {
		t.Fatalf("after the work ended, began %d; want none", j.Began.Seq)
	}
	n.Add(step(6, events.JobScheduled, events.JobRunning, ""))
	if j := n.Jobs["batch-land@laptop"]; j.Began.Seq != 6 {
		t.Fatalf("after another end and a new running, began %d; want 6", j.Began.Seq)
	}
}
