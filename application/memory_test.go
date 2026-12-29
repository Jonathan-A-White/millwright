package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// queryFiles is a rig's facts in memory, for the memory tests.
type queryFiles struct{ files map[string]string }

func (q queryFiles) ReadRigFacts(context.Context, string, string) (string, map[string]string, bool, error) {
	return "About.", q.files, true, nil
}
func (q queryFiles) WriteRigFact(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (q queryFiles) ReadRigEval(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}
func (q queryFiles) WriteRigEval(context.Context, string, string, string) (string, error) {
	return "", nil
}

// queryLog is the host's query log in memory.
type queryLog struct {
	records []application.MemoryQueryRecord
}

func (l *queryLog) AppendMemoryQuery(_ context.Context, r application.MemoryQueryRecord) error {
	l.records = append(l.records, r)
	return nil
}
func (l *queryLog) ReadMemoryQueries(context.Context) ([]application.MemoryQueryRecord, error) {
	return l.records, nil
}

func queryFact(subject, sentence string) string {
	return "---\nsubject: " + subject + "\nkind: gotcha\nstatus: current\nsource: mw-1\nsince: 2026-09-01\n---\n\n" + sentence + "\n"
}

func aQueryMemory(log application.MemoryQueryLog, out *bytes.Buffer) application.Memory {
	return application.Memory{
		Files: queryFiles{files: map[string]string{
			"a.md": queryFact("bd", "Use -C with bd."),
			"b.md": queryFact("git", "Rebase before landing."),
			"c.md": queryFact("git", "Never push."),
		}},
		Seat: "builder", Out: out, Queries: log, Story: "mw-9",
		Now: func() time.Time { return time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC) },
	}
}

func TestTwoQueriesAreLoggedAndStatsCountsThem(t *testing.T) {
	log := &queryLog{}
	var out bytes.Buffer
	m := aQueryMemory(log, &out)
	ctx := context.Background()

	if err := m.Query(ctx, application.MemoryQuery{Rig: "kiln", Terms: []string{"git"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Query(ctx, application.MemoryQuery{Rig: "kiln", Terms: []string{"nothing", "here"}}); err == nil {
		t.Fatal("expected the second query to find nothing")
	}
	if len(log.records) != 2 {
		t.Fatalf("expected two logged queries, got %+v", log.records)
	}
	first, second := log.records[0], log.records[1]
	if first.Rig != "kiln" || first.Hits != 2 || first.Story != "mw-9" || strings.Join(first.Terms, " ") != "git" ||
		strings.Join(first.Subjects, ",") != "git" {
		t.Errorf("first record: %+v", first)
	}
	if second.Hits != 0 || len(second.Subjects) != 0 {
		t.Errorf("second record: %+v", second)
	}

	out.Reset()
	if err := m.Stats(ctx, application.MemoryStats{Rig: "kiln", Since: "7d"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2 queries", "1 found nothing", "git"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stats lack %q:\n%s", want, out.String())
		}
	}
}

func TestStatsLeavesOutOtherRigsAndQueriesBeforeSince(t *testing.T) {
	now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	log := &queryLog{records: []application.MemoryQueryRecord{
		{At: now.AddDate(0, 0, -1), Rig: "kiln", Hits: 1, Subjects: []string{"bd"}},
		{At: now.AddDate(0, 0, -20), Rig: "kiln", Hits: 1, Subjects: []string{"git"}},
		{At: now.AddDate(0, 0, -1), Rig: "other", Hits: 1, Subjects: []string{"git"}},
	}}
	var out bytes.Buffer
	if err := aQueryMemory(log, &out).Stats(context.Background(), application.MemoryStats{Rig: "kiln", Since: "7d"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 query") || strings.Contains(out.String(), "git") {
		t.Errorf("stats: %s", out.String())
	}
}

func TestTopSubjectsGoByQueriesThenFacts(t *testing.T) {
	facts := []application.RigFact{
		fact("a", "bd", application.FactGotcha, application.FactCurrent, "s", "x"),
		fact("b", "git", application.FactGotcha, application.FactCurrent, "s", "x"),
		fact("c", "git", application.FactGotcha, application.FactCurrent, "s", "x"),
		fact("d", "tests", application.FactGotcha, application.FactCurrent, "s", "x"),
	}
	got := application.TopSubjects(facts, map[string]int{"bd": 3, "tests": 3, "gone": 9}, 3)
	if strings.Join(got, ",") != "bd,tests,git" {
		t.Errorf("got %v", got)
	}
	if got := application.TopSubjects(facts, nil, 10); strings.Join(got, ",") != "git,bd,tests" {
		t.Errorf("by fact count: %v", got)
	}
}

func TestBootNamesTheMostQueriedSubjectsOfAFactsRigAndNothingOtherwise(t *testing.T) {
	facts := []application.RigFact{
		fact("a", "bd", application.FactGotcha, application.FactCurrent, "Use -C.", "mw-2"),
		fact("b", "git", application.FactGotcha, application.FactCurrent, "Rebase.", "mw-3"),
	}
	seat := application.Seat{
		Name: "builder", Rig: "millwright", Charter: "c", Memory: "About.\n", HasFacts: true,
		Facts: facts, SubjectQueries: map[string]int{"git": 4},
	}
	prompt := application.BootPrompt(seat, aStory(nil))
	if !strings.Contains(prompt, "Most queried subjects: git, bd.") || !strings.Contains(prompt, "mw memory query millwright <term>") {
		t.Errorf("boot lacks the subjects line:\n%s", prompt)
	}

	for name, bare := range map[string]application.Seat{
		"a rig kept as one memory file": {Name: "builder", Rig: "millwright", Charter: "c", Memory: "- a line\n"},
		"a facts rig with no facts":     {Name: "builder", Rig: "millwright", Charter: "c", Memory: "About.\n", HasFacts: true},
	} {
		if prompt := application.BootPrompt(bare, aStory(nil)); strings.Contains(prompt, "queried subjects") {
			t.Errorf("%s: boot names subjects:\n%s", name, prompt)
		}
	}
}

func TestSeatBootCountsTheQueriesOfTheRigsSubjects(t *testing.T) {
	now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	counts := application.SubjectQueryCounts([]application.MemoryQueryRecord{
		{At: now, Rig: "millwright", Subjects: []string{"git", "bd"}},
		{At: now, Rig: "millwright", Subjects: []string{"git"}},
		{At: now, Rig: "other", Subjects: []string{"git"}},
	}, "millwright", time.Time{})
	if counts["git"] != 2 || counts["bd"] != 1 || len(counts) != 2 {
		t.Errorf("counts: %v", counts)
	}
}

func TestListSaysWhenANearFullRenderLeavesTheNewestFactsSearchOnly(t *testing.T) {
	demoted := strings.Replace(queryFact("git", "Never push."), "since: 2026-09-01", "since: 2026-10-01\nboot: no", 1)
	list := func(budget int) string {
		var out bytes.Buffer
		m := application.Memory{
			Files: queryFiles{files: map[string]string{"a.md": queryFact("bd", "Use -C with bd."), "c.md": demoted}},
			Seat:  "builder", Out: &out, Budget: budget,
		}
		if err := m.List(context.Background(), application.MemoryList{Rig: "kiln"}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := list(50); !strings.Contains(got, "1 of the newest facts are search-only: run `mw memory make-room kiln --bytes N`") {
		t.Errorf("expected the search-only line:\n%s", got)
	}
	if got := list(8000); strings.Contains(got, "search-only") {
		t.Errorf("expected no line with room in the render:\n%s", got)
	}
}

func TestListCurrentOnlyHidesEveryFactThatIsNotCurrentAndKeepsTheRenderLine(t *testing.T) {
	retired := strings.Replace(queryFact("git", "Never push."), "status: current", "status: retired\nretired: 2026-10-01\nreason: old", 1)
	list := func(current bool) string {
		var out bytes.Buffer
		m := application.Memory{
			Files: queryFiles{files: map[string]string{"a.md": queryFact("bd", "Use -C with bd."), "c.md": retired}},
			Seat:  "builder", Out: &out, Budget: 8000,
		}
		if err := m.List(context.Background(), application.MemoryList{Rig: "kiln", Current: current}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := list(false); !strings.Contains(got, "c  retired") || !strings.Contains(got, "a  current") {
		t.Errorf("without the flag every fact is listed:\n%s", got)
	}
	got := list(true)
	if strings.Contains(got, "retired") || !strings.Contains(got, "a  current") {
		t.Errorf("--current lists the current fact and no retired one:\n%s", got)
	}
	if !strings.Contains(got, "render ") {
		t.Errorf("--current still ends with the render size:\n%s", got)
	}
	var out bytes.Buffer
	m := application.Memory{Files: queryFiles{files: map[string]string{"a.md": queryFact("bd", "x")}}, Seat: "builder", Out: &out}
	if err := m.List(context.Background(), application.MemoryList{Rig: "kiln", Current: true, Status: application.FactRetired}); err == nil {
		t.Errorf("--current with --status should be refused")
	}
}

// editableFiles is a rig's facts and eval.md in memory that a verb can write.
type editableFiles struct {
	files map[string]string
	eval  string
	wrote []string
}

func (e *editableFiles) ReadRigFacts(context.Context, string, string) (string, map[string]string, bool, error) {
	return "About.", e.files, true, nil
}
func (e *editableFiles) WriteRigFact(_ context.Context, _, _, slug, text string) (string, error) {
	e.files[slug+".md"] = text
	e.wrote = append(e.wrote, slug+".md")
	return "/vault/" + slug + ".md", nil
}
func (e *editableFiles) ReadRigEval(context.Context, string, string) (string, bool, error) {
	return e.eval, e.eval != "", nil
}
func (e *editableFiles) WriteRigEval(_ context.Context, _, _, text string) (string, error) {
	e.eval = text
	e.wrote = append(e.wrote, "eval.md")
	return "/vault/eval.md", nil
}

// recordingVault notes each commit's message and paths.
type recordingVault struct {
	messages []string
	paths    [][]string
}

func (r *recordingVault) Commit(_ context.Context, message string, paths []string) ([]string, error) {
	r.messages = append(r.messages, message)
	r.paths = append(r.paths, paths)
	return paths, nil
}
func (r *recordingVault) Push(context.Context) (int, error) { return 1, nil }

func anEditableMemory(files *editableFiles, vault *recordingVault, out *bytes.Buffer) application.Memory {
	return application.Memory{
		Files: files, Vault: vault, Seat: "builder", Out: out,
		Now: func() time.Time { return time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC) },
	}
}

func TestAddNamesACurrentFactNearTheNewOneAndStillWritesIt(t *testing.T) {
	files := &editableFiles{files: map[string]string{
		"window-open-noopener-returns-null.md": queryFact("window.open", "window.open with noopener always returns null, so test the popup by its URL."),
		"bd-c.md":                              queryFact("bd", "Use -C with bd."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "window.open", Source: "mw-2", Kind: application.FactGotcha,
		Sentence: "A window.open with noopener in its features always returns null.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files.files["a-windowopen-with-noopener-in.md"]; !ok {
		t.Errorf("the fact was not written: %v", files.wrote)
	}
	if !strings.Contains(out.String(), "near: window-open-noopener-returns-null window.open with noopener") {
		t.Errorf("expected a near line:\n%s", out.String())
	}
	if strings.Contains(out.String(), "near: bd-c") {
		t.Errorf("a fact of another subject and other words is not near:\n%s", out.String())
	}
}

func TestAddSaysNothingNearWhenNoCurrentFactIsClose(t *testing.T) {
	retired := strings.Replace(queryFact("git", "Rebase before landing."), "status: current", "status: retired\nretired: 2026-10-01\nreason: old", 1)
	files := &editableFiles{files: map[string]string{"old.md": retired}}
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "git", Source: "mw-2", Kind: application.FactGotcha, Sentence: "Rebase before landing.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "near:") {
		t.Errorf("a retired fact is not near:\n%s", out.String())
	}
}

func TestAddSaysItAddedTheFactAfterTheNearLines(t *testing.T) {
	files := &editableFiles{files: map[string]string{
		"window-open-noopener-returns-null.md": queryFact("window.open", "window.open with noopener always returns null, so test the popup by its URL."),
	}}
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "window.open", Source: "mw-2", Kind: application.FactGotcha,
		Sentence: "A window.open with noopener in its features always returns null.",
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	last := lines[len(lines)-1]
	if last != "added a-windowopen-with-noopener-in (near: window-open-noopener-returns-null)" {
		t.Errorf("the last line should say the fact was added, naming the near fact:\n%s", out.String())
	}
	if len(lines) < 3 || !strings.HasPrefix(lines[len(lines)-2], "near: ") {
		t.Errorf("the near line comes before the added line:\n%s", out.String())
	}
}

func TestAddSaysAddedAloneWhenNoFactIsNear(t *testing.T) {
	files := &editableFiles{files: map[string]string{}}
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "git", Source: "mw-2", Kind: application.FactGotcha, Slug: "rebase-first", Sentence: "Rebase before landing.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "added rebase-first\n") || strings.Contains(out.String(), "(near:") {
		t.Errorf("expected a plain 'added rebase-first':\n%s", out.String())
	}
}

func TestAddSaysNotAddedAndReturnsTheErrorWhenItRefuses(t *testing.T) {
	taken := &editableFiles{files: map[string]string{"taken.md": queryFact("bd", "A fact.")}}
	for name, req := range map[string]application.MemoryAdd{
		"a taken slug": {Rig: "kiln", Subject: "bd", Source: "mw-2", Kind: application.FactGotcha, Slug: "taken", Sentence: "Another one."},
		"a bad kind":   {Rig: "kiln", Subject: "bd", Source: "mw-2", Kind: "rumour", Sentence: "Another one."},
	} {
		var out bytes.Buffer
		err := anEditableMemory(taken, &recordingVault{}, &out).Add(context.Background(), req)
		if err == nil {
			t.Fatalf("%s: add should be refused", name)
		}
		if want := "not added: " + err.Error() + "\n"; out.String() != want {
			t.Errorf("%s: printed %q, want %q", name, out.String(), want)
		}
	}
	var out bytes.Buffer
	m := application.Memory{Files: &noRigFiles{}, Seat: "builder", Out: &out}
	err := m.Add(context.Background(), application.MemoryAdd{Rig: "ghost", Subject: "bd", Source: "mw-1", Kind: application.FactGotcha, Sentence: "Anything at all."})
	if err == nil || !strings.HasPrefix(out.String(), "not added: ") {
		t.Errorf("an unknown rig should print 'not added: ...' and return an error: %v / %q", err, out.String())
	}
}

// noRigFiles is a seat with no folder for any rig.
type noRigFiles struct{ editableFiles }

func (noRigFiles) ReadRigFacts(context.Context, string, string) (string, map[string]string, bool, error) {
	return "", nil, false, nil
}

func TestTheOtherVerbsSayWhatTheyDid(t *testing.T) {
	ctx := context.Background()
	fact := func() *editableFiles {
		f := demotable()
		f.files["old.md"] = queryFact("gate", "The gate is old.")
		return f
	}
	cases := []struct {
		name string
		run  func(application.Memory) error
		want string
	}{
		{"supersede", func(m application.Memory) error {
			return m.Supersede(ctx, application.MemorySupersede{Rig: "kiln", Old: "old", Slug: "new", Source: "mw-3", Sentence: "The gate is new."})
		}, "superseded old with new\n"},
		{"retire", func(m application.Memory) error { return m.Retire(ctx, "kiln", "old", "gone") }, "retired old\n"},
		{"recheck", func(m application.Memory) error { return m.Recheck(ctx, "kiln", "old", "doubt") }, "flagged old to recheck\n"},
		{"demote", func(m application.Memory) error { return m.Demote(ctx, "kiln", "gate", "gate make lint") }, "demoted gate out of the boot render\n"},
	}
	for _, c := range cases {
		var out bytes.Buffer
		if err := c.run(anEditableMemory(fact(), &recordingVault{}, &out)); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.HasSuffix(out.String(), c.want) {
			t.Errorf("%s: output should end %q:\n%s", c.name, c.want, out.String())
		}
	}
	demoted := demotable()
	demoted.files["gate.md"] = strings.Replace(demoted.files["gate.md"], "status: current", "status: current\nboot: no", 1)
	var out bytes.Buffer
	if err := anEditableMemory(demoted, &recordingVault{}, &out).Promote(ctx, "kiln", "gate", false); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "promoted gate into the boot render\n") {
		t.Errorf("promote should say what it did:\n%s", out.String())
	}
}

func demotable() *editableFiles {
	return &editableFiles{
		files: map[string]string{"gate.md": queryFact("gate", "The gate runs make test then make lint.")},
		eval:  "Q: where is the tmux socket\nexpect: other\n",
	}
}

func TestDemoteWithAQuestionAppendsItToTheEvalAndCommitsBothFilesTogether(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Demote(context.Background(), "kiln", "gate", "gate make lint")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Q: where is the tmux socket\nexpect: other\n\nQ: gate make lint\nexpect: gate\n"; files.eval != want {
		t.Errorf("eval.md:\n%q\nwant\n%q", files.eval, want)
	}
	if !strings.Contains(files.files["gate.md"], "boot: no") {
		t.Errorf("the fact is not demoted:\n%s", files.files["gate.md"])
	}
	if len(vault.paths) != 1 || len(vault.paths[0]) != 2 {
		t.Fatalf("expected one commit of two files, got %v", vault.paths)
	}
	if got := strings.Join(vault.paths[0], " "); !strings.Contains(got, "eval.md") || !strings.Contains(got, "gate.md") {
		t.Errorf("the commit lacks a file: %v", vault.paths[0])
	}
}

func TestDemoteWithAQuestionThatDoesNotFindTheFactRefusesAndChangesNothing(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	before := files.eval
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Demote(context.Background(), "kiln", "gate", "unrelated words")
	if err == nil || !strings.Contains(err.Error(), "no eval question finds gate") {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if files.eval != before || len(files.wrote) != 0 || len(vault.paths) != 0 {
		t.Errorf("something changed: eval %q, wrote %v, commits %v", files.eval, files.wrote, vault.paths)
	}
}

func TestDemoteWithAQuestionThatDoesNotFindTheFactRefusesEvenWhenAnotherQuestionDoes(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	files.eval += "\nQ: gate make test\nexpect: gate\n"
	before, factBefore := files.eval, files.files["gate.md"]
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Demote(context.Background(), "kiln", "gate", "unrelated words")
	if err == nil || !strings.Contains(err.Error(), "does not put it in the top 3") {
		t.Fatalf("expected a refusal naming the question, got %v", err)
	}
	if files.eval != before || files.files["gate.md"] != factBefore || len(files.wrote) != 0 || len(vault.paths) != 0 {
		t.Errorf("something changed: eval %q, wrote %v, commits %v", files.eval, files.wrote, vault.paths)
	}
}

func TestDemoteWithAQuestionThatFindsTheFactAppendsItWhenAnotherQuestionAlreadyDoes(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	files.eval += "\nQ: gate make test\nexpect: gate\n"
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Demote(context.Background(), "kiln", "gate", "gate make lint")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(files.eval, "\nQ: gate make lint\nexpect: gate\n") {
		t.Errorf("the question was not appended:\n%q", files.eval)
	}
	if !strings.Contains(files.files["gate.md"], "boot: no") {
		t.Errorf("the fact is not demoted:\n%s", files.files["gate.md"])
	}
}

func TestDemoteWithoutAQuestionAcceptsAnyExistingQuestionThatFindsTheFact(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	files.eval += "\nQ: gate make test\nexpect: gate\n"
	before := files.eval
	if err := anEditableMemory(files, vault, &bytes.Buffer{}).Demote(context.Background(), "kiln", "gate", ""); err != nil {
		t.Fatal(err)
	}
	if files.eval != before || !strings.Contains(files.files["gate.md"], "boot: no") {
		t.Errorf("eval %q, fact %s", files.eval, files.files["gate.md"])
	}
}

// aDemotedGate is a rig with a demoted fact "gate" (boot: no) that an eval
// question finds, and a booted fact "other".
func aDemotedGate() *editableFiles {
	files := demotable()
	files.files["gate.md"] = strings.Replace(files.files["gate.md"], "status: current", "status: current\nboot: no", 1)
	files.eval += "\nQ: gate make lint\nexpect: gate\n"
	return files
}

func TestSupersedingADemotedFactWritesTheNewFactDemotedToo(t *testing.T) {
	files, vault := aDemotedGate(), &recordingVault{}
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.files["gate-new.md"], "boot: no") {
		t.Errorf("the new fact is in the boot render:\n%s", files.files["gate-new.md"])
	}
}

func TestSupersedingADemotedFactCarriesItsEvalQuestionToTheNewFact(t *testing.T) {
	files, vault := aDemotedGate(), &recordingVault{}
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.eval, "Q: gate make lint\nexpect: gate, gate-new\n") {
		t.Errorf("the question does not expect the new fact:\n%s", files.eval)
	}
	if strings.Contains(files.eval, "expect: other, gate-new") {
		t.Errorf("a question of another fact was changed:\n%s", files.eval)
	}
	if len(vault.paths) != 1 || !strings.Contains(strings.Join(vault.paths[0], " "), "eval.md") {
		t.Errorf("eval.md is not in the commit: %v", vault.paths)
	}
	if strings.Contains(out.String(), "WARN") && strings.Contains(out.String(), "no eval question") {
		t.Errorf("warned of no question though one finds the new fact:\n%s", out.String())
	}
}

// aCrowdedDemotedGate is a rig with a demoted fact "gate" that the question
// "gate make lint" expects, and two current facts of an earlier subject that the
// question finds too: while "gate" is current it and they fill the top three
// ahead of a new fact of its subject.
func aCrowdedDemotedGate() *editableFiles {
	files := aDemotedGate()
	files.files["alpha-1.md"] = queryFact("alpha", "The gate make lint step one.")
	files.files["alpha-2.md"] = queryFact("alpha", "The gate make lint step two.")
	return files
}

func TestSupersedingADemotedFactThatTheOldOneCrowdedOutLeavesTheQuestionPassing(t *testing.T) {
	files, vault := aCrowdedDemotedGate(), &recordingVault{}
	files.eval = "Q: gate make lint\nexpect: gate\n"
	var out bytes.Buffer
	memory := anEditableMemory(files, vault, &out)
	err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "WARN: eval question") || strings.Contains(out.String(), "WARN: no eval question") {
		t.Errorf("warned though a question finds the new fact:\n%s", out.String())
	}
	out.Reset()
	if err := memory.Eval(context.Background(), "kiln"); err != nil {
		t.Fatalf("the eval fails after the supersede: %v\n%s\n%s", err, out.String(), files.eval)
	}
	if !strings.Contains(files.eval, "Q: gate make lint\nexpect: gate-new\n") {
		t.Errorf("the superseded slug was not replaced:\n%s", files.eval)
	}
	if !strings.Contains(out.String(), "PASS 3 gate-new") {
		t.Errorf("the new fact does not pass at the rank it now has:\n%s", out.String())
	}
}

func TestSupersedingAFactTheQuestionStillFindsKeepsTheOldSlugAndAddsTheNew(t *testing.T) {
	files, vault := aDemotedGate(), &recordingVault{}
	files.eval = "Q: gate make lint\nexpect: gate\n"
	memory := anEditableMemory(files, vault, &bytes.Buffer{})
	err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.eval, "Q: gate make lint\nexpect: gate, gate-new\n") {
		t.Errorf("eval.md:\n%s", files.eval)
	}
	// The old slug is superseded now, so the eval calls it stale until --fix drops it.
	if err := memory.Eval(context.Background(), "kiln"); err == nil || !strings.Contains(err.Error(), "1 stale") {
		t.Errorf("the eval should fail on the stale old slug, got %v", err)
	}
	if err := memory.EvalFix(context.Background(), "kiln"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.eval, "Q: gate make lint\nexpect: gate-new\n") {
		t.Errorf("eval.md after the fix:\n%s", files.eval)
	}
	if err := memory.Eval(context.Background(), "kiln"); err != nil {
		t.Fatal(err)
	}
}

func TestSupersedingADemotedFactThatAQuestionOfTheOldOneDoesNotFindNamesTheQuestion(t *testing.T) {
	files, vault := aCrowdedDemotedGate(), &recordingVault{}
	files.files["alpha-3.md"] = queryFact("alpha", "The gate make lint step three.")
	files.eval = "Q: gate make lint\nexpect: gate\n"
	var out bytes.Buffer
	memory := anEditableMemory(files, vault, &out)
	err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "Nothing alike at all.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make lint) expects gate, which is superseded now, and does not find gate-new: it will fail until an expect is added") {
		t.Errorf("no warning naming the question:\n%s", out.String())
	}
	if !strings.Contains(files.files["gate-new.md"], "boot: no") || !strings.Contains(files.files["gate.md"], "superseded") {
		t.Errorf("the supersede did not happen:\n%s\n%s", files.files["gate-new.md"], files.files["gate.md"])
	}
	if !strings.Contains(files.eval, "expect: gate\n") || strings.Contains(files.eval, "gate-new") {
		t.Errorf("eval.md was changed:\n%s", files.eval)
	}
}

func TestSupersedingABootFactWarnsOfAQuestionThatDoesNotFindTheNewFactEvenWhenTheOldOneIsStillFound(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	files.eval = "Q: gate make test\nexpect: gate\n"
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "Nothing alike at all.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make test) expects gate") || !strings.Contains(out.String(), "until an expect is added") {
		t.Errorf("no warning naming the question:\n%s", out.String())
	}
	if strings.Contains(out.String(), "no eval question finds") {
		t.Errorf("a boot fact needs no question to be found:\n%s", out.String())
	}
}

