package doctor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// bsVault makes a temp dir standing in for a vault, with a .beads directory
// holding one file of exactly size bytes. Nothing here reads a real vault.
func bsVault(t *testing.T, size int) string {
	t.Helper()
	dir := t.TempDir()
	beads := filepath.Join(dir, ".beads")
	if err := os.MkdirAll(beads, 0o755); err != nil {
		t.Fatalf("making %s: %v", beads, err)
	}
	if err := os.WriteFile(filepath.Join(beads, "data"), make([]byte, size), 0o644); err != nil {
		t.Fatalf("writing the .beads fixture: %v", err)
	}
	return dir
}

func TestBeadsSizeProbeIsOKUnderBudget(t *testing.T) {
	dir := bsVault(t, 50)
	check := &doctor.BeadsSize{Dir: dir, Budget: 100}

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %s (%s)", verdict, reason)
	}
}

func TestBeadsSizeProbeIsFaultyPastBudgetNamingBytesAndBudget(t *testing.T) {
	dir := bsVault(t, 200)
	check := &doctor.BeadsSize{Dir: dir, Budget: 100}

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s (%s)", verdict, reason)
	}
	if !strings.Contains(reason, "200") || !strings.Contains(reason, "100") {
		t.Fatalf("expected the reason to name the bytes and the budget, got %q", reason)
	}

	err := check.Cure(context.Background())
	if err == nil {
		t.Fatal("expected curing to fail: there is no cure")
	}
	if !strings.Contains(err.Error(), "repacks itself") {
		t.Fatalf("expected the cure's error to name the repack that already runs on the next sync, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "GC") {
		t.Fatalf("expected the cure's error to name the tracker's own GC, got %q", err.Error())
	}
	if way := check.WayBack(); !strings.Contains(way, "none") {
		t.Fatalf("expected the way back to say none, got %q", way)
	}
}

func TestBeadsSizeProbeIsCannotTellWhenBeadsIsAbsent(t *testing.T) {
	dir := t.TempDir()
	check := &doctor.BeadsSize{Dir: dir, Budget: 100}

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell, got %s (%s)", verdict, reason)
	}
	if !strings.Contains(reason, ".beads") {
		t.Fatalf("expected the reason to name .beads, got %q", reason)
	}
}

func TestBeadsSizeProbeIsCannotTellWhenTheVaultIsAbsent(t *testing.T) {
	check := &doctor.BeadsSize{Dir: filepath.Join(t.TempDir(), "no-such-vault"), Budget: 100}

	verdict, _ := check.Probe(context.Background())
	if verdict != application.DoctorCannotTell {
		t.Fatalf("expected cannot-tell, got %s", verdict)
	}
}

func TestBeadsSizeProbeReadsTheDefaultBudgetWhenNoneIsSet(t *testing.T) {
	dir := bsVault(t, 50)
	check := doctor.NewBeadsSize(dir)

	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok well under the real budget, got %s (%s)", verdict, reason)
	}
}

func TestDefaultBeadsBudgetIsOneAndAHalfGigabytes(t *testing.T) {
	if application.DefaultBeadsBudgetBytes != 1_500_000_000 {
		t.Fatalf("expected the default beads budget to be 1.5 GB, got %d", application.DefaultBeadsBudgetBytes)
	}
}

func TestBeadsSizeDamperIsZeroWaitCapOne(t *testing.T) {
	check := doctor.NewBeadsSize("")
	wait, capPerEpisode := check.Damper()
	if wait != doctor.BeadsSizeDamperWait || capPerEpisode != doctor.BeadsSizeDamperCap {
		t.Fatalf("expected %s/%d, got %s/%d", doctor.BeadsSizeDamperWait, doctor.BeadsSizeDamperCap, wait, capPerEpisode)
	}
}

func TestBeadsSizeCureSaysItFoundNoCache(t *testing.T) {
	t.Parallel()
	check := &doctor.BeadsSize{Dir: bsVault(t, 200), Budget: 100}
	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no git-remote-cache found") {
		t.Fatalf("expected the cure to say no cache was found, got %v", err)
	}
}

func TestBeadsSizeCureSaysWhatCachesItFoundUnderEitherLayout(t *testing.T) {
	t.Parallel()
	for _, store := range []string{"dolt", "embeddeddolt"} {
		dir := bsVault(t, 10)
		repo := filepath.Join(dir, ".beads", store, "sf", ".dolt", "git-remote-cache", "h", "repo.git")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "pack"), make([]byte, 300), 0o644); err != nil {
			t.Fatal(err)
		}
		err := (&doctor.BeadsSize{Dir: dir, Budget: 100}).Cure(context.Background())
		if err == nil || !strings.Contains(err.Error(), "found 1 git-remote-cache clone(s) holding 300 bytes") {
			t.Fatalf("%s: expected the cure to name the cache it found, got %v", store, err)
		}
	}
}

