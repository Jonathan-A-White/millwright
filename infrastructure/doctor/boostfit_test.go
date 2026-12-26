package doctor_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

const boostFitHome = "laptop 2026-09-29T00:10:00Z mw@laptop"

// fitAnswer is what a host's `mw host fit --json` prints, or how ssh ends.
type fitAnswer struct {
	gaps []application.HostFitItem
	exit int
	out  string
	err  error
	// commit is the mw commit the report names, "" for abc1234; noCommit makes
	// it name none.
	commit   string
	noCommit bool
}

type boostFitRig struct {
	t       *testing.T
	store   *doctor.Store
	now     time.Time
	answers map[string]fitAnswer
	mu      sync.Mutex
	asked   []string
	cloud   []string
	retired []string
	notes   []string
}

func newBoostFitRig(t *testing.T) *boostFitRig {
	return &boostFitRig{t: t, store: doctor.New(t.TempDir()), now: time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC),
		answers: map[string]fitAnswer{"desktop": {}}}
}

func (r *boostFitRig) check(host string) *doctor.BoostFit {
	reach := map[string]string{"desktop": "ssh desktop", "laptop": "ssh laptop"}
	for _, name := range append(append([]string{}, r.retired...), r.cloud...) {
		reach[name] = "ssh " + name
	}
	check := doctor.NewBoostFit(&apptest.FakeHomeFile{Text: boostFitHome}, host, reach, r.store)
	check.Retired = r.retired
	check.Cloud = func(context.Context) ([]string, error) { return r.cloud, nil }
	check.Now = func() time.Time { return r.now }
	check.Note = func(_ context.Context, text string) error { r.notes = append(r.notes, text); return nil }
	check.Ask = func(_ context.Context, argv []string) ([]byte, int, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		host := argv[1]
		r.asked = append(r.asked, host+": "+argv[len(argv)-1])
		a, ok := r.answers[host]
		if !ok {
			r.t.Errorf("asked %s, which is not to be asked", host)
		}
		if a.err != nil {
			return nil, 0, a.err
		}
		if a.out != "" || a.exit != 0 {
			return []byte(a.out), a.exit, nil
		}
		commit := a.commit
		if commit == "" && !a.noCommit {
			commit = "abc1234"
		}
		report := application.HostFitReport{Commit: commit, Items: []application.HostFitItem{{Name: "mw-commit", OK: true, Detail: "fine"}}}
		report.Items = append(report.Items, a.gaps...)
		out, _ := json.Marshal(report)
		return out, 0, nil
	}
	return check
}

func (r *boostFitRig) probe(host string) (application.Verdict, string) {
	return r.check(host).Probe(context.Background())
}

func TestBoostFitAFitHostIsOkAndIsAskedOverSsh(t *testing.T) {
	r := newBoostFitRig(t)
	verdict, reason := r.probe("laptop")
	if verdict != application.DoctorOK || reason != "" {
		t.Fatalf("a fit Boost: %v %q", verdict, reason)
	}
	want := "desktop: bash -lc 'mw host fit --json'"
	if len(r.asked) != 1 || r.asked[0] != want {
		t.Fatalf("asked %v, want [%s]", r.asked, want)
	}
}

func TestBoostFitNamesADisabledDoctorTimerWithItsCure(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{
		{Name: "unit mw-doctor", Detail: "mw-doctor.timer is not enabled; last run 10 days ago", Cure: application.HostFitCureUnits},
	}}
	verdict, reason := r.probe("laptop")
	if verdict != application.DoctorFaulty {
		t.Fatalf("verdict %v, reason %q", verdict, reason)
	}
	for _, want := range []string{"desktop is not fit, 1 gaps", "mw-doctor.timer is not enabled", "(cure: sh scripts/install-units.sh --boost --enable"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
}

