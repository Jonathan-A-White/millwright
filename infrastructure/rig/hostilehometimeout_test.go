package rig_test

import (
	"testing"
	"time"
)

func TestTheChildOfTheHostileRunGetsTheParentsTimeLeftLessALittle(t *testing.T) {
	got, bounded := hostileChildTimeout(30*time.Minute, true)
	if !bounded {
		t.Fatal("a parent with 30 minutes left gave its child no bound")
	}
	if got <= 25*time.Minute || got >= 30*time.Minute {
		t.Fatalf("a parent with 30 minutes left gave its child %v, want over 25m and under 30m", got)
	}
}

func TestTheChildOfTheHostileRunHasNoBoundWhenTheParentHasNone(t *testing.T) {
	if got, bounded := hostileChildTimeout(0, false); bounded {
		t.Fatalf("a parent with no deadline gave its child a bound of %v", got)
	}
}

func TestTheChildOfTheHostileRunIsGivenSomeTimeWhenTheParentsIsAlmostSpent(t *testing.T) {
	got, bounded := hostileChildTimeout(2*time.Second, true)
	if !bounded || got <= 0 || got >= 2*time.Second {
		t.Fatalf("a parent with 2s left gave its child %v (bounded %v)", got, bounded)
	}
}

func TestTheChildOfTheHostileRunsFlagNamesNoFixedBound(t *testing.T) {
	if got := hostileChildTimeoutFlag(0, false); got != "-test.timeout=0" {
		t.Fatalf("no deadline gave %q, want -test.timeout=0 (the binary's own 10m default switched off)", got)
	}
	if got := hostileChildTimeoutFlag(30*time.Minute, true); got != "-test.timeout=29m30s" {
		t.Fatalf("30m left gave %q", got)
	}
}
