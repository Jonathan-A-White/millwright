package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// CloseOutMark is the word a running close-out (mw next, not --heartbeat)
// leaves on its host that it is at work on a story: the session is over, but
// the story is not quiet — it is being landed, or waiting its turn or for the
// host to calm before the rig's tests.
type CloseOutMark struct {
	Story string
	// Since is when the close-out began.
	Since time.Time
	// Calming says the close-out is waiting for a busy host to calm, or for its
	// turn at the host's gate lock.
	Calming bool
	// GateStalled is not written with the mark: mw status sets it to whose ticket
	// heads the host's gate queue when the queue is stalled (Status.GateStalled),
	// and a close-out that is Calming is then named stalled there, not waiting for
	// calm, which no calm would end (mw-gq6.1940).
	GateStalled string
}

// CloseOutMarks is where a close-out says it is running, outside the tracker
// (and so it writes no run state a batch's close of a story could lose to,
// mw-5r3p30.1206):
// a mark only this host reads, written by mw next and read straight by mw
// status and the quiet alarm. The adapter is a file per story in this host's
// state directory, and a mark whose process has gone is no mark.
type CloseOutMarks interface {
	// Write records mark, replacing whatever mark the story already had.
	Write(ctx context.Context, mark CloseOutMark) error

	// Read is the marks of the close-outs running now. Marks left by a process
	// that is gone are not among them.
	Read(ctx context.Context) ([]CloseOutMark, error)

	// Clear removes the story's mark. One that is not there is already what was
	// asked for, and is not an error.
	Clear(ctx context.Context, story string) error

	// Owe keeps record, replacing any the story had: what a close-out writes
	// before it closes a landed story, so that the findings and the mail that
	// come after the close are not lost with its process (closeoutrecord.go). It
	// outlives the process that wrote it, unlike a mark.
	Owe(ctx context.Context, story, record string) error

	// Owed is every record kept, by story, whether or not its close-out runs.
	Owed(ctx context.Context) (map[string]string, error)

	// Settle removes the story's record. One that is not there is not an error.
	Settle(ctx context.Context, story string) error
}

// closingOut reads the close-outs running on this host by story. A nil
// marker, or marks that cannot be read, is none: a story is then judged as it
// was before close-outs left marks.
func closingOut(ctx context.Context, marks CloseOutMarks) map[string]CloseOutMark {
	running := map[string]CloseOutMark{}
	if marks == nil {
		return running
	}
	list, err := marks.Read(ctx)
	if err != nil {
		return running
	}
	for _, m := range list {
		running[m.Story] = m
	}
	return running
}

// since is how mw status words the mark: "closing out 21m", and "waiting for
// calm" beside it when the close-out is waiting for the host to calm, or "gate
// queue stalled: <head>" when the host's gate queue it may be waiting in is
// stalled (mw-gq6.1940).
func (m CloseOutMark) since(now time.Time) string {
	s := fmt.Sprintf("closing out %dm", int(now.Sub(m.Since)/time.Minute))
	switch {
	case m.Calming && m.GateStalled != "":
		s += ", " + gateStalledLine(m.GateStalled)
	case m.Calming:
		s += ", waiting for calm"
	}
	return s
}

// gateStalledLine is how mw status names a stalled gate queue: by whose ticket
// heads it.
func gateStalledLine(head string) string {
	return "gate queue stalled: " + head
}

// markCloseOut writes the close-out's mark for storyID; a mark that cannot be
// written changes nothing about the close-out.
func (n Next) markCloseOut(ctx context.Context, storyID string, since time.Time, calming bool) {
	if n.CloseOuts != nil {
		_ = n.CloseOuts.Write(ctx, CloseOutMark{Story: storyID, Since: since, Calming: calming})
	}
}

// clearCloseOut takes the close-out's mark back out, whatever became of it. It
// uses a context of its own: the close-out may have ended because its did.
func (n Next) clearCloseOut(storyID string) {
	if n.CloseOuts != nil {
		_ = n.CloseOuts.Clear(context.Background(), storyID)
	}
}

