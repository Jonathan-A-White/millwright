// Package blockedmark is the mark a host leaves itself while its vault half is
// refused: a small file in the host's state directory, beside its sync lock and
// never a tracked vault file, replaced whole so a write never leaves half of
// one. It says since when the refusal has stood and whether the full check of
// the object store has passed meanwhile (mw-gq6.2081).
package blockedmark

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/atomicfile"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
)

// FileFor is the name of the mark of vault inside its directory.
func FileFor(vault string) string { return "vault-blocked-" + hostlock.VaultKey(vault) }

// Marker is the mark kept as the file Name in Dir.
type Marker struct {
	Dir, Name string
}

var _ application.VaultBlockedMarker = (*Marker)(nil)

// New is the mark kept in dir under name.
func New(dir, name string) *Marker { return &Marker{Dir: dir, Name: name} }

func (m *Marker) path() string { return filepath.Join(m.Dir, m.Name) }

// Write implements application.VaultBlockedMarker.
func (m *Marker) Write(_ context.Context, mark application.VaultBlockedMark) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return fmt.Errorf("making %s: %w", m.Dir, err)
	}
	text := fmt.Sprintf("since %s\n", mark.Since.UTC().Format(time.RFC3339))
	if mark.Checked {
		text += "checked\n"
	}
	return atomicfile.Write(m.path(), []byte(text), 0o644)
}

// Read implements application.VaultBlockedMarker. A mark that cannot be parsed
// reads as none.
func (m *Marker) Read(_ context.Context) (application.VaultBlockedMark, bool, error) {
	held, err := os.ReadFile(m.path())
	switch {
	case os.IsNotExist(err):
		return application.VaultBlockedMark{}, false, nil
	case err != nil:
		return application.VaultBlockedMark{}, false, fmt.Errorf("reading %s: %w", m.path(), err)
	}
	var mark application.VaultBlockedMark
	found := false
	for _, line := range strings.Split(string(held), "\n") {
		switch word, rest, _ := strings.Cut(strings.TrimSpace(line), " "); word {
		case "since":
			at, err := time.Parse(time.RFC3339, rest)
			if err != nil {
				return application.VaultBlockedMark{}, false, nil
			}
			mark.Since, found = at, true
		case "checked":
			mark.Checked = true
		}
	}
	return mark, found, nil
}

// Clear implements application.VaultBlockedMarker.
func (m *Marker) Clear(_ context.Context) error {
	if err := os.Remove(m.path()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", m.path(), err)
	}
	return nil
}
