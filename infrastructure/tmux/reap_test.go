package tmux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// The screens here are what Claude Code prints, cut down to the lines that
// say what it is doing: the rest of the screen never decides anything.
func TestClassifyPane(t *testing.T) {
	const rule = "────────────────────────────────────────\n"
	cases := []struct {
		name   string
		screen string
		want   application.PaneState
	}{
		{"an empty input line is a prompt mark and a no-break space",
			"● Done.\n\n" + rule + "❯\u00a0\n" + rule + "  ? for shortcuts\n", application.PaneIdle},
		{"an empty input line with a plain space", "❯ \n", application.PaneIdle},
		{"an empty input line with nothing after the mark", "❯\n", application.PaneIdle},
		{"text on the input line is a draft, not idle", rule + "❯ half a sente\n" + rule, application.PaneDraft},
		{"text after a no-break space is a draft", "❯\u00a0half a sente\n", application.PaneDraft},
		{"an unsent boot prompt after a finished turn is a draft",
			"● Handoff written.\n\n" + rule + "❯ Standing instructions: arm mw events wait. Woken for: Mayor 550 jobs 23-26\n" + rule + "  ? for shortcuts\n", application.PaneDraft},
		{"text on the input line of a working session is working",
			"✻ Thinking… (12s · esc to interrupt)\n" + rule + "❯ half a sente\n" + rule, application.PaneWorking},
		{"a menu's selected choice is a question, not a draft", "Do you want to proceed?\n❯ 1. Yes\n  2. No\n", application.PaneInput},
		{"a working session says how to interrupt it", "✻ Thinking… (12s · esc to interrupt)\n\n❯\u00a0\n", application.PaneWorking},
		{"a screen with no prompt on it is not idle", "Do you want to proceed?\n 1. Yes\n 2. No\n", application.PaneInput},
		{"a blank screen is not idle", "\n\n\n", application.PaneInput},
		{"a mark that is not at the start of a line is not the input line", "  ❯\u00a0\n", application.PaneInput},
		{"claude's theme screen is its first-run screen",
			"Welcome to Claude Code v2.1.282\n\nLet's get started.\n\nChoose the text style that looks best with your terminal\nTo change this later, run /theme\n1. Auto (match terminal)\n2. Dark mode\n",
			application.PaneFirstRun},
		{"claude's login menu is its first-run screen",
			"Select login method:\n1. Claude account with subscription\n2. Anthropic Console account\n",
			application.PaneFirstRun},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyPane(tc.screen); got != tc.want {
				t.Errorf("classifyPane(%q) = %q, want %q", tc.screen, got, tc.want)
			}
		})
	}
}

// A seat stopped at the usage limit is neither idle nor a person's draft
// (mw-gq6.473): on 2026-10-15 the Mayor's window @138 sat 2h12m on the limit
// menu, read as text on its input line, and a pane that chose "Stop and wait"
// sits at an empty input line under the notice, read as idle, so the reapers
// and wakers nudged it, restarted it into the same limit or never closed it.
func TestClassifyPaneReadsTheUsageLimit(t *testing.T) {
	const rule = "────────────────────────────────────────\n"
	cases := []struct {
		name   string
		screen string
		want   application.PaneState
	}{
		{"the limit menu is the limit",
			"● Reading the newest handoff first.\n\n" +
				"  ⎿  You've hit your weekly limit · resets Oct 16, 7am (UTC)\n\n" +
				" │ What do you want to do?\n" +
				" │ ❯ 1. Stop and wait for limit to reset\n" +
				" │   2. Switch to usage credits\n" +
				" │   3. Upgrade your plan\n", application.PaneLimited},
		{"the notice above an empty input line is the limit",
			"● Reading the newest handoff first.\n\n  ⎿  You’ve hit your session limit · resets 3pm\n\n" + rule + "❯\u00a0\n" + rule + "  ? for shortcuts\n",
			application.PaneLimited},
		{"a notice in escapes is the limit",
			"  \x1b[2m⎿\x1b[0m  \x1b[31mYou've hit your weekly limit · resets Oct 16, 7am (UTC)\x1b[0m\n" + rule + "❯\u00a0\n" + rule,
			application.PaneLimited},
		{"a session at work under the notice is working",
			"  ⎿  You've hit your weekly limit · resets Oct 16, 7am (UTC)\n● Trying again.\n✻ Thinking… (3s · esc to interrupt)\n❯\u00a0\n",
			application.PaneWorking},
		{"a notice the session worked past is idle",
			"  ⎿  You've hit your weekly limit · resets Oct 16, 7am (UTC)\n" + strings.Repeat("● Filed it.\n", application.PaneLimitTail) + "❯\u00a0\n",
			application.PaneIdle},
		{"the limit's words quoted in a reply are not the limit",
			"● The Builders said they hit your weekly limit, so I held dispatch.\n❯\u00a0\n", application.PaneIdle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyPane(tc.screen); got != tc.want {
				t.Errorf("classifyPane(%q) = %q, want %q", tc.screen, got, tc.want)
			}
		})
	}
}

