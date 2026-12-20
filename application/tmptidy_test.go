package application

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeTmpDisk struct {
	entries   []TmpEntry
	uncovered []TmpEntry
	used      int64
	removed   []string
	walks     int // how many times the dir was walked: each of the reads is one walk
}

func (f *fakeTmpDisk) Uncovered(context.Context, string) ([]TmpEntry, error) {
	f.walks++
	return f.uncovered, nil
}

func (f *fakeTmpDisk) Entries(context.Context, string) ([]TmpEntry, error) {
	f.walks++
	return f.entries, nil
}

func (f *fakeTmpDisk) Used(context.Context, string) (int64, error) {
	f.walks++
	return f.used, nil
}

func (f *fakeTmpDisk) Survey(context.Context, string) (TmpSurvey, error) {
	f.walks++
	return TmpSurvey{Total: f.used, Entries: f.entries, Uncovered: f.uncovered}, nil
}

func (f *fakeTmpDisk) Remove(path string) error { f.removed = append(f.removed, path); return nil }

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

// mw-gq6.1796: the probe walked /tmp three times (Used, Entries, Uncovered) and
// passed the doctor's 60 s budget on a 55 GB /tmp, so it was cannot-tell on every
// run. One probe walks the directory once, over the limit or under it.
func TestTmpSizeCheckProbeWalksTheDirOnce(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used:    62_000_000_000,
		entries: []TmpEntry{{Path: "/tmp/go-build9", Size: 1000, Used: now.Add(-time.Hour)}},
		uncovered: []TmpEntry{
			{Path: "/tmp/lcv8", Size: 1_000_000_000},
			{Path: "/tmp/boxtest", Size: 5_900_000_000},
		},
	}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	verdict, why := check.Probe(context.Background())
	if verdict != DoctorFaulty {
		t.Fatalf("verdict %v, want faulty: %q", verdict, why)
	}
	want := "laptop: /tmp holds 62.0 GB, over 20 GB; the cure (mw host tidy tmp) cannot bring it under, as it frees 0.0 GB; the biggest it does not cover: boxtest 5.9 GB, lcv8 1.0 GB"
	if why != want {
		t.Errorf("line %q, want %q", why, want)
	}
	if disk.walks != 1 {
		t.Errorf("a probe that cannot bring /tmp under walked it %d times, want 1", disk.walks)
	}

	under := &fakeTmpDisk{used: 5_000_000_000}
	ok := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: under}
	if v, _ := ok.Probe(context.Background()); v != DoctorOK || under.walks != 1 {
		t.Errorf("an under-limit probe: %v after %d walks, want ok after 1", v, under.walks)
	}
}

// mw-gq6.2086: the line named the three biggest single entries, so thousands of
// small folders of one name went unnamed. It names the biggest groups by name.
func TestTmpSizeCheckNamesTheUncoveredByGroupWithCountAndSize(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var rest []TmpEntry
	for i := 0; i < 300; i++ {
		rest = append(rest, TmpEntry{Path: fmt.Sprintf("/tmp/a-build-%06d", i), Size: 100_000_000})
	}
	rest = append(rest,
		TmpEntry{Path: "/tmp/mayor-work", Size: 2_000_000_000},
		TmpEntry{Path: "/tmp/boxtest", Size: 1_000_000_000},
		TmpEntry{Path: "/tmp/small", Size: 5},
	)
	disk := &fakeTmpDisk{used: 40_000_000_000, uncovered: rest}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	verdict, why := check.Probe(context.Background())
	if verdict != DoctorFaulty {
		t.Fatalf("verdict %v, want faulty: %q", verdict, why)
	}
	want := "laptop: /tmp holds 40.0 GB, over 20 GB; the cure (mw host tidy tmp) cannot bring it under, as it frees 0.0 GB; the biggest it does not cover: a-build-* 30.0 GB (300 entries), mayor-work 2.0 GB, boxtest 1.0 GB"
	if why != want {
		t.Errorf("line %q, want %q", why, want)
	}
	if disk.walks != 1 {
		t.Errorf("the probe walked /tmp %d times, want 1", disk.walks)
	}
}

