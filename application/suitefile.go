package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The labels a bug found by the whole suite carries: bug, as every bug filed by
// hand does, and suite, which the guard against a second bug for the same file
// looks for.
const (
	LabelBug   = "bug"
	LabelSuite = "suite"
)

// flakyOnMain is what a flaky file's bug title says of it after the file's name.
const flakyOnMain = " is flaky on main"

// SuiteFoundBy ends the description of every bug the whole suite files.
const SuiteFoundBy = "Found by the nightly whole suite (mw suite); no story's gate ran this file."

// SuiteFiled is what --file did with one failing file: the bead it is on and
// whether the bead was filed for it now (New) or already open, and was written
// on instead.
type SuiteFiled struct {
	ID   string
	File string
	New  bool
	// Mended, when it is set, says the file was filed as nothing: it passed alone
	// at a main that had moved on since the run (mw-gq6.1654). ID is then empty.
	Mended string
	// Notes are what could not be done after the bead was filed.
	Notes []string
}

// SuiteAgain is what a filer runs a failing file alone at the rig's main as it
// is now with, when main has moved on since the suite ran: the head of the
// rig's origin and the file run alone there (Suite is it).
type SuiteAgain interface {
	// Head is the commit at the head of the rig's origin's default branch now.
	Head(ctx context.Context, rig string) (string, error)
	// Alone runs file alone at that head and says how it went.
	Alone(ctx context.Context, rig, file string) (SpecRecheck, error)
}

// SuiteFiler is what mw suite --file does after a run: one held bug under the
// rig's suite_epic for each failing file, a dated comment instead for a file
// that already has an open one, and one mail to the Mayor.
type SuiteFiler struct {
	Tracker WorkTracker
	Rules   EpicRules
	Mailbox Mailbox
	Host    string
	// Again, when it is set, is how a file that is not flaky is run alone once
	// more at the rig's main when main is no longer the sha the suite ran at,
	// before a new bug is filed for it: a file that passes there is filed as
	// nothing (mw-gq6.1654). nil files every failing file as it stands.
	Again SuiteAgain
}

// Epic is the rig's suite_epic, or the refusal that it names none. It reads
// nothing but the rig's epic rules, so that a run can be refused before it
// starts.
func (f SuiteFiler) Epic(ctx context.Context, rig string) (string, error) {
	if f.Rules == nil {
		return "", fmt.Errorf("--file needs to know the rig's suite_epic, and no epic rules were given")
	}
	rules, err := f.Rules.EpicRequirements(ctx, rig)
	if err != nil {
		return "", fmt.Errorf("reading what the rig %s requires of its epics: %w", rig, err)
	}
	if strings.TrimSpace(rules.SuiteEpic) == "" {
		return "", fmt.Errorf("the rig %s has no suite_epic in its rules file in the vault: --file has no epic to file the failing files under", rig)
	}
	return strings.TrimSpace(rules.SuiteEpic), nil
}

// onSuiteHost says whether this run is the suite host's own, for a rig that
// names suite_every and suite_host: it runs four times a day and so draws four
// times the flakes and four mails, which two dampers hold back (mw-t5shinh.15).
// A rig whose rules cannot be read is not damped.
func (f SuiteFiler) onSuiteHost(ctx context.Context, rig string) bool {
	if f.Rules == nil || f.Host == "" {
		return false
	}
	rules, err := f.Rules.EpicRequirements(ctx, rig)
	return err == nil && rules.SuiteEvery > 0 && rules.SuiteHost == f.Host
}

