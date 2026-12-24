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
