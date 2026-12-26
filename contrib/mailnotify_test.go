package contrib_test

// This test drives contrib/mail-notify, the script that types one line into the
// live Mayor's tmux window when mail arrives. It never touches tmux's default
// server, the real vault, the real beads or the real mw: the script is run with
// a private tmux socket (MW_TMUX_SOCKET), a temporary vault and state
// directory, and stand-ins for bd and mw on the front of PATH. Nothing here may
// be changed to run without them.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const (

	// The empty input line of Claude Code: the prompt mark and a no-break space.
	emptyPrompt = `printf '\342\235\257\302\240\n'`
)

// announce is the line the notifier types for new mail naming these ids: the
// count, then the first ten ids and "and <n> more" after them (mw-gq6.678).
func announce(ids ...string) string {
	shown := ids
	if len(shown) > 10 {
		shown = shown[:10]
	}
	named := strings.Join(shown, ", ")
	if more := len(ids) - len(shown); more > 0 {
		named += fmt.Sprintf(" and %d more", more)
	}
	return fmt.Sprintf("New mail for mayor: %d message(s): %s. Run bd mail inbox.\n", len(ids), named)
}

const (
	// hungSleep is how long a hung postern snapshot or view sleeps, and
	// hungBound how long a tick running one may take: the timeout under test is
	// 1 s, so a tick that passes hungBound did not kill it, while a loaded host
	// (load 40 of 20 cores, mw-gq6.721) takes seconds for a tick's own shell
	// work and stays far under it. hungSleep is past the 60 s a contrib script
	// is let run, so a timeout that does not fire fails the tick too.
	hungSleep = 120 * time.Second
	hungBound = 30 * time.Second
)

// killedElapsed matches the one log line a snapshot the timeout killed
// leaves: a mention of the kill and how many seconds it ran before it.
var killedElapsed = regexp.MustCompile(`killed after \d+s`)

// A pane script for each state the Mayor's window can be in. Each ends in a cat
// that writes whatever is typed into it to $MW_TEST_DIR/typed, so that a test
// can say exactly what reached the window.
var panes = map[string]string{
	"idle":     emptyPrompt,
	"busy":     `printf 'working (esc to interrupt)\n'; ` + emptyPrompt,
	"has-text": `printf '\342\235\257 a half-written thought'`,

	// The harness parked at its usage limit (mw-gq6.519): the notice and the
	// limit menu above an empty input line, the arrow on the second choice or
	// on the first. Each waits for $MW_TEST_DIR/reset, then clears the screen
	// and draws an empty prompt, as the harness does when the limit resets.
	"limit-menu": limitScreen(`printf "  \342\216\277  You've hit your weekly limit \302\267 resets 3pm\n\n"; ` +
		`printf "    1. Stop and wait for limit to reset\n  \342\235\257 2. Switch to usage credits\n\n"; `),
	"limit-menu-selected": limitScreen(`printf "  You've hit your weekly limit \302\267 resets 3pm\n\n"; ` +
		`printf "  \342\235\257 1. Stop and wait for limit to reset\n    2. Switch to usage credits\n\n"; `),
	"limit-prompt": limitScreen(`printf "  Stop and wait for limit to reset\n\n"; `),

	// The screens tmux captured, shared with infrastructure/tmux's test: Claude
	// Code's dim suggested next prompt after the mark, and text a person typed.
	"ghost": `cat "$MW_FIXTURES/ghost-suggestion.txt"`,
	"draft": `cat "$MW_FIXTURES/real-draft.txt"`,

	// Panes that draw what is typed after the prompt mark, as Claude Code does,
	// and take the line only at the Nth Enter, writing it to $MW_TEST_DIR/taken.
	"enter-lost-once": lossyPane(2, 0, 0),
	"enter-never":     lossyPane(1<<20, 0, 0),

	// A session on a loaded host: it draws nothing it is typed for the first
	// two seconds, longer than the script's own waits before it reads back.
	"enter-never-slow": lossyPane(1<<20, 2, 0),

	// A session on a loaded host that takes two seconds to set its terminal
	// (stty), as a host with its cores all busy does to any program it starts
	// (mw-gq6.861).
	"enter-never-slow-terminal": lossyPane(1<<20, 0, 2),
}

// limitScreen is a pane script that draws shown, and an empty input line under
// it, and at $MW_TEST_DIR/reset clears the screen and draws the empty input line
// alone.
func limitScreen(shown string) string {
	return shown + emptyPrompt + `; while [ ! -e "$MW_TEST_DIR/reset" ]; do sleep 0.1; done; ` +
		`printf '\033[2J\033[H'; ` + emptyPrompt
}

// lossyPane is a pane script for a session that ignores every Enter before the
// nth: the typed text stays on the input line, after the prompt mark. Once the
// first key comes it lets lag seconds pass before it draws anything, as a
// session the host does not let run would. It sets its terminal to raw and
// without echo before it draws the prompt, as Claude Code does, so a screen
// that shows the prompt is a pane that reads every key as one key; setup
// seconds are how long the host takes to run stty (mw-gq6.861: a pane that drew
// its prompt first was typed into while the terminal was still cooked and
// echoing, and the line never reached it). After each key it writes the
// input line it holds to $MW_TEST_DIR/pane-buf and the count of keys it has
// read to $MW_TEST_DIR/pane-read, for keysReached's tmux to wait on.
func lossyPane(n, lag, setup int) string {
	return fmt.Sprintf(`stty() { sleep %d; command stty "$@"; }
stty raw -echo; printf '\342\235\257\302\240'; buf=; n=0; r=0
first=1
while c=$(dd bs=1 count=1 2>/dev/null); do
	[ -n "$first" ] && sleep %d; first=
	if [ "$c" = "$(printf '\r')" ]; then
		n=$((n+1))
		if [ $n -ge %d ]; then
			printf '%%s\n' "$buf" > "$MW_TEST_DIR/taken"; buf=
			printf '\r\342\235\257\302\240\033[K'
		fi
	else
		buf="$buf$c"; printf '%%s' "$c"
	fi
	printf '%%s' "$buf" > "$MW_TEST_DIR/pane-buf"
	r=$((r+1)); echo $r > "$MW_TEST_DIR/pane-read.new"; mv "$MW_TEST_DIR/pane-read.new" "$MW_TEST_DIR/pane-read"
done`, setup, lag, n)
}

// keysReached puts a tmux before the real one on the script's PATH that, after
// each send-keys, waits until a lossyPane has read every key sent to it and
// its screen shows the input line the pane holds. So the script reads back
// what the pane did with the keys, never a pane the host has not let run yet,
// however short the script's own waits (mw-gq6.440: the laptop at load 57 of
// 20 read the line back before the pane had drawn it). It waits 15 seconds by
// the clock at most for each call, so the three the script makes (the line and
// two Enters) stay inside the 60 s a script is let run, and then lets the
// script go on to fail the test in its own words (mw-gq6.861).
func (f *factory) keysReached() {
	f.t.Helper()
	real, err := exec.LookPath("tmux")
	if err != nil {
		f.t.Fatal(err)
	}
	f.write("bin/tmux", `#!/bin/sh
"`+real+`" "$@" || exit
sock=; target=; sending=; keys=0
while [ $# -gt 0 ]; do
	case $1 in
	-L) sock=$2; shift ;;
	-t) target=$2; shift ;;
	-l) keys=$(printf '%s' "$2" | wc -c); shift ;;
	send-keys) sending=1 ;;
	*) [ -n "$sending" ] && keys=$((keys + 1)) ;;
	esac
	shift
done
[ -n "$sending" ] || exit 0
sent=$(($(cat "$MW_TEST_DIR/pane-sent" 2>/dev/null || echo 0) + keys))
echo "$sent" > "$MW_TEST_DIR/pane-sent"
mark=$(printf '\342\235\257\302\240')
until=$(($(date +%s) + 15))
while [ "$(date +%s)" -lt "$until" ]; do
	read=$(cat "$MW_TEST_DIR/pane-read" 2>/dev/null)
	if [ "${read:-0}" -ge "$sent" ]; then
		line=$("`+real+`" -L "$sock" capture-pane -p -t "$target" | grep -F "$mark" | tail -n 1)
		[ "${line#*"$mark"}" = "$(cat "$MW_TEST_DIR/pane-buf")" ] && exit 0
	fi
	sleep 0.02
done
exit 0
`, 0o755)
}

// logsTimeouts puts a timeout before the real one on the script's PATH that
// notes its arguments and then is the real one. A step the script bounds is
// counted there, not by the stand-in mw: on a loaded host a 1 s bound can pass
// before the stand-in has written its first line (mw-gq6.2272).
func (f *factory) logsTimeouts() {
	f.t.Helper()
	real, err := exec.LookPath("timeout")
	if err != nil {
		f.t.Fatal(err)
	}
	f.write("bin/timeout", "#!/bin/sh\necho \"$*\" >> \"$MW_TEST_DIR/timeout.log\"\nexec \""+real+"\" \"$@\"\n", 0o755)
}

// boundedRuns counts the runs of `mw <command>` the script started under a
// timeout of 1 s (logsTimeouts).
func (f *factory) boundedRuns(command string) int {
	return strings.Count("\n"+f.read("timeout.log"), "\n1 mw "+command+"\n")
}

// factory is one throwaway world for the script to run in.
type factory struct {
	t      *testing.T
	dir    string // MW_TEST_DIR: stand-ins, their logs, the vault, the state
	socket string
	script string
	env    []string // more of the script's environment, for a test to set
}

// factories counts the factories made in this test binary, to name their sockets.
var factories atomic.Int64

