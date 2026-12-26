package application

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// SuiteHeading heads the section naming, for each rig that runs the nightly
// whole suite, how its last run went. The report leaves it out when no rig
// does.
const SuiteHeading = "SUITE"

// SuiteStale is how many days old the newest kept result of a rig's suite may
// be before mw status says it has not run: the nightly run is one a day, so a
// result of yesterday is only the night before.
const SuiteStale = 2

// SuiteBug is where one failing file of a suite result stands: on an open bead
// under the suite epic (ID set, Closed zero), fixed by a bead closed since the
// run began (ID set, Closed the time), or on no bead at all (ID empty).
type SuiteBug struct {
	ID     string
	Closed time.Time
}

// SuiteStatus is one rig's line under SUITE: the newest result kept for it, the
// beads that hold its failing files, and how many days ago that was.
type SuiteStatus struct {
	Rig string
	// Kept says a result was found; a rig that never ran has none.
	Kept bool
	Day  string
	Sha  string
	// Failing is how many files failed, and Bugs says, for each file the run
	// named and in the order they are, where its bug stands. It is empty when
	// the suite epic could not be read, so that nothing is claimed.
	Failing int
	Bugs    []SuiteBug
	// SetAside is how many files passed alone on a host whose clock was stepping
	// and so were filed as nothing (SuiteResult.SetAsideForClock), with the host
	// and how many times its clock stepped back.
	SetAside     int
	SetAsideHost string
	ClockSteps   int
	// DaysAgo is how many UTC days before the report the result is of.
	DaysAgo int
	// MainUnchanged says main's head is still the commit the result is of, so a
	// suite host rightly ran nothing since: the result is old but not late.
	MainUnchanged bool
	// NotDue says the rig's suite_every has not yet passed since the result
	// began, so that the suite host is not yet to run another.
	NotDue bool
}

// Line is the line printed for the rig.
func (u SuiteStatus) Line() string {
	if !u.Kept {
		return fmt.Sprintf("%s: never run", u.Rig)
	}
	line := fmt.Sprintf("%s %s %s: all pass", u.Rig, u.Day, short(u.Sha))
	if u.Failing > 0 {
		line = fmt.Sprintf("%s %s %s: %d failing", u.Rig, u.Day, short(u.Sha), u.Failing)
		if len(u.Bugs) > 0 {
			line += ": " + u.bugsLine()
		}
	}
	if u.SetAside > 0 {
		// A night with a file set aside is no pass.
		aside := fmt.Sprintf("%d %s set aside, %s's clock stepped back %d %s",
			u.SetAside, plural(u.SetAside, "file", "files"), u.SetAsideHost, u.ClockSteps, plural(u.ClockSteps, "time", "times"))
		if u.Failing > 0 {
			line += " · " + aside
		} else {
			line = fmt.Sprintf("%s %s %s: %s", u.Rig, u.Day, short(u.Sha), aside)
		}
	}
	if u.DaysAgo >= SuiteStale && !u.NotDue {
		if u.MainUnchanged {
			line += fmt.Sprintf(" · main unchanged since the last run (%d days)", u.DaysAgo)
		} else {
			line += fmt.Sprintf(" · not run for %d days", u.DaysAgo)
		}
	}
	return line
}

// bugsLine says where each failing file's bug stands: an open one by its id, a
// mended one as fixed (with when it landed), a file with none as unfiled. A
// fixed one keeps the line until the next run, which is the proof.
func (u SuiteStatus) bugsLine() string {
	var said []string
	fixed := false
	for _, bug := range u.Bugs {
		switch {
		case bug.ID == "":
			said = append(said, "unfiled")
		case bug.Closed.IsZero():
			said = append(said, bug.ID)
		default:
			fixed = true
			said = append(said, fmt.Sprintf("fixed by %s (landed %s)", bug.ID, u.landed(bug.Closed)))
		}
	}
	line := strings.Join(said, ", ")
	if fixed {
		line += ", until the next run"
	}
	return line
}

