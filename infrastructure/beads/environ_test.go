package beads_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// mw-gq6.1979: a Gateway given WithEnviron runs every bd with those settings
// beside the environment mw was started with, and one given none runs bd with
// the environment as it was.
func TestWithEnvironGivesEveryBdItsSettings(t *testing.T) {
	t.Setenv("MW_ENVIRON_TEST_KEPT", "kept")
	for _, c := range []struct {
		name string
		opts []beads.Option
		want string
	}{
		{"a setting given", []beads.Option{beads.WithEnviron("MW_ENVIRON_TEST_WAIT=0")}, "wait=0 kept=kept"},
		{"a setting that overrides one mw has", []beads.Option{beads.WithEnviron("MW_ENVIRON_TEST_KEPT=changed")}, "wait= kept=changed"},
		{"no setting", nil, "wait= kept=kept"},
	} {
		dir := t.TempDir()
		program := filepath.Join(dir, "bd")
		body := "#!/bin/sh\nprintf '[{\"id\": \"t-1\", \"title\": \"wait=%s kept=%s\", \"status\": \"open\"}]\\n' \"$MW_ENVIRON_TEST_WAIT\" \"$MW_ENVIRON_TEST_KEPT\"\n"
		if err := os.WriteFile(program, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		gateway := beads.New(dir, append([]beads.Option{beads.WithProgram(program)}, c.opts...)...)
		story, err := gateway.ShowStory(context.Background(), "t-1")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.Contains(story.Story.Title, c.want) {
			t.Errorf("%s: bd saw %q, want %q", c.name, story.Story.Title, c.want)
		}
	}
}
