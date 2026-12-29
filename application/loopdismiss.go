package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// ideaFacts is what the one filter of the improvements ledger reads of an idea.
type ideaFacts struct {
	Title, Bead, Decided, Dismissed string
}

// ideaTitle is a title as two nights' ideas are told the same: lower-cased and
// trimmed, and no fuzzier than that.
func ideaTitle(title string) string { return strings.ToLower(strings.TrimSpace(title)) }

// openIdeas is the one filter of the improvements ledger: the indexes of the
// ideas still open, in order, and how many were dropped as filed or decided. An
// idea is dropped when it has a bead, or a reason it was decided, or the same
// title (ideaTitle) as one that has either, so a later night's repeat of a
// dismissed idea is dropped too. An idea with only a bead is not counted in
// dropped unless mw loop dismiss recorded it (it has a Dismissed day): the count
// is what the dismissals and the repeats took out. Every reader of the ledger's
// ideas (the brief, mw loop rank, mw loop dismiss) goes through it.
func openIdeas(ideas []ideaFacts) (open []int, dropped int) {
	closed := map[string]bool{}
	for _, idea := range ideas {
		if strings.TrimSpace(idea.Bead) != "" || strings.TrimSpace(idea.Decided) != "" {
			closed[ideaTitle(idea.Title)] = true
		}
	}
	for n, idea := range ideas {
		switch {
		case strings.TrimSpace(idea.Bead) != "":
			if strings.TrimSpace(idea.Dismissed) != "" {
				dropped++
			}
		case strings.TrimSpace(idea.Decided) != "", closed[ideaTitle(idea.Title)]:
			dropped++
		default:
			open = append(open, n)
		}
	}
	return open, dropped
}

// LoopDismissVault is the ledger as mw loop dismiss reads and rewrites it, and
// records the change in the vault.
type LoopDismissVault interface {
	SleepLedgerVault
	PutPlanFile(ctx context.Context, dir, name, contents string) (string, error)
	Commit(ctx context.Context, message string, paths []string) ([]string, error)
	Push(ctx context.Context) (int, error)
}

// LoopDismiss is mw loop dismiss: it records ideas of the improvements ledger as
// filed under a bead or decided for a reason, so the brief and mw loop rank drop
// them. The line stays in the ledger with the bead or reason and the day; none
// is deleted, and no other line is touched.
type LoopDismiss struct {
	Vault LoopDismissVault
	Warn  io.Writer
	Now   func() time.Time
	Out   io.Writer
	// Ranking is the stamp mw loop rank printed with the numbers (RankingStamp).
	// Numbers are taken only against it; words need none.
	Ranking string
}

// RankingStamp is a short stamp of the ranking: the ids of the open ideas in
// rank order, hashed. A number means the same idea only while the stamp is the
// same, so mw loop rank prints it and mw loop dismiss refuses a number whose
// stamp is not the ranking's now.
func RankingStamp(ranked []RankedIdea) string {
	ids := make([]string, len(ranked))
	for n, r := range ranked {
		ids[n] = r.ID
	}
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(sum[:])[:8]
}

// staleRank is the refusal of numbers whose ranking is not the current one (or
// was not named): it says what to run to get a number that holds, or to name
// the idea by its words instead.
func staleRank(given, current string) error {
	why := "the ranking has changed since those numbers were printed"
	if strings.TrimSpace(given) == "" {
		why = "a number is taken only with the stamp of the ranking it was printed in"
	}
	return fmt.Errorf("%s, so no idea was dismissed: run mw loop rank for the current numbers and its stamp "+
		"(now %s), then mw loop dismiss <n>... --ranking <stamp> (--bead <id> | --why \"<reason>\"); "+
		"or name the idea by words of its title, which need no stamp: mw loop dismiss <words of its title> (--bead <id> | --why \"<reason>\")",
		why, current)
}

