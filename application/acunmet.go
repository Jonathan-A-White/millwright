package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// LabelFriction tags the bug a landing files for an acceptance criterion its
// closing comment says is not met.
const LabelFriction = "friction"

// acNotMetFirst is how many characters of the unmet criterion the filed bug's
// title carries.
const acNotMetFirst = 80

// acNotMetLine finds 'AC 3 NOT met', 'AC 2 and 4 NOT done', 'AC 1, 3 and 4 NOT
// met' in a line, quoted spans blanked first (maskQuoted): the numbers right
// before the marker, which is case-sensitive, so 'AC 1, 3 and 4 done; AC 2 NOT
// done' names AC 2 only and prose saying 'not met' names none (mw-gq6.602).
var acNotMetLine = regexp.MustCompile(`\bACs?\s+(\d+(?:\s*(?:,\s*and|,|and|&)\s*\d+)*)\s*:?\s+(?:(?:is|are|was|were)\s+)?NOT (?:met|done)\b`)

var acNumber = regexp.MustCompile(`\d+`)

// ACNotMet is what a closing comment says of the criteria it did not meet.
type ACNotMet struct {
	// ACs are the criteria numbers named, ascending, each once.
	ACs []int
	// Lines are the comment's lines that said so, trimmed, in order.
	Lines []string
}

// Found says whether the comment named any unmet criterion.
func (a ACNotMet) Found() bool { return len(a.ACs) > 0 }