// UnmetPhrase is a way a Builder's closing comment says an acceptance
// criterion was not met, and where it was seen.
type UnmetPhrase struct {
	Phrase string
	Source string
}

// UnmetCriterionPhrases are the words a closing comment uses for an acceptance
// criterion it did not meet (mw-gq6.711). The list is from a sweep on
// 2026-10-23 of the comments of the last 200 closed stories: every sentence
// naming an AC beside one of these was a criterion left unmet, and no sentence
// that kept the phrase from an AC was a false match. A phrase is matched
// whole, in any case; one inside quotes, after 'no', 'none' or 'without' in its
// clause, or followed by ': none' is named, not said, and does not count
// (mw-gq6.714).
var UnmetCriterionPhrases = []UnmetPhrase{
	{"only in part", "mw-79en7t.9: 'AC2 and AC4 hold only in small part', landed as Landed 2026-10-22"},
	{"only in small part", "mw-79en7t.9"},
	{"held in part", "mw-5r3p30.731: 'held in part'; the sweep's wording for a part-held criterion"},
	{"holds in part", "the same wording in the present tense; no sentence of the sweep, kept with held in part"},
	{"not met", "mw-gq6.600, mw-gq6.608, mw-gq6.621: 'AC 3 NOT MET'"},
	{"not run", "mw-5r3p30.731: 'AC3 (mw grist eval 3 of 3 on today-drill): NOT RUN', landed 2026-10-23; mw-gq6.517, mw-pxji7y.3, mw-pxji7y.4, mw-fm7wmn.20"},
	{"not switched", "mw-gq6.711 and the Mayor's note on it: a flag left off is a criterion unmet; no sentence of the sweep"},
	{"not done", "mw-cvwm1u.3: 'AC4 (live proof) not done', mw-gq6.608, mw-gq6.613, mw-s6387p.1"},
	{"not verified", "mw-gq6.605: 'AC 3 NOT verified', mw-gq6.600"},
}

var (
	// criterionRef is a criterion named by its number: 'AC3', 'AC 3', 'ACs 1 and
	// 3' (the number after 'ACs' is the first of a list, as acNotMetLine reads
	// it, mw-gq6.2064), 'acceptance criterion 3'. The bare words 'acceptance criteria' in prose
	// name none (mw-gq6.2058): 'Not done: the fold's acceptance criteria must
	// still name each id' says nothing of the story's own criteria.
	criterionRef    = regexp.MustCompile(`(?i)\bACs? ?\d+\b|\bacceptance criteri(?:on|a) ?#?\d+\b`)
	unmetPhraseExpr = regexp.MustCompile(`(?i)\b(` + unmetPhraseAlternatives() + `)\b`)
	// criteriaSaidUnmet is the story's criteria, unnumbered, as the subject of an
	// unmet phrase: 'the acceptance criteria were not met'. That names them, where
	// the same words elsewhere in a sentence do not (mw-gq6.2058).
	criteriaSaidUnmet = regexp.MustCompile(`(?i)\bacceptance criteri(?:on|a)\s+(?:(?:is|are|was|were)\s+)?(?:` + unmetPhraseAlternatives() + `)\b`)
	sentenceEnd       = regexp.MustCompile(`[.!?;]\s+|\n`)
	// quotedSpan is text in double or curly quotes, backticks or single quotes;
	// a single quote opens only after a space or bracket and closes before a
	// space or mark (a semicolon too, mw-gq6.2064), so an apostrophe in a word is
	// not one.
	quotedSpan   = regexp.MustCompile("\"[^\"]*\"|\u201c[^\u201d]*\u201d|`[^`]*`")
	singleQuoted = regexp.MustCompile(`(^|[\s(\[])'[^']*'([\s.,:;)\]!?]|$)`)
	// paragraphBreak is a blank line: a quoted span does not cross one.
	paragraphBreak = regexp.MustCompile(`\n[ \t\r]*\n`)
	negation       = regexp.MustCompile(`(?i)\b(no|none|without)\b`)
	nothingAfter   = regexp.MustCompile(`(?i)^\s*[:=-]?\s*(none|nothing)\b`)
	clauseEnd      = regexp.MustCompile(`[,:()]| - `)
	// labelAfter is a colon straight after a phrase and then a word character,
	// 'not run:queued': the phrase is the start of a key or label, not words
	// said of a criterion (mw-gq6.1835). 'not run: the host was down' has a
	// space after its colon and is still said.
	labelAfter = regexp.MustCompile(`^:\w`)
	// outcomeArrow is the arrow of a test listed 'case -> outcome (AC n)'.
	outcomeArrow = regexp.MustCompile(`->|=>|\x{2192}|\x{21d2}`)
	// expectation is a verb that says what a test expects or asserts of a case.
	expectation = regexp.MustCompile(`(?i)\b(expects?|expected|expecting|asserts?|asserted|asserting)\b`)
)

