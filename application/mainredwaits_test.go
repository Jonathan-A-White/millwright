package application

import "testing"

// A bug that waits on the held story through another bead is no carrier either
// (mw-gq6.1908).
func TestWaitsOnAnyFollowsTheChain(t *testing.T) {
	waits := map[string][]string{
		"bug":   {"mid"},
		"mid":   {"story"},
		"other": {"elsewhere"},
	}
	if got := waitsOnAny(waits, "bug", []string{"story"}); got != "story" {
		t.Errorf("bug waits on story through mid, got %q", got)
	}
	if got := waitsOnAny(waits, "other", []string{"story"}); got != "" {
		t.Errorf("other waits on nothing held, got %q", got)
	}
}

func TestWaitsOnAnyStopsOnACycleOfOthers(t *testing.T) {
	waits := map[string][]string{"a": {"b"}, "b": {"a"}}
	if got := waitsOnAny(waits, "a", []string{"story"}); got != "" {
		t.Errorf("got %q", got)
	}
}
