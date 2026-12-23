package beads_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// pourStandIn is a bd whose pour runs the shell line pour and whose list runs
// the shell line list; it answers with a Gateway on it and a reading of the
// calls bd was given, one to a line.
func pourStandIn(t *testing.T, pour, list string) (*beads.Gateway, func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	path := filepath.Join(dir, "bd-stand-in")
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\n" +
		"case \"$*\" in\n*'mol pour'*) " + pour + " ;;\n*) " + list + " ;;\nesac\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	gateway := beads.New(dir, beads.WithProgram(path))
	return gateway, func() string {
		read, err := os.ReadFile(calls)
		if err != nil {
			t.Fatalf("reading the calls: %v", err)
		}
		return string(read)
	}
}

const timedOutPour = `echo 'pouring proto: failed to create dependency: failed to check for dependency cycle: invalid connection' >&2; exit 1`

// mw-gq6.1568: a pour that failed can have made its molecule first, so the
// molecules of the story's title made since the try began are named.
func TestPourFormulaNamesTheMoleculesAFailedPourLeft(t *testing.T) {
	list := `echo '[{"id":"mw-mol-new","title":"A title","issue_type":"molecule"},{"id":"mw-mol-other","title":"Another","issue_type":"molecule"}]'`
	gateway, calls := pourStandIn(t, timedOutPour, list)
	before := time.Now()

	_, err := gateway.PourFormula(context.Background(), "tdd-feature", "mw-1", "A title", false)

	var left *application.PourLeft
	if !errors.As(err, &left) {
		t.Fatalf("expected a PourLeft, got %v", err)
	}
	if !reflect.DeepEqual(left.Beads, []string{"mw-mol-new"}) || left.Unread != nil {
		t.Errorf("expected mw-mol-new alone, got %v (unread %v)", left.Beads, left.Unread)
	}
	if !strings.Contains(err.Error(), "failed to check for dependency cycle") {
		t.Errorf("expected bd's own words, got %v", err)
	}
	var since string
	for _, line := range strings.Split(calls(), "\n") {
		if fields := strings.Fields(line); strings.Contains(line, "list --type molecule --all --created-after") {
			for i, field := range fields {
				if field == "--created-after" {
					since = fields[i+1]
				}
			}
		}
	}
	at, perr := time.Parse(time.RFC3339, since)
	if perr != nil || at.After(before) || at.Before(before.Add(-time.Minute)) {
		t.Errorf("expected the molecules made since just before the try (%s) to be asked for, got %q in %q", before, since, calls())
	}
}

func TestPourFormulaSaysWhenWhatAFailedPourLeftCannotBeRead(t *testing.T) {
	gateway, _ := pourStandIn(t, timedOutPour, `echo 'broke' >&2; exit 1`)

	_, err := gateway.PourFormula(context.Background(), "tdd-feature", "mw-1", "A title", false)

	var left *application.PourLeft
	if !errors.As(err, &left) || left.Unread == nil || len(left.Beads) != 0 {
		t.Fatalf("expected a PourLeft that could not read, got %#v", err)
	}
}

// A pour that worked and whose steps then could not be read left its molecule,
// whose id is known without asking.
func TestPourFormulaNamesTheMoleculeWhoseStepsCouldNotBeRead(t *testing.T) {
	gateway, _ := pourStandIn(t, `echo '{"new_epic_id":"mw-mol-x"}'`, `echo 'i/o timeout' >&2; exit 1`)

	_, err := gateway.PourFormula(context.Background(), "tdd-feature", "mw-1", "A title", false)

	var left *application.PourLeft
	if !errors.As(err, &left) || !reflect.DeepEqual(left.Beads, []string{"mw-mol-x"}) {
		t.Fatalf("expected a PourLeft naming mw-mol-x, got %v", err)
	}
}

func TestPourFormulaThatWorksAsksNothingMore(t *testing.T) {
	gateway, calls := pourStandIn(t, `echo '{"new_epic_id":"mw-mol-x"}'`, `echo '[]'`)

	if _, err := gateway.PourFormula(context.Background(), "tdd-feature", "mw-1", "A title", false); err != nil {
		t.Fatalf("pouring: %v", err)
	}
	if strings.Contains(calls(), "--created-after") {
		t.Errorf("expected no read of what was left, got %q", calls())
	}
}
