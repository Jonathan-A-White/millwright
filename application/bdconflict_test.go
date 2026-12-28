package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2336: Dolt's error 1213 (another client committed first) rolls the
// whole transaction back, so mw bd runs the command again, whatever it is.

const bdConflictSaid = "commit write tx: Error 1213 (40001): serialization failure: " +
	"this transaction conflicts with a committed transaction from another client, try restarting transaction."

// Each of these but the first is a write mw bd never runs again on another
// fault, or only after reading the bead back.
func TestAWriteAnotherClientBeatToTheCommitIsRunAgainAndMadeOnce(t *testing.T) {
	for _, args := range [][]string{
		{"-C", "/vault", "update", "story-1", "--status", "open"},
		{"-C", "/vault", "create", "A bead"},
		{"comment", "story-1", "All done"},
		{"comment", "story-1", "-f", "notes.txt"},
	} {
		bd := apptest.NewFakeBd("story-1")
		bd.FailWrites(apptest.BdFault{Said: bdConflictSaid})
		run := runBdRetry(t, bd, args...)
		if run.err != nil || run.exit != 0 {
			t.Fatalf("%v: exit %d, err %v, said %q", args, run.exit, run.err, run.errs.String())
		}
		if calls := bd.Calls(); len(calls) != 2 {
			t.Errorf("%v: bd was run %d times %v, want the failed write and one more", args, len(calls), calls)
		}
		if got := strings.Count(run.out.String(), "done"); got != 1 {
			t.Errorf("%v: the write was made %d times, want once (%q)", args, got, run.out.String())
		}
		if args[0] == "comment" && len(bd.Comments("story-1")) != 1 {
			t.Errorf("%v: the story holds %q, want one comment", args, bd.Comments("story-1"))
		}
		if run.waited <= 0 || run.waited >= 5*time.Second {
			t.Errorf("%v: it waited %s, want a short wait under 5s", args, run.waited)
		}
	}
}

func TestAWriteThatIsAlwaysBeatenToTheCommitFailsAfterAFewShortTries(t *testing.T) {
	bd := apptest.NewFakeBd()
	bd.GoDown(bdConflictSaid)
	run := runBdRetry(t, bd, "create", "A bead")
	if run.exit == 0 {
		t.Fatalf("a create that never landed exited 0")
	}
	if calls := len(bd.Calls()); calls < 2 || calls > 5 {
		t.Errorf("bd was run %d times, want a few", calls)
	}
	if run.waited >= 15*time.Second {
		t.Errorf("it waited %s, want a small bound", run.waited)
	}
	if !strings.Contains(run.errs.String(), "serialization failure") || !strings.Contains(run.errs.String(), "giving up") {
		t.Errorf("it should name the fault and say it gave up, it said %q", run.errs.String())
	}
}

// A pour the Gateway gave up on is a busy database, so dispatch pours again. The
// title in the failed command is not what says so.
func TestAPourThatGaveUpOnACommitConflictIsPouredAgain(t *testing.T) {
	for _, tc := range []struct {
		failure error
		started int
	}{
		{&application.TransientFault{Why: "dolt commit conflict (error 1213)", Err: errors.New("bd mol pour: exit status 1: " + bdConflictSaid)}, 1},
		{errors.New("bd mol pour --var title=Dolt's error 1213: exit status 1: no such formula"), 0},
	} {
		dispatch, tracker, _, _, _ := aFactory(t)
		dispatch.Wait = func(context.Context, time.Duration) error { return nil }
		tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: "A story"})
		tracker.FailPours(tc.failure)

		report, err := dispatch.Run(context.Background())
		if (err == nil) != (tc.started == 1) {
			t.Fatalf("%v: dispatching: %v", tc.failure, err)
		}
		if len(report.Started) != tc.started {
			t.Errorf("%v: started %d stories, want %d (%+v)", tc.failure, len(report.Started), tc.started, report.Failed)
		}
	}
}
