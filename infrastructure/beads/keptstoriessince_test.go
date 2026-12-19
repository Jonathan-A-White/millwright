package beads_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// mw-gq6.2054: mw doctor's closed-epic-open-children read every bead with every
// text by `bd list --all`, though the run holds a kept connection: a Gateway with
// no run cache went to bd without trying the connection. A listing read with no
// run cache goes over the kept connection first, and starts a bd only when that
// connection fails, as a snapshot's listing does.
func TestAListingWithNoRunCacheIsReadOverTheKeptConnectionAndStartsNoBd(t *testing.T) {
	s := &keptServer{}
	program, asked := standInSnapshotProgram(t, bdListing, bdTable)
	g := beads.New(t.TempDir(), beads.WithProgram(program), beads.WithHeadDB(s.open(t)))

	stories, err := g.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(stories) == 0 {
		t.Fatal("expected the story the server held")
	}
	if got := bdsStarted(t, asked); got != 0 {
		t.Fatalf("expected no bd started while the connection answers, got %d", got)
	}
}

func TestAListingWithNoRunCacheStartsABdWhenTheKeptConnectionFails(t *testing.T) {
	s := &keptServer{}
	s.fail.Store(true)
	program, asked := standInSnapshotProgram(t, bdListing, bdTable)
	var said strings.Builder
	g := beads.New(t.TempDir(), beads.WithProgram(program), beads.WithHeadDB(s.open(t)), beads.WithKeptSaid(&said))

	stories, err := g.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatalf("a failing connection must not fail the listing: %v", err)
	}
	if len(stories) == 0 {
		t.Fatal("expected the story bd listed")
	}
	if got := bdsStarted(t, asked); got != 1 {
		t.Fatalf("expected the one bd list when the connection fails, got %d", got)
	}
	if !strings.Contains(said.String(), "bd") {
		t.Errorf("expected the log to say bd reads instead, got %q", said.String())
	}
}
