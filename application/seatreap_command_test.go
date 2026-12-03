package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// aWatchOfAWindowRunning is a reaper on a finished window in which the given
// processes run below the pane, as the process lister reports them.
func aWatchOfAWindowRunning(t *testing.T, commands ...string) (application.SeatReap, *apptest.FakeWindows, *aClock, *memoryLog) {
	t.Helper()
	windows, files := aFinishedWindow(t)
	for _, command := range commands {
		windows.RunsCommand("@3", command)
	}
	clock := &aClock{now: time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)}
	log := &memoryLog{}
	return application.SeatReap{
		Seats: files, Terminal: windows, Log: log,
		Seat: "mayor", Host: "laptop", Window: "@3", WhenIdle: true,
		Interval: 30 * time.Second, Limit: 3 * time.Hour,
		Now: clock.Now, Sleep: clock.Sleep,
	}, windows, clock, log
}

const landCommand = "mw land lampas --only mw-u2w5klk.494"

func TestAWindowRunningMwLandIsNotClosedUntilTheLandEnds(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t,
		"claude --dangerously-skip-permissions", "/bin/bash -c eval 'mw land lampas'", landCommand)
	endsAt := clock.now.Add(10 * time.Minute)
	sleep := reap.Sleep
	reap.Sleep = func(ctx context.Context, d time.Duration) error {
		if !clock.now.Before(endsAt) {
			windows.EndsCommand("@3", landCommand)
		}
		return sleep(ctx, d)
	}

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed {
		t.Fatalf("expected the window closed once the land ended, it ended %q with %v", report.Outcome, err)
	}
	if clock.now.Before(endsAt) {
		t.Errorf("the window was closed at %s, before the land ended at %s", clock.now, endsAt)
	}
	waiting := 0
	for _, line := range log.lines {
		if strings.Contains(line, "waiting: "+landCommand+" runs in this window") {
			waiting++
		}
	}
	if waiting != 1 || len(log.lines) != 3 {
		t.Errorf("expected armed, one waiting line naming the command and closed, got %q", log.lines)
	}
}

func TestAWindowRunningAMwLandForFortyFiveMinutesIsNotClosedAndIsClosedAfterTheLandEnds(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t, "claude", "/bin/bash -c eval 'mw land lampas'", "mw land lampas --only X")
	endsAt := clock.now.Add(45 * time.Minute)
	sleep := reap.Sleep
	reap.Sleep = func(ctx context.Context, d time.Duration) error {
		if !clock.now.Before(endsAt) {
			windows.EndsCommand("@3", "mw land lampas --only X")
		}
		return sleep(ctx, d)
	}

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed {
		t.Fatalf("expected the window closed once the land ended, it ended %q with %v", report.Outcome, err)
	}
	if clock.now.Before(endsAt) {
		t.Errorf("the window was closed at %s, before the land ended at %s", clock.now, endsAt)
	}
	if strings.Contains(strings.Join(log.lines, "\n"), "gave up waiting") {
		t.Errorf("the reaper gave up waiting for a land: %q", log.lines)
	}
}

func TestAWaitForARunningBuildGivesUpAfterTheAgentWait(t *testing.T) {
	reap, windows, clock, log := aWatchOfAWindowRunning(t, "go test ./...")
	armed := clock.now

	report, err := reap.Run(context.Background())

	if err != nil || report.Outcome != application.ReapClosed {
		t.Fatalf("expected the window closed past the cap, it ended %q with %v", report.Outcome, err)
	}
	if got := clock.now.Sub(armed); got < 30*time.Minute || got > 31*time.Minute {
		t.Errorf("expected the window closed about 30 minutes in, it was closed %s in", got)
	}
	if len(windows.ClosedIDs()) != 1 {
		t.Errorf("expected the window closed once, got %v", windows.ClosedIDs())
	}
	if len(log.lines) != 4 || !strings.Contains(log.lines[2], "gave up waiting for the running command after 30m0s; closing over it (go test ./...)") {
		t.Errorf("expected armed, waiting, gave up waiting naming the command, and closed, got %q", log.lines)
	}
}

