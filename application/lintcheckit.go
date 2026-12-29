package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrNoSource is what SourceText.Contains answers for a directory that is not
// there: a rig with no src/ cannot say a label is on its screen.
var ErrNoSource = errors.New("no source directory")

// SourceText searches a rig's source. The real adapter is cmd/mw's
// sourceFiles, the fake a map in the tests.
type SourceText interface {
	// Contains is whether text, as a fixed string, is in any file under dir;
	// ErrNoSource when dir is not a directory.
	Contains(dir, text string) (bool, error)
	// ContainsInOrder is whether one file under dir holds every piece, each
	// after the one before; ErrNoSource when dir is not a directory.
	ContainsInOrder(dir string, pieces []string) (bool, error)
}

// LintCheckItBeads is what mw lint-checkit reads of the tracker.
type LintCheckItBeads = VerifyDeployBeads

// LintCheckIt is mw lint-checkit <bead> (mw-gq6.764): HOW TO CHECK IT steps
// quote the labels on the Governor's screen, and a label written from a guess
// is a step he cannot follow. It reads the newest HOW TO CHECK IT (a line that begins with the words) of the bead's
// comments, takes each label quoted in it ("..." or backticks) and looks for
// the label as a fixed string under the rig's src/. It also reads the closing
// comment's 'Found, not fixed:' lines for their origin and reach, which mw next
// files as labels (mw-gq6.2420). It writes nothing.
type LintCheckIt struct {
	Beads LintCheckItBeads
	Src   SourceText
	// Rigs are the rigs checked out on this host, by name.
	Rigs map[string]string
	// Dir, when set, is the checkout to search instead of the rig's: a
	// Builder's worktree holds the labels its story adds.
	Dir string
	Out io.Writer
}

// LintCheckItResult is the labels a HOW TO CHECK IT quotes and the ones the
// source lacks, and the finding lines that do not say both origin and reach.
type LintCheckItResult struct {
	Quoted, Missing []string
	// Skipped are the labels with no literal part to look for.
	Skipped []string
	// Unmarked are the finding lines that lack 'Origin:' or 'Reach:'.
	Unmarked []string
}

// Failed is whether a quoted label is not in the source or a finding line lacks
// its origin or reach.
func (r LintCheckItResult) Failed() bool { return len(r.Missing) > 0 || len(r.Unmarked) > 0 }

// Run lints one bead. The error is for a run that could not be made: no such
// bead, no rig checkout, no src/ to search; labels not found are in the result.
func (l LintCheckIt) Run(ctx context.Context, id string) (LintCheckItResult, error) {
	comments, err := l.Beads.StoriesComments(ctx, []string{id})
	if err != nil {
		return LintCheckItResult{}, fmt.Errorf("mw lint-checkit: reading the comments of %s: %w", id, err)
	}
	result := LintCheckItResult{Unmarked: unmarkedFindings(comments[id])}
	l.sayUnmarked(id, result.Unmarked)
	section, read := howToCheckItFrom(comments[id])
	if section == "" {
		fmt.Fprintf(l.Out, "lint-checkit %s: no HOW TO CHECK IT on the bead, nothing to check\n", id)
		return result, nil
	}
	result.Quoted = quotedLabels(section)
	fmt.Fprintf(l.Out, "lint-checkit %s: read the HOW TO CHECK IT of the comment by %s at %s\n", id, commentAuthor(read), commentTime(read))
	if len(result.Quoted) == 0 {
		fmt.Fprintf(l.Out, "lint-checkit %s: HOW TO CHECK IT quotes no label, nothing to check\n", id)
		return result, nil
	}
	src, err := l.sourceDir(ctx, id)
	if err != nil {
		return result, err
	}
	for _, label := range result.Quoted {
		found, skipped, err := l.labelFound(src, label)
		if err != nil {
			return result, fmt.Errorf("mw lint-checkit: searching %s for %q: %w", src, label, err)
		}
		switch {
		case skipped:
			result.Skipped = append(result.Skipped, label)
		case !found:
			result.Missing = append(result.Missing, label)
		}
	}
	found := len(result.Quoted) - len(result.Missing) - len(result.Skipped)
	line := fmt.Sprintf("lint-checkit %s: %d quoted labels, %d found in src/", id, len(result.Quoted), found)
	if len(result.Skipped) > 0 {
		line += fmt.Sprintf(", %d skipped (no literal part of %d characters to look for)", len(result.Skipped), minLiteralPart)
	}
	if result.Failed() {
		line += ", not found in src/: " + strings.Join(result.Missing, ", ")
	}
	fmt.Fprintln(l.Out, line)
	return result, nil
}

