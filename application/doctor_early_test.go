package application_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-gq6.2054: mw doctor spent its 3 minute run budget on a 90 s sample of the
// clock and a 41 s walk of /tmp, one after the other, and its last checks and
// the dampers line said "took over 180s: the run's budget is spent" in 216 of
// 288 runs of a day. A check whose probe mostly waits begins at the start of the
// run beside the others and is read when the table reaches it.

// scaledClock is a clock that runs scale times faster than the real one, so a
// probe that "waits 90 s" waits 90 s / scale of real time and the doctor's
// budgets, read off Now, are the real ones.
type scaledClock struct {
	start time.Time
	scale int64
}

func newScaledClock(scale int64) *scaledClock { return &scaledClock{start: time.Now(), scale: scale} }

func (c *scaledClock) Now() time.Time {
	return doctorNow.Add(time.Duration(int64(time.Since(c.start)) * c.scale))
}

// Wait takes d of the scaled clock's time.
func (c *scaledClock) Wait(d time.Duration) { time.Sleep(d / time.Duration(c.scale)) }

// waitingCheck is a check whose probe takes took of the scaled clock.
type waitingCheck struct {
	apptest.FakeDoctorCheck
	clock *scaledClock
	took  time.Duration

	mu       sync.Mutex
	answered time.Time
}

func (w *waitingCheck) Probe(ctx context.Context) (application.Verdict, string) {
	w.clock.Wait(w.took)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.answered = w.clock.Now()
	return application.DoctorOK, ""
}

func (w *waitingCheck) answeredAt() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.answered
}

// answerer is a check that says when its probe answered.
type answerer interface {
	application.DoctorCheck
	answeredAt() time.Time
}

// earlyWaitingCheck is a waitingCheck that asks to begin with the run, as the
// clock sample and the walk of /tmp do.
type earlyWaitingCheck struct {
	waitingCheck
	budget time.Duration
}

func (e *earlyWaitingCheck) NotBesideCureOf() []string { return nil }
func (e *earlyWaitingCheck) ProbeBudget() time.Duration {
	return e.budget
}

func TestASlowProbeBeginsWithTheRunSoNoCheckIsLeftWithTheBudgetSpent(t *testing.T) {
	clock := newScaledClock(200)
	var table []answerer
	quick := func(i int) *waitingCheck {
		return &waitingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "quick-" + string(rune('a'+i))}, clock: clock, took: 3 * time.Second}
	}
	for i := 0; i < 10; i++ {
		table = append(table, quick(i))
	}
	// The walk of /tmp: 45 s, in the middle of the table.
	table = append(table, &earlyWaitingCheck{waitingCheck: waitingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "walk"}, clock: clock, took: 45 * time.Second}})
	for i := 10; i < 20; i++ {
		table = append(table, quick(i))
	}
	// The clock sample: 90 s, last in the table, with its own longer budget.
	table = append(table, &earlyWaitingCheck{waitingCheck: waitingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "sample"}, clock: clock, took: 90 * time.Second}, budget: 2 * time.Minute})

	var checks application.DoctorChecks
	for _, c := range table {
		checks = append(checks, c)
	}
	var out strings.Builder
	d := application.Doctor{
		Checks:      checks,
		State:       apptest.NewFakeDoctorState(),
		Log:         &apptest.FakeDoctorLog{},
		Now:         clock.Now,
		Out:         &out,
		CheckBudget: time.Minute,
		RunBudget:   3 * time.Minute,
		StepBudget:  30 * time.Second,
	}
	report, err := d.Run(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	// The fake clock runs faster than the real timers the doctor cuts a probe by,
	// so a probe that came too late is not cut here: it is found by when it
	// answered, which has to be inside the run's budget, as it has to be on a
	// host where the cut is made.
	for _, c := range table {
		if late := c.answeredAt().Sub(doctorNow); late > d.RunBudget {
			t.Errorf("%s answered %s into the run, past its budget of %s", c.Name(), late.Round(time.Second), d.RunBudget)
		}
	}
	if len(report.Results) != len(table) {
		t.Fatalf("expected %d results, got %d", len(table), len(report.Results))
	}
	for i, result := range report.Results {
		if want := table[i].Name(); result.Check != want {
			t.Errorf("result %d is %s, the table's is %s", i, result.Check, want)
		}
		if result.Verdict != "ok" {
			t.Errorf("%s: %s (%s), want its own answer ok", result.Check, result.Verdict, result.Reason)
		}
		if strings.Contains(result.Reason, "budget is spent") {
			t.Errorf("%s: the run's budget was spent before it", result.Check)
		}
	}
}

// ordered records the order of events of a test that runs several goroutines.
type ordered struct {
	mu     sync.Mutex
	events []string
}

func (o *ordered) add(event string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, event)
}

func (o *ordered) index(event string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i, e := range o.events {
		if e == event {
			return i
		}
	}
	return -1
}

