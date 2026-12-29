package application

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// NightlySuiteJobName is the name of the follower's job that runs the nightly
// whole suite: its events' actor is suite@<host>.
const NightlySuiteJobName = "suite"

// DefaultNightlySuiteHour is the UTC hour from which the nightly suite is run
// when nothing says otherwise: about three or four in the morning in the US.
// Stories are worked then all the same: the suite ran 16 to 131 minutes (median
// 36) from 08:00 to 09:44 UTC over the 21 nights 2026-10-13 to 2026-11-02, and 7
// of the Laptop's 111 gates of the 7 days to 2026-11-03 fell in 08:00 to 12:00
// UTC. So the suite shares the host with gates and Builders; see
// docs/dispatch-gates.md.
const DefaultNightlySuiteHour = 8

// SuiteEveryMin is the shortest suite_every a rig's file may name.
const SuiteEveryMin = time.Hour

// SuiteFallbackAfter is how old the newest kept result of a rig with a suite
// host must be before the home runs its nightly all the same: a suite host that
// is down costs one day, not the suite (mw-t5shinh.15).
const SuiteFallbackAfter = 26 * time.Hour

// SuiteHeadEvery is the least time between a suite host's reads of the head of a
// rig's main: each is a fetch, and the follower makes a pass every second
// (mw-svhwiaj.62). A commit that lands is seen at most this much later.
const SuiteHeadEvery = time.Minute

// SuiteRecord is the newest result a rig's suite has kept: the UTC day of the
// file it is in (YYYY-MM-DD) and what it holds.
type SuiteRecord struct {
	Day    string
	Result SuiteResult
}

// SuiteHistory is the port the kept results of the whole suite are read back
// through: the vault's runs/suite/<rig>/<date>.json files. Reading changes
// nothing.
type SuiteHistory interface {
	// LatestSuite is the newest result kept for rig, and false when none is.
	LatestSuite(ctx context.Context, rig string) (SuiteRecord, bool, error)
}

// Began is when the run of the result began, from the time the result keeps. A
// result that keeps none, or none that reads, began at the start of its day.
func (r SuiteRecord) Began() time.Time { return keptBegan(r.Result.Started, r.Day) }

// keptBegan is when the run of a kept result began: started as the result keeps
// it, else the start of the day of its file, else the zero time.
func keptBegan(started, day string) time.Time {
	if t, err := time.Parse(time.RFC3339, started); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02", day); err == nil {
		return t
	}
	return time.Time{}
}

// longestWaiting orders two rigs of a nightly round, suite or timing, by when the
// newest result kept of each began: the older first, a rig with none (a zero
// time) before every rig that has one, and name order only between equals. A
// follower keeps no pass over a restart, so a round in name order gave the last
// rigs no turn (mw-gq6.2416).
func longestWaiting(a string, aBegan time.Time, b string, bBegan time.Time) int {
	return cmp.Or(aBegan.Compare(bBegan), strings.Compare(a, b))
}

// underWayFirst is rigs with those underWay names moved to the front, the order
// kept within each part: a run a follower before this one left running is taken
// up before another rig's is begun beside it (mw-gq6.2416).
func underWayFirst[T any](rigs []T, underWay func(T) bool) []T {
	var first, rest []T
	for _, rig := range rigs {
		if underWay(rig) {
			first = append(first, rig)
		} else {
			rest = append(rest, rig)
		}
	}
	return append(first, rest...)
}

// answersFor says whether r is the whole suite's answer for the commit head: it
// is of that commit, and no failure of it was skipped for the host's load. A run
// that stopped keeps no result, so it is never one. Passed or failed, a run of the
// same commit would say no more (mw-svhwiaj.50).
func (r SuiteRecord) answersFor(head string) bool {
	return head != "" && r.Result.Sha == head && len(r.Result.SkippedForLoad) == 0
}

// mainUnmoved says whether the home's nightly has nothing to run for the rig
// checked out at dir: latest answers for main's head as the origin has it now. A
// head that cannot be read, or nothing to read it with, is not known to be
// unmoved, so the suite runs. Each call fetches: ask it once a night.
func mainUnmoved(ctx context.Context, heads RigHeads, dir string, latest SuiteRecord) bool {
	if heads == nil || !latest.answersFor(latest.Result.Sha) { // no head can make it one
		return false
	}
	head, err := heads.Resolve(ctx, dir, "")
	return err == nil && latest.answersFor(head.Commit)
}

