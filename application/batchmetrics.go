package application

import (
	"context"
	"slices"
	"sort"
	"time"
)

// BatchKind marks a line of metrics/factory.jsonl as a batch's, not a day's:
// the daily key-metric snapshots carry a day and no kind, a batch line carries
// a kind and no day, so each reader skips the other's lines (plans/0117,
// section 3).
const BatchKind = "batch"

// MetricsFile is where the vault keeps the factory's metric lines, the day's
// and each batch's: committed with what wrote them and merged by union
// (MetricsMark), so that the home reads a batch another host landed
// (mw-gq6.1462).
const MetricsFile = "metrics/factory.jsonl"

// The outcomes a batch line holds. A batch that landed is green; one a fixer
// had to mend before it landed is fixed (Land Rush 5's); one that pushed
// nothing is held.
const (
	BatchGreen = "green"
	BatchFixed = "fixed"
	BatchHeld  = "held"
)

// BatchMetric is the line a batch leaves in metrics/factory.jsonl, one for
// each batch of each rig, so that the trial's stop rule can be read off them
// (plans/0117, section 3): two held in a row and more than a quarter needing a
// fixer are read straight off them; tokens per landing and bugs per landing
// are read with the ledger's fuel and the nightly suite's bugs beside them.
type BatchMetric struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Rig  string    `json:"rig"`
	Host string    `json:"host"`
	// Batch is the number under runs/batch/<rig>/.
	Batch int `json:"batch"`
	// Commit is where the target stood when a batch had landed: what its shadow
	// run is made on (mw-svhwiaj.5). Empty for a batch held, or one kept before.
	Commit string `json:"commit,omitempty"`
	// Stories are the stories a batch landed, or when it was held the stories
	// it tried to; SetAside those it left queued for a later batch.
	Stories  int `json:"stories"`
	SetAside int `json:"set_aside"`
	// GateRuns and GateMinutes are the runs of the rig's tests the batch made
	// and the minutes they took.
	GateRuns    int     `json:"gate_runs"`
	GateMinutes float64 `json:"gate_minutes"`
	// GateKind says what those runs ran, "related" (the rig's related-tests line)
	// or "whole" (its whole tests, in any one of them), so that their minutes can
	// be compared (mw-svhwiaj.2). Empty when no tests ran.
	GateKind string `json:"gate_kind,omitempty"`
	// Fixer says a fixer was asked to mend the batch, and FixerTokens is the
	// fuel it spent. A batch with no fixer spent none.
	Fixer       bool   `json:"fixer"`
	FixerTokens int    `json:"fixer_tokens"`
	Outcome     string `json:"outcome"`
	// RedMinutes is how long the batch stood red: from its first red gate to
	// green or to held. A batch that never went red stood none.
	RedMinutes float64 `json:"red_minutes"`
	// IDs are the stories the batch landed, or when it was held those it
	// tried to; Red says its tests ran on it and failed at least once. The
	// follower and the next batch read them back (mw-gq6.1246).
	IDs []string `json:"ids,omitempty"`
	Red bool     `json:"red,omitempty"`
	// Suspect is, on a batch of several held red, the one story its fixer named
	// as the cause, or whose branch alone changed the files of the failing
	// tests: the next landing leaves it out and lands the others together
	// (mw-6ww.119.11.1.2). A guess, never a verdict: empty when none is named.
	Suspect string `json:"suspect,omitempty"`
	// HandedBack are the stories a batch of one handed back to a Builder for
	// being red alone again: their count of holds starts again (mw-gq6.1637).
	HandedBack []string `json:"handed_back,omitempty"`
	// MainRed says the batch was held because main itself is red, the failing
	// tests failing on main alone, carried by a bug: no story is at fault, so
	// its stories are not landed again in parts, and the rig is not landed again
	// while main's head, MainHead on MainBranch, is where this batch held
	// (mw-gq6.1704). A line written before the field reads as not main-red.
	MainRed    bool   `json:"main_red,omitempty"`
	MainHead   string `json:"main_head,omitempty"`
	MainBranch string `json:"main_branch,omitempty"`
	// HostGap says the hold was one host's gap, not main's red (the home passes
	// the tests by name), and GapBug is the open bug that carries it. MainRed is
	// set beside them, so no story is blamed and the batch is not split; but a gap
	// is mended on the host, which never moves main's head, so the rig waits for
	// GapBug to close, not for the head (mw-gq6.1958).
	HostGap bool   `json:"host_gap,omitempty"`
	GapBug  string `json:"gap_bug,omitempty"`
	// MainTests are the tests that failed on main alone, by main's own names, and
	// MainBug the bug that carries them: the next batch of the rig runs them on the
	// new main before it gates anything (mw-gq6.1706). Both empty for a hold that
	// was one host's gap, or written before the fields.
	MainTests []string `json:"main_tests,omitempty"`
	MainBug   string   `json:"main_bug,omitempty"`
	// MainTitles are the Playwright titles of MainTests, by the same names: a
	// line a later head moves a test to is found by its title (mw-gq6.1707).
	MainTitles map[string]string `json:"main_titles,omitempty"`
}

