package domain_test

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Jonathan-A-White/millwright/domain"
)

// testdata/walking-skeleton.json is a copy of the first plan the Mayor wrote
// (plans/0001-walking-skeleton.json in the vault). It is here so that the
// format mw file must accept is the format a test reads, not a paraphrase of
// it.
const realPlan = "testdata/walking-skeleton.json"

func TestTheMayorsOwnPlanIsRead(t *testing.T) {
	written, err := os.ReadFile(realPlan)
	if err != nil {
		t.Fatalf("reading %s: %v", realPlan, err)
	}
	plan, err := domain.ParsePlan(written)
	if err != nil {
		t.Fatalf("reading the plan: %v", err)
	}

	if plan.Epic.Title != "Walking skeleton: mw files, dispatches and closes out one story" {
		t.Errorf("expected the epic's title, got %q", plan.Epic.Title)
	}
	if plan.Epic.Success == "" || plan.Epic.Description == "" || plan.Epic.Priority == nil || *plan.Epic.Priority != 1 {
		t.Errorf("expected the epic's description, success criteria and priority, got %+v", plan.Epic)
	}
	want := domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "vps",
	}
	if plan.Epic.Defaults != want {
		t.Errorf("expected the epic's default path %+v, got %+v", want, plan.Epic.Defaults)
	}
	if len(plan.Stories) != 10 {
		t.Fatalf("expected the plan's ten stories, got %d", len(plan.Stories))
	}

	if err := plan.Validate(); err != nil {
		t.Fatalf("expected the Mayor's own plan to be filable: %v", err)
	}

	// The story that overrides the default path is worked by the path it names.
	for _, story := range plan.Stories {
		if story.Key != "formulas" {
			continue
		}
		path, err := story.PathFrom(plan.Epic.Defaults)
		if err != nil {
			t.Fatalf("the formulas story has no path: %v", err)
		}
		if path.Model != domain.ModelSonnet || path.Formula != "chore" || path.Rig != "millwright" {
			t.Errorf("expected the overridden path, got %+v", path)
		}
		if story.Estimate != 30 || story.Acceptance == "" {
			t.Errorf("expected the story's estimate and acceptance criteria, got %+v", story)
		}
	}
}

func TestAPlanIsFiledWithNoStoryBeforeWhatItWaitsOn(t *testing.T) {
	written, err := os.ReadFile(realPlan)
	if err != nil {
		t.Fatalf("reading %s: %v", realPlan, err)
	}
	plan, err := domain.ParsePlan(written)
	if err != nil {
		t.Fatalf("reading the plan: %v", err)
	}

	order, err := plan.Order()
	if err != nil {
		t.Fatalf("ordering the plan: %v", err)
	}
	if len(order) != len(plan.Stories) {
		t.Fatalf("expected all %d stories in the order, got %d", len(plan.Stories), len(order))
	}

	placed := map[string]bool{}
	for _, story := range order {
		for _, need := range story.Needs {
			if !placed[need] {
				t.Fatalf("%s is filed before %s, which it waits on", story.Key, need)
			}
		}
		placed[story.Key] = true
	}
}

func TestAPlanSaysEveryReasonItCannotBeFiled(t *testing.T) {
	plan := domain.Plan{
		Epic: domain.PlanEpic{Defaults: domain.Path{Rig: "millwright", Harness: domain.HarnessClaude, Model: domain.ModelOpus, Effort: domain.EffortHigh}},
		Stories: []domain.PlanStory{
			{Key: "module", Title: "Go module"},
			{Key: "module", Title: "Go module again", Acceptance: "it passes"},
			{Key: "gateway", Title: "Gateway", Acceptance: "it passes", Needs: []string{"runner"}},
		},
	}

	err := plan.Validate()
	if err == nil {
		t.Fatal("expected a plan with this much wrong with it to be refused")
	}
	var refused *domain.PlanRefused
	if !asPlanRefused(err, &refused) {
		t.Fatalf("expected the refusal to carry its reasons, got %T", err)
	}
	for _, want := range []string{
		"the epic has no title",
		"story module has no acceptance criteria",
		"two stories share the key module",
		"branch is required",
		"story gateway waits on runner, which no story in this plan is",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got:\n%s", want, err)
		}
	}
}

