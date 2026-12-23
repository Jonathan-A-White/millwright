package application

import "testing"

// An epic's id can read as a short commit: the landing's commit is the one after
// the branch's name, not the id in it (mw-svhwiaj.8).
func TestTheLandingCommitOfAStepIsNotReadOutOfItsEpicsID(t *testing.T) {
	reason := Landed{Commit: "0123456789abcdef", FastForward: true}.LandedAs("epic/mw-4f3a2b1") + ", 1 commits"
	if got, want := landingCommit(reason), "0123456789ab"; got != want {
		t.Errorf("landingCommit(%q) = %q, want %q", reason, got, want)
	}
}