func newFactory(t *testing.T) *factory {
	t.Helper()
	// Everything a factory owns is its own: a temp dir, a tmux socket and an
	// environment passed to the script, never the test process's. So its tests
	// run side by side, and each factory's test calls this exactly once.
	t.Parallel()
	for _, program := range []string{"tmux", "flock"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skipf("%s is not on PATH", program)
		}
	}
	script, err := filepath.Abs("mail-notify")
	if err != nil {
		t.Fatal(err)
	}
	f := &factory{
		t:   t,
		dir: t.TempDir(),
		// A count, not a clock: factories made side by side can read the same
		// nanosecond (WSL2's clock is coarse), and then share one tmux server.
		socket: fmt.Sprintf("mw-test-mailnotify-%d-%d", os.Getpid(), factories.Add(1)),
		script: script,
	}
	t.Cleanup(func() { stopTmux(f.t, f.socket) })

	f.write("bin/bd", "#!/bin/sh\necho \"$*\" >> \"$MW_TEST_DIR/bd.log\"\n"+
		"case \"$1 $2\" in\n"+
		"\"mail inbox\") cat \"$MW_TEST_DIR/inbox-$3\" 2>/dev/null || cat \"$MW_TEST_DIR/inbox\" ;;\n"+
		"\"vc status\") level=$(cat \"$MW_TEST_DIR/beads-level\" 2>/dev/null || echo lvl-1); "+
		"printf '{\"branch\":\"main\",\"commit\":\"%s\"}\\n' \"$level\" ;;\n"+
		"esac\nexit 0\n", 0o755)
	// The stand-in mw answers `postern view --help` the way cobra does: with
	// the view's own usage line when it has one, and with postern's own help
	// — exit 0 either way — when it does not (a no-view file). A view-sleep
	// file makes `postern view` take that many seconds, and a view-fails file
	// makes it fail.
	f.write("bin/mw", "#!/bin/sh\ncase \"$1\" in\n"+
		"sync) echo \"$*\" >> \"$MW_TEST_DIR/mw.log\" ;;\n"+
		"events) echo \"$*\" >> \"$MW_TEST_DIR/events.log\" ;;\n"+
		"nudge) echo \"$*\" >> \"$MW_TEST_DIR/nudge.log\"; [ -f \"$MW_TEST_DIR/during-tick\" ] && sh \"$MW_TEST_DIR/during-tick\"; [ -f \"$MW_TEST_DIR/nudge-output\" ] && cat \"$MW_TEST_DIR/nudge-output\" ;;\n"+
		"postern) echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"\n"+
		"\tcase \"$2 ${3:-}\" in\n"+
		"\t\"view --help\") if [ -f \"$MW_TEST_DIR/no-view\" ]; then printf 'Usage:\\n  mw postern [command]\\n'; else printf 'Usage:\\n  mw postern view [flags]\\n'; fi ;;\n"+
		"\t\"view \") [ -f \"$MW_TEST_DIR/view-sleep\" ] && exec sleep \"$(cat \"$MW_TEST_DIR/view-sleep\")\"; [ -f \"$MW_TEST_DIR/view-fails\" ] && exit 1 ;;\n"+
		"\t*) cat \"$MW_TEST_DIR/postern-count\" 2>/dev/null ;;\n"+
		"\tesac ;;\n"+
		"esac\nexit 0\n", 0o755)
	// The stand-in systemctl says mw-view-follow.service is active only when a
	// view-follow-active file exists; never the real host's user manager.
	f.write("bin/systemctl", "#!/bin/sh\n[ \"$1 $2\" = \"--user is-active\" ] && [ -f \"$MW_TEST_DIR/view-follow-active\" ]\n", 0o755)
	f.write("vault/.mayor-acting", "", 0o644)
	f.write("loadavg", "0.10 0.10 0.10 1/100 1\n", 0o644)
	f.inbox()
	return f
}

// stopTmux ends the private tmux server on socket and everything that runs in
// its panes, and returns only once none of it is left. kill-server only sends
// the panes a hangup and returns: on a loaded host a pane (its dd, its mv, its
// sleep) is still running when the test returns, and writes into t.TempDir()
// as the dir is removed, which fails the test at its cleanup with 'directory
// not empty' (mw-gq6.1556). Each pane leads its own process group, so the
// groups are listed first, killed, and waited for.
func stopTmux(t testing.TB, socket string) {
	var groups []int
	if out, err := command(t, "tmux", "-L", socket, "list-panes", "-a", "-F", "#{pane_pid}").Output(); err == nil {
		for _, field := range strings.Fields(string(out)) {
			if pid, err := strconv.Atoi(field); err == nil && pid > 1 {
				groups = append(groups, pid)
			}
		}
	}
	// kill-server fails when the server has already stopped: that is fine.
	_ = command(t, "tmux", "-L", socket, "kill-server").Run()
	for _, group := range groups {
		_ = syscall.Kill(-group, syscall.SIGKILL)
	}
	for deadline := time.Now().Add(settleBudget); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if !anyRunningIn(groups) {
			break
		}
	}
	dir := os.Getenv("TMUX_TMPDIR")
	if dir == "" {
		dir = "/tmp"
	}
	_ = os.Remove(filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), socket))
}

// anyRunningIn is whether a process of any of the process groups is still
// running: a zombie waits only to be reaped and writes nothing.
func anyRunningIn(groups []int) bool {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range stats {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp ...: comm may hold spaces and brackets.
		rest := string(raw)
		rest = rest[strings.LastIndex(rest, ")")+1:]
		fields := strings.Fields(rest)
		if len(fields) < 3 || fields[0] == "Z" || fields[0] == "X" {
			continue
		}
		if pgrp, err := strconv.Atoi(fields[2]); err == nil && slices.Contains(groups, pgrp) {
			return true
		}
	}
	return false
}

func (f *factory) path(rel string) string { return filepath.Join(f.dir, rel) }

func (f *factory) write(rel, content string, mode os.FileMode) {
	f.t.Helper()
	p := f.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		f.t.Fatal(err)
	}
}

// read is a file's content, or "" when it is not there.
func (f *factory) read(rel string) string {
	b, err := os.ReadFile(f.path(rel))
	if err != nil {
		return ""
	}
	return string(b)
}

// inbox sets what `bd mail inbox` lists, one message id a line, each followed
// by a subject as the real one prints it.
func (f *factory) inbox(ids ...string) { f.inboxOf("", ids...) }

// inboxOf sets what `bd mail inbox <mailbox>` lists for one mailbox; with no
// mailbox it sets the listing every mailbox without its own gets.
func (f *factory) inboxOf(mailbox string, ids ...string) {
	var b strings.Builder
	for _, id := range ids {
		b.WriteString(id + "  a subject that is not to be typed\n")
	}
	name := "inbox"
	if mailbox != "" {
		name += "-" + mailbox
	}
	f.write(name, b.String(), 0o644)
}

func (f *factory) load(l string) { f.write("loadavg", l+" 0.10 0.10 1/100 1\n", 0o644) }

// nudges sets what `mw nudge` prints, one clause a line, key and text tab
// separated, as the real one would: mw nudge's own output shape.
func (f *factory) nudges(rows ...[2]string) {
	var b strings.Builder
	for _, row := range rows {
		b.WriteString(row[0] + "\t" + row[1] + "\n")
	}
	f.write("nudge-output", b.String(), 0o644)
}

// posternKey makes this host's postern key file exist, at the default path
// `mw postern key` itself would resolve HOME to. Not calling it leaves the
// host with no postern side.
func (f *factory) posternKey() { f.write(".config/mw/postern.key", "fake-key\n", 0o600) }

// servesTheView sets MW_MAIL_VIEW_EVERY to thirty seconds, as the install on
// the host that serves the live view does (the vault's hosts/desktop-move.md
// step 4.3): without it the notifier has no view step at all.
func (f *factory) servesTheView() { f.env = append(f.env, "MW_MAIL_VIEW_EVERY=30") }

// posternCount sets what `mw postern inbox --unread-count` prints.
func (f *factory) posternCount(n int) { f.write("postern-count", strconv.Itoa(n)+"\n", 0o644) }

// beadsLevel sets what `bd vc status --json` reports as the commit: the
// notifier's own stand-in for "the beads changed". Not calling it leaves the
// default, "lvl-1", so a first tick with no prior marker always sees a level
// to record.
func (f *factory) beadsLevel(level string) { f.write("beads-level", level, 0o644) }

// snapshotLevel is the marker the script last recorded for the snapshot it
// wrote or attempted.
func (f *factory) snapshotLevel() string {
	return strings.TrimSuffix(f.read("state/snapshot-level"), "\n")
}

// setSnapshotLastAt rewrites when the snapshot was last attempted, so a test
// can put the interval gate well in the past without sleeping for it.
func (f *factory) setSnapshotLastAt(at time.Time) {
	f.t.Helper()
	f.write("state/snapshot-last", strconv.FormatInt(at.Unix(), 10)+"\n", 0o644)
}

func (f *factory) posternCalls() int { return strings.Count(f.read("postern.log"), "\n") }

// posternSubCalls counts postern.log lines logged as "postern <sub> ...":
// "inbox" or "snapshot", so a test can tell the poll and the snapshot apart
// even though both are logged by the same stand-in case.
func (f *factory) posternSubCalls(sub string) int {
	n := 0
	for _, line := range strings.Split(f.read("postern.log"), "\n") {
		if fields := strings.Fields(line); len(fields) > 1 && fields[1] == sub {
			n++
		}
	}
	return n
}

// announced is the ids the script has recorded as told.
func (f *factory) announced() string { return f.read("state/announced") }

