package application

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// gateRecord is what a close-out measured of the rig's tests and the host they
// ran on (mw-t0z3fu.2). The first gate of a close-out sets the host's reading and
// the stories running; the time of every run is added, so that a gate run twice
// counts both.
type gateRecord struct {
	ran     bool
	seconds float64
	// runs is how many of those runs started a test, so that one run of the gate
	// can be told from their sum (mw-svhwiaj.59); partRan says a part of the run
	// now being timed did.
	runs    int
	partRan bool
	// reading is the host's load, memory and swap when the first gate began, and
	// known says there was one to take.
	reading LoadReading
	known   bool
	running int
	// timeout says the last run failed on a timeout with the host at or above
	// its core count, and at is the reading that said it was.
	timeout bool
	at      LoadReading
	// reran says the last gate ran its tests a second time, at the same commit,
	// and rerunPassed that the second run passed (mw-gq6.1969): a failure that
	// passes again at the same commit is the test's, not the code's.
	reran, rerunPassed bool
	// stepped is how many times the host's wall clock stepped back while the
	// last run of the rig's tests was made, when that run failed and the clock
	// was stepping (Next.Clock, clockStepping); 0 otherwise (gateclock.go).
	stepped int
	// lockWaited and calmWaited are how long the close-out's gates waited for the
	// host's gate lock and for the host to calm, in all (mw-gq6.1420).
	lockWaited, calmWaited time.Duration
	// slotWaited is how long a whole check's gates waited for a test-runner slot,
	// in all, which is no part of seconds (mw-gq6.2305).
	slotWaited time.Duration
	// kind is what the runs of the rig's tests ran, gateRelated or gateWhole
	// (mw-svhwiaj.2), empty when none ran.
	kind string
}

// What a gate ran, as a batch's line in metrics/factory.jsonl names it: the
// rig's related-tests line, or its whole tests (its parts, or its tests line).
const (
	gateRelated = "related"
	gateWhole   = "whole"
)

// ranGate notes what a run of the rig's tests ran. A gate of which any run was
// whole is whole: its time is not that of a short run.
func (g *gateRecord) ranGate(kind string) {
	if g.kind != gateWhole {
		g.kind = kind
	}
}

// beginGate takes the host's reading and the count of stories running at the
// start of the first gate of a close-out.
func (n Next) beginGate(ctx context.Context, c *closeOut, reading LoadReading) {
	if c.gate.ran {
		return
	}
	c.gate.ran = true
	if n.Load != nil && (reading.Cores > 0 || reading.Load > 0) {
		c.gate.reading, c.gate.known = reading, true
	}
	if running, err := n.Tracker.RunningStories(ctx, n.Host); err == nil {
		for _, d := range running {
			if !d.Hitl() {
				c.gate.running++
			}
		}
	}
}

// startedATest says a run of the rig's tests that came to checked and err ran
// tests: not one whose wait ended or whose command did not start, but one cut off
// at its bound too.
func startedATest(checked Checked, err error) bool {
	if err != nil {
		var cut *RunCutError
		return errors.As(err, &cut)
	}
	return !checked.NotRun
}

