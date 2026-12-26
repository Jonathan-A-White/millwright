package application

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A rig whose batches land on its related-tests line (a short gate, gate_kind
// "related") is checked for its first landings by the whole suite, run once on
// the very commit that landed and after the landing is over (mw-svhwiaj.5): the
// shadow run. It holds nothing: not the landing, its deploy, or the next batch,
// whose gate ends the shadow run's command line and goes first (Suite.Shadow).
// What it found is one line of metrics/factory.jsonl, and everything mw does
// about it (the table after the last, the rig put back on its whole gate) is
// read off those lines alone.
const (
	// ShadowKind marks a line of metrics/factory.jsonl as a shadow run's.
	ShadowKind = "shadow"
	// ShadowToldKind marks one saying the Mayor was mailed what Told names.
	ShadowToldKind = "shadow_told"
	// ShadowClearKind marks one with which the Mayor cleared a rig: its earlier
	// lines are done with, and its next short landings are its first again.
	ShadowClearKind = "shadow_clear"

	// ShadowMissesToHold is how many real misses put a rig back on its whole gate.
	ShadowMissesToHold = 2

	shadowToldHeld  = "held"
	shadowToldTable = "table"
)

// ShadowFinding is one test file that failed in the whole run and not in the
// short gate, which passed: the bug it is written on, and why where that needs
// saying.
type ShadowFinding struct {
	File string `json:"file,omitempty"`
	Test string `json:"test,omitempty"`
	Bug  string `json:"bug,omitempty"`
	Why  string `json:"why,omitempty"`
}

// ShadowRecord is a line of metrics/factory.jsonl about a rig's shadow runs. Kind
// says which: a run's record, a mail told, or a clear.
type ShadowRecord struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Rig  string    `json:"rig"`
	Host string    `json:"host,omitempty"`
	// Batch and Commit are the batch checked and the commit it landed at.
	Batch  int    `json:"batch,omitempty"`
	Commit string `json:"commit,omitempty"`
	// ShortMinutes are the minutes of one run of the batch's short gate, and
	// WholeMinutes those the whole tests ran, no wait counted.
	ShortMinutes float64 `json:"short_minutes,omitempty"`
	WholeMinutes float64 `json:"whole_minutes,omitempty"`
	// Misses failed again alone on a calm host: real faults the short gate let
	// land. FalseAlarms passed alone. Known are real faults that an earlier batch
	// let land or that were open before this one, so not this batch's miss. NotTold
	// failed in the whole run and could not be told either way.
	Misses      []ShadowFinding `json:"misses,omitempty"`
	FalseAlarms []ShadowFinding `json:"false_alarms,omitempty"`
	Known       []ShadowFinding `json:"known,omitempty"`
	NotTold     []ShadowFinding `json:"not_told,omitempty"`
	// NotRun is why the batch was given up with no whole run made of it.
	NotRun string `json:"not_run,omitempty"`
	Log    string `json:"log,omitempty"`
	// Told is what the Mayor was mailed, on a line of ShadowToldKind.
	Told string `json:"told,omitempty"`
}

// ShadowRecords is where the lines of the shadow runs are kept and read back,
// in the file the batches' lines are in. The adapter is infrastructure/vault; the
// fake is apptest.FakeBatchMetrics.
type ShadowRecords interface {
	// Shadows are the lines, as the file holds them; none when there is no file.
	Shadows(ctx context.Context) ([]ShadowRecord, error)
	AppendShadow(ctx context.Context, record ShadowRecord) error
}

// shadowSeries is what the lines say of one rig since it was last cleared.
type shadowSeries struct {
	cleared time.Time
	// records are the runs, oldest first, one for each commit.
	records []ShadowRecord
	told    map[string]bool
}