func (f *factory) tmux(args ...string) string {
	f.t.Helper()
	out, err := command(f.t, "tmux", append([]string{"-L", f.socket}, args...)...).CombinedOutput()
	if err != nil {
		f.t.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// mayor starts the Mayor's window on the private server, in the named state,
// and says in .mayor-acting where it is. It returns the window id. The state
// is one of panes; in the acting text, ID and INDEX stand for the window's id
// and index.
func (f *factory) mayor(state, acting string) string {
	f.t.Helper()
	f.writePane(state)
	return f.startMayor(acting)
}

// writePane writes the script the Mayor's pane runs in the named state.
func (f *factory) writePane(state string) {
	f.t.Helper()
	f.write("pane.sh", "#!/bin/sh\n"+panes[state]+"\nexec cat > \"$MW_TEST_DIR/typed\"\n", 0o755)
	if strings.HasPrefix(state, "enter-") {
		f.keysReached()
	}
}

// startMayor starts the Mayor's window on the private server, running the pane
// script writePane wrote, and says in .mayor-acting where it is.
//
// The pane is started with sh reading the script, never by executing the file:
// a test that forks (every test in this package that runs a command, side by
// side) hands the child a copy of every file the process has open for writing
// until its exec, and the kernel refuses to execute a file anyone has open for
// writing ('Text file busy'), so a pane started as the file itself could die as it
// began, its window gone before the test read it: 'tmux capture-pane: can't find
// window @1' (mw-gq6.1362).
func (f *factory) startMayor(acting string) string {
	f.t.Helper()
	// A window of another name first, so the Mayor's is neither index 0 nor the
	// first the server lists.
	f.tmux("new-session", "-d", "-s", "factory", "-n", "shell", "-x", "100", "-y", "20", "sleep 600")
	out := f.tmux("new-window", "-d", "-P", "-F", "#{window_id} #{window_index}", "-n", "mayor-2026-09-19-10",
		"env", "MW_TEST_DIR="+f.dir, "MW_FIXTURES="+fixtures(f.t), "sh", f.path("pane.sh"))
	var id, index string
	if _, err := fmt.Sscan(out, &id, &index); err != nil {
		f.t.Fatalf("reading the new window from %q: %v", out, err)
	}
	f.write("vault/.mayor-acting", strings.NewReplacer("ID", id, "INDEX", index).Replace(acting)+"\n", 0o644)

	deadline := time.Now().Add(settleBudget)
	for !strings.Contains(f.tmux("capture-pane", "-p", "-t", id), "❯") {
		if time.Now().After(deadline) {
			f.t.Fatalf("the pane never drew its prompt: %q", f.tmux("capture-pane", "-p", "-t", id))
		}
		time.Sleep(20 * time.Millisecond)
	}
	return id
}

// tick runs the script once, as the timer would.
func (f *factory) tick() string {
	f.t.Helper()
	cmd := command(f.t, f.script)
	cmd.Env = []string{
		f.pathEnv(),
		"HOME=" + f.dir,
		"TMUX_TMPDIR=" + os.Getenv("TMUX_TMPDIR"),
		"LC_ALL=C.UTF-8",
		"MW_TEST_DIR=" + f.dir,
		"MW_VAULT=" + f.path("vault"),
		"MW_TMUX_SOCKET=" + f.socket,
		"MW_MAIL_STATE_DIR=" + f.path("state"),
		"MW_MAIL_LOADAVG_FILE=" + f.path("loadavg"),
		"MW_MAIL_SETTLE=0.1",
	}
	cmd.Env = append(cmd.Env, f.env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("mail-notify failed: %v\n%s", err, out)
	}
	return string(out)
}

// typed is what has reached the Mayor's window as input. Typing goes through a
// tty and a cat, so it is given a moment to arrive.
func (f *factory) typed(want string) {
	f.t.Helper()
	deadline := time.Now().Add(settleBudget)
	for f.read("typed") != want {
		if time.Now().After(deadline) {
			f.t.Fatalf("the window was typed %q, want %q", f.read("typed"), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// nothingMoreTyped is the negative: after the script has finished, and input has had
// time to arrive, the window has been typed nothing beyond want.
func (f *factory) nothingMoreTyped(want string) {
	f.t.Helper()
	time.Sleep(700 * time.Millisecond)
	if got := f.read("typed"); got != want {
		f.t.Fatalf("the window was typed %q, want %q", got, want)
	}
}

func (f *factory) syncs() int      { return strings.Count(f.read("mw.log"), "\n") }
func (f *factory) bdCalls() int    { return strings.Count(f.read("bd.log"), "\n") }
func (f *factory) nudgeCalls() int { return strings.Count(f.read("nudge.log"), "\n") }

const actingByID = "Mayor after handoff 10 (window ID)"

func TestNewMailAndAnIdlePromptTypesOneLineAndRecordsTheIds(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa", "mw-bbb")

	f.tick()

	f.typed(announce("mw-aaa", "mw-bbb"))
	if got := f.announced(); got != "mw-aaa\nmw-bbb\n" {
		t.Fatalf("recorded ids %q", got)
	}
	if got := f.read("mw.log"); got != "sync --no-backup\n" {
		t.Fatalf("mw was run as %q, want one `mw sync --no-backup`: a tick must not push the backup", got)
	}
	// The inbox is listed at step 3 and again just before the line is typed
	// (mw-gq6.572); nothing else of bd is run.
	if got := f.read("bd.log"); got != "mail inbox mayor\nmail inbox mayor\n" {
		t.Fatalf("bd was run as %q, want `bd mail inbox mayor` twice", got)
	}
}

func TestATickLogsTheStepItIsIn(t *testing.T) {
	f := newFactory(t)

	out := f.tick()

	// A tick that systemd kills leaves no other trace of where it was.
	for _, want := range []string{"step 2: mw sync", "step 3: the mail inbox"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the tick's log lacks %q:\n%s", want, out)
		}
	}
}

func TestASecondTickAfterAnnouncingTypesNothingAgain(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa", "mw-bbb")

	f.tick()
	f.typed(announce("mw-aaa", "mw-bbb"))
	f.tick()

	f.nothingMoreTyped(announce("mw-aaa", "mw-bbb"))
	if f.syncs() != 1 {
		t.Fatalf("the second tick synced again inside five minutes: %q", f.read("mw.log"))
	}

	// Only the mail that is new since is announced, and by how many.
	f.inbox("mw-aaa", "mw-bbb", "mw-ccc")
	f.tick()
	f.typed(announce("mw-aaa", "mw-bbb") + announce("mw-ccc"))
	if got := f.announced(); got != "mw-aaa\nmw-bbb\nmw-ccc\n" {
		t.Fatalf("recorded ids %q", got)
	}
}

func TestTheLineCountsTheNewMessagesNotTheWholeInbox(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	var ids, old []string
	for i := 0; i < 231; i++ {
		old = append(old, fmt.Sprintf("mw-old%03d", i))
	}
	ids = append(ids, old...)
	ids = append(ids, "mw-new1", "mw-new2")
	f.inbox(ids...)
	f.write("state/announced", strings.Join(old, "\n")+"\n", 0o644)

	f.tick()

	f.typed(announce("mw-new1", "mw-new2"))
}

// With no record of what was announced, every id in the inbox is new: this is
// the one way the line says the whole inbox's size (mw-gq6.179).
func TestWithNoRecordOfAnnouncedMailEveryIdIsNew(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	var ids []string
	for i := 0; i < 233; i++ {
		ids = append(ids, fmt.Sprintf("mw-old%03d", i))
	}
	f.inbox(ids...)

	f.tick()

	f.typed(announce(ids...))
}

func TestTextOnTheInputLineIsNeverTypedOverAndTheIdsAreNotRecorded(t *testing.T) {
	f := newFactory(t)
	f.mayor("has-text", actingByID)
	f.inbox("mw-aaa")

	f.tick()

	f.nothingMoreTyped("")
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that was never announced", got)
	}
}

// fixtures is the directory of captured screens that infrastructure/tmux's own
// test reads too.
func fixtures(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../infrastructure/tmux/testdata")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestADimSuggestionOnTheInputLineIsNotADraftAndIsTypedOver(t *testing.T) {
	f := newFactory(t)
	f.mayor("ghost", actingByID)
	f.inbox("mw-aaa")

	f.tick()

	f.typed(announce("mw-aaa"))
}

func TestATypedDraftOnACapturedScreenIsNeverTypedOver(t *testing.T) {
	f := newFactory(t)
	f.mayor("draft", actingByID)
	f.inbox("mw-aaa")

	f.tick()

	f.nothingMoreTyped("")
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that was never announced", got)
	}
}

func TestABusyPaneIsLeftAloneAndTheIdsAreNotRecorded(t *testing.T) {
	f := newFactory(t)
	f.mayor("busy", actingByID)
	f.inbox("mw-aaa")

	f.tick()

	f.nothingMoreTyped("")
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that was never announced", got)
	}
}

func TestNoNewMailTypesNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)

	f.tick() // an empty inbox
	f.nothingMoreTyped("")

	// The real inbox says so in a sentence, and the sentence is not an id.
	f.write("inbox", "no unread mail for mayor\n", 0o644)
	f.tick()
	f.nothingMoreTyped("")
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for an empty inbox", got)
	}

	f.inbox("mw-aaa")
	f.write("state/announced", "mw-aaa\n", 0o644) // already told
	f.tick()
	f.nothingMoreTyped("")
}

func TestLoadAboveTheLimitRunsNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")
	f.load("3.50")
	f.env = append(f.env, "MW_MAIL_LOAD_LIMIT=2")

	f.tick()

	f.nothingMoreTyped("")
	if f.syncs() != 0 || f.bdCalls() != 0 {
		t.Fatalf("ran mw %q and bd %q with the load at 3.50", f.read("mw.log"), f.read("bd.log"))
	}
}

func TestTheLimitIsTheHostsToSet(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")
	f.load("3.50")
	f.env = append(f.env, "MW_MAIL_LOAD_LIMIT=4")

	f.tick()

	f.typed(announce("mw-aaa"))
}

