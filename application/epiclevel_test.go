package application_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// levelLanding is git as a level of epic/mw-x asks it, every step logged. merge and
// pushes are what the merge and each push in turn come to; nil is success.
type levelLanding struct {
	*fakeRetryLanding
	log    *portLog
	merge  error
	pushes []error
	// levelAfter, when above zero, is how many counts find the branch behind before
	// a step has brought main in.
	levelAfter, counts int
}

func (l *levelLanding) Ahead(context.Context, string, string, string) (int, error) {
	if l.counts++; l.levelAfter > 0 && l.counts > l.levelAfter {
		return 0, nil
	}
	return 3, nil
}
func (levelLanding) RefHead(_ context.Context, _, ref string) (string, error) {
	if ref == "HEAD^2" {
		return "aaaaaaaaaaaaaaaa", nil // main moved on after it was read
	}
	return "bbbbbbbbbbbbbbbb", nil
}
func (l levelLanding) OpenLanding(_ context.Context, _, base string) (string, error) {
	l.log.add("open %s", base)
	return "/landing", nil
}
func (l levelLanding) CloseLanding(context.Context, string, string) error {
	l.log.add("close")
	return nil
}
func (l levelLanding) Merge(_ context.Context, _, branch string) (application.Landed, error) {
	l.log.add("merge %s", branch)
	return application.Landed{Commit: "cccccccccccccccc"}, l.merge
}
func (l *levelLanding) Push(_ context.Context, _, _, branch string) error {
	l.log.add("push %s", branch)
	if len(l.pushes) == 0 {
		return nil
	}
	err := l.pushes[0]
	l.pushes = l.pushes[1:]
	return err
}

type levelFetch struct{ application.Worktrees }

func (levelFetch) Fetch(context.Context, string) error { return nil }

// levelRelated is the rig's related-tests line, logging the commit it was given the
// files since.
type levelRelated struct {
	log    *portLog
	passes bool
	err    error
}

func (r levelRelated) RunRelated(_ context.Context, _, _ string, span application.RelatedSpan) (application.RelatedRun, error) {
	r.log.add("test since %s", span.Base)
	return application.RelatedRun{Ran: true, Checked: application.Checked{Command: "npm run test:reached", Passed: r.passes, Output: "--- FAIL: TestOpens (0.01s)"}}, r.err
}

type levelLock struct{ log *portLog }

func (l levelLock) Take(context.Context, string, func(string)) (application.GateTurn, error) {
	l.log.add("lock")
	return application.GateTurn{Holding: levelHold{log: l.log, said: "unlock"}}, nil
}

type levelHold struct {
	aHolding
	log  *portLog
	said string
}

func (h levelHold) Release(context.Context) error { h.log.add("%s", h.said); return nil }

type levelSlot struct {
	log *portLog
	of  string
}

func (s levelSlot) OfBranch(branch string) application.MergeSlot { return levelSlot{s.log, branch} }
func (s levelSlot) Take(context.Context, string, string) (application.Holding, error) {
	s.log.add("slot of %s", s.of)
	return levelHold{log: s.log, said: "slot back"}, nil
}

type levelBranches struct {
	branches []string
	err      error
}

func (b levelBranches) EpicBranches(context.Context, string) (string, []string, error) {
	return "main", b.branches, b.err
}

func aLevel(landing *levelLanding, related levelRelated) (application.EpicLevel, *portLog, *apptest.FakeTracker, *apptest.FakeMailbox) {
	log := &portLog{}
	landing.fakeRetryLanding, landing.log, related.log = &fakeRetryLanding{}, log, log
	tracker, box := apptest.NewFakeTracker(), apptest.NewFakeMailbox()
	tracker.AddEpic("mw-x", domain.Path{})
	tracker.DescribeEpic("mw-x", "The history", "open", 2)
	return application.EpicLevel{
		Next: application.Next{
			Tracker: tracker, Worktrees: levelFetch{}, Landing: landing, RelatedChecks: related,
			Slot: levelSlot{log, "the rig"}, GateLock: levelLock{log}, Mailbox: box,
			Seat: application.MwSeat, Host: "yoga", Rigs: map[string]string{"lampas": "/rigs/lampas"},
			Now: func() time.Time { return time.Date(2026, 12, 23, 23, 50, 0, 0, time.UTC) },
		},
		Branches: levelBranches{branches: []string{"epic/mw-x"}}, Notes: tracker,
	}, log, tracker, box
}