func TestAReapThatReachesItsLimitWithALandRunningClosesNothingAndLogsTheCommand(t *testing.T) {
	for _, command := range []string{landCommand, "mw retry mw-abc.1", "mw sync"} {
		reap, windows, _, log := aWatchOfAWindowRunning(t, command)
		reap.Limit = 2 * time.Hour

		report, err := reap.Run(context.Background())

		if err == nil || report.Outcome != application.ReapGaveUp || len(windows.ClosedIDs()) != 0 {
			t.Errorf("%s: expected the watch to give up and close nothing, it ended %q with %v, closed %v", command, report.Outcome, err, windows.ClosedIDs())
		}
		if !strings.Contains(strings.Join(log.lines, "\n"), command) {
			t.Errorf("%s: the log does not name the command: %q", command, log.lines)
		}
	}
}

func TestAWindowWhoseOnlyCommandsAreWaitsIsClosedAsIdle(t *testing.T) {
	for name, commands := range map[string][]string{
		"events wait":  {"claude", "/bin/bash -c eval 'mw events wait'", "mw events wait --for mayor --limit 50m"},
		"talk wait":    {"/home/jwhite/bin/mw talk wait"},
		"a shell":      {"-bash", "/bin/sh"},
		"the reaper":   {"mw seat reap mayor --window @3"},
		"nothing":      {},
		"both a waits": {"mw events wait --for mayor", "mw talk wait"},
	} {
		reap, windows, _, log := aWatchOfAWindowRunning(t, commands...)

		report, err := reap.Run(context.Background())

		if err != nil || report.Outcome != application.ReapClosed {
			t.Fatalf("%s: expected the window closed, it ended %q with %v", name, report.Outcome, err)
		}
		if len(windows.ClosedIDs()) != 1 || len(log.lines) != 2 {
			t.Errorf("%s: expected only an armed line and a closed line, got %q", name, log.lines)
		}
	}
}

func TestACommandThatCannotBeListedIsNotClosedOver(t *testing.T) {
	reap, windows, _, _ := aWatchOfAWindowRunning(t)
	windows.Err = nil
	reap.Terminal = unlisted{windows}
	reap.Limit = 10 * time.Minute

	report, err := reap.Run(context.Background())

	if err == nil || report.Outcome != application.ReapGaveUp || len(windows.ClosedIDs()) != 0 {
		t.Errorf("expected the watch to give up and close nothing, it ended %q with %v, closed %v", report.Outcome, err, windows.ClosedIDs())
	}
}

// unlisted is a terminal whose process list cannot be read.
type unlisted struct{ *apptest.FakeWindows }

func (unlisted) RunningCommands(context.Context, string) ([]string, error) {
	return nil, context.DeadlineExceeded
}