// landed is when a bug was closed: the time of day when that is the day of the
// run, else with its date.
func (u SuiteStatus) landed(closed time.Time) string {
	closed = closed.UTC()
	if closed.Format("2006-01-02") == u.Day {
		return closed.Format("15:04Z")
	}
	return closed.Format("2006-01-02 15:04Z")
}

// suiteStatuses reads, for each of this host's rigs whose file says
// nightly_suite = true, the newest kept result of its suite. A rig whose result
// cannot be read is not a reason to refuse the rest of the report: it is left
// out. Nothing is written.
func (s Status) suiteStatuses(ctx context.Context) []SuiteStatus {
	if s.Suites == nil || s.Rules == nil {
		return nil
	}
	names := make([]string, 0, len(s.Rigs))
	for name := range s.Rigs {
		names = append(names, name)
	}
	sort.Strings(names)
	today := s.now().UTC().Truncate(24 * time.Hour)
	var out []SuiteStatus
	for _, name := range names {
		rules, err := s.Rules.EpicRequirements(ctx, name)
		if err != nil || !rules.NightlySuite {
			continue
		}
		latest, kept, err := s.Suites.LatestSuite(ctx, name)
		if err != nil {
			continue
		}
		one := SuiteStatus{Rig: name, Kept: kept}
		if kept {
			one.Day, one.Sha = latest.Day, latest.Result.Sha
			one.Failing = len(latest.Result.Failing) + len(latest.Result.Unnamed)
			if one.SetAside = len(latest.Result.SetAsideForClock); one.SetAside > 0 {
				one.SetAsideHost = latest.Result.Host
				if latest.Result.ClockSteps != nil {
					one.ClockSteps = latest.Result.ClockSteps.Count
				}
			}
			if !latest.Result.Passed && one.Failing == 0 && (one.SetAside == 0 || len(latest.Result.SkippedForLoad) > 0) {
				one.Failing = 1
			}
			if day, err := time.Parse("2006-01-02", latest.Day); err == nil {
				one.DaysAgo = int(today.Sub(day) / (24 * time.Hour))
			}
			onSuiteHost := rules.SuiteEvery > 0 && rules.SuiteHost != ""
			one.NotDue = onSuiteHost && s.now().Sub(latest.Began()) <= rules.SuiteEvery
			one.MainUnchanged = s.suiteMainUnchanged(ctx, s.Rigs[name], rules, latest)
			one.Bugs = s.suiteBugs(ctx, rules.SuiteEpic, latest.Day, latest.Result)
		}
		out = append(out, one)
	}
	return out
}

// suiteMainUnchanged says whether a rig that runs its suite on a suite host has
// had no suite since its newest result because main has not moved: its head, as
// the checkout has it, is the result's sha. The suite host runs only when main
// has moved and suite_every has passed, so only then is an old result no
// lateness. A rig on the home's nightly run, no head to read, or one that
// cannot be read, is not said to be unchanged.
func (s Status) suiteMainUnchanged(ctx context.Context, dir string, rules domain.EpicRequirements, latest SuiteRecord) bool {
	if s.SuiteHeads == nil || dir == "" || rules.SuiteEvery <= 0 || rules.SuiteHost == "" || latest.Result.Sha == "" {
		return false
	}
	head, err := s.SuiteHeads.CommitOf(ctx, dir, "origin/HEAD")
	return err == nil && head.Commit == latest.Result.Sha
}

// suiteBugs says, for each file the result says failed and in the order the
// files are, where its bug stands under the suite epic: open, closed since the
// run began, or not filed. A suite epic that is not named or cannot be read
// says nothing of any.
func (s Status) suiteBugs(ctx context.Context, epic, day string, result SuiteResult) []SuiteBug {
	epic = strings.TrimSpace(epic)
	if epic == "" || len(result.Failing) == 0 {
		return nil
	}
	since := suiteStarted(day, result)
	detail, err := s.suiteEpicSince(ctx, epic, since)
	if err != nil {
		return nil
	}
	bugs := make([]SuiteBug, 0, len(result.Failing))
	for _, file := range result.Failing {
		if story, open := openSuiteBug(detail, file.File); open {
			bugs = append(bugs, SuiteBug{ID: story.Story.ID})
		} else if story, fixed := fixedSuiteBug(detail, file.File, since); fixed {
			bugs = append(bugs, SuiteBug{ID: story.Story.ID, Closed: story.ClosedAt})
		} else {
			bugs = append(bugs, SuiteBug{})
		}
	}
	return bugs
}

