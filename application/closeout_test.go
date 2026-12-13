package application_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestNudgeSaysNothingOfAStoryWhoseCloseOutIsRunning(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story being landed", "vps")
	claim(t, tracker, "mw-gq6.30", 108*time.Minute)
	marks := apptest.NewFakeCloseOutMarks()
	_ = marks.Write(context.Background(), application.CloseOutMark{Story: "mw-gq6.30", Since: statusNow.Add(-21 * time.Minute), Calming: true})

	clauses := nudgeReport(t, tracker, application.Nudge{CloseOuts: marks})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story being closed out, got %+v", clauses)
	}
}

func TestNudgeStillNamesAStoryWhoseSessionEndedWithNoCloseOutRunning(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story nobody is closing", "vps")
	storyOn(t, tracker, "mw-gq6.31", "A story being landed", "vps")
	claim(t, tracker, "mw-gq6.30", 108*time.Minute)
	claim(t, tracker, "mw-gq6.31", 108*time.Minute)
	marks := apptest.NewFakeCloseOutMarks()
	_ = marks.Write(context.Background(), application.CloseOutMark{Story: "mw-gq6.31", Since: statusNow.Add(-5 * time.Minute)})

	clauses := nudgeReport(t, tracker, application.Nudge{CloseOuts: marks})

	if len(clauses) != 1 || clauses[0].Key != "mw-gq6.30" {
		t.Fatalf("expected only the story with no close-out named, got %+v", clauses)
	}
}

func TestStatusShowsHowLongAStoryHasBeenClosingOutAndThatItWaitsForCalm(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story being landed", "vps")
	storyOn(t, tracker, "mw-gq6.31", "A story waiting for calm", "vps")
	claim(t, tracker, "mw-gq6.30", 108*time.Minute)
	claim(t, tracker, "mw-gq6.31", 108*time.Minute)
	marks := apptest.NewFakeCloseOutMarks()
	_ = marks.Write(context.Background(), application.CloseOutMark{Story: "mw-gq6.30", Since: statusNow.Add(-21 * time.Minute)})
	_ = marks.Write(context.Background(), application.CloseOutMark{Story: "mw-gq6.31", Since: statusNow.Add(-4 * time.Minute), Calming: true})

	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "vps", Seat: "builder",
		CloseOuts: marks, Now: func() time.Time { return statusNow },
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	printed := report.String()

	for _, want := range []string{"closing out 21m\n", "closing out 4m, waiting for calm"} {
		if !strings.Contains(printed, want) {
			t.Errorf("expected status to say %q, got:\n%s", want, printed)
		}
	}
}

func TestStatusSaysNothingOfClosingOutForAStoryWithNoCloseOutRunning(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story", "vps")
	claim(t, tracker, "mw-gq6.30", 108*time.Minute)

	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "vps", Seat: "builder",
		CloseOuts: apptest.NewFakeCloseOutMarks(), Now: func() time.Time { return statusNow },
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	if strings.Contains(report.String(), "closing out") {
		t.Fatalf("expected no closing-out line, got:\n%s", report.String())
	}
}

func TestACloseOutMarksItsStoryWhileItRunsAndWhileItWaitsForCalmAndClearsItAtTheEnd(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	marks := apptest.NewFakeCloseOutMarks()
	// While the close-out waits for calm, the mark must say so.
	var whileWaiting []application.CloseOutMark
	_, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{},
		Load:      &apptest.FakeHostLoad{Readings: []application.LoadReading{busy(), calm()}},
		LoadPoll:  30 * time.Second,
		LoadBound: 15 * time.Minute,
		LoadWait: func(context.Context, time.Duration) error {
			whileWaiting, _ = marks.Read(ctx)
			return nil
		},
		CloseOuts: marks,
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if err != nil {
		t.Fatalf("closing out: %v", err)
	}

	if len(whileWaiting) != 1 || whileWaiting[0].Story != "mw-x.1" || !whileWaiting[0].Calming {
		t.Errorf("expected a mark saying the close-out waits for calm while it waited, got %+v", whileWaiting)
	}
	if len(marks.Writes) < 3 || marks.Writes[0].Calming || marks.Writes[len(marks.Writes)-1].Calming {
		t.Errorf("expected the close-out marked running, then calming, then running again, got %+v", marks.Writes)
	}
	if left, _ := marks.Read(ctx); len(left) != 0 {
		t.Errorf("expected the mark cleared when the close-out ended, got %+v", left)
	}
}

