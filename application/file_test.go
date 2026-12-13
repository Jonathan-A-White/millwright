package application_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// twoStoryPlan is the smallest plan worth filing: one story that waits on
// nothing and one that waits on it.
func twoStoryPlan() domain.Plan {
	return domain.Plan{
		Epic: domain.PlanEpic{
			Key:      "skeleton",
			Title:    "Walking skeleton",
			Priority: intp(1),
			Success:  "One story goes from the plan file to a commit.",
			Defaults: domain.Path{
				Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude,
				Model: domain.ModelOpus, Effort: domain.EffortHigh, Formula: "tdd-feature", Host: "vps",
			},
		},
		Stories: []domain.PlanStory{
			{Key: "module", Title: "Go module", Acceptance: "make test passes\nExpect: none, because a test plan", Estimate: 60},
			{Key: "gateway", Title: "Beads gateway", Acceptance: "make test passes\nExpect: none, because a test plan", Needs: []string{"module"}},
		},
	}
}

func TestAPlanNobodyApprovedStaysHeld(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	filed, err := application.File{
		Tracker: tracker,
		Out:     out,
		Approve: func(context.Context, application.FiledPlan) (bool, error) { return false, nil },
	}.Run(context.Background(), twoStoryPlan())
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}
	if filed.Released {
		t.Error("expected a plan nobody approved not to be released")
	}

	ready, err := tracker.ReadyStories(context.Background(), filed.EpicID, "vps")
	if err != nil {
		t.Fatalf("listing the ready stories: %v", err)
	}
	if len(ready) != 0 {
		t.Fatalf("expected nothing to be ready, got %v", apptest.IDs(ready))
	}
	// The person is told plainly that filing again is not how to release them.
	for _, want := range []string{"nothing here can be dispatched", "would file a second copy", "mw release " + filed.EpicID} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected the report to say %q, got:\n%s", want, out.String())
		}
	}
}

func TestAnApprovedPlanSaysWhatIsReadyNow(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	filed, err := application.File{
		Tracker: tracker,
		Out:     out,
		Approve: func(context.Context, application.FiledPlan) (bool, error) { return true, nil },
	}.Run(context.Background(), twoStoryPlan())
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}
	if !filed.Released {
		t.Fatal("expected an approved plan to be released")
	}
	if got := filed.Unblocked(); len(got) != 1 || got[0] != filed.Stories[0].ID {
		t.Fatalf("expected only the story that waits on nothing to be ready, got %v", got)
	}
	if !strings.Contains(out.String(), "Ready now: "+filed.Stories[0].ID) {
		t.Errorf("expected the report to say what is ready now, got:\n%s", out.String())
	}
	// The estimate and what each story waits on are in the tree.
	if !strings.Contains(out.String(), "60m") || !strings.Contains(out.String(), "waits on "+filed.Stories[0].ID) {
		t.Errorf("expected the tree to carry the estimate and what the second story waits on, got:\n%s", out.String())
	}
}

func TestAPlanIsNotFiledAtAllWhenItCannotBeFiled(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	plan := twoStoryPlan()
	plan.Epic.Defaults.Branch = ""

	if _, err := (application.File{Tracker: tracker}).Run(context.Background(), plan); err == nil {
		t.Fatal("expected a plan whose stories have no branch to be refused")
	}
	if epics, stories := tracker.Epics(), tracker.Stories(); len(epics) != 0 || len(stories) != 0 {
		t.Fatalf("expected nothing to be written, got epics %v and stories %v", epics, stories)
	}
}

// halfATracker files the epic and the first story, then refuses — the way a
// tracker that dies halfway through does.
type halfATracker struct {
	*apptest.FakeTracker
	filed int
}

func (h *halfATracker) CreateStory(ctx context.Context, story application.NewStory) (string, error) {
	if h.filed > 0 {
		return "", errors.New("the database is locked")
	}
	h.filed++
	return h.FakeTracker.CreateStory(ctx, story)
}