// The gate lock is given back before the branch's slot is asked for, since a step
// takes the two in the other order; and the line is given what differs from the main
// that was merged, not from the one read before it.
func TestALevelGivesTheGateLockBackBeforeItTakesTheBranchsOwnSlot(t *testing.T) {
	l, log, tracker, _ := aLevel(&levelLanding{}, levelRelated{passes: true})
	reports, err := l.Run(context.Background(), "mw-x", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"lock", "open origin/epic/mw-x", "merge origin/main", "test since aaaaaaaaaaaaaaaa", "unlock",
		"slot of epic/mw-x", "push epic/mw-x", "slot back", "close"}
	if got := log.seen(); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if said := reports[0].String(); !strings.Contains(said, "epic/mw-x of lampas has 3 commits of main (aaaaaaaaaaaa) merged in, tested by `npm run test:reached`, and was pushed at cccccccccccc") {
		t.Errorf("the report says %q", said)
	}
	if kept, _ := tracker.Note(context.Background(), application.EpicLevelKey("lampas", "mw-x")); kept != `{"day":"2026-12-23","outcome":"levelled"}` {
		t.Errorf("kept %q", kept)
	}
}

// A level that came to no verdict on the branch is an error, mails nothing of its own
// and is not kept as the day's, so that it is tried again.
func TestALevelWithNoVerdictIsNotTheDays(t *testing.T) {
	refused := fmt.Errorf("git: %w", application.ErrPushRejected)
	for name, c := range map[string]struct {
		landing levelLanding
		related levelRelated
		says    string
		pushes  int
	}{
		"a step landed during both tries":  {levelLanding{pushes: []error{refused, refused}}, levelRelated{passes: true}, "a step landed on it during each of 2 tries", 2},
		"the origin refused for a reason":  {levelLanding{pushes: []error{errors.New("protected branch")}}, levelRelated{passes: true}, "protected branch", 1},
		"the tests could not be run":       {levelLanding{}, levelRelated{err: errors.New("no shell")}, "could not be run: no shell", 0},
		"the merge failed, not a conflict": {levelLanding{merge: errors.New("disk full")}, levelRelated{passes: true}, "disk full", 0},
	} {
		t.Run(name, func(t *testing.T) {
			l, log, tracker, box := aLevel(&c.landing, c.related)
			_, err := l.Run(context.Background(), "mw-x", "")
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("expected an error saying %q, got %v", c.says, err)
			}
			pushes, opened, closed := 0, 0, 0
			for _, call := range log.seen() {
				switch {
				case strings.HasPrefix(call, "push"):
					pushes++
				case strings.HasPrefix(call, "open"):
					opened++
				case call == "close":
					closed++
				}
			}
			if pushes != c.pushes || opened != closed {
				t.Errorf("expected %d pushes and every landing taken away, got %q", c.pushes, log.seen())
			}
			if kept, _ := tracker.Note(context.Background(), application.EpicLevelKey("lampas", "mw-x")); kept != "" || box.Writes() != 0 {
				t.Errorf("expected nothing kept and no mail, got %q and %d mails", kept, box.Writes())
			}
		})
	}
}

