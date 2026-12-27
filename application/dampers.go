package application

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// DamperLimits are the thresholds the DAMPERS section trips on, each a config
// key of the [dampers] table; a zero field reads its default.
type DamperLimits struct {
	// ReadyP1 is how many ready P1 stories there may be before the WIP alarm.
	ReadyP1 int
	// P1UntouchedDays is how many days a P1 story may go unchanged.
	P1UntouchedDays int
	// DemoWaitingDays is how many days a landed demo may wait for him.
	DemoWaitingDays int
	// GrillingDays is how many days a grilling may stay open with no card.
	GrillingDays int
	// TestersPerRig is how many Tester stories may run on one rig at once.
	TestersPerRig int
	// ReviewQueue is how many open cards, open demos and unrun hands steps he
	// may have waiting.
	ReviewQueue int
	// NeedsYou is how many needs waiting on him the view's counts file may show
	// before the alarm rings: the number his badge reads.
	NeedsYou int
	// ReadyFixesPerRig is how many fix-lane stories below P1 may be ready on one
	// rig before the fix queue alarm.
	ReadyFixesPerRig int
}

// The defaults of DamperLimits.
const (
	DefaultDamperReadyP1          = 10
	DefaultDamperP1UntouchedDays  = 5
	DefaultDamperDemoWaitingDays  = 7
	DefaultDamperGrillingDays     = 7
	DefaultDamperTestersPerRig    = 1
	DefaultDamperReviewQueue      = 8
	DefaultDamperNeedsYou         = 25
	DefaultDamperReadyFixesPerRig = 10
)

// DamperFacts is everything the alarms are judged from, all read already.
type DamperFacts struct {
	Now time.Time
	// Work is the stories ready and running on every host.
	Work WorkInHand
	// Graph is every bead the tracker holds, read for its open grillings.
	Graph []domain.GraphBead
	// Notes are the tracker's notes, read for his open cards and unrun hands steps.
	Notes map[string]string
	// Starved are the rigs the hosts' dispatches note they hold back whole.
	Starved []StarvedRig
	// Stuck are the held roots that live beads wait behind (mw stuck).
	Stuck StuckReport
	// LoopSitting is the weekly loop sitting as the notes keep it; the alarm is
	// judged only when it was read (mw-gq6.997).
	LoopSitting LoopSitting
	// NeedsCounts is the bytes of the counts file the view writes beside itself
	// (PosternNeedsCountsFile); nil when there is none to read.
	NeedsCounts []byte
	// Proposals are the PROPOSED comments of mw verify match that no VERIFIED or
	// REJECTED comment answers (ProposalsOf); the alarm is judged from their age.
	Proposals []DamperProposal
	// SlowMakes are the cloud alarms of the book (CloudState.MakeAlarms): a
	// make past the plan's limit, a box locked at Vultr past CloudLockedLimit
	// (mw-gq6.1113, mw-gq6.1127).
	SlowMakes []CloudMakeAlarm
	// Receipts are the receipts of ours that no real answer has followed
	// (PosternReceiptKey's notes).
	Receipts []PosternReceipt
	// FeatureFloor is, for each rig whose file keeps a feature_floor, how many
	// feature-lane stories below P1 it keeps ready; a rig not in it has no floor.
	FeatureFloor map[string]int
}

// DamperProposal is one bead holding a proposal of mw verify match that nobody
// has confirmed, with when its oldest standing PROPOSED comment was written.
type DamperProposal struct {
	Bead  string
	Since time.Time
}

// DamperProposalWaiting is how long a proposal may wait for a confirm before
// DAMPERS names it.
const DamperProposalWaiting = 2 * 24 * time.Hour

// ProposalsOf finds, in each bead's comments, the standing proposals of mw verify
// match: a PROPOSED comment not taken back by a later REJECTED one, on a bead with
// no VERIFIED comment. A bead is named once, at its oldest standing proposal's
// comment time; a comment with no time is left out. Beads come in id order.
func ProposalsOf(comments map[string][]Comment) []DamperProposal {
	var found []DamperProposal
	beads := make([]string, 0, len(comments))
	for bead := range comments {
		beads = append(beads, bead)
	}
	sort.Strings(beads)
	for _, bead := range beads {
		list := comments[bead]
		if verifiedIn(list) {
			continue
		}
		var since time.Time
		for _, p := range proposalsIn(list) {
			for _, c := range list {
				if firstWord(c.Text) == VerifyProposedWord && strings.Contains(c.Text, p.Txid) && !c.Created.IsZero() {
					if since.IsZero() || c.Created.Before(since) {
						since = c.Created
					}
				}
			}
		}
		if !since.IsZero() {
			found = append(found, DamperProposal{Bead: bead, Since: since})
		}
	}
	return found
}

// DamperAlarm is one tripped alarm: the principle in a word (WIP, ageing,
// review), what is wrong, and the beads, all of them.
type DamperAlarm struct {
	Principle string
	Text      string
	Beads     []string
	// Identity, when set, is what the alarm is, apart from the words that age (a
	// duration): two hosts that raise alarms of one Identity raise one alarm.
	Identity string
	// Wait marks an alarm that is a wait on a host's room (load), not a fault:
	// the Mayor's to know and nobody's to be paged for (mw-gq6.870).
	Wait bool
	// Waited, set for a starved rig, is how long none of it had run when the
	// alarm was judged: a wait is mailed only when it is long (mw-gq6.2298).
	Waited time.Duration
	// Detail, when set, says for a bead of the alarm what of it counts, on the one
	// line the bead has in FullList.
	Detail map[string]string
}

// DampersReport is what the alarms found, with the counts mw doctor repeats.
type DampersReport struct {
	Alarms []DamperAlarm
	Counts DamperCounts
	Limits DamperLimits
}