func TestTheLimitIsReadOffTheScreenWithoutItsEscapes(t *testing.T) {
	screen := "  \x1b[2m⎿\x1b[0m  \x1b[31mYou've hit your weekly limit · resets Oct 16, 7am (UTC)\x1b[0m\n❯\u00a0\n"
	shown, on := application.PaneUsageLimit(application.StripEscapes(screen))
	if !on || shown != "⎿  You've hit your weekly limit · resets Oct 16, 7am (UTC)" {
		t.Errorf("expected the notice without its escapes, got %q (%v)", shown, on)
	}
}

// Claude Code paints a suggested next prompt on an empty input line as dim
// text. It is not something a person typed: capture-pane -e keeps the dim
// escape, and only undimmed text after the mark is a draft.
func TestClassifyPaneReadsGhostSuggestionsAsAnEmptyInputLine(t *testing.T) {
	cases := []struct {
		name   string
		screen string
		want   application.PaneState
	}{
		{"a dim suggestion after the mark is an empty input line",
			"❯\u00a0\x1b[2mWait for the Mayor's next mail.\x1b[0m\n", application.PaneIdle},
		{"a dim suggestion after a coloured mark is an empty input line",
			"\x1b[38;5;153m❯\x1b[39m\u00a0\x1b[2mthe dot is green\x1b[0m\n", application.PaneIdle},
		{"a dim suggestion ended by normal intensity is an empty input line",
			"❯ \x1b[1;2mthe dot is green\x1b[22m\n", application.PaneIdle},
		{"a colour's own 2 is not dim: text in 38;2;r;g;b is a draft",
			"❯ \x1b[38;2;10;20;30mhalf a sente\x1b[0m\n", application.PaneDraft},
		{"undimmed text after the mark is a draft",
			"❯\u00a0half a sente\n", application.PaneDraft},
		{"undimmed text after a reset is a draft",
			"❯ \x1b[2mthe dot is green\x1b[0m and more\n", application.PaneDraft},
		{"dim text with a typed draft before it is a draft",
			"❯ half\x1b[2m a suggestion\x1b[0m\n", application.PaneDraft},
		{"an escape that draws no text leaves the input line empty",
			"❯\x1b[7m \x1b[27m\x1b[0m\n", application.PaneIdle},
		{"a working session with a dim word in its marker is still working",
			"✻ Thinking… (12s · \x1b[2mesc\x1b[0m to interrupt)\n❯\u00a0\n", application.PaneWorking},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyPane(tc.screen); got != tc.want {
				t.Errorf("classifyPane(%q) = %q, want %q", tc.screen, got, tc.want)
			}
		})
	}
}

