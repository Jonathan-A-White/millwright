package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// ChangeDays is how far back the report looks for factory changes,
// ChangeWindowDays how many days a snapshot of the key metrics and mw report
// --since a landing take in, and ChangeVerdictDays how many days before and
// after a landing a change is judged on: it is too soon to judge until that
// many days after it are over.
const (
	ChangeDays        = 30
	ChangeWindowDays  = 7
	ChangeVerdictDays = 14
)

// ChangeBand is how far a metric may move the wrong way, as a share of the days
// before, and not be called WORSE (PROVISIONAL, the Governor to confirm).
const ChangeBand = 0.10

// ChangeRateFloor is how many percentage points a rate (a share, in percent)
// must move, as well as the ChangeBand, to be called WORSE: on a rate near 10%
// one point is already past the relative band, and is load, not a change.
const ChangeRateFloor = 2.0

// rateMetrics are the metrics that are a share in percent, which the
// ChangeRateFloor holds too.
var rateMetrics = map[string]bool{"refusals": true}

// The verdicts of a factory change: KEPT when its metric moved the way its
// story expected or held inside the ChangeBand, WORSE when it went the other way
// past it, NONE when the story expected to move none. ChangeLevel is how mw
// report --since a landing says a measure held.
const (
	ChangeKept      = "KEPT"
	ChangeWorse     = "WORSE"
	ChangeSwing     = "SWING"
	ChangeNone      = "NONE"
	ChangeLevel     = "level"
	ChangeTooSoon   = "too soon"
	ChangeNoData    = "no data"
	ChangeNoExpect  = "no Expect"
	ChangeBadExpect = "unreadable Expect"
)

// SwingDays is how near, in days, the landing days of changes that would each
// read WORSE on one Expect must be for them to read SWING instead: a change
// is judged on the whole factory's 14 days either side of its landing day, so
// changes that land within these days of each other inherit one before and
// after, and are one swing of the factory, not each a change that went wrong.
const SwingDays = 3

// SwingMinOthers is how many other would-be-WORSE changes of one Expect, landed
// within SwingDays of a change, make it a SWING.
const SwingMinOthers = 2

// MailFactoryChange starts the subject of the mail that tells the Mayor a factory
// change made things worse.
const MailFactoryChange = "Worse"

// changeMetric reads one metric of the health report from the entries of a
// stretch of days: its value, and whether those days had anything to measure
// it with.
type changeMetric struct {
	value  func([]reportEntry) (float64, bool)
	format func(float64) string
}

// snapshotMetric is a metric that is a count at a moment (his review queue, the
// demos waiting) and not a sum over days: it is read from the daily snapshots,
// and compared as the mean of those kept in each stretch of days (mw-gq6.677).
type snapshotMetric struct {
	of     func(MetricSnapshot) *float64
	format func(float64) string
}

var snapshotMetrics = map[string]snapshotMetric{
	"review queue":  {func(s MetricSnapshot) *float64 { return s.ReviewQueue }, oneDecimal},
	"demos waiting": {func(s MetricSnapshot) *float64 { return s.DemosWaiting }, oneDecimal},
}

// formatOf is how a metric's figure reads.
func formatOf(metric string) func(float64) string {
	if m, ok := snapshotMetrics[metric]; ok {
		return m.format
	}
	return changeMetrics[metric].format
}

