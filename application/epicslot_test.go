package application_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// A step of an epic branch takes a merge slot of its own, on this host and across
// hosts, so that it is checked and lands while a batch of main holds the rig's
// (mw-svhwiaj.9). Every holder here holds until the test lets go, so a call that
// waits for one ends only in hangguard's message.

const stepBranch = "epic/mw-x"

// aRigDir is a rig's directory for the real merge slot to sit beside.
func aRigDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "rigs", "millwright")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// slotsTelling is the real merge slot, saying on waiting when a take has to wait.
func slotsTelling(waiting chan string) *rig.Slots {
	return rig.NewSlots(rig.WithSlotPoll(5*time.Millisecond), rig.WithSlotNotice(func(said string) {
		select {
		case waiting <- said:
		default:
		}
	}))
}

// pausedPush is a landing that stays in its push, so inside its slots, until it
// is let go.
type pausedPush struct {
	aLandingLanding
	entered, release chan struct{}
	once             sync.Once
}

func newPausedPush() *pausedPush {
	return &pausedPush{
		aLandingLanding: aLandingLanding{fakeRetryLanding{AheadCount: 1}},
		entered:         make(chan struct{}), release: make(chan struct{}),
	}
}

func (p *pausedPush) Push(context.Context, string, string, string) error {
	p.once.Do(func() { close(p.entered) })
	<-p.release
	return nil
}

// aCloseOutBoundFor is the close-out of id on host, whose story's branch is
// target, under the rig's real slots at rigDir and the slot across hosts on
// server.
func aCloseOutBoundFor(host, id, target, rigDir string, slots application.MergeSlot, server application.SlotNotes, lands application.Landing) application.Next {
	cross := application.CrossSlot{Notes: server, Host: host, TTL: time.Minute, Poll: 5 * time.Millisecond, Settle: time.Millisecond}
	n := aCloseOutOn(host, id, slots, cross, lands, &scriptedChecks{passes: []bool{true}})
	n.Tracker.(*apptest.FakeTracker).AddStory("mw-x", domain.Story{ID: id, Title: "A story", Overrides: domain.Path{Branch: target}})
	n.Rigs = map[string]string{"millwright": rigDir}
	return n
}

type closedOut struct {
	report application.NextReport
	err    error
}

func closingOut(ctx context.Context, n application.Next, id string) <-chan closedOut {
	done := make(chan closedOut, 1)
	go func() {
		report, err := n.Run(ctx, id)
		done <- closedOut{report, err}
	}()
	return done
}

func mustHaveLanded(t *testing.T, what string, got closedOut) {
	t.Helper()
	if got.err != nil || !got.report.Landed {
		t.Fatalf("expected %s to land, got %v and %+v", what, got.err, got.report)
	}
}

// holdTheRigsSlots holds the rig's merge slot on this host and the one across
// hosts, as a batch of main does, until the test ends.
func holdTheRigsSlots(t *testing.T, rigDir string, server application.SlotNotes) {
	t.Helper()
	ctx := context.Background()
	held, err := rig.NewSlots().Take(ctx, rigDir, "mw land on laptop, landing a batch of millwright")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Release(ctx) })
	lease := application.CrossSlotLease{Holder: "mw@laptop", Host: "laptop", Token: "batch", Taken: time.Now(), Expires: time.Now().Add(time.Hour)}
	if err := server.SetNote(ctx, application.CrossSlotKey("millwright"), lease.Note()); err != nil {
		t.Fatal(err)
	}
}

func TestAStepLandsOnItsEpicBranchWhileABatchOfMainHoldsTheRigsSlots(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rigDir, server := aRigDir(t), apptest.NewFakeTracker()
	holdTheRigsSlots(t, rigDir, server)

	n := aCloseOutBoundFor("desktop", "mw-x.1", stepBranch, rigDir, rig.NewSlots(rig.WithSlotPoll(5*time.Millisecond)), server,
		&aLandingLanding{fakeRetryLanding{AheadCount: 1}})
	got := hangguard.Call(t, "mw next of a step while the rig's merge slots are held", func() closedOut {
		return <-closingOut(ctx, n, "mw-x.1")
	})
	mustHaveLanded(t, "the step", got)
}