func TestTheMailOfABranchNotLevelNamesItAndWhatToDo(t *testing.T) {
	conflict := &application.MergeConflict{Files: []string{"src/a.ts", "src/b.ts"}, Said: "CONFLICT"}
	for _, c := range []struct {
		landing       levelLanding
		subject, body string
	}{
		{levelLanding{merge: conflict}, "Epic branch not level with main: epic/mw-x of lampas (conflict)", "Conflicted files: src/a.ts, src/b.ts"},
		{levelLanding{}, "Epic branch not level with main: epic/mw-x of lampas (red)", "`npm run test:reached`, on the files the epic changed: failing: --- FAIL: TestOpens"},
	} {
		l, _, _, box := aLevel(&c.landing, levelRelated{})
		if _, err := l.Run(context.Background(), "mw-x", ""); err != nil {
			t.Fatal(err)
		}
		inbox, _ := box.Inbox(context.Background(), application.MayorMailbox)
		if len(inbox) != 1 || inbox[0].Subject != c.subject || !strings.Contains(inbox[0].Body, c.body) ||
			!strings.Contains(inbox[0].Body, "The steps of mw-x (The history) go on") ||
			!strings.Contains(inbox[0].Body, "mw epic level mw-x --rig lampas") {
			t.Errorf("expected %q and %q, got %+v", c.subject, c.body, inbox)
		}
	}
}

// A step that brought main in while the level waited for the gate lock leaves it
// nothing to merge, test or keep.
func TestALevelFindsTheBranchLevelAfterItsWaitForTheLock(t *testing.T) {
	l, log, tracker, _ := aLevel(&levelLanding{levelAfter: 1}, levelRelated{})
	reports, err := l.Run(context.Background(), "mw-x", "")
	if err != nil || len(reports) != 1 || reports[0].Outcome != application.EpicLevelAlready {
		t.Fatalf("got %+v, %v", reports, err)
	}
	if want := []string{"lock", "unlock"}; !slices.Equal(log.seen(), want) {
		t.Errorf("got %q, want %q", log.seen(), want)
	}
	if kept, _ := tracker.Note(context.Background(), application.EpicLevelKey("lampas", "mw-x")); kept != "" {
		t.Errorf("kept %q", kept)
	}
}

// The landing story of the epic merges main itself through its gate, so a level
// does not push under it: not one claimed before the level, and not one claimed
// while the level waited for the gate lock or ran its tests. Nothing is kept, so
// the next look tries again.
func TestALevelLeavesABranchToItsLandingStory(t *testing.T) {
	land := func(tracker *apptest.FakeTracker) {
		tracker.AddStory("mw-x", domain.Story{ID: "mw-x.9", Overrides: domain.Path{Rig: "lampas", Branch: "main"}})
		ctx := context.Background()
		if err := errors.Join(tracker.AddLabel(ctx, "mw-x.9", domain.EpicLandingLabel), tracker.ClaimStory(ctx, "mw-x.9")); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		during bool
		want   []string
	}{
		"claimed before the level": {false, nil},
		"claimed while the tests run": {true, []string{"lock", "open origin/epic/mw-x", "merge origin/main",
			"test since aaaaaaaaaaaaaaaa", "unlock", "close"}},
	} {
		t.Run(name, func(t *testing.T) {
			l, log, tracker, box := aLevel(&levelLanding{}, levelRelated{passes: true})
			if c.during {
				l.Next.RelatedChecks = claimsMeanwhile{l.Next.RelatedChecks, func() { land(tracker) }}
			} else {
				land(tracker)
			}
			reports, err := l.Run(context.Background(), "mw-x", "")
			if err != nil || len(reports) != 1 {
				t.Fatalf("got %+v, %v", reports, err)
			}
			if got := log.seen(); !slices.Equal(got, c.want) {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
			want := "level   epic/mw-x of lampas was left alone: mw-x.9, which puts it on main, is at work and merges main itself\n"
			if said := reports[0].String(); said != want {
				t.Errorf("the report says %q", said)
			}
			if kept, _ := tracker.Note(context.Background(), application.EpicLevelKey("lampas", "mw-x")); kept != "" || box.Writes() != 0 {
				t.Errorf("expected nothing kept and no mail, got %q and %d mails", kept, box.Writes())
			}
		})
	}
}

// claimsMeanwhile is the related-tests line, with something else done while it runs.
type claimsMeanwhile struct {
	application.RelatedChecks
	meanwhile func()
}

func (c claimsMeanwhile) RunRelated(ctx context.Context, rig, dir string, span application.RelatedSpan) (application.RelatedRun, error) {
	c.meanwhile()
	return c.RelatedChecks.RunRelated(ctx, rig, dir, span)
}

func TestALevelOfABranchNoRigHasIsRefused(t *testing.T) {
	l, _, _, _ := aLevel(&levelLanding{}, levelRelated{})
	l.Branches = levelBranches{}
	for _, c := range [][3]string{
		{"mw-x", "", "no epic/mw-x at the origin of lampas"}, {"mw-y", "", "the tracker has no epic mw-y"},
		{"redesign", "", "no epic's id"}, {"mw-x", "argus", "no rig \"argus\""},
	} {
		if _, err := l.Run(context.Background(), c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("%v: got %v", c, err)
		}
	}
}

// aLevelJob is the follower's job at the time *now, with the branches given, each
// level it runs logged and ending as ends says.
func aLevelJob(now *time.Time, branches levelBranches, ends func(tracker *apptest.FakeTracker) error) (application.SpringJob, *portLog, *apptest.FakeTracker) {
	log, tracker := &portLog{}, apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{})
	job := &application.EpicLevels{
		On:       func() (bool, error) { return true, nil },
		Rigs:     func() (map[string]string, error) { return map[string]string{"lampas": "/rigs/lampas"}, nil },
		Branches: branches, Tracker: tracker, Notes: tracker,
		Home: func(context.Context) (bool, error) { return true, nil },
		Level: func(ctx context.Context, rig, epic string) error {
			since, _ := application.RunNotBefore(ctx)
			log.add("%s %s since %s", rig, epic, since.Format("01-02 15:04"))
			return ends(tracker)
		},
		Now: func() time.Time { return *now },
	}
	return job.Job(), log, tracker
}