func TestFilingThatStopsHalfwaySaysWhatIsAlreadyFiled(t *testing.T) {
	tracker := &halfATracker{FakeTracker: apptest.NewFakeTracker()}
	tracker.AddFormula("tdd-feature")

	_, err := (application.File{Tracker: tracker}).Run(context.Background(), twoStoryPlan())
	if err == nil {
		t.Fatal("expected filing to fail when the tracker refuses a story")
	}
	for _, want := range []string{"gateway", "the epic and 1 of its stories are filed and held", "the database is locked"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the failure to say %q, got %q", want, err)
		}
	}
	// What was filed is held, so a half-filed plan is still not dispatchable.
	ready, err := tracker.ReadyStories(context.Background(), tracker.Epics()[0], "vps")
	if err != nil {
		t.Fatalf("listing the ready stories: %v", err)
	}
	if len(ready) != 0 {
		t.Fatalf("expected a half-filed plan to leave nothing ready, got %v", apptest.IDs(ready))
	}
}

func TestFilingNeedsAWorkTracker(t *testing.T) {
	if _, err := (application.File{}).Run(context.Background(), twoStoryPlan()); err == nil {
		t.Fatal("expected filing with no work tracker to be refused")
	}
}

// mw-gq6.244: bd takes a title of at most 500 bytes, and pouring a formula
// puts a step's own words before the story's title, so a title that fits can
// still be refused at the pour. The plan is refused before anything is filed.
func TestAPlanWhoseTitleOverflowsAStepTitleIsRefusedBeforeAnythingIsFiled(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature",
		application.FormulaStep{ID: "understand", Title: "Understand {{story}}: {{title}}"},
		application.FormulaStep{ID: "red", Title: "Write the failing feature or test first"},
	)
	plan := twoStoryPlan()
	plan.Stories[0].Title = strings.Repeat("t", 480)

	_, err := application.File{Tracker: tracker}.Run(context.Background(), plan)
	if err == nil {
		t.Fatal("expected a 480-character title on tdd-feature to be refused")
	}
	for _, want := range []string{"module", "480", "tdd-feature", "500"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the refusal to say %q, got %v", want, err)
		}
	}
	if strings.Contains(err.Error(), plan.Stories[0].Title) {
		t.Errorf("expected the title not to be repeated in the refusal")
	}
	if asked := tracker.Asked(); len(asked) != 0 {
		t.Errorf("expected nothing written, tracker was asked %v", asked)
	}

	plan.Stories[0].Title = strings.Repeat("t", 450)
	if _, err := (application.File{Tracker: tracker}).Run(context.Background(), plan); err != nil {
		t.Errorf("expected a 450-character title to be filed, got %v", err)
	}
}

// blindTracker is a tracker that cannot say what is in flight.
type blindTracker struct{ *apptest.FakeTracker }

func (blindTracker) WorkInHand(context.Context) (application.WorkInHand, error) {
	return application.WorkInHand{}, errors.New("the vault is out of reach")
}

func TestFilingNamesTheStoriesInFlightAndAddsNothing(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	tracker.AddStory("", domain.Story{ID: "mw-run1", Title: "Rework", Overrides: domain.Path{Rig: "millwright", Files: "application/*.go"}})
	if err := tracker.SetStatus("mw-run1", apptest.StatusInProgress); err != nil {
		t.Fatalf("setting up: %v", err)
	}
	plan := twoStoryPlan()
	plan.Stories[1].Files = "application/file.go"
	out := &strings.Builder{}

	filed, err := application.File{Tracker: tracker, Out: out}.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}

	gateway := filed.Stories[1]
	if want := []application.InFlight{{ID: "mw-run1", Title: "Rework", Share: "application/file.go"}}; len(gateway.InFlight) != 1 || gateway.InFlight[0] != want[0] {
		t.Errorf("expected the gateway story to overlap %+v, got %+v", want, gateway.InFlight)
	}
	said := "in flight: mw-run1 Rework (shares application/file.go)\n        bd dep add " + gateway.ID + " mw-run1\n"
	if !strings.Contains(out.String(), said) {
		t.Errorf("expected the tree to say %q, got:\n%s", said, out)
	}
	for _, need := range gateway.Needs {
		if need == "mw-run1" {
			t.Errorf("expected filing not to make the story wait on mw-run1")
		}
	}
}

