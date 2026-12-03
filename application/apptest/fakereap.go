package apptest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeWindows satisfies the terminal a reaper watches.
var _ application.ReapTerminal = (*FakeWindows)(nil)

// And the terminal `mw seat take` renames a window through.
var _ application.SeatTakeTerminal = (*FakeWindows)(nil)

// And the one a window's subagents are looked for through.
var _ application.SubagentTerminal = (*FakeWindows)(nil)

// add opens a window of the given id — a numbered one when the id is empty —
// with an idle pane. The caller holds the lock.
func (f *FakeWindows) add(id string, window application.Window) {
	if id == "" {
		f.nextID++
		id = fmt.Sprintf("@%d", f.nextID)
	}
	f.open = append(f.open, window)
	f.ids = append(f.ids, id)
	f.panes = append(f.panes, application.PaneIdle)
}

// index is where a window of that id is among the open ones, -1 when it is not
// open. The caller holds the lock.
func (f *FakeWindows) index(id string) int {
	for i, have := range f.ids {
		if have == id {
			return i
		}
	}
	return -1
}

// HoldsWithID puts a window in the terminal as if something else had opened
// it, under the id a test names it by, which an empty id leaves to the fake.
func (f *FakeWindows) HoldsWithID(id, name string, opened time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add(id, application.Window{Name: name, Opened: opened})
}

// Pane says what the pane of an open window is doing.
func (f *FakeWindows) Pane(id string, state application.PaneState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(id)
	if i < 0 {
		return fmt.Errorf("no window %s is open", id)
	}
	f.panes[i] = state
	delete(f.screens, id)
	return nil
}

// Shows puts a screen on the pane of an open window, read as the terminal
// reads one: a screen the harness's usage limit is on (PaneUsageLimit) is
// PaneLimited, and UsageLimit reads its notice; any other screen leaves the
// pane idle.
func (f *FakeWindows) Shows(id, screen string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(id)
	if i < 0 {
		return fmt.Errorf("no window %s is open", id)
	}
	if f.screens == nil {
		f.screens = map[string]string{}
	}
	f.screens[id] = screen
	f.panes[i] = application.PaneIdle
	if _, on := application.PaneUsageLimit(screen); on {
		f.panes[i] = application.PaneLimited
	}
	return nil
}

// UsageLimit implements application.ReapTerminal: the limit on the screen
// Shows put on the pane, "" for a pane given none.
func (f *FakeWindows) UsageLimit(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if f.PaneErr != nil {
		return "", f.PaneErr
	}
	if f.index(id) < 0 {
		return "", fmt.Errorf("no window %s is open", id)
	}
	shown, _ := application.PaneUsageLimit(f.screens[id])
	return shown, nil
}

// BackgroundAgents implements application.ReapTerminal: the background-agent
// line on the screen Shows put on the pane, "" for a pane given none.
func (f *FakeWindows) BackgroundAgents(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if f.PaneErr != nil {
		return "", f.PaneErr
	}
	if f.index(id) < 0 {
		return "", fmt.Errorf("no window %s is open", id)
	}
	shown, _ := application.PaneBackgroundAgents(f.screens[id])
	return shown, nil
}

// RunsIn says which window the process under test is running in.
func (f *FakeWindows) RunsIn(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.here = id
}

// RunsNext says that a hand-run `mw next` for the story is running in the pane
// tree of the window, as when a Mayor re-runs a story by hand; an empty story
// is a `mw next` that names none.
func (f *FakeWindows) RunsNext(id, story string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nexts == nil {
		f.nexts = map[string]string{}
	}
	f.nexts[id] = story
}

// EndsNext says that the `mw next` running in the window has ended.
func (f *FakeWindows) EndsNext(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.nexts, id)
}

// NextRunning implements application.ReapTerminal.
func (f *FakeWindows) NextRunning(_ context.Context, id string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", false, f.Err
	}
	story, running := f.nexts[id]
	return story, running, nil
}

