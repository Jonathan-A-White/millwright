package application

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// TmpTidyAge is how long something under the system temp (/tmp) may go
// untouched before mw host tidy tmp deletes it (mw-d40q096). PROVISIONAL, for
// the Governor to confirm; it is the age of the Go-cache tidy.
const TmpTidyAge = 24 * time.Hour

// DefaultTmpWarnBytes is how big /tmp may be before mw doctor's tmp-size check
// names the host: 20 GB.
const DefaultTmpWarnBytes int64 = 20_000_000_000

// TmpEntry is one thing the tmp tidy may delete: a file of Node's compile cache
// or Playwright's transform cache, or the whole directory (or loose file) a Go
// test or the factory's own tests left (the entry's Used is the newest touch of
// anything inside it).
type TmpEntry struct {
	Path string
	Size int64
	Used time.Time
}

// TmpSurvey is what one walk of the temp directory found: the bytes the user
// owns in all of it (what Used totals), what the tidy may delete (what Entries
// lists) and the top-level entries it never lists (what Uncovered lists).
type TmpSurvey struct {
	Total     int64
	Entries   []TmpEntry
	Uncovered []TmpEntry
}

// TmpDisk is the part of the disk the tmp tidy works through.
type TmpDisk interface {
	// Entries lists what under dir the tidy may delete, owned by the user running
	// it: the files of node-compile-cache and playwright-transform-cache-*, each
	// directory named Test*, and each top-level directory or file named go-build*,
	// mw-*, tester-mw-* or sermon-index-pg-*, and nothing else. A dir that does
	// not exist has none and is no error.
	Entries(ctx context.Context, dir string) ([]TmpEntry, error)
	// Uncovered lists the top-level entries of dir the user owns that Entries
	// never lists (a person's or a seat's), each with its size.
	Uncovered(ctx context.Context, dir string) ([]TmpEntry, error)
	// Used totals the bytes of the files under dir that the user owns.
	Used(ctx context.Context, dir string) (int64, error)
	// Survey reads Used, Entries and Uncovered of dir in one walk of it, which
	// is what the doctor's probe needs: three walks of a 55 GB /tmp passed its
	// budget (mw-gq6.1796). The three may stay for the tidy and other callers.
	Survey(ctx context.Context, dir string) (TmpSurvey, error)
	// Remove deletes one entry Entries listed, with what is inside it.
	Remove(path string) error
}

// TmpTidyResult is what one run of TmpTidy found.
type TmpTidyResult struct {
	Removed, Kept    int
	Freed, KeptBytes int64
}

// TmpTidy deletes what a tool left in the system temp and has not touched for
// over Age: Node's compile cache and Playwright's transform cache, which only
// grow, and the directories of Go tests whose process was killed before it
// could remove them. All of it is rebuilt or made again when needed.
type TmpTidy struct {
	Dir    string
	Disk   TmpDisk
	Age    time.Duration // zero reads TmpTidyAge
	Now    func() time.Time
	DryRun bool
	Out    io.Writer // nil says nothing
}