func TestAnUnreadableFlightRefusesNothing(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	filed, err := application.File{Tracker: blindTracker{tracker}, Out: out}.Run(context.Background(), twoStoryPlan())
	if err != nil {
		t.Fatalf("expected the plan to be filed all the same: %v", err)
	}
	if len(filed.Stories) != 2 || !strings.Contains(out.String(), "could not be read") {
		t.Errorf("expected both stories filed and a note that flight could not be read, got %d and:\n%s", len(filed.Stories), out)
	}
}

func TestFileRefusesAPlanWhoseStoryNamesAFormulaNotInstalledBeforeCreatingAnything(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	plan := twoStoryPlan()
	plan.Stories[1].Overrides.Formula = "bug"

	_, err := application.File{Tracker: tracker}.Run(context.Background(), plan)
	if err == nil {
		t.Fatal("expected a plan naming formula bug to be refused")
	}
	for _, said := range []string{"gateway", "bug", "not installed", "tdd-feature"} {
		if !strings.Contains(err.Error(), said) {
			t.Errorf("expected the refusal to say %q, got %q", said, err)
		}
	}
	if tracker.Writes() != 0 {
		t.Errorf("expected nothing created, the tracker took %d writes", tracker.Writes())
	}
}

// size (mw-1ljpo9.3): mw file warns of a story with none, and of an L or XL
// that is released; it never refuses either.
func sizedPlan(sizes ...domain.Size) domain.Plan {
	plan := twoStoryPlan()
	plan.Stories = nil
	for i, size := range sizes {
		plan.Stories = append(plan.Stories, domain.PlanStory{
			Key: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("Story %d", i), Acceptance: "make test passes\nExpect: none, because a test plan",
			Overrides: domain.Path{Size: size},
		})
	}
	return plan
}

func TestFilingAStoryWithNoSizeWarnsAndFilesItAnyway(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	filed, err := application.File{Tracker: tracker, Out: out}.Run(context.Background(), sizedPlan("", domain.SizeS))
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	want := filed.Stories[0].ID + ": no size (mw path set " + filed.Stories[0].ID + " size=XS|S|M|L|XL)"
	if !strings.Contains(out.String(), want) {
		t.Errorf("expected %q, got:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), filed.Stories[1].ID+": no size") {
		t.Errorf("expected no warning for the story that has a size, got:\n%s", out.String())
	}
	if len(tracker.Stories()) != 2 {
		t.Errorf("expected both stories filed, got %v", tracker.Stories())
	}
}

func TestFilingALargeStoryWarnsOnlyWhenTheyAreReleased(t *testing.T) {
	for _, approved := range []bool{false, true} {
		tracker := apptest.NewFakeTracker()
		tracker.AddFormula("tdd-feature")
		out := &strings.Builder{}
		file := application.File{Tracker: tracker, Out: out}
		if approved {
			file.Approve = func(context.Context, application.FiledPlan) (bool, error) { return true, nil }
		}

		filed, err := file.Run(context.Background(), sizedPlan(domain.SizeL, domain.SizeXL, domain.SizeM))
		if err != nil {
			t.Fatalf("filing: %v", err)
		}
		for i, size := range []string{"L", "XL"} {
			want := filed.Stories[i].ID + ": size " + size + " is released"
			if got := strings.Contains(out.String(), want); got != approved {
				t.Errorf("approved=%v: expected warning %q present=%v, got:\n%s", approved, want, approved, out.String())
			}
		}
		if strings.Contains(out.String(), filed.Stories[2].ID+": size M") || strings.Contains(out.String(), "no size") {
			t.Errorf("approved=%v: expected no warning for an M story, got:\n%s", approved, out.String())
		}
	}
}

func TestFilingAStoryWithABadSizeIsRefused(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	_, err := application.File{Tracker: tracker}.Run(context.Background(), sizedPlan("huge"))
	if err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatalf("expected a refusal naming size, got %v", err)
	}
	if len(tracker.Epics()) != 0 {
		t.Errorf("expected nothing written, got %v", tracker.Epics())
	}
}

