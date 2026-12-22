package rig

import (
	"context"
	"strconv"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
)

var _ application.BranchAddedLines = (*Worktrees)(nil)

// AddedLines implements application.BranchAddedLines: the lines `git diff -U0`
// finds added, from the merge base of base and branch to branch, each with its
// number in the file at branch's tip. A line removed or left as context is not
// one, and a branch the rig does not have has added none.
func (w *Worktrees) AddedLines(ctx context.Context, rigDir, base, branch string) ([]application.AddedLine, error) {
	added, _, err := w.branchDiffLines(ctx, rigDir, base, branch)
	return added, err
}

// RemovedLines implements application.BranchAddedLines: the lines the same diff
// finds removed, each with its number in the file as the merge base had it
// (mw-gq6.2110). A line added or left as context is not one, and a branch the rig
// does not have has removed none.
func (w *Worktrees) RemovedLines(ctx context.Context, rigDir, base, branch string) ([]application.RemovedLine, error) {
	_, removed, err := w.branchDiffLines(ctx, rigDir, base, branch)
	return removed, err
}

// branchDiffLines reads the lines the diff from the merge base of base and
// branch to branch adds and removes.
func (w *Worktrees) branchDiffLines(ctx context.Context, rigDir, base, branch string) ([]application.AddedLine, []application.RemovedLine, error) {
	if _, err := w.git(ctx, rigDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil, nil, nil
	}
	out, err := w.git(ctx, rigDir, "diff", "-U0", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/",
		base+"..."+branch, "--")
	if err != nil {
		return nil, nil, err
	}
	var added []application.AddedLine
	var removed []application.RemovedLine
	var path, oldPath string
	number, oldNumber := 0, 0
	inHunk := false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHunk = false
		case !inHunk && strings.HasPrefix(line, "--- "):
			oldPath, _ = diffHeaderPath(line, "--- ", "a/")
		case !inHunk && strings.HasPrefix(line, "+++ "):
			path = ""
			path, _ = diffHeaderPath(line, "+++ ", "b/")
		case strings.HasPrefix(line, "@@"):
			inHunk = true
			number = hunkStart(line, " +")
			oldNumber = hunkStart(line, " -")
		case inHunk && strings.HasPrefix(line, "+"):
			added = append(added, application.AddedLine{Path: path, Number: number, Text: line[1:]})
			number++
		case inHunk && strings.HasPrefix(line, "-"):
			removed = append(removed, application.RemovedLine{Path: oldPath, Number: oldNumber, Text: line[1:]})
			oldNumber++
		}
	}
	return added, removed, nil
}

// diffHeaderPath is the file a "--- a/<path>" or "+++ b/<path>" line of a git
// diff names: marker is "--- " or "+++ ", prefix the "a/" or "b/" the diff was
// asked to put before it. Git quotes a path holding a non-ASCII or special
// character as a C string ("b/\303\251.go") and ends one holding a space with
// a tab; both are undone here. A header that names no file ("/dev/null") gives
// "" and false.
func diffHeaderPath(line, marker, prefix string) (string, bool) {
	name, ok := strings.CutPrefix(line, marker)
	if !ok {
		return "", false
	}
	if strings.HasPrefix(name, `"`) {
		unquoted, err := strconv.Unquote(name)
		if err != nil {
			return "", false
		}
		name = unquoted
	} else {
		name = strings.TrimSuffix(name, "\t")
	}
	return strings.CutPrefix(name, prefix)
}

// hunkStart is the first line a hunk header's side covers: with sign " +" the c
// of "@@ -a,b +c,d @@" (the new side), with " -" the a (the old side).
func hunkStart(header, sign string) int {
	_, rest, _ := strings.Cut(header, sign)
	field, _, _ := strings.Cut(rest, " ")
	start, _, _ := strings.Cut(field, ",")
	n, err := strconv.Atoi(start)
	if err != nil {
		return 0
	}
	return n
}
