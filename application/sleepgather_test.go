package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

type earlierDump struct {
	name, text string
	ok         bool
}

func (e earlierDump) EarlierDump(context.Context, string) (string, string, bool, error) {
	return e.name, e.text, e.ok, nil
}

type sessionsOf []application.SleepSession

func (s sessionsOf) Sessions(context.Context, time.Time) ([]application.SleepSession, error) {
	return s, nil
}

func gatherFixture() application.SleepGather {
	return application.SleepGather{
		Dump: func(_ context.Context, w io.Writer) error {
			_, err := io.WriteString(w, `{"id":"mw-a.1","type":"task","status":"open","p":1}`+"\n")
			return err
		},
		Mw: func(_ context.Context, args ...string) (string, error) {
			return "mw " + strings.Join(args, " ") + "\n", nil
		},
		Git: func(_ context.Context, dir string, days int) (string, error) {
			return "abc123 a commit in " + dir + "\n", nil
		},
		Rigs:    map[string]string{"zeta": "/rigs/zeta", "alpha": "/rigs/alpha"},
		Runs:    sessionsOf{{Story: "mw-a.1", Result: application.SessionResult{ModelID: "claude-sonnet-5-5", Turns: 10, Fuel: application.Fuel{CacheRead: 1000, Output: 50}}}},
		Earlier: earlierDump{name: "plans/sleep-2026-10-15/triage.jsonl", text: `{"id":"mw-a.1","type":"task","status":"open","p":3}` + "\n", ok: true},
		Now:     func() time.Time { return time.Date(2026, 10, 16, 7, 30, 0, 0, time.UTC) },
	}
}

func partsByFile(bundle application.SleepBundle) map[string]application.SleepPart {
	parts := map[string]application.SleepPart{}
	for _, part := range bundle {
		parts[part.File] = part
	}
	return parts
}

func TestTheBundleHoldsTheDumpTheDiffTheQueueTheGitLogsTheRunsAndTheReport(t *testing.T) {
	bundle, err := gatherFixture().Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	for file, want := range map[string]string{
		"triage.jsonl":    "mw-a.1",
		"triage-diff.txt": "plans/sleep-2026-10-15/triage.jsonl",
		"queue.json":      "mw queue --json",
		"git-log.txt":     "## alpha\nabc123 a commit in /rigs/alpha",
		"runs.txt":        "claude-sonnet-5-5: 1 sessions",
		"report.txt":      "mw report --since 7d\n",
		"folds.txt":       "no rig has an open or held bug",
		"stuck.txt":       "mw stuck\n",
	} {
		if got := parts[file].Text; !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to hold %q", file, got, want)
		}
	}
	if !parts["triage.jsonl"].Keep {
		t.Error("the dump is not kept for tomorrow's diff")
	}
	if strings.Index(parts["git-log.txt"].Text, "## alpha") > strings.Index(parts["git-log.txt"].Text, "## zeta") {
		t.Error("the rigs are not in name order")
	}
}

func TestTheBundleHoldsTheFoldListOfEachRigWithAnOpenOrHeldBug(t *testing.T) {
	g := gatherFixture()
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, strings.Join([]string{
			`{"id":"lam-1","type":"bug","status":"open","rig":"lampas"}`,
			`{"id":"lam-2","type":"bug","status":"open","rig":"lampas"}`,
			`{"id":"lam-3","type":"task","status":"open","labels":["bug"],"rig":"lampas"}`,
			`{"id":"lam-4","type":"bug","status":"deferred","rig":"lampas"}`,
			`{"id":"cai-1","type":"bug","status":"closed","rig":"cairn"}`,
			`{"id":"mw-a.1","type":"task","status":"open","rig":"millwright"}`,
			`{"id":"fel-1","type":"bug","status":"deferred","rig":"fellowship"}`,
		}, "\n")+"\n")
		return err
	}
	g.Stories = &countedStories{stories: foldBugs("lampas", "Lampas Review", 4)}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepFoldsFile]
	if !strings.Contains(part.Text, "## lampas\nlampas: 1 groups of 3 or more") || !strings.Contains(part.Text, "screen:Lampas Review (4)") {
		t.Errorf("folds = %q, want lampas's mw fold list", part.Text)
	}
	if !strings.Contains(part.Text, "## fellowship\nfellowship: no group") {
		t.Errorf("folds = %q, want a list for each rig with an open or held bug: fellowship too", part.Text)
	}
	if strings.Contains(part.Text, "cairn") || strings.Contains(part.Text, "millwright") {
		t.Errorf("a rig with no open or held bug is in the folds: %q", part.Text)
	}
}

func TestARigWithNoBugAddsNothingToTheFolds(t *testing.T) {
	bundle, err := gatherFixture().Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepFoldsFile]
	if strings.Contains(part.Text, "mw fold") || !strings.Contains(part.Text, "no rig has an open or held bug") {
		t.Errorf("folds = %q, want no fold list and a line that says so", part.Text)
	}
}

func TestAFoldListThatCannotBeReadIsSaidSoAndThePassGoesOn(t *testing.T) {
	g := gatherFixture()
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `{"id":"lam-1","type":"bug","status":"open","rig":"lampas"}`+"\n")
		return err
	}
	g.Stories = &countedStories{err: errors.New("bd is busy")}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	if got := partsByFile(bundle)[application.SleepFoldsFile].Text; !strings.Contains(got, "## lampas\n(this part could not be read: bd is busy)") {
		t.Errorf("folds = %q", got)
	}
}