func shadowSeriesOf(lines []ShadowRecord, rig string) shadowSeries {
	s := shadowSeries{told: map[string]bool{}}
	var own []ShadowRecord
	for _, line := range lines {
		if line.Rig != rig {
			continue
		}
		own = append(own, line)
		if line.Kind == ShadowClearKind && line.At.After(s.cleared) {
			s.cleared = line.At
		}
	}
	// Two hosts' lines merge by union: the file's order is not always the time's.
	slices.SortStableFunc(own, func(a, b ShadowRecord) int { return a.At.Compare(b.At) })
	seen := map[string]bool{}
	for _, line := range own {
		if !s.cleared.IsZero() && !line.At.After(s.cleared) {
			continue
		}
		switch line.Kind {
		case ShadowToldKind:
			s.told[line.Told] = true
		case ShadowKind:
			// A run made twice, on two hosts that had not yet synced, counts once.
			if !seen[line.Commit] {
				seen[line.Commit] = true
				s.records = append(s.records, line)
			}
		}
	}
	return s
}

// misses are the batches with a real miss, and how many misses they hold.
func (s shadowSeries) misses() (batches []string, count int) {
	for _, record := range s.records {
		if len(record.Misses) > 0 {
			batches = append(batches, fmt.Sprint(record.Batch))
			count += len(record.Misses)
		}
	}
	return batches, count
}

func (s shadowSeries) held() bool {
	_, count := s.misses()
	return count >= ShadowMissesToHold
}

func (s shadowSeries) recorded(commit string) bool {
	return slices.ContainsFunc(s.records, func(r ShadowRecord) bool { return r.Commit == commit })
}

// firstShort are the rig's first short landings since it was last cleared, at
// most first of them, oldest first. A line kept before a batch's line named its
// commit is of a landing nobody can check, and is not counted.
func (s shadowSeries) firstShort(batches []BatchMetric, rig string, first int) []BatchMetric {
	var short []BatchMetric
	for _, line := range rigBatches(batches, rig) {
		if line.Outcome == BatchHeld || line.GateKind != gateRelated || line.Commit == "" {
			continue
		}
		if !s.cleared.IsZero() && !line.At.After(s.cleared) {
			continue
		}
		if len(short) < first {
			short = append(short, line)
		}
	}
	return short
}

// ShadowClearCommand is what the Mayor runs to put rig on its short gate again.
func ShadowClearCommand(rig string) string { return "mw suite " + rig + " --shadow-clear" }

// ShortGateOff is a rig whose related-tests line mw no longer runs, since its
// shadow runs found too many faults that line let land.
type ShortGateOff struct {
	Rig     string
	Batches []string
	Misses  int
}

// Line is what mw status prints of it: why, and the command that clears it.
func (o ShortGateOff) Line() string {
	return fmt.Sprintf("%s: whole gate until cleared: %d real misses (%s %s); clear: %s",
		o.Rig, o.Misses, plural(len(o.Batches), "batch", "batches"), strings.Join(o.Batches, ", "), ShadowClearCommand(o.Rig))
}

// ShortGatesOff are the rigs whose lines hold ShadowMissesToHold real misses or
// more since they were last cleared, by name. It reads the lines alone, so every
// host with the vault lands such a rig on its whole gate, whatever its config says.
func ShortGatesOff(lines []ShadowRecord) []ShortGateOff {
	var rigs []string
	for _, line := range lines {
		if line.Rig != "" && !slices.Contains(rigs, line.Rig) {
			rigs = append(rigs, line.Rig)
		}
	}
	slices.Sort(rigs)
	var off []ShortGateOff
	for _, rig := range rigs {
		series := shadowSeriesOf(lines, rig)
		if batches, count := series.misses(); series.held() {
			off = append(off, ShortGateOff{Rig: rig, Batches: batches, Misses: count})
		}
	}
	return off
}

// ShortGateOffHeading begins the line of mw status for each such rig.
const ShortGateOffHeading = "SHORT GATE OFF"

// shortGatesOff reads them for mw status, from where the batches' lines are.
// Lines that cannot be read are no reason to refuse the rest of the report.
func (s Status) shortGatesOff(ctx context.Context) []ShortGateOff {
	records, ok := s.Batches.(ShadowRecords)
	if !ok {
		return nil
	}
	lines, err := records.Shadows(ctx)
	if err != nil {
		return nil
	}
	return ShortGatesOff(lines)
}