func TestSupersedingADemotedFactNoQuestionFindsWarnsAndKeepsItDemoted(t *testing.T) {
	files, vault := aDemotedGate(), &recordingVault{}
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "Nothing alike at all.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.files["gate-new.md"], "boot: no") {
		t.Errorf("the new fact is in the boot render:\n%s", files.files["gate-new.md"])
	}
	if !strings.Contains(out.String(), "WARN: no eval question finds gate-new") {
		t.Errorf("no warning that no question finds the new fact:\n%s", out.String())
	}
}

func TestSupersedingABootFactKeepsItInTheBootRender(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	before := files.eval
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(files.files["gate-new.md"], "boot:") || files.eval != before {
		t.Errorf("fact:\n%s\neval: %q", files.files["gate-new.md"], files.eval)
	}
}

func TestSupersedePrintsTheRenderSizeAndWarnsOverTheBudget(t *testing.T) {
	for _, c := range []struct {
		budget int
		want   string
		warn   bool
	}{{100000, "render ", false}, {10, "WARN: the render is over the budget", true}} {
		files := demotable()
		var out bytes.Buffer
		m := anEditableMemory(files, &recordingVault{}, &out)
		m.Budget = c.budget
		err := m.Supersede(context.Background(), application.MemorySupersede{
			Rig: "kiln", Old: "gate", Slug: "gate-new", Source: "mw-4", Sentence: "The gate runs make test and make lint in the foreground.",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "render ") || !strings.Contains(out.String(), "/"+strconv.Itoa(c.budget)+" bytes") {
			t.Errorf("budget %d: no render size line:\n%s", c.budget, out.String())
		}
		if got := strings.Contains(out.String(), "WARN"); got != c.warn {
			t.Errorf("budget %d: warn %v:\n%s", c.budget, got, out.String())
		}
		if !strings.HasSuffix(out.String(), "superseded gate with gate-new\n") {
			t.Errorf("the last line should say what was done:\n%s", out.String())
		}
	}
}

func TestAnExplicitSlugThatCollidesDoesNotClaimItWasDerived(t *testing.T) {
	files := &editableFiles{files: map[string]string{"taken.md": queryFact("bd", "A fact.")}}
	err := anEditableMemory(files, &recordingVault{}, &bytes.Buffer{}).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "bd", Source: "mw-2", Kind: application.FactGotcha, Slug: "taken", Sentence: "Another one.",
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "first five words") {
		t.Errorf("got %v", err)
	}
}

// roomFact is a fact file with the kind and since date a make-room test needs.
func roomFact(subject, kind, since, sentence string) string {
	return "---\nsubject: " + subject + "\nkind: " + kind + "\nstatus: current\nsource: mw-1\nsince: " + since + "\n---\n\n" + sentence + "\n"
}

// roomLine is what a fact adds to the render, newline included.
func roomLine(subject, sentence string) int {
	return len("- [" + subject + "] " + sentence + " (mw-1)\n")
}

// aFullRig is a rig whose boot render sits exactly at its budget: the oldest
// gotchas are a decision, 'His' and 'Decided by the Governor' sentences (never
// demoted), then three plain ones, then a fact of yesterday and one of two days
// ago, which are too new to demote. The clock says 2026-10-18.
func aFullRig() (*editableFiles, application.Memory, *bytes.Buffer, *recordingVault) {
	files := &editableFiles{files: map[string]string{
		"dec.md":    roomFact("rules", "decision", "2026-07-01", "Landings always go through the merge slot of the host."),
		"his.md":    roomFact("rules", "gotcha", "2026-07-02", "His rule is that a story never touches the target branch."),
		"gov.md":    roomFact("rules", "gotcha", "2026-07-03", "Decided by the Governor: a charter changes only on his word."),
		"alpha.md":  roomFact("alpha", "gotcha", "2026-09-01", "The alpha service restarts only after its socket file is removed by hand."),
		"bravo.md":  roomFact("bravo", "gotcha", "2026-09-05", "The bravo ledger keeps one line a landing and never rewrites an old line."),
		"charly.md": roomFact("charly", "gotcha", "2026-09-09", "The charly fixture builds its vault in a temporary directory every run."),
		"two.md":    roomFact("delta", "gotcha", "2026-10-16", "The delta probe answers only when the window is named by its id."),
		"one.md":    roomFact("delta", "gotcha", "2026-10-17", "The echo gateway drops a message whose body is larger than the cap."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	vault := &recordingVault{}
	m.Vault = vault
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	return files, m, &out, vault
}

func renderSize(files *editableFiles) int {
	list, _ := application.LoadRigFacts(files.files)
	return len(application.RenderRigMemory("About.", list))
}

func demoted(files *editableFiles, slug string) bool {
	return strings.Contains(files.files[slug+".md"], "boot: no")
}

func TestMakeRoomDemotesTheOldestEligibleGotchasAndNeverTheRest(t *testing.T) {
	files, m, out, vault := aFullRig()
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.") + 5
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// alpha alone is 5 bytes short of want: bravo goes too, and charly stays.
	for slug, isDemoted := range map[string]bool{
		"alpha": true, "bravo": true, "charly": false,
		"dec": false, "his": false, "gov": false, "two": false, "one": false,
	} {
		if demoted(files, slug) != isDemoted {
			t.Errorf("%s demoted = %v, want %v\n%s", slug, demoted(files, slug), isDemoted, out)
		}
	}
	if free := m.Budget - renderSize(files); free < want {
		t.Errorf("%d bytes free, want at least %d", free, want)
	}
	var evalOut bytes.Buffer
	m.Out = &evalOut
	if err := m.Eval(context.Background(), "kiln"); err != nil {
		t.Fatalf("eval fails after make-room: %v\n%s", err, evalOut.String())
	}
	for _, slug := range []string{"alpha", "bravo"} {
		if !strings.Contains(evalOut.String(), "PASS 1 "+slug) && !strings.Contains(evalOut.String(), "PASS 2 "+slug) &&
			!strings.Contains(evalOut.String(), "PASS 3 "+slug) {
			t.Errorf("no eval question passes for %s:\n%s", slug, evalOut.String())
		}
	}
	if !strings.Contains(files.eval, "Q: The alpha service restarts only after its socket\nexpect: alpha") {
		t.Errorf("the question is not the first eight words of the sentence:\n%s", files.eval)
	}
	if len(vault.messages) != 2 {
		t.Errorf("want one commit a demotion, got %v", vault.messages)
	}
}

func TestMakeRoomWithRoomAlreadySaysSoAndChangesNothing(t *testing.T) {
	files, m, out, _ := aFullRig()
	m.Budget += 100
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 50}); err != nil {
		t.Fatal(err)
	}
	if len(files.wrote) != 0 || !strings.Contains(out.String(), "nothing to demote") {
		t.Errorf("wrote %v, said:\n%s", files.wrote, out)
	}
}

func TestMakeRoomSkipsAFactWhoseOwnSentenceDoesNotFindIt(t *testing.T) {
	files, m, out, _ := aFullRig()
	// Four facts open with the same eight words: the oldest sorts last by
	// subject, so its question puts it fourth and it is passed over.
	same := "Always run the gate before landing any change, said "
	files.files["zed.md"] = roomFact("zed", "gotcha", "2026-06-01", same+"zed.")
	for _, s := range []string{"a", "b", "c"} {
		files.files[s+"-same.md"] = roomFact(s, "gotcha", "2026-06-02", same+s+".")
	}
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 10}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "zed") {
		t.Errorf("zed was demoted though its question puts it fourth:\n%s", files.eval)
	}
	if !demoted(files, "a-same") || !strings.Contains(out.String(), "skipped zed") {
		t.Errorf("a-same should be the one taken, zed named as skipped:\n%s", out)
	}
}

