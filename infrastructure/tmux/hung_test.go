package tmux_test

// A tmux command that never answers must not hold the follower (mw-gq6.884):
// on 2026-11-02 one `tmux send-keys` sat in poll for 32 minutes, and with it
// the follower's beads, mail and nudges. These tests put a stand-in for tmux
// in the follower's place that hangs, and see each call end at its deadline.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain/events"
	"github.com/Jonathan-A-White/millwright/infrastructure/tmux"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// hangDeadline is the deadline the tests give a call; longWait is the longest
// a test waits for a call that should have ended at it.
const (
	hangDeadline = 200 * time.Millisecond
	longWait     = hangguard.Bound
	// slowHangDeadline is for a test whose calls that answer must not be read as
	// hung on a loaded host: a fake tmux is a shell script, and a host running
	// other gates can take more than hangDeadline to start one.
	slowHangDeadline = 2 * time.Second
)

// callDeadlines are the deadlines a test that needs what the fake tmux did
// before it hung is run under in turn: a loaded host can start the script later
// than the short one ends it. The fake makes the mark "ended" once it has got as
// far as the test needs: until a run leaves it, the whole fixture is made again
// under the longer deadline, and the last run is judged whole (mw-gq6.2380).
var callDeadlines = []time.Duration{slowHangDeadline, 30 * time.Second}

// reachedEnd says the fake tmux at program made its mark "ended".
func reachedEnd(program string) bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(program), "ended"))
	return err == nil
}

// fakeTmux writes a stand-in for tmux that answers list-windows with one idle
// seat window and capture-pane with an empty input line, and runs hang for any
// other command. hang is shell, with $dir the directory the script lives in.
func fakeTmux(t *testing.T, hang string) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "tmux")
	body := "#!/bin/sh\ndir=" + dir + "\n" +
		"while [ \"$1\" = -L ]; do shift 2; done\n" +
		"case \"$1\" in\n" +
		"list-windows) echo '@7||deputy-2026-11-02-01';;\n" +
		"capture-pane) printf '❯ \\n';;\n" +
		"*) " + hang + ";;\n" +
		"esac\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// within runs f and fails the test if it has not returned within longWait.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(longWait):
		t.Fatalf("%s did not return within %s of a %s deadline", what, longWait, hangDeadline)
	}
}

func TestEveryTmuxCallEndsAtItsDeadlineWhenTmuxNeverAnswers(t *testing.T) {
	program := fakeTmux(t, "exec sleep 600")
	windows := tmux.NewWindows(tmux.WithProgram(program), tmux.WithCallDeadline(hangDeadline))
	runner := tmux.New(tmux.WithProgram(program), tmux.WithCallDeadline(hangDeadline))
	terminal := tmux.NewTerminal(tmux.WithProgram(program), tmux.WithCallDeadline(hangDeadline))
	ctx := context.Background()
	calls := map[string]func() error{
		"Windows.Type":   func() error { return windows.Type(ctx, "@7", "hello") },
		"Windows.Enter":  func() error { return windows.Enter(ctx, "@7") },
		"Windows.Close":  func() error { return windows.Close(ctx, "@7") },
		"Windows.Rename": func() error { return windows.Rename(ctx, "@7", "x") },
		"Runner.Close":   func() error { return runner.Close(ctx, "mw-gq6_4") },
		"Runner.Status":  func() error { _, err := runner.Status(ctx, "mw-gq6_4"); return err },
		"Terminal.Type":  func() error { return terminal.Type(ctx, "probe", "hello") },
		"Terminal.Press": func() error { return terminal.Press(ctx, "probe", "Enter") },
	}
	for name, call := range calls {
		var err error
		within(t, name, func() { err = call() })
		if err == nil {
			t.Errorf("%s: a tmux that never answered gave no error", name)
		} else if !strings.Contains(err.Error(), "did not finish") {
			t.Errorf("%s: the error does not say the call ran out of time: %v", name, err)
		}
	}
}

