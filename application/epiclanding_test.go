package application_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-svhwiaj.11: the story that puts an epic branch on main, one labelled
// epic-landing, is checked by the rig's whole gate and every changed spec,
// whatever would shorten another story's check, and is refused while origin's
// epic branch has commits it lacks (features/epic_landing.feature has the
// close-out).

// shortenedRig is dataRig on a host whose [builder_gate] key is set for it.
type shortenedRig struct{ *dataRig }

func (shortenedRig) BuilderGateReached(string) bool { return true }
func (shortenedRig) ReachedLine(context.Context, string, string, string) (application.ReachedLine, error) {
	return application.ReachedLine{Line: "reached {files}", Command: "reached src/review.ts", Files: 1}, nil
}

// epicOrigin is headedLanding whose origin may lack the epic branch.
type epicOrigin struct {
	*headedLanding
	noBranch bool
}

func (e epicOrigin) RefHead(ctx context.Context, rigDir, ref string) (string, error) {
	if e.noBranch && strings.HasPrefix(ref, "origin/epic/") {
		return "", errors.New("unknown revision " + ref)
	}
	return e.headedLanding.RefHead(ctx, rigDir, ref)
}

// anEpicLanding is one check of a story, labelled as given, of a rig whose gate
// is the parts lint and unit, on a host that gates it by the tests its change
// reaches and has a data key.
type anEpicLanding struct {
	labels   []string
	files    []string
	lacks    int
	noBranch bool

	gate    *dataRig
	records *mapRecords
	specs   *specsCounted
	tracker *apptest.FakeTracker
}

func newEpicLanding(t *testing.T, labels ...string) *anEpicLanding {
	t.Helper()
	tracker := aStoryOnTheLaptop()
	if err := tracker.SetLabels("mw-x.1", labels...); err != nil {
		t.Fatal(err)
	}
	return &anEpicLanding{
		labels: labels, files: []string{"src/review.ts"},
		gate: &dataRig{}, records: &mapRecords{}, specs: &specsCounted{}, tracker: tracker,
	}
}

func (a *anEpicLanding) check(part int) (string, application.CheckReport, error) {
	var out bytes.Buffer
	landing := &headedLanding{fakeRetryLanding: &fakeRetryLanding{AheadCount: 1, BehindCount: a.lacks}, head: "abc1234abc1234abc1234abc1234abc1234abc12"}
	report, err := application.Check{
		Tracker: a.tracker, Landing: epicOrigin{headedLanding: landing, noBranch: a.noBranch},
		Checks: &scriptedChecks{passes: []bool{true}}, Changes: dataFilesChanged(a.files),
		Parts: shortenedRig{a.gate}, Records: a.records, Part: part, SpecChecks: a.specs,
		Host: "laptop", Remote: "origin",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  &out,
	}.Run(context.Background(), "mw-x.1")
	return out.String(), report, err
}

func TestACheckOfAnEpicLandingRunsEveryPartAndTheSpecsAndSaysWhy(t *testing.T) {
	for name, files := range map[string][]string{
		"the builder gate": {"src/review.ts"},
		"a data scope":     {"data/lxx/choices/gen-01.tsv"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEpicLanding(t, domain.EpicLandingLabel)
			a.files = files
			for part := 1; part <= 2; part++ {
				said, _, err := a.check(part)
				if err != nil {
					t.Fatalf("part %d: %v\n%s", part, err, said)
				}
				wantWhy(t, said)
			}
			said, report, _ := a.check(0)
			wantWhy(t, said)
			if got := a.gate.commands(); got != "lint,unit" {
				t.Errorf("expected every part of the rig's gate to run and nothing else, got %q\n%s", got, said)
			}
			if a.specs.runs != 1 {
				t.Errorf("expected the changed specs to run once, ran %d times\n%s", a.specs.runs, said)
			}
			for _, refusal := range report.Refusals {
				if refusal.Reason != application.ReasonOpenSteps {
					t.Errorf("unexpected refusal %s: %s", refusal.Reason, refusal.Why)
				}
			}
			for _, short := range []string{"data scope  ", "reached  "} {
				if strings.Contains(said, short) {
					t.Errorf("expected no word of %q, got:\n%s", short, said)
				}
			}
		})
	}
}