func TestMakeRoomTakesTheLeastQueriedSubjectAmongFactsOfOneDay(t *testing.T) {
	files, m, out, _ := aFullRig()
	files.files["bravo.md"] = roomFact("bravo", "gotcha", "2026-09-01", "The bravo ledger keeps one line a landing and never rewrites an old line.")
	m.Queries = &queryLog{records: []application.MemoryQueryRecord{
		{At: time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC), Rig: "kiln", Hits: 1, Subjects: []string{"alpha"}},
		{At: time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC), Rig: "kiln", Hits: 1, Subjects: []string{"alpha"}},
	}}
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 10}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "bravo") || demoted(files, "alpha") {
		t.Errorf("the less queried bravo should go before alpha:\n%s", out)
	}
}

func TestMakeRoomThatCannotFreeEnoughRefusesAndChangesNothing(t *testing.T) {
	files, m, out, vault := aFullRig()
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 5000})
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("want a refusal, got %v\n%s", err, out)
	}
	if len(files.wrote) != 0 || len(vault.messages) != 0 {
		t.Errorf("wrote %v, committed %v", files.wrote, vault.messages)
	}
}

func TestMakeRoomDryRunPrintsThePlanAndWritesNothing(t *testing.T) {
	files, m, out, vault := aFullRig()
	before := map[string]string{}
	for k, v := range files.files {
		before[k] = v
	}
	evalBefore := files.eval
	size := renderSize(files)
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.") + 5
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want, DryRun: true}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, line := range []string{
		"would demote alpha", "would demote bravo",
		fmt.Sprintf("render before: %d/%d bytes", size, m.Budget),
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("the plan lacks %q:\n%s", line, out)
		}
	}
	if strings.Contains(out.String(), "would demote charly") || !strings.Contains(out.String(), "render after: ") {
		t.Errorf("the plan:\n%s", out)
	}
	if len(files.wrote) != 0 || len(vault.messages) != 0 || files.eval != evalBefore {
		t.Errorf("a dry run wrote %v, committed %v", files.wrote, vault.messages)
	}
	for k, v := range before {
		if files.files[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	if len(before) != len(files.files) {
		t.Errorf("the facts folder grew")
	}
}

func TestAddWithMakeRoomMakesRoomForItsOwnLineThenAddsIt(t *testing.T) {
	files, m, out, _ := aFullRig()
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: "The clock fixture starts at midnight UTC of the day.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if size := renderSize(files); size > m.Budget {
		t.Errorf("the render is %d/%d after the add", size, m.Budget)
	}
	added := files.files["the-clock-fixture-starts-at.md"]
	if added == "" || demoted(files, "the-clock-fixture-starts-at") {
		t.Errorf("the new fact is missing or demoted:\n%s", added)
	}
	if !demoted(files, "alpha") {
		t.Errorf("the oldest eligible gotcha was not demoted:\n%s", out)
	}
}

func TestAddOverBudgetWithoutMakeRoomPrintsTheCommandAndTheOverage(t *testing.T) {
	files, m, out, _ := aFullRig()
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha,
		Sentence: "The clock fixture starts at midnight UTC of the day.",
	})
	if err != nil {
		t.Fatal(err)
	}
	over := renderSize(files) - m.Budget
	for _, want := range []string{
		fmt.Sprintf("over the budget by %d bytes", over), "mw memory make-room kiln --bytes 0",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the add does not say %q:\n%s", want, out)
		}
	}
	if demoted(files, "alpha") {
		t.Errorf("without --make-room nothing is demoted")
	}
}

// aCrowdedGate is a rig with a current fact "gate" that the question "gate make
// lint" expects, and two current facts of an earlier subject that the question
// finds too: gate is third among them while current, and falls to fourth if it
// stops being current while a current fact of a later subject joins them.
func aCrowdedGate() *editableFiles {
	return &editableFiles{
		files: map[string]string{
			"gate.md":    queryFact("gate", "The gate runs make test then make lint."),
			"alpha-1.md": queryFact("alpha", "The gate make lint step one."),
			"alpha-2.md": queryFact("alpha", "The gate make lint step two."),
		},
		eval: "Q: gate make lint\nexpect: gate\n",
	}
}

func TestRetiringAFactThatAQuestionNoLongerFindsWarnsOfTheQuestionAndRetiresIt(t *testing.T) {
	files, vault := aCrowdedGate(), &recordingVault{}
	files.files["zeta-1.md"] = queryFact("zeta", "The gate make lint step three.")
	var out bytes.Buffer
	if err := anEditableMemory(files, vault, &out).Retire(context.Background(), "kiln", "gate", "no longer true"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make lint) expects gate, which is retired now") {
		t.Errorf("no warning naming the question and the slug:\n%s", out.String())
	}
	if !strings.Contains(files.files["gate.md"], "status: retired") || len(vault.messages) != 1 {
		t.Errorf("the retire did not happen:\n%s\n%v", files.files["gate.md"], vault.messages)
	}
}

func TestRetiringAFactThatAQuestionStillFindsPrintsNoWarning(t *testing.T) {
	files := aCrowdedGate()
	var out bytes.Buffer
	if err := anEditableMemory(files, &recordingVault{}, &out).Retire(context.Background(), "kiln", "gate", "no longer true"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "WARN") {
		t.Errorf("warned though the question still finds the fact:\n%s", out.String())
	}
}

func TestRetiringAFactMergedIntoAnotherReplacesTheExpectWhenTheQuestionFindsTheOther(t *testing.T) {
	for _, reason := range []string{"merged into gate-new", "superseded by gate-new (mw-4)"} {
		files, vault := aCrowdedGate(), &recordingVault{}
		files.files["gate-new.md"] = queryFact("zeta", "The gate runs make test and make lint in the foreground.")
		files.files["alpha-3.md"] = queryFact("alpha", "The gate make lint step three.")
		files.files["alpha-3.md"] = strings.Replace(files.files["alpha-3.md"], "status: current", "status: retired", 1)
		var out bytes.Buffer
		memory := anEditableMemory(files, vault, &out)
		if err := memory.Retire(context.Background(), "kiln", "gate", reason); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "WARN") {
			t.Errorf("%s: warned though the question finds the other fact:\n%s", reason, out.String())
		}
		if !strings.Contains(files.eval, "Q: gate make lint\nexpect: gate-new\n") {
			t.Errorf("%s: the expect was not replaced:\n%s", reason, files.eval)
		}
		out.Reset()
		if err := memory.Eval(context.Background(), "kiln"); err != nil {
			t.Errorf("%s: the eval fails after the retire: %v\n%s", reason, err, out.String())
		}
		if got := strings.Join(vault.paths[0], " "); !strings.Contains(got, "eval.md") || !strings.Contains(got, "gate.md") {
			t.Errorf("%s: the commit lacks a file: %v", reason, vault.paths)
		}
	}
}

func TestRetiringAFactMergedIntoAFactTheQuestionDoesNotFindWarnsOfTheQuestion(t *testing.T) {
	files := aCrowdedGate()
	files.files["zeta-1.md"] = queryFact("zeta", "The gate make lint step three.")
	files.files["gate-new.md"] = queryFact("zeta", "Nothing alike at all.")
	var out bytes.Buffer
	if err := anEditableMemory(files, &recordingVault{}, &out).Retire(context.Background(), "kiln", "gate", "merged into gate-new"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make lint) expects gate, which is retired now, and does not find gate-new") {
		t.Errorf("no warning naming the question:\n%s", out.String())
	}
	if strings.Contains(files.eval, "gate-new") {
		t.Errorf("eval.md was changed:\n%s", files.eval)
	}
}

func TestRetiringWithAReasonNamingAFactThatIsNotCurrentChangesNoExpect(t *testing.T) {
	files := aCrowdedGate()
	files.files["zeta-1.md"] = queryFact("zeta", "The gate make lint step three.")
	var out bytes.Buffer
	if err := anEditableMemory(files, &recordingVault{}, &out).Retire(context.Background(), "kiln", "gate", "merged into nothing-here"); err != nil {
		t.Fatal(err)
	}
	if files.eval != "Q: gate make lint\nexpect: gate\n" || !strings.Contains(out.String(), "WARN: eval question at line 1") {
		t.Errorf("eval.md:\n%s\n%s", files.eval, out.String())
	}
}

func TestFlaggingAFactThatAQuestionNoLongerFindsWarnsOfTheQuestionAndFlagsIt(t *testing.T) {
	files, vault := aCrowdedGate(), &recordingVault{}
	files.files["zeta-1.md"] = queryFact("zeta", "The gate make lint step three.")
	var out bytes.Buffer
	if err := anEditableMemory(files, vault, &out).Recheck(context.Background(), "kiln", "gate", "may have changed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make lint) expects gate, which is flagged to recheck now") {
		t.Errorf("no warning naming the question and the slug:\n%s", out.String())
	}
	if !strings.Contains(files.files["gate.md"], "status: recheck") || len(vault.messages) != 1 {
		t.Errorf("the recheck did not happen:\n%s\n%v", files.files["gate.md"], vault.messages)
	}
}

func TestFlaggingAFactThatAQuestionStillFindsPrintsNoWarning(t *testing.T) {
	files := aCrowdedGate()
	var out bytes.Buffer
	if err := anEditableMemory(files, &recordingVault{}, &out).Recheck(context.Background(), "kiln", "gate", "may have changed"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "WARN") {
		t.Errorf("warned though the question still finds the fact:\n%s", out.String())
	}
}

func TestAddingAFactThatPushesAnExpectedFactOutOfAQuestionsTopResultsWarnsOfTheQuestion(t *testing.T) {
	files := aCrowdedGate()
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "aaa", Source: "mw-2", Kind: application.FactGotcha, Slug: "gate-more",
		Sentence: "The gate make lint step zero.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN: eval question at line 1 (gate make lint) expects gate") {
		t.Errorf("no warning naming the question:\n%s", out.String())
	}
	if _, ok := files.files["gate-more.md"]; !ok {
		t.Errorf("the fact was not added")
	}
}

func TestAddingAFactThatPushesNothingOutPrintsNoQuestionWarning(t *testing.T) {
	files := aCrowdedGate()
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "zzz", Source: "mw-2", Kind: application.FactGotcha, Slug: "gate-more",
		Sentence: "The gate make lint step last.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "WARN: eval question") {
		t.Errorf("warned though nothing was pushed out:\n%s", out.String())
	}
}

func TestSupersedeByRetiresTheFactWithAReasonNamingTheOtherAndAddsNoFact(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	files.files["gate-new.md"] = queryFact("gate", "The gate runs make test and make lint in the foreground.")
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", By: "gate-new",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files.files) != 2 {
		t.Errorf("a fact was added: %v", files.files)
	}
	for _, want := range []string{"status: retired", "superseded by gate-new"} {
		if !strings.Contains(files.files["gate.md"], want) {
			t.Errorf("gate.md lacks %q:\n%s", want, files.files["gate.md"])
		}
	}
	if !strings.Contains(files.files["gate-new.md"], "status: current") {
		t.Errorf("the other fact changed:\n%s", files.files["gate-new.md"])
	}
	if len(vault.messages) != 1 {
		t.Errorf("expected one commit, got %v", vault.messages)
	}
}

func TestSupersedeByRefusesAMissingOtherFactAndChangesNothing(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	before := files.files["gate.md"]
	err := anEditableMemory(files, vault, &bytes.Buffer{}).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", By: "nothing",
	})
	if err == nil || !strings.Contains(err.Error(), `no fact "nothing"`) {
		t.Fatalf("expected a refusal naming the missing fact, got %v", err)
	}
	if files.files["gate.md"] != before || len(vault.messages) != 0 {
		t.Errorf("something was written:\n%s\n%v", files.files["gate.md"], vault.messages)
	}
}

func TestSupersedeByRefusesAFactThatIsNotCurrentOrIsTheFactItself(t *testing.T) {
	files := demotable()
	files.files["gone.md"] = strings.Replace(queryFact("gate", "Gone."), "status: current", "status: retired", 1)
	for _, by := range []string{"gone", "gate"} {
		err := anEditableMemory(files, &recordingVault{}, &bytes.Buffer{}).Supersede(context.Background(), application.MemorySupersede{
			Rig: "kiln", Old: "gate", By: by,
		})
		if err == nil {
			t.Errorf("--by %s: expected a refusal", by)
		}
	}
}

func TestSupersedeByRefusesANewSentenceSlugOrSourceAlongsideIt(t *testing.T) {
	files := demotable()
	files.files["gate-new.md"] = queryFact("gate", "The gate is new.")
	err := anEditableMemory(files, &recordingVault{}, &bytes.Buffer{}).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "gate", By: "gate-new", Sentence: "Another.",
	})
	if err == nil || !strings.Contains(err.Error(), "--by") {
		t.Errorf("expected a refusal naming --by, got %v", err)
	}
}

