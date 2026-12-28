package application_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// flatGiveWay is a host that gave way for up to most of any span asked of it,
// and counts the times it was asked.
type flatGiveWay struct {
	most  time.Duration
	asked atomic.Int32
}

func (g *flatGiveWay) GaveWayBetween(_ context.Context, from, to time.Time) time.Duration {
	g.asked.Add(1)
	return max(0, min(g.most, to.Sub(from)))
}

// mw-gq6.2338: a detached part stopped while its host gave way wrote nothing
// because it could not, and is not hung.
func TestADetachedPartStoppedWhileItsHostGaveWayIsNotKilledAsHung(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	way := &flatGiveWay{most: 24 * time.Hour}
	// The call's clock is an hour on from the part's files, so the silence is past
	// the ceiling at the first look, however slow the host.
	later := func() time.Time { return time.Now().Add(time.Hour) }
	d.tune = func(k *application.Check) { k.PartHungAfter, k.GaveWay, k.CallNow = 100*time.Millisecond, way, later }
	defer func() { _ = d.starter.Kill(0) }()

	err := d.check(2 * time.Second)

	if way.asked.Load() == 0 {
		t.Fatalf("expected the silence to pass the ceiling and the give-way record to be asked, got %v", err)
	}
	if err == nil || strings.Contains(err.Error(), "hung") || !strings.Contains(err.Error(), "still running") {
		t.Errorf("expected the part to be said still running, got %v", err)
	}
	if n := d.starter.killedCount(); n != 0 {
		t.Errorf("expected the process not to be killed, it was killed %d time(s)", n)
	}
}

func TestADetachedPartSilentForAWholeCeilingBeyondItsSpanIsKilledAsHung(t *testing.T) {
	d := aDetachedPartRig(t, true)
	aSilentProcess(d)
	way := &flatGiveWay{most: 200 * time.Millisecond}
	d.tune = func(k *application.Check) { k.PartHungAfter, k.GaveWay = 100*time.Millisecond, way }
	began := time.Now()

	err := d.check(30 * time.Second)

	if err == nil || !strings.Contains(err.Error(), "hung") {
		t.Fatalf("expected the part to be told as hung, got %v", err)
	}
	if took := time.Since(began); took < 300*time.Millisecond {
		t.Errorf("expected the part to be let go for the ceiling and the span, it took %s", took)
	}
	if n := d.starter.killedCount(); n != 1 {
		t.Errorf("expected the process to be killed once, it was killed %d time(s)", n)
	}
}
