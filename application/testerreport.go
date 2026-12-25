package application

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// TesterStories is the tracker narrowed to what mw tester report reads: every
// story touched since a moment, closed ones included, and their comments.
type TesterStories interface {
	// StoriesSince lists every story filed, changed or closed at since or later,
	// closed ones included, epics and the steps of a poured formula left out,
	// each with its own epic's defaults overlaid. A story the tracker gives no
	// times for is listed.
	StoriesSince(ctx context.Context, since time.Time) ([]StoryDetail, error)
	StoriesComments(ctx context.Context, ids []string) (map[string][]Comment, error)
}

// TesterRunFiles is the vault narrowed to what mw tester report reads: the
// seat's ledger, which says what landed and what each Tester run burned, as its
// close-out recorded it from the run's result, and a run's result itself.
type TesterRunFiles interface {
	ReadLedger(ctx context.Context, seat string) ([]string, error)
	ReadRunFile(ctx context.Context, storyID, name string) (string, error)
}

// TesterReport sums a Tester trial per rig: the landings in it, the Tester
// runs, what they found, the [bug] stories filed from a finding, and each run's
// fuel as its close-outs recorded it in the ledger. It reads and writes nothing
// else.
type TesterReport struct {
	Tracker TesterStories
	Files   TesterRunFiles
	// Trial is the home's [tester] table; its rigs are the ones reported, and
	// with none, every rig a Tester ran on.
	Trial TesterTrial
	// Seat is whose ledger says what landed.
	Seat string
	// Since is where the report starts; zero is TesterTrialDays before the
	// trial's until, or before now when there is no until.
	Since time.Time
	Now   func() time.Time
	Out   io.Writer
}

// TesterRun is one Tester story closed in the trial: what it tested, what it
// found, and what it burned, as the ledger says.
type TesterRun struct {
	ID       string
	Landed   string
	Findings TesterFindings
	// Found says the landed story carries FINDINGS. Tokens and CostUSD are
	// every attempt's fuel, summed off the ledger lines mw next wrote from the
	// session's result (mw-2zh33g.12), never what the session said it spent;
	// FuelKnown says the ledger holds a line for the run.
	Found     bool
	Tokens    int
	CostUSD   float64
	FuelKnown bool
}

// TesterRigReport is one rig's share of the trial.
type TesterRigReport struct {
	Rig      string
	Landings []string
	Runs     []TesterRun
	// Bugs are the [bug] stories whose description names a Tester finding.
	Bugs []string
}

// Findings is every finding of the rig's Tester runs.
func (r TesterRigReport) Findings() TesterFindings {
	var all TesterFindings
	for _, run := range r.Runs {
		all.Bug += run.Findings.Bug
		all.Taste += run.Findings.Taste
		all.Untagged += run.Findings.Untagged
	}
	return all
}

// TesterReportResult is what mw tester report found.
type TesterReportResult struct {
	Since, Until time.Time
	Rigs         []TesterRigReport
}

// Run reads the trial and prints the report.
func (r TesterReport) Run(ctx context.Context) (TesterReportResult, error) {
	if r.Tracker == nil || r.Files == nil {
		return TesterReportResult{}, fmt.Errorf("reporting the Tester trial: it needs the tracker and the vault")
	}
	result := TesterReportResult{Since: r.since(), Until: r.Trial.Until}
	// The first line is written now, before the tracker is read, which under
	// load takes minutes: the rest follows when the report is whole.
	if r.Out != nil {
		var head strings.Builder
		result.writeHeadline(&head)
		fmt.Fprint(r.Out, head.String())
	}
	stories, err := r.Tracker.StoriesSince(ctx, result.Since)
	if err != nil {
		return result, fmt.Errorf("reporting the Tester trial: %w", err)
	}
	ledger, err := r.Files.ReadLedger(ctx, r.Seat)
	if err != nil {
		return result, fmt.Errorf("reporting the Tester trial: the %s seat's ledger: %w", r.Seat, err)
	}

	rigs := map[string]*TesterRigReport{}
	rigOf := func(name string) *TesterRigReport {
		if rigs[name] == nil {
			rigs[name] = &TesterRigReport{Rig: name}
		}
		return rigs[name]
	}
	listed := len(r.Trial.Rigs) > 0
	for _, name := range r.Trial.Rigs {
		rigOf(strings.TrimSpace(name))
	}
	inTrial := func(rig string) bool { return rigs[rig] != nil || !listed }

	var landedIDs []string
	for _, d := range stories {
		rig := d.Merged().Rig
		if d.IsEpic || rig == "" || !inTrial(rig) {
			continue
		}
		closedInTrial := d.Closed() && (d.ClosedAt.IsZero() || !d.ClosedAt.Before(result.Since))
		switch {
		case IsTesterStory(d):
			if !closedInTrial {
				continue
			}
			run := TesterRun{ID: d.Story.ID, Landed: TesterLanded(d)}
			run.Tokens, run.CostUSD, run.FuelKnown = ledgerFuel(ledger, d.Story.ID)
			report := rigOf(rig)
			report.Runs = append(report.Runs, run)
			if run.Landed != "" {
				landedIDs = append(landedIDs, run.Landed)
			}
		case closedInTrial && !isDemo(d) && ledgerLands(ledger, d.Story.ID):
			rigOf(rig).Landings = append(rigOf(rig).Landings, d.Story.ID)
		}
		if domain.IsBugStory(d.Type, d.Story.Title) && IsTesterFinding(d.Description) {
			rigOf(rig).Bugs = append(rigOf(rig).Bugs, d.Story.ID)
		}
	}

	if len(landedIDs) > 0 {
		comments, err := r.Tracker.StoriesComments(ctx, landedIDs)
		if err != nil {
			return result, fmt.Errorf("reporting the Tester trial: the comments on the landed stories: %w", err)
		}
		for _, report := range rigs {
			for i := range report.Runs {
				run := &report.Runs[i]
				run.Findings, run.Found = newestFindings(comments[run.Landed], time.Time{})
			}
		}
	}

	names := make([]string, 0, len(rigs))
	for name := range rigs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		result.Rigs = append(result.Rigs, *rigs[name])
	}
	if r.Out != nil {
		var rest strings.Builder
		result.writeRest(&rest)
		fmt.Fprint(r.Out, rest.String())
	}
	return result, nil
}

