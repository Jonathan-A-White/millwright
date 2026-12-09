package application

import (
	"fmt"
	"strings"
)

// SummaryLines is the most lines the phone summary of mw report send has when
// everything it can say is on, with the default of two boxes (box_cap) making
// slowly: 27 lines of the report itself (QUALITY with the share, its parts and
// its two-line bound, SPEED, FUEL, HIS TIME, CHANGES, MODELS with its four
// columns, and CHEAP WINS with its three wrapped wins, one of them a swing's
// naming its changes: mw-jqzommd) and the two lines of each
// cloud make alarm (mw-gq6.1128). It was 19 and held by no test; the fullest
// summary now is built in factoryreport_summary_test.go and held to it. Each
// box beyond two adds up to two lines.
const SummaryLines = 31

// Summary is the report as a phone reads it: the window, then QUALITY (escaped
// bugs and the investment share against its target among it), SPEED, FUEL and
// CHEAP WINS for the whole factory, each number with its arrow against the
// window before, a CHANGES line when a factory change went WORSE, and before
// CHEAP WINS a MODELS line a model, in at most SummaryLines lines (with no more
// than two slow-making boxes) of ReportWidth columns.
func (r FactoryReportResult) Summary() string {
	days := int(reportDay(r.Window.Until).Sub(r.Window.Since).Hours() / 24)
	var b strings.Builder
	fmt.Fprintf(&b, "Factory, %d days to %s\n", days, r.Window.Until.UTC().Format(LedgerDate))
	r.summaryQualitySpeedFuel(&b)
	if t := r.Review; t != nil {
		summaryLine(&b, "", "HIS TIME ", fmt.Sprintf("review queue %d (limit %d), demos waiting %d", t.Queue, t.QueueLimit, t.DemosWaiting))
		for _, line := range t.CloudMake {
			wrapInto(&b, "", line)
		}
	}

	// A swing is told once, first, on the CHANGES line, not as a change each.
	var changes []string
	for _, swing := range Swings(r.Changes) {
		changes = append(changes, fmt.Sprintf("SWING %s x%d", swing.Metric(), len(swing.Changes)))
	}
	if bad := worse(r.Changes); len(bad) > 0 {
		var names []string
		for _, c := range bad {
			names = append(names, c.Title)
		}
		changes = append(changes, fmt.Sprintf("%d WORSE: %s", len(bad), strings.Join(names, ", ")))
	}
	if len(changes) > 0 {
		summaryLine(&b, "", "CHANGES ", strings.Join(changes, "; "))
	}

	summaryModels(&b, r.ModelCompare)

	var wins strings.Builder
	writeCheapWins(&wins, r.CheapWins)
	b.WriteString(strings.TrimPrefix(wins.String(), "\n"))
	return b.String()
}

// summaryQualitySpeedFuel writes the QUALITY, SPEED and FUEL lines of the phone
// summary for the whole factory; mw loop brief reads them from here too.
func (r FactoryReportResult) summaryQualitySpeedFuel(b *strings.Builder) {
	whole := r.Whole
	if whole == nil {
		whole = &ReportBlock{}
	}
	q, s, f := whole.Quality, whole.Speed, whole.Fuel

	summaryLine(b, "", "QUALITY ", fmt.Sprintf("landed %d%s, refused %d (%.0f%%%s)",
		q.Landed, whole.arrow("landed"), q.Refused, q.RefusalRate, whole.arrow("refusal_rate")))
	if q.Landed > 0 {
		summaryLine(b, "  ", "", fmt.Sprintf("attempts %.2f/landing%s, bugs %.2f/landing%s",
			q.AttemptsPerLanding, whole.arrow("attempts_per_landing"), q.BugsPerLanding, whole.arrow("bugs_per_landing")))
	}
	summaryLine(b, "  ", "", q.escapedText()+whole.arrow("escaped_bugs"))
	if r.InvestShare != nil {
		summaryLine(b, "  ", "", r.InvestShare.summaryText())
		if words := r.InvestShare.partsWords(); words != "" {
			summaryLine(b, "    ", "", words)
		}
		if words := r.InvestShare.boundWords(); words != "" {
			wrapInto(b, "    ", words)
		}
	}

	if s.WithPar == 0 {
		summaryLine(b, "", "SPEED ", "no par yet")
	} else {
		summaryLine(b, "", "SPEED ", fmt.Sprintf("par x%.1f median%s, x%.1f p90%s",
			s.ParMedian, whole.arrow("par_median"), s.ParP90, whole.arrow("par_p90")))
	}
	if s.Measured > 0 {
		summaryLine(b, "  ", "", fmt.Sprintf("dispatch to landing %s%s",
			gateClock(seconds(s.DispatchToLandingS)), whole.arrow("dispatch_to_landing")))
	}

	if f.WithTokens == 0 && f.WithCost == 0 {
		summaryLine(b, "", "FUEL ", "no fuel figures yet")
	} else {
		label := "FUEL "
		if f.WithTokens > 0 {
			summaryLine(b, "", label, fmt.Sprintf("tokens/landing %s%s", Thousands(int(f.TokensPerLanding)), whole.arrow("tokens_per_landing")))
			label = "  "
		}
		if f.WithCost > 0 {
			summaryLine(b, "", label, fmt.Sprintf("$/landing %.2f%s", f.USDPerLanding, whole.arrow("usd_per_landing")))
		}
	}
}

// summaryLine writes one line of the summary, cut to ReportWidth columns.
func summaryLine(b *strings.Builder, indent, label, text string) {
	b.WriteString(fitLine(indent+label+text, ReportWidth) + "\n")
}