// suiteEpicSince reads the suite epic as far as suiteBugs looks at it: its
// stories that are not closed, and its suite bugs closed at since or later. Each
// is a bounded read, since a suite epic outgrows what the tracker lists whole
// and ShowEpic refuses it (mw-9igxnek, as mw-gq6.1934 for mw suite --file). A
// tracker that cannot list closed beads by label is an error, so that no file
// is called unfiled for want of the bug that fixed it.
func (s Status) suiteEpicSince(ctx context.Context, epic string, since time.Time) (EpicDetail, error) {
	detail, err := s.Tracker.ShowEpicUnfinished(ctx, epic)
	if err != nil {
		return EpicDetail{}, err
	}
	tracker := s.Tracker
	if read, wrapped := tracker.(snapshotRead); wrapped {
		// The snapshot answers only the reads it was taken for; this one goes
		// to the tracker, as every other read does.
		tracker = read.WorkTracker
	}
	closedCards, offered := tracker.(ClosedTodoCards)
	if !offered {
		return EpicDetail{}, fmt.Errorf("the tracker cannot list the closed beads labelled %s", LabelSuite)
	}
	closed, err := closedCards.ClosedWithLabel(ctx, LabelSuite, since)
	if err != nil {
		return EpicDetail{}, err
	}
	for _, story := range closed {
		if story.EpicID == epic {
			detail.Stories = append(detail.Stories, story)
		}
	}
	return detail, nil
}

// suiteStarted is when the run began: the result's own start, else the start of
// the day it is kept under.
func suiteStarted(day string, result SuiteResult) time.Time {
	if at, err := time.Parse(time.RFC3339, result.Started); err == nil {
		return at
	}
	at, _ := time.Parse("2006-01-02", day)
	return at
}

// writeSuite prints the SUITE section: a line for each rig, left out when the
// report holds none.
func (r StatusReport) writeSuite(b *strings.Builder) {
	if len(r.Suites) == 0 && len(r.NightlyOn) == 0 {
		return
	}
	clip(b, SuiteHeading)
	for _, run := range r.NightlyOn {
		wrapInto(b, "  ", run.Line())
	}
	for _, one := range r.Suites {
		wrapInto(b, "  ", one.Line())
	}
	b.WriteString("\n")
}

// Line is the line printed for a nightly run handed to another host: "suite
// lampas on cloud9".
func (r NightlyRun) Line() string { return fmt.Sprintf("%s %s on %s", r.Kind, r.Rig, r.Host) }

// nightlyRuns reads, for each of this host's rigs whose file says nightly_suite
// or timing_tests, whether the home handed that nightly run to another host and
// it is still under way (mw-gq6.1617). A rig whose rules or claim cannot be read
// is left out. Nothing is written.
func (s Status) nightlyRuns(ctx context.Context) []NightlyRun {
	if s.Notes == nil || s.Rules == nil {
		return nil
	}
	names := make([]string, 0, len(s.Rigs))
	for name := range s.Rigs {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []NightlyRun
	for _, name := range names {
		rules, err := s.Rules.EpicRequirements(ctx, name)
		if err != nil {
			continue
		}
		for _, kind := range []string{NightlySuiteKind, NightlyTimingKind} {
			if kind == NightlySuiteKind && !rules.NightlySuite || kind == NightlyTimingKind && len(rules.TimingTests) == 0 {
				continue
			}
			if host, running := NightlyRunsOn(ctx, s.Notes, kind, name, s.now()); running {
				out = append(out, NightlyRun{Kind: kind, Rig: name, Host: host})
			}
		}
	}
	return out
}