func TestAFoldListOverItsBudgetKeepsALinePerRig(t *testing.T) {
	g := gatherFixture()
	var dump []string
	for n := 0; n < 30; n++ {
		dump = append(dump, fmt.Sprintf(`{"id":"r%02d-1","type":"bug","status":"open","rig":"rig%02d"}`, n, n))
	}
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, strings.Join(dump, "\n")+"\n")
		return err
	}
	stories := &countedStories{}
	for n := 0; n < 30; n++ {
		for i := 0; i < 40; i++ {
			rig := fmt.Sprintf("rig%02d", n)
			stories.stories = append(stories.stories, foldBugs(rig, fmt.Sprintf("Screen group %02d of its bugs", i), 3)...)
		}
	}
	g.Stories = stories
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepFoldsFile]
	if len(part.Text) > part.Budget {
		t.Errorf("the folds are %d bytes, over their budget of %d", len(part.Text), part.Budget)
	}
	for n := 0; n < 30; n++ {
		rig := fmt.Sprintf("rig%02d", n)
		if !strings.Contains(part.Text, "## "+rig+"\n") {
			t.Errorf("folds do not name %s: the last rigs were cut from the head", rig)
		}
		if !strings.Contains(part.Cut, rig+" was ") {
			t.Errorf("the cut %q does not say it cut %s's list", part.Cut, rig)
		}
	}
	if strings.Count(part.Text, "(mw cut ") < 30 {
		t.Errorf("folds say %d cuts, want one for each of 30 rigs", strings.Count(part.Text, "(mw cut "))
	}
}

func TestAStuckPartOverItsBudgetKeepsTheInversionsBesideTheRoots(t *testing.T) {
	g := gatherFixture()
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w,
			`{"id":"mw-a.1","type":"task","status":"open","priority":1,"deps":["mw-a.2"]}`+"\n"+
				`{"id":"mw-a.2","type":"task","status":"open","priority":2}`+"\n")
		return err
	}
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "stuck" {
			return strings.Repeat("mw-a.9 (iced): 3 behind: mw-a.1 mw-a.2 mw-a.3\n", 400), nil
		}
		return "", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepStuckFile]
	if len(part.Text) > part.Budget || part.Cut == "" {
		t.Fatalf("stuck is %d bytes of %d, cut %q: want it cut to fit", len(part.Text), part.Budget, part.Cut)
	}
	if !strings.Contains(part.Text, "mw-a.2 P2→P1") {
		t.Errorf("stuck = %q, want the inversions kept when the roots are over the budget", part.Text)
	}
}

func TestSundaysBundleReadsThirtyDaysOfReportAndAWeekOfRuns(t *testing.T) {
	bundle, err := gatherFixture().Gather(context.Background(), application.SleepWindow{Date: "2026-10-18", Deep: true})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	if !strings.Contains(parts[application.SleepReportFile].Text, "--since 30d") {
		t.Errorf("report = %q", parts[application.SleepReportFile].Text)
	}
	if !strings.Contains(parts["runs.txt"].Text, "last 7 days") {
		t.Errorf("runs = %q", parts["runs.txt"].Text)
	}
}

func TestAPartThatCannotBeReadIsSaidSoAndThePassGoesOn(t *testing.T) {
	g := gatherFixture()
	g.Mw = func(context.Context, ...string) (string, error) { return "", errors.New("bd is busy") }
	g.Earlier = earlierDump{}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	if !strings.Contains(parts[application.SleepReportFile].Text, "could not be read: bd is busy") {
		t.Errorf("report = %q", parts[application.SleepReportFile].Text)
	}
	if !strings.Contains(parts["triage-diff.txt"].Text, "first pass") {
		t.Errorf("diff = %q", parts["triage-diff.txt"].Text)
	}
}

func TestADumpThatCannotBeMadeEndsTheGathering(t *testing.T) {
	g := gatherFixture()
	g.Dump = func(context.Context, io.Writer) error { return errors.New("no beads database") }
	if _, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"}); err == nil {
		t.Fatal("want the dump's failure")
	}
}

// liveSizedGather is the gather fixture with parts sized like the first live
// pass's bundle (mw-gq6.522): a report of 413 KB, a triage dump of 425 KB and
// a git log of 184 KB.
func liveSizedGather() application.SleepGather {
	g := gatherFixture()
	var dump strings.Builder
	for i := 0; dump.Len() < 425_000; i++ {
		fmt.Fprintf(&dump, `{"id":"mw-a.%d","type":"task","status":"open","priority":2,"labels":["x"],"rig":"alpha","size":"S","parent":"mw-a","created":"2026-10-01T00:00:00Z","updated":"2026-10-15T00:00:00Z","days_since_update":1,"ready":true,"days_ready":1,"deps":[],"dependents":[],"description":"%s","his_priority":false}`+"\n", i, strings.Repeat("d", 500))
	}
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, dump.String())
		return err
	}
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		switch args[0] {
		case "report":
			if slices.Contains(args, "--json") {
				return strings.Repeat("r", 413_000), nil
			}
			return strings.Repeat("report line\n", 1500), nil
		case "queue":
			return strings.Repeat("q", 28_500), nil
		}
		return "", nil
	}
	g.Git = func(context.Context, string, int) (string, error) {
		return strings.Repeat("abc1234 2026-10-15 a commit subject that is quite long indeed\n", 1500), nil
	}
	return g
}

func TestABundleSizedLikeTheLiveOneIsCutToWhatTheAgentReadsInAFewTurns(t *testing.T) {
	bundle, err := liveSizedGather().Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	total, budgets := 0, 0
	for _, part := range bundle {
		total += len(part.Text)
		budgets += application.SleepBudgetOf(part.File)
		if part.Budget != application.SleepBudgetOf(part.File) || part.Budget == 0 {
			t.Errorf("%s: the part's budget is %d, the named one %d", part.File, part.Budget, application.SleepBudgetOf(part.File))
		}
		if len(part.Text) > part.Budget {
			t.Errorf("%s is %d bytes, over its budget of %d", part.File, len(part.Text), part.Budget)
		}
	}
	if total >= 200_000 {
		t.Errorf("the bundle is %d bytes, want under 200,000:\n%s", total, bundle.Sizes())
	}
	if budgets != application.SleepTotalBudget {
		t.Errorf("the parts' budgets come to %d, the total budget is %d", budgets, application.SleepTotalBudget)
	}
	if len(bundle) != application.SleepPartCount() {
		t.Errorf("the bundle has %d parts, the budgets name %d", len(bundle), application.SleepPartCount())
	}
}