// File writes down what report found, under epic: for each failing file the
// bead that holds it, and then the one mail to the Mayor. A file that could not
// be filed does not stop the others; its failure comes back with what was done.
//
// A run on the rig's suite host files no new bug for a file that passed when run
// alone (the result still records it flaky; an open bug for it is commented on
// as always), and sends no mail when it filed nothing new and failed at nothing.
func (f SuiteFiler) File(ctx context.Context, epic string, report SuiteReport) ([]SuiteFiled, error) {
	result := report.Result
	damped := f.onSuiteHost(ctx, result.Rig)
	var filed []SuiteFiled
	var failures []string
	if len(result.Failing) > 0 {
		// Only the epic's stories that are not closed: a suite epic outgrows
		// what the tracker lists whole, and openSuiteBug looks at none that is
		// closed (mw-gq6.1934).
		detail, err := f.Tracker.ShowEpicUnfinished(ctx, epic)
		if err != nil {
			return nil, fmt.Errorf("reading the suite epic %s: %w", epic, err)
		}
		for _, file := range result.Failing {
			if file.Void {
				// A run alone that ran no test is the tooling's fault: no bug of the file.
				continue
			}
			if _, open := openSuiteBug(detail, file.File); damped && file.Flaky && !open {
				continue
			}
			one, err := f.fileOne(ctx, detail, report, file)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", file.File, err))
				continue
			}
			filed = append(filed, one)
		}
	}

	if !damped || len(failures) > 0 || filedNew(filed) {
		if _, err := f.Mailbox.Send(ctx, suiteMail(f.Host, report, filed, failures)); err != nil {
			failures = append(failures, fmt.Sprintf("the mail to %s could not be sent: %v", MayorMailbox, err))
		}
	}
	if len(failures) > 0 {
		return filed, fmt.Errorf("mw suite --file did not finish:\n  %s", strings.Join(failures, "\n  "))
	}
	return filed, nil
}

// filedNew says whether any of filed is a bug filed now.
func filedNew(filed []SuiteFiled) bool {
	for _, one := range filed {
		if one.New {
			return true
		}
	}
	return false
}

// fileOne puts one failing file on a bead: the open one that already names it,
// or a new held bug.
func (f SuiteFiler) fileOne(ctx context.Context, epic EpicDetail, report SuiteReport, file SuiteFile) (SuiteFiled, error) {
	if story, open := openSuiteBug(epic, file.File); open {
		if err := f.Tracker.CommentOnStory(ctx, story.Story.ID, suiteComment(report, file)); err != nil {
			return SuiteFiled{}, fmt.Errorf("commenting on %s: %w", story.Story.ID, err)
		}
		return SuiteFiled{ID: story.Story.ID, File: file.File}, nil
	}

	movedTo, notes := f.movedOn(ctx, report, file)
	if movedTo.passed {
		return SuiteFiled{File: file.File, Mended: fmt.Sprintf("passed at %s (main moved since %s), not filed", short(movedTo.sha), short(report.Result.Sha))}, nil
	}

	// The bug takes its path from the epic as a hand-filed story does: the
	// epic's seven keys copied on, and the file it is about as its own.
	path := epic.Defaults
	path.Files = file.File
	story := NewStory{
		EpicID:      epic.ID,
		Title:       suiteBugTitle(report.Result.Rig, file),
		Description: suiteBugDescription(report, file, movedTo),
		Acceptance:  fmt.Sprintf("1. %s passes on main 5 runs in a row (a shell loop, uptime beside each). 2. The rig's gate passes.\n3. Sweep: none, because the nightly whole suite (mw suite) already runs every file of the rig and found this one.", file.File),
		Overrides:   path,
		Labels:      []string{LabelBug, LabelSuite},
	}
	// A suite epic that is closed has said where its open work moved (mw-gq6.1982).
	UnderOpenParent(ctx, f.Tracker, &story)
	id, err := f.Tracker.CreateStory(ctx, story)
	if err != nil {
		return SuiteFiled{}, fmt.Errorf("filing the bug: %w", err)
	}
	// The epic's last story waits on the new bug, as it does on a Tester's
	// (mw-gq6.498); a failure of that is no failure of the filing.
	_, demoNotes := KeepDemoLast(ctx, f.Tracker, f.Rules, report.Result.Rig, epic.ID, id)
	return SuiteFiled{ID: id, File: file.File, New: true, Notes: append(notes, demoNotes...)}, nil
}

