package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// aLedgerLine is the line these tests write, with whatever a test changes.
func aLedgerLine(change func(*application.LedgerLine)) application.LedgerLine {
	line := application.LedgerLine{
		When:    time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC),
		StoryID: "mw-gq6.8",
		Title:   "mw next: close out a finished story",
		Outcome: "landed on main (fast-forward, abc123def456), 6 commits",
		Path:    domain.Path{Model: domain.ModelOpus, Effort: domain.EffortHigh},
		Result: application.SessionResult{
			SessionID: "s-1", Turns: 37, CostUSD: 4.21, Duration: 28 * time.Minute,
			Fuel: application.Fuel{Input: 1200, Output: 18000, CacheRead: 280000, CacheWrite: 12000},
		},
		Notes: []string{"dispatched by mw on vps", "session s-1"},
	}
	if change != nil {
		change(&line)
	}
	return line
}

func TestALedgerLineIsOneRowOfTheLedgersTable(t *testing.T) {
	line := aLedgerLine(nil).String()

	if strings.Contains(line, "\n") {
		t.Fatalf("expected one line, got:\n%s", line)
	}
	cells := strings.Split(strings.Trim(line, "|"), " | ")
	if len(cells) != 6 {
		t.Fatalf("expected the ledger's six columns, got %d in %q", len(cells), line)
	}
	for i, want := range []string{
		"2026-09-18",
		"mw next: close out a finished story (mw-gq6.8)",
		"landed on main",
		"opus/high",
		"311,200 tokens",
		"dispatched by mw on vps; session s-1",
	} {
		if !strings.Contains(cells[i], want) {
			t.Errorf("expected column %d to hold %q, got %q", i+1, want, cells[i])
		}
	}
}

func TestALedgerLineCannotBreakTheTableItLandsIn(t *testing.T) {
	line := aLedgerLine(func(l *application.LedgerLine) {
		l.Title = "a story | with a bar"
		l.Outcome = "not landed: the tests fail\nand here is the output"
	}).String()

	switch {
	case strings.Contains(line, "\n"):
		t.Errorf("expected the newline to be flattened, got:\n%s", line)
	case !strings.Contains(line, `a story \| with a bar`):
		t.Errorf("expected the bar in the title to be escaped, got %q", line)
	case strings.Count(line, " | ") != 5:
		t.Errorf("expected exactly six columns, got %q", line)
	}
}

func TestParseLedgerRowReadsBackWhatALedgerLineWrote(t *testing.T) {
	line := aLedgerLine(nil).String()

	row, ok := application.ParseLedgerRow(line)
	if !ok {
		t.Fatalf("expected %q to parse", line)
	}
	if row.Date != "2026-09-18" {
		t.Errorf("expected the date column, got %q", row.Date)
	}
	if row.Tokens != 311200 {
		t.Errorf("expected the token total off the fuel column, got %d", row.Tokens)
	}
}

// A Tester's fuel is read off the line its close-out wrote from the result,
// cost and all, never off what the session said it spent (mw-2zh33g.12).
func TestParseLedgerLineReadsBackTheTokensAndTheCostALedgerLineWrote(t *testing.T) {
	entry, ok := application.ParseLedgerLine(aLedgerLine(nil).String())
	if !ok || entry.Tokens != 311200 || entry.CostUSD != 4.21 {
		t.Errorf("expected 311,200 tokens and $4.21 read back, got %+v", entry)
	}

	free, _ := application.ParseLedgerLine(aLedgerLine(func(l *application.LedgerLine) { l.Result.CostUSD = 0 }).String())
	charged, _ := application.ParseLedgerLine(aLedgerLine(func(l *application.LedgerLine) { l.FuelCharged = true }).String())
	if free.CostUSD != 0 || charged.CostUSD != 0 || charged.Tokens != 0 {
		t.Errorf("expected no cost off a line that names none, got %+v and %+v", free, charged)
	}
}

func TestParseLedgerRowIsFalseForALineThatIsNotOneOfData(t *testing.T) {
	for _, line := range []string{
		"",
		"# Builder — ledger",
		"| date | story | outcome | model/effort | fuel | notes |",
		"|---|---|---|---|---|---|",
		"not a table row at all",
	} {
		if _, ok := application.ParseLedgerRow(line); ok {
			t.Errorf("expected %q not to parse as a data row", line)
		}
	}
}