// DamperCounts are the numbers behind the alarms.
type DamperCounts struct {
	ReadyP1       int
	P1Untouched   int
	DemosWaiting  int
	GrillingsBare int
	TesterRigs    int
	ReviewQueue   int
	StarvedRigs   int
	// StuckLive and StuckRoots are the live beads behind held roots and the roots.
	StuckLive  int
	StuckRoots int
	// Inversions are the beads below the priority of what waits on them.
	Inversions int
	// OwedReceipts are his posts that have only a receipt past OwedGrace.
	OwedReceipts int
	// OpenRefused are the open stories a run state has kept from dispatch for over
	// OpenRefusedAge (mw-gq6.1026).
	OpenRefused int
	// NeedsYou is the count of needs waiting on him in the view's counts file;
	// zero when there is none or it is stale.
	NeedsYou int
	// NeedsYouSplit is the badge's number split by kind, printed beside the review
	// queue; it judges nothing (mw-gq6.1643).
	NeedsYouSplit NeedsYouSplit
}

// DampersHeading heads the section naming the alarms that are tripped: the
// factory's work in progress and ageing, and the review queue it is building
// for him. The report leaves the section out when none is.
const DampersHeading = "DAMPERS"

// The principle each alarm names, in a word.
const (
	DamperWIP    = "WIP"
	DamperAgeing = "ageing"
	DamperReview = "review"
	// DamperStuck is the alarm for live beads behind a held root that cannot move.
	DamperStuck = "stuck"
	// DamperInversion is the alarm for a bead below the priority of what waits on it.
	DamperInversion = "inversion"
	// DamperMetered is the alarm for ready stories pinned to this host, on a rig
	// that installs dependencies, while the network is metered: dispatch passes
	// them, and only host=auto lets another host take them (mw-gq6.702).
	DamperMetered = "metered"
	// DamperRefusedHold is the alarm for a refused claim that keeps its files from
	// a ready story: the fix it waits for, or a story passed over behind it for
	// RefusedHoldTooLong (mw-gq6.941).
	DamperRefusedHold = "refused claim"
	// DamperOpenRefused is the alarm for an open story that a run state keeps from
	// being dispatched (run:blocked, stopped, stuck, landed) for over
	// OpenRefusedAge: no tick takes it and nothing else says it (mw-gq6.1026).
	DamperOpenRefused = "refused open"
	// DamperDoctor is the alarm for a check another host's doctor left faulty:
	// its report reaches the home as a note, since nobody reads that host's log.
	DamperDoctor = "doctor"
	// DamperNeedsYou is the alarm for the needs waiting on him that his badge
	// counts, read from the counts file the view writes (mw-27f7myz.4).
	DamperNeedsYou = "needs you"
	// DamperProposals is the alarm for proposals of mw verify match that nobody
	// has confirmed in DamperProposalWaiting (mw-27f7myz.10).
	DamperProposals = "proposals"
	// DamperCloudMake is the alarm for a cloud box whose make has not finished
	// after the plan's slow-make limit: it is billed and takes no story, and it
	// names the box and what Vultr says of it (mw-gq6.1113).
	DamperCloudMake = "cloud make"
	// DamperDriveFloor is the alarm for a WSL host whose Windows drive has less
	// free than the floor: dispatch starts no new Builder there while it lasts
	// (mw-gq6.1428).
	DamperDriveFloor = "drive floor"
	// DamperRootFloor is the alarm for a host whose own root filesystem has less
	// free than the floor: dispatch starts no new Builder there while it lasts
	// (mw-6ww.185.6).
	DamperRootFloor = "root floor"
	// DamperOwed is the alarm for his posts that have only a receipt of ours
	// past OwedGrace: mw postern owed lists them (mw-gq6.1539).
	DamperOwed = "owed"
	// DamperFeatureFloor is the alarm for a rig with a feature_floor and fewer
	// feature-lane stories ready below P1 than it: the Mayor carves or releases a
	// feature before another fix (mw-6ww.119.10.4).
	DamperFeatureFloor = "feature floor"
	// DamperFixQueue is the alarm for a rig with more fix-lane stories ready below
	// P1 than ready_fixes_per_rig: the Mayor releases none, and folds or ices.
	DamperFixQueue = "fix queue"
)

// DoctorInstallChecks are the checks of mw doctor that say a fix the Governor
// installs by hand is not installed on a WSL host: the fstrim drop-ins, the
// Windows drive's report and windows-state, whose faults (the wsl-flag task, a
// pending restart, the system drive's room) are the Governor's to put right on
// the Windows side. DAMPERS goes on naming one a host's last report left faulty
// after that report has gone stale (mw-gq6.1429, mw-6ww.185.20).
var DoctorInstallChecks = []string{"wsl-trim", "wsl-drive-free", "windows-state"}

// damperNamed is how many beads an alarm's line names before it counts the rest.
const damperNamed = 5

func (l DamperLimits) orDefaults() DamperLimits {
	for _, one := range []struct {
		have *int
		want int
	}{
		{&l.ReadyP1, DefaultDamperReadyP1}, {&l.P1UntouchedDays, DefaultDamperP1UntouchedDays},
		{&l.DemoWaitingDays, DefaultDamperDemoWaitingDays}, {&l.GrillingDays, DefaultDamperGrillingDays},
		{&l.TestersPerRig, DefaultDamperTestersPerRig}, {&l.ReviewQueue, DefaultDamperReviewQueue},
		{&l.NeedsYou, DefaultDamperNeedsYou}, {&l.ReadyFixesPerRig, DefaultDamperReadyFixesPerRig},
	} {
		if *one.have <= 0 {
			*one.have = one.want
		}
	}
	return l
}