// bsSparseVault is bsVault for sizes too large to write out: the .beads file
// is truncated to size, which reads as that many bytes without using the disk.
func bsSparseVault(t *testing.T, size int64) string {
	t.Helper()
	dir := bsVault(t, 0)
	if err := os.Truncate(filepath.Join(dir, ".beads", "data"), size); err != nil {
		t.Fatalf("sizing the .beads fixture: %v", err)
	}
	return dir
}

// bsConfigured points HOME at a config.toml holding text and returns the
// check over dir with the budget the config says, the way mw doctor builds it.
func bsConfigured(t *testing.T, text, dir string) *doctor.BeadsSize {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(config.BeadsBudgetEnv, "")
	if text != "" {
		path := filepath.Join(home, config.File)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("making the config dir: %v", err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatalf("writing the config file: %v", err)
		}
	}
	budget, err := config.BeadsBudgetBytes()
	if err != nil {
		t.Fatalf("reading the beads budget: %v", err)
	}
	return &doctor.BeadsSize{Dir: dir, Budget: budget}
}

func TestBeadsSizeHoldsToTheBudgetTheConfigSays(t *testing.T) {
	text := "beads_budget_bytes = 3000000000\n"

	verdict, reason := bsConfigured(t, text, bsSparseVault(t, 2_000_000_000)).Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok at 2 GB under a 3 GB budget, got %v: %s", verdict, reason)
	}

	verdict, reason = bsConfigured(t, text, bsSparseVault(t, 3_100_000_000)).Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "3000000000") {
		t.Fatalf("expected faulty at 3.1 GB naming the 3000000000 budget, got %v: %s", verdict, reason)
	}
}

func TestBeadsSizeKeepsOneAndAHalfGigabytesWhenTheConfigSaysNothing(t *testing.T) {
	verdict, reason := bsConfigured(t, "", bsSparseVault(t, 1_400_000_000)).Probe(context.Background())
	if verdict != application.DoctorOK {
		t.Fatalf("expected ok at 1.4 GB under the default budget, got %v: %s", verdict, reason)
	}

	verdict, _ = bsConfigured(t, "", bsSparseVault(t, 1_600_000_000)).Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty at 1.6 GB past the default budget, got %v", verdict)
	}
}

// The home's beads sat damped past the budget for days saying "way back: none:
// no cure runs" (mw-gq6.615), though there is a cure: on a copy of the home's
// store the collection's squash of the history took it from 4.85 GB to 0.85 GB,
// where a full Dolt GC freed nothing. On the home the check names that cure,
// and whether the config has it on.
func TestBeadsSizeOnTheHomeNamesTheSquashAsTheCure(t *testing.T) {
	t.Parallel()
	dir := bsVault(t, 200)

	held := &doctor.BeadsSize{Dir: dir, Budget: 100, Home: true}
	wayBack := held.WayBack()
	for _, want := range []string{"squash of the beads history", "sync.beads_squash", "mw-gq6.504"} {
		if !strings.Contains(wayBack, want) {
			t.Fatalf("expected the home's way back to name the squash held off (%q), got %q", want, wayBack)
		}
	}
	if strings.Contains(wayBack, "no cure runs") {
		t.Fatalf("expected the home's way back not to say no cure runs, got %q", wayBack)
	}
	if err := held.Cure(context.Background()); err == nil || !strings.Contains(err.Error(), "sync.beads_squash") {
		t.Fatalf("expected the cure's word to name the squash, got %v", err)
	}

	on := (&doctor.BeadsSize{Dir: dir, Budget: 100, Home: true, Squash: true}).WayBack()
	if !strings.Contains(on, "sync.beads_squash is on") || !strings.Contains(on, "cannot be undone") {
		t.Fatalf("expected the home's way back to say the squash is on and cannot be undone, got %q", on)
	}
}

// A host whose beads are another's has no squash of its own to run: its
// .beads is cleared by hand, as before.
func TestBeadsSizeAwayFromTheHomeStillSaysNoCureRuns(t *testing.T) {
	t.Parallel()
	check := &doctor.BeadsSize{Dir: bsVault(t, 200), Budget: 100, Squash: true}
	if wayBack := check.WayBack(); !strings.Contains(wayBack, "no cure runs") || strings.Contains(wayBack, "squash") {
		t.Fatalf("expected a host away from the home to say no cure runs, got %q", wayBack)
	}
}

