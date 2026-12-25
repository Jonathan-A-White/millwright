package application

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The pauses of mw usage read, as the first reading by hand (mw-gq6.834) found
// them: Claude takes about ten seconds to be ready to be typed to, and the
// /usage screen about eight to be drawn.
const (
	UsageReadStartWait  = 10 * time.Second
	UsageReadScreenWait = 8 * time.Second
	// usageReadLooks is how many times the screen is captured before it is
	// given up as unreadable; the looks after the first are UsageReadLookWait
	// apart.
	usageReadLooks    = 3
	UsageReadLookWait = 5 * time.Second
	// usageProbeCols and usageProbeRows are the size of the probe's terminal:
	// wide enough that no line of the screen wraps.
	usageProbeCols = 120
	usageProbeRows = 40
)

// UsageScreen is what the /usage screen said of the week.
type UsageScreen struct {
	// Percent is "Current week (all models)" used, and Resets when that week
	// resets.
	Percent float64
	Resets  time.Time
	// Fable is "Current week (Fable)" used, when the screen showed one.
	Fable *float64
}

var (
	usagePercentRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%\s*used`)
	usageResetsRe  = regexp.MustCompile(`(?i)\bResets\s+(?:([A-Za-z]{3})[A-Za-z]*\.?\s+(\d{1,2}),?\s+(?:(\d{4}),?\s+)?)?(\d{1,2})(?::(\d{2}))?\s*([ap])\.?m\.?(?:\s*\(([^)]+)\))?`)
	usageWeekRe    = regexp.MustCompile(`(?i)current week \(all models\)`)
	usageFableRe   = regexp.MustCompile(`(?i)current week \(fable\)`)
	usageLabelRe   = regexp.MustCompile(`(?i)\bcurrent (?:week|session)\b`)
	// usageCostRe is the session-cost view /usage shows when Claude is logged
	// out of the subscription: the cost of the session, and no plan quota.
	usageCostRe = regexp.MustCompile(`(?i)\bestimated cost\b`)
)

// ParseUsageScreen reads the text of Claude's /usage screen. zone is where a
// reset is read in when the screen names none. It fails, saying what it could
// not find, on a screen with no Usage tab, or a week with no percent or no
// reset of its own.
func ParseUsageScreen(text string, now time.Time, zone *time.Location) (UsageScreen, error) {
	lines := strings.Split(text, "\n")
	week, ok := usageSection(lines, usageWeekRe)
	if !ok {
		if slices.ContainsFunc(lines, usageCostRe.MatchString) {
			return UsageScreen{}, errors.New("Claude on this host is not logged in to the subscription (claude auth status: loggedIn false), so /usage shows only the session's cost and no quota; the Governor logs in: claude auth login")
		}
		return UsageScreen{}, errors.New("the screen shows no 'Current week (all models)': it is not the Usage tab")
	}
	percent, ok := usageSectionPercent(week)
	if !ok {
		return UsageScreen{}, errors.New("'Current week (all models)' has no 'N% used' on the screen")
	}
	resets, err := usageSectionResets(week, now, zone)
	if err != nil {
		return UsageScreen{}, fmt.Errorf("'Current week (all models)': %w", err)
	}
	screen := UsageScreen{Percent: percent, Resets: resets}
	if fable, ok := usageSection(lines, usageFableRe); ok {
		if p, ok := usageSectionPercent(fable); ok {
			screen.Fable = &p
		}
	}
	return screen, nil
}

// usageSection is the lines of the block a label heads: from the label to the
// next "Current ..." label.
func usageSection(lines []string, label *regexp.Regexp) ([]string, bool) {
	for i, line := range lines {
		if !label.MatchString(line) {
			continue
		}
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if usageLabelRe.MatchString(lines[j]) {
				end = j
				break
			}
		}
		return lines[i:end], true
	}
	return nil, false
}

func usageSectionPercent(section []string) (float64, bool) {
	for _, line := range section {
		if m := usagePercentRe.FindStringSubmatch(line); m != nil {
			p, err := strconv.ParseFloat(m[1], 64)
			return p, err == nil
		}
	}
	return 0, false
}

func usageSectionResets(section []string, now time.Time, zone *time.Location) (time.Time, error) {
	for _, line := range section {
		m := usageResetsRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		where := zone
		if m[7] != "" {
			loc, err := time.LoadLocation(strings.TrimSpace(m[7]))
			if err != nil {
				return time.Time{}, fmt.Errorf("the zone %q of the reset is not known: %w", m[7], err)
			}
			where = loc
		}
		if where == nil {
			where = time.UTC
		}
		hour, _ := strconv.Atoi(m[4])
		minute := 0
		if m[5] != "" {
			minute, _ = strconv.Atoi(m[5])
		}
		if hour < 1 || hour > 12 || minute > 59 {
			return time.Time{}, fmt.Errorf("the reset %q is not a time", strings.TrimSpace(line))
		}
		hour %= 12
		if strings.EqualFold(m[6], "p") {
			hour += 12
		}
		local := now.In(where)
		if m[1] == "" {
			at := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, where)
			if !at.After(now) {
				at = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, where)
			}
			return at, nil
		}
		month, ok := usageMonths[strings.ToLower(m[1])]
		if !ok {
			return time.Time{}, fmt.Errorf("the month of the reset %q is not known", strings.TrimSpace(line))
		}
		day, _ := strconv.Atoi(m[2])
		if m[3] != "" {
			year, _ := strconv.Atoi(m[3])
			return time.Date(year, month, day, hour, minute, 0, 0, where), nil
		}
		at := time.Date(local.Year(), month, day, hour, minute, 0, 0, where)
		if at.Before(now.AddDate(0, 0, -180)) {
			at = at.AddDate(1, 0, 0)
		}
		return at, nil
	}
	return time.Time{}, errors.New("has no 'Resets ...' on the screen")
}

var usageMonths = map[string]time.Month{
	"jan": time.January, "feb": time.February, "mar": time.March, "apr": time.April, "may": time.May, "jun": time.June,
	"jul": time.July, "aug": time.August, "sep": time.September, "oct": time.October, "nov": time.November, "dec": time.December,
}

// UsageEvents is the claude -p run behind mw usage read's fallback: the port
// that gives back the stream of a headless run, as the year token alone can
// make it (docs/research/quota-with-token.md, route b).
type UsageEvents interface {
	// Stream runs claude -p "..." --output-format stream-json --verbose in dir
	// and gives its standard output. The token is in the run's environment and
	// in no argument, no output and no error.
	Stream(ctx context.Context, dir string) (string, error)
}

// ParseRateLimitEvent reads the stream of a claude -p stream-json run for its
// rate_limit_event and takes the seven_day window: the week's utilization,
// a fraction, as a percent, and the week's reset. The utilization is shown to
// a tenth, so the percent is coarse. The last such event in the stream is
// read. It fails, saying what is missing, on a stream with none, or one whose
// seven_day window has no utilization or no reset: the fields are unofficial
// and may change between Claude Code versions.
func ParseRateLimitEvent(stream string) (UsageEventReading, error) {
	type window struct {
		Utilization *float64 `json:"utilization"`
		ResetsAt    *int64   `json:"resetsAt"`
	}
	type line struct {
		Type string `json:"type"`
		Info struct {
			Windows map[string]window `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	var week *window
	events := 0
	scan := bufio.NewScanner(strings.NewReader(stream))
	scan.Buffer(nil, 4<<20)
	for scan.Scan() {
		var l line
		if json.Unmarshal(scan.Bytes(), &l) != nil || l.Type != "rate_limit_event" {
			continue
		}
		events++
		if w, ok := l.Info.Windows["seven_day"]; ok {
			week = &w
		}
	}
	switch {
	case events == 0:
		return UsageEventReading{}, errors.New("the claude -p stream has no rate_limit_event")
	case week == nil:
		return UsageEventReading{}, errors.New("the rate_limit_event has no seven_day window")
	case week.Utilization == nil:
		return UsageEventReading{}, errors.New("the seven_day window of the rate_limit_event has no utilization")
	case *week.Utilization < 0 || *week.Utilization > 1:
		return UsageEventReading{}, fmt.Errorf("the seven_day utilization %v is not a fraction of the week", *week.Utilization)
	case week.ResetsAt == nil || *week.ResetsAt <= 0:
		return UsageEventReading{}, errors.New("the seven_day window of the rate_limit_event has no resetsAt")
	}
	return UsageEventReading{
		Percent: math.Round(*week.Utilization*100*1e6) / 1e6,
		Resets:  time.Unix(*week.ResetsAt, 0).UTC(),
	}, nil
}