// aDecisionRig is a rig whose gotchas are all too new to take (the clock says
// 2026-10-18), so make-room has only decisions to look at: 'His' and 'Decided by
// the Governor' decisions and a plain one, each over 14 days old, a plain one of
// 15 days and one of 13. The budget is the render's size.
func aDecisionRig() (*editableFiles, application.Memory, *bytes.Buffer) {
	files := &editableFiles{files: map[string]string{
		"his.md":      roomFact("rules", "decision", "2026-06-01", "His rule is that a story never touches the target branch."),
		"gov.md":      roomFact("rules", "decision", "2026-06-02", "Decided by the Governor: a charter changes only on his word."),
		"fifteen.md":  roomFact("fifteen", "decision", "2026-10-03", "The fifteen daemon logs every claim into its own journal file."),
		"thirteen.md": roomFact("thirteen", "decision", "2026-10-05", "The thirteen planner keeps one branch for each story it takes."),
		"new.md":      roomFact("fresh", "gotcha", "2026-10-17", "The fresh gateway drops a message whose body is larger than the cap."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	m.Vault = &recordingVault{}
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	return files, m, &out
}

func TestMakeRoomGoesOnToDecisionsOver14DaysWhenNoGotchaQualifies(t *testing.T) {
	files, m, out := aDecisionRig()
	want := roomLine("fifteen", "The fifteen daemon logs every claim into its own journal file.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for slug, isDemoted := range map[string]bool{
		"fifteen": true, "thirteen": false, "his": false, "gov": false, "new": false,
	} {
		if demoted(files, slug) != isDemoted {
			t.Errorf("%s demoted = %v, want %v\n%s", slug, demoted(files, slug), isDemoted, out)
		}
	}
	var evalOut bytes.Buffer
	m.Out = &evalOut
	if err := m.Eval(context.Background(), "kiln"); err != nil {
		t.Fatalf("eval fails after make-room: %v\n%s", err, evalOut.String())
	}
}

// The Governor's own rule is never offered for demotion, wherever in its
// sentence it names him (mw-gq6.1000).
func TestMakeRoomNeverTakesASentenceThatNamesTheGovernorAnywhere(t *testing.T) {
	for name, sentence := range map[string]string{
		"in brackets":    "TDD and BDD, as normal (the Governor, 2026-09-24): every story test-first and green.",
		"later":          "Every story goes test-first, as the Governor ruled on the second of September.",
		"possessive":     "Every story goes test-first, by the Governor's standing rule for this rig.",
		"his words":      "Every story goes test-first, and a charter changes only on his words.",
		"opens with His": "His rule is that every story goes test-first.",
	} {
		t.Run(name, func(t *testing.T) {
			files, m, out := aDecisionRig()
			files.files["named.md"] = roomFact("named", "decision", "2026-05-01", sentence)
			list, _ := application.LoadRigFacts(files.files)
			m.Budget = len(application.RenderRigMemory("About.", list))
			want := roomLine("fifteen", "The fifteen daemon logs every claim into its own journal file.")
			if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if demoted(files, "named") {
				t.Errorf("a sentence naming the Governor was demoted:\n%s", out)
			}
			if !demoted(files, "fifteen") {
				t.Errorf("the plain decision was not demoted:\n%s", out)
			}
			if !strings.Contains(out.String(), "skipped named (the Governor's)") {
				t.Errorf("no 'skipped named (the Governor's)' line:\n%s", out)
			}
		})
	}
}

// A Builder's decision placed with the tail 'PROVISIONAL, the Governor to
// confirm' is not the Governor's word: make-room takes it. One that says
// 'Decided by the Governor' is still skipped (mw-gq6.1468).
func TestMakeRoomTakesAProvisionalDecisionButNotOneDecidedByTheGovernor(t *testing.T) {
	files, m, out := aDecisionRig()
	files.files["prov.md"] = roomFact("prov", "decision", "2026-05-01", "The prov rows are one file each; PROVISIONAL, the Governor to confirm.")
	files.files["decided.md"] = roomFact("decided", "decision", "2026-05-02", "Decided by the Governor 2026-05-01: the decided rows are one file each.")
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	want := roomLine("prov", "The prov rows are one file each; PROVISIONAL, the Governor to confirm.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "prov") {
		t.Errorf("the provisional decision was not demoted:\n%s", out)
	}
	if demoted(files, "decided") {
		t.Errorf("a decision decided by the Governor was demoted:\n%s", out)
	}
	if !strings.Contains(out.String(), "skipped decided (the Governor's)") {
		t.Errorf("no 'skipped decided (the Governor's)' line:\n%s", out)
	}
	if strings.Contains(out.String(), "skipped prov (the Governor's)") {
		t.Errorf("the provisional decision was called the Governor's:\n%s", out)
	}
}

func TestMakeRoomTakesGotchasBeforeDecisionsOfAnyAge(t *testing.T) {
	files, m, out, _ := aFullRig()
	// dec.md is a decision of 2026-07-01, older than every gotcha: it still waits.
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "alpha") || demoted(files, "dec") {
		t.Errorf("gotchas go first:\n%s", out)
	}
}

func TestMakeRoomTakesOldDecisionsAfterTheGotchasAreUsedUp(t *testing.T) {
	files, m, out, _ := aFullRig()
	// Every plain gotcha plus the decision are needed: dec is taken last.
	var gotchas int
	for _, s := range []struct{ subject, sentence string }{
		{"alpha", "The alpha service restarts only after its socket file is removed by hand."},
		{"bravo", "The bravo ledger keeps one line a landing and never rewrites an old line."},
		{"charly", "The charly fixture builds its vault in a temporary directory every run."},
		{"rules", "Landings always go through the merge slot of the host."},
	} {
		gotchas += roomLine(s.subject, s.sentence)
	}
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: gotchas}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, slug := range []string{"alpha", "bravo", "charly", "dec"} {
		if !demoted(files, slug) {
			t.Errorf("%s was not demoted:\n%s", slug, out)
		}
	}
	for _, slug := range []string{"his", "gov", "two", "one"} {
		if demoted(files, slug) {
			t.Errorf("%s was demoted:\n%s", slug, out)
		}
	}
}

func TestMakeRoomNeverTakesAHisOrGovernorDecisionOrOneOf14DaysOrLess(t *testing.T) {
	files, m, out := aDecisionRig()
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 5000})
	if err == nil {
		t.Fatalf("want a refusal\n%s", out)
	}
	for _, slug := range []string{"his", "gov", "thirteen", "new", "fifteen"} {
		if demoted(files, slug) {
			t.Errorf("%s was demoted though the make-room refused", slug)
		}
	}
	// A decision of exactly 14 days is not older than 14 days.
	files.files["fourteen.md"] = roomFact("fourteen", "decision", "2026-10-04", "The fourteen relay forwards each mail to the mayor at once.")
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: roomLine("fourteen", "The fourteen relay forwards each mail to the mayor at once.") + roomLine("fifteen", "The fifteen daemon logs every claim into its own journal file.")}); err == nil {
		t.Errorf("want a refusal: only fifteen qualifies")
	}
	if demoted(files, "fourteen") {
		t.Errorf("a decision of exactly 14 days was demoted")
	}
}

func TestMakeRoomTriesTheSubjectPlusFirstWordsBeforeSkippingADecision(t *testing.T) {
	files, m, out := aDecisionRig()
	// Four decisions open with the same eight words; zed is oldest but sorts last
	// by subject among them, so its first words rank it fourth. Its subject plus
	// the first words finds it.
	same := "Always run the gate before landing any change, said "
	files.files["zed.md"] = roomFact("zed", "decision", "2026-06-01", same+"zed.")
	for _, s := range []string{"a", "b", "c"} {
		files.files[s+"-same.md"] = roomFact(s, "decision", "2026-06-02", same+s+".")
	}
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	want := roomLine("zed", same+"zed.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want, DryRun: true}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "would demote zed  (Q: zed Always run the gate before landing any change,") {
		t.Errorf("zed should be taken with its subject in the question:\n%s", out)
	}
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "zed") || !strings.Contains(files.eval, "Q: zed Always run the gate") {
		t.Errorf("zed is not demoted with that question:\n%s", files.eval)
	}
	var evalOut bytes.Buffer
	m.Out = &evalOut
	if err := m.Eval(context.Background(), "kiln"); err != nil {
		t.Fatalf("eval fails after make-room: %v\n%s", err, evalOut.String())
	}
}

func TestMakeRoomRefusalNamesBothCategoriesAndTheDecisionsSkipped(t *testing.T) {
	files, m, out := aDecisionRig()
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 5000})
	if err == nil {
		t.Fatalf("want a refusal\n%s", out)
	}
	for _, want := range []string{
		"no gotcha or decision over 14 days qualifies to demote",
		"1 decision skipped",
		"nothing was changed",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	if len(files.wrote) != 0 {
		t.Errorf("wrote %v", files.wrote)
	}
}

// folderFiles is a seat's rigs directory in memory that, unlike queryFiles,
// has a folder only for the rigs written to.
type folderFiles struct{ rigs map[string]map[string]string }

func (f folderFiles) ReadRigFacts(_ context.Context, _, rig string) (string, map[string]string, bool, error) {
	files, ok := f.rigs[rig]
	return "", files, ok, nil
}
func (f folderFiles) WriteRigFact(_ context.Context, _, rig, slug, text string) (string, error) {
	if f.rigs[rig] == nil {
		f.rigs[rig] = map[string]string{}
	}
	f.rigs[rig][slug+".md"] = text
	return slug, nil
}
func (f folderFiles) ReadRigEval(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}
func (f folderFiles) WriteRigEval(context.Context, string, string, string) (string, error) {
	return "", nil
}

// flatOnly says a rig keeps a flat memory file and no facts folder.
type flatOnly map[string]bool

func (f flatOnly) ReadRigMemoryFiles(_ context.Context, _, rig string) (application.RigMemoryFiles, error) {
	return application.RigMemoryFiles{HasMemory: f[rig]}, nil
}
func (flatOnly) WriteRigAbout(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (flatOnly) RemoveRigMemoryFiles(context.Context, string, string) error { return nil }

func aNewRigMemory(files folderFiles, out *bytes.Buffer) application.Memory {
	return application.Memory{
		Files: files, Legacy: flatOnly{"flatrig": true}, Seat: "builder", Out: out,
		Configured: func(rig string) bool { return rig == "newrig" || rig == "flatrig" },
		Now:        func() time.Time { return time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC) },
	}
}

func TestARigInTheConfigWithNoFolderTakesItsFirstAddAndListsEmptyBefore(t *testing.T) {
	ctx := context.Background()
	files := folderFiles{rigs: map[string]map[string]string{}}
	var out bytes.Buffer
	memory := aNewRigMemory(files, &out)

	if err := memory.List(ctx, application.MemoryList{Rig: "newrig"}); err != nil {
		t.Fatalf("list of a configured rig with no folder: %v", err)
	}
	if err := memory.Add(ctx, application.MemoryAdd{
		Rig: "newrig", Subject: "bd", Source: "mw-1", Kind: application.FactGotcha, Sentence: "Use -C with bd.",
	}); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if _, ok := files.rigs["newrig"]["use-c-with-bd.md"]; !ok {
		t.Errorf("the fact was not written: %v", files.rigs)
	}
	if !strings.Contains(out.String(), "added use-c-with-bd") {
		t.Errorf("output %q", out.String())
	}
}

func TestARigTheConfigDoesNotNameIsStillRefused(t *testing.T) {
	ctx := context.Background()
	files := folderFiles{rigs: map[string]map[string]string{}}
	memory := aNewRigMemory(files, &bytes.Buffer{})

	err := memory.Add(ctx, application.MemoryAdd{
		Rig: "stranger", Subject: "bd", Source: "mw-1", Kind: application.FactGotcha, Sentence: "Use -C with bd.",
	})
	if err == nil || !strings.Contains(err.Error(), `no rig "stranger"`) {
		t.Errorf("add to a rig the config does not name: %v", err)
	}
	if len(files.rigs) != 0 {
		t.Errorf("a folder was made: %v", files.rigs)
	}
	if err := memory.List(ctx, application.MemoryList{Rig: "stranger"}); err == nil {
		t.Errorf("list of a rig the config does not name did not refuse")
	}
}

func TestAConfiguredRigThatKeepsAFlatMemoryFileIsNotGivenAFolderBesideIt(t *testing.T) {
	files := folderFiles{rigs: map[string]map[string]string{}}
	memory := aNewRigMemory(files, &bytes.Buffer{})
	err := memory.List(context.Background(), application.MemoryList{Rig: "flatrig"})
	if err == nil || !strings.Contains(err.Error(), `no rig "flatrig"`) {
		t.Errorf("list of a flat-file rig: %v", err)
	}
}

// aYoungRig is a rig of under a fortnight (the clock says 2026-10-18): no decision
// is over 14 days old and no gotcha over 2, so the age rules of make-room take
// none of them. Two of its decisions, 4 and 5 days old, cite a story that has
// landed; two gotchas, of yesterday, cite a story still open or none. The budget
// is the render's size.
func aYoungRig() (*editableFiles, application.Memory, *bytes.Buffer) {
	fact := func(subject, kind, since, source, sentence string) string {
		return "---\nsubject: " + subject + "\nkind: " + kind + "\nstatus: current\nsource: " + source + "\nsince: " + since + "\n---\n\n" + sentence + "\n"
	}
	files := &editableFiles{files: map[string]string{
		"zulu-socket-path.md": fact("zulu", "decision", "2026-10-14", "mw-10", "The zulu socket lives under the run directory of the host."),
		"yankee-lease-ttl.md": fact("yankee", "decision", "2026-10-13", "mw-11", "The yankee lease is renewed by every heartbeat of the session."),
		"xray-open-story.md":  fact("xray", "gotcha", "2026-10-17", "mw-12", "The xray probe is still being built by a running story."),
		"whiskey-by-hand.md":  fact("whiskey", "gotcha", "2026-10-17", "mayor:2026-10-17", "The whiskey cache is emptied by hand before each restart."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
		landed := map[string]bool{}
		for _, id := range ids {
			landed[id] = id == "mw-10" || id == "mw-11"
		}
		return landed, nil
	}
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	return files, m, &out
}

func TestMakeRoomOnAYoungRigListsTheFactsOfLandedStoriesOldestFirstEachWithAQuestionOfFourTerms(t *testing.T) {
	files, m, out := aYoungRig()
	want := roomLine("zulu", "The zulu socket lives under the run directory of the host.") +
		roomLine("yankee", "The yankee lease is renewed by every heartbeat of the session.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want, DryRun: true}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := out.String()
	yankee, zulu := strings.Index(got, "would demote yankee-lease-ttl  (Q: The yankee lease is renewed by every heartbeat)"), strings.Index(got, "would demote zulu-socket-path  (Q: The zulu socket lives under the run directory)")
	if yankee < 0 || zulu < 0 || yankee > zulu {
		t.Errorf("want both landed facts, the older yankee first:\n%s", got)
	}
	if strings.Contains(got, "xray") || strings.Contains(got, "whiskey") {
		t.Errorf("a fact of an open story or of no story was listed:\n%s", got)
	}
	if len(files.wrote) != 0 {
		t.Errorf("a dry run wrote %v", files.wrote)
	}
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "zulu-socket-path") || !demoted(files, "yankee-lease-ttl") || demoted(files, "xray-open-story") {
		t.Errorf("the wrong facts were demoted:\n%s", out)
	}
	if !strings.Contains(files.eval, "Q: The yankee lease is renewed by every heartbeat\nexpect: yankee-lease-ttl") {
		t.Errorf("eval.md lacks the question of four terms:\n%s", files.eval)
	}
	var evalOut bytes.Buffer
	m.Out = &evalOut
	if err := m.Eval(context.Background(), "kiln"); err != nil {
		t.Fatalf("eval fails after make-room: %v\n%s", err, evalOut.String())
	}
}

func TestMakeRoomOnAYoungRigWithNoLandingsReaderTakesNothingYoung(t *testing.T) {
	files, m, out := aYoungRig()
	m.Landed = nil
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 10}); err == nil {
		t.Fatalf("want a refusal\n%s", out)
	}
	if len(files.wrote) != 0 {
		t.Errorf("wrote %v", files.wrote)
	}
}