// bsFake stands in for the tracker's side of the beads-size cure: a sizer that
// reads one number, a collector that shrinks it (or fails) and records when it
// ran, and the clock they share. It is the daily collection's own record
// (host.<host>.last_gc) that makes a second cure inside the interval a no-op.
type bsFake struct {
	now      time.Time
	size     int64
	last     time.Time // zero: never collected
	shrinkTo int64
	failWith error
	calls    int
}

func (f *bsFake) check() *doctor.BeadsSize {
	return &doctor.BeadsSize{
		Dir:    "/no/such/vault",
		Budget: 5_000,
		Now:    func() time.Time { return f.now },
		Sizer:  func(context.Context) (int64, error) { return f.size, nil },
		LastCollected: func(context.Context) (time.Time, error) {
			return f.last, nil
		},
		Collect: func(context.Context) error {
			f.calls++
			if f.failWith != nil {
				return f.failWith
			}
			f.size = f.shrinkTo
			f.last = f.now
			return nil
		},
	}
}

func TestBeadsSizeOverBudgetWithAStaleCollectionRunsItAsTheCure(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 5_034, shrinkTo: 3_230}
	f.last = f.now.Add(-9*time.Hour - 32*time.Minute)
	check := f.check()

	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("expected the cure to bring .beads under budget, got %v", err)
	}
	if f.calls != 1 {
		t.Fatalf("expected the collection to run once, ran %d times", f.calls)
	}
	way := check.WayBack()
	for _, want := range []string{"5034", "3230", "2026-11-17T10:00:00Z"} {
		if !strings.Contains(way, want) {
			t.Fatalf("expected the way back to name the size before and after and when the collection ran (%q), got %q", want, way)
		}
	}
}

func TestBeadsSizeNeverCollectedCountsAsStale(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 1_000}
	if err := f.check().Cure(context.Background()); err != nil || f.calls != 1 {
		t.Fatalf("expected one collection and no error, got %d calls, %v", f.calls, err)
	}
}

func TestBeadsSizeStillOverAfterTheCollectionIsTheFaultSaidWithBothSizes(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 8_500}
	f.last = f.now.Add(-7 * time.Hour)

	err := f.check().Cure(context.Background())
	if err == nil {
		t.Fatal("expected the cure to fail while .beads is still over budget")
	}
	for _, want := range []string{"9000", "8500", "5000", "2026-11-17T10:00:00Z"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected the failure to name %q, got %q", want, err.Error())
		}
	}
}

func TestBeadsSizeOverBudgetWithAFreshCollectionRunsNoCure(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 1_000}
	f.last = f.now.Add(-2 * time.Hour)

	err := f.check().Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no cure") {
		t.Fatalf("expected the no-cure word while the last collection is fresh, got %v", err)
	}
	if f.calls != 0 {
		t.Fatalf("expected no collection inside the interval, ran %d", f.calls)
	}
	if !strings.Contains(err.Error(), "2026-11-17T08:00:00Z") {
		t.Fatalf("expected the word to name when the last collection ran, got %q", err.Error())
	}
}

func TestBeadsSizeCollectorErrorIsTheCureFailingWithThatError(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, failWith: errors.New("command denied to user 'beads'")}

	err := f.check().Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "command denied to user 'beads'") {
		t.Fatalf("expected the collector's own error, got %v", err)
	}
	if !strings.Contains(err.Error(), "9000") {
		t.Fatalf("expected the size before to be named, got %q", err.Error())
	}
}

func TestBeadsSizeRunsNoSecondCureInsideTheInterval(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 8_000}
	check := f.check()

	if err := check.Cure(context.Background()); err == nil {
		t.Fatal("expected the first cure to leave .beads over budget")
	}
	f.now = f.now.Add(5*time.Hour + 59*time.Minute)
	if err := check.Cure(context.Background()); err == nil || !strings.Contains(err.Error(), "no cure") {
		t.Fatalf("expected no second cure inside the interval, got %v", err)
	}
	if f.calls != 1 {
		t.Fatalf("expected one collection inside the interval, ran %d", f.calls)
	}
	f.now = f.now.Add(2 * time.Minute)
	_ = check.Cure(context.Background())
	if f.calls != 2 {
		t.Fatalf("expected the collection to run again once the interval passed, ran %d", f.calls)
	}
}

func TestBeadsSizeCollectEveryIsTheIntervalWhenSet(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 1_000}
	f.last = f.now.Add(-2 * time.Hour)
	check := f.check()
	check.CollectEvery = time.Hour
	if err := check.Cure(context.Background()); err != nil || f.calls != 1 {
		t.Fatalf("expected a collection past the hour, got %d calls, %v", f.calls, err)
	}
}

