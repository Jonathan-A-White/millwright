// Package domain holds the factory's vocabulary as value types: Story, Path
// and the things a Path is made of. It is pure — it imports nothing outside
// the standard library and performs no I/O.
package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Harness is the agent runtime a session runs in.
type Harness string

// The harnesses the factory can run a session in.
const (
	HarnessClaude Harness = "claude"
	HarnessCodex  Harness = "codex"
)

// Model is the model a session runs on.
type Model string

// The models a session may run on.
const (
	ModelFable  Model = "fable"
	ModelOpus   Model = "opus"
	ModelSonnet Model = "sonnet"
	ModelHaiku  Model = "haiku"
)

// Effort is how hard the session is asked to think.
type Effort string

// The effort levels a session may be run at.
const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

// Size is how big the Mayor judged a story to be, as a T-shirt size: the input
// the triage pass prioritises by (mw-1ljpo9.3). A story of no size is one nobody
// has judged.
type Size string

// The sizes a story may be.
const (
	SizeXS Size = "XS"
	SizeS  Size = "S"
	SizeM  Size = "M"
	SizeL  Size = "L"
	SizeXL Size = "XL"
)

// Sizes are the sizes a story may be, smallest first.
var Sizes = []Size{SizeXS, SizeS, SizeM, SizeL, SizeXL}

// KnownSize says whether s is one of Sizes.
func KnownSize(s Size) bool {
	for _, known := range Sizes {
		if s == known {
			return true
		}
	}
	return false
}

// CallersAllowed is the most test files that may name a story's files before the
// story is bigger than its size says (mw-gq6.661): XS 5, S 10, M 20, L 35, XL 50.
// A size that is not one of Sizes allows none to be judged, and is 0.
func (s Size) CallersAllowed() int {
	switch s {
	case SizeXS:
		return 5
	case SizeS:
		return 10
	case SizeM:
		return 20
	case SizeL:
		return 35
	case SizeXL:
		return 50
	}
	return 0
}

// FilesAllowed is the most files a story's files key may name before the story
// is bigger than its size says (mw-gq6.839): XS 4, S 8, M 12, L 16, XL 24. Read
// from the Builder ledger, 2026-10-15 to 2026-10-29: of size M stories naming 12
// files or fewer 3 of 210 ran out of turns, of those naming more 10 of 57; S and
// XS have no turn-cap on record, so theirs are where 94% and 91% of the stories
// that landed first time stop; L and XL have too few to show a break and are
// the next steps up. A size that is not one of Sizes allows none to be judged,
// and is 0.
func (s Size) FilesAllowed() int {
	switch s {
	case SizeXS:
		return 4
	case SizeS:
		return 8
	case SizeM:
		return 12
	case SizeL:
		return 16
	case SizeXL:
		return 24
	}
	return 0
}

// TurnCap is the most turns a Builder's session may take on a story of this
// size (mw-gq6.852): a small story that runs on is a runaway, and a big one is
// cut before it can finish. The turn-cap refusals of 2026-10 were M and L
// stories handed back at one number for every size. A size that is not one of
// Sizes has no turn cap of its own, and is 0.
func (s Size) TurnCap() int {
	switch s {
	case SizeXS:
		return 60
	case SizeS:
		return 90
	case SizeM:
		return 120
	case SizeL:
		return 160
	case SizeXL:
		return 200
	}
	return 0
}

// Big says the size is L or XL: more than one session is likely to finish.
func (s Size) Big() bool { return s == SizeL || s == SizeXL }

// HostAuto is the host a story's Path names when it does not matter which host
// works it: whichever host is under its cap and its load takes it, and the
// claim then writes that host in its place.
const HostAuto = "auto"