// Words is the numbers as a title says them: '3', '2 and 4', '1, 2 and 5'.
func (a ACNotMet) Words() string {
	parts := make([]string, len(a.ACs))
	for i, n := range a.ACs {
		parts[i] = strconv.Itoa(n)
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// Subject is the Landed mail's verdict for a story that landed with criteria
// unmet: 'Landed, AC 3 NOT met'.
func (a ACNotMet) Subject() string { return MailLanded + ", AC " + a.Words() + " NOT met" }

// ReadACNotMet reads the lines of a closing comment that say an acceptance
// criterion is not met.
func ReadACNotMet(text string) ACNotMet {
	var found ACNotMet
	seen := map[int]bool{}
	// The whole comment is masked first, line breaks kept, so a quoted span
	// wrapped across lines is masked on each of them (mw-gq6.1842).
	maskedLines := strings.Split(maskQuoted(text), "\n")
	for i, line := range strings.Split(text, "\n") {
		masked := maskedLines[i]
		said := false
		for _, at := range acNotMetLine.FindAllStringSubmatchIndex(masked, -1) {
			// 'NOT met:queued' is a label, a colon straight before a word, not
			// the criterion said unmet (mw-gq6.1840); Go's regexp has no lookahead.
			if labelAfter.MatchString(masked[at[1]:]) {
				continue
			}
			// 'AC 2 NOT met: needs his phone' gives an allowed reason, as the
			// refusal reads it: no bug for it (mw-gq6.2007). Only the clause of
			// this criterion is read, not one a comma joins to it (mw-gq6.2008).
			if saysUnmetForAllowedReason(unmetSentence{masked: clauseAround(masked, at[0])}) {
				continue
			}
			said = true
			for _, digits := range acNumber.FindAllString(masked[at[2]:at[3]], -1) {
				if n, err := strconv.Atoi(digits); err == nil && !seen[n] {
					seen[n] = true
					found.ACs = append(found.ACs, n)
				}
			}
		}
		if said {
			found.Lines = append(found.Lines, strings.TrimSpace(line))
		}
	}
	sort.Ints(found.ACs)
	return found
}

// sentenceSpan is the [start, end) of the sentence of masked, cut at
// sentenceEnd, that holds the byte offset at.
func sentenceSpan(masked string, at int) (start, end int) {
	start, end = 0, len(masked)
	for _, cut := range sentenceEnd.FindAllStringIndex(masked, -1) {
		if cut[1] <= at {
			start = cut[1]
		} else if cut[0] >= at {
			end = cut[0]
			break
		}
	}
	return start, end
}

// closingACNotMet reads the story's closing comment: the newest that has a 'For
// the rig memory:' section, else every comment, newest first.
func closingACNotMet(comments []Comment) ACNotMet {
	if at := closingCommentAt(comments); at >= 0 {
		return ReadACNotMet(comments[at].Text)
	}
	for i := len(comments) - 1; i >= 0; i-- {
		if found := ReadACNotMet(comments[i].Text); found.Found() {
			return found
		}
	}
	return ACNotMet{}
}

var acNumbered = regexp.MustCompile(`^\s*(\d+)[.)]\s+(.*)$`)

// acceptanceCriterion is criterion number n of an acceptance field written as a
// numbered list, its continuation lines joined; ok is false when it has none.
func acceptanceCriterion(acceptance string, n int) (string, bool) {
	var text []string
	in := false
	for _, line := range strings.Split(acceptance, "\n") {
		if m := acNumbered.FindStringSubmatch(line); m != nil {
			if in {
				break
			}
			if got, _ := strconv.Atoi(m[1]); got == n {
				in = true
				text = append(text, strings.TrimSpace(m[2]))
			}
			continue
		}
		if in {
			text = append(text, strings.TrimSpace(line))
		}
	}
	if !in {
		return "", false
	}
	return strings.Join(strings.Fields(strings.Join(text, " ")), " "), true
}

func firstCharacters(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return strings.TrimSpace(string(runes[:n]))
}

func acNotMetTitle(id string, found ACNotMet, acceptance string) string {
	title := fmt.Sprintf("[bug] %s landed without its AC %s", id, found.Words())
	if first, ok := acceptanceCriterion(acceptance, found.ACs[0]); ok && first != "" {
		title += ": " + firstCharacters(first, acNotMetFirst)
	}
	return title
}

func acNotMetDescription(c *closeOut, found ACNotMet, host string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "mw next landed %s (%s) although its closing comment says an acceptance criterion is not met.\n\n", c.id, c.detail.Story.Title)
	b.WriteString("The closing comment says:\n")
	for _, line := range found.Lines {
		fmt.Fprintf(&b, "> %s\n", line)
	}
	b.WriteString("\nThe criteria:\n")
	for _, n := range found.ACs {
		if text, ok := acceptanceCriterion(c.detail.Acceptance, n); ok {
			fmt.Fprintf(&b, "%d. %s\n", n, text)
		} else {
			fmt.Fprintf(&b, "%d. (not found in %s's acceptance field)\n", n, c.id)
		}
	}
	fmt.Fprintf(&b, "\nThe landing stands: the rest of the work is good. Read the comment, word what is left, and release this bug.\n\nSource: mw next on %s (mw-gq6.602).\n", host)
	return b.String()
}

// landedWithoutACs is what a landing does about a closing comment that says an
// acceptance criterion is not met: it files one held bug under the story's
// epic, and gives the verdict the Landed mail is sent under and the block it
// carries. Without such a line the verdict is MailLanded and the block empty.
// The landing is never undone for it: a bug that cannot be filed is a note and
// a mail to the Mayor. A bug of the same title, open or closed, is the one
// already filed, so a close-out run again files nothing (mw-gq6.602).
func (n Next) landedWithoutACs(ctx context.Context, c *closeOut, report *NextReport, again bool, comments []Comment) (verdict, block string) {
	found := withoutOptionalACs(n.withoutMayorsToRun(c, comments, closingACNotMet(comments)), c.detail.Acceptance)
	// A criterion left to the close-out held when its gate ran: no bug (mw-gq6.2151).
	left := n.leftToCloseOut(ctx, c, comments)
	found.ACs = slices.DeleteFunc(found.ACs, func(ac int) bool { return slices.Contains(left, ac) })
	if !found.Found() {
		return MailLanded, ""
	}
	// The Mayor ran it and said so on the bead after the closing comment
	// (--met-by-mayor, mw-gq6.1378): the criterion is met, so no bug and no verdict.
	if answer := metByMayorAnswer(comments, closingCommentAt(comments)); answer != "" {
		return MailLanded, "AC " + found.Words() + " met by the Mayor's own run, said in the closing comment as not met:\n" + answer
	}
	verdict = found.Subject()
	title := acNotMetTitle(c.id, found, c.detail.Acceptance)
	block = fmt.Sprintf("AC %s NOT met, said in the closing comment:\n%s", found.Words(), strings.Join(found.Lines, "\n"))

	lost := func(err error) {
		what := "the bug for the unmet AC " + found.Words() + " of " + c.id + " could not be filed"
		report.Notes = append(report.Notes, fmt.Sprintf("%s: %v", what, err))
		n.mailLostWrite(ctx, c, report, what, fmt.Sprintf("%s landed with AC %s NOT met and nothing asks for it to be done; file a held [bug] titled %q: %v", c.id, found.Words(), title, err))
		block += "\nThe bug for it could not be filed (see the lost write mail)."
	}
	lister, ok := n.Tracker.(TesterStories)
	if !ok && again {
		return verdict, block
	}
	if ok {
		stories, err := readRetrying(ctx, n, report, "the stories", func() ([]StoryDetail, error) { return lister.StoriesSince(ctx, time.Time{}) })
		if err != nil {
			lost(err)
			return verdict, block
		}
		for _, d := range stories {
			if d.Story.Title == title {
				n.keepJoin(ctx, c, report, fmt.Sprintf("joined the unmet AC %s of %s to %s by the same title %q", found.Words(), c.id, d.Story.ID, title))
				report.Notes = append(report.Notes, fmt.Sprintf("%s already files the unmet AC %s of %s", d.Story.ID, found.Words(), c.id))
				return verdict, block + "\nFiled: " + d.Story.ID + ", held."
			}
		}
	}

	story := NewStory{
		EpicID:      c.detail.EpicID,
		Standalone:  c.detail.EpicID == "",
		Title:       title,
		Description: acNotMetDescription(c, found, n.Host),
		Acceptance: fmt.Sprintf("1. The criterion %s of %s is met, shown by running what it names.\n"+
			"Sweep: none, because this bug is the one unmet criterion of one landing and mw next files it from the closing comment.", found.Words(), c.id),
		Priority:  2,
		Overrides: FiledPath(c.path, "", TesterKindBug),
		Labels:    []string{LabelBug, LabelFriction},
	}
	if why := UnderOpenParent(ctx, n.Tracker, &story); why != "" {
		report.Notes = append(report.Notes, "the bug for an unmet AC of "+c.id+" is filed "+why)
	}
	var id string
	err := writeRetrying(ctx, n, report, "the bug for an unmet AC", func() error {
		var err error
		id, err = n.Tracker.CreateStory(ctx, story)
		return err
	})
	if err != nil {
		lost(err)
		return verdict, block
	}
	report.Notes = append(report.Notes, fmt.Sprintf("filed %s, held: %s landed without its AC %s", id, c.id, found.Words()))
	return verdict, block + "\nFiled: " + id + ", held."
}

// leftToCloseOut is the criteria the closing comment says unmet only because the
// gate was left to the close-out, none unless the check left its record of it.
func (n Next) leftToCloseOut(ctx context.Context, c *closeOut, comments []Comment) []int {
	at := closingCommentAt(comments)
	if at < 0 || !n.gateLeft(ctx, c) {
		return nil
	}
	_, _, left := unmetCriteriaReadLeft(comments[at].Text, c.detail.Acceptance, true)
	return left
}

// landedWithGateLeft writes on the bead, once, which criteria the close-out took
// over from the Builder and that the gate it ran passed, and gives the block the
// Landed mail carries (mw-gq6.2151). A note that cannot be written is a note of
// the report, and the landing stands.
func (n Next) landedWithGateLeft(ctx context.Context, c *closeOut, report *NextReport, comments []Comment) string {
	left := n.leftToCloseOut(ctx, c, comments)
	if len(left) == 0 {
		return ""
	}
	text := fmt.Sprintf("%s AC %s was left to the close-out, because the rig's gate had not run when the Builder's check reached its wait limit; the gate mw next ran passed, and the story landed.",
		GateLeftMark, ACNotMet{ACs: left}.Words())
	for _, comment := range comments {
		if strings.TrimSpace(comment.Text) == text {
			return text
		}
	}
	if err := n.Tracker.CommentOnStory(ctx, c.id, text); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the note on the gate left to the close-out could not be written on %s: %v", c.id, err))
	} else {
		report.Notes = append(report.Notes, "wrote on "+c.id+": "+text)
	}
	return text
}