func TestAWholeCheckOfAStepStartsWhileABatchOfMainHoldsTheRigsSlot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rigDir := aRigDir(t)
	holdTheRigsSlots(t, rigDir, apptest.NewFakeTracker())

	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A step", Overrides: domain.Path{Branch: stepBranch}})
	checks := &scriptedChecks{passes: []bool{true}}
	check := application.Check{
		Tracker: tracker, Landing: &fakeRetryLanding{AheadCount: 1}, Checks: checks,
		Slot: rig.NewSlots(rig.WithSlotPoll(5 * time.Millisecond)), Records: &mapRecords{},
		PartSlotWait: time.Hour, Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": rigDir}, Out: io.Discard,
	}
	type checked struct {
		report application.CheckReport
		err    error
	}
	got := hangguard.Call(t, "mw check of a step while the rig's merge slot is held", func() checked {
		report, err := check.Run(ctx, "mw-x.1")
		return checked{report, err}
	})
	if got.err != nil || !got.report.Passed() || got.report.Waiting != "" {
		t.Fatalf("expected the check of the step to run and pass, got %v and %+v", got.err, got.report)
	}
}

func TestASecondCloseOutOfAStepWaitsForTheFirstOfTheSameEpicBranch(t *testing.T) {
	for name, second := range map[string]string{"on one host": "desktop", "on the other host": "laptop"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			server := apptest.NewFakeTracker()
			// Each host has its own rig directory, and so its own slot file.
			dirs := map[string]string{"desktop": aRigDir(t)}
			if _, ok := dirs[second]; !ok {
				dirs[second] = aRigDir(t)
			}

			first := newPausedPush()
			var released sync.Once
			release := func() { released.Do(func() { close(first.release) }) }
			defer release()
			a := closingOut(ctx, aCloseOutBoundFor("desktop", "mw-x.1", stepBranch, dirs["desktop"], rig.NewSlots(), server, first), "mw-x.1")
			hangguard.Wait(t, "the first step reaching its push", first.entered)

			waiting := make(chan string, 1)
			polled := make(chan string, 1)
			n := aCloseOutBoundFor(second, "mw-x.2", stepBranch, dirs[second], slotsTelling(waiting), server,
				&aLandingLanding{fakeRetryLanding{AheadCount: 1}})
			n.CrossSlot.Wait = func(ctx context.Context, d time.Duration) error {
				if d == n.CrossSlot.Poll {
					select {
					case polled <- "":
					default:
					}
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(d):
					return nil
				}
			}
			b := closingOut(ctx, n, "mw-x.2")

			// On one host it waits on the host's slot; across hosts on the lease.
			held := waiting
			if second != "desktop" {
				held = polled
			}
			select {
			case <-held:
			case got := <-b:
				t.Fatalf("expected the second step to wait for the first, it ended %v and %+v", got.err, got.report)
			case <-hangguard.After():
				t.Fatal("the second step neither waited nor ended")
			}
			select {
			case got := <-b:
				t.Fatalf("expected the second step still waiting, it ended %v and %+v", got.err, got.report)
			default:
			}

			release()
			mustHaveLanded(t, "the first step", hangguard.Wait(t, "the first step's close-out", a))
			mustHaveLanded(t, "the second step", hangguard.Wait(t, "the second step's close-out", b))
		})
	}
}

func TestAStoryOfMainDoesNotWaitForAStepOfAnEpicBranch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rigDir, server := aRigDir(t), apptest.NewFakeTracker()

	step := newPausedPush()
	var released sync.Once
	release := func() { released.Do(func() { close(step.release) }) }
	defer release()
	a := closingOut(ctx, aCloseOutBoundFor("desktop", "mw-x.1", stepBranch, rigDir, rig.NewSlots(), server, step), "mw-x.1")
	hangguard.Wait(t, "the step reaching its push", step.entered)

	n := aCloseOutBoundFor("desktop", "mw-x.2", "main", rigDir, rig.NewSlots(rig.WithSlotPoll(5*time.Millisecond)), server,
		&aLandingLanding{fakeRetryLanding{AheadCount: 1}})
	mustHaveLanded(t, "the story of main", hangguard.Wait(t, "mw next of a story of main while a step holds its slots", closingOut(ctx, n, "mw-x.2")))

	release()
	mustHaveLanded(t, "the step", hangguard.Wait(t, "the step's close-out", a))
}
