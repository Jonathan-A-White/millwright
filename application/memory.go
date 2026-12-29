package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	pathpkg "path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// RigFactFiles is the port the Mayor places facts through: the folder of one
// rig in a seat's rigs directory, with an about text and a facts folder of one
// file each. The vault adapter is the directory on disk. Nothing is ever
// deleted through it.
type RigFactFiles interface {
	// ReadRigFacts reads the rig's about text and the text of every file in its
	// facts folder, by file name. known is false when the seat has no folder for
	// the rig, which is not an error; a folder with no facts folder yet is known
	// and has no files.
	ReadRigFacts(ctx context.Context, seat, rig string) (about string, files map[string]string, known bool, err error)

	// WriteRigFact writes the file of one fact, making the facts folder if it is
	// not there, replacing the file if there is one, and reports where it landed.
	WriteRigFact(ctx context.Context, seat, rig, slug, text string) (string, error)

	// ReadRigEval reads the rig's eval.md, found false when it has none, which
	// is not an error.
	ReadRigEval(ctx context.Context, seat, rig string) (text string, found bool, err error)

	// WriteRigEval writes the rig's eval.md, replacing it if there is one, and
	// reports where it landed.
	WriteRigEval(ctx context.Context, seat, rig, text string) (string, error)
}

// MemoryQueryRecord is one `mw memory query` run, as the host's log keeps it:
// when, of which rig, with which terms, how many facts it hit, the subjects of
// those facts, and the story whose session ran it (empty for the Mayor's).
type MemoryQueryRecord struct {
	At       time.Time `json:"at"`
	Rig      string    `json:"rig"`
	Terms    []string  `json:"terms"`
	Hits     int       `json:"hits"`
	Subjects []string  `json:"subjects,omitempty"`
	Story    string    `json:"story,omitempty"`
}

// MemoryQueryLog is the port behind the count of what Builders query: the
// host's own log, one record a query. It is host state, never the vault.
type MemoryQueryLog interface {
	AppendMemoryQuery(ctx context.Context, record MemoryQueryRecord) error
	// ReadMemoryQueries reads every record, oldest first; no log is no records.
	ReadMemoryQueries(ctx context.Context) ([]MemoryQueryRecord, error)
}

// factSlugWords is how many words of a sentence a slug is made of by default.
const factSlugWords = 5

// Memory is mw memory: the Mayor places, replaces and retires the facts of a
// rig that is kept as facts. A verb that changes a fact commits the files it
// wrote, those alone, and pushes them when it has a Vault; no verb deletes a
// fact, so a fact's reason outlives it. (migrate removes the one memory file of
// a rig it has turned into facts, and nothing else.)
type Memory struct {
	Files RigFactFiles
	// Vault commits and pushes what a verb wrote; nil leaves that to a person.
	// A push that did not go is said on Warn.
	Vault RecordVault
	// Legacy and Head are what migrate needs: the rig's one memory file and the
	// vault's HEAD, which names the source of a line that cites no bead.
	Legacy RigLegacyFiles
	Head   func(context.Context) (string, error)
	Seat   string
	// Configured says whether the config names the rig. A configured rig the
	// seat has no folder for, and no flat memory file, is read as a facts rig
	// with no facts yet, and its first add makes the folder; nil reads every
	// rig the seat has no folder for as unknown.
	Configured func(rig string) bool
	// Budget is what a Builder may read of a rig at boot, in bytes.
	Budget int
	Now    func() time.Time
	Out    io.Writer

	// Queries logs each query and reads them back for stats; nil logs nothing.
	// Story is the story whose session runs the query, Warn where a log that
	// cannot be written is said (a query still answers).
	Queries MemoryQueryLog
	Story   string
	Warn    io.Writer

	// Landed says which of the stories ids names are closed and landed (a
	// story id that is missing from the answer, or false in it, is not); make-room
	// reads it to take the facts of landed stories on a rig too young for its
	// age rules. nil knows none landed.
	Landed func(ctx context.Context, ids []string) (map[string]bool, error)
}

// MemoryAdd is the request mw memory add makes.
type MemoryAdd struct {
	Rig, Slug, Subject, Source, Sentence string
	Kind                                 FactKind
	// MakeRoom demotes old gotchas first (MakeRoom, below) when the new line
	// would take the boot render over its budget.
	MakeRoom bool
	// NoBoot writes the fact demoted (boot: no), for a line the rig's own test
	// enforces; Question is then required: it is appended to eval.md with the
	// fact as its expect, and must put the fact in the top EvalTop results.
	NoBoot   bool
	Question string
	// NotTwin, when non-nil, is the caller's reason the new sentence is not a
	// twin of the current fact it nearly repeats (--not-twin "<why>"). Without
	// it add refuses a twin; an empty reason is refused whether or not a twin
	// is there.
	NotTwin *string
}

// MemorySupersede is the request mw memory supersede makes. The new fact keeps
// the old one's subject and kind. With By set, no new fact is written: Old is
// retired as superseded by the existing fact By, and Slug, Source and Sentence
// must be empty.
type MemorySupersede struct {
	Rig, Old, Slug, Source, Sentence, By string
	// MakeRoom demotes old facts first (MakeRoom, below) when the new sentence
	// is longer than the old one's and takes the boot render over its budget;
	// when nothing can be taken it writes the new fact demoted, with its
	// question (mw-gq6.1855).
	MakeRoom bool
}

// MemoryList is the request mw memory list makes. An empty Status lists every
// status. Current lists only the current facts and cannot be combined with a
// Status.
type MemoryList struct {
	Rig     string
	Status  FactStatus
	Oldest  bool
	Current bool
}

// MemoryQuery is the request mw memory query makes: every term must match.
type MemoryQuery struct {
	Rig   string
	Terms []string
}

func (m Memory) clock() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

// placedNow is the moment a fact is added, as Placed holds it.
func (m Memory) placedNow() string {
	return m.clock().UTC().Format(time.RFC3339)
}

func (m Memory) today() string {
	return m.clock().UTC().Format(FactDateLayout)
}

// NoFactsFolder is the refusal for a rig the seat keeps no facts folder for:
// a flat-file rig (seats/<seat>/rigs/<rig>.md) or none at all.
type NoFactsFolder struct{ Seat, Rig string }

func (e NoFactsFolder) Error() string {
	return fmt.Sprintf("no rig %q in the %s seat's memory: make seats/%s/rigs/%s/ first", e.Rig, e.Seat, e.Seat, e.Rig)
}

// readFactsFolder is the one test of whether a rig has a facts folder: it reads
// the rig's facts, and returns NoFactsFolder when the seat has no folder for
// it. Memory's verbs refuse through it and HasFactsFolder answers through it.
func readFactsFolder(ctx context.Context, files RigFactFiles, seat, rig string) (about string, text map[string]string, err error) {
	about, text, known, err := files.ReadRigFacts(ctx, seat, rig)
	if err != nil {
		return "", nil, err
	}
	if !known {
		return "", nil, NoFactsFolder{Seat: seat, Rig: rig}
	}
	return about, text, nil
}

// HasFactsFolder reports whether the seat keeps a facts folder for the rig,
// the same test mw memory's refusal makes. A flat-file rig has none.
func HasFactsFolder(ctx context.Context, files RigFactFiles, seat, rig string) (bool, error) {
	_, _, err := readFactsFolder(ctx, files, seat, rig)
	var none NoFactsFolder
	if errors.As(err, &none) {
		return false, nil
	}
	return err == nil, err
}

// FlatRigFile is where a flat-file rig's memory lives in the vault.
func FlatRigFile(seat, rig string) string {
	return fmt.Sprintf("seats/%s/rigs/%s.md", seat, rig)
}

// load reads a rig's facts, refusing a rig the seat has no folder for. The
// facts that are not whole are not in the map; a slug that names one is
// refused with why.
func (m Memory) load(ctx context.Context, rig string) (about string, files map[string]string, facts map[string]RigFact, err error) {
	about, files, err = readFactsFolder(ctx, m.Files, m.Seat, rig)
	var none NoFactsFolder
	if errors.As(err, &none) && m.configuredWithNoMemory(ctx, rig) {
		about, files, err = "", map[string]string{}, nil
	}
	if err != nil {
		return "", nil, nil, err
	}
	facts = map[string]RigFact{}
	list, _ := LoadRigFacts(files)
	for _, fact := range list {
		facts[fact.Slug] = fact
	}
	return about, files, facts, nil
}

// configuredWithNoMemory is true when the config names the rig and the seat
// keeps nothing of it, neither a facts folder nor a flat memory file: a rig new
// to the seat, whose folder the first fact written makes.
func (m Memory) configuredWithNoMemory(ctx context.Context, rig string) bool {
	if m.Configured == nil || !m.Configured(rig) {
		return false
	}
	if m.Legacy != nil {
		if kept, err := m.Legacy.ReadRigMemoryFiles(ctx, m.Seat, rig); err != nil || kept.HasMemory || kept.HasArchive {
			return false
		}
	}
	return true
}

// existing finds the fact a verb acts on, refusing a slug that is not there.
func existing(rig, slug string, files map[string]string, facts map[string]RigFact) (RigFact, error) {
	if fact, ok := facts[slug]; ok {
		return fact, nil
	}
	if _, ok := files[slug+MemoryExt]; ok {
		_, err := ParseRigFact(slug, files[slug+MemoryExt])
		return RigFact{}, fmt.Errorf("the fact %q of the rig %s is not a whole fact: %v", slug, rig, err)
	}
	return RigFact{}, fmt.Errorf("no fact %q for the rig %s", slug, rig)
}

// factLine refuses a value that has a newline in it or nothing at all.
func factLine(what, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is empty", what)
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%s must be one line, with no newline", what)
	}
	return nil
}

// FactSlug is the file name a sentence gets by default: its first five words,
// lower-case, joined by hyphens, with what is not a letter or a digit left out.
func FactSlug(sentence string) string {
	var words []string
	for _, word := range strings.Fields(sentence) {
		kept := strings.Map(func(r rune) rune {
			if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				return unicode.ToLower(r)
			}
			return -1
		}, word)
		if kept == "" {
			continue
		}
		words = append(words, kept)
		if len(words) == factSlugWords {
			break
		}
	}
	return strings.Join(words, "-")
}