// cores is what nproc says, the limit the notifier defaults to.
func cores(t *testing.T) int {
	t.Helper()
	out, err := command(t, "nproc").Output()
	if err != nil {
		t.Skipf("nproc: %v", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n < 1 {
		t.Skipf("nproc printed %q", out)
	}
	return n
}

func TestTheLimitDefaultsToTheCoreCount(t *testing.T) {
	n := cores(t)
	for _, tc := range []struct {
		name    string
		load    string
		skipped bool
	}{
		{"above the core count", fmt.Sprintf("%d.50", n), true},
		{"below the core count", fmt.Sprintf("%d.50", n-1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFactory(t)
			f.mayor("idle", actingByID)
			f.inbox("mw-aaa")
			f.load(tc.load)

			out := f.tick()

			if tc.skipped {
				f.nothingMoreTyped("")
				if !strings.Contains(out, fmt.Sprintf("is above %d; skipping this tick", n)) {
					t.Fatalf("output %q does not name the core count %d as the limit", out, n)
				}
				return
			}
			f.typed(announce("mw-aaa"))
		})
	}
}

func TestSyncsNoMoreOftenThanEveryFiveMinutes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ago   time.Duration
		syncs int
	}{
		{"never synced", -1, 1},
		{"synced a moment ago", 100 * time.Second, 0},
		{"synced just over five minutes ago", 301 * time.Second, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFactory(t)
			f.mayor("idle", actingByID)
			if tc.ago >= 0 {
				f.write("state/last-sync", strconv.FormatInt(time.Now().Add(-tc.ago).Unix(), 10)+"\n", 0o644)
			}

			f.tick()

			if got := f.syncs(); got != tc.syncs {
				t.Fatalf("mw ran %d times, want %d", got, tc.syncs)
			}
		})
	}
}

// A pane script that something has open for writing (another test's child, in the
// moment between its fork and its exec) cannot be executed as a file, and the
// pane's window must still be there and draw its prompt (mw-gq6.1362).
func TestAMayorsWindowStartsWhileSomethingHoldsItsPaneScriptOpenForWriting(t *testing.T) {
	f := newFactory(t)
	f.writePane("idle")
	held, err := os.OpenFile(f.path("pane.sh"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	id := f.startMayor(actingByID)

	if out := f.tmux("capture-pane", "-p", "-t", id); !strings.Contains(out, "❯") {
		t.Fatalf("the window %s drew no prompt: %q", id, out)
	}
}

func TestATickWhileAnotherRunsDoesNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")
	if err := os.MkdirAll(f.path("state"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The holder says when it has the lock, so the tick never runs before it
	// does, however long the host takes to start it (mw-gq6.440). It holds the
	// lock past any tick (mw-gq6.721): the command's own deadline and the
	// cleanup below end it, so a tick that starts late still finds the lock held.
	holder := command(f.t, "flock", f.path("state/lock"), "sh", "-c", `touch "$1" && exec sleep 300`, "sh", f.path("held"))
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	for deadline := time.Now().Add(settleBudget); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(f.path("held")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("flock never took the lock")
		}
	}

	f.tick()

	f.nothingMoreTyped("")
	if f.syncs() != 0 || f.bdCalls() != 0 {
		t.Fatalf("a second tick ran mw %q and bd %q", f.read("mw.log"), f.read("bd.log"))
	}
}

func TestTheMayorsWindowIsFoundFromWhateverTheActingFileSays(t *testing.T) {
	for name, acting := range map[string]string{
		"its id":            "Mayor after handoff 10 (window ID)",
		"its index":         "Mayor after handoff 10 (tmux window INDEX)",
		"its index by hash": "Mayor 10, tmux window #INDEX mayor",
		"its name":          "mayor-2026-09-19-10",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFactory(t)
			f.mayor("idle", acting)
			f.inbox("mw-aaa")

			f.tick()

			f.typed(announce("mw-aaa"))
		})
	}
}

func TestAnActingFileThatNamesNoWindowTypesNothing(t *testing.T) {
	for name, acting := range map[string]string{
		"nobody":                "",
		"a window that is gone": "Mayor after handoff 10 (window @9999)",
		"an index that is gone": "Mayor after handoff 10 (tmux window 42)",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFactory(t)
			f.mayor("idle", acting)
			f.inbox("mw-aaa")

			f.tick()

			f.nothingMoreTyped("")
			if got := f.announced(); got != "" {
				t.Fatalf("recorded %q for mail that was never announced", got)
			}
		})
	}
}

func TestNoTmuxServerAtAllTypesNothingAndStartsNothing(t *testing.T) {
	f := newFactory(t)
	f.inbox("mw-aaa")

	f.tick()

	if out, err := command(f.t, "tmux", "-L", f.socket, "list-sessions").CombinedOutput(); err == nil {
		t.Fatalf("the script started a tmux server: %s", out)
	}
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that was never announced", got)
	}
}

func TestQuietAlarmTypesWhatMwNudgeSaysWithNoNewMail(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})

	f.tick()

	f.typed("Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n")
}

func TestQuietAlarmCombinesEveryClauseMwNudgeGivesInOneLine(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.nudges(
		[2]string{"mw-gq6.30", "mw-gq6.30 in progress 147 min, no mail, transcript quiet 32 min"},
		[2]string{"host:laptop", "laptop last synced 31 min ago"},
	)

	f.tick()

	f.typed("Quiet alarm for mayor: mw-gq6.30 in progress 147 min, no mail, transcript quiet 32 min; laptop last synced 31 min ago. Run mw status.\n")
}

func TestQuietAlarmSaysNothingWhenMwNudgeSaysNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)

	f.tick()

	f.nothingMoreTyped("")
	if f.nudgeCalls() != 1 {
		t.Fatalf("expected mw nudge to be asked once, got %d", f.nudgeCalls())
	}
}

func TestQuietAlarmIsDampedForAnHourPerCondition(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})

	f.tick()
	f.typed("Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n")

	f.tick()
	f.nothingMoreTyped("Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n")
	if f.nudgeCalls() != 2 {
		t.Fatalf("expected mw nudge to still be asked on the second tick, got %d", f.nudgeCalls())
	}

	// A different condition is not damped by the first's having fired.
	f.nudges([2]string{"host:laptop", "laptop last synced 31 min ago"})
	f.tick()
	f.typed("Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n" +
		"Quiet alarm for mayor: laptop last synced 31 min ago. Run mw status.\n")
}

// setNudgedFiredAt rewrites when a quiet alarm condition last fired, keeping
// whatever wait the script itself last chose for it, so a test can jump the
// clock without touching the backoff computation.
func (f *factory) setNudgedFiredAt(key string, at time.Time) {
	f.t.Helper()
	wait := "0"
	if fields := strings.Fields(f.read("state/nudged/" + key)); len(fields) >= 2 {
		wait = fields[1]
	}
	f.write("state/nudged/"+key, fmt.Sprintf("%d %s\n", at.Unix(), wait), 0o644)
}

func TestQuietAlarmBacksOffDoublingCappedAtEightHours(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})
	line := "Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n"
	typed := ""

	// The first time, it is typed at once.
	f.tick()
	typed += line
	f.typed(typed)

	// Just under an hour later: still damped.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-59*time.Minute))
	f.tick()
	f.nothingMoreTyped(typed)

	// An hour later: fires again, and backs off to two hours.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-61*time.Minute))
	f.tick()
	typed += line
	f.typed(typed)

	// Under two hours since that: still damped.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-119*time.Minute))
	f.tick()
	f.nothingMoreTyped(typed)

	// Two hours since: fires, backs off to four hours.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-121*time.Minute))
	f.tick()
	typed += line
	f.typed(typed)

	// Four hours since: fires, backs off to eight hours, the cap.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-241*time.Minute))
	f.tick()
	typed += line
	f.typed(typed)

	// Nine hours since: fires again, because the wait is capped at eight
	// hours rather than doubling again to sixteen (which would still be
	// damped at nine).
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-541*time.Minute))
	f.tick()
	typed += line
	f.typed(typed)

	// Under eight hours since that: still damped, confirming the wait held
	// at the cap rather than growing further.
	f.setNudgedFiredAt("mw-gq6.30", time.Now().Add(-479*time.Minute))
	f.tick()
	f.nothingMoreTyped(typed)
}

func TestQuietAlarmResetsWhenConditionClearsAndReturns(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})
	line := "Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n"

	f.tick()
	f.typed(line)

	// The condition clears: mw nudge says nothing about it.
	f.nudges()
	f.tick()
	f.nothingMoreTyped(line)

	// It returns well inside the hour it would otherwise still be damped
	// for: the damper was reset when the condition cleared, so it is typed
	// again at once.
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})
	f.tick()
	f.typed(line + line)
}

func TestQuietAlarmAndNewMailEachTypeTheirOwnLine(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")
	f.nudges([2]string{"mw-gq6.30", "mw-gq6.30 in progress 73 min, no mail"})

	f.tick()

	f.typed(announce("mw-aaa") + "Quiet alarm for mayor: mw-gq6.30 in progress 73 min, no mail. Run mw status.\n")
	if got := f.announced(); got != "mw-aaa\n" {
		t.Fatalf("recorded ids %q", got)
	}
}

const posternAnnouncement = "New postern message for mayor (%d unread)\n"

func TestPosternPollWithNoKeyFileMakesNoCall(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternCount(2)

	f.tick()

	f.nothingMoreTyped("")
	if f.posternCalls() != 0 {
		t.Fatalf("mw postern was called %q with no postern key file", f.read("postern.log"))
	}
}

func TestPosternPollWithZeroUnreadTypesNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)

	f.tick()

	f.nothingMoreTyped("")
	if n := f.posternSubCalls("inbox"); n != 1 {
		t.Fatalf("mw postern inbox was called %d times, want 1", n)
	}
}

func TestPosternPollWithUnreadTypesOneLine(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(2)

	f.tick()

	f.typed(fmt.Sprintf(posternAnnouncement, 2))
}

func TestPosternPollRepeatsNothingForTheSameCount(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(2)

	f.tick()
	f.typed(fmt.Sprintf(posternAnnouncement, 2))

	f.tick()
	f.nothingMoreTyped(fmt.Sprintf(posternAnnouncement, 2))
	if n := f.posternSubCalls("inbox"); n != 2 {
		t.Fatalf("mw postern inbox was called %d times across two ticks, want 2", n)
	}
}