func TestBoostFitNamesThreeZeroByteTrackedFiles(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{
		Name: "zero-byte-files", Detail: "3 tracked files are empty on disk: the rig checkout: 3 (a.go, b.go, c.go)",
		Cure: "git -C /home/jwhite/millwright checkout -- a.go b.go c.go",
	}}}
	verdict, reason := r.probe("laptop")
	if verdict != application.DoctorFaulty {
		t.Fatalf("verdict %v, reason %q", verdict, reason)
	}
	for _, want := range []string{"3 tracked files are empty", "a.go, b.go, c.go", "(cure: git -C /home/jwhite/millwright checkout -- a.go b.go c.go)"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
}

func TestBoostFitOneLinePerHostAndNothingForAHostThatIsFit(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: application.HostFitCureTrim}}}
	r.answers["spare"] = fitAnswer{gaps: []application.HostFitItem{{Name: "beads-env", Detail: "missing", Cure: application.HostFitCureBeadsEnv}}}
	r.answers["fine"] = fitAnswer{}
	check := doctor.NewBoostFit(&apptest.FakeHomeFile{Text: boostFitHome}, "laptop",
		map[string]string{"desktop": "ssh desktop", "spare": "ssh spare", "fine": "ssh fine"}, r.store)
	check.Now = func() time.Time { return r.now }
	check.Ask = r.check("laptop").Ask
	_, reason := check.Probe(context.Background())
	lines := strings.Split(reason, " | ")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "desktop is not fit") || !strings.HasPrefix(lines[1], "spare is not fit") {
		t.Fatalf("one line a host that is not fit, in name order; got %q", reason)
	}
}

func TestBoostFitIsSilentForAHostThatDoesNotAnswer(t *testing.T) {
	for name, answer := range map[string]fitAnswer{
		"ssh failed to connect":       {exit: 255, out: "ssh: connect to host desktop port 22: Connection timed out"},
		"ssh could not even be run":   {err: errors.New("fork/exec ssh: no such file")},
		"the answer is boost-reach's": {exit: 255},
	} {
		t.Run(name, func(t *testing.T) {
			r := newBoostFitRig(t)
			r.answers["desktop"] = answer
			verdict, reason := r.probe("laptop")
			if verdict != application.DoctorOK || reason != "" {
				t.Fatalf("a host that does not answer: %v %q", verdict, reason)
			}
		})
	}
}

func TestBoostFitAHostWhoseMwHasNoHostFitIsAGapWithTheUpdateCure(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{exit: 1, out: "Error: unknown command \"host fit\" for \"mw\"\nRun 'mw --help'"}
	verdict, reason := r.probe("laptop")
	if verdict != application.DoctorFaulty {
		t.Fatalf("verdict %v, reason %q", verdict, reason)
	}
	for _, want := range []string{"desktop:", "did not run there (exit 1", "unknown command", "git pull --ff-only"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
	if strings.Contains(reason, "Run 'mw --help'") {
		t.Errorf("only the first line of the error is said: %s", reason)
	}
}

func TestBoostFitRunsMwThroughALoginShellSoMwIsOnItsPath(t *testing.T) {
	r := newBoostFitRig(t)
	r.probe("laptop")
	if len(r.asked) != 1 || !strings.Contains(r.asked[0], "bash -lc 'mw host fit --json'") {
		t.Fatalf("the command is not run through a login shell: %v", r.asked)
	}
}

func TestBoostFitExit127IsMwNotOnThePathOverSshNotMwBehindMain(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{exit: 127, out: "bash: mw: command not found"}
	verdict, reason := r.probe("laptop")
	if verdict != application.DoctorFaulty {
		t.Fatalf("verdict %v, reason %q", verdict, reason)
	}
	if !strings.Contains(reason, "mw not found on PATH over ssh") {
		t.Errorf("reason lacks the gap: %s", reason)
	}
	for _, not := range []string{"git pull", "make build", "behind"} {
		if strings.Contains(reason, not) {
			t.Errorf("reason names %q, a cure for an old mw: %s", not, reason)
		}
	}
}

func TestBoostFitAsksAtMostOnceAnHourAndSaysAgainWhatItFound(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: "c"}}}
	_, first := r.probe("laptop")
	r.now = r.now.Add(59 * time.Minute)
	r.answers["desktop"] = fitAnswer{}
	verdict, again := r.probe("laptop")
	if len(r.asked) != 1 {
		t.Fatalf("asked %d times inside the hour: %v", len(r.asked), r.asked)
	}
	if verdict != application.DoctorFaulty || again != first {
		t.Fatalf("inside the hour it says again %q, got %v %q", first, verdict, again)
	}
	r.now = r.now.Add(2 * time.Minute)
	verdict, reason := r.probe("laptop")
	if len(r.asked) != 2 || verdict != application.DoctorOK || reason != "" {
		t.Fatalf("after the hour it asks again and finds it fit: %v %v %q", r.asked, verdict, reason)
	}
}