func TestAPartOverItsBudgetIsCutByMwAndSaysSo(t *testing.T) {
	bundle, err := liveSizedGather().Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	for _, file := range []string{"triage.jsonl", "queue.json", "git-log.txt"} {
		part := parts[file]
		if part.Cut == "" {
			t.Errorf("%s was over its budget and the part does not say it was cut", file)
		}
		if !strings.Contains(part.Text, "mw cut this part") {
			t.Errorf("%s: the text does not say it was cut:\n...%s", file, part.Text[len(part.Text)-300:])
		}
		if !strings.Contains(bundle.Sizes(), part.Cut) {
			t.Errorf("%s: the sizes do not say how it was cut (%q):\n%s", file, part.Cut, bundle.Sizes())
		}
	}
	if parts["runs.txt"].Cut != "" {
		t.Errorf("the runs fit and were cut: %q", parts["runs.txt"].Cut)
	}
}

func TestTheTriageDumpIsCompactedBeforeAnyBeadIsLeftOutAndTheWholeDumpIsKept(t *testing.T) {
	g := gatherFixture()
	var dump strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&dump, `{"id":"mw-a.%d","type":"task","status":"open","priority":2,"created":"2026-10-01T00:00:00Z","updated":"2026-10-15T00:00:00Z","description":"%s"}`+"\n", i, strings.Repeat("d", 500))
	}
	g.Dump = func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, dump.String()); return err }
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)["triage.jsonl"]
	if got := strings.Count(part.Text, `"id":"mw-a.`); got != 100 {
		t.Errorf("the compacted dump holds %d beads, want all 100:\n%s", got, part.Cut)
	}
	if strings.Contains(part.Text, "created") || strings.Contains(part.Text, strings.Repeat("d", 200)) {
		t.Error("the dump was not compacted")
	}
	if part.Whole != dump.String() {
		t.Error("the whole dump is not kept for tomorrow's diff")
	}
}

func TestACompactedDumpCarriesHisPriorityForABeadLabelledSo(t *testing.T) {
	g := gatherFixture()
	var dump strings.Builder
	for i := 0; i < 100; i++ {
		labels := `["x"]`
		if i == 7 {
			labels = `["x","his-priority"]`
		}
		fmt.Fprintf(&dump, `{"id":"mw-a.%d","type":"task","status":"open","priority":2,"labels":%s,"his_priority":false,"description":"%s"}`+"\n", i, labels, strings.Repeat("d", 500))
	}
	g.Dump = func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, dump.String()); return err }
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)["triage.jsonl"]
	if got := strings.Count(part.Text, `"his_priority":true`); got != 1 {
		t.Errorf("the compacted dump marks %d beads his_priority, want only mw-a.7:\n%s", got, part.Text[:300])
	}
	for _, line := range strings.Split(part.Text, "\n") {
		if strings.Contains(line, `"his_priority":true`) && !strings.Contains(line, `"id":"mw-a.7"`) {
			t.Errorf("wrong bead marked: %s", line[:80])
		}
	}
}

func TestAMoreBusyRigDoesNotPushTheOthersOutOfTheGitLog(t *testing.T) {
	g := liveSizedGather()
	g.Git = func(_ context.Context, dir string, _ int) (string, error) {
		if dir == "/rigs/alpha" {
			return strings.Repeat("abc1234 2026-10-15 a commit subject that is quite long indeed\n", 1500), nil
		}
		return "def5678 2026-10-15 the one commit\n", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)["git-log.txt"]
	if !strings.Contains(part.Text, "## zeta\ndef5678") {
		t.Errorf("zeta's commit is gone from the log:\n%s", part.Text)
	}
	if !strings.HasPrefix(part.Cut, "alpha ") {
		t.Errorf("the cut is %q, want it to name alpha", part.Cut)
	}
}

func TestAQuietRigsUnusedShareGoesToTheRigsWithMoreToSay(t *testing.T) {
	g := liveSizedGather()
	g.Rigs = map[string]string{}
	sizes := map[string]int{"bsv-kit": 9000, "cairn": 1615, "fellowship": 30000, "tiny": 100, "zed": 0}
	for name := range sizes {
		g.Rigs[name] = "/rigs/" + name
	}
	g.Git = func(_ context.Context, dir string, _ int) (string, error) {
		line := "abc1234 2026-10-15 a commit subject that is quite long indeed\n"
		return strings.Repeat(line, sizes[strings.TrimPrefix(dir, "/rigs/")]/len(line)+1)[:sizes[strings.TrimPrefix(dir, "/rigs/")]/len(line)*len(line)], nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)["git-log.txt"]
	if len(part.Text) > part.Budget {
		t.Errorf("the git log is %d bytes, over its budget of %d", len(part.Text), part.Budget)
	}
	// the budget is 20,000: bsv-kit and cairn want less than an equal share of
	// what is left, so they are whole, and the big rig is given the rest.
	if strings.Contains(part.Cut, "bsv-kit") || strings.Contains(part.Cut, "cairn") {
		t.Errorf("a rig under its share was cut: %q", part.Cut)
	}
	for _, rig := range []string{"fellowship"} {
		if !strings.Contains(part.Cut, rig+" was") {
			t.Errorf("the cut %q does not say %s was cut", part.Cut, rig)
		}
	}
	if len(part.Text) < part.Budget-1000 {
		t.Errorf("the git log is %d bytes of %d: the room was left unspent", len(part.Text), part.Budget)
	}
}

func TestEveryPartTheBundleHoldsFitsInATurnEachAndTheAnswerHasTwoMore(t *testing.T) {
	if application.SleepMaxTurns < application.SleepPartCount()+2 {
		t.Errorf("the turn cap is %d, a read of each of %d parts and the answer needs %d",
			application.SleepMaxTurns, application.SleepPartCount(), application.SleepPartCount()+2)
	}
}

