package tmpdisk

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestRemoveRefusesADirectoryThatIsNotAGoTests(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "precious")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Disk{}).Remove(other); err == nil {
		t.Error("removed a directory that is not a Test* one")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the directory is gone: %v", err)
	}
}

func TestEntriesFollowsNoLinkOutOfTheTempDir(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "TestLinked1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "node-compile-cache")); err != nil {
		t.Fatal(err)
	}
	entries, err := (Disk{}).Entries(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("listed %v through a link", entries)
	}
}

// mw-gq6.1781: the factory's own test leftovers are listed too, and nothing a
// person or a seat keeps.
func TestEntriesListsTheFactorysOwnLeftoversAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"go-build123", "mw-report9", "tester-mw-x", "sermon-index-pg-1", "boxtest", "lcv8", "Test1"} {
		d := filepath.Join(dir, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f"), []byte("abc"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a loose file of the factory's and a loose json that is somebody's
	if err := os.WriteFile(filepath.Join(dir, "mw-dispatch-windows1"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "all-closed.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	touchAll(t, dir, old)

	entries, err := (Disk{}).Entries(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, filepath.Base(e.Path))
		if !e.Used.Before(time.Now().Add(-24 * time.Hour)) {
			t.Errorf("%s: used %v, want it untouched for two days", e.Path, e.Used)
		}
	}
	sort.Strings(got)
	want := []string{"Test1", "go-build123", "mw-dispatch-windows1", "mw-report9", "sermon-index-pg-1", "tester-mw-x"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("listed %v, want %v", got, want)
	}
	for _, e := range entries {
		if filepath.Base(e.Path) == "mw-report9" && e.Size != 3 {
			t.Errorf("mw-report9 size %d, want 3", e.Size)
		}
		if filepath.Base(e.Path) == "mw-dispatch-windows1" && e.Size != 5 {
			t.Errorf("mw-dispatch-windows1 size %d, want 5", e.Size)
		}
	}
}

func TestATidyKeepsTheLeftoversTouchedAnHourAgo(t *testing.T) {
	dir := t.TempDir()
	recent := time.Now().Add(-time.Hour)
	for _, name := range []string{"go-build123", "mw-report9", "tester-mw-x", "sermon-index-pg-1"} {
		d := filepath.Join(dir, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f"), []byte("abc"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// an old dir with one file touched an hour ago is not abandoned
	touchAll(t, dir, time.Now().Add(-48*time.Hour))
	if err := os.Chtimes(filepath.Join(dir, "mw-report9", "f"), recent, recent); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "mw-report9"), recent, recent); err != nil {
		t.Fatal(err)
	}
	res, err := application.TmpTidy{Dir: dir, Disk: Disk{}}.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 3 || res.Kept != 1 {
		t.Errorf("removed %d kept %d, want 3 and 1", res.Removed, res.Kept)
	}
	if _, err := os.Stat(filepath.Join(dir, "mw-report9", "f")); err != nil {
		t.Errorf("the dir with a fresh touch inside was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go-build123")); !os.IsNotExist(err) {
		t.Errorf("the old go-build dir is still there: %v", err)
	}
}

func TestUncoveredListsWhatTheTidyNeverTouches(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "boxtest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "boxtest", "big"), make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "all-closed.json"), make([]byte, 7), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "go-build1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "node-compile-cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := (Disk{}).Uncovered(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	for _, e := range got {
		sizes[filepath.Base(e.Path)] = e.Size
	}
	if len(sizes) != 2 || sizes["boxtest"] != 100 || sizes["all-closed.json"] != 7 {
		t.Errorf("uncovered %v, want boxtest 100 and all-closed.json 7 only", sizes)
	}
}

func TestRemoveGoesWithAFactoryLeftoverDirectory(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "sermon-index-pg-9")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Disk{}).Remove(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}

// touchAll sets the time of everything under dir, the dir itself last.
func touchAll(t *testing.T, dir string, when time.Time) {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		paths = append(paths, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := len(paths) - 1; i >= 0; i-- {
		if err := os.Chtimes(paths[i], when, when); err != nil {
			t.Fatal(err)
		}
	}
}