func TestUnmetCriteriaNamesTheSentenceOfEveryPhraseBuildersUseForAnUnmetCriterion(t *testing.T) {
	for name, tc := range map[string]struct{ comment, want string }{
		"only in small part": {"AC1 and AC3 hold. AC2 and AC4 hold only in small part, because the kit does not fit.", "AC2 and AC4 hold only in small part"},
		"NOT RUN":            {"NOT VERIFIED\n\n• AC3 (mw grist eval 3 of 3 on today-drill): NOT RUN. eval reads main.", "AC3 (mw grist eval 3 of 3 on today-drill): NOT RUN"},
		"not met":            {"AC 3 NOT MET, measured by the Mayor.", "AC 3 NOT MET"},
		"not switched":       {"AC2: the flag is not switched on in the app.", "AC2: the flag is not switched on in the app"},
		"not done":           {"NOT DONE, AC4 (live proof):", "NOT DONE, AC4 (live proof)"},
		"held in part":       {"The acceptance criteria: AC6 is held in part.", "AC6 is held in part"},
	} {
		t.Run(name, func(t *testing.T) {
			got := application.UnmetCriteria(tc.comment)
			if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Fatalf("expected one sentence holding %q, got %q", tc.want, got)
			}
		})
	}
}

func TestUnmetCriteriaLeavesACommentWhereEveryCriterionHoldsAlone(t *testing.T) {
	for name, comment := range map[string]string{
		"all hold":               "AC1, AC2 and AC3 hold; each was run and passes.\n\nHOW TO CHECK IT, for the Governor:\n1. Look.",
		"phrase with no AC":      "The old test was not run red afterwards. Sweep of the bar: held in part.",
		"AC in another sentence": "AC1 holds. A second pass was not done because nothing changed.",
		"empty":                  "",
	} {
		t.Run(name, func(t *testing.T) {
			if got := application.UnmetCriteria(comment); len(got) != 0 {
				t.Fatalf("expected no unmet criterion, got %q", got)
			}
		})
	}
}

