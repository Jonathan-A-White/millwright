package application

import (
	"regexp"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// DispatchGate is one reason mw dispatch leaves a ready story unclaimed. Name is
// the word the gate's own `// gate: <name>` comment in Dispatch.run carries.
type DispatchGate struct {
	Name string
	// Holds says what the gate waits for, as docs/dispatch-gates.md says it.
	Holds string
}

// DispatchGates is every gate in Dispatch.run, in the order a ready story meets
// them: the one place to look for them, so a new one is found beside the others
// (mw-gq6.419). The tests hold this list to the comments in dispatch.go and to
// docs/dispatch-gates.md.
var DispatchGates = []DispatchGate{
	{"paused", "the host is paused by a pause-host event: nothing at all is done"},
	{"hitl", "the story is labelled hitl, or demo with no files key (his own demo): the Governor must be present, the Mayor works it"},
	{"parent", "the story has child stories that are not closed: a parent is never a session's to take, its children are the work"},
	{"held-for", "the story carries a held-for-<event> label: it is parked behind an event and is not claimed until the label is removed"},
	{"no-path", "the story's path cannot be read"},
	{"no-host", "the path names no host"},
	{"other-host", "the path names another host"},
	{"harness-hold", "the harness stopped a session here (usage limit, rate limit, overloaded or failing API) and the time it named has not come"},
	{"no-room", "the host has no room: load, memory, a disk under its floor, or a grist tutor in use"},
	{"calm-wait", "a P1 (or P0) close-out on this host waits for the host to calm and the story is of lower priority: it would load the host further"},
	{"closing-out", "a close-out (mw next, by hand or by mw-closeout) is running on it, on any host, and its mark in the tracker has not lapsed: it is being landed by the Mayor, and a new attempt would spend one while he waits"},
	{"queued", "its work is done and it is labelled run:queued for its rig's batch, yet it is open: mw land takes it, a new attempt would redo done work"},
	{"landed", "its last run landed it and only the close was lost"},
	{"blocked", "it waits on a story that is not closed"},
	{"rig-not-checked-out", "the rig is not under [rigs] in the config file"},
	{"skip-rigs", "the host declines the rig ([dispatch] skip_rigs) and the story is pathed auto: it is left to the other hosts, until none has taken it for the way-out wait (skip_rigs_wait_min, default 20 minutes); a story pathed to the host by name is taken"},
	{"smoke-hold", "the rig's last grist smoke failed and the story does not name a failing example in its smoke_examples, title or description"},
	{"metered-network", "the rig installs dependencies and the network is metered"},
	{"no-grist-key", "the story's acceptance or description runs mw grist eval or mw grist smoke, or its acceptance asks for grist evals in other words or names a path under grinds/, or its path carries smoke_examples, or its files key names a path under grinds/, and the host has no readable grist test key"},
	{"data-host", "its files key names data of the rig that only some hosts hold (the rig's data_hosts and data_files), and this host is not one: it needs a data host"},
	{"formula-not-installed", "the path's formula is not installed in the vault"},
	{"no-sweep", "a bug filed after the sweep rule has no line beginning 'Sweep:' in its acceptance"},
	{"tester-no-landed-story", "it is a Tester story whose description has no 'Landed story: <id>' line, so its session could not file a finding"},
	{"attempts-exhausted", "it was started max_attempts times already"},
	{"handed-back", "its Builder handed it back and no RE-PATHED: comment says what changed since"},
	{"needs-files-key", "it names no files key and its rig's file says files_expected = true: mw path set <id> files=<csv> ends it, and it holds no other story back"},
	{"shared-files", "it names a file a running story of the rig names or has changed"},
	{"testers-per-rig", "it is a Tester story and its rig runs testers_per_rig Tester stories already, on any host"},
	{"drained", "the host is held at cap 0, drained for a restart: it starts nothing, and still syncs and closes out"},
	{"cap", "the host runs as many sessions as it may"},
}

// gristCommand is a command that needs the factory's grist test key.
var gristCommand = regexp.MustCompile(`\bmw grist (eval|smoke)\b`)

// gristEvalWords is a criterion that asks for grist evals in words other than
// the command: eval or evals within a sentence of grist or grind(s), either way
// round (mw-gq6.1658).
var gristEvalWords = regexp.MustCompile(`(?i)\b(?:grist|grinds?)\b[^.\n]{0,30}\bevals?\b|\bevals?\b[^.\n]{0,30}\b(?:grist|grinds?)\b`)

// gristPathWords is a criterion that names a path under grinds/ (mw-gq6.1913).
var gristPathWords = regexp.MustCompile(`(?:^|[^\w/])grinds/`)

// needsGristTestKey says a story's checks need the grist test key: its
// acceptance or description runs mw grist eval or mw grist smoke, it carries a
// smoke_examples key (mw-gq6.741), or its files key names a path or glob under
// grinds/, where a changed example must be proved live (mw-gq6.779), or its
// acceptance asks for grist evals in other words (gristEvalWords), or its
// acceptance, not its description, names a grinds/ path (gristPathWords).
func needsGristTestKey(detail StoryDetail) bool {
	return len(detail.SmokeExamples) > 0 || gristCommand.MatchString(detail.Acceptance) || gristCommand.MatchString(detail.Description) ||
		gristEvalWords.MatchString(detail.Acceptance) || gristPathWords.MatchString(detail.Acceptance) ||
		filesKeyNamesGrinds(detail.Merged().Files)
}

// filesKeyNamesGrinds says a files key names grinds/ itself or anything under it.
func filesKeyNamesGrinds(files string) bool {
	for _, name := range domain.FileList(files) {
		if name == GristSmokeDir || strings.HasPrefix(name, GristSmokeDir+"/") {
			return true
		}
	}
	return false
}