// mw-gq6.594: a Tester story with no 'Landed story:' line could run a whole
// session and then file nothing, so a plan holding one is refused before any of
// it is written.
func TestAPlanWithATesterStoryNamingNoLandedStoryIsRefusedBeforeAnythingIsFiled(t *testing.T) {
	for name, story := range map[string]domain.PlanStory{
		"labelled tester": {Key: "drive", Title: "Tester: drive it", Labels: []string{application.LabelTester},
			Description: "Drive it on a phone.", Acceptance: "FINDINGS written\nExpect: none, because a test plan"},
		"worked by the tester formula": {Key: "drive", Title: "Tester: drive it", Overrides: domain.Path{Formula: application.TesterFormula},
			Description: "Drive it on a phone.", Acceptance: "FINDINGS written\nExpect: none, because a test plan"},
	} {
		t.Run(name, func(t *testing.T) {
			tracker := apptest.NewFakeTracker()
			tracker.AddFormula("tdd-feature")
			tracker.AddFormula(application.TesterFormula)
			plan := twoStoryPlan()
			plan.Stories = append(plan.Stories, story)

			_, err := application.File{Tracker: tracker}.Run(context.Background(), plan)
			if err == nil || !strings.Contains(err.Error(), "drive") || !strings.Contains(err.Error(), application.TesterLandedLine) {
				t.Fatalf("want a refusal naming the story and the line, got %v", err)
			}
			if len(tracker.Stories()) != 0 || len(tracker.Epics()) != 0 {
				t.Errorf("something was filed: %v %v", tracker.Epics(), tracker.Stories())
			}
		})
	}
}

func TestAPlanWithATesterStoryNamingItsLandedStoryIsFiled(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	plan := twoStoryPlan()
	plan.Stories = append(plan.Stories, domain.PlanStory{Key: "drive", Title: "Tester: drive it", Labels: []string{application.LabelTester},
		Description: application.TesterLandedLine + "mw-gq6.5 (landed on main)", Acceptance: "FINDINGS written\nExpect: none, because a test plan"})
	if _, err := (application.File{Tracker: tracker}).Run(context.Background(), plan); err != nil {
		t.Fatalf("filing: %v", err)
	}
}

// mw-gq6.797: a story titled as the Tester's are ("Test: ...") is a Tester story
// whether or not it carries the label or the formula, and mw-5r3p30.300, filed
// that way, ran 76 turns before its close-out found no 'Landed story:' line. It is
// refused at filing, by mw file and by mw file --check.
func TestAPlanWithAStoryTitledAsATesterNamingNoLandedStoryIsRefusedAtFiling(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	plan := twoStoryPlan()
	plan.Stories = append(plan.Stories, domain.PlanStory{Key: "drive", Title: application.TesterTitlePrefix + "drive it",
		Description: "Drive it on a phone.", Acceptance: "FINDINGS written\nExpect: none, because a test plan"})

	_, err := application.File{Tracker: tracker}.Run(context.Background(), plan)
	if err == nil || !strings.Contains(err.Error(), "drive") || !strings.Contains(err.Error(), application.TesterLandedLine) {
		t.Fatalf("want a refusal naming the story and the line, got %v", err)
	}
	if len(tracker.Stories()) != 0 || len(tracker.Epics()) != 0 {
		t.Errorf("something was filed: %v %v", tracker.Epics(), tracker.Stories())
	}
	if err := (application.File{Tracker: tracker}).Check(context.Background(), plan); err == nil || !strings.Contains(err.Error(), application.TesterLandedLine) {
		t.Errorf("want mw file --check to refuse it too, got %v", err)
	}
}

func intp(n int) *int { return &n }

