package application

import "strings"

// AutoCommitKey is bd's setting, as `bd config set` writes it into
// .beads/config.yaml.
const AutoCommitKey = "dolt.auto-commit"

// AutoCommitOfConfig is what a .beads/config.yaml says bd's dolt.auto-commit
// is: AutoCommitOn (bd's default) when the key is not there. It reads the flat
// key `bd config set` writes and the same key nested under dolt:.
func AutoCommitOfConfig(text string) string {
	inDolt := false
	for _, raw := range strings.Split(text, "\n") {
		if hash := strings.Index(raw, "#"); hash >= 0 {
			raw = raw[:hash]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		indented := raw[0] == ' ' || raw[0] == '\t'
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
		switch {
		case !indented && key == AutoCommitKey && value != "":
			return value
		case !indented:
			inDolt = key == "dolt" && value == ""
		case inDolt && key == "auto-commit" && value != "":
			return value
		}
	}
	return AutoCommitOn
}