// Run tidies the directory.
func (t TmpTidy) Run(ctx context.Context) (TmpTidyResult, error) {
	var res TmpTidyResult
	age := t.Age
	if age <= 0 {
		age = TmpTidyAge
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	entries, err := t.Disk.Entries(ctx, t.Dir)
	if err != nil {
		return res, fmt.Errorf("reading %s: %w", t.Dir, err)
	}
	cutoff := now().Add(-age)
	var failed int
	for _, e := range entries {
		if !e.Used.Before(cutoff) {
			res.Kept++
			res.KeptBytes += e.Size
			continue
		}
		if !t.DryRun {
			if err := t.Disk.Remove(e.Path); err != nil {
				failed++
				continue
			}
		}
		res.Removed++
		res.Freed += e.Size
	}
	verb := "removed"
	if t.DryRun {
		verb = "would remove"
	}
	if t.Out != nil {
		fmt.Fprintf(t.Out, "tmp %s: %s %d entries, %d bytes, untouched for over %s; kept %d entries, %d bytes\n",
			t.Dir, verb, res.Removed, res.Freed, age, res.Kept, res.KeptBytes)
	}
	if failed > 0 {
		return res, fmt.Errorf("%d entries of %s could not be removed", failed, t.Dir)
	}
	return res, nil
}

// TmpSizeName is what the check is called: in the log, and on the command line
// as `mw doctor tmp-size`.
const TmpSizeName = "tmp-size"

// TmpSizeCheck is the mw doctor check that names a host whose /tmp (Dir) holds
// more than Warn bytes (20 GB by default) of the user's files. Its cure is the
// tmp tidy; the daily mw-host-tidy timer keeps it down, and this names a host
// where it has not (mw-d40q096).
type TmpSizeCheck struct {
	Host string
	Dir  string
	Disk TmpDisk
	// Warn is the size past which the check is faulty. Zero reads
	// DefaultTmpWarnBytes.
	Warn int64
	Now  func() time.Time

	cured      int
	curedBytes int64
	cannot     bool  // the last Probe found the tidy cannot bring it under Warn
	freeable   int64 // what the last Probe found the tidy would free now, when cannot
}

var _ DoctorCheck = (*TmpSizeCheck)(nil)
var _ DoctorCureEndsEpisode = (*TmpSizeCheck)(nil)
var _ DoctorCoolingQuiet = (*TmpSizeCheck)(nil)
var _ DoctorEarlyProbe = (*TmpSizeCheck)(nil)

// TmpLeftoversName is what the tmp-leftovers check is called, whose cure deletes
// what the walk of tmp-size reads.
const TmpLeftoversName = "tmp-leftovers"

// NotBesideCureOf implements DoctorEarlyProbe: the walk of /tmp takes tens of
// seconds, so it begins with the run; the cure of tmp-leftovers removes files
// under /tmp and waits for it (mw-gq6.2054).
func (c *TmpSizeCheck) NotBesideCureOf() []string { return []string{TmpLeftoversName} }

// Name implements DoctorCheck.
func (c *TmpSizeCheck) Name() string { return TmpSizeName }

func (c *TmpSizeCheck) warn() int64 {
	if c.Warn > 0 {
		return c.Warn
	}
	return DefaultTmpWarnBytes
}

// Probe implements DoctorCheck: faulty, naming the host, the directory and the
// size, when it is over the limit; cannot-tell when it cannot be read.
func (c *TmpSizeCheck) Probe(ctx context.Context) (Verdict, string) {
	survey, err := c.Disk.Survey(ctx, c.Dir)
	if err != nil {
		return DoctorCannotTell, err.Error()
	}
	total := survey.Total
	c.cannot, c.freeable = false, 0
	if total > c.warn() {
		if why, freeable, cannot := c.cannotCure(survey); cannot {
			c.cannot = true
			c.freeable = freeable
			return DoctorFaulty, why
		}
		return DoctorFaulty, fmt.Sprintf("%s: %s holds %.1f GB, over %.0f GB; the cure deletes what has not been touched for %s of Node's and Playwright's caches, of Go test directories and of the factory's own test leftovers (mw host tidy tmp)",
			c.Host, c.Dir, float64(total)/1e9, float64(c.warn())/1e9, TmpTidyAge)
	}
	return DoctorOK, ""
}

// cannotCure reports, when the tidy would not bring total under Warn, the line
// that says so and names the three biggest groups of the top-level entries it does not cover
// (mw-gq6.1781, mw-gq6.2086), all from the one survey the probe made (mw-gq6.1796).
func (c *TmpSizeCheck) cannotCure(survey TmpSurvey) (string, int64, bool) {
	total := survey.Total
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	cutoff := now().Add(-TmpTidyAge)
	var freeable int64
	for _, e := range survey.Entries {
		if e.Used.Before(cutoff) {
			freeable += e.Size
		}
	}
	if total-freeable <= c.warn() {
		return "", 0, false
	}
	line := fmt.Sprintf("%s: %s holds %.1f GB, over %.0f GB; the cure (mw host tidy tmp) cannot bring it under, as it frees %.1f GB",
		c.Host, c.Dir, float64(total)/1e9, float64(c.warn())/1e9, float64(freeable)/1e9)
	if named := biggestTmpGroups(survey.Uncovered, 3); len(named) > 0 {
		line += "; the biggest it does not cover: " + strings.Join(named, ", ")
	}
	return line, freeable, true
}

// tmpRandomEnd matches a name that ends in the random part mkdtemp or mktemp
// adds: 6 or more letters and digits after '-', '_' or '.'. Group 1 is the name
// with that part taken off, the separator kept.
var tmpRandomEnd = regexp.MustCompile(`^(.+[-_.])[A-Za-z0-9]{6,}$`)

// biggestTmpGroups groups the entries by their name once the random end is taken
// off (mw-gq6.2086) and says the n biggest groups, each by its summed size: a
// group of several as "name-* 7.5 GB (560 entries)", an entry alone in its group
// by its whole name. It reads only the entries it is given and leaves them as
// they were.
func biggestTmpGroups(entries []TmpEntry, n int) []string {
	type group struct {
		key   string
		whole string // the name of its one entry
		size  int64
		count int
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, e := range entries {
		name := filepath.Base(e.Path)
		key := name
		if m := tmpRandomEnd.FindStringSubmatch(name); m != nil {
			key = m[1] + "*"
		}
		g := byKey[key]
		if g == nil {
			g = &group{key: key, whole: name}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.size += e.Size
		g.count++
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].size != groups[j].size {
			return groups[i].size > groups[j].size
		}
		return groups[i].key < groups[j].key
	})
	if len(groups) > n {
		groups = groups[:n]
	}
	var named []string
	for _, g := range groups {
		if g.count == 1 {
			named = append(named, fmt.Sprintf("%s %.1f GB", g.whole, float64(g.size)/1e9))
			continue
		}
		named = append(named, fmt.Sprintf("%s %.1f GB (%d entries)", g.key, float64(g.size)/1e9, g.count))
	}
	return named
}

// Cure implements DoctorCheck: the tidy.
func (c *TmpSizeCheck) Cure(ctx context.Context) error {
	res, err := TmpTidy{Dir: c.Dir, Disk: c.Disk, Now: c.Now}.Run(ctx)
	c.cured, c.curedBytes = res.Removed, res.Freed
	return err
}

// Damper implements DoctorCheck: an hour between cures, three to an episode.
// When the tidy cannot bring /tmp under: one, so a cure that frees nothing is not
// repeated (mw-gq6.1781); but none, an hour apart and uncapped, while the tidy
// would free something now, so cures an earlier episode spent on freeing nothing
// do not stop one that frees what has since aged (mw-gq6.1782).
func (c *TmpSizeCheck) Damper() (time.Duration, int) {
	if c.cannot {
		if c.freeable > 0 {
			return time.Hour, 0
		}
		return time.Hour, 1
	}
	return time.Hour, 3
}

// CureEndedEpisode implements DoctorCureEndsEpisode: a cure that freed entries
// ended the fault; the tools regrow it, and that is a new fault.
func (c *TmpSizeCheck) CureEndedEpisode() bool { return c.cured > 0 }

// QuietWhileCooling implements DoctorCoolingQuiet: tests and tools refill /tmp.
func (c *TmpSizeCheck) QuietWhileCooling() bool { return true }

// WayBack implements DoctorCheck.
func (c *TmpSizeCheck) WayBack() string {
	return fmt.Sprintf("none: the entries deleted (%d, %d bytes freed in the last cure) are caches the tools rebuild and the leftovers of tests that ended before they could clean up", c.cured, c.curedBytes)
}