// UsageTerminal is a terminal the factory types into and reads, apart from
// every session a seat works in: the port behind mw usage read.
type UsageTerminal interface {
	// Open starts a detached terminal named name, running a login shell in dir.
	Open(ctx context.Context, name, dir string, cols, rows int) error
	// Type types text literally.
	Type(ctx context.Context, name, text string) error
	// Press presses one key by its tmux name: Enter, Escape.
	Press(ctx context.Context, name, key string) error
	// Capture is the text on the terminal's screen.
	Capture(ctx context.Context, name string) (string, error)
	// Close ends the terminal; one already gone is not an error.
	Close(ctx context.Context, name string) error
	// Probes lists the terminals on the server whose names start with
	// UsageProbePrefix, with when each was created; no server running is none.
	Probes(ctx context.Context) ([]UsageProbe, error)
}

// UsageProbePrefix starts the name of every probe terminal mw usage read opens.
const UsageProbePrefix = "mw-usage-probe-"

// UsageProbe is one probe terminal found on the server.
type UsageProbe struct {
	Name    string
	Created time.Time
}

// UsageRead is mw usage read: it reads the week's quota off Claude's /usage
// screen through a throwaway terminal and keeps it as mw usage set would.
type UsageRead struct {
	Terminal UsageTerminal
	// Lock keeps two reads from running at once.
	Lock GristLock
	// Dir is where claude is started.
	Dir  string
	Zone *time.Location
	// Set keeps the reading; its Fable is filled in from the screen.
	Set UsageSet
	// Events, when set, is the claude -p run read for the week's
	// rate_limit_event: the reading when /usage shows no quota, and logged
	// beside the screen's when it does (mw-gq6.1903). Nil reads the screen alone.
	Events UsageEvents
	// Keep saves the capture for a look and says where.
	Keep func(text string) (string, error)
	// Wait sleeps; nil is time.After.
	Wait func(ctx context.Context, d time.Duration) error
	// Name is the probe terminal's name, unique to a run and apart from every
	// seat's.
	Name func() string
	// Alive says whether a process with that pid is a live mw; nil takes none
	// to be, so a stale probe is closed on its age alone.
	Alive func(pid int) bool
	Now   func() time.Time
	Out   io.Writer
}

