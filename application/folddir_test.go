package application_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// dirBugs is bugs of rig lampas with no class label and different title
// screens, their files keys in one directory.
func dirBugs() *groomSource {
	s := &groomSource{}
	s.add(groomSpec{id: "d1", title: "[bug] lampas: Alpha: one", status: "deferred", files: "data/lxx/align/a.go", labels: []string{"bug"}})
	s.add(groomSpec{id: "d2", title: "[bug] lampas: Beta: two", status: "deferred", files: "data/lxx/align/b.go,x.go", labels: []string{"bug"}})
	s.add(groomSpec{id: "d3", title: "[bug] lampas: Gamma: three", status: "open", files: "data/lxx/align/", labels: []string{"bug"}})
	return s
}

func foldKeys(groups []application.FoldGroup) map[string]string {
	keys := map[string]string{}
	for _, g := range groups {
		keys[g.Key] = strings.Join(groupIDs(g), ",")
	}
	return keys
}

func foldAndGroom(t *testing.T, s *groomSource) (fold, groom []application.FoldGroup) {
	t.Helper()
	var out bytes.Buffer
	fr, err := application.Fold{Tracker: s, Rig: "lampas", Out: &out}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	gr, _ := runGroom(t, s, nil, nil, false)
	return fr.Groups, gr.FoldGroups
}

func TestFoldGroupsByDirectory(t *testing.T) {
	fold, groom := foldAndGroom(t, dirBugs())
	want := map[string]string{"dir:data/lxx/align": "d1,d2,d3"}
	if got := foldKeys(fold); len(got) != 1 || got["dir:data/lxx/align"] != want["dir:data/lxx/align"] {
		t.Fatalf("mw fold groups: got %v, want %v", got, want)
	}
	if got := foldKeys(groom); len(got) != 1 || got["dir:data/lxx/align"] != want["dir:data/lxx/align"] {
		t.Fatalf("mw groom groups: got %v, want %v", got, want)
	}
}

func TestFoldAndGroomNameTheSameGroups(t *testing.T) {
	s := dirBugs()
	for _, id := range []string{"c1", "c2", "c3"} {
		s.add(groomSpec{id: id, title: "[bug] lampas: Mic: " + id, files: "other/" + id + ".go", labels: []string{"bug", "class:stale-state"}})
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		s.add(groomSpec{id: id, title: "[bug] lampas: Settings: " + id, labels: []string{"bug"}})
	}
	fold, groom := foldAndGroom(t, s)
	if len(fold) != 3 {
		t.Fatalf("expected class, screen and dir groups, got %v", foldKeys(fold))
	}
	a, b := foldKeys(fold), foldKeys(groom)
	for k, v := range a {
		if b[k] != v {
			t.Errorf("fold has %s=%s, groom has %q", k, v, b[k])
		}
	}
	if len(a) != len(b) {
		t.Errorf("fold %v and groom %v differ", a, b)
	}
}

func TestFoldClassGroupWinsOverDirectory(t *testing.T) {
	s := dirBugs()
	s.add(groomSpec{id: "d4", title: "[bug] lampas: Delta: four", files: "data/lxx/align/d.go", labels: []string{"bug", "class:stale-state"}})
	fold, groom := foldAndGroom(t, s)
	for name, groups := range map[string][]application.FoldGroup{"fold": fold, "groom": groom} {
		got := foldKeys(groups)
		if got["dir:data/lxx/align"] != "d1,d2,d3" || len(got) != 1 {
			t.Errorf("%s: the class bug must not join the directory group: %v", name, got)
		}
	}
}