// The count last noted was 1 (announced), the Mayor read the inbox (a tick sees
// 0), and a new message arrives (the next tick sees 1): that is a first message
// after a read, and is announced (mw-gq6.133).
func TestPosternPollAnnouncesTheFirstMessageAfterTheInboxWasRead(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.write("state/postern-count", "1\n", 0o644)

	f.posternCount(0)
	f.tick()
	f.nothingMoreTyped("")

	f.posternCount(1)
	f.tick()
	f.typed(fmt.Sprintf(posternAnnouncement, 1))

	f.tick()
	f.nothingMoreTyped(fmt.Sprintf(posternAnnouncement, 1))
}

// With the stored count of 1 and no fall seen, a count of 1 is not announced.
func TestPosternPollSaysNothingForTheStoredCountWithNoFall(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.write("state/postern-count", "1\n", 0o644)
	f.posternCount(1)

	f.tick()
	f.tick()

	f.nothingMoreTyped("")
}

// A poll that fails is not a fall: the unread messages are still there.
func TestPosternPollFailureIsNotNotedAsAFall(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.write("state/postern-count", "1\n", 0o644)
	f.write("postern-count", "", 0o644)
	f.tick()

	f.posternCount(1)
	f.tick()

	f.nothingMoreTyped("")
}

func TestPosternSnapshotRunsOnceOnTheFirstTickWithAKeyFile(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)

	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times, want 1", n)
	}
	if got := f.snapshotLevel(); got != "lvl-1" {
		t.Fatalf("recorded snapshot level %q, want lvl-1", got)
	}
}

func TestPosternSnapshotUnchangedBeadsRunsNothingEvenPastTheInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)

	f.tick()
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times on the first tick, want 1", n)
	}

	// Well past the snapshot interval, but the beads have not changed since:
	// still nothing.
	f.setSnapshotLastAt(time.Now().Add(-1 * time.Hour))
	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times with the beads unchanged, want 1", n)
	}
}

func TestPosternSnapshotChangedBeadsRunsOnceThenWaitsOutTheInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)

	f.tick()
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times on the first tick, want 1", n)
	}

	// The beads change again at once, but the snapshot interval has not
	// passed since the last attempt: still nothing.
	f.beadsLevel("lvl-2")
	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times inside the interval, want 1", n)
	}

	// Once both the interval has passed and the beads changed, it runs again.
	f.setSnapshotLastAt(time.Now().Add(-1 * time.Hour))
	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 2 {
		t.Fatalf("mw postern snapshot was called %d times once the interval passed with changed beads, want 2", n)
	}
	if got := f.snapshotLevel(); got != "lvl-2" {
		t.Fatalf("recorded snapshot level %q, want lvl-2", got)
	}
}

// The snapshot's interval is the host's to set (the Governor's decision of
// 2026-09-28, reversing mw-tfne4.16's hard cap): MW_MAIL_SNAPSHOT_EVERY, 600
// seconds when it says nothing, as TestPosternSnapshotChangedBeadsRunsOnceThenWaitsOutTheInterval
// holds.
func TestMWMailSnapshotEverySetsTheSnapshotInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.env = append(f.env, "MW_MAIL_SNAPSHOT_EVERY=5")

	f.tick()
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times on the first tick, want 1", n)
	}

	// Past a 5-second interval, and the beads have changed: it runs again.
	f.beadsLevel("lvl-2")
	f.setSnapshotLastAt(time.Now().Add(-6 * time.Second))
	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 2 {
		t.Fatalf("mw postern snapshot was called %d times with MW_MAIL_SNAPSHOT_EVERY=5 and 6s gone, want 2", n)
	}
}

func TestAnMWMailSnapshotEveryThatIsNotANumberReadsAsTheDefault(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.env = append(f.env, "MW_MAIL_SNAPSHOT_EVERY=often")

	f.tick()
	f.beadsLevel("lvl-2")
	f.setSnapshotLastAt(time.Now().Add(-60 * time.Second))
	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times a minute apart, want 1 (the default 600s)", n)
	}
}

func TestPosternSnapshotDoesNotRunWithoutAKeyFile(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternCount(0)

	f.tick()

	if n := f.posternSubCalls("snapshot"); n != 0 {
		t.Fatalf("mw postern snapshot was called %d times with no postern key file, want 0", n)
	}
}

func TestAFailingPosternSnapshotDoesNotStopTheTick(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.write("bin/mw", "#!/bin/sh\ncase \"$1 $2\" in\n"+
		"\"postern snapshot\") echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"; exit 1 ;;\n"+
		"esac\ncase \"$1\" in\n"+
		"sync) echo \"$*\" >> \"$MW_TEST_DIR/mw.log\" ;;\n"+
		"nudge) echo \"$*\" >> \"$MW_TEST_DIR/nudge.log\"; [ -f \"$MW_TEST_DIR/nudge-output\" ] && cat \"$MW_TEST_DIR/nudge-output\" ;;\n"+
		"postern) echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"; cat \"$MW_TEST_DIR/postern-count\" 2>/dev/null ;;\n"+
		"esac\nexit 0\n", 0o755)
	f.inbox("mw-aaa")

	f.tick()

	f.typed(announce("mw-aaa"))
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was called %d times, want 1 (even though it failed)", n)
	}
}

func TestASlowPosternSnapshotIsKilledByItsOwnTimeoutAndDoesNotStopTheTick(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.logsTimeouts()
	f.env = append(f.env, "MW_MAIL_SNAPSHOT_TIMEOUT=1")
	f.write("bin/mw", "#!/bin/sh\ncase \"$1 $2\" in\n"+
		"\"postern snapshot\") exec sleep 120 ;;\n"+
		"esac\ncase \"$1\" in\n"+
		"sync) echo \"$*\" >> \"$MW_TEST_DIR/mw.log\" ;;\n"+
		"nudge) echo \"$*\" >> \"$MW_TEST_DIR/nudge.log\"; [ -f \"$MW_TEST_DIR/nudge-output\" ] && cat \"$MW_TEST_DIR/nudge-output\" ;;\n"+
		"postern) echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"; cat \"$MW_TEST_DIR/postern-count\" 2>/dev/null ;;\n"+
		"esac\nexit 0\n", 0o755)
	f.inbox("mw-aaa")

	start := time.Now()
	out := f.tick()
	elapsed := time.Since(start)

	f.typed(announce("mw-aaa"))
	if n := f.boundedRuns("postern snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was run under its 1s timeout %d times, want 1 (even though it hung)", n)
	}
	if elapsed >= hungBound {
		t.Fatalf("the tick took %v; a snapshot bounded to a 1s timeout should never have run anywhere near the %v it tried to sleep", elapsed, hungSleep)
	}
	if !killedElapsed.MatchString(out) {
		t.Fatalf("output %q does not report the kill with its elapsed seconds", out)
	}

	// The next tick, still inside the snapshot interval, does not retry.
	f.tick()
	if n := f.boundedRuns("postern snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot was run %d times after a second tick, want 1 (no retry inside the interval)", n)
	}
}

// TestAKilledPosternSnapshotNeverReportsANegativeElapsedTime covers a wall
// clock that steps back between the two `date` reads the script takes around
// a killed snapshot (start, then the kill): the elapsed seconds it logs must
// clamp at 0, never go negative.
func TestAKilledPosternSnapshotNeverReportsANegativeElapsedTime(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.env = append(f.env, "MW_MAIL_SNAPSHOT_TIMEOUT=1")
	f.write("bin/date", "#!/bin/sh\n"+
		"n=$(cat \"$MW_TEST_DIR/date-calls\" 2>/dev/null || echo 0)\n"+
		"n=$((n + 1))\n"+
		"echo \"$n\" > \"$MW_TEST_DIR/date-calls\"\n"+
		"if [ \"$n\" -eq 1 ]; then echo 1000000000; else echo 999999997; fi\n", 0o755)
	f.write("bin/mw", "#!/bin/sh\ncase \"$1 $2\" in\n"+
		"\"postern snapshot\") echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"; exec sleep 120 ;;\n"+
		"esac\ncase \"$1\" in\n"+
		"sync) echo \"$*\" >> \"$MW_TEST_DIR/mw.log\" ;;\n"+
		"nudge) echo \"$*\" >> \"$MW_TEST_DIR/nudge.log\"; [ -f \"$MW_TEST_DIR/nudge-output\" ] && cat \"$MW_TEST_DIR/nudge-output\" ;;\n"+
		"postern) echo \"$*\" >> \"$MW_TEST_DIR/postern.log\"; cat \"$MW_TEST_DIR/postern-count\" 2>/dev/null ;;\n"+
		"esac\nexit 0\n", 0o755)
	f.inbox("mw-aaa")

	out := f.tick()

	if !strings.Contains(out, "killed after 0s") {
		t.Fatalf("output %q does not report the kill as 0s when the clock stepped back between the two date reads", out)
	}
}

func TestTheScriptIsExecutableAndParses(t *testing.T) {
	info, err := os.Stat("mail-notify")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatal("contrib/mail-notify is not executable")
	}
	if out, err := command(t, "sh", "-n", "mail-notify").CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v\n%s", err, out)
	}
}

// viewRuns counts the runs of `mw postern view` itself, not its --help probe.
func (f *factory) viewRuns() int {
	return strings.Count("\n"+f.read("postern.log"), "\npostern view\n")
}

// viewProbes counts the `mw postern view --help` probes.
func (f *factory) viewProbes() int {
	return strings.Count(f.read("postern.log"), "postern view --help\n")
}

// viewLevel is the marker the script last recorded for the view it wrote or
// attempted.
func (f *factory) viewLevel() string {
	return strings.TrimSuffix(f.read("state/view-level"), "\n")
}

// setViewLastAt rewrites when the view was last attempted, so a test can put
// the interval gate in the past without sleeping for it.
func (f *factory) setViewLastAt(at time.Time) {
	f.t.Helper()
	f.write("state/view-last", strconv.FormatInt(at.Unix(), 10)+"\n", 0o644)
}

func TestPosternViewRunsOnTheFirstTickWithAKeyFile(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)

	f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times, want 1\n%s", n, f.read("postern.log"))
	}
	if got := f.viewLevel(); got != "lvl-1" {
		t.Fatalf("recorded view level %q, want lvl-1", got)
	}
}

