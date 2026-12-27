package domain

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// EpicRequirements is what a rig asks of every epic that is worked in it, as
// the vault's file for the rig says it. Both lists are optional and both grow
// by adding a name to them: no code names "Demo" or "demo".
type EpicRequirements struct {
	// Sections are the headings the epic's description must contain, each as a
	// markdown heading or as a line that starts "<Name>:".
	Sections []string
	// LastStoryLabels are the labels the epic must carry on a story that waits
	// on every other story of the epic, so that it is the last one worked: one
	// such story for each label.
	LastStoryLabels []string
	// Guest, when it is not empty, names the owner of a guest rig: a rig whose
	// owner is not the Governor, worked by the factory only when its owner asks.
	// It is no requirement of an epic, so Any does not count it.
	Guest string
	// VersionFiles, when it is not empty, are the files of the rig, relative to
	// its root, that carry its version: a landing raises the patch of the first
	// one's version and writes it into all of them. It is no requirement of an
	// epic either, so Any does not count it.
	VersionFiles []string
	// ChangelogFiles, when it is not empty, are the files of the rig that keep
	// its changelog, relative to its root: a .json one and a .md one. A landing
	// writes the story's What's new: note into them in the commit that carries
	// the version. It is no requirement of an epic either, so Any does not count it.
	ChangelogFiles []string
	// ChangelogCheck, when it is not empty, is the command line of the rig's
	// checks of the text it shows people (changelog_check). mw check and mw
	// next run it, before the story's own gate, on the story's branch with its
	// What's new: line written into ChangelogFiles as the landing will write it
	// (mw-gq6.1610). It is no requirement of an epic either, so Any does not
	// count it.
	ChangelogCheck string
	// NoShortRun (no_short_run) says why a rig whose tests are slow is better
	// with no short run, so that mw status does not name it under SHORT RUN
	// WANTED (mw-svhwiaj.52). It is no requirement of an epic either.
	NoShortRun string
	// UnionMergeFiles, when it is not empty, are the files of the rig, as paths
	// relative to its root or path.Match globs, that every story appends to and
	// no story cares to order: the docs that list notes, credits or module rows.
	// A landing whose merge conflicts only in such files keeps both sides' lines
	// of each (mw-gq6.424). It is no requirement of an epic either, so Any does
	// not count it.
	UnionMergeFiles []string
	// RegeneratedFiles, when it is not empty, are the generated files of the rig
	// (regenerated_files): a landing whose merge conflicts only in them, and in
	// union_merge_files, takes the target's side of each, runs the entry's
	// command and commits the merge. It is no requirement of an epic either, so
	// Any does not count it.
	RegeneratedFiles []RegeneratedFiles
	// TimingTests, when it is not empty, are the globs, relative to the rig's
	// root, of its test files that need a real clock to mean anything: the gate
	// and the suite runs of its tests are handed MW_TIMING=skip and the globs, so
	// that a rig's own test setup leaves them out (mw-eo6dj9.2). It is no
	// requirement of an epic either, so Any does not count it.
	TimingTests []string
	// PublicURL, when it is not empty, is the web address of the rig's public
	// repository, as in https://github.com/<owner>/<rig>: a commit's link is
	// that, /commit/ and the commit. A rig that is private names none. It is no
	// requirement of an epic either, so Any does not count it.
	PublicURL string
	// SiteURL is the address of the rig's deployed public page, and HealthzURL
	// the address that answers whether its backend is up: what mw verify <id>
	// reads (mw-gq6.760). A rig without a deployed page, or without a backend,
	// names none. Neither is a requirement of an epic either, so Any does not
	// count them.
	SiteURL    string
	HealthzURL string
	// FilesExpected says the rig's stories are expected to name `files` in their
	// path: mw status, mw release and mw path show warn of one that does not,
	// since the overlap guard of mw dispatch holds back only a story that names
	// them (mw-gq6.349). It is no requirement of an epic either, so Any does
	// not count it.
	FilesExpected bool
	// TermsTitle (terms_title) is a regular expression: on a rig that sets it, a
	// story whose title matches is not released until its bead holds a line
	// beginning TERMS: (the host's terms read and the clause quoted), so that a
	// crawl of a new web source is not released against a host's terms
	// (mw-gq6.1726). Empty guards none. It is no requirement of an epic either, so
	// Any does not count it.
	TermsTitle string
	// ReleaseOnPath says the rig's held stories are released by the command that
	// completes them: mw path set --after <ids|none> adds the dependencies, sets
	// the path and releases the story it was told what it waits on, unless the
	// story is held on purpose. Off by default. It is no requirement of an epic
	// either, so Any does not count it.
	ReleaseOnPath bool
	// NeedsLaptop says the rig's work can only be done on the Laptop (a
	// --morpheus run, the phone): a story of the rig pinned to host=laptop is a
	// pin that must stay, and is never re-pathed to another host when the Laptop
	// is full (mw-gq6.1165). Off by default. It is no requirement of an epic
	// either, so Any does not count it.
	NeedsLaptop bool
	// DataHosts and DataFiles (data_hosts, data_files) say that the rig's data
	// files, paths and globs relative to the rig, are held only by the named
	// hosts (the lxx reports of lampas need data/raw and a Morpheus cache that
	// the Laptop and the desktop have): a story whose files key covers one is not
	// started on any other host (mw-gq6.1834). Both or neither. Neither is a
	// requirement of an epic either, so Any does not count them.
	DataHosts []string
	DataFiles []string
	// BatchHosts (batch_hosts) are the hosts a busy home's batch may be handed to
	// by mw land, when they are not the rig's data hosts: data_hosts also keeps a
	// data story off a host that holds no data, which a batch's gate need not wait
	// for once level_data brings the data there (mw-gq6.2009). Absent, the batch
	// goes where data_hosts says: see BatchLandHosts. Only that handing-on reads
	// it. It is no requirement of an epic, so Any does not count it.
	BatchHosts []string
	// LevelData (level_data) are the pairs of rig data a gate reads that is not in
	// git, each brought level from its source host to every other host that lands
	// the rig, before a batch's gate there (mw-gq6.1957). It is no requirement of
	// an epic, so Any does not count it.
	LevelData []LevelPair
	// LaptopOnlyTerms (laptop_only_terms) are words that, named in a story's
	// acceptance or description, say the story runs something only the Laptop has
	// (lampas: lxx:rechoose, lxx:ship, lxx:twins, data/raw): mw path set refuses
	// such a story host=auto and asks for host=laptop with a host_why, since a
	// cloud host lacks data/raw and the Morpheus cache (mw-gq6.1877). It is no
	// requirement of an epic either, so Any does not count it.
	LaptopOnlyTerms []string
	// NamedTestsLink (named_tests_link) is the command line run in a landing
	// before the rig's named tests, to make what a landing cut bare lacks (lampas:
	// npm run lxx:link, which makes data/raw): without it a real-data test skips
	// itself on main alone and the run can only be undecided (mw-ocvmnyc). It is
	// no requirement of an epic either, so Any does not count it.
	NamedTestsLink string
	// NightlySuite says the rig's whole test suite is run on its main each night
	// (mw suite), and SuiteEpic is the epic the beads that run files are filed
	// under. Neither is a requirement of an epic, so Any does not count them.
	NightlySuite bool
	SuiteEpic    string
	// SuiteEvery and SuiteHost (suite_every, suite_host) move the whole suite off
	// the home's one run a night: the follower on SuiteHost runs it whenever main
	// has moved and SuiteEvery has passed since the newest kept result began, and
	// the home runs its nightly only when that result is over 26 hours old. Both
	// or neither: a rig that names one without the other is refused, and SuiteEvery
	// is an hour or more.
	SuiteEvery time.Duration
	SuiteHost  string
	// BuilderCall is the one Bash call, from ten to 55 minutes, a story's session
	// on the rig is given (builder_call); zero is the harness's own 600 seconds.
	// It is no requirement of an epic either, so Any does not count it.
	BuilderCall time.Duration
	// Capacity is what the rig's file records of its limits before an event
	// (mw-gq6.761). It is no requirement of an epic either, so Any does not
	// count it.
	Capacity Capacity
	// FeatureShare is the share, a fraction above 0 and at most 1, of the rig's
	// running stories that dispatch keeps in the feature lane (feature_share);
	// FeatureShareMin and FeatureShareMax are the bounds the loop may move it
	// between, and FeatureFloor is how many feature stories the rig keeps ready
	// (feature_floor, a whole number above zero). A key the file does not hold is
	// left at zero, and FeatureShareBounds holds the three fractions to each
	// other. None is a requirement of an epic either, so Any does not count them.
	FeatureShare    float64
	FeatureShareMin float64
	FeatureShareMax float64
	FeatureFloor    int
	// Landing is how the rig's stories land, as its file wrote it: a key the
	// file does not hold is left at its zero, and LandingSettings gives the
	// settings with the defaults filled in. Nothing reads it before Land Rush 2.
	// It is no requirement of an epic either, so Any does not count it.
	Landing LandingSettings
	// Warnings are what the rig's file said that was read past rather than
	// refused: a landing value this mw does not know, a batch key whose value
	// makes no sense. An older or newer mw must never stop a landing over the
	// file, so each reads as its default and is named here.
	Warnings []string
}