func TestALedgerLineSaysWhatItDoesNotKnow(t *testing.T) {
	line := aLedgerLine(func(l *application.LedgerLine) {
		l.Path = domain.Path{}
		l.Title = ""
		l.Notes = nil
	}).String()

	switch {
	case !strings.Contains(line, "unknown"):
		t.Errorf("expected a path with no model to read as unknown, got %q", line)
	case !strings.Contains(line, "mw-gq6.8"):
		t.Errorf("expected a story with no title to be named by its id, got %q", line)
	case !strings.Contains(line, "—"):
		t.Errorf("expected an empty column to be filled rather than left blank, got %q", line)
	}
}

func TestALedgerLineForFuelAlreadyChargedCarriesNoTokenFigure(t *testing.T) {
	line := aLedgerLine(func(l *application.LedgerLine) {
		l.FuelCharged = true
	}).String()

	switch {
	case !strings.Contains(line, "already charged"):
		t.Errorf("expected the fuel column to say the fuel was charged already, got %q", line)
	case strings.Contains(line, "311,200"), strings.Contains(line, "tokens"), strings.Contains(line, "$4.21"):
		t.Errorf("expected no figure that a report would add again, got %q", line)
	case !strings.Contains(line, "session s-1"):
		t.Errorf("expected the line to still name the session it is about, got %q", line)
	}
	if row, ok := application.ParseLedgerRow(line); ok {
		t.Errorf("expected no fuel to read back off the line, got %d tokens", row.Tokens)
	}
}

func TestALedgerChargesASessionWhenALineCarriesItsFuelAndNamesIt(t *testing.T) {
	charged := aLedgerLine(nil).String()

	if !application.LedgerChargesSession(charged, "s-1") {
		t.Errorf("expected %q to charge session s-1", charged)
	}
	if application.LedgerChargesSession(charged, "s-10") || application.LedgerChargesSession(charged, "s") {
		t.Errorf("expected the session to be matched whole, not by prefix, in %q", charged)
	}
	if application.LedgerChargesSession(charged, "") {
		t.Errorf("expected no session at all never to be charged already")
	}
}

func TestALineThatOnlyPointsAtChargedFuelDoesNotChargeItAgain(t *testing.T) {
	pointer := aLedgerLine(func(l *application.LedgerLine) { l.FuelCharged = true }).String()

	if application.LedgerChargesSession(pointer, "s-1") {
		t.Errorf("expected %q not to count as the line that charged the session", pointer)
	}
}

func TestASessionRefusedAndThenLandedIsChargedOnce(t *testing.T) {
	refused := aLedgerLine(func(l *application.LedgerLine) {
		l.Outcome = "not landed: the rig's tests fail"
	}).String()
	ledger := []string{
		"| date | story | outcome | model/effort | fuel | notes |",
		"|---|---|---|---|---|---|",
		refused,
	}

	landed := aLedgerLine(func(l *application.LedgerLine) {
		for _, line := range ledger {
			l.FuelCharged = l.FuelCharged || application.LedgerChargesSession(line, l.Result.SessionID)
		}
	})
	ledger = append(ledger, landed.String())

	if !strings.Contains(ledger[3], "landed on main") {
		t.Fatalf("expected the second line to carry the second outcome, got %q", ledger[3])
	}
	total := 0
	for _, line := range ledger {
		if row, ok := application.ParseLedgerRow(line); ok {
			total += row.Tokens
		}
	}
	if total != 311200 {
		t.Errorf("expected the session's fuel counted once, got %d tokens across the ledger", total)
	}
}

func TestALedgerLineLandsAStoryOnlyWhenItsOutcomeSaysLanded(t *testing.T) {
	landed := aLedgerLine(nil).String()
	refused := aLedgerLine(func(l *application.LedgerLine) {
		l.Outcome = "not landed: the rig's tests fail"
	}).String()

	if !application.LedgerLandsStory(landed, "mw-gq6.8") {
		t.Errorf("a line whose outcome is landed should land mw-gq6.8: %s", landed)
	}
	if application.LedgerLandsStory(refused, "mw-gq6.8") {
		t.Errorf("a line whose outcome is not landed should not land mw-gq6.8: %s", refused)
	}
	if application.LedgerLandsStory(landed, "mw-gq6.80") {
		t.Errorf("a line for mw-gq6.8 should not land mw-gq6.80: %s", landed)
	}
}

