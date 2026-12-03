package application

import (
	"context"
	"fmt"
	"sort"

	"github.com/Jonathan-A-White/millwright/domain"
)

// CommitDiffs is a BranchChanges that can also say what one commit changed and
// read a file as a revision held it; Next asserts for it, and a Changes without
// it counts every commit as the session's (mw-gq6.1821).
type CommitDiffs interface {
	// CommitFiles is the files commit hash changes against its parent.
	CommitFiles(ctx context.Context, rigDir, hash string) ([]string, error)

	// ReadFileAt reports the file at path as revision rev (a commit, or hash^ for
	// its parent) held it; found is false when rev has no such file.
	ReadFileAt(ctx context.Context, rigDir, rev, path string) (data []byte, found bool, err error)
}

// countedCommits is commits the session made, newest first, left out those that
// do not make a closing comment written before them old: a commit of nothing but
// generated files (generatedOnly). Reads of what a commit changed are made from
// the newest back and stop at the first commit that counts, so a branch of many
// commits is read in one or two.
func (n Next) countedCommits(ctx context.Context, c *closeOut, report *NextReport, commits []Commit) []Commit {
	sort.SliceStable(commits, func(i, j int) bool { return commits[i].Committed.After(commits[j].Committed) })
	diffs, ok := n.Changes.(CommitDiffs)
	if !ok {
		return commits
	}
	var generated []domain.RegeneratedFiles
	if n.Rules != nil {
		rules, _, err := n.landingRequirements(ctx, c.path.Rig)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the regenerated files of %s could not be read: %v", c.path.Rig, err))
		}
		generated = rules.RegeneratedFiles
	}
	for i, commit := range commits {
		if !n.generatedOnly(ctx, c, report, diffs, generated, commit) {
			return commits[i:]
		}
	}
	return nil
}

// generatedOnly is whether commit changes files and nothing but generated ones:
// each matches a regenerated_files entry of the rig, or is a document whose
// text outside its table of contents is as it was. A commit that cannot be read
// is not one: the guard is a net, and what it cannot see it counts.
func (n Next) generatedOnly(ctx context.Context, c *closeOut, report *NextReport, diffs CommitDiffs, generated []domain.RegeneratedFiles, commit Commit) bool {
	files, err := diffs.CommitFiles(ctx, c.rigDir, commit.Hash)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the files of commit %s could not be read: %v", commit.Hash, err))
		return false
	}
	if len(files) == 0 {
		return false
	}
	for _, file := range files {
		if regeneratedBy(generated, file) {
			continue
		}
		if tocLeftAlone(file) || !n.onlyTocChanged(ctx, c, report, diffs, commit.Hash, file) {
			return false
		}
	}
	return true
}

// regeneratedBy is whether one of the rig's regenerated_files entries lists file.
func regeneratedBy(entries []domain.RegeneratedFiles, file string) bool {
	for _, entry := range entries {
		if entry.Matches(file) {
			return true
		}
	}
	return false
}

// onlyTocChanged is whether commit leaves file's text outside its table of
// contents as its parent held it; a file one of them lacks, or that cannot be
// read, is not.
func (n Next) onlyTocChanged(ctx context.Context, c *closeOut, report *NextReport, diffs CommitDiffs, hash, file string) bool {
	after, found, err := diffs.ReadFileAt(ctx, c.rigDir, hash, file)
	if err == nil && found {
		var before []byte
		if before, found, err = diffs.ReadFileAt(ctx, c.rigDir, hash+"^", file); err == nil && found {
			return domain.WithoutToc(string(before)) == domain.WithoutToc(string(after))
		}
	}
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s as commit %s changed it could not be read: %v", file, hash, err))
	}
	return false
}