// RunsCommand says that a process with this command line runs below the pane of
// the window, as a shell command of the session does: `mw land lampas --only X`,
// or the `mw events wait` of a session that is waiting for mail.
func (f *FakeWindows) RunsCommand(id, command string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.commands == nil {
		f.commands = map[string][]string{}
	}
	f.commands[id] = append(f.commands[id], command)
}

// EndsCommand says that the process with this command line, which RunsCommand
// put below the pane of the window, has ended.
func (f *FakeWindows) EndsCommand(id, command string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var kept []string
	for _, have := range f.commands[id] {
		if have != command {
			kept = append(kept, have)
		}
	}
	f.commands[id] = kept
}

// RunningCommands implements application.ReapTerminal: the command lines
// RunsCommand put below the pane of the window.
func (f *FakeWindows) RunningCommands(_ context.Context, id string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	return append([]string(nil), f.commands[id]...), nil
}

// WritesSubagent says that a subagent of the session in the window, named
// agent, wrote its transcript at the time given, as a Clerk at work does.
func (f *FakeWindows) WritesSubagent(id, agent string, written time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subagents == nil {
		f.subagents = map[string]subagentWrite{}
	}
	f.subagents[id] = subagentWrite{agent: agent, written: written}
}

// subagentWrite is the newest transcript of a subagent of a window's session.
type subagentWrite struct {
	agent   string
	written time.Time
}

// SubagentWrite implements application.SubagentTerminal.
func (f *FakeWindows) SubagentWrite(_ context.Context, id string) (string, time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", time.Time{}, false, f.Err
	}
	have, found := f.subagents[id]
	return have.agent, have.written, found, nil
}

// Vanish removes a window as if a person had closed it: it is not recorded as
// closed by anyone the test is watching.
func (f *FakeWindows) Vanish(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remove(id)
}

// remove drops a window from the open ones. The caller holds the lock.
func (f *FakeWindows) remove(id string) {
	i := f.index(id)
	if i < 0 {
		return
	}
	f.open = append(f.open[:i:i], f.open[i+1:]...)
	f.ids = append(f.ids[:i:i], f.ids[i+1:]...)
	f.panes = append(f.panes[:i:i], f.panes[i+1:]...)
	delete(f.screens, id)
}

// IDOf is the id of the open window of that name, and whether there is one.
func (f *FakeWindows) IDOf(name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, window := range f.open {
		if window.Name == name {
			return f.ids[i], true
		}
	}
	return "", false
}

// IsOpen reports whether a window of that id is open.
func (f *FakeWindows) IsOpen(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.index(id) >= 0
}

// ClosedIDs is the id of every window Close closed, in order.
func (f *FakeWindows) ClosedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closed...)
}

// OpenWindows implements application.ReapTerminal.
func (f *FakeWindows) OpenWindows(_ context.Context) ([]application.ReapWindow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	windows := make([]application.ReapWindow, len(f.open))
	for i, window := range f.open {
		windows[i] = application.ReapWindow{ID: f.ids[i], Name: window.Name, Opened: window.Opened}
	}
	return windows, nil
}

// ThisWindow implements application.ReapTerminal.
func (f *FakeWindows) ThisWindow(_ context.Context) (application.ReapWindow, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return application.ReapWindow{}, false, f.Err
	}
	i := f.index(f.here)
	if f.here == "" || i < 0 {
		return application.ReapWindow{}, false, nil
	}
	return application.ReapWindow{ID: f.ids[i], Name: f.open[i].Name, Opened: f.open[i].Opened}, true, nil
}

// PaneState implements application.ReapTerminal.
func (f *FakeWindows) PaneState(_ context.Context, id string) (application.PaneState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if f.PaneErr != nil {
		return "", f.PaneErr
	}
	i := f.index(id)
	if i < 0 {
		return "", fmt.Errorf("no window %s is open", id)
	}
	if f.lines[id] != "" && f.panes[i] == application.PaneIdle {
		return application.PaneDraft, nil
	}
	return f.panes[i], nil
}

