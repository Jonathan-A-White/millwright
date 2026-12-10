package apartproc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
)

// mw-gq6.1917: the follower asks the home's landing to hand its batch on with a
// file beside the landing's state, and a landing that did so exits
// BatchHandedOnExit, which Wait tells as ErrHandedOn, not as a failure.

func TestAnAskToHandOnIsReadUntilDropped(t *testing.T) {
	ctx := context.Background()
	h := apartproc.HandOns{Dir: t.TempDir()}
	if h.Asked(ctx, "lampas") {
		t.Fatal("expected no ask before one is made")
	}
	if err := h.Ask(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	if !h.Asked(ctx, "lampas") || h.Asked(ctx, "millwright") {
		t.Fatal("expected lampas asked and millwright not")
	}
	if err := h.Drop(ctx, "lampas"); err != nil {
		t.Fatal(err)
	}
	if h.Asked(ctx, "lampas") {
		t.Fatal("expected the ask gone once dropped")
	}
	if err := h.Drop(ctx, "lampas"); err != nil {
		t.Fatalf("expected a drop of no ask to be no error, got %v", err)
	}
}

func TestALandingThatHandedItsBatchOnIsToldAsHandedOn(t *testing.T) {
	dir := t.TempDir()
	l := &apartproc.Landings{Dir: dir, Program: standIn(t, "0.1", application.BatchHandedOnExit), Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(context.Background(), "lampas"); !errors.Is(err, application.ErrHandedOn) {
		t.Fatalf("expected the landing told as handed on, got %v", err)
	}
	// The ask beside the landing's state is not a landing of its own.
	if err := (apartproc.HandOns{Dir: dir}).Ask(context.Background(), "lampas"); err != nil {
		t.Fatal(err)
	}
	if pending, err := l.Pending(context.Background()); err != nil || len(pending) != 0 {
		t.Fatalf("expected nothing pending, got %v, %v", pending, err)
	}
}

func TestALandingThatFailedIsNotHandedOn(t *testing.T) {
	l := &apartproc.Landings{Dir: t.TempDir(), Program: standIn(t, "0.1", 1), Scope: noScope(t), Poll: 20 * time.Millisecond}
	if err := l.Begin(context.Background(), "lampas", false); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(context.Background(), "lampas"); err == nil || errors.Is(err, application.ErrHandedOn) {
		t.Fatalf("expected a failure, got %v", err)
	}
}