// The captured screens in testdata are shared with contrib/mail-notify's own
// test, so that the notifier and the tick and reaper answer the same.
func TestClassifyPaneOnCapturedScreens(t *testing.T) {
	for file, want := range map[string]application.PaneState{
		"testdata/ghost-suggestion.txt": application.PaneIdle,
		"testdata/real-draft.txt":       application.PaneDraft,
	} {
		screen, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := classifyPane(string(screen)); got != want {
			t.Errorf("classifyPane(%s) = %q, want %q", file, got, want)
		}
	}
}

func TestNoServerIsAnAnswerNotAFailure(t *testing.T) {
	for _, said := range []string{
		"tmux list-windows -a: exit status 1: no server running on /tmp/tmux-1000/mw-test",
		"tmux list-windows -a: exit status 1: error connecting to /tmp/tmux-1000/mw-test (No such file or directory)",
	} {
		if !noServer(errString(said)) {
			t.Errorf("expected %q to be read as no server", said)
		}
	}
	if noServer(errString("tmux list-windows -a: exit status 1: protocol version mismatch")) {
		t.Errorf("a protocol mismatch is a failure, not an absence")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestOnlyAWindowIDIsClosable(t *testing.T) {
	for _, id := range []string{"@0", "@3", "@117"} {
		if err := windowID(id); err != nil {
			t.Errorf("expected %s to be a window id: %v", id, err)
		}
	}
	// A name or a pattern would have tmux choose the window.
	for _, not := range []string{"", "@", "3", "mayor-2026-09-19-12", "mayor-*", "=mayor:", "@3.1", "@3 ", ":", "%3", "@x"} {
		if err := windowID(not); err == nil {
			t.Errorf("expected %q to be refused as a window id", not)
		}
	}
}

func TestInputLineTextIsTheUndimmedDraftOnTheLastPromptLine(t *testing.T) {
	for name, tc := range map[string]struct{ screen, want string }{
		"empty":                            {"❯ \n", ""},
		"a draft":                          {"❯ New events for mayor: 2. Run mw events tail --since 3352.\n", "New events for mayor: 2. Run mw events tail --since 3352."},
		"suggestion":                       {"❯ \x1b[2mrun the tests\x1b[0m\n", ""},
		"an earlier prompt in the history": {"❯ old words\nreply\n❯ \n", ""},
		"no prompt":                        {"working...\n", ""},
	} {
		if got := application.InputDraft(tc.screen); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestNextBelowFindsAMwNextInThePaneTree(t *testing.T) {
	processes := `    1     0 /sbin/init
  100     1 -bash
  200   100 claude --resume
  300   200 /bin/bash -c mw next mw-86e9r1.25 --no-dispatch
  310   300 /home/jwhite/millwright/bin/mw next mw-86e9r1.25 --no-dispatch
  320   310 go test ./...
  900     1 /home/jwhite/millwright/bin/mw next mw-other
`
	cases := []struct {
		name      string
		roots     []string
		processes string
		story     string
		running   bool
	}{
		{"a mw next below the pane's process", []string{"100"}, processes, "mw-86e9r1.25", true},
		{"a mw next in another tree is not this window's", []string{"320"}, processes, "", false},
		{"a mw next that names no story", []string{"1"}, "  5 1 mw next\n", "", true},
		{"flags before the story are skipped", []string{"1"}, "  5 1 mw next --no-dispatch mw-abc\n", "mw-abc", true},
		{"a shell that only mentions mw next is not one", []string{"1"}, "  5 1 bash -c echo mw next mw-abc\n", "", false},
		{"another mw command is not mw next", []string{"1"}, "  5 1 mw seat reap --seat mayor\n", "", false},
		{"no processes", []string{"1"}, "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			story, running := nextBelow(tc.roots, tc.processes)
			if story != tc.story || running != tc.running {
				t.Errorf("nextBelow = %q, %v; want %q, %v", story, running, tc.story, tc.running)
			}
		})
	}
}

func TestScreenNotLoggedInWantsTheStatusLineNotAQuotation(t *testing.T) {
	cases := map[string]bool{
		"\x1b[2m  Not logged in · Run /login\x1b[0m\n> ": true,
		"cmd/mw/doctor.go:12: \"Not logged in\"":         false,
		"Welcome back":                                   false,
	}
	for screen, want := range cases {
		if got := screenNotLoggedIn(screen); got != want {
			t.Errorf("screenNotLoggedIn(%q) = %v, want %v", screen, got, want)
		}
	}
}

func TestCommandsBelowListsEveryProcessUnderThePaneNearestFirst(t *testing.T) {
	processes := `    1     0 /sbin/init
  100     1 -bash
  200   100 claude --resume
  300   200 /bin/bash -c eval 'mw land lampas --only mw-u2w5klk.494'
  310   300 /home/jwhite/millwright/bin/mw land lampas --only mw-u2w5klk.494
  320   310 go test ./...
  900     1 /home/jwhite/millwright/bin/mw land other
`
	got := commandsBelow([]string{"100"}, processes)
	want := []string{
		"claude --resume",
		"/bin/bash -c eval 'mw land lampas --only mw-u2w5klk.494'",
		"/home/jwhite/millwright/bin/mw land lampas --only mw-u2w5klk.494",
		"go test ./...",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("commandsBelow = %q; want %q", got, want)
	}
	if got := commandsBelow([]string{"320"}, processes); len(got) != 0 {
		t.Errorf("a pane with nothing below it holds %q", got)
	}
}

func TestProjectDirNameIsTheWorkingDirectoryWithEveryOtherCharacterADash(t *testing.T) {
	got := projectDirName("/home/jwhite/.mw-worktrees/mw-g2cslw4.1")
	if want := "-home-jwhite--mw-worktrees-mw-g2cslw4-1"; got != want {
		t.Errorf("projectDirName = %q; want %q", got, want)
	}
}

func TestClaudeBelowFindsTheSessionsBelowThePaneAndTheIdTheyNameIfAny(t *testing.T) {
	processes := `    1     0 /sbin/init
  100     1 -bash
  200   100 claude --dangerously-skip-permissions --resume abc-123 --model x
  300   200 /bin/sh /home/x/contrib/mw-heavy npm run lxx:pending
  400   100 claude
  900     1 claude --resume other
`
	got := claudeBelow([]string{"100"}, processes)
	if len(got) != 2 || got[0] != (claudeProcess{pid: "200", id: "abc-123"}) || got[1] != (claudeProcess{pid: "400"}) {
		t.Errorf("claudeBelow = %v", got)
	}
}

func TestNewestSubagentIsTheTranscriptWrittenLastOfTheSessionsOfTheProject(t *testing.T) {
	projects := t.TempDir()
	cwd := "/home/x/.work/story-1"
	write := func(session, name string, at time.Time) {
		t.Helper()
		dir := filepath.Join(projects, projectDirName(cwd), session, "subagents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "agent-"+name+".jsonl")
		if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	noon := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	write("sess-a", "old", noon.Add(-time.Hour))
	write("sess-a", "a093d33834f0c2792", noon)
	write("sess-b", "other", noon.Add(-time.Minute))

	agent, written, found := newestSubagent(projects, cwd, "")
	if !found || agent != "a093d33834f0c2792" || !written.Equal(noon) {
		t.Errorf("newestSubagent = %q, %v, %v", agent, written, found)
	}
	agent, _, found = newestSubagent(projects, cwd, "sess-b")
	if !found || agent != "other" {
		t.Errorf("newestSubagent of sess-b = %q, %v", agent, found)
	}
	if _, _, found := newestSubagent(projects, "/home/x/elsewhere", ""); found {
		t.Errorf("a project with no sessions has a subagent")
	}
}
