package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mw-gq6.1979: a Builder's `bd` is a script that runs `mw bd`, and `mw bd` waits
// up to two minutes for every other bd on the host to end before it runs one.
// mw check reads the tracker through that script, so a `bd list --parent ...` of
// another session kept `mw check <story> --part N` from starting: the part gave
// up with "waited 2m0s for the host to be quiet". mw check only reads, so its
// bd calls tell mw bd to wait for nothing (MW_BD_WAIT=0).
func TestACheckPartStartsWhileAnotherSessionsBdListIsRunning(t *testing.T) {
	standInBeads(t)
	// A bd that does what the Builder's script does on a busy host: with no word
	// that it may run beside another bd, it waits out the limit and gives up.
	bin := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$MW_BD_WAIT\" != \"0\" ]; then\n" +
		"  echo 'mw bd: waited 2m0s for the host to be quiet and bd was not run: bd (pid 3292208: bd list --parent mw-u2w5klk --all) is still running' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"echo '[]'\n"
	if err := os.WriteFile(filepath.Join(bin, "bd"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, args := range [][]string{{"check", "mw-nothing.1", "--part", "3"}, {"check", "mw-nothing.1"}, {"check", "mw-nothing.1", "--background"}} {
		out := &bytes.Buffer{}
		root := newRootCmd()
		root.SetOut(out)
		root.SetErr(&bytes.Buffer{})
		root.SetArgs(args)

		err := root.Execute()
		if err == nil {
			t.Fatalf("mw %s: expected the story the tracker does not hold to be refused, got:\n%s", strings.Join(args, " "), out)
		}
		if strings.Contains(err.Error(), "host to be quiet") {
			t.Errorf("mw %s waited for the host to be quiet, it said: %v", strings.Join(args, " "), err)
		}
	}
}