func TestMakeRoomTakesADecisionOfOneFileYoungerThan14DaysOldestFirst(t *testing.T) {
	files, m, out := aDecisionRig()
	files.files["file-new.md"] = roomFact("application/mainred.go", "decision", "2026-10-10", "The main red run keeps its log beside the run record of the story.")
	files.files["file-newer.md"] = roomFact("application/note.go", "decision", "2026-10-12", "The note to a builder is typed into its live session by the runner.")
	files.files["file-today.md"] = roomFact("application/check.go", "decision", "2026-10-17", "The check deadline is set by its wait flag alone for a whole check.")
	files.files["general-new.md"] = roomFact("general", "decision", "2026-10-09", "The general rule of the rig is to keep every commit small and plain.")
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	want := roomLine("application/mainred.go", "The main red run keeps its log beside the run record of the story.") +
		roomLine("application/note.go", "The note to a builder is typed into its live session by the runner.")
	// fifteen (over 14 days, any subject) goes first, then the file decisions oldest first.
	want += roomLine("fifteen", "The fifteen daemon logs every claim into its own journal file.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for slug, isDemoted := range map[string]bool{
		"fifteen": true, "file-new": true, "file-newer": true,
		"file-today": false, "general-new": false, "thirteen": false, "new": false,
	} {
		if demoted(files, slug) != isDemoted {
			t.Errorf("%s demoted = %v, want %v\n%s", slug, demoted(files, slug), isDemoted, out)
		}
	}
}

func TestDemoteAutoQuestionBuildsAQuestionOfFourTermsAndChecksItPasses(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	var out bytes.Buffer
	m := anEditableMemory(files, vault, &out)
	if err := m.DemoteAuto(context.Background(), "kiln", "gate"); err != nil {
		t.Fatal(err)
	}
	if want := "Q: where is the tmux socket\nexpect: other\n\nQ: The gate runs make test then make lint.\nexpect: gate\n"; files.eval != want {
		t.Errorf("eval.md:\n%q\nwant\n%q", files.eval, want)
	}
	if !demoted(files, "gate") {
		t.Errorf("the fact is not demoted")
	}
}

func TestDemoteAutoQuestionRefusesAndChangesNothingWhenNoQuestionPutsTheFactInTheTop3(t *testing.T) {
	files := &editableFiles{files: map[string]string{
		"gate.md": queryFact("gate", "The gate runs make test then make lint."),
		"g1.md":   queryFact("gate", "The gate runs make test then make lint, first."),
		"g2.md":   queryFact("gate", "The gate runs make test then make lint, second."),
		"g3.md":   queryFact("gate", "The gate runs make test then make lint, third."),
	}}
	vault := &recordingVault{}
	err := anEditableMemory(files, vault, &bytes.Buffer{}).DemoteAuto(context.Background(), "kiln", "gate")
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if len(files.wrote) != 0 || len(vault.messages) != 0 {
		t.Errorf("wrote %v, committed %v", files.wrote, vault.messages)
	}
}

func TestAddBootNoWithAQuestionWritesTheFactDemotedAndTheQuestionToTheEval(t *testing.T) {
	files, vault := demotable(), &recordingVault{}
	var out bytes.Buffer
	err := anEditableMemory(files, vault, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "lint", Source: "mw-5", Kind: application.FactDecision, Slug: "lint-vet",
		Sentence: "The lint target is go vet over every package.", NoBoot: true, Question: "lint vet",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !demoted(files, "lint-vet") || !strings.Contains(files.files["lint-vet.md"], "status: current") {
		t.Errorf("the fact is not written demoted:\n%s", files.files["lint-vet.md"])
	}
	if want := "Q: where is the tmux socket\nexpect: other\n\nQ: lint vet\nexpect: lint-vet\n"; files.eval != want {
		t.Errorf("eval.md:\n%q\nwant\n%q", files.eval, want)
	}
	if len(vault.paths) != 1 || len(vault.paths[0]) != 2 {
		t.Errorf("want one commit of the eval and the fact, got %v", vault.paths)
	}
}

func TestAddBootNoRefusesWithoutAQuestionOrWithOneThatDoesNotFindTheFact(t *testing.T) {
	for name, question := range map[string]string{"no question": "", "a question that misses": "unrelated words"} {
		files, vault := demotable(), &recordingVault{}
		err := anEditableMemory(files, vault, &bytes.Buffer{}).Add(context.Background(), application.MemoryAdd{
			Rig: "kiln", Subject: "lint", Source: "mw-5", Kind: application.FactDecision, Slug: "lint-vet",
			Sentence: "The lint target is go vet over every package.", NoBoot: true, Question: question,
		})
		if err == nil {
			t.Errorf("%s: want a refusal", name)
		}
		if _, ok := files.files["lint-vet.md"]; ok || len(files.wrote) != 0 || len(vault.messages) != 0 {
			t.Errorf("%s: wrote %v, committed %v", name, files.wrote, vault.messages)
		}
	}
}

func TestAQuestionWithoutBootNoIsRefused(t *testing.T) {
	files := demotable()
	err := anEditableMemory(files, &recordingVault{}, &bytes.Buffer{}).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "lint", Source: "mw-5", Kind: application.FactDecision, Slug: "lint-vet",
		Sentence: "The lint target is go vet over every package.", Question: "lint vet",
	})
	if err == nil || !strings.Contains(err.Error(), "--boot no") {
		t.Errorf("got %v", err)
	}
}

func TestAStoryLandedIsClosedAndNotSupersededOrNeverReleased(t *testing.T) {
	for _, c := range []struct {
		status, reason string
		want           bool
	}{
		{application.StatusClosed, "Closed", true},
		{application.StatusClosed, "", true},
		{application.StatusClosed, "Superseded by mw-9", false},
		{application.StatusClosed, "never released", false},
		{"open", "", false},
		{"in_progress", "", false},
	} {
		got := application.StoryLanded(application.StoryDetail{Status: c.status, CloseReason: c.reason})
		if got != c.want {
			t.Errorf("%s %q: got %v, want %v", c.status, c.reason, got, c.want)
		}
	}
}

// aDayOldRig adds, through Add, one landed gotcha for each name on 2026-10-14,
// a minute after the one before, then puts the clock back to the day it had
// (2026-10-18) and sets the budget to what the render is: a rig whose boot facts
// all have the same since, 4 days ago, so a landed story's fact is old enough to
// take. Every sentence is of one length, so any one demotion frees what another would.
func aDayOldRig(t *testing.T, names ...string) (*editableFiles, application.Memory, *bytes.Buffer) {
	t.Helper()
	files := &editableFiles{files: map[string]string{}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	today := m.Now
	at := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	m.Now = func() time.Time { return at }
	m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
		landed := map[string]bool{}
		for _, id := range ids {
			landed[id] = true
		}
		return landed, nil
	}
	for _, name := range names {
		err := m.Add(context.Background(), application.MemoryAdd{
			Rig: "kiln", Slug: name + "-probe-port", Subject: name, Source: "mw-5", Kind: application.FactGotcha,
			Sentence: "The " + name + " probe answers only on its own port.",
		})
		if err != nil {
			t.Fatalf("%v\n%s", err, &out)
		}
		at = at.Add(time.Minute)
	}
	m.Now = today
	m.Budget = renderSize(files)
	out.Reset()
	return files, m, &out
}

func TestMakeRoomDoesNotDemoteTheFactJustAdded(t *testing.T) {
	// alfa, added last, sorts first by slug and has no queries: the old tie-break took it.
	files, m, out := aDayOldRig(t, "zulu", "yank", "xray", "alfa")
	want := roomLine("zulu", "The zulu probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "alfa-probe-port") || !demoted(files, "zulu-probe-port") {
		t.Errorf("want zulu, the first placed of one day, demoted and alfa, the last, kept:\n%s", out)
	}
	if demoted(files, "yank-probe-port") || demoted(files, "xray-probe-port") {
		t.Errorf("one demotion frees enough, but more went:\n%s", out)
	}
}

func TestMakeRoomDemotesTheFactJustAddedWhenItIsTheOnlyOneOfItsRank(t *testing.T) {
	files, m, out := aDayOldRig(t, "zulu")
	// The older fact's story is not landed, so the new one is the only one make-room may take.
	files.files["old-open.md"] = roomFact("old", "gotcha", "2026-10-18", "The old probe answers only on its own port.")
	m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
		return map[string]bool{"mw-5": true}, nil
	}
	m.Budget = renderSize(files)
	want := roomLine("zulu", "The zulu probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "zulu-probe-port") {
		t.Errorf("the only fact make-room may take should go:\n%s", out)
	}
}

func TestMakeRoomOfFactsOfDifferentDaysStillTakesTheOldestFirst(t *testing.T) {
	files := &editableFiles{files: map[string]string{}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
		return map[string]bool{"mw-5": true}, nil
	}
	for i, name := range []string{"zulu", "yank", "alfa"} { // the oldest day has the last slug
		at := time.Date(2026, 10, 14+i, 9, 0, 0, 0, time.UTC)
		m.Now = func() time.Time { return at }
		err := m.Add(context.Background(), application.MemoryAdd{
			Rig: "kiln", Slug: name + "-probe-port", Subject: name, Source: "mw-5", Kind: application.FactGotcha,
			Sentence: "The " + name + " probe answers only on its own port.",
		})
		if err != nil {
			t.Fatalf("%v\n%s", err, &out)
		}
	}
	m.Now = func() time.Time { return time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC) }
	m.Budget = renderSize(files)
	want := roomLine("zulu", "The zulu probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	if !demoted(files, "zulu-probe-port") || demoted(files, "alfa-probe-port") || demoted(files, "yank-probe-port") {
		t.Errorf("want only zulu, of the oldest day, demoted:\n%s", &out)
	}
}

func TestAddWithMakeRoomOnADayOldRigDemotesAnOlderFactNotTheOneItAdds(t *testing.T) {
	files, m, out := aDayOldRig(t, "zulu", "yank", "xray")
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Slug: "alfa-probe-port", Subject: "alfa", Source: "mw-5", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: "The alfa probe answers only on its own port.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "alfa-probe-port") || files.files["alfa-probe-port.md"] == "" {
		t.Errorf("the fact just added is missing or demoted:\n%s", out)
	}
	if !demoted(files, "zulu-probe-port") {
		t.Errorf("the first placed fact should have made the room:\n%s", out)
	}
	if size := renderSize(files); size > m.Budget {
		t.Errorf("the render is %d/%d after the add", size, m.Budget)
	}
}

// aLandedStoryRig is a rig at its budget whose only facts cite a story that has
// landed (mw-5), each placed on the day its name says, the clock being 2026-10-18.
func aLandedStoryRig(kind string, placed map[string]string) (*editableFiles, application.Memory, *bytes.Buffer) {
	files := &editableFiles{files: map[string]string{}}
	for name, since := range placed {
		files.files[name+".md"] = "---\nsubject: general\nkind: " + kind + "\nstatus: current\nsource: mw-5\nsince: " + since + "\n---\n\nThe " + name + " probe answers only on its own port.\n"
	}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
		landed := map[string]bool{}
		for _, id := range ids {
			landed[id] = true
		}
		return landed, nil
	}
	m.Budget = renderSize(files)
	return files, m, &out
}

func TestMakeRoomNeverTakesALandedStorysFactPlacedWithinKeepDays(t *testing.T) {
	for _, kind := range []string{"gotcha", "decision"} {
		t.Run(kind+" placed today", func(t *testing.T) {
			files, m, out := aLandedStoryRig(kind, map[string]string{"zulu": "2026-10-18", "yank": "2026-10-17"})
			err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 10})
			if err == nil {
				t.Fatalf("want a refusal: only facts of a landed story placed within %d days\n%s", application.MakeRoomKeepDays, out)
			}
			if len(files.wrote) != 0 || demoted(files, "zulu") || demoted(files, "yank") {
				t.Errorf("a fact placed within %d days was taken: wrote %v\n%s", application.MakeRoomKeepDays, files.wrote, out)
			}
		})
	}
	t.Run("decision placed 3 days ago", func(t *testing.T) {
		files, m, out := aLandedStoryRig("decision", map[string]string{"zulu": "2026-10-18", "yank": "2026-10-15"})
		want := roomLine("general", "The yank probe answers only on its own port.")
		if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if !demoted(files, "yank") || demoted(files, "zulu") {
			t.Errorf("want the fact of 3 days ago taken and today's kept:\n%s", out)
		}
	})
}

func TestMakeRoomTakesAnOlderGotchaBeforeALandedStorysDecision(t *testing.T) {
	files, m, out := aLandedStoryRig("decision", map[string]string{"zulu": "2026-10-10"})
	files.files["alfa.md"] = "---\nsubject: alfa\nkind: gotcha\nstatus: current\nsource: mw-5\nsince: 2026-10-15\n---\n\nThe alfa probe answers only on its own port.\n"
	m.Budget = renderSize(files)
	want := roomLine("alfa", "The alfa probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "alfa") || demoted(files, "zulu") {
		t.Errorf("want the older gotcha taken before the landed story's decision:\n%s", out)
	}
}

// aTodaysFilesRig is a rig at its budget whose boot facts were all placed today
// (the clock says 2026-10-18 12:00): four of files of the rig, oldest placed
// first (zulu, yank, xray, wolf, the last the fact just added), one of file
// application/gov.go that names the Governor and one of subject 'general', both
// placed before them all. Nothing is old enough for the older tiers.
func aTodaysFilesRig() (*editableFiles, application.Memory, *bytes.Buffer) {
	placed := func(subject, at, sentence string) string {
		return "---\nsubject: " + subject + "\nkind: gotcha\nstatus: current\nsource: mw-1\nsince: 2026-10-18\nplaced: 2026-10-18T" + at + "Z\n---\n\n" + sentence + "\n"
	}
	files := &editableFiles{files: map[string]string{
		"gov.md":   placed("application/gov.go", "06:00:00", "Decided by the Governor: the gov file keeps its lock for the whole run."),
		"plain.md": placed("general", "06:30:00", "The plain probe answers only on its own port."),
		"zulu.md":  placed("application/zulu.go", "09:00:00", "The zulu probe answers only on its own port."),
		"yank.md":  placed("application/yank.go", "09:01:00", "The yank probe answers only on its own port."),
		"xray.md":  placed("application/xray.go", "09:02:00", "The xray probe answers only on its own port."),
		"wolf.md":  placed("application/wolf.go", "09:03:00", "The wolf probe answers only on its own port."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	m.Budget = renderSize(files)
	return files, m, &out
}

func TestMakeRoomOnARigOfFactsPlacedTodayTakesNoneOfThemAndChangesNothing(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	want := roomLine("application/zulu.go", "The zulu probe answers only on its own port.")
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want})
	if err == nil {
		t.Fatalf("want a refusal: every fact was placed within %d days\n%s", application.MakeRoomKeepDays, out)
	}
	if !strings.Contains(err.Error(), "nothing was changed") || !strings.Contains(err.Error(), "placed within") {
		t.Errorf("want the refusal to say fresh facts are kept and nothing changed: %v", err)
	}
	if len(files.wrote) != 0 {
		t.Errorf("wrote %v\n%s", files.wrote, out)
	}
	for _, slug := range []string{"zulu", "yank", "xray", "wolf", "gov", "plain"} {
		if demoted(files, slug) {
			t.Errorf("%s was demoted though placed within %d days\n%s", slug, application.MakeRoomKeepDays, out)
		}
	}
}

// three adds with --make-room in a row on a rig at budget, as a Builder's closing
// comment places its lines: none may demote a fact placed minutes before.
func TestThreeAddsWithMakeRoomInARowDemoteNoneOfTheThree(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	files.files["alfa.md"] = roomFact("alfa", "gotcha", "2026-10-10", "The alfa probe answers only on its own port.")
	files.files["bravo.md"] = roomFact("bravo", "gotcha", "2026-10-11", "The bravo probe answers only on its own port.")
	files.files["charly.md"] = roomFact("charly", "gotcha", "2026-10-12", "The charly probe answers only on its own port.")
	files.files["delta.md"] = roomFact("delta", "gotcha", "2026-10-13", "The delta probe answers only on its own port.")
	files.files["echo.md"] = roomFact("echo", "gotcha", "2026-10-14", "The echo probe answers only on its own port.")
	m.Budget = renderSize(files)
	for _, slug := range []string{"one", "two", "three"} {
		err := m.Add(context.Background(), application.MemoryAdd{
			Rig: "kiln", Slug: slug, Subject: "application/" + slug + ".go", Source: "mw-9", Kind: application.FactGotcha, MakeRoom: true,
			Sentence: "The " + slug + " probe answers only on its own port.",
		})
		if err != nil {
			t.Fatalf("add %s: %v\n%s", slug, err, out)
		}
		m.Now = func() time.Time { return time.Date(2026, 10, 18, 12, 5, 0, 0, time.UTC) }
	}
	for _, slug := range []string{"one", "two", "three"} {
		if files.files[slug+".md"] == "" || demoted(files, slug) {
			t.Errorf("%s, just placed, is missing or demoted:\n%s", slug, out)
		}
	}
	for _, slug := range []string{"zulu", "yank", "xray", "wolf"} {
		if demoted(files, slug) {
			t.Errorf("%s, placed today, was demoted\n%s", slug, out)
		}
	}
	if size := renderSize(files); size > m.Budget {
		t.Errorf("the render is %d/%d", size, m.Budget)
	}
}

func TestAddWithMakeRoomWhenOnlyFreshFactsRemainWritesTheFactDemotedAndSaysWhy(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Slug: "vict", Subject: "application/vict.go", Source: "mw-9", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: "The vict probe answers only on its own port.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "vict") {
		t.Errorf("the fact was not written demoted:\n%s", files.files["vict.md"])
	}
	if !strings.Contains(out.String(), "added vict demoted: no room in the boot render") {
		t.Errorf("want the demotion said:\n%s", out)
	}
	for _, slug := range []string{"zulu", "yank", "xray", "wolf"} {
		if demoted(files, slug) {
			t.Errorf("%s was demoted\n%s", slug, out)
		}
	}
}

