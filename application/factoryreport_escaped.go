package application

import (
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Jonathan-A-White/millwright/domain"
)

// EscapeDays is how long after a landing a bug that names it counts as one the
// landing let through: the landing's day and the EscapeDays days after it.
const EscapeDays = 14

// escape is one bug story that names landings of its own rig filed in the
// EscapeDays after them: the bug, when it was filed, and those landings.
type escape struct {
	bug      string
	created  time.Time
	byTester bool
	// origin is the word of the bug's origin label (labelWord), "" when it has
	// none, and reach the word of its reach label.
	origin, reach string
	// sweep says a bug with no origin label is a sweep find (IsSweepFind): a
	// Builder's find that names the landing it was found in, not one that
	// landing let through.
	sweep    bool
	landings []reportEntry
}

// The words of an origin label (foundOrigins) and a reach label (foundReaches)
// the report reads.
const (
	originMade   = "made"
	originMissed = "missed"
	originOld    = "old"
	reachSeen    = "seen"
	reachLikely  = "likely"
)

// escaped says the landings the bug names let it through: its origin label is
// not 'old', and with no origin label it is no sweep find.
func (x escape) escaped() bool { return !x.sweep && x.origin != originOld }

// labelWord is the word of the first of labels that starts with prefix and
// says one of words; "" when none does.
func labelWord(labels []string, prefix string, words []foundWord) string {
	for _, label := range labels {
		if rest, ok := strings.CutPrefix(label, prefix); ok {
			if word := foundWordAt(rest, words); word != "" {
				return word
			}
		}
	}
	return ""
}

// SweepHeadChars is how much of a bug's description IsSweepFind reads.
const SweepHeadChars = 700

// sweepPhrases are the words a Builder's find carries in the head of its
// description: it came from a closing comment or a sweep.
var sweepPhrases = []string{"closing comment", "sweep", "left by", "left undone", "seen but not fixed", "to file"}

// IsSweepFind says a [bug] story's description is a sweep find: a bug a Builder
// found in his sweep or closing comment, which names that landing as its finder
// and not its cause. Its first SweepHeadChars characters say closing comment,
// sweep, LEFT BY, left undone, Seen but NOT fixed or TO FILE. A Tester's
// finding (IsTesterFinding) and the bug mw next files for an unmet criterion
// ("mw next landed ...", which names the closing comment) are no sweep find.
// Known limit: a sweep find that also names its cause counts as a sweep find.
// mw report asks this one function, of a bug with no origin label only.
func IsSweepFind(description string) bool {
	if IsTesterFinding(description) {
		return false
	}
	head := strings.ToLower(strings.TrimSpace(description))
	if strings.HasPrefix(head, "mw next landed") {
		return false
	}
	if runes := []rune(head); len(runes) > SweepHeadChars {
		head = string(runes[:SweepHeadChars])
	}
	for _, phrase := range sweepPhrases {
		if strings.Contains(head, phrase) {
			return true
		}
	}
	return false
}

// firstLandings are the landings among entries, each story's first.
func firstLandings(all []reportEntry) map[string]reportEntry {
	first := map[string]reportEntry{}
	for _, e := range all {
		if !e.landed || e.bug || e.escaped || e.id == "" {
			continue
		}
		if was, seen := first[e.id]; !seen || e.at.Before(was.at) {
			first[e.id] = e
		}
	}
	return first
}

// escapedBugs finds the escaped bugs among stories: a bug story created on a
// landing's day or in the EscapeDays after it, on the landing's rig, whose
// title or description names the landing's story id. Each bug comes once, with
// every landing it names, oldest first; byTester says the bug's description
// is a finding of the Tester's (IsTesterFinding). A bug with an origin label
// is judged by it alone, an 'old' one being no escape; with none, sweep says it
// is a sweep find (IsSweepFind) and no escape.
func escapedBugs(stories []StoryDetail, first map[string]reportEntry) []escape {
	var escapes []escape
	for _, d := range stories {
		if d.IsEpic || d.Created.IsZero() || !domain.IsBugStory(d.Type, d.Story.Title) {
			continue
		}
		rig := strings.TrimSpace(d.Merged().Rig)
		var named []reportEntry
		for id := range storyIDsNamed(d.Story.Title + "\n" + d.Description) {
			landing, ok := first[id]
			if !ok || id == d.Story.ID || rig == "" || landing.rig != rig || !withinEscape(landing.at, d.Created) {
				continue
			}
			named = append(named, landing)
		}
		if len(named) == 0 {
			continue
		}
		sort.Slice(named, func(i, j int) bool {
			if !named[i].at.Equal(named[j].at) {
				return named[i].at.Before(named[j].at)
			}
			return named[i].id < named[j].id
		})
		origin := labelWord(d.Labels, LabelOriginPrefix, foundOrigins)
		escapes = append(escapes, escape{bug: d.Story.ID, created: d.Created, landings: named,
			byTester: IsTesterFinding(d.Description), origin: origin,
			reach: labelWord(d.Labels, LabelReachPrefix, foundReaches),
			sweep: origin == "" && IsSweepFind(d.Description)})
	}
	return escapes
}

// withinEscape says a bug filed at created falls on the day landed or in the
// EscapeDays days after it.
func withinEscape(landed, created time.Time) bool {
	return !created.Before(landed) && created.Before(landed.AddDate(0, 0, EscapeDays+1))
}

// escapeOver says the EscapeDays after a landing's day are over by today.
func escapeOver(landed, today time.Time) bool {
	return today.After(landed.AddDate(0, 0, EscapeDays))
}

// storyIDsNamed are the words of text that may be story ids: runs of letters,
// digits, dots, hyphens and underscores, a full stop or other punctuation at
// their end left off, so "since mw-x." names mw-x and "mw-x.1" does not.
func storyIDsNamed(text string) map[string]bool {
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !(r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_'))
	})
	named := map[string]bool{}
	for _, w := range words {
		if w = strings.TrimRight(w, ".-_"); w != "" {
			named[w] = true
		}
	}
	return named
}

// escapedEntries are the bugs that name a landing as the report counts them:
// each once, on the day it was filed, under the rig, host and model of the
// newest landing it names; a sweep find and an 'old' bug are marked, for QUALITY
// to count apart from the escaped bugs.
func (r FactoryReportResult) escapedEntries(escapes []escape) []reportEntry {
	var entries []reportEntry
	for _, x := range escapes {
		landing := x.landings[len(x.landings)-1]
		previous, inside := r.windowOfTime(x.created)
		entries = append(entries, reportEntry{id: x.bug, escaped: true, byTester: x.byTester, sweep: x.sweep, origin: x.origin, reach: x.reach, previous: previous, inWindow: inside,
			at: reportDay(x.created), rig: landing.rig, host: landing.host, model: landing.model})
	}
	return entries
}

// escapedBy are the bugs that escaped each landing, by its story, sorted; a
// sweep find and an 'old' bug escaped nothing.
func escapedBy(escapes []escape) map[string][]string {
	by := map[string][]string{}
	for _, x := range escapes {
		if !x.escaped() {
			continue
		}
		for _, landing := range x.landings {
			by[landing.id] = append(by[landing.id], x.bug)
		}
	}
	for _, bugs := range by {
		sort.Strings(bugs)
	}
	return by
}