func TestTheBundleHoldsWhatMwStuckSaysAndNamesItsRoots(t *testing.T) {
	g := gatherFixture()
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "stuck" {
			return "stuck: 3 live beads behind 1 held root\nmw-a.9 (iced): 3 behind: mw-a.1 mw-a.2 mw-a.3\n", nil
		}
		return "", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	if got := partsByFile(bundle)[application.SleepStuckFile].Text; !strings.Contains(got, "mw-a.9 (iced): 3 behind") {
		t.Errorf("stuck = %q, want mw stuck's roots", got)
	}

	g.Mw = func(context.Context, ...string) (string, error) { return "", errors.New("bd is busy") }
	bundle, err = g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	if got := partsByFile(bundle)[application.SleepStuckFile].Text; !strings.Contains(got, "bd is busy") {
		t.Errorf("stuck = %q, want it to say it could not be read", got)
	}
}

func TestTheBundleCarriesTheInversionsOfTheDump(t *testing.T) {
	g := gatherFixture()
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w,
			`{"id":"mw-a.1","type":"task","status":"open","priority":1,"deps":["mw-a.2"]}`+"\n"+
				`{"id":"mw-a.2","type":"task","status":"open","priority":2,"deps":["mw-a.3"]}`+"\n"+
				`{"id":"mw-a.3","type":"task","status":"open","priority":3,"labels":["his-priority"]}`+"\n")
		return err
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	got := partsByFile(bundle)[application.SleepStuckFile].Text
	for _, want := range []string{"mw-a.2 P2→P1", "mw-a.3 P3 (his)"} {
		if !strings.Contains(got, want) {
			t.Errorf("the bundle's inversions = %q, want %q", got, want)
		}
	}

	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `{"id":"mw-a.1","type":"task","status":"open","priority":2,"deps":["mw-a.2"]}`+"\n"+
			`{"id":"mw-a.2","type":"task","status":"open","priority":1}`+"\n")
		return err
	}
	bundle, _ = g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if got := partsByFile(bundle)[application.SleepStuckFile].Text; strings.Contains(got, "P2→") || strings.Contains(got, "inversion") && !strings.Contains(got, "no priority inversion") {
		t.Errorf("the bundle names an inversion where there is none: %q", got)
	}
}