func TestBoostFitOnABoostItselfIsOkAskedByTheHome(t *testing.T) {
	r := newBoostFitRig(t)
	verdict, reason := r.probe("desktop")
	if verdict != application.DoctorOK || reason != "asked by the home" {
		t.Fatalf("on a Boost: %v %q", verdict, reason)
	}
	if len(r.asked) != 0 {
		t.Fatalf("a Boost asked %v", r.asked)
	}
}

func TestBoostFitWhereThereIsNoBoostIsOk(t *testing.T) {
	r := newBoostFitRig(t)
	lone := doctor.NewBoostFit(&apptest.FakeHomeFile{Text: boostFitHome}, "laptop", map[string]string{"laptop": "ssh laptop"}, r.store)
	if verdict, reason := lone.Probe(context.Background()); verdict != application.DoctorOK || !strings.Contains(reason, "no Boost") {
		t.Fatalf("a home with no Boost: %v %q", verdict, reason)
	}
	none := doctor.NewBoostFit(&apptest.FakeHomeFile{Text: boostFitHome}, "laptop", nil, r.store)
	if verdict, _ := none.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("no [hands_hosts] at all: %v", verdict)
	}
}

func TestBoostFitAsksNeitherARetiredHostNorACloudBox(t *testing.T) {
	r := newBoostFitRig(t)
	r.retired = []string{"old"}
	r.cloud = []string{"box-1"}
	r.answers["old"] = fitAnswer{gaps: []application.HostFitItem{{Name: "x", Detail: "y", Cure: "z"}}}
	r.answers["box-1"] = r.answers["old"]
	verdict, _ := r.probe("laptop")
	if verdict != application.DoctorOK {
		t.Fatalf("verdict %v", verdict)
	}
	if len(r.asked) != 1 || !strings.HasPrefix(r.asked[0], "desktop") {
		t.Fatalf("asked %v, want only the desktop", r.asked)
	}
}

func TestBoostFitCureIsOneNoteNamingTheGapsAndLeavesTheFault(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: "his hands"}}}
	check := r.check("laptop")
	if verdict, _ := check.Probe(context.Background()); verdict != application.DoctorFaulty {
		t.Fatal("not faulty")
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.notes) != 1 || !strings.Contains(r.notes[0], "desktop is not fit") {
		t.Fatalf("notes: %v", r.notes)
	}
	if !check.CureLeavesFault() {
		t.Fatal("the note changes nothing on the Boost")
	}
}