// timedChecks runs the rig's tests and adds how long they took to the gate, and
// one to its runs when a test started. A rig that names a related-tests line
// (mw-gq6.601) is run that line in place of its tests, given the files the span
// says changed; an empty span, a rig with no line, and a branch with no file to
// give it run the rig's whole tests: its
// parts when the gate takes turns between them, else its tests line. A single
// story's gate that takes turns runs its parts, whatever line the rig names; a
// batch's, which goes ahead of others and takes no turns, runs the line
// (mw-svhwiaj.2, gateturns.go). An epic's landing story, and a batch that holds
// one, run no line at all (epiclanding.go).
func (n Next) timedChecks(ctx context.Context, c *closeOut, report *NextReport, dir string, span RelatedSpan) (checked Checked, err error) {
	stop := WatchClockSteps(ctx, n.Clock)
	started, waitedBefore, slotBefore := n.now(), c.turnsWaited(), c.gate.slotWaited
	c.gate.partRan = false
	// The turns' waits for other gates are no time of this gate's (mw-gq6.1275),
	// nor is a whole check's wait for a test-runner slot (mw-gq6.2305).
	defer func() {
		waited := c.turnsWaited() - waitedBefore + c.gate.slotWaited - slotBefore
		took := n.now().Sub(started)
		c.gate.seconds += (took - waited).Seconds()
		if c.gate.partRan || startedATest(checked, err) {
			c.gate.runs++
		}
		c.gate.sawSteps(len(stop()), took, checked, err)
	}()
	parts := n.turnParts(c)
	if parts != nil && !HasQueuePrecedence(ctx) {
		c.gate.ranGate(gateWhole)
		return n.partsTakingTurns(ctx, c, report, dir, parts)
	}
	if n.RelatedChecks != nil && span.Base != "" && !epicLanding(c) {
		span.Also = n.failedInOwnChecks(ctx, c)
		run, err := n.RelatedChecks.RunRelated(ctx, c.path.Rig, dir, span)
		switch {
		case err != nil:
			return Checked{}, err
		case run.Ran:
			c.gate.ranGate(gateRelated)
			n.sayGateRead(run.Checked)
			return run.Checked, nil
		case run.NoFiles:
			note := fmt.Sprintf("the rig %s names a related-tests line, but the branch left no file to run the related-tests line on, so its whole tests are run", c.path.Rig)
			if n.Err != nil && !slices.Contains(report.Notes, note) {
				fmt.Fprintf(n.Err, "mw next: %s\n", note)
			}
			report.Notes = appendNew(report.Notes, note)
		}
	}
	c.gate.ranGate(gateWhole)
	if parts != nil {
		return n.partsTakingTurns(ctx, c, report, dir, parts)
	}
	checked, err = n.Checks.Run(ctx, c.path.Rig, dir)
	n.sayGateRead(checked)
	return checked, err
}

// settle says what the last run of the gate came to, with the reading it was
// judged against: tests that failed, naming a timeout, with the host busy.
func (g *gateRecord) settle(checked Checked, err error, reading LoadReading) {
	g.timeout, g.at = false, reading
	g.reran, g.rerunPassed = false, false
	if err == nil && !checked.NotRun && !checked.Passed && TimeoutUnderLoad(checked.Output, reading) {
		g.timeout = true
	}
}

// settleRerun is settle for the run made again at the same commit: it also says
// whether the run again passed (refusalcause.go reads it).
func (g *gateRecord) settleRerun(checked Checked, err error, reading LoadReading) {
	g.settle(checked, err, reading)
	g.reran, g.rerunPassed = true, err == nil && !checked.NotRun && checked.Passed
}

