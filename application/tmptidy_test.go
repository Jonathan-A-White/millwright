package application

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeTmpDisk struct {
	entries   []TmpEntry
	uncovered []TmpEntry
	used      int64
	removed   []string
}

func (f *fakeTmpDisk) Uncovered(context.Context, string) ([]TmpEntry, error) {
	return f.uncovered, nil
}

func (f *fakeTmpDisk) Entries(context.Context, string) ([]TmpEntry, error) { return f.entries, nil }
func (f *fakeTmpDisk) Used(context.Context, string) (int64, error)         { return f.used, nil }
func (f *fakeTmpDisk) Remove(path string) error                            { f.removed = append(f.removed, path); return nil }

// mw-d40q096: /tmp held 254 GB on the Laptop, and the doctor named nothing.
func TestTmpSizeCheckNamesTheDirOverTwentyGBAndCuresByTheTidy(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used: 21_500_000_000,
		entries: []TmpEntry{
			{Path: "/tmp/TestOld1/", Size: 900_000_000, Used: now.Add(-48 * time.Hour)},
			{Path: "/tmp/node-compile-cache/a", Size: 5, Used: now.Add(-time.Hour)},
		},
	}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	verdict, why := check.Probe(context.Background())
	if verdict != DoctorFaulty || !strings.Contains(why, "laptop") || !strings.Contains(why, "/tmp") || !strings.Contains(why, "21.5 GB") {
		t.Fatalf("a 21.5 GB /tmp: got %v %q", verdict, why)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(disk.removed) != 1 || disk.removed[0] != "/tmp/TestOld1/" {
		t.Errorf("the cure removed %v, want only the old entry", disk.removed)
	}
	if !check.CureEndedEpisode() {
		t.Error("a cure that freed files should end the episode")
	}
}

func TestTmpSizeCheckIsOkAtTwentyGB(t *testing.T) {
	disk := &fakeTmpDisk{used: 20_000_000_000}
	check := &TmpSizeCheck{Host: "h", Dir: "/tmp", Disk: disk}
	if verdict, why := check.Probe(context.Background()); verdict != DoctorOK {
		t.Errorf("20 GB is not over 20 GB: %v %q", verdict, why)
	}
}

// mw-gq6.1781: a cure that freed nothing and left /tmp over the limit says so,
// names the biggest things it does not cover, and is not tried again.
func TestTmpSizeCheckSaysTheCureCannotBringItUnderAndStopsCuring(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used: 62_000_000_000,
		entries: []TmpEntry{
			{Path: "/tmp/go-build9", Size: 1000, Used: now.Add(-time.Hour)},
		},
		uncovered: []TmpEntry{
			{Path: "/tmp/lcv8", Size: 1_000_000_000},
			{Path: "/tmp/boxtest", Size: 5_900_000_000},
			{Path: "/tmp/lxx-probe", Size: 1_500_000_000},
			{Path: "/tmp/mayor-768", Size: 700_000_000},
		},
	}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if check.CureEndedEpisode() {
		t.Error("a cure that freed nothing should not end the episode")
	}
	verdict, why := check.Probe(context.Background())
	if verdict != DoctorFaulty {
		t.Fatalf("verdict %v, want faulty: %q", verdict, why)
	}
	for _, want := range []string{"cannot", "boxtest", "lxx-probe", "lcv8"} {
		if !strings.Contains(why, want) {
			t.Errorf("line %q lacks %q", why, want)
		}
	}
	if strings.Contains(why, "mayor-768") {
		t.Errorf("line %q names a fourth entry", why)
	}
	if len(disk.removed) != 0 {
		t.Errorf("removed %v, want none", disk.removed)
	}
	if _, cap := check.Damper(); cap != 1 {
		t.Errorf("damper cap %d, want 1: no second cure in the episode", cap)
	}
	// a fresh check (the next tick's) reads the same from the disk alone
	fresh := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	if v, why := fresh.Probe(context.Background()); v != DoctorFaulty || !strings.Contains(why, "cannot") {
		t.Errorf("fresh probe %v %q", v, why)
	}
	if _, cap := fresh.Damper(); cap != 1 {
		t.Errorf("fresh damper cap %d, want 1", cap)
	}
	if err := fresh.Cure(context.Background()); err != nil || len(disk.removed) != 0 {
		t.Errorf("a second cure removed %v (%v)", disk.removed, err)
	}
}

func TestTmpSizeCheckKeepsCuringWhenTheTidyCanBringItUnder(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used:    25_000_000_000,
		entries: []TmpEntry{{Path: "/tmp/mw-x", Size: 6_000_000_000, Used: now.Add(-48 * time.Hour)}},
	}
	check := &TmpSizeCheck{Host: "h", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	if _, why := check.Probe(context.Background()); strings.Contains(why, "cannot") {
		t.Errorf("the tidy can bring it under: %q", why)
	}
	if _, cap := check.Damper(); cap != 3 {
		t.Errorf("cap %d, want 3", cap)
	}
}
