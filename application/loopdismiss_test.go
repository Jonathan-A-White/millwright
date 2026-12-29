package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// dismissVault is the ledger as mw loop dismiss uses it: read, rewritten whole,
// committed and pushed.
type dismissVault struct {
	ledgerVault
	pushed int
	// commitErr and pushErr, when set, are what a commit and a push fail with.
	commitErr, pushErr error
}

func (v *dismissVault) Commit(ctx context.Context, message string, paths []string) ([]string, error) {
	if v.commitErr != nil {
		return nil, v.commitErr
	}
	return v.ledgerVault.Commit(ctx, message, paths)
}

func (v *dismissVault) Push(context.Context) (int, error) {
	v.pushed++
	if v.pushErr != nil {
		return 0, v.pushErr
	}
	return 1, nil
}

func (v *dismissVault) written1() string { return v.written["improvements/ledger.jsonl"] }

// ideaLine is a ledger line of the fixture with a title and any extra JSON fields.
func ideaLine(id, title, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"id":"` + id + `","title":"` + title + `","expect":"Expect: refusals down","quality":"up","his_time":"up","fuel":"up","speed":"up","compounds":true,"size":"S"` + extra + "}\n"
}

func TestLoopBriefDropsDecidedIdeas(t *testing.T) {
	ledger := ideaLine("a", "Weekly demo card", `"decided":"landed as mw-x.9","dismissed":"2026-11-20"`) +
		ideaLine("b", "Turn cap by size", `"bead":"mw-y.1","dismissed":"2026-11-21"`) +
		ideaLine("c", "Cache the gate", "") +
		ideaLine("d", "  weekly DEMO card ", "") + // a later night's same title
		ideaLine("e", "Weekly demo cards", "") // a different title: shown

	t.Run("brief", func(t *testing.T) {
		in := loopFixture()
		in.Ideas = nil
		entries, err := application.ParseSleepLedger(ledger)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			in.Ideas = append(in.Ideas, application.ImprovementIdea{Title: e.Title, Expect: e.Expect, Bead: e.Bead,
				Decided: e.Decided, Dismissed: e.Dismissed})
		}
		brief := application.ReadLoopBrief(in)
		text := brief.String()
		section := text[strings.Index(text, "IDEAS"):strings.Index(text, "SHARE")]
		if strings.Contains(section, "Turn cap") || strings.Contains(section, "landed as") || strings.Contains(strings.ToLower(section), "weekly demo card —") {
			t.Errorf("a decided or filed idea is listed:\n%s", section)
		}
		for _, want := range []string{"Cache the gate", "Weekly demo cards", "3 ideas dropped as filed or decided"} {
			if !strings.Contains(section, want) {
				t.Errorf("IDEAS lacks %q:\n%s", want, section)
			}
		}
		if strings.Count(section, "dropped as filed or decided") != 1 {
			t.Errorf("want one line saying how many were dropped:\n%s", section)
		}
		if brief.Ideas.Dropped != 3 || len(brief.Ideas.Unfiled) != 2 {
			t.Errorf("dropped %d, unfiled %+v", brief.Ideas.Dropped, brief.Ideas.Unfiled)
		}
	})

	t.Run("rank", func(t *testing.T) {
		out := rankOf(t, ledger, 0, false)
		if strings.Contains(out, "Turn cap") || strings.Contains(out, "demo card  ") || strings.Count(out, "\n") != 3 { // two ideas and the ranking stamp
			t.Errorf("rank lists a decided idea:\n%s", out)
		}
		if !strings.Contains(out, "1. Cache the gate") || !strings.Contains(out, "Weekly demo cards") {
			t.Errorf("rank lacks an open idea:\n%s", out)
		}
		if !strings.Contains(out, "ranking "+stampOf(t, ledger)) {
			t.Errorf("rank does not print the ranking stamp:\n%s", out)
		}
	})
}

// stampOf is the ranking stamp mw loop rank prints for the ledger as it stands.
func stampOf(t *testing.T, ledger string) string {
	t.Helper()
	entries, err := application.ParseSleepLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	return application.RankingStamp(application.RankIdeas(entries))
}

// dismissAt is mw loop dismiss given the ranking stamp the numbers were printed at.
func dismissAt(t *testing.T, v *dismissVault, ranking, bead, why string, refs ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := application.LoopDismiss{Vault: v, Ranking: ranking, Now: func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }, Out: &out}.
		Run(context.Background(), refs, bead, why)
	return out.String(), err
}

// dismiss is mw loop dismiss given the stamp of the ranking as it stands now.
func dismiss(t *testing.T, v *dismissVault, bead, why string, refs ...string) (string, error) {
	t.Helper()
	return dismissAt(t, v, stampOf(t, v.ledger), bead, why, refs...)
}

// TestLoopDismissStaleRank: a number printed by an earlier ranking, given after
// the ranking changed (an idea dismissed or added since), dismisses nothing and
// the refusal names the command to run.
func TestLoopDismissStaleRank(t *testing.T) {
	before := ideaLine("a", "Alpha", "") + ideaLine("b", "Beta", "") + ideaLine("c", "Gamma", "")
	printed := stampOf(t, before)
	// Alpha was dismissed since the numbers were printed: Gamma is now 2, and 3 is gone.
	after := ideaLine("a", "Alpha", `"bead":"mw-q.1","dismissed":"2026-11-29"`) + ideaLine("b", "Beta", "") + ideaLine("c", "Gamma", "")
	for name, c := range map[string]struct {
		ledger, ranking string
	}{
		"changed since printed": {after, printed},
		"no stamp given":        {before, ""},
		"added since printed":   {before + ideaLine("d", "Delta", ""), printed},
	} {
		v := &dismissVault{ledgerVault: ledgerVault{ledger: c.ledger}}
		_, err := dismissAt(t, v, c.ranking, "mw-x", "", "2")
		if err == nil {
			t.Errorf("%s: a stale rank was taken", name)
			continue
		}
		for _, want := range []string{"mw loop rank", "mw loop dismiss", "words of its title", "--ranking"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: refusal %q does not name %q", name, err, want)
			}
		}
		if len(v.written) != 0 || len(v.commits) != 0 || v.pushed != 0 {
			t.Errorf("%s: wrote %v, committed %v", name, v.written, v.commits)
		}
	}
}

// TestLoopDismissFreshRank: a number from the ranking as it stands still dismisses
// the idea it names, and the words form needs no stamp.
func TestLoopDismissFreshRank(t *testing.T) {
	ledger := ideaLine("a", "Alpha", "") + ideaLine("b", "Beta", "") + ideaLine("c", "Gamma", "")
	v := &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
	if _, err := dismissAt(t, v, stampOf(t, ledger), "mw-x", "", "2"); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(v.written1()), "\n"); !strings.Contains(lines[1], `"bead":"mw-x"`) || strings.Contains(lines[0], "mw-x") || strings.Contains(lines[2], "mw-x") {
		t.Errorf("rank 2 is not the one dismissed:\n%s", v.written1())
	}
	v = &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
	if _, err := dismissAt(t, v, "", "mw-x", "", "gamma"); err != nil {
		t.Errorf("words need no stamp: %v", err)
	}
}

func TestLoopDismissRecordsByNumberWithABeadOrAReasonAndKeepsTheLine(t *testing.T) {
	ledger := ideaLine("a", "Alpha", "") + ideaLine("b", "Beta", "") + ideaLine("c", "Gamma", `"future":"kept"`) + ideaLine("z", "Done", `"bead":"mw-q.1"`)
	v := &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
	if _, err := dismiss(t, v, "mw-x.1", "", "1", "3"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(v.written1()), "\n")
	if len(lines) != 4 {
		t.Fatalf("a line was deleted or added:\n%s", v.written1())
	}
	field := func(line, key string) string {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		s, _ := m[key].(string)
		return s
	}
	if field(lines[0], "bead") != "mw-x.1" || field(lines[0], "dismissed") != "2026-11-30" {
		t.Errorf("Alpha not recorded as filed: %s", lines[0])
	}
	if lines[1] != strings.TrimSpace(ideaLine("b", "Beta", "")) {
		t.Errorf("Beta was touched: %s", lines[1])
	}
	if field(lines[2], "bead") != "mw-x.1" || field(lines[2], "future") != "kept" {
		t.Errorf("Gamma lost a field or was not recorded: %s", lines[2])
	}
	if len(v.commits) != 1 || v.pushed != 1 {
		t.Errorf("commits %v, pushes %d", v.commits, v.pushed)
	}

	v = &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
	if _, err := dismiss(t, v, "", "landed as mw-x.9", "beta"); err != nil {
		t.Fatal(err)
	}
	lines = strings.Split(strings.TrimSpace(v.written1()), "\n")
	if field(lines[1], "decided") != "landed as mw-x.9" || field(lines[1], "dismissed") != "2026-11-30" || field(lines[1], "bead") != "" {
		t.Errorf("Beta not recorded as decided: %s", lines[1])
	}
}

func TestLoopDismissRefusesWhatItCannotPlaceAndWritesNothing(t *testing.T) {
	ledger := ideaLine("a", "Alpha one", "") + ideaLine("b", "Alpha two", "") + ideaLine("c", "Gamma", "")
	for name, c := range map[string]struct {
		bead, why string
		refs      []string
		want      string
	}{
		"neither":   {"", "", []string{"1"}, "give --bead"},
		"both":      {"mw-x", "why", []string{"1"}, "not both"},
		"no number": {"mw-x", "", []string{"9"}, "no idea 9"},
		"ambiguous": {"mw-x", "", []string{"alpha"}, "more than one"},
		"no words":  {"mw-x", "", []string{"delta"}, "no idea"},
		"none":      {"mw-x", "", nil, "which idea"},
		"one bad":   {"mw-x", "", []string{"1", "7"}, "no idea 7"},
	} {
		v := &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
		_, err := dismiss(t, v, c.bead, c.why, c.refs...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
		if len(v.written) != 0 || len(v.commits) != 0 {
			t.Errorf("%s: wrote %v", name, v.written)
		}
	}
	v := &dismissVault{ledgerVault: ledgerVault{ledger: ledger}}
	if _, err := dismiss(t, v, "mw-x", "", "gamma"); err != nil {
		t.Errorf("a unique word did not place: %v", err)
	}
}

// recordingRuns are mw invest add, mw invest outcome and mw loop dismiss, each
// run over a vault whose commit or push fails, with the words that say what was
// recorded.
func recordingRuns(t *testing.T, commitFails bool) map[string]struct {
	run  func() (string, error)
	said string
} {
	ctx := context.Background()
	invest := func(book *ledgerBook, out *bytes.Buffer) application.Invest {
		vault := &faultyVault{pushErrs: []error{errNoGitHub}}
		if commitFails {
			vault.commitFails = "mw invest"
		}
		return application.Invest{Book: book, Vault: vault, Actor: "mw@laptop", Out: out,
			Now: func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }}
	}
	return map[string]struct {
		run  func() (string, error)
		said string
	}{
		"invest add": {func() (string, error) {
			var out bytes.Buffer
			err := invest(&ledgerBook{}, &out).Add(ctx, "mw-a.1", "cut merge conflicts", "tokens -10%", "tokens per story", 14)
			return out.String(), err
		}, "recorded the investment mw-a.1; look again on 2026-12-14"},
		"invest outcome": {func() (string, error) {
			var out bytes.Buffer
			book := &ledgerBook{records: []application.InvestmentRecord{{Kind: application.RecordInvestment, Bead: "mw-a.1"}}}
			err := invest(book, &out).Outcome(ctx, "mw-a.1", "win", "tokens -12%", "keep going", "")
			return out.String(), err
		}, "recorded a win for mw-a.1"},
		"loop dismiss": {func() (string, error) {
			v := &dismissVault{ledgerVault: ledgerVault{ledger: ideaLine("a", "Alpha", "")}, pushErr: errNoGitHub}
			if commitFails {
				v.commitErr = errors.New("index.lock exists")
			}
			return dismiss(t, v, "mw-x", "", "alpha")
		}, "dismissed 1. Alpha (filed under mw-x)"},
	}
}

// A line written and committed but not pushed is said as recorded, and then the
// push's error ends the command, so nobody appends it a second time
// (mw-gq6.2391).
func TestInvestAndDismissSayWhatTheyRecordedWhenThePushFails(t *testing.T) {
	for name, c := range recordingRuns(t, false) {
		t.Run(name, func(t *testing.T) {
			out, err := c.run()
			if !strings.Contains(out, c.said) {
				t.Errorf("does not say %q:\n%s", c.said, out)
			}
			if !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
				t.Errorf("want the push's error, got %v", err)
			}
		})
	}
}

func TestInvestAndDismissSayNothingRecordedWhenTheCommitFails(t *testing.T) {
	for name, c := range recordingRuns(t, true) {
		t.Run(name, func(t *testing.T) {
			out, err := c.run()
			if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
				t.Errorf("want the commit's error, got %v", err)
			}
			if strings.Contains(out, c.said) {
				t.Errorf("says %q after a commit that failed:\n%s", c.said, out)
			}
		})
	}
}