// Metric is the line the batch leaves, as of at.
func (r BatchReport) Metric(at time.Time) BatchMetric {
	m := BatchMetric{
		Kind: BatchKind, At: at.UTC(), Rig: r.Rig, Host: r.Host, Batch: r.Number,
		Stories: len(r.Queue), SetAside: len(r.SetAside), Outcome: BatchHeld,
	}
	if r.Landed {
		m.Stories, m.Outcome, m.Commit = len(r.Merged), BatchGreen, r.Commit
	}
	m.IDs, m.Red = storyIDs(r.Queue), !r.RedAt.IsZero()
	if r.Landed {
		m.IDs = storyIDs(r.Merged)
	}
	m.HandedBack = storyIDs(r.RedAloneBack)
	if m.heldRed() && len(m.IDs) > 1 {
		m.Suspect = r.suspect()
	}
	if r.HeldOnMainRed && !r.Landed {
		m.MainRed, m.MainHead, m.MainBranch = true, r.Base, r.Target
		m.MainTests, m.MainBug, m.MainTitles = r.mainTests, r.mainBug, r.mainTitles
		m.HostGap, m.GapBug = r.HostGapBug != "", r.HostGapBug
	}
	if r.Tested {
		m.GateRuns = max(r.GateRuns, 1)
		m.GateMinutes = r.GateTook.Minutes()
		m.GateKind = r.gate.kind
	}
	if f := r.Fixer; f != nil && f.Started {
		m.Fixer, m.FixerTokens = true, f.Result.Fuel.Total()
		// A fixer that failed did not mend the batch that landed without the story
		// that was red (mw-qqxlwm3.6).
		if r.Landed && f.Failed == "" {
			m.Outcome = BatchFixed
		}
	}
	if !r.RedAt.IsZero() {
		m.RedMinutes = at.Sub(r.RedAt).Minutes()
	}
	return m
}

// suspect is the one story of the batch that made it red, as far as the batch
// can tell: the story its fixer named as the cause (or, when it named none as a
// cause, the one whose files it said it touched), else the one whose branch
// alone changed the files of the failing tests (found, once the tests were red,
// as failingOwner). Two stories named, or none, or one outside the batch, is
// none: the guess that is wrong costs one more gate, never a landing.
func (r BatchReport) suspect() string {
	if f := r.Fixer; f != nil {
		// What it said made the batch red is the stronger word: one that names
		// two stories is no suspect, whatever it touched.
		if words := f.Causes; len(words) > 0 {
			return r.onlyStoryOf(words)
		}
		if id := r.onlyStoryOf(f.Touched); id != "" {
			return id
		}
	}
	if slices.Contains(storyIDs(r.Queue), r.failingOwner) {
		return r.failingOwner
	}
	return ""
}

// onlyStoryOf is the one story of the batch that words name, however many
// times; empty when they name none of the batch, or more than one.
func (r BatchReport) onlyStoryOf(words []FixerWord) string {
	var named string
	for _, w := range words {
		if !slices.Contains(storyIDs(r.Queue), w.Story) {
			return ""
		}
		if named != "" && named != w.Story {
			return ""
		}
		named = w.Story
	}
	return named
}

// readBatches are the batch lines, oldest first as the history keeps them: a
// read that fails, or no history, is none.
func readBatches(ctx context.Context, history BatchHistory) []BatchMetric {
	if history == nil {
		return nil
	}
	lines, err := history.Batches(ctx)
	if err != nil {
		return nil
	}
	return lines
}

// rigBatches are the rig's lines of lines, oldest first.
func rigBatches(lines []BatchMetric, rig string) []BatchMetric {
	var kept []BatchMetric
	for _, line := range lines {
		if line.Rig == rig {
			kept = append(kept, line)
		}
	}
	// Two hosts' lines merge by union: the file's order is not always the time's.
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].At.Before(kept[j].At) })
	return kept
}

