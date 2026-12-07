package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// RigMemoryMarker heads the section at the end of a Builder's closing comment
// that proposes what the rig's memory should keep.
const RigMemoryMarker = "For the rig memory:"

// ProposalVerb is which of the proposal forms a line of that section is.
type ProposalVerb string

const (
	ProposeGotcha    ProposalVerb = "gotcha"
	ProposeDecision  ProposalVerb = "decision"
	ProposeSupersede ProposalVerb = "supersede"
	ProposeRetire    ProposalVerb = "retire"
	ProposeRecheck   ProposalVerb = "recheck"
	// ProposeNothing is the single word 'nothing': the Builder proposes no fact.
	ProposeNothing ProposalVerb = "nothing"
)

// FactProposal is one proposal a Builder made, in the form mw memory takes. A
// gotcha or a decision has a Subject; a supersede, a retire and a recheck have
// the Slug of the fact they act on. Sentence is the fact's sentence, the
// reason of a retire or what is in doubt for a recheck. NewSlug is the file
// name a Builder chose for the new fact of a gotcha, a decision or a supersede,
// in the command form; empty is mw memory's default.
type FactProposal struct {
	Verb     ProposalVerb
	Subject  string
	Slug     string
	NewSlug  string
	Sentence string
}

// ProposalLine is one line of the section: the proposal it parsed to, or, when
// it could not be parsed, the line as written in Malformed.
type ProposalLine struct {
	Proposal  FactProposal
	Malformed string
}

// FactProposals is what a closing comment's 'For the rig memory:' section says.
// Found is false when the comment has no such section.
type FactProposals struct {
	Found bool
	Lines []ProposalLine
}

var (
	// proposalSubjectForm is 'gotcha [subject]: sentence', and the decision's.
	proposalSubjectForm = regexp.MustCompile(`^(gotcha|decision) \[([^\]]*)\]:(.*)$`)
	// proposalSlugForm is 'supersede <slug>: sentence', and retire's and recheck's.
	proposalSlugForm = regexp.MustCompile(`^(supersede|retire|recheck) ([a-z0-9][a-z0-9-]*):(.*)$`)
)

// ParseFactProposals reads the 'For the rig memory:' section of one closing
// comment: the lines from the heading to the end, or to a 'For common errors:'
// heading after it, the text after the heading's own colon counting as the
// first. Blank lines are skipped; a bullet or a number in front of a line is
// ignored. A line is either a ready mw memory add, supersede, retire or recheck
// command, which is how a Builder is asked to write it (mw-gq6.771), or the
// older typed form 'gotcha [subject]: sentence'. A line that is none of these
// is returned as malformed, never dropped. When the comment holds the
// heading more than once, the last is the section.
func ParseFactProposals(comment string) FactProposals {
	lines := strings.Split(strings.ReplaceAll(comment, "\r\n", "\n"), "\n")
	start, first := -1, ""
	for i, line := range lines {
		if at := strings.Index(strings.ToLower(line), strings.ToLower(RigMemoryMarker)); at >= 0 {
			start, first = i, line[at+len(RigMemoryMarker):]
		}
	}
	if start < 0 {
		return FactProposals{}
	}
	found := FactProposals{Found: true}
	// saidNothing is true once the section has said the word nothing; the next
	// blank line then ends it, so a later paragraph is not a proposal
	// (mw-gq6.1210).
	saidNothing := false
	for _, raw := range append([]string{first}, lines[start+1:]...) {
		// A bug's 'For common errors:' section, written after this one, is not
		// a proposal of it (mw-gq6.420).
		if strings.Contains(strings.ToLower(raw), strings.ToLower(CommonErrorsMarker)) || isFoundNotFixedHeading(raw) || isDocsHeading(raw) {
			break
		}
		text := unfenced(strings.TrimSpace(domain.TrimListMarker(raw)))
		if isBuilderNote(text) {
			// A Builder's note is no proposal and says nothing (mw-gq6.1582).
			continue
		}
		if text == "" {
			if saidNothing {
				break
			}
			continue
		}
		if proposal, ok := parseFactProposal(text); ok && !strayClosingBacktick(text) {
			saidNothing = saidNothing || proposal.Verb == ProposeNothing
			found.Lines = append(found.Lines, ProposalLine{Proposal: proposal})
		} else {
			found.Lines = append(found.Lines, ProposalLine{Malformed: strings.TrimSpace(raw)})
		}
	}
	return found
}