// recordBenchmark writes the close-out's benchmark into the story's result file
// and, when it has a book of past ones, says in the report what it came to. It
// never fails the close-out: a result that cannot be read or written is a note.
// It says whether the result file was written.
func (n Next) recordBenchmark(ctx context.Context, c *closeOut, report *NextReport, landed bool) bool {
	if !c.gate.ran {
		return false
	}
	name := ResultFileNameForAttempt(c.attempt())
	printed, err := n.Vault.ReadRunFile(ctx, c.id, name)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the benchmark of %s could not be recorded: %v", c.id, err))
		return false
	}
	bug := domain.IsBugStory(c.detail.Type, c.detail.Story.Title) || slices.Contains(c.detail.Labels, "bug")
	b := Benchmark{
		Story: c.id, Rig: c.path.Rig, Host: n.Host, Kind: KindOf(c.path.Rig, bug, string(c.path.Model)),
		At: n.now().UTC(), GateSeconds: c.gate.seconds, GateRuns: c.gate.runs, RunningCount: c.gate.running, Landed: landed,
		TimeoutUnderLoad: !landed && c.gate.timeout,
	}
	if c.gate.known {
		r := c.gate.reading
		b.LoadAtGate, b.Cores, b.MemFreeMB = r.Load, r.Cores, r.MemAvailableMB
		if r.SwapKnown {
			b.SwapInPerS, b.SwapOutPerS = r.SwapInKBPerS, r.SwapOutKBPerS
		}
	}

	var history []Benchmark
	if n.Benchmarks != nil {
		all, err := n.Benchmarks.Recent(ctx)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the benchmarks of past close-outs could not be read, so %s has no par: %v", c.id, err))
		}
		// This story's own earlier record (a close-out run again) is not its par.
		history = slices.DeleteFunc(all, func(past Benchmark) bool { return past.Story == c.id })
	}
	if landed {
		if started := c.detail.ClaimStarted(); !started.IsZero() && b.At.After(started) {
			b.ActualS = b.At.Sub(started).Seconds()
		}
		if b.ActualS > 0 {
			b.ParS, b.ParBasis = ParFor(history, c.path.Rig, b.Kind, n.Bench)
		}
	}

	merged, err := MergeBenchmark(printed, b)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the benchmark of %s could not be recorded: %v", c.id, err))
		return false
	}
	if _, err := n.Vault.PutRunFile(ctx, c.id, name, merged); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the benchmark of %s could not be recorded: %v", c.id, err))
		return false
	}
	if n.Benchmarks != nil {
		report.Bench = benchmarkSummary(b, append(history, b), n.Bench, n.flagToPrint(ctx))
	}
	return true
}

// benchmarkSummary is the lines the report prints of a benchmark: the gate, the
// host as it began, the story against its par, and the calibration of its kind
// beside every kind that is flagged, each flag only when due says it is due.
func benchmarkSummary(b Benchmark, history []Benchmark, s BenchmarkSettings, due func(KindCalibration) bool) []string {
	line := fmt.Sprintf("gate %s", gateClock(seconds(b.GateSeconds)))
	if b.Cores > 0 {
		line += fmt.Sprintf(" at load %.1f of %d cores", b.LoadAtGate, b.Cores)
	}
	if b.MemFreeMB > 0 {
		line += fmt.Sprintf(", %d MB free", b.MemFreeMB)
	}
	if b.RunningCount > 0 {
		line += fmt.Sprintf(", %d running", b.RunningCount)
	}
	lines := []string{line}
	if b.Landed && b.ParS > 0 {
		lines = append(lines, fmt.Sprintf("%s took %s against a par of %s by %s: %.1fx par",
			b.Kind, clockOf(b.ActualS), clockOf(b.ParS), b.ParBasis, b.Ratio()))
	}
	for _, cal := range Calibrate(history, s) {
		switch {
		case cal.Flag != "":
			if due(cal) {
				lines = append(lines, cal.FlagLine()+" ("+cal.ErrorLine()+")")
			}
		case cal.Kind == b.Kind:
			lines = append(lines, cal.String())
		}
	}
	return lines
}

func clockOf(s float64) string { return gateClock(time.Duration(s * float64(time.Second))) }

// flagToPrint says whether a kind's flag is due in the report: when this host
// printed none of that text for the kind in the last FlagDamper, which it then
// records as printed. mw status prints every flag whatever this says. A host
// with no memory, or one that cannot be read or written, prints the flag.
func (n Next) flagToPrint(ctx context.Context) func(KindCalibration) bool {
	return func(cal KindCalibration) bool {
		if n.BenchFlags == nil {
			return true
		}
		now := n.now()
		text, at, ok, err := n.BenchFlags.Said(ctx, cal.Kind)
		if err == nil && ok && text == cal.FlagLine() && now.Sub(at) < FlagDamper {
			return false
		}
		_ = n.BenchFlags.Say(ctx, cal.Kind, cal.FlagLine(), now)
		return true
	}
}