// evidenceGather is the fixture with one open demo, a message of his and a
// picture of his in the inbox, written an hour and two hours before the pass.
func evidenceGather(t *testing.T) (application.SleepGather, string) {
	t.Helper()
	g := gatherFixture()
	inbox := t.TempDir()
	now := g.Now()
	for name, age := range map[string]time.Duration{"direct-aaa.txt": time.Hour, "direct-bbb.jpg": 2 * time.Hour, "direct-old.txt": 40 * time.Hour} {
		path := filepath.Join(inbox, name)
		if err := os.WriteFile(path, []byte("I tapped Save and saw "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	demo := verifyDemo("d-1", "e-1", "Open the app and look for the green tick.")
	g.Beads = &apptest.FakeVerifyBeads{Work: application.WorkInHand{Ready: []application.StoryDetail{demo}}}
	g.InboxDir = inbox
	return g, inbox
}

func TestTheBundleHoldsTheDaysEvidenceAndTheCandidatesCheckText(t *testing.T) {
	g, inbox := evidenceGather(t)
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	evidence, candidates := parts[application.SleepEvidenceFile], parts[application.SleepCandidatesFile]
	for _, want := range []string{"direct:aaa", "I tapped Save and saw direct-aaa.txt", "direct:bbb", "direct-bbb.jpg"} {
		if !strings.Contains(evidence.Text, want) {
			t.Errorf("evidence.txt lacks %q:\n%s", want, evidence.Text)
		}
	}
	if strings.Contains(evidence.Text, "direct:old") {
		t.Errorf("evidence.txt holds a message from before the window:\n%s", evidence.Text)
	}
	for _, want := range []string{"d-1", "demo", "green tick"} {
		if !strings.Contains(candidates.Text, want) {
			t.Errorf("candidates.txt lacks %q:\n%s", want, candidates.Text)
		}
	}
	for _, part := range []application.SleepPart{evidence, candidates} {
		if part.Budget == 0 || part.Budget != application.SleepBudgetOf(part.File) || len(part.Text) > part.Budget {
			t.Errorf("%s is %d bytes against a budget of %d", part.File, len(part.Text), part.Budget)
		}
	}
	if len(evidence.Attach) != 1 || evidence.Attach[0].Name != "direct-bbb.jpg" || evidence.Attach[0].Path != filepath.Join(inbox, "direct-bbb.jpg") {
		t.Errorf("the picture is not attached by its path: %+v", evidence.Attach)
	}
	if evidence.Verify == nil || len(evidence.Verify.Candidates) != 1 || len(evidence.Verify.Evidence) != 2 {
		t.Errorf("the part does not carry what the proposals are checked against: %+v", evidence.Verify)
	}
	sizes := bundle.Sizes()
	for _, want := range []string{application.SleepEvidenceFile, application.SleepCandidatesFile, "1 picture"} {
		if !strings.Contains(sizes, want) {
			t.Errorf("the sizes lack %q:\n%s", want, sizes)
		}
	}
}

func TestEvidenceAndCandidatesAreCutToTheirBudgets(t *testing.T) {
	g, inbox := evidenceGather(t)
	now := g.Now()
	for n := range 60 {
		path := filepath.Join(inbox, fmt.Sprintf("direct-%03d.txt", n))
		if err := os.WriteFile(path, []byte(strings.Repeat("a long word of his ", 400)), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, now.Add(-time.Duration(n)*time.Minute), now.Add(-time.Duration(n)*time.Minute))
	}
	var demos []application.StoryDetail
	for n := range 80 {
		demos = append(demos, verifyDemo(fmt.Sprintf("d-%03d", n), "e-1", strings.Repeat("step one, step two, step three. ", 200)))
	}
	g.Beads = &apptest.FakeVerifyBeads{Work: application.WorkInHand{Ready: demos}}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsByFile(bundle)
	if part := parts[application.SleepEvidenceFile]; len(part.Text) > part.Budget || part.Cut == "" {
		t.Errorf("evidence.txt is %d bytes against %d, cut = %q", len(part.Text), part.Budget, part.Cut)
	}
	if part := parts[application.SleepCandidatesFile]; len(part.Text) > part.Budget || !strings.Contains(part.Text, "d-000") {
		t.Errorf("candidates.txt is %d bytes against %d and lacks its first demo", len(part.Text), part.Budget)
	}
}

func TestLandingsThatDoNotFitAreLeftOutOldestFirstAndTheDemosStay(t *testing.T) {
	g, _ := evidenceGather(t)
	now := g.Now()
	fake := &apptest.FakeVerifyBeads{
		Work:     application.WorkInHand{Ready: []application.StoryDetail{verifyDemo("d-1", "e-1", "Open the app and look for the green tick.")}},
		Comments: map[string][]application.Comment{},
	}
	for n := range 300 {
		id := fmt.Sprintf("s-%03d", n)
		fake.Closed = append(fake.Closed, application.ClosedStory{
			ID: id, Title: "Story " + id, Type: "task", EpicID: "e-9", CloseReason: "landed on main", ClosedAt: now.Add(-time.Duration(300-n) * time.Minute),
		})
		fake.Comments[id] = verifyComment(closingWithCheck)
	}
	g.Beads = fake
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepCandidatesFile]
	if len(part.Text) > part.Budget || !strings.Contains(part.Text, "d-1 (demo)") || !strings.Contains(part.Text, "s-299") ||
		strings.Contains(part.Text, "s-000") || !strings.Contains(part.Cut, "older unverified landings left out") {
		t.Errorf("candidates.txt (%d bytes of %d, cut %q) does not keep the demo and the newest landings:\n%.600s", len(part.Text), part.Budget, part.Cut, part.Text)
	}
}

func TestAGatherWithNothingToReadTheEvidenceFromSaysSo(t *testing.T) {
	bundle, err := gatherFixture().Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{application.SleepEvidenceFile, application.SleepCandidatesFile} {
		if text := partsByFile(bundle)[file].Text; !strings.Contains(text, "could not be read") {
			t.Errorf("%s = %q, want it to say it could not be read", file, text)
		}
	}
}

func TestTheBundleGivesAPictureTheWordsHeSentWithIt(t *testing.T) {
	g, inbox := evidenceGather(t)
	kept := `{"txid":"direct:bbb","text":"the reading should also say the book and verse"}`
	if err := os.WriteFile(filepath.Join(inbox, "direct-bbb.message.json"), []byte(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	if text := partsByFile(bundle)[application.SleepEvidenceFile].Text; !strings.Contains(text, "the words he sent with the picture: the reading should also say the book and verse") {
		t.Errorf("evidence.txt does not give the picture its words:\n%s", text)
	}
}

func TestTriageDiffCutDumpIsReadWithoutItsCutLine(t *testing.T) {
	cutLine := "(mw cut this part: it was 90,000 bytes, cut to its first 70,000 bytes (300 of 400 lines))\n"
	g := gatherFixture()
	g.Earlier = earlierDump{
		name: "plans/sleep-2026-10-15/triage.jsonl",
		text: `{"id":"mw-a.1","type":"task","status":"open","priority":3}` + "\n" + cutLine,
		ok:   true,
	}
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `{"id":"mw-a.1","type":"task","status":"open","priority":1}`+"\n"+cutLine)
		return err
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	diff := partsByFile(bundle)[application.SleepDiffFile].Text
	if strings.Contains(diff, "could not be read") || strings.Contains(diff, "invalid character") {
		t.Errorf("the diff of a dump mw cut was not produced:\n%s", diff)
	}
	if !strings.Contains(diff, "mw-a.1") {
		t.Errorf("the diff does not say what moved:\n%s", diff)
	}
}

// queueText is an mw queue --json report of ready stories, indented as the
// command prints it.
func queueText(t *testing.T, ready int) string {
	t.Helper()
	report := application.QueueReport{Host: "cloud2", Ready: []application.QueueRow{}, Parents: []application.QueueRow{}, Blocked: []application.QueueBlocked{}}
	for i := 0; i < ready; i++ {
		report.Ready = append(report.Ready, application.QueueRow{
			ID: fmt.Sprintf("mw-gq6.%d", 2000+i), Title: fmt.Sprintf("[bug] A story number %d with a title about as long as the ones filed from findings", i),
			Rig: "millwright", Priority: 2, Age: "3d", Size: "S", Why: "priority 2, filed 3d ago, size S",
		})
	}
	report.Blocked = append(report.Blocked, application.QueueBlocked{ID: "mw-gq6.9000", Title: "blocked", Rig: "millwright", Priority: 2, WaitsOn: []string{"mw-gq6.2000"}})
	out, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

func TestANightlyQueueKeepsAReadyLineForEveryStory(t *testing.T) {
	const ready = 115
	queue := queueText(t, ready)
	if lines := strings.Count(queue, "\n"); lines < 1000 {
		t.Fatalf("the fixture queue is %d lines, want a live-sized one of about 1,046", lines)
	}
	if len(queue) <= application.SleepBudgetOf(application.SleepQueueFile) {
		t.Fatalf("the fixture queue is %d bytes, it should be over the nightly budget", len(queue))
	}
	g := gatherFixture()
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "queue" {
			return queue, nil
		}
		return "mw " + strings.Join(args, " ") + "\n", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepQueueFile]
	if len(part.Text) > part.Budget {
		t.Errorf("queue.json is %d bytes, over its budget of %d", len(part.Text), part.Budget)
	}
	kept := strings.Count(part.Text, `"id":"mw-gq6.2`)
	if kept == ready {
		return
	}
	// A story left out is said, with how many.
	want := fmt.Sprintf("%d ready stories left out", ready-kept)
	if !strings.Contains(part.Text, want) || !strings.Contains(part.Cut, want) {
		t.Errorf("queue.json holds %d of %d ready stories and does not say %q:\ntext tail: ...%s\ncut: %q",
			kept, ready, want, part.Text[max(0, len(part.Text)-300):], part.Cut)
	}
	// What is kept is the most urgent: the head of the order.
	if !strings.Contains(part.Text, `"id":"mw-gq6.2000"`) {
		t.Error("the first ready story is not kept")
	}
}

func TestAQueueThatFitsItsBudgetIsLeftAsItIs(t *testing.T) {
	queue := queueText(t, 5)
	g := gatherFixture()
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "queue" {
			return queue, nil
		}
		return "", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepQueueFile]
	if part.Text != queue || part.Cut != "" {
		t.Errorf("a queue under its budget was changed: cut %q", part.Cut)
	}
}

// A doc comment is a sentence about the name under it: the half-sentence lines
// '// X accepts.' and '// X gives.' that once sat above sleepNoHoldReason say
// nothing about it (mw-gq6.1649).
func TestNoOrphanHalfSentenceDocCommentInApplication(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files read: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			words := strings.Fields(line)
			if len(words) == 3 && words[0] == "//" && (words[2] == "accepts." || words[2] == "gives.") {
				t.Errorf("%s:%d is an orphan half-sentence doc comment: %q", f, i+1, line)
			}
		}
	}
}

