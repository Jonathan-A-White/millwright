package application

import (
	"context"
	"fmt"
	"strings"
)

// TocCommitter is a Changes that can also mend the tables of contents of docs in
// a story's worktree and commit them there, as one commit on the story's branch
// (mw-gq6.1358); Next asserts for it, and a Changes without it fixes nothing, so
// a stale table is refused as it was.
type TocCommitter interface {
	// CommitToc writes the table of each of files, relative to the worktree's
	// root, as mw toc fix does, and commits them, and nothing else, under
	// message. It is an error when a file cannot be mended or nothing changes.
	CommitToc(ctx context.Context, worktree string, files []string, message string) error
}

// tocFixSuffix ends the subject of the commit mw makes of a story's tables of
// contents, after the paths: '<paths>: table of contents (mw toc fix, <story>)'.
const tocFixSuffix = ": table of contents (mw toc fix, "

// tocFixMessage is the message of the commit mw makes of files' tables of contents.
func tocFixMessage(files []string, story string) string {
	return strings.Join(files, ", ") + tocFixSuffix + story + ")"
}

// isTocFixCommit is whether message is mw's own commit of this story's tables of
// contents: its diff is only the table lines mw toc fix wrote, so it does not
// make a closing comment written before it old.
func isTocFixCommit(message, story string) bool {
	subject, _, _ := strings.Cut(message, "\n")
	return strings.HasSuffix(subject, tocFixSuffix+story+")") && strings.Contains(subject, tocFixSuffix)
}

// fixTocs mends the tables of contents of stale in the story's worktree and
// commits them on its branch, and says so in a note. It is whether the docs are
// now current; one that cannot be mended leaves the refusal as it was, with the
// reason in a note.
func (n Next) fixTocs(ctx context.Context, c *closeOut, report *NextReport, stale []string) bool {
	committer, ok := n.Changes.(TocCommitter)
	if !ok || c.worktree == "" {
		return false
	}
	if err := committer.CommitToc(ctx, c.worktree, stale, tocFixMessage(stale, c.id)); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("mw toc fix of %s could not be made and committed: %v", strings.Join(stale, ", "), err))
		return false
	}
	if again := n.staleTocDocs(ctx, c, &NextReport{}); len(again) > 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("mw toc fix was committed for %s, but %s still has a stale table of contents", c.id, strings.Join(again, ", ")))
		return false
	}
	report.Notes = append(report.Notes, fmt.Sprintf("fixed the table of contents of %s and committed it", strings.Join(stale, ", ")))
	return true
}