// Path is the plan for how one story gets worked: the rig it is worked in, the
// branch it targets, and the harness, model, effort, formula and host of the
// session that works it. A story without a rig and a target branch has no path.
// The tags are how a Path is written down in the Mayor's plan file; the field
// names are the same as the metadata keys a bead stores it under.
type Path struct {
	Rig     string  `json:"rig,omitempty"`
	Branch  string  `json:"branch,omitempty"`
	Harness Harness `json:"harness,omitempty"`
	Model   Model   `json:"model,omitempty"`
	Effort  Effort  `json:"effort,omitempty"`
	Formula string  `json:"formula,omitempty"`
	Host    string  `json:"host,omitempty"`
	// Files are the repo paths or globs the story expects to change, comma
	// separated: a story whose files a running story on its rig shares waits
	// for it (mw-gq6.349). They are the story's own, never a sibling's.
	Files string `json:"files,omitempty"`
	// MaxTurns is the most turns the story's session may take, a whole number:
	// 0 sets no cap, and empty leaves it to the story's size and the host's
	// next.max_turns (mw-1ljpo9.6, mw-gq6.852). See TurnCap.
	MaxTurns string `json:"max_turns,omitempty"`
	// Size is how big the story is judged to be: XS, S, M, L or XL, or empty
	// when nobody has (mw-1ljpo9.3). A story's own, like Files.
	Size Size `json:"size,omitempty"`
	// Bump, when it is BumpMinor, has the landing raise the rig's minor version
	// instead of its patch: the epic's last story says so here, and never edits
	// the version itself (mw-gq6.527). A story's own, like Files.
	Bump string `json:"bump,omitempty"`
	// CallersOK is why the story may name files that more test files call than
	// its size allows (mw-gq6.672): a reason, not a flag. It is a story metadata
	// key outside Fields, so a path's eleven keys are as they were, and a story's
	// own like Files; a plan writes it as the story's "callers_ok" instead.
	CallersOK string `json:"-"`
	// FilesOK is why the story may name more files than its size allows
	// (mw-gq6.2100): a reason, not a flag, as CallersOK is. A story metadata key
	// outside Fields, and a story's own like Files; a plan writes it as the
	// story's "files_ok" instead.
	FilesOK string `json:"-"`
	// HostWhy is why the story's host key must stay as it is (mw-gq6.1165): a
	// reason, not a flag. A story carrying one is never re-pathed to host=auto
	// when its host is retired, gone or full. It is a story metadata key outside
	// Fields, and a story's own like Files.
	HostWhy string `json:"-"`
}

// WithoutSourceKeys is the path a story filed from another story's path starts
// from: the keys that are about the source's own files, change and host, its
// size, bump, callers_ok, files_ok, host_why and max_turns, are left empty, as mw path
// set --from copies none of them (mw-gq6.672, mw-gq6.1195, mw-gq6.1227,
// mw-gq6.1240). The rig, branch, host, model, effort and formula stay, and the
// filing sets whatever else is its own. A filing that keeps the host keeps it
// with its host_why, or as host=auto: see application.FiledPath (mw-gq6.1716).
func (p Path) WithoutSourceKeys() Path {
	p.Size, p.Bump, p.CallersOK, p.FilesOK, p.HostWhy, p.MaxTurns = "", "", "", "", "", ""
	return p
}

// CallersOKField is the metadata key a story's CallersOK is stored under.
const CallersOKField = "callers_ok"

// FilesOKField is the metadata key a story's FilesOK is stored under.
const FilesOKField = "files_ok"

// HostWhyField is the metadata key a story's HostWhy is stored under.
const HostWhyField = "host_why"

// BumpMinor is the one value a path's bump may hold.
const BumpMinor = "minor"

// Story is a bead sized to be worked start to finish by one session in one
// rig. Its Overrides are the fields of the epic's default path this story
// departs from; every field left empty falls through to the epic's default.
type Story struct {
	ID        string
	Title     string
	Overrides Path
}

// Reasons a path is not a path.
var (
	ErrRigRequired     = errors.New("rig is required")
	ErrBranchRequired  = errors.New("branch is required")
	ErrHarnessRequired = errors.New("harness is required")
	ErrModelRequired   = errors.New("model is required")
	ErrEffortRequired  = errors.New("effort is required")
)

// UnknownValueError reports a path field set to a value the factory does not know.
type UnknownValueError struct {
	Field string
	Value string
}

func (e UnknownValueError) Error() string {
	return fmt.Sprintf("unknown %s %q", e.Field, e.Value)
}

// UnknownFieldError reports a name that is not one of a path's fields.
type UnknownFieldError struct {
	Field string
}

func (e UnknownFieldError) Error() string {
	return fmt.Sprintf("a path has no %q field", e.Field)
}

// FormulaNotInstalledError reports a path whose formula names one this
// factory does not pour: it names something, but not something installed
// where the caller checked.
type FormulaNotInstalledError struct {
	Formula   string
	Installed []string
}

func (e FormulaNotInstalledError) Error() string {
	return fmt.Sprintf("formula %s is not installed in this vault (installed: %s)",
		e.Formula, strings.Join(e.Installed, ", "))
}

// Fields are the names of a path's fields, in the order a path is written out.
// They are also the metadata keys a path is stored under.
var Fields = []string{"rig", "branch", "harness", "model", "effort", "formula", "host", "files", "max_turns", "size", "bump"}

