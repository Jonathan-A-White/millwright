package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// changelogWhy runs the rig's changelog_check on story s's What's new line as
// the batch will write it, before s is merged, and says why s must be set aside
// when the check refuses it; it is empty when the line passes, or when the check
// was not run. A story's own close-out ran the check on the line it then had
// (mw-gq6.1610), but the line is the newest What's new comment read at landing,
// and a comment added after the story was queued is first met here: written into
// the batch it would turn the batch's tests red, held for the green stories with
// it (mw-gq6.1745). A check that could not be run is a note and the story goes on: the batch's
// own tests stand after it.
func (b BatchLand) changelogWhy(ctx context.Context, rigDir string, s BatchStory, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) string {
	// A line that cannot be read is one story's trouble too, and holds none of the
	// others (mw-qqxlwm3.5).
	if why := b.changelogUnreadableWhy(ctx, rigDir, s, rules, report, nr); why != "" {
		return why
	}
	if rules.ChangelogCheck == "" || len(versionFilesOn(rules, report.Target)) == 0 || len(rules.ChangelogFiles) == 0 || s.OnTarget {
		return ""
	}
	if why, done := report.changelogChecked[s.ID]; done {
		return why
	}
	if report.changelogChecked == nil {
		report.changelogChecked = map[string]string{}
	}
	report.changelogChecked[s.ID] = ""
	c := b.storyCloseOut(s, rigDir)
	// The branch as the origin has it: a story queued on another host has none
	// here of its own.
	c.branch = s.Branch
	refusal, refused := b.Next.changelogCheckRefusal(ctx, c, nr, report.Base)
	switch {
	case !refused:
		return ""
	case refusal.Reason != ReasonTestsFail:
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %s", s.ID, refusal.Why))
		return ""
	}
	report.changelogChecked[s.ID] = refusal.Why
	return refusal.Why
}

// changelogReads are the What's new entries read before the stories were merged,
// kept for the version raise, and why a story's could not be read, which sets it
// aside.
type changelogReads struct {
	entries map[string]domain.ChangelogEntry
	unread  map[string]string
}

// putIn sets m[id] = v, making m when it is nil.
func putIn[V any](m map[string]V, id string, v V) map[string]V {
	if m == nil {
		m = map[string]V{}
	}
	m[id] = v
	return m
}

// changelogUnreadableWhy reads story s's What's new entry, as the version raise
// will write it, before s is merged, and says why s must be set aside when its
// comments cannot be read; it is empty when they can, or when the batch writes no
// entry for s. The batch is not held for it: it lands without s, which stays
// queued with a note for the next batch to try again (mw-qqxlwm3.5). What is read
// is kept for raiseVersion, which reads nothing again.
func (b BatchLand) changelogUnreadableWhy(ctx context.Context, rigDir string, s BatchStory, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) string {
	if len(versionFilesOn(rules, report.Target)) == 0 || len(rules.ChangelogFiles) == 0 || s.OnTarget {
		return ""
	}
	if why, unread := report.changelogRead.unread[s.ID]; unread {
		return why
	}
	if _, read := report.changelogRead.entries[s.ID]; read {
		return ""
	}
	entry, err := b.Next.changelogEntry(ctx, b.storyCloseOut(s, rigDir), nr)
	if err != nil {
		why := fmt.Sprintf("its What's new line could not be read: %v", err)
		report.changelogRead.unread = putIn(report.changelogRead.unread, s.ID, why)
		return why
	}
	report.changelogRead.entries = putIn(report.changelogRead.entries, s.ID, entry)
	return ""
}

// changelogEntryOf is story s's What's new entry: the one read before it was
// merged (changelogUnreadableWhy), or read now when it was not, as for a story
// the fixer merged.
func (b BatchLand) changelogEntryOf(ctx context.Context, rigDir string, s BatchStory, report *BatchReport, nr *NextReport) (domain.ChangelogEntry, error) {
	if entry, read := report.changelogRead.entries[s.ID]; read {
		return entry, nil
	}
	return b.Next.changelogEntry(ctx, b.storyCloseOut(s, rigDir), nr)
}
