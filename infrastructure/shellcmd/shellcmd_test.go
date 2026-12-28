package shellcmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

func TestRunKeepsWhatTheCommandPrintedOutAndErrTogether(t *testing.T) {
	dir := t.TempDir()
	out, err := New(0).Run(context.Background(), dir, "pwd; echo to-err >&2; printf 'a\\nb\\n'")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.HasPrefix(out, dir+"\n") || !strings.Contains(out, "to-err\n") || !strings.HasSuffix(out, "a\nb\n") {
		t.Errorf("printed %q", out)
	}
	out, err = New(0).Run(context.Background(), dir, "echo partial; exit 3")
	if err == nil || !strings.Contains(err.Error(), "exit status 3") || out != "partial\n" {
		t.Errorf("a failing command: %q, %v", out, err)
	}
}

func TestRunGivesUpAfterTheTimeoutAndSaysSo(t *testing.T) {
	// The sleep outlasts the hang guard: a run that waited for it is ended by the
	// guard, not by its limit.
	//
	// The limit is the subject, so it cannot be taken away, and a loaded host can
	// start sh later than a short one ends it. The script leaves a mark once it
	// has printed: until a run leaves it, run again with a longer limit, and
	// judge the last run whole (mw-gq6.2337). The mark, not the output, decides:
	// a run that lost its output is not run again.
	type ran struct {
		out string
		err error
	}
	var got ran
	var limit time.Duration
	for _, limit = range []time.Duration{200 * time.Millisecond, 3 * time.Second, 30 * time.Second} {
		dir := t.TempDir()
		got = hangguard.Call(t, "the command", func() ran {
			out, err := New(limit).Run(context.Background(), dir, "echo before; : >printed; sleep 600; echo after")
			return ran{out, err}
		})
		if _, err := os.Stat(filepath.Join(dir, "printed")); err == nil {
			break
		}
	}
	out, err := got.out, got.err
	if err == nil || !strings.Contains(err.Error(), "gave up after "+limit.String()) {
		t.Errorf("error %v, want one saying it gave up", err)
	}
	if out != "before\n" {
		t.Errorf("printed %q before giving up", out)
	}
}

func TestRunStopsWhatTheCommandStartedWhenItGivesUp(t *testing.T) {
	// A sleep length no other process has: the marker pgrep looks for.
	marker := fmt.Sprintf("sleep 40%d", os.Getpid())
	t.Cleanup(func() { _ = exec.Command("pkill", "-f", marker).Run() })
	_, err := New(time.Second).Run(context.Background(), t.TempDir(), `sh -c "`+marker+` & wait"`)
	if err == nil || !strings.Contains(err.Error(), "gave up after 1s") {
		t.Fatalf("error %v, want one saying it gave up", err)
	}
	deadline := time.Now().Add(hangguard.Bound)
	for {
		if exec.Command("pgrep", "-f", marker).Run() != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%q still runs after the command gave up", marker)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