// unfenced strips one pair of enclosing backticks, single or triple, from a
// trimmed section line, so a Builder's line written as code is read as the
// line inside it (mw-2lh3hpu). A line with no matching pair is returned as it
// is. Both the rig memory and the common errors sections read through it.
func unfenced(text string) string {
	for _, fence := range []string{"```", "`"} {
		if len(text) > 2*len(fence) && strings.HasPrefix(text, fence) && strings.HasSuffix(text, fence) {
			return strings.TrimSpace(text[len(fence) : len(text)-len(fence)])
		}
	}
	return text
}

// strayClosingBacktick is true for a section line, already unfenced, that ends
// in a backtick with no opening one before it: its backticks do not pair, so
// the last is a closing fence whose opening was lost and would be kept in the
// line's sentence (mw-gq6.1373). A sentence that ends in a code word of its own
// has its backticks paired and is not stray.
func strayClosingBacktick(text string) bool {
	return strings.HasSuffix(text, "`") && strings.Count(text, "`")%2 == 1
}

func parseFactProposal(text string) (FactProposal, bool) {
	if saysNothing(text) {
		return FactProposal{Verb: ProposeNothing}, true
	}
	if strings.HasPrefix(text, memoryCommandPrefix) {
		return parseMemoryCommand(text)
	}
	if m := proposalSubjectForm.FindStringSubmatch(text); m != nil {
		subject, sentence := strings.TrimSpace(m[2]), strings.Join(strings.Fields(m[3]), " ")
		if subject == "" || sentence == "" {
			return FactProposal{}, false
		}
		return FactProposal{Verb: ProposalVerb(m[1]), Subject: subject, Sentence: sentence}, true
	}
	if m := proposalSlugForm.FindStringSubmatch(text); m != nil {
		sentence := strings.Join(strings.Fields(m[3]), " ")
		if sentence == "" {
			return FactProposal{}, false
		}
		return FactProposal{Verb: ProposalVerb(m[1]), Slug: m[2], Sentence: sentence}, true
	}
	return FactProposal{}, false
}

// memoryCommandPrefix opens a proposal written as the mw memory command that
// places it.
const memoryCommandPrefix = "mw memory "

var proposalSlugWord = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// memoryCommandShape is what each mw memory verb a proposal may use takes: how
// many positional words (the rig first), which flags take a value, and which
// take none (--make-room of an add and a supersede, which the printed line carries).
var memoryCommandShape = map[string]struct {
	positionals int
	flags       []string
	switches    []string
}{
	"add":       {2, []string{"kind", "subject", "source", "slug"}, []string{"make-room"}},
	"supersede": {3, []string{"source", "slug"}, []string{"make-room"}},
	"retire":    {2, []string{"reason"}, nil},
	"recheck":   {2, []string{"why"}, nil},
}

// parseMemoryCommand reads 'mw memory add|supersede|retire|recheck <rig> ...'
// as the proposal it carries out. The rig and the --source are not kept: the
// landing names its own rig and the story is the source. A command with a word
// or a flag it does not know, a missing required part or an unclosed quote is
// not a proposal. A bare -- ends the flags.
func parseMemoryCommand(text string) (FactProposal, bool) {
	words, ok := shellWords(strings.TrimPrefix(text, memoryCommandPrefix))
	if !ok || len(words) == 0 {
		return FactProposal{}, false
	}
	shape, known := memoryCommandShape[words[0]]
	if !known {
		return FactProposal{}, false
	}
	flags, positionals := map[string]string{}, []string{}
	for rest := words[1:]; len(rest) > 0; rest = rest[1:] {
		word := rest[0]
		if word == "--" {
			// A bare -- ends the flags, as in a shell: every word after it is
			// positional, so a sentence that starts with - or -- is read (mw-gq6.1370).
			positionals = append(positionals, rest[1:]...)
			break
		}
		if !strings.HasPrefix(word, "--") {
			positionals = append(positionals, word)
			continue
		}
		name, value, joined := strings.Cut(strings.TrimPrefix(word, "--"), "=")
		if contains(shape.switches, name) && !joined {
			continue
		}
		if !contains(shape.flags, name) {
			return FactProposal{}, false
		}
		if !joined {
			if len(rest) < 2 {
				return FactProposal{}, false
			}
			value, rest = rest[1], rest[1:]
		}
		flags[name] = value
	}
	if len(positionals) != shape.positionals {
		return FactProposal{}, false
	}
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	newSlug := flags["slug"]
	if newSlug != "" && !proposalSlugWord.MatchString(newSlug) {
		return FactProposal{}, false
	}
	switch words[0] {
	case "add":
		kind, subject, sentence := flags["kind"], oneLine(flags["subject"]), oneLine(positionals[1])
		if (kind != string(ProposeGotcha) && kind != string(ProposeDecision)) || subject == "" || sentence == "" {
			return FactProposal{}, false
		}
		return FactProposal{Verb: ProposalVerb(kind), Subject: subject, NewSlug: newSlug, Sentence: sentence}, true
	case "supersede":
		sentence := oneLine(positionals[2])
		if !proposalSlugWord.MatchString(positionals[1]) || sentence == "" {
			return FactProposal{}, false
		}
		return FactProposal{Verb: ProposeSupersede, Slug: positionals[1], NewSlug: newSlug, Sentence: sentence}, true
	}
	verb, sentence := ProposeRetire, oneLine(flags["reason"])
	if words[0] == "recheck" {
		verb, sentence = ProposeRecheck, oneLine(flags["why"])
	}
	if !proposalSlugWord.MatchString(positionals[1]) || sentence == "" {
		return FactProposal{}, false
	}
	return FactProposal{Verb: verb, Slug: positionals[1], Sentence: sentence}, true
}

