package vault

import (
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LevelDataKey is the key of a rig's file that lists the data a gate reads that
// is not in git, to be brought level from its source host before a batch's gate
// on another (mw-gq6.1957):
//
//	level_data = [
//	  { from = "laptop:/home/jwhite/lampas/data/raw/", to = "~/.lampas-lxx-sources/data/raw/" },
//	]
const LevelDataKey = "level_data"

// readLevelData reads the value of `level_data = [...]` that begins on line i,
// possibly running over several lines until its brackets and braces are closed,
// and says the last line it read. An error names the entry it is in.
func readLevelData(value string, lines []string, i int) ([]domain.LevelPair, int, error) {
	for !balanced(value) {
		if i++; i >= len(lines) {
			return nil, i, fmt.Errorf("the list for %s is never closed with ]", LevelDataKey)
		}
		value += " " + strings.TrimSpace(stripComment(lines[i]))
	}
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil, i, fmt.Errorf("expected `%s = [{ from = \"<host>:<path>\", to = \"<path>\" }]`, got %q", LevelDataKey, value)
	}
	var pairs []domain.LevelPair
	n := 0
	for _, item := range splitTables(value[1 : len(value)-1]) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		n++
		pair, err := levelEntry(item)
		if err != nil {
			return nil, i, fmt.Errorf("%s entry %d (%s): %w", LevelDataKey, n, item, err)
		}
		pairs = append(pairs, pair)
	}
	return pairs, i, nil
}

// levelEntry reads `{ from = "<host>:<path>", to = "<path>" }`.
func levelEntry(item string) (domain.LevelPair, error) {
	var pair domain.LevelPair
	if !strings.HasPrefix(item, "{") || !strings.HasSuffix(item, "}") {
		return pair, fmt.Errorf("it is not a table `{ from = \"<host>:<path>\", to = \"<path>\" }`")
	}
	seen := map[string]bool{}
	for _, part := range splitTables(item[1 : len(item)-1]) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, found := strings.Cut(part, "=")
		key = strings.TrimSpace(key)
		if !found || (key != "from" && key != "to") {
			return pair, fmt.Errorf("%q is not `from = \"...\"` or `to = \"...\"`", part)
		}
		text, err := quotedStrings(strings.TrimSpace(value))
		if err != nil || len(text) != 1 || seen[key] {
			return pair, fmt.Errorf("expected one `%s = \"<text>\"`, got %q", key, part)
		}
		seen[key] = true
		if key == "from" {
			pair.From = text[0]
		} else {
			pair.To = text[0]
		}
	}
	host, path, colon := strings.Cut(pair.From, ":")
	if !colon || host == "" || path == "" {
		return pair, fmt.Errorf("from must be `<ssh host>:<path>`, got %q", pair.From)
	}
	if strings.TrimSpace(pair.To) == "" {
		return pair, fmt.Errorf("to must not be empty")
	}
	return pair, nil
}
