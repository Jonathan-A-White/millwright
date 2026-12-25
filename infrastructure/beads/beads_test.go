package beads_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
)

// holdStandIn is a stand-in bd that keeps one story's status and assignee in
// files, and answers bd show and bd update as bd 1.3.0 does: an update that
// carries --if-assignee writes nothing and exits 13 when the assignee is not
// the one named (an empty value names nobody). It returns the Gateway, a function that
// claims the story as a session on another host would (between a caller's read
// and its hold), and a function that reads the status back.
func holdStandIn(t *testing.T, status, assignee string) (g *beads.Gateway, claim func(), statusNow func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	dir := t.TempDir()
	statusFile := filepath.Join(dir, "status")
	assigneeFile := filepath.Join(dir, "assignee")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(statusFile, status)
	write(assigneeFile, assignee)
	script := fmt.Sprintf(`#!/bin/sh
status_file=%q
assignee_file=%q
sub=""
for a in "$@"; do
  case "$a" in
    show|update) sub="$a"; break;;
  esac
done
case "$sub" in
show)
  printf '[{"id": "t-1", "title": "A story", "status": "%%s", "assignee": "%%s"}]\n' "$(cat "$status_file")" "$(cat "$assignee_file")"
  exit 0;;
update)
  new_status=""
  guard=""
  guarded=no
  while [ $# -gt 0 ]; do
    case "$1" in
      --status) new_status="$2"; shift;;
      --if-assignee) guard="$2"; guarded=yes; shift;;
    esac
    shift
  done
  if [ "$guarded" = yes ] && [ "$(cat "$assignee_file")" != "$guard" ]; then
    echo "update refused: assignee is not $guard" >&2
    exit 13
  fi
  [ -n "$new_status" ] && printf '%%s' "$new_status" > "$status_file"
  exit 0;;
esac
exit 0
`, statusFile, assigneeFile)
	path := filepath.Join(dir, "bd-hold-stand-in")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	return beads.New(dir, beads.WithProgram(path), beads.WithActor("mw@vps")),
		func() { write(statusFile, "in_progress"); write(assigneeFile, "mw@other") },
		func() string { return read(statusFile) }
}

// A story claimed after the caller read it open is not held: the hold is
// guarded on there being no assignee, so bd writes nothing and the Builder's
// run stays in progress (mw-gq6.1150).
func TestHoldStoryIsRefusedForAStoryClaimedSinceTheCallerRead(t *testing.T) {
	gateway, claim, status := holdStandIn(t, "open", "")
	claim()

	err := gateway.HoldStory(context.Background(), "t-1")
	if err == nil {
		t.Fatal("expected the hold of a claimed story to be refused")
	}
	if !strings.Contains(err.Error(), "mw@other") {
		t.Errorf("expected the refusal to name who holds the claim, got %v", err)
	}
	if got := status(); got != "in_progress" {
		t.Errorf("expected the story still in_progress, got %q", got)
	}
}

// A story nobody has claimed, open or already held, is held as before.
func TestHoldStoryHoldsAnUnclaimedStory(t *testing.T) {
	for _, was := range []string{"open", "deferred"} {
		gateway, _, status := holdStandIn(t, was, "")
		if err := gateway.HoldStory(context.Background(), "t-1"); err != nil {
			t.Fatalf("holding a %s unclaimed story: %v", was, err)
		}
		if got := status(); got != "deferred" {
			t.Errorf("a %s unclaimed story: expected deferred, got %q", was, got)
		}
	}
}

// A failure that is not a claim is still the failure bd gave.
func TestHoldStoryKeepsAnyOtherFailureOfBd(t *testing.T) {
	gateway, _ := leaseStandIn(t, map[string]string{"update": "fail:Error: no issue found matching \"t-1\""})
	err := gateway.HoldStory(context.Background(), "t-1")
	if err == nil || !strings.Contains(err.Error(), "no issue found") {
		t.Fatalf("expected bd's own failure, got %v", err)
	}
}

// depAddStandIn is a stand-in bd on a home grown past what bd's cycle check can
// read in 10 s (mw-gq6.1964): a dep add fails as it did there unless it is given
// its links in a --file with --no-cycle-check, the one form that leaves the slow
// read out. It logs every call, keeps a copy of the file it was given, and
// answers then with refusal, when there is one. asked reads the log, given the
// file's text, and path the name of the file bd was handed.
func depAddStandIn(t *testing.T, refusal string) (g *beads.Gateway, asked, given, path func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for bd is a shell script")
	}
	dir := t.TempDir()
	log, kept, named := filepath.Join(dir, "asked.log"), filepath.Join(dir, "given.jsonl"), filepath.Join(dir, "named")
	answer := "exit 0"
	if refusal != "" {
		answer = "printf '%s\\n' " + shellQuoted(refusal) + " >&2; exit 1"
	}
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
file=""
skip=""
prev=""
for a in "$@"; do
  [ "$prev" = "--file" ] && file="$a"
  [ "$a" = "--no-cycle-check" ] && skip=yes
  prev="$a"