// The follower's loop goes on past a nudge whose tmux hangs: the next pass
// reads the beads' head again and publishes the view.
func TestTheFollowerReadsTheBeadsAgainAfterANudgeWhoseTmuxHangs(t *testing.T) {
	program := fakeTmux(t, "exec sleep 600")
	w := newNudgeWorld(program, hangDeadline)
	appendEvents(t, w.log, events.Event{Kind: events.KindMail, Bead: "mw-m1", Detail: "deputy"})
	if err := w.nudge.Nudge(context.Background()); err != nil { // the seat starts at the head
		t.Fatal(err)
	}
	appendEvents(t, w.log, events.Event{Kind: events.KindMail, Bead: "mw-m2", Detail: "deputy"})

	ctx, stop := context.WithTimeout(context.Background(), longWait)
	defer stop()
	head := &apptest.FakeHead{Heads: []string{"a", "b", "c"}}
	var published atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- application.EventFollow{
			Head:    head,
			Log:     w.log,
			Feed:    apptest.NewFakeTracker(),
			Cursors: &apptest.FakeFollowCursors{},
			Nudger:  w.nudge,
			Publish: func(context.Context) error { published.Add(1); return nil },
			Sleep: func(ctx context.Context, _ time.Duration) error {
				if published.Load() >= 3 {
					stop()
				}
				return ctx.Err()
			},
			Err: &w.err,
		}.Run(ctx)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(longWait + time.Second):
		t.Fatal("the follower is held by a tmux that never answers")
	}
	if got := published.Load(); got < 3 {
		t.Fatalf("the follower published %d views over three heads, said %q", got, w.err.String())
	}
}

// On 2026-12-25 the whole host stalled, one `tmux list-panes` got no answer in
// its deadline, and Wait ended the wait for a batch's fixer with the error:
// tmux answered again seconds later, to a batch already held (mw-gq6.2211).
func TestWaitGoesOnPastALookThatDidNotAnswer(t *testing.T) {
	// The first look hangs; after it the fixer's command has ended well.
	var (
		status application.SessionStatus
		err    error
	)
	for _, deadline := range callDeadlines {
		program := fakeTmux(t, `if [ -e "$dir/hung-once" ]; then echo '1|0|'; [ "$1" != list-panes ] || : > "$dir/ended"; else touch "$dir/hung-once"; exec sleep 600; fi`)
		// The limit ends a run whose every look started too late to leave
		// hung-once, long before UnansweredLimit would.
		runner := tmux.New(tmux.WithProgram(program), tmux.WithCallDeadline(deadline), tmux.WithUnansweredLimit(3*deadline))
		within(t, "Wait", func() { status, err = runner.Wait(context.Background(), "mw-batch") })
		if reachedEnd(program) {
			break
		}
	}
	if err != nil {
		t.Fatalf("one look that was not answered ended the wait: %v", err)
	}
	if status.State != application.StateExited || status.ExitCode != 0 {
		t.Fatalf("Wait said %+v, want the command exited 0", status)
	}
}

// A tmux that never answers again ends the wait at its limit, saying for how
// long it was not heard from.
func TestWaitGivesUpWhenTmuxHasNotAnsweredForItsLimit(t *testing.T) {
	const limit = time.Second
	program := fakeTmux(t, "exec sleep 600")
	runner := tmux.New(tmux.WithProgram(program), tmux.WithCallDeadline(hangDeadline), tmux.WithUnansweredLimit(limit))

	var err error
	began := time.Now()
	within(t, "Wait", func() { _, err = runner.Wait(context.Background(), "mw-batch") })
	if took := time.Since(began); took < limit {
		t.Errorf("Wait gave up after %s, before its limit of %s", took, limit)
	}
	if err == nil {
		t.Fatal("a tmux that never answered gave no error")
	}
	if !strings.Contains(err.Error(), "tmux has not answered for ") || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the error does not say how long tmux did not answer: %v", err)
	}
}

// Each answered look starts the limit again: two looks that are not answered,
// with one that is between them, are longer than the limit together and not
// apart.
func TestWaitStartsItsUnansweredLimitAgainAtEachAnsweredLook(t *testing.T) {
	// The looks in turn: hung, running, hung, ended. has-session says yes.
	var (
		status application.SessionStatus
		err    error
	)
	for _, deadline := range callDeadlines {
		program := fakeTmux(t, `if [ "$1" != list-panes ]; then exit 0; fi
echo . >> "$dir/looks"
case $(wc -l < "$dir/looks") in
1|3) exec sleep 600;;
2) echo '0||';;
*) echo '1|0|'; : > "$dir/ended";;
esac`)
		runner := tmux.New(tmux.WithProgram(program), tmux.WithCallDeadline(deadline),
			tmux.WithUnansweredLimit(deadline*7/4))
		within(t, "Wait", func() { status, err = runner.Wait(context.Background(), "mw-batch") })
		if reachedEnd(program) {
			break
		}
	}
	if err != nil || status.State != application.StateExited {
		t.Fatalf("Wait said %+v, %v, want the command exited", status, err)
	}
}