func TestALineNotLandedForAReasonCodeDoesNotLandTheStory(t *testing.T) {
	for _, code := range []application.Reason{
		application.ReasonTestsFail, application.ReasonSignedCommit, application.ReasonNoResult, application.ReasonLandingFailed,
	} {
		line := aLedgerLine(func(l *application.LedgerLine) {
			l.Outcome = application.NotLanded(code, "something was refused\nover two lines")
		}).String()

		if !strings.Contains(line, "not landed ("+string(code)+"): something was refused") {
			t.Errorf("expected the outcome to start with the reason code %s, got %s", code, line)
		}
		if application.LedgerLandsStory(line, "mw-gq6.8") {
			t.Errorf("a line not landed for %s should not land mw-gq6.8: %s", code, line)
		}
		if !application.LedgerNamesStory(line, "mw-gq6.8") {
			t.Errorf("a line not landed for %s should still name mw-gq6.8: %s", code, line)
		}
	}
}

func TestALandedLineStillLandsTheStoryBesideRefusedOnesOfEitherKind(t *testing.T) {
	old := aLedgerLine(func(l *application.LedgerLine) { l.Outcome = "not landed: the rig's tests fail" }).String()
	coded := aLedgerLine(func(l *application.LedgerLine) {
		l.Outcome = application.NotLanded(application.ReasonSignedCommit, "a commit is signed")
	}).String()
	landed := aLedgerLine(nil).String()

	landsIt := 0
	for _, line := range []string{old, coded, landed} {
		if application.LedgerLandsStory(line, "mw-gq6.8") {
			landsIt++
		}
	}
	if landsIt != 1 {
		t.Errorf("expected exactly the landed line among an old refusal, a coded one and a landing to land the story, %d did", landsIt)
	}
}

// mw-gq6.1969: Next.ledger appends no refusal line whose cause is unset: it
// names the cause from the kind of the refusal, or refuses the write with the kind.
func TestLedgerRefusesALineWithNoCause(t *testing.T) {
	ctx := context.Background()
	next, tracker, _ := aNextWithNothingToLand(t)

	// A kind with no place in the table has no class to name.
	err := next.LedgerForTest(ctx, "mw-x.1", application.NotLanded("a-kind-with-no-row", "something"))
	if err == nil || !strings.Contains(err.Error(), "a-kind-with-no-row") {
		t.Fatalf("expected the write refused with the kind, got %v", err)
	}
	if lines, _ := next.Vault.ReadLedger(ctx, "builder"); len(lines) != 0 {
		t.Errorf("expected no line appended, got %q", lines)
	}

	// A kind with a class is named, and its line is written.
	if err := next.LedgerForTest(ctx, "mw-x.1", application.NotLanded(application.ReasonHostBusy, "busy")); err != nil {
		t.Fatal(err)
	}
	detail := causeOf(t, tracker, "mw-x.1")
	if detail.Cause != application.CauseTooling || detail.CauseWhy != application.InferredCausePrefix+"host-busy" {
		t.Errorf("expected tooling named from the kind, got %q (%q)", detail.Cause, detail.CauseWhy)
	}
	if lines, _ := next.Vault.ReadLedger(ctx, "builder"); len(lines) != 1 || !strings.Contains(lines[0], "not landed (host-busy)") {
		t.Errorf("expected the refusal line appended, got %q", lines)
	}

	// A cause a hand named is kept, and a line that is not a refusal needs none.
	next, tracker, _ = aNextWithNothingToLand(t)
	mustDo(t, tracker.SetStoryMetadata(ctx, "mw-x.1", map[string]string{application.CauseField: "test", application.CauseWhyField: "flaky"}))
	if err := next.LedgerForTest(ctx, "mw-x.1", application.NotLanded(application.ReasonOpenSteps, "open")); err != nil {
		t.Fatal(err)
	}
	if detail := causeOf(t, tracker, "mw-x.1"); detail.Cause != "test" || detail.CauseWhy != "flaky" {
		t.Errorf("expected the named cause kept, got %q (%q)", detail.Cause, detail.CauseWhy)
	}
	if err := next.LedgerForTest(ctx, "mw-x.1", "landed on main"); err != nil {
		t.Errorf("expected a landed line written with no cause, got %v", err)
	}
}