func TestMakeRoomTakesAFileFactPlacedOverKeepDaysAgoWhateverItsSince(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	// a fact with no usable since, placed 5 days ago, has no age but its placed time.
	files.files["old.md"] = "---\nsubject: application/old.go\nkind: gotcha\nstatus: current\nsource: mw-1\nsince: 2026-10-18\nplaced: 2026-10-13T09:00:00Z\n---\n\nThe old probe answers only on its own port.\n"
	m.Budget = renderSize(files)
	want := roomLine("application/old.go", "The old probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "old") || demoted(files, "zulu") {
		t.Errorf("want the fact placed 5 days ago taken, today's kept:\n%s", out)
	}
	if !strings.Contains(out.String(), "old (tier: file fact)") {
		t.Errorf("want the tier said:\n%s", out)
	}
}

func TestMakeRoomDryRunOnFactsPlacedTodayPlansNothingAndChangesNothing(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	want := roomLine("application/zulu.go", "The zulu probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want, DryRun: true}); err == nil {
		t.Fatalf("want a refusal\n%s", out)
	}
	if strings.Contains(out.String(), "would demote") || len(files.wrote) != 0 || demoted(files, "zulu") {
		t.Errorf("a dry run planned a fresh fact or wrote %v\n%s", files.wrote, out)
	}
}

func TestASupersedeOfABootFactLeavesTheNewFactInBoot(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "zulu", Slug: "zulu-new", Source: "mw-9", Sentence: "The zulu probe answers on port nine.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "zulu-new") || files.files["zulu-new.md"] == "" {
		t.Errorf("the new fact is missing or out of boot:\n%s", files.files["zulu-new.md"])
	}
}

func TestMakeRoomTakesAGotchaOverTheKeepWindowBeforeTheFilesFactsOfToday(t *testing.T) {
	files, m, out := aTodaysFilesRig()
	files.files["alfa.md"] = roomFact("alfa", "gotcha", "2026-10-10", "The alfa probe answers only on its own port.")
	m.Budget = renderSize(files)
	want := roomLine("alfa", "The alfa probe answers only on its own port.")
	if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "alfa") || demoted(files, "zulu") {
		t.Errorf("want the old gotcha taken and today's file facts left:\n%s", out)
	}
}

// a hand-edited file may hold an old since and a placed time of today: every tier
// judges it by the placed time too, as roomFresh does for the file-fact tier.
func TestMakeRoomLeavesAFactPlacedWithinKeepDaysWhateverItsSince(t *testing.T) {
	fact := func(subject, kind, source string) string {
		return "---\nsubject: " + subject + "\nkind: " + kind + "\nstatus: current\nsource: " + source + "\nsince: 2026-09-01\nplaced: 2026-10-18T09:00:00Z\n---\n\nThe zulu probe answers only on its own port.\n"
	}
	cases := map[string]string{
		"old gotcha":    fact("general", "gotcha", "mw-1"),
		"old decision":  fact("general", "decision", "mw-1"),
		"file decision": fact("application/zulu.go", "decision", "mw-1"),
		"landed story":  fact("general", "decision", "mw-5"),
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			files := &editableFiles{files: map[string]string{"zulu.md": text}}
			var out bytes.Buffer
			m := anEditableMemory(files, &recordingVault{}, &out)
			m.Landed = func(_ context.Context, ids []string) (map[string]bool, error) {
				landed := map[string]bool{}
				for _, id := range ids {
					landed[id] = true
				}
				return landed, nil
			}
			m.Budget = renderSize(files)
			if err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: 10}); err == nil {
				t.Fatalf("want a refusal: the fact was placed today\n%s", &out)
			}
			if len(files.wrote) != 0 || demoted(files, "zulu") {
				t.Errorf("a fact placed today was taken: wrote %v\n%s", files.wrote, &out)
			}
		})
	}
}

// aFreshRig is a rig whose boot render sits exactly at its budget and holds only
// facts placed within MakeRoomKeepDays, so make-room can take none of them.
func aFreshRig() (*editableFiles, application.Memory, *bytes.Buffer) {
	files := &editableFiles{files: map[string]string{
		"alpha.md": roomFact("alpha", "gotcha", "2026-10-17", "The alpha service restarts only after its socket file is removed by hand."),
		"bravo.md": roomFact("bravo", "gotcha", "2026-10-17", "The bravo ledger keeps one line a landing and never rewrites an old line."),
	}}
	var out bytes.Buffer
	m := anEditableMemory(files, &recordingVault{}, &out)
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	return files, m, &out
}

func TestAddWithMakeRoomWritesTheFactDemotedWhenNothingCanBeTaken(t *testing.T) {
	files, m, out := aFreshRig()
	before := renderSize(files)
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: "The clock fixture starts at midnight UTC of the day.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	slug := "the-clock-fixture-starts-at"
	if !demoted(files, slug) {
		t.Fatalf("the new fact is missing or not demoted:\n%s\n%s", files.files[slug+".md"], out)
	}
	if !strings.Contains(out.String(), "added "+slug+" demoted: no room in the boot render") {
		t.Errorf("the add does not say it was demoted:\n%s", out)
	}
	if !strings.Contains(files.eval, "The clock fixture starts at midnight UTC of") || !strings.Contains(files.eval, slug) {
		t.Errorf("eval.md holds no question for the fact:\n%s", files.eval)
	}
	if got := renderSize(files); got != before {
		t.Errorf("the render changed from %d to %d", before, got)
	}
	if demoted(files, "alpha") || demoted(files, "bravo") {
		t.Errorf("a fresh fact was demoted")
	}
}

func TestAddWithMakeRoomAddsNothingWhenNoQuestionRanksTheDemotedFactTop3(t *testing.T) {
	files, m, out := aFreshRig()
	same := "Always run the gate before landing any change, said "
	for _, s := range []string{"a", "b", "c"} {
		files.files[s+"-same.md"] = roomFact(s, "gotcha", "2026-10-17", same+s+".")
	}
	list, _ := application.LoadRigFacts(files.files)
	m.Budget = len(application.RenderRigMemory("About.", list))
	before := len(files.files)
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "zed", Source: "mw-1", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: same + "zed.",
	})
	if err == nil {
		t.Fatalf("the add succeeded\n%s", out)
	}
	if !strings.Contains(out.String(), "not added:") || len(files.files) != before {
		t.Errorf("a fact was added or 'not added' not said (%d files, was %d):\n%s", len(files.files), before, out)
	}
}

// A plain add (no --make-room) that takes the render over its budget on a rig
// where make-room can take nothing says so, and names the demote that mends it,
// rather than only pointing at a make-room that will refuse (mw-gq6.1854).
func TestAddOverBudgetWhenMakeRoomCanTakeNothingSaysSoAndNamesTheDemote(t *testing.T) {
	files, m, out := aFreshRig()
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha,
		Sentence: "The clock fixture starts at midnight UTC of the day.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	slug := "the-clock-fixture-starts-at"
	if demoted(files, slug) {
		t.Fatalf("a plain add wrote the fact demoted:\n%s", out)
	}
	over := renderSize(files) - m.Budget
	for _, want := range []string{
		fmt.Sprintf("over the budget by %d bytes", over),
		"make-room frees nothing",
		"mw memory demote kiln " + slug + " --question 'The clock fixture starts at midnight UTC of'",
		"--make-room",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the add does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "run `mw memory make-room kiln --bytes 0`") {
		t.Errorf("the add points at a make-room that frees nothing:\n%s", out)
	}
	if len(files.wrote) != 1 {
		t.Errorf("the warning wrote something: %v", files.wrote)
	}
}

// A supersede that takes the render over its budget on a rig where make-room can
// take nothing says so, rather than only pointing at a make-room that will refuse
// (mw-gq6.1856).
func TestSupersedeOverBudgetWhenMakeRoomCanTakeNothingSaysSo(t *testing.T) {
	files, m, out := aFreshRig()
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "alpha", Slug: "alpha-new", Source: "mw-2",
		Sentence: "The alpha service restarts only after its socket file is removed by hand and its pid file too.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	over := renderSize(files) - m.Budget
	if over <= 0 {
		t.Fatalf("the supersede did not take the render over its budget (%d)", over)
	}
	for _, want := range []string{
		fmt.Sprintf("over the budget by %d bytes", over),
		"make-room frees nothing",
		"Retire a fact by hand",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the supersede does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "run `mw memory make-room kiln --bytes 0`") {
		t.Errorf("the supersede points at a make-room that frees nothing:\n%s", out)
	}
}

// A plain supersede that takes the render over its budget on a rig where
// make-room can take nothing names the demote of the new fact itself, with the
// question a supersede with --make-room would have given it, not a `<slug>`
// placeholder (mw-gq6.1860).
func TestSupersedeOverBudgetWhenMakeRoomCanTakeNothingNamesTheDemote(t *testing.T) {
	files, m, out := aFreshRig()
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "alpha", Slug: "alpha-new", Source: "mw-2",
		Sentence: "The alpha service restarts only after its socket file is removed by hand and its pid file too.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "alpha-new") {
		t.Fatalf("a plain supersede wrote the fact demoted:\n%s", out)
	}
	for _, want := range []string{
		"make-room frees nothing",
		"mw memory demote kiln alpha-new --question 'The alpha service restarts only after its socket'",
		"supersede with --make-room",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the supersede does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "<slug>") {
		t.Errorf("the supersede names a placeholder, not the fact:\n%s", out)
	}
}

// A supersede whose new sentence is longer than the old one's grows the boot
// render. With MakeRoom, on a rig where nothing can be taken, it writes the new
// fact demoted with its question and leaves the render as it was (mw-gq6.1855).
func TestSupersedeWithMakeRoomOverBudgetWritesTheNewFactDemoted(t *testing.T) {
	files, m, out := aFreshRig()
	before := renderSize(files)
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "alpha", Slug: "alpha-socket", Source: "mw-1", MakeRoom: true,
		Sentence: "The alpha service restarts only after its socket file is removed by hand, and then its pid file too, which the unit never cleans.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !demoted(files, "alpha-socket") {
		t.Fatalf("the new fact is missing or not demoted:\n%s\n%s", files.files["alpha-socket.md"], out)
	}
	if !strings.Contains(files.files["alpha.md"], "superseded") {
		t.Errorf("the old fact is not superseded:\n%s", files.files["alpha.md"])
	}
	if !strings.Contains(out.String(), "superseded alpha with alpha-socket demoted: no room in the boot render") {
		t.Errorf("the supersede does not say it was demoted:\n%s", out)
	}
	if !strings.Contains(files.eval, "alpha-socket") {
		t.Errorf("eval.md holds no question for the fact:\n%s", files.eval)
	}
	if got := renderSize(files); got > before {
		t.Errorf("the render grew from %d to %d", before, got)
	}
	if demoted(files, "bravo") {
		t.Errorf("a fresh fact was demoted")
	}
}

// Without MakeRoom the supersede still writes the fact in the boot render and
// warns, as before.
func TestSupersedeWithoutMakeRoomOverBudgetStillWarns(t *testing.T) {
	files, m, out := aFreshRig()
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "alpha", Slug: "alpha-socket", Source: "mw-1",
		Sentence: "The alpha service restarts only after its socket file is removed by hand, and then its pid file too, which the unit never cleans.",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "alpha-socket") || !strings.Contains(out.String(), "WARN: the render is over the budget") {
		t.Errorf("a plain supersede changed its way:\n%s", out)
	}
}

// withADemotedFact adds to a rig's files a current fact kept out of the boot
// render (boot: no); the render and the budget, set before, do not count it.
func withADemotedFact(files *editableFiles) {
	files.files["zulu.md"] = strings.Replace(
		roomFact("zulu", "gotcha", "2026-10-17", "The zulu relay forwards a frame only after its header is checked twice."),
		"status: current", "status: current\nboot: no", 1)
}

// A promote that takes the render over its budget on a rig where make-room can
// take nothing says so, and names the demote that mends it, rather than only
// printing the size (mw-gq6.1859).
func TestPromoteOverBudgetSaysSoAndNamesTheRoomWhenMakeRoomCanTakeNothing(t *testing.T) {
	files, m, out := aFreshRig()
	withADemotedFact(files)
	if err := m.Promote(context.Background(), "kiln", "zulu", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "zulu") {
		t.Fatalf("the fact is still demoted:\n%s", out)
	}
	over := renderSize(files) - m.Budget
	if over <= 0 {
		t.Fatalf("the promote did not take the render over its budget (%d)", over)
	}
	for _, want := range []string{
		fmt.Sprintf("over the budget by %d bytes", over),
		"make-room frees nothing",
		"mw memory demote kiln zulu",
		"promoted zulu into the boot render",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the promote does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "run `mw memory make-room kiln --bytes 0`") {
		t.Errorf("the promote points at a make-room that frees nothing:\n%s", out)
	}
}

// With room to be made, a plain promote warns and names make-room; with
// --make-room it demotes the oldest eligible gotchas first and leaves the
// render within its budget.
func TestPromoteOverBudgetSaysSoAndNamesTheRoomWhenMakeRoomCanFreeIt(t *testing.T) {
	files, m, out, _ := aFullRig()
	withADemotedFact(files)
	if err := m.Promote(context.Background(), "kiln", "zulu", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"over the budget by", "mw memory make-room kiln --bytes 0", "promote with --make-room"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the promote does not say %q:\n%s", want, out)
		}
	}

	files, m, out, _ = aFullRig()
	withADemotedFact(files)
	if err := m.Promote(context.Background(), "kiln", "zulu", true); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "zulu") {
		t.Errorf("the fact is still demoted:\n%s", out)
	}
	if got := renderSize(files); got > m.Budget {
		t.Errorf("the render is %d, over the budget %d:\n%s", got, m.Budget, out)
	}
	if !demoted(files, "alpha") {
		t.Errorf("make-room took nothing:\n%s", out)
	}
	if strings.Contains(out.String(), "WARN") {
		t.Errorf("the promote warns after making room:\n%s", out)
	}
}

