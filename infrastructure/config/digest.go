package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The `[digest]` table's keys (mw-gq6.2061), and what each reads when the file,
// the table or the key is missing.
const (
	DigestTable                = "digest"
	DigestMaxQuestionsKey      = "max_questions"
	DigestProvisionalAfterKey  = "provisional_after"
	DefaultDigestMaxQuestions  = 5
	DefaultDigestProvisionalAt = 2
)

// DigestSettings are the `[digest]` table's keys. 0 is a value: no cap on the
// questions the digest lists, and no heading for the twice unanswered.
type DigestSettings struct {
	// MaxQuestions is how many held questions the weekly digest lists; 0 lists
	// them all.
	MaxQuestions int
	// ProvisionalAfter is how many digests a question may go unanswered before it
	// is listed under the heading the Mayor reads; 0 prints no such heading.
	ProvisionalAfter int
}

// Digest reports the `[digest]` table of ~/.config/mw/config.toml:
// `max_questions` (default 5; 0 lists every held question) and
// `provisional_after` (default 2; 0 prints no twice-unanswered heading); each a
// whole number, 0 or more. A value that is not one is an error naming the key.
func Digest() (DigestSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return DigestSettings{}, fmt.Errorf("there is no home directory to read %s in: %w", File, err)
	}
	path := filepath.Join(home, File)
	table, err := tableIn(path, DigestTable)
	if err != nil {
		return DigestSettings{}, err
	}
	settings := DigestSettings{MaxQuestions: DefaultDigestMaxQuestions, ProvisionalAfter: DefaultDigestProvisionalAt}
	for key, into := range map[string]*int{
		DigestMaxQuestionsKey: &settings.MaxQuestions, DigestProvisionalAfterKey: &settings.ProvisionalAfter,
	} {
		said := strings.TrimSpace(table[key])
		if said == "" {
			continue
		}
		n, err := strconv.Atoi(said)
		if err != nil || n < 0 {
			return DigestSettings{}, fmt.Errorf("the [%s] table of %s says %s.%s = %q: it must be a whole number, 0 or more",
				DigestTable, path, DigestTable, key, said)
		}
		*into = n
	}
	return settings, nil
}