// optionalCriterion marks a criterion of an acceptance field that asks for
// something only if it is cheap: 'Optional and preferred if small'. Its closing
// comment says which was done, so 'AC 2 NOT done' answers it (mw-gq6.1602).
var optionalCriterion = regexp.MustCompile(`(?i)\boptional(?:ly)?\b|\bif small\b`)

// saysOnlyOptionalUnmet reports whether sentence names criteria by number, every
// one of them a criterion of acceptance that is optional. A sentence that names
// no number, one the acceptance does not have, or one criterion that is not
// optional is not: it stands as said unmet. A number inside quotes is named,
// not said: the sentence is given with its mask cut from the mask of the whole
// comment, never masked on its own, where half of a quote wrapped across a line
// would be masked wrongly (mw-gq6.1848).
func saysOnlyOptionalUnmet(sentence unmetSentence, acceptance string) bool {
	// criteriaNamed reads every number of 'ACs 1 and 3', where 'AC n' alone would
	// check the first and let an unoptional third go (mw-gq6.2064).
	numbers := criteriaNamed(sentence.masked)
	if len(numbers) == 0 {
		return false
	}
	for _, n := range numbers {
		text, found := acceptanceCriterion(acceptance, n)
		if !found || !optionalCriterion.MatchString(text) {
			return false
		}
	}
	return true
}