done
if [ -z "$file" ] || [ -z "$skip" ]; then
  echo 'Error: failed to check for dependency cycle: invalid connection' >&2
  exit 1
fi
cp "$file" %q
printf '%%s' "$file" > %q
%s
`, log, kept, named, answer)
	program := filepath.Join(dir, "bd-stand-in")
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}
	read := func(file string) func() string {
		return func() string {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("reading %s: %v", file, err)
			}
			return string(text)
		}
	}
	return beads.New(dir, beads.WithProgram(program)), read(log), read(kept), read(named)
}

// mw-gq6.1964: mw path set mw-fi2wq9i.40 --after mw-fi2wq9i.23 failed, twice, on
// bd's cycle check. The link goes to bd as a file, with that check left out.
func TestAddBlockerWritesTheLinkByAFileWithNoCycleCheck(t *testing.T) {
	gateway, asked, given, path := depAddStandIn(t, "")
	if err := gateway.AddBlocker(context.Background(), "mw-fi2wq9i.40", "mw-fi2wq9i.23"); err != nil {
		t.Fatalf("adding the blocker: %v", err)
	}
	calls := strings.Split(strings.TrimSpace(asked()), "\n")
	if len(calls) != 1 || !strings.Contains(calls[0], "dep add --file "+path()+" --no-cycle-check") {
		t.Fatalf("expected one bd dep add --file <file> --no-cycle-check, got %q", calls)
	}
	if want := `{"from":"mw-fi2wq9i.40","to":"mw-fi2wq9i.23"}` + "\n"; given() != want {
		t.Errorf("expected the file to hold %q, got %q", want, given())
	}
	if _, err := os.Stat(path()); !os.IsNotExist(err) {
		t.Errorf("expected the file gone after a success, stat says %v", err)
	}
}

// A refused cycle comes back with bd's chain, naming both beads of the wait, and
// is no passing fault, so it is not tried again. The file is gone all the same.
func TestAddBlockerGivesBackBdsRefusalOfACycleOnceWithItsChain(t *testing.T) {
	const chain = "dependency cycle would be created: C → A → B → C"
	gateway, asked, _, path := depAddStandIn(t, "Error: "+chain+" (no edges added; run 'bd dep cycles' for analysis)")
	err := gateway.AddBlocker(context.Background(), "C", "A")
	if err == nil || !strings.Contains(err.Error(), chain) {
		t.Fatalf("expected bd's refusal with its chain, got %v", err)
	}
	if !strings.Contains(err.Error(), "adding A as a blocker of C") {
		t.Errorf("expected the error to name the two beads, got %q", err)
	}
	var passing *application.TransientFault
	if errors.As(err, &passing) {
		t.Errorf("a refused cycle is no passing fault: %v", err)
	}
	if calls := strings.Count(asked(), "\n"); calls != 1 {
		t.Errorf("expected one bd call, got %d", calls)
	}
	if _, err := os.Stat(path()); !os.IsNotExist(err) {
		t.Errorf("expected the file gone after a failure, stat says %v", err)
	}
}

// A fault of the network stays one, so that writeWaits tries it again.
func TestAddBlockerKeepsAPassingFaultPassing(t *testing.T) {
	gateway, _, _, path := depAddStandIn(t, "Error: read tcp 10.0.0.2:3307: i/o timeout")
	err := gateway.AddBlocker(context.Background(), "t-1", "t-0")
	var passing *application.TransientFault
	if !errors.As(err, &passing) {
		t.Fatalf("expected a TransientFault, got %v", err)
	}
	if _, err := os.Stat(path()); !os.IsNotExist(err) {
		t.Errorf("expected the file gone after a failure, stat says %v", err)
	}
}

// bd refuses a link given in a file over two lines, and mw's notes keep only an
// error's first: the reason is brought up onto it.
func TestAddBlockerKeepsBdsReasonOnTheErrorsFirstLine(t *testing.T) {
	gateway, _, _, _ := depAddStandIn(t, "Error: bulk dependency validation failed:\n  line 1: cannot add dependency: t-1 is already a child of t-0")
	err := gateway.AddBlocker(context.Background(), "t-1", "t-0")
	if err == nil {
		t.Fatal("expected the refusal")
	}
	if first, _, _ := strings.Cut(err.Error(), "\n"); !strings.HasSuffix(first, "validation failed: line 1: cannot add dependency: t-1 is already a child of t-0") {
		t.Errorf("expected bd's reason on the first line, got %q", err)
	}
}