func unmetPhraseAlternatives() string {
	var words []string
	for _, p := range UnmetCriterionPhrases {
		words = append(words, regexp.QuoteMeta(p.Phrase))
	}
	return strings.Join(words, "|")
}

// UnmetCriteria is the sentences of a closing comment that name an acceptance
// criterion (AC3, 'AC 4', 'acceptance criterion 4', or 'the acceptance criteria'
// as the subject of the phrase, criteriaSaidUnmet) beside a phrase of
// UnmetCriterionPhrases, trimmed and in the order written. A phrase in a
// sentence that names no criterion is not one: 'the test was not run red' says
// nothing of the story's criteria.
func UnmetCriteria(comment string) []string {
	// Quoted spans are masked across the whole comment first, so a span wrapped
	// across a line, or holding a ';', is not cut into sentences (mw-gq6.1842).
	return unmetCriteriaMasked(comment, maskQuoted(comment))
}

// unmetCriteriaMasked is UnmetCriteria of comment given masked, its maskQuoted:
// a reader that splits a comment into lines masks the whole comment first and
// hands each line with the same lines of the mask, so a quote wrapped across a
// line break is still masked on each of them (mw-gq6.1846).
func unmetCriteriaMasked(comment, masked string) []string {
	var found []string
	for _, s := range unmetSentences(comment, masked) {
		found = append(found, s.text)
	}
	return found
}

// unmetSentence is a sentence UnmetCriteria reads as saying a criterion unmet:
// its text as written and its masked, the same words with each quoted span
// blanked by the mask of the whole comment (mw-gq6.1848).
type unmetSentence struct {
	text, masked string
}

// unmetSentences is the sentences of unmetCriteriaMasked, each with its mask cut
// from the same offsets, so a reader that looks at a sentence again need not mask
// it on its own, where half of a quote wrapped across a line would be paired
// with the next quote (mw-gq6.1848).
func unmetSentences(comment, masked string) []unmetSentence {
	var found []unmetSentence
	prev := 0
	cuts := sentenceEnd.FindAllStringIndex(masked, -1)
	cuts = append(cuts, []int{len(comment), len(comment)})
	for _, cut := range cuts {
		sentence := strings.Join(strings.Fields(comment[prev:cut[0]]), " ")
		maskedSentence := strings.Join(strings.Fields(masked[prev:cut[0]]), " ")
		prev = cut[1]
		if (criterionRef.MatchString(sentence) || criteriaSaidUnmet.MatchString(maskedSentence)) && saysUnmetMasked(maskedSentence) {
			found = append(found, unmetSentence{strings.Trim(sentence, " •-:"), maskedSentence})
		}
	}
	return found
}

// saysUnmetMasked reports whether sentence, given masked (its maskQuoted), uses
// a phrase of UnmetCriterionPhrases to say a criterion is unmet, rather than to
// name the phrase: not inside quotes, not after 'no', 'none' or 'without' in its
// clause, not followed by 'none'.
func saysUnmetMasked(masked string) bool {
	return saysUnmetExcept(masked, "")
}