// Run reads the screen and sets the usage; on a screen it cannot read it
// changes nothing, keeps the capture and fails.
func (u UsageRead) Run(ctx context.Context) error {
	release, taken, err := u.Lock.TryTake(ctx)
	if err != nil {
		return err
	}
	if !taken {
		fmt.Fprintln(u.Out, "another usage read is under way; nothing done")
		return nil
	}
	defer release()

	u.sweep(ctx)

	name := u.Name()
	// The terminal is closed on every way out, even a cancelled run, and
	// closed once; closeProbe below does it early, before the reading is set.
	closed := false
	closeProbe := func() {
		if closed {
			return
		}
		closed = true
		if err := u.Terminal.Close(context.WithoutCancel(ctx), name); err != nil {
			fmt.Fprintf(u.Out, "the probe terminal %s could not be closed: %v\n", name, err)
		}
	}
	defer closeProbe()
	if err := u.Terminal.Open(ctx, name, u.Dir, usageProbeCols, usageProbeRows); err != nil {
		return fmt.Errorf("opening the probe terminal: %w", err)
	}
	for _, step := range []func() error{
		func() error { return u.Terminal.Type(ctx, name, "claude") },
		func() error { return u.Terminal.Press(ctx, name, "Enter") },
		func() error { return u.wait(ctx, UsageReadStartWait) },
		func() error { return u.Terminal.Type(ctx, name, "/usage") },
		func() error { return u.Terminal.Press(ctx, name, "Enter") },
		func() error { return u.wait(ctx, UsageReadScreenWait) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	now := u.now()
	var screen UsageScreen
	var text string
	for look := 1; ; look++ {
		if text, err = u.Terminal.Capture(ctx, name); err != nil {
			return fmt.Errorf("capturing the probe terminal: %w", err)
		}
		if screen, err = ParseUsageScreen(text, now, u.Zone); err == nil || look == usageReadLooks {
			break
		}
		if err := u.wait(ctx, UsageReadLookWait); err != nil {
			return err
		}
	}
	// Leave the Usage tab and the program before the terminal is closed.
	u.Terminal.Press(ctx, name, "Escape")
	// The probe has done its work: end it now, because setting the usage may
	// pause the factory, which waits, and a run killed in that wait skips the
	// close below.
	closeProbe()
	where, keepErr := u.Keep(text)
	var event *UsageEventReading
	if u.Events != nil {
		got, eventErr := u.readEvent(ctx)
		switch {
		case eventErr == nil:
			event = &got
		case err != nil:
			// Neither source gave the quota.
			return fmt.Errorf("the /usage screen could not be read and the token event neither, so the usage is unchanged (%s): %w; the token event: %v",
				keptNote(where, keepErr), err, eventErr)
		default:
			fmt.Fprintf(u.Out, "the token event could not be read, so it is not kept beside the screen's reading: %v\n", eventErr)
		}
		if err != nil {
			fmt.Fprintf(u.Out, "the /usage screen could not be read (%v); the reading is the token event's: %.1f%%, coarse (the capture is %s)\n",
				err, event.Percent, keptNote(where, keepErr))
			set := u.Set
			set.Source, set.Fable = UsageSourceTokenEvent, nil
			return set.Run(ctx, event.Percent, event.Resets)
		}
		if event != nil {
			fmt.Fprintf(u.Out, "usage read: screen %.1f%% (resets %s), token event %.1f%% (resets %s, step unknown)\n",
				screen.Percent, screen.Resets.UTC().Format(time.RFC3339), event.Percent, event.Resets.UTC().Format(time.RFC3339))
		}
	}
	if err != nil {
		note := "the capture is at " + where
		if keepErr != nil {
			note = "the capture could not be kept: " + keepErr.Error()
		}
		return fmt.Errorf("the /usage screen could not be read, so the usage is unchanged (%s): %w", note, err)
	}
	set := u.Set
	set.Fable = screen.Fable
	set.Source, set.Event = UsageSourceScreen, event
	return set.Run(ctx, screen.Percent, screen.Resets)
}

// readEvent runs claude -p and reads its rate_limit_event.
func (u UsageRead) readEvent(ctx context.Context) (UsageEventReading, error) {
	stream, err := u.Events.Stream(ctx, u.Dir)
	if err != nil {
		return UsageEventReading{}, err
	}
	return ParseRateLimitEvent(stream)
}

// keptNote says where the capture of the screen is, or why it is not kept.
func keptNote(where string, keepErr error) string {
	if keepErr != nil {
		return "the capture could not be kept: " + keepErr.Error()
	}
	return "the capture is at " + where
}

// UsageProbeStaleAfter is how old a probe terminal must be before a later read
// takes it for left behind: a read that is still under way is younger.
const UsageProbeStaleAfter = 10 * time.Minute

// sweep closes every probe terminal older than UsageProbeStaleAfter whose pid,
// in its name, is not a live mw, and says how many it closed. A run killed
// outright (SIGKILL after the unit's timeout, say) cannot close its own probe;
// this is what ends the claude left running in it. It never fails the read.
func (u UsageRead) sweep(ctx context.Context) {
	probes, err := u.Terminal.Probes(ctx)
	if err != nil {
		fmt.Fprintf(u.Out, "could not look for stale usage probes: %v\n", err)
		return
	}
	now := u.now()
	closed := 0
	for _, p := range probes {
		pid, ok := usageProbePid(p.Name)
		if !ok || now.Sub(p.Created) <= UsageProbeStaleAfter {
			continue
		}
		if u.Alive != nil && u.Alive(pid) {
			continue
		}
		if err := u.Terminal.Close(context.WithoutCancel(ctx), p.Name); err != nil {
			fmt.Fprintf(u.Out, "the stale usage probe %s could not be closed: %v\n", p.Name, err)
			continue
		}
		closed++
	}
	if closed > 0 {
		plural := "s"
		if closed == 1 {
			plural = ""
		}
		fmt.Fprintf(u.Out, "closed %d stale usage probe%s\n", closed, plural)
	}
}

// usageProbePid is the pid in a probe's name, mw-usage-probe-<pid>-<time>.
func usageProbePid(name string) (int, bool) {
	rest, ok := strings.CutPrefix(name, UsageProbePrefix)
	if !ok {
		return 0, false
	}
	field, _, _ := strings.Cut(rest, "-")
	pid, err := strconv.Atoi(field)
	return pid, err == nil && pid > 0
}

func (u UsageRead) wait(ctx context.Context, d time.Duration) error {
	if u.Wait != nil {
		return u.Wait(ctx, d)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (x UsageRead) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}