// checkSlug refuses a slug that is not lower-case letters, digits and hyphens.
func checkSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("the slug is empty: give one with --slug")
	}
	for _, r := range slug {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return fmt.Errorf("the slug %q may hold only a-z, 0-9 and hyphens", slug)
		}
	}
	return nil
}

// put writes a fact and reports its path from the vault's root.
func (m Memory) put(ctx context.Context, rig string, fact RigFact) (string, error) {
	if err := fact.validate(); err != nil {
		return "", err
	}
	path, err := m.Files.WriteRigFact(ctx, m.Seat, rig, fact.Slug, fact.String())
	if err != nil {
		return "", err
	}
	fmt.Fprintln(m.Out, path)
	return factPath(m.Seat, rig, fact.Slug), nil
}

// factPath is where a fact's file is, from the vault's root.
func factPath(seat, rig, slug string) string {
	return pathpkg.Join(SeatsDir, seat, RigsDir, rig, FactsDir, strings.TrimSuffix(slug, MemoryExt)+MemoryExt)
}

// record commits what the verb wrote, under "mw memory <subject>".
func (m Memory) record(ctx context.Context, subject string, paths ...string) error {
	return recordInVault(ctx, m.Vault, m.Warn, "mw memory "+subject, paths)
}

// commitOnly is a vault that commits and leaves the push to a later write.
type commitOnly struct{ RecordVault }

// Push implements RecordVault: nothing is pushed.
func (commitOnly) Push(context.Context) (int, error) { return 0, nil }

// recordAfterRoom is record for the write of a verb that may follow a make-room,
// unpushed being the error of make-room's push when it did not go (else nil).
// The verb goes on when its own push does not go: ending is the error it is to
// end with once it has said what it wrote (pushEnding). After a make-room whose
// push did not go, the ending is the later push's when that failed too; when it
// goes it carries make-room's commit, which is said, and the ending is still
// make-room's error, so a push that did not go is never silent.
func (m Memory) recordAfterRoom(ctx context.Context, unpushed error, subject string, paths ...string) (ending, err error) {
	ending, err = pushEnding(m.record(ctx, subject, paths...))
	if unpushed == nil || ending != nil || err != nil {
		return ending, err
	}
	fmt.Fprintln(m.Out, "the second push went: it carried make-room's commit too")
	return unpushed, nil
}

// putAndRecord is put then record, for the verbs that write one fact.
func (m Memory) putAndRecord(ctx context.Context, rig string, fact RigFact, subject string) error {
	path, err := m.put(ctx, rig, fact)
	if err != nil {
		return err
	}
	return m.record(ctx, subject, path)
}

// Add writes a new current fact. It ends by saying plainly what happened:
// "added <slug>" (with the near facts named), or "not added: <why>" with the
// error returned, so the exit code matches the sentence. A push that does not
// go, make-room's or its own, does not stop it: the fact is written, "added" and
// the warnings are said and the command then ends with the push's error
// (mw-gq6.2301, mw-gq6.2388).
func (m Memory) Add(ctx context.Context, req MemoryAdd) error {
	if !req.NoBoot && strings.TrimSpace(req.Question) != "" {
		return m.notAdded(fmt.Errorf("--question goes with --boot no"))
	}
	if req.NoBoot && strings.TrimSpace(req.Question) == "" {
		return m.notAdded(fmt.Errorf("--boot no needs --question: a question that puts the fact in the top %d of the eval, so a Builder who needs it can still find it", EvalTop))
	}
	if req.NotTwin != nil && strings.TrimSpace(*req.NotTwin) == "" {
		return m.notAdded(fmt.Errorf("--not-twin needs a reason: say why the new sentence is not a twin of a current fact"))
	}
	fact, near, err := m.newFact(ctx, req)
	if err != nil {
		return m.notAdded(err)
	}
	if twin, ok := twinOf(fact, near); ok && req.NotTwin == nil {
		return m.notAdded(fmt.Errorf("it nearly repeats the current fact %s: %q; retire or supersede that one, or pass --not-twin \"<why>\" if this is not a twin", twin.Slug, twin.Sentence))
	}
	var written []string
	var unpushed error
	demotedNew := false
	if req.NoBoot {
		_, _, facts, err := m.load(ctx, req.Rig)
		if err != nil {
			return m.notAdded(err)
		}
		text, err := m.questionFinding(ctx, req.Rig, withFact(facts, fact), fact.Slug, req.Question)
		if err != nil {
			return m.notAdded(err)
		}
		if _, err := m.Files.WriteRigEval(ctx, m.Seat, req.Rig, text); err != nil {
			return m.notAdded(err)
		}
		written = append(written, pathpkg.Join(SeatsDir, m.Seat, RigsDir, req.Rig, EvalFile))
		fact.Unbooted = true
	}
	if req.MakeRoom && !req.NoBoot {
		cost, free, err := m.renderCost(ctx, req.Rig, fact)
		if err != nil {
			return m.notAdded(err)
		}
		if cost > free {
			err := m.makeRoom(ctx, req.Rig, cost, &fact, false)
			var noRoom errNoRoom
			switch {
			case errors.As(err, &noRoom):
				// Nothing can be taken (a boot render of facts all placed within
				// MakeRoomKeepDays): write the new fact demoted, found by its question.
				paths, derr := m.demoteNew(ctx, req.Rig, &fact)
				if derr != nil {
					return m.notAdded(fmt.Errorf("%w; it could not be written demoted either: %v", err, derr))
				}
				written = append(written, paths...)
				demotedNew = true
			case errors.Is(err, ErrVaultNotPushed):
				unpushed = err
			case err != nil:
				return m.notAdded(err)
			}
		}
	}
	path, err := m.put(ctx, req.Rig, fact)
	if err != nil {
		return m.notAdded(err)
	}
	// A fact written but not committed is not "not added": record's error says so.
	ending, err := m.recordAfterRoom(ctx, unpushed, "add "+req.Rig+" "+fact.Slug, append(written, path)...)
	if err != nil {
		return err
	}
	said := "added " + fact.Slug
	if demotedNew {
		said += " demoted: no room in the boot render"
	}
	if len(near) > nearShown {
		near = near[:nearShown]
	}
	for i, other := range near {
		fmt.Fprintf(m.Out, "near: %s %s\n", other.Slug, firstWords(other.Sentence, nearWords))
		if i == 0 {
			said += " (near: " + other.Slug
		} else {
			said += ", " + other.Slug
		}
	}
	if len(near) > 0 {
		said += ")"
	}
	fmt.Fprintln(m.Out, said)
	if err := m.warnPushedOutByAdd(ctx, req.Rig, fact); err != nil {
		return err
	}
	if err := m.warnOverBudget(ctx, req.Rig, fact, "add"); err != nil {
		return err
	}
	return ending
}

// demoteNew makes fact a demoted one (boot: no) with the question make-room would
// give it, which is checked to put it in the top EvalTop results over the rig's
// facts and it, and writes eval.md with that question. It returns the paths it
// wrote; the fact itself is written by Add. It is an error, writing nothing, when
// no question does.
func (m Memory) demoteNew(ctx context.Context, rig string, fact *RigFact) ([]string, error) {
	_, _, facts, err := m.load(ctx, rig)
	if err != nil {
		return nil, err
	}
	question := roomQuestion(*fact, orderedFacts(withFact(facts, *fact)), roomGotcha)
	if question == "" {
		return nil, fmt.Errorf("no question made from the first %d words of its sentence (nor its subject with them) puts it in the top %d", makeRoomQuestionWords, EvalTop)
	}
	text, err := m.questionFinding(ctx, rig, withFact(facts, *fact), fact.Slug, question)
	if err != nil {
		return nil, err
	}
	if _, err := m.Files.WriteRigEval(ctx, m.Seat, rig, text); err != nil {
		return nil, err
	}
	fact.Unbooted = true
	return []string{pathpkg.Join(SeatsDir, m.Seat, RigsDir, rig, EvalFile)}, nil
}

// warnPushedOutByAdd warns of each eval.md question that finds an expected
// fact in its top results without the fact just added, and no longer does with
// it: a new current fact ranks ahead of every recheck, superseded and retired
// one, and among the current ones by its subject and slug.
func (m Memory) warnPushedOutByAdd(ctx context.Context, rig string, added RigFact) error {
	_, _, after, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	before := make(map[string]RigFact, len(after))
	for slug, fact := range after {
		if slug != added.Slug {
			before[slug] = fact
		}
	}
	return m.warnPushedOut(ctx, rig, before, after, "a new fact, "+added.Slug+", now outranks")
}

// warnOverBudget says, after an add, that the render is over its budget and
// which command makes the room: the oldest eligible gotchas, chosen by mw. When
// make-room would take nothing (every boot fact too new, or none a question
// finds), it says so and names the demote of the fact just added, with the
// question an add with --make-room would have given it (mw-gq6.1854). verb is
// the command that grew the render, "add" or "promote" (mw-gq6.1859).
func (m Memory) warnOverBudget(ctx context.Context, rig string, added RigFact, verb string) error {
	about, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	all, _ := LoadRigFacts(files)
	size := len(RenderRigMemory(about, all))
	if m.Budget <= 0 || size <= m.Budget {
		return nil
	}
	if _, _, _, after := m.planRoom(ctx, rig, about, all, facts, nil, 0); after <= m.Budget {
		fmt.Fprintf(m.Out, "WARN: the render is %d/%d bytes, over the budget by %d bytes: run `mw memory make-room %s --bytes 0` (or %s with --make-room)\n",
			size, m.Budget, size-m.Budget, rig, verb)
		return nil
	}
	demote := fmt.Sprintf("mw memory demote %s %s --auto-question", rig, added.Slug)
	if question := roomQuestion(added, orderedFacts(facts), roomGotcha); question != "" {
		demote = fmt.Sprintf("mw memory demote %s %s --question %s", rig, added.Slug, shellQuoted(question))
	}
	remedy := "Demote the new fact: `%s` (an add with --make-room writes it demoted itself)"
	if verb == "promote" {
		remedy = "Demote the fact again: `%s` (a promote with --make-room refuses and changes nothing)"
	}
	fmt.Fprintf(m.Out, "WARN: the render is %d/%d bytes, over the budget by %d bytes, and make-room frees nothing: no gotcha or decision over %d days qualifies to demote, and a fact placed within %d days is never taken. "+remedy+"\n",
		size, m.Budget, size-m.Budget, MakeRoomDecisionDays, MakeRoomKeepDays, demote)
	return nil
}