// ShadowSuite is one shadow run: mw suite <rig> --shadow <batch>.
type ShadowSuite struct {
	// Suite is the rig's whole suite as this host runs it. Its Filer is not used.
	Suite Suite
	// Parts, when it is set, is the split a shadow run has of its own
	// ([shadow_parts.<rig>], mw-svhwiaj.26): a rig it names parts for runs those in
	// place of Suite.Parts, the gate's, and any other rig runs as Suite would. As
	// with the gate's parts, a split of one part runs the [tests] line whole.
	Parts   SuiteParts
	Records ShadowRecords
	Tracker WorkTracker
	Rules   EpicRules
	Mailbox Mailbox
}

// Run runs the whole tests of rig on the commit batch landed at, files each real
// miss as a held bug, keeps the record and mails the Mayor of the misses. A batch
// already recorded is not run again. A failing test is no error: the comparison
// was made. An error is a run that could not be made, with no record kept, or a
// record that could not be told.
func (s ShadowSuite) Run(ctx context.Context, rig string, batch BatchMetric) (ShadowRecord, error) {
	if batch.Commit == "" {
		return ShadowRecord{}, fmt.Errorf("batch %d of %s names no commit it landed at, so there is nothing to run the whole suite on", batch.Batch, rig)
	}
	if _, record, done, err := s.checkedAlready(ctx, rig, batch); done || err != nil {
		return record, err
	}

	suite := s.Suite
	suite.Filer = nil
	suite.Shadow = &SuiteShadow{Batch: batch.Batch, Commit: batch.Commit}
	if s.Parts != nil && len(s.Parts.Parts(rig)) > 0 {
		suite.Parts = s.Parts
	}
	// Another run of this rig is waited for before the tree is touched, and it may
	// be this batch's own: its record is then the one that stands (mw-svhwiaj.36).
	suite, release, err := suite.ownTree(ctx, rig)
	if err != nil {
		return ShadowRecord{}, fmt.Errorf("the shadow run of batch %d of %s: %w", batch.Batch, rig, err)
	}
	defer release()
	series, record, done, err := s.checkedAlready(ctx, rig, batch)
	if done || err != nil {
		return record, err
	}
	report, err := suite.Run(ctx, rig)
	if err != nil {
		return ShadowRecord{}, fmt.Errorf("the shadow run of batch %d of %s: %w", batch.Batch, rig, err)
	}
	record = ShadowRecord{
		Kind: ShadowKind, At: suite.now().UTC(), Rig: rig, Host: suite.Host, Batch: batch.Batch, Commit: batch.Commit,
		ShortMinutes: batch.GateMinutes / float64(max(batch.GateRuns, 1)),
		WholeMinutes: report.Result.WholeSeconds / 60,
		Log:          report.LogPath,
	}
	var again []SuiteFile
	for _, file := range report.Result.Failing {
		finding := ShadowFinding{File: file.File, Test: file.Test}
		switch {
		case file.Flaky:
			record.FalseAlarms = append(record.FalseAlarms, finding)
		case file.Alone == aloneFailed:
			again = append(again, file)
		default:
			finding.Why = file.Alone
			record.NotTold = append(record.NotTold, finding)
		}
	}
	for _, said := range report.Result.Unnamed {
		record.NotTold = append(record.NotTold, ShadowFinding{Why: said})
	}
	for _, skipped := range report.Result.SkippedForLoad {
		record.NotTold = append(record.NotTold, ShadowFinding{File: skipped.File, Why: skipped.String()})
	}
	// A flaky file of a host whose clock was stepping (mw-gq6.2296) is no false
	// alarm of the short gate: the run could not tell.
	for _, file := range report.Result.SetAsideForClock {
		record.NotTold = append(record.NotTold, ShadowFinding{File: file.File, Test: file.Test, Why: report.Result.SetAsideSaid()})
	}
	if len(again) > 0 {
		s.fileMisses(ctx, series, batch, report, again, &record)
	}

	if err := s.Records.AppendShadow(ctx, record); err != nil {
		return record, fmt.Errorf("keeping the record of the shadow run of batch %d of %s: %w", batch.Batch, rig, err)
	}
	var problems []error
	if suite.Files != nil {
		paths := []string{MetricsFile}
		if record.Log != "" {
			paths = append(paths, record.Log)
		}
		if _, err := commitWritten(ctx, suite.Files, fmt.Sprintf("mw suite %s --shadow %d: %s", rig, batch.Batch, record.said()), paths); err != nil {
			problems = append(problems, fmt.Errorf("committing the record of the shadow run in the vault: %w", err))
		}
	}
	if len(record.Misses) > 0 {
		if _, err := s.Mailbox.Send(ctx, shadowMissMail(suite.Host, record)); err != nil {
			problems = append(problems, fmt.Errorf("mailing the Mayor of the real misses of batch %d of %s: %w", batch.Batch, rig, err))
		}
	}
	suite.say("shadow  batch %d of %s at %s: %s\n", batch.Batch, rig, short(batch.Commit), record.said())
	return record, errors.Join(problems...)
}