func TestBoostFitADryRunAsksAndSavesNothingSoItsHourIsLeftAlone(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: "c"}}}
	doc := application.Doctor{Checks: application.DoctorChecks{r.check("laptop")}, State: r.store, Log: r.store,
		Host: "laptop", Now: func() time.Time { return r.now }}
	for i := 0; i < 2; i++ {
		if _, err := doc.Run(context.Background(), doctor.BoostFitName, true); err != nil {
			t.Fatal(err)
		}
		kept, err := r.store.Load(context.Background(), doctor.BoostFitSeenStateName)
		if err != nil {
			t.Fatal(err)
		}
		if !kept.FirstFaulty.IsZero() || len(kept.SeenPaths) != 0 {
			t.Fatalf("dry run %d saved the hourly state: %+v", i+1, kept)
		}
	}
	if len(r.asked) != 2 {
		t.Errorf("with nothing kept, each dry run asks afresh: asked %v", r.asked)
	}
}

func TestBoostFitADryRunInsideTheHourLeavesTheKeptClockAlone(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: "c"}}}
	r.probe("laptop")
	before, err := r.store.Load(context.Background(), doctor.BoostFitSeenStateName)
	if err != nil || before.FirstFaulty.IsZero() {
		t.Fatalf("a real run keeps its clock: %+v %v", before, err)
	}
	r.now = r.now.Add(61 * time.Minute)
	doc := application.Doctor{Checks: application.DoctorChecks{r.check("laptop")}, State: r.store, Log: r.store,
		Host: "laptop", Now: func() time.Time { return r.now }}
	if _, err := doc.Run(context.Background(), doctor.BoostFitName, true); err != nil {
		t.Fatal(err)
	}
	after, _ := r.store.Load(context.Background(), doctor.BoostFitSeenStateName)
	if !after.FirstFaulty.Equal(before.FirstFaulty) {
		t.Errorf("a dry run moved the kept clock from %v to %v", before.FirstFaulty, after.FirstFaulty)
	}
}

// mw-2htewb6: the ssh that asks a Boost whether it is fit carries the keepalive.
func TestBoostFitSSHCarriesTheKeepalive(t *testing.T) {
	r := newBoostFitRig(t)
	check := r.check("laptop")
	var argv []string
	check.Ask = func(_ context.Context, a []string) ([]byte, int, error) { argv = a; return nil, 255, nil }
	check.Probe(context.Background())
	line := " " + strings.Join(argv, " ") + " "
	for _, want := range []string{" -o ServerAliveInterval=15 ", " -o ServerAliveCountMax=3 ", " -o ConnectTimeout=10 "} {
		if !strings.Contains(line, want) {
			t.Errorf("argv %q lacks %q", argv, want)
		}
	}
}

// behindAt is a host whose mw, at commit, is behind origin/main, with whatever
// other gaps it has.
func behindAt(commit string, more ...application.HostFitItem) fitAnswer {
	gap := application.HostFitItem{Name: "mw-commit", Detail: "mw " + commit + " is behind origin/main by 3", Cure: application.HostFitCureUpdate}
	return fitAnswer{commit: commit, gaps: append([]application.HostFitItem{gap}, more...)}
}

// hourly is one reading an hour after the last, run as the doctor runs it: the
// probe, and the cure when it is faulty.
func (r *boostFitRig) hourly(answer fitAnswer) (application.Verdict, string) {
	r.now = r.now.Add(time.Hour + time.Minute)
	r.answers["desktop"] = answer
	check := r.check("laptop")
	verdict, reason := check.Probe(context.Background())
	if verdict == application.DoctorFaulty {
		if err := check.Cure(context.Background()); err != nil {
			r.t.Fatal(err)
		}
	}
	return verdict, reason
}

func (r *boostFitRig) wantOK(answer fitAnswer) {
	r.t.Helper()
	if verdict, reason := r.hourly(answer); verdict != application.DoctorOK || reason != "" {
		r.t.Fatalf("want ok with no reason, got %v %q", verdict, reason)
	}
}

func (r *boostFitRig) wantBehindNamed(answer fitAnswer) {
	r.t.Helper()
	verdict, reason := r.hourly(answer)
	if verdict != application.DoctorFaulty {
		r.t.Fatalf("want faulty, got %v %q", verdict, reason)
	}
	for _, want := range []string{"desktop is not fit, 1 gaps", "mw-commit: mw " + answer.commit + " is behind origin/main by 3", "(cure: " + application.HostFitCureUpdate + ")"} {
		if !strings.Contains(reason, want) {
			r.t.Errorf("reason lacks %q: %s", want, reason)
		}
	}
}

