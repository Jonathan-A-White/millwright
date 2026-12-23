package domain_test

import (
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// An epic branch is one named epic/<epic id>, and nothing else is.
func TestAnEpicBranchIsOneNamedEpicSlashAnEpicsID(t *testing.T) {
	for branch, want := range map[string]bool{
		"epic/mw-x":         true,
		"epic/mw-fi2wq9i":   true,
		"epic/mw-6ww.175":   true,
		"main":              false,
		"":                  false,
		"epic":              false,
		"epic/":             false,
		"epic/redesign":     false,
		"epic/mw-x/part":    false,
		"epic/mw-x two":     false,
		"mw/mw-x.1":         false,
		"origin/epic/mw-x":  false,
		"feature/epic/mw-x": false,
	} {
		if got := domain.IsEpicBranch(branch); got != want {
			t.Errorf("IsEpicBranch(%q) = %v, want %v", branch, got, want)
		}
	}
}