// checkedAlready reads the rig's records, and says whether the batch's is among
// them, with it: a batch is checked once.
func (s ShadowSuite) checkedAlready(ctx context.Context, rig string, batch BatchMetric) (series shadowSeries, record ShadowRecord, done bool, err error) {
	lines, err := s.Records.Shadows(ctx)
	if err != nil {
		return series, record, false, fmt.Errorf("reading the records of the shadow runs: %w", err)
	}
	series = shadowSeriesOf(lines, rig)
	for _, kept := range series.records {
		if kept.Commit == batch.Commit {
			s.Suite.say("shadow  batch %d of %s was checked already, at %s\n", batch.Batch, rig, kept.At.Format(time.RFC3339))
			return series, kept, true, nil
		}
	}
	return series, record, false, nil
}

// said is the record in a few words.
func (r ShadowRecord) said() string {
	if r.NotRun != "" {
		return "not run: " + r.NotRun
	}
	said := fmt.Sprintf("short %.1f min, whole %.1f min, %d real %s, %d false %s", r.ShortMinutes, r.WholeMinutes,
		len(r.Misses), plural(len(r.Misses), "miss", "misses"), len(r.FalseAlarms), plural(len(r.FalseAlarms), "alarm", "alarms"))
	if n := len(r.Known); n > 0 {
		said += fmt.Sprintf(", %d known already", n)
	}
	if n := len(r.NotTold); n > 0 {
		said += fmt.Sprintf(", %d not told either way", n)
	}
	return said
}

// fileMisses puts each file that failed again alone on a bug under the rig's
// suite_epic: the open one that names it, with a comment, or a new held one. A
// file is Known, and no miss of this batch, when that open bug was filed before
// the batch landed or for a batch checked before it: one fault left on main
// would else count once for each batch landed on top of it. A bug that cannot
// be filed is said in the finding; the miss counts all the same.
func (s ShadowSuite) fileMisses(ctx context.Context, series shadowSeries, batch BatchMetric, report SuiteReport, files []SuiteFile, record *ShadowRecord) {
	epic, err := s.suiteEpic(ctx, record.Rig)
	for _, file := range files {
		finding := ShadowFinding{File: file.File, Test: file.Test}
		missed, earlier := series.missOf(file.File)
		if err != nil {
			finding.Why = "no bug filed: " + err.Error()
			if earlier && missed.Bug == "" {
				record.Known = append(record.Known, finding)
			} else {
				record.Misses = append(record.Misses, finding)
			}
			continue
		}
		open, isOpen := openSuiteBug(epic, file.File)
		if !isOpen {
			id, err := s.fileBug(ctx, epic, batch, report, file)
			if err != nil {
				finding.Why = "no bug filed: " + err.Error()
			}
			finding.Bug = id
			record.Misses = append(record.Misses, finding)
			continue
		}
		finding.Bug = open.Story.ID
		if err := s.Tracker.CommentOnStory(ctx, finding.Bug, shadowComment(batch, report, file)); err != nil {
			finding.Why = "the open bug could not be commented on: " + err.Error()
		}
		if (earlier && missed.Bug == finding.Bug) || (!open.Created.IsZero() && open.Created.Before(batch.At)) {
			record.Known = append(record.Known, finding)
		} else {
			record.Misses = append(record.Misses, finding)
		}
	}
}