// mw-gq6.2206: the reading fell inside yoga's own after-landing run, and by the
// next one yoga had installed the new mw.
func TestBoostFitAnMwThatIsUpdatingItselfIsNeverNamed(t *testing.T) {
	r := newBoostFitRig(t)
	r.wantOK(behindAt("aaa1111"))
	r.wantOK(fitAnswer{commit: "bbb2222"})
	if len(r.notes) != 0 {
		t.Fatalf("a note was written: %v", r.notes)
	}
}

func TestBoostFitAnMwBehindAtTheSameCommitTwiceIsNamedTheSecondTime(t *testing.T) {
	r := newBoostFitRig(t)
	r.wantOK(behindAt("aaa1111"))
	r.wantBehindNamed(behindAt("aaa1111"))
	r.wantBehindNamed(behindAt("aaa1111"))
}

func TestBoostFitAnMwBehindAtAnotherCommitIsHeldAgain(t *testing.T) {
	r := newBoostFitRig(t)
	r.wantOK(behindAt("aaa1111"))
	r.wantOK(behindAt("bbb2222"))
	r.wantBehindNamed(behindAt("bbb2222"))
}

func TestBoostFitNamesAnotherGapAtOnceAndHoldsTheMwCommitOne(t *testing.T) {
	r := newBoostFitRig(t)
	verdict, reason := r.hourly(behindAt("aaa1111", application.HostFitItem{Name: "unit mw-doctor", Detail: "mw-doctor.timer is not enabled", Cure: application.HostFitCureUnits}))
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "desktop is not fit, 1 gaps") || !strings.Contains(reason, "mw-doctor.timer is not enabled") {
		t.Fatalf("the disabled timer is named at once: %v %q", verdict, reason)
	}
	if strings.Contains(reason, "mw-commit") {
		t.Errorf("mw-commit is named on the first reading: %s", reason)
	}
}

func TestBoostFitAnMwCommitGapWithNoCommitToCompareIsNamedAtOnce(t *testing.T) {
	r := newBoostFitRig(t)
	gap := application.HostFitItem{Name: "mw-commit", Detail: "cannot read: no commit", Cure: application.HostFitCureUpdate}
	verdict, reason := r.hourly(fitAnswer{noCommit: true, gaps: []application.HostFitItem{gap}})
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "mw-commit: cannot read: no commit") {
		t.Fatalf("want it named at once: %v %q", verdict, reason)
	}
}

// noAnswers are the ways an ask gets no answer: ssh could not connect, ssh
// could not be run, and the ask was cut by its own time limit.
var noAnswers = map[string]fitAnswer{
	"ssh exit 255": {exit: 255, out: "ssh: connect to host desktop port 22: Connection timed out"},
	"a run error":  {err: errors.New("fork/exec ssh: no such file")},
	"cut, exit -1": {exit: -1},
}

func TestBoostFitAMissedReadingNeitherNamesAHeldMwNorForgetsIt(t *testing.T) {
	for name, silent := range noAnswers {
		t.Run(name, func(t *testing.T) {
			r := newBoostFitRig(t)
			r.wantOK(behindAt("aaa1111"))
			r.wantOK(silent)
			r.wantBehindNamed(behindAt("aaa1111"))
		})
	}
}