func TestStoriesThatWaitOnEachOtherAreRefused(t *testing.T) {
	defaults := domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelOpus, Effort: domain.EffortHigh}
	plan := domain.Plan{
		Epic: domain.PlanEpic{Title: "Loop", Defaults: defaults},
		Stories: []domain.PlanStory{
			{Key: "a", Title: "A", Acceptance: "it passes", Needs: []string{"c"}},
			{Key: "b", Title: "B", Acceptance: "it passes"},
			{Key: "c", Title: "C", Acceptance: "it passes", Needs: []string{"a"}},
		},
	}

	err := plan.Validate()
	if err == nil {
		t.Fatal("expected stories that wait on each other to be refused")
	}
	if !strings.Contains(err.Error(), "these stories wait on each other: a needs c needs a") {
		t.Errorf("expected the refusal to name the loop, got:\n%s", err)
	}
	if _, err := plan.Order(); err == nil {
		t.Fatal("expected stories that wait on each other to have no order")
	}

	// A story that waits on itself is a loop of one, and is named as such.
	plan.Stories = []domain.PlanStory{{Key: "a", Title: "A", Acceptance: "it passes", Needs: []string{"a"}}}
	if err := plan.Validate(); err == nil || !strings.Contains(err.Error(), "story a waits on itself") {
		t.Errorf("expected a story that waits on itself to be refused, got %v", err)
	}
}

func TestAPlanThatIsNotAPlanSaysSo(t *testing.T) {
	if _, err := domain.ParsePlan([]byte("{")); err == nil {
		t.Fatal("expected half a JSON document not to be a plan")
	}
	// A key the format does not know is a refusal, not a silence.
	written := []byte(`{"epic":{"title":"E","defaults":{"brnach":"main"}},"stories":[]}`)
	if _, err := domain.ParsePlan(written); err == nil {
		t.Fatal("expected a misspelt path field to be refused")
	}
}

func TestAPathReadsAsOneLine(t *testing.T) {
	full := domain.Path{
		Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelSonnet, Effort: domain.EffortHigh, Formula: "chore", Host: "vps",
	}
	if got, want := full.Summary(), "millwright/main · claude/sonnet/high · chore · vps"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	// A path that sets nothing says so rather than printing separators.
	if got := (domain.Path{}).Summary(); got != "no path" {
		t.Errorf("expected an empty path to read as no path, got %q", got)
	}
	if got, want := (domain.Path{Rig: "millwright", Model: domain.ModelOpus}).Summary(), "millwright · opus"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// asPlanRefused is errors.As, spelled out so that the domain's test stays as
// plain as the domain.
func asPlanRefused(err error, target **domain.PlanRefused) bool {
	refused, ok := err.(*domain.PlanRefused)
	if ok {
		*target = refused
	}
	return ok
}

func TestTitlesOverTheTrackersLimitAreRefused(t *testing.T) {
	defaults := domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelOpus, Effort: domain.EffortHigh}
	plan := func(epicTitle, storyTitle string) domain.Plan {
		return domain.Plan{
			Epic:    domain.PlanEpic{Title: epicTitle, Defaults: defaults},
			Stories: []domain.PlanStory{{Key: "a", Title: storyTitle, Acceptance: "it passes\nExpect: none, because a test"}},
		}
	}
	long := strings.Repeat("t", domain.MaxTitleLength+1)
	atLimit := strings.Repeat("t", domain.MaxTitleLength)

	if err := plan(atLimit, atLimit).Validate(); err != nil {
		t.Errorf("titles at the limit should be filable, got %v", err)
	}
	err := plan("Loop", long).Validate()
	if err == nil || !strings.Contains(err.Error(), "story a has a title 501 bytes long") || strings.Contains(err.Error(), long) {
		t.Errorf("expected the story's title length named without the title, got %v", err)
	}
	err = plan(long, "A").Validate()
	if err == nil || !strings.Contains(err.Error(), "the epic has a title 501 bytes long") {
		t.Errorf("expected the epic's title length named, got %v", err)
	}
}

func TestStepTitleOverheadIsTheLongestWordingAStepPutsBeforeTheTitle(t *testing.T) {
	titles := []string{"Understand {{story}}: {{title}}", "Commit", "Write the failing test first"}
	want := len("Understand ") + domain.StoryIDReserve + len(": ")
	if got := domain.StepTitleOverhead(titles); got != want {
		t.Errorf("StepTitleOverhead = %d, want %d", got, want)
	}
	if got := domain.StepTitleOverhead([]string{"Commit"}); got != 0 {
		t.Errorf("a step that does not carry the title adds nothing, got %d", got)
	}
}