// renderCost is how many bytes a new fact adds to the rig's boot render, and
// how many the render has free under the budget now.
func (m Memory) renderCost(ctx context.Context, rig string, fact RigFact) (cost, free int, err error) {
	about, files, _, err := m.load(ctx, rig)
	if err != nil {
		return 0, 0, err
	}
	all, _ := LoadRigFacts(files)
	before := len(RenderRigMemory(about, all))
	after := len(RenderRigMemory(about, append(all[:len(all):len(all)], fact)))
	return after - before, m.Budget - before, nil
}

// notAdded says why add wrote nothing and returns the same error.
func (m Memory) notAdded(err error) error {
	fmt.Fprintf(m.Out, "not added: %v\n", err)
	return err
}

// newFact checks an add and builds the fact to write, with the current facts near it.
func (m Memory) newFact(ctx context.Context, req MemoryAdd) (RigFact, []RigFact, error) {
	switch req.Kind {
	case FactGotcha, FactDecision:
	default:
		return RigFact{}, nil, fmt.Errorf("unknown kind %q (gotcha or decision)", req.Kind)
	}
	if err := factLine("the sentence", req.Sentence); err != nil {
		return RigFact{}, nil, err
	}
	if err := factLine("the subject", req.Subject); err != nil {
		return RigFact{}, nil, err
	}
	if err := factLine("the source", req.Source); err != nil {
		return RigFact{}, nil, err
	}
	slug, derived := req.Slug, req.Slug == ""
	if derived {
		slug = FactSlug(req.Sentence)
	}
	if err := checkSlug(slug); err != nil {
		return RigFact{}, nil, err
	}
	_, files, facts, err := m.load(ctx, req.Rig)
	if err != nil {
		return RigFact{}, nil, err
	}
	if derived {
		slug = nextFreeSlug(slug, files)
	}
	if err := m.free(req.Rig, slug, derived, files, facts); err != nil {
		return RigFact{}, nil, err
	}
	fact := RigFact{
		Slug: slug, Subject: req.Subject, Kind: req.Kind, Status: FactCurrent,
		Source: req.Source, Since: m.today(), Placed: m.placedNow(), Sentence: strings.TrimSpace(req.Sentence),
	}
	return fact, nearFacts(fact, facts), nil
}

// nearWords is how many words of a near fact's sentence add prints after its slug.
const nearWords = 8

// nearSharedWords is how many long words a current fact of another subject must
// share with a new sentence to be called near it.
const nearSharedWords = 4

// nearMinWord is the shortest word that counts toward nearSharedWords.
const nearMinWord = 5

// nearFacts are the current facts a new fact repeats or comes close to: those of
// its subject, case aside, and those of another subject that share at least
// nearSharedWords words of nearMinWord letters or more with its sentence. They
// are ranked by nearSimilarity, most similar first, and in the order query
// reads them among equals.
func nearFacts(fact RigFact, facts map[string]RigFact) []RigFact {
	words := longWords(fact.Slug + " " + fact.Sentence)
	var near []RigFact
	for _, other := range orderedFacts(facts) {
		if other.Status != FactCurrent || other.Slug == fact.Slug {
			continue
		}
		if strings.EqualFold(other.Subject, fact.Subject) {
			near = append(near, other)
			continue
		}
		shared := 0
		for word := range longWords(other.Slug + " " + other.Sentence) {
			if words[word] {
				shared++
			}
		}
		if shared >= nearSharedWords {
			near = append(near, other)
		}
	}
	sort.SliceStable(near, func(i, j int) bool {
		return nearSimilarity(fact, near[i]) > nearSimilarity(fact, near[j])
	})
	return near
}

// nearShown is the most near facts add prints: a subject with over a hundred
// facts would bury a true twin in a list of all of them.
const nearShown = 5

// twinSimilarity is the similarity (nearSimilarity) at which a near fact is a
// twin of a new one, and twinSharedWords the long words they must then share:
// a sentence of one or two long words is not called a twin by chance.
const (
	twinSimilarity  = 0.75
	twinSharedWords = 3
)

// nearSimilarity is the share of the long words of the two sentences that are
// in both: shared over all (0 to 1).
func nearSimilarity(fact, other RigFact) float64 {
	shared, all := sharedLongWords(fact, other)
	if all == 0 {
		return 0
	}
	return float64(shared) / float64(all)
}

// sharedLongWords counts the long words of two facts' sentences that are in
// both, and the distinct ones in either.
func sharedLongWords(a, b RigFact) (shared, all int) {
	aw, bw := longWords(a.Sentence), longWords(b.Sentence)
	all = len(aw)
	for word := range bw {
		if aw[word] {
			shared++
		} else {
			all++
		}
	}
	return shared, all
}

// twinOf is the near fact that is a twin of fact, the most similar one, if any.
// near is ranked, so it is the first that is one.
func twinOf(fact RigFact, near []RigFact) (RigFact, bool) {
	for _, other := range near {
		shared, _ := sharedLongWords(fact, other)
		if shared >= twinSharedWords && nearSimilarity(fact, other) >= twinSimilarity {
			return other, true
		}
	}
	return RigFact{}, false
}

// longWords are the distinct lower-case words of text of nearMinWord letters or
// digits or more.
func longWords(text string) map[string]bool {
	words := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(word) >= nearMinWord {
			words[word] = true
		}
	}
	return words
}

// firstWords is the first n words of text, joined by single spaces.
func firstWords(text string, n int) string {
	words := strings.Fields(text)
	if len(words) > n {
		words = words[:n]
	}
	return strings.Join(words, " ")
}

// free refuses a slug that already has a file, saying so plainly for a fact
// that is flagged to recheck. A slug made from the sentence (derived) says so
// and says to pass --slug, because the person never chose it.
func (m Memory) free(rig, slug string, derived bool, files map[string]string, facts map[string]RigFact) error {
	if _, taken := files[slug+MemoryExt]; !taken {
		return nil
	}
	if facts[slug].Status == FactRecheck {
		return fmt.Errorf("the fact %q of the rig %s is flagged to recheck: supersede or retire it", slug, rig)
	}
	if derived {
		return fmt.Errorf("the fact %q of the rig %s already exists: that slug was made from the first %d words of the sentence; pass --slug <new> to name the new fact", slug, rig, factSlugWords)
	}
	return fmt.Errorf("the fact %q of the rig %s already exists", slug, rig)
}

// nextFreeSlug is slug when no fact has a file of that name, else the same words
// with -2, -3 ... the first of them that is free. A slug mw made itself is never
// the reason a command is refused; a slug the caller gave is not passed here.
func nextFreeSlug(slug string, files map[string]string) string {
	free := slug
	for n := 2; ; n++ {
		if _, taken := files[free+MemoryExt]; !taken {
			return free
		}
		free = fmt.Sprintf("%s-%d", slug, n)
	}
}

// Supersede writes a new current fact in place of an old one and links the two.
func (m Memory) Supersede(ctx context.Context, req MemorySupersede) error {
	if req.By != "" {
		return m.supersedeBy(ctx, req)
	}
	if err := factLine("the sentence", req.Sentence); err != nil {
		return err
	}
	if err := factLine("the source", req.Source); err != nil {
		return err
	}
	slug, derived := req.Slug, req.Slug == ""
	if derived {
		slug = FactSlug(req.Sentence)
	}
	if err := checkSlug(slug); err != nil {
		return err
	}
	about, files, facts, err := m.load(ctx, req.Rig)
	if err != nil {
		return err
	}
	old, err := existing(req.Rig, req.Old, files, facts)
	if err != nil {
		return err
	}
	switch old.Status {
	case FactSuperseded, FactRetired:
		return fmt.Errorf("the fact %q of the rig %s is already %s", old.Slug, req.Rig, old.Status)
	}
	if derived {
		slug = nextFreeSlug(slug, files)
	}
	if slug == old.Slug {
		return fmt.Errorf("the new fact needs a slug other than %q: give one with --slug", slug)
	}
	if err := m.free(req.Rig, slug, derived, files, facts); err != nil {
		return err
	}
	// The new fact is read where the old one was: a demoted fact stays out of
	// the boot render, so a supersede never grows it.
	successor := RigFact{
		Slug: slug, Subject: old.Subject, Kind: old.Kind, Status: FactCurrent,
		Source: req.Source, Since: m.today(), Placed: m.placedNow(), Sentence: strings.TrimSpace(req.Sentence),
		Supersedes: old.Slug, Unbooted: old.Unbooted,
	}
	old.Status, old.SupersededBy = FactSuperseded, slug
	if err := successor.validate(); err != nil {
		return err
	}
	var roomPaths []string
	var unpushed error
	demotedNew := false
	if req.MakeRoom && m.Budget > 0 && !successor.Unbooted {
		cost, free := m.supersedeCost(about, files, old, successor)
		if cost > free {
			err := m.makeRoom(ctx, req.Rig, cost, &successor, false)
			var noRoom errNoRoom
			switch {
			case errors.As(err, &noRoom):
				// Nothing can be taken: write the new fact demoted, found by its question.
				paths, derr := m.demoteNew(ctx, req.Rig, &successor)
				if derr != nil {
					return fmt.Errorf("%w; the new fact could not be written demoted either: %v", err, derr)
				}
				roomPaths = paths
				demotedNew = true
			case err != nil && !errors.Is(err, ErrVaultNotPushed):
				return err
			default:
				unpushed = err
				// make-room may have demoted the old fact itself: read it again.
				_, files, facts, err = m.load(ctx, req.Rig)
				if err != nil {
					return err
				}
				if old, err = existing(req.Rig, req.Old, files, facts); err != nil {
					return err
				}
				successor.Unbooted = old.Unbooted
				old.Status, old.SupersededBy = FactSuperseded, slug
			}
		}
	}
	written, err := m.put(ctx, req.Rig, successor)
	if err != nil {
		return err
	}
	retired, err := m.put(ctx, req.Rig, old)
	if err != nil {
		return err
	}
	paths := append(roomPaths, written, retired)
	evalPath, err := m.carryEvalQuestions(ctx, req.Rig, old, successor, facts)
	if err != nil {
		return err
	}
	if evalPath != "" {
		paths = append(paths, evalPath)
	}
	ending, err := m.recordAfterRoom(ctx, unpushed, "supersede "+req.Rig+" "+old.Slug+" with "+slug, paths...)
	if err != nil {
		return err
	}
	if err := m.sayRender(ctx, req.Rig, successor); err != nil {
		return err
	}
	said := fmt.Sprintf("superseded %s with %s", old.Slug, slug)
	if demotedNew {
		said += " demoted: no room in the boot render"
	}
	fmt.Fprintln(m.Out, said)
	return ending
}

