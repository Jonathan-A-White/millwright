package application_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1957: lampas's Morpheus cache on the desktop lacked 24 files the laptop
// had, the gate there went red, and batch 961 was held as a host gap for two
// hours. Rig data a gate reads that is not in git is brought level from its
// source host before the gate on any other.

var levelRules = domain.EpicRequirements{LevelData: []domain.LevelPair{
	{From: "laptop:/home/jwhite/lampas/data/lxx/morpheus/", To: "~/.lampas-lxx-sources/data/lxx/morpheus/"},
	{From: "laptop:/home/jwhite/lampas/data/raw/", To: "~/.lampas-lxx-sources/data/raw/"},
}}

// aLevelledBatch is a batch of two on host cloud2 whose rig names levelRules.
type aLevelledBatch struct {
	aSetAsideBatch
	level *apptest.FakeLevelRunner
	out   *bytes.Buffer
}

func newALevelledBatch(t *testing.T, host string) *aLevelledBatch {
	t.Helper()
	a := &aLevelledBatch{aSetAsideBatch: aBatchOf(t, 2), level: &apptest.FakeLevelRunner{}, out: &bytes.Buffer{}}
	a.land.Fix = false
	a.land.Next.Host = host
	a.land.Next.Out = a.out
	a.land.Next.Slot = aSlot{}
	a.land.Next.Mailbox = apptest.NewFakeMailbox()
	a.land.Metrics = &apptest.FakeBatchMetrics{}
	a.land.LevelRunner, a.land.LevelHome, a.land.LevelTimeout = a.level, "/home/mw", 50*time.Millisecond
	a.land.Next.Now = func() time.Time { return time.Date(2026, 12, 12, 3, 4, 5, 0, time.UTC) }
	return a
}

func (a *aLevelledBatch) runUnder(rules domain.EpicRequirements) {
	a.land.LandTheBatchUnder(context.Background(), "/rigs/millwright/.landing-595", rules, a.report)
}

func TestABatchOnAnotherHostLevelsEachPairBeforeItsGate(t *testing.T) {
	a := newALevelledBatch(t, "cloud2")
	a.level.Output = "Number of files: 258\nNumber of regular files transferred: 24\nTotal file size: 14,000,000 bytes\n"
	a.runUnder(levelRules)

	want := [][]string{
		{"rsync", "-a", "--stats", "--backup", "--backup-dir=/home/mw/.lampas-lxx-sources/data/lxx/.level-backup-20261212T030405Z",
			"laptop:/home/jwhite/lampas/data/lxx/morpheus/", "/home/mw/.lampas-lxx-sources/data/lxx/morpheus/"},
		{"rsync", "-a", "--stats", "--backup", "--backup-dir=/home/mw/.lampas-lxx-sources/data/.level-backup-20261212T030405Z",
			"laptop:/home/jwhite/lampas/data/raw/", "/home/mw/.lampas-lxx-sources/data/raw/"},
	}
	if got := a.level.Runs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected the two rsyncs\n%q\ngot\n%q", want, got)
	}
	for _, line := range []string{
		"levelled /home/mw/.lampas-lxx-sources/data/lxx/morpheus/ from laptop:/home/jwhite/lampas/data/lxx/morpheus/: 24 files changed",
		"levelled /home/mw/.lampas-lxx-sources/data/raw/ from laptop:/home/jwhite/lampas/data/raw/: 24 files changed",
	} {
		if !strings.Contains(a.out.String(), line+"\n") {
			t.Errorf("expected the line %q, got:\n%s", line, a.out.String())
		}
	}
	if a.checks.runs != 1 || !a.report.Landed {
		t.Errorf("expected the gate run once and the batch landed, got %d runs, landed %v, held %q", a.checks.runs, a.report.Landed, a.report.Held)
	}
}

func TestABatchOnTheSourceHostRunsNoRsync(t *testing.T) {
	a := newALevelledBatch(t, "laptop")
	a.runUnder(levelRules)
	if got := a.level.Runs(); len(got) != 0 {
		t.Fatalf("expected no rsync on the source host, got %q", got)
	}
	for _, from := range []string{"laptop:/home/jwhite/lampas/data/lxx/morpheus/", "laptop:/home/jwhite/lampas/data/raw/"} {
		if want := "level_data: this host is the source of " + from + "\n"; !strings.Contains(a.out.String(), want) {
			t.Errorf("expected the line %q, got:\n%s", want, a.out.String())
		}
	}
	if a.checks.runs != 1 {
		t.Errorf("expected the gate run, got %d runs", a.checks.runs)
	}
}

func TestARigWithoutLevelDataRunsNoRsyncAndSaysNothing(t *testing.T) {
	a := newALevelledBatch(t, "cloud2")
	a.runUnder(domain.EpicRequirements{})
	if got := a.level.Runs(); len(got) != 0 || strings.Contains(a.out.String(), "level") {
		t.Fatalf("expected nothing levelled, got %q and:\n%s", got, a.out.String())
	}
}

func assertHeldOnTheLevelGap(t *testing.T, a *aLevelledBatch, line string) {
	t.Helper()
	r := a.report
	if r.Landed || !strings.Contains(r.Held, "host gap") || !strings.Contains(r.Held, line) {
		t.Fatalf("expected the batch held on a host gap naming %q, got landed %v, held %q", line, r.Landed, r.Held)
	}
	if a.checks.runs != 0 {
		t.Errorf("expected the gate not run, got %d runs", a.checks.runs)
	}
	if r.HostGapBug == "" {
		t.Fatalf("expected the host gap carried by a bug, got none")
	}
	m := r.Metric(time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC))
	if !m.HostGap || m.GapBug != r.HostGapBug || !m.MainRed {
		t.Errorf("expected the batch's line a host gap carried by %s, got %+v", r.HostGapBug, m)
	}
	if _, waits := application.HeldOnHostGap([]application.BatchMetric{m}); !waits {
		t.Errorf("expected the rig to wait on the gap's bug, not main's head")
	}
	var titles []string
	stories, err := a.tracker.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatalf("reading the stories: %v", err)
	}
	for _, d := range stories {
		titles = append(titles, d.Story.Title)
	}
	found := false
	for _, title := range titles {
		found = found || (strings.HasPrefix(title, application.HostGapCarrierPrefix+"cloud2:") && strings.Contains(title, line))
	}
	if !found {
		t.Errorf("expected a bug of cloud2's host gap naming %q among %q", line, titles)
	}
}

func TestAnRsyncThatFailsHoldsTheBatchAsAHostGapNamingItsLastStderrLine(t *testing.T) {
	a := newALevelledBatch(t, "cloud2")
	a.level.Output = "rsync: connection unexpectedly closed (0 bytes received so far) [Receiver]\nrsync error: unexplained error (code 255) at io.c(228)\n"
	a.level.Err = errors.New("exit status 255")
	a.runUnder(levelRules)
	assertHeldOnTheLevelGap(t, a, "rsync error: unexplained error (code 255) at io.c(228)")
	if got := len(a.level.Runs()); got != 1 {
		t.Errorf("expected the pairs after the failed one not run, got %d runs", got)
	}
}

func TestAnRsyncThatTimesOutHoldsTheBatchAsAHostGap(t *testing.T) {
	a := newALevelledBatch(t, "cloud2")
	a.level.Block = true
	a.runUnder(levelRules)
	assertHeldOnTheLevelGap(t, a, "timed out")
}
