package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// anIdleHost is a dispatch on a host with room: the first tick starts
// mw-gq6.1 on src/Reader.tsx, and every tick after it starts nothing, for
// mw-gq6.2 shares that file, mw-gq6.3 waits on the Governor and mw-gq6.4 is
// parked behind an event (which counts for nothing: a ready story is not a held
// one). Three held stories sit apart: mw-gq6.10 and mw-gq6.11 name only the closed
// mw-gq6.9, mw-gq6.12 names the open mw-gq6.1. tick runs the dispatch at an offset from 09:00Z.
func anIdleHost(t *testing.T, mail bool) (dispatch *application.Dispatch, tracker *apptest.FakeTracker, mailbox *apptest.FakeMailbox, tick func(time.Duration)) {
	t.Helper()
	built, tracker, _, _, _ := aFactory(t)
	dispatch = &built
	mailbox = apptest.NewFakeMailbox()
	dispatch.Cap, dispatch.Memory, dispatch.Mailbox = 4, tracker, mailbox
	dispatch.IdleHostMail = mail
	first := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	clock := first
	dispatch.Now = func() time.Time { return clock }
	storyChanging(t, tracker.AddStory, "mw-gq6.1", "src/Reader.tsx")
	storyChanging(t, tracker.AddStory, "mw-gq6.2", "src/Preface.tsx,src/Reader.tsx")
	storyChanging(t, tracker.AddStory, "mw-gq6.3", "src/Cover.tsx")
	storyChanging(t, tracker.AddStory, "mw-gq6.4", "src/Index.tsx")
	mustDo(t, tracker.SetLabels("mw-gq6.3", application.LabelHitl))
	mustDo(t, tracker.SetLabels("mw-gq6.4", "held-for-jonah"))
	heldBehind := func(id, names string) {
		t.Helper()
		tracker.AddStory("mw-gq6", domain.Story{ID: id, Title: "A held story"})
		mustDo(t, tracker.HoldStory(context.Background(), id))
		mustDo(t, tracker.CommentOnStory(context.Background(), id, "HELD: waits on "+names))
	}
	tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.9", Title: "Done"})
	mustDo(t, tracker.CloseStory(context.Background(), "mw-gq6.9", "done"))
	heldBehind("mw-gq6.10", "mw-gq6.9")
	heldBehind("mw-gq6.11", "mw-gq6.9")
	heldBehind("mw-gq6.12", "mw-gq6.1")
	// Rightly held though the bead they name has closed: a date still ahead of
	// the clock (2026-11-22), and the Governor's word.
	heldBehind("mw-gq6.13", "mw-gq6.9, and stays held for its date: run this on or after 2026-12-16")
	heldBehind("mw-gq6.14", "mw-gq6.9 and the Governor's answer")

	tick = func(after time.Duration) {
		t.Helper()
		clock = first.Add(after)
		if _, err := dispatch.Run(context.Background()); err != nil {
			t.Fatalf("dispatching at +%s: %v", after, err)
		}
	}
	tick(0) // starts mw-gq6.1: the host is busy, not idle
	return dispatch, tracker, mailbox, tick
}

func TestDispatchIdleHostMailSendsOneLineOfCountsOncePerSpell(t *testing.T) {
	_, tracker, mailbox, tick := anIdleHost(t, true)

	tick(1 * time.Minute) // room, nothing started: the spell begins
	tick(15 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("14 minutes into the spell the Mayor was mailed %d times, want none: %+v", len(inbox), inbox)
	}
	tick(16 * time.Minute)
	inbox := mayorMail(t, mailbox)
	if len(inbox) != 1 {
		t.Fatalf("15 minutes into the spell the Mayor was mailed %d times, want once: %+v", len(inbox), inbox)
	}
	body := strings.TrimSpace(inbox[0].Body)
	if strings.Contains(body, "\n") {
		t.Errorf("the body is more than one line: %q", body)
	}
	for _, want := range []string{"vps", "1 held on files", "src/Reader.tsx", "mw-gq6.1", "1 waiting on him", "2 thawable"} {
		if !strings.Contains(body, want) {
			t.Errorf("the line %q lacks %q", body, want)
		}
	}
	if !strings.Contains(inbox[0].Subject, "vps") {
		t.Errorf("the subject %q does not name the host", inbox[0].Subject)
	}

	// The same spell, an hour on: nothing more is sent.
	tick(75 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 1 {
		t.Fatalf("the same spell mailed the Mayor %d times in all, want once", len(inbox))
	}

	// A story starts, which ends the spell; a later one that waits on a file
	// is a new spell with its own mail.
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.2", map[string]string{"files": "src/Preface.tsx"}); err != nil {
		t.Fatalf("narrowing the files: %v", err)
	}
	tick(80 * time.Minute) // mw-gq6.2 starts
	storyChanging(t, tracker.AddStory, "mw-gq6.5", "src/Preface.tsx")
	tick(81 * time.Minute)
	tick(100 * time.Minute)
	inbox = mayorMail(t, mailbox)
	if len(inbox) != 2 {
		t.Fatalf("a second spell should be mailed once more: the Mayor has %d mails, want 2", len(inbox))
	}
	if !strings.Contains(inbox[1].Body, "mw-gq6.2") || !strings.Contains(inbox[1].Body, "src/Preface.tsx") {
		t.Errorf("the second spell's line does not name the file and its holder: %q", inbox[1].Body)
	}
}