// Capacity is the capacity facts a deployed rig records before an event: how
// many viewers it expects at once, its cap on server-sent-event connections,
// nginx's worker_connections and the memory it expects free, in MB. A fact the
// file does not hold is left at zero.
type Capacity struct {
	ExpectedViewers        int
	SSECap                 int
	NginxWorkerConnections int
	MemoryFreeMB           int
}
type LandingMode string

const (
	// LandingEach lands every story by itself, the day-to-day way.
	LandingEach LandingMode = "each"
	// LandingBatch queues the stories and lands several together under one gate.
	LandingBatch LandingMode = "batch"
)

// The defaults of a rig's landing settings; all provisional (plans/0117).
const (
	DefaultBatchEvery  = 30 * time.Minute
	DefaultBatchMin    = 2
	DefaultBatchMax    = 6
	DefaultFixerModel  = "sonnet"
	DefaultFixerEffort = "high"
	DefaultFixerTurns  = 60
)

// LandingSettings are the landing keys of a rig's file: the mode, when a batch
// is due (BatchEvery after the oldest queued story, or BatchMax queued; at
// least BatchMin queued), how many stories it takes (at most BatchMax, the
// oldest queued), and the model, effort and turns of the fixer that
// is asked to mend a red batch.
type LandingSettings struct {
	Mode        LandingMode
	BatchEvery  time.Duration
	BatchMin    int
	BatchMax    int
	FixerModel  string
	FixerEffort string
	FixerTurns  int
}