// Line is the alarm as one report line: the principle, what is wrong, and up
// to five beads, then how many more.
func (a DamperAlarm) Line() string {
	line := a.Principle + " · " + a.Text
	if a.Principle == DamperStuck || a.Principle == DamperInversion || a.Principle == DamperMetered || a.Principle == DamperNoHost || a.Principle == DamperDoctor || a.Principle == DamperNeedsFilesKey || a.Principle == DamperRefusedHold || a.Principle == DamperOpenRefused || a.Principle == DamperCloudMake || a.Principle == DamperFeatureFloor || a.Principle == DamperFixQueue {
		line = a.Principle + ": " + a.Text
	}
	if len(a.Beads) == 0 {
		return line
	}
	named := a.Beads
	// Every story the metered alarm names is one the Mayor repaths, and no other
	// command lists them, so it is never cut.
	if len(named) > damperNamed && a.Principle != DamperMetered {
		named = named[:damperNamed]
	}
	line += ": " + strings.Join(named, " ")
	if rest := len(a.Beads) - len(named); rest > 0 {
		line += fmt.Sprintf(" +%d (all: %s)", rest, a.fullCommand())
	}
	return line
}

// fullCommand is the command that prints every bead of the alarm: mw stuck for
// the held roots, mw stuck --dampers for the rest.
func (a DamperAlarm) fullCommand() string {
	if a.Principle == DamperStuck {
		return "mw stuck"
	}
	return "mw stuck --dampers"
}

// FullList is every alarm with every bead it names, one a line under the
// alarm's own text, for mw stuck --dampers: the whole list that Line cuts at
// damperNamed. With no alarm tripped it is a single line saying so.
func (r DampersReport) FullList() string {
	if len(r.Alarms) == 0 {
		return "no damper alarm\n"
	}
	var out strings.Builder
	for _, alarm := range r.Alarms {
		head := alarm.Principle + " · " + alarm.Text
		if alarm.Principle == DamperStuck || alarm.Principle == DamperInversion {
			head = alarm.Principle + ": " + alarm.Text
		}
		out.WriteString(head + "\n")
		for _, bead := range alarm.Beads {
			if detail := alarm.Detail[bead]; detail != "" {
				bead += " (" + detail + ")"
			}
			out.WriteString("  " + bead + "\n")
		}
	}
	return out.String()
}

// QueueLines are the review queue against its limit and, beside it, the number
// Postern's Needs you badge shows, split by kind: what mw stuck --dampers
// prints after the alarms, tripped or not. The limit is judged on the review
// queue alone.
func (r DampersReport) QueueLines() string {
	return fmt.Sprintf("his review queue %d (limit %d)\n%s\n",
		r.Counts.ReviewQueue, r.Limits.orDefaults().ReviewQueue, r.Counts.NeedsYouSplit.Line())
}

// MeteredPinned is the alarm for the ready stories pinned to host whose rig is
// in heavy: while the network is metered mw dispatch on that host passes them
// all (gate metered-network), and a pin to a home host lets no other take them.
// It is the zero alarm, with no beads, when none is. Parents and hands beads are
// never dispatched, so they are left out (mw-gq6.702).
func MeteredPinned(work WorkInHand, host string, heavy map[string]bool) (DamperAlarm, bool) {
	var stuck []string
	for _, d := range work.Ready {
		merged := d.Merged()
		if d.IsParent() || d.Hitl() || merged.Host == "" || merged.Host == domain.HostAuto || merged.Host != host || !heavy[merged.Rig] {
			continue
		}
		stuck = append(stuck, d.Story.ID)
	}
	if len(stuck) == 0 {
		return DamperAlarm{}, false
	}
	return DamperAlarm{
		Principle: DamperMetered,
		Text:      fmt.Sprintf("pinned to %s, metered, its rig installs dependencies: set host=auto", host),
		Beads:     stuck,
	}, true
}

// RefusedHoldTooLong is how long a ready story may have been passed over for a
// file a refused claim holds before mw status names it under DAMPERS: a refused
// claim keeps its files until a retry or a hold, so the wait does not end.
const RefusedHoldTooLong = time.Hour

// RefusedHold is a ready story that mw dispatch passes over for a file a
// refused claim holds. The claim is kept, with its worktree and branch, so the
// next attempt continues its branch and a story released beside it does not land
// on a file that branch must rebase over; the cure is the Mayor's, run where the
// claim is: mw retry <id> --hold.
type RefusedHold struct {
	// Refused is the claim, and Host the host that holds it.
	Refused StoryDetail
	Host    string
	// Down is what mw status says of Host when it does not answer ("" when it
	// does): the cure then runs from elsewhere, not on it (mw-gq6.1515).
	Down string
	// Ready is the story passed over, and File the file it shares with Refused.
	Ready StoryDetail
	File  string
	// Since is when a dispatch first held Ready for its files, as the hosts' notes
	// say; zero when none noted it.
	Since time.Time
}

// Cycle says the story passed over is the fix the refused claim waits for
// (cause_fix): each waits on the other, and nothing ends it by itself.
func (h RefusedHold) Cycle() bool {
	return h.Refused.CauseFix != "" && h.Refused.CauseFix == h.Ready.Story.ID
}