func TestPosternViewDoesNotRunWithoutAKeyFile(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()

	f.tick()

	if f.viewRuns() != 0 || f.viewProbes() != 0 {
		t.Fatalf("mw postern view was asked about with no postern key file: %q", f.read("postern.log"))
	}
}

func TestPosternViewUnchangedBeadsRunsNothingEvenPastTheInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)

	f.tick()
	f.setViewLastAt(time.Now().Add(-1 * time.Hour))
	f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times with the beads unchanged, want 1", n)
	}
}

func TestPosternViewChangedBeadsRunsOnceThenWaitsOutItsInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)

	f.tick()
	// The beads change at once, but thirty seconds have not passed since the
	// last attempt: nothing.
	f.beadsLevel("lvl-2")
	f.tick()
	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times inside its interval, want 1", n)
	}

	// Past the thirty seconds, with the beads changed: it runs again.
	f.setViewLastAt(time.Now().Add(-31 * time.Second))
	f.tick()
	if n := f.viewRuns(); n != 2 {
		t.Fatalf("mw postern view ran %d times once 31s had passed with changed beads, want 2", n)
	}
	if got := f.viewLevel(); got != "lvl-2" {
		t.Fatalf("recorded view level %q, want lvl-2", got)
	}
	// The snapshot keeps its own, far longer, interval.
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot ran %d times, want 1", n)
	}
}

func TestPosternViewIsNotAskedForWhereTheHostDoesNotServeIt(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)

	f.tick()

	if f.viewRuns() != 0 || f.viewProbes() != 0 {
		t.Fatalf("mw postern view was asked about with MW_MAIL_VIEW_EVERY unset: %q", f.read("postern.log"))
	}
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot ran %d times, want 1: the snapshot does not wait on the view", n)
	}
}

func TestMWMailViewEverySetsTheViewInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.posternCount(0)
	f.env = append(f.env, "MW_MAIL_VIEW_EVERY=120")

	f.tick()
	f.beadsLevel("lvl-2")
	f.setViewLastAt(time.Now().Add(-60 * time.Second))
	f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times a minute apart with MW_MAIL_VIEW_EVERY=120, want 1", n)
	}
}

func TestTheBeadsLevelIsReadOnceATickForTheViewAndTheSnapshotBoth(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)

	f.tick()

	if n := strings.Count(f.read("bd.log"), "vc status"); n != 1 {
		t.Fatalf("bd vc status was asked %d times in one tick, want 1:\n%s", n, f.read("bd.log"))
	}
	if f.viewRuns() != 1 || f.posternSubCalls("snapshot") != 1 {
		t.Fatalf("expected both the view and the snapshot on the first tick, got %q", f.read("postern.log"))
	}
}

func TestPosternViewIsSkippedWhereMwHasNoViewCommand(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.write("no-view", "", 0o644)

	out := f.tick()

	if n := f.viewRuns(); n != 0 {
		t.Fatalf("mw postern view ran %d times on an mw without it, want 0", n)
	}
	if n := f.viewProbes(); n != 1 {
		t.Fatalf("mw postern view --help was asked %d times, want once a tick", n)
	}
	if f.read("state/view-last") != "" {
		t.Fatal("recorded a view attempt for an mw that has no view to run")
	}
	if strings.Contains(out, "postern view") {
		t.Fatalf("expected an mw without the view to be passed over silently, got %q", out)
	}
	// The snapshot still runs as ever.
	if n := f.posternSubCalls("snapshot"); n != 1 {
		t.Fatalf("mw postern snapshot ran %d times, want 1", n)
	}
}

func TestAFailingPosternViewIsLoggedAndDoesNotStopTheTick(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.write("view-fails", "", 0o644)
	f.inbox("mw-aaa")

	out := f.tick()

	f.typed(announce("mw-aaa"))
	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times, want 1 (even though it failed)", n)
	}
	if !strings.Contains(out, "mw postern view did not finish cleanly") {
		t.Fatalf("output %q does not log the failed view", out)
	}
}

func TestASlowPosternViewIsKilledByItsOwnTimeoutAndNotRetriedInsideItsInterval(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.logsTimeouts()
	f.env = append(f.env, "MW_MAIL_VIEW_TIMEOUT=1")
	f.write("view-sleep", strconv.Itoa(int(hungSleep/time.Second)), 0o644)
	f.inbox("mw-aaa")

	start := time.Now()
	out := f.tick()
	elapsed := time.Since(start)

	f.typed(announce("mw-aaa"))
	if elapsed >= hungBound {
		t.Fatalf("the tick took %v; a view bounded to a 1s timeout should never have run near the %v it tried to sleep", elapsed, hungSleep)
	}
	if !strings.Contains(out, "mw postern view exceeded 1s") || !killedElapsed.MatchString(out) {
		t.Fatalf("output %q does not report the view's kill with its elapsed seconds", out)
	}

	f.beadsLevel("lvl-2")
	f.tick()
	if n := f.boundedRuns("postern view"); n != 1 {
		t.Fatalf("mw postern view ran %d times inside its interval after a kill, want 1", n)
	}
}

// aboveTheLimit puts the host over a limit of 2 with mail waiting and a view
// due, so a test can see what a tick skipped for load still does.
func (f *factory) aboveTheLimit() {
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.inbox("mw-aaa")
	f.load("3.50")
	f.env = append(f.env, "MW_MAIL_LOAD_LIMIT=2")
}

func TestASkippedTickPublishesAViewGoneStale(t *testing.T) {
	f := newFactory(t)
	f.aboveTheLimit()
	f.setViewLastAt(time.Now().Add(-6 * time.Minute))
	f.beadsLevel("lvl-2")

	out := f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times on a tick skipped for load with a view 6 minutes old, want 1\n%s", n, f.read("postern.log"))
	}
	if got := f.viewLevel(); got != "lvl-2" {
		t.Fatalf("recorded view level %q, want lvl-2", got)
	}
	if !regexp.MustCompile(`load 3\.50 is above 2; skipping this tick but publishing the view, \d+s stale`).MatchString(out) {
		t.Fatalf("output %q does not say the view is published on a skipped tick", out)
	}
	f.nothingMoreTyped("")
	if f.syncs() != 0 || f.bdCalls() != 1 || f.posternSubCalls("inbox") != 0 || f.posternSubCalls("snapshot") != 0 || f.read("nudge.log") != "" {
		t.Fatalf("a tick skipped for load did more than the view: mw %q, bd %q, postern %q", f.read("mw.log"), f.read("bd.log"), f.read("postern.log"))
	}
}

func TestASkippedTickLeavesAFreshViewAlone(t *testing.T) {
	f := newFactory(t)
	f.aboveTheLimit()
	f.setViewLastAt(time.Now().Add(-2 * time.Minute))
	f.beadsLevel("lvl-2")

	out := f.tick()

	f.nothingMoreTyped("")
	if f.viewRuns() != 0 || f.viewProbes() != 0 || f.syncs() != 0 || f.bdCalls() != 0 || f.posternCalls() != 0 {
		t.Fatalf("a tick skipped for load with a fresh view ran mw %q, bd %q, postern %q", f.read("mw.log"), f.read("bd.log"), f.read("postern.log"))
	}
	if strings.Contains(out, "publishing the view") {
		t.Fatalf("output %q says it publishes a fresh view", out)
	}
}

func TestASkippedTickPublishesNothingWhenTheBeadsHaveNotChanged(t *testing.T) {
	f := newFactory(t)
	f.aboveTheLimit()
	f.setViewLastAt(time.Now().Add(-6 * time.Minute))
	f.write("state/view-level", "lvl-1\n", 0o644)

	f.tick()

	if f.viewRuns() != 0 {
		t.Fatalf("mw postern view ran with the beads unchanged: %q", f.read("postern.log"))
	}
}

func TestTheViewMaxAgeIsTheHostsToSet(t *testing.T) {
	f := newFactory(t)
	f.aboveTheLimit()
	f.env = append(f.env, "MW_MAIL_VIEW_MAX_AGE=60")
	f.setViewLastAt(time.Now().Add(-2 * time.Minute))
	f.beadsLevel("lvl-2")

	f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times with MW_MAIL_VIEW_MAX_AGE=60 and a view 2 minutes old, want 1", n)
	}
}

func TestASkippedTickHasNoViewOnAHostThatDoesNotServeIt(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.posternKey()
	f.load("3.50")
	f.env = append(f.env, "MW_MAIL_LOAD_LIMIT=2")

	out := f.tick()

	if f.posternCalls() != 0 || strings.Contains(out, "publishing the view") {
		t.Fatalf("a host with no MW_MAIL_VIEW_EVERY ran postern %q, said %q", f.read("postern.log"), out)
	}
}

// With mw-view-follow.service active the view step is retired: it says so
// once, and runs nothing and asks mw nothing, tick after tick.
func TestPosternViewStepIsRetiredWhileTheFollowServiceIsActive(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.write("view-follow-active", "", 0o644)

	out := f.tick()
	f.beadsLevel("lvl-2")
	f.setViewLastAt(time.Now().Add(-1 * time.Hour))
	out += f.tick()

	if f.viewRuns() != 0 || f.viewProbes() != 0 {
		t.Fatalf("the view step ran with the follow service active: %q", f.read("postern.log"))
	}
	if n := strings.Count(out, "retired, mw postern view --follow does it"); n != 1 {
		t.Fatalf("said the step is retired %d times over two ticks, want once:\n%s", n, out)
	}
}

// The step comes back, and says nothing, once the service is not active.
func TestPosternViewStepRunsAgainWhenTheFollowServiceStops(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)
	f.write("view-follow-active", "", 0o644)
	f.tick()
	if err := os.Remove(f.path("view-follow-active")); err != nil {
		t.Fatal(err)
	}

	f.tick()

	if n := f.viewRuns(); n != 1 {
		t.Fatalf("mw postern view ran %d times after the service stopped, want 1", n)
	}
}