func TestBeadsSizeProbeReadsTheSizerWhenOneIsGiven(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Now(), size: 9_000}
	verdict, reason := f.check().Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "9000") {
		t.Fatalf("expected faulty at 9000 bytes, got %v: %s", verdict, reason)
	}
}

// The collection of a 5 GB store can outrun the run mw doctor gives a cure (it
// is cut at doctorRunBudget+doctorStepBudget from the run's start, and the unit
// is stopped soon after): a cure that waited for it would be killed partway, and
// last_gc would never be recorded (mw-gq6.1448). With Apart set the cure begins
// the collection as a process of its own and leaves.

func TestBeadsSizeCureWithApartBeginsTheCollectionAndDoesNotWaitForIt(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000, shrinkTo: 1_000}
	f.last = f.now.Add(-9 * time.Hour)
	check := f.check()
	begun := 0
	check.Apart = func(context.Context) error { begun++; return nil }

	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "began apart") {
		t.Fatalf("expected the cure to say the collection began apart, got %v", err)
	}
	if !strings.Contains(err.Error(), "9000") || !strings.Contains(err.Error(), "2026-11-17T10:00:00Z") {
		t.Fatalf("expected the size and the time to be named, got %q", err.Error())
	}
	if begun != 1 || f.calls != 0 {
		t.Fatalf("expected one collection begun apart and none run inside the cure, got %d begun, %d run", begun, f.calls)
	}
}

func TestBeadsSizeCureWithApartRunsNoneInsideTheInterval(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000}
	f.last = f.now.Add(-time.Hour)
	check := f.check()
	check.Apart = func(context.Context) error { t.Fatal("began a collection inside the interval"); return nil }
	if err := check.Cure(context.Background()); err == nil || !strings.Contains(err.Error(), "no cure") {
		t.Fatalf("expected the no-cure word, got %v", err)
	}
}

func TestBeadsSizeCureWithApartSaysWhenTheCollectionCannotBegin(t *testing.T) {
	t.Parallel()
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000}
	check := f.check()
	check.Apart = func(context.Context) error { return errors.New("no systemd") }
	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no systemd") || strings.Contains(err.Error(), "began apart") {
		t.Fatalf("expected the failure to begin, in its own words, got %v", err)
	}
}

// A collection slower than the step budget, begun by the real starter, is not
// stopped by the cure's context ending: it completes and writes what the daily
// job writes on finish (here a file standing for host.<host>.last_gc).
func TestACollectionSlowerThanTheStepBudgetCompletesAndRecordsLastGC(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lastGC := filepath.Join(dir, "last_gc")
	f := &bsFake{now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), size: 9_000}
	check := f.check()
	// The fake GC runs until the test lets it go (a file it waits for), so it is
	// still running when the cure has come back, however long the host takes.
	let := filepath.Join(dir, "let_go")
	check.Apart = doctor.ApartProcess{
		Self:    "/bin/sh",
		Args:    []string{"-c", "while [ ! -e " + let + " ]; do sleep 0.05; done; date > " + lastGC},
		NoScope: true,
	}.Start

	step, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	err := endsBeforeTheHangGuard(t, "the cure of a collection that is still running", func() error { return check.Cure(step) })
	cancel() // the run's end: the step is cut here
	if err == nil || !strings.Contains(err.Error(), "began apart") {
		t.Fatalf("expected the collection to have begun apart, got %v", err)
	}
	if _, err := os.Stat(lastGC); err == nil {
		t.Fatal("the fake collection should still be running")
	}
	if err := os.WriteFile(let, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(hangGuard)
	for {
		if _, err := os.Stat(lastGC); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the collection never finished: last_gc was not recorded")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A user manager that does not answer (systemctl hung) does not hold the
// beginning of the collection: ApartProcess asks it under a deadline of its own
// and goes on without a scope (mw-gq6.1646).
func TestApartProcessIsNotHeldByASystemctlThatHangs(t *testing.T) {
	bin := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatalf("writing the fake %s: %v", name, err)
		}
	}
	write("systemd-run", "exit 0")
	write("systemctl", "exec sleep 600") // longer than the hang guard
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := endsBeforeTheHangGuard(t, "beginning, with a systemctl that sleeps 600s,", func() error {
		return doctor.ApartProcess{Self: "/bin/true"}.Start(context.Background())
	})
	if err != nil {
		t.Fatalf("expected the process to begin without a scope, got %v", err)
	}
}