// A conflict or a red run ends the level's process non-zero, and is the day's level
// with its own mail: the job has not failed, and the branch waits for tomorrow. One
// that ended with no verdict failed the job, and the next look tries it again.
func TestTheJobTakesAConflictForTheDaysLevelAndTriesAgainWhatHadNoVerdict(t *testing.T) {
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	verdict := false
	job, log, _ := aLevelJob(&now, levelBranches{branches: []string{"epic/mw-x", "epic/redesign", "epic/mw-gone"}}, func(tracker *apptest.FakeTracker) error {
		if verdict {
			tracker.SetNote(context.Background(), application.EpicLevelKey("lampas", "mw-x"), `{"day":"2026-12-23","outcome":"conflict","mailed":true}`)
		}
		return errors.New("exit status 1")
	})
	if _, due := job.Probe(context.Background()); !due {
		t.Fatal("expected the first look due")
	}
	if err := job.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("expected the level with no verdict to fail the job, got %v", err)
	}
	now = now.Add(30 * time.Minute)
	if _, due := job.Probe(context.Background()); due {
		t.Error("expected no look within the hour")
	}
	now, verdict = now.Add(31*time.Minute), true
	if err := job.Run(context.Background()); err != nil {
		t.Errorf("expected a conflict to be the day's level, got %v", err)
	}
	now = now.Add(2 * time.Hour)
	var skipped *application.SkippedPassError
	if err := job.Run(context.Background()); !errors.As(err, &skipped) {
		t.Errorf("expected nothing left to do today, got %v", err)
	}
	if want := []string{"lampas mw-x since 12-23 00:00", "lampas mw-x since 12-23 00:00"}; !slices.Equal(log.seen(), want) {
		t.Errorf("got %q, want %q", log.seen(), want)
	}
}

// An origin that cannot be read is asked again at the next look, and mails nobody.
func TestTheJobSaysAnOriginItCouldNotReadAndDoesNotFail(t *testing.T) {
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	job, log, _ := aLevelJob(&now, levelBranches{err: errors.New("could not resolve host")}, nil)
	var skipped *application.SkippedPassError
	if err := job.Run(context.Background()); !errors.As(err, &skipped) || !strings.Contains(err.Error(), "lampas (could not resolve host)") {
		t.Errorf("got %v", err)
	}
	if len(log.seen()) != 0 {
		t.Errorf("levelled %q", log.seen())
	}
}