func TestFitTitleToStepsLeavesATitleThatFitsAlone(t *testing.T) {
	steps := []string{"Understand {{story}}: {{title}}", "Implement until green"}
	if got := domain.FitTitleToSteps("A short one", "mw-1", steps); got != "A short one" {
		t.Errorf("expected the title unchanged, got %q", got)
	}
}

func TestFitTitleToStepsCutsALongTitleWithAnEllipsisToFitTheStepTitle(t *testing.T) {
	steps := []string{"Understand {{story}}: {{title}}", "Implement until green"}
	got := domain.FitTitleToSteps(strings.Repeat("t", 499), "mw-gq6.295", steps)
	step := "Understand mw-gq6.295: " + got
	if len(step) > domain.MaxTitleLength {
		t.Errorf("expected the step title within %d, got %d", domain.MaxTitleLength, len(step))
	}
	if !strings.HasSuffix(got, domain.Ellipsis) {
		t.Errorf("expected the cut title to end in an ellipsis, got ...%q", got[len(got)-5:])
	}
}

func TestFitTitleToStepsCutsAtACharacterNotInsideOne(t *testing.T) {
	steps := []string{"Understand {{story}}: {{title}}"}
	got := domain.FitTitleToSteps(strings.Repeat("é", 400), "mw-1", steps)
	if !utf8.ValidString(got) {
		t.Errorf("expected a valid string, got %q", got)
	}
	if n := len("Understand mw-1: ") + len(got); n > domain.MaxTitleLength {
		t.Errorf("expected within %d, got %d", domain.MaxTitleLength, n)
	}
}

func TestFitTitleToStepsLeavesAFormulaWithNoTitleInItsStepsAlone(t *testing.T) {
	title := strings.Repeat("t", 500)
	if got := domain.FitTitleToSteps(title, "mw-1", []string{"Implement until green"}); got != title {
		t.Errorf("expected the title unchanged, got %d bytes", len(got))
	}
}

func TestAPlanStorysFilesAreItsFilesKey(t *testing.T) {
	plan, err := domain.ParsePlan([]byte(`{
		"epic": {"title": "E", "defaults": {"rig": "r", "branch": "main", "harness": "claude", "model": "opus", "effort": "high", "host": "vps"}},
		"stories": [
			{"key": "a", "title": "A", "acceptance": "x", "files": "domain/plan.go, application/*.go"},
			{"key": "b", "title": "B", "acceptance": "x", "path": {"files": "docs/"}},
			{"key": "c", "title": "C", "acceptance": "x", "path": {"files": "docs/"}, "files": "src/"}
		]
	}`))
	if err != nil {
		t.Fatalf("reading the plan: %v", err)
	}
	for i, want := range []string{"domain/plan.go, application/*.go", "docs/", "src/"} {
		story := plan.Stories[i]
		if got := story.PathOverrides().Files; got != want {
			t.Errorf("story %s: expected the overrides to carry the files key %q, got %q", story.Key, want, got)
		}
		path, err := story.PathFrom(plan.Epic.Defaults)
		if err != nil || path.Files != want {
			t.Errorf("story %s: expected its path to carry the files key %q, got %q (%v)", story.Key, want, path.Files, err)
		}
	}
}

// A Sweep: or Expect: line written in the description is not read by dispatch or
// mw next, which read the acceptance field: the filing refusal says where the
// line is (mw-gq6.548).
func TestPlanRefusalSaysAWantedLineIsInTheDescriptionNotTheAcceptance(t *testing.T) {
	defaults := domain.Path{Rig: domain.FactoryRig, Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelOpus, Effort: domain.EffortHigh}
	plan := func(title, description, acceptance string) error {
		return domain.Plan{
			Epic:    domain.PlanEpic{Title: "Loop", Defaults: defaults},
			Stories: []domain.PlanStory{{Key: "a", Title: title, Description: description, Acceptance: acceptance}},
		}.Validate()
	}
	err := plan("[bug] a fault", "Sweep: every X is checked\nExpect: refusals down", "it passes")
	if err == nil {
		t.Fatal("expected a refusal")
	}
	for _, want := range []string{
		"its Sweep line is in the description, not the acceptance field",
		"its Expect line is in the description, not the acceptance field",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal should say %q, got %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "no line begins with 'Sweep:'") || strings.Contains(err.Error(), "no line begins with 'Expect:'") {
		t.Errorf("the refusal should not say no line begins, got %v", err)
	}

	err = plan("[bug] a fault", "Nothing here.", "it passes")
	if err == nil || !strings.Contains(err.Error(), "no line begins with 'Sweep:'") || !strings.Contains(err.Error(), "no line begins with 'Expect:'") ||
		strings.Contains(err.Error(), "in the description") {
		t.Errorf("a plan with neither line anywhere keeps today's text, got %v", err)
	}
}

