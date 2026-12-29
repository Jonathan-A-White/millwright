package application

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// madeUpRig is a rig of facts facts, and an eval.md of questions questions each
// asking for one of them by five words of its sentence. The words have upper
// case, so that lower-casing one is work, as it is on a real rig.
func madeUpRig(facts, questions int) (map[string]RigFact, string) {
	words := strings.Fields("Builder Mayor Governor story rig seat vault push commit landing gate check " +
		"tmux Dolt beads formula path host fuel session worktree branch merge slot nightly suite " +
		"clock timeout retry lease mail nudge doctor status render budget fact memory query eval " +
		"Gherkin codemap adapter port fake command flag output error log file line Laptop Desktop")
	word := func(n int) string { return words[n%len(words)] }
	bySlug := make(map[string]RigFact, facts)
	sentences := make([][]string, facts)
	for i := range facts {
		sentence := make([]string, 30)
		for j := range sentence {
			sentence[j] = word(i*7 + j*j*3 + j + i/11)
		}
		sentences[i] = sentence
		slug := fmt.Sprintf("fact-%d", i)
		bySlug[slug] = RigFact{
			Slug: slug, Subject: fmt.Sprintf("application/File%d.go", i%300), Kind: FactGotcha,
			Status: FactCurrent, Source: fmt.Sprintf("mw-gq6.%d", i), Since: "2026-09-01",
			Sentence: strings.Join(sentence, " ") + ".",
		}
	}
	var eval strings.Builder
	for i := range questions {
		n := i % facts
		s := sentences[n]
		fmt.Fprintf(&eval, "Q: How does the %s %s %s, %s %s?\nexpect: fact-%d\n\n", s[0], s[3], s[7], s[12], s[20], n)
	}
	return bySlug, eval.String()
}

// The eval asks every fact about every question, so it must do a question's and
// a fact's own work once each, not once for each pair of them (mw-gq6.2415): on
// Lampas, 2500 facts and 2100 questions, that was 30 s of CPU. Allocations tell
// it without a clock that a loaded host could overrun.
func TestEvalDoesNoWorkForEachPairOfAQuestionAndAFact(t *testing.T) {
	const facts, questions = 200, 100
	bySlug, eval := madeUpRig(facts, questions)
	allocs := testing.AllocsPerRun(1, func() {
		if _, err := evalText(eval, bySlug); err != nil {
			t.Fatal(err)
		}
	})
	if pairs := float64(facts * questions); allocs >= pairs {
		t.Errorf("evalText made %.0f allocations for %.0f pairs of a question and a fact: it prepares them again for each pair", allocs, pairs)
	}
}

// BenchmarkEvalTextOfARigTheSizeOfLampas is one eval of 2500 facts and 2100
// questions: go test ./application -run '^$' -bench EvalTextOfARig -benchtime 1x
func BenchmarkEvalTextOfARigTheSizeOfLampas(b *testing.B) {
	bySlug, eval := madeUpRig(2500, 2100)
	b.ResetTimer()
	for b.Loop() {
		if _, err := evalText(eval, bySlug); err != nil {
			b.Fatal(err)
		}
	}
}