// Alarm is the DAMPERS line for a cycle, whenever it began, and for a story
// held longer than RefusedHoldTooLong; false for any other.
func (h RefusedHold) Alarm(now time.Time) (DamperAlarm, bool) {
	refused, ready := h.Refused.Story.ID, h.Ready.Story.ID
	cure := fmt.Sprintf("cure, run on %s: mw retry %s --hold", h.Host, refused)
	if h.Down != "" {
		cure = fmt.Sprintf("%s, so run from elsewhere: %s", h.Down, fromElsewhereCure(refused))
	}
	switch {
	case h.Cycle():
		return DamperAlarm{
			Principle: DamperRefusedHold,
			Text: fmt.Sprintf("cycle: %s mends refused %s and shares %s with it, so the fix waits behind the story it fixes; %s",
				ready, refused, h.File, cure),
		}, true
	case !h.Since.IsZero() && now.Sub(h.Since) > RefusedHoldTooLong:
		return DamperAlarm{
			Principle: DamperRefusedHold,
			Text: fmt.Sprintf("%s passed over %s behind refused %s (shares %s); %s",
				ready, elapsed(now.Sub(h.Since)), refused, h.File, cure),
		}, true
	}
	return DamperAlarm{}, false
}

// Write writes the DAMPERS section, with a blank line after it, or nothing
// when no alarm is tripped.
func (r DampersReport) Write(b *strings.Builder) {
	if len(r.Alarms) == 0 {
		return
	}
	clip(b, DampersHeading)
	for _, alarm := range r.Alarms {
		wrapInto(b, "  ", alarm.Line())
	}
	b.WriteString("\n")
}

// CountsLine is the counts against their limits on one line, for mw doctor.
func (r DampersReport) CountsLine() string {
	l, c := r.Limits.orDefaults(), r.Counts
	return fmt.Sprintf("dampers: ready P1 %d (limit %d), P1 untouched %d days or more %d, demos waiting %d days or more %d, grillings with no card %d, rigs with over %d Tester running %d, his review queue %d (limit %d)",
		c.ReadyP1, l.ReadyP1, l.P1UntouchedDays, c.P1Untouched, l.DemoWaitingDays, c.DemosWaiting, c.GrillingsBare, l.TestersPerRig, c.TesterRigs, c.ReviewQueue, l.ReviewQueue)
}

