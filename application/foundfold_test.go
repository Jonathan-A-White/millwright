package application

import (
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2060: a finding's class is the words it leads with, or a class:<slug>
// it names; its folder is the directory of the file it names.
func TestFindingFoldKeyReadsRigFolderAndClass(t *testing.T) {
	path := domain.Path{Rig: "lampas", Files: "web/psalms/a.tsx,web/b.tsx"}
	cases := []struct {
		what  string
		class string
		ok    bool
	}{
		{"Psalm: names collide (web/psalms/a.tsx:12)", "psalm", true},
		{"lampas: Septuagint Review: card overflows (web/psalms/a.tsx:3)", "septuagint-review", true},
		{"The card overflows, class:overflow (web/psalms/a.tsx:3)", "overflow", true},
		{"The card overflows (web/psalms/a.tsx:3)", "", false},
		{"Psalm: names collide, no file named", "", false},
		{"gofmt -l lists web/psalms/a.tsx (web/psalms/a.tsx:1)", "", false},
	}
	for _, c := range cases {
		key, ok := findingFoldKey(c.what, path)
		if ok != c.ok || (ok && key.class != c.class) {
			t.Errorf("%q: expected class %q ok=%v, got %+v ok=%v", c.what, c.class, c.ok, key, ok)
		}
		if ok && (key.rig != "lampas" || key.dir != "web/psalms") {
			t.Errorf("%q: expected rig lampas and folder web/psalms, got %+v", c.what, key)
		}
	}
}

func TestFoldNumberingContinuesAfterTheHighestLine(t *testing.T) {
	if next, lines := foldNextNumber("1. a\n2. b\nSweep: elsewhere\n3. c"); next != 4 || lines != 3 {
		t.Errorf("expected line 4 after 3 lines, got %d after %d", next, lines)
	}
	if next, lines := foldNextNumber(""); next != 1 || lines != 0 {
		t.Errorf("expected line 1 after none, got %d after %d", next, lines)
	}
}