// With --make-room on a rig where nothing can be taken, the promote refuses and
// changes nothing: the fact stays demoted.
func TestPromoteOverBudgetSaysSoAndNamesTheRoomRefusesWhenNothingCanBeTaken(t *testing.T) {
	files, m, out := aFreshRig()
	withADemotedFact(files)
	err := m.Promote(context.Background(), "kiln", "zulu", true)
	if err == nil {
		t.Fatalf("the promote went through:\n%s", out)
	}
	if !demoted(files, "zulu") {
		t.Errorf("the fact was promoted:\n%s", out)
	}
	if !strings.Contains(out.String(), "not promoted") || !strings.Contains(out.String(), "nothing was changed") {
		t.Errorf("the promote does not say it changed nothing:\n%s", out)
	}
	if len(files.wrote) != 0 {
		t.Errorf("the refusal wrote something: %v", files.wrote)
	}
}

// A promote that stays within the budget says nothing of it.
func TestPromoteWithinBudgetHasNoWarning(t *testing.T) {
	files, m, out := aFreshRig()
	withADemotedFact(files)
	m.Budget += 1000
	if err := m.Promote(context.Background(), "kiln", "zulu", true); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if demoted(files, "zulu") || strings.Contains(out.String(), "WARN") {
		t.Errorf("a promote within the budget changed its way:\n%s", out)
	}
}

// migrateFiles is a rig kept as one flat memory file, which migrate turns into
// facts: it is the Files and the Legacy port both, so the render migrate reads
// back is the one it wrote.
type migrateFiles struct {
	memory string
	facts  map[string]string
}

func (f *migrateFiles) ReadRigFacts(context.Context, string, string) (string, map[string]string, bool, error) {
	return "About.", f.facts, true, nil
}
func (f *migrateFiles) WriteRigFact(_ context.Context, _, _, slug, text string) (string, error) {
	f.facts[slug+".md"] = text
	return "/vault/" + slug + ".md", nil
}
func (f *migrateFiles) ReadRigEval(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}
func (f *migrateFiles) WriteRigEval(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (f *migrateFiles) ReadRigMemoryFiles(context.Context, string, string) (application.RigMemoryFiles, error) {
	return application.RigMemoryFiles{Memory: f.memory, HasMemory: true}, nil
}
func (f *migrateFiles) WriteRigAbout(context.Context, string, string, string) (string, error) {
	return "/vault/about.md", nil
}
func (f *migrateFiles) RemoveRigMemoryFiles(context.Context, string, string) error { return nil }

func aMigratingRig(budget int) (application.Memory, *bytes.Buffer, *migrateFiles) {
	files := &migrateFiles{
		facts: map[string]string{},
		memory: "# kiln\n\nAbout the kiln.\n\n## Gotchas\n\n" +
			"- The alpha service restarts only after its socket file is removed by hand, noted 2026-01-02 (mw-1).\n" +
			"- The bravo ledger keeps one line a landing and never rewrites an old line, noted 2026-01-03 (mw-2).\n",
	}
	var out bytes.Buffer
	m := anEditableMemory(&editableFiles{}, &recordingVault{}, &out)
	m.Files, m.Legacy, m.Vault, m.Budget = files, files, &recordingVault{}, budget
	m.Head = func(context.Context) (string, error) { return "abcdef0123", nil }
	return m, &out, files
}

// A migrate that writes current facts into the boot render says how big the
// render is, and when it is over its budget says by how much and names the
// make-room that mends it, as add and promote do (mw-gq6.1863).
func TestMigrateOverBudgetSaysSo(t *testing.T) {
	m, out, files := aMigratingRig(60)
	if err := m.Migrate(context.Background(), application.MemoryMigrate{Rig: "kiln"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	list, _ := application.LoadRigFacts(files.facts)
	size := len(application.RenderRigMemory("About.", list))
	for _, want := range []string{
		fmt.Sprintf("render %d/60 bytes", size),
		fmt.Sprintf("over the budget by %d bytes", size-60),
		"mw memory make-room kiln --bytes 0",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("migrate does not say %q:\n%s", want, out)
		}
	}
}

// Within its budget migrate prints the size and does not warn.
func TestMigrateWithinBudgetPrintsTheRenderSizeAndNoWarn(t *testing.T) {
	m, out, _ := aMigratingRig(100000)
	if err := m.Migrate(context.Background(), application.MemoryMigrate{Rig: "kiln"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "/100000 bytes") {
		t.Errorf("migrate does not print the render size:\n%s", out)
	}
	if strings.Contains(out.String(), "WARN") {
		t.Errorf("migrate warns within the budget:\n%s", out)
	}
}

// With nothing old enough to take, migrate's WARN says make-room frees nothing
// and names the demote, rather than a make-room that cannot work.
func TestMigrateOverBudgetWhenMakeRoomCanTakeNothingSaysSo(t *testing.T) {
	m, out, files := aMigratingRig(60)
	files.memory = strings.ReplaceAll(files.memory, ", noted 2026-01-02", "")
	files.memory = strings.ReplaceAll(files.memory, ", noted 2026-01-03", "")
	if err := m.Migrate(context.Background(), application.MemoryMigrate{Rig: "kiln"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"over the budget by", "make-room frees nothing", "mw memory demote kiln <slug>"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("migrate does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "run `mw memory make-room kiln --bytes 0`") {
		t.Errorf("migrate points at a make-room that frees nothing:\n%s", out)
	}
}

// manyLampasFacts is a rig of n filler facts of the subject lampas, each with
// words of its own, and the named extra facts besides.
func manyLampasFacts(n int, extra map[string]string) map[string]string {
	files := map[string]string{}
	for i := 0; i < n; i++ {
		files[fmt.Sprintf("filler-%d.md", i)] = queryFact("lampas", fmt.Sprintf("Remark%d concerns widget%d and sprocket%d only.", i, i, i))
	}
	for slug, sentence := range extra {
		files[slug+".md"] = queryFact("lampas", sentence)
	}
	return files
}

func TestMemoryAddNearRanked(t *testing.T) {
	files := &editableFiles{files: manyLampasFacts(120, map[string]string{
		"gate-lock-queue":   "Batch tables move under the gatelock when something else happens.",
		"tables-elsewhere":  "Tables are elsewhere in the cellar.",
		"batch-and-nothing": "Batch alone is not enough here.",
	})}
	var out bytes.Buffer
	err := anEditableMemory(files, &recordingVault{}, &out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "lampas", Source: "mw-2", Kind: application.FactGotcha, Slug: "batch-tables-new",
		Sentence: "Batch tables move under the gatelock while landing proceeds quickly.",
	})
	if err != nil {
		t.Fatal(err)
	}
	var near []string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "near: ") {
			near = append(near, line)
		}
	}
	if len(near) != 5 {
		t.Fatalf("add should print at most 5 near lines, got %d:\n%s", len(near), out.String())
	}
	if !strings.HasPrefix(near[0], "near: gate-lock-queue ") {
		t.Errorf("the most similar fact comes first:\n%s", out.String())
	}
	rest := strings.Join(near[1:3], "\n")
	if !strings.Contains(rest, "tables-elsewhere") || !strings.Contains(rest, "batch-and-nothing") {
		t.Errorf("the next most similar come after it:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "added batch-tables-new (near: gate-lock-queue, ") || strings.Count(out.String(), ", ") > 4 {
		t.Errorf("the added line names the same five:\n%s", out.String())
	}
}

const twinSentence = "The batch table moves under the gatelock while landing proceeds quickly."

func aTwinRig() *editableFiles {
	return &editableFiles{files: map[string]string{
		"the-batch-table-moves-under.md": queryFact("lampas", "The batch table moves under the gatelock while landing proceeds quickly."),
		"other.md":                       queryFact("lampas", "Something else entirely."),
	}}
}

func addTwin(files *editableFiles, notTwin *string, out *bytes.Buffer) error {
	return anEditableMemory(files, &recordingVault{}, out).Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "lampas", Source: "mw-2", Kind: application.FactGotcha, Slug: "a-new-slug",
		Sentence: "The batch table moves under the gatelock while landing proceeds quickly now.", NotTwin: notTwin,
	})
}

func TestMemoryAddRefusesTwin(t *testing.T) {
	files := aTwinRig()
	var out bytes.Buffer
	err := addTwin(files, nil, &out)
	if err == nil {
		t.Fatalf("a twin should be refused:\n%s", out.String())
	}
	for _, want := range []string{"not added:", "the-batch-table-moves-under", twinSentence, "--not-twin"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the refusal should contain %q:\n%s", want, out.String())
		}
	}
	if len(files.wrote) != 0 {
		t.Errorf("nothing should be written: %v", files.wrote)
	}
}

func TestMemoryAddNotTwin(t *testing.T) {
	why := "it is the other half of the rule"
	files := aTwinRig()
	var out bytes.Buffer
	if err := addTwin(files, &why, &out); err != nil {
		t.Fatalf("--not-twin with a why should write the fact: %v\n%s", err, out.String())
	}
	if _, ok := files.files["a-new-slug.md"]; !ok {
		t.Errorf("the fact was not written: %v", files.wrote)
	}
	for _, empty := range []string{"", "   "} {
		files := aTwinRig()
		var out bytes.Buffer
		if err := addTwin(files, &empty, &out); err == nil {
			t.Errorf("an empty why %q should be refused:\n%s", empty, out.String())
		}
		if len(files.wrote) != 0 {
			t.Errorf("nothing should be written for an empty why: %v", files.wrote)
		}
	}
}

// The slug a supersede makes from its sentence is never the reason it is refused:
// a sentence that begins as the old fact did makes the old fact's own slug, and
// mw takes the next free one (the same words with -2, -3 ...) and says it.
func TestASupersedeWhoseMadeSlugIsTheOldFactsTakesTheNextFreeOne(t *testing.T) {
	sentence := "The gate runs ten parts each time, now with a retry."
	made := application.FactSlug(sentence)
	files := &editableFiles{files: map[string]string{made + ".md": queryFact("gate", "The gate runs ten parts each time.")}}
	var out bytes.Buffer
	memory := anEditableMemory(files, &recordingVault{}, &out)
	if err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: made, Source: "mw-4", Sentence: sentence,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "superseded "+made+" with "+made+"-2\n") {
		t.Errorf("the output does not name the new slug:\n%s", out.String())
	}
	if got := files.files[made+"-2.md"]; !strings.Contains(got, "supersedes: "+made+"\n") || !strings.Contains(got, "status: current") {
		t.Errorf("the new fact:\n%s", got)
	}
	if got := files.files[made+".md"]; !strings.Contains(got, "status: superseded") || !strings.Contains(got, "superseded-by: "+made+"-2") {
		t.Errorf("the old fact is not marked superseded by the new:\n%s", got)
	}

	// A second such supersede, of the new fact, finds the name after -2 free.
	out.Reset()
	if err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: made + "-2", Source: "mw-5", Sentence: sentence,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "superseded "+made+"-2 with "+made+"-3\n") {
		t.Errorf("the second supersede:\n%s", out.String())
	}
}

// A derived slug that another fact holds is stepped past the same way.
func TestASupersedeWhoseMadeSlugIsAnotherFactsTakesTheNextFreeOne(t *testing.T) {
	sentence := "The gate runs ten parts each time."
	made := application.FactSlug(sentence)
	files := &editableFiles{files: map[string]string{
		made + ".md": queryFact("gate", "A fact."),
		"old.md":     queryFact("gate", "The gate is old."),
	}}
	var out bytes.Buffer
	if err := anEditableMemory(files, &recordingVault{}, &out).Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "old", Source: "mw-4", Sentence: sentence,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "superseded old with "+made+"-2\n") {
		t.Errorf("the output:\n%s", out.String())
	}
}

// A slug the caller gave and that is taken is still refused, the old fact's own too.
func TestASupersedeWithATakenSlugOfTheCallersIsStillRefused(t *testing.T) {
	files := &editableFiles{files: map[string]string{
		"old.md":   queryFact("gate", "The gate is old."),
		"taken.md": queryFact("gate", "Taken."),
	}}
	memory := anEditableMemory(files, &recordingVault{}, &bytes.Buffer{})
	err := memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "old", Slug: "taken", Source: "mw-4", Sentence: "Anything new.",
	})
	if err == nil || !strings.Contains(err.Error(), `the fact "taken" of the rig kiln already exists`) || strings.Contains(err.Error(), "first five words") {
		t.Errorf("taken slug: %v", err)
	}
	err = memory.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "old", Slug: "old", Source: "mw-4", Sentence: "Anything new.",
	})
	if err == nil || !strings.Contains(err.Error(), `the new fact needs a slug other than "old": give one with --slug`) {
		t.Errorf("the old slug: %v", err)
	}
}

// The slug an add makes from its sentence is never the reason it is refused:
// when another fact holds it, mw takes the next free one (the same words with
// -2, -3 ...) and says it. A slug the caller gave and that is taken is still refused
// (TestAnExplicitSlugThatCollidesDoesNotClaimItWasDerived).
func TestAnAddWhoseMadeSlugIsTakenTakesTheNextFreeOne(t *testing.T) {
	sentence := "The gate runs ten parts each time."
	made := application.FactSlug(sentence)
	files := &editableFiles{files: map[string]string{made + ".md": queryFact("gate", "A fact.")}}
	var out bytes.Buffer
	memory := anEditableMemory(files, &recordingVault{}, &out)
	if err := memory.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "gate", Source: "mw-4", Kind: application.FactGotcha, Sentence: sentence,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "added "+made+"-2") {
		t.Errorf("the output does not name the new slug:\n%s", out.String())
	}
	if got := files.files[made+"-2.md"]; !strings.Contains(got, "status: current") || !strings.Contains(got, sentence) {
		t.Errorf("the new fact:\n%s", got)
	}
	if got := files.files[made+".md"]; got != queryFact("gate", "A fact.") {
		t.Errorf("the fact that held the slug was changed:\n%s", got)
	}

	// A second add of the same words finds the name after -2 free.
	out.Reset()
	notTwin := "a different fact that happens to begin alike"
	if err := memory.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "gate", Source: "mw-5", Kind: application.FactGotcha, Sentence: sentence, NotTwin: &notTwin,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "added "+made+"-3") {
		t.Errorf("the second add:\n%s", out.String())
	}

	// A slug the caller gave and that is taken is still refused.
	err := memory.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "gate", Source: "mw-6", Kind: application.FactGotcha, Slug: made, Sentence: "Another one.",
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "first five words") {
		t.Errorf("a given slug that is taken: %v", err)
	}
}

// faultyVault is a vault whose commits and pushes fail as a test says: the
// n-th push returns pushErrs[n], and past the end it goes. A commit whose
// message holds commitFails is not made.
type faultyVault struct {
	recordingVault
	pushErrs    []error
	pushes      int
	commitFails string
}

func (f *faultyVault) Commit(ctx context.Context, message string, paths []string) ([]string, error) {
	if f.commitFails != "" && strings.Contains(message, f.commitFails) {
		return nil, errors.New("index.lock exists")
	}
	return f.recordingVault.Commit(ctx, message, paths)
}