// Set sets the field of p named by one of Fields. It is how a path is read out
// of stored metadata: one key, one value, at a time.
func (p *Path) Set(field, value string) error {
	switch field {
	case "rig":
		p.Rig = value
	case "branch":
		p.Branch = value
	case "harness":
		p.Harness = Harness(value)
	case "model":
		p.Model = Model(value)
	case "effort":
		p.Effort = Effort(value)
	case "formula":
		p.Formula = value
	case "host":
		p.Host = value
	case "files":
		p.Files = value
	case "max_turns":
		p.MaxTurns = value
	case "size":
		p.Size = Size(value)
	case "bump":
		p.Bump = value
	case CallersOKField:
		p.CallersOK = value
	case FilesOKField:
		p.FilesOK = value
	case HostWhyField:
		p.HostWhy = value
	default:
		return UnknownFieldError{Field: field}
	}
	return nil
}

// Field reads the field of p named by one of Fields.
func (p Path) Field(field string) (string, error) {
	switch field {
	case "rig":
		return p.Rig, nil
	case "branch":
		return p.Branch, nil
	case "harness":
		return string(p.Harness), nil
	case "model":
		return string(p.Model), nil
	case "effort":
		return string(p.Effort), nil
	case "formula":
		return p.Formula, nil
	case "host":
		return p.Host, nil
	case "files":
		return p.Files, nil
	case "max_turns":
		return p.MaxTurns, nil
	case "size":
		return string(p.Size), nil
	case "bump":
		return p.Bump, nil
	case CallersOKField:
		return p.CallersOK, nil
	case FilesOKField:
		return p.FilesOK, nil
	case HostWhyField:
		return p.HostWhy, nil
	default:
		return "", UnknownFieldError{Field: field}
	}
}

// Metadata is p written out as the metadata keys a bead stores it under. Empty
// fields are left out, so that writing it back does not erase a default.
func (p Path) Metadata() map[string]string {
	m := map[string]string{}
	for _, field := range Fields {
		value, err := p.Field(field)
		if err != nil || value == "" {
			continue
		}
		m[field] = value
	}
	if p.CallersOK != "" {
		m[CallersOKField] = p.CallersOK
	}
	if p.FilesOK != "" {
		m[FilesOKField] = p.FilesOK
	}
	if p.HostWhy != "" {
		m[HostWhyField] = p.HostWhy
	}
	return m
}

// Summary is a path on one line, for a person reading a tree of stories:
// where the work lands, who does it and how. Fields the path does not set are
// left out, so that an incomplete path reads as what it is.
func (p Path) Summary() string {
	var parts []string
	if where := joined("/", p.Rig, p.Branch); where != "" {
		parts = append(parts, where)
	}
	if who := joined("/", string(p.Harness), string(p.Model), string(p.Effort)); who != "" {
		parts = append(parts, who)
	}
	if p.Formula != "" {
		parts = append(parts, p.Formula)
	}
	if p.Host != "" {
		parts = append(parts, p.Host)
	}
	if len(parts) == 0 {
		return "no path"
	}
	return strings.Join(parts, " · ")
}

// joined puts the values that are set together, in order, and drops the rest.
func joined(separator string, values ...string) string {
	set := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			set = append(set, value)
		}
	}
	return strings.Join(set, separator)
}

// PathFromMetadata reads a path out of stored metadata, ignoring every key
// that does not name a path field.
func PathFromMetadata(metadata map[string]string) Path {
	var p Path
	for field, value := range metadata {
		_ = p.Set(field, value)
	}
	return p
}

// Overlay returns p with every field the override sets replacing p's own.
// An empty field in the override means "keep what the default says".
func (p Path) Overlay(override Path) Path {
	if override.Rig != "" {
		p.Rig = override.Rig
	}
	if override.Branch != "" {
		p.Branch = override.Branch
	}
	if override.Harness != "" {
		p.Harness = override.Harness
	}
	if override.Model != "" {
		p.Model = override.Model
	}
	if override.Effort != "" {
		p.Effort = override.Effort
	}
	if override.Formula != "" {
		p.Formula = override.Formula
	}
	if override.Host != "" {
		p.Host = override.Host
	}
	if override.Files != "" {
		p.Files = override.Files
	}
	if override.MaxTurns != "" {
		p.MaxTurns = override.MaxTurns
	}
	if override.Size != "" {
		p.Size = override.Size
	}
	if override.Bump != "" {
		p.Bump = override.Bump
	}
	if override.CallersOK != "" {
		p.CallersOK = override.CallersOK
	}
	if override.FilesOK != "" {
		p.FilesOK = override.FilesOK
	}
	if override.HostWhy != "" {
		p.HostWhy = override.HostWhy
	}
	return p
}

// TurnCap is the most turns the session working p may take on a host whose
// next.max_turns says nothing, hostCap being the default it is read as: p's own
// max_turns when it sets one, else the table of its size (Size.TurnCap), else,
// for a story with no size, hostCap. 0 is no cap. A max_turns that is not a
// whole number, which Validate refuses, is not read.
func (p Path) TurnCap(hostCap int) int {
	if turns, ok := p.turns(); ok {
		return turns
	}
	if turns := p.Size.TurnCap(); turns > 0 {
		return turns
	}
	return hostCap
}