const priorityPlan = `{
  "epic": {"key": "e", "title": "E", "priority": 0, "defaults": {"rig": "millwright", "branch": "main", "harness": "claude", "model": "opus", "effort": "high", "formula": "tdd-feature", "host": "vps"}},
  "stories": [
    {"key": "zero", "title": "Zero", "priority": 0, "acceptance": "ok\nExpect: none, because a test plan"},
    {"key": "absent", "title": "Absent", "acceptance": "ok\nExpect: none, because a test plan"},
    {"key": "three", "title": "Three", "priority": 3, "acceptance": "ok\nExpect: none, because a test plan"}
  ]
}`

func TestAPlansPriorityOfZeroIsNotAnAbsentOne(t *testing.T) {
	plan, err := domain.ParsePlan([]byte(priorityPlan))
	if err != nil {
		t.Fatalf("reading the plan: %v", err)
	}
	if plan.Epic.Priority == nil || *plan.Epic.Priority != 0 {
		t.Errorf("expected the epic's priority to be a given 0, got %v", plan.Epic.Priority)
	}
	if p := plan.Stories[0].Priority; p == nil || *p != 0 {
		t.Errorf("expected the story that says 0 to hold a given 0, got %v", p)
	}
	if plan.Stories[1].Priority != nil {
		t.Errorf("expected the story that says nothing to hold no priority, got %d", *plan.Stories[1].Priority)
	}
	if p := plan.Stories[2].Priority; p == nil || *p != 3 {
		t.Errorf("expected 3, got %v", p)
	}
	if err := plan.Validate(); err != nil {
		t.Fatalf("expected the plan to be filable: %v", err)
	}
}

func TestAPriorityOutsideZeroToFourIsRefusedNamingTheStory(t *testing.T) {
	plan, err := domain.ParsePlan([]byte(priorityPlan))
	if err != nil {
		t.Fatal(err)
	}
	five, minus := 5, -1
	plan.Stories[2].Priority = &five
	plan.Stories[1].Priority = &minus
	plan.Epic.Priority = &five
	err = plan.Validate()
	if err == nil {
		t.Fatal("expected a refusal")
	}
	for _, want := range []string{"the epic has the priority 5", "story absent has the priority -1", "story three has the priority 5"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got:\n%v", want, err)
		}
	}
}

func TestPriorityLabelReadsPZeroToPFour(t *testing.T) {
	if got := domain.PriorityLabel(0); got != "P0" {
		t.Errorf("expected P0, got %s", got)
	}
}

// mw-ziz1ngu: a plan's story takes a host_why as its own key, which wins over the
// path's, as its files do, and is the story's HostWhy as it is filed.
func TestAPlansStoryTakesAHostWhyAsItsOwnKey(t *testing.T) {
	plan, err := domain.ParsePlan([]byte(`{"epic":{"key":"e","title":"t","defaults":{"rig":"r","branch":"main"}},` +
		`"stories":[{"key":"s","title":"t","acceptance":"a","path":{"host":"laptop"},"host_why":" only the Laptop has Docker "}]}`))
	if err != nil {
		t.Fatalf("the plan reader refused a story's host_why: %v", err)
	}
	if got := plan.Stories[0].PathOverrides(); got.Host != "laptop" || got.HostWhy != "only the Laptop has Docker" {
		t.Errorf("expected host=laptop with its host_why, got host=%q host_why=%q", got.Host, got.HostWhy)
	}

	story := domain.PlanStory{HostWhy: "the story's own", Overrides: domain.Path{Host: "laptop", HostWhy: "the path's"}}
	if got := story.PathOverrides().HostWhy; got != "the story's own" {
		t.Errorf("expected the story's own host_why to win, got %q", got)
	}
	if got := (domain.PlanStory{Overrides: domain.Path{HostWhy: "the path's"}}).PathOverrides().HostWhy; got != "the path's" {
		t.Errorf("expected a story with no host_why key to keep the path's, got %q", got)
	}
}