// ParseSuiteRecord reads one kept result file, named for its day.
func ParseSuiteRecord(day, contents string) (SuiteRecord, error) {
	var result SuiteResult
	if err := json.Unmarshal([]byte(contents), &result); err != nil {
		return SuiteRecord{}, fmt.Errorf("the suite result of %s is not JSON: %w", day, err)
	}
	return SuiteRecord{Day: day, Result: result}, nil
}

// NightlySuite is the follower's job that runs the whole suite of every rig
// whose file says nightly_suite = true, once a UTC day, on the home only.
//
// A rig whose file also names suite_every and suite_host is run by the follower
// on that host instead, whenever the newest kept result began more than
// suite_every ago and main's head is not that result's sha, at any hour; the
// home then runs its nightly only when the newest kept result, whoever kept it,
// began more than 26 hours ago (mw-t5shinh.15).
//
// From Hour on, a rig whose newest kept result is not of today's date is due,
// unless main's head is still the commit that result is of (mw-svhwiaj.50): a rig
// where nothing landed has no suite that night. That is asked once a night, so a
// commit that lands later in the day waits for the next night. A result that
// skipped files for load is no whole answer, and is run again all the same.
// The passes run the due rigs one after the other, the one that has waited
// longest first (longestWaiting) but a run already under way before any, so two
// suites never run together; the pass is the job's, and the follower keeps a
// job in flight at most once. A rig is tried once a day by this follower,
// whether or not its run kept a result, so a suite that cannot be run does not
// become a run every pass.
// The suite host reads a main's head at most once every SuiteHeadEvery.
type NightlySuite struct {
	// Hour is the UTC hour of the day from which the suite is due.
	Hour int
	// Rigs are the rigs checked out on this host, by name, as the follower
	// started; ReadRigs, when set, is asked on every pass for the rigs as they
	// are now, so that a rig added while the follower runs has its night's
	// suite too (mw-gq6.748). A read that fails leaves Rigs.
	Rigs     map[string]string
	ReadRigs func() (map[string]string, error)
	// Rules is where each rig's nightly_suite is read from.
	Rules EpicRules
	// History is where a day's kept result is looked for.
	History SuiteHistory
	// Home says whether this host is the home: only the home runs the nightly.
	Home func(ctx context.Context) (bool, error)
	// Host is this host's name, which a rig's suite_host is compared with.
	Host string
	// Heads reads the head of a rig's main, as the suite host and the home ask
	// whether it has moved since the newest result. Nil is a head that is not known
	// to be the result's, so that the time alone decides.
	Heads RigHeads
	// Run does mw suite <rig> --file.
	Run func(ctx context.Context, rig string) error
	// UnderWay says whether a run of rig is there for one begun under ctx to
	// take up, rather than start a new one: still running, or ended with nobody
	// told how. A pass takes such a run up first. Nil knows of none.
	UnderWay func(ctx context.Context, rig string) bool
	// Where is where the home's nightly is run: on the home, or, while the home is
	// busy and another host has room, on that host (mw-gq6.1617). A suite a rig's
	// suite host runs is never handed on.
	Where NightlyPlace
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu    sync.Mutex
	tried map[string]string // rig -> the day it was last begun, or found with main unmoved
	// triedAt is when a suite host's run of a rig was last begun, for the rigs
	// that run every suite_every: a run that keeps no result is not begun again
	// before suite_every has passed.
	triedAt map[string]time.Time
	// read is, by rig, the suite host's last read of main's head.
	read map[string]headRead
}

// headRead is what a read of a rig's main said, and when it was made.
type headRead struct {
	at     time.Time
	commit string
	err    error
}

func (n *NightlySuite) now() time.Time {
	if n.Now != nil {
		return n.Now().UTC()
	}
	//mw:realclock the default of the injected Now, used where none is set
	return time.Now().UTC()
}

// Job is the follower's job: no event springs it; every pass asks whether a
// rig is due.
func (n *NightlySuite) Job() SpringJob {
	return SpringJob{
		Name: NightlySuiteJobName,
		// A failed night's suite is told to the Mayor (mw-gq6.531).
		TellFailure: true,
		Probe: func(ctx context.Context) (string, bool) {
			due, _ := n.due(ctx)
			if len(due) == 0 {
				return "", false
			}
			return "nightly suite of " + strings.Join(due, ", "), true
		},
		Run: n.run,
	}
}