// A nudge that times out is said on the log and is told again at the next
// nudge: the mail is not marked told and no event is lost.
func TestANudgeThatTimedOutIsSaidAndRetriedAtTheNextNudge(t *testing.T) {
	// The first send-keys hangs, the ones after it work. The Enter that ends
	// the retried line is as far as the fake is needed.
	ctx := context.Background()
	var (
		w     *nudgeWorldT
		said  string
		left  uint64
		typed []byte
		errs  []error
	)
	for _, deadline := range callDeadlines {
		program := fakeTmux(t, `if [ -e "$dir/hung-once" ]; then echo "$@" >> "$dir/typed"; case "$*" in *Enter) : > "$dir/ended";; esac; else touch "$dir/hung-once"; exec sleep 600; fi`)
		w = newNudgeWorld(program, deadline)
		appendEvents(t, w.log, events.Event{Kind: events.KindMail, Bead: "mw-m1", Detail: "deputy"})
		if err := w.nudge.Nudge(ctx); err != nil {
			t.Fatal(err)
		}
		appendEvents(t, w.log, events.Event{Kind: events.KindMail, Bead: "mw-m2", Detail: "deputy"})

		errs = nil
		nudge := func() {
			if err := w.nudge.Nudge(ctx); err != nil {
				errs = append(errs, err)
			}
		}
		within(t, "the nudge", nudge)
		said = w.err.String()
		cur, _ := w.cursors.Load(ctx)
		left = cur["deputy"]

		within(t, "the next nudge", nudge)
		typed, _ = os.ReadFile(filepath.Join(filepath.Dir(program), "typed"))
		if reachedEnd(program) {
			break
		}
	}

	for _, err := range errs {
		t.Error(err)
	}
	if !strings.Contains(said, "typing the nudge into deputy-2026-11-02-01") || !strings.Contains(said, "did not finish") {
		t.Fatalf("the timed-out nudge was not said on the log: %q", said)
	}
	if left != 1 {
		t.Fatalf("the seat's cursor moved to %d after a nudge that did not get typed, want it left at 1", left)
	}
	if !strings.Contains(string(typed), "New mail for deputy: 1 message(s): mw-m2.") {
		t.Fatalf("the next nudge did not tell the mail again: typed %q", typed)
	}
	if cur, _ := w.cursors.Load(ctx); cur["deputy"] != 2 {
		t.Fatalf("the cursor is %d after the retry went through, want 2", cur["deputy"])
	}
}

type nudgeWorldT struct {
	log     *apptest.FakeEventLog
	cursors *apptest.FakeNudgeCursors
	err     bytes.Buffer
	nudge   *application.EventNudge
}

// newNudgeWorld is an EventNudge for the deputy over the real Windows adapter
// run on program, in place of tmux.
func newNudgeWorld(program string, deadline time.Duration) *nudgeWorldT {
	w := &nudgeWorldT{log: &apptest.FakeEventLog{}, cursors: &apptest.FakeNudgeCursors{}}
	subs := &apptest.FakeSubscribeFiles{}
	subs.Set("deputy", `kinds = ["mail"]`)
	w.nudge = &application.EventNudge{
		Log:      w.log,
		Subs:     subs,
		Cursors:  w.cursors,
		Terminal: tmux.NewWindows(tmux.WithProgram(program), tmux.WithCallDeadline(deadline)),
		Err:      &w.err,
	}
	return w
}

func appendEvents(t *testing.T, log *apptest.FakeEventLog, evs ...events.Event) {
	t.Helper()
	for _, e := range evs {
		e.Ts = time.Date(2026, 11, 2, 13, 0, 0, 0, time.UTC)
		e.Lane = events.LaneNormal
		if _, err := log.Append(context.Background(), []events.Event{e}); err != nil {
			t.Fatal(err)
		}
	}
}
