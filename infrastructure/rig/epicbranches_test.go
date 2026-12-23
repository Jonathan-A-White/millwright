package rig_test

import (
	"context"
	"slices"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// The epic branches are those of the origin as it is now: one pushed from elsewhere
// since the last fetch is there, and one deleted since is not.
func TestEpicBranchesAreTheOriginsOwnAsTheyAreNow(t *testing.T) {
	here, other := aRig(t)
	run(t, here, "git", "push", "-q", "origin", "main:refs/heads/epic/mw-gone", "main:refs/heads/mw/mw-x.1")
	run(t, here, "git", "fetch", "-q", "origin")
	run(t, other, "git", "push", "-q", "origin", "main:refs/heads/epic/mw-x", ":refs/heads/epic/mw-gone")

	main, branches, err := rig.New().EpicBranches(context.Background(), here)
	if err != nil || main != "main" || !slices.Equal(branches, []string{"epic/mw-x"}) {
		t.Errorf("got %q %q %v", main, branches, err)
	}
}