// supersedeCost is how many bytes a supersede adds to the rig's boot render (the
// old fact leaves it, the successor joins it), and how many the render has free
// under the budget now.
func (m Memory) supersedeCost(about string, files map[string]string, old, successor RigFact) (cost, free int) {
	all, _ := LoadRigFacts(files)
	after := make([]RigFact, 0, len(all)+1)
	for _, fact := range all {
		if fact.Slug == old.Slug {
			fact = old
		}
		after = append(after, fact)
	}
	after = append(after, successor)
	before := len(RenderRigMemory(about, all))
	return len(RenderRigMemory(about, after)) - before, m.Budget - before
}

// supersedeBy retires a fact as superseded by a fact that already exists, as
// `mw memory retire` with the reason 'superseded by <slug>' does, and writes no
// new fact. The fact it names must be current and another fact.
func (m Memory) supersedeBy(ctx context.Context, req MemorySupersede) error {
	if req.Slug != "" || req.Source != "" || req.Sentence != "" || req.MakeRoom {
		return fmt.Errorf("--by supersedes with a fact that already exists: give no sentence, --slug, --source or --make-room with it")
	}
	if req.By == req.Old {
		return fmt.Errorf("the fact %q cannot be superseded by itself", req.Old)
	}
	_, files, facts, err := m.load(ctx, req.Rig)
	if err != nil {
		return err
	}
	by, err := existing(req.Rig, req.By, files, facts)
	if err != nil {
		return err
	}
	if by.Status != FactCurrent {
		return fmt.Errorf("the fact %q of the rig %s is %s, not current: it cannot supersede another", by.Slug, req.Rig, by.Status)
	}
	return m.Retire(ctx, req.Rig, req.Old, "superseded by "+by.Slug)
}

// carryEvalQuestions makes the questions of eval.md that expect an old
// fact expect its successor, when they find it, so a Builder who asked for the
// old fact still finds the new one. The questions are run over the facts as
// they stand once old is superseded, which ranks it after every current fact:
// a question that still finds old keeps it and gains the successor, and one
// that no longer does has old replaced by the successor, so it still passes. A
// question that expects old and does not find the successor is warned of by
// its line number: it fails until an expect is added, or once old leaves its
// top results. It writes eval.md only if a question changed, and returns its
// path from the vault's root (empty when untouched). A demoted successor that
// no question finds is warned of too: it is out of the boot render and nothing
// reaches it.
func (m Memory) carryEvalQuestions(ctx context.Context, rig string, old, successor RigFact, facts map[string]RigFact) (string, error) {
	text, found, err := m.Files.ReadRigEval(ctx, m.Seat, rig)
	if err != nil {
		return "", err
	}
	// old is ranked as it is now, superseded: the map given holds it as it was.
	after := withFact(withFact(facts, old), successor)
	all := orderedFacts(after)
	carried := false
	if found {
		text, carried, err = m.carryExpects(text, old, successor, all)
		if err != nil {
			return "", err
		}
	}
	if carried {
		if _, err := m.Files.WriteRigEval(ctx, m.Seat, rig, text); err != nil {
			return "", err
		}
		return pathpkg.Join(SeatsDir, m.Seat, RigsDir, rig, EvalFile), nil
	}
	if found {
		if questions, err := ParseEval(text); err == nil {
			for _, q := range questions {
				if q.finds(all, successor.Slug) {
					return "", nil
				}
			}
		}
	}
	if successor.Unbooted {
		fmt.Fprintf(m.Out, "WARN: no eval question finds %s, which is out of the boot render (boot: no): add one to eval.md\n", successor.Slug)
	}
	return "", nil
}

// carryExpects is the loop of carryEvalQuestions over an eval.md text, with all
// the facts in the order query reads them, old as it now is: it returns the
// text with the expects carried and whether any was, and warns of each question
// that expects old and cannot find successor. A question is read from the
// status old has, "superseded" or "retired".
func (m Memory) carryExpects(text string, old, successor RigFact, all []RigFact) (string, bool, error) {
	questions, err := ParseEval(text)
	if err != nil {
		return "", false, err
	}
	carried := false
	for _, q := range questions {
		if !q.expects(old.Slug) {
			continue
		}
		switch {
		case q.expects(successor.Slug):
		case q.finds(all, successor.Slug):
			if q.finds(all, old.Slug) {
				text = addExpect(text, q, successor.Slug)
			} else {
				text = replaceExpect(text, q, old.Slug, successor.Slug)
			}
			carried = true
		case !q.finds(all, old.Slug):
			fmt.Fprintf(m.Out, "WARN: eval question at line %d (%s) expects %s, which is %s now, and does not find %s: it will fail until an expect is added\n", q.Line, q.Question, old.Slug, statusPhrase(old.Status), successor.Slug)
		default:
			fmt.Fprintf(m.Out, "WARN: eval question at line %d (%s) expects %s, which is %s now, and does not find %s: it passes only while %s stays in the top %d, and will fail from then until an expect is added\n", q.Line, q.Question, old.Slug, statusPhrase(old.Status), successor.Slug, old.Slug, EvalTop)
		}
	}
	return text, carried, nil
}

// statusPhrase is a fact's status as a warning says it.
func statusPhrase(s FactStatus) string {
	if s == FactRecheck {
		return "flagged to recheck"
	}
	return string(s)
}

// warnPushedOut names each question of the rig's eval.md that finds an expected
// fact in its top EvalTop among before and no longer does among after, so that
// a change to the facts does not leave mw memory eval failing with nothing said
// at the time. why finishes "which ..." in the warning, saying what changed the
// order. It reads eval.md and writes nothing.
func (m Memory) warnPushedOut(ctx context.Context, rig string, before, after map[string]RigFact, why string) error {
	text, found, err := m.Files.ReadRigEval(ctx, m.Seat, rig)
	if err != nil || !found {
		return err
	}
	questions, err := ParseEval(text)
	if err != nil {
		return err
	}
	was, now := orderedFacts(before), orderedFacts(after)
	for _, q := range questions {
		for _, slug := range q.Expect {
			if q.finds(was, slug) && !q.finds(now, slug) {
				fmt.Fprintf(m.Out, "WARN: eval question at line %d (%s) expects %s, which %s: it no longer finds it in its top %d, and will fail until an expect is added\n", q.Line, q.Question, slug, why, EvalTop)
			}
		}
	}
	return nil
}

// withFact is facts with one more, by its slug, without changing the map given.
func withFact(facts map[string]RigFact, fact RigFact) map[string]RigFact {
	out := make(map[string]RigFact, len(facts)+1)
	for slug, f := range facts {
		out[slug] = f
	}
	out[fact.Slug] = fact
	return out
}

// sayRender prints the size of the rig's boot render against its budget, and
// WARNs when it is over: it is what every Builder pays on every story. When
// make-room can take nothing, the WARN names the demote of added, the fact the
// command just wrote, with the question a --make-room would have given it
// (mw-gq6.1860). An empty added (migrate wrote many facts) names the demote with
// a <slug> placeholder (mw-gq6.1863).
func (m Memory) sayRender(ctx context.Context, rig string, added RigFact) error {
	about, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	all, _ := LoadRigFacts(files)
	size := len(RenderRigMemory(about, all))
	fmt.Fprintf(m.Out, "render %d/%d bytes\n", size, m.Budget)
	if m.Budget <= 0 || size <= m.Budget {
		return nil
	}
	if _, _, _, after := m.planRoom(ctx, rig, about, all, facts, nil, 0); after > m.Budget {
		if added.Slug == "" {
			// A command that wrote no one new fact (migrate) names no fact to demote.
			fmt.Fprintf(m.Out, "WARN: the render is over the budget by %d bytes, and make-room frees nothing: no gotcha or decision over %d days qualifies to demote, and a fact placed within %d days is never taken. Retire a fact by hand (seats/mayor/pruning.md), or demote one with `mw memory demote %s <slug> --auto-question`\n",
				size-m.Budget, MakeRoomDecisionDays, MakeRoomKeepDays, rig)
			return nil
		}
		demote := fmt.Sprintf("mw memory demote %s %s --auto-question", rig, added.Slug)
		if question := roomQuestion(added, orderedFacts(facts), roomGotcha); question != "" {
			demote = fmt.Sprintf("mw memory demote %s %s --question %s", rig, added.Slug, shellQuoted(question))
		}
		fmt.Fprintf(m.Out, "WARN: the render is over the budget by %d bytes, and make-room frees nothing: no gotcha or decision over %d days qualifies to demote, and a fact placed within %d days is never taken. Retire a fact by hand (seats/mayor/pruning.md), or demote the new fact: `%s` (a supersede with --make-room writes it demoted itself)\n",
			size-m.Budget, MakeRoomDecisionDays, MakeRoomKeepDays, demote)
		return nil
	}
	fmt.Fprintf(m.Out, "WARN: the render is over the budget by %d bytes: run `mw memory make-room %s --bytes 0` to demote the oldest eligible gotchas, or retire a fact by hand (seats/mayor/pruning.md)\n", size-m.Budget, rig)
	return nil
}