// wantWhy is the check saying why it runs everything, in its first lines.
func wantWhy(t *testing.T, said string) {
	t.Helper()
	first := said
	if lines := strings.SplitN(said, "\n", 3); len(lines) == 3 {
		first = lines[0] + "\n" + lines[1]
	}
	for _, want := range []string{"labelled epic-landing", "every part", "changed specs", "[builder_gate]"} {
		if !strings.Contains(first, want) {
			t.Errorf("expected the first lines to say %q, got:\n%s", want, said)
		}
	}
}

func TestAStoryWithNoLabelIsGatedByWhatItReachesAsBefore(t *testing.T) {
	a := newEpicLanding(t)
	a.lacks = 3
	said, _, err := a.check(1)
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if got := a.gate.commands(); got != "reached src/review.ts" {
		t.Errorf("expected the reached tests alone, got %q", got)
	}
	if strings.Contains(said, "epic-landing") {
		t.Errorf("expected no word of an epic landing, got:\n%s", said)
	}
}

func TestACheckOfAnEpicLandingIsRefusedWhileItLacksStepsOfTheEpicBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		lacks    int
		noBranch bool
		part     int
		want     []string
	}{
		"two steps, whole":  {lacks: 2, want: []string{"origin/epic/mw-x has 2 commits", "mw/mw-x.1 lacks", "merge origin/epic/mw-x"}},
		"two steps, a part": {lacks: 2, part: 1, want: []string{"origin/epic/mw-x has 2 commits", "merge origin/epic/mw-x"}},
		"one step":          {lacks: 1, want: []string{"origin/epic/mw-x has 1 commit that"}},
		"no branch, whole":  {noBranch: true, want: []string{"there is no epic/mw-x"}},
		"no branch, a part": {noBranch: true, part: 2, want: []string{"there is no epic/mw-x"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEpicLanding(t, domain.EpicLandingLabel)
			a.lacks, a.noBranch = tc.lacks, tc.noBranch
			said, _, err := a.check(tc.part)
			if err == nil {
				t.Fatalf("expected the check refused, got:\n%s", said)
			}
			said += err.Error()
			for _, want := range tc.want {
				if !strings.Contains(said, want) {
					t.Errorf("expected %q in:\n%s", want, said)
				}
			}
			if got := a.gate.commands(); got != "" {
				t.Errorf("expected nothing run, got %q", got)
			}
		})
	}
}

// mw-svhwiaj.30: a step pushed to origin's epic branch after the landing story
// was queued was left out of main in silence, the batch counting nothing.

// aLandingThatLacksAStep is aBranchConflictLanding whose origin/epic/mw-e has a
// commit that story lacking's branch at the origin does not.
type aLandingThatLacksAStep struct {
	*aBranchConflictLanding
	lacking string
}

func (l aLandingThatLacksAStep) Ahead(ctx context.Context, rigDir, branch, base string) (int, error) {
	if branch == "origin/epic/mw-e" {
		if base == "origin/mw/"+l.lacking {
			return 1, nil
		}
		return 0, nil
	}
	return l.aBranchConflictLanding.Ahead(ctx, rigDir, branch, base)
}

// anEpicBatch is a batch of n stories queued on main, of which mw-e.2 is
// labelled as given and lacks a step of its epic branch when lacking.
func anEpicBatch(t *testing.T, n int, lacking bool, labels []string, conflicting ...string) aSetAsideBatch {
	t.Helper()
	a := aBatchOf(t, n, conflicting...)
	// Before the queueing: SetLabels replaces the labels, the run state's too.
	if len(labels) > 0 {
		mustDo(t, a.tracker.SetLabels("mw-e.2", labels...))
	}
	aQueuedInTheTracker(t, a)
	for i, s := range a.report.Queue {
		detail, err := a.tracker.ShowStory(context.Background(), s.ID)
		mustDo(t, err)
		path, err := detail.Path()
		mustDo(t, err)
		a.report.Queue[i] = application.MergedStory(s.ID, "", detail, path)
	}
	landing := aLandingThatLacksAStep{aBranchConflictLanding: a.landing}
	if lacking {
		landing.lacking = "mw-e.2"
	}
	a.land.Next.Landing, a.land.Next.Worktrees = landing, &fakeWorktrees{}
	return a
}