func (f *faultyVault) Push(context.Context) (int, error) {
	f.pushes++
	if f.pushes <= len(f.pushErrs) {
		return 0, f.pushErrs[f.pushes-1]
	}
	return 1, nil
}

var errNoGitHub = errors.New("failed to connect to github.com port 443")

const newClockFact = "The clock fixture starts at midnight UTC of the day."

// addWithRoom adds newClockFact to aFullRig, which must demote alpha for it,
// over the vault given.
func addWithRoom(vault *faultyVault) (*editableFiles, *bytes.Buffer, error) {
	files, m, out, _ := aFullRig()
	m.Vault = vault
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: newClockFact,
	})
	return files, out, err
}

func TestAddWithMakeRoomWritesTheNewFactWhenTheDemotesPushFails(t *testing.T) {
	vault := &faultyVault{pushErrs: []error{errNoGitHub}}
	files, out, err := addWithRoom(vault)
	if files.files["the-clock-fixture-starts-at.md"] == "" || !demoted(files, "alpha") {
		t.Fatalf("the new fact is not written, or alpha not demoted: %v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "added the-clock-fixture-starts-at") || strings.Contains(out.String(), "not added") {
		t.Errorf("said:\n%s", out)
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
		t.Errorf("want the push's error, got %v", err)
	}
	if vault.pushes != 2 || len(vault.messages) != 2 {
		t.Errorf("want two commits and two pushes, got %d pushes of %v", vault.pushes, vault.messages)
	}
	if !strings.Contains(out.String(), "the second push went") {
		t.Errorf("does not say the second push carried both:\n%s", out)
	}
}

func TestAddWithMakeRoomWritesTheNewFactWhenBothPushesFail(t *testing.T) {
	vault := &faultyVault{pushErrs: []error{errNoGitHub, errNoGitHub}}
	files, out, err := addWithRoom(vault)
	if files.files["the-clock-fixture-starts-at.md"] == "" || len(vault.messages) != 2 {
		t.Fatalf("the new fact is not written and committed: %v %v\n%s", err, vault.messages, out)
	}
	if !strings.Contains(out.String(), "added the-clock-fixture-starts-at") {
		t.Errorf("said:\n%s", out)
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) {
		t.Fatalf("want the push's error, got %v", err)
	}
	if n := strings.Count(err.Error()+out.String(), "committed in the vault, not pushed"); n != 1 {
		t.Errorf("said %d times that it is not pushed, want once: %v\n%s", n, err, out)
	}
	if !strings.Contains(err.Error(), "mw memory add kiln") {
		t.Errorf("want the error of the add, got %v", err)
	}
}

func TestSupersedeWithMakeRoomWritesTheNewFactWhenTheDemotesPushFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	vault := &faultyVault{pushErrs: []error{errNoGitHub}}
	m.Vault = vault
	err := m.Supersede(context.Background(), application.MemorySupersede{
		Rig: "kiln", Old: "charly", Slug: "charly-new", Source: "mw-1", MakeRoom: true,
		Sentence: "The charly fixture builds its vault in a temporary directory every run and removes it after.",
	})
	if files.files["charly-new.md"] == "" || !demoted(files, "alpha") {
		t.Fatalf("the new fact is not written, or alpha not demoted: %v\n%s", err, out)
	}
	if !strings.Contains(files.files["charly.md"], "status: superseded") {
		t.Errorf("charly is not superseded:\n%s", files.files["charly.md"])
	}
	if !strings.Contains(out.String(), "superseded charly with charly-new") {
		t.Errorf("said:\n%s", out)
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the push's error, got %v", err)
	}
	if vault.pushes != 2 || len(vault.messages) != 2 {
		t.Errorf("want two commits and two pushes, got %d pushes of %v", vault.pushes, vault.messages)
	}
}

func TestAddWithMakeRoomWritesNothingNewWhenTheDemotesCommitFails(t *testing.T) {
	vault := &faultyVault{commitFails: "demote"}
	files, out, err := addWithRoom(vault)
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) || !strings.Contains(out.String(), "not added: ") {
		t.Errorf("want not added with the commit's error, got %v\n%s", err, out)
	}
	if files.files["the-clock-fixture-starts-at.md"] != "" || vault.pushes != 0 {
		t.Errorf("the new fact was written, or something pushed (%d)", vault.pushes)
	}
}

func TestAddWithMakeRoomDemotesAllItNeedsAndPushesOnceMoreAfterAFailedPush(t *testing.T) {
	files, m, out, _ := aFullRig()
	vault := &faultyVault{pushErrs: []error{errNoGitHub, errNoGitHub, errNoGitHub}}
	m.Vault = vault
	// Longer than alpha's line: bravo must be demoted too.
	err := m.Add(context.Background(), application.MemoryAdd{
		Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha, MakeRoom: true,
		Sentence: "The clock fixture starts at midnight UTC of the day and never moves unless a test moves it by hand.",
	})
	if !demoted(files, "alpha") || !demoted(files, "bravo") {
		t.Fatalf("want alpha and bravo demoted: %v\n%s", err, out)
	}
	if size := renderSize(files); size > m.Budget {
		t.Errorf("the render is %d/%d after the add", size, m.Budget)
	}
	if len(vault.messages) != 3 || vault.pushes != 2 {
		t.Errorf("want three commits and two pushes, got %d pushes of %v", vault.pushes, vault.messages)
	}
	if !errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the push's error, got %v", err)
	}
}

// A push that does not go in make-room's demotion does not stop the promote: the
// fact is promoted, said, and the command ends with the push's error
// (mw-gq6.2345).
func TestPromoteWithMakeRoomPromotesWhenTheDemotesPushFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	withADemotedFact(files)
	vault := &faultyVault{pushErrs: []error{errNoGitHub}}
	m.Vault = vault
	err := m.Promote(context.Background(), "kiln", "zulu", true)
	if demoted(files, "zulu") || !demoted(files, "alpha") {
		t.Fatalf("zulu is not promoted, or alpha not demoted: %v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "promoted zulu into the boot render") {
		t.Errorf("said:\n%s", out)
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
		t.Errorf("want the push's error, got %v", err)
	}
	if vault.pushes != 2 || len(vault.messages) != 2 {
		t.Errorf("want two commits and two pushes, got %d pushes of %v", vault.pushes, vault.messages)
	}
}

func TestPromoteWithMakeRoomPromotesNothingWhenTheDemotesCommitFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	withADemotedFact(files)
	vault := &faultyVault{commitFails: "demote"}
	m.Vault = vault
	err := m.Promote(context.Background(), "kiln", "zulu", true)
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the commit's error, got %v", err)
	}
	if !demoted(files, "zulu") || strings.Contains(out.String(), "promoted zulu") || vault.pushes != 0 {
		t.Errorf("zulu was promoted, or something pushed (%d):\n%s", vault.pushes, out)
	}
}

// A push that does not go does not stop make-room: every demotion it planned is
// made, committed and said, and the command ends with the push's error
// (mw-gq6.2345).
func TestMakeRoomMakesEveryDemotionWhenAPushFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	vault := &faultyVault{pushErrs: []error{errNoGitHub, errNoGitHub}}
	m.Vault = vault
	// One byte more than alpha's line frees: bravo is planned too.
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.") + 5
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want})
	if !demoted(files, "alpha") || !demoted(files, "bravo") {
		t.Fatalf("want alpha and bravo demoted: %v\n%s", err, out)
	}
	for _, said := range []string{"make-room took alpha", "make-room took bravo", "render after: "} {
		if !strings.Contains(out.String(), said) {
			t.Errorf("does not say %q:\n%s", said, out)
		}
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
		t.Errorf("want the push's error, got %v", err)
	}
	if len(vault.messages) != 2 || vault.pushes != 1 {
		t.Errorf("want two commits and one push, got %d pushes of %v", vault.pushes, vault.messages)
	}
}

func TestMakeRoomStopsAtADemotionWhoseCommitFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	vault := &faultyVault{commitFails: "demote"}
	m.Vault = vault
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.") + 5
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want})
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the commit's error, got %v", err)
	}
	if demoted(files, "bravo") || strings.Contains(out.String(), "make-room took") || vault.pushes != 0 {
		t.Errorf("make-room went on after a commit that failed (%d pushes):\n%s", vault.pushes, out)
	}
}

// migrateWithStrayLine migrates a rig whose memory file holds a line that does
// not become a fact, over the vault given.
func migrateWithStrayLine(vault *faultyVault) (*bytes.Buffer, error) {
	m, out, files := aMigratingRig(100000)
	files.memory += "A stray line that is no fact.\n"
	m.Vault = vault
	err := m.Migrate(context.Background(), application.MemoryMigrate{Rig: "kiln"})
	return out, err
}

// Migrate has removed the old files by the time it pushes, so a push that does
// not go must not take the 'not placed:' lines with it: the whole report is said
// and the command then ends with the push's error (mw-gq6.2345).
func TestMigrateNamesTheLinesNotPlacedWhenThePushFails(t *testing.T) {
	out, err := migrateWithStrayLine(&faultyVault{pushErrs: []error{errNoGitHub}})
	for _, said := range []string{
		"not placed: kiln.md line 9: A stray line that is no fact.",
		"migrated the rig kiln: about.md and 2 facts (2 current, 0 retired); 1 line not placed",
		"/100000 bytes",
	} {
		if !strings.Contains(out.String(), said) {
			t.Errorf("does not say %q: %v\n%s", said, err, out)
		}
	}
	if err == nil || !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
		t.Errorf("want the push's error, got %v", err)
	}
}

func TestMigrateStopsWhenItsCommitFails(t *testing.T) {
	vault := &faultyVault{commitFails: "migrate"}
	out, err := migrateWithStrayLine(vault)
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the commit's error, got %v", err)
	}
	if strings.Contains(out.String(), "migrated the rig") || strings.Contains(out.String(), "not placed:") || vault.pushes != 0 {
		t.Errorf("migrate reported after a commit that failed (%d pushes):\n%s", vault.pushes, out)
	}
}

// aGateAmongNamesakes is a rig of one fact about the gate, which one question
// finds, and three more that say "gate" too: once the first is retired or
// flagged it falls out of that question's top results.
func aGateAmongNamesakes() *editableFiles {
	return &editableFiles{
		files: map[string]string{
			"gate.md":   queryFact("gate", "The gate runs make test then make lint."),
			"gate-b.md": queryFact("gate", "The gate waits for a calm host."),
			"gate-c.md": queryFact("gate", "The gate queues behind the merge slot."),
			"gate-d.md": queryFact("gate", "The gate prints its log when red."),
		},
		eval: "Q: gate\nexpect: gate\n",
	}
}

// A verb whose write is committed and only not pushed has done its work: it says
// all it would have said on a good run, its warnings too, and then ends with the
// push's error, so nobody runs it a second time (mw-gq6.2389).
func TestMemoryVerbsSayWhatTheyWroteWhenThePushFails(t *testing.T) {
	ctx := context.Background()
	onFullRig := func() (*editableFiles, application.Memory, *bytes.Buffer) {
		files, m, out, _ := aFullRig()
		withADemotedFact(files)
		return files, m, out
	}
	onNamesakes := func() (*editableFiles, application.Memory, *bytes.Buffer) {
		files, out := aGateAmongNamesakes(), &bytes.Buffer{}
		return files, anEditableMemory(files, &recordingVault{}, out), out
	}
	onDemotable := func() (*editableFiles, application.Memory, *bytes.Buffer) {
		files, out := demotable(), &bytes.Buffer{}
		return files, anEditableMemory(files, &recordingVault{}, out), out
	}
	for name, c := range map[string]struct {
		rig  func() (*editableFiles, application.Memory, *bytes.Buffer)
		run  func(application.Memory) error
		said []string
	}{
		"add": {onFullRig, func(m application.Memory) error {
			return m.Add(ctx, application.MemoryAdd{Rig: "kiln", Subject: "clk", Source: "mw-1", Kind: application.FactGotcha, Sentence: newClockFact})
		}, []string{"added the-clock-fixture-starts-at", "WARN: the render is ", "over the budget by "}},
		"supersede": {onFullRig, func(m application.Memory) error {
			return m.Supersede(ctx, application.MemorySupersede{Rig: "kiln", Old: "charly", Slug: "charly-new", Source: "mw-1",
				Sentence: "The charly fixture builds its vault in a temporary directory every run and removes it after."})
		}, []string{"superseded charly with charly-new", "WARN: the render is over the budget by "}},
		"retire": {onNamesakes, func(m application.Memory) error {
			return m.Retire(ctx, "kiln", "gate", "stale")
		}, []string{"retired gate\n", "is retired now"}},
		"recheck": {onNamesakes, func(m application.Memory) error {
			return m.Recheck(ctx, "kiln", "gate", "in doubt")
		}, []string{"flagged gate to recheck", "is flagged to recheck now"}},
		"demote": {onDemotable, func(m application.Memory) error {
			return m.Demote(ctx, "kiln", "gate", "gate make lint")
		}, []string{"demoted gate out of the boot render"}},
		"plain promote": {onFullRig, func(m application.Memory) error {
			return m.Promote(ctx, "kiln", "zulu", false)
		}, []string{"promoted zulu into the boot render", "WARN: the render is ", "over the budget by "}},
	} {
		t.Run(name, func(t *testing.T) {
			_, m, out := c.rig()
			vault := &faultyVault{pushErrs: []error{errNoGitHub}}
			m.Vault = vault
			err := c.run(m)
			for _, said := range c.said {
				if !strings.Contains(out.String(), said) {
					t.Errorf("does not say %q:\n%s", said, out)
				}
			}
			if !errors.Is(err, application.ErrVaultNotPushed) || !errors.Is(err, errNoGitHub) {
				t.Errorf("want the push's error, got %v", err)
			}
			if len(vault.messages) != 1 || vault.pushes != 1 {
				t.Errorf("want one commit and one push, got %d pushes of %v", vault.pushes, vault.messages)
			}
		})
	}
}

// A commit that fails stops the verb: it says nothing of having written
// (mw-gq6.2388).
func TestMemoryRetireSaysNothingOfRetiringWhenItsCommitFails(t *testing.T) {
	var out bytes.Buffer
	m := anEditableMemory(aGateAmongNamesakes(), &recordingVault{}, &out)
	m.Vault = &faultyVault{commitFails: "retire"}
	err := m.Retire(context.Background(), "kiln", "gate", "stale")
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
		t.Errorf("want the commit's error, got %v", err)
	}
	if strings.Contains(out.String(), "retired gate") {
		t.Errorf("says it retired after a commit that failed:\n%s", &out)
	}
}

// A commit that fails after an earlier demotion's push failed names that earlier
// demotion, which is committed and not pushed, in words only: a caller goes on
// past ErrVaultNotPushed, and here a commit failed (mw-gq6.2392).
func TestMakeRoomNamesTheUnpushedDemotionWhenALaterCommitFails(t *testing.T) {
	files, m, out, _ := aFullRig()
	m.Vault = &faultyVault{pushErrs: []error{errNoGitHub}, commitFails: "demote kiln bravo"}
	want := roomLine("alpha", "The alpha service restarts only after its socket file is removed by hand.") + 5
	err := m.MakeRoom(context.Background(), application.MemoryMakeRoom{Rig: "kiln", Bytes: want})
	if err == nil || errors.Is(err, application.ErrVaultNotPushed) {
		t.Fatalf("want an error that is not ErrVaultNotPushed, got %v\n%s", err, out)
	}
	for _, named := range []string{"index.lock exists", "alpha", "committed", "not pushed", errNoGitHub.Error()} {
		if !strings.Contains(err.Error(), named) {
			t.Errorf("the error does not hold %q: %v", named, err)
		}
	}
	if !demoted(files, "alpha") {
		t.Errorf("alpha is not demoted:\n%s", out)
	}
}