// typedInto is one call Type made: the window it typed into and the text.
type typedInto struct {
	id   string
	text string
}

// LoseEnters makes the next n Enter keys the window is sent do nothing, as
// when a hung session ignores them: the text stays on the input line. A
// negative n loses every one.
func (f *FakeWindows) LoseEnters(id string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lost == nil {
		f.lost = map[string]int{}
	}
	f.lost[id] = n
}

// Enters is how many Enter keys the window was sent, those Type sends included.
func (f *FakeWindows) Enters(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enters[id]
}

// InputLineOf is the text on the window's input line.
func (f *FakeWindows) InputLineOf(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lines[id]
}

// ClearInputLine empties the window's input line, as a person would.
func (f *FakeWindows) ClearInputLine(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.lines, id)
}

// Type implements application.ReapTerminal. What is recorded holds the
// newline Enter would really leave on a captured pane, though Type itself is
// given the line without one. Like the real one it presses Enter after the
// text, and that Enter may be lost (LoseEnters).
func (f *FakeWindows) Type(_ context.Context, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.index(id) < 0 {
		return fmt.Errorf("no window %s is open", id)
	}
	f.typed = append(f.typed, typedInto{id: id, text: text + "\n"})
	if f.lines == nil {
		f.lines = map[string]string{}
	}
	f.lines[id] += text
	f.enter(id)
	return nil
}

// enter presses Enter in the window: the input line is submitted unless the
// key is lost. The caller holds the lock.
func (f *FakeWindows) enter(id string) {
	if f.enters == nil {
		f.enters = map[string]int{}
	}
	f.enters[id]++
	if f.lost[id] != 0 {
		if f.lost[id] > 0 {
			f.lost[id]--
		}
		return
	}
	delete(f.lines, id)
}

// Enter implements application.ReapTerminal.
func (f *FakeWindows) Enter(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.index(id) < 0 {
		return fmt.Errorf("no window %s is open", id)
	}
	f.enter(id)
	return nil
}

// InputLine implements application.ReapTerminal.
func (f *FakeWindows) InputLine(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if f.PaneErr != nil {
		return "", f.PaneErr
	}
	if f.index(id) < 0 {
		return "", fmt.Errorf("no window %s is open", id)
	}
	return f.lines[id], nil
}

// Typed is the text of every call Type made into the window of that id, as it
// would appear on the pane after Enter, in order.
func (f *FakeWindows) Typed(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, t := range f.typed {
		if t.id == id {
			out = append(out, t.text)
		}
	}
	return out
}

// Close implements application.ReapTerminal.
func (f *FakeWindows) Close(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.index(id) < 0 {
		return nil
	}
	f.remove(id)
	f.closed = append(f.closed, id)
	return nil
}

// FakeReapArmer is an in-memory application.ReapArmer: nothing is started, and
// a test reads back what would have been.
type FakeReapArmer struct {
	mu sync.Mutex

	// Armed is every reaper Arm was asked to start, in order.
	Armed []application.ReapArming

	// Err, when set, is returned by Arm instead of recording anything.
	Err error
}

// FakeReapArmer satisfies the port.
var _ application.ReapArmer = (*FakeReapArmer)(nil)

// Arm implements application.ReapArmer.
func (f *FakeReapArmer) Arm(_ context.Context, arming application.ReapArming) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.Armed = append(f.Armed, arming)
	return nil
}

// Rename implements application.SeatTakeTerminal: the open window of that id
// is called name from now on.
func (f *FakeWindows) Rename(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	i := f.index(id)
	if i < 0 {
		return fmt.Errorf("no window %s is open", id)
	}
	f.open[i].Name = name
	return nil
}