// Retire keeps a fact's sentence and gives the reason it is no longer read.
func (m Memory) Retire(ctx context.Context, rig, slug, reason string) error {
	if err := factLine("the reason", reason); err != nil {
		return err
	}
	_, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	fact, err := existing(rig, slug, files, facts)
	if err != nil {
		return err
	}
	if fact.Status == FactRetired {
		return fmt.Errorf("the fact %q of the rig %s is already retired", slug, rig)
	}
	before := facts
	fact.Status, fact.Retired, fact.Reason = FactRetired, m.today(), strings.TrimSpace(reason)
	path, err := m.put(ctx, rig, fact)
	if err != nil {
		return err
	}
	paths := []string{path}
	evalPath, err := m.settleEvalQuestions(ctx, rig, before, fact, mergedInto(fact.Reason, facts, slug))
	if err != nil {
		return err
	}
	if evalPath != "" {
		paths = append(paths, evalPath)
	}
	ending, err := pushEnding(m.record(ctx, "retire "+rig+" "+slug, paths...))
	if err != nil {
		return err
	}
	fmt.Fprintf(m.Out, "retired %s\n", slug)
	return ending
}

// settleEvalQuestions deals with the questions of eval.md that expect a fact
// just retired (old, with the facts as they were in before). A reason that
// names a current fact as the one it was merged into or superseded by
// (mergedInto) has its questions carried to that fact as supersede carries
// them: the eval.md it writes is returned by its path from the vault's root,
// empty when untouched. Any other reason leaves eval.md alone and warns of each
// question that no longer finds old.
func (m Memory) settleEvalQuestions(ctx context.Context, rig string, before map[string]RigFact, old RigFact, successor *RigFact) (string, error) {
	if successor == nil {
		return "", m.warnPushedOut(ctx, rig, before, withFact(before, old), "is retired now")
	}
	text, found, err := m.Files.ReadRigEval(ctx, m.Seat, rig)
	if err != nil || !found {
		return "", err
	}
	text, carried, err := m.carryExpects(text, old, *successor, orderedFacts(withFact(before, old)))
	if err != nil || !carried {
		return "", err
	}
	if _, err := m.Files.WriteRigEval(ctx, m.Seat, rig, text); err != nil {
		return "", err
	}
	return pathpkg.Join(SeatsDir, m.Seat, RigsDir, rig, EvalFile), nil
}

// mergedInto is the current fact a retire reason names with 'merged into
// <slug>' or 'superseded by <slug>' at its start (case does not matter, and
// quotes or a closing mark after the slug do not count), or nil when it names
// none, or one that is unknown, not current or the fact itself.
func mergedInto(reason string, facts map[string]RigFact, self string) *RigFact {
	lower := strings.ToLower(strings.TrimSpace(reason))
	for _, lead := range []string{"merged into ", "superseded by "} {
		rest, ok := strings.CutPrefix(lower, lead)
		if !ok {
			continue
		}
		word, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
		slug := strings.Trim(word, "`'\".,;:()")
		if fact, known := facts[slug]; known && slug != self && fact.Status == FactCurrent {
			return &fact
		}
	}
	return nil
}

// Recheck flags a fact as in doubt, with why appended to its reason. A flagged
// fact is not read at boot until it is superseded or retired.
func (m Memory) Recheck(ctx context.Context, rig, slug, why string) error {
	if strings.ContainsAny(why, "\r\n") {
		return fmt.Errorf("the reason must be one line, with no newline")
	}
	_, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	fact, err := existing(rig, slug, files, facts)
	if err != nil {
		return err
	}
	switch fact.Status {
	case FactSuperseded, FactRetired:
		return fmt.Errorf("the fact %q of the rig %s is already %s", slug, rig, fact.Status)
	}
	fact.Status = FactRecheck
	if why = strings.TrimSpace(why); why != "" {
		if fact.Reason != "" {
			why = fact.Reason + "; " + why
		}
		fact.Reason = why
	}
	before := facts
	ending, err := pushEnding(m.putAndRecord(ctx, rig, fact, "recheck "+rig+" "+slug))
	if err != nil {
		return err
	}
	if err := m.warnPushedOut(ctx, rig, before, withFact(before, fact), "is flagged to recheck now"); err != nil {
		return err
	}
	fmt.Fprintf(m.Out, "flagged %s to recheck\n", slug)
	return ending
}

// Demote keeps a current fact out of the boot render (boot: no). The fact stays
// current, and query and list still show it. It is refused unless some question
// of the rig's eval.md expects the fact and passes, so that a Builder who needs
// the fact can still find it. A question given appends that question, expecting
// the fact, to eval.md first; that question itself must put the fact in the top
// results (no other question stands in for it), it is checked before anything
// is written, and eval.md and the fact are committed together.
func (m Memory) Demote(ctx context.Context, rig, slug, question string) error {
	_, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	fact, err := existing(rig, slug, files, facts)
	if err != nil {
		return err
	}
	if fact.Status != FactCurrent {
		return fmt.Errorf("the fact %q of the rig %s is %s, not current", slug, rig, fact.Status)
	}
	if fact.Unbooted {
		return fmt.Errorf("the fact %q of the rig %s is already demoted", slug, rig)
	}
	var text string
	asked := strings.TrimSpace(question) != ""
	if asked {
		if text, err = m.questionFinding(ctx, rig, facts, slug, question); err != nil {
			return err
		}
	} else {
		if text, _, err = m.Files.ReadRigEval(ctx, m.Seat, rig); err != nil {
			return err
		}
		report, err := evalText(text, facts)
		if err != nil {
			return err
		}
		if !reportFinds(report.Questions, slug) {
			return fmt.Errorf("no eval question finds %s; add one to eval.md first (or give --question or --auto-question)", slug)
		}
	}
	fact.Unbooted = true
	var written []string
	if asked {
		if _, err := m.Files.WriteRigEval(ctx, m.Seat, rig, text); err != nil {
			return err
		}
		written = append(written, pathpkg.Join(SeatsDir, m.Seat, RigsDir, rig, EvalFile))
	}
	path, err := m.put(ctx, rig, fact)
	if err != nil {
		return err
	}
	ending, err := pushEnding(m.record(ctx, "demote "+rig+" "+slug, append(written, path)...))
	if err != nil {
		return err
	}
	fmt.Fprintf(m.Out, "demoted %s out of the boot render\n", slug)
	return ending
}

// DemoteAuto is Demote with the question made for it: the first of the fact's
// slug's words, the first words of its sentence and its subject with them that
// puts the fact in the top EvalTop results. When none does nothing is changed
// and it is an error.
func (m Memory) DemoteAuto(ctx context.Context, rig, slug string) error {
	_, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	fact, err := existing(rig, slug, files, facts)
	if err != nil {
		return err
	}
	question := roomQuestion(fact, orderedFacts(facts), roomLanded)
	if question == "" {
		return fmt.Errorf("no question built from the words of %s, the first words of its sentence or its subject puts it in the top %d; nothing was changed (give --question)", slug, EvalTop)
	}
	return m.Demote(ctx, rig, slug, question)
}

// reportFinds reports whether some question that expects slug passed.
func reportFinds(questions []EvalResult, slug string) bool {
	for _, q := range questions {
		if q.expects(slug) && !q.Failed {
			return true
		}
	}
	return false
}

// questionFinding is eval.md with question appended, expecting slug, after
// checking over facts that this question itself (no earlier one stands in for
// it) puts the fact in the top EvalTop results. Nothing is written.
func (m Memory) questionFinding(ctx context.Context, rig string, facts map[string]RigFact, slug, question string) (string, error) {
	question = strings.TrimSpace(question)
	if err := factLine("the question", question); err != nil {
		return "", err
	}
	text, _, err := m.Files.ReadRigEval(ctx, m.Seat, rig)
	if err != nil {
		return "", err
	}
	text = appendEvalQuestion(text, question, slug)
	report, err := evalText(text, facts)
	if err != nil {
		return "", err
	}
	if n := len(report.Questions); n == 0 || !reportFinds(report.Questions[n-1:], slug) {
		return "", fmt.Errorf("no eval question finds %s: the question %q does not put it in the top %d; nothing was changed", slug, question, EvalTop)
	}
	return text, nil
}

// appendEvalQuestion adds a Q and its expect to an eval.md text, a blank line
// after what is there.
func appendEvalQuestion(text, question, slug string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if text != "" && !strings.HasSuffix(text, "\n\n") {
		text += "\n"
	}
	return text + "Q: " + question + "\nexpect: " + slug + "\n"
}

// Promote puts a demoted fact back into the boot render. It grows the render by
// the fact's line: when that takes it over the budget, a plain promote says so
// as add does (warnOverBudget); with makeRoom it first makes room as add
// --make-room does, and when nothing can be taken it refuses and changes
// nothing, the fact staying demoted (mw-gq6.1859). A push that does not go,
// make-room's or its own, does not stop it: the fact is promoted, "promoted" and
// the warnings are said and the command then ends with the push's error
// (mw-gq6.2345, mw-gq6.2388).
func (m Memory) Promote(ctx context.Context, rig, slug string, makeRoom bool) error {
	_, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	fact, err := existing(rig, slug, files, facts)
	if err != nil {
		return err
	}
	if !fact.Unbooted {
		return fmt.Errorf("the fact %q of the rig %s is not demoted", slug, rig)
	}
	fact.Unbooted = false
	var unpushed error
	if makeRoom && m.Budget > 0 {
		cost, free, err := m.renderCost(ctx, rig, fact)
		if err != nil {
			return err
		}
		if cost > free {
			err := m.makeRoom(ctx, rig, cost, &fact, false)
			var noRoom errNoRoom
			switch {
			case errors.As(err, &noRoom):
				fmt.Fprintf(m.Out, "not promoted: %v\n", err)
				return err
			case errors.Is(err, ErrVaultNotPushed):
				unpushed = err
			case err != nil:
				return err
			}
		}
	}
	path, err := m.put(ctx, rig, fact)
	if err != nil {
		return err
	}
	ending, err := m.recordAfterRoom(ctx, unpushed, "promote "+rig+" "+slug, path)
	if err != nil {
		return err
	}
	fmt.Fprintf(m.Out, "promoted %s into the boot render\n", slug)
	if err := m.warnOverBudget(ctx, rig, fact, "promote"); err != nil {
		return err
	}
	return ending
}

// NearFullPercent is how full, of its budget, a rig's boot render is called
// near full: the point past which a new fact may well be sent to search only.
const NearFullPercent = 95