// priorityPlan is a plan whose epic and first story say P0, whose second says
// nothing and whose third says P3.
func priorityPlan() domain.Plan {
	plan := twoStoryPlan()
	plan.Epic.Priority = intp(0)
	plan.Stories = []domain.PlanStory{
		{Key: "zero", Title: "Zero", Priority: intp(0), Acceptance: "ok\nExpect: none, because a test plan"},
		{Key: "absent", Title: "Absent", Acceptance: "ok\nExpect: none, because a test plan"},
		{Key: "three", Title: "Three", Priority: intp(3), Acceptance: "ok\nExpect: none, because a test plan"},
	}
	return plan
}

func TestAPlansPriorityOfZeroIsFiledAsP0AndAbsentAsTheDefault(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	filed, err := application.File{Tracker: tracker, Out: out}.Run(context.Background(), priorityPlan())
	if err != nil {
		t.Fatalf("filing the plan: %v", err)
	}
	epic, err := tracker.ShowEpic(context.Background(), filed.EpicID)
	if err != nil {
		t.Fatal(err)
	}
	if epic.Priority != 0 {
		t.Errorf("expected the epic at P0, got %d", epic.Priority)
	}
	want := []int{0, application.DefaultPriority, 3}
	for i, story := range filed.Stories {
		detail, err := tracker.ShowStory(context.Background(), story.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Priority != want[i] {
			t.Errorf("expected story %s at priority %d, got %d", story.Key, want[i], detail.Priority)
		}
	}
	// The tree names each story's priority.
	for _, line := range []string{"held · P0", "held · P2", "held · P3"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("expected the tree to say %q, got:\n%s", line, out.String())
		}
	}
}

func TestCheckSaysTheStoriesPrioritiesAndFilesNothing(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	out := &strings.Builder{}

	if err := (application.File{Tracker: tracker, Out: out}).Check(context.Background(), priorityPlan()); err != nil {
		t.Fatalf("checking the plan: %v", err)
	}
	for _, line := range []string{"the epic: P0", "story zero: P0", "story absent: P2", "story three: P3", "ok: 3 stories would be filed"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("expected --check to say %q, got:\n%s", line, out.String())
		}
	}
	if len(tracker.Epics()) != 0 || len(tracker.Stories()) != 0 {
		t.Error("expected --check to file nothing")
	}
}

func TestAPriorityOutsideZeroToFourIsRefusedByCheckAndByFilingAndNothingIsFiled(t *testing.T) {
	plan := priorityPlan()
	plan.Stories[2].Priority = intp(7)

	for name, run := range map[string]func(application.File) error{
		"check": func(f application.File) error { return f.Check(context.Background(), plan) },
		"file": func(f application.File) error {
			_, err := f.Run(context.Background(), plan)
			return err
		},
	} {
		tracker := apptest.NewFakeTracker()
		tracker.AddFormula("tdd-feature")
		err := run(application.File{Tracker: tracker})
		if err == nil || !strings.Contains(err.Error(), "story three has the priority 7") {
			t.Errorf("%s: expected a refusal naming story three and 7, got %v", name, err)
		}
		if len(tracker.Epics()) != 0 || len(tracker.Stories()) != 0 {
			t.Errorf("%s: expected nothing to be filed", name)
		}
	}
}