var changeMetrics = map[string]changeMetric{
	"refusals": {func(es []reportEntry) (float64, bool) {
		q := sumQuality(es)
		return q.RefusalRate, q.Landed+q.Refused > 0
	}, func(v float64) string { return fmt.Sprintf("%.0f%%", v) }},
	"attempts/landing": {func(es []reportEntry) (float64, bool) {
		q := sumQuality(es)
		return q.AttemptsPerLanding, q.Landed > 0
	}, func(v float64) string { return fmt.Sprintf("%.2f", v) }},
	"bugs/landing": {func(es []reportEntry) (float64, bool) {
		q := sumQuality(es)
		return q.BugsPerLanding, q.Landed > 0
	}, func(v float64) string { return fmt.Sprintf("%.2f", v) }},
	// escaped bugs counts the bugs filed in the days that a landing let through,
	// over days in which anything landed, was refused or was filed.
	"escaped bugs": {func(es []reportEntry) (float64, bool) {
		q := sumQuality(es)
		return float64(q.EscapedBugs), !q.Empty()
	}, func(v float64) string { return fmt.Sprintf("%.0f", v) }},
	"dispatch-to-landing": {func(es []reportEntry) (float64, bool) {
		s := sumSpeed(es)
		return s.DispatchToLandingS, s.Measured > 0
	}, func(v float64) string { return gateClock(seconds(v)) }},
	"tokens/landing": {func(es []reportEntry) (float64, bool) {
		f := sumFuel(es)
		return f.TokensPerLanding, f.WithTokens > 0
	}, func(v float64) string { return Thousands(int(v)) }},
	"$/landing": {func(es []reportEntry) (float64, bool) {
		f := sumFuel(es)
		return f.USDPerLanding, f.WithCost > 0
	}, func(v float64) string { return fmt.Sprintf("$%.2f", v) }},
}

func oneDecimal(v float64) string { return fmt.Sprintf("%.1f", v) }