// TurnCapUnder is TurnCap on a host that says its next.max_turns, ceiling: the
// table of p's size never takes more than it, and a story with no size takes it.
// A ceiling of 0 sets no cap for any size, the rollback. A story's own
// max_turns still wins.
func (p Path) TurnCapUnder(ceiling int) int {
	if turns, ok := p.turns(); ok {
		return turns
	}
	if ceiling <= 0 {
		return 0
	}
	if turns := p.Size.TurnCap(); turns > 0 && turns < ceiling {
		return turns
	}
	return ceiling
}

// turns is p's max_turns read as a whole number, and false when it sets none or
// none that is one.
func (p Path) turns() (int, bool) {
	if p.MaxTurns == "" {
		return 0, false
	}
	turns, err := strconv.Atoi(p.MaxTurns)
	if err != nil || turns < 0 {
		return 0, false
	}
	return turns, true
}

// Validate reports the first reason p cannot be worked. Rig and branch are
// mandatory; harness, model and effort must each name something the factory
// knows; max_turns, when set, is a whole number and size, when set, one of
// Sizes. Formula and host are optional here: the dispatcher supplies them.
func (p Path) Validate() error {
	if p.Rig == "" {
		return ErrRigRequired
	}
	if p.Branch == "" {
		return ErrBranchRequired
	}
	switch {
	case p.Harness == "":
		return ErrHarnessRequired
	case !knownHarness(p.Harness):
		return UnknownValueError{Field: "harness", Value: string(p.Harness)}
	}
	switch {
	case p.Model == "":
		return ErrModelRequired
	case !KnownModel(p.Harness, p.Model):
		return UnknownValueError{Field: "model", Value: string(p.Model)}
	}
	switch {
	case p.Effort == "":
		return ErrEffortRequired
	case !KnownEffort(p.Effort):
		return UnknownValueError{Field: "effort", Value: string(p.Effort)}
	}
	if _, ok := p.turns(); p.MaxTurns != "" && !ok {
		return UnknownValueError{Field: "max_turns", Value: p.MaxTurns}
	}
	if p.Size != "" && !KnownSize(p.Size) {
		return UnknownValueError{Field: "size", Value: string(p.Size)}
	}
	if p.Bump != "" && p.Bump != BumpMinor {
		return UnknownValueError{Field: "bump", Value: p.Bump}
	}
	return nil
}

// ValidateFormula reports the reason p's formula cannot be worked, given the
// formulas installed where it would be poured. A path with no formula is not
// refused here — not every path is worked by a formula — and the installed
// list is the caller's to supply: this stays pure, and a path built once may
// be checked against a different vault's installed formulas than another's.
func (p Path) ValidateFormula(installed []string) error {
	if p.Formula == "" {
		return nil
	}
	for _, name := range installed {
		if name == p.Formula {
			return nil
		}
	}
	return FormulaNotInstalledError{Formula: p.Formula, Installed: installed}
}

// PathFrom builds the path this story is worked by: the epic's defaults
// overlaid with the story's own overrides. It returns the zero Path and the
// reason if what comes out is not a path.
func (s Story) PathFrom(defaults Path) (Path, error) {
	p := defaults.Overlay(s.Overrides)
	if err := p.Validate(); err != nil {
		return Path{}, err
	}
	return p, nil
}

func knownHarness(h Harness) bool {
	switch h {
	case HarnessClaude, HarnessCodex:
		return true
	}
	return false
}

// CodexModelPrefix begins every model name Codex takes. Codex model ids have
// no aliases and are passed through as written, so the factory keeps no list.
const CodexModelPrefix = "gpt-"

// KnownModel reports whether a model is one the harness runs on: a Claude
// alias under claude, any gpt-* name under codex.
func KnownModel(h Harness, m Model) bool {
	switch h {
	case HarnessClaude:
		switch m {
		case ModelFable, ModelOpus, ModelSonnet, ModelHaiku:
			return true
		}
	case HarnessCodex:
		return len(m) > len(CodexModelPrefix) && strings.HasPrefix(string(m), CodexModelPrefix)
	}
	return false
}

// FullModelID is the model's full id, the one a session is started on, or ""
// for a model the factory does not know the id of.
func FullModelID(m Model) string {
	switch m {
	case ModelFable:
		return "claude-fable-5-2"
	case ModelOpus:
		return "claude-opus-5-6"
	case ModelSonnet:
		return "claude-sonnet-5-6"
	case ModelHaiku:
		return "claude-haiku-5-5"
	}
	return ""
}

// KnownEffort reports whether an effort is one a session can be asked for.
func KnownEffort(e Effort) bool {
	switch e {
	case EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax:
		return true
	}
	return false
}
