package application_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// landings are n landed close-outs of rig, each of minutes of tests, the newest
// ago before statusNow and each an hour older than the one before it.
func landings(rig string, n int, minutes float64, ago time.Duration) []application.Benchmark {
	var past []application.Benchmark
	for i := range n {
		past = append(past, application.Benchmark{
			Story: fmt.Sprintf("%s-%d", rig, i), Rig: rig, Host: "vps", Landed: true,
			At: statusNow.Add(-ago - time.Duration(i)*time.Hour), GateSeconds: minutes * 60,
		})
	}
	return past
}

// shortRunStatus is an mw status over past, its rules saying nothing yet.
func shortRunStatus(t *testing.T, past []application.Benchmark) application.Status {
	t.Helper()
	return application.Status{
		Tracker:    aTrackerPathedToVPS(t),
		Host:       "vps",
		Seat:       "builder",
		Now:        func() time.Time { return statusNow },
		Benchmarks: &apptest.FakeBenchmarks{Records: past},
		Rules:      apptest.NewFakeEpicRules(),
	}
}

func readShortRuns(t *testing.T, status application.Status) application.StatusReport {
	t.Helper()
	report, err := status.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	return report
}

func TestStatusNamesARigWithSlowLandingsAndNoShortRun(t *testing.T) {
	past := landings("postern", 5, 11, time.Hour)
	// A close-out that did not land is no landing.
	refused := landings("postern", 3, 90, time.Hour)
	for i := range refused {
		refused[i].Landed = false
	}
	report := readShortRuns(t, shortRunStatus(t, append(past, refused...)))

	want := "SHORT RUN WANTED  postern: 11 min of tests a landing (median of 5 in 14 days), " +
		"and it has no short run (docs/short-run-for-every-app.md)\n"
	if !strings.Contains(report.String(), want) {
		t.Errorf("the report does not say %q:\n%s", want, report.String())
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("encoding the report: %v", err)
	}
	if want := `"ShortRunsWanted":[{"rig":"postern","median_seconds":660,"landings":5}]`; !strings.Contains(string(encoded), want) {
		t.Errorf("the report as JSON does not hold %s:\n%s", want, encoded)
	}
}

func TestStatusNamesNoRigThatNeedsNoShortRun(t *testing.T) {
	slow := landings("postern", 5, 11, time.Hour)
	for name, set := range map[string]func(*application.Status){
		"9 minutes a landing": func(s *application.Status) {
			s.Benchmarks = &apptest.FakeBenchmarks{Records: landings("postern", 5, 9, time.Hour)}
		},
		"only 4 landings": func(s *application.Status) {
			s.Benchmarks = &apptest.FakeBenchmarks{Records: slow[:4]}
		},
		"slow landings 15 days old": func(s *application.Status) {
			s.Benchmarks = &apptest.FakeBenchmarks{Records: landings("postern", 5, 11, 15*24*time.Hour)}
		},
		"a related-tests line on this host": func(s *application.Status) {
			s.RelatedTests = map[string]string{"postern": "npx vitest related --run {files}"}
		},
		"a batch landed on a related-tests line by another host": func(s *application.Status) {
			batches := &apptest.FakeBatchMetrics{}
			line := application.BatchMetric{Kind: "batch", At: statusNow.Add(-48 * time.Hour), Rig: "postern", Host: "laptop", GateKind: "related"}
			if err := batches.AppendBatch(context.Background(), line); err != nil {
				t.Fatalf("appending a batch line: %v", err)
			}
			s.Batches = batches
		},
		"a no_short_run in the rig's file": func(s *application.Status) {
			rules := apptest.NewFakeEpicRules()
			rules.Require("postern", domain.EpicRequirements{NoShortRun: "every landing reaches the slow tests"})
			s.Rules = rules
		},
	} {
		t.Run(name, func(t *testing.T) {
			status := shortRunStatus(t, slow)
			set(&status)
			report := readShortRuns(t, status)
			if len(report.ShortRunsWanted) != 0 || strings.Contains(report.String(), application.ShortRunWantedHeading) {
				t.Errorf("%s is named: %+v", name, report.ShortRunsWanted)
			}
		})
	}
}

func TestStatusLeavesARigPutBackOnItsWholeGateToShortGateOff(t *testing.T) {
	status := shortRunStatus(t, landings("postern", 5, 11, time.Hour))
	batches := &apptest.FakeBatchMetrics{}
	miss := application.ShadowRecord{Kind: application.ShadowKind, At: statusNow.Add(-time.Hour), Rig: "postern", Batch: 1,
		Misses: []application.ShadowFinding{{File: "a.test.ts"}, {File: "b.test.ts"}}}
	if err := batches.AppendShadow(context.Background(), miss); err != nil {
		t.Fatalf("appending a shadow line: %v", err)
	}
	status.Batches = batches

	report := readShortRuns(t, status)
	if got := report.String(); !strings.Contains(got, application.ShortGateOffHeading) || strings.Contains(got, application.ShortRunWantedHeading) {
		t.Errorf("a rig with two real misses is to be named by SHORT GATE OFF alone:\n%s", got)
	}
}
