package application

import (
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// A title makes a demo only where "Demo" or "DEMO" is a whole word: then a
// space, a colon or the end. "Demote ..." is work, and a landing closes it.
func TestIsDemoNeedsTheWordDemo(t *testing.T) {
	cases := []struct {
		title  string
		labels []string
		want   bool
	}{
		{title: "Demo", want: true},
		{title: "DEMO", want: true},
		{title: "Demo the page", want: true},
		{title: "DEMO catch it first", want: true},
		{title: "Demo: the card shows", want: true},
		{title: "  DEMO: the card shows ", want: true},
		{title: "Demote the oldest boot facts"},
		{title: "DEMOTED facts are printed twice"},
		{title: "Demonstrate the new card"},
		{title: "Demos are not listed"},
		{title: "Demo-mode switch"},
		{title: "Demote the oldest boot facts", labels: []string{LabelDemo}, want: true},
	}
	for _, c := range cases {
		bead := StoryDetail{Story: domain.Story{Title: c.title}, Labels: c.labels}
		if got := isDemo(bead); got != c.want {
			t.Errorf("isDemo(%q, labels %v) = %v, want %v", c.title, c.labels, got, c.want)
		}
	}
}
