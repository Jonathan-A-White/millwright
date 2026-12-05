package application

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// IdleHostAfter is how long a host may have had room, with nothing started, before
// its dispatch tells the Mayor why (mw-gq6.1645): the sleep pass of 2026-11-22
// found four ready stories waiting on files, one running and six queued to land,
// and nothing had told the Mayor.
const IdleHostAfter = 15 * time.Minute

// MailIdle starts the subject of the mail that tells the Mayor a host with room
// has nothing to start.
const MailIdle = "Idle"

// IdleSpellKey is the note a host's dispatch keeps of its idle spell: the time
// of the first pass that had room and started nothing, RFC 3339, followed by
// " told" once the Mayor has been mailed for the spell.
func IdleSpellKey(host string) string { return "host." + host + ".idle_spell" }

const idleSpellTold = " told"

// IdleMailedKey is the note a host's dispatch keeps of the last idle-host mail:
// its time, RFC 3339, a space, and the counts it told. It outlives the spell, so
// a spell cut by one pass with no room and begun again with the same counts is
// not mailed again until IdleHostReminder has passed (mw-gq6.1779).
func IdleMailedKey(host string) string { return "host." + host + ".idle_mailed" }

// IdleHostReminder is how long after an idle-host mail the same counts are told
// again, for a new spell.
const IdleHostReminder = 24 * time.Hour

// waitingOnHimGates are the gates that pass a ready story over until the
// Mayor or the Governor does something: no session of this host can start it.
var waitingOnHimGates = []string{"hitl", "needs-files-key", "handed-back", "attempts-exhausted", "no-sweep", "tester-no-landed-story"}

// idleCounts are what a host that has room and starts nothing is waiting for.
type idleCounts struct {
	// files are the ready stories held on a file a running story names, and
	// holders says which file each waits on and who holds it, sorted and without
	// repeats.
	files   int
	holders []string
	// states say what each holder is doing, by the holder's text in holders; quiet
	// holders are those whose wait needs nobody (running, landing, or queued with
	// its batch not yet overdue), and allQuiet says every holder is one of them
	// (mw-gq6.1885).
	states   map[string]holderState
	allQuiet bool
	// onHim are the ready stories that wait on the Mayor or the Governor.
	onHim int
	// thawable are the held stories past their reason: StuckReport.PastReasonCount,
	// the number mw stuck prints as 'past their reason'.
	thawable int
}

// state is the counts without the time idle: what two mails must differ in to
// be two news.
func (c idleCounts) state() string {
	return fmt.Sprintf("%d|%s|%d|%d", c.files, strings.Join(c.holders, ";"), c.onHim, c.thawable)
}

func (c idleCounts) none() bool { return c.files+c.onHim+c.thawable == 0 }

// holderState is what a story holding a file is doing: said after the holder in
// the mail's line.
type holderState struct {
	// text is the state in words: running, landing, queued to land with the time
	// its batch is due, handed back, or held.
	text string
	// quiet says the holder's wait needs nobody to do anything.
	quiet bool
}

// holderStateOf reads what the holder of a file is doing from the stories this
// pass found running here or elsewhere. A holder that is not among them is a held
// story keeping its branch. A queued holder is landing when its rig's batch claim
// is held, and otherwise waits for the batch due BatchEvery after the oldest
// story its rig has queued; one that has waited past QueuedTooLongFactor times
// BatchEvery with no batch landing is a stall, as mw status says (mw-gq6.604).
func (d Dispatch) holderStateOf(ctx context.Context, id string, running []StoryDetail, every map[string]time.Duration) holderState {
	var holder *StoryDetail
	for i := range running {
		if running[i].Story.ID == id {
			holder = &running[i]
			break
		}
	}
	switch {
	case holder == nil:
		return holderState{text: "held"}
	case CloseOutAgain(*holder):
		return holderState{text: "handed back"}
	case !QueuedForBatch(*holder):
		return holderState{text: "running", quiet: true}
	}
	rig := holder.Merged().Rig
	if _, landing := BatchLandsOn(ctx, d.Memory, rig, d.now()); landing {
		return holderState{text: "landing", quiet: true}
	}
	if _, read := every[rig]; !read {
		every[rig] = domain.DefaultBatchEvery
		if d.Rules != nil {
			if rules, err := d.Rules.EpicRequirements(ctx, rig); err == nil {
				every[rig] = rules.LandingSettings().BatchEvery
			}
		}
	}
	// The batch is due BatchEvery after the oldest story its rig has queued.
	oldest := holder.QueuedAt
	for _, other := range running {
		if QueuedForBatch(other) && other.Merged().Rig == rig && !other.QueuedAt.IsZero() && (oldest.IsZero() || other.QueuedAt.Before(oldest)) {
			oldest = other.QueuedAt
		}
	}
	if oldest.IsZero() {
		return holderState{text: "queued to land, batch due", quiet: true}
	}
	due := oldest.Add(every[rig])
	if d.now().Sub(oldest) > QueuedTooLongFactor*every[rig] {
		return holderState{text: "queued to land, batch overdue since " + due.UTC().Format("15:04Z")}
	}
	return holderState{text: "queued to land, batch due " + due.UTC().Format("15:04Z"), quiet: true}
}