func TestAnEnterTheSessionDroppedIsPressedAgainAndTheTickSaysSo(t *testing.T) {
	f := newFactory(t)
	f.mayor("enter-lost-once", actingByID)
	f.inbox("mw-aaa")

	out := f.tick()

	if !strings.Contains(out, "pressed Enter again and it went") {
		t.Fatalf("the tick said %q, want that Enter was pressed again and it went", out)
	}
	if got := f.read("taken"); got != announce("mw-aaa") {
		t.Fatalf("the window took %q, want the announcement", got)
	}
	if got := f.announced(); got != "mw-aaa\n" {
		t.Fatalf("recorded ids %q", got)
	}
}

func TestALineThatNeverGoesIsPressedOnceMoreSaidStuckAndNotAnnounced(t *testing.T) {
	f := newFactory(t)
	f.mayor("enter-never", actingByID)
	f.inbox("mw-aaa")

	out := f.tick()

	if !strings.Contains(out, "on its input line still") {
		t.Fatalf("the tick said %q, want that the line is on its input line still", out)
	}
	if got := f.read("taken"); got != "" {
		t.Fatalf("the window took %q, want nothing", got)
	}
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that never went", got)
	}
}

// On a loaded host the session draws what is typed late: the line is said
// stuck all the same, and the test does not lean on the script's waits being
// long enough for the pane (mw-gq6.440: the laptop at load 57 of 20).
func TestALineThatNeverGoesIsSaidStuckThoughThePaneDrawsItLate(t *testing.T) {
	f := newFactory(t)
	f.mayor("enter-never-slow", actingByID)
	f.inbox("mw-aaa")

	out := f.tick()

	if !strings.Contains(out, "on its input line still") {
		t.Fatalf("the tick said %q, want that the line is on its input line still", out)
	}
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that never went", got)
	}
}

// On a loaded host the session takes seconds to set its terminal: the screen
// it draws is read only once the terminal reads each key as one key, so the
// line is typed, pressed and said stuck all the same, and the tick does not
// type into a terminal that is cooked and echoing and run out its 60 s
// (mw-gq6.861: the gates of mw-gq6.605, .612, .755, .858 and .859).
func TestALineThatNeverGoesIsSaidStuckThoughTheSessionTakesToSetItsTerminal(t *testing.T) {
	f := newFactory(t)
	f.mayor("enter-never-slow-terminal", actingByID)
	f.inbox("mw-aaa")

	out := f.tick()

	if !strings.Contains(out, "on its input line still") {
		t.Fatalf("the tick said %q, want that the line is on its input line still", out)
	}
	if got := f.announced(); got != "" {
		t.Fatalf("recorded %q for mail that never went", got)
	}
}

// subscribesToMail writes the Mayor's subscribe file naming mail, as the vault
// holds it.
func (f *factory) subscribesToMail() {
	f.write("vault/seats/mayor/subscribe.toml", "kinds = [\"mail\"]\n", 0o644)
}

// eventLog writes the follower's event log, one mail event to the Mayor for
// each bead, with seqs 1, 2, ... in order, and the Mayor's nudge cursor at
// told: the follower has told the Mayor of every event up to that seq.
func (f *factory) eventLog(told int, beads ...string) {
	var log strings.Builder
	for i, bead := range beads {
		fmt.Fprintf(&log, `{"seq":%d,"ts":"2026-10-15T16:02:00Z","kind":"mail","bead":"%s","actor":"mw@laptop","from":"","to":"","detail":"mayor","lane":"normal"}`+"\n", i+1, bead)
	}
	f.write(".local/state/mw/events/log.jsonl", log.String(), 0o600)
	f.write(".local/state/mw/events/nudge.json", fmt.Sprintf(`{"control":%d,"mayor":%d}`, told, told), 0o600)
}

// readDuringTheTick makes the stand-in mw nudge, which the script runs after it
// has listed the inbox and before it types, run script as the Mayor would
// meanwhile: bd mail read, which leaves the message out of the inbox.
func (f *factory) readDuringTheTick(script string) {
	f.write("during-tick", script, 0o644)
}

// Mail announced once and then read with bd mail read is never announced
// again, and a new mail after it is announced once (mw-gq6.572).
func TestMailReadAfterItWasAnnouncedIsNeverAnnouncedAgain(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")

	f.tick()
	f.typed(announce("mw-aaa"))

	f.inbox() // bd mail read mw-aaa
	f.tick()
	f.tick()
	f.nothingMoreTyped(announce("mw-aaa"))

	f.inbox("mw-bbb")
	f.tick()
	f.typed(announce("mw-aaa") + announce("mw-bbb"))
	f.tick()
	f.nothingMoreTyped(announce("mw-aaa") + announce("mw-bbb"))
}

// The inbox is listed at step 3 and typed from at step 8, with the quiet alarm,
// the view and the snapshot between, which can take a minute. Mail the Mayor
// read in that time is not announced: the inbox is read again just before the
// line is typed (mw-gq6.572).
func TestMailReadWhileTheTickWasRunningIsNotAnnounced(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa", "mw-bbb")
	f.readDuringTheTick("printf 'mw-bbb  a subject\\n' > \"$MW_TEST_DIR/inbox\"\n")

	f.tick()

	f.typed(announce("mw-bbb"))
	if got := f.announced(); got != "mw-bbb\n" {
		t.Fatalf("recorded ids %q, want only the mail still unread", got)
	}
}

// Mail all read by the time the line would be typed leaves nothing to type.
func TestMailAllReadWhileTheTickWasRunningTypesNothing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa")
	f.readDuringTheTick(": > \"$MW_TEST_DIR/inbox\"\n")

	out := f.tick()

	f.nothingMoreTyped("")
	if !strings.Contains(out, "read before it was typed") {
		t.Fatalf("the tick did not say the mail was read first:\n%s", out)
	}
}

// A mail the event nudge has told the Mayor of is not counted again here, even
// once the follower has stopped: one mail is one notice (mw-gq6.457).
func TestMailTheEventNudgeHasToldIsNotCountedAgain(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	f.eventLog(1, "mw-aaa")
	f.inbox("mw-aaa")

	f.tick()

	f.nothingMoreTyped("")
}

// Of the inbox, only the mail the follower has not told of yet is counted.
func TestOnlyMailPastTheEventNudgesCursorIsCounted(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	f.eventLog(1, "mw-aaa", "mw-bbb")
	f.inbox("mw-aaa", "mw-bbb", "mw-ccc")

	f.tick()

	f.typed(announce("mw-bbb", "mw-ccc"))
}

