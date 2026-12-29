package apartproc_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// standIn writes a program that stands for mw: it sleeps, then exits with code.
func standIn(t *testing.T, delay string, code int) string {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "mw")
	body := "#!/bin/sh\necho \"$@\" >> \"$0.args\"\nsleep " + delay + "\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

// heldStandIn is a standIn that runs until the test releases it by making
// $0.go, a minute at most: so it is still running whatever the host's load
// makes of the test's own steps (mw-gq6.440).
func heldStandIn(t *testing.T) string {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "mw")
	body := "#!/bin/sh\necho \"$@\" >> \"$0.args\"\ni=0\nwhile [ ! -e \"$0.go\" ] && [ $i -lt 3000 ]; do sleep 0.02; i=$((i + 1)); done\nexit 0\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

func TestASuiteOutlivesTheContextItWasBegunUnderAndIsWaitedForAnew(t *testing.T) {
	prog := heldStandIn(t)
	p := &apartproc.Processes{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	if err := p.Begin(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	waited, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if err := p.Wait(waited, "lampas"); err == nil {
		t.Fatal("expected the wait to be cut short by its context")
	}
	cancel() // the follower stopping

	// A follower that comes back begins the suite again: it finds this one.
	if err := p.Begin(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Wait(context.Background(), "lampas"); err != nil {
		t.Fatalf("the adopted suite passed, but Wait said: %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "suite lampas --file"); got != 1 {
		t.Errorf("expected the suite run once, got %d (%q)", got, args)
	}
}

func TestASuiteThatFailedIsToldAsFailed(t *testing.T) {
	p := &apartproc.Processes{Dir: t.TempDir(), Program: standIn(t, "0.1", 1), Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := p.Begin(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(context.Background(), "lampas")
	if err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("expected the failure with its exit status, got %v", err)
	}
}

func TestAFinishedSuiteIsRunAgainByTheNextBegin(t *testing.T) {
	prog := standIn(t, "0.05", 0)
	p := &apartproc.Processes{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	for i := 0; i < 2; i++ {
		if err := p.Begin(context.Background(), "lampas"); err != nil {
			t.Fatal(err)
		}
		if err := p.Wait(context.Background(), "lampas"); err != nil {
			t.Fatal(err)
		}
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "suite lampas --file"); got != 2 {
		t.Errorf("expected two runs, got %d", got)
	}
}

func TestALandingOutlivesTheFollowerStoppingAndNoSecondIsBegunBesideIt(t *testing.T) {
	prog := heldStandIn(t)
	l := &apartproc.Landings{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	if err := l.Begin(ctx, "lampas", false); err != nil {
		t.Fatal(err)
	}
	cancel() // the follower stopping
	if err := l.Wait(ctx, "lampas"); err == nil {
		t.Fatal("expected the stopped follower's wait to end with its context")
	}
	if pending, err := l.Pending(context.Background()); err != nil || len(pending) != 1 || pending[0] != "lampas" {
		t.Fatalf("expected the landing of lampas pending, got %v, %v", pending, err)
	}

	// The follower that comes back, twice over: neither begins another.
	for i := 0; i < 2; i++ {
		if err := l.Begin(context.Background(), "lampas", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(context.Background(), "lampas"); err != nil {
		t.Fatalf("the adopted landing exited 0, but Wait said: %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "land lampas"); got != 1 {
		t.Errorf("expected one landing, got %d (%q)", got, args)
	}
	if pending, _ := l.Pending(context.Background()); len(pending) != 0 {
		t.Errorf("expected nothing pending once told, got %v", pending)
	}
}

func TestALandingThatEndedWhileNoFollowerWaitedIsToldOnceAndNotRunAgain(t *testing.T) {
	prog := standIn(t, "0", 1)
	l := &apartproc.Landings{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	// Nobody waits: the follower stopped. It ends meanwhile.
	for deadline := time.Now().Add(hangguard.Bound); ; time.Sleep(10 * time.Millisecond) {
		if pending, _ := l.Pending(context.Background()); len(pending) == 1 {
			if _, err := os.Stat(filepath.Join(l.Dir, "lampas", "status")); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the landing never ended")
		}
	}
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	err := l.Wait(context.Background(), "lampas")
	if err == nil || !strings.Contains(err.Error(), "mw land lampas failed (exit status 1") {
		t.Fatalf("expected the landing's own failure, got %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "land lampas"); got != 1 {
		t.Errorf("expected the ended landing told, not run again: %d runs", got)
	}
	// Told once: the next Begin is a landing of its own.
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	_ = l.Wait(context.Background(), "lampas")
	args, _ = os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "land lampas"); got != 2 {
		t.Errorf("expected a second landing once the first was told, got %d", got)
	}
}

// TestABeginIsNotToldTheSuiteStartedBeforeItHasSaidItsPid: the pid file is made
// before its number is written (echo > pid opens, then writes), and a Begin that
// returned in that gap left Wait reading an empty pid as a pass that had ended
// without saying how (mw-gq6.516). The scope stand-in holds the gap open until the
// test, which has seen the empty pid, releases it.
func TestABeginIsNotToldTheSuiteStartedBeforeItHasSaidItsPid(t *testing.T) {
	prog := standIn(t, "0", 0)
	dir := t.TempDir()
	p := &apartproc.Processes{Dir: dir, Program: prog, Scope: gapScope(t), Poll: 20 * time.Millisecond}
	pidFile := filepath.Join(dir, "lampas", "pid")
	release := filepath.Join(dir, "lampas", "release")
	released := make(chan struct{})
	go func() {
		defer close(released)
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if _, err := os.Stat(pidFile); err == nil {
				os.WriteFile(release, nil, 0o644)
				return
			}
		}
	}()
	err := p.Begin(context.Background(), "lampas")
	if err == nil {
		err = p.Wait(context.Background(), "lampas")
	}
	<-released
	if err != nil {
		t.Errorf("the suite passed, but Begin and Wait said: %v", err)
	}
	// Let the stand-in end before the temp dirs go.
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "lampas", "status")); err == nil {
			return
		}
	}
	t.Error("the stand-in never ended")
}

// gapScope is a noScope that first makes an empty pid file, as the shell does
// between opening it and writing its number, and holds there until the test makes
// release beside it, a minute at most.
func gapScope(t *testing.T) string {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "systemd-run")
	body := "#!/bin/sh\nwhile [ \"$1\" != sh ]; do shift; done\nd=$5\n: > \"$d/pid\"\ni=0\nwhile [ ! -e \"$d/release\" ] && [ $i -lt 3000 ]; do sleep 0.02; i=$((i + 1)); done\nexec \"$@\"\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

// noScope is a systemd-run that is not one: it runs the rest of its arguments,
// so that a test needs no user manager.
func noScope(t *testing.T) string {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "systemd-run")
	body := "#!/bin/sh\nwhile [ \"$1\" != sh ]; do shift; done\nexec \"$@\"\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

// mw-6ww.119.11.1.2: a held batch's stories are landed again in parts, each
// `mw land <rig> --only <ids>`.
func TestAScopedLandingRunsMwLandWithItsOnlyAndWithoutLists(t *testing.T) {
	prog := standIn(t, "0.05", 0)
	l := &apartproc.Landings{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	scope := application.LandScope{Only: []string{"lp-1", "lp-2"}, Without: []string{"lp-3"}}
	if err := l.BeginScoped(context.Background(), "lampas", scope); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got, want := strings.TrimSpace(string(args)), "land lampas --only lp-1,lp-2 --without lp-3"; got != want {
		t.Errorf("expected mw to be run as %q, got %q", want, got)
	}
}

// mw-gq6.1616: a landing begun on another host runs apart from the follower in
// the state of the rig's landing here, so the follower that comes back finds and
// waits for it, and no second landing of the rig begins beside it.
func TestALandingBegunOnAnotherHostIsPendingAndWaitedForAndNotBegunTwice(t *testing.T) {
	prog := heldStandIn(t) // stands for ssh: it runs until released
	l := &apartproc.Landings{Dir: t.TempDir(), Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := l.BeginOn(context.Background(), "lampas", "cloud14", []string{prog, "mw@10.0.0.14", "bash -lc 'mw land lampas'"}); err != nil {
		t.Fatal(err)
	}
	if got, err := l.Pending(context.Background()); err != nil || len(got) != 1 || got[0] != "lampas" {
		t.Fatalf("expected the landing on cloud14 pending as lampas's, got %v %v", got, err)
	}
	// The follower beginning the rig's landing here finds it, and begins none.
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(context.Background(), "lampas"); err != nil {
		t.Fatalf("expected the landing that passed to be told so, got %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "mw@10.0.0.14 bash -lc"); got != 1 {
		t.Errorf("expected one landing begun, on cloud14, got %d (%q)", got, args)
	}
}

func TestASuiteBegunOnAnotherHostIsTheSuiteAFollowerThatComesBackFindsAndWaitsFor(t *testing.T) {
	prog := heldStandIn(t) // stands for ssh: it runs until released
	p := &apartproc.Processes{Dir: t.TempDir(), Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := p.BeginOn(context.Background(), "lampas", "cloud9", []string{prog, "mw@10.0.0.9", "bash -lc 'mw suite lampas --file'"}); err != nil {
		t.Fatal(err)
	}
	// The follower that comes back begins the rig's suite here: it finds the one on cloud9.
	if err := p.Begin(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Wait(context.Background(), "lampas"); err != nil {
		t.Fatalf("expected the suite that passed to be told so, got %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "mw@10.0.0.9 bash -lc"); got != 1 {
		t.Errorf("expected one suite begun, on cloud9, got %d (%q)", got, args)
	}
}

func TestATimingRunOnAnotherHostThatFailsIsToldInItsOwnWords(t *testing.T) {
	prog := standIn(t, "0", 1)
	p := &apartproc.Processes{Dir: t.TempDir(), Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond, Label: "the timing run of "}
	if err := p.BeginOn(context.Background(), "lampas", "cloud9", []string{prog, "mw@10.0.0.9", "bash -lc 'mw timing lampas'"}); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(context.Background(), "lampas")
	if err == nil || !strings.Contains(err.Error(), "the timing run of lampas failed (exit status 1") {
		t.Fatalf("expected the timing run's failure in its own words, got %v", err)
	}
}

// leftOver makes the state of a suite of lampas that ended with status 1 on
// 2026-11-21 and that no follower was told of: pid, status, owed and a log, all
// from the evening before tonight's slot (mw-gq6.1639).
func leftOver(t *testing.T, dir string, began time.Time) {
	t.Helper()
	run := filepath.Join(dir, "lampas")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"pid": "1\n", "status": "1\n", "owed": "", "log": "the old run's failure\n"} {
		path := filepath.Join(run, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, began, began); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAResultOwedFromARunBegunBeforeTonightsSlotIsNotTonightsRun(t *testing.T) {
	dir := t.TempDir()
	slot := time.Now().Add(-time.Hour)
	leftOver(t, dir, slot.Add(-17*time.Hour))
	prog := standIn(t, "0.05", 0)
	p := &apartproc.Processes{Dir: dir, Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	ctx := application.WithRunNotBefore(context.Background(), slot)
	if err := p.Begin(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	if err := p.Wait(ctx, "lampas"); err != nil {
		t.Fatalf("the new run passed, but Wait told the old failure: %v", err)
	}
	args, _ := os.ReadFile(prog + ".args")
	if got := strings.Count(string(args), "suite lampas --file"); got != 1 {
		t.Errorf("expected a fresh run begun, got %d (%q)", got, args)
	}
	old, _ := os.ReadFile(filepath.Join(dir, "lampas", "log.1"))
	if string(old) != "the old run's failure\n" {
		t.Errorf("expected the old log rotated to log.1, got %q", old)
	}
}

func TestAFailureOfARunBegunOnABoxAfterAStaleOwedResultIsTheNewRunsOwn(t *testing.T) {
	dir := t.TempDir()
	slot := time.Now().Add(-time.Hour)
	leftOver(t, dir, slot.Add(-17*time.Hour))
	ssh := standIn(t, "0", 2) // stands for the ssh to cloud19: the run there fails, as the old one (1) did not
	p := &apartproc.Processes{Dir: dir, Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond}
	ctx := application.WithRunNotBefore(context.Background(), slot)
	if err := p.BeginOn(ctx, "lampas", "cloud19", []string{ssh, "mw@10.0.0.19", "mw suite lampas --file"}); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(ctx, "lampas")
	if err == nil || !strings.Contains(err.Error(), "exit status 2") {
		t.Fatalf("expected the new run's failure on cloud19 (exit status 2), got %v", err)
	}
	args, _ := os.ReadFile(ssh + ".args")
	if got := strings.Count(string(args), "mw@10.0.0.19"); got != 1 {
		t.Errorf("expected the run begun on cloud19, got %d (%q)", got, args)
	}
}

func TestAResultOwedFromARunBegunInTonightsSlotIsTheRunAFollowerThatComesBackTells(t *testing.T) {
	dir := t.TempDir()
	slot := time.Now().Add(-time.Hour)
	leftOver(t, dir, slot.Add(10*time.Minute))
	prog := standIn(t, "0", 0)
	p := &apartproc.Processes{Dir: dir, Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	ctx := application.WithRunNotBefore(context.Background(), slot)
	if err := p.Begin(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(ctx, "lampas")
	if err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("expected the owed failure of tonight's run told, got %v", err)
	}
	if args, _ := os.ReadFile(prog + ".args"); len(args) != 0 {
		t.Errorf("expected no second run begun, got %q", args)
	}
}

// mw-d3n4ym0: a landing on another host whose ssh exits 255 is a lost host
// (application.ErrHostLost); one that exits 1 is an ordinary failure.
func TestALandingOnAnotherHostWhoseSshExits255IsALostHost(t *testing.T) {
	for _, c := range []struct {
		code int
		lost bool
	}{{255, true}, {1, false}} {
		prog := filepath.Join(t.TempDir(), "ssh")
		body := "#!/bin/sh\nexit " + strconv.Itoa(c.code) + "\n"
		if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		l := &apartproc.Landings{Dir: t.TempDir(), Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond}
		if err := l.BeginOn(context.Background(), "lampas", "cloud14", []string{prog, "mw@10.0.0.14", "bash -lc 'mw land lampas'"}); err != nil {
			t.Fatal(err)
		}
		err := l.WaitOn(context.Background(), "lampas")
		if err == nil {
			t.Fatalf("exit %d: expected a failure", c.code)
		}
		if got := errors.Is(err, application.ErrHostLost); got != c.lost {
			t.Errorf("exit %d: ErrHostLost = %v, want %v (%v)", c.code, got, c.lost, err)
		}
	}
}

// mw-2c5x09g: a nightly run on another host whose ssh exits 255 is a lost host
// (application.ErrHostLost); one that exits 1 is an ordinary failure.
func TestANightlyRunOnAnotherHostWhoseSshExits255IsALostHost(t *testing.T) {
	for _, c := range []struct {
		code int
		lost bool
	}{{255, true}, {1, false}} {
		prog := filepath.Join(t.TempDir(), "ssh")
		body := "#!/bin/sh\nexit " + strconv.Itoa(c.code) + "\n"
		if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		p := &apartproc.Processes{Dir: t.TempDir(), Program: "unused", Scope: noScope(t), Poll: 20 * time.Millisecond}
		if err := p.BeginOn(context.Background(), "lampas", "cloud9", []string{prog, "mw@10.0.0.9", "bash -lc 'mw suite lampas --file'"}); err != nil {
			t.Fatal(err)
		}
		err := p.WaitOn(context.Background(), "lampas")
		if err == nil {
			t.Fatalf("exit %d: expected a failure", c.code)
		}
		if got := errors.Is(err, application.ErrHostLost); got != c.lost {
			t.Errorf("exit %d: ErrHostLost = %v, want %v (%v)", c.code, got, c.lost, err)
		}
	}
}

// Two begins of one name at once start one pass: the follower's own begin and
// another's, or a landing's begin and a second one's, both read the pass as not
// owed before either has made it (mw-gq6.2022).
func TestTwoBeginsOfOnePassStartOne(t *testing.T) {
	for round := 0; round < 5; round++ {
		prog := heldStandIn(t)
		p := &apartproc.Processes{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
		const begins = 6
		start := make(chan struct{})
		errs := make(chan error, begins)
		for i := 0; i < begins; i++ {
			go func() {
				<-start
				errs <- p.Begin(context.Background(), "lampas")
			}()
		}
		close(start)
		for i := 0; i < begins; i++ {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(prog+".go", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := p.Wait(context.Background(), "lampas"); err != nil {
			t.Fatalf("the pass passed, but Wait said: %v", err)
		}
		args, _ := os.ReadFile(prog + ".args")
		if got := strings.Count(string(args), "suite lampas --file"); got != 1 {
			t.Fatalf("round %d: expected the pass run once, got %d (%q)", round, got, args)
		}
	}
}

// mw-gq6.2028: a suite that exited application.SuiteNotRunExit gave up waiting
// for the gate lock and ran no test: it is told as not run, with the holder its
// log names, and not as a failure of its main.
func TestASuiteThatGaveUpWaitingForTheGateLockIsToldAsNotRunAndNotAsFailedOnItsMain(t *testing.T) {
	prog := filepath.Join(t.TempDir(), "mw")
	body := "#!/bin/sh\necho \"wait    still waiting for laptop's gate lock, held by batch 1013 of lampas (waited 3h so far)\"\n" +
		"echo \"Error: the suite of lampas did not start: laptop's gate lock could not be taken after 3h, it is held by batch 1013 of lampas, and nothing was run: still held after 3h\" >&2\n" +
		"exit " + strconv.Itoa(application.SuiteNotRunExit) + "\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &apartproc.Processes{Dir: t.TempDir(), Program: prog, Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := p.Begin(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(context.Background(), "lampas")
	if err == nil {
		t.Fatal("expected the wait to end with an error")
	}
	if strings.Contains(err.Error(), "failed on its main") {
		t.Errorf("a suite that ran no test is told as failed on its main: %v", err)
	}
	for _, want := range []string{"did not run", "no test failed", "batch 1013 of lampas"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in %v", want, err)
		}
	}
	if !errors.Is(err, application.ErrSuiteNotRun) {
		t.Errorf("expected ErrSuiteNotRun, got %v", err)
	}
}

func TestASuiteThatRanRedIsStillToldAsFailedOnItsMain(t *testing.T) {
	p := &apartproc.Processes{Dir: t.TempDir(), Program: standIn(t, "0.1", 1), Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := p.Begin(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	err := p.Wait(context.Background(), "lampas")
	if err == nil || !strings.Contains(err.Error(), "failed on its main") || errors.Is(err, application.ErrSuiteNotRun) {
		t.Fatalf("expected a failure on its main, got %v", err)
	}
}

// A follower that comes back asks which rig's run is there to take up, and takes
// it up before it begins another (mw-gq6.2416).
func TestASuiteRunningOrOwedIsUnderWayUntilToldAndAStaleOneIsNot(t *testing.T) {
	ctx := context.Background()
	p := &apartproc.Processes{Dir: t.TempDir(), Program: standIn(t, "0.3", 0), Scope: noScope(t), Poll: 20 * time.Millisecond}
	if p.UnderWay(ctx, "lampas") {
		t.Fatal("a suite never begun is under way")
	}
	if err := p.Begin(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	later := application.WithRunNotBefore(ctx, time.Now().Add(time.Hour))
	if !p.UnderWay(later, "lampas") {
		t.Fatal("a running suite is not under way, however long ago it began")
	}
	if err := p.Wait(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	if p.UnderWay(ctx, "lampas") {
		t.Error("a suite whose end was told is still under way")
	}
}