// foldList is mw fold's list of a rig with groups groups of bugs, each group
// about 1,250 bytes, so 28 of them come to about 35,000 bytes, as lampas did on
// 2026-12-13.
func foldList(rig string, groups int) string {
	var b strings.Builder
	_, _ = application.Fold{Tracker: &countedStories{stories: foldGroupsOf(rig, groups)}, Rig: rig, Out: &b}.Run(context.Background())
	return b.String()
}

// foldGroupsOf are the bugs of groups groups of three, one group to a screen.
func foldGroupsOf(rig string, groups int) []application.StoryDetail {
	var stories []application.StoryDetail
	for i := 0; i < groups; i++ {
		bugs := foldBugs(rig, fmt.Sprintf("screen %02d", i), 3)
		for n := range bugs {
			bugs[n].Story.Title += " " + strings.Repeat("a bug, said in a few words; ", 13)
		}
		stories = append(stories, bugs...)
	}
	return stories
}

func foldGather(rigs map[string]int) application.SleepGather {
	g := gatherFixture()
	var dump []string
	for rig := range rigs {
		dump = append(dump, fmt.Sprintf(`{"id":"%s-1","type":"bug","status":"open","rig":"%s"}`, rig, rig))
	}
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, strings.Join(dump, "\n")+"\n")
		return err
	}
	stories := &countedStories{}
	for rig, groups := range rigs {
		stories.stories = append(stories.stories, foldGroupsOf(rig, groups)...)
	}
	g.Stories = stories
	g.Mw = func(context.Context, ...string) (string, error) { return "", nil }
	return g
}

func TestTheSundayFoldsHoldEveryRigsWholeListWhereANightlyOneIsCut(t *testing.T) {
	g := foldGather(map[string]int{"lampas": 28, "millwright": 12, "septuagint": 6})
	whole := len(foldList("lampas", 28))
	if whole < 33_000 || whole > 37_000 {
		t.Fatalf("the fixture's lampas list is %d bytes, want about 35,000", whole)
	}

	sunday, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-13", Deep: true})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(sunday)[application.SleepFoldsFile]
	if part.Cut != "" || strings.Contains(part.Text, "mw cut this") {
		t.Errorf("the Sunday folds are cut (%d of %d bytes): %s", len(part.Text), part.Budget, part.Cut)
	}
	for _, rig := range []string{"lampas", "millwright", "septuagint"} {
		if !strings.Contains(part.Text, foldList(rig, map[string]int{"lampas": 28, "millwright": 12, "septuagint": 6}[rig])) {
			t.Errorf("the Sunday folds lack %s's whole list", rig)
		}
	}

	nightly, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-12"})
	if err != nil {
		t.Fatal(err)
	}
	part = partsByFile(nightly)[application.SleepFoldsFile]
	if part.Budget != 12_000 || len(part.Text) > 12_000 || !strings.Contains(part.Text, "(mw cut this list") {
		t.Errorf("the nightly folds are %d bytes of %d, cut %q: want them cut at 12,000", len(part.Text), part.Budget, part.Cut)
	}
}

func TestTheSundayStuckPartHoldsItsWholeListWhereANightlyOneIsCut(t *testing.T) {
	g := gatherFixture()
	roots := strings.Repeat("mw-a.9 (iced): 3 behind: mw-a.1 mw-a.2 mw-a.3\n", 300) // about 14,000 bytes
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "stuck" {
			return roots, nil
		}
		return "", nil
	}
	sunday, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-13", Deep: true})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(sunday)[application.SleepStuckFile]
	if part.Cut != "" || !strings.Contains(part.Text, roots) {
		t.Errorf("the Sunday stuck part is cut (%d of %d bytes): %s", len(part.Text), part.Budget, part.Cut)
	}
	nightly, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-12"})
	if err != nil {
		t.Fatal(err)
	}
	if part := partsByFile(nightly)[application.SleepStuckFile]; part.Cut == "" || len(part.Text) > 6_000 {
		t.Errorf("the nightly stuck part is %d bytes, cut %q: want it cut at 6,000", len(part.Text), part.Cut)
	}
}