// unmarkedFindings are the lines of the closing comment's 'Found, not fixed:'
// section, read as mw next reads it, that do not say both their origin and their
// reach. A line the Builder says is by design files no bug, so it needs neither.
func unmarkedFindings(comments []Comment) (lines []string) {
	for _, line := range closingFoundNotFixed(comments).Lines {
		item := ParseFoundItem(line)
		if item.ByDesign != "yes" && (item.Origin == "" || item.Reach == "") {
			lines = append(lines, line)
		}
	}
	return lines
}

// sayUnmarked names the finding lines that lack a marker and explains the words
// each marker takes.
func (l LintCheckIt) sayUnmarked(id string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(l.Out, "lint-checkit %s: %d lines of 'Found, not fixed:' lack 'Origin:' or 'Reach:':\n", id, len(lines))
	for _, line := range lines {
		fmt.Fprintf(l.Out, "  %s\n", line)
	}
	explain := func(words []foundWord) string {
		said := make([]string, len(words))
		for i, w := range words {
			said[i] = w.word + " = " + w.means
		}
		return strings.Join(said, "; ")
	}
	fmt.Fprintf(l.Out, "Give each line both, then comment again with the whole closing comment.\n  Origin: %s.\n  Reach: %s.\n",
		explain(foundOrigins), explain(foundReaches))
}

// minLiteralPart is the fewest characters a label's literal piece may have to
// be looked for: a shorter one is in every file.
const minLiteralPart = 3

// placeholder is the variable part of a label that is a template: <...>, a lone
// N, a run of digits, "..." or the ellipsis character.
var placeholder = regexp.MustCompile(`<[^<>\n]*>|\bN\b|[0-9]+|\.\.\.|…`)

// literalParts are the pieces of a label between its placeholders that have
// minLiteralPart characters or more, in order, and whether the label has any
// placeholder at all.
func literalParts(label string) (parts []string, templated bool) {
	pieces := placeholder.Split(label, -1)
	for _, piece := range pieces {
		if len([]rune(piece)) >= minLiteralPart {
			parts = append(parts, piece)
		}
	}
	return parts, len(pieces) > 1
}

// labelFound looks for a label as written, then, when it holds placeholders,
// for its literal parts in order in one file. skipped is a label whose literal
// parts are none: nothing to look for.
func (l LintCheckIt) labelFound(src, label string) (found, skipped bool, err error) {
	if found, err = l.Src.Contains(src, label); err != nil || found {
		return found, false, err
	}
	parts, templated := literalParts(label)
	if !templated {
		return false, false, nil
	}
	if len(parts) == 0 {
		return false, true, nil
	}
	found, err = l.Src.ContainsInOrder(src, parts)
	return found, false, err
}

// commentAuthor and commentTime say which comment a section was read from;
// "unknown" when the tracker gave none.
func commentAuthor(c Comment) string {
	if strings.TrimSpace(c.Author) == "" {
		return "unknown"
	}
	return c.Author
}

func commentTime(c Comment) string {
	if c.Created.IsZero() {
		return "unknown time"
	}
	return c.Created.UTC().Format("2006-01-02T15:04:05Z")
}

// sourceDir is the src/ of the checkout to search: Dir, else the bead's rig.
func (l LintCheckIt) sourceDir(ctx context.Context, id string) (string, error) {
	if l.Dir != "" {
		return filepath.Join(l.Dir, "src"), nil
	}
	found, err := l.Beads.ShowBeads(ctx, []string{id})
	if err != nil {
		return "", fmt.Errorf("mw lint-checkit: reading %s: %w", id, err)
	}
	if len(found) != 1 {
		return "", fmt.Errorf("mw lint-checkit: the tracker has no bead %s", id)
	}
	rig := strings.TrimSpace(found[0].Merged().Rig)
	if rig == "" {
		return "", fmt.Errorf("mw lint-checkit: %s names no rig in its path", id)
	}
	dir := l.Rigs[rig]
	if dir == "" {
		return "", fmt.Errorf("mw lint-checkit: rig %s has no checkout on this host", rig)
	}
	return filepath.Join(dir, "src"), nil
}

// quotedLabels are the labels the text quotes, in order, each once: a span
// between straight or curly double quotes, or between backticks, on one line.
// A single quote is no mark, since an apostrophe is one.
func quotedLabels(text string) []string {
	closers := map[rune]rune{'"': '"', '“': '”', '`': '`'}
	var labels []string
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(line)
		for i := 0; i < len(runes); i++ {
			closer, opens := closers[runes[i]]
			if !opens {
				continue
			}
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == closer {
					end = j
					break
				}
			}
			if end < 0 {
				continue
			}
			label := strings.TrimSpace(string(runes[i+1 : end]))
			i = end
			if label == "" || containsString(labels, label) {
				continue
			}
			labels = append(labels, label)
		}
	}
	return labels
}
