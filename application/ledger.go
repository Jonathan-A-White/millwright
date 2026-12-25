package application

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LedgerFileName is the seat's append-only history, one line per story, in the
// seat's own directory in the vault. It is never read at boot and never
// rewritten: mw opens it for append and adds one line (ADR 0003).
const LedgerFileName = "ledger.md"

// LedgerDate is how the date is written in a ledger line.
const LedgerDate = "2006-01-02"

// LedgerLine is one story's line in a seat's ledger: when it was closed out,
// which story it was, how it ended, what worked it, what it burned and whatever
// else the next person needs. The columns are the ones the ledger already has,
// in the order it already has them.
type LedgerLine struct {
	When    time.Time
	StoryID string
	Title   string
	// Outcome is what became of the story in one phrase: landed, or not landed
	// and why.
	Outcome string
	Path    domain.Path
	Result  SessionResult
	Notes   []string
	// FuelCharged says an earlier line of the ledger already counted this
	// session's fuel: the fuel column then points back at it and carries no
	// figure, so that a report summing the ledger adds the session once.
	FuelCharged bool
}

// fuelChargedAbove is what the fuel column says when the session's fuel was
// counted by an earlier line. It holds no token figure on purpose: whatever
// ParseLedgerRow can read tokens off, `mw status` adds.
const fuelChargedAbove = "fuel already charged by an earlier line for this session"

// String is the line as it is appended, with no newline of its own. Every cell
// is written so that it cannot break the table it lands in: a newline becomes a
// space, and a bar is escaped.
func (l LedgerLine) String() string {
	cells := []string{
		l.When.Format(LedgerDate),
		l.story(),
		l.Outcome,
		l.worker(),
		l.fuel(),
		strings.Join(l.Notes, "; "),
	}
	for i, cell := range cells {
		cells[i] = ledgerCell(cell)
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

// fuel is the fuel column: what the session spent, or a pointer back to the
// line that already said so.
func (l LedgerLine) fuel() string {
	if l.FuelCharged {
		return fuelChargedAbove
	}
	return l.Result.Spent()
}

// story is the story column: its title with its id after it, the way the
// ledger's earlier lines name a story.
func (l LedgerLine) story() string {
	title := strings.TrimSpace(l.Title)
	if title == "" {
		return l.StoryID
	}
	return fmt.Sprintf("%s (%s)", title, l.StoryID)
}

// worker is the model and effort column: what the story's path asked for, which
// is what the session was actually run with.
func (l LedgerLine) worker() string {
	model, effort := string(l.Path.Model), string(l.Path.Effort)
	switch {
	case model == "" && effort == "":
		return "unknown"
	case effort == "":
		return model
	case model == "":
		return effort
	default:
		return model + "/" + effort
	}
}

// LedgerRow is as much of one line of a ledger as a report reads back: the day
// it was written and the tokens its fuel column counted. It is the read side
// of LedgerLine, kept as small as `mw status` needs — nothing else in the
// factory reads a ledger back.
type LedgerRow struct {
	Date   string
	Tokens int
}

// ParseLedgerRow reads one markdown table row of a ledger the way LedgerLine
// wrote it: the date in the first column, the token total at the head of the
// fifth (fuel). It reports false for a line that is not a table row of data —
// the ledger's heading, its separator, a blank line, or one a person has
// hand-edited past reading — so that summing a ledger never fails on a line it
// does not need.
func ParseLedgerRow(line string) (LedgerRow, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
		return LedgerRow{}, false
	}
	cells := strings.Split(strings.Trim(trimmed, "|"), " | ")
	if len(cells) < 5 {
		return LedgerRow{}, false
	}
	tokens, ok := leadingTokens(cells[4])
	if !ok {
		return LedgerRow{}, false
	}
	return LedgerRow{Date: strings.TrimSpace(cells[0]), Tokens: tokens}, true
}

// LedgerNamesStory reports whether one line of a ledger is this story's line.
// The story column is the title with the id in brackets after it, or the id
// alone when the story had no title, and it is matched whole: mw-gq6.1 is a
// prefix of mw-gq6.10, and a close-out that took the one for the other would
// leave a story with no line at all.
func LedgerNamesStory(line, id string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
		return false
	}
	cells := strings.Split(strings.Trim(trimmed, "|"), " | ")
	if len(cells) < 2 {
		return false
	}
	story := strings.TrimSpace(cells[1])
	return story == id || strings.HasSuffix(story, "("+id+")")
}

// newestLedgerLine is the last of a ledger's lines that is this story's, empty
// when none is.
func newestLedgerLine(lines []string, id string) string {
	newest := ""
	for _, line := range lines {
		if LedgerNamesStory(line, id) {
			newest = line
		}
	}
	return newest
}

// NotLanded is the outcome of a close-out that landed nothing: "not landed",
// the code it is filed under in brackets, and why. A ledger holds lines written
// before there were codes, "not landed: ...", and LedgerLandsStory reads both.
func NotLanded(reason Reason, why string) string {
	return fmt.Sprintf("not landed (%s): %s", reason, why)
}