// walkingCheck is an early probe that takes real time and says which checks'
// cures may not run beside it.
type walkingCheck struct {
	apptest.FakeDoctorCheck
	events  *ordered
	took    time.Duration
	exclude []string
	// block, when set, is waited on instead of took.
	block chan struct{}
}

func (w *walkingCheck) NotBesideCureOf() []string { return w.exclude }

func (w *walkingCheck) Probe(ctx context.Context) (application.Verdict, string) {
	w.events.add(w.CheckName + " probe begins")
	if w.block != nil {
		<-w.block
	} else {
		time.Sleep(w.took)
	}
	w.events.add(w.CheckName + " probe ends")
	return application.DoctorOK, ""
}

// fixerCheck is faulty and its cure records when it runs.
type fixerCheck struct {
	apptest.FakeDoctorCheck
	events *ordered
	inCure *atomic.Int32
	most   *atomic.Int32
}

func (f *fixerCheck) Probe(context.Context) (application.Verdict, string) {
	return application.DoctorFaulty, "broken"
}

func (f *fixerCheck) Cure(ctx context.Context) error {
	f.events.add(f.CheckName + " cure begins")
	if n := f.inCure.Add(1); n > f.most.Load() {
		f.most.Store(n)
	}
	time.Sleep(5 * time.Millisecond)
	f.inCure.Add(-1)
	f.events.add(f.CheckName + " cure ends")
	return nil
}

func TestACureWaitsForAnEarlyProbeThatReadsWhatItChangesAndForNoOther(t *testing.T) {
	events := &ordered{}
	var inCure, most atomic.Int32
	free := make(chan struct{})
	walk := &walkingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "walk"}, events: events, took: 80 * time.Millisecond, exclude: []string{"tidy"}}
	// The sample reads nothing a cure changes: it is still under way when both
	// cures run, and ends only once the second has.
	sample := &walkingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "sample"}, events: events, block: free}
	tidy := &fixerCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "tidy", Wait: time.Hour, Cap: 5}, events: events, inCure: &inCure, most: &most}
	other := &fixerCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "other", Wait: time.Hour, Cap: 5}, events: events, inCure: &inCure, most: &most}

	go func() {
		deadline := time.Now().Add(hangguard.Bound)
		for events.index("other cure ends") < 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		close(free)
	}()

	now := doctorNow
	d := aDoctor(apptest.NewFakeDoctorState(), &apptest.FakeDoctorLog{}, &now, tidy, other, walk, sample)
	d.CheckBudget, d.RunBudget, d.StepBudget = time.Minute, 3*time.Minute, 30*time.Second
	if _, err := d.Run(context.Background(), "", false); err != nil {
		var fault *application.DoctorFault
		if !errors.As(err, &fault) {
			t.Fatal(err)
		}
	}

	if walkEnds, tidyBegins := events.index("walk probe ends"), events.index("tidy cure begins"); walkEnds < 0 || tidyBegins < walkEnds {
		t.Errorf("the cure of tidy began beside the probe of walk, which reads what it changes: %v", events.events)
	}
	if sampleEnds, otherEnds := events.index("sample probe ends"), events.index("other cure ends"); otherEnds < 0 || sampleEnds < otherEnds {
		t.Errorf("a cure waited for the sample, which reads nothing it changes: %v", events.events)
	}
	if most.Load() > 1 {
		t.Errorf("two cures ran together: %d", most.Load())
	}
}

func TestAProbeCutAtItsBudgetLeavesEveryOtherCheckItsAnswer(t *testing.T) {
	events := &ordered{}
	var inCure, most atomic.Int32
	hung := make(chan struct{})
	defer close(hung)
	walk := &walkingCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "walk"}, events: events, block: hung, exclude: []string{"tidy"}}
	tidy := &fixerCheck{FakeDoctorCheck: apptest.FakeDoctorCheck{CheckName: "tidy", Wait: time.Hour, Cap: 5}, events: events, inCure: &inCure, most: &most}
	after := &apptest.FakeDoctorCheck{CheckName: "after", Verdict: application.DoctorOK}

	now := doctorNow
	d := aDoctor(apptest.NewFakeDoctorState(), &apptest.FakeDoctorLog{}, &now, tidy, walk, after)
	d.CheckBudget = 50 * time.Millisecond
	d.Load = func() string { return "3.0" }
	report, err := d.Run(context.Background(), "", false)
	if err != nil {
		var fault *application.DoctorFault
		if !errors.As(err, &fault) {
			t.Fatal(err)
		}
	}
	if len(report.Results) != 3 {
		t.Fatalf("expected an answer from each of the three, got %v", report.Results)
	}
	if got := report.Results[1]; got.Check != "walk" || got.Verdict != "cannot-tell" || !strings.HasPrefix(got.Reason, "took over 0.05s") {
		t.Errorf("walk: %+v, want cannot-tell, took over 0.05s", got)
	}
	if got := report.Results[2]; got.Verdict != "ok" {
		t.Errorf("after: %+v, want ok", got)
	}
	if got := report.Results[0]; got.Verdict != "cured" {
		t.Errorf("the cure of tidy did not run after the walk was cut: %+v", got)
	}
}
