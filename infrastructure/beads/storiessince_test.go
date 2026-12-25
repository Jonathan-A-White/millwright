package beads_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// mw-gq6.2220: a step of a poured molecule is typed task, with no label and no
// metadata, so only its id and its parent tell it. It is no story: its title
// repeats its story's words, and a finding met it as the bead that fixed a fault.
func TestStoriesSinceLeavesOutTheStepsOfAPouredMolecule(t *testing.T) {
	const listing = `[
 {"id":"t-1","title":"Epic","status":"open","issue_type":"epic","priority":1,"comment_count":0},
 {"id":"t-1.1","title":"A story","status":"open","issue_type":"task","parent":"t-1","comment_count":0},
 {"id":"t-1.2","title":"A landed story","status":"closed","issue_type":"task","parent":"t-1","comment_count":0},
 {"id":"t-mol-abc","title":"Understand t-1.1: A story","status":"closed","issue_type":"task","parent":"t-mol-root","comment_count":0}
]`
	program, _ := standInSnapshotProgram(t, listing, bdTable)

	stories, err := beads.New(t.TempDir(), beads.WithProgram(program)).StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range stories {
		got = append(got, d.Story.ID)
	}
	slices.Sort(got)
	if want := []string{"t-1.1", "t-1.2"}; !slices.Equal(got, want) {
		t.Fatalf("expected the story and the closed story and not the step, got %q", got)
	}
}