// atMain is what running a file alone at a main that moved on says: the head it
// ran at (empty when it did not run), whether the file passed there with no test
// skipped, the tests a pass that skipped some skipped, and why a run that failed
// said nothing of the file (SpecRecheck.Void).
type atMain struct {
	sha     string
	passed  bool
	skipped int
	void    string
}

// movedOn runs a file that is not flaky alone at the rig's origin's main when
// main is no longer the sha the suite ran at (mw-gq6.1654), the same run alone
// that a suite bug's recheck makes. A main that has not moved is not run again;
// a flaky file is not either, for one more pass says nothing of a flake. A head
// that cannot be read or a run that cannot be made files the bug as it stands,
// with a note saying so.
func (f SuiteFiler) movedOn(ctx context.Context, report SuiteReport, file SuiteFile) (atMain, []string) {
	rig := report.Result.Rig
	if f.Again == nil || file.Flaky {
		return atMain{}, nil
	}
	head, err := f.Again.Head(ctx, rig)
	if err != nil {
		return atMain{}, []string{fmt.Sprintf("the head of %s's main could not be read to see whether it moved: %v", rig, err)}
	}
	if head == "" || head == report.Result.Sha {
		return atMain{}, nil
	}
	again, err := f.Again.Alone(ctx, rig, file.File)
	if err != nil {
		return atMain{}, []string{fmt.Sprintf("main moved to %s since %s but %s could not be run alone there: %v", short(head), short(report.Result.Sha), file.File, err)}
	}
	if again.Sha == "" {
		again.Sha = head
	}
	// A pass that skipped tests may have skipped the failing ones (a real-data test
	// that waits on an environment variable): it is no proof the file mended, so
	// the bug is filed as it stands (mw-gq6.2096).
	there := atMain{sha: again.Sha, passed: again.Passed && again.Skipped == 0, void: again.Void}
	if again.Passed {
		there.skipped = again.Skipped
	}
	if there.void != "" {
		// The test never ran there: the bug is filed as it stands (mw-gq6.2332).
		return there, []string{fmt.Sprintf("main moved to %s since %s but the run alone there could not say: %s", short(there.sha), short(report.Result.Sha), there.void)}
	}
	return there, nil
}

// openSuiteBug is the open bead under the suite epic that holds file's failure:
// the one a run's failure of the file is written on, and the one mw status names
// beside the failing count (fixedSuiteBug is the one it names when that has been
// closed). It is the bead labelled suite whose title names file or, failing
// that, a story that is open, held or in progress and whose files key names file
// as one of its entries, as the one that folded several per-file bugs into one
// fix does (mw-gq6.1548).
func openSuiteBug(epic EpicDetail, file string) (StoryDetail, bool) {
	for _, story := range epic.Stories {
		if story.Status != StatusClosed && carriesAny(story.Labels, []string{LabelSuite}) && namesFile(story.Story.Title, file) {
			return story, true
		}
	}
	for _, story := range epic.Stories {
		if !story.IsEpic && story.Status != StatusClosed && filesKeyNames(story.Merged().Files, file) {
			return story, true
		}
	}
	return StoryDetail{}, false
}

// filesKeyNames reports whether a files key lists file itself as one of its
// entries; a glob or a directory that covers it is not a story fixing it.
func filesKeyNames(files, file string) bool {
	return slices.Contains(domain.FileList(files), file)
}