// ReadDampers judges the facts against the limits.
func ReadDampers(facts DamperFacts, limits DamperLimits) DampersReport {
	limits = limits.orDefaults()
	report := DampersReport{Limits: limits}
	days := func(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

	live := liveStories(facts.Work)

	var readyP1, untouched, demos, oldDemos []string
	for _, d := range facts.Work.Ready {
		if d.Priority == 1 && !d.IsParent() && !d.Hitl() {
			readyP1 = append(readyP1, d.Story.ID)
		}
	}
	for _, d := range live {
		if d.IsEpic || !workable(d) {
			continue
		}
		if touched := firstKnown(d.Updated, d.Created); d.Priority == 1 && !touched.IsZero() && facts.Now.Sub(touched) > days(limits.P1UntouchedDays) {
			untouched = append(untouched, d.Story.ID)
		}
	}
	for _, d := range QueuedDemos(facts.Work) {
		demos = append(demos, d.Story.ID)
		if filed := firstKnown(d.Created, d.Updated); !filed.IsZero() && facts.Now.Sub(filed) > days(limits.DemoWaitingDays) {
			oldDemos = append(oldDemos, d.Story.ID)
		}
	}

	cards, _, hands := reviewQueue(facts)
	var bare []string
	byID := map[string]domain.GraphBead{}
	for _, b := range facts.Graph {
		byID[b.ID] = b
	}
	for _, b := range facts.Graph {
		if !b.IsGrilling() || !b.IsOpen() || b.Created.IsZero() || facts.Now.Sub(b.Created) <= days(limits.GrillingDays) {
			continue
		}
		if !slices.Contains(cards, b.ID) && !hasHitlCardLinked(b, facts.Graph, byID) {
			bare = append(bare, b.ID)
		}
	}

	testers := map[string][]string{}
	for _, d := range facts.Work.RunningLive(facts.Now) {
		if IsTesterStory(d) {
			rig := d.Merged().Rig
			testers[rig] = append(testers[rig], d.Story.ID)
		}
	}
	var rigs []string
	for rig, ids := range testers {
		if len(ids) > limits.TestersPerRig {
			rigs = append(rigs, rig)
		}
	}
	sort.Strings(rigs)

	queue := reviewBeads(cards, demos, hands)

	report.Counts = DamperCounts{
		ReadyP1: len(readyP1), P1Untouched: len(untouched), DemosWaiting: len(oldDemos),
		GrillingsBare: len(bare), TesterRigs: len(rigs), ReviewQueue: len(queue),
	}
	add := func(principle, text string, beads []string) {
		report.Alarms = append(report.Alarms, DamperAlarm{Principle: principle, Text: text, Beads: beads})
	}
	// A rig with nothing running is the loudest: it comes first.
	starved := StarvedAlarms(facts.Starved, facts.Work, facts.Now)
	report.Alarms = append(report.Alarms, starved...)
	report.Counts.StarvedRigs = len(starved)
	if live := facts.Stuck.LiveBehind(); live > 0 {
		roots := make([]string, len(facts.Stuck.Roots))
		for n, root := range facts.Stuck.Roots {
			roots[n] = root.ID
		}
		report.Counts.StuckLive, report.Counts.StuckRoots = live, len(roots)
		add(DamperStuck, facts.Stuck.Summary(), roots)
	}
	for _, o := range OpenRefusedStories(facts.Work, facts.Now) {
		report.Counts.OpenRefused++
		report.Alarms = append(report.Alarms, o.Alarm())
	}
	if inverted := InversionsOf(facts.Graph); len(inverted) > 0 {
		report.Counts.Inversions = len(inverted)
		add(DamperInversion, InversionSummary(inverted), nil)
	}
	if alarm, overdue := facts.LoopSitting.Alarm(facts.Now); overdue {
		report.Alarms = append(report.Alarms, alarm)
	}
	if len(readyP1) > limits.ReadyP1 {
		add(DamperWIP, fmt.Sprintf("%d ready P1 stories (limit %d)", len(readyP1), limits.ReadyP1), readyP1)
	}
	if len(untouched) > 0 {
		add(DamperAgeing, fmt.Sprintf("%d P1 untouched over %d days", len(untouched), limits.P1UntouchedDays), untouched)
	}
	if len(oldDemos) > 0 {
		add(DamperAgeing, fmt.Sprintf("%d demos waiting over %d days", len(oldDemos), limits.DemoWaitingDays), oldDemos)
	}
	if len(bare) > 0 {
		add(DamperAgeing, fmt.Sprintf("%d grillings open over %d days with no card", len(bare), limits.GrillingDays), bare)
	}
	if forgotten := facts.Stuck.ForgottenHolds; len(forgotten) > 0 {
		add(DamperAgeing, fmt.Sprintf("%d held with all waits closed and only a default hold", len(forgotten)), forgotten)
	}
	for _, rig := range rigs {
		add(DamperWIP, fmt.Sprintf("%d Tester stories running on %s (limit %d)", len(testers[rig]), rig, limits.TestersPerRig), testers[rig])
	}
	alarm, count, ring := needsYouAlarm(facts.NeedsCounts, facts.Now, limits.NeedsYou)
	report.Counts.NeedsYou = count
	report.Counts.NeedsYouSplit = NeedsYouSplitOf(facts.NeedsCounts, facts.Now)
	if ring {
		report.Alarms = append(report.Alarms, alarm)
	}
	if alarm, ring := proposalsAlarm(facts.Proposals, facts.Now); ring {
		report.Alarms = append(report.Alarms, alarm)
	}
	if alarm, owed, ring := owedAlarm(facts.Receipts, facts.Now); ring {
		report.Counts.OwedReceipts = owed
		report.Alarms = append(report.Alarms, alarm)
	}
	for _, alarm := range facts.SlowMakes {
		report.Alarms = append(report.Alarms, alarm.damper())
	}
	report.Alarms = append(report.Alarms, LaneAlarms(facts.Work, facts.Graph, facts.FeatureFloor, limits.ReadyFixesPerRig)...)
	if len(queue) > limits.ReviewQueue {
		report.Alarms = append(report.Alarms, DamperAlarm{
			Principle: DamperReview,
			Text: fmt.Sprintf("his review queue is %d beads: %d cards, %d demos, %d hands steps (limit %d)",
				len(queue), len(cards), len(demos), len(hands), limits.ReviewQueue),
			Beads: queue, Detail: reviewDetails(facts),
		})
	}
	return report
}

// proposalsAlarm rings for the beads whose proposal has waited over
// DamperProposalWaiting; the ids stand in its text, before the command that
// lists them, so the line reads whole.
func proposalsAlarm(proposals []DamperProposal, now time.Time) (DamperAlarm, bool) {
	var old []string
	for _, p := range proposals {
		if !p.Since.IsZero() && now.Sub(p.Since) > DamperProposalWaiting {
			old = append(old, p.Bead)
		}
	}
	if len(old) == 0 {
		return DamperAlarm{}, false
	}
	named := old
	if len(named) > damperNamed {
		named = named[:damperNamed]
	}
	ids := strings.Join(named, " ")
	if rest := len(old) - len(named); rest > 0 {
		ids += fmt.Sprintf(" +%d", rest)
	}
	return DamperAlarm{
		Principle: DamperProposals,
		Text:      fmt.Sprintf("%d waiting over 2 days: %s (mw verify list)", len(old), ids),
	}, true
}

// TesterHold is why a ready Tester story is held: its rig already runs as many
// Tester stories as testers_per_rig allows (mw-gq6.546).
type TesterHold struct {
	Rig     string
	Running int
	Limit   int
}

// String is the hold as mw dispatch and mw status say it.
func (h TesterHold) String() string {
	return fmt.Sprintf("waiting: %s already runs %d Tester stories (testers_per_rig %d)", h.Rig, h.Running, h.Limit)
}

// testerHold says whether the ready story is a Tester story whose rig has limit
// Tester stories (zero reads the default) in running already, on any host.
func testerHold(running []StoryDetail, ready StoryDetail, limit int) (TesterHold, bool) {
	if !IsTesterStory(ready) {
		return TesterHold{}, false
	}
	limit = DamperLimits{TestersPerRig: limit}.orDefaults().TestersPerRig
	rig := ready.Merged().Rig
	count := 0
	for _, d := range running {
		if d.Story.ID != ready.Story.ID && IsTesterStory(d) && d.Merged().Rig == rig {
			count++
		}
	}
	return TesterHold{Rig: rig, Running: count, Limit: limit}, count >= limit
}

// hasHitlCardLinked reports whether an open bead for the Governor is linked to
// b, in either direction: the card a grilling's question was put on.
func hasHitlCardLinked(b domain.GraphBead, all []domain.GraphBead, byID map[string]domain.GraphBead) bool {
	card := func(other domain.GraphBead) bool {
		return other.IsOpen() && slices.ContainsFunc(other.Labels, func(l string) bool {
			return strings.EqualFold(l, LabelHitl) || strings.HasPrefix(strings.ToLower(l), LabelHitlKindPrefix)
		})
	}
	for _, edge := range b.Edges {
		if other, ok := byID[edge.To]; ok && card(other) {
			return true
		}
	}
	for _, other := range all {
		for _, edge := range other.Edges {
			if edge.To == b.ID && card(other) {
				return true
			}
		}
	}
	return false
}

// liveStories are the stories ready, running and claimed, in that order.
func liveStories(work WorkInHand) []StoryDetail {
	var live []StoryDetail
	live = append(live, work.Ready...)
	live = append(live, work.Running...)
	return append(live, work.OpenClaimed...)
}

// isQueuedDemo is whether d is a demo of his review queue: a workable story
// that is not an epic and is one of his demos (isHisDemo).
func isQueuedDemo(d StoryDetail) bool {
	return !d.IsEpic && workable(d) && isHisDemo(d)
}

// QueuedDemos are the demos of his review queue among the stories ready,
// running and claimed: the one place the open demos are found, which the
// DAMPERS alarms, the sleep pass's needs-you.txt and mw verify match all read.
func QueuedDemos(work WorkInHand) []StoryDetail {
	var demos []StoryDetail
	for _, d := range liveStories(work) {
		if isQueuedDemo(d) {
			demos = append(demos, d)
		}
	}
	return demos
}

// reviewQueue is his review queue as mw stuck --dampers counts it, by bead: the
// cards still open, the live demos and the hands steps unrun, one entry for each
// item; the queue's size is reviewBeads', each bead once. The sleep pass's needs-you.txt reads it through here, so that it and his
// phone count the same things.
func reviewQueue(facts DamperFacts) (cards, demos, hands []string) {
	closed := closedBeads(facts.Graph)
	for _, d := range QueuedDemos(facts.Work) {
		demos = append(demos, d.Story.ID)
	}
	return damperCards(facts.Notes, closed), demos, damperHands(facts.Notes, closed)
}

// closedBeads are the ids of the beads the graph shows closed. A note outlives
// its bead, so the review queue leaves out what it finds there; a bead the graph
// does not hold is not in the set and is counted.
func closedBeads(graph []domain.GraphBead) map[string]bool {
	closed := map[string]bool{}
	for _, b := range graph {
		if strings.EqualFold(b.Status, StatusClosed) {
			closed[b.ID] = true
		}
	}
	return closed
}

// damperCards are the beads, not closed, with a question still marked open, from
// the postern.question.* notes, in key order.
func damperCards(notes map[string]string, closed map[string]bool) []string {
	var beads []string
	for _, key := range sortedKeys(notes) {
		if bead, ok := strings.CutPrefix(key, PosternQuestionKey("")); ok && !closed[bead] && strings.TrimSpace(notes[key]) != "" {
			beads = append(beads, bead)
		}
	}
	return beads
}

// damperHands are the beads, not closed, of the hands steps no run was recorded
// for, one entry for each step, in key order: the steps mw hands list prints.
func damperHands(notes map[string]string, closed map[string]bool) []string {
	var beads []string
	for _, step := range unrunHands(notes, closed) {
		beads = append(beads, step.bead)
	}
	return beads
}

// unrunHand is one hands step with no run recorded, on its bead.
type unrunHand struct{ bead, id string }

// unrunHands are the hands steps, on beads not closed, that no run was recorded
// for and no newer step replaced, in key order.
func unrunHands(notes map[string]string, closed map[string]bool) []unrunHand {
	var steps []unrunHand
	for _, key := range sortedKeys(notes) {
		bead, ok := strings.CutPrefix(key, HandsStepsKey(""))
		if !ok || closed[bead] {
			continue
		}
		if records, err := parseHandsSteps(notes[key]); err != nil || len(records) == 0 {
			continue
		}
		for _, step := range viewHandsSteps(bead, notes) {
			if step.Ran == nil && step.SupersededBy == "" && step.Retired == "" {
				steps = append(steps, unrunHand{bead: bead, id: step.ID})
			}
		}
	}
	return steps
}

// reviewBeads are the beads of his review queue, each once: a bead that is a
// card and a demo, or has two hands steps, is one bead to look at, and it is
// counted once (mw-gq6.2061). The size of the queue is len of this, wherever the
// queue is counted.
func reviewBeads(cards, demos, hands []string) []string {
	return uniqueStrings(append(append(slices.Clone(cards), demos...), hands...))
}

// reviewDetails say, for each bead of the queue that is more than one plain
// item, what of it waits for him, on one line: "card, demo, hands steps h1 h2".
// A bead is named once.
func reviewDetails(facts DamperFacts) map[string]string {
	closed := closedBeads(facts.Graph)
	kinds := map[string][]string{}
	for _, bead := range damperCards(facts.Notes, closed) {
		kinds[bead] = append(kinds[bead], "card")
	}
	for _, d := range QueuedDemos(facts.Work) {
		kinds[d.Story.ID] = append(kinds[d.Story.ID], "demo")
	}
	steps := map[string][]string{}
	var order []string
	for _, step := range unrunHands(facts.Notes, closed) {
		if len(steps[step.bead]) == 0 {
			order = append(order, step.bead)
		}
		steps[step.bead] = append(steps[step.bead], step.id)
	}
	for _, bead := range order {
		word := "hands steps"
		if len(steps[bead]) == 1 {
			word = "hands step"
		}
		kinds[bead] = append(kinds[bead], word+" "+strings.Join(steps[bead], " "))
	}
	details := map[string]string{}
	for bead, parts := range kinds {
		// A bead that is only a card, or only a demo, is its bare id; what is said
		// of one is what makes it count for more than a plain item.
		if len(parts) > 1 || strings.HasPrefix(parts[0], "hands step") {
			details[bead] = strings.Join(parts, ", ")
		}
	}
	return details
}

// DamperSurvey reads the facts the alarms are judged from out of the tracker:
// the one reader mw status and mw doctor share.
type DamperSurvey struct {
	Tracker WorkTracker
	Notes   DamperNotes
	// Graph, when set, is read for the open grillings; nil judges none.
	Graph  BeadGraph
	Limits DamperLimits
	// Stuck, when set, finds the held roots live beads wait behind; nil finds
	// none. A stuck check that cannot be read costs the section only its stuck
	// line.
	Stuck StuckFinder
	// GiveWayStale is giveway_stale, for the hosts' give-way notes read with the
	// rest (mw-2891blf.3); zero reads DefaultGiveWayStale.
	GiveWayStale time.Duration
	// NeedsCounts, when set, reads the counts file the view writes beside
	// itself; nil reads none, and the needs-you alarm is silent.
	NeedsCounts NeedsCountsReader
	// Proposals, when set, reads the beads mw verify match left a proposal on; nil
	// reads none, and the proposals alarm is silent.
	Proposals VerifyBeads
	// Cloud, when set, is the cloud's book, read for the boxes whose make has run
	// past CloudPlan.MakeSlowLimit; nil reads none, and the cloud make alarm is
	// silent.
	Cloud     CloudBook
	CloudPlan CloudPlan
	// FeatureFloor is each rig's feature_floor from its file (FeatureFloors); nil
	// judges no floor.
	FeatureFloor map[string]int
	// Now is the clock DamperCounts judges the alarms at; nil reads the host's.
	Now func() time.Time
}

// NeedsCountsReader reads the bytes of the view's counts file, nil with no
// error when there is none.
type NeedsCountsReader interface {
	ReadNeedsCounts(ctx context.Context) ([]byte, error)
}

// Dampers reads the alarms from work already read.
func (s DamperSurvey) Dampers(ctx context.Context, work WorkInHand, now time.Time) (DampersReport, error) {
	facts := DamperFacts{Now: now, Work: work, Notes: map[string]string{}, FeatureFloor: s.FeatureFloor}
	if s.Notes != nil {
		for _, prefix := range []string{PosternQuestionKey(""), HandsStepsKey(""), LoopSittingKey, PosternReceiptPrefix} {
			kept, err := s.Notes.NotesWithPrefix(ctx, prefix)
			if err != nil {
				return DampersReport{}, fmt.Errorf("reading the notes under %s: %w", prefix, err)
			}
			for key, value := range kept {
				facts.Notes[key] = value
			}
		}
		facts.LoopSitting = ParseLoopSitting(facts.Notes[LoopSittingKey])
		delete(facts.Notes, LoopSittingKey)
		facts.Receipts = receiptsOf(facts.Notes)
	}
	starved, err := s.readStarved(ctx, now)
	if err != nil {
		return DampersReport{}, err
	}
	facts.Starved = starved
	if s.Graph != nil {
		graph, err := s.Graph.BeadGraph(ctx)
		if err != nil {
			return DampersReport{}, fmt.Errorf("reading the grillings: %w", err)
		}
		facts.Graph = graph
	}
	if s.Stuck != nil {
		if stuck, err := s.Stuck.Find(ctx); err == nil {
			facts.Stuck = stuck
		}
	}
	if s.NeedsCounts != nil {
		// A file that cannot be read is a gauge missing, not a fault in the others.
		if raw, err := s.NeedsCounts.ReadNeedsCounts(ctx); err == nil {
			facts.NeedsCounts = raw
		}
	}
	if s.Proposals != nil {
		// Comments that cannot be read are a gauge missing, not a fault in the others.
		if proposals, err := ReadProposals(ctx, s.Proposals, now); err == nil {
			facts.Proposals = proposals
		}
	}
	facts.SlowMakes = s.slowMakes(ctx, now)
	return ReadDampers(facts, s.Limits), nil
}

// slowMakes are the boxes of the cloud's book made for longer than the plan's
// limit; none when there is no book or it cannot be read, a gauge missing and
// not a fault in the others.
func (s DamperSurvey) slowMakes(ctx context.Context, now time.Time) []CloudMakeAlarm {
	if s.Cloud == nil {
		return nil
	}
	state, err := s.Cloud.Read(ctx)
	if err != nil {
		return nil
	}
	return state.MakeAlarms(s.CloudPlan, now)
}

// CloudMakeLines are the cloud make alarms of the book alone, one line for each
// slow make, for a surface that counts something else from the survey and
// would otherwise not say them. It reads no bead.
func (s DamperSurvey) CloudMakeLines(ctx context.Context, now time.Time) []string {
	var lines []string
	for _, alarm := range s.slowMakes(ctx, now) {
		lines = append(lines, alarm.damper().Line())
	}
	return lines
}

// cloudMakeLines are the lines of the cloud make alarms among a report's alarms.
func cloudMakeLines(alarms []DamperAlarm) []string {
	var lines []string
	for _, a := range alarms {
		if a.Principle == DamperCloudMake {
			lines = append(lines, a.Line())
		}
	}
	return lines
}

// ReadProposals reads the standing proposals of the open demos and of the
// landings of the last 14 days, the beads mw verify list looks at.
func ReadProposals(ctx context.Context, beads VerifyBeads, now time.Time) ([]DamperProposal, error) {
	work, err := beads.WorkInHand(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the open demos: %w", err)
	}
	closed, err := beads.ClosedStories(ctx, now.Add(-verifyListLookback))
	if err != nil {
		return nil, fmt.Errorf("reading the landed stories: %w", err)
	}
	var ids []string
	for _, d := range QueuedDemos(work) {
		ids = append(ids, d.Story.ID)
	}
	for _, c := range closed {
		if c.landed() {
			ids = append(ids, c.ID)
		}
	}
	comments, err := proposalComments(ctx, beads, uniqueStrings(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the comments of the beads: %w", err)
	}
	return ProposalsOf(comments), nil
}

// ProposalCommentReader is what a VerifyBeads may also be: it reads, of each
// bead, only the comments that open PROPOSED, VERIFIED, UNVERIFIED or REJECTED,
// the ones ProposalsOf reads, a tenth of the comments there are. A bead with
// none of them may be left out of the answer.
type ProposalCommentReader interface {
	StoriesProposalComments(ctx context.Context, ids []string) (map[string][]Comment, error)
}

// proposalComments are the comments ProposalsOf reads of the beads: only those
// that open a verify word when the tracker can read them alone, every comment
// when it cannot. The doctor's dampers line read every comment of every story
// landed in 14 days, 1,563 beads and 3 to 5 s at load (mw-gq6.1323).
func proposalComments(ctx context.Context, beads VerifyBeads, ids []string) (map[string][]Comment, error) {
	if narrow, ok := beads.(ProposalCommentReader); ok {
		return narrow.StoriesProposalComments(ctx, ids)
	}
	return beads.StoriesComments(ctx, ids)
}

// DamperCounts reads the work itself and then the alarms, for mw doctor.
func (s DamperSurvey) DamperCounts(ctx context.Context) (DampersReport, error) {
	work, err := s.Tracker.WorkInHand(ctx)
	if err != nil {
		return DampersReport{}, fmt.Errorf("reading what is in hand: %w", err)
	}
	return s.Dampers(ctx, work, s.now())
}

func (s DamperSurvey) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	//mw:realclock the survey's default clock, when no Now is injected: the alarms are judged at the host's time
	return time.Now()
}

// Inversion is a bead waited on by a bead of higher priority: it goes later in
// the dispatch order than what it holds up.
type Inversion struct {
	ID string
	// Priority is the bead's own, 0 being the most urgent.
	Priority int
	// Raise is the highest priority among the live beads that wait on it,
	// directly or through live beads: the priority it would be raised to.
	Raise int
	// WaitedOnBy is the highest-priority live bead that waits on it, directly
	// or through live beads (the lowest id among equals).
	WaitedOnBy string
	// WaiterPriority is that bead's priority.
	WaiterPriority int
	// His is whether the bead carries the his-priority label: it is named, no
	// raise is proposed, and the Mayor questions it only on a card.
	His bool
}

// Text is the inversion as a line says it: 'mw-a.2 P2→P1', or 'mw-a.3 P3
// (his)' for a bead of his.
func (i Inversion) Text() string {
	if i.His {
		return fmt.Sprintf("%s P%d (his)", i.ID, i.Priority)
	}
	return fmt.Sprintf("%s P%d→P%d", i.ID, i.Priority, i.Raise)
}

// Line is the inversion as mw stuck --inversions prints it: Text, then the
// bead that waits on it, 'mw-a.2 P2→P1 waited on by mw-a.1 (P1)'.
func (i Inversion) Line() string {
	return fmt.Sprintf("%s waited on by %s (P%d)", i.Text(), i.WaitedOnBy, i.WaiterPriority)
}

// InversionLister lists every priority inversion for mw stuck --inversions:
// the whole list that the DAMPERS line cuts at inversionsNamed. It reads the
// beads and writes nothing.
type InversionLister struct {
	Graph BeadGraph
}

// List is one line for each inversion in id order, or a single line saying
// there is none.
func (l InversionLister) List(ctx context.Context) (string, error) {
	beads, err := l.Graph.BeadGraph(ctx)
	if err != nil {
		return "", fmt.Errorf("reading the beads for the inversions: %w", err)
	}
	found := InversionsOf(beads)
	if len(found) == 0 {
		return "no priority inversion\n", nil
	}
	var out strings.Builder
	for _, one := range found {
		out.WriteString(one.Line() + "\n")
	}
	return out.String(), nil
}

// inversionsNamed is how many inversions the DAMPERS line names before it
// counts the rest; the sleep pass's list names them all.
const inversionsNamed = 8

// InversionSummary is the inversions on one line for the DAMPERS section: the
// count, then the first inversionsNamed.
func InversionSummary(found []Inversion) string {
	named := found
	if len(named) > inversionsNamed {
		named = named[:inversionsNamed]
	}
	texts := make([]string, len(named))
	for n, one := range named {
		texts[n] = one.Text()
	}
	line := fmt.Sprintf("%d %s below what waits on %s: %s", len(found), plural(len(found), "bead", "beads"), plural(len(found), "it", "them"), strings.Join(texts, ", "))
	if rest := len(found) - len(named); rest > 0 {
		line += fmt.Sprintf(" +%d (all: mw stuck --inversions)", rest)
	}
	return line
}

// InversionsOf finds each open or held bead (not an epic) whose priority is
// below the highest priority among the live beads waiting on it, in id order.
// The beads that wait are found by mw stuck's walk (liveBehind): through live
// beads only, so a held bead in the middle of a chain cuts it. It reads nothing
// and proposes only: no priority is changed.
func InversionsOf(beads []domain.GraphBead) []Inversion {
	byID := make(map[string]domain.GraphBead, len(beads))
	dependents := map[string][]string{}
	for _, b := range beads {
		byID[b.ID] = b
		for _, blocker := range blockedOn(b) {
			dependents[blocker] = append(dependents[blocker], b.ID)
		}
	}
	var found []Inversion
	for _, b := range beads {
		open, held := strings.EqualFold(b.Status, StatusOpen), strings.EqualFold(b.Status, StatusHeld)
		if b.Type == "epic" || IsPouredID(b.ID) || !(open || held) || len(dependents[b.ID]) == 0 {
			continue
		}
		raise, waiter := b.Priority, ""
		for _, waiting := range liveBehind(byID, dependents, b.ID) {
			if byID[waiting].Priority < raise {
				raise, waiter = byID[waiting].Priority, waiting
			}
		}
		if raise < b.Priority {
			found = append(found, Inversion{ID: b.ID, Priority: b.Priority, Raise: raise, WaitedOnBy: waiter, WaiterPriority: raise, His: HasHisPriorityLabel(b.Labels)})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].ID < found[b].ID })
	return found
}