// ledgerLands reports whether any line of ledger lands id.
func ledgerLands(ledger []string, id string) bool {
	for _, line := range ledger {
		if LedgerLandsStory(line, id) {
			return true
		}
	}
	return false
}

// ledgerFuel sums the fuel the ledger's lines for id record: one line per
// close-out, each with what its session's result said it burned, so a run
// refused once counts both attempts. known is false when no line names id.
func ledgerFuel(ledger []string, id string) (tokens int, costUSD float64, known bool) {
	for _, line := range ledger {
		entry, ok := ParseLedgerLine(line)
		if !ok || entry.StoryID != id {
			continue
		}
		tokens, costUSD, known = tokens+entry.Tokens, costUSD+entry.CostUSD, true
	}
	return tokens, costUSD, known
}

// fuelSpent is tokens and, when there is one, the cost, as the report says it.
func fuelSpent(tokens int, costUSD float64) string {
	if costUSD > 0 {
		return fmt.Sprintf("%s tokens, $%.2f", Thousands(tokens), costUSD)
	}
	return Thousands(tokens) + " tokens"
}

// since is where the report starts.
func (r TesterReport) since() time.Time {
	switch {
	case !r.Since.IsZero():
		return r.Since
	case !r.Trial.Until.IsZero():
		return r.Trial.Until.AddDate(0, 0, -TesterTrialDays)
	}
	now := r.now()
	return now.AddDate(0, 0, -TesterTrialDays)
}

// String is the report as mw tester report prints it, for the demo to paste.
func (r TesterReportResult) String() string {
	var b strings.Builder
	r.writeHeadline(&b)
	r.writeRest(&b)
	return b.String()
}

// writeHeadline prints the report's first line, the trial's window, which Run
// writes before it reads the tracker.
func (r TesterReportResult) writeHeadline(b *strings.Builder) {
	fmt.Fprintf(b, "Tester trial since %s", r.Since.UTC().Format("2006-01-02 15:04 UTC"))
	if !r.Until.IsZero() {
		fmt.Fprintf(b, ", until %s", r.Until.UTC().Format("2006-01-02 15:04 UTC"))
	}
	b.WriteString("\n")
}

// writeRest prints everything after the first line.
func (r TesterReportResult) writeRest(b *strings.Builder) {
	if len(r.Rigs) == 0 {
		b.WriteString("\nno rig is in the trial, and no Tester ran\n")
	}
	for _, rig := range r.Rigs {
		fmt.Fprintf(b, "\n%s\n", rig.Rig)
		fmt.Fprintf(b, "  %-22s %d\n", "landings in the trial", len(rig.Landings))
		fmt.Fprintf(b, "  %-22s %d\n", "Tester runs", len(rig.Runs))
		found := rig.Findings()
		split := fmt.Sprintf("%d bug, %d taste", found.Bug, found.Taste)
		if found.Untagged > 0 {
			split += fmt.Sprintf(", %d not tagged", found.Untagged)
		}
		fmt.Fprintf(b, "  %-22s %d (%s)\n", "findings", found.Count(), split)
		bugs := fmt.Sprintf("%d", len(rig.Bugs))
		if len(rig.Bugs) > 0 {
			bugs += ": " + strings.Join(rig.Bugs, ", ")
		}
		fmt.Fprintf(b, "  %-22s %s\n", "[bug] from a finding", bugs)
		if len(rig.Runs) == 0 {
			continue
		}
		b.WriteString("  fuel per Tester run\n")
		total, cost := 0, 0.0
		for _, run := range rig.Runs {
			found := "no FINDINGS"
			if run.Found {
				found = run.Findings.Counted()
			}
			fuel := "fuel unknown: no ledger line"
			if run.FuelKnown {
				fuel = fuelSpent(run.Tokens, run.CostUSD)
				total, cost = total+run.Tokens, cost+run.CostUSD
			}
			fmt.Fprintf(b, "    %s  tested %s  %s  %s\n", run.ID, orNone(run.Landed), found, fuel)
		}
		fmt.Fprintf(b, "  %-22s %s\n", "Tester fuel in all", fuelSpent(total, cost))
	}
}

// orNone is text, or "(none named)" when it is empty.
func orNone(text string) string {
	if text == "" {
		return "(none named)"
	}
	return text
}

func (x TesterReport) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}