func TestUnmetCriteriaTellsAPhraseSaidFromOneOnlyNamed(t *testing.T) {
	for name, tc := range map[string]struct {
		comment string
		refused bool
	}{
		"partial refused":               {"AC2 holds only in part.", true},
		"not run refused":               {"AC4: NOT RUN", true},
		"not met refused":               {"AC3 is not met, measured by the Mayor.", true},
		"partial after an unrelated no": {"AC1 has no test, so it holds only in part.", true},
		"double quoted":                 {`AC3 holds, no "only in part" wording.`, false},
		"single quoted":                 {"AC2 holds, and the comment has no 'not met' sentence", false},
		"quoted without a negation":     {`AC2 holds, and the phrase "not run" is what the check looks for.`, false},
		"none after the colon":          {"AC4 not run: none. AC4 holds.", false},
		"none before":                   {"AC1: none not met, all hold.", false},
		"without":                       {"AC2 holds without any part not done.", false},
		"apostrophe is not a quote":     {"AC2 doesn't hold, it's not met", true},
		// A test list written 'case -> outcome (AC n)' names an expected outcome
		// of a met criterion (mw-gq6.1598).
		"test outcome not run":      {`4. fails far over and the host never calms -> not run (Err set, not a failed verdict), the error names "24.0 of 8" load (AC 4)`, false},
		"test outcome not met":      {"2. the gate is refused -> not met (AC 2)", false},
		"test outcome only in part": {"1. a half-done run -> only in part (AC 1)", false},
		"test outcome not done":     {"3. the retry is spent => not done (AC 3)", false},
		"test outcome not verified": {"5. the key is missing \u2192 not verified (AC 5)", false},
		"criterion before arrow":    {"AC 4 -> not run", true},
		// Plain prose naming what a test expects is no criterion unmet (mw-gq6.1652).
		"test expects not run":       {"test 4 expects not run (AC 4)", false},
		"test expects not met":       {"test 2 expects not met (AC 2)", false},
		"test expects only in part":  {"The case expects only in part (AC 1).", false},
		"test expects not done":      {"test 3 expects not done (AC 3)", false},
		"test expects not verified":  {"test 5 expects the key not verified (AC 5)", false},
		"test asserts not run":       {"test 4 asserts not run (AC 4)", false},
		"the test expected not run":  {"The first test expected not run (AC 4).", false},
		"criterion before expects":   {"AC 4 expects not run", true},
		"the phrase before the verb": {"AC 4 not run; the test expects a pass", true},
		"expects, then a real one":   {"test 4 expects not run (AC 4), and AC 2 was not run", true},
		"colon after the criterion":  {"AC 4: not run: this host has no age key", true},
		// A phrase whose last word is followed straight by a colon and a word
		// character is a label or key (run:queued), not the phrase (mw-gq6.1835).
		"label after not run":      {"AC1: application/batchconflictlanded_test.go (stub landing): a branch set aside for a conflict is handed back in the same landing (not run:queued, claim given back, comment left); passes.", false},
		"label after each phrase":  {"AC1 holds, tagged not met:x, not done:x, not verified:x, not switched:x, held in part:x, only in part:x.", false},
		"colon then space not run": {"AC 2 not run: the host was down", true},
		"label then a real phrase": {"AC 2 (state not run:queued) was not run", true},
	} {
		t.Run(name, func(t *testing.T) {
			got := application.UnmetCriteria(tc.comment)
			if tc.refused && len(got) != 1 {
				t.Fatalf("expected the refusal to fire, got %q", got)
			}
			if !tc.refused && len(got) != 0 {
				t.Fatalf("expected the comment to land, got %q", got)
			}
		})
	}
}

func TestUnmetCriterionPhrasesEachSayWhereTheyWereSeen(t *testing.T) {
	if len(application.UnmetCriterionPhrases) == 0 {
		t.Fatal("expected a list of phrases")
	}
	for _, p := range application.UnmetCriterionPhrases {
		if p.Phrase == "" || p.Source == "" {
			t.Errorf("expected every phrase to have its source, got %+v", p)
		}
	}
}

// A quoted span wrapped across a line break is masked whole, so the test case a
// comment quotes is not read as a criterion said unmet (mw-gq6.1842).
func TestSaysUnmetMasksAQuotedSpanWrappedAcrossALine(t *testing.T) {
	for name, tc := range map[string]struct {
		comment string
		refused bool
	}{
		"wrapped quote":                  {"AC 3 holds; its test case 'AC 3 NOT met:queued; AC 4\nNOT met' passes after.", false},
		"wrapped quote, marker split":    {"AC 3 holds; its test case 'AC 3 NOT met:queued; AC 4 NOT\nmet' passes after.", false},
		"the quote on one line":          {"AC 3 holds; its test case 'AC 3 NOT met:queued; AC 4 NOT met' passes after.", false},
		"unquoted on its own line":       {"AC 3 holds; its case 'AC 4 NOT met:queued; AC 4\nNOT met' passes.\nAC 4 NOT met", true},
		"apostrophe before a blank line": {"It was 'odd.\n\nAC 2 NOT met\n\nthe end' of it.", true},
	} {
		t.Run(name, func(t *testing.T) {
			got := application.UnmetCriteria(tc.comment)
			if tc.refused && len(got) != 1 {
				t.Fatalf("expected one refusal, got %q", got)
			}
			if !tc.refused && len(got) != 0 {
				t.Fatalf("expected the comment to land, got %q", got)
			}
		})
	}
}