// idleCountsOf reads the counts off the pass: its Passed list for the gates, and
// the pass's shared-files holds for the file and holder, and what each holder is
// doing from the stories running. It leaves thawable to pastReason, which reads
// the tracker.
func (d Dispatch) idleCountsOf(ctx context.Context, passed []Passed, held filesHeldPass, running []StoryDetail) idleCounts {
	var c idleCounts
	every := map[string]time.Duration{}
	for _, p := range passed {
		switch {
		case p.Gate == "shared-files":
			c.files++
			if share, ok := held.shares[p.StoryID]; ok {
				holder := share.File + " held by " + share.With
				if share.Host != "" {
					holder += " on " + share.Host
				}
				if !slices.Contains(c.holders, holder) {
					c.holders = append(c.holders, holder)
					if c.states == nil {
						c.states = map[string]holderState{}
					}
					c.states[holder] = d.holderStateOf(ctx, share.With, running, every)
				}
			}
		case slices.Contains(waitingOnHimGates, p.Gate):
			c.onHim++
		}
	}
	slices.Sort(c.holders)
	c.allQuiet = len(c.holders) > 0
	for _, state := range c.states {
		c.allQuiet = c.allQuiet && state.quiet
	}
	return c
}

// subject is the subject of the mail. When every holder of a file is running,
// landing or queued for a batch not yet overdue, it says the host waits on them,
// so the Mayor can tell a wait from a stall by the subject alone (mw-gq6.1885).
func (c idleCounts) subject(host string, idle time.Duration) string {
	if !c.allQuiet {
		return fmt.Sprintf("%s: %s has had room for %s with nothing to start", MailIdle, host, elapsed(idle))
	}
	waits := fmt.Sprintf("%d landings", len(c.holders))
	if len(c.holders) == 1 {
		waits = "1 landing"
	}
	if c.onHim+c.thawable == 0 {
		return fmt.Sprintf("%s: %s waits on %s, nothing to do", MailIdle, host, waits)
	}
	return fmt.Sprintf("%s: %s waits on %s, the rest is in the body", MailIdle, host, waits)
}

// pastReason is how many held stories are past their reason, counted by the
// survey mw stuck runs (StuckSurvey.Find, StuckReport.PastReasonCount): one
// source for the mail and for mw stuck. A tracker that cannot read the graph, or
// a read that fails, counts none and says so as a note.
func (d Dispatch) pastReason(ctx context.Context, report *DispatchReport) int {
	graph, ok := d.Tracker.(BeadGraph)
	if !ok {
		return 0
	}
	found, err := StuckSurvey{Graph: graph, Comments: d.Tracker, Now: d.Now}.Find(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the holds past their reason could not be counted for the idle-host mail: %v", err))
		return 0
	}
	return found.PastReasonCount()
}

// idleHolderLines is how many files and holders the line names before it says
// how many more there are.
const idleHolderLines = 3

