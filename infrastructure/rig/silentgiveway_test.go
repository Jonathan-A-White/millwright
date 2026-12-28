package rig_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// mw-gq6.2338: a run stopped while its host gave way for longer than the ceiling
// wrote nothing because it could not, and is not hung.
func TestAGateStoppedWhileItsHostGaveWayIsNotEndedAsSilent(t *testing.T) {
	t.Parallel()
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()
	// The host gives way half a second in and still does, so only that half second
	// of the command's five seconds of silence is its own.
	way := aGiveWay{from: time.Now().Add(500 * time.Millisecond), to: time.Now().Add(time.Hour)}
	line := `echo before-the-host-gave-way; sleep 5; echo after-it-went-on`
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling), rig.WithGaveWay(way))

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil || !checked.Passed || !strings.Contains(checked.Output, "after-it-went-on") {
		t.Fatalf("expected the command to pass, got %v %+v", err, checked)
	}
	if strings.Contains(checked.Output, "written nothing for") {
		t.Errorf("expected no word of silence, got:\n%s", checked.Output)
	}
}

func TestACommandSilentPastTheCeilingWithNoSpanIsStillEnded(t *testing.T) {
	t.Parallel()
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()
	// A record with a span that ended before the command began.
	way := aGiveWay{from: time.Now().Add(-time.Hour), to: time.Now().Add(-time.Minute)}
	line, child, pidfile := aHungLine(t)
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling), rig.WithGaveWay(way))

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil || ctx.Err() != nil {
		t.Fatalf("expected a red run ended at its ceiling, got %v (guard: %v)", err, ctx.Err())
	}
	if checked.Passed || checked.NotRun || !strings.Contains(checked.Output, "written nothing for") {
		t.Fatalf("expected a run ended for its silence, got %+v", checked)
	}
	// A host too loaded to start sh in time has no child to have ended.
	if printedBy(pidfile) {
		assertEnded(t, []int{child()})
	}
}

var saidSilence = regexp.MustCompile(`written nothing for (\S+), past the ceiling`)

func TestACommandSilentForAWholeCeilingBeyondItsSpanIsEnded(t *testing.T) {
	t.Parallel()
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()
	const span = 2 * time.Second
	began := time.Now()
	way := aGiveWay{from: began, to: began.Add(span)}
	line, child, pidfile := aHungLine(t)
	checks := rig.NewChecks(rig.WithCommand(line), rig.WithSilenceCeiling(aSilenceCeiling), rig.WithGaveWay(way))

	checked, err := checks.Run(ctx, "millwright", t.TempDir())
	took := time.Since(began)

	if err != nil || ctx.Err() != nil {
		t.Fatalf("expected a red run ended at its ceiling, got %v (guard: %v)", err, ctx.Err())
	}
	if checked.Passed || checked.NotRun {
		t.Errorf("expected a run that was made and did not pass, got %+v", checked)
	}
	if took < aSilenceCeiling+span {
		t.Errorf("expected the command to be let run for the ceiling and the span, it took %s", took)
	}
	found := saidSilence.FindStringSubmatch(checked.Output)
	if found == nil {
		t.Fatalf("expected the output to say the silence, got:\n%s", checked.Output)
	}
	// The silence is said to the second, without the span.
	said, err := time.ParseDuration(found[1])
	if err != nil {
		t.Fatalf("a silence that is none: %q", found[1])
	}
	if said > took-time.Second {
		t.Errorf("expected the said silence to leave out the %s span, said %s of a run of %s", span, said, took)
	}
	if printedBy(pidfile) {
		assertEnded(t, []int{child()})
	}
}

// mw-gq6.2338: an npm ci's bound does not count what the host gave way either.
func TestAnNpmCiStoppedWhileItsHostGaveWayIsNotEndedAtItsBound(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	// A stand-in npm that runs for longer than the bound and then ends.
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\nsleep 5\necho installed\n"), 0o755); err != nil {
		t.Fatalf("writing the stand-in npm: %v", err)
	}
	way := aGiveWay{from: time.Now().Add(500 * time.Millisecond), to: time.Now().Add(time.Hour)}
	checks := rig.NewChecks(rig.WithCommand("PATH="+bin+":$PATH && npm ci"), rig.WithInstallBound(anInstallBound), rig.WithGaveWay(way))
	ctx, cancel := hangguard.Context(context.Background())
	defer cancel()

	checked, err := checks.Run(ctx, "millwright", t.TempDir())

	if err != nil || !checked.Passed || !strings.Contains(checked.Output, "installed") {
		t.Fatalf("expected the install to be let end, got %v %+v", err, checked)
	}
	if strings.Contains(checked.Output, "was still running") {
		t.Errorf("expected no step ended, got:\n%s", checked.Output)
	}
}