// mw-gq6.2086: only a random end taken off makes a group; names that differ in
// their first part, and a last part that is a word nothing else shares, stay whole.
func TestTmpSizeCheckKeepsNamesWholeThatShareNoRandomEnd(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	disk := &fakeTmpDisk{used: 40_000_000_000, uncovered: []TmpEntry{
		{Path: "/tmp/sermons-build-aB3xYz", Size: 4_000_000_000},
		{Path: "/tmp/lampas-build-aB3xYz", Size: 3_000_000_000},
		{Path: "/tmp/mayor-probing", Size: 2_000_000_000},
		{Path: "/tmp/lcv8", Size: 1_000_000_000},
	}}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	_, why := check.Probe(context.Background())
	want := "; the biggest it does not cover: sermons-build-aB3xYz 4.0 GB, lampas-build-aB3xYz 3.0 GB, mayor-probing 2.0 GB"
	if !strings.HasSuffix(why, want) {
		t.Errorf("line %q, want it to end %q", why, want)
	}
	for _, bad := range []string{"-*", "entries"} {
		if strings.Contains(why, bad) {
			t.Errorf("line %q joined names it should not (%q)", why, bad)
		}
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

type tmpTestState struct{ ep DoctorEpisode }

func (s *tmpTestState) Load(context.Context, string) (DoctorEpisode, error) { return s.ep, nil }
func (s *tmpTestState) Save(_ context.Context, _ string, e DoctorEpisode) error {
	s.ep = e
	return nil
}
func (s *tmpTestState) Reset(context.Context, string) error { s.ep = DoctorEpisode{}; return nil }

type tmpTestLog struct{ lines []string }

func (l *tmpTestLog) Append(_ context.Context, line string) error {
	l.lines = append(l.lines, line)
	return nil
}
func (l *tmpTestLog) Read(context.Context) ([]string, error) { return l.lines, nil }

// mw-gq6.1782: an episode whose cap was spent on cures that freed nothing must
// still cure when entries have aged, though the tidy cannot bring /tmp under.
func TestTmpSizeCheckCuresWhatHasAgedAfterAnEpisodeSpentOnCuresThatFreedNothing(t *testing.T) {
	now := time.Date(2026, 11, 30, 1, 47, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used: 62_000_000_000,
		entries: []TmpEntry{
			{Path: "/tmp/go-build1", Size: 10_600_000_000, Used: now.Add(-48 * time.Hour)},
		},
		uncovered: []TmpEntry{{Path: "/tmp/boxtest", Size: 7_600_000_000}},
	}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	state := &tmpTestState{ep: DoctorEpisode{
		FirstFaulty: now.Add(-5 * time.Hour),
		Cures:       3,
		LastCure:    now.Add(-2 * time.Hour),
	}}
	d := Doctor{Checks: DoctorChecks{check}, State: state, Log: &tmpTestLog{}, Now: func() time.Time { return now }}
	report, _ := d.Run(context.Background(), "", false) // a check left faulty is an error, not a failure here
	if len(disk.removed) != 1 || disk.removed[0] != "/tmp/go-build1" {
		t.Fatalf("the doctor removed %v, want the aged entry (report %+v)", disk.removed, report)
	}
}

// With nothing to free, a cure that cannot bring it under stays spent.
func TestTmpSizeCheckKeepsTheCapOfOneWhenNothingHasAged(t *testing.T) {
	now := time.Date(2026, 11, 30, 1, 47, 0, 0, time.UTC)
	disk := &fakeTmpDisk{
		used:    62_000_000_000,
		entries: []TmpEntry{{Path: "/tmp/go-build1", Size: 1000, Used: now.Add(-time.Hour)}},
	}
	check := &TmpSizeCheck{Host: "laptop", Dir: "/tmp", Disk: disk, Now: func() time.Time { return now }}
	state := &tmpTestState{ep: DoctorEpisode{FirstFaulty: now.Add(-5 * time.Hour), Cures: 1, LastCure: now.Add(-2 * time.Hour)}}
	d := Doctor{Checks: DoctorChecks{check}, State: state, Log: &tmpTestLog{}, Now: func() time.Time { return now }}
	_, _ = d.Run(context.Background(), "", false)
	if len(disk.removed) != 0 {
		t.Errorf("removed %v, want none", disk.removed)
	}
}