// saysOnlyNotDone reports whether masked says a criterion unmet by 'not done' and
// by no other phrase of UnmetCriterionPhrases (mw-gq6.1985).
func saysOnlyNotDone(masked string) bool {
	return saysUnmetMasked(masked) && !saysUnmetExcept(masked, "not done")
}

// saysUnmetExcept is saysUnmetMasked leaving out the phrase skip, in any case.
func saysUnmetExcept(masked, skip string) bool {
	for _, at := range unmetPhraseExpr.FindAllStringIndex(masked, -1) {
		if skip != "" && strings.EqualFold(masked[at[0]:at[1]], skip) {
			continue
		}
		clauseStart := 0
		for _, end := range clauseEnd.FindAllStringIndex(masked[:at[0]], -1) {
			clauseStart = end[1]
		}
		if negation.MatchString(masked[clauseStart:at[0]]) || nothingAfter.MatchString(masked[at[1]:]) {
			continue
		}
		if expectedOutcome(masked, at[0]) || labelAfter.MatchString(masked[at[1]:]) || expectedByATest(masked[clauseStart:at[0]]) {
			continue
		}
		return true
	}
	return false
}

// expectedOutcome reports whether the phrase at offset at is the outcome a
// listed test expects, 'case -> not run (AC 4)': an arrow before it in its
// sentence and no criterion named before that arrow. That names what a test
// checks of a met criterion, not a criterion left unmet; 'AC 4 -> not run' names
// the criterion first and is still said (mw-gq6.1598).
func expectedOutcome(masked string, at int) bool {
	arrows := outcomeArrow.FindAllStringIndex(masked[:at], -1)
	if len(arrows) == 0 {
		return false
	}
	return !criterionRef.MatchString(masked[:arrows[len(arrows)-1][0]])
}

// expectedByATest reports whether before, the words of a phrase's clause up to
// the phrase, say what a test expects, 'test 4 expects not run (AC 4)': a verb of
// expectation and no criterion named between the clause's start and the phrase.
// That is plain prose naming an outcome a test checks, not a criterion left unmet
// (mw-gq6.1652); 'AC 4 expects not run' names the criterion first and is still
// said, as is a phrase before the verb, 'AC 4 not run; the test expects a pass'.
func expectedByATest(before string) bool {
	return expectation.MatchString(before) && !criterionRef.MatchString(before)
}

// maskQuoted is text with every quoted span (double, curly or single quotes,
// backticks) blanked, so a phrase a comment names rather than says is not read
// as said. Offsets and line breaks stay those of text: a span wrapped across a
// line break is masked whole, so a reader splits the masked text into lines or
// sentences and reads each against the same offsets in the original. A span
// never crosses a blank line, a paragraph break, so a stray apostrophe blanks no
// further than its paragraph. It is the one quote strip of the readers of a
// closing comment's verdict: saysUnmet and ReadACNotMet (mw-gq6.726, mw-gq6.1842).
func maskQuoted(text string) string {
	var b strings.Builder
	prev := 0
	for _, at := range paragraphBreak.FindAllStringIndex(text, -1) {
		b.WriteString(maskParagraph(text[prev:at[0]]))
		b.WriteString(text[at[0]:at[1]])
		prev = at[1]
	}
	b.WriteString(maskParagraph(text[prev:]))
	return b.String()
}

func maskParagraph(text string) string {
	masked := quotedSpan.ReplaceAllStringFunc(text, blank)
	return singleQuoted.ReplaceAllStringFunc(masked, blank)
}

// blank is s as spaces of the same length, its line breaks kept, so offsets in a
// masked text stay those of the text and a split into lines holds.
func blank(s string) string {
	b := []byte(strings.Repeat(" ", len(s)))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			b[i] = '\n'
		}
	}
	return string(b)
}