// snapshotMean is the mean of the metric over the snapshots of the days from up
// to, not including, to, and whether any of them had it.
func snapshotMean(metric snapshotMetric, kept []MetricSnapshot, from, to time.Time) (float64, bool) {
	sum, n := 0.0, 0
	for _, s := range kept {
		day, err := time.Parse(LedgerDate, s.Day)
		if err != nil || day.Before(from) || !day.Before(to) {
			continue
		}
		if v := metric.of(s); v != nil {
			sum += *v
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// FactoryChange is one millwright landing of the last ChangeDays days: what its
// story expected, and how that metric stood in the ChangeVerdictDays days before
// the landing day and in the same number after it, factory-wide. The landing's
// own day is in neither. Before and After are nil where there was nothing to
// compare.
type FactoryChange struct {
	Story   string        `json:"story"`
	Title   string        `json:"title"`
	Landed  string        `json:"landed"`
	Expect  domain.Expect `json:"expect"`
	Problem string        `json:"problem,omitempty"`
	Before  *float64      `json:"before,omitempty"`
	After   *float64      `json:"after,omitempty"`
	Verdict string        `json:"verdict"`
	// AfterEnds is the last day the ChangeVerdictDays after the landing take in.
	AfterEnds string `json:"after_ends"`
	// EscapedBugs are the bugs that escaped the landing so far, EscapedIDs
	// their stories; EscapedTooSoon says the EscapeDays after it, which end
	// EscapedEnds, are not over yet.
	EscapedBugs    int      `json:"escaped_bugs"`
	EscapedIDs     []string `json:"escaped_ids,omitempty"`
	EscapedTooSoon bool     `json:"escaped_too_soon,omitempty"`
	EscapedEnds    string   `json:"escaped_ends"`
}

// judgeChange says whether a metric moved the way a story expected or held
// inside the ChangeBand of the days before, KEPT, or went the other way past it,
// WORSE. A rate holds, too, inside ChangeRateFloor points.
func judgeChange(e domain.Expect, before, after float64) string {
	moved := math.Abs(after - before)
	held := moved <= ChangeBand*math.Abs(before)+1e-9 || (rateMetrics[e.Metric] && moved <= ChangeRateFloor+1e-9)
	if held || (after > before) == (e.Direction == "up") {
		return ChangeKept
	}
	return ChangeWorse
}

// factoryChanges finds the millwright landings among entries, and measures
// each, with the bugs that escaped it by escaped; kept are the daily snapshots a
// metric that is a count at a moment is read from.
func factoryChanges(all []reportEntry, kept []MetricSnapshot, stories map[string]StoryDetail, escaped map[string][]string, now time.Time) []FactoryChange {
	today := reportDay(now)
	first := map[string]reportEntry{}
	for _, e := range all {
		if !e.landed || e.bug || e.id == "" || e.rig != FactoryRig || e.at.Before(today.AddDate(0, 0, -ChangeDays)) {
			continue
		}
		if was, seen := first[e.id]; !seen || e.at.Before(was.at) {
			first[e.id] = e
		}
	}
	var changes []FactoryChange
	for id, landing := range first {
		d, known := stories[id]
		change := FactoryChange{Story: id, Title: id, Landed: landing.at.Format(LedgerDate),
			AfterEnds:   landing.at.AddDate(0, 0, ChangeVerdictDays).Format(LedgerDate),
			EscapedBugs: len(escaped[id]), EscapedIDs: escaped[id],
			EscapedTooSoon: !escapeOver(landing.at, today), EscapedEnds: landing.at.AddDate(0, 0, EscapeDays).Format(LedgerDate)}
		if known && strings.TrimSpace(d.Story.Title) != "" {
			change.Title = strings.Join(strings.Fields(d.Story.Title), " ")
		}
		expect, err := domain.ParseExpect(d.Acceptance)
		switch {
		case errors.Is(err, domain.ErrNoExpect):
			change.Verdict = ChangeNoExpect
		case err != nil:
			change.Verdict, change.Problem = ChangeBadExpect, err.Error()
		case !today.After(landing.at.AddDate(0, 0, ChangeVerdictDays)):
			change.Expect, change.Verdict = expect, ChangeTooSoon
		case expect.Metric == domain.ExpectNone:
			change.Expect, change.Verdict = expect, ChangeNone
		default:
			change.Expect = expect
			change.measure(all, kept, landing.at)
		}
		changes = append(changes, change)
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Landed != changes[j].Landed {
			return changes[i].Landed < changes[j].Landed
		}
		return changes[i].Story < changes[j].Story
	})
	MarkSwings(changes)
	return changes
}

// MarkSwings reads a change that would be WORSE as SWING when at least
// SwingMinOthers other would-be-WORSE changes with its Expect (metric and
// direction) landed within SwingDays of its landing day. The counting is done
// before any change is marked, so one marked does not count for another.
func MarkSwings(changes []FactoryChange) {
	var swing []int
	for i, c := range changes {
		if c.Verdict != ChangeWorse {
			continue
		}
		others := 0
		for j, o := range changes {
			if j != i && o.Verdict == ChangeWorse && o.Expect.String() == c.Expect.String() && landedWithin(c.Landed, o.Landed, SwingDays) {
				others++
			}
		}
		if others >= SwingMinOthers {
			swing = append(swing, i)
		}
	}
	for _, i := range swing {
		changes[i].Verdict = ChangeSwing
	}
}

// landedWithin says two landing days (LedgerDate) are at most days apart.
func landedWithin(a, b string, days int) bool {
	x, err1 := time.Parse(LedgerDate, a)
	y, err2 := time.Parse(LedgerDate, b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	return math.Abs(x.Sub(y).Hours()) <= float64(days)*24+1e-9
}

// ChangeSwingGroup is one swing of the whole factory: changes that would each read
// WORSE on one Expect and landed within SwingDays of one another, in the order
// of their landing.
type ChangeSwingGroup struct {
	Expect  domain.Expect   `json:"expect"`
	Changes []FactoryChange `json:"changes"`
}

// Swings groups the changes that read SWING into the swings they are: one
// Expect, each landing within SwingDays of the one before it. Changes of any
// other verdict are left out.
func Swings(changes []FactoryChange) []ChangeSwingGroup {
	var groups []ChangeSwingGroup
	for _, c := range changes {
		if c.Verdict != ChangeSwing {
			continue
		}
		placed := false
		for i := range groups {
			g := &groups[i]
			if g.Expect.String() == c.Expect.String() && landedWithin(g.Changes[len(g.Changes)-1].Landed, c.Landed, SwingDays) {
				g.Changes = append(g.Changes, c)
				placed = true
				break
			}
		}
		if !placed {
			groups = append(groups, ChangeSwingGroup{Expect: c.Expect, Changes: []FactoryChange{c}})
		}
	}
	return groups
}

// earliest and latest are the first and last change of the swing to land.
func (s ChangeSwingGroup) earliest() FactoryChange { return s.Changes[0] }
func (s ChangeSwingGroup) latest() FactoryChange   { return s.Changes[len(s.Changes)-1] }

// Metric is the metric the swing's changes expected to move.
func (s ChangeSwingGroup) Metric() string { return s.Expect.Metric }

// IDs are the stories of the swing.
func (s ChangeSwingGroup) IDs() []string {
	var ids []string
	for _, c := range s.Changes {
		ids = append(ids, c.Story)
	}
	return ids
}

// Days are the distinct days the swing's changes landed, in order.
func (s ChangeSwingGroup) Days() []string {
	var days []string
	for _, c := range s.Changes {
		if len(days) == 0 || days[len(days)-1] != c.Landed {
			days = append(days, c.Landed)
		}
	}
	return days
}

// moved is how the metric read before and after a change of the swing, "1h18m → 2h26m".
func (s ChangeSwingGroup) moved(c FactoryChange) string {
	if c.Before == nil || c.After == nil {
		return "no data"
	}
	format := formatOf(s.Expect.Metric)
	return format(*c.Before) + " → " + format(*c.After)
}

// SwingNotJudged is what a swing says of itself wherever it is printed.
const SwingNotJudged = "one swing of the whole factory, not judged change by change"

// Words is the swing said once in full, for FACTORY CHANGES: the metric, its
// before and after at the earliest and the latest change, how many changes and
// the days they landed.
func (s ChangeSwingGroup) Words() string {
	return fmt.Sprintf("SWING %s: %s at the earliest change, %s at the latest; %d changes landed %s: %s",
		s.Expect.Metric, s.moved(s.earliest()), s.moved(s.latest()), len(s.Changes), strings.Join(s.Days(), ", "), SwingNotJudged)
}

// Brief is the swing in one line, for the loop brief and the digest.
func (s ChangeSwingGroup) Brief() string {
	return fmt.Sprintf("SWING %s %s after %s: %d changes share it (%s), %s",
		s.Expect.Metric, s.moved(s.earliest()), s.earliest().Landed, len(s.Changes), strings.Join(s.IDs(), ", "), SwingNotJudged)
}

// CheapWin is the swing's one question: what moved the metric, asked once, and
// no fix story asked of any change of it.
func (s ChangeSwingGroup) cheapWin() string {
	e := s.earliest()
	before, after := "no data", "no data"
	if e.Before != nil && e.After != nil {
		format := formatOf(s.Expect.Metric)
		before, after = format(*e.Before), format(*e.After)
	}
	return fmt.Sprintf("%s went %s -> %s in the days after %s: find the cause; %d changes share it: %s",
		s.Expect.Metric, before, after, e.Landed, len(s.Changes), strings.Join(s.IDs(), " "))
}

// measure sets the verdict of a change whose story named a metric, once the
// ChangeVerdictDays after the landing day are over.
func (c *FactoryChange) measure(all []reportEntry, kept []MetricSnapshot, landed time.Time) {
	beforeFrom, beforeTo := landed.AddDate(0, 0, -ChangeVerdictDays), landed
	afterFrom, afterTo := landed.AddDate(0, 0, 1), landed.AddDate(0, 0, ChangeVerdictDays+1)
	var before, after float64
	var haveBefore, haveAfter bool
	if metric, ok := snapshotMetrics[c.Expect.Metric]; ok {
		before, haveBefore = snapshotMean(metric, kept, beforeFrom, beforeTo)
		after, haveAfter = snapshotMean(metric, kept, afterFrom, afterTo)
	} else {
		metric := changeMetrics[c.Expect.Metric]
		before, haveBefore = metric.value(entriesBetween(all, beforeFrom, beforeTo))
		after, haveAfter = metric.value(entriesBetween(all, afterFrom, afterTo))
	}
	if !haveBefore || !haveAfter {
		c.Verdict = ChangeNoData
		return
	}
	c.Before, c.After = &before, &after
	c.Verdict = judgeChange(c.Expect, before, after)
}

// entriesBetween are the entries of the days from up to, not including, to.
func entriesBetween(all []reportEntry, from, to time.Time) []reportEntry {
	var in []reportEntry
	for _, e := range all {
		if !e.at.Before(from) && e.at.Before(to) {
			in = append(in, e)
		}
	}
	return in
}

// writeChanges prints FACTORY CHANGES: each change with its Expect, how the
// metric moved and its verdict, in at most ReportWidth columns.
func writeChanges(b *strings.Builder, changes []FactoryChange) {
	fmt.Fprintf(b, "\nFACTORY CHANGES (millwright landings, %d days)\n", ChangeDays)
	fmt.Fprintf(b, "  %d days before vs %d after; WORSE past a %.0f%% band\n", ChangeVerdictDays, ChangeVerdictDays, ChangeBand*100)
	fmt.Fprintf(b, "  and, for a rate, past %.0f points\n", ChangeRateFloor)
	if len(changes) == 0 {
		b.WriteString("  none landed\n")
		return
	}
	unnamed, unnamedEscaped := 0, 0
	for _, c := range changes {
		if c.Verdict == ChangeNoExpect {
			unnamed++
			unnamedEscaped += c.EscapedBugs
			continue
		}
		fmt.Fprintf(b, "%s\n", fitLine(fmt.Sprintf("%s (%s)", c.Title, c.Story), ReportWidth))
		switch c.Verdict {
		case ChangeBadExpect:
			fmt.Fprintf(b, "  landed %s, Expect: not readable\n", c.Landed)
		case ChangeNone:
			fmt.Fprintf(b, "  landed %s, Expect: none\n  %s: no metric to judge\n", c.Landed, ChangeNone)
		case ChangeTooSoon:
			fmt.Fprintf(b, "  landed %s, Expect: %s\n  too soon: the %d days after end %s\n", c.Landed, c.Expect, ChangeVerdictDays, c.AfterEnds)
		case ChangeNoData:
			fmt.Fprintf(b, "  landed %s, Expect: %s\n  no data in the %d days before or after\n", c.Landed, c.Expect, ChangeVerdictDays)
		default:
			fmt.Fprintf(b, "  landed %s, Expect: %s\n", c.Landed, c.Expect)
			format := formatOf(c.Expect.Metric)
			moved := ""
			if *c.Before != 0 {
				moved = fmt.Sprintf(" (%+.0f%%)", 100*fraction(*c.After-*c.Before, *c.Before))
			}
			fmt.Fprintf(b, "  %s\n", fitLine(fmt.Sprintf("%s → %s%s: %s", format(*c.Before), format(*c.After), moved, c.Verdict), ReportWidth-2))
		}
		if c.EscapedTooSoon {
			fmt.Fprintf(b, "  escaped bugs %d so far, too soon: %d days end %s\n", c.EscapedBugs, EscapeDays, c.EscapedEnds)
		} else {
			fmt.Fprintf(b, "  escaped bugs %d in the %d days after\n", c.EscapedBugs, EscapeDays)
		}
	}
	for _, swing := range Swings(changes) {
		for _, line := range wrapWords(swing.Words(), ReportWidth-2) {
			fmt.Fprintf(b, "  %s\n", line)
		}
	}
	if unnamed > 0 {
		fmt.Fprintf(b, "  %d landed with no Expect named (--json lists them)\n", unnamed)
		fmt.Fprintf(b, "  escaped bugs of those %d\n", unnamedEscaped)
	}
}

// unfixed are the changes of worse that no story of stories names as its fix,
// by a line "Fixes: <id>" in its description or acceptance (read by
// domain.LinesBeginning). A story does not fix itself.
func unfixed(worse []FactoryChange, stories []StoryDetail) []FactoryChange {
	fixed := map[string]bool{}
	for _, d := range stories {
		for _, line := range domain.LinesBeginning(d.Description+"\n"+d.Acceptance, "Fixes") {
			for _, id := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
				if id = strings.TrimRight(id, ".;:"); id != d.Story.ID {
					fixed[id] = true
				}
			}
		}
	}
	var out []FactoryChange
	for _, c := range worse {
		if !fixed[c.Story] {
			out = append(out, c)
		}
	}
	return out
}

// unfixedSwings are the swings none of whose changes a story of stories names as
// its fix: a swing with one of its changes fixed has had its question taken up.
func unfixedSwings(swings []ChangeSwingGroup, stories []StoryDetail) []ChangeSwingGroup {
	var out []ChangeSwingGroup
	for _, s := range swings {
		if len(unfixed(s.Changes, stories)) == len(s.Changes) {
			out = append(out, s)
		}
	}
	return out
}

// worse are the changes that made things worse.
func worse(changes []FactoryChange) []FactoryChange {
	var out []FactoryChange
	for _, c := range changes {
		if c.Verdict == ChangeWorse {
			out = append(out, c)
		}
	}
	return out
}

// ChangeWorseKey is the key a WORSE change's telling of the Mayor is noted under.
func ChangeWorseKey(story string) string { return "factory-change-worse." + story }

// MetricSnapshot is the factory's key metrics over the week to a day, as mw
// report send keeps them once a day: a past week is compared with another by
// reading two of them. A metric with nothing to measure it is left out.
type MetricSnapshot struct {
	// Day is the UTC day the snapshot was taken, and the week is the seven days
	// before it and itself.
	Day                string   `json:"day"`
	Landed             int      `json:"landed"`
	Refused            int      `json:"refused"`
	RefusalRate        float64  `json:"refusals"`
	AttemptsPerLanding *float64 `json:"attempts_per_landing,omitempty"`
	BugsPerLanding     *float64 `json:"bugs_per_landing,omitempty"`
	EscapedBugs        *float64 `json:"escaped_bugs,omitempty"`
	// SweepFinds are the bugs of the week that name a landing but are a
	// Builder's find (IsSweepFind); EscapedBugs + SweepFinds is the count
	// before they were split off.
	SweepFinds         *float64 `json:"sweep_finds,omitempty"`
	DispatchToLandingS *float64 `json:"dispatch_to_landing_s,omitempty"`
	TokensPerLanding   *float64 `json:"tokens_per_landing,omitempty"`
	USDPerLanding      *float64 `json:"usd_per_landing,omitempty"`
	// ReviewQueue and DemosWaiting are his time as mw status DAMPERS counts it on
	// the day (not over the week): the open cards, open demos and unrun hands
	// steps, and the demos waiting DemoWaitingDays or more. Left out when the
	// report was not given the means to count them.
	ReviewQueue  *float64 `json:"review_queue,omitempty"`
	DemosWaiting *float64 `json:"demos_waiting,omitempty"`
	// SeatUSD is what each seat's sessions cost over the week (the Mayor, the
	// Deputy and the rest, by seat) and USDPerLandingAll the stories' $/landing
	// with the seats' added. Both are left out off the home, where the seats'
	// transcripts are not, and a row without them still parses.
	SeatUSD          map[string]float64 `json:"seat_usd,omitempty"`
	USDPerLandingAll *float64           `json:"usd_per_landing_all,omitempty"`
}

// takeSnapshot is the key metrics of the whole factory over the week to today.
func (r FactoryReport) takeSnapshot(all []reportEntry, review *ReviewTime, seats SeatFuel, sessions []SeatSession, now time.Time) MetricSnapshot {
	today := reportDay(now)
	week := entriesBetween(all, today.AddDate(0, 0, -ChangeWindowDays+1), today.AddDate(0, 0, 1))
	q := sumQuality(week)
	s := MetricSnapshot{Day: today.Format(LedgerDate), Landed: q.Landed, Refused: q.Refused, RefusalRate: q.RefusalRate}
	set := func(into **float64, name string) {
		if v, ok := changeMetrics[name].value(week); ok {
			*into = &v
		}
	}
	set(&s.AttemptsPerLanding, "attempts/landing")
	set(&s.BugsPerLanding, "bugs/landing")
	set(&s.EscapedBugs, "escaped bugs")
	if !q.Empty() {
		sweeps := float64(q.SweepFinds)
		s.SweepFinds = &sweeps
	}
	set(&s.DispatchToLandingS, "dispatch-to-landing")
	set(&s.TokensPerLanding, "tokens/landing")
	set(&s.USDPerLanding, "$/landing")
	if review != nil {
		queue, demos := float64(review.Queue), float64(review.DemosWaiting)
		s.ReviewQueue, s.DemosWaiting = &queue, &demos
	}
	seatSnapshot(&s, sessions, r.Seats, seats.Counted, week, now)
	return s
}

// record writes what a report that was given the means to write does: it tells
// the Mayor, once, of each change that is WORSE (changes of one day and metric in one mail), and keeps the day's snapshot
// of the key metrics if today's is not kept yet. A report with none of the
// means, or one narrowed to a rig or host, writes nothing.
func (r FactoryReport) record(ctx context.Context, result FactoryReportResult, all []reportEntry, sessions []SeatSession, now time.Time) error {
	var problems []string
	if r.Notes != nil && r.Mailbox != nil {
		for _, group := range sameDayWorse(worse(result.Changes)) {
			if err := r.tellMayor(ctx, group, result.Window.Until); err != nil {
				problems = append(problems, err.Error())
			}
		}
		for _, swing := range Swings(result.Changes) {
			if err := r.tellMayorOfSwing(ctx, swing, result.Window.Until); err != nil {
				problems = append(problems, err.Error())
			}
		}
	}
	if r.Snapshots != nil && r.Rig == "" && r.Host == "" {
		kept, err := r.keepSnapshot(ctx, r.takeSnapshot(all, result.Review, result.SeatFuel, sessions, now))
		if err != nil {
			problems = append(problems, err.Error())
		}
		if kept && r.Vault != nil {
			if _, err := commitWritten(ctx, r.Vault, "Keep the key metrics of "+now.UTC().Format(LedgerDate), []string{MetricsFile}); err != nil {
				problems = append(problems, NotCommittedLine([]string{MetricsFile}, err))
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("reporting quality: %s", strings.Join(problems, "; "))
	}
	return nil
}

// sameDayWorse groups the changes of worse that landed the same day expecting
// the same of the same metric: their before and after are the same days of the
// whole factory, so they are one swing and the Mayor is told of it once. The
// groups, and the changes in each, keep their order.
func sameDayWorse(changes []FactoryChange) [][]FactoryChange {
	var groups [][]FactoryChange
	at := map[string]int{}
	for _, c := range changes {
		key := c.Landed + "|" + c.Expect.String()
		if i, ok := at[key]; ok {
			groups[i] = append(groups[i], c)
			continue
		}
		at[key] = len(groups)
		groups = append(groups, []FactoryChange{c})
	}
	return groups
}

// tellMayor mails the Mayor that a group of changes (one, or several that landed
// the same day on the same metric) is WORSE, unless a note says it did, change
// by change. The notes are made first, so a mail that is sent and then not
// remembered is not sent twice; a mail that could not be sent clears them, to be
// tried again.
func (r FactoryReport) tellMayor(ctx context.Context, group []FactoryChange, at time.Time) error {
	var due []FactoryChange
	var noted []string
	clear := func() {
		for _, key := range noted {
			r.Notes.SetNote(ctx, key, "")
		}
	}
	for _, c := range group {
		key := ChangeWorseKey(c.Story)
		told, err := r.Notes.Note(ctx, key)
		if err != nil {
			clear()
			return fmt.Errorf("%s: whether the Mayor was told: %w", c.Story, err)
		}
		if told != "" {
			continue
		}
		if err := r.Notes.SetNote(ctx, key, at.UTC().Format(LedgerDate)); err != nil {
			clear()
			return fmt.Errorf("%s: noting that the Mayor is told: %w", c.Story, err)
		}
		noted = append(noted, key)
		due = append(due, c)
	}
	if len(due) == 0 {
		return nil
	}
	first := due[0]
	format := formatOf(first.Expect.Metric)
	var named, ids []string
	for _, c := range due {
		named = append(named, fmt.Sprintf("%s (%s)", c.Title, c.Story))
		ids = append(ids, c.Story)
	}
	subject := first.Title
	landed := named[0] + " landed"
	if len(due) > 1 {
		subject = fmt.Sprintf("%d changes of %s", len(due), first.Landed)
		landed = "These changes landed:\n- " + strings.Join(named, "\n- ") + "\nThey landed"
	}
	floor := ""
	if rateMetrics[first.Expect.Metric] {
		floor = fmt.Sprintf(" and %.0f points", ChangeRateFloor)
	}
	body := fmt.Sprintf("%s %s expecting %s, and %s went the other way past the %.0f%%%s band: "+
		"%s in the %d days before, %s in the %d days after (the whole factory, %s to %s).\n\n"+
		"Look at it, and either fix it, take it back, or say the measure was noise: mw report shows FACTORY CHANGES.\n",
		landed, first.Landed, first.Expect, first.Expect.Metric, ChangeBand*100, floor,
		format(*first.Before), ChangeVerdictDays, format(*first.After), ChangeVerdictDays,
		first.Landed, first.AfterEnds)
	if len(due) > 1 {
		body = strings.Replace(body, "They landed "+first.Landed+" expecting", "They landed "+first.Landed+", each expecting", 1)
	}
	if _, err := r.Mailbox.Send(ctx, NewMessage{From: MwSeat, To: MayorMailbox,
		Subject: MailFactoryChange + ": " + subject + " made " + first.Expect.Metric + " worse", Body: body}); err != nil {
		clear()
		return fmt.Errorf("%s: the mail to %s could not be sent: %w", strings.Join(ids, ", "), MayorMailbox, err)
	}
	return nil
}

// tellMayorOfSwing mails the Mayor once that a swing of the whole factory moved
// a metric the wrong way, and asks the one question: what moved it. A note
// already made for any change of the swing (by the mail of a change when it read
// WORSE alone, or by an earlier mail of the swing) says the Mayor was told, and
// no mail is sent; the changes with no note are noted so that they are not
// told as changes of their own. The notes are made first, as tellMayor does,
// and a mail that could not be sent clears the ones this call made.
func (r FactoryReport) tellMayorOfSwing(ctx context.Context, swing ChangeSwingGroup, at time.Time) error {
	var noted []string
	clear := func() {
		for _, key := range noted {
			r.Notes.SetNote(ctx, key, "")
		}
	}
	told := false
	var unnoted []FactoryChange
	for _, c := range swing.Changes {
		note, err := r.Notes.Note(ctx, ChangeWorseKey(c.Story))
		if err != nil {
			return fmt.Errorf("%s: whether the Mayor was told: %w", c.Story, err)
		}
		if note != "" {
			told = true
			continue
		}
		unnoted = append(unnoted, c)
	}
	for _, c := range unnoted {
		key := ChangeWorseKey(c.Story)
		if err := r.Notes.SetNote(ctx, key, at.UTC().Format(LedgerDate)); err != nil {
			clear()
			return fmt.Errorf("%s: noting that the Mayor is told: %w", c.Story, err)
		}
		noted = append(noted, key)
	}
	if told || len(unnoted) == 0 {
		return nil
	}
	var named []string
	for _, c := range swing.Changes {
		named = append(named, fmt.Sprintf("%s (%s)", c.Title, c.Story))
	}
	body := fmt.Sprintf("%d changes landed within %d days of each other (%s), each expecting %s, and each would read WORSE: "+
		"%s at the earliest, %s at the latest (the whole factory, %d days before and after each landing day).\n\n"+
		"They share their before and after, so they are one swing, not %d changes that went wrong. "+
		"Ask what moved %s after %s, once: mw report shows FACTORY CHANGES.\n\nThe changes:\n- %s\n",
		len(swing.Changes), SwingDays, strings.Join(swing.Days(), ", "), swing.Expect, swing.moved(swing.earliest()), swing.moved(swing.latest()),
		ChangeVerdictDays, len(swing.Changes), swing.Expect.Metric, swing.earliest().Landed, strings.Join(named, "\n- "))
	if _, err := r.Mailbox.Send(ctx, NewMessage{From: MwSeat, To: MayorMailbox,
		Subject: MailFactoryChange + ": " + swing.Expect.Metric + " swung after " + swing.earliest().Landed + " (" + fmt.Sprint(len(swing.Changes)) + " changes share it)", Body: body}); err != nil {
		clear()
		return fmt.Errorf("%s: the mail to %s could not be sent: %w", strings.Join(swing.IDs(), ", "), MayorMailbox, err)
	}
	return nil
}

// keepSnapshot appends the snapshot, unless one of the same day is already
// kept; appended says it was.
func (r FactoryReport) keepSnapshot(ctx context.Context, s MetricSnapshot) (appended bool, err error) {
	kept, err := r.Snapshots.Snapshots(ctx)
	if err != nil {
		return false, fmt.Errorf("the key metrics kept so far: %w", err)
	}
	for _, was := range kept {
		if was.Day == s.Day {
			return false, nil
		}
	}
	if err := r.Snapshots.Append(ctx, s); err != nil {
		return false, fmt.Errorf("keeping the day's key metrics: %w", err)
	}
	return true, nil
}