// heldRed says the batch was held after its tests ran red on it: the stories',
// not the host's, which holds a batch it never tested, and not main's own red,
// which no story made (mw-gq6.1704).
func (m BatchMetric) heldRed() bool { return m.Outcome == BatchHeld && m.Red && !m.MainRed }

// heldOnMainRed says the batch was held because main itself is red, the head it
// was held at being MainHead.
func (m BatchMetric) heldOnMainRed() bool {
	return m.Outcome == BatchHeld && m.MainRed && m.MainHead != "" && !m.HostGap
}

// heldOnHostGap says the batch was held on one host's gap, carried by GapBug.
func (m BatchMetric) heldOnHostGap() bool {
	return m.Outcome == BatchHeld && m.MainRed && m.HostGap && m.GapBug != ""
}

// HeldOnHostGap is the rig's last batch, when it was held on a host's gap: the
// rig is not landed again until the bug that carries the gap is closed, since a
// fix on the host never moves main's head (mw-gq6.1958). A batch since, landed or
// held otherwise, ends the wait.
func HeldOnHostGap(lines []BatchMetric) (BatchMetric, bool) {
	if len(lines) == 0 || !lines[len(lines)-1].heldOnHostGap() {
		return BatchMetric{}, false
	}
	return lines[len(lines)-1], true
}

// HeldOnMainRed is the rig's last batch, when it was held on main's own red: the
// rig is not landed again until main's head is no longer the batch's MainHead
// (mw-gq6.1704). A batch since, landed or held otherwise, ends the wait.
func HeldOnMainRed(lines []BatchMetric) (BatchMetric, bool) {
	if len(lines) == 0 || !lines[len(lines)-1].heldOnMainRed() {
		return BatchMetric{}, false
	}
	return lines[len(lines)-1], true
}

// HeldRedTogether is the rig's last batch held red with more than one story in
// it, reached from the end of lines past the batches of one story that were
// landed alone after it: one story's fault held the rest, so its stories are
// landed again in parts (mw-gq6.1246, mw-6ww.119.11.1.2). A line of one story, landed or held
// red alone, does not end the drain, so a follower made anew goes on with it
// (mw-m634lgt); a batch of several stories since, or one that left no ids,
// does. The stories held red alone since are left out of the batch returned.
func HeldRedTogether(lines []BatchMetric) (BatchMetric, bool) {
	var heldAlone []string
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		// Main's own red holds every part alike: no story is at fault, so there
		// is nothing to split (mw-gq6.1704).
		if line.Outcome == BatchHeld && line.MainRed {
			return BatchMetric{}, false
		}
		if len(line.IDs) == 1 {
			if line.heldRed() {
				heldAlone = append(heldAlone, line.IDs[0])
			}
			continue
		}
		if !line.heldRed() || len(line.IDs) < 2 {
			return BatchMetric{}, false
		}
		var rest []string
		for _, id := range line.IDs {
			if !slices.Contains(heldAlone, id) {
				rest = append(rest, id)
			}
		}
		line.IDs = rest
		return line, len(rest) > 0
	}
	return BatchMetric{}, false
}

// HeldRedAlone are the stories held red when landed alone since the rig last
// landed a batch, each with the number of the batch it was held in: what made
// a batch red, which the next is made without (mw-gq6.1246).
func HeldRedAlone(lines []BatchMetric) map[string]int {
	alone := map[string]int{}
	for i := len(lines) - 1; i >= 0 && lines[i].Outcome == BatchHeld; i-- {
		if line := lines[i]; line.heldRed() && len(line.IDs) == 1 {
			if _, seen := alone[line.IDs[0]]; !seen {
				alone[line.IDs[0]] = line.Batch
			}
		}
	}
	return alone
}

// HeldRedAloneBefore is the number of the latest batch that held the story red
// when landed alone, if one did and nothing since mended it, however many
// batches of other stories landed between: a story is handed back when a batch
// of it alone is red again (mw-gq6.1637). Unlike HeldRedAlone, whose window ends
// at the rig's last landing so that a story is taken again once the rig lands,
// the count here ends only at a batch that landed the story or handed it back.
func HeldRedAloneBefore(lines []BatchMetric, id string) (int, bool) {
	var batch int
	var held bool
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if slices.Contains(line.HandedBack, id) {
			break
		}
		if line.Outcome != BatchHeld && slices.Contains(line.IDs, id) {
			break
		}
		if line.heldRed() && len(line.IDs) == 1 && line.IDs[0] == id && !held {
			batch, held = line.Batch, true
		}
	}
	return batch, held
}