// TestFileWarnsWhenABranchCannotBeJudged: a rig checked out here whose origin
// cannot be read is warned of once, by rig and branch, on Err, for Run and for
// Check; a rig not checked out here and one whose origin is read say nothing.
func TestFileWarnsWhenABranchCannotBeJudged(t *testing.T) {
	const warnLine = "WARN: branch=main was not checked against the origin of millwright: /rigs/millwright has no origin that can be read\n"
	cases := []struct {
		name string
		rigs map[string]string
		set  func(*apptest.FakeRigFiles)
		want string
	}{
		{"an origin that cannot be read", map[string]string{"millwright": "/rigs/millwright"}, func(*apptest.FakeRigFiles) {}, warnLine},
		{"an origin that is read", map[string]string{"millwright": "/rigs/millwright"}, func(r *apptest.FakeRigFiles) { r.AddOrigin("/rigs/millwright", "main", "main") }, ""},
		{"a rig not checked out here", map[string]string{}, func(*apptest.FakeRigFiles) {}, ""},
	}
	for _, c := range cases {
		for _, how := range []string{"Run", "Check"} {
			t.Run(c.name+"/"+how, func(t *testing.T) {
				tracker := apptest.NewFakeTracker()
				tracker.AddFormula("tdd-feature")
				rigFiles := apptest.NewFakeRigFiles()
				c.set(rigFiles)
				var errOut strings.Builder
				f := application.File{Tracker: tracker, Rigs: c.rigs, RigFiles: rigFiles, Out: &strings.Builder{}, Err: &errOut}
				var err error
				if how == "Run" {
					_, err = f.Run(context.Background(), twoStoryPlan())
				} else {
					err = f.Check(context.Background(), twoStoryPlan())
				}
				if err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				if got := errOut.String(); got != c.want {
					t.Errorf("expected on Err %q, got %q", c.want, got)
				}
			})
		}
	}
}

// timedOutNeedsTracker is a tracker whose create fails when it carries Needs,
// as bd's does when the cycle check run inside a create with --deps times out
// (mw-gq6.1495), and whose AddBlocker works, failing the first failures tries
// of each wait on the same fault.
type timedOutNeedsTracker struct {
	*apptest.FakeTracker
	failures int
	tries    int
}

var errCycleCheckTimedOut = errors.New("invalid dependency: failed to check for dependency cycle: read tcp 10.0.0.2:3307: i/o timeout")

func (s *timedOutNeedsTracker) CreateStory(ctx context.Context, story application.NewStory) (string, error) {
	if len(story.Needs) > 0 {
		return "", errCycleCheckTimedOut
	}
	return s.FakeTracker.CreateStory(ctx, story)
}

func (s *timedOutNeedsTracker) AddBlocker(ctx context.Context, blocked, blocker string) error {
	s.tries++
	if s.tries <= s.failures {
		return errCycleCheckTimedOut
	}
	return s.FakeTracker.AddBlocker(ctx, blocked, blocker)
}

func TestAPlanWhoseWaitsTimeOut(t *testing.T) {
	for _, failures := range []int{0, 2} {
		base := apptest.NewFakeTracker()
		base.AddFormula("tdd-feature")
		tracker := &timedOutNeedsTracker{FakeTracker: base, failures: failures}
		var pauses int

		filed, err := application.File{
			Tracker: tracker,
			Pause:   func(context.Context, time.Duration) error { pauses++; return nil },
		}.Run(context.Background(), twoStoryPlan())
		if err != nil {
			t.Fatalf("failures %d: expected the plan filed, got %v", failures, err)
		}
		if len(filed.Stories) != 2 {
			t.Fatalf("failures %d: expected two stories filed, got %d", failures, len(filed.Stories))
		}
		first, second := filed.Stories[0].ID, filed.Stories[1].ID
		epic, err := base.ShowEpic(context.Background(), filed.EpicID)
		if err != nil {
			t.Fatalf("failures %d: reading the epic: %v", failures, err)
		}
		var needs []string
		for _, s := range epic.Stories {
			if s.Story.ID == second {
				needs = s.Needs
			}
		}
		if !slices.Equal(needs, []string{first}) {
			t.Errorf("failures %d: expected %s to wait on %s, got %q", failures, second, first, needs)
		}
		if failures > 0 && pauses == 0 {
			t.Errorf("failures %d: expected a pause before the wait was tried again", failures)
		}
	}
}

