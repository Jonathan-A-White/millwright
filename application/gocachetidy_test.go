package application

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeGoCache struct {
	entries []GoCacheEntry
	removed []string
}

func (f *fakeGoCache) Entries(context.Context, string) ([]GoCacheEntry, error) { return f.entries, nil }
func (f *fakeGoCache) Remove(path string) error                                { f.removed = append(f.removed, path); return nil }

func TestGoCacheSizeCheckNamesAHostOverTheLimitAndCuresByTheTidy(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	disk := &fakeGoCache{entries: []GoCacheEntry{
		{Path: "ab/old-a", Size: 25_000_000_000, Used: now.Add(-48 * time.Hour)},
		{Path: "cd/new-a", Size: 6_000_000_000, Used: now.Add(-time.Hour)},
	}}
	check := &GoCacheSizeCheck{Host: "cloud2", Dir: "/c", Disk: disk, Now: func() time.Time { return now }}
	verdict, why := check.Probe(context.Background())
	if verdict != DoctorFaulty || !strings.Contains(why, "cloud2") || !strings.Contains(why, "31.0 GB") {
		t.Fatalf("a 31 GB cache: got %v %q", verdict, why)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(disk.removed) != 1 || disk.removed[0] != "ab/old-a" {
		t.Errorf("the cure removed %v, want only the old file", disk.removed)
	}
	if !check.CureEndedEpisode() {
		t.Error("a cure that freed files should end the episode")
	}
}

func TestGoCacheSizeCheckIsOkAtThirtyGB(t *testing.T) {
	disk := &fakeGoCache{entries: []GoCacheEntry{{Path: "ab/x-a", Size: 30_000_000_000}}}
	check := &GoCacheSizeCheck{Host: "h", Dir: "/c", Disk: disk}
	if verdict, why := check.Probe(context.Background()); verdict != DoctorOK {
		t.Errorf("30 GB is not over 30 GB: %v %q", verdict, why)
	}
}

// mw-gq6.1783: an episode whose cap was spent on cures that freed nothing must
// still cure when an entry has aged past GoCacheTidyAge.
func TestGoCacheSizeCheckCuresWhatHasAgedAfterAnEpisodeSpentOnCuresThatFreedNothing(t *testing.T) {
	now := time.Date(2026, 11, 30, 1, 47, 0, 0, time.UTC)
	disk := &fakeGoCache{entries: []GoCacheEntry{
		{Path: "ab/old-a", Size: 1_000_000_000, Used: now.Add(-48 * time.Hour)},
		{Path: "cd/new-a", Size: 30_000_000_000, Used: now.Add(-time.Hour)},
	}}
	check := &GoCacheSizeCheck{Host: "cloud2", Dir: "/c", Disk: disk, Now: func() time.Time { return now }}
	state := &tmpTestState{ep: DoctorEpisode{
		FirstFaulty: now.Add(-5 * time.Hour),
		Cures:       3,
		LastCure:    now.Add(-2 * time.Hour),
	}}
	d := Doctor{Checks: DoctorChecks{check}, State: state, Log: &tmpTestLog{}, Now: func() time.Time { return now }}
	report, _ := d.Run(context.Background(), "", false) // a check left faulty is an error, not a failure here
	if len(disk.removed) != 1 || disk.removed[0] != "ab/old-a" {
		t.Fatalf("the doctor removed %v, want the aged entry (report %+v)", disk.removed, report)
	}
}

// With nothing older than GoCacheTidyAge, an episode with its cures spent stays damped.
func TestGoCacheSizeCheckKeepsTheCapWhenNothingHasAged(t *testing.T) {
	now := time.Date(2026, 11, 30, 1, 47, 0, 0, time.UTC)
	disk := &fakeGoCache{entries: []GoCacheEntry{
		{Path: "cd/new-a", Size: 31_000_000_000, Used: now.Add(-time.Hour)},
	}}
	check := &GoCacheSizeCheck{Host: "cloud2", Dir: "/c", Disk: disk, Now: func() time.Time { return now }}
	state := &tmpTestState{ep: DoctorEpisode{FirstFaulty: now.Add(-5 * time.Hour), Cures: 3, LastCure: now.Add(-2 * time.Hour)}}
	d := Doctor{Checks: DoctorChecks{check}, State: state, Log: &tmpTestLog{}, Now: func() time.Time { return now }}
	_, _ = d.Run(context.Background(), "", false)
	if len(disk.removed) != 0 {
		t.Errorf("removed %v, want none", disk.removed)
	}
}