func TestRunningCommandSaysWhichCommandsHoldAWindow(t *testing.T) {
	cases := []struct {
		name     string
		commands []string
		withNext bool
		want     string
	}{
		{"mw land", []string{"claude", "/usr/local/bin/mw land lampas --only X"}, false, "/usr/local/bin/mw land lampas --only X"},
		{"mw sync", []string{"mw sync"}, false, "mw sync"},
		{"mw grist", []string{"mw grist eval app kind --example e"}, false, "mw grist eval app kind --example e"},
		{"mw retry", []string{"mw retry mw-abc.1"}, false, "mw retry mw-abc.1"},
		{"flags before the subcommand", []string{"mw --host yoga land lampas"}, false, "mw --host yoga land lampas"},
		{"a build", []string{"go test ./..."}, false, "go test ./..."},
		{"make", []string{"make test"}, false, "make test"},
		{"the first that holds it", []string{"mw events wait --for mayor", "mw sync", "mw land x"}, false, "mw sync"},
		{"mw events wait", []string{"mw events wait --for mayor --limit 50m"}, false, ""},
		{"mw talk wait", []string{"mw talk wait"}, false, ""},
		{"the reaper", []string{"mw seat reap mayor"}, false, ""},
		{"mw seat take is a command", []string{"mw seat take mayor"}, false, "mw seat take mayor"},
		{"a shell and the session", []string{"-bash", "claude --resume", "/bin/bash -c eval 'mw land x'"}, false, ""},
		{"mw next is the reaper's own look", []string{"mw next mw-abc"}, false, ""},
		{"mw next to a closer that looks once", []string{"mw next mw-abc"}, true, "mw next mw-abc"},
		{"mw-heavy under sh", []string{"claude", "/bin/sh /home/jwhite/millwright/contrib/mw-heavy npm run -s lxx:pending -- --book isa --batch 2"}, false, "/bin/sh /home/jwhite/millwright/contrib/mw-heavy npm run -s lxx:pending -- --book isa --batch 2"},
		{"sh /x/contrib/mw-heavy", []string{"sh /x/contrib/mw-heavy npm run -s lxx:pending"}, false, "sh /x/contrib/mw-heavy npm run -s lxx:pending"},
		{"mw-heavy itself", []string{"contrib/mw-heavy make test"}, false, "contrib/mw-heavy make test"},
		{"npm run", []string{"npm run test"}, false, "npm run test"},
		{"npx vitest", []string{"npx vitest run"}, false, "npx vitest run"},
		{"node script", []string{"node scripts/x.js"}, false, "node scripts/x.js"},
		{"vitest", []string{"vitest run"}, false, "vitest run"},
		{"node by path", []string{"/usr/bin/node /home/x/app/node_modules/.bin/vitest run"}, false, "/usr/bin/node /home/x/app/node_modules/.bin/vitest run"},
		{"a shell running some other script", []string{"/bin/sh /x/contrib/other npm"}, false, ""},
		{"the session's own node helpers", []string{"node /home/jwhite/.claude/plugins/x/server.js", "npm exec @modelcontextprotocol/server-memory", "node /usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, false, ""},
		{"something that only mentions mw", []string{"vim mw land notes"}, false, ""},
		{"nothing", nil, false, ""},
	}
	for _, tc := range cases {
		got, held := application.RunningCommand(tc.commands, tc.withNext)
		if got != tc.want || held != (tc.want != "") {
			t.Errorf("%s: RunningCommand = %q, %v; want %q", tc.name, got, held, tc.want)
		}
	}
}

func TestAWindowRunningABuildIsNotFinishedUntilItEndsOrHasRunAHalfHourPastTheHandoff(t *testing.T) {
	const build = "go test ./..."
	reap, windows, clock, _ := aWatchOfAWindowRunning(t, build)
	window := application.ReapWindow{ID: "@3", Name: "mayor-2026-09-19-12", Opened: time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)}
	// The newest handoff was written at 11:00.
	clock.now = time.Date(2026, 9, 19, 11, 10, 0, 0, time.UTC)

	if _, finished := reap.Finished(context.Background(), window); finished {
		t.Fatalf("a window with %q running was finished", build)
	}
	windows.EndsCommand("@3", build)
	if _, finished := reap.Finished(context.Background(), window); !finished {
		t.Errorf("a window with nothing running was not finished")
	}
	windows.RunsCommand("@3", build)
	clock.now = clock.now.Add(time.Hour)
	if _, finished := reap.Finished(context.Background(), window); !finished {
		t.Errorf("a window whose command ran an hour past the handoff was never finished")
	}
}

func TestAWindowRunningALandIsNeverFinishedWhileItRuns(t *testing.T) {
	for _, command := range []string{landCommand, "mw next mw-abc", "mw retry mw-abc.1", "mw sync"} {
		reap, windows, clock, _ := aWatchOfAWindowRunning(t, command)
		window := application.ReapWindow{ID: "@3", Name: "mayor-2026-09-19-12", Opened: time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)}
		clock.now = time.Date(2026, 9, 19, 11, 10, 0, 0, time.UTC).Add(3 * time.Hour)

		if _, finished := reap.Finished(context.Background(), window); finished {
			t.Errorf("a window with %q running three hours past the handoff was finished", command)
		}
		windows.EndsCommand("@3", command)
		if _, finished := reap.Finished(context.Background(), window); !finished {
			t.Errorf("a window with %q ended was not finished", command)
		}
	}
}