func TestBoostFitADryRunSavesNeitherTheClockNorTheHeldReading(t *testing.T) {
	r := newBoostFitRig(t)
	r.answers["desktop"] = behindAt("aaa1111")
	doc := application.Doctor{Checks: application.DoctorChecks{r.check("laptop")}, State: r.store, Log: r.store,
		Host: "laptop", Now: func() time.Time { return r.now }}
	for i := 0; i < 2; i++ {
		if _, err := doc.Run(context.Background(), doctor.BoostFitName, true); err != nil {
			t.Fatal(err)
		}
	}
	kept, err := r.store.Load(context.Background(), doctor.BoostFitSeenStateName)
	if err != nil || !kept.FirstFaulty.IsZero() || len(kept.SeenPaths) != 0 {
		t.Fatalf("a dry run saved state: %+v %v", kept, err)
	}
	r.wantOK(behindAt("aaa1111"))
}

// mw-gq6.2206 part B: an ask that got no answer read as fit, so a standing
// fault started its damper over and woke a Millhand again.
func TestBoostFitAHostThatStopsAnsweringKeepsItsLine(t *testing.T) {
	gap := application.HostFitItem{Name: "windows-state", Detail: "last written 04:40:10Z", Cure: "his hands"}
	for name, silent := range noAnswers {
		t.Run(name, func(t *testing.T) {
			r := newBoostFitRig(t)
			_, first := r.hourly(fitAnswer{gaps: []application.HostFitItem{gap}})
			for i := 0; i < 2; i++ {
				if verdict, reason := r.hourly(silent); verdict != application.DoctorFaulty || reason != first {
					t.Fatalf("silent reading %d: want faulty %q, got %v %q", i+1, first, verdict, reason)
				}
			}
			r.wantOK(fitAnswer{})
		})
	}
}

func TestBoostFitAHostNeverFaultyThatDoesNotAnswerIsOk(t *testing.T) {
	for name, silent := range noAnswers {
		t.Run(name, func(t *testing.T) {
			r := newBoostFitRig(t)
			r.wantOK(silent)
			r.wantOK(silent)
		})
	}
}

func TestBoostFitARetiredHostLosesItsKeptLine(t *testing.T) {
	r := newBoostFitRig(t)
	reach := map[string]string{"desktop": "ssh desktop", "spare": "ssh spare"}
	r.answers["spare"] = fitAnswer{}
	probe := func(retired ...string) (application.Verdict, string) {
		check := r.check("laptop")
		check.Reach, check.Retired = reach, retired
		return check.Probe(context.Background())
	}
	r.answers["desktop"] = fitAnswer{gaps: []application.HostFitItem{{Name: "fstrim", Detail: "never run", Cure: "c"}}}
	if verdict, reason := probe(); verdict != application.DoctorFaulty {
		t.Fatalf("not faulty: %v %q", verdict, reason)
	}
	// Inside the hour, and after it.
	for _, wait := range []time.Duration{time.Minute, time.Hour} {
		r.now = r.now.Add(wait)
		if verdict, reason := probe("desktop"); verdict != application.DoctorOK || reason != "" {
			t.Fatalf("a retired host is still named: %v %q", verdict, reason)
		}
	}
	// Back again but silent, it has no line to bring with it.
	r.now = r.now.Add(2 * time.Hour)
	r.answers["desktop"] = fitAnswer{exit: 255}
	if verdict, reason := probe(); verdict != application.DoctorOK || reason != "" {
		t.Fatalf("the line it lost came back: %v %q", verdict, reason)
	}
}

func TestBoostFitWithNoHostLeftToAskForgetsWhatItKept(t *testing.T) {
	r := newBoostFitRig(t)
	r.hourly(behindAt("aaa1111", application.HostFitItem{Name: "fstrim", Detail: "never run", Cure: "c"}))
	lone := r.check("laptop")
	lone.Retired = []string{"desktop"}
	if verdict, reason := lone.Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("with no Boost to ask: %v %q", verdict, reason)
	}
	kept, err := r.store.Load(context.Background(), doctor.BoostFitSeenStateName)
	if err != nil || len(kept.SeenPaths) != 0 {
		t.Fatalf("still kept: %+v %v", kept, err)
	}
}