// missOf is the newest real miss of file in the series.
func (s shadowSeries) missOf(file string) (ShadowFinding, bool) {
	for _, record := range slices.Backward(s.records) {
		for _, miss := range record.Misses {
			if miss.File == file {
				return miss, true
			}
		}
	}
	return ShadowFinding{}, false
}

func (s ShadowSuite) suiteEpic(ctx context.Context, rig string) (EpicDetail, error) {
	id, err := SuiteFiler{Rules: s.Rules}.Epic(ctx, rig)
	if err != nil {
		return EpicDetail{}, err
	}
	epic, err := s.Tracker.ShowEpicUnfinished(ctx, id)
	if err != nil {
		return EpicDetail{}, fmt.Errorf("reading the suite epic %s: %w", id, err)
	}
	return epic, nil
}

// fileBug files the held bug of one real miss: the labels and title words by
// which the nightly suite finds it too, so that it files no second.
func (s ShadowSuite) fileBug(ctx context.Context, epic EpicDetail, batch BatchMetric, report SuiteReport, file SuiteFile) (string, error) {
	path := epic.Defaults
	path.Files = file.File
	var b strings.Builder
	fmt.Fprintf(&b, "%s fails on %s at %s, where batch %d landed: it failed in the whole suite and again alone on a calm host.\n", file.File, batch.Rig, batch.Commit, batch.Batch)
	fmt.Fprintf(&b, "The batch landed on the rig's short gate ([related_tests]), which did not fail for it. Its stories: %s.\n\n", cmp.Or(strings.Join(batch.IDs, ", "), "not recorded"))
	if file.Test != "" {
		fmt.Fprintf(&b, "First failing test: %s\n\n", file.Test)
	}
	if file.Error != "" {
		fmt.Fprintf(&b, "First error lines:\n%s\n\n", file.Error)
	}
	fmt.Fprintf(&b, "The run's log, in the vault: %s\n\nFound by the shadow run of batch %d (mw suite %s --shadow %d).", report.LogPath, batch.Batch, batch.Rig, batch.Batch)
	story := NewStory{
		EpicID:      epic.ID,
		Title:       fmt.Sprintf("[bug] %s main: %s fails, and the short gate of batch %d let it land", batch.Rig, file.File, batch.Batch),
		Description: b.String(),
		Acceptance: fmt.Sprintf("1. %s passes on main 5 runs in a row (a shell loop, uptime beside each). 2. The rig's gate passes. 3. The rig's smoke list names %s, or the bug says why its short gate need not.\n4. Sweep: none, because the shadow run ran every file of the rig on the landed commit and found this one.",
			file.File, file.File),
		Overrides: path,
		Labels:    []string{LabelBug, LabelSuite},
	}
	UnderOpenParent(ctx, s.Tracker, &story)
	id, err := s.Tracker.CreateStory(ctx, story)
	if err != nil {
		return "", fmt.Errorf("filing the bug: %w", err)
	}
	_, _ = KeepDemoLast(ctx, s.Tracker, s.Rules, batch.Rig, epic.ID, id)
	return id, nil
}

func shadowComment(batch BatchMetric, report SuiteReport, file SuiteFile) string {
	said := fmt.Sprintf("Shadow run of batch %d of %s at %s: %s failed in the whole suite and again alone on a calm host; the batch's short gate did not fail for it.",
		batch.Batch, batch.Rig, batch.Commit, file.File)
	if file.Error != "" {
		said += "\nFirst error lines:\n" + file.Error
	}
	return said + "\nThe run's log, in the vault: " + report.LogPath
}