// NewestSearchOnly is how many of a rig's newest facts sit outside the boot
// render: the current facts demoted (boot: no) that are newer, by their since
// date, than every current fact in the render. A fact of the same day as the
// newest one in the render is not counted, and 0 means the newest fact is read
// at boot. A demoted old fact, older than something in the render, is no new
// fact and is not counted.
func NewestSearchOnly(facts []RigFact) int {
	newestBooted := ""
	for _, fact := range facts {
		if fact.Status == FactCurrent && !fact.Unbooted && fact.Since > newestBooted {
			newestBooted = fact.Since
		}
	}
	count := 0
	for _, fact := range facts {
		if fact.Status == FactCurrent && fact.Unbooted && fact.Since > newestBooted {
			count++
		}
	}
	return count
}

// statusRank puts the facts a Builder reads first.
func statusRank(s FactStatus) int {
	switch s {
	case FactCurrent:
		return 0
	case FactRecheck:
		return 1
	case FactSuperseded:
		return 2
	}
	return 3
}

// List prints one line a fact — slug, status, kind, [subject], since, source —
// the files that are not whole, and the size of what a Builder reads against
// the budget.
func (m Memory) List(ctx context.Context, req MemoryList) error {
	switch req.Status {
	case "", FactCurrent, FactRecheck, FactSuperseded, FactRetired:
	default:
		return fmt.Errorf("unknown status %q (current, recheck, superseded or retired)", req.Status)
	}
	if req.Current && req.Status != "" {
		return fmt.Errorf("--current and --status both choose which facts to list: use one")
	}
	if req.Current {
		req.Status = FactCurrent
	}
	about, files, _, err := m.load(ctx, req.Rig)
	if err != nil {
		return err
	}
	all, skipped := LoadRigFacts(files)
	shown := make([]RigFact, 0, len(all))
	for _, fact := range all {
		if req.Status == "" || fact.Status == req.Status {
			shown = append(shown, fact)
		}
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := shown[i], shown[j]
		if req.Oldest {
			if a.Since != b.Since {
				return a.Since < b.Since
			}
			return a.Slug < b.Slug
		}
		if statusRank(a.Status) != statusRank(b.Status) {
			return statusRank(a.Status) < statusRank(b.Status)
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Slug < b.Slug
	})
	for _, fact := range shown {
		status := string(fact.Status)
		if fact.Unbooted {
			status += " boot:no"
		}
		fmt.Fprintf(m.Out, "%s  %s  %s  [%s]  %s  %s\n", fact.Slug, status, fact.Kind, fact.Subject, fact.Since, fact.Source)
	}
	for _, why := range skipped {
		fmt.Fprintf(m.Out, "skipped: %s\n", why)
	}
	size := len(RenderRigMemory(about, all))
	fmt.Fprintf(m.Out, "render %d/%d bytes\n", size, m.Budget)
	if unseen := NewestSearchOnly(all); unseen > 0 && m.Budget > 0 && size*100 >= m.Budget*NearFullPercent {
		fmt.Fprintf(m.Out, "%d of the newest facts are search-only: run `mw memory make-room %s --bytes N` (seats/mayor/pruning.md)\n", unseen, req.Rig)
	}
	return nil
}

// wordHas reports whether term starts a word of text: it is found there with
// nothing but a non-letter, non-digit (or the start) before it. Both are
// already lower-case, so a whole word and the start of one both match.
func wordHas(text, term string) bool {
	for from := 0; ; {
		at := strings.Index(text[from:], term)
		if at < 0 {
			return false
		}
		at += from
		if at == 0 {
			return true
		}
		if before, _ := utf8.DecodeLastRuneInString(text[:at]); !unicode.IsLetter(before) && !unicode.IsDigit(before) {
			return true
		}
		from = at + 1
	}
}