// due is the rigs whose suite is to be run now, the longest waiting first
// (longestWaiting). A rig whose rules cannot be read, or whose results cannot
// be, is left out and the error comes back beside the rest.
func (n *NightlySuite) due(ctx context.Context) ([]string, error) {
	due, _, _, err := n.dueAt(ctx)
	return due, err
}

// dueAt is due, and which of the rigs are the home's own nightly: those a rig's
// suite host does not run, and which a busy home may hand to another host; and,
// for each, the earliest a run begun now may have begun to be the run due: a result
// owed from an earlier run is not the night's (mw-gq6.1639).
func (n *NightlySuite) dueAt(ctx context.Context) (due []string, home map[string]bool, since map[string]time.Time, err error) {
	now := n.now()
	day := now.Format("2006-01-02")
	rigs := n.Rigs
	if n.ReadRigs != nil {
		if now, err := n.ReadRigs(); err == nil {
			rigs = now
		}
	}
	names := make([]string, 0, len(rigs))
	for name := range rigs {
		names = append(names, name)
	}
	sort.Strings(names)

	n.mu.Lock()
	defer n.mu.Unlock()
	var atHome []string
	newest := map[string]SuiteRecord{} // of the rigs in atHome that have a result
	began := map[string]time.Time{}    // of the due rigs' newest results; none is zero
	var errs []error
	since = map[string]time.Time{}
	for _, name := range names {
		rules, err := n.Rules.EpicRequirements(ctx, name)
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the rules of %s: %w", name, err))
			continue
		}
		if !rules.NightlySuite {
			continue
		}
		suiteHost := rules.SuiteEvery > 0 && rules.SuiteHost != ""
		if suiteHost && rules.SuiteHost == n.Host {
			// The suite host runs it whenever it is due, at any hour, wherever the home is.
			if at, ok := n.triedAt[name]; ok && now.Sub(at) < rules.SuiteEvery {
				continue
			}
			moved, last, err := n.movedSince(ctx, name, rigs[name], rules, now)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if moved {
				due = append(due, name)
				began[name] = last
				since[name] = now.Add(-rules.SuiteEvery)
			}
			continue
		}
		if now.Hour() < n.Hour || n.tried[name] == day {
			continue
		}
		latest, kept, err := n.History.LatestSuite(ctx, name)
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the last suite of %s: %w", name, err))
			continue
		}
		if kept && latest.Day >= day {
			continue
		}
		if suiteHost && kept && now.Sub(latest.Began()) <= SuiteFallbackAfter {
			// Its suite host keeps the suite; the home steps in only when that host has gone quiet.
			continue
		}
		atHome = append(atHome, name)
		if kept {
			newest[name] = latest
			began[name] = latest.Began()
		}
		since[name] = time.Date(now.Year(), now.Month(), now.Day(), n.Hour, 0, 0, 0, time.UTC)
	}
	if len(atHome) > 0 {
		// Home late, for it reads a file in the vault: asked only when a rig is due.
		if at, err := n.Home(ctx); err != nil {
			errs = append(errs, err)
		} else if at {
			home = map[string]bool{}
			for _, name := range atHome {
				// Main's head last of all, for reading it is a fetch.
				if latest, kept := newest[name]; kept && mainUnmoved(ctx, n.Heads, rigs[name], latest) {
					n.markTried(name, day)
					continue
				}
				home[name] = true
				due = append(due, name)
			}
		}
	}
	slices.SortFunc(due, func(a, b string) int { return longestWaiting(a, began[a], b, began[b]) })
	if len(due) == 0 {
		return nil, nil, nil, errors.Join(errs...)
	}
	return due, home, since, errors.Join(errs...)
}

// markTried keeps rig from being asked about again on day. n.mu is held.
func (n *NightlySuite) markTried(rig, day string) {
	if n.tried == nil {
		n.tried = map[string]string{}
	}
	n.tried[rig] = day
}