func TestDispatchIdleHostMailIsOffWhenThawableIsFalse(t *testing.T) {
	_, _, mailbox, tick := anIdleHost(t, false)

	tick(1 * time.Minute)
	tick(16 * time.Minute)
	tick(75 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("with the mail off the Mayor was mailed %d times: %+v", len(inbox), inbox)
	}
}

func TestDispatchIdleHostMailCountsRoomTheWayDispatchDoes(t *testing.T) {
	dispatch, _, mailbox, tick := anIdleHost(t, true)

	// A host with no room is not idle: the spell does not begin, however long
	// the stories wait.
	dispatch.Load = &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 40, Cores: 4}}
	dispatch.Room = application.RoomLimits{LoadPerCore: 2}
	tick(1 * time.Minute)
	tick(30 * time.Minute)
	tick(60 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("a host with no room mailed the Mayor %d times: %+v", len(inbox), inbox)
	}

	// Room again: the spell begins now, and is mailed 15 minutes on, not at once.
	dispatch.Load = &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 0.1, Cores: 4}}
	tick(61 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("the spell mailed the Mayor the moment room came back: %+v", inbox)
	}
	tick(77 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 1 {
		t.Fatalf("15 minutes after room came back the Mayor has %d mails, want 1", len(inbox))
	}
}

func TestDispatchIdleHostMailIsNotRepeatedForASpellCutByOneNoRoomPass(t *testing.T) {
	dispatch, _, mailbox, tick := anIdleHost(t, true)
	busy := &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 40, Cores: 4}}
	calm := &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 0.1, Cores: 4}}
	dispatch.Room = application.RoomLimits{LoadPerCore: 2}
	dispatch.Load = calm

	tick(1 * time.Minute)
	tick(16 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 1 {
		t.Fatalf("the first spell mailed the Mayor %d times, want once: %+v", len(inbox), inbox)
	}

	// One pass with no room ends the spell; room again begins another with
	// the same counts. Told already, the Mayor is not mailed again for it.
	dispatch.Load = busy
	tick(20 * time.Minute)
	dispatch.Load = calm
	tick(21 * time.Minute)
	tick(40 * time.Minute)
	tick(60 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 1 {
		t.Fatalf("a spell cut by one no-room pass, begun again with the same counts, mailed the Mayor %d times in all, want once: %+v", len(inbox), inbox)
	}

	// A day after the mail the same state is told again.
	dispatch.Load = busy
	tick(25 * time.Hour)
	dispatch.Load = calm
	tick(25*time.Hour + 1*time.Minute)
	tick(25*time.Hour + 17*time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 2 {
		t.Fatalf("a day on, the same state mailed the Mayor %d times in all, want 2: %+v", len(inbox), inbox)
	}
}

func TestDispatchIdleHostMailSaysNothingForAHostWithNothingToCount(t *testing.T) {
	_, tracker, mailbox, tick := anIdleHost(t, true)
	mustDo(t, tracker.SetLabels("mw-gq6.3"))
	mustDo(t, tracker.SetLabels("mw-gq6.4"))
	mustDo(t, tracker.CloseStory(context.Background(), "mw-gq6.10", "done"))
	mustDo(t, tracker.CloseStory(context.Background(), "mw-gq6.11", "done"))
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.2", map[string]string{"files": "src/Preface.tsx"}); err != nil {
		t.Fatalf("narrowing the files: %v", err)
	}

	tick(1 * time.Minute) // everything left starts: a busy host
	tick(30 * time.Minute)
	tick(60 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("a host with nothing held mailed the Mayor: %+v", inbox)
	}
}

func TestDispatchIdleHostMailWritesNothingOnADryRun(t *testing.T) {
	dispatch, tracker, mailbox, tick := anIdleHost(t, true)
	dispatch.DryRun = true

	tick(1 * time.Minute)
	tick(30 * time.Minute)
	if inbox := mayorMail(t, mailbox); len(inbox) != 0 {
		t.Fatalf("a dry run mailed the Mayor: %+v", inbox)
	}
	if notes, _ := tracker.NotesWithPrefix(context.Background(), "host.vps.idle"); len(notes) != 0 {
		t.Fatalf("a dry run kept a note of the idle spell: %v", notes)
	}
}

// holderHeldMail runs the idle host until the Mayor has its one mail, with the
// holder of src/Reader.tsx (mw-gq6.1) set by set, and gives the mail.
func holderHeldMail(t *testing.T, set func(dispatch *application.Dispatch, tracker *apptest.FakeTracker, rules *apptest.FakeEpicRules, now time.Time)) application.Message {
	t.Helper()
	dispatch, tracker, mailbox, tick := anIdleHost(t, true)
	rules := apptest.NewFakeEpicRules()
	rules.Require("millwright", domain.EpicRequirements{Landing: domain.LandingSettings{Mode: domain.LandingBatch, BatchEvery: 30 * time.Minute}})
	dispatch.Rules = rules
	set(dispatch, tracker, rules, time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC))
	tick(1 * time.Minute)
	tick(16 * time.Minute)
	inbox := mayorMail(t, mailbox)
	if len(inbox) != 1 {
		t.Fatalf("the Mayor was mailed %d times, want once: %+v", len(inbox), inbox)
	}
	return inbox[0]
}