// shadowMissMail tells the Mayor of a run with real misses: each file, the bug
// it is on, and the files for the rig's smoke list.
func shadowMissMail(host string, r ShadowRecord) NewMessage {
	n := len(r.Misses)
	var b strings.Builder
	fmt.Fprintf(&b, "Batch %d of %s landed at %s on its short gate; the whole suite run on that commit found %d real %s the short gate did not (%s).\n\n",
		r.Batch, r.Rig, r.Commit, n, plural(n, "fault", "faults"), r.said())
	var files []string
	for _, miss := range r.Misses {
		fmt.Fprintf(&b, "%s  %s\n", cmp.Or(miss.Bug, "no bug"), miss.File)
		if miss.Test != "" {
			fmt.Fprintf(&b, "  first failing test: %s\n", miss.Test)
		}
		if miss.Why != "" {
			fmt.Fprintf(&b, "  %s\n", miss.Why)
		}
		files = append(files, miss.File)
	}
	fmt.Fprintf(&b, "\nFor %s's smoke list, which every short gate runs: %s\n", r.Rig, strings.Join(files, " "))
	fmt.Fprintf(&b, "%d real misses put the rig back on its whole gate.\n", ShadowMissesToHold)
	if r.Log != "" {
		fmt.Fprintf(&b, "The run's log, in the vault: %s\n", r.Log)
	}
	return NewMessage{From: SeatIdentity(MwSeat, host), To: MayorMailbox, Body: b.String(),
		Subject: fmt.Sprintf("Short gate of %s missed %d: batch %d", r.Rig, n, r.Batch)}
}

// table is the comparison, from the records alone: a row for each batch, the
// totals, and the files behind them.
func (s shadowSeries) table() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%6s  %-9s  %9s  %9s  %11s  %12s\n", "batch", "commit", "short min", "whole min", "real misses", "false alarms")
	var ran, misses, alarms int
	var shortAll, wholeAll float64
	for _, r := range s.records {
		if r.NotRun != "" {
			fmt.Fprintf(&b, "%6d  %-9s  %9.1f  not run: %s\n", r.Batch, short(r.Commit), r.ShortMinutes, r.NotRun)
			continue
		}
		fmt.Fprintf(&b, "%6d  %-9s  %9.1f  %9.1f  %11d  %12d\n", r.Batch, short(r.Commit), r.ShortMinutes, r.WholeMinutes, len(r.Misses), len(r.FalseAlarms))
		ran++
		shortAll, wholeAll = shortAll+r.ShortMinutes, wholeAll+r.WholeMinutes
		misses, alarms = misses+len(r.Misses), alarms+len(r.FalseAlarms)
	}
	if ran > 0 {
		fmt.Fprintf(&b, "\nMean short %.1f min, mean whole %.1f min over %d %s; %d real %s, %d false %s.\n", shortAll/float64(ran), wholeAll/float64(ran),
			ran, plural(ran, "run", "runs"), misses, plural(misses, "miss", "misses"), alarms, plural(alarms, "alarm", "alarms"))
	}
	for _, r := range s.records {
		for _, group := range []struct {
			what string
			list []ShadowFinding
		}{{"real miss", r.Misses}, {"false alarm", r.FalseAlarms}, {"known already", r.Known}, {"not told either way", r.NotTold}} {
			for _, f := range group.list {
				line := fmt.Sprintf("batch %d  %s", r.Batch, group.what)
				for _, word := range []string{f.File, f.Bug, f.Why} {
					if word != "" {
						line += "  " + word
					}
				}
				b.WriteString(line + "\n")
			}
		}
	}
	return b.String()
}

// ClearShadows is mw suite <rig> --shadow-clear: the Mayor's word that the rig
// goes back on its short gate, its next short landings its first again.
func ClearShadows(ctx context.Context, records ShadowRecords, files VaultFiles, host, rig string, now time.Time) error {
	lines, err := records.Shadows(ctx)
	if err != nil {
		return fmt.Errorf("reading the records of the shadow runs: %w", err)
	}
	if series := shadowSeriesOf(lines, rig); len(series.records) == 0 {
		return fmt.Errorf("the rig %s has no shadow run since it was last cleared, so there is nothing to clear", rig)
	}
	if err := records.AppendShadow(ctx, ShadowRecord{Kind: ShadowClearKind, At: now.UTC(), Rig: rig, Host: host}); err != nil {
		return fmt.Errorf("keeping the clear of %s: %w", rig, err)
	}
	if files == nil {
		return nil
	}
	if _, err := commitWritten(ctx, files, fmt.Sprintf("mw suite %s --shadow-clear", rig), []string{MetricsFile}); err != nil {
		return fmt.Errorf("committing the clear of %s in the vault: %w", rig, err)
	}
	return nil
}
