package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mw-gq6.1999: mw brief, mw memory query and mw lint-checkit only read the
// tracker, yet read it through mwGateway with no MW_BD_WAIT=0, so on a host where
// another session's bd was running a Builder's own call waited up to two minutes
// and then failed, as mw check did (mw-gq6.1979). Their bd calls tell mw bd to
// wait for nothing.
func TestBriefReadsWhileAnotherSessionsBdIsRunning(t *testing.T) {
	standInBeads(t)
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

	for _, args := range [][]string{
		{"brief", "mw-nothing.1"},
		{"lint-checkit", "mw-nothing.1"},
		{"memory", "make-room", "millwright", "--dry-run"},
	} {
		root := newRootCmd()
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		root.SetArgs(args)
		err := root.Execute()
		if err != nil && strings.Contains(err.Error(), "host to be quiet") {
			t.Errorf("mw %s waited for the host to be quiet, it said: %v", strings.Join(args, " "), err)
		}
	}

	gateway := readOnlyGateway(t.TempDir(), "vps")
	if _, err := gateway.ShowBeads(t.Context(), []string{"mw-nothing.1"}); err != nil && strings.Contains(err.Error(), "host to be quiet") {
		t.Errorf("the memory verbs' read waited for the host to be quiet: %v", err)
	}
}