// plainEvalText is evalText as it was before it prepared its questions and its
// facts (mw-gq6.2415): every question splits itself and lower-cases every fact
// again. It is what the prepared form must say the same as.
func plainEvalText(t *testing.T, text string, bySlug map[string]RigFact) (report EvalReport) {
	t.Helper()
	questions, err := ParseEval(text)
	if err != nil {
		t.Fatal(err)
	}
	matches := func(f RigFact, terms []string) bool {
		fields := []string{
			strings.ToLower(f.Subject), strings.ToLower(f.Sentence),
			strings.ToLower(f.Slug), strings.ToLower(f.Source),
		}
		for _, term := range terms {
			found := false
			for _, field := range fields {
				if wordHas(field, term) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	all := orderedFacts(bySlug)
	for _, q := range questions {
		var hits []RigFact
		for _, fact := range all {
			if matches(fact, q.Terms()) {
				hits = append(hits, fact)
			}
		}
		failed := false
		for _, slug := range q.Expect {
			if stale, ok := staleOf(bySlug[slug], bySlug); ok {
				failed = true
				report.Stale++
				report.Lines = append(report.Lines, fmt.Sprintf("STALE %s: %s  %s", slug, stale.Why, q.Question))
				continue
			}
			rank := 0
			for i, fact := range hits {
				if fact.Slug == slug {
					rank = i + 1
					break
				}
			}
			if rank == 0 || rank > EvalTop {
				failed = true
				report.Lines = append(report.Lines, fmt.Sprintf("FAIL %s not in top %d  %s", slug, EvalTop, q.Question))
				continue
			}
			report.Lines = append(report.Lines, fmt.Sprintf("PASS %d %s  %s", rank, slug, q.Question))
		}
		report.Total++
		report.Questions = append(report.Questions, EvalResult{EvalQuestion: q, Failed: failed})
		if failed {
			report.Failed++
		}
	}
	return report
}

func TestEvalReportsAsThePlainLoopDid(t *testing.T) {
	bySlug := map[string]RigFact{}
	for _, f := range []RigFact{
		{Slug: "tmux-socket", Subject: "Infrastructure/TMUX", Status: FactCurrent, Source: "mw-gq6.1", Sentence: "The TMUX socket is per-host; never share it."},
		{Slug: "tmux-socket-2", Subject: "infrastructure/tmux", Status: FactCurrent, Source: "mw-gq6.2", Sentence: "A second word on the tmux socket (ÉCOLE)."},
		{Slug: "tmux-socket-3", Subject: "infrastructure/tmux", Status: FactRecheck, Source: "mw-gq6.3", Sentence: "A third word on the tmux socket."},
		{Slug: "tmux-socket-4", Subject: "infrastructure/tmux", Status: FactCurrent, Source: "mw-gq6.4", Sentence: "A fourth word on the tmux socket, demoted.", Unbooted: true},
		{Slug: "old-socket", Subject: "infrastructure/tmux", Status: FactSuperseded, SupersededBy: "tmux-socket", Source: "mw-gq6.5", Sentence: "The tmux socket was shared."},
		{Slug: "gone-socket", Subject: "general", Status: FactRetired, Reason: "no longer so", Retired: "2026-10-01", Source: "mw-gq6.6", Sentence: "The bd socket is gone."},
		{Slug: "bd-runs", Subject: "general", Status: FactCurrent, Source: "Story-ABC", Sentence: "bd runs without asking: a-fault_word, x.y/z!"},
	} {
		bySlug[f.Slug] = f
	}
	eval := strings.Join([]string{
		"Q: Where is the TMUX socket?\nexpect: tmux-socket, tmux-socket-4",
		"Q: what does the (tmux) socket... say, in école?\nexpect: tmux-socket-2",
		"Q: a third tmux socket\nexpect: tmux-socket-3, old-socket",
		"Q: gone bd socket\nexpect: gone-socket",
		"Q: how does bd run without asking, per story-abc\nexpect: bd-runs",
		"Q: a-fault_word x.y/z\nexpect: bd-runs",
		"Q: zeppelin moorings\nexpect: bd-runs",
		"Q: socket\nexpect: no-such-fact, tmux-socket",
	}, "\n\n") + "\n"

	got, err := evalText(eval, bySlug)
	if err != nil {
		t.Fatal(err)
	}
	want := plainEvalText(t, eval, bySlug)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("evalText says\n%+v\nthe plain loop says\n%+v", got, want)
	}
	said := strings.Join(want.Lines, "\n")
	for _, kind := range []string{"PASS ", "FAIL ", "STALE "} {
		if !strings.Contains(said, kind) {
			t.Errorf("the made-up eval has no %sline, so it proves less than it should:\n%s", kind, said)
		}
	}
}