// fixedSuiteBug is the bead under the suite epic, labelled suite, whose title
// names file and that was closed after since: the bug a run began before is
// mended by, until the next run says otherwise. When several were, the one
// closed last. A bead closed with no time recorded cannot be said to be after.
func fixedSuiteBug(epic EpicDetail, file string, since time.Time) (StoryDetail, bool) {
	var fixed StoryDetail
	found := false
	for _, story := range epic.Stories {
		if story.Status != StatusClosed || !carriesAny(story.Labels, []string{LabelSuite}) || !namesFile(story.Story.Title, file) {
			continue
		}
		if story.ClosedAt.After(since) && (!found || story.ClosedAt.After(fixed.ClosedAt)) {
			fixed, found = story, true
		}
	}
	return fixed, found
}

// namesFile reports whether a title names file as a word of its own, so that
// src/a.test.ts is not found in src/data.test.ts's bug.
func namesFile(title, file string) bool {
	for _, word := range strings.Fields(title) {
		if strings.Trim(word, ":,;.()") == file {
			return true
		}
	}
	return false
}

func suiteBugTitle(rig string, file SuiteFile) string {
	if file.Flaky {
		return fmt.Sprintf("[bug] %s main: %s%s (failed, then passed alone)", rig, file.File, flakyOnMain)
	}
	if file.AloneSkipped > 0 {
		return fmt.Sprintf("[bug] %s main: %s %s", rig, file.File, passedWithSkips(file.AloneSkipped))
	}
	return fmt.Sprintf("[bug] %s main: %s fails on main", rig, file.File)
}

// suiteHow says in a phrase how a file went.
func suiteHow(file SuiteFile) string {
	if file.Flaky {
		return "flaky (failed in the whole run, then passed alone)"
	}
	if file.AloneSkipped > 0 {
		return passedWithSkips(file.AloneSkipped) + " (no proof either way: a skipped test may be the one that failed)"
	}
	return "failed twice (in the whole run and again alone)"
}

func suiteDay(report SuiteReport) string {
	if len(report.Result.Started) >= len("2006-01-02") {
		return report.Result.Started[:len("2006-01-02")]
	}
	return report.Result.Started
}

// suiteBugDescription is the description of a new bug. movedTo, when its sha is
// not empty, is how the file's run alone went at the head main had moved on to:
// it failed there, passed with tests skipped, or could not say
// (mw-gq6.1654, mw-gq6.2297, mw-gq6.2332).
func suiteBugDescription(report SuiteReport, file SuiteFile, movedTo atMain) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s on %s main at %s: %s.\n\n", file.File, report.Result.Rig, report.Result.Sha, suiteHow(file))
	if movedTo.void != "" {
		fmt.Fprintf(&b, "Main moved on from %s (the run's sha) to %s; the run alone there could not say: %s\n\n", report.Result.Sha, movedTo.sha, movedTo.void)
	} else if movedTo.sha != "" {
		went := "failed there too"
		if movedTo.skipped > 0 {
			went = fmt.Sprintf("passed there, with %d %s skipped", movedTo.skipped, plural(movedTo.skipped, "test", "tests"))
		}
		fmt.Fprintf(&b, "Main moved on from %s (the run's sha) to %s; the file was run alone at %s as well and %s.\n\n", report.Result.Sha, movedTo.sha, movedTo.sha, went)
	}
	if file.Test != "" {
		fmt.Fprintf(&b, "First failing test: %s\n\n", file.Test)
	}
	if file.Error != "" {
		fmt.Fprintf(&b, "First error lines:\n%s\n\n", file.Error)
	}
	fmt.Fprintf(&b, "Main's sha: %s\n", report.Result.Sha)
	fmt.Fprintf(&b, "The day's log, in the vault: %s\n\n", report.LogPath)
	if said := report.Result.ClockSteps.Said(); said != "" {
		b.WriteString(said + "\n\n")
	}
	b.WriteString(SuiteFoundBy)
	return b.String()
}

func suiteComment(report SuiteReport, file SuiteFile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Suite %s: %s again on main at %s, %s.", suiteDay(report), file.File, report.Result.Sha, suiteHow(file))
	if file.Error != "" {
		fmt.Fprintf(&b, "\nFirst error lines:\n%s", file.Error)
	}
	fmt.Fprintf(&b, "\nThe day's log, in the vault: %s", report.LogPath)
	if said := report.Result.ClockSteps.Said(); said != "" {
		b.WriteString("\n" + said)
	}
	return b.String()
}