func TestABatchSetsAsideAnEpicLandingThatLacksAStep(t *testing.T) {
	a := anEpicBatch(t, 3, true, []string{domain.EpicLandingLabel})
	a.run(t)

	r := a.report
	if !r.Landed || r.Held != "" {
		t.Fatalf("expected the rest of the batch landed, got landed %v, held %q", r.Landed, r.Held)
	}
	if got := strings.Join(landedIDs(r), ","); got != "mw-e.1,mw-e.3" {
		t.Errorf("expected mw-e.1 and mw-e.3 landed, got %s", got)
	}
	for _, branch := range a.landing.merged {
		if branch == "origin/mw/mw-e.2" {
			t.Errorf("expected the branch that lacks a step never merged, merged %v", a.landing.merged)
		}
	}
	if len(r.SetAside) != 1 || r.SetAside[0].ID != "mw-e.2" {
		t.Fatalf("expected mw-e.2 set aside, got %+v", r.SetAside)
	}
	const why = "origin/epic/mw-e has 1 commit that origin/mw/mw-e.2 lacks"
	if !strings.Contains(r.SetAside[0].Why, why) || r.SetAside[0].ConflictSetAsides != 1 {
		t.Errorf("expected it set aside once with the refusal's words, got %d, %q", r.SetAside[0].ConflictSetAsides, r.SetAside[0].Why)
	}
	if comments := a.tracker.Comments("mw-e.2"); len(comments) != 1 || !strings.Contains(comments[0], why) {
		t.Errorf("expected a note on mw-e.2 saying why, got %q", comments)
	}
}

func TestABatchMergesAStoryThatHasItsEpicOrNoLabel(t *testing.T) {
	for name, a := range map[string]aSetAsideBatch{
		"labelled, lacking nothing": anEpicBatch(t, 3, false, []string{domain.EpicLandingLabel}),
		"no label, lacking a step":  anEpicBatch(t, 3, true, nil),
	} {
		a.run(t)
		if got := strings.Join(landedIDs(a.report), ","); !a.report.Landed || got != "mw-e.1,mw-e.2,mw-e.3" {
			t.Errorf("%s: expected all three landed, got %s (held %q)", name, got, a.report.Held)
		}
	}
}

// The fixer of a batch of which nothing merged is not given the story to merge:
// its branch still lacks the step.
func TestABatchsFixerIsNotGivenTheEpicLandingThatLacksAStep(t *testing.T) {
	a := anEpicBatch(t, 2, true, []string{domain.EpicLandingLabel}, "mw-e.1")
	a.run(t)

	if a.report.Fixer == nil || !a.report.Fixer.Started {
		t.Fatalf("expected the fixer started for the conflict, got %+v (held %q)", a.report.Fixer, a.report.Held)
	}
	said := ""
	for name, content := range a.land.Next.Vault.(*fakeVault).written {
		if strings.HasPrefix(name, "batch-millwright-595/") {
			said += content
		}
	}
	if !strings.Contains(said, "origin/mw/mw-e.1") || strings.Contains(said, "mw-e.2") {
		t.Errorf("expected the fixer told of mw-e.1 and not of mw-e.2, got:\n%s", said)
	}
	if _, mail := a.land.FixerReads(a.report); strings.Contains(mail, "it was to merge: mw-e.1, mw-e.2") {
		t.Errorf("expected the story not named as one the fixer was to merge, got:\n%s", mail)
	}
}