// The log the follower keeps is found where mw's config says it is.
func TestTheEventLogIsReadWhereTheConfigPutsIt(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	f.eventLog(1, "mw-aaa")
	for _, name := range []string{"log.jsonl", "nudge.json"} {
		if err := os.MkdirAll(f.path("elsewhere"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f.path(".local/state/mw/events/"+name), f.path("elsewhere/"+name)); err != nil {
			t.Fatal(err)
		}
	}
	f.write(".config/mw/config.toml", "events_log_path = \""+f.path("elsewhere/log.jsonl")+"\"\n", 0o644)
	f.inbox("mw-aaa")

	f.tick()

	f.nothingMoreTyped("")
}

// With no event nudge for a mail — the follower stopped before it told the
// Mayor — the mail line is typed as it always was.
func TestMailNoEventNudgeToldIsTypedAsEver(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	f.eventLog(0, "mw-aaa")
	f.inbox("mw-aaa")

	f.tick()

	f.typed(announce("mw-aaa"))
	if got := f.announced(); got != "mw-aaa\n" {
		t.Fatalf("recorded ids %q", got)
	}
}

// A seat whose subscribe file does not name mail was never told of it by the
// follower, whatever its cursor says: its mail is typed here.
func TestACursorPastMailTheSeatDoesNotSubscribeToStillTypes(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.eventLog(1, "mw-aaa")
	f.inbox("mw-aaa")

	f.tick()

	f.typed(announce("mw-aaa"))
}

// A Mayor parked at the harness's usage limit is not idle: the harness will not
// work what is typed before the reset, so nothing is typed, the ids are not
// recorded, and the event nudge's cursor stays where it was (mw-gq6.519).
func TestAMayorAtTheUsageLimitIsNotTypedAndTheNudgeIsHeldUntilItIsIdle(t *testing.T) {
	for _, state := range []string{"limit-menu", "limit-menu-selected", "limit-prompt"} {
		t.Run(state, func(t *testing.T) {
			f := newFactory(t)
			id := f.mayor(state, actingByID)
			f.subscribesToMail()
			f.eventLog(0, "mw-aaa")
			f.inbox("mw-aaa")
			cursor := f.read(".local/state/mw/events/nudge.json")

			out := f.tick()

			f.nothingMoreTyped("")
			if got := f.announced(); got != "" {
				t.Fatalf("recorded %q for mail that was never announced", got)
			}
			if got := f.read(".local/state/mw/events/nudge.json"); got != cursor {
				t.Fatalf("the nudge cursor moved to %q from %q", got, cursor)
			}
			if !strings.Contains(out, "usage limit") {
				t.Fatalf("the tick did not say the window is at the usage limit:\n%s", out)
			}

			// The limit resets: the pane is idle again and gets the held nudge.
			f.write("reset", "", 0o644)
			deadline := time.Now().Add(settleBudget)
			for strings.Contains(f.tmux("capture-pane", "-p", "-t", id), "Stop and wait") {
				if time.Now().After(deadline) {
					t.Fatal("the pane never cleared its limit screen")
				}
				time.Sleep(20 * time.Millisecond)
			}
			f.tick()
			f.typed(announce("mw-aaa"))
			if got := f.announced(); got != "mw-aaa\n" {
				t.Fatalf("recorded ids %q", got)
			}
		})
	}
}

// mw-gq6.613: half of the Laptop's new connections to the beads server came from
// this tick, every minute, with nothing changed. A tick that finds no new mail
// and the beads where it left them starts at most two bd of its own, the inbox
// and the level, and runs no snapshot, no view and no sync; the mw it runs for
// the quiet alarm and the postern count read over a connection kept open for
// their run (cmd/mw's keptquiet_test.go), so those start none.
func TestATickWithNothingChangedStartsAtMostTwoBd(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.servesTheView()
	f.posternKey()
	f.posternCount(0)

	f.tick()
	if f.posternSubCalls("snapshot") != 1 || f.viewRuns() != 1 {
		t.Fatalf("expected the first tick to write the snapshot and the view, got %q", f.read("postern.log"))
	}

	// Past both intervals, with the beads where the first tick left them.
	f.setSnapshotLastAt(time.Now().Add(-1 * time.Hour))
	f.setViewLastAt(time.Now().Add(-1 * time.Hour))
	bdBefore, nudgesBefore, syncsBefore := f.bdCalls(), f.nudgeCalls(), f.syncs()
	snapshotsBefore, viewsBefore := f.posternSubCalls("snapshot"), f.viewRuns()

	f.tick()

	bd := strings.Split(strings.TrimSpace(f.read("bd.log")), "\n")[bdBefore:]
	if len(bd) > 2 {
		t.Errorf("expected at most two bd started by a tick with nothing changed, got %d:\n%s", len(bd), strings.Join(bd, "\n"))
	}
	if f.posternSubCalls("snapshot") != snapshotsBefore || f.viewRuns() != viewsBefore {
		t.Errorf("expected no snapshot and no view with the beads unchanged, got %q", f.read("postern.log"))
	}
	if f.syncs() != syncsBefore {
		t.Errorf("expected no sync inside the sync interval, got %d more", f.syncs()-syncsBefore)
	}
	if f.nudgeCalls() != nudgesBefore+1 {
		t.Errorf("expected the quiet alarm read once, got %d more", f.nudgeCalls()-nudgesBefore)
	}
}

// The typed count names the ids it counts, so the Mayor can find each in the
// unread listing (mw-gq6.678): a mail nobody read is named and listed, one read
// or replied to (which leaves the listing) is named no more.
func TestTheLineNamesTheIdsItCountsAndEachIsInTheUnreadListing(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.inbox("mw-aaa", "mw-bbb")

	f.tick()

	typed := announce("mw-aaa", "mw-bbb")
	f.typed(typed)
	listed := f.read("inbox")
	for _, id := range []string{"mw-aaa", "mw-bbb"} {
		if !strings.Contains(typed, id) || !strings.Contains(listed, id) {
			t.Fatalf("%s is not both in the line %q and in the listing %q", id, typed, listed)
		}
	}

	// mw-aaa is read, mw-bbb replied to; mw-ccc arrives: only it is counted.
	f.inbox("mw-ccc")
	f.tick()
	f.typed(typed + announce("mw-ccc"))
}

// A long run of new mail names the first ten ids and says how many more there
// are, rather than putting a whole inbox on the input line.
func TestTheLineNamesTenIdsAndCountsTheRest(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	var ids []string
	for i := 0; i < 12; i++ {
		ids = append(ids, fmt.Sprintf("mw-id%02d", i))
	}
	f.inbox(ids...)

	f.tick()

	want := "New mail for mayor: 12 message(s): mw-id00, mw-id01, mw-id02, mw-id03, mw-id04, mw-id05, mw-id06, mw-id07, mw-id08, mw-id09 and 2 more. Run bd mail inbox.\n"
	f.typed(want)
}

// pathEnv is the PATH line the script runs with: the stand-ins, then only the
// system directories and those of the programs the script needs. Never the
// test process's whole PATH: dash skips a stand-in that is briefly "Text file
// busy" (a parallel test's fork still holds the descriptor that wrote it) and
// runs the next program of that name down PATH, and for mw that is the host's
// real one, whose `events wait` blocks for 50 minutes (mw-gq6.700).
func (f *factory) pathEnv() string {
	dirs := []string{f.path("bin"), "/usr/bin", "/bin"}
	for _, program := range []string{"tmux", "flock"} {
		if p, err := exec.LookPath(program); err == nil {
			dirs = append(dirs, filepath.Dir(p))
		}
	}
	return "PATH=" + strings.Join(dirs, ":")
}

// A pane that outlives kill-server (it ignores the hangup, as a session on a
// loaded host is still running when the signal comes) must not write into the
// test's temp dir once the factory's cleanup has returned: the dir is removed
// next, and a file written into it then fails the test at its cleanup with
// 'directory not empty' (mw-gq6.1556).
//
// The pane is ended only once it has written: on a loaded host it can be a long
// time between its start and its first write, and a pane ended in between leaves
// no file to compare. The pane sleeps there so that this is always so
// (mw-gq6.2202).
func TestAPaneThatIgnoresTheHangupIsEndedBeforeTheCleanupReturns(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not on PATH")
	}
	t.Parallel()
	dir := t.TempDir()
	socket := fmt.Sprintf("mw-test-mailnotify-stop-%d", os.Getpid())
	script := filepath.Join(dir, "pane.sh")
	body := "#!/bin/sh\ntrap '' HUP TERM\ntouch \"$1/started\"\nsleep 1\nwhile :; do date > \"$1/late.new\"; mv \"$1/late.new\" \"$1/late\"; sleep 0.05; done\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, "tmux", "-L", socket, "new-session", "-d", "-s", "stop", "sh", script, dir).CombinedOutput(); err != nil {
		t.Fatalf("tmux new-session: %v\n%s", err, out)
	}
	late := filepath.Join(dir, "late")
	for deadline := time.Now().Add(settleBudget); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(late); err == nil {
			break
		}
		if time.Now().After(deadline) {
			stopTmux(t, socket)
			if _, err := os.Stat(filepath.Join(dir, "started")); err != nil {
				t.Fatal("the pane never started")
			}
			t.Fatal("the pane started but never wrote")
		}
	}

	stopTmux(t, socket)

	entries := func() string {
		names, _ := filepath.Glob(filepath.Join(dir, "late*"))
		return strings.Join(names, " ")
	}
	before := entries()
	time.Sleep(300 * time.Millisecond)
	st1, err1 := os.Stat(late)
	time.Sleep(300 * time.Millisecond)
	st2, err2 := os.Stat(late)
	if err1 != nil || err2 != nil {
		t.Fatalf("the file the pane had written is gone after the cleanup returned: %v, %v (%q)", err1, err2, entries())
	}
	if !st1.ModTime().Equal(st2.ModTime()) || before != entries() {
		t.Fatalf("the pane was still writing into the temp dir after the cleanup returned (%q)", entries())
	}
}

// bigToldLog writes the follower's log with the Mayor told of n mail ids and
// archives the same many more, together over 200 KB: more than Linux hands one
// argument (128 KB), as the log of a host that has run for months holds
// (mw-gq6.2116). It returns the ids it wrote, so a test can take one as told.
func (f *factory) bigToldLog(n int) []string {
	var ids []string
	var live, archived strings.Builder
	line := `{"seq":%d,"ts":"2026-10-15T16:02:00Z","kind":"mail","bead":"%s","actor":"mw@laptop","from":"","to":"","detail":"mayor","lane":"normal"}` + "\n"
	for i := 1; i <= 2*n; i++ {
		id := fmt.Sprintf("mw-told.%06d", i)
		ids = append(ids, id)
		if i <= n {
			fmt.Fprintf(&archived, line, i, id)
		} else {
			fmt.Fprintf(&live, line, i, id)
		}
	}
	f.write(".local/state/mw/events/log.jsonl", live.String(), 0o600)
	f.write(".local/state/mw/events/archive/log-1.jsonl", archived.String(), 0o600)
	f.write(".local/state/mw/events/nudge.json", fmt.Sprintf(`{"control":%d,"mayor":%d}`, 2*n, 2*n), 0o600)
	if size := 13 * len(ids); size < 200*1024 {
		f.t.Fatalf("the told ids are %d bytes, under the 200 KB the story names", size)
	}
	return ids
}

// A told list longer than one argument may be is handed to grep in a file: the
// one mail not told is typed, not lost to 'Argument list too long'
// (mw-gq6.2116).
func TestAToldListOverOneArgumentsLimitStillTypesTheMailNotTold(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	ids := f.bigToldLog(9000)
	f.inbox("mw-new")
	_ = ids

	out := f.tick()

	f.typed(announce("mw-new"))
	if strings.Contains(out, "Argument list too long") {
		t.Fatalf("the tick said:\n%s", out)
	}
}

// In the same state, mail the follower did tell of is still not typed.
func TestAToldListOverOneArgumentsLimitStillLeavesOutTheMailTold(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	ids := f.bigToldLog(9000)
	f.inbox(ids[0], "mw-new", ids[len(ids)-1])

	f.tick()

	f.typed(announce("mw-new"))
}

// grepFailingOn puts a grep first on the script's PATH that fails with exit 2
// when it is given the file named by a -f argument ending in suffix, and is the
// real grep for everything else.
func (f *factory) grepFailingOn(suffix string) {
	f.write("bin/grep", "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in *"+suffix+") echo 'grep: broken' >&2; exit 2 ;; esac; done\nexec /usr/bin/grep \"$@\"\n", 0o755)
}

// A filter that fails is not read as 'nothing new': the mail is announced, and
// the failure is said on stderr (mw-gq6.2116).
func TestAFailingToldFilterAnnouncesTheMailAndSaysSo(t *testing.T) {
	f := newFactory(t)
	f.mayor("idle", actingByID)
	f.subscribesToMail()
	f.eventLog(1, "mw-aaa")
	f.inbox("mw-aaa", "mw-bbb")
	f.grepFailingOn("told-mail")

	out := f.tick()

	f.typed(announce("mw-aaa", "mw-bbb"))
	if !strings.Contains(out, "mail-notify: the filter for mail already told failed") {
		t.Fatalf("the tick did not say the filter failed:\n%s", out)
	}
}