// shellWords splits a command line as a POSIX shell would for quoting alone:
// single quotes keep everything, double quotes keep everything but \" \\ $ and
// backtick escapes, a backslash outside quotes escapes the next character. It
// is false for an unclosed quote or a trailing backslash. Nothing is expanded.
func shellWords(line string) ([]string, bool) {
	var words []string
	var word strings.Builder
	inWord, quote := false, rune(0)
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"':
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(runes) && strings.ContainsRune("\"\\$`", runes[i+1]):
				i++
				word.WriteRune(runes[i])
			default:
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == '\\':
			if i+1 == len(runes) {
				return nil, false
			}
			i++
			word.WriteRune(runes[i])
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words, inWord = append(words, word.String()), false
				word.Reset()
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, true
}

// MemoryCommand is the mw memory line that carries the proposal out for the
// rig, ready to paste. The source of a new fact is the story that proposed it.
// An add or a supersede puts -- before the sentence, so that a sentence that
// begins with - is not taken for a flag when it is pasted (mw-gq6.1370). An add
// and a supersede carry --make-room, so that pasted on a rig whose boot render
// is full they make the room, or write the fact demoted with its question when
// nothing can be taken, rather than leaving the render over its budget
// (mw-gq6.1854, mw-gq6.1855); a retire and a recheck have no such flag.
func (p FactProposal) MemoryCommand(rig, story string) string {
	switch p.Verb {
	case ProposeGotcha, ProposeDecision:
		return fmt.Sprintf("mw memory add %s --kind %s --subject %s%s --make-room --source %s -- %s",
			rig, p.Verb, shellQuoted(p.Subject), p.slugFlag(), story, shellQuoted(p.Sentence))
	case ProposeSupersede:
		return fmt.Sprintf("mw memory supersede %s %s%s --make-room --source %s -- %s", rig, p.Slug, p.slugFlag(), story, shellQuoted(p.Sentence))
	case ProposeRetire:
		return fmt.Sprintf("mw memory retire %s %s --reason %s", rig, p.Slug, shellQuoted(p.Sentence))
	case ProposeRecheck:
		return fmt.Sprintf("mw memory recheck %s %s --why %s", rig, p.Slug, shellQuoted(p.Sentence))
	}
	return string(ProposeNothing)
}

// slugFlag is ' --slug <name>' when the Builder chose the new fact's file name.
func (p FactProposal) slugFlag() string {
	if p.NewSlug == "" {
		return ""
	}
	return " --slug " + p.NewSlug
}

// FlatFileLine is what the Mayor does by hand for a rig whose memory is one
// flat file, which mw memory refuses (mw-gq6.558): the file, then the fact as
// the file holds it, then the story that proposed it.
func (p FactProposal) FlatFileLine(flatFile, story string) string {
	switch p.Verb {
	case ProposeGotcha, ProposeDecision:
		return fmt.Sprintf("place by hand in %s: %s [%s]: %s (%s)", flatFile, p.Verb, p.Subject, p.Sentence, story)
	case ProposeSupersede, ProposeRetire, ProposeRecheck:
		return fmt.Sprintf("edit by hand in %s: %s %s: %s (%s)", flatFile, p.Verb, p.Slug, p.Sentence, story)
	}
	return string(ProposeNothing)
}

