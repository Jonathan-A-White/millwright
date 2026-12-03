package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// A window whose session has a background subagent writing its transcript is
// not closed over it, though its pane reads idle and no command runs below it
// (mw-gq6.1825): a Clerk between two tool calls has no child process at all.
func TestAWindowWhoseSubagentWroteItsTranscriptRecentlyIsNotClosed(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t)
	start := clock.now
	// The subagent writes every minute for twelve minutes, then goes quiet.
	sleep := reap.Sleep
	reap.Sleep = func(ctx context.Context, d time.Duration) error {
		if clock.now.Sub(start) < 12*time.Minute {
			windows.WritesSubagent("@3", "a093d33834f0c2792", clock.now)
		}
		return sleep(ctx, d)
	}

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed {
		t.Fatalf("expected the window closed once the subagent was quiet, it ended %q with %v", report.Outcome, err)
	}
	if got := clock.now.Sub(start); got < 16*time.Minute || got > 18*time.Minute {
		t.Errorf("expected the window closed about 5 minutes after the last write, it was closed %s in", got)
	}
	waiting := 0
	for _, line := range log.lines {
		if strings.Contains(line, "a093d33834f0c2792") {
			waiting++
		}
	}
	if waiting != 1 || len(log.lines) != 3 {
		t.Errorf("expected armed, one waiting line naming the subagent and closed, got %q", log.lines)
	}
}

func TestAWindowWhoseSubagentWroteLongAgoIsClosedAsIdle(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t)
	windows.WritesSubagent("@3", "a093d33834f0c2792", clock.now.Add(-6*time.Minute))

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed || len(log.lines) != 2 {
		t.Errorf("expected the window closed with only an armed and a closed line, it ended %q with %v: %q", report.Outcome, err, log.lines)
	}
}

func TestAWindowWhoseSubagentNeverGoesQuietIsClosedAfterTheAgentWait(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t)
	armed := clock.now
	sleep := reap.Sleep
	reap.Sleep = func(ctx context.Context, d time.Duration) error {
		windows.WritesSubagent("@3", "a093d33834f0c2792", clock.now)
		return sleep(ctx, d)
	}

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed {
		t.Fatalf("expected the window closed past the cap, it ended %q with %v", report.Outcome, err)
	}
	if got := clock.now.Sub(armed); got < 30*time.Minute || got > 31*time.Minute {
		t.Errorf("expected the window closed about 30 minutes in, it was closed %s in", got)
	}
	if len(log.lines) != 4 || !strings.Contains(log.lines[2], "gave up waiting for the subagent after 30m0s; closing over it (a093d33834f0c2792") {
		t.Errorf("expected armed, waiting, gave up waiting naming the subagent, and closed, got %q", log.lines)
	}
}

func TestAWindowWhoseSubagentCannotBeLookedForIsNotClosedOver(t *testing.T) {
	reap, windows, _, _ := aWatchOfAWindowRunning(t)
	reap.Terminal = unwatched{windows}
	reap.Limit = 10 * time.Minute

	report, err := reap.Run(context.Background())

	if err == nil || report.Outcome != application.ReapGaveUp || len(windows.ClosedIDs()) != 0 {
		t.Errorf("expected the watch to give up and close nothing, it ended %q with %v, closed %v", report.Outcome, err, windows.ClosedIDs())
	}
}

// unwatched is a terminal whose session's subagents cannot be looked for.
type unwatched struct{ *apptest.FakeWindows }

func (unwatched) SubagentWrite(context.Context, string) (string, time.Time, bool, error) {
	return "", time.Time{}, false, context.DeadlineExceeded
}

func TestAWindowWithAQuietSubagentIsFinishedAndOneWithALiveOneIsNot(t *testing.T) {
	reap, windows, clock, _ := aWatchOfAWindowRunning(t)
	window := application.ReapWindow{ID: "@3", Name: "mayor-2026-09-19-12", Opened: time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)}
	clock.now = time.Date(2026, 9, 19, 11, 10, 0, 0, time.UTC)

	windows.WritesSubagent("@3", "a1", clock.now.Add(-time.Minute))
	if _, finished := reap.Finished(context.Background(), window); finished {
		t.Errorf("a window whose subagent wrote a minute ago was finished")
	}
	windows.WritesSubagent("@3", "a1", clock.now.Add(-6*time.Minute))
	if _, finished := reap.Finished(context.Background(), window); !finished {
		t.Errorf("a window whose subagent was quiet for six minutes was not finished")
	}
}