func queueHolder(t *testing.T, tracker *apptest.FakeTracker, id string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	mustDo(t, tracker.SetStoryState(ctx, id, application.RunState, application.RunQueued, "queued"))
	mustDo(t, tracker.SetStoryMetadata(ctx, id, map[string]string{application.QueuedAtField: at.Format(time.RFC3339)}))
}

func TestDispatchIdleHostMailNamesARunningHolderAsRunning(t *testing.T) {
	mail := holderHeldMail(t, func(*application.Dispatch, *apptest.FakeTracker, *apptest.FakeEpicRules, time.Time) {})
	if !strings.Contains(mail.Body, "src/Reader.tsx held by mw-gq6.1 (running)") {
		t.Errorf("the line does not say the holder is running: %q", mail.Body)
	}
	if strings.HasPrefix(mail.Subject, "Idle: vps waits on") != true {
		t.Errorf("every holder running, the subject is %q, want it to begin %q", mail.Subject, "Idle: vps waits on")
	}
	if !strings.Contains(mail.Subject, "1 landing") {
		t.Errorf("the subject %q does not name the count", mail.Subject)
	}
}

func TestDispatchIdleHostMailNamesAQueuedHolderWithItsBatchDueTime(t *testing.T) {
	mail := holderHeldMail(t, func(_ *application.Dispatch, tracker *apptest.FakeTracker, _ *apptest.FakeEpicRules, now time.Time) {
		queueHolder(t, tracker, "mw-gq6.1", now.Add(2*time.Minute)) // 09:02Z, with batch_every=30m
	})
	if !strings.Contains(mail.Body, "mw-gq6.1 (queued to land, batch due 09:32Z)") {
		t.Errorf("the line does not say the holder is queued with its batch due: %q", mail.Body)
	}
	if !strings.HasPrefix(mail.Subject, "Idle: vps waits on") {
		t.Errorf("a queued holder with its batch due, the subject is %q", mail.Subject)
	}
}

func TestDispatchIdleHostMailNamesAHolderWhoseBatchIsLandingAsLanding(t *testing.T) {
	mail := holderHeldMail(t, func(dispatch *application.Dispatch, tracker *apptest.FakeTracker, _ *apptest.FakeEpicRules, now time.Time) {
		queueHolder(t, tracker, "mw-gq6.1", now.Add(-2*time.Hour))
		lease := application.CrossSlotLease{Holder: "batch 3 of millwright", Host: "vps", Token: "t", Taken: now, Expires: now.Add(24 * time.Hour)}
		mustDo(t, tracker.SetNote(context.Background(), application.BatchClaimKey("millwright"), lease.Note()))
	})
	if !strings.Contains(mail.Body, "mw-gq6.1 (landing)") {
		t.Errorf("the line does not say the holder is landing: %q", mail.Body)
	}
	if !strings.HasPrefix(mail.Subject, "Idle: vps waits on") {
		t.Errorf("a landing holder, the subject is %q", mail.Subject)
	}
}

func TestDispatchIdleHostMailKeepsItsSubjectWhenAHolderIsNeitherRunningNorLanding(t *testing.T) {
	// A queued story that has waited past twice batch_every with no batch landing
	// is a stall, not a wait.
	stalled := holderHeldMail(t, func(_ *application.Dispatch, tracker *apptest.FakeTracker, _ *apptest.FakeEpicRules, now time.Time) {
		queueHolder(t, tracker, "mw-gq6.1", now.Add(-3*time.Hour))
	})
	if !strings.Contains(stalled.Subject, "has had room for") || strings.Contains(stalled.Subject, "waits on") {
		t.Errorf("a stalled queued holder, the subject is %q, want the usual subject", stalled.Subject)
	}
	if !strings.Contains(stalled.Body, "queued to land, batch overdue") {
		t.Errorf("the line does not say the batch is overdue: %q", stalled.Body)
	}

	// A holder handed back to its close-out is no wait on a landing either.
	handedBack := holderHeldMail(t, func(_ *application.Dispatch, tracker *apptest.FakeTracker, _ *apptest.FakeEpicRules, _ time.Time) {
		mustDo(t, tracker.SetStoryState(context.Background(), "mw-gq6.1", application.RunState, application.RunCloseOutAgain, "handed back"))
	})
	if strings.Contains(handedBack.Subject, "waits on") {
		t.Errorf("a handed-back holder, the subject is %q, want the usual subject", handedBack.Subject)
	}
}