// Run dismisses the ideas refs name, each the number mw loop rank gives it
// (taken only when d.Ranking is the stamp of the ranking as it stands now) or,
// when a ref is not a number, the words of its title (all refs together, which
// must match one open idea). Exactly one of bead and why is given. Every ref is
// placed before anything is written.
func (d LoopDismiss) Run(ctx context.Context, refs []string, bead, why string) error {
	bead, why = strings.TrimSpace(bead), strings.TrimSpace(why)
	switch {
	case bead == "" && why == "":
		return fmt.Errorf("mw loop dismiss: give --bead <id> (filed there) or --why \"<reason>\" (decided)")
	case bead != "" && why != "":
		return fmt.Errorf("mw loop dismiss: give --bead or --why, not both")
	case len(refs) == 0:
		return fmt.Errorf("mw loop dismiss: which idea? give its number in mw loop rank, or words of its title")
	}
	text, err := d.Vault.ReadImprovements(ctx)
	if err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	entries, err := ParseSleepLedger(text)
	if err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	ranked := RankIdeas(entries)
	if allNumbers(refs) {
		if current := RankingStamp(ranked); strings.TrimSpace(d.Ranking) != current {
			return fmt.Errorf("mw loop dismiss: %w", staleRank(d.Ranking, current))
		}
	}
	ids, err := placeIdeas(ranked, refs)
	if err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	day := now().UTC().Format(LedgerDate)
	rewritten, err := dismissLines(text, ids, bead, why, day)
	if err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	if _, err := d.Vault.PutPlanFile(ctx, SleepLedgerDir, SleepLedgerFile, rewritten); err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	path := "plans/" + SleepLedgerDir + "/" + SleepLedgerFile
	how := "filed under " + bead
	if why != "" {
		how = "decided: " + why
	}
	ending, err := pushEnding(recordInVault(ctx, d.Vault, d.Warn, "mw loop dismiss: "+strings.Join(ids, ", ")+" "+how, []string{path}))
	if err != nil {
		return fmt.Errorf("mw loop dismiss: %w", err)
	}
	if d.Out != nil {
		for _, r := range ranked {
			for _, id := range ids {
				if r.ID == id {
					fmt.Fprintf(d.Out, "dismissed %d. %s (%s)\n", r.Rank, strings.Join(strings.Fields(r.Title), " "), how)
				}
			}
		}
	}
	if ending != nil {
		return fmt.Errorf("mw loop dismiss: %w", ending)
	}
	return nil
}

// allNumbers is whether every ref is a rank number.
func allNumbers(refs []string) bool {
	for _, ref := range refs {
		if _, err := strconv.Atoi(ref); err != nil {
			return false
		}
	}
	return len(refs) > 0
}

// placeIdeas names the ledger ids refs point at among the ranked open ideas:
// numbers when every ref is one, else the one idea whose title holds all the
// words (an exact title first). One that matches none, or more than one, is
// refused with the candidates named.
func placeIdeas(ranked []RankedIdea, refs []string) ([]string, error) {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if allNumbers(refs) {
		for _, ref := range refs {
			n, _ := strconv.Atoi(ref)
			if n < 1 || n > len(ranked) {
				return nil, fmt.Errorf("no idea %d: mw loop rank lists %d", n, len(ranked))
			}
			add(ranked[n-1].ID)
		}
		return ids, nil
	}
	words := ideaTitle(strings.Join(refs, " "))
	var matches []RankedIdea
	for _, r := range ranked {
		if ideaTitle(strings.Join(strings.Fields(r.Title), " ")) == words {
			matches = []RankedIdea{r}
			break
		}
		if strings.Contains(ideaTitle(r.Title), words) {
			matches = append(matches, r)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no idea has %q in its title (mw loop rank lists the open ones)", words)
	case 1:
		return []string{matches[0].ID}, nil
	}
	var names []string
	for _, m := range matches {
		names = append(names, fmt.Sprintf("%d. %s", m.Rank, m.Title))
	}
	return nil, fmt.Errorf("%q fits more than one idea, give a number: %s", words, strings.Join(names, "; "))
}

// dismissLines is the ledger text with the lines of ids given a bead or a
// decided reason, and the day. Every other line, and every field of these, is
// kept as it is.
func dismissLines(text string, ids []string, bead, why, day string) (string, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	lines := strings.Split(text, "\n")
	for n, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			return "", fmt.Errorf("%s line %d: %w", SleepLedgerFile, n+1, err)
		}
		var id string
		if err := json.Unmarshal(fields["id"], &id); err != nil || !want[id] {
			continue
		}
		set := func(key, value string) {
			raw, _ := json.Marshal(value)
			fields[key] = raw
		}
		if bead != "" {
			set("bead", bead)
		} else {
			set("decided", why)
		}
		set("dismissed", day)
		body, err := json.Marshal(fields)
		if err != nil {
			return "", err
		}
		lines[n] = string(body)
	}
	return strings.Join(lines, "\n"), nil
}