func TestAPlanWhoseWaitsAlwaysTimeOutIsFiledHeldAndSaysWhichWaitsAreUnwritten(t *testing.T) {
	base := apptest.NewFakeTracker()
	base.AddFormula("tdd-feature")
	tracker := &timedOutNeedsTracker{FakeTracker: base, failures: 1 << 30}

	filed, err := application.File{
		Tracker: tracker,
		Pause:   func(context.Context, time.Duration) error { return nil },
	}.Run(context.Background(), twoStoryPlan())
	if err == nil {
		t.Fatal("expected an error when a wait could not be written")
	}
	if len(filed.Stories) != 2 {
		t.Fatalf("expected both stories filed, got %d", len(filed.Stories))
	}
	for _, want := range []string{filed.Stories[1].ID, filed.Stories[0].ID, "i/o timeout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to say %q, got %q", want, err)
		}
	}
}

// mw-gq6.1703: a story a plan pins to a named host with no host_why is warned of,
// as mw path set and mw release warn of it, in mw file and in mw file --check.
// Run names the story by the id it was filed under, and Check by its plan key.
func TestFileWarnsOfAHostPinWithNoHostWhy(t *testing.T) {
	plan := func(hostWhy string) domain.Plan {
		p := twoStoryPlan()
		p.Epic.Defaults.Host = ""
		p.Stories[0].Overrides.Host = "desktop"
		p.Stories[0].HostWhy = hostWhy
		return p
	}
	cases := []struct {
		name  string
		label string
		run   func(application.File, domain.Plan) error
	}{
		{"mw file", "f-1.1", func(f application.File, p domain.Plan) error { _, err := f.Run(context.Background(), p); return err }},
		{"mw file --check", "module", func(f application.File, p domain.Plan) error { return f.Check(context.Background(), p) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := "WARN: " + c.label + ": pinned to host=desktop with no host_why"
			tracker := apptest.NewFakeTracker()
			tracker.AddFormula("tdd-feature")
			var warned strings.Builder
			if err := c.run(application.File{Tracker: tracker, Err: &warned, Out: &strings.Builder{}}, plan("")); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(warned.String(), want) {
				t.Errorf("expected a warning %q, got %q", want, warned.String())
			}
			if n := strings.Count(warned.String(), "no host_why"); n != 1 {
				t.Errorf("expected one story warned of (the other has no pin), got %d: %q", n, warned.String())
			}

			warned.Reset()
			if err := c.run(application.File{Tracker: tracker, Err: &warned, Out: &strings.Builder{}}, plan("the desktop has the GPU")); err != nil {
				t.Fatalf("with a why: %v", err)
			}
			if strings.Contains(warned.String(), "no host_why") {
				t.Errorf("a pin with its host_why was warned of: %q", warned.String())
			}
		})
	}
}

// mw-gq6.1165, mw-gq6.1703: a story's host is written host=auto when its host is
// retired, and its host_why goes with it: a story on host=auto has no pin to explain.
func TestFileWritesNoHostWhyWithAHostItMendedToAuto(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	plan := twoStoryPlan()
	plan.Epic.Defaults.Host = ""
	plan.Stories[0].Overrides.Host = "old-box"
	plan.Stories[0].HostWhy = "it had the GPU"

	filed, err := application.File{Tracker: tracker, Retired: []string{"old-box"}, Out: &strings.Builder{}, Err: &strings.Builder{}}.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	meta := tracker.Metadata(filed.Stories[0].ID)
	if meta["host"] != domain.HostAuto || meta["host_why"] != "" {
		t.Errorf("expected host=auto and no host_why, got host=%q host_why=%q", meta["host"], meta["host_why"])
	}
}

// mw-gq6.1973: a plan story that lists its member bugs is filed with a 'Folded
// bugs' line and one '• <id>: <text>' bullet per bug, the shape mw fold
// supersede reads.
func foldPlan() domain.Plan {
	plan := twoStoryPlan()
	plan.Stories = append(plan.Stories, domain.PlanStory{
		Key: "fold", Title: "[bug] millwright: Fold: Talk", Description: "Folds the talk faults.",
		Acceptance: "1. Each folded bug's own check passes:\n• mw-b.1: go test ./a\n• mw-b.2: go test ./b\nSweep: none, because a test plan\nExpect: none, because a test plan",
		FoldedBugs: []domain.PlanFoldedBug{{ID: "mw-b.1", Text: "[bug] Talk: fault 1"}, {ID: "mw-b.2", Text: "[bug] Talk: fault 2"}},
	})
	return plan
}

