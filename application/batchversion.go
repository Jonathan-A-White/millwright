package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// raiseVersion raises the version once for the batch as merged in the landing
// worktree dir, with one changelog entry for each story, as the gate on it is to
// find it. It reports whether the batch goes on; when it does not, Held says why.
func (b BatchLand) raiseVersion(ctx context.Context, dir, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) bool {
	n := b.Next
	// A batch every branch of which was on the target already brings nothing
	// new: no version is raised for it and no What's new line written.
	// Nor is either for a batch on an epic branch (versionFilesOn).
	if files := versionFilesOn(rules, report.Target); len(files) > 0 && !report.allOnTarget() {
		bump := VersionBump{Files: files, Before: report.Base, Branch: "HEAD", StoryID: report.Label()}
		for _, s := range report.Merged {
			// One story of the batch asking for the minor raises it for all.
			if s.path.Bump == domain.BumpMinor && !s.OnTarget {
				bump.Minor = true
			}
		}
		if len(rules.ChangelogFiles) > 0 {
			bump.Changelog = rules.ChangelogFiles
			for _, s := range report.Merged {
				if s.OnTarget {
					report.Notes = append(report.Notes, fmt.Sprintf("%s was on %s already, so its What's new line is not written again", s.ID, report.Target))
					continue
				}
				entry, err := b.changelogEntryOf(ctx, rigDir, s, report, nr)
				if err != nil {
					report.Held = fmt.Sprintf("the changelog entry of %s could not be read: %v", s.ID, err)
					return false
				}
				if entry.Text != "" {
					bump.Entries = append(bump.Entries, entry)
				}
			}
		}
		bumped, err := n.Landing.BumpVersion(ctx, dir, bump)
		if err != nil {
			report.Held = fmt.Sprintf("the version of %s could not be raised: %v", report.Rig, err)
			return false
		}
		report.Version = bumped.Version
		report.versionCommit = bumped.Commit
		report.changelogFiles, report.changelogWritten = bump.Changelog, bump.Notes()
		report.writtenAfterFixer = report.Fixer != nil && report.Fixer.Started
		report.Notes = append(report.Notes, bumped.Tidied...)
	}
	return true
}

// noteFixerMerged writes the What's new line of each story the batch's fixer
// merged after it was set aside, under the version the batch already raised: the
// Version commit was made before the fixer ran, with the lines of the stories
// merged then, and a story the fixer merged afterwards would have none
// (mw-gq6.1826). Nothing is written for a batch that raised no version (the
// stories merged after it are then written by raiseVersion), or for a fixer that
// merged nothing. It reports false, with Held saying why, when a line cannot be
// read or written.
func (b BatchLand) noteFixerMerged(ctx context.Context, dir, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) bool {
	f := report.Fixer
	if f == nil || len(f.Merged) == 0 || len(report.changelogFiles) == 0 || len(rules.ChangelogFiles) == 0 {
		return true
	}
	bump := VersionBump{Files: versionFilesOn(rules, report.Target), Before: report.Base, Branch: "HEAD", StoryID: report.Label(), Changelog: rules.ChangelogFiles, NoRaise: true}
	for _, s := range report.Merged {
		if !s.ByFixer || s.OnTarget {
			continue
		}
		entry, err := b.Next.changelogEntry(ctx, b.storyCloseOut(s, rigDir), nr)
		if err != nil {
			report.Held = fmt.Sprintf("the changelog entry of %s could not be read: %v", s.ID, err)
			return false
		}
		if entry.Text != "" {
			bump.Entries = append(bump.Entries, entry)
		}
	}
	if len(bump.Notes()) == 0 {
		return true
	}
	noted, err := b.Next.Landing.BumpVersion(ctx, dir, bump)
	if err != nil {
		report.Held = fmt.Sprintf("the What's new lines of %s, merged by its fixer, could not be written: %v", strings.Join(f.Merged, ", "), err)
		return false
	}
	report.changelogWritten = append(report.changelogWritten, bump.Notes()...)
	report.writtenAfterFixer = true
	report.Notes = append(report.Notes, noted.Tidied...)
	return true
}