// saysNotDoneOutsideAcceptance reports whether sentence says 'not done' and no
// other unmet phrase, and names no AC number at all: a 'Not done:' line of work
// outside the story, such as 'the fold's acceptance criteria must still name each
// id', is not a criterion unmet. A number is a criterion named, even one the
// acceptance does not have ('AC 9 was NOT done' stands, mw-gq6.1602's test). An
// acceptance with no numbered criterion gives nothing to tell a criterion from
// outside work by: the sentence stands (mw-gq6.1985).
func saysNotDoneOutsideAcceptance(sentence unmetSentence, acceptance string) bool {
	return saysOnlyNotDone(sentence.masked) && hasNumberedCriterion(acceptance) &&
		len(criteriaNamed(sentence.masked)) == 0
}

// hasNumberedCriterion reports whether acceptance is written as a numbered list.
func hasNumberedCriterion(acceptance string) bool {
	for _, line := range strings.Split(acceptance, "\n") {
		if acNumbered.MatchString(line) {
			return true
		}
	}
	return false
}

// withoutOptionalUnmet is sentences less those that say only optional criteria
// are unmet (saysOnlyOptionalUnmet) and those that say 'not done' of work outside
// the acceptance (saysNotDoneOutsideAcceptance) and those that give an allowed
// reason for a criterion not run (saysUnmetForAllowedReason, mw-gq6.1997).
func withoutOptionalUnmet(sentences []unmetSentence, acceptance string) []unmetSentence {
	var kept []unmetSentence
	for _, s := range sentences {
		if !saysOnlyOptionalUnmet(s, acceptance) && !saysNotDoneOutsideAcceptance(s, acceptance) && !saysUnmetForAllowedReason(s) {
			kept = append(kept, s)
		}
	}
	return kept
}

// withoutOptionalACs is found less the criteria of acceptance that are optional:
// 'AC 2 NOT done' of one is not a bug to file (mw-gq6.1602).
func withoutOptionalACs(found ACNotMet, acceptance string) ACNotMet {
	var kept []int
	for _, n := range found.ACs {
		if text, ok := acceptanceCriterion(acceptance, n); !ok || !optionalCriterion.MatchString(text) {
			kept = append(kept, n)
		}
	}
	found.ACs = kept
	return found
}