func TestFilePlanFoldedBugs(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	filed, err := application.File{Tracker: tracker}.Run(context.Background(), foldPlan())
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	d, err := tracker.ShowStory(context.Background(), filed.Stories[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	want := "Folds the talk faults.\n\nFolded bugs:\n• mw-b.1: [bug] Talk: fault 1\n• mw-b.2: [bug] Talk: fault 2"
	if d.Description != want {
		t.Errorf("description = %q, want %q", d.Description, want)
	}
	// A story with no member list is filed as written.
	plain, _ := tracker.ShowStory(context.Background(), filed.Stories[0].ID)
	if strings.Contains(plain.Description, "Folded bugs") {
		t.Errorf("a story with no members got a list: %q", plain.Description)
	}
}

func TestFoldSupersedeFiledPlan(t *testing.T) {
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	tracker.AddEpic("mw-e", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: domain.ModelSonnet, Effort: domain.EffortHigh, Host: "vps", Formula: "tdd-feature"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-b.1", Title: "[bug] Talk: fault 1"})
	tracker.AddStory("mw-e", domain.Story{ID: "mw-b.2", Title: "[bug] Talk: fault 2"})
	filed, err := application.File{Tracker: tracker}.Run(context.Background(), foldPlan())
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	fold := filed.Stories[2].ID
	report, err := application.FoldSupersede{Tracker: tracker, Fold: fold, Out: &strings.Builder{}}.Run(context.Background())
	if err != nil {
		t.Fatalf("supersede: %v", err)
	}
	if len(report.Bugs) != 2 {
		t.Fatalf("report names %d bugs, want 2: %+v", len(report.Bugs), report.Bugs)
	}
	for _, id := range []string{"mw-b.1", "mw-b.2"} {
		if tracker.SupersededBy(id) != fold {
			t.Errorf("%s superseded by %q, want %s", id, tracker.SupersededBy(id), fold)
		}
	}
}

// mw-gq6.1981: a plan's epic can pin a host with its why: the epic's own
// "host_why" key is written to the epic's defaults, and mw file and mw file
// --check both pass it.
func TestAPlanEpicCanPinAHostWithItsWhy(t *testing.T) {
	written := `{"epic":{"key":"e","title":"Epic","success_criteria":"done","host_why":" only the Laptop has Docker ",` +
		`"defaults":{"rig":"millwright","branch":"main","harness":"claude","model":"opus","effort":"high","formula":"tdd-feature","host":"vps"}},` +
		`"stories":[{"key":"s","title":"t","acceptance":"make test passes\nExpect: none, because a test plan"}]}`
	plan, err := domain.ParsePlan([]byte(written))
	if err != nil {
		t.Fatalf("expected an epic with a host_why to be read, got %v", err)
	}
	tracker := apptest.NewFakeTracker()
	tracker.AddFormula("tdd-feature")
	var warned strings.Builder
	file := application.File{Tracker: tracker, Err: &warned, Out: &strings.Builder{}}
	if err := file.Check(context.Background(), plan); err != nil {
		t.Fatalf("mw file --check refused the plan: %v", err)
	}
	filed, err := file.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("mw file refused the plan: %v", err)
	}
	if filed.Defaults.Host != "vps" || filed.Defaults.HostWhy != "only the Laptop has Docker" {
		t.Errorf("expected the epic's host=vps with its why, got host=%q host_why=%q", filed.Defaults.Host, filed.Defaults.HostWhy)
	}
	story, err := tracker.ShowStory(context.Background(), filed.Stories[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := story.Merged(); got.Host != "vps" || got.HostWhy != "only the Laptop has Docker" {
		t.Errorf("expected the story to inherit the epic's host=vps and its why, got host=%q host_why=%q", got.Host, got.HostWhy)
	}
}