// movedSince says whether the suite host is to run the suite of rig now: no
// result is kept, or the newest began more than suite_every ago and main's head
// is not its sha. began is when the newest began, zero with none. n.mu is held.
func (n *NightlySuite) movedSince(ctx context.Context, rig, dir string, rules domain.EpicRequirements, now time.Time) (moved bool, began time.Time, err error) {
	latest, kept, err := n.History.LatestSuite(ctx, rig)
	if err != nil {
		return false, time.Time{}, fmt.Errorf("reading the last suite of %s: %w", rig, err)
	}
	if !kept {
		return true, time.Time{}, nil
	}
	began = latest.Began()
	if now.Sub(began) <= rules.SuiteEvery {
		return false, began, nil
	}
	if n.Heads == nil {
		return true, began, nil
	}
	head := n.mainHead(ctx, rig, dir, now)
	if head.err != nil {
		return false, began, fmt.Errorf("reading the head of %s's main: %w", rig, head.err)
	}
	return head.commit != latest.Result.Sha, began, nil
}

// mainHead is the head of rig's main as last read, reading it again when that
// read is SuiteHeadEvery old, or the clock has stepped back behind it. A read
// that failed is kept as long: a remote that does not answer is not asked every
// pass either. n.mu is held.
func (n *NightlySuite) mainHead(ctx context.Context, rig, dir string, now time.Time) headRead {
	if last, ok := n.read[rig]; ok {
		if age := now.Sub(last.at); age >= 0 && age < SuiteHeadEvery {
			return last
		}
	}
	head, err := n.Heads.Resolve(ctx, dir, "")
	if n.read == nil {
		n.read = map[string]headRead{}
	}
	n.read[rig] = headRead{at: now, commit: head.Commit, err: err}
	return n.read[rig]
}

// run runs each due rig's suite, one at a time, marking every one of them
// tried before the first begins so that a pass asked about while this one runs
// finds nothing more to do. A rig whose suite failed does not stop the next;
// the pass then fails, naming each.
func (n *NightlySuite) run(ctx context.Context) error {
	due, home, since, err := n.dueAt(ctx)
	if len(due) == 0 {
		if err != nil {
			return err
		}
		return SkippedPass("no suite run: no rig is due (none asks for it, each has its result or a main that has not moved since it, or this host is neither the home nor a rig's suite host)")
	}
	day := n.now().Format("2006-01-02")
	n.mu.Lock()
	if n.triedAt == nil {
		n.triedAt = map[string]time.Time{}
	}
	at := n.now()
	for _, name := range due {
		n.markTried(name, day)
		n.triedAt[name] = at
	}
	n.mu.Unlock()

	if n.UnderWay != nil {
		due = underWayFirst(due, func(name string) bool { return n.UnderWay(WithRunNotBefore(ctx, since[name]), name) })
	}

	errs := []error{err}
	for _, name := range due {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		if err := n.runOne(WithRunNotBefore(ctx, since[name]), name, home[name]); err != nil {
			errs = append(errs, fmt.Errorf("the suite of %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// runOne runs the suite of rig: on the home, or, when it is the home's own
// nightly and the home is busy, on another host with room (mw-gq6.1617). The
// home's own nightly is moved on too when it waits at the home's gate lock after
// it began (mw-gq6.2170).
func (n *NightlySuite) runOne(ctx context.Context, rig string, homes bool) error {
	here := func(ctx context.Context) error { return n.Run(ctx, rig) }
	if !homes {
		return here(ctx)
	}
	place := theHome
	if host, elsewhere := n.Where.Choose(ctx, NightlySuiteKind, rig); elsewhere {
		place = host
	}
	return n.Where.RunOnOrHere(ctx, place, NightlySuiteKind, rig, here)
}

// SuiteProcesses is the port a nightly suite's process is begun and waited for
// through. The process lives apart from the follower: a follower that stops, as
// it does for every self-update, leaves it running (mw-gq6.395).
type SuiteProcesses interface {
	// Begin starts the suite of rig, unless one begun earlier, by this follower
	// or another, is still running: that one is the suite.
	Begin(ctx context.Context, rig string) error
	// Wait returns when the suite of rig ends: nil if it passed, an error if it
	// failed or ended without saying. A ctx that ends stops the wait, not the
	// suite.
	Wait(ctx context.Context, rig string) error
}

// DetachedSuite runs the nightly suite of a rig in a process apart from the
// follower, and adopts one a follower before this had begun.
type DetachedSuite struct {
	Processes SuiteProcesses
}

// Run begins the suite of rig, or finds the one running, and waits for it.
func (d DetachedSuite) Run(ctx context.Context, rig string) error {
	if err := d.Processes.Begin(ctx, rig); err != nil {
		return LeftRunning(ctx, fmt.Errorf("beginning the suite: %w", err))
	}
	return LeftRunning(ctx, d.Processes.Wait(ctx, rig))
}