// matches reports whether every term starts a word of the fact's subject,
// sentence, slug or source.
func (f RigFact) matches(terms []string) bool {
	fields := []string{
		strings.ToLower(f.Subject), strings.ToLower(f.Sentence),
		strings.ToLower(f.Slug), strings.ToLower(f.Source),
	}
	for _, term := range terms {
		found := false
		for _, field := range fields {
			if wordHas(field, term) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// queryLine is a fact as mw memory query prints it: 'slug  status  [subject]
// sentence (source)', then, for a superseded fact, its successor and, for a
// retired one, when and why.
func queryLine(f RigFact) string {
	line := fmt.Sprintf("%s  %s  [%s]  %s (%s)", f.Slug, f.Status, f.Subject, f.Sentence, f.Source)
	switch f.Status {
	case FactSuperseded:
		if f.SupersededBy != "" {
			line += "  superseded by " + f.SupersededBy
		}
	case FactRetired:
		line += "  retired " + f.Retired
		if f.Reason != "" {
			line += ": " + f.Reason
		}
	}
	return line
}

// related is the facts, other than the hits, that share a hit's subject or lie
// along a hit's supersedes chain in either direction.
func related(hits []RigFact, all []RigFact, bySlug map[string]RigFact) []RigFact {
	hit := map[string]bool{}
	subjects := map[string]bool{}
	for _, f := range hits {
		hit[f.Slug] = true
		subjects[f.Subject] = true
	}
	near := map[string]bool{}
	for _, f := range hits {
		for _, next := range []func(RigFact) string{
			func(f RigFact) string { return f.SupersededBy },
			func(f RigFact) string { return f.Supersedes },
		} {
			for at, seen := f, map[string]bool{f.Slug: true}; ; {
				slug := next(at)
				fact, ok := bySlug[slug]
				if slug == "" || !ok || seen[slug] {
					break
				}
				seen[slug] = true
				near[slug] = true
				at = fact
			}
		}
	}
	var out []RigFact
	for _, f := range all {
		if !hit[f.Slug] && (subjects[f.Subject] || near[f.Slug]) {
			out = append(out, f)
		}
	}
	return out
}

// byReading puts the facts a Builder reads first: current, then by subject and slug.
func byReading(facts []RigFact) {
	sort.SliceStable(facts, func(i, j int) bool {
		a, b := facts[i], facts[j]
		if statusRank(a.Status) != statusRank(b.Status) {
			return statusRank(a.Status) < statusRank(b.Status)
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Slug < b.Slug
	})
}

// orderedFacts is every fact in the order a Builder reads them.
func orderedFacts(bySlug map[string]RigFact) []RigFact {
	all := make([]RigFact, 0, len(bySlug))
	for _, fact := range bySlug {
		all = append(all, fact)
	}
	byReading(all)
	return all
}

// Query prints the facts of a rig, of every status, in which every term starts
// a word of the subject, sentence, slug or source (case does not matter), then
// the facts related to them, each marked related. It reads files only. It is
// an error when nothing matches.
func (m Memory) Query(ctx context.Context, req MemoryQuery) error {
	terms := make([]string, 0, len(req.Terms))
	for _, term := range req.Terms {
		if term = strings.ToLower(strings.TrimSpace(term)); term != "" {
			terms = append(terms, term)
		}
	}
	if len(terms) == 0 {
		return fmt.Errorf("give at least one term to look for")
	}
	_, _, bySlug, err := m.load(ctx, req.Rig)
	if err != nil {
		return err
	}
	all := orderedFacts(bySlug)
	var hits []RigFact
	for _, fact := range all {
		if fact.matches(terms) {
			hits = append(hits, fact)
		}
	}
	m.logQuery(ctx, req.Rig, terms, hits)
	if len(hits) == 0 {
		return fmt.Errorf("no fact matches %s in the rig %s", strings.Join(terms, " "), req.Rig)
	}
	for _, fact := range hits {
		fmt.Fprintln(m.Out, queryLine(fact))
	}
	for _, fact := range related(hits, all, bySlug) {
		fmt.Fprintln(m.Out, queryLine(fact)+"  related")
	}
	return nil
}

// logQuery records a query in the host's log. A log that cannot be written is
// warned of and does not fail the query.
func (m Memory) logQuery(ctx context.Context, rig string, terms []string, hits []RigFact) {
	if m.Queries == nil {
		return
	}
	seen := map[string]bool{}
	var subjects []string
	for _, fact := range hits {
		if !seen[fact.Subject] {
			seen[fact.Subject] = true
			subjects = append(subjects, fact.Subject)
		}
	}
	sort.Strings(subjects)
	record := MemoryQueryRecord{At: m.clock().UTC(), Rig: rig, Terms: terms, Hits: len(hits), Subjects: subjects, Story: m.Story}
	if err := m.Queries.AppendMemoryQuery(ctx, record); err != nil && m.Warn != nil {
		fmt.Fprintf(m.Warn, "the query was not logged: %v\n", err)
	}
}

// SubjectQueryCounts is how many queries of a rig, at or after since (zero for
// all of them), hit each subject.
func SubjectQueryCounts(records []MemoryQueryRecord, rig string, since time.Time) map[string]int {
	counts := map[string]int{}
	for _, record := range records {
		if record.Rig != rig || record.At.Before(since) {
			continue
		}
		for _, subject := range record.Subjects {
			counts[subject]++
		}
	}
	return counts
}

// TopSubjectsLimit is how many subjects a Builder's boot names.
const TopSubjectsLimit = 10

// TopSubjects names at most n subjects of facts, the most queried first, then
// the one with the most facts, then by name. A subject no fact has is left out
// however often it was queried.
func TopSubjects(facts []RigFact, queries map[string]int, n int) []string {
	held := map[string]int{}
	for _, fact := range facts {
		held[fact.Subject]++
	}
	subjects := make([]string, 0, len(held))
	for subject := range held {
		subjects = append(subjects, subject)
	}
	sort.Slice(subjects, func(i, j int) bool {
		a, b := subjects[i], subjects[j]
		switch {
		case queries[a] != queries[b]:
			return queries[a] > queries[b]
		case held[a] != held[b]:
			return held[a] > held[b]
		}
		return a < b
	})
	if len(subjects) > n {
		subjects = subjects[:n]
	}
	return subjects
}

// MemoryStats is the request mw memory stats makes. An empty Since is a week.
type MemoryStats struct {
	Rig, Since string
}

// Stats prints how often a rig's memory was queried since a time, how many of
// the queries found nothing, and the subjects they hit, most first.
func (m Memory) Stats(ctx context.Context, req MemoryStats) error {
	if m.Queries == nil {
		return fmt.Errorf("there is no query log on this host")
	}
	if _, _, _, err := m.load(ctx, req.Rig); err != nil {
		return err
	}
	text := req.Since
	if text == "" {
		text = "7d"
	}
	from, err := ParseReportSince(text, m.clock())
	if err != nil {
		return err
	}
	records, err := m.Queries.ReadMemoryQueries(ctx)
	if err != nil {
		return err
	}
	queries, empty := 0, 0
	for _, record := range records {
		if record.Rig != req.Rig || record.At.Before(from) {
			continue
		}
		queries++
		if record.Hits == 0 {
			empty++
		}
	}
	noun := "queries"
	if queries == 1 {
		noun = "query"
	}
	fmt.Fprintf(m.Out, "%s: %d %s since %s, %d found nothing\n", req.Rig, queries, noun, from.Format(LedgerDate), empty)
	counts := SubjectQueryCounts(records, req.Rig, from)
	subjects := make([]string, 0, len(counts))
	for subject := range counts {
		subjects = append(subjects, subject)
	}
	sort.Slice(subjects, func(i, j int) bool {
		if counts[subjects[i]] != counts[subjects[j]] {
			return counts[subjects[i]] > counts[subjects[j]]
		}
		return subjects[i] < subjects[j]
	})
	for i, subject := range subjects {
		if i == 0 {
			fmt.Fprintln(m.Out, "subjects queried, most first:")
		}
		fmt.Fprintf(m.Out, "  %3d  %s\n", counts[subject], subject)
	}
	return nil
}

// errNoRoom is the error makeRoom returns when the facts that qualify cannot free
// the bytes asked and it changed nothing; add --make-room then writes the new fact
// demoted instead (demoteNew).
type errNoRoom struct{ error }

func (e errNoRoom) Unwrap() error { return e.error }

// MakeRoomKeepDays is how recent a fact's since may be for make-room to leave it
// in the boot render: a fact placed within this many days is not demoted.
const MakeRoomKeepDays = 2

// MakeRoomDecisionDays is how old a decision's since must be for make-room to
// take it, once no gotcha qualifies: a Builder in flight still relies on a newer one.
const MakeRoomDecisionDays = 14

// makeRoomQuestionWords is how many words of a fact's sentence make the eval
// question that finds it once it is demoted.
const makeRoomQuestionWords = 8

// MemoryMakeRoom is the request mw memory make-room makes: demote boot facts
// until the render has Bytes free under the budget. DryRun prints the plan and
// writes nothing.
type MemoryMakeRoom struct {
	Rig    string
	Bytes  int
	DryRun bool
}

// roomMove is one demotion make-room has planned, with the question that will
// find the fact in eval.md.
type roomMove struct {
	slug, question string
	tier           int
}

// MakeRoom demotes current boot facts, one by one, until the render has Bytes
// free under the budget. It chooses by a fixed rule: the gotchas first, then, only
// when they do not free enough, the decisions with a since over
// MakeRoomDecisionDays days old, then a decision whose subject is one file, not
// 'general', placed over MakeRoomKeepDays days ago, then, for a rig too young for
// those rules, a gotcha or decision placed over MakeRoomKeepDays days ago whose
// source is a story that is closed and landed (Landed); last, a gotcha or decision
// whose subject is one file and whose placed time is over MakeRoomKeepDays days
// ago (a Builder whose story names that file still reads it at boot), the one
// placed longest ago first; never a fact placed within MakeRoomKeepDays days,
// whichever the tier, so lines placed in one sitting stay together; never a sentence beginning 'His ' or holding 'the
// Governor', "Governor's" or 'his words' (a phrase that only asks his
// confirmation, 'the Governor to confirm', or that is quoted as an example, is
// not his word); never an aged one with
// a since within MakeRoomKeepDays days, except by that last rule; the oldest since first, then, of one day, the
// one placed first (the moment it was added), then the subject least queried (as
// stats counts), then by slug. Each goes through Demote with
// a question that is checked to put it in the top EvalTop results: the first
// words of its own sentence (a decision gets a second question first: its
// subject's words plus those first words); a file's decision or a landed
// story's fact is asked by its slug's words first. A fact no question finds is
// skipped for the next. When the facts that qualify cannot free enough, nothing
// is changed and it is an error. A demotion whose push does not go does not stop
// the rest (makeRoom).
func (m Memory) MakeRoom(ctx context.Context, req MemoryMakeRoom) error {
	if req.Bytes < 0 {
		return fmt.Errorf("--bytes must be 0 or more")
	}
	return m.makeRoom(ctx, req.Rig, req.Bytes, nil, req.DryRun)
}

// makeRoom is MakeRoom; extra is a fact about to be added, which the questions
// must still find their facts beside once it is there. A demotion whose push
// does not go does not stop the rest: they are committed without a push of their
// own, left to a later push (a caller's own, or mw sync), and that first push's
// error (ErrVaultNotPushed) is returned once they are made. A demotion whose
// commit fails stops there; its error names the demotions before it that are
// committed and not pushed, in words only, so it is no ErrVaultNotPushed.
func (m Memory) makeRoom(ctx context.Context, rig string, bytes int, extra *RigFact, dryRun bool) error {
	if m.Budget <= 0 {
		return fmt.Errorf("there is no boot render budget to make room under")
	}
	about, files, facts, err := m.load(ctx, rig)
	if err != nil {
		return err
	}
	all, _ := LoadRigFacts(files)
	size := len(RenderRigMemory(about, all))
	if m.Budget-size >= bytes {
		fmt.Fprintf(m.Out, "render %d/%d bytes, %d free: nothing to demote\n", size, m.Budget, m.Budget-size)
		return nil
	}
	moves, skipped, held, after := m.planRoom(ctx, rig, about, all, facts, extra, bytes)
	decisionsSkipped := held
	for _, fact := range all {
		if fact.Status == FactCurrent && !fact.Unbooted && (fact.Kind == FactGotcha || fact.Kind == FactDecision) && namesTheGovernor(fact) {
			fmt.Fprintf(m.Out, "skipped %s (the Governor's)\n", fact.Slug)
		}
	}
	for _, c := range skipped {
		fact := c.fact
		switch {
		case c.tier >= roomFileDecision:
			if fact.Kind == FactDecision {
				decisionsSkipped++
			}
			fmt.Fprintf(m.Out, "skipped %s: no question from its slug's words, the first %d words of its sentence or its subject with them puts it in the top %d of an eval question\n", fact.Slug, makeRoomQuestionWords, EvalTop)
		case fact.Kind == FactDecision:
			decisionsSkipped++
			fmt.Fprintf(m.Out, "skipped %s: neither the first %d words of its sentence nor its subject with them put it in the top %d of an eval question\n", fact.Slug, makeRoomQuestionWords, EvalTop)
		default:
			fmt.Fprintf(m.Out, "skipped %s: the first %d words of its sentence do not put it in the top %d of an eval question\n", fact.Slug, makeRoomQuestionWords, EvalTop)
		}
	}
	if m.Budget-after < bytes {
		noun := "decisions"
		if decisionsSkipped == 1 {
			noun = "decision"
		}
		return errNoRoom{fmt.Errorf("make-room can leave %d bytes free at most, not the %d asked (render %d/%d now): no gotcha or decision over %d days qualifies to demote, and a fact placed within %d days is never taken (%d %s skipped for their age or their question); nothing was changed",
			m.Budget-after, bytes, size, m.Budget, MakeRoomDecisionDays, MakeRoomKeepDays, decisionsSkipped, noun)}
	}
	fmt.Fprintf(m.Out, "render before: %d/%d bytes\n", size, m.Budget)
	var unpushed error
	var notSent []string // the demotions committed and not pushed
	for _, move := range moves {
		if dryRun {
			fmt.Fprintf(m.Out, "would demote %s  (Q: %s)\n  %s (tier: %s)\n", move.slug, move.question, move.slug, roomTierNames[move.tier])
			continue
		}
		if err := m.Demote(ctx, rig, move.slug, move.question); err != nil {
			if !errors.Is(err, ErrVaultNotPushed) {
				if unpushed != nil {
					// %v: a caller goes on past ErrVaultNotPushed, and this commit failed.
					return fmt.Errorf("%w; the demotions before it are committed and not pushed (%s): %v", err, strings.Join(notSent, ", "), unpushed)
				}
				return err
			}
			// m is a copy: the caller's vault still pushes.
			unpushed, m.Vault = err, commitOnly{m.Vault}
		}
		if unpushed != nil {
			notSent = append(notSent, move.slug)
		}
		fmt.Fprintf(m.Out, "make-room took %s (tier: %s)\n", move.slug, roomTierNames[move.tier])
	}
	fmt.Fprintf(m.Out, "render after: %d/%d bytes\n", after, m.Budget)
	return unpushed
}

// The tiers of facts make-room takes, in the order it takes them.
const (
	// roomGotcha is a gotcha placed over MakeRoomKeepDays days ago.
	roomGotcha = iota
	// roomOldDecision is a decision placed over MakeRoomDecisionDays days ago.
	roomOldDecision
	// roomFileDecision is a decision whose subject is one file, placed over
	// MakeRoomKeepDays days ago.
	roomFileDecision
	// roomLanded is a gotcha or decision placed over MakeRoomKeepDays days ago
	// whose source is a story that is closed and landed: a fact placed within
	// those days is never taken, whatever its story.
	roomLanded
	// roomFileFact is a gotcha or decision whose subject is one file and which
	// was placed over MakeRoomKeepDays days ago (by its placed time, not its
	// since): tried last. A Builder whose story names the file still reads it
	// first at boot (RenderBootMemory), so no reader that needs it is lost. A
	// fact placed within those days is never taken by any tier (roomFresh).
	roomFileFact
)

// roomTierNames are the tiers' names as make-room says them, indexed by tier.
var roomTierNames = [...]string{"old gotcha", "old decision", "file decision", "landed story", "file fact"}

// roomCandidate is a fact make-room may take and the tier it falls in.
type roomCandidate struct {
	fact RigFact
	tier int
}

// planRoom chooses the demotions that free bytes, without writing anything, and
// returns them, the facts it passed over because no question of its own would
// find them, how many decisions it held back for being too new, and the render
// size once the demotions are made.
func (m Memory) planRoom(ctx context.Context, rig, about string, all []RigFact, facts map[string]RigFact, extra *RigFact, bytes int) (moves []roomMove, skipped []roomCandidate, held, size int) {
	counts := map[string]int{}
	if m.Queries != nil {
		if records, err := m.Queries.ReadMemoryQueries(ctx); err == nil {
			counts = SubjectQueryCounts(records, rig, m.clock().UTC().AddDate(0, 0, -7))
		}
	}
	// Questions are checked against every fact, the one about to be added too: a
	// demotion changes which facts are read at boot, never what a query finds.
	known := facts
	if extra != nil {
		known = withFact(facts, *extra)
	}
	queried := orderedFacts(known)

	landed := m.landedStories(ctx, all)
	var candidates []roomCandidate
	for _, fact := range all {
		if tier, ok := m.roomTier(fact, landed); ok {
			candidates = append(candidates, roomCandidate{fact, tier})
		} else if namesOneFile(fact.Subject) && m.roomBase(fact) && !m.roomFresh(fact) {
			candidates = append(candidates, roomCandidate{fact, roomFileFact})
		} else if m.roomDecisionTooNew(fact) {
			held++
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		switch {
		case a.tier != b.tier:
			return a.tier < b.tier
		case a.fact.Since != b.fact.Since:
			return a.fact.Since < b.fact.Since
		case a.fact.Placed != b.fact.Placed:
			// One day's facts tie on Since: the one placed last goes last, so
			// the fact just added is not the first of its day to be demoted.
			// A fact with no Placed is older than any that has one.
			return a.fact.Placed < b.fact.Placed
		case counts[a.fact.Subject] != counts[b.fact.Subject]:
			return counts[a.fact.Subject] < counts[b.fact.Subject]
		}
		return a.fact.Slug < b.fact.Slug
	})

	working := append([]RigFact(nil), all...)
	size = len(RenderRigMemory(about, working))
	for _, c := range candidates {
		if m.Budget-size >= bytes {
			break
		}
		fact := c.fact
		question := roomQuestion(fact, queried, c.tier)
		if question == "" {
			skipped = append(skipped, c)
			continue
		}
		for i := range working {
			if working[i].Slug == fact.Slug {
				working[i].Unbooted = true
			}
		}
		size = len(RenderRigMemory(about, working))
		moves = append(moves, roomMove{slug: fact.Slug, question: question, tier: c.tier})
	}
	return moves, skipped, held, size
}

// roomFresh reports whether a fact was placed within MakeRoomKeepDays days, which
// no tier of make-room takes: by its placed time when it has one, else by its
// since. A Builder's lines placed minutes apart stay in the render together.
func (m Memory) roomFresh(fact RigFact) bool {
	if placed, err := time.Parse(time.RFC3339, fact.Placed); err == nil {
		return placed.After(m.clock().UTC().AddDate(0, 0, -MakeRoomKeepDays))
	}
	return !m.sinceBefore(fact, MakeRoomKeepDays)
}

// roomQuestionTerms is how many non-stop terms make-room's questions have at
// least: a question of fewer loses the top EvalTop to newer facts as a rig grows.
const roomQuestionTerms = 4

// roomQuestion is the first question that puts fact in the top EvalTop results
// over queried, or "". A gotcha or decision taken for its age is asked by the
// first words of its sentence (a decision then by its subject with them); one
// taken as a file's decision or for its landed story is asked by its slug's
// words first, then by those. A question of at least roomQuestionTerms terms is
// preferred: when none of those has so many, the sentence's next words are
// added to it until it has, and only when that finds nothing does a shorter
// question that does stand.
func roomQuestion(fact RigFact, queried []RigFact, tier int) string {
	sentence := firstWords(fact.Sentence, makeRoomQuestionWords)
	var tries []string
	switch {
	case tier >= roomFileDecision:
		tries = []string{slugQuestion(fact.Slug), sentence, fact.Subject + " " + sentence}
	case fact.Kind == FactDecision:
		tries = []string{sentence, fact.Subject + " " + sentence}
	default:
		tries = []string{sentence}
	}
	finds := func(question string) bool {
		q := EvalQuestion{Question: question}
		return len(q.Terms()) > 0 && q.finds(queried, fact.Slug)
	}
	var short []string
	for _, question := range tries {
		if len((EvalQuestion{Question: question}).Terms()) < roomQuestionTerms {
			short = append(short, question)
		} else if finds(question) {
			return question
		}
	}
	words := strings.Fields(fact.Sentence)
	prefixes := []string{""}
	if fact.Kind == FactDecision || tier >= roomFileDecision {
		prefixes = append(prefixes, fact.Subject+" ")
	}
	for _, prefix := range prefixes {
		for n := makeRoomQuestionWords + 1; n <= len(words); n++ {
			question := prefix + strings.Join(words[:n], " ")
			if len((EvalQuestion{Question: question}).Terms()) >= roomQuestionTerms {
				if finds(question) {
					return question
				}
				break
			}
		}
	}
	for _, question := range short {
		if finds(question) {
			return question
		}
	}
	return ""
}

// slugQuestion is a slug's words as an eval question: each starts a word of the
// slug, so every one of them matches the fact itself.
func slugQuestion(slug string) string {
	return strings.ReplaceAll(slug, "-", " ")
}

// roomTier is the tier a fact falls in, false when make-room may not take it.
// landed says which story ids are closed and landed. A fact placed within
// MakeRoomKeepDays days is in no tier, whatever its since (roomFresh).
func (m Memory) roomTier(fact RigFact, landed map[string]bool) (int, bool) {
	if !m.roomBase(fact) || m.roomFresh(fact) {
		return 0, false
	}
	switch {
	case fact.Kind == FactGotcha && m.sinceBefore(fact, MakeRoomKeepDays):
		return roomGotcha, true
	case fact.Kind == FactDecision && m.sinceBefore(fact, MakeRoomDecisionDays):
		return roomOldDecision, true
	case fact.Kind == FactDecision && namesOneFile(fact.Subject) && m.sinceBefore(fact, MakeRoomKeepDays):
		return roomFileDecision, true
	case landed[fact.Source] && m.sinceBefore(fact, MakeRoomKeepDays):
		return roomLanded, true
	}
	return 0, false
}

// namesOneFile reports whether a subject is one file: a path or a file name
// (application/note.go, README.md), not a word such as 'general'.
func namesOneFile(subject string) bool {
	return subject != "general" && strings.ContainsAny(subject, "/.")
}

// StoryLanded reports whether a story is closed and landed: closed, and not
// closed as superseded or as never released.
func StoryLanded(d StoryDetail) bool {
	if d.Status != StatusClosed {
		return false
	}
	reason := strings.ToLower(strings.TrimSpace(d.CloseReason))
	return !strings.HasPrefix(reason, "superseded") && !strings.Contains(reason, "never released")
}

// landedStories asks Landed which of the stories the boot facts cite are closed
// and landed. A source that is not a story id (rig@sha, mayor:<date>) is not
// asked about. nil, with a word on Warn, when it cannot be read.
func (m Memory) landedStories(ctx context.Context, all []RigFact) map[string]bool {
	if m.Landed == nil {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, fact := range all {
		if m.roomBase(fact) && !seen[fact.Source] && !strings.ContainsAny(fact.Source, "@: ") {
			seen[fact.Source] = true
			ids = append(ids, fact.Source)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	landed, err := m.Landed(ctx, ids)
	if err != nil {
		if m.Warn != nil {
			fmt.Fprintf(m.Warn, "WARN: could not read which stories landed, so make-room takes none for that: %v\n", err)
		}
		return nil
	}
	return landed
}

// roomDecisionTooNew reports whether a fact is a decision make-room would take
// but for its age.
func (m Memory) roomDecisionTooNew(fact RigFact) bool {
	return m.roomBase(fact) && fact.Kind == FactDecision && (!m.sinceBefore(fact, MakeRoomDecisionDays) || m.roomFresh(fact))
}

// roomBase is what any fact make-room takes must be: current, in the boot
// render, and not the Governor's own word.
func (m Memory) roomBase(fact RigFact) bool {
	if fact.Status != FactCurrent || fact.Unbooted {
		return false
	}
	return !namesTheGovernor(fact)
}

// namesTheGovernor reports whether a fact's sentence is the Governor's own
// word, by any of its phrases anywhere in it, as written: 'the Governor',
// "Governor's" or 'his words', or an opening 'His ' (mw-gq6.1000). A phrase that
// only asks for his confirmation ('the Governor to confirm', "the Governor's to
// choose": a Builder's decision placed PROVISIONAL) does not make it his
// (mw-gq6.1468), nor does a phrase quoted as an example, in single or double
// quotes ('the Governor', "Governor's"): a fact about the guard is not his
// word (mw-gq6.1501). A phrase asserted outside quotes still is.
func namesTheGovernor(fact RigFact) bool {
	if strings.HasPrefix(fact.Sentence, "His ") {
		return true
	}
	sentence := askForConfirmation.ReplaceAllString(fact.Sentence, "")
	sentence = quotedPhrase.ReplaceAllString(sentence, "$1")
	sentence = doubleQuotedPhrase.ReplaceAllString(sentence, "")
	for _, phrase := range []string{"the Governor", "Governor's", "his words"} {
		if strings.Contains(sentence, phrase) {
			return true
		}
	}
	return false
}

// askForConfirmation matches the words of a Builder's decision that ask the
// Governor to confirm or choose, which are not his word.
var askForConfirmation = regexp.MustCompile(`(?:the )?Governor(?:'s)? to (?:confirm|choose)`)

// quotedPhrase matches a single-quoted span holding one of his phrases, opened
// after a space or bracket (so the apostrophe of "Governor's" opens none) and
// holding no apostrophe; doubleQuotedPhrase the same in double quotes. A fact
// that quotes a phrase as an example is about it, not his word (mw-gq6.1501).
var (
	quotedPhrase       = regexp.MustCompile(`(^|[\s(])'[^']*(?:the Governor|Governor's|his words)[^']*'`)
	doubleQuotedPhrase = regexp.MustCompile(`"[^"]*(?:the Governor|Governor's|his words)[^"]*"`)
)

// sinceBefore reports whether a fact's since is more than days days ago.
func (m Memory) sinceBefore(fact RigFact, days int) bool {
	placed, err := time.Parse(FactDateLayout, fact.Since)
	if err != nil {
		return false
	}
	newest := m.clock().UTC().AddDate(0, 0, -days).Format(FactDateLayout)
	return placed.Format(FactDateLayout) < newest
}