// heldDump is a dump of open beads and of held ones, each with a description of
// 500 characters whose first 160 are its own reason.
func heldDump(open, held int) (dump string, reasons map[string]string) {
	reasons = map[string]string{}
	var b strings.Builder
	for i := 0; i < open; i++ {
		fmt.Fprintf(&b, `{"id":"mw-o.%d","title":"Open bead number %d, said in a line","type":"task","status":"open","priority":%d,"labels":["x"],"rig":"alpha","size":"S","parent":"mw-o","created":"2026-10-01T00:00:00Z","updated":"2026-10-15T00:00:00Z","days_since_update":%d,"ready":false,"days_ready":0,"deps":["mw-o.1"],"dependents":["mw-o.2"],"description":"%s"}`+"\n",
			i, i, i%5, i%9, strings.Repeat("o", 500))
	}
	for i := 0; i < held; i++ {
		id := fmt.Sprintf("mw-h.%d", i)
		reason := fmt.Sprintf("Held until the Kestrel path %d is decided by him; %s", i, strings.Repeat("because. ", 20))[:160]
		reasons[id] = reason
		fmt.Fprintf(&b, `{"id":"%s","title":"Held bead number %d","type":"task","status":"deferred","priority":2,"labels":["x"],"rig":"alpha","size":"S","parent":"mw-h","days_since_update":3,"deps":[],"dependents":[],"description":"%s%s"}`+"\n",
			id, i, reason, strings.Repeat("z", 340))
	}
	return b.String(), reasons
}

func TestAHeldBeadKeepsItsReasonAtEveryStepTheSundayDumpIsCompactedTo(t *testing.T) {
	steps := map[string]int{
		"descriptions cut to 160 characters": 0, "descriptions cut to 80 characters": 0, "descriptions cut to 0 characters": 0,
		"titles kept": 0, "most urgent beads": 0,
	}
	for _, open := range []int{300, 400, 500, 600, 750, 900, 1000, 1100, 1200, 1300, 1500} {
		dump, reasons := heldDump(open, 13)
		g := gatherFixture()
		g.Dump = func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, dump); return err }
		bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-13", Deep: true})
		if err != nil {
			t.Fatal(err)
		}
		part := partsByFile(bundle)[application.SleepTriageFile]
		for step := range steps {
			if strings.Contains(part.Cut, step) {
				steps[step]++
			}
		}
		if len(part.Text) > part.Budget {
			t.Errorf("%d open beads: the dump is %d bytes, over its budget of %d", open, len(part.Text), part.Budget)
		}
		found := 0
		for _, line := range strings.Split(strings.TrimSpace(part.Text), "\n") {
			var bead struct{ ID, Status, Description string }
			if err := json.Unmarshal([]byte(line), &bead); err != nil || bead.Status != "deferred" {
				continue
			}
			found++
			if !strings.HasPrefix(bead.Description, reasons[bead.ID]) {
				t.Errorf("%d open beads (%.60s): %s keeps %q, want its reason", open, part.Cut, bead.ID, bead.Description)
				break
			}
		}
		if found != 13 {
			t.Errorf("%d open beads (%s): the dump keeps %d of 13 held beads", open, part.Cut, found)
		}
	}
	for step, n := range steps {
		if n == 0 {
			t.Errorf("no dump reached the step %q: widen the sizes this test tries (%v)", step, steps)
		}
	}
}

func TestANightlyDumpIsCompactedAsItWasWhateverTheBeadsStatus(t *testing.T) {
	dump, _ := heldDump(300, 13)
	g := gatherFixture()
	g.Dump = func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, dump); return err }
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-12"})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(bundle)[application.SleepTriageFile]
	if len(part.Text) > part.Budget {
		t.Errorf("the nightly dump is %d bytes, over its budget of %d", len(part.Text), part.Budget)
	}
	if strings.Contains(part.Cut, "titles kept") {
		t.Errorf("the nightly dump took the Sunday's step: %s", part.Cut)
	}
}

func gitLogGather(log string) application.SleepGather {
	g := gatherFixture()
	g.Rigs = map[string]string{"alpha": "/rigs/alpha"}
	g.Git = func(context.Context, string, int) (string, error) { return log, nil }
	return g
}

func TestTheSundayGitLogLeavesOutTheVersionCommitsAndAnyOtherCommitStays(t *testing.T) {
	log := "a1b2c3d 2026-12-13 Version 0.7.614 (batch 976 of lampas)\n" +
		"b2c3d4e 2026-12-13 land: a story (mw-x.1)\n" +
		"c3d4e5f 2026-12-12 Version 0.7.613 (batch 975 of lampas)\n" +
		"d4e5f60 2026-12-12 fix a Version label that reads wrong\n" +
		"e5f6071 2026-12-11 Versioned config: a commit that is not a version commit\n"
	g := gitLogGather(log)

	sunday, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-13", Deep: true})
	if err != nil {
		t.Fatal(err)
	}
	part := partsByFile(sunday)[application.SleepGitFile]
	for _, line := range strings.Split(part.Text, "\n") {
		if fields := strings.SplitN(line, " ", 3); len(fields) == 3 && strings.HasPrefix(fields[2], "Version ") {
			t.Errorf("the Sunday git log keeps a version commit: %q", line)
		}
	}
	for _, want := range []string{"land: a story (mw-x.1)", "fix a Version label that reads wrong", "Versioned config: a commit that is not"} {
		if !strings.Contains(part.Text, want) {
			t.Errorf("the Sunday git log lost %q:\n%s", want, part.Text)
		}
	}

	nightly, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-12"})
	if err != nil {
		t.Fatal(err)
	}
	if got := partsByFile(nightly)[application.SleepGitFile].Text; got != "## alpha\n"+log {
		t.Errorf("the nightly git log is changed:\n%s", got)
	}
	if w, n := application.SleepBudgetFor(true, application.SleepGitFile), application.SleepBudgetFor(false, application.SleepGitFile); w != n || n != 20_000 {
		t.Errorf("the git log's budgets are %d weekly and %d nightly, want both 20,000", w, n)
	}
}