// LandingSettings are the rig's landing settings with the defaults in place of
// every key its file did not write.
func (r EpicRequirements) LandingSettings() LandingSettings {
	s := r.Landing
	if s.Mode == "" {
		s.Mode = LandingEach
	}
	if s.BatchEvery <= 0 {
		s.BatchEvery = DefaultBatchEvery
	}
	if s.BatchMin <= 0 {
		s.BatchMin = DefaultBatchMin
	}
	if s.BatchMax <= 0 {
		s.BatchMax = DefaultBatchMax
	}
	if s.FixerModel == "" {
		s.FixerModel = DefaultFixerModel
	}
	if s.FixerEffort == "" {
		s.FixerEffort = DefaultFixerEffort
	}
	if s.FixerTurns <= 0 {
		s.FixerTurns = DefaultFixerTurns
	}
	return s
}

// BatchLandHosts are the hosts a busy home's batch may be handed to: BatchHosts
// when the rig names any, else DataHosts. None means every host with room.
func (r EpicRequirements) BatchLandHosts() []string {
	if len(r.BatchHosts) > 0 {
		return r.BatchHosts
	}
	return r.DataHosts
}

// NeedsDataHost says a story whose files key is files names data only the rig's
// DataHosts hold, and so is not started on host: the rig names data hosts, host
// is not one, and a file of the key is covered by a DataFiles name or covers one.
func (r EpicRequirements) NeedsDataHost(host, files string) bool {
	if len(r.DataHosts) == 0 || len(r.DataFiles) == 0 || slices.Contains(r.DataHosts, host) {
		return false
	}
	_, shared := SharedFile(FileList(files), r.DataFiles)
	return shared
}

// Any reports whether the rig asks anything of its epics at all. A rig that
// asks nothing is unchecked.
func (r EpicRequirements) Any() bool {
	return len(r.Sections) > 0 || len(r.LastStoryLabels) > 0
}

// Names are every name the rig requires, sections first, as a waiver may name
// them.
func (r EpicRequirements) Names() []string {
	return append(append([]string(nil), r.Sections...), r.LastStoryLabels...)
}

// EpicShape is an epic as the requirements read it: its description and its
// stories. A plan about to be filed and an epic read back from the tracker are
// both turned into one, so that a plan is held to exactly what the epic it
// becomes will be held to.
type EpicShape struct {
	Description string
	Stories     []StoryShape
}

// StoryShape is one story of an EpicShape. Key is whatever the stories name each
// other by — a plan's key, or a tracker's id — and Needs are the Keys it waits
// on; a Need that is no story of the epic is not a sibling and is ignored.
type StoryShape struct {
	Key    string
	Labels []string
	Needs  []string
	// Closed says the story is finished. A finished story cannot come after
	// an unfinished last story, so the last story of an epic that is not yet
	// closed need not wait on it (mw-gq6.498).
	Closed bool
}

// Shortfall is one requirement an epic does not meet: the name the rig
// requires, whether it is a section or a last-story label, and in a phrase
// what is wrong.
type Shortfall struct {
	Name    string
	Section bool
	Why     string
}

// String is the shortfall as a person reads it.
func (s Shortfall) String() string {
	if s.Section {
		return fmt.Sprintf("the %s section: %s", s.Name, s.Why)
	}
	return fmt.Sprintf("the last story labelled %s: %s", s.Name, s.Why)
}