// suiteMail is the one mail to the Mayor: the subject says how many files
// failed, the body names each bead with its file and whether it is new.
func suiteMail(host string, report SuiteReport, filed []SuiteFiled, failures []string) NewMessage {
	result := report.Result
	failing := len(result.Failing) + len(result.Unnamed) + len(result.SkippedForLoad)
	subject := fmt.Sprintf("Suite: %s main %s: all pass", result.Rig, short(result.Sha))
	if failing > 0 {
		subject = fmt.Sprintf("Suite: %s main %s: %d failing", result.Rig, short(result.Sha), failing)
	}
	aside := len(result.SetAsideForClock)
	if aside > 0 {
		subject = fmt.Sprintf("Suite: %s main %s: %d set aside for the clock", result.Rig, short(result.Sha), aside)
		if failing > 0 {
			subject = fmt.Sprintf("Suite: %s main %s: %d failing, %d set aside for the clock", result.Rig, short(result.Sha), failing, aside)
		}
	}

	var b strings.Builder
	if failing == 0 && aside == 0 {
		fmt.Fprintf(&b, "The whole suite of %s passed on main at %s.\n", result.Rig, result.Sha)
	}
	for _, one := range filed {
		if one.Mended != "" {
			fmt.Fprintf(&b, "%s  %s\n", one.File, one.Mended)
			continue
		}
		how := "commented (an open bead already names the file)"
		if one.New {
			how = "new, held"
		}
		fmt.Fprintf(&b, "%s  %s  %s\n", one.ID, one.File, how)
		for _, note := range one.Notes {
			fmt.Fprintf(&b, "  %s\n", note)
		}
	}
	for _, file := range result.Failing {
		if file.Void {
			fmt.Fprintf(&b, "recheck void  %s  not filed, the tooling's fault: %s\n", file.File, strings.TrimPrefix(file.Alone, "recheck void: "))
		}
	}
	for _, said := range result.Unnamed {
		fmt.Fprintf(&b, "no file  %s\n", said)
	}
	for _, skipped := range result.SkippedForLoad {
		fmt.Fprintf(&b, "%s\n", skipped)
	}
	if said := result.SetAsideSaid(); said != "" {
		fmt.Fprintf(&b, "%s\n", said)
	}
	for _, note := range result.Notes {
		fmt.Fprintf(&b, "note  %s\n", note)
	}
	for _, failure := range failures {
		fmt.Fprintf(&b, "not filed  %s\n", failure)
	}
	if said := result.ClockSteps.Said(); said != "" {
		fmt.Fprintf(&b, "%s\n", said)
	}
	if report.LogPath != "" {
		fmt.Fprintf(&b, "\nThe day's log, in the vault: %s\n", report.LogPath)
	}
	return NewMessage{From: SeatIdentity(MwSeat, host), To: MayorMailbox, Subject: subject, Body: b.String()}
}

// oneTestFile is a files key that is a single test file and nothing else.
var oneTestFile = regexp.MustCompile("^" + testFileName.String() + "$")

// suiteSpec is the one spec a nightly-suite bug names: the story carries
// LabelSuite and its files key (files, the story's path's) is exactly one test
// file, no glob and no list. Any other story is never re-run first, nor is a
// flaky file's bug, which one pass on main does not fix: its acceptance is five
// in a row.
func suiteSpec(detail StoryDetail, files string) (string, bool) {
	files = strings.TrimSpace(files)
	if !carriesAny(detail.Labels, []string{LabelSuite}) || !oneTestFile.MatchString(files) ||
		strings.Contains(detail.Story.Title, files+flakyOnMain) {
		return "", false
	}
	return files, true
}