func TestARigWhoseCommitsWereAllVersionCommitsHasNoCommitOnTheSunday(t *testing.T) {
	g := gitLogGather("a1b2c3d 2026-12-13 Version 0.7.614 (batch 976 of lampas)\nc3d4e5f 2026-12-12 Version 0.7.613 (batch 975 of lampas)\n")
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-12-13", Deep: true})
	if err != nil {
		t.Fatal(err)
	}
	got := partsByFile(bundle)[application.SleepGitFile].Text
	if !strings.Contains(got, "## alpha\n(no commit in 10 days") || strings.Contains(got, "Version 0.7") {
		t.Errorf("the Sunday git log of a rig with only version commits:\n%s", got)
	}
}

// countedStories is the tracker the folds are read from: it counts the reads.
type countedStories struct {
	application.TesterStories
	stories []application.StoryDetail
	err     error
	reads   int
}

func (c *countedStories) StoriesSince(context.Context, time.Time) ([]application.StoryDetail, error) {
	c.reads++
	return c.stories, c.err
}

// foldBugs are n open bugs of rig whose titles name screen.
func foldBugs(rig, screen string, n int) []application.StoryDetail {
	var out []application.StoryDetail
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("%s-%s-%d", rig, strings.ReplaceAll(screen, " ", "-"), i)
		out = append(out, application.StoryDetail{
			Story:    domain.Story{ID: id, Title: fmt.Sprintf("[bug] %s: %s: fault %d", rig, screen, i)},
			Status:   application.StatusOpen,
			Labels:   []string{application.LabelBug},
			Defaults: domain.Path{Rig: rig},
		})
	}
	return out
}

// The folds of every rig come from one read of the tracker, and hold the groups
// mw fold <rig> prints (mw-gq6.2124).
func TestTheFoldsOfEveryRigComeFromOneReadAndSayWhatMwFoldPrints(t *testing.T) {
	g := gatherFixture()
	rigs := []string{"alpha", "lampas", "millwright"}
	var stories []application.StoryDetail
	var dump strings.Builder
	for _, rig := range rigs {
		bugs := foldBugs(rig, rig+" Review", 3)
		// a bug with no screen in its title is grouped by its files' directory
		for i := 0; i < 3; i++ {
			bugs = append(bugs, application.StoryDetail{
				Story:  domain.Story{ID: fmt.Sprintf("%s-dir-%d", rig, i), Title: fmt.Sprintf("[bug] fault %d", i), Overrides: domain.Path{Rig: rig, Files: "src/a.go"}},
				Status: application.StatusHeld,
				Labels: []string{application.LabelBug},
			})
		}
		stories = append(stories, bugs...)
		fmt.Fprintf(&dump, `{"id":"%s-1","type":"bug","status":"open","rig":"%s"}`+"\n", rig, rig)
	}
	g.Dump = func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, dump.String()); return err }
	tracker := &countedStories{stories: stories}
	g.Stories = tracker
	var ran []string
	g.Mw = func(_ context.Context, args ...string) (string, error) {
		ran = append(ran, args[0])
		return "", nil
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	if tracker.reads != 1 {
		t.Errorf("the folds read the tracker %d times, want once", tracker.reads)
	}
	if slices.Contains(ran, "fold") {
		t.Errorf("mw fold was run: %v", ran)
	}
	got := partsByFile(bundle)[application.SleepFoldsFile].Text
	for _, rig := range rigs {
		var printed strings.Builder
		if _, err := (application.Fold{Tracker: &countedStories{stories: stories}, Rig: rig, Out: &printed}).Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(printed.String(), "dir:src") {
			t.Fatalf("the fixture has no directory group:\n%s", printed.String())
		}
		if !strings.Contains(got, "## "+rig+"\n"+printed.String()) {
			t.Errorf("folds of %s differ from mw fold's:\n%s\nfolds:\n%s", rig, printed.String(), got)
		}
	}
}

// A dump mw cut lacks beads that are not new: the diff says the dump was cut,
// and lists as new only a bead created after it (mw-gq6.2124).
func TestTheDiffAgainstACutDumpCallsNoBeadNewForBeingCutFromIt(t *testing.T) {
	cutLine := "(mw cut this part: it was 90,000 bytes (999 beads), compacted to the 1 most urgent beads)\n"
	g := gatherFixture()
	g.Earlier = earlierDump{
		name: "plans/sleep-2026-10-15/triage.jsonl",
		text: `{"id":"mw-a.1","type":"task","status":"open","priority":3}` + "\n" + cutLine,
		ok:   true,
	}
	g.Dump = func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, strings.Join([]string{
			`{"id":"mw-a.1","type":"task","status":"open","priority":1,"created":"2026-10-01T00:00:00Z"}`,
			`{"id":"mw-old.2","type":"task","status":"open","priority":2,"created":"2026-10-02T00:00:00Z"}`,
			`{"id":"mw-old.3","type":"task","status":"open","priority":2,"created":"2026-10-15T01:00:00Z"}`,
			`{"id":"mw-new.4","type":"task","status":"open","priority":2,"created":"2026-10-16T01:00:00Z"}`,
		}, "\n")+"\n")
		return err
	}
	bundle, err := g.Gather(context.Background(), application.SleepWindow{Date: "2026-10-16"})
	if err != nil {
		t.Fatal(err)
	}
	diff := partsByFile(bundle)[application.SleepDiffFile].Text
	if strings.Contains(diff, "mw-old.") {
		t.Errorf("a bead the cut dump lacked is called new:\n%s", diff)
	}
	for _, want := range []string{"New (1)\n  mw-new.4\n", "priority P3 -> P1"} {
		if !strings.Contains(diff, want) {
			t.Errorf("the diff lacks %q:\n%s", want, diff)
		}
	}
	said := 0
	for _, line := range strings.Split(diff, "\n") {
		if strings.Contains(line, "was cut") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the diff says the earlier dump was cut on %d lines, want one:\n%s", said, diff)
	}
}