// Check is every requirement the epic does not meet, sections first, in the
// order the rig lists them. An epic that meets them all has none.
func (r EpicRequirements) Check(epic EpicShape) []Shortfall {
	var short []Shortfall
	for _, name := range r.Sections {
		if !HasSection(epic.Description, name) {
			short = append(short, Shortfall{Name: name, Section: true,
				Why: "the description has no heading or line \"" + name + ":\" for it"})
		}
	}
	for _, label := range r.LastStoryLabels {
		if why := lastStoryProblem(epic.Stories, label); why != "" {
			short = append(short, Shortfall{Name: label, Why: why})
		}
	}
	return short
}

// HasSection reports whether a description contains a section called name: a
// markdown heading whose text is the name (a trailing colon allowed), or any
// line that starts "<name>:", after any bullet or item number. Case is not
// significant.
func HasSection(description, name string) bool {
	name = strings.TrimSpace(name)
	for _, line := range strings.Split(description, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
			if strings.EqualFold(strings.TrimSpace(strings.TrimSuffix(line, ":")), name) {
				return true
			}
		}
		// A bullet or an item number may come first: "3. Demo: ..." (mw-gq6.469).
		line = TrimListMarker(line)
		if len(line) > len(name) && strings.EqualFold(line[:len(name)], name) && line[len(name)] == ':' {
			return true
		}
	}
	return false
}

// lastStoryProblem is why no story of the epic is the last one carrying label,
// or "" when one is: a story carrying it that waits, directly or through
// others, on every other story of the epic.
func lastStoryProblem(stories []StoryShape, label string) string {
	keys := make(map[string]bool, len(stories))
	for _, story := range stories {
		keys[story.Key] = true
	}

	var carriers []StoryShape
	for _, story := range stories {
		for _, have := range story.Labels {
			if strings.EqualFold(strings.TrimSpace(have), strings.TrimSpace(label)) {
				carriers = append(carriers, story)
				break
			}
		}
	}
	if len(carriers) == 0 {
		return "no story of the epic carries that label"
	}

	var best []string
	for i, carrier := range carriers {
		waits := waitsOn(stories, keys, carrier.Key)
		var missing []string
		for _, story := range stories {
			if story.Key != carrier.Key && !waits[story.Key] && (carrier.Closed || !story.Closed) {
				missing = append(missing, story.Key)
			}
		}
		if len(missing) == 0 {
			return ""
		}
		if i == 0 || len(missing) < len(best) {
			best = missing
		}
	}
	sort.Strings(best)
	return "no story carrying it waits on every other story (the closest does not wait on " + strings.Join(best, ", ") + ")"
}

// waitsOn is every story of the epic the story named by key waits on, directly
// or through the stories it waits on.
func waitsOn(stories []StoryShape, keys map[string]bool, key string) map[string]bool {
	needs := make(map[string][]string, len(stories))
	for _, story := range stories {
		needs[story.Key] = story.Needs
	}
	seen := map[string]bool{}
	queue := []string{key}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, need := range needs[next] {
			if keys[need] && !seen[need] {
				seen[need] = true
				queue = append(queue, need)
			}
		}
	}
	return seen
}

// Match reports which requirements of the rig carry exactly this name: a
// section, a last-story label, or both. Case matters: "Demo" the section and
// "demo" the label are two requirements, and a waiver names one of them.
func (r EpicRequirements) Match(name string) (section, label bool) {
	for _, have := range r.Sections {
		section = section || have == name
	}
	for _, have := range r.LastStoryLabels {
		label = label || have == name
	}
	return section, label
}

// WaiverLabelPrefix starts the label an epic carries for each requirement the
// Governor waived on it.
const WaiverLabelPrefix = "epic-waiver:"

// WaiverLabel is the label that records the waiver of one requirement on an
// epic: the kind of requirement it was, and its name in lower case with dashes
// for spaces, since a label has neither case nor spaces to keep.
func WaiverLabel(section bool, name string) string {
	kind := "story:"
	if section {
		kind = "section:"
	}
	return WaiverLabelPrefix + kind + strings.ToLower(strings.Join(strings.Fields(name), "-"))
}

// Waives reports whether labels, an epic's, record a waiver of the requirement
// the shortfall is for.
func Waives(labels []string, lack Shortfall) bool {
	want := WaiverLabel(lack.Section, lack.Name)
	for _, label := range labels {
		if strings.EqualFold(strings.TrimSpace(label), want) {
			return true
		}
	}
	return false
}

// LevelPair is one entry of a rig's level_data: From is `<ssh host>:<path>`, the
// host part also being the mw host name of the source, and To the path on the
// landing host, a leading `~` being that host's home.
type LevelPair struct {
	From, To string
}

// SourceHost is the host part of From: the mw host name of the source.
func (p LevelPair) SourceHost() string {
	host, _, _ := strings.Cut(p.From, ":")
	return host
}