// LedgerLandsStory reports whether one line of a ledger is the line of a story
// that landed: this story's line whose outcome column begins "landed", as
// opposed to "not landed: ..." or "not landed (code): ...". It is what a run
// finds when the landing's own run=landed record never got written.
func LedgerLandsStory(line, id string) bool {
	if !LedgerNamesStory(line, id) {
		return false
	}
	cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), " | ")
	return len(cells) >= 3 && strings.HasPrefix(strings.TrimSpace(cells[2]), "landed")
}

// LedgerChargesSession reports whether one line of a ledger is the line that
// charged a session's fuel: a row with a token figure in its fuel column whose
// notes name the session. A line that only points back at the fuel has no
// figure and is not it. A session nobody can name is never charged already,
// because two sessions that both left no id are not one session.
func LedgerChargesSession(line, sessionID string) bool {
	if sessionID == "" {
		return false
	}
	if _, ok := ParseLedgerRow(line); !ok {
		return false
	}
	cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), " | ")
	if len(cells) < 6 {
		return false
	}
	for _, note := range strings.Split(cells[5], ";") {
		if strings.TrimSpace(note) == "session "+sessionID {
			return true
		}
	}
	return false
}

// leadingTokens reads the token total off the head of a ledger's fuel column,
// which Fuel.String writes as "12,345 tokens (...)".
func leadingTokens(cell string) (int, bool) {
	cell = strings.TrimSpace(cell)
	at := strings.Index(cell, " tokens")
	if at < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.ReplaceAll(cell[:at], ",", ""))
	if err != nil {
		return 0, false
	}
	return n, true
}

// ledgerCell makes one value safe to put in a markdown table cell.
func ledgerCell(text string) string {
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "|", `\|`)
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "—"
	}
	return text
}

// LedgerEntry is as much of one line of a ledger as mw report reads: the day it
// was written, the story it names, how the story ended, and the model and
// effort that worked it. Unlike LedgerRow it needs no token figure, so a line
// whose fuel column holds none still counts.
type LedgerEntry struct {
	Date    string
	StoryID string
	Outcome string
	Model   string
	Effort  string
	Tokens  int
	// CostUSD is the list-price figure the fuel column gives, to the cent; 0
	// when it gives none.
	CostUSD float64
}

// Landed reports whether the line says the story landed.
func (e LedgerEntry) Landed() bool { return strings.HasPrefix(e.Outcome, "landed") }

// Tested reports whether the line is a Tester's: "tested <story>: N findings".
func (e LedgerEntry) Tested() bool { return strings.HasPrefix(e.Outcome, "tested") }

// notLandedReason reads the code out of "not landed (<reason>): why".
var notLandedReason = regexp.MustCompile(`^not landed \(([^)]*)\)`)

// LedgerReasonUnspecified is the reason of a refusal written before there were
// codes, "not landed: ...".
const LedgerReasonUnspecified = "unspecified"

// Refusal reports whether the line says the story was not landed, and the
// reason code it was refused under.
func (e LedgerEntry) Refusal() (reason string, refused bool) {
	if !strings.HasPrefix(e.Outcome, "not landed") {
		return "", false
	}
	if m := notLandedReason.FindStringSubmatch(e.Outcome); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1]), true
	}
	return LedgerReasonUnspecified, true
}

// ParseLedgerLine reads one markdown table row of a ledger the way LedgerLine
// wrote it. It reports false for a line that is not a table row of data: the
// heading, the separator, a blank line, or one too short to name a story.
func ParseLedgerLine(line string) (LedgerEntry, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
		return LedgerEntry{}, false
	}
	cells := strings.Split(strings.Trim(trimmed, "|"), " | ")
	if len(cells) < 4 {
		return LedgerEntry{}, false
	}
	date := strings.TrimSpace(cells[0])
	if _, err := time.Parse(LedgerDate, date); err != nil {
		return LedgerEntry{}, false
	}
	entry := LedgerEntry{Date: date, StoryID: ledgerStoryID(cells[1]), Outcome: strings.TrimSpace(cells[2])}
	if entry.StoryID == "" {
		return LedgerEntry{}, false
	}
	model, effort, _ := strings.Cut(strings.TrimSpace(cells[3]), "/")
	if model != "unknown" && model != "—" {
		entry.Model = model
		if effort != "—" {
			entry.Effort = effort
		}
	}
	if len(cells) > 4 {
		entry.Tokens, _ = leadingTokens(cells[4])
		entry.CostUSD = spentCost(cells[4])
	}
	return entry, true
}

// fuelCost is the "$1.50" item SessionResult.Spent writes among the fuel
// column's comma-separated items.
var fuelCost = regexp.MustCompile(`(?:^|, )\$([0-9]+(?:\.[0-9]+)?)(?:,|$)`)

// spentCost is the cost a fuel column gives, 0 when it gives none.
func spentCost(cell string) float64 {
	m := fuelCost.FindStringSubmatch(strings.TrimSpace(cell))
	if m == nil {
		return 0
	}
	cost, _ := strconv.ParseFloat(m[1], 64)
	return cost
}

// ledgerStoryID is the id in a ledger's story column: the one in brackets after
// the title, or the whole cell when the story had no title.
func ledgerStoryID(cell string) string {
	cell = strings.TrimSpace(cell)
	if strings.HasSuffix(cell, ")") {
		if at := strings.LastIndex(cell, " ("); at >= 0 {
			return strings.TrimSpace(cell[at+2 : len(cell)-1])
		}
	}
	return cell
}