// line is the one line of counts the Mayor is mailed.
func (c idleCounts) line(host string, idle time.Duration) string {
	files := fmt.Sprintf("%d held on files", c.files)
	if len(c.holders) > 0 {
		named := make([]string, len(c.holders))
		for i, holder := range c.holders {
			named[i] = holder + " (" + c.states[holder].text + ")"
		}
		more := ""
		if len(named) > idleHolderLines {
			named, more = named[:idleHolderLines], fmt.Sprintf("; +%d more", len(c.holders)-idleHolderLines)
		}
		files += " (" + strings.Join(named, "; ") + more + ")"
	}
	return fmt.Sprintf("%s has had room for %s and started nothing: %s, %d waiting on him, %d thawable",
		host, elapsed(idle), files, c.onHim, c.thawable)
}

// tellIdleHost mails the Mayor one line of counts when this host has had room for
// IdleHostAfter and nothing to start, once for the spell, and not again for the same counts within IdleHostReminder (a spell cut by one pass with no room is a new spell). Room is the room the
// pass read (noRoom is empty, and the cap leaves a free place): the same words
// the no-room and cap gates use. A pass that started a story or failed to, one
// that finds a harness hold or a give-way, or one with no room ends the spell. A
// spell is told only once it has something to count, and the mail is sent
// only when Mailbox and Memory are set and IdleHostMail is on; a dry run reads and writes
// nothing. A note or mail that cannot be written is a note on the report, and
// the next pass tries again.
func (d Dispatch) tellIdleHost(ctx context.Context, held filesHeldPass, running []StoryDetail, noRoom string, free int, report *DispatchReport) {
	if !d.IdleHostMail || d.DryRun || d.Memory == nil || d.Mailbox == nil {
		return
	}
	key := IdleSpellKey(d.Host)
	kept, err := d.Memory.Note(ctx, key)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("this host's idle spell could not be read: %v", err))
		return
	}
	if noRoom != "" || free <= 0 || len(report.Started)+len(report.Failed) > 0 || report.HarnessHold != nil || report.GivesWay != nil {
		if kept != "" {
			if err := d.Memory.ClearNote(ctx, key); err != nil {
				report.Notes = append(report.Notes, fmt.Sprintf("this host's idle spell could not be ended: %v", err))
			}
		}
		return
	}
	stamp, told := strings.CutSuffix(kept, idleSpellTold)
	since, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		since = d.now()
		if err := d.Memory.SetNote(ctx, key, since.UTC().Format(time.RFC3339)); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("this host's idle spell could not be kept: %v", err))
		}
		return
	}
	if told || d.now().Sub(since) < IdleHostAfter {
		return
	}
	counts := d.idleCountsOf(ctx, report.Passed, held, running)
	counts.thawable = d.pastReason(ctx, report)
	if counts.none() {
		return
	}
	if d.toldAlready(ctx, counts, report) {
		if err := d.Memory.SetNote(ctx, key, since.UTC().Format(time.RFC3339)+idleSpellTold); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("this host's idle spell could not be marked as told: %v", err))
		}
		return
	}
	idle := d.now().Sub(since)
	if _, err := d.Mailbox.Send(ctx, NewMessage{
		From:    SeatIdentity(MwSeat, d.Host),
		To:      MayorMailbox,
		Subject: counts.subject(d.Host, idle),
		Body:    counts.line(d.Host, idle) + "\n",
	}); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the idle-host mail to %s could not be sent: %v", MayorMailbox, err))
		return
	}
	if err := d.Memory.SetNote(ctx, key, since.UTC().Format(time.RFC3339)+idleSpellTold); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the idle-host mail was sent, but that could not be remembered: %v", err))
	}
	if err := d.Memory.SetNote(ctx, IdleMailedKey(d.Host), d.now().UTC().Format(time.RFC3339)+" "+counts.state()); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the idle-host mail was sent, but its counts could not be remembered: %v", err))
	}
}

// toldAlready is whether the last idle-host mail told these counts less than
// IdleHostReminder ago: an earlier spell's mail, which a spell cut by one pass
// with no room has outlived. A note that cannot be read or understood tells
// nothing, and the mail is sent.
func (d Dispatch) toldAlready(ctx context.Context, counts idleCounts, report *DispatchReport) bool {
	kept, err := d.Memory.Note(ctx, IdleMailedKey(d.Host))
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the last idle-host mail could not be read: %v", err))
		return false
	}
	stamp, state, ok := strings.Cut(kept, " ")
	if !ok || state != counts.state() {
		return false
	}
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return false
	}
	return d.now().Sub(at) < IdleHostReminder
}