// mw-gq6.1940: on the Laptop the host's gate lock was free for 25 minutes while
// four tickets waited, each waiter waiting for another, and mw status called each
// close-out 'waiting for calm'. A queue whose lock is free while its head has
// waited long is named stalled, with the head ticket's holder.
func TestStatusNamesAStalledGateQueueAndNotWaitingForCalm(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.31", "A story waiting for the gate", "vps")
	claim(t, tracker, "mw-gq6.31", 108*time.Minute)
	marks := apptest.NewFakeCloseOutMarks()
	_ = marks.Write(context.Background(), application.CloseOutMark{Story: "mw-gq6.31", Since: statusNow.Add(-26 * time.Minute), Calming: true})

	report, err := application.Status{
		Tracker: tracker, Notes: tracker, Host: "vps", Seat: "builder",
		CloseOuts: marks, Now: func() time.Time { return statusNow },
		GateStalled: func() string { return "mw next mw-gq6.1935" },
	}.Run(context.Background())
	if err != nil {
		t.Fatalf("reading status: %v", err)
	}
	printed := report.String()

	for _, want := range []string{"closing out 26m, gate queue stalled: mw next mw-gq6.1935\n", "host: gate queue stalled: mw next mw-gq6.1935"} {
		if !strings.Contains(printed, want) {
			t.Errorf("expected status to say %q, got:\n%s", want, printed)
		}
	}
	if strings.Contains(printed, "waiting for calm") {
		t.Errorf("expected no 'waiting for calm' for a stalled gate queue, got:\n%s", printed)
	}
}

const unmetNotDoneAcceptance = "1. The first holds.\n2. The second holds.\n3. The third holds.\n4. The fourth holds."

// A 'Not done:' sentence that names no criterion of the story's acceptance by
// number is work outside it, not a criterion unmet (mw-gq6.1985).
func TestUnmetNotDoneOutsideAcceptance(t *testing.T) {
	for name, comment := range map[string]string{
		"acceptance criteria text": "AC 1-4 are met.\nNot done: the fold's acceptance criteria must still name each id (a Mayor's text), and mw file does not check that the member ids exist.",
		"an id check":              "AC 1, 2, 3 and 4 hold.\nNot done: the id check, outside this story.",
	} {
		t.Run(name, func(t *testing.T) {
			unmet, _ := application.UnmetCriteriaAfterHandoff(comment, unmetNotDoneAcceptance)
			if len(unmet) != 0 {
				t.Fatalf("expected no unmet criterion, got %q", unmet)
			}
		})
	}
}

// 'AC 3 not done' of an acceptance with a criterion 3 is still unmet.
func TestUnmetNotDoneNamesAC(t *testing.T) {
	for name, comment := range map[string]string{
		"AC 3 not done":                  "AC 1, 2 and 4 hold. AC 3 not done.",
		"Not done: AC3":                  "Not done: AC3 (live proof).",
		"an AC the acceptance lacks":     "Not done: AC 9, an id check.",
		"outside text beside a real one": "Not done: an id check outside the story, and AC 2.",
		"not met beside outside text":    "Not done: the acceptance criteria text. AC 3 NOT met.",
	} {
		t.Run(name, func(t *testing.T) {
			unmet, _ := application.UnmetCriteriaAfterHandoff(comment, unmetNotDoneAcceptance)
			if len(unmet) == 0 {
				t.Fatalf("expected the criterion to stand unmet, got none")
			}
		})
	}
	// With no numbered acceptance to check against, the sentence stands as said.
	if unmet, _ := application.UnmetCriteriaAfterHandoff("AC 3 not done.", ""); len(unmet) != 1 {
		t.Fatalf("expected AC 3 not done to stand against an acceptance with no numbers, got %q", unmet)
	}
}
