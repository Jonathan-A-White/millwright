package domain

import (
	"path"
	"regexp"
	"strings"
)

// RegeneratedFiles is one entry of a rig's regenerated_files: files that a
// program writes whole, so that two stories which each regenerate them conflict
// however their changes are merged. Paths are the files, as paths relative to
// the rig's root or path.Match globs; Run is the shell command, run in the
// landing worktree, that writes them again from what the merge holds. A Run
// that holds {1} takes there what the first `*` of the glob that listed the
// file matched, so one entry serves every file a glob lists (RunFor).
type RegeneratedFiles struct {
	Paths  []string
	Except []string
	Run    string
}

// Matches reports whether file is one of the entry's paths or globs and none of
// its Except paths or globs.
func (r RegeneratedFiles) Matches(file string) bool {
	if matchesAny(r.Except, file) {
		return false
	}
	return matchesAny(r.Paths, file)
}

// matchesAny reports whether file is one of patterns, as a path or a glob.
func matchesAny(patterns []string, file string) bool {
	for _, pattern := range patterns {
		if pattern == file {
			return true
		}
		if ok, err := path.Match(pattern, file); err == nil && ok {
			return true
		}
	}
	return false
}

// Placeholder is the word of an entry's Run that RunFor replaces with the match
// of the first `*` of the glob that listed the file.
const Placeholder = "{1}"

// RunFor is the entry's Run for file, one of the entry's paths: with no {1} in
// Run it is Run as written; with one, each {1} is the text the first `*` of the
// first path that lists file matched, quoted for a shell when it holds a word a
// shell would read. It is "" for a {1} when the path that listed file has no `*`.
func (r RegeneratedFiles) RunFor(file string) string {
	if !strings.Contains(r.Run, Placeholder) {
		return r.Run
	}
	for _, pattern := range r.Paths {
		if ok, err := path.Match(pattern, file); err != nil || !ok {
			continue
		}
		return strings.ReplaceAll(r.Run, Placeholder, shellWord(starMatch(pattern, file)))
	}
	return strings.ReplaceAll(r.Run, Placeholder, shellWord(""))
}

// starMatch is what the first `*` of pattern matched in file, which pattern
// matches: "" when pattern has no `*`.
func starMatch(pattern, file string) string {
	if !strings.Contains(pattern, "*") {
		return ""
	}
	var re strings.Builder
	re.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*':
			re.WriteString("([^/]*)")
		case '?':
			re.WriteString("[^/]")
		case '\\':
			i++
			if i < len(pattern) {
				re.WriteString(regexp.QuoteMeta(string(pattern[i])))
			}
		case '[':
			end := strings.IndexByte(pattern[i:], ']')
			if end < 0 {
				return ""
			}
			class := pattern[i+1 : i+end]
			if strings.HasPrefix(class, "^") {
				class = "!" + class[1:]
			}
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			re.WriteString("[" + strings.ReplaceAll(class, "\\", "\\\\") + "]")
			i += end
		default:
			re.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	re.WriteString("$")
	m := regexp.MustCompile(re.String()).FindStringSubmatch(file)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// shellWord is word as one word of a shell command: itself when it holds only
// letters, digits and . _ - + , : = @ %, else in single quotes.
func shellWord(word string) string {
	if word == "" {
		return "''"
	}
	plain := true
	for _, c := range word {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-+,:=@%", c)) {
			plain = false
			break
		}
	}
	if plain {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// MergeRules are what a landing's merge is told of the rig's files: the ones
// whose conflicts are settled by the trim-safe merge (union_merge_files) and
// the generated ones whose conflicts are settled by running their generator
// (regenerated_files). A file both list is regenerated.
type MergeRules struct {
	Union       []string
	Regenerated []RegeneratedFiles
}

// None reports whether the rig lists no file to settle a conflict in.
func (m MergeRules) None() bool { return len(m.Union) == 0 && len(m.Regenerated) == 0 }

// MergeRules are the rig's file's words for a landing's merge.
func (r EpicRequirements) MergeRules() MergeRules {
	return MergeRules{Union: r.UnionMergeFiles, Regenerated: r.RegeneratedFiles}
}