// RigMemoryBlock is what a Landed mail says of the closing comment's proposals:
// 'For the rig memory (<rig>):' and a line each, an mw memory command to paste,
// 'nothing', or 'MALFORMED: <line>'. For a flat-file rig, whose flatFile is
// named, the line says to place the fact by hand in that file instead, as mw
// memory has no folder to put it in. It is empty when the comment has no section.
func (f FactProposals) RigMemoryBlock(rig, story, flatFile string) string {
	if !f.Found {
		return ""
	}
	out := []string{"For the rig memory (" + rig + "):"}
	for _, line := range f.Lines {
		if line.Malformed != "" {
			out = append(out, "MALFORMED: "+line.Malformed)
			continue
		}
		if flatFile != "" {
			out = append(out, line.Proposal.FlatFileLine(flatFile, story))
			continue
		}
		out = append(out, line.Proposal.MemoryCommand(rig, story))
	}
	if len(f.Lines) == 0 {
		out = append(out, "MALFORMED: the section is empty")
	}
	return strings.Join(out, "\n")
}

// shellQuoted is text as one word for a shell: in single quotes, a quote in it
// closed, escaped and opened again.
func shellQuoted(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// DocsMarker heads the line some rigs ask every Builder to end a closing
// comment with: 'Docs: read <files>; <helped|unused|hurt> because <one line>'.
const DocsMarker = "Docs:"

func isDocsHeading(line string) bool {
	_, ok := headingRest(line, DocsMarker)
	return ok
}

// DocsReading is what a closing comment's 'Docs:' line says. Found is false
// when the comment has none. A line of the asked shape has Files, Verdict
// (helped, unused or hurt) and Because; any other 'Docs:' line is kept whole in
// Unread, so that it still shows (mw-gq6.1106).
type DocsReading struct {
	Found   bool
	Files   string
	Verdict string
	Because string
	Unread  string
}

var docsForm = regexp.MustCompile(`(?i)^read\s+(.+?)\s*;\s*(helped|unused|hurt)\s+because\s+(\S.*)$`)

// ParseDocsReading reads the 'Docs:' line of one closing comment, wherever it
// sits. When the comment holds more than one, the last is the reading.
func ParseDocsReading(comment string) DocsReading {
	var reading DocsReading
	for _, raw := range strings.Split(strings.ReplaceAll(comment, "\r\n", "\n"), "\n") {
		rest, ok := headingRest(raw, DocsMarker)
		if !ok {
			continue
		}
		rest = strings.Join(strings.Fields(strings.TrimRight(rest, "*_ \t")), " ")
		if rest == "" || domain.PointsBack(rest) {
			continue
		}
		reading = DocsReading{Found: true, Unread: rest}
		if m := docsForm.FindStringSubmatch(rest); m != nil {
			reading = DocsReading{Found: true, Files: m[1], Verdict: strings.ToLower(m[2]), Because: m[3]}
		}
	}
	return reading
}

// MailLine is the reading as the one 'docs' line of a Landed mail.
func (d DocsReading) MailLine() string {
	switch {
	case !d.Found:
		return ""
	case d.Unread != "":
		return "docs    unread: " + d.Unread
	}
	return fmt.Sprintf("docs    files: %s; verdict: %s; because: %s", d.Files, d.Verdict, d.Because)
}

// LedgerNote is the reading as the ledger row's note, which carries the files
// and the verdict so that they can be counted.
func (d DocsReading) LedgerNote() string {
	switch {
	case !d.Found:
		return ""
	case d.Unread != "":
		return "docs unread: " + d.Unread
	}
	return fmt.Sprintf("docs: %s (%s)", d.Files, d.Verdict)
}

// closingDocs is the reading of the story's newest closing comment that has a
// 'Docs:' line.
func closingDocs(comments []Comment) DocsReading {
	for i := len(comments) - 1; i >= 0; i-- {
		if reading := ParseDocsReading(comments[i].Text); reading.Found {
			return reading
		}
	}
	return DocsReading{}
}

// readDocsForLedger reads the story's comments once for a landing's ledger row,
// keeping them and the row's docs note on c, which the landing's mail then uses
// instead of a read of its own. Comments that cannot be read leave c as it was.
func (n Next) readDocsForLedger(ctx context.Context, c *closeOut) {
	comments, err := n.Tracker.StoryComments(ctx, c.id)
	if err != nil {
		return
	}
	c.comments, c.docsNote = comments, closingDocs(comments).LedgerNote()
}

// docsNoteList is the docs note as the notes of a ledger row: none, or one.
func (c *closeOut) docsNoteList() []string {
	if c.docsNote == "" {
		return nil
	}
	return []string{c.docsNote}
}
